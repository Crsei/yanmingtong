package teaching

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/finance"
)

type LessonInput struct {
	OccurredOn       string `json:"occurredOn"`
	StartedAt        string `json:"startedAt,omitempty"`
	EndedAt          string `json:"endedAt,omitempty"`
	Minutes          int    `json:"minutes"`
	ActualHours      string `json:"actualHours,omitempty"`
	ProofPassword    string `json:"proofPassword,omitempty"`
	Category         string `json:"category"`
	Content          string `json:"content"`
	ServiceProgress  string `json:"serviceProgress,omitempty"`
	Percent          *int   `json:"percent,omitempty"`
	ProofURL         string `json:"proofUrl,omitempty"`
	ProofFileID      string `json:"proofFileId,omitempty"`
	AttendanceFileID string `json:"attendanceFileId,omitempty"`
	Remark           string `json:"remark,omitempty"`
}

func lessonCategory(day, label string, minutes int, allowPending bool) (string, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil || date.Year() == 0 || minutes < 0 || minutes > 1440 || (minutes == 0 && !allowPending) {
		return "", core.Fail(422, "invalid_input", "请选择授课日期，并填写 1 至 1440 的上课分钟数。")
	}
	label = strings.TrimSpace(label)
	if label == "" || utf8.RuneCountInString(label) > 40 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "", core.Fail(422, "invalid_input", "请填写 1 至 40 个字符的类别，不能包含换行或控制字符。")
	}
	code := finance.LessonPricingCategory(label)
	if code == "" {
		return "", core.Fail(422, "invalid_input", "工资、报销和奖金请登记为非课时记录，不计授课时长。")
	}
	return code, nil
}

