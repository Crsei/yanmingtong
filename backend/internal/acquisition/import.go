package acquisition

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// ImportFollow appends a dated history item to an open lead, not a transition
// to that historical stage. The current stage comes from the lead snapshot;
// only Sign can close the lead. Not exposed by the sales HTTP API.
func (s *Service) ImportFollow(ctx context.Context, a core.Actor, id string, in FollowInput, at time.Time) (string, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (string, error) {
		if err := lockOpenLead(ctx, tx, a, id, in.ExpectedVersion); err != nil {
			return "", err
		}
		if !validFollowStatus(in.Status) || !textOK(in.Note, leadLong) || at.IsZero() {
			return "", invalid("follow")
		}
		// The ordinary creation event (version 1) dates the system entry, not
		// the business contact. Don't interleave older facts with later work:
		// the sales history cursor is ordered by version, not by timestamp.
		var follow string
		err := tx.QueryRow(ctx, `WITH next AS (
			UPDATE acq_leads SET version=version+1 WHERE id=$1 AND COALESCE((
				SELECT created_at<=$5 FROM acq_follows WHERE lead_id=$1 AND version>1
				ORDER BY version DESC LIMIT 1
			),true) RETURNING id,version
		) INSERT INTO acq_follows(lead_id,actor_id,status,note,created_at,version)
		SELECT id,$2,$3,$4,$5,version FROM next RETURNING id::text`, id, a.UserID, in.Status, in.Note, at).Scan(&follow)
		if err == pgx.ErrNoRows {
			return "", conflict("follow_history_order", "跟进早于已登记的历史记录，须单独核实")
		}
		if err != nil {
			return "", err
		}
		return follow, core.Audit(ctx, tx, a, "lead.import_follow", "lead", id, "导入历史跟进", in.ExpectedVersion+1)
	})
}
