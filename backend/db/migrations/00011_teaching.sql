-- +goose Up
CREATE VIEW edu_lesson_materials AS SELECT l.delivery_id,l.proof_file_id AS file_id,f.filename AS title,'lesson_evidence'::text AS category FROM edu_lesson_facts l JOIN private_files f ON f.id=l.proof_file_id;
-- +goose StatementBegin
CREATE FUNCTION edu_guard_case_kind() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind IS DISTINCT FROM OLD.kind AND EXISTS(SELECT FROM edu_case_history WHERE delivery_id=OLD.id) THEN
  RAISE EXCEPTION 'cannot reclassify a delivery with a recorded case' USING ERRCODE='23514', CONSTRAINT='edu_case_fixed_kind';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_case_kind_guard BEFORE UPDATE OF kind ON edu_services FOR EACH ROW EXECUTE FUNCTION edu_guard_case_kind();
CREATE VIEW edu_task_materials AS SELECT * FROM edu_lesson_materials;
CREATE TABLE edu_progress_facts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), delivery_id uuid NOT NULL REFERENCES acq_deliveries(id),
 teacher_id uuid NOT NULL REFERENCES users(id), percent int NOT NULL CHECK(percent BETWEEN 0 AND 100),
 description text NOT NULL CHECK(btrim(description)<>''), service_progress text NOT NULL CHECK(btrim(service_progress)<>''),
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(id,delivery_id,teacher_id)
);
CREATE INDEX edu_progress_task ON edu_progress_facts(delivery_id,created_at,id);
ALTER TABLE edu_lesson_facts ADD CONSTRAINT edu_lesson_same_progress FOREIGN KEY(progress_id,delivery_id,teacher_id) REFERENCES edu_progress_facts(id,delivery_id,teacher_id);
CREATE TABLE edu_library_items (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), department_id uuid NOT NULL REFERENCES departments(id),
 category text NOT NULL CHECK(category IN ('lecture','skills','text')), title text NOT NULL CHECK(btrim(title)<>''),
 file_id uuid NOT NULL UNIQUE REFERENCES private_files(id), author_id uuid NOT NULL REFERENCES users(id), version bigint NOT NULL DEFAULT 1
);
CREATE TABLE edu_library_staff (material_id uuid REFERENCES edu_library_items(id), binding_id uuid REFERENCES role_bindings(id), PRIMARY KEY(material_id,binding_id));
CREATE TABLE edu_library_students (material_id uuid REFERENCES edu_library_items(id),student_id uuid REFERENCES acq_students(id),PRIMARY KEY(material_id,student_id));
CREATE INDEX edu_library_staff_reader ON edu_library_staff(binding_id,material_id);
CREATE INDEX edu_library_student_reader ON edu_library_students(student_id,material_id);
-- +goose StatementBegin
CREATE FUNCTION edu_library_access(file_id uuid,binding_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM edu_library_items l JOIN role_bindings b ON b.id=$2 AND b.department_id=l.department_id
 JOIN users u ON u.id=b.user_id AND u.disabled_at IS NULL WHERE l.file_id=$1 AND b.valid_from<=statement_timestamp()
 AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) AND (b.role='academic' OR
 (b.role IN ('teacher','advisor') AND EXISTS(SELECT FROM edu_library_staff s WHERE s.material_id=l.id AND s.binding_id=b.id)) OR
 (b.role='student' AND EXISTS(SELECT FROM edu_library_students s JOIN edu_student_accounts a ON a.student_id=s.student_id AND a.department_id=b.department_id AND a.user_id=b.user_id WHERE s.material_id=l.id))))
