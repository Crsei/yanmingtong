//go:build integration

package integration_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/identity"
)

func TestB0SystemImports(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	boot, err := auth.IssueBootstrap(ctx)
	must(t, err)
	initial, password := nonce(t), nonce(t)
	owner := account{Identifier: "IMPORT-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: boot, Identifier: owner.Identifier, Name: "导入管理员", Department: "ADMIN", DepartmentName: "总部", Password: initial}))
	must(t, db.QueryRow(ctx, `SELECT user_id FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	b := newBrowser(t, g)
	b.login(t, owner, initial, "")
	b.call(t, "POST", "/me/password", map[string]any{"oldPassword": initial, "newPassword": password}, nil, 204)
	b.login(t, owner, password, "")
	const route = "/system/imports"
	provision(t, g, "OTHER", "director").call(t, "POST", route, nil, nil, 403)
	b.call(t, "POST", route, nil, map[string]string{"X-CSRF-Token": ""}, 403)
	b.call(t, "POST", route, map[string]string{"scope": "all"}, nil, 415)
	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../apps/web/public/templates/manager-" + file + ".xlsx")
		must(t, err)
		return data
	}
	post := func(workbook []byte, files map[string][]byte, scope, digest string, want int) administration.ImportResult {
		t.Helper()
		var data bytes.Buffer
		w := multipart.NewWriter(&data)
		must(t, w.WriteField("scope", scope))
		if digest != "" {
			must(t, w.WriteField("digest", digest))
		}
		part, err := w.CreateFormFile("workbook", "导入.xlsx")
		must(t, err)
		_, err = part.Write(workbook)
		must(t, err)
		for name, value := range files {
			part, err = w.CreateFormFile("attachment", name)
			must(t, err)
			_, err = part.Write(value)
			must(t, err)
		}
		must(t, w.Close())
		req := b.request(t, "POST", route, nil, map[string]string{"Content-Type": w.FormDataContentType()})
		req.ContentLength = int64(data.Len())
		req.Body = io.NopCloser(&data)
		resp, err := b.Do(req)
		must(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		must(t, err)
		if resp.StatusCode != want {
			t.Fatalf("got %d, want %d: %.600s", resp.StatusCode, want, body)
		}
		if want != 200 {
			return administration.ImportResult{}
		}
		return decodeB1[administration.ImportResult](t, reply{resp, body})
	}
	sql := func(query string, args ...any) {
		t.Helper()
		var ok bool
		must(t, db.QueryRow(ctx, query, args...).Scan(&ok))
		if !ok {
			t.Fatalf("import invariant: %s", query)
		}
	}
	if result := post(read("import"), nil, "all", "", 200); len(result.Issues) != 1 || !strings.Contains(result.Issues[0].Message, "第 5 行") || result.Digest != "" {
		t.Fatalf("blank workbook counted example rows: %+v", result)
	}
	sample := read("example")
	overview := func() administration.Overview {
		t.Helper()
		return decodeB1[administration.Overview](t, b.call(t, "GET", "/system/overview", nil, nil, 200))
	}
	beforeImport := overview()
	missing := post(sample, nil, "all", "", 200)
	if len(missing.Issues) != 0 || missing.PendingAttendance != 4 || missing.Created != 25 || missing.Digest == "" {
		t.Fatalf("missing screenshots should defer settlement, not class registration: %+v", missing)
	}
	if before := post(sample, nil, "lessons", "", 200); len(before.Issues) != 1 || before.Issues[0].Field != "学号" {
		t.Fatalf("lessons-only import must not provision a roster: %+v", before.Issues)
	}
	files := map[string][]byte{}
	for i := 1; i <= 4; i++ {
		var photo bytes.Buffer
		must(t, png.Encode(&photo, image.NewGray(image.Rect(0, 0, i+1, 3))))
		files[fmt.Sprintf("%02d.png", i)] = photo.Bytes()
	}
	last := files["04.png"]
	files["04.png"] = []byte("not an image")
	bad := post(sample, files, "all", "", 200)
	if len(bad.Issues) != 1 || bad.Issues[0].Row != 8 || bad.Issues[0].Field != "参会时间截图文件名" || bad.Digest != "" {
		t.Fatalf("bad final attachment: %+v", bad.Issues)
	}
	files["04.png"] = last
	plan := post(sample, files, "all", "", 200)
	if plan.Created != 25 || plan.Digest == "" || len(plan.Issues) > 0 || plan.BatchID != "" {
		t.Fatalf("preview: %+v", plan)
	}
	sql(`SELECT NOT EXISTS(SELECT FROM departments WHERE code LIKE 'DEMO-%') AND NOT EXISTS(SELECT FROM private_files) AND NOT EXISTS(SELECT FROM edu_lesson_facts) AND NOT EXISTS(SELECT FROM audit_log WHERE action='batch.import')`)
	files["04.png"] = files["03.png"]
	post(sample, files, "all", plan.Digest, 409)
	files["04.png"] = last
	post(sample, nil, "roster", plan.Digest, 409)
	post(sample, nil, "all", plan.Digest, 409)
	partial := map[string][]byte{"01.png": files["01.png"]}
	firstPass := post(sample, partial, "all", "", 200)
	if firstPass.PendingAttendance != 3 || firstPass.Digest == "" {
		t.Fatalf("partial preview: %+v", firstPass)
	}
	receipt := post(sample, partial, "all", firstPass.Digest, 200)
	if receipt.Created != 25 || receipt.BatchID == "" || receipt.Digest != "" || receipt.PendingAttendance != 3 {
		t.Fatalf("commit: %+v", receipt)
	}
	checkRoster := func() {
		t.Helper()
		v := overview()
		if v.Department != "" || v.Employees-beforeImport.Employees != 16 || v.Students-beforeImport.Students != 2 || v.Deliveries != 4 {
			t.Fatalf("wrong imported totals: employees=%d students=%d tasks=%d", v.Employees, v.Students, v.Deliveries)
		}
		want := map[string][2]int64{"DEMO-D": {6, 2}, "DEMO-S": {4, 0}, "DEMO-F": {6, 0}, "ADMIN": {0, 0}}
		for _, unit := range v.Departments {
			if counts, ok := want[unit.Code]; ok && counts == [2]int64{unit.Employees, unit.Students} {
				delete(want, unit.Code)
			}
		}
		if len(want) != 0 {
			t.Fatalf("missing or incorrect overview rows: %v", want)
		}
	}
	checkRoster()
	sql(`SELECT count(*)=4 AND count(DISTINCT l.teacher_id)=2 AND count(l.attendance_file_id)=1 AND sum(l.entry_fee)=696.68 AND sum(l.minutes)=209 FROM edu_recorded_lessons l`)
	sql(`SELECT count(*)=2 AND sum(lesson_cost)=696.68 AND sum(unverified_lesson_cost)=696.68 AND count(estimated_profit)=0 FROM fin_student_balances_by_currency`)
	sql(`SELECT count(*)=4 AND count(DISTINCT teacher_binding_id)=2 FROM edu_services`)
	var student, lesson, dept string
	must(t, db.QueryRow(ctx, `SELECT l.student_id,l.id,i.department_id FROM edu_lesson_imports i JOIN edu_lesson_facts l ON l.id=i.lesson_id WHERE i.reference='demo-l02'`).Scan(&student, &lesson, &dept))
	var details []struct {
		ID, StudentID, Fee, ProofURL string
		Imported, AttendancePending  bool
	}
	b.call(t, "GET", "/system/admin/lessons?department=DEMO-D&studentId="+student, nil, nil, 200).decode(t, &details)
	if len(details) != 2 {
		t.Fatalf("student-specific lesson count %d", len(details))
	}
	for _, row := range details {
		if row.StudentID != student || row.ProofURL == "" || !row.Imported || !row.AttendancePending || row.Fee == "" {
			t.Fatal("student drilldown lost fee, evidence state or recording, or crossed students")
		}
	}
	invalid := map[string]any{"data": map[string]any{"lessonId": lesson, "attendanceFileId": studyPhoto(t, b, dept, "lesson_evidence", student)}}
	b.call(t, "POST", "/system/admin/lessonAttendance", invalid, nil, 204)
	b.call(t, "POST", "/system/admin/lessonAttendance", invalid, nil, 409)
	delete(files, "02.png") // the individual upload is retained when the original workbook is replayed
	add := post(sample, files, "lessons", "", 200)
	if add.Supplemented != 2 || add.Created != 0 || add.Skipped != 2 || add.PendingAttendance != 0 || add.Digest == "" {
		t.Fatalf("supplement preview: %+v", add)
	}
	sql(`SELECT count(*)=4 AND count(attendance_file_id)=2 FROM edu_recorded_lessons`)
	updated := post(sample, files, "lessons", add.Digest, 200)
	if updated.Supplemented != 2 || updated.Created != 0 || updated.Skipped != 2 || updated.BatchID == "" {
		t.Fatalf("supplement commit: %+v", updated)
	}
	sql(`SELECT (SELECT count(*) FROM edu_services)=4 AND (SELECT count(*) FROM edu_progress_facts)=4 AND (SELECT count(*) FROM edu_lesson_attendance_supplements)=3`)
	sql(`SELECT count(*)=16 AND bool_and(u.must_change_password) FROM role_bindings b JOIN departments d ON d.id=b.department_id JOIN users u ON u.id=b.user_id WHERE d.code LIKE 'DEMO-%'`)
	sql(`SELECT count(*)=2 AND count(s.sales_binding_id)=1 AND count(DISTINCT s.blogger_binding_id)=2 AND bool_and(p.advisor_binding_id IS NOT NULL AND sales.department_id IS DISTINCT FROM s.department_id AND blog.department_id<>s.department_id) FROM acq_students s JOIN edu_plans p ON p.student_id=s.id LEFT JOIN role_bindings sales ON sales.id=s.sales_binding_id JOIN role_bindings blog ON blog.id=s.blogger_binding_id`)
	sql(`SELECT count(*)=4 AND sum(l.minutes)=209 AND sum(l.entry_fee)=696.68 AND count(l.started_at)=1 AND bool_and(l.started_at IS NULL OR l.started_at='2026-11-04 20:56:00+08' AND l.ended_at='2026-11-04 21:55:00+08') AND bool_and(k.user_id=$1 AND f.workflow_resource_id=l.student_id AND f.verified_department_id=s.department_id AND f.purpose='lesson_evidence') FROM edu_recorded_lessons l JOIN acq_students s ON s.id=l.student_id JOIN private_files f ON f.id=l.attendance_file_id JOIN file_upload_keys k ON k.id=f.id`, owner.UserID)
	sql(`SELECT count(*)=2 AND bool_and(actor_id=$1 AND object_id IN ($2,$3)) FROM audit_log WHERE action='batch.import'`, owner.UserID, receipt.BatchID, updated.BatchID)
	sql(`SELECT count(*)=3 AND bool_and(actor_id=$1) FROM audit_log WHERE action='system.lessonAttendance'`, owner.UserID)
	sql(`SELECT NOT EXISTS(SELECT FROM fin_claims) AND NOT EXISTS(SELECT FROM acq_contracts)`)
	repeated := post(sample, files, "all", "", 200)
	if repeated.Skipped != 25 || repeated.Created != 0 || repeated.Digest != "" {
		t.Fatalf("duplicate rows were not skipped: %+v", repeated)
	}
	checkRoster()
	files["04.png"] = files["03.png"]
	conflict := post(sample, files, "all", "", 200)
	if len(conflict.Issues) != 1 || conflict.Issues[0].Field != "课次编号" || conflict.Issues[0].Row != 8 {
		t.Fatalf("changed original: %+v", conflict.Issues)
	}
	sql(`SELECT (SELECT count(*) FROM edu_lesson_imports)=4 AND (SELECT count(*) FROM private_files)=4 AND (SELECT count(*) FROM edu_lesson_facts)=4`)
}
