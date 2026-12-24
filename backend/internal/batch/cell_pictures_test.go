package batch

import (
	"archive/zip"
	"strings"
	"testing"
)

func pictureWorkbook(t *testing.T, entries ...Input) *workbookParts {
	t.Helper()
	files, err := new(batchReader).archive(packedInputs(t, entries...), 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	p := &workbookParts{files: make(map[string]*zip.File)}
	for _, f := range files {
		p.files[f.Name] = f
	}
	return p
}

func excelPictureEntries() []Input {
	return []Input{
		{"xl/metadata.xml", []byte(`<metadata xmlns:xlrd="http://schemas.microsoft.com/office/spreadsheetml/2017/richdata">
			<metadataTypes><metadataType name="XLDAPR"/><metadataType name="XLRICHVALUE"/></metadataTypes>
			<futureMetadata name="XLDAPR"><bk><extLst><ext/></extLst></bk></futureMetadata>
			<futureMetadata name="XLRICHVALUE">
				<bk><extLst><ext><xlrd:rvb i="2"/></ext></extLst></bk>
				<bk><extLst><ext><xlrd:rvb i="0"/></ext></extLst></bk>
				<bk><extLst><ext><xlrd:rvb i="1"/></ext></extLst></bk>
			</futureMetadata>
			<cellMetadata><bk><rc t="1" v="0"/></bk></cellMetadata>
			<valueMetadata>
				<bk><rc t="1" v="0"/></bk>
				<bk><rc t="2" v="1"/></bk>
				<bk><rc t="1" v="0"/><rc t="2" v="0"/></bk>
				<bk><rc t="2" v="2"/></bk>
			</valueMetadata>
		</metadata>`)},
		{"xl/richData/rdrichvaluestructure.xml", []byte(`<rvStructures>
			<s t="_other"><k n="Text" t="s"/></s>
			<s t="_localImage"><k n="CalcOrigin" t="i"/><k n="_rvRel:LocalImageIdentifier" t="i"/></s>
			<s t="_localImage"><k n="_rvRel:LocalImageIdentifier" t="i"/><k n="Text" t="s"/></s>
		</rvStructures>`)},
		{"xl/richData/rdrichvalue.xml", []byte(`<rvData>
			<rv s="1"><fb t="e">#VALUE!</fb><v>5</v><v>1</v></rv>
			<rv s="0"><v>1</v></rv>
			<rv s="2"><v>0</v><v>参会时间</v></rv>
		</rvData>`)},
		{"xl/richData/richValueRel.xml", []byte(`<richValueRels xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><rel r:id="rId9"/><rel r:id="rId4"/></richValueRels>`)},
		{"xl/richData/_rels/richValueRel.xml.rels", []byte(`<Relationships>
			<Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/a.jpeg"/>
			<Relationship Id="rId9" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/b.png"/>
		</Relationships>`)},
		{"xl/media/a.jpeg", nil}, {"xl/media/b.png", nil},
	}
}

func TestCellPicturesExcelValueMetadata(t *testing.T) {
	p := pictureWorkbook(t, excelPictureEntries()...)
	var pics cellPictures
	for _, tc := range []struct{ vm, path string }{
		{"3", "xl/media/b.png"}, {"1", ""}, {"2", "xl/media/a.jpeg"}, {"4", ""}, {"3", "xl/media/b.png"},
	} {
		got, err := pics.resolve(p, xmlCell{Meta: tc.vm, Type: "e", Value: "#VALUE!"})
		if err != nil || got != p.files[tc.path] {
			t.Errorf("vm=%s got %v, %v; want %q", tc.vm, got, err, tc.path)
		}
	}
	for _, vm := range []string{"0", "5", "-1", "4294967295"} {
		if _, err := pics.resolve(p, xmlCell{Meta: vm}); err == nil {
			t.Errorf("accepted invalid vm %s", vm)
		}
	}
}

func TestCellPicturesExcelBrokenReferences(t *testing.T) {
	for _, tc := range []struct {
		name, old, replacement string
	}{
		{"type", `t="2" v="1"`, `t="3" v="1"`},
		{"ambiguous block", `<rc t="2" v="1"/>`, `<rc t="2" v="1"/><rc t="2" v="2"/>`},
		{"missing block", `t="2" v="1"`, `t="2" v="3"`},
		{"missing rich value", `rvb i="0"`, `rvb i="3"`},
		{"ambiguous binding", `<xlrd:rvb i="0"/>`, `<xlrd:rvb i="2"/><xlrd:rvb i="0"/>`},
		{"invalid structure", `rv s="1"`, `rv s="4294967295"`},
		{"invalid key", `LocalImageIdentifier" t="i"`, `LocalImageIdentifier" t="s"`},
		{"missing field", `<v>5</v><v>1</v>`, `<v>5</v>`},
		{"invalid relation index", `<v>5</v><v>1</v>`, `<v>5</v><v>-1</v>`},
		{"unknown relationship", `r:id="rId4"`, `r:id="rId5"`},
		{"wrong kind", `/image" Target="../media/a.jpeg"`, `/hyperlink" Target="../media/a.jpeg"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := excelPictureEntries()
			for i, entry := range entries {
				if strings.Contains(string(entry.Data), tc.old) {
					entries[i].Data = []byte(strings.Replace(string(entry.Data), tc.old, tc.replacement, 1))
					break
				}
			}
			p := pictureWorkbook(t, entries...)
			if got, err := new(cellPictures).resolve(p, xmlCell{Meta: "2"}); err == nil || got != nil {
				t.Fatalf("broken reference resolved to %v, %v", got, err)
			}
		})
	}
}

func TestCellPicturesWPSLocalID(t *testing.T) {
	const id = "ID_A16C8CE6E39B4F25934D584A1C41E1E1"
	const picture = `<etc:cellImage><xdr:pic>
		<xdr:nvPicPr><xdr:cNvPr name="` + id + `"/></xdr:nvPicPr>
		<xdr:blipFill><a:blip r:embed="rId7"/></xdr:blipFill>
	</xdr:pic></etc:cellImage>`
	workbook := func(body string) *workbookParts {
		return pictureWorkbook(t,
			Input{"xl/cellimages.xml", []byte(`<etc:cellImages xmlns:etc="http://www.wps.cn/officeDocument/2017/etCustomData" xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + body + `</etc:cellImages>`)},
			Input{"xl/_rels/cellimages.xml.rels", []byte(`<Relationships><Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/local.png"/></Relationships>`)},
			Input{"xl/media/local.png", nil},
		)
	}
	const call = `DISPIMG("` + id + `",1)`
	p := workbook(picture)
	var pics cellPictures
	for _, formula := range []string{call, `_xlfn.` + call, `=DISPIMG("` + id + `", 0)`} {
		got, err := pics.resolve(p, xmlCell{Formula: &formula})
		if err != nil || got != p.files["xl/media/local.png"] {
			t.Errorf("%s resolved to %v, %v", formula, got, err)
		}
	}
	for _, body := range []string{
		picture + picture,
		strings.Replace(picture, id, "ID_OTHER", 1),
		strings.Replace(picture, "rId7", "rId1", 1),
		strings.Replace(picture, "r:embed", `r:link="external" r:embed`, 1),
		strings.Replace(picture, `<a:blip`, `<a:blip r:embed="rId1"/><a:blip`, 1),
	} {
		formula := call
		if got, err := new(cellPictures).resolve(workbook(body), xmlCell{Formula: &formula}); err == nil || got != nil {
			t.Errorf("invalid WPS reference resolved to %v, %v", got, err)
		}
	}
}

