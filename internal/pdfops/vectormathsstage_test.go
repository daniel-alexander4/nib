package pdfops

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"

	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// vectorSpans exports a one-page PDF and answers the text of every span the shape-drawn maths stage made, and the page's
// VectorMaths count.
func vectorSpans(t *testing.T, content string, pageExtra ...string) ([]string, int) {
	t.Helper()
	texts, _, n := vectorSpansAt(t, content, pageExtra...)
	return texts, n
}

// vectorSpansAt is vectorSpans with each span's region, in points from the page's top-left (612 × 792).
func vectorSpansAt(t *testing.T, content string, pageExtra ...string) ([]string, []MapRect, int) {
	t.Helper()
	fonts := map[string]string{"F1": "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	d, err := ExportReadWith(context.Background(), pageWith(content, "", "", strings.Join(pageExtra, " "), fonts), nil, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var rects []MapRect
	for _, pg := range d.Pages {
		for _, p := range pg.Paragraphs {
			for _, s := range p.Spans {
				if s.Math != nil && s.Math.Vector {
					r := s.Math.Rect
					out, rects = append(out, s.Text), append(rects, MapRect{r[0] * pg.Width, r[1] * pg.Height, r[2] * pg.Width, r[3] * pg.Height})
				}
			}
		}
	}
	if f := d.Pages[0].Formulas; f.Unreadable != 0 || d.Pages[0].Visibility.UnreadGlyphs != 0 {
		t.Errorf("a formula drawn as shapes was counted unreadable: %+v, unread glyphs %d", f, d.Pages[0].Visibility.UnreadGlyphs)
	}
	return out, rects, d.Pages[0].Formulas.VectorMaths
}

// glyphPath is a glyph-shaped closed curve on the baseline at x, h points tall and 6 wide, painted by op.
func glyphPath(x, y, h float64, op string) string {
	return " " + fmtF(x) + " " + fmtF(y) + " m " + fmtF(x+1) + " " + fmtF(y+h) + " " + fmtF(x+5) + " " + fmtF(y+h) + " " + fmtF(x+6) + " " +
		fmtF(y) + " c h " + op
}

func fmtF(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// TestMathsDrawnAsShapesInALineIsOnePicture — PLAN-pdf-maths P05.S01 (D11): three glyph-shaped fills set in a line of
// prose are one formula, written as a picture with no text to read and counted VectorMaths; and each thing the stage
// refuses is refused by its own rule — a stroke, a figure off any line, a shape too tall for a line, an artifact, a
// shape too far from the prose, a white fill, a shape off the page, a mark drawn with too few operators (an underline,
// a bullet's disc, a check box, a redaction), a line that is only an artifact's or invisible text, and prose standing
// between two formulas.
func TestMathsDrawnAsShapesInALineIsOnePicture(t *testing.T) {
	prose := " BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj 1 0 0 1 130 700 Tm (for every one of them.) Tj ET"
	three := func(x, y, h float64, op string) string {
		return glyphPath(x, y, h, op) + glyphPath(x+8, y, h, op) + glyphPath(x+16, y, h, op)
	}
	if got, n := vectorSpans(t, prose+three(62, 700, 7, "f")); len(got) != 1 || got[0] != FormulaUnreadable || n != 1 {
		t.Fatalf("stimulus: three fills in the line: spans %q, VectorMaths %d; want one picture, counted", got, n)
	}
	for name, content := range map[string]string{
		"a stroke":                   three(62, 700, 7, "S"),
		"a figure off the line":      three(62, 500, 7, "f"),
		"a shape taller than 2.5 em": glyphPath(62, 690, 30, "") + glyphPath(68, 690, 30, "") + glyphPath(74, 690, 30, "f"), // one group, centred on the band: only its height refuses it
		"a white fill":               " 1 g" + three(62, 700, 7, "f") + " 0 g",
		"an underline":               " 20 698 37 0.8 re f",
		"a bullet's disc":            " 10 702 m 10 705 13 705 13 702 c 13 699 10 699 10 702 c 10 702 m 10 702 10 702 10 702 c 10 702 10 702 10 702 c h f",
		"a check box":                " 62 700 6 6 re f",
		"a redaction":                " 62 698 40 10 re f",
		"an all-straight mark":       " 62 700 m 66 700 l 66 704 l 62 704 l h 70 700 m 74 700 l 74 704 l 70 704 l h f",
		"an artifact":                " /Artifact BMC" + three(62, 700, 7, "f") + " EMC",
		"a shape far from prose":     three(330, 700, 7, "f"),
	} {
		if got, n := vectorSpans(t, prose+content); len(got) != 0 || n != 0 {
			t.Errorf("%s: spans %q, VectorMaths %d; want none", name, got, n)
		}
	}
	// The line a formula stands on is prose a reader sees: beside a running artifact's text or an invisible OCR word,
	// the same fills are nothing, and beside the edge of the page they are off it.
	for name, line := range map[string]string{
		"an artifact's line": " /Artifact BMC BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj ET EMC",
		"invisible text":     " BT 3 Tr /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj ET",
	} {
		if got, n := vectorSpans(t, line+three(62, 700, 7, "f")); len(got) != 0 || n != 0 {
			t.Errorf("%s: spans %q, VectorMaths %d; want none", name, got, n)
		}
	}
	edge := " BT /F1 10 Tf 1 0 0 1 540 700 Tm (We have) Tj ET" + three(580, 700, 7, "f")
	if got, n := vectorSpans(t, edge, "/CropBox [0 0 578 792]"); len(got) != 0 || n != 0 {
		t.Errorf("fills past the crop box: spans %q, VectorMaths %d; want none", got, n)
	}
	if got, n := vectorSpans(t, edge); len(got) != 1 || n != 1 {
		t.Errorf("the control, fills on the page by the same line: spans %q, VectorMaths %d; want one", got, n)
	}
	// Fills a clip leaves out of sight are not read (P05 phase-close review); the same fills under a clip that shows them
	// are (the control).
	if got, n := vectorSpans(t, prose+" q 0 0 50 50 re W n"+three(62, 700, 7, "f")+" Q"); len(got) != 0 || n != 0 {
		t.Errorf("fills clipped away: spans %q, VectorMaths %d; want none", got, n)
	}
	if got, n := vectorSpans(t, prose+" q 0 600 612 192 re W n"+three(62, 700, 7, "f")+" Q"); len(got) != 1 || n != 1 {
		t.Errorf("the control, fills inside their clip: spans %q, VectorMaths %d; want one", got, n)
	}
	// A graph's point beside its tick label: the axis drawn through it makes it the figure's, and the same point with
	// the axis beside it instead is read (the control).
	dot := three(62, 700, 5, "f")
	if got, n := vectorSpans(t, prose+dot+" 0.5 w 72 690 m 72 720 l S"); len(got) != 0 || n != 0 {
		t.Errorf("a dot an axis crosses: spans %q, VectorMaths %d; want none", got, n)
	}
	if got, n := vectorSpans(t, prose+dot+" 0.5 w 95 690 m 95 720 l S"); len(got) != 1 || n != 1 {
		t.Errorf("a dot beside an axis: spans %q, VectorMaths %d; want one", got, n)
	}
	// Two formulas with a word between them are two: the reach does not cross prose.
	between := three(62, 700, 7, "f") + " BT /F1 10 Tf 1 0 0 1 88 700 Tm (and) Tj ET" + three(106, 700, 7, "f")
	if got, n := vectorSpans(t, prose+between); len(got) != 2 || n != 2 {
		t.Errorf("prose between two formulas: spans %q, VectorMaths %d; want two", got, n)
	}
	// A fraction's numerator above the line's band joins the formula beside it: the region reaches its top (y 714 in
	// PDF space is 78 from the page's top).
	frac := three(62, 700, 7, "f") + glyphPath(86, 708, 6, "f")
	if got, rects, n := vectorSpansAt(t, prose+frac); len(got) != 1 || n != 1 || rects[0][1] > 78.5 {
		t.Errorf("a fraction's numerator: spans %q at %v, VectorMaths %d; want one formula reaching its top", got, rects, n)
	}
	// "x, y" set tight: the comma between two formulas is prose, so they are two, not one picture over the comma.
	tight := three(62, 700, 7, "f") + " BT /F1 10 Tf 1 0 0 1 84 700 Tm (,) Tj ET" + three(89.3, 700, 7, "f")
	if got, n := vectorSpans(t, prose+tight); len(got) != 2 || n != 2 {
		t.Errorf("a comma between two formulas set tight: spans %q, VectorMaths %d; want two", got, n)
	}
	// A rounded box drawn behind a word (a key cap) holds prose: no formula.
	keycap := " 0.8 g 100 697 m 136 697 l 140 697 140 711 136 711 c 104 711 l 100 711 100 697 104 697 c 100 697 m 100 697 100 697 100 697 c 100 697 100 697 100 697 c h f 0 g" +
		" BT /F1 10 Tf 1 0 0 1 106 700 Tm (key) Tj ET"
	if got, n := vectorSpans(t, prose+keycap); len(got) != 0 || n != 0 {
		t.Errorf("a rounded box behind a word: spans %q, VectorMaths %d; want none", got, n)
	}
}

// TestTheStageReadsNoPathAFormulaTook — D11's consumed-once pin: a path whose rule the carve-out took (named by its
// index, `pageShape.path`), or that stands inside a formula's box, is never read again as maths drawn as shapes.
func TestTheStageReadsNoPathAFormulaTook(t *testing.T) {
	prose := []textRun{{text: "We have", x: 20, y: 700, width: 37, size: 10, decoded: true, mcid: -1}}
	path := drawnPath{box: [4]float64{60, 701, 66, 707}, filled: true, curved: true, ops: 9, span: opSpan{0, 1}, mcid: -1, clipBox: noClip}
	page := [4]float64{0, 0, 612, 792}
	if got, _ := vectorMathsRuns([]drawnPath{path}, nil, nil, prose, page); len(got) != 1 {
		t.Fatalf("stimulus: a fill beside prose is a formula, got %d", len(got))
	}
	if got, _ := vectorMathsRuns([]drawnPath{path}, map[int]bool{0: true}, nil, prose, page); len(got) != 0 {
		t.Errorf("a path a formula's rule was cut from: %d formulas, want none", len(got))
	}
	carved := []carvedFormula{{box: [4]float64{58, 699, 70, 709}}}
	if got, _ := vectorMathsRuns([]drawnPath{path}, nil, carved, prose, page); len(got) != 0 {
		t.Errorf("a path inside a formula's box: %d formulas, want none", len(got))
	}
}

// TestAPieceNamesThePathItWasCutFrom — the join key (P05.S01's deepdive pin): in the export's one walk every piece
// names the path painted with it, a form drawn twice gives two paths and its pieces two different indexes, and the
// carve-out answers the paths its rules were cut from.
func TestAPieceNamesThePathItWasCutFrom(t *testing.T) {
	form := "<< /Type /XObject /Subtype /Form /BBox [0 0 50 10] /Length 13 >>\nstream\n0 0 40 1 re f\nendstream"
	pdf := pageWith("q 1 0 0 1 100 600 cm /Fm1 Do Q q 1 0 0 1 100 500 cm /Fm1 Do Q 10 10 30 2 re f", "/XObject << /Fm1 6 0 R >>", "", "", nil, form)
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pr, err := readPageExportShapes(ctx, pageAt(ctx, nil, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.paths) != 3 || len(pr.shapes) != 3 {
		t.Fatalf("stimulus: %d paths and %d pieces, want 3 and 3", len(pr.paths), len(pr.shapes))
	}
	seen := map[int]bool{}
	for i, s := range pr.shapes {
		if s.path < 0 || s.path >= len(pr.paths) || pr.paths[s.path].box != s.box {
			t.Errorf("piece %d (%v) names path %d", i, s.box, s.path)
		}
		seen[s.path] = true
	}
	if len(seen) != 3 {
		t.Errorf("the pieces name %d paths, want 3 (a form drawn twice is two paths)", len(seen))
	}
	if sh, _ := readPageShapes(ctx, pageAt(ctx, nil, 1)); len(sh.shapes) != 3 || sh.shapes[0].path != -1 {
		t.Errorf("the map reader keeps no paths, so its pieces name none: %+v", sh.shapes)
	}
	// The carve-out on a TeX page with five rules answers the paths they came from, and the page draws no maths as shapes.
	tex := texFixture(t, "unicode.pdf")
	tctx, err := pdfread.Validated(tex, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	tp := pageAt(tctx, nil, 1)
	tr, err := readPageExportShapes(tctx, tp)
	if err != nil {
		t.Fatal(err)
	}
	visibleRuns(&tr, visibleBoxOf(tp))
	runs, _, mc := carveMathsWith(tr.runs, tr.shapes, false)
	if len(mc.consumedPaths) < 5 {
		t.Errorf("the carve-out names %d consumed paths, want the fixture's 5 rules' (or more)", len(mc.consumedPaths))
	}
	if v, _ := vectorMathsRuns(tr.paths, mc.consumedPaths, mc.formulas, runs, visibleBoxOf(tp)); len(v) != 0 {
		t.Errorf("a TeX page drew %d formulas as shapes, want none", len(v))
	}
}

// TestTheTagsDoNotDrawAFormulasEdges — the stage groups paths as an untagged page's (code review of P05.S01): a glyph
// on the line touching a shape that reaches far above it are one group however the book tagged them, and that group is
// too tall for a line, so nothing is read — where grouping by marked content would have cut the glyph loose and read it.
func TestTheTagsDoNotDrawAFormulasEdges(t *testing.T) {
	prose := " BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj ET"
	glyph := glyphPath(62, 700, 7, "") + glyphPath(70, 700, 7, "") + glyphPath(78, 700, 7, "f")
	tall := " 84 705 m 85 760 l 86 760 l 87 705 c h f"
	if got, n := vectorSpans(t, prose+glyph); len(got) != 1 || n != 1 {
		t.Fatalf("stimulus: the glyphs alone are a formula: spans %q, VectorMaths %d", got, n)
	}
	tagged := " /Figure <</MCID 1>> BDC" + glyph + " EMC /Figure <</MCID 2>> BDC" + tall + " EMC"
	if got, n := vectorSpans(t, prose+tagged); len(got) != 0 || n != 0 {
		t.Errorf("glyphs touching a tall shape tagged apart: spans %q, VectorMaths %d; want none (one group, too tall)", got, n)
	}
}

// TestAFormulaOnALineThatFallsBackToTextKeepsItsSpan — the P05 phase-close review: a line whose runs' starts do not
// reproduce its text is written unstyled, and a formula on it is still a span with its region, so a formula the read
// counted is sent to the crop door and written. A line with no formula keeps the one plain span it always had.
func TestAFormulaOnALineThatFallsBackToTextKeepsItsSpan(t *testing.T) {
	sp := displaySpace{box: [4]float64{0, 0, 200, 200}, w: 200, h: 200}
	formula := textRun{text: FormulaUnreadable, x: 60, y: 100, size: 10, math: 1, vector: true, mathBox: [4]float64{60, 98, 80, 108}}
	ln := textLine{text: "We have something else", runs: []textRun{{text: "We have", x: 20, y: 100, size: 10}, formula}, starts: []int{0, 99}}
	if lineSpans(sp, PageLinkSet{}, ln) != nil {
		t.Fatal("stimulus: the line's starts reproduce its text, so it never falls back")
	}
	unstyled := 0
	got := exportParagraph(sp, PageLinkSet{}, []textLine{ln}, false, &unstyled).Spans
	if unstyled != 1 {
		t.Fatalf("stimulus: the line is not written unstyled (%d)", unstyled)
	}
	var maths []ExportSpan
	for _, s := range got {
		if s.Math != nil {
			maths = append(maths, s)
		}
	}
	if len(maths) != 1 || maths[0].Text != FormulaUnreadable || !maths[0].Math.Vector || maths[0].Math.Rect[0] != 0.3 {
		t.Errorf("a formula on an unstyled line: spans %+v, want its one span with its region", got)
	}
	plain := textLine{text: "We have none", runs: []textRun{{text: "We have", size: 10}, {text: "none", size: 10}}, starts: []int{0, 99}}
	if got := unstyledLine(sp, plain); len(got) != 1 || got[0].Text != "We have none" || got[0].Math != nil {
		t.Errorf("a line with no formula: %+v, want its text as one plain span", got)
	}
}

// TestTheShapeStageStopsAtItsBudgetAndSaysSo — the P05 phase-close review: the stage held every group against every
// prose run and every growth against every group, unbounded (10,000 paths beside 10,000 runs took 11 s). Past
// `vectorBudget` it reads nothing and answers true, which the export counts on the page.
func TestTheShapeStageStopsAtItsBudgetAndSaysSo(t *testing.T) {
	prose := []textRun{{text: "We have", x: 20, y: 700, width: 37, size: 10, decoded: true, mcid: -1}}
	path := drawnPath{box: [4]float64{60, 701, 66, 707}, filled: true, curved: true, ops: 9, span: opSpan{0, 1}, mcid: -1, clipBox: noClip}
	page := [4]float64{0, 0, 612, 792}
	got, spent := vectorMathsRuns([]drawnPath{path}, nil, nil, prose, page)
	if len(got) != 1 || spent {
		t.Fatalf("stimulus: within its budget the stage finds the formula: %d, spent %v", len(got), spent)
	}
	defer func(b int) { vectorBudget = b }(vectorBudget)
	vectorBudget = 1
	if got, spent := vectorMathsRuns([]drawnPath{path}, nil, nil, prose, page); len(got) != 0 || !spent {
		t.Errorf("past its budget: %d formulas, spent %v; want none and true", len(got), spent)
	}
	// The export counts it on the page, and finds no formula there.
	fonts := map[string]string{"F1": "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	d, err := ExportReadWith(context.Background(), pageWith(" BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj ET"+glyphPath(62, 700, 7, "f"), "", "", "", fonts), nil, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if f := d.Pages[0].Formulas; f.VectorBudget != 1 || f.VectorMaths != 0 {
		t.Errorf("the export past the budget: VectorBudget %d, VectorMaths %d; want 1 and 0", f.VectorBudget, f.VectorMaths)
	}
}

// TestAPageTheCarveOutCappedIsNotReadForShapes — the P05 phase-close review: past `mathRegionCap` a formula is text
// again and its rules are no formula's, so the shape stage would read its drawn parts as a second formula. A capped page
// is not read for shapes, and it is counted as unchecked.
func TestAPageTheCarveOutCappedIsNotReadForShapes(t *testing.T) {
	fonts := map[string]string{
		"F1": "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"F2": "<< /Type /Font /Subtype /Type1 /BaseFont /CMMI10 /Encoding /WinAnsiEncoding /FirstChar 97 /LastChar 120 /Widths [529 429 433 520 466 496 477 576 345 412 521 298 878 600 485 503 446 451 469 361 572 485 716 572] >>",
	}
	content := " BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj ET" + glyphPath(62, 700, 7, "f") + glyphPath(70, 700, 7, "f") + glyphPath(78, 700, 7, "f") +
		" BT /F1 10 Tf 1 0 0 1 20 500 Tm (We have) Tj /F2 10 Tf 1 0 0 1 60 500 Tm (x) Tj 1 0 0 1 70 500 Tm (y) Tj" +
		" /F1 10 Tf 1 0 0 1 90 500 Tm (for every one of them.) Tj ET"
	read := func() ExportFormulas {
		d, err := ExportReadWith(context.Background(), pageWith(content, "", "", "", fonts), nil, ExportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return d.Pages[0].Formulas
	}
	if f := read(); f.Inline != 1 || f.OverCap != 0 || f.VectorMaths != 1 || f.VectorBudget != 0 {
		t.Fatalf("stimulus: uncapped, the page has its glyph formula and its shape formula: %+v", f)
	}
	defer func(c int) { mathRegionCap = c }(mathRegionCap)
	mathRegionCap = 0
	if f := read(); f.OverCap == 0 || f.VectorMaths != 0 || f.VectorBudget != 1 {
		t.Errorf("a capped page: %+v, want OverCap, no shape formula and VectorBudget 1", f)
	}
}

// noClip is the clip a walk starts with (`runGState.clip`): a hand-built path carries it, as every walked one does.
var noClip = [4]float64{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
