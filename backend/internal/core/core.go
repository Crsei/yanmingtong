// Package core defines the request identity and policy primitives shared by B0 services.
package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type Actor struct {
	UserID, BindingID, DepartmentID, Role string
}

type Binding struct {
	ID             string `json:"id"`
	DepartmentID   string `json:"departmentId"`
	DepartmentName string `json:"departmentName"`
	DepartmentCode string `json:"departmentCode"`
	Role           string `json:"role"`
	MajorName      string `json:"majorName,omitempty"`
	MajorCode      string `json:"majorCode,omitempty"`
}

type Problem struct {
	Status   int
	Code     string
	Message  string
	Fields   map[string]string
	Bindings []Binding
}

func Fail(status int, code, message string) *Problem {
	return &Problem{Status: status, Code: code, Message: message}
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

// CheckActive locks the grant and account until the caller's business mutation commits.
// An operation never borrows another one of the same user's departmental bindings.
func CheckActive(ctx context.Context, tx pgx.Tx, a Actor) error {
	if err := checkBinding(ctx, tx, a); err != nil {
		return err
	}
	// Scope reads, writes, and dependent views to this exact academic grant.
	// SET LOCAL expires at transaction end, including on pooled connections.
	if a.Role == "academic" {
		_, err := tx.Exec(ctx, `SELECT set_config('ymt.academic_binding',$1,true) FROM departments WHERE id=$2 FOR SHARE`, a.BindingID, a.DepartmentID)
		return err
	}
	return nil
}

func checkBinding(ctx context.Context, tx pgx.Tx, a Actor) error {
	if preview, ok := ctx.Value(systemPreviewKey{}).(systemPreview); ok {
		return preview.check(ctx, tx, a)
	}
	var ok int
	err := tx.QueryRow(ctx, `SELECT 1 FROM users u JOIN role_bindings b ON b.user_id = u.id
		WHERE u.id=$1 AND b.id=$2 AND b.department_id=$3 AND b.role=$4
		AND u.disabled_at IS NULL AND b.valid_from <= statement_timestamp()
		AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp()) FOR SHARE OF u,b`,
		a.UserID, a.BindingID, a.DepartmentID, a.Role).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return Fail(http.StatusUnauthorized, "inactive_binding", "登录身份已失效")
	}
	return err
}

func Audit(ctx context.Context, tx pgx.Tx, a Actor, action, objectType, objectID, reason string, version int64) error {
	if preview, ok := ctx.Value(systemPreviewKey{}).(systemPreview); ok {
		a = preview.owner
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_log (actor_id,binding_id,role,action,object_type,object_id,reason,version)
		VALUES (NULLIF($1::text,'')::uuid,NULLIF($2::text,'')::uuid,NULLIF($3::text,''),$4,$5,$6,$7,$8)`,
		a.UserID, a.BindingID, a.Role, action, objectType, objectID, reason, version)
	return err
}
