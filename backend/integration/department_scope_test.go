//go:build integration

package integration_test

import (
	"bytes"
	"strings"
	"testing"

	"yanmingtong/backend/internal/administration"
)

func TestB0DepartmentAdmin(t *testing.T) {
	const admin = "/system/admin/"
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	g := endpoint(t)
	head := provision(t, g, "WEST", "director")
	other := provision(t, g, "EAST", "director")
	peer := provision(t, g, "WEST", "director")
	finance := provision(t, g, "WEST", "finance")
	sales := provision(t, g, "WEST", "sales")
	remote := sales.addRole(t, g, "EAST", "sales")
	blogger := provision(t, g, "EAST", "blogger")
	me := decodeB1[struct{ DepartmentAdmin, SystemAdmin bool }](t, head.call(t, "GET", "/me", nil, nil, 200))
	if !me.DepartmentAdmin || me.SystemAdmin {
		t.Fatal("a department director must not inherit company-wide authority")
	}
	write := func(m member, command string, data fields, status int) {
		t.Helper()
		m.call(t, "POST", admin+command, fields{"data": data}, nil, status)
	}
	get := func(path string) reply {
		t.Helper()
		return head.call(t, "GET", admin+path, nil, nil, 200)
	}
	for _, section := range []string{"units", "people", "audit", "rules", "students", "lessons", "entryStaff"} {
		head.call(t, "GET", admin+section+"?department=EAST", nil, nil, 403)
	}
	for _, section := range []string{"offers", "offerResources"} {
		head.call(t, "GET", admin+section, nil, nil, 403)
	}
	head.call(t, "GET", "/system/overview?department=EAST", nil, nil, 403)
	finance.call(t, "GET", admin+"nameCheck?q=example", nil, nil, 403)
	write(head, "offer", fields{}, 403)
	write(head, "financeDepartment", fields{"department": "WEST", "enabled": true}, 403)
	units := decodeB1[[]struct{ Code, Name string }](t, get("units"))
	if len(units) != 1 || units[0].Code != "WEST" {
		t.Fatalf("department directory escaped scope: %+v", units)
	}
	write(head, "unit", fields{"code": "NEW", "name": "新部门"}, 403)
	write(head, "unit", fields{"parent": "EAST", "code": "ART", "name": "艺术"}, 403)
	write(head, "unit", fields{"code": "WEST", "oldName": units[0].Name, "name": "西部教学"}, 204)
	write(head, "unit", fields{"parent": "WEST", "code": "ART", "name": "艺术"}, 204)
	write(head, "unit", fields{"parent": "WEST", "code": "ART", "oldName": "艺术", "name": "设计艺术"}, 204)
	policy := fields{"部门时区": "Asia/Shanghai", "每周首日": "周一", "到期当日算逾期": "是", "临期自然日": "3", "进行中状态集": "open", "已完成状态集": "done", "应跟进范围": "全部学生", "零样本显示": "显示为空"}
	write(head, "policy", fields{"department": "EAST", "sheet": "统计规则", "fields": policy}, 403)
	form := fields{"department": "WEST", "sheet": "统计规则", "expectedVersion": 0, "fields": policy}
	write(head, "policy", form, 204)
	write(peer, "policy", form, 409)
	form["expectedVersion"] = 1
	policy["到期当日算逾期"] = "否"
	write(head, "policy", form, 204)
	if rows := decodeB1[[]struct {
		Academic []struct {
			DepartmentID string `json:"department_id"`
			Version      int
			Overdue      bool `json:"overdue_on_ddl"`
			NearDays     int  `json:"near_days"`
		}
	}](t, get("rules")); len(rows) != 1 || len(rows[0].Academic) != 2 || rows[0].Academic[0].DepartmentID != head.dept {
		t.Fatal("the implicit rule scope must match the signed-in director")
	} else if current, prior := rows[0].Academic[0], rows[0].Academic[1]; current.Version != 2 || current.Overdue || prior.Version != 1 || !prior.Overdue || prior.NearDays != 3 {
		t.Fatal("editing the department policy must preserve the previous settings and advance the version")
	}

	type employee struct {
		ID, Name                string
		Version                 int64
		ReadOnly, DuplicateName bool
		Bindings                []struct{ ID, Department, Role string }
		Payees                  []struct{ Department string }
	}
	lookup := func(key string) employee {
		t.Helper()
		rows := decodeB1[[]employee](t, get("people?q="+key))
		if len(rows) != 1 {
			t.Fatalf("missing local employee %q", key)
		}
		return rows[0]
	}
	_, err := db.Exec(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'frontend','remote approval')`, other.dept, sales.UserID)
	must(t, err)
	shared := lookup(sales.UserID)
	if !shared.ReadOnly || len(shared.Bindings) != 1 || shared.Bindings[0].ID != sales.grant || len(shared.Payees) != 0 {
		t.Fatalf("cross-department employee must expose only the local appointment: %+v", shared)
	}
	if rows := decodeB1[[]employee](t, get("people?q="+blogger.UserID)); len(rows) != 0 {
		t.Fatal("a guessed outside UUID disclosed the account")
	}
	for _, m := range []member{head, peer, finance, sales} {
		p := lookup(m.UserID)
		if !p.ReadOnly {
			t.Fatal("director, reviewer and shared accounts must be protected")
		}
		write(head, "reset", fields{"id": p.ID, "version": p.Version, "password": nonce(t)}, 403)
		write(head, "disable", fields{"id": p.ID, "version": p.Version}, 403)
		write(head, "grant", fields{"id": strings.ToUpper(p.ID), "version": p.Version, "department": "WEST", "role": "advisor"}, 403)
	}
	write(head, "rename", fields{"id": blogger.UserID, "name": "越权改名", "version": 1}, 403)
	write(head, "revoke", fields{"id": shared.ID, "version": shared.Version, "binding": remote.grant}, 403)
	write(head, "create", fields{"department": "WEST", "role": "finance", "name": "代审", "password": nonce(t)}, 403)
	write(head, "create", fields{"department": "WEST", "role": "director", "name": "受委托管理员", "password": nonce(t)}, 403)
	write(head, "create", fields{"department": "EAST", "role": "teacher", "name": "外部教师", "password": nonce(t)}, 403)
	write(head, "create", fields{"department": "WEST", "role": "teacher", "name": "本部教师", "identifier": "WEST-TEACHER", "password": nonce(t), "qualifications": []string{"paper"}}, 204)
	teacher := lookup("WEST-TEACHER")
	if teacher.ReadOnly || len(teacher.Bindings) != 1 || teacher.Bindings[0].Department != "WEST" {
		t.Fatal("local teacher was not provisioned with an editable appointment")
	}
	teacherID := teacher.Bindings[0].ID
	write(head, "grant", fields{"id": teacher.ID, "version": teacher.Version, "role": "academic"}, 403)
	write(head, "grant", fields{"id": teacher.ID, "version": teacher.Version, "department": "EAST", "role": "academic"}, 403)
	write(head, "grant", fields{"id": teacher.ID, "version": teacher.Version, "department": "WEST", "role": "finance"}, 403)
	write(head, "grant", fields{"id": teacher.ID, "version": teacher.Version, "department": "WEST", "role": "director"}, 403)
	write(head, "grant", fields{"id": teacher.ID, "version": teacher.Version, "department": "WEST", "role": "advisor", "advisorAccess": []string{"assign"}}, 204)
	teacher = lookup(teacher.ID)
	write(head, "payee", fields{"id": teacher.ID, "version": teacher.Version, "department": "EAST", "kind": "teacher"}, 403)
	write(head, "payee", fields{"id": teacher.ID, "version": teacher.Version, "department": "WEST", "kind": "teacher"}, 204)
	commission := policyInput(head.dept, "sales", "west-01", "2026-01-01", "0.1")
	delete(commission, "departmentId")
	delete(commission, "approvalRef")
	commission["department"] = "WEST"
	line := commission["lines"].([]map[string]string)[0]
	line["payee"], line["payeeId"] = "explicit", blogger.UserID
	write(head, "commission", commission, 403)
	line["payeeId"] = shared.ID
	write(head, "commission", commission, 403)
	line["payeeId"] = teacher.ID
	write(head, "commission", commission, 204)
	write(head, "rename", fields{"id": teacher.ID, "version": teacher.Version, "name": "本部授课教师"}, 204)
	teacher = lookup(teacher.ID)
	if teacher.Name != "本部授课教师" || len(teacher.Bindings) != 2 || len(teacher.Payees) != 1 || teacher.Payees[0].Department != "WEST" {
		t.Fatalf("local employee changes were not persisted: %+v", teacher)
	}
	write(head, "reset", fields{"id": teacher.ID, "version": teacher.Version, "password": nonce(t)}, 204)
	write(head, "student", fields{"department": "WEST", "name": "跨部门博主", "bloggerId": blogger.grant}, 403)
	// A disabled account outside the department still counts for login
	// disambiguation, without granting a directory lookup or its identifiers.
	_, err = db.Exec(ctx, `UPDATE users SET display_name='  Local Name ',disabled_at=now() WHERE id=$1`, blogger.UserID)
	must(t, err)
	for _, q := range []string{"local%20name", "west-teacher"} {
		rows := decodeB1[[]fields](t, get("nameCheck?q="+q))
		if len(rows) != 1 || len(rows[0]) != 1 || rows[0]["taken"] != true {
			t.Fatal("login collision check must only return a boolean")
		}
	}
	write(head, "create", fields{"department": "WEST", "role": "academic", "name": "local name", "identifier": "WEST-NAMESAKE", "password": nonce(t)}, 204)
	namesake := lookup("WEST-NAMESAKE")
	if !namesake.DuplicateName {
		t.Fatal("normalized namesake on a disabled account was ignored")
	}
	_, err = db.Exec(ctx, `INSERT INTO preview_grants(admin_binding_id,target_binding_id) VALUES($1,$2)`, peer.grant, namesake.Bindings[0].ID)
	must(t, err)
	if !lookup(namesake.ID).ReadOnly {
		t.Fatal("a demonstration target was editable")
	}
	write(head, "reset", fields{"id": namesake.ID, "version": namesake.Version, "password": nonce(t)}, 403)
	if bytes.Contains(get("entryStaff").data, []byte(remote.grant)) {
		t.Fatal("the remote sales appointment was offered for local entry")
	}

	write(other, "student", fields{"department": "EAST", "name": "外部学生", "code": "EAST-01"}, 204)
	write(head, "student", fields{"department": "EAST", "name": "跨部门建档"}, 403)
	write(head, "student", fields{"department": "WEST", "name": "跨部门归属", "salesId": remote.grant}, 403)
	write(head, "student", fields{"department": "WEST", "name": "本部学生", "code": "WEST-01", "salesId": sales.grant}, 204)
	type student struct {
		ID, Code, SalesID string
		Plans             []struct {
			ID      string
			Version int64
		}
	}
	studentOf := func(m member) student {
		t.Helper()
		rows := decodeB1[[]student](t, m.call(t, "GET", admin+"students", nil, nil, 200))
		if len(rows) != 1 || len(rows[0].Plans) != 1 {
			t.Fatal("expected a single local enrollment")
		}
		return rows[0]
	}
	local, external := studentOf(head), studentOf(other)
	if local.Code != "WEST-01" || local.SalesID != sales.grant || external.Code != "EAST-01" {
		t.Fatal("wrong departmental student or appointment")
	}
	write(head, "studentProfile", fields{"studentId": external.ID, "planId": external.Plans[0].ID, "version": external.Plans[0].Version, "originalCode": external.Code, "originalName": "外部学生", "code": "NEW-01", "name": "跨部门更名"}, 403)
	write(head, "studentProfile", fields{"studentId": local.ID, "planId": local.Plans[0].ID, "version": local.Plans[0].Version, "originalCode": local.Code, "originalName": "本部学生", "code": local.Code, "name": "本部学生甲"}, 204)
	write(head, "assignment", fields{"department": "WEST", "studentId": external.ID, "planId": external.Plans[0].ID, "teacherId": teacherID, "kind": "paper", "content": "论文指导"}, 403)
	write(head, "assignment", fields{"department": "WEST", "studentId": local.ID, "planId": local.Plans[0].ID, "teacherId": teacherID, "kind": "paper", "content": "论文指导"}, 204)
	var delivery string
	must(t, db.QueryRow(ctx, `SELECT id FROM edu_services WHERE lead_id=$1 AND teacher_binding_id=$2`, local.Plans[0].ID, teacherID).Scan(&delivery))
	file := studyPhoto(t, head.browser, head.dept, "lesson_evidence", local.ID)
	lesson := fields{"department": "WEST", "studentId": local.ID, "planId": local.Plans[0].ID, "teacherId": teacherID, "deliveryId": delivery, "category": "论文", "content": "论文指导", "occurredOn": "2026-11-03", "minutes": 60, "hourlyRate": "200", "proofUrl": "https://example.invalid/lesson", "attendanceFileId": file}
	write(other, "lesson", lesson, 403)
	write(head, "lesson", lesson, 204)
	rows := decodeB1[[]struct{ ID, StudentName, AttendanceFileID string }](t, get("lessons"))
	if len(rows) != 1 || rows[0].StudentName != "本部学生甲" || rows[0].AttendanceFileID != file {
		t.Fatal("lesson evidence must follow the updated local enrollment")
	}
	write(other, "lessonAttendance", fields{"lessonId": rows[0].ID, "attendanceFileId": file}, 403)
	other.call(t, "GET", "/files/"+file+"/access", nil, nil, 404)
	if rows := decodeB1[[]fields](t, other.call(t, "GET", admin+"lessons?studentId="+local.ID, nil, nil, 200)); len(rows) != 0 {
		t.Fatal("a guessed student ID exposed another department's fees or files")
	}
	view := decodeB1[administration.Overview](t, head.call(t, "GET", "/system/overview", nil, nil, 200))
	if view.Department != "WEST" || len(view.Departments) != 1 || view.Departments[0].Name != "西部教学" || view.Students != 1 || view.Deliveries != 1 || !view.AcademicPolicy {
		t.Fatalf("wrong default department overview: %+v", view)
	}
	audit := decodeB1[[]struct{ Action, Object, Account, Binding string }](t, get("audit?action=system.student"))
	var created bool
	for _, event := range audit {
		if event.Account != head.UserID || event.Binding != head.grant {
			t.Fatalf("another department's student audit was disclosed: %+v", event)
		}
		if event.Action == "system.student" && event.Object == local.ID {
			created = true
		}
	}
	if !created {
		t.Fatal("missing local student creation audit")
	}
	var intact bool
	must(t, db.QueryRow(ctx, `SELECT (SELECT customer_name='外部学生' FROM acq_students WHERE id=$1)
 AND (SELECT count(*)=1 FROM role_bindings WHERE user_id=$2)
 AND (SELECT count(*)=1 FROM edu_lesson_facts WHERE entry_binding_id=$3 AND entry_fee=200)
 AND NOT EXISTS(SELECT FROM fin_claims) AND NOT EXISTS(SELECT FROM departments WHERE finance_department)
 AND NOT EXISTS(SELECT FROM departments WHERE code='NEW')
 AND (SELECT count(*)=1 FROM majors WHERE code='ART' AND name='设计艺术' AND department_id=$4)`, external.ID, head.UserID, head.grant, head.dept).Scan(&intact))
	if !intact {
		t.Fatal("scope/independent-review boundaries or local writes were lost")
	}
}
