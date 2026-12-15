//go:build integration

package integration_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/students"
	"yanmingtong/backend/internal/teaching"
)

func TestB3MaterialDispatch(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	server := endpoint(t)
	dept := "B3D" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, server, dept, "sales")
	staff := provision(t, server, dept, "academic")
	foreign := provision(t, server, dept+"X", "academic")
	advisor := provision(t, server, dept, "advisor")
	first := provision(t, server, dept, "student")
	second := provision(t, server, dept, "student")
	var major, otherMajor string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, staff.dept).Scan(&major))
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, foreign.dept).Scan(&otherMajor))
	publish(t, policyInput(staff.dept, "sales", "b3-dispatch", "2022-01-01", "0.02"), true)
	enroll := func(name, majorID, existing string) string {
		t.Helper()
		lead := newLead(t, seller, name, "", "", "")
		plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
			ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{MajorID: majorID, ServiceStatus: "active"},
			DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "资料验收", Target: "初稿", Status: "open"}}},
		}, nil, 200))
		lead.Version = plan.Version
		doc := startOriginal(t, seller, lead.ID)
		doc.finish(t, seller)
		cmd := signCommand(lead, doc.ID)
		if existing != "" {
			cmd.StudentChoice = "existing"
			cmd.StudentID = existing
			cmd.MatchReason = "同一学生不同合同，已人工核实"
		}
		return decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), cmd, idKey(nonce(t)), 201)).StudentID
	}
	sid := enroll("多份规划", major, "")
	enroll("多份规划", major, sid)
	sid2 := enroll("同专业", major, "")
	// newLead gives every lead the same free-text school major. Only the actual
	// plan ID selects the first two students; this one must not join their send.
	outside := enroll("原名单学生", "", "")
	bind := func(id string, m member) {
		t.Helper()
		_, err := db.Exec(ctx, `CALL stu_bind_account($1,$2,NULL,'dispatch test identity')`, id, m.grant)
		must(t, err)
	}
	bind(sid, first)
	catalog := func(who member, title string) (teaching.Receipt, string) {
		t.Helper()
		in := docInput(who.dept, "")
		delete(in, "leadId")
		in["purpose"], in["resourceId"] = "library_material", who.dept
		file := decodeB1[originalTicket](t, who.call(t, "POST", "/uploads", in, idKey(nonce(t)), 201))
		file.finish(t, who)
		return decodeB1[teaching.Receipt](t, who.call(t, "POST", "/academic/library", teaching.MaterialInput{Title: title, Category: "lecture", FileID: file.ID}, nil, 201)), file.ID
	}
	one, file := catalog(staff, "资料一")
	two, file2 := catalog(staff, "资料二")
	untouched, hidden := catalog(staff, "未选择的资料")
	other, _ := catalog(foreign, "跨部门资料")
	path := "/academic/library/" + one.ID + "/audience"
	audience := teaching.Audience{ExpectedVersion: one.Version, TeacherBindings: []string{}, AdvisorBindings: []string{advisor.grant}, Students: []string{outside}}
	one = decodeB1[teaching.Receipt](t, staff.call(t, "PUT", path, audience, nil, 200))
	const recipients = "/academic/library/recipients"
	const dispatches = "/academic/library/dispatches"
	roster := decodeB1[academic.DispatchRoster](t, staff.call(t, "GET", recipients, nil, nil, 200))
	if len(roster.Students) != 3 || len(roster.Majors) != 1 || roster.Majors[0].ID != major {
		t.Fatalf("unexpected plan roster: %+v", roster)
	}
	for _, r := range roster.Students {
		if r.Reachable != (r.ID == sid) || r.ID == outside && len(r.MajorIDs) != 0 || r.ID != outside && (len(r.MajorIDs) != 1 || r.MajorIDs[0] != major) {
			t.Fatalf("wrong reachability or enrollment: %+v", r)
		}
	}
	request := academic.DispatchInput{Materials: []teaching.Receipt{one, two}, MajorIDs: []string{major}, StudentIDs: []string{sid, sid2}, Body: "请查收本周资料"}
	for _, who := range []member{advisor, first} {
		who.call(t, "GET", recipients, nil, nil, 403)
		who.call(t, "GET", dispatches, nil, nil, 403)
		who.call(t, "POST", dispatches, request, nil, 403)
	}
	foreign.call(t, "POST", dispatches, request, nil, 404)
	invalid := request
	invalid.Materials = []teaching.Receipt{one, other}
	staff.call(t, "POST", dispatches, invalid, nil, 404)
	invalid = request
	invalid.MajorIDs = []string{major, otherMajor}
	staff.call(t, "POST", dispatches, invalid, nil, 409)
	invalid = request
	invalid.StudentIDs = []string{sid}
	staff.call(t, "POST", dispatches, invalid, nil, 409)
	invalid.StudentIDs = []string{sid, outside}
	staff.call(t, "POST", dispatches, invalid, nil, 409)
	invalid.StudentIDs = []string{}
	staff.call(t, "POST", dispatches, invalid, nil, 422)
	// A valid first student and an unbound second student must roll back all
	// grants, material versions, message rows and the history entry together.
	staff.call(t, "POST", dispatches, request, nil, 409)
	history := func(who member) []academic.MaterialDispatch {
		t.Helper()
		return decodeB1[academic.DispatchHistory](t, who.call(t, "GET", dispatches, nil, nil, 200)).Items
	}
	if h := history(staff); h == nil || len(h) != 0 {
		t.Fatalf("rejected delivery created history: %+v", h)
	}
	mustStatus(t, first, "GET", "/files/"+file+"/access", nil, nil, 403, 404)
	bind(sid2, second)
	ok := decodeB1[academic.MaterialDispatch](t, staff.call(t, "POST", dispatches, request, nil, 201))
	if ok.Delivered != 2 || len(ok.Students) != 2 || len(ok.Materials) != 2 || len(ok.Majors) != 1 || ok.Majors[0].ID != major {
		t.Fatalf("wrong receipt: %+v", ok)
	}
	staff.call(t, "POST", dispatches, request, nil, 409)
	var messages, notifications, versions, kept int
	must(t, db.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM edu_student_messages WHERE sender_id=$1),
 (SELECT count(*) FROM river_job j JOIN edu_student_messages m ON j.args->>'resourceId'=m.id::text WHERE m.dispatch_id=$2 AND j.args->>'kind'='material.released'),
 (SELECT count(*) FROM edu_library_items WHERE (id=$3 AND version=3) OR (id=$4 AND version=2) OR (id=$5 AND version=1)),
 (SELECT count(*) FROM edu_library_students WHERE student_id=$6 AND material_id=$3)`, staff.UserID, ok.ID, one.ID, two.ID, untouched.ID, outside).Scan(&messages, &notifications, &versions, &kept))
	if messages != 4 || notifications != 2 || versions != 3 || kept != 1 {
		t.Fatalf("message rows=%d hints=%d matching versions=%d preserved grants=%d", messages, notifications, versions, kept)
	}
	advisor.call(t, "GET", "/files/"+file+"/access", nil, nil, 200)
	advisor.call(t, "POST", "/advising/messages", teaching.MessageInput{StudentIDs: []string{sid}, MaterialIDs: []string{one.ID}, Body: "无负责关系"}, nil, 404)
	for _, who := range []member{first, second} {
		who.call(t, "GET", "/files/"+file+"/access", nil, nil, 200)
		who.call(t, "GET", "/files/"+file2+"/access", nil, nil, 200)
		mustStatus(t, who, "GET", "/files/"+hidden+"/access", nil, nil, 403, 404)
	}
	audience.ExpectedVersion = one.Version
	staff.call(t, "PUT", path, audience, nil, 409)
	audience.ExpectedVersion++
	staff.call(t, "PUT", path, audience, nil, 200)
	mustStatus(t, first, "GET", "/files/"+file+"/access", nil, nil, 403, 404)
	first.call(t, "GET", "/files/"+file2+"/access", nil, nil, 200)
	dash := decodeB1[students.Dashboard](t, first.call(t, "GET", "/student/me/dashboard", nil, nil, 200))
	var visible int
	for _, m := range dash.Messages {
		if m.DispatchID == nil || *m.DispatchID != ok.ID || m.Body != request.Body {
			t.Fatal("wrong student message grouping")
		}
		if m.FileID != nil {
			if *m.FileID != file2 {
				t.Fatal("message retained a revoked file capability")
			}
			visible++
		}
	}
	if len(dash.Messages) != 2 || visible != 1 {
		t.Fatalf("wrong dashboard after partial revocation: %+v", dash.Messages)
	}
	if h := history(staff); len(h) != 1 || h[0].ID != ok.ID || h[0].Delivered != 2 || h[0].Body != request.Body || len(history(foreign)) != 0 {
		t.Fatal("incorrect historical delivery or scope")
	}
}
