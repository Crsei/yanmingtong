package academic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/inbox"
)

var academicOnly = []string{"academic"}
var supervisors = []string{"academic", "advisor"}

func scopedErr(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	return e
}
func changed() error { return domain.Conflict("version_conflict", "记录已更新，请重新读取") }
func unapproved() error {
	return domain.Conflict("academic_policy_unapproved", "部门尚未发布适用的履约规则")
}
func validID(s string) bool   { return len(s) == 36 && uuid.Validate(s) == nil && s != uuid.Nil.String() }
func validDate(s string) bool { _, e := time.Parse("2006-01-02", s); return e == nil }
func validKind(s string) bool {
	switch s {
	case "paper", "portfolio", "competition", "patent", "writing", "interview", "other":
		return true
	}
	return false
}

const planJSON = `jsonb_strip_nulls(jsonb_build_object('leadId',p.lead_id,'studentId',p.student_id,'version',p.version,'level',p.level,'targetSchool',p.target_school,'destination',p.destination,'entryDate',p.entry_date,'cohort',p.cohort,'classType',p.class_type,'majorId',p.major_id,'advisorBindingId',p.advisor_binding_id,'serviceStatus',p.service_status))`
const deliveryJSON = `jsonb_strip_nulls(jsonb_build_object('id',d.id,'leadId',d.lead_id,'studentId',d.student_id,'kind',d.kind,'category',CASE WHEN d.kind='other' THEN (SELECT nullif(o.category,'') FROM acq_deliveries o WHERE o.id=d.id) END,'content',d.content,'target',d.target,'deadline',d.deadline,'status',d.status,'notes',d.notes,'teacherId',d.teacher_id,'teacherBindingId',d.teacher_binding_id,'advisorId',d.advisor_id,'completed',d.completed,'version',d.version))`

