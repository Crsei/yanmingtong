package academic

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type DeliveryReminderInput struct {
	ExpectedVersion  int64  `json:"expectedVersion"`
	TeacherBindingID string `json:"teacherBindingId"`
	Body             string `json:"body"`
}

type DeliveryReminder struct {
	ID               string    `json:"id"`
	DeliveryID       string    `json:"deliveryId"`
	DeliveryVersion  int64     `json:"deliveryVersion"`
	TeacherBindingID string    `json:"teacherBindingId"`
	SenderBindingID  string    `json:"senderBindingId"`
	Body             string    `json:"body"`
	CreatedAt        time.Time `json:"createdAt"`
}

type DeliveryReminderHistory struct {
	Items []DeliveryReminder `json:"items"`
}

type DeliveryReminderMessage struct {
	DeliveryID string    `json:"deliveryId"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

const reminderFields = `id::text,delivery_id::text,delivery_version,teacher_binding_id::text,sender_binding_id::text,body,created_at`

func scanReminder(row pgx.Row) (DeliveryReminder, error) {
	var r DeliveryReminder
	err := row.Scan(&r.ID, &r.DeliveryID, &r.DeliveryVersion, &r.TeacherBindingID, &r.SenderBindingID, &r.Body, &r.CreatedAt)
	return r, err
}

func SendDeliveryReminder(ctx context.Context, s *domain.Store, a core.Actor, id string, in DeliveryReminderInput, key string) (DeliveryReminder, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (DeliveryReminder, error) {
		if strings.TrimSpace(key) == "" || len(key) > 128 {
			return DeliveryReminder{}, domain.Invalid("Idempotency-Key")
		}
		if strings.TrimSpace(in.Body) == "" || strings.ContainsRune(in.Body, 0) || utf8.RuneCountInString(in.Body) > 2048 {
			return DeliveryReminder{}, domain.Invalid("body")
		}
		if !validID(in.TeacherBindingID) {
			return DeliveryReminder{}, domain.Invalid("teacherBindingId")
		}
		// Lock and scope the delivery before recovering a receipt. A replay
		// never sends again, even if the assignment has since changed.
		d, err := lockDelivery(ctx, tx, a.DepartmentID, id)
		if err != nil {
			return DeliveryReminder{}, err
		}
		conflict := func() error {
			return domain.Conflict("idempotency_conflict", "该幂等键已用于不同的催办请求")
		}
		prior, err := scanReminder(tx.QueryRow(ctx, `SELECT `+reminderFields+` FROM edu_delivery_reminders WHERE sender_binding_id=$1 AND request_key=$2`, a.BindingID, key))
		if err == nil {
			if prior.DeliveryID != d.ID || prior.DeliveryVersion != in.ExpectedVersion || !strings.EqualFold(prior.TeacherBindingID, in.TeacherBindingID) || prior.Body != in.Body {
				return DeliveryReminder{}, conflict()
			}
			return prior, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return DeliveryReminder{}, err
		}
		if d.Version != in.ExpectedVersion {
			return DeliveryReminder{}, changed()
		}
		if d.TeacherBindingID == nil || !strings.EqualFold(*d.TeacherBindingID, in.TeacherBindingID) {
			return DeliveryReminder{}, domain.Conflict("assignment_changed", "当前教师指派无效或已变更，请重新核对")
		}
		if err = eligibleTeacher(ctx, tx, d.LeadID, d.Kind, d.TeacherBindingID); err != nil {
			return DeliveryReminder{}, err
		}
		policy, err := reportPolicy(ctx, tx, a.DepartmentID)
		if err != nil {
			return DeliveryReminder{}, err
		}
		var open bool
		if err = tx.QueryRow(ctx, `SELECT $3=ANY(open_statuses) FROM edu_policies WHERE department_id=$1 AND version=$2`, a.DepartmentID, policy, d.Status).Scan(&open); err != nil {
			return DeliveryReminder{}, err
		}
		if !open {
			return DeliveryReminder{}, domain.Conflict("delivery_not_open", "仅可催办部门规则认定的进行中交付")
		}
		r, err := scanReminder(tx.QueryRow(ctx, `INSERT INTO edu_delivery_reminders(delivery_id,delivery_version,teacher_binding_id,sender_id,sender_binding_id,request_key,body)
			VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(sender_binding_id,request_key) DO NOTHING RETURNING `+reminderFields,
			d.ID, d.Version, *d.TeacherBindingID, a.UserID, a.BindingID, key, in.Body))
		if errors.Is(err, pgx.ErrNoRows) {
			// Only a concurrent request for a different delivery can win this key.
			return DeliveryReminder{}, conflict()
		}
		if err != nil {
			return DeliveryReminder{}, err
		}
		if err = notify(ctx, s, tx, r.TeacherBindingID, "edu.delivery.reminder", r.ID, 1); err != nil {
			return DeliveryReminder{}, err
		}
		if err = domain.Audit(ctx, tx, a, "edu.delivery.remind", "edu_delivery_reminder", r.ID, "教务人工催办交付", 1); err != nil {
			return DeliveryReminder{}, err
		}
		return r, nil
	})
}

func DeliveryReminders(ctx context.Context, s *domain.Store, a core.Actor, id string) (DeliveryReminderHistory, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (DeliveryReminderHistory, error) {
		if !validID(id) {
			return DeliveryReminderHistory{}, domain.Invalid("id")
		}
		var scoped string
		if err := tx.QueryRow(ctx, `SELECT d.id::text FROM edu_services d JOIN edu_visible_plans p USING(lead_id) WHERE d.id=$1 AND p.department_id=$2`, id, a.DepartmentID).Scan(&scoped); err != nil {
			return DeliveryReminderHistory{}, err
		}
		rows, err := tx.Query(ctx, `SELECT `+reminderFields+` FROM edu_delivery_reminders WHERE delivery_id=$1 ORDER BY created_at DESC,id DESC`, scoped)
		if err != nil {
			return DeliveryReminderHistory{}, err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DeliveryReminder, error) { return scanReminder(row) })
		return DeliveryReminderHistory{Items: items}, err
	})
}

func GetDeliveryReminder(ctx context.Context, s *domain.Store, a core.Actor, id string) (DeliveryReminderMessage, error) {
	return domain.Run(ctx, s, a, []string{"teacher"}, func(tx pgx.Tx) (DeliveryReminderMessage, error) {
		if !validID(id) {
			return DeliveryReminderMessage{}, domain.Invalid("id")
		}
		var m DeliveryReminderMessage
		err := tx.QueryRow(ctx, `SELECT delivery_id::text,body,created_at FROM edu_current_delivery_reminders
			WHERE id=$1 AND teacher_binding_id=$2 AND teacher_id=$3`, id, a.BindingID, a.UserID).Scan(&m.DeliveryID, &m.Body, &m.CreatedAt)
		return m, err
	})
}
