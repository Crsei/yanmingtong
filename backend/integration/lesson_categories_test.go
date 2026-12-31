//go:build integration

package integration_test

import (
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
)

func TestB4LessonCategoryPublication(t *testing.T) {
	const catalogue = "/finance/lesson-categories"
	const publication = "/system/admin/policy"
	type body = map[string]any
	ctx := t.Context()
	db := pilotDatabase(t)
	pool, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	auth := identity.New(pool)
	code, err := auth.IssueBootstrap(ctx)
	must(t, err)
	first, password := nonce(t), nonce(t)
	owner := account{Identifier: "POLICY-ADMIN"}
	must(t, auth.Bootstrap(ctx, identity.BootstrapInput{Code: code, Identifier: owner.Identifier, Name: "课时规则管理员", Department: "HQ", DepartmentName: "总部", Password: first}))
	must(t, db.QueryRow(ctx, `SELECT user_id FROM role_bindings`).Scan(&owner.UserID))
	g := endpoint(t)
	admin := newBrowser(t, g)
	admin.login(t, owner, first, "")
	admin.call(t, "POST", "/me/password", body{"oldPassword": first, "newPassword": password}, nil, 204)
	admin.login(t, owner, password, "")
	fin := provision(t, g, "BRANCH", "finance")
	teacher := provision(t, g, "BRANCH", "teacher")
	other := provision(t, g, "OTHER", "finance")
	read := func(m member) finance.LessonCategories {
		t.Helper()
		return decodeB1[finance.LessonCategories](t, m.call(t, "GET", catalogue, nil, nil, 200))
	}
	teacher.call(t, "GET", catalogue, nil, nil, 403)
	initial := read(fin)
	if len(initial.Policies) != 0 || len(initial.Tracks) != 3 {
		t.Fatal("the permitted matrix is not a published rate")
	}
	for _, track := range initial.Tracks {
		design := track.Track == "design"
		if slices.Contains(track.Categories, "portfolio") != design || slices.Contains(track.Categories, "design_software") != design || slices.Contains(track.Categories, "gpa") == design {
			t.Fatalf("invalid direction-specific category list: %v", track)
		}
		for _, common := range []string{"paper", "patent", "competition", "other"} {
			if !slices.Contains(track.Categories, common) {
				t.Fatalf("missing %s for %s", common, track.Track)
			}
		}
	}
	// A policy from the old desk has no separate approval number. Preserve
	// its exact identity, rate, reference and date interval across publication.
	var legacy string
	must(t, db.QueryRow(ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month)
	 VALUES($1,'lesson','portfolio','design','old','管理台发布业务规则','2025-01-01','2026-01-01','CNY',100,60,2,'half_up',false,true) RETURNING id`, fin.dept).Scan(&legacy))
	_, err = db.Exec(ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES($1,$2,'teacher','teacher fixture')`, fin.dept, teacher.UserID)
	must(t, err)
	fields := body{"版本编号": "new", "费用类型": "课时费", "课时方向": "设计", "业务类别": "portfolio", "生效日": "2026-01-01", "失效日": "2027-01-01", "币种": "CNY", "标准分钟": "45", "每课时单价": "112.98765432", "小数位": "2", "舍入": "向下截断", "允许部分付款": "是", "允许跨月": "否"}
	input := body{"data": body{"department": "BRANCH", "sheet": "费用标准", "fields": fields}}
	publish := func(status int) {
		t.Helper()
		admin.call(t, "POST", publication, input, nil, status)
	}
	publish(422)
	fields["审批依据"] = "批复-2026-01"
	fin.call(t, "POST", publication, input, nil, 403)
	fields["业务类别"] = "绩点"
	publish(422)
	fields["业务类别"], fields["课时方向"] = "作品集", "理工"
	publish(422)
	fields["课时方向"] = "设计"
	publish(204)
	fields["版本编号"], fields["币种"] = "overlap", "USD"
	publish(422)
	fields["课时方向"], fields["业务类别"] = "经管", "绩点"
	publish(422)

	published := read(fin)
	if len(published.Policies) != 2 || len(read(other).Policies) != 0 {
		t.Fatal("catalogue lost a version or crossed departments")
	}
	for _, p := range published.Policies {
		if p.ID == legacy {
			if p.ApprovalRef != "管理台发布业务规则" || p.Version != "old" || p.ValidUntil != "2026-01-01" {
				t.Fatal("legacy publication was rewritten")
			}
			continue
		}
		if p.Track != "design" || p.Category != "portfolio" || p.Version != "new" || p.ApprovalRef != "批复-2026-01" || p.Rate != "112.98765432" || p.MinutesPerUnit != 45 || p.Rounding != "down" || p.Digits != 2 || !p.AllowPartial || p.AllowCrossMonth {
			t.Fatalf("incomplete approved policy: %+v", p)
		}
		var audited bool
		must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM audit_log WHERE actor_id=$1 AND action='finance.config.insert' AND object_type='fin_policies' AND object_id=$2 AND reason=$3)`, owner.UserID, p.ID, p.ApprovalRef).Scan(&audited))
		if !audited {
			t.Fatal("approval reference or authenticated publisher missing from audit")
		}
	}
	tx, err := db.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	quote := func(day string) finance.LessonQuote {
		t.Helper()
		v, e := finance.QuoteLesson(ctx, tx, fin.dept, teacher.UserID, "portfolio", day, 45)
		must(t, e)
		return v
	}
	b4Amount(t, quote("2025-12-31").Amount, "75")
	b4Amount(t, quote("2026-01-01").Amount, "112.98")
	if missing := quote("2027-01-01"); missing.Amount != "" || missing.Message == "" {
		t.Fatal("expired publication supplied a default fee")
	}
	must(t, tx.Rollback(ctx))

	// Publishing a template updates the choices, never a price or another department.
	path := "/system/admin/deliveryTemplates?department=BRANCH"
	templates := decodeB1[[]acquisition.DeliveryTemplate](t, admin.call(t, "GET", path, nil, nil, 200))
	index := slices.IndexFunc(templates, func(v acquisition.DeliveryTemplate) bool { return v.Track == "文科" })
	if index < 0 {
		t.Fatal("missing humanities template")
	}
	custom := templates[index]
	custom.Terms.Items[0].Tasks[0].Category = "文献综述"
	custom.Terms.Items[0].Tasks[1].Category = "文献综述"
	admin.call(t, "POST", "/system/admin/deliveryTemplate", body{"data": body{"department": "BRANCH", "template": custom}}, nil, 204)
	has := func(m member, track string) bool {
		for _, row := range read(m).Tracks {
			if row.Track == track {
				return slices.Contains(row.Categories, "delivery:文献综述")
			}
		}
		return false
	}
	if !has(fin, "humanities") || has(fin, "design") || has(other, "humanities") || len(read(fin).Policies) != 2 {
		t.Fatal("derived categories leaked or created a fee")
	}
	fields["业务类别"], fields["币种"], fields["版本编号"] = "delivery:文献综述", "CNY", "custom"
	fields["课时方向"] = "理工"
	publish(422)
	fields["课时方向"] = "文科"
	publish(204)
	publish(422)
	fields["版本编号"], fields["业务类别"] = "paper-1", "论文"
	publish(204)
	fields["课时方向"], fields["每课时单价"] = "设计", "88"
	publish(204)
	tx2, err := db.Begin(ctx)
	must(t, err)
	defer tx2.Rollback(ctx)
	q, err := finance.QuoteLessonHours(ctx, tx2, teacher.dept, teacher.UserID, "other", "2026-06-01", "1.5", "文献综述")
	must(t, err)
	b4Amount(t, q.Amount, "225.97")
	ambiguous, err := finance.QuoteLessonHours(ctx, tx2, teacher.dept, teacher.UserID, "paper", "2026-06-01", "1.5", "论文")
	must(t, err)
	if ambiguous.Rate != "" {
		t.Fatal("unscoped ambiguous quote must not guess a direction")
	}

}
