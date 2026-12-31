package finance

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type ImportReview struct {
	ID               string   `json:"id"`
	Reference        string   `json:"reference"`
	StudentName      string   `json:"studentName"`
	TeacherName      string   `json:"teacherName"`
	OccurredOn       string   `json:"occurredOn"`
	Category         string   `json:"category"`
	EntryCategory    string   `json:"entryCategory,omitempty"`
	HasProof         bool     `json:"hasProof"`
	HasAttendance    bool     `json:"hasAttendance"`
	Minutes          int      `json:"minutes"`
	Amount           string   `json:"amount"`
	ApprovedAmount   string   `json:"approvedAmount,omitempty"`
	ApprovedCurrency string   `json:"approvedCurrency,omitempty"`
	State            string   `json:"state"`
	Blockers         []string `json:"blockers"`
	ClaimID          string   `json:"claimId,omitempty"`
	Revision         int64    `json:"revision"`
	Reason           string   `json:"reason,omitempty"`
	CanQueue         bool     `json:"canQueue"`
}

type ImportReviews struct {
	Items []ImportReview `json:"items"`
}

type ImportQueueInput struct {
	Revision   int64  `json:"revision"`
	Reason     string `json:"reason,omitempty"`
	EvidenceID string `json:"evidenceId,omitempty"`
}

// Raw workbook fees are not approvals. Use the exact minute quote, never the
// lesson's rounded display quantity. Rejected claims keep their locked quote.
// Native claims otherwise leave this queue, including pre-upgrade submissions.
const importReviewsSQL = `SELECT l.id,i.department_id,i.reference,l.student_id,s.customer_name,l.teacher_id,u.display_name,
 l.entry_binding_id,b.user_id creator_id,l.occurred_on,coalesce(c.category,matched.category,l.category) category,l.entry_category,l.minutes,l.entry_fee,l.attendance_file_id,g.description,
 l.proof_file_id IS NOT NULL OR l.proof_url IS NOT NULL AS has_proof,
 c.id claim_id,coalesce(c.revision,0) revision,v.reason,q.policy_id,q.rate_id,q.version,q.units,q.rate,
 approved.amount,approved.currency,
 array_remove(ARRAY[
  CASE WHEN i.held THEN 'held' END,
  CASE WHEN y.user_id IS NULL THEN 'payee' END,
  CASE WHEN c.id IS NULL AND q.policy_id IS NULL AND (y.user_id IS NOT NULL OR NOT EXISTS (
    SELECT FROM fin_effective_policies p WHERE p.department_id=i.department_id AND p.kind='lesson' AND p.category=l.category
    AND l.occurred_on>=p.valid_from AND l.occurred_on<p.valid_until)) THEN 'policy' END,
  CASE WHEN approved.currency<>'CNY' THEN 'currency' END,
  CASE WHEN approved.amount<>l.entry_fee OR q.units<=0 THEN 'amount' END
 ],NULL) blockers
 FROM edu_current_lesson_imports i JOIN edu_recorded_lessons l ON l.id=i.lesson_id
 JOIN acq_students s ON s.id=l.student_id AND s.department_id=i.department_id
 JOIN edu_progress_facts g ON (g.id,g.delivery_id,g.teacher_id)=(l.progress_id,l.delivery_id,l.teacher_id)
 JOIN users u ON u.id=l.teacher_id JOIN role_bindings b ON b.id=l.entry_binding_id
 LEFT JOIN fin_payees y ON u.disabled_at IS NULL AND y.department_id=i.department_id AND y.user_id=u.id AND y.kind='teacher'
 LEFT JOIN fin_claims c ON c.kind='lesson' AND c.source_id=l.id
 LEFT JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision)
 LEFT JOIN fin_reviews v ON (v.claim_id,v.revision)=(c.id,c.revision)
 LEFT JOIN fin_lesson_claim_quotes saved ON saved.claim_id=c.id
 LEFT JOIN LATERAL fin_price_delivery_lesson(l.delivery_id,i.department_id,l.teacher_id,l.category,l.occurred_on,l.minutes,NULL,l.entry_category) q ON c.id IS NULL
 LEFT JOIN fin_policies matched ON matched.id=q.policy_id
 CROSS JOIN LATERAL (SELECT coalesce(saved.amount,q.amount) amount,coalesce(c.currency,q.currency) currency) approved
 WHERE l.entry_fee>0 AND (c.id IS NULL OR (c.department_id=i.department_id AND c.state='rejected' AND r.import_submitter_id IS NOT NULL))`

func ListImportReviews(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (ImportReviews, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (ImportReviews, error) {
		if err := q.valid(); err != nil {
			return ImportReviews{}, err
		}
		return domain.ScanJSON[ImportReviews](tx.QueryRow(ctx, `WITH page AS (
 SELECT * FROM (`+importReviewsSQL+`) p WHERE department_id=$1 AND (nullif($2,'')::uuid IS NULL OR id>nullif($2,'')::uuid)
 ORDER BY id LIMIT $3)
 SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'id',id,'reference',reference,'studentName',customer_name,'teacherName',display_name,'occurredOn',occurred_on,
 'category',category,'entryCategory',entry_category,'hasProof',has_proof,'hasAttendance',attendance_file_id IS NOT NULL,
 'minutes',minutes,'amount',entry_fee::text,'approvedAmount',amount::text,'approvedCurrency',currency,
 'state',CASE WHEN claim_id IS NOT NULL THEN 'rejected' WHEN cardinality(blockers)>0 THEN 'blocked' ELSE 'ready' END,
 'blockers',blockers,'claimId',claim_id,'revision',revision,'reason',reason,'canQueue',cardinality(blockers)=0 AND teacher_id<>$4
 )) ORDER BY id),'[]')) FROM page`, a.DepartmentID, q.Cursor, q.limit(), a.UserID))
	})
}

