//go:build integration

package batch

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/finance"
)

// Use the distributed XLSX files, not a shortcut that constructs parsed rows.
func handoffBook(t *testing.T, book string, tabs map[int][]string) Input {
	t.Helper()
	data := filledWorkbook(t, book, "HANDOFF", 0, "", func(name, xml string) string {
		for tab, rows := range tabs {
			if name != fmt.Sprintf("xl/worksheets/sheet%d.xml", tab) {
				continue
			}
			var b strings.Builder
			for i, line := range rows {
				b.WriteString(workbookRow(5+i, strings.Split(line, "|")...))
			}
			return strings.Replace(xml, "</sheetData>", b.String()+"</sheetData>", 1)
		}
		return xml
	})
	return Input{book + ".xlsx", data}
}

func handoffBundle(t *testing.T) []Input {
	t.Helper()
	people, grants := []string{}, []string{}
	for _, v := range []string{"FZ|部门负责人", "JW|教务", "XS|销售", "CW|财务", "BZ|博主", "JS|课任老师", "SG|学管", "SH|内容审核"} {
		code, role, _ := strings.Cut(v, "|")
		people = append(people, "U"+code+"|验收"+role+"|工号|HO-"+code+"-001|在用|HR-100")
		scope := "部门|"
		if code == "SG" || code == "JS" {
			scope = "指定专业|M01"
		}
		grants = append(grants, code+"|U"+code+"|HANDOFF|"+role+"|"+scope+"|2026-01-01 00:00||AP-100")
	}
	entries := []Input{
		handoffBook(t, "01", map[int][]string{2: {"HANDOFF|验收部门||FZ|HR-100"}, 3: {"M01|工业设计||HR-101"}, 4: people, 5: grants}),
		handoffBook(t, "02", map[int][]string{
			2: {"L1|XS|2026-05-06|验收学生|小林|博主转介|视频咨询|作品集|甲校设计|CNY|12500.00|已签单|JS|B1|核对转介单", "L2|XS|2026-05-07|在跟客户||销售自建|电话|论文|乙校设计|CNY||待接待"},
			3: {"C1|L1|S1|新建档案|合同核验|2026-05-10|12000.00|CNY|附件/C1.pdf"}, 4: {"G1|L1|XS|2026-05-07 10:00|一咨|确认需求和服务范围|核对计划"}}),
		handoffBook(t, "03", map[int][]string{
			2: {"ED1|1|ED-100|2026-05-01 09:00|Asia/Shanghai|3|否|进行中；待修订|已完成|周一|按服务状态|在读；跟进中|显示为空|在读；跟进中；已结课"},
			3: {"Q1|JS|作品集|是|HR-103"}, 4: {"S1|验收学生|0001|甲校|大三|设计|HC-001"},
			5: {"L1|S1|M01|在读|已分配|SG|本科|乙校|2026-05-12|2027届|作品集辅导"},
			6: {"T1|L1|作品集|校园空间设计|提交完整作品集|进行中|2026-07-20|已分配|JS"},
			7: {"S1|邮箱|handoff01@example.invalid|JW|HC-002|2026-06-15"}, 8: {"PA1|软著|申请|个人|已办理费减|已受理|是|PA-01"}}),
		handoffBook(t, "04", map[int][]string{
			2: {"FR1|V01|博主转介|CNY|2026-01-01|2027-01-01|博主|博主|转介博主||实签金额|0.025||2|四舍五入|RULE-01"},
			3: {"R2|C1|2026-06-12|3000|CNY|对公|甲公司|是|2026-09-30|附件/R2.pdf|BANK-2", "R1|C1|2026-05-12|5000|CNY|对公|甲公司|是|2026-07-15|附件/R1.pdf|BANK-1"},
			4: {"CNY|1|12000|8000|4000|150|150|0|财务交接表"}, 5: {"PE1|UJS|教师|HR-103"},
			6: {"FE1|V01|课时费|作品集|设计|CNY|2026-01-01|2027-01-01|60|150|2|四舍五入|否|否|RULE-02"},
			8: {"FY1|课时费|K1|UJS|2026-06-15|CNY|150|已结算|课时结算|附件/F1.pdf|150|2026-06-17|CW|附件/F2.pdf|ST1|2026-06"},
			9: {"FK1|ST1|UJS|2026-06-22|支出|CNY|150|附件/F3.pdf|PAY-001"}, 10: {"FT1|FK1|FY1|CNY|150|结算核对单"}, 11: {"YJ1|S1|CNY|1500|课时预计|AP-101"}}),
		handoffBook(t, "05", map[int][]string{2: {"W1|S1|SG|2026-06-16|已联系|初版已提交|调整排版|初稿点评|尚缺过程图|低|下周核实补件"}, 3: {"WT1|S1|SG|学管回访|2026-06-16 16:00|T1|请核实过程图|2026-06-20|待核实"}}),
		handoffBook(t, "06", map[int][]string{2: {"P1|T1|JS|2026-06-15 15:30|60|内部反馈|可见进度"}, 3: {"K1|T1|P1|JS|2026-06-15|2026-06-15 14:30|2026-06-15 15:30|1|作品集|附件/K1.pdf||点评"}}),
		handoffBook(t, "07", map[int][]string{2: {"A1|BZ|短视频|设计账号|https://example.invalid/post/a|2026-05-02"}, 3: {"B1|BZ|A1|小林|验收学生|2026-05-05 16:00|设计|咨询指导|视频|80|CNY"}}),
		handoffBook(t, "08", map[int][]string{2: {"Z1|作品集排版|技能课|附件/Z1.pdf|许可-01"}, 3: {"KS1|Z1|学生|S1|开放记录|否"}, 4: {"CL1|S1|初版|作品集|附件/CL1.pdf|是|T1|纸质授权"}}),
		handoffBook(t, "09", map[int][]string{2: {"ZX1|夏令营|https://example.invalid/camp/2026|仅限站内|86400|3600|否||一年|运营-01"}, 3: {"FB1|ZX1|招生通知|乙校|设计|2026-06-22 16:00|公开摘录|仅作摘要|SH|核准-01"}, 4: {"BJ1|PK1|1|资料包|CNY|3900|2592000|任意正额退款撤销整单权益|Stripe|核准-01|否"}}),
	}
	for _, key := range []string{"C1", "R1", "R2", "F1", "F2", "F3", "K1", "Z1", "CL1"} {
		entries = append(entries, Input{"附件/" + key + ".pdf", proof(key)})
	}
	return []Input{{"交回.zip", packedInputs(t, entries...)}}
}
func proof(key string) []byte { return []byte("%PDF-1.7\nsynthetic proof " + key + "\n%%EOF\n") }

