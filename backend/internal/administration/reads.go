package administration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/finance"
	"yanmingtong/backend/internal/identity"
)

// Only project the fields the desk needs. In particular, never serialize a
// user, session or import row wholesale. Audit cursors remain decimal strings.
const unitsQuery = `SELECT json_build_object('id',d.id,'code',d.code,'name',d.name,
 'financeDepartment',d.finance_department,
 'members',(SELECT count(DISTINCT user_id) FROM edu_active_bindings WHERE department_id=d.id),
 'directors',(SELECT string_agg(u.display_name,'、' ORDER BY u.display_name) FROM edu_active_bindings b JOIN users u ON u.id=b.user_id WHERE b.department_id=d.id AND b.role='director'),
 'academics',ARRAY(SELECT json_build_object('id',b.id,'name',u.display_name) FROM edu_active_bindings b JOIN users u ON u.id=b.user_id WHERE b.department_id=d.id AND b.role='academic' ORDER BY u.display_name,b.id),
 'heads',coalesce((SELECT json_object_agg(h.track,h.binding_id) FROM edu_major_heads h WHERE h.department_id=d.id),'{}'),
 'majors',ARRAY(SELECT json_build_object('code',m.code,'name',m.name) FROM majors m WHERE m.department_id=d.id ORDER BY m.code))
 FROM departments d WHERE $1='' OR d.id=nullif($1,'')::uuid ORDER BY d.code`

const peopleQuery = `WITH scope AS (SELECT nullif($5,'')::uuid department_id,nullif($6,'')::uuid actor_id), page AS (
 SELECT u.id,u.display_name,u.version,u.disabled_at,u.must_change_password,u.created_at FROM users u
 WHERE ($1='' OR strpos(lower(u.display_name),lower($1))>0 OR u.id::text=$1 OR EXISTS(
 SELECT 1 FROM login_identifiers i WHERE i.user_id=u.id AND strpos(lower(i.normalized),lower($1))>0))
 AND (($2='' AND $3='') OR EXISTS(SELECT 1 FROM role_bindings b JOIN departments d ON d.id=b.department_id
 WHERE b.user_id=u.id AND ($2='' OR d.code=$2) AND ($3='' OR b.role=$3) AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())))
 ORDER BY u.created_at DESC,u.id LIMIT 31 OFFSET $4)
 SELECT json_build_object('id',p.id,'name',p.display_name,'version',p.version,'disabled',p.disabled_at IS NOT NULL,'temporary',p.must_change_password,
 'duplicateName',EXISTS(SELECT FROM users other WHERE other.id<>p.id AND lower(btrim(other.display_name))=lower(btrim(p.display_name))),
 'readOnly',scope.department_id IS NOT NULL AND NOT (` + manageableAccount + `),
 'localTeaching',scope.department_id IS NOT NULL AND (` + localTeachingAccess + `),
 'teachingHome',CASE WHEN (` + canGrantTeaching + `) THEN
    (SELECT name FROM departments WHERE id=` + firstTeachingDepartment + `) END,
 'identifiers',ARRAY(SELECT normalized FROM login_identifiers WHERE user_id=p.id ORDER BY namespace,normalized),
 'preview',EXISTS(SELECT FROM preview_grants g JOIN role_bindings b ON b.id=g.admin_binding_id WHERE b.user_id=p.id),
 'systemAdmin',EXISTS(SELECT FROM system_administrators a JOIN role_bindings b ON b.id=a.binding_id WHERE b.user_id=p.id),
 'payees',ARRAY(SELECT json_build_object('department',d.code,'kind',f.kind) FROM fin_payees f JOIN departments d ON d.id=f.department_id
 WHERE f.user_id=p.id AND (scope.department_id IS NULL OR f.department_id=scope.department_id) ORDER BY d.code,f.kind),
 'bindings',ARRAY(SELECT json_build_object('id',b.id,'role',b.role,'title',b.title,'department',d.code,'departmentName',d.name,'major',m.name,
 'from',b.valid_from,'until',b.valid_until,'state',CASE WHEN b.valid_until<=statement_timestamp() THEN 'expired' WHEN b.valid_from>statement_timestamp() THEN 'planned' ELSE 'current' END,
 'contractAccess',CASE WHEN scope.department_id IS NULL THEN (SELECT json_build_object('enabled',g.enabled,'revision',g.revision)
 FROM acq_contract_import_bindings g WHERE g.binding_id=b.id) END,
 'qualifications',ARRAY(SELECT json_build_object('kind',kind,'revision',revision,'enabled',enabled) FROM edu_teacher_eligibility WHERE binding_id=b.id ORDER BY kind),
 'advisorAccess',ARRAY(SELECT json_build_object('capability',capability,'revision',revision,'enabled',enabled) FROM edu_advisor_access WHERE binding_id=b.id ORDER BY capability))
 FROM role_bindings b JOIN departments d ON d.id=b.department_id LEFT JOIN majors m ON m.id=b.major_id WHERE b.user_id=p.id
 AND (scope.department_id IS NULL OR b.department_id=scope.department_id)
 ORDER BY b.valid_until DESC NULLS FIRST,d.code,b.role,b.valid_from DESC)) FROM page p CROSS JOIN scope ORDER BY p.created_at DESC,p.id`

