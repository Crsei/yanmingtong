// Package files owns private materials, contract originals and scoped evidence. Staging URLs are
// never download credentials and never name the object served by Open.
package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanmingtong/backend/internal/core"
)

type Enqueuer interface {
	Enqueue(ctx context.Context, tx pgx.Tx, recipientID, eventKey, kind, resourceID string) error
}

type Service struct {
	pool  *pgxpool.Pool
	store *storage
	queue Enqueuer
}

type Upload struct {
	ID, URL   string
	Headers   map[string]string
	ExpiresAt time.Time
}

type File struct {
	ID, DepartmentID, Filename, ContentType string
	Size                                    int64
}

func New(pool *pgxpool.Pool, cfg Config, q Enqueuer) (*Service, error) {
	if pool == nil || q == nil {
		return nil, errors.New("private files require a database pool and transactional enqueuer")
	}
	store, err := newStorage(cfg)
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, store: store, queue: q}, nil
}

func requireAcademic(a core.Actor) error {
	if a.Role != "academic" {
		return core.Fail(403, "forbidden", "Departmental materials require an academic binding.")
	}
	return nil
}

func notFound() error { return core.Fail(404, "not_found", "Resource not found.") }

func (s *Service) Start(ctx context.Context, a core.Actor, deptID, filename, contentType, sha256hex string, size int64, idempotencyKey string) (Upload, error) {
	if err := requireAcademic(a); err != nil {
		return Upload{}, err
	}
	return s.start(ctx, a, uploadTarget{purpose: materialPurpose}, deptID, filename, contentType, sha256hex, size, idempotencyKey)
}

// StartContract authorizes staging only; the lead association is usable for
// signing after server-side verification in Complete.
func (s *Service) StartContract(ctx context.Context, a core.Actor, purpose, leadID, deptID, filename, contentType, sha256hex string, size int64, idempotencyKey string) (Upload, error) {
	if err := requireSales(a); err != nil {
		return Upload{}, err
	}
	id, err := uuid.Parse(leadID)
	if err != nil {
		return Upload{}, notFound()
	}
	if purpose != originalPurpose && purpose != receiptPurpose {
		return Upload{}, notFound()
	}
	return s.start(ctx, a, uploadTarget{purpose: purpose, leadID: id.String()}, deptID, filename, contentType, sha256hex, size, idempotencyKey)
}

