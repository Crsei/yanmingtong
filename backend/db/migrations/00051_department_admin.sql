-- +goose Up
-- The singleton is still an explicit grant on one binding. Neither an alternate
-- director binding on that account nor a demo account is a department manager.
CREATE OR REPLACE VIEW system_workspace_owners AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.valid_until,
       EXISTS (SELECT FROM system_administrators a WHERE a.binding_id=b.id) AS system_admin
FROM role_bindings b JOIN users u ON u.id=b.user_id
WHERE b.role='director' AND u.disabled_at IS NULL AND NOT u.must_change_password
  AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
  AND NOT EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id=b.id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id=r.id
                  WHERE r.user_id=u.id AND r.id<>b.id)
  AND (EXISTS (SELECT FROM system_administrators a WHERE a.binding_id=b.id)
       OR NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON r.id IN (g.admin_binding_id,g.target_binding_id)
                      WHERE r.user_id=u.id));

-- Pin the privilege at login, not on entering a preview. Deleting the global
-- grant destroys both direct and overlaid sessions, never downgrading them.
ALTER TABLE sessions DROP CONSTRAINT sessions_system_preview_owner_id_fkey,
    ADD CONSTRAINT sessions_workspace_binding_fkey FOREIGN KEY (system_preview_owner_id) REFERENCES role_bindings(id) ON DELETE CASCADE,
    ADD COLUMN system_login_binding_id uuid REFERENCES system_administrators(binding_id) ON DELETE CASCADE,
    ADD COLUMN department_admin boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT session_management_scope CHECK (
        (system_login_binding_id IS NULL OR (system_login_binding_id=binding_id AND NOT department_admin))
        AND (preview_admin_binding_id IS NULL OR (system_login_binding_id IS NULL AND NOT department_admin)));
UPDATE sessions s SET system_login_binding_id=CASE WHEN o.system_admin THEN o.binding_id END,
    department_admin=NOT o.system_admin
FROM system_workspace_owners o WHERE o.binding_id=s.binding_id AND s.preview_admin_binding_id IS NULL;
DELETE FROM sessions WHERE system_preview_owner_id IS NOT NULL AND system_login_binding_id IS NULL;
ALTER TABLE sessions ADD CONSTRAINT session_workspace_manager CHECK (
    system_preview_owner_id IS NULL OR system_login_binding_id IS NOT NULL OR department_admin);

-- Both authentication and business reads consume this live projection. A stale
-- target, department mismatch or changed owner grant invalidates the overlay.
CREATE OR REPLACE VIEW system_workspace_sessions AS
SELECT s.token_hash, o.user_id AS owner_user_id, o.binding_id AS owner_binding_id, o.department_id AS owner_department_id,
       s.system_department_id AS department_id, d.name AS department_name, s.system_role AS role,
       COALESCE(t.user_id, encode(substr(sha256(s.token_hash || 'user'::bytea),1,16),'hex')::uuid) AS user_id,
       COALESCE(t.binding_id, encode(substr(sha256(s.token_hash || 'binding'::bytea),1,16),'hex')::uuid) AS binding_id,
       COALESCE(t.display_name,p.customer_name,'岗位预览') AS display_name, p.id AS student_id
FROM sessions s JOIN system_workspace_owners o ON o.binding_id = s.system_preview_owner_id AND o.user_id = s.user_id
JOIN departments d ON d.id = s.system_department_id
LEFT JOIN system_workspace_targets t ON t.binding_id = s.system_target_binding_id AND t.department_id = d.id AND t.role = s.system_role
LEFT JOIN system_workspace_students p ON p.id = s.system_student_id AND p.department_id = d.id AND s.system_role = 'student'
WHERE s.expires_at > statement_timestamp() AND (s.system_target_binding_id IS NULL OR t.binding_id IS NOT NULL)
  AND (s.system_student_id IS NULL OR p.id IS NOT NULL)
  AND ((o.system_admin AND s.system_login_binding_id=o.binding_id)
       OR (NOT o.system_admin AND s.department_admin AND d.id=o.department_id));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION system_admin_audit_actor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT o.user_id, o.binding_id, o.role, u.display_name
    INTO STRICT NEW.actor_id, NEW.binding_id, NEW.role, NEW.operator_name
    FROM system_workspace_owners o JOIN users u ON u.id=o.user_id
    WHERE o.binding_id=current_setting('ymt.system_binding')::uuid;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM sessions WHERE department_admin OR system_preview_owner_id IS NOT NULL;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION system_admin_audit_actor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT b.user_id, b.id, b.role, u.display_name
    INTO STRICT NEW.actor_id, NEW.binding_id, NEW.role, NEW.operator_name
    FROM system_administrators a JOIN role_bindings b ON b.id=a.binding_id JOIN users u ON u.id=b.user_id
    WHERE a.binding_id=current_setting('ymt.system_binding')::uuid;
    RETURN NEW;
END $$;
-- +goose StatementEnd
DROP VIEW system_workspace_sessions, system_workspace_owners;
ALTER TABLE sessions DROP CONSTRAINT sessions_workspace_binding_fkey,
    ADD FOREIGN KEY (system_preview_owner_id) REFERENCES system_administrators(binding_id) ON DELETE CASCADE,
    DROP COLUMN system_login_binding_id, DROP COLUMN department_admin;
CREATE VIEW system_workspace_owners AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.valid_until
FROM system_administrators a JOIN role_bindings b ON b.id = a.binding_id JOIN users u ON u.id = b.user_id
WHERE b.role = 'director' AND u.disabled_at IS NULL AND NOT u.must_change_password
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
  AND NOT EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id = b.id);
CREATE VIEW system_workspace_sessions AS
SELECT s.token_hash, o.user_id AS owner_user_id, o.binding_id AS owner_binding_id, o.department_id AS owner_department_id,
       s.system_department_id AS department_id, d.name AS department_name, s.system_role AS role,
       COALESCE(t.user_id, encode(substr(sha256(s.token_hash || 'user'::bytea),1,16),'hex')::uuid) AS user_id,
       COALESCE(t.binding_id, encode(substr(sha256(s.token_hash || 'binding'::bytea),1,16),'hex')::uuid) AS binding_id,
       COALESCE(t.display_name,p.customer_name,'岗位预览') AS display_name, p.id AS student_id
FROM sessions s JOIN system_workspace_owners o ON o.binding_id = s.system_preview_owner_id AND o.user_id = s.user_id
JOIN departments d ON d.id = s.system_department_id
LEFT JOIN system_workspace_targets t ON t.binding_id = s.system_target_binding_id AND t.department_id = d.id AND t.role = s.system_role
LEFT JOIN system_workspace_students p ON p.id = s.system_student_id AND p.department_id = d.id AND s.system_role = 'student'
WHERE s.expires_at > statement_timestamp() AND (s.system_target_binding_id IS NULL OR t.binding_id IS NOT NULL)
  AND (s.system_student_id IS NULL OR p.id IS NOT NULL);
