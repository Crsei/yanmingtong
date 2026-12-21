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
	return !current.MustChangePassword && !current.SystemAdmin && !current.SystemPreview && current.PreviewAdminID == "" &&
		current.Actor.Role != "student" && current.Actor.Role != "guest"
}

func workDenied() error {
	return core.Fail(403, "inactive_binding", "该工作身份不可用或已失效，请重新加载岗位列表。")
}

// Lock in the same order as password changes and revocation. The cookie, not a
// submitted user or department identifier, selects the owner of the directory.
func workBindings(ctx context.Context, tx pgx.Tx, current Session, token tokenMaterial) ([]idstore.ActiveBindingsRow, error) {
	if !directEmployee(current) {
		return nil, workDenied()
	}
	a := current.Actor
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return nil, err
	}
	var ok int
	err := tx.QueryRow(ctx, `SELECT 1 FROM sessions s JOIN employee_work_bindings b ON b.id=s.binding_id
	 JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.user_id=$2 AND s.binding_id=$3
	 AND s.expires_at>statement_timestamp() AND NOT u.must_change_password
	 AND s.preview_admin_binding_id IS NULL AND s.system_preview_owner_id IS NULL`, token.hash(), a.UserID, a.BindingID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, unauthenticated()
	}
	if err != nil {
		return nil, err
	}
	return idstore.New(tx).ActiveBindings(ctx, a.UserID)
}

func (s *Service) WorkIdentities(ctx context.Context, current Session) ([]WorkIdentity, error) {
	token, ok := parseToken(current.Token)
	if !ok {
		return nil, unauthenticated()
	}
	var result []WorkIdentity
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := workBindings(ctx, tx, current, token)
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
		rows, err := workBindings(ctx, tx, current, old)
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
		q := s.q.WithTx(tx)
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
