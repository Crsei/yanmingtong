package httpapi

import (
	"context"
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
	"yanmingtong/backend/internal/core"
)

const importLimit = 64 << 20

func importSizeError() error {
	return core.Fail(413, "body_too_large", "工作簿不能超过 4 MiB，单件凭证不能超过 10 MiB，文件合计不能超过 64 MiB。")
}

func acceptImport(w http.ResponseWriter, r *http.Request) error {
	media, params, err := mime.ParseMediaType(soleHeader(r, "Content-Type"))
	if err != nil || media != "multipart/form-data" || params["boundary"] == "" {
		return core.Fail(415, "unsupported_media_type", "请通过批量导入窗口上传工作簿及凭证。")
	}
	// Leave room for multipart headers. The decoded file budget is separate.
	const wireLimit = importLimit + 1<<20
	if r.ContentLength > wireLimit {
		return importSizeError()
	}
	r.Body = http.MaxBytesReader(w, r.Body, wireLimit)
	return nil
}

// Stream bounded parts without spilling sensitive rosters to a temp directory.
func readImportForm(reader *multipart.Reader) (administration.ImportInput, error) {
	in := administration.ImportInput{Attachments: make(map[string][]byte)}
	bad := core.Fail(422, "invalid_input", "请选择正确的导入范围、一个 XLSX 工作簿及不重名的附件。")
	remaining := importLimit
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return in, importSizeError()
			}
			return in, bad
		}
		field, name := p.FormName(), p.FileName()
		if !utf8.ValidString(name) || len(name) > 255 || strings.ContainsAny(name, `\:`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return in, bad
		}
		var limit int
		switch {
		case field == "scope" && name == "" && in.Scope == "":
			limit = len("lessons")
		case field == "digest" && name == "" && in.Digest == "":
			limit = 200
		case field == "workbook" && strings.EqualFold(path.Ext(name), ".xlsx") && in.Workbook == nil:
			limit = min(4<<20, remaining)
		case field == "attachment" && name != "" && in.Attachments[name] == nil && len(in.Attachments) < 200:
			limit = min(10<<20, remaining)
		default:
			return in, bad
		}
		value, err := io.ReadAll(io.LimitReader(p, int64(limit+1)))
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
		case "workbook":
			in.Workbook = value
			remaining -= len(value)
		case "attachment":
			in.Attachments[name] = value
			remaining -= len(value)
		}
	}
	if in.Workbook == nil || (in.Scope != "all" && in.Scope != "roster" && in.Scope != "lessons") || (in.Scope == "roster" && len(in.Attachments) != 0) {
		return in, bad
	}
	return in, nil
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
