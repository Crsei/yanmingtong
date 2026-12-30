package academic

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// Operational terms only. Approval references stay in the administrator's history.
type Policy struct {
	Version           int64    `json:"version"`
	Timezone          string   `json:"timezone"`
	NearDays          int      `json:"nearDays"`
	OverdueOnDeadline bool     `json:"overdueOnDeadline"`
	Open              []string `json:"open"`
	Completed         []string `json:"completed"`
	DueStatuses       []string `json:"dueStatuses"`
	WeekStart         int      `json:"weekStart"`
}

const policyJSON = `jsonb_build_object('version',c.version,'timezone',c.timezone,'nearDays',c.near_days,
 'overdueOnDeadline',c.overdue_on_ddl,'open',c.open_statuses,'completed',c.completed_statuses,
 'dueStatuses',c.due_service_statuses,'weekStart',c.week_start_iso)`

type PlanningOptions struct {
	Policy *Policy `json:"policy,omitempty"`
	Majors []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Code string `json:"code"`
	} `json:"majors"`
	Advisors []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		MajorID string `json:"majorId,omitempty"`
	} `json:"advisors"`
}

func GetPlanningOptions(ctx context.Context, s *domain.Store, a core.Actor) (PlanningOptions, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (PlanningOptions, error) {
		return domain.ScanJSON[PlanningOptions](tx.QueryRow(ctx, `SELECT jsonb_build_object(
 'policy',(SELECT `+policyJSON+` FROM edu_current_policy c WHERE c.department_id=$1),
 'majors',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',m.id,'name',m.name,'code',m.code)
  ORDER BY m.name,m.code),'[]') FROM majors m WHERE m.department_id=$1 AND edu_major_access($2,m.department_id,m.id)),
 'advisors',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',b.id,'name',u.display_name,'majorId',b.major_id)
  ORDER BY u.display_name,b.id),'[]') FROM edu_active_bindings b JOIN users u ON u.id=b.user_id
  WHERE b.department_id=$1 AND b.role='advisor' AND (b.major_id IS NULL OR edu_major_access($2,b.department_id,b.major_id))))`, a.DepartmentID, a.BindingID))
	})
}
