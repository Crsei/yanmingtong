package acquisition

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
)

const leadShort = 128
const leadLong = 2048

func optionalLeadText(s string, limit int) bool { return s == "" || textOK(s, limit) }

func validatePromotion(p PromotionInput) error {
	if !textOK(p.Platform, leadShort) {
		return invalid("platform")
	}
	if !textOK(p.Account, leadShort) {
		return invalid("account")
	}
	if !textOK(p.URL, leadLong) {
		return invalid("url")
	}
	u, err := url.ParseRequestURI(p.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return invalid("url")
	}
	if !optionalLeadText(p.Notes, leadLong) {
		return invalid("notes")
	}
	return nil
}

func validateReferral(r ReferralInput) error {
	if !textOK(r.WechatName, leadShort) {
		return invalid("wechatName")
	}
	if !optionalLeadText(r.CustomerName, leadShort) {
		return invalid("customerName")
	}
	if r.GroupedAt.IsZero() || r.GroupedAt.Year() < 1 || r.GroupedAt.Year() > 9999 {
		return invalid("groupedAt")
	}
	switch r.Direction {
	case "设计", "理工", "经管":
	default:
		return invalid("direction")
	}
	switch r.Source {
	case "学弟学妹", "图文", "视频":
	default:
		return invalid("source")
	}
	if !textOK(r.Intention, leadShort) {
		return invalid("intention")
	}
	if !validMoney(r.UnitPrice) {
		return invalid("unitPrice")
	}
	if !validCurrency(r.Currency) {
		return invalid("currency")
	}
	if r.PromotionID != "" && !validID(r.PromotionID) {
		return invalid("promotionId")
	}
	return nil
}

func validateLead(l LeadInput) error {
	if !textOK(l.CustomerName, leadShort) {
		return invalid("customerName")
	}
	if !optionalLeadText(l.Nickname, leadShort) {
		return invalid("nickname")
	}
	if !validDate(l.Date) {
		return invalid("date")
	}
	if !textOK(l.Source, leadShort) {
		return invalid("source")
	}
	if !textOK(l.Project, leadShort) {
		return invalid("project")
	}
	if !optionalLeadText(l.Phone, 32) || !optionalLeadText(l.Note, leadLong) || l.ResponsibleID != "" && !validID(l.ResponsibleID) || l.InitialStatus != "" && !validFollowStatus(l.InitialStatus) {
		return invalid("profile")
	}
	if !optionalLeadText(l.SchoolMajor, leadShort) {
		return invalid("schoolMajor")
	}
	if l.TeacherID != "" && !validID(l.TeacherID) {
		return invalid("teacherId")
	}
	if l.QuotedAmount != "" && !validMoney(l.QuotedAmount) {
		return invalid("quotedAmount")
	}
	if !validCurrency(l.Currency) {
		return invalid("currency")
	}
	if l.ReferralID != "" {
		return validateLeadMatch(l.ReferralID, l.MatchReason)
	}
	if l.MatchReason != "" {
		return invalid("matchReason")
	}
	return nil
}

func validateLeadMatch(referralID, reason string) error {
	if !validID(referralID) {
		return invalid("referralId")
	}
	if !textOK(reason, leadLong) {
		return invalid("matchReason")
	}
	return nil
}

func validFollowStatus(s string) bool {
	switch s {
	case "待接待", "一咨", "试听课进行中", "方案沟通第一轮", "方案沟通第二轮", "方案沟通第三轮", "合同修改敲定", "逼单", "暂缓跟进", "放弃签单":
		return true
	}
	return false
}

func validatePlan(p PlanInput) error {
	if p.ExpectedVersion < 1 {
		return invalid("expectedVersion")
	}
	s := p.ServiceProfile
	for _, field := range []struct{ name, value string }{{"level", s.Level}, {"targetSchool", s.TargetSchool}, {"destination", s.Destination}, {"cohort", s.Cohort}, {"classType", s.ClassType}, {"serviceStatus", s.ServiceStatus}} {
		if !optionalLeadText(field.value, leadShort) {
			return invalid(field.name)
		}
	}
	if s.EntryDate != "" && !validDate(s.EntryDate) {
		return invalid("entryDate")
	}
	if s.MajorID != "" && !validID(s.MajorID) {
		return invalid("majorId")
	}
	if s.AdvisorID != "" && !validID(s.AdvisorID) {
		return invalid("advisorId")
	}
	if p.DeliveryItems == nil || len(p.DeliveryItems) > 100 {
		return invalid("deliveryItems")
	}
	seen := map[string]bool{}
	for _, item := range p.DeliveryItems {
		if item.ID != "" {
			id := strings.ToLower(item.ID)
			if !validID(id) || seen[id] {
				return invalid("deliveryItems.id")
			}
			seen[id] = true
		}
		if !optionalLeadText(item.Category, 40) || item.TeacherName != "" {
			return invalid("deliveryItems.category")
		}
		if !textOK(item.Content, leadLong) {
			return invalid("deliveryItems.content")
		}
		if !optionalLeadText(item.Target, leadLong) {
			return invalid("deliveryItems.target")
		}
		if item.Deadline != "" && !validDate(item.Deadline) {
			return invalid("deliveryItems.deadline")
		}
		if !optionalLeadText(item.Status, leadShort) {
			return invalid("deliveryItems.status")
		}
		if !optionalLeadText(item.Notes, leadLong) {
			return invalid("deliveryItems.notes")
		}
	}
	return nil
}

// Check a resource reference under the active grant's department, holding the rows
// through commit so revocation cannot race a new assignment.
func requireLeadStaff(ctx context.Context, tx pgx.Tx, dept, userID, role string) error {
	if userID == "" {
		return nil
	}
	var n int
	err := tx.QueryRow(ctx, `SELECT 1 FROM users u JOIN role_bindings b ON b.user_id=u.id
  WHERE u.id=$1 AND b.department_id=$2 AND b.role=$3 AND u.disabled_at IS NULL
  AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
  ORDER BY b.id LIMIT 1 FOR SHARE OF u,b`, userID, dept, role).Scan(&n)
	return leadScopedError(err)
}

func leadScopedError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound()
	}
	return err
}

func readLeadPage[T any](ctx context.Context, tx pgx.Tx, q PageQuery, query string, scan pgx.RowToFunc[T], id func(T) string, filters ...any) (Page[T], error) {
	cursor, limit, err := pageBounds(q)
	if err != nil {
		return Page[T]{}, err
	}
	args := make([]any, 2, len(filters)+2)
	args[0], args[1] = cursor, limit+1
	rows, err := tx.Query(ctx, query, append(args, filters...)...)
	if err != nil {
		return Page[T]{}, err
	}
	items, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return Page[T]{}, err
	}
	return finishPage(items, limit, id), nil
}

func recordLeadFollow(ctx context.Context, tx pgx.Tx, a core.Actor, leadID, status, note string, version int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO acq_follows(lead_id,actor_id,status,note,version) VALUES($1,$2,$3,$4,$5)`, leadID, a.UserID, status, note, version)
	return err
}
