// Package announcements publishes department notices directly to scoped inboxes.
package announcements

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type Input struct {
	Title               string   `json:"title"`
	Body                string   `json:"body"`
	TargetRole          string   `json:"targetRole,omitempty"`
	RecipientBindingIDs []string `json:"recipientBindingIds,omitempty"`
	Deadline            string   `json:"deadline,omitempty"`
	FileIDs             []string `json:"fileIds,omitempty"`
}

type Recipient struct {
	BindingID   string `json:"bindingId"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type Recipients struct {
	Items []Recipient `json:"items"`
}

var publishers = []string{"academic", "finance", "director"}
var staff = []string{"sales", "blogger", "academic", "advisor", "teacher", "finance", "director", "editor"}

func audience(role string) []string {
	switch role {
	case "academic":
		return []string{"teacher", "advisor"}
	case "finance":
		return []string{"teacher"}
	case "director":
		return staff
	}
	return nil
}

const eligible = ` FROM role_bindings b JOIN users u ON u.id=b.user_id
 WHERE b.department_id=$1 AND b.user_id<>$2 AND b.role=ANY($3::text[])
 AND u.disabled_at IS NULL AND b.valid_from<=statement_timestamp()
 AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())`

func ListRecipients(ctx context.Context, s *domain.Store, a core.Actor) (Recipients, error) {
	return domain.Run(ctx, s, a, publishers, func(tx pgx.Tx) (Recipients, error) {
		rows, err := tx.Query(ctx, `SELECT b.id::text,u.display_name,b.role`+eligible+` ORDER BY b.role,u.display_name,b.id`, a.DepartmentID, a.UserID, audience(a.Role))
		if err != nil {
			return Recipients{}, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Recipient])
		return Recipients{Items: items}, err
	})
}

func validText(value string, max int) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= max
}

func validDate(value string) bool {
	d, err := time.Parse(time.DateOnly, value)
	return err == nil && d.Year() > 0
}

func validID(value string) bool {
	return len(value) == 36 && uuid.Validate(value) == nil && value != uuid.Nil.String()
}

func validSelection(ids []string, max int) bool {
	if ids == nil {
		return true
	}
	if len(ids) == 0 || len(ids) > max {
		return false
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !validID(id) {
			return false
		}
		id = strings.ToLower(id)
		if _, ok := seen[id]; ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func (in Input) validate(key string) error {
	switch {
	case strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsRune(key, 0):
		return domain.Invalid("Idempotency-Key")
	case !validText(in.Title, 128):
		return domain.Invalid("title")
	case !validText(in.Body, 2048):
		return domain.Invalid("body")
	case in.Deadline != "" && !validDate(in.Deadline):
		return domain.Invalid("deadline")
	case !validSelection(in.RecipientBindingIDs, 20000):
		return domain.Invalid("recipientBindingIds")
	case !validSelection(in.FileIDs, 10):
		return domain.Invalid("fileIds")
	}
	return nil
}

func Publish(ctx context.Context, s *domain.Store, a core.Actor, in Input, key string) (Announcement, error) {
	return domain.Run(ctx, s, a, publishers, func(tx pgx.Tx) (Announcement, error) {
		if err := in.validate(key); err != nil {
			return Announcement{}, err
		}
		roles := audience(a.Role)
		if in.TargetRole != "" && slices.Contains(roles, in.TargetRole) {
			roles = []string{in.TargetRole}
		} else if in.TargetRole != "" || a.Role != "director" {
			return Announcement{}, core.Fail(403, "forbidden", "当前身份无权向该范围发布公告")
		}
		payload, err := json.Marshal(in)
		if err != nil {
			return Announcement{}, err
		}
		digest := sha256.Sum256(payload)
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO department_announcements
 (department_id,sender_id,sender_binding_id,sender_name,sender_role,request_key,request_digest,title,body,target_role,targeted,deadline)
 SELECT $1,u.id,$3,u.display_name,$4,$5,$6,$7,$8,NULLIF($9::text,''),$10,NULLIF($11::text,'')::date FROM users u WHERE u.id=$2
 ON CONFLICT (sender_binding_id,request_key) DO NOTHING RETURNING id::text`, a.DepartmentID, a.UserID, a.BindingID, a.Role, key, digest[:], in.Title, in.Body, in.TargetRole, in.RecipientBindingIDs != nil, in.Deadline).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			// A separate statement observes the committed winner. A replay must
			// not expand a previously delivered group to newly hired staff.
			var prior []byte
			err = tx.QueryRow(ctx, `SELECT id::text,request_digest FROM department_announcements WHERE sender_binding_id=$1 AND request_key=$2 AND department_id=$3 AND sender_id=$4 AND sender_role=$5`, a.BindingID, key, a.DepartmentID, a.UserID, a.Role).Scan(&id, &prior)
			if err != nil {
				return Announcement{}, err
			}
			if !bytes.Equal(prior, digest[:]) {
				return Announcement{}, domain.Conflict("idempotency_conflict", "该请求标识已用于另一条公告")
			}
			return get(ctx, tx, a, id)
		}
		if err != nil {
			return Announcement{}, err
		}
		if len(in.FileIDs) > 0 {
			if err = attach(ctx, tx, a, id, in.FileIDs); err != nil {
				return Announcement{}, err
			}
		}
		if err = deliver(ctx, tx, a, id, roles, in.RecipientBindingIDs); err != nil {
			return Announcement{}, err
		}
		if err = domain.Audit(ctx, tx, a, "department.announcement.publish", "department_announcement", id, "发布部门公告", 1); err != nil {
			return Announcement{}, err
		}
		return get(ctx, tx, a, id)
	})
}

