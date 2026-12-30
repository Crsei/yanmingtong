-- +goose Up
ALTER TABLE acq_leads ADD COLUMN phone text NOT NULL DEFAULT '',
 ADD COLUMN follow_note text NOT NULL DEFAULT '',
 ADD COLUMN responsible_id uuid REFERENCES users,
 ADD COLUMN updated_at timestamptz,
 ADD COLUMN updated_by uuid REFERENCES users,
 ADD COLUMN customer_number bigint GENERATED ALWAYS AS IDENTITY (START WITH 10001) UNIQUE;
-- Keep the latest human follow-up in the editable profile for existing leads.
UPDATE acq_leads l SET follow_note=f.note,updated_at=f.created_at,updated_by=f.actor_id
 FROM (SELECT DISTINCT ON (lead_id) lead_id,note,created_at,actor_id FROM acq_follows
       WHERE version>1 AND status<>'已签单' ORDER BY lead_id,version DESC) f
 WHERE f.lead_id=l.id;
ALTER TABLE acq_deliveries ADD COLUMN category text NOT NULL DEFAULT '';
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('contract_original','sales_receipt') AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material','lesson_evidence') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')) OR
 (purpose='announcement' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND workflow_resource_id=requested_department_id));

CREATE TABLE acq_collections (
 lead_id uuid PRIMARY KEY REFERENCES acq_contracts(lead_id),
 department_id uuid NOT NULL,
 evidence_id uuid NOT NULL,
 account_type text NOT NULL CHECK(account_type IN ('公户','私户')),
 company text NOT NULL CHECK(btrim(company)<>''),
 private_note text NOT NULL DEFAULT '',
 installments jsonb NOT NULL CHECK(jsonb_typeof(installments)='array'),
 submitted_at timestamptz,
 FOREIGN KEY(evidence_id,lead_id,department_id) REFERENCES private_files(id,lead_id,verified_department_id)
);

CREATE TABLE edu_major_heads (
 department_id uuid NOT NULL REFERENCES departments,
 track text NOT NULL CHECK(track IN ('设计','理工','文科')),
 major_id uuid NOT NULL,
 binding_id uuid NOT NULL REFERENCES role_bindings,
 PRIMARY KEY(department_id,track), UNIQUE(major_id), UNIQUE(binding_id),
 FOREIGN KEY(department_id,major_id) REFERENCES majors(department_id,id)
);

-- A configured department has no department-wide academic fallback. Old,
-- unconfigured installations retain their pre-existing scope until setup.
-- +goose StatementBegin
CREATE FUNCTION edu_major_access(bid uuid,dept uuid,mid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM edu_active_bindings b WHERE b.id=bid AND b.department_id=dept AND b.role='academic'
  AND (b.major_id IS NULL OR b.major_id=mid)
  AND (EXISTS(SELECT FROM edu_major_heads h WHERE h.major_id=mid AND h.binding_id=b.id AND h.department_id=dept)
    OR NOT EXISTS(SELECT FROM edu_major_heads h WHERE h.department_id=dept)))
$$;
-- +goose StatementEnd
CREATE VIEW edu_visible_plans AS SELECT p.* FROM edu_plans p
 WHERE nullif(current_setting('ymt.academic_binding',true),'') IS NULL OR
 edu_major_access(nullif(current_setting('ymt.academic_binding',true),'')::uuid,p.department_id,p.major_id);
CREATE VIEW edu_visible_students AS SELECT s.* FROM acq_students s
 WHERE nullif(current_setting('ymt.academic_binding',true),'') IS NULL OR
 EXISTS(SELECT FROM edu_visible_plans p WHERE p.student_id=s.id)
 OR (NOT EXISTS(SELECT FROM edu_plans p WHERE p.student_id=s.id) AND
 edu_major_access(nullif(current_setting('ymt.academic_binding',true),'')::uuid,s.department_id,NULL));
CREATE OR REPLACE VIEW edu_plan_scope AS SELECT p.*,b.user_id AS advisor_id FROM edu_visible_plans p LEFT JOIN edu_active_bindings b ON b.id=p.advisor_binding_id AND b.role='advisor' AND b.department_id=p.department_id;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION edu_receive_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT FROM acq_plans WHERE lead_id=NEW.lead_id AND direct_student_id=NEW.student_id AND department_id=NEW.department_id) THEN
    UPDATE acq_academic_intakes SET contract_id=NEW.id,direct_student_id=NULL
        WHERE direct_student_id=NEW.student_id AND department_id=NEW.department_id;
    IF NOT FOUND THEN RAISE EXCEPTION 'Missing direct intake'; END IF;
    UPDATE acq_plans SET direct_student_id=NULL WHERE lead_id=NEW.lead_id;
    RETURN NULL;
 END IF;
 INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p WHERE lead_id=NEW.lead_id;
 INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes)
 SELECT id,lead_id,CASE category WHEN '论文' THEN 'paper' WHEN '作品集' THEN 'portfolio' WHEN '文书' THEN 'writing'
 WHEN '竞赛' THEN 'competition' WHEN '专利' THEN 'patent' WHEN '面试' THEN 'interview' ELSE 'other' END,
 content,target,deadline,status,notes FROM acq_deliveries WHERE lead_id=NEW.lead_id;
 RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION edu_receive_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS(SELECT FROM acq_plans WHERE lead_id=NEW.lead_id AND direct_student_id=NEW.student_id AND department_id=NEW.department_id) THEN
    UPDATE acq_academic_intakes SET contract_id=NEW.id,direct_student_id=NULL
        WHERE direct_student_id=NEW.student_id AND department_id=NEW.department_id;
    IF NOT FOUND THEN RAISE EXCEPTION 'Missing direct intake'; END IF;
    UPDATE acq_plans SET direct_student_id=NULL WHERE lead_id=NEW.lead_id;
    RETURN NULL;
 END IF;
 INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p WHERE lead_id=NEW.lead_id;
 INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes) SELECT id,lead_id,'other',content,target,deadline,status,notes FROM acq_deliveries WHERE lead_id=NEW.lead_id;
 RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW edu_plan_scope AS SELECT p.*,b.user_id AS advisor_id FROM edu_plans p LEFT JOIN edu_active_bindings b ON b.id=p.advisor_binding_id AND b.role='advisor' AND b.department_id=p.department_id;
DROP VIEW edu_visible_students,edu_visible_plans;
DROP FUNCTION edu_major_access(uuid,uuid,uuid);
DROP TABLE edu_major_heads,acq_collections;
ALTER TABLE private_files DROP CONSTRAINT private_files_typed_parent,
 ADD CONSTRAINT private_files_typed_parent CHECK (
 (purpose='department_material' AND lead_id IS NULL AND workflow_resource_id IS NULL) OR
 (purpose='contract_original' AND lead_id IS NOT NULL AND workflow_resource_id IS NULL) OR
 (purpose IN ('task_evidence','student_material','finance_evidence','library_material','lesson_evidence') AND lead_id IS NULL AND workflow_resource_id IS NOT NULL) OR
 (purpose='promotion_image' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND content_type IN ('image/png','image/jpeg')) OR
 (purpose='announcement' AND lead_id IS NULL AND workflow_resource_id IS NOT NULL AND workflow_resource_id=requested_department_id));


ALTER TABLE acq_deliveries DROP COLUMN category;
ALTER TABLE acq_leads DROP COLUMN phone,DROP COLUMN follow_note,DROP COLUMN responsible_id,DROP COLUMN updated_at,DROP COLUMN updated_by,DROP COLUMN customer_number;
