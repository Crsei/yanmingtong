package finance

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Source previews can show availability, never file IDs or recording URLs.
const lessonFields = `'teacherId',l.teacher_id,'teacherName',u.display_name,'studentId',l.student_id,'studentName',st.customer_name,'deliveryId',l.delivery_id,'startedAt',l.started_at,'endedAt',l.ended_at,'minutes',l.minutes,'recordedUnits',l.units::text,'manualHours',l.teacher_quote @> '{"manualHours":true}','progressId',g.id,'progress',g.percent,'content',g.description,
 'hasProof',l.proof_file_id IS NOT NULL OR l.proof_url IS NOT NULL,'hasAttendance',l.attendance_file_id IS NOT NULL`
const lessonTables = ` FROM edu_recorded_lessons l JOIN edu_progress_facts g ON (g.id,g.delivery_id,g.teacher_id)=(l.progress_id,l.delivery_id,l.teacher_id) JOIN users u ON u.id=l.teacher_id JOIN acq_students st ON st.id=l.student_id `

const claimJSON = `jsonb_strip_nulls(jsonb_build_object('id',c.id,'revision',c.revision,'state',c.state,'kind',c.kind,'category',c.category,'sourceId',c.source_id,'payeeId',c.payee_id,'studentId',c.student_id,'occurredOn',c.occurred_on,'currency',c.currency,'direction',c.direction,'amount',c.amount::text,'paid',c.paid::text,'unpaid',c.unpaid::text,'policyVersion',coalesce((SELECT q.version FROM fin_lesson_claim_quotes q WHERE q.claim_id=c.id),p.version),'description',c.description,'evidenceId',c.evidence_id,'units',c.units::text,'unitRate',c.unit_rate::text,'settlementId',c.settlement_id,'lastPaymentOn',c.last_payment_on,
 'lesson',(SELECT jsonb_build_object(` + lessonFields + `,'minutesPerUnit',CASE WHEN l.teacher_quote @> '{"manualHours":true}' THEN 60 ELSE p.minutes_per_unit END,
 'hasProofPassword',c.state<>'draft' AND EXISTS(SELECT FROM edu_lesson_facts x WHERE x.id=l.id AND x.proof_password IS NOT NULL),'proofFileId',CASE WHEN c.state<>'draft' THEN l.proof_file_id END,'proofUrl',CASE WHEN c.state<>'draft' THEN l.proof_url END,'entryCategory',CASE WHEN c.state<>'draft' OR l.entry_binding_id IS NOT NULL THEN l.entry_category END,'teacherNote',CASE WHEN c.state<>'draft' THEN l.teacher_note END,'attendanceFileId',CASE WHEN c.state<>'draft' THEN l.attendance_file_id END)` + lessonTables + `WHERE c.kind='lesson' AND l.id=c.source_id AND st.department_id=c.department_id),
 'origin',CASE WHEN c.kind='frontend' THEN (SELECT jsonb_build_object('name',u.display_name,'reference',f.line_key||':'||fp.version,'group',f.report_group,'basis',f.basis_amount::text,'rate',f.rate::text) FROM acq_fee_sources f JOIN acq_fee_policies fp ON fp.id=f.policy_id JOIN users u ON u.id=f.payee_id WHERE f.id=c.source_id) ELSE (SELECT jsonb_build_object('name',b.detail,'reference',b.external_key,'group',b.category,'basis',b.ceiling::text,'rate','1','patentId',b.patent_id,'patentType',t.patent_type,'patentName',d.content,'bookId',b.book_id,'originalClaimId',b.original_claim_id) FROM fin_budgets b LEFT JOIN edu_patents t ON t.id=b.patent_id LEFT JOIN edu_services d ON d.id=t.id WHERE b.id=c.source_id AND b.kind=c.kind) END,
 'revisions',(SELECT coalesce(jsonb_agg(jsonb_build_object('revision',r.revision,'amount',r.amount::text,'units',r.units::text,'description',r.description,'evidenceId',r.evidence_id,'imported',r.import_submitter_id IS NOT NULL,'createdAt',r.created_at) ORDER BY r.revision),'[]') FROM fin_revisions r WHERE r.claim_id=c.id),
 'reviews',(SELECT coalesce(jsonb_agg(jsonb_build_object('revision',v.revision,'decision',v.decision,'reason',v.reason,'reviewerId',v.reviewer_id,'evidenceId',v.evidence_id,'reviewedAt',v.created_at) ORDER BY v.revision),'[]') FROM fin_reviews v WHERE v.claim_id=c.id),
 'allocations',(SELECT coalesce(jsonb_agg(jsonb_build_object('paymentId',t.id,'paidOn',t.paid_on,'amount',v.amount::text,'evidenceId',t.evidence_id) ORDER BY t.paid_on,t.id),'[]') FROM fin_allocations v JOIN fin_payments t ON t.id=v.payment_id WHERE v.claim_id=c.id)))`

