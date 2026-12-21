//go:build integration

package integration_test

import (
	"bytes"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/httpapi"
	"yanmingtong/backend/internal/identity"
)

func TestB0SystemWorkspace(t *testing.T) {
	const directory = "/system/workspace"
	type fields = map[string]string
	type view struct {
		UserID, BindingID, DepartmentID, Role, DisplayName string
		CSRFToken, ExpiresAt, PreviewAdminBindingID        string
		SystemAdmin, SystemPreview, RoleOnly               bool
	}
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(ctx)
	must(t, err)
	first, password := nonce(t), nonce(t)
	owner := account{Identifier: "GLOBAL-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: code, Identifier: owner.Identifier, Name: "管理人员", Department: "MAIN", DepartmentName: "总部", Password: first}))
	must(t, db.QueryRow(ctx, `SELECT user_id::text FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	b := newBrowser(t, g)
	b.login(t, owner, first, "")
	b.call(t, "POST", "/me/password", fields{"oldPassword": first, "newPassword": password}, nil, 204)
	b.login(t, owner, password, "")
	me := func() view {
		t.Helper()
		v := decodeB1[view](t, b.call(t, "GET", "/me", nil, nil, 200))
		b.csrf = v.CSRFToken
		return v
	}
	root := me()
	list := func() []identity.SystemDepartment {
		t.Helper()
		return decodeB1[[]identity.SystemDepartment](t, b.call(t, "GET", directory, nil, nil, 200))
	}
	if d := list(); len(d) != 1 || d[0].DepartmentID != root.DepartmentID || d[0].Targets == nil || len(d[0].Targets) != 0 {
		t.Fatal("initial department should allow role previews but not administrator impersonation")
	}
	b.call(t, "DELETE", directory, nil, nil, 403)
	seller := provision(t, g, "BRANCH", "sales")
	teacher := provision(t, g, "BRANCH", "teacher")
	student := provision(t, g, "BRANCH", "student")
	seedPilot(t, db, seller, teacher, 1, 1)
	var sid, lead, file string
	must(t, db.QueryRow(ctx, `SELECT student_id::text,lead_id::text,original_file_id::text FROM acq_contracts`).Scan(&sid, &lead, &file))
	if d := list(); len(d) != 2 || d[0].Code != "BRANCH" || len(d[0].Targets) != 2 {
		t.Fatal("unverified student must not be a personal data target")
	}
	_, err = db.Exec(ctx, `CALL stu_bind_account($1,$2,NULL,'isolated preview verification')`, sid, student.grant)
	must(t, err)
	_, err = db.Exec(ctx, `INSERT INTO fin_dividend_grants(slot,user_id,approval_ref) VALUES('all_1',$1,'preview exception')`, seller.UserID)
	must(t, err)
	if !decodeB1[bool](t, seller.call(t, "GET", "/me/dividend-access", nil, nil, 200)) {
		t.Fatal("seller lacks test grant")
	}
	selected := fields{"departmentId": seller.dept, "bindingId": seller.grant, "role": "sales"}
	seller.call(t, "GET", directory, nil, nil, 403)
	seller.call(t, "POST", directory, selected, nil, 403)
	b.call(t, "POST", directory, selected, fields{"X-CSRF-Token": ""}, 403)
	b.call(t, "POST", directory, selected, fields{"Origin": "https://elsewhere.invalid"}, 403)
	b.call(t, "POST", directory, fields{"departmentId": seller.dept, "role": "systemAdmin"}, nil, 422)
	b.call(t, "POST", directory, fields{"departmentId": seller.dept, "role": "sales", "owner": root.BindingID}, nil, 422)
	for _, target := range []fields{
		{"departmentId": uuid.NewString(), "role": "teacher"},
		{"departmentId": root.DepartmentID, "bindingId": seller.grant, "role": "sales"},
		{"departmentId": seller.dept, "bindingId": seller.grant, "role": "director"},
		{"departmentId": root.DepartmentID, "bindingId": root.BindingID, "role": "director"},
	} {
		b.call(t, "POST", directory, target, nil, 403)
	}
	if me() != root {
		t.Fatal("a rejected switch changed the session")
	}

	rotate := func(target fields) view {
		t.Helper()
		old := newBrowser(t, g)
		url := b.request(t, "GET", "/me", nil, nil).URL
		old.Jar.SetCookies(url, b.Jar.Cookies(url))
		previous := me()
		if target == nil {
			b.call(t, "DELETE", directory, nil, nil, 204)
		} else {
			b.call(t, "POST", directory, target, nil, 204)
		}
		old.call(t, "GET", "/me", nil, nil, 401)
		v := me()
		if v.ExpiresAt != previous.ExpiresAt || v.CSRFToken == "" || v.CSRFToken == previous.CSRFToken {
			t.Fatal("switch must rotate the cookie and CSRF proof without extending login lifetime")
		}
		if target != nil && (v.SystemAdmin || !v.SystemPreview || v.PreviewAdminBindingID != root.BindingID || v.DepartmentID != target["departmentId"] || v.Role != target["role"] || v.RoleOnly != (target["bindingId"] == "")) {
			t.Fatal("wrong scope after preview switch")
		}
		return v
	}
	for _, tc := range []struct{ role, path string }{
		{"academic", "/academic/overview"}, {"advisor", "/advising/students"}, {"teacher", "/teaching/me/overview"},
		{"finance", "/finance/contract-intakes"}, {"director", "/management/performance"}, {"blogger", "/blogger/leads"},
		{"editor", "/editorial/candidates"}, {"guest", "/guest/offers"}, {"student", "/teaching/library"}, {"sales", "/sales/leads"},
	} {
		v := rotate(fields{"departmentId": seller.dept, "role": tc.role})
		if v.UserID == root.UserID || v.UserID == seller.UserID || v.BindingID == root.BindingID {
			t.Fatal("role preview borrowed a real login")
		}
		data := b.call(t, "GET", tc.path, nil, nil, 200).data
		if tc.role == "sales" && bytes.Contains(data, []byte(lead)) {
			t.Fatal("anonymous position inherited personal customers")
		}
	}
	b.call(t, "GET", "/sales/leads/"+lead, nil, nil, 404)
	var count int
	must(t, db.QueryRow(ctx, `SELECT (SELECT count(*) FROM users)+(SELECT count(*) FROM role_bindings)+(SELECT count(*) FROM preview_grants)`).Scan(&count))
	if count != 8 {
		t.Fatal("preview created accounts or grants")
	}
	v := rotate(selected)
	if v.UserID != seller.UserID || v.BindingID != seller.grant || v.DisplayName != seller.Identifier {
		t.Fatal("wrong person selected")
	}
	b.call(t, "GET", "/sales/leads/"+lead, nil, nil, 200)
	b.call(t, "GET", "/academic/overview", nil, nil, 403)
	for _, path := range []string{"/sessions/preview", "/system/admin/people", "/system/overview", "/me/dividend-access", "/finance/dividends", "/finance/dividends/" + sid, "/files/" + file + "/access", "/resources/" + sid + "/attachment"} {
		b.call(t, "GET", path, nil, nil, 403)
	}
	for _, path := range []string{"/sessions/preview", "/uploads", "/sales/leads", "/exports/workbook", "/me/password", "/system/admin/unit", "/system/imports"} {
		b.call(t, "POST", path, fields{}, nil, 403)
	}
	b.call(t, "PUT", "/me/notifications/1/read", nil, nil, 403)
	b.call(t, "DELETE", directory, nil, fields{"X-CSRF-Token": root.CSRFToken}, 403)
	if d := list(); len(d[0].Targets) != 3 {
		t.Fatal("verified student absent from workspace directory")
	}
	rotate(fields{"departmentId": student.dept, "role": "student", "bindingId": student.grant})
	if !bytes.Contains(b.call(t, "GET", "/student/me/dashboard", nil, nil, 200).data, []byte("试点学生")) {
		t.Fatal("wrong student dashboard")
	}
	rotate(fields{"departmentId": root.DepartmentID, "role": "finance"})
	if bytes.Contains(b.call(t, "GET", "/finance/contract-intakes", nil, nil, 200).data, []byte(lead)) {
		t.Fatal("other department contract disclosed")
	}
	v = rotate(nil)
	if !v.SystemAdmin || v.SystemPreview || v.PreviewAdminBindingID != "" || v.BindingID != root.BindingID || v.UserID != root.UserID {
		t.Fatal("return did not restore original administrator")
	}
	b.call(t, "GET", "/system/admin/people", nil, nil, 200)
	for _, action := range []string{"system.workspace", "system.preview", "system.preview_end"} {
		var ok bool
		must(t, db.QueryRow(ctx, `SELECT bool_and(actor_id=$1 AND binding_id=$2 AND role='director' AND operator_name='管理人员') FROM audit_log WHERE action=$3`, root.UserID, root.BindingID, action).Scan(&ok))
		if !ok {
			t.Fatalf("wrong audit owner for %s", action)
		}
	}

	// The demo-only localhost guard must not close the real HTTPS workspace.
	const site = "https://work.example.org"
	files, jobs, err := bootstrap.Services(pool)
	must(t, err)
	remote := httptest.NewTLSServer(httpapi.New(auth, files, jobs, acquisition.New(pool, files, jobs), &domain.Store{DB: pool, Jobs: jobs}, site))
	t.Cleanup(remote.Close)
	client := newBrowser(t, remote)
	client.Jar, client.csrf = b.Jar, b.csrf
	client.call(t, "POST", directory, selected, fields{"Origin": site}, 204)
	client.call(t, "GET", "/sales/leads/"+lead, nil, nil, 200)
	client.call(t, "GET", "/sessions/preview", nil, nil, 403)
	client.csrf = me().CSRFToken
	client.call(t, "DELETE", directory, nil, fields{"Origin": site}, 204)
	me()

	rotate(selected)
	b.call(t, "DELETE", "/sessions/current", nil, nil, 204)
	b.call(t, "GET", "/me", nil, nil, 401)
	seller.call(t, "GET", "/sales/leads/"+lead, nil, nil, 200)
	b.login(t, owner, password, "")
	rotate(selected)
	accountCmd(t, nonce(t)+"\n", "reset", "--identifier", seller.Identifier)
	b.call(t, "GET", "/me", nil, nil, 401)
	b.call(t, "DELETE", directory, nil, nil, 401)
	b.login(t, owner, password, "")
	b.call(t, "POST", directory, selected, nil, 403)
	rotate(fields{"departmentId": teacher.dept, "role": "teacher", "bindingId": teacher.grant})
	_, err = db.Exec(ctx, `UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, teacher.grant)
	must(t, err)
	b.call(t, "GET", "/teaching/me/overview", nil, nil, 401)
	b.login(t, owner, password, "")
	rotate(fields{"departmentId": root.DepartmentID, "role": "director"})
	_, err = db.Exec(ctx, `DELETE FROM system_administrators`)
	must(t, err)
	b.call(t, "DELETE", directory, nil, nil, 401)
	b.call(t, "GET", "/me", nil, nil, 401)
}
