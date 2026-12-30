package academic

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Pin one approved revision for the report. PostgreSQL computes both calendar
// cutoffs in its configured zone; process TZ and elapsed 24h durations are irrelevant.
func reportPolicy(ctx context.Context, tx pgx.Tx, department string) (int64, error) {
	var v int64
	if _, e := tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR SHARE`, department); e != nil {
		return 0, e
	}
	e := tx.QueryRow(ctx, `SELECT version FROM edu_current_policy WHERE department_id=$1`, department).Scan(&v)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, unapproved()
	}
	return v, e
}
func GetOverview(ctx context.Context, s *domain.Store, a core.Actor) (Overview, error) {
	return domain.Run(ctx, s, a, supervisors, func(tx pgx.Tx) (Overview, error) {
		v, e := reportPolicy(ctx, tx, a.DepartmentID)
		if e != nil {
			return Overview{}, e
		}
		return domain.ScanJSON[Overview](tx.QueryRow(ctx, `SELECT jsonb_build_object(
 'policyVersion',c.version,'businessDate',(statement_timestamp() AT TIME ZONE c.timezone)::date,'nearDays',c.near_days,
 'policy',`+policyJSON+`,
 'items',(SELECT coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
    'delivery',`+deliveryJSON+`,'studentName',s.customer_name,'teacherName',teacher.display_name,'advisorName',advisor.display_name,
    'latestLesson',l.ended_at,'latestLessonOn',l.occurred_on,'latestFollowUp',w.occurred_on,'contactResult',w.contact_result,'feedback',w.feedback,
    'alert',edu_classify_deadline(d.deadline,d.status,c,statement_timestamp()))) ORDER BY s.id,d.id),'[]'::jsonb)
 FROM edu_delivery_scope d JOIN edu_visible_students s ON s.id=d.student_id
 LEFT JOIN users teacher ON $2='academic' AND teacher.id=d.teacher_id
 LEFT JOIN users advisor ON $2='academic' AND advisor.id=d.advisor_id
 LEFT JOIN LATERAL(SELECT occurred_on,ended_at FROM edu_recorded_lessons
 WHERE delivery_id=d.id AND occurred_on<=(statement_timestamp() AT TIME ZONE c.timezone)::date
 AND (ended_at IS NULL OR ended_at<=statement_timestamp())
 ORDER BY occurred_on DESC,created_at DESC,id DESC LIMIT 1) l ON true
 LEFT JOIN LATERAL(SELECT occurred_on,contact_result,feedback FROM edu_weekly_facts WHERE student_id=s.id AND occurred_on<=(statement_timestamp() AT TIME ZONE c.timezone)::date ORDER BY occurred_on DESC,created_at DESC,id DESC LIMIT 1) w ON true
 WHERE d.department_id=c.department_id AND ($2='academic' OR edu_can_advise($3,d.student_id,false))))
 FROM edu_policies c WHERE c.department_id=$1 AND c.version=$4`, a.DepartmentID, a.Role, a.BindingID, v))
	})
}
func GetSupervision(ctx context.Context, s *domain.Store, a core.Actor) (Supervision, error) {
	return domain.Run(ctx, s, a, supervisors, func(tx pgx.Tx) (Supervision, error) {
		v, e := reportPolicy(ctx, tx, a.DepartmentID)
		if e != nil {
			return Supervision{}, e
		}
		return domain.ScanJSON[Supervision](tx.QueryRow(ctx, `WITH clock AS (SELECT p,(statement_timestamp() AT TIME ZONE p.timezone)::date today FROM edu_policies p WHERE department_id=$1 AND version=$4),
 bounds AS(SELECT *,today-((extract(isodow FROM today)::int-(p).week_start_iso+7)%7) first FROM clock),
 roster AS MATERIALIZED(SELECT s.id,s.customer_name,jsonb_build_object('studentId',s.id,'name',s.customer_name) ref FROM edu_visible_students s WHERE department_id=$1 AND ($2='academic' OR edu_can_advise($3,s.id,false))),
 metrics AS(SELECT r.*,((b.p).denominator='all' OR EXISTS(SELECT 1 FROM edu_visible_plans ep WHERE ep.student_id=r.id AND ep.service_status=ANY((b.p).due_service_statuses))) due,
 EXISTS(SELECT 1 FROM edu_weekly_facts f WHERE f.student_id=r.id AND f.occurred_on BETWEEN b.first AND b.today) followed,
 (SELECT jsonb_agg(jsonb_build_object('kind','overdue','deliveryId',d.id,'deliveryVersion',d.version,'deadline',d.deadline) ORDER BY d.id) FROM edu_services d JOIN edu_visible_plans ep USING(lead_id) WHERE ep.student_id=r.id AND edu_classify_deadline(d.deadline,d.status,b.p,statement_timestamp())='overdue') overdue,
 (SELECT CASE WHEN f.risk_level<>'none' THEN jsonb_build_array(jsonb_strip_nulls(jsonb_build_object('kind','follow_up','followUpId',f.id,'riskLevel',f.risk_level,'detail',nullif(f.risk,'')))) END FROM edu_weekly_facts f WHERE f.student_id=r.id AND f.occurred_on<=b.today ORDER BY f.occurred_on DESC,f.created_at DESC,f.id DESC LIMIT 1) follow_risk FROM roster r CROSS JOIN bounds b),
 agg AS(SELECT count(*) students,count(*) FILTER(WHERE due) due_count,count(*) FILTER(WHERE due AND followed) done,
 coalesce(jsonb_agg(ref ORDER BY id) FILTER(WHERE due),'[]') due_list,coalesce(jsonb_agg(ref ORDER BY id) FILTER(WHERE due AND followed),'[]') done_list,
 coalesce(jsonb_agg(ref ORDER BY id) FILTER(WHERE due AND NOT followed),'[]') missing_list,coalesce(jsonb_agg(ref ORDER BY id) FILTER(WHERE overdue IS NOT NULL),'[]') overdue_list,
 coalesce(jsonb_agg(ref||jsonb_build_object('reasons',coalesce(overdue,'[]'::jsonb)||coalesce(follow_risk,'[]'::jsonb)) ORDER BY id) FILTER(WHERE overdue IS NOT NULL OR follow_risk IS NOT NULL),'[]') risk_list FROM metrics)
 SELECT jsonb_build_object('policyVersion',(p).version,'weekStart',first,'weekEndExclusive',first+7,'students',students,'due',due_count,'followed',done,'completionRate',CASE WHEN due_count>0 THEN done::numeric/due_count WHEN (p).zero_sample='zero' THEN 0 END,'dueStudents',due_list,'followedStudents',done_list,'missingStudents',missing_list,'riskStudents',risk_list,'overdueStudents',overdue_list) FROM agg CROSS JOIN bounds`, a.DepartmentID, a.Role, a.BindingID, v))
	})
}
