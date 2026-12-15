package main

import (
	"strings"
	"testing"
)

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
