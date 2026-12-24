-- +goose Up
-- A month is not a lesson date. Keep the original precision and amount without
-- manufacturing a student, delivery, claim, rate or payment.
CREATE TABLE fin_non_hourly_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments,
    employee_id uuid NOT NULL REFERENCES users,
    creator_id uuid NOT NULL,
    creator_binding_id uuid NOT NULL,
    FOREIGN KEY (creator_id,creator_binding_id) REFERENCES role_bindings(user_id,id),
    reference text NOT NULL CHECK (length(btrim(reference)) BETWEEN 1 AND 80),
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-[0-9]{2}(-[0-9]{2})?$' AND
        (CASE WHEN length(period)=7 THEN period||'-01' ELSE period END)::date IS NOT NULL),
    subject text NOT NULL CHECK (length(subject)<=128),
    content text NOT NULL CHECK (length(btrim(content)) BETWEEN 1 AND 2048),
    category text NOT NULL CHECK (length(category) BETWEEN 1 AND 32 AND category=btrim(category) AND category !~ '[[:cntrl:]]'),
    amount fin_money NOT NULL CHECK (amount>0 AND amount<1e10 AND scale(amount)<=2),
    proof_url text CHECK (proof_url ~ '^https?://' AND length(proof_url)<=2048),
    proof_file_id uuid REFERENCES private_files,
    attendance_file_id uuid REFERENCES private_files,
    CHECK (attendance_file_id IS NULL OR attendance_file_id IS DISTINCT FROM proof_file_id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX fin_non_hourly_reference ON fin_non_hourly_records(department_id,lower(reference));
CREATE INDEX fin_non_hourly_department ON fin_non_hourly_records(department_id,created_at DESC,id DESC);
CREATE INDEX fin_non_hourly_employee ON fin_non_hourly_records(department_id,employee_id,created_at DESC,id DESC);
CREATE UNIQUE INDEX fin_non_hourly_proof ON fin_non_hourly_records(proof_file_id) WHERE proof_file_id IS NOT NULL;
CREATE UNIQUE INDEX fin_non_hourly_attendance ON fin_non_hourly_records(attendance_file_id) WHERE attendance_file_id IS NOT NULL;
CREATE TABLE fin_non_hourly_reviews (
    record_id uuid PRIMARY KEY REFERENCES fin_non_hourly_records,
    reviewer_id uuid NOT NULL,
    reviewer_binding_id uuid NOT NULL,
    FOREIGN KEY (reviewer_id,reviewer_binding_id) REFERENCES role_bindings(user_id,id),
    decision text NOT NULL CHECK (decision IN ('verify','reject')),
    reason text NOT NULL CHECK (length(reason)<=2048),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER fin_non_hourly_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_non_hourly_records
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER fin_non_hourly_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON fin_non_hourly_reviews
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- Both kinds use the same worksheet column. Serialize just the disputed key,
-- including when the manual endpoint races an import in the other table.
-- +goose StatementBegin
CREATE FUNCTION fin_check_entry_reference() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(NEW.department_id::text),hashtext(lower(NEW.reference)));
    IF (TG_TABLE_NAME='fin_non_hourly_records' AND EXISTS (
        SELECT FROM edu_lesson_imports WHERE department_id=NEW.department_id AND reference=lower(NEW.reference)))
    OR (TG_TABLE_NAME='edu_lesson_imports' AND EXISTS (
        SELECT FROM fin_non_hourly_records WHERE department_id=NEW.department_id AND lower(reference)=lower(NEW.reference))) THEN
        RAISE EXCEPTION 'Entry reference already used for another kind of record' USING ERRCODE='23505';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_entry_reference BEFORE INSERT ON fin_non_hourly_records
    FOR EACH ROW EXECUTE FUNCTION fin_check_entry_reference();
CREATE TRIGGER edu_entry_reference BEFORE INSERT ON edu_lesson_imports
    FOR EACH ROW EXECUTE FUNCTION fin_check_entry_reference();

-- +goose StatementBegin
CREATE FUNCTION fin_check_non_hourly_review() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM fin_non_hourly_records r JOIN system_workspace_targets b ON b.department_id=r.department_id
        WHERE r.id=NEW.record_id AND b.binding_id=NEW.reviewer_binding_id AND b.role='finance'
        AND b.user_id=NEW.reviewer_id AND b.user_id NOT IN (r.creator_id,r.employee_id)) THEN
        RAISE EXCEPTION 'Independent department finance reviewer required' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_non_hourly_review_guard BEFORE INSERT ON fin_non_hourly_reviews
    FOR EACH ROW EXECUTE FUNCTION fin_check_non_hourly_review();

-- +goose Down
LOCK TABLE fin_non_hourly_records,fin_non_hourly_reviews IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM fin_non_hourly_records) THEN
        RAISE EXCEPTION 'Non-hourly records exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER edu_entry_reference ON edu_lesson_imports;
DROP TABLE fin_non_hourly_reviews,fin_non_hourly_records;
DROP FUNCTION fin_check_non_hourly_review(),fin_check_entry_reference();
