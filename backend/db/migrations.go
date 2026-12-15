// Package db owns the application schema. River owns and migrates its own schema.
package db

import (
	"context"
	"embed"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate is invoked by a single deployment job, never implicitly by API or worker startup.
func Migrate(ctx context.Context, pool *pgxpool.Pool, down bool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if down {
		return goose.DownToContext(ctx, db, "migrations", 0)
	}
	return goose.UpContext(ctx, db, "migrations")
}
