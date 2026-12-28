package administration

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/identity"
)

func (r *importRun) unitRow(v map[string]string) (string, bool, error) {
	dept, major := v["部门编码"], v["专业编码"]
	summary := dept + " · " + v["部门名称"]
	if major != "" {
		summary += " / " + major + " · " + v["专业名称"]
	}
	skipped := true
	for _, in := range []unitInput{{Code: dept, Name: v["部门名称"]}, {Parent: dept, Code: major, Name: v["专业名称"]}} {
		if in.Code == "" {
			continue
		}
		var name string
		var err error
		if in.Parent == "" {
			r.field = "部门名称"
			err = r.tx.QueryRow(r.ctx, `SELECT name FROM departments WHERE code=$1 FOR UPDATE`, in.Code).Scan(&name)
		} else {
			r.field = "专业名称"
			err = r.tx.QueryRow(r.ctx, `SELECT m.name FROM majors m JOIN departments d ON m.department_id=d.id WHERE d.code=$1 AND m.code=$2 FOR UPDATE OF m`, dept, major).Scan(&name)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			skipped = false
			if err = r.unit(r.ctx, r.tx, in, importReason); err != nil {
				return "", false, err
			}
		} else if err != nil {
			return "", false, err
		} else if name != in.Name {
			return "", false, rejected("该编码对应另一名称。请核对后填写，不通过导入更名。")
		}
	}
	return summary, skipped, nil
}

func (r *importRun) employeeRow(v map[string]string) (string, bool, error) {
	r.field = "姓名"
	if err := lockEmployeeName(r.ctx, r.tx, v["姓名"]); err != nil {
		return "", false, err
	}
	r.field = "登录标识"
	raw := v["登录标识"]
	automatic := raw == ""
	if automatic {
		var err error
		raw, err = r.rosterIdentifier(v["姓名"])
		if err != nil {
			return "", false, err
		}
	}
	login, ok := identity.ImportIdentifier(raw)
	if !ok {
		return "", false, rejected("请填写有效的工号、邮箱或手机号。")
	}
	uid, name, disabled, err := login.Lookup(r.ctx, r.tx)
	if err != nil {
		return "", false, err
	}
	r.duplicateName, err = employeeNameTaken(r.ctx, r.tx, v["姓名"], uid)
	if err != nil {
		return "", false, err
	}
	if automatic && r.duplicateName {
		return "", false, rejected(duplicateEmployee)
	}
	if disabled || uid != "" && name != v["姓名"] {
		return "", false, rejected("该标识已停用或对应其他姓名，不能覆盖现有账号。")
	}
	pos := position{Department: v["部门编码"], Major: v["专业编码"], Role: v["role"], Title: v["公司职务"]}
	if v["授课资格代码"] != "" {
		pos.Qualifications = strings.Split(v["授课资格代码"], ";")
	}
	if v["学管权限代码"] != "" {
		pos.AdvisorAccess = strings.Split(v["学管权限代码"], ";")
	}
	r.field = "系统岗位"
	grant, err := pos.grant(r.ctx, r.tx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, rejected("部门或专业不存在，请先填「部门与专业」。")
	}
	if err != nil {
		return "", false, err
	}
	label := raw
	if automatic && uid == "" {
		label = "姓名登录，自动分配备用工号"
	} else if automatic {
		label = "已按原导入记录匹配：" + raw
	}
	summary := fmt.Sprintf("%s · %s（%s） · %s", pos.Department, v["姓名"], label, v["系统岗位"])
	for _, key := range []string{"公司职务", "专业编码", "授课资格", "学管权限"} {
		if v[key] != "" {
			summary += " · " + key + "：" + v[key]
		}
	}
	if uid != "" {
		// Never grant an additional role or reset a password on an identifier match.
		var binding string
		var kinds, rights []string
		err = r.tx.QueryRow(r.ctx, `SELECT b.id::text,
		 ARRAY(SELECT kind FROM edu_teacher_eligibility WHERE binding_id=b.id AND enabled ORDER BY kind),
		 ARRAY(SELECT capability FROM edu_advisor_access WHERE binding_id=b.id AND enabled ORDER BY capability)
		 FROM role_bindings b JOIN edu_active_bindings active ON active.id=b.id
		 JOIN departments d ON d.id=b.department_id LEFT JOIN majors m ON m.id=b.major_id
		 WHERE b.user_id=$1 AND d.code=$2 AND b.role=$3 AND coalesce(m.code,'')=$4 AND b.title=$5 FOR SHARE OF b`,
			uid, pos.Department, pos.Role, pos.Major, pos.Title).Scan(&binding, &kinds, &rights)
		slices.Sort(pos.Qualifications)
		slices.Sort(pos.AdvisorAccess)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (!slices.Equal(kinds, pos.Qualifications) || !slices.Equal(rights, pos.AdvisorAccess)) {
			return "", false, rejected("已有账号的部门、岗位、职务、专业或权限不一致。请在「员工与权限」核实，不通过导入改权。")
		}
		if err != nil {
			return "", false, err
		}
		r.remember(binding)
		return summary, true, nil
	}
	if err := checkDepartmentPosition(r.ctx, r.tx, r.session, pos); err != nil {
		return "", false, err
	}
	r.newAccounts++
	if r.newAccounts > 100 {
		return "", false, rejected("一批最多新建 100 名员工，请拆分工作簿。")
	}
	if err := summarize(r.ctx, r.tx, summary); err != nil {
		return "", false, err
	}
	uid, err = login.Create(r.ctx, r.tx, v["姓名"], importReason, false, r.input.Digest != "")
	if err != nil {
		return "", false, err
	}
	if automatic {
		if _, err = r.tx.Exec(r.ctx, `INSERT INTO employee_import_names(name_key,user_id) VALUES(lower($1),$2)`, v["姓名"], uid); err != nil {
			return "", false, err
		}
	}
	_, binding, err := r.auth.Grant(r.ctx, raw, grant, importReason)
	if err != nil {
		return "", false, err
	}
	if err := pos.configure(r.ctx, r.tx, binding.BindingID, importReason); err != nil {
		return "", false, err
	}
	r.created[binding.BindingID] = true
	return summary, false, nil
}

