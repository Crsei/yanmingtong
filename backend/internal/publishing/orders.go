package publishing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type GuestResource struct {
	ID        string `json:"id"`
	Available bool   `json:"available"`
	Listed    bool   `json:"listed"`
	Title     string `json:"title,omitempty"`
	Kind      string `json:"kind,omitempty"`
}

type GuestOffer struct {
	Offer
	Items         []GuestResource `json:"items"`
	LatestOrderID string          `json:"latestOrderId,omitempty"`
	Renewable     bool            `json:"renewable"`
}

type GuestEntitlement struct {
	Entitlement
	Title      string          `json:"title"`
	Items      []GuestResource `json:"items"`
	Accessible bool            `json:"accessible"`
}

type GuestOrder struct {
	ID              string          `json:"id"`
	OfferID         string          `json:"offerId"`
	Title           string          `json:"title"`
	Amount          int64           `json:"amount"`
	Currency        string          `json:"currency"`
	DurationSeconds int64           `json:"durationSeconds"`
	Items           []GuestResource `json:"items"`
	CreatedAt       time.Time       `json:"createdAt"`
	StartsAt        *time.Time      `json:"startsAt,omitempty"`
	EndsAt          *time.Time      `json:"endsAt,omitempty"`
	Status          string          `json:"status"`
	CanResume       bool            `json:"canResume"`
}

// The offer scopes resource IDs, not permission to see unlisted publication metadata.
// Preserve snapshot order even when a resource has been withdrawn.
const resourceItems = `(SELECT json_agg(json_build_object('id', r.id, 'available', l.id IS NOT NULL,
 'listed', coalesce(l.public_listed,false), 'title', CASE WHEN l.public_listed OR r.accessible THEN l.title END,
 'kind', CASE WHEN l.public_listed OR r.accessible THEN l.kind END) ORDER BY r.position)
 FROM (SELECT id,position,`
const offerItems = resourceItems + `false accessible FROM unnest(f.resources) WITH ORDINALITY x(id,position)) r LEFT JOIN pub_live l ON l.id=r.id) items`
const modeMatches = `($2 IN ('test','live') AND o.live_mode=($2='live'))`
const accessible = `(` + modeMatches + ` AND x.order_id IS NULL AND e.starts_at<=now() AND now()<e.ends_at)`
const orderItems = resourceItems + accessible + ` accessible FROM unnest(o.resources) WITH ORDINALITY u(id,position)) r LEFT JOIN pub_live l ON l.id=r.id) items`

func Offers(ctx context.Context, s *domain.Store, a core.Actor, p Page, resourceID, offerID string) ([]GuestOffer, error) {
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) ([]GuestOffer, error) {
		return list[GuestOffer](ctx, tx, `SELECT f.id,f.title,f.product,f.version,f.amount,f.currency,f.duration_seconds "durationSeconds",f.resources,`+offerItems+`,
		 o.id "latestOrderId",coalesce(e.ends_at<=now() AND x.order_id IS NULL AND `+modeMatches+`,false) renewable
		 FROM pub_offers f LEFT JOIN LATERAL (SELECT id,live_mode FROM pub_orders WHERE binding_id=$1 AND offer_id=f.id ORDER BY created_at DESC,id DESC LIMIT 1) o ON true
		 LEFT JOIN pub_entitlements e ON e.order_id=o.id LEFT JOIN pub_revocations x ON x.order_id=o.id
		 WHERE f.available AND NOT EXISTS(SELECT FROM unnest(f.resources) r WHERE NOT EXISTS(SELECT FROM pub_live l WHERE l.id=r))
		 AND ($3='' OR f.id>NULLIF($3,'')::uuid) AND ($4='' OR NULLIF($4,'')::uuid=ANY(f.resources)) AND ($5='' OR f.id=NULLIF($5,'')::uuid)
		 ORDER BY f.id LIMIT $6`, a.BindingID, stripeEnv().Mode, p.After, resourceID, offerID, p.Limit)
	})
}

