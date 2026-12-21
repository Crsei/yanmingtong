-- +goose Up
-- A correction keeps the workbook reference and any historical hold. Start
-- recursion only at corrected imports; the ordinary single-row lookup stays
-- indexable even for a large roster.
CREATE VIEW edu_current_lesson_imports AS
WITH RECURSIVE replacements(department_id,reference,lesson_id,held) AS (
    SELECT i.department_id,i.reference,c.replacement_id,h.source_id IS NOT NULL
    FROM edu_lesson_corrections c JOIN edu_lesson_imports i ON i.lesson_id=c.original_id
    LEFT JOIN batch_fee_holds h ON h.kind='lesson' AND h.source_id=c.original_id
    UNION ALL
    SELECT r.department_id,r.reference,c.replacement_id,r.held OR h.source_id IS NOT NULL
    FROM replacements r JOIN edu_lesson_corrections c ON c.original_id=r.lesson_id
    LEFT JOIN batch_fee_holds h ON h.kind='lesson' AND h.source_id=c.original_id
), lineage AS (
    SELECT department_id,reference,lesson_id,false AS held FROM edu_lesson_imports
    UNION ALL SELECT * FROM replacements
)
SELECT l.department_id,l.reference,l.lesson_id,l.held OR h.source_id IS NOT NULL AS held
FROM lineage l LEFT JOIN batch_fee_holds h ON h.kind='lesson' AND h.source_id=l.lesson_id
WHERE NOT EXISTS (SELECT FROM edu_lesson_corrections c WHERE c.original_id=l.lesson_id);

-- Preserve the original importer as claim creator. A finance operator who
-- queued or revised it cannot independently approve that same revision.
ALTER TABLE fin_revisions ADD COLUMN import_submitter_id uuid REFERENCES users;

-- +goose Down
LOCK TABLE fin_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM fin_revisions WHERE import_submitter_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Imported claim revisions exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE fin_revisions DROP COLUMN import_submitter_id;
DROP VIEW edu_current_lesson_imports;
