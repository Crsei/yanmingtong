package acquisition

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type DraftPublication struct {
	Platform string `json:"platform,omitempty"`
	Account  string `json:"account,omitempty"`
	URL      string `json:"url,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

type PromotionDraftInput struct {
	DraftPublication
	ExpectedVersion int64    `json:"expectedVersion"`
	Topic           string   `json:"topic"`
	Script          string   `json:"script,omitempty"`
	ImageIDs        []string `json:"imageIds"`
}

type PromotionPublishInput struct {
	ExpectedVersion int64 `json:"expectedVersion"`
	Confirmed       bool  `json:"confirmed"`
}

type PromotionDraftSummary struct {
	ID          string    `json:"id"`
	Topic       string    `json:"topic"`
	Version     int64     `json:"version"`
	UpdatedAt   time.Time `json:"updatedAt"`
	PromotionID string    `json:"promotionId,omitempty"`
}

type PromotionDraft struct {
	PromotionDraftSummary
	DraftPublication
	Script   string        `json:"script,omitempty"`
	ImageIDs []string      `json:"imageIds"`
	History  []draftAction `json:"history"`
}

type draftAction struct {
	Action     string    `json:"action"`
	Version    int64     `json:"version"`
	RecordedAt time.Time `json:"recordedAt"`
}

const draftSummary = `id::text,topic,version,updated_at,coalesce(promotion_id::text,'')`

func (s *Service) PromotionDrafts(ctx context.Context, a core.Actor, q PageQuery) (Page[PromotionDraftSummary], error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (Page[PromotionDraftSummary], error) {
		return readLeadPage(ctx, tx, q, `SELECT `+draftSummary+` FROM acq_promotion_drafts
		 WHERE department_id=$3 AND blogger_id=$4 AND binding_id=$5 AND id>$1 ORDER BY id LIMIT $2`, func(row pgx.CollectableRow) (PromotionDraftSummary, error) {
			var d PromotionDraftSummary
			err := row.Scan(&d.ID, &d.Topic, &d.Version, &d.UpdatedAt, &d.PromotionID)
			return d, err
		}, func(d PromotionDraftSummary) string { return d.ID }, a.DepartmentID, a.UserID, a.BindingID)
	})
}

func (s *Service) PromotionDraft(ctx context.Context, a core.Actor, id string) (PromotionDraft, error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (PromotionDraft, error) {
		d, err := ownedDraft(ctx, tx, a, id, false)
		if err != nil {
			return PromotionDraft{}, err
		}
		return draftHistory(ctx, tx, a, d)
	})
}

func ownedDraft(ctx context.Context, tx pgx.Tx, a core.Actor, id string, lock bool) (PromotionDraft, error) {
	if !validID(id) {
		return PromotionDraft{}, invalid("id")
	}
	// Take the same lock for both commands. Read images in a fresh statement
	// after waiting for a concurrent save, never from its pre-lock snapshot.
	const scope = ` WHERE id=$1 AND department_id=$2 AND blogger_id=$3 AND binding_id=$4`
	if lock {
		var n int
		err := tx.QueryRow(ctx, `SELECT 1 FROM acq_promotion_drafts`+scope+` FOR UPDATE`, id, a.DepartmentID, a.UserID, a.BindingID).Scan(&n)
		if err != nil {
			return PromotionDraft{}, leadScopedError(err)
		}
	}
	var d PromotionDraft
	err := tx.QueryRow(ctx, `SELECT `+draftSummary+`,script,platform,account,url,notes,
	 ARRAY(SELECT file_id::text FROM acq_promotion_images WHERE draft_id=d.id ORDER BY position)
	 FROM acq_promotion_drafts d`+scope, id, a.DepartmentID, a.UserID, a.BindingID).
		Scan(&d.ID, &d.Topic, &d.Version, &d.UpdatedAt, &d.PromotionID, &d.Script, &d.Platform, &d.Account, &d.URL, &d.Notes, &d.ImageIDs)
	return d, leadScopedError(err)
}

func draftHistory(ctx context.Context, tx pgx.Tx, a core.Actor, d PromotionDraft) (PromotionDraft, error) {
	rows, err := tx.Query(ctx, `SELECT split_part(action,'.',2),version,created_at FROM audit_log
	 WHERE object_type='promotion_draft' AND object_id=$1 AND actor_id=$2 AND binding_id=$3 AND version<=$4
	 ORDER BY id DESC`, d.ID, a.UserID, a.BindingID, d.Version)
	if err != nil {
		return PromotionDraft{}, err
	}
	d.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[draftAction])
	return d, err
}

func validateDraft(in PromotionDraftInput) error {
	if in.ExpectedVersion < 0 {
		return invalid("expectedVersion")
	}
	if !textOK(in.Topic, leadShort) {
		return invalid("topic")
	}
	if !optionalLeadText(in.Script, 10000) {
		return invalid("script")
	}
	if !optionalLeadText(in.Platform, leadShort) {
		return invalid("platform")
	}
	if !optionalLeadText(in.Account, leadShort) {
		return invalid("account")
	}
	if !optionalLeadText(in.URL, leadLong) {
		return invalid("url")
	}
	if !optionalLeadText(in.Notes, leadLong) {
		return invalid("notes")
	}
	if in.ImageIDs == nil || len(in.ImageIDs) > 9 {
		return invalid("imageIds")
	}
	for i, id := range in.ImageIDs {
		if !validID(id) || slices.Contains(in.ImageIDs[:i], id) {
			return invalid("imageIds")
		}
	}
	return nil
}

func attachDraftImages(ctx context.Context, tx pgx.Tx, a core.Actor, id string, images []string) error {
	if len(images) == 0 {
		return nil
	}
	result, err := tx.Exec(ctx, `INSERT INTO acq_promotion_images(draft_id,position,file_id)
	 SELECT $1,i.pos,f.id FROM unnest($2::text[]) WITH ORDINALITY AS i(file_id,pos)
	 JOIN private_files f ON f.id=i.file_id::uuid JOIN file_upload_keys k ON k.id=f.id
	 WHERE f.purpose='promotion_image' AND f.verified_department_id=$3 AND f.workflow_resource_id=$4
	 AND k.user_id=$4 AND k.binding_id=$5`, id, images, a.DepartmentID, a.UserID, a.BindingID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != int64(len(images)) {
		return notFound()
	}
	return nil
}

func draftConflict() error {
	return conflict("version_conflict", "稿件已更新，请先查看最新版本。")
}

func (s *Service) SavePromotionDraft(ctx context.Context, a core.Actor, id string, in PromotionDraftInput) (PromotionDraft, error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (PromotionDraft, error) {
		if !validID(id) {
			return PromotionDraft{}, invalid("id")
		}
		id = strings.ToLower(id)
		for i, file := range in.ImageIDs {
			in.ImageIDs[i] = strings.ToLower(file)
		}
		if err := validateDraft(in); err != nil {
			return PromotionDraft{}, err
		}
		d := PromotionDraft{PromotionDraftSummary: PromotionDraftSummary{ID: id, Topic: in.Topic, Version: 1}, DraftPublication: in.DraftPublication, Script: in.Script, ImageIDs: in.ImageIDs}
		created, changeImages := false, true
		if in.ExpectedVersion == 0 {
			err := tx.QueryRow(ctx, `INSERT INTO acq_promotion_drafts(id,department_id,blogger_id,binding_id,topic,script,platform,account,url,notes)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (id) DO NOTHING RETURNING updated_at`, id, a.DepartmentID, a.UserID, a.BindingID, in.Topic, in.Script, in.Platform, in.Account, in.URL, in.Notes).Scan(&d.UpdatedAt)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return PromotionDraft{}, err
			}
			created = err == nil
		}
		action, reason := "create", "创建宣发草稿"
		if !created {
			old, err := ownedDraft(ctx, tx, a, id, true)
			if err != nil {
				return PromotionDraft{}, err
			}
			if old.PromotionID != "" {
				return PromotionDraft{}, conflict("draft_published", "已登记发布，不能改写原稿。")
			}
			changeImages = !slices.Equal(old.ImageIDs, in.ImageIDs)
			if old.Version-1 == in.ExpectedVersion && old.Topic == in.Topic && old.Script == in.Script && old.DraftPublication == in.DraftPublication && !changeImages {
				return draftHistory(ctx, tx, a, old)
			}
			if old.Version != in.ExpectedVersion {
				return PromotionDraft{}, draftConflict()
			}
			action, reason = "save", "保存宣发草稿"
			err = tx.QueryRow(ctx, `UPDATE acq_promotion_drafts SET topic=$2,script=$3,platform=$4,account=$5,url=$6,notes=$7,
			 version=version+1,updated_at=clock_timestamp() WHERE id=$1 RETURNING version,updated_at`, id, in.Topic, in.Script, in.Platform, in.Account, in.URL, in.Notes).Scan(&d.Version, &d.UpdatedAt)
			if err != nil {
				return PromotionDraft{}, err
			}
			if changeImages && len(old.ImageIDs) > 0 {
				if _, err = tx.Exec(ctx, `DELETE FROM acq_promotion_images WHERE draft_id=$1`, id); err != nil {
					return PromotionDraft{}, err
				}
			}
		}
		if changeImages {
			if err := attachDraftImages(ctx, tx, a, id, in.ImageIDs); err != nil {
				return PromotionDraft{}, err
			}
		}
		if err := core.Audit(ctx, tx, a, "draft."+action, "promotion_draft", id, reason, d.Version); err != nil {
			return PromotionDraft{}, err
		}
		return draftHistory(ctx, tx, a, d)
	})
}

func (s *Service) PublishPromotionDraft(ctx context.Context, a core.Actor, id string, in PromotionPublishInput) (PromotionDraft, error) {
	return withActor(ctx, s, a, "blogger", func(tx pgx.Tx) (PromotionDraft, error) {
		if !in.Confirmed {
			return PromotionDraft{}, invalid("confirmed")
		}
		if in.ExpectedVersion < 1 {
			return PromotionDraft{}, invalid("expectedVersion")
		}
		d, err := ownedDraft(ctx, tx, a, id, true)
		if err != nil {
			return PromotionDraft{}, err
		}
		if d.PromotionID != "" {
			if d.Version-1 == in.ExpectedVersion {
				return draftHistory(ctx, tx, a, d)
			}
			return PromotionDraft{}, conflict("draft_published", "本稿已经登记发布。")
		}
		if d.Version != in.ExpectedVersion {
			return PromotionDraft{}, draftConflict()
		}
		if strings.ContainsAny(d.URL, `\<>"`) || strings.IndexFunc(d.URL, unicode.IsSpace) >= 0 {
			return PromotionDraft{}, invalid("url")
		}
		p, err := registerPromotion(ctx, tx, a, PromotionInput(d.DraftPublication))
		if err != nil {
			return PromotionDraft{}, err
		}
		d.PromotionID = p.ID
		err = tx.QueryRow(ctx, `UPDATE acq_promotion_drafts SET promotion_id=$2,version=version+1,updated_at=clock_timestamp()
		 WHERE id=$1 RETURNING version,updated_at`, d.ID, p.ID).Scan(&d.Version, &d.UpdatedAt)
		if err != nil {
			return PromotionDraft{}, err
		}
		if err = core.Audit(ctx, tx, a, "draft.publish", "promotion_draft", d.ID, "确认外部已发布并登记宣发", d.Version); err != nil {
			return PromotionDraft{}, err
		}
		return draftHistory(ctx, tx, a, d)
	})
}