func getPlan(ctx context.Context, tx pgx.Tx, lead string) (Plan, error) {
	return domain.ScanJSON[Plan](tx.QueryRow(ctx, `SELECT `+planJSON+` FROM edu_plan_scope p WHERE p.lead_id=$1`, lead))
}
func getDelivery(ctx context.Context, tx pgx.Tx, id string) (Delivery, error) {
	return domain.ScanJSON[Delivery](tx.QueryRow(ctx, `SELECT `+deliveryJSON+` FROM edu_delivery_scope d WHERE d.id=$1`, id))
}
func notify(ctx context.Context, s *domain.Store, tx pgx.Tx, binding, kind, id string, version int64) error {
	var recipient string
	if err := tx.QueryRow(ctx, `SELECT user_id::text FROM edu_active_bindings WHERE id=$1`, binding).Scan(&recipient); err != nil {
		return scopedErr(err)
	}
	return s.Jobs.EnqueueScopedMany(ctx, tx, []inbox.ScopedDelivery{scopedNotification(recipient, binding, kind, id, version)})
}
func scopedNotification(recipient, binding, kind, id string, version int64) inbox.ScopedDelivery {
	return inbox.ScopedDelivery{RecipientID: recipient, BindingID: binding, Kind: kind, ResourceID: id, EventKey: fmt.Sprintf("%s:%s:%d", kind, id, version)}
}
func lockPlan(ctx context.Context, tx pgx.Tx, dept, student, lead string) (int64, error) {
	var v int64
	if !validID(student) || !validID(lead) {
		return 0, domain.Invalid("id")
	}
	err := tx.QueryRow(ctx, `SELECT version FROM edu_visible_plans WHERE lead_id=$1 AND student_id=$2 AND department_id=$3 FOR UPDATE`, lead, student, dept).Scan(&v)
	return v, scopedErr(err)
}
func Plans(ctx context.Context, s *domain.Store, a core.Actor, student string) (PlanList, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (PlanList, error) {
		return domain.ScanJSON[PlanList](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',jsonb_agg(`+planJSON+` ORDER BY p.lead_id)) FROM edu_plan_scope p WHERE p.student_id=$1 AND p.department_id=$2 GROUP BY p.student_id`, student, a.DepartmentID))
	})
}
func PlanHistory(ctx context.Context, s *domain.Store, a core.Actor, lead string) (PlanList, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (PlanList, error) {
		return domain.ScanJSON[PlanList](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',jsonb_agg(`+planJSON+` ORDER BY p.version)) FROM edu_revisions r CROSS JOIN LATERAL jsonb_populate_record(NULL::edu_plans,r.snapshot) p WHERE r.resource='plan' AND r.id=$1 AND p.department_id=$2 AND EXISTS(SELECT FROM edu_visible_plans now_plan WHERE now_plan.lead_id=r.id) GROUP BY r.id`, lead, a.DepartmentID))
	})
}
func PatchPlan(ctx context.Context, s *domain.Store, a core.Actor, student string, in PlanPatch) (Plan, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (Plan, error) {
		v, e := lockPlan(ctx, tx, a.DepartmentID, student, in.LeadID)
		if e != nil {
			return Plan{}, e
		}
		if v != in.ExpectedVersion {
			return Plan{}, changed()
		}
		clear := func(p *bool) bool { return p != nil && *p }
		if (clear(in.ClearAdvisor) && in.AdvisorBindingID != nil) || (clear(in.ClearMajor) && in.MajorID != nil) || (clear(in.ClearEntryDate) && in.EntryDate != nil) {
			return Plan{}, domain.Invalid("plan")
		}
		if in.EntryDate != nil && !validDate(*in.EntryDate) {
			return Plan{}, domain.Invalid("entryDate")
		}
		if in.MajorID != nil && !validID(*in.MajorID) {
			return Plan{}, domain.Invalid("majorId")
		}
		if in.AdvisorBindingID != nil && !validID(*in.AdvisorBindingID) {
			return Plan{}, domain.Invalid("advisorBindingId")
		}
		p, e := getPlan(ctx, tx, in.LeadID)
		if e != nil {
			return Plan{}, e
		}
		major, binding := p.MajorID, p.AdvisorBindingID
		if in.MajorID != nil {
			major = in.MajorID
		} else if clear(in.ClearMajor) {
			major = nil
		}
		if in.AdvisorBindingID != nil {
			binding = in.AdvisorBindingID
		} else if clear(in.ClearAdvisor) {
			binding = nil
		}
		if in.MajorID != nil || clear(in.ClearMajor) {
			var configured bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_major_heads WHERE department_id=$1)`, a.DepartmentID).Scan(&configured); e != nil {
				return Plan{}, e
			}
			if configured && (major == nil || p.MajorID == nil || *major != *p.MajorID) {
				return Plan{}, domain.Invalid("majorId")
			}
		}
		if major != nil {
			var ok int
			e = tx.QueryRow(ctx, `SELECT 1 FROM majors WHERE id=$1 AND department_id=$2 FOR SHARE`, major, a.DepartmentID).Scan(&ok)
			if e != nil {
				return Plan{}, scopedErr(e)
			}
		}
		if binding != nil {
			var ok int
			e = tx.QueryRow(ctx, `SELECT 1 FROM role_bindings b JOIN users u ON u.id=b.user_id WHERE b.id=$1 AND b.role='advisor' AND b.department_id=$2 AND (b.major_id IS NULL OR b.major_id=$3) AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) AND u.disabled_at IS NULL FOR SHARE OF b,u`, binding, a.DepartmentID, major).Scan(&ok)
			if e != nil {
				return Plan{}, scopedErr(e)
			}
		}
		_, e = tx.Exec(ctx, `UPDATE edu_plans SET level=coalesce($2,level),target_school=coalesce($3,target_school),destination=coalesce($4,destination),entry_date=CASE WHEN $5 THEN NULL ELSE coalesce($6::date,entry_date) END,cohort=coalesce($7,cohort),class_type=coalesce($8,class_type),major_id=$9,advisor_binding_id=$10,service_status=coalesce($11,service_status),version=version+1 WHERE lead_id=$1`, in.LeadID, in.Level, in.TargetSchool, in.Destination, clear(in.ClearEntryDate), in.EntryDate, in.Cohort, in.ClassType, major, binding, in.ServiceStatus)
		if e != nil {
			return Plan{}, e
		}
		if binding != nil && (p.AdvisorBindingID == nil || *p.AdvisorBindingID != *binding) {
			if e = notify(ctx, s, tx, *binding, "edu.advisor.assigned", in.LeadID, v+1); e != nil {
				return Plan{}, e
			}
		}
		if e = domain.Audit(ctx, tx, a, "edu.plan.update", "edu_plan", in.LeadID, "教务更新服务计划", v+1); e != nil {
			return Plan{}, e
		}
		return getPlan(ctx, tx, in.LeadID)
	})
}
func lockDelivery(ctx context.Context, tx pgx.Tx, dept, id string) (Delivery, error) {
	if !validID(id) {
		return Delivery{}, domain.Invalid("id")
	}
	var lead string
	e := tx.QueryRow(ctx, `SELECT p.lead_id::text FROM edu_visible_plans p JOIN edu_services d USING(lead_id) WHERE d.id=$1 AND p.department_id=$2 FOR SHARE OF p`, id, dept).Scan(&lead)
	if e != nil {
		return Delivery{}, scopedErr(e)
	}
	var v int64
	e = tx.QueryRow(ctx, `SELECT version FROM edu_services WHERE id=$1 FOR UPDATE`, id).Scan(&v)
	if e != nil {
		return Delivery{}, scopedErr(e)
	}
	return getDelivery(ctx, tx, id)
}
func approveStatus(ctx context.Context, tx pgx.Tx, dept, status string) error {
	v, e := reportPolicy(ctx, tx, dept)
	if e != nil {
		return e
	}
	var ok bool
	e = tx.QueryRow(ctx, `SELECT $3=ANY(open_statuses||completed_statuses) FROM edu_policies WHERE department_id=$1 AND version=$2`, dept, v, status).Scan(&ok)
	if e != nil {
		return e
	}
	if !ok {
		return domain.Invalid("status")
	}
	return nil
}

const qualifiedTeacher = `
 JOIN role_bindings b ON b.department_id=p.department_id AND b.role='teacher'
 AND (b.major_id IS NULL OR b.major_id=p.major_id)
 AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
 JOIN users u ON u.id=b.user_id AND u.disabled_at IS NULL
 JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.enabled`

func eligibleTeacher(ctx context.Context, tx pgx.Tx, lead, kind string, binding *string) error {
	if binding == nil {
		return nil
	}
	if !validID(*binding) {
		return domain.Invalid("teacherBindingId")
	}
	var ok int
	e := tx.QueryRow(ctx, `SELECT 1 FROM edu_visible_plans p`+qualifiedTeacher+`
 WHERE p.lead_id=$1 AND b.id=$2 AND e.kind=$3 FOR SHARE OF b,u,e`, lead, *binding, kind).Scan(&ok)
	return scopedErr(e)
}
func CreateService(ctx context.Context, s *domain.Store, a core.Actor, student string, in ServiceInput) (Delivery, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (Delivery, error) {
		if _, e := lockPlan(ctx, tx, a.DepartmentID, student, in.LeadID); e != nil {
			return Delivery{}, e
		}
		if !validKind(in.Kind) || strings.TrimSpace(in.Content) == "" || strings.TrimSpace(in.Target) == "" || in.Deadline != nil && !validDate(*in.Deadline) {
			return Delivery{}, domain.Invalid("service")
		}
		if e := approveStatus(ctx, tx, a.DepartmentID, in.Status); e != nil {
			return Delivery{}, e
		}
		if e := eligibleTeacher(ctx, tx, in.LeadID, in.Kind, in.TeacherBindingID); e != nil {
			return Delivery{}, e
		}
		var id string
		e := tx.QueryRow(ctx, `WITH original AS (INSERT INTO acq_deliveries(lead_id,position,content,target,deadline,status,notes) SELECT $1,coalesce(max(position),-1)+1,$2,$3,$4,$5,coalesce($6,'') FROM acq_deliveries WHERE lead_id=$1 RETURNING *) INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes,teacher_binding_id) SELECT id,lead_id,$7,content,target,deadline,status,notes,$8 FROM original RETURNING id::text`, in.LeadID, in.Content, in.Target, in.Deadline, in.Status, in.Notes, in.Kind, in.TeacherBindingID).Scan(&id)
		if e != nil {
			return Delivery{}, e
		}
		if in.TeacherBindingID != nil {
			if e = notify(ctx, s, tx, *in.TeacherBindingID, "edu.teacher.assigned", id, 1); e != nil {
				return Delivery{}, e
			}
		}
		if e = domain.Audit(ctx, tx, a, "edu.service.create", "edu_service", id, "新增履约项目", 1); e != nil {
			return Delivery{}, e
		}
		return getDelivery(ctx, tx, id)
	})
}
func PatchDelivery(ctx context.Context, s *domain.Store, a core.Actor, id string, in DeliveryPatch) (Delivery, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (Delivery, error) {
		d, e := lockDelivery(ctx, tx, a.DepartmentID, id)
		if e != nil {
			return Delivery{}, e
		}
		if in.ExpectedVersion != d.Version {
			return Delivery{}, changed()
		}
		clear := in.ClearDeadline != nil && *in.ClearDeadline
		if (clear && in.Deadline != nil) || (in.Deadline != nil && !validDate(*in.Deadline)) || (in.Kind != nil && !validKind(*in.Kind)) || (in.Content != nil && strings.TrimSpace(*in.Content) == "") || (in.Target != nil && strings.TrimSpace(*in.Target) == "") {
			return Delivery{}, domain.Invalid("delivery")
		}
		if in.Kind != nil && *in.Kind != d.Kind {
			var assigned *string
			if e = tx.QueryRow(ctx, `SELECT teacher_binding_id::text FROM edu_services WHERE id=$1`, id).Scan(&assigned); e != nil {
				return Delivery{}, e
			}
			if e = eligibleTeacher(ctx, tx, d.LeadID, *in.Kind, assigned); e != nil {
				return Delivery{}, e
			}
		}
		status := d.Status
		if in.Status != nil {
			status = *in.Status
		}
		if e = approveStatus(ctx, tx, a.DepartmentID, status); e != nil {
			return Delivery{}, e
		}
		_, e = tx.Exec(ctx, `UPDATE edu_services SET kind=coalesce($2,kind),content=coalesce($3,content),target=coalesce($4,target),deadline=CASE WHEN $5 THEN NULL ELSE coalesce($6::date,deadline) END,status=$7,notes=coalesce($8,notes),version=version+1 WHERE id=$1`, id, in.Kind, in.Content, in.Target, clear, in.Deadline, status, in.Notes)
		if e != nil {
			var dbErr *pgconn.PgError
			if errors.As(e, &dbErr) && dbErr.Code == "23514" && dbErr.ConstraintName == "edu_case_fixed_kind" {
				return Delivery{}, domain.Conflict("delivery_has_case", "已有竞赛或专利记录，不能修改交付类别")
			}
			return Delivery{}, e
		}
		if e = domain.Audit(ctx, tx, a, "edu.delivery.update", "edu_service", id, "修订履约项目", d.Version+1); e != nil {
			return Delivery{}, e
		}
		return getDelivery(ctx, tx, id)
	})
}
func Assign(ctx context.Context, s *domain.Store, a core.Actor, id string, in Assignment) (Delivery, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (Delivery, error) {
		d, e := lockDelivery(ctx, tx, a.DepartmentID, id)
		if e != nil {
			return Delivery{}, e
		}
		if in.ExpectedVersion != d.Version {
			return Delivery{}, changed()
		}
		if e = eligibleTeacher(ctx, tx, d.LeadID, d.Kind, in.TeacherBindingID); e != nil {
			return Delivery{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE edu_services SET teacher_binding_id=$2,version=version+1 WHERE id=$1 AND teacher_binding_id IS DISTINCT FROM $2`, id, in.TeacherBindingID)
		if e != nil {
			return Delivery{}, e
		}
		if tag.RowsAffected() == 0 {
			return d, nil
		}
		if in.TeacherBindingID != nil {
			if e = notify(ctx, s, tx, *in.TeacherBindingID, "edu.teacher.assigned", id, d.Version+1); e != nil {
				return Delivery{}, e
			}
		}
		if e = domain.Audit(ctx, tx, a, "edu.delivery.assign", "edu_service", id, "更新任务归属", d.Version+1); e != nil {
			return Delivery{}, e
		}
		return getDelivery(ctx, tx, id)
	})
}
func GetDelivery(ctx context.Context, s *domain.Store, a core.Actor, id string) (Delivery, error) {
	return domain.Run(ctx, s, a, []string{"academic", "teacher", "advisor"}, func(tx pgx.Tx) (Delivery, error) {
		return domain.ScanJSON[Delivery](tx.QueryRow(ctx, `SELECT `+deliveryJSON+` FROM edu_delivery_scope d WHERE d.id=$1 AND d.department_id=$2 AND ($3='academic' OR d.teacher_binding_id=$4 OR edu_can_advise($4,d.student_id,false))`, id, a.DepartmentID, a.Role, a.BindingID))
	})
}
func DeliveryHistoryFor(ctx context.Context, s *domain.Store, a core.Actor, id string) (DeliveryHistory, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (DeliveryHistory, error) {
		return domain.ScanJSON[DeliveryHistory](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',jsonb_agg(`+deliveryJSON+` ORDER BY d.version)) FROM (SELECT f.*,p.student_id,p.advisor_id,t.user_id teacher_id,coalesce(f.status=ANY(c.completed_statuses),false) completed FROM edu_revisions r CROSS JOIN LATERAL jsonb_populate_record(NULL::edu_services,r.snapshot) f JOIN edu_plan_scope p ON p.lead_id=f.lead_id LEFT JOIN role_bindings t ON t.id=f.teacher_binding_id LEFT JOIN edu_current_policy c ON c.department_id=p.department_id WHERE r.resource='service' AND r.id=$1 AND p.department_id=$2) d GROUP BY d.id`, id, a.DepartmentID))
	})
}
