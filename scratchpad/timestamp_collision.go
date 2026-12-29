package scratchpad

import (
	"fmt"
	"strconv"
)

// MakeUniqueTimestamp returns ts if unused, otherwise the first valid free
// ID within 999999 numeric increments. It does not carry into the next minute.
func (e Entries) MakeUniqueTimestamp(ts TimestampID) (TimestampID, error) {
	if _, found := e.Find(ts); !found {
		return ts, nil
	}
	base, err := strconv.ParseUint(ts.String(), 10, 64)
	if err != nil {
		return TimestampID{}, fmt.Errorf("parse timestamp ID %q: %w", ts.String(), err)
	}

	// Since base itself is taken, at most len(e)-1 later IDs can be occupied.
	limit := min(len(e), 999999)
	const directProbes = 2
	var taken []bool
	for offset := 1; offset <= limit; offset++ {
		// Avoid allocating an index for a short run of collisions.
		if offset == directProbes+1 {
			taken = e.occupiedOffsets(ts, base, limit)
		}
		if taken != nil && taken[offset] {
			continue
		}
		candidate, err := ParseTimestampID(fmt.Sprintf("%012d", base+uint64(offset)))
		if err != nil {
			// Adding up to 999999 can reach second 60, but never the
			// next minute. All remaining candidates would be invalid.
			break
		}
		if taken == nil {
			if _, found := e.Find(candidate); found {
				continue
			}
		}
		return candidate, nil
	}
	return TimestampID{}, fmt.Errorf("no unique timestamp found within search limit for %q", ts.String())
}

// occupiedOffsets indexes the search window without assuming sorted input.
func (e Entries) occupiedOffsets(ts TimestampID, base uint64, limit int) []bool {
	taken := make([]bool, limit+1)
	for _, entry := range e {
		if entry.ID() <= ts.String() {
			continue
		}
		n, err := strconv.ParseUint(entry.ID(), 10, 64)
		if err == nil && n-base <= uint64(limit) {
			taken[n-base] = true
		}
	}
	return taken
}
