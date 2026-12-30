package httpapi

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/identity"
)

func sessionView(session identity.Session) SessionView {
	a := session.Actor
	v := SessionView{UserId: a.UserID, BindingId: a.BindingID, DepartmentId: a.DepartmentID, DepartmentName: session.DepartmentName, Role: Role(a.Role), DisplayName: session.DisplayName, CsrfToken: session.CSRFToken, ExpiresAt: session.ExpiresAt, MustChangePassword: session.MustChangePassword}
	if session.PreviewAdminID != "" {
		v.PreviewAdminBindingId = &session.PreviewAdminID
		if session.SystemPreview {
			v.SystemPreview = &session.SystemPreview
			if session.DepartmentPreview {
				v.DepartmentPreview = &session.DepartmentPreview
			}
			v.RoleOnly = &session.RoleOnly
			if session.PreviewStudentID != "" {
				v.PreviewStudentId = &session.PreviewStudentID
			}
		}
	} else if session.SystemAdmin {
		v.SystemAdmin = &session.SystemAdmin
	} else if !session.MustChangePassword {
		if session.DepartmentAdmin {
			v.DepartmentAdmin = &session.DepartmentAdmin
		}
		if session.CanSwitchIdentity {
			v.CanSwitchIdentity = &session.CanSwitchIdentity
		}
		if session.MajorName != "" {
			v.MajorName, v.MajorCode = &session.MajorName, &session.MajorCode
		}
	}
	return v
}

func sessionCookie(value string, expires time.Time) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: value, Path: "/", Expires: expires.UTC(), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

func (s *server) Login(ctx context.Context, req LoginRequestObject) (LoginResponseObject, error) {
	rs := state(ctx)
	var bindingID string
	if req.Body.BindingId != nil {
		bindingID = *req.Body.BindingId
	}
	session, err := s.auth.Login(ctx, req.Body.Identifier, *req.Body.Password, bindingID, rs.token, rs.remoteIP)
	if err != nil {
		return nil, err
	}
	cookie := sessionCookie(session.Token, session.ExpiresAt).String()
	return Login200JSONResponse{Body: sessionView(session), Headers: Login200ResponseHeaders{SetCookie: &cookie}}, nil
}

func (s *server) Logout(ctx context.Context, _ LogoutRequestObject) (LogoutResponseObject, error) {
	rs := state(ctx)
	actor := rs.session.Actor
	if rs.session.SystemPreview {
		actor = rs.session.SystemOwner
	}
	if err := s.auth.Logout(ctx, rs.token, actor); err != nil {
		return nil, err
	}
	return Logout204Response{Headers: Logout204ResponseHeaders{SetCookie: expiredSessionCookie()}}, nil
}

func expiredSessionCookie() *string {
	c := sessionCookie("", time.Unix(1, 0))
	c.MaxAge = -1
	cookie := c.String()
	return &cookie
}

func (s *server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	return GetMe200JSONResponse(sessionView(state(ctx).session)), nil
}

// Revalidate managers accessing lesson and non-hourly evidence in the
// storage transaction, not just by their displayed role.
func (s *server) fileContext(ctx context.Context) context.Context {
	session := state(ctx).session
	if (!session.SystemAdmin && !session.DepartmentAdmin) || session.PreviewAdminID != "" {
		return ctx
	}
	return files.WithSystemAuthorization(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return s.auth.AuthorizeSystem(ctx, tx, session)
	})
}

func (s *server) StartUpload(ctx context.Context, req StartUploadRequestObject) (StartUploadResponseObject, error) {
	b := req.Body
	if len(req.Params.IdempotencyKey) == 0 || len(req.Params.IdempotencyKey) > 128 {
		return nil, invalidInput()
	}
	a := state(ctx).session.Actor
	var u files.Upload
	var err error
	if b.Purpose != nil && (*b.Purpose == "contract_original" || *b.Purpose == "sales_receipt") {
		if b.LeadId == nil {
			return nil, invalidInput()
		}
		u, err = s.files.StartContract(ctx, a, string(*b.Purpose), *b.LeadId, b.DepartmentId, b.Filename, string(b.ContentType), b.Sha256, b.Size, req.Params.IdempotencyKey)
	} else if b.ResourceId != nil && b.Purpose != nil {
		u, err = s.files.StartWorkflow(s.fileContext(ctx), a, string(*b.Purpose), *b.ResourceId, b.DepartmentId, b.Filename, string(b.ContentType), b.Sha256, b.Size, req.Params.IdempotencyKey)
	} else {
		u, err = s.files.Start(ctx, a, b.DepartmentId, b.Filename, string(b.ContentType), b.Sha256, b.Size, req.Params.IdempotencyKey)
	}
	if err != nil {
		return nil, err
	}
	return StartUpload201JSONResponse{Id: u.ID, Url: u.URL, Headers: u.Headers, ExpiresAt: u.ExpiresAt}, nil
}

