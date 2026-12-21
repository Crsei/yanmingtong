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

const application = `jsonb_build_object('id',p.id,'opportunityId',p.opportunity_id,'kind',p.kind,'title',p.title,'school',p.school,'stage',p.stage,'version',p.version,'history',
 (SELECT jsonb_agg(jsonb_build_object('version',e.version,'stage',e.stage,'note',e.note,'recordedAt',e.recorded_at) ORDER BY e.version) FROM stu_application_events e WHERE e.application_id=p.id))`
const admission = `jsonb_build_object('version',r.version,'outcome',r.outcome,'destination',r.destination,'applicationId',r.application_id,'frozen',r.frozen)`
const resultFields = `'applications',COALESCE((SELECT jsonb_agg(` + application + ` ORDER BY p.created_at,p.id) FROM stu_applications p WHERE p.student_id=s.id),'[]'),'admission',(SELECT ` + admission + ` FROM stu_admissions r WHERE r.student_id=s.id)`
const resultHistory = `COALESCE((SELECT jsonb_agg(jsonb_build_object('version',e.version,'action',e.action,'outcome',e.outcome,'destination',e.destination,'applicationId',e.application_id,'frozen',e.frozen,'reason',e.reason,'actorId',e.actor_id,'bindingId',e.binding_id,'approvalRef',e.policy_ref,'recordedAt',e.recorded_at) ORDER BY e.version) FROM stu_admission_events e WHERE e.student_id=s.id),'[]')`

func GetOwnAdmissions(ctx context.Context, s *domain.Store, a core.Actor) (OwnResults, error) {
	return project[OwnResults](ctx, s, a, self, "", `jsonb_build_object(`+resultFields+`)`)
}

const studentAdmissionGrants = ` FROM stu_archive_authorizations p WHERE p.student_id=s.id AND p.binding_id=$5 AND p.valid_from<=statement_timestamp() AND p.valid_until>statement_timestamp()`

