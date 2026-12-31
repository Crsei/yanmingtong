package administration

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

func outsideDepartment() error {
	return core.Fail(403, "forbidden", "当前岗位无权管理此账号、部门或业务记录。")
}

// The local desk and system administrator have no department restriction.
// An omitted read filter defaults to the authenticated director's department;
// writes must instead name it explicitly or resolve an owned record by ID.
type departmentFilter struct {
	code, id, actor string
}

func readDepartment(ctx context.Context, tx pgx.Tx, session identity.Session, code string) (departmentFilter, error) {
	filter := departmentFilter{code: code}
	if !session.DepartmentAdmin {
		return filter, nil
	}
	filter.id, filter.actor = session.Actor.DepartmentID, session.Actor.UserID
	err := tx.QueryRow(ctx, `SELECT code FROM departments WHERE id=$1 AND ($2='' OR code=$2) FOR KEY SHARE`, filter.id, code).Scan(&filter.code)
	if errors.Is(err, pgx.ErrNoRows) {
		return filter, outsideDepartment()
	}
	return filter, err
}

func requireDepartmentRow(row pgx.Row) error {
	var allowed bool
	err := row.Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !allowed {
		return outsideDepartment()
	}
	return err
}

func checkDepartment(ctx context.Context, tx pgx.Tx, session identity.Session, code string) error {
	if !session.DepartmentAdmin {
		return nil
	}
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM departments WHERE id=$1 AND code=$2 FOR KEY SHARE`, session.Actor.DepartmentID, code))
}

// A local appointment can be assigned work even when the employee holds a
// second job elsewhere. This is deliberately not authority over the account.
func checkDepartmentBinding(ctx context.Context, tx pgx.Tx, session identity.Session, binding string) error {
	if !session.DepartmentAdmin {
		return nil
	}
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM edu_entry_bindings WHERE id=$1 AND department_id=$2 FOR SHARE`, binding, session.Actor.DepartmentID))
}

func checkDepartmentPosition(ctx context.Context, tx pgx.Tx, session identity.Session, pos position) error {
	if session.DepartmentAdmin {
		switch pos.Role {
		case "academic", "sales", "blogger", "advisor", "teacher", "editor":
		default:
			// Never create a second administrator or independent reviewer
			// whose initial password is known to the current operator.
			return outsideDepartment()
		}
	}
	return checkDepartment(ctx, tx, session, pos.Department)
}

// Keep the directory's read-only flag and the mutation check identical. Even
// an alternate or planned job shares a password. Do not let the director take
// control of independent reviewers, protected identities or a global grant.
const departmentStaffGuard = `p.id<>scope.actor_id
 AND EXISTS(SELECT FROM role_bindings r WHERE r.user_id=p.id AND r.department_id=scope.department_id
  AND (r.valid_until IS NULL OR r.valid_until>statement_timestamp()))
 AND NOT EXISTS(SELECT FROM role_bindings r WHERE r.user_id=p.id AND
  (r.role IN ('guest','student')
   OR (r.role IN ('finance','director') AND (r.valid_until IS NULL OR r.valid_until>statement_timestamp()))
   OR EXISTS(SELECT FROM system_administrators a WHERE a.binding_id=r.id)
   OR EXISTS(SELECT FROM acq_contract_import_access a WHERE a.binding_id=r.id AND a.enabled
             AND (r.valid_until IS NULL OR r.valid_until>statement_timestamp()))
   OR EXISTS(SELECT FROM preview_grants g WHERE r.id IN (g.admin_binding_id,g.target_binding_id))))
 AND NOT EXISTS(SELECT FROM edu_student_accounts e WHERE e.user_id=p.id)
 AND NOT EXISTS(SELECT FROM fin_dividend_grants g WHERE g.user_id=p.id AND g.department_id IS DISTINCT FROM scope.department_id)`

const manageableAccount = departmentStaffGuard + `
 AND NOT EXISTS(SELECT FROM role_bindings r WHERE r.user_id=p.id AND r.department_id<>scope.department_id)`

func checkDepartmentAccount(ctx context.Context, tx pgx.Tx, actor core.Actor, user, binding string) error {
	// Take the same user lock as Grant before reading the full appointment
	// set in a fresh statement. A concurrent grant must not be missed after
	// waiting for the lock, even when it did not change the user version.
	// Grant records such as preview_grants refer to appointments rather
	// than the user. Lock every local appointment against concurrent grants.
	if err := requireDepartmentRow(tx.QueryRow(ctx, `SELECT bool_or($3='' OR id=nullif($3,'')::uuid) IS TRUE FROM (
 SELECT b.id FROM users u JOIN role_bindings b ON b.user_id=u.id
 WHERE u.id=$1 AND b.department_id=$2 ORDER BY b.id FOR UPDATE OF u,b
 ) locked`, user, actor.DepartmentID, binding)); err != nil {
		return err
	}
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT `+manageableAccount+` FROM users p
 CROSS JOIN (SELECT $2::uuid department_id,$3::uuid actor_id) scope WHERE p.id=$1`, user, actor.DepartmentID, actor.UserID))
}

func checkDepartmentPlan(ctx context.Context, tx pgx.Tx, actor core.Actor, student, plan string) error {
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM edu_plans p JOIN acq_students s ON s.id=p.student_id AND s.department_id=p.department_id
 WHERE p.student_id=$1 AND p.lead_id=$2 AND p.department_id=$3 FOR UPDATE OF p,s`, student, plan, actor.DepartmentID))
}

