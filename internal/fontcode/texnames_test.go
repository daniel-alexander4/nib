package fontcode

import "testing"

// TestTheTeXSupplementStaysOutOfAdobesList — ADR-226 §4: the TeX names are read for TEXT (`GlyphNameText`) and never
// through `GlyphList`, which the checker reads as veraPDF does. Every supplement name is unknown to Adobe's list and to
// `GlyphText`, and known to `GlyphNameText`.
func TestTheTeXSupplementStaysOutOfAdobesList(t *testing.T) {
	sup := texSupplement()
	if len(sup) < 100 {
		t.Fatalf("the supplement holds %d names, want the 121 vendored: it was not read", len(sup))
	}
	adobe := GlyphList()
	for name, text := range sup {
		if _, in := adobe[name]; in {
			t.Errorf("%q is in GlyphList: the checker would read a TeX name", name)
		}
		if _, ok := glyphText(name, nil); ok {
			t.Errorf("Adobe's rule alone reads %q: it must not see the supplement", name)
		}
		if got, ok := GlyphNameText(name); !ok || got != text {
			t.Errorf("GlyphNameText(%q) = %q, %v; want %q", name, got, ok, text)
		}
	}
}

// TestGlyphNameTextReadsTeXNamesByAdobesRule — the supplement is read by the same rule as Adobe's list: a suffix after
// "." is dropped, "_" joins parts from either list, and a name neither carries is unreadable.
func TestGlyphNameTextReadsTeXNamesByAdobesRule(t *testing.T) {
	for _, c := range []struct {
		name, want string
		ok         bool
	}{
		{"summationdisplay", "∑", true},
		{"summationdisplay.alt", "∑", true},
		{"prime_prime", "′′", true},
		{"a_summationtext", "a∑", true},
		{"A", "A", true}, // Adobe's list first
		{"g123", "", false},
		{"u01D400", "\U0001D400", true}, // the u form takes four to six digits (AGL specification): six reach a supplementary plane
	} {
		if got, ok := GlyphNameText(c.name); got != c.want || ok != c.ok {
			t.Errorf("GlyphNameText(%q) = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
