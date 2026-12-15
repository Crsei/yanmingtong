//go:build integration

package integration_test

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"os"
	"strings"
	"testing"
	"time"
)

// Restore an isolated B1 schema with data the B2 backfill must preserve. Stop
// again at the B5 publication milestone before upgrading student views. IDs,
// explicit relationships and stored decisions must survive both boundaries.
func TestB6PriorStageUpgrade(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("use disposable integration database")
	}
	c, e := pgx.Connect(ctx, dsn)
	must(t, e)
	schema := pgx.Identifier{"stage_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	_, e = c.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, e)
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, e := c.Exec(end, "DROP SCHEMA "+schema+" CASCADE")
		must(t, e)
		_ = c.Close(end)
	}()
	cfg, e := pgxpool.ParseConfig(dsn)
	must(t, e)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	must(t, e)
	defer p.Close()
	sql := stdlib.OpenDBFromPool(p)
	defer sql.Close()
	m, e := goose.NewProvider(goose.DialectPostgres, sql, os.DirFS("../db/migrations"))
	must(t, e)
	_, e = m.UpTo(ctx, 8)
	must(t, e)
	id := func(q string, args ...any) string {
		t.Helper()
		var v string
		must(t, p.QueryRow(ctx, q, args...).Scan(&v))
		return v
	}
	exec := func(q string, args ...any) { t.Helper(); _, e := p.Exec(ctx, q, args...); must(t, e) }
	dept := id(`INSERT INTO departments(code,name) VALUES ('STAGE','Stage') RETURNING id`)
	u := id(`INSERT INTO users(display_name,password_hash) VALUES('历史绑定','nonlogin') RETURNING id`)
	b := id(`INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,'sales') RETURNING id`, u, dept)
	advisor := id(`INSERT INTO users(display_name,password_hash) VALUES('历史学管','nonlogin') RETURNING id`)
	a := id(`INSERT INTO role_bindings(user_id,department_id,role) VALUES($1,$2,'advisor') RETURNING id`, advisor, dept)
	lead := id(`INSERT INTO acq_leads(department_id,sales_id,customer_name,business_date,source,project,school_major,currency,status) VALUES($1,$2,'旧学生','2022-01-01','自建','项目','专业','CNY','已签单') RETURNING id`, dept, u)
	exec(`INSERT INTO acq_plans(lead_id,department_id,target_school,advisor_id) VALUES ($1,$2,'旧院校',$3)`, lead, dept, advisor)
	d := id(`INSERT INTO acq_deliveries(lead_id,position,content,target,status,notes) VALUES($1,0,'旧项目','初稿','open','历史') RETURNING id`, lead)
	f := id(`INSERT INTO file_upload_keys(user_id,binding_id,idempotency_key,request_digest) VALUES($1,$2,'preserved',$3) RETURNING id`, u, b, make([]byte, 32))
	exec(`INSERT INTO private_files(id,requested_department_id,verified_department_id,filename,content_type,byte_size,sha256,purpose,lead_id) VALUES($1,$2,$2,'历史.pdf','application/pdf',10,$3,'contract_original',$4)`, f, dept, make([]byte, 32), lead)
	sid := id(`INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES($1,$2,'旧学生') RETURNING id`, dept, u)
	contract := id(`INSERT INTO acq_contracts(lead_id,department_id,sales_id,student_id,student_choice,match_reason,original_file_id,amount,currency,signed_on,signed_version,binding_id,idempotency_key,request_digest) VALUES($1,$2,$3,$4,'new','历史',$5,99.99,'CNY','2022-01-01',2,$6,'old',$7) RETURNING id`, lead, dept, u, sid, f, b, make([]byte, 32))
	_, e = m.UpTo(ctx, 13)
	must(t, e)
	var preserved bool
	must(t, p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_plan_scope ep JOIN edu_delivery_scope ed USING(lead_id,student_id) WHERE ep.student_id=$1 AND ep.target_school='旧院校' AND ep.advisor_binding_id=$2 AND ed.id=$3 AND ed.content='旧项目')`, sid, a, d).Scan(&preserved))
	if !preserved {
		t.Fatal("B1 plan, delivery or advisor lost during migration")
	}
	rid := id(`INSERT INTO pub_resources(kind) VALUES('summer_camp') RETURNING id`)
	legacy := map[string]string{"": "none", "  无风险  ": "none", "正常": "none", " HIGH ": "high", "并非无风险，请核实": "unrated"}
	for note := range legacy {
		exec(`INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,week_start,policy_version,contact_result,output,feedback,teacher_progress,issue,risk) VALUES($1,$2,'2022-01-06','2022-01-03',1,'已联系','','','','',$3)`, sid, advisor, note)
	}
	_, e = m.Up(ctx)
	must(t, e)
	for note, level := range legacy {
		if got := id(`SELECT risk_level FROM edu_weekly_facts WHERE student_id=$1 AND actor_id=$2 AND risk=$3`, sid, advisor, note); got != level {
			t.Fatalf("upgraded note %q classified as %q, want %q", note, got, level)
		}
	}
	if _, err := p.Exec(ctx, `UPDATE edu_weekly_facts SET risk_level='none' WHERE student_id=$1`, sid); err == nil {
		t.Fatal("weekly facts lost immutability after backfill")
	}
	must(t, p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pub_resources WHERE id=$1 AND active_review IS NULL) AND NOT EXISTS(SELECT FROM pub_opportunities WHERE id=$1) AND EXISTS(SELECT FROM acq_contracts c JOIN private_files f ON f.id=c.original_file_id WHERE c.id=$2 AND c.student_id=$3 AND f.purpose='contract_original' AND f.id=$4 AND c.amount=99.99) AND NOT EXISTS(SELECT FROM edu_student_accounts WHERE student_id=$3)`, rid, contract, sid, f).Scan(&preserved))
	if !preserved {
		t.Fatal("unpublished content, private file, or unbound student changed scope on upgrade")
	}
	var active int
	must(t, p.QueryRow(ctx, `SELECT (SELECT count(*) FROM fin_dividend_grants)+(SELECT count(*) FROM pub_offers WHERE available)+(SELECT count(*) FROM edu_policies)+(SELECT count(*) FROM stu_archive_authorizations)`).Scan(&active))
	if active != 0 {
		t.Fatal("migration silently authorized production rules")
	}
}
