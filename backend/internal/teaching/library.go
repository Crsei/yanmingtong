package teaching

import (
	"context"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/inbox"
)

func ListTeachingLibrary(ctx context.Context, s *domain.Store, a core.Actor) (Materials, error) {
	return domain.Run(ctx, s, a, []string{"academic", "advisor", "teacher", "student"}, func(tx pgx.Tx) (Materials, error) {
		return domain.ScanJSON[Materials](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',coalesce(jsonb_agg(jsonb_build_object('id',id,'fileId',file_id,'title',title,'category',category,'version',version) ORDER BY title,id),'[]')) FROM edu_library_items WHERE department_id=$1 AND edu_library_listed(file_id,$2,nullif($3::text,'')::uuid)`, a.DepartmentID, a.BindingID, core.PreviewStudentID(ctx)))
	})
}
func CreateTeachingMaterial(ctx context.Context, s *domain.Store, a core.Actor, in MaterialInput) (Receipt, error) {
	return domain.Run(ctx, s, a, academic, func(tx pgx.Tx) (Receipt, error) {
		if !nonblank(in.Title) || in.Category != "lecture" && in.Category != "skills" && in.Category != "text" {
			return Receipt{}, domain.Invalid("material")
		}
		if err := domain.RequireFile(ctx, tx, a, "library_material", a.DepartmentID, in.FileID); err != nil {
			return Receipt{}, err
		}
		var v Receipt
		err := tx.QueryRow(ctx, `INSERT INTO edu_library_items(department_id,category,title,file_id,author_id) VALUES($1,$2,$3,$4,$5) ON CONFLICT(file_id) DO NOTHING RETURNING id::text,version`, a.DepartmentID, in.Category, in.Title, in.FileID, a.UserID).Scan(&v.ID, &v.Version)
		if err == pgx.ErrNoRows {
			return v, domain.Conflict("already_catalogued", "该文件已入库")
		}
		if err != nil {
			return v, err
		}
		return v, domain.Audit(ctx, tx, a, "teaching.material.create", "material", v.ID, in.Category, v.Version)
	})
}
func unique(ids []string) bool {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}
func ReplaceMaterialAudience(ctx context.Context, s *domain.Store, a core.Actor, id string, in Audience) (Receipt, error) {
	return domain.Run(ctx, s, a, academic, func(tx pgx.Tx) (Receipt, error) {
		var v Receipt
		err := tx.QueryRow(ctx, `SELECT id::text,version FROM edu_library_items WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, a.DepartmentID).Scan(&v.ID, &v.Version)
		if err != nil {
			return v, missing(err)
		}
		if v.Version != in.ExpectedVersion {
			return v, domain.Conflict("material_changed", "资料版本已变更")
		}
		if !unique(in.AdvisorBindings) || !unique(in.TeacherBindings) || !unique(in.Students) {
			return v, domain.Invalid("audience")
		}
		if _, err = tx.Exec(ctx, `DELETE FROM edu_library_staff WHERE material_id=$1`, id); err != nil {
			return v, err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM edu_library_students WHERE material_id=$1 AND student_id IN (SELECT id FROM edu_visible_students)`, id); err != nil {
			return v, err
		}
		for _, g := range []struct {
			role string
			ids  []string
		}{{"advisor", in.AdvisorBindings}, {"teacher", in.TeacherBindings}} {
			tag, e := tx.Exec(ctx, `INSERT INTO edu_library_staff(material_id,binding_id) SELECT $1,b.id FROM edu_active_bindings b WHERE b.role=$2 AND b.department_id=$3 AND b.id=ANY($4::uuid[])`, id, g.role, a.DepartmentID, g.ids)
			if e != nil {
				return v, e
			}
			if tag.RowsAffected() != int64(len(g.ids)) {
				return v, domain.NotFound()
			}
		}
		tag, e := tx.Exec(ctx, `INSERT INTO edu_library_students(material_id,student_id) SELECT $1,s.id FROM edu_visible_students s WHERE s.department_id=$2 AND s.id=ANY($3::uuid[])`, id, a.DepartmentID, in.Students)
		if e != nil {
			return v, e
		}
		if tag.RowsAffected() != int64(len(in.Students)) {
			return v, domain.NotFound()
		}
		if in.NotifyStudents && len(in.Students) > 0 {
			if _, e := deliver(ctx, s, tx, a, in.Students, []string{id}, "有新的学习资料可查看", "material.released", nil); e != nil {
				return v, e
			}
		}
		return receipt(ctx, tx, a, tx.QueryRow(ctx, `UPDATE edu_library_items SET version=version+1 WHERE id=$1 RETURNING id::text,version`, id), "teaching.material.audience", "material")
	})
}
func SendAdvisingMessages(ctx context.Context, s *domain.Store, a core.Actor, in MessageInput) (Count, error) {
	return domain.Run(ctx, s, a, advisor, func(tx pgx.Tx) (Count, error) {
		if len(in.StudentIDs) == 0 || len(in.StudentIDs) > 128 || len(in.MaterialIDs) > 8 || !unique(in.StudentIDs) || !unique(in.MaterialIDs) || !nonblank(in.Body) {
			return Count{}, domain.Invalid("message")
		}
		if e := lockAdvisees(ctx, tx, a, in.StudentIDs); e != nil {
			return Count{}, e
		}
		if len(in.MaterialIDs) > 0 {
			// Audience replacement locks this parent; recheck each advisor × student × material grant after the lock.
			if _, e := tx.Exec(ctx, `SELECT id FROM edu_library_items WHERE department_id=$1 AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE`, a.DepartmentID, in.MaterialIDs); e != nil {
				return Count{}, e
			}
			var ok bool
			e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM unnest($1::uuid[]) m CROSS JOIN unnest($2::uuid[]) sid WHERE NOT EXISTS(SELECT FROM edu_library_items l JOIN edu_library_students ls ON ls.material_id=l.id AND ls.student_id=sid WHERE l.id=m AND edu_library_access(l.file_id,$3)))`, in.MaterialIDs, in.StudentIDs, a.BindingID).Scan(&ok)
			if e != nil {
				return Count{}, e
			}
			if !ok {
				return Count{}, domain.NotFound()
			}
		}
		return deliver(ctx, s, tx, a, in.StudentIDs, in.MaterialIDs, in.Body, "advising.message", nil)
	})
}

// DeliverMaterialDispatch shares the academic command's transaction and locked
// materials. A batch has one inbox hint per active binding, not per attachment.
func DeliverMaterialDispatch(ctx context.Context, s *domain.Store, tx pgx.Tx, a core.Actor, id string, in MessageInput) error {
	_, err := deliver(ctx, s, tx, a, in.StudentIDs, in.MaterialIDs, in.Body, "material.released", &id)
	return err
}

// One durable message per recipient and attachment, scoped hints per active student grant.
// No message row, ACL mutation or River job survives a rejected recipient.
func deliver(ctx context.Context, s *domain.Store, tx pgx.Tx, a core.Actor, students, materials []string, body, kind string, dispatchID *string) (Count, error) {
	rows, e := tx.Query(ctx, `SELECT a.student_id::text,b.user_id::text,b.id::text FROM edu_student_accounts a JOIN role_bindings b ON b.user_id=a.user_id AND b.department_id=a.department_id AND b.role='student' JOIN users u ON u.id=b.user_id WHERE a.student_id=ANY($1::uuid[]) AND a.department_id=$2 AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp()) AND u.disabled_at IS NULL ORDER BY a.student_id,b.id FOR SHARE OF a,b,u`, students, a.DepartmentID)
	if e != nil {
		return Count{}, e
	}
	type grant struct{ user, binding string }
	gs := map[string][]grant{}
	for rows.Next() {
		var sid string
		var g grant
		if e = rows.Scan(&sid, &g.user, &g.binding); e != nil {
			rows.Close()
			return Count{}, e
		}
		gs[sid] = append(gs[sid], g)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return Count{}, e
	}
	if len(gs) != len(students) {
		if dispatchID != nil {
			return Count{}, domain.Conflict("unreachable_student", "有学生无法接收站内消息，整批未发送，请重新核对收件人")
		}
		return Count{}, domain.NotFound()
	}
	rows, e = tx.Query(ctx, `INSERT INTO edu_student_messages(student_id,body,sender_id,sender_role,material_id,file_id,dispatch_id)
 SELECT sid,$2,$3,$4,l.id,l.file_id,$6 FROM unnest($1::uuid[]) sid LEFT JOIN edu_library_items l ON l.id=ANY($5::uuid[])
 RETURNING id::text,student_id::text`, students, body, a.UserID, a.Role, materials, dispatchID)
	if e != nil {
		return Count{}, e
	}
	var notifications []inbox.ScopedDelivery
	count := 0
	for rows.Next() {
		var id, sid string
		if e = rows.Scan(&id, &sid); e != nil {
			rows.Close()
			return Count{}, e
		}
		for _, g := range gs[sid] {
			notifications = append(notifications, inbox.ScopedDelivery{RecipientID: g.user, BindingID: g.binding, EventKey: kind + ":" + id, Kind: kind, ResourceID: id})
		}
		if dispatchID != nil {
			delete(gs, sid)
		}
		count++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Count{}, err
	}
	if dispatchID != nil && (len(gs) != 0 || count != len(students)*len(materials)) {
		return Count{}, domain.Conflict("incomplete_dispatch", "资料未能完整投递，整批未发送")
	}
	if err := s.Jobs.EnqueueScopedMany(ctx, tx, notifications); err != nil {
		return Count{}, err
	}
	if dispatchID != nil {
		return Count{Count: count}, domain.Audit(ctx, tx, a, "teaching.material.dispatch", "material_dispatch", *dispatchID, "recipient-authorized", 1)
	}
	return Count{Count: count}, domain.Audit(ctx, tx, a, "teaching."+kind, "delivery_batch", notifications[0].ResourceID, "recipient-authorized", 1)
}
