package teaching

import (
	"context"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

const deliveryJSON = `jsonb_strip_nulls(jsonb_build_object('id',d.id,'kind',d.kind,'category',CASE WHEN d.kind='other' THEN (SELECT nullif(o.category,'') FROM acq_deliveries o WHERE o.id=d.id) END,'content',d.content,'target',d.target,'status',d.status,'deadline',d.deadline,'teacherId',d.teacher_id,'alert',edu_delivery_alert(d.id,statement_timestamp())))`
const teacherDeliveryJSON = `(` + deliveryJSON + ` || jsonb_build_object('category',(SELECT k.label FROM fin_task_categories k WHERE k.delivery_id=d.id AND (k.templated OR d.kind='other')),'templatePriced',EXISTS(SELECT FROM acq_priced_tasks pt WHERE pt.delivery_id=d.id),'projectOnly',EXISTS(SELECT FROM fin_delivery_methods m WHERE m.delivery_id=d.id AND m.method='project'),'studentId',d.student_id,'studentName',s.customer_name,'classType',coalesce(p.class_type,'')))`
const progressJSON = `jsonb_build_object('id',f.id,'teacherId',f.teacher_id,'percent',f.percent,'description',f.description,'serviceProgress',f.service_progress,'createdAt',f.created_at)`
const lessonJSON = `jsonb_strip_nulls(jsonb_build_object('id',l.id,'teacherId',l.teacher_id,'progressId',l.progress_id,'occurredOn',l.occurred_on,'startedAt',l.started_at,'endedAt',l.ended_at,'minutes',l.minutes,
 'units',CASE WHEN l.entry_binding_id IS NULL THEN l.units::text ELSE round(l.units,2)::text END,
 'category',l.category,'entryCategory',l.entry_category,'adminEntered',l.entry_binding_id IS NOT NULL,'proofFileId',l.proof_file_id,'proofUrl',l.proof_url,
 'hasProofPassword',l.recorded_by_teacher=$2 AND EXISTS(SELECT FROM edu_lesson_facts x WHERE x.id=l.id AND x.proof_password IS NOT NULL),
 'quote',CASE WHEN l.recorded_by_teacher=$2 THEN l.teacher_quote END,'remark',CASE WHEN l.recorded_by_teacher=$2 THEN l.teacher_note END,
 'attendanceFileId',CASE WHEN l.recorded_by_teacher=$2 THEN l.attendance_file_id END))`
const weeklyJSON = `jsonb_build_object('id',w.id,'actorId',w.actor_id,'occurredOn',w.occurred_on,'weekStart',w.week_start,'contactResult',w.contact_result,'output',w.output,'feedback',w.feedback,'teacherProgress',w.teacher_progress,'issue',w.issue,'riskLevel',w.risk_level,'risk',w.risk)`

func GetTeachingTask(ctx context.Context, s *domain.Store, a core.Actor, id string) (Task, error) {
	return domain.Run(ctx, s, a, teacher, func(tx pgx.Tx) (Task, error) {
		return domain.ScanJSON[Task](tx.QueryRow(ctx, `SELECT jsonb_build_object('delivery',`+teacherDeliveryJSON+`,'major',coalesce(m.name,''),'targetSchool',d.target_school,
 'progress',coalesce((SELECT jsonb_agg(`+progressJSON+` ORDER BY f.created_at DESC,f.id) FROM edu_progress_facts f WHERE f.delivery_id=d.id),'[]'),
 'lessons',coalesce((SELECT jsonb_agg(`+lessonJSON+` ORDER BY l.occurred_on DESC,l.started_at DESC NULLS LAST,l.id) FROM edu_recorded_lessons l WHERE l.delivery_id=d.id),'[]'),
 'materials',coalesce((SELECT jsonb_agg(jsonb_build_object('fileId',x.file_id,'title',x.title,'category',x.category) ORDER BY x.file_id) FROM edu_task_materials x WHERE x.delivery_id=d.id),'[]'))
 FROM edu_delivery_scope d JOIN acq_students s ON s.id=d.student_id JOIN edu_plans p ON p.lead_id=d.lead_id LEFT JOIN majors m ON m.id=d.major_id WHERE d.id=$1 AND d.teacher_binding_id=$2`, id, a.BindingID))
	})
}
func GetTeachingOverview(ctx context.Context, s *domain.Store, a core.Actor) (Overview, error) {
	return domain.Run(ctx, s, a, teacher, func(tx pgx.Tx) (Overview, error) {
		return domain.ScanJSON[Overview](tx.QueryRow(ctx, `WITH mine AS MATERIALIZED(SELECT d.*,`+teacherDeliveryJSON+` AS projection FROM edu_delivery_scope d JOIN acq_students s ON s.id=d.student_id JOIN edu_plans p ON p.lead_id=d.lead_id WHERE d.teacher_binding_id=$1)
 SELECT jsonb_build_object('categories',(SELECT jsonb_agg(jsonb_build_object('kind',k,'students',(SELECT count(distinct student_id) FROM mine WHERE kind=k)) ORDER BY n) FROM unnest(ARRAY['paper','portfolio','patent','competition','writing','interview']) WITH ORDINALITY c(k,n)),
 'assigned',coalesce((SELECT jsonb_agg(projection ORDER BY deadline NULLS LAST,id) FROM mine),'[]'),
 'pending',coalesce((SELECT jsonb_agg(d.projection ORDER BY deadline NULLS LAST,id) FROM mine d JOIN edu_current_policy p USING(department_id) WHERE d.status=ANY(p.open_statuses)),'[]'),
 'nearDeadline',coalesce((SELECT jsonb_agg(projection ORDER BY deadline,id) FROM mine WHERE projection->>'alert' IN ('near','overdue')),'[]'),
 'mentions',coalesce((SELECT jsonb_agg(jsonb_build_object('id',t.id,'content',t.content) ORDER BY t.created_at,t.id) FROM edu_tickets t WHERE EXISTS(SELECT FROM edu_current_ticket_mentions m WHERE m.ticket_id=t.id AND m.teacher_binding_id=$1)),'[]'))`, a.BindingID))
	})
}
func ListAdvisees(ctx context.Context, s *domain.Store, a core.Actor) (Roster, error) {
	return domain.Run(ctx, s, a, advisor, func(tx pgx.Tx) (Roster, error) {
		return domain.ScanJSON[Roster](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',coalesce(jsonb_agg(item ORDER BY id,lead),'[]')) FROM (
 SELECT p.student_id AS id,p.lead_id AS lead,jsonb_strip_nulls(jsonb_build_object('studentId',p.student_id,'leadId',p.lead_id,'assignedToMe',p.advisor_binding_id IS NOT DISTINCT FROM b.id,'name',s.customer_name,'schoolMajor',l.school_major,'level',p.level,'targetSchool',p.target_school,'destination',p.destination,'entryDate',p.entry_date,'cohort',p.cohort,'classType',p.class_type,'major',coalesce(m.name,''),
 'deliveries',coalesce((SELECT jsonb_agg(`+deliveryJSON+` ORDER BY d.deadline NULLS LAST,d.id) FROM edu_delivery_scope d WHERE d.lead_id=p.lead_id),'[]'),
 'latestProgress',(SELECT `+progressJSON+` FROM edu_progress_facts f JOIN edu_services d ON d.id=f.delivery_id WHERE d.lead_id=p.lead_id ORDER BY f.created_at DESC,f.id LIMIT 1),
 'followUps',coalesce((SELECT jsonb_agg(`+weeklyJSON+` ORDER BY w.occurred_on DESC,w.created_at DESC,w.id DESC) FROM edu_weekly_facts w WHERE w.student_id=p.student_id),'[]'),
 'outcomes',coalesce((SELECT jsonb_agg(o.detail||jsonb_build_object('deliveryId',o.delivery_id,'kind',o.kind) ORDER BY o.delivery_id) FROM edu_student_outcomes o JOIN edu_services d ON d.id=o.delivery_id WHERE d.lead_id=p.lead_id),'[]'),
 'tickets',coalesce((SELECT jsonb_agg(jsonb_build_object('id',t.id,'content',t.content) ORDER BY t.created_at,t.id) FROM edu_tickets t WHERE t.student_id=p.student_id AND t.closed_at IS NULL),'[]'))) AS item
 FROM edu_plan_scope p JOIN role_bindings b ON b.id=$1 AND b.department_id=p.department_id JOIN acq_students s ON s.id=p.student_id LEFT JOIN acq_leads l ON l.id=p.lead_id AND l.department_id=p.department_id LEFT JOIN majors m ON m.id=p.major_id WHERE p.advisor_binding_id=b.id OR p.major_id=b.major_id) roster`, a.BindingID))
	})
}
