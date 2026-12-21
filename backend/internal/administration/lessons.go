package administration

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type lessonInput struct {
	Department, StudentID, PlanID, TeacherID, DeliveryID string
	OccurredOn, StartedAt, Category, Content             string
	ServiceProgress, HourlyRate, Fee                     string
	ProofURL, ProofFileID, AttendanceFileID              string
	Minutes                                              int
	Percent                                              *int
}

// The department's original category is retained even when several course
// names map to the same teaching task or finance policy category.
var lessonKinds = map[string]string{
	"作品集": "portfolio", "论文": "paper", "专利": "patent", "竞赛": "competition",
	"绩点辅导": "gpa", "设计软件": "design_software", "夏令营预推免": "other",
	"试听课": "other", "南网": "other", "英语课": "other", "其他": "other",
}

var entryAmount = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)

func (in lessonInput) validate() error {
	date, err := time.Parse(time.DateOnly, in.OccurredOn)
	if err != nil || date.Year() == 0 || in.Minutes < 1 || in.Minutes > 1440 {
		return rejected("请选择授课日期，并填写 1 至 1440 的实际分钟数。")
	}
	if in.StartedAt != "" {
		start, err := time.Parse(time.RFC3339, in.StartedAt)
		if err != nil || start.Format(time.DateOnly) != in.OccurredOn {
			return rejected("开始时间应在本次授课日期内，并包含时区。")
		}
	}
	if lessonKinds[in.Category] == "" || in.Content == "" || utf8.RuneCountInString(in.Content) > 2048 || utf8.RuneCountInString(in.ServiceProgress) > 2048 {
		return rejected("请选择授课类别并填写课程内容，内容与服务进展均不得超过 2048 字。")
	}
	if in.Percent != nil && (*in.Percent < 0 || *in.Percent > 100) {
		return rejected("进度须介于 0% 和 100% 之间。")
	}
	if in.HourlyRate != "" && (!entryAmount.MatchString(in.HourlyRate) || strings.Trim(in.HourlyRate, "0.") == "") || in.Fee != "" && !entryAmount.MatchString(in.Fee) {
		return rejected("时薪须大于零，课时费不得为负，金额最多保留两位小数。")
	}
	if in.ProofURL == "" && in.ProofFileID == "" || in.AttendanceFileID == "" || in.ProofFileID == in.AttendanceFileID {
		return rejected("请提供录屏链接或授课凭证，并单独上传参会时间截图。")
	}
	if in.ProofURL != "" {
		u, err := url.Parse(in.ProofURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || !validText(in.ProofURL, 2048) {
			return rejected("请填写不带账号密码的 HTTP 或 HTTPS 录屏或网盘链接。")
		}
	}
	return nil
}

// Files are owned by the real logged-in operator and scoped to one student.
// An attendance screenshot must never become another task's shareable proof.
func (in lessonInput) checkEvidence(ctx context.Context, tx pgx.Tx, dept string) error {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM (
		SELECT f.id FROM private_files f JOIN file_upload_keys k USING(id)
		WHERE k.binding_id=current_setting('ymt.system_binding')::uuid
		AND f.verified_department_id=$1 AND f.purpose='lesson_evidence' AND f.workflow_resource_id=$2
		AND ((f.id=$3 AND f.content_type IN ('image/png','image/jpeg')) OR f.id=NULLIF($4,'')::uuid)
		ORDER BY f.id FOR UPDATE OF f) verified`, dept, in.StudentID, in.AttendanceFileID, in.ProofFileID).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 || (in.ProofFileID != "" && n != 2) {
		return rejected("凭证必须是本人为该学生上传并验证成功的文件，参会截图仅接受 PNG 或 JPEG。")
	}
	var used bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_lesson_facts
		WHERE attendance_file_id IN ($1,NULLIF($2,'')::uuid) OR proof_file_id IN ($1,NULLIF($2,'')::uuid))`, in.AttendanceFileID, in.ProofFileID).Scan(&used)
	if used {
		return core.Fail(409, "duplicate", "本次上传的凭证已关联授课记录，请先核对记录。")
	}
	return err
}

