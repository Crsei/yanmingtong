//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/identity"
)

func TestB0DepartmentWorkspace(t *testing.T) {
	const directory = "/system/workspace"
	type fields = map[string]string
	type view struct {
		BindingID, DepartmentID, CSRFToken, PreviewAdminBindingID, PreviewStudentID string
		SystemAdmin, DepartmentAdmin, SystemPreview, DepartmentPreview, RoleOnly    bool
		CanSwitchIdentity, MustChangePassword                                       bool
	}
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	g := endpoint(t)
	director := provision(t, g, "LOCAL", "director")
	other := provision(t, g, "AWAY", "director")
	sales := provision(t, g, "LOCAL", "sales")
	teacher := provision(t, g, "LOCAL", "teacher")
	finance := provision(t, g, "LOCAL", "finance")
	outside := provision(t, g, "AWAY", "sales")
	seedPilot(t, db, sales, teacher, 1, 1)
	var student, foreign, delivery string
	must(t, db.QueryRow(ctx, `SELECT student_id,delivery_id FROM edu_lesson_facts`).Scan(&student, &delivery))
	must(t, db.QueryRow(ctx, `INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,'外部学生') RETURNING id`, outside.dept, outside.UserID).Scan(&foreign))
	me := func(b *browser) view {
		t.Helper()
		v := decodeB1[view](t, b.call(t, "GET", "/me", nil, nil, 200))
		b.csrf = v.CSRFToken
		return v
	}
	current := func(b *browser) identity.Session {
		t.Helper()
		for _, cookie := range b.Jar.Cookies(b.request(t, "GET", "/me", nil, nil).URL) {
			if cookie.Name == "__Host-ymt_session" {
				s, err := auth.Authenticate(ctx, cookie.Value)
				must(t, err)
				return s
			}
		}
		t.Fatal("missing login token")
		return identity.Session{}
	}
	denied := func(err error) {
		t.Helper()
		var problem *core.Problem
		if !errors.As(err, &problem) || (problem.Status != 401 && problem.Status != 403) {
			t.Fatalf("expected authorization failure, got %v", err)
		}
	}
	authorize := func(s identity.Session) error {
		t.Helper()
		tx, err := db.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		return auth.AuthorizeSystem(ctx, tx, s)
	}
	b := director.browser
	local := current(b)
	must(t, authorize(local))
	for _, change := range []func(*identity.Session){
		func(s *identity.Session) { s.SystemAdmin = true },
		func(s *identity.Session) { s.DepartmentAdmin, s.SystemAdmin = false, true },
		func(s *identity.Session) { s.Actor.DepartmentID = other.dept },
		func(s *identity.Session) { s.Actor = current(other.browser).Actor },
		func(s *identity.Session) { s.Token = current(teacher.browser).Token },
		func(s *identity.Session) { s.MustChangePassword = true },
		func(s *identity.Session) { s.DepartmentPreview = true },
		func(s *identity.Session) { s.RoleOnly = true },
		func(s *identity.Session) { s.SystemOwner = s.Actor },
	} {
		forged := local
		change(&forged)
		denied(authorize(forged))
	}

	t.Run("lesson evidence and attendance", func(t *testing.T) {
		peer := provision(t, g, "LOCAL", "director")
		image, data := studyImage(t, other.dept, "lesson_evidence", foreign)
		b.call(t, "POST", "/uploads", image, idKey(nonce(t)), 404)
		image["departmentId"] = director.dept
		b.call(t, "POST", "/uploads", image, idKey(nonce(t)), 404)
		objects, _, err := bootstrap.Services(pool)
		must(t, err)
		fileCtx := files.WithSystemAuthorization(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return auth.AuthorizeSystem(ctx, tx, local)
		})
		tx, err := db.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		_, _, err = objects.PrepareImport(fileCtx, tx, local.Actor, other.dept, "lesson_evidence", foreign, "away.png", data)
		var problem *core.Problem
		if !errors.As(err, &problem) || problem.Status != 404 {
			t.Fatalf("cross-department attachment import: %v", err)
		}
		_, _, err = objects.PrepareImport(fileCtx, tx, local.Actor, director.dept, "lesson_evidence", student, "local.png", data)
		must(t, err)
		must(t, tx.Rollback(ctx))

		photo := studyPhoto(t, b, director.dept, "lesson_evidence", student)
		access := "/files/" + photo + "/access"
		if !bytes.Equal(b.call(t, "GET", access, nil, nil, 200).data, data) {
			t.Fatal("wrong local evidence bytes")
		}
		peer.call(t, "GET", access, nil, nil, 404) // unsubmitted upload
		other.call(t, "POST", "/uploads/"+photo+"/complete", nil, nil, 404)
		var lesson string
		must(t, db.QueryRow(ctx, `WITH progress AS (
		 INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress)
		 VALUES($1,$2,95,'补证','论文') RETURNING id,delivery_id,teacher_id
		), pending AS (
		 INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,minutes,units,category,progress_id,proof_url,entry_binding_id,entry_category,entry_fee)
		 SELECT delivery_id,$3,teacher_id,'2026-11-04',45,0.75,'paper',id,'https://example.invalid/proof',$4,'论文',150 FROM progress RETURNING id
		) INSERT INTO edu_lesson_imports(department_id,reference,digest,lesson_id)
		 SELECT $5,id::text,sha256(uuid_send(id)),id FROM pending RETURNING lesson_id`, delivery, teacher.UserID, student, peer.grant, director.dept).Scan(&lesson))
		b.call(t, "POST", "/system/admin/lessonAttendance", map[string]fields{"data": {"lessonId": lesson, "attendanceFileId": photo}}, nil, 204)
		peer.call(t, "GET", access, nil, nil, 200)
		other.call(t, "GET", access, nil, nil, 404)
		var correct bool
		must(t, db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM edu_lesson_attendance_supplements WHERE lesson_id=$1 AND binding_id=$2 AND file_id=$3)
		 AND EXISTS (SELECT FROM audit_log WHERE object_id=$1::uuid::text AND action='system.lessonAttendance' AND binding_id=$2 AND actor_id=$4 AND operator_name=$5)
		 AND NOT EXISTS (SELECT FROM fin_claims WHERE source_id=$1)`, lesson, director.grant, photo, director.UserID, director.Identifier).Scan(&correct))
		if !correct {
			t.Fatal("supplement lost attribution or bypassed finance prerequisites")
		}
	})

	alternate := director.addRole(t, g, "AWAY", "advisor")
	if v := me(b); !v.DepartmentAdmin || !v.CanSwitchIdentity || v.SystemAdmin || v.DepartmentPreview {
		t.Fatal("director must keep the staff switcher without becoming a global administrator")
	}
	b.call(t, "POST", "/sessions/switch", fields{"bindingId": other.grant}, nil, 403)
	b.call(t, "POST", "/sessions/switch", fields{"bindingId": alternate.grant}, nil, 204)
	denied(authorize(local))
	if v := me(b); v.DepartmentAdmin || v.SystemAdmin || v.DepartmentID != other.dept {
		t.Fatal("management followed the account instead of its active binding")
	}
	b.call(t, "GET", directory, nil, nil, 403)
	b.call(t, "POST", "/sessions/switch", fields{"bindingId": director.grant}, nil, 204)
	if !me(b).DepartmentAdmin {
		t.Fatal("return to a real director binding did not restore its own scope")
	}
	list := func() {
		t.Helper()
		res := b.call(t, "GET", directory, nil, nil, 200)
		depts := decodeB1[[]identity.SystemDepartment](t, res)
		if len(depts) != 1 || depts[0].DepartmentID != director.dept || !bytes.Contains(res.data, []byte(student)) || bytes.Contains(res.data, []byte(foreign)) {
			t.Fatal("directory disclosed or omitted a department")
		}
	}
	list()
	away := fields{"departmentId": other.dept, "role": "teacher"}
	for _, target := range []fields{away,
		{"departmentId": other.dept, "role": "sales", "bindingId": outside.grant},
		{"departmentId": director.dept, "role": "sales", "bindingId": outside.grant},
		{"departmentId": other.dept, "role": "student", "studentId": foreign},
		{"departmentId": director.dept, "role": "student", "studentId": foreign},
	} {
		b.call(t, "POST", directory, target, nil, 403)
	}
	b.call(t, "POST", directory, fields{"departmentId": director.dept, "role": "student", "studentId": student}, nil, 204)
	if v := me(b); !v.DepartmentPreview || !v.SystemPreview || v.SystemAdmin || v.DepartmentAdmin || v.PreviewStudentID != student || v.PreviewAdminBindingID != director.grant {
		t.Fatal("incorrect department roster preview")
	}
	list()
	b.call(t, "GET", "/student/me/dashboard", nil, nil, 200)
	b.call(t, "POST", directory, away, nil, 403)
	b.call(t, "GET", "/system/overview", nil, nil, 403)
	b.call(t, "POST", "/system/imports", nil, nil, 403)
	b.call(t, "POST", "/sessions/switch", fields{"bindingId": alternate.grant}, nil, 403)
	b.call(t, "POST", "/uploads", fields{}, nil, 403)

	_, err = db.Exec(ctx, `INSERT INTO fin_read_access(binding_id,department_id,enabled,revision) VALUES($1,$2,true,1)`, finance.grant, other.dept)
	must(t, err)
	const shared = "/finance/shared-departments"
	if !bytes.Contains(finance.call(t, "GET", shared, nil, nil, 200).data, []byte(other.dept)) {
		t.Fatal("missing explicit finance grant")
	}
	personal, scoped := uuid.NewString(), uuid.NewString()
	_, err = db.Exec(ctx, `INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
	 VALUES ($1,NULL,'account','file.ready',$2),($1,$3,'binding','finance.intake',$4)`, finance.UserID, personal, finance.grant, scoped)
	must(t, err)
	if !bytes.Contains(finance.call(t, "GET", "/me/notifications", nil, nil, 200).data, []byte(personal)) {
		t.Fatal("ordinary login lost account notices")
	}
	b.call(t, "POST", directory, fields{"departmentId": director.dept, "role": "finance", "bindingId": finance.grant}, nil, 204)
	me(b)
	b.call(t, "GET", "/finance/contract-intakes", nil, nil, 200)
	b.call(t, "GET", shared, nil, nil, 403)
	b.call(t, "GET", shared+"/"+other.dept+"/students", nil, nil, 403)
	b.call(t, "GET", shared+"/"+other.dept+"/lessons?studentId="+foreign, nil, nil, 403)
	b.call(t, "GET", "/me/dividend-access", nil, nil, 403)
	notices := b.call(t, "GET", "/me/notifications", nil, nil, 200).data
	if bytes.Contains(notices, []byte(personal)) || !bytes.Contains(notices, []byte(scoped)) {
		t.Fatal("department preview must only project binding-specific notices")
	}
	preview := current(b)
	denied(authorize(preview))
	preview.DepartmentPreview = false
	_, err = auth.SystemDepartments(ctx, preview)
	denied(err)
	b.call(t, "DELETE", directory, nil, nil, 204)
	if v := me(b); !v.DepartmentAdmin || v.BindingID != director.grant || v.SystemAdmin || v.SystemPreview || v.DepartmentPreview {
		t.Fatal("leaving a department preview restored a different scope")
	}
	b.call(t, "POST", directory, fields{"departmentId": director.dept, "role": "director"}, nil, 204)
	if v := me(b); !v.RoleOnly || !v.DepartmentPreview || v.DepartmentAdmin {
		t.Fatal("role preview gained management")
	}
	preview = current(b)
	_, err = db.Exec(ctx, `UPDATE sessions SET system_department_id=$1 WHERE system_preview_owner_id=$2`, other.dept, director.grant)
	must(t, err)
	tx, err := db.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	denied(core.CheckActive(preview.PreviewContext(ctx), tx, preview.Actor))
	must(t, tx.Rollback(ctx))
	b.call(t, "GET", "/me", nil, nil, 401)
	b.call(t, "DELETE", directory, nil, nil, 401)

	demo := provision(t, g, "LOCAL", "guest")
	_, err = db.Exec(ctx, `INSERT INTO preview_grants(admin_binding_id,target_binding_id) VALUES($1,$2)`, demo.grant, director.grant)
	must(t, err)
	b.login(t, director.account, director.password, director.grant)
	if me(b).DepartmentAdmin {
		t.Fatal("a demo target acquired administration by logging in directly")
	}
	b.call(t, "GET", directory, nil, nil, 403)
	_, err = db.Exec(ctx, `DELETE FROM preview_grants WHERE admin_binding_id=$1`, demo.grant)
	must(t, err)
	b.call(t, "GET", directory, nil, nil, 403) // removing a demo grant must not elevate an existing cookie
	login := decodeB1[view](t, b.call(t, "POST", "/sessions", fields{"identifier": director.Identifier, "password": director.password, "bindingId": director.grant}, nil, 200))
	if !login.DepartmentAdmin || login.SystemAdmin {
		t.Fatal("direct login did not project the department appointment")
	}
	local = current(b)
	_, err = db.Exec(ctx, `UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, director.grant)
	must(t, err)
	denied(authorize(local))
	b.call(t, "GET", directory, nil, nil, 401)
	temporary := nonce(t)
	accountCmd(t, temporary+"\n", "reset", "--identifier", other.Identifier)
	other.login(t, other.account, temporary, other.grant)
	if v := me(other.browser); !v.MustChangePassword || v.SystemAdmin || v.DepartmentAdmin {
		t.Fatal("temporary login received management privileges")
	}
	other.call(t, "GET", directory, nil, nil, 403)
}
