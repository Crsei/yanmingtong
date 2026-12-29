package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
)

func importSizeError() error {
	return core.Fail(413, "body_too_large", batch.ErrEntrySize.Error())
}

func acceptImport(w http.ResponseWriter, r *http.Request) error {
	media, params, err := mime.ParseMediaType(soleHeader(r, "Content-Type"))
	if err != nil || media != "multipart/form-data" || params["boundary"] == "" {
		return core.Fail(415, "unsupported_media_type", "请通过批量导入窗口上传 XLSX 工作簿及凭证，或一个 ZIP 压缩包。")
	}
	// Leave room for multipart headers. The decoded file budget is separate.
	const wireLimit = batch.EntryMaxBytes + 1<<20
	if r.ContentLength > wireLimit {
		return importSizeError()
	}
	r.Body = http.MaxBytesReader(w, r.Body, wireLimit)
	return nil
}

// Stream bounded parts without spilling sensitive rosters to a temp directory.
func readImportForm(reader *multipart.Reader) (administration.ImportInput, error) {
	in := administration.ImportInput{Attachments: make(map[string][]byte)}
	bad := core.Fail(422, "invalid_input", "请选择正确的导入范围、一个 XLSX 工作簿及不重名的附件，或一个 ZIP 压缩包。")
	remaining := batch.EntryMaxBytes
	bundled := false
	var tooLarge *http.MaxBytesError
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if errors.As(err, &tooLarge) {
				return in, importSizeError()
			}
			return in, bad
		}
		disposition, params, err := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		field, name := params["name"], params["filename"]
		if err != nil || disposition != "form-data" || !utf8.ValidString(name) || len(name) > 255 || strings.ContainsAny(name, `/\:`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return in, bad
		}
		var limit int
		switch {
		case field == "scope" && name == "" && in.Scope == "":
			limit = len("contracts")
		case field == "digest" && name == "" && in.Digest == "":
			limit = 200
		case field == "department" && name == "" && in.Department == "":
			limit = 48
		case field == "teacher" && name == "" && in.Teacher == "":
			limit = 512
		case field == "workbook" && in.Workbook == nil:
			ext := strings.ToLower(path.Ext(name))
			bundled = ext == ".zip"
			if !bundled && ext != ".xlsx" {
				return in, bad
			}
			limit = remaining
		case field == "attachment" && name != "" && in.Attachments[name] == nil:
			if len(in.Attachments) >= batch.EntryMaxAttachments {
				return in, core.Fail(422, "invalid_input", "附件不能超过 200 个。")
			}
			limit = min(batch.EntryMaxAttachmentBytes, remaining)
		default:
			return in, bad
		}
		if bundled && (field == "attachment" || len(in.Attachments) != 0) {
			return in, core.Fail(422, "invalid_input", "选择 ZIP 压缩包时不能再单独上传附件，请将附件一并放入 ZIP。")
		}
		value, err := io.ReadAll(io.LimitReader(p, int64(limit+1)))
		if errors.As(err, &tooLarge) {
			return in, importSizeError()
		}
		if len(value) > limit {
			if name == "" {
				return in, bad
			}
			return in, importSizeError()
		}
		if err != nil || len(value) == 0 {
			return in, bad
		}
		switch field {
		case "scope":
			in.Scope = string(value)
		case "digest":
			in.Digest = string(value)
		case "department", "teacher":
			text := strings.TrimSpace(string(value))
			if !utf8.Valid(value) || text == "" || strings.IndexFunc(text, unicode.IsControl) >= 0 {
				return in, bad
			}
			if field == "department" {
				in.Department = text
			} else {
				in.Teacher = text
			}
		case "workbook":
			in.Workbook = value
			remaining -= len(value)
		case "attachment":
			in.Attachments[name] = value
			remaining -= len(value)
		}
	}
	if in.Scope == "contracts" && (in.Department != "" || in.Teacher != "") {
		return in, bad
	}
	if in.Workbook == nil || (in.Scope != "all" && in.Scope != "roster" && in.Scope != "lessons" && in.Scope != "contracts") {
		return in, bad
	}
	if in.Scope == "roster" && len(in.Attachments) != 0 {
		return in, core.Fail(422, "invalid_input", "仅导入名单时不能单独上传授课附件。")
	}
	// Scope and digest may follow the file, so expand the ZIP only after EOF.
	if bundled {
		data := in.Workbook
		var err error
		in.Workbook, in.Attachments, err = batch.ReadEntryBundle(data, in.Scope != "roster")
		if errors.Is(err, batch.ErrEntrySize) {
			return in, importSizeError()
		}
		if err != nil {
			return in, core.Fail(422, "invalid_input", err.Error())
		}
		in.Archive = sha256.Sum256(data)
	}
	return in, nil
}

func (s *server) ContractImportAccess(ctx context.Context, _ ContractImportAccessRequestObject) (ContractImportAccessResponseObject, error) {
	allowed, err := s.admin.CanImportContracts(ctx, state(ctx).session)
	if err != nil {
		return nil, err
	}
	return ContractImportAccess200JSONResponse(allowed), nil
}

func (s *server) ImportSystemData(ctx context.Context, req ImportSystemDataRequestObject) (ImportSystemDataResponseObject, error) {
	in, err := readImportForm(req.Body)
	if err != nil {
		return nil, err
	}
	result, err := s.admin.Import(ctx, state(ctx).session, s.files, in)
	if err != nil {
		return nil, err
	}
	return ImportSystemData200JSONResponse(result), nil
}
