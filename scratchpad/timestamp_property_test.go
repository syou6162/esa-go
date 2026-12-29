package scratchpad

import (
	"math/bits"
	"regexp"
	"slices"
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

func TestMakeUniqueTimestampPropertyFirstFree(t *testing.T) {
	// Numeric ID increments agree with microseconds within these windows,
	// including the carry from second 58 to 59. None cross a minute.
	for _, clock := range []string{"00:00:00.000000", "09:59:58.999996", "23:59:59.999991"} {
		start, err := time.Parse("15:04:05.000000", clock)
		if err != nil {
			t.Fatal(err)
		}
		var ids [9]TimestampID
		for i := range ids {
			ids[i] = NewTimestampIDFromTime(start.Add(time.Duration(i) * time.Microsecond))
		}
		// Try every subset of the first eight IDs. The ninth is always free.
		for mask := range 1 << 8 {
			var entries Entries
			for i := 7; i >= 0; i-- {
				if mask&(1<<i) != 0 {
					entries = append(entries, Entry{TimestampID: ids[i]})
				}
			}
			before := slices.Clone(entries)
			want := ids[bits.TrailingZeros8(^uint8(mask))]
			got, err := entries.MakeUniqueTimestamp(ids[0])
			if err != nil || got != want {
				t.Fatalf("start %s, occupied %08b: got %q, %v, want %q", clock, mask, got, err, want)
			}
			if !slices.Equal(entries, before) {
				t.Fatalf("start %s, occupied %08b: mutated entries", clock, mask)
			}
		}
	}
}
