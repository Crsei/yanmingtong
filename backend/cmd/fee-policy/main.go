// Command fee-policy publishes an approved, immutable split into PostgreSQL.
// Restrict its DATABASE_URL to authorized operators; this is not an API route.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/core"
)

const usage = `fee-policy publish < approved-policy.json

Use a restricted operator DATABASE_URL. Publish only after business approval.
Required JSON fields: departmentId (UUID), origin (sales|blogger), currency,
version, approvalRef, effectiveFrom (inclusive YYYY-MM-DD), precision (0..4),
rounding (half_up|down), and lines (1..64). Optional effectiveUntil is exclusive.
For the contract's civil signing date the latest effectiveFrom wins; expiration
never revives a superseded rule. A version and start date cannot be reused
within the same department, origin and currency. Past source lines never change.

Each line supplies a unique key, category (intermediary|blogger|consulting|
channel|sales|operations), group (personnel|blogger|consulting|operations),
payee (seller|blogger|explicit), basis (contract_amount), and rate (positive
decimal fraction no greater than one, quoted, at most 8 fractional digits).
Explicit payees require payeeId (active department user UUID). Blogger payees
require blogger origin. Currency uses three uppercase ASCII letters. Each line
is rounded exactly once after multiplying the original amount by its rate.
No rule, group, payee, price or precision is inferred. Success emits {"id":...}.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		fmt.Println(usage)
		return nil
	}
	if len(args) != 1 || args[0] != "publish" {
		return errors.New(usage)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return errors.New("supply approved JSON via a pipe or protected file")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("cannot open database configuration")
	}
	defer pool.Close()
	id, err := acquisition.PublishFeePolicy(ctx, pool, os.Stdin)
	if err != nil {
		var p *core.Problem
		if errors.As(err, &p) {
			return p
		}
		return errors.New("fee policy publication failed; check operator connection, migrations and privileges")
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		ID string `json:"id"`
	}{id})
}
