package batch

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"maps"
	"strings"
	"testing"
)

const shortLessonHeader = "日期|学生姓名|内容|类别|时间段|实际上课/分钟|实际课时|课时费|录屏链接/网盘链接/相关截图证明/本地录制文件|参会时间截图"
const fullLessonHeader = shortLessonHeader + "|部门编码|老师登录标识|学号|课次编号|时薪（元）|授课凭证文件名"

func lessonWorkbook(t *testing.T, single bool, rows, tail string, extra ...Input) []byte {
	t.Helper()
	var workbook, rels strings.Builder
	inputs := []Input{{"[Content_Types].xml", []byte("<Types/>")}}
	add := func(name, file, xml string) {
		fmt.Fprintf(&workbook, `<sheet name="%s" id="%s"/>`, name, file)
		fmt.Fprintf(&rels, `<Relationship Id="%s" Type="worksheet" Target="worksheets/%s.xml"/>`, file, file)
		inputs = append(inputs, Input{"xl/worksheets/" + file + ".xml", []byte(xml)})
	}
	name := "十月课时明细"
	if !single {
		name = "授课"
		add("填写说明", "cover", "<worksheet/>")
		for _, spec := range entrySheets {
			if spec.Name == name {
				continue
			}
			var headers []string
			for _, f := range spec.fields {
				headers = append(headers, f.header)
			}
			add(spec.Name, spec.Name, `<worksheet><sheetData>`+workbookRow(4, headers...)+`</sheetData></worksheet>`)
		}
	}
	add(name, "lessons", `<worksheet><sheetData>`+rows+`</sheetData>`+tail+`</worksheet>`)
	inputs = append(inputs,
		Input{"xl/workbook.xml", []byte(`<workbook><sheets>` + workbook.String() + `</sheets></workbook>`)},
		Input{"xl/_rels/workbook.xml.rels", []byte(`<Relationships>` + rels.String() + `</Relationships>`)})
	return packedInputs(t, append(inputs, extra...)...)
}

func TestLessonSheetRows(t *testing.T) {
	header := strings.Replace(fullLessonHeader, "类别", "＊ 类别：作品集／夏令营预推免／论文／其他\n", 1)
	header = strings.Replace(header, "实际上课/分钟", "实际 上课／\n分钟*", 1)
	table := workbookRow(1, "十月课时汇总") + workbookRow(3, strings.Split("序号|"+header, "|")...) +
		workbookRow(4, "1", "2026. 10. 10", "学员甲", "写作", " 复试 专项 ", "21：00–22：10", "70", "1.17", "￥233.33", "腾讯会议录制\n链接：https://meeting.example.org/r?id=2\n请查收", "时间图.png", "M1", "teacher", "S1", "L1", "¥200", "proof.pdf") +
		workbookRow(5, "2") + workbookRow(7, "3", "2026年10月", "", "出差", "报销", "", "", "", "￥98.10") +
		workbookRow(8, "4", "2026年1月9日", "学员乙", "写作", "论文", "", "", "0.78", "", "凭证.jpg") +
		workbookRow(9, "5", "<v>46203</v>", "学员丙", "答疑", "其他", "<v>0.8722222222222222</v>", "<v>59</v>")
	data := lessonWorkbook(t, true, table, `<mergeCells><mergeCell ref="A1:Q1"/></mergeCells>`)
	rows, issues := ReadEntries(data, "lessons")
	if len(issues) != 0 || len(rows) != 4 {
		t.Fatalf("unexpected entries: %v; %v", rows, issues)
	}
	want := map[string]string{"日期": "2026-10-10", "学生姓名": "学员甲", "内容": "写作", "类别": "复试 专项", "开始时间": "21:00", "结束时间": "22:10", "实际分钟": "70", "实际课时": "1.17", "课时费（元）": "233.33", "录屏或网盘链接": "https://meeting.example.org/r?id=2", "参会时间截图文件名": "时间图.png", "部门编码": "M1", "老师登录标识": "teacher", "学号": "S1", "课次编号": "L1", "时薪（元）": "200", "授课凭证文件名": "proof.pdf"}
	if rows[0].Sheet != "授课" || rows[0].Line != 4 || !maps.Equal(rows[0].Fields, want) {
		t.Fatalf("incorrect legacy mapping: %+v", rows[0])
	}
	if rows[1].Line != 7 || !maps.Equal(rows[1].Fields, map[string]string{"日期": "2026-10", "内容": "出差", "类别": "报销", "课时费（元）": "98.1"}) {
		t.Fatalf("non-hourly record gained invented values: %+v", rows[1])
	}
	if v := rows[2].Fields; v["实际分钟"] != "47" || v["日期"] != "2026-01-09" || v["授课凭证文件名"] != "凭证.jpg" || v["录屏或网盘链接"] != "" {
		t.Fatalf("unambiguous hours or filename lost: %v", v)
	}
	if v := rows[3].Fields; v["开始时间"] != "20:56" || v["日期"] != "2026-06-30" || v["实际分钟"] != "59" {
		t.Fatalf("native date or time misread: %v", v)
	}
	if rows, issues := ReadEntries(data, "roster"); len(issues) == 0 || len(rows) != 0 {
		t.Fatal("single sheet accepted for roster")
	}
}

