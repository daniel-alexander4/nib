package pdfops

import (
	"fmt"
	"testing"
)

// cjkGapPage is one page whose font reads codes A-D as 中, 文, あ, ก and E-F as "x", "y", through a /ToUnicode map.
func cjkGapPage(content string) []byte {
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /T def 1 begincodespacerange <00> <FF> endcodespacerange " +
		"6 beginbfchar <41> <4E2D> <42> <6587> <43> <3042> <44> <0E01> <45> <0078> <46> <0079> endbfchar endcmap CMapName currentdict /CMap defineresource pop end end"
	return assembleFixture(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding /ToUnicode 6 0 R >>",
		6: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(cmap), cmap),
	})
}

// TestAJustificationGapBetweenTwoCJKLettersIsNoWordBoundary — /pending 989. ADR-227 reads a gap inside a show operator
// past the word gap as a space; CJK justified with `TJ` adjustments reached it between two ideographs, where Chinese and
// Japanese write no space. Paired: the same gap between Latin letters, and between a CJK letter and a Latin one, still
// parts two words.
func TestAJustificationGapBetweenTwoCJKLettersIsNoWordBoundary(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"two ideographs", "BT /F1 10 Tf 72 700 Td [(A)-333(B)] TJ ET", "中文"},
		{"an ideograph and kana", "BT /F1 10 Tf 72 700 Td [(B)-333(C)] TJ ET", "文あ"},
		{"Thai", "BT /F1 10 Tf 72 700 Td [(D)-333(D)] TJ ET", "กก"},
		{"Latin still parts", "BT /F1 10 Tf 72 700 Td [(E)-333(F)] TJ ET", "x y"},
		{"CJK beside Latin still parts", "BT /F1 10 Tf 72 700 Td [(A)-333(E)] TJ ET", "中 x"},
	} {
		runs := glyphRunsOf(t, cjkGapPage(c.content), 1)
		if len(runs) != 1 {
			t.Fatalf("%s: %d runs, want one", c.name, len(runs))
		}
		if runs[0].text != c.want {
			t.Errorf("%s: reads %q, want %q", c.name, runs[0].text, c.want)
		}
	}
}
