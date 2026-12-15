package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	testOrigin = "https://portal.example.org"
	testKey    = "not-a-secret-just-a-test-key"
	testDept   = "00000000-0000-4000-8000-000000000001"
	testGrant  = "00000000-0000-4000-8000-000000000002"
	otherGrant = "00000000-0000-4000-8000-000000000003"
	testGroup  = `{"departmentId":"` + testDept + `","bindingIds":["` + testGrant + `"],"key":"` + testKey + `"}`
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestWeComRejectsAmbiguousRoutes(t *testing.T) {
	if got, err := routes("", "", nil); err != nil || len(got) != 0 {
		t.Fatal("default must be disabled")
	}
	for _, raw := range []string{
		`[{"key":"` + testKey + `"}]`,
		`[` + testGroup + `,` + strings.ReplaceAll(testGroup, testGrant, otherGrant) + `]`,
		`[` + testGroup + `,` + strings.ReplaceAll(testGroup, testKey, testKey+"2") + `]`,
		`[` + strings.ReplaceAll(testGroup, testKey, "https://example.org/?key="+testKey) + `]`,
		`[` + strings.ReplaceAll(testGroup, testGrant, "*") + `]`,
		`[` + strings.ReplaceAll(testGroup, testDept, "") + `]`,
		`[` + strings.ReplaceAll(testGroup, `"key":`, `"url":"https://example.org","key":`) + `]`,
		`[` + testGroup + `] []`,
	} {
		got, err := routes(raw, testOrigin, nil)
		if len(got) != 0 || err == nil || strings.Contains(err.Error(), testKey) {
			t.Fatal("malformed or ambiguous configuration was used or disclosed")
		}
	}
	for _, origin := range []string{"", "http://portal.example.org", testOrigin + "/login", testOrigin + "?token=abc", "https://secret@portal.example.org"} {
		if _, err := routes(`[`+testGroup+`]`, origin, nil); err == nil {
			t.Fatal("accepted a non-public login origin")
		}
	}
}

func TestWeComFixedHintAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		reply  string
		ok     bool
	}{
		{"success", 200, `{"errcode":0,"errmsg":"ok"}`, true},
		{"rate limited", 200, `{"errcode":45009,"errmsg":"` + testKey + `"}`, false},
		{"missing code", 200, `{}`, false},
		{"malformed", 200, `{"errcode":0} {}`, false},
		{"oversized", 200, `{"errcode":0}` + strings.Repeat(" ", 4096), false},
		{"retryable status", 503, `{"errcode":0}`, false},
		{"redirect", 307, `{"errcode":0}`, false},
		{"timeout", 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := *client
			c.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != "POST" || req.URL.String() != endpoint+testKey {
					t.Fatal("unexpected endpoint or redirect")
				}
				if _, bounded := req.Context().Deadline(); !bounded {
					t.Fatal("request lacks a timeout")
				}
				data, err := io.ReadAll(req.Body)
				var payload struct {
					Type string `json:"msgtype"`
					Text struct {
						Content string `json:"content"`
					} `json:"text"`
				}
				dec := json.NewDecoder(strings.NewReader(string(data)))
				dec.DisallowUnknownFields()
				if err != nil || dec.Decode(&payload) != nil || payload.Type != "text" ||
					!strings.Contains(payload.Text.Content, testOrigin+"/inbox") || !strings.Contains(payload.Text.Content, "登录研明通") ||
					strings.Contains(string(data), testDept) || strings.Contains(string(data), testGrant) || strings.Contains(string(data), testKey) {
					t.Fatal("payload must be an anonymous login hint only")
				}
				if tc.status == 0 {
					return nil, errors.Join(context.DeadlineExceeded, errors.New(req.URL.String()))
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://example.org/other"}}, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})
			groups, err := routes(`[`+testGroup+`]`, testOrigin, &c)
			if err != nil || len(groups) != 1 || strings.Contains(fmt.Sprintf("%+v", groups), testKey) {
				t.Fatal("worker must receive a route without credentials")
			}
			if groups[0].Send(t.Context()) != tc.ok || calls != 1 {
				t.Fatal("incorrect delivery result or unexpected extra request")
			}
		})
	}
}