func (s *Service) start(ctx context.Context, a core.Actor, target uploadTarget, deptID, filename, contentType, sha256hex string, size int64, idempotencyKey string) (Upload, error) {
	dept, err := uuid.Parse(deptID)
	if err != nil {
		return Upload{}, notFound()
	}
	target.departmentID = dept.String()
	if target.purpose != lessonEvidencePurpose && target.departmentID != a.DepartmentID {
		return Upload{}, notFound()
	}
	f := File{DepartmentID: target.departmentID, Filename: filename, ContentType: contentType, Size: size}
	digest, err := validateIntent(f, target.purpose, sha256hex, idempotencyKey)
	if err != nil {
		return Upload{}, err
	}
	fingerprint := requestDigest(f, digest, target)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Upload{}, err
	}
	defer tx.Rollback(ctx)
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return Upload{}, err
	}
	if target.purpose == originalPurpose || target.purpose == receiptPurpose {
		signed, err := lockSalesLead(ctx, tx, a, target.leadID)
		if err != nil {
			return Upload{}, err
		}
		if signed && target.purpose == originalPurpose {
			return Upload{}, leadSigned()
		}
	} else if target.purpose == lessonEvidencePurpose {
		if err := lockLessonEvidence(ctx, tx, a, target); err != nil {
			return Upload{}, err
		}
	} else if target.resourceID != "" {
		if err := authorizeWorkflowWrite(ctx, tx, a, target); err != nil {
			return Upload{}, err
		}
	}

	var id string
	err = tx.QueryRow(ctx, `INSERT INTO file_upload_keys (user_id, binding_id, idempotency_key, request_digest)
		VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, binding_id, idempotency_key) DO NOTHING RETURNING id::text`,
		a.UserID, a.BindingID, idempotencyKey, fingerprint).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// A separate statement sees a concurrent winner after its commit.
		var stored []byte
		err = tx.QueryRow(ctx, `SELECT id::text, request_digest FROM file_upload_keys
			WHERE user_id=$1 AND binding_id=$2 AND idempotency_key=$3`, a.UserID, a.BindingID, idempotencyKey).Scan(&id, &stored)
		if err == nil && !bytes.Equal(stored, fingerprint) {
			return Upload{}, core.Fail(409, "idempotency_conflict", "This key was used for a different upload.")
		}
	}
	if err != nil {
		return Upload{}, err
	}

	var storageID string
	err = tx.QueryRow(ctx, `INSERT INTO private_files (id, requested_department_id, filename, content_type, byte_size, sha256, cleanup_after, purpose, lead_id,workflow_resource_id)
		VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp() + interval '30 minutes', $7, NULLIF($8::text,'')::uuid,NULLIF($9::text,'')::uuid)
		ON CONFLICT (id) DO UPDATE SET cleanup_after = clock_timestamp() + interval '30 minutes'
		RETURNING storage_id::text`, id, f.DepartmentID, filename, contentType, size, digest, target.purpose, target.leadID, target.resourceID).Scan(&storageID)
	if err != nil {
		return Upload{}, err
	}
	upload, err := s.store.presign(ctx, id, storageID, contentType, size)
	if err != nil {
		return Upload{}, err
	}
	if err := core.Audit(ctx, tx, a, "file.upload.authorized", target.purpose, id, "authorize staging PUT", 1); err != nil {
		return Upload{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Upload{}, err
	}
	return upload, nil
}

