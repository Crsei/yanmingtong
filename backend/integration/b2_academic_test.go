//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/domain"
)

func TestB2Fulfillment(t *testing.T) {
	if os.Getenv("B0_TEST_DATABASE_URL") == "" || os.Getenv("B0_BIN_DIR") == "" {
		t.Fatal("use the disposable integration harness")
	}
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "B2" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, dept, "sales")
	acad := provision(t, g, dept, "academic")
	owner := provision(t, g, dept, "advisor")
	majorOnly := provision(t, g, dept, "advisor")
	first := provision(t, g, dept, "teacher")
	next := provision(t, g, dept, "teacher")
	foreign := provision(t, g, dept+"X", "academic")
	var major string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, acad.dept).Scan(&major))
	lead := newLead(t, seller, "B2学生", "履约", "", "")
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{Level: "本科", MajorID: major, AdvisorID: owner.UserID, ServiceStatus: "fixture-active"}, DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "原签单条目", Target: "第一次反馈", Status: "fixture-open"}}}}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	publish(t, policyInput(seller.dept, "sales", "B2-fixture", "2022-01-01", "0.02"), true)
	sign := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201))
	student := sign.StudentID
	id := plan.DeliveryItems[0].ID
	path := "/academic/deliveries/" + id
	planPath := "/academic/students/" + student + "/plan"
	servicePath := "/academic/students/" + student + "/services"
	type body = map[string]any
	setPolicy := func(d string, version int, zero string) {
		_, e := db.Exec(ctx, `CALL edu_publish_policy($1,$2,'isolated B2 acceptance','UTC',1,false,ARRAY['fixture-open'],ARRAY['fixture-done'],1,'service_status',ARRAY['fixture-active'],$3)`, d, version, zero)
		must(t, e)
	}
	acad.call(t, "GET", "/academic/supervision", nil, nil, 409)
	options := func(m member) academic.PlanningOptions {
		return decodeB1[academic.PlanningOptions](t, m.call(t, "GET", "/academic/planning-options", nil, nil, 200))
	}
	owner.call(t, "GET", "/academic/planning-options", nil, nil, 403)
	if o := options(acad); o.Policy != nil || len(o.Advisors) != 2 || len(o.Majors) == 0 {
		t.Fatal("planning needs real department options even without a policy")
	}
	setPolicy(acad.dept, 1, "null")
	setPolicy(foreign.dept, 1, "null")
	if o := options(foreign); len(o.Advisors) != 0 || o.Policy == nil || o.Policy.Open[0] != "fixture-open" ||
		o.Policy.DueStatuses[0] != "fixture-active" || o.Policy.OverdueOnDeadline {
		t.Fatal("incorrect policy or cross-department advisor choices")
	}
	for _, binding := range []string{first.grant, next.grant} {
		_, e = db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,'paper',true,'isolated B2 acceptance')`, binding)
		must(t, e)
	}
	getReport := func(m member) academic.Supervision {
		return decodeB1[academic.Supervision](t, m.call(t, "GET", "/academic/supervision", nil, nil, 200))
	}
	empty := getReport(foreign)
	if empty.Students != 0 || empty.CompletionRate != nil || len(empty.RiskStudents) != 0 {
		t.Fatal("cross-department roster or null denominator leak")
	}
	setPolicy(foreign.dept, 2, "zero")
	empty = getReport(foreign)
	if empty.CompletionRate == nil || *empty.CompletionRate != 0 {
		t.Fatal("configured zero denominator ignored")
	}
	if r := getReport(acad); r.Due != 1 || r.Followed != 0 || len(r.MissingStudents) != 1 || r.MissingStudents[0].StudentID != student {
		t.Fatal("signed student missing from due roster")
	}
	weekStart := getReport(acad).WeekStart
	_, e = db.Exec(ctx, `INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk,risk_level) VALUES($1,$2,$3::date-1,$3::date-7,1,'上周已访','','','','','无风险','none')`, student, owner.UserID, weekStart)
	must(t, e)
	if getReport(acad).Followed != 0 {
		t.Fatal("last week counted as this week's follow-up")
	}
	originalPlan := decodeB1[academic.PlanList](t, acad.call(t, "GET", planPath+"s", nil, nil, 200))
	if len(originalPlan.Items) != 1 || originalPlan.Items[0].Level != "本科" || originalPlan.Items[0].AdvisorBindingID == nil || *originalPlan.Items[0].AdvisorBindingID != owner.grant {
		t.Fatal("signed plan did not preserve the active advisor")
	}
	acad.call(t, "PATCH", planPath, body{"expectedVersion": 1, "leadId": lead.ID, "destination": "新去向"}, nil, 200)
	history := decodeB1[academic.PlanList](t, acad.call(t, "GET", "/academic/plans/"+lead.ID+"/history", nil, nil, 200))
	if len(history.Items) != 2 || history.Items[0].Destination != "" || history.Items[1].Destination != "新去向" {
		t.Fatal("plan history overwritten")
	}
	before := time.Now().UTC()
	date := func(n int) string { return before.AddDate(0, 0, n).Format("2006-01-02") }
	patch := func(version int64, b body) academic.Delivery {
		b["expectedVersion"] = version
		return decodeB1[academic.Delivery](t, acad.call(t, "PATCH", path, b, nil, 200))
	}
	d := patch(1, body{"kind": "paper", "content": "修改后反馈", "deadline": date(4)})
	if d.ID != id {
		t.Fatal("changed stable signed delivery identity")
	}
	foreign.call(t, "PATCH", path, body{"expectedVersion": d.Version, "notes": "不可写"}, nil, 404)
	acad.call(t, "PATCH", path, body{"expectedVersion": int64(1), "notes": "过期"}, nil, 409)
	acad.call(t, "PUT", path+"/assignments", body{"expectedVersion": d.Version, "teacherBindingId": owner.grant}, nil, 404)
	acad.call(t, "POST", servicePath, body{"leadId": lead.ID, "kind": "patent", "content": "不得分配", "target": "无资格", "status": "fixture-open", "teacherBindingId": next.grant}, nil, 404)
	assign := func(v int64, binding string) academic.Delivery {
		return decodeB1[academic.Delivery](t, acad.call(t, "PUT", path+"/assignments", body{"expectedVersion": v, "teacherBindingId": binding}, nil, 200))
	}
	d = assign(d.Version, first.grant)
	first.call(t, "GET", path, nil, nil, 200)
	next.call(t, "GET", path, nil, nil, 404)
	majorOnly.call(t, "GET", path, nil, nil, 200)
	taskFile := docInput(first.dept, lead.ID)
	delete(taskFile, "leadId")
	taskFile["purpose"] = "task_evidence"
	taskFile["resourceId"] = id
	proof := decodeB1[originalTicket](t, first.call(t, "POST", "/uploads", taskFile, idKey(nonce(t)), 201))
	proof.finish(t, first)
	filePath := "/files/" + proof.ID + "/access"
	if !bytes.Equal(first.call(t, "GET", filePath, nil, nil, 200).data, []byte(originalText)) {
		t.Fatal("task evidence changed")
	}
	ticketBody := body{"studentId": student, "content": "需复核材料", "source": "周回访", "deliveryIds": []string{id}}
	majorOnly.call(t, "POST", "/tickets", ticketBody, nil, 404)
	ticket := decodeB1[academic.Ticket](t, owner.call(t, "POST", "/tickets", ticketBody, nil, 201))
	first.call(t, "GET", "/tickets/"+ticket.ID, nil, nil, 200)
	next.call(t, "GET", "/tickets/"+ticket.ID, nil, nil, 404)
	d = assign(d.Version, next.grant)
	first.call(t, "GET", path, nil, nil, 404)
	first.call(t, "GET", filePath, nil, nil, 404)
	first.call(t, "GET", "/tickets/"+ticket.ID, nil, nil, 404)
	next.call(t, "GET", path, nil, nil, 200)
	next.call(t, "GET", "/tickets/"+ticket.ID, nil, nil, 404)
	majorOnly.call(t, "GET", path, nil, nil, 200)
	if d.TeacherID == nil || *d.TeacherID != next.UserID {
		t.Fatal("teacher did not change")
	}
	// Start the real queue after reassignment; obsolete pending hints must never appear.
	launch(t, "worker", "notification worker started")
	eventually(t, "current assignee hint", func() bool {
		for _, n := range next.inbox(t, "").Items {
			if n.Kind == "edu.teacher.assigned" && n.ResourceID == id {
				return true
			}
		}
		return false
	})
	for _, n := range first.inbox(t, "").Items {
		if n.Kind == "edu.teacher.assigned" || n.Kind == "edu.ticket.mention" {
			t.Fatal("queued old relationship emitted a stale hint")
		}
	}
	secondTicket := decodeB1[academic.Ticket](t, acad.call(t, "POST", "/tickets", ticketBody, nil, 201))
	eventually(t, "new teacher mention", func() bool {
		for _, n := range next.inbox(t, "").Items {
			if n.Kind == "edu.ticket.mention" && n.ResourceID == secondTicket.ID {
				return true
			}
		}
		return false
	})
	closed := decodeB1[academic.Ticket](t, acad.call(t, "POST", "/tickets/"+secondTicket.ID+"/close", nil, nil, 200))
	if closed.ClosedAt == nil {
		t.Fatal("ticket not closed")
	}
	// The scanner receives server time in production; advance that same clock here
	// independently of wall time. No fixture date is installed as a production rule.
	scan := func(delta int) {
		must(t, academic.ScanDeadlines(ctx, &domain.Store{DB: db}, before.AddDate(0, 0, delta)))
	}
	count := func(kind string) int {
		var n int
		must(t, db.QueryRow(ctx, `SELECT count(*) FROM inbox_notifications WHERE resource_id=$1 AND kind=$2`, id, "edu.ddl."+kind).Scan(&n))
		return n
	}
	scan(2)
	if count("near") != 0 {
		t.Fatal("early reminder")
	}
	scan(3)
	scan(3)
	if count("near") != 3 {
		t.Fatal("wrong near fanout or duplicate")
	}
	for _, m := range []member{acad, owner, next} {
		var ok bool
		must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM inbox_notifications WHERE kind='edu.ddl.near' AND resource_id=$1 AND binding_id=$2)`, id, m.grant).Scan(&ok))
		if !ok {
			t.Fatal("required recipient absent")
		}
	}
	d = patch(d.Version, body{"deadline": date(8)})
	scan(5)
	if count("overdue") != 0 {
		t.Fatal("stale original deadline emitted overdue")
	}
	scan(9)
	scan(9)
	if count("overdue") != 3 {
		t.Fatal("wrong overdue fanout")
	}
	d = patch(d.Version, body{"status": "fixture-done"})
	scan(12)
	if count("overdue") != 3 || !d.Completed {
		t.Fatal("completion did not suppress overdue reminder")
	}
	// Two overdue services and two weekly records still represent a single student.
	d = patch(d.Version, body{"deadline": date(-1), "status": "fixture-open"})
	extra := decodeB1[academic.Delivery](t, acad.call(t, "POST", servicePath, body{"leadId": lead.ID, "kind": "paper", "content": "补充项目", "target": "评估", "status": "fixture-open", "deadline": date(-1), "teacherBindingId": next.grant}, nil, 201))
	if extra.ID == id || extra.TeacherID == nil || *extra.TeacherID != next.UserID {
		t.Fatal("supplement lost its own task")
	}
	r := getReport(acad)
	_, e = db.Exec(ctx, `INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk,risk_level) SELECT $1,$2,$3,$4,1,'已回访','交付','需修改','已沟通','','反馈风险','high' FROM generate_series(1,2)`, student, owner.UserID, date(0), r.WeekStart)
	must(t, e)
	r = getReport(acad)
	if r.Students != 1 || r.Due != 1 || r.Followed != 1 || r.CompletionRate == nil || *r.CompletionRate != 1 || len(r.RiskStudents) != 1 || len(r.RiskStudents[0].Reasons) != 3 || len(r.OverdueStudents) != 1 || len(r.MissingStudents) != 0 {
		t.Fatalf("incorrect student-level supervision: %+v", r)
	}
	overview := decodeB1[academic.Overview](t, acad.call(t, "GET", "/academic/overview", nil, nil, 200))
	if len(overview.Items) != 2 || overview.Items[0].Alert == nil || *overview.Items[0].Alert != "overdue" || overview.Items[0].ContactResult == nil || *overview.Items[0].ContactResult != "已回访" {
		t.Fatal("overview missed latest real follow-up or deadline")
	}
	if overview.NearDays != 1 || overview.BusinessDate != date(0) {
		t.Fatal("overview did not carry the policy's business date and deadline window")
	}
	for _, row := range overview.Items {
		if row.TeacherName == nil || *row.TeacherName != next.Identifier || row.AdvisorName == nil || *row.AdvisorName != owner.Identifier {
			t.Fatal("overview names must follow the current assignments, not historical bindings")
		}
	}
	advisorReport := decodeB1[academic.Overview](t, owner.call(t, "GET", "/academic/overview", nil, nil, 200))
	if len(advisorReport.Items) != 2 || advisorReport.Items[0].TeacherName != nil || advisorReport.Items[0].AdvisorName != nil {
		t.Fatal("advisor view unexpectedly exposes academic staff names")
	}
	dh := decodeB1[academic.DeliveryHistory](t, acad.call(t, "GET", path+"/history", nil, nil, 200))
	if len(dh.Items) < 3 || dh.Items[0].Content != "原签单条目" || dh.Items[len(dh.Items)-1].ID != id {
		t.Fatal("lost original delivery revision")
	}
	acad.call(t, "PATCH", planPath, body{"leadId": lead.ID, "expectedVersion": 2, "advisorBindingId": majorOnly.grant, "serviceStatus": "fixture-paused"}, nil, 200)
	owner.call(t, "GET", path, nil, nil, 200)
	owner.call(t, "POST", "/tickets", ticketBody, nil, 404)
	majorOnly.call(t, "POST", "/tickets", ticketBody, nil, 201)
	r = getReport(acad)
	if r.Students != 1 || r.Due != 0 || r.CompletionRate != nil || len(r.MissingStudents) != 0 {
		t.Fatal("configured service-status denominator counted paused student")
	}
	// Changing the policy must use a department's civil midnight, not UTC or the
	// host zone. This future date never creates a current worker reminder.
	d = patch(d.Version, body{"deadline": "2099-01-02"})
	_, e = db.Exec(ctx, `CALL edu_publish_policy($1,2,'isolated B2 local-midnight acceptance','Pacific/Kiritimati',0,true,ARRAY['fixture-open'],ARRAY['fixture-done'],7,'all',ARRAY[]::text[],'zero')`, acad.dept)
	must(t, e)
	var beforeMidnight, atMidnight, historical string
	must(t, db.QueryRow(ctx, `SELECT coalesce(edu_delivery_alert($1,'2099-01-01 09:59:59+00'),''),
		coalesce(edu_delivery_alert($1,'2099-01-01 10:00:00+00'),''),
		edu_classify_deadline('2099-01-02','fixture-open',p,'2099-01-01 10:00:00+00')
		FROM edu_policies p WHERE department_id=$2 AND version=1`, d.ID, acad.dept).Scan(&beforeMidnight, &atMidnight, &historical))
	if beforeMidnight != "" || atMidnight != "overdue" || historical != "near" {
		t.Fatalf("civil DDL or version history changed: before=%q at=%q old=%q", beforeMidnight, atMidnight, historical)
	}
	var audited bool
	must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE object_id=$1 AND action='edu.policy.publish' AND version=2 AND reason='isolated B2 local-midnight acceptance' AND database_actor IS NOT NULL)`, acad.dept).Scan(&audited))
	if !audited {
		t.Fatal("published policy lacks the approving reference and database actor")
	}
}
