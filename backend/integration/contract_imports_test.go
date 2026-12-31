//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/finance"
)

func TestB0ContractImports(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	_, g, admin := importAdmin(t, db)
	sales := provision(t, g, "SALES", "sales")
	blog := provision(t, g, "SALES", "blogger")
	local := provision(t, g, "DESIGN", "sales")
	head := provision(t, g, "DESIGN", "director")
	fin := provision(t, g, "DESIGN", "finance")
	remote := provision(t, g, "FIN", "finance")
	student := func(dept, code, name string) {
		t.Helper()
		admin.call(t, "POST", "/system/admin/student", map[string]any{"data": map[string]string{"department": dept, "code": code, "name": name}}, nil, 204)
	}
	student("DESIGN", "001", "同名")
	student("DESIGN", "002", "同名")
	student("DESIGN", "003", "小林")
	student("SALES", "003", "小林")
	var original, plan string
	must(t, db.QueryRow(ctx, `SELECT s.id,p.lead_id FROM acq_students s JOIN edu_plans p ON p.student_id=s.id WHERE s.student_code='001'`).Scan(&original, &plan))
	blank, err := os.ReadFile("../../apps/web/public/templates/manager-contracts.xlsx")
	must(t, err)
	book := func(contracts, receipts [][]string) []byte {
		return managerRoster(t, blank, map[int][][]string{2: contracts, 3: receipts})
	}
	files := map[string][]byte{}
	for _, name := range []string{"A.pdf", "B.pdf", "1.pdf", "2.pdf"} {
		files[name] = []byte("%PDF-1.4\n" + name + "\n%%EOF")
	}
	one := map[string][]byte{"A.pdf": files["A.pdf"]}
	preview := func(data []byte, evidence map[string][]byte) administration.ImportResult {
		return uploadImport(t, admin, "合同.xlsx", data, evidence, "contracts", "", 200)
	}
	a := []string{"HT01", "DESIGN", "001", "同名", sales.Identifier, "2026-01-01", "12000", "CNY", "作品集", "小红书", blog.Identifier, "甲公司", "王同学", "A.pdf"}
	b := []string{"HT02", "DESIGN", "", "小林", local.Identifier, "2026-03-01", "800", "", "论文", "", "", "", "", "B.pdf"}
	pay := []string{"R1", "HT01", "2026-01-15", "3000", "对公", "测试单位", "2026-06-01", "1.pdf"}
	paid := []string{"R2", "HT01", "2026-04-03", "9000", "对私", "测试单位", "", "2.pdf"}
	data := book([][]string{a, b}, [][]string{pay, paid})
	uploadImport(t, head.browser, "合同.xlsx", data, files, "contracts", "", 403)
	for _, tc := range []struct {
		col            int
		value, message string
	}{
		{2, "", "同名学生"}, {2, "999", "找不到该学生"}, {3, "小林", "不一致"}, {1, "SALES", "找不到该学生"},
		{4, blog.Identifier, "岗位"}, {10, sales.Identifier, "岗位"}, {13, "不存在.pdf", "附件"},
	} {
		row := append([]string(nil), a...)
		row[tc.col] = tc.value
		report := preview(book([][]string{row}, nil), one)
		if report.Digest != "" || len(report.Issues) == 0 || !strings.Contains(report.Issues[0].Message, tc.message) {
			t.Fatalf("column %d: %+v", tc.col, report)
		}
	}
	bad := append([]string(nil), paid...)
	bad[3] = "9001"
	invalid := preview(book([][]string{a, b}, [][]string{pay, bad}), files)
	if invalid.Digest != "" || len(invalid.Issues) == 0 || invalid.Issues[0].Sheet != "收款" {
		t.Fatalf("overpayment must block whole batch: %+v", invalid)
	}
	p := preview(data, files)
	if p.Created != 4 || len(p.Issues) != 0 || p.Digest == "" || !strings.Contains(p.Rows[0].Summary, "王同学") {
		t.Fatalf("preview: %+v", p)
	}
	var pristine bool
	must(t, db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM acq_contracts) AND NOT EXISTS(SELECT FROM private_files) AND NOT EXISTS(SELECT FROM acq_students WHERE sales_id IS NOT NULL)`).Scan(&pristine))
	if !pristine {
		t.Fatal("preview changed data")
	}
	files["1.pdf"], files["2.pdf"] = files["2.pdf"], files["1.pdf"]
	uploadImport(t, admin, "合同.xlsx", data, files, "contracts", p.Digest, 409)
	files["1.pdf"], files["2.pdf"] = files["2.pdf"], files["1.pdf"]
	result := uploadImport(t, admin, "合同.xlsx", data, files, "contracts", p.Digest, 200)
	if result.Created != 4 || result.BatchID == "" {
		t.Fatalf("commit: %+v", result)
	}
	var ok bool
	must(t, db.QueryRow(ctx, `SELECT (SELECT count(*)=4 FROM acq_students) AND (SELECT count(*)=4 FROM edu_plans)
 AND (SELECT count(*)=4 FROM acq_academic_intakes) AND (SELECT count(*)=2 FROM acq_finance_intakes)
 AND EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports h ON h.contract_id=c.id JOIN acq_leads l ON l.id=c.lead_id
 WHERE h.contract_number='HT01' AND c.student_id=$1 AND c.lead_id=$2 AND c.binding_id=$3 AND c.department_id=$4 AND h.blogger_binding_id=$5
 AND h.intermediary='甲公司' AND h.referrer='王同学' AND l.source='小红书')
 AND EXISTS(SELECT FROM acq_contracts c JOIN acq_students s ON s.id=c.student_id JOIN acq_contract_imports h ON c.id=h.contract_id
 WHERE h.contract_number='HT02' AND c.binding_id=$6 AND s.department_id=$4 AND s.student_code='003' AND h.blogger_binding_id IS NULL)
 AND (SELECT count(*)=2 FROM fin_receipts)`, original, plan, sales.grant, local.dept, blog.grant, local.grant).Scan(&ok))
	if !ok {
		t.Fatal("contract link, direct enrollment or attribution lost")
	}
	if again := preview(data, files); again.Skipped != 4 || again.Digest != "" || len(again.Issues) != 0 {
		t.Fatalf("replay: %+v", again)
	}
	changed := append([]string(nil), a...)
	changed[6] = "13000"
	if conflict := preview(book([][]string{changed}, nil), one); conflict.Digest != "" || len(conflict.Issues) == 0 {
		t.Fatal("overwrote contract")
	}
	leads := pageB1[acquisition.Lead](t, sales, "/sales/leads")
	if len(leads.Items) != 1 || leads.Items[0].ID != plan || leads.Items[0].OriginalFileID != "" || leads.Items[0].ContractNumber != "HT01" {
		t.Fatalf("cross-department sales list: %+v", leads)
	}
	sales.call(t, "GET", "/sales/leads/"+plan, nil, nil, 200)
	local.call(t, "GET", "/sales/leads/"+plan, nil, nil, 404)
	// Historical sales grants may edit the customer, without transferring the
	// contract or granting department access to another salesperson.
	edit := acquisition.LeadEdit{ExpectedVersion: leads.Items[0].Version, FollowStatus: "暂缓跟进", Profile: leads.Items[0].LeadInput}
	edit.Profile.Phone = "13800000123"
	edit.Profile.Note = "约定下周回访"
	local.call(t, "PUT", "/sales/leads/"+plan, edit, nil, 404)
	updated := decodeB1[acquisition.Lead](t, sales.call(t, "PUT", "/sales/leads/"+plan, edit, nil, 200))
	if !updated.Signed || updated.Status != "已签单" || updated.FollowStatus != "暂缓跟进" || updated.Phone != edit.Profile.Phone ||
		updated.ContractNumber != "HT01" || updated.OriginalFileID != "" || updated.StudentID != "" {
		t.Fatal("editing a historical customer changed contract access or lost the follow-up")
	}
	sales.call(t, "PUT", "/sales/leads/"+plan, edit, nil, 409)
	edit.ExpectedVersion = updated.Version
	edit.Profile.ResponsibleID = local.UserID
	sales.call(t, "PUT", "/sales/leads/"+plan, edit, nil, 422)
	sales.call(t, "GET", "/students/"+original+"/contracts", nil, nil, 404)
	intakes := pageB1[acquisition.FinanceIntake](t, fin, "/finance/contract-intakes")
	if len(intakes.Items) != 2 {
		t.Fatal("finance did not receive both contracts")
	}
	for _, item := range intakes.Items {
		if item.ContractNumber != "HT01" {
			continue
		}
		if item.ReceiptStatus != "received" || !bytes.Equal(fin.call(t, "GET", "/files/"+item.OriginalFileRef+"/access", nil, nil, 200).data, files["A.pdf"]) {
			t.Fatal("contract or receipt status lost")
		}
		sales.call(t, "GET", "/files/"+item.OriginalFileRef+"/access", nil, nil, 404)
		payments := decodeB1[finance.ReceiptList](t, fin.call(t, "GET", "/finance/contracts/"+item.ContractID+"/receipts", nil, nil, 200))
		b4Amount(t, payments.Received, "12000")
		if len(payments.Items) != 2 {
			t.Fatal("missing installment")
		}
		fin.call(t, "GET", "/files/"+payments.Items[0].EvidenceID+"/access", nil, nil, 200)
	}
	totals := decodeB1[finance.SharedDepartments](t, remote.call(t, "GET", "/finance/shared-departments", nil, nil, 200))
	if len(totals.Totals) != 1 {
		t.Fatal("missing company totals")
	}
	b4Amount(t, totals.Totals[0].Receivable, "12800")
	b4Amount(t, totals.Totals[0].Outstanding, "800")
	// A second plan is intentional only for a new signing on the same student.
	a[0] = "HT03"
	a[13] = "续签.pdf"
	extra := map[string][]byte{"续签.pdf": []byte(originalText)}
	renewal := book([][]string{a}, nil)
	p = preview(renewal, extra)
	if p.Digest == "" {
		t.Fatalf("renewal: %+v", p)
	}
	uploadImport(t, admin, "合同.xlsx", renewal, extra, "contracts", p.Digest, 200)
	must(t, db.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT lead_id)=2 FROM acq_contracts WHERE student_id=$1`, original).Scan(&ok))
	if !ok {
		t.Fatal("renewal failed to reuse student")
	}
}