func (in *LessonInput) Prepare(allowPending bool) (string, error) {
	in.Category = strings.TrimSpace(in.Category)
	code, err := lessonCategory(in.OccurredOn, in.Category, in.Minutes, allowPending && in.StartedAt == "" && in.EndedAt == "")
	if err != nil {
		return "", err
	}
	in.Content, in.ServiceProgress = strings.TrimSpace(in.Content), strings.TrimSpace(in.ServiceProgress)
	in.ProofURL, in.Remark = strings.TrimSpace(in.ProofURL), strings.TrimSpace(in.Remark)
	if in.StartedAt != "" || in.EndedAt != "" {
		start, err := time.Parse(time.RFC3339, in.StartedAt)
		if err != nil || start.Format(time.DateOnly) != in.OccurredOn || start.Second() != 0 || start.Nanosecond() != 0 {
			return "", core.Fail(422, "invalid_input", "开始时间应是授课当日的整分钟，且包含当地时区。")
		}
		if in.EndedAt != "" {
			end, err := time.Parse(time.RFC3339, in.EndedAt)
			if err != nil || end.Second() != 0 || end.Nanosecond() != 0 || !end.After(start) || end.Sub(start) > 24*time.Hour {
				return "", core.Fail(422, "invalid_input", "结束时间须为晚于开始时间的整分钟，时间段不超过 24 小时。")
			}
		}
	}
	if in.Content == "" || utf8.RuneCountInString(in.Content) > 2048 || utf8.RuneCountInString(in.ServiceProgress) > 2048 || utf8.RuneCountInString(in.Remark) > 512 {
		return "", core.Fail(422, "invalid_input", "请填写授课内容。内容和进度各限 2048 字，备注限 512 字。")
	}
	if in.Percent != nil && (*in.Percent < 0 || *in.Percent > 100) {
		return "", domain.Invalid("percent")
	}
	if in.AttendanceFileID != "" && strings.EqualFold(in.AttendanceFileID, in.ProofFileID) {
		return "", core.Fail(422, "invalid_input", "授课凭证和参会时间截图不能使用同一份文件。")
	}
	if in.ProofURL != "" {
		u, err := url.Parse(in.ProofURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || utf8.RuneCountInString(in.ProofURL) > 2048 {
			return "", core.Fail(422, "invalid_input", "请填写不带账号密码的 HTTP 或 HTTPS 录屏或网盘链接。")
		}
	}
	return code, nil
}

func requireHourlyDelivery(ctx context.Context, tx pgx.Tx, id, category string) error {
	var project, mismatch bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM fin_delivery_methods WHERE delivery_id=$1 AND method='project'),
    EXISTS(SELECT FROM fin_task_categories WHERE delivery_id=$1 AND templated AND label<>$2)`, id, strings.TrimSpace(category)).Scan(&project, &mismatch); err != nil {
		return err
	}
	if project {
		return domain.Conflict("project_not_lesson", "本交付按项目结算，请登记交付进度，不重复计课时。")
	}
	if mismatch {
		return core.Fail(422, "invalid_input", "请使用该交付物签约时的课程类别。")
	}
	return nil
}
func GetLessonQuote(ctx context.Context, store *domain.Store, a core.Actor, deliveryID, day, label string, minutes int, hours string) (finance.LessonQuote, error) {
	return domain.Run(ctx, store, a, teacher, func(tx pgx.Tx) (finance.LessonQuote, error) {
		code, err := lessonCategory(day, label, minutes, false)
		if err != nil {
			return finance.LessonQuote{}, err
		}
		var allowed bool
		if err = tx.QueryRow(ctx, `SELECT edu_task_access($1,$2)`, deliveryID, a.BindingID).Scan(&allowed); err != nil {
			return finance.LessonQuote{}, err
		}
		if !allowed {
			return finance.LessonQuote{}, domain.NotFound()
		}
		if err = requireHourlyDelivery(ctx, tx, deliveryID, label); err != nil {
			return finance.LessonQuote{}, err
		}
		return finance.QuoteDeliveryLesson(ctx, tx, deliveryID, a.DepartmentID, a.UserID, code, day, hours, strings.TrimSpace(label))
	})
}

func RecordTeachingLesson(ctx context.Context, store *domain.Store, a core.Actor, deliveryID string, in LessonInput) (Receipt, error) {
	return domain.Run(ctx, store, a, teacher, func(tx pgx.Tx) (Receipt, error) {
		code, err := in.Prepare(false)
		if err != nil {
			return Receipt{}, err
		}
		studentID, err := lockTask(ctx, tx, a, deliveryID, "")
		if err != nil {
			return Receipt{}, err
		}
		if in.AttendanceFileID == "" {
			return Receipt{}, core.Fail(422, "invalid_input", "请上传参会时间截图。")
		}
		if in.ProofPassword != "" && (in.ProofURL == "" || strings.TrimSpace(in.ProofPassword) == "" || utf8.RuneCountInString(in.ProofPassword) > 128 || strings.IndexFunc(in.ProofPassword, unicode.IsControl) >= 0) {
			return Receipt{}, core.Fail(422, "invalid_input", "录屏密码需要对应的链接，最多 128 个字符，不能仅含空格或包含控制字符。")
		}
		quote, err := finance.QuoteDeliveryLesson(ctx, tx, deliveryID, a.DepartmentID, a.UserID, code, in.OccurredOn, in.ActualHours, in.Category)
		if err != nil {
			return Receipt{}, err
		}
		lesson, err := in.Save(ctx, tx, LessonSource{StudentID: studentID, DeliveryID: deliveryID, DepartmentID: a.DepartmentID, TeacherID: a.UserID, TeacherBinding: a.BindingID, Quote: &quote})
		if err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: lesson, Version: 1}, domain.Audit(ctx, tx, a, "teaching.lesson.create", "lesson", lesson, "", 1)
	})
}

// Constructed only after the caller has locked the authorized delivery. An
// administrator supplies original evidence amounts, never a payroll approval.
type LessonSource struct {
	DepartmentID, StudentID, DeliveryID, TeacherID, TeacherBinding string
	HourlyRate, Fee, Units, Replaces                               string
	Quote                                                          *finance.LessonQuote
}

// Supplemental evidence follows the same uploader, purpose, student, file
// type and single-use rules as the screenshot provided at registration.
func CheckAttendance(ctx context.Context, tx pgx.Tx, department, student, file string) error {
	return (LessonInput{AttendanceFileID: file}).checkFiles(ctx, tx, LessonSource{DepartmentID: department, StudentID: student})
}

func (in LessonInput) checkFiles(ctx context.Context, tx pgx.Tx, s LessonSource) error {
	purpose, resource := "task_evidence", s.DeliveryID
	if s.TeacherBinding == "" {
		purpose, resource = "lesson_evidence", s.StudentID
	}
	expected := 0
	if in.AttendanceFileID != "" {
		expected++
	}
	if in.ProofFileID != "" {
		expected++
	}
	if expected == 0 {
		return nil
	}
	var n int
	var image bool
	err := tx.QueryRow(ctx, `SELECT count(*),coalesce(bool_or(id=nullif($1,'')::uuid AND content_type IN ('image/png','image/jpeg')),false) FROM (
		SELECT f.id,f.content_type FROM private_files f JOIN file_upload_keys k USING(id)
		WHERE k.binding_id=coalesce(nullif($3,''),nullif(current_setting('ymt.system_binding',true),''))::uuid
		AND f.verified_department_id=$4 AND f.purpose=$5 AND f.workflow_resource_id=$6
		AND f.id IN (nullif($1,'')::uuid,nullif($2,'')::uuid) ORDER BY f.id FOR UPDATE OF f
	) verified`, in.AttendanceFileID, in.ProofFileID, s.TeacherBinding, s.DepartmentID, purpose, resource).Scan(&n, &image)
	if err != nil {
		return err
	}
	if n != expected {
		if s.TeacherBinding != "" {
			return domain.NotFound()
		}
		return core.Fail(422, "invalid_input", "请使用本人为该学生上传并验证成功的凭证。")
	}
	if in.AttendanceFileID != "" && !image {
		return core.Fail(422, "invalid_input", "参会时间截图仅接受 PNG 或 JPEG。")
	}
	var used bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_lesson_facts
		WHERE attendance_file_id IN (nullif($1,'')::uuid,nullif($2,'')::uuid) OR proof_file_id IN (nullif($1,'')::uuid,nullif($2,'')::uuid))
		OR EXISTS(SELECT FROM edu_lesson_attendance_supplements WHERE file_id IN (nullif($1,'')::uuid,nullif($2,'')::uuid))`, in.AttendanceFileID, in.ProofFileID).Scan(&used)
	if used {
		return domain.Conflict("duplicate", "本次上传的凭证已关联授课记录，请先核对记录。")
	}
	return err
}

