package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/files"
	"yanmingtong/backend/internal/identity"
	"yanmingtong/backend/internal/inbox"
)

const (
	basePath       = "/api/v1"
	cookieName     = "__Host-ymt_session"
	jsonLimit      = 16 << 10
	planJSONLimit  = 4 << 20
	batchJSONLimit = 1 << 20   // Explicit audience snapshots can contain thousands of binding or student IDs.
	draftJSONLimit = 192 << 10 // 10,000 script characters plus metadata, including escaped Unicode.
)

type server struct {
	auth        *identity.Service
	admin       *administration.Service
	files       *files.Service
	inbox       *inbox.Service
	acquisition *acquisition.Service
	workflow    *domain.Store
	origin      string
	local       bool
	spec        *openapi3.T
	importing   atomic.Bool
}

type requestKey struct{}
type requestState struct {
	session    identity.Session
	token      string
	remoteIP   string
	stripeBody []byte
}

func state(ctx context.Context) *requestState { return ctx.Value(requestKey{}).(*requestState) }

// New registers only generated contract operations. The inline guard runs on
// the selected Chi route before generated parameter and body binding.
func New(auth *identity.Service, fileService *files.Service, notifications *inbox.Service, acq *acquisition.Service, workflow *domain.Store, origin string) http.Handler {
	spec, err := GetSpec()
	if err != nil {
		panic("invalid embedded HTTP contract: " + err.Error())
	}
	s := &server{auth: auth, admin: administration.New(workflow.DB, auth), files: fileService, inbox: notifications, acquisition: acq, workflow: workflow, origin: origin, spec: spec}
	if u, err := url.Parse(origin); err == nil {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
			s.local = true
		}
	}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-ID", uuid.NewString())
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next.ServeHTTP(w, r)
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, core.Fail(404, "not_found", "Resource not found."))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, core.Fail(405, "method_not_allowed", "Method not allowed."))
	})
	invalid := func(w http.ResponseWriter, r *http.Request, _ error) { writeError(w, r, invalidInput()) }
	strict := NewStrictHandlerWithOptions(s, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: invalid, ResponseErrorHandlerFunc: writeError,
	})
	HandlerWithOptions(strict, ChiServerOptions{BaseRouter: r.With(s.guard), BaseURL: basePath, ErrorHandlerFunc: invalid})
	return r
}

func invalidInput() *core.Problem { return core.Fail(422, "invalid_input", "Invalid request.") }

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var p *core.Problem
	if !errors.As(err, &p) {
		// SQL details, object URLs and raw request bodies may contain private data.
		attrs := []any{"request_id", w.Header().Get("X-Request-ID"), "method", r.Method, "error_type", fmt.Sprintf("%T", err)}
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) {
			attrs = append(attrs, "sqlstate", dbErr.Code, "constraint", dbErr.ConstraintName, "position", dbErr.Position)
		}
		slog.ErrorContext(r.Context(), "request failed", attrs...)
		p = core.Fail(500, "internal_error", "Request could not be completed.")
	}
	body := ApiError{Code: p.Code, Message: p.Message, RequestId: w.Header().Get("X-Request-ID")}
	if len(p.Fields) > 0 {
		body.Fields = &p.Fields
	}
	if len(p.Bindings) > 0 {
		body.Bindings = &p.Bindings
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(body)
}

