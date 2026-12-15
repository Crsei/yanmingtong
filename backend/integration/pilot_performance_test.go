//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/students"
	"yanmingtong/backend/internal/teaching"
)

// Keep bulk facts and file metadata out of the database used by the restore drill.
// Only the freshly created database is migrated, analyzed and dropped.
func pilotDatabase(t *testing.T) *pgx.Conn {
	t.Helper()
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	u, err := url.Parse(dsn)
	if err != nil || os.Getenv("B0_BIN_DIR") == "" || dsn != os.Getenv("DATABASE_URL") ||
		(u.Scheme != "postgres" && u.Scheme != "postgresql") || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" ||
		(u.RawQuery != "" && u.RawQuery != "sslmode=disable") {
		t.Fatal("仅允许使用本机一次性集成测试环境：bash backend/integration/test-backend.sh b6")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	name := "pilot_" + nonce(t)
	ident := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE DATABASE "+ident+" TEMPLATE template0")
	must(t, err)
	t.Cleanup(func() {
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := admin.Exec(end, "DROP DATABASE "+ident)
		must(t, err)
	})
	u.Path = "/" + name
	t.Setenv("DATABASE_URL", u.String())
	t.Setenv("B0_TEST_DATABASE_URL", u.String())
	must(t, exec.CommandContext(ctx, filepath.Join(os.Getenv("B0_BIN_DIR"), "setup"), "db-up").Run())
	db, err := pgx.Connect(ctx, u.String())
	must(t, err)
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return db
}

func pilotSize(t *testing.T, key string, fallback, ceiling int) int {
	t.Helper()
	value, set := os.LookupEnv(key)
	if !set {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > ceiling {
		t.Fatalf("%s 必须是 1 至 %d 的整数", key, ceiling)
	}
	return n
}

// Set-based fixture writes only. Keep all FKs and the signing, revision and
// assignment triggers enabled. These reads need file metadata, not blob storage.
func seedPilot(t *testing.T, db *pgx.Conn, sales, teacher member, size, lessons int) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, q, args...)
		must(t, err)
	}
	exec(`CALL edu_publish_policy($1,1,'试点测试','UTC',2,false,ARRAY['open'],ARRAY['done'],1,'all',ARRAY[]::text[],'null')`, sales.dept)
	exec(`CALL edu_set_teacher_eligibility($1,'paper',true,'试点测试')`, teacher.grant)
	exec(`CREATE TEMP TABLE pilot ON COMMIT DROP AS
		SELECT '试点学生'||lpad(n::text,6,'0') AS name,gen_random_uuid() student_id,gen_random_uuid() lead_id,
		       gen_random_uuid() file_id,gen_random_uuid() contract_id,gen_random_uuid() delivery_id,
		       $2::uuid department_id,$3::uuid sales_id,$4::uuid binding_id,$5::uuid teacher_id
		FROM generate_series(1,$1::int) n`, size, sales.dept, sales.UserID, sales.grant, teacher.UserID)
	exec(`INSERT INTO acq_students(id,department_id,sales_id,customer_name)
		SELECT student_id,department_id,sales_id,name FROM pilot`)
	exec(`INSERT INTO acq_leads(id,department_id,sales_id,customer_name,business_date,source,project,school_major,teacher_id,currency,status,version)
		SELECT lead_id,department_id,sales_id,name,'2022-06-10','自建','论文指导','理工',teacher_id,'CNY','已签单',3 FROM pilot`)
	exec(`INSERT INTO acq_plans(lead_id,department_id,major_id,class_type,service_status)
		SELECT p.lead_id,p.department_id,m.id,'规划班','active' FROM pilot p JOIN majors m USING(department_id) WHERE m.code='STUDY'`)
	exec(`INSERT INTO acq_deliveries(id,lead_id,position,content,target,status,notes)
		SELECT delivery_id,lead_id,0,'论文指导','提交初稿','open','' FROM pilot`)
	exec(`INSERT INTO file_upload_keys(id,user_id,binding_id,idempotency_key,request_digest)
		SELECT file_id,sales_id,binding_id,file_id::text,sha256(uuid_send(file_id)) FROM pilot`)
	exec(`INSERT INTO private_files(id,requested_department_id,verified_department_id,filename,content_type,byte_size,sha256,purpose,lead_id)
		SELECT file_id,department_id,department_id,'试点.pdf','application/pdf',octet_length($1::bytea),sha256($1::bytea),'contract_original',lead_id
		FROM pilot`, []byte(originalText))
	exec(`INSERT INTO acq_contracts(id,lead_id,department_id,sales_id,student_id,student_choice,match_reason,original_file_id,
		amount,currency,signed_on,signed_version,binding_id,idempotency_key,request_digest)
		SELECT contract_id,lead_id,department_id,sales_id,student_id,'new','独立测试档案',file_id,
		1000.25,'CNY','2022-06-14',3,binding_id,contract_id::text,sha256(uuid_send(contract_id)) FROM pilot`)
	exec(`INSERT INTO acq_finance_intakes(contract_id,department_id) SELECT contract_id,department_id FROM pilot`)
	exec(`INSERT INTO acq_academic_intakes(contract_id,department_id) SELECT contract_id,department_id FROM pilot`)
	exec(`UPDATE edu_services d SET kind='paper',teacher_binding_id=$1,version=d.version+1 FROM pilot p WHERE d.id=p.delivery_id`, teacher.grant)
	exec(`CREATE TEMP TABLE pilot_lessons ON COMMIT DROP AS
		SELECT p.delivery_id,p.student_id,p.teacher_id,gen_random_uuid() progress_id,90*n/$1::int percent,
		       timestamptz '2022-07-01 09:00+00' + (n-1)*interval '24 hours' started_at
		FROM pilot p CROSS JOIN generate_series(1,$1::int) n`, lessons)
	exec(`INSERT INTO edu_progress_facts(id,delivery_id,teacher_id,percent,description,service_progress,created_at)
		SELECT progress_id,delivery_id,teacher_id,percent,'内部批注','论文进展',started_at FROM pilot_lessons`)
	exec(`INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url)
		SELECT delivery_id,student_id,teacher_id,(started_at AT TIME ZONE 'UTC')::date,started_at,started_at+interval '90 minutes',
		90,1.5,'paper',progress_id,'https://example.invalid/'||progress_id::text FROM pilot_lessons`)
	must(t, tx.Commit(ctx))
	_, err = db.Exec(ctx, `ANALYZE acq_students,acq_leads,acq_contracts,acq_finance_intakes,edu_plans,edu_services,edu_revisions,edu_progress_facts,edu_lesson_facts`)
	must(t, err)
}

