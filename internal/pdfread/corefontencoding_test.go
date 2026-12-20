package pdfread_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/pdfread"
	"nib/internal/testpdf"
)

// standardFontsDocument is one page drawing text in seven fonts, written as a PDF of the given version.
func standardFontsDocument(version string) []byte {
	pdf := testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /Font << " +
			"/F1 5 0 R /F2 6 0 R /F3 7 0 R /F4 8 0 R /F5 10 0 R /F6 11 0 R /F7 12 0 R >> >> >>",
		4:  "<< /Length 139 >>\nstream\nBT /F1 12 Tf 10 10 Td (A'`) Tj /F2 12 Tf (AB) Tj /F3 12 Tf (A) Tj /F4 12 Tf (a) Tj /F5 12 Tf (BC) Tj /F6 12 Tf (BC) Tj /F7 12 Tf (AB) Tj ET\nendstream",
		5:  "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		6:  "<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding << /Differences [65 /B] >> >>",
		7:  "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		8:  "<< /Type /Font /Subtype /Type1 /BaseFont /Symbol >>",
		9:  "<< /Type /Encoding /Differences [66 /C] >>",
		10: "<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding 9 0 R >>",
		11: "<< /Type /Font /Subtype /Type1 /BaseFont /Courier-Bold /Encoding 9 0 R >>",
		12: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding << /BaseEncoding /WinAnsiEncoding /Differences [65 /B] >> >>",
	})
	return bytes.Replace(pdf, []byte("%PDF-1.7"), []byte("%PDF-"+version), 1)
}

// writtenFonts writes the document through the door and reads the page's seven fonts back.
func writtenFonts(t *testing.T, pdf []byte) (*model.Context, map[string]types.Dict) {
	t.Helper()
	return writtenFontsN(t, pdf, 7)
}

// writtenFontsN is writtenFonts for a page of n fonts, each drawn.
func writtenFontsN(t *testing.T, pdf []byte, n int) (*model.Context, map[string]types.Dict) {
	t.Helper()
	ctx, err := pdfread.ReadOptimized(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatalf("the document was refused: %v", err)
	}
	out, err := pdfread.Write(ctx)
	if err != nil {
		t.Fatalf("the write was refused: %v", err)
	}
	back, err := pdfread.ReadOptimized(out, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pd, _, _, err := back.PageDict(context.Background(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := back.DereferenceDict(pd["Resources"])
	fonts, _ := back.DereferenceDict(res["Font"])
	got := map[string]types.Dict{}
	if len(fonts) != n {
		t.Fatalf("setup: the written page holds %d fonts, want all %d (each is drawn)", len(fonts), n)
	}
	for k, v := range fonts {
		d, err := back.DereferenceDict(v)
		if err != nil {
			t.Fatal(err)
		}
		got[k] = d
	}
	return back, got
}

// codeNames reads a font's /Encoding dictionary's /Differences as code → name; nil when the font has no dictionary.
func codeNames(t *testing.T, ctx *model.Context, font types.Dict) map[int]string {
	t.Helper()
	enc, ok := deref(ctx, font["Encoding"]).(types.Dict)
	if !ok {
		return nil
	}
	out := map[int]string{}
	arr, _ := deref(ctx, enc["Differences"]).(types.Array)
	c := 0
	for _, o := range arr {
		switch v := deref(ctx, o).(type) {
		case types.Integer:
			c = int(v)
		case types.Name:
			out[c] = v.Value()
			c++
		}
	}
	return out
}

func deref(ctx *model.Context, o types.Object) types.Object {
	v, _ := ctx.Dereference(o)
	return v
}

// TestAStandardFontPdfcpuCompletesKeepsItsEncodingInWriting — /pending 966, ADR-240. pdfcpu gives a PDF 2.0 standard
// font a descriptor and widths on every write; the door writes out the encoding it was read with, so a reader that
// stops at the descriptor still names the glyphs, and the font's own differences still win.
func TestAStandardFontPdfcpuCompletesKeepsItsEncodingInWriting(t *testing.T) {
	ctx, f := writtenFonts(t, standardFontsDocument("2.0"))
	if f["F1"]["FontDescriptor"] == nil || f["F1"]["Widths"] == nil {
		t.Fatalf("setup: pdfcpu no longer completes a PDF 2.0 standard font (F1 is %v): re-measure /pending 966", f["F1"])
	}
	bare := codeNames(t, ctx, f["F1"])
	for code, want := range map[int]string{65: "A", 39: "quoteright", 96: "quoteleft", 32: "space", 225: "AE"} {
		if bare[code] != want {
			t.Errorf("Helvetica with no /Encoding: code %d names %q, want StandardEncoding's %q", code, bare[code], want)
		}
	}
	if _, ok := bare[0]; ok {
		t.Errorf("code 0 was given a name StandardEncoding does not have: %q", bare[0])
	}
	own := codeNames(t, ctx, f["F2"])
	if own[65] != "B" || own[66] != "B" || own[39] != "quoteright" {
		t.Errorf("Times with /Differences [65 /B]: 65=%q 66=%q 39=%q, want B, B, quoteright — its own difference must win", own[65], own[66], own[39])
	}
	if n, ok := deref(ctx, f["F3"]["Encoding"]).(types.Name); !ok || n != "WinAnsiEncoding" {
		t.Errorf("a font naming WinAnsiEncoding was given %v", f["F3"]["Encoding"])
	}
	if f["F4"]["Encoding"] != nil {
		t.Errorf("Symbol, whose built-in encoding is its program's, was given %v", f["F4"]["Encoding"])
	}
	for _, k := range []string{"F5", "F6"} {
		if m := codeNames(t, ctx, f[k]); m[66] != "C" || m[65] != "A" {
			t.Errorf("%s (a shared /Differences [66 /C]): 66=%q 65=%q, want C and A", k, m[66], m[65])
		}
	}
	if m := codeNames(t, ctx, f["F7"]); len(m) != 1 || m[65] != "B" {
		t.Errorf("a dictionary naming WinAnsiEncoding as its base was changed: %v", m)
	}
	if _, isRef := f["F5"]["Encoding"].(types.IndirectRef); isRef {
		t.Errorf("the shared encoding object was edited in place rather than given to each font")
	}
}

// The pair: below PDF 2.0 pdfcpu completes nothing, and nothing is written out.
func TestAStandardFontBelowPDF20IsWrittenAsItCame(t *testing.T) {
	ctx, f := writtenFonts(t, standardFontsDocument("1.7"))
	if f["F1"]["FontDescriptor"] != nil || f["F1"]["Encoding"] != nil {
		t.Errorf("a PDF 1.7 Helvetica was changed: %v", f["F1"])
	}
	if m := codeNames(t, ctx, f["F2"]); len(m) != 1 || m[65] != "B" {
		t.Errorf("a PDF 1.7 font's own differences became %v", m)
	}
}
