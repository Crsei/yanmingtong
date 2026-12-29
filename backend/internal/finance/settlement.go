package finance

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

func settlement(ctx context.Context, tx pgx.Tx, dept, id string) (Settlement, error) {
	return domain.ScanJSON[Settlement](tx.QueryRow(ctx, `SELECT jsonb_build_object('id',s.id,'month',to_char(s.month,'YYYY-MM'),'payeeId',s.payee_id,'direction',s.direction,'currency',s.currency,'total',sum(c.amount)::text,'paid',sum(c.paid)::text,'unpaid',sum(c.unpaid)::text,'lines',jsonb_agg(`+claimJSON+` ORDER BY c.id)) FROM fin_settlements s JOIN fin_fact_balances c ON c.settlement_id=s.id JOIN fin_policies p ON c.policy_id=p.id WHERE s.id=$1 AND s.department_id=$2 GROUP BY s.id`, id, dept))
}
func GetSettlement(ctx context.Context, s *domain.Store, a core.Actor, id string) (Settlement, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Settlement, error) { return settlement(ctx, tx, a.DepartmentID, id) })
}
func CreateSettlement(ctx context.Context, s *domain.Store, a core.Actor, in SettlementInput) (Settlement, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Settlement, error) {
		var z Settlement
		if !month(in.Month) || !currency.MatchString(in.Currency) || (in.Direction != "in" && in.Direction != "out") {
			return z, domain.Invalid("period")
		}
		var id string
		// Select and lock scoped verified rows before inserting the header: an
		// unknown or foreign payee is indistinguishable from an empty period.
		e := tx.QueryRow(ctx, `WITH selected AS MATERIALIZED(
 SELECT c.id,c.revision FROM fin_claims c JOIN fin_policies p ON p.id=c.policy_id
 WHERE c.department_id=$1 AND c.payee_id=$2 AND c.state='verified' AND c.currency=$3 AND c.direction=$4
 AND c.occurred_on<($5::date+interval '1 month') AND (c.occurred_on>=$5::date OR p.allow_cross_month)
 ORDER BY c.id FOR UPDATE OF c
 ), header AS(INSERT INTO fin_settlements(department_id,payee_id,month,currency,direction)
 SELECT $1,$2,$5::date,$3,$4 WHERE EXISTS(SELECT FROM selected) RETURNING id),
 lines AS(INSERT INTO fin_lines(settlement_id,claim_id,revision) SELECT h.id,c.id,c.revision FROM selected c,header h RETURNING claim_id),
 advance AS(UPDATE fin_claims c SET state='settling' FROM lines WHERE c.id=lines.claim_id)
 SELECT id FROM header`, a.DepartmentID, in.PayeeID, in.Currency, in.Direction, in.Month+"-01").Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return z, domain.Conflict("no_verified_claims", "No eligible verified claim for this payee, month and currency")
		}
		if e != nil {
			return z, check(e)
		}
		if e = domain.Audit(ctx, tx, a, "finance.settle", "settlement", id, in.Month, 1); e != nil {
			return z, e
		}
		return settlement(ctx, tx, a.DepartmentID, id)
	})
}

const paymentJSON = `jsonb_build_object('id',p.id,'settlementId',p.settlement_id,'paidOn',p.paid_on,'amount',p.amount::text,'evidenceId',p.evidence_id)`

