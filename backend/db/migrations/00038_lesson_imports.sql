-- +goose Up
-- Preserve the original number even after a lesson is corrected. Neither the
-- workbook nor its private evidence belongs in a second copy of the ledger.
CREATE TABLE edu_lesson_imports (
    department_id uuid NOT NULL REFERENCES departments,
    reference text NOT NULL CHECK (length(reference) BETWEEN 1 AND 80),
    digest bytea NOT NULL CHECK (octet_length(digest) = 32),
    lesson_id uuid NOT NULL UNIQUE REFERENCES edu_lesson_facts,
    PRIMARY KEY (department_id, reference)
);
CREATE TRIGGER edu_lesson_imports_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_lesson_imports
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- +goose Down
LOCK TABLE edu_lesson_imports IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM edu_lesson_imports) THEN
        RAISE EXCEPTION 'Imported lesson references exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE edu_lesson_imports;
