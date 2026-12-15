package batch

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/identity"
)

func (r *run) studentAccounts() error {
	// The current batch is not in batch_rows until all domains have succeeded.
	var grants map[string]string
	if len(r.rows["学生登录"]) > 0 {
		grants = make(map[string]string)
		for _, x := range r.rows["岗位授权"] {
			if x.get("岗位") == "学生" {
				grants[r.keys[recordKey{x.Sheet, x.Key}].id] = x.Key
			}
		}
	}
	var accounts *identity.Service
	return r.each("学生登录", func(x *row) (string, error) {
		if err := orgApproval(x, "核验依据"); err != nil {
			return "", err
		}
		date, err := time.ParseInLocation("2006-01-02", x.get("核验日期"), x.Zone)
		if err != nil {
			return "", x.fail("核验日期", "核验日期无效")
		}
		if err := orgApprovedAt(x, "核验日期", date); err != nil {
			return "", err
		}
		verifier, err := r.actor(x.get("核验人身份号"), "academic", "director")
		if err != nil {
			return "", err
		}
		sid, err := r.id("学生档案", x.Key)
		if err != nil {
			return "", err
		}
		student, err := r.source("学生档案", x.Key)
		if err != nil {
			return "", err
		}
		name := student.get("核实名")
		var bound bool
		err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM edu_student_accounts a WHERE a.student_id=s.id)
			FROM acq_students s WHERE s.id=$1::uuid AND s.department_id=$2::uuid AND s.customer_name=$3
			AND EXISTS(SELECT FROM acq_contracts c WHERE c.student_id=s.id AND c.department_id=s.department_id)
			FOR UPDATE OF s`, sid, r.dept, name).Scan(&bound)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", x.fail("学生编号", "须对应本部门已签约且核实名一致的学生档案")
		}
		if err != nil {
			return "", err
		}
		if bound {
			return "", x.fail("学生编号", "学生已有账号，更换或撤回须另行核验办理")
		}
		login, err := orgLogin(x, "学生登录标识")
		if err != nil {
			return "", err
		}
		uid, currentName, disabled, err := login.Lookup(r.ctx, r.tx)
		if err != nil {
			return "", err
		}
		var binding string
		if uid == "" {
			// Only an explicit, verified 学生登录 row authorizes a new student
			// identity. Neither an enrollment nor a profile is such a request.
			uid, err = login.Create(r.ctx, r.tx, name, x.get("核验依据"), false, r.commit)
			if err != nil {
				return "", err
			}
			if accounts == nil {
				accounts = identity.New(r.pool)
			}
			owner, grant, err := accounts.Grant(r.ctx, x.get("学生登录标识"), identity.GrantSpec{Department: r.code, Role: "student"}, x.get("核验依据"))
			if err != nil {
				return "", err
			}
			if owner != uid || grant.DepartmentID != r.dept {
				return "", x.fail("学生登录标识", "账号或部门与学生不匹配")
			}
			binding = grant.BindingID
		} else {
			if disabled || currentName != name || uid == verifier.UserID {
				return "", x.fail("学生登录标识", "已有账号停用、姓名不一致或与核验人相同")
			}
			binding, err = r.orgExistingStudent(x, uid, login, grants)
			if err != nil {
				return "", err
			}
		}
		// 原账号编号 is legacy evidence only. NULL always requires a first
		// binding, including if an operator binds concurrently with this import.
		_, err = r.tx.Exec(r.ctx, `CALL stu_bind_account($1::uuid,$2::uuid,NULL::uuid,$3::text)`, sid, binding, x.get("核验依据"))
		return uid, err
	})
}

// An identifier or display name alone cannot claim a live account. Require
// one active, approved student binding and trace it back to the same login
// through this department's personnel and grant ledger.
func (r *run) orgExistingStudent(x *row, uid string, login identity.ImportLogin, grants map[string]string) (string, error) {
	conflict := x.fail("学生登录标识", "已有账号必须对应本部门唯一有效、已导入且未绑定其他档案的学生身份")
	rows, err := r.tx.Query(r.ctx, `SELECT b.id::text FROM edu_active_bindings b
		WHERE b.department_id=$1::uuid AND b.user_id=$2::uuid AND b.role='student' AND b.major_id IS NULL
		AND NOT EXISTS(SELECT FROM edu_student_accounts WHERE user_id=b.user_id) LIMIT 2`, r.dept, uid)
	if err != nil {
		return "", err
	}
	binding, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, pgx.ErrTooManyRows) {
		return "", conflict
	}
	if err != nil {
		return "", err
	}
	code := grants[binding]
	if code == "" {
		err = r.tx.QueryRow(r.ctx, `SELECT external_key FROM batch_rows WHERE department_id=$1::uuid AND sheet='岗位授权'
			AND target_id=$2 AND NOT review_only`, r.dept, binding).Scan(&code)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", conflict
		}
		if err != nil {
			return "", err
		}
	}
	grant, err := r.source("岗位授权", code)
	if err != nil {
		return "", err
	}
	person, err := r.source("人员", grant.get("人员编号"))
	if err != nil {
		return "", err
	}
	owner, err := r.id("人员", person.Key)
	if err != nil {
		return "", err
	}
	registered, err := orgLogin(person, "登录标识")
	if err != nil || registered != login || owner != uid || grant.get("岗位") != "学生" || grant.get("部门编码") != r.code {
		return "", conflict
	}
	return binding, nil
}
