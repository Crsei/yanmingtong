//go:build integration

package integration_test

import (
	"bytes"
	"testing"
)

func TestB0CrossTeaching(t *testing.T) {
	const path = "/system/admin/"
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	_, g, admin := importAdmin(t, db)
	first := provision(t, g, "WEST", "director")
	second := provision(t, g, "EAST", "director")
	third := provision(t, g, "NORTH", "director")
	teacher := provision(t, g, "WEST", "teacher")
	write := func(b *browser, op string, data fields, status int) {
		t.Helper()
		b.call(t, "POST", path+op, fields{"data": data}, nil, status)
	}
	type person struct {
		Version                 int64
		LocalTeaching, ReadOnly bool
		TeachingHome            string
		Bindings                []struct{ ID, Department string }
	}
	lookup := func(b *browser, user string) person {
		t.Helper()
		rows := decodeB1[[]person](t, b.call(t, "GET", path+"people?q="+user, nil, nil, 200))
		if len(rows) != 1 {
			t.Fatal("expected one teacher")
		}
		return rows[0]
	}
	home := lookup(first.browser, teacher.UserID)
	if home.ReadOnly || !home.LocalTeaching || home.TeachingHome == "" {
		t.Fatal("missing home authority")
	}
	options := path + "teachingDepartments?q=" + teacher.UserID
	rows := first.call(t, "GET", options, nil, nil, 200)
	if bytes.Contains(rows.data, []byte(second.UserID)) || bytes.Contains(rows.data, []byte("directors")) || bytes.Contains(rows.data, []byte(`"code":"WEST"`)) || !bytes.Contains(rows.data, []byte(`"code":"EAST"`)) {
		t.Fatal("destination projection leaked staff or included source")
	}
	second.call(t, "GET", options, nil, nil, 403)
	teacher.call(t, "GET", options, nil, nil, 403)
	id, v := teacher.UserID, home.Version
	grant := func(code string) fields {
		return fields{"id": id, "version": v, "department": code, "qualifications": []string{"paper"}}
	}
	write(first.browser, "crossTeach", grant("WEST"), 422)
	bad := grant("EAST")
	bad["role"] = "director"
	write(first.browser, "crossTeach", bad, 422)
	write(first.browser, "grant", fields{"id": id, "version": v, "department": "EAST", "role": "teacher"}, 403)
	bad = grant("EAST")
	bad["qualifications"] = []string{"paper", "paper"}
	write(first.browser, "crossTeach", bad, 422)
	write(first.browser, "crossTeach", grant("EAST"), 204)
	write(first.browser, "crossTeach", grant("EAST"), 409)
	home, local := lookup(first.browser, teacher.UserID), lookup(second.browser, teacher.UserID)
	if !home.ReadOnly || !local.ReadOnly || !local.LocalTeaching || home.TeachingHome == "" || local.TeachingHome != "" ||
		len(home.Bindings) != 1 || len(local.Bindings) != 1 || local.Bindings[0].Department != "EAST" {
		t.Fatal("incorrect scope after grant")
	}
	east := local.Bindings[0].ID
	second.call(t, "GET", options, nil, nil, 403)
	write(second.browser, "crossTeach", grant("NORTH"), 403)
	write(third.browser, "crossTeach", grant("NORTH"), 403)
	for _, b := range []*browser{first.browser, second.browser} {
		write(b, "reset", fields{"id": id, "version": v, "password": nonce(t)}, 403)
		write(b, "disable", fields{"id": id, "version": v}, 403)
		write(b, "rename", fields{"id": id, "version": v, "name": "不应改名"}, 403)
		write(b, "payee", fields{"id": id, "version": v, "department": "EAST", "kind": "fixed"}, 403)
	}
	payee := fields{"id": id, "version": v, "department": "EAST", "kind": "teacher"}
	write(first.browser, "payee", payee, 403)
	write(second.browser, "payee", payee, 204)
	payee["department"] = "WEST"
	write(first.browser, "payee", payee, 204)
	q := fields{"id": id, "version": v, "binding": east, "kind": "portfolio", "enabled": true, "revision": 0}
	write(first.browser, "qualify", q, 403)
	write(second.browser, "qualify", q, 204)
	write(second.browser, "student", fields{"department": "EAST", "name": "跨部门授课学员", "code": "E-01"}, 204)
	var student, plan string
	must(t, db.QueryRow(ctx, `SELECT student_id,lead_id FROM edu_plans WHERE department_id=$1`, second.dept).Scan(&student, &plan))
	write(second.browser, "assignment", fields{"department": "EAST", "studentId": student, "planId": plan, "teacherId": east, "kind": "paper", "content": "论文指导"}, 204)
	eastLogin := newBrowser(t, g)
	eastLogin.login(t, teacher.account, teacher.password, teacher.grant)
	eastLogin.call(t, "POST", "/sessions/switch", fields{"bindingId": east}, nil, 204)
	switched := decodeB1[struct{ BindingID, DepartmentID, Role string }](t, eastLogin.call(t, "GET", "/me", nil, nil, 200))
	if switched.BindingID != east || switched.DepartmentID != second.dept || switched.Role != "teacher" {
		t.Fatal("teacher could not switch to the new department")
	}
	admin.call(t, "GET", options, nil, nil, 200)
	write(admin, "crossTeach", grant("NORTH"), 204)
	north := lookup(third.browser, teacher.UserID).Bindings[0].ID
	revoke := func(b *browser, binding string, status int) {
		t.Helper()
		write(b, "revoke", fields{"id": id, "version": v, "binding": binding}, status)
	}
	revoke(second.browser, teacher.grant, 403)
	revoke(second.browser, north, 403)
	revoke(third.browser, north, 204)
	revoke(first.browser, east, 204)
	eastLogin.call(t, "GET", "/me", nil, nil, 401)
	teacher.call(t, "GET", "/me", nil, nil, 200)
	write(first.browser, "crossTeach", grant("EAST"), 204)
	revoke(first.browser, teacher.grant, 204)
	write(second.browser, "crossTeach", grant("NORTH"), 403)
	if lookup(second.browser, teacher.UserID).TeachingHome != "" {
		t.Fatal("authority moved after original job ended")
	}
	var ok bool
	must(t, db.QueryRow(ctx, `SELECT (SELECT count(*)=2 FROM fin_payees WHERE user_id=$1 AND kind='teacher')
 AND EXISTS(SELECT FROM audit_log WHERE action='binding.grant' AND object_id=$2::text AND actor_id=$3)
 AND EXISTS(SELECT FROM edu_services WHERE teacher_binding_id=$4)`, id, east, first.UserID, east).Scan(&ok))
	if !ok {
		t.Fatal("expected attributed grant and preserved payment and assignment history")
	}

	// Existing appointments need no migration. Extra protected identities
	// still take precedence over cross-department teacher permissions.
	old := provision(t, g, "WEST", "teacher")
	old.addRole(t, g, "EAST", "teacher")
	if p := lookup(first.browser, old.UserID); !p.LocalTeaching || p.TeachingHome == "" || !p.ReadOnly {
		t.Fatal("pre-existing cross-department teacher lost access")
	}
	old.addRole(t, g, "EAST", "finance")
	protected := lookup(first.browser, old.UserID)
	if protected.LocalTeaching || protected.TeachingHome != "" || !protected.ReadOnly {
		t.Fatal("a finance reviewer gained delegated teaching controls")
	}
	write(first.browser, "crossTeach", fields{"id": old.UserID, "version": protected.Version, "department": "NORTH", "qualifications": []string{"paper"}}, 403)
	write(first.browser, "payee", fields{"id": old.UserID, "version": protected.Version, "department": "WEST", "kind": "teacher"}, 403)
}
