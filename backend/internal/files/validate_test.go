package files

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"yanmingtong/backend/internal/core"
)

func TestVerifiedSnapshotRejectsTypeSizeAndDigestSubstitution(t *testing.T) {
	pdf := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	var pngData, jpegData bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mime string
		data []byte
	}{{"application/pdf", pdf}, {"image/png", pngData.Bytes()}, {"image/jpeg", jpegData.Bytes()}} {
		t.Run(tc.mime, func(t *testing.T) {
			f := File{ContentType: tc.mime, Size: int64(len(tc.data))}
			digest := sha256.Sum256(tc.data)
			snapshot, err := verifiedSnapshot(bytes.NewReader(tc.data), f, digest[:])
			if err != nil || !bytes.Equal(snapshot, tc.data) {
				t.Fatalf("valid object not promoted: %v", err)
			}
			other := sha256.Sum256([]byte("substituted"))
			_, err = verifiedSnapshot(bytes.NewReader(tc.data), f, other[:])
			requireFieldError(t, err, "sha256")
			_, err = verifiedSnapshot(bytes.NewReader(tc.data[:len(tc.data)-1]), f, digest[:])
			requireFieldError(t, err, "size")
			long := bytes.NewReader(append(bytes.Clone(tc.data), 1, 2, 3))
			_, err = verifiedSnapshot(long, f, digest[:])
			requireFieldError(t, err, "size")
			if long.Len() != 2 {
				t.Fatal("read past the first byte of an oversized tail")
			}
			// A matching digest and a genuine MIME signature are insufficient
			// for a truncated file with no format-specific end marker.
			truncated := tc.data[:len(tc.data)/2]
			badDigest := sha256.Sum256(truncated)
			f.Size = int64(len(truncated))
			_, err = verifiedSnapshot(bytes.NewReader(truncated), f, badDigest[:])
			requireFieldError(t, err, "contentType")
		})
	}
	f := File{ContentType: "image/png", Size: int64(len(pdf))}
	digest := sha256.Sum256(pdf)
	_, err := verifiedSnapshot(bytes.NewReader(pdf), f, digest[:])
	requireFieldError(t, err, "contentType")
}

func requireFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var p *core.Problem
	if !errors.As(err, &p) || p.Status != 422 || p.Fields[field] == "" {
		t.Fatalf("want invalid %s, got %v", field, err)
	}
}

func TestRecordingIntentIsOnlyForLessonProof(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	f := File{Filename: "本地课次.MP4", Size: 128 << 20, ContentType: "video/mp4"}
	for _, purpose := range []string{"task_evidence", lessonEvidencePurpose} {
		if _, err := validateIntent(f, purpose, digest, "recording"); err != nil {
			t.Fatalf("%s did not accept the maximum recording size: %v", purpose, err)
		}
	}
	for _, purpose := range []string{materialPurpose, originalPurpose, "library_material", "student_material", "finance_evidence", "announcement", "promotion_image"} {
		_, err := validateIntent(f, purpose, digest, "recording")
		requireFieldError(t, err, "contentType")
	}
	f.Size++
	_, err := validateIntent(f, "task_evidence", digest, "recording")
	requireFieldError(t, err, "size")
	f.Size = 1
	f.Filename = "录屏.mp4.exe"
	_, err = validateIntent(f, lessonEvidencePurpose, digest, "recording")
	requireFieldError(t, err, "filename")
	f.Filename, f.ContentType, f.Size = "课程.pdf", "application/pdf", (10<<20)+1
	_, err = validateIntent(f, "task_evidence", digest, "document")
	requireFieldError(t, err, "size")
}

func TestUploadIntentSafeNamesAndCanonicalDigest(t *testing.T) {
	f := File{DepartmentID: "59f3ae40-5dd5-4b90-964d-eac419af7afa", Filename: "教案.pdf", Size: 37, ContentType: "application/pdf"}
	hexDigest := strings.Repeat("ab", 32)
	digest, err := validateIntent(f, materialPurpose, hexDigest, "repeat-1")
	if err != nil {
		t.Fatal(err)
	}
	canonical := requestDigest(f, digest, uploadTarget{purpose: materialPurpose})
	upper, err := validateIntent(f, materialPurpose, strings.ToUpper(hexDigest), "repeat-1")
	if err != nil || !bytes.Equal(canonical, requestDigest(f, upper, uploadTarget{purpose: materialPurpose})) {
		t.Fatalf("equivalent hexadecimal SHA-256 was not replayable: %v", err)
	}
	for _, name := range []string{"a/b.pdf", `a\b.pdf`, "a\r\nb.pdf", strings.Repeat("教", 86), ".."} {
		other := f
		other.Filename = name
		_, err := validateIntent(other, materialPurpose, hexDigest, "repeat-1")
		requireFieldError(t, err, "filename")
	}
	other := f
	other.Filename = "另一份教案.pdf"
	if bytes.Equal(canonical, requestDigest(other, digest, uploadTarget{purpose: materialPurpose})) {
		t.Fatal("same key could silently rename a material")
	}
	first := requestDigest(f, digest, uploadTarget{purpose: originalPurpose, leadID: "01fc3ab2-38a7-4cd8-aeca-b2cde8a95259"})
	second := requestDigest(f, digest, uploadTarget{purpose: originalPurpose, leadID: "bcb728ab-5a5c-45bd-9210-36adb1e448ec"})
	if bytes.Equal(canonical, first) || bytes.Equal(first, second) {
		t.Fatal("same key could silently rebind an upload to a different purpose or lead")
	}
	other = f
	other.Size = maxFileSize + 1
	_, err = validateIntent(other, materialPurpose, hexDigest, "repeat-1")
	requireFieldError(t, err, "size")
	_, err = validateIntent(f, materialPurpose, hexDigest, "")
	requireFieldError(t, err, "Idempotency-Key")
}
