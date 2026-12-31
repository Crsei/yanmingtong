package administration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

// Department and major codes are durable references on approved workbooks.
// A rename must still match the version of the name shown to the operator.
type unitInput struct{ Parent, Code, Name, OldName string }

func (s *Service) unit(ctx context.Context, tx pgx.Tx, in unitInput, reason string) error {
	if !unitCode.MatchString(in.Code) || !validText(in.Name, 128) || in.Name == in.OldName {
		return rejected("请核对部门或专业的名称与编码，名称不能与原名称相同。")
	}
	kind, action := "department", "create"
	if in.Parent != "" {
		kind = "major"
	}
	if in.OldName != "" {
		action = "rename"
	}
	var id string
	var err error
	switch {
	case kind == "major" && action == "create":
		err = tx.QueryRow(ctx, `INSERT INTO majors(department_id,code,name) SELECT id,$2,$3 FROM departments WHERE code=$1 RETURNING id::text`, in.Parent, in.Code, in.Name).Scan(&id)
	case kind == "major":
		err = tx.QueryRow(ctx, `UPDATE majors SET name=$3 WHERE department_id=(SELECT id FROM departments WHERE code=$1) AND code=$2 AND name=$4 AND NOT EXISTS(SELECT FROM edu_major_heads h WHERE h.major_id=majors.id) RETURNING id::text`, in.Parent, in.Code, in.Name, in.OldName).Scan(&id)
	case action == "create":
		err = tx.QueryRow(ctx, `INSERT INTO departments(code,name) VALUES($1,$2) RETURNING id::text`, in.Code, in.Name).Scan(&id)
	default:
		err = tx.QueryRow(ctx, `UPDATE departments SET name=$2 WHERE code=$1 AND name=$3 RETURNING id::text`, in.Code, in.Name, in.OldName).Scan(&id)
	}
	if err != nil {
		return err
	}
	label := strings.TrimPrefix(in.Parent+"/"+in.Code, "/") + " · "
	if in.OldName != "" {
		label += in.OldName + " → "
	}
	if err = summarize(ctx, tx, label+in.Name); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, kind+"."+action, kind, id, reason, 1)
}

type position struct {
	Department, Major, Role, Title string
	Qualifications                 []string
	AdvisorAccess                  []string
	Until                          *time.Time
}

func (p position) grant(ctx context.Context, tx pgx.Tx) (identity.GrantSpec, error) {
	g := identity.GrantSpec{Department: p.Department, MajorCode: p.Major, Role: p.Role}
	if p.Until != nil {
		g.ValidUntil = *p.Until
	}
	switch p.Role {
	case "director", "academic", "finance", "sales", "blogger", "editor":
		if p.Major != "" {
			return g, rejected("只有教师和学管可按专业授权。")
		}
	case "teacher", "advisor":
	default:
		return g, rejected("请选择员工岗位；学生账号须通过学生登录核验。")
	}
	if p.Title != "" && !validText(p.Title, 80) {
		return g, rejected("公司职务须在 80 个字符以内。")
	}
	if len(p.Qualifications) != 0 && p.Role != "teacher" {
		return g, rejected("只有课任老师可以授予授课资格。")
	}
	if len(p.AdvisorAccess) != 0 && p.Role != "advisor" {
		return g, rejected("只有学管岗位可以授予建档、派师能力。")
	}
	// Do not let Provision/Grant implicitly create a misspelled department.
	err := tx.QueryRow(ctx, `SELECT name FROM departments WHERE code=$1 FOR UPDATE`, p.Department).Scan(&g.DepartmentName)
	if err == nil && p.Major != "" {
		err = tx.QueryRow(ctx, `SELECT name FROM majors WHERE department_id=(SELECT id FROM departments WHERE code=$1) AND code=$2 FOR UPDATE`, p.Department, p.Major).Scan(&g.MajorName)
	}
	return g, err
}

// Provision and grant use the outer transaction, so invalid qualifications
// roll back the account, binding, title and all audit records together.
func (p position) configure(ctx context.Context, tx pgx.Tx, binding, reason string) error {
	if p.Title != "" {
		if _, err := tx.Exec(ctx, `UPDATE role_bindings SET title=$2 WHERE id=$1`, binding, strings.TrimSpace(p.Title)); err != nil {
			return err
		}
	}
	for i, capability := range p.AdvisorAccess {
		if slices.Contains(p.AdvisorAccess[:i], capability) {
			return rejected("学管能力不能重复。")
		}
		if err := setAdvisorAccess(ctx, tx, binding, capability, true, 0, reason); err != nil {
			return err
		}
	}
	for i, kind := range p.Qualifications {
		if slices.Contains(p.Qualifications[:i], kind) {
			return rejected("授课资格不能重复。")
		}
		if _, err := tx.Exec(ctx, `CALL edu_set_teacher_eligibility($1::uuid,$2::text,true,$3::text)`, binding, kind, reason); err != nil {
			return err
		}
	}
	return nil
}

