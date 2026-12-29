package batch

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
)

// Identity is independent of the file name, row order and cover version. The
// same business key with different contents is a correction, never an upsert.
func fingerprint(x *row) []byte {
	files := map[string][sha256.Size]byte{}
	for field, data := range x.Files {
		files[field] = sha256.Sum256(data)
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode(x.Meta["时区"])
	enc.Encode(x.V)
	enc.Encode(files)
	return h.Sum(nil)
}

func (r *run) index(rows []*row) error {
	sheets, ids := make([]string, 0, len(rows)), make([]string, 0, len(rows))
	for _, x := range rows {
		if x.Meta["数据截至"] != rows[0].Meta["数据截至"] || x.Meta["时区"] != rows[0].Meta["时区"] {
			return x.fail("填写说明", "不同工作簿的截止时点或时区不一致，请统一后再提交")
		}
		switch x.Sheet {
		case "对账基准":
			x.Key += "@" + x.Meta["数据截至"]
		case "待核实":
			if x.get("处理状态") == "待确认" || x.get("复核结果或依据") == "" {
				return x.fail("处理状态", "请先核实并补充复核依据；未解决事项不能混入正式批次")
			}
			x.Key = x.Book + ":" + x.Key
		}
		if x.Sheet == "签约合同" || x.Sheet == "合同收款" {
			var used bool
			err := r.tx.QueryRow(r.ctx, `SELECT CASE WHEN $1='签约合同'
 THEN EXISTS(SELECT FROM acq_contract_imports WHERE lower(contract_number)=lower($2))
 ELSE EXISTS(SELECT FROM fin_receipt_imports WHERE lower(receipt_number)=lower($2)) END`, x.Sheet, x.Key).Scan(&used)
			if err != nil {
				return err
			}
			if used {
				return x.fail("首列编号", "该编号已通过管理台导入，不能重复入账")
			}
		}
		k := recordKey{x.Sheet, x.Key}
		if r.keys[k] != nil {
			return x.fail("首列编号", "同一工作表的业务编号重复，请检查其他文件")
		}
		r.keys[k] = &record{row: x, digest: fingerprint(x)}
		sheets = append(sheets, x.Sheet)
		ids = append(ids, x.Key)
	}
	// “不迁移” is not permission to import a conflicting original row.
	var excluded map[recordKey]*row
	for _, x := range rows {
		if x.Sheet == "待核实" && x.get("处理状态") == "不迁移" {
			if excluded == nil {
				excluded = map[recordKey]*row{}
			}
			excluded[recordKey{x.get("原工作表"), x.get("业务编号或原行号")}] = x
		}
	}
	if len(excluded) > 0 {
		for _, x := range rows {
			for _, key := range []string{x.Key, fmt.Sprint(x.Line)} {
				if skip := excluded[recordKey{x.Sheet, key}]; skip != nil && skip.Book == x.Book {
					return skip.fail("业务编号或原行号", "标记为不迁移的记录仍在原表，请从正式填报区移除并核实编号")
				}
			}
		}
	}
	if r.dept != "" {
		cur, err := r.tx.Query(r.ctx, `SELECT b.sheet,b.external_key,b.digest,b.target_id,nullif(b.corrected,'{}'::jsonb) FROM batch_row_history b
   JOIN unnest($2::text[],$3::text[]) i(s,k) ON b.sheet=i.s AND b.external_key=i.k WHERE b.department_id=$1`, r.dept, sheets, ids)
		if err != nil {
			return err
		}
		defer cur.Close()
		for cur.Next() {
			var k recordKey
			var digest []byte
			var target string
			var corrected map[string]string
			if err = cur.Scan(&k.sheet, &k.key, &digest, &target, &corrected); err != nil {
				return err
			}
			v := r.keys[k]
			if !bytes.Equal(v.digest, digest) {
				return v.row.fail("首列编号", "此编号已导入，内容或附件不同。请按原业务更正流程处理，不会覆盖。")
			}
			v.id, v.matched = target, true
			// Replay is judged against the original evidence. Subsequent
			// references in a mixed packet must see the corrected values.
			for field, value := range corrected {
				v.row.V[field] = value
			}
		}
		if err := cur.Err(); err != nil {
			return err
		}
	}
	for _, x := range rows {
		if !r.keys[recordKey{x.Sheet, x.Key}].matched {
			r.rows[x.Sheet] = append(r.rows[x.Sheet], x)
		}
	}
	return nil
}

func (r *run) previous(k recordKey) (*record, error) {
	if v := r.keys[k]; v != nil {
		return v, nil
	}
	v := &record{matched: true}
	x := &row{Sheet: k.sheet, Key: k.key}
	if r.dept == "" {
		return nil, missing(k)
	}
	err := r.tx.QueryRow(r.ctx, `SELECT book,line,target_id,data||corrected,meta FROM batch_row_history WHERE department_id=$1 AND sheet=$2 AND external_key=$3`, r.dept, k.sheet, k.key).Scan(&x.Book, &x.Line, &v.id, &x.V, &x.Meta)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, missing(k)
	}
	if err != nil {
		return nil, err
	}
	x.Zone, err = time.LoadLocation(x.Meta["时区"])
	if err != nil {
		return nil, err
	}
	v.previous = x
	r.keys[k] = v
	return v, nil
}
func missing(k recordKey) error {
	return core.Fail(422, "missing_reference", fmt.Sprintf("本部门的「%s」中找不到编号 %s，请同批提交或先导入对应记录", k.sheet, k.key))
}
func (r *run) source(sheet, key string) (*row, error) {
	v, err := r.previous(recordKey{sheet, key})
	if err != nil {
		return nil, err
	}
	if v.row != nil {
		return v.row, nil
	}
	return v.previous, nil
}
func (r *run) id(sheet, key string) (string, error) {
	v, err := r.previous(recordKey{sheet, key})
	if err != nil {
		return "", err
	}
	if v.id == "" {
		return "", core.Fail(422, "not_active", fmt.Sprintf("「%s」编号 %s 尚无可关联的业务记录", sheet, key))
	}
	return v.id, nil
}
func (r *run) optional(sheet, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	return r.id(sheet, key)
}

