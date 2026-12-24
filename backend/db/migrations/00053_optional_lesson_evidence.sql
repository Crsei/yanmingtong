-- +goose Up
-- Absence of a screenshot no longer identifies an imported lesson. Its
-- immutable import reference, not the optional evidence, identifies it.
DROP TRIGGER edu_lesson_import_required ON edu_lesson_facts;
DROP FUNCTION edu_require_lesson_import();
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
                AND length(btrim(entry_category)) BETWEEN 1 AND 32
                AND (attendance_file_id IS NULL OR attendance_file_id IS DISTINCT FROM proof_file_id)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at-started_at=minutes*interval '1 minute')))));

-- +goose Down
LOCK TABLE edu_lesson_facts,edu_lesson_imports IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM edu_lesson_facts l WHERE l.entry_category IS NOT NULL AND
        ((l.proof_file_id IS NULL AND l.proof_url IS NULL) OR (l.attendance_file_id IS NULL AND NOT EXISTS (
            SELECT FROM edu_lesson_imports i WHERE i.lesson_id=l.id)))) THEN
        RAISE EXCEPTION 'Lessons without optional evidence exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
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
