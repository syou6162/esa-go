package scratchpad

import (
	"slices"
	"strings"
	"testing"
)

// A table can omit the outer pipes. Its delimiter row must remain part of
// the same entry, even when the next entry follows immediately afterwards.
func TestTableInEntry(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n", "\r"} {
		text := strings.Join([]string{"項目 | 値", "--- | ---", "記録 | 1"}, newline)
		if _, err := ParsePostText(text); err != nil {
			t.Fatalf("table %q rejected: %v", text, err)
		}
		checkEntryRoundTrip(t, text)
	}
}

func TestPostTextChecksEachLine(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n", "\r"} {
		for _, next := range []string{"---", "# heading", "・ item"} {
			text := "a | b" + newline + next
			if _, err := ParsePostText(text); err == nil {
				t.Errorf("unexpectedly accepted %q", text)
			}
		}
	}
}

var testLineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func FuzzEntryRoundTrip(f *testing.F) {
	for _, text := range []string{
		"  前後の空白  \n\n", "a | b\n---|---\n1 | 2", "改行\r", "\r\n\t", "a | b\r---",
		"本文\n- list\n12:00", "<a id=\"000000000001\" href=\"#000000000001\">00:00</a> text",
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		text, err := ParsePostText(raw)
		if _, normalizedErr := ParsePostText(testLineEndings.Replace(raw)); (err == nil) != (normalizedErr == nil) {
			t.Fatalf("line endings changed validation for %q: %v vs %v", raw, err, normalizedErr)
		}
		if err == nil {
			if text.String() != raw {
				t.Fatalf("validation changed %q to %q", raw, text)
			}
			checkEntryRoundTrip(t, text.String())
		}
	})
}

func checkEntryRoundTrip(t *testing.T, text string) {
	t.Helper()
	older := Entry{TimestampID: mustParseTimestampID(t, "000000000000"), Text: "unchanged"}
	newer := Entry{TimestampID: mustParseTimestampID(t, "235959999999"), Text: text}
	input := Entries{older, newer}
	body := input.Body()
	if !slices.Equal(input, Entries{older, newer}) {
		t.Fatal("Body modified its receiver")
	}
	got, err := ParseEntries(body)
	if err != nil {
		t.Fatalf("ParseEntries after saving %q: %v", text, err)
	}
	newer.Text = testLineEndings.Replace(text)
	want := Entries{newer, older}
	if !slices.Equal(got, want) {
		t.Fatalf("round trip of %q: got %#v, want %#v", text, got, want)
	}
	if got.Body() != testLineEndings.Replace(body) {
		t.Fatal("re-serializing parsed entries changed the body")
	}
}

func TestLeadingSeparatorWithoutAnchor(t *testing.T) {
	if _, err := ParseEntries("---"); err == nil {
		t.Fatal("accepted an unanchored first block")
	}
}

func TestMalformedBlockAfterTable(t *testing.T) {
	first := Entry{TimestampID: mustParseTimestampID(t, "110000000000"), Text: "a | b\n---|---\n1 | 2"}
	for _, bad := range []string{"garbage", "\n\nnot an entry", "\n\n" + `<a id="240000000000" href="#240000000000">24:00</a> invalid`} {
		got, err := ParseEntries(Entries{first}.Body() + bad)
		if err == nil || !strings.Contains(err.Error(), "block 2") || got != nil {
			t.Errorf("ParseEntries with %q: got %#v, %v, want no partial entries and error at block 2", bad, got, err)
		}
	}
}
