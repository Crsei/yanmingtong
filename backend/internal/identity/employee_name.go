package identity

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

var employeeNamePattern = regexp.MustCompile(`^\p{L}[\p{L}\p{M}\p{Nd} .'’·_-]*$`)

// EmployeeName is intentionally separate from normalize: administrator commands
// and account recovery must still resolve a fixed identifier, not a display name.
func EmployeeName(raw string) bool {
	name := strings.TrimSpace(raw)
	return validName(name) && employeeNamePattern.MatchString(name)
}

// EmployeeByName resolves a unique, active employee, not a student or a
// privileged account. Absence and ambiguity both return pgx.ErrNoRows.
func EmployeeByName(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	if !EmployeeName(name) {
		return "", pgx.ErrNoRows
	}
	var uid string
	err := tx.QueryRow(ctx, `SELECT user_id::text FROM employee_login_names WHERE name_key=lower($1)`, strings.TrimSpace(name)).Scan(&uid)
	return uid, err
}
