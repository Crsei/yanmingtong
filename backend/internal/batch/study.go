package batch

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/teaching"
)

func (r *run) students() error {
	if err := r.each("周跟进", r.studyWeekly); err != nil {
		return err
	}
	if err := r.each("协同问题", r.studyTicket); err != nil {
		return err
	}
	if err := r.studyUpdates("教学进度", "记录时间"); err != nil {
		return err
	}
	if err := r.each("授课记录", r.studyLesson); err != nil {
		return err
	}
	if err := r.studyUpdates("竞赛进度", "实际日期"); err != nil {
		return err
	}
	return r.studyUpdates("专利进度", "发生日期")
}

var studyRisks = map[string]string{"无": "none", "低": "low", "中": "medium", "高": "high"}

func (r *run) studyWeekly(x *row) (string, error) {
	if x.get("联系日期") > x.Meta["数据截至"] {
		return "", x.fail("联系日期", "联系日期不能晚于数据截至时点")
	}
	student, err := r.id("学生档案", x.get("学生编号"))
	if err != nil {
		return "", err
	}
	a, err := r.actor(x.get("学管身份号"), "advisor")
	if err != nil {
		return "", err
	}
	v, err := teaching.RecordWeeklyFollowUp(r.ctx, r.store, a, student, teaching.WeeklyInput{
		OccurredOn: x.get("联系日期"), ContactResult: x.get("联系结果"), Output: x.get("学生产出"),
		Feedback: x.get("学生反馈"), TeacherProgress: x.get("教师阶段"), Issue: x.get("存在问题"),
		RiskLevel: studyRisks[x.get("风险等级")], Risk: x.get("内部风险说明"),
	})
	return v.ID, err
}

// The sheet contains open work only. Resolve mentions from current assignments,
// never from historical names, and never infer a closure from the free text.
func (r *run) studyTicket(x *row) (string, error) {
	if x.get("提出时间") > x.Meta["数据截至"] {
		return "", x.fail("提出时间", "提出时间不能晚于数据截至时点")
	}
	student, err := r.id("学生档案", x.get("学生编号"))
	if err != nil {
		return "", err
	}
	a, err := r.actor(x.get("提出人身份号"), "advisor", "academic", "director")
	if err != nil {
		return "", err
	}
	ids := x.list("交付编号集")
	for i, key := range ids {
		ids[i], err = r.id("交付任务", key)
		if err != nil {
			return "", err
		}
	}
	in := academic.TicketInput{StudentID: student, DeliveryIDs: ids, Source: x.get("来源"), Content: x.get("内部问题说明")}
	if deadline := x.get("处理期限"); deadline != "" {
		in.Deadline = &deadline
	}
	v, err := academic.CreateTicket(r.ctx, r.store, a, in)
	return v.ID, err
}

var studyCategories = map[string]string{
	"作品集": "portfolio", "设计软件": "design_software", "绩点": "gpa", "论文": "paper",
	"专利": "patent", "竞赛": "competition", "其他": "other",
}

func (r *run) studyLesson(x *row) (string, error) {
	if x.get("结束时间") > x.Meta["数据截至"] {
		return "", x.fail("结束时间", "实际授课不能晚于数据截至时点")
	}
	task, err := r.id("交付任务", x.get("交付编号"))
	if err != nil {
		return "", err
	}
	a, err := r.actor(x.get("教师身份号"), "teacher")
	if err != nil {
		return "", err
	}
	progress, err := r.id("教学进度", x.get("进度编号"))
	if err != nil {
		return "", err
	}
	// The facts table stores the teacher's user ID, not their exact binding.
	p, err := r.source("教学进度", x.get("进度编号"))
	if err != nil {
		return "", err
	}
	if p.get("交付编号") != x.get("交付编号") || p.get("教师身份号") != x.get("教师身份号") {
		return "", x.fail("进度编号", "授课与进度必须属于同一交付和同一教师身份")
	}
	in := teaching.LessonInput{
		ProgressID: progress, OccurredOn: x.get("授课日期"), Units: x.get("服务课时"),
		StartedAt: x.instant("开始时间").Format(time.RFC3339), EndedAt: x.instant("结束时间").Format(time.RFC3339),
		Category: studyCategories[x.get("财务类别")], ProofURL: x.get("录屏网址"),
	}
	if x.get("授课证明路径") != "" {
		in.ProofFileID, err = r.attach(x, "授课证明路径", "task_evidence", task, a)
		if err != nil {
			return "", err
		}
	}
	v, err := teaching.RecordTeachingLesson(r.ctx, r.store, a, task, in)
	return v.ID, err
}

