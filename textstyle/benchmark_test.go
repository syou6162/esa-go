package textstyle

import (
	"strings"
	"testing"
)

func BenchmarkValidateLeadingMiddleDot(b *testing.B) {
	text := strings.Repeat("会議のメモ\n", 5000)
	for _, tc := range []struct {
		name string
		text string
		want int
	}{
		{"first line", "・項目\n" + text, 1},
		{"no issue", text, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if got := ValidateLeadingMiddleDot(tc.text); len(got) != tc.want {
					b.Fatalf("ValidateLeadingMiddleDot returned %d issues, want %d", len(got), tc.want)
				}
			}
		})
	}
}
