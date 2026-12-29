package finance

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Aggregate each source independently. In particular a second receipt must
// not multiply a contract, and non-hourly registrations are not payments.
const companySummary = `WITH students AS (
 SELECT * FROM fin_student_balance_groups WHERE $1='' OR department_id=nullif($1,'')::uuid
), amounts AS (
 SELECT currency,sum(contract_amount) billed,sum(received) received,sum(lesson_cost) lessons,
 sum(unverified_lesson_cost) pending,0 accrued,0 paid,0 non_hourly FROM students WHERE currency IS NOT NULL GROUP BY currency
 UNION ALL
 SELECT currency,0,0,0,0,sum(CASE direction WHEN 'in' THEN -amount ELSE amount END),
 sum(CASE direction WHEN 'in' THEN -paid ELSE paid END),0 FROM fin_fact_balances
 WHERE ($1='' OR department_id=nullif($1,'')::uuid) AND ` + verified + ` GROUP BY currency
 UNION ALL
 SELECT 'CNY',0,0,0,0,0,0,sum(n.amount) FROM fin_non_hourly_records n
 LEFT JOIN fin_non_hourly_reviews r ON r.record_id=n.id
 WHERE ($1='' OR n.department_id=nullif($1,'')::uuid) AND r.decision IS DISTINCT FROM 'reject' HAVING count(*)>0
), totals AS (
 SELECT currency,sum(billed) billed,sum(received) received,sum(lessons) lessons,sum(pending) pending,
 sum(accrued) accrued,sum(paid) paid,sum(non_hourly) non_hourly FROM amounts GROUP BY currency
) SELECT jsonb_build_object(
 'items',ARRAY(SELECT jsonb_build_object('id',id,'code',code,'name',name) FROM departments ORDER BY code),
 'students',(SELECT count(*) FROM acq_students WHERE $1='' OR department_id=nullif($1,'')::uuid),
 'lessons',(SELECT coalesce(sum(lesson_count),0) FROM students),
 'totals',ARRAY(SELECT jsonb_strip_nulls(jsonb_build_object('currency',currency,'receivable',billed::text,
 'received',received::text,'outstanding',(billed-received)::text,'lessonCost',lessons::text,'unverified',pending::text,
 'accrued',accrued::text,'paid',paid::text,'unpaid',(accrued-paid)::text,'nonHourly',non_hourly::text,
 'estimatedProfit',CASE WHEN billed>0 AND NOT EXISTS(SELECT FROM students WHERE unknown_lesson_count>0)
 THEN (billed-accrued-pending)::text END)) FROM totals ORDER BY currency))`

type CompanyEntry struct {
	ID           string `json:"id"`
	DepartmentID string `json:"departmentId"`
	Period       string `json:"period,omitempty"`
	Party        string `json:"party"`
	Detail       string `json:"detail"`
	Currency     string `json:"currency"`
	Amount       string `json:"amount"`
	Applied      string `json:"applied,omitempty"`
	Remaining    string `json:"remaining,omitempty"`
	State        string `json:"state,omitempty"`
	Reference    string `json:"reference,omitempty"`
}

type CompanyEntries struct {
	Items []CompanyEntry `json:"items"`
}

