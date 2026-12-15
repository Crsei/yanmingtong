//go:build integration

package batch

import (
	"bytes"
	"errors"
	"testing"

	"yanmingtong/backend/internal/core"
)

// Reuse the real imported HANDOFF package and its isolated object store.
func exerciseCorrections(t *testing.T, s *Service, id string, inputs []Input, opts Options) {
	ctx := t.Context()
	request := func(sheet, key, field, old, next string, revision int) Correction {
		return Correction{Sheet: sheet, Key: key, Department: "HANDOFF", Field: field, Before: &old,
			After: &next, Revision: &revision, Operator: "复核专员", Reason: "核对原始登记单 AP-200"}
	}
	assertSQL := func(sql string) {
		t.Helper()
		var ok bool
		if err := s.pool.QueryRow(ctx, sql, id).Scan(&ok); err != nil || !ok {
			t.Fatalf("invariant failed: %s (%v)", sql, err)
		}
	}
	reject := func(in Correction, commit bool, code string) {
		t.Helper()
		_, err := s.Correct(ctx, id, in, commit)
		var p *core.Problem
		if !errors.As(err, &p) || p.Code != code {
			t.Fatalf("expected %s for %s/%s; got %v", code, in.Sheet, in.Field, err)
		}
	}
	apply := func(in Correction) {
		t.Helper()
		p, err := s.Correct(ctx, id, in, false)
		if err != nil {
			t.Fatalf("preview %s/%s: %v", in.Sheet, in.Field, err)
		}
		if _, err := s.Correct(ctx, id, p, true); err != nil {
			t.Fatalf("commit %s/%s: %v", in.Sheet, in.Field, err)
		}
	}
	reject(request("费用原账", "FY1", "核验金额", "150", "175", 0), false, "field")
	reject(request("合同收款", "R1", "到账金额", "5000", "1000", 0), false, "field")
	reject(request("个人材料", "CL1", "文件路径", "附件/CL1.pdf", "附件/其他.pdf", 0), false, "field")
	reject(request("客户线索", "L1", "客户姓名", "验收学生", "更正学员", 0), false, "locked")
	reject(request("学生档案", "S1", "核实名", "验收学生", "更正学员", 0), false, "locked")
	reject(request("博主转介", "B1", "微信显示名", "小林", "大林", 0), false, "locked")
	reject(request("专业", "M01", "专业名称", "另一专业", "产品设计", 0), false, "stale")
	lead := request("客户线索", "L2", "客户姓名", "在跟客户", "核定客户", 0)
	p, err := s.Correct(ctx, id, lead, false)
	if err != nil {
		t.Fatal(err)
	}
	reject(lead, true, "stale")
	bad := p
	bad.Digest = s.correctionProof(id, "", p, 1)
	reject(bad, true, "stale")
	bad = p
	bad.Department = "ANOTHER"
	reject(bad, true, "stale")
	bad = p
	bad.Reason = "替换核验依据"
	reject(bad, true, "stale")
	assertSQL(`SELECT l.customer_name='在跟客户' AND h.revision=0 FROM batch_row_history h JOIN acq_leads l ON l.id=h.target_id::uuid
 WHERE batch_id=$1 AND h.sheet='客户线索' AND h.external_key='L2'`)
	// Same field value, different live revision: confirmation must not silently
	// authorize a new snapshot. A fresh check is required even in this case.
	if _, err := s.pool.Exec(ctx, `UPDATE acq_leads SET version=version+1 WHERE id=(SELECT target_id::uuid FROM batch_rows WHERE batch_id=$1 AND sheet='客户线索' AND external_key='L2')`, id); err != nil {
		t.Fatal(err)
	}
	reject(p, true, "stale")
	apply(lead)
	reject(p, true, "stale")
	apply(request("客户线索", "L2", "报价", "", "1200.5000", 1))
	apply(request("客户线索", "L2", "报价", "1200.5", "", 2))
	assertSQL(`SELECT l.customer_name='核定客户' AND l.quoted_amount IS NULL AND h.data->>'客户姓名'='在跟客户'
 AND h.corrected->>'客户姓名'='核定客户' AND h.corrected->>'报价'='' AND h.revision=3 FROM batch_row_history h
 JOIN acq_leads l ON l.id=h.target_id::uuid WHERE batch_id=$1 AND h.sheet='客户线索' AND h.external_key='L2'`)
	history, err := s.CorrectionHistory(ctx, id, "客户线索", "L2", 3)
	if err != nil || len(history.History) != 2 || history.History[0].Before != "" || history.History[0].After != "1200.5" || history.History[1].Reason != lead.Reason || history.History[1].Operator != lead.Operator {
		t.Fatalf("history page: %+v, %v", history, err)
	}
	apply(request("个人材料", "CL1", "标题", "初版", "复核稿件", 0))
	entries, err := s.Entries(ctx, id, 0, "复核稿件")
	if err != nil || len(entries) != 1 || entries[0].Data["标题"] != "初版" || entries[0].Corrected["标题"] != "复核稿件" || !entries[0].Archived {
		t.Fatalf("corrected archive: %+v %v", entries, err)
	}
	_, evidence, err := s.Evidence(ctx, id, "个人材料", "CL1", "文件路径")
	if err != nil || !bytes.Equal(evidence, proof("CL1")) {
		t.Fatalf("archive evidence changed: %v", err)
	}
	apply(request("入学规划", "L1", "目标院校", "乙校", "丙校", 0))
	apply(request("交付任务", "T1", "截止日期", "2026-07-20", "2026-07-28", 0))
	assertSQL(`SELECT e.deadline='2026-07-28' AND e.ddl_version=2 AND d.deadline='2026-07-20' AND p.target_school='丙校' AND a.target_school='乙校'
 AND EXISTS(SELECT FROM edu_revisions WHERE resource='service' AND id=e.id AND version=e.version AND snapshot->>'deadline'='2026-07-28')
 FROM batch_rows h JOIN edu_services e ON h.target_id=e.id::text JOIN edu_plans p ON p.lead_id=e.lead_id
 JOIN acq_plans a ON a.lead_id=p.lead_id JOIN acq_deliveries d ON e.id=d.id WHERE h.batch_id=$1 AND h.sheet='交付任务'`)
	apply(request("学生档案", "S1", "当前年级", "大三", "大四", 0))
	if _, err := s.pool.Exec(ctx, `UPDATE stu_education SET major='本人更新' WHERE student_id=(SELECT target_id::uuid FROM batch_rows WHERE batch_id=$1 AND sheet='学生档案' AND external_key='S1')`, id); err != nil {
		t.Fatal(err)
	}
	reject(request("学生档案", "S1", "当前年级", "大四", "研一", 1), false, "education")
	assertSQL(`SELECT count(*)=7 AND bool_and(operator_name='复核专员') FROM audit_log WHERE action='batch.correct' AND object_id=$1`)
	assertSQL(`SELECT bool_and(operator_name='验收专员') FROM audit_log WHERE action='batch.import' AND object_id=$1`)
	if _, err := s.pool.Exec(ctx, `DELETE FROM batch_corrections WHERE department_id=(SELECT department_id FROM data_batches WHERE id=$1)`, id); err == nil {
		t.Fatal("correction history could be deleted")
	}
	if again := s.Process(ctx, inputs, opts, true); again.Skipped != again.Total || again.Total == 0 || again.BatchID != "" {
		t.Fatalf("replay after correction: %+v", again)
	}
	changed := handoffBook(t, "02", map[int][]string{2: {"L2|XS|2026-05-07|核定客户||销售自建|电话|论文|乙校设计|CNY||待接待"}})
	if got := s.Process(ctx, []Input{changed}, opts, false); len(got.Issues) != 1 || got.Issues[0].Field != "首列编号" {
		t.Fatalf("changed evidence was not rejected: %+v", got)
	}
}
