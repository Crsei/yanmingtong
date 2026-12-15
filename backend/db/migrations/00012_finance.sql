-- +goose Up
-- Configuration is deliberately empty. Every publication names its external approval.
CREATE DOMAIN fin_money AS numeric CHECK (VALUE >= 0 AND VALUE < 1e18 AND scale(VALUE)<=4);
CREATE TABLE fin_payees(department_id uuid NOT NULL REFERENCES departments,user_id uuid NOT NULL REFERENCES users,kind text NOT NULL CHECK(kind IN ('teacher','fixed','vendor','frontend')), approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''),PRIMARY KEY(department_id,user_id,kind));
CREATE TABLE fin_policies(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,
 kind text NOT NULL CHECK(kind IN ('lesson','frontend','fixed','extra','project','labor','patent','expense','correction')),category text NOT NULL CHECK(btrim(category)<>''),track text NOT NULL,
 version text NOT NULL CHECK(btrim(version)<>''),approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''), valid_from date NOT NULL,valid_until date NOT NULL CHECK(valid_until>valid_from),currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),rate numeric CHECK(rate>0 AND rate<1e18 AND scale(rate)<=8),digits integer NOT NULL CHECK(digits BETWEEN 0 AND 4), rounding text NOT NULL CHECK(rounding IN ('half_up','down')), allow_partial boolean NOT NULL,allow_cross_month boolean NOT NULL,
 minutes_per_unit integer CHECK(minutes_per_unit>0),CHECK((kind='lesson')=(minutes_per_unit IS NOT NULL)),
 CHECK ((kind='lesson')=(rate IS NOT NULL)),CHECK(kind<>'lesson' OR ((track IN ('design','engineering','management')) AND (category IN ('paper','patent','competition','other') OR (track='design' AND category IN ('portfolio','design_software')) OR (track IN ('engineering','management') AND category='gpa')))),UNIQUE(department_id,kind,category,version));
