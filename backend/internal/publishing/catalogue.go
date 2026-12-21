package publishing

import (
	"context"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type Filter struct {
	Page
	Topic, School, Kind string
	From, Until         *time.Time
}

const previewFields = `p.id,p.kind,p.title,p.topic,p.school,p.deadline,p.preview,p.revision`

func studentID(ctx context.Context, tx pgx.Tx, a core.Actor) (string, error) {
	if id := core.PreviewStudentID(ctx); id != "" {
		return id, nil
	}
	var id string
	e := tx.QueryRow(ctx, `SELECT student_id::text FROM edu_student_accounts WHERE user_id=$1 AND department_id=$2`, a.UserID, a.DepartmentID).Scan(&id)
	return id, noRow(e)
}
func Catalogue(ctx context.Context, s *domain.Store, a core.Actor, public bool, f Filter) ([]Preview, error) {
	if f.From != nil && f.Until != nil && !f.Until.After(*f.From) {
		return nil, domain.Invalid("until")
	}
	query := func(q queryer) ([]Preview, error) {
		return list[Preview](ctx, q, `SELECT `+previewFields+` FROM pub_live p WHERE (NOT $1 OR p.public_listed) AND ($2='' OR p.topic=$2) AND ($3='' OR p.school=$3) AND ($4='' OR p.kind=$4) AND ($5::timestamptz IS NULL OR p.deadline >= $5) AND ($6::timestamptz IS NULL OR p.deadline < $6) AND ($7='' OR p.id>NULLIF($7,'')::uuid) ORDER BY p.id LIMIT $8`, public, f.Topic, f.School, f.Kind, f.From, f.Until, f.After, f.Limit)
	}
	if public {
		return query(s.DB)
	}
	return domain.Run(ctx, s, a, students, func(tx pgx.Tx) ([]Preview, error) {
		if _, e := studentID(ctx, tx, a); e != nil {
			return nil, e
		}
		return query(tx)
	})
}
func PublicPreview(ctx context.Context, s *domain.Store, id string) (Preview, error) {
	return domain.ScanJSON[Preview](s.DB.QueryRow(ctx, `SELECT row_to_json(item) FROM (SELECT `+previewFields+` FROM pub_live p WHERE p.id=$1 AND p.public_listed) item`, id))
}

const contentSelect = `SELECT p.id,p.revision,p.title,c.body,p.asset_id IS NOT NULL "hasAttachment" FROM pub_live p JOIN pub_candidates c ON c.id=p.candidate_id WHERE p.id=$1`
const attachmentSelect = `SELECT asset.name,asset.data FROM pub_live p JOIN pub_assets asset ON asset.id=p.asset_id WHERE p.id=$1`
const publicLibraryScope = ` AND p.kind IN ('lecture','material') AND p.public_listed AND p.public_full`

func PublicContent(ctx context.Context, s *domain.Store, id string) (Content, error) {
	return domain.ScanJSON[Content](s.DB.QueryRow(ctx, `SELECT row_to_json(item) FROM (`+contentSelect+publicLibraryScope+`) item`, id))
}
func scanAttachment(row pgx.Row) (Attachment, error) {
	var out Attachment
	err := row.Scan(&out.Name, &out.Data)
	return out, noRow(err)
}
func PublicAttachment(ctx context.Context, s *domain.Store, id string) (Attachment, error) {
	return scanAttachment(s.DB.QueryRow(ctx, attachmentSelect+publicLibraryScope, id))
}

// Every full-content and byte read evaluates current publication + live role + current entitlement independently.
const readerScope = ` AND (($2='student' AND ($7::boolean OR EXISTS(SELECT FROM edu_student_accounts WHERE user_id=$3 AND department_id=$4))) OR ($2='guest' AND EXISTS(SELECT FROM pub_orders o JOIN pub_entitlements e ON e.order_id=o.id WHERE o.binding_id=$5 AND $6 IN ('test','live') AND o.live_mode=($6='live') AND p.id=ANY(o.resources) AND now()>=e.starts_at AND now()<e.ends_at AND NOT EXISTS(SELECT FROM pub_revocations x WHERE x.order_id=o.id))))`

func ReadContent(ctx context.Context, s *domain.Store, a core.Actor, id string) (Content, error) {
	return domain.Run(ctx, s, a, []string{"student", "guest"}, func(tx pgx.Tx) (Content, error) {
		return domain.ScanJSON[Content](tx.QueryRow(ctx, `SELECT row_to_json(item) FROM (`+contentSelect+readerScope+`) item`, id, a.Role, a.UserID, a.DepartmentID, a.BindingID, os.Getenv("B5_STRIPE_MODE"), core.PreviewStudentID(ctx) != ""))
	})
}
func ReadAttachment(ctx context.Context, s *domain.Store, a core.Actor, id string) (Attachment, error) {
	return domain.Run(ctx, s, a, []string{"student", "guest"}, func(tx pgx.Tx) (Attachment, error) {
		return scanAttachment(tx.QueryRow(ctx, attachmentSelect+readerScope, id, a.Role, a.UserID, a.DepartmentID, a.BindingID, os.Getenv("B5_STRIPE_MODE"), false))
	})
}
func Subscribe(ctx context.Context, s *domain.Store, a core.Actor, id string, lecture bool, in SubscribeInput) (Subscription, error) {
	return domain.Run(ctx, s, a, students, func(tx pgx.Tx) (Subscription, error) {
		student, e := studentID(ctx, tx, a)
		if e != nil {
			return Subscription{}, e
		}
		var enabled bool
		e = tx.QueryRow(ctx, `SELECT active_review IS NOT NULL FROM pub_resources WHERE id=$1 AND (($2 AND kind='lecture') OR (NOT $2 AND kind IN ('summer_camp','pre_admission'))) FOR UPDATE`, id, lecture).Scan(&enabled)
		if e != nil {
			return Subscription{}, noRow(e)
		}
		if in.Enabled && !enabled {
			return Subscription{}, domain.NotFound()
		}
		if in.Enabled {
			_, e = tx.Exec(ctx, `INSERT INTO pub_subscriptions(resource_id,binding_id,student_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, id, a.BindingID, student)
		} else {
			_, e = tx.Exec(ctx, `DELETE FROM pub_subscriptions WHERE resource_id=$1 AND binding_id=$2`, id, a.BindingID)
		}
		return Subscription{id, in.Enabled}, e
	})
}
func Subscriptions(ctx context.Context, s *domain.Store, a core.Actor, lecture bool, p Page) ([]Preview, error) {
	return domain.Run(ctx, s, a, students, func(tx pgx.Tx) ([]Preview, error) {
		student, e := studentID(ctx, tx, a)
		if e != nil {
			return nil, e
		}
		return list[Preview](ctx, tx, `SELECT `+previewFields+` FROM pub_live p JOIN pub_subscriptions sub ON sub.resource_id=p.id WHERE sub.binding_id=$1 AND sub.student_id=$2 AND (p.kind='lecture')=$3 AND ($4='' OR p.id>NULLIF($4,'')::uuid) ORDER BY p.id LIMIT $5`, a.BindingID, student, lecture, p.After, p.Limit)
	})
}

// Inbox insert IS delivery. Serialize with cancellation/withdrawal and never leave a queued stale message.
func Remind(ctx context.Context, s *domain.Store) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `WITH due AS MATERIALIZED (
 SELECT b.user_id,b.id binding_id,p.id resource_id,CASE WHEN p.kind='lecture' THEN 'lecture.reminder' ELSE 'opportunity.reminder' END kind, 'pub:'||p.id||':'||extract(epoch FROM r.deadline)::text event_key
 FROM pub_subscriptions sub JOIN pub_resources p ON p.id=sub.resource_id JOIN pub_reviews r ON r.id=p.active_review AND r.decision='approve' JOIN pub_sources src ON src.resource_id=p.id
 JOIN role_bindings b ON b.id=sub.binding_id AND b.role='student' JOIN users u ON b.user_id=u.id AND u.disabled_at IS NULL JOIN edu_student_accounts me ON me.user_id=b.user_id AND me.department_id=b.department_id AND me.student_id=sub.student_id
 WHERE b.valid_from<=now() AND (b.valid_until IS NULL OR b.valid_until>now()) AND r.deadline>now() AND r.deadline<=now()+src.reminder_seconds*interval '1 second'
 AND NOT EXISTS(SELECT FROM inbox_notifications i WHERE i.recipient_id=b.user_id AND i.binding_id=b.id AND i.event_key='pub:'||p.id||':'||extract(epoch FROM r.deadline)::text)
 ORDER BY r.deadline,p.id,b.id LIMIT 256 FOR UPDATE OF p,sub SKIP LOCKED)
 INSERT INTO inbox_notifications(recipient_id,binding_id,resource_id,kind,event_key) SELECT user_id,binding_id,resource_id,kind,event_key FROM due ON CONFLICT DO NOTHING`)
		return e
	})
}
