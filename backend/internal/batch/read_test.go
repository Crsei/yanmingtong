package batch

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const workbookFixture = "../../../docs/数据收集/研明通-分岗填报包.zip"

func packedInputs(t *testing.T, entries ...Input) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := z.Create(e.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(e.Data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Modify a copy of the distributed XLSX in memory. Preserve its relationships,
// summaries, validations, shared strings, example rows and empty tabs.
func filledWorkbook(t *testing.T, book, dept string, tab int, rows string, edit func(name, xml string) string) []byte {
	t.Helper()
	bundle, err := zip.OpenReader(workbookFixture)
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	var raw []byte
	for _, f := range bundle.File {
		if strings.HasPrefix(f.Name, book+"_") {
			reader, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, err = io.ReadAll(reader)
			reader.Close()
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	members := make([]Input, 0, len(z.File))
	for _, f := range z.File {
		reader, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		switch f.Name {
		case "xl/worksheets/sheet1.xml":
			for ref, value := range map[string]string{"B4": dept, "F4": "填报甲", "H4": "复核乙", "B5": "001", "D5": "脱敏样本", "F5": "Asia/Shanghai", "H5": "2026-07-01"} {
				text = regexp.MustCompile(`<c r="`+ref+`" [^>]*/>`).ReplaceAllString(text, `<c r="`+ref+`" t="inlineStr"><is><t>`+value+`</t></is></c>`)
			}
			text = regexp.MustCompile(`<c r="D4" [^>]*/>`).ReplaceAllString(text, `<c r="D4"><v>46203.5</v></c>`)
		case fmt.Sprintf("xl/worksheets/sheet%d.xml", tab):
			text = strings.Replace(text, "</sheetData>", rows+"</sheetData>", 1)
		}
		if edit != nil {
			text = edit(f.Name, text)
		}
		members = append(members, Input{f.Name, []byte(text)})
	}
	return packedInputs(t, members...)
}

func workbookRow(line int, values ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<row r="%d">`, line)
	for i, v := range values {
		if v == "" {
			continue
		}
		ref := fmt.Sprintf("%c%d", 'A'+i, line)
		if strings.HasPrefix(v, "<") {
			fmt.Fprintf(&b, `<c r="%s">%s</c>`, ref, v)
		} else {
			fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, v)
		}
	}
	b.WriteString("</row>")
	return b.String()
}

func TestReadUntouchedTemplatesHaveNoRows(t *testing.T) {
	data, err := os.ReadFile(workbookFixture)
	if err != nil {
		t.Fatal(err)
	}
	_, err = parse([]Input{{"全部.zip", data}})
	if err == nil || !strings.Contains(err.Error(), "没有可导入的数据") {
		t.Fatalf("expected empty import, got %v", err)
	}
}

func TestReadRenamedCopiesNativeValuesAndLocalTime(t *testing.T) {
	build := func(key string) []byte {
		return filledWorkbook(t, "07", "D01", 3, workbookRow(5004, key, "0001", "", "甲", "", "<v>46203.25</v>", "设计", "了解", "视频", "<v>2.500E-2</v>", "CNY"), func(name, text string) string {
			if name == "xl/_rels/workbook.xml.rels" {
				text = strings.ReplaceAll(text, `Target="worksheets/`, `Target="/xl/worksheets/`)
			}
			return text
		})
	}
	p, err := parse([]Input{{"甲.xlsx", build("000021")}, {"乙.xlsx", build("000022")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Issues) != 0 || len(p.Rows) != 2 || p.Department != "D01" {
		t.Fatalf("unexpected packet %+v", p)
	}
	x := p.Rows[0]
	if x.Book != "07" || x.Line != 5004 || x.Key != "000021" || x.get("博主身份号") != "0001" || x.get("转介单价") != "0.025" || x.Meta["数据截至"] != "2026-06-30 12:00" || x.instant("拉群时间").UTC().Format(time.RFC3339) != "2026-06-29T22:00:00Z" {
		t.Fatalf("incorrect conversion: %+v", x)
	}
}

func TestReadWorkbookRelativeAttachment(t *testing.T) {
	name := "附件/合同/001.pdf"
	data := filledWorkbook(t, "02", "D01", 3, workbookRow(7, "001", "L1", "S1", "新建档案", "核对", "<v>46203</v>", "120.0000", "CNY", name), nil)
	pdf := []byte("%PDF-1.7\nsynthetic\n%%EOF\n")
	load := func(file string) *packet {
		p, err := parse([]Input{{"提交.zip", packedInputs(t, Input{"组/销售/提交.xlsx", data}, Input{file, pdf})}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := load("组/销售/" + name)
	if len(p.Issues) != 0 || len(p.Rows) != 1 || !bytes.Equal(p.Rows[0].Files["合同原件相对路径"], pdf) || p.Rows[0].get("签署日期") != "2026-06-30" {
		t.Fatalf("wrong attachment/date: %+v", p)
	}
	p = load("组/其他/" + name)
	if len(p.Issues) != 1 || p.Issues[0].Field != "合同原件相对路径" || p.Issues[0].Row != 7 {
		t.Fatalf("unexpected attachment issues: %+v", p.Issues)
	}
}

func TestReadRejectsInvalidRowsAndIdentifiesOrigin(t *testing.T) {
	rows := workbookRow(5, "P1", "U1", "D01", "销售", "指定专业", "", "2026-02-29 09:00", "", "<f>1+1</f><v>2</v>") +
		workbookRow(6, "P1", "U2", "D01", "未知岗位", "部门", "", "2026-06-29 09:00", "", "审批")
	p, err := parse([]Input{{"人事.xlsx", filledWorkbook(t, "01", "D01", 5, rows, nil)}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"专业编码": 5, "生效时间": 5, "授权依据": 5, "身份编号": 6, "岗位": 6}
	for _, i := range p.Issues {
		if i.Book != "人事.xlsx" || i.Sheet != "岗位授权" || i.Row != want[i.Field] {
			t.Fatalf("unexpected issue: %+v", i)
		}
		delete(want, i.Field)
	}
	if len(want) != 0 {
		t.Fatalf("missing validation for %v", want)
	}
}

func TestReadRejectsWrongHeadersAndMixedDepartments(t *testing.T) {
	row := workbookRow(5, "M01", "专业甲", "", "审批")
	a := filledWorkbook(t, "01", "D01", 3, row, nil)
	b := filledWorkbook(t, "01", "D02", 3, row, func(name, text string) string {
		if name == "xl/sharedStrings.xml" {
			text = strings.Replace(text, "*专业名称", "专业名称", 1)
		}
		return text
	})
	p, err := parse([]Input{{"a.xlsx", a}, {"b.xlsx", b}})
	if err != nil {
		t.Fatal(err)
	}
	issues := map[string]int{}
	for _, i := range p.Issues {
		if i.Book == "b.xlsx" {
			issues[i.Field] = i.Row
		}
	}
	if issues["部门编码"] != 4 || issues["专业名称"] != 4 || issues["专业编码"] != 5 {
		t.Fatalf("missing cross-book/header issue: %+v", p.Issues)
	}
}

func TestReadNoRoundingOrInventedCalendarDates(t *testing.T) {
	w := &workbookReader{zone: time.UTC}
	for _, tc := range []struct{ kind, raw, typ, want string }{
		{"positive", "1000.2345", "n", "1000.2345"},
		{"money", "0.00001", "n", ""},
		{"positive", "0", "inlineStr", ""},
		{"rate", "1.01", "n", ""},
		{"rate", "2.5%", "inlineStr", ""},
		{"unitprice", "1E-8", "n", "0.00000001"},
		{"units", "10000", "n", ""},
		{"pct", "0.6", "n", ""},
		{"date", "60", "n", ""},
		{"time", "46203.50001", "n", ""},
		{"time", "2026-06-30T12:01:00", "d", "2026-06-30 12:01"},
		{"url", "https://host.invalid/doc?token=example", "inlineStr", ""},
	} {
		v, msg := w.value(columnSpec{kind: tc.kind}, xlsxCell{tc.raw, tc.typ})
		if v != tc.want || (msg == "") != (tc.want != "") {
			t.Errorf("%s %q => %q (%s)", tc.kind, tc.raw, v, msg)
		}
	}
	w.date1904 = true
	v, msg := w.calendar("date", xlsxCell{"0", "n"})
	if msg != "" || v != "1904-01-01" {
		t.Fatalf("wrong 1904 epoch: %s %s", v, msg)
	}
}

func TestReadRejectsUnsafeAndIncompletePackages(t *testing.T) {
	row := workbookRow(5, "M1", "专业甲", "", "审批")
	original := filledWorkbook(t, "01", "D01", 3, row, nil)
	for _, tc := range []struct {
		name string
		file Input
		want string
	}{
		{"traversal", Input{"a.zip", packedInputs(t, Input{"../a.xlsx", original})}, "路径"},
		{"ambiguous", Input{"a.zip", packedInputs(t, Input{"a.xlsx", original}, Input{"附件/A.pdf", nil}, Input{"附件/a.pdf", nil})}, "重复"},
		{"missing sheet", Input{"a.xlsx", filledWorkbook(t, "01", "D01", 3, row, func(name, s string) string {
			if name == "xl/workbook.xml" {
				return strings.Replace(s, `name="部门"`, `name="未登记"`, 1)
			}
			return s
		})}, "缺少工作表"},
		{"macro", Input{"a.xlsx", filledWorkbook(t, "01", "D01", 3, row, func(name, s string) string {
			if name == "[Content_Types].xml" {
				return strings.Replace(s, "sheet.main+xml", "sheet.macroEnabled.main+xml", 1)
			}
			return s
		})}, "宏"},
		{"over limit", Input{"a.xlsx", filledWorkbook(t, "01", "D01", 3, workbookRow(5005, "M2", "乙", "", "审批"), nil)}, "5000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse([]Input{tc.file})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s; got %v", tc.want, err)
			}
		})
	}
}
