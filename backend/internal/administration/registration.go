package administration

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

const entryStaffQuery = `SELECT json_build_object('id',b.id,'name',u.display_name,
 'identifier',coalesce((SELECT normalized FROM login_identifiers WHERE user_id=b.user_id ORDER BY namespace='employee' DESC,namespace,normalized LIMIT 1),''),
 'department',d.code,'departmentName',d.name,'role',b.role,'major',coalesce(m.code,''),
 'qualifications',ARRAY(SELECT kind FROM edu_teacher_eligibility WHERE binding_id=b.id AND enabled ORDER BY kind))
 FROM departments scope JOIN edu_entry_bindings b ON b.department_id=scope.id OR (NOT $2 AND b.role IN ('sales','blogger'))
 JOIN departments d ON d.id=b.department_id JOIN users u ON u.id=b.user_id LEFT JOIN majors m ON m.id=b.major_id
 WHERE scope.code=$1 ORDER BY b.role,d.code,u.display_name,b.id`

// Page the students before expanding their plans. For signed students the
// original contract supplies attribution, never a replacement employee grant.
const registrationQuery = `WITH page AS (
 SELECT s.* FROM acq_students s JOIN departments d ON d.id=s.department_id
 WHERE d.code=$1 AND ($4='' OR s.id=nullif($4,'')::uuid)
 AND ($2='' OR strpos(lower(s.customer_name),lower($2))>0
 OR strpos(lower(s.student_code),lower($2))>0 OR s.id::text=lower($2))
 ORDER BY s.created_at DESC,s.id LIMIT 31 OFFSET $3)
 SELECT jsonb_strip_nulls(jsonb_build_object('id',s.id,'name',s.customer_name,'code',s.student_code,'department',$1::text,
 'salesId',sale.id,'salesName',seller.display_name,
 'bloggerId',blog.id,'bloggerName',blogger.display_name,
 'lessonCount',totals.lesson_count,'lessonMinutes',totals.lesson_minutes,'pendingProofCount',totals.pending_proof_count,
 'unknownLessonCount',totals.unknown_lesson_count,'balances',totals.balances,
 'plans',ARRAY(SELECT jsonb_build_object('id',p.lead_id,'major',coalesce(m.code,''),'advisorId',CASE WHEN p.advisor_id IS NOT NULL THEN p.advisor_binding_id END,
 'advisorName',advisor.display_name,'serviceStatus',p.service_status,'classType',p.class_type,'targetSchool',p.target_school,
 'version',p.version,'level',p.level,'destination',p.destination,'entryDate',p.entry_date,'cohort',p.cohort,
 'deliveries',ARRAY(SELECT jsonb_build_object('id',d.id,'teacherId',d.teacher_binding_id,'teacherName',teacher.display_name,'kind',d.kind,'content',d.content,
 'contractCategory',(SELECT k.label FROM fin_task_categories k WHERE k.delivery_id=d.id AND k.templated),
 'projectOnly',EXISTS(SELECT FROM fin_delivery_methods m WHERE m.delivery_id=d.id AND m.method='project'))
 FROM edu_delivery_scope d JOIN users teacher ON teacher.id=d.teacher_id WHERE d.lead_id=p.lead_id ORDER BY d.deadline NULLS LAST,d.id))
 FROM edu_plan_scope p LEFT JOIN majors m ON m.id=p.major_id LEFT JOIN users advisor ON advisor.id=p.advisor_id
 WHERE p.student_id=s.id AND p.department_id=s.department_id ORDER BY p.lead_id)))
 FROM page s LEFT JOIN role_bindings blog ON blog.id=s.blogger_binding_id AND (NOT $5 OR blog.department_id=s.department_id)
 LEFT JOIN LATERAL (SELECT c.binding_id,r.blogger_id FROM acq_contracts c JOIN acq_leads l ON l.id=c.lead_id
 LEFT JOIN acq_referrals r ON r.id=l.referral_id AND (NOT $5 OR r.department_id=s.department_id)
 WHERE c.department_id=s.department_id AND c.student_id=s.id AND c.sales_id=s.sales_id
 ORDER BY c.created_at,c.id LIMIT 1) original ON true
 LEFT JOIN role_bindings sale ON sale.id=coalesce(s.sales_binding_id,original.binding_id) AND (NOT $5 OR sale.department_id=s.department_id)
 LEFT JOIN users seller ON seller.id=s.sales_id AND (NOT $5 OR sale.id IS NOT NULL)
 LEFT JOIN users blogger ON blogger.id=coalesce(blog.user_id,original.blogger_id)
 CROSS JOIN LATERAL (
 SELECT coalesce(sum(lesson_count),0) lesson_count,coalesce(sum(lesson_minutes),0) lesson_minutes,
 coalesce(sum(pending_proof_count),0) pending_proof_count,coalesce(max(unknown_lesson_count),0) unknown_lesson_count,
 coalesce(jsonb_agg(jsonb_build_object('currency',currency,'contractAmount',nullif(contract_amount,0)::text,
 'received',CASE WHEN contract_amount>0 THEN received::text END,
 'lessonCost',CASE WHEN priced_count>0 THEN lesson_cost::text END,
 'verifiedCost',CASE WHEN verified_count>0 THEN verified_cost::text END,
 'unverifiedLessonCost',unverified_lesson_cost::text,'estimatedProfit',estimated_profit::text)
 ORDER BY currency) FILTER (WHERE currency IS NOT NULL),'[]') balances
 FROM fin_student_balance_groups WHERE department_id=s.department_id AND student_id=s.id
 ) totals
 ORDER BY s.created_at DESC,s.id`

