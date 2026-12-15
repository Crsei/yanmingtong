-- +goose Up
-- The inbox itself is the durable source (including direct SQL deliveries).
-- No trigger, send or extra job in the business transaction. For River use
-- the original enqueue time, not a later replay's projection timestamp.
ALTER TABLE inbox_notifications
    ADD COLUMN external_source_at timestamptz,
    ADD COLUMN external_attempts smallint NOT NULL DEFAULT 0,
    ADD COLUMN external_done boolean NOT NULL DEFAULT false;
CREATE INDEX inbox_external_candidates ON inbox_notifications
    (binding_id, (COALESCE(external_source_at,created_at)), id)
    WHERE read_at IS NULL AND NOT external_done;

-- Only an opaque configuration fingerprint, never a webhook or credentials.
-- Removing a route removes its activation window even if a send was pending.
CREATE TABLE inbox_external_routes (
    fingerprint text PRIMARY KEY,
    enabled_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    next_attempt_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    lease_id uuid
);

-- +goose Down
DROP TABLE inbox_external_routes;
DROP INDEX inbox_external_candidates;
ALTER TABLE inbox_notifications DROP COLUMN external_source_at,
    DROP COLUMN external_attempts, DROP COLUMN external_done;
