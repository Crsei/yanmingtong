package administration

import (
	"context"
	"maps"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

type headsInput struct {
	Department      string
	Heads, Previous map[string]string
}

func (s *Service) academicHeads(ctx context.Context, tx pgx.Tx, in headsInput, reason string) error {
	var dept string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM departments WHERE code=$1 FOR UPDATE`, in.Department).Scan(&dept); err != nil {
		return err
	}
	var previous map[string]string
	if err := tx.QueryRow(ctx, `SELECT coalesce(jsonb_object_agg(track,binding_id),'{}') FROM edu_major_heads WHERE department_id=$1`, dept).Scan(&previous); err != nil {
		return err
	}
	if !maps.Equal(in.Previous, previous) {
		return rejected("教务负责人已变更，请刷新后重试。")
	}
	if len(in.Heads) != 3 {
		return rejected("请设置设计、理工、文科三个专业。")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM edu_major_heads WHERE department_id=$1`, dept); err != nil {
		return err
	}
	users := map[string]bool{}
	summary := []string{in.Department}
	for _, track := range []struct{ name, code string }{{"设计", "YMT_DESIGN"}, {"理工", "YMT_STEM"}, {"文科", "YMT_ARTS"}} {
		binding := in.Heads[track.name]
		if uuid.Validate(binding) != nil {
			return rejected("请选择有效教务负责人。")
		}
		var ids []string
		if err := tx.QueryRow(ctx, `SELECT array_agg(id::text) FROM majors WHERE department_id=$1 AND name=$2`, dept, track.name).Scan(&ids); err != nil {
			return err
		}
		var major string
		switch len(ids) {
		case 0:
			if err := tx.QueryRow(ctx, `INSERT INTO majors(department_id,code,name) VALUES($1,$2,$3) RETURNING id::text`, dept, track.code, track.name).Scan(&major); err != nil {
				return err
			}
		case 1:
			major = ids[0]
		default:
			return rejected("存在同名专业，请先核对" + track.name + "专业编码。")
		}
		var user, name string
		err := tx.QueryRow(ctx, `SELECT b.user_id::text,u.display_name FROM edu_active_bindings b JOIN users u ON u.id=b.user_id
   WHERE b.id=$1 AND b.department_id=$2 AND b.role='academic' AND (b.major_id IS NULL OR b.major_id=$3) FOR SHARE OF b,u`, binding, dept, major).Scan(&user, &name)
		if err == pgx.ErrNoRows || users[user] {
			return rejected("请为三个专业分别选择不同的本部门有效教务。")
		}
		if err != nil {
			return err
		}
		users[user] = true
		if _, err = tx.Exec(ctx, `INSERT INTO edu_major_heads(department_id,track,major_id,binding_id) VALUES ($1,$2,$3,$4)`, dept, track.name, major, binding); err != nil {
			return err
		}
		summary = append(summary, track.name+" "+name)
	}
	if err := summarize(ctx, tx, strings.Join(summary, " · ")); err != nil {
		return err
	}
	return core.Audit(ctx, tx, core.Actor{}, "department.academic_heads", "department", dept, reason, 1)
}
