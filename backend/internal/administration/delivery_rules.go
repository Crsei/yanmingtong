package administration

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/core"
)

type deliveryTemplateInput struct {
	Department string
	Template   acquisition.DeliveryTemplate
}

type deliveryKey struct {
	Department string
	ID         string
	Binding    string
	Version    int64
	Revision   int64
}
type deliveryPriceInput struct {
	deliveryKey
	Method, Price, Approval string
}
type deliveryBudgetInput struct {
	deliveryKey
	PolicyID, OccurredOn string
}

func deliveryRuleRows(ctx context.Context, tx pgx.Tx, view, code string, q url.Values) ([]json.RawMessage, error) {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1`, code).Scan(&dept); err != nil {
		return nil, err
	}
	if view == "deliveryTemplates" {
		templates, err := acquisition.Templates(ctx, tx, dept)
		if err != nil {
			return nil, err
		}
		out := make([]json.RawMessage, 0, len(templates))
		for _, t := range templates {
			raw, err := json.Marshal(t)
			if err != nil {
				return nil, err
			}
			out = append(out, raw)
		}
		return out, nil
	}
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Get("offset") != "" && (err != nil || offset < 0) {
		return nil, rejected("无效页码")
	}
	rows, err := tx.Query(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'id',d.id,'version',d.version,'student',s.customer_name,'code',s.student_code,'content',d.content,
 'category',o.category,'completed',d.completed,'binding',d.teacher_binding_id,'teacher',u.display_name,
 'method',m.method,'projectOnly',m.project_only,'revision',coalesce(m.revision,0),
 'price',CASE WHEN m.teacher_binding_id=d.teacher_binding_id OR m.budget_id IS NOT NULL THEN m.price::text END,
 'approval',CASE WHEN m.teacher_binding_id=d.teacher_binding_id OR m.budget_id IS NOT NULL THEN m.approval_ref END,
 'changed',m.teacher_binding_id IS NOT NULL AND m.teacher_binding_id IS DISTINCT FROM d.teacher_binding_id,
 'budgetId',m.budget_id,'recipient',original.display_name,
 'policies',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',p.id,'category',p.category,'version',p.version,'from',p.valid_from,'until',p.valid_until) ORDER BY p.category,p.valid_from DESC),'[]')
  FROM fin_policies p WHERE p.department_id=$1 AND p.kind='project' AND p.currency='CNY')))
 FROM edu_delivery_scope d JOIN fin_delivery_methods m ON m.delivery_id=d.id JOIN acq_deliveries o ON o.id=d.id
 JOIN acq_students s ON s.id=d.student_id LEFT JOIN users u ON u.id=d.teacher_id
 LEFT JOIN role_bindings b ON b.id=m.teacher_binding_id LEFT JOIN users original ON original.id=b.user_id
 WHERE d.department_id=$1 AND ($2='' OR strpos(lower(concat_ws(' ',s.customer_name,s.student_code,d.content,o.category,u.display_name)),lower($2))>0)
 ORDER BY s.created_at DESC,s.id,o.lead_id,o.position LIMIT 26 OFFSET $3`, dept, strings.TrimSpace(q.Get("q")), offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

func (s *Service) deliveryTemplate(ctx context.Context, tx pgx.Tx, in deliveryTemplateInput, reason string) error {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1 FOR UPDATE`, in.Department).Scan(&dept); err != nil {
		return err
	}
	choices, err := acquisition.Templates(ctx, tx, dept)
	if err != nil {
		return err
	}
	t := in.Template
	for _, current := range choices {
		if t.ID != current.ID || t.Version != current.Version || t.Track != current.Track || t.ProjectOnly != current.ProjectOnly {
			continue
		}
		if !validText(t.Name, 80) {
			return rejected("请填写模板名称。")
		}
		if err = t.Terms.Validate(""); err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO acq_delivery_templates(department_id,track,name,version,project_only,terms)
   VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, dept, t.Track, t.Name, t.Version+1, t.ProjectOnly, t.Terms).Scan(&id)
		if err != nil {
			return err
		}
		if err = summarize(ctx, tx, in.Department+" · "+t.Track+" · "+t.Name); err != nil {
			return err
		}
		return core.Audit(ctx, tx, core.Actor{}, "contract.template.publish", "delivery_template", id, reason, t.Version+1)
	}
	return stale()
}

// Lock the same service row as individual/bulk assignment. A price belongs to
// the reviewed teacher binding, never to whoever happens to be assigned later.
func lockDeliveryPrice(ctx context.Context, tx pgx.Tx, k deliveryKey) (bool, error) {
	if !registrationID(k.ID) || !registrationID(k.Binding) || k.Version < 1 || k.Revision < 0 {
		return false, stale()
	}
	var version int64
	err := tx.QueryRow(ctx, `SELECT e.version FROM edu_services e JOIN edu_plans p USING(lead_id) JOIN departments d ON d.id=p.department_id
 WHERE e.id=$1 AND d.code=$2 AND e.teacher_binding_id=$3 FOR SHARE OF p FOR UPDATE OF e`, k.ID, k.Department, k.Binding).Scan(&version)
	if err != nil {
		return false, err
	}
	if version != k.Version {
		return false, stale()
	}
	var forced bool
	err = tx.QueryRow(ctx, `SELECT m.project_only FROM fin_delivery_methods m JOIN edu_delivery_scope d ON d.id=m.delivery_id
 JOIN role_bindings b ON b.id=d.teacher_binding_id JOIN users u ON u.id=b.user_id JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.kind=d.kind AND e.enabled
 WHERE m.delivery_id=$1 AND d.teacher_binding_id=$2 AND coalesce(m.revision,0)=$3 AND m.budget_id IS NULL FOR SHARE OF b,u,e`, k.ID, k.Binding, k.Revision).Scan(&forced)
	return forced, err
}

var projectAmount = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,4})?$`)

func (s *Service) deliveryPrice(ctx context.Context, tx pgx.Tx, in deliveryPriceInput, reason string) error {
	forced, err := lockDeliveryPrice(ctx, tx, in.deliveryKey)
	if err != nil {
		return err
	}
	if !validText(in.Approval, 256) {
		return rejected("请填写教师结算依据。")
	}
	switch in.Method {
	case "project":
		if !projectAmount.MatchString(in.Price) || strings.Trim(in.Price, "0.") == "" {
			return rejected("请填写独立核定的项目金额。")
		}
		var recorded bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_lesson_facts WHERE delivery_id=$1)`, in.ID).Scan(&recorded); err != nil {
			return err
		}
		if recorded {
			return rejected("该项已有授课记录，不能再按项目计费。")
		}
	case "hourly":
		if forced || in.Price != "" {
			return rejected("成果交付不能计课时，课时单价请在教师单价中核定。")
		}
	default:
		return rejected("请选择结算方式。")
	}
	_, err = tx.Exec(ctx, `INSERT INTO fin_delivery_prices(delivery_id,revision,teacher_binding_id,method,price,approval_ref)
 VALUES($1,$2,$3,$4,nullif($5,'')::numeric,$6)`, in.ID, in.Revision+1, in.Binding, in.Method, in.Price, in.Approval)
	if err != nil {
		return err
	}
	if err = summarize(ctx, tx, in.Department+" · "+in.Method+" · "+in.Approval); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "delivery.price", "delivery", in.ID, reason, in.Revision+1)
}

// Explicitly release a completed project into the existing finance workflow.
// The amount, payee and student all come from the locked, approved records.
func (s *Service) deliveryBudget(ctx context.Context, tx pgx.Tx, in deliveryBudgetInput, reason string) error {
	if _, err := lockDeliveryPrice(ctx, tx, in.deliveryKey); err != nil {
		return err
	}
	if _, err := time.Parse(time.DateOnly, in.OccurredOn); err != nil || !registrationID(in.PolicyID) {
		return rejected("请核对项目费用标准与发生日。")
	}
	var id string
	err := tx.QueryRow(ctx, `WITH issued AS (
 INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail)
 SELECT d.department_id,'project',p.category,d.teacher_id,d.student_id,'out',$3::date,'CNY',m.price,
 'delivery:'||d.id::text,m.approval_ref,d.content
 FROM fin_delivery_methods m JOIN edu_delivery_scope d ON d.id=m.delivery_id
 JOIN fin_policies p ON p.department_id=d.department_id AND p.id=$2 AND p.kind='project' AND p.currency='CNY'
 JOIN fin_payees y ON y.department_id=d.department_id AND y.user_id=d.teacher_id AND y.kind='teacher'
 WHERE d.id=$1 AND m.method='project' AND m.teacher_binding_id=d.teacher_binding_id AND m.price>0 AND d.completed
 AND p.valid_from<=$3::date AND p.valid_until>$3::date AND NOT EXISTS(SELECT FROM edu_lesson_facts WHERE delivery_id=d.id)
 RETURNING id)
 INSERT INTO fin_delivery_budgets(delivery_id,revision,budget_id) SELECT $1,$4,id FROM issued RETURNING budget_id::text`, in.ID, in.PolicyID, in.OccurredOn, in.Revision).Scan(&id)
	if err == pgx.ErrNoRows {
		return rejected("请核对交付完成状态、教师收款资格、已核定金额和项目费政策有效期。")
	}
	if err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "delivery.project_budget", "budget", id, reason, 1)
}
