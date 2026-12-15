-- +goose Up
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')));

-- A manuscript has no place in the attribution pool until publication commits.
CREATE TABLE acq_promotion_drafts (
    id uuid PRIMARY KEY,
    department_id uuid NOT NULL REFERENCES departments,
    blogger_id uuid NOT NULL,
    binding_id uuid NOT NULL,
    topic text NOT NULL CHECK (length(btrim(topic)) BETWEEN 1 AND 128),
    script text NOT NULL,
    platform text NOT NULL,
    account text NOT NULL,
    url text NOT NULL,
    notes text NOT NULL,
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    promotion_id uuid UNIQUE,
    FOREIGN KEY (blogger_id, binding_id) REFERENCES role_bindings(user_id, id),
    FOREIGN KEY (department_id, blogger_id, promotion_id) REFERENCES acq_promotions(department_id, blogger_id, id)
);
CREATE INDEX acq_promotion_drafts_owner_idx ON acq_promotion_drafts(binding_id, id);
CREATE TABLE acq_promotion_images (
    draft_id uuid NOT NULL REFERENCES acq_promotion_drafts,
    position smallint NOT NULL CHECK (position BETWEEN 1 AND 9),
    file_id uuid NOT NULL REFERENCES private_files,
    PRIMARY KEY (draft_id, position),
    UNIQUE (draft_id, file_id)
);

-- +goose Down
LOCK TABLE acq_promotion_drafts, private_files IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM acq_promotion_drafts) OR EXISTS (SELECT FROM private_files WHERE purpose='promotion_image') THEN
        RAISE EXCEPTION 'Promotion manuscripts or images exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE acq_promotion_images, acq_promotion_drafts;
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL));
