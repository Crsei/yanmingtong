package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

const (
	principalCapacity = 8
	addressCapacity   = 60
)

func addressKey(remote string) string {
	a, err := netip.ParseAddr(remote)
	if err != nil {
		ap, err := netip.ParseAddrPort(remote)
		if err != nil {
			return "unknown"
		}
		a = ap.Addr()
	}
	a = a.Unmap().WithZone("")
	if a.Is6() {
		return netip.PrefixFrom(a, 64).Masked().String()
	}
	return a.String()
}

func bucket(scope, key string) []byte {
	digest := sha256.Sum256([]byte(scope + "\x00" + key))
	return digest[:]
}

type attempt struct {
	credentials  idstore.LookupCredentialsRow
	employeeName string
	address      idstore.RefundAttemptParams
	principal    idstore.RefundAttemptParams
}

func (a attempt) refund(ctx context.Context, q *idstore.Queries) error {
	if err := q.RefundAttempt(ctx, a.address); err != nil {
		return err
	}
	return q.RefundAttempt(ctx, a.principal)
}

// Charge before doing expensive work, including for a nonexistent identifier.
// Independent DB windows survive process restarts; an alias of a real account
// uses the same principal budget. Success refunds the matching window only.
// A password change is charged to the authenticated user, not to a supplied alias.
func (s *Service) reserve(ctx context.Context, raw, remote, userID string) (attempt, error) {
	var a attempt
	if s.attempts.Add(1)%4 == 1 {
		// Autocommit bounded sweeps: never hold cleanup locks during login.
		if err := s.q.PruneLimits(ctx); err != nil {
			return a, err
		}
		if err := s.q.PruneSessions(ctx); err != nil {
			return a, err
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return a, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	a.address.Bucket = bucket("address", addressKey(remote))
	a.address.ExpiresAt, err = q.ReserveAttempt(ctx, idstore.ReserveAttemptParams{Bucket: a.address.Bucket, Capacity: addressCapacity})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, throttled()
	}
	if err != nil {
		return a, err
	}
	id, valid := normalize(raw)
	if userID != "" {
		a.credentials.UserID = userID
		a.credentials.PasswordHash, err = q.AccountPassword(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return a, unauthenticated()
		}
		if err != nil {
			return a, err
		}
	} else if valid {
		a.credentials, err = q.LookupCredentials(ctx, idstore.LookupCredentialsParams{Namespace: id.kind, Normalized: id.value})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return a, err
		}
	}
	// Registered identifiers always win. Never try a second person's password.
	if userID == "" && a.credentials.UserID == "" {
		uid, lookupErr := EmployeeByName(ctx, tx, raw)
		if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
			return a, lookupErr
		}
		if uid != "" {
			hash, lookupErr := q.AccountPassword(ctx, uid)
			if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
				return a, lookupErr
			}
			if lookupErr == nil {
				a.employeeName = raw
				a.credentials = idstore.LookupCredentialsRow{UserID: uid, PasswordHash: hash}
			}
		}
	}
	switch {
	case a.credentials.UserID != "":
		a.principal.Bucket = bucket("account", a.credentials.UserID)
	case valid:
		a.principal.Bucket = bucket(id.kind, id.value)
	default:
		a.principal.Bucket = bucket("invalid", strings.TrimSpace(raw))
	}
	a.principal.ExpiresAt, err = q.ReserveAttempt(ctx, idstore.ReserveAttemptParams{Bucket: a.principal.Bucket, Capacity: principalCapacity})
	limited := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !limited {
		return a, err
	}
	if err = tx.Commit(ctx); err != nil {
		return a, err
	}
	if limited {
		return a, throttled()
	}
	return a, nil
}

func throttled() error {
	return core.Fail(429, "rate_limited", "密码验证尝试过多，请稍后重试")
}
