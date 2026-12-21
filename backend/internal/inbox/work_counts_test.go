package inbox

import (
	"testing"

	"yanmingtong/backend/internal/core"
)

func TestWorkCounts(t *testing.T) {
	db, _ := testPools(t)
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	id := func(sql string, args ...any) string {
		t.Helper()
		var v string
		must(t, tx.QueryRow(ctx, sql, args...).Scan(&v))
		return v
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		must(t, err)
	}
	dept := id(`INSERT INTO departments(code,name) VALUES ('WORK','本部门') RETURNING id`)
	other := id(`INSERT INTO departments(code,name) VALUES ('OTHER','其他部门') RETURNING id`)
	user := id(`INSERT INTO users(display_name,password_hash) VALUES ('员工','unusable') RETURNING id`)
	peer := id(`INSERT INTO users(display_name,password_hash) VALUES ('同事','unusable') RETURNING id`)
	grant := func(role string) core.Actor {
		binding := id(`INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,$3) RETURNING id`, user, dept, role)
		return core.Actor{UserID: user, DepartmentID: dept, BindingID: binding, Role: role}
	}
	check := func(a core.Actor, pending, unread int) {
		t.Helper()
		counts, err := WorkCounts(ctx, tx, a)
		must(t, err)
		got := -1
		if counts.Pending != nil {
			got = *counts.Pending
		}
		if got != pending || unread != counts.Unread {
			t.Fatalf("%s: pending=%d unread=%d, want %d and %d", a.Role, got, counts.Unread, pending, unread)
		}
	}
	sales, academic, advisor, teacher := grant("sales"), grant("academic"), grant("advisor"), grant("teacher")
	exec(`INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id,read_at) VALUES
 ($1,NULL,'global','file.ready',gen_random_uuid(),NULL),($1,$2,'new','academic.intake',gen_random_uuid(),NULL),
 ($1,$2,'old','academic.intake',gen_random_uuid(),now())`, user, academic.BindingID)
	check(academic, -1, 1)
	check(teacher, -1, 0)
	check(advisor, -1, 0)
	exec(`CALL edu_publish_policy($1,1,'测试','UTC',3,false,ARRAY['open'],ARRAY['done'],1,'service_status',ARRAY['active'],'null')`, dept)
	lead := id(`INSERT INTO acq_leads(department_id,sales_id,customer_name,business_date,source,project,school_major,currency)
 VALUES ($1,$2,'学生',current_date,'s','p','m','CNY') RETURNING id`, dept, user)
	exec(`INSERT INTO acq_leads(department_id,sales_id,customer_name,business_date,source,project,school_major,currency,status)
 SELECT d,u,'其他',current_date,'s','p','m','CNY',s FROM (VALUES ($1::uuid,$2::uuid,'暂缓跟进'),($1,$2,'放弃签单'),
 ($1,$3::uuid,'待接待'),($4::uuid,$2,'待接待')) x(d,u,s)`, dept, user, peer, other)
	check(sales, 1, 0)
	exec(`INSERT INTO acq_plans(lead_id,department_id) VALUES ($1,$2)`, lead, dept)
	student := id(`INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES ($1,$2,'学生') RETURNING id`, dept, user)
	major := id(`INSERT INTO majors(department_id,code,name) VALUES ($1,'MAJOR','专业') RETURNING id`, dept)
	exec(`UPDATE role_bindings SET major_id=$1 WHERE id=$2`, major, advisor.BindingID)
	exec(`INSERT INTO edu_plans(lead_id,student_id,department_id,level,target_school,destination,cohort,class_type,service_status,major_id)
 VALUES ($1,$2,$3,'','','','','','active',$4)`, lead, student, dept, major)
	check(advisor, 0, 0) // same major is read-only
	exec(`UPDATE edu_plans SET advisor_binding_id=$1,version=version+1 WHERE lead_id=$2`, advisor.BindingID, lead)
	check(advisor, 1, 0)
	exec(`INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk,risk_level)
 SELECT $1,$2,today,date_trunc('week',today)::date,1,'已回访','','','','','','none'
 FROM (SELECT (statement_timestamp() AT TIME ZONE 'UTC')::date today) clock`, student, user)
	check(advisor, 0, 0)
	delivery := id(`INSERT INTO acq_deliveries(lead_id,position,content,target,status,notes) VALUES ($1,0,'任务','目标','open','') RETURNING id`, lead)
	exec(`INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes)
 VALUES ($1,$2,'paper','任务','目标',current_date-7,'open','')`, delivery, lead)
	check(academic, 1, 1)
	exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'测试')`, teacher.BindingID)
	exec(`UPDATE edu_services SET teacher_binding_id=$1,version=2 WHERE id=$2`, teacher.BindingID, delivery)
	exec(`INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id) VALUES
 ($1,$2,'edu.teacher.assigned:'||$3::uuid||':2','edu.teacher.assigned',$3),
 ($1,$2,'edu.ddl.overdue:'||$3::uuid||':1:1','edu.ddl.overdue',$3)`, user, teacher.BindingID, delivery)
	check(academic, 0, 1)
	check(teacher, 1, 2)
	exec(`UPDATE edu_services SET teacher_binding_id=NULL,version=3 WHERE id=$1`, delivery)
	check(teacher, 0, 0)
	exec(`UPDATE edu_services SET status='done',version=4 WHERE id=$1`, delivery)
	check(academic, 0, 1)

	director := grant("director")
	exec(`INSERT INTO edu_tickets(student_id,actor_id,actor_binding_id,content,source,closed_at) VALUES
 ($1,$2,$3,'未结','内部',NULL),($1,$2,$3,'已结','内部',now())`, student, user, director.BindingID)
	check(director, 1, 0)
	blogger := grant("blogger")
	exec(`INSERT INTO acq_promotion_drafts(id,department_id,blogger_id,binding_id,topic,script,platform,account,url,notes)
 VALUES(gen_random_uuid(),$1,$2,$3,'主题','','','','','')`, dept, user, blogger.BindingID)
	check(blogger, 1, 0)
	check(grant("blogger"), 0, 0)

	editor := grant("editor")
	source := id(`WITH p AS (INSERT INTO pub_resources(kind) VALUES('lecture') RETURNING id)
 INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,enabled)
 SELECT id,$1,'https://example.org','approved',60,60,true FROM p RETURNING id`, dept)
	exec(`WITH b AS (INSERT INTO pub_batches(source_id,url,policy_ref,status)
 SELECT $1,'https://example.org','approved','collected' FROM generate_series(1,2) RETURNING id)
 INSERT INTO pub_candidates(source_id,batch_id,version,fingerprint,body,classifier,title,topic,school)
 SELECT $1,id,row_number() OVER (),decode(repeat('00',32),'hex'),'内容','','标题','','' FROM b`, source)
	check(editor, 1, 0)
	exec(`UPDATE pub_sources SET paused=true WHERE id=$1`, source)
	check(editor, 0, 0)

	finance := grant("finance")
	creator := id(`INSERT INTO role_bindings(user_id,department_id,role) VALUES ($1,$2,'finance') RETURNING id`, peer, dept)
	policy := id(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,digits,rounding,allow_partial,allow_cross_month)
 VALUES ($1,'expense','报销','','1','测试',current_date,current_date+1,'CNY',2,'half_up',false,false) RETURNING id`, dept)
	file := id(`INSERT INTO file_upload_keys(user_id,binding_id,idempotency_key,request_digest)
 VALUES ($1,$2,'upload',decode(repeat('00',32),'hex')) RETURNING id`, peer, creator)
	exec(`INSERT INTO private_files(id,requested_department_id,verified_department_id,filename,content_type,byte_size,sha256)
 VALUES ($1,$2,$2,'凭证','application/pdf',1,decode(repeat('00',32),'hex'))`, file, dept)
	exec(`WITH c AS (INSERT INTO fin_claims(department_id,payee_id,creator_id,creator_binding_id,kind,category,source_id,policy_id,occurred_on,currency,direction,base_units,unit_rate,state)
 SELECT $1,payee,$2,$3,'expense','报销',gen_random_uuid(),$4,current_date,'CNY','out',1,1,'pending'
 FROM (VALUES ($2::uuid),($5::uuid)) x(payee) RETURNING id)
 INSERT INTO fin_revisions(claim_id,revision,units,amount,description,evidence_id) SELECT id,1,1,1,'报销',$6 FROM c`, dept, peer, creator, policy, user, file)
	check(finance, 1, 0)
}
