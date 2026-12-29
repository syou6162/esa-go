package scratchpad

import (
	"slices"
	"strconv"
	"testing"
)

func FuzzEntriesEdits(f *testing.F) {
	// Each byte selects an ID and an operation (3*i = Add, +1 = Update,
	// +2 = Delete). Exercise every operation on every subset in ordinary
	// go test, then let the fuzzer explore longer histories.
	rawIDs := [...]string{"235959999999", "120000000001", "120000000000"}
	for subset := range 1 << len(rawIDs) {
		var start []byte
		for i := range rawIDs {
			if subset&(1<<i) != 0 {
				start = append(start, byte(3*i))
			}
		}
		for op := range 3 * len(rawIDs) {
			f.Add(append(slices.Clone(start), byte(op)))
		}
	}

	f.Fuzz(func(t *testing.T, edits []byte) {
		ids := make([]TimestampID, len(rawIDs))
		for i, raw := range rawIDs {
			ids[i] = mustParseTimestampID(t, raw)
		}
		model := make(map[TimestampID]string)
		var got Entries
		for step, op := range edits[:min(len(edits), 128)] {
			id := ids[int(op)/3%len(ids)]
			entry := Entry{TimestampID: id, Text: "edit " + strconv.Itoa(step)}
			old := got
			before := slices.Clone(old)
			switch op % 3 {
			case 0:
				got = old.Add(entry)
				model[id] = entry.Text
			case 1:
				got = old.Update(entry)
				if _, exists := model[id]; exists {
					model[id] = entry.Text
				}
			case 2:
				got = old.Delete(id)
				delete(model, id)
			}
			if !slices.Equal(old, before) {
				t.Fatalf("edits %v mutated receiver: %v -> %v", edits[:step+1], before, old)
			}
			clear(old) // A result sharing the receiver's elements will now fail.

			var want Entries
			for _, key := range ids { // Already newest first, independent of Sorted.
				if text, exists := model[key]; exists {
					want = append(want, Entry{TimestampID: key, Text: text})
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("edits %v: got %v, want %v", edits[:step+1], got, want)
			}
		}
	})
}
