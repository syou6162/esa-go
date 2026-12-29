package scratchpad

import "sort"

// Entries is a collection of scratchpad entries.
type Entries []Entry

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
