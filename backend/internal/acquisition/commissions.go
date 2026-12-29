package acquisition

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type CommissionQuery struct {
	PageQuery
	Currency, Year, Month, Search   string
	PayeeID, StudentID, PayeeCursor string
	Group, Category, Payment        string
}

type CommissionPayee struct {
	PayeeID      string    `json:"payeeId"`
	PayeeName    string    `json:"payeeName"`
	StudentCount int       `json:"studentCount"`
	Totals       FeeTotals `json:"totals"`
}

type CommissionSource struct {
	PayeeName    string    `json:"payeeName"`
	CustomerName string    `json:"customerName"`
	Source       FeeSource `json:"source"`
}

type CommissionOverview struct {
	Currency     string                 `json:"currency,omitempty"`
	Currencies   []string               `json:"currencies"`
	Years        []string               `json:"years"`
	StudentCount int                    `json:"studentCount"`
	SourceCount  int                    `json:"sourceCount"`
	Overall      FeeTotals              `json:"overall"`
	Groups       []FeeGroup             `json:"groups"`
	Payees       Page[CommissionPayee]  `json:"payees"`
	Sources      Page[CommissionSource] `json:"sources"`
}

func (q CommissionQuery) validate() error {
	switch {
	case q.Currency != "" && !validCurrency(q.Currency):
		return invalid("currency")
	case q.Year != "" && (len(q.Year) != 4 || !validDate(q.Year+"-01-01")):
		return invalid("year")
	case q.Month != "" && (len(q.Month) != 7 || !validDate(q.Month+"-01") || !strings.HasPrefix(q.Month, q.Year)):
		return invalid("month")
	case q.Search != "" && !textOK(q.Search, 128):
		return invalid("q")
	case q.PayeeID != "" && !validID(q.PayeeID):
		return invalid("payeeId")
	case q.StudentID != "" && !validID(q.StudentID):
		return invalid("studentId")
	case q.PayeeCursor != "" && !validID(q.PayeeCursor):
		return invalid("payeeCursor")
	}
	switch q.Group {
	case "", "personnel", "blogger", "consulting", "operations":
	default:
		return invalid("group")
	}
	switch q.Category {
	case "", "intermediary", "blogger", "consulting", "channel", "sales", "operations":
	default:
		return invalid("category")
	}
	switch q.Payment {
	case "", "unpaid", "partial", "paid":
	default:
		return invalid("payment")
	}
	return nil
}

