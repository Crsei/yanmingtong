-- +goose Up
-- A meeting may include breaks or setup time. Keep its actual endpoints;
-- the separately recorded teaching minutes still drive hourly fees.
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
                    (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at>started_at
                     AND ended_at-started_at<=interval '24 hours'
                     AND date_trunc('minute',ended_at)=ended_at)))));

-- +goose Down
-- Refuse rollback if it would require rewriting an immutable lesson.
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
