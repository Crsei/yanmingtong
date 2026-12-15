package main

import (
	"os"
	"strings"
	"testing"

	"yanmingtong/backend/internal/identity"
)

func TestBootstrapRejectsExtraArgumentsBeforeIssuingCode(t *testing.T) {
	for _, arg := range []string{"--fixture", "--identifier=ADMIN", "--role=director", "--reason=setup", "--", "extra"} {
		err := run(t.Context(), []string{"bootstrap", arg})
		if err == nil || !strings.Contains(err.Error(), "accepts no arguments") {
			t.Fatalf("bootstrap did not reject %q before terminal or database access", arg)
		}
	}
}

func TestBootstrapRejectsRedirectionAndNonTerminalDevices(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if terminal(r) || terminal(w) || terminal(null) {
		t.Fatal("bootstrap could issue a code without an interactive terminal")
	}
}

func TestFixtureBypassIsRestrictedToTheIsolatedRoster(t *testing.T) {
	t.Setenv("DATABASE_URL", "test-only")
	t.Setenv("B0_TEST_DATABASE_URL", "")
	t.Setenv("APP_ORIGIN", "")
	t.Setenv("APP_ALLOW_LOCAL_HTTP", "")
	g := identity.GrantSpec{Department: "PREVIEW", MajorCode: "PREVIEW-STUDY"}
	const previewID = "YMT-ADMIN-A1B2C3"
	if fixtureAllowed("provision", previewID, g) || fixtureAllowed("reset", previewID, g) {
		t.Fatal("a preview-shaped identifier bypassed an ordinary deployment")
	}
	t.Setenv("B0_TEST_DATABASE_URL", "test-only")
	if !fixtureAllowed("provision", "E2E-SALES-01234567", g) || fixtureAllowed("provision", "STAFF-001", g) || fixtureAllowed("reset", "E2E-SALES-01234567", g) {
		t.Fatal("the acceptance exemption must only cover initial fixture creation")
	}
	t.Setenv("B0_TEST_DATABASE_URL", "")
	t.Setenv("APP_ORIGIN", "http://localhost:8080")
	t.Setenv("APP_ALLOW_LOCAL_HTTP", "true")
	if !fixtureAllowed("provision", previewID, g) || !fixtureAllowed("reset", previewID, g) || fixtureAllowed("reset", "YMT-SALES-A1B2C3", g) {
		t.Fatal("only the read-only preview administrator needs an operator-only permanent reset")
	}
	g.Department = "BUSINESS"
	if fixtureAllowed("provision", previewID, g) {
		t.Fatal("business account creation accepted the preview exemption")
	}
}

func TestPasswordInputPreservesSpacesButRemovesLineEnding(t *testing.T) {
	got, err := passwords(strings.NewReader("  no trimming here  \r\n"), 1)
	if err != nil || len(got) != 1 || got[0] != "  no trimming here  " {
		t.Fatal("CLI altered significant password bytes")
	}
}

func TestPasswordInputRejectsTruncationAndSharedFixtureCredentials(t *testing.T) {
	for _, tc := range []struct {
		input string
		count int
	}{
		{strings.Repeat("x", 1025) + "\n", 1},
		{"unexpected\nsecond line\n", 1},
		{"one\ntwo\nthree\n", 4},
		{"first\nsecond\nfirst\nfourth\n", 4},
	} {
		if _, err := passwords(strings.NewReader(tc.input), tc.count); err == nil {
			t.Fatal("ambiguous secret input accepted")
		}
	}
}
