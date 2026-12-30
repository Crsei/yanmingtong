package academic

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/teaching"
)

type DispatchRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DispatchRecipient struct {
	DispatchRef
	MajorIDs  []string `json:"majorIds"`
	Reachable bool     `json:"reachable"`
}

type DispatchRoster struct {
	Majors   []DispatchRef       `json:"majors"`
	Students []DispatchRecipient `json:"students"`
}

type DispatchInput struct {
	Materials  []teaching.Receipt `json:"materials"`
	MajorIDs   []string           `json:"majorIds"`
	StudentIDs []string           `json:"studentIds"`
	Body       string             `json:"body"`
}

type MaterialDispatch struct {
	ID        string        `json:"id"`
	CreatedAt time.Time     `json:"createdAt"`
	Majors    []DispatchRef `json:"majors"`
	Students  []DispatchRef `json:"students"`
	Materials []DispatchRef `json:"materials"`
	Body      string        `json:"body"`
	Delivered int           `json:"delivered"`
}

type DispatchHistory struct {
	Items      []MaterialDispatch `json:"items"`
	NextCursor string             `json:"nextCursor,omitempty"`
}

// A student without a major can still be selected individually. Keep unreachable
// students visible: silently filtering them would change the audience of a major.
func ListMaterialRecipients(ctx context.Context, s *domain.Store, a core.Actor) (DispatchRoster, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (DispatchRoster, error) {
		return domain.ScanJSON[DispatchRoster](tx.QueryRow(ctx, `WITH enrollment AS (
 SELECT DISTINCT s.id,s.customer_name,p.major_id FROM edu_visible_plans p
 JOIN edu_visible_students s ON s.id=p.student_id AND s.department_id=p.department_id WHERE p.department_id=$1
), roster AS (
 SELECT id,customer_name,coalesce(array_agg(major_id ORDER BY major_id) FILTER(WHERE major_id IS NOT NULL),'{}') majors
 FROM enrollment GROUP BY id,customer_name
)
SELECT jsonb_build_object('majors',coalesce((SELECT jsonb_agg(jsonb_build_object('id',m.id,'name',m.name) ORDER BY m.name,m.id)
 FROM majors m WHERE m.department_id=$1 AND m.id IN (SELECT major_id FROM enrollment)),'[]'),
 'students',coalesce((SELECT jsonb_agg(jsonb_build_object('id',r.id,'name',r.customer_name,'majorIds',r.majors,
 'reachable',EXISTS(SELECT FROM edu_student_accounts e JOIN edu_active_bindings b USING(user_id,department_id)
 WHERE e.student_id=r.id AND e.department_id=$1 AND b.role='student')) ORDER BY r.customer_name,r.id) FROM roster r),'[]'))`, a.DepartmentID))
	})
}

// Lock the plans before aggregating. The submitted student set must match the
// whole union, including newly enrolled and unreachable students. A major with
// no matching plans (including an out-of-scope ID) cannot be silently ignored.
const recordDispatch = `WITH enrollment AS (
 SELECT s.id,s.customer_name,p.major_id FROM edu_visible_plans p
 JOIN edu_visible_students s ON s.id=p.student_id AND s.department_id=p.department_id
 WHERE p.department_id=$1 AND CASE WHEN cardinality($3::uuid[])>0 THEN p.major_id=ANY($3) ELSE s.id=ANY($4::uuid[]) END
 ORDER BY s.id,p.lead_id FOR SHARE OF p,s
), recipients AS (
 SELECT DISTINCT id,customer_name FROM enrollment
), selected_majors AS (
 SELECT id,name FROM majors WHERE department_id=$1 AND id=ANY($3) AND id IN (SELECT major_id FROM enrollment) FOR SHARE
)
INSERT INTO edu_library_dispatches(department_id,sender_binding_id,majors,students,materials,body)
SELECT $1,$2,
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'name',name) ORDER BY name,id) FROM selected_majors),'[]'),
 (SELECT jsonb_agg(jsonb_build_object('id',id,'name',customer_name) ORDER BY customer_name,id) FROM recipients),
 (SELECT jsonb_agg(jsonb_build_object('id',id,'name',title) ORDER BY title,id) FROM edu_library_items WHERE department_id=$1 AND id=ANY($5::uuid[])), $6
WHERE (SELECT count(*) FROM selected_majors)=cardinality($3)
 AND ARRAY(SELECT id FROM recipients ORDER BY id)=ARRAY(SELECT id FROM unnest($4::uuid[]) id ORDER BY id)
RETURNING id::text,created_at,majors,students,materials`

