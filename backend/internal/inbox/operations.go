package inbox

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"strings"
	"yanmingtong/backend/internal/core"
)

// RetryEvent only reschedules the original failed job. The recipient, scope,
// event key and resource are immutable, and each consumer rechecks eligibility.
func (s *Service) RetryEvent(ctx context.Context, event, recipient, binding, reason string) (int64, error) {
	if len(event) < 1 || len(event) > 255 || strings.TrimSpace(reason) == "" || len(reason) > 512 || uuid.Validate(recipient) != nil || (binding != "" && !validBinding(binding)) {
		return 0, errors.New("valid event, recipient, optional binding and change reason required")
	}
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback(ctx)
	var id int64
	var count int
	e = tx.QueryRow(ctx, `SELECT count(*),coalesce(min(id),0) FROM river_job WHERE queue=$1 AND kind IN ('inbox_deliver','inbox_deliver_scoped') AND args->>'eventKey'=$2 AND args->>'recipientId'=$3 AND coalesce(args->>'bindingId','')=$4 AND state IN ('retryable','discarded')`, queue, event, recipient, binding).Scan(&count, &id)
	if e != nil {
		return 0, e
	}
	if count != 1 {
		return 0, fmt.Errorf("expected one failed job for the scoped business key, found %d", count)
	}
	var state string
	e = tx.QueryRow(ctx, `SELECT state::text FROM river_job WHERE id=$1 FOR UPDATE`, id).Scan(&state)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, errors.New("job no longer retained")
	}
	if e != nil {
		return 0, e
	}
	if state != "discarded" && state != "retryable" {
		return 0, errors.New("job no longer requires replay")
	}
	_, e = s.jobs.JobRetryTx(ctx, tx, id)
	if e != nil {
		return 0, e
	}
	if e = core.Audit(ctx, tx, core.Actor{}, "ops.notification.replay", "river_job", fmt.Sprint(id), reason, 1); e != nil {
		return 0, e
	}
	return id, tx.Commit(ctx)
}
