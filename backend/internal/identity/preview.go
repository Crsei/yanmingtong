package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

func (s *Service) PreviewTargets(ctx context.Context, current Session) ([]idstore.PreviewTargetsRow, error) {
	if current.SystemPreview || current.SystemAdmin || current.DepartmentAdmin || current.PreviewAdminID == "" {
		return nil, core.Fail(403, "preview_forbidden", "仅本地演示身份可切换演示账号")
	}
	return s.q.PreviewTargets(ctx, current.PreviewAdminID)
}

// SwitchPreview keeps the password-authenticated owner and the original expiry.
// Lock the grants and both accounts before the session, like password resets.
func (s *Service) SwitchPreview(ctx context.Context, current Session, target string) (string, time.Time, error) {
	if current.SystemPreview || current.SystemAdmin || current.DepartmentAdmin {
		return "", time.Time{}, core.Fail(403, "preview_forbidden", "仅本地演示身份可切换演示账号")
	}
	previous, ok := parseToken(current.Token)
	if !ok || current.PreviewAdminID == "" {
		return "", time.Time{}, unauthenticated()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	grant, err := q.LockPreviewTarget(ctx, idstore.LockPreviewTargetParams{AdminID: current.PreviewAdminID, TargetID: target})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, core.Fail(403, "preview_forbidden", "该演示身份未授权或已失效")
	}
	if err != nil {
		return "", time.Time{}, err
	}
	token := newToken()
	expires, err := q.RotatePreview(ctx, idstore.RotatePreviewParams{NewHash: token.hash(), OldHash: previous.hash(), TargetID: target})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, unauthenticated()
	}
	if err != nil {
		return "", time.Time{}, err
	}
	owner := core.Actor{UserID: grant.AdminUserID, BindingID: current.PreviewAdminID, DepartmentID: grant.AdminDepartmentID, Role: grant.AdminRole}
	if err := core.Audit(ctx, tx, owner, "session.preview", "role_binding", target, "切换本地只读预览身份", 1); err != nil {
		return "", time.Time{}, err
	}
	return token.encode(), expires.Time, tx.Commit(ctx)
}
