package batch

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	workbookCode     = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,47}$`)
	workbookCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
	workbookNumber   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([Ee][+-]?[0-9]+)?$`)
	secretURLKey     = regexp.MustCompile(`(?i)(password|passwd|secret|token|signature|credential|authorization|accesskeyid|(^|[-_?&])(auth|key|sig|sign|pwd|accesskey|apikey)($|[-_=]))`)
)

const workbookMinute = "2006-01-02 15:04"

func validLocalTime(s string, loc *time.Location) bool {
	t, err := time.ParseInLocation(workbookMinute, s, loc)
	if err != nil || t.Format(workbookMinute) != s {
		return false
	}
	// A repeated wall-clock minute is ambiguous, even with the zone specified.
	start, end := t.ZoneBounds()
	_, off := t.Zone()
	for _, near := range []time.Time{start, end} {
		if near.IsZero() {
			continue
		}
		if near == start {
			near = near.Add(-time.Second)
		}
		_, other := near.In(loc).Zone()
		if other != off && t.Add(time.Duration(off-other)*time.Second).Format(workbookMinute) == s {
			return false
		}
	}
	return true
}

// Convert either Excel epoch to calendar fields first, not a UTC instant.
// Serial 60 in the 1900 system represents Excel's fictitious leap day.
func serialCalendar(v string, epoch1904 bool) (time.Time, bool) {
	if !workbookNumber.MatchString(v) {
		return time.Time{}, false
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n >= 3000000 {
		return time.Time{}, false
	}
	minutes := math.Round(n * 1440)
	if math.Abs(n*1440-minutes) > 0.00001 {
		return time.Time{}, false
	}
	days := int(minutes) / 1440
	epoch := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	if !epoch1904 {
		if days == 0 || days == 60 {
			return time.Time{}, false
		}
		epoch = time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
		if days > 60 {
			days--
		}
	}
	t := epoch.AddDate(0, 0, days).Add(time.Duration(int(minutes)%1440) * time.Minute)
	return t, t.Year() <= 9999
}

func (w *workbookReader) calendar(kind string, c xlsxCell) (string, string) {
	layout := time.DateOnly
	if kind == "month" {
		layout = "2006-01"
	} else if kind == "time" {
		layout = workbookMinute
	}
	msg := "请填写有效的本地日期或时间，例如 " + layout
	v := strings.TrimSpace(c.value)
	var t time.Time
	switch c.kind {
	case "n", "":
		var ok bool
		t, ok = serialCalendar(v, w.date1904)
		if !ok {
			return "", msg
		}
	case "d":
		var err error
		if len(v) == 10 {
			t, err = time.Parse(time.DateOnly, v)
		} else {
			t, err = time.Parse("2006-01-02T15:04:05", v)
		}
		if err != nil || t.Second() != 0 || t.Nanosecond() != 0 {
			return "", msg
		}
	default:
		var err error
		t, err = time.Parse(layout, v)
		if err != nil || t.Format(layout) != v {
			return "", msg
		}
	}
	if t.Year() == 0 || kind != "time" && (t.Hour() != 0 || t.Minute() != 0) || kind == "month" && t.Day() != 1 {
		return "", msg
	}
	value := t.Format(layout)
	if kind == "time" && !validLocalTime(value, w.zone) {
		return "", msg
	}
	return value, ""
}

// Expand native Excel exponents without converting financial values to floats.
func workbookDigits(v string, native bool) (string, bool) {
	if len(v) > 64 || !workbookNumber.MatchString(v) {
		return "", false
	}
	if i := strings.IndexAny(v, "eE"); i >= 0 {
		if !native {
			return "", false
		}
		e, err := strconv.Atoi(v[i+1:])
		if err != nil || e < -32 || e > 32 {
			return "", false
		}
		whole, frac, _ := strings.Cut(v[:i], ".")
		digits := whole + frac
		pos := len(whole) + e
		switch {
		case pos <= 0:
			v = "0." + strings.Repeat("0", -pos) + digits
		case pos >= len(digits):
			v = digits + strings.Repeat("0", pos-len(digits))
		default:
			v = digits[:pos] + "." + digits[pos:]
		}
	}
	whole, frac, _ := strings.Cut(v, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if native {
		frac = strings.TrimRight(frac, "0")
	}
	if frac != "" {
		return whole + "." + frac, true
	}
	return whole, true
}

var integerLimits = map[string][2]int{
	"posint": {1, math.MaxInt32}, "nonneg": {0, math.MaxInt32}, "digits": {0, 4}, "pct": {0, 100},
	"minor": {1, 99999999}, "period": {60, 31536000}, "prior": {1, 31536000},
}

func workbookAmount(kind, v string, native bool) (string, string) {
	integer, scale := 18, 4
	if kind == "rate" || kind == "unitprice" {
		scale = 8
	}
	if kind == "units" {
		integer = 4
	}
	value, ok := workbookDigits(v, native)
	whole, frac, _ := strings.Cut(value, ".")
	if !ok || len(whole) > integer || len(frac) > scale {
		return "", "请输入不带符号和单位的数值，最多 " + strconv.Itoa(integer) + " 位整数和 " + strconv.Itoa(scale) + " 位小数"
	}
	frac = strings.TrimRight(frac, "0")
	value = whole
	if frac != "" {
		value += "." + frac
	}
	if value == "0" && kind != "money" {
		return "", "必须大于 0"
	}
	if kind == "rate" && whole != "0" && value != "1" {
		return "", "比例不得超过 1，2.5% 请填写 0.025"
	}
	return value, ""
}

func workbookURL(v string, source bool) bool {
	u, err := url.Parse(v)
	if err != nil || u.User != nil || u.Hostname() == "" || strings.ContainsAny(v, "\\ \t\r\n") || (u.Scheme != "https" && (source || u.Scheme != "http")) {
		return false
	}
	if source && (u.Path == "/" || u.Path == "") {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || secretURLKey.MatchString(u.Fragment) {
		return false
	}
	for k := range query {
		if secretURLKey.MatchString(k) {
			return false
		}
	}
	return true
}

func (w *workbookReader) value(col columnSpec, c xlsxCell) (string, string) {
	v := strings.TrimSpace(c.value)
	if strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t' }) >= 0 {
		return "", "包含无效控制字符"
	}
	if choices, ok := templates.Choices[col.kind]; ok && !slices.Contains(choices, v) {
		return "", "请选择：" + strings.Join(choices, "、")
	}
	native := c.kind == "n" || c.kind == ""
	if limits, ok := integerLimits[col.kind]; ok {
		digits, ok := workbookDigits(v, native)
		n, err := strconv.Atoi(digits)
		if !ok || err != nil || n < limits[0] || n > limits[1] {
			return "", "请输入 " + strconv.Itoa(limits[0]) + " 至 " + strconv.Itoa(limits[1]) + " 的整数"
		}
		return digits, ""
	}
	switch col.kind {
	case "entryDate":
		if !native {
			c.value = strings.ReplaceAll(v, ".", "-")
		}
		return w.calendar("date", c)
	case "clock":
		return entryClock(v, native)
	case "yuan":
		if rest, ok := strings.CutPrefix(v, "￥"); ok {
			v = rest
		} else {
			v = strings.TrimPrefix(v, "¥")
		}
		return workbookAmount("money", strings.TrimSpace(v), native)
	case "date", "time", "month":
		return w.calendar(col.kind, c)
	case "money", "positive", "unitprice", "units", "rate":
		return workbookAmount(col.kind, v, native)
	case "cur":
		if !workbookCurrency.MatchString(v) {
			return "", "币种须为三位大写字母"
		}
	case "url":
		if !workbookURL(v, col.name == "规范网址") {
			return "", "请输入不含凭据、密钥或临时签名的 HTTP(S) 网址；规范网址必须为 HTTPS 具体页面"
		}
	}
	switch col.name {
	case "部门编码", "专业编码":
		if !workbookCode.MatchString(v) {
			return "", "编码须以大写字母或数字开头，仅限大写字母、数字、短横线和下划线，最多 48 位"
		}
	case "交付编号集", "作者次序", "权利人次序", "发明人次序", "进行中状态集", "已完成状态集", "应跟进服务状态", "全量服务状态字典":
		items := strings.Split(strings.ReplaceAll(v, ";", "；"), "；")
		if col.name == "交付编号集" && len(items) > 32 {
			return "", "最多关联 32 项交付"
		}
		for i, item := range items {
			items[i] = strings.TrimSpace(item)
			if items[i] == "" {
				return "", "分号之间不能有空项"
			}
		}
		return strings.Join(items, "；"), ""
	}
	return v, ""
}

func (w *workbookReader) conditions(x *row) {
	get := x.get
	issue := func(field, msg string) { w.issue(x.Sheet, x.Line, field, msg) }
	when := func(required bool, fields ...string) {
		for _, f := range fields {
			if required && get(f) == "" {
				issue(f, "当前条件下必填")
			} else if !required && get(f) != "" {
				issue(f, "当前条件下应留空")
			}
		}
	}
	switch x.Sheet {
	case "部门", "岗位授权":
		if get("部门编码") != w.meta["部门编码"] {
			issue("部门编码", "必须和填写说明中的部门编码一致")
		}
		if x.Sheet == "岗位授权" {
			when(get("范围") == "指定专业", "专业编码")
		}
	case "客户线索":
		when(get("来源类型") == "博主转介", "转介编号", "认领依据")
	case "统计规则":
		when(get("应跟进范围") == "按服务状态", "应跟进服务状态")
		if get("部门时区") != w.meta["时区"] {
			issue("部门时区", "必须与填写说明中的时区一致")
		}
	case "学生档案":
		when(get("本人就读院校") != "" || get("当前年级") != "" || get("本人就读专业") != "", "本人就读院校", "当前年级", "本人就读专业")
	case "入学规划":
		when(get("学管分配") == "已分配", "学管身份号")
	case "交付任务":
		when(get("派师状态") == "已分配", "教师身份号")
	case "签约计费":
		when(get("受益人") == "指定人员", "指定人员编号")
		when(get("计算基数") == "固定金额", "固定金额")
		when(get("计算基数") != "固定金额", "比例")
		if get("来源类型") != "博主转介" && (get("计算基数") == "转介单价" || get("受益人") == "转介博主") {
			issue("来源类型", "只有博主转介可使用转介单价或转介博主")
		}
	case "合同收款":
		when(x.yes("收后有余款"), "余款到期日")
	case "费用标准":
		when(get("费用类型") == "课时费", "课时方向", "标准分钟", "每课时单价")
	case "预算与义务":
		when(get("类型") == "专利代理", "专利交付号")
		when(get("类型") == "冲补差", "原费用编号")
		if get("类型") == "专利代理" || get("类型") == "固定劳务" {
			when(get("类型") == "专利代理", "学生编号")
		}
	case "费用原账":
		verified := get("原状态") == "已核验" || get("原状态") == "结算中" || get("原状态") == "已结算"
		when(verified, "核验金额", "核验日期", "核验人身份号", "独立核验凭证")
	case "授课记录":
		if get("授课证明路径") == "" && get("录屏网址") == "" {
			issue("授课证明路径", "授课证明和录屏网址至少填写一项")
		}
		if get("开始时间") != "" && (!strings.HasPrefix(get("开始时间"), get("授课日期")) || !x.instant("结束时间").After(x.instant("开始时间"))) {
			issue("结束时间", "授课日期须为当地开始日，结束时间须晚于开始时间")
		}
	case "个人材料":
		when(x.yes("是否同意关联"), "交付编号")
	case "最终去向":
		if get("结果") == "录取" {
			when(true, "实际去向")
		}
	case "授权来源":
		when(x.yes("允许外发分类"), "分类服务批准范围")
	case "发布资料":
		when(get("自有附件路径") != "", "附件许可依据")
	}
}
