package core

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type systemPreviewKey struct{}

type systemPreview struct {
	owner     Actor
	tokenHash []byte
	studentID string
}

// WithSystemPreview is for authenticated business reads only. The context
// itself is not authority: CheckActive must match the live token projection.
func WithSystemPreview(ctx context.Context, owner Actor, tokenHash []byte, studentID string) context.Context {
	return context.WithValue(ctx, systemPreviewKey{}, systemPreview{owner, tokenHash, studentID})
}

// PreviewStudentID is only for read projections after CheckActive. Bound students
// use their normal account scope; an empty value never selects a roster record.
func PreviewStudentID(ctx context.Context) string {
	p, _ := ctx.Value(systemPreviewKey{}).(systemPreview)
	return p.studentID
}

func (p systemPreview) check(ctx context.Context, tx pgx.Tx, a Actor) error {
	var active int
	err := tx.QueryRow(ctx, `SELECT 1 FROM system_workspace_sessions w
		WHERE w.token_hash=$1 AND w.owner_user_id=$2 AND w.owner_binding_id=$3 AND w.owner_department_id=$4
		AND w.user_id=$5 AND w.binding_id=$6 AND w.department_id=$7 AND w.role=$8
		AND w.student_id IS NOT DISTINCT FROM nullif($9::text,'')::uuid`,
		p.tokenHash, p.owner.UserID, p.owner.BindingID, p.owner.DepartmentID, a.UserID, a.BindingID, a.DepartmentID, a.Role, p.studentID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || p.owner.Role != "director" {
		return Fail(401, "inactive_binding", "登录身份已失效")
	}
	return err
}
