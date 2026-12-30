package academic

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/inbox"
)

type BulkTarget struct {
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type BulkSelection struct {
	Items []BulkTarget `json:"items"`
}

type BulkAssignment struct {
	Items            []BulkTarget `json:"items"`
	TeacherBindingID string       `json:"teacherBindingId"`
	Reason           string       `json:"reason"`
}

type BulkDeadline struct {
	Items    []BulkTarget `json:"items"`
	Deadline string       `json:"deadline"`
	Reason   string       `json:"reason"`
}

type BulkTeacher struct {
	TeacherBindingID string `json:"teacherBindingId"`
	Name             string `json:"name"`
}

type BulkTeachers struct {
	Items []BulkTeacher `json:"items"`
}

type BulkResult struct {
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
}

type deliveryRevision struct {
	ID      string
	Version int64
}

// Lock in database ID order even when two reviewers selected the same rows in
// opposite orders. Keep the request order only for identifying a conflict.
func lockSelection(ctx context.Context, tx pgx.Tx, dept string, items []BulkTarget, write bool) ([]string, error) {
	if len(items) < 1 || len(items) > 50 {
		return nil, domain.Invalid("items")
	}
	ids := make([]string, len(items))
	positions := make(map[string]int, len(items))
	for i, item := range items {
		id := strings.ToLower(item.ID)
		if !validID(id) || item.ExpectedVersion < 1 || positions[id] != 0 {
			return nil, domain.Invalid("items")
		}
		ids[i], positions[id] = id, i+1
	}
	lock := ` FOR SHARE OF p,d`
	if write {
		lock = ` FOR SHARE OF p FOR UPDATE OF d`
	}
	rows, err := tx.Query(ctx, `SELECT d.id::text,d.version FROM edu_visible_plans p JOIN edu_services d USING(lead_id)
 WHERE p.department_id=$1 AND d.id=ANY($2::uuid[]) ORDER BY d.id`+lock, dept, ids)
	if err != nil {
		return nil, err
	}
	locked, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deliveryRevision])
	if err != nil {
		return nil, err
	}
	if len(locked) != len(items) {
		return nil, domain.NotFound()
	}
	for _, row := range locked {
		n := positions[row.ID]
		if expected := items[n-1].ExpectedVersion; expected != row.Version {
			return nil, domain.Conflict("version_conflict", fmt.Sprintf("第 %d 项交付的版本已从 %d 更新为 %d，整批未修改。请刷新并重新核对。", n, expected, row.Version))
		}
	}
	return ids, nil
}

// A binding must cover the intersection of all selected majors and service
// kinds. Eligibility is unique per (binding, kind), so each match counts once.
const bulkTeacherMatches = ` FROM edu_services d JOIN edu_visible_plans p USING(lead_id)` + qualifiedTeacher + `
 WHERE d.id=ANY($1::uuid[]) AND e.kind=d.kind`

func ListBulkTeachers(ctx context.Context, s *domain.Store, a core.Actor, in BulkSelection) (BulkTeachers, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (BulkTeachers, error) {
		ids, err := lockSelection(ctx, tx, a.DepartmentID, in.Items, false)
		if err != nil {
			return BulkTeachers{}, err
		}
		rows, err := tx.Query(ctx, `SELECT b.id::text,u.display_name`+bulkTeacherMatches+`
 GROUP BY b.id,u.display_name HAVING count(*)=cardinality($1) ORDER BY u.display_name,b.id`, ids)
		if err != nil {
			return BulkTeachers{}, err
		}
		teachers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[BulkTeacher])
		return BulkTeachers{Items: teachers}, err
	})
}