// Keep the previous and current approved policy versions available. Source
// money never passes through a JavaScript floating point conversion.
const rulesQuery = `WITH department AS (SELECT id FROM departments WHERE code=$1)
 SELECT json_build_object('academic',ARRAY(SELECT to_json(p) FROM edu_policies p JOIN department d ON d.id=p.department_id ORDER BY version DESC),
 'hasPendingDelivery',EXISTS(SELECT FROM edu_plans p JOIN edu_services s USING(lead_id)
   WHERE p.department_id=department.id AND s.status='待交付'),
 'fees',ARRAY(SELECT to_jsonb(f)||jsonb_build_object('replaced',EXISTS(SELECT FROM acq_fee_policies n WHERE n.replaces_id=f.id))
   FROM acq_fee_policies f JOIN department d ON d.id=f.department_id ORDER BY effective_from DESC,origin,published_at DESC),
 'defaultTrack',(SELECT CASE WHEN count(DISTINCT m.name)=1 THEN fin_track(min(m.name)) END
   FROM majors m JOIN department d ON d.id=m.department_id WHERE m.name IN ('设计','理工','文科')),
 'businessDate',(statement_timestamp() AT TIME ZONE coalesce((SELECT timezone FROM edu_current_policy WHERE department_id=department.id),'Asia/Shanghai'))::date,
 'lessonTracks',$2::jsonb,
 'deliveryCategories',ARRAY(SELECT json_build_object('track',k.track,'category',k.category,'label',k.label)
   FROM fin_department_categories k JOIN department d ON d.id=k.department_id ORDER BY k.track,k.label),
 'finance',ARRAY(SELECT to_jsonb(f)||jsonb_build_object('track',fin_track(f.track),'rate',f.rate::text,
   'replaced',n.id IS NOT NULL,'valid_until',least(n.valid_from,f.valid_until))
   FROM fin_policies f JOIN department d ON d.id=f.department_id LEFT JOIN fin_policies n ON n.replaces_id=f.id
   ORDER BY f.valid_from DESC,n.id IS NOT NULL,f.kind,f.version)) FROM department`

// Use a keyset rather than an offset: a new login or file operation between
// pages must not push an already viewed event onto the next page. The detail
// projection for academic changes deliberately excludes notes and materials.
const auditQuery = `WITH page AS (
 SELECT l.id,l.created_at,l.action,l.object_type,l.object_id,l.reason,l.version,l.operator_name,l.change_summary,
 l.actor_id,l.role,l.binding_id,l.database_actor,u.display_name,d.name department
 FROM audit_log l LEFT JOIN users u ON u.id=l.actor_id LEFT JOIN role_bindings b ON b.id=l.binding_id LEFT JOIN departments d ON d.id=b.department_id
 WHERE ($1='' OR strpos(lower(concat_ws(' ',l.action,l.object_id,l.actor_id,l.binding_id,l.operator_name,l.change_summary,l.reason,u.display_name,d.name,l.database_actor)),lower($1))>0)
 AND ($2='' OR starts_with(l.action,$2)) AND ($3::bigint=0 OR l.id<$3)
 AND ($4::timestamptz IS NULL OR l.created_at>=$4) AND ($5::timestamptz IS NULL OR l.created_at<$5)
 AND ($6='' OR (b.department_id=nullif($6,'')::uuid
 AND NOT EXISTS(SELECT FROM system_administrators a WHERE a.binding_id=b.id)
 AND NOT EXISTS(SELECT FROM preview_grants g WHERE g.admin_binding_id=b.id)
 AND l.action NOT IN ('session.preview','finance.view_dividend','finance.view_dividends')
 AND CASE WHEN l.action='session.switch' THEN EXISTS(SELECT FROM role_bindings r WHERE r.id=l.object_id::uuid AND r.department_id=b.department_id)
 WHEN starts_with(l.action,'file.') THEN EXISTS(SELECT FROM private_files f WHERE f.id=l.object_id::uuid AND f.requested_department_id=b.department_id)
 ELSE true END))
 ORDER BY l.id DESC LIMIT 31)
 SELECT json_build_object('id',p.id::text,'time',p.created_at,'operator',p.operator_name,'actor',p.display_name,'account',p.actor_id,
 'database',p.database_actor,'role',p.role,'department',p.department,'binding',p.binding_id,'action',p.action,'type',p.object_type,
 'object',p.object_id,'version',p.version,'reason',p.reason,'summary',p.change_summary,
 'changes',CASE WHEN p.object_type IN ('edu_service','edu_plan') AND p.version>1 THEN (
 SELECT jsonb_object_agg(k.key,CASE WHEN k.key IN ('deadline','status','service_status','teacher_binding_id','advisor_binding_id','major_id')
 THEN jsonb_build_array(old.snapshot->k.key,current.snapshot->k.key) ELSE 'true'::jsonb END)
 FROM edu_revisions current JOIN edu_revisions old ON old.id=current.id AND old.resource=current.resource AND old.version=current.version-1
 CROSS JOIN LATERAL jsonb_object_keys(current.snapshot) k(key)
 WHERE current.resource=substr(p.object_type,5) AND current.id=(CASE WHEN p.object_type IN ('edu_service','edu_plan') THEN p.object_id::uuid END)
 AND current.version=p.version AND k.key NOT IN ('version','ddl_version') AND current.snapshot->k.key IS DISTINCT FROM old.snapshot->k.key) END)
 FROM page p ORDER BY p.id DESC`

