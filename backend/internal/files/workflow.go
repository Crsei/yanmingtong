package files

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

func (s *Service) StartWorkflow(ctx context.Context, a core.Actor, purpose, resourceID, dept, filename, mime, sum string, size int64, key string) (Upload, error) {
	id, e := uuid.Parse(resourceID)
	if e != nil || id == uuid.Nil {
		return Upload{}, notFound()
	}
	if purpose == "promotion_image" && mime != "image/png" && mime != "image/jpeg" {
		return Upload{}, invalid("contentType", "宣发配图仅支持 PNG 和 JPEG。")
	}
	target := uploadTarget{purpose: purpose, resourceID: id.String()}
	return s.start(ctx, a, target, dept, filename, mime, sum, size, key)
}
func authorizeWorkflowWrite(ctx context.Context, tx pgx.Tx, a core.Actor, t uploadTarget) error {
	var e error
	var ok bool
	switch t.purpose {
	case "task_evidence":
		if a.Role != "teacher" {
			break
		}
		// Use the same lock order as reassignment and eligibility changes. A fresh
		// final predicate observes a concurrent revoke before authorizing any bytes.
		var lead string
		e = tx.QueryRow(ctx, `SELECT p.lead_id::text FROM edu_plans p JOIN edu_services d USING(lead_id) WHERE d.id=$1 AND p.department_id=$2 FOR SHARE OF p`, t.resourceID, a.DepartmentID).Scan(&lead)
		if e == nil {
			_, e = tx.Exec(ctx, `SELECT id FROM edu_services WHERE id=$1 FOR SHARE`, t.resourceID)
		}
		if e == nil {
			_, e = tx.Exec(ctx, `SELECT e.binding_id FROM edu_teacher_eligibility e JOIN edu_services d ON d.kind=e.kind WHERE d.id=$1 AND e.binding_id=$2 FOR SHARE OF e`, t.resourceID, a.BindingID)
		}
		if e == nil {
			e = tx.QueryRow(ctx, `SELECT edu_task_access($1,$2)`, t.resourceID, a.BindingID).Scan(&ok)
		}
	case "student_material":
		if a.Role != "student" {
			break
		}
		e = tx.QueryRow(ctx, `SELECT true FROM edu_student_accounts WHERE student_id=$1 AND department_id=$2 AND user_id=$3 FOR SHARE`, t.resourceID, a.DepartmentID, a.UserID).Scan(&ok)
	case "promotion_image":
		ok = a.Role == "blogger" && t.resourceID == a.UserID
	case "library_material":
		ok = a.Role == "academic" && t.resourceID == a.DepartmentID
	case "announcement":
		ok = (a.Role == "academic" || a.Role == "finance" || a.Role == "director") && t.resourceID == a.DepartmentID
	case "finance_evidence":
		ok = (a.Role == "finance" || a.Role == "teacher" || a.Role == "director") && t.resourceID == a.UserID
	default:
		return invalid("purpose", "Unknown attachment purpose.")
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return notFound()
	}
	if e != nil {
		return e
	}
	if !ok {
		return notFound()
	}
	return nil
}
func authorizeWorkflowRead(ctx context.Context, tx pgx.Tx, a core.Actor, id uuid.UUID, t uploadTarget) error {
	var ok bool
	var e error
	switch t.purpose {
	case lessonEvidencePurpose, "task_evidence":
		if t.purpose == lessonEvidencePurpose && a.Role == "director" {
			return lockLessonEvidence(ctx, tx, a, t)
		}
		// Attendance is not a shared teaching material. Only the original
		// uploader and finance on a submitted claim can open the image.
		e = tx.QueryRow(ctx, `SELECT
			($4='teacher' AND $6='task_evidence' AND edu_task_access($2,$5)
			 AND EXISTS(SELECT FROM file_upload_keys WHERE id=$1 AND binding_id=$5))
			OR EXISTS (
				SELECT FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id
				WHERE d.department_id=$3 AND (CASE WHEN $6='task_evidence' THEN l.delivery_id ELSE l.student_id END)=$2
				AND ($1=l.proof_file_id OR ($4='finance' AND $1=l.attendance_file_id))
				AND CASE $4::text
					WHEN 'teacher' THEN d.teacher_binding_id=$5
					WHEN 'academic' THEN true
					WHEN 'advisor' THEN d.advisor_binding_id=$5 AND edu_can_advise($5,l.student_id,true)
					WHEN 'finance' THEN EXISTS(SELECT FROM fin_claims c WHERE c.kind='lesson' AND c.source_id=l.id
						AND c.department_id=$3 AND c.state<>'draft')
					ELSE false END
			)`, id, t.resourceID, a.DepartmentID, a.Role, a.BindingID, t.purpose).Scan(&ok)
	case "student_material":
		e = tx.QueryRow(ctx, `SELECT edu_student_file_access($1,$2) OR EXISTS (SELECT FROM edu_student_accounts WHERE student_id=$3 AND department_id=$4 AND user_id=$5 AND $6::text='student')`, id, a.BindingID, t.resourceID, a.DepartmentID, a.UserID, a.Role).Scan(&ok)
	case "promotion_image":
		if a.Role == "blogger" && t.resourceID == a.UserID {
			e = tx.QueryRow(ctx, `SELECT true FROM file_upload_keys WHERE id=$1 AND user_id=$2 AND binding_id=$3`, id, a.UserID, a.BindingID).Scan(&ok)
		}
	case "library_material":
		e = tx.QueryRow(ctx, `SELECT $3::text='academic' OR edu_library_access($1,$2)`, id, a.BindingID, a.Role).Scan(&ok)
	case "announcement":
		e = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT FROM department_announcement_files f
			JOIN department_announcement_access a USING (announcement_id)
			WHERE f.file_id=$1 AND a.department_id=$2 AND a.user_id=$3 AND a.binding_id=$4 AND a.role=$5
		)`, id, a.DepartmentID, a.UserID, a.BindingID, a.Role).Scan(&ok)
	case "finance_evidence":
		e = tx.QueryRow(ctx, `SELECT (k.binding_id=$2 AND k.user_id=$3) OR fin_file_access(k.id,$2) FROM file_upload_keys k WHERE k.id=$1`, id, a.BindingID, a.UserID).Scan(&ok)
		if e == nil && !ok && (a.Role == "teacher" || a.Role == "director" || a.Role == "finance") {
			if a.Role == "director" {
				if err := checkSystem(ctx, tx, a); err != nil {
					return err
				}
			}
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM fin_non_hourly_records n WHERE $1 IN (n.proof_file_id,n.attendance_file_id)
			 AND ((n.department_id=$2 AND ($3 IN ('finance','director') OR ($3='teacher' AND n.employee_id=$4)))
			 OR ($3='director' AND EXISTS(SELECT FROM system_workspace_owners o WHERE o.binding_id=$5 AND o.system_admin))))`,
				id, a.DepartmentID, a.Role, a.UserID, a.BindingID).Scan(&ok)
		}
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return notFound()
	}
	if e != nil {
		return e
	}
	if !ok {
		return notFound()
	}
	return nil
}
