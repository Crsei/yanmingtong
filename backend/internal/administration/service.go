// Package administration shares management operations between the system
// administrator API and the separate, locally authenticated operator desk.
package administration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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

type Service struct {
	pool      *pgxpool.Pool
	auth      *identity.Service
	importKey [32]byte
}

func New(pool *pgxpool.Pool, auth *identity.Service) *Service {
	s := &Service{pool: pool, auth: auth}
	rand.Read(s.importKey[:])
	return s
}

func (s *Service) Execute(ctx context.Context, session identity.Session, command string, data json.RawMessage) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.auth.AuthorizeSystem(ctx, tx, session); err != nil {
			return err
		}
		if (command == "deliveryPrice" || command == "deliveryBudget") && !session.DepartmentAdmin {
			return outsideDepartment()
		}
		apply, ok := commands[command]
		if !ok {
			apply, ok = systemOnly[command]
		}
		if !ok {
			return core.Fail(http.StatusNotFound, "not_found", "没有此管理操作。")
		}
		return apply(s, ctx, tx, &session, data)
	})
	if err != nil {
		return problem(err)
	}
	return nil
}

type operation func(*Service, context.Context, pgx.Tx, *identity.Session, json.RawMessage) error

// Write a factual action description, not an assertion of external approval.
// Both desks use the same descriptions and separately attribute the operator.
var commands = map[string]operation{
	"academicHeads": typed("设置专业教务负责人", (*Service).academicHeads),
	"unit":          typed("维护部门或专业", (*Service).unit),
	"create":        typed("新增员工", (*Service).create),
	"rename":        typed("修改员工姓名", (*Service).rename),
	"grant":         typed("添加岗位", (*Service).grant),
	"disable":       typed("停用账号", (*Service).disable),
	"enable":        typed("重新启用账号", (*Service).enable),
	"reset":         typed("重置临时密码", (*Service).reset),
	"revoke":        typed("撤销岗位", (*Service).revoke),
	"qualify":       typed("调整教师授课资格", (*Service).qualify),
	"advisorAccess": typed("调整学管权限", (*Service).advisorAccess),
	"payee":         typed("管理台登记收款对象", (*Service).payee),
	"policy":        typed("管理台发布业务规则", (*Service).policy),
	"commission":    typed("管理台发布签约计费规则", (*Service).commission),
}

// Direct entry requires an authenticated administrator, never the local
// import desk with its operator-supplied display name.
var systemOnly = map[string]operation{
	"crossTeach":        typed("授权跨部门授课", (*Service).crossTeach),
	"deliveryTemplate":  typed("发布合同交付规则", (*Service).deliveryTemplate),
	"deliveryPrice":     typed("设置交付教师结算", (*Service).deliveryPrice),
	"deliveryBudget":    typed("登记交付项目费预算", (*Service).deliveryBudget),
	"offer":             typed("登记游客报价", (*Service).registerOffer),
	"student":           typed("管理员建立学生档案", (*Service).student),
	"studentProfile":    typed("管理员更正学生档案", (*Service).studentProfile),
	"assignment":        typed("管理员指派教师", (*Service).assignment),
	"lesson":            typed("管理员登记授课", (*Service).lesson),
	"lessonCorrection":  typed("管理员更正授课记录", (*Service).lessonCorrection),
	"lessonAttendance":  typed("管理员补交参会时间截图", (*Service).lessonAttendance),
	"lessonDuration":    typed("管理员补录授课时长", (*Service).lessonDuration),
	"financeDepartment": typed("调整财务部门负责人全公司只读权限", (*Service).financeDepartment),
	"contractAccess":    typed("调整岗位批量导入合同权限", (*Service).contractAccess),
}

