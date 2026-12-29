package batch

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Never evaluate formulas, fetch linked resources or allocate a grid based
// on worksheet dimension hints. Only the management lesson sheet takes images.
type workbookParts struct {
	files        map[string]*zip.File
	sheets       map[string]*zip.File
	shared       []string
	inCell       cellPictures
	pictures     []entryPicture
	lesson       lessonLayout
	singleLesson bool
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

var errXML = errors.New("工作簿 XML 结构不正确或已损坏")

// consumed names the element, if any, for which visit consumes the closing
// tag as well. A self-closing element can end without advancing InputOffset.
func readPart(f *zip.File, consumed string, visit func(*xml.Decoder, xml.StartElement) error) error {
	if f == nil {
		return errors.New("工作簿缺少必要的 XLSX 部件")
	}
	r, err := f.Open()
	if err != nil {
		return errXML
	}
	defer r.Close()
	d := xml.NewDecoder(r)
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errXML
		}
		switch t := tok.(type) {
		case xml.Directive:
			return errXML
		case xml.EndElement:
			depth--
		case xml.StartElement:
			if depth >= 128 {
				return errXML
			}
			if err := visit(d, t); err != nil {
				return err
			}
			if t.Name.Local != consumed {
				depth++
			}
		}
	}
}

func (w *workbookReader) parts(files []*zip.File) (*workbookParts, error) {
	byName := make(map[string]*zip.File, len(files))
	links := map[string]string{}
	for _, f := range files {
		name := strings.ToLower(f.Name)
		if (strings.HasSuffix(name, ".bin") && !strings.HasPrefix(name, "xl/printersettings/")) || strings.HasPrefix(name, "xl/externallinks/") || strings.HasPrefix(name, "xl/embeddings/") || strings.HasPrefix(name, "xl/macrosheets/") || name == "xl/connections.xml" {
			return nil, errors.New("禁止宏、嵌入对象和外部数据源")
		}
		byName[f.Name] = f
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		err := readPart(f, "", func(_ *xml.Decoder, e xml.StartElement) error {
			if e.Name.Local != "Relationship" {
				return nil
			}
			kind := strings.ToLower(path.Base(attr(e, "Type")))
			if strings.Contains(kind, "vba") || strings.Contains(kind, "macro") || kind == "externallink" || (strings.EqualFold(attr(e, "TargetMode"), "External") && kind != "hyperlink") {
				return errors.New("工作簿不能含宏或外部数据链接")
			}
			if f.Name == "xl/_rels/workbook.xml.rels" && kind == "worksheet" {
				id, target := attr(e, "Id"), attr(e, "Target")
				if !strings.HasPrefix(target, "/") {
					target = "xl/" + target
				}
				target = strings.TrimPrefix(target, "/")
				if id == "" || links[id] != "" || !safeMember(target) || !strings.HasPrefix(target, "xl/worksheets/") {
					return errors.New("工作表路径无效或重复")
				}
				links[id] = target
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if err := readPart(byName["[Content_Types].xml"], "", func(_ *xml.Decoder, e xml.StartElement) error {
		mime := strings.ToLower(attr(e, "ContentType"))
		if strings.Contains(mime, "macro") || strings.Contains(mime, "vba") {
			return errors.New("禁止导入含宏工作簿")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	p := &workbookParts{files: byName, sheets: make(map[string]*zip.File)}
	seen := map[string]bool{}
	err := readPart(byName["xl/workbook.xml"], "", func(_ *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "workbookPr":
			if v := attr(e, "date1904"); v != "" {
				value, err := strconv.ParseBool(v)
				if err != nil {
					return errXML
				}
				w.date1904 = value
			}
		case "externalReference":
			return errors.New("禁止工作簿外部引用")
		case "sheet":
			name, target := attr(e, "name"), links[attr(e, "id")]
			if name == "" || p.sheets[name] != nil || seen[target] || byName[target] == nil {
				return errors.New("工作表缺失、重复或引用错误")
			}
			seen[target] = true
			p.sheets[name] = byName[target]
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(seen) != len(links) {
		return nil, errors.New("存在未登记的工作表")
	}
	if ss := byName["xl/sharedStrings.xml"]; ss != nil {
		err = readPart(ss, "si", func(d *xml.Decoder, e xml.StartElement) error {
			if e.Name.Local != "si" {
				return nil
			}
			if len(p.shared) >= 500000 {
				return errors.New("共享文本过多，请分批提交")
			}
			var text cellText
			if d.DecodeElement(&text, &e) != nil {
				return errXML
			}
			p.shared = append(p.shared, text.string())
			return nil
		})
	}
	return p, err
}

// Excel can split a string into styled runs. Phonetic annotations are not data.
type cellText struct {
	Plain string   `xml:"t"`
	Runs  []string `xml:"r>t"`
}

var excelEscape = regexp.MustCompile(`_x[0-9A-Fa-f]{4}_`)

func (t cellText) string() string {
	v := t.Plain
	if len(t.Runs) > 0 {
		v = strings.Join(t.Runs, "")
	}
	if !strings.Contains(v, "_x") {
		return v
	}
	// Single pass: _x005F_x000D_ encodes the literal text _x000D_.
	return excelEscape.ReplaceAllStringFunc(v, func(s string) string {
		code, _ := strconv.ParseUint(s[2:6], 16, 16)
		return string(rune(code))
	})
}

type xlsxCell struct{ value, kind string }

type xmlCell struct {
	Ref     string   `xml:"r,attr"`
	Meta    string   `xml:"vm,attr"`
	Type    string   `xml:"t,attr"`
	Value   string   `xml:"v"`
	Inline  cellText `xml:"is"`
	Formula *string  `xml:"f"`
}

func (c xmlCell) decode(shared []string) (xlsxCell, error) {
	v := c.Value
	switch c.Type {
	case "s":
		i, err := strconv.Atoi(v)
		if err != nil || i < 0 || i >= len(shared) {
			return xlsxCell{}, errors.New("共享文本引用无效")
		}
		v = shared[i]
	case "inlineStr":
		v = c.Inline.string()
	case "str", "d", "n", "":
	case "b", "e":
		return xlsxCell{}, errors.New("不接受布尔值或 Excel 错误值")
	default:
		return xlsxCell{}, errors.New("无法识别单元格类型")
	}
	return xlsxCell{v, c.Type}, nil
}

func cellPosition(ref string) (int, int) {
	col, i := 0, 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = 26*col + int(ref[i]-'A') + 1
		if col > 16384 {
			return 0, 0
		}
		i++
	}
	line, err := strconv.Atoi(ref[i:])
	if err != nil || line < 1 || line > 1048576 {
		return 0, 0
	}
	return col, line
}

var countFormula = regexp.MustCompile(`(?i)^COUNTA\('?(\p{Han}+)'?!\$?A\$?5:\$?A\$?1048576\)$`)

func (w *workbookReader) sheet(p *workbookParts, s sheetSpec) error {
	cover := s.Name == coverSheet
	lesson := s.Book == entryBook && s.Name == "授课"
	single := p.singleLesson
	lastMerged := 0
	width := len(s.fields)
	if cover {
		width = 8
	}
	cells := make([]xlsxCell, width)
	last := 0
	header := false
	var drawing string
	err := readPart(p.sheets[s.Name], "row", func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "drawing":
			if s.Book != entryBook {
				return nil
			}
			if s.Name == "合同" || s.Name == "收款" {
				return fmt.Errorf("「%s」不能贴图。请填写文件名，另选附件或随 ZIP 上传。", s.Name)
			}
			if s.Name != "授课" {
				return fmt.Errorf("「%s」不能放置图片。请放在「授课」表对应行的凭证或参会时间截图列。", s.Name)
			}
			if drawing != "" || attr(e, "id") == "" {
				return errors.New("「授课」表的图片图层重复或缺少引用，请重新插入图片")
			}
			drawing = attr(e, "id")
			return nil
		case "mergeCell":
			start, end, _ := strings.Cut(attr(e, "ref"), ":")
			_, a := cellPosition(start)
			_, b := cellPosition(end)
			lastMerged = max(lastMerged, b)
			if a == 0 || b < a || !cover && b >= 4 || cover && a <= 5 && b >= 4 {
				return fmt.Errorf("「%s」填写区和表头不能合并单元格", s.Name)
			}
			return nil
		case "c":
			return errXML
		case "row":
		default:
			return nil
		}
		line := last + 1
		if v := attr(e, "r"); v != "" {
			var err error
			line, err = strconv.Atoi(v)
			if err != nil || line <= last || line > 1048576 {
				return fmt.Errorf("「%s」行号无效或重复", s.Name)
			}
		}
		last = line
		clear(cells)
		filled, err := w.readCells(d, p, s, line, cells)
		if err != nil {
			return err
		}
		if lesson && !header && (line == 4 || single && line < 4) {
			if layout, ok := matchLessonHeader(line, cells); ok {
				p.lesson, header = layout, true
				return nil
			}
			if single {
				if looksLikeLessonHeader(cells) {
					return errors.New("「授课」表头不完整、重复或顺序错误，请按日期至参会时间截图的顺序填写")
				}
				return nil
			}
		}
		switch {
		case lesson && p.lesson.header != 0:
			if filled && len(w.Issues) < maxEntryIssues {
				return w.lessonRow(p.lesson, line, cells)
			}
		case single:
			return errors.New("请在前 4 行内填写完整授课表头（日期至参会时间截图）")
		case cover:
			if line == 4 || line == 5 {
				w.cover(line, cells)
			}
		case line == 4:
			header = true
			for i, col := range s.fields {
				title := col.header
				if s.Book == entryBook {
					if s.Name == "合同" || s.Name == "收款" {
						// Required columns use color, not a prefix, in this template.
						title = col.name
					}
					// Keep both generations of the filename-only template usable.
					if (col.name == "参会时间截图文件名" || col.name == "登录标识") && cells[i].value == "*"+title {
						continue
					}
					if s.Name == "授课" && (col.name == "授课凭证文件名" || col.name == "参会时间截图文件名") && cells[i].value != title {
						title = strings.TrimSuffix(col.name, "文件名") + "（贴图或文件名）"
					}
				}
				if cells[i].value != title {
					w.issue(s.Name, line, col.name, "表头必须与模板完全一致："+title)
				}
			}
		case line >= 5 && filled:
			if line > 5004 {
				return fmt.Errorf("「%s」第 %d 行超出 5000 行填写范围，请分批提交", s.Name, line)
			}
			if s.Book == entryBook || len(w.Issues) < maxReadIssues {
				return w.data(s, line, cells)
			}
		}
		return nil
	})
	if err == nil && single && !header {
		return errors.New("请在前 4 行内填写完整授课表头（日期至参会时间截图）")
	}
	if err == nil && single && lastMerged >= p.lesson.header {
		return errors.New("「授课」填写区和表头不能合并单元格")
	}
	if err == nil && !cover && !header {
		w.issue(s.Name, 4, "表头", "缺少模板第 4 行表头")
	}
	if err == nil && drawing != "" {
		return p.readDrawing(p.sheets[s.Name].Name, drawing)
	}
	return err
}

// Non-data regions are titles, the sample row, and the cover's directory
// and instructions. Do not silently discard filled cells alongside them.
func workbookPosition(cover bool, line, col, tabs int) bool {
	if !cover {
		switch line {
		case 1:
			return col == 1 || col == 2 || col == 7
		case 2:
			return col == 1
		default:
			return true
		}
	}
	switch {
	case line == 1:
		return col == 1 || col == 7
	case line == 2:
		return col == 1
	case line == 4 || line == 5:
		return true
	case line >= 7 && line <= 6+tabs:
		return col == 1 || col == 2 || col == 4 || col == 8
	case line >= 8+tabs && line <= 13+tabs:
		return col == 1 || col == 3
	default:
		return false
	}
}

func (w *workbookReader) readCells(d *xml.Decoder, p *workbookParts, s sheetSpec, line int, cells []xlsxCell) (bool, error) {
	filled := false
	last := 0
	for {
		t, err := d.Token()
		if err != nil {
			return false, errXML
		}
		if _, ok := t.(xml.EndElement); ok {
			return filled, nil
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		if e.Name.Local != "c" {
			return false, errXML
		}
		var c xmlCell
		if d.DecodeElement(&c, &e) != nil {
			return false, errXML
		}
		col := last + 1
		if c.Ref != "" {
			var n int
			col, n = cellPosition(c.Ref)
			if n != line || col <= last {
				return false, fmt.Errorf("「%s」第 %d 行单元格坐标错误或重复", s.Name, line)
			}
		}
		last = col
		field := c.Ref
		if p.lesson.header != 0 {
			field = p.lesson.field(col)
		} else if col <= len(s.fields) {
			field = s.fields[col-1].name
		} else if s.Name == coverSheet && (line == 4 || line == 5) && col <= 8 {
			field = coverLabels[(line-4)*4+(col-1)/2]
		}
		if s.Book == entryBook && s.Name == "授课" && (c.Meta != "" || c.Formula != nil) {
			picture, err := p.inCell.resolve(p, c)
			if err != nil {
				w.issue(s.Name, line, field, err.Error())
				continue
			}
			if picture != nil {
				if c.Formula == nil && c.Type != "e" && (c.Value != "" || c.Inline.string() != "") {
					w.issue(s.Name, line, field, "同一格不能同时放置单元格图片和文字。")
					continue
				}
				if err := p.addPicture(line, col, picture); err != nil {
					return false, err
				}
				continue
			}
		}
		if c.Formula != nil {
			// Only the original summary counts, never their cached results.
			if s.Name == coverSheet && col == 8 && line >= 8 && line < 7+len(p.sheets) {
				m := countFormula.FindStringSubmatch(*c.Formula)
				if m != nil && m[1] == cells[1].value && p.sheets[m[1]] != nil {
					continue
				}
			}
			w.issue(s.Name, line, field, "禁止公式，请仅粘贴值")
			continue
		}
		cell, err := c.decode(p.shared)
		if err != nil {
			w.issue(s.Name, line, field, err.Error())
			continue
		}
		if cell.value == "" {
			continue
		}
		w.logical += len(cell.value)
		if w.logical > maxExpanded {
			return false, errors.New("累计引用数据量过大，请分批提交")
		}
		if len(cell.value) > 128<<10 || strings.ContainsRune(cell.value, 0) {
			w.issue(s.Name, line, field, "文本过长或包含非法字符")
			continue
		}
		if col > len(cells) || !p.singleLesson && !workbookPosition(s.Name == coverSheet, line, col, len(p.sheets)) {
			w.issue(s.Name, line, field, "模板填写范围以外不能有数据")
			continue
		}
		cells[col-1] = cell
		if strings.TrimSpace(cell.value) != "" {
			filled = true
		}
	}
}
