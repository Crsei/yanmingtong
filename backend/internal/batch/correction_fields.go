package batch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Only fixed server-side mappings may select a column. A blank column is
// reserved for review-only entries; it must never stand in for a live write.
type correctionField struct {
	Name     string `json:"name"`
	Limit    int    `json:"limit"`
	Required bool   `json:"required"`
	Kind     string `json:"kind"`
	column   string
}

type correctionPolicy struct {
	fields []correctionField
	guide  string
}

func correctionFields(sheet string, archived bool) correctionPolicy {
	p := correctionPolicy{guide: "编号、关联关系、授权依据和附件不能改写。请按原业务流程补充核验、重新审批或追加记录。"}
	add := func(name, column string, limit int) {
		for _, tab := range templates.Sheets {
			if tab.Name != sheet {
				continue
			}
			for _, col := range tab.fields {
				if col.name == name {
					p.fields = append(p.fields, correctionField{name, limit, strings.HasPrefix(col.header, "*") || sheet == "学生档案", col.kind, column})
					return
				}
			}
		}
	}
	switch sheet {
	case "签约合同", "签约计费", "合同收款", "对账基准", "收款对象", "费用标准", "预算与义务", "费用原账", "实付原账", "付款分摊", "预计成本", "商品报价", "报价范围":
		p.guide = "合同、财务事实、价格与原始凭证已锁定。请凭原编号交财务复核；已结清费用按审批办理冲补差，规则或报价另发新版本。不得换号重导或释放历史费用锁。"
	case "人员", "岗位授权", "学生登录", "教师资格", "开放名单", "档案操作授权":
		p.guide = "身份、账号、资格及授权不能在这里修改。请核对本人和授权依据，交管理员按原流程变更、撤销或重新绑定。"
	case "周跟进", "教学进度", "授课记录", "竞赛进度", "专利进度", "跟进明细", "协同问题":
		p.guide = "跟进、进度、协同和课次保留原始报送。请在原业务中追加说明或新进度；涉及计费时先交财务核对并办理冲补差。"
	case "最终去向":
		p.guide = "请由学生在升学档案中确认去向；已归档时由获授权的经办人按归档更正或重开流程办理。"
	}
	if archived {
		switch sheet {
		case "待核实":
			add("问题说明", "", 4096)
			add("责任人", "", 128)
			add("预计确认日", "", 10)
		case "个人材料":
			add("标题", "", 1024)
		case "投递阶段":
			add("阶段说明", "", 1024)
		case "发布资料":
			add("标题", "", 512)
			add("院校或主办方", "", 512)
			add("专业或主题", "", 512)
			add("公开摘录", "", 4096)
		}
		return p
	}
	switch sheet {
	case "部门":
		add("正式名称", "name", 128)
	case "专业":
		add("专业名称", "name", 128)
	case "客户线索":
		p.guide = "仅限未签单线索。已签单请交销售与财务核对合同、学生档案和费用；归属、阶段或签约变更须走原流程。"
		add("客户姓名", "customer_name", 128)
		add("客户网名", "nickname", 128)
		add("来源说明", "source", 128)
		add("项目", "project", 128)
		add("院校及专业", "school_major", 128)
		add("报价", "quoted_amount", 23)
	case "学生档案":
		p.guide = "仅限本人确认且仍与导入记录一致的完整学籍。缺项或本人已更新时，请由学生在个人资料中填写。已绑定账号的核实名须先由管理员复核身份。"
		add("核实名", "customer_name", 128)
		add("本人就读院校", "school", 1024)
		add("当前年级", "grade", 1024)
		add("本人就读专业", "major", 1024)
	case "入学规划":
		p.guide = "更新教务当前规划并保留版本，不回写签约快照。专业、学管、服务状态和去向请在教务或升学档案中办理。"
		add("层次", "level", 128)
		add("目标院校", "target_school", 128)
		add("入学日期", "entry_date", 10)
		add("届别", "cohort", 128)
		add("班型", "class_type", 128)
	case "交付任务":
		p.guide = "更新教务当前交付并保留版本；截止日期变更会重新计算提醒。类别、状态及派师须在教务办理。"
		add("交付内容", "content", 4096)
		add("交付目标", "target", 4096)
		add("截止日期", "deadline", 10)
		add("备注", "notes", 4096)
	case "宣发登记":
		add("平台", "platform", 128)
		add("发布账号", "account", 128)
		add("备注", "notes", 2048)
	case "博主转介":
		p.guide = "仅限尚未认领的转介。认领关系、转介单价与币种请交销售、财务按原流程核实。"
		add("微信显示名", "wechat_name", 128)
		add("客户姓名", "customer_name", 128)
		add("报班意愿", "intention", 128)
	case "内部资料":
		add("标题", "title", 1024)
	}
	return p
}

