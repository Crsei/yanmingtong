//go:build integration

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	academics "yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/teaching"
)

func TestB3Teaching(t *testing.T) {
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "B3" + strings.ToUpper(nonce(t)[:8])
	sales := provision(t, g, dept, "sales")
	academic := provision(t, g, dept, "academic")
	advisor := provision(t, g, dept, "advisor")
	otherAdvisor := provision(t, g, dept, "advisor")
	teacher := provision(t, g, dept, "teacher")
	otherTeacher := provision(t, g, dept, "teacher")
	student := provision(t, g, dept, "student")
	otherStudent := provision(t, g, dept, "student")
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(ctx, q, args...); must(t, err) }
	scalar := func(q string, args ...any) int {
		t.Helper()
		var i int
		must(t, db.QueryRow(ctx, q, args...).Scan(&i))
		return i
	}
	var major string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, sales.dept).Scan(&major))
	publish(t, policyInput(sales.dept, "sales", "b3-fixture", "2022-01-01", "0.025"), true)
	exec(`CALL edu_publish_policy($1,1,'local B3 fixture','UTC',2,false,ARRAY['open'],ARRAY['done'],3,'all',ARRAY[]::text[],'null')`, sales.dept)
	for _, kind := range []string{"portfolio", "patent", "competition"} {
		exec(`CALL edu_set_teacher_eligibility($1,$2,true,'local B3 fixture')`, teacher.grant, kind)
	}
	enroll := func(name string, adv, account member, kinds ...string) (string, []string) {
		lead := newLead(t, sales, name, "", "", "")
		items := []acquisition.Delivery{}
		for _, kind := range kinds {
			items = append(items, acquisition.Delivery{Deliverable: acquisition.Deliverable{Content: kind, Target: "fixture target", Status: "open", Deadline: "2022-08-01"}})
		}
		plan := decodeB1[acquisition.PlanView](t, sales.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{MajorID: major, AdvisorID: adv.UserID, TargetSchool: "fixture school", ClassType: "fixture class"}, DeliveryItems: items}, nil, 200))
		doc := startOriginal(t, sales, lead.ID)
		doc.finish(t, sales)
		lead.Version = plan.Version
		sign := decodeB1[acquisition.SignResult](t, sales.call(t, "POST", signPath(lead.ID), signCommand(lead, doc.ID), idKey(nonce(t)), 201))
		exec(`INSERT INTO edu_student_accounts(student_id,user_id,department_id) VALUES($1,$2,$3)`, sign.StudentID, account.UserID, sales.dept)
		var ids []string
		for i, item := range plan.DeliveryItems {
			exec(`UPDATE edu_services SET kind=$1,teacher_binding_id=$2,version=version+1 WHERE id=$3`, kinds[i], teacher.grant, item.ID)
			ids = append(ids, item.ID)
		}
		return sign.StudentID, ids
	}
	mine, ids := enroll("Teaching fixture A", advisor, student, "portfolio", "competition", "patent", "patent")
	outside, _ := enroll("Teaching fixture B", otherAdvisor, otherStudent, "portfolio")
	task, comp, personal, school := ids[0], ids[1], ids[2], ids[3]
	taskPath := "/teaching/tasks/" + task
	upload := func(who member, purpose, resource string) string {
		in := docInput(who.dept, "")
		delete(in, "leadId")
		in["purpose"] = purpose
		in["resourceId"] = resource
		p := decodeB1[originalTicket](t, who.call(t, "POST", "/uploads", in, idKey(nonce(t)), 201))
		p.finish(t, who)
		return p.ID
	}
	t.Run("weekly_shared_business_week_and_owned_mutation", func(t *testing.T) {
		in := teaching.WeeklyInput{OccurredOn: "2025-01-07", ContactResult: "phone", Output: "draft", Feedback: "clear", TeacherProgress: "layout", Issue: "spacing", RiskLevel: "high", Risk: "review"}
		v := decodeB1[teaching.Receipt](t, advisor.call(t, "POST", "/students/"+mine+"/weekly-follow-ups", in, nil, 201))
		advisor.call(t, "POST", "/students/"+outside+"/weekly-follow-ups", in, nil, 404)
		if scalar(`SELECT count(*) FROM edu_weekly_facts WHERE id=$1 AND student_id=$2 AND week_start='2025-01-01' AND actor_id=$3 AND risk='review'`, v.ID, mine, advisor.UserID) != 1 {
			t.Fatal("wrong business week, actor or risk")
		}
		roster := decodeB1[teaching.Roster](t, advisor.call(t, "GET", "/advising/students", nil, nil, 200))
		var named, majorRead bool
		for _, s := range roster.Items {
			switch s.StudentID {
			case mine:
				named = s.AssignedToMe && len(s.FollowUps) > 0 && s.FollowUps[0].ID == v.ID && s.FollowUps[0].RiskLevel == "high" && s.FollowUps[0].Risk == "review"
			case outside:
				majorRead = !s.AssignedToMe
			}
		}
		if !named || !majorRead {
			t.Fatal("roster lost named contact or misclassified major-only plan")
		}
		path := "/students/" + mine + "/weekly-follow-ups"
		check := func(level string) {
			t.Helper()
			report := decodeB1[academics.Supervision](t, academic.call(t, "GET", "/academic/supervision", nil, nil, 200))
			var follow, overdue int
			for _, student := range report.RiskStudents {
				if student.StudentID != mine {
					continue
				}
				for _, reason := range student.Reasons {
					switch reason.Kind {
					case "follow_up":
						follow++
						if reason.RiskLevel == nil || *reason.RiskLevel != level || reason.FollowUpID == nil || *reason.FollowUpID != v.ID {
							t.Fatalf("risk reason does not identify the latest graded contact: %+v", reason)
						}
					case "overdue":
						overdue++
					}
				}
			}
			if (level == "none" && follow != 0) || (level != "none" && follow != 1) || overdue == 0 {
				t.Fatalf("level=%s follow-up reasons=%d independent overdue=%d", level, follow, overdue)
			}
		}
		check("high")
		for _, invalid := range []string{"", "unrated", "invalid"} {
			in.RiskLevel = invalid
			advisor.call(t, "POST", path, in, nil, 422)
		}
		for _, step := range []struct{ level, note string }{{"none", "无风险"}, {"low", ""}, {"medium", "联系记录"}, {"none", ""}} {
			in.RiskLevel, in.Risk = step.level, step.note
			v = decodeB1[teaching.Receipt](t, advisor.call(t, "POST", path, in, nil, 201))
			check(step.level)
		}
	})
	t.Run("role_specific_library_batch_rollback_and_byte_revocation", func(t *testing.T) {
		file := upload(academic, "library_material", academic.dept)
		in := teaching.MaterialInput{Title: "local lecture", Category: "lecture", FileID: file}
		advisor.call(t, "POST", "/academic/library", in, nil, 403)
		mat := decodeB1[teaching.Receipt](t, academic.call(t, "POST", "/academic/library", in, nil, 201))
		path := "/academic/library/" + mat.ID + "/audience"
		a := teaching.Audience{ExpectedVersion: 1, AdvisorBindings: []string{advisor.grant}, TeacherBindings: []string{}, Students: []string{mine}, NotifyStudents: true}
		academic.call(t, "PUT", path, a, nil, 200)
		readPath := "/files/" + file + "/access"
		if got := student.call(t, "GET", readPath, nil, nil, 200); !bytes.Equal(got.data, []byte(originalText)) {
			t.Fatal("wrong material bytes")
		}
		for _, who := range []member{teacher, otherAdvisor, otherStudent} {
			mustStatus(t, who, "GET", readPath, nil, nil, 403, 404)
		}
		check := func(body string, want int) {
			if scalar(`SELECT count(*) FROM edu_student_messages WHERE body=$1 AND sender_id=$2`, body, advisor.UserID) != want {
				t.Fatal("unexpected partial fanout for " + body)
			}
		}
		msg := teaching.MessageInput{StudentIDs: []string{mine, outside}, MaterialIDs: []string{mat.ID}, Body: "owned-only notice"}
		advisor.call(t, "POST", "/advising/messages", msg, nil, 404)
		check(msg.Body, 0)
		msg.StudentIDs = []string{mine}
		private := teaching.MaterialInput{Title: "skills reference", Category: "skills", FileID: upload(academic, "library_material", academic.dept)}
		closed := decodeB1[teaching.Receipt](t, academic.call(t, "POST", "/academic/library", private, nil, 201))
		mixed := msg
		mixed.MaterialIDs = []string{mat.ID, closed.ID}
		advisor.call(t, "POST", "/advising/messages", mixed, nil, 404)
		check(msg.Body, 0)
		advisor.call(t, "POST", "/advising/messages", msg, nil, 201)
		check(msg.Body, 1)
		a.ExpectedVersion = 2
		a.Students = []string{}
		a.TeacherBindings = []string{teacher.grant}
		a.NotifyStudents = false
		academic.call(t, "PUT", path, a, nil, 200)
		teacher.call(t, "GET", readPath, nil, nil, 200)
		mustStatus(t, student, "GET", readPath, nil, nil, 403, 404)
		advisor.call(t, "POST", "/advising/messages", msg, nil, 404)
		check(msg.Body, 1)
	})
	t.Run("lesson_and_progress_are_one_immutable_scoped_source", func(t *testing.T) {
		p := teaching.ProgressInput{Percent: 101, Description: "staff note", ServiceProgress: "version 2"}
		teacher.call(t, "POST", taskPath+"/progress", p, nil, 422)
		p.Percent = 45
		proof := upload(teacher, "task_evidence", task)
		attendance := studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", task)
		l := teaching.LessonInput{Content: p.Description, ServiceProgress: p.ServiceProgress, Percent: &p.Percent, Remark: "仅本人和财务核对",
			StartedAt: "2025-01-07T10:00:00Z", Minutes: 90, ActualHours: "1.50", OccurredOn: "2025-01-07", Category: "作品集", ProofURL: "https://example.invalid/isolated-recording", AttendanceFileID: attendance}
		before := decodeB1[teaching.Task](t, teacher.call(t, "GET", taskPath, nil, nil, 200))
		if len(before.Progress) != 0 {
			t.Fatal("expected fresh task")
		}
		advisor.call(t, "POST", taskPath+"/lessons", l, nil, 403)
		otherTeacher.call(t, "POST", taskPath+"/lessons", l, nil, 404)
		l.AttendanceFileID = proof
		teacher.call(t, "POST", taskPath+"/lessons", l, nil, 422)
		l.AttendanceFileID = attendance
		l.ProofFileID = attendance
		teacher.call(t, "POST", taskPath+"/lessons", l, nil, 422)
		l.ProofFileID = ""
		teacher.call(t, "POST", "/teaching/tasks/"+comp+"/lessons", l, nil, 404)
		l.ProofURL = "https://user:secret@example.invalid/record"
		teacher.call(t, "POST", taskPath+"/lessons", l, nil, 422)
		l.ProofURL, l.ProofPassword = "https://example.invalid/isolated-recording", "access-123"
		l.ProofFileID = proof
		lesson := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", taskPath+"/lessons", l, nil, 201))
		passwordPath := "/teaching/lessons/" + lesson.ID + "/proof-password"
		for _, reader := range []member{academic, advisor, teacher} {
			if decodeB1[string](t, reader.call(t, "GET", passwordPath, nil, nil, 200)) != l.ProofPassword {
				t.Fatal("wrong recording password")
			}
		}
		otherAdvisor.call(t, "GET", passwordPath, nil, nil, 404)
		otherTeacher.call(t, "GET", passwordPath, nil, nil, 404)
		student.call(t, "GET", passwordPath, nil, nil, 403)
		if bytes.Contains(teacher.call(t, "GET", taskPath, nil, nil, 200).data, []byte(l.ProofPassword)) {
			t.Fatal("password leaked in task projection")
		}

		teacher.call(t, "POST", taskPath+"/lessons", l, nil, 409)
		l.ProofFileID = ""
		l.ProofURL = "https://example.invalid/isolated-recording"
		l.AttendanceFileID = studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", task)
		teacher.call(t, "POST", taskPath+"/lessons", l, nil, 409)
		v := decodeB1[teaching.Task](t, teacher.call(t, "GET", taskPath, nil, nil, 200))
		if len(v.Progress) != 1 || v.Progress[0].Percent != 45 || v.Progress[0].ServiceProgress != p.ServiceProgress {
			t.Fatal("lesson and progress were not atomic")
		}
		progress := v.Progress[0]
		if scalar(`SELECT count(*) FROM edu_lesson_facts WHERE id=$1 AND progress_id=$2 AND student_id=$3 AND minutes=90 AND units=1.5 AND proof_file_id=$4`, lesson.ID, progress.ID, mine, proof) != 1 {
			t.Fatal("shared finance/academic fact differs")
		}
		if _, e := db.Exec(ctx, `UPDATE edu_lesson_facts SET units=2 WHERE id=$1`, lesson.ID); e == nil {
			t.Fatal("overwrote lesson")
		}
		if len(v.Lessons) != 1 || v.Lessons[0].ID != lesson.ID || v.Lessons[0].ProgressID != progress.ID || v.TargetSchool != "fixture school" ||
			v.Lessons[0].Quote == nil || v.Lessons[0].Quote.Amount != "" || v.Lessons[0].Quote.Message == "" || v.Lessons[0].AttendanceFileID != attendance || v.Lessons[0].Remark != l.Remark {
			t.Fatal("teacher task inconsistent with lesson facts")
		}
		teacher.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 200)
		for _, reader := range []member{academic, advisor, otherTeacher, student} {
			reader.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
		}
		type academicOverview struct {
			Items []struct {
				Delivery                                    struct{ ID string }
				LatestLesson, LatestFollowUp, ContactResult string
			}
		}
		report := decodeB1[academicOverview](t, academic.call(t, "GET", "/academic/overview", nil, nil, 200))
		shared := false
		for _, item := range report.Items {
			if item.Delivery.ID == task && strings.HasPrefix(item.LatestLesson, "2025-01-07T11:30:00") && item.LatestFollowUp == "2025-01-07" && item.ContactResult == "phone" {
				shared = true
			}
		}
		if !shared {
			t.Fatal("academic overview lost the shared weekly or lesson fact")
		}
		exec(`UPDATE edu_services SET status='done',deadline=NULL,version=version+1 WHERE id=$1`, task)
		overview := decodeB1[teaching.Overview](t, teacher.call(t, "GET", "/teaching/me/overview", nil, nil, 200))
		if len(overview.Categories) != 6 {
			t.Fatal("missing teaching categories")
		}
		closedTaskVisible := false
		for _, d := range overview.Assigned {
			if d.ID == task && d.Status == "done" {
				closedTaskVisible = true
			}
		}
		if !closedTaskVisible {
			t.Fatal("assigned task without pending or deadline alert disappeared")
		}
		otherOverview := decodeB1[teaching.Overview](t, otherTeacher.call(t, "GET", "/teaching/me/overview", nil, nil, 200))
		if len(otherOverview.Assigned) != 0 {
			t.Fatal("other teacher's assigned tasks leaked")
		}
		for _, c := range overview.Categories {
			if c.Kind == "portfolio" && c.Students != 2 || c.Kind == "patent" && c.Students != 1 {
				t.Fatal("category count not distinct by student")
			}
		}
		otherTeacher.call(t, "GET", taskPath, nil, nil, 404)
		p.Percent = 65
		latest := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", taskPath+"/progress", p, nil, 201))
		if latest.ID == progress.ID || scalar(`SELECT count(*) FROM edu_progress_facts WHERE id=$1 AND percent=45`, progress.ID) != 1 {
			t.Fatal("a later update replaced the lesson's source progress")
		}
		if _, err := db.Exec(ctx, `UPDATE edu_progress_facts SET percent=100 WHERE id=$1`, progress.ID); err == nil {
			t.Fatal("historical progress was mutable")
		}
		exec(`UPDATE edu_services SET teacher_binding_id=NULL,version=version+1 WHERE id=$1`, task)
		teacher.call(t, "GET", taskPath, nil, nil, 404)
		teacher.call(t, "POST", taskPath+"/progress", p, nil, 404)
		mustStatus(t, teacher, "GET", "/files/"+proof+"/access", nil, nil, 404, 403)
		teacher.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
		exec(`CALL edu_set_teacher_eligibility($1,'portfolio',true,'new assignment')`, otherTeacher.grant)
		exec(`UPDATE edu_services SET teacher_binding_id=$2,version=version+1 WHERE id=$1`, task, otherTeacher.grant)
		reassigned := decodeB1[teaching.Task](t, otherTeacher.call(t, "GET", taskPath, nil, nil, 200))
		if len(reassigned.Lessons) != 1 || reassigned.Lessons[0].Quote != nil || reassigned.Lessons[0].AttendanceFileID != "" || reassigned.Lessons[0].Remark != "" {
			t.Fatal("private evidence, pay or remark exposed after reassignment")
		}
		otherTeacher.call(t, "GET", "/files/"+attendance+"/access", nil, nil, 404)
	})
	t.Run("teacher_identity_is_scoped_and_distinguishes_same_names", func(t *testing.T) {
		account1 := provision(t, g, dept, "student")
		account2 := provision(t, g, dept, "student")
		first, firstIDs := enroll("Same name", advisor, account1, "competition", "patent")
		second, secondIDs := enroll("Same name", advisor, account2, "competition", "patent")
		exec(`UPDATE edu_plans SET class_type='',version=version+1 WHERE student_id=$1`, second)
		assertIdentity := func(d teaching.Delivery, id, class string) {
			t.Helper()
			if d.StudentID != id || d.StudentName != "Same name" || d.ClassType == nil || *d.ClassType != class {
				t.Fatalf("incorrect task identity: %+v", d)
			}
		}
		overview := decodeB1[teaching.Overview](t, teacher.call(t, "GET", "/teaching/me/overview", nil, nil, 200))
		found := map[string]teaching.Delivery{}
		for _, d := range overview.Assigned {
			found[d.ID] = d
		}
		assertIdentity(found[firstIDs[0]], first, "fixture class")
		assertIdentity(found[secondIDs[0]], second, "")
		for _, pair := range []struct{ id, student, class, route string }{
			{firstIDs[0], first, "fixture class", "/competitions/"},
			{secondIDs[1], second, "", "/patents/"},
		} {
			task := decodeB1[teaching.Task](t, teacher.call(t, "GET", "/teaching/tasks/"+pair.id, nil, nil, 200))
			assertIdentity(task.Delivery, pair.student, pair.class)
			teacher.call(t, "GET", pair.route+pair.id, nil, nil, 404)
		}
		teacher.call(t, "PATCH", "/competitions/"+firstIDs[0]+"/progress", teaching.CompetitionInput{CompetitionType: "design", Registration: "registered", Award: "pending", Authors: []string{"author"}, Percent: 10}, nil, 200)
		teacher.call(t, "PATCH", "/patents/"+secondIDs[1]+"/progress", teaching.PatentInput{PatentType: "software", Goal: "application", Path: "personal", Status: "fee_reduced", Holders: []string{"holder"}, Inventors: []string{"inventor"}, Percent: 10}, nil, 200)
		c := decodeB1[teaching.Competition](t, teacher.call(t, "GET", "/competitions/"+firstIDs[0], nil, nil, 200))
		p := decodeB1[teaching.Patent](t, teacher.call(t, "GET", "/patents/"+secondIDs[1], nil, nil, 200))
		assertIdentity(c.Delivery, first, "fixture class")
		assertIdentity(p.Delivery, second, "")
		exec(`CALL edu_set_teacher_eligibility($1,'competition',true,'isolated transfer')`, otherTeacher.grant)
		for id, binding := range map[string]string{firstIDs[0]: otherTeacher.grant, secondIDs[1]: ""} {
			path := "/academic/deliveries/" + id
			delivery := decodeB1[academics.Delivery](t, academic.call(t, "GET", path, nil, nil, 200))
			cmd := academics.Assignment{ExpectedVersion: delivery.Version}
			if binding != "" {
				cmd.TeacherBindingID = &binding
			}
			academic.call(t, "PUT", path+"/assignments", cmd, nil, 200)
		}
		teacher.call(t, "GET", "/teaching/tasks/"+firstIDs[0], nil, nil, 404)
		teacher.call(t, "GET", "/competitions/"+firstIDs[0], nil, nil, 404)
		teacher.call(t, "GET", "/teaching/tasks/"+secondIDs[1], nil, nil, 404)
		teacher.call(t, "GET", "/patents/"+secondIDs[1], nil, nil, 404)
		overview = decodeB1[teaching.Overview](t, teacher.call(t, "GET", "/teaching/me/overview", nil, nil, 200))
		for _, d := range overview.Assigned {
			if d.ID == firstIDs[0] || d.ID == secondIDs[1] {
				t.Fatal("revoked assignment remained visible")
			}
		}
		moved := decodeB1[teaching.Task](t, otherTeacher.call(t, "GET", "/teaching/tasks/"+firstIDs[0], nil, nil, 200))
		assertIdentity(moved.Delivery, first, "fixture class")
	})
	t.Run("case_types_ordered_authorship_and_approved_edges", func(t *testing.T) {
		ci := teaching.CompetitionInput{CompetitionType: "fixture", Registration: "registered", Award: "pending", Authors: []string{"author two", "author one"}, Percent: 30}
		teacher.call(t, "PATCH", "/competitions/"+comp+"/progress", ci, nil, 200)
		teacher.call(t, "PATCH", "/competitions/"+personal+"/progress", ci, nil, 404)
		c := decodeB1[teaching.Competition](t, teacher.call(t, "GET", "/competitions/"+comp, nil, nil, 200))
		if c.Delivery.Target != "fixture target" || c.Authors[0] != "author two" {
			t.Fatal("competition attribution or contract target changed")
		}
		teacher.call(t, "POST", "/competitions/"+comp+"/reminders", teaching.Reminder{Body: "fixture-only reminder"}, nil, 201)
		if scalar(`SELECT count(*) FROM edu_student_messages WHERE student_id=$1 AND body='fixture-only reminder'`, mine) != 1 {
			t.Fatal("case reminder not linked to student")
		}
		pat := teaching.PatentInput{PatentType: "software", Goal: "application", Path: "personal", Status: "school_complete", Holders: []string{"holder"}, Inventors: []string{"inventor B", "inventor A"}, Percent: 5}
		pp := "/patents/" + personal + "/progress"
		teacher.call(t, "PATCH", pp, pat, nil, 422)
		pat.Status = "fee_reduced"
		teacher.call(t, "PATCH", pp, pat, nil, 200)
		schoolPat := pat
		schoolPat.Path = "school"
		sp := "/patents/" + school + "/progress"
		teacher.call(t, "PATCH", sp, schoolPat, nil, 422)
		schoolPat.Status = "school_complete"
		teacher.call(t, "PATCH", sp, schoolPat, nil, 200)
		pat.ExpectedVersion = 1
		pat.Status = "accepted"
		teacher.call(t, "PATCH", pp, pat, nil, 409)
		exec(`CALL edu_set_patent_transition($1,'design','application','personal','fee_reduced','accepted',true,'different local type')`, sales.dept)
		teacher.call(t, "PATCH", pp, pat, nil, 409)
		exec(`CALL edu_set_patent_transition($1,'software','application','personal','fee_reduced','accepted',true,'local fixture only')`, sales.dept)
		teacher.call(t, "PATCH", pp, pat, nil, 200)
		type conflict struct{ Code string }
		reclass := decodeB1[conflict](t, academic.call(t, "PATCH", "/academic/deliveries/"+personal, map[string]any{"kind": "competition", "expectedVersion": 2}, nil, 409))
		if reclass.Code != "delivery_has_case" {
			t.Fatal("finance case identity not protected from reclassification", reclass.Code)
		}
		schoolPat.ExpectedVersion = 1
		schoolPat.Status = "accepted"
		teacher.call(t, "PATCH", sp, schoolPat, nil, 409)
		if scalar(`SELECT count(*) FROM edu_patent_scope p JOIN edu_student_outcomes o USING(student_id,delivery_id) WHERE p.id=$1 AND p.student_id=$2 AND o.detail->>'status'='accepted'`, personal, mine) != 1 || scalar(`SELECT count(*) FROM edu_case_history WHERE delivery_id=$1`, personal) != 2 {
			t.Fatal("patent accounting identity or outcomes missing revisions")
		}
	})
	t.Run("lesson_recording_is_private_course_proof", func(t *testing.T) {
		// A single 16x16 blue MPEG-4 frame, generated locally by ffmpeg.
		video, err := base64.StdEncoding.DecodeString(`AAAAHGZ0eXBpc29tAAACAGlzb21pc28ybXA0MQAAAvdtb292AAAAbG12aGQAAAAAAAAAAAAAAAAA
AAPoAAAAKAABAAABAAAAAAAAAAAAAAAAAQAAAAAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAEAA
AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACAAACRnRyYWsAAABcdGtoZAAAAAMAAAAAAAAA
AAAAAAEAAAAAAAAAKAAAAAAAAAAAAAAAAAAAAAAAAQAAAAAAAAAAAAAAAAAAAAEAAAAAAAAAAAAA
AAAAAEAAAAAAEAAAABAAAAAAACRlZHRzAAAAHGVsc3QAAAAAAAAAAQAAACgAAAAAAAEAAAAAAb5t
ZGlhAAAAIG1kaGQAAAAAAAAAAAAAAAAAADIAAAACAFXEAAAAAAAtaGRscgAAAAAAAAAAdmlkZQAA
AAAAAAAAAAAAAFZpZGVvSGFuZGxlcgAAAAFpbWluZgAAABR2bWhkAAAAAQAAAAAAAAAAAAAAJGRp
bmYAAAAcZHJlZgAAAAAAAAABAAAADHVybCAAAAABAAABKXN0YmwAAADFc3RzZAAAAAAAAAABAAAA
tW1wNHYAAAAAAAAAAQAAAAAAAAAAAAAAAAAAAAAAEAAQAEgAAABIAAAAAAAAAAEAAAAAAAAAAAAA
AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY//8AAABPZXNkcwAAAAADgICAPgABAASAgIAwIBEAAAAA
Aw1AAAAPoAWAgIAeAAABsAEAAAG1iRMAAAEAAAABIADEjYgAzQCEAhRjBoCAgAECAAAAEHBhc3AA
AAABAAAAAQAAABhzdHRzAAAAAAAAAAEAAAABAAACAAAAABxzdHNjAAAAAAAAAAEAAAABAAAAAQAA
AAEAAAAUc3RzegAAAAAAAAAUAAAAAQAAABRzdGNvAAAAAAAAAAEAAAMjAAAAPXVkdGEAAAA1bWV0
YQAAAAAAAAAhaGRscgAAAAAAAAAAbWRpcmFwcGwAAAAAAAAAAAAAAAAIaWxzdAAAAAhmcmVlAAAA
HG1kYXQAAAGzABAHAAABthBgUYKhtgeAWg==`)
		must(t, err)
		input := func(data []byte, purpose, parent string) map[string]any {
			digest := sha256.Sum256(data)
			return map[string]any{"purpose": purpose, "resourceId": parent, "departmentId": teacher.dept,
				"filename": "课程录屏.MP4", "contentType": "video/mp4", "sha256": hex.EncodeToString(digest[:]), "size": len(data)}
		}
		teacher.call(t, "POST", "/uploads", input(video, "finance_evidence", teacher.UserID), idKey(nonce(t)), 422)
		academic.call(t, "POST", "/uploads", input(video, "library_material", academic.dept), idKey(nonce(t)), 422)
		student.call(t, "POST", "/uploads", input(video, "student_material", mine), idKey(nonce(t)), 422)
		otherTeacher.call(t, "POST", "/uploads", input(video, "task_evidence", comp), idKey(nonce(t)), 404)
		teacher.call(t, "POST", "/uploads", input(video, "lesson_evidence", mine), idKey(nonce(t)), 404)
		start := func(data []byte, want int) string {
			t.Helper()
			in := input(data, "task_evidence", comp)
			ticket := decodeB1[originalTicket](t, teacher.call(t, "POST", "/uploads", in, idKey(nonce(t)), 201))
			req, err := http.NewRequestWithContext(ctx, "PUT", ticket.URL, bytes.NewReader(data))
			must(t, err)
			for key, value := range ticket.Headers {
				req.Header.Set(key, value)
			}
			resp, err := http.DefaultClient.Do(req)
			must(t, err)
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatalf("recording staging PUT: %d", resp.StatusCode)
			}
			teacher.call(t, "POST", "/uploads/"+ticket.ID+"/complete", nil, nil, want)
			return ticket.ID
		}
		for _, malformed := range [][]byte{video[:len(video)-1], bytes.Replace(video, []byte("vide"), []byte("soun"), 1)} {
			id := start(malformed, 422)
			teacher.call(t, "GET", "/files/"+id+"/access", nil, nil, 404)
		}
		proof := start(video, 200)
		path := "/files/" + proof + "/access"
		academic.call(t, "GET", path, nil, nil, 404)
		lessonPath := "/teaching/tasks/" + comp + "/lessons"
		cmd := teaching.LessonInput{OccurredOn: "2025-02-01", Minutes: 60, ActualHours: "1", Category: "竞赛", Content: "竞赛复盘",
			ProofURL: "https://example.invalid/recording", AttendanceFileID: proof}
		teacher.call(t, "POST", lessonPath, cmd, nil, 422)
		cmd.AttendanceFileID = studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", comp)
		cmd.ProofFileID, cmd.ProofURL = proof, ""
		lesson := decodeB1[teaching.Receipt](t, teacher.call(t, "POST", lessonPath, cmd, nil, 201))
		read := func(who member) {
			t.Helper()
			r := who.call(t, "GET", path, nil, nil, 200)
			if !bytes.Equal(r.data, video) || r.Header.Get("Content-Type") != "video/mp4" ||
				!strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment;") || !strings.Contains(r.Header.Get("Cache-Control"), "no-store") {
				t.Fatal("authorized download lost the recording or private attachment headers")
			}
		}
		read(teacher)
		read(academic)
		read(advisor)
		for _, who := range []member{student, otherTeacher, otherAdvisor} {
			who.call(t, "GET", path, nil, nil, 404)
		}
		reviewer := provision(t, g, dept, "finance")
		exec(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','recording test')`, teacher.dept, teacher.UserID)
		exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
			VALUES($1,'lesson','competition','engineering','recording-test','isolated fixture','2025-01-01','2026-01-01','CNY',90,2,'half_up',true,true,60)`, teacher.dept)
		claim := finance.ClaimInput{Kind: "lesson", SourceID: lesson.ID, EvidenceID: proof, Description: "recording test"}
		teacher.call(t, "POST", "/teaching/me/claims", claim, nil, 404)
		claim.EvidenceID = b4File(t, teacher)
		draft := decodeB1[finance.Claim](t, teacher.call(t, "POST", "/teaching/me/claims", claim, nil, 201))
		reviewer.call(t, "GET", path, nil, nil, 404)
		teacher.call(t, "POST", "/finance/claims/"+draft.ID+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
		read(reviewer)
		exec(`UPDATE edu_services SET teacher_binding_id=NULL,version=version+1 WHERE id=$1`, comp)
		teacher.call(t, "GET", path, nil, nil, 404)
	})
}
