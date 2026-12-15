package main

import (
	"context"
	"log/slog"
	"time"

	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/domain"
)

func main() { bootstrap.Main("worker", run) }

func run(ctx context.Context) error {
	pool, err := bootstrap.Database(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	objects, jobs, err := bootstrap.Services(pool)
	if err != nil {
		return err
	}
	if err := jobs.Start(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	slog.Info("notification worker started")
	work := maintain(ctx, &domain.Store{DB: pool, Jobs: jobs}, objects)
	<-ctx.Done()
	work.Wait()
	drain, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return jobs.Stop(drain)
}