func TestLessonSheetHeaderPositionsAndScope(t *testing.T) {
	for _, tc := range []struct {
		single bool
		line   int
		prefix string
	}{{true, 1, ""}, {true, 2, "|"}, {true, 4, "序号|"}, {false, 4, ""}} {
		header := workbookRow(tc.line, strings.Split(tc.prefix+shortLessonHeader, "|")...)
		values := []string{"2026-10-10", "甲", "写作", "论文", "9:30-10:20"}
		if tc.prefix != "" {
			values = append([]string{""}, values...)
		}
		data := lessonWorkbook(t, tc.single, header+workbookRow(tc.line+500, values...), "")
		rows, issues := ReadEntries(data, "all")
		if len(issues) != 0 || len(rows) != 1 || rows[0].Line != tc.line+500 || rows[0].Fields["实际分钟"] != "50" || rows[0].Fields["开始时间"] != "09:30" {
			t.Fatalf("header %+v: %v %v", tc, rows, issues)
		}
	}
}

func TestLessonSheetIndependentTimes(t *testing.T) {
	header := workbookRow(1, strings.Split(shortLessonHeader, "|")...)
	data := header + workbookRow(2, "2026-10-10", "甲", "写作", "论文", "19:30-20:30", "45", "1.25") +
		workbookRow(3, "2026-10-11", "甲", "答疑", "论文", "19:30-20:30", "", "1.05") +
		workbookRow(4, "2026-10-12", "甲", "复习", "论文", "19:30-20:30", "50")
	rows, issues := ReadEntries(lessonWorkbook(t, true, data, ""), "lessons")
	if len(issues) != 0 || len(rows) != 3 {
		t.Fatalf("independent timings: %v %v", rows, issues)
	}
	for i, want := range [][2]string{{"45", "1.25"}, {"63", "1.05"}, {"50", ""}} {
		v := rows[i].Fields
		if v["实际分钟"] != want[0] || v["开始时间"] != "19:30" || v["结束时间"] != "20:30" || v["实际课时"] != want[1] {
			t.Fatalf("changed recording: %v", v)
		}
	}
}

