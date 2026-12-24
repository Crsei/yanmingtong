package administration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/teaching"
)

const (
	attendanceName = "参会时间截图文件名"
	proofName      = "授课凭证文件名"
)

func (r *importRun) checkRows(rows []batch.EntryRow) []batch.Issue {
	var issues []batch.Issue
	used := make(map[string]int)
	logins := make(map[identity.ImportLogin]int)
	names := make(map[string]batch.EntryRow)
	seen := make(map[[3]string]int)
	for _, row := range rows {
		if len(issues) >= 100 {
			break
		}
		issue := func(field, message string) {
			issues = append(issues, batch.Issue{Sheet: row.Sheet, Row: row.Line, Field: field, Message: message})
		}
		v := row.Fields
		if row.Sheet == "员工" {
			key := strings.ToLower(v["姓名"])
			if prior, exists := names[key]; exists {
				if v["登录标识"] == "" || prior.Fields["登录标识"] == "" {
					issue("姓名", fmt.Sprintf("与第 %d 行重名（%s）。请分别填写不同的工号、手机号或邮箱，并在学生和授课表使用对应标识。", prior.Line, v["姓名"]))
				}
			} else {
				names[key] = row
			}
			if v["登录标识"] == "" {
				continue
			}
			login, ok := identity.ImportIdentifier(v["登录标识"])
			if !ok {
				issue("登录标识", "请填写有效的工号、邮箱或手机号。")
			} else if line := logins[login]; line != 0 {
				issue("登录标识", fmt.Sprintf("与第 %d 行是同一登录标识。", line))
			}
			logins[login] = row.Line
			continue
		}
		keyField := "学号"
		switch row.Sheet {
		case "部门与专业":
			keyField = "专业编码"
		case "授课":
			keyField = "课次编号"
			if v[keyField] == "" && v["实际分钟"] != "" {
				// A missing code must survive reordering and evidence supplements.
				key := strings.Join([]string{v["日期"], v["老师登录标识"], v["学号"], v["学生姓名"], v["类别"], v["内容"], v["开始时间"]}, "\x00")
				sum := sha256.Sum256([]byte(key))
				v[keyField] = fmt.Sprintf("AUTO-%x", sum[:12])
			}
		}
		// Non-hourly references without a supplied number use the resolved
		// employee account, not the raw identifier spelling in the worksheet.
		if row.Sheet != "授课" || v[keyField] != "" {
			key := [3]string{row.Sheet, v["部门编码"], strings.ToLower(v[keyField])}
			if line := seen[key]; line != 0 {
				issue(keyField, fmt.Sprintf("同部门编号与第 %d 行重复。", line))
			}
			seen[key] = row.Line
		}
		if row.Sheet != "授课" {
			continue
		}
		if !unitCode.MatchString(v["部门编码"]) {
			issue("部门编码", "请在页面选择默认部门，或在表中填写部门编码。")
		}
		if !validText(v["老师登录标识"], 254) {
			issue("老师登录标识", "请指定默认老师或员工，或按行填写唯一姓名、工号、手机号或邮箱。")
		}
		if !validText(v["类别"], 32) {
			issue("类别", "请填写 1 至 32 个字符的类别，可直接输入自定义名称。")
		}
		if v["课次编号"] != "" && !validText(v["课次编号"], 80) {
			issue("课次编号", "课次编号最多 80 字。")
		}
		minutes, _ := strconv.Atoi(v["实际分钟"])
		if v["实际分钟"] == "" {
			if v["课时费（元）"] == "" || v["时薪（元）"] != "" || v["实际课时"] != "" || v["开始时间"] != "" || v["结束时间"] != "" {
				issue("课时费", "无时长按非课时记录登记，请填写原金额并留空时薪、时间段和课时。")
			}
		} else if minutes < 1 || minutes > 1440 {
			issue("实际分钟", "实际分钟应为 1 至 1440 的整数。")
		} else if v["学生姓名"] == "" {
			issue("学生姓名", "请填写本次授课的学生姓名。")
		} else if v["类别"] == "工资" || v["类别"] == "报销" || v["类别"] == "奖金" {
			issue("类别", "工资、报销和奖金请留空时间段、分钟和课时，只填原金额。")
		}
		if hours := v["实际课时"]; hours != "" {
			hundredths := (minutes*100 + 30) / 60
			want := fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
			if hours != strings.TrimRight(strings.TrimRight(want, "0"), ".") {
				issue("实际课时", "按实际分钟应为 "+want+" 小时，也可留空。")
			}
		}
		if end := v["结束时间"]; end != "" {
			start, err := time.Parse("15:04", v["开始时间"])
			if err != nil || start.Add(time.Duration(minutes)*time.Minute).Format("15:04") != end {
				issue("结束时间", "请同时填写开始时间，起止时间须与实际分钟一致。")
			}
		}
		for _, field := range []string{attendanceName, proofName} {
			name := v[field]
			if name == "" {
				continue
			}
			ext := strings.ToLower(path.Ext(name))
			switch {
			case strings.ContainsAny(name, `/\:`):
				issue(field, "只填写文件名和扩展名，不填路径。")
			case field == attendanceName && ext != ".jpg" && ext != ".jpeg" && ext != ".png":
				issue(field, "参会时间截图仅接受 PNG 或 JPEG。")
			case used[name] != 0:
				issue(field, fmt.Sprintf("文件已用于第 %d 行，请为每份证明单独选择原件。", used[name]))
			case (field == proofName || v["实际分钟"] == "") && r.input.Attachments[name] == nil:
				issue(field, "未选择「"+name+"」。请补选同名附件，不提供时请清空文件名。")
			}
			used[name] = row.Line
		}
		if proof, ok := r.checksums[v[proofName]]; ok && proof == r.checksums[v[attendanceName]] {
			issue(proofName, "授课凭证和参会时间截图不能为同一份文件。")
		}
	}
	for name := range r.input.Attachments {
		if len(issues) >= 100 {
			break
		}
		if used[name] == 0 {
			issues = append(issues, batch.Issue{Sheet: "授课", Field: "授课附件", Message: "表中没有引用「" + name + "」，请核对文件名或移除附件。"})
		}
	}
	return issues
}

