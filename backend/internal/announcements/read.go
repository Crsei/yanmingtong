package announcements

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type Attachment struct {
	ID           string `json:"id"`
	DepartmentID string `json:"departmentId"`
	Filename     string `json:"filename"`
	ContentType  string `json:"contentType"`
	Size         int64  `json:"size"`
}

type Announcement struct {
	ID             string       `json:"id"`
	Title          string       `json:"title"`
	Body           string       `json:"body"`
	SenderName     string       `json:"senderName"`
	SenderRole     string       `json:"senderRole"`
	TargetRole     string       `json:"targetRole,omitempty"`
	Targeted       bool         `json:"targeted"`
	Deadline       string       `json:"deadline,omitempty"`
	CreatedAt      time.Time    `json:"createdAt"`
	Attachments    []Attachment `json:"attachments"`
	RecipientCount int          `json:"recipientCount"`
	ReadCount      int          `json:"readCount"`
	Recipients     []Recipient  `json:"recipients,omitempty"`
}

type Page struct {
	Items      []Announcement `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type Filter struct {
	Keyword, From, To, Cursor *string
	Limit                     *int
}

// Scope and page the parent rows before aggregating their delivered identities.
// Never project a list of colleagues into another recipient's detail response.
const projection = `SELECT a.id::text,a.title,a.body,a.sender_name,a.sender_role,coalesce(a.target_role,''),a.targeted,
 coalesce(to_char(a.deadline,'YYYY-MM-DD'),''),a.created_at,
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',f.id,'departmentId',f.verified_department_id,
 'filename',f.filename,'contentType',f.content_type,'size',f.byte_size) ORDER BY af.position)
 FROM department_announcement_files af JOIN private_files f ON f.id=af.file_id WHERE af.announcement_id=a.id),'[]'::jsonb),
 stats.total,stats.read_count,stats.recipients
 FROM scoped a CROSS JOIN LATERAL (
 SELECT count(*) AS total,count(d.read_at) AS read_count,
 jsonb_agg(jsonb_build_object('bindingId',d.binding_id,'displayName',d.display_name,'role',d.role)
 ORDER BY d.role,d.display_name,d.binding_id) FILTER (WHERE a.targeted AND a.sender_binding_id=$1) AS recipients
 FROM department_announcement_deliveries d WHERE d.announcement_id=a.id
 ) stats ORDER BY a.created_at DESC,a.id DESC`

func scan(row pgx.Row) (Announcement, error) {
	var v Announcement
	err := row.Scan(&v.ID, &v.Title, &v.Body, &v.SenderName, &v.SenderRole, &v.TargetRole, &v.Targeted, &v.Deadline,
		&v.CreatedAt, &v.Attachments, &v.RecipientCount, &v.ReadCount, &v.Recipients)
	return v, err
}

func get(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (Announcement, error) {
	return scan(tx.QueryRow(ctx, `WITH scoped AS (
 SELECT n.* FROM department_announcements n WHERE n.id=$5 AND EXISTS (
 SELECT FROM department_announcement_access g WHERE g.announcement_id=n.id AND g.binding_id=$1
 AND g.department_id=$2 AND g.user_id=$3 AND g.role=$4)
) `+projection, a.BindingID, a.DepartmentID, a.UserID, a.Role, id))
}

func Get(ctx context.Context, s *domain.Store, a core.Actor, id string) (Announcement, error) {
	return domain.Run(ctx, s, a, staff, func(tx pgx.Tx) (Announcement, error) {
		if !validID(id) {
			return Announcement{}, domain.Invalid("id")
		}
		return get(ctx, tx, a, id)
	})
}

func List(ctx context.Context, s *domain.Store, a core.Actor, f Filter) (Page, error) {
	return domain.Run(ctx, s, a, publishers, func(tx pgx.Tx) (Page, error) {
		limit := 20
		if f.Limit != nil {
			limit = *f.Limit
		}
		switch {
		case limit < 1 || limit > 100:
			return Page{}, domain.Invalid("limit")
		case f.Keyword != nil && !validText(*f.Keyword, 128):
			return Page{}, domain.Invalid("keyword")
		case f.Cursor != nil && !validID(*f.Cursor):
			return Page{}, domain.Invalid("cursor")
		case f.From != nil && !validDate(*f.From):
			return Page{}, domain.Invalid("from")
		case f.To != nil && (!validDate(*f.To) || (f.From != nil && *f.From > *f.To)):
			return Page{}, domain.Invalid("to")
		}
		rows, err := tx.Query(ctx, `WITH scoped AS (
 SELECT n.* FROM department_announcements n WHERE n.sender_binding_id=$1 AND n.department_id=$2 AND n.sender_id=$3 AND n.sender_role=$4
 AND ($5::text IS NULL OR strpos(lower(n.title),lower($5))>0 OR strpos(lower(n.body),lower($5))>0)
 AND ($6::text IS NULL OR n.created_at>=($6::text::date::timestamp AT TIME ZONE 'Asia/Shanghai'))
 AND ($7::text IS NULL OR n.created_at<(($7::text::date+1)::timestamp AT TIME ZONE 'Asia/Shanghai'))
 AND ($8::uuid IS NULL OR (n.created_at,n.id)<(SELECT c.created_at,c.id FROM department_announcements c
 WHERE c.id=$8 AND c.sender_binding_id=$1 AND c.department_id=$2 AND c.sender_id=$3 AND c.sender_role=$4))
 ORDER BY n.created_at DESC,n.id DESC LIMIT $9
) `+projection, a.BindingID, a.DepartmentID, a.UserID, a.Role, f.Keyword, f.From, f.To, f.Cursor, limit+1)
		if err != nil {
			return Page{}, err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Announcement, error) { return scan(row) })
		if err != nil {
			return Page{}, err
		}
		page := Page{Items: items}
		if len(items) > limit {
			page.Items = items[:limit]
			page.NextCursor = items[limit-1].ID
		}
		return page, nil
	})
}
