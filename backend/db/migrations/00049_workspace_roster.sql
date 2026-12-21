-- +goose Up
-- A roster preview is a session overlay, never a login or a student-account link.
ALTER TABLE sessions
    ADD COLUMN system_student_id uuid REFERENCES acq_students(id) ON DELETE CASCADE,
    ADD CONSTRAINT system_student_scope CHECK (system_student_id IS NULL OR
        (system_preview_owner_id IS NOT NULL AND system_role='student' AND system_target_binding_id IS NULL));
CREATE INDEX sessions_system_student_idx ON sessions(system_student_id) WHERE system_student_id IS NOT NULL;

-- Never bypass disabled, expired or protected accounts by selecting their roster record instead.
CREATE VIEW system_workspace_students AS
SELECT s.* FROM acq_students s WHERE NOT EXISTS (SELECT FROM edu_student_accounts e WHERE e.student_id=s.id);

-- A target need not have signed in. The authenticated owner still must have changed their password.
CREATE OR REPLACE VIEW system_workspace_targets AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.major_id, b.valid_until, u.display_name
FROM role_bindings b JOIN users u ON u.id = b.user_id
WHERE u.disabled_at IS NULL
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
  AND (b.role <> 'student' OR EXISTS (SELECT FROM edu_student_accounts e WHERE e.user_id=b.user_id AND e.department_id=b.department_id))
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id = r.id WHERE r.user_id = u.id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON g.admin_binding_id = r.id OR g.target_binding_id = r.id
                  WHERE r.user_id = u.id);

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
  AND (s.system_student_id IS NULL OR p.id IS NOT NULL);

-- Listing metadata does not grant private file access.
-- +goose StatementBegin
CREATE FUNCTION edu_library_listed(file_id uuid, binding_id uuid, preview_student uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN $3 IS NULL THEN edu_library_access($1,$2) ELSE EXISTS(
   SELECT FROM edu_library_items l JOIN edu_library_students ls ON ls.material_id=l.id
   JOIN acq_students s ON s.id=ls.student_id AND s.department_id=l.department_id
   WHERE l.file_id=$1 AND ls.student_id=$3) END
$$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM sessions WHERE system_preview_owner_id IS NOT NULL;
DROP FUNCTION edu_library_listed(uuid,uuid,uuid);
DROP VIEW system_workspace_sessions,system_workspace_students;
ALTER TABLE sessions DROP COLUMN system_student_id;
CREATE OR REPLACE VIEW system_workspace_targets AS
SELECT b.id AS binding_id, b.user_id, b.department_id, b.role, b.major_id, b.valid_until, u.display_name
FROM role_bindings b JOIN users u ON u.id = b.user_id
WHERE u.disabled_at IS NULL AND NOT u.must_change_password
  AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
  AND (b.role <> 'student' OR EXISTS (SELECT FROM edu_student_accounts e WHERE e.user_id=b.user_id AND e.department_id=b.department_id))
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id = r.id WHERE r.user_id = u.id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON g.admin_binding_id = r.id OR g.target_binding_id = r.id
                  WHERE r.user_id = u.id);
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
