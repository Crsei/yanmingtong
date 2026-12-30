package inbox

import (
	"context"

	"github.com/jackc/pgx/v5"

	"yanmingtong/backend/internal/core"
)

type Counts struct {
	Pending *int // nil when the department has no approved policy for this metric
	Label   string
	Unread  int
}

// Account-wide notifications do not belong to any one workspace. Like external
// alerts, assignment and deadline hints must still match the live grant and revision.
const workSelect = `SELECT (SELECT count(*) FROM inbox_notifications
 WHERE recipient_id=$1 AND binding_id=$2 AND read_at IS NULL` + visibleReminder + `
 AND (kind NOT IN ('edu.teacher.assigned','edu.advisor.assigned') OR EXISTS (
   SELECT FROM edu_assignments x WHERE x.id=inbox_notifications.resource_id
   AND x.binding_id=$2 AND x.valid_until IS NULL
   AND inbox_notifications.event_key=concat(inbox_notifications.kind,':',x.id,':',x.version)
   AND ((x.resource='service' AND $4='teacher' AND edu_task_access(x.id,$2))
     OR (x.resource='plan' AND $4='advisor'))))
 AND (kind NOT IN ('edu.ddl.near','edu.ddl.overdue') OR EXISTS (
   SELECT FROM edu_delivery_scope d JOIN edu_services s USING(id) JOIN edu_current_policy p USING(department_id)
   WHERE d.id=inbox_notifications.resource_id AND d.department_id=$3
   AND ($4='academic' OR d.teacher_binding_id=$2 OR d.advisor_binding_id=$2)
   AND inbox_notifications.event_key=concat(inbox_notifications.kind,':',d.id,':',s.ddl_version,':',p.version)
   AND inbox_notifications.kind='edu.ddl.'||edu_delivery_alert(d.id,statement_timestamp())))), `

// WorkCounts uses the caller's locked employee binding. Read the badge and the
// actionable queue in one snapshot without loading the corresponding worklists.
func WorkCounts(ctx context.Context, tx pgx.Tx, a core.Actor) (Counts, error) {
	var c Counts
	var query string
	switch a.Role {
	case "sales":
		c.Label = "跟进中线索"
		query = workSelect + `(SELECT count(*) FROM acq_leads l WHERE l.department_id=$3 AND l.sales_id=$1
 AND l.status NOT IN ('暂缓跟进','放弃签单','已签单') AND NOT EXISTS (SELECT FROM acq_contracts WHERE lead_id=l.id))`
	case "academic":
		c.Label = "待分配交付"
		query = workSelect + `(SELECT (SELECT count(*) FROM edu_delivery_scope d WHERE d.department_id=p.department_id
 AND edu_major_access($2,d.department_id,d.major_id) AND d.teacher_binding_id IS NULL AND NOT d.completed) FROM edu_current_policy p WHERE p.department_id=$3)`
	case "advisor":
		c.Label = "本周待回访"
		// Supervision's denominator and business week, but not the read-only same-major roster.
		query = workSelect + `(SELECT (SELECT count(DISTINCT e.student_id) FROM edu_plans e
 WHERE e.department_id=p.department_id AND e.advisor_binding_id=$2
 AND (p.denominator='all' OR EXISTS (SELECT FROM edu_plans due WHERE due.student_id=e.student_id
   AND due.service_status=ANY(p.due_service_statuses)))
 AND NOT EXISTS (SELECT FROM edu_weekly_facts f WHERE f.student_id=e.student_id
   AND f.occurred_on BETWEEN p.today-((extract(isodow FROM p.today)::int-p.week_start_iso+7)%7) AND p.today))
 FROM (SELECT department_id,denominator,due_service_statuses,week_start_iso,
   (statement_timestamp() AT TIME ZONE timezone)::date today FROM edu_current_policy WHERE department_id=$3) p)`
	case "teacher":
		c.Label = "待完成任务"
		query = workSelect + `(SELECT (SELECT count(*) FROM edu_delivery_scope d WHERE d.department_id=p.department_id
 AND d.teacher_binding_id=$2 AND d.status=ANY(p.open_statuses)) FROM edu_current_policy p WHERE p.department_id=$3)`
	case "director":
		c.Label = "待处理工单"
		query = workSelect + `(SELECT count(*) FROM edu_tickets t JOIN acq_students s ON s.id=t.student_id
 WHERE s.department_id=$3 AND t.closed_at IS NULL)`
	case "finance":
		c.Label = "待审核单据"
		query = workSelect + `(SELECT count(*) FROM fin_claims c JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision)
 WHERE c.department_id=$3 AND c.state='pending' AND c.creator_id<>$1 AND c.payee_id<>$1
 AND r.import_submitter_id IS DISTINCT FROM $1)`
	case "blogger":
		c.Label = "未发布草稿"
		query = workSelect + `(SELECT count(*) FROM acq_promotion_drafts WHERE department_id=$3 AND blogger_id=$1
 AND binding_id=$2 AND promotion_id IS NULL)`
	case "editor":
		c.Label = "待审核候选"
		// Only the newest candidate of a still-authorized source can be reviewed.
		query = workSelect + `(SELECT count(*) FROM pub_sources s JOIN pub_sources root ON root.id=coalesce(s.feed_id,s.id)
 CROSS JOIN LATERAL (SELECT id,batch_id FROM pub_candidates WHERE source_id=s.id ORDER BY version DESC LIMIT 1) c
 JOIN pub_batches b ON b.id=c.batch_id AND b.policy_ref=s.approval_ref AND b.url=s.canonical_url
 WHERE s.department_id=$3 AND s.pending_body IS NULL AND s.enabled AND NOT s.paused AND root.enabled AND NOT root.paused
 AND root.department_id=s.department_id AND root.approval_ref=s.approval_ref
 AND (s.feed_id IS NULL OR (root.mode='feed' AND EXISTS (SELECT FROM pub_batches snapshot WHERE snapshot.id=s.feed_batch
   AND snapshot.source_id=root.id AND snapshot.url=root.canonical_url AND snapshot.policy_ref=root.approval_ref)))
 AND NOT EXISTS (SELECT FROM pub_reviews WHERE candidate_id=c.id))`
	default:
		return Counts{}, core.Fail(403, "forbidden", "当前身份无权查看工作待办")
	}
	err := tx.QueryRow(ctx, query, a.UserID, a.BindingID, a.DepartmentID, a.Role).Scan(&c.Unread, &c.Pending)
	return c, err
}