func TestBatchImport(t *testing.T) {
	if os.Getenv("B0_TEST_DATABASE_URL") == "" || os.Getenv("B0_TEST_DATABASE_URL") != os.Getenv("DATABASE_URL") {
		t.Fatal("use integration/test-backend.sh import with disposable services")
	}
	ctx := t.Context()
	pool, err := bootstrap.Database(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	files, jobs, err := bootstrap.Services(pool)
	if err != nil {
		t.Fatal(err)
	}
	service := New(pool, files, jobs)
	inputs := handoffBundle(t)
	options := Options{Operator: "验收专员", Approval: "CHECK-01"}
	assertSQL := func(q string) {
		t.Helper()
		var ok bool
		if err := pool.QueryRow(ctx, q).Scan(&ok); err != nil || !ok {
			t.Fatalf("invariant failed: %s (%v)", q, err)
		}
	}
	first := service.Process(ctx, inputs, options, false)
	if first.Digest == "" || first.BatchID != "" || first.Created == 0 || first.Archived != 7 {
		t.Fatalf("preview: %+v", first)
	}
	assertSQL(`SELECT NOT EXISTS(SELECT FROM departments WHERE code='HANDOFF') AND NOT EXISTS(SELECT FROM batch_fee_holds WHERE external_key='FY1')`)
	options.Digest = first.Digest
	options.Confirm = "HANDOFF"
	options.Approval = "CHANGED"
	if got := service.Process(ctx, inputs, options, true); !strings.Contains(got.Error, "重新预检") {
		t.Fatalf("changed approval: %+v", got)
	}
	assertSQL(`SELECT NOT EXISTS(SELECT FROM departments WHERE code='HANDOFF') AND NOT EXISTS(SELECT FROM login_identifiers WHERE normalized='handoff01@example.invalid')`)
	options.Approval = "CHECK-01"
	saved := service.Process(ctx, inputs, options, true)
	if saved.BatchID == "" || saved.Counts != first.Counts {
		t.Fatalf("commit: %+v", saved)
	}
	assertSQL(`SELECT count(*)=1 AND bool_and(received=8000 AND outstanding=4000 AND due_on='2026-09-30') FROM fin_contract_balances b JOIN departments d ON d.id=b.department_id WHERE code='HANDOFF'`)
	assertSQL(`SELECT count(*)=1 AND bool_and(l.minutes=60 AND b.kind='lesson') FROM edu_lesson_facts l JOIN batch_fee_holds b ON b.source_id=l.id JOIN departments d ON d.id=b.department_id WHERE d.code='HANDOFF'`)
	assertSQL(`SELECT NOT EXISTS(SELECT FROM fin_settlements WHERE department_id=d.id) AND NOT EXISTS(SELECT FROM fin_claims WHERE department_id=d.id) AND EXISTS(SELECT FROM pub_sources WHERE NOT enabled AND department_id=d.id) FROM departments d WHERE d.code='HANDOFF'`)
	assertSQL(`SELECT count(*)=1 FROM edu_library_students ls JOIN edu_student_accounts a USING(student_id) JOIN edu_weekly_facts w USING(student_id) JOIN departments d ON d.id=a.department_id WHERE d.code='HANDOFF' AND w.risk_level='low'`)
	var actor core.Actor
	var fileID string
	err = pool.QueryRow(ctx, `SELECT b.user_id::text,b.id::text,b.department_id::text,b.role,c.original_file_id::text FROM acq_contracts c JOIN role_bindings b ON b.id=c.binding_id JOIN departments d ON d.id=b.department_id WHERE d.code='HANDOFF'`).Scan(&actor.UserID, &actor.BindingID, &actor.DepartmentID, &actor.Role, &fileID)
	if err != nil {
		t.Fatal(err)
	}
	_, file, err := files.Open(ctx, actor, fileID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(data, proof("C1")) {
		t.Fatal("contract evidence was not preserved")
	}
	err = pool.QueryRow(ctx, `SELECT b.user_id::text,b.id::text,b.role FROM role_bindings b WHERE b.department_id=$1 AND b.role='teacher'`, actor.DepartmentID).Scan(&actor.UserID, &actor.BindingID, &actor.Role)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := files.Open(ctx, actor, fileID); err == nil {
		t.Fatal("teacher could open original contract")
	}
	claims, err := finance.MySources(ctx, service.store, actor, finance.Filter{})
	if err != nil || len(claims.Items) != 0 {
		t.Fatalf("paid lesson claimable a second time: %+v %v", claims, err)
	}
	_, data, err = service.Evidence(ctx, saved.BatchID, "个人材料", "CL1", "文件路径")
	if err != nil || !bytes.Equal(data, proof("CL1")) {
		t.Fatalf("protected history: %v", err)
	}
	matches, err := service.Entries(ctx, saved.BatchID, 0, "初版")
	if err != nil || len(matches) != 2 {
		t.Fatalf("original text lookup: %v, %d matches", err, len(matches))
	}
	again := service.Process(ctx, inputs, options, true)
	if again.Skipped != first.Total || again.BatchID != "" {
		t.Fatalf("replay: %+v", again)
	}
	assertSQL(`SELECT count(*)=1 FROM data_batches b JOIN departments d ON d.id=b.department_id WHERE d.code='HANDOFF'`)
	delta := func(book string, tab int, row string) Report {
		return service.Process(ctx, []Input{handoffBook(t, book, map[int][]string{tab: {row}})}, options, false)
	}
	for _, tc := range []struct {
		book        string
		tab         int
		line, sheet string
	}{
		{"01", 3, "M01|不同专业||HR-110", "专业"},
		{"01", 4, "UCLAIM|验收销售|工号|HO-XS-001|在用|HR-110", "人员"},
		{"02", 2, "L3|JS|2026-05-07|异常||销售自建|电话|论文|乙校设计|CNY||待接待", "客户线索"},
		{"06", 2, "P2|不存在|JS|2026-06-16 15:30|70|检查|进度", "教学进度"},
		{"04", 4, "CNY|1|100|10|90||||新交接表", "对账基准"},
	} {
		if got := delta(tc.book, tc.tab, tc.line); len(got.Issues) == 0 || got.Issues[0].Sheet != tc.sheet || got.Issues[0].Row != 5 {
			t.Fatalf("expected row rejection for %s: %+v", tc.sheet, got)
		}
	}
	if got := delta("06", 2, "P3|T1|JS|2026-06-16 15:30|70|检查|新进度"); got.Digest == "" || got.Created != 1 {
		t.Fatalf("prior reference: %+v", got)
	}
	if got := delta("06", 3, "K2|T1|P1|JS|2026-06-16|2026-06-16 14:30|2026-06-16 15:30|0.75|作品集|||首次指导"); got.Digest == "" || got.Created != 1 {
		t.Fatalf("lesson without recording or attachment: %+v", got)
	}
	t.Run("Corrections", func(t *testing.T) {
		exerciseCorrections(t, service, saved.BatchID, inputs, options)
	})
}
