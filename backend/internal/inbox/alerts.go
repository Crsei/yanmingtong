package inbox

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AlertRoute represents one explicitly authorized group. Send deliberately
// takes no message, user, resource, title, count, or grant information.
type AlertRoute struct {
	Fingerprint  string
	DepartmentID string
	BindingIDs   []string
	Send         func(context.Context) bool
}

// ConfigureAlerts also runs when disabled. Activation is per destination and
// grant set: unchanged workers can resume retries, but removing a route or
// rotating its key never grants access to notices from an earlier window.
func ConfigureAlerts(ctx context.Context, pool *pgxpool.Pool, routes []AlertRoute) error {
	keys := make([]string, len(routes))
	for i := range routes {
		keys[i] = routes[i].Fingerprint
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE inbox_external_routes IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM inbox_external_routes WHERE NOT (fingerprint=ANY($1::text[]))`, keys); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO inbox_external_routes(fingerprint)
			SELECT unnest($1::text[]) ON CONFLICT DO NOTHING`, keys)
		return err
	})
}

// Read only new unread inbox rows. Do not advance a high-water ID: a second
// transaction can commit a lower ID later. The only account-wide producer is
// file.ready; recover its precise grant rather than guessing from the user.
// Recheck live permissions on every attempt, including delayed retries.
const claimAlerts = `WITH candidates AS MATERIALIZED (
 SELECT i.id,coalesce(i.binding_id,k.binding_id) AS grant_id
 FROM inbox_notifications i LEFT JOIN file_upload_keys k
   ON i.binding_id IS NULL AND i.kind='file.ready' AND k.id=i.resource_id AND k.user_id=i.recipient_id
 WHERE i.read_at IS NULL AND NOT i.external_done
   AND coalesce(i.external_source_at,i.created_at)>=GREATEST($1::timestamptz,statement_timestamp()-interval '24 hours')
   AND (i.binding_id=ANY($2::text[]::uuid[]) OR (i.binding_id IS NULL AND k.binding_id=ANY($2::text[]::uuid[])))
 ORDER BY coalesce(i.external_source_at,i.created_at),i.id LIMIT 1024
), checked AS MATERIALIZED (
 SELECT id,EXISTS (
  SELECT FROM edu_active_bindings b WHERE b.id=c.grant_id AND b.department_id=$3
    AND b.user_id=inbox_notifications.recipient_id AND b.role<>'guest'
    ` + visibleReminder + `
    AND CASE
     WHEN kind='file.ready' THEN EXISTS (
       SELECT FROM private_files f WHERE f.id=inbox_notifications.resource_id AND f.verified_department_id=b.department_id)
     WHEN kind='department.announcement' THEN EXISTS (
       SELECT FROM department_announcement_access a WHERE a.announcement_id=inbox_notifications.resource_id
       AND a.binding_id=b.id AND a.user_id=b.user_id AND a.department_id=b.department_id AND a.role=b.role)
     WHEN kind IN ('edu.ddl.near','edu.ddl.overdue') THEN EXISTS (
       SELECT FROM edu_delivery_scope d JOIN edu_services s USING(id) JOIN edu_current_policy p USING(department_id)
       WHERE d.id=inbox_notifications.resource_id AND d.department_id=b.department_id
       AND (b.role='academic' OR b.id=d.teacher_binding_id OR b.id=d.advisor_binding_id)
       AND inbox_notifications.event_key=concat(inbox_notifications.kind,':',d.id,':',s.ddl_version,':',p.version)
       AND inbox_notifications.kind='edu.ddl.'||edu_delivery_alert(d.id,statement_timestamp()))
     WHEN kind IN ('edu.teacher.assigned','edu.advisor.assigned') THEN EXISTS (
       SELECT FROM edu_assignments x WHERE x.id=inbox_notifications.resource_id AND x.binding_id=b.id AND x.valid_until IS NULL
       AND inbox_notifications.event_key=concat(inbox_notifications.kind,':',x.id,':',x.version)
       AND ((x.resource='service' AND b.role='teacher' AND edu_task_access(x.id,b.id))
         OR (x.resource='plan' AND b.role='advisor')))
     WHEN kind IN ('opportunity.reminder','lecture.reminder') THEN EXISTS (
       SELECT FROM pub_subscriptions sub JOIN pub_live p ON p.id=sub.resource_id
       JOIN edu_student_accounts me ON me.student_id=sub.student_id AND me.department_id=b.department_id
       WHERE sub.binding_id=b.id AND me.user_id=b.user_id AND b.role='student' AND p.id=inbox_notifications.resource_id
       AND p.deadline>statement_timestamp() AND inbox_notifications.event_key='pub:'||p.id||':'||extract(epoch FROM p.deadline)::text)
     WHEN kind IN ('material.released','advising.message') THEN EXISTS (
       SELECT FROM edu_student_messages m JOIN edu_student_accounts me ON me.student_id=m.student_id
       WHERE m.id=inbox_notifications.resource_id AND me.user_id=b.user_id AND me.department_id=b.department_id
       AND b.role='student' AND (m.file_id IS NULL OR edu_library_access(m.file_id,b.id)))
     WHEN kind='academic.intake' THEN b.role='academic'
     WHEN kind='finance.intake' THEN b.role='finance'
     ELSE kind IN ('edu.delivery.reminder','edu.ticket.mention','edu.ticket.reminder')
    END
 ) AS eligible
 FROM candidates c JOIN inbox_notifications USING(id)
), reserved AS (
 UPDATE inbox_notifications i SET external_attempts=i.external_attempts+1,
   external_done=NOT c.eligible OR i.external_attempts>=3
 FROM checked c WHERE i.id=c.id AND i.read_at IS NULL AND NOT i.external_done
 RETURNING i.id,i.external_attempts,c.eligible
)
SELECT array_agg(id),coalesce(max(external_attempts),0) FROM reserved WHERE eligible`

