package administration

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
)

const contractFile = "合同原件文件名"
const receiptFile = "收款凭证文件名"

func (r *importRun) checkContractFiles(rows []batch.EntryRow, blocked map[importPosition]bool) []batch.Issue {
	var issues []batch.Issue
	used := make(map[string]bool)
	seen := make(map[string]bool)
	for _, row := range rows {
		v := row.Fields
		number, file := "合同编号", contractFile
		if row.Sheet == "收款" {
			number, file = "收款编号", receiptFile
		}
		issue := func(field, msg string) {
			issues = append(issues, batch.Issue{Sheet: row.Sheet, Row: row.Line, Field: field, Message: msg})
			blocked[importPosition{row.Sheet, row.Line}] = true
		}
		key := number + ":" + strings.ToLower(v[number])
		if !validText(v[number], 80) {
			issue(number, "编号须为 1–80 个字符。")
		} else if seen[key] {
			issue(number, "本批编号重复，请每份合同、每笔收款各填一行。")
		}
		seen[key] = true
		name := v[file]
		if used[name] {
			issue(file, "同一附件不能重复关联。")
		} else if r.input.Attachments[name] == nil {
			issue(file, "找不到同名附件，请填写含扩展名的文件名，不填路径。")
		}
		used[name] = true
	}
	var extra []string
	for name := range r.input.Attachments {
		if !used[name] {
			extra = append(extra, name)
		}
	}
	slices.Sort(extra)
	for _, name := range extra {
		issues = append(issues, batch.Issue{Field: "附件", Message: "工作簿中没有引用附件「" + name + "」。"})
	}
	return issues
}

// An employee's home department is independent of the student's service
// department. Never infer a new job or silently choose among several grants.
type contractStaff struct{ User, Binding, Name, Department string }

func (r *importRun) contractStaff(raw, role string) (contractStaff, error) {
	var empty contractStaff
	dept, identifier, qualified := strings.Cut(raw, "/")
	if !qualified {
		dept, identifier = "", raw
	}
	var uid string
	if login, ok := identity.ImportIdentifier(identifier); ok {
		var disabled bool
		var err error
		uid, _, disabled, err = login.Lookup(r.ctx, r.tx)
		if err != nil {
			return empty, err
		}
		if disabled {
			return empty, rejected("员工账号已停用。")
		}
	}
	if uid == "" {
		if err := lockEmployeeName(r.ctx, r.tx, identifier); err != nil {
			return empty, err
		}
	}
	rows, err := r.tx.Query(r.ctx, `SELECT b.user_id::text,b.id::text,u.display_name,d.code
 FROM edu_entry_bindings b JOIN users u ON u.id=b.user_id JOIN departments d ON d.id=b.department_id
 WHERE b.role=$1 AND ($2='' OR d.code=upper($2)) AND (b.user_id=nullif($3,'')::uuid OR ($3='' AND lower(btrim(u.display_name))=lower($4)))
 LIMIT 2 FOR SHARE OF b,u,d`, role, dept, uid, identifier)
	if err != nil {
		return empty, err
	}
	staff, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[contractStaff])
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, pgx.ErrTooManyRows) {
		return empty, rejected("找不到唯一有效岗位，请核对岗位、工号，兼岗时填「部门编码/登录标识」。")
	}
	if err == nil {
		r.remember(staff.Binding)
	}
	return staff, err
}

type contractStudent struct{ ID, Code, Name, Seller, Binding string }

func (r *importRun) contractStudent(dept, code, name string) (contractStudent, error) {
	var empty contractStudent
	r.field = "学生姓名"
	if code != "" {
		r.field = "学号"
	}
	rows, err := r.tx.Query(r.ctx, `SELECT id::text,student_code,customer_name,coalesce(sales_id::text,''),coalesce(sales_binding_id::text,'')
 FROM acq_students WHERE department_id=$1 AND (($2<>'' AND lower(student_code)=lower($2)) OR
 ($2='' AND lower(btrim(customer_name))=lower($3))) LIMIT 2 FOR UPDATE`, dept, code, name)
	if err != nil {
		return empty, err
	}
	student, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[contractStudent])
	if errors.Is(err, pgx.ErrNoRows) {
		return empty, rejected("业务部门内找不到该学生，请先建档。有学号时不按姓名回退。")
	}
	if errors.Is(err, pgx.ErrTooManyRows) {
		return empty, rejected("该业务部门有同名学生，请填写学号。")
	}
	if err != nil {
		return empty, err
	}
	if name != "" && !strings.EqualFold(name, strings.TrimSpace(student.Name)) {
		return empty, rejected("学号与学生姓名不一致，请核对。")
	}
	r.remember(student.ID)
	return student, nil
}

