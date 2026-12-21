package batch

import "testing"

func TestEntrySpreadsheetValues(t *testing.T) {
	var w workbookReader
	for _, tc := range []struct{ field, kind, storage, raw, want string }{
		{"日期", "entryDate", "s", "2026.11.03", "2026-11-03"},
		{"日期", "entryDate", "s", "2026.11.04", "2026-11-04"},
		{"日期", "entryDate", "s", "2026.02.29", ""},
		{"开始时间", "clock", "s", "20:56:00", "20:56"},
		{"结束时间", "clock", "s", "21:55:00", "21:55"},
		{"开始时间", "clock", "s", "20:56:47", ""},
		{"开始时间", "clock", "n", "0.8722222222222222", "20:56"},
		{"开始时间", "clock", "n", "0.8727662037037037", ""},
		{"课时费（元）", "yuan", "s", "￥156.67", "156.67"},
		{"课时费（元）", "yuan", "s", "¥196.67", "196.67"},
		{"课时费（元）", "yuan", "s", "￥-156.67", ""},
		{"课时费（元）", "yuan", "s", "￥", ""},
	} {
		got, issue := w.value(columnSpec{name: tc.field, kind: tc.kind}, xlsxCell{value: tc.raw, kind: tc.storage})
		if got != tc.want || (issue != "") != (tc.want == "") {
			t.Errorf("%s %q: got %q (%s), want %q", tc.field, tc.raw, got, issue, tc.want)
		}
	}
}
