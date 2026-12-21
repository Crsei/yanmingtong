-- +goose Up
CREATE INDEX edu_lesson_student_history ON edu_lesson_facts(student_id,occurred_on DESC,created_at DESC,id DESC);
CREATE INDEX acq_contracts_student ON acq_contracts(student_id);
CREATE INDEX fin_claims_verified_student ON fin_claims(student_id,department_id)
 WHERE student_id IS NOT NULL AND state IN ('verified','settling','settled');

-- The null-currency group retains lesson counts and durations even when there
-- is no price, contract or ledger entry. Never assign such a lesson a currency.
CREATE VIEW fin_student_balance_groups AS
WITH facts AS (
    SELECT department_id,student_id,currency,receivable AS contract_amount,received,
           NULL::numeric AS lesson_cost,NULL::numeric AS verified_cost,
           NULL::integer AS minutes,false AS pending_proof,false AS verified_lesson
    FROM fin_contract_balances
    UNION ALL
    SELECT s.department_id,l.student_id,
           CASE WHEN l.entry_fee IS NOT NULL THEN 'CNY' ELSE l.teacher_quote->>'currency' END,
           NULL,NULL,coalesce(l.entry_fee,(l.teacher_quote->>'amount')::numeric),NULL,
           l.minutes,l.entry_binding_id IS NOT NULL AND l.attendance_file_id IS NULL,c.id IS NOT NULL
    FROM edu_recorded_lessons l JOIN acq_students s ON s.id=l.student_id
    LEFT JOIN fin_claims c ON c.kind='lesson' AND c.source_id=l.id
        AND c.department_id=s.department_id AND c.student_id=l.student_id
        AND c.state IN ('verified','settling','settled')
    UNION ALL
    -- Current revisions only, including signed corrections. Do not join
    -- payments: verification changes accrued cost, not cash received or paid.
    SELECT c.department_id,c.student_id,c.currency,NULL,NULL,NULL,
           CASE c.direction WHEN 'in' THEN -r.amount ELSE r.amount END,NULL,false,false
    FROM fin_claims c JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision)
    WHERE c.student_id IS NOT NULL AND c.state IN ('verified','settling','settled')
), amounts AS (
    SELECT department_id,student_id,currency,
           coalesce(sum(contract_amount),0.00) AS contract_amount,coalesce(sum(received),0.00) AS received,
           coalesce(sum(lesson_cost),0.00) AS lesson_cost,coalesce(sum(verified_cost),0.00) AS verified_cost,
           coalesce(sum(lesson_cost) FILTER (WHERE NOT verified_lesson),0.00) AS unverified_lesson_cost,
           count(lesson_cost) AS priced_count,count(verified_cost) AS verified_count,
           count(minutes) AS lesson_count,sum(minutes) AS lesson_minutes,count(*) FILTER (WHERE pending_proof) AS pending_proof_count,
           (sum(count(*) FILTER (WHERE minutes IS NOT NULL AND lesson_cost IS NULL AND NOT verified_lesson))
               OVER (PARTITION BY department_id,student_id))::bigint AS unknown_lesson_count
    FROM facts GROUP BY department_id,student_id,currency
)
SELECT *,CASE WHEN contract_amount>0 AND unknown_lesson_count=0
              THEN contract_amount-verified_cost-unverified_lesson_cost END AS estimated_profit
FROM amounts;

CREATE VIEW fin_student_balances_by_currency AS
SELECT department_id,student_id,currency,contract_amount,received,lesson_cost,verified_cost,
       estimated_profit,unverified_lesson_cost,unknown_lesson_count
FROM fin_student_balance_groups WHERE currency IS NOT NULL;

-- +goose Down
DROP VIEW fin_student_balances_by_currency,fin_student_balance_groups;
DROP INDEX fin_claims_verified_student,acq_contracts_student,edu_lesson_student_history;