func (f correctionField) normalize(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if !utf8.ValidString(raw) || utf8.RuneCountInString(v) > f.Limit || f.Required && v == "" {
		return "", core.Fail(422, "value", fmt.Sprintf("请核对「%s」是否必填，最多 %d 字", f.Name, f.Limit))
	}
	if v == "" {
		return "", nil
	}
	v, problem := (&workbookReader{}).value(columnSpec{name: f.Name, kind: f.Kind}, xlsxCell{value: v, kind: "s"})
	if problem != "" {
		return "", core.Fail(422, "value", problem)
	}
	return v, nil
}

const (
	openLeadScope = `id=$1 AND department_id=$2 AND status<>'已签单' AND NOT EXISTS(SELECT FROM acq_contracts WHERE lead_id=t.id)`
	freeReferralScope = `id=$1 AND department_id=$2 AND NOT EXISTS(SELECT FROM acq_leads WHERE referral_id=t.id)`
)

func (r *correctionRow) sameEducation(school, grade, major string) bool {
	return school != "" && grade != "" && major != "" && school == r.current("本人就读院校") &&
		grade == r.current("当前年级") && major == r.current("本人就读专业")
}

type liveCorrection struct {
	stamp, update string
}

// Pin the same business row in preview and commit. xmin also covers targets
// without a version column and changes made outside the import tool. Never
// patch signed sales snapshots or attribute a write to a borrowed staff role.
func (r *correctionRow) lockTarget(ctx context.Context, tx pgx.Tx, f correctionField) (liveCorrection, error) {
	if r.Archived {
		return liveCorrection{}, nil
	}
	table, scope, bump := "", "id=$1 AND department_id=$2", ""
	switch r.Sheet {
	case "部门":
		table, scope = "departments", "id=$1 AND id=$2"
	case "专业":
		table = "majors"
	case "客户线索":
		table, scope, bump = "acq_leads", openLeadScope, ",version=version+1"
	case "学生档案":
		var id string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM acq_students WHERE id=$1 AND department_id=$2 FOR UPDATE`, r.target, r.dept).Scan(&id); err != nil {
			return liveCorrection{}, err
		}
		if f.Name == "核实名" {
			table = "acq_students"
			scope += ` AND NOT EXISTS(SELECT FROM edu_student_accounts WHERE student_id=t.id)`
		} else {
			table, scope = "stu_education", `student_id=$1 AND EXISTS(SELECT FROM acq_students WHERE id=t.student_id AND department_id=$2)`
			var school, grade, major string
			err := tx.QueryRow(ctx, `SELECT school,grade,major FROM stu_education WHERE student_id=$1 FOR UPDATE`, id).Scan(&school, &grade, &major)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return liveCorrection{}, err
			}
			if !r.sameEducation(school, grade, major) {
				return liveCorrection{}, core.Fail(409, "education", r.Guide)
			}
		}
	case "入学规划":
		table, bump = "edu_plans", ",version=version+1"
		scope = `lead_id=$1 AND department_id=$2 AND (advisor_binding_id IS NULL OR EXISTS(
 SELECT FROM role_bindings b JOIN users u ON u.id=b.user_id WHERE b.id=t.advisor_binding_id AND b.department_id=t.department_id
 AND b.role='advisor' AND (b.major_id IS NULL OR b.major_id=t.major_id) AND u.disabled_at IS NULL
 AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) FOR SHARE OF b,u))`
	case "交付任务":
		table, bump = "edu_services", ",version=version+1"
		scope = `id=$1 AND EXISTS(SELECT FROM edu_plans p JOIN edu_current_policy c USING(department_id)
 WHERE p.lead_id=t.lead_id AND p.department_id=$2 AND t.status=ANY(c.open_statuses||c.completed_statuses) FOR SHARE OF p)`
	case "宣发登记":
		table = "acq_promotions"
	case "博主转介":
		table, scope = "acq_referrals", freeReferralScope
	case "内部资料":
		table, bump = "edu_library_items", ",version=version+1"
	default:
		return liveCorrection{}, core.Fail(422, "unsupported", r.Guide)
	}
	column := pgx.Identifier{f.column}.Sanitize()
	read, write := column, "$3::text"
	switch f.Kind {
	case "money":
		read, write = "coalesce(trim_scale("+column+")::text,'')", "nullif($3::text,'')::numeric"
	case "date":
		read, write = "coalesce(to_char("+column+",'YYYY-MM-DD'),'')", "nullif($3::text,'')::date"
	}
	var value, stamp string
	err := tx.QueryRow(ctx, `SELECT `+read+`,t.xmin::text FROM `+table+` t WHERE `+scope+` FOR UPDATE OF t`, r.target, r.dept).Scan(&value, &stamp)
	if errors.Is(err, pgx.ErrNoRows) {
		return liveCorrection{}, core.Fail(409, "locked", "业务记录不在可更正范围内。"+r.Guide)
	}
	if err != nil {
		return liveCorrection{}, err
	}
	if value != r.current(f.Name) {
		return liveCorrection{}, core.Fail(409, "changed", "当前业务值已与导入记录不符，请回原业务核实，不能覆盖后续变更。")
	}
	return liveCorrection{stamp, `UPDATE ` + table + ` t SET ` + column + `=` + write + bump + ` WHERE ` + scope}, nil
}
