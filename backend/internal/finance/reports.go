package finance

import (
	"context"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// A single bound filter frame; values never become SQL. Page limits apply to
// detail rows only. Aggregates always use the complete authorized cohort.
const frame = `WITH input AS(
 SELECT $1::uuid dept,nullif($2,'')::uuid requested_dept,nullif($3,'')::uuid major,nullif($4,'')::uuid advisor,nullif($5,'')::uuid teacher,nullif($6,'') class_type,nullif($7,'') cohort,
 coalesce(to_date(nullif($8,''),'YYYY-MM'),to_date(nullif($9,''),'YYYY')) since,
 CASE WHEN nullif($8,'') IS NOT NULL THEN to_date($8,'YYYY-MM')+interval '1 month' ELSE to_date(nullif($9,''),'YYYY')+interval '1 year' END until,
 nullif($10,'')::uuid cursor,$11::int page_limit,nullif($12,'')::uuid resource,$13::uuid actor_binding,$14::uuid actor_user,$15::text actor_role),
 report_policy AS(
 SELECT p.rules FROM input i CROSS JOIN LATERAL(
  SELECT p rules FROM edu_policies p WHERE p.department_id=i.dept
   AND (i.until IS NULL OR p.published_at<(i.until AT TIME ZONE p.timezone))
  ORDER BY p.version DESC LIMIT 1) p),
 f AS(
 SELECT i.*,coalesce((p.rules).timezone,'UTC') timezone,
 least(statement_timestamp(),i.until AT TIME ZONE coalesce((p.rules).timezone,'UTC')) cutoff,
 least((statement_timestamp() AT TIME ZONE coalesce((p.rules).timezone,'UTC'))::date,i.until::date-1) asof
 FROM input i LEFT JOIN report_policy p ON true),
 plan_scope AS(
 SELECT p.* FROM edu_plan_scope p,f WHERE f.since IS NULL AND p.department_id=f.dept
 UNION ALL
 SELECT p.*,b.user_id advisor_id FROM f
 JOIN LATERAL (
  SELECT c.lead_id FROM acq_contracts c WHERE c.department_id=f.dept AND c.signed_on<f.until
  UNION ALL
  -- A recorded lesson is evidence of service even when entered after month-end.
  SELECT a.lead_id FROM acq_plans a JOIN acq_students s ON s.id=a.direct_student_id
  WHERE a.department_id=f.dept AND a.direct_student_id IS NOT NULL AND (s.created_at<f.cutoff OR EXISTS(
   SELECT FROM edu_services d JOIN edu_recorded_lessons l ON l.delivery_id=d.id
   WHERE d.lead_id=a.lead_id AND l.student_id=s.id AND l.occurred_on<f.until))) c ON true
 CROSS JOIN LATERAL(
  SELECT r.snapshot FROM edu_revisions r WHERE r.resource='plan' AND r.id=c.lead_id
   AND (r.version=1 OR r.created_at<f.cutoff) ORDER BY r.version DESC LIMIT 1) r
 CROSS JOIN LATERAL jsonb_populate_record(NULL::edu_plans,r.snapshot) p
 LEFT JOIN role_bindings b ON b.id=p.advisor_binding_id AND b.role='advisor' AND b.department_id=p.department_id
 WHERE f.since IS NOT NULL AND p.department_id=f.dept),
 end_tasks AS(
 SELECT d.id,d.lead_id,d.student_id,d.department_id,d.teacher_id,d.deadline,d.status FROM edu_delivery_scope d,f
 WHERE f.since IS NULL AND d.department_id=f.dept
 UNION ALL
 SELECT d.id,d.lead_id,p.student_id,p.department_id,b.user_id teacher_id,d.deadline,d.status
 FROM f JOIN plan_scope p ON p.department_id=f.dept
 JOIN edu_services identity ON identity.lead_id=p.lead_id
 LEFT JOIN acq_contracts c ON c.lead_id=p.lead_id
 JOIN edu_revisions initial_plan ON initial_plan.resource='plan' AND initial_plan.id=p.lead_id AND initial_plan.version=1
 CROSS JOIN LATERAL(
  SELECT r.snapshot FROM edu_revisions r WHERE r.resource='service' AND r.id=identity.id
   AND (r.created_at<f.cutoff OR (r.version=1 AND (
    (r.created_at=initial_plan.created_at AND c.signed_on<f.until)
    OR (c.id IS NULL AND EXISTS(SELECT FROM edu_recorded_lessons l WHERE l.delivery_id=identity.id AND l.occurred_on<f.until)))))
  ORDER BY r.version DESC LIMIT 1) r
 CROSS JOIN LATERAL jsonb_populate_record(NULL::edu_services,r.snapshot) d
 LEFT JOIN role_bindings b ON b.id=d.teacher_binding_id AND b.role='teacher' AND b.department_id=p.department_id
 WHERE f.since IS NOT NULL),
 claim_lessons AS(
 SELECT c.id,c.occurred_on,l.id lesson_id,d.lead_id,l.student_id,l.teacher_id FROM f
 JOIN fin_claims c ON c.department_id=f.dept AND c.kind IN ('lesson','correction')
 JOIN fin_claims original ON original.id=CASE WHEN c.kind='lesson' THEN c.id ELSE (SELECT b.original_claim_id FROM fin_budgets b WHERE b.id=c.source_id) END AND original.kind='lesson' AND original.department_id=f.dept
 JOIN edu_recorded_lessons l ON l.id=original.source_id AND l.student_id=c.student_id
 JOIN edu_services d ON d.id=l.delivery_id),
 plans AS(
 SELECT p.* FROM plan_scope p,f WHERE (f.requested_dept IS NULL OR p.department_id=f.requested_dept)
 AND (f.major IS NULL OR p.major_id=f.major) AND (f.advisor IS NULL OR p.advisor_id=f.advisor)
 AND (f.class_type IS NULL OR p.class_type=f.class_type) AND (f.cohort IS NULL OR p.cohort=f.cohort)
 AND (f.teacher IS NULL OR EXISTS(SELECT FROM end_tasks d WHERE d.lead_id=p.lead_id AND d.teacher_id=f.teacher)
  OR EXISTS(
   SELECT FROM edu_recorded_lessons l JOIN edu_services d ON d.id=l.delivery_id
   WHERE d.lead_id=p.lead_id AND l.student_id=p.student_id AND l.teacher_id=f.teacher
    AND (f.since IS NULL OR l.occurred_on>=f.since AND l.occurred_on<f.until))
  OR EXISTS(
   SELECT FROM claim_lessons c WHERE c.lead_id=p.lead_id AND c.student_id=p.student_id AND c.teacher_id=f.teacher
    AND (f.since IS NULL OR c.occurred_on>=f.since AND c.occurred_on<f.until
     OR EXISTS(SELECT FROM fin_allocations a JOIN fin_payments h ON h.id=a.payment_id WHERE a.claim_id=c.id AND h.paid_on>=f.since AND h.paid_on<f.until))))),
 students AS(SELECT DISTINCT student_id FROM plans),
 tasks AS(SELECT d.* FROM end_tasks d JOIN plans p ON p.lead_id=d.lead_id CROSS JOIN f WHERE f.teacher IS NULL OR d.teacher_id=f.teacher),
 lessons AS(
 SELECT l.id,l.minutes,l.occurred_on FROM edu_recorded_lessons l
 JOIN edu_services d ON d.id=l.delivery_id JOIN plans p ON p.lead_id=d.lead_id AND p.student_id=l.student_id
 CROSS JOIN f WHERE f.teacher IS NULL OR l.teacher_id=f.teacher),
 scoped AS(SELECT c.*,CASE c.direction WHEN 'in' THEN -1 ELSE 1 END sign FROM fin_fact_balances c,f
 WHERE c.department_id=f.dept AND (f.requested_dept IS NULL OR c.department_id=f.requested_dept)
 AND (c.student_id IN(SELECT student_id FROM students) OR (c.student_id IS NULL AND f.major IS NULL AND f.advisor IS NULL AND f.teacher IS NULL AND f.class_type IS NULL AND f.cohort IS NULL))
 AND (NOT EXISTS(SELECT FROM claim_lessons l WHERE l.id=c.id) OR EXISTS(SELECT FROM claim_lessons link JOIN lessons l ON l.id=link.lesson_id WHERE link.id=c.id))),
 period AS(SELECT c.* FROM scoped c,f WHERE f.since IS NULL OR c.occurred_on>=f.since AND c.occurred_on<f.until),
 forecasts AS(SELECT v.* FROM fin_forecasts v,f WHERE v.department_id=f.dept AND (f.requested_dept IS NULL OR v.department_id=f.requested_dept) AND (v.student_id IN (SELECT student_id FROM students) OR (v.student_id IS NULL AND f.major IS NULL AND f.advisor IS NULL AND f.teacher IS NULL AND f.class_type IS NULL AND f.cohort IS NULL)))`

func args(a core.Actor, q Filter, id string) []any {
	return []any{a.DepartmentID, q.DepartmentID, q.MajorID, q.AdvisorID, q.TeacherID, q.ClassType, q.Cohort, q.Month, q.Year, q.Cursor, q.limit(), id, a.BindingID, a.UserID, a.Role}
}
func report[T any](ctx context.Context, s *domain.Store, a core.Actor, roles []string, q Filter, id, sql string) (T, error) {
	return domain.Run(ctx, s, a, roles, func(tx pgx.Tx) (T, error) {
		var z T
		if e := q.valid(); e != nil {
			return z, e
		}
		return domain.ScanJSON[T](tx.QueryRow(ctx, frame+sql, args(a, q, id)...))
	})
}

const verified = `state IN ('verified','settling','settled')`
const entries = `(SELECT coalesce(jsonb_agg(x ORDER BY id),'[]') FROM (SELECT c.id,` + scopedClaimJSON + ` x FROM rows c JOIN fin_claims owner ON owner.id=c.id JOIN fin_policies p ON p.id=c.policy_id CROSS JOIN f WHERE f.cursor IS NULL OR c.id>f.cursor ORDER BY c.id LIMIT (SELECT page_limit FROM f))d)`

func Statement(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Claims, error) {
	return report[Claims](ctx, s, a, []string{"teacher"}, q, a.UserID, `,rows AS(SELECT c.* FROM period c,f WHERE c.payee_id=f.resource) SELECT jsonb_build_object('items',`+entries+`)`)
}
func ListClaims(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Claims, error) {
	return report[Claims](ctx, s, a, financeRoles, q, a.UserID, `,rows AS(SELECT c.* FROM period c,f WHERE c.state<>'draft' OR c.creator_id=f.resource) SELECT jsonb_build_object('items',`+entries+`)`)
}

const balances = `, costs AS(SELECT currency,sum(amount*sign) accrued,sum(paid*sign) paid,sum(unpaid*sign) unpaid FROM rows GROUP BY currency), estimates AS(SELECT currency,sum(amount) estimated FROM estimates_scope GROUP BY currency), balances AS(SELECT coalesce(c.currency,e.currency) currency,coalesce(c.accrued,0) accrued,coalesce(c.paid,0) paid,coalesce(c.unpaid,0) unpaid,coalesce(e.estimated,0) estimated FROM costs c FULL JOIN estimates e USING(currency)) `
const balanceList = `(SELECT coalesce(jsonb_agg(jsonb_build_object('currency',currency,'accrued',accrued::text,'paid',paid::text,'unpaid',unpaid::text,'estimated',estimated::text) ORDER BY currency),'[]') FROM balances)`

func StudentLedger(ctx context.Context, s *domain.Store, a core.Actor, id string, q Filter) (StudentBook, error) {
	return report[StudentBook](ctx, s, a, financeRoles, q, id, `,rows AS(SELECT c.* FROM period c,f WHERE c.student_id=f.resource AND `+verified+`),estimates_scope AS(SELECT v.* FROM forecasts v,f WHERE v.student_id=f.resource)`+balances+` SELECT jsonb_build_object('studentId',f.resource,'totals',`+balanceList+`,'entries',`+entries+`) FROM f WHERE EXISTS(SELECT FROM acq_students s WHERE s.id=f.resource AND s.department_id=f.dept)`)
}
func TeacherLedger(ctx context.Context, s *domain.Store, a core.Actor, id string, q Filter) (TeacherBook, error) {
	return report[TeacherBook](ctx, s, a, financeRoles, q, id, `,rows AS(SELECT c.* FROM period c,f WHERE c.payee_id=f.resource AND `+verified+`),months AS(SELECT to_char(occurred_on,'YYYY-MM') m,currency,sum(amount*sign) a,sum(paid*sign) p,sum(unpaid*sign) u FROM rows GROUP BY 1,2) SELECT jsonb_build_object('teacherId',resource,'months',(SELECT coalesce(jsonb_agg(jsonb_build_object('month',m,'currency',currency,'accrued',a::text,'paid',p::text,'unpaid',u::text) ORDER BY m,currency),'[]') FROM months),'entries',`+entries+`) FROM f WHERE EXISTS(SELECT FROM fin_payees y WHERE y.department_id=f.dept AND y.user_id=f.resource AND y.kind='teacher')`)
}
func DepartmentLedger(ctx context.Context, s *domain.Store, a core.Actor, id string, q Filter) (DepartmentBook, error) {
	return report[DepartmentBook](ctx, s, a, financeRoles, q, id, `,rows AS(SELECT * FROM period WHERE `+verified+`),estimates_scope AS(SELECT * FROM forecasts)`+balances+`, categories AS(SELECT kind,category,currency,sum(amount*sign) a,sum(paid*sign) p FROM rows GROUP BY 1,2,3) SELECT jsonb_build_object('departmentId',dept,'students',(SELECT count(*) FROM students),'totals',`+balanceList+`,'costs',(SELECT coalesce(jsonb_agg(jsonb_build_object('kind',kind,'category',category,'currency',currency,'accrued',a::text,'paid',p::text) ORDER BY kind,category,currency),'[]') FROM categories),'entries',`+entries+`) FROM f WHERE resource=dept`)
}
func ManagementPerformance(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Performance, error) {
	// No communications, proof IDs, or payment vouchers on management rows.
	const entries = `(SELECT coalesce(jsonb_agg(x ORDER BY id),'[]') FROM (SELECT c.id,jsonb_strip_nulls(jsonb_build_object('id',c.id,'studentId',c.student_id,'kind',c.kind,
 'category',coalesce((SELECT l.entry_category FROM edu_recorded_lessons l WHERE c.kind='lesson' AND l.id=c.source_id),c.category),
 'occurredOn',c.occurred_on,'description',c.description,'state',c.state,'currency',c.currency,'accrued',(c.amount*c.sign)::text,'paid',(c.paid*c.sign)::text)) x FROM rows c,f WHERE f.cursor IS NULL OR c.id>f.cursor ORDER BY c.id LIMIT (SELECT page_limit FROM f))d)`
	return report[Performance](ctx, s, a, readers, q, "", `,rows AS(SELECT * FROM period WHERE `+verified+`), receipts AS(SELECT c.currency,sum(r.amount) received FROM fin_receipts r JOIN acq_contracts c ON c.id=r.contract_id JOIN plans p ON p.lead_id=c.lead_id CROSS JOIN f WHERE f.since IS NULL OR r.received_on>=f.since AND r.received_on<f.until GROUP BY c.currency), contracts AS(SELECT c.currency,sum(b.receivable) receivable,sum(b.outstanding) outstanding FROM acq_contracts c JOIN fin_contract_balances b ON b.contract_id=c.id JOIN plans p ON p.lead_id=c.lead_id CROSS JOIN f WHERE f.since IS NULL OR c.signed_on>=f.since AND c.signed_on<f.until GROUP BY c.currency), cash AS(SELECT c.currency,sum(t.amount*c.sign) paid FROM fin_allocations t JOIN fin_payments p ON p.id=t.payment_id JOIN scoped c ON c.id=t.claim_id CROSS JOIN f WHERE f.since IS NULL OR p.paid_on>=f.since AND p.paid_on<f.until GROUP BY c.currency), estimates_scope AS(SELECT * FROM forecasts)`+balances+`, currencies AS(SELECT currency FROM balances UNION SELECT currency FROM receipts UNION SELECT currency FROM contracts UNION SELECT currency FROM cash) SELECT jsonb_build_object('students',(SELECT count(*) FROM students),'currencies',(SELECT coalesce(jsonb_agg(jsonb_build_object('currency',cc.currency,'receivable',coalesce(k.receivable,0)::text,'outstanding',coalesce(k.outstanding,0)::text,'received',coalesce(r.received,0)::text,'accrued',coalesce(b.accrued,0)::text,'paid',coalesce(h.paid,0)::text,'estimated',coalesce(b.estimated,0)::text,'cashBalance',(coalesce(r.received,0)-coalesce(h.paid,0))::text) ORDER BY cc.currency),'[]') FROM currencies cc LEFT JOIN balances b USING(currency) LEFT JOIN cash h USING(currency) LEFT JOIN receipts r USING(currency) LEFT JOIN contracts k USING(currency)),'entries',`+entries+`)`)
}
func Personnel(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (People, error) {
	return report[People](ctx, s, a, readers, q, "", `,personnel AS(SELECT DISTINCT y.user_id,y.kind,u.display_name FROM fin_payees y JOIN users u ON u.id=y.user_id CROSS JOIN f WHERE y.department_id=f.dept AND (f.requested_dept IS NULL OR y.department_id=f.requested_dept) AND y.kind IN ('teacher','fixed') AND (f.teacher IS NULL OR f.teacher=y.user_id) AND ((f.major IS NULL AND f.advisor IS NULL AND f.class_type IS NULL AND f.cohort IS NULL) OR EXISTS(SELECT FROM tasks d WHERE d.teacher_id=y.user_id) OR EXISTS(SELECT FROM period c WHERE c.payee_id=y.user_id)) AND (f.cursor IS NULL OR y.user_id>f.cursor) ORDER BY y.user_id,y.kind LIMIT (SELECT page_limit FROM f)) SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_build_object('userId',user_id,'kind',kind,'name',display_name) ORDER BY user_id,kind),'[]')) FROM personnel`)
}
func ServiceQuality(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Quality, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (Quality, error) {
		var z Quality
		if e := q.valid(); e != nil {
			return z, e
		}
		var ok bool
		e := tx.QueryRow(ctx, frame+` SELECT EXISTS(SELECT FROM report_policy)`, args(a, q, "")...).Scan(&ok)
		if e != nil {
			return z, e
		}
		if !ok {
			return z, domain.Conflict("academic_policy_unapproved", "该部门在所选期间尚无批准的教务统计规则，无法计算服务质量")
		}
		return domain.ScanJSON[Quality](tx.QueryRow(ctx, frame+`,policy AS(
 SELECT p.rules p,f.asof,f.cutoff,f.since,f.timezone FROM report_policy p CROSS JOIN f),
 eligible AS(SELECT DISTINCT s.student_id FROM plans s,policy WHERE (policy.p).denominator='all' OR s.service_status=ANY((policy.p).due_service_statuses)),
 week AS(SELECT asof-((extract(isodow FROM asof)::int-(p).week_start_iso+7)%7) starts FROM policy),
 followed AS(SELECT DISTINCT w.student_id FROM edu_weekly_facts w JOIN eligible e ON e.student_id=w.student_id CROSS JOIN week CROSS JOIN policy WHERE w.occurred_on BETWEEN week.starts AND policy.asof),
 latest AS(SELECT DISTINCT ON(w.student_id) w.student_id,w.risk_level FROM edu_weekly_facts w JOIN students s ON s.student_id=w.student_id CROSS JOIN policy WHERE w.occurred_on<=policy.asof ORDER BY w.student_id,w.occurred_on DESC,w.created_at DESC,w.id DESC),
 overdue AS(SELECT t.id,t.student_id FROM tasks t,policy WHERE edu_classify_deadline(t.deadline,t.status,policy.p,CASE WHEN policy.since IS NULL THEN policy.cutoff ELSE policy.cutoff-interval '1 microsecond' END)='overdue'),
 risk AS(SELECT student_id FROM latest WHERE risk_level IN ('low','medium','high','unrated') UNION SELECT student_id FROM overdue),
 counts AS(SELECT (SELECT count(*) FROM eligible) n,(SELECT count(*) FROM followed) m)
 SELECT jsonb_strip_nulls(jsonb_build_object('students',(SELECT count(*) FROM students),
 'averageProgress',(SELECT coalesce(round(avg(coalesce((SELECT g.percent FROM edu_progress_facts g CROSS JOIN policy WHERE g.delivery_id=t.id AND g.created_at<policy.cutoff ORDER BY g.created_at DESC,g.id DESC LIMIT 1),0)),2),0)::text FROM tasks t),
 'overdueTasks',(SELECT count(*) FROM overdue),'riskStudents',(SELECT count(*) FROM risk),'followedStudents',m,'followupEligible',n,
 'followupPercent',CASE WHEN n>0 THEN round(100.0*m/n,2)::text WHEN (policy.p).zero_sample='zero' THEN '0' END,
 'lessonMinutes',(SELECT coalesce(sum(l.minutes),0) FROM lessons l CROSS JOIN f WHERE f.since IS NULL OR l.occurred_on>=f.since AND l.occurred_on<f.until),
 'outcomes',(SELECT count(*) FROM tasks t CROSS JOIN f WHERE CASE WHEN f.since IS NULL THEN EXISTS(SELECT FROM edu_student_outcomes o WHERE o.delivery_id=t.id AND nullif(o.detail->>'resultUrl','') IS NOT NULL) ELSE nullif((SELECT h.detail->>'resultUrl' FROM edu_case_history h WHERE h.delivery_id=t.id AND h.created_at<f.cutoff ORDER BY h.version DESC LIMIT 1),'') IS NOT NULL END))) FROM counts CROSS JOIN policy`, args(a, q, "")...))
	})
}