func RecordPayment(ctx context.Context, s *domain.Store, a core.Actor, id string, in PaymentInput) (Payment, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Payment, error) {
		var z Payment
		if !decimal.MatchString(in.Amount) || !day(in.PaidOn) || !validText(in.Key, 128) {
			return z, domain.Invalid("payment")
		}
		var payee string
		e := tx.QueryRow(ctx, `SELECT payee_id FROM fin_settlements WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, a.DepartmentID).Scan(&payee)
		if e != nil {
			return z, check(e)
		}
		if payee == a.UserID {
			return z, core.Fail(403, "self_payment", "Cannot post own payment")
		}
		var posting string
		var same bool
		e = tx.QueryRow(ctx, `SELECT id,posted_by=$3 AND amount=$4::numeric AND paid_on=$5::date AND evidence_id=$6 FROM fin_payments WHERE settlement_id=$1 AND request_key=$2`, id, in.Key, a.UserID, in.Amount, in.PaidOn, in.EvidenceID).Scan(&posting, &same)
		if e == nil && !same {
			return z, wrongState()
		}
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return z, check(e)
		}
		if errors.Is(e, pgx.ErrNoRows) {
			if e = file(ctx, tx, a, in.EvidenceID); e != nil {
				return z, e
			}
			var ok bool
			e = tx.QueryRow(ctx, `SELECT coalesce($2::numeric>0 AND $2::numeric<=sum(c.unpaid) AND (bool_and(p.allow_partial) OR $2::numeric=sum(c.unpaid))
 AND bool_and($3::date>=c.occurred_on AND $3::date>=s.month AND (p.allow_cross_month OR $3::date<(s.month+interval '1 month')::date))
 AND bool_and(c.state IN ('settling','settled')),false) FROM fin_fact_balances c JOIN fin_policies p ON p.id=c.policy_id JOIN fin_settlements s ON s.id=c.settlement_id WHERE s.id=$1`, id, in.Amount, in.PaidOn).Scan(&ok)
			if e != nil {
				return z, e
			}
			if !ok {
				return z, domain.Conflict("payment_not_payable", "Over balance, partial or payment date not approved")
			}
			e = tx.QueryRow(ctx, `INSERT INTO fin_payments(settlement_id,posted_by,request_key,amount,paid_on,evidence_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, id, a.UserID, in.Key, in.Amount, in.PaidOn, in.EvidenceID).Scan(&posting)
			if e != nil {
				return z, check(e)
			}
			// Stable ID order is the approved supported allocation method. One allocation
			// fact per line; B1 receives its own allocation link, not another expense.
			_, e = tx.Exec(ctx, `WITH balances AS(SELECT id,unpaid,coalesce(sum(unpaid) OVER (ORDER BY id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING),0) before FROM fin_fact_balances WHERE settlement_id=$1 AND unpaid>0), applied AS(INSERT INTO fin_allocations(settlement_id,payment_id,claim_id,amount) SELECT $1,$2,id,least(unpaid,$3::numeric-before) FROM balances WHERE before<$3::numeric RETURNING claim_id,amount) INSERT INTO acq_fee_allocations(source_id,payment_id,amount) SELECT c.source_id,$2,v.amount FROM applied v JOIN fin_claims c ON c.id=v.claim_id WHERE c.kind='frontend'`, id, posting, in.Amount)
			if e != nil {
				return z, check(e)
			}
			_, e = tx.Exec(ctx, `UPDATE fin_claims c SET state='settled' FROM fin_fact_balances f WHERE c.id=f.id AND f.settlement_id=$1 AND f.unpaid=0 AND c.state='settling'`, id)
			if e != nil {
				return z, e
			}
			if e = domain.Audit(ctx, tx, a, "finance.pay", "payment", posting, "", 1); e != nil {
				return z, e
			}
		}
		return domain.ScanJSON[Payment](tx.QueryRow(ctx, `SELECT `+paymentJSON+` FROM fin_payments p WHERE id=$1`, posting))
	})
}

const receiptJSON = `jsonb_strip_nulls(jsonb_build_object('id',r.id,'contractId',r.contract_id,'receivedOn',r.received_on,'dueOn',r.due_on,'accountType',r.account_type,'company',r.company,'evidenceId',r.evidence_id,'currency',c.currency,'amount',r.amount::text,'receivable',c.receivable::text,'received',c.received::text,'outstanding',c.outstanding::text))`

func RecordReceipt(ctx context.Context, s *domain.Store, a core.Actor, id string, in ReceiptInput) (Receipt, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Receipt, error) {
		var z Receipt
		if !decimal.MatchString(in.Amount) || !day(in.ReceivedOn) || in.DueOn != "" && !day(in.DueOn) || !validText(in.Key, 128) || !validText(in.Company, 128) || (in.AccountType != "public" && in.AccountType != "private") {
			return z, domain.Invalid("receipt")
		}
		var contract string
		e := tx.QueryRow(ctx, `SELECT id FROM acq_contracts WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, a.DepartmentID).Scan(&contract)
		if e != nil {
			return z, check(e)
		}
		var rid string
		var same bool
		e = tx.QueryRow(ctx, `SELECT id,posted_by=$3 AND amount=$4::numeric AND received_on=$5::date AND due_on IS NOT DISTINCT FROM nullif($6,'')::date AND account_type=$7 AND company=$8 AND evidence_id=$9 FROM fin_receipts WHERE contract_id=$1 AND request_key=$2`, id, in.Key, a.UserID, in.Amount, in.ReceivedOn, in.DueOn, in.AccountType, in.Company, in.EvidenceID).Scan(&rid, &same)
		if e == nil && !same {
			return z, wrongState()
		}
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return z, check(e)
		}
		if errors.Is(e, pgx.ErrNoRows) {
			if e = file(ctx, tx, a, in.EvidenceID); e != nil {
				return z, e
			}
			rid, e = insertReceipt(ctx, tx, a, id, in)
			if e != nil {
				return z, e
			}
		}
		return domain.ScanJSON[Receipt](tx.QueryRow(ctx, `SELECT `+receiptJSON+` FROM fin_receipts r JOIN fin_contract_balances c ON c.contract_id=r.contract_id WHERE r.id=$1`, rid))
	})
}

// Imported evidence is attached to the selected historical contract by the
// authenticated administrator, not to an impersonated finance employee.
func ImportReceipt(ctx context.Context, tx pgx.Tx, a core.Actor, id string, in ReceiptInput) (string, error) {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT true FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id
 JOIN private_files f ON f.workflow_resource_id=c.id AND f.verified_department_id=c.department_id AND f.purpose='finance_evidence'
 JOIN file_upload_keys k ON k.id=f.id JOIN system_workspace_owners o ON o.binding_id=k.binding_id AND o.user_id=k.user_id
 WHERE o.system_admin AND o.binding_id=current_setting('ymt.system_binding')::uuid AND o.binding_id=$1 AND o.user_id=$2
 AND c.id=$3 AND f.id=$4 FOR UPDATE OF c`, a.BindingID, a.UserID, id, in.EvidenceID).Scan(&allowed)
	if err != nil {
		return "", check(err)
	}
	return insertReceipt(ctx, tx, a, id, in)
}