func (s *server) CompleteUpload(ctx context.Context, req CompleteUploadRequestObject) (CompleteUploadResponseObject, error) {
	f, err := s.files.Complete(s.fileContext(ctx), state(ctx).session.Actor, req.Id.String())
	if err != nil {
		return nil, err
	}
	return CompleteUpload200JSONResponse{Id: f.ID, DepartmentId: f.DepartmentID, Filename: f.Filename, ContentType: MaterialType(f.ContentType), Size: f.Size}, nil
}

func (s *server) AccessFile(ctx context.Context, req AccessFileRequestObject) (AccessFileResponseObject, error) {
	f, body, err := s.files.Open(s.fileContext(ctx), state(ctx).session.Actor, req.Id.String())
	if err != nil {
		return nil, err
	}
	return attachment{f, body}, nil
}

type attachment struct {
	file files.File
	body io.ReadCloser
}

func (a attachment) VisitAccessFileResponse(w http.ResponseWriter) error {
	defer a.body.Close()
	h := w.Header()
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.file.Filename}))
	h.Set("Content-Type", a.file.ContentType)
	h.Set("Content-Length", strconv.FormatInt(a.file.Size, 10))
	w.WriteHeader(http.StatusOK)
	if _, err := io.CopyN(w, a.body, a.file.Size); err != nil {
		// Headers have been sent. Terminate an incomplete download rather
		// than appending a JSON error to an attachment with status 200.
		panic(http.ErrAbortHandler)
	}
	return nil
}

// Notification identifiers and cursors are strings on the wire, since a
// PostgreSQL bigint cannot generally round-trip through a JavaScript number.
func positiveID(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 || v[0] < '1' || v[0] > '9' {
		return 0, invalidInput()
	}
	return n, nil
}

func (s *server) ListNotifications(ctx context.Context, req ListNotificationsRequestObject) (ListNotificationsResponseObject, error) {
	var before int64
	if req.Params.Cursor != nil {
		n, err := positiveID(*req.Params.Cursor)
		if err != nil {
			return nil, err
		}
		before = n
	}
	limit := 20
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
		if limit < 1 || limit > 100 {
			return nil, invalidInput()
		}
	}
	page, err := s.inbox.List(ctx, state(ctx).session.Actor, before, limit)
	if err != nil {
		return nil, err
	}
	result := ListNotifications200JSONResponse{Items: make([]Notification, len(page.Items))}
	if page.NextCursor != "" {
		result.NextCursor = &page.NextCursor
	}
	for i, n := range page.Items {
		result.Items[i] = Notification{Id: strconv.FormatInt(n.ID, 10), Kind: n.Kind, Title: n.Title, ResourceId: n.ResourceID, CreatedAt: n.CreatedAt, ReadAt: n.ReadAt}
	}
	return result, nil
}

func (s *server) ReadNotification(ctx context.Context, req ReadNotificationRequestObject) (ReadNotificationResponseObject, error) {
	id, err := positiveID(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.inbox.MarkRead(ctx, state(ctx).session.Actor, id); err != nil {
		return nil, err
	}
	return ReadNotification204Response{}, nil
}

type inboxStream func(http.ResponseWriter) error

func (stream inboxStream) VisitStreamNotificationsResponse(w http.ResponseWriter) error {
	return stream(w)
}

func (s *server) StreamNotifications(ctx context.Context, _ StreamNotificationsRequestObject) (StreamNotificationsResponseObject, error) {
	rs := state(ctx)
	// Stream checks before sending headers, before hints and on idle heartbeats.
	check := func(ctx context.Context) bool {
		session, err := s.auth.Authenticate(ctx, rs.token)
		return err == nil && session.Actor == rs.session.Actor
	}
	return inboxStream(func(w http.ResponseWriter) error { return s.inbox.Stream(ctx, rs.session.Actor, check, w) }), nil
}
