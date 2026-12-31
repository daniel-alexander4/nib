package fontcode

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestTheMathabxTableNamesEverySlot — ADR-264: each of the three faces has all 256 slots under the one set of names, so
// no glyph of theirs is left to its wrong name; and the characters are the package's, checked on one glyph of each kind.
func TestTheMathabxTableNamesEverySlot(t *testing.T) {
	rows := map[byte]int{}
	for _, line := range strings.Split(mathabxText, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.SplitN(line, ";", 5)
		if len(f) != 5 {
			t.Fatalf("a line of %d fields: %q", len(f), line)
		}
		text, known := MathabxText(f[0][0], f[2])
		if !known || !utf8.ValidString(text) || (f[3] != "") != (text != "") {
			t.Errorf("%q reads %q, known %v", line, text, known)
		}
		rows[f[0][0]]++
	}
	if len(mathabx) != 768 {
		t.Errorf("%d names over the three faces, want 768: a name stands twice in one face", len(mathabx))
	}
	for _, face := range []byte("abx") {
		if rows[face] != 256 {
			t.Errorf("face %c has %d slots, want 256", face, rows[face])
		}
	}
	for _, c := range []struct {
		face       byte
		name, want string
	}{
		{'a', "quotedblleft", "="}, {'a', "p", "("}, {'a', "q", ")"}, {'a', "P", "∈"}, {'a', "Ntilde", "→"},
		{'a', "sfthyphen", "\u0338"},          // \not, drawn over what it negates
		{'b', "p", "⟮"}, {'b', "abreve", "≺"}, // one name, another face, another glyph
		{'x', "rcaron", "∑"}, {'x', "dieresis", "⎛"},
		{'a', "caron", ""}, // \coasterisk: no character, so unread
	} {
		if got, known := MathabxText(c.face, c.name); got != c.want || !known {
			t.Errorf("face %c, %q = %q, %v; want %q", c.face, c.name, got, known, c.want)
		}
	}
	if _, known := MathabxText('a', "summationdisplay"); known {
		t.Error("a name the fonts do not use is answered")
	}
}

// TestOnlyMathabxsOwnFacesAreMathabx: the table must reach no other font, whose `quotedblleft` is a quotation mark.
func TestOnlyMathabxsOwnFacesAreMathabx(t *testing.T) {
	for key, want := range map[string]byte{"texmatha10": 'a', "texmathb5": 'b', "texmathx12": 'x',
		"texmathastrotest10": 0, "texmathc10": 0, "texmathu10": 0, "texmatha": 0, "texmath": 0, "matha10": 0, "cmr10": 0, "": 0} {
		if got := MathabxFace(key); got != want {
			t.Errorf("MathabxFace(%q) = %q, want %q", key, got, want)
		}
	}
}
