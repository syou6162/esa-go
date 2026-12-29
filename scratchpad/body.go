package scratchpad

import (
	"fmt"
	"regexp"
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
