package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
	"github.com/minio/minio-go/v7/pkg/s3utils"

	"yanmingtong/backend/internal/core"
)

type Config struct {
	Endpoint, PublicEndpoint, AccessKey, SecretKey, Bucket string
	Secure, PublicSecure                                   bool
}

const (
	stagePrefix = "staging/"
	finalPrefix = "materials/"
	putTTL      = 10 * time.Minute
)

type storage struct {
	client         *minio.Client
	bucket         string
	publicEndpoint string
	publicOptions  minio.Options
	mu             sync.Mutex
	signer         *minio.Client
	largeSnapshot  sync.Mutex
}

func newStorage(cfg Config) (*storage, error) {
	if cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("private file storage requires explicit credentials")
	}
	if err := s3utils.CheckValidBucketNameStrict(cfg.Bucket); err != nil {
		return nil, err
	}
	if cfg.PublicEndpoint == "" {
		cfg.PublicEndpoint, cfg.PublicSecure = cfg.Endpoint, cfg.Secure
	}
	u, err := url.Parse("https://" + cfg.PublicEndpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("public storage endpoint must be a host[:port]")
	}
	opts := minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: cfg.Secure, BucketLookup: minio.BucketLookupPath}
	c, err := minio.New(cfg.Endpoint, &opts)
	if err != nil {
		return nil, err
	}
	opts.Secure = cfg.PublicSecure
	s := &storage{client: c, bucket: cfg.Bucket, publicEndpoint: cfg.PublicEndpoint, publicOptions: opts}
	if cfg.PublicEndpoint == cfg.Endpoint && cfg.PublicSecure == cfg.Secure {
		s.signer = c
	}
	return s, nil
}

// EnsureBucket is a provisioning action for a dedicated, unversioned, private
// bucket. Never replace another application's policy or expiry rules. S3's
// staging-only expiry catches a PUT admitted before signature expiry that
// finishes even after the worker's DELETE (or after the worker stops).
func (s *Service) EnsureBucket(ctx context.Context) error {
	store := s.store
	exists, err := store.client.BucketExists(ctx, store.bucket)
	if err != nil {
		return err
	}
	if !exists {
		err := store.client.MakeBucket(ctx, store.bucket, minio.MakeBucketOptions{})
		if err != nil && minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
			return err
		}
	}
	policy, err := store.client.GetBucketPolicy(ctx, store.bucket)
	if err != nil {
		return err
	}
	if policy != "" {
		return errors.New("private file bucket must have no bucket policy grants")
	}
	versioning, err := store.client.GetBucketVersioning(ctx, store.bucket)
	if err != nil {
		return err
	}
	if versioning.Status != "" {
		return errors.New("private file bucket must be unversioned for physical reclamation")
	}
	const ruleID = "ymt-expire-staging"
	cfg, err := store.client.GetBucketLifecycle(ctx, store.bucket)
	if err != nil && minio.ToErrorResponse(err).Code != "NoSuchLifecycleConfiguration" {
		return err
	}
	if !cfg.Empty() && (len(cfg.Rules) != 1 || cfg.Rules[0].ID != ruleID) {
		return errors.New("private file bucket has unrelated lifecycle rules")
	}
	return store.client.SetBucketLifecycle(ctx, store.bucket, &lifecycle.Configuration{Rules: []lifecycle.Rule{{
		ID: ruleID, Status: "Enabled", RuleFilter: lifecycle.Filter{Prefix: stagePrefix}, Expiration: lifecycle.Expiration{Days: 1},
	}}})
}

// GetBucketLocation uses the internal endpoint; signature generation for a
// different public host must not require that host to resolve inside the API.
func (s *storage) signingClient(ctx context.Context) (*minio.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer == nil {
		region, err := s.client.GetBucketLocation(ctx, s.bucket)
		if err != nil {
			return nil, err
		}
		opts := s.publicOptions
		opts.Region = region
		client, err := minio.New(s.publicEndpoint, &opts)
		if err != nil {
			return nil, err
		}
		s.signer = client
	}
	return s.signer, nil
}

func (s *storage) presign(ctx context.Context, id, storageID, contentType string, size int64) (Upload, error) {
	client, err := s.signingClient(ctx)
	if err != nil {
		return Upload{}, err
	}
	signed := http.Header{}
	signed.Set("Content-Type", contentType)
	signed.Set("Content-Length", strconv.FormatInt(size, 10))
	u, err := client.PresignHeader(ctx, http.MethodPut, s.bucket, stagePrefix+storageID, putTTL, nil, signed)
	if err != nil {
		return Upload{}, err
	}
	signedAt, err := time.Parse("20060102T150405Z", u.Query().Get("X-Amz-Date"))
	if err != nil {
		return Upload{}, err
	}
	// Content-Length is signed but browser-controlled: fetch sets it from the
	// Blob's actual byte length. Do not ask JS to set a forbidden header.
	return Upload{ID: id, URL: u.String(), Headers: map[string]string{"Content-Type": contentType}, ExpiresAt: signedAt.Add(putTTL)}, nil
}

func (s *storage) promote(ctx context.Context, storageID string, f File, digest []byte) error {
	// Only one large in-memory snapshot per API process. Do not queue behind
	// another recording while holding the caller's database locks.
	if f.Size > maxFileSize {
		if !s.largeSnapshot.TryLock() {
			return core.Fail(503, "upload_busy", "正在校验其他大文件，请稍后重试确认，无需重新上传。")
		}
		defer s.largeSnapshot.Unlock()
	}
	// One GET supplies both metadata and bytes from the same object snapshot.
	// A HEAD followed by CopyObject would let the PUT holder swap the object
	// after validation. Only the bounded, verified buffer can enter materials/.
	body, info, _, err := (minio.Core{Client: s.client}).GetObject(ctx, s.bucket, stagePrefix+storageID, minio.GetObjectOptions{})
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return core.Fail(409, "upload_missing", "The staged upload is not available.")
		}
		return err
	}
	defer body.Close()
	if info.Size != f.Size || info.ContentType != f.ContentType {
		return invalid("file", "The stored size or content type does not match the upload request.")
	}
	data, err := verifiedSnapshot(body, f, digest)
	if err != nil {
		return err
	}
	_, err = s.client.PutObject(ctx, s.bucket, finalPrefix+storageID, bytes.NewReader(data), f.Size, minio.PutObjectOptions{
		ContentType: f.ContentType, DisableMultipart: true, SendContentMd5: true,
	})
	return err
}

func (s *storage) open(ctx context.Context, storageID string) (io.ReadCloser, error) {
	body, _, _, err := (minio.Core{Client: s.client}).GetObject(ctx, s.bucket, finalPrefix+storageID, minio.GetObjectOptions{})
	return body, err
}
