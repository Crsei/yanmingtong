//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
)

func b4File(t *testing.T, m member) string {
	t.Helper()
	in := docInput(m.dept, "")
	delete(in, "leadId")
	in["purpose"] = "finance_evidence"
	in["resourceId"] = m.UserID
	ticket := decodeB1[originalTicket](t, m.call(t, "POST", "/uploads", in, idKey(nonce(t)), 201))
	ticket.finish(t, m)
	return ticket.ID
}
func b4Amount(t *testing.T, got, want string) {
	t.Helper()
	a, ok := new(big.Rat).SetString(got)
	b, _ := new(big.Rat).SetString(want)
	if !ok || a.Cmp(b) != 0 {
		t.Fatalf("exact money %q, want %q", got, want)
	}
}
func b4Race(t *testing.T, m member, path string, left, right any, success int) {
	t.Helper()
	ch := make(chan int, 2)
	start := make(chan struct{})
	for _, in := range []any{left, right} {
		r := m.request(t, "POST", path, in, nil)
		go func() {
			<-start
			res, err := m.Do(r)
			if err != nil {
				ch <- 0
				return
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			ch <- res.StatusCode
		}()
	}
	close(start)
	a, b := <-ch, <-ch
	if !(a == success && b == 409 || b == success && a == 409) {
		t.Fatalf("race returned %d/%d", a, b)
	}
}
func TestB4Finance(t *testing.T) {
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "F" + strings.ToUpper(nonce(t)[:8])
	teacher := provision(t, g, code, "teacher")
	fin := provision(t, g, code, "finance")
	fin2 := provision(t, g, code, "finance")
	dir := provision(t, g, code, "director")
	seller := provision(t, g, code, "sales")
	foreign := provision(t, g, code+"X", "finance")
	exec := func(q string, args ...any) { t.Helper(); _, e := db.Exec(ctx, q, args...); must(t, e) }
	one := func(q string, args ...any) string {
		t.Helper()
		var v string
		must(t, db.QueryRow(ctx, q, args...).Scan(&v))
		return v
	}
	// B1 sign/fee source + live MinIO contract. All approvals below are scoped
	// exclusively to this test's freshly provisioned, synthetic department.
	publish(t, policyInput(teacher.dept, "sales", "fixture-v1", "2022-01-01", "0.01"), true)
	l := newLead(t, seller, "B4 fixture student", "fixture", teacher.UserID, "")
	delivery := one(`INSERT INTO acq_deliveries(lead_id,position,content,target,deadline,status,notes) VALUES($1,0,'fixture paper','fixture','2022-07-01','open','') RETURNING id`, l.ID)
	o := startOriginal(t, seller, l.ID)
	o.finish(t, seller)
	signed := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(l.ID), signCommand(l, o.ID), idKey(nonce(t)), 201))
	pg := one(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,40,'fixture progress','active') RETURNING id`, delivery, teacher.UserID)
	// June 16 local business date, not the UTC date of either timestamp. The
	// teacher's inflated 9.75 units must not bill more than 75 actual minutes.
	lesson := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,'2022-06-16','2022-06-15 16:30Z','2022-06-15 17:45Z',75,9.75,'paper',$4,'https://example.invalid/isolated') RETURNING id`, delivery, signed.StudentID, teacher.UserID, pg)
	teacherFile := b4File(t, teacher)
	financeFile := b4File(t, fin)
	draft := finance.ClaimInput{Kind: "lesson", SourceID: lesson, EvidenceID: teacherFile, Description: "recorded work"}
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	exec(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','isolated-fixture')`, teacher.dept, teacher.UserID)
	const policySQL = `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit) VALUES($1,$2,$3,'engineering',$7,'isolated-fixture',$8::date,$9::date,'CNY',nullif($4,'')::numeric,2,'half_up',$5,false,$6)`
	// A rate without an explicit conversion cannot be published or used.
	_, err := db.Exec(ctx, policySQL, teacher.dept, "lesson", "paper", "80.011", true, nil, "missing-conversion", "2022-01-01", "2023-01-01")
	var invalid *pgconn.PgError
	if !errors.As(err, &invalid) || invalid.Code != "23514" {
		t.Fatalf("missing conversion accepted or wrong error: %v", err)
	}
	exec(policySQL, teacher.dept, "lesson", "paper", "999", true, 15, "expired", "2022-01-01", "2022-06-16")
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	policy := func(kind, cat, rate string, partial bool) {
		t.Helper()
		exec(policySQL, teacher.dept, kind, cat, rate, partial, nil, "isolated-1", "2022-01-01", "2023-01-01")
	}
	exec(policySQL, teacher.dept, "lesson", "paper", "80.011", true, 60, "isolated-1", "2022-06-16", "2023-01-01")
	sources := decodeB1[finance.Sources](t, fin.call(t, "GET", "/finance/claim-sources", nil, nil, 200))
	var preview *finance.Lesson
	for _, src := range sources.Items {
		if src.ID == lesson {
			preview = src.Lesson
		}
	}
	if preview == nil || preview.Minutes != 75 || preview.TeacherName == "" || preview.StudentName == "" || preview.ProgressID != pg || preview.ProofURL != "" || preview.ProofFileID != "" {
		t.Fatal("finance source preview missing scoped lesson facts or disclosing pre-submission proof")
	}
	outside := decodeB1[finance.Sources](t, foreign.call(t, "GET", "/finance/claim-sources", nil, nil, 200))
	for _, src := range outside.Items {
		if src.ID == lesson || src.Lesson != nil && src.Lesson.ProgressID == pg {
			t.Fatal("lesson preview crossed department")
		}
	}
	draft.EvidenceID = financeFile
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 404)
	draft.EvidenceID = teacherFile
	draft.Units = "1.25000001"
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 422)
	draft.Units = ""
	c := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 201))
	if !c.CanSubmit || c.CanReview || c.CanResubmit {
		t.Fatal("teacher did not receive draft-only submission authority")
	}
	b4Amount(t, c.Amount, "100.01")
	b4Amount(t, c.Units, "1.25")
	if c.Lesson == nil || c.Lesson.Minutes != 75 {
		t.Fatal("immutable lesson details absent")
	}
	b4Amount(t, c.Lesson.RecordedUnits, "9.75")
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	path := "/finance/claims/" + c.ID
	teacher.call(t, "POST", path+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
	queue := decodeB1[finance.Claims](t, fin.call(t, "GET", "/finance/claims", nil, nil, 200))
	if len(queue.Items) != 1 || !queue.Items[0].CanReview || queue.Items[0].CanSubmit || queue.Items[0].CanResubmit {
		t.Fatal("independent finance binding did not receive review-only authority")
	}
	settle := finance.SettlementInput{Month: "2022-06", PayeeID: teacher.UserID, Currency: "CNY", Direction: "out"}
	fin.call(t, "POST", "/finance/settlements", settle, nil, 409)
	reject := finance.ReviewInput{Revision: 1, Decision: "reject"}
	fin.call(t, "POST", path+"/reviews", reject, nil, 422)
	reject.Reason = "recorded unit discrepancy"
	foreign.call(t, "POST", path+"/reviews", reject, nil, 404)
	rejected := decodeB1[finance.Claim](t, fin.call(t, "POST", path+"/reviews", reject, nil, 200))
	if rejected.CanResubmit || rejected.CanReview || rejected.CanSubmit {
		t.Fatal("reviewer received an applicant action")
	}
	returned := decodeB1[finance.Claims](t, teacher.call(t, "GET", "/teaching/me/statements", nil, nil, 200))
	if len(returned.Items) != 1 || !returned.Items[0].CanResubmit || returned.Items[0].CanReview || returned.Items[0].CanSubmit {
		t.Fatal("original applicant did not receive revision-only authority")
	}
	teacher.call(t, "POST", path+"/resubmit", finance.ResubmitInput{Revision: 1, Units: "2", EvidenceID: teacherFile, Description: "too much"}, nil, 422)
	teacher.call(t, "POST", path+"/resubmit", finance.ResubmitInput{Revision: 1, Units: "1", EvidenceID: teacherFile, Description: "corrected time"}, nil, 200)
	review := finance.ReviewInput{Revision: 2, Decision: "verify", Amount: "80.02", EvidenceID: financeFile}
	fin.call(t, "POST", path+"/reviews", review, nil, 409)
	review.Amount = "80.0100"
	b4Race(t, fin, path+"/reviews", review, review, 200)
	laterYear := settle
	laterYear.Month = "2023-06"
	fin.call(t, "POST", "/finance/settlements", laterYear, nil, 409)
	st := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", settle, nil, 201))
	if len(st.Lines) != 1 || len(st.Lines[0].Revisions) != 2 || len(st.Lines[0].Reviews) != 2 {
		t.Fatal("review/revision history lost")
	}
	b4Amount(t, st.Total, "80.01")
	payPath := "/finance/settlements/" + st.ID + "/payments"
	first := finance.PaymentInput{Key: nonce(t), Amount: "30.01", PaidOn: "2022-06-28", EvidenceID: b4File(t, fin)}
	p := decodeB1[finance.Payment](t, fin.call(t, "POST", payPath, first, nil, 201))
	if decodeB1[finance.Payment](t, fin.call(t, "POST", payPath, first, nil, 201)).ID != p.ID {
		t.Fatal("payment replay posted twice")
	}
	second := first
	second.Amount = "50.01"
	fin.call(t, "POST", payPath, second, nil, 409)
	second.Key = nonce(t)
	second.EvidenceID = b4File(t, fin)
	fin.call(t, "POST", payPath, second, nil, 409)
	second.Amount = "50"
	second.PaidOn = "2023-06-29"
	fin.call(t, "POST", payPath, second, nil, 409)
	second.PaidOn = "2022-07-01"
	fin.call(t, "POST", payPath, second, nil, 409)
	second.PaidOn = "2022-06-29"
	other := second
	other.Key = nonce(t)
	other.EvidenceID = b4File(t, fin)
	b4Race(t, fin, payPath, second, other, 201)
	teacher.call(t, "POST", path+"/resubmit", finance.ResubmitInput{Revision: 2, EvidenceID: teacherFile, Description: "alter paid"}, nil, 409)
	r := finance.ReceiptInput{Key: nonce(t), ReceivedOn: "2022-06-20", DueOn: "2022-07-15", AccountType: "public", Company: "fixture custody", Amount: "150.25", EvidenceID: b4File(t, fin)}
	rp := "/finance/contracts/" + signed.ContractID + "/receipts"
	receipt := decodeB1[finance.Receipt](t, fin.call(t, "POST", rp, r, nil, 201))
	b4Amount(t, receipt.Outstanding, "849.95")
	if decodeB1[finance.Receipt](t, fin.call(t, "POST", rp, r, nil, 201)).ID != receipt.ID {
		t.Fatal("duplicate receipt")
	}
	r.Key = nonce(t)
	r.Amount = "900"
	fin.call(t, "POST", rp, r, nil, 409)
	// Director may register only against an approved expense budget; its payee,
	// book and student come from the authorization, not the request.
	book := decodeB1[finance.Book](t, fin.call(t, "POST", "/finance/books", finance.BookInput{Name: "fixture book"}, nil, 201))
	budget := one(`INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,book_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail) VALUES($1,'expense','construction',$2,$3,$4,'out','2022-06-19','CNY',20,'fixture-invoice','isolated-fixture','fixture cost') RETURNING id`, fin.dept, teacher.UserID, signed.StudentID, book.ID)
	policy("expense", "construction", "", false)
	expense := finance.ExpenseInput{BudgetID: budget, Amount: "20.01", EvidenceID: b4File(t, dir), Description: "expense"}
	dir.call(t, "POST", "/finance/expenses", expense, nil, 409)
	expense.Amount = "19.10"
	ec := decodeB1[finance.Claim](t, dir.call(t, "POST", "/finance/expenses", expense, nil, 201))
	dir.call(t, "POST", "/finance/claims/"+ec.ID+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
	ev := finance.ReviewInput{Revision: 1, Decision: "verify", Amount: "19.1", EvidenceID: financeFile}
	dir.call(t, "POST", "/finance/claims/"+ec.ID+"/reviews", ev, nil, 403)
	fin.call(t, "POST", "/finance/claims/"+ec.ID+"/reviews", ev, nil, 200)
	es := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", settle, nil, 201))
	first.Amount = "1"
	first.EvidenceID = b4File(t, fin)
	fin.call(t, "POST", "/finance/settlements/"+es.ID+"/payments", first, nil, 409)
	// Sourcing the existing fee imports only the B1 line, not a new commission.
	policy("frontend", "sales", "", true)
	fee := one(`SELECT id FROM acq_fee_sources WHERE contract_id=$1`, signed.ContractID)
	fin.call(t, "POST", "/finance/claims", finance.ClaimInput{Kind: "frontend", SourceID: fee, Description: "missing commission voucher"}, nil, 422)
	fc := decodeB1[finance.Claim](t, fin.call(t, "POST", "/finance/claims", finance.ClaimInput{Kind: "frontend", SourceID: fee, EvidenceID: financeFile, Description: "B1 commission"}, nil, 201))
	// Direct inserts must keep the same guard, even outside the HTTP command.
	_, err = db.Exec(ctx, `INSERT INTO fin_revisions(claim_id,revision,units,amount,description)
 VALUES($1,2,1,1,'missing commission voucher')`, fc.ID)
	if !errors.As(err, &invalid) || invalid.Code != "23514" {
		t.Fatalf("commission revision without evidence accepted or wrong error: %v", err)
	}
	submitted := decodeB1[finance.Claim](t, fin.call(t, "POST", "/finance/claims/"+fc.ID+"/submit", finance.RevisionInput{Revision: 1}, nil, 200))
	if submitted.CanReview || submitted.CanSubmit || submitted.CanResubmit {
		t.Fatal("finance creator received an action on its own pending claim")
	}
	ev.Amount = fc.Amount
	fin.call(t, "POST", "/finance/claims/"+fc.ID+"/reviews", ev, nil, 403)
	ev.EvidenceID = b4File(t, fin2)
	fin2.call(t, "POST", "/finance/claims/"+fc.ID+"/reviews", ev, nil, 200)
	settle.PayeeID = seller.UserID
	fs := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", settle, nil, 201))
	first.Amount = fc.Amount
	fin.call(t, "POST", "/finance/settlements/"+fs.ID+"/payments", first, nil, 201)
	b4Amount(t, one(`SELECT paid::text FROM acq_fee_balances WHERE id=$1`, fee), "10")
	sl := decodeB1[finance.StudentBook](t, fin.call(t, "GET", "/finance/ledgers/students/"+signed.StudentID+"?year=2022", nil, nil, 200))
	if len(sl.Totals) != 1 || len(sl.Entries) != 3 {
		t.Fatalf("cost fact grain %d/%d", len(sl.Totals), len(sl.Entries))
	}
	b4Amount(t, sl.Totals[0].Accrued, "109.11")
	b4Amount(t, sl.Totals[0].Paid, "90.01")
	b4Amount(t, one(`SELECT accrued::text FROM fin_student_totals WHERE student_id=$1`, signed.StudentID), "109.11")
	foreign.call(t, "GET", "/finance/ledgers/students/"+signed.StudentID, nil, nil, 404)
	teacher.call(t, "GET", "/finance/ledgers/students/"+signed.StudentID, nil, nil, 403)
	dl := decodeB1[finance.DepartmentBook](t, fin.call(t, "GET", "/finance/ledgers/departments/"+fin.dept+"?month=2022-06", nil, nil, 200))
	b4Amount(t, dl.Totals[0].Accrued, "109.11")
	tl := decodeB1[finance.TeacherBook](t, fin.call(t, "GET", "/finance/ledgers/teachers/"+teacher.UserID, nil, nil, 200))
	b4Amount(t, tl.Months[0].Paid, "80.01")
	mg := decodeB1[finance.Performance](t, dir.call(t, "GET", "/management/performance?year=2022", nil, nil, 200))
	b4Amount(t, mg.Currencies[0].Received, "150.25")
	b4Amount(t, mg.Currencies[0].CashBalance, "60.24")
	for _, dim := range []string{"departmentId=" + foreign.dept, "teacherId=" + foreign.UserID, "advisorId=" + foreign.UserID, "majorId=" + foreign.dept, "cohort=absent", "classType=absent"} {
		v := decodeB1[finance.Performance](t, dir.call(t, "GET", "/management/performance?"+dim, nil, nil, 200))
		if v.Students != 0 || len(v.Currencies) != 0 || len(v.Entries) != 0 {
			t.Fatalf("filter ignored: %s", dim)
		}
	}
	own := decodeB1[finance.Claims](t, teacher.call(t, "GET", "/teaching/me/statements?month=2022-06", nil, nil, 200))
	for _, row := range own.Items {
		if row.PayeeID != teacher.UserID || row.SourceID == fee {
			t.Fatal("teacher statement disclosed another payee")
		}
	}
	dir.call(t, "GET", "/management/service-quality", nil, nil, 409)
	exec(`INSERT INTO edu_policies(department_id,version,approval,timezone,near_days,overdue_on_ddl,open_statuses,completed_statuses,week_start_iso,denominator,due_service_statuses,zero_sample,published_at) VALUES($1,1,'isolated-fixture','UTC',3,false,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null','2022-01-01T00:00:00Z')`, teacher.dept)
	quality := decodeB1[finance.Quality](t, dir.call(t, "GET", "/management/service-quality?month=2022-06", nil, nil, 200))
	if quality.Students != 1 || quality.FollowupEligible != 1 || quality.LessonMinutes != 75 || quality.AverageProgress != "0.00" && quality.AverageProgress != "0" {
		t.Fatalf("quality metrics: %+v", quality)
	}
	people := decodeB1[finance.People](t, dir.call(t, "GET", "/management/personnel?teacherId="+teacher.UserID, nil, nil, 200))
	if len(people.Items) != 1 || people.Items[0].UserID != teacher.UserID {
		t.Fatal("personnel attribution")
	}

	// A later refund and its source remain visible independently. No earlier
	// settlement or B1 payment history is rewritten, even when the cost shrinks.
	policy("correction", "refund", "", true)
	budget = one(`INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,original_claim_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail) VALUES($1,'correction','refund',$2,$3,$4,'in','2022-07-02','CNY',5.25,'fixture-refund','isolated-fixture','actual return') RETURNING id`, fin.dept, teacher.UserID, signed.StudentID, c.ID)
	adjust := decodeB1[finance.Claim](t, fin.call(t, "POST", "/finance/claims", finance.ClaimInput{Kind: "correction", SourceID: budget, EvidenceID: financeFile, Description: "returned excess"}, nil, 201))
	ap := "/finance/claims/" + adjust.ID
	fin.call(t, "POST", ap+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
	ev.Amount = "5.25"
	fin2.call(t, "POST", ap+"/reviews", ev, nil, 200)
	settle.PayeeID = teacher.UserID
	settle.Direction = "in"
	settle.Month = "2022-07"
	rst := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", settle, nil, 201))
	rpay := finance.PaymentInput{Key: nonce(t), Amount: "5.25", PaidOn: "2022-07-04", EvidenceID: b4File(t, fin)}
	fin.call(t, "POST", "/finance/settlements/"+rst.ID+"/payments", rpay, nil, 201)
	b4Amount(t, one(`SELECT paid::text FROM fin_student_totals WHERE student_id=$1`, signed.StudentID), "84.76")
	b4Amount(t, one(`SELECT paid::text FROM fin_fact_balances WHERE id=$1`, c.ID), "80.01")
	// The next year's first local day does not match last year's policy,
	// even when the UTC teaching timestamps belong to December. Overlapping
	// approved conversions fail closed instead of picking either unit length.
	january := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,'2023-01-01','2022-12-31 16:10Z','2022-12-31 17:10Z',60,0.5,'paper',$4,'https://example.invalid/isolated') RETURNING id`, delivery, signed.StudentID, teacher.UserID, pg)
	draft.SourceID = january
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	exec(policySQL, teacher.dept, "lesson", "paper", "100", true, 60, "new-year", "2023-01-01", "2024-01-01")
	exec(policySQL, teacher.dept, "lesson", "paper", "100", true, 45, "ambiguous", "2023-01-01", "2023-02-01")
	teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 409)
	february := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,'2023-02-01','2023-02-01 10:00Z','2023-02-01 11:00Z',60,0.5,'paper',$4,'https://example.invalid/isolated') RETURNING id`, delivery, signed.StudentID, teacher.UserID, pg)
	draft.SourceID = february
	small := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", draft, nil, 201))
	b4Amount(t, small.Units, "0.5")
	b4Amount(t, small.Amount, "50")
}