// Measure the API through receipt of the full body; client assertions and JSON
// decoding are outside the timings. Follow every cursor, including a short tail.
func pilotPages[T any](t *testing.T, actor member, path string, size int, check func(T) string) {
	t.Helper()
	var first, slowest, total time.Duration
	var cursor string
	for offset := 0; offset < size; offset += 100 {
		query := path + "?limit=100"
		if cursor != "" {
			query += "&cursor=" + url.QueryEscape(cursor)
		}
		start := time.Now()
		r := actor.call(t, "GET", query, nil, nil, 200)
		elapsed := time.Since(start)
		if offset == 0 {
			first = elapsed
		}
		total += elapsed
		slowest = max(slowest, elapsed)
		page := decodeB1[acquisition.Page[T]](t, r)
		if len(page.Items) != min(100, size-offset) {
			t.Fatalf("%s 第 %d 条起返回 %d 条，预期总数 %d", path, offset+1, len(page.Items), size)
		}
		for _, item := range page.Items {
			id := check(item)
			if id <= cursor {
				t.Fatalf("%s 存在重复或乱序记录", path)
			}
			cursor = id
		}
		if offset+len(page.Items) == size {
			cursor = ""
		}
		if page.NextCursor != cursor {
			t.Fatalf("%s 翻页游标错误", path)
		}
	}
	t.Logf("GET %s：%d 条，首页 %s，最慢页 %s，分页合计 %s", path, size, first, slowest, total)
}

