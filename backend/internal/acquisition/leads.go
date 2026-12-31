package acquisition

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Only an imported contract follows its exact signing grant across departments.
// Its student link requires separate dossier access, and originals stay local.
const salesLeadProjection = `SELECT l.id::text,l.sales_id::text,l.department_id::text,l.customer_name,l.nickname,l.business_date::text,
 l.source,l.project,l.school_major,coalesce(l.teacher_id::text,''),coalesce(trim_scale(l.quoted_amount)::text,''),l.currency,
 coalesce(l.referral_id::text,''),l.match_reason,CASE WHEN l.referral_id IS NULL AND i.blogger_binding_id IS NULL THEN 'sales' ELSE 'blogger' END,
 l.status,coalesce(sf.status,l.status),l.version,c.id IS NOT NULL,coalesce(trim_scale(c.amount)::text,''),
 coalesce((CASE WHEN i.contract_id IS NULL THEN c.student_id ELSE s.id END)::text,''),coalesce(c.id::text,''),
 coalesce((CASE WHEN l.department_id=a.department_id THEN c.original_file_id END)::text,''),coalesce(c.signed_on::text,''),
 coalesce(i.contract_number,''),coalesce(d.name,''),coalesce(u.display_name,''),coalesce(i.intermediary,''),coalesce(i.referrer,''),
 'YMT-'||l.customer_number,l.phone,l.follow_note,coalesce(l.responsible_id,l.sales_id)::text,owner.display_name,
 l.updated_at,coalesce(editor.display_name,''),coalesce(original.filename,''),coalesce(head.display_name,''),
 (SELECT count(*) FROM edu_delivery_scope task WHERE task.lead_id=l.id AND task.teacher_binding_id IS NULL),
 ` + collectionFields + `
 FROM role_bindings a JOIN acq_leads l ON (l.sales_id=a.user_id OR l.responsible_id=a.user_id)
 JOIN users owner ON owner.id=coalesce(l.responsible_id,l.sales_id)
 LEFT JOIN users editor ON editor.id=l.updated_by
 LEFT JOIN edu_plans ep ON ep.lead_id=l.id
 LEFT JOIN edu_major_heads h ON h.major_id=ep.major_id
 LEFT JOIN edu_active_bindings hb ON hb.id=h.binding_id
 LEFT JOIN users head ON head.id=hb.user_id
 LEFT JOIN acq_collections pay ON pay.lead_id=l.id AND l.department_id=a.department_id
 LEFT JOIN private_files proof ON proof.id=pay.evidence_id
 LEFT JOIN acq_contracts c ON c.lead_id=l.id
 LEFT JOIN LATERAL (
    SELECT f.status FROM acq_follows f WHERE f.lead_id=l.id AND f.version>c.signed_version
    ORDER BY f.version DESC LIMIT 1
 ) sf ON true
 LEFT JOIN private_files original ON original.id=c.original_file_id AND l.department_id=a.department_id
 LEFT JOIN acq_contract_imports i ON i.contract_id=c.id
 LEFT JOIN departments d ON i.contract_id IS NOT NULL AND d.id=c.department_id
 LEFT JOIN role_bindings b ON b.id=i.blogger_binding_id
 LEFT JOIN users u ON u.id=b.user_id
 LEFT JOIN acq_students s ON i.contract_id IS NOT NULL AND s.id=c.student_id AND s.department_id=a.department_id
   AND s.sales_id=a.user_id AND (s.sales_binding_id IS NULL OR s.sales_binding_id=a.id)
 WHERE ((i.contract_id IS NULL AND l.department_id=a.department_id)
   OR (i.contract_id IS NOT NULL AND c.sales_id=a.user_id AND c.binding_id=a.id))`

