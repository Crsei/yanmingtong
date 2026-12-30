package acquisition

import (
	"context"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Sales drafts remain the immutable signing input. After handoff both callers
// read the current education plan; nullable fields can be explicitly cleared.
const planProjection = `SELECT p.lead_id::text,coalesce(l.version,p.version),p.level,p.target_school,p.destination,coalesce(p.entry_date::text,''),
 p.cohort,p.class_type,coalesce(p.major_id::text,''),coalesce(p.advisor_id::text,''),p.service_status,coalesce((SELECT track FROM edu_major_heads WHERE major_id=p.major_id),''),
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',d.id,'category',d.category,'teacherName',coalesce(t.display_name,''),'content',coalesce(e.content,d.content),'target',coalesce(e.target,d.target),
   'deadline',coalesce((CASE WHEN e.id IS NULL THEN d.deadline ELSE e.deadline END)::text,''),'status',coalesce(e.status,d.status),'notes',coalesce(e.notes,d.notes)) ORDER BY d.position)
   FROM acq_deliveries d LEFT JOIN edu_services e ON e.id=d.id LEFT JOIN edu_delivery_scope v ON v.id=e.id LEFT JOIN users t ON t.id=v.teacher_id WHERE d.lead_id=p.lead_id),'[]'::jsonb)
 FROM (SELECT lead_id,level,target_school,destination,entry_date,cohort,class_type,major_id,advisor_id,service_status,version FROM edu_plan_scope
 UNION ALL SELECT a.lead_id,a.level,a.target_school,a.destination,a.entry_date,a.cohort,a.class_type,a.major_id,a.advisor_id,a.service_status,NULL::bigint FROM acq_plans a
 WHERE NOT EXISTS(SELECT FROM edu_plans p WHERE p.lead_id=a.lead_id)) p LEFT JOIN acq_leads l ON p.lead_id=l.id`

func scanPlan(row pgx.Row) (string, PlanView, error) {
	var id string
	var p PlanView
	s := &p.ServiceProfile
	err := row.Scan(&id, &p.Version, &s.Level, &s.TargetSchool, &s.Destination, &s.EntryDate, &s.Cohort, &s.ClassType, &s.MajorID, &s.AdvisorID, &s.ServiceStatus, &s.MajorName, &p.DeliveryItems)
	return id, p, err
}

func readPlans(ctx context.Context, tx pgx.Tx, leadIDs []string) (map[string]PlanView, error) {
	out := make(map[string]PlanView, len(leadIDs))
	if len(leadIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, planProjection+` WHERE p.lead_id=ANY($1::text[]::uuid[])`, leadIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		id, p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

func readPlan(ctx context.Context, tx pgx.Tx, leadID string) (ServiceProfile, []Delivery, error) {
	_, p, err := scanPlan(tx.QueryRow(ctx, planProjection+` WHERE p.lead_id=$1`, leadID))
	return p.ServiceProfile, p.DeliveryItems, leadScopedError(err)
}

func salesPlan(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (PlanView, error) {
	if !validID(id) {
		return PlanView{}, invalid("id")
	}
	_, p, err := scanPlan(tx.QueryRow(ctx, planProjection+` WHERE `+localSalesLead, id, a.DepartmentID, a.UserID, a.BindingID))
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT (SELECT snapshot FROM acq_signed_templates WHERE lead_id=$1)`, id).Scan(&p.Template)
	}
	return p, leadScopedError(err)
}

func (s *Service) GetPlan(ctx context.Context, a core.Actor, id string) (PlanView, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (PlanView, error) { return salesPlan(ctx, tx, a, id) })
}

func (s *Service) PutPlan(ctx context.Context, a core.Actor, id string, in PlanInput) (PlanView, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (PlanView, error) {
		if err := lockOpenLead(ctx, tx, a, id, in.ExpectedVersion); err != nil {
			return PlanView{}, err
		}
		if err := writePlan(ctx, tx, a, id, in); err != nil {
			return PlanView{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE acq_leads SET version=version+1 WHERE id=$1`, id); err != nil {
			return PlanView{}, err
		}
		if err := core.Audit(ctx, tx, a, "lead.update_plan", "lead", id, "更新售前服务计划和交付条目", in.ExpectedVersion+1); err != nil {
			return PlanView{}, err
		}
		return salesPlan(ctx, tx, a, id)
	})
}

// Identity is explicit, never inferred from position or content. Deleted IDs
// cannot be resurrected. The deferred position constraint allows a single PUT
// to swap items without deleting either, and the lead lock serializes all edits.
func replaceDraftDeliveries(ctx context.Context, tx pgx.Tx, leadID string, items []Delivery) error {
	keep := make([]string, 0, len(items))
	for _, item := range items {
		if item.ID != "" {
			keep = append(keep, item.ID)
		}
	}
	batch := &pgx.Batch{}
	batch.Queue(`DELETE FROM acq_deliveries WHERE lead_id=$1 AND NOT(id=ANY($2::text[]::uuid[]))`, leadID, keep)
	for pos, item := range items {
		if item.ID == "" {
			batch.Queue(`INSERT INTO acq_deliveries(lead_id,position,content,target,deadline,status,notes,category)
    VALUES($1,$2,$3,$4,nullif($5,'')::date,$6,$7,$8)`, leadID, pos, item.Content, item.Target, item.Deadline, item.Status, item.Notes, item.Category)
		} else {
			batch.Queue(`UPDATE acq_deliveries SET position=$2,content=$3,target=$4,deadline=nullif($5,'')::date,status=$6,notes=$7,category=$9 WHERE lead_id=$1 AND id=$8`, leadID, pos, item.Content, item.Target, item.Deadline, item.Status, item.Notes, item.ID, item.Category)
		}
	}
	results := tx.SendBatch(ctx, batch)
	defer results.Close()
	if _, err := results.Exec(); err != nil {
		return err
	}
	for range items {
		tag, err := results.Exec()
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return notFound()
		}
	}
	return results.Close()
}

func writePlan(ctx context.Context, tx pgx.Tx, a core.Actor, id string, in PlanInput) error {
	if err := validatePlan(in); err != nil {
		return err
	}
	p := in.ServiceProfile
	if err := requireLeadStaff(ctx, tx, a.DepartmentID, p.AdvisorID, "advisor"); err != nil {
		return err
	}
	if p.MajorID != "" {
		var allowed int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM majors m WHERE department_id=$1 AND id=$2 AND (NOT EXISTS(SELECT FROM edu_major_heads WHERE department_id=$1) OR EXISTS(SELECT FROM edu_major_heads h WHERE h.major_id=m.id)) FOR KEY SHARE`, a.DepartmentID, p.MajorID).Scan(&allowed); err != nil {
			return leadScopedError(err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE acq_plans SET level=$2,target_school=$3,destination=$4,entry_date=nullif($5,'')::date,
   cohort=$6,class_type=$7,major_id=nullif($8,'')::uuid,advisor_id=nullif($9,'')::uuid,service_status=$10 WHERE lead_id=$1`, id, p.Level, p.TargetSchool, p.Destination, p.EntryDate, p.Cohort, p.ClassType, p.MajorID, p.AdvisorID, p.ServiceStatus); err != nil {
		return err
	}
	if err := replaceDraftDeliveries(ctx, tx, id, in.DeliveryItems); err != nil {
		return err
	}

	return nil
}
