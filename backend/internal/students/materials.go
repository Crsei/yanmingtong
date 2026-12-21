package students

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"unicode/utf8"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NotFound()
	}
	return err
}
func text(v string) bool { return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= 1024 }
func stringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// Serialize all student-side changes with binding changes and admission freeze.
// Under READ COMMITTED the second query sees an operator's completed rebind
// even when the initial account lookup had to wait for that operator's lock.
func change[T any](ctx context.Context, s *domain.Store, a core.Actor, roles []string, id string, allowFrozen bool, fn func(pgx.Tx, string) (T, error)) (T, error) {
	return domain.Run(ctx, s, a, roles, func(tx pgx.Tx) (T, error) {
		var z T
		var sid string
		// Commands require a real account even when a roster preview exists.
		err := tx.QueryRow(ctx, `SELECT s.id::text`+studentWhere+` FOR UPDATE OF s`, id, a.DepartmentID, a.Role, a.UserID, a.BindingID, "").Scan(&sid)
		if err != nil {
			return z, notFound(err)
		}
		if a.Role == "advisor" {
			// Keep at least one qualifying assignment live through the decision.
			// A transfer waiting on this lock takes effect after this transaction.
			var held int
			err = tx.QueryRow(ctx, `SELECT 1 FROM edu_plans WHERE student_id=$1 AND advisor_binding_id=$2 ORDER BY lead_id LIMIT 1 FOR SHARE`, sid, a.BindingID).Scan(&held)
			if err != nil {
				return z, notFound(err)
			}
		}
		var frozen bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stu_admissions x WHERE x.student_id=s.id AND x.frozen)`+studentWhere, sid, a.DepartmentID, a.Role, a.UserID, a.BindingID, "").Scan(&frozen)
		if err != nil {
			return z, notFound(err)
		}
		if !allowFrozen && frozen {
			return z, domain.Conflict("student_archived", "已归档；须经授权重新开启后方可修改")
		}
		return fn(tx, sid)
	})
}
func PutOwnEducation(ctx context.Context, s *domain.Store, a core.Actor, in EducationInput) (Profile, error) {
	return change(ctx, s, a, self, "", false, func(tx pgx.Tx, sid string) (Profile, error) {
		if !text(in.School) || !text(in.Grade) || !text(in.Major) {
			return Profile{}, domain.Invalid("education")
		}
		_, err := tx.Exec(ctx, `INSERT INTO stu_education(student_id,school,grade,major) VALUES($1,$2,$3,$4) ON CONFLICT(student_id) DO UPDATE SET school=excluded.school,grade=excluded.grade,major=excluded.major`, sid, strings.TrimSpace(in.School), strings.TrimSpace(in.Grade), strings.TrimSpace(in.Major))
		if err != nil {
			return Profile{}, err
		}
		return projectTx[Profile](ctx, tx, a, sid, profile)
	})
}
func shareable(ctx context.Context, tx pgx.Tx, sid, category string, task *string) error {
	if task == nil {
		return nil
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM edu_delivery_scope WHERE id=$1 AND student_id=$2 AND kind=$3)`, *task, sid, category).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return domain.NotFound()
	}
	return nil
}
func CreateOwnMaterial(ctx context.Context, s *domain.Store, a core.Actor, in MaterialInput) (Material, error) {
	return change(ctx, s, a, self, "", false, func(tx pgx.Tx, sid string) (Material, error) {
		switch in.Category {
		case "paper", "patent", "portfolio", "competition":
		default:
			return Material{}, domain.Invalid("category")
		}
		if !text(in.Title) {
			return Material{}, domain.Invalid("title")
		}
		if err := domain.RequireFile(ctx, tx, a, "student_material", sid, in.FileID); err != nil {
			return Material{}, err
		}
		if err := shareable(ctx, tx, sid, in.Category, in.DeliveryID); err != nil {
			return Material{}, err
		}
		var mid string
		err := tx.QueryRow(ctx, `INSERT INTO stu_materials(student_id,file_id,category,title,delivery_id) VALUES($1,$2,$3,$4,$5) ON CONFLICT(file_id) DO NOTHING RETURNING id::text`, sid, in.FileID, in.Category, strings.TrimSpace(in.Title), in.DeliveryID).Scan(&mid)
		if errors.Is(err, pgx.ErrNoRows) {
			return Material{}, domain.Conflict("material_exists", "此文件已列为个人材料")
		}
		if err != nil {
			return Material{}, err
		}
		if err = domain.Audit(ctx, tx, a, "student.material.add", "material", mid, "task:"+stringValue(in.DeliveryID), 1); err != nil {
			return Material{}, err
		}
		return readMaterial(ctx, tx, mid, sid)
	})
}
func readMaterial(ctx context.Context, tx pgx.Tx, id, sid string) (Material, error) {
	return domain.ScanJSON[Material](tx.QueryRow(ctx, `SELECT `+material+` FROM stu_materials m WHERE m.id=$1 AND m.student_id=$2`, id, sid))
}
func SetOwnMaterialTask(ctx context.Context, s *domain.Store, a core.Actor, id string, in MaterialShare) (Material, error) {
	// Withdrawal of consent remains available while the admissions record is frozen.
	return change(ctx, s, a, self, "", in.DeliveryID == nil, func(tx pgx.Tx, sid string) (Material, error) {
		var kind string
		err := tx.QueryRow(ctx, `SELECT category FROM stu_materials WHERE id=$1 AND student_id=$2`, id, sid).Scan(&kind)
		if err != nil {
			return Material{}, notFound(err)
		}
		if err = shareable(ctx, tx, sid, kind, in.DeliveryID); err != nil {
			return Material{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE stu_materials SET delivery_id=$1 WHERE id=$2 AND student_id=$3`, in.DeliveryID, id, sid); err != nil {
			return Material{}, err
		}
		if err = domain.Audit(ctx, tx, a, "student.material.share", "material", id, "task:"+stringValue(in.DeliveryID), 1); err != nil {
			return Material{}, err
		}
		return readMaterial(ctx, tx, id, sid)
	})
}
