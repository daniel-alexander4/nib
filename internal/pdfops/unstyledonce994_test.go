package pdfops

import "testing"

// TestAnUnstyledLineIsCountedOnce — /pending 994. A line whose runs do not reproduce its text is one plain span and
// counted in UnstyledLines when the page's paragraphs are built; the proposer's block over the same lines counted it
// again, so the export said twice as many lines lost their style as did.
func TestAnUnstyledLineIsCountedOnce(t *testing.T) {
	sp := displaySpace{box: [4]float64{0, 0, 200, 200}, w: 200, h: 200}
	bad := textLine{text: "We have something else", runs: []textRun{{text: "We have", x: 20, y: 100, size: 10}, {text: "x", x: 60, y: 100, size: 10}}, starts: []int{0, 99}}
	if lineSpans(sp, PageLinkSet{}, bad) != nil {
		t.Fatal("setup: the line's runs reproduce its text, so it is not unstyled")
	}
	var ep ExportPage
	ep.Paragraphs = append(ep.Paragraphs, exportParagraph(sp, PageLinkSet{}, []textLine{bad}, false, &ep.UnstyledLines))
	if ep.UnstyledLines != 1 {
		t.Fatalf("setup: the paragraph counted %d unstyled lines, want 1", ep.UnstyledLines)
	}
	pageRead{sp: sp}.block(&ep, proposedElement{role: "P", lines: []textLine{bad}})
	if len(ep.Blocks) != 1 || ep.Blocks[0].Paragraph.Spans == nil {
		t.Fatalf("setup: the block was not built (%d blocks)", len(ep.Blocks))
	}
	if ep.UnstyledLines != 1 {
		t.Errorf("after the block over the same line the page counts %d unstyled lines, want 1", ep.UnstyledLines)
	}
}