// The actor is the active, transaction-authorized binding, never one supplied
// by the browser. The commands below still lock and recheck on every write.
const scopedClaimJSON = claimJSON + ` || jsonb_build_object(
 'canSubmit',c.state='draft' AND owner.creator_binding_id=f.actor_binding,
 'canResubmit',c.state='rejected' AND owner.creator_binding_id=f.actor_binding
  AND NOT EXISTS(SELECT FROM fin_revisions r WHERE (r.claim_id,r.revision)=(c.id,c.revision) AND r.import_submitter_id IS NOT NULL),
 'canReview',c.state='pending' AND f.actor_role='finance' AND c.creator_id<>f.actor_user AND c.payee_id<>f.actor_user
  AND NOT EXISTS(SELECT FROM fin_revisions r WHERE (r.claim_id,r.revision)=(c.id,c.revision) AND r.import_submitter_id=f.actor_user))`

func claim(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (Claim, error) {
	return domain.ScanJSON[Claim](tx.QueryRow(ctx, `SELECT `+scopedClaimJSON+` FROM fin_fact_balances c JOIN fin_claims owner ON owner.id=c.id JOIN fin_policies p ON p.id=c.policy_id CROSS JOIN (SELECT $2::uuid actor_binding,$3::uuid actor_user,$4::text actor_role) f WHERE c.id=$1 AND c.department_id=$5`, id, a.BindingID, a.UserID, a.Role, a.DepartmentID))
}
func TeacherDraft(ctx context.Context, s *domain.Store, a core.Actor, in ClaimInput) (Claim, error) {
	return draft(ctx, s, a, in, "", []string{"teacher"})
}
func FinanceDraft(ctx context.Context, s *domain.Store, a core.Actor, in ClaimInput) (Claim, error) {
	return draft(ctx, s, a, in, "", financeRoles)
}
func Expense(ctx context.Context, s *domain.Store, a core.Actor, in ExpenseInput) (Claim, error) {
	if !decimal.MatchString(in.Amount) {
		return Claim{}, domain.Invalid("amount")
	}
	return draft(ctx, s, a, ClaimInput{Kind: "expense", SourceID: in.BudgetID, EvidenceID: in.EvidenceID, Description: in.Description}, in.Amount, readers)
}
func draft(ctx context.Context, s *domain.Store, a core.Actor, in ClaimInput, expense string, roles []string) (Claim, error) {
	return domain.Run(ctx, s, a, roles, func(tx pgx.Tx) (Claim, error) {
		var z Claim
		if !validText(in.Description, 2048) || in.Units != "" && (in.Kind != "lesson" || !unitPattern.MatchString(in.Units)) {
			return z, domain.Invalid("claim")
		}
		if a.Role == "teacher" && in.Kind != "lesson" && in.Kind != "project" && in.Kind != "labor" && in.Kind != "extra" && in.Kind != "fixed" {
			return z, domain.NotFound()
		}
		if in.Kind == "expense" && expense == "" {
			return z, domain.Invalid("kind")
		}
		if in.Kind != "lesson" || in.EvidenceID != "" {
			if err := file(ctx, tx, a, in.EvidenceID); err != nil {
				return z, err
			}
		}
		var id string
		if in.Kind == "lesson" {
			var err error
			id, err = draftLesson(ctx, tx, a, in)
			if err != nil {
				return z, err
			}
			if err = appendRevision(ctx, tx, id, 1, in.Units, in.Description, in.EvidenceID, ""); err != nil {
				return z, err
			}
			if err = domain.Audit(ctx, tx, a, "finance.draft", "claim", id, "", 1); err != nil {
				return z, err
			}
			return claim(ctx, tx, a, id)
		}
		// Other claim kinds retain their existing approved source ceiling.
		err := tx.QueryRow(ctx, `WITH src AS (SELECT * FROM (`+claimableSQL+`) s
 WHERE s.id=$1 AND s.kind=$2 AND s.department_id=$3 AND s.eligible AND (NOT $4 OR s.payee_id=$5)),
 rules AS(SELECT p.*,s.student_id,s.payee_id,s.direction,s.occurred_on,s.basis,count(*) OVER() n,
 1::numeric billable_units
 FROM src s JOIN fin_effective_policies p ON (p.department_id,p.kind,p.category)=(s.department_id,s.kind,s.category)
 AND (s.currency IS NULL OR s.currency=p.currency) AND s.occurred_on>=p.valid_from AND s.occurred_on<p.valid_until)
 INSERT INTO fin_claims(department_id,student_id,payee_id,creator_id,creator_binding_id,kind,category,source_id,policy_id,occurred_on,currency,direction,base_units,unit_rate)
 SELECT department_id,student_id,payee_id,$5,$7,kind,category,$1,id,occurred_on,currency,direction,billable_units,coalesce(nullif($6,'')::numeric,basis)
 FROM rules WHERE n=1 AND billable_units>0 AND (nullif($6,'') IS NULL OR nullif($6,'')::numeric>0 AND nullif($6,'')::numeric<=basis)
 RETURNING id`, in.SourceID, in.Kind, a.DepartmentID, a.Role == "teacher", a.UserID, expense, a.BindingID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return z, policyGate()
		}
		if err != nil {
			return z, check(err)
		}
		if err = appendRevision(ctx, tx, id, 1, in.Units, in.Description, in.EvidenceID, ""); err != nil {
			return z, err
		}
		if err = domain.Audit(ctx, tx, a, "finance.draft", "claim", id, "", 1); err != nil {
			return z, err
		}
		return claim(ctx, tx, a, id)
	})
}
func appendRevision(ctx context.Context, tx pgx.Tx, id string, rev int64, qty, description, evidence, importSubmitter string) error {
	tag, e := tx.Exec(ctx, `INSERT INTO fin_revisions(claim_id,revision,units,amount,description,evidence_id,import_submitter_id)
 SELECT c.id,$2,x.qty,CASE WHEN x.qty=c.base_units AND q.claim_id IS NOT NULL THEN q.amount ELSE fin_amount(c.kind,x.qty,c.unit_rate,p.digits,p.rounding) END,$4,nullif($5,'')::uuid,nullif($6,'')::uuid
 FROM fin_claims c JOIN fin_policies p ON c.policy_id=p.id LEFT JOIN fin_lesson_claim_quotes q ON q.claim_id=c.id
 CROSS JOIN LATERAL(SELECT coalesce(nullif($3,'')::numeric,c.base_units) qty)x
 WHERE c.id=$1 AND x.qty>0 AND x.qty<=c.base_units AND (c.kind='lesson' OR nullif($3,'') IS NULL)`, id, rev, qty, description, evidence, importSubmitter)
	if e != nil {
		return check(e)
	}
	if tag.RowsAffected() != 1 {
		return domain.Invalid("units")
	}
	return nil
}
func SubmitClaim(ctx context.Context, s *domain.Store, a core.Actor, id string, in RevisionInput) (Claim, error) {
	return advance(ctx, s, a, id, in.Revision, nil)
}
func ResubmitClaim(ctx context.Context, s *domain.Store, a core.Actor, id string, in ResubmitInput) (Claim, error) {
	return advance(ctx, s, a, id, in.Revision, &in)
}
func advance(ctx context.Context, s *domain.Store, a core.Actor, id string, rev int64, in *ResubmitInput) (Claim, error) {
	return domain.Run(ctx, s, a, claimRoles, func(tx pgx.Tx) (Claim, error) {
		var z Claim
		var state string
		var current int64
		err := tx.QueryRow(ctx, `SELECT state,revision FROM fin_claims c WHERE id=$1 AND department_id=$2 AND creator_binding_id=$3
 AND NOT EXISTS(SELECT FROM fin_revisions r WHERE (r.claim_id,r.revision)=(c.id,c.revision) AND r.import_submitter_id IS NOT NULL)
 FOR UPDATE`, id, a.DepartmentID, a.BindingID).Scan(&state, &current)
		if err != nil {
			return z, check(err)
		}
		if current != rev || in == nil && state != "draft" || in != nil && state != "rejected" {
			return z, wrongState()
		}
		if in != nil {
			if !validText(in.Description, 2048) || in.Units != "" && !unitPattern.MatchString(in.Units) {
				return z, domain.Invalid("revision")
			}
			if err = file(ctx, tx, a, in.EvidenceID); err != nil {
				return z, err
			}
			rev++
			if err = appendRevision(ctx, tx, id, rev, in.Units, in.Description, in.EvidenceID, ""); err != nil {
				return z, err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE fin_claims SET state='pending',revision=$2 WHERE id=$1`, id, rev); err != nil {
			return z, err
		}
		if err = domain.Audit(ctx, tx, a, "finance.submit", "claim", id, "", rev); err != nil {
			return z, err
		}
		return claim(ctx, tx, a, id)
	})
}
func ReviewClaim(ctx context.Context, s *domain.Store, a core.Actor, id string, in ReviewInput) (Claim, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (Claim, error) {
		var z Claim
		var st, owner, payee, submitter string
		var rev int64
		e := tx.QueryRow(ctx, `SELECT c.state,c.revision,c.creator_id,c.payee_id,coalesce(r.import_submitter_id::text,'')
 FROM fin_claims c JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision)
 WHERE c.id=$1 AND c.department_id=$2 FOR UPDATE OF c`, id, a.DepartmentID).Scan(&st, &rev, &owner, &payee, &submitter)
		if e != nil {
			return z, check(e)
		}
		if st != "pending" || rev != in.Revision {
			return z, wrongState()
		}
		if owner == a.UserID || payee == a.UserID || submitter == a.UserID {
			return z, core.Fail(403, "self_review", "An independent finance reviewer is required")
		}
		next := "rejected"
		switch in.Decision {
		case "reject":
			if !validText(in.Reason, 2048) || in.Amount != "" || in.EvidenceID != "" {
				return z, domain.Invalid("reason")
			}
		case "verify":
			next = "verified"
			if !decimal.MatchString(in.Amount) {
				return z, domain.Invalid("amount")
			}
			if e = file(ctx, tx, a, in.EvidenceID); e != nil {
				return z, e
			}
			if submitter != "" {
				// Policies and submitted evidence are immutable. Account disabling
				// can still invalidate the payee between submission and review.
				if e = tx.QueryRow(ctx, `SELECT u.id FROM users u WHERE u.id=$1 AND u.disabled_at IS NULL FOR SHARE`, payee).Scan(&payee); errors.Is(e, pgx.ErrNoRows) {
					return z, policyGate()
				} else if e != nil {
					return z, e
				}
			}
			var matches bool
			e = tx.QueryRow(ctx, `SELECT r.amount=CASE WHEN r.units=c.base_units AND q.claim_id IS NOT NULL THEN q.amount ELSE fin_amount(c.kind,r.units,c.unit_rate,p.digits,p.rounding) END AND r.amount=$2::numeric AND r.units<=c.base_units FROM fin_claims c JOIN fin_revisions r ON (r.claim_id,r.revision)=(c.id,c.revision) JOIN fin_policies p ON p.id=c.policy_id LEFT JOIN fin_lesson_claim_quotes q ON q.claim_id=c.id WHERE c.id=$1`, id, in.Amount).Scan(&matches)
			if e != nil {
				return z, e
			}
			if !matches {
				return z, domain.Conflict("amount_mismatch", "Amount differs from the approved calculation")
			}
		default:
			return z, domain.Invalid("decision")
		}
		_, e = tx.Exec(ctx, `INSERT INTO fin_reviews(claim_id,revision,decision,reason,reviewer_id,evidence_id) VALUES($1,$2,$3,$4,$5,nullif($6,'')::uuid)`, id, rev, in.Decision, in.Reason, a.UserID, in.EvidenceID)
		if e != nil {
			return z, check(e)
		}
		if _, e = tx.Exec(ctx, `UPDATE fin_claims SET state=$2 WHERE id=$1`, id, next); e != nil {
			return z, e
		}
		if e = domain.Audit(ctx, tx, a, "finance."+in.Decision, "claim", id, in.Reason, rev); e != nil {
			return z, e
		}
		return claim(ctx, tx, a, id)
	})
}
