package identity

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
	"yanmingtong/backend/internal/inbox"
)

type WorkIdentity struct {
	core.Binding
	PendingCount *int   `json:"pendingCount,omitempty"`
	PendingLabel string `json:"pendingLabel"`
	UnreadCount  int    `json:"unreadCount"`
}

func bindingChoice(row idstore.ActiveBindingsRow) core.Binding {
	return core.Binding{ID: row.BindingID, DepartmentID: row.DepartmentID, DepartmentName: row.DepartmentName,
		DepartmentCode: row.DepartmentCode, Role: row.Role, MajorName: row.MajorName, MajorCode: row.MajorCode}
}

func hasOtherWorkBinding(rows []idstore.ActiveBindingsRow, id string) bool {
	for _, row := range rows {
		if row.WorkIdentity && row.BindingID != id {
			return true
		}
	}
	return false
}

func directEmployee(current Session) bool {
	return !current.MustChangePassword && !current.SystemAdmin && !current.SystemPreview && !current.DepartmentPreview && current.PreviewAdminID == "" &&
		current.Actor.Role != "student" && current.Actor.Role != "guest"
}

func workDenied() error {
	return core.Fail(403, "inactive_binding", "该工作身份不可用或已失效，请重新加载岗位列表。")
}

// AuthorizeEmployee checks a direct staff session inside the caller's transaction.
// The caller still has to check the required role and business assignment.
func (s *Service) AuthorizeEmployee(ctx context.Context, tx pgx.Tx, current Session) error {
	token, ok := parseToken(current.Token)
	if !ok {
		return unauthenticated()
	}
	return s.lockEmployee(ctx, tx, current, token, false)
}

func (s *Service) lockEmployee(ctx context.Context, tx pgx.Tx, current Session, token tokenMaterial, rotate bool) error {
	if !directEmployee(current) {
		return workDenied()
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE preview_grants, system_administrators IN SHARE MODE`); err != nil {
		return err
	}
	if err := core.CheckActive(ctx, tx, current.Actor); err != nil {
		return err
	}
	return s.lockSession(ctx, tx, current, token, current.Actor, rotate)
}

func (s *Service) WorkIdentities(ctx context.Context, current Session) ([]WorkIdentity, error) {
	var result []WorkIdentity
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.AuthorizeEmployee(ctx, tx, current); err != nil {
			return err
		}
		rows, err := s.q.WithTx(tx).ActiveBindings(ctx, current.Actor.UserID)
		if err != nil {
			return err
		}
		result = make([]WorkIdentity, 0, len(rows))
		for _, row := range rows {
			if !row.WorkIdentity {
				continue
			}
			a := core.Actor{UserID: current.Actor.UserID, BindingID: row.BindingID, DepartmentID: row.DepartmentID, Role: row.Role}
			counts, err := inbox.WorkCounts(ctx, tx, a)
			if err != nil {
				return err
			}
			result = append(result, WorkIdentity{Binding: bindingChoice(row), PendingCount: counts.Pending,
				PendingLabel: counts.Label, UnreadCount: counts.Unread})
		}
		return nil
	})
	return result, err
}

func (s *Service) SwitchWorkIdentity(ctx context.Context, current Session, requested string) (string, time.Time, error) {
	old, ok := parseToken(current.Token)
	if !ok {
		return "", time.Time{}, unauthenticated()
	}
	a := current.Actor
	next := newToken()
	var expires time.Time
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.lockEmployee(ctx, tx, current, old, true); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		rows, err := q.ActiveBindings(ctx, a.UserID)
		if err != nil {
			return err
		}
		var from, target idstore.ActiveBindingsRow
		for _, row := range rows {
			if row.WorkIdentity && row.BindingID == a.BindingID {
				from = row
			}
			if row.WorkIdentity && strings.EqualFold(row.BindingID, requested) {
				target = row
			}
		}
		if from.BindingID == "" || target.BindingID == "" {
			return workDenied()
		}
		if target.BindingID == from.BindingID {
			return core.Fail(409, "already_active", "已在使用该工作身份。")
		}
		until, err := q.RotateWorkIdentity(ctx, idstore.RotateWorkIdentityParams{
			OldHash: old.hash(), NewHash: next.hash(), UserID: a.UserID, CurrentID: a.BindingID, TargetID: target.BindingID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return unauthenticated()
		}
		if err != nil {
			return err
		}
		expires = until.Time
		if err = q.RememberWorkIdentity(ctx, idstore.RememberWorkIdentityParams{UserID: a.UserID, BindingID: target.BindingID}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, a, "session.switch", "role_binding", target.BindingID,
			from.DepartmentName+" / "+from.Role+" → "+target.DepartmentName+" / "+target.Role, 1)
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return next.encode(), expires, nil
}
