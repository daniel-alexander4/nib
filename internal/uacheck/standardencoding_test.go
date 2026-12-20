package uacheck

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfread"
	"nib/internal/testpdf"
)

// TestTheWriteDoorSpellsTheEncodingTheCheckerReads — /pending 966, ADR-240. A PDF 2.0 Helvetica with no /Encoding
// passes 7.21.7 t1 as it arrives (veraPDF and this checker read the face's own metrics) and passed it no longer after
// any rewrite, because pdfcpu's writer adds a descriptor; the door writes the encoding out, and the clause still holds.
func TestTheWriteDoorSpellsTheEncodingTheCheckerReads(t *testing.T) {
	if pdfread.StandardEncoding != standardEncoding {
		t.Fatal("pdfread.StandardEncoding is not the checker's StandardEncoding")
	}
	pdf := bytes.Replace(testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		4: "<< /Length 33 >>\nstream\nBT /F1 12 Tf 10 10 Td (A'`) Tj ET\nendstream",
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}), []byte("%PDF-1.7"), []byte("%PDF-2.0"), 1)
	verdict := func(doc []byte) Verdict {
		t.Helper()
		rep, err := Check(doc)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rep.Results {
			if r.Clause == "7.21.7 t1" {
				return r.Verdict
			}
		}
		t.Fatal("no 7.21.7 t1 result")
		return NotRun
	}
	if v := verdict(pdf); v != Pass {
		t.Fatalf("setup: the document as it arrives is %v on 7.21.7 t1, want Pass", v)
	}
	ctx, err := pdfread.ReadOptimized(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pdfread.Write(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("FontDescriptor")) && !bytes.Contains(out, []byte("ObjStm")) {
		t.Fatal("setup: the written document has no descriptor")
	}
	if v := verdict(out); v != Pass {
		t.Errorf("after a write through the door 7.21.7 t1 is %v, want Pass — the encoding was not written out", v)
	}
}

// /pending 1028: a PDF 2.0 standard face naming MacRomanEncoding is written (pdfcpu refused it), and the checker
// gives the written file every verdict it gave the file as it arrived — veraPDF's failures are the same set too
// (measured: 6.1 t1, 6.2 t1, 7.1 t3/t8/t10/t11, 7.2 t34, 7.21.4.1 t1, 7.21.7 t2, 7.21.8 t1 on both).
func TestAMacRomanStandardFontReadsTheSameAfterTheWrite(t *testing.T) {
	if pdfread.MacRomanEncoding != macRomanEncoding {
		t.Fatal("pdfread.MacRomanEncoding is not the checker's MacRomanEncoding")
	}
	content := `BT /F1 12 Tf 10 10 Td (A\216\255) Tj /F2 12 Tf (AB\216) Tj ET`
	pdf := bytes.Replace(testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> >>",
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /MacRomanEncoding >>",
		6: "<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding << /BaseEncoding /MacRomanEncoding /Differences [65 /B] >> >>",
	}), []byte("%PDF-1.7"), []byte("%PDF-2.0"), 1)
	verdicts := func(doc []byte) map[string]Verdict {
		t.Helper()
		rep, err := Check(doc)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Verdict{}
		for _, r := range rep.Results {
			out[r.Clause] = r.Verdict
		}
		return out
	}
	before := verdicts(pdf)
	ctx, err := pdfread.ReadOptimized(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pdfread.Write(ctx)
	if err != nil {
		t.Fatalf("the write was refused: %v", err)
	}
	after := verdicts(out)
	for clause, v := range before {
		if after[clause] != v {
			t.Errorf("%s: %v as it arrived, %v after the write", clause, v, after[clause])
		}
	}
}
