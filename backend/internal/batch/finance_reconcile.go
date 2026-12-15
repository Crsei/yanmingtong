package batch

import "math/big"

// Baselines describe this handoff, not the whole operating database. Include
// re-submitted identical rows, but not unrelated students, currencies or
// contracts from earlier imports. Receipts are cumulative through the cutoff.
func (r *run) financeReconcile() error {
	controls := make(map[string]*row)
	for k, rec := range r.keys {
		if k.sheet == "对账基准" && rec.row != nil {
			controls[rec.row.get("币种")] = rec.row
		}
	}
	if len(controls) == 0 {
		return r.archive("对账基准", nil)
	}
	contracts := make(map[string]bool)
	totals := make(map[string]*financeExpenses)
	for k, rec := range r.keys {
		x := rec.row
		if x == nil {
			continue
		}
		switch k.sheet {
		case "签约合同", "合同收款":
			contracts[x.get("合同编号")] = true
		case "费用原账", "实付原账":
		default:
			continue
		}
		currency := x.get("币种")
		if controls[currency] == nil {
			return x.fail("币种", "对账基准缺少本批相应币种的核对数")
		}
		if x.Sheet != "费用原账" && x.Sheet != "实付原账" {
			continue
		}
		if totals[currency] == nil {
			totals[currency] = &financeExpenses{}
		}
		t := totals[currency]
		if x.Sheet == "实付原账" {
			financeAdd(&t.paid, x.get("实付金额"), x.get("方向") == "收回")
		} else if x.get("核验金额") != "" {
			reversal := false
			if x.get("费用类型") == "冲补差" {
				budget, err := r.source("预算与义务", x.get("来源编号"))
				if err != nil {
					return err
				}
				reversal = budget.get("方向") == "收回"
			}
			financeAdd(&t.accrued, x.get("核验金额"), reversal)
		}
	}
	ids := make([]string, 0, len(contracts))
	for key := range contracts {
		id, err := r.id("签约合同", key)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	// An identical baseline may accompany newly added facts. Recheck it
	// even when the archive writer correctly skips that duplicate row.
	check := func(x *row) error {
		var count, signed, received, outstanding bool
		err := r.tx.QueryRow(r.ctx, `WITH scoped AS (
			SELECT c.id,c.amount,coalesce((SELECT sum(r.amount) FROM fin_receipts r
			WHERE r.contract_id=c.id AND r.received_on<=$4::date),0) received
			FROM acq_contracts c WHERE c.department_id=$1 AND c.currency=$2 AND c.id=ANY($3::text[]::uuid[]) AND c.signed_on<=$4::date)
			SELECT count(*)=$5::numeric,coalesce(sum(amount),0)=$6::numeric,coalesce(sum(received),0)=$7::numeric,
			coalesce(sum(amount-received),0)=$8::numeric FROM scoped`, r.dept, x.get("币种"), ids, x.Meta["数据截至"][:10],
			x.get("合同份数"), x.get("实签总额"), x.get("累计实收"), x.get("未收金额")).Scan(&count, &signed, &received, &outstanding)
		if err != nil {
			return err
		}
		switch {
		case !count:
			return x.fail("合同份数", "与本批本部门同币种的去重合同份数不符")
		case !signed:
			return x.fail("实签总额", "与本批同币种的实签金额合计不符")
		case !received:
			return x.fail("累计实收", "与本批合同截至该日逐笔到账的金额合计不符")
		case !outstanding:
			return x.fail("未收金额", "与本批合同实签减累计实收的余额不符")
		}
		return totals[x.get("币种")].check(x)
	}
	for _, x := range controls {
		if err := check(x); err != nil {
			return err
		}
	}
	return r.archive("对账基准", nil)
}

type financeExpenses struct {
	accrued, paid big.Int
}

func financeAdd(total *big.Int, value string, reversal bool) {
	amount := financeMoney(value)
	if reversal {
		total.Sub(total, amount)
	} else {
		total.Add(total, amount)
	}
}

func (t *financeExpenses) check(x *row) error {
	a, p, u := x.get("已核验支出"), x.get("已付支出"), x.get("未付支出")
	if a != "" && p != "" && u != "" && new(big.Int).Sub(financeMoney(a), financeMoney(p)).Cmp(financeMoney(u)) != 0 {
		return x.fail("未付支出", "已核验支出减已付支出须等于未付支出")
	}
	// Collection of historical detail is optional. In its absence these
	// controls remain historical reference figures, not postings.
	if t == nil {
		return nil
	}
	if a != "" && financeMoney(a).Cmp(&t.accrued) != 0 {
		return x.fail("已核验支出", "与费用原账核验合计不符")
	}
	if p != "" && financeMoney(p).Cmp(&t.paid) != 0 {
		return x.fail("已付支出", "与实付原账合计不符")
	}
	if u != "" && financeMoney(u).Cmp(new(big.Int).Sub(&t.accrued, &t.paid)) != 0 {
		return x.fail("未付支出", "与费用原账核验额减实付原账的余额不符")
	}
	return nil
}
