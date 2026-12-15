-- +goose Up
CREATE VIEW edu_active_bindings AS SELECT b.* FROM role_bindings b JOIN users u ON u.id=b.user_id
 WHERE u.disabled_at IS NULL AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp());
CREATE TABLE edu_policies (
 department_id uuid NOT NULL REFERENCES departments, version bigint NOT NULL CHECK(version>0), approval text NOT NULL CHECK(btrim(approval)<>''),
 timezone text NOT NULL, near_days integer NOT NULL CHECK(near_days>=0), overdue_on_ddl boolean NOT NULL,
 open_statuses text[] NOT NULL, completed_statuses text[] NOT NULL, week_start_iso int NOT NULL CHECK(week_start_iso BETWEEN 1 AND 7),
 denominator text NOT NULL CHECK(denominator IN ('all','service_status')), due_service_statuses text[] NOT NULL,
 zero_sample text NOT NULL CHECK(zero_sample IN ('null','zero')), published_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(department_id,version), CHECK(cardinality(open_statuses)>0 AND cardinality(completed_statuses)>0 AND NOT open_statuses && completed_statuses),
 CHECK((denominator='all' AND cardinality(due_service_statuses)=0) OR (denominator='service_status' AND cardinality(due_service_statuses)>0))
);
CREATE VIEW edu_current_policy AS SELECT DISTINCT ON (department_id) * FROM edu_policies ORDER BY department_id,version DESC;
-- +goose StatementBegin
CREATE PROCEDURE edu_publish_policy(uuid,bigint,text,text,int,boolean,text[],text[],int,text,text[],text) LANGUAGE plpgsql AS $$
BEGIN
 PERFORM 1 FROM departments WHERE id=$1 FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=$4) OR EXISTS(SELECT 1 FROM edu_policies WHERE department_id=$1 AND version >= $2)
 OR EXISTS(SELECT 1 FROM unnest($7||$8||$11) x WHERE x IS NULL OR btrim(x)='') THEN RAISE EXCEPTION 'invalid academic policy or version'; END IF;
 INSERT INTO edu_policies(department_id,version,approval,timezone,near_days,overdue_on_ddl,open_statuses,completed_statuses,week_start_iso,denominator,due_service_statuses,zero_sample) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12);
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES('edu.policy.publish','department',$1::text,$3,$2);
END $$;
-- +goose StatementEnd
REVOKE ALL ON PROCEDURE edu_publish_policy(uuid,bigint,text,text,int,boolean,text[],text[],int,text,text[],text) FROM PUBLIC;
CREATE TRIGGER edu_policy_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_policies FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TABLE edu_teacher_eligibility(binding_id uuid NOT NULL REFERENCES role_bindings, kind text NOT NULL CHECK(kind IN ('paper','portfolio','competition','patent','writing','interview')), enabled boolean NOT NULL, revision bigint NOT NULL, PRIMARY KEY(binding_id,kind));
-- +goose StatementBegin
CREATE PROCEDURE edu_set_teacher_eligibility(uuid,text,boolean,text) LANGUAGE plpgsql AS $$
DECLARE rev bigint;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM role_bindings WHERE id=$1 AND role='teacher') OR NULLIF(btrim($4),'') IS NULL THEN RAISE EXCEPTION 'invalid teaching qualification'; END IF;
 INSERT INTO edu_teacher_eligibility VALUES($1,$2,$3,1) ON CONFLICT(binding_id,kind) DO UPDATE SET enabled=excluded.enabled,revision=edu_teacher_eligibility.revision+1 RETURNING revision INTO rev;
 INSERT INTO audit_log(action,object_type,object_id,reason,version) VALUES('edu.eligibility.'||CASE WHEN $3 THEN 'enable' ELSE 'disable' END,'teacher_binding',$1::text,$2||': '||$4,rev);
END $$;
-- +goose StatementEnd
REVOKE ALL ON PROCEDURE edu_set_teacher_eligibility(uuid,text,boolean,text) FROM PUBLIC;
CREATE TABLE edu_plans(lead_id uuid PRIMARY KEY REFERENCES acq_plans, student_id uuid NOT NULL REFERENCES acq_students, department_id uuid NOT NULL REFERENCES departments,
 level text NOT NULL,target_school text NOT NULL,destination text NOT NULL,entry_date date,cohort text NOT NULL,class_type text NOT NULL,major_id uuid,
 advisor_binding_id uuid REFERENCES role_bindings,service_status text NOT NULL,version bigint NOT NULL DEFAULT 1,
 FOREIGN KEY(department_id,major_id) REFERENCES majors(department_id,id));
