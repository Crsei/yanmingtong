//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/inbox"
)

func TestB0(t *testing.T) {
	if os.Getenv("B0_BIN_DIR") == "" || os.Getenv("B0_TEST_DATABASE_URL") == "" {
		t.Fatal("run bash integration/test-backend.sh b0 to provision an isolated database, bucket and binaries")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	users, pw := fixtures(t)
	a, other, teacher, multi := users[0], users[1], users[2], users[3]
	gateway := endpoint(t)
	alice, bob, tutor, choice := newBrowser(t, gateway), newBrowser(t, gateway), newBrowser(t, gateway), newBrowser(t, gateway)
	if !t.Run("identity_scope_and_origin", func(t *testing.T) {
		alice.call(t, "GET", "/me", nil, nil, 401)
		raw := map[string]string{"identifier": a.Identifier, "password": pw[0]}
		alice.call(t, "POST", "/sessions", raw, map[string]string{"Origin": "https://other.invalid"}, 403)
		bad := map[string]string{"identifier": a.Identifier, "password": nonce(t)}
		v := alice.call(t, "POST", "/sessions", bad, nil, 401)
		var bad1, bad2 struct{ Code, Message string }
		v.decode(t, &bad1)
		bad["identifier"] = "NO-SUCH-" + nonce(t)[:6]
		alice.call(t, "POST", "/sessions", bad, nil, 401).decode(t, &bad2)
		if bad1 != bad2 || bad1.Code == "" {
			t.Fatal("unknown user and incorrect password must yield same authentication failure")
		}
		alice.login(t, a, pw[0], "")
		bob.login(t, other, pw[1], "")
		tutor.login(t, teacher, pw[2], "")
		var me struct{ DepartmentID, Role, CSRFToken string }
		alice.call(t, "GET", "/me", nil, nil, 200).decode(t, &me)
		if me.DepartmentID != a.Bindings[0].DepartmentID || me.Role != "academic" || me.CSRFToken != alice.csrf {
			t.Fatal("wrong current binding or unrecoverable CSRF")
		}
		var options struct{ Bindings []struct{ Role string } }
		choice.call(t, "POST", "/sessions", map[string]string{"identifier": multi.Identifier, "password": pw[3]}, nil, 409).decode(t, &options)
		if len(options.Bindings) != 2 {
			t.Fatal("missing authorized identity choice")
		}
		choice.login(t, multi, pw[3], multi.Bindings[0].BindingID)
		location, err := http.NewRequest("GET", gateway.URL, nil)
		must(t, err)
		stale := newBrowser(t, gateway)
		stale.Jar.SetCookies(location.URL, choice.Jar.Cookies(location.URL))
		choice.login(t, multi, pw[3], multi.Bindings[1].BindingID)
		stale.call(t, "GET", "/me", nil, nil, 401)
		choice.call(t, "DELETE", "/sessions/current", nil, map[string]string{"X-CSRF-Token": ""}, 403)
		choice.call(t, "DELETE", "/sessions/current", nil, map[string]string{"Origin": ""}, 403)
	}) {
		return
	}
	var pngData bytes.Buffer
	must(t, png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 3, 2))))
	digest := sha256.Sum256(pngData.Bytes())
	hash := hex.EncodeToString(digest[:])
	dept := a.Bindings[0].DepartmentID
	material := map[string]any{"departmentId": dept, "filename": "lesson.png", "contentType": "image/png", "sha256": hash, "size": pngData.Len()}
	type ticket struct {
		ID, URL string
		Headers map[string]string
	}
	var draft ticket
	head := map[string]string{"Idempotency-Key": uuid.NewString()}
	put := func(t *testing.T, up ticket, data []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "PUT", up.URL, bytes.NewReader(data))
		must(t, err)
		for k, v := range up.Headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("private S3 PUT: %d", resp.StatusCode)
		}
	}
	if !t.Run("private_material_integrity_scope_and_idempotency", func(t *testing.T) {
		bob.call(t, "POST", "/uploads", material, head, 404)
		tutor.call(t, "POST", "/uploads", material, head, 403)
		choice.call(t, "POST", "/uploads", material, head, 403)
		alice.call(t, "POST", "/uploads", material, head, 201).decode(t, &draft)
		var replay ticket
		alice.call(t, "POST", "/uploads", material, head, 201).decode(t, &replay)
		if draft.ID == "" || draft.ID != replay.ID {
			t.Fatal("idempotent upload changed resource")
		}
		material["filename"] = "different.png"
		alice.call(t, "POST", "/uploads", material, head, 409)
		material["filename"] = "lesson.png"
		bad := append([]byte(nil), pngData.Bytes()...)
		bad[len(bad)-1] ^= 1
		put(t, draft, bad)
		alice.call(t, "POST", "/uploads/"+draft.ID+"/complete", nil, nil, 422)
		alice.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 404)
		put(t, replay, pngData.Bytes())
		bob.call(t, "POST", "/uploads/"+draft.ID+"/complete", nil, nil, 404)
		// Two independent HTTP completions of the same validated upload must converge, not enqueue twice.
		result := make(chan int, 2)
		for range 2 {
			req := alice.request(t, "POST", "/uploads/"+draft.ID+"/complete", nil, nil)
			go func() {
				resp, err := alice.Do(req)
				if err != nil {
					result <- 0
					return
				}
				resp.Body.Close()
				result <- resp.StatusCode
			}()
		}
		for range 2 {
			if status := <-result; status != 200 {
				t.Fatalf("concurrent complete: %d", status)
			}
		}
		var audited bool
		must(t, pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM audit_log WHERE actor_id=$1 AND binding_id=$2 AND object_id=$3)", a.UserID, a.Bindings[0].BindingID, draft.ID).Scan(&audited))
		if !audited {
			t.Fatal("saved file lacks actor and active binding audit")
		}
		put(t, replay, bad)
		download := alice.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 200)
		if !bytes.Equal(download.data, pngData.Bytes()) || !strings.Contains(download.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("final bytes or privacy changed after rewriting the staging object")
		}
		bob.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 404)
		tutor.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 403)
	}) {
		return
	}
	q, err := inbox.New(pool)
	must(t, err)
	if !t.Run("enqueue_rollback_is_atomic", func(t *testing.T) {
		var before, during, after int
		must(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job").Scan(&before))
		tx, err := pool.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		must(t, q.Enqueue(ctx, tx, a.UserID, uuid.NewString(), "file.ready", draft.ID))
		must(t, tx.QueryRow(ctx, "SELECT count(*) FROM river_job").Scan(&during))
		must(t, tx.Rollback(ctx))
		must(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job").Scan(&after))
		if during != before+1 || after != before {
			t.Fatalf("unexpected committed/transaction/rollback job counts %d/%d/%d", before, during, after)
		}
		if len(alice.inbox(t, "").Items) != 0 {
			t.Fatal("unstarted worker must not have delivered")
		}
	}) {
		return
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	hint, stream := consumeHint(streamCtx, alice, t)
	defer stream.Close()
	launch(t, "worker", "notification worker started")
	if !t.Run("worker_inbox_and_live_hint", func(t *testing.T) {
		eventually(t, "worker delivery", func() bool { return len(alice.inbox(t, "").Items) == 1 })
		select {
		case err := <-hint:
			must(t, err)
		case <-time.After(8 * time.Second):
			t.Fatal("no live notification hint")
		}
		cancel()
		stream.Close()
		n := alice.inbox(t, "").Items[0]
		if n.Kind != "file.ready" || n.ResourceID != draft.ID || n.ReadAt != nil {
			t.Fatal("wrong notification resource/read state")
		}
		if len(bob.inbox(t, "").Items) != 0 {
			t.Fatal("wrong inbox recipient")
		}
		bob.call(t, "PUT", "/me/notifications/"+n.ID+"/read", nil, nil, 404)
		alice.call(t, "PUT", "/me/notifications/"+n.ID+"/read", nil, nil, 204)
		alice.call(t, "PUT", "/me/notifications/"+n.ID+"/read", nil, nil, 204)
		if alice.inbox(t, "").Items[0].ReadAt == nil {
			t.Fatal("read state not persisted")
		}
		key := uuid.NewString()
		for range 2 {
			tx, err := pool.Begin(ctx)
			must(t, err)
			err = q.Enqueue(ctx, tx, a.UserID, key, "file.ready", draft.ID)
			if err != nil {
				_ = tx.Rollback(ctx)
				t.Fatal(err)
			}
			must(t, tx.Commit(ctx))
		}
		eventually(t, "all inserted jobs complete", func() bool {
			var remaining int
			must(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE state <> 'completed'").Scan(&remaining))
			return remaining == 0
		})
		p := alice.inbox(t, "?limit=1")
		if p.NextCursor == "" || len(p.Items) != 1 {
			t.Fatal("inbox cursor missing")
		}
		p2 := alice.inbox(t, "?limit=1&cursor="+p.NextCursor)
		if len(p2.Items) != 1 || p2.Items[0].ID != n.ID || p2.NextCursor != "" || p2.Items[0].ID == p.Items[0].ID {
			t.Fatal("duplicate delivery or broken inbox pagination")
		}
	}) {
		return
	}
	if !t.Run("collect_abandoned_stage_without_removing_ready_material", func(t *testing.T) {
		var abandoned, retry ticket
		key := map[string]string{"Idempotency-Key": nonce(t)}
		alice.call(t, "POST", "/uploads", material, key, 201).decode(t, &abandoned)
		put(t, abandoned, pngData.Bytes())
		_, err := pool.Exec(ctx, "UPDATE private_files SET cleanup_after=now() WHERE id IN ($1,$2)", draft.ID, abandoned.ID)
		must(t, err)
		store, _, err := bootstrap.Services(pool)
		must(t, err)
		must(t, store.Cleanup(ctx))
		alice.call(t, "POST", "/uploads/"+abandoned.ID+"/complete", nil, nil, 404)
		if got := alice.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 200); !bytes.Equal(got.data, pngData.Bytes()) {
			t.Fatal("collection removed a ready file")
		}
		alice.call(t, "POST", "/uploads", material, key, 201).decode(t, &retry)
		if retry.ID != abandoned.ID || retry.URL == abandoned.URL {
			t.Fatal("reissuing an abandoned upload must retain the logical id and replace the staging key")
		}
		alice.call(t, "POST", "/uploads/"+retry.ID+"/complete", nil, nil, 409)
	}) {
		return
	}
	t.Run("revocation_reset_and_logout", func(t *testing.T) {
		_, err := pool.Exec(ctx, "UPDATE role_bindings SET valid_until=clock_timestamp() WHERE id=$1", a.Bindings[0].BindingID)
		must(t, err)
		alice.call(t, "GET", "/files/"+draft.ID+"/access", nil, nil, 401)
		alice.call(t, "GET", "/me/notifications/stream", nil, nil, 401)
		accountCmd(t, nonce(t)+"\n", "reset", "--identifier", other.Identifier)
		bob.call(t, "GET", "/me", nil, nil, 401)
		accountCmd(t, "", "disable", "--identifier", teacher.Identifier)
		tutor.call(t, "GET", "/me", nil, nil, 401)
		u := gateway.URL
		req, err := http.NewRequest("GET", u, nil)
		must(t, err)
		old := choice.Jar.Cookies(req.URL)
		choice.call(t, "DELETE", "/sessions/current", nil, nil, 204)
		choice.Jar.SetCookies(req.URL, old)
		choice.call(t, "GET", "/me", nil, nil, 401)
	})
	t.Run("login_failure_budget", func(t *testing.T) {
		unknown := map[string]string{"identifier": "Q-" + strings.ToUpper(nonce(t)[:8]), "password": nonce(t)}
		b := newBrowser(t, gateway)
		for range 8 {
			b.call(t, "POST", "/sessions", unknown, nil, 401)
		}
		b.call(t, "POST", "/sessions", unknown, nil, 429)
	})
}