// Both paths commit the lesson and its progress together. Never multiply a
// rounded hour display by a rate, and never invent a clock time for a date.
func (in LessonInput) Save(ctx context.Context, tx pgx.Tx, s LessonSource) (string, error) {
	if err := requireHourlyDelivery(ctx, tx, s.DeliveryID, in.Category); err != nil {
		return "", err
	}
	if err := in.checkFiles(ctx, tx, s); err != nil {
		return "", err
	}
	// Two tasks (even two plans) of the same student may be open in separate tabs.
	if _, err := tx.Exec(ctx, `SELECT id FROM acq_students WHERE id=$1 FOR NO KEY UPDATE`, s.StudentID); err != nil {
		return "", err
	}
	var duplicate bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_admin_lessons l JOIN edu_progress_facts p ON p.id=l.progress_id
		WHERE l.student_id=$1 AND l.teacher_id=$2 AND l.occurred_on=$3 AND (l.minutes=$4 OR l.minutes IS NULL OR $4=0) AND l.category=$5 AND p.description=$6
		AND l.started_at IS NOT DISTINCT FROM NULLIF($7,'')::timestamptz AND coalesce(l.entry_category,$8)=$8
		AND l.id IS DISTINCT FROM nullif($9,'')::uuid)`, s.StudentID, s.TeacherID, in.OccurredOn, in.Minutes, finance.LessonPricingCategory(in.Category), in.Content, in.StartedAt, in.Category, s.Replaces).Scan(&duplicate)
	if err != nil {
		return "", err
	}
	if duplicate {
		return "", domain.Conflict("duplicate", "已有相同的授课记录。如为同日另一节课，请核对并填写实际开始时间。")
	}
	var lesson string
	err = tx.QueryRow(ctx, `WITH input AS (
		SELECT NULLIF($5,'')::timestamptz started,NULLIF($6::int,0) minutes,NULLIF($14,'')::numeric rate,NULLIF($15,'')::numeric fee,$18::jsonb quote
	), progress AS (
		INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress)
		SELECT $1,$3,coalesce($8::int,(SELECT percent FROM edu_progress_facts WHERE delivery_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1),0),$9,coalesce(nullif($10,''),$9)
		FROM input WHERE minutes IS NULL OR rate IS NULL OR fee IS NULL OR fee=round(rate*minutes/60,2) RETURNING id
	)
	INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,
		proof_file_id,proof_url,attendance_file_id,entry_hourly_rate,entry_fee,entry_category,entry_binding_id,recorded_by_teacher,teacher_quote,teacher_note,proof_password)
	SELECT $1,$2,$3,$4,started,coalesce(nullif($20,'')::timestamptz,started+minutes*interval '1 minute'),minutes,
		coalesce((quote->>'units')::numeric,nullif($21,'')::numeric,trunc(minutes::numeric/60,8)),$7,progress.id,
		nullif($11,'')::uuid,nullif($12,''),nullif($13,'')::uuid,rate,coalesce(fee,round(rate*minutes/60,2)),$16,nullif(current_setting('ymt.system_binding',true),'')::uuid,
		nullif($17,'')::uuid,quote,nullif($19,''),nullif($22,'') FROM input CROSS JOIN progress RETURNING id::text`, s.DeliveryID, s.StudentID, s.TeacherID, in.OccurredOn, in.StartedAt, in.Minutes, finance.LessonPricingCategory(in.Category), in.Percent, in.Content, in.ServiceProgress, in.ProofFileID, in.ProofURL, in.AttendanceFileID, s.HourlyRate, s.Fee, in.Category, s.TeacherBinding, s.Quote, in.Remark, in.EndedAt, s.Units, in.ProofPassword).Scan(&lesson)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", core.Fail(422, "invalid_input", "课时费与时薪按实际分钟折算的金额不符，请核对或只填原始课时费。")
	}
	return lesson, err
}
