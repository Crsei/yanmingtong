package acquisition

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

const promotionColumns = `id::text,platform,account,url,notes,created_at`

func scanPromotion(row pgx.Row) (Promotion, error) {
	var p Promotion
	err := row.Scan(&p.ID, &p.Platform, &p.Account, &p.URL, &p.Notes, &p.CreatedAt)
	return p, err
}

func (s *Service) CreatePromotion(ctx context.Context, a core.Actor, input PromotionInput) (Promotion, error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (Promotion, error) {
		return registerPromotion(ctx, tx, a, input)
	})
}

func registerPromotion(ctx context.Context, tx pgx.Tx, a core.Actor, input PromotionInput) (Promotion, error) {
	if err := validatePromotion(input); err != nil {
		return Promotion{}, err
	}
	p, err := scanPromotion(tx.QueryRow(ctx, `INSERT INTO acq_promotions(department_id,blogger_id,platform,account,url,notes)
   VALUES($1,$2,$3,$4,$5,$6) RETURNING `+promotionColumns, a.DepartmentID, a.UserID, input.Platform, input.Account, input.URL, input.Notes))
	if err != nil {
		return Promotion{}, err
	}
	return p, core.Audit(ctx, tx, a, "promotion.create", "promotion", p.ID, "登记宣发记录", 1)
}

func (s *Service) Promotions(ctx context.Context, a core.Actor, q PageQuery) (Page[Promotion], error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (Page[Promotion], error) {
		return readLeadPage(ctx, tx, q, `SELECT `+promotionColumns+` FROM acq_promotions
   WHERE department_id=$3 AND blogger_id=$4 AND id>$1 ORDER BY id LIMIT $2`, func(row pgx.CollectableRow) (Promotion, error) { return scanPromotion(row) }, func(p Promotion) string { return p.ID }, a.DepartmentID, a.UserID)
	})
}

const referralColumns = `r.id::text,r.wechat_name,r.customer_name,r.grouped_at,r.direction,r.intention,r.source,trim_scale(r.unit_price)::text,r.currency,coalesce(r.promotion_id::text,'')`

func scanReferral(row pgx.Row) (Referral, error) {
	var r Referral
	err := row.Scan(&r.ID, &r.WechatName, &r.CustomerName, &r.GroupedAt, &r.Direction, &r.Intention, &r.Source, &r.UnitPrice, &r.Currency, &r.PromotionID, &r.Signed)
	return r, err
}

func (s *Service) CreateReferral(ctx context.Context, a core.Actor, in ReferralInput) (Referral, error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (Referral, error) {
		if err := validateReferral(in); err != nil {
			return Referral{}, err
		}
		if in.PromotionID != "" {
			var allowed int
			err := tx.QueryRow(ctx, `SELECT 1 FROM acq_promotions WHERE id=$1 AND department_id=$2 AND blogger_id=$3 FOR KEY SHARE`, in.PromotionID, a.DepartmentID, a.UserID).Scan(&allowed)
			if err != nil {
				return Referral{}, leadScopedError(err)
			}
		}
		r, err := scanReferral(tx.QueryRow(ctx, `INSERT INTO acq_referrals AS r(department_id,blogger_id,promotion_id,wechat_name,customer_name,grouped_at,direction,intention,source,unit_price,currency)
   VALUES($1,$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10::text::numeric,$11) RETURNING `+referralColumns+`,false`, a.DepartmentID, a.UserID, in.PromotionID, in.WechatName, in.CustomerName, in.GroupedAt, in.Direction, in.Intention, in.Source, in.UnitPrice, in.Currency))
		if err != nil {
			return Referral{}, err
		}
		return r, core.Audit(ctx, tx, a, "referral.create", "referral", r.ID, "登记获客记录", 1)
	})
}

func (s *Service) Referrals(ctx context.Context, a core.Actor, q PageQuery) (Page[Referral], error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (Page[Referral], error) {
		return readLeadPage(ctx, tx, q, `SELECT `+referralColumns+`,EXISTS(SELECT 1 FROM acq_leads l JOIN acq_contracts c ON c.lead_id=l.id WHERE l.referral_id=r.id)
   FROM acq_referrals r WHERE r.department_id=$3 AND r.blogger_id=$4 AND r.id>$1 ORDER BY r.id LIMIT $2`, func(row pgx.CollectableRow) (Referral, error) { return scanReferral(row) }, func(r Referral) string { return r.ID }, a.DepartmentID, a.UserID)
	})
}

func (s *Service) Offers(ctx context.Context, a core.Actor, search string, q PageQuery) (Page[ReferralOffer], error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Page[ReferralOffer], error) {
		if !optionalLeadText(search, leadShort) {
			return Page[ReferralOffer]{}, invalid("q")
		}
		return readLeadPage(ctx, tx, q, `SELECT r.id::text,r.wechat_name,r.customer_name,r.direction,r.source,r.intention,r.grouped_at
   FROM acq_referrals r WHERE r.department_id=$3 AND r.id>$1 AND ($4='' OR r.wechat_name=$4 OR r.customer_name=$4)
   AND NOT EXISTS(SELECT 1 FROM acq_leads l WHERE l.referral_id=r.id) ORDER BY r.id LIMIT $2`, func(row pgx.CollectableRow) (ReferralOffer, error) {
			var r ReferralOffer
			err := row.Scan(&r.ID, &r.WechatName, &r.CustomerName, &r.Direction, &r.Source, &r.Intention, &r.GroupedAt)
			return r, err
		}, func(r ReferralOffer) string { return r.ID }, a.DepartmentID, search)
	})
}

// Lock the department's referral before inspecting the unique attribution. A second
// claimant sees the committed winner even if both selected the same sales offer.
func lockUnclaimedReferral(ctx context.Context, tx pgx.Tx, departmentID, id string) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM acq_referrals WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, departmentID).Scan(&n); err != nil {
		return leadScopedError(err)
	}
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM acq_leads WHERE referral_id=$1)`, id).Scan(&used); err != nil {
		return err
	}
	if used {
		return conflict("referral_claimed", "该获客记录已有归属")
	}
	return nil
}
