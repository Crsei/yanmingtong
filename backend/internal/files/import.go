package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
	"yanmingtong/backend/internal/core"
)

// ImportFile cannot be constructed outside this package with a chosen storage
// key. Hold the bounded input in memory until every business check has passed.
type ImportFile struct {
	storageID, mime string
	data            []byte
}

func ValidateImport(name string, data []byte) error {
	mime := http.DetectContentType(data)
	ext := strings.ToLower(path.Ext(name))
	if len(data) == 0 || len(data) > maxFileSize || !matchesType(data, mime) ||
		!((mime == "application/pdf" && ext == ".pdf") || (mime == "image/png" && ext == ".png") || (mime == "image/jpeg" && (ext == ".jpg" || ext == ".jpeg"))) {
		return invalid("file", "附件必须为 10 MiB 以内的真实 PDF、PNG 或 JPEG，文件后缀须与内容一致")
	}
	return nil
}

func (s *Service) PrepareImport(ctx context.Context, tx pgx.Tx, a core.Actor, department, purpose, parent, name string, data []byte) (string, ImportFile, error) {
	return s.prepareImport(ctx, tx, a, department, purpose, parent, name, data, false)
}

// PrepareEmployeeOriginal only stages an original for an authorized historical
// import. It does not confer access to system uploads or receipt evidence.
func (s *Service) PrepareEmployeeOriginal(ctx context.Context, tx pgx.Tx, a core.Actor, department, lead, name string, data []byte) (string, ImportFile, error) {
	return s.prepareImport(ctx, tx, a, department, originalPurpose, lead, name, data, true)
}

func (s *Service) prepareImport(ctx context.Context, tx pgx.Tx, a core.Actor, department, purpose, parent, name string, data []byte, employeeOriginal bool) (string, ImportFile, error) {
	var file ImportFile
	manager := a.Role == "director" && (purpose == originalPurpose || purpose == "finance_evidence" && parent != a.UserID)
	if department != a.DepartmentID && purpose != lessonEvidencePurpose && !manager && !employeeOriginal {
		return "", file, notFound()
	}
	if err := ValidateImport(name, data); err != nil {
		return "", file, err
	}
	file.mime = http.DetectContentType(data)
	f := File{DepartmentID: department, Filename: name, Size: int64(len(data)), ContentType: file.mime}
	sum := sha256.Sum256(data)
	key := "batch:" + uuid.NewString()
	digest, err := validateIntent(f, purpose, hex.EncodeToString(sum[:]), key)
	if err != nil {
		return "", file, err
	}
	if err = core.CheckActive(ctx, tx, a); err != nil {
		return "", file, err
	}
	t := uploadTarget{purpose: purpose, departmentID: department}
	if employeeOriginal {
		var allowed bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM acq_contract_import_bindings b
 JOIN acq_leads l ON l.id=$3 AND l.department_id=$4 AND l.status<>'已签单'
 WHERE b.binding_id=$1 AND b.user_id=$2 AND b.enabled)`, a.BindingID, a.UserID, parent, department).Scan(&allowed)
		if err != nil {
			return "", file, err
		}
		if !allowed {
			return "", file, notFound()
		}
		t.leadID = parent
	} else if manager {
		if err := checkSystem(ctx, tx, a); err != nil {
			return "", file, err
		}
		var allowed bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM system_workspace_owners o
 WHERE o.system_admin AND o.user_id=$1 AND o.binding_id=$2 AND o.binding_id=current_setting('ymt.system_binding')::uuid
 AND (($3='contract_original' AND EXISTS(SELECT FROM acq_leads WHERE id=$4 AND department_id=$5 AND status<>'已签单'))
 OR ($3='finance_evidence' AND EXISTS(SELECT FROM acq_contract_imports i JOIN acq_contracts c ON c.id=i.contract_id
 WHERE c.id=$4 AND c.department_id=$5))))`, a.UserID, a.BindingID, purpose, parent, department).Scan(&allowed)
		if err != nil {
			return "", file, err
		}
		if !allowed {
			return "", file, notFound()
		}
		if purpose == originalPurpose {
			t.leadID = parent
		} else {
			t.resourceID = parent
		}
	} else if purpose == originalPurpose {
		if err = requireSales(a); err != nil {
			return "", file, err
		}
		t.leadID = parent
		signed, err := lockSalesLead(ctx, tx, a, parent)
		if err != nil {
			return "", file, err
		}
		if signed {
			return "", file, leadSigned()
		}
	} else {
		t.resourceID = parent
		if purpose == lessonEvidencePurpose {
			err = lockLessonEvidence(ctx, tx, a, t)
		} else {
			err = authorizeWorkflowWrite(ctx, tx, a, t)
		}
		if err != nil {
			return "", file, err
		}
	}
	err = tx.QueryRow(ctx, `WITH k AS (
 INSERT INTO file_upload_keys(user_id,binding_id,idempotency_key,request_digest)
 VALUES($1,$2,$3,$4) RETURNING id)
 INSERT INTO private_files(id,requested_department_id,verified_department_id,filename,content_type,byte_size,sha256,purpose,lead_id,workflow_resource_id)
 SELECT id,$5,$5,$6,$7,$8,$9,$10,NULLIF($11::text,'')::uuid,NULLIF($12::text,'')::uuid FROM k RETURNING id::text,storage_id::text`,
		a.UserID, a.BindingID, key, requestDigest(f, digest, t), department, name, f.ContentType, f.Size, digest, purpose, t.leadID, t.resourceID).Scan(&f.ID, &file.storageID)
	if err != nil {
		return "", file, err
	}
	file.data = data
	return f.ID, file, core.Audit(ctx, tx, a, "file.ready", purpose, f.ID, "validated batch attachment", 1)
}

func (s *Service) StoreImports(ctx context.Context, tx pgx.Tx, uploads []ImportFile) error {
	if len(uploads) == 0 {
		return nil
	}
	// Block orphan discovery until these final keys are visible in PostgreSQL.
	// If PUT or COMMIT fails (including an ambiguous response), the existing
	// sweeper removes exactly those UUIDs that never became committed files.
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT singleton FROM file_object_sweep WHERE singleton FOR UPDATE`).Scan(&locked); err != nil {
		return err
	}
	for _, f := range uploads {
		_, err := s.store.client.PutObject(ctx, s.store.bucket, finalPrefix+f.storageID, bytes.NewReader(f.data), int64(len(f.data)), minio.PutObjectOptions{ContentType: f.mime, DisableMultipart: true, SendContentMd5: true})
		if err != nil {
			return core.Fail(503, "file_write_failed", "私有附件存储失败，整批未提交。请检查对象存储后重试。")
		}
	}
	return nil
}
