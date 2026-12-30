// Package exports writes private workbooks from authorized business projections.
package exports

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/finance"
)

type Input struct {
	Kind      string `json:"kind"`
	Month     string `json:"month,omitempty"`
	Year      string `json:"year,omitempty"`
	StudentID string `json:"studentId,omitempty"`
}

type File struct {
	Name string
	Data []byte
}

type report struct {
	title, scope string
	roles        []string
	columns      []column
	query        string
}

// Keep student, plan and task predicates separate: assignment to one plan is
// not permission to export the other plans of the same student. Department and
// identity parameters always come from the transaction-authorized actor.
const students = `SELECT s.id::text,s.customer_name,coalesce(e.school,''),coalesce(e.grade,''),coalesce(e.major,''),
 coalesce(string_agg(DISTINCT nullif(p.class_type,''),'、' ORDER BY nullif(p.class_type,'')),''),
 coalesce(string_agg(DISTINCT nullif(p.cohort,''),'、' ORDER BY nullif(p.cohort,'')),'')
 FROM edu_visible_students s LEFT JOIN stu_education e ON e.student_id=s.id
 LEFT JOIN edu_visible_plans p ON p.student_id=s.id AND p.department_id=@dept AND (@role<>'advisor' OR p.advisor_binding_id=@binding)
 AND (@role<>'sales' OR NOT EXISTS (SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id
   WHERE c.lead_id=p.lead_id AND c.binding_id<>@binding))
 WHERE s.department_id=@dept AND (@student::uuid IS NULL OR s.id=@student)
 AND (@role<>'sales' OR (s.sales_id=@actor AND (s.sales_binding_id IS NULL OR s.sales_binding_id=@binding)))
 AND (@role<>'advisor' OR edu_can_advise(@binding,s.id,true))
 GROUP BY s.id,s.customer_name,e.school,e.grade,e.major ORDER BY s.customer_name,s.id`

const balanceColumns = `,b.contract_id::text,b.currency,b.receivable::text,b.received::text,
 b.outstanding::text,coalesce(to_char(b.due_on,'YYYY-MM-DD'),'')`
const balances = `SELECT s.id::text,s.customer_name` + balanceColumns
const contractScope = ` FROM fin_contract_balances b JOIN acq_students s ON s.id=b.student_id AND s.department_id=b.department_id
 JOIN acq_contracts c ON c.id=b.contract_id AND c.department_id=b.department_id
 WHERE b.department_id=@dept AND (@student::uuid IS NULL OR s.id=@student)`
const signingPeriod = ` AND (@since::date IS NULL OR (c.signed_on>=@since AND c.signed_on<@until)) ORDER BY c.signed_on,c.id`

// Imported sales follow the contract, not the student's current owner. Keep
// the student identifier and its filter limited to independently owned files.
const salesContracts = `SELECT coalesce(s.id::text,''),coalesce(s.customer_name,l.customer_name)` + balanceColumns + `,
 to_char(c.signed_on,'YYYY-MM-DD'),coalesce(i.contract_number,''),d.name,l.source,
 coalesce(u.display_name,''),coalesce(i.intermediary,''),coalesce(i.referrer,'')
 FROM acq_contracts c JOIN fin_contract_balances b ON b.contract_id=c.id
 JOIN acq_leads l ON l.id=c.lead_id JOIN departments d ON d.id=c.department_id
 LEFT JOIN acq_students s ON s.id=c.student_id AND s.department_id=@dept AND s.sales_id=@actor
   AND (s.sales_binding_id IS NULL OR s.sales_binding_id=@binding)
 LEFT JOIN acq_contract_imports i ON i.contract_id=c.id
 LEFT JOIN role_bindings blogger ON blogger.id=i.blogger_binding_id
 LEFT JOIN users u ON u.id=blogger.user_id
 WHERE c.sales_id=@actor AND (@student::uuid IS NULL OR s.id=@student)
 AND ((i.contract_id IS NULL AND c.department_id=@dept AND s.id IS NOT NULL)
   OR (i.contract_id IS NOT NULL AND c.binding_id=@binding))` + signingPeriod

const receipts = `SELECT s.id::text,s.customer_name,c.id::text,r.id::text,to_char(r.received_on,'YYYY-MM-DD'),c.currency,r.amount::text,
 CASE r.account_type WHEN 'public' THEN '对公' ELSE '对私' END,r.company,coalesce(to_char(r.due_on,'YYYY-MM-DD'),'')
 FROM fin_receipts r JOIN acq_contracts c ON c.id=r.contract_id
 JOIN acq_students s ON s.id=c.student_id AND s.department_id=c.department_id
 WHERE c.department_id=@dept AND (@student::uuid IS NULL OR s.id=@student)
 AND (@since::date IS NULL OR (r.received_on>=@since AND r.received_on<@until)) ORDER BY r.received_on,r.id`

