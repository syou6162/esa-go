package scratchpad

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// Generate consecutive microsecond IDs, newest first, within a single second.
func benchmarkEntries(count int, text string) Entries {
	entries := make(Entries, count)
	for i := range entries {
		at := time.UnixMicro(int64(count - 1 - i)).UTC()
		entries[i] = Entry{TimestampID: NewTimestampIDFromTime(at), Text: text}
	}
	return entries
}

func BenchmarkEntries(b *testing.B) {
	const table = "今日のメモ\n\n作業 | 状態\n--- | ---\n資料の確認 | 完了\n\n"
	for _, tc := range []struct {
		name    string
		entries Entries
	}{
		{"5000Notes", benchmarkEntries(5000, "議事録を確認\n- 明日の会議で共有")},
		{"1MiBMarkdown", benchmarkEntries(1, strings.Repeat(table, (1<<20)/len(table)))},
	} {
		body := tc.entries.Body()
		b.Run(tc.name+"/ParseEntries", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				got, err := ParseEntries(body)
				if err != nil || len(got) != len(tc.entries) {
					b.Fatalf("ParseEntries returned %d entries, %v", len(got), err)
				}
			}
		})
		b.Run(tc.name+"/Body", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				tc.entries.Body()
			}
		})
	}
}

func BenchmarkMakeUniqueTimestamp(b *testing.B) {
	for _, count := range []int{1, 128, 1024} {
		b.Run(strconv.Itoa(count)+"Collisions", func(b *testing.B) {
			entries := benchmarkEntries(count, "メモ")
			start := entries[count-1].TimestampID
			want := NewTimestampIDFromTime(time.UnixMicro(int64(count)).UTC())
			b.ReportAllocs()
			for b.Loop() {
				id, err := entries.MakeUniqueTimestamp(start)
				if err != nil || id != want {
					b.Fatalf("MakeUniqueTimestamp = %q, %v, want %q", id, err, want)
				}
			}
		})
	}
}

func BenchmarkReadFirstLine(b *testing.B) {
	e := Entry{Text: "会議メモ\n" + strings.Repeat("日報の内容です。\n", 5000)}
	b.ReportAllocs()
	for b.Loop() {
		if e.FirstLine() != "会議メモ" {
			b.Fatal("wrong first line")
		}
	}
}

func BenchmarkSparseTimestamps(b *testing.B) {
	e := benchmarkEntries(5000, "text")
	for _, v := range []struct {
		label string
		from  int64
	}{{"no-conflict", 5000}, {"one-conflict", 4999}, {"two-conflicts", 4998}} {
		b.Run(v.label, func(b *testing.B) {
			ts := NewTimestampIDFromTime(time.UnixMicro(v.from).UTC())
			expected := NewTimestampIDFromTime(time.UnixMicro(5000).UTC())
			b.ReportAllocs()
			for b.Loop() {
				if got, err := e.MakeUniqueTimestamp(ts); err != nil || got != expected {
					b.Fatal(got, err)
				}
			}
		})
	}
}
