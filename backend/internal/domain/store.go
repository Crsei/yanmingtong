// Package domain shares transactional identity and attachment checks across business modules.
package domain

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/inbox"
)

type Store struct {
	DB   *pgxpool.Pool
	Jobs *inbox.Service
}

func NotFound() *core.Problem {
	return core.Fail(404, "not_found", "记录不存在或不在当前身份范围内")
}
func Invalid(field string) *core.Problem {
	p := core.Fail(422, "invalid_input", "输入不符合要求")
	p.Fields = map[string]string{field: "值无效或缺失"}
	return p
}
func Conflict(code, reason string) *core.Problem { return core.Fail(409, code, reason) }
func Run[T any](ctx context.Context, s *Store, a core.Actor, roles []string, fn func(pgx.Tx) (T, error)) (T, error) {
	var zero T
	if !slices.Contains(roles, a.Role) {
		return zero, core.Fail(403, "forbidden", "当前身份无权执行此操作")
	}
	tx, err := core.BeginTx(ctx, s.DB)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback(ctx)
	if err = core.CheckActive(ctx, tx, a); err != nil {
		return zero, err
	}
	v, err := fn(tx)
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, NotFound()
	}
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(ctx); err != nil {
		return zero, err
	}
	return v, nil
}
func ScanJSON[T any](row pgx.Row) (T, error) {
	var v T
	var raw []byte
	err := row.Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, NotFound()
	}
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err
}
func Audit(ctx context.Context, tx pgx.Tx, a core.Actor, action, objectType, id, reason string, version int64) error {
	return core.Audit(ctx, tx, a, action, objectType, id, reason, version)
}

// A confirmed attachment is not a bearer capability. A writer must still hold
// the scope of the persisted business parent. Sales originals use the separate
// lead-bound verifier in files, never this general-purpose workflow path.
func RequireFile(ctx context.Context, tx pgx.Tx, a core.Actor, purpose, resourceID, fileID string) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM private_files f JOIN file_upload_keys k USING(id)
 WHERE f.id=$1 AND f.purpose=$2 AND f.workflow_resource_id=$3 AND f.verified_department_id=$4 AND (
 (k.binding_id=$5 AND k.user_id=$6 AND CASE f.purpose
 WHEN 'task_evidence' THEN $7='teacher' AND edu_task_access(f.workflow_resource_id,$5)
 WHEN 'student_material' THEN $7='student' AND EXISTS(SELECT 1 FROM edu_student_accounts e WHERE e.student_id=f.workflow_resource_id AND e.user_id=$6 AND e.department_id=$4)
 WHEN 'library_material' THEN $7='academic' AND f.workflow_resource_id=$4
 WHEN 'finance_evidence' THEN f.workflow_resource_id=$6 AND $7 IN ('teacher','finance','director') ELSE false END)
 OR (f.purpose='library_material' AND $7='academic' AND f.workflow_resource_id=$4)
 OR (f.purpose='finance_evidence' AND $7='finance' AND fin_file_access(f.id,$5))))`, fileID, purpose, resourceID, a.DepartmentID, a.BindingID, a.UserID, a.Role).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return NotFound()
	}
	return nil
}
