package publishing

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

const sourceSQL = `SELECT s.id,s.canonical_url url,p.kind,s.mode,s.approval_ref "policyRef",
 s.period_seconds "minimumPeriodSeconds",greatest(s.period_seconds,s.schedule_seconds) "periodSeconds",
 s.reminder_seconds "reminderSeconds",s.enabled,s.paused,s.schedule_version "version",s.next_run "nextRun"
 FROM pub_sources s JOIN pub_resources p ON p.id=s.resource_id
 WHERE s.department_id=$1 AND s.feed_id IS NULL AND p.kind IN ('summer_camp','pre_admission')`

func Sources(ctx context.Context, s *domain.Store, a core.Actor, p Page) ([]Source, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) ([]Source, error) {
		return list[Source](ctx, tx, sourceSQL+` AND ($2='' OR s.id>NULLIF($2,'')::uuid) ORDER BY s.id LIMIT $3`, a.DepartmentID, p.After, p.Limit)
	})
}

func sourceByID(ctx context.Context, tx pgx.Tx, dept, id string) (Source, error) {
	return domain.ScanJSON[Source](tx.QueryRow(ctx, `SELECT row_to_json(src) FROM (`+sourceSQL+` AND s.id=$2 FOR UPDATE OF s) src`, dept, id))
}

func publicSourceURL(raw string) bool {
	if len(raw) > 2048 || !ValidSourceDocument(raw) {
		return false
	}
	u, _ := url.Parse(raw)
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "token", "access_token", "key", "api_key", "apikey", "password", "secret", "signature", "session", "auth":
			return false
		}
	}
	return true
}

// Registration never grants network access. An operator verifies the evidence,
// enables the exact record and independently sets the worker host allowlist.
func RegisterSource(ctx context.Context, s *domain.Store, a core.Actor, in SourceInput) (Source, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) (Source, error) {
		if !publicSourceURL(in.URL) {
			return Source{}, domain.Invalid("url")
		}
		in.PolicyRef = strings.TrimSpace(in.PolicyRef)
		if in.PolicyRef == "" || strings.ContainsRune(in.PolicyRef, 0) {
			return Source{}, domain.Invalid("policyRef")
		}
		if (in.Mode != "document" && in.Mode != "feed") || (in.Kind != "summer_camp" && in.Kind != "pre_admission") || in.PeriodSeconds < 60 || in.PeriodSeconds > 31536000 || in.ReminderSeconds < 1 || in.ReminderSeconds > 31536000 {
			return Source{}, domain.Invalid("source")
		}
		var id string
		err := tx.QueryRow(ctx, `WITH r AS (INSERT INTO pub_resources(kind) VALUES($1) RETURNING id)
 INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,mode,enabled)
 SELECT id,$2,$3,$4,$5,$6,$7,false FROM r ON CONFLICT(canonical_url) DO NOTHING RETURNING id::text`, in.Kind, a.DepartmentID, in.URL, in.PolicyRef, in.PeriodSeconds, in.ReminderSeconds, in.Mode).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return Source{}, domain.Conflict("source_unavailable", "该来源无法重复登记，请联系运营核对。")
		}
		if err != nil {
			return Source{}, err
		}
		if err = domain.Audit(ctx, tx, a, "editorial.register", "source", id, in.PolicyRef, 0); err != nil {
			return Source{}, err
		}
		return sourceByID(ctx, tx, a.DepartmentID, id)
	})
}

func ScheduleSource(ctx context.Context, s *domain.Store, a core.Actor, id string, in ScheduleInput) (Source, error) {
	return domain.Run(ctx, s, a, editors, func(tx pgx.Tx) (Source, error) {
		v, err := sourceByID(ctx, tx, a.DepartmentID, id)
		if err != nil {
			return Source{}, err
		}
		if !v.Enabled || v.Version != in.ExpectedVersion || v.PolicyRef != in.PolicyRef {
			return Source{}, domain.Conflict("source_changed", "来源未启用或审批、调度版本已变化，请重新核对。")
		}
		if in.PeriodSeconds < v.MinimumPeriodSeconds || in.PeriodSeconds > 31536000 {
			return Source{}, domain.Invalid("periodSeconds")
		}
		if strings.TrimSpace(in.Reason) == "" || strings.ContainsRune(in.Reason, 0) {
			return Source{}, domain.Invalid("reason")
		}
		// Never bring a deferred run forward by toggling pause/resume.
		_, err = tx.Exec(ctx, `UPDATE pub_sources SET paused=$2,schedule_seconds=$3,schedule_version=schedule_version+1,
 next_run=greatest(next_run,(SELECT coalesce(finished_at,started_at) FROM pub_batches WHERE source_id=$1
 ORDER BY started_at DESC,id DESC LIMIT 1)+$3::int*interval '1 second')
 WHERE id=$1`, id, in.Paused, in.PeriodSeconds)
		if err != nil {
			return Source{}, err
		}
		if err = domain.Audit(ctx, tx, a, "editorial.schedule", "source", id, in.Reason, v.Version+1); err != nil {
			return Source{}, err
		}
		return sourceByID(ctx, tx, a.DepartmentID, id)
	})
}