func TestB0ContractImportAccess(t *testing.T) {
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	owner, g, admin := importAdmin(t, db)
	blogger := provision(t, g, "SALES", "blogger")
	sales := provision(t, g, "SALES", "sales")
	manager := provision(t, g, "SALES", "director")
	business := provision(t, g, "DESIGN", "director")
	fin := provision(t, g, "FIN", "finance")
	head := provision(t, g, "FIN", "director")
	const permission = "/me/contract-import-access"
	const change = "/system/admin/contractAccess"
	check := func(b *browser, allowed bool) {
		t.Helper()
		if decodeB1[bool](t, b.call(t, "GET", permission, nil, nil, 200)) != allowed {
			t.Fatalf("unexpected contract import permission, expected %t", allowed)
		}
	}
	check(admin, true)
	check(blogger.browser, false)
	check(manager.browser, false)
	check(sales.browser, false)
	check(fin.browser, true)
	check(head.browser, true)
	admin.call(t, "POST", "/system/admin/student", fields{"data": fields{"department": "DESIGN", "code": "X01", "name": "跨部门学员"}}, nil, 204)
	blank, err := os.ReadFile("../../apps/web/public/templates/manager-contracts.xlsx")
	must(t, err)
	contract := []string{"X-001", "DESIGN", "X01", "", sales.Identifier, "2026-03-01", "500", "CNY", "论文", "宣发", blogger.Identifier, "", "", "X.pdf"}
	book := managerRoster(t, blank, map[int][][]string{2: {contract}})
	files := map[string][]byte{"X.pdf": []byte(originalText)}
	upload := func(b *browser, digest string, status int) administration.ImportResult {
		t.Helper()
		return uploadImport(t, b, "X.xlsx", book, files, "contracts", digest, status)
	}
	for _, who := range []member{blogger, manager, sales} {
		upload(who.browser, "", 403)
	}
	for _, who := range []member{fin, head} {
		if p := upload(who.browser, "", 200); p.Created != 1 || p.Digest == "" {
			t.Fatalf("finance cannot preview contract: %+v", p)
		}
	}
	set := func(actor *browser, who member, revision int, enabled bool, status int) {
		t.Helper()
		var version int64
		must(t, db.QueryRow(ctx, `SELECT version FROM users WHERE id=$1`, who.UserID).Scan(&version))
		actor.call(t, "POST", change, fields{"data": fields{"id": who.UserID, "version": version, "binding": who.grant, "revision": revision, "enabled": enabled}}, nil, status)
	}
	set(manager.browser, blogger, 0, true, 403)
	set(blogger.browser, blogger, 0, true, 403)
	set(admin, fin, 0, false, 204)
	check(fin.browser, false)
	upload(fin.browser, "", 403)
	fin.call(t, "GET", "/finance/shared-departments", nil, nil, 200)
	set(admin, blogger, 0, true, 204)
	set(admin, blogger, 0, false, 409)
	check(blogger.browser, true)
	// A department manager must not take over a newly company-authorized login.
	manager.call(t, "POST", "/system/admin/reset", fields{"data": fields{"id": blogger.UserID, "version": 1, "password": nonce(t)}}, nil, 403)
	other := blogger.addRole(t, g, "SALES", "editor")
	check(other.browser, false)
	upload(other.browser, "", 403)
	check(blogger.browser, true)
	for _, path := range []string{"/finance/shared-departments", "/finance/contract-intakes", "/system/overview", "/system/admin/people"} {
		blogger.call(t, "GET", path, nil, nil, 403)
	}
	uploadImport(t, blogger.browser, "表.xlsx", book, nil, "roster", "", 403)
	receipt := []string{"R1", "X-001", "2026-03-01", "500", "对公", "测试单位", "", "R.pdf"}
	mixed := managerRoster(t, blank, map[int][][]string{2: {contract}, 3: {receipt}})
	uploadImport(t, blogger.browser, "表.xlsx", mixed, files, "contracts", "", 403)
	uploadImport(t, head.browser, "表.xlsx", mixed, files, "contracts", "", 403)
	manager.call(t, "POST", "/system/workspace", fields{"departmentId": blogger.dept, "role": "blogger", "bindingId": blogger.grant}, nil, 204)
	manager.csrf = decodeB1[struct{ CSRFToken string }](t, manager.call(t, "GET", "/me", nil, nil, 200)).CSRFToken
	check(manager.browser, false)
	upload(manager.browser, "", 403)
	manager.call(t, "DELETE", "/system/workspace", nil, nil, 204)
	p := upload(blogger.browser, "", 200)
	if p.Digest == "" || p.Created != 1 {
		t.Fatalf("authorized preview failed: %+v", p)
	}
	set(admin, blogger, 1, false, 204)
	check(blogger.browser, false)
	upload(blogger.browser, p.Digest, 403)
	set(admin, blogger, 2, true, 204)
	upload(blogger.browser, p.Digest, 409)
	var clean bool
	must(t, db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM acq_contracts) AND NOT EXISTS(SELECT FROM private_files)`).Scan(&clean))
	if !clean {
		t.Fatal("revoked confirmation left an original or a contract")
	}
	p = upload(blogger.browser, "", 200)
	if result := upload(blogger.browser, p.Digest, 200); result.BatchID == "" || result.Created != 1 {
		t.Fatalf("employee commit: %+v", result)
	}
	var original string
	var credited bool
	must(t, db.QueryRow(ctx, `SELECT c.original_file_id,c.department_id=$1 AND c.binding_id=$2 AND k.binding_id=$3
 AND (SELECT count(*)=3 FROM audit_log WHERE action IN ('contract.import.grant','contract.import.revoke') AND object_id=$3::text AND actor_id=$4)
 AND EXISTS(SELECT FROM audit_log WHERE action='contract.create' AND actor_id=$5 AND binding_id=$3 AND object_id=c.id::text)
 FROM acq_contracts c JOIN file_upload_keys k ON k.id=c.original_file_id`, business.dept, sales.grant, blogger.grant, owner.UserID, blogger.UserID).Scan(&original, &credited))
	if !credited {
		t.Fatal("employee import lost uploader, sales, department or audit attribution")
	}
	blogger.call(t, "GET", "/files/"+original+"/access", nil, nil, 404)
}
