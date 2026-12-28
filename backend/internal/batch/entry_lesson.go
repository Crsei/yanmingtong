package batch

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The first ten headings identify a lesson sheet. Never guess a column by the
// data beneath it: both filename fields and both monetary fields are optional.
var lessonColumns = [...]columnSpec{
	{"日期", "日期", ""},
	{"学生姓名", "学生姓名", ""},
	{"内容", "内容", ""},
	{"类别", "类别", ""},
	{"时间段", "时间段", ""},
	{"实际上课/分钟", "实际分钟", "posint"},
	{"实际课时", "实际课时", "units"},
	{"课时费", "课时费（元）", "yuan"},
	{"录屏链接/网盘链接/相关截图证明/本地录制文件", "录屏或网盘链接", ""},
	{"参会时间截图", "参会时间截图文件名", ""},
	{"部门编码", "部门编码", ""},
	{"老师登录标识", "老师登录标识", ""},
	{"学号", "学号", ""},
	{"课次编号", "课次编号", ""},
	{"时薪(元)", "时薪（元）", "yuan"},
	{"授课凭证文件名", "授课凭证文件名", ""},
}

type lessonLayout struct {
	header, offset int // header == 0 retains the original 17-column template
	present        [len(lessonColumns)]bool
}

func halfWidth(r rune) rune {
	if r >= '！' && r <= '～' {
		return r - '！' + '!'
	}
	return r
}

func lessonHeading(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return halfWidth(r)
	}, s)
	s = strings.Trim(s, "*★")
	if strings.HasPrefix(s, "类别:") || strings.HasPrefix(s, "类别(") && strings.HasSuffix(s, ")") {
		return "类别"
	}
	return s
}

func looksLikeLessonHeader(cells []xlsxCell) bool {
	for _, c := range cells {
		switch lessonHeading(c.value) {
		case "日期", "学生姓名", "实际上课/分钟", "实际课时", "参会时间截图":
			return true
		}
	}
	return false
}

func matchLessonHeader(line int, cells []xlsxCell) (lessonLayout, bool) {
	layout := lessonLayout{header: line}
	switch lessonHeading(cells[0].value) {
	case "", "序号", "编号", "序", "No.", "No", "NO.", "NO", "#":
		layout.offset = 1
	case "日期":
	default:
		return lessonLayout{}, false
	}
	for i, c := range cells[layout.offset:] {
		heading := lessonHeading(c.value)
		if i >= 10 && heading == "" {
			continue
		}
		if i >= len(lessonColumns) || heading != lessonColumns[i].header {
			return lessonLayout{}, false
		}
		layout.present[i] = true
	}
	return layout, true
}

func (l lessonLayout) field(col int) string {
	i := col - l.offset - 1
	if i < 0 {
		return "序号"
	}
	if i >= len(l.present) || !l.present[i] {
		return fmt.Sprintf("第 %d 列", col)
	}
	return lessonColumns[i].name
}

func (w *workbookReader) lessonRow(layout lessonLayout, line int, cells []xlsxCell) error {
	issue := func(field, msg string) { w.issue("授课", line, field, msg) }
	if layout.offset != 0 {
		if strings.TrimSpace(cells[0].value) != "" {
			if _, msg := w.value(columnSpec{kind: "posint"}, cells[0]); msg != "" {
				issue("序号", "序号只能是正整数，也可留空。")
			}
		}
		cells = cells[layout.offset:]
	}
	var v map[string]string
	var start, end string
	for i, c := range cells {
		if strings.TrimSpace(c.value) == "" {
			continue
		}
		if i >= len(layout.present) || !layout.present[i] {
			issue(layout.field(i+layout.offset+1), "没有对应表头，请核对列位置。")
			continue
		}
		if v == nil {
			if line > layout.header+500 || len(w.Rows) >= 500 {
				return errors.New("请在表头下方 500 行内填写，整份工作簿最多 500 条数据，请分批提交")
			}
			v = make(map[string]string, 17)
		}
		col := lessonColumns[i]
		if col.kind != "" {
			c.value = strings.Map(halfWidth, c.value)
		}
		value, msg := w.value(col, c)
		if msg != "" {
			issue(col.name, msg)
			continue
		}
		field := col.name
		switch field {
		case "日期":
			value, msg = w.lessonDate(c)
		case "类别":
			if utf8.RuneCountInString(value) > 32 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
				msg = "类别限 1 至 32 个字符，不可包含控制字符。"
			}
		case "时间段":
			start, end, msg = lessonClocks(value, c.kind == "n" || c.kind == "")
		case "录屏或网盘链接":
			if lessonFilename(value, false) {
				field = "授课凭证文件名"
			} else {
				value, msg = recordingURL(value)
			}
		case "授课凭证文件名", "参会时间截图文件名":
			if field == "授课凭证文件名" && v[field] != "" {
				msg = "已在录屏链接列填写授课凭证文件名，请只提供一份授课凭证。"
			} else if !lessonFilename(value, field == "授课凭证文件名") {
				msg = "请填写 PNG、JPEG 图片文件名，不填路径。独立授课凭证也可为 PDF。"
			}
		}
		if msg != "" {
			issue(field, msg)
		} else if field != "时间段" {
			v[field] = value
		}
	}
	if v == nil { // a pre-numbered but otherwise blank row
		return nil
	}
	for _, field := range []string{"日期", "内容", "类别"} {
		if v[field] == "" {
			issue(field, "必填项不能为空")
		}
	}
	if start != "" {
		v["开始时间"] = start
	}
	if end != "" {
		v["结束时间"] = end
	}
	w.Rows = append(w.Rows, &row{Book: entryBook, Sheet: "授课", Line: line, V: v, Key: v["课次编号"]})
	return nil
}

