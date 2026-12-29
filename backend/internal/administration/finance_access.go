package administration

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type financeDepartmentInput struct {
	Department string
	Enabled    *bool
}

func (s *Service) financeDepartment(ctx context.Context, tx pgx.Tx, in financeDepartmentInput, reason string) error {
	if in.Enabled == nil || !unitCode.MatchString(in.Department) {
		return rejected("请选择部门并明确是否设为财务部门。")
	}
	var id, name string
	err := tx.QueryRow(ctx, `UPDATE departments SET finance_department=$2
 WHERE code=$1 AND finance_department<>$2 RETURNING id::text,name`, in.Department, *in.Enabled).Scan(&id, &name)
	if err != nil {
		return err
	}
	if err := summarize(ctx, tx, name+" · "+in.Department); err != nil {
		return err
	}
	action := "finance.department.disable"
	if *in.Enabled {
		action = "finance.department.enable"
	}
	return core.Audit(ctx, tx, core.Actor{}, action, "department", id, reason, 1)
}
