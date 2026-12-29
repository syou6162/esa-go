package scratchpad

import (
	"strings"
	"testing"
)

func TestEntriesParseSerializeRoundTrip(t *testing.T) {
	original := Entries{
		{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "new\nline"},
		{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "old  "},
	}
	body := original.Body()
	parsed, err := ParseEntries(body)
	if err != nil {
		t.Fatalf("ParseEntries() error = %v", err)
	}
	if len(parsed) != 2 || parsed[0].TimestampID.String() != "153000000000" || parsed[1].Text != "old  " {
		t.Fatalf("parsed = %#v", parsed)
	}
	if parsed.Body() != body {
		t.Fatalf("round trip changed body:\n%s\n---\n%s", body, parsed.Body())
	}
}

func TestParseEntriesNormalizesLineEndingsAndRejectsMalformedBlocks(t *testing.T) {
	body := "<a id=\"153000000000\" href=\"#153000000000\">15:30</a> one\r\r---\r\r<a id=\"150000000000\" href=\"#150000000000\">15:00</a> two\r\n\r\n---"
	entries, err := ParseEntries(body)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ParseEntries() = %#v, %v", entries, err)
	}
	if entries[0].Text != "one" || entries[1].Text != "two" {
		t.Fatalf("entries = %#v", entries)
	}
	_, err = ParseEntries("not an entry")
	if err == nil || !strings.Contains(err.Error(), "block 1") {
		t.Fatalf("malformed error = %v", err)
	}
	_, err = ParseEntries(`<a id="250000000000" href="#250000000000">25:00</a> bad`)
	if err == nil {
		t.Fatal("invalid timestamp unexpectedly parsed")
	}
	entries, err = ParseEntries(`<a id="153000000000" href="#150000000001">15:30</a> mismatched`)
	if err != nil || len(entries) != 1 || entries[0].TimestampID.String() != "153000000000" {
		t.Fatalf("mismatched anchor should parse: %#v, %v", entries, err)
	}
}

func TestParseEntriesEmpty(t *testing.T) {
	entries, err := ParseEntries("")
	if err != nil {
		t.Fatalf("ParseEntries() error = %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("len(entries) = %d, want 0", len(entries))
	}
}

func TestParseEntriesPreservesTrailingNewline(t *testing.T) {
	entries := Entries{{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "テスト\n"}}
	parsed, err := ParseEntries(entries.Body())
	if err != nil {
		t.Fatalf("ParseEntries() error = %v", err)
	}
	if len(parsed) != 1 || parsed[0].Text != "テスト\n" {
		t.Fatalf("parsed = %#v, want trailing newline preserved", parsed)
	}
}
