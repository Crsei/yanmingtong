package batch

import (
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/publishing"
)

func (r *run) content() error {
	// Register stable IDs before resolving opportunities. Never collect, review,
	// publish, activate an offer or grant an entitlement from this workbook.
	if err := r.each("授权来源", r.contentSource); err != nil {
		return err
	}
	if err := r.archive("发布资料", r.contentPublication); err != nil {
		return err
	}
	if err := r.contentQuotes(); err != nil {
		return err
	}
	if err := r.each("内部资料", r.contentLibrary); err != nil {
		return err
	}
	if err := r.contentAudience(); err != nil {
		return err
	}
	if err := r.archive("个人材料", r.contentPersonal); err != nil {
		return err
	}
	return r.contentAdmissions()
}

var contentKinds = map[string]string{"夏令营": "summer_camp", "预推免": "pre_admission", "讲座": "lecture", "资料": "material"}

func (r *run) contentSource(x *row) (string, error) {
	raw := x.get("规范网址")
	if !publishing.ValidSourceDocument(raw) {
		return "", x.fail("规范网址", "请提供获准的具体 HTTPS 文档规范网址，不得填写首页、搜索页或带凭证的网址")
	}
	kind := contentKinds[x.get("栏目")]
	// A resource already published by editorial can be linked, never modified.
	// Do not map a second external key to a previously imported resource.
	var id string
	var same bool
	err := r.tx.QueryRow(r.ctx, `SELECT p.id::text, s.department_id=$2 AND p.kind=$3 AND NOT EXISTS (
 SELECT FROM batch_rows WHERE department_id=$2 AND sheet='授权来源' AND target_id=p.id::text)
 FROM pub_sources s JOIN pub_resources p ON p.id=s.resource_id WHERE s.canonical_url=$1 FOR SHARE OF s,p`, raw, r.dept, kind).Scan(&id, &same)
	if err == nil {
		if !same {
			return "", x.fail("规范网址", "已有来源的部门、栏目或资讯编号不符")
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	period, _ := strconv.Atoi(x.get("采集间隔秒"))
	prior, _ := strconv.Atoi(x.get("提前提醒秒"))
	err = r.tx.QueryRow(r.ctx, `WITH resource AS (INSERT INTO pub_resources(kind) VALUES($1) RETURNING id)
 INSERT INTO pub_sources(resource_id,department_id,canonical_url,approval_ref,period_seconds,reminder_seconds,enabled)
 SELECT id,$2,$3,$4,$5,$6,false FROM resource RETURNING resource_id::text`, kind, r.dept, raw, x.get("审批依据"), period, prior).Scan(&id)
	return id, err
}

func (r *run) contentPublication(x *row) error {
	if _, err := r.actor(x.get("审核身份号"), "editor"); err != nil {
		return err
	}
	source, err := r.source("授权来源", x.get("资讯编号"))
	if err != nil {
		return err
	}
	kind := source.get("栏目")
	if kind != "资料" && x.get("截止或开始时间") == "" {
		return x.fail("截止或开始时间", "招生资讯须填截止时间，讲座须填开始时间")
	}
	if kind != "资料" && kind != "讲座" && x.get("公开范围") == "公开全文" {
		return x.fail("公开范围", "招生资讯不能公开全文")
	}
	return nil
}

// The first column identifies a row, not a quote version or a scope member.
// Check both natural keys against the same department's earlier submissions.
func (r *run) contentPairs(sheet, left, right string, check func(*row) error) error {
	if len(r.rows[sheet]) == 0 {
		return nil
	}
	type pair struct{ left, right string }
	seen := make(map[pair]bool)
	rows, err := r.tx.Query(r.ctx, `SELECT data->>$3::text, data->>$4::text FROM batch_rows WHERE department_id=$1 AND sheet=$2`, r.dept, sheet, left, right)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.left, &p.right); err != nil {
			return err
		}
		seen[p] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return r.archive(sheet, func(x *row) error {
		p := pair{x.get(left), x.get(right)}
		if seen[p] {
			return x.fail(right, left+"与"+right+"的组合重复")
		}
		seen[p] = true
		return check(x)
	})
}

func (r *run) contentQuotes() error {
	if err := r.contentPairs("商品报价", "商品编码", "版本", func(x *row) error {
		if x.yes("计划开售") && (x.get("退款规则") == "其他待评估" || !strings.EqualFold(x.get("支付渠道"), "Stripe")) {
			return x.fail("计划开售", "当前仅支持 Stripe 及任意正额退款撤销整单权益，其他方案请先评估")
		}
		return nil
	}); err != nil {
		return err
	}
	return r.contentPairs("报价范围", "报价编号", "资讯编号", func(x *row) error {
		if _, err := r.source("商品报价", x.get("报价编号")); err != nil {
			return err
		}
		id, err := r.contentResource(x.get("资讯编号"))
		if err != nil {
			return err
		}
		var live bool
		if err := r.tx.QueryRow(r.ctx, `SELECT EXISTS(SELECT FROM pub_live WHERE id=$1)`, id).Scan(&live); err != nil {
			return err
		}
		if !live {
			return x.fail("资讯编号", "报价范围只能引用已经审核且当前在发布的资源")
		}
		return nil
	})
}

// Lock the stable resource before a fresh publication check, as the student
// application command does. Withdrawal and publication take the same lock.
func (r *run) contentResource(key string) (string, error) {
	id, err := r.id("授权来源", key)
	if err != nil {
		return "", err
	}
	err = r.tx.QueryRow(r.ctx, `SELECT p.id::text FROM pub_resources p JOIN pub_sources s ON s.resource_id=p.id
 WHERE p.id=$1 AND s.department_id=$2 FOR SHARE OF p,s`, id, r.dept).Scan(&id)
	return id, err
}
