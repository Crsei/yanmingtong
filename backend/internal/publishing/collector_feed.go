package publishing

import (
	"context"
	"encoding/xml"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

// An index grants access only to its own payload. The canonical item link is
// provenance and identity, never a target for a second network request.
type feedItem struct {
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Encoded     string `xml:"encoded"`
	Content     string `xml:"content"`
	Summary     string `xml:"summary"`
	Links       []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
}

type notices struct {
	urls, bodies []string
	skipped      int
}

func readFeed(raw string, data []byte) (notices, error) {
	var out notices
	var doc struct {
		XMLName xml.Name
		Channel *struct {
			Items []feedItem `xml:"item"`
		} `xml:"channel"`
		Entries []feedItem `xml:"entry"`
	}
	if xml.Unmarshal(data, &doc) != nil {
		return out, errors.New("资讯索引不是有效的 UTF-8 XML")
	}
	var items []feedItem
	switch {
	case doc.XMLName.Local == "rss" && doc.Channel != nil:
		items = doc.Channel.Items
	case doc.XMLName.Local == "feed" && doc.XMLName.Space == "http://www.w3.org/2005/Atom":
		items = doc.Entries
	default:
		return out, errors.New("仅支持 RSS 2.0 或 Atom 资讯索引")
	}
	if len(items) > 200 {
		return out, errors.New("单次索引超过 200 条，请缩小获批范围")
	}
	index, _ := url.Parse(raw)
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		var link string
		for _, l := range item.Links {
			if l.Rel != "" && l.Rel != "alternate" {
				continue
			}
			link = strings.TrimSpace(l.Href)
			if link == "" {
				link = strings.TrimSpace(l.Text)
			}
			if link != "" {
				break
			}
		}
		u, err := url.Parse(link)
		if err != nil || u.Host != index.Host || link == raw || !publicSourceURL(link) {
			out.skipped++
			continue
		}
		var content string
		for _, value := range []string{item.Encoded, item.Content, item.Description, item.Summary} {
			if strings.TrimSpace(value) != "" {
				content = value
				break
			}
		}
		text, err := documentText("text/html", []byte(content))
		if err != nil {
			out.skipped++
			continue
		}
		body := strings.TrimSpace(strings.Join(strings.Fields(item.Title), " ") + " " + text)
		if len(body) > 65536 {
			out.skipped++
			continue
		}
		if !seen[link] {
			seen[link] = true
			out.urls = append(out.urls, link)
			out.bodies = append(out.bodies, body)
		}
	}
	if len(items) > 0 && len(out.urls) == 0 {
		return out, errors.New("索引中没有含有效同站规范链接及内嵌正文的公告")
	}
	return out, nil
}

// Only a new URL or a change to its normalized text, policy or model schedules
// classification. Each URL retains its own review and publication history.
// The index row is locked; ON CONFLICT also handles concurrent feeds without
// reassigning any URL or leaving unused resources behind.
func (n notices) queue(ctx context.Context, tx pgx.Tx, j collection, classifier string) (int, error) {
	if len(n.urls) == 0 {
		return 0, nil
	}
	var count int
	err := tx.QueryRow(ctx, `WITH incoming AS MATERIALIZED (
 SELECT gen_random_uuid() AS resource_id,url,body,sha256(convert_to(body,'UTF8')) AS fingerprint
 FROM unnest($1::text[],$2::text[]) AS item(url,body)
 ), queued AS (
 INSERT INTO pub_sources AS old(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,
   enabled,mode,feed_id,feed_batch,entry_hash,entry_classifier,pending_body)
 SELECT i.resource_id,s.department_id,i.url,s.approval_ref,s.period_seconds,s.reminder_seconds,
   true,'entry',s.id,$4,i.fingerprint,$5,i.body
 FROM incoming i JOIN pub_sources s ON s.id=$3 ORDER BY i.url
 ON CONFLICT (canonical_url) DO UPDATE SET
   feed_batch=excluded.feed_batch,entry_hash=excluded.entry_hash,entry_classifier=excluded.entry_classifier,
   approval_ref=excluded.approval_ref,pending_body=excluded.pending_body,next_run=now(),
   period_seconds=excluded.period_seconds,reminder_seconds=excluded.reminder_seconds
 WHERE old.feed_id=excluded.feed_id AND old.department_id=excluded.department_id AND old.enabled
   AND (old.entry_hash,old.entry_classifier,old.approval_ref) IS DISTINCT FROM
       (excluded.entry_hash,excluded.entry_classifier,excluded.approval_ref)
 RETURNING resource_id
 ), created AS (
 INSERT INTO pub_resources(id,kind) SELECT q.resource_id,$6 FROM queued q JOIN incoming USING(resource_id)
 ) SELECT count(*) FROM queued`, n.urls, n.bodies, j.source, j.id, classifier, j.kind).Scan(&count)
	return count, err
}
