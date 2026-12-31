//go:build integration

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/identity"
)

func TestOperatorControls(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("B0_TEST_DATABASE_URL")
	if dsn == "" || dsn != os.Getenv("DATABASE_URL") {
		t.Fatal("use the disposable integration database")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const host = "localhost:8091"
	token, initial, reset := rand.Text(), rand.Text(), rand.Text()
	dept := "OPS" + strings.ToUpper(rand.Text()[:9])
	id := "EMP-" + dept
	h := handler(nil, pool, host, token, "")
	type body = map[string]any
	call := func(action string, data body, status int) []byte {
		t.Helper()
		method := "GET"
		var buf bytes.Buffer
		if data != nil {
			method = "POST"
			if err := json.NewEncoder(&buf).Encode(body{"data": data, "operator": "值班专员"}); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "http://"+host+"/private/admin/"+action, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", "http://"+host)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		for _, secret := range []string{token, initial, reset, "argon2id"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("operator secret in response")
			}
		}
		if w.Code != status {
			t.Fatalf("%s: status %d (want %d): %s", action, w.Code, status, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call("unit", body{"code": dept, "name": "试用部门"}, 204)
	call("unit", body{"code": dept, "name": "变更部门", "oldName": "过时名称"}, 409)
	call("unit", body{"code": "M1", "name": "工业设计", "parent": dept}, 204)
	create := body{"name": "张老师", "identifier": id, "department": dept, "role": "teacher", "major": "M2", "password": initial}
	call("create", create, 409)
	create["major"] = "M1"
	call("create", create, 204)
	var roster []struct {
		ID        string
		Version   int
		Temporary bool
		Bindings  []struct{ ID string }
	}
	if err = json.Unmarshal(call("people?department="+dept+"&q="+id, nil, 200), &roster); err != nil || len(roster) != 1 || !roster[0].Temporary || len(roster[0].Bindings) != 1 {
		t.Fatal("new employee did not receive exactly one temporary grant", err)
	}
	u := roster[0]
	call("grant", body{"id": u.ID, "version": u.Version, "department": dept, "role": "finance", "major": "M1"}, 422)
	binding := u.Bindings[0].ID
	q := body{"id": u.ID, "version": u.Version, "binding": binding, "kind": "paper", "enabled": true}
	call("qualify", q, 204)
	q["enabled"] = false
	call("qualify", q, 409)
	call("payee", body{"id": u.ID, "version": u.Version, "department": dept, "kind": "teacher"}, 204)
	auth := identity.New(pool)
	session, err := auth.Login(ctx, id, initial, binding, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	call("reset", body{"id": u.ID, "version": u.Version, "password": reset}, 204)
	if _, err = auth.Authenticate(ctx, session.Token); err == nil {
		t.Fatal("reset left a usable session")
	}
	call("disable", body{"id": u.ID, "version": u.Version}, 409)
	call("disable", body{"id": u.ID, "version": u.Version + 1}, 204)
	call("enable", body{"id": u.ID, "version": u.Version + 2, "password": "short"}, 422)
	if _, err = auth.Login(ctx, id, reset, binding, "", "127.0.0.1"); err == nil {
		t.Fatal("failed enable left a usable credential")
	}
	call("enable", body{"id": u.ID, "version": u.Version + 2, "password": initial}, 204)
	session, err = auth.Login(ctx, id, initial, binding, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	call("revoke", body{"id": u.ID, "version": u.Version + 4, "binding": binding}, 204)
	if _, err = auth.Authenticate(ctx, session.Token); err == nil {
		t.Fatal("expired binding retained access")
	}
	call("grant", body{"id": u.ID, "version": u.Version + 4, "role": "academic"}, 422)
	call("grant", body{"id": u.ID, "version": u.Version + 4, "department": dept, "role": "academic"}, 204)
	log := call("audit?action=binding.&q="+dept, nil, 200)
	if !bytes.Contains(log, []byte("binding.revoke")) || !bytes.Contains(log, []byte("值班专员")) || !bytes.Contains(log, []byte(binding)) {
		t.Fatal("missing attributed revocation")
	}
	if !bytes.Contains(call("units", nil, 200), []byte(dept)) {
		t.Fatal("department missing")
	}

	academic := body{"版本号": "1", "批准时间": "2024-01-02 10:30", "部门时区": "Asia/Shanghai", "每周首日": "周一", "到期当日算逾期": "否", "临期自然日": "3", "进行中状态集": "open；pending", "已完成状态集": "open", "应跟进范围": "全部学生", "零样本显示": "显示为空"}
	policy := body{"department": dept, "sheet": "统计规则", "fields": academic}
	call("policy", policy, 422)
	academic["已完成状态集"] = "done"
	call("policy", policy, 204)
	call("policy", policy, 409)
	finance := body{"版本编号": "S01", "费用类型": "课时费", "业务类别": "作品集", "课时方向": "设计", "标准分钟": "60", "每课时单价": "125.708", "生效日": "2026-01-01", "失效日": "2027-01-01", "币种": "CNY", "小数位": "2", "舍入": "四舍五入", "允许跨月": "是", "允许部分付款": "否"}
	policy["sheet"], policy["fields"] = "费用标准", finance
	call("policy", policy, 422)
	finance["审批依据"] = "课时标准批准单 S01"
	call("policy", policy, 204)
	finance["版本编号"] = "S02"
	call("policy", policy, 422)
	commission := body{"department": dept, "origin": "sales", "currency": "CNY", "version": "CM01", "effectiveFrom": "2026-01-01", "precision": 2, "rounding": "down", "lines": []body{{"key": "sales", "category": "sales", "group": "personnel", "payee": "seller", "basis": "contract_amount", "rate": "0.015"}}}
	call("commission", commission, 204)
	call("commission", commission, 409)
	rules := call("rules?department="+dept, nil, 200)
	if !bytes.Contains(rules, []byte("125.708")) || !bytes.Contains(rules, []byte("课时标准批准单 S01")) || bytes.Contains(rules, []byte("S02")) || !bytes.Contains(rules, []byte("CM01")) || !bytes.Contains(rules, []byte("pending")) {
		t.Fatal("incorrect approved rule history")
	}
	var desk []struct {
		Fees    []struct{ ID string }
		Finance []struct{ ID, Kind, Category, Rate string }
	}
	if err := json.Unmarshal(rules, &desk); err != nil || len(desk) != 1 || len(desk[0].Fees) != 1 || len(desk[0].Finance) != 2 {
		t.Fatal("missing linked signing fee standard", err)
	}
	var original string
	for _, row := range desk[0].Finance {
		if row.Kind == "lesson" {
			original = row.ID
		} else if row.Kind != "frontend" || row.Category != "sales" {
			t.Fatal("incorrect linked category")
		}
	}
	commission["replacesId"] = desk[0].Fees[0].ID
	commission["noCommission"] = true
	delete(commission, "version")
	call("commission", commission, 422)
	commission["lines"] = []any{}
	call("commission", commission, 204)
	call("commission", commission, 409)
	delete(finance, "版本编号")
	finance["生效日"] = "2026-07-01"
	finance["每课时单价"] = "180"
	policy["replacesId"] = original
	call("policy", policy, 204)
	call("policy", policy, 422)
	rows := []body{{"track": "设计", "category": "paper", "minutes": "60", "rate": "200"}, {"track": "文科", "category": "paper", "minutes": "60", "rate": "0"}}
	delete(policy, "replacesId")
	policy["lessons"] = rows
	call("policy", policy, 422)
	rows[1]["rate"] = "180"
	call("policy", policy, 204)
	var good bool
	err = pool.QueryRow(ctx, `SELECT count(*)=5 AND count(*) FILTER(WHERE kind='frontend')=1
		AND count(*) FILTER(WHERE category='portfolio' AND rate=125.708 AND valid_until=date '2026-07-01')=1
		AND count(*) FILTER(WHERE category='portfolio' AND rate=180 AND valid_from=date '2026-07-01')=1
		FROM fin_effective_policies WHERE department_id=(SELECT id FROM departments WHERE code=$1)`, dept).Scan(&good)
	if err != nil || !good {
		t.Fatal("batch rollback or effective dates incorrect", err)
	}
	// A replacement must be visible to real lesson quotes only on and
	// after its cutover date, even when the old record is still in history.
	err = pool.QueryRow(ctx, `SELECT a.rate=125.708 AND b.rate=180 AND a.policy_id<>b.policy_id
		FROM departments d
		CROSS JOIN LATERAL fin_price_lesson(d.id,$2,'portfolio','2026-06-30',60,NULL,NULL) a
		CROSS JOIN LATERAL fin_price_lesson(d.id,$2,'portfolio','2026-07-01',60,NULL,NULL) b
		WHERE d.code=$1`, dept, u.ID).Scan(&good)
	if err != nil || !good {
		t.Fatal("lesson quotes did not switch at the publication boundary", err)
	}
}
