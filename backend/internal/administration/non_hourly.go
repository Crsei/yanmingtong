package administration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/identity"
)

type NonHourlyInput struct {
	Department       string `json:"department,omitempty"`
	EmployeeID       string `json:"employeeId,omitempty"` // A binding, not an account chosen by the client.
	Period           string `json:"period"`
	Subject          string `json:"subject,omitempty"`
	Content          string `json:"content"`
	Category         string `json:"category"`
	Amount           string `json:"amount"`
	ProofURL         string `json:"proofUrl,omitempty"`
	ProofFileID      string `json:"proofFileId,omitempty"`
	AttendanceFileID string `json:"attendanceFileId,omitempty"`
	Reference        string `json:"reference,omitempty"`
}

type NonHourlyReviewInput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type NonHourlyRecord struct {
	ID               string `json:"id"`
	Period           string `json:"period"`
	EmployeeName     string `json:"employeeName"`
	Reference        string `json:"reference"`
	Category         string `json:"category"`
	Content          string `json:"content"`
	Amount           string `json:"amount"`
	Subject          string `json:"subject,omitempty"`
	ProofURL         string `json:"proofUrl,omitempty"`
	ProofFileID      string `json:"proofFileId,omitempty"`
	AttendanceFileID string `json:"attendanceFileId,omitempty"`
	State            string `json:"state"`
	Reason           string `json:"reason,omitempty"`
	CanReview        bool   `json:"canReview"`
}

