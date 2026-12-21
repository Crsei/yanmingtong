package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type SystemDepartment struct {
	DepartmentID   string         `json:"departmentId"`
	DepartmentName string         `json:"departmentName"`
	Code           string         `json:"code"`
	Targets        []SystemTarget `json:"targets"`
}

type SystemTarget struct {
	BindingID   string `json:"bindingId,omitempty"`
	StudentID   string `json:"studentId,omitempty"`
	StudentCode string `json:"studentCode,omitempty"`
	Role        string `json:"role"`
	DisplayName string `json:"displayName"`
	MajorName   string `json:"majorName"`
}

// PreviewContext is only attached to authenticated GETs, never to commands.
func (s Session) PreviewContext(ctx context.Context) context.Context {
	if !s.SystemPreview {
		return ctx
	}
	t, _ := parseToken(s.Token)
	return core.WithSystemPreview(ctx, s.SystemOwner, t.hash(), s.PreviewStudentID)
}

type workspaceTarget struct {
	departmentID, role, bindingID, studentID string
}

func (s Session) workspaceTarget() workspaceTarget {
	t := workspaceTarget{departmentID: s.Actor.DepartmentID, role: s.Actor.Role, studentID: s.PreviewStudentID}
	if !s.RoleOnly && t.studentID == "" {
		t.bindingID = s.Actor.BindingID
	}
	return t
}

func (t workspaceTarget) lock(ctx context.Context, tx pgx.Tx) (*time.Time, error) {
	if t.studentID != "" {
		var present int
		err := tx.QueryRow(ctx, `SELECT 1 FROM system_workspace_students
			WHERE id=$1 AND department_id=$2 FOR SHARE`, t.studentID, t.departmentID).Scan(&present)
		return nil, err
	}
	if t.bindingID == "" {
		var present int
		err := tx.QueryRow(ctx, `SELECT 1 FROM departments WHERE id=$1 FOR SHARE`, t.departmentID).Scan(&present)
		return nil, err
	}
	var until *time.Time
	err := tx.QueryRow(ctx, `SELECT valid_until FROM system_workspace_targets
		WHERE binding_id=$1 AND department_id=$2 AND role=$3 FOR SHARE`, t.bindingID, t.departmentID, t.role).Scan(&until)
	return until, err
}

type workspaceAccess struct {
	owner     core.Actor
	tokenHash []byte
	deadline  *time.Time
}

func (w *workspaceAccess) limit(until *time.Time) {
	if until != nil && (w.deadline == nil || until.Before(*w.deadline)) {
		w.deadline = until
	}
}

// Lock the owner, both affected identities, then the exact token. Re-read the
// full projection after any waits: neither a concurrent logout nor a rotation
// or a grant expiring while blocked may authorize an operation.
func (s *Service) lockWorkspace(ctx context.Context, tx pgx.Tx, current Session, next *workspaceTarget) (workspaceAccess, error) {
	var w workspaceAccess
	switch {
	case current.SystemAdmin && !current.SystemPreview && current.PreviewAdminID == "":
		w.owner = current.Actor
	case current.SystemPreview && !current.SystemAdmin && current.PreviewAdminID == current.SystemOwner.BindingID:
		w.owner = current.SystemOwner
	}
	if w.owner.Role != "director" || current.MustChangePassword {
		return w, core.Fail(403, "system_admin_required", "仅系统管理员可访问全局工作台")
	}
	t, ok := parseToken(current.Token)
	if !ok {
		return w, unauthenticated()
	}
	w.tokenHash = t.hash()
	// Absence of a demo grant cannot be protected by row locks.
	if _, err := tx.Exec(ctx, `LOCK TABLE preview_grants IN SHARE MODE`); err != nil {
		return w, err
	}
	err := tx.QueryRow(ctx, `SELECT valid_until FROM system_workspace_owners
		WHERE binding_id=$1 AND user_id=$2 AND department_id=$3 FOR SHARE`,
		w.owner.BindingID, w.owner.UserID, w.owner.DepartmentID).Scan(&w.deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, unauthenticated()
	}
	if err != nil {
		return w, err
	}
	if current.SystemPreview {
		until, err := current.workspaceTarget().lock(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return w, unauthenticated()
		}
		if err != nil {
			return w, err
		}
		w.limit(until)
	}
	if next != nil {
		until, err := next.lock(ctx, tx)
		if errors.Is(err, pgx.ErrNoRows) {
			return w, core.Fail(403, "preview_forbidden", "部门或预览身份不存在或已失效")
		}
		if err != nil {
			return w, err
		}
		w.limit(until)
	}
	var binding string
	err = tx.QueryRow(ctx, `SELECT set_config('ymt.system_binding',binding_id::text,true) FROM sessions
		WHERE token_hash=$1 AND binding_id=$2 AND preview_admin_binding_id IS NULL FOR UPDATE`, w.tokenHash, w.owner.BindingID).Scan(&binding)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, unauthenticated()
	}
	if err != nil {
		return w, err
	}
	live, err := authenticate(ctx, s.q.WithTx(tx), t, current.Token)
	if err != nil {
		return w, err
	}
	if live.Actor != current.Actor || live.SystemOwner != current.SystemOwner || live.SystemAdmin != current.SystemAdmin ||
		live.SystemPreview != current.SystemPreview || live.RoleOnly != current.RoleOnly || live.PreviewAdminID != current.PreviewAdminID ||
		live.PreviewStudentID != current.PreviewStudentID {
		return w, unauthenticated()
	}
	return w, nil
}

