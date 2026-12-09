package read

import (
	"testing"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
)

// TestThePageHelperSumsAcrossPages — CountPage ADDS each page to the report; a per-page count set rather than summed
// keeps only the last page's (P02.S03 /redproof blind pass: the unread glyphs and the dropped links survived it). The
// first page carries the counts and the second carries none, so a set leaves zero; the third repeats the first, so a
// set leaves one page's worth.
func TestThePageHelperSumsAcrossPages(t *testing.T) {
	marked := pdfops.ExportPage{
		Visibility:   pdfops.ExportVisibility{UnreadGlyphs: 2, ReadGlyphs: 5},
		DroppedLinks: map[string]int{"no-span": 3},
		Formulas:     pdfops.ExportFormulas{OverCap: 5, RuleBudget: 7, VectorMaths: 3, VectorBudget: 1},
	}
	var rep docmodel.Report
	for _, ep := range []pdfops.ExportPage{marked, {Page: 2}, marked} {
		CountPage(&rep, ep)
	}
	if rep.Pages != 3 {
		t.Fatalf("stimulus: %d pages counted, want 3", rep.Pages)
	}
	if rep.UnreadGlyphs != 4 {
		t.Errorf("unread glyphs = %d, want 4 (2 on page 1 and 2 on page 3)", rep.UnreadGlyphs)
	}
	if rep.ReadGlyphs != 10 {
		t.Errorf("read glyphs = %d, want 10 (5 on page 1 and 5 on page 3)", rep.ReadGlyphs)
	}
	if got := rep.DroppedLinks["no-span"]; got != 6 {
		t.Errorf("dropped links = %d, want 6 (3 on page 1 and 3 on page 3)", got)
	}
	// The carve-out's own two counts reach the report (code-review v2.65.0 K1: they reached nothing before).
	if rep.OverCapFormulas != 10 || rep.UnmatchedRules != 14 {
		t.Errorf("formulas over the cap = %d, rules unmatched = %d, want 10 and 14", rep.OverCapFormulas, rep.UnmatchedRules)
	}
	// And the shape stage's two (ADR-234, ADR-235).
	if rep.VectorFormulas != 6 || rep.ShapePagesUnchecked != 2 {
		t.Errorf("formulas drawn as shapes = %d, pages not looked at for them = %d, want 6 and 2", rep.VectorFormulas, rep.ShapePagesUnchecked)
	}
}

// TestAScanIsTheSameAnswerForEveryReader — ScanFigure is the one definition of a scanned page (code-review v2.65.0 K2:
// the presentation called any page with no glyph and one carried picture a scan, so a logo alone on a page was "no-text"
// for pptx and a written page for html). A page that draws text is never a scan; a small picture alone is not one; the
// largest picture covering half the page is.
func TestAScanIsTheSameAnswerForEveryReader(t *testing.T) {
	logo := pdfops.ExportFigure{Rect: [4]float64{0.1, 0.1, 0.3, 0.2}}
	scan := pdfops.ExportFigure{Rect: [4]float64{0, 0, 1, 0.9}}
	for _, c := range []struct {
		name string
		ep   pdfops.ExportPage
		want int
	}{
		{"a logo alone", pdfops.ExportPage{NoText: true, Figures: []pdfops.ExportFigure{logo}}, -1},
		{"a scan and a logo", pdfops.ExportPage{NoText: true, Figures: []pdfops.ExportFigure{logo, scan}}, 1},
		{"a picture of the page that also draws text", pdfops.ExportPage{Figures: []pdfops.ExportFigure{scan}}, -1},
	} {
		if got := ScanFigure(c.ep); got != c.want {
			t.Errorf("%s: ScanFigure = %d, want %d", c.name, got, c.want)
		}
	}
}
