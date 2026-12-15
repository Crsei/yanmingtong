-- +goose Up
CREATE TABLE inbox_notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    recipient_id uuid NOT NULL REFERENCES users(id),
    event_key text NOT NULL CHECK (octet_length(event_key) BETWEEN 1 AND 255),
    kind text NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_.-]{0,63}$'),
    resource_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    UNIQUE (recipient_id, event_key)
);
CREATE INDEX inbox_recipient_cursor ON inbox_notifications (recipient_id, id DESC);

-- NOTIFY wakes API processes only after commit. Payload is just a routing key;
-- the durable projection above, not a PostgreSQL channel, is the user's inbox.
-- +goose StatementBegin
CREATE FUNCTION inbox_notify_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('ymt_inbox_changed', NEW.recipient_id::text);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER inbox_changed AFTER INSERT OR UPDATE OF read_at ON inbox_notifications
    FOR EACH ROW EXECUTE FUNCTION inbox_notify_recipient();

-- +goose Down
DROP TABLE inbox_notifications;
DROP FUNCTION inbox_notify_recipient();
