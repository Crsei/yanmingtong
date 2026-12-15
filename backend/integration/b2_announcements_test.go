//go:build integration

package integration_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"yanmingtong/backend/internal/announcements"
)

func TestB2AnnouncementInboxAndFiles(t *testing.T) {
	db := b5cPool(t)
	g := endpoint(t)
	dept := "B2A" + strings.ToUpper(nonce(t)[:8])
	academic := provision(t, g, dept, "academic")
	finance := academic.addRole(t, g, dept, "finance")
	self := academic.addRole(t, g, dept, "teacher")
	teacher := provision(t, g, dept, "teacher")
	advisor := teacher.addRole(t, g, dept, "advisor")
	peer := provision(t, g, dept, "teacher")
	foreign := provision(t, g, dept+"X", "teacher")
	departed := provision(t, g, dept, "teacher")
	const path = "/announcements"
	choices := decodeB1[announcements.Recipients](t, academic.call(t, "GET", path+"/recipients", nil, nil, 200))
	if len(choices.Items) != 4 {
		t.Fatal("picker did not exclude the sender and foreign department")
	}
	_, err := db.Exec(t.Context(), `UPDATE role_bindings SET valid_until=clock_timestamp() WHERE id=$1`, departed.grant)
	must(t, err)
	file := journeyFile(t, academic, "announcement", academic.dept)
	access := "/files/" + file + "/access"
	academic.call(t, "GET", access, nil, nil, 404)
	input := announcements.Input{Title: "评审安排", Body: "提交 50% 初稿", Deadline: "2020-05-01", TargetRole: "teacher", FileIDs: []string{file}, RecipientBindingIDs: []string{teacher.grant}}
	key := idKey(nonce(t))
	finance.call(t, "POST", path, input, key, 404)
	for _, invalid := range []member{departed, advisor, foreign, self} {
		bad := input
		bad.RecipientBindingIDs = []string{teacher.grant, invalid.grant}
		academic.call(t, "POST", path, bad, key, 409)
	}
	wrongFile := input
	wrongFile.FileIDs = []string{file, journeyFile(t, academic, "library_material", academic.dept)}
	academic.call(t, "POST", path, wrongFile, key, 404)
	if len(teacher.inbox(t, "").Items) != 0 {
		t.Fatal("a rejected selection partially delivered")
	}
	send := func() announcements.Announcement {
		t.Helper()
		return decodeB1[announcements.Announcement](t, academic.call(t, "POST", path, input, key, 201))
	}
	first := send()
	if first.ID == "" || first.ID != send().ID || first.ReadCount != 0 || first.RecipientCount != 1 || !first.Targeted || len(first.Recipients) != 1 || first.Recipients[0].BindingID != teacher.grant || first.SenderRole != "academic" || first.SenderName != academic.Identifier {
		t.Fatal("incorrect publication receipt or retry")
	}
	changed := input
	changed.Body = "另行通知"
	academic.call(t, "POST", path, changed, key, 409)
	academic.call(t, "POST", path, input, idKey(nonce(t)), 409)
	detail := path + "/" + first.ID
	for _, other := range []member{finance, self, advisor, peer, foreign} {
		other.call(t, "GET", detail, nil, nil, 404)
		other.call(t, "GET", access, nil, nil, 404)
		if len(other.inbox(t, "").Items) != 0 {
			t.Fatal("another identity received the announcement")
		}
	}
	for _, reader := range []member{academic, teacher} {
		if got := string(reader.call(t, "GET", access, nil, nil, 200).data); got != originalText {
			t.Fatal("announcement file content changed")
		}
	}
	v := decodeB1[announcements.Announcement](t, teacher.call(t, "GET", detail, nil, nil, 200))
	if v.Body != input.Body || v.Deadline != input.Deadline || len(v.Attachments) != 1 || v.Attachments[0].ID != file || v.Recipients != nil {
		t.Fatal("incorrect recipient projection or audience disclosure")
	}
	items := teacher.inbox(t, "").Items
	if len(items) != 1 || items[0].Kind != "department.announcement" || items[0].ResourceID != first.ID || items[0].ReadAt != nil {
		t.Fatal("publication was duplicated or reading the detail changed the read marker")
	}
	read := "/me/notifications/" + items[0].ID + "/read"
	advisor.call(t, "PUT", read, nil, nil, 404)
	teacher.call(t, "PUT", read, nil, nil, 204)
	teacher.call(t, "PUT", read, nil, nil, 204)
	if receipt := decodeB1[announcements.Announcement](t, academic.call(t, "GET", detail, nil, nil, 200)); receipt.ReadCount != 1 || receipt.RecipientCount != 1 {
		t.Fatal("read totals must count each delivered binding once")
	}
	second := decodeB1[announcements.Announcement](t, academic.call(t, "POST", path, announcements.Input{Title: "第二次通知", Body: "反馈提醒", TargetRole: "teacher"}, idKey(nonce(t)), 201))
	if second.RecipientCount != 2 || second.Targeted || second.Recipients != nil || second.Attachments == nil {
		t.Fatal("whole-role publication included stale identities or exposed a recipient list")
	}
	history := func(sender member, suffix string) announcements.Page {
		t.Helper()
		return decodeB1[announcements.Page](t, sender.call(t, "GET", path+suffix, nil, nil, 200))
	}
	page := history(academic, "?limit=1")
	if len(page.Items) != 1 || page.Items[0].ID != second.ID || page.NextCursor == "" {
		t.Fatal("expected newest publication and an exclusive cursor")
	}
	page = history(academic, "?limit=1&cursor="+page.NextCursor)
	if len(page.Items) != 1 || page.Items[0].ID != first.ID || page.NextCursor != "" || page.Items[0].ReadCount != 1 {
		t.Fatal("incorrect history page or live read totals")
	}
	day := first.CreatedAt.In(time.FixedZone("CST", 8*60*60)).Format(time.DateOnly)
	page = history(academic, "?keyword="+url.QueryEscape("%")+"&from="+day+"&to="+day)
	if len(page.Items) != 1 || page.Items[0].ID != first.ID || len(history(academic, "?to=2000-01-01").Items) != 0 || len(history(finance, "").Items) != 0 {
		t.Fatal("literal keyword, publication dates, or sender binding filter was ignored")
	}
	academic.call(t, "GET", path+"?from=2025-02-01&to=2025-01-01", nil, nil, 422)
	academic.call(t, "GET", path+"?from=2025-02-30", nil, nil, 422)
}

