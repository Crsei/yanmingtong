// Package finance owns accrual, verification and settlement. PostgreSQL numeric
// is authoritative; monetary values cross the transport as decimal strings.
package finance

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var financeRoles = []string{"finance"}
var claimRoles = []string{"teacher", "finance", "director"}
var readers = []string{"finance", "director"}
var decimal = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,4})?$`)
var unitPattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,8})?$`)
var currency = regexp.MustCompile(`^[A-Z]{3}$`)

func civil(layout, x string) bool    { t, e := time.Parse(layout, x); return e == nil && t.Year() > 0 }
func day(x string) bool              { return civil("2006-01-02", x) }
func month(x string) bool            { return civil("2006-01", x) }
func validText(x string, n int) bool { return strings.TrimSpace(x) != "" && len([]rune(x)) <= n }
func check(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	var p *pgconn.PgError
	if errors.As(e, &p) {
		switch p.Code {
		case "23505", "40001", "40P01":
			return domain.Conflict("finance_conflict", "Record already processed or concurrently changed")
		case "23514", "22003", "22007", "22P02":
			return domain.Invalid("financeInput")
		}
	}
	return e
}
func policyGate() error {
	return domain.Conflict("finance_policy_required", "An unambiguous approved policy, eligible payee and supported source are required")
}
func wrongState() error {
	return domain.Conflict("finance_state_conflict", "Review the current revision and settlement state")
}
func file(ctx context.Context, tx pgx.Tx, a core.Actor, id string) error {
	if id == "" {
		return domain.Invalid("evidenceId")
	}
	return domain.RequireFile(ctx, tx, a, "finance_evidence", a.UserID, id)
}

type Filter struct {
	DepartmentID, MajorID, AdvisorID, TeacherID, ClassType, Cohort, Month, Year, Cursor string
	Limit                                                                               *int
}

func (q Filter) limit() int {
	if q.Limit == nil {
		return 50
	}
	return *q.Limit
}
func (q Filter) valid() error {
	if q.limit() < 1 || q.limit() > 100 {
		return domain.Invalid("limit")
	}
	if q.Month != "" && !month(q.Month) {
		return domain.Invalid("month")
	}
	if q.Year != "" {
		if !civil("2006", q.Year) || q.Month != "" {
			return domain.Invalid("year")
		}
	}
	return nil
}

type ReceiptList struct {
	ContractID  string    `json:"contractId"`
	Currency    string    `json:"currency"`
	Receivable  string    `json:"receivable"`
	Received    string    `json:"received"`
	Outstanding string    `json:"outstanding"`
	DueOn       string    `json:"dueOn,omitempty"`
	Items       []Receipt `json:"items"`
}

