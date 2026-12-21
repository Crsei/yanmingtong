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
	missing := post(sample, nil, "all", "", 200)
	if len(missing.Issues) != 4 || missing.Issues[0].Sheet != "授课" || missing.Issues[0].Row != 5 || missing.Issues[0].Field != "参会时间截图文件名" || missing.Digest != "" {
		t.Fatalf("missing screenshots: %+v", missing.Issues)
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
	receipt := post(sample, files, "all", plan.Digest, 200)
	if receipt.Created != 25 || receipt.BatchID == "" || receipt.Digest != "" {
		t.Fatalf("commit: %+v", receipt)
	}
	sql(`SELECT count(*)=16 AND bool_and(u.must_change_password) FROM role_bindings b JOIN departments d ON d.id=b.department_id JOIN users u ON u.id=b.user_id WHERE d.code LIKE 'DEMO-%'`)
	sql(`SELECT count(*)=2 AND count(s.sales_binding_id)=1 AND count(DISTINCT s.blogger_binding_id)=2 AND bool_and(p.advisor_binding_id IS NOT NULL AND sales.department_id IS DISTINCT FROM s.department_id AND blog.department_id<>s.department_id) FROM acq_students s JOIN edu_plans p ON p.student_id=s.id LEFT JOIN role_bindings sales ON sales.id=s.sales_binding_id JOIN role_bindings blog ON blog.id=s.blogger_binding_id`)
	sql(`SELECT count(*)=4 AND sum(l.minutes)=209 AND sum(l.entry_fee)=696.68 AND count(l.started_at)=1 AND bool_and(l.started_at IS NULL OR l.started_at='2026-11-04 20:56:00+08' AND l.ended_at='2026-11-04 21:55:00+08') AND bool_and(k.user_id=$1 AND f.workflow_resource_id=l.student_id AND f.verified_department_id=s.department_id AND f.purpose='lesson_evidence') FROM edu_lesson_facts l JOIN acq_students s ON s.id=l.student_id JOIN private_files f ON f.id=l.attendance_file_id JOIN file_upload_keys k ON k.id=f.id`, owner.UserID)
	sql(`SELECT count(*)=1 AND bool_and(actor_id=$1 AND object_id=$2) FROM audit_log WHERE action='batch.import'`, owner.UserID, receipt.BatchID)
	sql(`SELECT NOT EXISTS(SELECT FROM fin_claims) AND NOT EXISTS(SELECT FROM acq_contracts)`)
	repeated := post(sample, files, "all", "", 200)
	if repeated.Skipped != 25 || repeated.Created != 0 || repeated.Digest != "" {
		t.Fatalf("duplicate rows were not skipped: %+v", repeated)
	}
	files["04.png"] = files["03.png"]
	conflict := post(sample, files, "all", "", 200)
	if len(conflict.Issues) != 1 || conflict.Issues[0].Field != "课次编号" || conflict.Issues[0].Row != 8 {
		t.Fatalf("changed original: %+v", conflict.Issues)
	}
	sql(`SELECT (SELECT count(*) FROM edu_lesson_imports)=4 AND (SELECT count(*) FROM private_files)=4 AND (SELECT count(*) FROM edu_lesson_facts)=4`)
}
