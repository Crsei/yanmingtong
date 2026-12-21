//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/identity"
)

func TestB0WorkIdentity(t *testing.T) {
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	defer pool.Close()
	g := endpoint(t)
	dept := "WORK" + strings.ToUpper(nonce(t)[:8])
	owner := provision(t, g, dept, "sales")
	peer := provision(t, g, dept, "academic")
	const directory = "/me/work-identities"
	const change = "/sessions/switch"
	type view struct {
		UserID, BindingID, DepartmentID, Role, CSRFToken, MajorCode string
		CanSwitchIdentity                                           bool
		ExpiresAt                                                   time.Time
	}
	me := func(b *browser) view {
		return decodeB1[view](t, b.call(t, "GET", "/me", nil, nil, 200))
	}
	if me(owner.browser).CanSwitchIdentity {
		t.Fatal("single job offered switching")
	}
	grant := func(code, role string, flags ...string) string {
		t.Helper()
		args := []string{"grant", "--identifier", owner.Identifier, "--department", code, "--role", role}
		var result struct{ BindingID string }
		must(t, json.Unmarshal(accountCmd(t, "", append(args, flags...)...), &result))
		return result.BindingID
	}
	until := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	academic := grant(dept+"X", "academic", "--department-name", "独立教务", "--valid-until", until.Format(time.RFC3339))
	finance := grant(dept+"X", "finance")
	future := grant(dept, "director", "--valid-from", until.Format(time.RFC3339))
	lead := newLead(t, owner, "仅销售可见", "工作台用例", "", "")
	b := newBrowser(t, g)
	credentials := map[string]string{"identifier": owner.Identifier, "password": owner.password}
	challenge := b.call(t, "POST", "/sessions", credentials, nil, 409)
	if !bytes.Contains(challenge.data, []byte("独立教务")) || !bytes.Contains(challenge.data, []byte(`"majorCode":"STUDY"`)) || bytes.Contains(challenge.data, []byte(future)) {
		t.Fatal("login choices missing readable scope or exposed a future grant")
	}
	b.login(t, owner.account, owner.password, owner.grant)
	before := me(b)
	if !before.CanSwitchIdentity || before.MajorCode != "STUDY" {
		t.Fatal("valid staff jobs not recognized")
	}
	list := b.call(t, "GET", directory, nil, nil, 200)
	var choices []identity.WorkIdentity
	list.decode(t, &choices)
	if len(choices) != 3 || bytes.Contains(list.data, []byte(lead.ID)) || bytes.Contains(list.data, []byte("仅销售可见")) {
		t.Fatal("directory contains an unrelated identity or customer detail")
	}
	byID := make(map[string]identity.WorkIdentity)
	for _, row := range choices {
		byID[row.ID] = row
	}
	if n := byID[owner.grant].PendingCount; n == nil || *n != 1 || byID[academic].DepartmentName != "独立教务" || byID[academic].PendingCount != nil || byID[finance].Role != "finance" {
		t.Fatal("incorrect department, missing policy or queue count")
	}
	body := func(id string) map[string]string { return map[string]string{"bindingId": id} }
	for _, id := range []string{peer.grant, future} {
		b.call(t, "POST", change, body(id), nil, 403)
	}
	b.call(t, "POST", change, body(owner.grant), nil, 409)
	b.call(t, "POST", change, body(academic), map[string]string{"X-CSRF-Token": ""}, 403)
	b.call(t, "POST", change, body(academic), map[string]string{"Origin": "https://other.invalid"}, 403)
	b.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 200)
	stale := newBrowser(t, g)
	location, err := url.Parse(g.URL)
	must(t, err)
	stale.Jar.SetCookies(location, b.Jar.Cookies(location))
	stale.csrf = b.csrf
	b.call(t, "POST", change, body(academic), nil, 204)
	after := me(b)
	if after.BindingID != academic || after.UserID != owner.UserID || after.CSRFToken == b.csrf || after.DepartmentID == owner.dept || !after.ExpiresAt.Equal(until) {
		t.Fatal("rotation did not bind the new department and limit expiration")
	}
	stale.call(t, "GET", directory, nil, nil, 401)
	stale.call(t, "POST", change, body(finance), nil, 401)
	b.call(t, "POST", change, body(finance), nil, 403) // old CSRF on new cookie
	b.call(t, "GET", directory, nil, map[string]string{"X-Work-Identity": owner.grant}, 409)
	b.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 403)
	owner.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 200) // independent session
	b.csrf = after.CSRFToken
	b.call(t, "POST", change, body(finance), nil, 204)
	same := me(b)
	if same.Role != "finance" || same.DepartmentID != after.DepartmentID || !same.ExpiresAt.Equal(until) {
		t.Fatal("same-department switch changed scope incorrectly or extended expiration")
	}
	var events int
	must(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id=$1 AND action='session.switch' AND
	 ((binding_id=$2 AND object_id=$3::text) OR (binding_id=$3::text::uuid AND object_id=$4))`, owner.UserID, owner.grant, academic, finance).Scan(&events))
	if events != 2 {
		t.Fatal("missing audit transitions")
	}
	b.csrf = same.CSRFToken
	b.call(t, "DELETE", "/sessions/current", nil, nil, 204)
	b.login(t, owner.account, owner.password, "")
	if me(b).BindingID != finance {
		t.Fatal("last valid employee choice lost")
	}
	_, err = pool.Exec(ctx, `UPDATE role_bindings SET valid_until=clock_timestamp() WHERE id=$1`, finance)
	must(t, err)
	b.call(t, "GET", "/me", nil, nil, 401)
	owner.call(t, "POST", change, body(finance), nil, 403)
	next := newBrowser(t, g)
	if bytes.Contains(next.call(t, "POST", "/sessions", credentials, nil, 409).data, []byte(finance)) {
		t.Fatal("expired preference was offered")
	}
	next.login(t, owner.account, owner.password, academic)
	student := grant(dept, "student")
	next.call(t, "POST", change, body(student), nil, 403)
	mixed := newBrowser(t, g)
	mixed.call(t, "POST", "/sessions", credentials, nil, 409)
	mixed.login(t, owner.account, owner.password, student)
	if me(mixed).CanSwitchIdentity {
		t.Fatal("student could enter a staff workspace")
	}
	mixed.call(t, "GET", directory, nil, nil, 403)
	mixed.call(t, "POST", change, body(academic), nil, 403)
}
