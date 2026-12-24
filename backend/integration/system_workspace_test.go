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
		UserID, BindingID, DepartmentID, Role, DisplayName            string
		CSRFToken, ExpiresAt, PreviewAdminBindingID, PreviewStudentID string
		SystemAdmin, SystemPreview, RoleOnly                          bool
		DepartmentAdmin, DepartmentPreview                            bool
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
	if !root.SystemAdmin || root.DepartmentAdmin || root.DepartmentPreview {
		t.Fatal("the global appointment must not double as department administration")
	}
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
	roster := fields{"departmentId": seller.dept, "role": "student", "studentId": sid}
	d := list()
	if len(d) != 2 || d[0].Code != "BRANCH" || len(d[0].Targets) != 3 {
		t.Fatal("directory should include the roster entry, not the unverified student login")
	}
	var found bool
	for _, person := range d[0].Targets {
		if person.Role == "student" {
			found = person.StudentID == sid && person.BindingID == "" && person.StudentCode != "" && person.DisplayName == "试点学生000001"
		}
	}
	if !found {
		t.Fatal("missing roster identity or exposed unverified login")
	}
	student.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	student.call(t, "POST", directory, roster, nil, 403)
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
	b.call(t, "POST", directory, fields{"departmentId": seller.dept, "role": "teacher", "studentId": sid}, nil, 422)
	b.call(t, "POST", directory, fields{"departmentId": seller.dept, "role": "student", "bindingId": student.grant, "studentId": sid}, nil, 422)
	for _, target := range []fields{
		{"departmentId": root.DepartmentID, "role": "student", "studentId": sid},
		{"departmentId": seller.dept, "role": "student", "studentId": uuid.NewString()},
		{"departmentId": seller.dept, "role": "student", "bindingId": student.grant},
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
		if v.DepartmentAdmin || v.DepartmentPreview || v.PreviewStudentID != target["studentId"] || target != nil && (v.SystemAdmin || !v.SystemPreview || v.PreviewAdminBindingID != root.BindingID || v.DepartmentID != target["departmentId"] || v.Role != target["role"] || v.RoleOnly != (target["bindingId"] == "" && target["studentId"] == "")) {
			t.Fatal("wrong scope after preview switch")
		}
		return v
	}
	preview := rotate(roster)
	if preview.UserID == root.UserID || preview.UserID == student.UserID || preview.BindingID == student.grant || preview.DisplayName != "试点学生000001" {
		t.Fatal("roster preview must not borrow a login")
	}
	dashboard := b.call(t, "GET", "/student/me/dashboard", nil, nil, 200).data
	if !bytes.Contains(dashboard, []byte(sid)) || !bytes.Contains(dashboard, []byte("论文进展")) || bytes.Contains(dashboard, []byte("内部批注")) || bytes.Contains(dashboard, []byte("example.invalid")) {
		t.Fatal("roster preview must show exactly the student's learning projection")
	}
	for _, path := range []string{"/student/me/admissions", "/teaching/library", "/opportunities", "/student/me/opportunity-follows", "/student/me/lecture-subscriptions"} {
		b.call(t, "GET", path, nil, nil, 200)
	}
	b.call(t, "PUT", "/student/me/education", fields{"school": "学校", "major": "专业", "grade": "年级"}, nil, 403)
	b.call(t, "GET", "/files/"+file+"/access", nil, nil, 403)
	student.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	rotate(fields{"departmentId": seller.dept, "role": "student"})
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	rotate(roster)
	_, err = db.Exec(ctx, `CALL stu_bind_account($1,$2,NULL,'isolated preview verification')`, sid, student.grant)
	must(t, err)
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 401)
	b.login(t, owner, password, "")
	b.call(t, "POST", directory, roster, nil, 403)
	student.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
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
	for _, path := range []string{"/sessions/preview", "/me/work-identities", "/system/admin/people", "/system/overview", "/me/dividend-access", "/finance/dividends", "/finance/dividends/" + sid, "/files/" + file + "/access", "/resources/" + sid + "/attachment"} {
		b.call(t, "GET", path, nil, nil, 403)
	}
	for _, path := range []string{"/sessions/preview", "/sessions/switch", "/uploads", "/sales/leads", "/exports/workbook", "/me/password", "/system/admin/unit", "/system/imports"} {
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
	temporary := nonce(t)
	accountCmd(t, temporary+"\n", "reset", "--identifier", seller.Identifier)
	b.call(t, "GET", "/me", nil, nil, 401)
	b.call(t, "DELETE", directory, nil, nil, 401)
	b.login(t, owner, password, "")
	rotate(selected)
	b.call(t, "GET", "/sales/leads/"+lead, nil, nil, 200)
	seller.login(t, seller.account, temporary, seller.grant)
	seller.call(t, "GET", "/sales/leads", nil, nil, 403)
	_, err = db.Exec(ctx, `UPDATE users SET disabled_at=statement_timestamp() WHERE id=$1`, seller.UserID)
	must(t, err)
	b.call(t, "GET", "/me", nil, nil, 401)
	b.login(t, owner, password, "")
	b.call(t, "POST", directory, selected, nil, 403)
	rotate(fields{"departmentId": teacher.dept, "role": "teacher", "bindingId": teacher.grant})
	_, err = db.Exec(ctx, `UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, teacher.grant)
	must(t, err)
	b.call(t, "GET", "/teaching/me/overview", nil, nil, 401)
	b.login(t, owner, password, "")
	rotate(fields{"departmentId": root.DepartmentID, "role": "director"})
	direct := newBrowser(t, g)
	direct.login(t, owner, password, "")
	_, err = db.Exec(ctx, `DELETE FROM system_administrators`)
	must(t, err)
	b.call(t, "DELETE", directory, nil, nil, 401)
	b.call(t, "GET", "/me", nil, nil, 401)
	direct.call(t, "GET", "/me", nil, nil, 401)
	direct.call(t, "GET", directory, nil, nil, 401)
}
