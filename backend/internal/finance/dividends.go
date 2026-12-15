package finance

import (
	"context"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Eligibility attaches to verified users, never their display name, department
// membership or business role. Run still re-checks the active session grant.
var dividendActors = []string{"sales", "blogger", "academic", "advisor", "teacher", "finance", "director", "student", "guest", "editor"}

const authorizedDividends = `SELECT d.* FROM fin_dividends d JOIN fin_dividend_grants g ON g.user_id=$1 AND (g.department_id IS NULL OR g.department_id=d.department_id)`
const dividendJSON = `jsonb_strip_nulls(jsonb_build_object('id',d.id,'departmentId',d.department_id,'currency',d.currency,'amount',d.amount::text,'settledOn',d.settled_on,'evidenceRef',d.evidence_ref))`

func dividendGrant(ctx context.Context, tx pgx.Tx, a core.Actor) (bool, error) {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM fin_dividend_grants WHERE user_id=$1)`, a.UserID).Scan(&allowed)
	return allowed, err
}

func DividendAccess(ctx context.Context, s *domain.Store, a core.Actor) (bool, error) {
	return domain.Run(ctx, s, a, dividendActors, func(tx pgx.Tx) (bool, error) {
		return dividendGrant(ctx, tx, a)
	})
}

func dividendSubject(ctx context.Context, tx pgx.Tx, a core.Actor) error {
	allowed, e := dividendGrant(ctx, tx, a)
	if e != nil {
		return e
	}
	if !allowed {
		return core.Fail(403, "dividend_grant_required", "Explicit subject grant required")
	}
	return nil
}
func DividendRegister(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Dividends, error) {
	return domain.Run(ctx, s, a, dividendActors, func(tx pgx.Tx) (Dividends, error) {
		var z Dividends
		if e := q.valid(); e != nil {
			return z, e
		}
		if e := dividendSubject(ctx, tx, a); e != nil {
			return z, e
		}
		if e := domain.Audit(ctx, tx, a, "finance.view_dividends", "subject", a.UserID, "scoped register", 1); e != nil {
			return z, e
		}
		return domain.ScanJSON[Dividends](tx.QueryRow(ctx, `WITH authorized AS (`+authorizedDividends+`),scoped AS(SELECT * FROM authorized WHERE nullif($2,'')::uuid IS NULL OR department_id=nullif($2,'')::uuid),page AS(SELECT * FROM scoped WHERE nullif($3,'')::uuid IS NULL OR id>nullif($3,'')::uuid ORDER BY id LIMIT $4),totals AS(SELECT currency,sum(amount) total FROM scoped GROUP BY currency) SELECT jsonb_build_object('items',(SELECT coalesce(jsonb_agg(`+dividendJSON+` ORDER BY d.id),'[]') FROM page d),'totals',(SELECT coalesce(jsonb_agg(jsonb_build_object('currency',currency,'amount',total::text) ORDER BY currency),'[]') FROM totals))`, a.UserID, q.DepartmentID, q.Cursor, q.limit()))
	})
}
func DividendDetail(ctx context.Context, s *domain.Store, a core.Actor, id string) (Dividend, error) {
	return domain.Run(ctx, s, a, dividendActors, func(tx pgx.Tx) (Dividend, error) {
		var z Dividend
		if e := dividendSubject(ctx, tx, a); e != nil {
			return z, e
		}
		d, e := domain.ScanJSON[Dividend](tx.QueryRow(ctx, `SELECT `+dividendJSON+` FROM (`+authorizedDividends+`) d WHERE d.id=$2`, a.UserID, id))
		if e != nil {
			return z, e
		}
		return d, domain.Audit(ctx, tx, a, "finance.view_dividend", "dividend", d.ID, "scoped evidence access", 1)
	})
}