func (s *Service) Read(ctx context.Context, session identity.Session, view string, q url.Values) ([]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var items []json.RawMessage
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.auth.AuthorizeSystem(ctx, tx, session); err != nil {
			return err
		}
		scope, err := readDepartment(ctx, tx, session, q.Get("department"))
		if err != nil {
			return err
		}
		switch view {
		case "teachingDepartments":
			items, err = teachingDepartments(ctx, tx, scope, q.Get("q"))
		case "deliveryTemplates", "deliveryPrices":
			items, err = deliveryRuleRows(ctx, tx, view, scope.code, q)
		case "offers", "offerResources":
			if !session.SystemAdmin {
				return outsideDepartment()
			}
			items, err = offerRows(ctx, tx, view, q)
		case "recordStaff":
			if !unitCode.MatchString(scope.code) {
				return rejected("请选择业务部门。")
			}
			var staff pgx.Rows
			staff, err = tx.Query(ctx, `SELECT json_build_object('id',b.binding_id,'name',u.display_name,'role',b.role,'department',d.code,
			 'major',coalesce(m.code,''),'identifier',coalesce((SELECT normalized FROM login_identifiers WHERE user_id=u.id ORDER BY namespace='employee' DESC,namespace,normalized LIMIT 1),''))
			 FROM system_workspace_targets b JOIN departments d ON d.id=b.department_id JOIN users u ON u.id=b.user_id
			 JOIN role_bindings r ON r.id=b.binding_id LEFT JOIN majors m ON m.id=r.major_id AND m.department_id=r.department_id
			 WHERE d.code=$1 AND b.role NOT IN ('student','guest') ORDER BY u.display_name,b.role,b.binding_id`, scope.code)
			if err == nil {
				items, err = pgx.CollectRows(staff, pgx.RowTo[json.RawMessage])
			}
		case "entryStaff", "students":
			items, err = registrationRows(ctx, tx, view, q, scope)
		case "lessons":
			items, err = lessonRows(ctx, tx, q, scope.code)
		default:
			items, err = read(ctx, tx, view, q, scope)
		}
		return err
	})
	if err != nil {
		return nil, problem(err)
	}
	return items, nil
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func read(ctx context.Context, db querier, view string, q url.Values, scope departmentFilter) ([]json.RawMessage, error) {
	keyword, dept := strings.TrimSpace(q.Get("q")), scope.code
	if len(keyword) > 512 || len(dept) > 48 || len(q.Get("action")) > 80 {
		return nil, rejected("查询条件过长")
	}
	var sql string
	var args []any
	switch view {
	case "units":
		sql, args = unitsQuery, []any{scope.id}
	case "nameCheck":
		sql, args = `SELECT json_build_object('taken',(`+employeeNameTakenQuery+`))`, []any{keyword, ""}
	case "people":
		offset, err := strconv.ParseInt(q.Get("offset"), 10, 32)
		if offset < 0 || (q.Get("offset") != "" && err != nil) {
			return nil, rejected("页码不正确")
		}
		sql, args = peopleQuery, []any{keyword, dept, q.Get("role"), offset, scope.id, scope.actor}
	case "rules":
		sql, args = rulesQuery, []any{dept, finance.LessonTracks()}
	case "audit":
		cursor, err := strconv.ParseInt(q.Get("cursor"), 10, 64)
		if cursor < 0 || (q.Get("cursor") != "" && err != nil) {
			return nil, rejected("日志位置不正确")
		}
		var dates [2]*time.Time
		for i, key := range []string{"from", "until"} {
			if q.Get(key) == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, q.Get(key))
			if err != nil {
				return nil, rejected("请选择有效的查询时间")
			}
			dates[i] = &t
		}
		if dates[0] != nil && dates[1] != nil && !dates[0].Before(*dates[1]) {
			return nil, rejected("开始日期不得晚于结束日期")
		}
		sql, args = auditQuery, []any{keyword, q.Get("action"), cursor, dates[0], dates[1], scope.id}
	default:
		return nil, core.Fail(http.StatusNotFound, "not_found", "没有此管理视图。")
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