$$;
-- +goose StatementEnd
CREATE TABLE edu_student_messages (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), student_id uuid NOT NULL REFERENCES acq_students(id),
 body text NOT NULL CHECK(btrim(body)<>''), sender_id uuid NOT NULL REFERENCES users(id), sender_role text NOT NULL,
 material_id uuid REFERENCES edu_library_items(id), file_id uuid REFERENCES private_files(id),
 created_at timestamptz NOT NULL DEFAULT now(), CHECK((material_id IS NULL)=(file_id IS NULL))
);
CREATE INDEX edu_student_message_history ON edu_student_messages(student_id,created_at,id);
-- A case shares its stable task id with finance and the student profile. Contract goals,
-- teacher and DDL are read from the assigned delivery, not mutable client copies.
CREATE TABLE edu_competitions (
 id uuid PRIMARY KEY REFERENCES acq_deliveries(id), competition_type text NOT NULL,
 registration text NOT NULL, award text NOT NULL, authors text[] NOT NULL CHECK(cardinality(authors)>0),
 percent int NOT NULL CHECK(percent BETWEEN 0 AND 100), result_url text, version bigint NOT NULL
);
CREATE TABLE edu_patents (
 id uuid PRIMARY KEY REFERENCES acq_deliveries(id), patent_type text NOT NULL CHECK(patent_type IN ('software','design','utility','invention')),
 goal text NOT NULL CHECK(goal IN ('application','grant')), path text NOT NULL CHECK(path IN ('personal','school')),
 status text NOT NULL CHECK(status IN ('fee_reduced','school_complete','accepted','published','granted')),
 CHECK((status<>'fee_reduced' OR path='personal') AND (status<>'school_complete' OR path='school')),
 holders text[] NOT NULL CHECK(cardinality(holders)>0), inventors text[] NOT NULL CHECK(cardinality(inventors)>0),
 percent int NOT NULL CHECK(percent BETWEEN 0 AND 100), result_url text, version bigint NOT NULL
);
-- Operator-approved edges only; no default assumption about publication or a mandatory sequence.
CREATE TABLE edu_patent_transitions (
 department_id uuid NOT NULL REFERENCES departments(id), patent_type text NOT NULL CHECK(patent_type IN ('software','design','utility','invention')),
 goal text NOT NULL CHECK(goal IN ('application','grant')), path text NOT NULL CHECK(path IN ('personal','school')),
 from_status text NOT NULL CHECK(from_status IN ('fee_reduced','school_complete','accepted','published','granted')),
 to_status text NOT NULL CHECK(to_status IN ('accepted','published','granted') AND from_status<>to_status),
 approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''),
 CHECK((from_status<>'fee_reduced' OR path='personal') AND (from_status<>'school_complete' OR path='school')),
 PRIMARY KEY(department_id,patent_type,goal,path,from_status,to_status)
);
-- +goose StatementBegin
CREATE PROCEDURE edu_set_patent_transition(dept uuid, typ text, goal_name text, route text, src text, dst text, enabled boolean, approval text)
LANGUAGE plpgsql AS $$ BEGIN
 IF enabled IS NULL OR approval IS NULL OR btrim(approval)='' THEN RAISE EXCEPTION 'approval required'; END IF;
 IF enabled THEN
  INSERT INTO edu_patent_transitions VALUES(dept,typ,goal_name,route,src,dst,approval)
  ON CONFLICT(department_id,patent_type,goal,path,from_status,to_status) DO UPDATE SET approval_ref=excluded.approval_ref;
 ELSE
  DELETE FROM edu_patent_transitions WHERE department_id=dept AND patent_type=typ AND goal=goal_name AND path=route AND from_status=src AND to_status=dst;
  IF NOT FOUND THEN RAISE EXCEPTION 'unknown transition'; END IF;
 END IF;
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES('teaching.patent.rule.'||CASE WHEN enabled THEN 'enable' ELSE 'disable' END,'patent_transition',concat_ws(':',dept,typ,goal_name,route,src,dst),approval,1);
END $$;
-- +goose StatementEnd
REVOKE ALL ON PROCEDURE edu_set_patent_transition(uuid,text,text,text,text,text,boolean,text) FROM PUBLIC;
CREATE TABLE edu_case_history (
 delivery_id uuid REFERENCES acq_deliveries(id), version bigint NOT NULL, actor_id uuid NOT NULL REFERENCES users(id),
 detail jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(delivery_id,version)
);
CREATE TRIGGER edu_progress_no_replace BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_progress_facts FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER edu_case_no_replace BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_case_history FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE VIEW edu_patent_scope AS SELECT p.id,d.student_id,d.department_id,d.id AS delivery_id FROM edu_patents p JOIN edu_delivery_scope d ON d.id=p.id AND d.kind='patent';
CREATE VIEW edu_student_outcomes AS
 SELECT d.student_id,d.id AS delivery_id,d.kind,jsonb_strip_nulls(jsonb_build_object('status',c.registration||' / '||c.award,'percent',c.percent,'resultUrl',c.result_url,'attribution',array_to_string(c.authors,'、'))) AS detail
 FROM edu_delivery_scope d JOIN edu_competitions c ON c.id=d.id AND d.kind='competition'
 UNION ALL SELECT d.student_id,d.id,d.kind,jsonb_strip_nulls(jsonb_build_object('status',p.status,'percent',p.percent,'resultUrl',p.result_url,'attribution',array_to_string(p.holders,'、')||' / '||array_to_string(p.inventors,'、')))
 FROM edu_delivery_scope d JOIN edu_patents p ON p.id=d.id AND d.kind='patent';
-- +goose Down
DROP TRIGGER edu_case_kind_guard ON edu_services;
DROP FUNCTION edu_guard_case_kind();
DROP VIEW edu_student_outcomes,edu_patent_scope;
DROP VIEW edu_task_materials,edu_lesson_materials;
ALTER TABLE edu_lesson_facts DROP CONSTRAINT edu_lesson_same_progress;
DROP PROCEDURE edu_set_patent_transition(uuid,text,text,text,text,text,boolean,text);
DROP TABLE edu_case_history,edu_patent_transitions,edu_patents,edu_competitions;
DROP FUNCTION edu_library_access(uuid,uuid);
DROP TABLE edu_student_messages,edu_library_students,edu_library_staff,edu_library_items;
DROP TABLE edu_progress_facts;
