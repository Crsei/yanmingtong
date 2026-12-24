//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/students"
)

func TestB3StudentLogin(t *testing.T) {
	type fields = map[string]string
	type login = administration.AdvisingStudentLogin
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(ctx)
	must(t, err)
	initial, personal := nonce(t), nonce(t)
	owner := account{Identifier: "LOGIN-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: code, Identifier: owner.Identifier, Name: "总部管理员", Department: "HQ", DepartmentName: "总部", Password: initial}))
	must(t, db.QueryRow(ctx, `SELECT user_id::text FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	admin := newBrowser(t, g)
	admin.login(t, owner, initial, "")
	admin.call(t, "POST", "/me/password", fields{"oldPassword": initial, "newPassword": personal}, nil, 204)
	admin.login(t, owner, personal, "")
	advisor := provision(t, g, "LOGIN", "advisor")
	peer := provision(t, g, "LOGIN", "advisor")
	director := provision(t, g, "LOGIN", "director")
	outside := provision(t, g, "OTHER", "director")
	foreign := provision(t, g, "OTHER", "advisor")
	teacher := provision(t, g, "LOGIN", "teacher")
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.Exec(ctx, q, args...)
		must(t, err)
	}
	enroll := func(number string, who member) string {
		t.Helper()
		admin.call(t, "POST", "/system/admin/student", map[string]fields{"data": {
			"department": "LOGIN", "major": "STUDY", "name": "同名学生", "code": number, "advisorId": who.grant,
		}}, nil, 204)
		var id string
		must(t, db.QueryRow(ctx, `SELECT id::text FROM acq_students WHERE student_code=$1`, number).Scan(&id))
		return id
	}
	student, other := enroll("LOGIN-101", advisor), enroll("LOGIN-102", peer)
	path := "/advising/students/" + student + "/login"
	otherPath := "/advising/students/" + other + "/login"
	read := func(b *browser, route string) login {
		t.Helper()
		return decodeB1[login](t, b.call(t, "GET", route, nil, nil, 200))
	}
	before := read(advisor.browser, path)
	if before.Status != "unbound" || before.Version == "" || before.SuggestedIdentifier != "LOGIN-101" {
		t.Fatal("an owned enrollment should allow a new login with its available student number")
	}
	first, password, reset := nonce(t), nonce(t), nonce(t)
	create := fields{"action": "create", "version": before.Version, "identifier": "Student101@Example.org", "password": first}
	for _, m := range []member{peer, foreign, outside} {
		m.call(t, "GET", path, nil, nil, 404)
		m.call(t, "PUT", path, create, nil, 404)
	}
	teacher.call(t, "GET", path, nil, nil, 403)
	teacher.call(t, "PUT", path, create, nil, 403)
	advisor.call(t, "GET", otherPath, nil, nil, 404)
	advisor.call(t, "PUT", path, create, fields{"X-CSRF-Token": ""}, 403)
	create["role"] = "teacher"
	advisor.call(t, "PUT", path, create, nil, 422)
	delete(create, "role")
	create["identifier"] = teacher.Identifier
	advisor.call(t, "PUT", path, create, nil, 409)
	if read(advisor.browser, path) != before {
		t.Fatal("an existing employee login must not be claimed or linked")
	}
	existing := provision(t, g, "LOGIN", "student")
	create["identifier"] = existing.Identifier
	advisor.call(t, "PUT", path, create, nil, 409)
	existing.call(t, "GET", "/student/me/dashboard", nil, nil, 404)
	create["identifier"] = "Student101@Example.org"
	created := advisor.call(t, "PUT", path, create, nil, 200)
	active := decodeB1[login](t, created)
	if active.Status != "active" || active.Identifier != "student101@example.org" || active.Version == before.Version || bytes.Contains(created.data, []byte(first)) || read(director.browser, path) != active || read(admin, path) != active {
		t.Fatal("missing normalized student login, wrong administrative scope or credential disclosure")
	}
	advisor.call(t, "PUT", path, create, nil, 409)
	create["version"], create["identifier"] = active.Version, "LOGIN-REPLACEMENT"
	advisor.call(t, "PUT", path, create, nil, 409)
	var studentAccount account
	studentAccount.Identifier = active.Identifier
	must(t, db.QueryRow(ctx, `SELECT e.user_id::text FROM edu_student_accounts e JOIN role_bindings b ON b.user_id=e.user_id AND b.department_id=e.department_id
 WHERE e.student_id=$1 AND b.role='student' AND e.department_id=$2 AND NOT EXISTS(SELECT FROM role_bindings x WHERE x.user_id=b.user_id AND x.id<>b.id)`, student, advisor.dept).Scan(&studentAccount.UserID))
	b := newBrowser(t, g)
	b.login(t, studentAccount, first, "")
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 403)
	b.call(t, "POST", "/me/password", fields{"oldPassword": first, "newPassword": password}, nil, 204)
	b.login(t, studentAccount, password, "")
	dashboard := decodeB1[students.Dashboard](t, b.call(t, "GET", "/student/me/dashboard", nil, nil, 200))
	if dashboard.Profile.ID != student {
		t.Fatal("login resolved another student's enrollment")
	}
	b.call(t, "GET", "/students/"+other+"/profile", nil, nil, 403)
	b.call(t, "GET", path, nil, nil, 403)
	change := fields{"action": "reset", "version": active.Version, "password": reset}
	advisor.call(t, "PUT", path, change, nil, 409) // Student already chose a personal password.
	change["version"] = read(advisor.browser, path).Version
	change["identifier"] = teacher.Identifier
	advisor.call(t, "PUT", path, change, nil, 422)
	delete(change, "identifier")
	peer.call(t, "PUT", path, change, nil, 404)
	outside.call(t, "PUT", path, change, nil, 404)
	admin.call(t, "POST", "/system/workspace", fields{"departmentId": advisor.dept, "bindingId": advisor.grant, "role": "advisor"}, nil, 204)
	admin.csrf = decodeB1[struct{ CSRFToken string }](t, admin.call(t, "GET", "/me", nil, nil, 200)).CSRFToken
	admin.call(t, "GET", path, nil, nil, 403)
	admin.call(t, "PUT", path, change, nil, 403)
	admin.call(t, "DELETE", "/system/workspace", nil, nil, 204)
	admin.csrf = decodeB1[struct{ CSRFToken string }](t, admin.call(t, "GET", "/me", nil, nil, 200)).CSRFToken
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
	after := decodeB1[login](t, advisor.call(t, "PUT", path, change, nil, 200))
	if after.Identifier != active.Identifier || after.Version == change["version"] || read(advisor.browser, path) != after {
		t.Fatal("reset must rotate only the password revision, not the login or enrollment")
	}
	advisor.call(t, "PUT", path, change, nil, 409)
	b.call(t, "GET", "/me", nil, nil, 401)
	b.call(t, "POST", "/sessions", fields{"identifier": active.Identifier, "password": password}, nil, 401)
	b.login(t, studentAccount, reset, "")
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 403)
	var audited bool
	must(t, db.QueryRow(ctx, `SELECT (SELECT count(DISTINCT action) FROM audit_log WHERE actor_id=$1 AND binding_id=$2 AND object_id=$3
 AND action IN ('student.login.create','student.login.reset'))=2 AND NOT EXISTS(SELECT FROM audit_log a WHERE strpos(a::text,$4)>0 OR strpos(a::text,$5)>0)`, advisor.UserID, advisor.grant, student, first, reset).Scan(&audited))
	if !audited {
		t.Fatal("credential changes require an attributed audit without temporary passwords")
	}
	// Admin and department entry use the same login lifecycle, even when the
	// requesting advisor cannot see the other student's credentials.
	create["version"], create["identifier"] = read(director.browser, otherPath).Version, "13812345678"
	otherLogin := decodeB1[login](t, director.call(t, "PUT", otherPath, create, nil, 200))
	if otherLogin.Identifier != "+8613812345678" {
		t.Fatal("department provisioning did not use the canonical mobile login")
	}
	change["version"] = otherLogin.Version
	// Both accounts start at version 1. An operator correction must invalidate
	// a reset form opened for the previous owner, even without a password change.
	var previous string
	must(t, db.QueryRow(ctx, `SELECT user_id::text FROM edu_student_accounts WHERE student_id=$1`, other).Scan(&previous))
	exec(`CALL stu_bind_account($1,$2,$3,'verified correction')`, other, existing.grant, previous)
	admin.call(t, "PUT", otherPath, change, nil, 409)
	existing.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
	change["version"] = read(admin, otherPath).Version
	admin.call(t, "PUT", otherPath, change, nil, 200)
	existing.call(t, "GET", "/me", nil, nil, 401)
	advisor.call(t, "GET", otherPath, nil, nil, 404)
	// The account changes after the advisor read it. Even an administrator
	// cannot use this endpoint to reset a disabled, expired or mixed identity.
	change["version"] = after.Version
	restricted := func() {
		t.Helper()
		for _, actor := range []*browser{advisor.browser, director.browser, admin} {
			if v := read(actor, path); v != (login{Status: "restricted"}) {
				t.Fatal("protected account exposed login information")
			}
			actor.call(t, "PUT", path, change, nil, 403)
		}
	}
	exec(`UPDATE users SET disabled_at=now() WHERE id=$1`, studentAccount.UserID)
	restricted()
	exec(`UPDATE users SET disabled_at=NULL WHERE id=$1`, studentAccount.UserID)
	exec(`UPDATE role_bindings SET valid_from=now()-interval '2 days',valid_until=now()-interval '1 day' WHERE user_id=$1`, studentAccount.UserID)
	restricted()
	exec(`UPDATE role_bindings SET valid_until=NULL WHERE user_id=$1`, studentAccount.UserID)
	exec(`INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,'student')`, studentAccount.UserID, outside.dept)
	restricted()
	exec(`UPDATE role_bindings SET role='teacher',department_id=$2 WHERE user_id=$1 AND department_id=$3`, studentAccount.UserID, advisor.dept, outside.dept)
	restricted()
	exec(`INSERT INTO majors(department_id,code,name) VALUES($1,'OTHER','其他专业')`, advisor.dept)
	exec(`UPDATE role_bindings SET major_id=(SELECT id FROM majors WHERE department_id=$2 AND code='OTHER') WHERE id=$1`, advisor.grant, advisor.dept)
	advisor.call(t, "GET", path, nil, nil, 404)
	advisor.call(t, "PUT", path, change, nil, 404)
}
