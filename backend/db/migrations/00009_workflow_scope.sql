-- +goose Up
ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check,
 ADD CONSTRAINT role_bindings_role_check CHECK(role IN ('sales','blogger','academic','advisor','teacher','finance','director','student','editor','guest'));
ALTER TABLE acq_students ADD UNIQUE (id,department_id);
CREATE TABLE edu_student_accounts (
 student_id uuid PRIMARY KEY, user_id uuid NOT NULL UNIQUE REFERENCES users(id), department_id uuid NOT NULL,
 FOREIGN KEY (student_id,department_id) REFERENCES acq_students(id,department_id)
);
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD COLUMN workflow_resource_id uuid,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL));
CREATE INDEX private_files_workflow_parent ON private_files(requested_department_id,purpose,workflow_resource_id) WHERE workflow_resource_id IS NOT NULL;
CREATE TABLE worker_heartbeats(service text PRIMARY KEY, succeeded_at timestamptz NOT NULL);
-- +goose Down
-- Do not downgrade private attachments to a broader B0 or B1 purpose.
LOCK TABLE private_files, role_bindings, edu_student_accounts IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM private_files WHERE workflow_resource_id IS NOT NULL) OR EXISTS(SELECT 1 FROM edu_student_accounts) OR EXISTS(SELECT 1 FROM role_bindings WHERE role IN ('editor','guest')) THEN RAISE EXCEPTION 'Workflow identities or evidence exist; restore a coordinated snapshot instead'; END IF; END $$;
-- +goose StatementEnd
DROP TABLE worker_heartbeats,edu_student_accounts;
ALTER TABLE acq_students DROP CONSTRAINT acq_students_id_department_id_key;
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,DROP COLUMN workflow_resource_id,
 ADD CONSTRAINT private_files_typed_parent CHECK ((purpose='department_material' AND lead_id IS NULL) OR (purpose='contract_original' AND lead_id IS NOT NULL));
ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check, ADD CONSTRAINT role_bindings_role_check CHECK(role IN ('sales','blogger','academic','advisor','teacher','finance','director','student'));
