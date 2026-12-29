package finance

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type SharedDepartment struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type SharedDepartments struct {
	Items    []SharedDepartment `json:"items"`
	Students int                `json:"students"`
	Lessons  int                `json:"lessons"`
	Totals   []CompanyBalance   `json:"totals"`
}

type CompanyBalance struct {
	Currency        string `json:"currency"`
	Receivable      string `json:"receivable"`
	Received        string `json:"received"`
	Outstanding     string `json:"outstanding"`
	LessonCost      string `json:"lessonCost"`
	Unverified      string `json:"unverified"`
	Accrued         string `json:"accrued"`
	Paid            string `json:"paid"`
	Unpaid          string `json:"unpaid"`
	NonHourly       string `json:"nonHourly"`
	EstimatedProfit string `json:"estimatedProfit,omitempty"`
}

type SharedBalance struct {
	Currency             string `json:"currency"`
	ContractAmount       string `json:"contractAmount"`
	Received             string `json:"received"`
	LessonCost           string `json:"lessonCost"`
	VerifiedCost         string `json:"verifiedCost"`
	UnverifiedLessonCost string `json:"unverifiedLessonCost"`
	EstimatedProfit      string `json:"estimatedProfit,omitempty"`
}

type SharedStudent struct {
	DepartmentID      string          `json:"departmentId"`
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Code              string          `json:"code"`
	LessonCount       int             `json:"lessonCount"`
	Minutes           int             `json:"minutes"`
	MissingProofCount int             `json:"missingProofCount"`
	Balances          []SharedBalance `json:"balances"`
}

type SharedStudents struct {
	Items []SharedStudent `json:"items"`
}

type SharedLesson struct {
	ID               string `json:"id"`
	OccurredOn       string `json:"occurredOn"`
	TeacherName      string `json:"teacherName"`
	Course           string `json:"course"`
	Minutes          int    `json:"minutes"`
	OriginalFee      string `json:"originalFee,omitempty"`
	OriginalCurrency string `json:"originalCurrency,omitempty"`
	MissingProof     bool   `json:"missingProof"`
	MissingRecording bool   `json:"missingRecording"`
	AwaitingReview   bool   `json:"awaitingReview"`
	ClaimState       string `json:"claimState,omitempty"`
	ClaimAmount      string `json:"claimAmount,omitempty"`
	ClaimCurrency    string `json:"claimCurrency,omitempty"`
}

type SharedLessons struct {
	Items []SharedLesson `json:"items"`
}

