//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

func TestB0SystemAdmin(t *testing.T) {
	const setup = "/system/bootstrap"
	const overview = "/system/overview"
	const admin = "/system/admin/"
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	gateway := endpoint(t)
	b := newBrowser(t, gateway)
	issue := func() string {
		t.Helper()
		code, err := auth.IssueBootstrap(ctx)
		must(t, err)
		return code
	}
	available := func() bool {
		t.Helper()
		return decodeB1[struct{ Available bool }](t, b.call(t, "GET", setup, nil, nil, 200)).Available
	}
	checkClosed := func() {
		t.Helper()
		var p *core.Problem
		if _, err := auth.IssueBootstrap(ctx); !errors.As(err, &p) || p.Status != 409 || available() {
			t.Fatal("a populated installation must not offer setup or issue a new code")
		}
	}
	initial, personal := nonce(t), nonce(t)
	login := account{Identifier: "HQ-ADMIN"}
	input := fields{"name": "总部管理员", "identifier": login.Identifier, "password": initial, "department": "HQ", "departmentName": "总部", "code": nonce(t)}
	if !available() {
		t.Fatal("empty installation did not offer setup")
	}
	b.call(t, "GET", overview, nil, nil, 401)
	b.call(t, "POST", admin+"create", nil, nil, 401)
	b.call(t, "POST", setup, input, nil, 403)
	input["code"] = issue()
	_, err = db.Exec(ctx, `UPDATE system_bootstrap SET expires_at=now()-interval '1 second'`)
	must(t, err)
	b.call(t, "POST", setup, input, nil, 403)
	input["code"] = issue()
	code := issue()
	b.call(t, "POST", setup, input, nil, 403)
	input["code"] = code
	b.call(t, "POST", setup, input, map[string]string{"Origin": "https://elsewhere.invalid"}, 403)
	input["department"] = "invalid code"
	b.call(t, "POST", setup, input, nil, 422)
	input["department"] = "HQ"
	// The failed attempt must roll back consumption. Only one request can redeem the same code.
	type result struct {
		status int
		err    error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for range 2 {
		client := newBrowser(t, gateway)
		req := client.request(t, "POST", setup, input, nil)
		go func() {
			<-start
			res, err := client.Do(req)
			if err != nil {
				results <- result{err: err}
				return
			}
			res.Body.Close()
			results <- result{status: res.StatusCode}
		}()
	}
	close(start)
	one, two := <-results, <-results
	must(t, one.err)
	must(t, two.err)
	if !(one.status == 204 && two.status == 409 || one.status == 409 && two.status == 204) {
		t.Fatalf("simultaneous setup status: %d %d", one.status, two.status)
	}
	checkClosed()
	b.call(t, "POST", setup, input, nil, 409)
	var binding string
	must(t, db.QueryRow(ctx, `SELECT b.user_id::text,b.id::text FROM system_administrators a JOIN role_bindings b ON b.id=a.binding_id
		WHERE (SELECT completed_at IS NOT NULL AND code_hash IS NULL AND expires_at IS NULL FROM system_bootstrap)
		AND (SELECT count(*)=1 FROM users) AND (SELECT count(*)=1 FROM departments) AND (SELECT count(*)=1 FROM role_bindings)`).Scan(&login.UserID, &binding))
	b.login(t, login, initial, "")
	b.call(t, "GET", overview, nil, nil, 403)
	b.call(t, "GET", "/system/workspace", nil, nil, 403)
	b.call(t, "GET", admin+"people", nil, nil, 403)
	b.call(t, "POST", admin+"unit", nil, nil, 403)
	b.call(t, "POST", "/me/password", fields{"oldPassword": initial, "newPassword": personal}, nil, 204)
	b.call(t, "GET", overview, nil, nil, 401)
	b.login(t, login, personal, "")
	type me struct {
		SystemAdmin, MustChangePassword          bool
		BindingID, DepartmentID, Role, CSRFToken string
	}
	self := decodeB1[me](t, b.call(t, "GET", "/me", nil, nil, 200))
	if self.MustChangePassword || !self.SystemAdmin || self.BindingID != binding || self.Role != "director" {
		t.Fatal("wrong system binding after rotation")
	}
	get := func(path string) administration.Overview {
		t.Helper()
		return decodeB1[administration.Overview](t, b.call(t, "GET", path, nil, nil, 200))
	}
	if v := get(overview); v.Department != "" || v.Employees != 0 || v.Students != 0 || v.AcademicPolicy || v.Contracts != 0 || v.Balances == nil ||
		len(v.Departments) != 1 || v.Departments[0].Code != "HQ" || v.Departments[0].Employees != 0 {
		t.Fatal("the bootstrap administrator is not a business employee")
	}
	b.call(t, "GET", overview+"?department=UNKNOWN", nil, nil, 404)
	b.call(t, "GET", overview+"?department=HQ&department=X", nil, nil, 422)
	write := func(action string, data fields, status int) {
		t.Helper()
		b.call(t, "POST", admin+action, fields{"data": data}, nil, status)
	}
	branch := fields{"name": "教学二部", "code": "BRANCH"}
	b.call(t, "POST", admin+"unit", fields{"data": branch}, map[string]string{"X-CSRF-Token": ""}, 403)
	b.call(t, "POST", admin+"unit", fields{"data": branch}, map[string]string{"Origin": ""}, 403)
	b.call(t, "POST", admin+"unit", fields{"data": branch, "operator": "伪造经办人"}, nil, 422)
	write("unit", branch, 204)
	write("unit", fields{"parent": "BRANCH", "name": "设计", "code": "DESIGN"}, 204)
	write("unit", fields{"name": "越权", "code": "FORGED", "systemAdmin": true}, 422)
	type employee struct {
		ID                     string
		Version                int64
		SystemAdmin, Temporary bool
		Bindings               []struct{ ID, Role, Department string }
	}
	lookup := func(id string) employee {
		t.Helper()
		list := decodeB1[[]employee](t, b.call(t, "GET", admin+"people?q="+id, nil, nil, 200))
		if len(list) != 1 {
			t.Fatalf("expected one employee for %s", id)
		}
		return list[0]
	}
	root := lookup(login.Identifier)
	if !root.SystemAdmin || root.ID != login.UserID {
		t.Fatal("missing protected account marker")
	}
	write("disable", fields{"id": root.ID, "version": root.Version}, 422)
	write("reset", fields{"id": root.ID, "version": root.Version, "password": nonce(t)}, 422)
	write("revoke", fields{"id": root.ID, "version": root.Version, "binding": binding}, 422)
	staffPassword, reset := nonce(t), nonce(t)
	create := fields{"identifier": "STAFF-1", "name": "分部教师", "department": "BRANCH", "role": "system_admin", "password": staffPassword}
	write("create", create, 422)
	create["role"], create["major"] = "teacher", "DESIGN"
	write("create", create, 204)
	u := lookup("STAFF-1")
	if u.SystemAdmin || !u.Temporary || len(u.Bindings) != 1 || u.Bindings[0].Role != "teacher" {
		t.Fatal("wrong new employee access")
	}
	staff := newBrowser(t, gateway)
	staff.login(t, account{Identifier: "STAFF-1", UserID: u.ID}, staffPassword, "")
	write("grant", fields{"id": u.ID, "version": u.Version, "role": "advisor", "major": "DESIGN"}, 204)
	u = lookup("STAFF-1")
	write("grant", fields{"id": u.ID, "version": u.Version, "department": "", "role": "sales"}, 204)
	u = lookup("STAFF-1")
	write("grant", fields{"id": u.ID, "version": u.Version, "department": "HQ", "role": "academic"}, 204)
	u = lookup("STAFF-1")
	write("grant", fields{"id": u.ID, "version": u.Version, "role": "finance"}, 422)
	jobs := map[string]string{}
	for _, job := range lookup("STAFF-1").Bindings {
		jobs[job.Role] = job.Department
	}
	if len(jobs) != 4 || jobs["teacher"] != "BRANCH" || jobs["advisor"] != "BRANCH" || jobs["sales"] != "BRANCH" || jobs["academic"] != "HQ" {
		t.Fatalf("wrong grant scope: %v", jobs)
	}
	write("reset", fields{"id": u.ID, "version": u.Version, "password": reset}, 204)
	staff.call(t, "GET", "/me", nil, nil, 401)
	staff.login(t, account{Identifier: "STAFF-1", UserID: u.ID}, reset, u.Bindings[0].ID)
	if v := decodeB1[me](t, staff.call(t, "GET", "/me", nil, nil, 200)); !v.MustChangePassword || v.SystemAdmin {
		t.Fatal("reset credential bypassed password gate")
	}
	write("disable", fields{"id": u.ID, "version": u.Version}, 409)
	policy := fields{"版本号": "1", "批准时间": "2024-01-02 10:30", "部门时区": "Asia/Shanghai", "每周首日": "周一", "到期当日算逾期": "否", "临期自然日": "3", "进行中状态集": "open", "已完成状态集": "done", "应跟进范围": "全部学生", "零样本显示": "显示为空"}
	write("policy", fields{"department": "BRANCH", "sheet": "统计规则", "fields": policy}, 204)
	if v := get(overview + "?department=BRANCH"); !v.AcademicPolicy || v.Employees != 1 {
		t.Fatal("department policy or employee scope incorrect")
	}
	if all, hq := get(overview), get(overview+"?department=HQ"); all.Employees != 1 || hq.Employees != 1 || all.AcademicPolicy || hq.AcademicPolicy {
		t.Fatal("one employee working in two departments must count once globally; a branch policy does not cover HQ")
	}
	// Real signed facts in a different department must never be merged into HQ.
	sales, teacher := provision(t, gateway, "STUDY", "sales"), provision(t, gateway, "STUDY", "teacher")
	seedPilot(t, db, sales, teacher, 2, 1)
	view := get(overview + "?department=STUDY")
	if view.Leads != 2 || view.Students != 2 || view.Contracts != 2 || view.Deliveries != 2 || len(view.Balances) != 1 || view.Balances[0].Currency != "CNY" {
		t.Fatal("incorrect signed department totals")
	}
	b4Amount(t, view.Balances[0].Outstanding, "2000.50")
	all := get(overview)
	if all.Department != "" || all.Employees != 3 || all.Students != 2 || all.Leads != 2 || all.Contracts != 2 || all.Deliveries != 2 || len(all.Balances) != 1 {
		t.Fatal("global totals missed signed students or double-counted staff across departments")
	}
	b4Amount(t, all.Balances[0].Outstanding, "2000.50")
	if get(overview+"?department=HQ").Contracts != 0 || decodeB1[me](t, b.call(t, "GET", "/me", nil, nil, 200)) != self {
		t.Fatal("overview changed the login scope")
	}
	audit := b.call(t, "GET", admin+"audit", nil, nil, 200)
	for _, secret := range []string{code, initial, personal, reset, staffPassword, "argon2id"} {
		if bytes.Contains(audit.data, []byte(secret)) {
			t.Fatal("credential leaked into audit")
		}
	}
	for _, action := range []string{"system.bootstrap", "system.overview", "system.overview.all", "department.create", "edu.policy.publish", "account.provision", "binding.grant"} {
		var found bool
		must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM audit_log WHERE action=$1 AND actor_id=$2 AND binding_id=$3 AND role='director'
			AND ($1='system.bootstrap' OR operator_name='总部管理员'))`, action, login.UserID, binding).Scan(&found))
		if !found {
			t.Fatalf("missing authenticated audit: %s", action)
		}
	}
	t.Run("name login keeps stable identifiers and fails closed on a collision", func(t *testing.T) {
		loginAs := func(id, pw string, status int) string {
			t.Helper()
			r := newBrowser(t, gateway).call(t, "POST", "/sessions", fields{"identifier": id, "password": pw}, nil, status)
			if status != 200 {
				if bytes.Contains(r.data, []byte("重名")) || bytes.Contains(r.data, []byte("BRANCH")) {
					t.Fatal("public login disclosed an identity match")
				}
				return ""
			}
			return decodeB1[struct{ UserID string }](t, r).UserID
		}
		loginAs("总部管理员", personal, 401)
		pw := nonce(t)
		person := fields{"name": "  林月 ", "department": "BRANCH", "role": "advisor", "password": pw}
		write("create", person, 204)
		var id, number string
		must(t, db.QueryRow(ctx, `SELECT u.id::text,i.normalized FROM users u JOIN login_identifiers i ON i.user_id=u.id WHERE u.display_name='林月'`).Scan(&id, &number))
		if loginAs("林月", pw, 200) != id || loginAs(number, pw, 200) != id {
			t.Fatal("name and assigned employee number differ")
		}
		person["department"] = "HQ"
		write("create", person, 422)
		person["identifier"], person["password"] = "HQ-ADVISOR", nonce(t)
		write("create", person, 204)
		loginAs("林月", pw, 401)
		loginAs("林月", person["password"].(string), 401)
		second := lookup("HQ-ADVISOR")
		if loginAs(number, pw, 200) != id || loginAs("HQ-ADVISOR", person["password"].(string), 200) != second.ID {
			t.Fatal("name collision broke fixed identifiers")
		}
		write("rename", fields{"id": second.ID, "version": second.Version, "name": "Lin Yue"}, 204)
		if loginAs("林月", pw, 200) != id || loginAs("lin yue", person["password"].(string), 200) != second.ID {
			t.Fatal("name changes did not update aliases")
		}
		write("create", fields{"name": "Alex", "department": "BRANCH", "role": "teacher", "password": nonce(t)}, 204)
		write("create", fields{"name": "其他人", "identifier": "alex", "department": "HQ", "role": "sales", "password": nonce(t)}, 409)
		first := lookup(number)
		write("disable", fields{"id": first.ID, "version": first.Version}, 204)
		loginAs("林月", pw, 401)
		loginAs(number, pw, 401)
	})
	ordinary := provision(t, gateway, "BRANCH", "director")
	t.Run("guest terms require an independent release", func(t *testing.T) {
		editor := provision(t, gateway, "STUDY", "editor")
		source := b5cSourceFixture(t, pool, editor, "material")
		candidate := source.candidate(t)
		terms := fields{"product": "pilot", "version": 1, "amount": 2400, "currency": "cny", "durationDays": 30,
			"approval": "isolated policy", "refundPolicy": "revoke_any", "title": "资料订阅", "resources": []string{source.resource}}
		write("offer", terms, 422)
		source.publish(t, candidate, source.review(t, candidate, nil), 0)
		ordinary.call(t, "GET", admin+"offers", nil, nil, 403)
		ordinary.call(t, "POST", admin+"offer", fields{"data": terms}, nil, 403)
		terms["resources"] = []string{source.resource, source.resource}
		write("offer", terms, 422)
		terms["resources"] = []string{source.resource}
		terms["available"] = true
		write("offer", terms, 422)
		delete(terms, "available")
		write("offer", terms, 204)
		write("offer", terms, 409)
		rows := decodeB1[[]struct {
			ID              string
			Available       bool
			DurationSeconds int
		}](t, b.call(t, "GET", admin+"offers?q=pilot", nil, nil, 200))
		if len(rows) != 1 || rows[0].Available || rows[0].DurationSeconds != 30*86400 {
			t.Fatal("offer was activated on registration or changed duration")
		}
		id := rows[0].ID
		guest := provision(t, gateway, "STUDY", "guest")
		list := func() []fields {
			return decodeB1[[]fields](t, guest.call(t, "GET", "/guest/offers?offerId="+id, nil, nil, 200))
		}
		if _, err := db.Exec(ctx, `CALL pub_release_offer($1,'wrong basis',NULL,true)`, id); err == nil || len(list()) != 0 {
			t.Fatal("unapproved offer available")
		}
		_, err := db.Exec(ctx, `CALL pub_release_offer($1,'isolated policy',NULL,true)`, id)
		must(t, err)
		if len(list()) != 1 {
			t.Fatal("independently released version unavailable")
		}
		_, err = db.Exec(ctx, `CALL pub_release_offer($1,'isolated policy',$1,false)`, id)
		must(t, err)
		if len(list()) != 0 {
			t.Fatal("retired version still offered")
		}
	})
	forged := map[string]string{"X-Role": "director", "X-System-Admin": "true"}
	sales.call(t, "GET", overview, nil, forged, 403)
	sales.call(t, "GET", admin+"people", nil, nil, 403)
	sales.call(t, "POST", admin+"unit", fields{"data": branch}, nil, 403)
	local := decodeB1[administration.Overview](t, ordinary.call(t, "GET", overview, nil, forged, 200))
	if local.Department != "BRANCH" || len(local.Departments) != 1 || local.Contracts != 0 {
		t.Fatal("director overview escaped department")
	}
	ordinary.call(t, "GET", admin+"people", nil, nil, 200)
	ordinary.call(t, "POST", admin+"unit", fields{"data": fields{"code": "OUTSIDE", "name": "跨部"}}, nil, 403)
	_, err = db.Exec(ctx, `INSERT INTO preview_grants(admin_binding_id,target_binding_id) VALUES($1,$2)`, ordinary.grant, binding)
	must(t, err)
	ordinary.call(t, "GET", overview, nil, nil, 403)
	ordinary.call(t, "POST", "/sessions/preview", fields{"bindingId": binding}, nil, 204)
	demo := decodeB1[me](t, ordinary.call(t, "GET", "/me", nil, nil, 200))
	ordinary.csrf = demo.CSRFToken
	if demo.SystemAdmin || demo.BindingID != binding {
		t.Fatal("preview inherited system privilege")
	}
	ordinary.call(t, "GET", admin+"audit", nil, nil, 403)
	ordinary.call(t, "GET", "/system/workspace", nil, nil, 403)
	ordinary.call(t, "DELETE", "/system/workspace", nil, nil, 403)
	// A second ordinary binding on the same person does not carry system access.
	var alternate struct{ BindingID string }
	must(t, json.Unmarshal(accountCmd(t, "", "grant", "--identifier", login.Identifier, "--department", "BRANCH", "--role", "director"), &alternate))
	other := newBrowser(t, gateway)
	other.login(t, login, personal, alternate.BindingID)
	other.call(t, "GET", overview, nil, nil, 403)
	other.call(t, "GET", "/system/workspace", nil, nil, 403)
	request := b.request(t, http.MethodGet, "/me", nil, nil)
	var token string
	for _, cookie := range b.Jar.Cookies(request.URL) {
		if cookie.Name == "__Host-ymt_session" {
			token = cookie.Value
		}
	}
	cached, err := auth.Authenticate(ctx, token)
	must(t, err)
	b.call(t, "DELETE", "/sessions/current", nil, nil, 204)
	b.call(t, "GET", overview, nil, nil, 401)
	_, err = administration.New(pool, auth).Overview(ctx, cached, "")
	var p *core.Problem
	if !errors.As(err, &p) || p.Status != 401 {
		t.Fatal("stale session passed transaction authorization")
	}
	checkClosed()
}

func TestB0ExistingOrganizationCannotBootstrap(t *testing.T) {
	db := pilotDatabase(t)
	pool, err := pgxpool.New(t.Context(), os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(t.Context())
	must(t, err)
	_, err = db.Exec(t.Context(), `INSERT INTO departments(code,name) VALUES ('OLD','已有部门')`)
	must(t, err)
	if enabled, err := auth.BootstrapAvailable(t.Context()); err != nil || enabled {
		t.Fatal("organization-only database exposed setup")
	}
	if next, err := auth.IssueBootstrap(t.Context()); err == nil || strings.TrimSpace(next) != "" {
		t.Fatal("unexpected new code after provisioning")
	}
	err = auth.Bootstrap(t.Context(), identity.BootstrapInput{Code: code, Name: "普通用户", Identifier: "STAFF", Department: "OLD", DepartmentName: "已有部门", Password: nonce(t)})
	var p *core.Problem
	if !errors.As(err, &p) || p.Status != 409 {
		t.Fatal("outstanding code must not claim a populated installation")
	}
}
