//go:build integration

package integration_test

import (
	"os"
	"strings"
	"testing"

	"yanmingtong/backend/internal/administration"
)

func TestB0LessonMonth(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	_, g, admin := importAdmin(t, db)
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../apps/web/public/templates/manager-" + name + ".xlsx")
		must(t, err)
		return data
	}
	roster := read("example")
	post := func(data []byte, scope, digest string, defaults map[string]string, want int) administration.ImportResult {
		t.Helper()
		return uploadImport(t, admin, "表.xlsx", data, nil, scope, digest, want, defaults)
	}
	plan := post(roster, "roster", "", nil, 200)
	if plan.Digest == "" || post(roster, "roster", plan.Digest, nil, 200).BatchID == "" {
		t.Fatalf("roster: %+v", plan.Issues)
	}
	book := read("month")
	defaults := map[string]string{"department": "DEMO-D", "teacher": "示例教师甲"}
	missing := post(book, "lessons", "", nil, 200)
	if len(missing.Issues) == 0 || missing.Digest != "" {
		t.Fatal("must not guess a department or recipient from a title")
	}
	other := provision(t, g, "AWAY", "director")
	uploadImport(t, other.browser, "月表.xlsx", book, nil, "lessons", "", 403, defaults)
	preview := post(book, "lessons", "", defaults, 200)
	if len(preview.Issues) != 0 || preview.Created != 5 || preview.PendingAttendance != 2 || preview.Digest == "" || len(preview.Rows) != 5 || preview.Rows[3].Sheet != "非课时" || !strings.Contains(preview.Rows[3].Summary, "视频宣传底薪") {
		t.Fatalf("month preview: %+v", preview)
	}
	post(book, "lessons", preview.Digest, map[string]string{"department": "DEMO-D", "teacher": "示例教师乙"}, 409)
	assert := func(sql string) {
		t.Helper()
		var ok bool
		must(t, db.QueryRow(ctx, sql).Scan(&ok))
		if !ok {
			t.Fatalf("failed: %s", sql)
		}
	}
	assert(`SELECT NOT EXISTS(SELECT FROM edu_lesson_facts) AND NOT EXISTS(SELECT FROM fin_non_hourly_records)`)
	receipt := post(book, "lessons", preview.Digest, defaults, 200)
	if receipt.BatchID == "" || receipt.Created != 5 {
		t.Fatalf("month: %+v", receipt.Issues)
	}
	if again := post(book, "lessons", "", defaults, 200); again.Skipped != 5 || again.Digest != "" {
		t.Fatalf("replay: %+v", again)
	}
	assert(`SELECT count(*)=2 AND sum(minutes)=145 AND sum(entry_fee)=483.33 AND count(attendance_file_id)=0 AND count(proof_file_id)=0
 AND count(proof_url)=1 AND bool_or(started_at='2026-10-10 21:00:00+08' AND ended_at='2026-10-10 22:10:00+08') AND count(started_at)=1 FROM edu_recorded_lessons`)
	assert(`SELECT count(*)=3 AND sum(amount)=3020 AND bool_and(period='2026-10') AND bool_or(category='工资' AND subject='视频宣传底薪') AND bool_or(category='项目补贴') FROM fin_non_hourly_records`)
	assert(`SELECT (SELECT count(*) FROM acq_students)=2 AND (SELECT count(*) FROM edu_progress_facts)=2 AND (SELECT count(*) FROM edu_services)=2 AND NOT EXISTS(SELECT FROM fin_payments)`)
	blank := read("import")
	data := managerRoster(t, blank, map[int][][]string{5: {{"2026-10-17", "示例学生甲", "作品集跟进", "定制作品指导", "", "45"}}})
	draft := post(data, "all", "", defaults, 200)
	if draft.Digest == "" || post(data, "all", draft.Digest, defaults, 200).BatchID == "" {
		t.Fatalf("custom category: %+v", draft.Issues)
	}
	assert(`SELECT count(*)=1 FROM edu_lesson_facts WHERE entry_category='定制作品指导' AND category='other' AND minutes=45 AND proof_file_id IS NULL AND attendance_file_id IS NULL`)
	first := managerRoster(t, blank, map[int][][]string{5: {{"2026-10-18", "示例学生甲", "首次指导", "作品集", "09:00–10:30", "47", "1.25", "", "", "", "", "", "", "FIRST", "200"}}})
	preview = post(first, "lessons", "", defaults, 200)
	if preview.Digest == "" || len(preview.Rows) != 1 || !strings.Contains(preview.Rows[0].Summary, "1.25 课时") || !strings.Contains(preview.Rows[0].Summary, "09:00–10:30") {
		t.Fatalf("independent clock, minutes and units: %+v", preview)
	}
	if post(first, "lessons", preview.Digest, defaults, 200).Created != 1 || post(first, "lessons", "", defaults, 200).Skipped != 1 {
		t.Fatal("first lesson without recording did not import exactly once")
	}
	assert(`SELECT count(*)=1 FROM edu_recorded_lessons WHERE started_at='2026-10-18 09:00:00+08' AND ended_at='2026-10-18 10:30:00+08'
 AND minutes=47 AND units=1.25 AND entry_fee=156.67 AND proof_url IS NULL AND proof_file_id IS NULL AND attendance_file_id IS NULL`)
	t.Run("pending duration and partial import", func(t *testing.T) {
		mixed := managerRoster(t, blank, map[int][][]string{5: {
			{"2026-10-19", "示例学生甲", "第一次指导", "论文", "", "", "", "", "未录制", "", "", "", "", "PENDING", "200"},
			{"2026-10-20", "未建档学生", "无法关联", "论文", "", "45"},
			{"2026-10-21", "示例学生甲", "金额有误", "论文", "", "60", "", "不是金额"},
			{"2026-10-22", "示例学生甲", "错误价格不能留下任务", "论文", "", "60", "", "50", "", "", "", "", "", "BAD-RATE", "200"},
			{"2026-10-23", "示例学生甲", "第二次指导", "论文", "暂无", "42", "0.75", "", "无"},
		}})
		plan := post(mixed, "lessons", "", defaults, 200)
		if plan.Digest == "" || plan.Created != 2 || plan.Skipped != 3 || len(plan.Issues) < 5 {
			t.Fatalf("partial plan: %+v", plan)
		}
		assert(`SELECT NOT EXISTS(SELECT FROM edu_lesson_imports WHERE reference='pending')`)
		post(mixed, "lessons", plan.Digest, map[string]string{"department": "DEMO-D", "teacher": "示例教师乙"}, 409)
		saved := post(mixed, "lessons", plan.Digest, defaults, 200)
		if saved.BatchID == "" || saved.Created != 2 || saved.Skipped != 3 || len(saved.Issues) != len(plan.Issues) {
			t.Fatalf("partial import: %+v", saved)
		}
		assert(`SELECT NOT EXISTS(SELECT FROM edu_services WHERE content='错误价格不能留下任务')
 AND NOT EXISTS(SELECT FROM edu_recorded_lessons WHERE occurred_on='2026-10-19')
 AND NOT EXISTS(SELECT FROM fin_claims c JOIN edu_lesson_imports i ON i.lesson_id=c.source_id WHERE i.reference='pending')
 AND (SELECT count(*)=1 FROM edu_admin_lessons WHERE occurred_on='2026-10-19' AND minutes IS NULL AND units IS NULL AND proof_url IS NULL)
 AND (SELECT count(*)=1 FROM edu_recorded_lessons WHERE occurred_on='2026-10-23' AND minutes=42 AND units=0.75 AND started_at IS NULL AND proof_url IS NULL)`)
		var id string
		must(t, db.QueryRow(ctx, `SELECT lesson_id FROM edu_lesson_imports WHERE reference='pending'`).Scan(&id))
		payload := map[string]any{"data": map[string]any{"lessonId": id, "minutes": 47, "units": "1.25"}}
		other.call(t, "POST", "/system/admin/lessonDuration", payload, nil, 403)
		admin.call(t, "POST", "/system/admin/lessonDuration", payload, nil, 204)
		admin.call(t, "POST", "/system/admin/lessonDuration", payload, nil, 409)
		assert(`SELECT count(*)=1 FROM edu_recorded_lessons WHERE occurred_on='2026-10-19' AND minutes=47 AND units=1.25 AND entry_fee=156.67 AND started_at IS NULL`)
		if again := post(mixed, "lessons", "", defaults, 200); again.Created != 0 || again.Digest != "" {
			t.Fatalf("replay created more lessons: %+v", again)
		}
	})
	// An identical display name must never silently link the wrong student's file.
	admin.call(t, "POST", "/system/admin/student", map[string]any{"data": map[string]string{"department": "DEMO-D", "name": "示例学生甲", "code": "OTHER-01"}}, nil, 204)
	ambiguous := post(book, "lessons", "", defaults, 200)
	if len(ambiguous.Issues) != 1 || ambiguous.Issues[0].Row != 3 || !strings.Contains(ambiguous.Issues[0].Message, "重名") || ambiguous.Digest != "" {
		t.Fatalf("ambiguous name: %+v", ambiguous.Issues)
	}
}
