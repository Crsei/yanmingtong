package batch

import (
	"slices"
	"strings"
)

type contentApplication struct {
	student, opportunity, kind, school, stage, at string
}

type contentApplicant struct{ student, opportunity string }

// Match the student-side stage graph, without pretending a staff workbook is a
// submission by the student or attributing a historical event to today's actor.
func contentTransition(from, to string) bool {
	switch from {
	case "":
		return to == "已提交"
	case "已提交":
		return to == "获面试邀请" || to == "已获录取意向" || to == "未通过" || to == "已撤回"
	case "获面试邀请":
		return to == "已面试" || to == "未通过" || to == "已撤回"
	case "已面试":
		return to == "已获录取意向" || to == "未通过" || to == "已撤回"
	}
	return false
}

func (r *run) contentOpportunity(x *row) error {
	id, err := r.contentResource(x.get("机会编号"))
	if err != nil {
		return err
	}
	// An older approved version may have been revised or withdrawn. Its real
	// publication history is sufficient for review only, never a new application.
	var ok bool
	err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM pub_opportunities WHERE id=$1 AND kind=$2 AND school=$3)
 OR EXISTS(SELECT FROM pub_history h JOIN pub_resources p ON p.id=h.resource_id
 JOIN pub_reviews v ON v.id=h.review_id JOIN pub_candidates c ON c.id=v.candidate_id
 JOIN pub_sources s ON s.id=c.source_id AND s.resource_id=p.id
 WHERE p.id=$1 AND p.kind=$2 AND v.school=$3 AND h.action='publish' AND v.decision='approve')`,
		id, contentKinds[x.get("申请类别")], x.get("院校")).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return x.fail("机会编号", "找不到与申请类别、院校一致的已发布招生资讯；拟发布版本不能代替真实机会")
	}
	return nil
}

// 申请编号 identifies a series, not an event's primary key. Load its last
// confirmed stage so a later workbook can reference a prior offer or append a
// transition, but cannot assign the series to another student or opportunity.
func (r *run) contentPriorApplications(apps map[string]contentApplication, owners map[contentApplicant]string) error {
	rows, err := r.tx.Query(r.ctx, `SELECT DISTINCT ON (data->>'申请编号') data->>'申请编号',data->>'学生编号',data->>'机会编号',
 data->>'申请类别',data->>'院校',data->>'阶段',data->>'发生时间'
 FROM batch_rows WHERE department_id=$1 AND sheet='投递阶段'
 ORDER BY data->>'申请编号',data->>'发生时间' DESC,
 CASE data->>'阶段' WHEN '已提交' THEN 1 WHEN '获面试邀请' THEN 2 WHEN '已面试' THEN 3 ELSE 4 END DESC`, r.dept)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var a contentApplication
		if err := rows.Scan(&key, &a.student, &a.opportunity, &a.kind, &a.school, &a.stage, &a.at); err != nil {
			return err
		}
		apps[key] = a
		owners[contentApplicant{a.student, a.opportunity}] = key
	}
	return rows.Err()
}

func (r *run) contentAdmissions() error {
	apps := make(map[string]contentApplication)
	owners := make(map[contentApplicant]string)
	events := r.rows["投递阶段"]
	if len(events) > 0 || len(r.rows["最终去向"]) > 0 {
		if err := r.contentPriorApplications(apps, owners); err != nil {
			return err
		}
	}
	slices.SortStableFunc(events, func(a, b *row) int { return strings.Compare(a.get("发生时间"), b.get("发生时间")) })
	if err := r.archive("投递阶段", func(x *row) error {
		if x.get("发生时间") > x.Meta["数据截至"] {
			return x.fail("发生时间", "投递阶段不能晚于数据截至时点")
		}
		key := x.get("申请编号")
		student, opportunity := x.get("学生编号"), x.get("机会编号")
		applicant := contentApplicant{student, opportunity}
		if _, err := r.id("学生档案", student); err != nil {
			return err
		}
		if owner, ok := owners[applicant]; ok && owner != key {
			return x.fail("申请编号", "同一学生对同一机会不能重复申请")
		}
		prev, exists := apps[key]
		if exists && (prev.student != student || prev.opportunity != opportunity || prev.kind != x.get("申请类别") || prev.school != x.get("院校")) {
			return x.fail("申请编号", "同一申请的学生、机会、类别和院校必须一致")
		}
		if !exists {
			if err := r.contentOpportunity(x); err != nil {
				return err
			}
		}
		if x.get("发生时间") < prev.at || !contentTransition(prev.stage, x.get("阶段")) {
			return x.fail("阶段", "请从已提交开始按实际时间填写允许的阶段变化，不能重复或更改终态")
		}
		apps[key] = contentApplication{student, opportunity, x.get("申请类别"), x.get("院校"), x.get("阶段"), x.get("发生时间")}
		owners[applicant] = key
		return nil
	}); err != nil {
		return err
	}
	if err := r.archive("最终去向", func(x *row) error {
		if _, err := r.id("学生档案", x.get("学生编号")); err != nil {
			return err
		}
		if x.get("确认日期") > x.Meta["数据截至"] {
			return x.fail("确认日期", "确认日期不能晚于数据截至时点")
		}
		if key := x.get("申请编号"); key != "" {
			a, ok := apps[key]
			if !ok || a.student != x.get("学生编号") || a.stage != "已获录取意向" {
				return x.fail("申请编号", "只能关联本人已获录取意向的申请")
			}
			if day, _, _ := strings.Cut(a.at, " "); day > x.get("确认日期") {
				return x.fail("确认日期", "确认日期不得早于录取意向")
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return r.archive("档案操作授权", func(x *row) error {
		if _, err := r.id("学生档案", x.get("学生编号")); err != nil {
			return err
		}
		if !x.instant("生效时间").Before(x.instant("失效时间")) {
			return x.fail("失效时间", "须晚于生效时间")
		}
		_, err := r.actor(x.get("操作人身份号"), "advisor", "academic", "director")
		return err
	})
}
