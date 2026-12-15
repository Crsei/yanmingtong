package files

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
)

const cleanupBatch = 32

// Cleanup first commits the set of keys that are safe to delete. It does not
// perform a destructive S3 operation based on an uncommitted decision. This
// is important if the S3 response, the connection, or the process is lost.
func (s *Service) Cleanup(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `WITH due AS MATERIALIZED (
		SELECT id, storage_id, verified_department_id IS NULL AS abandoned FROM private_files
		WHERE cleanup_after <= now() ORDER BY cleanup_after, id LIMIT $1 FOR UPDATE SKIP LOCKED
	), garbage AS (
		INSERT INTO file_object_deletions (storage_id, delete_final)
		SELECT storage_id, abandoned FROM due
		ON CONFLICT (storage_id) DO NOTHING
	), abandoned AS (
		DELETE FROM private_files f USING due d WHERE f.id=d.id AND d.abandoned
	)
	UPDATE private_files f SET cleanup_after=NULL FROM due d WHERE f.id=d.id AND NOT d.abandoned`, cleanupBatch)
	if err != nil {
		return err
	}
	scanErr := s.reconcileFinals(ctx)
	for range cleanupBatch {
		more, err := s.deleteNext(ctx)
		if err != nil || !more {
			return errors.Join(scanErr, err)
		}
	}
	return scanErr
}

func (s *Service) deleteNext(ctx context.Context) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var key string
	var deleteFinal bool
	err = tx.QueryRow(ctx, `SELECT storage_id::text, delete_final FROM file_object_deletions
		WHERE retry_at <= now() ORDER BY retry_at, storage_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&key, &deleteFinal)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	removeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	opts := minio.RemoveObjectOptions{}
	removeErr := s.store.client.RemoveObject(removeCtx, s.store.bucket, stagePrefix+key, opts)
	if removeErr == nil && deleteFinal {
		removeErr = s.store.client.RemoveObject(removeCtx, s.store.bucket, finalPrefix+key, opts)
	}
	if removeErr != nil {
		// Leave the failed tombstone durable and let other keys progress.
		_, err = tx.Exec(ctx, `UPDATE file_object_deletions SET retry_at=clock_timestamp() + interval '1 minute' WHERE storage_id=$1`, key)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM file_object_deletions WHERE storage_id=$1`, key)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	return true, errors.Join(removeErr, err)
}

// A PUT whose response is lost can finish on the object server after GC
// already retired its ID and sent DELETE. Staging has lifecycle expiry; for
// final keys, sweep a bounded page and reclaim only IDs absent from the DB.
// A live storage ID is committed by Start before S3 ever sees that key.
func (s *Service) reconcileFinals(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var after string
	err = tx.QueryRow(ctx, `SELECT after_key FROM file_object_sweep WHERE singleton AND next_scan_at <= now() FOR UPDATE SKIP LOCKED`).Scan(&after)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	opts := minio.ListObjectsOptions{Prefix: finalPrefix, StartAfter: after, Recursive: true, MaxKeys: cleanupBatch}
	var ids []string
	count := 0
	for info := range s.store.client.ListObjectsIter(ctx, s.store.bucket, opts) {
		if info.Err != nil {
			return info.Err
		}
		after = info.Key
		raw := strings.TrimPrefix(info.Key, finalPrefix)
		if id, err := uuid.Parse(raw); err == nil && id.String() == raw {
			ids = append(ids, raw)
		}
		count++
		if count == cleanupBatch {
			break
		}
	}
	if len(ids) > 0 {
		_, err = tx.Exec(ctx, `INSERT INTO file_object_deletions (storage_id, delete_final)
			SELECT k::uuid, true FROM unnest($1::text[]) AS ids(k)
			WHERE NOT EXISTS (SELECT 1 FROM private_files f WHERE f.storage_id=k::uuid)
			ON CONFLICT (storage_id) DO NOTHING`, ids)
		if err != nil {
			return err
		}
	}
	if count < cleanupBatch {
		after = ""
	}
	_, err = tx.Exec(ctx, `UPDATE file_object_sweep SET after_key=$1,
		next_scan_at=CASE WHEN $1='' THEN now() + interval '10 minutes' ELSE now() END WHERE singleton`, after)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
