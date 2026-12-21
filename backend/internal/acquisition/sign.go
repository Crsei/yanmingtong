package acquisition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
)

type signingLead struct {
	name, nickname, currency, status, referralID string
	version                                      int64
}

// Sign binds one permanent result to both the lead and the actor's request key.
// The lead lock also serializes plan edits, referral changes and ordinary follow-ups.
func (s *Service) Sign(ctx context.Context, a core.Actor, id string, input SignInput, key string) (SignResult, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (SignResult, error) {
		if !validID(id) {
			return SignResult{}, invalid("leadId")
		}
		if len(key) > 128 || strings.TrimSpace(key) == "" || strings.ContainsRune(key, 0) || !utf8.ValidString(key) {
			return SignResult{}, invalid("Idempotency-Key")
		}
		var l signingLead
		err := tx.QueryRow(ctx, `SELECT l.customer_name,l.nickname,l.currency,l.status,l.version,COALESCE(l.referral_id::text,'')
			FROM acq_leads l
			WHERE l.id=$1 AND l.department_id=$2 AND l.sales_id=$3 FOR UPDATE OF l`, id, a.DepartmentID, a.UserID).
			Scan(&l.name, &l.nickname, &l.currency, &l.status, &l.version, &l.referralID)
		if errors.Is(err, pgx.ErrNoRows) {
			return SignResult{}, notFound()
		}
		if err != nil {
			return SignResult{}, err
		}

		// Read in a new statement after acquiring the lock, so even a caller
		// which waited for the first submit sees its committed result.
		intent, err := json.Marshal(struct {
			LeadID string
			Input  SignInput
		}{strings.ToLower(id), input})
		if err != nil {
			return SignResult{}, err
		}
		digest := sha256.Sum256(intent)
		var result SignResult
		var previous []byte
		err = tx.QueryRow(ctx, `SELECT request_digest,id::text,student_id::text,signed_version FROM acq_contracts
			WHERE sales_id=$1 AND binding_id=$2 AND idempotency_key=$3`, a.UserID, a.BindingID, key).
			Scan(&previous, &result.ContractID, &result.StudentID, &result.Version)
		if err == nil {
			if !bytes.Equal(previous, digest[:]) {
				return SignResult{}, signKeyConflict()
			}
			return result, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return SignResult{}, err
		}
		if l.status == "已签单" {
			return SignResult{}, conflict("already_signed", "该线索已有签约记录")
		}
		if err := validateSigning(input); err != nil {
			return SignResult{}, err
		}
		if l.version != input.ExpectedVersion {
			return SignResult{}, conflict("version_conflict", "线索版本已变更")
		}
		if l.currency != input.Currency {
			return SignResult{}, invalid("currency")
		}
		// Draft assignments may have outlived their grants. Recheck only for
		// a new signing, never when returning a previously committed result.
		var teacher, advisor string
		err = tx.QueryRow(ctx, `SELECT COALESCE(l.teacher_id::text,''),COALESCE(p.advisor_id::text,'')
			FROM acq_leads l JOIN acq_plans p ON p.lead_id=l.id WHERE l.id=$1`, id).Scan(&teacher, &advisor)
		if err != nil {
			return SignResult{}, err
		}
		if err := requireLeadStaff(ctx, tx, a.DepartmentID, teacher, "teacher"); err != nil {
			return SignResult{}, err
		}
		if err := requireLeadStaff(ctx, tx, a.DepartmentID, advisor, "advisor"); err != nil {
			return SignResult{}, err
		}
		if err := s.files.RequireContractOriginal(ctx, tx, a, id, input.OriginalFileID); err != nil {
			return SignResult{}, err
		}

		if input.StudentChoice == "new" {
			err = tx.QueryRow(ctx, `INSERT INTO acq_students(department_id,sales_id,customer_name,nickname) VALUES ($1,$2,$3,$4) RETURNING id::text`, a.DepartmentID, a.UserID, l.name, l.nickname).Scan(&result.StudentID)
		} else {
			// Names are candidate hints, not identity or authority. A sales user
			// explicitly confirms a stable ID and records why it is the right one.
			err = tx.QueryRow(ctx, `SELECT id::text FROM acq_students WHERE id=$1 AND department_id=$2 AND sales_id=$3
				AND (sales_binding_id IS NULL OR sales_binding_id=$4) FOR KEY SHARE`, input.StudentID, a.DepartmentID, a.UserID, a.BindingID).Scan(&result.StudentID)
			if errors.Is(err, pgx.ErrNoRows) {
				return SignResult{}, notFound()
			}
		}
		if err != nil {
			return SignResult{}, err
		}
		result.Version = l.version + 1
		err = tx.QueryRow(ctx, `INSERT INTO acq_contracts(lead_id,department_id,sales_id,student_id,student_choice,match_reason,original_file_id,amount,currency,signed_on,signed_version,binding_id,idempotency_key,request_digest)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::numeric,$9,$10::date,$11,$12,$13,$14)
			ON CONFLICT (sales_id,binding_id,idempotency_key) DO NOTHING RETURNING id::text`,
			id, a.DepartmentID, a.UserID, result.StudentID, input.StudentChoice, input.MatchReason, input.OriginalFileID, input.Amount, input.Currency, input.SignedOn, result.Version, a.BindingID, key, digest[:]).Scan(&result.ContractID)
		if errors.Is(err, pgx.ErrNoRows) {
			return SignResult{}, signKeyConflict()
		} // concurrent key use on a different lead
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "acq_contracts_original_file_id_key" {
			return SignResult{}, conflict("original_in_use", "原件已关联合同")
		}
		if err != nil {
			return SignResult{}, err
		}
		origin, bloggerID := "sales", ""
		if l.referralID != "" {
			err := tx.QueryRow(ctx, `SELECT blogger_id::text FROM acq_referrals WHERE id=$1 AND department_id=$2`, l.referralID, a.DepartmentID).Scan(&bloggerID)
			if err != nil {
				return SignResult{}, err
			}
			origin = "blogger"
		}
		err = s.applyFees(ctx, tx, feeFact{ContractID: result.ContractID, StudentID: result.StudentID, DepartmentID: a.DepartmentID, SalesID: a.UserID, BloggerID: bloggerID, Origin: origin, Currency: input.Currency, Amount: input.Amount, SignedOn: input.SignedOn})
		if err != nil {
			return SignResult{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE acq_leads SET status='已签单',version=$2 WHERE id=$1`, id, result.Version); err != nil {
			return SignResult{}, err
		}
		if err := recordLeadFollow(ctx, tx, a, id, "已签单", "合同已签署", result.Version); err != nil {
			return SignResult{}, err
		}
		if err := core.Audit(ctx, tx, a, "lead.sign", "lead", id, "合同已签署", result.Version); err != nil {
			return SignResult{}, err
		}
		if input.StudentChoice == "new" {
			if err := core.Audit(ctx, tx, a, "student.create", "student", result.StudentID, input.MatchReason, 1); err != nil {
				return SignResult{}, err
			}
		}
		if err := core.Audit(ctx, tx, a, "contract.create", "contract", result.ContractID, input.MatchReason, 1); err != nil {
			return SignResult{}, err
		}
		if err := s.createIntakes(ctx, tx, a, result.ContractID); err != nil {
			return SignResult{}, err
		}
		return result, nil
	})
}

func signKeyConflict() error {
	return conflict("idempotency_conflict", "该幂等键已用于不同的签约请求")
}

func validateSigning(input SignInput) error {
	switch {
	case input.ExpectedVersion < 1:
		return invalid("expectedVersion")
	case input.StudentChoice != "existing" && input.StudentChoice != "new":
		return invalid("studentChoice")
	case input.StudentChoice == "existing" && !validID(input.StudentID), input.StudentChoice == "new" && input.StudentID != "":
		return invalid("studentId")
	case !textOK(input.MatchReason, 2048):
		return invalid("matchReason")
	case !validID(input.OriginalFileID):
		return invalid("originalFileId")
	case !validMoney(input.Amount) || strings.Trim(input.Amount, "0.") == "":
		return invalid("amount")
	case !validCurrency(input.Currency):
		return invalid("currency")
	case !validDate(input.SignedOn):
		return invalid("signedOn")
	}
	return nil
}
