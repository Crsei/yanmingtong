package batch

import (
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/identity/idstore"
)

var orgNamespaces = map[string]string{"工号": "employee", "手机号": "phone", "邮箱": "email"}

var orgRoles = map[string]string{
	"销售": "sales", "博主": "blogger", "教务": "academic", "学管": "advisor", "课任老师": "teacher",
	"财务": "finance", "部门负责人": "director", "学生": "student", "内容审核": "editor", "游客": "guest",
}

func orgApproval(x *row, field string) error {
	s := strings.TrimSpace(x.get(field))
	if s == "" || s == "无" || s == "待确认" || strings.Contains(s, "待核实") || strings.Contains(s, "示例") {
		return x.fail(field, "须填写已核实的正式依据")
	}
	return nil
}

func orgApprovedAt(x *row, field string, at time.Time) error {
	cutoff, err := time.ParseInLocation("2006-01-02 15:04", x.Meta["数据截至"], x.Zone)
	if err != nil || at.IsZero() || at.After(cutoff) || at.After(time.Now()) {
		return x.fail(field, "须在数据截止时点及当前时间之前完成核准")
	}
	return nil
}

func orgLogin(x *row, field string) (identity.ImportLogin, error) {
	login, ok := identity.ParseImportLogin(x.get(field), orgNamespaces[x.get("标识类型")])
	if !ok {
		return login, x.fail(field, "登录标识无效或与标识类型不符")
	}
	return login, nil
}

func (r *run) organization() error {
	q := idstore.New(r.tx)
	if err := r.each("部门", func(x *row) (string, error) {
		if x.Key != r.code {
			return "", x.fail("部门编码", "必须与本批部门一致")
		}
		if err := orgApproval(x, "核准依据"); err != nil {
			return "", err
		}
		id, err := q.EnsureDepartment(r.ctx, idstore.EnsureDepartmentParams{Code: x.Key, Name: x.get("正式名称")})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && r.dept != "" && id != r.dept) {
			return "", x.fail("正式名称", "部门编码与现有部门不完全匹配")
		}
		if err != nil {
			return "", err
		}
		r.dept = id
		return id, nil
	}); err != nil {
		return err
	}
	if r.dept == "" {
		return core.Fail(422, "missing_department", "首次导入须提供已核准的部门及负责人身份")
	}
	if err := r.each("专业", func(x *row) (string, error) {
		if err := orgApproval(x, "核准依据"); err != nil {
			return "", err
		}
		id, err := q.EnsureMajor(r.ctx, idstore.EnsureMajorParams{DepartmentID: r.dept, Code: x.Key, Name: x.get("专业名称")})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", x.fail("专业名称", "专业编码已用于其他名称")
		}
		return id, err
	}); err != nil {
		return err
	}
	if err := r.each("人员", r.orgPerson); err != nil {
		return err
	}
	var accounts *identity.Service
	if err := r.each("岗位授权", func(x *row) (string, error) {
		if accounts == nil {
			accounts = identity.New(r.pool)
		}
		return r.orgGrant(accounts, x)
	}); err != nil {
		return err
	}
	// The department is needed to create the very binding it references.
	for _, x := range r.rows["部门"] {
		if _, err := r.actor(x.get("负责人身份号"), "director"); err != nil {
			return x.fail("负责人身份号", "须指向本部门当前有效的部门负责人身份")
		}
	}
	return r.orgAcademicRules()
}

func (r *run) orgPerson(x *row) (string, error) {
	if err := orgApproval(x, "核准依据"); err != nil {
		return "", err
	}
	status := x.get("账号状态")
	if status != "在用" && status != "停用" {
		return "", x.fail("账号状态", "待核实人员不能开通账号，请先核实")
	}
	login, err := orgLogin(x, "登录标识")
	if err != nil {
		return "", err
	}
	uid, name, disabled, err := login.Lookup(r.ctx, r.tx)
	if err != nil {
		return "", err
	}
	// Personnel numbers are global. Only a previous confirmed personnel
	// import of this same person can authorize reuse across departments.
	var known, identical bool
	err = r.tx.QueryRow(r.ctx, `SELECT count(*)>0,coalesce(bool_and(target_id=$2 AND data->>'登录标识'=$3
		AND data->>'标识类型'=$4 AND data->>'显示姓名'=$5 AND data->>'账号状态'=$6),false)
		FROM batch_rows WHERE sheet='人员' AND external_key=$1 AND NOT review_only`,
		x.Key, uid, x.get("登录标识"), x.get("标识类型"), x.get("显示姓名"), status).Scan(&known, &identical)
	if err != nil {
		return "", err
	}
	if known || uid != "" {
		if !identical || uid == "" || name != x.get("显示姓名") || disabled != (status == "停用") {
			return "", x.fail("登录标识", "已有账号或人员编号不匹配，不能按登录标识认领、改名或变更账号状态")
		}
		return uid, nil
	}
	return login.Create(r.ctx, r.tx, x.get("显示姓名"), x.get("核准依据"), status == "停用", r.commit)
}

func (r *run) orgGrant(accounts *identity.Service, x *row) (string, error) {
	if x.get("部门编码") != r.code {
		return "", x.fail("部门编码", "不能为其他部门授权")
	}
	if err := orgApproval(x, "授权依据"); err != nil {
		return "", err
	}
	uid, err := r.id("人员", x.get("人员编号"))
	if err != nil {
		return "", err
	}
	person, err := r.source("人员", x.get("人员编号"))
	if err != nil {
		return "", err
	}
	if person.get("账号状态") != "在用" {
		return "", x.fail("人员编号", "不能为停用或待核实的账号授权")
	}
	g := identity.GrantSpec{Department: r.code, Role: orgRoles[x.get("岗位")], MajorCode: x.get("专业编码"),
		ValidFrom: x.instant("生效时间"), ValidUntil: x.instant("失效时间")}
	if (x.get("范围") == "指定专业") != (g.MajorCode != "") {
		return "", x.fail("专业编码", "仅指定专业范围须填写专业编码，部门级必须留空")
	}
	if g.MajorCode != "" {
		// Other roles do not enforce a major filter in their business queries.
		if g.Role != "advisor" && g.Role != "teacher" {
			return "", x.fail("范围", "仅学管和课任老师支持专业级授权，不能扩大为部门权限")
		}
		major, err := r.id("专业", g.MajorCode)
		if err != nil {
			return "", err
		}
		err = r.tx.QueryRow(r.ctx, `SELECT name FROM majors WHERE id=$1::uuid AND department_id=$2::uuid AND code=$3 FOR SHARE`, major, r.dept, g.MajorCode).Scan(&g.MajorName)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", x.fail("专业编码", "未找到本部门已核准的专业")
		}
		if err != nil {
			return "", err
		}
	}
	if g.ValidFrom.IsZero() || (!g.ValidUntil.IsZero() && !g.ValidUntil.After(g.ValidFrom)) {
		return "", x.fail("失效时间", "失效时间必须晚于生效时间")
	}
	actual, grant, err := accounts.Grant(r.ctx, person.get("登录标识"), g, x.get("授权依据"))
	if err != nil {
		return "", err
	}
	if actual != uid || grant.DepartmentID != r.dept {
		return "", x.fail("人员编号", "账号归属或部门已变更，不能授权")
	}
	return grant.BindingID, nil
}
