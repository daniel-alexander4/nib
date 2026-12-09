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
		Visibility:   pdfops.ExportVisibility{UnreadGlyphs: 2},
		DroppedLinks: map[string]int{"no-span": 3},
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
	if got := rep.DroppedLinks["no-span"]; got != 6 {
		t.Errorf("dropped links = %d, want 6 (3 on page 1 and 3 on page 3)", got)
	}
}
