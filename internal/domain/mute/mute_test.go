package mute

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		raw   string
		valid bool
		want  time.Duration
	}{
		{"2h", true, 2 * time.Hour},
		{"30m", true, 30 * time.Minute},
		{"1d", true, 24 * time.Hour},
		{"1д", true, 24 * time.Hour},
		{"1d2h30m", true, 24*time.Hour + 2*time.Hour + 30*time.Minute},
		{"1Д 2Ч 30М", true, 24*time.Hour + 2*time.Hour + 30*time.Minute},
		{"", false, 0},
		{"abc", false, 0},
		{"0", false, 0},
		{"999999999d", false, 0},
	} {
		got := Parse(tc.raw)
		if got.Valid != tc.valid || got.Duration != tc.want {
			t.Errorf("Parse(%q) = %+v, want valid=%v duration=%v", tc.raw, got, tc.valid, tc.want)
		}
		if tc.valid && got.Until(now) == nil {
			t.Errorf("Parse(%q).Until returned nil", tc.raw)
		}
		if !tc.valid && got.Until(now) != nil {
			t.Errorf("Parse(%q).Until must be nil (forever)", tc.raw)
		}
	}
}