// Finance's lesson verification queue covers submitted claims, not every
// teaching fact. Only the director projection uses teacher names instead of IDs.
const lessons = `SELECT s.id::text,s.customer_name,l.id::text,l.delivery_id::text,to_char(l.occurred_on,'YYYY-MM-DD'),
 CASE WHEN @role='director' THEN u.display_name ELSE l.teacher_id::text END,l.minutes::text,l.units::text
 FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id
 JOIN acq_students s ON s.id=l.student_id AND s.department_id=d.department_id JOIN users u ON u.id=l.teacher_id
 WHERE d.department_id=@dept AND (@student::uuid IS NULL OR s.id=@student)
 AND (@since::date IS NULL OR (l.occurred_on>=@since AND l.occurred_on<@until))
 AND CASE @role WHEN 'teacher' THEN d.teacher_binding_id=@binding AND l.teacher_id=@actor
 WHEN 'advisor' THEN d.advisor_binding_id=@binding AND edu_can_advise(@binding,s.id,true)
 WHEN 'finance' THEN EXISTS(SELECT FROM fin_fact_balances c JOIN edu_progress_facts g
 ON (g.id,g.delivery_id,g.teacher_id)=(l.progress_id,l.delivery_id,l.teacher_id)
 WHERE c.kind='lesson' AND c.source_id=l.id AND c.department_id=d.department_id AND c.student_id=s.id AND c.state<>'draft')
 ELSE @role IN ('academic','director') END ORDER BY l.occurred_on,l.id`

func projection(kind, role string) (report, error) {
	switch kind {
	case "students":
		return report{"学生名单", "当前学生档案，每名学生一行", []string{"academic", "advisor", "sales", "finance", "director"},
			[]column{text("学生编号"), text("学生姓名"), text("学校"), text("年级"), text("专业"), text("班型"), text("届别")}, students}, nil
	case "contracts":
		cols := []column{text("学生编号"), text("学生姓名"), text("合同编号"), text("币种"), number("应收"), number("累计已收"), number("当前待收"), text("到期日")}
		// The director's contract projection includes balances but not signing dates.
		if role == "director" {
			return report{"合同", "当前合同余额", []string{"director"}, cols, balances + contractScope + ` ORDER BY b.contract_id`}, nil
		}
		cols = append(cols, text("签约日"))
		const scope = "按签约日筛选，已收与待收为当前余额"
		if role == "sales" {
			cols[2] = text("合同 ID")
			cols = append(cols, text("合同编号"), text("业务部门"), text("渠道"), text("博主"), text("中介"), text("转介绍人"))
			return report{"合同", scope, []string{"sales"}, cols, salesContracts}, nil
		}
		return report{"合同", scope, []string{"finance"}, cols, balances + `,to_char(c.signed_on,'YYYY-MM-DD')` + contractScope + signingPeriod}, nil
	case "receipts":
		return report{"收款", "按到账日筛选，每笔收款一行", []string{"finance"},
			[]column{text("学生编号"), text("学生姓名"), text("合同编号"), text("收款编号"), text("到账日"), text("币种"), number("收款金额"), text("账户类型"), text("收款公司"), text("本次约定到期日")}, receipts}, nil
	case "lessons":
		teacher := "授课老师编号"
		if role == "director" {
			teacher = "授课老师"
		}
		return report{"课时", "按授课日筛选，课时取授课记录，不是结算课时", []string{"academic", "advisor", "teacher", "director", "finance"},
			[]column{text("学生编号"), text("学生姓名"), text("课时记录编号"), text("任务编号"), text("授课日"), text(teacher), number("分钟数"), number("登记课时")}, lessons}, nil
	case "finance":
		return report{"财务报表", "部门经营汇总：按签约日、到账日、费用发生日和付款日分别统计；余额与预估按经营报表口径，不含分红", []string{"finance", "director"},
			[]column{text("币种"), number("合同应收"), number("当前待收"), number("实际收款"), number("已核实成本"), number("实际支付"), number("预估成本"), number("现金结余")}, ""}, nil
	default:
		return report{}, domain.Invalid("kind")
	}
}