// Both callers lock the contract before evaluating its outstanding balance.
func insertReceipt(ctx context.Context, tx pgx.Tx, a core.Actor, id string, in ReceiptInput) (string, error) {
	var rid string
	err := tx.QueryRow(ctx, `INSERT INTO fin_receipts(contract_id,posted_by,request_key,amount,received_on,due_on,account_type,company,evidence_id)
 SELECT $1,$2,$3,$4::numeric,$5::date,nullif($6,'')::date,$7,$8,$9 FROM fin_contract_balances v JOIN acq_contracts c ON c.id=v.contract_id
 WHERE c.id=$1 AND $4::numeric>0 AND $4::numeric<=v.outstanding AND $5::date>=c.signed_on
 AND ($4::numeric=v.outstanding OR nullif($6,'')::date >=$5::date) RETURNING id`,
		id, a.UserID, in.Key, in.Amount, in.ReceivedOn, in.DueOn, in.AccountType, in.Company, in.EvidenceID).Scan(&rid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.Conflict("receipt_not_due", "Check contract balance, date and remaining due date")
	}
	if err != nil {
		return "", check(err)
	}
	_, err = tx.Exec(ctx, `UPDATE acq_finance_intakes i SET receipt_status=CASE WHEN c.outstanding=0 THEN 'received' ELSE 'partial' END
 FROM fin_contract_balances c WHERE i.contract_id=c.contract_id AND c.contract_id=$1`, id)
	if err != nil {
		return "", err
	}
	return rid, domain.Audit(ctx, tx, a, "finance.receipt", "receipt", rid, "", 1)
}

func Receipts(ctx context.Context, s *domain.Store, a core.Actor, id string, q Filter) (ReceiptList, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (ReceiptList, error) {
		if e := q.valid(); e != nil {
			return ReceiptList{}, e
		}
		return domain.ScanJSON[ReceiptList](tx.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object('contractId',c.contract_id,'currency',c.currency,'receivable',c.receivable::text,'received',c.received::text,'outstanding',c.outstanding::text,'dueOn',c.due_on,
 'items',coalesce((SELECT jsonb_agg(x ORDER BY rid) FROM(SELECT r.id rid,`+receiptJSON+` x FROM fin_receipts r WHERE r.contract_id=c.contract_id AND (nullif($3,'')::uuid IS NULL OR r.id>nullif($3,'')::uuid) ORDER BY r.id LIMIT $4)p),'[]'))) FROM fin_contract_balances c WHERE c.contract_id=$1 AND c.department_id=$2`, id, a.DepartmentID, q.Cursor, q.limit()))
	})
}
func CreateBook(ctx context.Context, s *domain.Store, a core.Actor, in BookInput) (Book, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Book, error) {
		var b Book
		if !validText(in.Name, 128) {
			return b, domain.Invalid("name")
		}
		e := tx.QueryRow(ctx, `INSERT INTO fin_books(department_id,name) VALUES($1,$2) RETURNING id,name`, a.DepartmentID, in.Name).Scan(&b.ID, &b.Name)
		if e != nil {
			return b, check(e)
		}
		return b, domain.Audit(ctx, tx, a, "finance.create_book", "book", b.ID, in.Name, 1)
	})
}
