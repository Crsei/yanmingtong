package batch

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

func (r *run) orgAcademicRules() error {
	// Sheets have no ordering requirement, but publication is append-only.
	slices.SortFunc(r.rows["统计规则"], func(a, b *row) int {
		av, _ := strconv.ParseInt(a.get("版本号"), 10, 64)
		bv, _ := strconv.ParseInt(b.get("版本号"), 10, 64)
		return cmp.Compare(av, bv)
	})
	if err := r.each("统计规则", r.orgPolicy); err != nil {
		return err
	}
	// Both operator procedures can upsert. Serialize the existence checks
	// with operator writes too, so a concurrent approval cannot be replaced.
	if len(r.rows["教师资格"]) > 0 {
		if _, err := r.tx.Exec(r.ctx, `LOCK TABLE edu_teacher_eligibility IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
	}
	if err := r.each("教师资格", func(x *row) (string, error) {
		if err := orgApproval(x, "审批依据"); err != nil {
			return "", err
		}
		a, err := r.actor(x.get("教师身份号"), "teacher")
		if err != nil {
			return "", err
		}
		kind := taskKinds[x.get("授课类别")]
		var exists bool
		err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM edu_teacher_eligibility WHERE binding_id=$1::uuid AND kind=$2)`, a.BindingID, kind).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists {
			return "", x.fail("授课类别", "已有该教师资格，变更或停用须单独审批办理")
		}
		_, err = r.tx.Exec(r.ctx, `CALL edu_set_teacher_eligibility($1::uuid,$2::text,$3::boolean,$4::text)`, a.BindingID, kind, x.yes("是否启用"), x.get("审批依据"))
		return a.BindingID, err
	}); err != nil {
		return err
	}
	if len(r.rows["专利节点许可"]) > 0 {
		if _, err := r.tx.Exec(r.ctx, `LOCK TABLE edu_patent_transitions IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
	}
	return r.each("专利节点许可", func(x *row) (string, error) {
		if err := orgApproval(x, "审批依据"); err != nil {
			return "", err
		}
		typ, goal, path := patentTypes[x.get("类型")], patentGoals[x.get("目标")], patentRoutes[x.get("路径")]
		from, to := patentSteps[x.get("原节点")], patentSteps[x.get("新节点")]
		if (from == "fee_reduced" && path != "personal") || (from == "school_complete" && path != "school") {
			return "", x.fail("原节点", "起始节点与申请路径不符")
		}
		if from == to || (to != "accepted" && to != "published" && to != "granted") {
			return "", x.fail("新节点", "不可转回起始节点或重复原节点")
		}
		var exists bool
		err := r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM edu_patent_transitions WHERE department_id=$1::uuid
			AND patent_type=$2 AND goal=$3 AND path=$4 AND from_status=$5 AND to_status=$6)`, r.dept, typ, goal, path, from, to).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists || !x.yes("允许") {
			return "", x.fail("允许", "只能导入新增许可，变更或撤回须单独审批办理")
		}
		_, err = r.tx.Exec(r.ctx, `CALL edu_set_patent_transition($1::uuid,$2::text,$3::text,$4::text,$5::text,$6::text,true,$7::text)`,
			r.dept, typ, goal, path, from, to, x.get("审批依据"))
		return "", err
	})
}

func orgStatusSet(x *row, field string) ([]string, error) {
	if x.get(field) == "" {
		return []string{}, nil // SQL needs a non-null empty array for denominator=all.
	}
	items := strings.Split(strings.ReplaceAll(x.get(field), "；", ";"), ";")
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			return nil, x.fail(field, "状态以分号分隔，不能有空项或重复项")
		}
		items[i], seen[item] = item, true
	}
	return items, nil
}

func (r *run) orgPolicy(x *row) (string, error) {
	if err := orgApproval(x, "审批依据"); err != nil {
		return "", err
	}
	if err := orgApprovedAt(x, "批准时间", x.instant("批准时间")); err != nil {
		return "", err
	}
	if x.get("部门时区") != x.Meta["时区"] {
		return "", x.fail("部门时区", "统计规则时区必须与填报部门时区一致")
	}
	version, err := strconv.ParseInt(x.get("版本号"), 10, 64)
	if err != nil || version < 1 {
		return "", x.fail("版本号", "版本号必须是正整数")
	}
	days, err := strconv.ParseInt(x.get("临期自然日"), 10, 32)
	if err != nil || days < 0 {
		return "", x.fail("临期自然日", "须填写有效的非负自然日数")
	}
	open, err := orgStatusSet(x, "进行中状态集")
	if err != nil {
		return "", err
	}
	done, err := orgStatusSet(x, "已完成状态集")
	if err != nil {
		return "", err
	}
	for _, status := range open {
		if slices.Contains(done, status) {
			return "", x.fail("已完成状态集", "进行中和已完成状态不能重叠")
		}
	}
	due, err := orgStatusSet(x, "应跟进服务状态")
	if err != nil {
		return "", err
	}
	denominator := "all"
	if x.get("应跟进范围") == "按服务状态" {
		denominator = "service_status"
	}
	if (denominator == "service_status") != (len(due) != 0) {
		return "", x.fail("应跟进服务状态", "仅按服务状态统计时须填写应跟进服务状态")
	}
	statuses, err := orgStatusSet(x, "全量服务状态字典")
	if err != nil {
		return "", err
	}
	for _, status := range due {
		if len(statuses) != 0 && !slices.Contains(statuses, status) {
			return "", x.fail("应跟进服务状态", "包含不在全量服务状态字典中的状态")
		}
	}
	weekday := slices.Index([]string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}, x.get("每周首日")) + 1
	zero := "null"
	if x.get("零样本显示") == "显示为零" {
		zero = "zero"
	}
	// The approval timestamp is evidence in the import ledger, never a
	// backdated publication timestamp or authority over earlier periods.
	_, err = r.tx.Exec(r.ctx, `CALL edu_publish_policy($1::uuid,$2::bigint,$3::text,$4::text,$5::int,$6::boolean,
		$7::text[],$8::text[],$9::int,$10::text,$11::text[],$12::text)`, r.dept, version, x.get("审批依据"),
		x.get("部门时区"), int32(days), x.yes("到期当日算逾期"), open, done, weekday, denominator, due, zero)
	return r.dept, err
}
