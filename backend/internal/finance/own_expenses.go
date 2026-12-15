package finance

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// OwnExpenses is deliberately separate from the finance ledger: only the
// active director binding's own applications and rejection reasons are exposed.
func OwnExpenses(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Claims, error) {
	return domain.Run(ctx, s, a, []string{"director"}, func(tx pgx.Tx) (Claims, error) {
		if err := q.valid(); err != nil {
			return Claims{}, err
		}
		return domain.ScanJSON[Claims](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',coalesce(jsonb_agg(x ORDER BY id),'[]'::jsonb)) FROM (
 SELECT c.id,jsonb_strip_nulls(jsonb_build_object(
 'id',c.id,'revision',c.revision,'state',c.state,'kind',c.kind,'category',c.category,
 'sourceId',c.source_id,'payeeId',c.payee_id,'studentId',c.student_id,'occurredOn',c.occurred_on,
 'currency',c.currency,'direction',c.direction,'amount',c.amount::text,'paid',c.paid::text,'unpaid',c.unpaid::text,
 'policyVersion',p.version,'description',c.description,'evidenceId',c.evidence_id,'units',c.units::text,'unitRate',c.unit_rate::text,
 'canSubmit',c.state='draft','canResubmit',c.state='rejected','canReview',false,
 'revisions',(SELECT coalesce(jsonb_agg(jsonb_build_object('revision',r.revision,'amount',r.amount::text,'units',r.units::text,'description',r.description,'evidenceId',r.evidence_id,'createdAt',r.created_at) ORDER BY r.revision),'[]'::jsonb) FROM fin_revisions r WHERE r.claim_id=c.id),
 'reviews',(SELECT coalesce(jsonb_agg(jsonb_build_object('revision',v.revision,'decision',v.decision,'reason',v.reason,'reviewerId',v.reviewer_id,'reviewedAt',v.created_at) ORDER BY v.revision),'[]'::jsonb) FROM fin_reviews v WHERE v.claim_id=c.id AND v.decision='reject'),
 'allocations','[]'::jsonb)) x
 FROM fin_fact_balances c JOIN fin_claims owner ON owner.id=c.id JOIN fin_policies p ON p.id=c.policy_id
 WHERE c.department_id=$1 AND owner.creator_id=$2 AND owner.creator_binding_id=$3 AND c.kind='expense'
 AND (nullif($4,'')::uuid IS NULL OR c.id>nullif($4,'')::uuid)
 ORDER BY c.id LIMIT $5) rows`, a.DepartmentID, a.UserID, a.BindingID, q.Cursor, q.limit()))
	})
}
