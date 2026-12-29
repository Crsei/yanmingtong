package administration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/identity"
)

type ImportInput struct {
	Workbook            []byte
	Archive             [32]byte
	Attachments         map[string][]byte
	Scope, Digest       string
	Department, Teacher string
}

type importPosition struct {
	sheet string
	line  int
}

type importChange struct {
	Sheet         string          `json:"sheet"`
	Row           int             `json:"row"`
	Summary       string          `json:"summary"`
	Skipped       bool            `json:"skipped"`
	Attendance    string          `json:"attendance,omitempty"`
	DuplicateName bool            `json:"duplicateName,omitempty"`
	Attachments   []importPreview `json:"attachments,omitempty"`
}

type ImportResult struct {
	Created           int            `json:"created"`
	Skipped           int            `json:"skipped"`
	PendingAttendance int            `json:"pendingAttendance"`
	Supplemented      int            `json:"supplemented"`
	Rows              []importChange `json:"rows"`
	Issues            []batch.Issue  `json:"issues"`
	Digest            string         `json:"digest,omitempty"`
	BatchID           string         `json:"batchId,omitempty"`
}

const importReason = "管理台批量导入"

type importRun struct {
	*Service
	ctx         context.Context
	tx          pgx.Tx
	session     identity.Session
	objects     *files.Service
	input       ImportInput
	uploads     []files.ImportFile
	checksums   map[string][32]byte
	newAccounts int
	// Bind existing assignments to the preview, but never compare the random
	// UUIDs generated for brand new rows in a rollback-only transaction.
	resolved      []string
	created       map[string]bool
	field         string
	attendance    string
	duplicateName bool
}

func (r *importRun) remember(ids ...string) {
	for _, id := range ids {
		if id != "" && !r.created[id] {
			r.resolved = append(r.resolved, id)
		}
	}
}

// The server holds no pending upload. The receipt covers the authenticated
// session, exact input and the resolved change set, including skipped rows.
func (r *importRun) receipt(session identity.Session, expires int64, plan string) string {
	mac := hmac.New(sha256.New, r.importKey[:])
	enc := json.NewEncoder(mac)
	enc.Encode(session.Actor.BindingID)
	enc.Encode(session.CSRFToken)
	enc.Encode(r.input.Scope)
	enc.Encode(r.input.Department)
	enc.Encode(r.input.Teacher)
	enc.Encode(sha256.Sum256(r.input.Workbook))
	if r.input.Archive != [32]byte{} {
		enc.Encode(r.input.Archive)
	}
	enc.Encode(r.checksums)
	enc.Encode(expires)
	enc.Encode(plan)
	return fmt.Sprintf("%d.%s.%x", expires, plan, mac.Sum(nil))
}