CREATE INDEX edu_plans_student ON edu_plans(student_id);
CREATE TABLE edu_services(id uuid PRIMARY KEY REFERENCES acq_deliveries,lead_id uuid NOT NULL REFERENCES edu_plans,kind text NOT NULL CHECK(kind IN ('paper','portfolio','competition','patent','writing','interview','other')),
 content text NOT NULL,target text NOT NULL,deadline date,status text NOT NULL,notes text NOT NULL,teacher_binding_id uuid REFERENCES role_bindings,version bigint NOT NULL DEFAULT 1);
ALTER TABLE edu_services ADD COLUMN ddl_version bigint NOT NULL DEFAULT 1 CHECK(ddl_version>0);
-- +goose StatementBegin
CREATE FUNCTION edu_advance_ddl() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.deadline IS DISTINCT FROM OLD.deadline OR NEW.status IS DISTINCT FROM OLD.status THEN NEW.ddl_version:=OLD.ddl_version+1; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_deadline_revision BEFORE UPDATE ON edu_services FOR EACH ROW EXECUTE FUNCTION edu_advance_ddl();
CREATE INDEX edu_services_plan ON edu_services(lead_id);
CREATE INDEX edu_services_deadline ON edu_services(deadline,id) WHERE deadline IS NOT NULL;
CREATE TABLE edu_revisions(resource text NOT NULL CHECK(resource IN ('plan','service')),id uuid NOT NULL,version bigint NOT NULL,snapshot jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(resource,id,version));
CREATE TABLE edu_assignments(resource text NOT NULL,id uuid NOT NULL,binding_id uuid NOT NULL REFERENCES role_bindings,version bigint NOT NULL,valid_from timestamptz NOT NULL DEFAULT statement_timestamp(),valid_until timestamptz,PRIMARY KEY(resource,id,version));
CREATE UNIQUE INDEX edu_assignment_active ON edu_assignments(resource,id) WHERE valid_until IS NULL;
-- +goose StatementBegin
CREATE FUNCTION edu_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE snap jsonb:=to_jsonb(NEW); rid uuid:=(snap->>TG_ARGV[1])::uuid; assigned uuid:=(snap->>TG_ARGV[2])::uuid;
BEGIN
 INSERT INTO edu_revisions(resource,id,version,snapshot) VALUES(TG_ARGV[0],rid,NEW.version,snap);
 IF TG_OP='INSERT' OR assigned IS DISTINCT FROM (to_jsonb(OLD)->>TG_ARGV[2])::uuid THEN
 UPDATE edu_assignments SET valid_until=statement_timestamp() WHERE resource=TG_ARGV[0] AND id=rid AND valid_until IS NULL;
 IF assigned IS NOT NULL THEN INSERT INTO edu_assignments(resource,id,binding_id,version) VALUES(TG_ARGV[0],rid,assigned,NEW.version); END IF;
 END IF; RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_plan_revision AFTER INSERT OR UPDATE ON edu_plans FOR EACH ROW EXECUTE FUNCTION edu_revision('plan','lead_id','advisor_binding_id');
CREATE TRIGGER edu_service_revision AFTER INSERT OR UPDATE ON edu_services FOR EACH ROW EXECUTE FUNCTION edu_revision('service','id','teacher_binding_id');
CREATE TRIGGER edu_revision_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_revisions FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE VIEW edu_import_plan AS SELECT c.lead_id,c.student_id,c.department_id,p.level,p.target_school,p.destination,p.entry_date,p.cohort,p.class_type,p.major_id,
 (SELECT CASE WHEN count(*)=1 THEN min(b.id::text)::uuid END FROM edu_active_bindings b WHERE b.role='advisor' AND b.user_id=p.advisor_id AND b.department_id=c.department_id AND (b.major_id IS NULL OR b.major_id=p.major_id)) advisor_binding_id,p.service_status
 FROM acq_contracts c JOIN acq_plans p USING(lead_id);
-- +goose StatementBegin
CREATE FUNCTION edu_receive_contract() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p WHERE lead_id=NEW.lead_id;
 INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes) SELECT id,lead_id,'other',content,target,deadline,status,notes FROM acq_deliveries WHERE lead_id=NEW.lead_id;
 RETURN NULL;
