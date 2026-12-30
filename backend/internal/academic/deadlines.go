package academic

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/domain"
)

// at is a trusted worker clock, never an API parameter. Scan snapshots only candidate
// IDs. Moving/completing an item while the scanner waits for locks is safe: the
// classification and all three recipient projections are recomputed AFTER locking.
func ScanDeadlines(ctx context.Context, s *domain.Store, at time.Time) error {
	rows, e := s.DB.Query(ctx, `SELECT department_id::text FROM edu_current_policy ORDER BY department_id`)
	if e != nil {
		return e
	}
	depts, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	for _, dept := range depts {
		cursor := "00000000-0000-0000-0000-000000000000"
		for {
			var last string
			var n int
			e = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
				if _, e := tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR SHARE`, dept); e != nil {
					return e
				}
				rows, e := tx.Query(ctx, `SELECT d.id::text FROM edu_services d JOIN edu_plans p USING(lead_id) JOIN edu_current_policy c USING(department_id) WHERE p.department_id=$1 AND d.id>$2 AND d.status=ANY(c.open_statuses) AND d.deadline IS NOT NULL AND d.deadline-($3::timestamptz AT TIME ZONE c.timezone)::date<=c.near_days ORDER BY d.id LIMIT 128`, dept, cursor, at)
				if e != nil {
					return e
				}
				ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
				if e != nil || len(ids) == 0 {
					return e
				}
				n = len(ids)
				last = ids[n-1]
				if _, e = tx.Exec(ctx, `SELECT p.lead_id FROM edu_plans p WHERE p.lead_id IN (SELECT lead_id FROM edu_services WHERE id=ANY($1::text[]::uuid[])) ORDER BY p.lead_id FOR SHARE`, ids); e != nil {
					return e
				}
				if _, e = tx.Exec(ctx, `SELECT id FROM edu_services WHERE id=ANY($1::text[]::uuid[]) ORDER BY id FOR SHARE`, ids); e != nil {
					return e
				}
				// Direct durable insert is the terminal worker operation. There is no later River
				// delivery that can re-create a reminder using an obsolete payload. Unique keys
				// preserve read cursors and avoid re-notifying when an identical scan repeats.
				_, e = tx.Exec(ctx, `WITH current_alert AS MATERIALIZED (
 SELECT d.id,s.ddl_version AS v,d.major_id,d.department_id,d.teacher_binding_id,d.advisor_binding_id,d.deadline,c.version policy,edu_classify_deadline(d.deadline,d.status,c,$2) kind
 FROM edu_delivery_scope d JOIN edu_services s USING(id) JOIN edu_policies c ON c.department_id=d.department_id AND c.version=(SELECT max(version) FROM edu_policies WHERE department_id=d.department_id) WHERE d.id=ANY($1::text[]::uuid[])),
 recorded AS (INSERT INTO edu_deadline_events(delivery_id,version,policy_version,kind,deadline,observed_at) SELECT id,v,policy,kind,deadline,$2 FROM current_alert WHERE kind IS NOT NULL ON CONFLICT DO NOTHING)
 INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
 SELECT b.user_id,b.id,concat('edu.ddl.',d.kind,':',d.id,':',d.v,':',d.policy),'edu.ddl.'||d.kind,d.id FROM current_alert d JOIN edu_active_bindings b ON b.department_id=d.department_id AND ((b.role='academic' AND edu_major_access(b.id,d.department_id,d.major_id)) OR b.id=d.teacher_binding_id OR b.id=d.advisor_binding_id) WHERE d.kind IS NOT NULL ON CONFLICT(recipient_id,binding_id,event_key) DO NOTHING`, ids, at)
				return e
			})
			if e != nil {
				return e
			}
			if n < 128 {
				break
			}
			cursor = last
		}
	}
	return nil
}
