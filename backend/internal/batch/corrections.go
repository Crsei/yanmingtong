package batch

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Correction never accepts a database target, table, role or attachment path.
// A missing value is not permission to clear a field or assume revision zero.
type Correction struct {
	Sheet      string  `json:"sheet"`
	Key        string  `json:"key"`
	Department string  `json:"department"`
	Revision   *int    `json:"revision"`
	Field      string  `json:"field"`
	Before     *string `json:"before"`
	After      *string `json:"after"`
	Operator   string  `json:"operator"`
	Reason     string  `json:"reason"`
	Digest     string  `json:"digest,omitempty"`
}

type correctionEvent struct {
	Revision int       `json:"revision"`
	Field    string    `json:"field"`
	Before   string    `json:"before"`
	After    string    `json:"after"`
	Operator string    `json:"operator"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

type correctionRow struct {
	dept, target string
	Book         string            `json:"book"`
	Sheet        string            `json:"sheet"`
	Line         int               `json:"line"`
	Key          string            `json:"key"`
	Department   string            `json:"department"`
	Archived     bool              `json:"archived"`
	Original     map[string]string `json:"original"`
	Corrected    map[string]string `json:"corrected"`
	Revision     int               `json:"revision"`
	Guide        string            `json:"guide"`
	Fields       []correctionField `json:"fields"`
	History      []correctionEvent `json:"history"`
}

func (r *correctionRow) current(field string) string {
	if value, ok := r.Corrected[field]; ok {
		return value
	}
	return r.Original[field]
}

func loadCorrection(ctx context.Context, tx pgx.Tx, id, sheet, key string, lock bool) (correctionRow, error) {
	var r correctionRow
	if uuid.Validate(id) != nil || sheet == "" || key == "" || len(sheet) > 128 || len(key) > 1280 || strings.ContainsRune(sheet+key, 0) {
		return r, core.Fail(400, "location", "请指定批次、工作表和完整业务编号")
	}
	q := `SELECT b.department_id::text,d.code,b.target_id,b.book,b.sheet,b.line,b.external_key,b.review_only,b.data,b.corrected,b.revision
 FROM batch_row_history b JOIN departments d ON d.id=b.department_id WHERE b.batch_id=$1 AND b.sheet=$2 AND b.external_key=$3`
	if lock {
		q += ` FOR SHARE OF d`
	}
	err := tx.QueryRow(ctx, q, id, sheet, key).Scan(&r.dept, &r.Department, &r.target, &r.Book, &r.Sheet, &r.Line, &r.Key, &r.Archived, &r.Original, &r.Corrected, &r.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, core.Fail(404, "location", "该批次没有对应的工作表或业务编号")
	}
	if err != nil {
		return r, err
	}
	p := correctionFields(sheet, r.Archived)
	r.Guide, r.Fields = p.guide, p.fields
	return r, nil
}

// Do not offer signed contacts, claimed referrals or bound identities in the
// form. lockTarget still enforces the restrictions under lock on every POST.
func (r *correctionRow) availableFields(ctx context.Context, tx pgx.Tx) error {
	if r.Archived {
		return nil
	}
	var eligible bool
	var query string
	switch r.Sheet {
	case "客户线索":
		query = `SELECT EXISTS(SELECT FROM acq_leads t WHERE ` + openLeadScope + `)`
	case "博主转介":
		query = `SELECT EXISTS(SELECT FROM acq_referrals t WHERE ` + freeReferralScope + `)`
	case "学生档案":
		var bound bool
		var school, grade, major string
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_student_accounts WHERE student_id=s.id),
 coalesce(e.school,''),coalesce(e.grade,''),coalesce(e.major,'') FROM acq_students s
 LEFT JOIN stu_education e ON e.student_id=s.id WHERE s.id=$1 AND s.department_id=$2`, r.target, r.dept).Scan(&bound, &school, &grade, &major)
		if err != nil {
			return err
		}
		education := r.sameEducation(school, grade, major)
		available := r.Fields[:0]
		for _, f := range r.Fields {
			if f.Name == "核实名" && !bound || f.Name != "核实名" && education {
				available = append(available, f)
			}
		}
		r.Fields = available
		return nil
	default:
		return nil
	}
	if err := tx.QueryRow(ctx, query, r.target, r.dept).Scan(&eligible); err != nil {
		return err
	}
	if !eligible {
		r.Fields = nil
	}
	return nil
}