func (p position) scope() string {
	s := p.Department + " · " + p.Role
	if p.Title != "" {
		s += " · " + strings.TrimSpace(p.Title)
	}
	if p.Major != "" {
		s += " · " + p.Major
	}
	if p.Until != nil {
		s += " · 至 " + p.Until.Format(time.RFC3339)
	}
	return s
}

type newAccount struct {
	position
	Name, Identifier, Password string
}

func (s *Service) create(ctx context.Context, tx pgx.Tx, in newAccount, reason string) error {
	g, err := in.grant(ctx, tx)
	if err != nil {
		return err
	}
	in.Name, in.Identifier = strings.TrimSpace(in.Name), strings.TrimSpace(in.Identifier)
	if err = lockEmployeeName(ctx, tx, in.Name); err != nil {
		return err
	}
	if in.Identifier == "" {
		taken, err := employeeNameTaken(ctx, tx, in.Name, "")
		if err != nil {
			return err
		}
		if taken {
			return rejected(duplicateEmployee)
		}
		in.Identifier, err = newEmployeeNumber(in.Name)
		if err != nil {
			return err
		}
	}
	if err = summarize(ctx, tx, in.Name+" · "+in.scope()); err != nil {
		return err
	}
	accounts, err := s.auth.ProvisionTemporary(ctx, []identity.AccountSpec{{DisplayName: in.Name, Identifiers: []string{in.Identifier}, Password: in.Password, Grants: []identity.GrantSpec{g}}}, reason)
	if err != nil {
		return err
	}
	return in.configure(ctx, tx, accounts[0].Bindings[0].BindingID, reason)
}

type target struct {
	ID          string
	Version     int64
	login, name string
}

// Both desks must protect the entire account, including bindings other than
// the one holding a system or preview grant.
func (in *target) lock(ctx context.Context, tx pgx.Tx, action string) error {
	var disabled, preview, systemAdmin bool
	err := tx.QueryRow(ctx, `SELECT i.normalized,u.display_name,u.disabled_at IS NOT NULL,
		EXISTS(SELECT FROM preview_grants g JOIN role_bindings b ON b.id=g.admin_binding_id WHERE b.user_id=u.id),
		EXISTS(SELECT FROM system_administrators a JOIN role_bindings b ON b.id=a.binding_id WHERE b.user_id=u.id)
		FROM users u JOIN login_identifiers i ON u.id=i.user_id WHERE u.id=$1 AND u.version=$2
		ORDER BY i.namespace,i.normalized LIMIT 1 FOR UPDATE OF u`, in.ID, in.Version).Scan(&in.login, &in.name, &disabled, &preview, &systemAdmin)
	if err != nil {
		return err
	}
	if systemAdmin {
		return rejected("系统管理员账号不可在管理台修改。请本人修改密码，或通过本机账号命令恢复。")
	}
	if preview {
		return rejected("预览入口与员工账号隔离，请通过本机演示配置维护。")
	}
	if disabled != (action == "enable") && action != "revoke" {
		return stale()
	}
	return nil
}

func (s *Service) disable(ctx context.Context, tx pgx.Tx, in target, reason string) error {
	if err := in.lock(ctx, tx, "disable"); err != nil {
		return err
	}
	if err := summarize(ctx, tx, in.name); err != nil {
		return err
	}
	_, err := s.auth.Disable(ctx, in.login, reason)
	return err
}

type passwordInput struct {
	target
	Password string
}

func (s *Service) rotate(ctx context.Context, tx pgx.Tx, in passwordInput, action, reason string) error {
	if err := in.lock(ctx, tx, action); err != nil {
		return err
	}
	if err := summarize(ctx, tx, in.name); err != nil {
		return err
	}
	_, err := s.auth.ResetTemporary(ctx, in.login, in.Password, reason)
	return err
}

func (s *Service) reset(ctx context.Context, tx pgx.Tx, in passwordInput, reason string) error {
	return s.rotate(ctx, tx, in, "reset", reason)
}

func (s *Service) enable(ctx context.Context, tx pgx.Tx, in passwordInput, reason string) error {
	// Re-enabling rotates the password atomically. Previously issued
	// credentials and cookies never become valid again.
	if err := s.rotate(ctx, tx, in, "enable", reason); err != nil {
		return err
	}
	var version int64
	if err := tx.QueryRow(ctx, `UPDATE users SET disabled_at=NULL,version=version+1 WHERE id=$1 RETURNING version`, in.ID).Scan(&version); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "account.enable", "user", in.ID, reason, version)
}

type renameInput struct {
	target
	Name string
}

