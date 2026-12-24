//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
)

func TestB4ImportedLessonReview(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(ctx)
	must(t, err)
	initial, password := nonce(t), nonce(t)
	owner := account{Identifier: "REVIEW-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: code, Identifier: owner.Identifier, Name: "导入管理员", Department: "ADMIN", DepartmentName: "总部", Password: initial}))
	var binding string
	must(t, db.QueryRow(ctx, `SELECT user_id,id FROM role_bindings`).Scan(&owner.UserID, &binding))
	g := endpoint(t)
	admin := newBrowser(t, g)
	admin.login(t, owner, initial, "")
	admin.call(t, "POST", "/me/password", map[string]string{"oldPassword": initial, "newPassword": password}, nil, 204)
	admin.login(t, owner, password, "")
	teacher := provision(t, g, "DESIGN", "teacher")
	reviewer := provision(t, g, "DESIGN", "finance")
	operator := provision(t, g, "DESIGN", "finance")
	foreign := provision(t, g, "OTHER", "finance")
	exec := func(sql string, args ...any) { t.Helper(); _, err := db.Exec(ctx, sql, args...); must(t, err) }
	write := func(action string, data map[string]string) {
		t.Helper()
		admin.call(t, "POST", "/system/admin/"+action, map[string]any{"data": data}, nil, 204)
	}
	exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'approved')`, teacher.grant)
	write("student", map[string]string{"department": "DESIGN", "name": "学员甲", "major": "STUDY"})
	var student, plan, delivery string
	must(t, db.QueryRow(ctx, `SELECT student_id,lead_id FROM edu_plans`).Scan(&student, &plan))
	write("assignment", map[string]string{"department": "DESIGN", "studentId": student, "planId": plan, "teacherId": teacher.grant, "kind": "paper", "content": "论文指导"})
	must(t, db.QueryRow(ctx, `SELECT id FROM edu_services`).Scan(&delivery))
	photo := func() string { t.Helper(); return studyPhoto(t, admin, teacher.dept, "lesson_evidence", student) }
	// Existing workbooks must be picked up without replay or a second ledger.
	add := func(ref, fee, image string) string {
		t.Helper()
		var id string
		must(t, db.QueryRow(ctx, `WITH progress AS (
 INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,40,$3,'active') RETURNING id
 ), lesson AS (
 INSERT INTO edu_lesson_facts(delivery_id,teacher_id,student_id,occurred_on,minutes,units,category,progress_id,proof_url,entry_category,entry_binding_id,entry_fee,attendance_file_id)
 SELECT $1,$2,$4,'2026-11-03',1,0.01666666,'paper',id,CASE WHEN $7<>'' THEN 'https://example.invalid/private-recording' END,'论文',$5,$6::text::numeric,nullif($7,'')::uuid FROM progress RETURNING id)
 INSERT INTO edu_lesson_imports(department_id,reference,digest,lesson_id) SELECT $8,$3,decode(repeat('ab',32),'hex'),id FROM lesson RETURNING lesson_id`, delivery, teacher.UserID, ref, student, binding, fee, image, teacher.dept).Scan(&id))
		return id
	}
	const route = "/finance/import-reviews"
	const amount = "22222222.22" // One minute at 1e9 per 45 minutes; truncated units give the wrong amount.
	missing := add("missing", amount, "")
	zero := add("zero", "0", "")
	free := add("free", "0", photo())
	image := photo()
	legacy := add("legacy", amount, image)
	mismatch := add("wrong", "10", photo())
	held := add("held", amount, photo())
	exec(`INSERT INTO batch_fee_holds(kind,source_id,department_id,external_key) VALUES('lesson',$1,$2,'historical')`, held, teacher.dept)
	list := func() map[string]finance.ImportReview {
		t.Helper()
		res := reviewer.call(t, "GET", route, nil, nil, 200)
		if bytes.Contains(res.data, []byte(image)) || bytes.Contains(res.data, []byte("private-recording")) {
			t.Fatal("pre-claim proof disclosure")
		}
		rows := map[string]finance.ImportReview{}
		for _, r := range decodeB1[finance.ImportReviews](t, res).Items {
			rows[r.ID] = r
		}
		return rows
	}
	teacher.call(t, "GET", route, nil, nil, 403)
	if len(decodeB1[finance.ImportReviews](t, foreign.call(t, "GET", route, nil, nil, 200)).Items) != 0 {
		t.Fatal("foreign finance obtained work items")
	}
	rows := list()
	if len(rows) != 4 || rows[missing].StudentName != "学员甲" || rows[missing].State != "blocked" || !slices.Equal(rows[missing].Blockers, []string{"payee", "policy"}) {
		t.Fatalf("unconfigured imports: %+v", rows)
	}
	queue := func(id string) string { return route + "/" + id + "/queue" }
	start := finance.ImportQueueInput{}
	foreign.call(t, "POST", queue(legacy), start, nil, 404)
	operator.call(t, "POST", queue(legacy), start, nil, 409)
	exec(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','approved')`, teacher.dept, teacher.UserID)
	exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
 VALUES($1,'lesson','paper','design','policy','approved','2026-11-03','2026-11-04','CNY',1000000000,2,'half_up',false,false,45)`, teacher.dept)
	rows = list()
	if !rows[legacy].CanQueue || rows[legacy].State != "ready" || !slices.Equal(rows[mismatch].Blockers, []string{"amount"}) || !slices.Equal(rows[held].Blockers, []string{"held"}) {
		t.Fatalf("wrong pricing gates: %+v", rows)
	}
	if r := rows[missing]; r.State != "ready" || !r.CanQueue || len(r.Blockers) != 0 || r.HasAttendance || r.HasProof || r.EntryCategory != "论文" {
		t.Fatalf("optional evidence blocked a priced lesson or fabricated attachments: %+v", r)
	}
	if !rows[legacy].HasAttendance || !rows[legacy].HasProof {
		t.Fatal("lost existing evidence availability")
	}
	for _, id := range []string{held, mismatch} {
		operator.call(t, "POST", queue(id), start, nil, 409)
	}
	if len(decodeB1[finance.Sources](t, teacher.call(t, "GET", "/teaching/me/claim-sources", nil, nil, 200)).Items) != 0 {
		t.Fatal("import exposed as teacher draft source")
	}
	draft := finance.ClaimInput{Kind: "lesson", Description: "duplicate", EvidenceID: b4File(t, teacher)}
	for _, id := range []string{legacy, zero, free, missing, mismatch} {
		draft.SourceID = id
		teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	}
	draft.SourceID, draft.EvidenceID = legacy, b4File(t, operator)
	operator.call(t, "POST", "/finance/claims", draft, nil, 409)
	reviewer.call(t, "GET", "/files/"+image+"/access", nil, nil, 404)
	attendance := photo()
	write("lessonAttendance", map[string]string{"lessonId": missing, "attendanceFileId": attendance})
	claims := decodeB1[finance.Claims](t, reviewer.call(t, "GET", "/finance/claims", nil, nil, 200)).Items
	if len(claims) != 1 || claims[0].SourceID != missing || claims[0].State != "pending" || !claims[0].CanReview || claims[0].EvidenceID != attendance {
		t.Fatalf("automatic pending claim: %+v", claims)
	}
	b4Amount(t, claims[0].Amount, amount)
	b4Amount(t, claims[0].Units, "0.02222222")
	reviewer.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 200)
	teacher.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
	settle := finance.SettlementInput{Month: "2026-11", PayeeID: teacher.UserID, Currency: "CNY", Direction: "out"}
	reviewer.call(t, "POST", "/finance/settlements", settle, nil, 409)
	path := "/finance/claims/" + claims[0].ID + "/reviews"
	reject := finance.ReviewInput{Revision: 1, Decision: "reject", Reason: "核对录屏"}
	teacher.addRole(t, g, "DESIGN", "finance").call(t, "POST", path, reject, nil, 403)
	reviewer.call(t, "POST", path, reject, nil, 200)
	if r := list()[missing]; r.State != "rejected" || r.Reason != reject.Reason || r.Revision != 1 {
		t.Fatalf("rejection lost: %+v", r)
	}
	operator.call(t, "POST", queue(missing), finance.ImportQueueInput{Revision: 1, Reason: "缺少财务修订凭证"}, nil, 422)
	revision := finance.ImportQueueInput{Revision: 1, Reason: "补录核对依据", EvidenceID: draft.EvidenceID}
	b4Race(t, operator, queue(missing), revision, revision, 200)
	verify := finance.ReviewInput{Revision: 2, Decision: "verify", Amount: "1", EvidenceID: b4File(t, reviewer)}
	operator.call(t, "POST", path, verify, nil, 403)
	reviewer.call(t, "POST", path, verify, nil, 409)
	verify.Amount = amount
	verified := decodeB1[finance.Claim](t, reviewer.call(t, "POST", path, verify, nil, 200))
	if verified.State != "verified" || len(verified.Reviews) != 2 || len(verified.Revisions) != 2 {
		t.Fatal("lost native claim history")
	}
	b4Amount(t, verified.Paid, "0")
	st := decodeB1[finance.Settlement](t, reviewer.call(t, "POST", "/finance/settlements", settle, nil, 201))
	b4Amount(t, st.Unpaid, amount)
	reviewer.call(t, "POST", "/finance/settlements/"+st.ID+"/payments", finance.PaymentInput{Key: nonce(t), Amount: amount, PaidOn: "2026-11-04", EvidenceID: b4File(t, reviewer)}, nil, 201)
	b4Race(t, operator, queue(legacy), start, start, 200)
	claims = decodeB1[finance.Claims](t, operator.call(t, "GET", "/finance/claims", nil, nil, 200)).Items
	if len(claims) != 2 {
		t.Fatal("duplicate or lost claim after retry")
	}
	for _, c := range claims {
		if c.SourceID == legacy && (c.CanReview || c.State != "pending") || c.SourceID == missing && c.State != "settled" {
			t.Fatal("queued or settled state violated")
		}
	}
	admin.call(t, "POST", "/system/admin/lessonCorrection", map[string]any{"data": map[string]any{
		"department": "DESIGN", "studentId": student, "planId": plan, "deliveryId": delivery, "teacherId": teacher.grant,
		"category": "论文", "content": "核对后课时", "occurredOn": "2026-11-03", "minutes": 1, "fee": amount,
		"originalId": mismatch,
	}}, nil, 204)
	var corrected bool
	must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_lesson_corrections r
 JOIN fin_claims c ON c.kind='lesson' AND c.source_id=r.replacement_id AND c.state='pending'
 JOIN fin_revisions v ON v.claim_id=c.id AND v.revision=1 AND v.evidence_id IS NULL AND v.import_submitter_id IS NOT NULL
 WHERE r.original_id=$1)`, mismatch).Scan(&corrected))
	if !corrected || len(list()) != 1 {
		t.Fatal("correction lost its import lineage or left the original fee open")
	}

	t.Run("independent review without lesson attachments", func(t *testing.T) {
		bare := add("bare", amount, "")
		res := operator.call(t, "POST", queue(bare), start, nil, 200)
		c := decodeB1[finance.Claim](t, res)
		if c.State != "pending" || c.CanReview || c.SourceID != bare || c.SettlementID != "" || c.Lesson == nil ||
			c.Lesson.HasProof || c.Lesson.HasAttendance || c.Lesson.EntryCategory != "论文" ||
			len(c.Revisions) != 1 || !c.Revisions[0].Imported || bytes.Contains(res.data, []byte(`"evidenceId"`)) {
			t.Fatalf("invalid attachment-free submission: %s", res.data)
		}
		b4Amount(t, c.Paid, "0")
		operator.call(t, "POST", queue(bare), start, nil, 409)
		reviewer.call(t, "POST", "/finance/settlements", settle, nil, 409)
		reviews := "/finance/claims/" + c.ID + "/reviews"
		in := finance.ReviewInput{Revision: 1, Decision: "verify", Amount: amount}
		reviewer.call(t, "POST", reviews, in, nil, 422)
		in.EvidenceID = b4File(t, operator)
		operator.call(t, "POST", reviews, in, nil, 403)
		reviewer.call(t, "POST", reviews, in, nil, 404)
		in.EvidenceID = b4File(t, reviewer)
		approved := decodeB1[finance.Claim](t, reviewer.call(t, "POST", reviews, in, nil, 200))
		if approved.State != "verified" || approved.EvidenceID != "" || len(approved.Reviews) != 1 || approved.Reviews[0].EvidenceID != in.EvidenceID {
			t.Fatal("review evidence was lost or used as the applicant's voucher")
		}
		b4Amount(t, approved.Paid, "0")
		bill := decodeB1[finance.Settlement](t, reviewer.call(t, "POST", "/finance/settlements", settle, nil, 201))
		if len(bill.Lines) != 1 || bill.Lines[0].ID != c.ID || bill.Lines[0].EvidenceID != "" {
			t.Fatal("settlement did not separate verified lessons from pending ones")
		}
		payments := "/finance/settlements/" + bill.ID + "/payments"
		key := nonce(t)
		reviewer.call(t, "POST", payments, map[string]string{"key": key, "amount": amount, "paidOn": "2026-11-04"}, nil, 422)
		reviewer.call(t, "POST", payments, finance.PaymentInput{Key: key, Amount: amount, PaidOn: "2026-11-04", EvidenceID: b4File(t, reviewer)}, nil, 201)
	})

	t.Run("manual source keeps entered category and approved pricing", func(t *testing.T) {
		// The self-review check above granted this user a second binding.
		teacher.browser = newBrowser(t, g)
		teacher.login(t, teacher.account, teacher.password, teacher.grant)
		exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
 VALUES($1,'lesson','other','design','other-policy','approved','2026-11-03','2026-11-04','CNY',100,2,'half_up',false,false,60)`, teacher.dept)
		admin.call(t, "POST", "/system/admin/lesson", map[string]any{"data": map[string]any{
			"department": "DESIGN", "studentId": student, "planId": plan, "deliveryId": delivery, "teacherId": teacher.grant,
			"category": "  面试实训  ", "content": "手工课次", "occurredOn": "2026-11-03", "minutes": 60,
		}}, nil, 204)
		sources := decodeB1[finance.Sources](t, teacher.call(t, "GET", "/teaching/me/claim-sources", nil, nil, 200)).Items
		if len(sources) != 1 || sources[0].Category != "other" || sources[0].Lesson == nil || sources[0].Lesson.EntryCategory != "面试实训" {
			t.Fatalf("missing manual source or wrong category: %+v", sources)
		}
		in := finance.ClaimInput{Kind: "lesson", SourceID: sources[0].ID, Description: "手工课次核对"}
		c := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", in, nil, 201))
		b4Amount(t, c.Amount, "100")
		claim := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/finance/claims/"+c.ID+"/submit", finance.RevisionInput{Revision: 1}, nil, 200))
		if claim.State != "pending" || claim.CanReview || claim.EvidenceID != "" || claim.Lesson == nil || claim.Lesson.EntryCategory != "面试实训" || claim.Lesson.HasProof || claim.Lesson.HasAttendance {
			t.Fatalf("manual entry not submitted without evidence: %+v", claim)
		}
		teacher.call(t, "POST", "/teaching/me/claims", in, nil, 409)
	})
}