func TestB6PilotPerformance(t *testing.T) {
	size := pilotSize(t, "YMT_PILOT_STUDENTS", 1000, 10000)
	lessons := pilotSize(t, "YMT_PILOT_LESSONS_PER_STUDENT", 10, 100)
	if size*lessons > 100000 {
		t.Fatal("试点课时记录总数不能超过 100000")
	}
	db := pilotDatabase(t)
	g := endpoint(t)
	code := "P" + strings.ToUpper(nonce(t)[:8])
	sales := provision(t, g, code, "sales")
	director := provision(t, g, code, "director")
	fin := provision(t, g, code, "finance")
	teacher := provision(t, g, code, "teacher")
	academicStaff := provision(t, g, code, "academic")
	other := provision(t, g, code, "teacher")
	foreign := director.addRole(t, g, code+"B", "director")

	start := time.Now()
	seedPilot(t, db, sales, teacher, size, lessons)
	t.Logf("试点规模：学生 %d，合同 %d，课时记录 %d，批量写入及 ANALYZE %s", size, size, size*lessons, time.Since(start))
	get := func(actor member, path string) reply {
		t.Helper()
		start := time.Now()
		r := actor.call(t, "GET", path, nil, nil, 200)
		t.Logf("GET %s：%s，%d 字节", path, time.Since(start), len(r.data))
		return r
	}

	names := make(map[string]string, size)
	pilotPages(t, director, "/students", size, func(s students.DirectorStudent) string {
		if !strings.HasPrefix(s.Name, "试点学生") || s.ClassType != "规划班" || s.SchoolMajor != "理工" {
			t.Fatal("学生名册与签单方案不一致")
		}
		names[s.ID] = s.Name
		return s.ID
	})
	const contracts = "/finance/contract-intakes"
	var sample acquisition.FinanceIntake
	pilotPages(t, fin, contracts, size, func(c acquisition.FinanceIntake) string {
		if c.CustomerName == "" || c.CustomerName != names[c.StudentID] || c.ContractID == "" || c.OriginalFileRef == "" ||
			c.Currency != "CNY" || c.SalesID != sales.UserID || c.TeacherID != teacher.UserID {
			t.Fatal("合同与学生、销售、教师或原件关联错误")
		}
		b4Amount(t, c.Amount, "1000.25")
		delete(names, c.StudentID) // Exactly one contract per student, even across pages.
		if c.CustomerName == "试点学生000001" {
			sample = c
		}
		return c.ID
	})
	if sample.ID == "" {
		t.Fatal("缺少指定学生的合同")
	}
	if detail := decodeB1[acquisition.FinanceIntake](t, get(fin, contracts+"/"+sample.ID)); detail != sample {
		t.Fatal("财务合同详情与列表不一致")
	}
	search := decodeB1[students.DirectorPage](t, get(director, "/students?q="+url.QueryEscape(sample.CustomerName)))
	if len(search.Items) != 1 || search.Items[0].ID != sample.StudentID {
		t.Fatal("学生姓名检索未定位到合同对应学生")
	}
	overviewPath := "/students/" + sample.StudentID + "/overview"
	raw := get(director, overviewPath)
	if bytes.Contains(raw.data, []byte("example.invalid")) || bytes.Contains(raw.data, []byte("内部批注")) {
		t.Fatal("主管视图泄漏课时凭据或内部批注")
	}
	view := decodeB1[students.Overview](t, raw)
	if len(view.Tasks) != 1 || len(view.Lessons) != lessons || len(view.Progress) != lessons || len(view.Totals) != 1 || view.Totals[0].Contracts == nil {
		t.Fatal("学生概览的任务、进度、课时或合同有误")
	}
	b4Amount(t, view.Totals[0].Contracts.Receivable, sample.Amount)
	taskPath := "/teaching/tasks/" + view.Tasks[0].ID
	task := decodeB1[teaching.Task](t, get(teacher, taskPath))
	if task.Delivery.StudentID != sample.StudentID || len(task.Lessons) != lessons || len(task.Progress) != lessons {
		t.Fatal("教师任务未返回该学生的完整课时和进度")
	}
	for i, lesson := range task.Lessons {
		if lesson.ID != view.Lessons[i].ID || lesson.ProgressID != task.Progress[i].ID || lesson.Minutes != 90 || lesson.TeacherID != teacher.UserID {
			t.Fatal("教师课时与进度、主管概览不一致")
		}
	}
	roster := decodeB1[academic.Overview](t, get(academicStaff, "/academic/overview"))
	if len(roster.Items) != size {
		t.Fatalf("教务总览返回 %d 项，预期 %d 项", len(roster.Items), size)
	}
	for _, row := range roster.Items {
		if row.LatestLesson == nil || *row.LatestLesson != task.Lessons[0].EndedAt || row.TeacherName == nil || *row.TeacherName != teacher.Identifier {
			t.Fatal("教务总览的末次授课时间或教师错误")
		}
	}

	const performance = "/management/performance?year=2022"
	const quality = "/management/service-quality"
	p := decodeB1[finance.Performance](t, get(director, performance))
	if p.Students != size || len(p.Currencies) != 1 || p.Currencies[0].Currency != "CNY" {
		t.Fatal("经营统计未覆盖全部签单学生")
	}
	cents := size * 100025
	want := fmt.Sprintf("%d.%02d", cents/100, cents%100)
	b4Amount(t, p.Currencies[0].Receivable, want)
	b4Amount(t, p.Currencies[0].Outstanding, want)
	q := decodeB1[finance.Quality](t, get(director, quality))
	if q.Students != size || q.FollowupEligible != size || q.LessonMinutes != size*lessons*90 {
		t.Fatalf("服务质量统计错误：%+v", q)
	}
	b4Amount(t, q.AverageProgress, "90")

	other.call(t, "GET", taskPath, nil, nil, 404)
	teacher.call(t, "GET", quality, nil, nil, 403)
	director.call(t, "GET", contracts, nil, nil, 403)
	foreign.call(t, "GET", overviewPath, nil, nil, 404)
	outside := decodeB1[finance.Performance](t, foreign.call(t, "GET", performance, nil, nil, 200))
	if outside.Students != 0 || len(outside.Currencies) != 0 {
		t.Fatal("切换部门后仍可读取试点经营统计")
	}
}