func Entitlements(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]GuestEntitlement, error) {
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) ([]GuestEntitlement, error) {
		return list[GuestEntitlement](ctx, tx, `SELECT o.id "orderId",o.offer_id "offerId",o.resources,e.starts_at "startsAt",e.ends_at "endsAt",
		 x.order_id IS NOT NULL revoked,f.title,`+accessible+` accessible,`+orderItems+`
		 FROM pub_orders o JOIN pub_offers f ON f.id=o.offer_id JOIN pub_entitlements e ON e.order_id=o.id LEFT JOIN pub_revocations x ON x.order_id=o.id
		 WHERE o.binding_id=$1 AND ($3='' OR o.id>NULLIF($3,'')::uuid) ORDER BY o.id LIMIT $4`, a.BindingID, stripeEnv().Mode, p.After, p.Limit)
	})
}

// Delivery order is not payment order. Revocations and verified grants dominate
// transient events. Canceled intents cannot be retried, even after a late failure.
const orderJoins = ` JOIN pub_offers f ON f.id=o.offer_id LEFT JOIN pub_entitlements e ON e.order_id=o.id
 LEFT JOIN pub_revocations x ON x.order_id=o.id LEFT JOIN LATERAL (
 SELECT kind FROM pub_payment_events WHERE order_id=o.id
 ORDER BY (kind='payment_intent.canceled') DESC,provider_created DESC,received_at DESC,id DESC LIMIT 1
 ) ev ON true `
const payableOrder = `(e.order_id IS NULL AND x.order_id IS NULL AND f.available
 AND (ev.kind IS NULL OR ev.kind='payment_intent.payment_failed')
 AND NOT EXISTS(SELECT FROM unnest(o.resources) r WHERE NOT EXISTS(SELECT FROM pub_live l WHERE l.id=r)))`
const guestOrderSelect = `SELECT o.id,o.offer_id "offerId",f.title,o.amount,o.currency,o.duration_seconds "durationSeconds",o.created_at "createdAt",
 e.starts_at "startsAt",e.ends_at "endsAt",` + orderItems + `,
 CASE WHEN x.order_id IS NOT NULL THEN 'revoked'
 WHEN e.ends_at<=now() THEN 'expired' WHEN e.starts_at>now() THEN 'scheduled'
 WHEN e.order_id IS NOT NULL THEN CASE WHEN ` + modeMatches + ` THEN 'paid' ELSE 'unavailable' END
 WHEN ev.kind='payment_intent.canceled' THEN 'canceled'
 WHEN ev.kind='payment_intent.processing' THEN 'processing'
 WHEN ev.kind='payment_intent.payment_failed' THEN 'failed' ELSE 'pending' END status,
 ($3::boolean AND ` + modeMatches + ` AND ` + payableOrder + ` AND (o.client_secret IS NOT NULL OR o.created_at>now()-interval '23 hours')) "canResume"
 FROM pub_orders o ` + orderJoins + ` WHERE o.binding_id=$1 `

func Orders(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]GuestOrder, error) {
	channel := stripeEnv()
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) ([]GuestOrder, error) {
		return list[GuestOrder](ctx, tx, guestOrderSelect+` AND ($4='' OR (o.created_at,o.id)<(SELECT created_at,id FROM pub_orders WHERE binding_id=$1 AND id=NULLIF($4,'')::uuid))
		 ORDER BY o.created_at DESC,o.id DESC LIMIT $5`, a.BindingID, channel.Mode, channel.enabled(), p.After, p.Limit)
	})
}

func OrderStatus(ctx context.Context, s *domain.Store, a core.Actor, id string) (GuestOrder, error) {
	channel := stripeEnv()
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) (GuestOrder, error) {
		return domain.ScanJSON[GuestOrder](tx.QueryRow(ctx, `SELECT row_to_json(item) FROM (`+guestOrderSelect+` AND o.id=$4) item`, a.BindingID, channel.Mode, channel.enabled(), id))
	})
}

func ResumeOrder(ctx context.Context, s *domain.Store, a core.Actor, id string) (Order, error) {
	type intent struct{ offerID, key string }
	existing, err := domain.Run(ctx, s, a, guests, func(tx pgx.Tx) (intent, error) {
		var in intent
		err := tx.QueryRow(ctx, `SELECT offer_id::text,request_key FROM pub_orders WHERE binding_id=$1 AND id=$2`, a.BindingID, id).Scan(&in.offerID, &in.key)
		return in, err
	})
	if err != nil {
		return Order{}, err
	}
	return Checkout(ctx, s, a, OrderInput{OfferID: existing.offerID}, existing.key)
}
