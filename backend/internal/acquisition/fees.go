package acquisition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type feeFact struct{ ContractID, StudentID, DepartmentID, SalesID, BloggerID, Origin, Currency, Amount, SignedOn string }

// Called after the contract insert and before the signing transaction commits.
// All monetary operands come from the persisted contract and approved rule,
// never from a rounded intermediate, an HTTP payee or an ambient role.
func (s *Service) applyFees(ctx context.Context, tx pgx.Tx, f feeFact) error {
	var policyID string
	var count int
	var needsUnitPrice, waived bool
	err := tx.QueryRow(ctx, `SELECT id::text,jsonb_array_length(lines),lines @> '[{"basis":"referral_unit_price"}]'::jsonb,no_commission FROM (
		SELECT id,effective_until,lines,no_commission FROM acq_fee_policies p
		WHERE department_id=$1 AND origin=$2 AND currency=$3 AND effective_from<=$4::text::date
		AND NOT EXISTS(SELECT FROM acq_fee_policies n WHERE n.replaces_id=p.id)
		ORDER BY effective_from DESC LIMIT 1
	) current_version WHERE effective_until IS NULL OR $4::text::date<effective_until`,
		f.DepartmentID, f.Origin, f.Currency, f.SignedOn).Scan(&policyID, &count, &needsUnitPrice, &waived)
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict("fee_policy_missing", "该部门、来源、币种及签约日期无已核准费用规则")
	}
	if err != nil {
		return err
	}
	if waived {
		_, err = tx.Exec(ctx, `INSERT INTO acq_fee_waivers(contract_id,policy_id) VALUES($1,$2)`, f.ContractID, policyID)
		return err
	}
	var unitPrice string
	if needsUnitPrice {
		err = tx.QueryRow(ctx, `SELECT r.unit_price::text FROM acq_contracts c JOIN acq_leads l ON l.id=c.lead_id
			JOIN acq_referrals r ON r.id=l.referral_id AND r.department_id=c.department_id
			WHERE c.id=$1 AND r.currency=c.currency AND r.unit_price>0`, f.ContractID).Scan(&unitPrice)
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("fee_basis_unavailable", "已核准规则要求同币种、经登记的有效博主单价")
		}
		if err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO acq_fee_sources(contract_id,student_id,department_id,policy_id,origin,line_key,category,report_group,
		payee_id,currency,occurred_on,basis,basis_amount,rate,amount)
		SELECT c.id,c.student_id,c.department_id,p.id,p.origin,r.key,r.category,r."group",payee.user_id,c.currency,c.signed_on,r.basis,
			b.amount,b.rate,CASE p.rounding WHEN 'half_up' THEN round(b.amount*b.rate,p.precision_digits)
			WHEN 'down' THEN trunc(b.amount*b.rate,p.precision_digits) END
		FROM acq_contracts c JOIN acq_fee_policies p ON p.id=$1 AND p.department_id=c.department_id AND p.currency=c.currency
		CROSS JOIN LATERAL jsonb_to_recordset(p.lines) AS r(key text,category text,"group" text,payee text,"payeeId" text,basis text,rate numeric,amount numeric)
		CROSS JOIN LATERAL (SELECT CASE r.basis WHEN 'contract_amount' THEN c.amount WHEN 'fixed_amount' THEN r.amount
			WHEN 'referral_unit_price' THEN NULLIF($4::text,'')::numeric END AS amount,
			CASE r.basis WHEN 'fixed_amount' THEN 1::numeric ELSE r.rate END AS rate) b
		JOIN LATERAL (SELECT u.id AS user_id FROM users u JOIN role_bindings b ON b.user_id=u.id
			WHERE u.id=CASE r.payee WHEN 'seller' THEN c.sales_id WHEN 'blogger' THEN NULLIF($3::text,'')::uuid WHEN 'explicit' THEN r."payeeId"::uuid END
			AND b.department_id=c.department_id AND (r.payee='explicit' OR b.role=CASE r.payee WHEN 'seller' THEN 'sales' WHEN 'blogger' THEN 'blogger' END)
			AND u.disabled_at IS NULL AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
			ORDER BY b.id LIMIT 1 FOR SHARE OF u,b) payee ON true
		WHERE c.id=$2`, policyID, f.ContractID, f.BloggerID, unitPrice)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(count) {
		return conflict("fee_payee_ineligible", "费用受益人在该部门没有对应有效身份")
	}
	return nil
}
