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
		Code           string `json:"code"`
		Name           string `json:"name"`
		Employees      int64  `json:"employees"`
		Students       int64  `json:"students"`
		AcademicPolicy bool   `json:"academicPolicy"`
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

// Count staff once per scope, not once per binding or by adding department
// totals. Student records belong to one department and do not need a login.
const overviewQuery = `WITH staff AS (
	SELECT department_id,count(DISTINCT user_id) AS employees FROM system_workspace_targets
	WHERE role NOT IN ('student','guest') AND ($2='' OR department_id=nullif($2,'')::uuid)
	GROUP BY GROUPING SETS ((department_id),())
), units AS (
	SELECT d.id,d.code,d.name,coalesce(e.employees,0) AS employees,coalesce(s.students,0) AS students,
		EXISTS (SELECT FROM edu_policies p WHERE p.department_id=d.id) AS policy
	FROM departments d LEFT JOIN staff e ON e.department_id=d.id
	LEFT JOIN (SELECT department_id,count(*) AS students FROM acq_students
		WHERE $2='' OR department_id=nullif($2,'')::uuid GROUP BY department_id) s ON s.department_id=d.id
	WHERE $2='' OR d.id=nullif($2,'')::uuid
), scope AS (
	SELECT id,code,employees,students,policy FROM units WHERE code=$1
	UNION ALL
	SELECT NULL,'',(SELECT employees FROM staff WHERE department_id IS NULL),sum(students)::bigint,bool_and(policy)
	FROM units HAVING $1=''
)
SELECT coalesce(d.id::text,''),d.code,
	(SELECT json_agg(json_build_object('code',code,'name',name,'employees',employees,'students',students,
		'academicPolicy',policy) ORDER BY code) FROM units),
	d.employees,d.students,d.policy,
	(SELECT count(*) FROM acq_leads WHERE d.id IS NULL OR department_id=d.id),
	(SELECT count(*) FROM edu_services s JOIN edu_plans p ON p.lead_id=s.lead_id WHERE d.id IS NULL OR p.department_id=d.id),
	(SELECT count(*) FROM edu_tickets t JOIN acq_students a ON a.id=t.student_id WHERE t.closed_at IS NULL AND (d.id IS NULL OR a.department_id=d.id)),
	f.contracts,f.balances
FROM scope d CROSS JOIN LATERAL (
	SELECT coalesce(sum(n),0)::bigint contracts, coalesce(json_agg(json_build_object(
		'currency',currency,'receivable',receivable::text,'received',received::text,'outstanding',outstanding::text
	) ORDER BY currency),'[]') balances FROM (
		SELECT currency,count(*) n,sum(receivable) receivable,sum(received) received,sum(outstanding) outstanding
		FROM fin_contract_balances WHERE d.id IS NULL OR department_id=d.id GROUP BY currency
	) amount
) f`

func (s *Service) Overview(ctx context.Context, session identity.Session, department string) (Overview, error) {
	var v Overview
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.auth.AuthorizeSystem(ctx, tx, session); err != nil {
			return err
		}
		scope, err := readDepartment(ctx, tx, session, department)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, overviewQuery, scope.code, scope.id).Scan(
			&id, &v.Department, &v.Departments, &v.Employees, &v.Students, &v.AcademicPolicy,
			&v.Leads, &v.Deliveries, &v.OpenIssues, &v.Contracts, &v.Balances)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NotFound()
		}
		if err != nil {
			return err
		}
		if v.Department == "" {
			return core.Audit(ctx, tx, session.Actor, "system.overview.all", "system", "all", "查看系统概览：全部部门", 1)
		}
		return core.Audit(ctx, tx, session.Actor, "system.overview", "department", id, "查看部门概览："+v.Department, 1)
	})
	if err != nil {
		return Overview{}, err
	}
	return v, nil
}
