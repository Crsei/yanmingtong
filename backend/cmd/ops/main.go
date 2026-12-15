// Command ops exposes aggregate health and business-key replay only to the database operator.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/inbox"
)

func main() { bootstrap.Main("ops", run) }
func run(ctx context.Context) error {
	if len(os.Args) < 2 {
		return errors.New("usage: ops check | retry-notification --event KEY --recipient UUID [--binding UUID] --reason TICKET")
	}
	pool, e := bootstrap.Database(ctx)
	if e != nil {
		return e
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	switch os.Args[1] {
	case "check":
		if len(os.Args) != 2 {
			return errors.New("usage: ops check")
		}
		var v struct {
			Healthy                                                                         bool `json:"healthy"`
			MissingOrStaleWorkers                                                           int  `json:"missingOrStaleWorkers"`
			Ready, Discarded, OldestReadySeconds, PendingReviews, ReconciliationDifferences int64
		}
		e = pool.QueryRow(ctx, `WITH expected(service,max_age) AS (VALUES('academic',interval '5 minutes'),('publishing',interval '5 minutes'),('files',interval '75 minutes')) SELECT (SELECT count(*) FROM expected e LEFT JOIN worker_heartbeats h USING(service) WHERE h.succeeded_at IS NULL OR now()-h.succeeded_at>e.max_age),count(*) FILTER(WHERE state IN ('available','retryable','scheduled') AND scheduled_at<=now()),count(*) FILTER(WHERE state='discarded'),coalesce(floor(extract(epoch FROM now()-min(scheduled_at) FILTER(WHERE state IN ('available','retryable','scheduled') AND scheduled_at<=now())))::bigint,0),(SELECT pending_reviews FROM fin_reconciliation_health),(SELECT reconciliation_differences FROM fin_reconciliation_health) FROM river_job WHERE queue='inbox'`).Scan(&v.MissingOrStaleWorkers, &v.Ready, &v.Discarded, &v.OldestReadySeconds, &v.PendingReviews, &v.ReconciliationDifferences)
		if e != nil {
			return e
		}
		v.Healthy = v.MissingOrStaleWorkers == 0 && v.Discarded == 0 && v.OldestReadySeconds < 300 && v.ReconciliationDifferences == 0
		if e = json.NewEncoder(os.Stdout).Encode(v); e != nil {
			return e
		}
		if !v.Healthy {
			return errors.New("worker, notification backlog or reconciliation requires attention")
		}
		return nil
	case "retry-notification":
		f := flag.NewFlagSet("retry-notification", flag.ContinueOnError)
		event := f.String("event", "", "original event key")
		recipient := f.String("recipient", "", "original recipient UUID")
		binding := f.String("binding", "", "original binding UUID (omit for legacy events)")
		reason := f.String("reason", "", "change reason or ticket reference")
		if e = f.Parse(os.Args[2:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return errors.New("unexpected replay arguments")
		}
		s, e := inbox.New(pool)
		if e != nil {
			return e
		}
		id, e := s.RetryEvent(ctx, *event, *recipient, *binding, *reason)
		if e == nil {
			fmt.Fprintln(os.Stdout, id)
		}
		return e
	default:
		return errors.New("unknown ops command")
	}
}