func (r *importRun) employeeID(raw string) (string, error) {
	var uid string
	if login, ok := identity.ImportIdentifier(raw); ok {
		var disabled bool
		var err error
		uid, _, disabled, err = login.Lookup(r.ctx, r.tx)
		if err != nil {
			return "", err
		}
		if disabled {
			return "", rejected("没有找到在用员工，请核对登录标识。")
		}
	}
	if uid == "" {
		if err := lockEmployeeName(r.ctx, r.tx, raw); err != nil {
			return "", err
		}
		var err error
		uid, err = identity.EmployeeByName(r.ctx, r.tx, raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", rejected("没有找到唯一在岗员工。请检查姓名是否重名，或改填工号、手机号、邮箱。")
		}
		if err != nil {
			return "", err
		}
	}
	return uid, nil
}

// A login may have multiple active bindings. Do not arbitrarily choose an
// appointment (especially a cross-department sales or blogger assignment).
func (r *importRun) binding(raw, role, department, major string) (string, error) {
	if raw == "" {
		return "", nil
	}
	uid, err := r.employeeID(raw)
	if err != nil {
		return "", err
	}
	var ids []string
	err = r.tx.QueryRow(r.ctx, `SELECT ARRAY(SELECT b.id::text FROM edu_entry_bindings b
	 JOIN departments d ON d.id=b.department_id LEFT JOIN majors m ON m.id=b.major_id
	 WHERE b.user_id=$1 AND b.role=$2 AND ($2 IN ('sales','blogger') OR (d.code=$3 AND (b.major_id IS NULL OR m.code=$4))) LIMIT 2 FOR SHARE OF b)`,
		uid, role, department, major).Scan(&ids)
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", rejected("未匹配到唯一有效岗位，请核对角色、所属部门与专业范围。")
	}
	if err := checkDepartmentBinding(r.ctx, r.tx, r.session, ids[0]); err != nil {
		return "", err
	}
	r.remember(ids[0])
	return ids[0], nil
}

