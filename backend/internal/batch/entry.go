package batch

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const entryBook = "管理导入"
const maxEntryIssues = 500 * 17

var entrySheets = managementSheets([]sheetSpec{
	{Name: "部门与专业", Columns: "*部门编码|*部门名称|专业编码|专业名称"},
	{Name: "员工", Columns: "登录标识|*姓名|*部门编码|公司职务|*系统岗位|专业编码|授课资格|学管权限"},
	{Name: "学生", Columns: "*学号|*学生姓名|*部门编码|专业编码|学管登录标识|销售登录标识|博主登录标识|班型|目标院校|服务状态"},
	{Name: "授课", Columns: "*课次编号|*日期:entryDate|*部门编码|*学号|*学生姓名|*老师登录标识|*内容|*类别|开始时间:clock|结束时间:clock|*实际分钟:posint|实际课时:units|时薪（元）:yuan|课时费（元）:yuan|录屏或网盘链接:url|授课凭证文件名|参会时间截图文件名"},
})

var contractSheets = managementSheets([]sheetSpec{
	{Name: "合同", Columns: "*合同编号|*业务部门|学号|学生姓名|*销售|*签署日期:date|*实签金额:positive|币种:cur|*服务项目|来源渠道|博主|中介|转介绍人|*合同原件文件名", Unique: []int{0}},
	{Name: "收款", Columns: "*收款编号|*合同编号|*到账日期:date|*到账金额:positive|*账户类型:acct|*收款单位|余款到期日:date|*收款凭证文件名", Unique: []int{0}},
})

func managementSheets(sheets []sheetSpec) []sheetSpec {
	for i := range sheets {
		sheets[i].Book = entryBook
		sheets[i].parseColumns()
	}
	return sheets
}

// Excel stores a time without its date as a fraction of a day, not an instant.
func entryClock(v string, native bool) (string, string) {
	const msg = "请填写整分钟的时间，例如 20:56 或 20:56:00"
	if native {
		day, err := strconv.ParseFloat(v, 64)
		minute := math.Round(day * 1440)
		if err == nil && day >= 0 && minute < 1440 && math.Abs(day*1440-minute) < 0.00001 {
			return fmt.Sprintf("%02d:%02d", int(minute)/60, int(minute)%60), ""
		}
	} else {
		for _, layout := range []string{"15:04", time.TimeOnly} {
			if t, err := time.Parse(layout, v); err == nil && t.Second() == 0 && t.Nanosecond() == 0 {
				return t.Format("15:04"), ""
			}
		}
	}
	return "", msg
}

type EntryRow struct {
	Sheet    string
	Line     int
	Fields   map[string]string
	Pictures map[string][]byte // keyed by the same field as the resulting filename
}