func scanSalesLead(row pgx.Row) (Lead, error) {
	var l Lead
	err := row.Scan(&l.ID, &l.SalesID, &l.DepartmentID, &l.CustomerName, &l.Nickname, &l.Date, &l.Source, &l.Project,
		&l.SchoolMajor, &l.TeacherID, &l.QuotedAmount, &l.Currency, &l.ReferralID, &l.MatchReason, &l.Origin,
		&l.Status, &l.FollowStatus, &l.Version, &l.Signed, &l.ContractAmount, &l.StudentID, &l.ContractID, &l.OriginalFileID, &l.SignedOn,
		&l.ContractNumber, &l.BusinessDepartment, &l.BloggerName, &l.Intermediary, &l.Referrer, &l.CustomerNumber, &l.Phone, &l.Note, &l.ResponsibleID, &l.ResponsibleName, &l.UpdatedAt, &l.UpdatedBy, &l.OriginalName, &l.AcademicHead, &l.Unassigned, &l.Collection, &l.SubmittedAt, &l.EvidenceName)
	return l, err
}

func ownedLead(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (Lead, error) {
	if !validID(id) {
		return Lead{}, invalid("id")
	}
	l, err := scanSalesLead(tx.QueryRow(ctx, salesLeadProjection+` AND a.id=$1 AND l.id=$2`, a.BindingID, id))
	return l, leadScopedError(err)
}

// Every mutable pre-sale operation serializes on the same row as Sign.
func lockOpenLead(ctx context.Context, tx pgx.Tx, a core.Actor, id string, expected int64) error {
	if !validID(id) {
		return invalid("id")
	}
	if expected < 1 {
		return invalid("expectedVersion")
	}
	var version int64
	var status string
	err := tx.QueryRow(ctx, `SELECT version,status FROM acq_leads WHERE department_id=$1 AND sales_id=$2 AND id=$3 FOR UPDATE`, a.DepartmentID, a.UserID, id).Scan(&version, &status)
	if err != nil {
		return leadScopedError(err)
	}
	if status == "已签单" {
		return conflict("lead_signed", "已签单的线索不可修改")
	}
	if version != expected {
		return conflict("version_conflict", "线索已更新，请刷新后重试")
	}
	return nil
}

// Follow-ups, candidate lookups and service plans remain department-scoped.
const localSalesLead = `l.id=$1 AND l.department_id=$2 AND (l.sales_id=$3 OR l.responsible_id=$3)
 AND NOT EXISTS (SELECT FROM acq_contracts c JOIN acq_contract_imports i ON i.contract_id=c.id
   WHERE c.lead_id=l.id AND c.binding_id<>$4)`

func requireOwnedLead(ctx context.Context, tx pgx.Tx, a core.Actor, id string) error {
	if !validID(id) {
		return invalid("id")
	}
	var n int
	return leadScopedError(tx.QueryRow(ctx, `SELECT 1 FROM acq_leads l WHERE `+localSalesLead, id, a.DepartmentID, a.UserID, a.BindingID).Scan(&n))
}

func (s *Service) CreateLead(ctx context.Context, a core.Actor, in LeadInput) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) {
		if err := validateLead(in); err != nil {
			return Lead{}, err
		}
		if in.ResponsibleID == "" {
			in.ResponsibleID = a.UserID
		}
		if in.InitialStatus == "" {
			in.InitialStatus = "待接待"
		}
		if err := requireLeadStaff(ctx, tx, a.DepartmentID, in.ResponsibleID, "sales"); err != nil {
			return Lead{}, err
		}
		if err := requireLeadStaff(ctx, tx, a.DepartmentID, in.TeacherID, "teacher"); err != nil {
			return Lead{}, err
		}
		if in.ReferralID != "" {
			if err := lockUnclaimedReferral(ctx, tx, a.DepartmentID, in.ReferralID); err != nil {
				return Lead{}, err
			}
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO acq_leads(department_id,sales_id,customer_name,nickname,business_date,source,project,school_major,teacher_id,quoted_amount,currency,referral_id,match_reason,phone,follow_note,status,updated_at,updated_by)
   VALUES($1,$2,$3,$4,$5::text::date,$6,$7,$8,nullif($9,'')::uuid,nullif($10,'')::numeric,$11,nullif($12,'')::uuid,$13,$14,$15,$16,now(),$17) RETURNING id::text`, a.DepartmentID, in.ResponsibleID, in.CustomerName, in.Nickname, in.Date, in.Source, in.Project, in.SchoolMajor, in.TeacherID, in.QuotedAmount, in.Currency, in.ReferralID, in.MatchReason, in.Phone, in.Note, in.InitialStatus, a.UserID).Scan(&id)
		if err != nil {
			return Lead{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO acq_plans(lead_id,department_id) VALUES($1,$2)`, id, a.DepartmentID); err != nil {
			return Lead{}, err
		}
		note := in.Note
		if note == "" {
			note = "新建客户线索"
		}
		if err = recordLeadFollow(ctx, tx, a, id, in.InitialStatus, note, 1); err != nil {
			return Lead{}, err
		}
		if err = core.Audit(ctx, tx, a, "lead.create", "lead", id, "新建客户线索", 1); err != nil {
			return Lead{}, err
		}
		if in.ReferralID != "" {
			if err = core.Audit(ctx, tx, a, "lead.link_referral", "lead", id, in.MatchReason, 1); err != nil {
				return Lead{}, err
			}
		}
		return savedCustomer(ctx, tx, a, id)
	})
}

