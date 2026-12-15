package batch

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the operator also runs in the deployment's scratch image
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/inbox"
)

type Service struct {
	pool    *pgxpool.Pool
	store   *domain.Store
	objects *files.Service
	acq     *acquisition.Service
	secret  [32]byte
}

func New(pool *pgxpool.Pool, objects *files.Service, jobs *inbox.Service) *Service {
	s := &Service{pool: pool, store: &domain.Store{DB: pool, Jobs: jobs}, objects: objects, acq: acquisition.New(pool, objects, jobs)}
	rand.Read(s.secret[:])
	return s
}

type Options struct {
	Operator, Approval string
	Roles              map[string]string
	// Both fields are required only for a commit. An invalid or expired preview
	// can never silently turn into approval of the latest version.
	Confirm, Digest string
}

type Counts struct {
	Created  int `json:"created"`
	Archived int `json:"archived"`
	Skipped  int `json:"skipped"`
}
type SheetResult struct {
	Book  string `json:"book"`
	Sheet string `json:"sheet"`
	Counts
}
type Report struct {
	Department string `json:"department"`
	Total      int    `json:"total"`
	Counts
	Sheets  []*SheetResult `json:"sheets"`
	Issues  []Issue        `json:"issues"`
	Digest  string         `json:"digest,omitempty"`
	BatchID string         `json:"batchId,omitempty"`
	Error   string         `json:"error,omitempty"`
}

func (s *Service) Process(ctx context.Context, inputs []Input, opts Options, commit bool) Report {
	opts.Operator = strings.TrimSpace(opts.Operator)
	opts.Approval = strings.TrimSpace(opts.Approval)
	if opts.Operator == "" || opts.Approval == "" || utf8.RuneCountInString(opts.Operator) > 128 || utf8.RuneCountInString(opts.Approval) > 256 || strings.ContainsRune(opts.Approval+opts.Operator, 0) {
		return Report{Error: "请填写经办人（128 字以内）和本次授权依据（256 字以内）"}
	}
	p, err := parse(inputs)
	if err != nil {
		return Report{Error: err.Error()}
	}
	result := Report{Department: p.Department, Total: len(p.Rows), Issues: p.Issues}
	if len(p.Issues) > 0 {
		return result
	}
	if len(p.Rows) == 0 || p.Department == "" {
		return Report{Error: "没有可导入的记录，请先填好首页并从第 5 行开始录入"}
	}
	if commit && (opts.Confirm != p.Department || opts.Digest == "") {
		return Report{Error: "请先预检并输入完整部门编码"}
	}
	if err = s.apply(ctx, p, inputs, opts, commit, &result); err != nil {
		failed := Report{Department: p.Department, Total: len(p.Rows)}
		var rowErr *rowError
		if errors.As(err, &rowErr) {
			failed.Issues = []Issue{rowErr.issue}
		} else {
			failed.Error = message(err)
		}
		return failed
	}
	return result
}

