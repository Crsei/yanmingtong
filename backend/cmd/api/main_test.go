package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestForwardedLoginAddress(t *testing.T) {
	for _, test := range []struct {
		name, peer string
		forwarded  []string
		want       string
	}{
		{"gateway", "192.0.2.1:3000", []string{"2001:db8::42"}, "[2001:db8::42]:0"},
		{"untrusted peer", "192.0.2.99:3000", []string{"198.51.100.77"}, "192.0.2.99:3000"},
		{"ambiguous forwarding", "192.0.2.1:3000", []string{"198.51.100.1", "198.51.100.2"}, "192.0.2.1:3000"},
		{"invalid header", "192.0.2.1:3000", []string{"not an address"}, "192.0.2.1:3000"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/sessions", nil)
			r.RemoteAddr = test.peer
			r.Header["X-Real-Ip"] = test.forwarded
			h := forwardedClient(http.HandlerFunc(func(_ http.ResponseWriter, got *http.Request) {
				if got.RemoteAddr != test.want {
					t.Errorf("rate-limit peer %q; want %q", got.RemoteAddr, test.want)
				}
			}), netip.MustParseAddr("192.0.2.1"))
			h.ServeHTTP(httptest.NewRecorder(), r)
		})
	}
}
