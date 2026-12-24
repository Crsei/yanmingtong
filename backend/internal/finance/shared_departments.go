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
	Items []SharedDepartment `json:"items"`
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

// Do not substitute the requested department into the actor: this permission is
// confined to these projections and must never authorize a transaction or file.
const sharedScope = ` FROM fin_read_bindings b JOIN fin_read_access g ON g.binding_id=b.id
 JOIN departments d ON d.id=g.department_id
 WHERE b.id=$1 AND b.user_id=$2 AND b.department_id=$3 AND d.id<>b.department_id AND g.enabled`

func ListSharedDepartments(ctx context.Context, s *domain.Store, a core.Actor) (SharedDepartments, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (SharedDepartments, error) {
		rows, err := tx.Query(ctx, `SELECT d.id::text,d.code,d.name`+sharedScope+` ORDER BY d.code`, a.BindingID, a.UserID, a.DepartmentID)
		if err != nil {
			return SharedDepartments{}, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[SharedDepartment])
		return SharedDepartments{Items: items}, err
	})
}

func requireSharedDepartment(ctx context.Context, tx pgx.Tx, a core.Actor, q Filter) error {
	if err := q.valid(); err != nil {
		return err
	}
	var granted int
	return check(tx.QueryRow(ctx, `SELECT 1`+sharedScope+` AND d.id=$4 FOR SHARE OF g`, a.BindingID, a.UserID, a.DepartmentID, q.DepartmentID).Scan(&granted))
}

func ListSharedStudents(ctx context.Context, s *domain.Store, a core.Actor, q Filter, keyword string) (SharedStudents, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (SharedStudents, error) {
		if err := requireSharedDepartment(ctx, tx, a, q); err != nil {
			return SharedStudents{}, err
		}
		return domain.ScanJSON[SharedStudents](tx.QueryRow(ctx, `WITH page AS (
 SELECT s.id,s.customer_name,s.student_code,s.created_at FROM acq_students s
 WHERE s.department_id=$1 AND ($2='' OR strpos(lower(s.student_code),lower($2))>0 OR strpos(lower(s.customer_name),lower($2))>0)
 AND ($3='' OR (s.created_at,s.id)<(SELECT created_at,id FROM acq_students WHERE id=nullif($3,'')::uuid AND department_id=$1))
 ORDER BY s.created_at DESC,s.id DESC LIMIT $4
 ), lessons AS (
 SELECT l.student_id,count(*) lesson_count,sum(l.minutes) minutes,
 count(*) FILTER (WHERE l.attendance_file_id IS NULL) missing
 FROM page p JOIN edu_recorded_lessons l ON l.student_id=p.id
 JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=p.id AND d.department_id=$1
 GROUP BY l.student_id
 ) SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_build_object('id',p.id,'name',p.customer_name,'code',p.student_code,
 'lessonCount',coalesce(l.lesson_count,0),'minutes',coalesce(l.minutes,0),'missingProofCount',coalesce(l.missing,0),
 'balances',ARRAY(SELECT jsonb_build_object('currency',v.currency,'contractAmount',v.contract_amount::text,
 'received',v.received::text,'lessonCost',v.lesson_cost::text,'verifiedCost',v.verified_cost::text,
 'unverifiedLessonCost',v.unverified_lesson_cost::text,'estimatedProfit',v.estimated_profit::text)
 FROM fin_student_balances_by_currency v WHERE v.department_id=$1 AND v.student_id=p.id ORDER BY v.currency))
 ORDER BY p.created_at DESC,p.id DESC),'[]'))
 FROM page p LEFT JOIN lessons l ON l.student_id=p.id`, q.DepartmentID, strings.TrimSpace(keyword), q.Cursor, q.limit()))
	})
}

func ListSharedLessons(ctx context.Context, s *domain.Store, a core.Actor, q Filter, student string) (SharedLessons, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (SharedLessons, error) {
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
 LEFT JOIN fin_claims c ON c.kind='lesson' AND c.source_id=l.id AND c.department_id=d.department_id AND c.student_id=s.id
 LEFT JOIN fin_revisions r ON r.claim_id=c.id AND r.revision=c.revision
 WHERE l.student_id=s.id AND ($3='' OR (l.occurred_on,l.created_at,l.id)<(
 SELECT occurred_on,created_at,id FROM edu_recorded_lessons WHERE id=nullif($3,'')::uuid AND student_id=s.id))
 ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC LIMIT $4))
 FROM acq_students s WHERE s.department_id=$1 AND s.id=$2`, q.DepartmentID, student, q.Cursor, q.limit()))
	})
}
