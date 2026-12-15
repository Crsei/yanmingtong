// Command object-snapshot transfers only validated private files between an
// offline PostgreSQL snapshot and an operator-controlled private directory.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"yanmingtong/backend/internal/bootstrap"
)

func main() { bootstrap.Main("object-snapshot", run) }
func run(ctx context.Context) error {
	if len(os.Args) != 3 {
		return errors.New("usage: object-snapshot pack|restore|verify PRIVATE_DIRECTORY")
	}
	db, err := bootstrap.Database(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	objects, _, err := bootstrap.Services(db)
	if err != nil {
		return err
	}
	r, err := objects.Snapshot(ctx, os.Args[1], os.Args[2])
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}
