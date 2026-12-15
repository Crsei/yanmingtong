-- +goose Up
ALTER TABLE inbox_notifications ADD COLUMN binding_id uuid,
    ADD FOREIGN KEY (recipient_id, binding_id) REFERENCES role_bindings(user_id, id),
    DROP CONSTRAINT inbox_notifications_recipient_id_event_key_key,
    ADD CONSTRAINT inbox_recipient_binding_event UNIQUE NULLS NOT DISTINCT (recipient_id, binding_id, event_key);
CREATE INDEX inbox_binding_cursor ON inbox_notifications (recipient_id, binding_id, id DESC);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION inbox_notify_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('ymt_inbox_changed', NEW.recipient_id::text || COALESCE(':' || NEW.binding_id::text, ''));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- Scoped handoffs must never be reclassified as unscoped legacy messages.
DELETE FROM inbox_notifications WHERE binding_id IS NOT NULL;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION inbox_notify_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('ymt_inbox_changed', NEW.recipient_id::text);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
ALTER TABLE inbox_notifications DROP COLUMN binding_id,
    ADD UNIQUE (recipient_id, event_key);
