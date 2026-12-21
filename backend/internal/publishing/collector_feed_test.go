package publishing

import (
	"strings"
	"testing"
)

func TestAtomNoticeAdmission(t *testing.T) {
	const raw = "https://example.invalid/index.xml"
	const start = `<feed xmlns="http://www.w3.org/2005/Atom">`
	const announcement = `<entry><title>报名</title><link rel="self" href="https://example.invalid/metadata"/><link rel="alternate" href="https://example.invalid/notice"/><content type="html">&lt;p&gt; 提前  批 &lt;/p&gt;&lt;script&gt;忽略&lt;/script&gt;</content></entry>`
	const remote = `<entry><link href="https://example.invalid/remote"/><content src="https://example.invalid/remote"/></entry>`
	const unapproved = `<entry><link href="https://example.invalid.evil.invalid/notice"/><summary>不可采集</summary></entry>`
	n, err := readFeed(raw, []byte(start+announcement+remote+unapproved+announcement+`</feed>`))
	if err != nil || len(n.urls) != 1 || n.urls[0] != "https://example.invalid/notice" || n.bodies[0] != "报名 提前 批" || n.skipped != 2 {
		t.Fatalf("unexpected discovery: %+v, %v", n, err)
	}
	for _, body := range []string{remote, unapproved, strings.Repeat(announcement, 201), strings.Replace(announcement, "提前", strings.Repeat("a", 65537), 1)} {
		if _, err := readFeed(raw, []byte(start+body+`</feed>`)); err == nil {
			t.Fatal("unusable or oversized index reported as a successful collection")
		}
	}
}
