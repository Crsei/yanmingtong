// Command setup applies schema changes before starting API and worker processes.
package main

import (
	"context"
	"errors"
	"os"

	"yanmingtong/backend/db"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/inbox"
)

func main() { bootstrap.Main("setup", run) }

func run(ctx context.Context) error {
	if len(os.Args) != 2 {
		return errors.New("usage: setup init|db-up|db-down-all|bucket")
	}
	cmd := os.Args[1]
	if cmd != "init" && cmd != "db-up" && cmd != "db-down-all" && cmd != "bucket" {
		return errors.New("unknown setup operation")
	}
	pool, err := bootstrap.Database(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cmd == "db-down-all" {
		if os.Getenv("B0_ALLOW_DB_RESET") != "yes" {
			return errors.New("db-down-all destroys application data; explicitly set B0_ALLOW_DB_RESET=yes for a disposable database")
		}
		// Refuse before dropping a single queue, fee source or scoped handoff.
		// The offline operator stops writers first, as required for all down migrations.
		var typed bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_attribute WHERE attrelid=to_regclass('private_files') AND attname='purpose' AND NOT attisdropped)`).Scan(&typed); err != nil {
			return err
		}
		if typed {
			var hasOriginal bool
			if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM private_files WHERE purpose='contract_original')`).Scan(&hasOriginal); err != nil {
				return err
			}
			if hasOriginal {
				return errors.New("contract originals exist: restore a coordinated PostgreSQL and object-store backup instead of downgrading")
			}
		}
		var workflows bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass('edu_student_accounts') IS NOT NULL`).Scan(&workflows); err != nil {
			return err
		}
		if workflows {
			var populated bool
			if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users) OR EXISTS(SELECT FROM departments)`).Scan(&populated); err != nil {
				return err
			}
			if populated {
				return errors.New("workflow database already provisioned: restore an offline snapshot, do not destructively downgrade")
			}
		}
		if err := inbox.Migrate(ctx, pool, true); err != nil {
			return err
		}
		return db.Migrate(ctx, pool, true)
	}
	if cmd == "init" || cmd == "db-up" {
		if err := db.Migrate(ctx, pool, false); err != nil {
			return err
		}
		if err := inbox.Migrate(ctx, pool, false); err != nil {
			return err
		}
	}
	if cmd == "init" || cmd == "bucket" {
		objects, _, err := bootstrap.Services(pool)
		if err != nil {
			return err
		}
		return objects.EnsureBucket(ctx)
	}
	return nil
}
