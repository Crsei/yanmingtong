package identity

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

type Service struct {
	pool     *pgxpool.Pool
	q        *idstore.Queries
	kdfSlots chan struct{}
	attempts atomic.Uint64
}

func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: idstore.New(pool), kdfSlots: make(chan struct{}, 2)}
}

type Session struct {
	Actor                       core.Actor
	DisplayName, DepartmentName string
	MajorName, MajorCode        string
	CanSwitchIdentity           bool
	CSRFToken, Token            string
	ExpiresAt                   time.Time
	PreviewAdminID              string // Original binding, never inferred from the active business role.
	MustChangePassword          bool
	SystemAdmin                 bool // Applies to the chosen binding only, never to a preview session.
	DepartmentAdmin             bool // Direct department manager only; mutually exclusive with SystemAdmin.
	SystemPreview, RoleOnly     bool
	DepartmentPreview           bool       // A read-only overlay limited to SystemOwner's department.
	PreviewStudentID            string     // Roster-only preview; never a login binding.
	SystemOwner                 core.Actor // Only set during system workspace preview.
}

func invalidCredentials() error {
	return core.Fail(401, "invalid_credentials", "登录标识或密码错误")
}
func unauthenticated() error { return core.Fail(401, "unauthenticated", "请重新登录") }

func selectBinding(rows []idstore.ActiveBindingsRow, requested string) (idstore.ActiveBindingsRow, error) {
	var none idstore.ActiveBindingsRow
	if requested == "" && len(rows) == 1 {
		return rows[0], nil
	}
	if requested == "" && len(rows) > 1 {
		// Automatic choice must not strand an account that also has a login-only role.
		var preferred idstore.ActiveBindingsRow
		for _, row := range rows {
			if !row.WorkIdentity {
				preferred = none
				break
			}
			if row.Preferred {
				preferred = row
			}
		}
		if preferred.BindingID != "" {
			return preferred, nil
		}
		p := core.Fail(409, "binding_required", "请选择本次登录使用的身份")
		p.Bindings = make([]core.Binding, len(rows))
		for i, row := range rows {
			p.Bindings[i] = bindingChoice(row)
		}
		return none, p
	}
	for _, row := range rows {
		if strings.EqualFold(row.BindingID, requested) {
			return row, nil
		}
	}
	return none, core.Fail(403, "inactive_binding", "无权使用该身份")
}

