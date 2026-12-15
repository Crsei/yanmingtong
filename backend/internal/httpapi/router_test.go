package httpapi

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oapi-codegen/runtime"

	"yanmingtong/backend/internal/core"
)

func TestLoginBodyBoundary(t *testing.T) {
	spec, err := GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	schema := spec.Components.Schemas["LoginInput"].Value
	const valid = `{"identifier":"employee-1","password":"typed-by-the-user"}`
	for _, tc := range []struct {
		name, body, media string
		want              int
	}{
		{"valid", valid + "\n", "application/json; charset=utf-8", 0},
		{"unknown identity claim", `{"identifier":"u","password":"p","role":"director"}`, "application/json", 422},
		{"case mismatch", `{"IDENTIFIER":"u","password":"p"}`, "application/json", 422},
		{"missing write-only password", `{"identifier":"u"}`, "application/json", 422},
		{"second document", valid + `{}`, "application/json", 422},
		{"malformed trailing data", valid + `x`, "application/json", 422},
		{"excessive padding", valid + strings.Repeat(" ", jsonLimit), "application/json", 413},
		{"browser form", valid, "text/plain", 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/sessions", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", tc.media)
			r.ContentLength = -1 // Chunked requests must obey the same byte limit.
			err := acceptJSON(httptest.NewRecorder(), r, schema, jsonLimit)
			if tc.want != 0 {
				var p *core.Problem
				if !errors.As(err, &p) || p.Status != tc.want {
					t.Fatalf("got %v, want status %d", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var input LoginInput
			if err := runtime.BindJSONBody(r, &input); err != nil {
				t.Fatal(err)
			}
			if input.Identifier != "employee-1" || input.Password == nil || *input.Password != "typed-by-the-user" {
				t.Fatal("validated login credentials did not survive binding")
			}
		})
	}
}