type NonHourlyPage struct {
	Items      []NonHourlyRecord `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func (s *Service) authorizeNonHourly(ctx context.Context, tx pgx.Tx, session identity.Session, department string) error {
	if session.SystemPreview || session.PreviewAdminID != "" {
		return outsideDepartment()
	}
	if session.SystemAdmin || session.DepartmentAdmin {
		if err := s.auth.AuthorizeSystem(ctx, tx, session); err != nil {
			return err
		}
	} else {
		if session.Actor.Role != "teacher" && session.Actor.Role != "finance" {
			return outsideDepartment()
		}
		if err := s.auth.AuthorizeEmployee(ctx, tx, session); err != nil {
			return err
		}
	}
	if !session.SystemAdmin && department != "" {
		return requireDepartmentRow(tx.QueryRow(ctx, `SELECT true FROM departments WHERE id=$1 AND code=$2 FOR SHARE`, session.Actor.DepartmentID, department))
	}
	return nil
}

const nonHourlyColumns = `r.id::text,r.period,u.display_name,r.reference,r.category,r.content,r.amount::text,r.subject,
 coalesce(r.proof_url,''),coalesce(r.proof_file_id::text,''),coalesce(r.attendance_file_id::text,''),
 CASE v.decision WHEN 'verify' THEN 'verified' WHEN 'reject' THEN 'rejected' ELSE 'pending' END,coalesce(v.reason,''),
 v.record_id IS NULL AND $1<>'' AND nullif($1,'')::uuid NOT IN (r.employee_id,r.creator_id)`

const nonHourlyJoins = ` JOIN users u ON u.id=r.employee_id LEFT JOIN fin_non_hourly_reviews v ON v.record_id=r.id `

func (s *Service) ListNonHourlyRecords(ctx context.Context, session identity.Session, department, cursor string, limit *int) (NonHourlyPage, error) {
	var page NonHourlyPage
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.authorizeNonHourly(ctx, tx, session, department); err != nil {
			return err
		}
		n := 20
		if limit != nil {
			n = *limit
		}
		if n < 1 || n > 100 || cursor != "" && !registrationID(cursor) {
			return rejected("请核对分页参数。")
		}
		var reviewer, employee, deptID string
		if !session.SystemAdmin {
			deptID = session.Actor.DepartmentID
		}
		switch session.Actor.Role {
		case "finance":
			reviewer = session.Actor.UserID
		case "teacher":
			employee = session.Actor.UserID
		}
		rows, err := tx.Query(ctx, `WITH visible AS NOT MATERIALIZED (
 SELECT r.* FROM fin_non_hourly_records r JOIN departments d ON d.id=r.department_id
 WHERE ($2='' OR r.department_id=nullif($2,'')::uuid) AND ($3='' OR d.code=$3)
 AND ($4='' OR r.employee_id=nullif($4,'')::uuid))
 SELECT `+nonHourlyColumns+` FROM visible r`+nonHourlyJoins+`
 WHERE $5='' OR (r.created_at,r.id)<(SELECT created_at,id FROM visible WHERE id=nullif($5,'')::uuid)
 ORDER BY r.created_at DESC,r.id DESC LIMIT $6`, reviewer, deptID, department, employee, cursor, n+1)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[NonHourlyRecord])
		if len(page.Items) > n {
			page.NextCursor = page.Items[n-1].ID
			page.Items = page.Items[:n]
		}
		return err
	})
	return page, err
}

// Only called with the ID just inserted or independently reviewed by this transaction.
func nonHourlyResult(ctx context.Context, tx pgx.Tx, id string) (NonHourlyRecord, error) {
	rows, err := tx.Query(ctx, `SELECT `+nonHourlyColumns+` FROM fin_non_hourly_records r`+nonHourlyJoins+`WHERE r.id=$2`, "", id)
	if err != nil {
		return NonHourlyRecord{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[NonHourlyRecord])
}

type nonHourlyEmployee struct {
	department, user, binding string
}

// Manual selection pins one appointment. Import has already resolved a unique
// account, so multiple active appointments in the same department are harmless.
func resolveNonHourlyEmployee(ctx context.Context, tx pgx.Tx, code, binding, user string) (nonHourlyEmployee, error) {
	var e nonHourlyEmployee
	err := tx.QueryRow(ctx, `SELECT b.department_id::text,b.user_id::text,b.binding_id::text
 FROM system_workspace_targets b JOIN departments d ON d.id=b.department_id
 WHERE d.code=$1 AND b.role NOT IN ('student','guest')
 AND (b.binding_id=nullif($2,'')::uuid OR b.user_id=nullif($3,'')::uuid)
 ORDER BY b.binding_id LIMIT 1 FOR SHARE OF b,d`, code, binding, user).Scan(&e.department, &e.user, &e.binding)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, rejected("未匹配到本部门在岗员工，请核对员工身份和部门。")
	}
	return e, err
}

func (in *NonHourlyInput) prepare(user string) (string, error) {
	layout := time.DateOnly
	if len(in.Period) == 7 {
		layout = "2006-01"
	}
	if date, err := time.Parse(layout, in.Period); err != nil || date.Year() == 0 {
		return "日期", rejected("请填写有效月份或日期，例如 2026-11 或 2026-11-03。")
	}
	in.Subject, in.Content = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Content)
	in.Category, in.Reference = strings.TrimSpace(in.Category), strings.TrimSpace(in.Reference)
	in.ProofURL = strings.TrimSpace(in.ProofURL)
	if in.Subject != "" && !validText(in.Subject, 128) {
		return "学生姓名", rejected("学生姓名或项目限 128 字。")
	}
	if !validText(in.Content, 2048) {
		return "内容", rejected("请填写非课时内容，限 2048 字。")
	}
	if !validText(in.Category, 32) {
		return "类别", rejected("类别应为 1 至 32 字，不得包含控制字符。")
	}
	if !entryAmount.MatchString(in.Amount) || strings.Trim(in.Amount, "0.") == "" {
		return "课时费（元）", rejected("非课时金额须大于零，整数最多 10 位，小数最多 2 位。")
	}
	if in.ProofURL != "" {
		u, err := url.Parse(in.ProofURL)
		if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || !validText(in.ProofURL, 2048) {
			return "录屏或网盘链接", rejected("请填写不带账号密码的 HTTP 或 HTTPS 链接。")
		}
	}
	if in.Reference == "" {
		// Money and attachments are facts to compare on replay, not a way to
		// create a second liability by changing an existing row.
		key := strings.Join([]string{user, in.Period, in.Subject, in.Category, in.Content}, "\x00")
		sum := sha256.Sum256([]byte(key))
		in.Reference = fmt.Sprintf("NH-%x", sum[:12])
	} else if !validText(in.Reference, 80) {
		return "课次编号", rejected("编号限 80 字。")
	}
	return "", nil
}

func (in *NonHourlyInput) checkFiles(ctx context.Context, tx pgx.Tx, a core.Actor) error {
	var proof []byte
	for i, id := range []string{in.ProofFileID, in.AttendanceFileID} {
		if id == "" {
			continue
		}
		if err := domain.RequireFile(ctx, tx, a, "finance_evidence", a.UserID, id); err != nil {
			return err
		}
		var mime string
		var digest []byte
		if err := tx.QueryRow(ctx, `SELECT content_type,sha256 FROM private_files WHERE id=$1 FOR UPDATE`, id).Scan(&mime, &digest); err != nil {
			return err
		}
		if i == 0 {
			proof = digest
		} else if mime != "image/png" && mime != "image/jpeg" || bytes.Equal(proof, digest) {
			return rejected("参会截图须为单独的 PNG 或 JPEG，不能与凭证为同一份文件。")
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM fin_non_hourly_records WHERE proof_file_id=$1 OR attendance_file_id=$1)`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return domain.Conflict("duplicate", "附件已用于其他记录，请单独上传凭证。")
		}
	}
	return nil
}