// This allowlist runs on the exact decoded command that will be applied in
// the same transaction. New operations and company-wide grants fail closed.
func checkDepartmentCommand(ctx context.Context, tx pgx.Tx, session identity.Session, input any) error {
	a := session.Actor
	switch in := input.(type) {
	case *deliveryTemplateInput:
		return checkDepartment(ctx, tx, session, in.Department)
	case *deliveryPriceInput:
		return checkDepartment(ctx, tx, session, in.Department)
	case *deliveryBudgetInput:
		return checkDepartment(ctx, tx, session, in.Department)
	case *headsInput:
		return checkDepartment(ctx, tx, session, in.Department)
	case *unitInput:
		if in.Parent != "" {
			return checkDepartment(ctx, tx, session, in.Parent)
		}
		if in.OldName == "" {
			return outsideDepartment()
		}
		return checkDepartment(ctx, tx, session, in.Code)
	case *newAccount:
		return checkDepartmentPosition(ctx, tx, session, in.position)
	case *grantInput:
		if err := checkDepartmentPosition(ctx, tx, session, in.position); err != nil {
			return err
		}
		return checkDepartmentAccount(ctx, tx, a, in.ID, "")
	case *crossTeachingInput:
		return checkTeacherAction(ctx, tx, a, in.ID, "", grantTeaching)
	case *target:
		return checkDepartmentAccount(ctx, tx, a, in.ID, "")
	case *passwordInput:
		return checkDepartmentAccount(ctx, tx, a, in.ID, "")
	case *renameInput:
		return checkDepartmentAccount(ctx, tx, a, in.ID, "")
	case *bindingInput:
		return checkTeacherAction(ctx, tx, a, in.ID, in.Binding, revokeTeaching)
	case *qualificationInput:
		return checkTeacherAction(ctx, tx, a, in.ID, in.Binding, qualifyTeaching)
	case *advisorAccessInput:
		return checkDepartmentAccount(ctx, tx, a, in.ID, in.Binding)
	case *payeeInput:
		if err := checkDepartment(ctx, tx, session, in.Department); err != nil {
			return err
		}
		if in.Kind == "teacher" {
			return checkTeacherAction(ctx, tx, a, in.ID, "", teacherPayee)
		}
		return checkDepartmentAccount(ctx, tx, a, in.ID, "")
	case *ruleInput:
		if in.Sheet == "费用标准" {
			return outsideDepartment()
		}
		return checkDepartment(ctx, tx, session, in.Department)
	case *commissionInput:
		if err := checkDepartment(ctx, tx, session, in.Department); err != nil {
			return err
		}
		if in.NoCommission && len(in.Lines) == 0 {
			return nil
		}
		var lines []struct {
			PayeeID string `json:"payeeId"`
		}
		if err := json.Unmarshal(in.Lines, &lines); err != nil || len(lines) > 64 {
			return rejected("请核对签约计费明细。")
		}
		for _, line := range lines {
			if line.PayeeID != "" {
				if err := checkDepartmentAccount(ctx, tx, a, line.PayeeID, ""); err != nil {
					return err
				}
			}
		}
		return nil
	case *studentInput:
		if err := checkDepartment(ctx, tx, session, in.Department); err != nil {
			return err
		}
		for _, id := range []string{in.AdvisorID, in.SalesID, in.BloggerID} {
			if id != "" {
				if err := checkDepartmentBinding(ctx, tx, session, id); err != nil {
					return err
				}
			}
		}
		return nil
	case *studentProfileInput:
		return checkDepartmentPlan(ctx, tx, a, in.StudentID, in.PlanID)
	case *assignmentInput:
		return checkDepartmentTeaching(ctx, tx, session, in.Department, in.StudentID, in.PlanID, in.TeacherID)
	case *lessonInput:
		return checkDepartmentTeaching(ctx, tx, session, in.Department, in.StudentID, in.PlanID, in.TeacherID)
	case *lessonCorrectionInput:
		return checkDepartmentTeaching(ctx, tx, session, in.Department, in.StudentID, in.PlanID, in.TeacherID)
	case *lessonDurationInput:
		return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM edu_lesson_facts l
 JOIN acq_students s ON s.id=l.student_id WHERE l.id=$1 AND s.department_id=$2 FOR NO KEY UPDATE OF l`, in.LessonID, a.DepartmentID))
	case *lessonAttendanceInput:
		return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM edu_lesson_facts l
 JOIN acq_students s ON s.id=l.student_id JOIN edu_lesson_imports i ON i.lesson_id=l.id AND i.department_id=s.department_id
 WHERE l.id=$1 AND s.department_id=$2 FOR NO KEY UPDATE OF l`, in.LessonID, a.DepartmentID))
	default:
		return outsideDepartment()
	}
}

func checkDepartmentTeaching(ctx context.Context, tx pgx.Tx, session identity.Session, code, student, plan, teacher string) error {
	return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM departments d
 JOIN edu_plans p ON p.department_id=d.id JOIN edu_entry_bindings b ON b.department_id=d.id AND b.role='teacher'
 WHERE d.id=$1 AND d.code=$2 AND p.student_id=$3 AND p.lead_id=$4 AND b.id=$5
 FOR UPDATE OF p FOR SHARE OF b FOR KEY SHARE OF d`, session.Actor.DepartmentID, code, student, plan, teacher))
}
