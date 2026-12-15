package main

import "testing"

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