func AssignDeliveries(ctx context.Context, s *domain.Store, a core.Actor, in BulkAssignment) (BulkResult, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (BulkResult, error) {
		binding := strings.ToLower(in.TeacherBindingID)
		if !validID(binding) {
			return BulkResult{}, domain.Invalid("teacherBindingId")
		}
		ids, err := lockBulkChange(ctx, tx, a.DepartmentID, in.Items, in.Reason)
		if err != nil {
			return BulkResult{}, err
		}
		var recipient string
		err = tx.QueryRow(ctx, `SELECT user_id FROM (SELECT b.user_id::text AS user_id`+bulkTeacherMatches+`
 AND b.id=$2 FOR SHARE OF b,e,u) qualified GROUP BY user_id HAVING count(*)=cardinality($1)`, ids, binding).Scan(&recipient)
		if err != nil {
			return BulkResult{}, scopedErr(err)
		}
		rows, err := tx.Query(ctx, `UPDATE edu_services SET teacher_binding_id=$2,version=version+1
 WHERE id=ANY($1::uuid[]) AND teacher_binding_id IS DISTINCT FROM $2 RETURNING id::text,version`, ids, binding)
		if err != nil {
			return BulkResult{}, err
		}
		changes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deliveryRevision])
		if err != nil {
			return BulkResult{}, err
		}
		jobs := make([]inbox.ScopedDelivery, len(changes))
		for i, d := range changes {
			jobs[i] = scopedNotification(recipient, binding, "edu.teacher.assigned", d.ID, d.Version)
		}
		if err = s.Jobs.EnqueueScopedMany(ctx, tx, jobs); err != nil {
			return BulkResult{}, err
		}
		return auditBulk(ctx, tx, a, "edu.delivery.assign", in.Reason, len(ids), changes)
	})
}

func AdjustDeadlines(ctx context.Context, s *domain.Store, a core.Actor, in BulkDeadline) (BulkResult, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (BulkResult, error) {
		if !validDate(in.Deadline) || in.Deadline < "0001-01-01" {
			return BulkResult{}, domain.Invalid("deadline")
		}
		ids, err := lockBulkChange(ctx, tx, a.DepartmentID, in.Items, in.Reason)
		if err != nil {
			return BulkResult{}, err
		}
		policy, err := reportPolicy(ctx, tx, a.DepartmentID)
		if err != nil {
			return BulkResult{}, err
		}
		var invalid int
		err = tx.QueryRow(ctx, `SELECT coalesce(min(array_position($1::uuid[],d.id)),0)
 FROM edu_services d CROSS JOIN edu_policies c WHERE d.id=ANY($1) AND c.department_id=$2 AND c.version=$3
 AND NOT (d.status=ANY(c.open_statuses||c.completed_statuses))`, ids, a.DepartmentID, policy).Scan(&invalid)
		if err != nil {
			return BulkResult{}, err
		}
		if invalid != 0 {
			return BulkResult{}, core.Fail(422, "invalid_input", fmt.Sprintf("第 %d 项交付的状态不符合当前履约规则，整批未修改。请先修订交付状态。", invalid))
		}
		rows, err := tx.Query(ctx, `UPDATE edu_services SET deadline=$2,version=version+1
 WHERE id=ANY($1::uuid[]) AND deadline IS DISTINCT FROM $2 RETURNING id::text,version`, ids, in.Deadline)
		if err != nil {
			return BulkResult{}, err
		}
		changes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[deliveryRevision])
		if err != nil {
			return BulkResult{}, err
		}
		return auditBulk(ctx, tx, a, "edu.delivery.update", in.Reason, len(ids), changes)
	})
}

func lockBulkChange(ctx context.Context, tx pgx.Tx, dept string, items []BulkTarget, reason string) ([]string, error) {
	if strings.TrimSpace(reason) == "" || strings.ContainsRune(reason, 0) || utf8.RuneCountInString(reason) > 500 {
		return nil, domain.Invalid("reason")
	}
	return lockSelection(ctx, tx, dept, items, true)
}

func auditBulk(ctx context.Context, tx pgx.Tx, a core.Actor, action, reason string, total int, changes []deliveryRevision) (BulkResult, error) {
	reason = strings.TrimSpace(reason)
	for _, d := range changes {
		if err := domain.Audit(ctx, tx, a, action, "edu_service", d.ID, reason, d.Version); err != nil {
			return BulkResult{}, err
		}
	}
	return BulkResult{Updated: len(changes), Unchanged: total - len(changes)}, nil
}
