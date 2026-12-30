// Package students projects authorized portions of the student record. The
// contract, task, progress, receipt and fee facts remain in their source domains.
package students

import (
	"context"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var staff = []string{"sales", "director", "finance", "academic", "advisor"}
var sales = []string{"sales", "director"}
var academic = []string{"academic"}
var learning = []string{"academic", "advisor"}
var admissions = []string{"academic", "advisor", "director"}
var self = []string{"student"}

// A separate roles check selects the endpoint. This relation restricts the
// student and, for sales and advisors, the exact live scope within that role.
const studentWhere = ` FROM edu_visible_students s WHERE s.department_id=$2 AND (($1::text='' AND $3::text='student') OR s.id=nullif($1::text,'')::uuid)
 AND CASE $3::text WHEN 'sales' THEN s.sales_id=$4::uuid AND (s.sales_binding_id IS NULL OR s.sales_binding_id=$5)
 WHEN 'advisor' THEN EXISTS(SELECT FROM edu_visible_plans p JOIN edu_active_bindings b ON b.id=$5 AND b.role='advisor'
 AND b.department_id=p.department_id AND (b.major_id IS NULL OR b.major_id=p.major_id)
 WHERE p.student_id=s.id AND p.advisor_binding_id=b.id)
 WHEN 'student' THEN s.id=coalesce(nullif($6::text,'')::uuid,
   (SELECT a.student_id FROM edu_student_accounts a WHERE a.department_id=$2 AND a.user_id=$4))
 ELSE $3 IN ('academic','director','finance') END`
const scoped = `WITH student AS (SELECT s.id,s.customer_name` + studentWhere + `), tasks AS (
 SELECT d.* FROM edu_delivery_scope d JOIN student s ON s.id=d.student_id
 WHERE ($3<>'sales' OR NOT EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id WHERE c.lead_id=d.lead_id AND c.binding_id<>$5))
 AND ($3<>'advisor' OR
 (d.advisor_binding_id=$5 AND EXISTS(SELECT FROM edu_active_bindings b WHERE b.id=$5 AND b.role='advisor'
 AND b.department_id=d.department_id AND (b.major_id IS NULL OR b.major_id=d.major_id)))))
 SELECT `
const profile = `jsonb_build_object('id',s.id,'name',s.customer_name,'school',(SELECT school FROM stu_education WHERE student_id=s.id),
 'grade',(SELECT grade FROM stu_education WHERE student_id=s.id),'major',(SELECT major FROM stu_education WHERE student_id=s.id),'programs',COALESCE((SELECT jsonb_agg(jsonb_build_object('leadId',p.lead_id,'schoolMajor',coalesce(l.school_major,m.name,''),'source',coalesce(l.source,''),'classType',p.class_type,'cohort',p.cohort,
 'targetSchool',CASE WHEN $3='director' THEN p.target_school END,'serviceStatus',CASE WHEN $3='director' THEN p.service_status END) ORDER BY p.lead_id)
 FROM edu_visible_plans p LEFT JOIN acq_leads l ON l.id=p.lead_id AND l.department_id=p.department_id LEFT JOIN majors m ON m.id=p.major_id
 WHERE p.student_id=s.id AND p.department_id=$2
 AND ($3<>'sales' OR NOT EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id WHERE c.lead_id=p.lead_id AND c.binding_id<>$5))
 AND ($3<>'advisor' OR (p.advisor_binding_id=$5
 AND EXISTS(SELECT FROM edu_active_bindings b WHERE b.id=$5 AND b.role='advisor' AND b.department_id=p.department_id
 AND (b.major_id IS NULL OR b.major_id=p.major_id))))),'[]'))`
const taskList = `COALESCE((SELECT jsonb_agg(jsonb_build_object('id',d.id,'kind',d.kind,'content',d.content,'target',d.target,'status',d.status,'completed',d.completed,'deadline',d.deadline,'teacherId',d.teacher_id,'advisorId',d.advisor_id,'version',d.version) ORDER BY d.deadline NULLS LAST,d.id) FROM tasks d),'[]')`
const progressList = `COALESCE((SELECT jsonb_agg(jsonb_build_object('id',p.id,'deliveryId',p.delivery_id,'percent',p.percent,'description',CASE WHEN $3='student' THEN p.service_progress ELSE p.description END,'createdAt',p.created_at) ORDER BY p.created_at,p.id) FROM edu_progress_facts p JOIN tasks d ON d.id=p.delivery_id),'[]')`
const caseList = `COALESCE((SELECT jsonb_agg(jsonb_build_object('deliveryId',c.delivery_id,'kind',c.kind,'detail',jsonb_build_object('status',c.detail->'status','percent',c.detail->'percent','resultUrl',c.detail->'resultUrl','attribution',c.detail->'attribution')) ORDER BY c.delivery_id) FROM edu_student_outcomes c JOIN tasks d ON d.id=c.delivery_id WHERE c.student_id=s.id),'[]')`
const material = `jsonb_build_object('id',m.id,'fileId',m.file_id,'title',m.title,'category',m.category,'deliveryId',m.delivery_id,'createdAt',m.created_at)`
const materialList = `COALESCE((SELECT jsonb_agg(` + material + ` ORDER BY m.created_at,m.id) FROM stu_materials m WHERE m.student_id=s.id AND ($3='student' OR EXISTS(SELECT 1 FROM tasks d WHERE d.id=m.delivery_id AND d.kind=m.category))),'[]')`
const contractList = `COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.contract_id,'currency',c.currency,'receivable',c.receivable::text,'received',c.received::text,'outstanding',c.outstanding::text,'dueOn',c.due_on) ORDER BY c.contract_id) FROM fin_contract_balances c WHERE c.student_id=s.id AND c.department_id=$2
 AND ($3<>'sales' OR NOT EXISTS(SELECT FROM acq_contract_imports i JOIN acq_contracts k ON k.id=i.contract_id WHERE i.contract_id=c.contract_id AND k.binding_id<>$5))),'[]')`
const dashboard = `jsonb_build_object('profile',` + profile + `,'tasks',` + taskList + `,'progress',` + progressList + `,'outcomes',` + caseList + `,'materials',` + materialList + `,'messages',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',m.id,'senderId',m.sender_id,'senderRole',m.sender_role,'body',m.body,'dispatchId',m.dispatch_id,'fileId',CASE WHEN m.file_id IS NOT NULL AND edu_library_listed(m.file_id,$5,nullif($6::text,'')::uuid) THEN m.file_id END,'createdAt',m.created_at) ORDER BY m.created_at,m.id) FROM edu_student_messages m WHERE m.student_id=s.id),'[]'))`
const learningView = `jsonb_build_object('tasks',` + taskList + `,'progress',` + progressList + `,'outcomes',` + caseList + `,'materials',` + materialList + `,
 'weekly',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',w.id,'occurredOn',w.occurred_on,'contactResult',w.contact_result,'output',w.output,'feedback',w.feedback,'teacherProgress',w.teacher_progress,'issue',w.issue,'riskLevel',w.risk_level,'risk',w.risk) ORDER BY w.occurred_on,w.created_at,w.id) FROM edu_weekly_facts w WHERE w.student_id=s.id),'[]'),
 'lessons',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',l.id,'deliveryId',l.delivery_id,'teacherId',l.teacher_id,'occurredOn',l.occurred_on,'minutes',l.minutes,'units',l.units::text,
 'proofFileId',CASE WHEN f.requested_department_id=$2 AND f.verified_department_id=$2 AND
 ((f.purpose='task_evidence' AND f.workflow_resource_id=l.delivery_id) OR (f.purpose='lesson_evidence' AND f.workflow_resource_id=l.student_id)) THEN l.proof_file_id END,
 'proofUrl',l.proof_url) ORDER BY l.occurred_on DESC,l.ended_at DESC NULLS LAST,l.created_at DESC,l.id DESC)
 FROM edu_recorded_lessons l JOIN tasks d ON d.id=l.delivery_id LEFT JOIN private_files f ON f.id=l.proof_file_id WHERE l.student_id=s.id),'[]'),
 'tickets',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',t.id,'content',t.content,'createdAt',t.created_at,'closedAt',t.closed_at) ORDER BY t.created_at,t.id) FROM edu_tickets t WHERE t.student_id=s.id),'[]'))`

func project[T any](ctx context.Context, s *domain.Store, a core.Actor, roles []string, id, projection string) (T, error) {
	return domain.Run(ctx, s, a, roles, func(tx pgx.Tx) (T, error) { return projectTx[T](ctx, tx, a, id, projection) })
}
func projectTx[T any](ctx context.Context, tx pgx.Tx, a core.Actor, id, projection string) (T, error) {
	return domain.ScanJSON[T](tx.QueryRow(ctx, scoped+projection+` FROM student s`, id, a.DepartmentID, a.Role, a.UserID, a.BindingID, core.PreviewStudentID(ctx)))
}
func GetStudentProfile(ctx context.Context, s *domain.Store, a core.Actor, id string) (Profile, error) {
	// Navigation hints only; each admissions read and command rechecks live grants.
	const withActions = profile + ` || CASE WHEN $3 IN ('academic','advisor','director') THEN jsonb_build_object('admissionActions',(SELECT jsonb_agg(p.action ORDER BY p.action)` + studentAdmissionGrants + `)) ELSE '{}'::jsonb END`
	return project[Profile](ctx, s, a, staff, id, withActions)
}
func GetStudentContracts(ctx context.Context, s *domain.Store, a core.Actor, id string) (Contracts, error) {
	return project[Contracts](ctx, s, a, sales, id, `jsonb_build_object('contracts',`+contractList+`,'tasks',`+taskList+`)`)
}
func GetStudentServices(ctx context.Context, s *domain.Store, a core.Actor, id string) (Services, error) {
	return project[Services](ctx, s, a, academic, id, `jsonb_build_object('tasks',`+taskList+`)`)
}
func GetStudentLearning(ctx context.Context, s *domain.Store, a core.Actor, id string) (Learning, error) {
	return project[Learning](ctx, s, a, learning, id, learningView)
}
func GetStudentFinance(ctx context.Context, s *domain.Store, a core.Actor, id string) (Finance, error) {
	return project[Finance](ctx, s, a, []string{"finance"}, id, `jsonb_build_object('contracts',`+contractList+`,'costs',COALESCE((SELECT jsonb_agg(jsonb_build_object('currency',currency,'accrued',accrued::text,'paid',paid::text) ORDER BY currency) FROM fin_student_totals WHERE student_id=s.id AND department_id=$2),'[]'),
	'lines',COALESCE((SELECT jsonb_agg(jsonb_build_object('id',c.id,'kind',c.kind,'category',c.category,'payeeId',c.payee_id,'currency',c.currency,'direction',c.direction,'amount',c.amount::text,'paid',c.paid::text,'outstanding',c.unpaid::text,'state',c.state,'settlementId',c.settlement_id) ORDER BY c.occurred_on,c.id)
	FROM fin_fact_balances c WHERE c.student_id=s.id AND c.department_id=$2),'[]'))`)
}
func GetStudentDashboard(ctx context.Context, s *domain.Store, a core.Actor) (Dashboard, error) {
	return project[Dashboard](ctx, s, a, self, "", dashboard)
}
