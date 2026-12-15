package bootstrap

import "testing"

func TestOrigin(t *testing.T) {
	for _, tc := range []struct {
		origin string
		optIn  string
		wantOK bool
	}{
		{"https://portal.example.org", "", true},
		{"https://localhost:8443", "true", true},
		{"http://localhost:8080", "", false},
		{"http://localhost:8080", "true", true},
		{"http://127.0.0.1:8080", "true", false},
		{"http://0.0.0.0:8080", "true", false},
		{"http://localhost.example.org:8080", "true", false},
		{"http://user@localhost:8080", "true", false},
		{"http://localhost:8080/login", "true", false},
		{"http://localhost:8080?x=1", "true", false},
		{"http://localhost:8080#fragment", "true", false},
	} {
		t.Run(tc.origin+"/opt-in="+tc.optIn, func(t *testing.T) {
			t.Setenv("APP_ORIGIN", tc.origin)
			t.Setenv("APP_ALLOW_LOCAL_HTTP", tc.optIn)
			got, err := Origin()
			if (err == nil) != tc.wantOK || (err == nil && got != tc.origin) {
				t.Fatalf("Origin() = %q, %v; want accepted=%t", got, err, tc.wantOK)
			}
		})
	}
}
