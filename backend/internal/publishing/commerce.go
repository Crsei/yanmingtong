package publishing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

func Offers(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]Offer, error) {
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) ([]Offer, error) {
		return list[Offer](ctx, tx, `SELECT id,title,product,version,amount,currency,duration_seconds "durationSeconds",resources FROM pub_offers f WHERE available AND NOT EXISTS(SELECT FROM unnest(f.resources) x WHERE NOT EXISTS(SELECT FROM pub_live l WHERE l.id=x)) AND ($1='' OR id>NULLIF($1,'')::uuid) ORDER BY id LIMIT $2`, p.After, p.Limit)
	})
}
func Entitlements(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]Entitlement, error) {
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) ([]Entitlement, error) {
		return list[Entitlement](ctx, tx, `SELECT o.id "orderId",o.offer_id "offerId",o.resources,e.starts_at "startsAt",e.ends_at "endsAt",x.order_id IS NOT NULL revoked FROM pub_orders o JOIN pub_entitlements e ON e.order_id=o.id LEFT JOIN pub_revocations x ON x.order_id=o.id WHERE o.binding_id=$1 AND ($2='' OR o.id>NULLIF($2,'')::uuid) ORDER BY o.id LIMIT $3`, a.BindingID, p.After, p.Limit)
	})
}

type Stripe struct {
	HTTP                                *http.Client
	Mode, Secret, Public, WebhookSecret string
}

func stripeEnv() Stripe {
	return Stripe{providerHTTP, os.Getenv("B5_STRIPE_MODE"), os.Getenv("B5_STRIPE_SECRET_KEY"), os.Getenv("B5_STRIPE_PUBLISHABLE_KEY"), os.Getenv("B5_STRIPE_WEBHOOK_SECRET")}
}
func (p Stripe) enabled() bool {
	return (p.Mode == "test" || p.Mode == "live") && strings.HasPrefix(p.Secret, "sk_"+p.Mode+"_") && strings.HasPrefix(p.Public, "pk_"+p.Mode+"_") && strings.HasPrefix(p.WebhookSecret, "whsec_") && len(p.WebhookSecret) > 6 && p.HTTP != nil
}
func unavailable() error {
	return core.Fail(503, "payment_unavailable", "Verified payment channel unavailable.")
}
func Checkout(ctx context.Context, s *domain.Store, a core.Actor, in OrderInput, key string) (Order, error) {
	return stripeEnv().Checkout(ctx, s, a, in, key)
}

type reservation struct {
	Order
	Created time.Time
	Live    bool
}

