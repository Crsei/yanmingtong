//go:build integration

package integration_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/identity"
)

// Feed the production XLSX parser real rows in a copy of the blank manager template.
func managerRoster(t *testing.T, workbook []byte, tabs map[int][][]string) []byte {
	t.Helper()
	src, err := zip.NewReader(bytes.NewReader(workbook), int64(len(workbook)))
	must(t, err)
	var data bytes.Buffer
	out := zip.NewWriter(&data)
	for _, part := range src.File {
		var sheet int
		if _, err := fmt.Sscanf(part.Name, "xl/worksheets/sheet%d.xml", &sheet); err != nil || tabs[sheet] == nil {
			must(t, out.Copy(part))
			continue
		}
		r, err := part.Open()
		must(t, err)
		raw, err := io.ReadAll(r)
		must(t, err)
		must(t, r.Close())
		var rows bytes.Buffer
		for i, row := range tabs[sheet] {
			fmt.Fprintf(&rows, `<row r="%d">`, i+5)
			for j, cell := range row {
				if cell == "" {
					continue
				}
				fmt.Fprintf(&rows, `<c r="%c%d" t="inlineStr"><is><t>`, 'A'+j, i+5)
				must(t, xml.EscapeText(&rows, []byte(cell)))
				rows.WriteString(`</t></is></c>`)
			}
			rows.WriteString(`</row>`)
		}
		rows.WriteString(`</sheetData>`)
		w, err := out.Create(part.Name)
		must(t, err)
		_, err = w.Write(bytes.Replace(raw, []byte(`</sheetData>`), rows.Bytes(), 1))
		must(t, err)
	}
	must(t, out.Close())
	return data.Bytes()
}