func soleHeader(r *http.Request, name string) string {
	values := r.Header.Values(name)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(chi.RouteContext(r.Context()).RoutePattern(), basePath)
		item := s.spec.Paths.Value(path)
		if item == nil || item.GetOperation(r.Method) == nil {
			writeError(w, r, errors.New("registered operation missing from HTTP contract"))
			return
		}
		op := item.GetOperation(r.Method)
		// The embedded generator normalizes operation IDs to Go names; security
		// decisions belong to the matched method and route, not that spelling.
		login := r.Method == http.MethodPost && path == "/sessions"
		publicRead := r.Method == http.MethodGet && (path == "/public/opportunities" || path == "/public/opportunities/{id}/preview" || path == "/public/library/{id}/content" || path == "/public/library/{id}/attachment")
		anonymous := login || publicRead || path == "/system/bootstrap"
		callback := r.Method == http.MethodPost && path == "/public/payments/stripe"
		write := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
		if write && !callback && (s.origin == "" || s.origin == "null" || soleHeader(r, "Origin") != s.origin) {
			writeError(w, r, core.Fail(403, "invalid_origin", "Invalid request origin."))
			return
		}
		rs := &requestState{}
		cookies := r.CookiesNamed(cookieName)
		if len(cookies) > 1 {
			writeError(w, r, core.Fail(401, "unauthenticated", "Authentication required."))
			return
		}
		if len(cookies) == 1 {
			rs.token = cookies[0].Value
		}
		if !callback && (!anonymous || rs.token != "") {
			if rs.token == "" {
				writeError(w, r, core.Fail(401, "unauthenticated", "Authentication required."))
				return
			}
			sess, err := s.auth.Authenticate(r.Context(), rs.token)
			if err != nil {
				// A stale cookie does not prevent a fresh login or first-run setup.
				var p *core.Problem
				if !anonymous || !errors.As(err, &p) || p.Status != 401 {
					writeError(w, r, err)
					return
				}
				rs.token = ""
			} else {
				// An optional read precondition, never an authority to select a grant.
				if !write && r.Header.Values("X-Work-Identity") != nil && soleHeader(r, "X-Work-Identity") != sess.Actor.BindingID {
					w.Header().Set("X-Work-Identity-Changed", "1")
					writeError(w, r, core.Fail(409, "work_identity_changed", "工作身份已切换，请重新打开工作台。"))
					return
				}
				if write && (sess.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(soleHeader(r, "X-CSRF-Token")), []byte(sess.CSRFToken)) != 1) {
					writeError(w, r, core.Fail(403, "csrf_failed", "Invalid CSRF token."))
					return
				}
				if sess.MustChangePassword && !(r.Method == http.MethodGet && path == "/me" ||
					r.Method == http.MethodDelete && path == "/sessions/current" ||
					r.Method == http.MethodPost && path == "/me/password") {
					writeError(w, r, core.Fail(403, "password_change_required", "请先修改临时密码并重新登录"))
					return
				}
				workspace := path == "/system/workspace"
				if strings.HasPrefix(path, "/system/") && !anonymous && !sess.SystemAdmin && !sess.DepartmentAdmin && !(workspace && sess.SystemPreview) {
					allowed := false
					if path == "/system/imports" {
						allowed, err = s.admin.CanImportContracts(r.Context(), sess)
						if err != nil {
							writeError(w, r, err)
							return
						}
					}
					if !allowed {
						writeError(w, r, core.Fail(403, "admin_required", "当前岗位没有此项管理权限。"))
						return
					}
				}
				if path == "/sessions/preview" && (!s.local || sess.PreviewAdminID == "" || sess.SystemPreview) {
					writeError(w, r, core.Fail(403, "preview_forbidden", "此账号未获本机预览授权"))
					return
				}
				if sess.SystemPreview {
					// Only session transitions can write; viewing a workspace never
					// transfers private download or named dividend privileges.
					if (write && !workspace && path != "/sessions/current") ||
						path == "/files/{id}/access" || path == "/resources/{id}/attachment" ||
						path == "/me/dividend-access" || strings.HasPrefix(path, "/finance/dividends") {
						writeError(w, r, core.Fail(403, "preview_read_only", "工作台预览仅供查看，不能办理业务、下载私有附件或查看具名分红。"))
						return
					}
					if !write && !workspace && path != "/me" {
						ctx := sess.PreviewContext(r.Context())
						if sess.DepartmentPreview {
							ctx = inbox.WithBindingOnly(ctx)
						}
						r = r.WithContext(ctx)
					}
				} else if sess.PreviewAdminID != "" && !login && path != "/sessions/current" &&
					(!s.local || path == "/files/{id}/access" || (write && path != "/sessions/preview")) {
					writeError(w, r, core.Fail(403, "preview_read_only", "全局预览仅供查看，请使用对应角色的独立账号办理业务。"))
					return
				}
				rs.session = sess
			}
		}
		if login || path == "/me/password" {
			rs.remoteIP = r.RemoteAddr
			if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
				rs.remoteIP = host
			}
		}
		if err := validateQuery(r.URL.RawQuery, op.Parameters); err != nil {
			writeError(w, r, err)
			return
		}
		if path == "/system/imports" {
			if err := acceptImport(w, r); err != nil {
				writeError(w, r, err)
				return
			}
			if !s.importing.CompareAndSwap(false, true) {
				writeError(w, r, core.Fail(409, "busy", "另一批数据正在处理，请稍后再试。"))
				return
			}
			defer s.importing.Store(false)
		} else if op.RequestBody != nil {
			schema := op.RequestBody.Value.Content.Get("application/json").Schema.Value
			limit := int64(jsonLimit)
			if callback {
				// Provider signatures cover the original bytes, not a marshaled DTO.
				if soleHeader(r, "Stripe-Signature") == "" {
					writeError(w, r, core.Fail(401, "invalid_signature", "Payment provider signature required."))
					return
				}
				limit = 256 << 10
				raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
				if err != nil {
					var tooLarge *http.MaxBytesError
					if errors.As(err, &tooLarge) {
						writeError(w, r, core.Fail(413, "body_too_large", "Payment event exceeds its byte limit."))
					} else {
						writeError(w, r, invalidInput())
					}
					return
				}
				rs.stripeBody = raw
				r.Body = io.NopCloser(bytes.NewReader(raw))
			}
			if path == "/system/admin/{section}" {
				limit = 64 << 10
			}
			if r.Method == http.MethodPost && (path == "/announcements" || path == "/academic/library/dispatches") {
				limit = batchJSONLimit
			}
			if r.Method == http.MethodPost && (path == "/sales/leads/{id}/sign" || r.URL.Path == basePath+"/system/admin/deliveryTemplate") {
				limit = planJSONLimit
			}
			if r.Method == http.MethodPut {
				switch path {
				case "/sales/leads/{id}/plan":
					limit = planJSONLimit
				case "/blogger/promotion-drafts/{id}":
					limit = draftJSONLimit
				}
			}
			if err := acceptJSON(w, r, schema, limit); err != nil {
				writeError(w, r, err)
				return
			}
		} else if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			writeError(w, r, invalidInput())
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, rs)))
	})
}

