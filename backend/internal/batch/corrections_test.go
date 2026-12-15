package batch

import (
	"strings"
	"testing"
)

func TestCorrectionGuards(t *testing.T) {
	cases := []struct {
		sheet, field, before, after string
		archived                    bool
	}{
		{"客户线索", "报价", "5", "-2", false},
		{"客户线索", "报价", "5", "1.00001", false},
		{"客户线索", "报价", "5", "05.0000", false},
		{"客户线索", "客户姓名", "王同学", "  ", false},
		{"客户线索", "项目", "论文", strings.Repeat("文", 129), false},
		{"交付任务", "截止日期", "", "2026-02-29", false},
		{"交付任务", "交付内容", "论文", "书\x00稿", false},
		{"学生档案", "当前年级", "大三", "", false},
		{"签约合同", "实签金额", "200", "150", false},
		{"实付原账", "实付金额", "200", "150", true},
		{"学生登录", "学生登录标识", "旧账号", "新账号", false},
		{"个人材料", "标题", "初版", "修订", false},
		{"个人材料", "是否同意关联", "否", "是", true},
		{"个人材料", "标题", "初版", "   ", true},
		{"专业", "name='替换'--", "原名称", "新名称", false},
	}
	for _, c := range cases {
		revision := 0
		r := correctionRow{Sheet: c.sheet, Archived: c.archived, Department: "D", Original: map[string]string{c.field: c.before}, Fields: correctionFields(c.sheet, c.archived).fields}
		in := Correction{Department: "D", Revision: &revision, Field: c.field, Before: &c.before, After: &c.after, Operator: "经办人", Reason: "复核"}
		if _, err := r.validate(&in); err == nil {
			t.Errorf("accepted invalid %s/%s: %q", c.sheet, c.field, c.after)
		}
	}
}

func TestCorrectionRequiresExplicitComparison(t *testing.T) {
	r := correctionRow{Sheet: "客户线索", Department: "D", Fields: correctionFields("客户线索", false).fields}
	before, next, revision := "", "例名", 0
	valid := Correction{Department: "D", Field: "客户网名", Before: &before, After: &next, Operator: "经办人", Reason: "复核", Revision: &revision}
	for _, omit := range []func(*Correction){
		func(c *Correction) { c.Before = nil },
		func(c *Correction) { c.After = nil },
		func(c *Correction) { c.Revision = nil },
		func(c *Correction) { c.Department = "" },
		func(c *Correction) { c.Operator = "  " },
		func(c *Correction) { c.Reason = "\t" },
		func(c *Correction) { c.Reason = strings.Repeat("核", 1025) },
	} {
		in := valid
		omit(&in)
		if _, err := r.validate(&in); err == nil {
			t.Fatalf("incomplete comparison accepted: %+v", in)
		}
	}
	if _, err := r.validate(&valid); err != nil || *valid.After != next {
		t.Fatalf("explicit empty original should allow a new nickname: %v", err)
	}
}
