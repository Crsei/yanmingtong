package academic

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Only the assigned advisor with a separate fee grant may see a lesson's cost.
// Hourly terms, payroll notes and attendance files are never projected here.
type LessonHistory struct {
	ID                string      `json:"id"`
	DeliveryID        string      `json:"deliveryId"`
	TeacherName       string      `json:"teacherName"`
	Category          string      `json:"category"`
	EntryCategory     *string     `json:"entryCategory,omitempty"`
	OccurredOn        string      `json:"occurredOn"`
	StartedAt         *string     `json:"startedAt,omitempty"`
	EndedAt           *string     `json:"endedAt,omitempty"`
	Minutes           int         `json:"minutes"`
	Units             string      `json:"units"`
	Content           string      `json:"content"`
	ProofFileID       *string     `json:"proofFileId,omitempty"`
	ProofURL          *string     `json:"proofUrl,omitempty"`
	HasProofPassword  bool        `json:"hasProofPassword,omitempty"`
	AttendancePending bool        `json:"attendancePending"`
	Cost              *LessonCost `json:"cost,omitempty"`
}

type LessonCost struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	Verified bool   `json:"verified"`
}

type LessonHistoryPage struct {
	Items      []LessonHistory `json:"items"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

// The exact plan must belong to the current live binding's department and major.
// Being responsible for a different plan of the same student is not a grant.
const lessonPlanScope = `SELECT p.lead_id,p.student_id,
 (b.role='advisor' AND EXISTS(SELECT FROM edu_advisor_access a WHERE a.binding_id=b.id AND a.capability='feeView' AND a.enabled)) can_see_cost
 FROM edu_visible_plans p
 JOIN edu_active_bindings b ON b.id=$4 AND b.department_id=p.department_id AND b.role=$3
 AND (b.major_id IS NULL OR b.major_id=p.major_id)
 WHERE p.department_id=$2
 AND (b.role IN ('academic','director') OR (b.role='advisor' AND p.advisor_binding_id=b.id))`

// A business read does not confer attachment access. These are the existing
// ordinary academic/advisor proof purposes only; director evidence requires a
// separate system authorization and is never exposed through this endpoint.
const lessonProofVisible = `($3 IN ('academic','advisor') AND f.requested_department_id=$2
 AND f.verified_department_id=$2
 AND ((f.purpose='task_evidence' AND f.workflow_resource_id=l.delivery_id)
 OR (f.purpose='lesson_evidence' AND f.workflow_resource_id=l.student_id)))`

func PlanLessons(ctx context.Context, s *domain.Store, a core.Actor, lead, cursor string, limit int) (LessonHistoryPage, error) {
	return domain.Run(ctx, s, a, []string{"academic", "advisor", "director"}, func(tx pgx.Tx) (LessonHistoryPage, error) {
		if !validID(lead) || cursor != "" && !validID(cursor) {
			return LessonHistoryPage{}, domain.Invalid("id")
		}
		if limit < 1 || limit > 100 {
			return LessonHistoryPage{}, domain.Invalid("limit")
		}
		page, err := domain.ScanJSON[LessonHistoryPage](tx.QueryRow(ctx, `WITH plan AS (`+lessonPlanScope+` AND p.lead_id=$1),
 lessons AS NOT MATERIALIZED (SELECT l.id,l.delivery_id,l.student_id,l.teacher_id,l.occurred_on,l.started_at,l.ended_at,
 l.minutes,l.units,l.category,l.entry_category,l.progress_id,l.proof_file_id,l.proof_url,l.created_at,
 l.entry_category IS NOT NULL AND l.attendance_file_id IS NULL AS needs_proof,l.entry_fee,p.can_see_cost
 FROM edu_recorded_lessons l JOIN edu_services d ON d.id=l.delivery_id
 JOIN plan p ON p.lead_id=d.lead_id AND p.student_id=l.student_id),
 page AS (SELECT l.* FROM lessons l WHERE $5::text='' OR (l.occurred_on,l.created_at,l.id)<
 (SELECT c.occurred_on,c.created_at,c.id FROM lessons c WHERE c.id=nullif($5,'')::uuid)
 ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC LIMIT $6)
 SELECT jsonb_build_object('items',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'id',l.id,'deliveryId',l.delivery_id,'teacherName',u.display_name,'category',l.category,'entryCategory',l.entry_category,
 'occurredOn',l.occurred_on,'startedAt',l.started_at,'endedAt',l.ended_at,'minutes',l.minutes,'units',l.units::text,
 'content',CASE WHEN l.entry_category IS NOT NULL AND $3 IN ('academic','advisor') THEN p.description ELSE p.service_progress END,
 'attendancePending',l.needs_proof,
 'cost',CASE WHEN l.can_see_cost AND coalesce(c.amount,l.entry_fee) IS NOT NULL THEN
 jsonb_build_object('amount',coalesce(c.amount,l.entry_fee)::text,'currency',coalesce(c.currency,'CNY'),'verified',c.id IS NOT NULL) END,
 'proofFileId',CASE WHEN `+lessonProofVisible+` THEN l.proof_file_id END,
 'hasProofPassword',$3 IN ('academic','advisor') AND EXISTS(SELECT FROM edu_lesson_facts x WHERE x.id=l.id AND x.proof_password IS NOT NULL),
 'proofUrl',CASE WHEN $3 IN ('academic','advisor') THEN l.proof_url END))
 ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC)
 FROM page l JOIN users u ON u.id=l.teacher_id JOIN edu_progress_facts p ON p.id=l.progress_id
 LEFT JOIN fin_fact_balances c ON l.can_see_cost AND c.kind='lesson' AND c.source_id=l.id AND c.department_id=$2
 AND c.student_id=l.student_id AND c.state IN ('verified','settling','settled')
 LEFT JOIN private_files f ON f.id=l.proof_file_id),'[]'::jsonb)) FROM plan`, lead, a.DepartmentID, a.Role, a.BindingID, cursor, limit+1))
		if err != nil {
			return LessonHistoryPage{}, err
		}
		if len(page.Items) > limit {
			page.Items = page.Items[:limit]
			page.NextCursor = page.Items[limit-1].ID
		}
		return page, nil
	})
}

// Read the secret on explicit request only. Recheck the current assignment,
// plan or submitted claim instead of trusting possession of a lesson ID.
func LessonProofPassword(ctx context.Context, s *domain.Store, a core.Actor, id string) (string, error) {
	return domain.Run(ctx, s, a, []string{"teacher", "academic", "advisor", "finance"}, func(tx pgx.Tx) (string, error) {
		var password string
		err := tx.QueryRow(ctx, `SELECT x.proof_password
   FROM edu_recorded_lessons l JOIN edu_lesson_facts x ON x.id=l.id
   JOIN edu_services d ON d.id=l.delivery_id
   WHERE l.id=$1 AND x.proof_password IS NOT NULL AND (
     ($3='teacher' AND l.recorded_by_teacher=$4 AND edu_task_access(l.delivery_id,$4))
     OR ($3 IN ('academic','advisor') AND EXISTS(`+lessonPlanScope+` AND p.lead_id=d.lead_id AND p.student_id=l.student_id))
     OR ($3='finance' AND EXISTS(SELECT FROM fin_claims c WHERE c.kind='lesson' AND c.source_id=l.id
        AND c.department_id=$2 AND c.state<>'draft')))`, id, a.DepartmentID, a.Role, a.BindingID).Scan(&password)
		if err != nil {
			return "", err
		}
		return password, domain.Audit(ctx, tx, a, "teaching.lesson.password.read", "lesson", id, "", 1)
	})
}