// The generated binder handles conversion and missing required parameters.
// Validate the scalar query values against the same contract before binding;
// unrecognized filters and repeated values must not silently broaden a read.
func validateQuery(raw string, params openapi3.Parameters) error {
	if raw == "" {
		return nil
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return invalidInput()
	}
	for _, ref := range params {
		p := ref.Value
		if p.In != "query" {
			continue
		}
		v, found := values[p.Name]
		if !found {
			continue
		}
		if len(v) != 1 || v[0] == "" {
			return invalidInput()
		}
		schema := p.Schema.Value
		var value any = v[0]
		if schema.Type.Is("integer") {
			n, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				return invalidInput()
			}
			value = n
		} else if schema.Type.Is("boolean") {
			if v[0] != "true" && v[0] != "false" {
				return invalidInput()
			}
			value = v[0] == "true"
		}
		if err := schema.VisitJSON(value); err != nil {
			return invalidInput()
		}
		delete(values, p.Name)
	}
	if len(values) != 0 {
		return invalidInput()
	}
	return nil
}

// BindJSONBody in the generated strict handler consumes the validated value,
// preserving exact property names without re-parsing a copy of the body.
type validatedJSON struct {
	io.ReadCloser
	value any
}

func (v validatedJSON) ValidatedValue() any { return v.value }

func acceptJSON(w http.ResponseWriter, r *http.Request, schema *openapi3.Schema, limit int64) error {
	if r.ContentLength > limit {
		return core.Fail(413, "body_too_large", "Request body exceeds its byte limit.")
	}
	mediaType, _, err := mime.ParseMediaType(soleHeader(r, "Content-Type"))
	if err != nil || mediaType != "application/json" {
		return core.Fail(415, "unsupported_media_type", "Expected application/json.")
	}
	body := http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(body)
	dec.UseNumber() // Keep int64 versions exact in the validated value passed to the binder.
	var value any
	err = dec.Decode(&value)
	if err == nil {
		// Only whitespace may follow the JSON document. The byte limit also
		// covers padding and chunked requests with no declared length.
		_, err = dec.Token()
		if errors.Is(err, io.EOF) {
			if err := schema.VisitJSON(value, openapi3.VisitAsRequest()); err != nil {
				p := invalidInput()
				var fieldErr *openapi3.SchemaError
				if errors.As(err, &fieldErr) {
					path := fieldErr.JSONPointer()
					if len(path) > 0 && schema.Properties[path[0]] != nil {
						p.Fields = map[string]string{path[0]: "Missing or invalid value."}
					}
				}
				return p
			}
			r.Body = validatedJSON{ReadCloser: body, value: value}
			return nil
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return core.Fail(413, "body_too_large", "Request body exceeds its byte limit.")
	}
	return invalidInput()
}
