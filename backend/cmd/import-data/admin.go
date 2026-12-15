package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

// Mounted only on the isolated operator mux, never the employee API. A business
// login, including a preview or a director binding, is not an operator credential.
type administration struct {
	pool     *pgxpool.Pool
	accounts *identity.Service
}

type approval struct {
	Operator string `json:"operator"`
	Reason   string `json:"reason"`
}

func registerAdmin(api *http.ServeMux, pool *pgxpool.Pool) {
	a := &administration{pool, identity.New(pool)}
	api.HandleFunc("GET /private/admin/{view}", a.list)
	command(api, a, "unit", a.unit)
	command(api, a, "create", a.create)
	for _, action := range []string{"rename", "grant", "disable", "enable", "reset", "revoke", "qualify", "payee"} {
		command(api, a, action, func(ctx context.Context, tx pgx.Tx, in accountChange, reason string) error {
			return a.change(ctx, tx, action, in, reason)
		})
	}
	command(api, a, "policy", a.policy)
	command(api, a, "commission", a.commission)
}

func validText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}
func rejected(message string) error { return core.Fail(422, "invalid_input", message) }
func stale() *core.Problem {
	return core.Fail(409, "stale", "记录不存在或已改变，请刷新列表后重新核对。")
}
func adminError(w http.ResponseWriter, err error) {
	var p *core.Problem
	var db *pgconn.PgError
	if !errors.As(err, &p) {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			p = stale()
		case errors.As(err, &db) && db.Code == "23505":
			p = core.Fail(409, "duplicate", "此编号或授权已经存在，请勿重复提交。")
		case db != nil && (db.Code == "23514" || db.Code == "P0001" || strings.HasPrefix(db.Code, "22")):
			p = core.Fail(422, "invalid_input", "请核对编码、规则参数、时区及适用范围。")
		case db != nil && (db.Code == "23503" || db.Code == "40P01" || db.Code == "40001"):
			p = stale()
		default:
			// Never log operator payloads or driver errors containing parameters.
			slog.Error("operator command failed", "sqlstate", sqlState(err))
			p = core.Fail(500, "unavailable", "未能确认结果，请检查操作日志后再处理。")
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(p.Status)
	reply(w, map[string]string{"error": p.Message})
}
func sqlState(err error) string {
	var db *pgconn.PgError
	if errors.As(err, &db) {
		return db.Code
	}
	return ""
}

func command[T any](mux *http.ServeMux, a *administration, path string, execute func(context.Context, pgx.Tx, T, string) error) {
	mux.HandleFunc("POST /private/admin/"+path, func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			approval
			Data *T `json:"data"`
		}
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		d.DisallowUnknownFields()
		if kind != "application/json" || d.Decode(&msg) != nil || d.Decode(new(any)) != io.EOF || msg.Data == nil {
			adminError(w, rejected("提交内容格式不正确"))
			return
		}
		msg.Operator, msg.Reason = strings.TrimSpace(msg.Operator), strings.TrimSpace(msg.Reason)
		if !validText(msg.Operator, 64) || !validText(msg.Reason, 128) || msg.Reason == "无" || msg.Reason == "待确认" || strings.Contains(msg.Reason, "待核实") || strings.Contains(msg.Reason, "示例") {
			adminError(w, rejected("请填写真实经办人和已核实的审批依据。"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		err := pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('ymt.operator_name',$1,true)`, msg.Operator); err != nil {
				return err
			}
			return execute(core.WithTransaction(ctx, a.pool, tx), tx, *msg.Data, msg.Reason)
		})
		if err != nil {
			adminError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func summarize(ctx context.Context, tx pgx.Tx, summary string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('ymt.change_summary',$1,true)`, summary)
	return err
}

var unitCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,47}$`)

type ruleInput struct {
	Department string
	Sheet      string
	Fields     map[string]string
}

func (a *administration) policy(ctx context.Context, tx pgx.Tx, in ruleInput, reason string) error {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1`, in.Department).Scan(&dept); err != nil {
		return err
	}
	summary := in.Department + " · " + in.Sheet + " · " + in.Fields["版本号"] + in.Fields["版本编号"]
	if in.Sheet == "费用标准" {
		summary += " · " + in.Fields["费用类型"] + " / " + in.Fields["业务类别"]
	}
	if err := summarize(ctx, tx, summary); err != nil {
		return err
	}
	return batch.PublishPolicy(ctx, tx, dept, in.Sheet, reason, in.Fields)
}

type commissionInput struct {
	Department     string
	Origin         string
	Currency       string
	Version        string
	EffectiveFrom  string
	EffectiveUntil string
	Precision      *int
	Rounding       string
	Lines          []map[string]string
}

func (a *administration) commission(ctx context.Context, tx pgx.Tx, in commissionInput, reason string) error {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1`, in.Department).Scan(&dept); err != nil {
		return err
	}
	if err := summarize(ctx, tx, in.Department+" · "+in.Version+" · "+in.Currency+" · "+in.EffectiveFrom); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"departmentId": dept, "origin": in.Origin, "currency": in.Currency, "version": in.Version, "effectiveFrom": in.EffectiveFrom,
		"effectiveUntil": in.EffectiveUntil, "precision": in.Precision, "rounding": in.Rounding, "approvalRef": reason, "lines": in.Lines})
	if err != nil {
		return err
	}
	_, err = acquisition.PublishFeePolicy(ctx, a.pool, bytes.NewReader(data))
	var p *core.Problem
	if errors.As(err, &p) && p.Status == 422 {
		return rejected("签约计费参数无效，请检查明细编号、受益人、来源、计算基数及金额或比例。")
	}
	return err
}
