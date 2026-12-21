-- +goose Up
-- A preference never grants access. A reissued position has a new binding ID.
CREATE TABLE work_identity_preferences (
    user_id uuid PRIMARY KEY,
    binding_id uuid NOT NULL,
    FOREIGN KEY (user_id,binding_id) REFERENCES role_bindings(user_id,id) ON DELETE CASCADE
);

-- Neither the system console nor a delegated preview is a staff workspace.
CREATE VIEW employee_work_bindings AS
SELECT b.id,b.user_id,b.department_id,b.role,b.major_id,b.valid_until
FROM role_bindings b
WHERE b.role IN ('sales','academic','advisor','teacher','director','finance','blogger','editor')
  AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
  AND NOT EXISTS (SELECT FROM system_administrators a WHERE a.binding_id=b.id)
  AND NOT EXISTS (SELECT FROM preview_grants g WHERE g.admin_binding_id=b.id);

-- +goose Down
DROP VIEW employee_work_bindings;
DROP TABLE work_identity_preferences;