CREATE TABLE fin_books(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,name text NOT NULL CHECK(btrim(name)<>''),UNIQUE(department_id,name),UNIQUE(department_id,id));
CREATE TABLE fin_budgets(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,kind text NOT NULL CHECK(kind IN ('fixed','extra','project','labor','patent','expense','correction')),category text NOT NULL,payee_id uuid NOT NULL REFERENCES users,student_id uuid REFERENCES acq_students,patent_id uuid,book_id uuid,original_claim_id uuid,direction text NOT NULL CHECK(direction IN ('in','out')),occurred_on date NOT NULL,currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),ceiling fin_money NOT NULL CHECK(ceiling>0),external_key text NOT NULL CHECK(btrim(external_key)<>''),approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''), detail text NOT NULL CHECK(btrim(detail)<>''), UNIQUE(department_id,external_key),FOREIGN KEY(department_id,book_id) REFERENCES fin_books(department_id,id),CHECK(kind<>'fixed' OR student_id IS NULL),CHECK((kind='patent')=(patent_id IS NOT NULL)), CHECK((kind='correction')=(original_claim_id IS NOT NULL)),CHECK(direction='out' OR kind='correction'));
CREATE TABLE fin_forecasts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,student_id uuid REFERENCES acq_students,currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),amount fin_money NOT NULL,detail text NOT NULL,approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''),UNIQUE(department_id,student_id,currency));
CREATE TABLE fin_claims(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), department_id uuid NOT NULL REFERENCES departments,student_id uuid REFERENCES acq_students,payee_id uuid NOT NULL REFERENCES users,creator_id uuid NOT NULL REFERENCES users,kind text NOT NULL,category text NOT NULL, source_id uuid NOT NULL, policy_id uuid NOT NULL REFERENCES fin_policies,occurred_on date NOT NULL,currency text NOT NULL,direction text NOT NULL CHECK(direction IN ('out','in')), base_units numeric NOT NULL CHECK(base_units>0),unit_rate numeric NOT NULL CHECK(unit_rate>0),revision bigint NOT NULL DEFAULT 1,state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','pending','rejected','verified','settling','settled')),UNIQUE(kind,source_id));
ALTER TABLE fin_budgets ADD FOREIGN KEY(original_claim_id) REFERENCES fin_claims;
CREATE UNIQUE INDEX fin_one_original_reversal ON fin_budgets(original_claim_id) WHERE direction='in';
CREATE TABLE fin_revisions(claim_id uuid NOT NULL REFERENCES fin_claims,revision bigint NOT NULL,units numeric NOT NULL CHECK(units>0),amount fin_money NOT NULL CHECK(amount>0),description text NOT NULL CHECK(btrim(description)<>''),evidence_id uuid NOT NULL REFERENCES private_files,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(claim_id,revision));
CREATE TABLE fin_reviews(claim_id uuid NOT NULL,revision bigint NOT NULL,decision text NOT NULL CHECK(decision IN ('reject','verify')),reason text NOT NULL,reviewer_id uuid NOT NULL REFERENCES users,evidence_id uuid REFERENCES private_files,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(claim_id,revision),FOREIGN KEY(claim_id,revision) REFERENCES fin_revisions,CHECK((decision='reject' AND btrim(reason)<>'') OR (decision='verify' AND evidence_id IS NOT NULL)));
CREATE TABLE fin_settlements(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,month date NOT NULL CHECK(extract(day from month)=1),payee_id uuid NOT NULL REFERENCES users,currency text NOT NULL,direction text NOT NULL CHECK(direction IN ('out','in')),created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE fin_lines(settlement_id uuid NOT NULL REFERENCES fin_settlements,claim_id uuid PRIMARY KEY REFERENCES fin_claims,revision bigint NOT NULL,FOREIGN KEY(claim_id,revision) REFERENCES fin_revisions,UNIQUE(settlement_id,claim_id));
CREATE INDEX fin_lines_period ON fin_lines(settlement_id);
CREATE TABLE fin_payments(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),settlement_id uuid NOT NULL REFERENCES fin_settlements,posted_by uuid NOT NULL REFERENCES users,request_key text NOT NULL,amount fin_money NOT NULL CHECK(amount>0),paid_on date NOT NULL,evidence_id uuid NOT NULL UNIQUE REFERENCES private_files,UNIQUE(settlement_id,request_key),UNIQUE(settlement_id,id));
CREATE TABLE fin_allocations(payment_id uuid NOT NULL,settlement_id uuid NOT NULL,claim_id uuid NOT NULL,amount fin_money NOT NULL CHECK(amount>0),PRIMARY KEY(payment_id,claim_id),FOREIGN KEY(settlement_id,payment_id) REFERENCES fin_payments(settlement_id,id),FOREIGN KEY(settlement_id,claim_id) REFERENCES fin_lines(settlement_id,claim_id));
CREATE INDEX fin_allocations_claim ON fin_allocations(claim_id);
CREATE TABLE fin_receipts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),contract_id uuid NOT NULL REFERENCES acq_contracts,posted_by uuid NOT NULL REFERENCES users,request_key text NOT NULL,amount fin_money NOT NULL CHECK(amount>0),received_on date NOT NULL,due_on date,account_type text NOT NULL CHECK(account_type IN ('public','private')), company text NOT NULL CHECK(btrim(company)<>''),evidence_id uuid NOT NULL UNIQUE REFERENCES private_files,created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(contract_id,request_key));
CREATE TABLE fin_dividend_grants(slot text PRIMARY KEY CHECK(slot IN ('all_1','all_2','engineering','humanities')),user_id uuid NOT NULL UNIQUE REFERENCES users,department_id uuid REFERENCES departments,approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''), CHECK((slot IN ('all_1','all_2'))=(department_id IS NULL)));
CREATE TABLE fin_dividends(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),department_id uuid NOT NULL REFERENCES departments,currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),amount fin_money NOT NULL CHECK(amount>0),settled_on date,evidence_ref text NOT NULL CHECK(btrim(evidence_ref)<>''),approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''));
CREATE VIEW fin_fact_balances AS SELECT c.*,r.amount,r.units,r.description,r.evidence_id,coalesce(a.paid,0) AS paid,r.amount-coalesce(a.paid,0) AS unpaid,l.settlement_id,a.last_payment_on FROM fin_claims c JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision) LEFT JOIN fin_lines l ON l.claim_id=c.id LEFT JOIN LATERAL(SELECT sum(t.amount) paid,max(p.paid_on) last_payment_on FROM fin_allocations t JOIN fin_payments p ON p.id=t.payment_id WHERE t.claim_id=c.id) a ON true;
CREATE VIEW fin_student_totals AS SELECT student_id,department_id,currency,sum(CASE direction WHEN 'out' THEN amount ELSE -amount END) accrued,sum(CASE direction WHEN 'out' THEN paid ELSE -paid END) paid FROM fin_fact_balances WHERE student_id IS NOT NULL AND state IN ('verified','settling','settled') GROUP BY student_id,department_id,currency;
CREATE VIEW fin_contract_balances AS SELECT c.id contract_id,c.student_id,c.department_id,c.currency,c.amount receivable,coalesce(r.received,0) received,c.amount-coalesce(r.received,0) outstanding,(SELECT x.due_on FROM fin_receipts x WHERE x.contract_id=c.id ORDER BY x.created_at DESC,x.id DESC LIMIT 1) due_on FROM acq_contracts c LEFT JOIN LATERAL(SELECT sum(amount) received FROM fin_receipts WHERE contract_id=c.id)r ON true;
CREATE VIEW fin_reconciliation_health AS SELECT
 (SELECT count(*) FROM fin_claims WHERE state='pending') pending_reviews,
 ((SELECT count(*) FROM fin_payments p WHERE p.amount<>(SELECT coalesce(sum(a.amount),0) FROM fin_allocations a WHERE a.payment_id=p.id))
 +(SELECT count(*) FROM fin_fact_balances c WHERE c.paid>c.amount OR (c.state='settled')<>(c.paid=c.amount) OR (c.kind='frontend' AND c.paid<>(SELECT f.paid FROM acq_fee_balances f WHERE f.id=c.source_id)))) reconciliation_differences;
