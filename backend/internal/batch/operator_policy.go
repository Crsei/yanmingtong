package batch

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// PublishPolicy uses the same field definitions, date/amount checks and
// publication commands as the signed-off spreadsheets. A manual publication
// is not an import: it has no external row key and creates no batch evidence.
func PublishPolicy(ctx context.Context, tx pgx.Tx, dept, sheet, approval string, fields map[string]string) error {
	invalid := func(msg string) error { return core.Fail(422, "invalid_policy", msg) }
	if fields == nil || (sheet != "统计规则" && sheet != "费用标准") {
		return invalid("请选择统计规则或费用标准并填写完整字段")
	}
	zone := time.UTC
	if sheet == "统计规则" {
		loc, err := time.LoadLocation(fields["部门时区"])
		if err != nil || loc == time.Local || fields["部门时区"] == "" {
			return invalid("请填写有效部门时区，如 Asia/Shanghai")
		}
		zone = loc
	}
	spec := templates.Sheets[slices.IndexFunc(templates.Sheets, func(s sheetSpec) bool { return s.Name == sheet })]
	reader := &workbookReader{batchReader: &batchReader{seen: make(map[uniqueCell]Issue)}, book: spec.Book, zone: zone,
		meta: map[string]string{"时区": zone.String(), "数据截至": time.Now().In(zone).Format(workbookMinute)}}
	cells := make([]xlsxCell, len(spec.fields))
	for i, col := range spec.fields {
		value := fields[col.name]
		delete(fields, col.name)
		switch {
		case i == 0: // Only spreadsheet imports need an external row identifier.
			value = dept
		case col.name == "审批依据":
			value = approval
		}
		cells[i] = xlsxCell{kind: "inlineStr", value: value}
	}
	if len(fields) > 0 {
		return invalid("含有不适用于该类规则的字段")
	}
	if err := reader.data(spec, 1, cells); err != nil {
		return err
	}
	if len(reader.Issues) != 0 {
		i := reader.Issues[0]
		return invalid(i.Field + "：" + i.Message)
	}
	r := run{ctx: ctx, tx: tx, dept: dept}
	x := reader.Rows[0]
	var err error
	if sheet == "统计规则" {
		// Lock before looking at the latest version, as in edu_publish_policy.
		if _, err = tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR UPDATE`, dept); err != nil {
			return err
		}
		var version int64
		if err = tx.QueryRow(ctx, `SELECT coalesce(max(version),0) FROM edu_policies WHERE department_id=$1`, dept).Scan(&version); err != nil {
			return err
		}
		next, _ := strconv.ParseInt(x.get("版本号"), 10, 64)
		if next != version+1 {
			return core.Fail(409, "stale_policy", "规则版本已变化，刷新后按下一版本重新核对")
		}
		_, err = r.orgPolicy(x)
	} else {
		if _, err = tx.Exec(ctx, `LOCK TABLE fin_policies IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		_, err = r.financePolicy(x)
	}
	var detail *rowError
	if errors.As(err, &detail) {
		return invalid(detail.issue.Field + "：" + detail.issue.Message)
	}
	return err
}
