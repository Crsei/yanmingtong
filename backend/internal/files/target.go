package files

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"yanmingtong/backend/internal/core"
)

const (
	materialPurpose       = "department_material"
	originalPurpose       = "contract_original"
	receiptPurpose        = "sales_receipt"
	lessonEvidencePurpose = "lesson_evidence"
)

type uploadTarget struct {
	purpose, leadID, resourceID, departmentID string
}

func getTarget(ctx context.Context, tx pgx.Tx, a core.Actor, fileID uuid.UUID) (uploadTarget, error) {
	var t uploadTarget
	err := tx.QueryRow(ctx, `SELECT purpose, COALESCE(lead_id::text,''), COALESCE(workflow_resource_id::text,''), requested_department_id::text
		FROM private_files WHERE id=$1 AND (
			(purpose<>'lesson_evidence' AND requested_department_id=$2
			 AND (purpose='announcement' OR ($3::text<>'editor' AND (purpose='promotion_image')=($3::text='blogger')))
			 AND (purpose NOT IN ('contract_original','sales_receipt') OR $3::text IN ('sales','finance')))
			OR (purpose='finance_evidence' AND $3::text IN ('director','teacher','finance') AND EXISTS (
				SELECT FROM fin_non_hourly_records n WHERE $1 IN (n.proof_file_id,n.attendance_file_id)
				AND (n.department_id=$2 OR $3::text='director')))
			OR (purpose='lesson_evidence' AND (
				(requested_department_id=$2 AND $3::text IN ('teacher','academic','advisor','finance'))
				OR ($3::text='director' AND (
					EXISTS (SELECT FROM file_upload_keys WHERE id=$1 AND user_id=$4 AND binding_id=$5)
					OR EXISTS (SELECT FROM edu_admin_lessons l WHERE l.student_id=workflow_resource_id
						AND $1 IN (l.proof_file_id,l.attendance_file_id))
				))
			))
		)`, fileID, a.DepartmentID, a.Role, a.UserID, a.BindingID).Scan(&t.purpose, &t.leadID, &t.resourceID, &t.departmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uploadTarget{}, notFound()
	}
	return t, err
}

type systemAuthorizationKey struct{}

// WithSystemAuthorization carries the direct login's transaction-scoped session
// check. A director binding alone is never authority over lesson evidence.
func WithSystemAuthorization(ctx context.Context, check func(context.Context, pgx.Tx) error) context.Context {
	return context.WithValue(ctx, systemAuthorizationKey{}, check)
}

func checkSystem(ctx context.Context, tx pgx.Tx, a core.Actor) error {
	check, _ := ctx.Value(systemAuthorizationKey{}).(func(context.Context, pgx.Tx) error)
	if a.Role != "director" || check == nil {
		return notFound()
	}
	return check(ctx, tx)
}

// AuthorizeSystem pins the exact owner in this transaction. Only the global
// owner may select a student outside the binding's own department.
func lockLessonEvidence(ctx context.Context, tx pgx.Tx, a core.Actor, t uploadTarget) error {
	if err := checkSystem(ctx, tx, a); err != nil {
		return err
	}
	var binding string
	err := tx.QueryRow(ctx, `SELECT o.binding_id::text FROM system_workspace_owners o CROSS JOIN acq_students s
		WHERE o.binding_id=nullif(current_setting('ymt.system_binding',true),'')::uuid
		AND o.binding_id=$1 AND o.user_id=$2 AND o.department_id=$3
		AND s.id=$4 AND s.department_id=$5 AND (o.system_admin OR s.department_id=o.department_id)
		FOR SHARE OF s`, a.BindingID, a.UserID, a.DepartmentID, t.resourceID, t.departmentID).Scan(&binding)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound()
	}
	return err
}

func requireSales(a core.Actor) error {
	if a.Role != "sales" {
		return core.Fail(403, "forbidden", "This operation requires the lead's sales binding.")
	}
	return nil
}

// Take the parent lock before the file lock, in the same order as signing.
func lockSalesLead(ctx context.Context, tx pgx.Tx, a core.Actor, leadID string) (bool, error) {
	if err := requireSales(a); err != nil {
		return false, err
	}
	var signed bool
	err := tx.QueryRow(ctx, `SELECT status='已签单' FROM acq_leads
		WHERE id=$1 AND department_id=$2 AND (sales_id=$3 OR responsible_id=$3)
		AND NOT EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id
		 WHERE c.lead_id=$1 AND c.binding_id<>$4) FOR SHARE`, leadID, a.DepartmentID, a.UserID, a.BindingID).Scan(&signed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, notFound()
	}
	return signed, err
}

func leadSigned() error {
	return core.Fail(409, "lead_signed", "Cannot attach a new original to a signed lead.")
}

// RequireContractOriginal authorizes the specific verified attachment inside
// the signing transaction. Neither an upload URL nor a file ID proves access.
func (s *Service) RequireContractOriginal(ctx context.Context, tx pgx.Tx, a core.Actor, leadID, fileID string) error {
	return s.requireSalesFile(ctx, tx, a, leadID, fileID, originalPurpose)
}
func (s *Service) RequireSalesReceipt(ctx context.Context, tx pgx.Tx, a core.Actor, leadID, fileID string) error {
	return s.requireSalesFile(ctx, tx, a, leadID, fileID, receiptPurpose)
}
func (s *Service) requireSalesFile(ctx context.Context, tx pgx.Tx, a core.Actor, leadID, fileID, purpose string) error {
	if err := requireSales(a); err != nil {
		return err
	}
	lead, err := uuid.Parse(leadID)
	if err != nil {
		return notFound()
	}
	file, err := uuid.Parse(fileID)
	if err != nil {
		return notFound()
	}
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return err
	}
	var ready bool
	err = tx.QueryRow(ctx, `SELECT f.verified_department_id IS NOT NULL
		FROM acq_leads l JOIN private_files f ON f.lead_id=l.id AND f.requested_department_id=l.department_id
		JOIN file_upload_keys k ON k.id=f.id AND k.user_id=$3
  WHERE l.id=$1 AND l.department_id=$2 AND (l.sales_id=$3 OR l.responsible_id=$3) AND f.id=$4 AND f.purpose=$5
		FOR SHARE OF l,f`, lead, a.DepartmentID, a.UserID, file, purpose).Scan(&ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound()
	}
	if err != nil {
		return err
	}
	if !ready {
		return core.Fail(409, "original_not_ready", "Complete the contract original upload before signing.")
	}
	return nil
}
