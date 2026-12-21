-- +goose Up
-- The original lesson remains immutable. A single additional proof may only
-- belong to an imported lesson; the effective read model includes that proof.
CREATE TABLE edu_lesson_attendance_supplements (
    lesson_id uuid PRIMARY KEY REFERENCES edu_lesson_imports(lesson_id),
    file_id uuid NOT NULL UNIQUE REFERENCES private_files,
    binding_id uuid NOT NULL REFERENCES role_bindings,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER edu_lesson_attendance_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_lesson_attendance_supplements
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source,
    ADD CONSTRAINT lesson_entry_source CHECK (
        num_nonnulls(entry_binding_id,recorded_by_teacher)<=1
        AND (recorded_by_teacher IS NOT NULL)=(teacher_quote IS NOT NULL)
        AND (teacher_note IS NULL OR (recorded_by_teacher IS NOT NULL AND length(teacher_note)<=512))
        AND (entry_binding_id IS NOT NULL OR (entry_hourly_rate IS NULL AND entry_fee IS NULL))
        AND (entry_fee IS NULL OR entry_fee>=0)
        AND (entry_hourly_rate IS NULL OR (entry_hourly_rate>0 AND entry_fee IS NOT NULL AND entry_fee=round(entry_hourly_rate*minutes/60,2)))
        AND ((entry_binding_id IS NULL AND recorded_by_teacher IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
                AND started_at IS NOT NULL AND ended_at IS NOT NULL)
            OR (num_nonnulls(entry_binding_id,recorded_by_teacher)=1 AND entry_category IS NOT NULL
                AND (attendance_file_id IS NULL AND entry_binding_id IS NOT NULL OR attendance_file_id IS NOT NULL AND attendance_file_id IS DISTINCT FROM proof_file_id)
                AND (proof_file_id IS NOT NULL OR proof_url IS NOT NULL)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at-started_at=minutes*interval '1 minute')))));

-- The import reference is created after the lesson, in the same transaction.
-- +goose StatementBegin
CREATE FUNCTION edu_require_lesson_import() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM edu_lesson_imports i JOIN acq_students s ON s.department_id=i.department_id
        WHERE i.lesson_id=NEW.id AND s.id=NEW.student_id) THEN
        RAISE EXCEPTION 'Only an imported lesson can defer attendance' USING ERRCODE='23514';
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER edu_lesson_import_required AFTER INSERT ON edu_lesson_facts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
    WHEN (NEW.entry_binding_id IS NOT NULL AND NEW.attendance_file_id IS NULL)
    EXECUTE FUNCTION edu_require_lesson_import();

CREATE OR REPLACE VIEW edu_recorded_lessons AS
SELECT l.id,l.delivery_id,l.student_id,l.teacher_id,l.occurred_on,l.started_at,l.ended_at,l.minutes,l.units,
       l.category,l.progress_id,l.proof_file_id,l.proof_url,l.created_at,l.entry_binding_id,l.entry_category,
       coalesce(l.attendance_file_id,a.file_id) AS attendance_file_id,l.entry_hourly_rate,l.entry_fee,
       l.recorded_by_teacher,l.teacher_note,l.teacher_quote
FROM edu_lesson_facts l LEFT JOIN edu_lesson_attendance_supplements a ON a.lesson_id=l.id
WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.id);

-- Reject the liability at its source, not only at the payment UI. Historical
-- lessons without an administrative entry keep their original evidence rules.
-- +goose StatementBegin
CREATE FUNCTION fin_require_lesson_attendance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM edu_recorded_lessons l WHERE l.id=NEW.source_id
        AND l.entry_binding_id IS NOT NULL AND l.attendance_file_id IS NULL) THEN
        RAISE EXCEPTION 'Lesson attendance evidence required' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_lesson_attendance_required BEFORE INSERT OR UPDATE OF source_id,kind,state ON fin_claims
    FOR EACH ROW WHEN (NEW.kind='lesson') EXECUTE FUNCTION fin_require_lesson_attendance();

ALTER TABLE edu_advisor_access DROP CONSTRAINT edu_advisor_access_capability_check,
    ADD CONSTRAINT edu_advisor_access_capability_check CHECK (capability IN ('register','assign','feeView'));

-- +goose Down
LOCK TABLE edu_lesson_facts,edu_lesson_attendance_supplements,edu_advisor_access IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM edu_lesson_facts WHERE entry_binding_id IS NOT NULL AND attendance_file_id IS NULL)
       OR EXISTS (SELECT FROM edu_lesson_attendance_supplements) OR EXISTS (SELECT FROM edu_advisor_access WHERE capability='feeView') THEN
        RAISE EXCEPTION 'Deferred evidence or advisor fee permissions exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE edu_advisor_access DROP CONSTRAINT edu_advisor_access_capability_check,
    ADD CONSTRAINT edu_advisor_access_capability_check CHECK (capability IN ('register','assign'));
DROP TRIGGER fin_lesson_attendance_required ON fin_claims;
DROP FUNCTION fin_require_lesson_attendance();
CREATE OR REPLACE VIEW edu_recorded_lessons AS SELECT l.* FROM edu_lesson_facts l
    WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.id);
DROP TRIGGER edu_lesson_import_required ON edu_lesson_facts;
DROP FUNCTION edu_require_lesson_import();
DROP TABLE edu_lesson_attendance_supplements;
ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source,
    ADD CONSTRAINT lesson_entry_source CHECK (
        num_nonnulls(entry_binding_id,recorded_by_teacher)<=1
        AND (recorded_by_teacher IS NOT NULL)=(teacher_quote IS NOT NULL)
        AND (teacher_note IS NULL OR (recorded_by_teacher IS NOT NULL AND length(teacher_note)<=512))
        AND (entry_binding_id IS NOT NULL OR (entry_hourly_rate IS NULL AND entry_fee IS NULL))
        AND (entry_fee IS NULL OR entry_fee>=0)
        AND (entry_hourly_rate IS NULL OR (entry_hourly_rate>0 AND entry_fee IS NOT NULL AND entry_fee=round(entry_hourly_rate*minutes/60,2)))
        AND ((entry_binding_id IS NULL AND recorded_by_teacher IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
                AND started_at IS NOT NULL AND ended_at IS NOT NULL)
            OR (num_nonnulls(entry_binding_id,recorded_by_teacher)=1 AND entry_category IS NOT NULL AND attendance_file_id IS NOT NULL
                AND attendance_file_id IS DISTINCT FROM proof_file_id AND (proof_file_id IS NOT NULL OR proof_url IS NOT NULL)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at-started_at=minutes*interval '1 minute')))));
