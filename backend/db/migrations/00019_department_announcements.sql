-- +goose Up
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')) OR
 (purpose='announcement' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND workflow_resource_id=requested_department_id));

CREATE TABLE department_announcements (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    department_id uuid NOT NULL REFERENCES departments,
    sender_id uuid NOT NULL,
    sender_binding_id uuid NOT NULL,
    sender_name text NOT NULL,
    sender_role text NOT NULL CHECK (sender_role IN ('academic','finance','director')),
    request_key text NOT NULL CHECK (octet_length(request_key) BETWEEN 1 AND 128),
    request_digest bytea NOT NULL CHECK (octet_length(request_digest)=32),
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 128 AND btrim(title)<>''),
    body text NOT NULL CHECK (length(body) BETWEEN 1 AND 2048 AND btrim(body)<>''),
    target_role text,
    targeted boolean NOT NULL,
    deadline date,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    FOREIGN KEY (sender_id, sender_binding_id) REFERENCES role_bindings(user_id, id),
    UNIQUE (sender_binding_id, request_key),
    CHECK (target_role IS NOT NULL OR sender_role='director'),
    CHECK (CASE sender_role
        WHEN 'academic' THEN target_role IN ('teacher','advisor')
        WHEN 'finance' THEN target_role='teacher'
        WHEN 'director' THEN target_role IN ('sales','blogger','academic','advisor','teacher','finance','director','editor') END)
);
CREATE INDEX department_announcements_history ON department_announcements(sender_binding_id, created_at DESC, id DESC);

CREATE TABLE department_announcement_files (
    announcement_id uuid NOT NULL REFERENCES department_announcements,
    position smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
    file_id uuid NOT NULL UNIQUE REFERENCES private_files,
    PRIMARY KEY (announcement_id, position)
);

-- The inbox owns delivery and read state. Retain the original name and role
-- on each delivery, not a second mutable mailing list or a counter.
CREATE UNIQUE INDEX department_announcement_inbox ON inbox_notifications(resource_id, binding_id)
    WHERE kind='department.announcement';
CREATE TABLE department_announcement_recipients (
    notification_id bigint PRIMARY KEY REFERENCES inbox_notifications,
    announcement_id uuid NOT NULL REFERENCES department_announcements,
    display_name text NOT NULL,
    role text NOT NULL CHECK (role IN ('sales','blogger','academic','advisor','teacher','finance','director','editor'))
);
CREATE INDEX department_announcement_audience ON department_announcement_recipients(announcement_id);
CREATE VIEW department_announcement_deliveries AS
    SELECT r.announcement_id, i.recipient_id, i.binding_id, r.display_name, r.role, i.read_at
    FROM department_announcement_recipients r JOIN inbox_notifications i
      ON i.id=r.notification_id AND i.resource_id=r.announcement_id AND i.kind='department.announcement';

-- Body and file reads share the same grant. Callers also check the active
-- department, user, binding and role; a deadline never revokes a delivery.
CREATE VIEW department_announcement_access AS
    SELECT id AS announcement_id, department_id, sender_id AS user_id,
           sender_binding_id AS binding_id, sender_role AS role FROM department_announcements
    UNION ALL
    SELECT d.announcement_id, a.department_id, d.recipient_id, d.binding_id, d.role
    FROM department_announcement_deliveries d JOIN department_announcements a ON a.id=d.announcement_id;

CREATE TRIGGER department_announcement_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON department_announcements
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER department_announcement_files_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON department_announcement_files
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER department_announcement_recipients_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON department_announcement_recipients
    FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- +goose Down
LOCK TABLE department_announcements, private_files IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM department_announcements) OR EXISTS (SELECT FROM private_files WHERE purpose='announcement') THEN
        RAISE EXCEPTION 'Department announcements or attachments exist; restore a coordinated snapshot instead';
    END IF;
END $$;
-- +goose StatementEnd
DROP VIEW department_announcement_access, department_announcement_deliveries;
DROP TABLE department_announcement_recipients, department_announcement_files, department_announcements;
DROP INDEX department_announcement_inbox;
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')));