func (s *Service) SystemDepartments(ctx context.Context, current Session) ([]SystemDepartment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	w, err := s.lockWorkspace(ctx, tx, current, nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `WITH targets AS (
		SELECT b.department_id,b.binding_id,b.role,coalesce(s.customer_name,b.display_name) AS display_name,
			b.major_id,NULL::uuid AS student_id,s.student_code
		FROM system_workspace_targets b
		LEFT JOIN edu_student_accounts a ON b.role='student' AND a.user_id=b.user_id AND a.department_id=b.department_id
		LEFT JOIN acq_students s ON s.id=a.student_id
		UNION ALL
		SELECT department_id,NULL,'student',customer_name,NULL,id,student_code FROM system_workspace_students
	)
	SELECT d.id::text,d.name,d.code,coalesce(t.binding_id::text,''),coalesce(t.role,''),
		coalesce(t.display_name,''),coalesce(m.name,''),coalesce(t.student_id::text,''),coalesce(t.student_code,'')
		FROM departments d LEFT JOIN targets t ON t.department_id=d.id LEFT JOIN majors m ON m.id=t.major_id
		ORDER BY d.code,t.role,t.display_name,t.student_code,t.binding_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	departments := []SystemDepartment{}
	for rows.Next() {
		var d SystemDepartment
		var t SystemTarget
		if err := rows.Scan(&d.DepartmentID, &d.DepartmentName, &d.Code, &t.BindingID, &t.Role, &t.DisplayName, &t.MajorName, &t.StudentID, &t.StudentCode); err != nil {
			return nil, err
		}
		if len(departments) == 0 || d.DepartmentID != departments[len(departments)-1].DepartmentID {
			d.Targets = []SystemTarget{}
			departments = append(departments, d)
		}
		if t.BindingID != "" || t.StudentID != "" {
			dept := &departments[len(departments)-1]
			dept.Targets = append(dept.Targets, t)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := core.Audit(ctx, tx, w.owner, "system.workspace", "department", w.owner.DepartmentID, "查看全局工作台部门和岗位目录", 1); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return departments, nil
}

func (s *Service) SwitchSystemPreview(ctx context.Context, current Session, departmentID, role, bindingID, studentID string) (string, time.Time, error) {
	if !validRole(role) || len(departmentID) != 36 || uuid.Validate(departmentID) != nil ||
		(bindingID != "" && (len(bindingID) != 36 || uuid.Validate(bindingID) != nil)) ||
		(studentID != "" && (role != "student" || bindingID != "" || len(studentID) != 36 || uuid.Validate(studentID) != nil)) {
		return "", time.Time{}, inputError("请选择有效的部门、岗位和预览身份")
	}
	return s.rotateWorkspace(ctx, current, &workspaceTarget{departmentID, role, bindingID, studentID})
}

func (s *Service) LeaveSystemPreview(ctx context.Context, current Session) (string, time.Time, error) {
	if !current.SystemPreview {
		return "", time.Time{}, core.Fail(403, "preview_forbidden", "当前不在全局工作台预览中")
	}
	return s.rotateWorkspace(ctx, current, nil)
}

func (s *Service) rotateWorkspace(ctx context.Context, current Session, next *workspaceTarget) (string, time.Time, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback(ctx)
	w, err := s.lockWorkspace(ctx, tx, current, next)
	if err != nil {
		return "", time.Time{}, err
	}
	var target workspaceTarget
	if next != nil {
		target = *next
	}
	token := newToken()
	var expires time.Time
	err = tx.QueryRow(ctx, `UPDATE sessions SET token_hash=$2,
		system_preview_owner_id=CASE WHEN $3::text<>'' THEN binding_id END,
		system_department_id=nullif($3::text,'')::uuid,system_role=nullif($4::text,''),
		system_target_binding_id=nullif($5::text,'')::uuid,system_student_id=nullif($6::text,'')::uuid,
		expires_at=least(expires_at,$7::timestamptz)
		WHERE token_hash=$1 AND least(expires_at,$7::timestamptz)>statement_timestamp() RETURNING expires_at`,
		w.tokenHash, token.hash(), target.departmentID, target.role, target.bindingID, target.studentID, w.deadline).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, unauthenticated()
	}
	if err != nil {
		return "", time.Time{}, err
	}
	action := "system.preview"
	if next == nil {
		action, target = "system.preview_end", current.workspaceTarget()
	}
	kind, id, identity := "department", target.departmentID, "岗位预览"
	if target.bindingID != "" {
		kind, id, identity = "role_binding", target.bindingID, target.bindingID
	} else if target.studentID != "" {
		kind, id, identity = "student", target.studentID, target.studentID
	}
	reason := fmt.Sprintf("部门 %s · 岗位 %s · 身份 %s", target.departmentID, target.role, identity)
	if err := core.Audit(ctx, tx, w.owner, action, kind, id, reason, 1); err != nil {
		return "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", time.Time{}, err
	}
	return token.encode(), expires, nil
}