-- +goose StatementBegin
CREATE FUNCTION fin_file_access(f uuid,b uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM role_bindings rb JOIN users u ON rb.user_id=u.id
 WHERE rb.id=b AND rb.role='finance' AND u.disabled_at IS NULL AND rb.valid_from<=now() AND (rb.valid_until IS NULL OR rb.valid_until>now())
 AND (EXISTS(SELECT 1 FROM fin_claims c JOIN fin_revisions r ON c.id=r.claim_id
     LEFT JOIN fin_reviews v ON (v.claim_id,v.revision)=(r.claim_id,r.revision)
     LEFT JOIN edu_lesson_facts l ON c.kind='lesson' AND l.id=c.source_id
     WHERE c.department_id=rb.department_id AND c.state<>'draft' AND f IN (r.evidence_id,v.evidence_id,l.proof_file_id))
 OR EXISTS(SELECT 1 FROM fin_payments p JOIN fin_settlements s ON s.id=p.settlement_id WHERE s.department_id=rb.department_id AND p.evidence_id=f)
 OR EXISTS(SELECT 1 FROM fin_receipts r JOIN acq_contracts c ON c.id=r.contract_id WHERE c.department_id=rb.department_id AND r.evidence_id=f))) $$;
-- +goose StatementEnd
CREATE FUNCTION fin_amount(kind text,qty numeric,rate numeric,digits int,rounding text) RETURNS numeric LANGUAGE sql IMMUTABLE STRICT AS $$ SELECT CASE WHEN kind<>'lesson' THEN qty*rate WHEN rounding='half_up' THEN round(qty*rate,digits) ELSE trunc(qty*rate,digits) END $$;
-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['fin_payees','fin_policies','fin_budgets','fin_revisions','fin_reviews','fin_lines','fin_payments','fin_allocations','fin_receipts','fin_dividends'] LOOP EXECUTE format('CREATE TRIGGER fin_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable()',t); END LOOP; END $$;
-- +goose StatementEnd
-- Evidence references in this isolated register are offline custody keys,
-- not a bearer URL, shared upload or account/identity lookup.
ALTER TABLE fin_dividends ADD CHECK(evidence_ref ~ '^[A-Za-z0-9_-]{1,120}$');
ALTER TABLE fin_claims ADD COLUMN creator_binding_id uuid NOT NULL REFERENCES role_bindings;
ALTER TABLE fin_budgets ADD CHECK(category NOT IN ('department_public','department_construction') OR student_id IS NULL);
CREATE UNIQUE INDEX fin_monthly_salary ON fin_budgets(department_id,payee_id,currency,date_trunc('month',occurred_on::timestamp)) WHERE kind='fixed';
-- A separate database operator publishes/revokes these authorities. Audit
-- the reference, never the confidential dividend amount or evidence.
-- +goose StatementBegin
CREATE FUNCTION fin_config_audit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE obj jsonb := CASE WHEN TG_OP='DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
BEGIN
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES
 ('finance.config.'||lower(TG_OP),TG_TABLE_NAME,coalesce(obj->>'id',obj->>'user_id'),obj->>'approval_ref',1);
 RETURN NULL;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['fin_policies','fin_payees','fin_budgets','fin_forecasts','fin_dividend_grants','fin_dividends'] LOOP EXECUTE format('CREATE TRIGGER fin_configuration_audit AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION fin_config_audit()',t); END LOOP; END $$;
-- +goose StatementEnd
-- +goose Down
DROP FUNCTION fin_file_access(uuid,uuid),fin_amount(text,numeric,numeric,int,text);
DROP VIEW fin_reconciliation_health,fin_student_totals,fin_fact_balances,fin_contract_balances;
ALTER TABLE fin_budgets DROP CONSTRAINT fin_budgets_original_claim_id_fkey;
DROP TABLE fin_dividends,fin_dividend_grants,fin_receipts,fin_allocations,fin_payments,fin_lines,fin_settlements,fin_reviews,fin_revisions,fin_claims,fin_forecasts,fin_budgets,fin_books,fin_policies,fin_payees;
DROP FUNCTION fin_config_audit();
DROP DOMAIN fin_money;
