package scratchpad

import (
	"errors"
	"testing"
)

func TestPostTitleUnicode(t *testing.T) {
	for _, raw := range []string{
		"がくせい", "か\u3099くせい", "は\u309Aん", "ｶﾞｲﾄﾞ", "𠮷田", "２日目",
		"資料・メモ", "記録･下書き", "会議👩🏽‍💻", "cafe\u0301",
	} {
		title, err := ParsePostTitle(raw)
		if err != nil || title.String() != raw {
			t.Errorf("ParsePostTitle(%q) = %q, %v, want unchanged title", raw, title.String(), err)
		}
	}

	// Kana blocks also include punctuation, unattached marks and unassigned
	// code points. None of these can start a title.
	for _, first := range []rune{
		'・', '･', '゠', '゛', '゜', '\u3099', '\u309A', '\u3040', '\u3097', '\u3098',
		'\u0301', '\u200B', '🏓',
	} {
		_, err := ParsePostTitle(string(first) + "メモ")
		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Errorf("title starting with %U: got %v, want *ValidationError", first, err)
		}
	}
}

func TestUnicodeSpaceInTitleAndBody(t *testing.T) {
	for _, space := range []string{"\u00A0", "\u2003", "\u202F", "\u3000"} {
		for _, raw := range []string{space + "メモ", "メモ" + space} {
			if _, err := ParsePostTitle(raw); err == nil {
				t.Errorf("accepted whitespace at title boundary %q", raw)
			}
		}
		if _, err := ParsePostText("メモ\n" + space + "・項目"); err == nil {
			t.Errorf("accepted a line starting with %q followed by a middle dot", space)
		}
		// The same whitespace is significant in entry text. Preserve it,
		// decomposed kana and multi-code-point emoji across save and reload.
		raw := space + "か\u3099・が\n👩🏽‍💻" + space
		text, err := ParsePostText(raw)
		if err != nil || text.String() != raw {
			t.Fatalf("ParsePostText(%q) = %q, %v, want unchanged text", raw, text.String(), err)
		}
		checkEntryRoundTrip(t, text.String())
	}
}
