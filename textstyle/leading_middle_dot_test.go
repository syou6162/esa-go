package textstyle

import "testing"

func TestLeadingMiddleDotLineEndings(t *testing.T) {
	// Only LF starts a new line here. Standalone CR is not normalized.
	if got := ValidateLeadingMiddleDot("本文\r・補足\n"); got != nil {
		t.Errorf("middle dot after CR: got %q, want nil", got)
	}
	if got := ValidateLeadingMiddleDot("本文\r\n\u3000・補足"); len(got) != 1 {
		t.Errorf("indented middle dot after CRLF: got %q, want one issue", got)
	}
}