func TestB4DividendSubjects(t *testing.T) {
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "D" + strings.ToUpper(nonce(t)[:8])
	a := provision(t, g, code, "academic")
	b := provision(t, g, code, "sales")
	eng := provision(t, g, code, "director")
	arts := provision(t, g, code+"B", "finance")
	denied := provision(t, g, code, "finance")
	denied.call(t, "GET", "/finance/dividends", nil, nil, 403)
	if decodeB1[bool](t, denied.call(t, "GET", "/me/dividend-access", nil, nil, 200)) {
		t.Fatal("finance role was treated as a named subject")
	}
	users := []member{a, b, eng, arts}
	for i, slot := range []string{"all_1", "all_2", "engineering", "humanities"} {
		m := users[i]
		var d any
		if i >= 2 {
			d = m.dept
		}
		_, e := db.Exec(ctx, `INSERT INTO fin_dividend_grants(slot,user_id,department_id,approval_ref) VALUES($1,$2,$3,'isolated-slot-test')`, slot, m.UserID, d)
		must(t, e)
		t.Cleanup(func() {
			_, e := db.Exec(context.Background(), `DELETE FROM fin_dividend_grants WHERE user_id=$1`, m.UserID)
			if e != nil {
				t.Errorf("remove fixture grant: %v", e)
			}
		})
	}
	var artID string
	for i, m := range []member{eng, arts} {
		must(t, db.QueryRow(ctx, `INSERT INTO fin_dividends(department_id,currency,amount,evidence_ref,approval_ref) VALUES($1,'CNY',$2,'fixture-archive','isolated-slot-test') RETURNING id`, m.dept, 11+i).Scan(&artID))
	}
	for _, m := range users {
		if !decodeB1[bool](t, m.call(t, "GET", "/me/dividend-access", nil, nil, 200)) {
			t.Fatal("named subject cannot discover its own register")
		}
		r := decodeB1[finance.Dividends](t, m.call(t, "GET", "/finance/dividends?departmentId="+arts.dept, nil, nil, 200))
		if m.UserID == eng.UserID {
			if len(r.Items) != 0 || len(r.Totals) != 0 {
				t.Fatal("cross-department dividend disclosure")
			}
			continue
		}
		if len(r.Items) != 1 || r.Items[0].ID != artID {
			t.Fatal("named authorization scope incorrect")
		}
		b4Amount(t, r.Totals[0].Amount, "12")
	}
	_, e = db.Exec(ctx, `INSERT INTO fin_dividends(department_id,currency,amount,evidence_ref,approval_ref,settled_on)
 VALUES($1,'CNY',10.125,'fixture-paid','isolated-slot-test',CURRENT_DATE),($1,'USD',5,'fixture-other','isolated-slot-test',NULL)`, arts.dept)
	must(t, e)
	reg := decodeB1[finance.Dividends](t, arts.call(t, "GET", "/finance/dividends?limit=1", nil, nil, 200))
	if len(reg.Departments) != 1 || reg.Departments[0].ID != arts.dept || len(reg.Items) != 1 || reg.Items[0].EvidenceRef != "" || len(reg.Totals) != 2 || reg.Totals[0].Count != 2 {
		t.Fatal("register must limit departments and evidence, but not paginate totals or mix currencies")
	}
	b4Amount(t, reg.Totals[0].Settled, "10.125")
	b4Amount(t, reg.Totals[0].Unsettled, "12")
	paid := decodeB1[finance.Dividends](t, arts.call(t, "GET", "/finance/dividends?settled=true", nil, nil, 200))
	if len(paid.Items) != 1 || paid.Items[0].SettledOn == "" || len(paid.Totals) != 1 {
		t.Fatal("settlement status filter ignored")
	}
	unpaid := decodeB1[finance.Dividends](t, arts.call(t, "GET", "/finance/dividends?settled=false", nil, nil, 200))
	if len(unpaid.Items) != 2 || len(unpaid.Totals) != 2 || unpaid.Items[0].SettledOn != "" || unpaid.Items[1].SettledOn != "" {
		t.Fatal("unsettled scope or currency separation ignored")
	}
	arts.call(t, "GET", "/finance/dividends?settled=unknown", nil, nil, 422)
	arts.call(t, "GET", "/finance/dividends?settled=true&settled=false", nil, nil, 422)
	eng.call(t, "GET", "/finance/dividends/"+artID, nil, nil, 404)
	denied.call(t, "GET", "/finance/dividends/"+artID, nil, nil, 403)
	detail := decodeB1[finance.Dividend](t, arts.call(t, "GET", "/finance/dividends/"+artID, nil, nil, 200))
	if detail.EvidenceRef != "fixture-archive" || detail.DepartmentName != reg.Departments[0].Name {
		t.Fatal("authorized detail missing proof or department name")
	}
	for _, p := range []string{"/management/performance", "/finance/ledgers/departments/" + denied.dept} {
		r := denied.call(t, "GET", p, nil, nil, 200)
		for _, marker := range [][]byte{[]byte("fixture-archive"), []byte("dividend"), []byte(artID)} {
			if bytes.Contains(r.data, marker) {
				t.Fatal("dividend information leaked through ordinary finances")
			}
		}
	}
}