func registrationRows(ctx context.Context, tx pgx.Tx, view string, q url.Values, scope departmentFilter) ([]json.RawMessage, error) {
	dept, keyword := scope.code, strings.TrimSpace(q.Get("q"))
	if !unitCode.MatchString(dept) || len(keyword) > 512 {
		return nil, rejected("请核对查询部门及搜索条件。")
	}
	var rows pgx.Rows
	var err error
	switch view {
	case "entryStaff":
		rows, err = tx.Query(ctx, entryStaffQuery, dept, scope.id != "")
	case "students":
		offset, parseErr := strconv.ParseInt(q.Get("offset"), 10, 32)
		if offset < 0 || (q.Get("offset") != "" && parseErr != nil) {
			return nil, rejected("页码不正确")
		}
		studentID := q.Get("studentId")
		if studentID != "" && !registrationID(studentID) {
			return nil, rejected("请选择有效的学生。")
		}
		rows, err = tx.Query(ctx, registrationQuery, dept, keyword, offset, studentID, scope.id != "")
	default:
		return nil, rejected("没有此学籍视图。")
	}
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

type studentInput struct {
	Department, Name, Code, Major, SalesID, BloggerID, AdvisorID string
	ClassType, TargetSchool, ServiceStatus                       string
}

func registrationID(id string) bool {
	return len(id) == 36 && uuid.Validate(id) == nil && id != uuid.Nil.String()
}

// Lock both the user and the exact active grant until the enrollment commits.
// Sales and blogger links are attribution, not membership in the student unit.
func registrationStaff(ctx context.Context, tx pgx.Tx, binding, role, dept, major string) (string, error) {
	if binding == "" {
		return "", nil
	}
	if !registrationID(binding) {
		return "", rejected("请从有效员工中选择岗位。")
	}
	var user string
	err := tx.QueryRow(ctx, `SELECT b.user_id::text FROM edu_entry_bindings b WHERE b.id=$1 AND b.role=$2
 AND ($2 IN ('sales','blogger') OR (b.department_id=$3 AND (b.major_id IS NULL OR b.major_id=nullif($4,'')::uuid))) FOR SHARE OF b`,
		binding, role, dept, major).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", rejected("岗位已失效、角色不符或学管不在本部门及专业的授权范围内。")
	}
	return user, err
}

func (s *Service) student(ctx context.Context, tx pgx.Tx, in studentInput, reason string) error {
	return registerStudent(ctx, tx, in, reason, core.Actor{}, "system.student")
}

