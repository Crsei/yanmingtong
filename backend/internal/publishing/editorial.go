package publishing

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var editors = []string{"editor"}
var students = []string{"student"}
var guests = []string{"guest"}

type Page struct {
	After string
	Limit int
}
type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func list[T any](ctx context.Context, q queryer, sql string, args ...any) ([]T, error) {
	rows, e := q.Query(ctx, `SELECT row_to_json(item) FROM (`+sql+`) item`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if e = rows.Scan(&v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func noRow(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	return e
}
func Batches(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]Batch, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) ([]Batch, error) {
		return list[Batch](ctx, tx, `SELECT b.id,b.source_id "sourceId",b.url,b.policy_ref "policyRef",b.started_at "startedAt",b.finished_at "finishedAt",b.status,b.detail
 FROM pub_batches b JOIN pub_sources s ON b.source_id=s.id WHERE s.department_id=$1
 AND ($2='' OR (b.started_at,b.id)<(SELECT x.started_at,x.id FROM pub_batches x JOIN pub_sources y ON y.id=x.source_id
 WHERE x.id=NULLIF($2,'')::uuid AND y.department_id=$1)) ORDER BY b.started_at DESC,b.id DESC LIMIT $3`, a.DepartmentID, p.After, p.Limit)
	})
}

const candidateActive = `(` + sourceAuthorized + ` AND b.policy_ref=s.approval_ref AND b.url=s.canonical_url)`
const candidateLatest = `(s.pending_body IS NULL AND NOT EXISTS (SELECT 1 FROM pub_candidates newer WHERE newer.source_id=c.source_id AND newer.version>c.version))`
const candidateJoins = ` FROM pub_candidates c JOIN pub_batches b ON b.id=c.batch_id
 JOIN pub_sources s ON s.id=c.source_id JOIN pub_resources p ON p.id=s.resource_id
 JOIN pub_sources root ON root.id=coalesce(s.feed_id,s.id)`

func Candidates(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]Candidate, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) ([]Candidate, error) {
		return list[Candidate](ctx, tx, `SELECT c.id,s.resource_id "resourceId",c.batch_id "batchId",b.url "sourceUrl",snapshot.url "feedUrl",
 coalesce(snapshot.started_at,b.started_at) "capturedAt",c.version,c.classifier,c.title,c.topic,c.school,c.deadline,c.body,p.kind,
 `+candidateActive+` "sourceActive",`+candidateLatest+` latest,
 CASE WHEN EXISTS(SELECT 1 FROM pub_reviews WHERE id=p.active_review AND candidate_id=c.id) THEN 'published'
 WHEN review.decision='reject' THEN 'rejected'
 WHEN EXISTS(SELECT 1 FROM pub_history h WHERE h.resource_id=p.id AND h.revision=p.revision AND h.review_id=review.id AND h.action='withdraw') THEN 'withdrawn'
 WHEN review.decision='approve' THEN 'approved' ELSE 'pending' END status
 `+candidateJoins+`
 LEFT JOIN pub_batches snapshot ON snapshot.id=b.feed_batch
 LEFT JOIN LATERAL (SELECT id,decision FROM pub_reviews WHERE candidate_id=c.id ORDER BY seq DESC LIMIT 1) review ON true
 WHERE s.department_id=$1 AND ($2='' OR (b.started_at,c.id)<(
 SELECT x.started_at,y.id FROM pub_candidates y JOIN pub_batches x ON x.id=y.batch_id JOIN pub_sources z ON z.id=y.source_id
 WHERE y.id=NULLIF($2,'')::uuid AND z.department_id=$1)) ORDER BY b.started_at DESC,c.id DESC LIMIT $3`, a.DepartmentID, p.After, p.Limit)
	})
}

const revFields = `id,candidate_id "candidateId",seq sequence,decision,reason,actor_id "actorId",created_at "createdAt",title,topic,school,deadline,preview,public_listed "publicListed",public_full "publicFull",asset_id "assetId"`
const changeFields = `id,resource_id "resourceId",review_id "reviewId",revision,action,reason,created_at "createdAt"`