func (r *run) each(sheet string, fn func(*row) (string, error)) error {
	for _, x := range r.rows[sheet] {
		v := r.keys[recordKey{x.Sheet, x.Key}]
		if v.applied {
			return x.fail("", "此行已处理，已停止重复写入")
		}
		id, err := fn(x)
		if err != nil {
			return located(x, err)
		}
		v.id, v.applied = id, true
	}
	return nil
}
func (r *run) archive(sheet string, validate func(*row) error) error {
	return r.each(sheet, func(x *row) (string, error) {
		if validate != nil {
			if err := validate(x); err != nil {
				return "", err
			}
		}
		r.archived[recordKey{x.Sheet, x.Key}] = true
		return "", nil
	})
}

func (r *run) actor(code string, roles ...string) (core.Actor, error) {
	var a core.Actor
	id, err := r.id("岗位授权", code)
	if err != nil {
		return a, err
	}
	err = r.tx.QueryRow(r.ctx, `SELECT user_id::text,id::text,role,department_id::text FROM edu_active_bindings WHERE department_id=$1 AND id=$2`, r.dept, id).Scan(&a.UserID, &a.BindingID, &a.Role, &a.DepartmentID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(roles) > 0 && !slices.Contains(roles, a.Role)) {
		return a, core.Fail(422, "binding", "身份号 "+code+" 的岗位不符、已停用或不在有效期内")
	}
	if err != nil {
		return a, err
	}
	return a, core.CheckActive(r.ctx, r.tx, a)
}

func (r *run) staff(role string) (core.Actor, error) {
	if code := r.roles[role]; code != "" {
		return r.actor(code, role)
	}
	var a core.Actor
	cur, err := r.tx.Query(r.ctx, `SELECT user_id::text,id::text FROM edu_active_bindings WHERE department_id=$1 AND role=$2 LIMIT 2`, r.dept, role)
	if err != nil {
		return a, err
	}
	defer cur.Close()
	n := 0
	for cur.Next() {
		n++
		if err := cur.Scan(&a.UserID, &a.BindingID); err != nil {
			return a, err
		}
	}
	if err = cur.Err(); err != nil {
		return a, err
	}
	if n != 1 {
		return a, core.Fail(422, "operator", "请在经办岗位中指定唯一有效的身份号："+role)
	}
	a.DepartmentID, a.Role = r.dept, role
	// Fresh bindings have different UUIDs in a rollback preview. Sign their
	// stable external code instead, so an operator change invalidates approval.
	stable := a.BindingID
	for _, x := range r.rows["岗位授权"] {
		if r.keys[recordKey{x.Sheet, x.Key}].id == a.BindingID {
			stable = "new:" + x.Key
			break
		}
	}
	r.operators[role] = stable
	return a, core.CheckActive(r.ctx, r.tx, a)
}
func (r *run) attach(x *row, field, purpose, parent string, a core.Actor) (string, error) {
	id, f, err := r.objects.PrepareImport(r.ctx, r.tx, a, a.DepartmentID, purpose, parent, path.Base(x.get(field)), x.Files[field])
	if err != nil {
		return "", &rowError{x.issue(field, message(err)), err}
	}
	r.uploads = append(r.uploads, f)
	return id, nil
}

func located(x *row, err error) error {
	var e *rowError
	if errors.As(err, &e) {
		return err
	}
	return &rowError{x.issue("", message(err)), err}
}

// Never expose SQL details, values from indexes, storage URLs or connection
// errors. A failed row and the domain's safe validation message are enough.
func message(err error) string {
	var p *core.Problem
	if errors.As(err, &p) {
		fields := make([]string, 0, len(p.Fields))
		for k := range p.Fields {
			fields = append(fields, k)
		}
		slices.Sort(fields)
		if len(fields) > 0 {
			return p.Message + "（" + strings.Join(fields, "、") + "）"
		}
		return p.Message
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return "业务编号、登录标识或唯一关系已存在，请核对原记录"
		case "23503":
			return "关联记录不存在或部门不一致"
		case "23514", "P0001", "22P02", "22003", "22007":
			return "字段、时间、金额或审批条件不符合业务约束"
		case "40001", "40P01", "55P03":
			return "数据正在被其他操作更改，请稍后重新预检"
		}
		return "数据库无法处理本次导入（" + pg.Code + "）"
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "未找到有权操作的对象，请检查部门、岗位和关联编号"
	}
	return "导入未完成，请检查数据库、对象存储和服务状态"
}
