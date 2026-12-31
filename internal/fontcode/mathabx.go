package fontcode

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// The mathabx fonts name their glyphs wrongly (ADR-264, /pending 1041). The Type 1 files every TeX distribution ships
// were made by a converter that named each slot as the T1 text encoding does, so `=` is called `quotedblleft` and `(` is
// called `p`; pdfTeX writes the document's /ToUnicode from those names. The faces are few and fixed, and all of them put
// one glyph at one slot, so what each name stands for is a table: held apart from `GlyphNameText`, whose reading of
// these names is right for every other font.

//go:embed texnames/mathabx.txt
var mathabxText string

var (
	mathabxOnce sync.Once
	mathabx     map[string]string
)

// MathabxFace is which of mathabx's faces a font's name — its subset tag off, lower case, letters and digits only — is:
// 'a', 'b' or 'x' (texmatha10, texmathb7, texmathx12), or 0 for any other font.
func MathabxFace(key string) byte {
	rest, ok := strings.CutPrefix(key, "texmath")
	if !ok || len(rest) < 2 || strings.IndexByte("abx", rest[0]) < 0 || strings.Trim(rest[1:], "0123456789") != "" {
		return 0
	}
	return rest[0]
}

// MathabxText is what the glyph a mathabx face calls name draws. known is false for a name those fonts do not use; a
// known glyph with no character of its own in Unicode is "", which is unread and never the wrong name's letter.
func MathabxText(face byte, name string) (text string, known bool) {
	mathabxOnce.Do(func() {
		mathabx = map[string]string{}
		for _, line := range strings.Split(mathabxText, "\n") {
			f := strings.SplitN(line, ";", 5)
			if line == "" || line[0] == '#' || len(f) != 5 {
				continue
			}
			var b strings.Builder
			for _, h := range strings.Fields(f[3]) {
				if n, err := strconv.ParseUint(h, 16, 32); err == nil {
					b.WriteRune(rune(n))
				}
			}
			mathabx[f[0]+";"+f[2]] = b.String()
		}
	})
	text, known = mathabx[string(face)+";"+name]
	return text, known
}
