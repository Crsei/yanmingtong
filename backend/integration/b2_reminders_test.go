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

func TestB2DeliveryReminders(t *testing.T) {
	if os.Getenv("B0_TEST_DATABASE_URL") == "" || os.Getenv("B0_BIN_DIR") == "" {
		t.Fatal("use the disposable integration harness")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "B2R" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, dept, "sales")
	staff := provision(t, g, dept, "academic")
	foreign := provision(t, g, dept+"X", "academic")
	first := provision(t, g, dept, "teacher")
	next := provision(t, g, dept, "teacher")
	advisor := next.addRole(t, g, dept, "advisor")
	var major string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, staff.dept).Scan(&major))
	lead := newLead(t, seller, "人工催办测试", "隔离交付", "", "")
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{Level: "本科", MajorID: major, ServiceStatus: "fixture-active"},
		DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "人工催办", Target: "初稿", Status: "fixture-open"}}},
	}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	publish(t, policyInput(seller.dept, "sales", "B2-reminder", "2022-01-01", "0.02"), true)
	seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201)
	_, err = db.Exec(ctx, `CALL edu_publish_policy($1,1,'isolated reminder fixture','UTC',1,false,ARRAY['fixture-open'],ARRAY['fixture-done'],1,'all',ARRAY[]::text[],'null')`, staff.dept)
	must(t, err)
	eligibility := func(m member, enabled bool) {
		t.Helper()
		_, err := db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,'paper',$2,'isolated reminder fixture')`, m.grant, enabled)
		must(t, err)
	}
	eligibility(first, true)
	eligibility(next, true)
	id := plan.DeliveryItems[0].ID
	path := "/academic/deliveries/" + id
	reminders := path + "/reminders"
	message := "/academic/delivery-reminders/"
	type body = map[string]any
	d := decodeB1[academic.Delivery](t, staff.call(t, "PATCH", path, body{"expectedVersion": 1, "kind": "paper"}, nil, 200))
	assign := func(m member) {
		t.Helper()
		d = decodeB1[academic.Delivery](t, staff.call(t, "PUT", path+"/assignments", body{"expectedVersion": d.Version, "teacherBindingId": m.grant}, nil, 200))
	}
	input := func(m member) academic.DeliveryReminderInput {
		return academic.DeliveryReminderInput{ExpectedVersion: d.Version, TeacherBindingID: m.grant, Body: "请补充第一次反馈"}
	}
	history := func() []academic.DeliveryReminder {
		t.Helper()
		return decodeB1[academic.DeliveryReminderHistory](t, staff.call(t, "GET", reminders, nil, nil, 200)).Items
	}
	if records := history(); records == nil || len(records) != 0 {
		t.Fatal("unassigned service should have an empty history")
	}
	staff.call(t, "POST", reminders, input(first), idKey(nonce(t)), 409)
	assign(first)
	staff.call(t, "POST", reminders, input(next), idKey(nonce(t)), 409)
	invalid := input(first)
	invalid.Body = " \n\t "
	staff.call(t, "POST", reminders, invalid, idKey(nonce(t)), 422)
	foreign.call(t, "POST", reminders, input(first), idKey(nonce(t)), 404)
	foreign.call(t, "GET", reminders, nil, nil, 404)
	for _, m := range []member{seller, first, next, advisor} {
		m.call(t, "POST", reminders, input(first), idKey(nonce(t)), 403)
		m.call(t, "GET", reminders, nil, nil, 403)
	}
	eligibility(first, false)
	staff.call(t, "POST", reminders, input(first), idKey(nonce(t)), 409)
	eligibility(first, true)

	// The client did not receive the first response. Replaying must return
	// the same receipt without writing another audit or River job.
	prior := input(first)
	key := idKey(nonce(t))
	send := func() academic.DeliveryReminder {
		t.Helper()
		return decodeB1[academic.DeliveryReminder](t, staff.call(t, "POST", reminders, prior, key, 201))
	}
	old := send()
	if old.ID == "" || old.DeliveryID != id || old.TeacherBindingID != first.grant || old.SenderBindingID != staff.grant || old.Body != prior.Body || old.DeliveryVersion != d.Version || old.CreatedAt.IsZero() || send() != old {
		t.Fatal("incorrect receipt or same-key replay")
	}
	changed := prior
	changed.Body = "另一份说明"
	staff.call(t, "POST", reminders, changed, key, 409)
	assign(next)
	staff.call(t, "POST", reminders, prior, idKey(nonce(t)), 409)
	staff.call(t, "POST", reminders, input(first), idKey(nonce(t)), 409)
	if send() != old {
		t.Fatal("could not recover a committed receipt after reassignment")
	}
	var audits, jobs int
	must(t, db.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_log WHERE action='edu.delivery.remind' AND object_id=$1 AND binding_id=$2),
		(SELECT count(*) FROM river_job WHERE args->>'resourceId'=$1 AND args->>'kind'='edu.delivery.reminder')`, old.ID, staff.grant).Scan(&audits, &jobs))
	if audits != 1 || jobs != 1 {
		t.Fatalf("expected one committed audit and job, got %d and %d", audits, jobs)
	}
	first.call(t, "GET", message+old.ID, nil, nil, 404)
	next.call(t, "GET", message+old.ID, nil, nil, 404)
	current := input(next)
	current.Body = "请复核附件"
	fresh := decodeB1[academic.DeliveryReminder](t, staff.call(t, "POST", reminders, current, idKey(nonce(t)), 201))
	if h := history(); len(h) != 2 || h[0] != fresh || h[1] != old {
		t.Fatal("history mixed, dropped, or duplicated reminder records")
	}
	launch(t, "worker", "notification worker started")
	var notification string
	eventually(t, "current teacher personal reminder", func() bool {
		for _, n := range next.inbox(t, "").Items {
			if n.Kind == "edu.delivery.reminder" && n.ResourceID == fresh.ID {
				notification = n.ID
				return true
			}
		}
		return false
	})
	eventually(t, "obsolete reminder job drained", func() bool {
		var done bool
		must(t, db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM river_job WHERE args->>'resourceId'=$1 AND state<>'completed')`, old.ID).Scan(&done))
		return done
	})
	var delivered bool
	must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM inbox_notifications WHERE resource_id=$1)`, old.ID).Scan(&delivered))
	if delivered {
		t.Fatal("obsolete assignment produced a queued hint")
	}
	if msg := decodeB1[academic.DeliveryReminderMessage](t, next.call(t, "GET", message+fresh.ID, nil, nil, 200)); msg.Body != current.Body || msg.DeliveryID != id {
		t.Fatal("recipient received the wrong instruction")
	}
	read := "/me/notifications/" + notification + "/read"
	advisor.call(t, "GET", message+fresh.ID, nil, nil, 403)
	advisor.call(t, "PUT", read, nil, nil, 404)
	first.call(t, "GET", message+fresh.ID, nil, nil, 404)
	for _, n := range advisor.inbox(t, "").Items {
		if n.ResourceID == fresh.ID {
			t.Fatal("same user's other binding saw a teacher message")
		}
	}
	assign(first)
	assign(next)
	next.call(t, "GET", message+fresh.ID, nil, nil, 404)
	next.call(t, "PUT", read, nil, nil, 404)
	for _, n := range next.inbox(t, "").Items {
		if n.ResourceID == fresh.ID {
			t.Fatal("renewed assignment exposed an earlier reminder")
		}
	}
	d = decodeB1[academic.Delivery](t, staff.call(t, "PATCH", path, body{"expectedVersion": d.Version, "status": "fixture-done"}, nil, 200))
	staff.call(t, "POST", reminders, input(next), idKey(nonce(t)), 409)
	if h := history(); len(h) != 2 {
		t.Fatal("completion changed retained history")
	}
}
