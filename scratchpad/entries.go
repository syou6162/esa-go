package scratchpad

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	anchorTag   = `<a id="(\d+)" href="#\d+">`
	entryAnchor = anchorTag + `[^<]+</a> `
)

var (
	anchorRE        = regexp.MustCompile(`(?s)^` + entryAnchor + `(.*)`)
	embeddedEntryRE = regexp.MustCompile(`\n` + entryAnchor)
	lineAnchorRE    = regexp.MustCompile(`(?m)^` + anchorTag)
	tableCellRE     = regexp.MustCompile(`^:?-+:?$`)
)

// Entries is a collection of scratchpad entries.
type Entries []Entry

func normalizeLineEndings(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// ParseEntries parses Markdown entries, normalizing CRLF and CR to LF.
// Duplicate timestamps or ambiguous entry boundaries fail the entire parse.
func ParseEntries(bodyMD string) (Entries, error) {
	normalized := normalizeLineEndings(bodyMD)
	firstBlock := make(map[TimestampID]int)
	var entries Entries
	for i, block := range entryBlocks(normalized) {
		trimmed := strings.TrimLeft(block, "\n")
		if strings.HasSuffix(trimmed, "\n") {
			trimmed = trimmed[:len(trimmed)-1]
		}
		if trimmed == "" {
			continue
		}
		matches := anchorRE.FindStringSubmatch(trimmed)
		if matches == nil {
			return nil, fmt.Errorf("malformed scratchpad entry at block %d: does not match anchor format", i+1)
		}
		timestampID, err := ParseTimestampID(matches[1])
		if err != nil {
			return nil, fmt.Errorf("malformed scratchpad entry at block %d: invalid timestamp ID: %w", i+1, err)
		}
		if hasAmbiguousAnchor(matches[2]) {
			return nil, fmt.Errorf("malformed scratchpad entry at block %d: anchor without entry separator", i+1)
		}
		if previous, ok := firstBlock[timestampID]; ok {
			return nil, fmt.Errorf("malformed scratchpad entry at block %d: duplicate timestamp ID %s from block %d", i+1, timestampID, previous)
		}
		firstBlock[timestampID] = i + 1
		entries = append(entries, Entry{TimestampID: timestampID, Text: matches[2]})
	}
	return entries, nil
}

// Only a Markdown delimiter row may start with "---" without starting a
// new block. A pipe in a note or in the next entry's text is not sufficient.
func isEntrySeparator(line string) bool {
	if !strings.HasPrefix(line, "---") {
		return false
	}
	if !strings.Contains(line, "|") {
		return true
	}
	row := strings.TrimSuffix(strings.TrimRight(line, " \t\n"), "|")
	for cell := range strings.SplitSeq(row, "|") {
		if !tableCellRE.MatchString(strings.Trim(cell, " \t")) {
			return true
		}
	}
	return false
}

// A second entry at the start of a line may have lost its separator.
// The first line of text is inline after the entry's own anchor.
func hasAmbiguousAnchor(text string) bool {
	for _, match := range embeddedEntryRE.FindAllStringSubmatch(text, -1) {
		if len(match[1]) == 12 {
			return true
		}
	}
	// A table delimiter may itself be a damaged separator. In that case
	// even an incomplete line-start anchor is ambiguous.
	_, rest, found := strings.Cut(text, "\n---")
	return found && lineAnchorRE.MatchString(rest)
}

// entryBlocks splits on "\n---" except inside table rows. Preserve other
// suffixes so malformed blocks still fail parsing.
func entryBlocks(body string) []string {
	var blocks []string
	start, pos := 0, 0
	for line := range strings.Lines(body) {
		if pos > 0 && isEntrySeparator(line) {
			blocks = append(blocks, body[start:pos-1]) // exclude the preceding LF
			start = pos + len("---")
		}
		pos += len(line)
	}
	return append(blocks, body[start:])
}

// Body serializes entries newest-first with a trailing separator per entry.
func (e Entries) Body() string {
	if len(e) == 0 {
		return ""
	}
	sorted := e.Sorted()
	parts := make([]string, len(sorted))
	for i, entry := range sorted {
		separator := "\n\n---"
		if strings.HasSuffix(entry.Text, "\r") {
			// Complete the text's final CRLF before appending the separator.
			separator = "\n" + separator
		}
		parts[i] = entry.Body() + separator
	}
	return strings.Join(parts, "\n\n")
}

// Sorted returns a descending TimestampID copy without changing the receiver.
func (e Entries) Sorted() Entries {
	if len(e) == 0 {
		return Entries{}
	}
	result := make(Entries, len(e))
	copy(result, e)
	sort.Slice(result, func(i, j int) bool {
		return result[i].TimestampID.value > result[j].TimestampID.value
	})
	return result
}

// Find returns the first entry with ts.
func (e Entries) Find(ts TimestampID) (Entry, bool) {
	for _, entry := range e {
		if entry.IsSameTimestampID(ts) {
			return entry, true
		}
	}
	return Entry{}, false
}

// FindBy returns the first entry for which match returns true.
func (e Entries) FindBy(match func(Entry) bool) (Entry, bool) {
	if match == nil {
		return Entry{}, false
	}
	for _, entry := range e {
		if match(entry) {
			return entry, true
		}
	}
	return Entry{}, false
}

// Add inserts or replaces an entry in a descending receiver.
//
// The receiver must already be sorted descending; call Sorted first when its
// order is not guaranteed.
func (e Entries) Add(entry Entry) Entries {
	for i, existing := range e {
		if existing.IsSameTimestamp(entry) {
			result := make(Entries, len(e))
			copy(result, e)
			result[i] = entry
			return result
		}
		if existing.TimestampID.value < entry.TimestampID.value {
			result := make(Entries, len(e)+1)
			copy(result, e[:i])
			result[i] = entry
			copy(result[i+1:], e[i:])
			return result
		}
	}
	result := make(Entries, len(e)+1)
	copy(result, e)
	result[len(e)] = entry
	return result
}

// Update replaces a matching entry and returns a new collection.
func (e Entries) Update(entry Entry) Entries {
	for i, existing := range e {
		if existing.IsSameTimestamp(entry) {
			result := make(Entries, len(e))
			copy(result, e)
			result[i] = entry
			return result
		}
	}
	result := make(Entries, len(e))
	copy(result, e)
	return result
}

// Delete removes matching timestamps and returns a new collection.
func (e Entries) Delete(ts TimestampID) Entries {
	result := make(Entries, 0, len(e))
	for _, existing := range e {
		if !existing.IsSameTimestampID(ts) {
			result = append(result, existing)
		}
	}
	return result
}

// MakeUniqueTimestamp returns an unused timestamp, trying the smallest
// increment up to 999999 candidates. Invalid candidates are skipped.
func (e Entries) MakeUniqueTimestamp(ts TimestampID) (TimestampID, error) {
	used := func(candidate TimestampID) bool {
		for _, entry := range e {
			if entry.IsSameTimestampID(candidate) {
				return true
			}
		}
		return false
	}
	if !used(ts) {
		return ts, nil
	}
	base, err := strconv.ParseUint(ts.String(), 10, 64)
	if err != nil {
		return TimestampID{}, fmt.Errorf("parse timestamp ID %q: %w", ts.String(), err)
	}
	for offset := uint64(1); offset <= 999999; offset++ {
		candidateStr := fmt.Sprintf("%012d", base+offset)
		candidate, err := ParseTimestampID(candidateStr)
		if err != nil {
			continue
		}
		if !used(candidate) {
			return candidate, nil
		}
	}
	return TimestampID{}, fmt.Errorf("no unique timestamp found within search limit for %q", ts.String())
}
