package batch

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

// Put the second lesson before the first in drawing order. Neither relationship
// ID, drawing order nor the bottom-right corner identifies the student.
func TestEntryPicturePlacement(t *testing.T) {
	var image1, image2 bytes.Buffer
	if err := png.Encode(&image1, image.NewGray(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&image2, image.NewGray(image.Rect(0, 0, 3, 6))); err != nil {
		t.Fatal(err)
	}
	anchor := func(kind, id string, col, row int) string {
		return fmt.Sprintf(`<%[1]s><from><col>%[2]d</col><row>%[3]d</row></from><to><col>22</col><row>50</row></to><pic><blipFill><blip embed="%[4]s"/></blipFill></pic></%[1]s>`, kind, col, row, id)
	}
	first := anchor("oneCellAnchor", "a", 15, 4)
	second := anchor("twoCellAnchor", "b", 16, 5)
	book := func(drawings, proof, target string) []byte {
		t.Helper()
		var workbook, rels, headers strings.Builder
		workbook.WriteString(`<workbook><sheets><sheet name="填写说明" id="cover"/>`)
		rels.WriteString(`<Relationships><Relationship Id="cover" Type="worksheet" Target="worksheets/cover.xml"/>`)
		inputs := []Input{{"[Content_Types].xml", []byte("<Types/>")}, {"xl/worksheets/cover.xml", []byte("<worksheet/>")}}
		for i, spec := range entrySheets {
			fmt.Fprintf(&workbook, `<sheet name="%s" id="s%d"/>`, spec.Name, i)
			fmt.Fprintf(&rels, `<Relationship Id="s%d" Type="worksheet" Target="worksheets/%s.xml"/>`, i, spec.Name)
			if spec.Name != "授课" {
				inputs = append(inputs, Input{"xl/worksheets/" + spec.Name + ".xml", []byte("<worksheet/>")})
				continue
			}
			for _, field := range spec.fields {
				headers.WriteString(`<c t="str"><v>` + field.header + `</v></c>`)
			}
		}
		rows := workbookRow(5, "C1", "2026-11-01", "D", "S1", "学员甲", "T1", "写作", "论文", "", "", "47", "", "", "", "", proof) +
			workbookRow(6, "C2", "2026-11-02", "D", "S2", "学员乙", "T1", "写作", "论文", "", "", "48", "", "", "", "https://example.org/c2", "", "旧表.png")
		return packedInputs(t, append(inputs,
			Input{"xl/workbook.xml", []byte(workbook.String() + `</sheets></workbook>`)},
			Input{"xl/_rels/workbook.xml.rels", []byte(rels.String() + `</Relationships>`)},
			Input{"xl/worksheets/授课.xml", []byte(`<worksheet><sheetData><row r="4">` + headers.String() + `</row>` + rows + `</sheetData><drawing id="d"/></worksheet>`)},
			Input{"xl/worksheets/_rels/授课.xml.rels", []byte(`<Relationships><Relationship Id="d" Type="drawing" Target="../drawings/part.xml"/></Relationships>`)},
			Input{"xl/drawings/part.xml", []byte(`<wsDr>` + drawings + `</wsDr>`)},
			Input{"xl/drawings/_rels/part.xml.rels", []byte(`<Relationships><Relationship Id="a" Type="image" Target="` + target + `"/><Relationship Id="b" Type="image" Target="/xl/media/second.png"/></Relationships>`)},
			Input{"xl/media/second.png", image2.Bytes()}, Input{"xl/media/first.png", image1.Bytes()},
		)...)
	}
	const target = "../media/first.png"
	rows, issues := ReadEntries(book(second+first, "", target), "lessons")
	if len(issues) != 0 || len(rows) != 2 || !bytes.Equal(rows[0].Pictures["授课凭证文件名"], image1.Bytes()) || !bytes.Equal(rows[1].Pictures["参会时间截图文件名"], image2.Bytes()) || rows[1].Fields["参会时间截图文件名"] != "旧表.png" {
		t.Fatalf("incorrect attachment assignment: %+v", issues)
	}
	for _, tc := range []struct {
		name, drawing, cell, target string
		line                        int
	}{
		{"duplicate cell", first + first, "", target, 5},
		{"title row", anchor("oneCellAnchor", "a", 16, 1), "", target, 2},
		{"wrong column", anchor("oneCellAnchor", "a", 14, 4), "", target, 5},
		{"missing lesson", anchor("oneCellAnchor", "a", 16, 9), "", target, 10},
		{"bad filename", first, "other.jpg", target, 5},
		{"unresolved id", anchor("twoCellAnchor", "missing", 16, 5), "", target, 6},
		{"unanchored", `<absoluteAnchor><pic/></absoluteAnchor>`, "", target, 0},
		{"linked file", first, "", "https://example.org/first.png", 0},
		{"path escape", first, "", "../../../xl/media/first.png", 0},
		{"two hundred and one pictures", strings.Repeat(first, 201), "", target, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, issues := ReadEntries(book(tc.drawing, tc.cell, tc.target), "lessons")
			if len(issues) == 0 || issues[0].Row != tc.line {
				t.Fatalf("unsafe association not rejected at correct row: %+v", issues)
			}
			for _, row := range rows {
				if tc.line == 0 || len(row.Pictures) != 0 {
					t.Fatalf("unsafe attachment retained on line %d", row.Line)
				}
			}
		})
	}
}
