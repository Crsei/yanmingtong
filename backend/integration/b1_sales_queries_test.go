//go:build integration

package integration_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"yanmingtong/backend/internal/acquisition"
)

func TestB1SalesQueries(t *testing.T) {
	g := endpoint(t)
	dept := "Q" + strings.ToUpper(nonce(t)[:8])
	sales := provision(t, g, dept, "sales")
	colleague := provision(t, g, dept, "sales")
	otherDept := sales.addRole(t, g, dept+"B", "sales")
	blog := provision(t, g, dept, "blogger")

	const term = "星Ab%_"
	const leads = "/sales/leads"
	followPath := func(l acquisition.Lead) string { return leads + "/" + l.ID + "/follow-ups" }
	follow := func(t *testing.T, actor member, l acquisition.Lead, status, note string) acquisition.Lead {
		t.Helper()
		return decodeB1[acquisition.Lead](t, actor.call(t, "POST", followPath(l), acquisition.FollowInput{ExpectedVersion: l.Version, Status: status, Note: note}, nil, 200))
	}
	// Leave the smallest ID in a different status: filtering after LIMIT will miss a match.
	owned := []acquisition.Lead{
		newLead(t, sales, "客户"+term+"甲", "", "", ""), newLead(t, sales, "客户"+term+"乙", "", "", ""),
		newLead(t, sales, "客户丙", "昵称"+term+"丙", "", ""), newLead(t, sales, "客户丁", "昵称"+term+"丁", "", ""),
	}
	slices.SortFunc(owned, func(a, b acquisition.Lead) int { return strings.Compare(a.ID, b.ID) })
	for i := 1; i < len(owned); i++ {
		owned[i] = follow(t, sales, owned[i], "一咨", "初次沟通")
	}
	for _, nearMatch := range []string{"星Ab多字_", "星Ab%字"} {
		follow(t, sales, newLead(t, sales, nearMatch, "", "", ""), "一咨", "初次沟通")
	}
	ref := decodeB1[acquisition.Referral](t, blog.call(t, "POST", "/blogger/leads", acquisition.ReferralInput{
		WechatName: term, GroupedAt: time.Date(2025, 1, 10, 8, 0, 0, 0, time.UTC), Direction: "设计", Intention: "咨询", Source: "图文", UnitPrice: "10", Currency: "CNY",
	}, nil, 201))
	linked := follow(t, sales, newLead(t, sales, term, "", "", ref.ID), "一咨", "初次沟通")
	foreign := follow(t, colleague, newLead(t, colleague, term, "", "", ""), "一咨", "同部门其他销售")
	outside := follow(t, otherDept, newLead(t, otherDept, term, "", "", ""), "一咨", "相同销售其他部门")

	t.Run("literal_combined_filters_before_paging", func(t *testing.T) {
		filters := url.Values{"q": {"  星aB%_  "}, "status": {"一咨"}, "origin": {"sales"}, "limit": {"2"}}
		list := func(actor member) acquisition.Page[acquisition.Lead] { return pageB1[acquisition.Lead](t, actor, leads+"?"+filters.Encode()) }
		assertIDs := func(p acquisition.Page[acquisition.Lead], want ...string) {
			t.Helper()
			var got []string
			for _, item := range p.Items {
				got = append(got, item.ID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("lead IDs: got %v want %v", got, want)
			}
		}
		p := list(sales)
		assertIDs(p, owned[1].ID, owned[2].ID)
		if p.NextCursor != owned[2].ID {
			t.Fatalf("incorrect page boundary: %s", p.NextCursor)
		}
		filters.Set("cursor", p.NextCursor)
		p = list(sales)
		assertIDs(p, owned[3].ID)
		if p.NextCursor != "" {
			t.Fatal("unexpected continuation after last filtered lead")
		}
		filters.Del("cursor")
		assertIDs(list(colleague), foreign.ID)
		assertIDs(list(otherDept), outside.ID)
		filters.Set("origin", "blogger")
		assertIDs(list(sales), linked.ID)
		filters.Set("status", "已签单")
		assertIDs(list(sales))
		blog.call(t, "GET", leads+"?"+filters.Encode(), nil, nil, 403)
		for _, bad := range []string{"status=closed", "origin=unassigned", "q=" + url.QueryEscape(strings.Repeat("星", 129))} {
			sales.call(t, "GET", leads+"?"+bad, nil, nil, 422)
		}
		sales.call(t, "GET", leads+"?q="+url.QueryEscape(strings.Repeat("星", 128)), nil, nil, 200)
	})

	t.Run("recent_history_seeks_within_owned_lead", func(t *testing.T) {
		l := follow(t, sales, owned[1], "暂缓跟进", "稍后再联系")
		history := followPath(l)
		page := func(query string) acquisition.Page[acquisition.Follow] { return pageB1[acquisition.Follow](t, sales, history+"?"+query) }
		first := page("order=recent&limit=1")
		if len(first.Items) != 1 || first.Items[0].Version != l.Version || first.Items[0].Status != l.Status || first.Items[0].Note != "稍后再联系" || first.NextCursor != first.Items[0].ID {
			t.Fatal("recent page did not begin at the latest recorded version")
		}
		l = follow(t, sales, l, "一咨", "重新联系")
		rest := page("order=recent&limit=2&cursor=" + first.NextCursor)
		if len(rest.Items) != 2 || rest.Items[0].Version != 2 || rest.Items[1].Version != 1 || rest.NextCursor != "" {
			t.Fatal("new follow-up changed an existing continuation")
		}
		latest := page("order=recent&limit=1")
		if len(latest.Items) != 1 || latest.Items[0].Version != l.Version || latest.Items[0].Note != "重新联系" {
			t.Fatal("fresh history missed the newly recorded follow-up")
		}
		for _, fixture := range []struct {
			actor member
			lead  acquisition.Lead
		}{{sales, linked}, {colleague, foreign}, {otherDept, outside}} {
			p := pageB1[acquisition.Follow](t, fixture.actor, followPath(fixture.lead)+"?order=recent&limit=1")
			if p.NextCursor == "" {
				t.Fatal("expected continuation on unrelated lead")
			}
			r := page("order=recent&cursor=" + p.NextCursor)
			if len(r.Items) != 0 || r.NextCursor != "" {
				t.Fatal("foreign cursor supplied a boundary for this lead")
			}
		}
		if p := page("order=recent&cursor=" + uuid.NewString()); len(p.Items) != 0 || p.NextCursor != "" {
			t.Fatal("unknown cursor distinguishable from foreign cursor")
		}
		colleague.call(t, "GET", history+"?order=recent", nil, nil, 404)
		otherDept.call(t, "GET", history+"?order=recent", nil, nil, 404)
		blog.call(t, "GET", history+"?order=recent", nil, nil, 403)
		sales.call(t, "GET", history+"?order=asc", nil, nil, 422)

		// The legacy cursor remains an exclusive ascending UUID, not a version anchor.
		ids := []string{rest.Items[0].ID, rest.Items[1].ID, first.Items[0].ID, latest.Items[0].ID}
		slices.Sort(ids)
		legacy := page("limit=2")
		if len(legacy.Items) != 2 || legacy.Items[0].ID != ids[0] || legacy.Items[1].ID != ids[1] || legacy.NextCursor != ids[1] {
			t.Fatal("legacy first page is no longer ordered by UUID")
		}
		legacy = page("limit=2&cursor=" + legacy.NextCursor)
		if len(legacy.Items) != 2 || legacy.Items[0].ID != ids[2] || legacy.Items[1].ID != ids[3] || legacy.NextCursor != "" {
			t.Fatal("legacy UUID continuation changed")
		}
	})
}
