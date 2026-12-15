package batch

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/core"
)

func (r *run) salesContracts(contracts map[string]*row) error {
	// Sign creates the student. Hold only those newly declared student keys
	// here until the student rows can be bound to their resulting UUIDs.
	students := make(map[string]string, len(r.rows["学生档案"]))
	for _, x := range r.rows["学生档案"] {
		students[x.Key] = ""
	}
	// An existing-student renewal may appear before its initial contract.
	slices.SortStableFunc(r.rows["签约合同"], func(a, b *row) int {
		if a.get("档案处理") == b.get("档案处理") {
			return 0
		}
		if a.get("档案处理") == "新建档案" {
			return -1
		}
		return 1
	})
	if err := r.each("签约合同", func(x *row) (string, error) {
		return r.salesSign(x, students)
	}); err != nil {
		return err
	}
	if err := r.each("学生档案", func(x *row) (string, error) {
		id := students[x.Key]
		if id == "" {
			return "", x.fail("学生编号", "新学生档案必须由一份新建档案的合同关联")
		}
		school, grade, major := x.get("本人就读院校"), x.get("当前年级"), x.get("本人就读专业")
		if school == "" && grade == "" && major == "" {
			return id, nil
		}
		if school == "" || grade == "" || major == "" {
			return "", x.fail("本人就读院校", "学籍三项须由本人一并确认，或全部留空")
		}
		// No student account is assumed. Only seed the just-created student's
		// confirmed education; never overwrite a student's own edits.
		_, err := r.tx.Exec(r.ctx, `INSERT INTO stu_education(student_id,school,grade,major) VALUES($1,$2,$3,$4)`, id, school, grade, major)
		return id, err
	}); err != nil {
		return err
	}
	if err := r.each("入学规划", func(x *row) (string, error) {
		if contracts[x.Key] == nil {
			return "", x.fail("线索编号", "入学规划必须对应本批签约合同")
		}
		return r.salesPlan(x)
	}); err != nil {
		return err
	}
	return r.each("交付任务", r.salesDelivery)
}

func (r *run) salesSign(x *row, students map[string]string) (string, error) {
	key := x.get("线索编号")
	a, l, err := r.salesOwned(x)
	if err != nil {
		return "", err
	}
	if l.Signed {
		return "", x.fail("线索编号", "该线索已有合同；续签须另开线索")
	}
	if x.get("币种") != l.Currency {
		return "", x.fail("币种", "合同币种须与线索一致")
	}
	if x.get("签署日期") < l.Date || x.get("签署日期") > x.Meta["数据截至"] {
		return "", x.fail("签署日期", "签署日不能早于接待日或晚于统计截止日")
	}
	studentKey := x.get("学生编号")
	sid, declared := students[studentKey]
	choice := "existing"
	if x.get("档案处理") == "新建档案" {
		if !declared || sid != "" {
			return "", x.fail("学生编号", "新建须有本批学生档案，同一学生只可新建一次")
		}
		choice = "new"
	} else if sid == "" {
		sid, err = r.id("学生档案", studentKey)
		if err != nil {
			return "", err
		}
	}
	plan, err := r.source("入学规划", key)
	if err != nil {
		return "", err
	}
	if plan.get("学生编号") != studentKey {
		return "", plan.fail("学生编号", "规划与合同必须引用同一学生")
	}
	if l.Version > 1 {
		// New rows are checked when imported, but a previously open lead
		// may already have later sales activity registered in the app.
		var last *time.Time
		if err := r.tx.QueryRow(r.ctx, `SELECT max(created_at) FROM acq_follows WHERE lead_id=$1 AND version>1`, l.ID).Scan(&last); err != nil {
			return "", err
		}
		if last != nil && last.In(x.Zone).Format(time.DateOnly) > x.get("签署日期") {
			return "", x.fail("签署日期", "已有跟进晚于签署日，请先人工核实")
		}
	}
	version, err := r.salesDraft(plan, a, l)
	if err != nil {
		return "", err
	}
	file, err := r.attach(x, "合同原件相对路径", "contract_original", l.ID, a)
	if err != nil {
		return "", err
	}
	// Hash only the request key to keep arbitrary workbook identifiers inside
	// the native 128-byte limit. All joins use the original, exact keys.
	requestKey := fmt.Sprintf("batch:contract:%x", sha256.Sum256([]byte(x.Key)))
	signed, err := r.acq.Sign(r.ctx, a, l.ID, acquisition.SignInput{
		ExpectedVersion: version, StudentChoice: choice, StudentID: sid, MatchReason: x.get("核实依据"),
		OriginalFileID: file, Amount: x.get("实签金额"), Currency: x.get("币种"), SignedOn: x.get("签署日期"),
	}, requestKey)
	if err != nil {
		return "", err
	}
	if choice == "new" {
		students[studentKey] = signed.StudentID
		student, err := r.source("学生档案", studentKey)
		if err != nil {
			return "", err
		}
		// The verified student name can differ from a customer contact's
		// name. Never use either name to discover or merge other records.
		if name := student.get("核实名"); name != l.CustomerName {
			if utf8.RuneCountInString(name) > 128 {
				return "", student.fail("核实名", "姓名不能超过 128 字")
			}
			var id string
			err = r.tx.QueryRow(r.ctx, `UPDATE acq_students SET customer_name=$4 WHERE id=$1 AND department_id=$2 AND sales_id=$3 RETURNING id::text`, signed.StudentID, r.dept, a.UserID, name).Scan(&id)
			if err != nil {
				return "", err
			}
			if err = core.Audit(r.ctx, r.tx, a, "student.verify_name", "student", id, student.get("核实依据"), 1); err != nil {
				return "", err
			}
		}
	}
	return signed.ContractID, nil
}

