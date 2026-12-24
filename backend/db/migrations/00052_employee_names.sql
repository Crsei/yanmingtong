-- +goose Up
-- Names are optional aliases, never the owner of a credential. Include disabled
-- accounts in collision checks so disabling an employee cannot reassign a name.
CREATE INDEX users_display_name_key ON users (lower(btrim(display_name)));
CREATE VIEW employee_login_names AS
SELECT u.id AS user_id, lower(btrim(u.display_name)) AS name_key
FROM users u
WHERE EXISTS (SELECT FROM system_workspace_targets b WHERE b.user_id=u.id AND b.role NOT IN ('student','guest'))
  AND NOT EXISTS (SELECT FROM users other WHERE lower(btrim(other.display_name))=lower(btrim(u.display_name)) AND other.id<>u.id)
  AND NOT EXISTS (SELECT FROM login_identifiers i WHERE i.namespace='employee' AND i.normalized=upper(btrim(u.display_name)) AND i.user_id<>u.id);

-- A new login (including a student number) cannot take priority over another
-- employee's existing name. Identifiers that predate this change still win.
-- +goose StatementBegin
CREATE FUNCTION protect_employee_login_name() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM employee_login_names n
               WHERE n.name_key=lower(NEW.normalized) AND n.user_id<>NEW.user_id) THEN
        RAISE EXCEPTION 'employee login name is already in use' USING ERRCODE='23505';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER protect_employee_login_name BEFORE INSERT ON login_identifiers
    FOR EACH ROW WHEN (NEW.namespace='employee') EXECUTE FUNCTION protect_employee_login_name();

-- A second submission of a name-only row may reuse its original generated
-- identifier, never claim a pre-existing account merely by matching its name.
CREATE TABLE employee_import_names (
    name_key text PRIMARY KEY,
    user_id uuid NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE employee_import_names;
DROP TRIGGER protect_employee_login_name ON login_identifiers;
DROP FUNCTION protect_employee_login_name();
DROP VIEW employee_login_names;
DROP INDEX users_display_name_key;