func decode(r io.Reader, dst any) bool {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

func typed[T any](description string, apply func(*Service, context.Context, pgx.Tx, T, string) error) operation {
	return func(s *Service, ctx context.Context, tx pgx.Tx, session *identity.Session, data json.RawMessage) error {
		var in *T
		if !decode(bytes.NewReader(data), &in) || in == nil {
			return rejected("提交内容格式不正确")
		}
		if session != nil && session.DepartmentAdmin {
			if err := checkDepartmentCommand(ctx, tx, *session, in); err != nil {
				return err
			}
		}
		return apply(s, core.WithTransaction(ctx, s.pool, tx), tx, *in, description)
	}
}

func validText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}
func rejected(message string) *core.Problem { return core.Fail(422, "invalid_input", message) }
func stale() *core.Problem {
	return core.Fail(409, "stale", "记录不存在或已改变，请刷新列表后重新核对。")
}
func problem(err error) *core.Problem {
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
			var state string
			if db != nil {
				state = db.Code
			}
			slog.Error("operator command failed", "sqlstate", state)
			p = core.Fail(500, "unavailable", "未能确认结果，请检查操作日志后再处理。")
		}
	}
	return p
}

func summarize(ctx context.Context, tx pgx.Tx, summary string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('ymt.change_summary',$1,true)`, summary)
	return err
}

var unitCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,47}$`)

type ruleInput struct {
	Department      string
	Sheet           string
	Fields          map[string]string
	ExpectedVersion *int64
	ReplacesID      string
	Lessons         []lessonStandard
}

func (s *Service) policy(ctx context.Context, tx pgx.Tx, in ruleInput, reason string) error {
	if in.Lessons != nil {
		return s.lessonBatch(ctx, tx, in, reason)
	}
	if in.Sheet != "费用标准" && in.ReplacesID != "" {
		return rejected("仅费用标准可指定原标准")
	}
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1`, in.Department).Scan(&dept); err != nil {
		return err
	}
	summary := in.Department + " · " + in.Sheet
	if in.Sheet == "统计规则" {
		summary += " · 临期 " + in.Fields["临期自然日"] + " 天 · 到期当日算逾期 " + in.Fields["到期当日算逾期"]
	}
	if in.Sheet == "费用标准" {
		if in.Fields == nil {
			return rejected("请填写费用标准")
		}
		if in.Fields["版本编号"] == "" {
			in.Fields["版本编号"] = "FY-" + rand.Text()
		}
		if in.ReplacesID != "" {
			if _, err := tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR UPDATE`, dept); err != nil {
				return err
			}
		}
		summary += " · " + in.Fields["版本编号"] + " · " + in.Fields["费用类型"] + " / " + in.Fields["业务类别"]
		if strings.TrimSpace(in.Fields["费用类型"]) == "课时费" {
			reason = strings.TrimSpace(in.Fields["审批依据"])
			if !validText(reason, 256) {
				return rejected("请填写真实的课时费审批依据或批准件编号，最多 256 个字符。")
			}
			summary += " · " + in.Fields["课时方向"] + " · " + in.Fields["生效日"] + " 至 " + in.Fields["失效日"]
		}
	}
	if err := summarize(ctx, tx, summary); err != nil {
		return err
	}
	return batch.PublishPolicy(ctx, tx, dept, in.Sheet, reason, in.Fields, in.ExpectedVersion, in.ReplacesID)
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
	Lines          json.RawMessage // PublishFeePolicy strictly decodes each line.
	NoCommission   bool
	ReplacesID     string
}

func (s *Service) commission(ctx context.Context, tx pgx.Tx, in commissionInput, reason string) error {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1`, in.Department).Scan(&dept); err != nil {
		return err
	}
	if in.Version == "" {
		in.Version = "QY-" + rand.Text()
	}
	if in.NoCommission {
		reason = "管理台发布不计提成规则"
	}
	if err := summarize(ctx, tx, in.Department+" · "+reason+" · "+in.Version+" · "+in.Currency+" · "+in.EffectiveFrom); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"departmentId": dept, "origin": in.Origin, "currency": in.Currency, "version": in.Version, "effectiveFrom": in.EffectiveFrom,
		"effectiveUntil": in.EffectiveUntil, "precision": in.Precision, "rounding": in.Rounding, "approvalRef": reason, "lines": in.Lines,
		"noCommission": in.NoCommission, "replacesId": in.ReplacesID})
	if err != nil {
		return err
	}
	id, err := acquisition.PublishFeePolicy(ctx, s.pool, bytes.NewReader(data))
	var p *core.Problem
	if errors.As(err, &p) && p.Status == 422 {
		return rejected("签约计费参数无效，请检查明细编号、受益人、来源、计算基数及金额或比例。")
	}
	if err != nil || in.NoCommission {
		return err
	}
	return syncCommissionStandards(ctx, tx, id)
}
