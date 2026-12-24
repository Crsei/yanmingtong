//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"testing"

	"yanmingtong/backend/internal/administration"
)

func TestB4NonHourlyRecords(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	_, g, admin := importAdmin(t, db)
	teacher := provision(t, g, "LOCAL", "teacher")
	peer := provision(t, g, "LOCAL", "teacher")
	director := provision(t, g, "LOCAL", "director")
	finance := provision(t, g, "LOCAL", "finance")
	foreign := provision(t, g, "AWAY", "finance")
	const route = "/non-hourly-records"
	type fields = map[string]string
	list := func(b *browser, query string) administration.NonHourlyPage {
		t.Helper()
		return decodeB1[administration.NonHourlyPage](t, b.call(t, "GET", route+query, nil, nil, 200))
	}
	create := func(b *browser, in fields) administration.NonHourlyRecord {
		t.Helper()
		return decodeB1[administration.NonHourlyRecord](t, b.call(t, "POST", route, in, nil, 201))
	}
	assertSQL := func(query string, args ...any) {
		t.Helper()
		var ok bool
		must(t, db.QueryRow(ctx, query, args...).Scan(&ok))
		if !ok {
			t.Fatalf("non-hourly invariant: %s", query)
		}
	}
	in := fields{"period": "2026-11", "category": "  项目津贴  ", "content": "十一月补贴", "amount": "1234.50"}
	newBrowser(t, g).call(t, "GET", route, nil, nil, 401)
	teacher.call(t, "POST", route, in, fields{"X-CSRF-Token": ""}, 403)
	admin.call(t, "POST", route, in, nil, 422)
	finance.call(t, "POST", route, in, nil, 403)
	for field, invalid := range map[string]string{"amount": "0.00", "period": "2026-02-29", "category": "津\t贴", "proofUrl": "https://user:pass@example.org/proof"} {
		prior := in[field]
		in[field] = invalid
		teacher.call(t, "POST", route, in, nil, 422)
		if prior == "" {
			delete(in, field)
		} else {
			in[field] = prior
		}
	}
	in["employeeId"] = peer.grant
	teacher.call(t, "POST", route, in, nil, 403)
	delete(in, "employeeId")
	first := create(teacher.browser, in)
	if first.Period != "2026-11" || first.Category != "项目津贴" || first.Reference == "" || first.State != "pending" || first.CanReview || first.Subject != "" || first.ProofFileID != "" || first.AttendanceFileID != "" || first.ProofURL != "" {
		t.Fatalf("monthly record with no student or evidence: %+v", first)
	}
	in["amount"] = "1234.5"
	teacher.call(t, "POST", route, in, nil, 409)
	if len(list(peer.browser, "").Items) != 0 || len(list(foreign.browser, "").Items) != 0 {
		t.Fatal("employee or department isolation failed")
	}
	finance.call(t, "GET", route+"?department=AWAY", nil, nil, 403)
	director.call(t, "GET", route+"?department=AWAY", nil, nil, 403)
	in["department"], in["employeeId"] = "AWAY", foreign.grant
	director.call(t, "POST", route, in, nil, 403)
	in["department"] = "LOCAL"
	admin.call(t, "POST", route, in, nil, 422)
	in["employeeId"] = teacher.grant
	admin.call(t, "POST", route, in, nil, 409)
	review := route + "/" + first.ID + "/review"
	verify := fields{"decision": "verify"}
	newBrowser(t, g).call(t, "POST", review, verify, nil, 401)
	teacher.call(t, "POST", review, verify, nil, 403)
	admin.call(t, "POST", review, verify, nil, 403)
	foreign.call(t, "POST", review, verify, nil, 404)
	self := teacher.addRole(t, g, "LOCAL", "finance")
	if list(self.browser, "").Items[0].CanReview || !list(finance.browser, "").Items[0].CanReview {
		t.Fatal("review eligibility followed the binding instead of account independence")
	}
	self.call(t, "POST", review, verify, nil, 403)
	finance.call(t, "POST", review, verify, fields{"X-CSRF-Token": ""}, 403)
	verified := decodeB1[administration.NonHourlyRecord](t, finance.call(t, "POST", review, verify, nil, 200))
	if verified.State != "verified" || verified.CanReview || list(teacher.browser, "").Items[0].State != "verified" {
		t.Fatalf("review without evidence: %+v", verified)
	}
	finance.call(t, "POST", review, fields{"decision": "reject"}, nil, 409)
	assertSQL(`SELECT count(*)=2 AND bool_and(CASE action WHEN 'non_hourly.create' THEN actor_id=$2 AND binding_id=$3
 WHEN 'non_hourly.verify' THEN actor_id=$4 AND binding_id=$5 ELSE false END) FROM audit_log WHERE object_id=$1`, first.ID, teacher.UserID, teacher.grant, finance.UserID, finance.grant)
	for _, stmt := range []string{`UPDATE fin_non_hourly_records SET amount=1`, `DELETE FROM fin_non_hourly_reviews`} {
		if _, err := db.Exec(ctx, stmt); err == nil {
			t.Fatal("mutable non-hourly history")
		}
	}

	t.Run("attachment ownership and independent rejection", func(t *testing.T) {
		pdf := b4File(t, teacher)
		photo := studyPhoto(t, teacher.browser, teacher.dept, "finance_evidence", teacher.UserID)
		data := fields{"period": "2026-11-23", "subject": "田野项目", "category": "报销", "content": "车费", "amount": "55", "proofFileId": pdf}
		peer.call(t, "POST", route, data, nil, 404)
		data["attendanceFileId"] = pdf
		teacher.call(t, "POST", route, data, nil, 422)
		data["proofFileId"], data["attendanceFileId"] = photo, pdf
		teacher.call(t, "POST", route, data, nil, 422)
		data["proofFileId"], data["attendanceFileId"] = pdf, photo
		record := create(teacher.browser, data)
		if record.Subject != "田野项目" || record.ProofFileID != pdf || record.AttendanceFileID != photo {
			t.Fatal("evidence was not bound to the submitted project")
		}
		peer.call(t, "GET", "/files/"+pdf+"/access", nil, nil, 404)
		foreign.call(t, "GET", "/files/"+pdf+"/access", nil, nil, 404)
		finance.call(t, "GET", "/files/"+pdf+"/access", nil, nil, 200)
		page := list(director.browser, "?limit=1")
		if len(page.Items) != 1 || page.Items[0].ID != record.ID || page.NextCursor == "" || list(director.browser, "?cursor="+page.NextCursor).Items[0].ID != first.ID {
			t.Fatal("non-hourly cursor omitted or repeated a record")
		}
		decision := fields{"decision": "reject", "reason": "凭证项目不一致"}
		b4Race(t, finance, route+"/"+record.ID+"/review", decision, decision, 200)
		got := list(teacher.browser, "").Items[0]
		if got.State != "rejected" || got.Reason != decision["reason"] || got.CanReview {
			t.Fatalf("missing review decision: %+v", got)
		}
	})

	t.Run("manager and preview", func(t *testing.T) {
		in["reference"] = "NOV-ALTERNATE"
		record := create(director.browser, in)
		alternate := director.addRole(t, g, "LOCAL", "finance")
		alternate.call(t, "POST", route+"/"+record.ID+"/review", verify, nil, 403)
		director.call(t, "POST", "/system/workspace", fields{"departmentId": director.dept, "role": "finance", "bindingId": finance.grant}, nil, 204)
		director.call(t, "GET", route, nil, nil, 403)
	})

	t.Run("dry run and replay", func(t *testing.T) {
		blank, err := os.ReadFile("../../apps/web/public/templates/manager-import.xlsx")
		must(t, err)
		_, photo := studyImage(t, teacher.dept, "finance_evidence", teacher.UserID)
		files := map[string][]byte{"time.png": photo, "bill.pdf": []byte(originalText)}
		monthly := []string{"2026-12", "", "十二月工资", "工资", "", "", "", "6300.20", "", "", "LOCAL", teacher.Identifier}
		project := []string{"2026-12-02", "咨询项目甲", "咨询费", "聊单咨询", "", "", "", "100", "https://example.org/consult", "time.png", "LOCAL", teacher.Identifier, "", "consult-1", "", "bill.pdf"}
		upload := func(digest string, attachments map[string][]byte) administration.ImportResult {
			t.Helper()
			book := managerRoster(t, blank, map[int][][]string{5: {monthly, project}})
			return uploadImport(t, admin, "非课时.xlsx", book, attachments, "lessons", digest, 200)
		}
		plan := upload("", files)
		if plan.Created != 2 || plan.Digest == "" || plan.PendingAttendance != 0 {
			t.Fatalf("dry run: %+v", plan.Issues)
		}
		assertSQL(`SELECT NOT EXISTS(SELECT FROM fin_non_hourly_records WHERE period LIKE '2026-12%') AND (SELECT count(*)=2 FROM private_files)`)
		if saved := upload(plan.Digest, files); saved.Created != 2 || saved.BatchID == "" {
			t.Fatalf("import: %+v", saved.Issues)
		}
		if again := upload("", files); again.Skipped != 2 || again.Digest != "" {
			t.Fatalf("not idempotent: %+v", again.Issues)
		}
		assertSQL(`SELECT count(*)=2 AND bool_and(employee_id=$1) AND count(proof_file_id)=1 AND count(attendance_file_id)=1 FROM fin_non_hourly_records WHERE period LIKE '2026-12%'`, teacher.UserID)
		if !bytes.Contains(teacher.call(t, "GET", route, nil, nil, 200).data, []byte("咨询项目甲")) {
			t.Fatal("employee could not read project imported by administrator")
		}
		conflict := func(attachments map[string][]byte) {
			t.Helper()
			if result := upload("", attachments); len(result.Issues) == 0 || result.Digest != "" {
				t.Fatal("changed original was accepted")
			}
		}
		monthly[7] = "6301"
		conflict(files)
		monthly[7] = "6300.20"
		for column, value := range map[int]string{3: "报销", 7: "101", 11: peer.Identifier} {
			old := project[column]
			project[column] = value
			conflict(files)
			project[column] = old
		}
		project[9], project[15] = "", ""
		conflict(nil)
		assertSQL(`SELECT count(*)=4 FROM private_files`)
	})
	assertSQL(`SELECT NOT EXISTS(SELECT FROM acq_students) AND NOT EXISTS(SELECT FROM edu_services)
 AND NOT EXISTS(SELECT FROM edu_lesson_facts) AND NOT EXISTS(SELECT FROM fin_claims)
 AND NOT EXISTS(SELECT FROM fin_settlements) AND NOT EXISTS(SELECT FROM fin_payments)`)
}
