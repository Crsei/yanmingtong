//go:build integration

package integration_test

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"yanmingtong/backend/internal/students"
)

func TestB5PAdmissions(t *testing.T) {
	ctx := t.Context()
	db, e := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, e)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "X" + strings.ToUpper(nonce(t)[:10])
	seller := provision(t, g, dept, "sales")
	p1 := provision(t, g, dept, "student")
	p2 := provision(t, g, dept, "student")
	op := provision(t, g, dept, "academic")
	otherOp := provision(t, g, dept, "academic")
	editor := provision(t, g, dept, "editor")
	student := func(who member) string {
		sid := b5pID(t, db, `INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,'独立录取验收学生') RETURNING id`, seller.dept, seller.UserID)
		b5pBind(t, db, sid, who)
		return sid
	}
	sid := student(p1)
	student(p2)
	private := b5pID(t, db, `INSERT INTO pub_resources(kind) VALUES('summer_camp') RETURNING id`)
	p1.call(t, "POST", "/student/me/applications", students.ApplyInput{OpportunityID: private}, nil, 404)
	archive := "/students/" + sid + "/admissions/archive"
	reopen := "/students/" + sid + "/admissions/reopen"
	corrections := "/students/" + sid + "/admissions/corrections"
	decision := students.DecisionInput{ExpectedVersion: 0, Reason: "验收归档"}
	op.call(t, "POST", archive, decision, nil, 403)
	b5pGrant(t, db, sid, op, "archive")
	profile := "/students/" + sid + "/profile"
	b5pExec(t, db, `CALL stu_authorize_admission($1,$2,'correct','future test grant',now()+interval '1 day',now()+interval '2 days')`, sid, op.grant)
	b5pExec(t, db, `CALL stu_authorize_admission($1,$2,'reopen','expired test grant',now()-interval '2 days',now()-interval '1 day')`, sid, op.grant)
	hints := decodeB1[students.Profile](t, op.call(t, "GET", profile, nil, nil, 200))
	if len(hints.AdmissionActions) != 1 || hints.AdmissionActions[0] != "archive" {
		t.Fatal("archive grant not reflected in exact operator's profile")
	}
	for _, response := range [][]byte{
		otherOp.call(t, "GET", profile, nil, nil, 200).data,
		seller.call(t, "GET", profile, nil, nil, 200).data,
		p1.call(t, "GET", "/student/me/dashboard", nil, nil, 200).data,
	} {
		if strings.Contains(string(response), `"admissionActions"`) {
			t.Fatal("admissions grant leaked to another binding")
		}
	}
	director := provision(t, g, dept, "director")
	admissionsPath := "/students/" + sid + "/admissions"
	director.call(t, "GET", admissionsPath, nil, nil, 404)
	b5pGrant(t, db, sid, director, "reopen")
	director.call(t, "GET", admissionsPath, nil, nil, 200)
	if grants := decodeB1[students.Profile](t, director.call(t, "GET", profile, nil, nil, 200)).AdmissionActions; len(grants) != 1 || grants[0] != "reopen" {
		t.Fatal("director's admissions entry does not reflect current student grant")
	}
	b5pExec(t, db, `CALL stu_authorize_admission($1,$2,'reopen','test revocation',NULL,NULL)`, sid, director.grant)
	director.call(t, "GET", admissionsPath, nil, nil, 404)
	if strings.Contains(string(director.call(t, "GET", profile, nil, nil, 200).data), `"admissionActions"`) {
		t.Fatal("revoked director retained an admissions entry")
	}
	op.call(t, "POST", archive, decision, nil, 409)
	pub := b5cPublishedOpportunity(t, db, editor)
	in := students.ApplyInput{OpportunityID: pub}
	app := decodeB1[students.Application](t, p1.call(t, "POST", "/student/me/applications", in, nil, 201))
	p1.call(t, "POST", "/student/me/applications", in, nil, 409)
	step := "/student/me/applications/" + app.ID + "/transitions"
	p2.call(t, "POST", step, students.Transition{ExpectedVersion: 1, Stage: "interview", Note: "其他人"}, nil, 404)
	p1.call(t, "POST", step, students.Transition{ExpectedVersion: 1, Stage: "interviewed", Note: "跳过进面"}, nil, 409)
	school := "最终去向"
	result := students.OutcomeInput{Outcome: "admitted", Destination: &school, ApplicationID: &app.ID, Reason: "本人提供最终结果"}
	p1.call(t, "POST", "/student/me/outcome", result, nil, 409)
	p2.call(t, "POST", "/student/me/outcome", result, nil, 404)
	for i, s := range []string{"interview", "interviewed", "offered"} {
		v := decodeB1[students.Application](t, p1.call(t, "POST", step, students.Transition{ExpectedVersion: int64(i + 1), Stage: s, Note: "本人确认"}, nil, 200))
		if v.Stage != s || len(v.History) != i+2 || v.History[i+1].Stage != s {
			t.Fatal("transition history did not retain actual progression")
		}
	}
	outcome := decodeB1[students.Admission](t, p1.call(t, "POST", "/student/me/outcome", result, nil, 201))
	if outcome.Frozen || outcome.Destination != school {
		t.Fatal("outcome missing before archive")
	}
	decision.ExpectedVersion = outcome.Version
	otherOp.call(t, "POST", archive, decision, nil, 403)
	p1.call(t, "POST", archive, decision, nil, 403)
	frozen := decodeB1[students.Admission](t, op.call(t, "POST", archive, decision, nil, 200))
	if !frozen.Frozen {
		t.Fatal("archive failed to freeze result")
	}
	p1.call(t, "POST", "/student/me/applications", in, nil, 409)
	p1.call(t, "PUT", "/student/me/education", students.EducationInput{School: "修改", Grade: "2", Major: "设计"}, nil, 409)
	b5pGrant(t, db, sid, op, "correct")
	correct := students.CorrectInput{ExpectedVersion: frozen.Version, Outcome: "other", Reason: "复核更正"}
	op.call(t, "POST", corrections, correct, nil, 409)
	decision.ExpectedVersion = frozen.Version
	op.call(t, "POST", reopen, decision, nil, 403)
	b5pGrant(t, db, sid, op, "reopen")
	opened := decodeB1[students.Admission](t, op.call(t, "POST", reopen, decision, nil, 200))
	op.call(t, "POST", corrections, correct, nil, 409)
	correct.ExpectedVersion = opened.Version
	op.call(t, "POST", corrections, correct, nil, 200)
	view := decodeB1[students.Results](t, op.call(t, "GET", "/students/"+sid+"/admissions", nil, nil, 200))
	if len(view.Applications) != 1 || view.Applications[0].OpportunityID != pub || view.Admission == nil || view.Admission.Outcome != "other" || len(view.History) != 4 || view.History[1].Action != "archive" || view.History[1].BindingID != op.grant || view.History[1].Destination != school || view.History[1].ApprovalRef == nil || view.History[2].Action != "reopen" || view.History[3].Version != 4 {
		t.Fatal("archive/correction history lost immutable decisions")
	}
	own := p1.call(t, "GET", "/student/me/admissions", nil, nil, 200)
	if strings.Contains(string(own.data), op.grant) || strings.Contains(string(own.data), "approvalRef") {
		t.Fatal("operator approval details exposed to student")
	}
	other := decodeB1[students.OwnResults](t, p2.call(t, "GET", "/student/me/admissions", nil, nil, 200))
	if len(other.Applications) > 0 || other.Admission != nil {
		t.Fatal("cross-student admissions visible")
	}
}
