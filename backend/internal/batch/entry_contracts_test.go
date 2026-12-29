package batch

import (
	"archive/zip"
	"io/fs"
	"maps"
	"strings"
	"testing"
)

// Exercise the actual download, including the example rows and empty sheets.
func contractWorkbook(t *testing.T, contracts, receipts string) []byte {
	t.Helper()
	z, err := zip.OpenReader("../../../apps/web/public/templates/manager-contracts.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	members := make([]Input, 0, len(z.File))
	for _, f := range z.File {
		data, err := fs.ReadFile(&z.Reader, f.Name)
		if err != nil {
			t.Fatal(err)
		}
		var rows string
		switch f.Name {
		case "xl/worksheets/sheet2.xml":
			rows = contracts
		case "xl/worksheets/sheet3.xml":
			rows = receipts
		}
		if rows != "" {
			data = []byte(strings.Replace(string(data), "</sheetData>", rows+"</sheetData>", 1))
		}
		members = append(members, Input{f.Name, data})
	}
	return packedInputs(t, members...)
}

func TestContractEntries(t *testing.T) {
	contracts := workbookRow(5, "00001", "设计部", "00036", "", "SALES/0007", "<v>46203</v>", "<v>1.0205E3</v>", "", "作品集", "", "", "", "", "原件.pdf") +
		workbookRow(7, "00002", "D1", "", "学生甲", "销售甲", "2026-06-30", "980.00", "USD", "辅导", "讲座", "MEDIA/0008", "机构乙", "同学乙", "合同2.jpeg")
	receipt := workbookRow(5, "00003", "00001", "2026-07-01", "<v>500.2500</v>", "对私", "单位甲", "2026-08-01", "收款.png")
	rows, issues := ReadEntries(contractWorkbook(t, contracts, receipt), "contracts")
	if len(issues) != 0 || len(rows) != 3 {
		t.Fatalf("unexpected contract entries: %v, issues: %v", rows, issues)
	}
	want := []EntryRow{
		{Sheet: "合同", Line: 5, Fields: map[string]string{"合同编号": "00001", "业务部门": "设计部", "学号": "00036", "销售": "SALES/0007", "签署日期": "2026-06-30", "实签金额": "1020.5", "币种": "CNY", "服务项目": "作品集", "合同原件文件名": "原件.pdf"}},
		{Sheet: "合同", Line: 7, Fields: map[string]string{"合同编号": "00002", "业务部门": "D1", "学生姓名": "学生甲", "销售": "销售甲", "签署日期": "2026-06-30", "实签金额": "980", "币种": "USD", "服务项目": "辅导", "来源渠道": "讲座", "博主": "MEDIA/0008", "中介": "机构乙", "转介绍人": "同学乙", "合同原件文件名": "合同2.jpeg"}},
		{Sheet: "收款", Line: 5, Fields: map[string]string{"收款编号": "00003", "合同编号": "00001", "到账日期": "2026-07-01", "到账金额": "500.25", "账户类型": "对私", "收款单位": "单位甲", "余款到期日": "2026-08-01", "收款凭证文件名": "收款.png"}},
	}
	for i, expected := range want {
		if rows[i].Sheet != expected.Sheet || rows[i].Line != expected.Line || !maps.Equal(rows[i].Fields, expected.Fields) {
			t.Errorf("entry %d: got %+v, want %+v", i, rows[i], expected)
		}
	}
}

func TestContractEntryScope(t *testing.T) {
	contract := workbookRow(504, "C1", "D1", "S1", "", "U1", "2026-06-30", "100", "", "论文", "", "", "", "", "C1.pdf")
	receipt := workbookRow(5, "R1", "C1", "2026-07-01", "100", "对公", "单位甲", "", "R1.jpg")
	for sheet, data := range map[string][]byte{"合同": contractWorkbook(t, contract, ""), "收款": contractWorkbook(t, "", receipt)} {
		if rows, issues := ReadEntries(data, "contracts"); len(issues) != 0 || len(rows) != 1 || rows[0].Sheet != sheet {
			t.Fatalf("%s alone: %v, issues: %v", sheet, rows, issues)
		}
		for _, scope := range []string{"all", "roster", "lessons"} {
			if rows, issues := ReadEntries(data, scope); len(issues) == 0 || len(rows) != 0 {
				t.Errorf("%s read as %s: %v", sheet, scope, rows)
			}
		}
	}
	header := workbookRow(4, strings.Split(shortLessonHeader, "|")...)
	lesson := header + workbookRow(5, "2026-06-30", "甲", "写作", "论文", "9:30-10:20")
	for _, single := range []bool{false, true} {
		if rows, issues := ReadEntries(lessonWorkbook(t, single, lesson, ""), "contracts"); len(issues) == 0 || len(rows) != 0 {
			t.Errorf("management template (single=%t) read as contracts: %v", single, rows)
		}
	}
}

func TestContractEntryIssues(t *testing.T) {
	contracts := workbookRow(5, "C1", "D1", "", "", "U1", "2026-06-30", "100", "", "论文", "", "", "", "", "C1.pdf") +
		workbookRow(6, "C2", "D1", "S1", "", "", "2026-02-29", "0", "", "论文", "", "", "", "", "C2.pdf") +
		workbookRow(7, "C3", "D1", "S1", "", "U1", "2026-06-30", "100", "", "论文", "", "", "", "", "目录/C3.pdf")
	receipts := workbookRow(5, "R1", "C1", "2026-07-01", "-1", "个人", "单位甲", "2026-02-29", "")
	rows, issues := ReadEntries(contractWorkbook(t, contracts, receipts), "contracts")
	if len(rows) != 0 {
		t.Fatalf("invalid rows passed: %v", rows)
	}
	want := map[string]int{"学号": 5, "销售": 6, "签署日期": 6, "实签金额": 6, "合同原件文件名": 7, "到账金额": 5, "账户类型": 5, "余款到期日": 5, "收款凭证文件名": 5}
	for _, issue := range issues {
		if line, ok := want[issue.Field]; !ok || line != issue.Row {
			t.Errorf("unexpected issue: %v", issue)
		}
		delete(want, issue.Field)
	}
	if len(want) != 0 {
		t.Errorf("missing issues: %v", want)
	}
}
