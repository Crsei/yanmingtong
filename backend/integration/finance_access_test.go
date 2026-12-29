//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
)

func TestB4FinanceReadAccess(t *testing.T) {
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	boot, err := auth.IssueBootstrap(ctx)
	must(t, err)
	first, password := nonce(t), nonce(t)
	owner := account{Identifier: "ACCESS-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: boot, Identifier: owner.Identifier, Name: "授权管理员", Department: "ADMIN", DepartmentName: "总部", Password: first}))
	var ownerBinding string
	must(t, db.QueryRow(ctx, `SELECT user_id,id FROM role_bindings`).Scan(&owner.UserID, &ownerBinding))
	g := endpoint(t)
	admin := newBrowser(t, g)
	admin.login(t, owner, first, "")
	admin.call(t, "POST", "/me/password", fields{"oldPassword": first, "newPassword": password}, nil, 204)
	admin.login(t, owner, password, "")
	command := func(action string, data fields, status int) {
		t.Helper()
		admin.call(t, "POST", "/system/admin/"+action, fields{"data": data}, nil, status)
	}
	fin := provision(t, g, "FIN", "finance")
	alternate := fin.addRole(t, g, "ADMIN", "director")
	head := provision(t, g, "FIN", "director")
	peer := provision(t, g, "BRANCH", "finance")
	seller := provision(t, g, "DESIGN", "sales")
	teacher := provision(t, g, "DESIGN", "teacher")
	seedPilot(t, db, seller, teacher, 1, 1)
	var contract, file, signed string
	must(t, db.QueryRow(ctx, `SELECT id,original_file_id,student_id FROM acq_contracts`).Scan(&contract, &file, &signed))
	command("student", fields{"department": "DESIGN", "name": "未签约学生", "code": "D-01", "major": "STUDY"}, 204)
	var student, plan string
	must(t, db.QueryRow(ctx, `SELECT s.id,p.lead_id FROM acq_students s JOIN edu_plans p ON p.student_id=s.id WHERE s.student_number='D-01'`).Scan(&student, &plan))
	command("assignment", fields{"department": "DESIGN", "studentId": student, "planId": plan, "teacherId": teacher.grant, "kind": "paper", "content": "论文辅导"}, 204)
	_, err = db.Exec(ctx, `WITH progress AS (
 INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress)
 SELECT d.id,$1,n,'private-notes','开题' FROM edu_services d CROSS JOIN generate_series(1,2) n WHERE d.lead_id=$2
 RETURNING id,delivery_id,teacher_id,percent
 ), lessons AS (
 INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,minutes,units,category,progress_id,proof_url,entry_binding_id,entry_category,entry_fee)
 SELECT delivery_id,$3,teacher_id,date '2026-01-01'+percent,45,0.75,'paper',id,CASE WHEN percent=2 THEN 'https://example.invalid/private' END,$4,'论文',150.25 FROM progress
 RETURNING id
 ) INSERT INTO edu_lesson_imports(department_id,reference,digest,lesson_id)
 SELECT $5,id::text,sha256(uuid_send(id)),id FROM lessons`, teacher.UserID, plan, student, ownerBinding, seller.dept)
	must(t, err)

	const grants = "/finance/shared-departments"
	students := grants + "/" + seller.dept + "/students"
	lessons := grants + "/" + seller.dept + "/lessons?studentId=" + student
	const entries = "/finance/company-entries?section="
	seller.call(t, "GET", grants, nil, nil, 403)
	seller.call(t, "GET", entries+"contracts", nil, nil, 403)
	for _, who := range []member{fin, peer, head} {
		list := decodeB1[finance.SharedDepartments](t, who.call(t, "GET", grants, nil, nil, 200))
		if len(list.Items) != 4 || list.Students != 2 || list.Lessons != 3 || len(list.Totals) != 1 {
			t.Fatalf("incomplete company scope: %+v", list)
		}
		b4Amount(t, list.Totals[0].Receivable, "1000.25")
		b4Amount(t, list.Totals[0].Unverified, "300.50")
		if list.Totals[0].EstimatedProfit != "" {
			t.Fatal("unpriced lesson should prevent estimated profit")
		}
		empty := decodeB1[finance.SharedDepartments](t, who.call(t, "GET", grants+"?departmentId="+fin.dept, nil, nil, 200))
		if empty.Students != 0 || len(empty.Totals) != 0 {
			t.Fatal("wrong scope for empty department")
		}
		page := decodeB1[finance.SharedStudents](t, who.call(t, "GET", grants+"/all/students?q=D-01", nil, nil, 200))
		if len(page.Items) != 1 || page.Items[0].ID != student || page.Items[0].DepartmentID != seller.dept {
			t.Fatal("company search lost unsigned student or department")
		}
		who.call(t, "GET", lessons, nil, nil, 200)
		who.call(t, "GET", grants+"/"+fin.dept+"/lessons?studentId="+student, nil, nil, 404)
		contracts := decodeB1[finance.CompanyEntries](t, who.call(t, "GET", entries+"contracts", nil, nil, 200))
		if len(contracts.Items) != 1 || contracts.Items[0].ID != contract || contracts.Items[0].DepartmentID != seller.dept {
			t.Fatal("missing cross-department contract")
		}
		b4Amount(t, contracts.Items[0].Remaining, "1000.25")
		if len(decodeB1[finance.CompanyEntries](t, who.call(t, "GET", entries+"contracts&departmentId="+fin.dept, nil, nil, 200)).Items) != 0 {
			t.Fatal("contract escaped department filter")
		}
		who.call(t, "GET", "/files/"+file+"/access", nil, nil, 404)
	}
	for _, section := range []string{"receipts", "claims", "payments", "settlements", "budgets", "forecasts", "nonHourly"} {
		if len(decodeB1[finance.CompanyEntries](t, head.call(t, "GET", entries+section, nil, nil, 200)).Items) != 0 {
			t.Fatalf("invented entry in %s", section)
		}
	}
	alternate.call(t, "GET", students, nil, nil, 403)
	alternate.call(t, "GET", entries+"contracts", nil, nil, 403)
	fin.call(t, "GET", students+"?bindingId="+peer.grant, nil, nil, 422)
	fin.call(t, "GET", grants+"/invalid/students", nil, nil, 422)
	fin.call(t, "GET", "/finance/ledgers/students/"+student, nil, nil, 404)
	if decodeB1[bool](t, fin.call(t, "GET", "/me/dividend-access", nil, nil, 200)) {
		t.Fatal("grant exposed dividend rights")
	}
	receipt := finance.ReceiptInput{Key: nonce(t), ReceivedOn: "2022-06-21", DueOn: "2022-07-01", AccountType: "public", Company: "测试", Amount: "50.25", EvidenceID: b4File(t, fin)}
	fin.call(t, "POST", "/finance/contracts/"+contract+"/receipts", receipt, nil, 404)

	page := decodeB1[finance.SharedStudents](t, fin.call(t, "GET", students+"?limit=1", nil, nil, 200))
	if len(page.Items) != 1 || page.Items[0].ID != student {
		t.Fatal("missing directly enrolled student")
	}
	u := page.Items[0]
	if u.LessonCount != 2 || u.Minutes != 90 || u.MissingProofCount != 2 || len(u.Balances) != 1 || u.Balances[0].Currency != "CNY" || u.Balances[0].EstimatedProfit != "" {
		t.Fatal("incomplete unsigned student account or invented profit")
	}
	b4Amount(t, u.Balances[0].LessonCost, "300.50")
	b4Amount(t, u.Balances[0].VerifiedCost, "0")
	page = decodeB1[finance.SharedStudents](t, fin.call(t, "GET", students+"?limit=1&cursor="+student, nil, nil, 200))
	if len(page.Items) != 1 || page.Items[0].ID != signed || len(page.Items[0].Balances) != 1 {
		t.Fatal("lost contract on the next page")
	}
	b4Amount(t, page.Items[0].Balances[0].ContractAmount, "1000.25")
	b4Amount(t, page.Items[0].Balances[0].Received, "0")
	raw := fin.call(t, "GET", lessons+"&limit=1", nil, nil, 200)
	for _, secret := range []string{"example.invalid", "private-notes", "proofUrl", "attendanceFileId", "teacherQuote", "evidenceId"} {
		if bytes.Contains(raw.data, []byte(secret)) {
			t.Fatalf("shared lesson leaked %s", secret)
		}
	}
	firstPage := decodeB1[finance.SharedLessons](t, raw)
	if len(firstPage.Items) != 1 {
		t.Fatal("missing shared lesson")
	}
	l := firstPage.Items[0]
	if !l.MissingProof || l.MissingRecording || !l.AwaitingReview || l.ClaimState != "" || l.TeacherName != teacher.Identifier || l.OccurredOn != "2026-01-03" || l.OriginalFee != "150.25" {
		t.Fatal("missing screenshot incorrectly changed the review state or disclosed a recording")
	}
	older := decodeB1[finance.SharedLessons](t, fin.call(t, "GET", lessons+"&limit=1&cursor="+l.ID, nil, nil, 200))
	if len(older.Items) != 1 || older.Items[0].OccurredOn != "2026-01-02" || !older.Items[0].MissingRecording || !older.Items[0].MissingProof || !older.Items[0].AwaitingReview {
		t.Fatal("incorrect lesson cursor or missing attachment indicators")
	}

	preview := newBrowser(t, g)
	preview.login(t, owner, password, "")
	preview.call(t, "POST", "/system/workspace", fields{"departmentId": fin.dept, "role": "finance", "bindingId": fin.grant}, nil, 204)
	preview.call(t, "GET", grants, nil, nil, 403)
	preview.call(t, "GET", lessons, nil, nil, 403)
	preview.call(t, "GET", entries+"contracts", nil, nil, 403)
	head.call(t, "POST", "/system/admin/financeDepartment", fields{"data": fields{"department": "ADMIN", "enabled": true}}, nil, 403)
	// A local rename cannot turn an ordinary director into a company reader.
	alternate.call(t, "POST", "/system/admin/unit", fields{"data": fields{"code": "ADMIN", "oldName": "总部", "name": "财务部"}}, nil, 204)
	alternate.call(t, "GET", students, nil, nil, 403)
	command("financeDepartment", fields{"department": "ADMIN", "enabled": true}, 204)
	alternate.call(t, "GET", students, nil, nil, 200)
	command("financeDepartment", fields{"department": "ADMIN", "enabled": false}, 204)
	alternate.call(t, "GET", students, nil, nil, 403)
	fin.call(t, "GET", students, nil, nil, 200)
	var audited bool
	must(t, db.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT action)=2 FROM audit_log
 WHERE action IN ('finance.department.enable','finance.department.disable') AND actor_id=$1 AND binding_id=$2 AND object_id=$3 AND change_summary LIKE '%ADMIN%'`, owner.UserID, ownerBinding, alternate.dept).Scan(&audited))
	if !audited {
		t.Fatal("missing attributed department classification history")
	}
}
