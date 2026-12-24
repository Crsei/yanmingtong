package batch

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"yanmingtong/backend/internal/files"
)

//go:embed fields.json
var templateJSON []byte

type sheetSpec struct {
	Book, Name, Columns string
	Unique              []int
	fields              []columnSpec
}

type columnSpec struct {
	header, name, kind string
}

type workbookSchema struct {
	Sheets  []sheetSpec
	Choices map[string][]string
}

var templates = func() workbookSchema {
	var schema workbookSchema
	if err := json.Unmarshal(templateJSON, &schema); err != nil {
		panic(err)
	}
	for i := range schema.Sheets {
		schema.Sheets[i].parseColumns()
	}
	return schema
}()

func (s *sheetSpec) parseColumns() {
	for _, field := range strings.Split(s.Columns, "|") {
		header, kind, _ := strings.Cut(field, ":")
		s.fields = append(s.fields, columnSpec{header, strings.TrimLeft(header, "*△"), kind})
	}
}

const (
	coverSheet    = "填写说明"
	maxReadIssues = 100
	maxExpanded   = 256 << 20
	maxWorkbook   = 32 << 20
)

type uniqueCell struct {
	sheet string
	col   int
	value string
}

type batchReader struct {
	packet
	expanded, logical, books int
	seen                     map[uniqueCell]Issue
}

type workbookReader struct {
	*batchReader
	name, book  string
	meta        map[string]string
	zone        *time.Location
	date1904    bool
	attachments map[string]*attachment
}

func parse(inputs []Input) (*packet, error) {
	if len(inputs) == 0 || len(inputs) > 32 {
		return nil, errors.New("请选择 1 至 32 个 XLSX 工作簿或 ZIP 填报包")
	}
	r := &batchReader{seen: make(map[uniqueCell]Issue)}
	total := 0
	for _, in := range inputs {
		if !safeMember(in.Name) {
			return nil, errors.New("输入文件名无效")
		}
		if len(in.Data) > 128<<20-total {
			return nil, errors.New("上传文件总计不能超过 128 MiB")
		}
		total += len(in.Data)
	}
	for _, in := range inputs {
		var err error
		switch strings.ToLower(path.Ext(in.Name)) {
		case ".xlsx":
			err = r.workbook(in.Name, in.Data, nil)
		case ".zip":
			err = r.bundle(in)
		case ".pdf":
			if path.Base(in.Name) != "研明通-数据整理指南.pdf" {
				err = errors.New("请将附件和工作簿一起打包为 ZIP")
			}
		default:
			err = errors.New("只接受 XLSX 工作簿或 ZIP 填报包")
		}
		if err != nil {
			return nil, fmt.Errorf("%s：%w", in.Name, err)
		}
		if len(r.Issues) >= maxReadIssues {
			break
		}
	}
	if len(r.Rows) == 0 && len(r.Issues) == 0 {
		return nil, errors.New("没有可导入的数据，请从第 5 行开始填写；示例行不计入数据")
	}
	return &r.packet, nil
}

func safeMember(name string) bool {
	return len(name) <= 1024 && name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, `\:`) && strings.IndexFunc(name, unicode.IsControl) < 0
}

var errArchiveSize = errors.New("单个文件过大或累计解压大小超过 256 MiB")

