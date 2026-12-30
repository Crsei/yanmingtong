package acquisition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/inbox"
)

func (s *Service) createIntakes(ctx context.Context, tx pgx.Tx, a core.Actor, contractID string) error {
	var finance, academic string
	err := tx.QueryRow(ctx, `WITH f AS (INSERT INTO acq_finance_intakes(contract_id,department_id) VALUES ($1,$2) RETURNING id),
		e AS (INSERT INTO acq_academic_intakes(contract_id,department_id) VALUES ($1,$2) RETURNING id)
		SELECT f.id::text,e.id::text FROM f CROSS JOIN e`, contractID, a.DepartmentID).Scan(&finance, &academic)
	if err != nil {
		return err
	}
	if err := core.Audit(ctx, tx, a, "finance.intake.create", "finance_intake", finance, "签约收款交接", 1); err != nil {
		return err
	}
	if err := core.Audit(ctx, tx, a, "academic.intake.create", "academic_intake", academic, "签约教务交接", 1); err != nil {
		return err
	}

	// Keep each insert and its recipient buffer bounded even for a large department.
	// Event keys distinguish active bindings, including two for the same user.
	const batchSize = 128
	cursor := "00000000-0000-0000-0000-000000000000"
	for {
		rows, err := tx.Query(ctx, `SELECT b.user_id::text,b.id::text,b.role FROM role_bindings b JOIN users u ON u.id=b.user_id
			WHERE b.department_id=$1 AND b.id>$2 AND (b.role='finance' OR (b.role='academic' AND EXISTS(
   SELECT FROM acq_contracts c JOIN edu_plans p USING(lead_id) WHERE c.id=$4 AND edu_major_access(b.id,b.department_id,p.major_id)))) AND u.disabled_at IS NULL
			AND b.valid_from <= statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until > statement_timestamp())
			ORDER BY b.id LIMIT $3 FOR SHARE OF b,u`, a.DepartmentID, cursor, batchSize, contractID)
		if err != nil {
			return err
		}
		jobs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (inbox.ScopedDelivery, error) {
			var job inbox.ScopedDelivery
			var role string
			if err := r.Scan(&job.RecipientID, &job.BindingID, &role); err != nil {
				return job, err
			}
			if role == "academic" {
				job.Kind, job.ResourceID = "academic.intake", academic
			} else {
				job.Kind, job.ResourceID = "finance.intake", finance
			}
			job.EventKey = job.Kind + ":" + job.ResourceID + ":" + job.BindingID
			return job, nil
		})
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			return nil
		}
		if err := s.jobs.EnqueueScopedMany(ctx, tx, jobs); err != nil {
			return err
		}
		if len(jobs) < batchSize {
			return nil
		}
		cursor = jobs[len(jobs)-1].BindingID
	}
}

// Both selectors apply authorization and pagination to the intake itself, before
// fetching deliveries. The SELECT columns are always specific to the role.
type intakeScope struct {
	departmentID string
	id           string
	cursor       string
	limit        int
}

func (q intakeScope) query(ctx context.Context, tx pgx.Tx, projection string) (pgx.Rows, error) {
	if q.id != "" {
		return tx.Query(ctx, projection+` WHERE i.department_id=$1 AND i.id=$2`, q.departmentID, q.id)
	}
	return tx.Query(ctx, projection+` WHERE i.department_id=$1 AND i.id>$2 ORDER BY i.id LIMIT $3`, q.departmentID, q.cursor, q.limit)
}

type intakeReader[T any] func(context.Context, pgx.Tx, intakeScope) ([]T, error)

func intakeList[T any](ctx context.Context, s *Service, a core.Actor, role string, q PageQuery, fetch intakeReader[T], id func(T) string) (Page[T], error) {
	return withActor(ctx, s, a, role, func(tx pgx.Tx) (Page[T], error) {
		cursor, limit, err := pageBounds(q)
		if err != nil {
			return Page[T]{}, err
		}
		items, err := fetch(ctx, tx, intakeScope{departmentID: a.DepartmentID, cursor: cursor, limit: limit + 1})
		if err != nil {
			return Page[T]{}, err
		}
		return finishPage(items, limit, id), nil
	})
}
func intakeDetail[T any](ctx context.Context, s *Service, a core.Actor, role, id string, fetch intakeReader[T]) (T, error) {
	return withActor(ctx, s, a, role, func(tx pgx.Tx) (T, error) {
		var zero T
		if !validID(id) {
			return zero, invalid("id")
		}
		items, err := fetch(ctx, tx, intakeScope{departmentID: a.DepartmentID, id: id})
		if err != nil {
			return zero, err
		}
		if len(items) == 0 {
			return zero, notFound()
		}
		return items[0], nil
	})
}

