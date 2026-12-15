//go:build integration

package integration_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// A blank up/down smoke cannot detect accidentally reclassifying existing private files or messages.
func TestB1Upgrade(t *testing.T) {
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("use the disposable test-backend.sh database")
	}
	ctx := t.Context()
	admin, e := pgx.Connect(ctx, dsn)
	must(t, e)
	schema := pgx.Identifier{"upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	_, e = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, e)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, e := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		must(t, e)
		_ = admin.Close(ctx)
	}()
	cfg, e := pgxpool.ParseConfig(dsn)
	must(t, e)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	must(t, e)
	defer pool.Close()
	sqldb := stdlib.OpenDBFromPool(pool)
	defer sqldb.Close()
	provider, e := goose.NewProvider(goose.DialectPostgres, sqldb, os.DirFS("../db/migrations"))
	must(t, e)
	_, e = provider.UpTo(ctx, 3)
	must(t, e)
	var dep, u, b, id string
	must(t, pool.QueryRow(ctx, `INSERT INTO departments(code,name) VALUES('QA','QA') RETURNING id::text`).Scan(&dep))
	must(t, pool.QueryRow(ctx, `INSERT INTO users(display_name,password_hash) VALUES('Fixture','unusable') RETURNING id::text`).Scan(&u))
	must(t, pool.QueryRow(ctx, `INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,'academic') RETURNING id::text`, u, dep).Scan(&b))
	must(t, pool.QueryRow(ctx, `INSERT INTO file_upload_keys(user_id,binding_id,idempotency_key,request_digest) VALUES($1,$2,'prior-upload',$3) RETURNING id::text`, u, b, make([]byte, 32)).Scan(&id))
	_, e = pool.Exec(ctx, `INSERT INTO private_files(id,requested_department_id,material_department_id,filename,content_type,byte_size,sha256) VALUES($1,$2,$2,'lesson.pdf','application/pdf',27,$3)`, id, dep, make([]byte, 32))
	must(t, e)
	_, e = pool.Exec(ctx, `INSERT INTO inbox_notifications(recipient_id,event_key,kind,resource_id,read_at) VALUES($1,'pre-b1','file.ready',$2,now())`, u, id)
	must(t, e)
	_, e = provider.UpTo(ctx, 8)
	must(t, e)
	var preserved bool
	must(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM private_files f JOIN inbox_notifications i ON i.resource_id=f.id WHERE f.id=$1 AND f.purpose='department_material' AND f.lead_id IS NULL AND f.verified_department_id=$2 AND i.recipient_id=$3 AND i.binding_id IS NULL AND i.read_at IS NOT NULL)`, id, dep, u).Scan(&preserved))
	if !preserved {
		t.Fatal("upgrade changed teaching-material scope or lost legacy read state")
	}
	_, e = provider.DownTo(ctx, 3)
	must(t, e)
	must(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM private_files WHERE id=$1 AND material_department_id=$2) AND EXISTS(SELECT FROM inbox_notifications WHERE event_key='pre-b1' AND recipient_id=$3 AND read_at IS NOT NULL)`, id, dep, u).Scan(&preserved))
	if !preserved {
		t.Fatal("downgrade of a B0-only dataset lost existing resources")
	}
}
