-- +goose Up
-- A start replay keeps its original result ID even after abandoned bytes and
-- metadata are reclaimed. Only the request fingerprint survives reclamation.
CREATE TABLE file_upload_keys (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id),
    binding_id uuid NOT NULL REFERENCES role_bindings(id),
    idempotency_key text NOT NULL CHECK (octet_length(idempotency_key) BETWEEN 1 AND 128),
    request_digest bytea NOT NULL CHECK (octet_length(request_digest) = 32),
    UNIQUE (user_id, binding_id, idempotency_key)
);

CREATE TABLE private_files (
    id uuid PRIMARY KEY REFERENCES file_upload_keys(id),
    storage_id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    requested_department_id uuid NOT NULL REFERENCES departments(id),
    -- The typed department_material association exists only after validation.
    material_department_id uuid REFERENCES departments(id),
    filename text NOT NULL CHECK (octet_length(filename) BETWEEN 1 AND 255),
    content_type text NOT NULL CHECK (content_type IN ('application/pdf', 'image/png', 'image/jpeg')),
    byte_size bigint NOT NULL CHECK (byte_size BETWEEN 1 AND 10485760),
    sha256 bytea NOT NULL CHECK (octet_length(sha256) = 32),
    cleanup_after timestamptz,
    CHECK (material_department_id IS NULL OR material_department_id = requested_department_id),
    CHECK (material_department_id IS NOT NULL OR cleanup_after IS NOT NULL)
);
CREATE INDEX private_files_cleanup_idx ON private_files (cleanup_after) WHERE cleanup_after IS NOT NULL;

-- Committed before DELETEs against S3. Abandoned storage IDs are retired
-- forever, so a retried DELETE cannot touch bytes belonging to a new attempt.
CREATE TABLE file_object_deletions (
    storage_id uuid PRIMARY KEY,
    delete_final boolean NOT NULL,
    retry_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX file_object_deletions_retry_idx ON file_object_deletions (retry_at);

-- Persist the bounded final-key reconciliation cursor across worker restarts.
CREATE TABLE file_object_sweep (
    singleton boolean PRIMARY KEY CHECK (singleton),
    after_key text NOT NULL DEFAULT '',
    next_scan_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO file_object_sweep (singleton) VALUES (true);

-- +goose Down
DROP TABLE file_object_sweep;
DROP TABLE file_object_deletions;
DROP TABLE private_files;
DROP TABLE file_upload_keys;
