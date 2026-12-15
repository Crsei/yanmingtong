//go:build integration

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"yanmingtong/backend/internal/acquisition"
)

func TestB1PromotionDrafts(t *testing.T) {
	g := endpoint(t)
	dept := "D" + strings.ToUpper(nonce(t)[:8])
	owner := provision(t, g, dept, "blogger")
	other := provision(t, g, dept, "blogger")
	academic := owner.addRole(t, g, dept, "academic")
	away := owner.addRole(t, g, dept+"B", "blogger")
	const drafts = "/blogger/promotion-drafts"
	id := uuid.NewString()
	path := drafts + "/" + id
	publishPath := path + "/publish"

	var photo bytes.Buffer
	must(t, png.Encode(&photo, image.NewGray(image.Rect(0, 0, 3, 2))))
	sum := sha256.Sum256(photo.Bytes())
	file := map[string]any{"departmentId": owner.dept, "resourceId": owner.UserID, "purpose": "promotion_image", "filename": "cover.png", "size": photo.Len(), "contentType": "application/pdf", "sha256": hex.EncodeToString(sum[:])}
	owner.call(t, "POST", "/uploads", file, idKey(nonce(t)), 422)
	file["contentType"] = "image/png"
	other.call(t, "POST", "/uploads", file, idKey(nonce(t)), 404)
	academic.call(t, "POST", "/uploads", file, idKey(nonce(t)), 404)
	ticket := decodeB1[originalTicket](t, owner.call(t, "POST", "/uploads", file, idKey(nonce(t)), 201))
	access := "/files/" + ticket.ID + "/access"
	finish := "/uploads/" + ticket.ID + "/complete"
	in := acquisition.PromotionDraftInput{Topic: "定稿之前", Script: "第一段\n第二段", ImageIDs: []string{ticket.ID}}
	owner.call(t, "PUT", path, in, nil, 404)
	owner.call(t, "GET", path, nil, nil, 404)
	owner.call(t, "GET", access, nil, nil, 404)
	req, err := http.NewRequestWithContext(t.Context(), "PUT", ticket.URL, bytes.NewReader(photo.Bytes()))
	must(t, err)
	for k, v := range ticket.Headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("upload failed: %d", res.StatusCode)
	}
	other.call(t, "POST", finish, nil, nil, 404)
	owner.call(t, "POST", finish, nil, nil, 200)
	if !bytes.Equal(owner.call(t, "GET", access, nil, nil, 200).data, photo.Bytes()) {
		t.Fatal("wrong private image")
	}
	for _, m := range []member{other, away, academic} {
		m.call(t, "GET", access, nil, nil, 404)
	}
	other.call(t, "PUT", drafts+"/"+uuid.NewString(), in, nil, 404)

	for range 2 {
		d := decodeB1[acquisition.PromotionDraft](t, owner.call(t, "PUT", path, in, nil, 200))
		if d.ID != id || d.Version != 1 || d.PromotionID != "" || len(d.History) != 1 || d.History[0].Action != "create" {
			t.Fatal("initial retry changed the draft")
		}
	}
	publish := acquisition.PromotionPublishInput{ExpectedVersion: 1, Confirmed: true}
	for _, m := range []member{other, away} {
		if rows := pageB1[acquisition.PromotionDraftSummary](t, m, drafts); len(rows.Items) != 0 {
			t.Fatal("foreign manuscript listed")
		}
		m.call(t, "GET", path, nil, nil, 404)
		m.call(t, "PUT", path, in, nil, 404)
		m.call(t, "POST", publishPath, publish, nil, 404)
	}
	academic.call(t, "GET", path, nil, nil, 403)
	academic.call(t, "PUT", path, in, nil, 403)
	academic.call(t, "POST", publishPath, publish, nil, 403)
	owner.call(t, "POST", publishPath, publish, nil, 422)
	ref := acquisition.ReferralInput{WechatName: "小鱼", GroupedAt: time.Now().UTC(), Direction: "设计", Intention: "了解课程", Source: "图文", UnitPrice: "10", Currency: "CNY", PromotionID: id}
	owner.call(t, "POST", "/blogger/leads", ref, nil, 404)

	in.ExpectedVersion = 1
	in.DraftPublication = acquisition.DraftPublication{Platform: "专栏", Account: "设计学院", URL: "https://user:pass@example.invalid/post/1", Notes: "仅登记链接"}
	owner.call(t, "PUT", path, in, nil, 200)
	publish.ExpectedVersion = 2
	owner.call(t, "POST", publishPath, publish, nil, 422)
	in.URL = "https://example.invalid/post/1"
	owner.call(t, "PUT", path, in, nil, 409)
	in.ExpectedVersion = 2
	in.Topic = "最终选题"
	in.Script = strings.Repeat("正文", 3000)
	for range 2 {
		owner.call(t, "PUT", path, in, nil, 200)
	}
	owner.call(t, "POST", publishPath, publish, nil, 409)
	if p := pageB1[acquisition.Promotion](t, owner, "/blogger/promotions"); len(p.Items) != 0 {
		t.Fatal("draft leaked into attribution pool")
	}
	failed := in
	failed.ExpectedVersion = 3
	failed.ImageIDs = []string{uuid.NewString()}
	owner.call(t, "PUT", path, failed, nil, 404)
	d := decodeB1[acquisition.PromotionDraft](t, owner.call(t, "GET", path, nil, nil, 200))
	if d.Version != 3 || d.Script != in.Script || len(d.ImageIDs) != 1 || d.ImageIDs[0] != ticket.ID || len(d.History) != 3 {
		t.Fatal("lost content or partial failed save")
	}
	publish.ExpectedVersion = 3
	publish.Confirmed = false
	owner.call(t, "POST", publishPath, publish, nil, 422)
	publish.Confirmed = true

	// Both clients submit the same saved version before either reads a receipt.
	start := make(chan struct{})
	results := make(chan signOutcome, 2)
	for range 2 {
		r := owner.request(t, "POST", publishPath, publish, nil)
		go func() {
			<-start
			resp, e := owner.Do(r)
			if e != nil {
				results <- signOutcome{err: e}
				return
			}
			defer resp.Body.Close()
			var body json.RawMessage
			e = json.NewDecoder(resp.Body).Decode(&body)
			results <- signOutcome{code: resp.StatusCode, body: body, err: e}
		}()
	}
	close(start)
	var promotionID string
	for range 2 {
		out := <-results
		must(t, out.err)
		if out.code != 200 {
			t.Fatalf("concurrent registration: %d", out.code)
		}
		var saved acquisition.PromotionDraft
		must(t, json.Unmarshal(out.body, &saved))
		if saved.PromotionID == "" || promotionID != "" && promotionID != saved.PromotionID || saved.Version != 4 || len(saved.History) != 4 || saved.History[0].Action != "publish" {
			t.Fatal("registration did not converge on one publish action")
		}
		promotionID = saved.PromotionID
	}
	in.ExpectedVersion = 4
	in.Topic = "不能覆盖已发布事实"
	owner.call(t, "PUT", path, in, nil, 409)
	publish.ExpectedVersion = 4
	owner.call(t, "POST", publishPath, publish, nil, 409)
	rows := pageB1[acquisition.Promotion](t, owner, "/blogger/promotions")
	if len(rows.Items) != 1 || rows.Items[0].ID != promotionID || rows.Items[0].URL != in.URL || rows.Items[0].Account != in.Account {
		t.Fatal("published record missing, duplicated or altered")
	}
	ref.PromotionID = promotionID
	other.call(t, "POST", "/blogger/leads", ref, nil, 404)
	linked := decodeB1[acquisition.Referral](t, owner.call(t, "POST", "/blogger/leads", ref, nil, 201))
	if linked.PromotionID != promotionID {
		t.Fatal("referral lost promotion provenance")
	}
}
