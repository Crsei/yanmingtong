-- +goose Up
-- Names and membership are facts at send time, never used to authorize a download.
CREATE TABLE edu_library_dispatches (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 department_id uuid NOT NULL REFERENCES departments(id),
 sender_binding_id uuid NOT NULL REFERENCES role_bindings(id),
 created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 body text NOT NULL CHECK (btrim(body) <> ''),
 majors jsonb NOT NULL CHECK (jsonb_typeof(majors) = 'array'),
 students jsonb NOT NULL CHECK (jsonb_array_length(students) > 0),
 materials jsonb NOT NULL CHECK (jsonb_array_length(materials) BETWEEN 1 AND 8)
);
CREATE INDEX edu_library_dispatch_history ON edu_library_dispatches(sender_binding_id, department_id, created_at DESC, id DESC);
CREATE TRIGGER edu_library_dispatch_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_library_dispatches
 FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
ALTER TABLE edu_student_messages ADD COLUMN dispatch_id uuid REFERENCES edu_library_dispatches(id),
 ADD CONSTRAINT edu_dispatch_attachment CHECK (dispatch_id IS NULL OR (sender_role = 'academic' AND material_id IS NOT NULL));
CREATE UNIQUE INDEX edu_dispatch_delivery ON edu_student_messages(dispatch_id,student_id,material_id) WHERE dispatch_id IS NOT NULL;
CREATE INDEX edu_dispatch_enrollments ON edu_plans(department_id,major_id,student_id);

-- +goose Down
DROP INDEX edu_dispatch_enrollments;
ALTER TABLE edu_student_messages DROP COLUMN dispatch_id;
DROP TABLE edu_library_dispatches;
