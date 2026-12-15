-- +goose Up
ALTER TABLE edu_tickets ADD COLUMN deadline date, ADD COLUMN closed_by uuid REFERENCES users;
ALTER TABLE edu_ticket_mentions ADD COLUMN delivery_version bigint CHECK (delivery_version > 0);
-- Bind legacy tickets to the grant in effect when they were opened, never a
-- later re-assignment to the same person. Unprovable mentions stay historical.
UPDATE edu_ticket_mentions m SET delivery_version=x.version
FROM edu_tickets t JOIN edu_assignments x ON x.resource='service'
    AND x.valid_from<=t.created_at AND (x.valid_until IS NULL OR x.valid_until>t.created_at)
WHERE t.id=m.ticket_id AND x.id=m.delivery_id AND x.binding_id=m.teacher_binding_id;

CREATE VIEW edu_assigned_ticket_mentions AS
SELECT m.ticket_id,m.delivery_id,m.teacher_binding_id,d.teacher_id,t.closed_at
FROM edu_ticket_mentions m JOIN edu_tickets t ON t.id=m.ticket_id
JOIN acq_students s ON s.id=t.student_id
JOIN edu_delivery_scope d ON d.id=m.delivery_id AND d.student_id=s.id AND d.department_id=s.department_id
    AND d.teacher_binding_id=m.teacher_binding_id
JOIN edu_assignments x ON x.resource='service' AND x.id=d.id AND x.binding_id=m.teacher_binding_id
    AND x.valid_until IS NULL AND x.version<=m.delivery_version;
CREATE VIEW edu_current_ticket_mentions AS
SELECT ticket_id,delivery_id,teacher_binding_id,teacher_id FROM edu_assigned_ticket_mentions WHERE closed_at IS NULL;

CREATE TABLE edu_ticket_reminders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id uuid NOT NULL REFERENCES edu_tickets,
    sender_binding_id uuid NOT NULL REFERENCES role_bindings,
    request_key text NOT NULL CHECK (char_length(request_key) BETWEEN 1 AND 128),
    teacher_binding_ids uuid[] NOT NULL CHECK (cardinality(teacher_binding_ids) BETWEEN 1 AND 32),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (sender_binding_id,request_key)
);
CREATE INDEX edu_ticket_reminder_history ON edu_ticket_reminders(ticket_id,created_at,id);
CREATE TRIGGER edu_ticket_reminder_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_ticket_reminders
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- River can still be holding a mention for an earlier assignment. Check the
-- grant at projection time as well as when the user opens their inbox.
-- +goose StatementBegin
CREATE FUNCTION edu_guard_ticket_notification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM edu_current_ticket_mentions m WHERE m.ticket_id=NEW.resource_id
        AND m.teacher_binding_id=NEW.binding_id AND m.teacher_id=NEW.recipient_id) THEN RETURN NEW; END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_guard_ticket_notification BEFORE INSERT ON inbox_notifications
    FOR EACH ROW WHEN (NEW.kind IN ('edu.ticket.mention','edu.ticket.reminder')) EXECUTE FUNCTION edu_guard_ticket_notification();

-- +goose Down
DROP TRIGGER edu_guard_ticket_notification ON inbox_notifications;
DROP FUNCTION edu_guard_ticket_notification();
DELETE FROM inbox_notifications WHERE kind='edu.ticket.reminder';
DROP TABLE edu_ticket_reminders;
DROP VIEW edu_current_ticket_mentions;
DROP VIEW edu_assigned_ticket_mentions;
ALTER TABLE edu_ticket_mentions DROP COLUMN delivery_version;
ALTER TABLE edu_tickets DROP COLUMN deadline, DROP COLUMN closed_by;
