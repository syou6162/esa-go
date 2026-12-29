package scratchpad

import "testing"

func TestEntryFirstLineLineEndings(t *testing.T) {
	for text, want := range map[string]string{
		"\u3000\r\n\t 一行目\u00a0\r\n二行目": "一行目",
		"前\r後\n次": "前\r後",
		"\n\n末尾":  "末尾",
	} {
		if got := (Entry{Text: text}).FirstLine(); got != want {
			t.Errorf("FirstLine(%q) = %q, want %q", text, got, want)
		}
	}
}
