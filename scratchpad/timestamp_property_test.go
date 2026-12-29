package scratchpad

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func FuzzTimestampIDFromTime(f *testing.F) {
	for _, ns := range []int64{-1, 0, 999, 1000, 1001, 999999999, 1000000000} {
		f.Add(ns)
	}
	// An explicit offset catches accidental conversion to UTC.
	midnight := time.Date(2025, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+05:30", 5*3600+30*60))
	f.Fuzz(func(t *testing.T, ns int64) {
		at := midnight.Add(time.Duration(ns))
		want := strings.Replace(at.Format("150405.000000"), ".", "", 1)
		id := NewTimestampIDFromTime(at)
		if id.String() != want || id.DisplayTime() != at.Format("15:04") {
			t.Fatalf("time %v: got %q (%s), want %q (%s)", at, id, id.DisplayTime(), want, at.Format("15:04"))
		}
		if parsed, err := ParseTimestampID(id.String()); err != nil || parsed != id {
			t.Fatalf("ParseTimestampID(%q) = %q, %v", id, parsed, err)
		}
	})
}

func FuzzParseTimestampID(f *testing.F) {
	for _, raw := range []string{"235959999999", "235960000000", "000000000１"} {
		f.Add(raw)
	}
	valid := regexp.MustCompile(`^([01][0-9]|2[0-3])([0-5][0-9]){2}[0-9]{6}$`)
	f.Fuzz(func(t *testing.T, raw string) {
		id, err := ParseTimestampID(raw)
		if (err == nil) != valid.MatchString(raw) || (err == nil && id.String() != raw) {
			t.Fatalf("ParseTimestampID(%q) = %q, %v", raw, id, err)
		}
	})
}

func TestTimestampIDPropertyRejectNonDigitsAtEveryPosition(t *testing.T) {
	const valid = "000000000000"
	for i := range valid {
		for _, replacement := range []string{"+", "-", "x", "１"} {
			raw := valid[:i] + replacement + valid[i+1:]
			if id, err := ParseTimestampID(raw); err == nil {
				t.Fatalf("ParseTimestampID(%q) accepted %q at position %d as %q", raw, replacement, i, id)
			}
		}
	}
}