func (in Input) filters(a core.Actor) (pgx.NamedArgs, string, error) {
	args := pgx.NamedArgs{
		"dept": a.DepartmentID, "actor": a.UserID, "binding": a.BindingID, "role": a.Role,
		"student": nil, "since": nil, "until": nil,
	}
	if in.StudentID != "" {
		id, err := uuid.Parse(in.StudentID)
		if err != nil || in.Kind == "finance" {
			return nil, "", domain.Invalid("studentId")
		}
		args["student"] = id.String()
	}
	if in.Kind == "students" || in.Kind == "contracts" && a.Role == "director" {
		if in.Month != "" || in.Year != "" {
			return nil, "", domain.Invalid("period")
		}
		return args, "当前快照", nil
	}
	if in.Month == "" && in.Year == "" {
		return args, "全部期间", nil
	}
	layout, period, months := "2006", in.Year, 12
	if in.Month != "" {
		if in.Year != "" {
			return nil, "", domain.Invalid("period")
		}
		layout, period, months = "2006-01", in.Month, 1
	}
	start, err := time.Parse(layout, period)
	if err != nil || start.Year() == 0 {
		return nil, "", domain.Invalid("period")
	}
	args["since"], args["until"] = start, start.AddDate(0, months, 0)
	return args, period, nil
}

func Generate(ctx context.Context, store *domain.Store, a core.Actor, in Input) (File, error) {
	r, err := projection(in.Kind, a.Role)
	if err != nil {
		return File{}, err
	}
	return domain.Run(ctx, store, a, r.roles, func(tx pgx.Tx) (File, error) {
		args, period, err := in.filters(a)
		if err != nil {
			return File{}, err
		}
		var dept string
		if err := tx.QueryRow(ctx, `SELECT name FROM departments WHERE id=$1`, a.DepartmentID).Scan(&dept); err != nil {
			return File{}, err
		}
		scope := "本部门"
		switch a.Role {
		case "sales":
			scope = "本部门本人签约"
			if in.Kind == "contracts" {
				scope = "本部门本人签约及归属当前岗位的导入合同"
			}
		case "advisor":
			scope = "本部门本人当前负责"
		case "teacher":
			scope = "本部门本人当前任务下本人登记"
		case "finance":
			if in.Kind == "lessons" {
				scope = "本部门已提交申报的课时（不含草稿）"
			}
		}
		info := [][]string{{"部门", dept}, {"范围", scope}, {"口径", r.scope}, {"期间", period}, {"导出时间（UTC）", time.Now().UTC().Format(time.RFC3339)}}
		if in.StudentID != "" {
			info = append(info, []string{"筛选学生编号", in.StudentID})
		}
		var totals []finance.Operating
		if in.Kind == "finance" {
			// Only the detail page is limited. The authoritative currency totals
			// use the entire cohort, including cross-period cash and corrections.
			limit := 1
			result, err := finance.ManagementPerformance(core.WithTransaction(ctx, store.DB, tx), store, a, finance.Filter{Month: in.Month, Year: in.Year, Limit: &limit})
			if err != nil {
				return File{}, err
			}
			info = append(info, []string{"学生人数", strconv.Itoa(result.Students)})
			totals = result.Currencies
		}
		data, count, err := workbook(r.title, r.columns, info, func(sheet *worksheet) error {
			if in.Kind == "finance" {
				for _, c := range totals {
					if err := sheet.row([]string{c.Currency, c.Receivable, c.Outstanding, c.Received, c.Accrued, c.Paid, c.Estimated, c.CashBalance}); err != nil {
						return err
					}
				}
				return nil
			}
			rows, err := tx.Query(ctx, r.query, args)
			if err != nil {
				return err
			}
			defer rows.Close()
			values := make([]string, len(r.columns))
			dest := make([]any, len(values))
			for i := range values {
				dest[i] = &values[i]
			}
			for rows.Next() {
				if err := rows.Scan(dest...); err != nil {
					return err
				}
				if err := sheet.row(values); err != nil {
					return err
				}
			}
			return rows.Err()
		})
		if err != nil {
			return File{}, err
		}
		reason := fmt.Sprintf("%s；部门=%s；范围=%s；期间=%s；数据行=%d", r.title, a.DepartmentID, scope, period, count)
		if in.StudentID != "" {
			reason += "；筛选学生编号=" + in.StudentID
		}
		if err := domain.Audit(ctx, tx, a, "export.workbook", "workbook", in.Kind, reason, 1); err != nil {
			return File{}, err
		}
		return File{Name: "研明通-" + r.title + "-" + period + ".xlsx", Data: data}, nil
	})
}