// The actor keeps their own appointment. Only these read-only projections
// accept a different department. Lock the classification through the read.
func companyReader(ctx context.Context, tx pgx.Tx, a core.Actor) (bool, error) {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM fin_company_readers b
 JOIN departments d ON d.id=b.department_id
 WHERE b.binding_id=$1 AND b.user_id=$2 AND b.department_id=$3 AND b.role=$4 FOR SHARE OF d)`,
		a.BindingID, a.UserID, a.DepartmentID, a.Role).Scan(&allowed)
	return allowed, err
}

func ListSharedDepartments(ctx context.Context, s *domain.Store, a core.Actor, department string) (SharedDepartments, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (SharedDepartments, error) {
		allowed, err := companyReader(ctx, tx, a)
		if err != nil || !allowed {
			return SharedDepartments{Items: []SharedDepartment{}, Totals: []CompanyBalance{}}, err
		}
		return domain.ScanJSON[SharedDepartments](tx.QueryRow(ctx, companySummary, department))
	})
}

func requireSharedDepartment(ctx context.Context, tx pgx.Tx, a core.Actor, q Filter) error {
	if err := q.valid(); err != nil {
		return err
	}
	allowed, err := companyReader(ctx, tx, a)
	if err != nil {
		return err
	}
	if !allowed {
		return core.Fail(403, "forbidden", "当前岗位不能查看全公司财务账目。")
	}
	if q.DepartmentID == "" {
		return nil
	}
	var found int
	return check(tx.QueryRow(ctx, `SELECT 1 FROM departments WHERE id=$1`, q.DepartmentID).Scan(&found))
}

func ListSharedStudents(ctx context.Context, s *domain.Store, a core.Actor, q Filter, keyword string) (SharedStudents, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (SharedStudents, error) {
		if err := requireSharedDepartment(ctx, tx, a, q); err != nil {
			return SharedStudents{}, err
		}
		return domain.ScanJSON[SharedStudents](tx.QueryRow(ctx, `WITH page AS (
 SELECT s.id,s.department_id,s.customer_name,s.student_code,s.created_at FROM acq_students s
 WHERE ($1='' OR s.department_id=nullif($1,'')::uuid) AND ($2='' OR strpos(lower(s.student_code),lower($2))>0 OR strpos(lower(s.customer_name),lower($2))>0)
 AND ($3='' OR (s.created_at,s.id)<(SELECT created_at,id FROM acq_students WHERE id=nullif($3,'')::uuid AND ($1='' OR department_id=nullif($1,'')::uuid)))
 ORDER BY s.created_at DESC,s.id DESC LIMIT $4
 ), lessons AS (
 SELECT l.student_id,count(*) lesson_count,sum(l.minutes) minutes,
 count(*) FILTER (WHERE l.attendance_file_id IS NULL) missing
 FROM page p JOIN edu_recorded_lessons l ON l.student_id=p.id
 JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=p.id AND d.department_id=p.department_id
 GROUP BY l.student_id
 ) SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_build_object('id',p.id,'departmentId',p.department_id,'name',p.customer_name,'code',p.student_code,
 'lessonCount',coalesce(l.lesson_count,0),'minutes',coalesce(l.minutes,0),'missingProofCount',coalesce(l.missing,0),
 'balances',ARRAY(SELECT jsonb_build_object('currency',v.currency,'contractAmount',v.contract_amount::text,
 'received',v.received::text,'lessonCost',v.lesson_cost::text,'verifiedCost',v.verified_cost::text,
 'unverifiedLessonCost',v.unverified_lesson_cost::text,'estimatedProfit',v.estimated_profit::text)
 FROM fin_student_balances_by_currency v WHERE v.department_id=p.department_id AND v.student_id=p.id ORDER BY v.currency))
 ORDER BY p.created_at DESC,p.id DESC),'[]'))
 FROM page p LEFT JOIN lessons l ON l.student_id=p.id`, q.DepartmentID, strings.TrimSpace(keyword), q.Cursor, q.limit()))
	})
}

func ListSharedLessons(ctx context.Context, s *domain.Store, a core.Actor, q Filter, student string) (SharedLessons, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (SharedLessons, error) {
		if err := requireSharedDepartment(ctx, tx, a, q); err != nil {
			return SharedLessons{}, err
		}
		return domain.ScanJSON[SharedLessons](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',ARRAY(
 SELECT jsonb_build_object('id',l.id,'occurredOn',l.occurred_on,'teacherName',u.display_name,
 'course',coalesce(l.entry_category,l.category),'minutes',l.minutes,
 'originalFee',coalesce(l.entry_fee::text,l.teacher_quote->>'amount'),
 'originalCurrency',CASE WHEN l.entry_fee IS NOT NULL THEN 'CNY' ELSE l.teacher_quote->>'currency' END,
 'missingProof',l.attendance_file_id IS NULL,'missingRecording',l.proof_file_id IS NULL AND l.proof_url IS NULL,
 'awaitingReview',i.lesson_id IS NOT NULL AND NOT i.held AND l.entry_fee>0 AND c.id IS NULL,
 'claimState',c.state,'claimAmount',r.amount::text,'claimCurrency',c.currency)
 FROM edu_recorded_lessons l JOIN users u ON u.id=l.teacher_id
 JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id AND d.department_id=s.department_id
 LEFT JOIN edu_current_lesson_imports i ON i.lesson_id=l.id AND i.department_id=d.department_id
 LEFT JOIN fin_claims c ON c.kind='lesson' AND c.source_id=l.id AND c.department_id=d.department_id AND c.student_id=s.id AND c.state<>'draft'
 LEFT JOIN fin_revisions r ON r.claim_id=c.id AND r.revision=c.revision
 WHERE l.student_id=s.id AND ($3='' OR (l.occurred_on,l.created_at,l.id)<(
 SELECT occurred_on,created_at,id FROM edu_recorded_lessons WHERE id=nullif($3,'')::uuid AND student_id=s.id))
 ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC LIMIT $4))
 FROM acq_students s WHERE s.department_id=$1 AND s.id=$2`, q.DepartmentID, student, q.Cursor, q.limit()))
	})
}
