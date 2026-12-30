package inbox

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"yanmingtong/backend/internal/core"
)

type Item struct {
	ID         int64
	Kind       string
	Title      *string
	ResourceID string
	CreatedAt  time.Time
	ReadAt     *time.Time
}

type Page struct {
	Items      []Item
	NextCursor string
}

type bindingOnlyKey struct{}

// WithBindingOnly excludes account-wide events from departmental previews:
// the selected employee may also work in other departments.
func WithBindingOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, bindingOnlyKey{}, true)
}

func bindingOnly(ctx context.Context) bool {
	return ctx.Value(bindingOnlyKey{}) == true
}

// A delivered hint does not outlive its assignment. Keep this predicate inside
// pagination and both MarkRead paths so stale IDs do not disclose existence.
const visibleReminder = ` AND NOT EXISTS (
 SELECT FROM role_bindings b JOIN edu_major_heads h ON h.department_id=b.department_id
 WHERE b.id=inbox_notifications.binding_id AND b.role='academic' AND (
 (kind='academic.intake' AND NOT EXISTS(
  SELECT FROM acq_academic_intakes i LEFT JOIN acq_contracts c ON c.id=i.contract_id
  JOIN acq_plans p ON p.lead_id=c.lead_id OR p.direct_student_id=i.direct_student_id
  JOIN edu_plans e ON e.lead_id=p.lead_id WHERE i.id=inbox_notifications.resource_id AND edu_major_access(b.id,e.department_id,e.major_id)))
 OR (kind IN ('edu.ddl.near','edu.ddl.overdue') AND NOT EXISTS(
  SELECT FROM edu_services d JOIN edu_plans e USING(lead_id) WHERE d.id=inbox_notifications.resource_id AND edu_major_access(b.id,e.department_id,e.major_id)))))
 AND (kind <> 'edu.delivery.reminder' OR EXISTS (
	SELECT FROM edu_current_delivery_reminders r WHERE r.id=inbox_notifications.resource_id
	AND r.teacher_binding_id=inbox_notifications.binding_id AND r.teacher_id=inbox_notifications.recipient_id))
	AND (kind NOT IN ('edu.ticket.mention','edu.ticket.reminder') OR EXISTS (
	SELECT FROM edu_current_ticket_mentions m WHERE m.ticket_id=inbox_notifications.resource_id
	AND m.teacher_binding_id=inbox_notifications.binding_id AND m.teacher_id=inbox_notifications.recipient_id))`

// List is keyset-paginated newest first. The cursor is the last returned ID,
// not the lookahead row. A cursor never supplies the recipient identity.
func (s *Service) List(ctx context.Context, a core.Actor, before int64, limit int) (Page, error) {
	if limit == 0 {
		limit = 20
	}
	if before < 0 || limit < 1 || limit > 100 {
		return Page{}, core.Fail(http.StatusUnprocessableEntity, "invalid_pagination", "Invalid notification cursor or limit.")
	}
	bound := int64(math.MaxInt64)
	if before > 0 {
		bound = before - 1
	}
	rows, err := s.pool.Query(ctx, `SELECT id, kind, resource_id::text, created_at, read_at,
		CASE WHEN kind='department.announcement' THEN (SELECT a.title FROM department_announcements a
		JOIN department_announcement_recipients r ON r.announcement_id=a.id
		WHERE r.notification_id=inbox_notifications.id AND a.id=inbox_notifications.resource_id) END
		FROM inbox_notifications WHERE recipient_id = $1 AND id <= $2 AND (binding_id=$4 OR (NOT $5::boolean AND binding_id IS NULL))`+visibleReminder+`
		ORDER BY id DESC LIMIT $3`, a.UserID, bound, limit+1, a.BindingID, bindingOnly(ctx))
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{Items: []Item{}}
	for rows.Next() {
		if len(page.Items) == limit {
			page.NextCursor = strconv.FormatInt(page.Items[limit-1].ID, 10)
			break
		}
		var item Item
		if err := rows.Scan(&item.ID, &item.Kind, &item.ResourceID, &item.CreatedAt, &item.ReadAt, &item.Title); err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	return page, nil
}

func (s *Service) MarkRead(ctx context.Context, a core.Actor, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := core.CheckActive(ctx, tx, a); err != nil {
			return err
		}
		changed, err := tx.Exec(ctx, `UPDATE inbox_notifications SET read_at = now()
			WHERE recipient_id = $1 AND id = $2 AND read_at IS NULL AND (binding_id IS NULL OR binding_id=$3)`+visibleReminder, a.UserID, id, a.BindingID)
		if err != nil {
			return err
		}
		if changed.RowsAffected() > 0 {
			return core.Audit(ctx, tx, a, "notification.read", "notification", strconv.FormatInt(id, 10), "recipient marked read", 2)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM inbox_notifications
			WHERE recipient_id = $1 AND id = $2 AND (binding_id IS NULL OR binding_id=$3)`+visibleReminder+`)`, a.UserID, id, a.BindingID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return core.Fail(http.StatusNotFound, "not_found", "Notification not found.")
		}
		return nil
	})
}