func uploadImport(t *testing.T, b *browser, filename string, workbook []byte, files map[string][]byte, scope, digest string, want int, defaults ...map[string]string) administration.ImportResult {
	t.Helper()
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	must(t, w.WriteField("scope", scope))
	for _, options := range defaults {
		for k, v := range options {
			must(t, w.WriteField(k, v))
		}
	}
	if digest != "" {
		must(t, w.WriteField("digest", digest))
	}
	part, err := w.CreateFormFile("workbook", filename)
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
	req := b.request(t, "POST", "/system/imports", nil, map[string]string{"Content-Type": w.FormDataContentType()})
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

func TestB0SystemImportPictures(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	_, g, b := importAdmin(t, db)
	pack, err := os.ReadFile("../../apps/web/public/templates/manager-pictures.zip")
	must(t, err)
	book, external, err := batch.ReadEntryBundle(pack, true)
	must(t, err)
	local := provision(t, g, "OTHER", "director")
	uploadImport(t, local.browser, "表.zip", pack, nil, "all", "", 403)
	submit := func(name string, data []byte, scope, digest string) administration.ImportResult {
		t.Helper()
		result := uploadImport(t, b, name, data, nil, scope, digest, 200)
		if len(result.Issues) != 0 {
			t.Fatalf("unexpected import issues: %+v", result.Issues)
		}
		return result
	}
	preview := submit("表.xlsx", book, "all", "")
	if preview.PendingAttendance != 3 || preview.Digest == "" {
		t.Fatal("the standalone workbook must supply both embedded images for the first lesson only")
	}
	var photoName string
	for _, row := range preview.Rows {
		if row.Sheet != "授课" || row.Row != 5 {
			if len(row.Attachments) != 0 {
				t.Fatal("thumbnail appeared on an unrelated row")
			}
			continue
		}
		if len(row.Attachments) != 2 || row.Attachments[0].Kind != "proof" || row.Attachments[1].Kind != "attendance" {
			t.Fatal("two different pieces of evidence must be available on the same row")
		}
		for _, file := range row.Attachments {
			im, err := jpeg.Decode(bytes.NewReader(file.Thumbnail))
			must(t, err)
			if !file.Embedded || im.Bounds().Dx() >= 816 {
				t.Fatal("not an embedded thumbnail")
			}
		}
		photoName = row.Attachments[1].Name
	}
	if photoName == "" {
		t.Fatal("no first lesson preview")
	}
	conflict := uploadImport(t, b, "表.xlsx", book, map[string][]byte{photoName: external["02.png"]}, "all", "", 200)
	if len(conflict.Issues) == 0 || conflict.Issues[0].Row != 5 || conflict.Digest == "" || conflict.Created != preview.Created || conflict.PendingAttendance != 4 {
		t.Fatal("conflicting attendance screenshot should be omitted without blocking the roster")
	}
	for _, row := range conflict.Rows {
		if row.Sheet == "授课" && row.Row == 5 && (len(row.Attachments) != 1 || row.Attachments[0].Kind != "proof" || !row.Attachments[0].Embedded) {
			t.Fatal("only the unambiguous embedded lesson proof should remain")
		}
	}
	zipPlan := submit("表.zip", pack, "all", "")
	if zipPlan.PendingAttendance != 0 || zipPlan.Digest == "" {
		t.Fatal("ZIP attachments were not matched")
	}
	// Even the same extracted files must not be substituted for a signed ZIP.
	uploadImport(t, b, "表.xlsx", book, external, "all", zipPlan.Digest, 409)
	var count int
	must(t, db.QueryRow(ctx, `SELECT count(*) FROM private_files`).Scan(&count))
	if count != 0 {
		t.Fatal("preview persisted attachments")
	}
	receipt := submit("表.xlsx", book, "all", preview.Digest)
	if receipt.BatchID == "" || receipt.PendingAttendance != 3 {
		t.Fatal("direct workbook did not persist the embedded evidence")
	}
	for _, row := range receipt.Rows {
		if len(row.Attachments) != 0 {
			t.Fatal("commit response must not duplicate private previews")
		}
	}
	add := submit("表.zip", pack, "lessons", "")
	if add.Supplemented != 3 || add.Created != 0 || add.Digest == "" {
		t.Fatal("expected ZIP to supplement only the three missing screenshots")
	}
	updated := submit("表.zip", pack, "lessons", add.Digest)
	if updated.Supplemented != 3 || updated.BatchID == "" {
		t.Fatal("supplements were not saved")
	}
	again := submit("表.zip", pack, "lessons", "")
	if again.Skipped != 4 || again.Digest != "" || again.PendingAttendance != 0 {
		t.Fatal("replay must not duplicate a class or a charge")
	}
	var correct bool
	sum := sha256.Sum256(external["02.png"])
	must(t, db.QueryRow(ctx, `SELECT count(*)=4 AND sum(l.entry_fee)=696.68 AND count(l.proof_file_id)=1 AND
	 count(l.attendance_file_id)=4 AND bool_or(i.reference='demo-l02' AND f.sha256=$1) AND
	 bool_or(i.reference='demo-l01' AND f.filename=$2 AND p.sha256<>f.sha256 AND p.workflow_resource_id=l.student_id)
	 FROM edu_recorded_lessons l JOIN edu_lesson_imports i ON l.id=i.lesson_id
	 JOIN private_files f ON f.id=l.attendance_file_id LEFT JOIN private_files p ON p.id=l.proof_file_id`, sum[:], photoName).Scan(&correct))
	if !correct {
		t.Fatal("original images, student/lesson associations or total fees changed")
	}
}

func importAdmin(t *testing.T, db *pgx.Conn) (account, *httptest.Server, *browser) {
	t.Helper()
	ctx := t.Context()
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
	return owner, g, b
}

func TestB0SystemImports(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	owner, g, b := importAdmin(t, db)
	const route = "/system/imports"
	local := provision(t, g, "OTHER", "director")
	local.call(t, "POST", route, nil, nil, 415)
	provision(t, g, "OTHER", "teacher").call(t, "POST", route, nil, nil, 403)
	b.call(t, "POST", route, nil, map[string]string{"X-CSRF-Token": ""}, 403)
	b.call(t, "POST", route, map[string]string{"scope": "all"}, nil, 415)
	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../apps/web/public/templates/manager-" + file + ".xlsx")
		must(t, err)
		return data
	}
	upload := func(b *browser, workbook []byte, files map[string][]byte, scope, digest string, want int) administration.ImportResult {
		t.Helper()
		return uploadImport(t, b, "导入.xlsx", workbook, files, scope, digest, want)
	}
	post := func(workbook []byte, files map[string][]byte, scope, digest string, want int) administration.ImportResult {
		t.Helper()
		return upload(b, workbook, files, scope, digest, want)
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
		t.Fatalf("optional screenshot status was lost: %+v", missing)
	}
	if before := post(sample, nil, "lessons", "", 200); len(before.Issues) != 4 || before.Issues[0].Field != "学号" || before.Skipped != 4 || before.Digest != "" {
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
	if len(bad.Issues) != 1 || bad.Issues[0].Row != 8 || bad.Issues[0].Field != "参会时间截图文件名" || bad.Digest == "" || bad.Created != 25 || bad.PendingAttendance != 1 {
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
	t.Run("unique and duplicate employee names", func(t *testing.T) {
		blank := read("import")
		book := func(rows ...[]string) []byte { return managerRoster(t, blank, map[int][][]string{3: rows}) }
		first := []string{"", "何明", "OTHER", "", "学管"}
		second := []string{"A-22", "何明", "OTHER", "", "学管"}
		for _, pairs := range [][][]string{{first, second}, {second, first}, {first, first}} {
			report := post(book(pairs...), nil, "roster", "", 200)
			if len(report.Issues) != 1 || report.Issues[0].Row != 6 || !strings.Contains(report.Issues[0].Message, "第 5 行重名") || report.Digest != "" {
				t.Fatalf("ambiguous worksheet: %+v", report.Issues)
			}
		}
		collision := post(book([]string{"", "示例教务甲", "DEMO-D", "教务专员", "教务"}), nil, "roster", "", 200)
		if len(collision.Issues) != 1 || !strings.Contains(collision.Issues[0].Message, "重名") || collision.Digest != "" {
			t.Fatal("implicit name claimed an existing explicit account")
		}
		localBook := managerRoster(t, blank, map[int][][]string{3: {first, {"", "赵青", "OTHER", "", "课任老师", "", "论文"}}, 4: {{"O-01", "本部学员", "OTHER", "", "何明"}}, 5: {{"2026-11-03", "本部学员", "论文指导", "论文", "", "47", "", "", "", "", "OTHER", "赵青", "O-01", "O-L01"}}})
		plan := upload(local.browser, localBook, nil, "all", "", 200)
		if plan.Created != 4 || plan.Digest == "" {
			t.Fatalf("director's name-only roster preview: %+v", plan.Issues)
		}
		sql(`SELECT NOT EXISTS(SELECT FROM users WHERE display_name IN ('何明','赵青'))`)
		result := upload(local.browser, localBook, nil, "all", plan.Digest, 200)
		if result.Created != 4 || result.BatchID == "" {
			t.Fatalf("director roster commit: %+v", result.Issues)
		}
		sql(`SELECT count(*)=1 FROM edu_lesson_facts l JOIN acq_students s ON s.id=l.student_id JOIN users t ON t.id=l.teacher_id
		 JOIN edu_plan_scope p ON p.student_id=s.id JOIN users a ON a.id=p.advisor_id
		 WHERE s.student_code='O-01' AND a.display_name='何明' AND t.display_name='赵青' AND l.entry_binding_id=$1`, local.grant)
		if replay := upload(local.browser, localBook, nil, "all", "", 200); replay.Skipped != 4 || replay.Digest != "" {
			t.Fatal("reimport must not generate extra accounts or lessons")
		}
		upload(local.browser, sample, nil, "all", "", 403)
		upload(local.browser, book([]string{"BANK", "审核", "OTHER", "", "财务"}), nil, "roster", "", 403)
		upload(local.browser, managerRoster(t, blank, map[int][][]string{4: {{"O-02", "越界关联", "OTHER", "", "", "DEMO-S02"}}}), nil, "roster", "", 403)
		sql(`SELECT NOT EXISTS(SELECT FROM acq_students WHERE student_code='O-02')`)
		var uid, number string
		must(t, db.QueryRow(ctx, `SELECT u.id::text,i.normalized FROM users u JOIN login_identifiers i ON i.user_id=u.id WHERE u.display_name='何明'`).Scan(&uid, &number))
		pw := nonce(t)
		accountCmd(t, pw+"\n", "reset", "--identifier", number)
		newBrowser(t, g).login(t, account{UserID: uid, Identifier: "  何明 "}, pw, "")
		unique := post(book(second), nil, "roster", "", 200)
		if unique.Digest == "" || len(unique.Rows) != 1 || !unique.Rows[0].DuplicateName {
			t.Fatal("explicit alternative identifier must warn about name collision")
		}
		post(book(second), nil, "roster", unique.Digest, 200)
		newBrowser(t, g).call(t, "POST", "/sessions", map[string]string{"identifier": "何明", "password": pw}, nil, 401)
		newBrowser(t, g).login(t, account{UserID: uid, Identifier: number}, pw, "")
		ambiguous := post(managerRoster(t, blank, map[int][][]string{4: {{"O-03", "重名关联", "OTHER", "", "何明"}}}), nil, "roster", "", 200)
		if len(ambiguous.Issues) != 1 || ambiguous.Issues[0].Field != "学管登录标识" || !strings.Contains(ambiguous.Issues[0].Message, "重名") {
			t.Fatal("ambiguous employee was assigned")
		}
	})
}