func (r *run) salesDraft(x *row, a core.Actor, l acquisition.Lead) (int64, error) {
	major, err := r.id("专业", x.get("专业编码"))
	if err != nil {
		return 0, err
	}
	if (x.get("学管分配") == "已分配") != (x.get("学管身份号") != "") {
		return 0, x.fail("学管身份号", "已分配须指定学管，待分配须留空")
	}
	// PutPlan replaces the entire sales draft. A prior open lead may have
	// acquired live plan or delivery edits since import; never discard them.
	if l.Version > 1 {
		p, err := r.acq.GetPlan(r.ctx, a, l.ID)
		if err != nil {
			return 0, err
		}
		if p.ServiceProfile != (acquisition.ServiceProfile{}) || len(p.DeliveryItems) > 0 {
			return 0, x.fail("线索编号", "该线索已有售前规划或任务，请先人工核对")
		}
	}
	// edu_receive_contract initializes the native plan from this draft.
	// A user-level advisor is ambiguous; bind the exact grant after handoff.
	p, err := r.acq.PutPlan(r.ctx, a, l.ID, acquisition.PlanInput{
		ExpectedVersion: l.Version, DeliveryItems: []acquisition.Delivery{}, ServiceProfile: acquisition.ServiceProfile{
			Level: x.get("层次"), TargetSchool: x.get("目标院校"), Destination: x.get("已核实去向"), EntryDate: x.get("入学日期"),
			Cohort: x.get("届别"), ClassType: x.get("班型"), MajorID: major, ServiceStatus: x.get("服务状态"),
		},
	})
	return p.Version, err
}

func (r *run) salesPlan(x *row) (string, error) {
	lead, err := r.id("客户线索", x.Key)
	if err != nil {
		return "", err
	}
	student, err := r.id("学生档案", x.get("学生编号"))
	if err != nil {
		return "", err
	}
	var version int64
	if err = r.tx.QueryRow(r.ctx, `SELECT version FROM edu_plans WHERE lead_id=$1 AND department_id=$2 AND student_id=$3`, lead, r.dept, student).Scan(&version); err != nil {
		return "", err
	}
	if code := x.get("学管身份号"); code != "" {
		advisor, err := r.actor(code, "advisor")
		if err != nil {
			return "", err
		}
		a, err := r.staff("academic")
		if err != nil {
			return "", err
		}
		_, err = academic.PatchPlan(r.ctx, r.store, a, student, academic.PlanPatch{LeadID: lead, ExpectedVersion: version, AdvisorBindingID: &advisor.BindingID})
		if err != nil {
			return "", err
		}
	}
	return lead, nil
}

func (r *run) salesDelivery(x *row) (string, error) {
	if (x.get("派师状态") == "已分配") != (x.get("教师身份号") != "") {
		return "", x.fail("教师身份号", "已分配须指定任课教师，待分配须留空")
	}
	key := x.get("线索编号")
	lead, err := r.id("入学规划", key)
	if err != nil {
		return "", err
	}
	plan, err := r.source("入学规划", key)
	if err != nil {
		return "", err
	}
	student, err := r.id("学生档案", plan.get("学生编号"))
	if err != nil {
		return "", err
	}
	a, err := r.staff("academic")
	if err != nil {
		return "", err
	}
	in := academic.ServiceInput{LeadID: lead, Kind: taskKinds[x.get("类别")], Content: x.get("交付内容"), Target: x.get("交付目标"), Status: x.get("交付状态")}
	if deadline := x.get("截止日期"); deadline != "" {
		in.Deadline = &deadline
	}
	if notes := x.get("备注"); notes != "" {
		in.Notes = &notes
	}
	if code := x.get("教师身份号"); code != "" {
		teacher, err := r.actor(code, "teacher")
		if err != nil {
			return "", err
		}
		in.TeacherBindingID = &teacher.BindingID
	}
	d, err := academic.CreateService(r.ctx, r.store, a, student, in)
	return d.ID, err
}