func (r *importRun) contractDigest(v map[string]string, field string) []byte {
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode(v)
	enc.Encode(r.checksums[v[field]])
	return h.Sum(nil)
}

func (r *importRun) contractAttachment(dept, purpose, parent, name string) (string, error) {
	var id string
	var file files.ImportFile
	var err error
	if r.session.SystemAdmin {
		id, file, err = r.objects.PrepareImport(r.ctx, r.tx, r.session.Actor, dept, purpose, parent, name, r.input.Attachments[name])
	} else {
		id, file, err = r.objects.PrepareEmployeeOriginal(r.ctx, r.tx, r.session.Actor, dept, parent, name, r.input.Attachments[name])
	}
	if err != nil {
		return "", err
	}
	r.uploads = append(r.uploads, file)
	return id, nil
}

func (r *importRun) contractRow(v map[string]string) (string, bool, error) {
	for _, key := range []string{"服务项目", "来源渠道", "中介", "转介绍人"} {
		if v[key] != "" && !validText(v[key], 128) {
			r.field = key
			return "", false, rejected("请填写不超过 128 字的单行文本。")
		}
	}
	r.field = "业务部门"
	rows, err := r.tx.Query(r.ctx, `SELECT id::text,code,name FROM departments WHERE code=upper($1) OR name=$1 LIMIT 2 FOR SHARE`, v[r.field])
	if err != nil {
		return "", false, err
	}
	dept, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[finance.SharedDepartment])
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, pgx.ErrTooManyRows) {
		return "", false, rejected("业务部门不存在或不唯一，请使用部门编码。")
	}
	if err != nil {
		return "", false, err
	}
	s, err := r.contractStudent(dept.ID, v["学号"], v["学生姓名"])
	if err != nil {
		return "", false, err
	}
	r.field = "销售"
	sale, err := r.contractStaff(v[r.field], "sales")
	if err != nil {
		return "", false, err
	}
	if s.Seller != "" && s.Seller != sale.User || s.Binding != "" && s.Binding != sale.Binding {
		return "", false, rejected("学生已有其他销售归属，请先核实，导入不会转移学生。")
	}
	var blogger contractStaff
	if v["博主"] != "" {
		r.field = "博主"
		blogger, err = r.contractStaff(v[r.field], "blogger")
		if err != nil {
			return "", false, err
		}
	}
	number := v["合同编号"]
	summary := fmt.Sprintf("%s · %s（%s） · %s（%s） · 销售：%s（%s） · %s · %s · %s %s", number, dept.Name, dept.Code, s.Name, s.Code, sale.Name, sale.Department, v["服务项目"], v["签署日期"], v["币种"], v["实签金额"])
	for _, key := range []string{"来源渠道", "博主", "中介", "转介绍人", contractFile} {
		if value := v[key]; value != "" {
			if key == "博主" {
				value = blogger.Name + "（" + blogger.Department + "）"
			}
			summary += " · " + key + "：" + value
		}
	}
	r.field = "合同编号"
	digest := r.contractDigest(v, contractFile)
	var existing []byte
	var same bool
	err = r.tx.QueryRow(r.ctx, `SELECT i.digest,c.student_id=$2 AND c.binding_id=$3 AND i.blogger_binding_id IS NOT DISTINCT FROM nullif($4,'')::uuid
 FROM acq_contract_imports i JOIN acq_contracts c ON c.id=i.contract_id WHERE lower(i.contract_number)=lower($1)`, number, s.ID, sale.Binding, blogger.Binding).Scan(&existing, &same)
	if err == nil {
		if !same || !bytes.Equal(digest, existing) {
			return "", false, rejected("合同编号已使用，人员、内容或附件不同，不能覆盖。")
		}
		return summary, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	if err = r.checkPriorNumber("签约合同", number); err != nil {
		return "", false, err
	}
	if s.Seller == "" {
		_, err = r.tx.Exec(r.ctx, `UPDATE acq_students SET sales_id=$2,sales_binding_id=$3 WHERE id=$1`, s.ID, sale.User, sale.Binding)
		if err != nil {
			return "", false, err
		}
	}
	var lead, major string
	err = r.tx.QueryRow(r.ctx, `SELECT p.lead_id::text,coalesce(m.name,'') FROM acq_plans p LEFT JOIN majors m ON m.id=p.major_id
 WHERE p.direct_student_id=$1 AND p.department_id=$2 FOR UPDATE OF p`, s.ID, dept.ID).Scan(&lead, &major)
	direct := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		lead = uuid.NewString()
	} else if err != nil {
		return "", false, err
	} else {
		r.remember(lead)
	}
	_, err = r.tx.Exec(r.ctx, `INSERT INTO acq_leads(id,department_id,sales_id,customer_name,business_date,source,project,school_major,currency)
 VALUES($1,$2,$3,$4,$5::date,$6,$7,$8,$9)`, lead, dept.ID, sale.User, s.Name, v["签署日期"], v["来源渠道"], v["服务项目"], major, v["币种"])
	if err != nil {
		return "", false, err
	}
	if !direct {
		if _, err = r.tx.Exec(r.ctx, `INSERT INTO acq_plans(lead_id,department_id) VALUES($1,$2)`, lead, dept.ID); err != nil {
			return "", false, err
		}
	}
	r.field = contractFile
	file, err := r.contractAttachment(dept.ID, "contract_original", lead, v[contractFile])
	if err != nil {
		return "", false, err
	}
	// Historical signings carry the original economic facts only. They do not
	// charge today's commission policy or manufacture a blogger referral.
	r.field = "合同编号"
	var contract string
	err = r.tx.QueryRow(r.ctx, `INSERT INTO acq_contracts(lead_id,department_id,sales_id,student_id,student_choice,match_reason,original_file_id,
 amount,currency,signed_on,signed_version,binding_id,idempotency_key,request_digest)
 VALUES($1,$2,$3,$4,'existing',$5,$6,$7::numeric,$8,$9::date,2,$10,$11,$12) RETURNING id::text`,
		lead, dept.ID, sale.User, s.ID, "管理员核对历史合同："+number, file, v["实签金额"], v["币种"], v["签署日期"], sale.Binding,
		fmt.Sprintf("history:%x", sha256.Sum256([]byte(number))), digest).Scan(&contract)
	if err != nil {
		return "", false, err
	}
	_, err = r.tx.Exec(r.ctx, `INSERT INTO acq_contract_imports(contract_id,contract_number,blogger_binding_id,intermediary,referrer,digest)
 VALUES($1,$2,nullif($3,'')::uuid,$4,$5,$6)`, contract, number, blogger.Binding, v["中介"], v["转介绍人"], digest)
	if err != nil {
		return "", false, err
	}
	if _, err = r.tx.Exec(r.ctx, `UPDATE acq_leads SET status='已签单',version=2 WHERE id=$1`, lead); err != nil {
		return "", false, err
	}
	if !direct {
		if _, err = r.tx.Exec(r.ctx, `INSERT INTO acq_academic_intakes(contract_id,department_id) VALUES($1,$2)`, contract, dept.ID); err != nil {
			return "", false, err
		}
	}
	if _, err = r.tx.Exec(r.ctx, `INSERT INTO acq_finance_intakes(contract_id,department_id) VALUES($1,$2)`, contract, dept.ID); err != nil {
		return "", false, err
	}
	r.created[contract] = true
	return summary, false, core.Audit(r.ctx, r.tx, r.session.Actor, "contract.create", "contract", contract, importReason+" · "+number, 1)
}

