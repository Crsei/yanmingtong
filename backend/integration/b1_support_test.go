//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
)

type member struct {
	*browser
	account
	password, dept, grant string
}

func provision(t *testing.T, g *httptest.Server, dept, role string) member {
	t.Helper()
	id := "U" + nonce(t)[:12]
	pw := nonce(t)
	out := accountCmd(t, pw+"\n", "provision", "--fixture", "--identifier", id, "--display-name", id, "--department", dept, "--major-code", "STUDY", "--role", role)
	var grant struct{ UserID, DepartmentID, BindingID string }
	must(t, json.Unmarshal(out, &grant))
	a := account{Identifier: id, UserID: grant.UserID}
	b := newBrowser(t, g)
	b.login(t, a, pw, grant.BindingID)
	return member{b, a, pw, grant.DepartmentID, grant.BindingID}
}
func (m member) addRole(t *testing.T, g *httptest.Server, dept, role string) member {
	t.Helper()
	out := accountCmd(t, "", "grant", "--identifier", m.Identifier, "--department", dept, "--role", role)
	var v struct{ DepartmentID, BindingID string }
	must(t, json.Unmarshal(out, &v))
	b := newBrowser(t, g)
	b.login(t, m.account, m.password, v.BindingID)
	return member{b, m.account, m.password, v.DepartmentID, v.BindingID}
}
func decodeB1[T any](t *testing.T, r reply) T { t.Helper(); var v T; r.decode(t, &v); return v }
func pageB1[T any](t *testing.T, b member, path string) acquisition.Page[T] {
	t.Helper()
	return decodeB1[acquisition.Page[T]](t, b.call(t, "GET", path, nil, nil, 200))
}
func newLead(t *testing.T, s member, name, nick, teacher, ref string) acquisition.Lead {
	t.Helper()
	v := acquisition.LeadInput{CustomerName: name, Nickname: nick, Date: "2022-06-10", Source: "展会", Project: "设计申请", SchoolMajor: "视觉专业", TeacherID: teacher, QuotedAmount: "1000.20", Currency: "CNY", ReferralID: ref}
	if ref != "" {
		v.MatchReason = "销售与本人核实微信名"
	}
	return decodeB1[acquisition.Lead](t, s.call(t, "POST", "/sales/leads", v, nil, 201))
}

const originalText = "%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n"

type originalTicket struct {
	ID, URL string
	Headers map[string]string
}