func SendMaterialDispatch(ctx context.Context, s *domain.Store, a core.Actor, in DispatchInput) (MaterialDispatch, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (MaterialDispatch, error) {
		var d MaterialDispatch
		d.Body = strings.TrimSpace(in.Body)
		if d.Body == "" || utf8.RuneCountInString(in.Body) > 2048 || len(in.Materials) < 1 || len(in.Materials) > 8 || in.MajorIDs == nil || len(in.MajorIDs) > 512 || len(in.StudentIDs) < 1 || len(in.StudentIDs) > 20000 {
			return d, domain.Invalid("dispatch")
		}
		for _, ids := range [][]string{in.MajorIDs, in.StudentIDs} {
			for _, id := range ids {
				if !validID(id) {
					return d, domain.Invalid("recipients")
				}
			}
		}
		materials := make([]string, len(in.Materials))
		versions := make(map[string]int64, len(materials))
		for i, m := range in.Materials {
			id := strings.ToLower(m.ID)
			if !validID(id) || m.Version < 1 || versions[id] != 0 {
				return d, domain.Invalid("materials")
			}
			materials[i], versions[id] = id, m.Version
		}
		// Match the lock order of advising sends and serialize with individual
		// audience replacements. Never re-open a grant from a stale confirmation.
		rows, err := tx.Query(ctx, `SELECT id::text,version FROM edu_library_items WHERE department_id=$1 AND id=ANY($2::uuid[]) ORDER BY id FOR UPDATE`, a.DepartmentID, materials)
		if err != nil {
			return d, err
		}
		locked, err := pgx.CollectRows(rows, pgx.RowToStructByPos[teaching.Receipt])
		if err != nil {
			return d, err
		}
		if len(locked) != len(materials) {
			return d, domain.NotFound()
		}
		for _, m := range locked {
			if versions[m.ID] != m.Version {
				return d, domain.Conflict("material_changed", "资料开放范围已变更，请重新核对资料")
			}
		}
		err = tx.QueryRow(ctx, recordDispatch, a.DepartmentID, a.BindingID, in.MajorIDs, in.StudentIDs, materials, d.Body).Scan(&d.ID, &d.CreatedAt, &d.Majors, &d.Students, &d.Materials)
		if err == pgx.ErrNoRows {
			return d, domain.Conflict("dispatch_scope_changed", "专业或学生范围无效或已变化，整批未发送，请重新核对")
		}
		if err != nil {
			return d, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO edu_library_students(material_id,student_id)
 SELECT m,s FROM unnest($1::uuid[]) m CROSS JOIN unnest($2::uuid[]) s ON CONFLICT DO NOTHING`, materials, in.StudentIDs); err != nil {
			return d, err
		}
		if _, err = tx.Exec(ctx, `UPDATE edu_library_items SET version=version+1 WHERE department_id=$1 AND id=ANY($2::uuid[])`, a.DepartmentID, materials); err != nil {
			return d, err
		}
		msg := teaching.MessageInput{StudentIDs: in.StudentIDs, MaterialIDs: materials, Body: d.Body}
		if err = teaching.DeliverMaterialDispatch(ctx, s, tx, a, d.ID, msg); err != nil {
			return d, err
		}
		err = tx.QueryRow(ctx, `SELECT count(DISTINCT student_id) FROM edu_student_messages WHERE dispatch_id=$1`, d.ID).Scan(&d.Delivered)
		return d, err
	})
}

func ListMaterialDispatches(ctx context.Context, s *domain.Store, a core.Actor, cursor string) (DispatchHistory, error) {
	return domain.Run(ctx, s, a, academicOnly, func(tx pgx.Tx) (DispatchHistory, error) {
		var history DispatchHistory
		if cursor != "" && !validID(cursor) {
			return history, domain.Invalid("cursor")
		}
		const size = 10
		rows, err := tx.Query(ctx, `SELECT d.id::text,d.created_at,d.majors,d.students,d.materials,d.body,
 (SELECT count(DISTINCT student_id) FROM edu_student_messages WHERE dispatch_id=d.id)
 FROM edu_library_dispatches d WHERE d.department_id=$1 AND d.sender_binding_id=$2
 AND NOT EXISTS (SELECT FROM jsonb_array_elements(d.students) x WHERE NOT EXISTS(SELECT FROM edu_visible_students s WHERE s.id=(x->>'id')::uuid))
 AND ($3::text='' OR (d.created_at,d.id)<(SELECT created_at,id FROM edu_library_dispatches
 WHERE department_id=$1 AND sender_binding_id=$2 AND id=nullif($3,'')::uuid))
 ORDER BY d.created_at DESC,d.id DESC LIMIT $4`, a.DepartmentID, a.BindingID, cursor, size+1)
		if err != nil {
			return history, err
		}
		history.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MaterialDispatch])
		if len(history.Items) > size {
			history.Items = history.Items[:size]
			history.NextCursor = history.Items[size-1].ID
		}
		return history, err
	})
}