// Append chronologically, retaining worksheet order within one date. The ledger
// holds actual dates; command timestamps describe when the facts were recorded.
// A case revised outside the import has a different version and must not be
// overwritten by silently adopting the latest live version.
func (r *run) studyUpdates(sheet, date string) error {
	xs := r.rows[sheet]
	if len(xs) == 0 {
		return nil
	}
	slices.SortStableFunc(xs, func(a, b *row) int { return strings.Compare(a.get(date), b.get(date)) })
	type revision struct {
		last    string
		version int64
	}
	previous := make(map[string]revision)
	rows, err := r.tx.Query(r.ctx, `SELECT data->>'交付编号', max(data->>$3::text), count(*)
 FROM batch_rows WHERE department_id=$1 AND sheet=$2 AND NOT review_only GROUP BY data->>'交付编号'`, r.dept, sheet, date)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var v revision
		if err := rows.Scan(&key, &v.last, &v.version); err != nil {
			return err
		}
		previous[key] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return r.each(sheet, func(x *row) (string, error) {
		if x.get(date) > x.Meta["数据截至"] {
			return "", x.fail(date, "实际进度不能晚于数据截至时点")
		}
		key := x.get("交付编号")
		task, err := r.id("交付任务", key)
		if err != nil {
			return "", err
		}
		prev := previous[key]
		if x.get(date) < prev.last {
			return "", x.fail(date, "不得将早于已导入进度的记录作为最新进度，请先核对历史")
		}
		percent, _ := strconv.Atoi(x.get("进度百分数"))
		if sheet == "教学进度" {
			a, err := r.actor(x.get("教师身份号"), "teacher")
			if err != nil {
				return "", err
			}
			v, err := teaching.RecordTeachingProgress(r.ctx, r.store, a, task, teaching.ProgressInput{
				Percent: percent, Description: x.get("内部说明"), ServiceProgress: x.get("学生可见进度"),
			})
			return v.ID, err
		}
		a, err := r.actor(x.get("填报身份号"), "teacher", "academic")
		if err != nil {
			return "", err
		}
		var v teaching.Receipt
		if sheet == "竞赛进度" {
			v, err = teaching.SetCompetitionProgress(r.ctx, r.store, a, task, teaching.CompetitionInput{
				ExpectedVersion: prev.version, Percent: percent, CompetitionType: x.get("竞赛类型"),
				Registration: x.get("报名情况"), Award: x.get("获奖情况"), Authors: x.list("作者次序"), ResultURL: x.get("成果网址"),
			})
		} else {
			v, err = teaching.SetPatentProgress(r.ctx, r.store, a, task, teaching.PatentInput{
				ExpectedVersion: prev.version, Percent: percent, PatentType: patentTypes[x.get("类型")],
				Goal: patentGoals[x.get("目标")], Path: patentRoutes[x.get("路径")], Status: patentSteps[x.get("实际节点")],
				Holders: x.list("权利人次序"), Inventors: x.list("发明人次序"), ResultURL: x.get("成果网址"),
			})
		}
		if err != nil {
			return "", err
		}
		previous[key] = revision{x.get(date), v.Version}
		return v.ID, nil
	})
}
