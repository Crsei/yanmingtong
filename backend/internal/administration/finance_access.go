package administration

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// Keep this projection separate from the shared local operator directory.
func financeAccessRows(ctx context.Context, tx pgx.Tx, q url.Values) ([]json.RawMessage, error) {
	binding := q.Get("q")
	if !registrationID(binding) {
		return nil, rejected("请选择有效财务岗位。")
	}
	rows, err := tx.Query(ctx, `SELECT json_build_object('code',d.code,'name',d.name,
 'enabled',coalesce(g.enabled,false),'revision',coalesce(g.revision,0))
 FROM fin_read_bindings b JOIN departments d ON d.id<>b.department_id
 LEFT JOIN fin_read_access g ON g.binding_id=b.id AND g.department_id=d.id
 WHERE b.id=$1 ORDER BY g.enabled IS TRUE DESC,d.code`, binding)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

type financeAccessInput struct {
	bindingInput
	Department string
	Enabled    *bool
	Revision   int64
}

func (s *Service) financeAccess(ctx context.Context, tx pgx.Tx, in financeAccessInput, reason string) error {
	if in.Enabled == nil || !unitCode.MatchString(in.Department) || !registrationID(in.Binding) {
		return rejected("请选择财务岗位、业务部门和授权操作。")
	}
	if err := in.lock(ctx, tx, "financeAccess"); err != nil {
		return err
	}
	var department, home string
	var revision int64
	var previous bool
	err := tx.QueryRow(ctx, `SELECT d.id::text,h.code,coalesce(g.revision,0),coalesce(g.enabled,false)
 FROM fin_read_bindings b JOIN departments h ON h.id=b.department_id
 JOIN departments d ON d.code=$3 AND d.id<>b.department_id
 LEFT JOIN fin_read_access g ON g.binding_id=b.id AND g.department_id=d.id
 WHERE b.id=$1 AND b.user_id=$2 FOR UPDATE OF b`, in.Binding, in.ID, in.Department).Scan(&department, &home, &revision, &previous)
	if err != nil {
		return err
	}
	if revision != in.Revision || previous == *in.Enabled {
		return stale()
	}
	err = tx.QueryRow(ctx, `INSERT INTO fin_read_access(binding_id,department_id,enabled,revision) VALUES($1,$2,$3,1)
 ON CONFLICT(binding_id,department_id) DO UPDATE SET enabled=excluded.enabled,revision=fin_read_access.revision+1
 RETURNING revision`, in.Binding, department, *in.Enabled).Scan(&revision)
	if err != nil {
		return err
	}
	if err = summarize(ctx, tx, in.name+" · "+home+" 财务 · 只读部门 "+in.Department); err != nil {
		return err
	}
	action := "finance.read_access.revoke"
	if *in.Enabled {
		action = "finance.read_access.grant"
	}
	return core.Audit(ctx, tx, core.Actor{}, action, "finance_binding", in.Binding, in.Department+": "+reason, revision)
}
