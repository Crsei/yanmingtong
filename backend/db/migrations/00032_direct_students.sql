-- +goose Up
-- Keep the original grant as attribution even after it expires. Only the exact
-- sales binding in the student's department can use a direct assignment.
ALTER TABLE acq_students
    ALTER COLUMN sales_id DROP NOT NULL,
    ADD COLUMN sales_binding_id uuid,
    ADD COLUMN blogger_binding_id uuid REFERENCES role_bindings(id),
    ADD CONSTRAINT acq_student_sales_binding FOREIGN KEY (sales_id,sales_binding_id) REFERENCES role_bindings(user_id,id),
    ADD CONSTRAINT acq_student_sales_owner CHECK (sales_binding_id IS NULL OR sales_id IS NOT NULL),
    ADD COLUMN student_number text CHECK (length(student_number) BETWEEN 1 AND 48 AND student_number !~ '[[:space:][:cntrl:]]'),
    ADD COLUMN student_code text GENERATED ALWAYS AS (coalesce(student_number,upper(left(id::text,8)||right(id::text,8)))) STORED;
CREATE UNIQUE INDEX acq_student_code ON acq_students(department_id,lower(student_code));
CREATE INDEX acq_student_name ON acq_students(department_id,lower(btrim(customer_name)));
CREATE INDEX acq_student_page ON acq_students(department_id,created_at DESC,id);

-- lead_id is the plan key throughout fulfillment. A sales plan still requires
-- its original lead; a directly registered plan instead requires the matching
-- enrollment (student, department and plan), inserted in the same transaction.
ALTER TABLE edu_plans ADD CONSTRAINT edu_plan_enrollment UNIQUE (lead_id,student_id,department_id);
ALTER TABLE acq_plans
    DROP CONSTRAINT acq_plans_department_id_lead_id_fkey,
    ADD COLUMN direct_student_id uuid,
    ADD COLUMN source_lead_id uuid GENERATED ALWAYS AS (CASE WHEN direct_student_id IS NULL THEN lead_id END) STORED,
    ADD CONSTRAINT acq_plan_source FOREIGN KEY (department_id,source_lead_id) REFERENCES acq_leads(department_id,id),
    ADD CONSTRAINT acq_plan_direct_student UNIQUE (direct_student_id,department_id),
    ADD CONSTRAINT acq_plan_enrollment FOREIGN KEY (lead_id,direct_student_id,department_id)
        REFERENCES edu_plans(lead_id,student_id,department_id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE edu_plans ADD CONSTRAINT edu_plan_student_department FOREIGN KEY (student_id,department_id) REFERENCES acq_students(id,department_id);

-- Only an academic handoff is created. Sales contracts and finance intakes
-- continue to require their existing sources.
ALTER TABLE acq_academic_intakes
    ALTER COLUMN contract_id DROP NOT NULL,
    ADD COLUMN direct_student_id uuid UNIQUE,
    ADD CONSTRAINT academic_intake_origin CHECK (num_nonnulls(contract_id,direct_student_id)=1),
    ADD CONSTRAINT academic_intake_direct FOREIGN KEY (direct_student_id,department_id) REFERENCES acq_plans(direct_student_id,department_id);

-- Newly provisioned employees need not log in before data entry. Exclude
-- admin and demonstration accounts, including their alternate bindings.
CREATE VIEW edu_entry_bindings AS
SELECT b.* FROM edu_active_bindings b
WHERE b.role IN ('sales','blogger','advisor','teacher')
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN system_administrators a ON a.binding_id=r.id WHERE r.user_id=b.user_id)
  AND NOT EXISTS (SELECT FROM role_bindings r JOIN preview_grants g ON r.id IN (g.admin_binding_id,g.target_binding_id) WHERE r.user_id=b.user_id);

-- +goose Down
LOCK TABLE acq_students, acq_plans, acq_academic_intakes, edu_plans IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM acq_plans WHERE direct_student_id IS NOT NULL)
        OR EXISTS (SELECT FROM acq_students WHERE sales_id IS NULL OR sales_binding_id IS NOT NULL OR blogger_binding_id IS NOT NULL OR student_number IS NOT NULL)
    THEN RAISE EXCEPTION 'Direct student data exists; restore a coordinated snapshot instead'; END IF;
END $$;
-- +goose StatementEnd
DROP VIEW edu_entry_bindings;
ALTER TABLE acq_academic_intakes DROP COLUMN direct_student_id, ALTER COLUMN contract_id SET NOT NULL;
ALTER TABLE acq_plans DROP COLUMN source_lead_id, DROP COLUMN direct_student_id,
    ADD FOREIGN KEY (department_id,lead_id) REFERENCES acq_leads(department_id,id);
ALTER TABLE edu_plans DROP CONSTRAINT edu_plan_enrollment, DROP CONSTRAINT edu_plan_student_department;
DROP INDEX acq_student_page, acq_student_name;
ALTER TABLE acq_students DROP COLUMN student_code, DROP COLUMN student_number,
    DROP COLUMN sales_binding_id, DROP COLUMN blogger_binding_id, ALTER COLUMN sales_id SET NOT NULL;
