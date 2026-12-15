package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/minio/minio-go/v7"
)

type SnapshotSummary struct {
	Version   int    `json:"version"`
	Files     int64  `json:"files"`
	Bytes     int64  `json:"bytes"`
	Inventory string `json:"inventorySha256"`
}

// Snapshot handles confirmed immutable objects only. PostgreSQL supplies the
// authoritative manifest; stop all writers for the duration of the coordinated
// database dump and pack. Staging is deliberately not restored as verified data.
func (s *Service) Snapshot(ctx context.Context, mode, dir string) (SnapshotSummary, error) {
	result := SnapshotSummary{Version: 1}
	if mode != "pack" && mode != "restore" && mode != "verify" {
		return result, errors.New("expected pack, restore or verify")
	}
	if mode == "pack" {
		if err := os.Mkdir(dir, 0700); err != nil {
			return result, err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	stat, err := root.Stat(".")
	if err != nil {
		return result, err
	}
	if stat.Mode().Perm()&0077 != 0 {
		return result, errors.New("snapshot directory must be private to its owner")
	}
	var expected SnapshotSummary
	if mode != "pack" {
		raw, e := root.ReadFile("inventory.json")
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal(raw, &expected); e != nil || expected.Version != 1 || len(expected.Inventory) != 64 {
			return result, errors.New("missing or invalid completed snapshot manifest")
		}
	}
	if mode == "restore" {
		c, cancel := context.WithCancel(ctx)
		defer cancel()
		for o := range s.store.client.ListObjects(c, s.store.bucket, minio.ListObjectsOptions{Recursive: true, MaxKeys: 1}) {
			if o.Err != nil {
				return result, o.Err
			}
			return result, errors.New("object restore requires a new empty bucket")
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT storage_id::text,content_type,byte_size,sha256 FROM private_files WHERE verified_department_id IS NOT NULL ORDER BY storage_id`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	inventory := sha256.New()
	for rows.Next() {
		var key string
		var f File
		var digest []byte
		if err = rows.Scan(&key, &f.ContentType, &f.Size, &digest); err != nil {
			return result, err
		}
		fmt.Fprintf(inventory, "%s %s %d %x\n", key, f.ContentType, f.Size, digest)
		result.Files++
		result.Bytes += f.Size
		var source io.ReadCloser
		if mode == "restore" {
			source, err = root.Open(key)
		} else {
			source, err = s.store.open(ctx, key)
		}
		if err != nil {
			return result, fmt.Errorf("open verified object %s: %w", key, err)
		}
		var data []byte
		data, err = verifiedSnapshot(source, f, digest)
		closeErr := source.Close()
		if err != nil {
			return result, fmt.Errorf("integrity check failed for object %s: %w", key, err)
		}
		if closeErr != nil {
			return result, closeErr
		}
		switch mode {
		case "pack":
			handle, e := root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				return result, e
			}
			_, writeErr := handle.Write(data)
			if e = errors.Join(writeErr, handle.Sync(), handle.Close()); e != nil {
				return result, e
			}
		case "restore":
			_, err = s.store.client.PutObject(ctx, s.store.bucket, finalPrefix+key, bytes.NewReader(data), f.Size, minio.PutObjectOptions{ContentType: f.ContentType, DisableMultipart: true, SendContentMd5: true})
			if err != nil {
				return result, err
			}
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	result.Inventory = hex.EncodeToString(inventory.Sum(nil))
	if mode == "pack" {
		raw, e := json.Marshal(result)
		if e != nil {
			return result, e
		}
		if e = root.WriteFile("inventory.json", raw, 0600); e != nil {
			return result, e
		}
	} else if result != expected {
		return result, errors.New("verified file inventory does not match paired PostgreSQL snapshot; do not start serving this restore")
	}
	return result, nil
}