func TestCellPicturesIgnoreFormulaResults(t *testing.T) {
	p := pictureWorkbook(t, excelPictureEntries()...)
	var pics cellPictures
	for _, formula := range []string{
		`SUM(A1:A2)`, `_xlfn.IMAGE("https://example.com/a.png")`, `DISPIMG("https://example.com/a.png",1)`,
		`DISPIMG("ID_a"&A1,1)`, `DISPIMG("ID_a",1)&A1`, `DISPIMG("ID_a",A1)`, `DISPIMG("ID_a",1,2)`,
	} {
		got, err := pics.resolve(p, xmlCell{Formula: &formula, Meta: "2", Value: `=DISPIMG("ID_a",1)`})
		if got != nil || err != nil {
			t.Errorf("%s should fall through to the formula ban, got %v, %v", formula, got, err)
		}
	}
}

func TestCellPicturesPreserveFormulaBan(t *testing.T) {
	var lesson sheetSpec
	for _, sheet := range entrySheets {
		if sheet.Name == "授课" {
			lesson = sheet
			break
		}
	}
	var worksheet strings.Builder
	worksheet.WriteString(`<worksheet><sheetData><row r="4">`)
	for _, field := range lesson.fields {
		worksheet.WriteString(`<c t="str"><v>` + field.header + `</v></c>`)
	}
	worksheet.WriteString(`</row><row r="5">
		<c r="P5" t="e" vm="2"><f>SUM(A1:A2)</f><v>#VALUE!</v></c>
		<c r="Q5" t="str"><f>DISPIMG("https://example.com/a.png",1)</f><v>=DISPIMG("ID_a",1)</v></c>
	</row></sheetData></worksheet>`)
	const source = "xl/worksheets/sheet5.xml"
	p := pictureWorkbook(t, append(excelPictureEntries(), Input{source, []byte(worksheet.String())})...)
	p.sheets = map[string]*zip.File{lesson.Name: p.files[source]}
	w := workbookReader{batchReader: new(batchReader), book: entryBook}
	if err := w.sheet(p, lesson); err != nil {
		t.Fatal(err)
	}
	if len(w.Issues) != 2 {
		t.Fatalf("expected both formula cells to be rejected, got %+v", w.Issues)
	}
	for _, issue := range w.Issues {
		if issue.Row != 5 || !strings.Contains(issue.Message, "禁止公式") {
			t.Errorf("wrong formula error: %+v", issue)
		}
	}
}
