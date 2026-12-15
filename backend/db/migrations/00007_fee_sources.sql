-- +goose Up
-- Store the complete approved rule in one row: after publication even adding a
-- line would change the rule. A new effective date requires a new version.
CREATE TABLE acq_fee_policies (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    origin text NOT NULL CHECK (origin IN ('sales','blogger')),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    version text NOT NULL CHECK (length(btrim(version)) BETWEEN 1 AND 96),
    approval_ref text NOT NULL CHECK (length(btrim(approval_ref)) BETWEEN 1 AND 256),
    effective_from date NOT NULL,
    effective_until date CHECK (effective_until > effective_from),
    precision_digits integer NOT NULL CHECK (precision_digits BETWEEN 0 AND 4),
    rounding text NOT NULL CHECK (rounding IN ('half_up','down')),
    lines jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array' AND jsonb_array_length(lines) BETWEEN 1 AND 64),
    published_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (department_id,origin,currency,version),
    UNIQUE (department_id,origin,currency,effective_from)
);

CREATE TABLE acq_fee_sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    contract_id uuid NOT NULL REFERENCES acq_contracts(id),
    student_id uuid NOT NULL REFERENCES acq_students(id),
    department_id uuid NOT NULL REFERENCES departments(id),
    policy_id uuid NOT NULL REFERENCES acq_fee_policies(id),
    origin text NOT NULL CHECK (origin IN ('sales','blogger')),
    line_key text NOT NULL,
    category text NOT NULL CHECK (category IN ('intermediary','blogger','consulting','channel','sales','operations')),
    report_group text NOT NULL CHECK (report_group IN ('personnel','blogger','consulting','operations')),
    payee_id uuid NOT NULL REFERENCES users(id),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    occurred_on date NOT NULL,
    basis text NOT NULL CHECK (basis IN ('contract_amount','fixed_amount','referral_unit_price')),
    basis_amount numeric NOT NULL CHECK (basis_amount > 0 AND basis_amount < 1e18 AND scale(basis_amount) <= 4),
    rate numeric NOT NULL CHECK (rate > 0 AND rate <= 1 AND scale(rate) <= 8),
    amount numeric NOT NULL CHECK (amount >= 0 AND amount < 'Infinity'::numeric AND scale(amount) <= 4),
    UNIQUE (contract_id,line_key)
);
CREATE INDEX acq_fee_sources_student_idx ON acq_fee_sources(student_id,department_id,currency,id);
CREATE INDEX acq_fee_sources_month_idx ON acq_fee_sources(department_id,date_trunc('month',occurred_on::timestamp),id);

-- Only actual payment allocations go here. B1 never inserts a payment or
-- marks a fee settled. B4's payment writer must use its real payment ID.
CREATE TABLE acq_fee_allocations (
    source_id uuid NOT NULL REFERENCES acq_fee_sources(id),
    payment_id uuid NOT NULL,
    amount numeric NOT NULL CHECK (amount > 0 AND amount < 'Infinity'::numeric AND scale(amount) <= 4),
    PRIMARY KEY (source_id,payment_id)
);
-- +goose StatementBegin
CREATE FUNCTION acq_fee_limit_payment() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_total numeric;
BEGIN
    -- SUM after acquiring the lock needs a fresh snapshot of prior allocations.
    IF current_setting('transaction_isolation') = 'repeatable read' THEN
        RAISE EXCEPTION 'fee allocation requires read committed or serializable isolation';
    END IF;
    SELECT amount INTO STRICT source_total FROM acq_fee_sources WHERE id=NEW.source_id FOR UPDATE;
    IF NEW.amount + (SELECT coalesce(sum(a.amount),0) FROM acq_fee_allocations a WHERE a.source_id=NEW.source_id) > source_total THEN
        RAISE EXCEPTION 'fee allocation exceeds the source amount' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END; $$;
-- +goose StatementEnd
CREATE TRIGGER acq_fee_allocation_limit BEFORE INSERT ON acq_fee_allocations FOR EACH ROW EXECUTE FUNCTION acq_fee_limit_payment();

-- Roll up allocations at their own grain before any report sums fee lines.
CREATE VIEW acq_fee_balances AS
SELECT s.*,p.version AS rule_version,coalesce(a.paid,0) AS paid,s.amount-coalesce(a.paid,0) AS unpaid
FROM acq_fee_sources s
JOIN acq_fee_policies p ON p.id=s.policy_id
LEFT JOIN LATERAL (SELECT sum(amount) AS paid FROM acq_fee_allocations WHERE source_id=s.id) a ON true;

-- +goose StatementBegin
CREATE FUNCTION acq_fee_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'published fee rules, sources and payment allocations are immutable' USING ERRCODE='55000';
END; $$;
-- +goose StatementEnd
CREATE TRIGGER acq_fee_policy_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_fee_policies FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER acq_fee_source_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_fee_sources FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER acq_fee_payment_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_fee_allocations FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- +goose Down
DROP VIEW acq_fee_balances;
DROP TABLE acq_fee_allocations,acq_fee_sources,acq_fee_policies;
DROP FUNCTION acq_fee_limit_payment(),acq_fee_immutable();
