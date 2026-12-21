//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/publishing"
)

func TestB5CEditorialFeed(t *testing.T) {
	db := b5cPool(t)
	ctx := t.Context()
	g := endpoint(t)
	dept := "I" + strings.ToUpper(nonce(t)[:10])
	ed := provision(t, g, dept, "editor")
	other := provision(t, g, dept+"X", "editor")
	student := provision(t, g, dept, "student")
	anon := newBrowser(t, g)
	const sources = "/editorial/sources"
	base := "https://source.invalid/" + nonce(t)
	in := publishing.SourceInput{URL: base + "/rss", PolicyRef: "isolated-feed-approval", Kind: "pre_admission", Mode: "feed", PeriodSeconds: 3600, ReminderSeconds: 900}
	student.call(t, "GET", sources, nil, nil, 403)
	student.call(t, "POST", sources, in, nil, 403)
	bad := in
	bad.PolicyRef = " "
	ed.call(t, "POST", sources, bad, nil, 422)
	bad = in
	bad.URL = "https://user@source.invalid/index"
	ed.call(t, "POST", sources, bad, nil, 422)
	feed := decodeB1[publishing.Source](t, ed.call(t, "POST", sources, in, nil, 201))
	if feed.Enabled || feed.Mode != "feed" || feed.MinimumPeriodSeconds != in.PeriodSeconds {
		t.Fatal("registration must not authorize egress")
	}
	ed.call(t, "POST", sources, in, nil, 409)
	if len(decodeB1[[]publishing.Source](t, other.call(t, "GET", sources, nil, nil, 200))) != 0 {
		t.Fatal("registration escaped its department")
	}
	endpoint := sources + "/" + feed.ID + "/schedule"
	plan := publishing.ScheduleInput{PeriodSeconds: 7200, PolicyRef: in.PolicyRef, ExpectedVersion: feed.Version, Reason: "isolated schedule"}
	other.call(t, "PUT", endpoint, plan, nil, 404)
	ed.call(t, "PUT", endpoint, plan, nil, 409)

	// Reuse the isolated classifier. Only the exact index may be requested;
	// even same-host entry URLs must never become worker network targets.
	fixture := b5cSourceFixture(t, db, ed, "pre_admission")
	var reqs atomic.Int32
	var xml atomic.Value
	xml.Store("<malformed>")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		if r.Method != "GET" || "https://source.invalid"+r.URL.RequestURI() != in.URL || r.Header.Get("Authorization") != "" {
			t.Error("unapproved link fetched")
			http.Error(w, "unexpected", 400)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		fmt.Fprint(w, xml.Load().(string))
	}))
	t.Cleanup(server.Close)
	collector := fixture.classifier
	collector.SourceHTTP = &http.Client{Transport: b5cRoute{"source.invalid", server}}
	store := &domain.Store{DB: db}
	claim := func(id string, want, fail bool) {
		t.Helper()
		got, err := collector.CollectSource(ctx, store, id)
		if got != want || (err != nil) != fail {
			t.Fatalf("claim=%v err=%v, expected claim=%v failure=%v", got, err, want, fail)
		}
	}
	due := func(id string) {
		t.Helper()
		_, err := db.Exec(ctx, `UPDATE pub_sources SET next_run=now() WHERE id=$1`, id)
		must(t, err)
	}
	claim(feed.ID, false, false)
	_, err := db.Exec(ctx, `UPDATE pub_sources SET enabled=true WHERE id=$1`, feed.ID)
	must(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := db.Exec(cleanup, `UPDATE pub_sources SET enabled=false WHERE id=$1 OR feed_id=$1`, feed.ID)
		if err != nil {
			t.Error(err)
		}
	})
	fast := plan
	fast.PeriodSeconds = 60
	ed.call(t, "PUT", endpoint, fast, nil, 422)
	fast = plan
	fast.PolicyRef = "wrong-ticket"
	ed.call(t, "PUT", endpoint, fast, nil, 409)
	scheduled := decodeB1[publishing.Source](t, ed.call(t, "PUT", endpoint, plan, nil, 200))
	ed.call(t, "PUT", endpoint, plan, nil, 409)
	if scheduled.PeriodSeconds != 7200 || scheduled.MinimumPeriodSeconds != 3600 {
		t.Fatal("approved minimum period must survive overrides")
	}
	claim(feed.ID, true, true)
	claim(feed.ID, false, false)
	batches := decodeB1[[]publishing.Batch](t, ed.call(t, "GET", "/editorial/batches", nil, nil, 200))
	if len(batches) != 1 || batches[0].Status != "failed" || batches[0].Detail == "" {
		t.Fatal("invalid index did not retain a batch failure")
	}
	item := func(link, body string) string {
		return `<item><title>招生</title><link>` + link + `</link><description><![CDATA[<p>` + body + `</p><script>ignored</script>]]></description></item>`
	}
	first := base + "/notice1"
	second := base + "/notice2"
	index := func(body string) string {
		return `<rss version="2.0"><channel>` + item(first, body) + item(first, body) + item(second, "第二期") + item("https://other.invalid/private", "越界") + item("https://127.0.0.1/local", "越界") + `</channel></rss>`
	}
	xml.Store(index("第一期"))
	due(feed.ID)
	claim(feed.ID, true, false)
	var one, two string
	var count int
	must(t, db.QueryRow(ctx, `SELECT count(*),max(id::text) FILTER (WHERE canonical_url=$2),max(id::text) FILTER (WHERE canonical_url=$3) FROM pub_sources WHERE feed_id=$1`, feed.ID, first, second).Scan(&count, &one, &two))
	if count != 2 || one == two {
		t.Fatal("index did not isolate two distinct permitted announcements")
	}
	fixture.text.Store("招生 第一期")
	claim(one, true, false)
	fixture.text.Store("招生 第二期")
	fixture.fail.Store(true)
	claim(two, true, true)
	fixture.fail.Store(false)
	due(two)
	claim(two, true, false)
	due(feed.ID)
	claim(feed.ID, true, false)
	claim(one, false, false)
	claim(two, false, false)
	if reqs.Load() != 3 {
		t.Fatalf("unexpected source requests: %d", reqs.Load())
	}
	candidates := func() []publishing.Candidate {
		return decodeB1[[]publishing.Candidate](t, ed.call(t, "GET", "/editorial/candidates", nil, nil, 200))
	}
	rows := candidates()
	if len(rows) != 2 || rows[0].ResourceID == rows[1].ResourceID || rows[0].FeedURL != in.URL || rows[0].Status != "pending" || !rows[0].SourceActive || !rows[0].Latest {
		t.Fatal("candidate provenance or deduplication missing")
	}
	var candidate publishing.Candidate
	for _, c := range rows {
		if c.SourceURL == first {
			candidate = c
		}
	}
	if candidate.Body != "招生 第一期" || candidate.Kind != in.Kind {
		t.Fatal("missing normalized first announcement")
	}
	fixture.resource = candidate.ResourceID
	preview := "/public/opportunities/" + candidate.ResourceID + "/preview"
	anon.call(t, "GET", preview, nil, nil, 404)
	approval := fixture.review(t, candidate, nil)
	ed.call(t, "POST", "/editorial/candidates/"+candidate.ID+"/reviews", publishing.ReviewInput{Decision: "reject", Reason: "correction needed"}, nil, 200)
	publish := "/editorial/candidates/" + candidate.ID + "/publish"
	ed.call(t, "POST", publish, publishing.PublishInput{ReviewID: approval.ID, Reason: "stale"}, nil, 409)
	approval = fixture.review(t, candidate, nil)
	anon.call(t, "GET", preview, nil, nil, 404)
	fixture.publish(t, candidate, approval, 0)
	anon.call(t, "GET", preview, nil, nil, 200)

	xml.Store(index("第一期修订"))
	due(feed.ID)
	claim(feed.ID, true, false)
	plan.Paused = true
	plan.ExpectedVersion = scheduled.Version
	paused := decodeB1[publishing.Source](t, ed.call(t, "PUT", endpoint, plan, nil, 200))
	claim(one, false, false)
	due(feed.ID)
	claim(feed.ID, false, false)
	anon.call(t, "GET", preview, nil, nil, 200)
	ed.call(t, "POST", "/editorial/resources/"+candidate.ResourceID+"/withdraw", publishing.WithdrawInput{ExpectedRevision: 1, Reason: "review correction"}, nil, 200)
	anon.call(t, "GET", preview, nil, nil, 404)
	ed.call(t, "POST", publish, publishing.PublishInput{ReviewID: approval.ID, ExpectedRevision: 2, Reason: "paused"}, nil, 404)
	plan.Paused = false
	plan.ExpectedVersion = paused.Version
	ed.call(t, "PUT", endpoint, plan, nil, 200)
	fixture.text.Store("招生 第一期修订")
	claim(one, true, false)
	claim(two, false, false)
	rows = candidates()
	if len(rows) != 3 || rows[0].Version != 2 || rows[0].ResourceID != candidate.ResourceID || rows[0].Body != "招生 第一期修订" || rows[0].Status != "pending" {
		t.Fatal("revision must keep stable identity and require new review")
	}
	ed.call(t, "POST", publish, publishing.PublishInput{ReviewID: approval.ID, ExpectedRevision: 2, Reason: "superseded"}, nil, 409)
	anon.call(t, "GET", preview, nil, nil, 404)
}
