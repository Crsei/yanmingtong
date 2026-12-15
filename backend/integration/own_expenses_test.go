//go:build integration

package integration_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/finance"
)

func TestB4DirectorOwnExpenseRecovery(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "OE" + strings.ToUpper(nonce(t)[:8])
	owner := provision(t, g, code, "director")
	peer := provision(t, g, code, "director")
	fin := provision(t, g, code, "finance")
	foreign := owner.addRole(t, g, code+"X", "director")
	var binding string
	must(t, db.QueryRow(ctx, `INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,'director') RETURNING id`, owner.UserID, owner.dept).Scan(&binding))
	b := newBrowser(t, g)
	b.login(t, owner.account, owner.password, binding)
	otherBinding := member{b, owner.account, owner.password, owner.dept, binding}
	_, err = db.Exec(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'vendor','fixture')`, owner.dept, peer.UserID)
	must(t, err)
	book := decodeB1[finance.Book](t, fin.call(t, "POST", "/finance/books", finance.BookInput{Name: "own expense fixture"}, nil, 201))
	_, err = db.Exec(ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,digits,rounding,allow_partial,allow_cross_month) VALUES($1,'expense','own-fixture','engineering','own-fixture','fixture','2022-01-01','2030-01-01','CNY',2,'half_up',false,false)`, owner.dept)
	must(t, err)
	var budget string
	must(t, db.QueryRow(ctx, `INSERT INTO fin_budgets(department_id,kind,category,payee_id,book_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail) VALUES($1,'expense','own-fixture',$2,$3,'out','2022-06-19','CNY',20,'own-fixture','fixture','isolated') RETURNING id`, owner.dept, peer.UserID, book.ID).Scan(&budget))
	in := finance.ExpenseInput{BudgetID: budget, Amount: "19", EvidenceID: b4File(t, owner), Description: "original"}
	c := decodeB1[finance.Claim](t, owner.call(t, "POST", "/finance/expenses", in, nil, 201))
	path := "/finance/claims/" + c.ID
	read := func(m member) []finance.Claim {
		return decodeB1[finance.Claims](t, m.call(t, "GET", "/finance/expenses/mine", nil, nil, 200)).Items
	}
	if items := read(owner); len(items) != 1 || items[0].ID != c.ID || !items[0].CanSubmit || items[0].CanReview {
		t.Fatal("owner draft missing or unauthorized action")
	}
	for _, m := range []member{peer, otherBinding, foreign} {
		if len(read(m)) != 0 {
			t.Fatal("expense leaked across user, binding or department")
		}
		m.call(t, "POST", path+"/submit", finance.RevisionInput{Revision: 1}, nil, 404)
	}
	fin.call(t, "GET", "/finance/expenses/mine", nil, nil, 403)
	owner.call(t, "GET", "/finance/claims", nil, nil, 403)
	owner.call(t, "POST", "/finance/expenses", in, nil, 409)
	owner.call(t, "POST", path+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
	owner.call(t, "POST", path+"/reviews", finance.ReviewInput{Revision: 1, Decision: "reject", Reason: "no"}, nil, 403)
	fin.call(t, "POST", path+"/reviews", finance.ReviewInput{Revision: 1, Decision: "reject", Reason: "add receipt"}, nil, 200)
	items := read(owner)
	if len(items) != 1 || !items[0].CanResubmit || len(items[0].Reviews) != 1 || items[0].Reviews[0].Reason != "add receipt" {
		t.Fatal("rejected expense not recoverable")
	}
	otherBinding.call(t, "POST", path+"/resubmit", finance.ResubmitInput{Revision: 1, EvidenceID: in.EvidenceID, Description: "forbidden"}, nil, 404)
	c = decodeB1[finance.Claim](t, owner.call(t, "POST", path+"/resubmit", finance.ResubmitInput{Revision: items[0].Revision, EvidenceID: b4File(t, owner), Description: "corrected"}, nil, 200))
	if c.State != "pending" || c.Revision != 2 {
		t.Fatal("resubmission did not advance")
	}
	reviewerEvidence := b4File(t, fin)
	fin.call(t, "POST", path+"/reviews", finance.ReviewInput{Revision: 2, Decision: "verify", Amount: "19", EvidenceID: reviewerEvidence}, nil, 200)
	raw := owner.call(t, "GET", "/finance/expenses/mine", nil, nil, 200)
	if strings.Contains(string(raw.data), reviewerEvidence) {
		t.Fatal("independent finance evidence leaked")
	}
}
