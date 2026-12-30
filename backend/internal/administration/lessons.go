package administration

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/teaching"
)

type lessonInput struct {
	teaching.LessonInput
	Department, StudentID, PlanID, TeacherID, DeliveryID string
	HourlyRate, Fee, Units                               string
	source                                               *lessonImport
}

type lessonCorrectionInput struct {
	lessonInput
	OriginalID string
}

var entryAmount = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)
var entryUnits = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,2})?$`)

func (s *Service) lesson(ctx context.Context, tx pgx.Tx, in lessonInput, reason string) error {
	return saveLesson(ctx, tx, in, reason, "")
}

func (s *Service) lessonCorrection(ctx context.Context, tx pgx.Tx, in lessonCorrectionInput, reason string) error {
	if !registrationID(in.OriginalID) || !registrationID(in.DeliveryID) {
		return rejected("请选择要更正的原课次和任务。")
	}
	return saveLesson(ctx, tx, in.lessonInput, reason, in.OriginalID)
}

func saveLesson(ctx context.Context, tx pgx.Tx, in lessonInput, reason, original string) error {
	category, err := in.Prepare(original == "" && in.Units == "")
	if err != nil {
		return err
	}
	if in.ActualHours != "" || in.ProofPassword != "" {
		return rejected("教师本人登记字段不能由管理员代填。")
	}
	if in.Remark != "" {
		return rejected("教师本人备注不能由管理员代填。")
	}
	if in.HourlyRate != "" && (!entryAmount.MatchString(in.HourlyRate) || strings.Trim(in.HourlyRate, "0.") == "") || in.Fee != "" && !entryAmount.MatchString(in.Fee) {
		return rejected("时薪须大于零，课时费不得为负，金额最多保留两位小数。")
	}
	if in.Units != "" && (!entryUnits.MatchString(in.Units) || strings.Trim(in.Units, "0.") == "") {
		return rejected("实际课时须为正数，整数部分最多四位，小数最多两位。")
	}
	kind := category
	if kind == "gpa" || kind == "design_software" {
		kind = "other"
	}
	var dept string
	err = tx.QueryRow(ctx, `SELECT p.department_id::text FROM edu_plans p JOIN departments d ON d.id=p.department_id
		WHERE d.code=$1 AND p.student_id=$2 AND p.lead_id=$3 FOR UPDATE OF p`, in.Department, in.StudentID, in.PlanID).Scan(&dept)
	if err != nil {
		return err
	}
	if in.source != nil {
		in.DeliveryID, err = in.source.findTask(ctx, tx, in, kind)
		if err != nil {
			return err
		}
	}
	if in.DeliveryID == "" {
		in.DeliveryID, err = assignDelivery(ctx, tx, assignmentInput{Department: in.Department, StudentID: in.StudentID, PlanID: in.PlanID,
			TeacherID: in.TeacherID, Kind: kind, Content: in.Content}, reason)
		if err != nil {
			return err
		}
	}
	var teacher string
	err = tx.QueryRow(ctx, `SELECT b.user_id::text FROM edu_services d
		JOIN role_bindings b ON b.id=d.teacher_binding_id JOIN users u ON u.id=b.user_id AND u.disabled_at IS NULL
		JOIN edu_teacher_eligibility e ON e.binding_id=b.id AND e.kind=d.kind AND e.enabled
		WHERE d.id=$1 AND d.lead_id=$2 AND b.id=$3 AND ($5 OR d.kind=$4 OR $4='other')
		AND EXISTS(SELECT FROM edu_entry_bindings active WHERE active.id=b.id)
		AND edu_task_access(d.id,b.id) FOR UPDATE OF d FOR SHARE OF b,u,e`, in.DeliveryID, in.PlanID, in.TeacherID, kind, original != "").Scan(&teacher)
	if errors.Is(err, pgx.ErrNoRows) {
		return rejected("请核对该学生的任务、当前授课老师、所属专业和授课资格。")
	}
	if err != nil {
		return err
	}
	if original != "" {
		var locked string
		err = tx.QueryRow(ctx, `SELECT id::text FROM edu_lesson_facts WHERE id=$1 AND student_id=$2 AND delivery_id=$3 AND teacher_id=$4
			AND entry_category IS NOT NULL FOR NO KEY UPDATE`, original, in.StudentID, in.DeliveryID, teacher).Scan(&locked)
		if err != nil {
			return err
		}
		var frozen bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM fin_claims WHERE kind='lesson' AND source_id=$1)
			OR EXISTS(SELECT FROM edu_lesson_corrections WHERE original_id=$1)`, original).Scan(&frozen)
		if err != nil {
			return err
		}
		if frozen {
			return core.Fail(409, "lesson_locked", "原课次已更正或已进入费用申报，不可再次更正。已申报费用请走财务复核流程。")
		}
	}
	lesson, err := in.Save(ctx, tx, teaching.LessonSource{DepartmentID: dept, StudentID: in.StudentID, TeacherID: teacher, DeliveryID: in.DeliveryID, HourlyRate: in.HourlyRate, Fee: in.Fee, Units: in.Units, Replaces: original})
	if err != nil {
		return err
	}
	action := "system.lesson"
	summary := in.Department + " · " + in.OccurredOn + " · " + in.Category + " · "
	if in.Minutes == 0 {
		summary += "待补时长"
	} else {
		summary += strconv.Itoa(in.Minutes) + " 分钟"
	}
	if in.source != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO edu_lesson_imports(department_id,reference,digest,lesson_id) VALUES($1,$2,$3,$4)`, dept, in.source.reference, in.source.digest[:], lesson); err != nil {
			return err
		}
		summary += " · 课次编号 " + in.source.reference
	}
	if original != "" {
		_, err = tx.Exec(ctx, `INSERT INTO edu_lesson_corrections(original_id,replacement_id,binding_id,reason) VALUES($1,$2,current_setting('ymt.system_binding')::uuid,$3)`, original, lesson, reason)
		if err != nil {
			return err
		}
		action = "system.lessonCorrection"
		summary += " · 原课次 " + original
	}
	if in.Minutes > 0 && (in.source != nil || original != "") {
		if err := finance.QueueImportedLesson(ctx, tx, lesson); err != nil {
			return err
		}
	}
	if err = summarize(ctx, tx, summary); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, action, "lesson", lesson, reason, 1)
}

type lessonDurationInput struct {
	LessonID string
	Minutes  int
	Units    string
}

// Append once to the original lesson so its evidence, progress and import key
// stay attached. Competing corrections and claims use the same fact lock.
func (s *Service) lessonDuration(ctx context.Context, tx pgx.Tx, in lessonDurationInput, reason string) error {
	if !registrationID(in.LessonID) || in.Minutes < 1 || in.Minutes > 1440 {
		return rejected("请选择待补课次，并填写 1 至 1440 的整数分钟。")
	}
	if in.Units != "" && (!entryUnits.MatchString(in.Units) || strings.Trim(in.Units, "0.") == "") {
		return rejected("实际课时须为正数，整数部分最多四位，小数最多两位。")
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM edu_lesson_facts WHERE id=$1 AND minutes IS NULL FOR NO KEY UPDATE`, in.LessonID).Scan(&id)
	if err != nil {
		return err
	}
	var matches bool
	err = tx.QueryRow(ctx, `SELECT entry_hourly_rate IS NULL OR entry_fee IS NULL OR entry_fee=round(entry_hourly_rate*$2::int/60,2)
		FROM edu_admin_lessons WHERE id=$1 AND minutes IS NULL`, id, in.Minutes).Scan(&matches)
	if err != nil {
		return err
	}
	if !matches {
		return rejected("补录时长与原时薪、课时费不符，请核对后更正课次。")
	}
	_, err = tx.Exec(ctx, `INSERT INTO edu_lesson_durations(lesson_id,minutes,units,binding_id)
		VALUES($1,$2::int,coalesce(nullif($3,'')::numeric,trunc($2::numeric/60,8)),current_setting('ymt.system_binding')::uuid)`, id, in.Minutes, in.Units)
	if err != nil {
		return err
	}
	if err = summarize(ctx, tx, "补录授课时长 · "+strconv.Itoa(in.Minutes)+" 分钟"); err != nil {
		return err
	}
	if err = core.Audit(ctx, tx, core.Actor{}, "system.lessonDuration", "lesson", id, reason, 1); err != nil {
		return err
	}
	return finance.QueueImportedLesson(ctx, tx, id)
}

