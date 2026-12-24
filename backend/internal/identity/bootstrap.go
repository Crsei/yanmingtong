package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
)

type BootstrapInput struct {
	Code, Name, Identifier     string
	Department, DepartmentName string
	Password                   string
}

const emptyInstallation = `NOT EXISTS (SELECT FROM departments)
	AND NOT EXISTS (SELECT FROM users)
	AND NOT EXISTS (SELECT FROM role_bindings)
	AND NOT EXISTS (SELECT FROM system_administrators)`

const bootstrapAvailableSQL = `SELECT EXISTS (SELECT FROM system_bootstrap WHERE completed_at IS NULL) AND ` + emptyInstallation

// BootstrapAvailable reports whether setup is possible, not whether an installer
// has issued a code. Neither the presence nor the lifetime of a code is public.
func (s *Service) BootstrapAvailable(ctx context.Context) (bool, error) {
	var available bool
	err := s.pool.QueryRow(ctx, bootstrapAvailableSQL).Scan(&available)
	return available, err
}

func bootstrapClosed() error {
	return conflict("系统已初始化或已有部门、账号或身份，不能再次初始化")
}

// The caller already holds the singleton bootstrap row. Unlike an advisory
// lock, these locks also exclude ordinary account, import and department writes.
// NOWAIT avoids deadlocks with writers acquiring the tables in a different order.
func lockEmptyInstallation(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `LOCK TABLE users, departments, role_bindings IN SHARE ROW EXCLUSIVE MODE NOWAIT`); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			return core.Fail(409, "bootstrap_busy", "正在变更部门或账号，请稍后重试")
		}
		return err
	}
	var empty bool
	if err := tx.QueryRow(ctx, `SELECT `+emptyInstallation).Scan(&empty); err != nil {
		return err
	}
	if !empty {
		return bootstrapClosed()
	}
	return nil
}

// IssueBootstrap is for the offline installer only. Reissuing replaces the
// previous digest; the cleartext code leaves this method only after commit.
func (s *Service) IssueBootstrap(ctx context.Context) (string, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	code := newToken()
	tag, err := tx.Exec(ctx, `UPDATE system_bootstrap SET code_hash=$1, expires_at=clock_timestamp()+interval '15 minutes'
		WHERE completed_at IS NULL`, code.hash())
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", bootstrapClosed()
	}
	if err := lockEmptyInstallation(ctx, tx); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return code.encode(), nil
}

// Bootstrap atomically redeems a code, provisions the temporary credential
// and grants the one specific director binding system access.
func (s *Service) Bootstrap(ctx context.Context, in BootstrapInput) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Invalid guesses never take installation table locks or run a password KDF.
	code, valid := parseToken(in.Code)
	if valid {
		tag, err := tx.Exec(ctx, `UPDATE system_bootstrap SET code_hash=NULL, expires_at=NULL, completed_at=clock_timestamp()
			WHERE completed_at IS NULL AND code_hash=$1 AND expires_at>clock_timestamp()`, code.hash())
		if err != nil {
			return err
		}
		valid = tag.RowsAffected() == 1
	}
	if !valid {
		var available bool
		if err := tx.QueryRow(ctx, bootstrapAvailableSQL).Scan(&available); err != nil {
			return err
		}
		if !available {
			return bootstrapClosed()
		}
		return core.Fail(403, "invalid_bootstrap_code", "初始化验证码无效或已过期，请在服务器上重新生成")
	}
	if err := lockEmptyInstallation(ctx, tx); err != nil {
		return err
	}
	if !validName(in.DepartmentName) {
		return inputError("请填写有效的部门名称")
	}
	const reason = "首次初始化系统管理员及所属部门"
	account := AccountSpec{
		Identifiers: []string{in.Identifier}, DisplayName: in.Name, Password: in.Password,
		Grants: []GrantSpec{{Department: in.Department, DepartmentName: in.DepartmentName, Role: "director"}},
	}
	created, err := s.ProvisionTemporary(core.WithTransaction(ctx, s.pool, tx), []AccountSpec{account}, reason)
	if err != nil {
		return err
	}
	binding := created[0].Bindings[0]
	if _, err := tx.Exec(ctx, `INSERT INTO system_administrators (binding_id) VALUES ($1)`, binding.BindingID); err != nil {
		return err
	}
	actor := core.Actor{UserID: created[0].UserID, BindingID: binding.BindingID, DepartmentID: binding.DepartmentID, Role: binding.Role}
	if err := core.Audit(ctx, tx, actor, "system.bootstrap", "role_binding", binding.BindingID, reason, 1); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AuthorizeSystem rechecks the original token and exact active identity in the
// transaction performing the operation, not just at HTTP authentication time.
func (s *Service) AuthorizeSystem(ctx context.Context, tx pgx.Tx, session Session) error {
	if session.SystemPreview {
		return core.Fail(403, "system_admin_required", "预览身份不能办理管理业务")
	}
	_, err := s.lockWorkspace(ctx, tx, session, nil, false)
	return err
}
