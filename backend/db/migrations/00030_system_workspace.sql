-- +goose Up
-- The password-authenticated user and binding stay on sessions. An overlay
-- cannot survive withdrawal of the system grant or become a demo delegation.
ALTER TABLE sessions
    ADD COLUMN system_preview_owner_id uuid REFERENCES system_administrators(binding_id) ON DELETE CASCADE,
    ADD COLUMN system_department_id uuid REFERENCES departments(id),
    ADD COLUMN system_role text CHECK (system_role IN ('sales','blogger','academic','advisor','teacher','finance','director','student','editor','guest')),
    ADD COLUMN system_target_binding_id uuid REFERENCES role_bindings(id) ON DELETE CASCADE,
    ADD CONSTRAINT system_workspace_scope CHECK (
        (system_preview_owner_id IS NULL AND system_department_id IS NULL AND system_role IS NULL AND system_target_binding_id IS NULL)
        OR (system_preview_owner_id IS NOT NULL AND system_preview_owner_id = binding_id AND preview_admin_binding_id IS NULL
            AND system_department_id IS NOT NULL AND system_role IS NOT NULL)
    );
CREATE INDEX sessions_system_target_idx ON sessions(system_target_binding_id) WHERE system_target_binding_id IS NOT NULL;

CREATE VIEW system_workspace_owners AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.valid_until
FROM system_administrators a JOIN role_bindings b ON b.id = a.binding_id JOIN users u ON u.id = b.user_id
WHERE b.role = 'director' AND u.disabled_at IS NULL AND NOT u.must_change_password
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
  AND NOT EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id = b.id);

-- Eligibility is shared by the directory, rotation and every authenticated
-- read. An alternate binding must not make an administrator a staff target.
CREATE VIEW system_workspace_targets AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.major_id, b.valid_until, u.display_name
FROM role_bindings b JOIN users u ON u.id = b.user_id
WHERE u.disabled_at IS NULL AND NOT u.must_change_password
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
  AND (b.role <> 'student' OR EXISTS (SELECT FROM edu_student_accounts e WHERE e.user_id=b.user_id AND e.department_id=b.department_id))
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id = r.id WHERE r.user_id = u.id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON g.admin_binding_id = r.id OR g.target_binding_id = r.id
                  WHERE r.user_id = u.id);

-- Synthetic IDs are scoped to this exact token, not reusable login identities.
-- A stale named target never falls through to the role-only projection.
CREATE VIEW system_workspace_sessions AS
SELECT s.token_hash, o.user_id AS owner_user_id, o.binding_id AS owner_binding_id, o.department_id AS owner_department_id,
       s.system_department_id AS department_id, d.name AS department_name, s.system_role AS role,
       COALESCE(t.user_id, encode(substr(sha256(s.token_hash || 'user'::bytea),1,16),'hex')::uuid) AS user_id,
       COALESCE(t.binding_id, encode(substr(sha256(s.token_hash || 'binding'::bytea),1,16),'hex')::uuid) AS binding_id,
       COALESCE(t.display_name,'岗位预览') AS display_name
FROM sessions s JOIN system_workspace_owners o ON o.binding_id = s.system_preview_owner_id AND o.user_id = s.user_id
JOIN departments d ON d.id = s.system_department_id
LEFT JOIN system_workspace_targets t ON t.binding_id = s.system_target_binding_id AND t.department_id = d.id AND t.role = s.system_role
WHERE s.expires_at > statement_timestamp() AND (s.system_target_binding_id IS NULL OR t.binding_id IS NOT NULL);

-- +goose Down
-- Never restore administrator privileges by removing an overlay on downgrade.
DELETE FROM sessions WHERE system_preview_owner_id IS NOT NULL;
DROP VIEW system_workspace_sessions, system_workspace_targets, system_workspace_owners;
ALTER TABLE sessions DROP CONSTRAINT system_workspace_scope,
    DROP COLUMN system_target_binding_id, DROP COLUMN system_role, DROP COLUMN system_department_id, DROP COLUMN system_preview_owner_id;
