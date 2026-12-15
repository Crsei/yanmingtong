//go:build integration

package integration_test

import (
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
)

func TestB4ReportPeriods(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	code := "RP" + strings.ToUpper(nonce(t)[:8])
	seller := provision(t, g, code, "sales")
	acad := provision(t, g, code, "academic")
	advisor := provision(t, g, code, "advisor")
	nextAdvisor := provision(t, g, code, "advisor")
	first := provision(t, g, code, "teacher")
	next := provision(t, g, code, "teacher")
	fin := provision(t, g, code, "finance")
	dir := provision(t, g, code, "director")
	foreign := provision(t, g, code+"X", "director")
	exec := func(sql string, args ...any) {
		t.Helper()
		_, e := db.Exec(ctx, sql, args...)
		must(t, e)
	}
	one := func(sql string, args ...any) string {
		t.Helper()
		var id string
		must(t, db.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	major := one(`SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, seller.dept)
	publish(t, policyInput(seller.dept, "sales", "report-history", "2022-01-01", "0.01"), true)
	lead := newLead(t, seller, "report period student", "history", "", "")
	plan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version,
		ServiceProfile:  acquisition.ServiceProfile{MajorID: major, AdvisorID: advisor.UserID, ClassType: "original", Cohort: "2022", ServiceStatus: "active"},
		DeliveryItems:   []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "signed task", Target: "result", Status: "open"}}},
	}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, seller, lead.ID)
	original.finish(t, seller)
	signed := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201))
	task := plan.DeliveryItems[0].ID

	// Explicit immutable historical fixtures, never edits to an existing revision.
	// A -> B -> A within December, then B in January. Today is not the business date.
	for _, h := range []struct {
		version int
		binding string
		at      string
		ddl     string
	}{
		{2, first.grant, "2022-12-01T00:00:00+08:00", "2023-06-01"},
		{3, next.grant, "2022-12-10T00:00:00+08:00", "2023-06-01"},
		{4, first.grant, "2022-12-31T23:00:00+08:00", "2022-12-31"},
		{5, next.grant, "2023-01-02T00:00:00+08:00", "2099-01-01"},
	} {
		exec(`INSERT INTO edu_revisions(resource,id,version,snapshot,created_at) SELECT 'service',id,$2,to_jsonb(s)||jsonb_build_object('version',$2::bigint,'kind','paper','teacher_binding_id',$3::uuid,'deadline',$4::date),$5::timestamptz FROM edu_services s WHERE id=$1`, task, h.version, h.binding, h.ddl, h.at)
	}
	exec(`UPDATE edu_services SET version=6,kind='paper',teacher_binding_id=$2,deadline='2022-12-31' WHERE id=$1`, task, first.grant)
	for _, teacher := range []member{first, next} {
		exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'isolated report period')`, teacher.grant)
		exec(`INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','isolated report period')`, teacher.dept, teacher.UserID)
	}
	exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month) VALUES($1,'lesson','paper','engineering','period-1','isolated report period','2022-01-01','2024-01-01','CNY',60,60,2,'half_up',true,true)`, seller.dept)
	financeFile := b4File(t, fin)
	for _, l := range []struct {
		teacher member
		day     string
		start   string
		end     string
		minutes int
	}{
		{first, "2022-12-05", "2022-12-05T10:00:00+08:00", "2022-12-05T10:30:00+08:00", 30},
		{next, "2022-12-15", "2022-12-15T10:00:00+08:00", "2022-12-15T11:00:00+08:00", 60},
		{first, "2022-12-31", "2022-12-31T20:00:00+08:00", "2022-12-31T21:30:00+08:00", 90},
	} {
		progress := one(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress,created_at) VALUES($1,$2,40,'recorded progress','active','2022-12-31T23:30:00+08:00') RETURNING id`, task, l.teacher.UserID)
		lesson := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,$4,$5,$6,$7::int,$7::int/60.0,'paper',$8,'https://example.invalid/report-period') RETURNING id`, task, signed.StudentID, l.teacher.UserID, l.day, l.start, l.end, l.minutes, progress)
		claim := decodeB1[finance.Claim](t, l.teacher.call(t, "POST", "/teaching/me/claims", finance.ClaimInput{Kind: "lesson", SourceID: lesson, EvidenceID: b4File(t, l.teacher), Description: "historical actual lesson"}, nil, 201))
		path := "/finance/claims/" + claim.ID
		l.teacher.call(t, "POST", path+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
		fin.call(t, "POST", path+"/reviews", finance.ReviewInput{Revision: 1, Decision: "verify", Amount: claim.Amount, EvidenceID: financeFile}, nil, 200)
	}
	for _, p := range []struct {
		teacher member
		first   string
		later   string
	}{
		{first, "30", "90"},
		{next, "60", ""},
	} {
		settlement := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", finance.SettlementInput{Month: "2022-12", PayeeID: p.teacher.UserID, Currency: "CNY", Direction: "out"}, nil, 201))
		path := "/finance/settlements/" + settlement.ID + "/payments"
		fin.call(t, "POST", path, finance.PaymentInput{Key: nonce(t), Amount: p.first, PaidOn: "2022-12-31", EvidenceID: b4File(t, fin)}, nil, 201)
		if p.later != "" {
			fin.call(t, "POST", path, finance.PaymentInput{Key: nonce(t), Amount: p.later, PaidOn: "2023-01-05", EvidenceID: b4File(t, fin)}, nil, 201)
		}
	}
	fin.call(t, "POST", "/finance/contracts/"+signed.ContractID+"/receipts", finance.ReceiptInput{Key: nonce(t), ReceivedOn: "2022-12-31", DueOn: "2023-02-01", Amount: "150.25", AccountType: "public", Company: "isolated custody", EvidenceID: b4File(t, fin)}, nil, 201)

	// Financial facts remain reportable even though today's first approved
	// education policy cannot authorize a historical quality calculation.
	exec(`CALL edu_publish_policy($1,1,'current-only fixture','Asia/Shanghai',1,true,ARRAY['open'],ARRAY['done'],1,'service_status',ARRAY['active'],'null')`, seller.dept)
	missing := dir.call(t, "GET", "/management/service-quality?month=2022-11", nil, nil, 409)
	if !strings.Contains(string(missing.data), "无法计算服务质量") {
		t.Fatal("missing historical policy was not explained")
	}
	performance := func(m member, query string) finance.Performance {
		t.Helper()
		return decodeB1[finance.Performance](t, m.call(t, "GET", "/management/performance?"+query, nil, nil, 200))
	}
	quality := func(m member, query string) finance.Quality {
		t.Helper()
		return decodeB1[finance.Quality](t, m.call(t, "GET", "/management/service-quality?"+query, nil, nil, 200))
	}
	if p := performance(dir, "month=2022-12&teacherId="+first.UserID); len(p.Currencies) != 1 {
		t.Fatal("missing historical education policy discarded actual finance facts")
	} else {
		b4Amount(t, p.Currencies[0].Accrued, "120")
		b4Amount(t, p.Currencies[0].Paid, "30")
	}
	// Only this synthetic department receives an explicitly dated old policy.
	exec(`INSERT INTO edu_policies(department_id,version,approval,timezone,near_days,overdue_on_ddl,open_statuses,completed_statuses,week_start_iso,denominator,due_service_statuses,zero_sample,published_at) VALUES($1,2,'explicit historical fixture','Asia/Shanghai',1,true,ARRAY['open'],ARRAY['done'],1,'service_status',ARRAY['active'],'null','2022-12-01T00:00:00+08:00')`, seller.dept)
	filters := url.Values{"departmentId": {seller.dept}, "majorId": {major}, "advisorId": {advisor.UserID}, "teacherId": {first.UserID}, "classType": {"original"}, "cohort": {"2022"}}
	var beforePerformance []finance.Performance
	var beforeQuality []finance.Quality
	for _, period := range []string{"month=2022-12", "year=2022"} {
		q := period + "&" + filters.Encode()
		p, s := performance(dir, q), quality(dir, q)
		if p.Students != 1 || len(p.Currencies) != 1 || len(p.Entries) != 2 || s.Students != 1 || s.LessonMinutes != 120 || s.OverdueTasks != 1 || s.RiskStudents != 1 || s.FollowupEligible != 1 {
			t.Fatalf("historical teacher A cohort: %+v / %+v", p, s)
		}
		b4Amount(t, p.Currencies[0].Accrued, "120")
		b4Amount(t, p.Currencies[0].Paid, "30")
		b4Amount(t, p.Currencies[0].Received, "150.25")
		b4Amount(t, s.AverageProgress, "40")
		beforePerformance = append(beforePerformance, p)
		beforeQuality = append(beforeQuality, s)
		if b := quality(dir, period+"&teacherId="+next.UserID); b.LessonMinutes != 60 || b.OverdueTasks != 0 {
			t.Fatalf("teacher B inherited A work or end-period task: %+v", b)
		}
		if b := performance(dir, period+"&teacherId="+next.UserID); len(b.Currencies) != 1 {
			t.Fatal("teacher B actual finance missing")
		} else {
			b4Amount(t, b.Currencies[0].Accrued, "60")
			b4Amount(t, b.Currencies[0].Paid, "60")
		}
	}

	// Today's actual API changes must not replace the immutable period-end state.
	path := "/academic/deliveries/" + task
	assigned := decodeB1[academic.Delivery](t, acad.call(t, "PUT", path+"/assignments", map[string]any{"expectedVersion": 6, "teacherBindingId": next.grant}, nil, 200))
	acad.call(t, "PATCH", path, map[string]any{"expectedVersion": assigned.Version, "status": "done", "deadline": "2099-01-01"}, nil, 200)
	acad.call(t, "PATCH", "/academic/students/"+signed.StudentID+"/plan", map[string]any{"expectedVersion": 1, "leadId": lead.ID, "classType": "changed", "cohort": "changed", "advisorBindingId": nextAdvisor.grant, "serviceStatus": "paused"}, nil, 200)
	acad.call(t, "POST", "/academic/students/"+signed.StudentID+"/services", map[string]any{"leadId": lead.ID, "kind": "paper", "content": "new after period", "target": "new result", "deadline": "2020-01-01", "status": "open", "teacherBindingId": next.grant}, nil, 201)
	exec(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,100,'completed after period','done')`, task, next.UserID)
	exec(`CALL edu_publish_policy($1,3,'later changed calendar','Pacific/Honolulu',0,false,ARRAY['open'],ARRAY['done'],7,'all',ARRAY[]::text[],'zero')`, seller.dept)
	exec(`CALL edu_set_teacher_eligibility($1,'paper',false,'ended after historical work')`, first.grant)
	exec(`UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, first.grant)
	for i, period := range []string{"month=2022-12", "year=2022"} {
		q := period + "&" + filters.Encode()
		if p, s := performance(dir, q), quality(dir, q); !reflect.DeepEqual(p, beforePerformance[i]) || !reflect.DeepEqual(s, beforeQuality[i]) {
			t.Fatalf("today rewrote %s: %+v / %+v", period, p, s)
		}
		if p := performance(foreign, q); p.Students != 0 || len(p.Currencies) != 0 || len(p.Entries) != 0 {
			t.Fatal("historical facts crossed department")
		}
	}
	if q := quality(dir, "teacherId="+first.UserID); q.LessonMinutes != 120 || q.OverdueTasks != 0 {
		t.Fatalf("unbounded report lost A facts or assigned current B tasks to A: %+v", q)
	}
	if p := performance(dir, "teacherId="+first.UserID); len(p.Currencies) != 1 {
		t.Fatal("unbounded report lost former teacher's costs")
	} else {
		b4Amount(t, p.Currencies[0].Accrued, "120")
		b4Amount(t, p.Currencies[0].Paid, "120")
	}
	if q := quality(dir, "teacherId="+next.UserID); q.LessonMinutes != 60 || q.OverdueTasks != 1 {
		t.Fatalf("current B tasks and actual lessons conflated: %+v", q)
	}
	for _, period := range []string{"month=2023-01", "year=2023"} {
		q := period + "&teacherId=" + first.UserID
		if p := performance(dir, q); p.Students != 1 || len(p.Currencies) != 1 || len(p.Entries) != 0 {
			t.Fatalf("period-before-source cash missing: %+v", p)
		} else {
			b4Amount(t, p.Currencies[0].Accrued, "0")
			b4Amount(t, p.Currencies[0].Paid, "90")
		}
		if s := quality(dir, q); s.LessonMinutes != 0 || s.OverdueTasks != 0 {
			t.Fatalf("cash cohort incorrectly added earlier lessons or tasks: %+v", s)
		}
	}
	if p := performance(dir, "month=2023-02&teacherId="+first.UserID); p.Students != 0 || len(p.Currencies) != 0 {
		t.Fatalf("old lesson alone included teacher in unrelated future month: %+v", p)
	}
	for _, dim := range []string{"departmentId=" + foreign.dept, "teacherId=" + foreign.UserID, "advisorId=" + nextAdvisor.UserID, "majorId=" + foreign.dept, "classType=changed", "cohort=changed"} {
		if p := performance(dir, "month=2022-12&"+dim); p.Students != 0 || len(p.Currencies) != 0 {
			t.Fatalf("historical dimension was ignored: %s", dim)
		}
	}
	// No historical policy at all for the foreign department is not a zero report.
	foreign.call(t, "GET", "/management/service-quality?year=2022", nil, nil, 409)
	exec(`INSERT INTO edu_policies(department_id,version,approval,timezone,near_days,overdue_on_ddl,open_statuses,completed_statuses,week_start_iso,denominator,due_service_statuses,zero_sample,published_at) VALUES($1,1,'isolated foreign fixture','Asia/Shanghai',1,true,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null','2022-01-01T00:00:00Z')`, foreign.dept)
	if s := quality(foreign, "year=2022&departmentId="+seller.dept); s.Students != 0 || s.OverdueTasks != 0 || s.RiskStudents != 0 || s.LessonMinutes != 0 {
		t.Fatalf("historical quality crossed department: %+v", s)
	}

	// A separate signed cohort has no tasks: only the explicit weekly level can
	// create risk. Misleading nonempty prose is not itself a risk signal.
	riskLead := newLead(t, seller, "risk-only period student", "history", "", "")
	riskPlan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+riskLead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: riskLead.Version,
		ServiceProfile:  acquisition.ServiceProfile{Cohort: "risk-only", ServiceStatus: "active"},
		DeliveryItems:   []acquisition.Delivery{},
	}, nil, 200))
	riskLead.Version = riskPlan.Version
	riskOriginal := startOriginal(t, seller, riskLead.ID)
	riskOriginal.finish(t, seller)
	riskStudent := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(riskLead.ID), signCommand(riskLead, riskOriginal.ID), idKey(nonce(t)), 201))
	for i, level := range []string{"none", "low", "medium", "high", "unrated"} {
		exec(`INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk,risk_level) VALUES($1,$2,'2022-12-27'::date+$3::int,'2022-12-26',2,'contacted','','','','','not a classification',$4)`, riskStudent.StudentID, advisor.UserID, i, level)
		s := quality(dir, "month=2022-12&cohort=risk-only")
		want := 1
		if level == "none" {
			want = 0
		}
		if s.Students != 1 || s.RiskStudents != want || s.OverdueTasks != 0 || s.FollowedStudents != 1 {
			t.Fatalf("weekly level %s: %+v", level, s)
		}
	}
	exec(`INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk,risk_level) VALUES($1,$2,'2023-01-01','2022-12-26',2,'later contact','','','','','','none')`, riskStudent.StudentID, advisor.UserID)
	if s := quality(dir, "year=2022&cohort=risk-only"); s.RiskStudents != 1 {
		t.Fatal("later follow-up cleared historical risk")
	}

	// The same student and teacher can have another contract. Student membership
	// alone must not pull its lesson claim or payment into the original plan.
	otherLead := newLead(t, seller, "another contract for the same student", "history", "", "")
	otherPlan := decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", "/sales/leads/"+otherLead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: otherLead.Version,
		ServiceProfile:  acquisition.ServiceProfile{MajorID: major, AdvisorID: advisor.UserID, ClassType: "other-contract", Cohort: "other-contract", ServiceStatus: "active"},
		DeliveryItems:   []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "another signed task", Target: "another result", Status: "open"}}},
	}, nil, 200))
	otherLead.Version = otherPlan.Version
	otherOriginal := startOriginal(t, seller, otherLead.ID)
	otherOriginal.finish(t, seller)
	match := signCommand(otherLead, otherOriginal.ID)
	match.StudentChoice, match.StudentID = "existing", signed.StudentID
	match.MatchReason = "explicit isolated same-student contract"
	otherSigned := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(otherLead.ID), match, idKey(nonce(t)), 201))
	if otherSigned.StudentID != signed.StudentID {
		t.Fatal("same-student fixture did not attach the second contract")
	}
	otherTask := otherPlan.DeliveryItems[0].ID
	otherProgress := one(`INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,20,'other plan progress','active') RETURNING id`, otherTask, next.UserID)
	otherLesson := one(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,'2022-12-15','2022-12-15T10:00:00+08:00','2022-12-15T11:00:00+08:00',60,1,'paper',$4,'https://example.invalid/another-plan') RETURNING id`, otherTask, signed.StudentID, next.UserID, otherProgress)
	otherClaim := decodeB1[finance.Claim](t, next.call(t, "POST", "/teaching/me/claims", finance.ClaimInput{Kind: "lesson", SourceID: otherLesson, EvidenceID: b4File(t, next), Description: "other contract lesson"}, nil, 201))
	otherClaimPath := "/finance/claims/" + otherClaim.ID
	next.call(t, "POST", otherClaimPath+"/submit", finance.RevisionInput{Revision: 1}, nil, 200)
	fin.call(t, "POST", otherClaimPath+"/reviews", finance.ReviewInput{Revision: 1, Decision: "verify", Amount: otherClaim.Amount, EvidenceID: financeFile}, nil, 200)
	otherSettlement := decodeB1[finance.Settlement](t, fin.call(t, "POST", "/finance/settlements", finance.SettlementInput{Month: "2022-12", PayeeID: next.UserID, Currency: "CNY", Direction: "out"}, nil, 201))
	fin.call(t, "POST", "/finance/settlements/"+otherSettlement.ID+"/payments", finance.PaymentInput{Key: nonce(t), Amount: "60", PaidOn: "2022-12-31", EvidenceID: b4File(t, fin)}, nil, 201)
	for _, period := range []string{"month=2022-12", "year=2022"} {
		for _, planFilter := range []string{"classType=original&cohort=2022", "classType=other-contract&cohort=other-contract"} {
			q := period + "&teacherId=" + next.UserID + "&majorId=" + major + "&advisorId=" + advisor.UserID + "&" + planFilter
			p, s := performance(dir, q), quality(dir, q)
			if len(p.Entries) != 1 || len(p.Currencies) != 1 || s.LessonMinutes != 60 {
				t.Fatalf("same student crossed plans: %s / %+v / %+v", q, p, s)
			}
			b4Amount(t, p.Currencies[0].Accrued, "60")
			b4Amount(t, p.Currencies[0].Paid, "60")
		}
	}
	if p := performance(dir, "teacherId="+next.UserID+"&classType=changed"); len(p.Currencies) != 1 || len(p.Entries) != 1 {
		t.Fatal("unbounded report mixed same-student plans")
	} else {
		b4Amount(t, p.Currencies[0].Accrued, "60")
		b4Amount(t, p.Currencies[0].Paid, "60")
	}
}