func TestLessonSheetRejectsAmbiguousInput(t *testing.T) {
	header := workbookRow(1, strings.Split(shortLessonHeader, "|")...)
	full := workbookRow(1, strings.Split(fullLessonHeader, "|")...)
	row := func(values ...string) string {
		return workbookRow(2, append([]string{"2026/10/10", "甲", "答疑", "专利"}, values...)...)
	}
	for _, tc := range []struct{ name, rows, tail string }{
		{"header too late", workbookRow(5, strings.Split(shortLessonHeader, "|")...) + workbookRow(6, "2026-10-10", "甲", "答疑", "专利", "", "60"), ""},
		{"duplicate heading", strings.Replace(header, "学生姓名", "日期", 1) + row("", "60"), ""},
		{"repeated header", header + workbookRow(2, strings.Split(shortLessonHeader, "|")...), ""},
		{"missing heading", strings.Replace(header, "参会时间截图", "", 1) + row("", "60"), ""},
		{"unknown extension", workbookRow(1, strings.Split(shortLessonHeader+"|时薪（元）", "|")...) + row("", "60"), ""},
		{"unheaded column", header + row("", "60", "", "", "", "", "M1"), ""},
		{"merged header", header + row("", "60"), `<mergeCell ref="A1:B1"/>`},
		{"merged data", header + row("", "60"), `<mergeCell ref="I2:J2"/>`},
		{"too far", header + workbookRow(502, "2026-10-10", "甲", "答疑", "专利", "", "60"), ""},
		{"invalid amount", header + row("", "45", "", "未知"), ""},
		{"impossible date", header + workbookRow(2, "2026.2.29", "甲", "答疑", "专利", "", "60"), ""},
		{"month for lesson", header + workbookRow(2, "2026-02", "甲", "答疑", "专利", "", "60"), ""},
		{"missing student", header + workbookRow(2, "2026-02-02", "", "答疑", "专利", "", "60"), ""},
		{"category control", header + workbookRow(2, "2026-02-02", "甲", "答疑", "专\n利", "", "60"), ""},
		{"category too long", header + workbookRow(2, "2026-02-02", "甲", "答疑", strings.Repeat("新", 41), "", "60"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, issues := ReadEntries(lessonWorkbook(t, true, tc.rows, tc.tail), "lessons")
			if len(rows) != 0 || len(issues) == 0 {
				t.Fatalf("ambiguous workbook accepted: %v %v", rows, issues)
			}
		})
	}
	pending, issues := ReadEntries(lessonWorkbook(t, true, header+row(), ""), "lessons")
	if len(issues) != 0 || len(pending) != 1 || pending[0].NonHourly() || pending[0].Fields["实际分钟"] != "" {
		t.Fatalf("missing duration must remain pending: %+v %+v", pending, issues)
	}
	for _, tc := range []struct{ name, rows, tail string }{
		{"excessive actual minutes", header + row("19:30-20:30", "1441"), ""},
		{"zero hours", header + row("19:30-20:30", "45", "0"), ""},
		{"unrepresentable hours", header + row("", "", "0.01"), ""},
		{"bad interval", header + row("20:30-19:30", "", "", "50"), ""},
		{"start only", header + row("<v>0.5</v>", "", "", "50"), ""},
		{"seconds", header + row("19:30:05-20:30"), ""},
		{"formula", header + row("", "<f>SUM(A1:A2)</f><v>60</v>"), ""},
		{"remote image", header + row("", "60", "", "", `<f>IMAGE("https://example.org/a")</f>`), ""},
		{"ambiguous URL", header + row("", "60", "", "", "https://host/a\nhttps://host/b"), ""},
		{"credentials", header + row("", "60", "", "", "链接：https://host/a?token=bad"), ""},
		{"local path", header + row("", "60", "", "", "../proof.png"), ""},
		{"two proofs", full + row("", "60", "", "", "a.jpg", "", "", "", "", "", "", "b.pdf"), ""},
		{"duplicate filename", header + row("", "60", "", "", "proof.jpg", "Proof.JPG"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, issues := ReadEntries(lessonWorkbook(t, true, tc.rows, tc.tail), "lessons")
			if len(rows) != 1 || len(issues) == 0 || rows[0].Fields["录屏或网盘链接"] != "" || rows[0].Fields["参会时间截图文件名"] != "" {
				t.Fatalf("invalid optional data must be omitted with a warning: %v %v", rows, issues)
			}
			if tc.name == "excessive actual minutes" && rows[0].Fields["实际分钟"] != "60" {
				t.Fatal("valid time range was lost")
			}
		})
	}
}

