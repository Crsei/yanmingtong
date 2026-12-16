package identity

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

// Callers authorize the operator before issuing an account command.
type GrantSpec struct {
	Department, DepartmentName string
	MajorCode, MajorName       string
	Role                       string
	ValidFrom, ValidUntil      time.Time
}

type AccountSpec struct {
	Identifiers []string
	DisplayName string
	Password    string
	Grants      []GrantSpec
}

type GrantResult struct {
	BindingID    string `json:"bindingId"`
	DepartmentID string `json:"departmentId"`
	Role         string `json:"role"`
}

type AccountResult struct {
	Identifier string        `json:"identifier"`
	UserID     string        `json:"userId"`
	Bindings   []GrantResult `json:"bindings"`
}

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,47}$`)

func inputError(message string) error { return core.Fail(422, "invalid_input", message) }
func conflict(message string) error   { return core.Fail(409, "conflict", message) }

func validName(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 128 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validRole(role string) bool {
	switch role {
	case "sales", "blogger", "academic", "advisor", "teacher", "finance", "director", "student", "editor", "guest":
		return true
	}
	return false
}

func (g GrantSpec) validate() error {
	if !codePattern.MatchString(g.Department) || (g.DepartmentName != "" && !validName(g.DepartmentName)) {
		return inputError("部门编码或名称无效")
	}
	if (g.MajorCode != "" && !codePattern.MatchString(g.MajorCode)) || (g.MajorName != "" && (g.MajorCode == "" || !validName(g.MajorName))) {
		return inputError("专业编码或名称无效")
	}
	if !validRole(g.Role) {
		return inputError("角色无效")
	}
	start := g.ValidFrom
	if start.IsZero() {
		start = time.Now()
	}
	if !g.ValidUntil.IsZero() && !g.ValidUntil.After(start) {
		return inputError("身份失效时间必须晚于生效时间")
	}
	return nil
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()} }

func addGrant(ctx context.Context, tx pgx.Tx, q *idstore.Queries, uid string, g GrantSpec, reason string) (GrantResult, error) {
	var none GrantResult
	dept, err := q.EnsureDepartment(ctx, idstore.EnsureDepartmentParams{Code: g.Department, Name: g.DepartmentName})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, conflict("该部门编码已用于其他名称")
	}
	if err != nil {
		return none, err
	}
	var major string
	if g.MajorCode != "" {
		major, err = q.EnsureMajor(ctx, idstore.EnsureMajorParams{DepartmentID: dept, Code: g.MajorCode, Name: g.MajorName})
		if errors.Is(err, pgx.ErrNoRows) {
			return none, conflict("该专业编码已用于其他名称")
		}
		if err != nil {
			return none, err
		}
	}
	id, err := q.AddBinding(ctx, idstore.AddBindingParams{UserID: uid, DepartmentID: dept, Role: g.Role, MajorID: major, ValidFrom: stamp(g.ValidFrom), ValidUntil: stamp(g.ValidUntil)})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, conflict("已存在同一范围且有效期重叠的身份")
	}
	if err != nil {
		return none, err
	}
	if err = core.Audit(ctx, tx, core.Actor{}, "binding.grant", "role_binding", id, reason, 1); err != nil {
		return none, err
	}
	return GrantResult{BindingID: id, DepartmentID: dept, Role: g.Role}, nil
}

// Provision is for isolated fixtures with an already permanent password.
func (s *Service) Provision(ctx context.Context, accounts []AccountSpec, reason string) ([]AccountResult, error) {
	return s.provision(ctx, accounts, reason, false)
}

// ProvisionTemporary creates accounts and grants atomically, requiring a
// personal password before the first use of any binding.
func (s *Service) ProvisionTemporary(ctx context.Context, accounts []AccountSpec, reason string) ([]AccountResult, error) {
	return s.provision(ctx, accounts, reason, true)
}

func (s *Service) provision(ctx context.Context, accounts []AccountSpec, reason string, temporary bool) ([]AccountResult, error) {
	if len(accounts) == 0 || !validName(reason) {
		return nil, inputError("缺少开通账号或变更原因")
	}
	ids := make([][]identifier, len(accounts))
	hashes := make([]string, len(accounts))
	for i, a := range accounts {
		if !validName(a.DisplayName) || len(a.Identifiers) == 0 || len(a.Grants) == 0 {
			return nil, inputError("开通账号需要名称、登录标识及授权身份")
		}
		if !validNewPassword(a.Password) {
			return nil, inputError("新密码至少 12 个字符且不超过 1024 字节")
		}
		for _, raw := range a.Identifiers {
			id, ok := normalize(raw)
			if !ok {
				return nil, inputError("登录标识格式无效")
			}
			ids[i] = append(ids[i], id)
		}
		for _, g := range a.Grants {
			if err := g.validate(); err != nil {
				return nil, err
			}
		}
		hash, err := s.passwordHash(ctx, a.Password)
		if err != nil {
			return nil, err
		}
		hashes[i] = hash
	}
	tx, err := core.BeginTx(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	result := make([]AccountResult, len(accounts))
	for i, a := range accounts {
		uid, err := q.NewAccount(ctx, idstore.NewAccountParams{DisplayName: a.DisplayName, PasswordHash: hashes[i], MustChangePassword: temporary})
		if err != nil {
			return nil, err
		}
		for _, id := range ids[i] {
			err = q.AddIdentifier(ctx, idstore.AddIdentifierParams{UserID: uid, Namespace: id.kind, Normalized: id.value})
			if err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					return nil, conflict("登录标识已登记")
				}
				return nil, err
			}
		}
		if err := core.Audit(ctx, tx, core.Actor{}, "account.provision", "user", uid, reason, 1); err != nil {
			return nil, err
		}
		result[i] = AccountResult{Identifier: ids[i][0].value, UserID: uid}
		for _, g := range a.Grants {
			grant, err := addGrant(ctx, tx, q, uid, g, reason)
			if err != nil {
				return nil, err
			}
			result[i].Bindings = append(result[i].Bindings, grant)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) changeAccount(ctx context.Context, raw string, change func(pgx.Tx, *idstore.Queries, idstore.LockAccountRow) error) (string, error) {
	id, ok := normalize(raw)
	if !ok {
		return "", inputError("登录标识格式无效")
	}
	tx, err := core.BeginTx(ctx, s.pool)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	u, err := q.LockAccount(ctx, idstore.LockAccountParams{Namespace: id.kind, Normalized: id.value})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", core.Fail(404, "not_found", "账号不存在")
	}
	if err != nil {
		return "", err
	}
	if err = change(tx, q, u); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return u.UserID, nil
}

func (s *Service) Grant(ctx context.Context, raw string, g GrantSpec, reason string) (string, GrantResult, error) {
	var result GrantResult
	if !validName(reason) {
		return "", result, inputError("需要变更原因")
	}
	if err := g.validate(); err != nil {
		return "", result, err
	}
	uid, err := s.changeAccount(ctx, raw, func(tx pgx.Tx, q *idstore.Queries, u idstore.LockAccountRow) error {
		if u.Disabled {
			return conflict("账号已停用")
		}
		var err error
		result, err = addGrant(ctx, tx, q, u.UserID, g, reason)
		return err
	})
	return uid, result, err
}

func revokeSessions(ctx context.Context, tx pgx.Tx, q *idstore.Queries, actor core.Actor, uid, action, reason string, version int64) error {
	if err := q.DeleteUserSessions(ctx, uid); err != nil {
		return err
	}
	return core.Audit(ctx, tx, actor, action, "user", uid, reason, version)
}

// Reset installs a permanent password for isolated fixtures only.
func (s *Service) Reset(ctx context.Context, raw, password, reason string) (string, error) {
	return s.reset(ctx, raw, password, reason, false)
}

// ResetTemporary revokes all sessions and requires a change at the next login.
func (s *Service) ResetTemporary(ctx context.Context, raw, password, reason string) (string, error) {
	return s.reset(ctx, raw, password, reason, true)
}

func (s *Service) reset(ctx context.Context, raw, password, reason string, temporary bool) (string, error) {
	if !validName(reason) || !validNewPassword(password) {
		return "", inputError("需要变更原因和至少 12 字符、不超过 1024 字节的新密码")
	}
	hash, err := s.passwordHash(ctx, password)
	if err != nil {
		return "", err
	}
	return s.changeAccount(ctx, raw, func(tx pgx.Tx, q *idstore.Queries, u idstore.LockAccountRow) error {
		if temporary && u.PreviewAdmin {
			return conflict("全局预览管理员不可自助改密，请由本机演示环境的运维人员重置")
		}
		version, err := q.ResetPassword(ctx, idstore.ResetPasswordParams{PasswordHash: hash, UserID: u.UserID, MustChangePassword: temporary})
		if err != nil {
			return err
		}
		// Resetting a disabled account does not re-enable it.
		return revokeSessions(ctx, tx, q, core.Actor{}, u.UserID, "account.reset_password", reason, version)
	})
}

func (s *Service) Disable(ctx context.Context, raw, reason string) (string, error) {
	if !validName(reason) {
		return "", inputError("需要变更原因")
	}
	return s.changeAccount(ctx, raw, func(tx pgx.Tx, q *idstore.Queries, u idstore.LockAccountRow) error {
		if u.Disabled {
			return nil
		}
		version, err := q.DisableAccount(ctx, u.UserID)
		if err != nil {
			return err
		}
		return revokeSessions(ctx, tx, q, core.Actor{}, u.UserID, "account.disable", reason, version)
	})
}
