-- +goose Up
-- Only attributes absent from the sales/education sources belong here.
CREATE TABLE stu_education (
 student_id uuid PRIMARY KEY REFERENCES acq_students(id), school text NOT NULL, grade text NOT NULL, major text NOT NULL
);
CREATE TABLE stu_materials (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), student_id uuid NOT NULL REFERENCES acq_students(id),
 category text NOT NULL CHECK(category IN ('paper','patent','portfolio','competition')),
 file_id uuid NOT NULL UNIQUE REFERENCES private_files(id), title text NOT NULL CHECK(btrim(title)<>''),
 delivery_id uuid REFERENCES edu_services(id), created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stu_materials_student ON stu_materials(student_id,created_at,id);
CREATE OR REPLACE VIEW edu_task_materials AS
 SELECT delivery_id,file_id,title,category FROM edu_lesson_materials
 UNION ALL SELECT m.delivery_id,m.file_id,m.title,m.category FROM stu_materials m
 JOIN edu_delivery_scope d ON d.id=m.delivery_id AND d.student_id=m.student_id AND d.kind=m.category;
-- A task link is explicit consent, not a department-wide share. Re-evaluate the
-- current task assignee for every download; do not persist recipient grants.
-- +goose StatementBegin
CREATE FUNCTION edu_student_file_access(fid uuid,bid uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM stu_materials m JOIN edu_delivery_scope d ON d.id=m.delivery_id AND d.student_id=m.student_id AND d.kind=m.category
 JOIN role_bindings b ON b.id=bid AND b.department_id=d.department_id AND b.role='teacher' AND b.user_id=d.teacher_id
 JOIN users u ON u.id=b.user_id AND u.disabled_at IS NULL
 WHERE m.file_id=fid AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) AND edu_task_access(d.id,bid));
