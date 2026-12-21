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

const dividendDepartments = `SELECT p.id,p.name,p.code FROM departments p JOIN fin_dividend_grants g
 ON g.user_id=$1 AND (g.department_id IS NULL OR g.department_id=p.id)`
const dividendJSON = `jsonb_strip_nulls(jsonb_build_object('id',d.id,'departmentId',d.department_id,
 'departmentName',d.name,'currency',d.currency,'amount',d.amount::text,'settledOn',d.settled_on))`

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
		return core.Fail(403, "dividend_grant_required", "当前账号没有具名分红授权。财务和部门负责人岗位不自动获得该权限。")
	}
	return nil
}
func DividendRegister(ctx context.Context, s *domain.Store, a core.Actor, q Filter, settled *bool) (Dividends, error) {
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
		// Keep evidence references behind the separately audited detail read.
		return domain.ScanJSON[Dividends](tx.QueryRow(ctx, `WITH permitted AS (`+dividendDepartments+`),
 scoped AS (
  SELECT f.id,f.department_id,p.name,f.currency,f.amount,f.settled_on
  FROM fin_dividends f JOIN permitted p ON p.id=f.department_id
  WHERE (nullif($2,'')::uuid IS NULL OR f.department_id=nullif($2,'')::uuid)
    AND ($5::boolean IS NULL OR (f.settled_on IS NOT NULL)=$5)
 ), page AS (
  SELECT * FROM scoped WHERE nullif($3,'')::uuid IS NULL OR id>nullif($3,'')::uuid ORDER BY id LIMIT $4
 ), totals AS (
  SELECT currency,count(*) n,sum(amount) total,coalesce(sum(amount) FILTER (WHERE settled_on IS NOT NULL),0) paid
  FROM scoped GROUP BY currency
 ) SELECT jsonb_build_object(
 'departments',(SELECT coalesce(jsonb_agg(p ORDER BY p.name,p.code),'[]') FROM permitted p),
 'items',(SELECT coalesce(jsonb_agg(`+dividendJSON+` ORDER BY d.id),'[]') FROM page d),
 'totals',(SELECT coalesce(jsonb_agg(jsonb_build_object('currency',currency,'count',n,'amount',total::text,
 'settled',paid::text,'unsettled',(total-paid)::text) ORDER BY currency),'[]') FROM totals))`,
			a.UserID, q.DepartmentID, q.Cursor, q.limit(), settled))
	})
}
func DividendDetail(ctx context.Context, s *domain.Store, a core.Actor, id string) (Dividend, error) {
	return domain.Run(ctx, s, a, dividendActors, func(tx pgx.Tx) (Dividend, error) {
		var z Dividend
		if e := dividendSubject(ctx, tx, a); e != nil {
			return z, e
		}
		d, e := domain.ScanJSON[Dividend](tx.QueryRow(ctx, `SELECT `+dividendJSON+` || jsonb_build_object('evidenceRef',d.evidence_ref)
 FROM (SELECT f.*,p.name FROM fin_dividends f JOIN (`+dividendDepartments+`) p ON p.id=f.department_id WHERE f.id=$2) d`, a.UserID, id))
		if e != nil {
			return z, e
		}
		return d, domain.Audit(ctx, tx, a, "finance.view_dividend", "dividend", d.ID, "scoped evidence access", 1)
	})
}
