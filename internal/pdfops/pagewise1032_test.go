package pdfops

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestAHeadingIsJudgedByEveryPagesBody — /pending 1032. The export read proposes each page as it is read and lets its
// layout go, so a role that waits on the whole document must still be named from it: page 1's one 14 pt line is a
// heading only against page 2's 10 pt body (alone, page 1's body would be 14 pt and the line a paragraph), and no
// block is left without a role.
func TestAHeadingIsJudgedByEveryPagesBody(t *testing.T) {
	page := func(c string) string { return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(c), c) }
	var body strings.Builder
	body.WriteString("BT /F1 10 Tf 72 700 Td 12 TL")
	for i := 0; i < 20; i++ {
		body.WriteString(" (the body of the second page, set at ten points, line after line) '")
	}
	body.WriteString(" ET")
	pdf := assembleFixture(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 7 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 7 0 R >> >> /Contents 6 0 R >>",
		5: page("BT /F1 14 Tf 72 700 Td (Introduction) Tj ET"),
		6: page(body.String()),
		7: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	})
	ed, err := ExportReadWith(context.Background(), pdf, nil, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ed.Pages) != 2 || len(ed.Pages[0].Blocks) != 1 || len(ed.Pages[1].Blocks) == 0 {
		t.Fatalf("pages %d, blocks %v", len(ed.Pages), ed.Pages)
	}
	if got := ed.Pages[0].Blocks[0].Role; got != "H1" {
		t.Errorf("page 1's 14 pt line is %q, want H1 against the document's 10 pt body", got)
	}
	for _, p := range ed.Pages {
		for i, b := range p.Blocks {
			if b.Role == "" {
				t.Errorf("page %d block %d has no role", p.Page, i)
			}
		}
	}
	if got := ed.Pages[1].Blocks[0].Role; got != "P" {
		t.Errorf("page 2's body is %q, want P", got)
	}
}
