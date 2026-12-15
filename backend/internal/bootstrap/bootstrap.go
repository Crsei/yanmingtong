// Package bootstrap wires process resources without exposing operational credentials to HTTP.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/inbox"
)

func Main(name string, run func(context.Context) error) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("service", name))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	cancel()
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("process stopped", "error", err)
		os.Exit(1)
	}
}

func Database(ctx context.Context) (*pgxpool.Pool, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL") // A parse error can contain the password.
	}
	cfg.MaxConns = min(cfg.MaxConns, 16)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot open PostgreSQL pool")
	}
	ping, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(ping); err != nil {
		pool.Close()
		return nil, errors.New("PostgreSQL unavailable; check connection, credentials and TLS")
	}
	return pool, nil
}

func Origin() (string, error) {
	s := os.Getenv("APP_ORIGIN")
	u, err := url.Parse(s)
	if err == nil && u.Hostname() != "" && u.User == nil && s == u.Scheme+"://"+u.Host {
		if u.Scheme == "https" || (u.Scheme == "http" && u.Hostname() == "localhost" && os.Getenv("APP_ALLOW_LOCAL_HTTP") == "true") {
			return s, nil
		}
	}
	return "", errors.New("APP_ORIGIN must be an HTTPS origin, or an explicitly enabled http://localhost origin, without credentials, path, query or fragment")
}

func boolEnv(key string, fallback bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}

func Services(pool *pgxpool.Pool) (*files.Service, *inbox.Service, error) {
	cfg := files.Config{Endpoint: os.Getenv("S3_ENDPOINT"), PublicEndpoint: os.Getenv("S3_PUBLIC_ENDPOINT"),
		Bucket: os.Getenv("S3_BUCKET"), AccessKey: os.Getenv("S3_ACCESS_KEY"), SecretKey: os.Getenv("S3_SECRET_KEY")}
	if cfg.Endpoint == "" || cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, nil, errors.New("S3_ENDPOINT, S3_BUCKET, S3_ACCESS_KEY and S3_SECRET_KEY are required")
	}
	if cfg.PublicEndpoint == "" {
		cfg.PublicEndpoint = cfg.Endpoint
	}
	var err error
	if cfg.Secure, err = boolEnv("S3_TLS", true); err != nil {
		return nil, nil, err
	}
	if cfg.PublicSecure, err = boolEnv("S3_PUBLIC_TLS", cfg.Secure); err != nil {
		return nil, nil, err
	}
	jobs, err := inbox.New(pool)
	if err != nil {
		return nil, nil, err
	}
	objects, err := files.New(pool, cfg, jobs)
	return objects, jobs, err
}
