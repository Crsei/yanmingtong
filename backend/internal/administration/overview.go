package administration

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/identity"
)

type Overview struct {
	Department  string `json:"department"`
	Departments []struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"departments"`
	Employees      int64 `json:"employees"`
	Leads          int64 `json:"leads"`
	Students       int64 `json:"students"`
	Contracts      int64 `json:"contracts"`
	Deliveries     int64 `json:"deliveries"`
	OpenIssues     int64 `json:"openIssues"`
	AcademicPolicy bool  `json:"academicPolicy"`
	Balances       []struct {
		Currency    string `json:"currency"`
		Receivable  string `json:"receivable"`
		Received    string `json:"received"`
		Outstanding string `json:"outstanding"`
	} `json:"balances"`
}

// Resolve exactly one scope in the same snapshot as the totals. Never grant a
// business role in that department, infer policy defaults or aggregate currencies.
const overviewQuery = `SELECT d.id::text, d.code,
	(SELECT json_agg(json_build_object('code',code,'name',name) ORDER BY code) FROM departments),
	(SELECT count(DISTINCT user_id) FROM edu_active_bindings WHERE department_id=d.id AND role NOT IN ('student','guest')),
	(SELECT count(*) FROM acq_leads WHERE department_id=d.id),
	(SELECT count(*) FROM acq_students WHERE department_id=d.id),
	f.contracts,
	(SELECT count(*) FROM edu_services s JOIN edu_plans p ON p.lead_id=s.lead_id WHERE p.department_id=d.id),
	(SELECT count(*) FROM edu_tickets t JOIN acq_students a ON a.id=t.student_id WHERE a.department_id=d.id AND t.closed_at IS NULL),
	EXISTS (SELECT FROM edu_policies WHERE department_id=d.id), f.balances
FROM departments d CROSS JOIN LATERAL (
	SELECT coalesce(sum(n),0)::bigint contracts, coalesce(json_agg(json_build_object(
		'currency',currency,'receivable',receivable::text,'received',received::text,'outstanding',outstanding::text
	) ORDER BY currency),'[]') balances FROM (
		SELECT currency,count(*) n,sum(receivable) receivable,sum(received) received,sum(outstanding) outstanding
		FROM fin_contract_balances WHERE department_id=d.id GROUP BY currency
	) amount
) f WHERE ($1='' AND d.id=$2) OR d.code=$1`

func (s *Service) Overview(ctx context.Context, session identity.Session, department string) (Overview, error) {
	var v Overview
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.authorizeCommand(ctx, tx, session); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, overviewQuery, department, session.Actor.DepartmentID).Scan(
			&id, &v.Department, &v.Departments, &v.Employees, &v.Leads, &v.Students, &v.Contracts,
			&v.Deliveries, &v.OpenIssues, &v.AcademicPolicy, &v.Balances)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NotFound()
		}
		if err != nil {
			return err
		}
		return core.Audit(ctx, tx, session.Actor, "system.overview", "department", id, "查看部门概览："+v.Department, 1)
	})
	if err != nil {
		return Overview{}, err
	}
	return v, nil
}