func (s *Service) GetLead(ctx context.Context, a core.Actor, id string) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) { return ownedLead(ctx, tx, a, id) })
}

func (s *Service) Leads(ctx context.Context, a core.Actor, q LeadQuery) (Page[Lead], error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Page[Lead], error) {
		search := strings.TrimSpace(q.Search)
		if !optionalLeadText(search, leadShort) {
			return Page[Lead]{}, invalid("q")
		}
		if q.Status != "" && !validFollowStatus(q.Status) && q.Status != "已签单" {
			return Page[Lead]{}, invalid("status")
		}
		if q.Origin != "" && q.Origin != "sales" && q.Origin != "blogger" {
			return Page[Lead]{}, invalid("origin")
		}
		return readLeadPage(ctx, tx, q.PageQuery, salesLeadProjection+`
   AND a.id=$3 AND l.id>$1
   AND ($4='' OR strpos(lower(l.customer_name),lower($4))>0 OR strpos(lower(l.nickname),lower($4))>0
     OR strpos(l.phone,$4)>0 OR strpos(lower('YMT-'||l.customer_number),lower($4))>0 OR strpos(lower(i.contract_number),lower($4))>0)
   AND ($5='' OR (CASE WHEN $7 THEN coalesce(sf.status,l.status) ELSE l.status END)=$5) AND ($6='' OR (l.referral_id IS NULL AND i.blogger_binding_id IS NULL)=($6='sales'))
   ORDER BY l.id LIMIT $2`, func(row pgx.CollectableRow) (Lead, error) { return scanSalesLead(row) }, func(l Lead) string { return l.ID }, a.BindingID, search, q.Status, q.Origin, q.FilterFollow)
	})
}

func (s *Service) FollowUp(ctx context.Context, a core.Actor, id string, in FollowInput) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) {
		if err := lockOpenLead(ctx, tx, a, id, in.ExpectedVersion); err != nil {
			return Lead{}, err
		}
		if !validFollowStatus(in.Status) {
			return Lead{}, invalid("status")
		}
		if !textOK(in.Note, leadLong) {
			return Lead{}, invalid("note")
		}
		if _, err := tx.Exec(ctx, `UPDATE acq_leads SET status=$2,version=version+1,follow_note=$3,updated_by=$4,updated_at=now() WHERE id=$1`, id, in.Status, in.Note, a.UserID); err != nil {
			return Lead{}, err
		}
		version := in.ExpectedVersion + 1
		if err := recordLeadFollow(ctx, tx, a, id, in.Status, in.Note, version); err != nil {
			return Lead{}, err
		}
		if err := core.Audit(ctx, tx, a, "lead.follow", "lead", id, "登记跟进记录", version); err != nil {
			return Lead{}, err
		}
		return ownedLead(ctx, tx, a, id)
	})
}

