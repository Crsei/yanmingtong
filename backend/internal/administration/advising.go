package administration

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

type advisorAccessInput struct {
	bindingInput
	Capability string
	Revision   int64
	Enabled    bool
}

func (s *Service) advisorAccess(ctx context.Context, tx pgx.Tx, in advisorAccessInput, reason string) error {
	if err := in.lock(ctx, tx, "advisorAccess"); err != nil {
		return err
	}
	var binding string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM edu_entry_bindings WHERE id=$1 AND user_id=$2 AND role='advisor' FOR UPDATE`, in.Binding, in.ID).Scan(&binding); err != nil {
		return err
	}
	if err := summarize(ctx, tx, in.name+" · 学管能力 · "+advisorCapabilityName(in.Capability)); err != nil {
		return err
	}
	return setAdvisorAccess(ctx, tx, binding, in.Capability, in.Enabled, in.Revision, reason)
}

func advisorCapabilityName(capability string) string {
	if capability == "register" {
		return "学生建档"
	}
	if capability == "assign" {
		return "新增派师"
	}
	return "未识别能力"
}

func setAdvisorAccess(ctx context.Context, tx pgx.Tx, binding, capability string, enabled bool, expected int64, reason string) error {
	if capability != "register" && capability != "assign" {
		return rejected("请选择建档或派师能力。")
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM edu_entry_bindings WHERE id=$1 AND role='advisor' FOR UPDATE`, binding).Scan(&id); err != nil {
		return err
	}
	var revision int64
	var previous bool
	err := tx.QueryRow(ctx, `SELECT revision,enabled FROM edu_advisor_access WHERE binding_id=$1 AND capability=$2 FOR UPDATE`, binding, capability).Scan(&revision, &previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if revision != expected || previous == enabled {
		return stale()
	}
	err = tx.QueryRow(ctx, `INSERT INTO edu_advisor_access(binding_id,capability,enabled,revision) VALUES($1,$2,$3,1)
 ON CONFLICT(binding_id,capability) DO UPDATE SET enabled=excluded.enabled,revision=edu_advisor_access.revision+1 RETURNING revision`, binding, capability, enabled).Scan(&revision)
	if err != nil {
		return err
	}
	action := "edu.advisor_access.revoke"
	if enabled {
		action = "edu.advisor_access.grant"
	}
	return core.Audit(ctx, tx, core.Actor{}, action, "advisor_binding", binding, advisorCapabilityName(capability)+": "+reason, revision)
}

