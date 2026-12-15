package inbox

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

func TestExternalInboxAlerts(t *testing.T) {
	api, db := testPools(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := api.Exec(ctx, sql, args...)
		must(t, err)
	}
	id := func(sql string, args ...any) string {
		t.Helper()
		var v string
		must(t, api.QueryRow(ctx, sql, args...).Scan(&v))
		return v
	}
	dept := id(`INSERT INTO departments(code,name) VALUES ('ALERTS','测试') RETURNING id::text`)
	outside := id(`INSERT INTO departments(code,name) VALUES ('OTHER','其他') RETURNING id::text`)
	user := id(`INSERT INTO users(display_name,password_hash) VALUES ('内部姓名','unusable') RETURNING id::text`)
	grant := func(d string) string {
		return id(`INSERT INTO role_bindings(user_id,department_id,role) VALUES ($1,$2,'academic') RETURNING id::text`, user, d)
	}
	first, second, wrong, unmapped := grant(dept), grant(dept), grant(outside), grant(dept)
	notify := func(binding, key string) {
		exec(`INSERT INTO inbox_notifications(recipient_id,binding_id,kind,event_key,resource_id)
			VALUES ($1,$2,'academic.intake',$3,gen_random_uuid()) ON CONFLICT DO NOTHING`, user, binding, key)
	}
	var sends int
	ok := true
	route := AlertRoute{Fingerprint: "group", DepartmentID: dept, BindingIDs: []string{first, second, wrong}, Send: func(context.Context) bool {
		sends++
		return ok
	}}
	enable := func() { must(t, ConfigureAlerts(ctx, db, []AlertRoute{route})) }
	due := func() { exec(`UPDATE inbox_external_routes SET next_attempt_at=now()-interval '1 second'`) }
	dispatch := func(want int) {
		t.Helper()
		must(t, dispatchAlert(ctx, db, route))
		if sends != want {
			t.Fatalf("got %d group alerts, want %d", sends, want)
		}
	}
	// Direct inserts and River work queued while disabled are never backfilled.
	notify(first, "old")
	must(t, ConfigureAlerts(ctx, db, nil))
	dispatch(0)
	enable()
	must(t, persist(ctx, db, delivery{RecipientID: user, EventKey: "replayed", KindCode: "academic.intake", ResourceID: uuid.NewString()}, first, time.Unix(1, 0)))
	notify(wrong, "foreign")
	notify(unmapped, "different grant of the same user")
	notify(first, "already read")
	exec(`UPDATE inbox_notifications SET read_at=now() WHERE event_key='already read'`)
	dispatch(0)

	// Project a real River fanout and a duplicate. Deliver just one group hint.
	s, err := New(db)
	must(t, err)
	jobs, unsub := s.jobs.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer unsub()
	r := ScopedDelivery{RecipientID: user, BindingID: first, Kind: "academic.intake", EventKey: "shared", ResourceID: uuid.NewString()}
	r2 := r
	r2.BindingID = second
	must(t, pgx.BeginFunc(ctx, api, func(tx pgx.Tx) error {
		return s.EnqueueScopedMany(ctx, tx, []ScopedDelivery{r, r2, r})
	}))
	must(t, s.Start(ctx))
	defer func() { must(t, s.Stop(ctx)) }()
	for range 3 {
		select {
		case ev := <-jobs:
			if ev == nil || ev.Kind != river.EventKindJobCompleted {
				t.Fatal("River delivery failed")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	// Another worker must not duplicate a claimed batch during the HTTP call.
	send := route.Send
	route.Send = func(ctx context.Context) bool {
		other := route
		other.Send = func(context.Context) bool {
			t.Fatal("concurrent duplicate send")
			return false
		}
		must(t, dispatchAlert(ctx, db, other))
		return send(ctx)
	}
	dispatch(1)
	route.Send = send
	due()
	notify(first, "shared")
	dispatch(1)
	if id(`SELECT count(*)::text FROM inbox_notifications WHERE event_key='shared' AND read_at IS NULL AND external_done`) != "2" {
		t.Fatal("fanout, deduplication or read state changed")
	}

	// Failures survive a restart but cannot bypass a revoked grant or replay
	// indefinitely. Release retry deadlines in SQL rather than sleeping.
	ok = false
	notify(second, "revoked")
	dispatch(2)
	enable()
	dispatch(2)
	exec(`UPDATE role_bindings SET valid_until=statement_timestamp() WHERE id=$1`, second)
	due()
	dispatch(2)
	notify(first, "disabled account")
	exec(`UPDATE users SET disabled_at=now() WHERE id=$1`, user)
	dispatch(2)
	exec(`UPDATE users SET disabled_at=NULL WHERE id=$1`, user)
	notify(first, "exhaust")
	for i := 1; i <= 4; i++ {
		due()
		dispatch(2 + i)
	}
	due()
	dispatch(6)
	notify(first, "pending")
	dispatch(7)
	must(t, ConfigureAlerts(ctx, db, nil))
	notify(first, "disabled")
	enable()
	dispatch(7)
	ok = true

	// A real directly inserted DDL has no River job. Recheck revision and
	// deadline: a completion between attempts must suppress an obsolete hint.
	exec(`CALL edu_publish_policy($1,1,'测试','UTC',3,false,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null')`, dept)
	lead := id(`INSERT INTO acq_leads(department_id,sales_id,customer_name,business_date,source,project,school_major,currency)
		VALUES ($1,$2,'学员',current_date,'s','p','m','CNY') RETURNING id::text`, dept, user)
	exec(`INSERT INTO acq_plans(lead_id,department_id) VALUES ($1,$2)`, lead, dept)
	student := id(`INSERT INTO acq_students(department_id,sales_id,customer_name) VALUES ($1,$2,'学员') RETURNING id::text`, dept, user)
	exec(`INSERT INTO edu_plans(lead_id,student_id,department_id,level,target_school,destination,cohort,class_type,service_status)
		VALUES ($1,$2,$3,'','','','','','')`, lead, student, dept)
	deliveryID := id(`INSERT INTO acq_deliveries(lead_id,position,content,target,status,notes) VALUES($1,0,'任务','目标','open','') RETURNING id::text`, lead)
	exec(`INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes)
		VALUES($1,$2,'paper','任务','目标',current_date-7,'open','')`, deliveryID, lead)
	exec(`INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
		VALUES ($1,$2,'edu.ddl.overdue:'||$3::uuid||':1:1','edu.ddl.overdue',$3::uuid)`, user, first, deliveryID)
	ok = false
	dispatch(8)
	exec(`UPDATE edu_services SET status='done',version=version+1 WHERE id=$1`, deliveryID)
	due()
	ok = true
	dispatch(8)

	// Account-wide file notices must go only to the uploading grant.
	for _, binding := range []string{unmapped, first} {
		file := id(`INSERT INTO file_upload_keys(user_id,binding_id,idempotency_key,request_digest)
			VALUES ($1,$2,'upload',decode(repeat('00',32),'hex')) RETURNING id::text`, user, binding)
		exec(`INSERT INTO private_files(id,requested_department_id,verified_department_id,filename,content_type,byte_size,sha256)
			VALUES ($1,$2,$2,'隐私文件','application/pdf',1,decode(repeat('00',32),'hex'))`, file, dept)
		exec(`INSERT INTO inbox_notifications(recipient_id,event_key,kind,resource_id) VALUES ($1,'file.ready:'||$2::uuid,'file.ready',$2::uuid)`, user, file)
		if binding == first {
			dispatch(9)
		} else {
			dispatch(8)
		}
	}

	// A transient error followed by a restart should deliver just once after
	// recovery. No successful external send acknowledges the user's inbox.
	due()
	notify(first, "recover")
	ok = false
	dispatch(10)
	enable()
	due()
	ok = true
	dispatch(11)
	due()
	dispatch(11)
	if id(`SELECT count(*)::text FROM inbox_notifications WHERE event_key='recover'
		AND read_at IS NULL AND external_attempts=2 AND external_done`) != "1" {
		t.Fatal("recovered notification was lost, duplicated or marked read")
	}
}