func GetStudentAdmissions(ctx context.Context, s *domain.Store, a core.Actor, id string) (Results, error) {
	// A director's ordinary contract scope does not grant access to admissions.
	return domain.Run(ctx, s, a, admissions, func(tx pgx.Tx) (Results, error) {
		return domain.ScanJSON[Results](tx.QueryRow(ctx, scoped+`jsonb_build_object(`+resultFields+`,'history',`+resultHistory+`) FROM student s WHERE $3<>'director' OR EXISTS(SELECT`+studentAdmissionGrants+`)`, id, a.DepartmentID, a.Role, a.UserID, a.BindingID, ""))
	})
}
func RecordOwnApplication(ctx context.Context, s *domain.Store, a core.Actor, in ApplyInput) (Application, error) {
	return change(ctx, s, a, self, "", false, func(tx pgx.Tx, sid string) (Application, error) {
		if utf8.RuneCountInString(stringValue(in.Note)) > 1024 {
			return Application{}, domain.Invalid("note")
		}
		// Snapshot the publicly released title/category/school; withdrawal later must
		// not erase what was submitted. The catalog is never populated by applicants.
		// Withdrawal and publication update the stable resource. Check the current
		// publication in a fresh statement after that lock, never accept a stale
		// SELECT result across a concurrent withdrawal.
		var locked string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM pub_resources WHERE id=$1 FOR SHARE`, in.OpportunityID).Scan(&locked); err != nil {
			return Application{}, notFound(err)
		}
		var title, kind, school string
		err := tx.QueryRow(ctx, `SELECT title,kind,school FROM pub_opportunities WHERE id=$1`, in.OpportunityID).Scan(&title, &kind, &school)
		if err != nil {
			return Application{}, notFound(err)
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO stu_applications(student_id,opportunity_id,title,kind,school,stage) VALUES($1,$2,$3,$4,$5,'submitted') ON CONFLICT(student_id,opportunity_id) DO NOTHING RETURNING id::text`, sid, in.OpportunityID, title, kind, school).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return Application{}, domain.Conflict("already_applied", "此资讯已登记投递")
		}
		if err != nil {
			return Application{}, err
		}
		return appEvent(ctx, tx, a, id, sid, 1, "submitted", stringValue(in.Note))
	})
}
func allowedTransition(from, to string) bool {
	switch from {
	case "submitted":
		return to == "interview" || to == "rejected" || to == "withdrawn" || to == "offered"
	case "interview":
		return to == "interviewed" || to == "withdrawn" || to == "rejected"
	case "interviewed":
		return to == "offered" || to == "rejected" || to == "withdrawn"
	}
	return false
}
func TransitionOwnApplication(ctx context.Context, s *domain.Store, a core.Actor, id string, in Transition) (Application, error) {
	return change(ctx, s, a, self, "", false, func(tx pgx.Tx, sid string) (Application, error) {
		if !text(in.Note) {
			return Application{}, domain.Invalid("note")
		}
		var stage string
		var v int64
		err := tx.QueryRow(ctx, `SELECT stage,version FROM stu_applications WHERE id=$1 AND student_id=$2`, id, sid).Scan(&stage, &v)
		if err != nil {
			return Application{}, notFound(err)
		}
		if v != in.ExpectedVersion {
			return Application{}, stale()
		}
		if !allowedTransition(stage, in.Stage) {
			return Application{}, domain.Conflict("application_transition", "投递阶段不允许此变更")
		}
		if _, err = tx.Exec(ctx, `UPDATE stu_applications SET stage=$1,version=version+1 WHERE id=$2 AND student_id=$3`, in.Stage, id, sid); err != nil {
			return Application{}, err
		}
		return appEvent(ctx, tx, a, id, sid, v+1, in.Stage, in.Note)
	})
}
func appEvent(ctx context.Context, tx pgx.Tx, a core.Actor, id, sid string, v int64, stage, note string) (Application, error) {
	_, err := tx.Exec(ctx, `INSERT INTO stu_application_events(application_id,version,stage,note,actor_id) VALUES($1,$2,$3,$4,$5)`, id, v, stage, strings.TrimSpace(note), a.UserID)
	if err != nil {
		return Application{}, err
	}
	if err = domain.Audit(ctx, tx, a, "student.application."+stage, "application", id, note, v); err != nil {
		return Application{}, err
	}
	return domain.ScanJSON[Application](tx.QueryRow(ctx, `SELECT `+application+` FROM stu_applications p WHERE p.id=$1 AND p.student_id=$2`, id, sid))
}
func stale() *core.Problem { return domain.Conflict("student_version", "记录已变更，请刷新") }
func verifyOutcome(ctx context.Context, tx pgx.Tx, sid string, in OutcomeInput) error {
	switch in.Outcome {
	case "admitted":
		if !text(stringValue(in.Destination)) {
			return domain.Invalid("destination")
		}
	case "not_admitted", "other":
	default:
		return domain.Invalid("outcome")
	}
	if !text(in.Reason) || utf8.RuneCountInString(stringValue(in.Destination)) > 1024 {
		return domain.Invalid("reason")
	}
	if in.ApplicationID != nil {
		var stage string
		err := tx.QueryRow(ctx, `SELECT stage FROM stu_applications WHERE id=$1 AND student_id=$2`, *in.ApplicationID, sid).Scan(&stage)
		if err != nil {
			return notFound(err)
		}
		if in.Outcome == "admitted" && stage != "offered" {
			return domain.Conflict("offer_required", "关联投递尚未获得录取")
		}
	}
	return nil
}
func permission(ctx context.Context, tx pgx.Tx, a core.Actor, sid, action string) (string, error) {
	var ref string
	err := tx.QueryRow(ctx, `SELECT approval_ref FROM stu_archive_authorizations WHERE student_id=$1 AND binding_id=$2 AND action=$3 AND valid_from<=statement_timestamp() AND valid_until>statement_timestamp() FOR SHARE`, sid, a.BindingID, action).Scan(&ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", core.Fail(403, "admission_permission", "此操作尚未获授权")
	}
	return ref, err
}
func admissionEvent(ctx context.Context, tx pgx.Tx, a core.Actor, sid, action, reason string, policy *string) (Admission, error) {
	var v int64
	err := tx.QueryRow(ctx, `INSERT INTO stu_admission_events(student_id,version,action,outcome,destination,application_id,frozen,reason,actor_id,binding_id,policy_ref) SELECT student_id,version,$2,outcome,destination,application_id,frozen,$3,$4,$5,$6 FROM stu_admissions WHERE student_id=$1 RETURNING version`, sid, action, strings.TrimSpace(reason), a.UserID, a.BindingID, policy).Scan(&v)
	if err != nil {
		return Admission{}, err
	}
	if err = domain.Audit(ctx, tx, a, "student.admission."+action, "student", sid, reason, v); err != nil {
		return Admission{}, err
	}
	return domain.ScanJSON[Admission](tx.QueryRow(ctx, `SELECT `+admission+` FROM stu_admissions r WHERE r.student_id=$1`, sid))
}
func RecordOwnOutcome(ctx context.Context, s *domain.Store, a core.Actor, in OutcomeInput) (Admission, error) {
	return change(ctx, s, a, self, "", false, func(tx pgx.Tx, sid string) (Admission, error) {
		if err := verifyOutcome(ctx, tx, sid, in); err != nil {
			return Admission{}, err
		}
		cmd, err := tx.Exec(ctx, `INSERT INTO stu_admissions(student_id,outcome,destination,application_id,version) VALUES($1,$2,$3,$4,1) ON CONFLICT(student_id) DO NOTHING`, sid, in.Outcome, strings.TrimSpace(stringValue(in.Destination)), in.ApplicationID)
		if err != nil {
			return Admission{}, err
		}
		if cmd.RowsAffected() != 1 {
			return Admission{}, domain.Conflict("outcome_exists", "已提交最终结果；更正须经授权")
		}
		return admissionEvent(ctx, tx, a, sid, "record", in.Reason, nil)
	})
}
func CorrectStudentOutcome(ctx context.Context, s *domain.Store, a core.Actor, id string, in CorrectInput) (Admission, error) {
	// Check the action grant before revealing the archive state. The update
	// itself requires NOT frozen even when the supplied version is current.
	return change(ctx, s, a, admissions, id, true, func(tx pgx.Tx, sid string) (Admission, error) {
		ref, err := permission(ctx, tx, a, sid, "correct")
		if err != nil {
			return Admission{}, err
		}
		if err = verifyOutcome(ctx, tx, sid, OutcomeInput{Outcome: in.Outcome, Destination: in.Destination, ApplicationID: in.ApplicationID, Reason: in.Reason}); err != nil {
			return Admission{}, err
		}
		cmd, err := tx.Exec(ctx, `UPDATE stu_admissions SET outcome=$3,destination=$4,application_id=$5,version=version+1 WHERE student_id=$1 AND version=$2 AND NOT frozen`, sid, in.ExpectedVersion, in.Outcome, strings.TrimSpace(stringValue(in.Destination)), in.ApplicationID)
		if err != nil {
			return Admission{}, err
		}
		if cmd.RowsAffected() != 1 {
			return Admission{}, stale()
		}
		return admissionEvent(ctx, tx, a, sid, "correct", in.Reason, &ref)
	})
}
func archiveDecision(ctx context.Context, s *domain.Store, a core.Actor, id string, in DecisionInput, action string) (Admission, error) {
	return change(ctx, s, a, admissions, id, true, func(tx pgx.Tx, sid string) (Admission, error) {
		if !text(in.Reason) {
			return Admission{}, domain.Invalid("reason")
		}
		ref, err := permission(ctx, tx, a, sid, action)
		if err != nil {
			return Admission{}, err
		}
		var frozen bool
		var version int64
		err = tx.QueryRow(ctx, `SELECT frozen,version FROM stu_admissions WHERE student_id=$1`, sid).Scan(&frozen, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return Admission{}, domain.Conflict("result_required", "没有最终结果，不能归档或重新开启")
		}
		if err != nil {
			return Admission{}, err
		}
		if version != in.ExpectedVersion {
			return Admission{}, stale()
		}
		freeze := action == "archive"
		if freeze == frozen {
			return Admission{}, domain.Conflict("archive_state", "当前状态不允许此操作")
		}
		if _, err = tx.Exec(ctx, `UPDATE stu_admissions SET frozen=$2,version=version+1 WHERE student_id=$1`, sid, freeze); err != nil {
			return Admission{}, err
		}
		return admissionEvent(ctx, tx, a, sid, action, in.Reason, &ref)
	})
}
func ArchiveStudentOutcome(ctx context.Context, s *domain.Store, a core.Actor, id string, in DecisionInput) (Admission, error) {
	return archiveDecision(ctx, s, a, id, in, "archive")
}
func ReopenStudentOutcome(ctx context.Context, s *domain.Store, a core.Actor, id string, in DecisionInput) (Admission, error) {
	return archiveDecision(ctx, s, a, id, in, "reopen")
}
