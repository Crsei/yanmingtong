-- +goose Up
-- A transcript may specify only date and duration. Never invent clock times.
-- The original CNY fee is evidence, not a policy, a claim or a payment.
ALTER TABLE edu_lesson_facts
    ALTER COLUMN started_at DROP NOT NULL, ALTER COLUMN ended_at DROP NOT NULL,
    ADD COLUMN entry_binding_id uuid REFERENCES role_bindings,
    ADD COLUMN entry_category text,
    ADD COLUMN attendance_file_id uuid REFERENCES private_files,
    ADD COLUMN entry_hourly_rate numeric(16,2),
    ADD COLUMN entry_fee numeric(16,2),
    ADD CONSTRAINT lesson_entry_source CHECK (
        (entry_binding_id IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
            AND entry_hourly_rate IS NULL AND entry_fee IS NULL AND started_at IS NOT NULL AND ended_at IS NOT NULL)
        OR (entry_binding_id IS NOT NULL AND entry_category IS NOT NULL AND attendance_file_id IS NOT NULL
            AND attendance_file_id IS DISTINCT FROM proof_file_id AND (proof_file_id IS NOT NULL OR proof_url IS NOT NULL)
            AND (entry_fee IS NULL OR entry_fee >= 0)
            AND (entry_hourly_rate IS NULL OR (entry_hourly_rate > 0 AND entry_fee IS NOT NULL AND entry_fee = round(entry_hourly_rate * minutes / 60, 2)))
            AND ((started_at IS NULL AND ended_at IS NULL) OR
                (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at-started_at = minutes * interval '1 minute'))));
CREATE UNIQUE INDEX edu_lesson_attendance ON edu_lesson_facts(attendance_file_id) WHERE attendance_file_id IS NOT NULL;
CREATE INDEX edu_lesson_entry_history ON edu_lesson_facts(occurred_on DESC, created_at DESC, id DESC) WHERE entry_binding_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM edu_lesson_facts WHERE entry_binding_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Administrator-entered lessons exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source, DROP COLUMN entry_binding_id,
    DROP COLUMN entry_category, DROP COLUMN attendance_file_id, DROP COLUMN entry_hourly_rate, DROP COLUMN entry_fee,
    ALTER COLUMN started_at SET NOT NULL, ALTER COLUMN ended_at SET NOT NULL;
