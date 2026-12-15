package batch

import (
	"bytes"
	"encoding/json"
	"strconv"

	"yanmingtong/backend/internal/acquisition"
)

var (
	salesOrigins    = map[string]string{"销售自建": "sales", "博主转介": "blogger"}
	salesCategories = map[string]string{"中介": "intermediary", "博主": "blogger", "咨询": "consulting", "渠道": "channel", "销售": "sales", "运营": "operations"}
	salesGroups     = map[string]string{"人员": "personnel", "博主": "blogger", "销售咨询": "consulting", "运营": "operations"}
	salesPayees     = map[string]string{"本单销售": "seller", "转介博主": "blogger", "指定人员": "explicit"}
	salesBases      = map[string]string{"实签金额": "contract_amount", "转介单价": "referral_unit_price", "固定金额": "fixed_amount"}
	salesRounding   = map[string]string{"四舍五入": "half_up", "向下截断": "down"}
)

func (r *run) salesFees() error {
	// The native policy identity is scoped by department, origin and currency.
	// A version may span non-adjacent rows, but never multiple approval headers.
	type group struct {
		rows []*row
		id   string
	}
	groups := make(map[[3]string]*group)
	key := func(x *row) [3]string {
		return [3]string{x.get("来源类型"), x.get("币种"), x.get("版本编号")}
	}
	for _, x := range r.rows["签约计费"] {
		k := key(x)
		if groups[k] == nil {
			groups[k] = &group{}
		}
		g := groups[k]
		g.rows = append(g.rows, x)
	}
	return r.each("签约计费", func(x *row) (string, error) {
		g := groups[key(x)]
		if g.id != "" {
			return g.id, nil
		}
		precision, err := strconv.Atoi(x.get("小数位"))
		if err != nil {
			return "", x.fail("小数位", "小数位须为 0 至 4 的整数")
		}
		lines := make([]map[string]string, 0, len(g.rows))
		for _, l := range g.rows {
			for _, field := range []string{"生效日", "失效日", "小数位", "舍入", "审批依据"} {
				if x.get(field) != l.get(field) {
					return "", l.fail(field, "同来源、币种和版本的计费规则须使用同一份审批及配置")
				}
			}
			if (l.get("受益人") == "指定人员") != (l.get("指定人员编号") != "") {
				return "", l.fail("指定人员编号", "仅指定人员受益时须填写人员编号")
			}
			payee, err := r.optional("人员", l.get("指定人员编号"))
			if err != nil {
				return "", err
			}
			if l.get("来源类型") != "博主转介" && (l.get("受益人") == "转介博主" || l.get("计算基数") == "转介单价") {
				return "", l.fail("来源类型", "转介博主和转介单价仅适用于博主转介")
			}
			fixed := l.get("计算基数") == "固定金额"
			if fixed != (l.get("固定金额") != "") || fixed == (l.get("比例") != "") {
				return "", l.fail("计算基数", "固定金额只填金额，其余基数只填比例")
			}
			lines = append(lines, map[string]string{
				"key": l.Key, "category": salesCategories[l.get("费用类别")], "group": salesGroups[l.get("报表分组")],
				"payee": salesPayees[l.get("受益人")], "payeeId": payee, "basis": salesBases[l.get("计算基数")],
				"rate": l.get("比例"), "amount": l.get("固定金额"),
			})
		}
		body, err := json.Marshal(map[string]any{
			"departmentId": r.dept, "origin": salesOrigins[x.get("来源类型")], "currency": x.get("币种"),
			"version": x.get("版本编号"), "approvalRef": x.get("审批依据"),
			"effectiveFrom": x.get("生效日"), "effectiveUntil": x.get("失效日"),
			"precision": precision, "rounding": salesRounding[x.get("舍入")], "lines": lines,
		})
		if err != nil {
			return "", err
		}
		g.id, err = acquisition.PublishFeePolicy(r.ctx, r.pool, bytes.NewReader(body))
		return g.id, err
	})
}
