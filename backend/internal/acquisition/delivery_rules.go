package acquisition

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type RuleTask struct {
	Category   string `json:"category"`
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	Unit       string `json:"unit"`
	Acceptance string `json:"acceptance"`
	Deadline   string `json:"deadline,omitempty"`
	Time       string `json:"time,omitempty"`
}
type RuleItem struct {
	Title  string     `json:"title"`
	Amount string     `json:"amount"`
	Gift   bool       `json:"gift"`
	Tasks  []RuleTask `json:"tasks"`
}
type RefundTier struct {
	Condition string `json:"condition"`
	Percent   string `json:"percent"`
}
type RefundRules struct {
	Termination        string       `json:"termination"`
	Outcome            string       `json:"outcome"`
	HourlyDeduction    string       `json:"hourlyDeduction,omitempty"`
	TerminationPercent string       `json:"terminationPercent,omitempty"`
	Tiers              []RefundTier `json:"tiers"`
}
type DeliveryTerms struct {
	Items        []RuleItem  `json:"items"`
	Refund       RefundRules `json:"refund"`
	PaymentTerms string      `json:"paymentTerms"`
}
type DeliveryTemplate struct {
	ID          string        `json:"id"`
	Track       string        `json:"track"`
	Name        string        `json:"name"`
	Version     int64         `json:"version"`
	ProjectOnly bool          `json:"projectOnly"`
	Terms       DeliveryTerms `json:"terms"`
}

// A published department version overrides just that specialty's built-in.
func Templates(ctx context.Context, tx pgx.Tx, dept string) ([]DeliveryTemplate, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (track) id::text,track,name,version,project_only,terms
 FROM acq_delivery_templates WHERE department_id IS NULL OR department_id=$1
 ORDER BY track,version DESC`, dept)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DeliveryTemplate])
}
func validPercent(s string) bool {
	if !validMoney(s) {
		return false
	}
	v, ok := new(big.Rat).SetString(s)
	return ok && v.Cmp(big.NewRat(100, 1)) <= 0
}

// A group is sold once regardless of how many teachers, units or milestones it covers.
func (t DeliveryTerms) Validate(total string) error {
	r := t.Refund
	if !textOK(t.PaymentTerms, 2048) || !textOK(r.Termination, 2048) || !textOK(r.Outcome, 2048) || r.Tiers == nil || len(r.Tiers) > 20 ||
		r.HourlyDeduction != "" && !validMoney(r.HourlyDeduction) || r.TerminationPercent != "" && !validPercent(r.TerminationPercent) {
		return invalid("refund")
	}
	for _, tier := range r.Tiers {
		if !textOK(tier.Condition, 256) || !validPercent(tier.Percent) {
			return invalid("tiers")
		}
	}
	sum := new(big.Rat)
	count := 0
	for _, item := range t.Items {
		if !textOK(item.Title, 128) || !validMoney(item.Amount) || len(item.Tasks) == 0 {
			return invalid("items")
		}
		n, ok := new(big.Rat).SetString(item.Amount)
		if !ok || (n.Sign() == 0) != item.Gift {
			return core.Fail(422, "invalid_input", "赠送项目金额须为零，其余项目金额须大于零")
		}
		sum.Add(sum, n)
		for _, task := range item.Tasks {
			count++
			if !textOK(task.Category, 40) || task.Category != strings.TrimSpace(task.Category) || !textOK(task.Name, 128) || !textOK(task.Acceptance, 1800) || task.Quantity < 1 || task.Quantity > 10000 || !textOK(task.Unit, 16) {
				return invalid("tasks")
			}
			if (total != "" && !validDate(task.Deadline)) || (total == "" && task.Deadline != "") {
				return invalid("deadline")
			}
			if task.Time != "" {
				if v, err := time.Parse("15:04", task.Time); err != nil || v.Format("15:04") != task.Time {
					return invalid("time")
				}
			}
		}
	}
	if count < 1 || count > 100 || sum.Sign() <= 0 || !validMoney(sum.FloatString(4)) {
		return invalid("items")
	}
	if total != "" {
		expected, ok := new(big.Rat).SetString(total)
		if !ok || sum.Cmp(expected) != 0 {
			return core.Fail(422, "invalid_input", "合同分项合计必须等于合同金额，组合项只计一次")
		}
	}
	return nil
}

func templatePlan(ctx context.Context, tx pgx.Tx, dept, track string, input SignInput) ([]Delivery, error) {
	chosen := input.Template
	if input.Currency != "CNY" || chosen.Track != track || len(input.Plan.DeliveryItems) != 0 {
		return nil, invalid("template")
	}
	choices, err := Templates(ctx, tx, dept)
	if err != nil {
		return nil, err
	}
	for _, current := range choices {
		if current.Track != track || current.ID != chosen.ID {
			continue
		}
		if current.Name != chosen.Name || current.Version != chosen.Version || current.ProjectOnly != chosen.ProjectOnly {
			return nil, invalid("template")
		}
		if err = chosen.Terms.Validate(input.Amount); err != nil {
			return nil, err
		}
		var rows []Delivery
		for _, item := range chosen.Terms.Items {
			for _, task := range item.Tasks {
				target := fmt.Sprintf("%d %s · %s", task.Quantity, task.Unit, task.Acceptance)
				if task.Time != "" {
					target += "（交付日 " + task.Time + " 前，北京时间）"
				}
				rows = append(rows, Delivery{Deliverable: Deliverable{Category: task.Category, Content: task.Name, Target: target, Deadline: task.Deadline}})
			}
		}
		return rows, nil
	}
	return nil, conflict("template_changed", "交付模板已更新或不适用于本部门，请重新选择模板并核对合同")
}

func saveTemplateSnapshot(ctx context.Context, tx pgx.Tx, leadID string, t *DeliveryTemplate) error {
	if _, err := tx.Exec(ctx, `INSERT INTO acq_contract_specs(lead_id,template_id,terms) VALUES($1,$2,$3)`, leadID, t.ID, t.Terms); err != nil {
		return err
	}
	// writePlan creates the deliveries in the same order, prior to the signing trigger.
	tag, err := tx.Exec(ctx, `WITH positions AS (
 SELECT (i.n-1)::int item_no,(t.n-1)::int task_no,row_number() OVER(ORDER BY i.n,t.n)-1 AS pos
 FROM acq_contract_specs s CROSS JOIN LATERAL jsonb_array_elements(s.terms->'items') WITH ORDINALITY i(v,n)
 CROSS JOIN LATERAL jsonb_array_elements(i.v->'tasks') WITH ORDINALITY t(v,n) WHERE s.lead_id=$1)
 INSERT INTO acq_priced_tasks(delivery_id,lead_id,item_no,task_no)
 SELECT d.id,d.lead_id,x.item_no,x.task_no FROM positions x JOIN acq_deliveries d ON d.position=x.pos WHERE d.lead_id=$1`, leadID)
	if err != nil {
		return err
	}
	count := 0
	for _, item := range t.Terms.Items {
		count += len(item.Tasks)
	}
	if int(tag.RowsAffected()) != count {
		return invalid("tasks")
	}
	return nil
}
