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
		label string
	}{
		{"2h", true, 2 * time.Hour, "2h"},
		{"30m", true, 30 * time.Minute, "30m"},
		{"1d", true, 24 * time.Hour, "1d"},
		{"1д", true, 24 * time.Hour, "1д"},
		{"1d2h30m", true, 24*time.Hour + 2*time.Hour + 30*time.Minute, "1d 2h 30m"},
		{"1Д 2Ч 30М", true, 24*time.Hour + 2*time.Hour + 30*time.Minute, "1Д 2Ч 30М"},
		{"4h 40m", true, 4*time.Hour + 40*time.Minute, "4h 40m"},
		{"2д 3h 47м", true, 2*24*time.Hour + 3*time.Hour + 47*time.Minute, "2д 3h 47м"},
		{"", false, 0, ""},
		{"abc", false, 0, "abc"},
		{"0", false, 0, "0"},
		{"999999999d", false, 0, "999999999d"},
	} {
		got := Parse(tc.raw)
		if got.Valid != tc.valid || got.Duration != tc.want {
			t.Errorf("Parse(%q) = %+v, want valid=%v duration=%v", tc.raw, got, tc.valid, tc.want)
		}
		if got.Raw != tc.label {
			t.Errorf("Parse(%q).Raw = %q, want %q", tc.raw, got.Raw, tc.label)
		}
		if tc.valid && got.Until(now) == nil {
			t.Errorf("Parse(%q).Until returned nil", tc.raw)
		}
		if !tc.valid && got.Until(now) != nil {
			t.Errorf("Parse(%q).Until must be nil (forever)", tc.raw)
		}
	}
}

func TestTakeLeft(t *testing.T) {
	for _, tc := range []struct {
		args     []string
		duration string
		reason   string
	}{
		{[]string{"4h", "40m", "spam", "из-за", "рекламы"}, "4h 40m", "spam из-за рекламы"},
		{[]string{"2д", "3h", "47м", "флуд"}, "2д 3h 47м", "флуд"},
		{[]string{"1d2h30m", "причина"}, "1d2h30m", "причина"},
		{[]string{"spam"}, "", "spam"},
		{nil, "", ""},
	} {
		d, r := TakeLeft(tc.args)
		if d != tc.duration || r != tc.reason {
			t.Errorf("TakeLeft(%v) = (%q, %q), want (%q, %q)", tc.args, d, r, tc.duration, tc.reason)
		}
	}
}
