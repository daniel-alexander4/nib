package pdfread_test

import (
	"bytes"
	"os"
	"strconv"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/pdfread"
	"nib/internal/testpdf"
)

// MacRomanDocument is one PDF 2.0 page drawing in two standard faces that name MacRomanEncoding — as their encoding,
// and as the base of their own differences — with an é (0x8E), a code MacRoman leaves undefined (0xAD) and a plain A.
func MacRomanDocument() []byte {
	content := "BT /F1 12 Tf 10 10 Td (A\\216\\255) Tj /F2 12 Tf (AB\\216) Tj ET"
	pdf := testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> >>",
		4: "<< /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /MacRomanEncoding >>",
		6: "<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding << /BaseEncoding /MacRomanEncoding /Differences [65 /B] >> >>",
	})
	return bytes.Replace(pdf, []byte("%PDF-1.7"), []byte("%PDF-2.0"), 1)
}

// /pending 1028: a PDF 2.0 standard face naming MacRomanEncoding is written — pdfcpu refused the write — with every
// code of MacRoman spelled out, the font's own differences after them.
func TestAMacRomanStandardFontIsWrittenWithItsEncodingSpelledOut(t *testing.T) {
	ctx, fonts := writtenFontsN(t, MacRomanDocument(), 2)
	for _, name := range []string{"F1", "F2"} {
		enc, err := ctx.DereferenceDict(fonts[name]["Encoding"])
		if err != nil || enc == nil {
			t.Fatalf("%s: no /Encoding dictionary after the write (%v)", name, err)
		}
		if _, has := enc["BaseEncoding"]; has {
			t.Errorf("%s: the written encoding still names a base table", name)
		}
		diffs, _ := ctx.DereferenceArray(enc["Differences"])
		if len(diffs) < 257 || diffs[0] != types.Integer(0) {
			t.Fatalf("%s: /Differences is %d entries, want every code of MacRoman from 0", name, len(diffs))
		}
		if diffs[1+0x8E] != types.Name("eacute") || diffs[1+0xAD] != types.Name(".notdef") || diffs[1+'A'] != types.Name("A") {
			t.Errorf("%s: 0x8E %v, 0xAD %v, A %v; want eacute, .notdef, A", name, diffs[1+0x8E], diffs[1+0xAD], diffs[1+'A'])
		}
		if name == "F2" {
			if tail := diffs[257:]; len(tail) != 2 || tail[0] != types.Integer(65) || tail[1] != types.Name("B") {
				t.Errorf("F2: the font's own differences after MacRoman are %v, want [65 /B]", tail)
			}
		}
	}
	if dir := os.Getenv("NIB_MACROMAN_OUT"); dir != "" { // the veraPDF comparison's two files
		os.WriteFile(dir+"/arrived.pdf", MacRomanDocument(), 0o600)
		ctx2, err := pdfread.ReadOptimized(MacRomanDocument(), model.NewDefaultConfiguration())
		if err == nil {
			if out, werr := pdfread.Write(ctx2); werr == nil {
				os.WriteFile(dir+"/written.pdf", out, 0o600)
			}
		}
	}
}
