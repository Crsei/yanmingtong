//go:build integration

package integration_test

import (
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
)

func TestB1CommissionOverview(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "C" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, dept, "sales")
	peer := provision(t, g, dept, "sales")
	outside := seller.addRole(t, g, dept+"B", "sales")
	advisor := provision(t, g, dept, "advisor")
	for _, currency := range []string{"CNY", "USD"} {
		policy := policyInput(seller.dept, "sales", "commissions-"+currency, "2022-01-01", "0.5")
		policy["currency"], policy["precision"] = currency, 4
		policy["lines"] = append(policy["lines"].([]map[string]string), map[string]string{
			"key": "support", "category": "channel", "group": "operations", "payee": "explicit", "payeeId": advisor.UserID, "basis": "fixed_amount", "amount": "1.2345",
		})
		publish(t, policy, true)
	}
	sign := func(owner member, nickname, currency, amount, date string) acquisition.SignResult {
		t.Helper()
		lead := decodeB1[acquisition.Lead](t, owner.call(t, "POST", "/sales/leads", acquisition.LeadInput{
			CustomerName: "同名客户", Nickname: nickname, Date: date, Source: "展会", Project: "设计申请", SchoolMajor: "视觉", Currency: currency,
		}, nil, 201))
		file := startOriginal(t, owner, lead.ID)
		file.finish(t, owner)
		cmd := signCommand(lead, file.ID)
		cmd.Amount, cmd.Currency, cmd.SignedOn = amount, currency, date
		return decodeB1[acquisition.SignResult](t, owner.call(t, "POST", signPath(lead.ID), cmd, idKey(nonce(t)), 201))
	}
	first := sign(seller, "甲%_", "CNY", "100.1234", "2022-12-31")
	second := sign(seller, "甲乙", "CNY", "250.9876", "2023-01-01")
	sign(seller, "外币", "USD", "200", "2024-01-01")
	foreign := sign(peer, "甲%_", "CNY", "90", "2022-12-31")
	// Like TestB1, model actual allocations from the finance writer, not receipt or approval status.
	_, err = db.Exec(ctx, `INSERT INTO acq_fee_allocations(source_id,payment_id,amount)
		SELECT id,gen_random_uuid(),CASE WHEN category='channel' THEN amount ELSE 0.4321 END FROM acq_fee_sources WHERE contract_id=$1`, first.ContractID)
	must(t, err)
	const path = "/sales/commissions"
	read := func(query string) acquisition.CommissionOverview {
		t.Helper()
		return decodeB1[acquisition.CommissionOverview](t, seller.call(t, "GET", path+"?"+query, nil, nil, 200))
	}
	p := read("limit=1")
	if p.Currency != "CNY" || !slices.Equal(p.Currencies, []string{"CNY", "USD"}) || !slices.Equal(p.Years, []string{"2023", "2022"}) || p.StudentCount != 2 || p.SourceCount != 4 {
		t.Fatalf("incorrect scoped options or counts: %+v", p)
	}
	expectAmounts(t, p.Overall, "178.0245", "1.6666", "176.3579")
	if len(p.Payees.Items) != 1 || p.Payees.NextCursor == "" || len(p.Sources.Items) != 1 || p.Sources.NextCursor == "" {
		t.Fatal("recipient or source cursor missing")
	}
	p2 := read("limit=1&cursor=" + p.Sources.NextCursor + "&payeeCursor=" + p.Payees.NextCursor)
	expectAmounts(t, p2.Overall, "178.0245", "1.6666", "176.3579")
	if len(p2.Payees.Items) != 1 || p.Payees.Items[0].PayeeID == p2.Payees.Items[0].PayeeID || len(p2.Sources.Items) != 1 || p.Sources.Items[0].Source.ID == p2.Sources.Items[0].Source.ID {
		t.Fatal("recipient or source repeated across pages")
	}
	for _, page := range []acquisition.CommissionOverview{p, p2} {
		person := page.Payees.Items[0]
		if person.StudentCount != 2 {
			t.Fatal("recipient count truncated to one page")
		}
		switch person.PayeeID {
		case seller.UserID:
			expectAmounts(t, person.Totals, "175.5555", "0.4321", "175.1234")
		case advisor.UserID:
			expectAmounts(t, person.Totals, "2.469", "1.2345", "1.2345")
		default:
			t.Fatal("unexpected payee")
		}
	}
	expectAmounts(t, read("currency=USD").Overall, "101.2345", "0", "101.2345")
	expectAmounts(t, read("year=2023").Overall, "126.7283", "0", "126.7283")
	expectAmounts(t, read("month=2022-12&payment=partial").Overall, "50.0617", "0.4321", "49.6296")
	expectAmounts(t, read("q="+url.QueryEscape("甲%_")).Overall, "51.2962", "1.6666", "49.6296")
	expectAmounts(t, read("studentId="+second.StudentID).Overall, "126.7283", "0", "126.7283")
	expectAmounts(t, read("q="+advisor.Identifier+"&payment=unpaid").Overall, "1.2345", "0", "1.2345")
	paid := read("year=2022&month=2022-12&payment=paid&category=channel&group=operations&payeeId=" + advisor.UserID)
	expectAmounts(t, paid.Overall, "1.2345", "1.2345", "0")
	if len(paid.Sources.Items) != 1 || paid.Sources.Items[0].Source.StudentID != first.StudentID || paid.Sources.Items[0].PayeeName != advisor.Identifier || paid.Sources.Items[0].CustomerName != "同名客户" {
		t.Fatalf("combined filters lost linked recipient or customer: %+v", paid)
	}
	expectAmounts(t, read("category=sales&group=operations").Overall, "0", "0", "0")
	empty := decodeB1[acquisition.CommissionOverview](t, outside.call(t, "GET", path, nil, nil, 200))
	if len(empty.Currencies) != 0 || empty.SourceCount != 0 || len(empty.Payees.Items) != 0 || len(empty.Sources.Items) != 0 {
		t.Fatal("another department obtained settlement data")
	}
	seller.call(t, "GET", path+"?studentId="+foreign.StudentID, nil, nil, 404)
	advisor.call(t, "GET", path, nil, nil, 403)
	seller.call(t, "GET", path+"?year=2023&month=2022-12", nil, nil, 422)
}
