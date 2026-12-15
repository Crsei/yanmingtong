package main

import (
	"context"
	"log/slog"
	"time"

	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/inbox"
	"yanmingtong/backend/internal/wecom"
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
	// Install the activation boundary before River or the DDL scanner can deliver.
	routes, err := wecom.FromEnv()
	if err != nil {
		slog.Error("企业微信提醒配置无效，已停用外部提醒")
	}
	setup, stop := context.WithTimeout(ctx, 5*time.Second)
	if err := inbox.ConfigureAlerts(setup, pool, routes); err != nil {
		slog.Error("企业微信提醒初始化失败，已停用外部提醒")
		routes = nil
	}
	stop()
	if err := jobs.Start(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	slog.Info("notification worker started")
	work := maintain(ctx, &domain.Store{DB: pool, Jobs: jobs}, objects)
	if len(routes) > 0 {
		slog.Info("企业微信提醒已启用", "groups", len(routes))
		work.Go(func() { inbox.RunAlerts(ctx, pool, routes) })
	}
	<-ctx.Done()
	work.Wait()
	drain, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return jobs.Stop(drain)
}
