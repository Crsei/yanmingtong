package finance

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
)

// LessonQuote is a preview, not an entitlement or a submitted claim.
type LessonQuote struct {
	Rate           string `json:"rate,omitempty"`
	Amount         string `json:"amount,omitempty"`
	Currency       string `json:"currency,omitempty"`
	Version        string `json:"version,omitempty"`
	Units          string `json:"units"`
	ManualHours    bool   `json:"manualHours,omitempty"`
	Message        string `json:"message,omitempty"`
	MinutesPerUnit int    `json:"minutesPerUnit,omitempty"`
}

// Manual hours survive repricing. Older teacher snapshots use exact minutes,
// and pre-snapshot or imported facts retain their original unit ceiling.
const lessonPricingSQL = `SELECT l.id,d.department_id,l.student_id,l.teacher_id,p.category,l.occurred_on,
 q.policy_id,q.rate_id,q.rate,q.currency,q.version,q.minutes_per_unit,q.message,b.units,
 CASE WHEN l.teacher_quote IS NULL THEN fin_amount('lesson',b.units,q.rate,p.digits,p.rounding) ELSE q.amount END amount
 FROM edu_recorded_lessons l JOIN edu_delivery_scope d ON d.id=l.delivery_id AND d.student_id=l.student_id
 CROSS JOIN LATERAL fin_price_delivery_lesson(l.delivery_id,d.department_id,l.teacher_id,l.category,l.occurred_on,l.minutes,
 CASE WHEN l.teacher_quote @> '{"manualHours":true}' THEN l.units END,l.entry_category) q
 LEFT JOIN fin_policies p ON p.id=q.policy_id
 CROSS JOIN LATERAL(SELECT CASE WHEN l.teacher_quote IS NULL THEN least(trunc(l.units,8),q.units) ELSE q.units END units)b`

func draftLesson(ctx context.Context, tx pgx.Tx, a core.Actor, in ClaimInput) (string, error) {
	if _, err := tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR SHARE`, a.DepartmentID); err != nil {
		return "", err
	}
	var id string
	err := tx.QueryRow(ctx, `WITH priced AS (
 SELECT q.* FROM (`+lessonPricingSQL+`)q JOIN (`+claimableSQL+`)s ON s.id=q.id AND s.kind='lesson'
 WHERE q.id=$1 AND q.department_id=$2 AND (NOT $3 OR q.teacher_id=$4) AND q.policy_id IS NOT NULL AND q.units>0 AND q.amount>0
 ), inserted AS (
 INSERT INTO fin_claims(department_id,student_id,payee_id,creator_id,creator_binding_id,kind,category,source_id,policy_id,occurred_on,currency,direction,base_units,unit_rate)
 SELECT department_id,student_id,teacher_id,$4,$5,'lesson',category,id,policy_id,occurred_on,currency,'out',units,rate FROM priced RETURNING id
 )
 INSERT INTO fin_lesson_claim_quotes(claim_id,rate_id,version,units,amount)
 SELECT i.id,p.rate_id,p.version,p.units,p.amount FROM inserted i CROSS JOIN priced p RETURNING claim_id`, in.SourceID, a.DepartmentID, a.Role == "teacher", a.UserID, a.BindingID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", policyGate()
	}
	return id, check(err)
}

// QuoteLesson preserves the original minute-based rules for historical records.
// Missing or ambiguous configuration is deliberately a normal, readable result.
func QuoteLesson(ctx context.Context, tx pgx.Tx, departmentID, teacherID, category, occurredOn string, minutes int) (LessonQuote, error) {
	if !lessonCategory(category) || !day(occurredOn) || minutes < 1 {
		return LessonQuote{}, domain.Invalid("lesson")
	}
	return domain.ScanJSON[LessonQuote](tx.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object('rate',rate::text,'amount',amount::text,'currency',currency,'version',version,'units',units::text,'minutesPerUnit',minutes_per_unit,'message',message)) FROM fin_lesson_quote($1::uuid,$2::uuid,$3,$4::date,$5)`, departmentID, teacherID, category, occurredOn, minutes))
}

