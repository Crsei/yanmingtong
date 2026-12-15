-- +goose Up
-- Empty by default. Only the local operator provisions these exact pairs.
CREATE TABLE preview_grants (
    admin_binding_id uuid NOT NULL REFERENCES role_bindings(id),
    target_binding_id uuid NOT NULL REFERENCES role_bindings(id),
    PRIMARY KEY (admin_binding_id, target_binding_id),
    CHECK (admin_binding_id <> target_binding_id)
);
ALTER TABLE sessions ADD COLUMN preview_admin_binding_id uuid,
    ADD FOREIGN KEY (preview_admin_binding_id, binding_id)
        REFERENCES preview_grants(admin_binding_id, target_binding_id) ON DELETE CASCADE;
CREATE INDEX sessions_preview_owner_idx ON sessions(preview_admin_binding_id) WHERE preview_admin_binding_id IS NOT NULL;

-- Both the original login and its current target must still be valid. A
-- delegated session never inherits further grants from its target.
CREATE VIEW preview_targets AS
SELECT g.admin_binding_id, a.user_id AS admin_user_id, a.department_id AS admin_department_id, a.role AS admin_role,
       b.id AS binding_id, b.user_id, b.department_id, d.name AS department_name, b.role, u.display_name, b.valid_until
FROM preview_grants g
JOIN role_bindings a ON a.id = g.admin_binding_id
JOIN users owner ON owner.id = a.user_id
JOIN role_bindings b ON b.id = g.target_binding_id
JOIN departments d ON d.id = b.department_id
JOIN users u ON u.id = b.user_id
WHERE owner.disabled_at IS NULL AND u.disabled_at IS NULL
  AND a.valid_from <= statement_timestamp() AND (a.valid_until IS NULL OR a.valid_until > statement_timestamp())
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp());

-- +goose Down
-- Never turn a read-only delegated session into a normal login on downgrade.
DELETE FROM sessions WHERE preview_admin_binding_id IS NOT NULL;
DROP VIEW preview_targets;
ALTER TABLE sessions DROP COLUMN preview_admin_binding_id;
DROP TABLE preview_grants;
