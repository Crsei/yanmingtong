-- +goose Up
-- Rights belong to a precise employment binding; a replacement grant never
-- inherits a previous binding's authorization.
CREATE TABLE edu_advisor_access (
 binding_id uuid NOT NULL REFERENCES role_bindings(id),
 capability text NOT NULL CHECK (capability IN ('register','assign')),
 enabled boolean NOT NULL,
 revision bigint NOT NULL CHECK (revision>0),
 PRIMARY KEY(binding_id,capability)
);
CREATE TABLE edu_student_profile_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 student_id uuid NOT NULL REFERENCES acq_students(id),
 plan_id uuid NOT NULL REFERENCES edu_plans(lead_id),
 plan_version bigint NOT NULL,
 previous_name text NOT NULL, previous_code text NOT NULL,
 name text NOT NULL, code text NOT NULL,
 reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(plan_id,plan_version)
);
CREATE TRIGGER edu_student_profile_history_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_student_profile_events
 FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();

-- +goose Down
DROP TABLE edu_student_profile_events,edu_advisor_access;