func docInput(dept, lead string) map[string]any {
	digest := sha256.Sum256([]byte(originalText))
	return map[string]any{"departmentId": dept, "purpose": "contract_original", "leadId": lead, "filename": "签署原件.pdf", "contentType": "application/pdf", "size": len(originalText), "sha256": hex.EncodeToString(digest[:])}
}
func startOriginal(t *testing.T, m member, lead string) originalTicket {
	t.Helper()
	return decodeB1[originalTicket](t, m.call(t, "POST", "/uploads", docInput(m.dept, lead), map[string]string{"Idempotency-Key": nonce(t)}, 201))
}
func (p originalTicket) finish(t *testing.T, m member) {
	t.Helper()
	req, err := http.NewRequest("PUT", p.URL, strings.NewReader(originalText))
	must(t, err)
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Fatalf("object store PUT: %d", res.StatusCode)
	}
	m.call(t, "POST", "/uploads/"+p.ID+"/complete", nil, nil, 200)
}
func signCommand(lead acquisition.Lead, original string) acquisition.SignInput {
	return acquisition.SignInput{ExpectedVersion: lead.Version, StudentChoice: "new", MatchReason: "销售已核对两个独立来源，创建独立档案", OriginalFileID: original, Amount: "1000.20", Currency: "CNY", SignedOn: "2022-06-14"}
}
func signPath(lead string) string      { return "/sales/leads/" + lead + "/sign" }
func idKey(k string) map[string]string { return map[string]string{"Idempotency-Key": k} }
func policyInput(dept, origin, version, start, rate string) map[string]any {
	lines := []map[string]string{{"key": "selling", "category": "sales", "group": "personnel", "payee": "seller", "basis": "contract_amount", "rate": rate}}
	if origin == "blogger" {
		lines = append(lines, map[string]string{"key": "referral", "category": "blogger", "group": "blogger", "payee": "blogger", "basis": "contract_amount", "rate": "0.01"})
	}
	return map[string]any{"departmentId": dept, "origin": origin, "currency": "CNY", "version": version, "approvalRef": "isolated-test-approval", "effectiveFrom": start, "precision": 2, "rounding": "half_up", "lines": lines}
}
func publish(t *testing.T, p any, wantOK bool) {
	t.Helper()
	data, err := json.Marshal(p)
	must(t, err)
	cmd := exec.Command(filepath.Join(os.Getenv("B0_BIN_DIR"), "fee-policy"), "publish")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.CombinedOutput()
	if (err == nil) != wantOK {
		t.Fatalf("fee-policy publish: success=%v expected=%v: %s", err == nil, wantOK, out)
	}
}
func expectAmounts(t *testing.T, v acquisition.FeeTotals, total, paid, unpaid string) {
	t.Helper()
	for _, pair := range [][2]string{{v.Total, total}, {v.Paid, paid}, {v.Unpaid, unpaid}} {
		a, ok := new(big.Rat).SetString(pair[0])
		b, _ := new(big.Rat).SetString(pair[1])
		if !ok || a.Cmp(b) != 0 {
			t.Fatalf("incorrect exact decimal %q; wanted %q", pair[0], pair[1])
		}
	}
}
func countFacts(t *testing.T, ctx context.Context, p *pgxpool.Pool) [6]int {
	t.Helper()
	var n [6]int
	err := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM acq_students),(SELECT count(*) FROM acq_contracts),(SELECT count(*) FROM acq_academic_intakes),(SELECT count(*) FROM acq_finance_intakes),(SELECT count(*) FROM acq_fee_sources),(SELECT count(*) FROM river_job WHERE kind='inbox_deliver_scoped')`).Scan(&n[0], &n[1], &n[2], &n[3], &n[4], &n[5])
	must(t, err)
	return n
}
func assertNoFinanceFields(t *testing.T, raw []byte) {
	t.Helper()
	var v any
	must(t, json.Unmarshal(raw, &v))
	private := map[string]bool{"amount": true, "currency": true, "originalFileId": true, "originalFileRef": true, "contractId": true, "contractAmount": true, "receiptStatus": true, "fees": true, "unitPrice": true, "quotedAmount": true, "ruleVersion": true}
	var walk func(any)
	walk = func(x any) {
		switch e := x.(type) {
		case map[string]any:
			for k, val := range e {
				if private[k] {
					t.Fatalf("academic projection exposed financial key %q", k)
				}
				walk(val)
			}
		case []any:
			for _, item := range e {
				walk(item)
			}
		}
	}
	walk(v)
}

// The goroutines return results; just the test goroutine makes assertions.
type signOutcome struct {
	code int
	body []byte
	err  error
}

func raceSign(t *testing.T, b member, lead string, in acquisition.SignInput, keys [2]string) [2]signOutcome {
	t.Helper()
	ch := make(chan signOutcome, 2)
	start := make(chan struct{})
	for _, k := range keys {
		req := b.request(t, "POST", signPath(lead), in, idKey(k))
		go func() {
			<-start
			resp, e := b.Do(req)
			if e != nil {
				ch <- signOutcome{err: e}
				return
			}
			defer resp.Body.Close()
			data, e := io.ReadAll(resp.Body)
			ch <- signOutcome{resp.StatusCode, data, e}
		}()
	}
	close(start)
	var out [2]signOutcome
	for i := range out {
		out[i] = <-ch
		must(t, out[i].err)
	}
	return out
}
func signature(t *testing.T, v signOutcome) acquisition.SignResult {
	t.Helper()
	if v.code != 201 {
		var p struct{ Code string }
		_ = json.Unmarshal(v.body, &p)
		t.Fatalf("sign failed: %d %s", v.code, p.Code)
	}
	var res acquisition.SignResult
	must(t, json.Unmarshal(v.body, &res))
	if res.ContractID == "" || res.StudentID == "" {
		t.Fatal("missing signed identity")
	}
	return res
}
func mustStatus(t *testing.T, b member, method, path string, body any, headers map[string]string, codes ...int) {
	t.Helper()
	r, e := b.Do(b.request(t, method, path, body, headers))
	must(t, e)
	defer r.Body.Close()
	for _, c := range codes {
		if r.StatusCode == c {
			return
		}
	}
	t.Fatal(fmt.Sprintf("%s %s: got %d want %v", method, path, r.StatusCode, codes))
}
