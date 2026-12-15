// Package batch implements the offline, operator-only workbook import. The HTTP
// business API and preview bindings never receive an import capability.
package batch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/files"
)

type Input struct {
	Name string
	Data []byte
}

type Issue struct {
	Book    string `json:"book"`
	Sheet   string `json:"sheet"`
	Row     int    `json:"row"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type row struct {
	Book, Sheet, Key string // 01..09, exact Chinese tab name, first column
	Line             int
	V                map[string]string // exact column names without * or △, canonical dates and decimals
	Files            map[string][]byte // attachment field name -> verified contents
	Meta             map[string]string // cover metadata by label
	Zone             *time.Location
}

func (r *row) get(field string) string { return r.V[field] }
func (r *row) yes(field string) bool   { return r.get(field) == "是" }
func (r *row) instant(field string) time.Time {
	if r.get(field) == "" {
		return time.Time{}
	}
	t, _ := time.ParseInLocation("2006-01-02 15:04", r.get(field), r.Zone)
	return t
}
func (r *row) list(field string) []string {
	return strings.FieldsFunc(r.get(field), func(c rune) bool { return c == '；' || c == ';' })
}
func (r *row) issue(field, message string) Issue {
	return Issue{r.Book, r.Sheet, r.Line, field, message}
}

type rowError struct {
	issue Issue
	cause error
}

func (e *rowError) Error() string {
	return fmt.Sprintf("%s 第%d行 %s：%s", e.issue.Sheet, e.issue.Row, e.issue.Field, e.issue.Message)
}
func (e *rowError) Unwrap() error               { return e.cause }
func (r *row) fail(field, message string) error { return &rowError{issue: r.issue(field, message)} }

type packet struct {
	Department string // external department code, one per upload
	Rows       []*row
	Issues     []Issue
}

type run struct {
	ctx        context.Context
	pool       *pgxpool.Pool
	tx         pgx.Tx
	store      *domain.Store
	acq        *acquisition.Service
	objects    *files.Service
	code, dept string            // external department code and internal UUID
	roles      map[string]string // role -> external binding code for actions without a role column
	rows       map[string][]*row // new rows only; already imported identical rows are excluded
	keys       map[recordKey]*record
	uploads    []files.ImportFile
	archived   map[recordKey]bool
	operators  map[string]string
	commit     bool
}

var (
	taskKinds    = map[string]string{"论文": "paper", "作品集": "portfolio", "竞赛": "competition", "专利": "patent", "文书": "writing", "面试": "interview", "其他": "other"}
	patentTypes  = map[string]string{"软著": "software", "外观": "design", "实用新型": "utility", "发明": "invention"}
	patentGoals  = map[string]string{"申请": "application", "授权": "grant"}
	patentRoutes = map[string]string{"个人": "personal", "学校": "school"}
	patentSteps  = map[string]string{"已办理费减": "fee_reduced", "学校流程已完成": "school_complete", "已受理": "accepted", "已公开": "published", "已授权": "granted"}
)

type recordKey struct{ sheet, key string }
type record struct {
	id       string
	digest   []byte
	row      *row
	previous *row
	matched  bool
	applied  bool
}
