-- +goose Up
DROP TRIGGER fin_lesson_attendance_required ON fin_claims;
DROP FUNCTION fin_require_lesson_attendance();
ALTER TABLE fin_revisions ALTER COLUMN evidence_id DROP NOT NULL;

-- A lesson fact itself can support the first submission. A replacement
-- revision after rejection, or any other obligation, still needs a voucher.
-- +goose StatementBegin
CREATE FUNCTION fin_guard_revision_evidence() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME='fin_revisions' THEN
        IF NEW.revision=1 AND EXISTS (SELECT FROM fin_claims WHERE id=NEW.claim_id AND kind='lesson' FOR SHARE) THEN
            RETURN NEW;
        END IF;
    ELSIF NOT EXISTS (SELECT FROM fin_revisions WHERE claim_id=OLD.id AND evidence_id IS NULL) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'Claim revision evidence required' USING ERRCODE='23514';
END $$;
-- +goose StatementEnd
CREATE TRIGGER fin_revision_evidence_required BEFORE INSERT ON fin_revisions
    FOR EACH ROW WHEN (NEW.evidence_id IS NULL) EXECUTE FUNCTION fin_guard_revision_evidence();
CREATE TRIGGER fin_claim_evidence_required BEFORE UPDATE OF kind ON fin_claims
    FOR EACH ROW WHEN (OLD.kind='lesson' AND NEW.kind<>'lesson') EXECUTE FUNCTION fin_guard_revision_evidence();

-- +goose Down
LOCK TABLE fin_claims,fin_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM fin_revisions WHERE evidence_id IS NULL)
       OR EXISTS (SELECT FROM fin_claims c JOIN edu_recorded_lessons l ON c.source_id=l.id
           WHERE c.kind='lesson' AND l.entry_binding_id IS NOT NULL AND l.attendance_file_id IS NULL) THEN
        RAISE EXCEPTION 'Claims without evidence or attendance exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER fin_claim_evidence_required ON fin_claims;
DROP TRIGGER fin_revision_evidence_required ON fin_revisions;
DROP FUNCTION fin_guard_revision_evidence();
ALTER TABLE fin_revisions ALTER COLUMN evidence_id SET NOT NULL;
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