func lessonRows(ctx context.Context, tx pgx.Tx, q url.Values, department string) ([]json.RawMessage, error) {
	student := q.Get("studentId")
	if student != "" && !registrationID(student) {
		return nil, rejected("请选择有效的学生。")
	}
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 32)
	if !unitCode.MatchString(department) || offset < 0 || (err != nil && q.Get("offset") != "") {
		return nil, rejected("请选择部门并核对页码。")
	}
	rows, err := tx.Query(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object(
		'id',l.id,'studentId',l.student_id,'studentName',s.customer_name,'studentCode',s.student_code,'planId',v.lead_id,'deliveryId',l.delivery_id,
		'teacherName',t.display_name,'teacherId',CASE WHEN l.entry_category IS NOT NULL THEN v.teacher_binding_id END,
		'category',coalesce(l.entry_category,CASE l.category WHEN 'paper' THEN '论文' WHEN 'portfolio' THEN '作品集' WHEN 'competition' THEN '竞赛'
			WHEN 'patent' THEN '专利' WHEN 'gpa' THEN '绩点辅导' WHEN 'design_software' THEN '设计软件' ELSE '其他' END),
		'content',CASE WHEN l.entry_category IS NULL THEN p.service_progress ELSE p.description END,'serviceProgress',p.service_progress,
		'occurredOn',l.occurred_on,'startedAt',l.started_at,'endedAt',l.ended_at,'minutes',l.minutes,'units',round(l.units,2)::text,
		'fee',l.entry_fee::text,'hourlyRate',l.entry_hourly_rate::text,'proofUrl',CASE WHEN l.entry_category IS NOT NULL THEN l.proof_url END,'quote',l.teacher_quote,
		'attendancePending',l.entry_category IS NOT NULL AND l.attendance_file_id IS NULL,'imported',i.lesson_id IS NOT NULL,'legacy',l.entry_category IS NULL,
		'claimState',c.state,'claimAmount',c.amount::text,'claimCurrency',c.currency,
		'proofFileId',CASE WHEN l.entry_binding_id IS NOT NULL THEN l.proof_file_id END,
		'attendanceFileId',CASE WHEN l.entry_binding_id IS NOT NULL THEN l.attendance_file_id END,
		'correctedFrom',r.original_id,'claimed',c.id IS NOT NULL))
		FROM edu_admin_lessons l JOIN edu_progress_facts p ON p.id=l.progress_id JOIN users t ON t.id=l.teacher_id
		JOIN acq_students s ON s.id=l.student_id JOIN departments d ON d.id=s.department_id
		LEFT JOIN edu_delivery_scope v ON v.id=l.delivery_id AND v.teacher_id=l.teacher_id AND v.student_id=s.id
		LEFT JOIN edu_lesson_corrections r ON r.replacement_id=l.id
		LEFT JOIN edu_current_lesson_imports i ON i.lesson_id=l.id AND i.department_id=d.id
		LEFT JOIN fin_fact_balances c ON c.kind='lesson' AND c.source_id=l.id AND c.department_id=d.id AND c.student_id=l.student_id
		WHERE d.code=$1 AND (l.entry_category IS NOT NULL OR $4<>'') AND ($4='' OR l.student_id=nullif($4,'')::uuid)
		AND ($2='' OR strpos(lower(concat_ws(' ',s.customer_name,s.student_code,t.display_name,
			CASE WHEN l.entry_category IS NULL THEN p.service_progress ELSE p.description END,l.entry_category)),lower($2))>0)
		ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC LIMIT 31 OFFSET $3`, department, strings.TrimSpace(q.Get("q")), offset, student)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
