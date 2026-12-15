-- +goose Up
-- Carry the B0 verification state forward without rewriting metadata or
-- rehashing upload intents. Older readers must fail closed, not mistake a
-- verified contract for a teaching material during deployment.
ALTER TABLE private_files RENAME COLUMN material_department_id TO verified_department_id;
ALTER TABLE private_files
    ADD COLUMN purpose text NOT NULL DEFAULT 'department_material',
    ADD COLUMN lead_id uuid,
    ADD CONSTRAINT private_files_typed_parent CHECK (
        (purpose = 'department_material' AND lead_id IS NULL) OR
        (purpose = 'contract_original' AND lead_id IS NOT NULL)),
    ADD FOREIGN KEY (requested_department_id, lead_id) REFERENCES acq_leads(department_id, id),
    ADD UNIQUE (id, lead_id, verified_department_id);

-- Even a direct contract insert cannot substitute an unverified file, a
-- material, another lead's original, or an original from another department.
ALTER TABLE acq_contracts ADD CONSTRAINT acq_contracts_verified_original
    FOREIGN KEY (original_file_id, lead_id, department_id)
    REFERENCES private_files(id, lead_id, verified_department_id);

-- +goose Down
-- Take the lock before testing: a concurrent start must not sneak an original
-- past the guard and have its next read authorized as a department material.
LOCK TABLE private_files IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM private_files WHERE purpose = 'contract_original') THEN
        RAISE EXCEPTION 'Cannot downgrade private files with contract originals. Restore a pre-B1 backup instead.';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE acq_contracts DROP CONSTRAINT acq_contracts_verified_original;
ALTER TABLE private_files DROP COLUMN lead_id, DROP COLUMN purpose;
ALTER TABLE private_files RENAME COLUMN verified_department_id TO material_department_id;
