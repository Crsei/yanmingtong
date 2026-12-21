-- +goose Up
-- A replacement appointment never inherits the old appointment's grants.
CREATE TABLE fin_read_access (
    binding_id uuid NOT NULL REFERENCES role_bindings,
    department_id uuid NOT NULL REFERENCES departments,
    enabled boolean NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    PRIMARY KEY (binding_id, department_id)
);

-- As for direct student entry, exclude protected and demonstration accounts,
-- including alternate appointments belonging to those accounts.
CREATE VIEW fin_read_bindings AS
SELECT b.id, b.user_id, b.department_id FROM edu_active_bindings b
WHERE b.role='finance'
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id=r.id WHERE r.user_id=b.user_id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON r.id IN (g.admin_binding_id,g.target_binding_id) WHERE r.user_id=b.user_id);

-- +goose Down
DROP VIEW fin_read_bindings;
DROP TABLE fin_read_access;
