//go:build integration

package integration_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/publishing"
)

func b5cWebhook(t *testing.T, b *browser, ev map[string]any, secret string, stamp int64, want int) {
	t.Helper()
	raw, e := json.MarshalIndent(ev, "", "  ")
	must(t, e)
	ts := strconv.FormatInt(stamp, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%s.", ts)
	mac.Write(raw)
	r, e := http.NewRequest("POST", b.origin+"/api/v1/public/payments/stripe", bytes.NewReader(raw))
	must(t, e)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Stripe-Signature", "t="+ts+",v1="+hex.EncodeToString(mac.Sum(nil)))
	resp, e := b.Do(r)
	must(t, e)
	defer resp.Body.Close()
	data, e := io.ReadAll(resp.Body)
	must(t, e)
	if resp.StatusCode != want {
		t.Fatalf("webhook status %d want %d: %s", resp.StatusCode, want, data)
	}
}
func TestB5CCommerce(t *testing.T) {
	db := b5cPool(t)
	secret := "whsec_" + nonce(t)
	sk := "sk_test_" + nonce(t)
	pk := "pk_test_" + nonce(t)
	t.Setenv("B5_STRIPE_MODE", "test")
	t.Setenv("B5_STRIPE_WEBHOOK_SECRET", secret)
	t.Setenv("B5_STRIPE_SECRET_KEY", sk)
	t.Setenv("B5_STRIPE_PUBLISHABLE_KEY", pk)
	g := endpoint(t)
	dept := "P" + strings.ToUpper(nonce(t)[:10])
	ed := provision(t, g, dept, "editor")
	guest := provision(t, g, dept, "guest")
	other := provision(t, g, dept, "guest")
	anon := newBrowser(t, g)
	f := b5cSourceFixture(t, db, ed, "material")
	cand := f.candidate(t)
	var asset string
	must(t, db.QueryRow(t.Context(), `INSERT INTO pub_assets(department_id,name,data,approval_ref) VALUES($1,'study-note.txt',$2,'isolated fixture') RETURNING id::text`, ed.dept, []byte("not-public-attachment")).Scan(&asset))
	f.publish(t, cand, f.review(t, cand, &asset), 0)
	unpaidBody := "/resources/" + f.resource + "/content"
	attachment := "/resources/" + f.resource + "/attachment"
	guest.call(t, "GET", unpaidBody, nil, nil, 404)
	guest.call(t, "GET", attachment, nil, nil, 404)
	pub := anon.call(t, "GET", "/public/opportunities/"+f.resource+"/preview", nil, nil, 200)
	if bytes.Contains(pub.data, []byte("not-public-attachment")) || bytes.Contains(pub.data, []byte(cand.Body)) || bytes.Contains(pub.data, []byte(asset)) {
		t.Fatal("anonymous preview leaked material")
	}
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, _, ok := r.BasicAuth()
		e := r.ParseForm()
		oid := r.PostForm.Get("metadata[order_id]")
		if e != nil || !ok || auth != sk || r.Method != "POST" || r.URL.Path != "/v1/payment_intents" || r.Header.Get("Idempotency-Key") != "ymt-pi-"+oid || r.PostForm.Get("amount") != "1700" || r.PostForm.Get("currency") != "usd" {
			http.Error(w, "provider request mismatch", 400)
			return
		}
		pi := "pi_" + oid
		_ = json.NewEncoder(w).Encode(map[string]any{"id": pi, "object": "payment_intent", "amount": 1700, "currency": "usd", "client_secret": pi + "_secret_fixture", "livemode": false, "metadata": map[string]string{"order_id": oid}})
	}))
	t.Cleanup(provider.Close)
	pay := publishing.Stripe{HTTP: &http.Client{Transport: b5cRoute{"api.stripe.com", provider}}, Mode: "test", Secret: sk, Public: pk, WebhookSecret: secret}
	store := &domain.Store{DB: db}
	actor := core.Actor{UserID: guest.UserID, BindingID: guest.grant, DepartmentID: guest.dept, Role: "guest"}
	offer := func(seconds int, available bool) string {
		var id string
		must(t, db.QueryRow(t.Context(), `INSERT INTO pub_offers(product,version,title,amount,currency,duration_seconds,refund_policy,approval_ref,available,resources) VALUES($1,1,'fixture pass',1700,'usd',$2,'revoke_any','isolated only',$3,ARRAY[$4::uuid]) RETURNING id::text`, nonce(t), seconds, available, f.resource).Scan(&id))
		return id
	}
	invalid := offer(3600, false)
	guest.call(t, "POST", "/guest/orders", publishing.OrderInput{OfferID: invalid}, idKey(nonce(t)), 404)
	valid := offer(7200, true)
	checkout := func(id string) publishing.Order {
		key := nonce(t)
		in := publishing.OrderInput{OfferID: id}
		o, e := pay.Checkout(t.Context(), store, actor, in, key)
		must(t, e)
		wire := decodeB1[publishing.Order](t, guest.call(t, "POST", "/guest/orders", in, idKey(key), 200))
		if wire.ID != o.ID || wire.Amount != 1700 || wire.Currency != "usd" || wire.ClientSecret != "pi_"+o.ID+"_secret_fixture" || wire.PublishableKey != pk {
			t.Fatal("order snapshot/replay mismatch")
		}
		return o
	}
	o := checkout(valid)
	guest.call(t, "GET", unpaidBody, nil, nil, 404)
	ev := func(order publishing.Order, paid bool, created int64) map[string]any {
		kind, obj := "payment_intent.succeeded", "payment_intent"
		if !paid {
			kind, obj = "charge.refunded", "charge"
		}
		data := map[string]any{"id": "pi_" + order.ID, "object": obj, "livemode": false, "amount": 1700, "currency": "usd", "status": "succeeded", "metadata": map[string]string{"order_id": order.ID}}
		if paid {
			data["amount_received"] = 1700
		} else {
			data["id"] = "ch_" + order.ID
			data["paid"] = true
			data["amount_refunded"] = 1700
			data["payment_intent"] = "pi_" + order.ID
		}
		return map[string]any{"id": "evt_" + nonce(t), "object": "event", "type": kind, "created": created, "livemode": false, "data": map[string]any{"object": data}}
	}
	object := func(v map[string]any) map[string]any { return v["data"].(map[string]any)["object"].(map[string]any) }
	now := time.Now().Unix()
	event := ev(o, true, now)
	b5cWebhook(t, anon, event, "whsec_not-the-fixture-key", now, 403)
	b5cWebhook(t, anon, event, secret, now-601, 403)
	bad := ev(o, true, now)
	object(bad)["amount"], object(bad)["amount_received"] = 1900, 1900
	b5cWebhook(t, anon, bad, secret, now, 409)
	bad = ev(o, true, now)
	object(bad)["currency"] = "eur"
	b5cWebhook(t, anon, bad, secret, now, 409)
	bad = ev(o, true, now)
	object(bad)["id"] = "pi_wrong"
	b5cWebhook(t, anon, bad, secret, now, 409)
	bad = ev(o, true, now)
	bad["livemode"] = true
	b5cWebhook(t, anon, bad, secret, now, 422)
	bad = ev(o, true, now)
	object(bad)["status"] = "processing"
	b5cWebhook(t, anon, bad, secret, now, 422)
	guest.call(t, "GET", attachment, nil, nil, 404)
	b5cWebhook(t, anon, event, secret, now, 204)
	list := func() []publishing.Entitlement {
		return decodeB1[[]publishing.Entitlement](t, guest.call(t, "GET", "/guest/entitlements", nil, nil, 200))
	}
	grants := list()
	if len(grants) != 1 || grants[0].OrderID != o.ID || !grants[0].EndsAt.Equal(time.Unix(now+7200, 0)) {
		t.Fatal("verified grant period incorrect")
	}
	b5cWebhook(t, anon, event, secret, now, 204)
	b5cWebhook(t, anon, ev(o, true, now+1), secret, now, 204)
	grants = list()
	if len(grants) != 1 || !grants[0].EndsAt.Equal(time.Unix(now+7200, 0)) {
		t.Fatal("duplicate payment extended access")
	}
	if got := decodeB1[publishing.Attachment](t, guest.call(t, "GET", attachment, nil, nil, 200)); string(got.Data) != "not-public-attachment" {
		t.Fatal("paid guest received wrong bytes")
	}
	if got := decodeB1[publishing.Content](t, guest.call(t, "GET", unpaidBody, nil, nil, 200)); got.Body != cand.Body {
		t.Fatal("paid content mismatch")
	}
	other.call(t, "GET", unpaidBody, nil, nil, 404)
	other.call(t, "GET", attachment, nil, nil, 404)
	refund := ev(o, false, now)
	b5cWebhook(t, anon, refund, secret, now, 204)
	b5cWebhook(t, anon, refund, secret, now, 204)
	if !list()[0].Revoked {
		t.Fatal("verified refund not recorded")
	}
	guest.call(t, "GET", attachment, nil, nil, 404)
	guest.call(t, "GET", unpaidBody, nil, nil, 404)
	older := checkout(valid)
	b5cWebhook(t, anon, ev(older, false, now), secret, now, 204)
	b5cWebhook(t, anon, ev(older, true, now), secret, now, 204)
	guest.call(t, "GET", attachment, nil, nil, 404)
	short := checkout(offer(1, true))
	b5cWebhook(t, anon, ev(short, true, now-3), secret, now, 204)
	var expired bool
	for _, grant := range list() {
		if grant.OrderID == older.ID {
			t.Fatal("late payment granted a refunded order")
		}
		if grant.OrderID == short.ID {
			expired = !grant.Revoked && grant.EndsAt.Equal(time.Unix(now-2, 0))
		}
	}
	if !expired {
		t.Fatal("short purchase did not create the expected expired entitlement")
	}
	guest.call(t, "GET", attachment, nil, nil, 404)
	guest.call(t, "GET", unpaidBody, nil, nil, 404)
}
