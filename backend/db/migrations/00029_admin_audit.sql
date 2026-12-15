-- +goose Up
-- The system API sets just the authorized binding, transaction-locally. Resolve
-- the actor here so procedures and nested commands have identical attribution.
-- Local operators and ordinary business sessions retain their own audit fields.
-- +goose StatementBegin
CREATE FUNCTION system_admin_audit_actor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT b.user_id, b.id, b.role, u.display_name
    INTO STRICT NEW.actor_id, NEW.binding_id, NEW.role, NEW.operator_name
    FROM system_administrators a
    JOIN role_bindings b ON b.id = a.binding_id
    JOIN users u ON u.id = b.user_id
    WHERE a.binding_id = current_setting('ymt.system_binding')::uuid;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER system_admin_audit_actor BEFORE INSERT ON audit_log
FOR EACH ROW WHEN (NULLIF(current_setting('ymt.system_binding', true), '') IS NOT NULL)
EXECUTE FUNCTION system_admin_audit_actor();

-- +goose Down
DROP TRIGGER system_admin_audit_actor ON audit_log;
DROP FUNCTION system_admin_audit_actor();
