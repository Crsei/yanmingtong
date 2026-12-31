package administration

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Keep the original department even after a transfer. Removing a teacher
// appointment must never silently delegate authority to another department.
const firstTeachingDepartment = `(SELECT t.department_id FROM role_bindings t
 WHERE t.user_id=p.id AND t.role='teacher' ORDER BY t.valid_from,t.id LIMIT 1)`

// Local teaching rights never confer control of the shared login. Preserve
// the independent restrictions on administrators, reviewers and global grants.
const localTeachingAccess = departmentStaffGuard + `
 AND EXISTS(SELECT FROM edu_active_bindings t WHERE t.user_id=p.id AND t.role='teacher'
            AND t.department_id=scope.department_id)`

const canGrantTeaching = `(scope.department_id IS NULL OR
 ((` + localTeachingAccess + `) AND scope.department_id=` + firstTeachingDepartment + `))
 AND EXISTS(SELECT FROM edu_entry_bindings t WHERE t.user_id=p.id AND t.role='teacher')`

type teachingAction int

const (
	grantTeaching teachingAction = iota
	revokeTeaching
	qualifyTeaching
	teacherPayee
)

func checkTeacherAction(ctx context.Context, tx pgx.Tx, actor core.Actor, user, binding string, action teachingAction) error {
	// Serialize with grants, changes of qualifications and revocations. Read
	// the full set again after waiting for concurrent changes to commit.
	if err := requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM users p WHERE p.id=$1
 AND EXISTS(SELECT FROM role_bindings b WHERE b.user_id=p.id AND b.department_id=$2)
 FOR UPDATE`, user, actor.DepartmentID)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM role_bindings WHERE user_id=$1 ORDER BY id FOR UPDATE`, user); err != nil {
		return err
	}
	const scope = ` FROM users p CROSS JOIN (SELECT $2::uuid department_id,$3::uuid actor_id) scope WHERE p.id=$1`
	args := []any{user, actor.DepartmentID, actor.UserID}
	var allowed string
	switch action {
	case grantTeaching:
		allowed = canGrantTeaching
	case teacherPayee:
		allowed = localTeachingAccess
	case qualifyTeaching, revokeTeaching:
		if binding == "" {
			return outsideDepartment()
		}
		args = append(args, binding)
		// For ordinary, single-department accounts keep the existing
		// revocation path for other roles, including suspended appointments.
		allowed = `EXISTS(SELECT FROM edu_active_bindings t WHERE t.id=$4 AND t.user_id=p.id AND t.role='teacher'
 AND (` + localTeachingAccess + `) AND (t.department_id=scope.department_id`
		if action == revokeTeaching {
			allowed += ` OR scope.department_id=` + firstTeachingDepartment
		}
		allowed += `))`
		if action == revokeTeaching {
			allowed += ` OR ((` + manageableAccount + `) AND EXISTS(SELECT FROM role_bindings t
 WHERE t.id=$4 AND t.user_id=p.id AND t.department_id=scope.department_id))`
		}
	default:
		return outsideDepartment()
	}
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT `+allowed+scope, args...))
}

// Only the authorizing teacher's destinations are exposed. Never reuse the
// units query here: it contains staff, head counts and other local settings.
func teachingDepartments(ctx context.Context, tx pgx.Tx, scope departmentFilter, user string) ([]json.RawMessage, error) {
	if !registrationID(user) {
		return nil, rejected("请选择课任老师。")
	}
	var home string
	err := tx.QueryRow(ctx, `SELECT `+firstTeachingDepartment+`::text FROM users p CROSS JOIN
 (SELECT nullif($2,'')::uuid department_id,nullif($3,'')::uuid actor_id) scope
 WHERE p.id=$1 AND (`+canGrantTeaching+`)`, user, scope.id, scope.actor).Scan(&home)
	if err == pgx.ErrNoRows {
		return nil, outsideDepartment()
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT json_build_object('code',d.code,'name',d.name,
 'majors',ARRAY(SELECT json_build_object('code',m.code,'name',m.name) FROM majors m WHERE m.department_id=d.id ORDER BY m.code),
 'current',ARRAY(SELECT json_build_object('id',b.id,'major',m.name,'until',b.valid_until)
   FROM edu_active_bindings b LEFT JOIN majors m ON m.id=b.major_id
   WHERE b.department_id=d.id AND b.role='teacher' AND b.user_id=$1 ORDER BY b.valid_from,b.id))
 FROM departments d WHERE d.id<>$2 ORDER BY d.code`, user, home)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

// Deliberately exclude role, job title, account fields and non-teacher
// capabilities. Reuse the normal binding, eligibility and audit transaction.
type crossTeachingInput struct {
	target
	Department, Major string
	Qualifications    []string
	Until             *time.Time
}

func (s *Service) crossTeach(ctx context.Context, tx pgx.Tx, in crossTeachingInput, reason string) error {
	if !unitCode.MatchString(in.Department) || len(in.Qualifications) == 0 {
		return rejected("请选择授课部门和至少一项授课资格。")
	}
	if err := in.lock(ctx, tx, "crossTeach"); err != nil {
		return err
	}
	var home, occupied bool
	err := tx.QueryRow(ctx, `SELECT d.id=`+firstTeachingDepartment+`,
 EXISTS(SELECT FROM role_bindings t WHERE t.user_id=p.id AND t.department_id=d.id AND t.role='teacher'
 AND (t.valid_until IS NULL OR t.valid_until>statement_timestamp()))
 FROM users p CROSS JOIN departments d WHERE p.id=$1 AND d.code=$2
 AND EXISTS(SELECT FROM edu_entry_bindings t WHERE t.user_id=p.id AND t.role='teacher')`, in.ID, in.Department).Scan(&home, &occupied)
	if err != nil {
		return err
	}
	if home {
		return rejected("请选择首个授课部门以外的部门。")
	}
	if occupied {
		return core.Fail(409, "duplicate", "该部门已有在岗或待生效的课任老师岗位，请核对已有授权。")
	}
	return s.addPosition(ctx, tx, grantInput{target: in.target, position: position{
		Role: "teacher", Department: in.Department, Major: in.Major, Qualifications: in.Qualifications, Until: in.Until,
	}}, reason)
}