var lessonHoursPattern = regexp.MustCompile(`^(0\.(0[1-9]|[1-9][0-9]?)|([1-9]|1[0-9]|2[0-3])(\.[0-9]{1,2})?|24(\.0{1,2})?)$`)

// The caller validates clock minutes independently. They never set the billable quantity.
func QuoteLessonHours(ctx context.Context, tx pgx.Tx, departmentID, teacherID, category, occurredOn, hours, course string) (LessonQuote, error) {
	return QuoteDeliveryLesson(ctx, tx, "", departmentID, teacherID, category, occurredOn, hours, course)
}

func QuoteDeliveryLesson(ctx context.Context, tx pgx.Tx, deliveryID, departmentID, teacherID, category, occurredOn, hours, course string) (LessonQuote, error) {
	if !lessonCategory(category) || !day(occurredOn) || !lessonHoursPattern.MatchString(hours) {
		return LessonQuote{}, core.Fail(422, "invalid_input", "实际课时请填写 0.01 至 24 小时，最多保留两位小数。")
	}
	return domain.ScanJSON[LessonQuote](tx.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'manualHours',true,'rate',rate::text,'amount',amount::text,'currency',currency,'version',version,
 'units',units::text,'minutesPerUnit',minutes_per_unit,'message',message))
 FROM fin_price_delivery_lesson(nullif($7,'')::uuid,$1::uuid,$2::uuid,$3,$4::date,NULL,$5::numeric,$6)`, departmentID, teacherID, category, occurredOn, hours, course, deliveryID))
}

type LessonRateInput struct {
	CourseLabel string `json:"courseLabel,omitempty"`
	TeacherID   string `json:"teacherId"`
	PolicyID    string `json:"policyId"`
	Version     string `json:"version"`
	ValidFrom   string `json:"validFrom"`
	ValidUntil  string `json:"validUntil"`
	Rate        string `json:"rate"`
	ApprovalRef string `json:"approvalRef"`
}
type LessonRateReviewInput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}
type LessonRate struct {
	DeliveryID     string `json:"deliveryId,omitempty"`
	DeliveryName   string `json:"deliveryName,omitempty"`
	CourseLabel    string `json:"courseLabel,omitempty"`
	ID             string `json:"id"`
	TeacherID      string `json:"teacherId"`
	TeacherName    string `json:"teacherName"`
	PolicyID       string `json:"policyId"`
	PolicyVersion  string `json:"policyVersion"`
	Category       string `json:"category"`
	Currency       string `json:"currency"`
	MinutesPerUnit int    `json:"minutesPerUnit"`
	Version        string `json:"version"`
	ValidFrom      string `json:"validFrom"`
	ValidUntil     string `json:"validUntil"`
	Rate           string `json:"rate"`
	ApprovalRef    string `json:"approvalRef"`
	CreatorID      string `json:"creatorId"`
	CreatedAt      string `json:"createdAt"`
	State          string `json:"state"`
	CanReview      bool   `json:"canReview"`
	ReviewerID     string `json:"reviewerId,omitempty"`
	ReviewedAt     string `json:"reviewedAt,omitempty"`
	Reason         string `json:"reason,omitempty"`
}
type LessonRates struct {
	Items []LessonRate `json:"items"`
}
type LessonRatePolicy struct {
	ID              string `json:"id"`
	Track           string `json:"track"`
	Category        string `json:"category"`
	Digits          int    `json:"digits"`
	Rounding        string `json:"rounding"`
	AllowPartial    bool   `json:"allowPartial"`
	AllowCrossMonth bool   `json:"allowCrossMonth"`
	Version         string `json:"version"`
	ApprovalRef     string `json:"approvalRef"`
	ValidFrom       string `json:"validFrom"`
	ValidUntil      string `json:"validUntil"`
	Currency        string `json:"currency"`
	Rate            string `json:"rate"`
	MinutesPerUnit  int    `json:"minutesPerUnit"`
}
type LessonRateTeacher struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type LessonRateOptions struct {
	Policies []LessonRatePolicy  `json:"policies"`
	Teachers []LessonRateTeacher `json:"teachers"`
}

const rateJSON = `jsonb_strip_nulls(jsonb_build_object('id',r.id,'deliveryId',r.delivery_id,'deliveryName',(SELECT e.content FROM edu_services e WHERE e.id=r.delivery_id),'courseLabel',r.course_label,'teacherId',r.teacher_id,'teacherName',u.display_name,'policyId',p.id,'policyVersion',p.version,'category',p.category,'currency',p.currency,'minutesPerUnit',p.minutes_per_unit,'version',r.version,'validFrom',r.valid_from,'validUntil',r.valid_until,'rate',r.rate::text,'approvalRef',r.approval_ref,'creatorId',r.creator_id,'createdAt',r.created_at,'state',coalesce(v.decision,'pending'),'canReview',$3::boolean AND v.rate_id IS NULL AND r.creator_id<>$2::uuid AND r.teacher_id<>$2::uuid,'reviewerId',v.reviewer_id,'reviewedAt',v.created_at,'reason',v.reason))`
const rateTables = ` FROM fin_lesson_rates r JOIN fin_policies p ON p.id=r.policy_id JOIN users u ON u.id=r.teacher_id LEFT JOIN fin_lesson_rate_reviews v ON v.rate_id=r.id `

func rateRecord(ctx context.Context, tx pgx.Tx, a core.Actor, id string) (LessonRate, error) {
	return domain.ScanJSON[LessonRate](tx.QueryRow(ctx, `SELECT `+rateJSON+rateTables+` WHERE r.department_id=$1 AND r.id=$4`, a.DepartmentID, a.UserID, a.Role == "finance", id))
}
func RateOptions(ctx context.Context, s *domain.Store, a core.Actor) (LessonRateOptions, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (LessonRateOptions, error) {
		return domain.ScanJSON[LessonRateOptions](tx.QueryRow(ctx, `SELECT jsonb_build_object(
   'teachers',(SELECT coalesce(jsonb_agg(jsonb_build_object('id',u.id,'name',u.display_name) ORDER BY u.display_name,u.id),'[]') FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL WHERE y.department_id=$1 AND y.kind='teacher'),
   'policies',(`+lessonPoliciesSQL+`))`, a.DepartmentID))
	})
}
func ListLessonRates(ctx context.Context, s *domain.Store, a core.Actor, q Filter) (LessonRates, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (LessonRates, error) {
		if err := q.valid(); err != nil {
			return LessonRates{}, err
		}
		return domain.ScanJSON[LessonRates](tx.QueryRow(ctx, `SELECT jsonb_build_object('items',coalesce(jsonb_agg(x.item ORDER BY x.id),'[]')) FROM (SELECT r.id,`+rateJSON+` item`+rateTables+` WHERE r.department_id=$1 AND (nullif($4,'')::uuid IS NULL OR r.id>nullif($4,'')::uuid) ORDER BY r.id LIMIT $5)x`, a.DepartmentID, a.UserID, a.Role == "finance", q.Cursor, q.limit()))
	})
}

var lessonRatePattern = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,8})?$`)

