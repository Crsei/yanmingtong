//go:build integration

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/teaching"
)

func studyImage(t *testing.T, dept, purpose, resource string) (map[string]any, []byte) {
	t.Helper()
	var screenshot bytes.Buffer
	must(t, png.Encode(&screenshot, image.NewGray(image.Rect(0, 0, 3, 2))))
	hash := sha256.Sum256(screenshot.Bytes())
	return map[string]any{"departmentId": dept, "purpose": purpose, "resourceId": resource, "filename": "time.png", "contentType": "image/png", "sha256": hex.EncodeToString(hash[:]), "size": screenshot.Len()}, screenshot.Bytes()
}

func studyPhoto(t *testing.T, b *browser, dept, purpose, resource string) string {
	t.Helper()
	picture, data := studyImage(t, dept, purpose, resource)
	ticket := decodeB1[originalTicket](t, b.call(t, "POST", "/uploads", picture, idKey(nonce(t)), 201))
	req, err := http.NewRequestWithContext(t.Context(), "PUT", ticket.URL, bytes.NewReader(data))
	must(t, err)
	for k, v := range ticket.Headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	b.call(t, "POST", "/uploads/"+ticket.ID+"/complete", nil, nil, 200)
	return ticket.ID
}

func TestB0SystemEntry(t *testing.T) {
	const admin = "/system/admin/"
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(ctx)
	must(t, err)
	first, password := nonce(t), nonce(t)
	owner := account{Identifier: "ENTRY-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: code, Identifier: owner.Identifier, Name: "建档管理员", Department: "ADMIN", DepartmentName: "管理部", Password: first}))
	must(t, db.QueryRow(ctx, `SELECT user_id FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	b := newBrowser(t, g)
	b.login(t, owner, first, "")
	b.call(t, "POST", "/me/password", fields{"oldPassword": first, "newPassword": password}, nil, 204)
	b.login(t, owner, password, "")
	body := func(data fields) fields { return fields{"data": data} }
	write := func(action string, data fields, status int) {
		t.Helper()
		b.call(t, "POST", admin+action, body(data), nil, status)
	}
	get := func(path string) reply { t.Helper(); return b.call(t, "GET", admin+path, nil, nil, 200) }
	write("unit", fields{"code": "DESIGN", "name": "设计部"}, 204)
	write("unit", fields{"code": "DESIGN", "name": "重名部门"}, 409)
	write("unit", fields{"code": "STUDY", "name": "艺术", "parent": "DESIGN"}, 204)
	teacherPassword := nonce(t)
	teacher := fields{"name": "教师甲", "identifier": "TEACHER-A", "password": teacherPassword, "department": "DESIGN", "role": "teacher", "title": "论文指导", "major": "STUDY"}
	teacher["qualifications"] = []string{"paper", "invalid"}
	write("create", teacher, 422)
	teacher["qualifications"] = []string{"paper", "paper"}
	write("create", teacher, 422)
	teacher["qualifications"] = []string{"paper"}
	write("create", teacher, 204)
	staff := decodeB1[[]struct {
		ID       string
		Bindings []struct{ ID, Title string }
	}](t, get("people?q=TEACHER-A"))
	if len(staff) != 1 || len(staff[0].Bindings) != 1 || staff[0].Bindings[0].Title != "论文指导" {
		t.Fatal("account, title and qualification must commit atomically")
	}
	binding := staff[0].Bindings[0].ID
	second := provision(t, g, "DESIGN", "teacher")
	advisor := provision(t, g, "DESIGN", "advisor")
	acad := provision(t, g, "DESIGN", "academic")
	director := provision(t, g, "DESIGN", "director")
	sales := provision(t, g, "SALES", "sales")
	blog := provision(t, g, "SALES", "blogger")
	outside := provision(t, g, "SALES", "advisor")
	for _, kind := range []string{"portfolio", "paper", "other"} {
		_, err = db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,$2,true,'teaching approval')`, second.grant, kind)
		must(t, err)
	}
	staffRows := decodeB1[[]struct {
		ID, Role       string
		Qualifications []string
	}](t, get("entryStaff?department=DESIGN"))
	if len(staffRows) != 5 {
		t.Fatal("expected two teachers, local advisor and sales/marketing across departments")
	}
	for _, r := range staffRows {
		if r.ID == outside.grant || r.ID == binding && (len(r.Qualifications) != 1 || r.Qualifications[0] != "paper") {
			t.Fatal("stale or out-of-scope staff choice")
		}
	}
	student := fields{"department": "DESIGN", "name": "学生一", "advisorId": outside.grant, "major": "STUDY", "salesId": sales.grant, "bloggerId": blog.grant}
	write("student", student, 422)
	student["advisorId"] = advisor.grant
	b.call(t, "POST", admin+"student", body(student), map[string]string{"X-CSRF-Token": ""}, 403)
	director.call(t, "POST", admin+"student", body(student), nil, 403)
	write("student", student, 204)
	write("student", student, 409)
	write("student", fields{"department": "DESIGN", "major": "STUDY", "name": "学生二", "code": "D-02", "bloggerId": blog.grant}, 204)
	write("student", fields{"department": "DESIGN", "name": "同号学生", "code": "d-02"}, 409)
	type enrollment struct {
		ID, Code, Name, SalesID, BloggerID string
		Plans                              []struct {
			ID, AdvisorID string
			Deliveries    []struct{ ID, TeacherID string }
		}
	}
	studentBy := func(q string) enrollment {
		t.Helper()
		rows := decodeB1[[]enrollment](t, get("students?department=DESIGN&q="+q))
		if len(rows) != 1 || len(rows[0].Plans) != 1 || rows[0].Code == "" {
			t.Fatal("expected one registered student with a stable number and plan")
		}
		return rows[0]
	}
	one, two := studentBy("学生一"), studentBy("d-02")
	if one.SalesID != sales.grant || one.BloggerID != blog.grant || one.Plans[0].AdvisorID != advisor.grant || two.SalesID != "" || two.BloggerID != blog.grant {
		t.Fatal("wrong or fabricated cross-department affiliation")
	}
	for _, v := range []string{"students", "entryStaff", "lessons"} {
		director.call(t, "GET", admin+v+"?department=DESIGN", nil, nil, 200)
		director.call(t, "GET", admin+v+"?department=SALES", nil, nil, 403)
	}
	sales.call(t, "GET", "/students/"+one.ID+"/profile", nil, nil, 404)
	director.call(t, "GET", "/students/"+one.ID+"/overview", nil, nil, 200)
	roster := decodeB1[teaching.Roster](t, advisor.call(t, "GET", "/advising/students", nil, nil, 200))
	if len(roster.Items) != 2 {
		t.Fatal("advisor missing unsigned advisees")
	}
	intakes := pageB1[acquisition.AcademicIntake](t, acad, "/academic/intakes")
	if len(intakes.Items) != 2 || !intakes.Items[0].Direct || !intakes.Items[1].Direct {
		t.Fatal("unsigned students missing from academic handoff")
	}
	assignment := fields{"department": "DESIGN", "studentId": one.ID, "planId": one.Plans[0].ID, "teacherId": binding, "kind": "portfolio", "content": "专项辅导"}
	write("assignment", assignment, 422)
	assignment["kind"] = "paper"
	write("assignment", assignment, 204)
	write("assignment", assignment, 409)
	one = studentBy(one.Code)
	if len(one.Plans[0].Deliveries) != 1 || one.Plans[0].Deliveries[0].TeacherID != binding {
		t.Fatal("missing assignment before first teacher login")
	}
	delivery := one.Plans[0].Deliveries[0].ID
	picture, screenshot := studyImage(t, second.dept, "lesson_evidence", one.ID)
	director.call(t, "POST", "/uploads", picture, idKey(nonce(t)), 201)
	picture["departmentId"] = sales.dept
	director.call(t, "POST", "/uploads", picture, idKey(nonce(t)), 404)
	b.call(t, "POST", "/uploads", picture, idKey(nonce(t)), 404)
	upload := func(student string) string {
		t.Helper()
		return studyPhoto(t, b, second.dept, "lesson_evidence", student)
	}
	proof := docInput(second.dept, "")
	delete(proof, "leadId")
	proof["purpose"], proof["resourceId"] = "lesson_evidence", one.ID
	pdf := decodeB1[originalTicket](t, b.call(t, "POST", "/uploads", proof, idKey(nonce(t)), 201))
	pdf.finish(t, member{browser: b})
	firstClass := fields{"department": "DESIGN", "studentId": one.ID, "planId": one.Plans[0].ID, "deliveryId": delivery,
		"teacherId": binding, "category": "论文", "content": "论文基础课", "occurredOn": "2026-11-03", "minutes": 47, "hourlyRate": "200"}
	firstClass["proofUrl"], firstClass["attendanceFileId"] = "https://example.invalid/record", pdf.ID
	write("lesson", firstClass, 422)
	otherImage := upload(two.ID)
	firstClass["attendanceFileId"] = otherImage
	write("lesson", firstClass, 422)
	image := upload(one.ID)
	firstClass["attendanceFileId"], firstClass["proofFileId"], firstClass["fee"] = image, pdf.ID, "156.00"
	write("lesson", firstClass, 422)
	firstClass["fee"] = "156.67"
	write("lesson", firstClass, 204)
	write("lesson", firstClass, 409)
	for _, c := range []struct {
		student                    enrollment
		teacher, category, day     string
		minutes                    int
		attendance, start, content string
	}{
		{two, binding, "论文", "2026-11-04", 59, otherImage, "2026-11-04T20:56:00+08:00", "论文课"},
		{one, second.grant, "作品集", "2026-11-01", 41, upload(one.ID), "", "作品集辅导"},
		{two, second.grant, "论文", "2026-11-04", 62, upload(two.ID), "", "论文修改"},
	} {
		write("lesson", fields{"department": "DESIGN", "studentId": c.student.ID, "planId": c.student.Plans[0].ID,
			"teacherId": c.teacher, "occurredOn": c.day, "startedAt": c.start, "minutes": c.minutes, "category": c.category,
			"content": c.content, "hourlyRate": "200.00", "proofUrl": "https://example.invalid/recording", "attendanceFileId": c.attendance}, 204)
	}
	rows := decodeB1[[]struct {
		Minutes                        int
		Units, Fee, StartedAt, EndedAt string
	}](t, get("lessons?department=DESIGN"))
	want := map[int]string{47: "0.78/156.67", 59: "0.98/196.67", 41: "0.68/136.67", 62: "1.03/206.67"}
	for _, row := range rows {
		if want[row.Minutes] != row.Units+"/"+row.Fee || (row.StartedAt != "" || row.EndedAt != "") != (row.Minutes == 59) {
			t.Fatalf("unexpected duration or money: %+v", row)
		}
		delete(want, row.Minutes)
	}
	if len(want) != 0 || len(studentBy(one.Code).Plans[0].Deliveries) != 2 {
		t.Fatal("missing courses or multiple-teacher assignment")
	}
	t.Run("student fees require an explicit advisor grant", func(t *testing.T) {
		path := "/academic/plans/" + one.Plans[0].ID + "/lessons"
		canSee := func(want bool) {
			t.Helper()
			var page struct {
				Items []struct{ Cost *struct{ Amount string } }
			}
			advisor.call(t, "GET", path, nil, nil, 200).decode(t, &page)
			if len(page.Items) != 2 {
				t.Fatal("missing assigned student history")
			}
			for _, item := range page.Items {
				if (item.Cost != nil) != want || want && item.Cost.Amount == "" {
					t.Fatal("wrong lesson fee visibility")
				}
			}
		}
		var version int64
		must(t, db.QueryRow(ctx, `SELECT version FROM users WHERE id=$1`, advisor.UserID).Scan(&version))
		canSee(false)
		for rev, enabled := range []bool{true, false} {
			write("advisorAccess", fields{"id": advisor.UserID, "binding": advisor.grant, "version": version, "capability": "feeView", "enabled": enabled, "revision": rev}, 204)
			canSee(enabled)
		}
	})
	firstTeacher := newBrowser(t, g)
	acc := account{Identifier: "TEACHER-A", UserID: staff[0].ID}
	firstTeacher.login(t, acc, teacherPassword, "")
	p := nonce(t)
	firstTeacher.call(t, "POST", "/me/password", fields{"oldPassword": teacherPassword, "newPassword": p}, nil, 204)
	firstTeacher.login(t, acc, p, "")
	task := decodeB1[teaching.Task](t, firstTeacher.call(t, "GET", "/teaching/tasks/"+delivery, nil, nil, 200))
	if len(task.Lessons) != 1 || len(task.Progress) != 1 || task.Lessons[0].StartedAt != "" || task.Lessons[0].Units != "0.78" || task.Lessons[0].ProofFileID != pdf.ID {
		t.Fatal("native teaching view lost correct date-only lesson or exposed a rolled-back submission")
	}
	file := func(id string) string { return "/files/" + id + "/access" }
	firstTeacher.call(t, "GET", file(pdf.ID), nil, nil, 200)
	firstTeacher.call(t, "GET", file(image), nil, nil, 404)
	second.call(t, "GET", file(pdf.ID), nil, nil, 404)
	if !bytes.Equal(b.call(t, "GET", file(image), nil, nil, 200).data, screenshot) {
		t.Fatal("authorized screenshot did not round trip")
	}
	replacement := fields{"department": "DESIGN", "studentId": one.ID, "planId": one.Plans[0].ID, "deliveryId": delivery,
		"teacherId": binding, "category": "论文", "content": "核对后的论文课", "occurredOn": "2026-11-03", "minutes": 48,
		"hourlyRate": "200", "proofUrl": "https://example.invalid/corrected", "attendanceFileId": upload(one.ID), "originalId": task.Lessons[0].ID}
	firstTeacher.call(t, "POST", admin+"lessonCorrection", body(replacement), nil, 403)
	write("lessonCorrection", replacement, 204)
	write("lessonCorrection", replacement, 409)
	corrected := decodeB1[teaching.Task](t, firstTeacher.call(t, "GET", "/teaching/tasks/"+delivery, nil, nil, 200))
	if len(corrected.Lessons) != 1 || corrected.Lessons[0].Minutes != 48 || !corrected.Lessons[0].AdminEntered || corrected.Lessons[0].ID == task.Lessons[0].ID || corrected.Lessons[0].AttendanceFileID != "" {
		t.Fatal("correction counted twice, lost original identity or leaked attendance")
	}
	firstTeacher.call(t, "GET", file(pdf.ID), nil, nil, 404)
	_, err = db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,'paper',false,'teaching transfer')`, binding)
	must(t, err)
	firstTeacher.call(t, "GET", file(pdf.ID), nil, nil, 404)
	delete(firstClass, "proofFileId")
	firstClass["attendanceFileId"], firstClass["occurredOn"] = upload(one.ID), "2026-11-05"
	write("lesson", firstClass, 422)
	var correct bool
	must(t, db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM acq_contracts) AND NOT EXISTS(SELECT FROM acq_leads)
		AND NOT EXISTS(SELECT FROM fin_claims) AND NOT EXISTS(SELECT FROM acq_finance_intakes)
		AND (SELECT count(*)=4 FROM audit_log WHERE actor_id=$1 AND action='system.lesson')
		AND (SELECT count(*)=1 FROM audit_log WHERE actor_id=$1 AND action='system.lessonCorrection')
		AND (SELECT count(*)=4 FROM edu_recorded_lessons)
		AND (SELECT count(*)=5 FROM edu_lesson_facts)
		AND (SELECT count(*)=1 FROM edu_lesson_facts WHERE ended_at-started_at=interval '59 minutes')`, owner.UserID).Scan(&correct))
	if !correct {
		t.Fatal("direct entry created fake business facts, wrong times or unaudited changes")
	}
	t.Run("teacher_manual_hours_and_claim_lock", func(t *testing.T) {
		_, e := db.Exec(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','isolated receipt authorization')`, second.dept, second.UserID)
		must(t, e)
		_, e = db.Exec(ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month)
			SELECT $1,'lesson',kind,'design','approved-term','isolated teaching standard','2026-01-01','2027-01-01','CNY',200,60,2,'half_up',true,true FROM unnest(ARRAY['paper','portfolio']) kind`, second.dept)
		must(t, e)
		var taskID string
		must(t, db.QueryRow(ctx, `SELECT id FROM edu_services WHERE lead_id=$1 AND teacher_binding_id=$2`, two.Plans[0].ID, second.grant).Scan(&taskID))
		path := "/teaching/tasks/" + taskID
		quotePath := path + "/lesson-quote?occurredOn=2026-11-04&category=" + url.QueryEscape("论文") + "&actualHours=1.25&minutes="
		firstTeacher.call(t, "GET", quotePath+"47", nil, nil, 404)
		advisor.call(t, "GET", quotePath+"47", nil, nil, 403)
		for _, n := range []string{"0", "-5", "47.5", "1441"} {
			second.call(t, "GET", quotePath+n, nil, nil, 422)
		}
		for _, minutes := range []string{"1", "41", "47", "59", "62", "1440"} {
			quote := decodeB1[finance.LessonQuote](t, second.call(t, "GET", quotePath+minutes, nil, nil, 200))
			b4Amount(t, quote.Amount, "250")
			b4Amount(t, quote.Units, "1.25")
			b4Amount(t, quote.Rate, "200")
		}
		attendance := studyPhoto(t, second.browser, second.dept, "task_evidence", taskID)
		input := fields{"occurredOn": "2026-11-04", "category": "论文", "content": "手填小时登记", "minutes": 47, "attendanceFileId": attendance}
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		for _, hours := range []string{"0", "-1", "1.001", "24.01", "25", "NaN", "1e2"} {
			input["actualHours"] = hours
			second.call(t, "POST", path+"/lessons", input, nil, 422)
		}
		input["actualHours"] = "1.25"
		delete(input, "attendanceFileId")
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		input["attendanceFileId"] = attendance
		input["proofPassword"] = "orphan"
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		delete(input, "proofPassword")
		for _, key := range []string{"units", "fee", "hourlyRate", "teacherId", "progressId"} {
			input[key] = "100"
			second.call(t, "POST", path+"/lessons", input, nil, 422)
			delete(input, key)
		}
		input["endedAt"] = "2026-11-04T18:30:00+08:00"
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		input["startedAt"] = "2026-11-04T19:00:00+08:00"
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		input["endedAt"] = "2026-11-05T20:00:00+08:00"
		second.call(t, "POST", path+"/lessons", input, nil, 422)
		delete(input, "startedAt")
		delete(input, "endedAt")
		stored := decodeB1[teaching.Receipt](t, second.call(t, "POST", path+"/lessons", input, nil, 201))
		v := decodeB1[teaching.Task](t, second.call(t, "GET", path, nil, nil, 200))
		var found bool
		for _, record := range v.Lessons {
			if record.ID == stored.ID && record.Quote != nil && record.Quote.Amount == "250.00" && record.Quote.ManualHours && record.Units == "1.25" && record.StartedAt == "" && record.Minutes == 47 && !record.AdminEntered && record.ProofURL == "" && record.ProofFileID == "" && record.AttendanceFileID == attendance {
				found = true
			}
		}
		if !found {
			t.Fatal("saved date-only lesson did not preserve the authorized quote")
		}
		claim := decodeB1[finance.Claim](t, second.call(t, "POST", "/teaching/me/claims", finance.ClaimInput{SourceID: stored.ID, Kind: "lesson", Description: "核对课时", EvidenceID: b4File(t, second)}, nil, 201))
		b4Amount(t, claim.Amount, "250.00")
		entry := fields{"department": "DESIGN", "studentId": two.ID, "planId": two.Plans[0].ID, "deliveryId": taskID, "teacherId": second.grant, "occurredOn": "2026-11-06", "minutes": 50, "category": "  配色专题  ", "content": "定制训练"}
		write("lesson", entry, 204)
		write("lesson", entry, 409)
		entry["category"] = "奖金"
		write("lesson", entry, 422)
		var preserved bool
		must(t, db.QueryRow(ctx, `SELECT count(*)=1 FROM edu_lesson_facts WHERE delivery_id=$1 AND entry_category='配色专题' AND category='other'
		 AND started_at IS NULL AND ended_at IS NULL AND proof_url IS NULL AND proof_file_id IS NULL AND attendance_file_id IS NULL`, taskID).Scan(&preserved))
		if !preserved {
			t.Fatal("custom category or optional evidence was not preserved")
		}
		write("lessonCorrection", fields{"department": "DESIGN", "studentId": two.ID, "planId": two.Plans[0].ID, "deliveryId": taskID, "teacherId": second.grant,
			"category": "论文", "content": "不得更正已申报的课次", "occurredOn": "2026-11-04", "minutes": 59, "proofUrl": "https://example.invalid/fix",
			"attendanceFileId": upload(two.ID), "originalId": stored.ID}, 409)
	})
}