// CorrectionHistory returns one snapshot and a keyset page, newest first.
func (s *Service) CorrectionHistory(ctx context.Context, id, sheet, key string, before int) (correctionRow, error) {
	var r correctionRow
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		r, err = loadCorrection(ctx, tx, id, sheet, key, false)
		if err == nil {
			err = r.availableFields(ctx, tx)
		}
		if err != nil || r.Revision == 0 {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT revision,field,old_value,new_value,operator_name,reason,created_at FROM batch_corrections
 WHERE department_id=$1 AND sheet=$2 AND external_key=$3 AND ($4::int=0 OR revision<$4) ORDER BY revision DESC LIMIT 20`, r.dept, r.Sheet, r.Key, before)
		if err != nil {
			return err
		}
		r.History, err = pgx.CollectRows(rows, pgx.RowToStructByPos[correctionEvent])
		return err
	})
	return r, err
}

func staleCorrection() error {
	return core.Fail(409, "stale", "原值、版本或更正信息已变化，或核对已过期。请重新打开记录核对。")
}

func (r *correctionRow) validate(in *Correction) (correctionField, error) {
	var f correctionField
	if in.Department != r.Department || in.Revision == nil || *in.Revision != r.Revision || in.Before == nil || *in.Before != r.current(in.Field) {
		return f, staleCorrection()
	}
	for _, candidate := range r.Fields {
		if candidate.Name == in.Field {
			f = candidate
			break
		}
	}
	if f.Name == "" || (f.column == "") != r.Archived {
		return f, core.Fail(422, "field", "该字段不能直接更正。"+r.Guide)
	}
	in.Operator, in.Reason = strings.TrimSpace(in.Operator), strings.TrimSpace(in.Reason)
	if in.Operator == "" || utf8.RuneCountInString(in.Operator) > 128 || strings.IndexFunc(in.Operator, unicode.IsControl) >= 0 || in.Reason == "" || utf8.RuneCountInString(in.Reason) > 1024 || strings.ContainsRune(in.Reason, 0) {
		return f, core.Fail(422, "operator", "请填写经办人（128 字以内）和更正理由及核验依据（1024 字以内）")
	}
	if in.After == nil {
		return f, core.Fail(422, "missing", "请明确填写更正后的值")
	}
	next, err := f.normalize(*in.After)
	if err != nil {
		return f, err
	}
	if next == *in.Before {
		return f, core.Fail(422, "same", "更正前后相同，无需提交")
	}
	in.After = &next
	return f, nil
}

// Bind the exact comparison, including operator, reason, row identity and
// live row stamp. Import proofs cannot be used for a correction or vice versa.
func (s *Service) correctionProof(id, stamp string, in Correction, expires int64) string {
	in.Digest = ""
	mac := hmac.New(sha256.New, s.secret[:])
	enc := json.NewEncoder(mac)
	enc.Encode("batch.correct")
	enc.Encode(id)
	enc.Encode(stamp)
	enc.Encode(in)
	enc.Encode(expires)
	return strconv.FormatInt(expires, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

// Correct previews or confirms one field. The advisory lock is shared with
// imports, so a prior-row reference cannot be resolved mid-correction.
func (s *Service) Correct(ctx context.Context, id string, in Correction, commit bool) (Correction, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Correction{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var ok bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(1731953502,23)`).Scan(&ok); err != nil {
		return Correction{}, err
	}
	if !ok {
		return Correction{}, core.Fail(409, "busy", "正在导入或更正其他数据，请稍后重试")
	}
	if _, err = tx.Exec(ctx, `SET LOCAL lock_timeout = '10s'`); err != nil {
		return Correction{}, err
	}
	r, err := loadCorrection(ctx, tx, id, in.Sheet, in.Key, true)
	if err != nil {
		return Correction{}, err
	}
	field, err := r.validate(&in)
	if err != nil {
		return Correction{}, err
	}
	live, err := r.lockTarget(ctx, tx, field)
	if err != nil {
		return Correction{}, err
	}
	if !commit {
		in.Digest = s.correctionProof(id, live.stamp, in, time.Now().Add(15*time.Minute).Unix())
		return in, nil
	}
	first, _, _ := strings.Cut(in.Digest, ".")
	expires, err := strconv.ParseInt(first, 10, 64)
	if err != nil || expires < time.Now().Unix() || !hmac.Equal([]byte(in.Digest), []byte(s.correctionProof(id, live.stamp, in, expires))) {
		return Correction{}, staleCorrection()
	}
	if _, err = tx.Exec(ctx, `SELECT set_config('ymt.operator_name',$1,true)`, in.Operator); err != nil {
		return Correction{}, err
	}
	if !r.Archived {
		tag, err := tx.Exec(ctx, live.update, r.target, r.dept, *in.After)
		if err != nil {
			return Correction{}, err
		}
		if tag.RowsAffected() != 1 {
			return Correction{}, staleCorrection()
		}
	}
	revision := r.Revision + 1
	_, err = tx.Exec(ctx, `INSERT INTO batch_corrections(department_id,sheet,external_key,revision,field,old_value,new_value,operator_name,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, r.dept, r.Sheet, r.Key, revision, field.Name, *in.Before, *in.After, in.Operator, in.Reason)
	if err != nil {
		return Correction{}, err
	}
	reason := fmt.Sprintf("%s %s 第%d行（%s）· %s：%s", r.Book, r.Sheet, r.Line, r.Key, field.Name, in.Reason)
	if err = core.Audit(ctx, tx, core.Actor{}, "batch.correct", "data_batch", id, reason, int64(revision)); err != nil {
		return Correction{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Correction{}, core.Fail(503, "unknown_commit", "无法确认提交结果，请先重新打开更正记录核对，切勿重复提交。")
	}
	in.Revision, in.Digest = &revision, ""
	return in, nil
}
