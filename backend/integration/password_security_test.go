//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

func TestB0PasswordSecurity(t *testing.T) {
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("B0_BIN_DIR") == "" || os.Getenv("DATABASE_URL") != dsn {
		t.Fatal("use the isolated integration database and binaries")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	must(t, err)
	t.Cleanup(pool.Close)
	gateway := endpoint(t)
	service := identity.New(pool)
	dept := "PW-" + strings.ToUpper(nonce(t)[:8])
	password := func(old, next string) map[string]string {
		return map[string]string{"oldPassword": old, "newPassword": next}
	}
	checkState := func(t *testing.T, b *browser, forced bool) {
		t.Helper()
		var me struct{ MustChangePassword *bool }
		b.call(t, "GET", "/me", nil, nil, 200).decode(t, &me)
		if me.MustChangePassword == nil || *me.MustChangePassword != forced {
			t.Fatalf("wrong password state, expected forced=%v", forced)
		}
	}
	t.Run("first_login_and_operator_reset", func(t *testing.T) {
		initial, next, reset := nonce(t), " " + strings.Repeat("知", 11), nonce(t)
		id := "FIRST-" + nonce(t)[:8]
		var issued struct{ UserID, BindingID string }
		must(t, json.Unmarshal(accountCmd(t, initial+"\n", "provision", "--department", dept, "--role", "academic", "--identifier", id, "--display-name", "首次启用"), &issued))
		a := account{Identifier: id, UserID: issued.UserID}
		b, sibling := newBrowser(t, gateway), newBrowser(t, gateway)
		body := password(initial, next)
		b.call(t, "POST", "/me/password", body, nil, 401)
		credentials := map[string]string{"identifier": id, "password": initial}
		var login struct {
			CSRFToken          string
			MustChangePassword bool
		}
		b.call(t, "POST", "/sessions", credentials, nil, 200).decode(t, &login)
		if !login.MustChangePassword {
			t.Fatal("temporary credential returned an unrestricted login")
		}
		b.csrf = login.CSRFToken
		checkState(t, b, true)
		for _, path := range []string{"/me/notifications", "/me/notifications/stream", "/public/opportunities", "/sessions/preview", "/me/work-identities"} {
			var problem struct{ Code string }
			b.call(t, "GET", path, nil, nil, 403).decode(t, &problem)
			if problem.Code != "password_change_required" {
				t.Fatalf("unexpected access decision on %s", path)
			}
		}
		b.call(t, "POST", "/sessions", credentials, nil, 403)
		b.call(t, "POST", "/uploads", nil, nil, 403)
		b.call(t, "POST", "/sessions/switch", nil, nil, 403)
		b.call(t, "POST", "/me/password", body, map[string]string{"X-CSRF-Token": ""}, 403)
		b.call(t, "POST", "/me/password", body, map[string]string{"Origin": "https://other.invalid"}, 403)
		for _, invalid := range []string{initial, strings.Repeat("知", 11), strings.Repeat("知", 342)} {
			b.call(t, "POST", "/me/password", password(initial, invalid), nil, 422)
		}
		spoofed := password(initial, next)
		spoofed["userId"] = a.UserID
		b.call(t, "POST", "/me/password", spoofed, nil, 422)
		b.call(t, "POST", "/me/password", password(nonce(t), next), nil, 422)
		checkState(t, b, true)
		sibling.login(t, a, initial, "")
		sibling.call(t, "DELETE", "/sessions/current", nil, nil, 204)
		var second struct{ BindingID string }
		must(t, json.Unmarshal(accountCmd(t, "", "grant", "--identifier", id, "--department", dept, "--role", "finance"), &second))
		sibling.login(t, a, initial, second.BindingID)
		checkState(t, sibling, true)
		response := b.call(t, "POST", "/me/password", body, nil, 204)
		cookies := response.Cookies()
		if len(cookies) != 1 || cookies[0].MaxAge >= 0 || cookies[0].Name != "__Host-ymt_session" || cookies[0].Value != "" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
			t.Fatal("password change did not expire the session cookie")
		}
		b.call(t, "GET", "/me", nil, nil, 401)
		sibling.call(t, "GET", "/me", nil, nil, 401)
		b.call(t, "POST", "/sessions", credentials, nil, 401)
		b.login(t, a, next, second.BindingID)
		checkState(t, b, false)
		b.inbox(t, "")
		var audited bool
		must(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM audit_log WHERE actor_id=$1 AND binding_id=$2 AND action='account.change_password' AND object_id=$1::uuid::text AND version=2)`, a.UserID, issued.BindingID).Scan(&audited))
		if !audited {
			t.Fatal("missing self-service audit with the authenticating binding and new version")
		}
		accountCmd(t, reset+"\n", "reset", "--identifier", id)
		b.call(t, "GET", "/me", nil, nil, 401)
		b.login(t, a, reset, issued.BindingID)
		checkState(t, b, true)
		b.call(t, "GET", "/me/notifications", nil, nil, 403)
		b.call(t, "POST", "/me/password", password(reset, next), nil, 204)
		b.login(t, a, next, issued.BindingID)
		checkState(t, b, false)
	})
	t.Run("regular_change_and_shared_failure_budget", func(t *testing.T) {
		owner := provision(t, gateway, dept, "teacher")
		other := owner.addRole(t, gateway, dept, "advisor")
		next := nonce(t)
		owner.call(t, "POST", "/me/password", password(owner.password, next), nil, 204)
		other.call(t, "GET", "/me", nil, nil, 401)
		owner.login(t, owner.account, next, owner.grant)
		other.login(t, owner.account, next, other.grant)
		checkState(t, owner.browser, false)
		for i := range 8 {
			b := []*browser{owner.browser, other.browser}[i%2]
			b.call(t, "POST", "/me/password", password(nonce(t), nonce(t)), nil, 422)
		}
		owner.call(t, "POST", "/me/password", password(next, nonce(t)), nil, 429)
		checkState(t, other.browser, false)
	})
	t.Run("preview_is_read_only_even_after_switch", func(t *testing.T) {
		admin := provision(t, gateway, dept, "guest")
		target := provision(t, gateway, dept, "sales")
		_, err := pool.Exec(ctx, `INSERT INTO preview_grants(admin_binding_id,target_binding_id) VALUES ($1,$2)`, admin.grant, target.grant)
		must(t, err)
		admin.call(t, "POST", "/me/password", password(admin.password, nonce(t)), nil, 403)
		admin.call(t, "POST", "/sessions/preview", map[string]string{"bindingId": target.grant}, nil, 204)
		var me struct{ CSRFToken string }
		admin.call(t, "GET", "/me", nil, nil, 200).decode(t, &me)
		admin.csrf = me.CSRFToken
		admin.call(t, "GET", "/me/work-identities", nil, nil, 403)
		admin.call(t, "POST", "/sessions/switch", map[string]string{"bindingId": target.grant}, nil, 403)
		admin.call(t, "POST", "/me/password", password(target.password, nonce(t)), nil, 403)
		target.inbox(t, "")
		accountCmd(t, nonce(t)+"\n", "reset", "--identifier", target.Identifier)
		admin.call(t, "GET", "/me", nil, nil, 401)
	})
	t.Run("import_and_administrator_transactions", func(t *testing.T) {
		id, temporary := "IMPORT-"+nonce(t)[:8], nonce(t)
		login, ok := identity.ParseImportLogin(id, "employee")
		if !ok {
			t.Fatal("invalid test identifier")
		}
		tx, err := pool.Begin(ctx)
		must(t, err)
		defer tx.Rollback(ctx)
		uid, err := login.Create(ctx, tx, "导入账号", "隔离导入", false, true)
		must(t, err)
		unit := core.WithTransaction(ctx, pool, tx)
		grant := identity.GrantSpec{Department: dept, Role: "student"}
		_, _, err = service.Grant(unit, id, grant, "导入授权")
		must(t, err)
		_, err = service.ResetTemporary(unit, id, temporary, "导入后核验启用")
		must(t, err)
		must(t, tx.Commit(ctx))
		b := newBrowser(t, gateway)
		b.login(t, account{Identifier: id, UserID: uid}, temporary, "")
		checkState(t, b, true)

		outer, err := pool.Begin(ctx)
		must(t, err)
		defer outer.Rollback(ctx)
		unit = core.WithTransaction(ctx, pool, outer)
		created, err := service.ProvisionTemporary(unit, []identity.AccountSpec{{Identifiers: []string{"ROLLBACK-" + nonce(t)[:8]}, Password: nonce(t), DisplayName: "回滚账号", Grants: []identity.GrantSpec{grant}}}, "待核准")
		must(t, err)
		_, err = service.ResetTemporary(unit, id, nonce(t), "待核准")
		must(t, err)
		must(t, outer.Rollback(ctx))
		var exists bool
		must(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users WHERE id=$1)`, created[0].UserID).Scan(&exists))
		if exists {
			t.Fatal("provision escaped the administrator transaction")
		}
		checkState(t, b, true)
		b.call(t, "POST", "/me/password", password(temporary, nonce(t)), nil, 204)
	})
}