$$;
-- +goose StatementEnd
CREATE TABLE stu_applications (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), student_id uuid NOT NULL REFERENCES acq_students(id),
 opportunity_id uuid NOT NULL REFERENCES pub_resources(id), title text NOT NULL, kind text NOT NULL, school text NOT NULL,
 stage text NOT NULL CHECK(stage IN ('submitted','interview','interviewed','offered','rejected','withdrawn')),
 version bigint NOT NULL DEFAULT 1, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(student_id,opportunity_id), UNIQUE(student_id,id)
);
CREATE TABLE stu_application_events (
 application_id uuid NOT NULL REFERENCES stu_applications(id), version bigint NOT NULL, stage text NOT NULL, note text NOT NULL,
 actor_id uuid NOT NULL REFERENCES users(id), recorded_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(application_id,version)
);
CREATE TABLE stu_admissions (
 student_id uuid PRIMARY KEY REFERENCES acq_students(id), outcome text NOT NULL CHECK(outcome IN ('admitted','not_admitted','other')),
 destination text NOT NULL, application_id uuid, frozen boolean NOT NULL DEFAULT false, version bigint NOT NULL,
 CHECK(outcome<>'admitted' OR btrim(destination)<>''), FOREIGN KEY(student_id,application_id) REFERENCES stu_applications(student_id,id)
);
-- Append-only record survives corrections and reopening. Includes the exact result at each decision.
CREATE TABLE stu_admission_events (
 student_id uuid NOT NULL REFERENCES acq_students(id), version bigint NOT NULL, action text NOT NULL, outcome text NOT NULL,
 destination text NOT NULL, application_id uuid, frozen boolean NOT NULL, reason text NOT NULL,
 actor_id uuid NOT NULL, binding_id uuid NOT NULL, policy_ref text, recorded_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(actor_id,binding_id) REFERENCES role_bindings(user_id,id), PRIMARY KEY(student_id,version)
);
CREATE TRIGGER stu_admission_history_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON stu_admission_events FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER stu_application_history_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON stu_application_events FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
-- Operator installs named, time-bounded grants for an exact student, action and binding. No seed policies.
CREATE TABLE stu_archive_authorizations (
 student_id uuid NOT NULL REFERENCES acq_students(id), binding_id uuid NOT NULL REFERENCES role_bindings(id),
 action text NOT NULL CHECK(action IN ('archive','correct','reopen')), approval_ref text NOT NULL CHECK(btrim(approval_ref)<>''),
 valid_from timestamptz NOT NULL, valid_until timestamptz NOT NULL CHECK(valid_until>valid_from),
 PRIMARY KEY(student_id,binding_id,action)
);
-- Database operator only. expected_user is NULL for a first binding, otherwise
-- the previous identity must match. Lock order is shared by all own mutations.
-- +goose StatementBegin
CREATE PROCEDURE stu_bind_account(sid uuid, student_grant uuid, expected_user uuid, verification_ref text)
LANGUAGE plpgsql AS $$
DECLARE dep uuid; uid uuid; old_uid uuid;
BEGIN
 IF nullif(btrim(verification_ref),'') IS NULL THEN RAISE EXCEPTION 'verification reference required'; END IF;
 SELECT department_id INTO STRICT dep FROM acq_students WHERE id=sid FOR UPDATE;
 SELECT user_id INTO old_uid FROM edu_student_accounts WHERE student_id=sid FOR UPDATE;
 IF old_uid IS DISTINCT FROM expected_user THEN RAISE EXCEPTION 'binding changed'; END IF;
 IF student_grant IS NULL THEN
   IF expected_user IS NULL THEN RAISE EXCEPTION 'revocation requires the currently bound account'; END IF;
   DELETE FROM edu_student_accounts WHERE student_id=sid;
 ELSE
 SELECT b.user_id INTO STRICT uid FROM role_bindings b JOIN users u ON u.id=b.user_id
 WHERE b.id=student_grant AND b.role='student' AND b.department_id=dep AND u.disabled_at IS NULL
 AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) FOR SHARE OF b,u;
 INSERT INTO edu_student_accounts(student_id,user_id,department_id) VALUES(sid,uid,dep)
 ON CONFLICT(student_id) DO UPDATE SET user_id=excluded.user_id;
 END IF;
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES('student.bind','student',sid::text,
 jsonb_build_object('previous',old_uid,'user',uid,'binding',student_grant,'verification',verification_ref)::text,1);
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON PROCEDURE stu_bind_account(uuid,uuid,uuid,text) FROM PUBLIC;
-- +goose StatementBegin
CREATE PROCEDURE stu_authorize_admission(sid uuid,bid uuid,operation text,approval text,since timestamptz,until_at timestamptz)
LANGUAGE plpgsql AS $$
BEGIN
 IF nullif(btrim(approval),'') IS NULL OR operation NOT IN ('archive','correct','reopen') THEN RAISE EXCEPTION 'approval and operation required'; END IF;
 PERFORM 1 FROM acq_students s JOIN role_bindings b ON b.department_id=s.department_id
 WHERE s.id=sid AND b.id=bid AND b.role IN ('director','academic','advisor') FOR UPDATE OF s;
 IF NOT FOUND THEN RAISE EXCEPTION 'invalid scope'; END IF;
 IF since IS NULL AND until_at IS NULL THEN
   DELETE FROM stu_archive_authorizations WHERE student_id=sid AND binding_id=bid AND action=operation;
 ELSE
   INSERT INTO stu_archive_authorizations VALUES(sid,bid,operation,approval,since,until_at)
   ON CONFLICT(student_id,binding_id,action) DO UPDATE SET approval_ref=excluded.approval_ref,valid_from=excluded.valid_from,valid_until=excluded.valid_until;
 END IF;
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES('student.admission_policy','student',sid::text,
 jsonb_build_object('binding',bid,'operation',operation,'approval',approval,'from',since,'until',until_at)::text,1);
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON PROCEDURE stu_authorize_admission(uuid,uuid,text,text,timestamptz,timestamptz) FROM PUBLIC;
-- +goose Down
CREATE OR REPLACE VIEW edu_task_materials AS SELECT delivery_id,file_id,title,category FROM edu_lesson_materials;
DROP PROCEDURE stu_bind_account(uuid,uuid,uuid,text),stu_authorize_admission(uuid,uuid,text,text,timestamptz,timestamptz);
DROP TABLE stu_archive_authorizations,stu_admission_events,stu_admissions,stu_application_events,stu_applications;
DROP FUNCTION edu_student_file_access(uuid,uuid);
DROP TABLE stu_materials,stu_education;
