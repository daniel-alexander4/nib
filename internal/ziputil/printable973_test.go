package ziputil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// /pending 973: a member name is cut at eighty characters, never inside one.
func TestAPrintedNameIsCutAtACharacter(t *testing.T) {
	got := printable(strings.Repeat("é", 100))
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 81 || !strings.HasSuffix(got, "…") {
		t.Errorf("printable(100 × é) = %q (%d characters, valid %v); want 80 and an ellipsis", got, utf8.RuneCountInString(got), utf8.ValidString(got))
	}
	if got := printable("short.html"); got != "short.html" {
		t.Errorf("a short name became %q", got)
	}
}
