package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHiddenTestWindow(t *testing.T) {
	t.Setenv("WENSHU_E2E_HIDDEN", "")
	if hiddenTestWindow() {
		t.Error("hiddenTestWindow() should default to false")
	}
	t.Setenv("WENSHU_E2E_HIDDEN", "1")
	if !hiddenTestWindow() {
		t.Error("hiddenTestWindow() should be true when WENSHU_E2E_HIDDEN=1")
	}
}

func TestReleaseVersionComparison(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"0.15.0", "0.15.1", true},
		{"0.15.0", "0.16.0", true},
		{"0.15.0", "1.0.0", true},
		{"v0.15.0", "0.15.0", false},
		{"0.15.0", "0.15.0-rc.1", false},
		{"0.15.0-rc.1", "0.15.0", true},
		{"0.15.0-rc.1", "0.15.0-rc.2", true},
		{"0.15.0-rc.2", "0.15.0-rc.10", true},
		{"0.15.0-rc.10", "0.15.0-rc.2", false},
		{"dev", "0.16.0", false},
	}
	for _, tc := range cases {
		if got := isNewerRelease(tc.current, tc.latest); got != tc.want {
			t.Errorf("isNewerRelease(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
	if _, ok := parseReleaseVersion("latest"); ok {
		t.Error("invalid tag parsed")
	}
}

func TestComparePrereleaseNumericOrdering(t *testing.T) {
	if comparePrerelease([]string{"rc", "10"}, []string{"rc", "2"}) <= 0 {
		t.Error("rc.10 should sort after rc.2")
	}
	if comparePrerelease([]string{"alpha"}, []string{"alpha", "1"}) >= 0 {
		t.Error("shorter prerelease should sort first")
	}
	if comparePrerelease(nil, []string{"rc"}) <= 0 {
		t.Error("release should sort after prerelease")
	}
}

func TestCheckForUpdatesUsesOverrideURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "wenshu" {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v9.9.9",
			"html_url": "https://example.com/releases/v9.9.9",
			"body": "test release",
			"published_at": "2026-12-01T00:00:00Z"
		}`))
	}))
	defer server.Close()
	t.Setenv("WENSHU_RELEASES_API_URL", server.URL)
	info, err := (&Desktop{}).CheckForUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if info.Latest != "9.9.9" || !info.HasUpdate || info.URL != "https://example.com/releases/v9.9.9" {
		t.Fatalf("update info = %+v", info)
	}
	if info.Notes != "test release" || info.PublishedAt != "2026-12-01T00:00:00Z" {
		t.Fatalf("update metadata = %+v", info)
	}
	if info.Current == "" {
		t.Fatal("current version is empty")
	}
}
