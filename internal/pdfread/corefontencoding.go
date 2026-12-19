package pdfread

import (
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// spellOutStandardEncodings is ADR-240's one site. pdfcpu's writer gives a PDF 2.0 standard font that carries none
// of /FirstChar, /LastChar, /Widths and /FontDescriptor all four (`prepareCoreFontsForWriting`, writeFont.go:77, as
// ISO 32000-2 Table 109 asks), and a descriptor ends the reading of the face's built-in encoding: veraPDF, and so
// `nib ua` (`readsStandardMetrics`), then map a code to no Unicode, and the rewritten file fails ua1 7.21.7 t1 where
// the one that arrived passed (/pending 966, measured). So a Latin face that pdfcpu will complete, and whose
// encoding names no base table (no /Encoding, or a dictionary without /BaseEncoding), is given the encoding it
// already had, written out: a new /Encoding dictionary whose /Differences are StandardEncoding's names followed by
// the font's own. The glyphs drawn do not change — pdfcpu reads those differences for the widths it writes — only
// that a reader with a descriptor can still name them.
//
// It restates `EnsureCoreFontMetrics`' condition (font/fontDict.go:562-576; `restatements.tsv`). A shared
// /Encoding object is never edited: the font gets a dictionary of its own. Symbol and ZapfDingbats are left alone —
// their built-in encodings are the program's, which veraPDF reads as no table either way.
func spellOutStandardEncodings(ctx *model.Context) {
	if !ctx.PDF20() {
		return
	}
	for nr, e := range ctx.Table {
		if e == nil || e.Free || e.Object == nil {
			continue
		}
		o := e.Object
		if _, lazy := o.(types.LazyObjectStreamObject); lazy {
			var err error
			if o, err = ctx.Dereference(*types.NewIndirectRef(nr, 0)); err != nil {
				continue // pdfcpu's own pass meets it and answers for it
			}
		}
		spellOutIn(ctx, o, 0)
	}
}

// spellOutIn walks the direct objects under o as pdfcpu's `prepareCoreFontObject` does: a reference is its own
// table entry and is reached there.
func spellOutIn(ctx *model.Context, o types.Object, depth int) {
	if depth > maxSpellOutDepth {
		return
	}
	switch o := o.(type) {
	case types.Dict:
		spellOutFont(ctx, o)
		for _, v := range o {
			spellOutIn(ctx, v, depth+1)
		}
	case types.Array:
		for _, v := range o {
			spellOutIn(ctx, v, depth+1)
		}
	case types.StreamDict:
		spellOutIn(ctx, o.Dict, depth)
	}
}

// maxSpellOutDepth is pdfcpu's own recursion bound for the pass this precedes (`CheckRecursionDepth`); past it
// pdfcpu refuses the write anyway.
const maxSpellOutDepth = 100

func spellOutFont(ctx *model.Context, d types.Dict) {
	if t, ok := deref(ctx, d["Type"]).(types.Name); !ok || t != "Font" {
		return
	}
	if st, ok := deref(ctx, d["Subtype"]).(types.Name); !ok || st != "Type1" {
		return
	}
	base, ok := deref(ctx, d["BaseFont"]).(types.Name)
	if !ok || !latinStandardFaces[base.Value()] {
		return
	}
	for _, k := range []string{"FirstChar", "LastChar", "Widths", "FontDescriptor"} {
		if deref(ctx, d[k]) != nil {
			return // pdfcpu completes only a font missing all four, and refuses a partial one
		}
	}
	var own types.Array
	enc := types.Dict{"Type": types.Name("Encoding")}
	switch v := deref(ctx, d["Encoding"]).(type) {
	case nil:
	case types.Dict:
		if deref(ctx, v["BaseEncoding"]) != nil {
			return
		}
		diffs, ok := deref(ctx, v["Differences"]).(types.Array)
		if !ok && v["Differences"] != nil {
			return // pdfcpu refuses it; nothing to restate
		}
		own = diffs
	default:
		return // a named encoding is a base table already
	}
	diffs := types.Array{}
	for c := 0; c < len(StandardEncoding); c++ {
		if StandardEncoding[c] == ".notdef" {
			continue
		}
		if c == 0 || StandardEncoding[c-1] == ".notdef" {
			diffs = append(diffs, types.Integer(c))
		}
		diffs = append(diffs, types.Name(StandardEncoding[c]))
	}
	enc["Differences"] = append(diffs, own...)
	d["Encoding"] = enc
}

func deref(ctx *model.Context, o types.Object) types.Object {
	if o == nil {
		return nil
	}
	v, err := ctx.Dereference(o)
	if err != nil {
		return nil
	}
	return v
}

// latinStandardFaces are the twelve standard Type 1 faces whose built-in encoding is StandardEncoding.
var latinStandardFaces = map[string]bool{
	"Courier": true, "Courier-Bold": true, "Courier-Oblique": true, "Courier-BoldOblique": true,
	"Helvetica": true, "Helvetica-Bold": true, "Helvetica-Oblique": true, "Helvetica-BoldOblique": true,
	"Times-Roman": true, "Times-Bold": true, "Times-Italic": true, "Times-BoldItalic": true,
}

// StandardEncoding is the Latin standard faces' built-in encoding (ISO 32000-1 Annex D.2): 256 glyph names,
// ".notdef" where it defines none. Equal to pdfcpu v0.16.2's `StandardGlyphMap` (measured, /pending 966) and held
// equal to the checker's own copy by uacheck's `TestTheWriteDoorSpellsTheEncodingTheCheckerReads`.
var StandardEncoding = [256]string{
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	"space", "exclam", "quotedbl", "numbersign", "dollar", "percent", "ampersand", "quoteright",
	"parenleft", "parenright", "asterisk", "plus", "comma", "hyphen", "period", "slash",
	"zero", "one", "two", "three", "four", "five", "six", "seven",
	"eight", "nine", "colon", "semicolon", "less", "equal", "greater", "question",
	"at", "A", "B", "C", "D", "E", "F", "G",
	"H", "I", "J", "K", "L", "M", "N", "O",
	"P", "Q", "R", "S", "T", "U", "V", "W",
	"X", "Y", "Z", "bracketleft", "backslash", "bracketright", "asciicircum", "underscore",
	"quoteleft", "a", "b", "c", "d", "e", "f", "g",
	"h", "i", "j", "k", "l", "m", "n", "o",
	"p", "q", "r", "s", "t", "u", "v", "w",
	"x", "y", "z", "braceleft", "bar", "braceright", "asciitilde", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", "exclamdown", "cent", "sterling", "fraction", "yen", "florin", "section",
	"currency", "quotesingle", "quotedblleft", "guillemotleft", "guilsinglleft", "guilsinglright", "fi", "fl",
	".notdef", "endash", "dagger", "daggerdbl", "periodcentered", ".notdef", "paragraph", "bullet",
	"quotesinglbase", "quotedblbase", "quotedblright", "guillemotright", "ellipsis", "perthousand", ".notdef", "questiondown",
	".notdef", "grave", "acute", "circumflex", "tilde", "macron", "breve", "dotaccent",
	"dieresis", ".notdef", "ring", "cedilla", ".notdef", "hungarumlaut", "ogonek", "caron",
	"emdash", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", "AE", ".notdef", "ordfeminine", ".notdef", ".notdef", ".notdef", ".notdef",
	"Lslash", "Oslash", "OE", "ordmasculine", ".notdef", ".notdef", ".notdef", ".notdef",
	".notdef", "ae", ".notdef", ".notdef", ".notdef", "dotlessi", ".notdef", ".notdef",
	"lslash", "oslash", "oe", "germandbls", ".notdef", ".notdef", ".notdef", ".notdef",
}
