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

func TestB2BulkDeliveries(t *testing.T) {
	if os.Getenv("B0_TEST_DATABASE_URL") == "" || os.Getenv("B0_BIN_DIR") == "" {
		t.Fatal("use the disposable integration harness")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "B2B" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, dept, "sales")
	staff := provision(t, g, dept, "academic")
	foreign := provision(t, g, dept+"X", "academic")
	paper := provision(t, g, dept, "teacher")
	both := provision(t, g, dept, "teacher")
	var major string
	must(t, db.QueryRow(ctx, `SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'`, staff.dept).Scan(&major))
	lead := newLead(t, seller, "批量交付学生", "隔离交付", "", "")
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{Level: "本科", MajorID: major, ServiceStatus: "fixture-active"},
		DeliveryItems: []acquisition.Delivery{
			{Deliverable: acquisition.Deliverable{Content: "论文反馈", Target: "初稿", Status: "fixture-open"}},
			{Deliverable: acquisition.Deliverable{Content: "作品集", Target: "排版", Status: "fixture-open"}},
		},
	}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	publish(t, policyInput(seller.dept, "sales", "B2-bulk", "2022-01-01", "0.02"), true)
	seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201)
	_, err = db.Exec(ctx, `CALL edu_publish_policy($1,1,'isolated bulk fixture','UTC',1,false,ARRAY['fixture-open'],ARRAY['fixture-done'],1,'all',ARRAY[]::text[],'null')`, staff.dept)
	must(t, err)
	qualify := func(m member, kind string, enabled bool) {
		t.Helper()
		_, err := db.Exec(ctx, `CALL edu_set_teacher_eligibility($1,$2,$3,'isolated bulk fixture')`, m.grant, kind, enabled)
		must(t, err)
	}
	qualify(paper, "paper", true)
	qualify(both, "paper", true)
	qualify(both, "portfolio", true)
	const root = "/academic/deliveries/"
	const options = root + "bulk-assignment-options"
	const assign = root + "bulk-assignments"
	const adjust = root + "bulk-deadlines"
	type body = map[string]any
	one, two := plan.DeliveryItems[0].ID, plan.DeliveryItems[1].ID
	staff.call(t, "PATCH", root+one, body{"expectedVersion": 1, "kind": "paper", "notes": "保留原备注"}, nil, 200)
	staff.call(t, "PATCH", root+two, body{"expectedVersion": 1, "kind": "portfolio", "deadline": "2098-02-02"}, nil, 200)
	staff.call(t, "PUT", root+one+"/assignments", body{"expectedVersion": 2, "teacherBindingId": paper.grant}, nil, 200)
	read := func(id string) academic.Delivery {
		t.Helper()
		return decodeB1[academic.Delivery](t, staff.call(t, "GET", root+id, nil, nil, 200))
	}
	items := []academic.BulkTarget{{ID: one, ExpectedVersion: 3}, {ID: two, ExpectedVersion: 2}}
	selection := academic.BulkSelection{Items: items}
	assignment := academic.BulkAssignment{Items: items, TeacherBindingID: both.grant, Reason: "跨类别联合指导"}
	deadline := academic.BulkDeadline{Items: items, Deadline: "2098-02-02", Reason: "统一交付时间"}
	commands := []struct {
		path string
		data any
	}{{options, selection}, {assign, assignment}, {adjust, deadline}}
	for _, cmd := range commands {
		paper.call(t, "POST", cmd.path, cmd.data, nil, 403)
		foreign.call(t, "POST", cmd.path, cmd.data, nil, 404)
	}
	staff.call(t, "POST", assign, assignment, map[string]string{"X-CSRF-Token": ""}, 403)
	staff.call(t, "POST", assign, body{"items": items, "teacherBindingId": both.grant, "reason": "　 \t"}, nil, 422)
	staff.call(t, "POST", adjust, body{"items": items, "deadline": "2098-02-29", "reason": "错误日期"}, nil, 422)
	staff.call(t, "POST", adjust, body{"items": []academic.BulkTarget{items[0], {ID: strings.ToUpper(one), ExpectedVersion: 3}}, "deadline": "2098-03-01", "reason": "重复"}, nil, 422)
	choices := decodeB1[academic.BulkTeachers](t, staff.call(t, "POST", options, selection, nil, 200))
	if len(choices.Items) != 1 || choices.Items[0].TeacherBindingID != both.grant || choices.Items[0].Name != both.Identifier {
		t.Fatal("must include a qualified teacher without prior tasks and exclude one qualified only for the first task")
	}
	qualify(both, "portfolio", false)
	choices = decodeB1[academic.BulkTeachers](t, staff.call(t, "POST", options, selection, nil, 200))
	if choices.Items == nil || len(choices.Items) != 0 {
		t.Fatal("no common qualification should return an empty list")
	}
	staff.call(t, "POST", assign, assignment, nil, 404)
	qualify(both, "portfolio", true)
	items[1].ExpectedVersion--
	for _, cmd := range commands {
		problem := decodeB1[struct{ Code, Message string }](t, staff.call(t, "POST", cmd.path, cmd.data, nil, 409))
		if problem.Code != "version_conflict" || !strings.Contains(problem.Message, "第 2 项") {
			t.Fatal("conflict must identify the reviewed row, not its lock order")
		}
	}
	items[1].ExpectedVersion++
	first, second := read(one), read(two)
	if first.Version != 3 || first.Deadline != nil || first.TeacherBindingID == nil || *first.TeacherBindingID != paper.grant || second.Version != 2 || second.TeacherBindingID != nil {
		t.Fatal("failure on the second task partially applied the batch")
	}
	result := decodeB1[academic.BulkResult](t, staff.call(t, "POST", assign, assignment, nil, 200))
	if result.Updated != 2 || result.Unchanged != 0 {
		t.Fatal("both teacher assignments must change")
	}
	paper.call(t, "GET", root+one, nil, nil, 404)
	for i, item := range items {
		d := decodeB1[academic.Delivery](t, both.call(t, "GET", root+item.ID, nil, nil, 200))
		if d.Version != item.ExpectedVersion+1 || d.TeacherBindingID == nil || *d.TeacherBindingID != both.grant {
			t.Fatal("new teacher must receive exactly the reviewed tasks")
		}
		items[i].ExpectedVersion = d.Version
	}
	result = decodeB1[academic.BulkResult](t, staff.call(t, "POST", assign, assignment, nil, 200))
	if result.Updated != 0 || result.Unchanged != 2 {
		t.Fatal("same teacher should not create duplicate revisions")
	}
	result = decodeB1[academic.BulkResult](t, staff.call(t, "POST", adjust, deadline, nil, 200))
	first, second = read(one), read(two)
	if result.Updated != 1 || result.Unchanged != 1 || first.Notes != "保留原备注" || first.Version != 5 || first.Deadline == nil || *first.Deadline != deadline.Deadline || second.Version != 3 {
		t.Fatal("deadline change overwrote notes or touched an unchanged task")
	}
	var audits, jobs, dates int
	must(t, db.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM audit_log WHERE binding_id=$1 AND action='edu.delivery.assign' AND reason=$2 AND ((object_id=$3 AND version=4) OR (object_id=$4 AND version=3))),
 (SELECT count(*) FROM river_job WHERE args->>'kind'='edu.teacher.assigned' AND args->>'bindingId'=$5 AND args->>'resourceId' IN ($3,$4)),
 (SELECT count(*) FROM audit_log WHERE binding_id=$1 AND action='edu.delivery.update' AND reason=$6 AND object_id=$3 AND version=5)`,
		staff.grant, assignment.Reason, one, two, both.grant, deadline.Reason).Scan(&audits, &jobs, &dates))
	if audits != 2 || jobs != 2 || dates != 1 {
		t.Fatalf("unexpected per-change side effects: assignment audits %d, jobs %d, deadline audits %d", audits, jobs, dates)
	}
	items[0].ExpectedVersion = first.Version
	deadline.Deadline = "2098-03-01"
	reverse := academic.BulkDeadline{Items: []academic.BulkTarget{items[1], items[0]}, Deadline: "2098-04-01", Reason: "反序并发"}
	b4Race(t, staff, adjust, deadline, reverse, 200)
	first, second = read(one), read(two)
	if first.Version != 6 || second.Version != 4 || first.Deadline == nil || second.Deadline == nil || *first.Deadline != *second.Deadline || (*first.Deadline != deadline.Deadline && *first.Deadline != reverse.Deadline) {
		t.Fatal("concurrent reviewers must not split a batch between two deadlines")
	}
}
