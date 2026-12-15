package acquisition

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/inbox"
)

type Service struct {
	db    *pgxpool.Pool
	files *files.Service
	jobs  *inbox.Service
}

func New(db *pgxpool.Pool, objects *files.Service, jobs *inbox.Service) *Service {
	return &Service{db: db, files: objects, jobs: jobs}
}

// Link every business mutation to the same live grant checked by authentication.
func withActor[T any](ctx context.Context, s *Service, a core.Actor, role string, fn func(pgx.Tx) (T, error)) (T, error) {
	var zero T
	if a.Role != role {
		return zero, core.Fail(403, "forbidden", "当前身份无权执行此操作")
	}
	tx, err := core.BeginTx(ctx, s.db)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback(ctx)
	if err = core.CheckActive(ctx, tx, a); err != nil {
		return zero, err
	}
	v, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(ctx); err != nil {
		return zero, err
	}
	return v, nil
}
func invalid(field string) *core.Problem {
	p := core.Fail(422, "invalid_input", "输入不符合要求")
	p.Fields = map[string]string{field: "值无效或缺失"}
	return p
}
func notFound() *core.Problem {
	return core.Fail(404, "not_found", "记录不存在或不在当前身份范围内")
}
func conflict(code, message string) *core.Problem { return core.Fail(409, code, message) }
func validID(s string) bool {
	if len(s) != 36 {
		return false
	}
	v, err := uuid.Parse(s)
	return err == nil && v != uuid.Nil
}
func validDate(s string) bool { d, e := time.Parse(time.DateOnly, s); return e == nil && d.Year() > 0 }

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,4})?$`)

func validMoney(s string) bool { return decimal.MatchString(s) }
func validCurrency(s string) bool {
	return len(s) == 3 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z' && s[2] >= 'A' && s[2] <= 'Z'
}
func textOK(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= max
}
func pageBounds(q PageQuery) (string, int, error) {
	c := q.Cursor
	if c == "" {
		c = uuid.Nil.String()
	} else if !validID(c) {
		return "", 0, invalid("cursor")
	}
	n := q.Limit
	if n == 0 {
		n = 20
	}
	if n < 1 || n > 100 {
		return "", 0, invalid("limit")
	}
	return c, n, nil
}
func finishPage[T any](items []T, limit int, id func(T) string) Page[T] {
	if items == nil {
		items = []T{}
	}
	p := Page[T]{Items: items}
	if len(items) > limit {
		p.Items = items[:limit]
		p.NextCursor = id(items[limit-1])
	}
	return p
}
