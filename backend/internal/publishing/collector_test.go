package publishing

import (
	"net/netip"
	"testing"
)

func TestSourceAdmission(t *testing.T) {
	c := Collector{Hosts: "camp.example.invalid"}
	for _, u := range []string{"https://camp.example.invalid/info/", "https://camp.example.invalid/a?course=A&school=B"} {
		if !c.allowed(u) {
			t.Fatalf("canonical source rejected: %s", u)
		}
	}
	for _, u := range []string{"http://camp.example.invalid/a", "https://camp.example.invalid:8443/a", "https://camp.example.invalid@other.invalid/a", "https://user@camp.example.invalid/a", "https://camp.example.invalid.evil.invalid/info", "https://camp.example.invalid/%2e%2e/info", "https://camp.example.invalid/a%2Fb", "https://camp.example.invalid/one/../info", "https://camp.example.invalid/info#private", "https://camp.example.invalid/a?school=B&course=A", "https://127.0.0.1/a"} {
		if c.allowed(u) {
			t.Fatalf("ambiguous or unauthorized target accepted: %s", u)
		}
	}
	for _, a := range []string{"0.0.0.0", "127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.1.1", "192.0.2.100", "198.18.1.1", "224.0.0.1", "::1", "::ffff:127.0.0.1", "fc00::1", "fe80::1", "64:ff9b::7f00:1", "2002:7f00:1::1", "2001:db8::1"} {
		if routable(netip.MustParseAddr(a)) {
			t.Fatalf("nonpublic dial address accepted: %s", a)
		}
	}
}
