package scratchpad

import (
	"errors"
	"testing"
)

func TestEntriesSortedAndBodyAreNonMutating(t *testing.T) {
	entries := Entries{
		{TimestampID: mustParseTimestampID(t, "100000000000")},
		{TimestampID: mustParseTimestampID(t, "230000000000")},
		{TimestampID: mustParseTimestampID(t, "200000000000")},
	}
	sorted := entries.Sorted()
	if sorted[0].ID() != "230000000000" || entries[0].ID() != "100000000000" {
		t.Fatalf("sorted = %#v, entries = %#v", sorted, entries)
	}
	if (Entries{}).Body() != "" {
		t.Fatal("empty Body() is not empty")
	}
}

func TestEntriesFindAndFindBy(t *testing.T) {
	entries := Entries{{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "one"}, {TimestampID: mustParseTimestampID(t, "160000000000"), Text: "two"}}
	found, ok := entries.Find(mustParseTimestampID(t, "160000000000"))
	if !ok || found.Text != "two" {
		t.Fatalf("Find() = %#v, %v", found, ok)
	}
	found, ok = entries.FindBy(func(entry Entry) bool { return entry.Text == "one" })
	if !ok || found.ID() != "153000000000" {
		t.Fatalf("FindBy() = %#v, %v", found, ok)
	}
	if _, ok := entries.FindBy(nil); ok {
		t.Fatal("FindBy(nil) unexpectedly found an entry")
	}
}

func TestEntriesFindAndFindByReturnFirstDuplicate(t *testing.T) {
	entries := Entries{
		{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "first"},
		{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "second"},
	}
	found, ok := entries.Find(mustParseTimestampID(t, "153000000000"))
	if !ok || found.Text != "first" {
		t.Fatalf("Find() = %#v, %v; want first duplicate", found, ok)
	}
	found, ok = entries.FindBy(func(entry Entry) bool {
		return entry.TimestampID == mustParseTimestampID(t, "153000000000")
	})
	if !ok || found.Text != "first" {
		t.Fatalf("FindBy() = %#v, %v; want first duplicate", found, ok)
	}
}

func TestEntriesAddUpdateDeleteCopy(t *testing.T) {
	entries := Entries{{TimestampID: mustParseTimestampID(t, "160000000000"), Text: "new"}, {TimestampID: mustParseTimestampID(t, "150000000000"), Text: "old"}}
	added := entries.Add(Entry{TimestampID: mustParseTimestampID(t, "155000000000"), Text: "middle"})
	if added[1].ID() != "155000000000" || len(entries) != 2 {
		t.Fatalf("Add() = %#v, original = %#v", added, entries)
	}
	replaced := entries.Add(Entry{TimestampID: mustParseTimestampID(t, "160000000000"), Text: "updated"})
	if replaced[0].Text != "updated" || &replaced[0] == &entries[0] {
		t.Fatalf("replacement = %#v", replaced)
	}
	updated := entries.Update(Entry{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "changed"})
	if updated[1].Text != "changed" || entries[1].Text != "old" {
		t.Fatalf("Update() = %#v, original = %#v", updated, entries)
	}
	noUpdate := entries.Update(Entry{TimestampID: mustParseTimestampID(t, "170000000000")})
	noUpdate[0].Text = "mutated"
	if entries[0].Text != "new" {
		t.Fatal("Update() shared backing array")
	}
	deleted := entries.Delete(mustParseTimestampID(t, "160000000000"))
	if len(deleted) != 1 || deleted[0].ID() != "150000000000" || len(entries) != 2 {
		t.Fatalf("Delete() = %#v, original = %#v", deleted, entries)
	}
	noDelete := entries.Delete(mustParseTimestampID(t, "170000000000"))
	noDelete[0].Text = "mutated"
	if entries[0].Text != "new" {
		t.Fatal("Delete() shared backing array")
	}
}

func TestEntriesAddAtBothEnds(t *testing.T) {
	entries := Entries{
		{TimestampID: mustParseTimestampID(t, "153000000000"), Text: "middle"},
		{TimestampID: mustParseTimestampID(t, "150000000000"), Text: "old"},
	}
	newest := entries.Add(Entry{TimestampID: mustParseTimestampID(t, "160000000000"), Text: "new"})
	if newest[0].ID() != "160000000000" {
		t.Fatalf("newest insertion = %#v, want new entry first", newest)
	}
	oldest := entries.Add(Entry{TimestampID: mustParseTimestampID(t, "140000000000"), Text: "oldest"})
	if oldest[len(oldest)-1].ID() != "140000000000" {
		t.Fatalf("oldest insertion = %#v, want new entry last", oldest)
	}
}

func TestEntriesDeleteDuplicateAndLast(t *testing.T) {
	duplicateID := mustParseTimestampID(t, "153000000000")
	entries := Entries{
		{TimestampID: duplicateID, Text: "first"},
		{TimestampID: mustParseTimestampID(t, "160000000000"), Text: "keep"},
		{TimestampID: duplicateID, Text: "second"},
	}
	deleted := entries.Delete(duplicateID)
	if len(deleted) != 1 || deleted[0].Text != "keep" {
		t.Fatalf("Delete() = %#v, want only non-duplicate entry", deleted)
	}

	only := Entries{{TimestampID: duplicateID, Text: "only"}}
	if got := only.Delete(duplicateID).Body(); got != "" {
		t.Fatalf("Body() after deleting last entry = %q, want empty", got)
	}
}

func TestEntryNotFoundError(t *testing.T) {
	err := &EntryNotFoundError{TimestampID: mustParseTimestampID(t, "153000000000")}
	if !errors.Is(err, ErrEntryNotFound) {
		t.Fatal("EntryNotFoundError does not unwrap to ErrEntryNotFound")
	}
}
