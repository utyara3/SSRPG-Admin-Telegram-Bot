// Package mute parses moderation durations. A duration is a sequence like
// "1d2h30m" (also "д", "ч", "м"), optionally split into words: "4h 40m" or
// "2д 3h 47м". An unparsable value means "forever", as in the old bot.
package mute

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxDuration keeps a typo like "999999999d" from overflowing time.Time.
const maxDuration = 366 * 24 * time.Hour

var (
	partRE  = regexp.MustCompile(`(?i)(\d+)\s*([dhmдчм])`)
	tokenRE = regexp.MustCompile(`(?i)^\d+[dhmдчм](\d+[dhmдчм])*$`)
	wordRE  = regexp.MustCompile(`(?i)^\d+[dhmдчм]$`)
)

// Result is the parsed duration. Valid is false for an empty or malformed
// value; callers then mute forever.
type Result struct {
	Valid    bool
	Duration time.Duration
	Raw      string
}

// Parse parses raw into a duration. Suffixes are case-insensitive and may be
// Russian or English; unrecognised parts are ignored. Composed values are
// summed. A zero/overflowing result is treated as invalid. Raw is normalised
// to space-separated parts ("4h 40m"), which is what gets logged.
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
	r.Raw = Normalize(raw)
	return r
}

// Normalize rewrites a duration using spaces between parts while preserving
// the original suffix spelling and case: "1d2h30m" -> "1d 2h 30m",
// "2д 3h 47м" stays as is.
func Normalize(raw string) string {
	parts := partRE.FindAllString(raw, -1)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, " ")
}

// IsToken reports whether s is a duration token ("4h", "1d2h30m", "47м").
// Moderation target parsing uses it to skip the duration when the target is
// written after it ("/mute 1d @user") and to stop before the reason text.
func IsToken(s string) bool {
	return wordRE.MatchString(s) || tokenRE.MatchString(s)
}

// TakeLeft consumes leading duration words from args (the command name must
// already be removed). It returns the raw duration and the remaining words,
// which are the moderation reason. Both "4h 40m" and "1d2h30m" are accepted;
// a glued value counts as one word.
func TakeLeft(args []string) (duration, reason string) {
	i := 0
	for i < len(args) && (wordRE.MatchString(args[i]) || tokenRE.MatchString(args[i])) {
		i++
	}
	return strings.Join(args[:i], " "), strings.Join(args[i:], " ")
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