END $$;
-- +goose StatementEnd
INSERT INTO edu_plans SELECT p.*,1 FROM edu_import_plan p;
INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes) SELECT d.id,d.lead_id,'other',d.content,d.target,d.deadline,d.status,d.notes FROM acq_deliveries d JOIN edu_plans p USING(lead_id);
CREATE TRIGGER edu_contract_received AFTER INSERT ON acq_contracts FOR EACH ROW EXECUTE FUNCTION edu_receive_contract();
CREATE VIEW edu_plan_scope AS SELECT p.*,b.user_id AS advisor_id FROM edu_plans p LEFT JOIN edu_active_bindings b ON b.id=p.advisor_binding_id AND b.role='advisor' AND b.department_id=p.department_id;
CREATE VIEW edu_delivery_scope AS SELECT d.id,d.lead_id,p.student_id,p.department_id,d.kind,t.user_id AS teacher_id,p.advisor_id,p.major_id,d.deadline,d.status,
 COALESCE(d.status=ANY(c.completed_statuses),false) AS completed,d.version,d.content,d.target,d.notes,p.target_school,t.id AS teacher_binding_id,p.advisor_binding_id
 FROM edu_services d JOIN edu_plan_scope p USING(lead_id) LEFT JOIN edu_current_policy c USING(department_id)
 LEFT JOIN edu_teacher_eligibility e ON e.binding_id=d.teacher_binding_id AND e.kind=d.kind AND e.enabled
 LEFT JOIN edu_active_bindings t ON t.id=e.binding_id AND t.role='teacher' AND t.department_id=p.department_id AND (t.major_id IS NULL OR t.major_id=p.major_id);