func (s *Service) lesson(ctx context.Context, tx pgx.Tx, in lessonInput, reason string) error {
	in.Content, in.ServiceProgress, in.ProofURL = strings.TrimSpace(in.Content), strings.TrimSpace(in.ServiceProgress), strings.TrimSpace(in.ProofURL)
	if err := in.validate(); err != nil {
		return err
	}
	category := lessonKinds[in.Category]
	kind := category
	if kind == "gpa" || kind == "design_software" {
		kind = "other"
	}
	// Serialize the task selection and duplicate check for the same plan.
	var dept string
	err := tx.QueryRow(ctx, `SELECT p.department_id::text FROM edu_plans p JOIN departments d ON d.id=p.department_id
		WHERE d.code=$1 AND p.student_id=$2 AND p.lead_id=$3 FOR UPDATE OF p`, in.Department, in.StudentID, in.PlanID).Scan(&dept)
	if err != nil {
		return err
	}
	if err := in.checkEvidence(ctx, tx, dept); err != nil {
		return err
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
		WHERE d.id=$1 AND d.lead_id=$2 AND b.id=$3 AND (d.kind=$4 OR ($5='其他' AND d.kind IN ('writing','interview')))
		AND EXISTS(SELECT FROM edu_entry_bindings active WHERE active.id=b.id)
		AND edu_task_access(d.id,b.id) FOR UPDATE OF d FOR SHARE OF b,u,e`, in.DeliveryID, in.PlanID, in.TeacherID, kind, in.Category).Scan(&teacher)
	if errors.Is(err, pgx.ErrNoRows) {
		return rejected("请核对该学生的任务、当前授课老师、所属专业和授课资格。")
	}
	if err != nil {
		return err
	}
	var duplicate bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_lesson_facts l JOIN edu_progress_facts p ON p.id=l.progress_id
		WHERE l.student_id=$1 AND l.teacher_id=$2 AND l.occurred_on=$3 AND l.minutes=$4 AND l.category=$5 AND p.description=$6
		AND l.started_at IS NOT DISTINCT FROM NULLIF($7,'')::timestamptz AND coalesce(l.entry_category,$8)=$8)`,
		in.StudentID, teacher, in.OccurredOn, in.Minutes, category, in.Content, in.StartedAt, in.Category).Scan(&duplicate)
	if err != nil {
		return err
	}
	if duplicate {
		return core.Fail(409, "duplicate", "已有相同的授课记录。如为同日另一节课，请核对并填写实际开始时间。")
	}
	// Capture the original evidence, not a salary claim. Use integer minutes
	// for money; rounded display hours must never enter the multiplication.
	var lesson string
	err = tx.QueryRow(ctx, `WITH input AS (
		SELECT NULLIF($5,'')::timestamptz started, $6::int minutes, NULLIF($14,'')::numeric rate, NULLIF($15,'')::numeric fee
	), progress AS (
		INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress)
		SELECT $1,$3,coalesce($8::int,(SELECT percent FROM edu_progress_facts WHERE delivery_id=$1 ORDER BY created_at DESC,id LIMIT 1),0),$9,coalesce(nullif($10,''),$9)
		FROM input WHERE rate IS NULL OR fee IS NULL OR fee=round(rate*minutes/60,2) RETURNING id
	)
	INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,
		proof_file_id,proof_url,attendance_file_id,entry_hourly_rate,entry_fee,entry_category,entry_binding_id)
	SELECT $1,$2,$3,$4,started,started+minutes*interval '1 minute',minutes,trunc(minutes::numeric/60,8),$7,progress.id,
		nullif($11,'')::uuid,nullif($12,''),$13,rate,coalesce(fee,round(rate*minutes/60,2)),$16,current_setting('ymt.system_binding')::uuid
	FROM input CROSS JOIN progress RETURNING id::text`, in.DeliveryID, in.StudentID, teacher, in.OccurredOn, in.StartedAt, in.Minutes, category,
		in.Percent, in.Content, in.ServiceProgress, in.ProofFileID, in.ProofURL, in.AttendanceFileID, in.HourlyRate, in.Fee, in.Category).Scan(&lesson)
	if errors.Is(err, pgx.ErrNoRows) {
		return rejected("课时费与时薪按实际分钟折算的金额不符，请核对或只填原始课时费。")
	}
	if err != nil {
		return err
	}
	if err = summarize(ctx, tx, in.Department+" · "+in.OccurredOn+" · "+in.Category+" · "+strconv.Itoa(in.Minutes)+" 分钟"); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "system.lesson", "lesson", lesson, reason, 1)
}

func lessonRows(ctx context.Context, tx pgx.Tx, q url.Values) ([]json.RawMessage, error) {
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 32)
	if !unitCode.MatchString(q.Get("department")) || offset < 0 || (err != nil && q.Get("offset") != "") {
		return nil, rejected("请选择部门并核对页码。")
	}
	rows, err := tx.Query(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object(
		'id',l.id,'studentName',s.customer_name,'teacherName',t.display_name,'category',l.entry_category,'content',p.description,
		'occurredOn',l.occurred_on,'startedAt',l.started_at,'endedAt',l.ended_at,'minutes',l.minutes,'units',round(l.minutes::numeric/60,2)::text,
		'hourlyRate',l.entry_hourly_rate::text,'fee',l.entry_fee::text,'proofFileId',l.proof_file_id,'proofUrl',l.proof_url,'attendanceFileId',l.attendance_file_id))
		FROM edu_lesson_facts l JOIN edu_progress_facts p ON p.id=l.progress_id JOIN users t ON t.id=l.teacher_id
		JOIN acq_students s ON s.id=l.student_id JOIN departments d ON d.id=s.department_id
		WHERE l.entry_binding_id IS NOT NULL AND d.code=$1 AND ($2='' OR strpos(lower(concat_ws(' ',s.customer_name,t.display_name,p.description,l.entry_category)),lower($2))>0)
		ORDER BY l.occurred_on DESC,l.created_at DESC,l.id DESC LIMIT 31 OFFSET $3`, q.Get("department"), strings.TrimSpace(q.Get("q")), offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