func registerStudent(ctx context.Context, tx pgx.Tx, in studentInput, reason string, actor core.Actor, action string) error {
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.TrimSpace(in.Code)
	if !unitCode.MatchString(in.Department) || !validText(in.Name, 128) {
		return rejected("请选择部门并填写学生姓名。")
	}
	if in.Code != "" && (!validText(in.Code, 48) || strings.IndexFunc(in.Code, unicode.IsSpace) >= 0) {
		return rejected("学号不能超过 48 个字符或包含空白。")
	}
	for _, value := range []string{in.ClassType, in.TargetSchool, in.ServiceStatus} {
		if value != "" && !validText(value, 128) {
			return rejected("班型、目标学校及服务状态各不超过 128 个字符。")
		}
	}
	// The next statement sees the previous submit, including a double-click
	// without a student number. Explicit distinct numbers allow namesakes.
	var dept, major string
	err := tx.QueryRow(ctx, `SELECT d.id::text,coalesce(m.id::text,'') FROM departments d
 LEFT JOIN majors m ON m.department_id=d.id AND m.code=$2 WHERE d.code=$1 AND ($2='' OR m.id IS NOT NULL)
 FOR NO KEY UPDATE OF d`, in.Department, in.Major).Scan(&dept, &major)
	if err != nil {
		return err
	}
	if in.Code == "" {
		var duplicate bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM acq_students WHERE department_id=$1 AND lower(btrim(customer_name))=lower($2))`, dept, in.Name).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate {
			return core.Fail(409, "duplicate", "本部门已有同名学生，请先搜索核对。确为另一人时，请填写不同的学号。")
		}
	}
	sales, err := registrationStaff(ctx, tx, in.SalesID, "sales", dept, major)
	if err != nil {
		return err
	}
	if _, err = registrationStaff(ctx, tx, in.BloggerID, "blogger", dept, major); err != nil {
		return err
	}
	advisor, err := registrationStaff(ctx, tx, in.AdvisorID, "advisor", dept, major)
	if err != nil {
		return err
	}
	var student, code, plan, intake string
	err = tx.QueryRow(ctx, `INSERT INTO acq_students(department_id,customer_name,student_number,sales_id,sales_binding_id,blogger_binding_id)
 VALUES($1,$2,nullif($3,''),nullif($4,'')::uuid,nullif($5,'')::uuid,nullif($6,'')::uuid) RETURNING id::text,student_code`,
		dept, in.Name, in.Code, sales, in.SalesID, in.BloggerID).Scan(&student, &code)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `WITH original AS (
 INSERT INTO acq_plans(lead_id,direct_student_id,department_id,major_id,advisor_id,class_type,target_school,service_status)
 VALUES(gen_random_uuid(),$1,$2,nullif($3,'')::uuid,nullif($4,'')::uuid,$5,$6,$7) RETURNING *)
 INSERT INTO edu_plans(lead_id,student_id,department_id,level,target_school,destination,entry_date,cohort,class_type,major_id,advisor_binding_id,service_status)
 SELECT lead_id,direct_student_id,department_id,level,target_school,destination,entry_date,cohort,class_type,major_id,nullif($8,'')::uuid,service_status
 FROM original RETURNING lead_id::text`, student, dept, major, advisor, in.ClassType, in.TargetSchool, in.ServiceStatus, in.AdvisorID).Scan(&plan)
	if err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `INSERT INTO acq_academic_intakes(direct_student_id,department_id) VALUES($1,$2) RETURNING id::text`, student, dept).Scan(&intake); err != nil {
		return err
	}
	if in.AdvisorID != "" {
		if err = notifyAssignment(ctx, tx, in.AdvisorID, "edu.advisor.assigned", plan); err != nil {
			return err
		}
	}
	if err = summarize(ctx, tx, in.Department+" · "+code+" · "+in.Name); err != nil {
		return err
	}
	if err = core.Audit(ctx, tx, actor, action, "student", student, reason, 1); err != nil {
		return err
	}
	if err = core.Audit(ctx, tx, actor, "edu.plan.create", "edu_plan", plan, reason, 1); err != nil {
		return err
	}
	return core.Audit(ctx, tx, actor, "academic.intake.create", "academic_intake", intake, reason, 1)
}

type assignmentInput struct {
	Department, StudentID, PlanID, TeacherID string
	Kind, Content, Target, Deadline, Status  string
}

func (s *Service) assignment(ctx context.Context, tx pgx.Tx, in assignmentInput, reason string) error {
	_, err := assignDelivery(ctx, tx, in, reason)
	return err
}

func assignDelivery(ctx context.Context, tx pgx.Tx, in assignmentInput, reason string) (string, error) {
	return assignDeliveryAs(ctx, tx, in, reason, core.Actor{}, "system.assignment")
}

func assignDeliveryAs(ctx context.Context, tx pgx.Tx, in assignmentInput, reason string, actor core.Actor, action string) (string, error) {
	if !unitCode.MatchString(in.Department) || !registrationID(in.StudentID) || !registrationID(in.PlanID) || !registrationID(in.TeacherID) {
		return "", rejected("请选择部门、学生、服务计划及教师。")
	}
	in.Content, in.Target = strings.TrimSpace(in.Content), strings.TrimSpace(in.Target)
	if in.Content == "" || utf8.RuneCountInString(in.Content) > 2048 || utf8.RuneCountInString(in.Target) > 2048 || strings.ContainsRune(in.Content, 0) || strings.ContainsRune(in.Target, 0) {
		return "", rejected("请填写交付内容，内容及目标各不超过 2048 个字符。")
	}
	if in.Deadline != "" {
		if _, err := time.Parse(time.DateOnly, in.Deadline); err != nil {
			return "", rejected("请填写有效的截止日期。")
		}
	}
	// Share the plan lock with native service creation. Recheck the precise
	// grant, major and enabled qualification, not the operator's cached roster.
	var dept, code string
	err := tx.QueryRow(ctx, `SELECT d.id::text,s.student_code FROM edu_plans p
 JOIN departments d ON d.id=p.department_id JOIN acq_students s ON s.id=p.student_id AND s.department_id=d.id
 JOIN edu_entry_bindings b ON b.department_id=d.id AND b.role='teacher' AND (b.major_id IS NULL OR b.major_id=p.major_id)
 JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.enabled AND e.kind=$5
 WHERE d.code=$1 AND p.student_id=$2 AND p.lead_id=$3 AND b.id=$4 FOR UPDATE OF p FOR SHARE OF d,b,e`,
		in.Department, in.StudentID, in.PlanID, in.TeacherID, in.Kind).Scan(&dept, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", rejected("请核对本部门服务计划、教师的有效岗位、专业范围及交付资格。")
	}
	if err != nil {
		return "", err
	}
	var initial string
	var approved bool
	err = tx.QueryRow(ctx, `SELECT open_statuses[1],$2=ANY(open_statuses||completed_statuses) FROM edu_current_policy WHERE department_id=$1`, dept, in.Status).Scan(&initial, &approved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if in.Status == "" {
		in.Status = initial // Leave unclassified until the first approved policy.
	} else if !approved || !validText(in.Status, 128) {
		return "", rejected("交付状态必须来自本部门已批准的履约规则。")
	}
	var id string
	err = tx.QueryRow(ctx, `WITH original AS (
 INSERT INTO acq_deliveries(lead_id,position,content,target,deadline,status,notes)
 SELECT $1,coalesce((SELECT max(position) FROM acq_deliveries WHERE lead_id=$1),-1)+1,$2,$3,nullif($4,'')::date,$5,''
 WHERE NOT EXISTS(SELECT FROM edu_services WHERE lead_id=$1 AND teacher_binding_id=$6 AND kind=$7 AND content=$2 AND target=$3 AND deadline IS NOT DISTINCT FROM nullif($4,'')::date)
 RETURNING *) INSERT INTO edu_services(id,lead_id,kind,content,target,deadline,status,notes,teacher_binding_id)
 SELECT id,lead_id,$7,content,target,deadline,status,notes,$6 FROM original RETURNING id::text`,
		in.PlanID, in.Content, in.Target, in.Deadline, in.Status, in.TeacherID, in.Kind).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", core.Fail(409, "duplicate", "此服务计划已有相同的授课任务，请选择已有任务。")
	}
	if err != nil {
		return "", err
	}
	if err = notifyAssignment(ctx, tx, in.TeacherID, "edu.teacher.assigned", id); err != nil {
		return "", err
	}
	if err = summarize(ctx, tx, in.Department+" · "+code+" · "+in.Kind+" · "+in.TeacherID); err != nil {
		return "", err
	}
	return id, core.Audit(ctx, tx, actor, action, "edu_service", id, reason, 1)
}

func notifyAssignment(ctx context.Context, tx pgx.Tx, binding, kind, id string) error {
	tag, err := tx.Exec(ctx, `INSERT INTO inbox_notifications(recipient_id,binding_id,event_key,kind,resource_id)
 SELECT user_id,id,$2::text||':'||$3::uuid::text||':1',$2,$3 FROM edu_entry_bindings WHERE id=$1`, binding, kind, id)
	if err == nil && tag.RowsAffected() != 1 {
		return stale()
	}
	return err
}