CREATE FUNCTION edu_can_advise(uuid,uuid,boolean) RETURNS boolean LANGUAGE sql STABLE AS 'SELECT EXISTS(SELECT 1 FROM edu_active_bindings b JOIN edu_plans p ON p.department_id=b.department_id WHERE b.id=$1 AND b.role=''advisor'' AND p.student_id=$2 AND (p.advisor_binding_id=b.id OR (NOT $3 AND b.major_id=p.major_id)))';
CREATE FUNCTION edu_task_access(uuid,uuid) RETURNS boolean LANGUAGE sql STABLE AS 'SELECT EXISTS(SELECT 1 FROM edu_delivery_scope d WHERE d.id=$1 AND d.teacher_binding_id=$2)';
CREATE FUNCTION edu_classify_deadline(date,text,edu_policies,timestamptz) RETURNS text LANGUAGE sql STABLE AS 'SELECT CASE WHEN $2=ANY(($3).open_statuses) THEN CASE WHEN $1 < ($4 AT TIME ZONE ($3).timezone)::date OR (($3).overdue_on_ddl AND $1=($4 AT TIME ZONE ($3).timezone)::date) THEN ''overdue'' WHEN $1-($4 AT TIME ZONE ($3).timezone)::date <= ($3).near_days THEN ''near'' END END';
CREATE FUNCTION edu_delivery_alert(uuid,timestamptz) RETURNS text LANGUAGE sql STABLE AS 'SELECT edu_classify_deadline(d.deadline,d.status,c,$2) FROM edu_services d JOIN edu_plans p USING(lead_id) JOIN edu_policies c USING(department_id) WHERE d.id=$1 ORDER BY c.version DESC LIMIT 1';
CREATE TABLE edu_deadline_events(delivery_id uuid NOT NULL REFERENCES edu_services,version bigint NOT NULL,policy_version bigint NOT NULL,kind text NOT NULL CHECK(kind IN ('near','overdue')),deadline date NOT NULL,observed_at timestamptz NOT NULL,PRIMARY KEY(delivery_id,version,policy_version,kind));
CREATE TABLE edu_tickets(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),student_id uuid NOT NULL REFERENCES acq_students,actor_id uuid NOT NULL REFERENCES users,actor_binding_id uuid NOT NULL REFERENCES role_bindings,content text NOT NULL,source text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),closed_at timestamptz);
CREATE INDEX edu_tickets_student ON edu_tickets(student_id);
CREATE TABLE edu_ticket_mentions(ticket_id uuid NOT NULL REFERENCES edu_tickets,delivery_id uuid NOT NULL REFERENCES edu_services,teacher_binding_id uuid NOT NULL REFERENCES role_bindings,PRIMARY KEY(ticket_id,delivery_id));
CREATE INDEX edu_mentions_binding ON edu_ticket_mentions(teacher_binding_id,ticket_id);
CREATE TABLE edu_weekly_facts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),student_id uuid NOT NULL REFERENCES acq_students,actor_id uuid NOT NULL REFERENCES users,occurred_on date NOT NULL,week_start date NOT NULL,policy_version bigint NOT NULL,contact_result text NOT NULL,output text NOT NULL,feedback text NOT NULL,teacher_progress text NOT NULL,issue text NOT NULL,risk text NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX edu_weekly_student ON edu_weekly_facts(student_id,occurred_on DESC,created_at DESC);
CREATE TABLE edu_lesson_facts(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),delivery_id uuid NOT NULL REFERENCES edu_services,student_id uuid NOT NULL REFERENCES acq_students,teacher_id uuid NOT NULL REFERENCES users,occurred_on date NOT NULL,started_at timestamptz NOT NULL,ended_at timestamptz NOT NULL,minutes int NOT NULL CHECK(minutes>0),units numeric NOT NULL CHECK(units>0),category text NOT NULL,progress_id uuid NOT NULL,proof_file_id uuid REFERENCES private_files,proof_url text,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX edu_lesson_delivery ON edu_lesson_facts(delivery_id,ended_at DESC);
CREATE TRIGGER edu_lesson_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_lesson_facts FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
CREATE TRIGGER edu_weekly_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON edu_weekly_facts FOR EACH STATEMENT EXECUTE FUNCTION acq_fee_immutable();
-- River may dequeue an assignment/mention long after it was created. It carries
-- only identifiers; suppress even the hint if the precise relationship ended.
-- +goose StatementBegin
CREATE FUNCTION edu_filter_notification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind='edu.teacher.assigned' AND NOT EXISTS(
   SELECT 1 FROM edu_assignments x WHERE x.resource='service' AND x.id=NEW.resource_id AND x.binding_id=NEW.binding_id AND x.valid_until IS NULL
   AND NEW.event_key=NEW.kind||':'||x.id::text||':'||x.version::text AND edu_task_access(x.id,x.binding_id)) THEN RETURN NULL; END IF;
 IF NEW.kind='edu.advisor.assigned' AND NOT EXISTS(
   SELECT 1 FROM edu_assignments x WHERE x.resource='plan' AND x.id=NEW.resource_id AND x.binding_id=NEW.binding_id AND x.valid_until IS NULL
   AND NEW.event_key=NEW.kind||':'||x.id::text||':'||x.version::text) THEN RETURN NULL; END IF;
 IF NEW.kind='edu.ticket.mention' AND NOT EXISTS(
   SELECT 1 FROM edu_ticket_mentions m JOIN edu_tickets t ON t.id=m.ticket_id WHERE m.ticket_id=NEW.resource_id AND t.closed_at IS NULL
   AND m.teacher_binding_id=NEW.binding_id AND edu_task_access(m.delivery_id,NEW.binding_id)) THEN RETURN NULL; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER edu_guard_job BEFORE INSERT ON inbox_notifications FOR EACH ROW WHEN(NEW.kind IN ('edu.teacher.assigned','edu.advisor.assigned','edu.ticket.mention')) EXECUTE FUNCTION edu_filter_notification();
-- +goose Down
DROP TRIGGER edu_guard_job ON inbox_notifications;
DROP FUNCTION edu_filter_notification();
DROP TABLE edu_lesson_facts,edu_weekly_facts,edu_ticket_mentions,edu_tickets,edu_deadline_events;
DROP FUNCTION edu_delivery_alert(uuid,timestamptz),edu_classify_deadline(date,text,edu_policies,timestamptz),edu_task_access(uuid,uuid),edu_can_advise(uuid,uuid,boolean);
DROP VIEW edu_delivery_scope,edu_plan_scope;
DROP TRIGGER edu_contract_received ON acq_contracts;
DROP FUNCTION edu_receive_contract(); DROP VIEW edu_import_plan;
DROP TABLE edu_assignments,edu_revisions,edu_services,edu_plans; DROP FUNCTION edu_revision();
DROP FUNCTION edu_advance_ddl();
DROP PROCEDURE edu_set_teacher_eligibility(uuid,text,boolean,text),edu_publish_policy(uuid,bigint,text,text,int,boolean,text[],text[],int,text,text[],text);
DROP TABLE edu_teacher_eligibility; DROP VIEW edu_current_policy; DROP TABLE edu_policies; DROP VIEW edu_active_bindings;
