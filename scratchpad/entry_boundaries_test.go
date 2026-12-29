package scratchpad

import (
	"errors"
	"strings"
	"testing"
)

func TestMissingSeparatorCannotHideEntry(t *testing.T) {
	first := Entry{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "作業"}
	second := Entry{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "残すメモ"}
	for _, newline := range []string{"\n", "\r\n", "\r"} {
		for _, gap := range []string{"\n", "\n\n\n\n", "\n\n--\n\n", "\n\n ---\n\n", "\n<a id=\"42\" href=\"#42\">注</a> 補足\n"} {
			gap = strings.ReplaceAll(gap, "\n", newline)
			text := first.Text + gap + second.Body()
			var validationErr *ValidationError
			if _, err := ParsePostText(text); !errors.As(err, &validationErr) {
				t.Errorf("gap %q: ParsePostText error = %v, want *ValidationError", gap, err)
			}
			body := first.WithText(text).Body() + newline + newline + "---"
			if got, err := ParseEntries(body); err == nil || got != nil {
				t.Errorf("gap %q: ParseEntries = %#v, %v, want no entries and an error", gap, got, err)
			}
		}
	}
}

func TestAnchorExamplesInEntryText(t *testing.T) {
	example := Entry{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "見本"}
	for _, text := range []string{
		example.Body(),
		"本文\n書式例 " + example.Body(),
		"本文\n" + example.AnchorHTML(),
		"本文\n" + `<a id="42" href="#42">注</a> 補足`,
	} {
		if _, err := ParsePostText(text); err != nil {
			t.Fatalf("anchor example %q rejected: %v", text, err)
		}
		checkEntryRoundTrip(t, text)
	}
}

func TestParseEntriesRejectsDuplicateTimestampID(t *testing.T) {
	first := Entry{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "作業"}
	other := Entry{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "別のメモ"}
	duplicate := first.WithText("同じIDのメモ")
	const separator = "\n\n---\n\n"
	for _, tt := range []struct {
		body  string
		block string
	}{
		{first.Body() + separator + duplicate.Body(), "block 2"},
		{first.Body() + separator + other.Body() + separator + duplicate.Body(), "block 3"},
	} {
		got, err := ParseEntries(tt.body)
		if got != nil || err == nil || !strings.Contains(err.Error(), tt.block) || !strings.Contains(err.Error(), "block 1") {
			t.Errorf("duplicate at %s: got %#v, %v, want no entries and both block numbers", tt.block, got, err)
		}
	}
}