func (s *Service) apply(ctx context.Context, p *packet, inputs []Input, opts Options, commit bool, result *Report) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if _, err = tx.Exec(ctx, `SELECT set_config('ymt.operator_name',$1,true)`, opts.Operator); err != nil {
		return err
	}
	// One import at a time, including across local processes and departments:
	// employee identifiers are global. Ordinary traffic still uses row locks.
	var ok bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(1731953502,23)`).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return core.Fail(409, "busy", "另一批数据正在处理，请稍后重试")
	}
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout = '10s'`); err != nil {
		return err
	}
	r := &run{ctx: core.WithTransaction(ctx, s.pool, tx), pool: s.pool, tx: tx, store: s.store, acq: s.acq, objects: s.objects, code: p.Department, roles: opts.Roles, operators: map[string]string{}, commit: commit, rows: map[string][]*row{}, keys: map[recordKey]*record{}, archived: map[recordKey]bool{}}
	err = tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1 FOR SHARE`, r.code).Scan(&r.dept)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	before := r.dept
	if err = r.index(p.Rows); err != nil {
		return err
	}
	if r.dept == "" && len(r.rows["部门"]) == 0 {
		return p.Rows[0].fail("部门编码", "该部门不存在，请先提交 01 的部门、人员和岗位授权")
	}
	for _, step := range []func() error{r.organization, r.sales, r.studentAccounts, r.students, r.finance, r.content} {
		if err = step(); err != nil {
			return err
		}
	}
	if err = r.archive("待核实", nil); err != nil {
		return err
	}
	if r.dept == "" {
		return core.Fail(422, "department", "没有有效的部门记录")
	}
	bySheet := make(map[string]*SheetResult)
	for _, x := range p.Rows {
		k := recordKey{x.Sheet, x.Key}
		v := r.keys[k]
		name := x.Book + x.Sheet
		stat := bySheet[name]
		if stat == nil {
			stat = &SheetResult{Book: x.Book, Sheet: x.Sheet}
			bySheet[name] = stat
			result.Sheets = append(result.Sheets, stat)
		}
		switch {
		case v.matched:
			stat.Skipped++
			result.Skipped++
		case !v.applied:
			return x.fail("", "缺少可应用的处理结果，整批未提交")
		case r.archived[k]:
			stat.Archived++
			result.Archived++
		default:
			stat.Created++
			result.Created++
		}
	}
	if result.Created+result.Archived == 0 {
		return nil
	}
	if err = r.save(p.Rows, opts, result); err != nil {
		return err
	}
	// Include deferrable business constraints in preview as well as commit.
	if _, err = tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return err
	}
	expires := time.Now().Add(15 * time.Minute).Unix()
	if commit {
		first, _, _ := strings.Cut(opts.Digest, ".")
		expires, _ = strconv.ParseInt(first, 10, 64)
	}
	mac := hmac.New(sha256.New, s.secret[:])
	enc := json.NewEncoder(mac)
	for _, input := range inputs {
		enc.Encode(input.Name)
		enc.Encode(sha256.Sum256(input.Data))
	}
	enc.Encode(expires)
	enc.Encode(before)
	enc.Encode(r.code)
	enc.Encode(opts.Operator)
	enc.Encode(opts.Approval)
	enc.Encode(opts.Roles)
	enc.Encode(r.operators)
	enc.Encode(bySheet)
	proof := fmt.Sprintf("%d.%s", expires, hex.EncodeToString(mac.Sum(nil)))
	if !commit {
		result.BatchID = ""
		result.Digest = proof
		return tx.Rollback(ctx)
	}
	if expires < time.Now().Unix() || !hmac.Equal([]byte(proof), []byte(opts.Digest)) {
		return core.Fail(409, "stale", "预检已过期或文件、操作信息、导入计划已变化，请重新预检")
	}
	if err = r.objects.StoreImports(ctx, tx, r.uploads); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return core.Fail(503, "unknown_commit", "无法确认提交结果。请先查阅批次记录，再用原文件预检，切勿修改编号。")
	}
	return nil
}

func (r *run) save(rows []*row, opts Options, result *Report) error {
	err := r.tx.QueryRow(r.ctx, `INSERT INTO data_batches(department_id,operator_name,approval,applied,archived,skipped) VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, r.dept, opts.Operator, opts.Approval, result.Created, result.Archived, result.Skipped).Scan(&result.BatchID)
	if err != nil {
		return err
	}
	// COPY from the parsed rows, without building another full-size data matrix.
	idx := 0
	_, err = r.tx.CopyFrom(r.ctx, pgx.Identifier{"batch_rows"}, []string{"department_id", "batch_id", "book", "sheet", "external_key", "line", "digest", "data", "meta", "target_id", "review_only"}, pgx.CopyFromFunc(func() ([]any, error) {
		for idx < len(rows) {
			x := rows[idx]
			idx++
			k := recordKey{x.Sheet, x.Key}
			v := r.keys[k]
			if v.matched {
				continue
			}
			return []any{r.dept, result.BatchID, x.Book, x.Sheet, x.Key, x.Line, v.digest, x.V, x.Meta, v.id, r.archived[k]}, nil
		}
		return nil, nil
	}))
	if err != nil {
		return err
	}
	for _, x := range rows {
		if !r.archived[recordKey{x.Sheet, x.Key}] {
			continue
		}
		for field, data := range x.Files {
			if _, err = r.tx.Exec(r.ctx, `INSERT INTO batch_evidence VALUES($1,$2,$3,$4,$5)`, r.dept, x.Sheet, x.Key, field, data); err != nil {
				return located(x, err)
			}
		}
	}
	return core.Audit(r.ctx, r.tx, core.Actor{}, "batch.import", "data_batch", result.BatchID, opts.Operator+"："+opts.Approval, 1)
}
