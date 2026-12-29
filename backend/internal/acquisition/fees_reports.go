package acquisition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Shared allow-list for both source lists. Numeric values are rendered in
// decimal, not JSON numbers. Rule details and approval records stay offline.
const feeColumns = `id::text AS id,contract_id::text AS "contractId",student_id::text AS "studentId",category,
	report_group AS "group",payee_id::text AS "payeeId",currency,to_char(occurred_on,'YYYY-MM') AS month,rule_version AS "ruleVersion",
	trim_scale(amount)::text AS total,trim_scale(paid)::text AS paid,trim_scale(unpaid)::text AS unpaid`

func (s *Service) StudentFees(ctx context.Context, a core.Actor, id, currency string, q PageQuery) (FeeStatement, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (FeeStatement, error) {
		var out FeeStatement
		if !validID(id) {
			return out, invalid("studentId")
		}
		if !validCurrency(currency) {
			return out, invalid("currency")
		}
		cursor, limit, err := pageBounds(q)
		if err != nil {
			return out, err
		}
		var totals []FeeGroup
		var items []FeeSource
		// Totals and the page describe one statement snapshot. The cursor is
		// deliberately applied only to the page, never to a financial total.
		err = tx.QueryRow(ctx, `WITH scoped AS NOT MATERIALIZED (
			SELECT b.* FROM acq_fee_balances b JOIN acq_contracts c ON c.id=b.contract_id
			LEFT JOIN acq_contract_imports i ON i.contract_id=c.id
			WHERE b.student_id=$1 AND b.department_id=$2 AND b.currency=$3 AND c.sales_id=$4 AND c.department_id=$2 AND c.student_id=$1
			AND (i.contract_id IS NULL OR c.binding_id=$7)
		), totals AS (
			SELECT coalesce(report_group,'') AS "group",trim_scale(coalesce(sum(amount),0))::text AS total,
			trim_scale(coalesce(sum(paid),0))::text AS paid,trim_scale(coalesce(sum(unpaid),0))::text AS unpaid
			FROM scoped GROUP BY GROUPING SETS ((report_group),())
		), page AS (SELECT `+feeColumns+` FROM scoped s WHERE s.id>$5::uuid ORDER BY s.id LIMIT $6)
		SELECT (SELECT jsonb_agg(totals) FROM totals),(SELECT coalesce(jsonb_agg(page ORDER BY page.id),'[]'::jsonb) FROM page)
		FROM acq_students WHERE id=$1 AND department_id=$2 AND sales_id=$4 AND (sales_binding_id IS NULL OR sales_binding_id=$7)`, id, a.DepartmentID, currency, a.UserID, cursor, limit+1, a.BindingID).Scan(&totals, &items)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, notFound()
		}
		if err != nil {
			return out, err
		}
		out.StudentID, out.Currency = id, currency
		out.Overall, out.Groups = feeGroups(totals)
		out.Sources = finishPage(items, limit, func(s FeeSource) string { return s.ID })
		return out, nil
	})
}

func feeGroups(totals []FeeGroup) (FeeTotals, []FeeGroup) {
	zero := FeeTotals{Total: "0", Paid: "0", Unpaid: "0"}
	groups := []FeeGroup{{"personnel", zero}, {"blogger", zero}, {"consulting", zero}, {"operations", zero}}
	overall := zero
	for _, g := range totals {
		if g.Group == "" {
			overall = g.FeeTotals
			continue
		}
		for i := range groups {
			if groups[i].Group == g.Group {
				groups[i] = g
				break
			}
		}
	}
	return overall, groups
}

func (s *Service) FinanceFees(ctx context.Context, a core.Actor, month string, q PageQuery) (Page[FeeSource], error) {
	return withActor(ctx, s, a, "finance", func(tx pgx.Tx) (Page[FeeSource], error) {
		var out Page[FeeSource]
		if len(month) != 7 || month[:4] == "0000" || !validDate(month+"-01") {
			return out, invalid("month")
		}
		cursor, limit, err := pageBounds(q)
		if err != nil {
			return out, err
		}
		rows, err := tx.Query(ctx, `SELECT `+feeColumns+` FROM acq_fee_balances b WHERE department_id=$1
			AND date_trunc('month',occurred_on::timestamp)=$2::text::date::timestamp AND b.id>$3::uuid ORDER BY b.id LIMIT $4`,
			a.DepartmentID, month+"-01", cursor, limit+1)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		items := make([]FeeSource, 0, limit+1)
		for rows.Next() {
			var f FeeSource
			if err := rows.Scan(&f.ID, &f.ContractID, &f.StudentID, &f.Category, &f.Group, &f.PayeeID, &f.Currency, &f.Month, &f.RuleVersion, &f.Total, &f.Paid, &f.Unpaid); err != nil {
				return out, err
			}
			items = append(items, f)
		}
		if err := rows.Err(); err != nil {
			return out, err
		}
		return finishPage(items, limit, func(s FeeSource) string { return s.ID }), nil
	})
}
