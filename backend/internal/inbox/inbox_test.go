package inbox

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river"

	"yanmingtong/backend/internal/core"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The configured database must allow CREATE SCHEMA. Never migrate or clear
// the database's default schema, even when several suites share a DB server.
func testPools(t *testing.T) (api, worker *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("B0_INBOX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set B0_INBOX_TEST_DATABASE_URL for the PostgreSQL/River inbox test")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, url)
	must(t, err)
	schema := "inbox_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	must(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(url)
	must(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8
	worker, err = pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	t.Cleanup(worker.Close)
	apiCfg := cfg.Copy()
	apiCfg.MaxConns = 1 // a pinned LISTEN in this pool would starve every REST/query
	api, err = pgxpool.NewWithConfig(ctx, apiCfg)
	must(t, err)
	t.Cleanup(api.Close)
	db := stdlib.OpenDBFromPool(worker)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../db/migrations"))
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)
	must(t, Migrate(ctx, worker, false))
	return api, worker
}

func TestTransactionalInbox(t *testing.T) {
	apiDB, workerDB := testPools(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	api, err := New(apiDB)
	must(t, err)
	worker, err := New(workerDB)
	must(t, err)

	var deptID string
	must(t, apiDB.QueryRow(ctx, `INSERT INTO departments(code,name) VALUES ('INBOX','Inbox') RETURNING id::text`).Scan(&deptID))
	actor := func(name string) core.Actor {
		a := core.Actor{DepartmentID: deptID, Role: "academic"}
		must(t, apiDB.QueryRow(ctx, `INSERT INTO users(display_name,password_hash) VALUES ($1,'unusable') RETURNING id::text`, name).Scan(&a.UserID))
		must(t, apiDB.QueryRow(ctx, `INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,$3) RETURNING id::text`, a.UserID, deptID, a.Role).Scan(&a.BindingID))
		return a
	}
	alice, bob := actor("Alice"), actor("Bob")
	// Stream's supplied authorization callback owns session revalidation. Keep
	// it on the same constrained API pool as ordinary REST reads and writes.
	var session string
	tokenHash := sha256.Sum256([]byte(uuid.NewString()))
	must(t, apiDB.QueryRow(ctx, `INSERT INTO sessions(token_hash,user_id,binding_id,expires_at)
		VALUES($1,$2,$3,now()+interval '1 hour') RETURNING id::text`, tokenHash[:], alice.UserID, alice.BindingID).Scan(&session))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := api.Stream(r.Context(), alice, func(check context.Context) bool {
			var active bool
			err := apiDB.QueryRow(check, `SELECT EXISTS (SELECT FROM sessions WHERE id=$1 AND expires_at > now())`, session).Scan(&active)
			return err == nil && active
		}, w)
		if err != nil {
			http.Error(w, "stream unavailable", http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	must(t, err)
	resp, err := server.Client().Do(req)
	must(t, err)
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	nextEvent := func() (string, string, error) {
		var event, data string
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return event, data, err
			}
			field, value, _ := strings.Cut(strings.TrimRight(line, "\r\n"), ":")
			switch field {
			case "event":
				event = strings.TrimSpace(value)
			case "data":
				data += strings.TrimPrefix(value, " ")
			default:
				if line == "\n" && (event != "" || data != "") {
					return event, data, nil
				}
			}
		}
	}
	readFrame := func(want string) {
		t.Helper()
		event, data, err := nextEvent()
		must(t, err)
		if event != want || data != "{}" {
			t.Fatalf("got event %q payload %q, want %q and an empty hint", event, data, want)
		}
	}
	readFrame("inbox.sync")

	resource := uuid.NewString()
	enqueue := func(who core.Actor, key string, commit bool) {
		t.Helper()
		tx, err := apiDB.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		must(t, api.Enqueue(ctx, tx, who.UserID, key, "file.ready", resource))
		if commit {
			must(t, tx.Commit(ctx))
		}
	}
	enqueue(alice, "aborted", false)
	var count int
	must(t, apiDB.QueryRow(ctx, `SELECT count(*) FROM river_job`).Scan(&count))
	if count != 0 {
		t.Fatalf("rollback left %d River jobs", count)
	}
	enqueue(alice, "first", true)
	enqueue(alice, "first", true)
	page, err := api.List(ctx, alice, 0, 10)
	must(t, err)
	if len(page.Items) != 0 {
		t.Fatal("API consumed work before worker startup")
	}
	jobs, unsubscribe := worker.jobs.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer unsubscribe()
	must(t, worker.Start(ctx))
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		must(t, worker.Stop(stop))
	}()
	worked := func(n int) {
		t.Helper()
		for range n {
			select {
			case ev := <-jobs:
				if ev == nil || ev.Kind != river.EventKindJobCompleted {
					t.Fatalf("worker did not complete job: %v", ev)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	worked(2)
	readFrame("inbox.changed")
	page, err = api.List(ctx, alice, 0, 10)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ReadAt != nil || page.Items[0].ResourceID != resource {
		t.Fatalf("duplicate jobs did not project one unread hint: %+v", page)
	}
	first := page.Items[0].ID
	var problem *core.Problem
	if err := api.MarkRead(ctx, bob, first); !errors.As(err, &problem) || problem.Status != http.StatusNotFound {
		t.Fatalf("cross-recipient mark read: %v", err)
	}
	must(t, api.MarkRead(ctx, alice, first))
	readFrame("inbox.changed")
	page, err = api.List(ctx, alice, 0, 10)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ReadAt == nil {
		t.Fatal("read state not persisted")
	}
	readAt := *page.Items[0].ReadAt
	must(t, api.MarkRead(ctx, alice, first))
	enqueue(alice, "first", true) // replay after acknowledgment and read
	worked(1)

	_, err = apiDB.Exec(ctx, `DELETE FROM sessions WHERE id=$1`, session)
	must(t, err)
	enqueue(alice, "offline", true)
	enqueue(bob, "first", true) // same event is independently owned by Bob
	worked(2)
	if event, data, err := nextEvent(); !errors.Is(err, io.EOF) || event != "" || data != "" {
		t.Fatalf("revoked stream did not close cleanly without hints: %q %q %v", event, data, err)
	}
	page, err = api.List(ctx, alice, 0, 1)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ID == first || page.Items[0].ReadAt != nil || page.NextCursor != strconv.FormatInt(page.Items[0].ID, 10) {
		t.Fatalf("offline change not recoverable from first REST page: %+v", page)
	}
	page, err = api.List(ctx, alice, page.Items[0].ID, 1)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ID != first || page.NextCursor != "" || page.Items[0].ReadAt == nil || !page.Items[0].ReadAt.Equal(readAt) {
		t.Fatalf("replay changed read state or pagination: %+v", page)
	}
	page, err = api.List(ctx, bob, 0, 10)
	must(t, err)
	if len(page.Items) != 1 || page.Items[0].ID == first || page.Items[0].ReadAt != nil {
		t.Fatalf("other recipient's inbox: %+v", page)
	}
}
