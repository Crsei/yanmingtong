//go:build integration

package integration_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
)

func TestB1(t *testing.T) {
	if os.Getenv("B0_BIN_DIR") == "" || os.Getenv("B0_TEST_DATABASE_URL") == "" {
		t.Fatal("run bash integration/test-backend.sh b1 for disposable services")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	prefix := "B" + strings.ToUpper(nonce(t)[:8])
	dept := prefix + "A"
	other := prefix + "B"
	seller := provision(t, g, dept, "sales")
	colleague := provision(t, g, dept, "sales")
	blog := provision(t, g, dept, "blogger")
	blog2 := provision(t, g, dept, "blogger")
	teacher := provision(t, g, dept, "teacher")
	advisor := provision(t, g, dept, "advisor")
	fin := provision(t, g, dept, "finance")
	acad := fin.addRole(t, g, dept, "academic")
	departed := provision(t, g, dept, "finance")
	otherAcad := provision(t, g, other, "academic")
	otherFin := provision(t, g, other, "finance")
	otherSeller := provision(t, g, other, "sales")
	var major string
	must(t, db.QueryRow(ctx, "SELECT id::text FROM majors WHERE department_id=$1 AND code='STUDY'", seller.dept).Scan(&major))
	var referral acquisition.Referral
	var lead acquisition.Lead
	var plan acquisition.PlanView
	var original originalTicket
	var cmd acquisition.SignInput
	var signed acquisition.SignResult
	var signKey string
	if !t.Run("blogger_attribution_requires_manual_scoped_claim", func(t *testing.T) {
		promo := decodeB1[acquisition.Promotion](t, blog.call(t, "POST", "/blogger/promotions", acquisition.PromotionInput{Platform: "小红书", Account: "design-study", URL: "https://example.invalid/post/22", Notes: "验收记录"}, nil, 201))
		if p := pageB1[acquisition.Promotion](t, blog, "/blogger/promotions"); len(p.Items) != 1 || p.Items[0].ID != promo.ID {
			t.Fatal("blogger cannot find own promotion")
		}
		if p := pageB1[acquisition.Promotion](t, blog2, "/blogger/promotions"); len(p.Items) != 0 {
			t.Fatal("other blogger sees promotion")
		}
		ri := acquisition.ReferralInput{WechatName: "River", CustomerName: "林青", GroupedAt: time.Date(2022, 6, 10, 10, 0, 0, 0, time.UTC), Direction: "设计", Intention: "愿意咨询", Source: "图文", UnitPrice: "88.88", Currency: "CNY", PromotionID: promo.ID}
		blog2.call(t, "POST", "/blogger/leads", ri, nil, 404)
		referral = decodeB1[acquisition.Referral](t, blog.call(t, "POST", "/blogger/leads", ri, nil, 201))
		if referral.Signed {
			t.Fatal("unsigned referral shown as converted")
		}
		if p := pageB1[acquisition.Referral](t, blog2, "/blogger/leads"); len(p.Items) != 0 {
			t.Fatal("other blogger sees referral")
		}
		blog.call(t, "GET", "/sales/referrals", nil, nil, 403)
		if p := pageB1[acquisition.ReferralOffer](t, otherSeller, "/sales/referrals?q=River"); len(p.Items) != 0 {
			t.Fatal("referral offered cross department")
		}
		p := pageB1[acquisition.ReferralOffer](t, seller, "/sales/referrals?q=River")
		if len(p.Items) != 1 || p.Items[0].ID != referral.ID {
			t.Fatal("referral missing for sales claim")
		}
		lead = newLead(t, seller, ri.CustomerName, ri.WechatName, teacher.UserID, referral.ID)
		if lead.Origin != "blogger" || lead.Version != 1 || lead.Status != "待接待" || lead.Signed || lead.SalesID != seller.UserID {
			t.Fatal("wrong initial sales facts")
		}
		colleague.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 404)
		if p := pageB1[acquisition.Lead](t, colleague, "/sales/leads"); len(p.Items) != 0 {
			t.Fatal("unassigned salesperson sees customer")
		}
		if p := pageB1[acquisition.ReferralOffer](t, seller, "/sales/referrals"); len(p.Items) != 0 {
			t.Fatal("claimed referral still available")
		}
		dup := lead.LeadInput
		mustStatus(t, colleague, "POST", "/sales/leads", dup, nil, 404, 409)
	}) {
		return
	}
	if !t.Run("followup_states_preplanning_and_stable_deliveries", func(t *testing.T) {
		p := "/sales/leads/" + lead.ID
		mustStatus(t, seller, "POST", p+"/follow-ups", acquisition.FollowInput{ExpectedVersion: 1, Status: "已签单", Note: "绕过签约"}, nil, 422, 409)
		seller.call(t, "POST", p+"/follow-ups", acquisition.FollowInput{ExpectedVersion: 1, Status: "未知阶段", Note: "无效"}, nil, 422)
		statuses := []string{"一咨", "试听课进行中", "方案沟通第一轮", "方案沟通第二轮", "方案沟通第三轮", "合同修改敲定", "逼单", "暂缓跟进", "放弃签单", "待接待"}
		for _, s := range statuses {
			lead = decodeB1[acquisition.Lead](t, seller.call(t, "POST", p+"/follow-ups", acquisition.FollowInput{ExpectedVersion: lead.Version, Status: s, Note: "客户沟通记录"}, nil, 200))
			if lead.Status != s || lead.Signed {
				t.Fatalf("follow-up not recorded: %s", s)
			}
		}
		seller.call(t, "POST", p+"/follow-ups", acquisition.FollowInput{ExpectedVersion: 1, Status: "一咨", Note: "过期更新"}, nil, 409)
		hist := pageB1[acquisition.Follow](t, seller, p+"/follow-ups?limit=2")
		if len(hist.Items) != 2 || hist.NextCursor == "" {
			t.Fatal("no stable paginated follow-up history")
		}
		input := acquisition.PlanInput{ExpectedVersion: lead.Version, ServiceProfile: acquisition.ServiceProfile{Level: "本科", TargetSchool: "目标院校", Destination: "待录取", EntryDate: "2023-09-01", Cohort: "2023", ClassType: "规划", MajorID: major, AdvisorID: advisor.UserID, ServiceStatus: "准备中"}, DeliveryItems: []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "作品集", Target: "完整初稿", Deadline: "2022-08-01", Status: "未开始", Notes: "需教务复核"}}, {Deliverable: acquisition.Deliverable{Content: "面试", Target: "一次模拟"}}}}
		bad := input
		bad.ServiceProfile.AdvisorID = otherFin.UserID
		mustStatus(t, seller, "PUT", p+"/plan", bad, nil, 404, 422)
		plan = decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", p+"/plan", input, nil, 200))
		if len(plan.DeliveryItems) != 2 || plan.DeliveryItems[0].ID == "" || plan.DeliveryItems[1].ID == plan.DeliveryItems[0].ID {
			t.Fatal("draft deliveries lack stable identities")
		}
		input.ExpectedVersion = plan.Version
		input.DeliveryItems = []acquisition.Delivery{plan.DeliveryItems[1], plan.DeliveryItems[0]}
		input.DeliveryItems[0].Notes = "调整顺序后仍是同一交付"
		plan = decodeB1[acquisition.PlanView](t, seller.call(t, "PUT", p+"/plan", input, nil, 200))
		if plan.DeliveryItems[0].ID != input.DeliveryItems[0].ID || plan.ServiceProfile != input.ServiceProfile {
			t.Fatal("plan reordered or lost its fields/IDs")
		}
		read := decodeB1[acquisition.PlanView](t, seller.call(t, "GET", p+"/plan", nil, nil, 200))
		if read.Version != plan.Version || len(read.DeliveryItems) != 2 {
			t.Fatal("draft version not persisted")
		}
		lead = decodeB1[acquisition.Lead](t, seller.call(t, "GET", p, nil, nil, 200))
	}) {
		return
	}
	if !t.Run("private_original_and_fail_closed_financial_gate", func(t *testing.T) {
		colleague.call(t, "POST", "/uploads", docInput(colleague.dept, lead.ID), idKey(nonce(t)), 404)
		mustStatus(t, acad, "POST", "/uploads", docInput(acad.dept, lead.ID), idKey(nonce(t)), 403)
		original = startOriginal(t, seller, lead.ID)
		cmd = signCommand(lead, original.ID)
		signKey = nonce(t)
		seller.call(t, "POST", signPath(lead.ID), cmd, idKey(signKey), 409)
		original.finish(t, seller)
		if r := seller.call(t, "GET", "/files/"+original.ID+"/access", nil, nil, 200); !bytes.Equal(r.data, []byte(originalText)) {
			t.Fatal("original changed")
		}
		mustStatus(t, fin, "GET", "/files/"+original.ID+"/access", nil, nil, 404)
		mustStatus(t, acad, "GET", "/files/"+original.ID+"/access", nil, nil, 404)
		colleague.call(t, "GET", "/files/"+original.ID+"/access", nil, nil, 404)
		mustStatus(t, blog, "GET", "/files/"+original.ID+"/access", nil, nil, 403, 404)
		before := countFacts(t, ctx, db)
		missing := decodeB1[struct{ Code string }](t, seller.call(t, "POST", signPath(lead.ID), cmd, idKey(signKey), 409))
		if missing.Code != "fee_policy_missing" || before != countFacts(t, ctx, db) {
			t.Fatal("missing fee policy left business facts or unclear error: " + missing.Code)
		}
		publish(t, policyInput(seller.dept, "blogger", "blog-v1", "2022-01-01", "0.025"), true)
		stale := cmd
		stale.ExpectedVersion--
		seller.call(t, "POST", signPath(lead.ID), stale, idKey(nonce(t)), 409)
		colleague.call(t, "POST", signPath(lead.ID), cmd, idKey(nonce(t)), 404)
		// Fail exactly at durable enqueue, after the sign transaction has constructed its business facts.
		_, e := db.Exec(ctx, "ALTER TABLE river_job ADD CONSTRAINT b1_test_reject_dispatch CHECK (kind <> 'inbox_deliver_scoped') NOT VALID")
		must(t, e)
		t.Cleanup(func() {
			_, e := db.Exec(ctx, "ALTER TABLE river_job DROP CONSTRAINT IF EXISTS b1_test_reject_dispatch")
			must(t, e)
		})
		mustStatus(t, seller, "POST", signPath(lead.ID), cmd, idKey(signKey), 500, 503)
		if before != countFacts(t, ctx, db) {
			t.Fatal("late queue failure committed partial sign")
		}
		v := decodeB1[acquisition.Lead](t, seller.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 200))
		if v.Version != lead.Version || v.Signed {
			t.Fatal("rolled-back sign changed lead")
		}
	}) {
		return
	}
	if !t.Run("concurrent_sign_is_one_business_fact", func(t *testing.T) {
		replies := raceSign(t, seller, lead.ID, cmd, [2]string{signKey, signKey})
		signed = signature(t, replies[0])
		if v := signature(t, replies[1]); v != signed {
			t.Fatal("concurrent replay changed stable result")
		}
		confirm := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(lead.ID), cmd, idKey(signKey), 201))
		if confirm != signed {
			t.Fatal("subsequent replay changed result")
		}
		changed := cmd
		changed.Amount = "1000.21"
		seller.call(t, "POST", signPath(lead.ID), changed, idKey(signKey), 409)
		seller.call(t, "POST", signPath(lead.ID), cmd, idKey(nonce(t)), 409)
		v := decodeB1[acquisition.Lead](t, seller.call(t, "GET", "/sales/leads/"+lead.ID, nil, nil, 200))
		if !v.Signed || v.Status != "已签单" || v.Version != signed.Version || v.ContractAmount == "" ||
			v.StudentID != signed.StudentID || v.ContractID != signed.ContractID || v.OriginalFileID != original.ID || v.SignedOn != cmd.SignedOn {
			t.Fatal("sales view diverges from actual signed contract")
		}
		rr := pageB1[acquisition.Referral](t, blog, "/blogger/leads")
		if len(rr.Items) != 1 || !rr.Items[0].Signed || rr.Items[0].ID != referral.ID {
			t.Fatal("blogger conversion not linked to sign")
		}
		if rr := pageB1[acquisition.Referral](t, blog2, "/blogger/leads"); len(rr.Items) != 0 {
			t.Fatal("other blogger sees conversion")
		}
	}) {
		return
	}
	if !t.Run("separate_handoffs_files_notifications_and_exact_fees", func(t *testing.T) {
		academic := acad.call(t, "GET", "/academic/intakes", nil, nil, 200)
		assertNoFinanceFields(t, academic.data)
		ars := decodeB1[acquisition.Page[acquisition.AcademicIntake]](t, academic)
		if len(ars.Items) != 1 {
			t.Fatal("wrong academic intake count")
		}
		a := ars.Items[0]
		if a.StudentID != signed.StudentID || a.ServiceProfile != plan.ServiceProfile || len(a.DeliveryItems) != 2 || a.DeliveryItems[0] != plan.DeliveryItems[0] || a.AssignedStaff.AdvisorID != advisor.UserID || a.AssignedStaff.TeacherID != teacher.UserID {
			t.Fatal("academic did not get the original plan, assigned staff and immutable delivery identities")
		}
		assertNoFinanceFields(t, acad.call(t, "GET", "/academic/intakes/"+a.ID, nil, nil, 200).data)
		fp := pageB1[acquisition.FinanceIntake](t, fin, "/finance/contract-intakes")
		if len(fp.Items) != 1 {
			t.Fatal("wrong finance intake count")
		}
		f := fp.Items[0]
		if f.ID == a.ID || f.ContractID != signed.ContractID || f.StudentID != a.StudentID || f.OriginalFileRef != original.ID || f.Currency != "CNY" || f.ReceiptStatus == "" {
			t.Fatal("invalid finance intake projection")
		}
		fv := decodeB1[acquisition.FinanceIntake](t, fin.call(t, "GET", "/finance/contract-intakes/"+f.ID, nil, nil, 200))
		if fv != f {
			t.Fatal("finance list/detail disagree")
		}
		if r := fin.call(t, "GET", "/files/"+f.OriginalFileRef+"/access", nil, nil, 200); string(r.data) != originalText {
			t.Fatal("incorrect signed original")
		}
		otherFin.call(t, "GET", "/files/"+f.OriginalFileRef+"/access", nil, nil, 404)
		acad.call(t, "GET", "/finance/contract-intakes", nil, nil, 403)
		fin.call(t, "GET", "/academic/intakes", nil, nil, 403)
		otherAcad.call(t, "GET", "/academic/intakes/"+a.ID, nil, nil, 404)
		otherFin.call(t, "GET", "/finance/contract-intakes/"+f.ID, nil, nil, 404)
		if p := pageB1[acquisition.AcademicIntake](t, otherAcad, "/academic/intakes"); len(p.Items) > 0 {
			t.Fatal("cross-department intake listed")
		}
		_, e := db.Exec(ctx, "UPDATE role_bindings SET valid_until=clock_timestamp() WHERE id=$1", departed.grant)
		must(t, e)
		launch(t, "worker", "notification worker started")
		eventually(t, "grant-scoped finance+academic deliveries", func() bool { return len(fin.inbox(t, "").Items) == 1 && len(acad.inbox(t, "").Items) == 1 })
		nf := fin.inbox(t, "").Items[0]
		na := acad.inbox(t, "").Items[0]
		if nf.ResourceID != f.ID || nf.Kind != "finance.intake" || na.ResourceID != a.ID || na.Kind != "academic.intake" {
			t.Fatal("wrong resource in binding-specific notification")
		}
		acad.call(t, "PUT", "/me/notifications/"+nf.ID+"/read", nil, nil, 404)
		if len(otherFin.inbox(t, "").Items) > 0 {
			t.Fatal("cross-department notification")
		}
		var stray int
		must(t, db.QueryRow(ctx, "SELECT count(*) FROM inbox_notifications WHERE binding_id=$1", departed.grant).Scan(&stray))
		if stray != 0 {
			t.Fatal("delivered to an expired binding")
		}
		feePath := "/sales/students/" + a.StudentID + "/fees?currency=CNY"
		s := decodeB1[acquisition.FeeStatement](t, seller.call(t, "GET", feePath+"&limit=1", nil, nil, 200))
		expectAmounts(t, s.Overall, "35.01", "0", "35.01")
		if len(s.Sources.Items) != 1 || s.Sources.NextCursor == "" {
			t.Fatal("fee source page incomplete")
		}
		s2 := decodeB1[acquisition.FeeStatement](t, seller.call(t, "GET", feePath+"&limit=1&cursor="+s.Sources.NextCursor, nil, nil, 200))
		if len(s2.Sources.Items) != 1 || s.Sources.Items[0].ID == s2.Sources.Items[0].ID {
			t.Fatal("broken fee cursor")
		}
		expectAmounts(t, s2.Overall, "35.01", "0", "35.01")
		groups := map[string]acquisition.FeeTotals{}
		for _, gr := range s.Groups {
			groups[gr.Group] = gr.FeeTotals
		}
		expectAmounts(t, groups["personnel"], "25.01", "0", "25.01")
		expectAmounts(t, groups["blogger"], "10", "0", "10")
		expectAmounts(t, groups["consulting"], "0", "0", "0")
		expectAmounts(t, groups["operations"], "0", "0", "0")
		colleague.call(t, "GET", feePath, nil, nil, 404)
		blog.call(t, "GET", feePath, nil, nil, 403)
		sources := pageB1[acquisition.FeeSource](t, fin, "/finance/fee-sources?month=2022-06")
		if len(sources.Items) != 2 {
			t.Fatal("incorrect number of fee source facts")
		}
		for _, x := range sources.Items {
			if x.ContractID != signed.ContractID || x.StudentID != signed.StudentID || x.Month != "2022-06" || x.RuleVersion != "blog-v1" {
				t.Fatal("fee source lacks historical traceability")
			}
			if (x.Category == "blogger" && x.PayeeID != blog.UserID) || (x.Category == "sales" && x.PayeeID != seller.UserID) {
				t.Fatal("incorrect fee beneficiary")
			}
		}
		if p := pageB1[acquisition.FeeSource](t, otherFin, "/finance/fee-sources?month=2022-06"); len(p.Items) != 0 {
			t.Fatal("finance aggregation includes another department")
		}
		if p := pageB1[acquisition.FeeSource](t, fin, "/finance/fee-sources?month=2022-07"); len(p.Items) != 0 {
			t.Fatal("fee sources attributed to wrong month")
		}
		publish(t, policyInput(seller.dept, "blogger", "blog-v2", "2022-07-01", "0.04"), true)
		snapshot := decodeB1[acquisition.FeeStatement](t, seller.call(t, "GET", feePath, nil, nil, 200))
		expectAmounts(t, snapshot.Overall, "35.01", "0", "35.01")
		// Model a real allocation supplied by the payment owner. Neither signing nor reading creates one.
		source := sources.Items[0].ID
		payment := uuid.NewString()
		_, e = db.Exec(ctx, `INSERT INTO acq_fee_allocations(source_id,payment_id,amount) VALUES($1,$2,2.34)`, source, payment)
		must(t, e)
		split := decodeB1[acquisition.FeeStatement](t, seller.call(t, "GET", feePath, nil, nil, 200))
		expectAmounts(t, split.Overall, "35.01", "2.34", "32.67")
		if _, e = db.Exec(ctx, `INSERT INTO acq_fee_allocations(source_id,payment_id,amount) VALUES($1,$2,100)`, source, uuid.NewString()); e == nil {
			t.Fatal("overpayment accepted")
		}
	}) {
		return
	}
	t.Run("same_names_require_explicit_identity_and_original_is_not_reusable", func(t *testing.T) {
		publish(t, policyInput(seller.dept, "sales", "sales-v1", "2022-01-01", "0.025"), true)
		second := newLead(t, seller, lead.CustomerName, "Different", teacher.UserID, "")
		if second.Origin != "sales" {
			t.Fatal("sales-created origin lost")
		}
		path := "/sales/leads/" + second.ID + "/candidates"
		first := pageB1[acquisition.Candidate](t, seller, path)
		if len(first.Items) != 1 || first.Items[0].StudentID != signed.StudentID {
			t.Fatal("name match must be a candidate only")
		}
		ref := startOriginal(t, seller, second.ID)
		ref.finish(t, seller)
		secondCmd := signCommand(second, original.ID)
		seller.call(t, "POST", signPath(second.ID), secondCmd, idKey(nonce(t)), 404)
		secondCmd.OriginalFileID = ref.ID
		seller.call(t, "POST", signPath(second.ID), secondCmd, idKey(signKey), 409)
		res := raceSign(t, seller, second.ID, secondCmd, [2]string{nonce(t), nonce(t)})
		if res[0].code == 409 {
			res[0], res[1] = res[1], res[0]
		}
		s2 := signature(t, res[0])
		if res[1].code != 409 || s2.StudentID == signed.StudentID {
			t.Fatal("different keys duplicated a contract or auto-merged same name")
		}
		third := newLead(t, seller, "Another", lead.CustomerName, teacher.UserID, "")
		matches := pageB1[acquisition.Candidate](t, seller, "/sales/leads/"+third.ID+"/candidates")
		if len(matches.Items) != 2 {
			t.Fatalf("name/nickname ambiguity hidden: %d candidates", len(matches.Items))
		}
		otherLead := newLead(t, otherSeller, lead.CustomerName, lead.Nickname, "", "")
		outside := pageB1[acquisition.Candidate](t, otherSeller, "/sales/leads/"+otherLead.ID+"/candidates")
		if len(outside.Items) != 0 {
			t.Fatal("candidate list reveals another department's students")
		}
		fo := startOriginal(t, otherSeller, otherLead.ID)
		fo.finish(t, otherSeller)
		invalid := signCommand(otherLead, fo.ID)
		invalid.StudentChoice = "existing"
		invalid.StudentID = signed.StudentID
		otherSeller.call(t, "POST", signPath(otherLead.ID), invalid, idKey(nonce(t)), 404)
		doc := startOriginal(t, seller, third.ID)
		doc.finish(t, seller)
		sc := signCommand(third, doc.ID)
		sc.StudentChoice = "existing"
		sc.StudentID = uuid.NewString()
		seller.call(t, "POST", signPath(third.ID), sc, idKey(nonce(t)), 404)
		sc.StudentID = signed.StudentID
		sc.MatchReason = "销售现场核对签约人为第一位学生"
		actual := decodeB1[acquisition.SignResult](t, seller.call(t, "POST", signPath(third.ID), sc, idKey(nonce(t)), 201))
		if actual.StudentID != signed.StudentID || actual.ContractID == signed.ContractID {
			t.Fatal("explicit match did not attach a distinct contract to chosen student")
		}
		p := pageB1[acquisition.FinanceIntake](t, fin, "/finance/contract-intakes?limit=1")
		if len(p.Items) != 1 || p.NextCursor == "" {
			t.Fatal("missing intake cursor")
		}
		p2 := pageB1[acquisition.FinanceIntake](t, fin, "/finance/contract-intakes?limit=1&cursor="+p.NextCursor)
		if len(p2.Items) != 1 || p2.Items[0].ID == p.Items[0].ID {
			t.Fatal("intake cursor repeated")
		}
	})
	t.Run("explicit_referral_link_and_approved_fee_bases", func(t *testing.T) {
		approved := policyInput(seller.dept, "blogger", "special-bases", "2022-08-01", "0.01")
		approved["effectiveUntil"] = "2022-09-01"
		approved["rounding"] = "down"
		lines := []map[string]string{{"key": "per-referral", "category": "blogger", "group": "blogger", "payee": "blogger", "basis": "referral_unit_price", "rate": "0.5"}, {"key": "case-fee", "category": "channel", "group": "operations", "payee": "explicit", "payeeId": advisor.UserID, "basis": "fixed_amount", "amount": "1.235"}}
		approved["lines"] = lines
		lines[1]["payeeId"] = otherFin.UserID
		publish(t, approved, false)
		lines[1]["payeeId"] = advisor.UserID
		publish(t, approved, true)
		publish(t, approved, false)
		prepare := func(price string) (acquisition.Lead, acquisition.SignInput) {
			ri := acquisition.ReferralInput{WechatName: "新转介", GroupedAt: time.Date(2022, 7, 15, 12, 0, 0, 0, time.UTC), Direction: "理工", Intention: "已预约", Source: "视频", UnitPrice: price, Currency: "CNY"}
			r := decodeB1[acquisition.Referral](t, blog2.call(t, "POST", "/blogger/leads", ri, nil, 201))
			own := newLead(t, colleague, "客户乙", "新转介", "", "")
			link := acquisition.LinkInput{ExpectedVersion: own.Version, ReferralID: r.ID, MatchReason: "微信名由客户及博主双方确认"}
			seller.call(t, "PUT", "/sales/leads/"+own.ID+"/referral", link, nil, 404)
			own = decodeB1[acquisition.Lead](t, colleague.call(t, "PUT", "/sales/leads/"+own.ID+"/referral", link, nil, 200))
			if own.Origin != "blogger" || own.ReferralID != r.ID {
				t.Fatal("manual referral link lost")
			}
			doc := startOriginal(t, colleague, own.ID)
			doc.finish(t, colleague)
			sc := signCommand(own, doc.ID)
			sc.SignedOn = "2022-08-16"
			return own, sc
		}
		zero, z := prepare("0")
		p := decodeB1[struct{ Code string }](t, colleague.call(t, "POST", signPath(zero.ID), z, idKey(nonce(t)), 409))
		if p.Code != "fee_basis_unavailable" {
			t.Fatalf("missing referral basis: %s", p.Code)
		}
		l, sc := prepare("19.99")
		expired := sc
		expired.SignedOn = "2022-09-01"
		p = decodeB1[struct{ Code string }](t, colleague.call(t, "POST", signPath(l.ID), expired, idKey(nonce(t)), 409))
		if p.Code != "fee_policy_missing" {
			t.Fatalf("expired newest policy fell back: %s", p.Code)
		}
		sign := decodeB1[acquisition.SignResult](t, colleague.call(t, "POST", signPath(l.ID), sc, idKey(nonce(t)), 201))
		bill := decodeB1[acquisition.FeeStatement](t, colleague.call(t, "GET", "/sales/students/"+sign.StudentID+"/fees?currency=CNY", nil, nil, 200))
		expectAmounts(t, bill.Overall, "11.22", "0", "11.22")
		if len(bill.Sources.Items) != 2 {
			t.Fatal("missing approved component")
		}
		for _, row := range bill.Sources.Items {
			switch row.Category {
			case "blogger":
				expectAmounts(t, row.FeeTotals, "9.99", "0", "9.99")
				if row.PayeeID != blog2.UserID {
					t.Fatal("wrong referral payee")
				}
			case "channel":
				expectAmounts(t, row.FeeTotals, "1.23", "0", "1.23")
				if row.PayeeID != advisor.UserID {
					t.Fatal("wrong explicit payee")
				}
			default:
				t.Fatal("unapproved fee category")
			}
		}
		// A waiver is explicit. Even a referral with no positive unit price
		// can sign, without creating a zero-valued fee or changing old fees.
		waiver := policyInput(colleague.dept, "blogger", "waived", "2022-09-01", "0.01")
		waiver["noCommission"] = true
		publish(t, waiver, false)
		waiver["lines"] = []any{}
		publish(t, waiver, true)
		z.SignedOn = "2022-09-01"
		key := idKey(nonce(t))
		free := decodeB1[acquisition.SignResult](t, colleague.call(t, "POST", signPath(zero.ID), z, key, 201))
		var ok bool
		must(t, db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM acq_fee_waivers w JOIN acq_fee_policies p ON p.id=w.policy_id
			WHERE w.contract_id=$1 AND p.no_commission) AND NOT EXISTS(SELECT FROM acq_fee_sources WHERE contract_id=$1)
			AND (SELECT count(*) FROM acq_fee_sources WHERE contract_id=$2)=2`, free.ContractID, sign.ContractID).Scan(&ok))
		if !ok {
			t.Fatal("waiver or signed commission snapshot mismatch")
		}
	})
	t.Run("populated_contracts_prevent_partial_downgrade", func(t *testing.T) {
		before := countFacts(t, ctx, db)
		reset := exec.Command(filepath.Join(os.Getenv("B0_BIN_DIR"), "setup"), "db-down-all")
		reset.Env = append(os.Environ(), "B0_ALLOW_DB_RESET=yes")
		out, e := reset.CombinedOutput()
		if e == nil || !strings.Contains(string(out), "contract originals exist") {
			t.Fatalf("downgrade did not refuse before deletion: %v", e)
		}
		if before != countFacts(t, ctx, db) {
			t.Fatal("refused downgrade changed production facts")
		}
	})
}
