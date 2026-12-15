package httpapi

import (
	"context"
	"mime"
	"net/http"
	"strconv"

	"yanmingtong/backend/internal/exports"
)

// A workbook is a CSRF-protected POST, not a shareable read URL. The normal
// write guard excludes both preview administrators and their delegated views.
func (s *server) ExportWorkbook(ctx context.Context, req ExportWorkbookRequestObject) (ExportWorkbookResponseObject, error) {
	file, err := exports.Generate(ctx, s.workflow, state(ctx).session.Actor, *req.Body)
	if err != nil {
		return nil, err
	}
	return workbookDownload(file), nil
}

type workbookDownload exports.File

func (file workbookDownload) VisitExportWorkbookResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	h.Set("Content-Length", strconv.Itoa(len(file.Data)))
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(file.Data); err != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}