func Reviews(ctx context.Context, s *domain.Store, a core.Actor, id string, p Page) ([]Review, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) ([]Review, error) {
		return list[Review](ctx, tx, `SELECT `+revFields+` FROM pub_reviews WHERE candidate_id=$1 AND EXISTS(SELECT FROM pub_candidates c JOIN pub_sources s ON s.id=c.source_id WHERE c.id=$1 AND s.department_id=$2) AND ($3='' OR id>NULLIF($3,'')::uuid) ORDER BY id LIMIT $4`, id, a.DepartmentID, p.After, p.Limit)
	})
}
func History(ctx context.Context, s *domain.Store, a core.Actor, id string, p Page) ([]Change, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) ([]Change, error) {
		return list[Change](ctx, tx, `SELECT `+changeFields+` FROM pub_history WHERE resource_id=$1 AND EXISTS(SELECT FROM pub_sources s WHERE s.resource_id=$1 AND s.department_id=$2) AND ($3='' OR id>NULLIF($3,'')::uuid) ORDER BY id LIMIT $4`, id, a.DepartmentID, p.After, p.Limit)
	})
}
func ReviewCandidate(ctx context.Context, s *domain.Store, a core.Actor, id string, in ReviewInput) (Review, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) (Review, error) {
		var kind string
		e := tx.QueryRow(ctx, `SELECT p.kind`+candidateJoins+` WHERE c.id=$1 AND s.department_id=$2 AND `+candidateActive+` AND `+candidateLatest+` FOR UPDATE OF root,s`, id, a.DepartmentID).Scan(&kind)
		if e != nil {
			return Review{}, noRow(e)
		}
		if (in.Decision != "approve" && in.Decision != "reject") || strings.TrimSpace(in.Reason) == "" {
			return Review{}, domain.Invalid("decision")
		}
		if in.Decision == "approve" && (strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Preview) == "" || (kind != "material" && in.Deadline == nil)) {
			return Review{}, domain.Invalid("review")
		}
		if in.PublicFull && (in.Decision != "approve" || !in.PublicListed || (kind != "lecture" && kind != "material")) {
			return Review{}, domain.Invalid("publicFull")
		}
		if in.AssetID != nil {
			var ok bool
			e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pub_assets WHERE id=$1 AND department_id=$2)`, *in.AssetID, a.DepartmentID).Scan(&ok)
			if e != nil {
				return Review{}, e
			}
			if !ok {
				return Review{}, domain.NotFound()
			}
		}
		v, e := domain.ScanJSON[Review](tx.QueryRow(ctx, `WITH r AS (INSERT INTO pub_reviews(candidate_id,seq,actor_id,binding_id,decision,reason,title,topic,school,deadline,preview,public_listed,public_full,asset_id) SELECT $1,coalesce(max(seq),0)+1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13 FROM pub_reviews WHERE candidate_id=$1 RETURNING `+revFields+`) SELECT row_to_json(r) FROM r`, id, a.UserID, a.BindingID, in.Decision, in.Reason, in.Title, in.Topic, in.School, in.Deadline, in.Preview, in.PublicListed, in.PublicFull, in.AssetID))
		if e != nil {
			return v, e
		}
		return v, domain.Audit(ctx, tx, a, "editorial.review", "candidate", id, in.Reason, v.Sequence)
	})
}
func recordChange(ctx context.Context, tx pgx.Tx, a core.Actor, resource, review, action, reason string, revision int64) (Change, error) {
	v, e := domain.ScanJSON[Change](tx.QueryRow(ctx, `WITH h AS (INSERT INTO pub_history(resource_id,review_id,revision,action,reason,binding_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING `+changeFields+`) SELECT row_to_json(h) FROM h`, resource, review, revision, action, reason, a.BindingID))
	if e != nil {
		return v, e
	}
	return v, domain.Audit(ctx, tx, a, "editorial."+action, "publication", resource, reason, revision)
}
func Publish(ctx context.Context, s *domain.Store, a core.Actor, id string, in PublishInput) (Change, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) (Change, error) {
		if strings.TrimSpace(in.Reason) == "" {
			return Change{}, domain.Invalid("reason")
		}
		var resource string
		var revision int64
		var active *string
		e := tx.QueryRow(ctx, `SELECT p.id::text,p.revision,p.active_review::text`+candidateJoins+` WHERE c.id=$1 AND s.department_id=$2 AND `+candidateActive+` FOR UPDATE OF root,s,p`, id, a.DepartmentID).Scan(&resource, &revision, &active)
		if e != nil {
			return Change{}, noRow(e)
		}
		if revision != in.ExpectedRevision || (active != nil && *active == in.ReviewID) {
			return Change{}, domain.Conflict("publication_changed", "Refresh the publication history.")
		}
		var ok bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pub_reviews r JOIN pub_candidates c ON c.id=r.candidate_id
 JOIN pub_sources s ON s.id=c.source_id WHERE r.id=$1 AND r.candidate_id=$2 AND r.decision='approve'
 AND r.seq=(SELECT max(seq) FROM pub_reviews WHERE candidate_id=$2) AND `+candidateLatest+`)`, in.ReviewID, id).Scan(&ok)
		if e != nil {
			return Change{}, e
		}
		if !ok {
			return Change{}, domain.Conflict("approval_required", "The latest source version needs matching approval.")
		}
		_, e = tx.Exec(ctx, `UPDATE pub_resources SET active_review=$2,revision=revision+1 WHERE id=$1`, resource, in.ReviewID)
		if e != nil {
			return Change{}, e
		}
		return recordChange(ctx, tx, a, resource, in.ReviewID, "publish", in.Reason, revision+1)
	})
}
func Withdraw(ctx context.Context, s *domain.Store, a core.Actor, id string, in WithdrawInput) (Change, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) (Change, error) {
		if strings.TrimSpace(in.Reason) == "" {
			return Change{}, domain.Invalid("reason")
		}
		var review *string
		var revision int64
		e := tx.QueryRow(ctx, `SELECT p.active_review::text,p.revision FROM pub_resources p JOIN pub_sources s ON p.id=s.resource_id WHERE p.id=$1 AND s.department_id=$2 FOR UPDATE OF p`, id, a.DepartmentID).Scan(&review, &revision)
		if e != nil {
			return Change{}, noRow(e)
		}
		if review == nil || revision != in.ExpectedRevision {
			return Change{}, domain.Conflict("publication_changed", "No matching current publication.")
		}
		_, e = tx.Exec(ctx, `UPDATE pub_resources SET active_review=NULL,revision=revision+1 WHERE id=$1`, id)
		if e != nil {
			return Change{}, e
		}
		return recordChange(ctx, tx, a, id, *review, "withdraw", in.Reason, revision+1)
	})
}
