package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
)

type feeRule struct {
	Key      string `json:"key"`
	Category string `json:"category"`
	Group    string `json:"group"`
	Payee    string `json:"payee"`
	PayeeID  string `json:"payeeId,omitempty"`
	Basis    string `json:"basis"`
	Rate     string `json:"rate,omitempty"`
	Amount   string `json:"amount,omitempty"`
}

type feePolicy struct {
	DepartmentID   string    `json:"departmentId"`
	Origin         string    `json:"origin"`
	Currency       string    `json:"currency"`
	Version        string    `json:"version"`
	ApprovalRef    string    `json:"approvalRef"`
	EffectiveFrom  string    `json:"effectiveFrom"`
	EffectiveUntil string    `json:"effectiveUntil,omitempty"`
	Precision      *int      `json:"precision"`
	Rounding       string    `json:"rounding"`
	NoCommission   bool      `json:"noCommission,omitempty"`
	ReplacesID     string    `json:"replacesId,omitempty"`
	Lines          []feeRule `json:"lines"`
}

var feeLineKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var feeFraction = regexp.MustCompile(`^(0\.[0-9]{1,8}|1(\.0{1,8})?)$`)

// Walk the JSON once before typed decoding. Go's decoder normally accepts
// repeated keys (including case aliases), silently replacing an approved value.
func uniqueFeeKeys(d *json.Decoder) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			k := strings.ToLower(key.(string))
			if seen[k] {
				return invalid("policy")
			}
			seen[k] = true
			if err := uniqueFeeKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if err := uniqueFeeKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}

func readFeePolicy(r io.Reader) (feePolicy, error) {
	const maxBytes = 64 << 10
	var p feePolicy
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return p, err
	}
	if len(b) > maxBytes || !utf8.Valid(b) {
		return p, invalid("policy")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := uniqueFeeKeys(d); err != nil {
		return p, invalid("policy")
	}
	if _, err := d.Token(); err != io.EOF {
		return p, invalid("policy")
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return p, invalid("policy")
	}
	return p, p.validate()
}

func (p feePolicy) validate() error {
	switch {
	case !validID(p.DepartmentID):
		return invalid("departmentId")
	case p.Origin != "sales" && p.Origin != "blogger":
		return invalid("origin")
	case !validCurrency(p.Currency):
		return invalid("currency")
	case !textOK(p.Version, 96):
		return invalid("version")
	case !textOK(p.ApprovalRef, 256):
		return invalid("approvalRef")
	case !validDate(p.EffectiveFrom):
		return invalid("effectiveFrom")
	case p.EffectiveUntil != "" && (!validDate(p.EffectiveUntil) || p.EffectiveUntil <= p.EffectiveFrom):
		return invalid("effectiveUntil")
	case p.Precision == nil || *p.Precision < 0 || *p.Precision > 4:
		return invalid("precision")
	case p.Rounding != "half_up" && p.Rounding != "down":
		return invalid("rounding")
	case p.ReplacesID != "" && !validID(p.ReplacesID):
		return invalid("replacesId")
	case (len(p.Lines) == 0) != p.NoCommission || len(p.Lines) > 64:
		return invalid("lines")
	}
	keys := make(map[string]bool, len(p.Lines))
	for _, l := range p.Lines {
		if !feeLineKey.MatchString(l.Key) || keys[l.Key] {
			return invalid("lines.key")
		}
		keys[l.Key] = true
		switch l.Category {
		case "intermediary", "blogger", "consulting", "channel", "sales", "operations":
		default:
			return invalid("lines.category")
		}
		switch l.Group {
		case "personnel", "blogger", "consulting", "operations":
		default:
			return invalid("lines.group")
		}
		switch l.Payee {
		case "seller", "blogger":
			if l.PayeeID != "" || (l.Payee == "blogger" && p.Origin != "blogger") {
				return invalid("lines.payee")
			}
		case "explicit":
			if !validID(l.PayeeID) {
				return invalid("lines.payeeId")
			}
		default:
			return invalid("lines.payee")
		}
		switch l.Basis {
		case "fixed_amount":
			if !validMoney(l.Amount) || strings.Trim(l.Amount, "0.") == "" || l.Rate != "" {
				return invalid("lines.amount")
			}
		case "contract_amount", "referral_unit_price":
			if l.Basis == "referral_unit_price" && p.Origin != "blogger" {
				return invalid("lines.basis")
			}
			if l.Amount != "" || !feeFraction.MatchString(l.Rate) || strings.Trim(l.Rate, "0.") == "" {
				return invalid("lines.rate")
			}
		default:
			return invalid("lines.basis")
		}
	}
	return nil
}

// The command line, import and authenticated management desks share validation.
func PublishFeePolicy(ctx context.Context, pool *pgxpool.Pool, input io.Reader) (string, error) {
	p, err := readFeePolicy(input)
	if err != nil {
		return "", err
	}
	tx, err := core.BeginTx(ctx, pool)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if p.NoCommission {
		p.Lines = []feeRule{}
	}
	if p.ReplacesID != "" {
		var prior string
		err = tx.QueryRow(ctx, `SELECT id::text FROM acq_fee_policies
			WHERE department_id=$1 AND origin=$2 AND currency=$3 AND effective_from=$4::date
			AND id=$5 FOR UPDATE`, p.DepartmentID, p.Origin, p.Currency, p.EffectiveFrom, p.ReplacesID).Scan(&prior)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", conflict("fee_policy_conflict", "原签约规则已变化，请刷新后核对来源、币种和生效日")
		}
		if err != nil {
			return "", err
		}
	}
	for _, l := range p.Lines {
		if l.Payee != "explicit" {
			continue
		}
		var ok int
		err := tx.QueryRow(ctx, `SELECT 1 FROM role_bindings b JOIN users u ON u.id=b.user_id
			WHERE b.department_id=$1 AND b.user_id=$2 AND u.disabled_at IS NULL
			AND b.valid_from<=statement_timestamp() AND (b.valid_until IS NULL OR b.valid_until>statement_timestamp())
			ORDER BY b.id LIMIT 1 FOR SHARE OF u,b`, p.DepartmentID, l.PayeeID).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", invalid("lines.payeeId")
		}
		if err != nil {
			return "", err
		}
	}
	lines, err := json.Marshal(p.Lines)
	if err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO acq_fee_policies(department_id,origin,currency,version,approval_ref,effective_from,effective_until,precision_digits,rounding,lines,no_commission,replaces_id)
		VALUES($1,$2,$3,$4,$5,$6::text::date,NULLIF($7::text,'')::date,$8,$9,$10::jsonb,$11,NULLIF($12,'')::uuid) RETURNING id::text`,
		p.DepartmentID, p.Origin, p.Currency, p.Version, p.ApprovalRef, p.EffectiveFrom, p.EffectiveUntil, *p.Precision, p.Rounding, lines, p.NoCommission, p.ReplacesID).Scan(&id)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			switch pg.Code {
			case "23505":
				return "", conflict("fee_policy_conflict", "规则版本或生效日已发布")
			case "23503":
				return "", invalid("departmentId")
			}
		}
		return "", err
	}
	if err := core.Audit(ctx, tx, core.Actor{}, "fee_policy.publish", "fee_policy", id, p.ApprovalRef, 1); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}
