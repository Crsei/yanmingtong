-- +goose Up
-- A missing duration is not a zero-minute lesson. Keep it out of all existing
-- reporting, billing and claim projections until the administrator supplies it.
ALTER TABLE edu_lesson_facts ALTER COLUMN minutes DROP NOT NULL, ALTER COLUMN units DROP NOT NULL,
    DROP CONSTRAINT lesson_entry_source,
    ADD CONSTRAINT lesson_entry_source CHECK (
        num_nonnulls(entry_binding_id,recorded_by_teacher)<=1
        AND (recorded_by_teacher IS NOT NULL)=(teacher_quote IS NOT NULL)
        AND (teacher_note IS NULL OR (recorded_by_teacher IS NOT NULL AND length(teacher_note)<=512))
        AND (entry_binding_id IS NOT NULL OR (entry_hourly_rate IS NULL AND entry_fee IS NULL))
        AND (entry_fee IS NULL OR entry_fee>=0)
        AND (entry_hourly_rate IS NULL OR (entry_hourly_rate>0 AND (minutes IS NULL OR
            (entry_fee IS NOT NULL AND entry_fee=round(entry_hourly_rate*minutes/60,2)))))
        AND ((minutes IS NOT NULL AND units IS NOT NULL) OR (entry_binding_id IS NOT NULL
            AND minutes IS NULL AND units IS NULL AND started_at IS NULL AND ended_at IS NULL))
        AND ((entry_binding_id IS NULL AND recorded_by_teacher IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
                AND started_at IS NOT NULL AND ended_at IS NOT NULL)
            OR (num_nonnulls(entry_binding_id,recorded_by_teacher)=1 AND entry_category IS NOT NULL
                AND length(btrim(entry_category)) BETWEEN 1 AND 32
                AND (attendance_file_id IS NULL OR attendance_file_id IS DISTINCT FROM proof_file_id)
                AND ((started_at IS NULL AND ended_at IS NULL) OR
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at>started_at
                     AND ended_at-started_at<=interval '24 hours'
                     AND date_trunc('minute',ended_at)=ended_at)))));

CREATE TABLE edu_lesson_durations (
    lesson_id uuid PRIMARY KEY REFERENCES edu_lesson_facts,
    minutes integer NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    units numeric NOT NULL CHECK (units>0),
    binding_id uuid NOT NULL REFERENCES role_bindings,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER edu_lesson_durations_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_lesson_durations
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

CREATE VIEW edu_admin_lessons AS
SELECT l.id,l.delivery_id,l.student_id,l.teacher_id,l.occurred_on,l.started_at,l.ended_at,
       coalesce(l.minutes,t.minutes) AS minutes,coalesce(l.units,t.units) AS units,
       l.category,l.progress_id,l.proof_file_id,l.proof_url,l.created_at,l.entry_binding_id,l.entry_category,
       coalesce(l.attendance_file_id,a.file_id) AS attendance_file_id,l.entry_hourly_rate,
       coalesce(l.entry_fee,round(l.entry_hourly_rate*t.minutes/60,2))::numeric(16,2) AS entry_fee,
       l.recorded_by_teacher,l.teacher_note,l.teacher_quote
FROM edu_lesson_facts l LEFT JOIN edu_lesson_attendance_supplements a ON a.lesson_id=l.id
LEFT JOIN edu_lesson_durations t ON t.lesson_id=l.id
WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.id);
CREATE OR REPLACE VIEW edu_recorded_lessons AS SELECT * FROM edu_admin_lessons WHERE minutes IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION fin_check_lesson_duration() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM edu_recorded_lessons WHERE id=NEW.source_id) THEN
        RAISE EXCEPTION 'Lesson duration required before claiming' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_lesson_duration_required BEFORE INSERT OR UPDATE OF source_id,kind ON fin_claims
    FOR EACH ROW WHEN (NEW.kind='lesson') EXECUTE FUNCTION fin_check_lesson_duration();

-- +goose Down
-- SET NOT NULL refuses a lossy rollback even after a duration was appended.
ALTER TABLE edu_lesson_facts ALTER COLUMN minutes SET NOT NULL, ALTER COLUMN units SET NOT NULL;
DROP TRIGGER fin_lesson_duration_required ON fin_claims;
DROP FUNCTION fin_check_lesson_duration();
CREATE OR REPLACE VIEW edu_recorded_lessons AS
SELECT l.id,l.delivery_id,l.student_id,l.teacher_id,l.occurred_on,l.started_at,l.ended_at,l.minutes,l.units,
       l.category,l.progress_id,l.proof_file_id,l.proof_url,l.created_at,l.entry_binding_id,l.entry_category,
       coalesce(l.attendance_file_id,a.file_id) AS attendance_file_id,l.entry_hourly_rate,l.entry_fee,
       l.recorded_by_teacher,l.teacher_note,l.teacher_quote
FROM edu_lesson_facts l LEFT JOIN edu_lesson_attendance_supplements a ON a.lesson_id=l.id
WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.id);
DROP VIEW edu_admin_lessons;
DROP TABLE edu_lesson_durations;