func (s *Service) History(ctx context.Context, a core.Actor, id string, q PageQuery, order string) (Page[Follow], error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Page[Follow], error) {
		if err := requireOwnedLead(ctx, tx, a, id); err != nil {
			return Page[Follow]{}, err
		}
		const scoped = `SELECT f.id::text,f.status,f.note,f.actor_id::text,f.created_at,f.version FROM acq_follows f
   JOIN acq_leads l ON l.id=f.lead_id WHERE l.department_id=$3 AND (l.sales_id=$4 OR l.responsible_id=$4) AND l.id=$5`
		var query string
		switch order {
		case "":
			query = scoped + ` AND f.id>$1 ORDER BY f.id LIMIT $2`
		case "recent":
			// (lead_id,version) is unique. A missing or foreign anchor yields NULL, never another lead's boundary.
			query = scoped + ` AND f.version <= CASE WHEN $1::uuid='00000000-0000-0000-0000-000000000000' THEN l.version
     ELSE (SELECT anchor.version-1 FROM acq_follows anchor WHERE anchor.lead_id=$5 AND anchor.id=$1) END
   ORDER BY f.version DESC LIMIT $2`
		default:
			return Page[Follow]{}, invalid("order")
		}
		return readLeadPage(ctx, tx, q, query, func(row pgx.CollectableRow) (Follow, error) {
			var f Follow
			err := row.Scan(&f.ID, &f.Status, &f.Note, &f.ActorID, &f.CreatedAt, &f.Version)
			return f, err
		}, func(f Follow) string { return f.ID }, a.DepartmentID, a.UserID, id)
	})
}

func (s *Service) LinkReferral(ctx context.Context, a core.Actor, id string, in LinkInput) (Lead, error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Lead, error) {
		if err := lockOpenLead(ctx, tx, a, id, in.ExpectedVersion); err != nil {
			return Lead{}, err
		}
		if err := validateLeadMatch(in.ReferralID, in.MatchReason); err != nil {
			return Lead{}, err
		}
		if err := lockUnclaimedReferral(ctx, tx, a.DepartmentID, in.ReferralID); err != nil {
			return Lead{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE acq_leads SET referral_id=$2,match_reason=$3,version=version+1 WHERE id=$1 AND referral_id IS NULL`, id, in.ReferralID, in.MatchReason)
		if err != nil {
			return Lead{}, err
		}
		if tag.RowsAffected() != 1 {
			return Lead{}, conflict("lead_has_referral", "线索已关联获客记录")
		}
		if err = core.Audit(ctx, tx, a, "lead.link_referral", "lead", id, in.MatchReason, in.ExpectedVersion+1); err != nil {
			return Lead{}, err
		}
		return ownedLead(ctx, tx, a, id)
	})
}

func (s *Service) Candidates(ctx context.Context, a core.Actor, id string, q PageQuery) (Page[Candidate], error) {
	return withActor(ctx, s, a, "sales", func(tx pgx.Tx) (Page[Candidate], error) {
		if err := requireOwnedLead(ctx, tx, a, id); err != nil {
			return Page[Candidate]{}, err
		}
		return readLeadPage(ctx, tx, q, `SELECT s.id::text,s.customer_name,s.nickname FROM acq_leads l
   JOIN acq_students s ON s.department_id=l.department_id AND s.sales_id=l.sales_id AND (s.sales_binding_id IS NULL OR s.sales_binding_id=$6)
   WHERE l.department_id=$3 AND (l.sales_id=$4 OR l.responsible_id=$4) AND l.id=$5 AND s.id>$1
   AND (s.customer_name IN(l.customer_name,nullif(l.nickname,'')) OR nullif(s.nickname,'') IN(l.customer_name,nullif(l.nickname,'')))
   ORDER BY s.id LIMIT $2`, func(row pgx.CollectableRow) (Candidate, error) {
			var c Candidate
			err := row.Scan(&c.StudentID, &c.CustomerName, &c.Nickname)
			return c, err
		}, func(c Candidate) string { return c.StudentID }, a.DepartmentID, a.UserID, id, a.BindingID)
	})
}
