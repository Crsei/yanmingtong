//go:build integration

package integration_test

import (
	"bytes"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/students"
)

func b5pExec(t *testing.T, db *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	_, err := db.Exec(t.Context(), q, args...)
	must(t, err)
}
func b5pID(t *testing.T, db *pgxpool.Pool, q string, args ...any) string {
	t.Helper()
	var id string
	must(t, db.QueryRow(t.Context(), q, args...).Scan(&id))
	return id
}
func b5pBind(t *testing.T, db *pgxpool.Pool, sid string, who member) {
	t.Helper()
	b5pExec(t, db, `CALL stu_bind_account($1,$2,NULL,'disposable identity proof')`, sid, who.grant)
}
func b5pGrant(t *testing.T, db *pgxpool.Pool, sid string, who member, op string) {
	t.Helper()
	b5pExec(t, db, `CALL stu_authorize_admission($1,$2,$3,'disposable policy',now()-interval '1 hour',now()+interval '1 hour')`, sid, who.grant, op)
}
func b5pFile(t *testing.T, who member, sid string) originalTicket {
	t.Helper()
	input := docInput(who.dept, "")
	delete(input, "leadId")
	input["purpose"] = "student_material"
	input["resourceId"] = sid
	f := decodeB1[originalTicket](t, who.call(t, "POST", "/uploads", input, idKey(nonce(t)), 201))
	f.finish(t, who)
	return f
}
func TestB5PStudentPrivacy(t *testing.T) {
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "P" + strings.ToUpper(nonce(t)[:10])
	sales := provision(t, g, dept, "sales")
	peerSales := provision(t, g, dept, "sales")
	t1 := provision(t, g, dept, "teacher")
	t2 := provision(t, g, dept, "teacher")
	a1 := provision(t, g, dept, "advisor")
	a2 := provision(t, g, dept, "advisor")
	academic := provision(t, g, dept, "academic")
	director := provision(t, g, dept, "director")
	finance := director.addRole(t, g, dept, "finance")
	foreign := provision(t, g, dept+"B", "academic")
	p1 := provision(t, g, dept, "student")
	p2 := provision(t, g, dept, "student")
	major := b5pID(t, db, `SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, sales.dept)
	publish(t, policyInput(sales.dept, "sales", "disposable", "2022-01-01", "0.01"), true)
	lead := newLead(t, sales, "同名学生", "入学核对", t1.UserID, "")
	plan := decodeB1[acquisition.PlanView](t, sales.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{Level: "本科", TargetSchool: "目标院校", Destination: "待定", EntryDate: "2024-09-01", Cohort: "2024", ClassType: "规划", MajorID: major, AdvisorID: a1.UserID, ServiceStatus: "服务中"}, DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "研究论文", Target: "初稿", Deadline: "2025-09-01", Status: "进行中", Notes: "internal-delivery-note"}}}}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, sales, lead.ID)
	original.finish(t, sales)
	signed := decodeB1[acquisition.SignResult](t, sales.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201))
	sid := signed.StudentID
	task := plan.DeliveryItems[0].ID
	sid2 := b5pID(t, db, `INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,'同名学生') RETURNING id`, sales.dept, peerSales.UserID)
	p1.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	b5pBind(t, db, sid, p1)
	b5pBind(t, db, sid2, p2)
	for _, teacher := range []member{t1, t2} {
		b5pExec(t, db, `CALL edu_set_teacher_eligibility($1,'paper',true,'isolated test')`, teacher.grant)
	}
	b5pExec(t, db, `UPDATE edu_services SET kind='paper',teacher_binding_id=$2,version=version+1 WHERE id=$1`, task, t1.grant)
	b5pExec(t, db, `INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,37,'internal-progress-note','学生可见进展')`, task, t1.UserID)
	b5pExec(t, db, `INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,contact_result,output,feedback,teacher_progress,issue,risk,risk_level,week_start,policy_version) VALUES($1,$2,current_date,'联系','输出','反馈','教师进展','问题','internal-weekly-risk','medium',current_date,1)`, sid, a1.UserID)
	b5pExec(t, db, `INSERT INTO edu_student_messages(student_id,sender_id,sender_role,body) VALUES($1,$2,'academic','本人通知')`, sid, academic.UserID)
	p1.call(t, "PUT", "/student/me/education", students.EducationInput{School: "本人院校", Grade: "大三", Major: "数学"}, nil, 200)
	profile := "/students/" + sid + "/"
	for _, zone := range []string{"profile", "contracts", "learning", "services", "finance", "admissions"} {
		t1.call(t, "GET", profile+zone, nil, nil, 403)
	}
	peerSales.call(t, "GET", profile+"contracts", nil, nil, 404)
	foreign.call(t, "GET", profile+"profile", nil, nil, 404)
	director.call(t, "GET", profile+"contracts", nil, nil, 200)
	director.call(t, "GET", profile+"finance", nil, nil, 403)
	sales.call(t, "GET", profile+"learning", nil, nil, 403)
	finance.call(t, "GET", profile+"services", nil, nil, 403)
	fv := decodeB1[students.Finance](t, finance.call(t, "GET", profile+"finance", nil, nil, 200))
	if len(fv.Contracts) != 1 || fv.Contracts[0].ID != signed.ContractID {
		t.Fatal("financial zone failed to project student contract")
	}
	assertNoFinanceFields(t, academic.call(t, "GET", profile+"services", nil, nil, 200).data)
	lv := decodeB1[students.Learning](t, a1.call(t, "GET", profile+"learning", nil, nil, 200))
	if len(lv.Progress) != 1 || lv.Progress[0].Description != "internal-progress-note" || len(lv.Weekly) != 1 || lv.Weekly[0].Risk != "internal-weekly-risk" || lv.Weekly[0].RiskLevel != "medium" {
		t.Fatal("scoped advisor learning facts missing")
	}
	own := p1.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
	assertNoFinanceFields(t, own.data)
	if bytes.Contains(own.data, []byte("internal-")) {
		t.Fatal("student received staff-only notes")
	}
	dv := decodeB1[students.Dashboard](t, own)
	if dv.Profile.ID != sid || len(dv.Tasks) != 1 || dv.Tasks[0].ID != task || len(dv.Progress) != 1 || dv.Progress[0].Description != "学生可见进展" || len(dv.Messages) != 1 || dv.Messages[0].Body != "本人通知" {
		t.Fatal("dashboard did not project own source facts")
	}
	other := decodeB1[students.Dashboard](t, p2.call(t, "GET", "/student/me/dashboard", nil, nil, 200))
	if other.Profile.ID != sid2 || other.Profile.School != nil || len(other.Progress)+len(other.Messages)+len(other.Tasks) != 0 {
		t.Fatal("same-name students shared a dashboard")
	}
	for _, kind := range []string{"paper", "portfolio", "competition", "patent"} {
		file := b5pFile(t, p1, sid)
		mat := decodeB1[students.Material](t, p1.call(t, "POST", "/student/me/materials", students.MaterialInput{Category: kind, Title: "本人材料", FileID: file.ID}, nil, 201))
		access := "/files/" + file.ID + "/access"
		mustStatus(t, t1, "GET", access, nil, nil, 403, 404)
		mustStatus(t, p2, "GET", access, nil, nil, 403, 404)
		if kind != "paper" {
			p1.call(t, "PUT", "/student/me/materials/"+mat.ID+"/task", students.MaterialShare{DeliveryID: &task}, nil, 404)
			continue
		}
		p2.call(t, "POST", "/student/me/materials", students.MaterialInput{Category: kind, Title: "错误材料", FileID: file.ID}, nil, 404)
		share := "/student/me/materials/" + mat.ID + "/task"
		p2.call(t, "PUT", share, students.MaterialShare{DeliveryID: &task}, nil, 404)
		p1.call(t, "PUT", share, students.MaterialShare{DeliveryID: &task}, nil, 200)
		if string(t1.call(t, "GET", access, nil, nil, 200).data) != originalText {
			t.Fatal("assigned teacher lost explicitly linked bytes")
		}
		mustStatus(t, t2, "GET", access, nil, nil, 403, 404)
		b5pExec(t, db, `UPDATE edu_services SET teacher_binding_id=$2,version=version+1 WHERE id=$1`, task, t2.grant)
		mustStatus(t, t1, "GET", access, nil, nil, 403, 404)
		t2.call(t, "GET", access, nil, nil, 200)
		p1.call(t, "PUT", share, students.MaterialShare{}, nil, 200)
		mustStatus(t, t2, "GET", access, nil, nil, 403, 404)
	}
	b5pExec(t, db, `UPDATE edu_plans SET advisor_binding_id=$2,version=version+1 WHERE lead_id=$1`, lead.ID, a2.grant)
	a1.call(t, "GET", profile+"learning", nil, nil, 404)
	a2.call(t, "GET", profile+"learning", nil, nil, 200)
	replacement := provision(t, g, dept, "student")
	b5pExec(t, db, `CALL stu_bind_account($1,$2,$3,'isolated verified correction')`, sid, replacement.grant, p1.UserID)
	p1.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	updated := decodeB1[students.Dashboard](t, replacement.call(t, "GET", "/student/me/dashboard", nil, nil, 200))
	if updated.Profile.ID != sid || len(updated.Materials) != 4 {
		t.Fatal("identity correction lost student record")
	}
	access := "/files/" + updated.Materials[0].FileID + "/access"
	mustStatus(t, p1, "GET", access, nil, nil, 403, 404)
	replacement.call(t, "GET", access, nil, nil, 200)
	b5pExec(t, db, `CALL stu_bind_account($1,NULL,$2,'withdraw disputed binding')`, sid, replacement.UserID)
	replacement.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	mustStatus(t, replacement, "GET", access, nil, nil, 403, 404)
	var audit bool
	must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log WHERE action='student.bind' AND object_id=$1 AND reason::jsonb->>'previous'=$2)`, sid, p1.UserID).Scan(&audit))
	if !audit {
		t.Fatal("operator rebind lacks prior identity audit")
	}
}