// This is a financial projection, never a serialized claim, student record,
// bank account, file handle, proof link or dividend grant. Amounts stay exact.
var companyEntries = map[string]string{
	"contracts": `SELECT c.id,c.department_id,c.signed_on::text,s.customer_name,
 concat_ws(' · ',s.student_code,l.project,nullif(l.source,''),'销售：'||u.display_name,
 '博主：'||blog.display_name,'中介：'||nullif(i.intermediary,''),'转介绍人：'||nullif(i.referrer,'')),
 c.currency,b.receivable::text,b.received::text,b.outstanding::text,
 coalesce(b.due_on::text,''),coalesce(i.contract_number,c.id::text) FROM acq_contracts c JOIN fin_contract_balances b ON b.contract_id=c.id
 JOIN acq_students s ON s.id=c.student_id JOIN acq_leads l ON l.id=c.lead_id JOIN users u ON u.id=c.sales_id
 LEFT JOIN acq_contract_imports i ON i.contract_id=c.id LEFT JOIN role_bindings rb ON rb.id=i.blogger_binding_id LEFT JOIN users blog ON blog.id=rb.user_id`,
	"receipts": `SELECT r.id,c.department_id,r.received_on::text,s.customer_name,r.company,c.currency,r.amount::text,
 '','','',concat_ws(' · ',coalesce(i.contract_number,c.id::text),ri.receipt_number)
 FROM fin_receipts r JOIN acq_contracts c ON c.id=r.contract_id JOIN acq_students s ON s.id=c.student_id
 LEFT JOIN acq_contract_imports i ON i.contract_id=c.id LEFT JOIN fin_receipt_imports ri ON ri.receipt_id=r.id`,
	"claims": `SELECT c.id,c.department_id,c.occurred_on::text,u.display_name,concat_ws(' · ',s.customer_name,c.category),
 c.currency,(c.amount*sign)::text,(c.paid*sign)::text,(c.unpaid*sign)::text,c.state,coalesce(c.settlement_id::text,'')
 FROM fin_fact_balances c JOIN users u ON u.id=c.payee_id LEFT JOIN acq_students s ON s.id=c.student_id
 CROSS JOIN LATERAL (SELECT CASE c.direction WHEN 'in' THEN -1 ELSE 1 END sign) dir WHERE c.state<>'draft'`,
	"settlements": `SELECT t.id,t.department_id,to_char(t.month,'YYYY-MM'),u.display_name,
 CASE t.direction WHEN 'in' THEN '收回' ELSE '支出' END,t.currency,b.amount::text,b.paid::text,(b.amount-b.paid)::text,'',t.id::text
 FROM fin_settlements t JOIN users u ON u.id=t.payee_id CROSS JOIN LATERAL (
 SELECT sum(c.amount) amount,sum(c.paid) paid FROM fin_fact_balances c WHERE c.settlement_id=t.id HAVING count(*)>0) b`,
	"payments": `SELECT p.id,t.department_id,p.paid_on::text,u.display_name,to_char(t.month,'YYYY-MM'),t.currency,
 (CASE t.direction WHEN 'in' THEN -p.amount ELSE p.amount END)::text,'','','',t.id::text
 FROM fin_payments p JOIN fin_settlements t ON t.id=p.settlement_id JOIN users u ON u.id=t.payee_id`,
	"nonHourly": `SELECT n.id,n.department_id,n.period,u.display_name,n.category,'CNY',n.amount::text,'','',
 coalesce(r.decision,'pending'),n.reference FROM fin_non_hourly_records n JOIN users u ON u.id=n.employee_id
 LEFT JOIN fin_non_hourly_reviews r ON r.record_id=n.id`,
	"forecasts": `SELECT f.id,f.department_id,'',coalesce(s.customer_name,'部门'),f.detail,f.currency,f.amount::text,'','','',''
 FROM fin_forecasts f LEFT JOIN acq_students s ON s.id=f.student_id`,
	"budgets": `SELECT b.id,b.department_id,b.occurred_on::text,u.display_name,b.category,b.currency,
 (CASE b.direction WHEN 'in' THEN -b.ceiling ELSE b.ceiling END)::text,'','','',b.external_key
 FROM fin_budgets b JOIN users u ON u.id=b.payee_id`,
}

func ListCompanyEntries(ctx context.Context, s *domain.Store, a core.Actor, q Filter, section string) (CompanyEntries, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (CompanyEntries, error) {
		if err := requireSharedDepartment(ctx, tx, a, q); err != nil {
			return CompanyEntries{}, err
		}
		projection, ok := companyEntries[section]
		if !ok {
			return CompanyEntries{}, domain.Invalid("section")
		}
		rows, err := tx.Query(ctx, `SELECT * FROM (`+projection+`) entries(id,department_id,period,party,detail,currency,amount,applied,remaining,state,reference)
 WHERE ($1='' OR department_id=nullif($1,'')::uuid) AND ($2='' OR id>nullif($2,'')::uuid) ORDER BY id LIMIT $3`, q.DepartmentID, q.Cursor, q.limit())
		if err != nil {
			return CompanyEntries{}, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CompanyEntry])
		return CompanyEntries{Items: items}, err
	})
}