type AdvisingMajor struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type AdvisingAccess struct {
	CanRegister  bool            `json:"canRegister"`
	CanAssign    bool            `json:"canAssign"`
	CanOmitMajor bool            `json:"canOmitMajor"`
	Majors       []AdvisingMajor `json:"majors"`
}
type AdvisingEnrollmentInput struct {
	Name         string `json:"name"`
	Code         string `json:"code"`
	Major        string `json:"major"`
	ClassType    string `json:"classType"`
	TargetSchool string `json:"targetSchool"`
	Reason       string `json:"reason"`
}
type AdvisingAssignmentInput struct {
	TeacherID string `json:"teacherId"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	Target    string `json:"target"`
	Deadline  string `json:"deadline"`
	Reason    string `json:"reason"`
}
type AdvisingProfileInput struct {
	Version      int64  `json:"version"`
	Level        string `json:"level"`
	TargetSchool string `json:"targetSchool"`
	Destination  string `json:"destination"`
	EntryDate    string `json:"entryDate"`
	Cohort       string `json:"cohort"`
	ClassType    string `json:"classType"`
	Reason       string `json:"reason"`
}
type AdvisingTeacher struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kinds []string `json:"kinds"`
}
type AdvisingProfile struct {
	AdvisingProfileInput
	CanAssign bool              `json:"canAssign"`
	Teachers  []AdvisingTeacher `json:"teachers"`
}

// Require the exact regular employee binding in addition to domain.Run's live
// actor check. System/preview identities cannot borrow a native employee path.
func advisingActor(ctx context.Context, tx pgx.Tx, a core.Actor) (string, error) {
	var department string
	err := tx.QueryRow(ctx, `SELECT d.code FROM edu_entry_bindings b JOIN departments d ON d.id=b.department_id
 WHERE b.id=$1 AND b.user_id=$2 AND b.department_id=$3 AND b.role='advisor' FOR SHARE OF b`, a.BindingID, a.UserID, a.DepartmentID).Scan(&department)
	return department, err
}
func requireAdvisingRight(ctx context.Context, tx pgx.Tx, a core.Actor, capability string) error {
	var enabled bool
	err := tx.QueryRow(ctx, `SELECT enabled FROM edu_advisor_access WHERE binding_id=$1 AND capability=$2 FOR SHARE`, a.BindingID, capability).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !enabled {
		return core.Fail(403, "forbidden", "当前学管岗位未获此项授权，或授权已撤销。")
	}
	return err
}
func advisingPlan(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (string, error) {
	if !registrationID(id) {
		return "", domain.NotFound()
	}
	var student string
	err := tx.QueryRow(ctx, `SELECT p.student_id::text FROM edu_plans p JOIN edu_entry_bindings b ON b.id=p.advisor_binding_id
 WHERE p.lead_id=$1 AND b.id=$2 AND b.user_id=$3 AND p.department_id=$4 AND b.role='advisor'
 AND (b.major_id IS NULL OR b.major_id=p.major_id) FOR UPDATE OF p`, id, a.BindingID, a.UserID, a.DepartmentID).Scan(&student)
	return student, err
}
func AdvisingEntryOptions(ctx context.Context, store *domain.Store, a core.Actor) (AdvisingAccess, error) {
	out, err := domain.Run(ctx, store, a, []string{"advisor"}, func(tx pgx.Tx) (AdvisingAccess, error) {
		v := AdvisingAccess{Majors: []AdvisingMajor{}}
		if _, err := advisingActor(ctx, tx, a); err != nil {
			return v, err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_advisor_access WHERE binding_id=$1 AND capability='register' AND enabled),
 EXISTS(SELECT FROM edu_advisor_access WHERE binding_id=$1 AND capability='assign' AND enabled),
 EXISTS(SELECT FROM edu_entry_bindings WHERE id=$1 AND major_id IS NULL)`, a.BindingID).Scan(&v.CanRegister, &v.CanAssign, &v.CanOmitMajor); err != nil {
			return v, err
		}
		rows, err := tx.Query(ctx, `SELECT m.code,m.name FROM majors m JOIN edu_entry_bindings b ON b.department_id=m.department_id
 WHERE b.id=$1 AND (b.major_id IS NULL OR b.major_id=m.id) ORDER BY m.code`, a.BindingID)
		if err != nil {
			return v, err
		}
		v.Majors, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdvisingMajor, error) {
			var m AdvisingMajor
			err := r.Scan(&m.Code, &m.Name)
			return m, err
		})
		return v, err
	})
	if err != nil {
		return out, problem(err)
	}
	return out, nil
}
func RegisterAdvisee(ctx context.Context, store *domain.Store, a core.Actor, in AdvisingEnrollmentInput) error {
	_, err := domain.Run(ctx, store, a, []string{"advisor"}, func(tx pgx.Tx) (struct{}, error) {
		dept, err := advisingActor(ctx, tx, a)
		if err != nil {
			return struct{}{}, err
		}
		if err = requireAdvisingRight(ctx, tx, a, "register"); err != nil {
			return struct{}{}, err
		}
		if !validReason(strings.TrimSpace(in.Reason)) {
			return struct{}{}, rejected("请填写已核实的建档依据。")
		}
		var major string
		err = tx.QueryRow(ctx, `SELECT coalesce(m.code,'') FROM edu_entry_bindings b
 LEFT JOIN majors m ON m.department_id=b.department_id AND m.code=$2
 WHERE b.id=$1 AND ($2='' OR m.id IS NOT NULL) AND (b.major_id IS NULL OR b.major_id=m.id)`, a.BindingID, in.Major).Scan(&major)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, registerStudent(ctx, tx, studentInput{Department: dept, Name: in.Name, Code: in.Code, Major: major, AdvisorID: a.BindingID, ClassType: in.ClassType, TargetSchool: in.TargetSchool}, strings.TrimSpace(in.Reason), a, "advising.student.create")
	})
	if err != nil {
		return problem(err)
	}
	return nil
}
func AssignAdvisee(ctx context.Context, store *domain.Store, a core.Actor, id string, in AdvisingAssignmentInput) error {
	_, err := domain.Run(ctx, store, a, []string{"advisor"}, func(tx pgx.Tx) (struct{}, error) {
		dept, err := advisingActor(ctx, tx, a)
		if err != nil {
			return struct{}{}, err
		}
		if err = requireAdvisingRight(ctx, tx, a, "assign"); err != nil {
			return struct{}{}, err
		}
		student, err := advisingPlan(ctx, tx, a, id)
		if err != nil {
			return struct{}{}, err
		}
		if !validReason(strings.TrimSpace(in.Reason)) {
			return struct{}{}, rejected("请填写已核实的派师依据。")
		}
		_, err = assignDeliveryAs(ctx, tx, assignmentInput{Department: dept, StudentID: student, PlanID: id, TeacherID: in.TeacherID, Kind: in.Kind, Content: in.Content, Target: in.Target, Deadline: in.Deadline}, strings.TrimSpace(in.Reason), a, "advising.assignment.create")
		return struct{}{}, err
	})
	if err != nil {
		return problem(err)
	}
	return nil
}
func GetAdvisingProfile(ctx context.Context, store *domain.Store, a core.Actor, id string) (AdvisingProfile, error) {
	out, err := domain.Run(ctx, store, a, []string{"advisor"}, func(tx pgx.Tx) (AdvisingProfile, error) {
		v := AdvisingProfile{Teachers: []AdvisingTeacher{}}
		if _, err := advisingActor(ctx, tx, a); err != nil {
			return v, err
		}
		if _, err := advisingPlan(ctx, tx, a, id); err != nil {
			return v, err
		}
		err := tx.QueryRow(ctx, `SELECT version,level,target_school,destination,coalesce(entry_date::text,''),cohort,class_type,
 EXISTS(SELECT FROM edu_advisor_access WHERE binding_id=$2 AND capability='assign' AND enabled) FROM edu_plans WHERE lead_id=$1`, id, a.BindingID).Scan(&v.Version, &v.Level, &v.TargetSchool, &v.Destination, &v.EntryDate, &v.Cohort, &v.ClassType, &v.CanAssign)
		if err != nil || !v.CanAssign {
			return v, err
		}
		rows, err := tx.Query(ctx, `SELECT b.id::text,u.display_name,ARRAY(SELECT kind FROM edu_teacher_eligibility WHERE binding_id=b.id AND enabled ORDER BY kind)
 FROM edu_plans p JOIN edu_entry_bindings b ON b.department_id=p.department_id AND b.role='teacher' AND (b.major_id IS NULL OR b.major_id=p.major_id)
 JOIN users u ON u.id=b.user_id WHERE p.lead_id=$1 AND EXISTS(SELECT FROM edu_teacher_eligibility WHERE binding_id=b.id AND enabled) ORDER BY u.display_name,b.id`, id)
		if err != nil {
			return v, err
		}
		v.Teachers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdvisingTeacher, error) {
			var t AdvisingTeacher
			err := r.Scan(&t.ID, &t.Name, &t.Kinds)
			return t, err
		})
		return v, err
	})
	if err != nil {
		return out, problem(err)
	}
	return out, nil
}
func validateAdvisingProfile(in AdvisingProfileInput) error {
	if in.Version < 1 {
		return rejected("请刷新后再修改档案。")
	}
	for _, v := range []string{in.Level, in.TargetSchool, in.Destination, in.Cohort, in.ClassType} {
		if v != "" && !validText(v, 128) {
			return rejected("档案各项不能超过 128 个字符。")
		}
	}
	if in.EntryDate != "" {
		if _, err := time.Parse(time.DateOnly, in.EntryDate); err != nil {
			return rejected("请选择有效入学日期。")
		}
	}
	return nil
}
func updateAdvisingProfile(ctx context.Context, tx pgx.Tx, id string, in AdvisingProfileInput, a core.Actor, reason, action string) error {
	if err := validateAdvisingProfile(in); err != nil {
		return err
	}
	var version int64
	err := tx.QueryRow(ctx, `UPDATE edu_plans SET level=$3,target_school=$4,destination=$5,entry_date=nullif($6,'')::date,cohort=$7,class_type=$8,version=version+1
 WHERE lead_id=$1 AND version=$2 RETURNING version`, id, in.Version, in.Level, in.TargetSchool, in.Destination, in.EntryDate, in.Cohort, in.ClassType).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return stale()
	}
	if err != nil {
		return err
	}
	return core.Audit(ctx, tx, a, action, "edu_plan", id, reason, version)
}
func UpdateAdvisingProfile(ctx context.Context, store *domain.Store, a core.Actor, id string, in AdvisingProfileInput) error {
	_, err := domain.Run(ctx, store, a, []string{"advisor"}, func(tx pgx.Tx) (struct{}, error) {
		if _, err := advisingActor(ctx, tx, a); err != nil {
			return struct{}{}, err
		}
		if _, err := advisingPlan(ctx, tx, a, id); err != nil {
			return struct{}{}, err
		}
		if !validReason(strings.TrimSpace(in.Reason)) {
			return struct{}{}, rejected("请填写档案修改依据。")
		}
		return struct{}{}, updateAdvisingProfile(ctx, tx, id, in, a, strings.TrimSpace(in.Reason), "advising.profile.update")
	})
	if err != nil {
		return problem(err)
	}
	return nil
}