// ReadEntries keeps the historical contract template separate from roster
// and lesson imports, even for the latter's "all" scope.
func ReadEntries(data []byte, scope string) ([]EntryRow, []Issue) {
	invalid := func(message string) ([]EntryRow, []Issue) {
		return nil, []Issue{{Field: "Excel 工作簿", Message: message}}
	}
	r := &batchReader{seen: make(map[uniqueCell]Issue)}
	z, err := r.archive(data, 16<<20)
	if err != nil {
		return invalid(err.Error())
	}
	var media uint64
	for _, f := range z {
		if strings.HasPrefix(f.Name, "xl/media/") {
			media += f.UncompressedSize64
		}
	}
	if len(data) > EntryMaxBytes || media > EntryMaxBytes || r.expanded-int(media) > 32<<20 {
		return invalid("工作簿和图片各不能超过 64 MiB，表格内容解压后不能超过 32 MiB，请分批导入。")
	}
	w := &workbookReader{batchReader: r, name: entryBook, book: entryBook}
	parts, err := w.parts(z)
	if err != nil {
		return invalid(err.Error())
	}
	sheets := entrySheets
	parts.singleLesson = len(parts.sheets) == 1
	if scope == "contracts" {
		sheets = contractSheets
		if parts.sheets[coverSheet] == nil || len(parts.sheets) != len(sheets)+1 {
			return invalid("请使用合同与收款模板，保留「填写说明」「合同」「收款」三张工作表。")
		}
	} else if parts.singleLesson {
		if scope != "all" && scope != "lessons" {
			return invalid("单张授课表只可选择全部导入或仅导入授课。")
		}
		for name, file := range parts.sheets {
			delete(parts.sheets, name)
			parts.sheets["授课"] = file
			break
		}
	} else if parts.sheets[coverSheet] == nil || len(parts.sheets) != len(entrySheets)+1 {
		return invalid("请保留填写说明及四张数据表，或仅上传一张含完整授课表头的工作表。")
	}
	for _, sheet := range sheets {
		if parts.singleLesson && sheet.Name != "授课" {
			continue
		}
		if parts.sheets[sheet.Name] == nil {
			return invalid("缺少工作表「" + sheet.Name + "」，请勿更改表名。")
		}
		if (scope == "roster" && sheet.Name == "授课") || (scope == "lessons" && sheet.Name != "授课") {
			continue
		}
		if err := w.sheet(parts, sheet); err != nil {
			return invalid(err.Error())
		}
	}
	if len(parts.pictures) != 0 {
		w.bindPictures(parts)
	}
	if parts.lesson.header != 0 {
		w.checkPictureNames()
	}
	if len(r.Rows) == 0 && len(r.Issues) == 0 {
		if parts.singleLesson {
			return invalid("授课表没有数据。请在表头下方填写记录。")
		}
		return invalid("所选范围没有数据。请从第 5 行开始填写，第 3 行示例不导入。")
	}
	type position struct {
		sheet string
		line  int
	}
	byRow := make(map[position][]int)
	for i, issue := range r.Issues {
		header := 4
		if issue.Sheet == "授课" && parts.lesson.header != 0 {
			header = parts.lesson.header
		}
		if issue.Row <= header || len(r.Issues) >= maxEntryIssues {
			// A damaged header or a truncated validation report cannot locate safe rows.
			return nil, r.Issues
		}
		key := position{issue.Sheet, issue.Row}
		byRow[key] = append(byRow[key], i)
	}
	rows := make([]EntryRow, 0, len(r.Rows))
	for _, x := range r.Rows {
		v := x.V
		row := EntryRow{Sheet: x.Sheet, Line: x.Line, Fields: v, Pictures: x.Files}
		invalid := false
		for _, i := range byRow[position{x.Sheet, x.Line}] {
			issue := &r.Issues[i]
			if x.Sheet == "授课" {
				switch issue.Field {
				case "录屏或网盘链接", "授课凭证文件名", "参会时间截图文件名", "时间段", "开始时间", "结束时间", "实际课时", "实际分钟":
					delete(v, issue.Field)
					delete(row.Pictures, issue.Field)
					issue.Message = "已忽略该项：" + issue.Message
					continue
				}
			}
			invalid = true
		}
		if invalid {
			continue
		}
		before := len(r.Issues)
		switch x.Sheet {
		case "合同", "收款":
			field := "收款凭证文件名"
			if x.Sheet == "合同" {
				field = "合同原件文件名"
				if v["学号"] == "" && v["学生姓名"] == "" {
					w.issue(x.Sheet, x.Line, "学号", "学号和学生姓名至少填写一项。")
				}
				if v["币种"] == "" {
					v["币种"] = "CNY"
				}
			}
			if !entryFilename(v[field], true) {
				w.issue(x.Sheet, x.Line, field, "请填写 PDF、PNG 或 JPEG 文件名，含后缀，不填路径。")
			}
		case "授课":
			// Both template generations use the same fallback order. Discard
			// only the invalid duration field and retry with the remaining facts.
			for v["实际分钟"] != "" || v["实际课时"] != "" || v["结束时间"] != "" {
				field, msg := lessonMinutes(v)
				if msg == "" {
					break
				}
				if v[field] == "" {
					field = "实际课时"
				}
				delete(v, field)
				w.issue(x.Sheet, x.Line, field, "已忽略该项："+msg)
			}
			if v["开始时间"] != "" && v["实际分钟"] == "" {
				delete(v, "开始时间")
				w.issue(x.Sheet, x.Line, "开始时间", "仅有开始时间，已忽略不完整时段。")
			}
			before = len(r.Issues)
			if row.NonHourly() {
				if v["课时费（元）"] == "" {
					w.issue(x.Sheet, x.Line, "课时费（元）", "非课时记录须填写金额；授课请填写日期和学生姓名。")
				}
			} else {
				if len(v["日期"]) == 7 {
					w.issue(x.Sheet, x.Line, "日期", "授课日期须填写到日。")
				}
				if v["学生姓名"] == "" {
					w.issue(x.Sheet, x.Line, "学生姓名", "授课记录须填写学生姓名。")
				}
			}
		case "部门与专业":
			if (v["专业编码"] == "") != (v["专业名称"] == "") {
				w.issue(x.Sheet, x.Line, "专业编码", "专业编码和专业名称须一起填写或一起留空。")
			}
		case "员工":
			role := orgRoles[v["系统岗位"]]
			if role == "" || role == "student" || role == "guest" {
				w.issue(x.Sheet, x.Line, "系统岗位", "请选择有效的员工岗位，公司职务不能作为系统授权。")
			}
			v["role"] = role
			for _, field := range []string{"授课资格", "学管权限"} {
				choices := taskKinds
				if field == "学管权限" {
					choices = map[string]string{"学生建档": "register", "新增派师": "assign", "查看课次费用": "feeView"}
				}
				if v[field] == "" {
					continue
				}
				values := strings.Split(strings.ReplaceAll(v[field], ";", "；"), "；")
				for i, label := range values {
					values[i] = choices[strings.TrimSpace(label)]
					if values[i] == "" {
						w.issue(x.Sheet, x.Line, field, "请按填写说明填写，多项用分号隔开。")
					}
				}
				v[field+"代码"] = strings.Join(values, ";")
			}
		}
		if before == len(r.Issues) {
			rows = append(rows, row)
		}
	}
	if len(r.Issues) >= maxEntryIssues {
		return nil, r.Issues
	}
	return rows, r.Issues
}