func (s *Service) rename(ctx context.Context, tx pgx.Tx, in renameInput, reason string) error {
	if err := in.lock(ctx, tx, "rename"); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := lockEmployeeName(ctx, tx, in.Name); err != nil {
		return err
	}
	if !validText(in.Name, 128) || in.name == in.Name {
		return rejected("请填写与原姓名不同的有效姓名。")
	}
	if err := summarize(ctx, tx, in.name+" → "+in.Name); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET display_name=$2,version=version+1 WHERE id=$1`, in.ID, in.Name); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "account.rename", "user", in.ID, reason, in.Version+1)
}

type grantInput struct {
	target
	position
}

func (s *Service) grant(ctx context.Context, tx pgx.Tx, in grantInput, reason string) error {
	if err := in.lock(ctx, tx, "grant"); err != nil {
		return err
	}
	if in.Department == "" {
		// Several jobs in one department are unambiguous. Never use a
		// historical grant, the operator's department or an arbitrary first row.
		var count int
		err := tx.QueryRow(ctx, `SELECT count(DISTINCT b.department_id),coalesce(min(d.code),'')
			FROM employee_work_bindings b JOIN departments d ON d.id=b.department_id
			WHERE b.user_id=$1`, in.ID).Scan(&count, &in.Department)
		if err != nil {
			return err
		}
		if count != 1 {
			return rejected("无法确定唯一在岗部门，请选择本次授权的部门。")
		}
	}
	return s.addPosition(ctx, tx, in, reason)
}

func (s *Service) addPosition(ctx context.Context, tx pgx.Tx, in grantInput, reason string) error {
	g, err := in.position.grant(ctx, tx)
	if err != nil {
		return err
	}
	if err = summarize(ctx, tx, in.name+" · "+in.scope()); err != nil {
		return err
	}
	_, grant, err := s.auth.Grant(ctx, in.login, g, reason)
	if err != nil {
		return err
	}
	return in.configure(ctx, tx, grant.BindingID, reason)
}

type bindingInput struct {
	target
	Binding string
}

func (s *Service) revoke(ctx context.Context, tx pgx.Tx, in bindingInput, reason string) error {
	if err := in.lock(ctx, tx, "revoke"); err != nil {
		return err
	}
	var scope string
	err := tx.QueryRow(ctx, `UPDATE role_bindings b SET valid_until=statement_timestamp() FROM departments d
		WHERE b.id=$1 AND b.user_id=$2 AND d.id=b.department_id AND b.valid_from<statement_timestamp()
		AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
		RETURNING d.code||' · '||b.role||coalesce(' · '||(SELECT code FROM majors WHERE id=b.major_id),'')`, in.Binding, in.ID).Scan(&scope)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE binding_id=$1 OR preview_admin_binding_id=$1 OR system_target_binding_id=$1`, in.Binding); err != nil {
		return err
	}
	if err = summarize(ctx, tx, in.name+" · "+scope); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "binding.revoke", "role_binding", in.Binding, reason, 2)
}

type qualificationInput struct {
	bindingInput
	Kind     string
	Revision int64
	Enabled  bool
}

func (s *Service) qualify(ctx context.Context, tx pgx.Tx, in qualificationInput, reason string) error {
	if err := in.lock(ctx, tx, "qualify"); err != nil {
		return err
	}
	var revision int64
	var wasEnabled bool
	err := tx.QueryRow(ctx, `SELECT coalesce(e.revision,0),coalesce(e.enabled,false) FROM edu_active_bindings b
		LEFT JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.kind=$3
		WHERE b.id=$1 AND b.user_id=$2 AND b.role='teacher' FOR UPDATE OF b`, in.Binding, in.ID, in.Kind).Scan(&revision, &wasEnabled)
	if err != nil {
		return err
	}
	if revision != in.Revision || wasEnabled == in.Enabled {
		return stale()
	}
	if err = summarize(ctx, tx, in.name); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `CALL edu_set_teacher_eligibility($1::uuid,$2::text,$3::boolean,$4::text)`, in.Binding, in.Kind, in.Enabled, reason)
	return err
}

type payeeInput struct {
	target
	Department, Kind string
}

func (s *Service) payee(ctx context.Context, tx pgx.Tx, in payeeInput, reason string) error {
	if err := in.lock(ctx, tx, "payee"); err != nil {
		return err
	}
	if err := summarize(ctx, tx, fmt.Sprintf("%s · %s · %s", in.name, in.Department, in.Kind)); err != nil {
		return err
	}
	var uid string
	err := tx.QueryRow(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref)
			SELECT d.id,b.user_id,$3,$4 FROM departments d JOIN edu_active_bindings b ON b.department_id=d.id
			WHERE d.code=$1 AND b.user_id=$2 AND b.role NOT IN ('guest','student') AND ($3<>'teacher' OR b.role='teacher')
			ORDER BY b.id LIMIT 1 FOR SHARE OF b RETURNING user_id::text`, in.Department, in.ID, in.Kind, reason).Scan(&uid)
	return err
}