type studentProfileInput struct {
	AdvisingProfileInput
	StudentID, PlanID, Name, Code, OriginalName, OriginalCode string
}

func (s *Service) studentProfile(ctx context.Context, tx pgx.Tx, in studentProfileInput, reason string) error {
	if !registrationID(in.StudentID) || !registrationID(in.PlanID) || !validText(strings.TrimSpace(in.Name), 128) {
		return rejected("请选择学生、规划并填写学生姓名。")
	}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.TrimSpace(in.Code)
	if in.Code == "" || !validText(in.Code, 48) || strings.IndexFunc(in.Code, unicode.IsSpace) >= 0 {
		return rejected("学号须为 1 至 48 个无空白字符。")
	}
	var name, code string
	if err := tx.QueryRow(ctx, `SELECT customer_name,student_code FROM acq_students WHERE id=$1 FOR UPDATE`, in.StudentID).Scan(&name, &code); err != nil {
		return err
	}
	if name != in.OriginalName || code != in.OriginalCode {
		return stale()
	}
	var plan string
	if err := tx.QueryRow(ctx, `SELECT lead_id::text FROM edu_plans WHERE lead_id=$1 AND student_id=$2 FOR UPDATE`, in.PlanID, in.StudentID).Scan(&plan); err != nil {
		return err
	}
	if err := summarize(ctx, tx, code+" · "+name+" → "+in.Code+" · "+in.Name); err != nil {
		return err
	}
	if err := updateAdvisingProfile(ctx, tx, plan, in.AdvisingProfileInput, core.Actor{}, reason, "system.studentProfile"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE acq_students SET customer_name=$2,student_number=$3 WHERE id=$1`, in.StudentID, in.Name, in.Code); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO edu_student_profile_events(student_id,plan_id,plan_version,previous_name,previous_code,name,code,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, in.StudentID, plan, in.Version+1, name, code, in.Name, in.Code, reason); err != nil {
		return err
	}
	return nil
}
