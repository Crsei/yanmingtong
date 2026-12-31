package acquisition

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/inbox"
)

type Installment struct {
	Time     string `json:"time"`
	Amount   string `json:"amount"`
	Received bool   `json:"received"`
}
type Collection struct {
	EvidenceID   string        `json:"evidenceId"`
	AccountType  string        `json:"accountType"`
	Company      string        `json:"company"`
	PrivateNote  string        `json:"privateNote,omitempty"`
	Installments []Installment `json:"installments"`
}
type CollectionView struct {
	Collection   *Collection `json:"collection,omitempty"`
	SubmittedAt  *time.Time  `json:"submittedAt,omitempty"`
	EvidenceName string      `json:"evidenceName,omitempty"`
}
type CollectionEdit struct {
	ExpectedVersion int64      `json:"expectedVersion"`
	Collection      Collection `json:"collection"`
	Submit          bool       `json:"submit"`
}

// Sales declarations are independent of the finance ledger. Only submissions
// are visible to finance and a new edit clears the previous submission.
const collectionFields = `CASE WHEN pay.lead_id IS NOT NULL THEN jsonb_build_object(
 'evidenceId',pay.evidence_id,'accountType',pay.account_type,'company',pay.company,
 'privateNote',pay.private_note,'installments',pay.installments) END,pay.submitted_at,coalesce(proof.filename,'')`

func checkCollection(in Collection, amount string) error {
	if !validID(in.EvidenceID) || !textOK(in.Company, 128) || !optionalLeadText(in.PrivateNote, 2048) ||
		in.AccountType != "公户" && in.AccountType != "私户" || in.AccountType == "私户" && !textOK(in.PrivateNote, 2048) ||
		len(in.Installments) < 1 || len(in.Installments) > 100 {
		return invalid("collection")
	}
	total := new(big.Rat)
	for _, row := range in.Installments {
		if t, err := time.Parse("2006-01-02T15:04", row.Time); err != nil || t.Year() < 1 || !validMoney(row.Amount) {
			return invalid("installments")
		}
		n, ok := new(big.Rat).SetString(row.Amount)
		if !ok || n.Sign() <= 0 {
			return invalid("amount")
		}
		total.Add(total, n)
	}
	expected, ok := new(big.Rat).SetString(amount)
	if !ok || total.Cmp(expected) != 0 {
		return core.Fail(422, "invalid_input", "各笔已收和待收金额之和必须等于合同总额")
	}
	return nil
}
func writeCollection(ctx context.Context, tx pgx.Tx, dept, id, amount string, in Collection, submit bool) error {
	if err := checkCollection(in, amount); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO acq_collections(lead_id,department_id,evidence_id,account_type,company,private_note,installments,submitted_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN $8 THEN now() END)
 ON CONFLICT(lead_id) DO UPDATE SET evidence_id=excluded.evidence_id,account_type=excluded.account_type,company=excluded.company,private_note=excluded.private_note,
 installments=excluded.installments,submitted_at=excluded.submitted_at`, id, dept, in.EvidenceID, in.AccountType, in.Company, in.PrivateNote, in.Installments, submit)
	return err
}

func (s *Service) SaveCollection(ctx context.Context, a core.Actor, id string, in CollectionEdit) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) {
		l, err := lockCustomer(ctx, tx, a, id, in.ExpectedVersion)
		if err != nil {
			return Lead{}, err
		}
		if l.BusinessDepartment != "" {
			return Lead{}, notFound()
		}
		if !l.Signed {
			return Lead{}, invalid("collection")
		}
		if l.Collection == nil || l.Collection.EvidenceID != in.Collection.EvidenceID {
			if err = s.files.RequireSalesReceipt(ctx, tx, a, id, in.Collection.EvidenceID); err != nil {
				return Lead{}, err
			}
		}
		if err = writeCollection(ctx, tx, a.DepartmentID, id, l.ContractAmount, in.Collection, in.Submit); err != nil {
			return Lead{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE acq_leads SET version=version+1,updated_at=now(),updated_by=$2 WHERE id=$1`, id, a.UserID); err != nil {
			return Lead{}, err
		}
		action := "collection.save"
		if in.Submit {
			action = "collection.submit"
			rows, err := tx.Query(ctx, `SELECT b.user_id::text,b.id::text,i.id::text FROM edu_active_bindings b JOIN acq_finance_intakes i USING(department_id)
     WHERE b.department_id=$1 AND b.role='finance' AND i.contract_id=$2`, a.DepartmentID, l.ContractID)
			if err != nil {
				return Lead{}, err
			}
			jobs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (inbox.ScopedDelivery, error) {
				var j inbox.ScopedDelivery
				err := r.Scan(&j.RecipientID, &j.BindingID, &j.ResourceID)
				j.Kind = "finance.intake"
				j.EventKey = fmt.Sprintf("collection:%s:%d:%s", id, l.Version+1, j.BindingID)
				return j, err
			})
			if err != nil {
				return Lead{}, err
			}
			if len(jobs) > 0 {
				if err = s.jobs.EnqueueScopedMany(ctx, tx, jobs); err != nil {
					return Lead{}, err
				}
			}
		}
		if err = core.Audit(ctx, tx, a, action, "lead", id, "销售填报合同收款", l.Version+1); err != nil {
			return Lead{}, err
		}
		return ownedLead(ctx, tx, a, id)
	})
}
