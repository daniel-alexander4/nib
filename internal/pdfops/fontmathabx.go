package pdfops

import (
	"nib/internal/fontcode"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// misnamedGlyphs is the text of each code of a font whose own glyph names are known to be wrong: TeX's mathabx faces
// (ADR-264), or nil for every other font. It is asked before the document's /ToUnicode, because pdfTeX makes that map
// from the same names. The code is read to the name the font gives it — a `/Differences` name, else the embedded
// program's — and the name to the glyph, so a font re-encoded by another program still reads. A font whose program
// cannot be read is left to its /ToUnicode.
func misnamedGlyphs(xt *model.XRefTable, d types.Dict, baseFont string, budget *formWalkBudget) map[byte]string {
	face := fontcode.MathabxFace(fontKey(baseFont))
	if face == 0 {
		return nil
	}
	out := map[byte]string{}
	other := map[byte]bool{} // codes that draw a glyph the face does not name: the usual reading
	name := func(code byte, name string) {
		text, known := fontcode.MathabxText(face, name)
		if other[code] = !known; known {
			out[code] = text
		} else {
			delete(out, code)
		}
	}
	if builtinMayApply(xt, d) {
		if prog, kind := builtinProgram(xt, d); prog != nil {
			if enc, ok := budget.builtinEncoding(xt, prog, kind); ok {
				for c, n := range enc.names {
					name(c, n)
				}
			}
		}
	}
	if o, err := xt.Dereference(d["Encoding"]); err == nil {
		if enc, ok := o.(types.Dict); ok {
			eachDifference(xt, enc, name)
		}
	}
	if len(out) == 0 {
		return nil
	}
	// A code no name was found for draws nothing in this subset, and the /ToUnicode still gives it a character: pdfTeX
	// writes all 256. Left alone, reflow would be told code 61 draws the `=` that only code 16 does.
	for c := 0; c < 256; c++ {
		if _, named := out[byte(c)]; !named && !other[byte(c)] {
			out[byte(c)] = ""
		}
	}
	return out
}