func TestB2AnnouncementDepartmentScope(t *testing.T) {
	db := b5cPool(t)
	g := endpoint(t)
	dept := "B2D" + strings.ToUpper(nonce(t)[:8])
	director := provision(t, g, dept, "director")
	finance := provision(t, g, dept, "finance")
	academic := provision(t, g, dept, "academic")
	teacher := provision(t, g, dept, "teacher")
	editor := teacher.addRole(t, g, dept, "editor")
	blogger := teacher.addRole(t, g, dept, "blogger")
	student := teacher.addRole(t, g, dept, "student")
	guest := teacher.addRole(t, g, dept, "guest")
	const path = "/announcements"
	input := announcements.Input{Title: "全员通知", Body: "月度会议"}
	for _, m := range []member{teacher, guest, student, editor} {
		m.call(t, "GET", path, nil, nil, 403)
		m.call(t, "GET", path+"/recipients", nil, nil, 403)
		m.call(t, "POST", path, input, idKey(nonce(t)), 403)
	}
	for _, m := range []member{academic, finance} {
		m.call(t, "POST", path, input, idKey(nonce(t)), 403)
	}
	for _, role := range []string{"guest", "student"} {
		bad := input
		bad.TargetRole = role
		director.call(t, "POST", path, bad, idKey(nonce(t)), 403)
	}
	advisors := input
	advisors.TargetRole = "advisor"
	finance.call(t, "POST", path, advisors, idKey(nonce(t)), 403)
	academic.call(t, "POST", path, advisors, idKey(nonce(t)), 409)
	advisor := teacher.addRole(t, g, dept, "advisor")
	academic.call(t, "POST", path, advisors, idKey(nonce(t)), 201)
	choices := decodeB1[announcements.Recipients](t, finance.call(t, "GET", path+"/recipients", nil, nil, 200))
	if len(choices.Items) != 1 || choices.Items[0].BindingID != teacher.grant {
		t.Fatal("finance can only address teachers")
	}
	teachers := input
	teachers.TargetRole = "teacher"
	teachers.FileIDs = []string{journeyFile(t, finance, "announcement", finance.dept)}
	finance.call(t, "POST", path, teachers, idKey(nonce(t)), 201)
	input.FileIDs = []string{journeyFile(t, director, "announcement", director.dept)}
	key := idKey(nonce(t))
	publishAll := func() announcements.Announcement {
		t.Helper()
		return decodeB1[announcements.Announcement](t, director.call(t, "POST", path, input, key, 201))
	}
	all := publishAll()
	staff := []member{academic, finance, teacher, editor, blogger, advisor}
	if all.RecipientCount != len(staff) || all.Targeted || all.TargetRole != "" {
		t.Fatal("director group should count every eligible identity, not user accounts")
	}
	detail := path + "/" + all.ID
	file := "/files/" + input.FileIDs[0] + "/access"
	for _, m := range staff {
		m.call(t, "GET", detail, nil, nil, 200)
		m.call(t, "GET", file, nil, nil, 200)
	}
	for _, m := range []member{guest, student} {
		m.call(t, "GET", detail, nil, nil, 403)
		mustStatus(t, m, "GET", file, nil, nil, 403, 404)
		if len(m.inbox(t, "").Items) != 0 {
			t.Fatal("internal announcement leaked into an excluded inbox")
		}
	}
	newHire := provision(t, g, dept, "sales")
	if replay := publishAll(); replay.ID != all.ID || replay.RecipientCount != all.RecipientCount {
		t.Fatal("a retry must not expand the original audience")
	}
	newHire.call(t, "GET", detail, nil, nil, 404)
	newHire.call(t, "GET", file, nil, nil, 404)
	_, err := db.Exec(t.Context(), `UPDATE users SET disabled_at=clock_timestamp() WHERE id=$1`, teacher.UserID)
	must(t, err)
	teacher.call(t, "GET", detail, nil, nil, 401)
	editor.call(t, "GET", file, nil, nil, 401)
	finance.call(t, "POST", path, announcements.Input{Title: "核对", Body: "课时", TargetRole: "teacher"}, idKey(nonce(t)), 409)
}
