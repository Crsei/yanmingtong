-- +goose Up
CREATE TABLE acq_students (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments(id),
    sales_id uuid NOT NULL REFERENCES users(id),
    customer_name text NOT NULL CHECK (btrim(customer_name) <> ''),
    nickname text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, department_id, sales_id)
);
CREATE INDEX acq_students_scope_name ON acq_students(department_id, sales_id, customer_name, id);
CREATE INDEX acq_students_scope_nick ON acq_students(department_id, sales_id, nickname, id) WHERE nickname <> '';

-- One signed fact per lead. The original grant, request digest and result version
-- stay with the fact; replay never reconstructs a result from mutable lead state.
CREATE TABLE acq_contracts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id uuid NOT NULL UNIQUE,
    department_id uuid NOT NULL,
    sales_id uuid NOT NULL,
    student_id uuid NOT NULL,
    student_choice text NOT NULL CHECK (student_choice IN ('new','existing')),
    match_reason text NOT NULL CHECK (btrim(match_reason) <> ''),
    original_file_id uuid NOT NULL UNIQUE REFERENCES private_files(id),
    amount numeric NOT NULL CHECK (amount > 0 AND amount < 1e18 AND scale(amount) <= 4),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    signed_on date NOT NULL,
    signed_version bigint NOT NULL CHECK (signed_version > 1),
    binding_id uuid NOT NULL,
    idempotency_key text NOT NULL CHECK (octet_length(idempotency_key) BETWEEN 1 AND 128),
    request_digest bytea NOT NULL CHECK (octet_length(request_digest) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (department_id, sales_id, lead_id) REFERENCES acq_leads(department_id, sales_id, id),
    FOREIGN KEY (student_id, department_id, sales_id) REFERENCES acq_students(id, department_id, sales_id),
    FOREIGN KEY (sales_id, binding_id) REFERENCES role_bindings(user_id, id),
    UNIQUE (sales_id, binding_id, idempotency_key),
    UNIQUE (id, department_id)
);
CREATE INDEX acq_contracts_scope_student ON acq_contracts(department_id, sales_id, student_id, currency);

-- Independent address spaces for notifications and department-scoped REST reads.
-- A department with no current recipient still has both intake records.
CREATE TABLE acq_finance_intakes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    contract_id uuid NOT NULL UNIQUE,
    department_id uuid NOT NULL,
    receipt_status text NOT NULL DEFAULT 'pending',
    FOREIGN KEY (contract_id, department_id) REFERENCES acq_contracts(id, department_id)
);
CREATE INDEX acq_finance_intakes_page ON acq_finance_intakes(department_id, id);
CREATE TABLE acq_academic_intakes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    contract_id uuid NOT NULL UNIQUE,
    department_id uuid NOT NULL,
    FOREIGN KEY (contract_id, department_id) REFERENCES acq_contracts(id, department_id)
);
CREATE INDEX acq_academic_intakes_page ON acq_academic_intakes(department_id, id);
CREATE INDEX acq_intake_recipient_page ON role_bindings(department_id, id)
    WHERE role IN ('academic','finance');

-- +goose Down
DROP INDEX acq_intake_recipient_page;
DROP TABLE acq_academic_intakes, acq_finance_intakes, acq_contracts, acq_students;
