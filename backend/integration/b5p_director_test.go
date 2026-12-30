//go:build integration

package integration_test

import (
	"bytes"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/students"
	"yanmingtong/backend/internal/teaching"
)

func TestB5PDirectorOverview(t *testing.T) {
	db, err := pgxpool.New(t.Context(), os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "D" + strings.ToUpper(nonce(t)[:9])
	director := provision(t, g, code, "director")
	foreign := provision(t, g, code+"B", "director")
	foreignSeller := foreign.addRole(t, g, code+"B", "sales")
	seller := provision(t, g, code, "sales")
	teacher := provision(t, g, code, "teacher")
	advisor := provision(t, g, code, "advisor")
	fin := provision(t, g, code, "finance")
	reviewer := provision(t, g, code, "finance")
	exec := func(sql string, args ...any) { t.Helper(); b5pExec(t, db, sql, args...) }
	id := func(sql string, args ...any) string { t.Helper(); return b5pID(t, db, sql, args...) }
	publish(t, policyInput(seller.dept, "sales", "director-1", "2022-01-01", "0.01"), true)
	const name = "陈同名"
	lead := newLead(t, seller, name, "学生甲", teacher.UserID, "")
	major := id(`SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, seller.dept)
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version,
		ServiceProfile:  acquisition.ServiceProfile{MajorID: major, AdvisorID: advisor.UserID, ClassType: "规划班", TargetSchool: "目标院校", ServiceStatus: "active"},
		DeliveryItems: []acquisition.Delivery{
			{Deliverable: acquisition.Deliverable{Content: "论文指导", Target: "提交初稿", Status: "open", Notes: "private-delivery"}},
			{Deliverable: acquisition.Deliverable{Content: "实用新型", Target: "受理", Status: "open"}},
		},
	}, nil, 200))
	lead.Version = plan.Version
	paper, patent := plan.DeliveryItems[0].ID, plan.DeliveryItems[1].ID
	sign := func(lead acquisition.Lead, student string) acquisition.SignResult {
		t.Helper()
		file := startOriginal(t, seller, lead.ID)
		file.finish(t, seller)
		input := signCommand(lead, file.ID)
		if student != "" {
			input.StudentChoice = "existing"
			input.StudentID = student
		}
		return decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), input, idKey(nonce(t)), 201))
	}
	signed := sign(lead, "")
	sid := signed.StudentID
	sign(newLead(t, seller, name, "学生甲", teacher.UserID, ""), sid)
	const bare = `INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,$3) RETURNING id`
	empty := id(bare, seller.dept, seller.UserID, name)
	outside := id(bare, foreign.dept, foreignSeller.UserID, name)
	id(bare, seller.dept, seller.UserID, "不匹配")
	query := "/students?limit=1&q=" + url.QueryEscape(" 同名 ")
	page := decodeB1[students.DirectorPage](t, director.call(t, "GET", query, nil, nil, 200))
	if len(page.Items) != 1 || page.NextCursor != page.Items[0].ID {
		t.Fatal("directory did not page by student")
	}
	next := decodeB1[students.DirectorPage](t, director.call(t, "GET", query+"&cursor="+page.NextCursor, nil, nil, 200))
	if len(next.Items) != 1 || next.NextCursor != "" || (page.Items[0].ID != sid || next.Items[0].ID != empty) && (page.Items[0].ID != empty || next.Items[0].ID != sid) {
		t.Fatal("directory leaked a department, duplicated a contract or omitted an unbilled student")
	}
	if len(decodeB1[students.DirectorPage](t, director.call(t, "GET", "/students?q=%25", nil, nil, 200)).Items) != 0 {
		t.Fatal("search treated a literal percent as a wildcard")
	}
	if v := decodeB1[students.Overview](t, director.call(t, "GET", "/students/"+empty+"/overview", nil, nil, 200)); len(v.Totals) != 0 || len(v.Tasks) != 0 {
		t.Fatal("same-name students shared services or totals")
	}
	base := "/students/" + sid + "/"
	for _, m := range []member{seller, teacher, advisor, fin} {
		m.call(t, "GET", query, nil, nil, 403)
		m.call(t, "GET", base+"overview", nil, nil, 403)
	}
	foreign.call(t, "GET", base+"overview", nil, nil, 404)
	director.call(t, "GET", "/students/"+outside+"/overview", nil, nil, 404)
	for _, path := range []string{base + "finance", base + "learning", "/finance/ledgers/students/" + sid, "/finance/contracts/" + signed.ContractID + "/receipts"} {
		director.call(t, "GET", path, nil, nil, 403)
	}
	director.call(t, "GET", base+"admissions", nil, nil, 404)

	exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'isolated scope')`, teacher.grant)
	exec(`UPDATE edu_services SET kind='paper',teacher_binding_id=$2,version=version+1 WHERE id=$1`, paper, teacher.grant)
	exec(`UPDATE edu_services SET kind='patent',version=version+1 WHERE id=$1`, patent)
	exec(`INSERT INTO edu_patents(id,patent_type,goal,path,status,holders,inventors,percent,result_url,version) VALUES($1,'utility','application','personal','accepted',ARRAY['private-holder'],ARRAY['private-inventor'],60,'https://example.invalid/private-patent',1)`, patent)
	progressPath := "/teaching/tasks/" + paper + "/progress"
	progress := teaching.ProgressInput{Percent: 42, Description: "private-progress", ServiceProgress: "已完成开题"}
	director.call(t, "POST", progressPath, progress, nil, 403)
	lesson := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", "/teaching/tasks/"+paper+"/lessons", teaching.LessonInput{
		Content: progress.Description, ServiceProgress: progress.ServiceProgress, Percent: &progress.Percent, OccurredOn: "2022-06-16", StartedAt: "2022-06-16T09:00:00Z", Minutes: 60, ActualHours: "1", Category: "论文",
		ProofURL: "https://example.invalid/private-recording", AttendanceFileID: studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", paper)}, nil, 201))
	exec(`INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,contact_result,output,feedback,teacher_progress,issue,risk,risk_level,week_start,policy_version) VALUES($1,$2,current_date,'已联系','初稿','已收到','完成开题','private-issue','private-risk','low',current_date,1)`, sid, advisor.UserID)
	initial := decodeB1[students.Overview](t, director.call(t, "GET", base+"overview", nil, nil, 200))
	if len(initial.Tasks) != 2 || len(initial.Progress) != 1 || initial.Progress[0].Description != progress.ServiceProgress || initial.Progress[0].Percent != 42 || len(initial.Lessons) != 1 || initial.Lessons[0].Minutes != 60 || initial.Lessons[0].TeacherName == "" || len(initial.Weekly) != 1 || initial.Weekly[0].Output != "初稿" {
		t.Fatal("student service facts missing or not sanitized")
	}
	var hasPatent bool
	for _, task := range initial.Tasks {
		if task.ID == patent && task.CaseStatus == "accepted" && task.CasePercent != nil && *task.CasePercent == 60 {
			hasPatent = true
		}
	}
	if !hasPatent {
		t.Fatal("patent stage not visible")
	}
	if len(initial.Totals) != 1 || initial.Totals[0].Contracts == nil || initial.Totals[0].Costs != nil {
		t.Fatal("missing costs must not become zero")
	}
	b4Amount(t, initial.Totals[0].Contracts.Received, "0")

	// Source authorizations use the isolated department; all business amounts
	// are posted through the same claims, reviews and payments APIs as finance.
	exec(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','director fixture')`, fin.dept, teacher.UserID)
	exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month) VALUES
 ($1,'lesson','paper','engineering','1','director fixture','2022-01-01','2023-01-01','CNY',80.01,60,2,'half_up',true,false),
 ($1,'patent','agency','engineering','1','director fixture','2022-01-01','2023-01-01','USD',NULL,NULL,4,'half_up',true,false),
 ($1,'correction','agency','engineering','1','director fixture','2022-01-01','2023-01-01','USD',NULL,NULL,4,'half_up',true,false)`, fin.dept)
	financeFile, reviewFile, teacherFile := b4File(t, fin), b4File(t, reviewer), b4File(t, teacher)
	receipt := finance.ReceiptInput{Key: nonce(t), ReceivedOn: "2022-06-20", DueOn: "2022-07-15", AccountType: "private", Company: "private-account", Amount: "150.25", EvidenceID: financeFile}
	fin.call(t, "POST", "/finance/contracts/"+signed.ContractID+"/receipts", receipt, nil, 201)
	post := func(kind, source, pay string) string {
		t.Helper()
		creator, path, file := fin, "/finance/claims", financeFile
		if kind == "lesson" {
			creator, path, file = teacher, "/teaching/me/claims", teacherFile
		}
		claim := decodeB1[finance.Claim](t, creator.call(t, "POST", path, finance.ClaimInput{Kind: kind, SourceID: source, EvidenceID: file, Description: "private-claim"}, nil, 201))
		prefix := "/finance/claims/" + claim.ID
		creator.call(t, "POST", prefix+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
		if kind == "lesson" {
			pending := decodeB1[students.Overview](t, director.call(t, "GET", base+"overview", nil, nil, 200))
			if len(pending.Totals) != 1 || pending.Totals[0].Costs != nil {
				t.Fatal("unverified claim changed director costs")
			}
		}
		reviewer.call(t, "POST", prefix+"/reviews", finance.ReviewInput{Revision: 1, Decision: "verify", Amount: claim.Amount, EvidenceID: reviewFile}, nil, 200)
		settlement := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", finance.SettlementInput{Month: "2022-06", PayeeID: teacher.UserID, Currency: claim.Currency, Direction: claim.Direction}, nil, 201))
		director.call(t, "GET", "/finance/settlements/"+settlement.ID, nil, nil, 403)
		fin.call(t, "POST", "/finance/settlements/"+settlement.ID+"/payments", finance.PaymentInput{Key: nonce(t), Amount: pay, PaidOn: "2022-06-29", EvidenceID: b4File(t, fin)}, nil, 201)
		return claim.ID
	}
	post("lesson", lesson.ID, "30.01")
	fee := id(`INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,patent_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail) VALUES($1,'patent','agency',$2,$3,$4,'out','2022-06-18','USD',50.1234,'patent','isolated','private-budget') RETURNING id`, fin.dept, teacher.UserID, sid, patent)
	original := post("patent", fee, "50.1234")
	correction := id(`INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,original_claim_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail) VALUES($1,'correction','agency',$2,$3,$4,'in','2022-06-28','USD',50.1234,'correction','isolated','private-reversal') RETURNING id`, fin.dept, teacher.UserID, sid, original)
	post("correction", correction, "50.1234")
	raw := director.call(t, "GET", base+"overview", nil, nil, 200)
	for _, secret := range []string{"private-", "payeeId", "evidenceId", "fileId", "proofUrl", "proofFileId", "settlementId", "unitRate", "accountType", "company", "materials", "lines", teacher.UserID, financeFile, reviewFile, teacherFile, original} {
		if bytes.Contains(raw.data, []byte(secret)) {
			t.Fatalf("director received restricted field or value %q", secret)
		}
	}
	mustStatus(t, director, "GET", "/files/"+financeFile+"/access", nil, nil, 403, 404)
	view := decodeB1[students.Overview](t, raw)
	book := decodeB1[students.Finance](t, fin.call(t, "GET", base+"finance", nil, nil, 200))
	if len(view.Totals) != 2 || len(book.Costs) != 2 {
		t.Fatal("expected independent CNY and USD totals")
	}
	for i, row := range view.Totals {
		if row.Currency != book.Costs[i].Currency || row.Costs == nil {
			t.Fatal("director currency differs from finance")
		}
		b4Amount(t, row.Costs.Accrued, book.Costs[i].Accrued)
		b4Amount(t, row.Costs.Paid, book.Costs[i].Paid)
	}
	cny, usd := view.Totals[0], view.Totals[1]
	if cny.Contracts == nil || cny.Lessons == nil || cny.Patents != nil || usd.Contracts != nil || usd.Lessons != nil || usd.Patents == nil {
		t.Fatal("empty groups confused with zero amounts")
	}
	b4Amount(t, cny.Contracts.Receivable, "2000.40")
	b4Amount(t, cny.Contracts.Received, "150.25")
	b4Amount(t, cny.Contracts.Outstanding, "1850.15")
	b4Amount(t, cny.Lessons.Accrued, "80.01")
	b4Amount(t, cny.Lessons.Paid, "30.01")
	b4Amount(t, cny.Costs.Unpaid, "50")
	b4Amount(t, cny.Costs.Settling, "50")
	b4Amount(t, usd.Patents.Accrued, "0")
	b4Amount(t, usd.Patents.Paid, "0")
}
