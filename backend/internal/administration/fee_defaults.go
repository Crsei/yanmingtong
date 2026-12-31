package administration

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

// A batch shares the department, approval and settlement terms. Rows cannot
// override the operator's scope or submit a different kind of expenditure.
type lessonStandard struct {
	Track, Category, Rate, Minutes, ReplacesID string
}

func (s *Service) lessonBatch(ctx context.Context, tx pgx.Tx, in ruleInput, reason string) error {
	if in.Sheet != "费用标准" || in.Fields["费用类型"] != "课时费" || len(in.Lessons) == 0 || len(in.Lessons) > 200 || in.ReplacesID != "" {
		return rejected("请一次选择 1 至 200 条课时费标准")
	}
	seen := make(map[[2]string]bool)
	for i, lesson := range in.Lessons {
		key := [2]string{lesson.Track, lesson.Category}
		if seen[key] {
			return rejected(fmt.Sprintf("第 %d 行与前面的课时方向和类别重复", i+1))
		}
		seen[key] = true
		row := ruleInput{Department: in.Department, Sheet: in.Sheet, Fields: maps.Clone(in.Fields), ReplacesID: lesson.ReplacesID}
		row.Fields["课时方向"], row.Fields["业务类别"] = lesson.Track, lesson.Category
		row.Fields["每课时单价"], row.Fields["标准分钟"] = lesson.Rate, lesson.Minutes
		if err := s.policy(ctx, tx, row, reason); err != nil {
			var p *core.Problem
			if errors.As(err, &p) {
				return core.Fail(p.Status, p.Code, fmt.Sprintf("第 %d 行（%s）%s", i+1, lesson.Track, p.Message))
			}
			return err
		}
	}
	return nil
}

// Use the same transaction as the commission publication. Never overwrite
// finance's existing settlement terms, including scheduled future periods.
func syncCommissionStandards(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, `LOCK TABLE fin_policies IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH categories AS (
		SELECT DISTINCT p.department_id, l->>'category' category, p.currency, p.precision_digits, p.rounding,
			daterange(p.effective_from,coalesce(p.effective_until,date '9999-12-31'),'[)') period
		FROM acq_fee_policies p CROSS JOIN LATERAL jsonb_array_elements(p.lines) l WHERE p.id=$1
	), gaps AS (
		SELECT c.*,unnest(datemultirange(c.period)-coalesce((
			SELECT range_agg(daterange(f.valid_from,f.valid_until,'[)'))
			FROM fin_effective_policies f WHERE f.department_id=c.department_id AND f.kind='frontend'
			AND f.currency=c.currency AND f.category=c.category
		),'{}'::datemultirange)) gap FROM categories c
	)
	INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,
		currency,digits,rounding,allow_partial,allow_cross_month)
	SELECT department_id,'frontend',category,'','QY-'||to_char(lower(gap),'YYYYMMDD')||'-'||left($1::uuid::text,8),
		'签约计费同步 '||$1::uuid::text,lower(gap),upper(gap),currency,precision_digits,rounding,true,true FROM gaps`, id)
	return err
}