func (in *NonHourlyInput) save(ctx context.Context, tx pgx.Tx, a core.Actor, e nonHourlyEmployee, reason string) (string, error) {
	if err := in.checkFiles(ctx, tx, a); err != nil {
		return "", err
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO fin_non_hourly_records(department_id,employee_id,creator_id,creator_binding_id,
 reference,period,subject,content,category,amount,proof_url,proof_file_id,attendance_file_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text::numeric,nullif($11,''),nullif($12,'')::uuid,nullif($13,'')::uuid) RETURNING id::text`,
		e.department, e.user, a.UserID, a.BindingID, in.Reference, in.Period, in.Subject, in.Content, in.Category, in.Amount, in.ProofURL, in.ProofFileID, in.AttendanceFileID).Scan(&id)
	if err != nil {
		return "", err
	}
	if err = summarize(ctx, tx, "非课时登记 · "+in.Period+" · "+in.Category+" · "+in.Reference); err != nil {
		return "", err
	}
	return id, core.Audit(ctx, tx, a, "non_hourly.create", "non_hourly_record", id, reason, 1)
}

func (s *Service) CreateNonHourlyRecord(ctx context.Context, session identity.Session, in NonHourlyInput) (NonHourlyRecord, error) {
	var result NonHourlyRecord
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.authorizeNonHourly(ctx, tx, session, in.Department); err != nil {
			return err
		}
		a := session.Actor
		e := nonHourlyEmployee{department: a.DepartmentID, user: a.UserID, binding: a.BindingID}
		if session.SystemAdmin || session.DepartmentAdmin {
			if !unitCode.MatchString(in.Department) || !registrationID(in.EmployeeID) {
				return rejected("请选择部门和在岗员工。")
			}
			var err error
			e, err = resolveNonHourlyEmployee(ctx, tx, in.Department, in.EmployeeID, "")
			if err != nil {
				return err
			}
		} else if a.Role != "teacher" || in.EmployeeID != "" && in.EmployeeID != a.BindingID {
			return outsideDepartment()
		}
		if _, err := in.prepare(e.user); err != nil {
			return err
		}
		id, err := in.save(ctx, tx, a, e, "登记非课时记录")
		if err != nil {
			return err
		}
		result, err = nonHourlyResult(ctx, tx, id)
		return err
	})
	if err != nil {
		return NonHourlyRecord{}, problem(err)
	}
	return result, nil
}

func (s *Service) ReviewNonHourlyRecord(ctx context.Context, session identity.Session, id string, in NonHourlyReviewInput) (NonHourlyRecord, error) {
	var result NonHourlyRecord
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		a := session.Actor
		if a.Role != "finance" {
			return outsideDepartment()
		}
		if err := s.authorizeNonHourly(ctx, tx, session, ""); err != nil {
			return err
		}
		in.Reason = strings.TrimSpace(in.Reason)
		if in.Decision != "verify" && in.Decision != "reject" || in.Reason != "" && !validText(in.Reason, 2048) {
			return rejected("请选择核验结果，说明限 2048 字。")
		}
		var independent bool
		err := tx.QueryRow(ctx, `SELECT $3::uuid NOT IN (employee_id,creator_id) FROM fin_non_hourly_records
 WHERE id=$1 AND department_id=$2`, id, a.DepartmentID, a.UserID).Scan(&independent)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NotFound()
		}
		if err != nil {
			return err
		}
		if !independent {
			return core.Fail(403, "independent_review_required", "登记人和记录所属员工不能核验本人记录。")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO fin_non_hourly_reviews(record_id,reviewer_id,reviewer_binding_id,decision,reason)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT (record_id) DO NOTHING`, id, a.UserID, a.BindingID, in.Decision, in.Reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.Conflict("already_reviewed", "记录已核验，请刷新后查看结果。")
		}
		if err = core.Audit(ctx, tx, a, "non_hourly."+in.Decision, "non_hourly_record", id, "非课时记录核验", 2); err != nil {
			return err
		}
		result, err = nonHourlyResult(ctx, tx, id)
		return err
	})
	if err != nil {
		return NonHourlyRecord{}, problem(err)
	}
	return result, nil
}