func TestLessonSheetDrawingConflicts(t *testing.T) {
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	anchor := `<oneCellAnchor><from><col>8</col><row>1</row></from><pic><blipFill><blip embed="im"/></blipFill></pic></oneCellAnchor>`
	book := func(drawing, link string) []byte {
		header := workbookRow(1, strings.Split(shortLessonHeader, "|")...)
		data := workbookRow(2, "2026-10-10", "甲", "写作", "论文", "", "50", "", "", link)
		return lessonWorkbook(t, true, header+data, `<drawing id="d"/>`,
			Input{"xl/worksheets/_rels/lessons.xml.rels", []byte(`<Relationships><Relationship Id="d" Type="drawing" Target="../drawings/d.xml"/></Relationships>`)},
			Input{"xl/drawings/d.xml", []byte(`<wsDr>` + drawing + `</wsDr>`)},
			Input{"xl/drawings/_rels/d.xml.rels", []byte(`<Relationships><Relationship Id="im" Type="image" Target="../media/proof.png"/></Relationships>`)},
			Input{"xl/media/proof.png", photo.Bytes()})
	}
	rows, issues := ReadEntries(book(anchor, ""), "lessons")
	if len(issues) > 0 || len(rows) != 1 || !bytes.Equal(rows[0].Pictures["授课凭证文件名"], photo.Bytes()) {
		t.Fatalf("wrong drawing assignment: %v %v", rows, issues)
	}
	for _, data := range [][]byte{book(anchor+anchor, ""), book(anchor, "https://example.org/video"), book(strings.Replace(anchor, "<col>8", "<col>15", 1), "")} {
		if rows, issues := ReadEntries(data, "all"); len(issues) == 0 || issues[0].Row != 2 || len(rows) != 0 && len(rows[0].Pictures) != 0 {
			t.Fatalf("conflicting image accepted: %v %v", rows, issues)
		}
	}
}

func TestLessonSheetPictureOwnership(t *testing.T) {
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewGray(image.Rect(0, 0, 3, 1))); err != nil {
		t.Fatal(err)
	}
	entries := excelPictureEntries()
	for i, e := range entries {
		if e.Name == "xl/media/b.png" {
			entries[i].Data = photo.Bytes()
		}
	}
	entries = append(entries,
		Input{"xl/cellimages.xml", []byte(`<cellImages><cellImage><pic><nvPicPr><cNvPr name="ID_test"/></nvPicPr><blipFill><blip embed="im"/></blipFill></pic></cellImage></cellImages>`)},
		Input{"xl/_rels/cellimages.xml.rels", []byte(`<Relationships><Relationship Id="im" Type="image" Target="media/b.png"/></Relationships>`)})
	header := workbookRow(1, strings.Split("序号|"+fullLessonHeader, "|")...)
	row := func(line int, student string) string {
		return workbookRow(line, "1", "2026/10/10", student, "写作", "论文", "", "50", "", "", `<f>DISPIMG("ID_test",1)</f>`)
	}
	first := row(2, "甲")
	second := strings.Replace(row(3, "乙"), `<c r="J3"><f>DISPIMG("ID_test",1)</f>`, `<c r="K3" t="e" vm="3"><v>#VALUE!</v>`, 1)
	book := func(body string) []byte { return lessonWorkbook(t, true, header+body, "", entries...) }
	rows, issues := ReadEntries(book(first+second+row(4, "丙")), "all")
	if len(issues) > 0 || len(rows) != 3 || !bytes.Equal(rows[0].Pictures["授课凭证文件名"], photo.Bytes()) || !bytes.Equal(rows[1].Pictures["参会时间截图文件名"], photo.Bytes()) || rows[0].Fields["授课凭证文件名"] == rows[2].Fields["授课凭证文件名"] {
		t.Fatalf("wrong picture attribution: %v %v", rows, issues)
	}
	moved, issues := ReadEntries(book(row(12, "甲")), "lessons")
	if len(issues) > 0 || len(moved) != 1 || moved[0].Fields["授课凭证文件名"] != rows[0].Fields["授课凭证文件名"] {
		t.Fatalf("image identity changed after sorting: %v %v", moved, issues)
	}
	for _, invalid := range []string{strings.Replace(first, `r="J2"`, `r="I2"`, 1), strings.Replace(first, `</row>`, `<c r="Q2" t="str"><v>file.png</v></c></row>`, 1)} {
		if rows, issues := ReadEntries(book(invalid), "lessons"); len(issues) == 0 || issues[0].Row != 2 || len(rows) != 0 && len(rows[0].Pictures) != 0 {
			t.Fatalf("misplaced or conflicting picture accepted: %v %v", rows, issues)
		}
	}
}
