//go:build integration

package integration_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/teaching"
)

func TestB4LessonRateApprovalAndQuote(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	code := "LR" + strings.ToUpper(nonce(t)[:8])
	g := endpoint(t)
	teacher := provision(t, g, code, "teacher")
	another := provision(t, g, code, "teacher")
	proposer := provision(t, g, code, "finance")
	director := provision(t, g, code, "director")
	reviewer := provision(t, g, code, "finance")
	foreign := provision(t, g, code+"X", "finance")
	seller := provision(t, g, code, "sales")
	quote := func(user, category, date string, minutes int) finance.LessonQuote {
		t.Helper()
		tx, e := db.Begin(ctx)
		must(t, e)
		defer tx.Rollback(context.Background())
		q, e := finance.QuoteLesson(ctx, tx, teacher.dept, user, category, date, minutes)
		must(t, e)
		return q
	}
	missing := quote(teacher.UserID, "paper", "2026-06-01", 1)
	b4Amount(t, missing.Units, "0.01666666")
	if missing.Rate != "" || missing.Amount != "" || missing.Message == "" {
		t.Fatal("missing configuration must preserve a readable non-blocking quote")
	}
	// A teacher can register before an approved rate or payee exists.
	publish(t, policyInput(teacher.dept, "sales", "lesson-rate-fixture", "2022-01-01", "0.01"), true)
	lead := newLead(t, seller, "Lesson rate student", "fixture", teacher.UserID, "")
	var major string
	must(t, db.QueryRow(ctx, `SELECT major_id FROM role_bindings WHERE id=$1`, teacher.grant).Scan(&major))
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version,
		ServiceProfile:  acquisition.ServiceProfile{MajorID: major},
		DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{
			Content: "paper", Target: "fixture", Deadline: "2026-12-01", Status: "open",
		}}},
	}, nil, 200))
	delivery := plan.DeliveryItems[0].ID
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201)
	_, err = db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,'paper',true,'verified course')`, teacher.grant)
	must(t, err)
	_, err = db.Exec(ctx, `UPDATE edu_services SET kind='paper',teacher_binding_id=$2,version=version+1 WHERE id=$1`, delivery, teacher.grant)
	must(t, err)
	attendance := studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", delivery)
	lesson := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", "/teaching/tasks/"+delivery+"/lessons", teaching.LessonInput{
		OccurredOn: "2026-08-01", Minutes: 1, ActualHours: "1.25", ProofPassword: "recording-code", Category: "论文", Content: "completed work", ProofURL: "https://example.invalid/lesson-proof",
		AttendanceFileID: attendance, Remark: "请独立核对参会截图"}, nil, 201)).ID
	passwordPath := "/teaching/lessons/" + lesson + "/proof-password"
	if decodeB1[string](t, teacher.call(t, "GET", passwordPath, nil, nil, 200)) != "recording-code" {
		t.Fatal("recording password was not preserved")
	}
	another.call(t, "GET", passwordPath, nil, nil, 404)
	reviewer.call(t, "GET", passwordPath, nil, nil, 404)
	director.call(t, "GET", passwordPath, nil, nil, 403)
	claimInput := finance.ClaimInput{Kind: "lesson", SourceID: lesson, EvidenceID: b4File(t, teacher), Description: "manual hours submission"}
	teacher.call(t, "POST", "/teaching/me/claims", claimInput, nil, 409)
	_, err = db.Exec(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','lesson rate fixture'),($1,$3,'teacher','lesson rate fixture')`, teacher.dept, teacher.UserID, another.UserID)
	must(t, err)
	var policy string
	must(t, db.QueryRow(ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
 VALUES($1,'lesson','paper','engineering','lesson-rates','lesson rate fixture','2026-01-01','2027-01-01','CNY',90,2,'half_up',true,true,45) RETURNING id`, teacher.dept).Scan(&policy))
	base := quote(teacher.UserID, "paper", "2026-06-01", 1)
	b4Amount(t, base.Amount, "2")
	b4Amount(t, base.Units, "0.02222222")
	if base.MinutesPerUnit != 45 {
		t.Fatal("department lesson conversion was not applied")
	}
	options := decodeB1[finance.LessonRateOptions](t, proposer.call(t, "GET", "/finance/lesson-rate-options", nil, nil, 200))
	if len(options.Policies) != 1 || len(options.Teachers) != 2 {
		t.Fatal("rate configuration is not scoped to approved department authorities")
	}
	input := finance.LessonRateInput{TeacherID: teacher.UserID, PolicyID: policy, Version: "personal-1", ValidFrom: "2026-06-01", ValidUntil: "2026-07-01", Rate: "1000000000", ApprovalRef: "approved teaching agreement fixture"}
	teacher.call(t, "POST", "/finance/lesson-rates", input, nil, 403)
	rate := decodeB1[finance.LessonRate](t, proposer.call(t, "POST", "/finance/lesson-rates", input, nil, 201))
	if rate.CanReview || rate.State != "pending" {
		t.Fatal("a proposer cannot activate their own rate")
	}
	b4Amount(t, quote(teacher.UserID, "paper", "2026-06-01", 1).Amount, "2")
	path := "/finance/lesson-rates/" + rate.ID + "/reviews"
	review := finance.LessonRateReviewInput{Decision: "approve", Reason: "agreement and date interval independently verified"}
	proposer.call(t, "POST", path, review, nil, 403)
	director.call(t, "POST", path, review, nil, 403)
	directorRates := decodeB1[finance.LessonRates](t, director.call(t, "GET", "/finance/lesson-rates", nil, nil, 200))
	if len(directorRates.Items) != 1 || directorRates.Items[0].CanReview {
		t.Fatal("director should see rates without independent review permission")
	}
	foreign.call(t, "POST", path, review, nil, 404)
	approved := decodeB1[finance.LessonRate](t, reviewer.call(t, "POST", path, review, nil, 200))
	if approved.State != "approve" || approved.CanReview {
		t.Fatal("approved rate must be immutable and no longer reviewable")
	}
	reviewer.call(t, "POST", path, review, nil, 409)
	// Monetary rounding must use the exact minute ratio, not 0.02222222 units.
	b4Amount(t, quote(teacher.UserID, "paper", "2026-06-01", 1).Amount, "22222222.22")
	b4Amount(t, quote(teacher.UserID, "paper", "2026-05-31", 1).Amount, "2")
	b4Amount(t, quote(teacher.UserID, "paper", "2026-07-01", 1).Amount, "2")
	b4Amount(t, quote(another.UserID, "paper", "2026-06-01", 1).Amount, "2")
	wrongCategory := quote(teacher.UserID, "gpa", "2026-06-01", 1)
	if wrongCategory.Rate != "" || wrongCategory.Message == "" {
		t.Fatal("personal rate leaked to another financial category")
	}
	input.Version = "overlap"
	overlap := decodeB1[finance.LessonRate](t, proposer.call(t, "POST", "/finance/lesson-rates", input, nil, 201))
	reviewer.call(t, "POST", "/finance/lesson-rates/"+overlap.ID+"/reviews", review, nil, 409)
	input.Version = "outside-policy"
	input.ValidUntil = "2027-01-02"
	proposer.call(t, "POST", "/finance/lesson-rates", input, nil, 409)
	tx, err := db.Begin(ctx)
	must(t, err)
	_, err = tx.Exec(ctx, `UPDATE fin_lesson_rates SET rate=1 WHERE id=$1`, rate.ID)
	_ = tx.Rollback(ctx)
	if err == nil {
		t.Fatal("an approved personal rate was mutable")
	}
	// The new rate applies until the claim locks its calculation.
	c := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", claimInput, nil, 201))
	b4Amount(t, c.Units, "1.25")
	b4Amount(t, c.Amount, "150")
	b4Amount(t, c.UnitRate, "120")
	reviewer.call(t, "GET", passwordPath, nil, nil, 404)
	if c.Lesson == nil || c.Lesson.AttendanceFileID != "" || c.Lesson.TeacherNote != "" || c.Lesson.EntryCategory != "" {
		t.Fatal("draft disclosed submitted-only teacher evidence")
	}
	input.Version = "changes-existing-claim"
	input.ValidFrom = "2026-08-01"
	input.ValidUntil = "2026-09-01"
	input.Rate = "180"
	conflicting := decodeB1[finance.LessonRate](t, proposer.call(t, "POST", "/finance/lesson-rates", input, nil, 201))
	conflict := decodeB1[struct {
		Code string `json:"code"`
	}](t, reviewer.call(t, "POST", "/finance/lesson-rates/"+conflicting.ID+"/reviews", review, nil, 409))
	if conflict.Code != "lesson_rate_claim_conflict" {
		t.Fatal("rate approval did not explain the existing claim conflict")
	}
	submitted := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/finance/claims/"+c.ID+"/submit", finance.RevisionInput{Revision: 1}, nil, 200))
	b4Amount(t, submitted.Amount, "150")
	if decodeB1[string](t, reviewer.call(t, "GET", passwordPath, nil, nil, 200)) != "recording-code" {
		t.Fatal("reviewer could not retrieve recording password")
	}
	foreign.call(t, "GET", passwordPath, nil, nil, 404)
	if submitted.Lesson == nil || submitted.Lesson.AttendanceFileID != attendance || submitted.Lesson.TeacherNote != "请独立核对参会截图" || submitted.Lesson.EntryCategory != "论文" {
		t.Fatal("submitted lesson did not expose the original form facts to its authorized claimant")
	}
	queue := decodeB1[finance.Claims](t, reviewer.call(t, "GET", "/finance/claims", nil, nil, 200))
	if len(queue.Items) != 1 || queue.Items[0].Lesson == nil || !queue.Items[0].Lesson.HasProofPassword || queue.Items[0].Lesson.AttendanceFileID != attendance || queue.Items[0].Lesson.TeacherNote != "请独立核对参会截图" {
		t.Fatal("independent finance reviewer cannot inspect the submitted teacher form")
	}
	outside := decodeB1[finance.Claims](t, foreign.call(t, "GET", "/finance/claims", nil, nil, 200))
	if len(outside.Items) != 0 {
		t.Fatal("submitted teacher form leaked to another department")
	}
	t.Run("separate hourly prices for courses under other", func(t *testing.T) {
		var other string
		must(t, db.QueryRow(ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
   VALUES($1,'lesson','other','engineering','other-rates','lesson rate fixture','2026-01-01','2027-01-01','CNY',80,2,'half_up',true,true,60) RETURNING id`, teacher.dept).Scan(&other))
		for label, price := range map[string]string{"英语课": "160", "试听课": "120"} {
			req := finance.LessonRateInput{TeacherID: teacher.UserID, PolicyID: other, CourseLabel: label, Version: "personal-" + label, Rate: price, ValidFrom: "2026-06-01", ValidUntil: "2026-07-01", ApprovalRef: "agreement"}
			proposal := decodeB1[finance.LessonRate](t, director.call(t, "POST", "/finance/lesson-rates", req, nil, 201))
			if proposal.CourseLabel != label {
				t.Fatal("missing course label")
			}
			reviewer.call(t, "POST", "/finance/lesson-rates/"+proposal.ID+"/reviews", review, nil, 200)
		}
		for label, amount := range map[string]string{"英语课": "240", "试听课": "180", "讲座课": "120"} {
			tx, e := db.Begin(ctx)
			must(t, e)
			q, e := finance.QuoteLessonHours(ctx, tx, teacher.dept, teacher.UserID, "other", "2026-06-01", "1.5", label)
			_ = tx.Rollback(ctx)
			must(t, e)
			b4Amount(t, q.Amount, amount)
		}
		b4Amount(t, quote(teacher.UserID, "other", "2026-06-01", 60).Amount, "80")
	})
	t.Run("teacher submits first version with attendance only", func(t *testing.T) {
		record := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", "/teaching/tasks/"+delivery+"/lessons", teaching.LessonInput{
			OccurredOn: "2026-10-02", Minutes: 45, ActualHours: "0.75", AttendanceFileID: studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", delivery), Category: "论文", Content: "现场授课"}, nil, 201))
		input := finance.ClaimInput{Kind: "lesson", SourceID: record.ID, Description: "现场授课"}
		draft := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", input, nil, 201))
		if !draft.CanSubmit || draft.Lesson == nil || !draft.Lesson.HasAttendance || draft.Lesson.HasProof || draft.EvidenceID != "" {
			t.Fatalf("unavailable attachment in teacher draft: %+v", draft)
		}
		b4Amount(t, draft.Amount, "90")
		path := "/finance/claims/" + draft.ID
		teacher.call(t, "POST", path+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
		pending := decodeB1[finance.Claims](t, reviewer.call(t, "GET", "/finance/claims?month=2026-10", nil, nil, 200)).Items
		if len(pending) != 1 || pending[0].ID != draft.ID || !pending[0].CanReview || pending[0].State != "pending" ||
			len(pending[0].Revisions) != 1 || pending[0].Revisions[0].Imported || pending[0].Revisions[0].EvidenceID != "" {
			t.Fatalf("missing attachment-free teacher claim in independent review: %+v", pending)
		}
		reviewer.call(t, "POST", path+"/reviews", finance.ReviewInput{Revision: 1, Decision: "reject", Reason: "需另附核对依据"}, nil, 200)
		teacher.call(t, "POST", path+"/resubmit", map[string]any{"revision": 1, "description": "缺少修订凭证"}, nil, 422)
		revised := decodeB1[finance.Claim](t, teacher.call(t, "POST", path+"/resubmit", finance.ResubmitInput{
			Revision: 1, Description: "补充核对依据", EvidenceID: b4File(t, teacher)}, nil, 200))
		if len(revised.Revisions) != 2 || revised.Revisions[0].EvidenceID != "" || revised.Revisions[1].EvidenceID == "" || revised.State != "pending" {
			t.Fatal("revision replaced original evidence history or bypassed approval")
		}
	})
}
