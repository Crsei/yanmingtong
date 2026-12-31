package batch

import (
	"bytes"
	"errors"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Only a source hold is operational. Nothing in these three sheets is an
// instruction to create a claim, attest a review, settle or move cash.
func (r *run) financeHistory() error {
	if len(r.rows["费用原账"]) > 0 {
		if _, err := r.tx.Exec(r.ctx, `LOCK TABLE fin_claims IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
	}
	ledger := financeLedger{
		fees: make(map[string]*financeFee), payments: make(map[string]*financePayment),
		settlements: make(map[string]*financeSettlement),
	}
	if err := r.financePriorSettlements(&ledger); err != nil {
		return err
	}
	if err := r.archive("费用原账", func(x *row) error {
		if err := r.financeReview(x); err != nil {
			return err
		}
		fee, err := r.financeSource(x)
		if err != nil {
			return err
		}
		tag, err := r.tx.Exec(r.ctx, `INSERT INTO batch_fee_holds(kind,source_id,department_id,external_key)
			SELECT $1,$2,$3,$4 WHERE NOT EXISTS(SELECT FROM fin_claims WHERE kind=$1 AND source_id=$2)
			ON CONFLICT DO NOTHING`, financeKinds[x.get("费用类型")], fee.source, r.dept, x.Key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return x.fail("来源编号", "来源已存在申请或已纳入历史核对，不得重复登记")
		}
		return ledger.addFee(fee)
	}); err != nil {
		return err
	}
	if err := r.archive("实付原账", ledger.addPayment); err != nil {
		return err
	}
	if err := r.archive("付款分摊", ledger.allocate); err != nil {
		return err
	}
	return ledger.reconcile(r.rows["实付原账"], r.rows["费用原账"])
}

func (r *run) financeReview(x *row) error {
	if err := financeCutoff(x, "发生日"); err != nil {
		return err
	}
	state := x.get("原状态")
	settlement := state == "结算中" || state == "已结算"
	verified := settlement || state == "已核验"
	if state != "草稿" && len(x.Files["申报凭证"]) == 0 {
		return x.fail("申报凭证", "已申报的费用须提供原申报凭证")
	}
	if state == "已驳回" && x.get("异常或驳回原因") == "" {
		return x.fail("异常或驳回原因", "须保留实际驳回原因")
	}
	for _, field := range []string{"原结算单号", "结算月份"} {
		if settlement != (x.get(field) != "") {
			return x.fail(field, "仅结算中或已结算的费用须填写原结算单及月份")
		}
	}
	for _, field := range []string{"核验金额", "核验日期", "核验人身份号", "独立核验凭证"} {
		if verified != (x.get(field) != "") {
			return x.fail(field, "已核验或进入结算的费用须有完整核验信息，未核验则留空")
		}
	}
	if !verified {
		return nil
	}
	if err := financeCutoff(x, "核验日期"); err != nil {
		return err
	}
	if x.get("核验日期") < x.get("发生日") {
		return x.fail("核验日期", "核验日期不能早于发生日")
	}
	if financeMoney(x.get("申请金额")).Cmp(financeMoney(x.get("核验金额"))) != 0 {
		return x.fail("核验金额", "核验额须与对应申请版本一致，差异须另行核对")
	}
	if len(x.Files["独立核验凭证"]) == 0 || bytes.Equal(x.Files["申报凭证"], x.Files["独立核验凭证"]) {
		return x.fail("独立核验凭证", "核验须提供独立于申报材料的原始凭证")
	}
	binding, err := r.financeID(x, "核验人身份号", "岗位授权")
	if err != nil {
		return err
	}
	payee, err := r.financeID(x, "收款人员编号", "人员")
	if err != nil {
		return err
	}
	// This is historical attribution, not permission to act now. Check the
	// civil date against the original binding, including an expired binding.
	var independent bool
	err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM role_bindings WHERE id=$1 AND department_id=$2
		AND role='finance' AND user_id<>$3 AND valid_from < (($4::date+1)::timestamp AT TIME ZONE $5)
		AND (valid_until IS NULL OR valid_until>($4::date::timestamp AT TIME ZONE $5)))`,
		binding, r.dept, payee, x.get("核验日期"), x.Meta["时区"]).Scan(&independent)
	if err != nil {
		return err
	}
	if !independent {
		return x.fail("核验人身份号", "须为核验日有效的本部门财务身份，且不能核验自己的收款")
	}
	return nil
}

// Use the real B1/B3/B4 facts and the policy valid on the occurrence date.
// Never infer a source from a name, month, amount or current default rate.
func (r *run) financeSource(x *row) (*financeFee, error) {
	payee, err := r.financeID(x, "收款人员编号", "人员")
	if err != nil {
		return nil, err
	}
	kind, reference := financeKinds[x.get("费用类型")], x.get("来源编号")
	f := &financeFee{row: x, direction: "out"}
	var category, currency, date, user string
	var validAmount bool
	switch kind {
	case "lesson":
		f.source, err = r.financeID(x, "来源编号", "授课记录")
		if err != nil {
			return nil, err
		}
		err = r.tx.QueryRow(r.ctx, `SELECT l.category,l.teacher_id::text,to_char(l.occurred_on,'YYYY-MM-DD')
			FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id
			JOIN fin_payees y ON y.department_id=d.department_id AND y.user_id=l.teacher_id AND y.kind='teacher'
			WHERE l.id=$1 AND d.department_id=$2`, f.source, r.dept).Scan(&category, &user, &date)
	case "frontend":
		sep := strings.LastIndexByte(reference, ':')
		if sep <= 0 || sep == len(reference)-1 {
			return nil, x.fail("来源编号", "签约费用须填写 合同编号:规则行号")
		}
		contract, e := r.id("签约合同", reference[:sep])
		if e != nil {
			return nil, &rowError{issue: x.issue("来源编号", "找不到本部门的签约合同"), cause: e}
		}
		err = r.tx.QueryRow(r.ctx, `SELECT id::text,category,payee_id::text,to_char(occurred_on,'YYYY-MM-DD'),currency,amount=$4::numeric
			FROM acq_fee_balances WHERE department_id=$1 AND contract_id=$2 AND line_key=$3 AND paid=0`,
			r.dept, contract, reference[sep+1:], x.get("申请金额")).Scan(&f.source, &category, &user, &date, &currency, &validAmount)
	default:
		f.source, err = r.financeID(x, "来源编号", "预算与义务")
		if err != nil {
			return nil, err
		}
		err = r.tx.QueryRow(r.ctx, `SELECT category,payee_id::text,to_char(occurred_on,'YYYY-MM-DD'),currency,direction,
			CASE WHEN kind='expense' THEN $4::numeric<=ceiling ELSE $4::numeric=ceiling END
			FROM fin_budgets WHERE department_id=$1 AND id=$2 AND kind=$3`, r.dept, f.source, kind, x.get("申请金额")).Scan(
			&category, &user, &date, &currency, &f.direction, &validAmount)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, x.fail("来源编号", "未找到本部门同类型、已获授权且未重复分摊的费用来源")
	}
	if err != nil {
		return nil, err
	}
	if payee != user {
		return nil, x.fail("收款人员编号", "收款人与费用来源不符")
	}
	if x.get("发生日") != date {
		return nil, x.fail("发生日", "须与实际授课、签约或批准事项日期一致")
	}
	if currency != "" && currency != x.get("币种") {
		return nil, x.fail("币种", "与费用来源币种不符")
	}
	// For lessons the sheet has no submitted units. Check the approved
	// maximum, not a fabricated full-unit declaration.
	var count int
	if kind == "lesson" {
		err = r.tx.QueryRow(r.ctx, `SELECT count(p.id),coalesce(bool_and(p.allow_partial),false),coalesce(bool_and(p.allow_cross_month),false),
			coalesce(bool_and(q.currency=$3 AND $4::numeric<=CASE WHEN l.teacher_quote IS NULL
			THEN fin_amount('lesson',least(trunc(l.units,8),q.units),q.rate,p.digits,p.rounding) ELSE q.amount END),false)
			FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id
			CROSS JOIN LATERAL fin_price_delivery_lesson(l.delivery_id,d.department_id,l.teacher_id,l.category,l.occurred_on,l.minutes,
 CASE WHEN l.teacher_quote @> '{"manualHours":true}' THEN l.units END,l.entry_category) q
			LEFT JOIN fin_policies p ON p.id=q.policy_id WHERE l.id=$1 AND d.department_id=$2`,
			f.source, r.dept, x.get("币种"), x.get("申请金额")).Scan(&count, &f.partial, &f.crossMonth, &validAmount)
	} else {
		err = r.tx.QueryRow(r.ctx, `SELECT count(*),coalesce(bool_and(p.allow_partial),false),coalesce(bool_and(p.allow_cross_month),false),
			coalesce(bool_and(p.currency=$5 AND $6),false) FROM fin_effective_policies p
			WHERE p.department_id=$1 AND p.kind=$2 AND p.category=$3 AND p.valid_from<=$4::date AND p.valid_until>$4::date AND p.currency=$5`,
			r.dept, kind, category, date, x.get("币种"), validAmount).Scan(&count, &f.partial, &f.crossMonth, &validAmount)
	}
	if err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, x.fail("来源编号", "按实际发生日未能匹配唯一的已批准费用标准")
	}
	if !validAmount {
		return nil, x.fail("申请金额", "申请与来源金额、币种或标准允许的上限不符")
	}
	return f, nil
}

// The workbook bounds each value to four decimal places, but neither a value
// nor a sum necessarily fits int64. Keep all four digits without float64.
func financeMoney(value string) *big.Int {
	whole, decimals, _ := strings.Cut(value, ".")
	n, _ := new(big.Int).SetString(whole+(decimals + "0000")[:4], 10)
	return n
}