func (p Stripe) Checkout(ctx context.Context, s *domain.Store, a core.Actor, in OrderInput, key string) (Order, error) {
	if !p.enabled() {
		return Order{}, unavailable()
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 {
		return Order{}, domain.Invalid("Idempotency-Key")
	}
	live := p.Mode == "live"
	r, e := domain.Run(ctx, s, a, guests, func(tx pgx.Tx) (reservation, error) {
		var r reservation
		_, e := tx.Exec(ctx, `INSERT INTO pub_orders(binding_id,offer_id,request_key,live_mode,amount,currency,duration_seconds,resources) SELECT $1,id,$2,$3,amount,currency,duration_seconds,resources FROM pub_offers f WHERE id=$4 AND available AND NOT EXISTS(SELECT FROM unnest(f.resources) x WHERE NOT EXISTS(SELECT FROM pub_live l WHERE l.id=x)) ON CONFLICT(binding_id,request_key) DO NOTHING`, a.BindingID, key, live, in.OfferID)
		if e != nil {
			return r, e
		}
		e = tx.QueryRow(ctx, `SELECT id::text,offer_id::text,amount,currency,coalesce(client_secret,''),created_at,live_mode FROM pub_orders WHERE binding_id=$1 AND request_key=$2`, a.BindingID, key).Scan(&r.ID, &r.OfferID, &r.Amount, &r.Currency, &r.ClientSecret, &r.Created, &r.Live)
		if e != nil {
			return r, noRow(e)
		}
		if r.OfferID != in.OfferID || r.Live != live {
			return r, domain.Conflict("idempotency_conflict", "Order key is bound to another intent.")
		}
		return r, nil
	})
	if e != nil {
		return Order{}, e
	}
	r.PublishableKey = p.Public
	if r.ClientSecret != "" {
		return r.Order, nil
	}
	if time.Since(r.Created) > 23*time.Hour {
		return Order{}, domain.Conflict("reconciliation_required", "Expired provider retry window; reconcile the existing order.")
	}
	form := url.Values{"amount": {strconv.FormatInt(r.Amount, 10)}, "currency": {r.Currency}, "payment_method_types[]": {"card"}, "metadata[order_id]": {r.ID}}
	req, e := http.NewRequestWithContext(ctx, "POST", "https://api.stripe.com/v1/payment_intents", strings.NewReader(form.Encode()))
	if e != nil {
		return Order{}, e
	}
	req.SetBasicAuth(p.Secret, "")
	req.Header.Set("Stripe-Version", "2024-06-20")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", "ymt-pi-"+r.ID)
	res, e := p.HTTP.Do(req)
	if e != nil {
		return Order{}, unavailable()
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return Order{}, unavailable()
	}
	raw, e := bounded(res.Body, 128<<10)
	if e != nil {
		return Order{}, unavailable()
	}
	var intent stripeObject
	if json.Unmarshal(raw, &intent) != nil || intent.Object != "payment_intent" || !strings.HasPrefix(intent.ID, "pi_") || !strings.HasPrefix(intent.Secret, intent.ID+"_secret_") || intent.Amount != r.Amount || intent.Currency != r.Currency || intent.Live == nil || *intent.Live != live || intent.Metadata.OrderID != r.ID {
		return Order{}, unavailable()
	}
	return domain.Run(ctx, s, a, guests, func(tx pgx.Tx) (Order, error) {
		tag, e := tx.Exec(ctx, `UPDATE pub_orders SET intent=$3,client_secret=$4 WHERE id=$1 AND binding_id=$2 AND (intent IS NULL OR intent=$3)`, r.ID, a.BindingID, intent.ID, intent.Secret)
		if e != nil {
			return Order{}, e
		}
		if tag.RowsAffected() != 1 {
			return Order{}, domain.Conflict("order_mismatch", "Order intent mismatch.")
		}
		r.ClientSecret = intent.Secret
		return r.Order, nil
	})
}

type stripeObject struct {
	ID       string `json:"id"`
	Object   string `json:"object"`
	Secret   string `json:"client_secret"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Live     *bool  `json:"livemode"`
	Metadata struct {
		OrderID string `json:"order_id"`
	} `json:"metadata"`
	Status        string `json:"status"`
	Received      int64  `json:"amount_received"`
	PaymentIntent string `json:"payment_intent"`
	Refunded      int64  `json:"amount_refunded"`
	Paid          bool   `json:"paid"`
}

func signed(raw []byte, header, secret string, now time.Time) bool {
	if len(raw) == 0 || len(raw) > 256<<10 || len(header) > 2048 {
		return false
	}
	ts := ""
	var signatures [][]byte
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			if ts != "" {
				return false
			}
			ts = v
		case "v1":
			d, e := hex.DecodeString(v)
			if e == nil && len(d) == sha256.Size {
				signatures = append(signatures, d)
			}
		}
	}
	stamp, e := strconv.ParseInt(ts, 10, 64)
	if e != nil || stamp < now.Unix()-300 || stamp > now.Unix()+300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(raw)
	sum := mac.Sum(nil)
	for _, d := range signatures {
		if hmac.Equal(sum, d) {
			return true
		}
	}
	return false
}
func HandleWebhook(ctx context.Context, s *domain.Store, raw []byte, header string) error {
	return stripeEnv().Webhook(ctx, s, raw, header)
}
func (p Stripe) Webhook(ctx context.Context, s *domain.Store, raw []byte, header string) error {
	if !p.enabled() {
		return unavailable()
	}
	now := time.Now()
	if !signed(raw, header, p.WebhookSecret, now) {
		return core.Fail(403, "invalid_signature", "Invalid payment event signature.")
	}
	var ev struct {
		ID, Type, Object string
		Live             *bool `json:"livemode"`
		Created          int64
		Data             struct{ Object stripeObject }
	}
	if json.Unmarshal(raw, &ev) != nil || ev.Object != "event" || !strings.HasPrefix(ev.ID, "evt_") || len(ev.ID) > 255 || ev.Created <= 0 || ev.Created > now.Unix()+300 || ev.Live == nil || *ev.Live != (p.Mode == "live") {
		return domain.Invalid("event")
	}
	if ev.Type != "payment_intent.succeeded" && ev.Type != "charge.refunded" {
		return nil
	}
	o := ev.Data.Object
	paid := ev.Type == "payment_intent.succeeded"
	intent := o.PaymentIntent
	if paid {
		intent = o.ID
	}
	if uuid.Validate(o.Metadata.OrderID) != nil || o.Live == nil || *o.Live != *ev.Live || !strings.HasPrefix(intent, "pi_") || o.Amount <= 0 || (paid && (o.Object != "payment_intent" || o.Status != "succeeded" || o.Received != o.Amount)) || (!paid && (o.Object != "charge" || !strings.HasPrefix(o.ID, "ch_") || !o.Paid || o.Status != "succeeded" || o.Refunded <= 0 || o.Refunded > o.Amount)) {
		return domain.Invalid("payment")
	}
	digest := sha256.Sum256(raw)
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var amount int64
		var currency string
		var local *string
		var live bool
		var created time.Time
		e := tx.QueryRow(ctx, `SELECT amount,currency,intent,live_mode,created_at FROM pub_orders WHERE id=$1 FOR UPDATE`, o.Metadata.OrderID).Scan(&amount, &currency, &local, &live, &created)
		if errors.Is(e, pgx.ErrNoRows) {
			return domain.NotFound()
		}
		if e != nil {
			return e
		}
		if local == nil || *local != intent || amount != o.Amount || currency != o.Currency || live != *ev.Live || ev.Created < created.Unix()-300 {
			return domain.Conflict("payment_mismatch", "Provider event does not match order.")
		}
		tag, e := tx.Exec(ctx, `INSERT INTO pub_payment_events(id,order_id,kind,provider_created,digest) VALUES($1,$2,$3,to_timestamp($4),$5) ON CONFLICT(id) DO NOTHING`, ev.ID, o.Metadata.OrderID, ev.Type, float64(ev.Created), digest[:])
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			var same bool
			e = tx.QueryRow(ctx, `SELECT order_id=$2 AND digest=$3 FROM pub_payment_events WHERE id=$1`, ev.ID, o.Metadata.OrderID, digest[:]).Scan(&same)
			if e != nil {
				return e
			}
			if !same {
				return domain.Conflict("event_collision", "Event ID already recorded.")
			}
			return nil
		}
		if paid {
			_, e = tx.Exec(ctx, `INSERT INTO pub_entitlements(order_id,starts_at,ends_at,grant_event) SELECT id,to_timestamp($2),to_timestamp($2)+duration_seconds*interval '1 second',$3 FROM pub_orders WHERE id=$1 AND NOT EXISTS(SELECT FROM pub_revocations WHERE order_id=$1) ON CONFLICT DO NOTHING`, o.Metadata.OrderID, float64(ev.Created), ev.ID)
		} else {
			_, e = tx.Exec(ctx, `INSERT INTO pub_revocations(order_id,reason,event_id) VALUES($1,'verified Stripe refund',$2) ON CONFLICT DO NOTHING`, o.Metadata.OrderID, ev.ID)
		}
		return e
	})
}