type lessonImport struct {
	reference string
	digest    [32]byte
	reused    bool
}

func (src *lessonImport) findTask(ctx context.Context, tx pgx.Tx, in lessonInput, kind string) (string, error) {
	var ids []string
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT id::text FROM edu_services WHERE lead_id=$1 AND teacher_binding_id=$2 AND (kind=$3 OR $3='other') AND content=$4 LIMIT 2 FOR UPDATE)`, in.PlanID, in.TeacherID, kind, in.Content).Scan(&ids)
	if err != nil {
		return "", err
	}
	switch len(ids) {
	case 0:
		return "", nil
	case 1:
		src.reused = true
		return ids[0], nil
	default:
		return "", rejected("有多项同名交付任务，请在「学生与授课」选择具体任务后登记。")
	}
}

// A deferred screenshot is the only mutable part of a submitted row. Keep it
// out of the business fingerprint; the original proof is always bound to it.
func lessonFingerprint(v map[string]string, attendance, proof [32]byte) [32]byte {
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode(v)
	enc.Encode(attendance)
	enc.Encode(proof)
	var digest [32]byte
	h.Sum(digest[:0])
	return digest
}

func (r *importRun) attachLesson(e enrollment, field, name string) (string, error) {
	r.field = field
	id, f, err := r.objects.PrepareImport(r.ctx, r.tx, r.session.Actor, e.dept, "lesson_evidence", e.student, name, r.input.Attachments[name])
	if err != nil {
		return "", err
	}
	r.uploads = append(r.uploads, f)
	return id, nil
}

func (r *importRun) nonHourlyFile(name string) (string, error) {
	a := r.session.Actor
	id, f, err := r.objects.PrepareImport(r.ctx, r.tx, a, a.DepartmentID, "finance_evidence", a.UserID, name, r.input.Attachments[name])
	if err != nil {
		return "", err
	}
	r.uploads = append(r.uploads, f)
	return id, nil
}

func (r *importRun) lessonRow(v map[string]string) (string, bool, error) {
	if v["学号"] == "" {
		r.field = "学生姓名"
		var codes []string
		err := r.tx.QueryRow(r.ctx, `SELECT ARRAY(SELECT s.student_code FROM acq_students s JOIN departments d ON d.id=s.department_id
		 WHERE d.code=$1 AND s.customer_name=$2 LIMIT 2 FOR UPDATE OF s)`, v["部门编码"], v["学生姓名"]).Scan(&codes)
		if err != nil {
			return "", false, err
		}
		if len(codes) != 1 {
			return "", false, rejected("本部门未找到唯一同名学生，请核对学生档案；重名时请填写学号。")
		}
		v["学号"] = codes[0]
	}
	r.field = "学号"
	e, err := r.enrollment(v["部门编码"], v["学号"])
	if err != nil {
		return "", false, err
	}
	if e.student == "" || e.name != v["学生姓名"] {
		return "", false, rejected("部门、学号、学生姓名未匹配，请核对或先填写「学生」。")
	}
	r.remember(e.plan)
	r.field = "老师登录标识"
	teacher, err := r.binding(v["老师登录标识"], "teacher", v["部门编码"], e.major)
	if err != nil {
		return "", false, err
	}
	r.field = "课次编号"
	screenshot := v[attendanceName]
	if screenshot != "" {
		delete(v, attendanceName)
		defer func() { v[attendanceName] = screenshot }()
	}
	photo, supplied := r.checksums[screenshot]
	proof := r.checksums[v[proofName]]
	// A teacher can be referenced by name or by a fixed login. Bind new rows
	// to the resolved assignment so a later namesake cannot inherit a lesson.
	spelling := v["老师登录标识"]
	v["老师登录标识"] = teacher
	source := &lessonImport{reference: strings.ToLower(v["课次编号"]), digest: lessonFingerprint(v, [32]byte{}, proof)}
	v["老师登录标识"] = spelling
	summary := fmt.Sprintf("%s · %s · %s · %s（%s） · %s · %s · %s 分钟", v["课次编号"], v["部门编码"], v["日期"], e.name, v["学号"], v["老师登录标识"], v["类别"], v["实际分钟"])
	if v["课时费（元）"] != "" {
		summary += " · ¥" + v["课时费（元）"]
	}
	if v[proofName] == "" && v["录屏或网盘链接"] == "" {
		summary += " · 授课证明未提供"
	}
	var existing, savedPhoto []byte
	var originalID, originalName string
	var corrected bool
	err = r.tx.QueryRow(r.ctx, `SELECT i.digest,i.lesson_id::text,f.sha256,coalesce(f.filename,''),c.original_id IS NOT NULL
	 FROM edu_lesson_imports i JOIN edu_lesson_facts l ON l.id=i.lesson_id
	 LEFT JOIN edu_lesson_attendance_supplements a ON a.lesson_id=l.id
	 LEFT JOIN private_files f ON f.id=coalesce(l.attendance_file_id,a.file_id)
	 LEFT JOIN edu_lesson_corrections c ON c.original_id=l.id
	 WHERE i.department_id=$1 AND i.reference=$2 FOR NO KEY UPDATE OF l`, e.dept, source.reference).Scan(&existing, &originalID, &savedPhoto, &originalName, &corrected)
	if err == nil {
		r.remember(originalID)
		matches := bytes.Equal(existing, source.digest[:])
		if !matches {
			// Legacy imports stored the original identifier spelling.
			old := lessonFingerprint(v, [32]byte{}, proof)
			matches = bytes.Equal(existing, old[:])
		}
		if !matches && len(savedPhoto) == 32 {
			// Previously imported workbooks included the original filename and
			// digest. Reconstruct them from the immutable file, not user input.
			v[attendanceName] = originalName
			old := lessonFingerprint(v, [32]byte(savedPhoto), proof)
			delete(v, attendanceName)
			matches = bytes.Equal(existing, old[:])
		}
		if !matches || supplied && len(savedPhoto) != 0 && !bytes.Equal(savedPhoto, photo[:]) {
			return "", false, rejected("已使用该课次编号，但授课数据或附件不同，不覆盖原课次。请在授课明细中核对并更正。")
		}
		if corrected {
			return summary + " · 已更正，保留更正结果", true, nil
		}
		if len(savedPhoto) != 0 {
			return summary, true, nil
		}
		if !supplied {
			r.attendance = "pending"
			return summary + " · 参会截图未提供", true, nil
		}
		id, err := r.attachLesson(e, attendanceName, screenshot)
		if err != nil {
			return "", false, err
		}
		if err = r.lessonAttendance(r.ctx, r.tx, lessonAttendanceInput{LessonID: originalID, AttendanceFileID: id}, importReason); err != nil {
			return "", false, err
		}
		r.attendance = "supplemented"
		return summary + " · 仅补交参会截图", false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	minutes, _ := strconv.Atoi(v["实际分钟"])
	in := lessonInput{Department: v["部门编码"], StudentID: e.student, PlanID: e.plan, TeacherID: teacher, source: source,
		HourlyRate: v["时薪（元）"], Fee: v["课时费（元）"], LessonInput: teaching.LessonInput{OccurredOn: v["日期"], Minutes: minutes, Category: v["类别"], Content: v["内容"], ProofURL: v["录屏或网盘链接"]}}
	if v["开始时间"] != "" {
		in.StartedAt = in.OccurredOn + "T" + v["开始时间"] + ":00+08:00"
	}
	if supplied {
		in.AttendanceFileID, err = r.attachLesson(e, attendanceName, screenshot)
		if err != nil {
			return "", false, err
		}
	} else {
		r.attendance = "pending"
		summary += " · 参会截图未提供"
		if screenshot != "" {
			summary += "（" + screenshot + "）"
		}
	}
	if v[proofName] != "" {
		in.ProofFileID, err = r.attachLesson(e, proofName, v[proofName])
		if err != nil {
			return "", false, err
		}
	}
	r.field = "授课记录"
	if err = saveLesson(r.ctx, r.tx, in, importReason, ""); err != nil {
		return "", false, err
	}
	if source.reused {
		summary += " · 复用任务"
	} else {
		summary += " · 新建任务"
	}
	return summary, false, nil
}