var (
	lessonNumericDate = regexp.MustCompile(`^(\d{4})\s*([./-])\s*(\d{1,2})(?:\s*([./-])\s*(\d{1,2}))?$`)
	lessonChineseDate = regexp.MustCompile(`^(\d{4})\s*年\s*(\d{1,2})\s*月(?:\s*(\d{1,2})\s*日)?$`)
)

func (w *workbookReader) lessonDate(c xlsxCell) (string, string) {
	if c.kind == "" || c.kind == "n" || c.kind == "d" {
		return w.calendar("date", c)
	}
	v := strings.Map(halfWidth, strings.TrimSpace(c.value))
	var year, month, day string
	if m := lessonNumericDate.FindStringSubmatch(v); m != nil && (m[4] == "" || m[2] == m[4]) {
		year, month, day = m[1], m[3], m[5]
	} else if m := lessonChineseDate.FindStringSubmatch(v); m != nil {
		year, month, day = m[1], m[2], m[3]
	}
	if len(month) == 1 {
		month = "0" + month
	}
	kind := "month"
	c.value = year + "-" + month
	if day != "" {
		if len(day) == 1 {
			day = "0" + day
		}
		c.value += "-" + day
		kind = "date"
	}
	return w.calendar(kind, c)
}

var lessonSeparator = regexp.MustCompile(`[-–—−~～至到]`)

func lessonClocks(raw string, native bool) (string, string, string) {
	if native && workbookNumber.MatchString(raw) {
		start, msg := entryClock(raw, true)
		return start, "", msg
	}
	parts := lessonSeparator.Split(strings.Map(halfWidth, raw), 3)
	if len(parts) == 2 {
		start, a := entryClock(strings.TrimSpace(parts[0]), false)
		end, b := entryClock(strings.TrimSpace(parts[1]), false)
		if a == "" && b == "" && start < end {
			return start, end, ""
		}
	}
	return "", "", "请填写完整时间段，例如 21:00–22:10，结束时间须晚于开始时间。"
}

// The interval, actual minutes and reported units are separate facts. Only
// derive missing minutes, preferring reported hours over the clock interval.
func lessonMinutes(v map[string]string) (string, string) {
	minutes, _ := strconv.Atoi(v["实际分钟"])
	if hours := v["实际课时"]; hours != "" {
		whole, frac, _ := strings.Cut(hours, ".")
		if len(frac) > 2 {
			return "实际课时", "实际课时最多保留两位小数。"
		}
		if minutes == 0 {
			hundredths, _ := strconv.Atoi(whole + (frac + "00")[:2])
			derived := (hundredths*60 + 50) / 100
			if (derived*100+30)/60 == hundredths {
				minutes = derived
			}
		}
	}
	if end := v["结束时间"]; end != "" {
		start := v["开始时间"]
		if start == "" || start == end {
			return "结束时间", "请填写开始时间，起止时间不能相同。"
		}
		if minutes == 0 {
			a, _ := time.Parse("15:04", start)
			b, _ := time.Parse("15:04", end)
			minutes = (int(b.Sub(a)/time.Minute) + 1440) % 1440
		}
	}
	if minutes < 1 || minutes > 1440 {
		return "实际分钟", "请填写 1 至 1440 的整数分钟，或填写完整时间段或可换算为整分钟的实际课时。"
	}
	v["实际分钟"] = strconv.Itoa(minutes)
	return "", ""
}

// A dated student lesson can await its duration. Month-only items and
// non-teaching payments must never create a student or teaching assignment.
func (row EntryRow) NonHourly() bool {
	v := row.Fields
	if v["实际分钟"] != "" {
		return false
	}
	if len(v["日期"]) == 7 || v["学生姓名"] == "" {
		return true
	}
	switch v["类别"] {
	case "工资", "奖金", "报销":
		return true
	case "聊单咨询":
		return v["课时费（元）"] != "" && v["学号"] == ""
	}
	return false
}

func lessonFilename(name string, pdf bool) bool {
	if len(name) > 255 || !safeMember(name) || name != path.Base(name) {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpeg", ".jpg":
		return true
	case ".pdf":
		return pdf
	}
	return false
}

var recordingLink = regexp.MustCompile(`(?i)https?://[^\s\p{Z}<>"“”【】，。；、（）]+`)

func recordingURL(text string) (string, string) {
	const msg = "请填写一个不含凭据的 HTTP(S) 网址，或 PNG、JPEG 图片文件名。"
	matches := recordingLink.FindAllString(text, 2)
	if len(matches) != 1 || strings.Count(matches[0], "://") != 1 || !workbookURL(matches[0], false) {
		return "", msg
	}
	return matches[0], ""
}
