package exports

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"yanmingtong/backend/internal/domain"
)

// SpreadsheetML, with no external relationships, macros, links or formulas.
// Write rows directly into the ZIP; only the compressed response survives to
// commit. A failed or oversized export never sends a partial spreadsheet.
const (
	spreadsheet = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relations   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageRels = "http://schemas.openxmlformats.org/package/2006/relationships"
	content     = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	parts       = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>
<Override PartName="/xl/workbook.xml" ContentType="` + content + `sheet.main+xml"/>
<Override PartName="/xl/styles.xml" ContentType="` + content + `styles+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="` + content + `worksheet+xml"/>
<Override PartName="/xl/worksheets/sheet2.xml" ContentType="` + content + `worksheet+xml"/>
</Types>`
	rootRels = `<Relationships xmlns="` + packageRels + `"><Relationship Id="rId1" Type="` + relations + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	bookRels = `<Relationships xmlns="` + packageRels + `">
<Relationship Id="rId1" Type="` + relations + `/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="` + relations + `/worksheet" Target="worksheets/sheet2.xml"/>
<Relationship Id="rId3" Type="` + relations + `/styles" Target="styles.xml"/>
</Relationships>`
	styles = `<styleSheet xmlns="` + spreadsheet + `">
<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font></fonts>
<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF2854BB"/><bgColor indexed="64"/></patternFill></fill></fills>
<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/></cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`
)

type column struct {
	label   string
	width   int
	numeric bool
}

func text(label string) column {
	width := 22
	if strings.HasSuffix(label, "编号") {
		width = 42
	}
	return column{label, width, false}
}

func number(label string) column { return column{label, 22, true} }

type worksheet struct {
	*bufio.Writer
	columns []column
	rows    int
}

// Only trusted decimal columns may be numbers. Excel rounds beyond 15 digits,
// so larger values stay exact text. Never let client text select the cell type.
var decimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
var escapeToken = regexp.MustCompile(`_x[0-9a-fA-F]{4}_`)

func (s *worksheet) row(values []string) error {
	if s.rows >= 1048576 {
		return tooLarge()
	}
	s.rows++
	row := strconv.Itoa(s.rows)
	s.WriteString(`<row r="` + row + `">`)
	for i, value := range values {
		s.WriteString(`<c r="`)
		s.WriteByte('A' + byte(i)) // Both sheets use fewer than 26 columns.
		s.WriteString(row)
		if s.rows == 1 {
			s.WriteString(`" s="1`)
		} else if s.columns[i].numeric && len(value)-strings.Count(value, ".")-strings.Count(value, "-") <= 15 && decimal.MatchString(value) {
			s.WriteString(`" t="n"><v>` + value + `</v></c>`)
			continue
		}
		if len(value) > 32767 {
			units := 0
			for _, ch := range value {
				units += utf16.RuneLen(ch)
			}
			if units > 32767 {
				return domain.Conflict("cell_too_long", "单元格内容超过 Excel 长度限制，请缩小范围或核对原始记录")
			}
		}
		// Explicit inline strings are literal even when the first character is
		// '=', '+', '-' or '@'. Preserve literal OOXML escape-looking names too.
		s.WriteString(`" t="inlineStr"><is><t xml:space="preserve">`)
		if strings.Contains(value, "_x") {
			value = escapeToken.ReplaceAllStringFunc(value, func(v string) string { return "_x005F" + v })
		}
		if err := xml.EscapeText(s, []byte(value)); err != nil {
			return err
		}
		s.WriteString(`</t></is></c>`)
	}
	_, err := s.WriteString(`</row>`)
	return err
}

func tooLarge() error {
	return domain.Conflict("export_too_large", "本次数据超过工作簿上限，请按期间或学生编号分批导出")
}

type sheetLimit struct {
	out  io.Writer
	left int
}

func (l *sheetLimit) Write(p []byte) (int, error) {
	if len(p) > l.left {
		return 0, tooLarge()
	}
	l.left -= len(p)
	return l.out.Write(p)
}

func writeSheet(z *zip.Writer, path string, cols []column, fill func(*worksheet) error) (int, error) {
	out, err := z.Create(path)
	if err != nil {
		return 0, err
	}
	s := &worksheet{Writer: bufio.NewWriter(&sheetLimit{out, 64 << 20}), columns: cols}
	s.WriteString(`<worksheet xmlns="` + spreadsheet + `"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
	headers := make([]string, len(cols))
	for i, c := range cols {
		fmt.Fprintf(s, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, c.width)
		headers[i] = c.label
	}
	s.WriteString(`</cols><sheetData>`)
	if err := s.row(headers); err != nil {
		return 0, err
	}
	if err := fill(s); err != nil {
		return 0, err
	}
	fmt.Fprintf(s, `</sheetData><autoFilter ref="A1:%c%d"/></worksheet>`, 'A'+len(cols)-1, s.rows)
	return s.rows - 1, s.Flush()
}

func workbook(title string, cols []column, info [][]string, fill func(*worksheet) error) ([]byte, int, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	// Sheet names are fixed report titles, never sourced from user input.
	book := `<workbook xmlns="` + spreadsheet + `" xmlns:r="` + relations + `"><bookViews><workbookView/></bookViews><sheets><sheet name="` + title + `" sheetId="1" r:id="rId1"/><sheet name="导出范围" sheetId="2" r:id="rId2"/></sheets></workbook>`
	for _, p := range []struct{ name, body string }{
		{"[Content_Types].xml", parts}, {"_rels/.rels", rootRels}, {"xl/workbook.xml", book}, {"xl/_rels/workbook.xml.rels", bookRels}, {"xl/styles.xml", styles},
	} {
		out, err := z.Create(p.name)
		if err != nil {
			return nil, 0, err
		}
		if _, err := io.WriteString(out, p.body); err != nil {
			return nil, 0, err
		}
	}
	count, err := writeSheet(z, "xl/worksheets/sheet1.xml", cols, fill)
	if err != nil {
		return nil, 0, err
	}
	_, err = writeSheet(z, "xl/worksheets/sheet2.xml", []column{text("项目"), {"导出范围", 98, false}}, func(s *worksheet) error {
		for _, line := range info {
			if err := s.row(line); err != nil {
				return err
			}
		}
		return s.row([]string{"数据行数", strconv.Itoa(count)})
	})
	if err != nil {
		return nil, 0, err
	}
	if err := z.Close(); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), count, nil
}
