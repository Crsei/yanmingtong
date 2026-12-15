package identity

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity/idstore"
)

func TestEquivalentIdentifiersShareANamespaceAndKey(t *testing.T) {
	for _, tc := range []struct {
		forms []string
		want  identifier
	}{
		{[]string{"13800138000", "138-0013-8000", "+86 (138) 0013 8000", "0086 13800138000"}, identifier{"phone", "+8613800138000"}},
		{[]string{"+44 (20) 7946 0958", "00442079460958"}, identifier{"phone", "+442079460958"}},
		{[]string{" A.B+study@Example.test ", "a.b+STUDY@example.TEST"}, identifier{"email", "a.b+study@example.test"}},
		{[]string{" staff-001 ", "STAFF-001"}, identifier{"employee", "STAFF-001"}},
		{[]string{"00123"}, identifier{"employee", "00123"}},
	} {
		for _, form := range tc.forms {
			got, ok := normalize(form)
			if !ok || got != tc.want {
				t.Errorf("normalize(%q) = %#v, %v; want %#v", form, got, ok, tc.want)
			}
		}
	}
	for _, invalid := range []string{"", "operator@example.test@other.test", "operator..ops@example.test", "operator@a-.invalid", "\u017ftaff", "a\x00b", "customer <other@example.test>", "+123"} {
		if _, ok := normalize(invalid); ok {
			t.Errorf("ambiguous/malformed identifier accepted: %q", invalid)
		}
	}
}

func TestSelectionDoesNotImplicitlyCombineOrSwitchGrants(t *testing.T) {
	rows := []idstore.ActiveBindingsRow{{BindingID: "a", DepartmentID: "one", Role: "academic"}, {BindingID: "b", DepartmentID: "two", Role: "teacher"}}
	_, err := selectBinding(rows, "")
	var p *core.Problem
	if !errors.As(err, &p) || p.Status != 409 || len(p.Bindings) != 2 || p.Bindings[0].ID != "a" || p.Bindings[1].DepartmentID != "two" {
		t.Fatalf("multi-grant account must explicitly select a scoped identity: %v", err)
	}
	for _, tc := range []struct {
		rows []idstore.ActiveBindingsRow
		id   string
		want idstore.ActiveBindingsRow
	}{{rows, "b", rows[1]}, {rows[:1], "", rows[0]}} {
		got, err := selectBinding(tc.rows, tc.id)
		if err != nil || got != tc.want {
			t.Fatalf("wrong selected grant: %#v, %v", got, err)
		}
	}
	for _, grants := range [][]idstore.ActiveBindingsRow{nil, rows[:1], rows} {
		_, err := selectBinding(grants, "foreign")
		if !errors.As(err, &p) || p.Status != 403 || len(p.Bindings) != 0 {
			t.Fatalf("foreign ID selected or disclosed grants: %v", err)
		}
	}
}

func TestVerifierChecksExactPasswordAndOnlySupportedKDFParameters(t *testing.T) {
	pw := " password with spaces "
	encoded := hashPassword(pw)
	if !verifyPassword(encoded, pw) || verifyPassword(encoded, strings.TrimSpace(pw)) {
		t.Fatal("password comparison failed to preserve significant whitespace")
	}
	if verifyPassword(strings.Replace(encoded, "m=65536", "m=2147483647", 1), pw) || verifyPassword(encoded[:len(encoded)-1], pw) {
		t.Fatal("malformed or unbounded KDF parameters accepted")
	}
	if validNewPassword(strings.Repeat("知", 11)) || !validNewPassword(strings.Repeat("知", 12)) || validNewPassword(strings.Repeat("知", 342)) {
		t.Fatal("minimum must count characters; maximum must bound bytes")
	}
}

func TestCSRFProofIsNotAReusableSessionCredential(t *testing.T) {
	first := tokenMaterial{1}
	recovered, ok := parseToken(first.encode())
	if !ok || first.csrf() != recovered.csrf() {
		t.Fatal("authenticated /me cannot reproduce the session CSRF proof")
	}
	// Both look like opaque secrets. A client holding only the CSRF value
	// must not be able to look up the session's stored digest.
	proofAsCookie, ok := parseToken(first.csrf())
	if !ok || bytes.Equal(proofAsCookie.hash(), first.hash()) || first.csrf() == (tokenMaterial{2}).csrf() {
		t.Fatal("proof authenticates as a bearer or is shared between sessions")
	}
	nonCanonical := first.encode()[:42] + "B" // low unused bits set
	if _, ok := parseToken(nonCanonical); ok {
		t.Fatal("noncanonical bearer spelling accepted")
	}
}

func TestRateBudgetUsesCanonicalRemoteNetwork(t *testing.T) {
	if addressKey("192.0.2.5:1234") != addressKey("[::ffff:192.0.2.5]:9999") ||
		addressKey("[2001:db8::1]:54321") != addressKey("2001:db8::abcd") ||
		addressKey("2001:db8:0:1::1") == addressKey("2001:db8:0:2::1") {
		t.Fatal("source ports, mapped IPv4 and IPv6 privacy addresses must not split the same address budget")
	}
}
