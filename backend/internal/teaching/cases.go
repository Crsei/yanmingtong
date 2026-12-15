package teaching

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

const caseScope = ` JOIN edu_delivery_scope d ON d.id=c.id JOIN edu_plans p ON p.lead_id=d.lead_id JOIN acq_students s ON s.id=d.student_id WHERE d.id=$1 AND d.department_id=$2 AND ($3='academic' OR d.teacher_binding_id=$4) `
const caseBase = `'delivery',` + teacherDeliveryJSON + `,'studentName',s.customer_name,'classType',p.class_type,'version',c.version,'percent',c.percent,'resultUrl',c.result_url,`
const competitionQuery = `SELECT jsonb_strip_nulls(jsonb_build_object(` + caseBase + `'competitionType',c.competition_type,'registration',c.registration,'award',c.award,'authors',c.authors)) FROM edu_competitions c ` + caseScope + ` AND d.kind='competition'`
const patentQuery = `SELECT jsonb_strip_nulls(jsonb_build_object(` + caseBase + `'patentType',c.patent_type,'goal',c.goal,'path',c.path,'status',c.status,'holders',c.holders,'inventors',c.inventors)) FROM edu_patents c ` + caseScope + ` AND d.kind='patent'`

func GetCompetitionCase(ctx context.Context, s *domain.Store, a core.Actor, id string) (Competition, error) {
	return domain.Run(ctx, s, a, caseStaff, func(tx pgx.Tx) (Competition, error) {
		return domain.ScanJSON[Competition](tx.QueryRow(ctx, competitionQuery, id, a.DepartmentID, a.Role, a.BindingID))
	})
}
func GetPatentCase(ctx context.Context, s *domain.Store, a core.Actor, id string) (Patent, error) {
	return domain.Run(ctx, s, a, caseStaff, func(tx pgx.Tx) (Patent, error) {
		return domain.ScanJSON[Patent](tx.QueryRow(ctx, patentQuery, id, a.DepartmentID, a.Role, a.BindingID))
	})
}
func caseHistory(ctx context.Context, tx pgx.Tx, a core.Actor, id string, version int64, kind, query string) (Receipt, error) {
	var snapshot json.RawMessage
	if e := tx.QueryRow(ctx, query, id, a.DepartmentID, a.Role, a.BindingID).Scan(&snapshot); e != nil {
		return Receipt{}, missing(e)
	}
	if _, e := tx.Exec(ctx, `INSERT INTO edu_case_history(delivery_id,version,actor_id,detail) VALUES($1,$2,$3,$4)`, id, version, a.UserID, snapshot); e != nil {
		return Receipt{}, e
	}
	return Receipt{ID: id, Version: version}, domain.Audit(ctx, tx, a, "teaching."+kind+".record", kind, id, "case revision", version)
}
func validAttribution(names []string) bool { return len(names) > 0 && nonblank(names...) }
func SetCompetitionProgress(ctx context.Context, s *domain.Store, a core.Actor, id string, in CompetitionInput) (Receipt, error) {
	return domain.Run(ctx, s, a, caseStaff, func(tx pgx.Tx) (Receipt, error) {
		if in.Percent < 0 || in.Percent > 100 || in.ExpectedVersion < 0 || !nonblank(in.CompetitionType, in.Registration, in.Award) || !validAttribution(in.Authors) || in.ResultURL != "" && !validURL(in.ResultURL) {
			return Receipt{}, domain.Invalid("competition")
		}
		if _, err := lockTask(ctx, tx, a, id, "competition"); err != nil {
			return Receipt{}, err
		}
		var v int64
		e := tx.QueryRow(ctx, `SELECT coalesce((SELECT version FROM edu_competitions WHERE id=$1),0)`, id).Scan(&v)
		if e != nil {
			return Receipt{}, e
		}
		if v != in.ExpectedVersion {
			return Receipt{}, domain.Conflict("case_changed", "竞赛版本已变更")
		}
		v++
		_, e = tx.Exec(ctx, `INSERT INTO edu_competitions(id,version,competition_type,registration,award,authors,percent,result_url) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')) ON CONFLICT(id) DO UPDATE SET version=excluded.version,competition_type=excluded.competition_type,registration=excluded.registration,award=excluded.award,authors=excluded.authors,percent=excluded.percent,result_url=excluded.result_url`, id, v, in.CompetitionType, in.Registration, in.Award, in.Authors, in.Percent, in.ResultURL)
		if e != nil {
			return Receipt{}, e
		}
		return caseHistory(ctx, tx, a, id, v, "competition", competitionQuery)
	})
}
func SetPatentProgress(ctx context.Context, s *domain.Store, a core.Actor, id string, in PatentInput) (Receipt, error) {
	return domain.Run(ctx, s, a, caseStaff, func(tx pgx.Tx) (Receipt, error) {
		if in.Percent < 0 || in.Percent > 100 || in.ExpectedVersion < 0 || !validAttribution(in.Holders) || !validAttribution(in.Inventors) || in.ResultURL != "" && !validURL(in.ResultURL) {
			return Receipt{}, domain.Invalid("patent")
		}
		switch in.PatentType {
		case "software", "design", "utility", "invention":
		default:
			return Receipt{}, domain.Invalid("patentType")
		}
		if in.Goal != "application" && in.Goal != "grant" || in.Path != "personal" && in.Path != "school" {
			return Receipt{}, domain.Invalid("path")
		}
		if _, e := lockTask(ctx, tx, a, id, "patent"); e != nil {
			return Receipt{}, e
		}
		var v int64
		var pt, goal, path, status string
		e := tx.QueryRow(ctx, `SELECT version,patent_type,goal,path,status FROM edu_patents WHERE id=$1`, id).Scan(&v, &pt, &goal, &path, &status)
		if e != nil && e != pgx.ErrNoRows {
			return Receipt{}, e
		}
		if v != in.ExpectedVersion {
			return Receipt{}, domain.Conflict("case_changed", "专利版本已变更")
		}
		if v == 0 {
			if in.Path == "personal" && in.Status != "fee_reduced" || in.Path == "school" && in.Status != "school_complete" {
				return Receipt{}, domain.Invalid("status")
			}
		} else {
			if pt != in.PatentType || goal != in.Goal || path != in.Path {
				return Receipt{}, domain.Conflict("case_route_fixed", "不可更换既有专利类型、目标或办理路径")
			}
			if in.Status != status {
				var approved bool
				e := tx.QueryRow(ctx, `SELECT true FROM edu_patent_transitions WHERE department_id=$1 AND patent_type=$2 AND goal=$3 AND path=$4 AND from_status=$5 AND to_status=$6 FOR SHARE`, a.DepartmentID, pt, goal, path, status, in.Status).Scan(&approved)
				if e == pgx.ErrNoRows {
					return Receipt{}, domain.Conflict("transition_not_approved", "该专利类型与路径未获准进入此状态")
				}
				if e != nil {
					return Receipt{}, e
				}
			}
		}
		v++
		_, e = tx.Exec(ctx, `INSERT INTO edu_patents(id,version,patent_type,goal,path,status,holders,inventors,percent,result_url) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')) ON CONFLICT(id) DO UPDATE SET version=excluded.version,status=excluded.status,holders=excluded.holders,inventors=excluded.inventors,percent=excluded.percent,result_url=excluded.result_url`, id, v, in.PatentType, in.Goal, in.Path, in.Status, in.Holders, in.Inventors, in.Percent, in.ResultURL)
		if e != nil {
			return Receipt{}, e
		}
		return caseHistory(ctx, tx, a, id, v, "patent", patentQuery)
	})
}
func sendCaseReminder(ctx context.Context, s *domain.Store, a core.Actor, id, kind string, in Reminder) (Count, error) {
	return domain.Run(ctx, s, a, caseStaff, func(tx pgx.Tx) (Count, error) {
		if !nonblank(in.Body) {
			return Count{}, domain.Invalid("body")
		}
		sid, e := lockTask(ctx, tx, a, id, kind)
		if e != nil {
			return Count{}, e
		}
		var ok bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM edu_student_outcomes WHERE delivery_id=$1 AND kind=$2)`, id, kind).Scan(&ok)
		if e != nil {
			return Count{}, e
		}
		if !ok {
			return Count{}, domain.NotFound()
		}
		v, e := deliver(ctx, s, tx, a, []string{sid}, nil, in.Body, kind+".reminder", nil)
		if e != nil {
			return Count{}, e
		}
		return v, domain.Audit(ctx, tx, a, "teaching."+kind+".reminder", kind, id, "sent to linked student", 1)
	})
}
func SendCompetitionReminder(ctx context.Context, s *domain.Store, a core.Actor, id string, in Reminder) (Count, error) {
	return sendCaseReminder(ctx, s, a, id, "competition", in)
}
func SendPatentReminder(ctx context.Context, s *domain.Store, a core.Actor, id string, in Reminder) (Count, error) {
	return sendCaseReminder(ctx, s, a, id, "patent", in)
}
