//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/publishing"
	"yanmingtong/backend/internal/students"
	"yanmingtong/backend/internal/teaching"
)

type recoveryLogin struct {
	Identity        account
	Password, Grant string
}
type recoveryProof struct {
	Student, Contract, Delivery, Original, Payment, Claim, Opportunity, Application string
	Academic, Finance, Learner                                                      recoveryLogin
}

func testLogin(m member) recoveryLogin                { return recoveryLogin{m.account, m.password, m.grant} }
func (a recoveryLogin) auth(t *testing.T, b *browser) { b.login(t, a.Identity, a.Password, a.Grant) }
func journeyFile(t *testing.T, m member, purpose, resource string) string {
	t.Helper()
	in := docInput(m.dept, "")
	delete(in, "leadId")
	in["purpose"], in["resourceId"] = purpose, resource
	ticket := decodeB1[originalTicket](t, m.call(t, "POST", "/uploads", in, idKey(nonce(t)), 201))
	ticket.finish(t, m)
	return ticket.ID
}
func b6Ops(t *testing.T, ok bool, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(filepath.Join(os.Getenv("B0_BIN_DIR"), "ops"), args...)
	out, e := cmd.CombinedOutput()
	if (e == nil) != ok {
		t.Fatalf("ops %s success=%t: %s", args[0], e == nil, out)
	}
	return out
}
func TestB6Journey(t *testing.T) {
	db := b5cPool(t)
	g := endpoint(t)
	ctx := t.Context()
	code := "J" + strings.ToUpper(nonce(t)[:10])
	seller := provision(t, g, code, "sales")
	blog := provision(t, g, code, "blogger")
	acad := provision(t, g, code, "academic")
	adv := provision(t, g, code, "advisor")
	teacher := provision(t, g, code, "teacher")
	fin := provision(t, g, code, "finance")
	learner := provision(t, g, code, "student")
	editor := provision(t, g, code, "editor")
	outside := provision(t, g, code+"X", "academic")
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	next := now.AddDate(0, 0, 1).Format(time.DateOnly)
	week := now.AddDate(0, 0, -7).Format(time.DateOnly)
	sql := func(q string, args ...any) { t.Helper(); b5pExec(t, db, q, args...) }
	var saved recoveryProof
	saved.Academic = testLogin(acad)
	saved.Finance = testLogin(fin)
	saved.Learner = testLogin(learner)
	var ref acquisition.Referral
	var lead acquisition.Lead
	var plan acquisition.PlanView
	var fi acquisition.FinanceIntake
	var ai acquisition.AcademicIntake
	var asset, proofFile, attendance, progress, lesson, weekly, ticket, claim, settlement string
	// Each subtest consumes the preceding fact by ID. Never continue on incomplete steps.
	step := func(name string, fn func(*testing.T)) {
		t.Helper()
		if !t.Run(name, fn) {
			t.FailNow()
		}
	}
	step("01_blogger_attribution", func(t *testing.T) {
		p := decodeB1[acquisition.Promotion](t, blog.call(t, "POST", "/blogger/promotions", acquisition.PromotionInput{Platform: "验收平台", Account: "fixture", URL: "https://example.invalid/journey"}, nil, 201))
		ref = decodeB1[acquisition.Referral](t, blog.call(t, "POST", "/blogger/leads", acquisition.ReferralInput{WechatName: "案例昵称", CustomerName: "联合验收", GroupedAt: now, Direction: "理工", Intention: "已沟通", Source: "图文", UnitPrice: "60", Currency: "CNY", PromotionID: p.ID}, nil, 201))
		if ref.ID == "" || ref.Signed {
			t.Fatal("unclaimed referral was already signed")
		}
	})
	step("02_sales_confirms_identity_and_follows_up", func(t *testing.T) {
		lead = newLead(t, seller, "联合验收", "案例昵称", teacher.UserID, ref.ID)
		lead = decodeB1[acquisition.Lead](t, seller.call(t, "POST", "/sales/leads/"+lead.ID+"/follow-ups", acquisition.FollowInput{ExpectedVersion: lead.Version, Status: "方案沟通第一轮", Note: "核实客户与转介"}, nil, 200))
		if lead.Origin != "blogger" || lead.ReferralID != ref.ID {
			t.Fatal("attribution lost in follow-up")
		}
		major := b5pID(t, db, `SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, acad.dept)
		plan = decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{MajorID: major, TargetSchool: "售前目标", ServiceStatus: "active"}, DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "论文", Target: "初稿", Status: "open", Deadline: next}}}}, nil, 200))
		lead.Version = plan.Version
		saved.Delivery = plan.DeliveryItems[0].ID
	})
	step("03_sign_splits_academic_and_finance_intakes", func(t *testing.T) {
		publish(t, policyInput(seller.dept, "blogger", "journey-only", "2022-01-01", "0.02"), true)
		original := startOriginal(t, seller, lead.ID)
		original.finish(t, seller)
		saved.Original = original.ID
		cmd := signCommand(lead, original.ID)
		key := idKey(nonce(t))
		sign := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), cmd, key, 201))
		again := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), cmd, key, 201))
		if again != sign {
			t.Fatal("sign replay changed fact")
		}
		saved.Student, saved.Contract = sign.StudentID, sign.ContractID
		b5pBind(t, db, saved.Student, learner)
		fp := pageB1[acquisition.FinanceIntake](t, fin, "/finance/contract-intakes")
		ap := pageB1[acquisition.AcademicIntake](t, acad, "/academic/intakes")
		if len(fp.Items) != 1 || len(ap.Items) != 1 {
			t.Fatal("missing directed handoffs")
		}
		fi, ai = fp.Items[0], ap.Items[0]
		if fi.OriginalFileRef != saved.Original || fi.ContractID != saved.Contract || ai.StudentID != saved.Student || fi.StudentID != saved.Student || ai.ID == fi.ID {
			t.Fatal("crossed handoff")
		}
		assertNoFinanceFields(t, acad.call(t, "GET", "/academic/intakes/"+ai.ID, nil, nil, 200).data)
		outside.call(t, "GET", "/academic/intakes/"+ai.ID, nil, nil, 404)
	})
	step("04_academic_extends_the_same_plan", func(t *testing.T) {
		sql(`CALL edu_publish_policy($1,1,'B6 disposable fixture','UTC',2,false,ARRAY['open'],ARRAY['complete'],1,'all',ARRAY[]::text[],'null')`, acad.dept)
		sql(`CALL edu_set_teacher_eligibility($1,'paper',true,'B6 disposable fixture')`, teacher.grant)
		acad.call(t, "PATCH", "/academic/students/"+saved.Student+"/plan", map[string]any{"leadId": lead.ID, "expectedVersion": 1, "targetSchool": "教务确认目标", "advisorBindingId": adv.grant}, nil, 200)
		d := decodeB1[academic.Delivery](t, acad.call(t, "PATCH", "/academic/deliveries/"+saved.Delivery, map[string]any{"expectedVersion": 1, "kind": "paper", "target": "提交一版初稿"}, nil, 200))
		v := decodeB1[acquisition.AcademicIntake](t, acad.call(t, "GET", "/academic/intakes/"+ai.ID, nil, nil, 200))
		if d.ID != saved.Delivery || v.ServiceProfile.TargetSchool != "教务确认目标" || len(v.DeliveryItems) != 1 || v.DeliveryItems[0].Target != "提交一版初稿" || v.AssignedStaff.AdvisorID != adv.UserID {
			t.Fatal("handoff returned obsolete copy of the service plan")
		}
	})
	step("05_assignment_is_immediate_without_worker", func(t *testing.T) {
		teacher.call(t, "GET", "/teaching/tasks/"+saved.Delivery, nil, nil, 404)
		a := decodeB1[academic.Delivery](t, acad.call(t, "PUT", "/academic/deliveries/"+saved.Delivery+"/assignments", map[string]any{"expectedVersion": 2, "teacherBindingId": teacher.grant}, nil, 200))
		if a.TeacherID == nil || *a.TeacherID != teacher.UserID {
			t.Fatal("task ownership missing")
		}
		teacher.call(t, "GET", "/teaching/tasks/"+saved.Delivery, nil, nil, 200)
		outside.call(t, "GET", "/academic/deliveries/"+saved.Delivery, nil, nil, 404)
	})
	step("06_advisor_records_week_and_mentions_task_teacher", func(t *testing.T) {
		w := decodeB1[teaching.Receipt](t, adv.call(t, "POST", "/students/"+saved.Student+"/weekly-follow-ups", teaching.WeeklyInput{OccurredOn: day, ContactResult: "已回访", Output: "初稿", Feedback: "已记录", TeacherProgress: "开题", Issue: "内部协同", RiskLevel: "high", Risk: "仅内部风险字段"}, nil, 201))
		weekly = w.ID
		x := decodeB1[academic.Ticket](t, adv.call(t, "POST", "/tickets", academic.TicketInput{StudentID: saved.Student, Content: "请复核论文", Source: "学管回访", DeliveryIDs: []string{saved.Delivery}}, nil, 201))
		ticket = x.ID
		teacher.call(t, "GET", "/tickets/"+ticket, nil, nil, 200)
		v := decodeB1[academic.Supervision](t, acad.call(t, "GET", "/academic/supervision", nil, nil, 200))
		if v.Due != 1 || v.Followed != 1 || len(v.MissingStudents) != 0 {
			t.Fatal("supervision disagrees with actual student follow-up")
		}
	})
	step("07_teacher_records_progress_lesson_and_evidence", func(t *testing.T) {
		base := "/teaching/tasks/" + saved.Delivery
		proofFile = journeyFile(t, teacher, "task_evidence", saved.Delivery)
		attendance = studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", saved.Delivery)
		percent := 40
		l := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", base+"/lessons", teaching.LessonInput{
			Percent: &percent, Content: "仅内部评语", Remark: "仅内部核算", ServiceProgress: "完成论文初稿", OccurredOn: week,
			StartedAt: week + "T10:00:00Z", Minutes: 90, ActualHours: "1.50", Category: "论文", ProofFileID: proofFile, AttendanceFileID: attendance}, nil, 201))
		lesson = l.ID
		task := decodeB1[teaching.Task](t, teacher.call(t, "GET", base, nil, nil, 200))
		if len(task.Progress) != 1 || task.Progress[0].Percent != 40 {
			t.Fatal("missing progress")
		}
		progress = task.Progress[0].ID
		if len(task.Lessons) != 1 || task.Lessons[0].ID != lesson || task.Lessons[0].Minutes != 90 || task.Lessons[0].ProgressID != progress {
			t.Fatal("lesson lost its progress or duration")
		}
		teacher.call(t, "GET", "/students/"+saved.Student+"/profile", nil, nil, 403)
		fs := decodeB1[academic.Overview](t, acad.call(t, "GET", "/academic/overview", nil, nil, 200))
		if len(fs.Items) != 1 || fs.Items[0].LatestLesson == nil || fs.Items[0].LatestFollowUp == nil {
			t.Fatal("overview missing actual lesson or follow-up")
		}
	})
	step("08_finance_rejects_revises_and_checks_exact_amount", func(t *testing.T) {
		sql(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','B6 fixture')`, fin.dept, teacher.UserID)
		sql(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month) VALUES($1,'lesson','paper','engineering','b6','B6 fixture',$2::date-1,$3::date+1,'CNY',80,60,2,'half_up',true,true)`, fin.dept, week, day)
		ev := b4File(t, teacher)
		c := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", finance.ClaimInput{Kind: "lesson", SourceID: lesson, Description: "本次课程", EvidenceID: ev}, nil, 201))
		claim = c.ID
		saved.Claim = claim
		b4Amount(t, c.Amount, "120")
		base := "/finance/claims/" + claim
		fin.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
		teacher.call(t, "POST", base+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
		fin.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 200)
		outside.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
		fin.call(t, "POST", base+"/reviews", finance.ReviewInput{Revision: 1, Decision: "reject", Reason: "核定课时待复核"}, nil, 200)
		teacher.call(t, "POST", base+"/resubmit", finance.ResubmitInput{Revision: 1, Units: "1.25", Description: "老师核对后修订", EvidenceID: ev}, nil, 200)
		fv := b4File(t, fin)
		fin.call(t, "POST", base+"/reviews", finance.ReviewInput{Revision: 2, Decision: "verify", Amount: "120", EvidenceID: fv}, nil, 409)
		fin.call(t, "POST", base+"/reviews", finance.ReviewInput{Revision: 2, Decision: "verify", Amount: "100", EvidenceID: fv}, nil, 200)
	})
	step("09_settle_pay_receive_and_reconcile", func(t *testing.T) {
		s := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", finance.SettlementInput{Month: week[:7], PayeeID: teacher.UserID, Currency: "CNY", Direction: "out"}, nil, 201))
		settlement = s.ID
		if len(s.Lines) != 1 || s.Lines[0].ID != claim || len(s.Lines[0].Reviews) != 2 {
			t.Fatal("settlement missing approved amended claim")
		}
		p := decodeB1[finance.Payment](t, fin.call(t, "POST", "/finance/settlements/"+settlement+"/payments", finance.PaymentInput{Key: nonce(t), Amount: "100.00", PaidOn: day, EvidenceID: b4File(t, fin)}, nil, 201))
		saved.Payment = p.ID
		r := decodeB1[finance.Receipt](t, fin.call(t, "POST", "/finance/contracts/"+saved.Contract+"/receipts", finance.ReceiptInput{Key: nonce(t), Amount: "400.20", ReceivedOn: day, DueOn: next, AccountType: "public", Company: "验收专户", EvidenceID: b4File(t, fin)}, nil, 201))
		b4Amount(t, r.Outstanding, "600.00")
		b := decodeB1[finance.StudentBook](t, fin.call(t, "GET", "/finance/ledgers/students/"+saved.Student, nil, nil, 200))
		if len(b.Totals) != 1 || b.StudentID != saved.Student {
			t.Fatal("student book missing")
		}
		b4Amount(t, b.Totals[0].Paid, "100")
		h := decodeB1[acquisition.FinanceIntake](t, fin.call(t, "GET", "/finance/contract-intakes/"+fi.ID, nil, nil, 200))
		if h.ReceiptStatus != "partial" {
			t.Fatal("cash receipt did not update the handoff")
		}
	})
	step("10_student_receives_only_owned_progress_and_open_material", func(t *testing.T) {
		asset = journeyFile(t, acad, "library_material", acad.dept)
		m := decodeB1[teaching.Receipt](t, acad.call(t, "POST", "/academic/library", teaching.MaterialInput{Title: "开题讲座", Category: "lecture", FileID: asset}, nil, 201))
		acad.call(t, "PUT", "/academic/library/"+m.ID+"/audience", teaching.Audience{ExpectedVersion: 1, AdvisorBindings: []string{adv.grant}, TeacherBindings: []string{}, Students: []string{saved.Student}, NotifyStudents: true}, nil, 200)
		adv.call(t, "POST", "/advising/messages", teaching.MessageInput{StudentIDs: []string{saved.Student}, MaterialIDs: []string{m.ID}, Body: "请阅读开题资料"}, nil, 201)
		raw := learner.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
		assertNoFinanceFields(t, raw.data)
		if bytes.Contains(raw.data, []byte("仅内部")) {
			t.Fatal("internal staff note exposed")
		}
		v := decodeB1[students.Dashboard](t, raw)
		if v.Profile.ID != saved.Student || len(v.Tasks) != 1 || v.Tasks[0].ID != saved.Delivery || len(v.Progress) != 1 || v.Progress[0].ID != progress || len(v.Messages) < 1 {
			t.Fatal("student dashboard not joined to same facts")
		}
		if string(learner.call(t, "GET", "/files/"+asset+"/access", nil, nil, 200).data) != originalText {
			t.Fatal("missing released material")
		}
	})
	step("11_publish_follow_remind_and_apply", func(t *testing.T) {
		f := b5cSourceFixture(t, db, editor, "summer_camp")
		c := f.candidate(t)
		learner.call(t, "GET", "/public/opportunities/"+f.resource+"/preview", nil, nil, 404)
		f.publish(t, c, f.review(t, c, nil), 0)
		saved.Opportunity = f.resource
		learner.call(t, "PUT", "/student/me/opportunity-follows/"+f.resource, publishing.SubscribeInput{Enabled: true}, nil, 200)
		event := "finance.intake:" + fi.ID + ":" + fin.grant
		tag, e := db.Exec(ctx, `UPDATE river_job SET state='discarded', finalized_at=now(), attempt=max_attempts WHERE kind='inbox_deliver_scoped' AND args->>'eventKey'=$1`, event)
		must(t, e)
		if tag.RowsAffected() != 1 {
			t.Fatal("no original queued handoff for failure drill")
		}
		b6Ops(t, false, "check")
		b6Ops(t, false, "retry-notification", "--event", event, "--recipient", fin.UserID, "--binding", acad.grant, "--reason", "B6 test")
		b6Ops(t, true, "retry-notification", "--event", event, "--recipient", fin.UserID, "--binding", fin.grant, "--reason", "B6 isolated retry")
		launch(t, "worker", "notification worker started")
		eventually(t, "scoped worker fanout and current reminders", func() bool {
			var a, b, n int
			e := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE kind='opportunity.reminder' AND resource_id=$1 AND binding_id=$2),count(*) FILTER(WHERE kind='finance.intake' AND resource_id=$3 AND binding_id=$4),count(*) FILTER(WHERE kind='edu.ddl.near' AND resource_id=$5 AND binding_id=ANY($6::text[]::uuid[])) FROM inbox_notifications`, f.resource, learner.grant, fi.ID, fin.grant, saved.Delivery, []string{acad.grant, adv.grant, teacher.grant}).Scan(&a, &b, &n)
			must(t, e)
			return a == 1 && b == 1 && n == 3
		})
		b6Ops(t, true, "check")
		x := decodeB1[students.Application](t, learner.call(t, "POST", "/student/me/applications", students.ApplyInput{OpportunityID: f.resource}, nil, 201))
		saved.Application = x.ID
		for i, to := range []string{"interview", "interviewed", "offered"} {
			x = decodeB1[students.Application](t, learner.call(t, "POST", "/student/me/applications/"+saved.Application+"/transitions", students.Transition{ExpectedVersion: int64(i + 1), Stage: to, Note: "本人登记"}, nil, 200))
		}
		if len(x.History) != 4 || x.OpportunityID != f.resource {
			t.Fatal("application lost reviewed opportunity or history")
		}
	})
	step("12_record_and_archive_correlated_admission", func(t *testing.T) {
		dest := "本地验收院校"
		a := decodeB1[students.Admission](t, learner.call(t, "POST", "/student/me/outcome", students.OutcomeInput{Outcome: "admitted", Destination: &dest, ApplicationID: &saved.Application, Reason: "隔离验收结果"}, nil, 201))
		base := "/students/" + saved.Student + "/admissions"
		decision := students.DecisionInput{ExpectedVersion: a.Version, Reason: "B6 fixture archive"}
		acad.call(t, "POST", base+"/archive", decision, nil, 403)
		b5pGrant(t, db, saved.Student, acad, "archive")
		a = decodeB1[students.Admission](t, acad.call(t, "POST", base+"/archive", decision, nil, 200))
		if !a.Frozen || a.ApplicationID == nil || *a.ApplicationID != saved.Application {
			t.Fatal("result did not freeze under the correct subject")
		}
		history := decodeB1[students.Learning](t, acad.call(t, "GET", "/students/"+saved.Student+"/learning", nil, nil, 200))
		if len(history.Weekly) != 1 || history.Weekly[0].ID != weekly || len(history.Lessons) != 1 || history.Lessons[0].ID != lesson || len(history.Tickets) != 1 || history.Tickets[0].ID != ticket {
			t.Fatal("archived learning facts not retraceable")
		}
		learner.call(t, "PUT", "/student/me/education", students.EducationInput{School: dest, Grade: "2", Major: "论文"}, nil, 409)
	})
	raw, e := json.Marshal(saved)
	must(t, e)
	must(t, os.WriteFile(filepath.Join(os.Getenv("B0_BIN_DIR"), "recovery-fixture.json"), raw, 0600))
}

