//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/publishing"
)

// No DNS or outside network: route the exact expected authority to this test's TLS fixture.
type b5cRoute struct {
	host   string
	server *httptest.Server
}

func (r b5cRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != r.host {
		return nil, fmt.Errorf("unexpected fixture authority")
	}
	dst, _ := url.Parse(r.server.URL)
	other := req.Clone(req.Context())
	other.URL.Scheme, other.URL.Host = dst.Scheme, dst.Host
	return r.server.Client().Transport.RoundTrip(other)
}
func b5cPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("disposable integration database required")
	}
	db, e := pgxpool.New(t.Context(), dsn)
	must(t, e)
	t.Cleanup(db.Close)
	return db
}

type b5cSource struct {
	resource, source string
	text             *atomic.Value
	classifier       publishing.Collector
	db               *pgxpool.Pool
	editor           member
	fail             *atomic.Bool
}

func b5cSourceFixture(t *testing.T, db *pgxpool.Pool, editor member, kind string) b5cSource {
	t.Helper()
	body := new(atomic.Value)
	body.Store("private-original-" + nonce(t))
	fail := new(atomic.Bool)
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			http.Error(w, "bad source request", 400)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html><head><title>unused</title></head><body><p>%s</p><script>ignored marker</script></body></html>", body.Load().(string))
	}))
	t.Cleanup(source.Close)
	ai := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if fail.Load() || r.URL.Path != "/classify" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer local-only" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Model != "isolated-model" || len(in.Messages) != 2 || in.Messages[1].Role != "user" || in.Messages[1].Content != body.Load().(string) {
			http.Error(w, "bad classification request", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"title":"fixture","topic":"study","school":"fixture-school","deadline":null}`}}}})
	}))
	t.Cleanup(ai.Close)
	f := b5cSource{db: db, editor: editor, text: body, fail: fail, classifier: publishing.Collector{SourceHTTP: &http.Client{Transport: b5cRoute{"source.invalid", source}}, AIHTTP: &http.Client{Transport: b5cRoute{"ai.invalid", ai}}, Hosts: "source.invalid", AIURL: "https://ai.invalid/classify", Model: "isolated-model", Token: "local-only"}}
	must(t, db.QueryRow(t.Context(), `INSERT INTO pub_resources(kind) VALUES($1) RETURNING id::text`, kind).Scan(&f.resource))
	must(t, db.QueryRow(t.Context(), `INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,enabled) VALUES($1,$2,$3,'isolated-test',3600,3600,true) RETURNING id::text`, f.resource, editor.dept, "https://source.invalid/"+nonce(t)).Scan(&f.source))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, e := db.Exec(ctx, `UPDATE pub_sources SET enabled=false WHERE id=$1`, f.source)
		if e != nil {
			t.Errorf("disable fixture: %v", e)
		}
	})
	return f
}
func (f b5cSource) run(t *testing.T) error {
	t.Helper()
	_, e := f.db.Exec(t.Context(), `UPDATE pub_sources SET next_run=now() WHERE id=$1`, f.source)
	must(t, e)
	ok, e := f.classifier.CollectSource(t.Context(), &domain.Store{DB: f.db}, f.source)
	if !ok {
		t.Fatalf("fixture claim: %v", e)
	}
	return e
}
func (f b5cSource) candidate(t *testing.T) publishing.Candidate {
	t.Helper()
	must(t, f.run(t))
	rows := decodeB1[[]publishing.Candidate](t, f.editor.call(t, "GET", "/editorial/candidates?limit=100", nil, nil, 200))
	var v publishing.Candidate
	for _, row := range rows {
		if row.ResourceID == f.resource && row.Version > v.Version {
			v = row
		}
	}
	if v.ID == "" || v.Body != f.text.Load().(string) || v.Classifier != "isolated-model/classification-v1" {
		t.Fatal("candidate did not retain source text and model")
	}
	return v
}
func (f b5cSource) review(t *testing.T, c publishing.Candidate, asset *string) publishing.Review {
	t.Helper()
	at := time.Now().UTC().Add(20 * time.Minute)
	return decodeB1[publishing.Review](t, f.editor.call(t, "POST", "/editorial/candidates/"+c.ID+"/reviews", publishing.ReviewInput{Decision: "approve", Reason: "isolated review", Title: "reviewed", School: "fixture-school", Topic: f.resource, Deadline: &at, Preview: "public excerpt", PublicListed: true, AssetID: asset}, nil, 200))
}
func (f b5cSource) publish(t *testing.T, c publishing.Candidate, r publishing.Review, revision int64) {
	t.Helper()
	f.editor.call(t, "POST", "/editorial/candidates/"+c.ID+"/publish", publishing.PublishInput{ReviewID: r.ID, ExpectedRevision: revision, Reason: "release reviewed version"}, nil, 200)
}
func b5cPublishedOpportunity(t *testing.T, db *pgxpool.Pool, editor member) string {
	t.Helper()
	f := b5cSourceFixture(t, db, editor, "summer_camp")
	c := f.candidate(t)
	f.publish(t, c, f.review(t, c, nil), 0)
	return f.resource
}
func b5cEnroll(t *testing.T, db *pgxpool.Pool, m member) {
	t.Helper()
	_, e := db.Exec(t.Context(), `WITH s AS (INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,'isolated student') RETURNING id) INSERT INTO edu_student_accounts(student_id,user_id,department_id) SELECT id,$2,$1 FROM s`, m.dept, m.UserID)
	must(t, e)
}
func TestB5CEditorial(t *testing.T) {
	db := b5cPool(t)
	g := endpoint(t)
	dept := "C" + strings.ToUpper(nonce(t)[:10])
	ed := provision(t, g, dept, "editor")
	student := provision(t, g, dept, "student")
	b5cEnroll(t, db, student)
	guest := provision(t, g, dept, "guest")
	stranger := provision(t, g, dept+"X", "editor")
	anon := newBrowser(t, g)
	f := b5cSourceFixture(t, db, ed, "summer_camp")
	preview := "/public/opportunities/" + f.resource + "/preview"
	anon.call(t, "GET", preview, nil, nil, 404)
	f.classifier.Hosts = "unapproved.invalid"
	if f.run(t) == nil {
		t.Fatal("unapproved source fetched")
	}
	f.classifier.Hosts = "source.invalid"
	f.fail.Store(true)
	if f.run(t) == nil {
		t.Fatal("classifier failure treated as success")
	}
	f.fail.Store(false)
	v1 := f.candidate(t)
	same := f.candidate(t)
	if same.ID != v1.ID {
		t.Fatal("unchanged content created new candidate")
	}
	var failed int
	must(t, db.QueryRow(t.Context(), `SELECT count(*) FROM pub_batches WHERE source_id=$1 AND status='failed'`, f.source).Scan(&failed))
	if failed != 2 {
		t.Fatal("source and classification failures not retained")
	}
	in := publishing.PublishInput{ReviewID: v1.ID, Reason: "isolated"}
	ed.call(t, "POST", "/editorial/candidates/"+v1.ID+"/publish", in, nil, 409)
	student.call(t, "GET", "/editorial/candidates", nil, nil, 403)
	if len(decodeB1[[]publishing.Candidate](t, stranger.call(t, "GET", "/editorial/candidates", nil, nil, 200))) != 0 {
		t.Fatal("candidate crossed editor scope")
	}
	r1 := f.review(t, v1, nil)
	anon.call(t, "GET", preview, nil, nil, 404)
	f.publish(t, v1, r1, 0)
	pub := anon.call(t, "GET", preview, nil, nil, 200)
	if bytes.Contains(pub.data, []byte(v1.Body)) || bytes.Contains(pub.data, []byte("sourceUrl")) {
		t.Fatal("preview exposed protected fields")
	}
	if got := decodeB1[[]publishing.Preview](t, student.call(t, "GET", "/opportunities?topic="+f.resource+"&school=fixture-school&from="+url.QueryEscape(time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)), nil, nil, 200)); len(got) != 1 || got[0].ID != f.resource {
		t.Fatal("filtered resource not found")
	}
	if len(decodeB1[[]publishing.Preview](t, student.call(t, "GET", "/opportunities?topic="+f.resource+"&school=other", nil, nil, 200))) != 0 {
		t.Fatal("school filter ignored")
	}
	full := "/resources/" + f.resource + "/content"
	guest.call(t, "GET", full, nil, nil, 404)
	anon.call(t, "GET", full, nil, nil, 401)
	f.text.Store("updated private text")
	v2 := f.candidate(t)
	if v2.ID == v1.ID || v2.Version != 2 {
		t.Fatal("updated source did not create a revision")
	}
	ed.call(t, "POST", "/editorial/candidates/"+v2.ID+"/publish", publishing.PublishInput{ReviewID: r1.ID, ExpectedRevision: 1, Reason: "mismatched approval"}, nil, 409)
	if decodeB1[publishing.Content](t, student.call(t, "GET", full, nil, nil, 200)).Body != v1.Body {
		t.Fatal("pending refresh replaced published body")
	}
	f.publish(t, v2, f.review(t, v2, nil), 1)
	if decodeB1[publishing.Content](t, student.call(t, "GET", full, nil, nil, 200)).Body != v2.Body {
		t.Fatal("approved correction not published")
	}
	lecture := b5cSourceFixture(t, db, ed, "lecture")
	lc := lecture.candidate(t)
	lecture.publish(t, lc, lecture.review(t, lc, nil), 0)
	sub := "/student/me/lecture-subscriptions/" + lecture.resource
	student.call(t, "PUT", sub, publishing.SubscribeInput{Enabled: true}, nil, 200)
	student.call(t, "PUT", sub, publishing.SubscribeInput{Enabled: false}, nil, 200)
	student.call(t, "PUT", "/student/me/opportunity-follows/"+f.resource, publishing.SubscribeInput{Enabled: true}, nil, 200)
	must(t, publishing.Remind(t.Context(), &domain.Store{DB: db}))
	must(t, publishing.Remind(t.Context(), &domain.Store{DB: db}))
	var opp, lect int
	counts := func() {
		must(t, db.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE resource_id=$2),count(*) FILTER(WHERE resource_id=$3) FROM inbox_notifications WHERE binding_id=$1`, student.grant, f.resource, lecture.resource).Scan(&opp, &lect))
	}
	counts()
	if opp != 1 || lect != 0 {
		t.Fatalf("reminder after cancellation or duplicate: %d %d", opp, lect)
	}
	student.call(t, "PUT", sub, publishing.SubscribeInput{Enabled: true}, nil, 200)
	must(t, publishing.Remind(t.Context(), &domain.Store{DB: db}))
	counts()
	if lect != 1 {
		t.Fatal("lecture notification not delivered")
	}
	ed.call(t, "POST", "/editorial/resources/"+f.resource+"/withdraw", publishing.WithdrawInput{ExpectedRevision: 2, Reason: "source correction withdrawn"}, nil, 200)
	anon.call(t, "GET", preview, nil, nil, 404)
	student.call(t, "GET", full, nil, nil, 404)
	if len(decodeB1[[]publishing.Change](t, ed.call(t, "GET", "/editorial/resources/"+f.resource+"/history", nil, nil, 200))) != 3 {
		t.Fatal("publish/correction/withdraw history missing")
	}
}