func (s *Service) AcademicIntakes(ctx context.Context, a core.Actor, q PageQuery) (Page[AcademicIntake], error) {
	return intakeList(ctx, s, a, "academic", q, readAcademicIntakes, func(v AcademicIntake) string { return v.ID })
}
func (s *Service) AcademicIntake(ctx context.Context, a core.Actor, id string) (AcademicIntake, error) {
	return intakeDetail(ctx, s, a, "academic", id, readAcademicIntakes)
}
func (s *Service) FinanceIntakes(ctx context.Context, a core.Actor, q PageQuery) (Page[FinanceIntake], error) {
	return intakeList(ctx, s, a, "finance", q, readFinanceIntakes, func(v FinanceIntake) string { return v.ID })
}
func (s *Service) FinanceIntake(ctx context.Context, a core.Actor, id string) (FinanceIntake, error) {
	return intakeDetail(ctx, s, a, "finance", id, func(ctx context.Context, tx pgx.Tx, q intakeScope) ([]FinanceIntake, error) {
		items, err := readFinanceIntakes(ctx, tx, q)
		if err == nil && len(items) == 1 {
			err = tx.QueryRow(ctx, `SELECT r.snapshot FROM acq_contracts c LEFT JOIN acq_signed_templates r USING(lead_id) WHERE c.id=$1 AND c.department_id=$2`, items[0].ContractID, a.DepartmentID).Scan(&items[0].Template)
		}
		return items, err
	})
}

func readAcademicIntakes(ctx context.Context, tx pgx.Tx, q intakeScope) ([]AcademicIntake, error) {
	rows, err := q.query(ctx, tx, `SELECT i.id::text,s.id::text,s.customer_name,coalesce(c.lead_id,p.lead_id)::text,
		coalesce(l.responsible_id::text,s.sales_id::text,''),coalesce(l.teacher_id::text,''),i.direct_student_id IS NOT NULL,
    coalesce('YMT-'||l.customer_number,s.student_code),coalesce(seller.display_name,''),coalesce(l.project,''),coalesce(l.school_major,''),coalesce(l.phone,''),s.nickname,coalesce(l.follow_note,'')
		FROM acq_academic_intakes i LEFT JOIN acq_contracts c ON c.id=i.contract_id
		LEFT JOIN acq_leads l ON l.id=c.lead_id
		LEFT JOIN acq_plans p ON p.direct_student_id=i.direct_student_id AND p.department_id=i.department_id
		JOIN acq_students s ON s.id=coalesce(c.student_id,i.direct_student_id) AND s.department_id=i.department_id
  JOIN edu_visible_plans visible ON visible.lead_id=coalesce(c.lead_id,p.lead_id)
  LEFT JOIN users seller ON seller.id=coalesce(l.responsible_id,s.sales_id)`)
	if err != nil {
		return nil, err
	}
	var leadIDs []string
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AcademicIntake, error) {
		var item AcademicIntake
		var leadID string
		err := r.Scan(&item.ID, &item.StudentID, &item.CustomerName, &leadID, &item.AssignedStaff.SalesID, &item.AssignedStaff.TeacherID, &item.Direct, &item.CustomerNumber, &item.SalesName, &item.Project, &item.SchoolMajor, &item.Phone, &item.Nickname, &item.Note)
		leadIDs = append(leadIDs, leadID)
		return item, err
	})
	if err != nil || len(items) == 0 {
		return items, err
	}
	plans, err := readPlans(ctx, tx, leadIDs)
	if err != nil {
		return nil, err
	}
	for i, leadID := range leadIDs {
		plan, ok := plans[leadID]
		if !ok {
			return nil, errors.New("academic intake is missing its service plan")
		}
		items[i].ServiceProfile, items[i].DeliveryItems = plan.ServiceProfile, plan.DeliveryItems
		items[i].AssignedStaff.AdvisorID = plan.ServiceProfile.AdvisorID
	}
	return items, nil
}

func readFinanceIntakes(ctx context.Context, tx pgx.Tx, q intakeScope) ([]FinanceIntake, error) {
	rows, err := q.query(ctx, tx, `SELECT i.id::text,c.id::text,c.student_id::text,l.customer_name,l.nickname,l.source,l.project,l.school_major,
		l.sales_id::text,COALESCE(l.teacher_id::text,''),trim_scale(c.amount)::text,c.currency,c.original_file_id::text,to_char(c.signed_on,'YYYY-MM-DD'),i.receipt_status,coalesce(h.contract_number,''),`+collectionFields+`
		FROM acq_finance_intakes i JOIN acq_contracts c ON c.id=i.contract_id JOIN acq_leads l ON l.id=c.lead_id
		LEFT JOIN acq_contract_imports h ON h.contract_id=c.id LEFT JOIN acq_collections pay ON pay.lead_id=l.id AND pay.submitted_at IS NOT NULL LEFT JOIN private_files proof ON proof.id=pay.evidence_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FinanceIntake, error) {
		var v FinanceIntake
		err := r.Scan(&v.ID, &v.ContractID, &v.StudentID, &v.CustomerName, &v.Nickname, &v.Source, &v.Project, &v.SchoolMajor, &v.SalesID, &v.TeacherID, &v.Amount, &v.Currency, &v.OriginalFileRef, &v.SignedOn, &v.ReceiptStatus, &v.ContractNumber, &v.Collection, &v.SubmittedAt, &v.EvidenceName)
		return v, err
	})
}
