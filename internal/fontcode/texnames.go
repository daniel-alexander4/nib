package fontcode

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// TeX's own glyph names (PLAN-pdf-maths D3). A TeX font with no ToUnicode map says what a code is only by the glyph
// name its program puts there, and the Computer Modern maths fonts name glyphs Adobe's list never carried —
// `summationdisplay`, `radicalbig`, `parenleftBig`, `prime`. The supplement is held APART from `GlyphList`: the checker
// reads that map as veraPDF does (ADR-052, `uacheck/glyphnames.go`), and veraPDF knows no TeX names.
// `TestTheTeXSupplementStaysOutOfAdobesList` holds it.

//go:embed texnames/glyphs.txt
var texNamesText string

var (
	texNamesOnce sync.Once
	texNames     map[string]string
)

// texSupplement is the TeX names table: glyph name → text. Parsed once; never handed out.
func texSupplement() map[string]string {
	texNamesOnce.Do(func() {
		texNames = map[string]string{}
		for _, line := range strings.Split(texNamesText, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' {
				continue
			}
			name, hex, ok := strings.Cut(line, ";")
			if !ok {
				continue
			}
			n, err := strconv.ParseUint(hex, 16, 32)
			if err != nil || n == 0 || n > 0x10FFFF {
				continue
			}
			texNames[name] = string(rune(n))
		}
	})
	return texNames
}

// GlyphNameText is the text a glyph name stands for when READING a document's text: Adobe's rule, each part read from
// Adobe's list and, where that has no entry, from TeX's names. The one function for text reading
// (ADR-009): `pdfops` reads a `/Differences` name and a built-in encoding's name through it alike. The checker reads
// `GlyphList` as published and never this.
func GlyphNameText(name string) (string, bool) { return glyphText(name, texSupplement()) }
