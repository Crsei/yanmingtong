-- +goose Up
CREATE TABLE edu_delivery_reminders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    delivery_id uuid NOT NULL REFERENCES edu_services,
    delivery_version bigint NOT NULL CHECK (delivery_version > 0),
    teacher_binding_id uuid NOT NULL REFERENCES role_bindings,
    sender_id uuid NOT NULL,
    sender_binding_id uuid NOT NULL,
    request_key text NOT NULL CHECK (char_length(request_key) BETWEEN 1 AND 128),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2048 AND btrim(body) <> ''),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    FOREIGN KEY (sender_id, sender_binding_id) REFERENCES role_bindings(user_id, id),
    UNIQUE (sender_binding_id, request_key)
);
CREATE INDEX edu_delivery_reminder_history ON edu_delivery_reminders(delivery_id, created_at DESC, id DESC);
CREATE TRIGGER edu_delivery_reminder_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_delivery_reminders
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- A later assignment of the same teacher is a different grant. Ordinary edits
-- (including moving the deadline) do not end a continuous assignment.
CREATE VIEW edu_current_delivery_reminders AS
SELECT r.id, r.delivery_id, r.teacher_binding_id, d.teacher_id, r.body, r.created_at
FROM edu_delivery_reminders r
JOIN edu_delivery_scope d ON d.id=r.delivery_id AND d.teacher_binding_id=r.teacher_binding_id
JOIN edu_assignments x ON x.resource='service' AND x.id=d.id AND x.binding_id=r.teacher_binding_id
    AND x.valid_until IS NULL AND x.version<=r.delivery_version
JOIN edu_current_policy p ON p.department_id=d.department_id AND d.status=ANY(p.open_statuses);

-- River carries identifiers only. Re-authorize at projection, not just enqueue.
-- +goose StatementBegin
CREATE FUNCTION edu_filter_delivery_reminder() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.event_key=NEW.kind||':'||NEW.resource_id::text||':1' AND EXISTS (
        SELECT FROM edu_current_delivery_reminders r WHERE r.id=NEW.resource_id
        AND r.teacher_binding_id=NEW.binding_id AND r.teacher_id=NEW.recipient_id
    ) THEN RETURN NEW; END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_guard_delivery_reminder BEFORE INSERT ON inbox_notifications
    FOR EACH ROW WHEN (NEW.kind='edu.delivery.reminder') EXECUTE FUNCTION edu_filter_delivery_reminder();

-- +goose Down
DROP TRIGGER edu_guard_delivery_reminder ON inbox_notifications;
DROP FUNCTION edu_filter_delivery_reminder();
DROP VIEW edu_current_delivery_reminders;
DROP TABLE edu_delivery_reminders;