// One authoritative row per immutable source. A budget is an approved, single
// obligation, never an arbitrary amount supplied by the applicant. Receipt,
// forecast and dividend tables deliberately do not participate.
const sourceSQL = `SELECT l.id,'lesson'::text kind,l.category,d.department_id,l.teacher_id payee_id,l.student_id,l.occurred_on,NULL::text currency,l.units basis,'out'::text direction,p.description, true eligible,l.minutes FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id JOIN edu_progress_facts p ON p.id=l.progress_id AND p.delivery_id=l.delivery_id AND p.teacher_id=l.teacher_id WHERE EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL WHERE y.department_id=d.department_id AND y.user_id=l.teacher_id AND y.kind='teacher')
 AND NOT EXISTS(SELECT FROM edu_current_lesson_imports i WHERE i.lesson_id=l.id)
 UNION ALL SELECT f.id,'frontend',f.category,f.department_id,f.payee_id,f.student_id,f.occurred_on,f.currency,f.amount,'out',f.line_key,(f.paid=0),NULL::integer FROM acq_fee_balances f WHERE f.amount>0
 UNION ALL SELECT b.id,b.kind,b.category,b.department_id,b.payee_id,b.student_id,b.occurred_on,b.currency,b.ceiling,b.direction,b.detail,true,NULL::integer FROM fin_budgets b WHERE (b.student_id IS NULL OR EXISTS(SELECT FROM acq_students u WHERE u.id=b.student_id AND u.department_id=b.department_id)) AND (b.patent_id IS NULL OR EXISTS(SELECT FROM edu_patent_scope t WHERE t.id=b.patent_id AND t.department_id=b.department_id AND t.student_id=b.student_id)) AND (b.original_claim_id IS NULL OR EXISTS(SELECT FROM fin_fact_balances o WHERE o.id=b.original_claim_id AND o.kind NOT IN ('frontend','correction') AND o.department_id=b.department_id AND o.student_id IS NOT DISTINCT FROM b.student_id AND o.payee_id=b.payee_id AND o.currency=b.currency AND o.state='settled' AND (b.direction='out' OR b.ceiling<=o.paid))) AND EXISTS(SELECT FROM fin_payees y WHERE y.department_id=b.department_id AND y.user_id=b.payee_id AND CASE WHEN b.kind='fixed' THEN y.kind='fixed' WHEN b.kind IN ('project','labor') THEN y.kind IN ('teacher','vendor','fixed') ELSE true END)`

// A historical expense is not a fresh payable. Use the same predicate in
// listings and in the direct draft-by-ID path.
const claimableSQL = `SELECT src.* FROM (` + sourceSQL + `) src WHERE NOT EXISTS (
 SELECT FROM batch_fee_holds h WHERE h.kind=src.kind AND h.source_id=src.id)`

func MySources(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Sources, error) {
	return sources(ctx, s, a, q, []string{"teacher"}, true)
}
func FinanceSources(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (Sources, error) {
	return sources(ctx, s, a, q, financeRoles, false)
}
func sources(ctx context.Context, s *domain.Store, a core.Actor, q Filter, roles []string, own bool) (Sources, error) {
	return domain.Run(ctx, s, a, roles, func(tx pgx.Tx) (Sources, error) {
		if e := q.valid(); e != nil {
			return Sources{}, e
		}
		return domain.ScanJSON[Sources](tx.QueryRow(ctx, `WITH page AS (
 SELECT x.* FROM (`+claimableSQL+`) x
 WHERE department_id=$1 AND (NOT $2 OR payee_id=$3 AND kind IN ('lesson','project','labor','extra','fixed'))
 AND (nullif($4,'')::uuid IS NULL OR id>nullif($4,'')::uuid) AND eligible
 AND NOT EXISTS(SELECT FROM fin_claims c WHERE c.kind=x.kind AND c.source_id=x.id) ORDER BY x.id LIMIT $5)
 SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'id',x.id,'kind',x.kind,'category',x.category,'occurredOn',x.occurred_on,'payeeId',x.payee_id,'studentId',x.student_id,
 'currency',x.currency,'basis',x.basis::text,'description',x.description,
 'lesson',(SELECT jsonb_build_object(`+lessonFields+`,'entryCategory',CASE WHEN l.entry_binding_id IS NOT NULL THEN l.entry_category END,'quote',(SELECT jsonb_strip_nulls(jsonb_build_object('manualHours',l.teacher_quote @> '{"manualHours":true}','rate',q.rate::text,'amount',q.amount::text,'currency',q.currency,'version',q.version,'units',q.units::text,'minutesPerUnit',q.minutes_per_unit,'message',q.message)) FROM (`+lessonPricingSQL+`)q WHERE q.id=l.id))`+lessonTables+`WHERE x.kind='lesson' AND l.id=x.id AND st.department_id=x.department_id
 AND (NOT $2 OR edu_task_access(l.delivery_id,$6)))
 )) ORDER BY x.id),'[]')) FROM page x`, a.DepartmentID, own, a.UserID, q.Cursor, q.limit(), a.BindingID))
	})
}