func (r *importRun) nonHourlyRow(v map[string]string) (string, bool, error) {
	in := NonHourlyInput{Department: v["部门编码"], Period: v["日期"], Subject: v["学生姓名"], Category: v["类别"],
		Content: v["内容"], Amount: v["课时费（元）"], ProofURL: v["录屏或网盘链接"], Reference: v["课次编号"]}
	r.field = "老师登录标识"
	user, err := r.employeeID(v[r.field])
	if err != nil {
		return "", false, err
	}
	e, err := resolveNonHourlyEmployee(r.ctx, r.tx, in.Department, "", user)
	if err != nil {
		return "", false, err
	}
	r.remember(e.binding)
	if r.field, err = in.prepare(e.user); err != nil {
		return "", false, err
	}
	// Compare original bytes before staging any new files. A missing attachment
	// is distinct from a supplied one, even when the link and amount agree.
	var hashes [2][]byte
	for i, field := range []string{proofName, attendanceName} {
		if name := v[field]; name != "" {
			sum, ok := r.checksums[name]
			if !ok {
				r.field = field
				return "", false, rejected("未选择「" + name + "」，请补选附件或清空文件名。")
			}
			hashes[i] = sum[:]
		}
	}
	summary := fmt.Sprintf("%s · %s · %s · %s · %s · ¥%s", in.Department, in.Period, v["老师登录标识"], in.Category, in.Content, in.Amount)
	if in.Subject != "" {
		summary += " · " + in.Subject
	}
	r.field = "课次编号"
	var existing string
	var matches bool
	err = r.tx.QueryRow(r.ctx, `SELECT r.id::text,r.employee_id=$3 AND r.period=$4 AND r.subject=$5 AND r.category=$6
 AND r.content=$7 AND r.amount=$8::text::numeric AND coalesce(r.proof_url,'')=$9
 AND p.sha256 IS NOT DISTINCT FROM $10::bytea AND a.sha256 IS NOT DISTINCT FROM $11::bytea
 FROM fin_non_hourly_records r LEFT JOIN private_files p ON p.id=r.proof_file_id
 LEFT JOIN private_files a ON a.id=r.attendance_file_id WHERE r.department_id=$1 AND lower(r.reference)=lower($2)`,
		e.department, in.Reference, e.user, in.Period, in.Subject, in.Category, in.Content, in.Amount, in.ProofURL, hashes[0], hashes[1]).Scan(&existing, &matches)
	if err == nil {
		if !matches {
			return "", false, rejected("该编号已用于其他员工、非课时内容、金额或凭证，不覆盖原记录。")
		}
		r.remember(existing)
		return summary, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	if name := v[proofName]; name != "" {
		r.field = proofName
		if in.ProofFileID, err = r.nonHourlyFile(name); err != nil {
			return "", false, err
		}
	}
	if name := v[attendanceName]; name != "" {
		r.field = attendanceName
		if in.AttendanceFileID, err = r.nonHourlyFile(name); err != nil {
			return "", false, err
		}
	}
	r.field = "课次编号"
	id, err := in.save(r.ctx, r.tx, r.session.Actor, e, importReason)
	if err != nil {
		return "", false, err
	}
	r.created[id] = true
	return summary, false, nil
}