func (s *Service) Import(ctx context.Context, session identity.Session, objects *files.Service, input ImportInput) (ImportResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	contracts := input.Scope == "contracts"
	if session.SystemPreview || session.PreviewAdminID != "" || (!contracts && !session.SystemAdmin && !session.DepartmentAdmin) {
		return ImportResult{}, outsideDepartment()
	}
	delegated := contracts && !session.SystemAdmin
	// Directors pass the system route guard for their local roster. That
	// permission alone must not open the company contract import.
	if delegated && session.DepartmentAdmin {
		allowed, err := s.CanImportContracts(ctx, session)
		if err != nil {
			return ImportResult{}, err
		}
		if !allowed {
			return ImportResult{}, outsideDepartment()
		}
	}
	rows, issues := batch.ReadEntries(input.Workbook, input.Scope)
	for _, row := range rows {
		if delegated && row.Sheet != "合同" {
			return ImportResult{}, core.Fail(403, "receipt_import_forbidden", "当前岗位只能导入合同，请将「收款」表的数据行留空。")
		}
		if row.Sheet == "授课" {
			if row.Fields["部门编码"] == "" {
				row.Fields["部门编码"] = input.Department
			}
			if row.Fields["老师登录标识"] == "" {
				row.Fields["老师登录标识"] = input.Teacher
			}
		}
	}
	r := &importRun{Service: s, session: session, objects: objects, input: input, created: map[string]bool{}, checksums: make(map[string][32]byte, len(input.Attachments))}
	pictures := r.includePictures(rows)
	if len(pictures) > 0 && pictures[0].Row == 0 {
		return ImportResult{Rows: []importChange{}, Issues: pictures}, nil
	}
	issues = append(issues, pictures...)
	for name, data := range r.input.Attachments {
		r.checksums[name] = sha256.Sum256(data)
	}
	stalePreview := core.Fail(409, "stale_preview", "预检已过期或文件、导入范围、人员归属已变化，请重新预检。")
	var expected string
	var expires int64
	if input.Digest != "" {
		stamp, rest, _ := strings.Cut(input.Digest, ".")
		expected, _, _ = strings.Cut(rest, ".")
		expires, _ = strconv.ParseInt(stamp, 10, 64)
		if expires <= time.Now().Unix() || !hmac.Equal([]byte(input.Digest), []byte(r.receipt(session, expires, expected))) {
			return ImportResult{}, stalePreview
		}
	}
	if len(rows) == 0 {
		if input.Digest != "" {
			return ImportResult{}, stalePreview
		}
		return ImportResult{Rows: []importChange{}, Issues: issues}, nil
	}
	blocked := make(map[importPosition]bool)
	var previews map[int][]importPreview
	if contracts {
		issues = append(issues, r.checkContractFiles(rows, blocked)...)
	} else {
		issues = append(issues, r.checkRows(rows, blocked)...)
		var warnings []batch.Issue
		var err error
		previews, warnings, err = r.prepareAttachments(ctx, rows)
		if err != nil {
			return ImportResult{}, err
		}
		issues = append(issues, warnings...)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()
	if delegated {
		err = r.authorizeContractEmployee(ctx, tx)
	} else {
		err = s.auth.AuthorizeSystem(ctx, tx, session)
	}
	if err != nil {
		return ImportResult{}, err
	}
	var available bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(1731953502,23)`).Scan(&available); err != nil {
		return ImportResult{}, err
	}
	if !available {
		return ImportResult{}, core.Fail(409, "busy", "另一批数据正在处理，请稍后再试。")
	}
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '10s'`); err != nil {
		return ImportResult{}, err
	}
	r.tx = tx
	r.ctx = core.WithTransaction(ctx, s.pool, tx)
	if !delegated {
		r.ctx = files.WithSystemAuthorization(r.ctx, func(ctx context.Context, tx pgx.Tx) error {
			return s.auth.AuthorizeSystem(ctx, tx, session)
		})
	}
	if session.DepartmentAdmin && !contracts {
		// Validate the whole input before creating accounts or processing attachments.
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM departments WHERE id=$1 FOR SHARE`, session.Actor.DepartmentID).Scan(&code); err != nil {
			return ImportResult{}, err
		}
		for _, row := range rows {
			if row.Fields["部门编码"] != code {
				return ImportResult{}, core.Fail(403, "department_forbidden", fmt.Sprintf("「%s」第 %d 行不是本部门数据。仅可导入部门 %s 的数据。", row.Sheet, row.Line, code))
			}
		}
	}
	if issues == nil {
		issues = []batch.Issue{}
	}
	result := ImportResult{Rows: make([]importChange, 0, len(rows)), Issues: issues}
	// Invalid spreadsheet rows were removed by the reader. Count each once,
	// even when several cells on that row need attention.
	present := make(map[importPosition]bool, len(rows))
	for _, row := range rows {
		present[importPosition{row.Sheet, row.Line}] = true
	}
	for _, issue := range issues {
		key := importPosition{issue.Sheet, issue.Row}
		if issue.Row > 0 && !present[key] {
			present[key] = true
			result.skip(key, issue.Message)
		}
	}
	for _, row := range rows {
		key := importPosition{row.Sheet, row.Line}
		if blocked[key] {
			result.skip(key, "关键信息有误或编号冲突，请核对预检问题。")
			continue
		}
		r.field, r.attendance, r.duplicateName = "", "", false
		uploads, resolved, accounts := len(r.uploads), len(r.resolved), r.newAccounts
		// Nested operations share this connection. Roll back every effect of
		// a rejected row, including any task, file or account already created.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return ImportResult{}, err
		}
		summary, skipped, err := r.apply(row)
		if err != nil {
			p := problem(err)
			if p.Status != 422 && p.Status != 409 && p.Status != 404 {
				return ImportResult{}, p
			}
			if err := sp.Rollback(ctx); err != nil {
				return ImportResult{}, err
			}
			clear(r.uploads[uploads:])
			r.uploads, r.resolved, r.newAccounts = r.uploads[:uploads], r.resolved[:resolved], accounts
			result.Issues = append(result.Issues, batch.Issue{Sheet: row.Sheet, Row: row.Line, Field: r.field, Message: p.Message})
			result.skip(key, p.Message)
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			return ImportResult{}, err
		}
		group := row.Sheet
		if group == "授课" && row.NonHourly() {
			group = "非课时"
		}
		result.Rows = append(result.Rows, importChange{Sheet: group, Row: row.Line, Summary: summary, Skipped: skipped, Attendance: r.attendance, DuplicateName: r.duplicateName})
		if r.attendance == "pending" {
			result.PendingAttendance++
		}
		if r.attendance == "supplemented" {
			result.Supplemented++
		} else if skipped {
			result.Skipped++
		} else {
			result.Created++
		}
	}
	// A rejected payment must never leave its parent contract looking unpaid.
	if contracts && len(result.Issues) != 0 {
		if input.Digest != "" {
			return ImportResult{}, stalePreview
		}
		return result, nil
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return ImportResult{}, problem(err)
	}
	plan := sha256.New()
	enc := json.NewEncoder(plan)
	enc.Encode(result.Rows)
	enc.Encode(result.Issues)
	enc.Encode(r.resolved)
	actual := hex.EncodeToString(plan.Sum(nil))
	if input.Digest == "" {
		// Thumbnails are derived, never part of a plan or a commit response.
		for i := range result.Rows {
			change := &result.Rows[i]
			if change.Sheet == "授课" || change.Sheet == "非课时" {
				change.Attachments = previews[change.Row]
			}
		}
		if result.Created+result.Supplemented > 0 {
			result.Digest = r.receipt(session, time.Now().Add(15*time.Minute).Unix(), actual)
		}
		return result, nil
	}
	if expires <= time.Now().Unix() || expected != actual {
		return ImportResult{}, stalePreview
	}
	result.BatchID = uuid.NewString()
	summary := fmt.Sprintf("批量导入 · 新增 %d 行 · 跳过 %d 行 · 补证 %d 节 · 未提供参会截图 %d 节 · %s", result.Created, result.Skipped, result.Supplemented, result.PendingAttendance, result.BatchID)
	if err := summarize(ctx, tx, summary); err != nil {
		return ImportResult{}, err
	}
	if err := core.Audit(ctx, tx, session.Actor, "batch.import", "system_import", result.BatchID, importReason, 1); err != nil {
		return ImportResult{}, err
	}
	if err := objects.StoreImports(ctx, tx, r.uploads); err != nil {
		return ImportResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ImportResult{}, core.Fail(503, "unknown_commit", "未能确认结果，请先查询操作日志，再用原表原编号预检。")
	}
	return result, nil
}

func (result *ImportResult) skip(key importPosition, message string) {
	result.Skipped++
	result.Rows = append(result.Rows, importChange{Sheet: key.sheet, Row: key.line, Skipped: true, Summary: "未导入：" + message})
}

func (r *importRun) apply(row batch.EntryRow) (string, bool, error) {
	v := row.Fields
	switch row.Sheet {
	case "合同":
		return r.contractRow(v)
	case "收款":
		return r.receiptRow(v)
	case "部门与专业":
		return r.unitRow(v)
	case "员工":
		return r.employeeRow(v)
	case "学生":
		return r.studentRow(v)
	case "授课":
		if row.NonHourly() {
			return r.nonHourlyRow(v)
		}
		return r.lessonRow(v)
	}
	return "", false, rejected("无法识别工作表。")
}
