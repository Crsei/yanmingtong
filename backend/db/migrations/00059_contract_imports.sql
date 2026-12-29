-- +goose Up
-- A historical contract is still a native signed contract. The original
-- number, optional attribution and replay evidence belong to that signing,
-- not to a mutable student profile or to a newly invented referral.
CREATE TABLE acq_contract_imports (
    contract_id uuid PRIMARY KEY REFERENCES acq_contracts,
    contract_number text NOT NULL CHECK(length(btrim(contract_number)) BETWEEN 1 AND 80),
    blogger_binding_id uuid REFERENCES role_bindings,
    intermediary text NOT NULL,
    referrer text NOT NULL,
    digest bytea NOT NULL CHECK(octet_length(digest)=32)
);
CREATE UNIQUE INDEX acq_import_number ON acq_contract_imports(lower(contract_number));
CREATE TABLE fin_receipt_imports (
    receipt_id uuid PRIMARY KEY REFERENCES fin_receipts,
    receipt_number text NOT NULL CHECK(length(btrim(receipt_number)) BETWEEN 1 AND 80),
    digest bytea NOT NULL CHECK(octet_length(digest)=32)
);
CREATE UNIQUE INDEX fin_import_number ON fin_receipt_imports(lower(receipt_number));
CREATE TRIGGER acq_contract_import_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON acq_contract_imports
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER fin_receipt_import_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_receipt_imports
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- A directly enrolled student's first imported signing adopts the exact
-- existing plan. Preserve its deliveries, lesson history and assignments.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION edu_receive_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT FROM acq_plans WHERE lead_id=NEW.lead_id AND direct_student_id=NEW.student_id AND department_id=NEW.department_id) THEN
    UPDATE acq_academic_intakes SET contract_id=NEW.id,direct_student_id=NULL
        WHERE direct_student_id=NEW.student_id AND department_id=NEW.department_id;
    IF NOT FOUND THEN RAISE EXCEPTION 'Missing direct intake'; END IF;
    UPDATE acq_plans SET direct_student_id=NULL WHERE lead_id=NEW.lead_id;
    RETURN NULL;
 END IF;
 INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p WHERE lead_id=NEW.lead_id;
 INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes) SELECT id,lead_id,'other',content,target,deadline,status,notes FROM acq_deliveries WHERE lead_id=NEW.lead_id;
 RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
LOCK TABLE acq_contract_imports,fin_receipt_imports IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM acq_contract_imports) OR EXISTS(SELECT FROM fin_receipt_imports) THEN
    RAISE EXCEPTION 'Imported contracts exist; restore a coordinated snapshot instead';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE fin_receipt_imports,acq_contract_imports;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION edu_receive_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p WHERE lead_id=NEW.lead_id;
 INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes) SELECT id,lead_id,'other',content,target,deadline,status,notes FROM acq_deliveries WHERE lead_id=NEW.lead_id;
 RETURN NULL;
END $$;
-- +goose StatementEnd
