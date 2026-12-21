//go:build integration

package integration_test

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/students"
)

func TestB3AcademicPlanLessonHistory(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "LH" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, code, "sales")
	acad := provision(t, g, code, "academic")
	advisor := provision(t, g, code, "advisor")
	otherAdvisor := provision(t, g, code, "advisor")
	director := provision(t, g, code, "director")
	foreign := provision(t, g, code+"X", "director")
	first := provision(t, g, code, "teacher")
	second := provision(t, g, code, "teacher")
	exec := func(sql string, args ...any) { t.Helper(); _, e := db.Exec(ctx, sql, args...); must(t, e) }
	one := func(sql string, args ...any) string {
		t.Helper()
		var value string
		must(t, db.QueryRow(ctx, sql, args...).Scan(&value))
		return value
	}
	major := one(`SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, seller.dept)
	publish(t, policyInput(seller.dept, "sales", "lesson-history", "2022-01-01", "0.01"), true)
	exec(`CALL edu_publish_policy($1,1,'lesson history fixture','Asia/Shanghai',1,false,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null')`, seller.dept)
	enroll := func(owner member, student string) (string, string, string) {
		t.Helper()
		lead := newLead(t, seller, "课次历史学生", "", "", "")
		plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
			ExpectedVersion: lead.Version,
			ServiceProfile:  acquisition.ServiceProfile{MajorID: major, AdvisorID: owner.UserID, ServiceStatus: "active"},
			DeliveryItems:   []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "论文服务", Target: "完成论文", Status: "open"}}},
		}, nil, 200))
		lead.Version = plan.Version
		file := startOriginal(t, seller, lead.ID)
		file.finish(t, seller)
		input := signCommand(lead, file.ID)
		if student != "" {
			input.StudentChoice, input.StudentID = "existing", student
		}
		signed := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), input, idKey(nonce(t)), 201))
		return lead.ID, signed.StudentID, plan.DeliveryItems[0].ID
	}
	lead, student, task := enroll(advisor, "")
	otherLead, _, otherTask := enroll(otherAdvisor, student)
	exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'lesson history fixture')`, first.grant)
	exec(`UPDATE edu_services SET kind='paper',teacher_binding_id=$2,version=version+1 WHERE id=$1`, task, first.grant)
	upload := docInput(first.dept, "")
	delete(upload, "leadId")
	upload["purpose"], upload["resourceId"] = "task_evidence", task
	proof := decodeB1[originalTicket](t, first.call(t, "POST", "/uploads", upload, idKey(nonce(t)), 201))
	proof.finish(t, first)
	var attendance []string
	var newest string
	for index := range 4 {
		teacher := first
		if index%2 == 1 {
			teacher = second
		}
		day := fmt.Sprintf("2025-01-%02d", index+5)
		progress := one(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,50,'actual-teaching-content','public-service-excerpt') RETURNING id`, task, teacher.UserID)
		file := b4File(t, teacher)
		attendance = append(attendance, file)
		var start, end any
		if index < 2 {
			start, end = day+"T10:00:00+08:00", day+"T11:00:00+08:00"
		}
		newest = one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_file_id,proof_url,recorded_by_teacher,entry_category,attendance_file_id,teacher_note,teacher_quote)
 VALUES($1,$2,$3,$4,$5,$6,60,1,'paper',$7,$8,'https://example.invalid/lesson-history',$9,'论文—开题（原始）',$10,'private-teacher-note','{"private_quote":"do-not-share"}') RETURNING id`, task, student, teacher.UserID, day, start, end, progress, proof.ID, teacher.grant, file)
	}
	otherProgress := one(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,10,'old-private-progress','legacy-public-content') RETURNING id`, otherTask, first.UserID)
	otherLesson := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url)
 VALUES($1,$2,$3,'2025-01-09','2025-01-09T10:00:00+08:00','2025-01-09T10:30:00+08:00',30,0.5,'paper',$4,'https://example.invalid/other-plan') RETURNING id`, otherTask, student, first.UserID, otherProgress)
	path := "/academic/plans/" + lead + "/lessons"
	for _, who := range []member{seller, first, second} {
		who.call(t, "GET", path, nil, nil, 403)
	}
	otherAdvisor.call(t, "GET", path, nil, nil, 404)
	advisor.call(t, "GET", "/academic/plans/"+otherLead+"/lessons", nil, nil, 404)
	foreign.call(t, "GET", path, nil, nil, 404)
	for _, who := range []member{acad, advisor, director} {
		page := decodeB1[academic.LessonHistoryPage](t, who.call(t, "GET", path+"?limit=2", nil, nil, 200))
		if len(page.Items) != 2 || page.Items[0].ID != newest || page.NextCursor != page.Items[1].ID {
			t.Fatal("history did not page by recorded date")
		}
		if page.Items[0].StartedAt != nil || page.Items[0].EndedAt != nil || page.Items[0].Minutes != 60 || page.Items[0].EntryCategory == nil || *page.Items[0].EntryCategory != "论文—开题（原始）" {
			t.Fatal("history fabricated a time or lost original facts")
		}
		last := decodeB1[academic.LessonHistoryPage](t, who.call(t, "GET", path+"?limit=2&cursor="+page.NextCursor, nil, nil, 200))
		if len(last.Items) != 2 || last.NextCursor != "" {
			t.Fatal("history omitted older lessons")
		}
		seen, teachers := map[string]bool{}, map[string]bool{}
		for _, lesson := range append(page.Items, last.Items...) {
			if seen[lesson.ID] || lesson.TeacherName == "" {
				t.Fatal("history duplicated lessons or omitted teacher names")
			}
			seen[lesson.ID], teachers[lesson.TeacherName] = true, true
			if who.grant == director.grant {
				if lesson.Content != "public-service-excerpt" || lesson.ProofFileID != nil || lesson.ProofURL != nil {
					t.Fatal("director received private content or proof authority")
				}
			} else if lesson.Content != "actual-teaching-content" || lesson.ProofFileID == nil || *lesson.ProofFileID != proof.ID || lesson.ProofURL == nil {
				t.Fatal("authorized staff lost teaching content or permitted proof")
			}
		}
		if len(teachers) != 2 {
			t.Fatal("history attributed all lessons to the current teacher")
		}
	}
	legacy := decodeB1[academic.LessonHistoryPage](t, acad.call(t, "GET", "/academic/plans/"+otherLead+"/lessons", nil, nil, 200))
	if len(legacy.Items) != 1 || legacy.Items[0].Content != "legacy-public-content" {
		t.Fatal("legacy lesson exposed its private progress description")
	}
	if page := decodeB1[academic.LessonHistoryPage](t, acad.call(t, "GET", path+"?cursor="+otherLesson, nil, nil, 200)); len(page.Items) != 0 {
		t.Fatal("cross-plan cursor exposed another plan")
	}
	raw := advisor.call(t, "GET", path, nil, nil, 200)
	for _, secret := range append(attendance, "private-teacher-note", "private_quote", "teacherNote", "teacherQuote", "attendanceFileId", "entryFee", "entryHourlyRate") {
		if bytes.Contains(raw.data, []byte(secret)) {
			t.Fatalf("history leaked restricted value %q", secret)
		}
	}
	overview := decodeB1[academic.Overview](t, acad.call(t, "GET", "/academic/overview", nil, nil, 200))
	found := false
	for _, row := range overview.Items {
		if row.Delivery.ID != task {
			continue
		}
		found = true
		if row.LatestLesson != nil || row.LatestLessonOn == nil || *row.LatestLessonOn != "2025-01-08" {
			t.Fatal("teaching overview omitted the latest untimed lesson or invented its time")
		}
	}
	if !found {
		t.Fatal("teaching overview omitted the serviced task")
	}
	book := decodeB1[students.Overview](t, director.call(t, "GET", "/students/"+student+"/overview", nil, nil, 200))
	if len(book.Lessons) != 5 {
		t.Fatal("student 360 lost untimed lessons")
	}
	quality := decodeB1[finance.Quality](t, director.call(t, "GET", "/management/service-quality", nil, nil, 200))
	if quality.LessonMinutes != 270 {
		t.Fatal("department workload omitted untimed lessons or multiplied multi-plan students")
	}
	otherMajor := one(`INSERT INTO majors(department_id,code,name) VALUES($1,'OTHER','其他专业') RETURNING id`, seller.dept)
	exec(`UPDATE role_bindings SET major_id=$2 WHERE id=$1`, advisor.grant, otherMajor)
	advisor.call(t, "GET", path, nil, nil, 404)
	advisor.call(t, "GET", "/students/"+student+"/learning", nil, nil, 404)
	exec(`UPDATE role_bindings SET major_id=$2 WHERE id=$1`, advisor.grant, major)
	exec(`UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, advisor.grant)
	mustStatus(t, advisor, "GET", path, nil, nil, 401, 403)
}
