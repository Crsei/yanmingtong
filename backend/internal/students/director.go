package students

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

var directors = []string{"director"}

type DirectorStudent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	SchoolMajor  string `json:"schoolMajor"`
	ClassType    string `json:"classType"`
	TargetSchool string `json:"targetSchool"`
}

type DirectorPage struct {
	Items      []DirectorStudent `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func ListDirectorStudents(ctx context.Context, s *domain.Store, a core.Actor, q, after string, limit int) (DirectorPage, error) {
	return domain.Run(ctx, s, a, directors, func(tx pgx.Tx) (DirectorPage, error) {
		if limit < 1 || limit > 100 {
			return DirectorPage{}, domain.Invalid("limit")
		}
		// Page students, not contracts or financial entries. A second plan must
		// neither duplicate a student nor push another student off the page.
		rows, err := tx.Query(ctx, `WITH page AS (
 SELECT id,customer_name FROM acq_students WHERE department_id=$1
 AND ($2::text='' OR strpos(lower(customer_name),lower($2))>0 OR strpos(id::text,lower($2))>0 OR strpos(lower(student_code),lower($2))>0)
 AND ($3::text='' OR id>nullif($3,'')::uuid) ORDER BY id LIMIT $4)
 SELECT s.id,s.customer_name,
 coalesce(string_agg(DISTINCT nullif(coalesce(l.school_major,m.name),''),'、' ORDER BY nullif(coalesce(l.school_major,m.name),'')),''),
 coalesce(string_agg(DISTINCT nullif(p.class_type,''),'、' ORDER BY nullif(p.class_type,'')),''),
 coalesce(string_agg(DISTINCT nullif(p.target_school,''),'、' ORDER BY nullif(p.target_school,'')),'')
 FROM page s LEFT JOIN edu_plans p ON p.student_id=s.id AND p.department_id=$1
 LEFT JOIN acq_leads l ON l.id=p.lead_id AND l.department_id=$1
 LEFT JOIN majors m ON m.id=p.major_id
 GROUP BY s.id,s.customer_name ORDER BY s.id`, a.DepartmentID, strings.TrimSpace(q), after, limit+1)
		if err != nil {
			return DirectorPage{}, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DirectorStudent])
		if err != nil {
			return DirectorPage{}, err
		}
		page := DirectorPage{Items: items}
		if len(items) > limit {
			page.Items = items[:limit]
			page.NextCursor = items[limit-1].ID
		}
		return page, nil
	})
}

// Narrow projections are intentional: no proof links, file IDs, private notes,
// finance line items, or individual settlement identities leave this query.
type OverviewTask struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Content     string `json:"content"`
	Target      string `json:"target"`
	Status      string `json:"status"`
	Completed   bool   `json:"completed"`
	Deadline    string `json:"deadline,omitempty"`
	TeacherName string `json:"teacherName,omitempty"`
	PatentType  string `json:"patentType,omitempty"`
	CaseStatus  string `json:"caseStatus,omitempty"`
	CasePercent *int   `json:"casePercent,omitempty"`
}

type OverviewLesson struct {
	ID          string `json:"id"`
	DeliveryID  string `json:"deliveryId"`
	TeacherName string `json:"teacherName"`
	OccurredOn  string `json:"occurredOn"`
	Minutes     int    `json:"minutes"`
	Units       string `json:"units"`
}

type OverviewWeekly struct {
	ID              string `json:"id"`
	OccurredOn      string `json:"occurredOn"`
	ContactResult   string `json:"contactResult"`
	Output          string `json:"output"`
	Feedback        string `json:"feedback"`
	TeacherProgress string `json:"teacherProgress"`
}

type ContractSummary struct {
	Receivable  string `json:"receivable"`
	Received    string `json:"received"`
	Outstanding string `json:"outstanding"`
}

type CostSummary struct {
	Accrued  string `json:"accrued"`
	Paid     string `json:"paid"`
	Unpaid   string `json:"unpaid"`
	Settling string `json:"settling,omitempty"`
}

type CurrencySummary struct {
	Currency  string           `json:"currency"`
	Contracts *ContractSummary `json:"contracts,omitempty"`
	Lessons   *CostSummary     `json:"lessons,omitempty"`
	Patents   *CostSummary     `json:"patents,omitempty"`
	Costs     *CostSummary     `json:"costs,omitempty"`
}

type Overview struct {
	Tasks    []OverviewTask    `json:"tasks"`
	Progress []Progress        `json:"progress"`
	Lessons  []OverviewLesson  `json:"lessons"`
	Weekly   []OverviewWeekly  `json:"weekly"`
	Totals   []CurrencySummary `json:"totals"`
}

// Match fin_student_totals: only verified facts at their current revision,
// signed by direction. A correction belongs to its original cost category.
// Combine aggregates, not source rows, to avoid multiplying contract amounts
// by the number of costs and to keep currencies with just one side present.
const overviewTotals = `(WITH facts AS (
 SELECT c.currency,c.state,c.amount,c.paid,c.unpaid,CASE c.direction WHEN 'in' THEN -1 ELSE 1 END AS sign,
 CASE coalesce(original.kind,c.kind) WHEN 'lesson' THEN 'lessons' WHEN 'patent' THEN 'patents' END AS bucket
 FROM fin_fact_balances c
 LEFT JOIN fin_budgets b ON c.kind='correction' AND b.id=c.source_id AND b.department_id=c.department_id
 LEFT JOIN fin_claims original ON original.id=b.original_claim_id AND original.department_id=c.department_id AND original.student_id=c.student_id
 WHERE c.student_id=s.id AND c.department_id=$2 AND c.state IN ('verified','settling','settled')),
 groups AS (
 SELECT currency,coalesce(bucket,'costs') AS section,jsonb_build_object(
 'accrued',sum(sign*amount)::text,'paid',sum(sign*paid)::text,'unpaid',sum(sign*unpaid)::text,
 'settling',(sum(sign*unpaid) FILTER (WHERE state='settling'))::text) AS amounts
 FROM facts GROUP BY GROUPING SETS ((currency),(currency,bucket)) HAVING grouping(bucket)=1 OR bucket IS NOT NULL
 UNION ALL
 SELECT currency,'contracts',jsonb_build_object('receivable',sum(receivable)::text,'received',sum(received)::text,'outstanding',sum(outstanding)::text)
 FROM fin_contract_balances WHERE student_id=s.id AND department_id=$2 GROUP BY currency),
 totals AS (SELECT currency,jsonb_object_agg(section,amounts) AS summary FROM groups GROUP BY currency)
 SELECT coalesce(jsonb_agg(jsonb_build_object('currency',currency)||summary ORDER BY currency),'[]') FROM totals)`

const overviewView = `jsonb_build_object(
 'tasks',coalesce((SELECT jsonb_agg(jsonb_build_object('id',d.id,'kind',d.kind,'content',d.content,'target',d.target,
 'deadline',d.deadline,'status',d.status,'completed',d.completed,'teacherName',u.display_name,
 'patentType',p.patent_type,'caseStatus',coalesce(p.status,c.registration||' / '||c.award),'casePercent',coalesce(p.percent,c.percent))
 ORDER BY d.deadline NULLS LAST,d.id)
 FROM tasks d LEFT JOIN users u ON u.id=d.teacher_id
 LEFT JOIN edu_patents p ON d.kind='patent' AND p.id=d.id
 LEFT JOIN edu_competitions c ON d.kind='competition' AND c.id=d.id WHERE d.department_id=$2),'[]'),
 'progress',coalesce((SELECT jsonb_agg(jsonb_build_object('id',p.id,'deliveryId',p.delivery_id,'percent',p.percent,
 'description',p.service_progress,'createdAt',p.created_at) ORDER BY p.created_at,p.id)
 FROM edu_progress_facts p JOIN tasks d ON d.id=p.delivery_id WHERE d.department_id=$2),'[]'),
 'lessons',coalesce((SELECT jsonb_agg(jsonb_build_object('id',l.id,'deliveryId',l.delivery_id,'teacherName',u.display_name,
 'occurredOn',l.occurred_on,'minutes',l.minutes,'units',l.units::text) ORDER BY l.occurred_on DESC,l.ended_at DESC NULLS LAST,l.id DESC)
 FROM edu_recorded_lessons l JOIN tasks d ON d.id=l.delivery_id JOIN users u ON u.id=l.teacher_id WHERE l.student_id=s.id AND d.department_id=$2),'[]'),
 'weekly',coalesce((SELECT jsonb_agg(jsonb_build_object('id',w.id,'occurredOn',w.occurred_on,'contactResult',w.contact_result,
 'output',w.output,'feedback',w.feedback,'teacherProgress',w.teacher_progress) ORDER BY w.occurred_on DESC,w.created_at DESC,w.id DESC)
 FROM edu_weekly_facts w WHERE w.student_id=s.id),'[]'),
 'totals',` + overviewTotals + `)`

func GetStudentOverview(ctx context.Context, s *domain.Store, a core.Actor, id string) (Overview, error) {
	return project[Overview](ctx, s, a, directors, id, overviewView)
}