// QueueImportedLesson runs inside the administrator's transaction. An absent
// import, missing prerequisite or existing claim is not an import failure.
func QueueImportedLesson(ctx context.Context, tx pgx.Tx, lessonID string) error {
	_, err := queueImport(ctx, tx, core.Actor{}, lessonID, ImportQueueInput{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func QueueImportReview(ctx context.Context, s *domain.Store, a core.Actor, id string, in ImportQueueInput) (Claim, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Claim, error) {
		if in.Revision < 0 || in.Revision == 0 && (in.Reason != "" || in.EvidenceID != "") {
			return Claim{}, domain.Invalid("revision")
		}
		if in.Revision > 0 {
			if !validText(in.Reason, 2048) {
				return Claim{}, domain.Invalid("reason")
			}
			if err := file(ctx, tx, a, in.EvidenceID); err != nil {
				return Claim{}, err
			}
		}
		claimID, err := queueImport(ctx, tx, a, id, in)
		if err != nil {
			return Claim{}, check(err)
		}
		return claim(ctx, tx, a, claimID)
	})
}

func queueImport(ctx context.Context, tx pgx.Tx, a core.Actor, lessonID string, in ImportQueueInput) (string, error) {
	// The batch history writer locks fin_claims exclusively against writers.
	// Acquire our writer lock before reading holds; serialize with corrections,
	// concurrent queues, account disabling and personal-rate approvals as well.
	if _, err := tx.Exec(ctx, `LOCK TABLE fin_claims IN ROW EXCLUSIVE MODE`); err != nil {
		return "", err
	}
	var submitter string
	err := tx.QueryRow(ctx, `SELECT coalesce(nullif($3,'')::uuid,admin.user_id,b.user_id)
 FROM edu_lesson_facts l JOIN edu_current_lesson_imports i ON i.lesson_id=l.id
 JOIN departments d ON d.id=i.department_id JOIN users u ON u.id=l.teacher_id
 JOIN role_bindings b ON b.id=l.entry_binding_id
 LEFT JOIN role_bindings admin ON admin.id=nullif(current_setting('ymt.system_binding',true),'')::uuid
 WHERE l.id=$1 AND EXISTS(SELECT FROM edu_recorded_lessons current_lesson WHERE current_lesson.id=l.id AND current_lesson.entry_fee>0)
 AND (nullif($2,'')::uuid IS NULL OR d.id=nullif($2,'')::uuid)
 AND u.id IS DISTINCT FROM nullif($3,'')::uuid FOR NO KEY UPDATE OF l FOR SHARE OF d,u`, lessonID, a.DepartmentID, a.UserID).Scan(&submitter)
	if err != nil {
		return "", err
	}
	var id string
	description, evidence := in.Reason, in.EvidenceID
	if in.Revision == 0 {
		err = tx.QueryRow(ctx, `WITH priced AS (
 SELECT * FROM (`+importReviewsSQL+`) p WHERE id=$1 AND claim_id IS NULL AND cardinality(blockers)=0
 ), inserted AS (
 INSERT INTO fin_claims(department_id,student_id,payee_id,creator_id,creator_binding_id,kind,category,source_id,policy_id,occurred_on,currency,direction,base_units,unit_rate,state)
 SELECT department_id,student_id,teacher_id,creator_id,entry_binding_id,'lesson',category,id,policy_id,occurred_on,currency,'out',units,rate,'pending' FROM priced RETURNING id
 ), quoted AS (
 INSERT INTO fin_lesson_claim_quotes(claim_id,rate_id,version,units,amount)
 SELECT i.id,p.rate_id,p.version,p.units,p.amount FROM inserted i CROSS JOIN priced p RETURNING claim_id)
 SELECT q.claim_id,p.description,coalesce(p.attendance_file_id::text,'') FROM quoted q CROSS JOIN priced p`, lessonID).Scan(&id, &description, &evidence)
	} else {
		err = tx.QueryRow(ctx, `UPDATE fin_claims c SET state='pending',revision=c.revision+1
 FROM (`+importReviewsSQL+`) p WHERE p.id=$1 AND p.claim_id=c.id AND cardinality(p.blockers)=0
 AND c.state='rejected' AND c.revision=$2 AND NOT EXISTS(SELECT FROM fin_revisions r WHERE r.claim_id=c.id AND r.evidence_id=$3)
 RETURNING c.id`, lessonID, in.Revision, evidence).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) && a.UserID != "" {
		return "", wrongState()
	}
	if err != nil {
		return "", err
	}
	if err = appendRevision(ctx, tx, id, in.Revision+1, "", description, evidence, submitter); err != nil {
		return "", err
	}
	return id, domain.Audit(ctx, tx, a, "finance.import.submit", "claim", id, in.Reason, in.Revision+1)
}