func (s *Service) Complete(ctx context.Context, a core.Actor, id string) (File, error) {
	if a.Role != "academic" && a.Role != "sales" && a.Role != "teacher" && a.Role != "student" && a.Role != "finance" && a.Role != "director" && a.Role != "blogger" {
		return File{}, core.Fail(403, "forbidden", "This binding cannot complete private uploads.")
	}
	fileID, err := uuid.Parse(id)
	if err != nil {
		return File{}, notFound()
	}
	// The row lock spans promotion, serializing concurrent completions and GC.
	// Bound the time a slow object server can hold these locks.
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return File{}, err
	}
	defer tx.Rollback(ctx)
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return File{}, err
	}
	target, err := getTarget(ctx, tx, a, fileID)
	if err != nil {
		return File{}, err
	}
	var signed bool
	switch target.purpose {
	case materialPurpose:
		err = requireAcademic(a)
	case originalPurpose, receiptPurpose:
		signed, err = lockSalesLead(ctx, tx, a, target.leadID)
	case lessonEvidencePurpose:
		err = lockLessonEvidence(ctx, tx, a, target)
	case "task_evidence", "student_material", "finance_evidence", "library_material", "promotion_image", "announcement":
		err = authorizeWorkflowWrite(ctx, tx, a, target)
	default:
		return File{}, notFound()
	}
	if err != nil {
		return File{}, err
	}
	var f File
	var storageID string
	var digest []byte
	var ready, live bool
	err = tx.QueryRow(ctx, `SELECT f.id::text, f.requested_department_id::text, f.filename, f.content_type, f.byte_size,
		f.storage_id::text, f.sha256, f.verified_department_id IS NOT NULL, COALESCE(f.cleanup_after > clock_timestamp(), false)
		FROM private_files f JOIN file_upload_keys k ON k.id=f.id
		WHERE f.id=$1 AND f.requested_department_id=$2 AND k.user_id=$3
		AND (f.purpose='contract_original' OR k.binding_id=$4) FOR UPDATE OF f`,
		fileID.String(), target.departmentID, a.UserID, a.BindingID).Scan(&f.ID, &f.DepartmentID, &f.Filename, &f.ContentType, &f.Size, &storageID, &digest, &ready, &live)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, notFound()
	}
	if err != nil {
		return File{}, err
	}
	if ready {
		return f, tx.Commit(ctx)
	}
	if signed && target.purpose == originalPurpose {
		return File{}, leadSigned()
	}
	if !live {
		return File{}, core.Fail(409, "upload_expired", "Request a new upload URL before completing this file.")
	}
	if err := s.store.promote(ctx, storageID, f, digest); err != nil {
		return File{}, err
	}
	// Only now bind the validated bytes to the authorized business parent.
	// On any failure (including an ambiguous commit), leave storage alone:
	// the existing cleanup deadline covers both keys for an unbound row.
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return File{}, err
	}
	if target.purpose == lessonEvidencePurpose {
		if err := checkSystem(ctx, tx, a); err != nil {
			return File{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE private_files SET verified_department_id=requested_department_id WHERE id=$1`, f.ID); err != nil {
		return File{}, err
	}
	if err := core.Audit(ctx, tx, a, "file.ready", target.purpose, f.ID, "validated and bound to authorized parent", 2); err != nil {
		return File{}, err
	}
	// The original's synchronous confirmation stays with its sales caller.
	// Signing delivers the separate, role-scoped handoff notifications.
	if target.purpose == materialPurpose {
		if err := s.queue.Enqueue(ctx, tx, a.UserID, "file.ready:"+f.ID, "file.ready", f.ID); err != nil {
			return File{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return File{}, err
	}
	return f, nil
}

func (s *Service) Open(ctx context.Context, a core.Actor, id string) (File, io.ReadCloser, error) {
	if a.Role == "guest" {
		return File{}, nil, core.Fail(403, "forbidden", "This binding cannot read private files.")
	}
	fileID, err := uuid.Parse(id)
	if err != nil {
		return File{}, nil, notFound()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return File{}, nil, err
	}
	defer tx.Rollback(ctx)
	if err := core.CheckActive(ctx, tx, a); err != nil {
		return File{}, nil, err
	}
	target, err := getTarget(ctx, tx, a, fileID)
	if err != nil {
		return File{}, nil, err
	}
	switch target.purpose {
	case materialPurpose:
		err = requireAcademic(a)
	case originalPurpose, receiptPurpose:
		if a.Role == "finance" {
			// Only the signed original and the currently submitted receipt are shared.
			var ok int
			err = tx.QueryRow(ctx, `SELECT 1 FROM acq_contracts c JOIN acq_leads l ON l.id=c.lead_id
				WHERE (c.original_file_id=$1 OR EXISTS(SELECT FROM acq_collections p WHERE p.lead_id=c.lead_id AND p.evidence_id=$1 AND p.submitted_at IS NOT NULL)) AND c.department_id=$2 AND c.lead_id=$3
				AND l.status='已签单' AND l.department_id=c.department_id`, fileID, a.DepartmentID, target.leadID).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				err = notFound()
			}
		} else {
			_, err = lockSalesLead(ctx, tx, a, target.leadID)
		}
	case lessonEvidencePurpose, "task_evidence", "student_material", "finance_evidence", "library_material", "promotion_image", "announcement":
		err = authorizeWorkflowRead(ctx, tx, a, fileID, target)
	default:
		return File{}, nil, notFound()
	}
	if err != nil {
		return File{}, nil, err
	}
	var f File
	var storageID string
	err = tx.QueryRow(ctx, `SELECT id::text, verified_department_id::text, filename, content_type, byte_size, storage_id::text
		FROM private_files WHERE id=$1 AND verified_department_id=$2`, fileID.String(), target.departmentID).
		Scan(&f.ID, &f.DepartmentID, &f.Filename, &f.ContentType, &f.Size, &storageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, nil, notFound()
	}
	if err != nil {
		return File{}, nil, err
	}
	if err := core.Audit(ctx, tx, a, "file.access", target.purpose, f.ID, "authorized private read", 2); err != nil {
		return File{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return File{}, nil, err
	}
	body, err := s.store.open(ctx, storageID)
	if err != nil {
		return File{}, nil, err
	}
	return f, body, nil
}
