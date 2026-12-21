package administration

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/teaching"
)

type lessonAttendanceInput struct {
	LessonID, AttendanceFileID string
}

// Both the upload dialog and a second workbook pass append evidence to the
// original lesson. Never manufacture a replacement class, progress or fee.
func (s *Service) lessonAttendance(ctx context.Context, tx pgx.Tx, in lessonAttendanceInput, reason string) error {
	if !registrationID(in.LessonID) || !registrationID(in.AttendanceFileID) {
		return rejected("请选择待补证课次并上传参会时间截图。")
	}
	var department, student, reference string
	err := tx.QueryRow(ctx, `SELECT i.department_id::text,l.student_id::text,i.reference
	 FROM edu_lesson_imports i JOIN edu_lesson_facts l ON l.id=i.lesson_id
	 WHERE l.id=$1 AND l.attendance_file_id IS NULL AND l.entry_binding_id IS NOT NULL FOR NO KEY UPDATE OF l`, in.LessonID).Scan(&department, &student, &reference)
	if errors.Is(err, pgx.ErrNoRows) {
		return stale()
	}
	if err != nil {
		return err
	}
	// Recheck after acquiring the same lesson lock as correction and claim creation.
	var open bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_recorded_lessons l WHERE l.id=$1 AND l.attendance_file_id IS NULL
	 AND NOT EXISTS (SELECT FROM fin_claims c WHERE c.kind='lesson' AND c.source_id=l.id))`, in.LessonID).Scan(&open)
	if err != nil {
		return err
	}
	if !open {
		return core.Fail(409, "lesson_locked", "该课次已补证、更正或进入申报，请刷新明细。")
	}
	if err := teaching.CheckAttendance(ctx, tx, department, student, in.AttendanceFileID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO edu_lesson_attendance_supplements(lesson_id,file_id,binding_id)
	 SELECT l.id,f.id,current_setting('ymt.system_binding')::uuid FROM edu_lesson_facts l
	 JOIN private_files f ON f.id=$2 LEFT JOIN private_files p ON p.id=l.proof_file_id
	 WHERE l.id=$1 AND p.sha256 IS DISTINCT FROM f.sha256`, in.LessonID, in.AttendanceFileID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return rejected("授课凭证与参会截图必须是两份不同的文件。")
	}
	if err := summarize(ctx, tx, "补交参会截图 · 课次编号 "+reference); err != nil {
		return err
	}
	if err := core.Audit(ctx, tx, core.Actor{}, "system.lessonAttendance", "lesson", in.LessonID, reason, 1); err != nil {
		return err
	}
	return finance.QueueImportedLesson(ctx, tx, in.LessonID)
}
