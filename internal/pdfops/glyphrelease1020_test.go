package pdfops

import (
	"context"
	"fmt"
	"testing"
)

// TestALinkOverPartOfARunSurvivesTheGlyphRelease — /pending 1020. The read drops a retained layout's glyphs on a page
// with no links (`releaseGlyphs`); a page with a link keeps them, because `block` cuts a run at a link from its glyphs
// after every page is read. Through the whole export read: a link over one word of a one-run line links that word
// alone.
func TestALinkOverPartOfARunSurvivesTheGlyphRelease(t *testing.T) {
	content := "BT /F1 10 Tf 72 700 Td (see docs now) Tj ET"
	pdf := assembleFixture(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R /Annots [6 0 R] >>",
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		// "see " is 17.78 pt wide at 10 pt Helvetica and "docs" 20.01: the link holds "docs" and nothing else.
		6: "<< /Type /Annot /Subtype /Link /Rect [90.5 695 109.5 712] /Border [0 0 0] /A << /S /URI /URI (https://x.example/) >> >>",
	})
	ed, err := ExportReadWith(context.Background(), pdf, nil, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range ed.Pages[0].Blocks {
		for _, s := range b.Paragraph.Spans {
			got = append(got, fmt.Sprintf("%q:%v", s.Text, s.Link != ""))
		}
	}
	want := fmt.Sprint([]string{`"see ":false`, `"docs":true`, `" now":false`})
	if fmt.Sprint(got) != want {
		t.Errorf("spans %v, want %v — the run was not cut at the link", got, want)
	}
}
