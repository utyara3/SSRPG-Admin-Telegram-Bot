// Package mute parses moderation durations. A duration is a sequence like
// "1d2h30m" (also "д", "ч", "м"); an unparsable value means "forever", as in
// the old bot.
package mute

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxDuration keeps a typo like "999999999d" from overflowing time.Time.
const maxDuration = 366 * 24 * time.Hour

var partRE = regexp.MustCompile(`(\d+)\s*([dhmдчм])`)

// Result is the parsed duration. Valid is false for an empty or malformed
// value; callers then mute forever.
type Result struct {
	Valid    bool
	Duration time.Duration
	Raw      string
}

// Parse parses raw into a duration. Suffixes are case-insensitive and may be
// Russian or English; unrecognised parts are ignored. Composed values are
// summed. A zero/overflowing result is treated as invalid.
func Parse(raw string) Result {
	raw = strings.TrimSpace(raw)
	r := Result{Raw: raw}
	var total time.Duration
	matched := false
	for _, part := range partRE.FindAllStringSubmatch(strings.ToLower(raw), -1) {
		n, err := strconv.ParseInt(part[1], 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		var unit time.Duration
		switch part[2] {
		case "d", "д":
			unit = 24 * time.Hour
		case "h", "ч":
			unit = time.Hour
		case "m", "м":
			unit = time.Minute
		}
		if unit == 0 || n > int64(maxDuration/unit) {
			continue
		}
		total += time.Duration(n) * unit
		matched = true
	}
	if !matched || total <= 0 || total > maxDuration {
		return r
	}
	r.Valid = true
	r.Duration = total
	return r
}

// Until converts the result to an absolute time. A nil result means a
// permanent mute, which the Telegram gateway encodes as now+366 days.
func (r Result) Until(now time.Time) *time.Time {
	if !r.Valid {
		return nil
	}
	until := now.Add(r.Duration)
	return &until
}
