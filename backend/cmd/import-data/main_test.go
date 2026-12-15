package main

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOperatorBoundary(t *testing.T) {
	token := rand.Text()
	host := "localhost:8091"
	h := handler(nil, nil, host, token, "../../../docs/数据收集/研明通-分岗填报包.zip")
	for _, c := range []struct {
		method, path, host, origin, auth string
		code                             int
	}{
		{"GET", "/private/history", host, "", "", 401},
		{"GET", "/private/admin/audit", host, "", "", 401},
		{"GET", "/private/admin/people", host, "", "invalid", 401},
		{"POST", "/private/admin/grant", host, "http://localhost:8080", token, 403},
		{"POST", "/private/admin/reset", host, "http://localhost:8091", "", 401},
		{"POST", "/private/admin/reset", host, "http://localhost:8091", token, 422},
		{"GET", "/private/access", host, "", "invalid", 401},
		{"GET", "/private/access", host, "", token, 204},
		{"GET", "/private/history/123/attachment", "other.invalid", "", token, 403},
		{"POST", "/private/commit", host, "http://localhost:8080", token, 403},
		{"POST", "/private/preview", host, "", token, 403},
		{"POST", "/private/commit", host, "http://localhost:8091", "", 401},
		{"GET", "/templates.zip", host, "", "", 200},
	} {
		req := httptest.NewRequest(c.method, "http://"+c.host+c.path, nil)
		req.AddCookie(&http.Cookie{Name: "session", Value: token})
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.auth != "" {
			req.Header.Set("Authorization", "Bearer "+c.auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), token) {
			t.Errorf("%s %s: want %d, got %d or credential/cache leak", c.method, c.path, c.code, w.Code)
		}
		if c.path == "/templates.zip" && !strings.HasPrefix(w.Body.String(), "PK") {
			t.Fatal("template download is not a ZIP")
		}
	}
}
