-- +goose Up
-- One active source per recorded lesson. A correction appends a replacement;
-- it cannot change a submitted (or even drafted) payroll source in place.
ALTER TABLE edu_lesson_facts
    ADD COLUMN recorded_by_teacher uuid REFERENCES role_bindings,
    ADD COLUMN teacher_note text,
    ADD COLUMN teacher_quote jsonb,
    DROP CONSTRAINT lesson_entry_source,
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

CREATE TABLE edu_lesson_corrections (
    original_id uuid PRIMARY KEY REFERENCES edu_lesson_facts,
    replacement_id uuid NOT NULL UNIQUE REFERENCES edu_lesson_facts,
    binding_id uuid NOT NULL REFERENCES role_bindings,
    reason text NOT NULL CHECK (btrim(reason)<>''),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (original_id<>replacement_id)
);
CREATE TRIGGER edu_lesson_corrections_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_lesson_corrections
 FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE VIEW edu_recorded_lessons AS SELECT l.* FROM edu_lesson_facts l
 WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.id);
CREATE OR REPLACE VIEW edu_lesson_materials AS SELECT l.delivery_id,l.proof_file_id AS file_id,f.filename AS title,'lesson_evidence'::text AS category
 FROM edu_recorded_lessons l JOIN private_files f ON f.id=l.proof_file_id;

-- Serialize the two commands on the original fact. A separate statement after
-- acquiring its lock sees an intervening commit even under READ COMMITTED.
-- +goose StatementBegin
CREATE FUNCTION edu_protect_lesson_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='fin_claims' THEN
    PERFORM FROM edu_lesson_facts WHERE id=NEW.source_id FOR NO KEY UPDATE;
    IF EXISTS (SELECT FROM edu_lesson_corrections WHERE original_id=NEW.source_id) THEN
        RAISE EXCEPTION 'superseded lesson' USING ERRCODE='40001';
    END IF;
 ELSE
    PERFORM FROM edu_lesson_facts WHERE id=NEW.original_id FOR NO KEY UPDATE;
    IF EXISTS (SELECT FROM fin_claims WHERE kind='lesson' AND source_id=NEW.original_id)
       OR NOT EXISTS (SELECT FROM edu_lesson_facts o JOIN edu_lesson_facts r
            ON (o.student_id,o.delivery_id,o.teacher_id)=(r.student_id,r.delivery_id,r.teacher_id)
            WHERE o.id=NEW.original_id AND o.entry_category IS NOT NULL AND r.id=NEW.replacement_id AND r.entry_binding_id=NEW.binding_id) THEN
        RAISE EXCEPTION 'invalid lesson correction or existing claim' USING ERRCODE='40001';
    END IF;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_claim_current_lesson BEFORE INSERT ON fin_claims
 FOR EACH ROW WHEN (NEW.kind='lesson') EXECUTE FUNCTION edu_protect_lesson_source();
CREATE TRIGGER edu_no_claimed_corrections BEFORE INSERT ON edu_lesson_corrections
 FOR EACH ROW EXECUTE FUNCTION edu_protect_lesson_source();

-- +goose Down
LOCK TABLE edu_lesson_facts IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM edu_lesson_facts WHERE recorded_by_teacher IS NOT NULL) OR EXISTS (SELECT FROM edu_lesson_corrections) THEN
        RAISE EXCEPTION 'Teacher registrations or corrections exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER fin_claim_current_lesson ON fin_claims;
DROP TRIGGER edu_no_claimed_corrections ON edu_lesson_corrections;
DROP FUNCTION edu_protect_lesson_source();
CREATE OR REPLACE VIEW edu_lesson_materials AS SELECT l.delivery_id,l.proof_file_id AS file_id,f.filename AS title,'lesson_evidence'::text AS category FROM edu_lesson_facts l JOIN private_files f ON f.id=l.proof_file_id;
DROP VIEW edu_recorded_lessons;
DROP TABLE edu_lesson_corrections;
ALTER TABLE edu_lesson_facts DROP CONSTRAINT lesson_entry_source,
    DROP COLUMN recorded_by_teacher, DROP COLUMN teacher_note, DROP COLUMN teacher_quote,
    ADD CONSTRAINT lesson_entry_source CHECK (
        (entry_binding_id IS NULL AND entry_category IS NULL AND attendance_file_id IS NULL
            AND entry_hourly_rate IS NULL AND entry_fee IS NULL AND started_at IS NOT NULL AND ended_at IS NOT NULL)
        OR (entry_binding_id IS NOT NULL AND entry_category IS NOT NULL AND attendance_file_id IS NOT NULL
            AND attendance_file_id IS DISTINCT FROM proof_file_id AND (proof_file_id IS NOT NULL OR proof_url IS NOT NULL)
            AND (entry_fee IS NULL OR entry_fee >= 0)
            AND (entry_hourly_rate IS NULL OR (entry_hourly_rate > 0 AND entry_fee IS NOT NULL AND entry_fee = round(entry_hourly_rate * minutes / 60, 2)))
            AND ((started_at IS NULL AND ended_at IS NULL) OR
                (started_at IS NOT NULL AND ended_at IS NOT NULL AND ended_at-started_at = minutes * interval '1 minute'))));
