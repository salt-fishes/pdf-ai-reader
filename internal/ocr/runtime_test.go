package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checksumHash = "89186c9f8c38d4a978d239af49f9be29e2e96b3b80ae2d38063cf6d34bf42202"

func TestParseChecksum(t *testing.T) {
	text := strings.Join([]string{
		checksumHash + "  wenshu-v0.3.1-win-x64.zip",
		strings.Repeat("a", 64) + " *wenshu-ocr-v0.3.1-win-x64.zip",
		"",
		"not a checksum line",
	}, "\n")
	if got := parseChecksum(text, "wenshu-ocr-v0.3.1-win-x64.zip"); got != strings.Repeat("a", 64) {
		t.Fatalf("match = %q", got)
	}
	if got := parseChecksum(text, "wenshu-v0.3.1-win-x64.zip"); got != checksumHash {
		t.Fatalf("plain match = %q", got)
	}
	if got := parseChecksum(text, "missing.zip"); got != "" {
		t.Fatalf("missing = %q", got)
	}
	if got := parseChecksum("deadbeef  model.zip", "model.zip"); got != "" {
		t.Fatalf("malformed = %q", got)
	}
	if got := parseChecksum("", "model.zip"); got != "" {
		t.Fatalf("empty = %q", got)
	}
}

func TestRuntimeMarkerAcceptable(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"current", `{"format":1,"packVersion":"0.8.0"}`, true},
		{"legacy", `{"version":"0.7.3","installedAt":"2026-01-01"}`, true},
		{"future", `{"format":2}`, false},
		{"string format", `{"format":"1"}`, false},
		{"empty", `{}`, false},
		{"empty version", `{"version":""}`, false},
		{"scalar", `"0.7.3"`, false},
		{"null", `null`, false},
		{"malformed", `{`, false},
	}
	for _, tc := range cases {
		if got := runtimeMarkerAcceptable([]byte(tc.raw)); got != tc.want {
			t.Errorf("%s: markerAcceptable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSHA256File(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "payload.bin")
	if err := os.WriteFile(file, []byte("paper reader"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := sha256File(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != "6b3b7c8ed1b7849467991f1f9071320330f2881dc69c579d982f6b6c00750be8" {
		t.Fatalf("sha256 = %q", got)
	}
}

func TestFileComplete(t *testing.T) {
	file := fileSpec{Bytes: 10_000, Exact: true, Tolerant: true}
	if fileComplete(file, 1023) || fileComplete(file, 8999) || !fileComplete(file, 9000) || !fileComplete(file, 10_000) {
		t.Fatal("regular exact tolerant file check failed")
	}
	inexact := fileSpec{Bytes: 1_000_000}
	if fileComplete(inexact, 1023) || !fileComplete(inexact, 1024) || !fileComplete(inexact, 10_000_000) {
		t.Fatal("inexact file check failed")
	}
}
