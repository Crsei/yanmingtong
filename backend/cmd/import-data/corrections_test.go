package main

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCorrectionOperatorBoundary(t *testing.T) {
	token := rand.Text()
	const host = "localhost:8091"
	const origin = "http://" + host
	const path = "/private/corrections/11111111-1111-1111-1111-111111111111"
	h := handler(nil, nil, host, token, "")
	for _, tc := range []struct {
		path, origin, auth, contentType, body string
		status                                int
	}{
		{path, origin, "", "", "", 401},
		{path + "?before=-1", origin, token, "", "", 400},
		{path + "/commit", origin, "", "application/json", `{}`, 401},
		{path + "/commit", "http://other.invalid", token, "application/json", `{}`, 403},
		{path + "/preview", origin, token, "text/plain", `{}`, 415},
		{path + "/commit", origin, token, "application/json", `{"target_id":"other"}`, 400},
		{path + "/preview", origin, token, "application/json", `{} {}`, 400},
		{path + "/preview", origin, token, "application/json", `{"reason":"` + strings.Repeat("A", 256<<10) + `"}`, 400},
	} {
		method := http.MethodPost
		if tc.body == "" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, origin+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.contentType)
		r.Header.Set("Authorization", "Bearer "+tc.auth)
		r.AddCookie(&http.Cookie{Name: "session", Value: token})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), token) {
			t.Fatalf("%s: expected %d; got %d or unsafe response", tc.path, tc.status, w.Code)
		}
	}
}