func (r *importRun) checkPriorNumber(sheet, number string) error {
	var exists bool
	err := r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM batch_rows WHERE sheet=$1 AND lower(external_key)=lower($2) AND NOT review_only)`, sheet, number).Scan(&exists)
	if exists {
		return rejected("该编号已通过分岗迁移导入，不能重复入账。")
	}
	return err
}

func (r *importRun) receiptRow(v map[string]string) (string, bool, error) {
	r.field = "合同编号"
	var contract, dept, code, student, currency, balance string
	err := r.tx.QueryRow(r.ctx, `SELECT c.id::text,c.department_id::text,d.code,s.customer_name,c.currency,b.outstanding::text
 FROM acq_contract_imports i JOIN acq_contracts c ON c.id=i.contract_id JOIN departments d ON d.id=c.department_id
 JOIN acq_students s ON s.id=c.student_id JOIN fin_contract_balances b ON b.contract_id=c.id
 WHERE lower(i.contract_number)=lower($1) FOR UPDATE OF c`, v["合同编号"]).Scan(&contract, &dept, &code, &student, &currency, &balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, rejected("找不到此合同，请先在「合同」表提交，或使用已在此入口导入的合同编号。")
	}
	if err != nil {
		return "", false, err
	}
	r.remember(contract)
	number := v["收款编号"]
	summary := fmt.Sprintf("%s · 合同 %s · %s · %s · %s 到账 %s %s · %s %s · %s", number, v["合同编号"], code, student, v["到账日期"], currency, v["到账金额"], v["账户类型"], v["收款单位"], v[receiptFile])
	r.field = "收款编号"
	digest := r.contractDigest(v, receiptFile)
	var existing []byte
	err = r.tx.QueryRow(r.ctx, `SELECT digest FROM fin_receipt_imports WHERE lower(receipt_number)=lower($1)`, number).Scan(&existing)
	if err == nil {
		if !bytes.Equal(existing, digest) {
			return "", false, rejected("收款编号已使用，内容或凭证不同，不能覆盖。")
		}
		return summary, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	if err = r.checkPriorNumber("合同收款", number); err != nil {
		return "", false, err
	}
	if !validText(v["收款单位"], 128) {
		return "", false, rejected("收款单位须为 1–128 个字符。")
	}
	var later, settled bool
	err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM fin_receipts WHERE contract_id=$1 AND received_on>$2::date),
 outstanding=$3::numeric FROM fin_contract_balances WHERE contract_id=$1`, contract, v["到账日期"], v["到账金额"]).Scan(&later, &settled)
	if err != nil {
		return "", false, err
	}
	if later {
		r.field = "到账日期"
		return "", false, rejected("该合同已有更晚的收款，请按实际到账顺序提交。")
	}
	if settled && v["余款到期日"] != "" {
		r.field = "余款到期日"
		return "", false, rejected("已结清，余款到期日应留空。")
	}
	r.field = receiptFile
	file, err := r.contractAttachment(dept, "finance_evidence", contract, v[receiptFile])
	if err != nil {
		return "", false, err
	}
	r.field = "到账金额"
	account := "public"
	if v["账户类型"] == "对私" {
		account = "private"
	}
	id, err := finance.ImportReceipt(r.ctx, r.tx, r.session.Actor, contract, finance.ReceiptInput{
		Key: number, ReceivedOn: v["到账日期"], DueOn: v["余款到期日"], Amount: v["到账金额"], AccountType: account, Company: v["收款单位"], EvidenceID: file,
	})
	var p *core.Problem
	if errors.As(err, &p) && p.Code == "receipt_not_due" {
		return "", false, rejected("到账不能早于签约或超过未收金额；有余款时须填写不早于到账日的余款到期日。")
	}
	if err != nil {
		return "", false, err
	}
	_, err = r.tx.Exec(r.ctx, `INSERT INTO fin_receipt_imports(receipt_id,receipt_number,digest) VALUES($1,$2,$3)`, id, number, digest)
	return summary + " · 本笔收款前未收 " + balance, false, err
}
