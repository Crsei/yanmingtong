package administration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/identity"
)

type AdvisingStudentLogin struct {
	Status              string `json:"status"`
	Version             string `json:"version,omitempty"`
	Identifier          string `json:"identifier,omitempty"`
	SuggestedIdentifier string `json:"suggestedIdentifier,omitempty"`
}

type AdvisingStudentLoginInput struct {
	Action     string `json:"action"`
	Version    string `json:"version"`
	Identifier string `json:"identifier,omitempty"`
	Password   string `json:"password"`
}

type studentLoginTarget struct {
	id, departmentID, department, name, code string
	user, binding, identifier                string
	version                                  int64
}

// Student and login identity are both part of the precondition. A replacement
// account can have the same numeric version as the one the operator reviewed.
func (t *studentLoginTarget) view() AdvisingStudentLogin {
	if t.user != "" && t.identifier == "" {
		return AdvisingStudentLogin{Status: "restricted"}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%d", t.id, t.departmentID, t.name, t.code, t.user, t.binding, t.identifier, t.version)
	v := AdvisingStudentLogin{Status: "unbound", Version: hex.EncodeToString(h.Sum(nil))}
	if t.user != "" {
		v.Status, v.Identifier = "active", t.identifier
	}
	return v
}

func (s *Service) lockStudentLogin(ctx context.Context, tx pgx.Tx, session identity.Session, t *studentLoginTarget) error {
	a := session.Actor
	admin := session.SystemAdmin || session.DepartmentAdmin
	if admin {
		if err := s.auth.AuthorizeSystem(ctx, tx, session); err != nil {
			return err
		}
	} else {
		if a.Role != "advisor" {
			return core.Fail(403, "forbidden", "当前身份不能管理学生登录账号。")
		}
		if err := s.auth.AuthorizeEmployee(ctx, tx, session); err != nil {
			return err
		}
		if _, err := advisingActor(ctx, tx, a); err != nil {
			return err
		}
	}
	// Match studentProfile and stu_bind_account: lock the enrollment before
	// the plan or account. A concurrent first binding cannot slip past this row.
	if err := tx.QueryRow(ctx, `SELECT s.department_id::text,d.code,s.customer_name,s.student_code
 FROM acq_students s JOIN departments d ON d.id=s.department_id
 WHERE s.id=$1 AND ($2 OR s.department_id=$3) FOR UPDATE OF s`, t.id, session.SystemAdmin, a.DepartmentID).Scan(&t.departmentID, &t.department, &t.name, &t.code); err != nil {
		return err
	}
	if !admin {
		var plan string
		if err := tx.QueryRow(ctx, `SELECT p.lead_id::text FROM edu_plans p JOIN role_bindings b ON b.id=p.advisor_binding_id
 WHERE p.student_id=$1 AND b.id=$2 AND (b.major_id IS NULL OR b.major_id=p.major_id) ORDER BY p.lead_id LIMIT 1`, t.id, a.BindingID).Scan(&plan); err != nil {
			return err
		}
		student, err := advisingPlan(ctx, tx, a, plan)
		if err != nil {
			return err
		}
		if !strings.EqualFold(student, t.id) {
			return domain.NotFound()
		}
	}
	var disabled bool
	err := tx.QueryRow(ctx, `SELECT u.id::text,u.version,u.disabled_at IS NOT NULL FROM edu_student_accounts e JOIN users u ON u.id=e.user_id
 WHERE e.student_id=$1 AND e.department_id=$2 FOR UPDATE OF e,u`, t.id, t.departmentID).Scan(&t.user, &t.version, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || disabled {
		return err
	}
	// Lock the user before checking all of its grants, not just active ones.
	// The FK locks also exclude concurrent grants on this user and binding.
	err = tx.QueryRow(ctx, `SELECT b.id::text FROM role_bindings b WHERE b.user_id=$1 AND b.role='student' AND b.department_id=$2
 AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
 AND NOT EXISTS (SELECT FROM role_bindings other WHERE other.user_id=b.user_id AND other.id<>b.id) FOR UPDATE OF b`, t.user, t.departmentID).Scan(&t.binding)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT i.normalized FROM login_identifiers i WHERE i.user_id=$1
 AND NOT EXISTS (SELECT FROM system_administrators WHERE binding_id=$2)
 AND NOT EXISTS (SELECT FROM preview_grants WHERE $2 IN (admin_binding_id,target_binding_id))
 AND NOT EXISTS (SELECT FROM fin_dividend_grants WHERE user_id=$1)
 ORDER BY i.namespace='employee' DESC,i.namespace,i.normalized LIMIT 1 FOR SHARE OF i`, t.user, t.binding).Scan(&t.identifier)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// StudentLogin reads when in is nil. Both operations resolve the account from
// the locked enrollment only, never from a client-supplied user or binding ID.
func (s *Service) StudentLogin(ctx context.Context, session identity.Session, id string, in *AdvisingStudentLoginInput) (AdvisingStudentLogin, error) {
	var out AdvisingStudentLogin
	if !registrationID(id) {
		return out, domain.NotFound()
	}
	t := studentLoginTarget{id: strings.ToLower(id)}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.lockStudentLogin(ctx, tx, session, &t); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NotFound()
			}
			return err
		}
		out = t.view()
		if in == nil {
			if _, ok := identity.ParseImportLogin(t.code, "employee"); ok && out.Status == "unbound" {
				var available bool
				if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM login_identifiers WHERE namespace='employee' AND normalized=$1)
 AND NOT EXISTS (SELECT FROM acq_students WHERE id<>$2 AND lower(student_code)=lower($1))`, strings.ToUpper(t.code), t.id).Scan(&available); err != nil {
					return err
				}
				if available {
					out.SuggestedIdentifier = t.code
				}
			}
			return nil
		}
		if out.Status == "restricted" {
			return core.Fail(403, "forbidden", "该账号不能在此办理，请联系管理员核对学生身份。")
		}
		if in.Version != out.Version {
			return stale()
		}
		ctx := core.WithTransaction(ctx, s.pool, tx)
		var reason string
		switch in.Action {
		case "create":
			if t.user != "" {
				return stale()
			}
			reason = "开通学生登录账号"
			accounts, err := s.auth.ProvisionTemporary(ctx, []identity.AccountSpec{{
				DisplayName: t.name, Identifiers: []string{in.Identifier}, Password: in.Password,
				Grants: []identity.GrantSpec{{Department: t.department, Role: "student"}},
			}}, reason)
			if err != nil {
				return err
			}
			account := accounts[0]
			t.user, t.binding, t.identifier, t.version = account.UserID, account.Bindings[0].BindingID, account.Identifier, 1
			if _, err := tx.Exec(ctx, `CALL stu_bind_account($1,$2,NULL,$3)`, t.id, t.binding, reason); err != nil {
				return err
			}
		case "reset":
			if t.user == "" {
				return stale()
			}
			if in.Identifier != "" {
				return rejected("重置临时密码不能更换登录账号。")
			}
			reason = "重置学生临时密码"
			uid, err := s.auth.ResetTemporary(ctx, t.identifier, in.Password, reason)
			if err != nil {
				return err
			}
			if uid != t.user {
				return stale()
			}
			t.version++
		default:
			return rejected("请选择开通账号或重置临时密码。")
		}
		out = t.view()
		return core.Audit(ctx, tx, session.Actor, "student.login."+in.Action, "student", t.id, reason, t.version)
	})
	if err != nil {
		return AdvisingStudentLogin{}, problem(err)
	}
	return out, nil
}
