//go:build integration

package integration_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
)

func TestB2DepartmentTickets(t *testing.T) {
	if os.Getenv("B0_TEST_DATABASE_URL") == "" || os.Getenv("B0_BIN_DIR") == "" {
		t.Fatal("use the disposable integration harness")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "B2T" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, dept, "sales")
	staff := provision(t, g, dept, "academic")
	director := provision(t, g, dept, "director")
	foreign := provision(t, g, dept+"X", "director")
	first := provision(t, g, dept, "teacher")
	next := provision(t, g, dept, "teacher")
	student := provision(t, g, dept, "student")
	var major string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, staff.dept).Scan(&major))
	lead := newLead(t, seller, "部门工单学生", "真实交付", "", "")
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{MajorID: major, ServiceStatus: "fixture-active"},
		DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "论文初稿", Target: "初稿", Status: "fixture-open"}}},
	}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	publish(t, policyInput(seller.dept, "sales", "B2-ticket", "2022-01-01", "0.02"), true)
	signed := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201))
	_, err = db.Exec(ctx, `CALL edu_publish_policy($1,1,'isolated ticket fixture','UTC',1,false,ARRAY['fixture-open'],ARRAY['fixture-done'],1,'all',ARRAY[]::text[],'null')`, staff.dept)
	must(t, err)
	eligibility := func(m member, enabled bool) {
		t.Helper()
		_, err := db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,'paper',$2,'isolated ticket fixture')`, m.grant, enabled)
		must(t, err)
	}
	eligibility(first, true)
	eligibility(next, true)
	type body = map[string]any
	path := "/academic/deliveries/" + plan.DeliveryItems[0].ID
	d := decodeB1[academic.Delivery](t, staff.call(t, "PATCH", path, body{"expectedVersion": 1, "kind": "paper"}, nil, 200))
	assign := func(m member) {
		t.Helper()
		d = decodeB1[academic.Delivery](t, staff.call(t, "PUT", path+"/assignments", body{"expectedVersion": d.Version, "teacherBindingId": m.grant}, nil, 200))
	}
	assign(first)
	add := func(m member, content string) string {
		t.Helper()
		return decodeB1[academic.Delivery](t, staff.call(t, "POST", "/academic/students/"+signed.StudentID+"/services", body{"leadId": lead.ID, "kind": "paper", "content": content, "target": "复核", "status": "fixture-open", "teacherBindingId": m.grant}, nil, 201)).ID
	}
	second, third := add(first, "初稿复核"), add(next, "最终审核")
	input := academic.TicketInput{StudentID: signed.StudentID, Content: "请跟进材料", Source: "学管", DeliveryIDs: []string{d.ID}}
	existing := decodeB1[academic.Ticket](t, staff.call(t, "POST", "/tickets", input, nil, 201))
	base := "/tickets/" + existing.ID
	desk := func(m member) academic.TicketDesk {
		t.Helper()
		return decodeB1[academic.TicketDesk](t, m.call(t, "GET", "/tickets", nil, nil, 200))
	}
	if v := desk(director); len(v.Tasks) != 3 || len(v.Items) != 1 || v.Items[0].ID != existing.ID || v.Items[0].ActorName != staff.Identifier || v.Items[0].Deadline != nil || v.Items[0].Mentions[0].TeacherName != first.Identifier {
		t.Fatal("department desk missing a valid task or another sender's ticket")
	}
	if v := desk(foreign); len(v.Tasks) != 0 || len(v.Items) != 0 {
		t.Fatal("cross-department task or ticket leak")
	}
	foreign.call(t, "POST", "/tickets", input, nil, 404)
	foreign.call(t, "GET", base, nil, nil, 404)
	foreign.call(t, "POST", base+"/close", nil, nil, 404)
	foreign.call(t, "POST", base+"/reminders", nil, idKey(nonce(t)), 404)
	for _, m := range []member{staff, first, student} {
		m.call(t, "GET", "/tickets", nil, nil, 403)
		m.call(t, "POST", base+"/reminders", nil, idKey(nonce(t)), 403)
	}
	student.call(t, "GET", base, nil, nil, 403)
	first.call(t, "POST", base+"/close", nil, nil, 403)
	director.call(t, "GET", "/academic/overview", nil, nil, 403)
	director.call(t, "PUT", path+"/assignments", body{"expectedVersion": d.Version, "teacherBindingId": next.grant}, nil, 403)
	wrong := input
	wrong.StudentID = lead.ID
	director.call(t, "POST", "/tickets", wrong, nil, 404)
	director.call(t, "POST", "/tickets", body{"studentId": signed.StudentID, "content": input.Content, "source": input.Source, "deliveryIds": input.DeliveryIDs, "teacherBindingId": next.grant}, nil, 422)
	deadline := "2031-03-05"
	input.Deadline = &deadline
	input.DeliveryIDs = []string{d.ID, second, third}
	own := decodeB1[academic.Ticket](t, director.call(t, "POST", "/tickets", input, nil, 201))
	multi := "/tickets/" + own.ID
	teacherView := decodeB1[academic.Ticket](t, next.call(t, "GET", multi, nil, nil, 200))
	if teacherView.Deadline == nil || *teacherView.Deadline != deadline || len(teacherView.Mentions) != 1 || teacherView.Mentions[0].DeliveryID != third || teacherView.Mentions[0].TeacherName != "" || teacherView.ActorName != "" {
		t.Fatal("teacher projection lost DDL or exposed other staff")
	}
	reminders := func(m member, id string) []string {
		t.Helper()
		var ids []string
		for _, n := range m.inbox(t, "").Items {
			if n.Kind == "edu.ticket.reminder" && n.ResourceID == id {
				ids = append(ids, n.ID)
			}
		}
		return ids
	}
	key := idKey(nonce(t))
	for range 2 {
		v := decodeB1[academic.Ticket](t, director.call(t, "POST", multi+"/reminders", nil, key, 201))
		if len(v.Reminders) != 1 || len(v.Reminders[0].TeacherNames) != 2 || v.Reminders[0].SenderName != director.Identifier {
			t.Fatal("reminder replay, missing receipt or duplicated teacher")
		}
	}
	if len(reminders(first, own.ID)) != 1 || len(reminders(next, own.ID)) != 1 {
		t.Fatal("incorrect teacher fanout")
	}
	director.call(t, "POST", base+"/reminders", nil, key, 409)
	eligibility(next, false)
	if len(desk(director).Tasks) != 2 || len(reminders(next, own.ID)) != 0 {
		t.Fatal("revoked teacher still visible or receiving hints")
	}
	director.call(t, "POST", "/tickets", input, nil, 404)
	v := decodeB1[academic.Ticket](t, director.call(t, "POST", multi+"/reminders", nil, idKey(nonce(t)), 201))
	if len(v.Reminders) != 2 || len(v.Reminders[1].TeacherNames) != 1 || v.Reminders[1].TeacherNames[0] != first.Identifier || len(reminders(first, own.ID)) != 2 {
		t.Fatal("reminder included a revoked teacher or omitted the active teacher")
	}
	eligibility(next, true)
	director.call(t, "POST", base+"/reminders", nil, idKey(nonce(t)), 201)
	notices := reminders(first, existing.ID)
	if len(notices) != 1 {
		t.Fatal("original teacher did not receive reminder")
	}
	assign(next)
	director.call(t, "POST", base+"/reminders", nil, idKey(nonce(t)), 409)
	first.call(t, "GET", base, nil, nil, 404)
	next.call(t, "GET", base, nil, nil, 404)
	assign(first)
	first.call(t, "GET", base, nil, nil, 404)
	first.call(t, "PUT", "/me/notifications/"+notices[0]+"/read", nil, nil, 404)
	director.call(t, "POST", base+"/reminders", nil, idKey(nonce(t)), 409)
	if len(reminders(first, existing.ID)) != 0 || len(reminders(next, existing.ID)) != 0 {
		t.Fatal("old reminder resurfaced on a new assignment")
	}
	closed := decodeB1[academic.Ticket](t, director.call(t, "POST", base+"/close", nil, nil, 200))
	if closed.ClosedAt == nil || closed.ClosedByName != director.Identifier || closed.ActorID != staff.UserID || len(closed.Reminders) != 1 {
		t.Fatal("closing another author's ticket lost its history")
	}
	director.call(t, "POST", multi+"/close", nil, nil, 200)
	director.call(t, "POST", multi+"/reminders", nil, idKey(nonce(t)), 409)
	if len(reminders(first, own.ID)) != 0 || len(reminders(next, own.ID)) != 0 {
		t.Fatal("closed ticket still has actionable reminders")
	}
	var count int
	must(t, db.QueryRow(ctx, `SELECT count(*) FROM inbox_notifications WHERE kind='edu.ticket.reminder' AND resource_id IN ($1,$2)`, own.ID, existing.ID).Scan(&count))
	if count != 4 || len(desk(director).Items) != 2 {
		t.Fatal("rejected operation produced a ticket or reminder")
	}
}