func (s *Service) Login(ctx context.Context, raw, password, bindingID, previousToken, remoteIP string) (Session, error) {
	var none Session
	if strings.TrimSpace(raw) == "" || password == "" || len(raw) > 512 || len(password) > MaxPasswordBytes {
		p := core.Fail(422, "invalid_input", "请检查登录标识和密码")
		p.Fields = map[string]string{}
		if strings.TrimSpace(raw) == "" || len(raw) > 512 {
			p.Fields["identifier"] = "请输入有效的登录标识"
		}
		if password == "" || len(password) > MaxPasswordBytes {
			p.Fields["password"] = "请输入有效的密码"
		}
		return none, p
	}
	a, err := s.reserve(ctx, raw, remoteIP, "")
	if err != nil {
		return none, err
	}
	hash := a.credentials.PasswordHash
	if a.credentials.UserID == "" {
		hash = dummyHash
	}
	verified, err := s.verify(ctx, hash, password)
	if err != nil {
		return none, err
	}
	if !verified || a.credentials.UserID == "" {
		return none, invalidCredentials()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return none, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	// Reset/disable lock this same row exclusively before updating the hash
	// and revoking sessions. An old password can never issue a post-reset token.
	u, err := q.LockEnabledCredentials(ctx, a.credentials.UserID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.PasswordHash != hash) {
		return none, invalidCredentials()
	}
	if err != nil {
		return none, err
	}
	if a.employeeName != "" {
		// The name may have changed or become ambiguous during password verification.
		uid, err := EmployeeByName(ctx, tx, a.employeeName)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && uid != a.credentials.UserID {
			return none, invalidCredentials()
		}
		if err != nil {
			return none, err
		}
	}
	if err = a.refund(ctx, q); err != nil {
		return none, err
	}
	rows, err := q.ActiveBindings(ctx, a.credentials.UserID)
	if err != nil {
		return none, err
	}
	if u.MustChangePassword {
		for i := range rows {
			rows[i].Preferred = false
		}
	}
	binding, choiceErr := selectBinding(rows, bindingID)
	if choiceErr != nil {
		if err = tx.Commit(ctx); err != nil {
			return none, err
		}
		return none, choiceErr
	}
	actor := core.Actor{UserID: a.credentials.UserID, BindingID: binding.BindingID, DepartmentID: binding.DepartmentID, Role: binding.Role}
	token := newToken()
	issued, err := q.IssueSession(ctx, idstore.IssueSessionParams{TokenHash: token.hash(), BindingID: actor.BindingID, UserID: actor.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, core.Fail(403, "inactive_binding", "该身份已失效")
	}
	if err != nil {
		return none, err
	}
	if previous, ok := parseToken(previousToken); ok {
		id, err := q.RemovePreviousSession(ctx, previous.hash())
		if err == nil {
			err = core.Audit(ctx, tx, actor, "session.rotate", "session", id, "新登录替换原会话", 2)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return none, err
		}
	}
	canSwitch := !u.MustChangePassword && binding.WorkIdentity && hasOtherWorkBinding(rows, binding.BindingID)
	if canSwitch && !binding.Preferred {
		if err = q.RememberWorkIdentity(ctx, idstore.RememberWorkIdentityParams{UserID: actor.UserID, BindingID: actor.BindingID}); err != nil {
			return none, err
		}
	}
	if err = core.Audit(ctx, tx, actor, "session.login", "session", issued.SessionID, "密码验证并选择有效身份", 1); err != nil {
		return none, err
	}
	if err = tx.Commit(ctx); err != nil {
		return none, err
	}
	session := Session{Actor: actor, DisplayName: u.DisplayName, DepartmentName: binding.DepartmentName,
		MajorName: binding.MajorName, MajorCode: binding.MajorCode, CanSwitchIdentity: canSwitch,
		Token: token.encode(), CSRFToken: token.csrf(), ExpiresAt: issued.ExpiresAt.Time, MustChangePassword: u.MustChangePassword}
	if binding.PreviewAdmin {
		session.PreviewAdminID = binding.BindingID
	} else {
		session.SystemAdmin, session.DepartmentAdmin = issued.SystemAdmin, issued.DepartmentAdmin
	}
	return session, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (Session, error) {
	t, ok := parseToken(token)
	if !ok {
		return Session{}, unauthenticated()
	}
	return authenticate(ctx, s.q, t, token)
}

func authenticate(ctx context.Context, q *idstore.Queries, t tokenMaterial, token string) (Session, error) {
	r, err := q.FindSession(ctx, t.hash())
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, unauthenticated()
	}
	if err != nil {
		return Session{}, err
	}
	session := Session{
		Actor:       core.Actor{UserID: r.UserID, BindingID: r.BindingID, DepartmentID: r.DepartmentID, Role: r.Role},
		DisplayName: r.DisplayName, DepartmentName: r.DepartmentName, CSRFToken: t.csrf(), Token: token, ExpiresAt: r.ExpiresAt.Time,
		PreviewAdminID: r.PreviewAdminID, MustChangePassword: r.MustChangePassword,
		SystemAdmin: r.SystemAdmin && r.PreviewAdminID == "", DepartmentAdmin: r.DepartmentAdmin && r.PreviewAdminID == "",
	}
	if directEmployee(session) {
		session.CanSwitchIdentity = r.OtherWorkIdentity
		session.MajorName, session.MajorCode = r.MajorName, r.MajorCode
	}
	if r.SystemPreview {
		session.SystemOwner = session.Actor
		session.SystemPreview, session.DepartmentPreview, session.RoleOnly = true, r.DepartmentAdmin, r.RoleOnly
		session.PreviewStudentID = r.WorkspaceStudentID
		session.Actor = core.Actor{UserID: r.WorkspaceUserID, BindingID: r.WorkspaceBindingID, DepartmentID: r.WorkspaceDepartmentID, Role: r.WorkspaceRole}
		session.DepartmentName, session.DisplayName = r.WorkspaceDepartmentName, r.WorkspaceDisplayName
	}
	return session, nil
}

// Lock after the user and binding. A fresh statement after any lock wait must
// still project exactly the same principal, privileges and preview target.
func (s *Service) lockSession(ctx context.Context, tx pgx.Tx, current Session, t tokenMaterial, owner core.Actor, rotate bool) error {
	const row = `SELECT 1 FROM sessions s WHERE token_hash=$1 AND user_id=$2 AND binding_id=$3 AND preview_admin_binding_id IS NULL
		AND ($4::boolean OR EXISTS (SELECT FROM employee_work_bindings b WHERE b.id=s.binding_id AND b.user_id=s.user_id))`
	query := row + ` FOR SHARE OF s`
	if rotate {
		query = row + ` FOR UPDATE OF s`
	}
	var present int
	err := tx.QueryRow(ctx, query, t.hash(), owner.UserID, owner.BindingID, current.SystemAdmin || current.SystemPreview).Scan(&present)
	if errors.Is(err, pgx.ErrNoRows) {
		return unauthenticated()
	}
	if err != nil {
		return err
	}
	live, err := authenticate(ctx, s.q.WithTx(tx), t, current.Token)
	if err != nil {
		return err
	}
	if live.Actor != current.Actor || live.SystemOwner != current.SystemOwner || live.SystemAdmin != current.SystemAdmin ||
		live.DepartmentAdmin != current.DepartmentAdmin || live.DepartmentPreview != current.DepartmentPreview ||
		live.SystemPreview != current.SystemPreview || live.RoleOnly != current.RoleOnly || live.PreviewAdminID != current.PreviewAdminID ||
		live.PreviewStudentID != current.PreviewStudentID || live.MustChangePassword != current.MustChangePassword || live.CSRFToken != current.CSRFToken {
		return unauthenticated()
	}
	return nil
}

func (s *Service) Logout(ctx context.Context, token string, a core.Actor) error {
	t, ok := parseToken(token)
	if !ok {
		return unauthenticated()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Keep the same user-before-session lock order as reset/disable. The
	// audit foreign keys also take locks on the authenticated identity.
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return err
	}
	id, err := s.q.WithTx(tx).RemoveActorSession(ctx, idstore.RemoveActorSessionParams{TokenHash: t.hash(), UserID: a.UserID, BindingID: a.BindingID})
	if errors.Is(err, pgx.ErrNoRows) {
		return unauthenticated()
	}
	if err != nil {
		return err
	}
	if err = core.Audit(ctx, tx, a, "session.logout", "session", id, "用户登出", 2); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