func ProposeLessonRate(ctx context.Context, s *domain.Store, a core.Actor, in LessonRateInput) (LessonRate, error) {
	return domain.Run(ctx, s, a, readers, func(tx pgx.Tx) (LessonRate, error) {
		var z LessonRate
		in.CourseLabel = strings.TrimSpace(in.CourseLabel)
		if in.CourseLabel != "" && (in.CourseLabel == "其他" || LessonPricingCategory(in.CourseLabel) != "other" || !validText(in.CourseLabel, 32) || strings.IndexFunc(in.CourseLabel, unicode.IsControl) >= 0) {
			return z, domain.Invalid("courseLabel")
		}
		if !validText(in.Version, 120) || !validText(in.ApprovalRef, 256) || !day(in.ValidFrom) || !day(in.ValidUntil) || in.ValidFrom >= in.ValidUntil || !lessonRatePattern.MatchString(in.Rate) {
			return z, domain.Invalid("lessonRate")
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO fin_lesson_rates(department_id,teacher_id,policy_id,version,valid_from,valid_until,rate,approval_ref,creator_id,creator_binding_id,course_label)
   SELECT $1,$2,p.id,$4,$5::date,$6::date,$7::numeric,$8,$9,$10,nullif($11,'') FROM fin_effective_policies p WHERE ($11='' OR p.category='other') AND p.id=$3 AND p.department_id=$1 AND p.kind='lesson' AND p.valid_from<=$5::date AND p.valid_until>=$6::date AND EXISTS(SELECT FROM fin_payees y JOIN users u ON u.id=y.user_id AND u.disabled_at IS NULL WHERE y.department_id=$1 AND y.user_id=$2 AND y.kind='teacher') RETURNING id`, a.DepartmentID, in.TeacherID, in.PolicyID, in.Version, in.ValidFrom, in.ValidUntil, in.Rate, in.ApprovalRef, a.UserID, a.BindingID, in.CourseLabel).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return z, policyGate()
		}
		if err != nil {
			return z, check(err)
		}
		if err = domain.Audit(ctx, tx, a, "finance.lesson_rate.propose", "lesson_rate", id, in.ApprovalRef, 1); err != nil {
			return z, err
		}
		return rateRecord(ctx, tx, a, id)
	})
}
func ReviewLessonRate(ctx context.Context, s *domain.Store, a core.Actor, id string, in LessonRateReviewInput) (LessonRate, error) {
	return domain.Run(ctx, s, a, financeRoles, func(tx pgx.Tx) (LessonRate, error) {
		var z LessonRate
		if (in.Decision != "approve" && in.Decision != "reject") || !validText(in.Reason, 2048) {
			return z, domain.Invalid("review")
		}
		// Serialize approvals and source-to-claim snapshots within the department.
		if _, err := tx.Exec(ctx, `SELECT id FROM departments WHERE id=$1 FOR UPDATE`, a.DepartmentID); err != nil {
			return z, err
		}
		var creator, payee string
		err := tx.QueryRow(ctx, `SELECT creator_id,teacher_id FROM fin_lesson_rates WHERE id=$1 AND department_id=$2 FOR UPDATE`, id, a.DepartmentID).Scan(&creator, &payee)
		if err != nil {
			return z, check(err)
		}
		if creator == a.UserID || payee == a.UserID {
			return z, core.Fail(403, "self_review", "须由非提出人、非收款教师的独立财务审核。")
		}
		_, err = tx.Exec(ctx, `INSERT INTO fin_lesson_rate_reviews(rate_id,decision,reviewer_id,reviewer_binding_id,reason) VALUES($1,$2,$3,$4,$5)`, id, in.Decision, a.UserID, a.BindingID, in.Reason)
		if err != nil {
			var p *pgconn.PgError
			if errors.As(err, &p) {
				switch p.Code {
				case "23514":
					return z, domain.Conflict("lesson_rate_stale", "当前派师、收款资格或课时政策已变化，请核对后重新核价。")
				case "23P01":
					return z, domain.Conflict("lesson_rate_overlap", "该教师同类别的有效日期已存在核准单价，不能重叠核准。")
				case "P0001":
					return z, domain.Conflict("lesson_rate_claim_conflict", "此日期区间已有采用其他计价依据的申报；不能通过核价改变已生成金额，请调整生效区间。")
				}
			}
			return z, check(err)
		}
		if err = domain.Audit(ctx, tx, a, "finance.lesson_rate."+in.Decision, "lesson_rate", id, in.Reason, 1); err != nil {
			return z, err
		}
		return rateRecord(ctx, tx, a, id)
	})
}
