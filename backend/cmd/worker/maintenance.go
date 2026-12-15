package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"yanmingtong/backend/internal/academic"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/publishing"
)

// Each scanner rereads durable due work. A source or object-store failure cannot
// delay teaching deadlines, River delivery or graceful process shutdown.
func maintain(ctx context.Context, s *domain.Store, objects *files.Service) *sync.WaitGroup {
	var wg sync.WaitGroup
	task := func(name string, every, timeout time.Duration, fn func(context.Context) error) {
		wg.Go(func() {
			tick := time.NewTicker(every)
			defer tick.Stop()
			for ctx.Err() == nil {
				c, cancel := context.WithTimeout(ctx, timeout)
				err := fn(c)
				if err == nil {
					_, err = s.DB.Exec(c, `INSERT INTO worker_heartbeats(service,succeeded_at) VALUES($1,now()) ON CONFLICT (service) DO UPDATE SET succeeded_at=EXCLUDED.succeeded_at`, name)
				}
				cancel()
				if err != nil && ctx.Err() == nil {
					if errors.Is(err, context.DeadlineExceeded) {
						slog.Error("maintenance deadline exceeded", "task", name)
					} else {
						slog.Error("maintenance failed", "task", name, "error_type", fmt.Sprintf("%T", err))
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		})
	}
	task("files", time.Hour, time.Minute, objects.Cleanup)
	task("academic", time.Minute, 45*time.Second, func(c context.Context) error { return academic.ScanDeadlines(c, s, time.Now()) })
	task("publishing", time.Minute, 2*time.Minute, func(c context.Context) error { return publishing.Tick(c, s) })
	return &wg
}