// Currency and year options come from owned signed contracts, before the report
// filters. Only the two detail pages use cursors; every sum and distinct count
// sees all matching sources and the same snapshot of finance allocations.
const commissionReport = `WITH students AS NOT MATERIALIZED (
	SELECT id, customer_name, nickname FROM acq_students
	WHERE department_id=@dept AND sales_id=@sales AND (sales_binding_id IS NULL OR sales_binding_id=@binding)
	AND (@student='' OR id=nullif(@student,'')::uuid)
), owned AS (
	SELECT c.id, c.student_id, c.lead_id, c.currency, c.signed_on, s.customer_name, s.nickname
	FROM acq_contracts c JOIN students s ON s.id=c.student_id
	LEFT JOIN acq_contract_imports i ON i.contract_id=c.id
	WHERE c.department_id=@dept AND c.sales_id=@sales AND (i.contract_id IS NULL OR c.binding_id=@binding)
), currencies AS (
	SELECT ARRAY(SELECT DISTINCT currency FROM owned ORDER BY currency) AS codes
), selected AS (
	SELECT codes,coalesce(nullif(@currency,''),codes[1],'') AS code FROM currencies
), filtered AS (
	SELECT b.id,b.contract_id,b.student_id,b.category,b.report_group,b.payee_id,b.currency,b.occurred_on,
		b.rule_version,b.amount,b.paid,b.unpaid,u.display_name AS payee_name,l.customer_name
	FROM owned c JOIN selected ON selected.code=c.currency
	JOIN acq_leads l ON l.id=c.lead_id AND l.department_id=@dept AND l.sales_id=@sales
	JOIN acq_fee_balances b ON b.contract_id=c.id AND b.student_id=c.student_id AND b.department_id=@dept AND b.currency=c.currency
	JOIN users u ON u.id=b.payee_id
	WHERE (@year='' OR extract(year FROM b.occurred_on)=nullif(@year,'')::int)
	AND (@month='' OR date_trunc('month',b.occurred_on::timestamp)=(nullif(@month,'')||'-01')::date)
	AND (@payee='' OR b.payee_id=nullif(@payee,'')::uuid)
	AND (@groupName='' OR b.report_group=@groupName) AND (@category='' OR b.category=@category)
	AND (@payment='' OR (@payment='unpaid' AND b.paid=0 AND b.unpaid>0)
		OR (@payment='partial' AND b.paid>0 AND b.unpaid>0) OR (@payment='paid' AND b.paid>0 AND b.unpaid=0))
	AND (@search='' OR strpos(lower(concat_ws(' ',u.display_name,l.customer_name,l.nickname,c.customer_name,c.nickname,
		b.payee_id,b.student_id,b.id,b.contract_id)),lower(@search))>0)
), totals AS (
	SELECT coalesce(report_group,'') AS "group",trim_scale(coalesce(sum(amount),0))::text AS total,
		trim_scale(coalesce(sum(paid),0))::text AS paid,trim_scale(coalesce(sum(unpaid),0))::text AS unpaid
	FROM filtered GROUP BY GROUPING SETS ((report_group),())
), payees AS (
	SELECT payee_id AS "payeeId",max(payee_name) AS "payeeName",count(DISTINCT student_id) AS "studentCount",
		jsonb_build_object('total',trim_scale(sum(amount))::text,'paid',trim_scale(sum(paid))::text,
		'unpaid',trim_scale(sum(unpaid))::text) AS totals
	FROM filtered WHERE (@payeeCursor='' OR payee_id>nullif(@payeeCursor,'')::uuid)
	GROUP BY payee_id ORDER BY payee_id LIMIT @pageSize
), page AS (
	SELECT * FROM filtered WHERE id>@cursor::uuid ORDER BY id LIMIT @pageSize
)
SELECT codes, code, ARRAY(SELECT DISTINCT to_char(signed_on,'YYYY') FROM owned WHERE currency=code ORDER BY 1 DESC),
	(SELECT count(DISTINCT student_id) FROM filtered), (SELECT count(*) FROM filtered),
	(SELECT jsonb_agg(totals) FROM totals),
	(SELECT jsonb_agg(payees ORDER BY "payeeId") FROM payees),
	(SELECT jsonb_agg(jsonb_build_object('payeeName',payee_name,'customerName',customer_name,'source',src) ORDER BY page.id)
	 FROM page CROSS JOIN LATERAL (SELECT ` + feeColumns + `) src)
FROM selected WHERE @student='' OR EXISTS (SELECT FROM students)`

func (s *Service) SalesCommissions(ctx context.Context, a core.Actor, q CommissionQuery) (CommissionOverview, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (CommissionOverview, error) {
		var out CommissionOverview
		q.Search = strings.TrimSpace(q.Search)
		if err := q.validate(); err != nil {
			return out, err
		}
		cursor, limit, err := pageBounds(q.PageQuery)
		if err != nil {
			return out, err
		}
		var totals []FeeGroup
		var payees []CommissionPayee
		var sources []CommissionSource
		err = tx.QueryRow(ctx, commissionReport, pgx.NamedArgs{
			"dept": a.DepartmentID, "sales": a.UserID, "binding": a.BindingID, "student": q.StudentID,
			"currency": q.Currency, "year": q.Year, "month": q.Month, "search": q.Search,
			"payee": q.PayeeID, "groupName": q.Group, "category": q.Category, "payment": q.Payment,
			"cursor": cursor, "payeeCursor": q.PayeeCursor, "pageSize": limit + 1,
		}).Scan(&out.Currencies, &out.Currency, &out.Years, &out.StudentCount, &out.SourceCount, &totals, &payees, &sources)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, notFound()
		}
		if err != nil {
			return out, err
		}
		out.Overall, out.Groups = feeGroups(totals)
		out.Payees = finishPage(payees, limit, func(p CommissionPayee) string { return p.PayeeID })
		out.Sources = finishPage(sources, limit, func(f CommissionSource) string { return f.Source.ID })
		return out, nil
	})
}
