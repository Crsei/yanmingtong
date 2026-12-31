package acquisition

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type SalesChoices struct {
	Templates []DeliveryTemplate `json:"templates"`
	Sales     []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"sales"`
	Majors []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Head string `json:"head"`
	} `json:"majors"`
}

func (s *Service) Choices(ctx context.Context, a core.Actor) (SalesChoices, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (SalesChoices, error) {
		var options SalesChoices
		err := tx.QueryRow(ctx, `SELECT
    coalesce((SELECT jsonb_agg(jsonb_build_object('id',u.id,'name',u.display_name) ORDER BY u.display_name,u.id)
     FROM users u WHERE EXISTS(SELECT FROM edu_active_bindings b WHERE b.role='sales' AND b.department_id=$1 AND b.user_id=u.id)),'[]'),
    coalesce((SELECT jsonb_agg(jsonb_build_object('id',h.major_id,'name',h.track,'head',u.display_name) ORDER BY h.track)
     FROM edu_major_heads h JOIN edu_active_bindings b ON b.id=h.binding_id JOIN users u ON u.id=b.user_id
     WHERE h.department_id=$1 AND b.role='academic' AND b.department_id=$1),'[]')`, a.DepartmentID).Scan(&options.Sales, &options.Majors)
		if err == nil {
			options.Templates, err = Templates(ctx, tx, a.DepartmentID)
		}
		return options, err
	})
}

func lockCustomer(ctx context.Context, tx pgx.Tx, a core.Actor, id string, version int64) (Lead, error) {
	if !validID(id) || version < 1 {
		return Lead{}, invalid("expectedVersion")
	}
	var current int64
	err := tx.QueryRow(ctx, `SELECT version FROM acq_leads l WHERE l.id=$3 AND (
    (l.department_id=$1 AND (l.sales_id=$2 OR l.responsible_id=$2)
      AND NOT EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id WHERE c.lead_id=l.id))
    OR EXISTS(SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id
      WHERE c.lead_id=l.id AND c.sales_id=$2 AND c.binding_id=$4))
  FOR UPDATE`, a.DepartmentID, a.UserID, id, a.BindingID).Scan(&current)
	if err != nil {
		return Lead{}, leadScopedError(err)
	}
	if current != version {
		return Lead{}, conflict("version_conflict", "客户资料已更新，请重新读取")
	}
	return ownedLead(ctx, tx, a, id)
}

func (s *Service) UpdateLead(ctx context.Context, a core.Actor, id string, in LeadEdit) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) {
		old, err := lockCustomer(ctx, tx, a, id, in.ExpectedVersion)
		if err != nil {
			return Lead{}, err
		}
		p := in.Profile
		if err = validateLead(p); err != nil {
			return Lead{}, err
		}
		if p.ReferralID != "" || p.MatchReason != "" || p.Currency != old.Currency || p.TeacherID != old.TeacherID {
			return Lead{}, invalid("profile")
		}
		if p.ResponsibleID == "" {
			p.ResponsibleID = old.ResponsibleID
		}
		// Imported records follow the original signing grant. Editing their
		// contact fields must not transfer access or change historical attribution.
		if old.BusinessDepartment != "" && p.ResponsibleID != old.ResponsibleID {
			return Lead{}, invalid("responsibleId")
		}
		if p.ResponsibleID != old.ResponsibleID {
			if err = requireLeadStaff(ctx, tx, a.DepartmentID, p.ResponsibleID, "sales"); err != nil {
				return Lead{}, err
			}
		}
		status, stage := old.Status, old.FollowStatus
		if in.FollowStatus != "" {
			if p.InitialStatus != "" || !(validFollowStatus(in.FollowStatus) || (old.Signed && in.FollowStatus == "已签单")) {
				return Lead{}, invalid("followStatus")
			}
			stage = in.FollowStatus
		} else if p.InitialStatus != "" {
			if old.Signed {
				return Lead{}, conflict("lead_signed", "已签单客户不能退回未签单阶段")
			}
			stage = p.InitialStatus
		}
		// After signing, the latest follow-up carries the editable stage.
		// The signed lead itself must stay closed to signing and plan writes.
		if !old.Signed {
			status = stage
		}
		// Transfer open leads. Once signed, preserve the signer's immutable
		// contract and commissions and change only ongoing customer responsibility.
		_, err = tx.Exec(ctx, `UPDATE acq_leads SET customer_name=$2,nickname=$3,business_date=$4::text::date,
  source=$5,project=$6,school_major=$7,quoted_amount=nullif($8,'')::numeric,phone=$9,follow_note=$10,
  responsible_id=$11,sales_id=CASE WHEN status='已签单' THEN sales_id ELSE $11 END,
  status=$12,updated_at=now(),updated_by=$13,version=version+1 WHERE id=$1`, id, p.CustomerName, p.Nickname, p.Date,
			p.Source, p.Project, p.SchoolMajor, p.QuotedAmount, p.Phone, p.Note, p.ResponsibleID, status, a.UserID)
		if err != nil {
			return Lead{}, err
		}
		if old.Signed && (old.CustomerName != p.CustomerName || old.Nickname != p.Nickname) {
			_, err = tx.Exec(ctx, `UPDATE acq_students s SET customer_name=$2,nickname=$3 FROM acq_contracts c
    WHERE c.lead_id=$1 AND c.student_id=s.id AND c.student_choice='new'`, id, p.CustomerName, p.Nickname)
			if err != nil {
				return Lead{}, err
			}
		}
		note := p.Note
		if note == "" {
			note = "更新客户资料"
		}
		if err = recordLeadFollow(ctx, tx, a, id, stage, note, old.Version+1); err != nil {
			return Lead{}, err
		}
		if err = core.Audit(ctx, tx, a, "lead.update", "lead", id, "更新客户资料与跟进阶段，负责人 "+p.ResponsibleID, old.Version+1); err != nil {
			return Lead{}, err
		}
		if old.Signed {
			return ownedLead(ctx, tx, a, id)
		}
		return savedCustomer(ctx, tx, a, id)
	})
}

// Return only the just-written row, including when this command transferred it.
func savedCustomer(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (Lead, error) {
	l, err := scanSalesLead(tx.QueryRow(ctx, salesLeadProjection+` AND l.id=$1 AND l.department_id=$2 AND a.role='sales' AND a.user_id=l.sales_id LIMIT 1`, id, a.DepartmentID))
	return l, leadScopedError(err)
}
