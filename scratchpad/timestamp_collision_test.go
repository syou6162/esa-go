package scratchpad

import (
	"errors"
	"math/bits"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestMakeUniqueTimestamp(t *testing.T) {
	entries := Entries{{TimestampID: mustParseTimestampID(t, "153000000000")}, {TimestampID: mustParseTimestampID(t, "153000000001")}}
	got, err := entries.MakeUniqueTimestamp(mustParseTimestampID(t, "153000000000"))
	if err != nil || got.String() != "153000000002" {
		t.Fatalf("MakeUniqueTimestamp() = %q, %v", got.String(), err)
	}
	entries = Entries{{TimestampID: mustParseTimestampID(t, "235959999999")}}
	_, err = entries.MakeUniqueTimestamp(mustParseTimestampID(t, "235959999999"))
	if err == nil {
		t.Fatal("exhausted timestamp candidates unexpectedly succeeded")
	}
	invalid := TimestampID{value: "not-a-number"}
	_, err = (Entries{{TimestampID: invalid}}).MakeUniqueTimestamp(invalid)
	if err == nil {
		t.Fatal("invalid colliding timestamp unexpectedly succeeded")
	}
}

func TestMakeUniqueTimestampWithoutConflict(t *testing.T) {
	entries := Entries{{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "existing"}}
	got, err := entries.MakeUniqueTimestamp(mustParseTimestampID(t, "160000000000"))
	if err != nil {
		t.Fatalf("MakeUniqueTimestamp() error = %v", err)
	}
	if got.String() != "160000000000" {
		t.Fatalf("MakeUniqueTimestamp() = %q, want original timestamp", got.String())
	}
}

func TestMakeUniqueTimestampMinuteBoundary(t *testing.T) {
	// IDs advance numerically. The next minute is outside the search window.
	last := mustParseTimestampID(t, "123459999999")
	if got, err := (Entries{{TimestampID: last}}).MakeUniqueTimestamp(last); err == nil || !got.IsZero() {
		t.Fatalf("collision at end of minute: got %q, %v, want zero ID and error", got, err)
	}
}

func TestMakeUniqueTimestampUnset(t *testing.T) {
	var unset TimestampID
	if got, err := (Entries{}).MakeUniqueTimestamp(unset); err != nil || !got.IsZero() {
		t.Fatalf("unused zero ID: got %q, %v", got, err)
	}
	got, err := (Entries{{}}).MakeUniqueTimestamp(unset)
	if !got.IsZero() || !errors.Is(err, strconv.ErrSyntax) {
		t.Fatalf("occupied zero ID: got %q, %v, want zero ID and syntax error", got, err)
	}
}

func TestMakeUniqueTimestampUnsorted(t *testing.T) {
	// Include older, distant, and duplicate entries around a gap in the run.
	var entries Entries
	for _, raw := range []string{
		"153000000003", "145900000000", "153000000000", "153000000005",
		"153000000001", "170000000000", "153000000002", "153000000001",
	} {
		entries = append(entries, Entry{TimestampID: mustParseTimestampID(t, raw)})
	}
	before := slices.Clone(entries)
	got, err := entries.MakeUniqueTimestamp(mustParseTimestampID(t, "153000000000"))
	if err != nil || got.String() != "153000000004" || !slices.Equal(entries, before) {
		t.Fatalf("got %q, %v, entries %v, want first gap and unchanged entries", got, err, entries)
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

func TestOccupiedOffsetsIncludesLastCandidate(t *testing.T) {
	// Use a small window to exercise a fully occupied range without
	// constructing a million entries in the regular test suite.
	start := mustParseTimestampID(t, "123458999998")
	entries := Entries{
		{TimestampID: mustParseTimestampID(t, "123459000001")}, // one past the limit
		{TimestampID: mustParseTimestampID(t, "123459000000")},
		{TimestampID: start},
		{TimestampID: mustParseTimestampID(t, "123458999999")},
	}
	got := entries.occupiedOffsets(start, 123458999998, 2)
	if !slices.Equal(got, []bool{false, true, true}) {
		t.Fatalf("occupied offsets = %v, want only offsets 1 and 2", got)
	}
}