// Reserve the whole group for longer than the bounded dispatch. No database
// connection or notification lock is held across the HTTP request. A crashed
// worker consumes one attempt; the route becomes available after the lease.
func dispatchAlert(ctx context.Context, pool *pgxpool.Pool, route AlertRoute) error {
	var ids []int64
	var attempt int
	var lease string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var since time.Time
		err := tx.QueryRow(ctx, `SELECT enabled_at FROM inbox_external_routes
			WHERE fingerprint=$1 AND next_attempt_at<=statement_timestamp() FOR UPDATE SKIP LOCKED`, route.Fingerprint).Scan(&since)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, claimAlerts, since, route.BindingIDs, route.DepartmentID).Scan(&ids, &attempt); err != nil || len(ids) == 0 {
			return err
		}
		lease = uuid.NewString()
		_, err = tx.Exec(ctx, `UPDATE inbox_external_routes SET lease_id=$2,next_attempt_at=statement_timestamp()+interval '30 seconds'
			WHERE fingerprint=$1`, route.Fingerprint, lease)
		return err
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	ok := route.Send(ctx)
	delay := 5
	if !ok {
		delay = [...]int{0, 15, 60, 300, 300}[attempt]
		slog.Warn("企业微信提醒投递失败", "max_attempt", attempt, "group_cooldown_seconds", delay)
	}
	_, err = pool.Exec(ctx, `WITH released AS (
		UPDATE inbox_external_routes SET lease_id=NULL,next_attempt_at=statement_timestamp()+$3::int*interval '1 second'
		WHERE fingerprint=$1 AND lease_id=$2 RETURNING 1)
		UPDATE inbox_notifications SET external_done=true
		WHERE $4 AND id=ANY($5::bigint[]) AND NOT external_done AND EXISTS(SELECT FROM released)`,
		route.Fingerprint, lease, delay, ok, ids)
	return err
}

// Keep a slow or failing robot off River's queues and the maintenance loop.
func RunAlerts(ctx context.Context, pool *pgxpool.Pool, routes []AlertRoute) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		var wg sync.WaitGroup
		for i := range min(3, len(routes)) {
			wg.Go(func() {
				for j := i; j < len(routes) && ctx.Err() == nil; j += 3 {
					c, cancel := context.WithTimeout(ctx, 12*time.Second)
					err := dispatchAlert(c, pool, routes[j])
					cancel()
					if err != nil && ctx.Err() == nil {
						slog.Error("企业微信提醒处理失败")
					}
				}
			})
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
