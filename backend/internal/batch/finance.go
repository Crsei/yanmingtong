package batch

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/finance"
)

func (r *run) finance() error {
	for _, sheet := range []string{"合同收款", "实付原账"} {
		if err := r.financeTransactionKeys(sheet); err != nil {
			return err
		}
	}
	// The imported due date is the date on the last posted installment. Keep
	// same-day installments in their original order, not receipt-number order.
	receipts := r.rows["合同收款"]
	sort.SliceStable(receipts, func(i, j int) bool { return receipts[i].get("到账日期") < receipts[j].get("到账日期") })
	if err := r.each("合同收款", r.financeReceipt); err != nil {
		return err
	}
	if err := r.each("收款对象", r.financePayee); err != nil {
		return err
	}
	if len(r.rows["费用标准"]) != 0 {
		// Same lock as the B4 manual publication process: interval overlap is
		// not covered by the unique version constraint.
		if _, err := r.tx.Exec(r.ctx, `LOCK TABLE fin_policies IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
	}
	if err := r.each("费用标准", r.financePolicy); err != nil {
		return err
	}
	if err := r.each("预算与义务", r.financeBudget); err != nil {
		return err
	}
	if err := r.each("预计成本", r.financeForecast); err != nil {
		return err
	}
	if err := r.financeHistory(); err != nil {
		return err
	}
	return r.financeReconcile()
}

// Dates and amounts alone are not identities: two identical installments can
// both be real. Reject a reused bank reference, not a coincidental amount.
func (r *run) financeTransactionKeys(sheet string) error {
	seen := make(map[string]*row)
	var keys []string
	for _, x := range r.rows[sheet] {
		key := x.get("原流水编号")
		if key == "" {
			continue
		}
		if seen[key] != nil {
			return x.fail("原流水编号", "同表已登记该流水，混合款须另行核对")
		}
		seen[key] = x
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil
	}
	var duplicate string
	err := r.tx.QueryRow(r.ctx, `SELECT data->>'原流水编号' FROM batch_rows
		WHERE department_id=$1 AND sheet=$2 AND data->>'原流水编号'=ANY($3::text[]) LIMIT 1`, r.dept, sheet, keys).Scan(&duplicate)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return seen[duplicate].fail("原流水编号", "本部门此前已登记该流水")
}

func (r *run) financeID(x *row, field, sheet string) (string, error) {
	id, err := r.id(sheet, x.get(field))
	if err != nil {
		return "", &rowError{issue: x.issue(field, "找不到本部门已导入的"+sheet+"记录"), cause: err}
	}
	return id, nil
}

func financeCutoff(x *row, field string) error {
	if x.get(field) > x.Meta["数据截至"] {
		return x.fail(field, "实际业务日期不能晚于数据截止日")
	}
	return nil
}

func (r *run) financeReceipt(x *row) (string, error) {
	contract, err := r.financeID(x, "合同编号", "签约合同")
	if err != nil {
		return "", err
	}
	original, err := r.source("签约合同", x.get("合同编号"))
	if err != nil {
		return "", err
	}
	if x.get("币种") != original.get("币种") {
		return "", x.fail("币种", "收款与原合同币种不一致")
	}
	if err := financeCutoff(x, "到账日期"); err != nil {
		return "", err
	}
	day, due := x.get("到账日期"), x.get("余款到期日")
	if day < original.get("签署日期") {
		return "", x.fail("到账日期", "到账日期早于签署日期")
	}
	if x.yes("收后有余款") && due < day || !x.yes("收后有余款") && due != "" {
		return "", x.fail("余款到期日", "有余款须填写不早于到账日的到期日，结清时留空")
	}
	if utf8.RuneCountInString(x.Key) > 128 {
		return "", x.fail("收款编号", "收款编号不能超过 128 个字符")
	}
	if utf8.RuneCountInString(x.get("收款单位")) > 128 {
		return "", x.fail("收款单位", "收款单位不能超过 128 个字符")
	}
	var locked string
	err = r.tx.QueryRow(r.ctx, `SELECT id::text FROM acq_contracts
		WHERE id=$1 AND department_id=$2 AND signed_on=$3::date AND currency=$4 AND amount=$5::numeric FOR UPDATE`,
		contract, r.dept, original.get("签署日期"), x.get("币种"), original.get("实签金额")).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", x.fail("合同编号", "本部门合同与原签约日期、金额或币种不符")
	}
	if err != nil {
		return "", err
	}
	var over, remaining, outOfOrder bool
	err = r.tx.QueryRow(r.ctx, `SELECT $2::numeric>outstanding,$2::numeric<outstanding,
		EXISTS(SELECT FROM fin_receipts WHERE contract_id=$1 AND received_on>$3::date)
		FROM fin_contract_balances WHERE contract_id=$1`, contract, x.get("到账金额"), day).Scan(&over, &remaining, &outOfOrder)
	if err != nil {
		return "", err
	}
	if outOfOrder {
		return "", x.fail("到账日期", "已有更晚到账的收款，请先核对历史流水及到期日")
	}
	if over {
		return "", x.fail("到账金额", "到账金额超过本合同未收余额")
	}
	if remaining != x.yes("收后有余款") {
		return "", x.fail("收后有余款", "与合同实签金额减去逐笔实收后的余额不符")
	}
	a, err := r.staff("finance")
	if err != nil {
		return "", err
	}
	proof, err := r.attach(x, "收款凭证路径", "finance_evidence", a.UserID, a)
	if err != nil {
		return "", err
	}
	receipt, err := finance.RecordReceipt(r.ctx, r.store, a, contract, finance.ReceiptInput{
		Key: x.Key, ReceivedOn: day, Amount: x.get("到账金额"), DueOn: due, EvidenceID: proof,
		AccountType: map[string]string{"对公": "public", "对私": "private"}[x.get("账户类型")], Company: x.get("收款单位"),
	})
	return receipt.ID, err
}

var financeKinds = map[string]string{
	"课时费": "lesson", "签约费用": "frontend", "固定劳务": "fixed", "额外工作": "extra", "项目费": "project",
	"其他劳务": "labor", "专利代理": "patent", "其他支出": "expense", "冲补差": "correction",
}

var financeLessons = map[string]string{
	"作品集": "portfolio", "设计软件": "design_software", "绩点": "gpa", "论文": "paper", "专利": "patent", "竞赛": "competition", "其他": "other",
}
var financeFrontend = map[string]string{
	"中介": "intermediary", "博主": "blogger", "咨询": "consulting", "渠道": "channel", "销售": "sales", "运营": "operations",
}

func financeCategory(kind, name string) string {
	switch kind {
	case "lesson", "frontend":
		labels := financeLessons
		if kind == "frontend" {
			labels = financeFrontend
		}
		if code := labels[name]; code != "" {
			return code
		}
		for _, code := range labels {
			if name == code {
				return name
			}
		}
		return ""
	}
	switch name {
	case "部门公共支出", "部门公共成本", "部门公摊":
		return "department_public"
	case "部门建设成本", "部门建设支出":
		return "department_construction"
	}
	return name
}

func (r *run) financePayee(x *row) (string, error) {
	user, err := r.financeID(x, "人员编号", "人员")
	if err != nil {
		return "", err
	}
	kind := map[string]string{"教师": "teacher", "固定人员": "fixed", "供应商": "vendor", "前端人员": "frontend"}[x.get("收款类别")]
	tag, err := r.tx.Exec(r.ctx, `INSERT INTO fin_payees(department_id,user_id,kind,approval_ref)
		SELECT $1,$2,$3,$4 WHERE $3<>'teacher' OR EXISTS(
		SELECT FROM edu_active_bindings WHERE department_id=$1 AND user_id=$2 AND role='teacher') ON CONFLICT DO NOTHING`,
		r.dept, user, kind, x.get("审批依据"))
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", x.fail("收款类别", "本部门已存在此收款关系，或教师没有有效的本部门教师身份")
	}
	return user, nil
}

func (r *run) financePolicy(x *row) (string, error) {
	return r.financePolicyVersion(x, "")
}

func (r *run) financePolicyVersion(x *row, replaces string) (string, error) {
	kind := financeKinds[x.get("费用类型")]
	name := x.get("业务类别")
	category := financeCategory(kind, name)
	track := map[string]string{"设计": "design", "理工": "engineering", "文科": "humanities"}[x.get("课时方向")]
	if kind == "project" || kind == "lesson" && !finance.PermitsLessonCategory(track, category) {
		// Resolve the server's category key from the published template or an
		// existing assignment. Never accept another department's custom option.
		var resolved string
		err := r.tx.QueryRow(r.ctx, `SELECT category FROM fin_department_categories
 WHERE department_id=$1 AND ($2='' OR track=$2) AND (category=$3 OR label=$3)
 ORDER BY category=$3 DESC,category LIMIT 1`, r.dept, track, name).Scan(&resolved)
		if err == nil {
			category = resolved
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		} else if kind == "lesson" || strings.HasPrefix(name, "delivery:") {
			return "", x.fail("业务类别", "请选择本部门当前方向下的交付类目或授课类别")
		}
	}
	if category == "" {
		return "", x.fail("业务类别", "请填写授课记录或签约计费中对应的类别")
	}
	for _, field := range []string{"课时方向", "标准分钟", "每课时单价"} {
		if (kind == "lesson") != (x.get(field) != "") {
			return "", x.fail(field, "课时费必须填写，非课时费须留空")
		}
	}
	if kind == "lesson" && track == "" {
		return "", x.fail("课时方向", "请选择设计、理工或文科")
	}
	if x.get("生效日") >= x.get("失效日") {
		return "", x.fail("失效日", "失效日须晚于生效日")
	}
	if replaces != "" {
		var matches, reserved bool
		err := r.tx.QueryRow(r.ctx, `SELECT EXISTS(
			SELECT FROM fin_policies p WHERE p.id=$1 AND p.department_id=$2 AND p.kind=$3
			AND p.category=$4 AND p.currency=$5 AND (p.kind<>'lesson' OR fin_track(p.track)=$6)
			AND p.valid_from<=$7::date AND NOT EXISTS(SELECT FROM fin_policies n WHERE n.replaces_id=p.id)),
			EXISTS(SELECT FROM fin_lesson_rates l LEFT JOIN fin_lesson_rate_reviews v ON v.rate_id=l.id
			   WHERE l.policy_id=$1 AND l.valid_until>$7::date AND v.decision IS DISTINCT FROM 'reject')`,
			replaces, r.dept, kind, category, x.get("币种"), track, x.get("生效日")).Scan(&matches, &reserved)
		if err != nil {
			return "", err
		}
		if !matches {
			return "", x.fail("生效日", "原标准已变更，或新标准的部门、类别、币种、方向或生效日不匹配，请刷新核对")
		}
		if reserved {
			return "", x.fail("生效日", "已有教师单价在生效日后仍有效或待审核，请在其到期后启用新标准")
		}
	}
	// Lessons have no source currency. Two rates for different currencies
	// would still match the same lesson in the B4 claim command.
	var id string
	err := r.tx.QueryRow(r.ctx, `INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,
		valid_from,valid_until,currency,rate,minutes_per_unit,digits,rounding,allow_partial,allow_cross_month,replaces_id)
		SELECT $1,$2,$3,$4,$5,$6,$7::date,$8::date,$9,nullif($10,'')::numeric,nullif($11,'')::int,$12::text::int,$13,$14,$15,nullif($16,'')::uuid
		WHERE NOT EXISTS(SELECT FROM fin_effective_policies WHERE department_id=$1 AND kind=$2
		AND id IS DISTINCT FROM nullif($16,'')::uuid
		AND category=$3 AND (($2='lesson' AND fin_track(track)=$4) OR ($2<>'lesson' AND currency=$9))
		AND daterange(valid_from,valid_until,'[)') && daterange($7::date,$8::date,'[)'))
		ON CONFLICT DO NOTHING RETURNING id::text`, r.dept, kind, category, track, x.get("版本编号"), x.get("审批依据"),
		x.get("生效日"), x.get("失效日"), x.get("币种"), x.get("每课时单价"), x.get("标准分钟"), x.get("小数位"),
		map[string]string{"四舍五入": "half_up", "向下截断": "down"}[x.get("舍入")], x.yes("允许部分付款"), x.yes("允许跨月"), replaces).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		if kind == "lesson" {
			return "", x.fail("版本编号", "同一方向、同一类别的课时费版本重复或有效期重叠")
		}
		return "", x.fail("版本编号", "费用标准版本重复或同一来源适用的有效期重叠")
	}
	return id, err
}

func (r *run) financeBook(x *row) (string, error) {
	name := x.get("账本名称")
	if name == "" {
		return "", nil
	}
	if utf8.RuneCountInString(name) > 128 {
		return "", x.fail("账本名称", "账本名称不能超过 128 个字符")
	}
	var id string
	err := r.tx.QueryRow(r.ctx, `SELECT id::text FROM fin_books WHERE department_id=$1 AND name=$2`, r.dept, name).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	a, err := r.staff("finance")
	if err != nil {
		return "", err
	}
	book, err := finance.CreateBook(r.ctx, r.store, a, finance.BookInput{Name: name})
	return book.ID, err
}

func (r *run) financeBudget(x *row) (string, error) {
	kind := financeKinds[x.get("类型")]
	category := financeCategory(kind, x.get("业务类别"))
	if kind == "project" {
		// Importers can still use the published label, or a historical
		// literal project key. Prefer an existing exact match.
		if err := r.tx.QueryRow(r.ctx, `SELECT coalesce((SELECT category FROM fin_effective_policies
 WHERE department_id=$1 AND kind='project' AND currency=$2 AND valid_from<=$3::date AND valid_until>$3::date
 AND category IN ($4,fin_delivery_key($4)) ORDER BY category=$4 DESC LIMIT 1),$4)`,
			r.dept, x.get("币种"), x.get("发生日"), category).Scan(&category); err != nil {
			return "", err
		}
	}
	direction := map[string]string{"支出": "out", "收回": "in"}[x.get("方向")]
	if direction == "in" && kind != "correction" {
		return "", x.fail("方向", "仅冲补差允许收回")
	}
	if (kind == "correction") != (x.get("原费用编号") != "") {
		return "", x.fail("原费用编号", "仅冲补差填写，须提供已结清原费用")
	}
	if (kind == "fixed" || category == "department_public" || category == "department_construction") && x.get("学生编号") != "" {
		return "", x.fail("学生编号", "固定薪酬和部门公摊不能关联学生")
	}
	if (kind == "patent") != (x.get("专利交付号") != "") {
		return "", x.fail("专利交付号", "仅专利代理填写，须关联已建档的专利交付")
	}
	if kind == "patent" && x.get("学生编号") == "" {
		return "", x.fail("学生编号", "专利代理须填写对应学生")
	}
	payee, err := r.financeID(x, "人员编号", "人员")
	if err != nil {
		return "", err
	}
	var student, patent string
	if x.get("学生编号") != "" {
		student, err = r.financeID(x, "学生编号", "学生档案")
		if err != nil {
			return "", err
		}
	}
	if kind == "patent" {
		patent, err = r.financeID(x, "专利交付号", "交付任务")
		if err != nil {
			return "", err
		}
	}
	var eligible, scoped, validPatent, policy bool
	err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM fin_payees WHERE department_id=$1 AND user_id=$2
		AND CASE WHEN $3='fixed' THEN kind='fixed' WHEN $3 IN ('project','labor') THEN kind IN ('teacher','vendor','fixed') ELSE true END),
		$4='' OR EXISTS(SELECT FROM acq_students WHERE department_id=$1 AND id=nullif($4,'')::uuid),
		$5='' OR EXISTS(SELECT FROM edu_patent_scope WHERE department_id=$1 AND student_id=nullif($4,'')::uuid AND delivery_id=nullif($5,'')::uuid),
		(SELECT count(*)=1 FROM fin_effective_policies WHERE department_id=$1 AND kind=$3 AND category=$6 AND currency=$7
		AND valid_from<=$8::date AND valid_until>$8::date)`, r.dept, payee, kind, student, patent, category, x.get("币种"), x.get("发生日")).Scan(&eligible, &scoped, &validPatent, &policy)
	if err != nil {
		return "", err
	}
	switch {
	case !eligible:
		return "", x.fail("人员编号", "缺少适用的本部门收款对象授权")
	case !scoped:
		return "", x.fail("学生编号", "学生不属于本部门")
	case !validPatent:
		return "", x.fail("专利交付号", "未找到本部门该学生的对应专利档案")
	case !policy:
		return "", x.fail("业务类别", "按类型、类别、币种及发生日须恰好匹配一份费用标准")
	}
	if kind == "correction" {
		var valid bool
		err := r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM fin_fact_balances c WHERE c.department_id=$1 AND c.id::text=$2
			AND c.kind NOT IN ('frontend','correction') AND c.state='settled' AND c.student_id IS NOT DISTINCT FROM nullif($3,'')::uuid
			AND c.payee_id=$4 AND c.currency=$5 AND c.last_payment_on<=$6::date AND ($7='out' OR c.paid>=$8::numeric))`,
			r.dept, x.get("原费用编号"), student, payee, x.get("币种"), x.get("发生日"), direction, x.get("上限金额")).Scan(&valid)
		if err != nil {
			return "", err
		}
		if !valid {
			return "", x.fail("原费用编号", "须匹配系统内已结清、同部门同学生同收款人同币种的非签约非冲补原单；收回不得超过实付")
		}
	}
	book, err := r.financeBook(x)
	if err != nil {
		return "", err
	}
	var id string
	err = r.tx.QueryRow(r.ctx, `INSERT INTO fin_budgets(department_id,kind,category,payee_id,student_id,patent_id,book_id,original_claim_id,
		direction,occurred_on,currency,ceiling,external_key,approval_ref,detail)
		VALUES($1,$2,$3,$4,nullif($5,'')::uuid,nullif($6,'')::uuid,nullif($7,'')::uuid,nullif($8,'')::uuid,
		$9,$10::date,$11,$12::numeric,$13,$14,$15) ON CONFLICT DO NOTHING RETURNING id::text`,
		r.dept, kind, category, payee, student, patent, book, x.get("原费用编号"), direction, x.get("发生日"), x.get("币种"),
		x.get("上限金额"), x.Key, x.get("审批依据"), x.get("事项说明")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", x.fail("批准事项编号", "批准事项、当月固定薪酬或原单收回已登记")
	}
	return id, err
}

func (r *run) financeForecast(x *row) (string, error) {
	student, err := r.financeID(x, "学生编号", "学生档案")
	if err != nil {
		return "", err
	}
	var id string
	err = r.tx.QueryRow(r.ctx, `INSERT INTO fin_forecasts(department_id,student_id,currency,amount,detail,approval_ref)
		SELECT $1,id,$3,$4::numeric,$5,$6 FROM acq_students WHERE department_id=$1 AND id=$2
		ON CONFLICT DO NOTHING RETURNING id::text`, r.dept, student, x.get("币种"), x.get("预计金额"), x.get("预计说明"), x.get("审批依据")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", x.fail("学生编号", "学生不属于本部门或该币种预计成本已存在")
	}
	return id, err
}