func attach(ctx context.Context, tx pgx.Tx, a core.Actor, id string, files []string) error {
	// Claim in stable file order to serialize competing publications while
	// retaining the sender's display order. A failed claim rolls back all files.
	var verified, attached int
	err := tx.QueryRow(ctx, `WITH verified AS (
 SELECT f.id,x.position FROM unnest($1::text[]::uuid[]) WITH ORDINALITY x(id,position)
 JOIN private_files f ON f.id=x.id JOIN file_upload_keys k ON k.id=f.id
 WHERE f.purpose='announcement' AND f.verified_department_id=$2 AND f.workflow_resource_id=$2
 AND k.user_id=$3 AND k.binding_id=$4
), attached AS (
 INSERT INTO department_announcement_files(announcement_id,position,file_id)
 SELECT $5,position,id FROM verified ORDER BY id ON CONFLICT(file_id) DO NOTHING RETURNING file_id
) SELECT (SELECT count(*) FROM verified),(SELECT count(*) FROM attached)`, files, a.DepartmentID, a.UserID, a.BindingID, id).Scan(&verified, &attached)
	if err != nil {
		return err
	}
	if verified != len(files) {
		return domain.NotFound()
	}
	if attached != verified {
		return domain.Conflict("announcement_file_used", "附件已用于其他公告，请重新上传")
	}
	return nil
}

func deliver(ctx context.Context, tx pgx.Tx, a core.Actor, id string, roles, selected []string) error {
	// Lock grants and accounts through commit. Never treat an empty or
	// partially invalid selection as permission to broadcast to a wider group.
	var expected, delivered int
	err := tx.QueryRow(ctx, `WITH audience AS (
 SELECT b.user_id,b.id,b.role,u.display_name`+eligible+`
 AND ($4::text[] IS NULL OR b.id=ANY($4::text[]::uuid[])) ORDER BY b.id FOR SHARE OF b,u
), delivered AS (
 INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
 SELECT user_id,id,'department.announcement:'||$5::uuid::text,'department.announcement',$5::uuid FROM audience
 RETURNING id,binding_id,resource_id
), snapshots AS (
 INSERT INTO department_announcement_recipients(notification_id,announcement_id,display_name,role)
 SELECT d.id,d.resource_id,b.display_name,b.role FROM delivered d JOIN audience b ON b.id=d.binding_id RETURNING notification_id
) SELECT (SELECT count(*) FROM audience),(SELECT count(*) FROM snapshots)`, a.DepartmentID, a.UserID, roles, selected, id).Scan(&expected, &delivered)
	if err != nil {
		return err
	}
	if delivered == 0 || delivered != expected || (selected != nil && len(selected) != delivered) {
		return domain.Conflict("announcement_recipients_changed", "没有可接收公告的人员，或所选人员已不在可发范围内，请重新核对")
	}
	return nil
}
