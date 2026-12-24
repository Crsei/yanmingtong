package administration

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/identity"
)

// Serialize name decisions made by both management desks and Excel. A separate
// statement after the lock observes a concurrent creator's committed account.
func lockEmployeeName(ctx context.Context, tx pgx.Tx, name string) error {
	if !validText(name, 128) {
		return rejected("请填写有效员工姓名，最多 128 个字符。")
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1731953503,hashtext(lower($1)))`, name)
	return err
}

const employeeNameTakenQuery = `SELECT EXISTS (SELECT FROM users WHERE lower(btrim(display_name))=lower($1)
	 AND id IS DISTINCT FROM nullif($2::text,'')::uuid) OR EXISTS (SELECT FROM login_identifiers
	 WHERE namespace='employee' AND normalized=upper($1) AND user_id IS DISTINCT FROM nullif($2::text,'')::uuid)`

func employeeNameTaken(ctx context.Context, tx pgx.Tx, name, owner string) (bool, error) {
	var taken bool
	err := tx.QueryRow(ctx, employeeNameTakenQuery, name, owner).Scan(&taken)
	return taken, err
}

const duplicateEmployee = "检测到重名或姓名与工号冲突，请填写唯一登录标识（工号、手机号或邮箱）。同名员工请各自使用登录标识登录和关联。"

func newEmployeeNumber(name string) (string, error) {
	if !identity.EmployeeName(name) {
		return "", rejected("该姓名不适合直接登录，请另填工号、手机号或邮箱。")
	}
	return "YMT-" + strings.ToUpper(rand.Text()[:12]), nil
}

func (r *importRun) rosterIdentifier(name string) (string, error) {
	var identifier string
	err := r.tx.QueryRow(r.ctx, `SELECT i.normalized FROM employee_import_names n
	 JOIN login_identifiers i ON i.user_id=n.user_id AND i.namespace='employee'
	 WHERE n.name_key=lower($1)`, name).Scan(&identifier)
	if errors.Is(err, pgx.ErrNoRows) {
		return newEmployeeNumber(name)
	}
	return identifier, err
}