func TestRecoveredBackend(t *testing.T) {
	raw, e := os.ReadFile(filepath.Join(os.Getenv("B0_BIN_DIR"), "recovery-fixture.json"))
	must(t, e)
	var s recoveryProof
	must(t, json.Unmarshal(raw, &s))
	g := endpoint(t)
	acad, fin, learner := newBrowser(t, g), newBrowser(t, g), newBrowser(t, g)
	s.Academic.auth(t, acad)
	s.Finance.auth(t, fin)
	s.Learner.auth(t, learner)
	v := decodeB1[students.Results](t, acad.call(t, "GET", "/students/"+s.Student+"/admissions", nil, nil, 200))
	if v.Admission == nil || !v.Admission.Frozen || len(v.Applications) != 1 || v.Applications[0].ID != s.Application || v.Applications[0].OpportunityID != s.Opportunity {
		t.Fatal("restore lost archive or source attribution")
	}
	p := decodeB1[students.Dashboard](t, learner.call(t, "GET", "/student/me/dashboard", nil, nil, 200))
	if p.Profile.ID != s.Student || len(p.Tasks) != 1 || p.Tasks[0].ID != s.Delivery {
		t.Fatal("restored self-identity changed")
	}
	b := decodeB1[finance.StudentBook](t, fin.call(t, "GET", "/finance/ledgers/students/"+s.Student, nil, nil, 200))
	if len(b.Entries) != 1 || b.Entries[0].ID != s.Claim || len(b.Totals) != 1 {
		t.Fatal("restored ledger differs from signed chain")
	}
	b4Amount(t, b.Totals[0].Paid, "100")
	if string(fin.call(t, "GET", "/files/"+s.Original+"/access", nil, nil, 200).data) != originalText {
		t.Fatal("restored object bytes differ")
	}
	acad.call(t, "GET", "/files/"+s.Original+"/access", nil, nil, 404)
	db := b5cPool(t)
	var n int
	must(t, db.QueryRow(t.Context(), `SELECT count(*) FROM fin_payments p JOIN fin_allocations a ON p.id=a.payment_id JOIN fin_claims c ON c.id=a.claim_id JOIN acq_contracts co ON co.student_id=c.student_id WHERE p.id=$1 AND c.id=$2 AND co.id=$3`, s.Payment, s.Claim, s.Contract).Scan(&n))
	if n != 1 {
		t.Fatal("restored payment cannot be traced to its original student and contract")
	}
	var gates, public int
	must(t, db.QueryRow(t.Context(), `WITH f AS (SELECT proowner,proacl FROM pg_proc WHERE pronamespace='public'::regnamespace AND proname IN ('stu_bind_account','stu_authorize_admission','edu_publish_policy','edu_set_teacher_eligibility')) SELECT (SELECT count(*) FROM f),(SELECT count(*) FROM f,LATERAL aclexplode(coalesce(proacl,acldefault('f',proowner))) a WHERE a.grantee=0 AND a.privilege_type='EXECUTE')`).Scan(&gates, &public))
	if gates != 4 || public != 0 {
		t.Fatal("recovery dropped restricted procedure ACLs")
	}
}
