package scratchpad

import (
	"errors"
	"strconv"
	"testing"
)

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
