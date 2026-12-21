//go:build integration

package integration_test

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/teaching"
)

func TestB3AdvisingRights(t *testing.T) {
	type fields = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	boot, err := auth.IssueBootstrap(ctx)
	must(t, err)
	first, password := nonce(t), nonce(t)
	owner := account{Identifier: "ADVISING-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: boot, Identifier: owner.Identifier, Name: "学管授权管理员", Department: "ADMIN", DepartmentName: "管理部", Password: first}))
	must(t, db.QueryRow(ctx, `SELECT user_id FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	admin := newBrowser(t, g)
	admin.login(t, owner, first, "")
	admin.call(t, "POST", "/me/password", fields{"oldPassword": first, "newPassword": password}, nil, 204)
	admin.login(t, owner, password, "")
	command := func(action string, data fields, status int) {
		t.Helper()
		admin.call(t, "POST", "/system/admin/"+action, fields{"reason": "核实学管授权单", "data": data}, nil, status)
	}
	advisor := provision(t, g, "ADVISE", "advisor")
	colleague := provision(t, g, "ADVISE", "advisor")
	teacher := provision(t, g, "ADVISE", "teacher")
	unqualified := provision(t, g, "ADVISE", "teacher")
	crossMajor := provision(t, g, "ADVISE", "teacher")
	foreign := provision(t, g, "OUTSIDE", "teacher")
	sales := provision(t, g, "ADVISE", "sales")
	exec := func(q string, args ...any) { t.Helper(); _, e := db.Exec(ctx, q, args...); must(t, e) }
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		must(t, db.QueryRow(ctx, q, args...).Scan(&n))
		return n
	}
	exec(`INSERT INTO majors(department_id,code,name) VALUES($1,'OTHER','其他专业')`, advisor.dept)
	exec(`UPDATE role_bindings SET major_id=(SELECT id FROM majors WHERE department_id=$2 AND code='OTHER') WHERE id=$1`, crossMajor.grant, advisor.dept)
	for _, binding := range []string{teacher.grant, crossMajor.grant, foreign.grant} {
		exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'approved subject')`, binding)
	}
	exec(`CALL edu_publish_policy($1,1,'weekly approved','UTC',2,false,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null')`, advisor.dept)
	type person struct {
		ID       string
		Version  int64
		Bindings []struct {
			ID, Role      string
			AdvisorAccess []struct {
				Capability string
				Revision   int64
				Enabled    bool
			}
		}
	}
	personOf := func(m member) person {
		t.Helper()
		p := decodeB1[[]person](t, admin.call(t, "GET", "/system/admin/people?q="+m.Identifier, nil, nil, 200))
		if len(p) != 1 {
			t.Fatal("employee not found")
		}
		return p[0]
	}
	access := func(m member) administration.AdvisingAccess {
		t.Helper()
		return decodeB1[administration.AdvisingAccess](t, m.call(t, "GET", "/advising/entry-options", nil, nil, 200))
	}
	set := func(m member, capability string, enabled bool, revision int64, status int) {
		t.Helper()
		p := personOf(m)
		command("advisorAccess", fields{"id": p.ID, "version": p.Version, "binding": m.grant, "capability": capability, "enabled": enabled, "revision": revision}, status)
	}
	enrollment := fields{"name": "本人新生", "code": "ADV-001", "major": "STUDY", "targetSchool": "原目标", "classType": "原班型", "reason": "核对入学申请"}
	initial := access(advisor)
	if initial.CanRegister || initial.CanAssign || len(initial.Majors) != 1 || initial.Majors[0].Code != "STUDY" {
		t.Fatal("rights must default closed and majors must be binding scoped")
	}
	advisor.call(t, "POST", "/advising/enrollments", enrollment, nil, 403)
	set(advisor, "register", true, 0, 204)
	set(advisor, "register", true, 0, 409)
	if a := access(advisor); !a.CanRegister || a.CanAssign {
		t.Fatal("entry capabilities must be independent")
	}
	outsideEnrollment := fields{"name": "越专业新生", "major": "OTHER", "reason": "核对入学申请"}
	advisor.call(t, "POST", "/advising/enrollments", outsideEnrollment, nil, 404)
	advisor.call(t, "POST", "/advising/enrollments", fields{"name": "不能省略指定专业", "reason": "核对入学申请"}, nil, 404)
	forged := fields{"name": "代他人建档", "major": "STUDY", "reason": "核对入学申请", "advisorId": colleague.grant}
	advisor.call(t, "POST", "/advising/enrollments", forged, nil, 422)
	advisor.call(t, "POST", "/advising/enrollments", enrollment, map[string]string{"X-CSRF-Token": ""}, 403)
	advisor.call(t, "POST", "/advising/enrollments", enrollment, nil, 204)
	advisor.call(t, "POST", "/advising/enrollments", enrollment, nil, 409)
	advisor.call(t, "GET", "/system/admin/entryStaff?department=OUTSIDE", nil, nil, 403)
	sales.call(t, "POST", "/advising/enrollments", enrollment, nil, 403)
	admin.call(t, "POST", "/advising/enrollments", enrollment, nil, 403)
	var student, plan string
	must(t, db.QueryRow(ctx, `SELECT s.id::text,p.lead_id::text FROM acq_students s JOIN edu_plans p ON p.student_id=s.id WHERE s.student_number='ADV-001'`).Scan(&student, &plan))
	if count(`SELECT count(*) FROM edu_plans WHERE lead_id=$1 AND advisor_binding_id=$2 AND version=1`, plan, advisor.grant) != 1 || count(`SELECT count(*) FROM acq_contracts WHERE student_id=$1`, student) != 0 || count(`SELECT count(*) FROM acq_academic_intakes WHERE direct_student_id=$1`, student) != 1 {
		t.Fatal("native enrollment must reuse direct academic handoff without sales artifacts")
	}
	if count(`SELECT count(*) FROM audit_log WHERE action='advising.student.create' AND object_id=$1 AND actor_id=$2 AND binding_id=$3 AND role='advisor'`, student, advisor.UserID, advisor.grant) != 1 {
		t.Fatal("enrollment audit must identify the employee, not a system actor")
	}
	path := "/advising/plans/" + plan
	profile := decodeB1[administration.AdvisingProfile](t, advisor.call(t, "GET", path+"/profile", nil, nil, 200))
	if profile.CanAssign || len(profile.Teachers) != 0 {
		t.Fatal("teacher directory must not open without assignment authorization")
	}
	assignment := fields{"teacherId": teacher.grant, "kind": "paper", "content": "论文指导", "target": "完成初稿", "reason": "核对授课安排"}
	advisor.call(t, "POST", path+"/assignments", assignment, nil, 403)
	set(advisor, "assign", true, 0, 204)
	profile = decodeB1[administration.AdvisingProfile](t, advisor.call(t, "GET", path+"/profile", nil, nil, 200))
	if !profile.CanAssign || len(profile.Teachers) != 1 || profile.Teachers[0].ID != teacher.grant {
		t.Fatal("teacher directory leaked a different department, major or unqualified teacher")
	}
	for _, binding := range []string{foreign.grant, crossMajor.grant, unqualified.grant} {
		assignment["teacherId"] = binding
		advisor.call(t, "POST", path+"/assignments", assignment, nil, 422)
	}
	assignment["teacherId"] = teacher.grant
	colleague.call(t, "GET", path+"/profile", nil, nil, 404)
	set(colleague, "assign", true, 0, 204)
	colleague.call(t, "POST", path+"/assignments", assignment, nil, 404)
	advisor.call(t, "POST", path+"/assignments", assignment, nil, 204)
	advisor.call(t, "POST", path+"/assignments", assignment, nil, 409)
	// The student's other plan is visible within the major, but still belongs to
	// another exact advisor binding and cannot be edited or reassigned.
	lead := newLead(t, sales, "另一份规划", "", "", "")
	exec(`INSERT INTO edu_plans(lead_id,student_id,department_id,level,target_school,destination,entry_date,cohort,class_type,major_id,advisor_binding_id,service_status)
 SELECT $1,student_id,department_id,level,'其他计划目标',destination,entry_date,cohort,class_type,major_id,$3,service_status FROM edu_plans WHERE lead_id=$2`, lead.ID, plan, colleague.grant)
	otherPath := "/advising/plans/" + lead.ID
	edit := fields{"version": 1, "level": "硕士", "targetSchool": "新目标院校", "destination": "设计", "entryDate": "2026-09-01", "cohort": "2027届", "classType": "提高班", "reason": "核对本人负责规划"}
	advisor.call(t, "PUT", otherPath+"/profile", edit, nil, 404)
	advisor.call(t, "POST", otherPath+"/assignments", assignment, nil, 404)
	sensitive := fields{"version": 1, "level": "硕士", "targetSchool": "新目标院校", "destination": "设计", "entryDate": "", "cohort": "2027届", "classType": "提高班", "reason": "核对本人负责规划", "advisorId": advisor.grant}
	advisor.call(t, "PUT", path+"/profile", sensitive, nil, 422)
	advisor.call(t, "PUT", path+"/profile", edit, nil, 204)
	advisor.call(t, "PUT", path+"/profile", edit, nil, 409)
	if count(`SELECT count(*) FROM edu_plans WHERE lead_id=$1 AND version=2 AND target_school='新目标院校' AND advisor_binding_id=$2`, plan, advisor.grant) != 1 || count(`SELECT count(*) FROM edu_plans WHERE lead_id=$1 AND version=1 AND target_school='其他计划目标' AND advisor_binding_id=$2`, lead.ID, colleague.grant) != 1 || count(`SELECT count(*) FROM acq_plans WHERE lead_id=$1 AND target_school='原目标'`, plan) != 1 || count(`SELECT count(*) FROM edu_revisions WHERE resource='plan' AND id=$1`, plan) != 2 {
		t.Fatal("profile update must preserve originals, versions, other plans and assignment")
	}
	set(advisor, "register", false, 1, 204)
	set(advisor, "assign", false, 1, 204)
	if a := access(advisor); a.CanRegister || a.CanAssign {
		t.Fatal("revocation must immediately close both capabilities")
	}
	advisor.call(t, "POST", "/advising/enrollments", fields{"name": "撤权后新生", "major": "STUDY", "reason": "核对入学申请"}, nil, 403)
	assignment["content"] = "另一项授课任务"
	advisor.call(t, "POST", path+"/assignments", assignment, nil, 403)
	profile = decodeB1[administration.AdvisingProfile](t, advisor.call(t, "GET", path+"/profile", nil, nil, 200))
	if profile.CanAssign || len(profile.Teachers) != 0 {
		t.Fatal("revocation must withdraw teacher choices")
	}
	edit["version"] = 2
	edit["classType"] = "完善班型"
	advisor.call(t, "PUT", path+"/profile", edit, nil, 204)
	weekly := teaching.WeeklyInput{OccurredOn: "2026-12-21", ContactResult: "已联系", Output: "初稿", Feedback: "确认", TeacherProgress: "正常", Issue: "无", RiskLevel: "none"}
	advisor.call(t, "POST", "/students/"+student+"/weekly-follow-ups", weekly, nil, 201)
	roster := decodeB1[teaching.Roster](t, advisor.call(t, "GET", "/advising/students", nil, nil, 200))
	var own, readonly bool
	for _, p := range roster.Items {
		if p.LeadID == plan {
			own = p.AssignedToMe && len(p.FollowUps) == 1
		}
		if p.LeadID == lead.ID {
			readonly = !p.AssignedToMe
		}
	}
	if !own || !readonly {
		t.Fatal("revocation must preserve weekly follow-up and same-major readonly separation")
	}
	// Administrators may correct outside their own department, with both plan
	// version and original student identity protecting cross-plan concurrency.
	adminEdit := fields{"studentId": student, "planId": plan, "version": 3, "name": "更正姓名", "code": "ADV-002", "originalName": "本人新生", "originalCode": "ADV-001", "level": "硕士", "targetSchool": "管理核准目标", "destination": "设计", "entryDate": "", "cohort": "2027届", "classType": "完善班型"}
	command("studentProfile", adminEdit, 204)
	crossPlan := fields{"studentId": student, "planId": lead.ID, "version": 1, "name": "陈旧姓名", "code": "ADV-003", "originalName": "本人新生", "originalCode": "ADV-001", "level": "", "targetSchool": "不得写入", "destination": "", "entryDate": "", "cohort": "", "classType": ""}
	command("studentProfile", crossPlan, 409)
	if count(`SELECT count(*) FROM edu_student_profile_events WHERE student_id=$1 AND previous_name='本人新生' AND previous_code='ADV-001' AND name='更正姓名' AND code='ADV-002'`, student) != 1 || count(`SELECT count(*) FROM audit_log WHERE action='system.studentProfile' AND object_id=$1 AND actor_id=$2`, plan, owner.UserID) != 1 {
		t.Fatal("system profile correction must keep immutable identity history and authenticated audit")
	}
	// A new employment grant for the same employee must not inherit old rights.
	set(advisor, "register", true, 2, 204)
	p := personOf(advisor)
	command("revoke", fields{"id": p.ID, "version": p.Version, "binding": advisor.grant}, 204)
	command("grant", fields{"id": p.ID, "version": p.Version, "department": "ADVISE", "role": "advisor", "major": "STUDY"}, 204)
	p = personOf(advisor)
	var replacement string
	for _, b := range p.Bindings {
		if b.ID != advisor.grant && b.Role == "advisor" {
			replacement = b.ID
		}
	}
	if replacement == "" {
		t.Fatal("replacement binding missing")
	}
	next := newBrowser(t, g)
	next.login(t, advisor.account, advisor.password, replacement)
	nextAccess := decodeB1[administration.AdvisingAccess](t, next.call(t, "GET", "/advising/entry-options", nil, nil, 200))
	if nextAccess.CanRegister || nextAccess.CanAssign {
		t.Fatal("authorization cannot follow an employee to a replacement binding")
	}
	next.call(t, "GET", path+"/profile", nil, nil, 404)
	// New-account rights are configured in the same provisioning transaction.
	command("create", fields{"name": "获授权新学管", "identifier": "NEW-ADVISOR", "password": nonce(t), "department": "ADVISE", "role": "advisor", "major": "STUDY", "advisorAccess": []string{"register", "assign"}}, 204)
	created := decodeB1[[]person](t, admin.call(t, "GET", "/system/admin/people?q=NEW-ADVISOR", nil, nil, 200))
	if len(created) != 1 || len(created[0].Bindings) != 1 || len(created[0].Bindings[0].AdvisorAccess) != 2 {
		t.Fatal("new-account authorizations did not commit with their exact binding")
	}
	command("create", fields{"name": "错误岗位", "identifier": "INVALID-ADVISOR", "password": nonce(t), "department": "ADVISE", "role": "teacher", "advisorAccess": []string{"register"}}, 422)
	if count(`SELECT count(*) FROM login_identifiers WHERE normalized='INVALID-ADVISOR'`) != 0 {
		t.Fatal("invalid capability must roll back account creation")
	}
}
