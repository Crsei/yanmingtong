package administration

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

type contractAccessInput struct {
	bindingInput
	Enabled  *bool
	Revision int64
}

func (s *Service) contractAccess(ctx context.Context, tx pgx.Tx, in contractAccessInput, reason string) error {
	if in.Enabled == nil || !registrationID(in.ID) || !registrationID(in.Binding) {
		return rejected("请选择在岗员工的具体岗位和合同导入权限。")
	}
	if err := in.lock(ctx, tx, "contractAccess"); err != nil {
		return err
	}
	var code, role string
	var enabled bool
	var revision int64
	err := tx.QueryRow(ctx, `SELECT d.code,b.role,b.enabled,b.revision FROM acq_contract_import_bindings b
 JOIN departments d ON d.id=b.department_id WHERE b.binding_id=$1 AND b.user_id=$2 FOR SHARE OF d`, in.Binding, in.ID).
		Scan(&code, &role, &enabled, &revision)
	if err != nil {
		return err
	}
	if enabled == *in.Enabled || revision != in.Revision {
		return stale()
	}
	err = tx.QueryRow(ctx, `INSERT INTO acq_contract_import_access(binding_id,enabled,revision) VALUES($1,$2,1)
 ON CONFLICT(binding_id) DO UPDATE SET enabled=excluded.enabled,revision=acq_contract_import_access.revision+1
 RETURNING revision`, in.Binding, *in.Enabled).Scan(&revision)
	if err != nil {
		return err
	}
	if err := summarize(ctx, tx, in.name+" · "+code+" · "+role+" · 批量导入合同"); err != nil {
		return err
	}
	action := "contract.import.revoke"
	if *in.Enabled {
		action = "contract.import.grant"
	}
	return core.Audit(ctx, tx, core.Actor{}, action, "role_binding", in.Binding, reason, revision)
}

// A navigation hint and early upload gate only. The write rechecks both the
// exact session and its permission in the transaction that stores the files.
func (s *Service) CanImportContracts(ctx context.Context, session identity.Session) (bool, error) {
	if session.MustChangePassword || session.SystemPreview || session.PreviewAdminID != "" {
		return false, nil
	}
	if session.SystemAdmin {
		return true, nil
	}
	a := session.Actor
	var enabled bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM acq_contract_import_bindings
 WHERE binding_id=$1 AND user_id=$2 AND department_id=$3 AND role=$4 AND enabled)`, a.BindingID, a.UserID, a.DepartmentID, a.Role).Scan(&enabled)
	return enabled, err
}

func (r *importRun) authorizeContractEmployee(ctx context.Context, tx pgx.Tx) error {
	// AuthorizeEmployee holds the account and binding FOR SHARE. Permission
	// changes lock that same account FOR UPDATE before changing the override.
	if err := r.auth.AuthorizeEmployee(ctx, tx, r.session); err != nil {
		return err
	}
	a := r.session.Actor
	var department string
	if err := tx.QueryRow(ctx, `SELECT id FROM departments WHERE id=$1 FOR SHARE`, a.DepartmentID).Scan(&department); err != nil {
		return err
	}
	var revision int64
	err := tx.QueryRow(ctx, `SELECT revision FROM acq_contract_import_bindings
 WHERE binding_id=$1 AND user_id=$2 AND department_id=$3 AND role=$4 AND enabled`, a.BindingID, a.UserID, a.DepartmentID, a.Role).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Fail(403, "contract_import_forbidden", "当前岗位未获批量导入合同权限。")
	}
	if err != nil {
		return err
	}
	// Even a revoke followed by a re-grant invalidates an earlier preview.
	r.resolved = append(r.resolved, "contract-access:"+strconv.FormatInt(revision, 10))
	return nil
}
