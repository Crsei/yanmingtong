package files

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"yanmingtong/backend/internal/core"
)

const (
	materialPurpose = "department_material"
	originalPurpose = "contract_original"
)

type uploadTarget struct {
	purpose, leadID, resourceID string
}

func getTarget(ctx context.Context, tx pgx.Tx, a core.Actor, fileID uuid.UUID) (uploadTarget, error) {
	var t uploadTarget
	err := tx.QueryRow(ctx, `SELECT purpose, COALESCE(lead_id::text,''), COALESCE(workflow_resource_id::text,'') FROM private_files
		WHERE id=$1 AND requested_department_id=$2
		AND (purpose='announcement' OR ($3::text<>'editor' AND (purpose='promotion_image')=($3::text='blogger')))
		AND (purpose<>'contract_original' OR $3::text IN ('sales','finance'))`, fileID, a.DepartmentID, a.Role).Scan(&t.purpose, &t.leadID, &t.resourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uploadTarget{}, notFound()
	}
	return t, err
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
		WHERE id=$1 AND department_id=$2 AND sales_id=$3 FOR SHARE`, leadID, a.DepartmentID, a.UserID).Scan(&signed)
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
		JOIN file_upload_keys k ON k.id=f.id AND k.user_id=l.sales_id
		WHERE l.id=$1 AND l.department_id=$2 AND l.sales_id=$3 AND f.id=$4 AND f.purpose='contract_original'
		FOR SHARE OF l,f`, lead, a.DepartmentID, a.UserID, file).Scan(&ready)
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
