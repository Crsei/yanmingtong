package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

// All interactive credential operations share the service's Argon2 memory budget.
func (s *Service) passwordHash(ctx context.Context, password string) (string, error) {
	select {
	case s.kdfSlots <- struct{}{}:
		defer func() { <-s.kdfSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return hashPassword(password), nil
}

func (s *Service) verify(ctx context.Context, hash, password string) (bool, error) {
	select {
	case s.kdfSlots <- struct{}{}:
		defer func() { <-s.kdfSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return verifyPassword(hash, password), nil
}

func (s *Service) ChangePassword(ctx context.Context, session Session, oldPassword, newPassword, remoteIP string) error {
	if session.PreviewAdminID != "" {
		return core.Fail(403, "preview_read_only", "全局预览不能修改密码")
	}
	token, ok := parseToken(session.Token)
	if !ok {
		return unauthenticated()
	}
	if oldPassword == "" || len(oldPassword) > MaxPasswordBytes {
		return inputError("请输入有效的当前密码")
	}
	if !validNewPassword(newPassword) {
		return inputError("新密码至少 12 个字符且不超过 1024 字节")
	}
	if newPassword == oldPassword {
		return inputError("新密码不能与当前密码相同")
	}
	actor := session.Actor
	a, err := s.reserve(ctx, "", remoteIP, actor.UserID)
	if err != nil {
		return err
	}
	verified, err := s.verify(ctx, a.credentials.PasswordHash, oldPassword)
	if err != nil {
		return err
	}
	if !verified {
		return core.Fail(422, "incorrect_password", "当前密码不正确，请重新输入")
	}
	hash, err := s.passwordHash(ctx, newPassword)
	if err != nil {
		return err
	}

	// Never hold locks during either KDF. Recheck both the exact credential and
	// the live session after locking, so a concurrent reset, logout or change wins.
	tx, err := core.BeginTx(ctx, s.pool)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	current, err := q.LockPasswordSession(ctx, idstore.LockPasswordSessionParams{
		UserID: actor.UserID, BindingID: actor.BindingID, TokenHash: token.hash(),
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != a.credentials.PasswordHash) {
		return unauthenticated()
	}
	if err != nil {
		return err
	}
	if err = a.refund(ctx, q); err != nil {
		return err
	}
	version, err := q.ResetPassword(ctx, idstore.ResetPasswordParams{UserID: actor.UserID, PasswordHash: hash, MustChangePassword: false})
	if err != nil {
		return err
	}
	if err = revokeSessions(ctx, tx, q, actor, actor.UserID, "account.change_password", "本人修改密码并撤销所有会话", version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
