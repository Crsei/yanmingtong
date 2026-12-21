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
		}
		key := [3]string{row.Sheet, v["部门编码"], strings.ToLower(v[keyField])}
		if line := seen[key]; line != 0 {
			issue(keyField, fmt.Sprintf("同部门编号与第 %d 行重复。", line))
		}
		seen[key] = row.Line
		if row.Sheet != "授课" {
			continue
		}
		if !validText(v["课次编号"], 80) {
			issue("课次编号", "课次编号最多 80 字。")
		}
		minutes, _ := strconv.Atoi(v["实际分钟"])
		if minutes < 1 || minutes > 1440 {
			issue("实际分钟", "实际分钟应为 1 至 1440 的整数。")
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
		if v[proofName] == "" && v["录屏或网盘链接"] == "" {
			issue(proofName, "请填写录屏或网盘链接，或提供授课凭证文件名。")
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
			case r.input.Attachments[name] == nil:
				issue(field, "未选择「"+name+"」。请补选同名附件，缺截图可先选「仅导入名单」。")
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
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT id::text FROM edu_services WHERE lead_id=$1 AND teacher_binding_id=$2 AND kind=$3 AND content=$4 LIMIT 2 FOR UPDATE)`, in.PlanID, in.TeacherID, kind, in.Content).Scan(&ids)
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

func (r *importRun) lessonRow(v map[string]string) (string, bool, error) {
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
	source := &lessonImport{reference: strings.ToLower(v["课次编号"])}
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode(v)
	enc.Encode(r.checksums[v[attendanceName]])
	enc.Encode(r.checksums[v[proofName]])
	h.Sum(source.digest[:0])
	summary := fmt.Sprintf("%s · %s · %s（%s） · %s · %s · %s 分钟", v["部门编码"], v["日期"], e.name, v["学号"], v["老师登录标识"], v["类别"], v["实际分钟"])
	if v["课时费（元）"] != "" {
		summary += " · ¥" + v["课时费（元）"]
	}
	var existing []byte
	err = r.tx.QueryRow(r.ctx, `SELECT digest FROM edu_lesson_imports WHERE department_id=$1 AND reference=$2`, e.dept, source.reference).Scan(&existing)
	if err == nil {
		if !bytes.Equal(existing, source.digest[:]) {
			return "", false, rejected("已使用该课次编号，但授课数据或附件不同，不覆盖原课次。请在授课明细中核对并更正。")
		}
		return summary, true, nil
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
	for _, attachment := range []struct {
		key string
		id  *string
	}{{attendanceName, &in.AttendanceFileID}, {proofName, &in.ProofFileID}} {
		name := v[attachment.key]
		if name == "" {
			continue
		}
		r.field = attachment.key
		id, f, err := r.objects.PrepareImport(r.ctx, r.tx, r.actor, e.dept, "lesson_evidence", e.student, name, r.input.Attachments[name])
		if err != nil {
			return "", false, err
		}
		*attachment.id = id
		r.uploads = append(r.uploads, f)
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
