package pdfops

import (
	"strings"
	"testing"

	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// mathabxDict is a font dictionary under a mathabx name whose /ToUnicode, as pdfTeX writes it, says what the names say:
// code 16 is a left quotation mark, 'p' the letter p, 7 a caron.
func mathabxDict(name, enc string) (string, map[int]string) {
	dict, extra := diffFont(enc, 4)
	dict = strings.ReplaceAll(strings.Replace(dict, " >>", " /ToUnicode 7 0 R >>", 1), "NotACoreFont", name)
	if !strings.HasSuffix(strings.TrimSpace(dict), ">>") || strings.Count(dict, "/ToUnicode") != 1 {
		panic("mathabxDict: the /ToUnicode did not land in the font's dictionary: " + dict)
	}
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /X def /CMapType 2 def " +
		"1 begincodespacerange <00> <FF> endcodespacerange 4 beginbfchar <61> <201C> <62> <0070> <63> <02C7> <64> <0071> endbfchar endcmap end end"
	extra[7] = "<< /Length " + itoa(len(cmap)) + " >>\nstream\n" + cmap + "\nendstream"
	return dict, extra
}

// TestAMathabxGlyphIsReadByWhatItDraws — /pending 1041, ADR-264. Every name, and the /ToUnicode made from it, is wrong
// in these fonts, so neither is believed. A glyph with no character is counted, never given its wrong name's; a glyph
// the face does not name keeps the usual reading; and the same dictionary under another font's name reads as its document
// says.
func TestAMathabxGlyphIsReadByWhatItDraws(t *testing.T) {
	enc := "<< /Type /Encoding /Differences [97 /quotedblleft /p /caron /q /summationdisplay] >>"
	for _, c := range []struct {
		font, want string
		unread     int
	}{
		{"TeX-matha10", "=()∑", 1},
		{"TeX-matha7", "=()∑", 1},
		{"NotACoreFont", "“pˇq∑", 0},
	} {
		dict, extra := mathabxDict(c.font, enc)
		got, m := textOf(t, coreInkPage(dict, "(abcde)", mergeObjs(extra)))
		if got != c.want || m.Unread != c.unread {
			t.Errorf("%s reads %q with %d unread, want %q with %d", c.font, got, m.Unread, c.want, c.unread)
		}
	}
}

// TestAMathabxDocumentReadsItsOwnSigns: a real pdfTeX document, whose faces' names come from the embedded programs. Its
// text is the same body's in Computer Modern, sign for sign, and reflow finds the codes that draw a sign.
func TestAMathabxDocumentReadsItsOwnSigns(t *testing.T) {
	texts := map[string]string{}
	for _, name := range []string{"unicode.pdf", "mathabx.pdf"} {
		got, m := textOf(t, texFixture(t, name))
		if m.Unread != 0 {
			t.Errorf("%s leaves %d glyphs unread", name, m.Unread)
		}
		texts[name] = got
	}
	count := func(s, set string) (n int) {
		for _, r := range s {
			if strings.ContainsRune(set, r) {
				n++
			}
		}
		return n
	}
	for _, sign := range []string{"=", "−", "±", "(", ")", "→", "∑", "∫", "√", "′", "+", "/"} {
		w, g := count(texts["unicode.pdf"], sign), count(texts["mathabx.pdf"], sign)
		if w == 0 || w != g {
			t.Errorf("%q stands %d times, want the %d of the Computer Modern copy", sign, g, w)
		}
	}
	if n := count(texts["mathabx.pdf"], "“”`´˘ÑřşÞ"); n != 0 {
		t.Errorf("%d characters are still the fonts' wrong names: %q", n, texts["mathabx.pdf"])
	}

	ctx, err := pdfread.Validated(texFixture(t, "mathabx.pdf"), model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range ctx.Table {
		d, ok := e.Object.(types.Dict)
		if !ok || d.NameEntry("BaseFont") == nil || !strings.HasSuffix(*d.NameEntry("BaseFont"), "TeX-matha10") {
			continue
		}
		found = true
		f := loadRunFont(ctx.XRefTable, d)
		if codes := f.codesFor("="); len(codes) != 1 || string(codes[0]) != "\x10" {
			t.Errorf("the codes that draw = are %v, want the one, 16", codes)
		}
		if codes := f.codesFor("“"); len(codes) != 0 {
			t.Errorf("a face with no quotation mark says %v draw one", codes)
		}
	}
	if !found {
		t.Error("stimulus: the fixture has no TeX-matha10")
	}
}

// TestTheMathabxFacesAreMathsFaces: the three faces the package loads seed the carve-out, the big one hanging as CMEX
// does; the two it does not load, whose glyphs the table does not know, do not.
func TestTheMathabxFacesAreMathsFaces(t *testing.T) {
	for font, want := range map[string]mathFace{"ABCDEF+TeX-matha10": mathSymbols, "ABCDEF+TeX-mathb7": mathSymbols,
		"ABCDEF+TeX-mathx10": mathExtension, "ABCDEF+TeX-mathc10": notMathFace, "ABCDEF+TeX-mathu10": notMathFace} {
		if got := mathFaceOf(font); got != want {
			t.Errorf("%s is class %v, want %v", font, got, want)
		}
	}
}
