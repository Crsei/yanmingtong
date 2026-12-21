package teaching

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var teacher = []string{"teacher"}
var advisor = []string{"advisor"}
var academic = []string{"academic"}
var caseStaff = []string{"teacher", "academic"}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	return err
}
func nonblank(values ...string) bool {
	for _, s := range values {
		if strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}
func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}
func receipt(ctx context.Context, tx pgx.Tx, a core.Actor, row pgx.Row, action, kind string) (Receipt, error) {
	var v Receipt
	err := row.Scan(&v.ID, &v.Version)
	if err != nil {
		return Receipt{}, missing(err)
	}
	return v, domain.Audit(ctx, tx, a, action, kind, v.ID, "recorded", v.Version)
}

// Lock in the same order as academic reassignment. The final scope check has a
// fresh statement snapshot after any concurrent assignment/qualification change.
func lockTask(ctx context.Context, tx pgx.Tx, a core.Actor, id, kind string) (string, error) {
	if _, e := tx.Exec(ctx, `SELECT p.lead_id FROM edu_plans p JOIN edu_services d USING(lead_id) WHERE d.id=$1 AND p.department_id=$2 FOR SHARE OF p`, id, a.DepartmentID); e != nil {
		return "", e
	}
	if _, e := tx.Exec(ctx, `SELECT d.id FROM edu_services d JOIN edu_plans p USING(lead_id) WHERE d.id=$1 AND p.department_id=$2 FOR UPDATE OF d`, id, a.DepartmentID); e != nil {
		return "", e
	}
	if a.Role == "teacher" {
		if _, e := tx.Exec(ctx, `SELECT e.binding_id FROM edu_teacher_eligibility e JOIN edu_services d ON d.kind=e.kind WHERE d.id=$1 AND e.binding_id=$2 FOR SHARE OF e`, id, a.BindingID); e != nil {
			return "", e
		}
	}
	var sid string
	err := tx.QueryRow(ctx, `SELECT student_id::text FROM edu_delivery_scope WHERE id=$1 AND department_id=$2 AND ($3='academic' OR teacher_binding_id=$4) AND ($5='' OR kind=$5)`, id, a.DepartmentID, a.Role, a.BindingID, kind).Scan(&sid)
	return sid, missing(err)
}
func lockAdvisees(ctx context.Context, tx pgx.Tx, a core.Actor, ids []string) error {
	if _, e := tx.Exec(ctx, `SELECT lead_id FROM edu_plans WHERE department_id=$1 AND student_id=ANY($2::uuid[]) ORDER BY lead_id FOR SHARE`, a.DepartmentID, ids); e != nil {
		return e
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM unnest($2::uuid[]) s WHERE NOT edu_can_advise($1,s,true))`, a.BindingID, ids).Scan(&ok)
	if e == nil && !ok {
		return domain.NotFound()
	}
	return e
}
func RecordWeeklyFollowUp(ctx context.Context, s *domain.Store, a core.Actor, id string, in WeeklyInput) (Receipt, error) {
	return domain.Run(ctx, s, a, advisor, func(tx pgx.Tx) (Receipt, error) {
		if _, e := time.Parse(time.DateOnly, in.OccurredOn); e != nil || !nonblank(in.ContactResult, in.Output, in.Feedback, in.TeacherProgress, in.Issue) {
			return Receipt{}, domain.Invalid("weeklyFollowUp")
		}
		switch in.RiskLevel {
		case "none", "low", "medium", "high":
		default:
			return Receipt{}, domain.Invalid("riskLevel")
		}
		if e := lockAdvisees(ctx, tx, a, []string{id}); e != nil {
			return Receipt{}, e
		}
		var start int
		var version int64
		e := tx.QueryRow(ctx, `SELECT week_start_iso,version FROM edu_current_policy WHERE department_id=$1`, a.DepartmentID).Scan(&start, &version)
		if errors.Is(e, pgx.ErrNoRows) {
			return Receipt{}, domain.Conflict("academic_policy_required", "未配置业务周起点")
		}
		if e != nil {
			return Receipt{}, e
		}
		return receipt(ctx, tx, a, tx.QueryRow(ctx, `INSERT INTO edu_weekly_facts(student_id,actor_id,occurred_on,contact_result,output,feedback,teacher_progress,issue,risk,week_start,policy_version,risk_level) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$3::date-((extract(isodow from $3::date)::int-$10::int+7)%7),$11,$12) RETURNING id::text,1`, id, a.UserID, in.OccurredOn, in.ContactResult, in.Output, in.Feedback, in.TeacherProgress, in.Issue, in.Risk, start, version, in.RiskLevel), "teaching.weekly.create", "weekly")
	})
}
func RecordTeachingProgress(ctx context.Context, s *domain.Store, a core.Actor, id string, in ProgressInput) (Receipt, error) {
	return domain.Run(ctx, s, a, teacher, func(tx pgx.Tx) (Receipt, error) {
		if in.Percent < 0 || in.Percent > 100 || !nonblank(in.Description, in.ServiceProgress) {
			return Receipt{}, domain.Invalid("progress")
		}
		if _, e := lockTask(ctx, tx, a, id, ""); e != nil {
			return Receipt{}, e
		}
		return receipt(ctx, tx, a, tx.QueryRow(ctx, `INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,$3,$4,$5) RETURNING id::text,1`, id, a.UserID, in.Percent, in.Description, in.ServiceProgress), "teaching.progress.create", "progress")
	})
}

var positiveUnits = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?$`)

// ImportLesson links a prior workbook's separately imported progress and
// original service units. It is not a submission path for a logged-in teacher.
func ImportLesson(ctx context.Context, s *domain.Store, a core.Actor, id string, in ImportedLesson) (Receipt, error) {
	return domain.Run(ctx, s, a, teacher, func(tx pgx.Tx) (Receipt, error) {
		start, se := time.Parse(time.RFC3339, in.StartedAt)
		end, ee := time.Parse(time.RFC3339, in.EndedAt)
		delta := end.Sub(start)
		if se != nil || ee != nil || in.OccurredOn != start.Format(time.DateOnly) || delta <= 0 || delta%time.Minute != 0 || delta/time.Minute > 2147483647 {
			return Receipt{}, domain.Invalid("duration")
		}
		if !positiveUnits.MatchString(in.Units) || strings.Trim(in.Units, ".0") == "" {
			return Receipt{}, domain.Invalid("units")
		}
		switch in.Category {
		case "portfolio", "design_software", "gpa", "paper", "patent", "competition", "other":
		default:
			return Receipt{}, domain.Invalid("category")
		}
		if in.ProofFileID == "" && in.ProofURL == "" || in.ProofURL != "" && !validURL(in.ProofURL) {
			return Receipt{}, domain.Invalid("proof")
		}
		sid, e := lockTask(ctx, tx, a, id, "")
		if e != nil {
			return Receipt{}, e
		}
		if in.ProofFileID != "" {
			if e := domain.RequireFile(ctx, tx, a, "task_evidence", id, in.ProofFileID); e != nil {
				return Receipt{}, e
			}
		}
		return receipt(ctx, tx, a, tx.QueryRow(ctx, `INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_file_id,proof_url) SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,p.id,NULLIF($11,'')::uuid,NULLIF($12,'') FROM edu_progress_facts p WHERE p.id=$10 AND p.delivery_id=$1 AND p.teacher_id=$3 RETURNING id::text,1`, id, sid, a.UserID, in.OccurredOn, start, end, int(delta/time.Minute), in.Units, in.Category, in.ProgressID, in.ProofFileID, in.ProofURL), "teaching.lesson.create", "lesson")
	})
}