type enrollment struct {
	dept, student, plan, major, name                   string
	advisor, sales, blogger, classType, target, status string
}

func (r *importRun) enrollment(department, code string) (enrollment, error) {
	var e enrollment
	var count int
	err := r.tx.QueryRow(r.ctx, `SELECT d.id::text,s.id::text,s.customer_name,coalesce(s.sales_binding_id::text,''),coalesce(s.blogger_binding_id::text,''),
	 (SELECT count(*) FROM edu_plans p WHERE p.student_id=s.id)
	 FROM departments d JOIN acq_students s ON s.department_id=d.id WHERE d.code=$1 AND lower(s.student_code)=lower($2) FOR UPDATE OF s`,
		department, code).Scan(&e.dept, &e.student, &e.name, &e.sales, &e.blogger, &count)
	if errors.Is(err, pgx.ErrNoRows) {
		return enrollment{}, nil
	}
	if err != nil {
		return e, err
	}
	if count != 1 {
		return e, rejected("该学号没有唯一服务计划，请到「学生与授课」核对后指定计划。")
	}
	err = r.tx.QueryRow(r.ctx, `SELECT p.lead_id::text,coalesce(m.code,''),coalesce(p.advisor_binding_id::text,''),p.class_type,p.target_school,p.service_status
	 FROM edu_plans p LEFT JOIN majors m ON m.id=p.major_id WHERE p.student_id=$1 AND p.department_id=$2 FOR UPDATE OF p`, e.student, e.dept).
		Scan(&e.plan, &e.major, &e.advisor, &e.classType, &e.target, &e.status)
	return e, err
}

func (r *importRun) studentRow(v map[string]string) (string, bool, error) {
	in := studentInput{Department: v["部门编码"], Code: v["学号"], Name: v["学生姓名"], Major: v["专业编码"], ClassType: v["班型"], TargetSchool: v["目标院校"], ServiceStatus: v["服务状态"]}
	summary := in.Department + " · " + in.Name + "（" + in.Code + "）"
	for _, link := range []struct {
		field, role string
		dest        *string
	}{{"学管登录标识", "advisor", &in.AdvisorID}, {"销售登录标识", "sales", &in.SalesID}, {"博主登录标识", "blogger", &in.BloggerID}} {
		if v[link.field] == "" {
			continue
		}
		r.field = link.field
		id, err := r.binding(v[link.field], link.role, in.Department, in.Major)
		if err != nil {
			return "", false, err
		}
		*link.dest = id
		summary += " · " + strings.TrimSuffix(link.field, "登录标识") + "：" + v[link.field]
	}
	r.field = "学号"
	e, err := r.enrollment(in.Department, in.Code)
	if err != nil {
		return "", false, err
	}
	if e.student != "" {
		if e.name != in.Name || e.major != in.Major || e.advisor != in.AdvisorID || e.sales != in.SalesID || e.blogger != in.BloggerID || e.classType != in.ClassType || e.target != in.TargetSchool || e.status != in.ServiceStatus {
			return "", false, rejected("当前学号对应的姓名、服务资料或人员归属不同，不能覆盖。已有学生只补课次时，请仅填「授课」。")
		}
		r.remember(e.student, e.plan)
		return summary, true, nil
	}
	r.field = "部门编码 / 专业编码"
	if err = r.student(r.ctx, r.tx, in, importReason); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, rejected("部门或专业不存在，请先填写「部门与专业」。")
		}
		return "", false, err
	}
	e, err = r.enrollment(in.Department, in.Code)
	if err != nil {
		return "", false, err
	}
	r.created[e.plan] = true
	return summary, false, nil
}
