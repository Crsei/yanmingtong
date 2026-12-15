package batch

import (
	"math/big"

	"github.com/jackc/pgx/v5"
)

type financeLedger struct {
	fees        map[string]*financeFee
	payments    map[string]*financePayment
	settlements map[string]*financeSettlement
}

type financeFee struct {
	*row
	source, direction   string
	partial, crossMonth bool
	paid                big.Int
}

type financeSettlement struct {
	first                  *financeFee
	prior                  bool
	feeCount, paymentCount int
	partial, crossMonth    bool
	lastReview             string
	total                  big.Int
}

type financePayment struct {
	*row
	settlement *financeSettlement
	allocated  big.Int
	lines      map[string]bool
}

// A later batch may supply another installment, not silently change which
// fees were on an existing statement. Carry the prior allocations forward at
// fee grain, including the unambiguous one-payment/one-fee case.
func (r *run) financePriorSettlements(l *financeLedger) error {
	var keys []string
	for _, sheet := range []string{"费用原账", "实付原账"} {
		for _, x := range r.rows[sheet] {
			if key := x.get("原结算单号"); key != "" {
				keys = append(keys, key)
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	rows, err := r.tx.Query(r.ctx, `WITH payments AS (
		SELECT external_key,data->>'原结算单号' settlement,(data->>'实付金额')::numeric amount
		FROM batch_rows WHERE department_id=$1 AND sheet='实付原账' AND data->>'原结算单号'=ANY($2::text[])
	), paid AS (
		SELECT p.settlement,a.data->>'原费用编号' fee,sum(coalesce((a.data->>'分摊金额')::numeric,p.amount)) amount
		FROM payments p LEFT JOIN batch_rows a ON a.department_id=$1 AND a.sheet='付款分摊' AND a.data->>'付款编号'=p.external_key
		GROUP BY p.settlement,a.data->>'原费用编号'
	)
	SELECT f.external_key,f.data,f.line,coalesce(p.amount,0)::text FROM batch_rows f
	LEFT JOIN paid p ON p.settlement=f.data->>'原结算单号' AND (p.fee IS NULL OR p.fee=f.external_key)
	WHERE f.department_id=$1 AND f.sheet='费用原账' AND f.data->>'原结算单号'=ANY($2::text[])`, r.dept, keys)
	if err != nil {
		return err
	}
	type priorFee struct {
		row  *row
		paid string
	}
	prior, err := pgx.CollectRows(rows, func(src pgx.CollectableRow) (priorFee, error) {
		x := &row{Book: "04", Sheet: "费用原账"}
		p := priorFee{row: x}
		err := src.Scan(&x.Key, &x.V, &x.Line, &p.paid)
		return p, err
	})
	if err != nil {
		return err
	}
	for _, old := range prior {
		fee, err := r.financeSource(old.row)
		if err != nil {
			return err
		}
		fee.paid.Set(financeMoney(old.paid))
		if err := l.addFee(fee); err != nil {
			return err
		}
	}
	for _, s := range l.settlements {
		s.prior = true
	}
	return nil
}

func (l *financeLedger) addFee(f *financeFee) error {
	key := f.get("原结算单号")
	if key == "" {
		return nil
	}
	month := f.get("结算月份")
	if month < f.get("发生日")[:7] || !f.crossMonth && month != f.get("发生日")[:7] {
		return f.fail("结算月份", "不得提前结算或未经批准跨月结算")
	}
	if f.Meta != nil && month > f.Meta["数据截至"][:7] {
		return f.fail("结算月份", "结算月份晚于数据截至月份")
	}
	s := l.settlements[key]
	if s == nil {
		s = &financeSettlement{first: f, partial: true, crossMonth: true}
		l.settlements[key] = s
	} else if s.prior {
		return f.fail("原结算单号", "不能向已归档的结算单追加费用")
	} else if !s.matches(f.row) || s.first.get("结算月份") != month || s.first.direction != f.direction {
		return f.fail("原结算单号", "同一结算单的收款人、结算月份、币种、方向必须一致")
	}
	s.feeCount++
	s.partial = s.partial && f.partial
	s.crossMonth = s.crossMonth && f.crossMonth
	if f.get("核验日期") > s.lastReview {
		s.lastReview = f.get("核验日期")
	}
	s.total.Add(&s.total, financeMoney(f.get("核验金额")))
	l.fees[f.Key] = f
	return nil
}

func (s *financeSettlement) matches(x *row) bool {
	return s.first.get("收款人员编号") == x.get("收款人员编号") && s.first.get("币种") == x.get("币种")
}

func (l *financeLedger) addPayment(x *row) error {
	if err := financeCutoff(x, "实际日期"); err != nil {
		return err
	}
	if len(x.Files["付款凭证路径"]) == 0 {
		return x.fail("付款凭证路径", "须提供原付款凭证")
	}
	s := l.settlements[x.get("原结算单号")]
	if s == nil || !s.matches(x) || (x.get("方向") == "收回") != (s.first.direction == "in") {
		return x.fail("原结算单号", "须关联同收款人、同币种、同方向且已进入结算的费用")
	}
	day, month := x.get("实际日期"), s.first.get("结算月份")
	if day < s.lastReview || day[:7] < month || !s.crossMonth && day[:7] != month {
		return x.fail("实际日期", "付款不得早于核验日、结算期或未经批准跨月")
	}
	cmp := financeMoney(x.get("实付金额")).Cmp(&s.total)
	if cmp > 0 || !s.partial && cmp < 0 {
		return x.fail("实付金额", "实付超过整单核验额或未经批准部分支付")
	}
	s.paymentCount++
	l.payments[x.Key] = &financePayment{row: x, settlement: s, lines: make(map[string]bool)}
	return nil
}

func (l *financeLedger) allocate(x *row) error {
	p := l.payments[x.get("付款编号")]
	if p == nil {
		return x.fail("付款编号", "须引用本批实际付款，已归档付款不可重新分摊")
	}
	f := l.fees[x.get("原费用编号")]
	if f == nil || f.get("原结算单号") != p.get("原结算单号") {
		return x.fail("原费用编号", "须关联同一结算单上的已核验费用")
	}
	if p.lines[f.Key] {
		return x.fail("原费用编号", "同一笔付款不能重复分摊给同一费用")
	}
	if x.get("币种") != p.get("币种") {
		return x.fail("币种", "分摊与原付款币种不符")
	}
	amount := financeMoney(x.get("分摊金额"))
	p.allocated.Add(&p.allocated, amount)
	f.paid.Add(&f.paid, amount)
	if p.allocated.Cmp(financeMoney(p.get("实付金额"))) > 0 || f.paid.Cmp(financeMoney(f.get("核验金额"))) > 0 {
		return x.fail("分摊金额", "累计分摊超过实付金额或费用核验金额")
	}
	p.lines[f.Key] = true
	return nil
}

func (l *financeLedger) reconcile(payments, fees []*row) error {
	for _, x := range payments {
		p := l.payments[x.Key]
		s := p.settlement
		amount := financeMoney(x.get("实付金额"))
		if len(p.lines) == 0 && s.feeCount == 1 && s.paymentCount == 1 && s.first.paid.Sign() == 0 && amount.Cmp(&s.total) == 0 {
			// The workbook permits omission only for a direct one-to-one
			// payment. This is an in-memory comparison, never a new posting.
			s.first.paid.Set(amount)
		} else if p.allocated.Cmp(amount) != 0 {
			return x.fail("实付金额", "请提供原分摊凭据，逐笔付款的分摊合计须等于实付")
		}
	}
	for _, x := range fees {
		if f := l.fees[x.Key]; f != nil {
			complete := f.paid.Cmp(financeMoney(x.get("核验金额"))) == 0
			if complete != (x.get("原状态") == "已结算") {
				return x.fail("原状态", "已结算费用须全额付清，结算中费用须仍有余额")
			}
		}
	}
	return nil
}
