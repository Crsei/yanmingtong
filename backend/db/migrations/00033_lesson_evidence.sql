-- +goose Up
-- The workflow parent is the student, not the delivery: a lesson may create
-- its delivery only after both attachments have been verified.
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material','lesson_evidence') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')) OR
 (purpose='announcement' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND workflow_resource_id=requested_department_id));

CREATE INDEX edu_lesson_proof_file ON edu_lesson_facts(proof_file_id) WHERE proof_file_id IS NOT NULL;

-- +goose Down
LOCK TABLE private_files IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM private_files WHERE purpose='lesson_evidence') THEN
        RAISE EXCEPTION 'Lesson evidence exists; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX edu_lesson_proof_file;
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')) OR
 (purpose='announcement' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND workflow_resource_id=requested_department_id));
