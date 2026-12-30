package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"yanmingtong/backend/internal/core"
)

const (
	maxFileSize      = 10 << 20
	maxRecordingSize = 128 << 20
	recordingType    = "video/mp4"
)

func invalid(field, message string) error {
	err := core.Fail(422, "invalid_upload", message)
	err.Fields = map[string]string{field: message}
	return err
}

func validateIntent(f File, purpose, hexDigest, key string) ([]byte, error) {
	if key == "" || len(key) > 128 || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return nil, invalid("Idempotency-Key", "Provide a key of 1 to 128 visible ASCII characters.")
	}
	if len(f.Filename) > 255 || !utf8.ValidString(f.Filename) || strings.TrimSpace(f.Filename) == "" || f.Filename == "." || f.Filename == ".." || strings.ContainsAny(f.Filename, `/\`) || strings.IndexFunc(f.Filename, unicode.IsControl) >= 0 {
		return nil, invalid("filename", "Provide a filename without a path or control characters (255 bytes maximum).")
	}
	switch f.ContentType {
	case "application/pdf", "image/png", "image/jpeg":
		if f.Size < 1 || f.Size > maxFileSize {
			return nil, invalid("size", "Files must contain 1 byte to 10 MiB.")
		}
	case recordingType:
		if purpose != "task_evidence" && purpose != lessonEvidencePurpose {
			return nil, invalid("contentType", "仅授课凭证支持本地 MP4 录屏。")
		}
		if len(f.Filename) < 4 || !strings.EqualFold(f.Filename[len(f.Filename)-4:], ".mp4") {
			return nil, invalid("filename", "本地录屏须使用 .mp4 扩展名。")
		}
		if f.Size < 1 || f.Size > maxRecordingSize {
			return nil, invalid("size", "请选择非空的 MP4 录屏，最大 128 MiB。")
		}
	default:
		return nil, invalid("contentType", "不支持该文件格式。")
	}
	if len(hexDigest) != sha256.Size*2 {
		return nil, invalid("sha256", "Provide the hexadecimal SHA-256 of the file.")
	}
	digest, err := hex.DecodeString(hexDigest)
	if err != nil {
		return nil, invalid("sha256", "Provide the hexadecimal SHA-256 of the file.")
	}
	return digest, nil
}

// Strings in a validated intent cannot contain a NUL. The digest is fixed
// width and decoded, so differently cased hex encodings are the same intent.
func requestDigest(f File, digest []byte, target uploadTarget) []byte {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00", f.DepartmentID, f.Filename, f.ContentType, f.Size)
	h.Write(digest)
	// An empty lead denotes a teaching material. Keep its exact B0 digest
	// so a replay (including a reclaimed upload) survives the B1 migration.
	if target.leadID != "" {
		fmt.Fprintf(h, "\x00%s\x00%s", target.purpose, target.leadID)
	} else if target.resourceID != "" {
		fmt.Fprintf(h, "\x00%s\x00%s", target.purpose, target.resourceID)
	}
	return h.Sum(nil)
}

// The caller supplies a size constrained by both the domain and the DB. Read
// at most one byte beyond it; a lying upstream must not trigger an unbounded
// allocation. Keeping this exact snapshot avoids validation/copy races.
func verifiedSnapshot(r io.Reader, f File, expected []byte) ([]byte, error) {
	data := make([]byte, f.Size)
	if _, err := io.ReadFull(r, data); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, invalid("size", "The uploaded data is shorter than declared.")
		}
		return nil, err
	}
	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, invalid("size", "The uploaded data exceeds the declared size.")
	}
	digest := sha256.Sum256(data)
	if !bytes.Equal(digest[:], expected) {
		return nil, invalid("sha256", "The uploaded data does not match the declared SHA-256.")
	}
	if !matchesType(data, f.ContentType) {
		if f.ContentType == recordingType {
			return nil, invalid("contentType", "录屏不是完整的 MP4 视频文件，请核对格式后重新选择。")
		}
		return nil, invalid("contentType", "The uploaded bytes do not match the declared file type.")
	}
	return data, nil
}

// Inspect signatures, headers and termination without rendering a PDF or
// allocating decoded pixels based on untrusted image dimensions.
func matchesType(data []byte, mime string) bool {
	if mime == recordingType {
		return validRecording(data)
	}
	if http.DetectContentType(data) != mime {
		return false
	}
	switch mime {
	case "application/pdf":
		return len(data) >= 8 && (data[5] == '1' || data[5] == '2') && data[6] == '.' && data[7] >= '0' && data[7] <= '9' &&
			bytes.HasSuffix(bytes.TrimRight(data, " \t\f\r\n"), []byte("%%EOF"))
	case "image/png":
		_, err := png.DecodeConfig(bytes.NewReader(data))
		return err == nil && bytes.HasSuffix(data, []byte("\x00\x00\x00\x00IEND\xaeB\x60\x82"))
	case "image/jpeg":
		_, err := jpeg.DecodeConfig(bytes.NewReader(data))
		return err == nil && bytes.HasSuffix(data, []byte("\xff\xd9"))
	default:
		return false
	}
}