// Reject oversized central directories before archive/zip builds its file index.
// These bounded packages have no need for a ZIP64 central directory.
func (r *batchReader) archive(data []byte, partLimit uint64) ([]*zip.File, error) {
	end := bytes.LastIndex(data, []byte("PK\x05\x06"))
	if end < 0 || len(data)-end < 22 || binary.LittleEndian.Uint32(data[end+12:]) > 4<<20 ||
		uint64(binary.LittleEndian.Uint32(data[end+16:]))+uint64(binary.LittleEndian.Uint32(data[end+12:])) != uint64(end) {
		return nil, errors.New("压缩目录无效或过大")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 8192 {
		return nil, errors.New("压缩文件损坏或条目数超过 8192")
	}
	seen := map[string]bool{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if !safeMember(name) || seen[key] || f.Flags&1 != 0 || (!f.Mode().IsRegular() && !f.Mode().IsDir()) {
			return nil, errors.New("压缩包存在不安全、重复、加密或非普通文件路径")
		}
		seen[key] = true
		if f.UncompressedSize64 > partLimit || f.UncompressedSize64 > uint64(maxExpanded-r.expanded) {
			return nil, errArchiveSize
		}
		r.expanded += int(f.UncompressedSize64)
	}
	return z.File, nil
}

// archive checks the declared size before allocation. Require EOF too, so the
// ZIP reader verifies both the actual length and the checksum.
func memberBytes(f *zip.File) ([]byte, error) {
	stream, err := f.Open()
	if err != nil {
		return nil, errors.New("无法打开压缩条目")
	}
	defer stream.Close()
	b := make([]byte, int(f.UncompressedSize64))
	_, err = io.ReadFull(stream, b)
	var tail [1]byte
	if n, e := stream.Read(tail[:]); err != nil || n != 0 || e != io.EOF {
		return nil, errors.New("压缩条目长度或校验和不匹配")
	}
	return b, nil
}

type attachment struct {
	file *zip.File
	data []byte
}

func (r *batchReader) bundle(in Input) error {
	files, err := r.archive(in.Data, maxWorkbook)
	if err != nil {
		return err
	}
	attachments := map[string]*attachment{}
	var books []*zip.File
	for _, f := range files {
		switch {
		case f.FileInfo().IsDir(), path.Base(f.Name) == "研明通-数据整理指南.pdf":
			continue
		case strings.EqualFold(path.Ext(f.Name), ".xlsx"):
			books = append(books, f)
		case strings.Contains("/"+f.Name, "/附件/"):
			attachments[f.Name] = &attachment{file: f}
		default:
			return fmt.Errorf("不支持的文件 %s，请仅放入工作簿、指南和附件目录", f.Name)
		}
	}
	if len(books) == 0 {
		return errors.New("压缩包内没有 XLSX 工作簿")
	}
	for _, f := range books {
		data, err := memberBytes(f)
		if err == nil {
			err = r.workbook(f.Name, data, attachments)
		}
		if err != nil {
			return fmt.Errorf("%s：%w", f.Name, err)
		}
		if len(r.Issues) >= maxReadIssues {
			return nil
		}
	}
	if len(r.Issues) == 0 {
		for _, f := range files {
			if a := attachments[f.Name]; a != nil && a.data == nil {
				return fmt.Errorf("附件 %s 未被工作簿引用，请核对相对路径", f.Name)
			}
		}
	}
	return nil
}

func (w *workbookReader) load(x *row, field, name string) string {
	if !safeMember(name) || !strings.HasPrefix(name, "附件/") || len(path.Base(name)) > 255 {
		return "请填写工作簿同目录下以 附件/ 开头的相对路径"
	}
	a := w.attachments[path.Join(path.Dir(w.name), name)]
	if a == nil {
		return "找不到对应附件，请将工作簿和附件目录一起打包为 ZIP"
	}
	if a.file.UncompressedSize64 == 0 {
		return "附件不能为空"
	}
	if x.Sheet == "发布资料" {
		if a.file.UncompressedSize64 > 16<<20 {
			return "发布资料附件不能超过 16 MiB"
		}
	} else if a.file.UncompressedSize64 > 10<<20 {
		return "私有附件不能超过 10 MiB"
	}
	mime := map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg"}[strings.ToLower(path.Ext(name))]
	if mime == "" {
		return "仅允许 PDF、PNG 或 JPEG 附件"
	}
	if a.data == nil {
		b, err := memberBytes(a.file)
		if err != nil {
			return "附件损坏，无法读取"
		}
		a.data = b
	}
	if len(a.data) > maxExpanded-w.logical {
		return "累计引用附件和单元格数据不能超过 256 MiB"
	}
	w.logical += len(a.data)
	if x.Sheet == "发布资料" {
		if http.DetectContentType(a.data) != mime {
			return "附件内容与文件类型不符"
		}
	} else if files.ValidateImport(path.Base(name), a.data) != nil {
		return "附件内容损坏或类型不符，请提交有效的 PDF、PNG 或 JPEG 文件"
	}
	if x.Files == nil {
		x.Files = map[string][]byte{}
	}
	x.Files[field] = a.data
	return ""
}

func (w *workbookReader) issue(sheet string, line int, field, msg string) {
	if len(w.Issues) >= maxReadIssues {
		return
	}
	// Prefer the concrete cause (e.g. a formula) to a second missing-value
	// message raised for the same field by a dependent rule.
	for i := len(w.Issues) - 1; i >= 0; i-- {
		prev := w.Issues[i]
		if prev.Book != w.name || prev.Sheet != sheet || prev.Row != line {
			break
		}
		if prev.Field == field {
			return
		}
	}
	w.Issues = append(w.Issues, Issue{w.name, sheet, line, field, msg})
}

func (r *batchReader) workbook(name string, data []byte, files map[string]*attachment) error {
	r.books++
	if r.books > 32 || len(data) > maxWorkbook {
		return errors.New("每批最多 32 份工作簿，每份不超过 32 MiB")
	}
	z, err := r.archive(data, 16<<20)
	if err != nil {
		return err
	}
	w := &workbookReader{batchReader: r, name: name, attachments: files, zone: time.UTC, meta: map[string]string{}}
	parts, err := w.parts(z)
	if err != nil {
		return err
	}
	for _, s := range templates.Sheets {
		if s.Book != "*" && parts.sheets[s.Name] != nil {
			if w.book != "" && w.book != s.Book {
				return errors.New("工作表来自不同模板，不能合并填报")
			}
			w.book = s.Book
		}
	}
	if w.book == "" {
		return errors.New("未识别出分岗模板，请检查工作表名称")
	}
	var specs []sheetSpec
	for _, s := range templates.Sheets {
		if s.Book == w.book || s.Book == "*" {
			if parts.sheets[s.Name] == nil {
				return fmt.Errorf("缺少工作表「%s」", s.Name)
			}
			specs = append(specs, s)
		}
	}
	if parts.sheets[coverSheet] == nil {
		return errors.New("缺少工作表「填写说明」")
	}
	if len(parts.sheets) != len(specs)+1 {
		return errors.New("存在模板之外的工作表，请核对表名")
	}
	if err := w.sheet(parts, sheetSpec{Name: coverSheet}); err != nil {
		return err
	}
	start := len(r.Rows)
	for _, s := range specs {
		if len(r.Issues) >= maxReadIssues {
			break
		}
		if err := w.sheet(parts, s); err != nil {
			return err
		}
	}
	// Untouched workbooks in the distributed ZIP can accompany a filled one.
	if len(r.Rows) != start || len(w.meta) != 0 {
		for i, label := range coverLabels {
			if w.meta[label] == "" {
				w.issue(coverSheet, 4+i/4, label, "缺少必填信息")
			}
		}
	}
	return nil
}

var coverLabels = []string{"部门编码", "数据截至", "填报人", "复核人", "批次版本", "数据来源", "时区", "交回日期"}

func (w *workbookReader) cover(line int, cells []xlsxCell) {
	for i := range 4 {
		label := coverLabels[(line-4)*4+i]
		if cells[2*i].value != label {
			w.issue(coverSheet, line, label, "首页字段名或位置与模板不符")
		}
		c := cells[2*i+1]
		if strings.TrimSpace(c.value) == "" {
			continue
		}
		kind := map[string]string{"数据截至": "time", "交回日期": "date"}[label]
		value, msg := w.value(columnSpec{name: label, kind: kind}, c)
		w.meta[label] = value
		if msg != "" {
			w.issue(coverSheet, line, label, msg)
			continue
		}
		switch label {
		case "部门编码":
			if w.Department == "" {
				w.Department = value
			} else if w.Department != value {
				w.issue(coverSheet, line, label, "一个批次只能填报同一个部门")
			}
		case "时区":
			loc, err := time.LoadLocation(value)
			if err != nil || value == "Local" {
				w.issue(coverSheet, line, label, "请填写有效时区，例如 Asia/Shanghai")
				continue
			}
			w.zone = loc
			if v := w.meta["数据截至"]; v != "" && !validLocalTime(v, loc) {
				w.issue(coverSheet, 4, "数据截至", "截止时点在所填时区内无效")
			}
		}
	}
}

func (w *workbookReader) data(s sheetSpec, line int, cells []xlsxCell) error {
	if s.Book == entryBook && (line > 504 || len(w.Rows) >= 500) {
		return errors.New("请从第 5 至 504 行填写，整份工作簿最多 500 条数据，请分批提交")
	}
	if len(w.Rows) >= 50000 {
		return errors.New("每批最多 50000 行，请分批提交")
	}
	x := &row{Book: w.book, Sheet: s.Name, Line: line, Meta: w.meta, Zone: w.zone, V: make(map[string]string, len(s.fields))}
	for i, col := range s.fields {
		c := cells[i]
		if strings.TrimSpace(c.value) == "" {
			if s.Book == entryBook && s.Name == "授课" && col.name != "日期" && col.name != "内容" && col.name != "类别" {
				// The old 17-column header predates the optional duration and
				// per-upload defaults. Keep reading it without inventing values.
				continue
			}
			if strings.HasPrefix(col.header, "*") {
				w.issue(s.Name, line, col.name, "必填项不能为空")
			}
			continue
		}
		v, msg := w.value(col, c)
		x.V[col.name] = v
		if msg == "" && col.kind == "path" {
			msg = w.load(x, col.name, v)
		}
		if msg != "" {
			w.issue(s.Name, line, col.name, msg)
		}
	}
	if s.Book == entryBook && s.Name == "授课" && x.get("实际分钟") == "" && (x.get("实际课时") != "" || x.get("结束时间") != "") {
		if field, msg := lessonMinutes(x.V); msg != "" {
			w.issue(s.Name, line, field, msg)
		}
	}
	x.Key = x.get(s.fields[0].name)
	if strings.HasPrefix(x.Key, "例：") || strings.HasPrefix(x.Key, "例:") {
		w.issue(s.Name, line, s.fields[0].name, "不能把示例行复制到数据区")
	}
	if utf8.RuneCountInString(x.Key) > 255 {
		w.issue(s.Name, line, s.fields[0].name, "首列业务编号不能超过 255 个字符")
	}
	for _, i := range s.Unique {
		col := s.fields[i]
		v := x.get(col.name)
		if v == "" {
			continue
		}
		key := uniqueCell{s.Name, i, v}
		if s.Name == "待核实" {
			key.sheet = w.book + s.Name
		}
		if col.kind == "path" {
			key.value = path.Join(path.Dir(w.name), v)
		}
		if prev, found := w.seen[key]; found {
			w.issue(s.Name, line, col.name, fmt.Sprintf("与 %s「%s」第 %d 行重复", prev.Book, prev.Sheet, prev.Row))
		} else {
			w.seen[key] = Issue{Book: w.name, Sheet: s.Name, Row: line}
		}
	}
	w.conditions(x)
	w.Rows = append(w.Rows, x)
	return nil
}
