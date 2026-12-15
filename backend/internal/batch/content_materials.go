package batch

import (
	"slices"
	"strings"

	"yanmingtong/backend/internal/teaching"
)

var contentLibraryKinds = map[string]string{"讲座": "lecture", "技能课": "skills", "文本": "text"}

func (r *run) contentLibrary(x *row) (string, error) {
	a, err := r.staff("academic")
	if err != nil {
		return "", err
	}
	file, err := r.attach(x, "资料文件路径", "library_material", r.dept, a)
	if err != nil {
		return "", err
	}
	v, err := teaching.CreateTeachingMaterial(r.ctx, r.store, a, teaching.MaterialInput{
		Title: x.get("标题"), Category: contentLibraryKinds[x.get("类别")], FileID: file,
	})
	return v.ID, err
}

// ReplaceMaterialAudience replaces all three lists. Start with the locked live
// audience, not past imports: an incremental file must neither revoke another
// reader nor reinstate a revoked grant. Apply each material once, without sending
// old notification requests or marking anything read.
func (r *run) contentAudience() error {
	xs := r.rows["开放名单"]
	if len(xs) == 0 {
		return nil
	}
	slices.SortStableFunc(xs, func(a, b *row) int { return strings.Compare(a.get("资料编号"), b.get("资料编号")) })
	var in teaching.Audience
	var id string
	i := 0
	return r.each("开放名单", func(x *row) (string, error) {
		key := x.get("资料编号")
		if i == 0 || key != xs[i-1].get("资料编号") {
			var err error
			id, err = r.id("内部资料", key)
			if err != nil {
				return "", err
			}
			err = r.tx.QueryRow(r.ctx, `SELECT version FROM edu_library_items WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, r.dept).Scan(&in.ExpectedVersion)
			if err != nil {
				return "", err
			}
			err = r.tx.QueryRow(r.ctx, `SELECT
 ARRAY(SELECT s.binding_id::text FROM edu_library_staff s JOIN role_bindings b ON b.id=s.binding_id WHERE s.material_id=$1 AND b.role='advisor'),
 ARRAY(SELECT s.binding_id::text FROM edu_library_staff s JOIN role_bindings b ON b.id=s.binding_id WHERE s.material_id=$1 AND b.role='teacher'),
 ARRAY(SELECT student_id::text FROM edu_library_students WHERE material_id=$1)`, id).Scan(&in.AdvisorBindings, &in.TeacherBindings, &in.Students)
			if err != nil {
				return "", err
			}
		}
		reader := x.get("对象编号")
		switch x.get("接收对象") {
		case "学生":
			sid, err := r.id("学生档案", reader)
			if err != nil {
				return "", err
			}
			in.Students = append(in.Students, sid)
		case "学管", "课任老师":
			role, dest := "advisor", &in.AdvisorBindings
			if x.get("接收对象") == "课任老师" {
				role, dest = "teacher", &in.TeacherBindings
			}
			b, err := r.actor(reader, role)
			if err != nil {
				return "", err
			}
			*dest = append(*dest, b.BindingID)
		default:
			return "", x.fail("接收对象", "请指定学管、课任老师或学生")
		}
		i++
		if i == len(xs) || key != xs[i].get("资料编号") {
			a, err := r.staff("academic")
			if err != nil {
				return "", err
			}
			if _, err := teaching.ReplaceMaterialAudience(r.ctx, r.store, a, id, in); err != nil {
				return "", err
			}
		}
		return id, nil
	})
}

// The workbook records evidence of consent for reconciliation. It cannot act as
// the student's authenticated upload or make the attached bytes teacher-readable.
func (r *run) contentPersonal(x *row) error {
	student, err := r.id("学生档案", x.get("学生编号"))
	if err != nil {
		return err
	}
	if !x.yes("是否同意关联") {
		return nil
	}
	task, err := r.id("交付任务", x.get("交付编号"))
	if err != nil {
		return err
	}
	var valid bool
	err = r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM edu_delivery_scope
 WHERE id=$1 AND department_id=$2 AND student_id=$3 AND kind=$4)`, task, r.dept, student, taskKinds[x.get("类别")]).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return x.fail("交付编号", "关联交付必须属于该学生且与个人材料类别相同")
	}
	return nil
}
