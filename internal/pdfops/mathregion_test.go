package pdfops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfread"
)

// The maths carve-out's tests (PLAN-pdf-maths P02.S01 T03-T04; grill acceptance "Fixture, exactly", "Nothing else
// moves", and the four counted causes). Each asserts its stimulus before it grades the response.

// exportLayoutOf reads page 1 of a fixture through the export reader's layout door.
func exportLayoutOf(t *testing.T, pdf []byte) (pageLayout, ExportVisibility) {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	l, _, vis, err := readPageExportLayout(ctx, pageAt(ctx, nil, 1), ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return l, vis
}

// mathFaceGlyphs counts the glyphs of a page's visible runs set in a maths face: the stimulus every fixture test needs.
func mathFaceGlyphs(t *testing.T, pdf []byte) int {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pg := pageAt(ctx, nil, 1)
	pr, err := readPageShapes(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	visibleRuns(&pr, visibleBoxOf(pg))
	n := 0
	for _, r := range pr.runs {
		if mathFaceOf(r.baseFont) != notMathFace {
			n += len(r.glyphs)
		}
	}
	return n
}

// glyphMultiset is a string's characters with white space dropped, sorted: expected.json's region comparison.
func glyphMultiset(s string) string {
	var rs []rune
	for _, r := range s {
		if !unicode.IsSpace(r) {
			rs = append(rs, r)
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i] < rs[j] })
	return string(rs)
}

// TestTheFixtureFormulasAreFoundExactly: on each committed TeX fixture page 1 holds exactly expected.json's eight
// formulas — each region's glyphs the hand-written region, its display flag the source's, its linear text the
// hand-written alt under the alt rule — and no glyph in a maths face is left outside a region. `lmodern.pdf` is the
// same body in Latin Modern (LMMathItalic, LMMathSymbols, LMMathExtension), built with the corpus instrument's own TeX
// tree (lmodern.tex's header).
func TestTheFixtureFormulasAreFoundExactly(t *testing.T) {
	e := texExpectation(t)
	for _, name := range []string{"unicode.pdf", "builtin.pdf", "lmodern.pdf"} {
		t.Run(name, func(t *testing.T) {
			if _, err := os.Stat("testdata/tex/" + name); err != nil {
				t.Fatalf("%s is not in testdata/tex: %v", name, err)
			}
			pdf := texFixture(t, name)
			if n := mathFaceGlyphs(t, pdf); n < 20 {
				t.Fatalf("stimulus: page 1 sets %d glyphs in a maths face, want the fixture's formulas", n)
			}
			l, _ := exportLayoutOf(t, pdf)
			if len(l.formulas) != len(e.Formulas) {
				for _, f := range l.formulas {
					t.Logf("found %q (%q)", f.glyphs, f.text)
				}
				t.Fatalf("%d regions, want %d", len(l.formulas), len(e.Formulas))
			}
			for i, f := range l.formulas {
				want := e.Formulas[i]
				if glyphMultiset(f.glyphs) != glyphMultiset(want.Region) {
					t.Errorf("formula %d (%s): region holds %q, want %q", i+1, want.Source, f.glyphs, want.Region)
				}
				if f.display != want.Display {
					t.Errorf("formula %d (%s): display %v, want %v", i+1, want.Source, f.display, want.Display)
				}
				if !altEqual(f.text, want.Alt) {
					t.Errorf("formula %d (%s): linear text %q, want %q under the alt rule", i+1, want.Source, f.text, want.Alt)
				}
			}
			if l.formulaCounts.Inline != 7 || l.formulaCounts.Display != 1 {
				t.Errorf("counts %+v, want 7 inline and 1 display", l.formulaCounts)
			}
			for _, p := range l.paragraphs {
				for _, ln := range p.lines {
					for _, r := range ln.runs {
						if r.math == 0 && mathFaceOf(r.baseFont) != notMathFace {
							t.Errorf("a glyph in a maths face is outside every region: %q (%s)", r.text, r.baseFont)
						}
					}
				}
			}
		})
	}
}

// exportBlockKind is the docmodel kind expected.json spells for an export role.
func exportBlockKind(role string) string {
	switch {
	case role == formulaRole:
		return "formula"
	case role == "LI":
		return "listitem"
	case strings.HasPrefix(role, "H"):
		return "heading"
	}
	return "paragraph"
}

// TestTheFixtureBlocksAreTheSourcesParagraphs: page 1 of the export reads as the LaTeX source's blocks — the display
// formula a block of its own that parts its paragraph — and not the 31 one-line paragraphs it read before the carve-out.
func TestTheFixtureBlocksAreTheSourcesParagraphs(t *testing.T) {
	e := texExpectation(t)
	pdf := texFixture(t, "unicode.pdf")
	if n := mathFaceGlyphs(t, pdf); n < 20 {
		t.Fatalf("stimulus: %d maths-face glyphs", n)
	}
	d, err := ExportRead(context.Background(), pdf, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range d.Pages[0].Blocks {
		if b.Paragraph.Running {
			continue
		}
		got = append(got, exportBlockKind(b.Role)+" "+b.Paragraph.Text())
	}
	// The page number is read as a paragraph of its own, not as a running footer: centred under a one-column body it
	// overlaps the body's extent, so `columnsOf` keeps it in the body's cluster and `runningLinesOf` never sees a second
	// cluster. That is so with the carve-out off too (measured: cap 0, the 31-paragraph reading) — a reading the carve-out
	// does not change, and expected.json's blocks leave out. It must stand alone and last.
	if n := len(got); n > 0 && got[n-1] == "paragraph 1" {
		got = got[:n-1]
	} else {
		t.Errorf("the page number is not the last block, alone: %q", got)
	}
	if len(got) != len(e.Blocks) {
		t.Fatalf("%d blocks, want %d:\n%s", len(got), len(e.Blocks), strings.Join(got, "\n"))
	}
	for i, b := range e.Blocks {
		if !strings.HasPrefix(got[i], b.Kind+" "+b.Starts) {
			t.Errorf("block %d is %q, want a %s starting %q", i+1, got[i], b.Kind, b.Starts)
		}
	}
	// The formula block is one span, a display formula; an inline formula is a Math span inside its sentence.
	inline := 0
	for _, b := range d.Pages[0].Blocks {
		for _, s := range b.Paragraph.Spans {
			if s.Math == nil {
				continue
			}
			if s.Math.Display != (b.Role == formulaRole) {
				t.Errorf("span %q display %v in a %s block", s.Text, s.Math.Display, b.Role)
			}
			if r := s.Math.Rect; r[2] <= r[0] || r[3] <= r[1] {
				t.Errorf("span %q has an empty rect %v", s.Text, r)
			}
			if strings.TrimSpace(s.Text) != s.Text {
				t.Errorf("formula span %q carries white space: the space either side of a formula is the sentence's", s.Text)
			}
			if !s.Math.Display {
				inline++
			}
		}
		if b.Role == formulaRole && (len(b.Paragraph.Spans) != 1 || b.Paragraph.Spans[0].Math == nil) {
			t.Errorf("the formula block is %d spans, want one Math span", len(b.Paragraph.Spans))
		}
	}
	if inline != 7 {
		t.Errorf("%d inline Math spans, want 7", inline)
	}
	if f := d.Pages[0].Formulas; f.Inline != 7 || f.Display != 1 {
		t.Errorf("ExportPage.Formulas = %+v", f)
	}
}

// TestTheProposerDoesNotSeeTheCarveOut: the tag proposer's output for the fixture's maths page is the bytes T01 recorded
// before the carve-out existed (D5's proposer pin): the carve-out is the export reader's alone.
func TestTheProposerDoesNotSeeTheCarveOut(t *testing.T) {
	pdf := texFixture(t, "unicode.pdf")
	if n := mathFaceGlyphs(t, pdf); n < 20 {
		t.Fatalf("stimulus: %d maths-face glyphs", n)
	}
	if l, _ := exportLayoutOf(t, pdf); len(l.formulas) == 0 {
		t.Fatal("stimulus: the export reader found no formula, so the proposer's bytes prove nothing")
	}
	p, err := ProposeTags(pdf)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "dbc4293b3bcd50486ea6238529179ae107b05e2421372f2dbc9dd6ce18e149d4" {
		t.Errorf("ProposeTags(unicode.pdf) is %d bytes, sha256 %s: not T01's baseline", len(b), got)
	}
}

// TestTheFixturePageNumberStandsAloneAndNoCellRows: the carve-out leaves the page number a paragraph of its own (it had
// joined a cell-rows stretch, the reason P02.S01's acceptance re-checks it) and cellRowsOf finds no stretch on the page.
// The page number is not a RUNNING footer, before the carve-out or after it: `runningLinesOf` reads only a cluster set
// apart from the body, and a centred number under a one-column body is in the body's cluster (`columnsOf`).
func TestTheFixturePageNumberStandsAloneAndNoCellRows(t *testing.T) {
	l, _ := exportLayoutOf(t, texFixture(t, "unicode.pdf"))
	if len(l.formulas) != 8 {
		t.Fatalf("stimulus: %d formulas", len(l.formulas))
	}
	var lines []textLine
	for _, p := range l.paragraphs {
		lines = append(lines, p.lines...)
	}
	if last := l.paragraphs[len(l.paragraphs)-1]; last.text() != "1" || len(last.lines) != 1 {
		t.Errorf("the last paragraph is %q, want the page number alone", last.text())
	}
	if st, _ := cellRowsOf(lines); len(st) != 0 {
		t.Errorf("cellRowsOf found %d stretches on the fixture page", len(st))
	}
	if l.columns != 1 {
		t.Errorf("%d columns, want 1", l.columns)
	}
}

// TestTheFaceTableNamesMathsFacesOnly: the table matches after the subset tag, never a text face of the family, never
// Symbol.
func TestTheFaceTableNamesMathsFacesOnly(t *testing.T) {
	for name, want := range map[string]mathFace{
		"DTDEJW+CMMI10": mathLetters, "CMMI7": mathLetters, "EDDMDC+CMSY10": mathSymbols, "WIAYYA+CMEX10": mathExtension,
		"ABCDEF+MSBM10": mathSymbols, "LMMathItalic10-Regular": mathLetters, "LatinModernMath-Regular": mathUnicode,
		"STIXTwoMath-Regular": mathUnicode, "CambriaMath": mathUnicode, "Cambria-Math": mathUnicode,
		"TeXGyreTermesMath-Regular": mathUnicode, "MathJax_Size2-Regular": mathExtension, "MathJax_Main": mathUnicode,
		"HBMREL+CMR10": notMathFace, "CMBX12": notMathFace, "Symbol": notMathFace, "TeXGyreTermes-Regular": notMathFace,
		"Cambria": notMathFace, "Abcdef+CMMI10": notMathFace, // a tag is six capitals
		"DFTNIV+StandardSymL-Slant_167": mathLetters, "StandardSymL": notMathFace,
		"EFITWA+PazoMath": mathLetters, "BTIYUW+PazoMath-Italic": mathLetters, "NWLOAZ+PazoMathBlackboardBold": mathSymbols,
		"YPYVES+stmary10": mathSymbols, "ZZVTUT+URWPalladioL-Ital": notMathFace, "NYTWBJ+URWPalladioL-Roma": notMathFace,
	} {
		if got := mathFaceOf(name); got != want {
			t.Errorf("mathFaceOf(%q) = %d, want %d", name, got, want)
		}
	}
	for _, row := range mathFaceRows {
		if row.from == "" {
			t.Errorf("row %q has no provenance", row.prefix)
		}
	}
}

// glyphRun builds a run of one glyph per rune, at x, each advance w and a word gap before every space-separated word.
func mathGlyphRun(text, font string, x, y, size, w float64) textRun {
	r := textRun{baseFont: font, x: x, y: y, size: size, decoded: true, mcid: -1}
	gap := false
	for _, c := range text {
		if c == ' ' {
			gap = true
			continue
		}
		g := runGlyph{text: string(c), decoded: true, advance: w}
		if gap {
			g.kern, g.wordBefore = 0.4*size, true
			r.text += " "
		}
		gap = false
		r.text += string(c)
		r.glyphs = append(r.glyphs, g)
		r.width += g.kern + g.advance
	}
	r.codes = len(r.glyphs)
	return r
}

// TestARunIsCutAtGlyphs: prose and a formula's text-face parts in one run are cut at the glyph, so the region takes "= 2"
// and the prose keeps "holds" — and each part rebuilds from its glyphs.
func TestARunIsCutAtGlyphs(t *testing.T) {
	we := mathGlyphRun("we have", "CMR10", 50, 500, 10, 5)
	x := mathGlyphRun("x", "CMMI10", we.x+we.width+3, 500, 10, 5)
	rest := mathGlyphRun("= 2 holds", "CMR10", x.x+x.width+2, 500, 10, 5)
	runs := []textRun{we, x, rest}
	if mathFaceOf(x.baseFont) == notMathFace || mathFaceOf(rest.baseFont) != notMathFace || !strings.Contains(rest.text, "holds") {
		t.Fatal("stimulus: a maths-face x beside a prose run holding both the formula's text and prose")
	}
	out, _, mc := carveMaths(runs, nil)
	if len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x=2") {
		t.Fatalf("formulas %+v, want one holding x=2", mc.formulas)
	}
	var texts []string
	for _, r := range out {
		texts = append(texts, r.text)
		if r.math == 0 && len(r.glyphs) > 0 && !glyphsRebuild(r) {
			t.Errorf("part %q does not rebuild from its glyphs", r.text)
		}
	}
	if got := strings.Join(texts, "|"); got != "we have|x = 2|holds" {
		t.Errorf("runs are %q", got)
	}
	// The synthetic run stands where the formula is drawn and says which formula it is; the parts keep their own place.
	f := mc.formulas[0]
	for _, r := range out {
		switch r.text {
		case "x = 2":
			if r.math != 1 || r.display || r.glyphs != nil || r.x != f.box[0] || r.x+r.width != f.box[2] || r.y != 500 || r.x != x.x || r.mathBox != f.box {
				t.Errorf("the formula's run is at x %.1f width %.1f (math %d, display %v); want formula 1 across its box %v from x's %.1f", r.x, r.width, r.math, r.display, f.box, x.x)
			}
		case "holds":
			if r.math != 0 || r.x <= f.box[2] || r.x+r.width != rest.x+rest.width {
				t.Errorf("holds is at %.1f-%.1f, want after the formula and ending where its run did (%.1f)", r.x, r.x+r.width, rest.x+rest.width)
			}
		}
	}
}

// TestARunThatDoesNotRebuildIsKeptWholeAndCounted: a run whose glyphs do not rebuild its text is never cut — it is taken
// whole or not at all — and a region taking it counts it Unsplittable.
func TestARunThatDoesNotRebuildIsKeptWholeAndCounted(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 100, 500, 10, 5)
	odd := mathGlyphRun("=2", "CMR10", 107, 500, 10, 5)
	odd.text = "= 2" // the glyphs say "=2"
	if glyphsRebuild(odd) {
		t.Fatal("stimulus: the run must not rebuild from its glyphs")
	}
	_, _, mc := carveMaths([]textRun{x, odd}, nil)
	if mc.counts.Unsplittable != 1 {
		t.Errorf("Unsplittable = %d, want 1", mc.counts.Unsplittable)
	}
	ok := odd
	ok.text = "=2"
	if _, _, mc := carveMaths([]textRun{x, ok}, nil); mc.counts.Unsplittable != 0 || len(mc.formulas) != 1 {
		t.Errorf("a run that rebuilds counted %+v", mc.counts)
	}
}

// TestPastTheRuleBudgetNoBarIsMatched: lowered below the page's rules × glyphs, the budget leaves every rule unmatched and
// counts them; the fixture's fractions then lose their (a)/(b).
func TestPastTheRuleBudgetNoBarIsMatched(t *testing.T) {
	pdf := texFixture(t, "unicode.pdf")
	l, _ := exportLayoutOf(t, pdf)
	if l.formulaCounts.RuleBudget != 0 || !strings.Contains(l.formulas[3].text, ")/(") {
		t.Fatalf("stimulus: under the budget the display fraction is read (%q, %+v)", l.formulas[3].text, l.formulaCounts)
	}
	orig := mathRuleBudget
	defer func() { mathRuleBudget = orig }()
	mathRuleBudget = 10
	l, _ = exportLayoutOf(t, pdf)
	if l.formulaCounts.RuleBudget != 5 {
		t.Errorf("RuleBudget = %d, want the fixture's 5 rules", l.formulaCounts.RuleBudget)
	}
	for _, f := range l.formulas {
		if strings.Contains(f.text, ")/(") || strings.Contains(f.text, "√(") {
			t.Errorf("%q read a bar past the budget", f.text)
		}
	}
	// K5: the budget is the glyphs looked at across EVERY pass of the fixed points, not one pass's rules × glyphs. At
	// half of what the fixture's matching looks at in all, some rule is left and counted, and no more than the budget and
	// one look's worth of glyphs is spent.
	mathRuleBudget = orig
	_, _, full := carveMaths(fixtureRuns(t, pdf))
	if full.ruleLooks == 0 || full.counts.RuleBudget != 0 {
		t.Fatalf("stimulus: under the default budget the matching looks (%d) and leaves nothing (%+v)", full.ruleLooks, full.counts)
	}
	mathRuleBudget = full.ruleLooks / 2
	_, _, half := carveMaths(fixtureRuns(t, pdf))
	if half.counts.RuleBudget == 0 || half.ruleLooks >= full.ruleLooks {
		t.Errorf("at half the looks (%d of %d) RuleBudget = %d and %d looked at; want rules left, fewer looks", mathRuleBudget, full.ruleLooks, half.counts.RuleBudget, half.ruleLooks)
	}
}

// fixtureRuns is page 1's visible runs and shapes, as the export reader hands them to the carve-out.
func fixtureRuns(t *testing.T, pdf []byte) ([]textRun, []pageShape) {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pg := pageAt(ctx, nil, 1)
	pr, err := readPageShapes(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	visibleRuns(&pr, visibleBoxOf(pg))
	return pr.runs, pr.shapes
}

// TestPastTheCapTheRestStayText: a page's regions past mathRegionCap stay text and are counted OverCap.
func TestPastTheCapTheRestStayText(t *testing.T) {
	pdf := texFixture(t, "unicode.pdf")
	full, _ := exportLayoutOf(t, pdf)
	if len(full.formulas) != 8 || full.formulaCounts.OverCap != 0 {
		t.Fatalf("stimulus: 8 formulas under the cap, got %d (%+v)", len(full.formulas), full.formulaCounts)
	}
	defer func(c int) { mathRegionCap = c }(mathRegionCap)
	mathRegionCap = 3
	l, _ := exportLayoutOf(t, pdf)
	if len(l.formulas) != 3 || l.formulaCounts.OverCap != 5 {
		t.Errorf("%d formulas, %+v; want 3 kept and 5 OverBound", len(l.formulas), l.formulaCounts)
	}
	// Which three: the first in page order, top to bottom, each whole (K16).
	for i := 0; i < len(l.formulas) && i < 3; i++ {
		if l.formulas[i].glyphs != full.formulas[i].glyphs || l.formulas[i].box != full.formulas[i].box {
			t.Errorf("kept formula %d is %q at %v, want the page's formula %d, %q at %v", i, l.formulas[i].glyphs, l.formulas[i].box, i+1, full.formulas[i].glyphs, full.formulas[i].box)
		}
	}
	maths := 0
	for _, p := range l.paragraphs {
		for _, ln := range p.lines {
			for _, r := range ln.runs {
				if r.math == 0 && mathFaceOf(r.baseFont) != notMathFace {
					maths++
				}
			}
		}
	}
	if maths == 0 {
		t.Error("past the cap no maths glyph stayed text")
	}
}

// TestARegionWithNoReadableGlyphIsSaidInWords: a region whose glyphs have no text gets the fixed words and is counted
// Unreadable, and its undecoded glyphs are consumed by it (G2).
func TestARegionWithNoReadableGlyphIsSaidInWords(t *testing.T) {
	r := mathGlyphRun("ab", "CMSY10", 100, 500, 10, 5)
	for i := range r.glyphs {
		r.glyphs[i].text, r.glyphs[i].decoded = "", false
	}
	r.text, r.decoded = "", false // the walker writes nothing for a code with no text
	prose := mathGlyphRun("see", "CMR10", 60, 500, 10, 5)
	if r.decoded || joinsALine(r) || mathFaceOf(r.baseFont) == notMathFace {
		t.Fatal("stimulus: an undecoded run in a maths face, which no line would take")
	}
	out, _, mc := carveMaths([]textRun{prose, r}, nil)
	if mc.counts.Unreadable != 1 || len(mc.formulas) != 1 || mc.formulas[0].text != mathUnreadable {
		t.Fatalf("formulas %+v counts %+v", mc.formulas, mc.counts)
	}
	if mc.unread != 2 {
		t.Errorf("consumed %d undecoded glyphs, want 2", mc.unread)
	}
	found := false
	for _, o := range out {
		found = found || o.text == mathUnreadable
	}
	if !found {
		t.Error("no synthetic run carries the fixed words")
	}
}

// TestARunKeptWholeGivesUpItsUnreadGlyphs (K11): a run whose glyphs do not rebuild its text is one atom; taken into a
// region, every glyph of it the page counts as unread is the region's, not only a per-glyph atom's.
func TestARunKeptWholeGivesUpItsUnreadGlyphs(t *testing.T) {
	r := textRun{baseFont: "CMSY10", x: 100, y: 500, size: 10, width: 15, mcid: -1, text: "a  ", codes: 3,
		glyphs: []runGlyph{{text: "a", decoded: true, advance: 5}, {advance: 5}, {advance: 5}}}
	if glyphsRebuild(r) || r.decoded {
		t.Fatal("stimulus: an undecoded run whose glyphs do not rebuild its text")
	}
	mc := mathCarveOf([]textRun{r})
	if len(mc.formulas) != 1 || mc.unread != 2 {
		t.Errorf("formulas %+v, unread %d; want one formula consuming the run's 2 unread glyphs", mc.formulas, mc.unread)
	}
}

// TestOneUnreadGlyphAloneIsNotAFormula: a region that is exactly one glyph reading as nothing is released — beamer's
// itemize bullet, MSAM7's `trianglerightsld`, which no name list Nib carries reads (T03e) — so it stays an unread glyph
// counted where it was before the carve-out, never the words "formula, not readable as text". Two such glyphs together,
// or one beside a glyph that reads, stay a formula.
func TestOneUnreadGlyphAloneIsNotAFormula(t *testing.T) {
	unread := func(text string, x float64) textRun {
		r := mathGlyphRun(text, "MSAM7", x, 500, 7, 5)
		for i := range r.glyphs {
			r.glyphs[i].text, r.glyphs[i].decoded = "", false
		}
		r.text, r.decoded = "", false
		return r
	}
	bullet := unread("b", 100)
	item := mathGlyphRun("first item", "CMR10", 110, 500, 10, 5)
	if mathFaceOf(bullet.baseFont) == notMathFace || len(bullet.glyphs) != 1 || bullet.decoded || !eligibleForMaths(bullet, mathFaceOf(bullet.baseFont)) {
		t.Fatal("stimulus: one undecoded glyph in a maths face, eligible for a region")
	}
	out, _, mc := carveMaths([]textRun{bullet, item}, nil)
	if len(mc.formulas) != 0 || mc.counts.Unreadable != 0 || mc.unread != 0 {
		t.Errorf("one unread glyph alone read as %+v (counts %+v, consumed %d)", mc.formulas, mc.counts, mc.unread)
	}
	for _, o := range out {
		if o.math > 0 || o.text == mathUnreadable {
			t.Errorf("a synthetic run %q stands for one unread glyph", o.text)
		}
	}
	// A glyph with a text Nib did not decode (a guess, not a reading) reads as nothing too.
	guessed := mathGlyphRun("b", "MSAM7", 100, 500, 7, 5)
	guessed.glyphs[0].decoded, guessed.decoded = false, false
	if guessed.glyphs[0].text == "" {
		t.Fatal("stimulus: an undecoded glyph that carries a text")
	}
	if _, _, mc := carveMaths([]textRun{guessed, item}, nil); len(mc.formulas) != 0 {
		t.Errorf("one undecoded glyph carrying a text read as %+v", mc.formulas)
	}
	// Two unread glyphs together stay one formula, said in words.
	if _, _, mc := carveMaths([]textRun{unread("ab", 100), item}, nil); len(mc.formulas) != 1 || mc.counts.Unreadable != 1 {
		t.Errorf("two unread glyphs read as %+v (counts %+v)", mc.formulas, mc.counts)
	}
	// A run of two glyphs kept whole (its glyphs do not rebuild its text) is one atom and two glyphs: it stays a formula.
	whole := unread("ab", 100)
	whole.text = "\ufffd"
	if glyphsRebuild(whole) || len(whole.glyphs) != 2 {
		t.Fatal("stimulus: a two-glyph run kept whole")
	}
	if _, _, mc := carveMaths([]textRun{whole, item}, nil); len(mc.formulas) != 1 || mc.counts.Unreadable != 1 {
		t.Errorf("a two-glyph unread run kept whole read as %+v (counts %+v)", mc.formulas, mc.counts)
	}
	// One glyph that reads, alone, is still a formula.
	if _, _, mc := carveMaths([]textRun{mathGlyphRun("x", "CMMI10", 100, 500, 10, 5), item}, nil); len(mc.formulas) != 1 {
		t.Errorf("x alone read as %+v", mc.formulas)
	}
	// One unread glyph beside a letter that reads stays in the formula.
	x := mathGlyphRun("x", "CMMI10", 106, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{unread("b", 100), x}, nil); len(mc.formulas) != 1 || mc.counts.Unreadable != 0 {
		t.Errorf("an unread glyph beside x read as %+v (counts %+v)", mc.formulas, mc.counts)
	}
}

// TestALoneBulletIsNotAFormula: LaTeX's itemize bullet is \textbullet, set in CMSY (OMS): a region that is that one glyph
// and nothing else is a list's label, not a formula. A bullet inside a formula stays in it.
func TestALoneBulletIsNotAFormula(t *testing.T) {
	bullet := mathGlyphRun("•", "CMSY10", 100, 500, 10, 4)
	item := mathGlyphRun("first item", "CMR10", 110, 500, 10, 5)
	if mathFaceOf(bullet.baseFont) == notMathFace {
		t.Fatal("stimulus: the bullet is set in a maths face")
	}
	if _, _, mc := carveMaths([]textRun{bullet, item}, nil); len(mc.formulas) != 0 {
		t.Errorf("a lone bullet read as %d formulas", len(mc.formulas))
	}
	a := mathGlyphRun("a", "CMMI10", 100, 500, 10, 5)
	dot := mathGlyphRun("·", "CMSY10", 106, 500, 10, 3)
	b := mathGlyphRun("b", "CMMI10", 110, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{a, dot, b}, nil); len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("a·b") {
		t.Errorf("a·b read as %+v", mc.formulas)
	}
}

// TestTheLinearTextHasOneCaller holds D6's one-linear-text pin: formulaLinearText is called from the carve-out once, and
// from nowhere else in the package's production code.
func TestTheLinearTextHasOneCaller(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "formulaLinearText" {
						calls = append(calls, name)
					}
				}
				return true
			})
		}
	}
	if len(calls) != 1 || !strings.HasSuffix(calls[0], "mathregion.go") {
		t.Errorf("formulaLinearText is called from %v, want once from mathregion.go", calls)
	}
}

// TestALineOpeningWithAFormulaHasNoListLabel: a line whose first run is a formula is never a list item, whatever its
// linear text looks like ("a)" reads as a label).
func TestALineOpeningWithAFormulaHasNoListLabel(t *testing.T) {
	f := textRun{text: "a)", math: 1, x: 100, y: 500, size: 10, width: 10}
	prose := textRun{text: "is the case", x: 113, y: 500, size: 10, width: 50}
	plain := f
	plain.math = 0
	if listMarker(textLine{runs: []textRun{plain, prose}, text: "a) is the case"}) != "a)" {
		t.Fatal("stimulus: the same line with a plain first run reads a label")
	}
	if m := listMarker(textLine{runs: []textRun{f, prose}, text: "a) is the case"}); m != "" {
		t.Errorf("a line opening with a formula reads the label %q", m)
	}
}

// TestAScriptOfMoreThanOneCharacterIsParenthesised: x^{10} reads x^(10), never x^10 (D6's linear-text pin) — the
// fixture's superscripts are all one character.
func TestAScriptOfMoreThanOneCharacterIsParenthesised(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 100, 500, 10, 5)
	ten := mathGlyphRun("10", "CMR7", 105.5, 503.6, 7, 3.5)
	if mathFaceOf(x.baseFont) == notMathFace || ten.y <= x.y || ten.size >= x.size {
		t.Fatal("stimulus: a maths-face x with a smaller raised 10 beside it")
	}
	_, _, mc := carveMaths([]textRun{x, ten}, nil)
	if len(mc.formulas) != 1 || mc.formulas[0].text != "x^(10)" {
		t.Errorf("formulas %+v, want one reading x^(10)", mc.formulas)
	}
}

// TestADisplayLineIsAParagraphOfItsOwn: lines the paragraph rule would join (one edge, one size, the usual step, the
// first full) are parted when either is a display formula's.
func TestADisplayLineIsAParagraphOfItsOwn(t *testing.T) {
	line := func(text string, y float64, display bool) textLine {
		r := textRun{text: text, x: 100, y: y, size: 10, width: 300, display: display}
		return textLine{runs: []textRun{r}, x0: 100, x1: 400, y: y, size: 10, text: text}
	}
	a, b := line("the quadratic formula reads", 512, false), line("x = (−b)/(2a)", 500, false)
	if breaksBefore(a, b, 400, 12, 5) {
		t.Fatal("stimulus: the paragraph rule joins the two lines when neither is a display")
	}
	if !breaksBefore(a, line("x = (−b)/(2a)", 500, true), 400, 12, 5) {
		t.Error("a display line joined the line above it")
	}
	if !breaksBefore(line("x = (−b)/(2a)", 512, true), line("where a ≠ 0", 500, false), 400, 12, 5) {
		t.Error("the line below joined a display line")
	}
}

// TestATextFaceLetterSetSolidOpensTheFormula: `\mathbf{E}(X)` — the E is the prose's bold face, so no seed holds it, and it
// is set solid against the opening bracket. One letter set solid on the left of a maths-face glyph or an opening bracket
// joins; a letter after a word space, a longer word, a letter after the formula and a letter in another face's
// position on another baseline do not (T03b, 2026-12-07).
func TestATextFaceLetterSetSolidOpensTheFormula(t *testing.T) {
	// Each line opens with a prose word, as an inline formula's does, so only this rule can take the letter
	// (`joinLines` takes nothing from a line with prose on it).
	carve := func(rs ...textRun) []carvedFormula {
		left := rs[0].x
		for _, r := range rs {
			left = math.Min(left, r.x)
		}
		_, _, mc := carveMaths(append([]textRun{mathGlyphRun("where", "CMR10", left-40, rs[0].y, 10, 5)}, rs...), nil)
		return mc.formulas
	}
	e := mathGlyphRun("E", "CMBX10", 100, 500, 10, 7)
	open := mathGlyphRun("(", "CMR10", 107, 500, 10, 4)
	x := mathGlyphRun("X", "CMMI10", 111, 500, 10, 8)
	shut := mathGlyphRun(")", "CMR10", 119, 500, 10, 4)
	if fs := carve(e, open, x, shut); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("E(X)") {
		t.Errorf("E(X) read as %+v, want one formula E(X)", fs)
	}
	d := mathGlyphRun("d", "CMR10", 100, 500, 10, 5.5)
	dx := mathGlyphRun("x", "CMMI10", 105.5, 500, 10, 5.7)
	if fs := carve(d, dx); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("dx") {
		t.Errorf("dx read as %+v, want one formula dx", fs)
	}
	// After a word space ("a (X)") the letter is prose.
	spaced := mathGlyphRun("a", "CMR10", 100, 500, 10, 5)
	open2 := mathGlyphRun("(", "CMR10", 108.3, 500, 10, 4)
	x2 := mathGlyphRun("X", "CMMI10", 112.3, 500, 10, 8)
	if fs := carve(spaced, open2, x2); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("(X") {
		t.Errorf("a (X read as %+v, want the formula (X without the word a", fs)
	}
	// A longer word set solid is still a word.
	word := mathGlyphRun("Proof", "CMBX10", 77, 500, 10, 6)
	if fs := carve(word, open, x, shut); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("(X)") {
		t.Errorf("Proof(X) read as %+v, want (X) alone", fs)
	}
	// A short word set solid before the bracket is an operator name a paper declared (/pending 1012: `\Ker(\D)`,
	// `\dist(x,C)`); after a word space it is still prose.
	ker := mathGlyphRun("Ker", "CMR10", 89, 500, 10, 6)
	if fs := carve(ker, open, x, shut); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("Ker(X)") {
		t.Errorf("Ker(X) read as %+v, want one formula Ker(X)", fs)
	}
	kerSpaced := mathGlyphRun("Ker", "CMR10", 85, 500, 10, 6)
	if fs := carve(kerSpaced, open, x, shut); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("(X)") {
		t.Errorf("Ker (X) read as %+v, want (X) alone", fs)
	}
	kerX := mathGlyphRun("Ker", "CMR10", 93, 500, 10, 6) // solid before the maths letter itself, no bracket
	if fs := carve(kerX, x, shut); len(fs) != 1 || strings.Contains(fs[0].glyphs, "K") {
		t.Errorf("KerX read as %+v, want no Ker in it", fs)
	}
	// A letter after the formula: "$x$s".
	xs := mathGlyphRun("x", "CMMI10", 100, 500, 10, 5.7)
	s := mathGlyphRun("s", "CMR10", 105.7, 500, 10, 4)
	if fs := carve(xs, s); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("x") {
		t.Errorf("xs read as %+v, want x alone", fs)
	}
	// A letter set solid against a closing bracket the region took: "(a) $x$".
	lab := mathGlyphRun("a", "CMR10", 100, 500, 10, 5)
	shut2 := mathGlyphRun(")", "CMR10", 105, 500, 10, 4)
	x3 := mathGlyphRun("x", "CMMI10", 112.3, 500, 10, 5.7)
	if fs := carve(lab, shut2, x3); len(fs) != 1 || strings.Contains(fs[0].glyphs, "a") {
		t.Errorf("a) x read as %+v, want no a in it", fs)
	}
	// Off the baseline: a letter raised by a third of an em is not on it.
	high := mathGlyphRun("E", "CMBX10", 100, 504, 10, 7)
	if fs := carve(open, x, shut, high); len(fs) != 1 || strings.Contains(fs[0].glyphs, "E") {
		t.Errorf("a raised E read as %+v, want no E in it", fs)
	}
	// Solid against a glyph the formula took that is not a seed (a prose-face =): "b=x" opens at the =, not at b.
	b := mathGlyphRun("b", "CMR10", 94, 500, 10, 5.5)
	eq := mathGlyphRun("=", "CMR10", 99.5, 500, 10, 7.8)
	xx := mathGlyphRun("x", "CMMI10", 107.3, 500, 10, 5.7)
	if fs := carve(b, eq, xx); len(fs) != 1 || strings.Contains(fs[0].glyphs, "b") {
		t.Errorf("b=x with b and = in the prose face read as %+v, want no b in it", fs)
	}
}

// TestAProofsEndBoxIsNotAFormula: amsthm's \qedsymbol is $\square$, set in a maths face at the end of a proof's last line.
func TestAProofsEndBoxIsNotAFormula(t *testing.T) {
	qed := mathGlyphRun("□", "MSAM10", 500, 500, 10, 8)
	text := mathGlyphRun("which ends the proof.", "CMR10", 100, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{text, qed}, nil); len(mc.formulas) != 0 {
		t.Errorf("a lone proof box read as %+v", mc.formulas)
	}
}

// TestACodeListingsBracesAreNotFormulas (T03e): LaTeX's listings package sets `{`, `}`, `\` and `|` in CMSY, so a lecture's
// code read as one formula per brace (go-lecture.pdf). A region of delimiters and nothing else is not a formula — one
// glyph or several, opening or closing, a bar or a backslash; one holding a letter, a digit or a relation still is.
func TestACodeListingsBracesAreNotFormulas(t *testing.T) {
	iface := mathGlyphRun("interface", "CMTT10", 100, 500, 10, 5)
	open := mathGlyphRun("{", "CMSY10", 150, 500, 10, 5)
	if mathFaceOf(open.baseFont) == notMathFace || mathFaceOf(iface.baseFont) != notMathFace {
		t.Fatal("stimulus: the brace is in a maths face and the code word is not")
	}
	for name, rs := range map[string][]textRun{
		"interface {": {iface, open},
		"} alone":     {mathGlyphRun("}", "CMSY10", 100, 500, 10, 5)},
		"\\ alone":    {iface, mathGlyphRun("\\", "CMSY10", 150, 500, 10, 5)},
		"{}":          {iface, open, mathGlyphRun("}", "CMSY10", 155, 500, 10, 5)},
		"||":          {iface, mathGlyphRun("|", "CMSY10", 150, 500, 10, 3), mathGlyphRun("|", "CMSY10", 153, 500, 10, 3)},
		"‖ alone":     {iface, mathGlyphRun("‖", "CMSY10", 150, 500, 10, 5)},
	} {
		if mc := mathCarveOf(rs); len(mc.formulas) != 0 {
			t.Errorf("%s read as %+v, want no formula", name, mc.formulas)
		}
	}
	// Every glyph of such a region is released, not only its first: a line of formulas elsewhere on the page joins
	// (joinLines), the page's regions are listed again, and a brace still marked as a region's would come back.
	braces := []textRun{iface, open, mathGlyphRun("}", "CMSY10", 155, 500, 10, 5)}
	line := []textRun{mathGlyphRun("x", "CMMI10", 100, 450, 10, 6), mathGlyphRun("=", "CMR10", 114, 450, 10, 8), mathGlyphRun("y", "CMMI10", 130, 450, 10, 6)}
	if mc := mathCarveOf(line); len(mc.formulas) != 1 {
		t.Fatalf("stimulus: x = y with its = out of reach read as %+v, want one formula (joinLines)", mc.formulas)
	}
	if mc := mathCarveOf(append(braces, line...)); len(mc.formulas) != 1 || strings.ContainsAny(mc.formulas[0].glyphs, "{}") {
		t.Errorf("{} beside a joined line read as %+v, want the line alone", mc.formulas)
	}
	// A region holding a rule is a formula whatever its glyphs: a brace over a bar and a brace under it.
	bar := []pageShape{{box: [4]float64{148, 497, 158, 497}, stroked: true, lw: 0.4}}
	if _, _, mc := carveMaths([]textRun{mathGlyphRun("{", "CMSY10", 150, 500, 10, 5), mathGlyphRun("}", "CMSY10", 150, 488, 10, 5)}, bar); len(mc.formulas) != 1 {
		t.Errorf("a brace over a bar over a brace read as %+v, want one formula", mc.formulas)
	}
	for name, rs := range map[string][]textRun{
		"{x}": {open, mathGlyphRun("x", "CMMI10", 155, 500, 10, 6), mathGlyphRun("}", "CMSY10", 161, 500, 10, 5)},
		"{1":  {open, mathGlyphRun("1", "CMR10", 155, 500, 10, 5)},
		"< ":  {iface, mathGlyphRun("<", "CMMI10", 150, 500, 10, 8)},
	} {
		if mc := mathCarveOf(rs); len(mc.formulas) != 1 {
			t.Errorf("%s read as %+v, want one formula", name, mc.formulas)
		}
	}
}

// TestAnExtensibleBracketsPiecesAreOneDelimiter: TeX draws a tall bracket as pieces stacked in a column, each taller than
// the band a glyph is given, so two pieces 18 pt apart are joined by their column (2501.10302's matrix). Pieces in two
// columns, or 2 em and more apart, are not. Each piece has a letter beside it, on its own line: pieces and nothing else
// are no formula (`onlyDelimiters`), so what the column joins is the two lines' letters.
func TestAnExtensibleBracketsPiecesAreOneDelimiter(t *testing.T) {
	top := mathGlyphRun("", "CMEX10", 200, 518, 10, 8)
	ext := mathGlyphRun("", "CMEX10", 200, 500, 10, 8)
	y := mathGlyphRun("y", "CMMI10", 209, 518, 10, 6)
	x := mathGlyphRun("x", "CMMI10", 209, 500, 10, 6)
	if !isDelimiterPiece(top.text) || isDelimiterPiece("(") {
		t.Fatal("stimulus: U+F8F6 is a piece and ( is not")
	}
	if _, _, mc := carveMaths([]textRun{top, ext}, nil); len(mc.formulas) != 0 {
		t.Errorf("a bracket's pieces and nothing else read as %d formulas, want none", len(mc.formulas))
	}
	if _, _, mc := carveMaths([]textRun{top, y, ext, x}, nil); len(mc.formulas) != 1 {
		t.Errorf("two pieces of one bracket read as %d formulas", len(mc.formulas))
	}
	beside := mathGlyphRun("", "CMEX10", 218, 500, 10, 8) // within reach, overlapping by nothing
	x2 := mathGlyphRun("x", "CMMI10", 227, 500, 10, 6)
	if _, _, mc := carveMaths([]textRun{top, y, beside, x2}, nil); len(mc.formulas) != 2 {
		t.Errorf("pieces in two columns read as %d formulas, want 2", len(mc.formulas))
	}
	// In a sentence — a word before each piece's line, so neither line is a display and no display merging joins them —
	// the column alone joins the pieces (redproof P02.S01: the bare case above passes with stackedPieces off).
	let1 := mathGlyphRun("let", "CMR10", 180, 518, 10, 5)
	let2 := mathGlyphRun("let", "CMR10", 180, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{let1, top, y, let2, ext, x}, nil); len(mc.formulas) != 1 {
		t.Errorf("two pieces of one bracket in a sentence read as %d formulas, want 1", len(mc.formulas))
	}
	// Two bars stacked in one column, each in a line of prose, are not pieces of one delimiter.
	sum1 := mathGlyphRun("∣", "CMSY10", 200, 518, 10, 3)
	sum2 := mathGlyphRun("∣", "CMSY10", 200, 500, 10, 3)
	w1 := mathGlyphRun("where", "CMR10", 160, 518, 10, 5)
	w2 := mathGlyphRun("where", "CMR10", 160, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{w1, sum1, w2, sum2}, nil); len(mc.formulas) != 2 {
		t.Errorf("two stacked bars read as %d formulas, want 2", len(mc.formulas))
	}
	far := mathGlyphRun("", "CMEX10", 200, 470, 10, 8)
	x3 := mathGlyphRun("x", "CMMI10", 209, 470, 10, 6)
	if _, _, mc := carveMaths([]textRun{top, y, far, x3}, nil); len(mc.formulas) != 2 {
		t.Errorf("pieces 4.8 em apart read as %d formulas, want 2", len(mc.formulas))
	}
	// Seen from grow, the window bounds the step: a piece outside it is never compared.
}

// TestALineOfFormulasIsOneAndALineWithAWordIsNot: an align's row set apart at its `&` (two regions 2 em apart, the `=`
// out of reach of both) holds no prose, so it is one formula; the same with a word between ("and") and prose beside
// it stays two, and so does a formula in a prose line. (`x and y` with nothing beside is a display line: build pin A8.)
func TestALineOfFormulasIsOneAndALineWithAWordIsNot(t *testing.T) {
	lhs := mathGlyphRun("x", "CMMI10", 100, 500, 10, 6)
	eq := mathGlyphRun("=", "CMR10", 114, 500, 10, 8)
	rhs := mathGlyphRun("y", "CMMI10", 130, 500, 10, 6)
	if _, _, mc := carveMaths([]textRun{lhs, eq, rhs}, nil); len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x=y") {
		t.Errorf("x = y with its = out of reach read as %+v, want one formula", mc.formulas)
	}
	// A word on the next line down that touches the line's band by a point is not on it.
	below := mathGlyphRun("and", "CMR10", 112, 491, 10, 5)
	if _, _, mc := carveMaths([]textRun{lhs, eq, rhs, below}, nil); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, "a") {
		t.Errorf("x = y over a word a line down read as %+v, want one formula x=y", mc.formulas)
	}
	and := mathGlyphRun("and", "CMR10", 112, 500, 10, 5)
	be := mathGlyphRun("be", "CMR10", 140, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{lhs, and, rhs, be}, nil); len(mc.formulas) != 2 {
		t.Errorf("x and y be read as %d formulas, want 2", len(mc.formulas))
	}
	apart := mathGlyphRun("y", "CMMI10", 150, 500, 10, 6)
	if _, _, mc := carveMaths([]textRun{lhs, apart}, nil); len(mc.formulas) != 2 {
		t.Errorf("x and y 4.4 em apart read as %d formulas, want 2", len(mc.formulas))
	}
	// A formula in a prose line: the word reaches it, so nothing joins.
	prose := mathGlyphRun("where", "CMR10", 70, 500, 10, 5)
	if _, _, mc := carveMaths([]textRun{prose, lhs, eq, rhs}, nil); len(mc.formulas) != 2 {
		t.Errorf("where x = y with the = out of reach read as %d formulas, want 2", len(mc.formulas))
	}
	// An equation number is left for the display: it is taken as one, not as part of the line.
	tag := mathGlyphRun("(1)", "CMR10", 400, 500, 10, 4)
	if _, _, mc := carveMaths([]textRun{lhs, eq, rhs, tag}, nil); len(mc.formulas) != 1 || !mc.formulas[0].display {
		t.Errorf("x = y (1) read as %+v, want one display", mc.formulas)
	}
}

// TestProseNibCannotReadStillPartsADisplay: a Type 3 bitmap text face has no text, so its run is not an atom a region
// may take — but it is prose on the band, so a formula beside it is inline and two displays it stands between stay two.
func TestProseNibCannotReadStillPartsADisplay(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 150, 500, 10, 6)
	bitmap := textRun{baseFont: "F85", x: 70, y: 500, size: 10, width: 75, mcid: -1, codes: 12}
	for i := 0; i < 12; i++ {
		bitmap.glyphs = append(bitmap.glyphs, runGlyph{advance: 6.25})
	}
	if _, _, mc := carveMaths([]textRun{bitmap, x}, nil); len(mc.formulas) != 1 || mc.formulas[0].display {
		t.Errorf("x beside unreadable prose read as %+v, want one inline formula", mc.formulas)
	}
	if mc := mathCarveOf([]textRun{x}); len(mc.formulas) != 1 || !mc.formulas[0].display {
		t.Fatalf("stimulus: x alone is a display, read as %+v", mc.formulas)
	}
	// Two formulas with unreadable prose between them on one line are not joined as a line of formulas.
	mid := textRun{baseFont: "F85", x: 160, y: 500, size: 10, width: 12, mcid: -1, codes: 2, glyphs: []runGlyph{{advance: 6}, {advance: 6}}}
	right := mathGlyphRun("z", "CMMI10", 176, 500, 10, 6)
	if mc := mathCarveOf([]textRun{x, mid, right}); len(mc.formulas) != 2 {
		t.Errorf("x [unreadable] z read as %d formulas, want 2", len(mc.formulas))
	}
	y := mathGlyphRun("y", "CMMI10", 150, 476, 10, 6)
	line := textRun{baseFont: "F85", x: 70, y: 488, size: 10, width: 300, mcid: -1, codes: 40}
	for i := 0; i < 40; i++ {
		line.glyphs = append(line.glyphs, runGlyph{advance: 7.5})
	}
	if mc := mathCarveOf([]textRun{x, line, y}); len(mc.formulas) != 2 {
		t.Errorf("two displays with unreadable prose between read as %d formulas, want 2", len(mc.formulas))
	}
}

func mathCarveOf(rs []textRun) mathCarve {
	_, _, mc := carveMaths(rs, nil)
	return mc
}

// TestAColonSetSolidAgainstAnEqualsIsTheFormulas: `U := V` sets the colon in the prose face as punctuation, solid against
// the =. A colon after a word space is the sentence's (each line opens with prose, so `joinLines` takes nothing).
func TestAColonSetSolidAgainstAnEqualsIsTheFormulas(t *testing.T) {
	where := mathGlyphRun("where", "CMR10", 40, 500, 10, 5)
	u := mathGlyphRun("U", "CMMI10", 80, 500, 10, 7)
	colon := mathGlyphRun(":", "CMR10", 89.8, 500, 10, 2.8)
	eq := mathGlyphRun("=", "CMR10", 92.6, 500, 10, 7.8)
	v := mathGlyphRun("V", "CMMI10", 103.2, 500, 10, 7)
	if mc := mathCarveOf([]textRun{where, u, colon, eq, v}); len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("U:=V") {
		t.Errorf("U := V read as %+v, want one formula U:=V", mc.formulas)
	}
	// "for x: = holds" — a colon a word space before the =.
	spaced := mathGlyphRun(":", "CMR10", 86.3, 500, 10, 2.8)
	if mc := mathCarveOf([]textRun{where, u, spaced, eq, v}); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, ":") {
		t.Errorf("U : = V read as %+v, want no colon in it", mc.formulas)
	}
	// A colon solid against something that is not an =.
	plus := mathGlyphRun("+", "CMR10", 92.6, 500, 10, 7.8)
	if mc := mathCarveOf([]textRun{where, u, colon, plus, v}); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, ":") {
		t.Errorf("U :+ V read as %+v, want no colon in it", mc.formulas)
	}
}

// TestABracketAfterAScriptIsTheFormulas: `[10^{-9}]` — the closing bracket stands on the base's line after the script,
// further from the base than the reach, so it is reached from the script. A glyph on the script's own line, or a word,
// is not.
func TestABracketAfterAScriptIsTheFormulas(t *testing.T) {
	where := mathGlyphRun("where", "CMR10", 40, 500, 10, 5)
	open := mathGlyphRun("[", "CMR10", 80, 500, 10, 2.8)
	x := mathGlyphRun("x", "CMMI10", 82.8, 500, 10, 5.7)
	sup := mathGlyphRun("−9", "CMSY7", 88.5, 503.6, 7, 4.5)
	shut := mathGlyphRun("]", "CMR10", 97.8, 500, 10, 2.8)
	if mc := mathCarveOf([]textRun{where, open, x, sup, shut}); len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("[x−9]") {
		t.Errorf("[x^-9] read as %+v, want one formula holding the ]", mc.formulas)
	}
	// A bracket further below than a script stands from its base is not after it.
	low := mathGlyphRun("]", "CMR10", 97.8, 490, 10, 2.8)
	if mc := mathCarveOf([]textRun{where, open, x, sup, low}); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, "]") {
		t.Errorf("a ] 1.4 em below the script read as %+v, want no ] in it", mc.formulas)
	}
	// A full-size raised glyph is not a script: a bracket after it stays out.
	big := mathGlyphRun("−9", "CMSY10", 88.5, 503.6, 10, 4.5)
	if mc := mathCarveOf([]textRun{where, open, x, big, shut}); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, "]") {
		t.Errorf("a ] after a full-size raised glyph read as %+v, want no ] in it", mc.formulas)
	}
	// A word after the script is prose.
	is := mathGlyphRun("is", "CMR10", 97.8, 500, 10, 3)
	if mc := mathCarveOf([]textRun{where, open, x, sup, is}); len(mc.formulas) != 1 || strings.Contains(mc.formulas[0].glyphs, "i") {
		t.Errorf("x^-9 is read as %+v, want no word in it", mc.formulas)
	}
}

// TestADisplayLinesTextWordsAreItsFormulas — build pin A7: on a display's line every glyph between the first and last
// glyph a formula holds is the formula's (`\text{for}` between two \qquad), and nothing outside that span is; a span
// with text Nib cannot read in it or prose beside it keeps A2's rule. The `\quad` line is build pin A8's
// (TestADisplayIsJudgedByItsLinesSpan).
func TestADisplayLinesTextWordsAreItsFormulas(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 200, 500, 10, 6)
	eq := mathGlyphRun("=", "CMR10", 209, 500, 10, 8)
	y := mathGlyphRun("y", "CMMI10", 220, 500, 10, 6)
	where := mathGlyphRun("where", "CMR10", 150, 500, 10, 5) // 2.5 em before x: on the line, outside the span
	word := mathGlyphRun("for", "CMR10", 246, 500, 10, 5)    // \qquad either side: 2 em
	z := mathGlyphRun("z", "CMMI10", 281, 500, 10, 6)
	stop := mathGlyphRun(".", "CMR10", 288, 500, 10, 3)
	tag := mathGlyphRun("(1)", "CMR10", 400, 500, 10, 6)
	mc := mathCarveOf([]textRun{where, x, eq, y, word, z, stop, tag})
	if len(mc.formulas) != 1 || !mc.formulas[0].display || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x=yforz.(1)") {
		t.Errorf("where  x = y  for  z. (1) read as %+v, want one display x=yforz.(1) without where", mc.formulas)
	}
	// A span ends at the last glyph a formula holds, prose face or not: `= 1` is set in CMR10.
	eq2 := mathGlyphRun("=", "CMR10", 290, 500, 10, 8)
	one1 := mathGlyphRun("1", "CMR10", 301, 500, 10, 5)
	if mc := mathCarveOf([]textRun{x, eq, y, word, z, eq2, one1}); len(mc.formulas) != 1 || !mc.formulas[0].display {
		t.Errorf("x = y  for  z = 1 read as %+v, want one display", mc.formulas)
	}
	// Text Nib cannot read between them: two displays.
	bitmap := textRun{baseFont: "F85", x: 246, y: 500, size: 10, width: 15, mcid: -1, codes: 3}
	for i := 0; i < 3; i++ {
		bitmap.glyphs = append(bitmap.glyphs, runGlyph{advance: 5})
	}
	if mc = mathCarveOf([]textRun{x, eq, y, bitmap, z}); len(mc.formulas) != 2 {
		t.Errorf("x = y [unreadable] z read as %d formulas, want 2", len(mc.formulas))
	}
	// Prose beside the span: the joined line would not be a display, so nothing joins.
	large := mathGlyphRun("large", "CMR10", 291, 500, 10, 5)
	mc = mathCarveOf([]textRun{x, eq, y, word, z, large})
	if len(mc.formulas) != 2 {
		t.Errorf("x = y  for  z large read as %+v, want two formulas", mc.formulas)
	}
	one := mathGlyphRun("a", "CMR10", 291, 500, 10, 5) // a one-letter word within reach is not punctuation
	if mc = mathCarveOf([]textRun{x, eq, y, word, z, one}); len(mc.formulas) != 2 {
		t.Errorf("x = y  for  z a read as %+v, want two formulas", mc.formulas)
	}
	// Punctuation beside the span is closing only within mathReachEm and only after it.
	comma := mathGlyphRun(",", "CMR10", 296, 500, 10, 3) // 0.9 em after z
	if mc = mathCarveOf([]textRun{x, eq, y, word, z, comma}); len(mc.formulas) != 2 {
		t.Errorf("x = y  for  z  , read as %+v, want two formulas", mc.formulas)
	}
	semi := mathGlyphRun(";", "CMR10", 126, 500, 10, 3)
	a := mathGlyphRun("a", "CMMI10", 130, 500, 10, 6)
	left := mathGlyphRun("for", "CMR10", 156, 500, 10, 5) // 2 em after a, 2.9 em before x
	if mc = mathCarveOf([]textRun{a, left, x, eq, y}); len(mc.formulas) != 1 {
		t.Fatalf("stimulus: a  for  x = y read as %+v, want one display", mc.formulas)
	}
	if mc = mathCarveOf([]textRun{semi, a, left, x, eq, y}); len(mc.formulas) != 2 {
		t.Errorf("; a  for  x = y read as %+v, want two formulas", mc.formulas)
	}
}

// TestADisplayIsJudgedByItsLinesSpan — build pin A8: the display test is asked of the span from the first to the last
// glyph any region on the line holds, not of each region. `x = y \quad for \quad z (2)`: the word stands 1.3 em from
// each side, inside joinGapEm, so neither formula is a display alone — but the line's span has nothing beside it, so
// the line is one display, its word and its equation number with it, near or far. A prose line holding two inline formulas with
// words between (`Let x and z be given`) has words beside its span, so the span is no display and nothing joins.
func TestADisplayIsJudgedByItsLinesSpan(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 200, 500, 10, 6)
	eq := mathGlyphRun("=", "CMR10", 209, 500, 10, 8)
	y := mathGlyphRun("y", "CMMI10", 220, 500, 10, 6)
	word := mathGlyphRun("for", "CMR10", 239, 500, 10, 5) // \quad and a space either side: 1.3 em
	z := mathGlyphRun("z", "CMMI10", 267, 500, 10, 6)
	tag := mathGlyphRun("(2)", "CMR10", 420, 500, 10, 6)
	mc := mathCarveOf([]textRun{x, eq, y, word, z, tag})
	if len(mc.formulas) != 1 || !mc.formulas[0].display || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x=yforz(2)") {
		t.Errorf("x = y \\quad for \\quad z (2) read as %+v, want one display x=yforz(2)", mc.formulas)
	}
	// An equation number within joinGapEm of the span is the display's, not prose beside it: no region is a display
	// until the line joins, so nothing has taken it yet.
	near := mathGlyphRun("(2)", "CMR10", 285, 500, 10, 6) // 1.2 em after z
	if mc := mathCarveOf([]textRun{x, eq, y, word, z, near}); len(mc.formulas) != 1 || !mc.formulas[0].display || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x=yforz(2)") {
		t.Errorf("x = y \\quad for \\quad z \\quad (2) read as %+v, want one display x=yforz(2)", mc.formulas)
	}
	// The prose line: the same two formulas and a word between, with words beside the span.
	let := mathGlyphRun("Let", "CMR10", 182, 500, 10, 5) // 0.3 em before x
	and := mathGlyphRun("and", "CMR10", 209, 500, 10, 5) // a word space either side
	z2 := mathGlyphRun("z", "CMMI10", 228, 500, 10, 6)
	be := mathGlyphRun("be", "CMR10", 237, 500, 10, 5) // a word space after z
	given := mathGlyphRun("given", "CMR10", 250, 500, 10, 5)
	// K2: a word between two formulas at word spaces is a sentence's, with nothing beside the span or not: `x and z` alone
	// on a line, and `f is continuous on g.`, are two inline formulas and take no word. Set apart by \quad, the same word
	// is the display's.
	mc = mathCarveOf([]textRun{x, and, z2})
	if len(mc.formulas) != 2 || mc.formulas[0].display || mc.formulas[1].display || mc.formulas[0].glyphs+mc.formulas[1].glyphs != "xz" {
		t.Errorf("x and z with nothing beside read as %+v, want x and z, two inline formulas", mc.formulas)
	}
	f := mathGlyphRun("f", "CMMI10", 100, 500, 10, 6)
	cont := mathGlyphRun("is continuous on", "CMR10", 109.3, 500, 10, 5) // word spaces: 0.33 em either side
	g := mathGlyphRun("g", "CMMI10", cont.x+cont.width+3.3, 500, 10, 5)
	dot := mathGlyphRun(".", "CMR10", g.x+g.width, 500, 10, 2.8)
	mc = mathCarveOf([]textRun{f, cont, g, dot})
	if len(mc.formulas) != 2 || mc.formulas[0].display || mc.formulas[1].display || mc.formulas[0].glyphs+mc.formulas[1].glyphs != "fg" {
		t.Errorf("f is continuous on g. read as %+v, want f and g, two inline formulas", mc.formulas)
	}
	quadAnd := mathGlyphRun("and", "CMR10", 216, 500, 10, 5) // a \quad after x (206) and before z (241)
	z3 := mathGlyphRun("z", "CMMI10", 241, 500, 10, 6)
	if mc := mathCarveOf([]textRun{x, quadAnd, z3}); len(mc.formulas) != 1 || !mc.formulas[0].display || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("xandz") {
		t.Errorf("x \\quad and \\quad z read as %+v, want one display xandz", mc.formulas)
	}
	// One side a \quad and the other a word space is no display text either.
	half := mathGlyphRun("z", "CMMI10", 234.3, 500, 10, 6)
	if mc := mathCarveOf([]textRun{x, quadAnd, half}); len(mc.formulas) != 2 {
		t.Errorf("x \\quad and z read as %+v, want two formulas", mc.formulas)
	}
	wordFirst := mathGlyphRun("and", "CMR10", 209.3, 500, 10, 5) // a word space after x, a \quad before z (234.3)
	if mc := mathCarveOf([]textRun{x, wordFirst, half}); len(mc.formulas) != 2 {
		t.Errorf("x and \\quad z read as %+v, want two formulas", mc.formulas)
	}
	mc = mathCarveOf([]textRun{let, x, and, z2, be, given})
	if len(mc.formulas) != 2 || mc.formulas[0].display || mc.formulas[1].display {
		t.Errorf("Let x and z be given read as %+v, want two inline formulas", mc.formulas)
	}
	for _, f := range mc.formulas {
		if strings.Contains(f.glyphs, "a") || strings.Contains(f.glyphs, "b") {
			t.Errorf("Let x and z be given: a formula took a word, %+v", f)
		}
	}
}

// opaqueRun is a Type 3 bitmap text run: drawn glyphs with no text, in a face that is not a maths face (opaqueProse).
func opaqueRun(x, y, size, w float64, n int) textRun {
	r := textRun{baseFont: "F85", x: x, y: y, size: size, width: w * float64(n), mcid: -1, codes: n}
	for i := 0; i < n; i++ {
		r.glyphs = append(r.glyphs, runGlyph{advance: w})
	}
	return r
}

// TestTextNibCannotReadIsNeverTaken (T03c, T03b's survivor `take`): no rule takes an opaque run into a region — here a
// small raised bitmap run after x, which the script rule in grow would take as x's script; `take` is the one place
// that refuses it (grow asks nothing of opacity), so the region stays x and no run is kept whole inside it.
func TestTextNibCannotReadIsNeverTaken(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 100, 500, 10, 6)
	if mc := mathCarveOf([]textRun{x, mathGlyphRun("2", "CMR7", 107, 504, 7, 4)}); len(mc.formulas) != 1 || mc.formulas[0].glyphs != "x2" {
		t.Fatalf("stimulus: a readable raised 2 after x is its script, read as %+v", mc.formulas)
	}
	mc := mathCarveOf([]textRun{x, opaqueRun(107, 504, 7, 4, 1)})
	if len(mc.formulas) != 1 || mc.formulas[0].box[2] > 106.5 || mc.counts.Unsplittable != 0 {
		t.Errorf("x with a raised bitmap run read as %+v (%+v), want x alone", mc.formulas, mc.counts)
	}
}

// TestTextNibCannotReadOverARuleIsNotANumerator (T03c, T03b's survivor in matchRules): a rule with x over it and text
// Nib cannot read under it is not a fraction bar — the rule stays a shape and the region stays x.
func TestTextNibCannotReadOverARuleIsNotANumerator(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 105, 503, 10, 6)
	bar := []pageShape{{box: [4]float64{104.5, 500, 111.5, 500}, stroked: true, lw: 0.4}} // as wide as x and y (K3)
	if runs, shapes, mc := carveMaths([]textRun{x, mathGlyphRun("y", "CMMI10", 105, 490, 10, 6)}, bar); len(shapes) != 0 || len(mc.formulas) != 1 {
		t.Fatalf("stimulus: x over y is a fraction (%d shapes left, %+v, %d runs)", len(shapes), mc.formulas, len(runs))
	}
	_, shapes, mc := carveMaths([]textRun{x, opaqueRun(105, 490, 10, 5, 2)}, bar)
	if len(shapes) != 1 || len(mc.formulas) != 1 || mc.formulas[0].box[1] < 500.4 {
		t.Errorf("x over unreadable text: %d shapes left, %+v; want the rule left and x alone", len(shapes), mc.formulas)
	}
}

// TestALineOfFormulasNeverCrossesAGutter (K1): a two-column page whose left column's line opens with a formula and whose
// right column's line at the same height ends with one ("c."). Without the gutter the line from `a` ran across the
// gutter to `c`, and the span (A8) read both columns' prose as one display. The gutter is the page's own (`guttersOf`
// over the runs: three right-column lines begin at 306 with text to their left), so each formula stays itself, inline,
// and no prose is taken.
func TestALineOfFormulasNeverCrossesAGutter(t *testing.T) {
	a := mathGlyphRun("a", "CMMI10", 72, 500, 10, 5)
	left := mathGlyphRun("is the side of the square", "CMR10", 80, 500, 10, 9) // ends at 289: 17 pt (1.7 em) short of the right column
	right := mathGlyphRun("and the speed of light is", "CMR10", 306, 500, 10, 8.4)
	c := mathGlyphRun("c", "CMMI10", right.x+right.width+3.3, 500, 10, 4.3)
	stop := mathGlyphRun(".", "CMR10", c.x+c.width, 500, 10, 2.8)
	runs := []textRun{a, left, right, c, stop}
	for _, y := range []float64{488, 476, 464} {
		runs = append(runs, mathGlyphRun("text of the left column here", "CMR10", 72, y, 10, 7.5),
			mathGlyphRun("text of the right column here", "CMR10", 306, y, 10, 7.5))
	}
	if left.x+left.width >= 296 || stop.x+stop.width > 540 || 306-(left.x+left.width) > mathLineGapEm*10 {
		t.Fatalf("stimulus: the left line ends %.1f, within the line's reach of the right column at 306", left.x+left.width)
	}
	_, _, lines := linesBeforeGutters(runs)
	if g := guttersOf(lines); g == nil || !g.at(306) {
		t.Fatal("stimulus: the page's runs show a gutter at 306")
	}
	mc := mathCarveOf(runs)
	if len(mc.formulas) != 2 {
		t.Fatalf("a … | … c. read as %d formulas %+v, want two", len(mc.formulas), mc.formulas)
	}
	for _, f := range mc.formulas {
		if f.display || (f.glyphs != "a" && f.glyphs != "c") {
			t.Errorf("formula %+v, want a and c alone, inline", f)
		}
	}
	// A gap one line opens is no gutter: the same page with a display line lower down, `x = y \qquad for \qquad z`, whose
	// word and z begin 2 em past text to their left on that line alone, stays one display.
	x := mathGlyphRun("x", "CMMI10", 200, 300, 10, 6)
	eq := mathGlyphRun("=", "CMR10", 209, 300, 10, 8)
	y := mathGlyphRun("y", "CMMI10", 220, 300, 10, 6)
	word := mathGlyphRun("for", "CMR10", 246, 300, 10, 5)
	z := mathGlyphRun("z", "CMMI10", 281, 300, 10, 6)
	mc = mathCarveOf(append(runs, x, eq, y, word, z))
	if len(mc.formulas) != 3 || !mc.formulas[0].display && !mc.formulas[1].display && !mc.formulas[2].display {
		t.Errorf("with x = y  for  z below the columns: %+v, want a, c and one display", mc.formulas)
	}
	for _, f := range mc.formulas {
		if f.display && glyphMultiset(f.glyphs) != glyphMultiset("x=yforz") {
			t.Errorf("the display is %q, want x=yforz", f.glyphs)
		}
	}
	// A gap no wider than a word space is no gutter even where it lies over a gutter's edge: a full-width line far below
	// the columns, `x a` with the letter set in the prose face 0.5 em on (302 to 307, over the edge at 306), is a line of
	// formulas that `joinLines` makes one (a one-letter word is not prose to it). Were the gap a gutter, x would stand
	// alone and the a stay text. (A comma there is no probe: once taken it brings y in through grow's reach.)
	fx := mathGlyphRun("x", "CMMI10", 296, 200, 10, 6)
	fa := mathGlyphRun("a", "CMR10", 307, 200, 10, 5)
	mc = mathCarveOf(append(runs, fx, fa))
	if len(mc.formulas) != 3 || glyphMultiset(mc.formulas[2].glyphs+mc.formulas[0].glyphs+mc.formulas[1].glyphs) != glyphMultiset("acxa") {
		t.Errorf("x a over the edge's x read as %+v, want a, c and xa", mc.formulas)
	}
	// Nor is an edge a gutter where a line within gutterClearEm is drawn across it: a heading over both columns, and under
	// it a display `x = y \qquad z` whose 2 em gap holds the edge at 306, stays one display.
	head := mathGlyphRun("A heading set across both columns of the page", "CMR10", 150, 540, 10, 6.5)
	dx := mathGlyphRun("x", "CMMI10", 262, 525, 10, 6)
	deq := mathGlyphRun("=", "CMR10", 271, 525, 10, 8)
	dy := mathGlyphRun("y", "CMMI10", 284, 525, 10, 6)
	dz := mathGlyphRun("z", "CMMI10", 310, 525, 10, 6)
	if head.x+head.width < 320 {
		t.Fatal("stimulus: the heading runs across 306")
	}
	mc = mathCarveOf(append(runs, head, dx, deq, dy, dz))
	if n := len(mc.formulas); n != 3 || glyphMultiset(mc.formulas[0].glyphs+mc.formulas[1].glyphs+mc.formulas[2].glyphs) != glyphMultiset("acx=yz") {
		t.Errorf("x = y  z under a heading across the edge read as %+v, want a, c and x=yz", mc.formulas)
	}
}

// TestARuleWiderThanItsPartsJoinsNoLines (K3): a rule is a fraction's bar only where it is drawn as one — no wider than
// the wider of what stands over and under it by the reach at each end, each of those one piece across, and neither
// going on past the bar as text on its own line. Lines of inline maths over rules (an \hline under a row, an underline
// over the next line's text) stayed one formula for every line the rules stood between. A fraction stays one.
func TestARuleWiderThanItsPartsJoinsNoLines(t *testing.T) {
	x := mathGlyphRun("x", "CMMI10", 105, 503, 10, 6)
	y := mathGlyphRun("y", "CMMI10", 105, 490, 10, 6)
	rule := func(x0, x1 float64) []pageShape {
		return []pageShape{{box: [4]float64{x0, 500, x1, 500}, stroked: true, lw: 0.4}}
	}
	if _, shapes, mc := carveMaths([]textRun{x, y}, rule(104.5, 111.5)); len(shapes) != 0 || len(mc.formulas) != 1 {
		t.Fatalf("stimulus: x over y on a bar as wide as they are is one fraction (%d shapes left, %+v)", len(shapes), mc.formulas)
	}
	// The bar is as wide as the WIDER part, here the denominator.
	wide := mathGlyphRun("a+b+c", "CMMI10", 97.5, 490, 10, 4)
	if _, shapes, mc := carveMaths([]textRun{x, wide}, rule(97.5, 117.5)); len(shapes) != 0 || len(mc.formulas) != 1 {
		t.Errorf("x over a+b+c on a bar as wide as a+b+c: %d shapes left, %+v; want one fraction", len(shapes), mc.formulas)
	}
	// An \hline: as wide as a table, far wider than the cell over and under it. Each line holds prose beside its cell, so
	// the two are not stacked displays — set outside the rule and past the reach of its ends, so neither the prose test
	// nor goesOnPast is what refuses it.
	let, be := mathGlyphRun("let", "CMR10", 77, 503, 10, 5), mathGlyphRun("be", "CMR10", 77, 490, 10, 5)
	if _, shapes, mc := carveMaths([]textRun{let, x, y, be}, rule(100, 160)); len(shapes) != 1 || len(mc.formulas) != 2 {
		t.Errorf("x over y on a rule 60 pt wide: %d shapes left, %+v; want the rule left and two formulas", len(shapes), mc.formulas)
	}
	// A row of cells over the rule and under it: as wide as the rule, but in pieces a cell's padding apart.
	a, b := mathGlyphRun("a", "CMMI10", 100, 503, 10, 6), mathGlyphRun("b", "CMMI10", 120, 503, 10, 6)
	c, d := mathGlyphRun("c", "CMMI10", 100, 490, 10, 6), mathGlyphRun("d", "CMMI10", 120, 490, 10, 6)
	let2, be2 := mathGlyphRun("let", "CMR10", 76, 503, 10, 5), mathGlyphRun("be", "CMR10", 134, 490, 10, 5)
	if _, shapes, mc := carveMaths([]textRun{let2, a, b, c, d, be2}, rule(99.5, 126.5)); len(shapes) != 1 || len(mc.formulas) != 4 {
		t.Errorf("a  b over c  d (cells 1.4 em apart) on a rule: %d shapes left, %+v; want the rule left and four formulas", len(shapes), mc.formulas)
	}
	// An underline: x underlined, and under it the next line's text going on past the rule's ends.
	z := mathGlyphRun("z", "CMMI10", 105, 490, 10, 6)
	next2 := mathGlyphRun("holds", "CMR10", 114, 490, 10, 5)
	lead := mathGlyphRun("if", "CMR10", 93, 490, 10, 5)
	if _, shapes, mc := carveMaths([]textRun{x, lead, z, next2}, rule(104.5, 111.5)); len(shapes) != 1 || len(mc.formulas) != 2 {
		t.Errorf("x underlined over `if z holds`: %d shapes left, %+v; want the rule left and x, z apart", len(shapes), mc.formulas)
	}
}

// TestASentencesCommaPartsTwoFormulas (review wave A2): `$\lambda(p)$, $\lambda(q)$` — the comma is set in the prose face
// with a word space after it, so it is the sentence's and the two formulas stay two, though the reach spans the gap. A
// formula's own comma is a maths-face seed, and a prose-face comma set solid against what follows (`\textrm{TM,TE}` in a
// script) is the formula's too.
func TestASentencesCommaPartsTwoFormulas(t *testing.T) {
	first := []textRun{
		mathGlyphRun("λ", "CMMI10", 100, 500, 10, 6), mathGlyphRun("(", "CMR10", 106, 500, 10, 4),
		mathGlyphRun("p", "CMMI10", 110, 500, 10, 6), mathGlyphRun(")", "CMR10", 116, 500, 10, 4),
	}
	second := []textRun{
		mathGlyphRun("λ", "CMMI10", 126, 500, 10, 6), mathGlyphRun("(", "CMR10", 132, 500, 10, 4),
		mathGlyphRun("q", "CMMI10", 136, 500, 10, 6), mathGlyphRun(")", "CMR10", 142, 500, 10, 4),
	}
	by := mathGlyphRun("by", "CMR10", 80, 500, 10, 5)
	comma := mathGlyphRun(",", "CMR10", 120, 500, 10, 2.8) // ends at 122.8: a 3.2 pt word space before the second λ
	and := mathGlyphRun("and", "CMR10", 150, 500, 10, 5)
	runs := append(append(append([]textRun{by}, first...), comma), append(second, and)...)
	mc := mathCarveOf(runs)
	if len(mc.formulas) != 2 || glyphMultiset(mc.formulas[0].glyphs+mc.formulas[1].glyphs) != glyphMultiset("λ(p)λ(q)") {
		t.Errorf("λ(p), λ(q) read as %+v, want two formulas λ(p) and λ(q), the comma left to the sentence", mc.formulas)
	}
	// Stimulus: with the comma's place left empty the reach joins them (the gap is within mathReachEm).
	if mc := mathCarveOf(append(append([]textRun{by}, first...), append(second, and)...)); len(mc.formulas) != 1 {
		t.Fatalf("stimulus: λ(p) λ(q) without the comma read as %d formulas, want 1", len(mc.formulas))
	}
	// Set solid against what follows, a prose-face comma is inside the formula: x,y is one.
	x, y := mathGlyphRun("x", "CMMI10", 100, 500, 10, 6), mathGlyphRun("y", "CMMI10", 109, 500, 10, 6)
	solid := mathGlyphRun(",", "CMR10", 106, 500, 10, 2.8)
	if mc := mathCarveOf([]textRun{by, x, solid, y, and}); len(mc.formulas) != 1 {
		t.Errorf("x,y with the comma solid read as %d formulas, want 1", len(mc.formulas))
	}
	// A formula's own comma is the maths face's, a seed: `$x, y$` with TeX's thin space after it is one formula.
	mcomma, my := mathGlyphRun(",", "CMMI10", 106, 500, 10, 2.8), mathGlyphRun("y", "CMMI10", 110.5, 500, 10, 6)
	if mc := mathCarveOf([]textRun{by, x, mcomma, my, and}); len(mc.formulas) != 1 {
		t.Errorf("x, y with a maths-face comma read as %d formulas, want 1", len(mc.formulas))
	}
	// The comma is on the line of either side: after a superscript (x^2, y), before a leading subscript (y, {}_2ϕ).
	sq := []textRun{mathGlyphRun("x", "CMMI10", 100, 500, 10, 6), mathGlyphRun("2", "CMR7", 106, 504, 7, 4), mathGlyphRun(",", "CMR10", 110, 500, 10, 2.8), mathGlyphRun("y", "CMMI10", 116, 500, 10, 6)}
	if mc := mathCarveOf(append([]textRun{by}, append(sq, and)...)); len(mc.formulas) != 2 {
		t.Errorf("x^2, y read as %d formulas, want 2", len(mc.formulas))
	}
	lead := []textRun{mathGlyphRun("y", "CMMI10", 100, 500, 10, 6), mathGlyphRun(",", "CMR10", 106, 500, 10, 2.8), mathGlyphRun("2", "CMR7", 112, 496, 7, 4), mathGlyphRun("ϕ", "CMMI10", 116, 500, 10, 6)}
	if mc := mathCarveOf(append([]textRun{by}, append(lead, and)...)); len(mc.formulas) != 2 {
		t.Errorf("y, _2ϕ read as %d formulas, want 2", len(mc.formulas))
	}
	// A comma raised off the line (a script's) is not the sentence's.
	raised := mathGlyphRun(",", "CMR7", 120, 504, 7, 2)
	if mc := mathCarveOf(append(append([]textRun{by}, first...), append([]textRun{raised}, second...)...)); len(mc.formulas) != 1 {
		t.Errorf("λ(p)^, λ(q) read as %d formulas, want 1", len(mc.formulas))
	}
	// A full stop is the sentence's the same way; any other prose punctuation is not this rule's.
	stop := mathGlyphRun(".", "CMR10", 120, 500, 10, 2.8)
	if mc := mathCarveOf(append(append([]textRun{by}, first...), append([]textRun{stop}, second...)...)); len(mc.formulas) != 2 {
		t.Errorf("λ(p). λ(q) read as %d formulas, want 2", len(mc.formulas))
	}
	colon := mathGlyphRun(";", "CMR10", 120, 500, 10, 2.8)
	if mc := mathCarveOf(append(append([]textRun{by}, first...), append([]textRun{colon}, second...)...)); len(mc.formulas) != 1 {
		t.Errorf("λ(p); λ(q) read as %d formulas, want 1 (a semicolon in a formula is the prose face's: (q;q)_n)", len(mc.formulas))
	}
}

// TestATablesCellsAreNeverOneFormula (review wave A2): a ruled table's cells each hold their own formula. Two cells on a
// row parted by a `|` rule are not a line of formulas, and two cells of a column between \hline rules are not one
// stacked display (2506.05492 p9: a table of inline formulas read as one display per column).
func TestATablesCellsAreNeverOneFormula(t *testing.T) {
	var grid []pageShape
	for _, y := range []float64{520, 505, 490} {
		grid = append(grid, pageShape{box: [4]float64{90, y, 210, y}, stroked: true, lw: 0.4})
	}
	for _, x := range []float64{90, 150, 210} {
		grid = append(grid, pageShape{box: [4]float64{x, 490, x, 520}, stroked: true, lw: 0.4})
	}
	// A row: a in the first cell, b in the second, 14 pt apart across the rule at x = 150.
	a, b := mathGlyphRun("a", "CMMI10", 135, 509, 10, 6), mathGlyphRun("b", "CMMI10", 155, 509, 10, 6)
	if _, _, mc := carveMaths([]textRun{a, b}, nil); len(mc.formulas) != 1 {
		t.Fatalf("stimulus: a b with no table read as %d formulas, want 1 (a line of formulas)", len(mc.formulas))
	}
	if _, _, mc := carveMaths([]textRun{a, b}, grid); len(mc.formulas) != 2 {
		t.Errorf("a | b in two cells of a row read as %+v, want two formulas", mc.formulas)
	}
	// A column: c over d, each a display alone on its band, with the \hline at y = 505 between them.
	c, d := mathGlyphRun("c", "CMMI10", 100, 509, 10, 6), mathGlyphRun("d", "CMMI10", 100, 494, 10, 6)
	if _, _, mc := carveMaths([]textRun{c, d}, nil); len(mc.formulas) != 1 {
		t.Fatalf("stimulus: c over d with no table read as %d formulas, want 1 (stacked displays)", len(mc.formulas))
	}
	if _, _, mc := carveMaths([]textRun{c, d}, grid); len(mc.formulas) != 2 {
		t.Errorf("c over d in two cells of a column read as %+v, want two formulas", mc.formulas)
	}
	// Inside one cell the rules change nothing: x = y is one formula.
	x, eq, y := mathGlyphRun("x", "CMMI10", 95, 494, 10, 6), mathGlyphRun("=", "CMR10", 109, 494, 10, 8), mathGlyphRun("y", "CMMI10", 125, 494, 10, 6)
	if _, _, mc := carveMaths([]textRun{x, eq, y}, grid); len(mc.formulas) != 1 {
		t.Errorf("x = y inside one cell read as %+v, want one formula", mc.formulas)
	}
}

// TestAnUprightOperatorNameIsTheFormulas (review wave A2): `\textrm{Re}[x]`, `\mathrm{Tr}` — the names papers set
// upright in the prose face for the real part and the trace are operator names the reach takes, like `\sin`; a name that
// is also an English word (`rank`) is not, because the reach spans a word space.
func TestAnUprightOperatorNameIsTheFormulas(t *testing.T) {
	part, of := mathGlyphRun("part", "CMR10", 60, 500, 10, 5), mathGlyphRun("of", "CMR10", 120, 500, 10, 5)
	for _, name := range []string{"Re", "Im", "Tr"} {
		op := mathGlyphRun(name, "CMR10", 90, 500, 10, 5)
		open, x, shut := mathGlyphRun("[", "CMR10", 100.5, 500, 10, 4), mathGlyphRun("x", "CMMI10", 104.5, 500, 10, 6), mathGlyphRun("]", "CMR10", 110.5, 500, 10, 4)
		mc := mathCarveOf([]textRun{part, op, open, x, shut, of})
		if len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset(name+"[x]") {
			t.Errorf("part %s[x] of read as %+v, want one formula %s[x]", name, mc.formulas, name)
		}
	}
	rank, x := mathGlyphRun("rank", "CMR10", 90, 500, 10, 5), mathGlyphRun("x", "CMMI10", 113.3, 500, 10, 6)
	if mc := mathCarveOf([]textRun{part, rank, x, of}); len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("x") {
		t.Errorf("part rank x of read as %+v, want the formula x alone", mc.formulas)
	}
}

// TestALineJoinEndsPastTheCap (review wave A2): a glyph past mathRegionCap on a formula's line is text that no join may
// take, and a line join that counted it as taken ran forever. x is kept, y is past the cap, nothing stands between.
func TestALineJoinEndsPastTheCap(t *testing.T) {
	defer func(c int) { mathRegionCap = c }(mathRegionCap)
	mathRegionCap = 1
	x, y := mathGlyphRun("x", "CMMI10", 100, 500, 10, 6), mathGlyphRun("y", "CMMI10", 120, 500, 10, 6)
	done := make(chan mathCarve, 1)
	go func() { done <- mathCarveOf([]textRun{x, y}) }()
	select {
	case mc := <-done:
		if len(mc.formulas) != 1 || mc.counts.OverCap != 1 {
			t.Errorf("x y with a cap of 1 read as %+v %+v, want x kept and y OverBound", mc.formulas, mc.counts)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the carve-out did not end: a line join kept counting a glyph past the cap as taken")
	}
}

// TestAWordBeforeALeadingScriptIsNotItsBase (K7): `of ${}_2\phi_1$` — a prose word set a word space before a leading
// subscript is not that script's base, so the formula is the script and what follows it, without the word.
func TestAWordBeforeALeadingScriptIsNotItsBase(t *testing.T) {
	of := mathGlyphRun("of", "CMR10", 100, 500, 10, 5)
	two := mathGlyphRun("2", "CMR7", 113.5, 498.5, 7, 3.5) // 0.35 em after "of", lowered
	phi := mathGlyphRun("φ", "CMMI10", 117, 500, 10, 6)
	one := mathGlyphRun("1", "CMR7", 123, 498.5, 7, 3.5)
	mc := mathCarveOf([]textRun{of, two, phi, one})
	if len(mc.formulas) != 1 || glyphMultiset(mc.formulas[0].glyphs) != glyphMultiset("2φ1") {
		t.Errorf("of _2φ_1 read as %+v, want the one formula 2φ1 without the word", mc.formulas)
	}
}

// TestAFormulaEndingALineKeepsTheJoiningSpaceOutOfIt: the space that joins a line ending in a formula to the next line
// is the sentence's — a plain span of its own — never appended to the formula's text.
func TestAFormulaEndingALineKeepsTheJoiningSpaceOutOfIt(t *testing.T) {
	sp := displaySpace{box: [4]float64{0, 0, 612, 792}, w: 612, h: 792}
	run := func(text string, x, y float64) textRun {
		return textRun{text: text, x: x, y: y, size: 10, width: 5 * float64(len([]rune(text)))}
	}
	x := run("x", 100, 700)
	x.math, x.mathBox = 1, [4]float64{100, 697, 105, 707}
	var lines []textLine
	for _, l := range joinRuns([]textRun{run("where", 72, 700), x, run("holds.", 72, 688)}, 0, nil) {
		lines = append(lines, *l)
	}
	if len(lines) != 2 {
		t.Fatalf("stimulus: %d lines, want 2", len(lines))
	}
	var unstyled int
	p := exportParagraph(sp, PageLinkSet{}, lines, false, &unstyled)
	var got []string
	for _, s := range p.Spans {
		if s.Math != nil {
			got = append(got, "<"+s.Text+">")
		} else {
			got = append(got, s.Text)
		}
	}
	if strings.Join(got, "|") != "where |<x>| holds." {
		t.Errorf("spans %q, want [\"where \" <x> \" holds.\"]", got)
	}
}

// TestAParagraphOfInlineFormulasIsNoDisplayFormula: only a paragraph whose every run is a DISPLAY formula is proposed as
// one (`formulaPiece`); a run of an inline formula is not.
func TestAParagraphOfInlineFormulasIsNoDisplayFormula(t *testing.T) {
	line := func(display bool) textLine {
		return textLine{runs: []textRun{{text: "x", math: 1, display: display}}}
	}
	if formulaPiece(textParagraph{lines: []textLine{line(false)}}) {
		t.Error("a paragraph of one inline formula read as a display formula")
	}
	if !formulaPiece(textParagraph{lines: []textLine{line(true)}}) {
		t.Error("a paragraph of one display formula was not")
	}
}

// TestTheCarveOutTakesAnAccentAndAnInnerSemicolon — ADR-233 §5, each rule with its stimulus and a control. A prose-face
// accent mark set over a maths-face letter is the formula's (`\hat x`), and one beside the formula is not; a prose `;`
// set solid between two of a formula's glyphs, a thin space after it, is the formula's (`(a;b)`), and one followed by a
// word space is the sentence's.
func TestTheCarveOutTakesAnAccentAndAnInnerSemicolon(t *testing.T) {
	fonts := map[string]string{
		"F1": "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"F2": "<< /Type /Font /Subtype /Type1 /BaseFont /CMMI10 /Encoding /WinAnsiEncoding /FirstChar 97 /LastChar 120 /Widths [529 429 433 520 466 496 477 576 345 412 521 298 878 600 485 503 446 451 469 361 572 485 716 572] >>",
	}
	formulaText := func(content string) []string {
		t.Helper()
		// A sentence on the line: a line of formulas alone is taken whole (`joinLines`), which would hide both rules.
		content += " BT /F1 10 Tf 1 0 0 1 20 700 Tm (We have) Tj 1 0 0 1 120 700 Tm (for every one of them.) Tj ET"
		l, _ := exportLayoutOf(t, pageWith(content, "", "", "", fonts))
		var out []string
		for _, f := range l.formulas {
			out = append(out, f.text)
		}
		return out
	}
	holds := func(fs []string, s string) bool {
		for _, f := range fs {
			if strings.Contains(f, s) {
				return true
			}
		}
		return false
	}
	// x̂ + y: the circumflex (WinAnsi 0x88) centred over the x.
	over := "BT /F2 10 Tf 1 0 0 1 50 700 Tm (x) Tj 1 0 0 1 60 700 Tm (y) Tj ET BT /F1 10 Tf 1 0 0 1 51.2 700 Tm (\\210) Tj ET"
	beside := "BT /F2 10 Tf 1 0 0 1 50 700 Tm (x) Tj 1 0 0 1 60 700 Tm (y) Tj ET BT /F1 10 Tf 1 0 0 1 67 700 Tm (\\210) Tj ET"
	if fs := formulaText(over); !holds(fs, "ˆ") {
		t.Errorf("an accent over a formula's letter: formulas %q, want it taken", fs)
	}
	if fs := formulaText(beside); len(fs) != 1 || holds(fs, "ˆ") {
		t.Errorf("an accent beside the formula: formulas %q, want one formula without it", fs)
	}
	// a;b: a (5.29 pt), the `;` set solid after it (2.78 pt), a thin space (1.6 pt), b; the control puts 2.4 pt (0.24
	// em, a shrunk word space) after the `;`, with a and b still one formula by the reach.
	inner := "BT /F2 10 Tf 1 0 0 1 50 700 Tm (a) Tj 1 0 0 1 59.7 700 Tm (b) Tj ET BT /F1 10 Tf 1 0 0 1 55.3 700 Tm (;) Tj ET"
	spaced := "BT /F2 10 Tf 1 0 0 1 50 700 Tm (a) Tj 1 0 0 1 60.5 700 Tm (b) Tj ET BT /F1 10 Tf 1 0 0 1 55.3 700 Tm (;) Tj ET"
	if fs := formulaText(inner); !holds(fs, ";") {
		t.Errorf("a semicolon inside a formula: formulas %q, want it taken", fs)
	}
	if fs := formulaText(spaced); len(fs) != 1 || holds(fs, ";") {
		t.Errorf("a semicolon followed by a word space: formulas %q, want one formula without it", fs)
	}
	// And one with a word space BEFORE it (2.4 pt), a thin space after: the sentence's too.
	before := "BT /F2 10 Tf 1 0 0 1 50 700 Tm (a) Tj 1 0 0 1 61 700 Tm (b) Tj ET BT /F1 10 Tf 1 0 0 1 57.7 700 Tm (;) Tj ET"
	if fs := formulaText(before); len(fs) != 1 || holds(fs, ";") {
		t.Errorf("a semicolon after a word space: formulas %q, want one formula without it", fs)
	}
}

// TestAnUprightGreekLetterInTheRomanFaceIsAFormula (/pending 1012): `$\Theta$` is set in CMR10's OT1 Greek slot, so no
// maths face holds it; Computer Modern's and Latin Modern's roman faces carry no Greek in text, so the letter seeds a
// formula there. A Greek word in any other face stays prose, and so does a Latin letter in the roman face.
func TestAnUprightGreekLetterInTheRomanFaceIsAFormula(t *testing.T) {
	carve := func(runs ...textRun) []carvedFormula {
		_, _, mc := carveMaths(runs, nil)
		return mc.formulas
	}
	we := mathGlyphRun("we have", "CMR10", 50, 500, 10, 5)
	for _, font := range []string{"ABCDEF+CMR10", "LMRoman10-Regular", "CMBX12"} {
		theta := mathGlyphRun("Θ", font, 100, 500, 10, 7)
		if fs := carve(we, theta); len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset("Θ") {
			t.Errorf("Θ in %s read as %+v, want one formula Θ", font, fs)
		}
	}
	for _, c := range []struct{ text, font string }{{"Θ", "DejaVuSans"}, {"Θ", "CMTI10"}, {"T", "CMR10"}} {
		if fs := carve(we, mathGlyphRun(c.text, c.font, 100, 500, 10, 7)); len(fs) != 0 {
			t.Errorf("%s in %s read as %+v, want prose", c.text, c.font, fs)
		}
	}
}

// TestALoneLetterInThePairedTextItalicIsAFormula (/pending 1012): mathpazo sets a formula's Latin letters in Palatino's
// text italic, so on a page that sets a glyph in PazoMath a ONE-letter token of URW Palladio Italic is a formula; a
// longer italic word is emphasis and stays prose, and the same letter on a page with no PazoMath glyph is prose.
func TestALoneLetterInThePairedTextItalicIsAFormula(t *testing.T) {
	carve := func(runs ...textRun) []carvedFormula {
		_, _, mc := carveMaths(runs, nil)
		return mc.formulas
	}
	prose := mathGlyphRun("we have", "NYTWBJ+URWPalladioL-Roma", 50, 500, 10, 5)
	pi := mathGlyphRun("π", "BTIYUW+PazoMath-Italic", 300, 500, 10, 6) // the page's PazoMath glyph, far from the letter
	x := mathGlyphRun("X", "ZZVTUT+URWPalladioL-Ital", 100, 500, 10, 7)
	fs := carve(prose, x, pi)
	found := false
	for _, f := range fs {
		found = found || glyphMultiset(f.glyphs) == glyphMultiset("X")
	}
	if !found {
		t.Errorf("a lone italic X beside PazoMath read as %+v, want X a formula", fs)
	}
	if fs := carve(prose, x); len(fs) != 0 {
		t.Errorf("a lone italic X with no PazoMath on the page read as %+v, want prose", fs)
	}
	article := mathGlyphRun("a", "ZZVTUT+URWPalladioL-Ital", 100, 500, 10, 5)
	for _, f := range carve(prose, article, pi) {
		if strings.Contains(f.glyphs, "a") {
			t.Errorf("the italic article beside PazoMath read as %+v, want prose", f)
		}
	}
	word := mathGlyphRun("Xy", "ZZVTUT+URWPalladioL-Ital", 100, 500, 10, 7)
	for _, f := range carve(prose, word, pi) {
		if strings.ContainsAny(f.glyphs, "Xy") {
			t.Errorf("an italic word beside PazoMath read as %+v, want prose", f)
		}
	}
}

// TestWhatFollowsAScriptCapitalIsReachedPastItsOverhang (/pending 1012): `\mathscr L=(L` in rsfs10 sets the `=` 0.67 em
// past the ℒ's advance (2605.18304, measured), which the plain reach does not span; a script capital reaches past its
// italic correction on its right, and an italic letter at the same distance does not.
func TestWhatFollowsAScriptCapitalIsReachedPastItsOverhang(t *testing.T) {
	carve := func(rs ...textRun) []carvedFormula {
		left := rs[0].x
		for _, r := range rs {
			left = math.Min(left, r.x)
		}
		_, _, mc := carveMaths(append([]textRun{mathGlyphRun("where", "CMR10", left-40, rs[0].y, 10, 5)}, rs...), nil)
		return mc.formulas
	}
	for _, c := range []struct {
		font string
		one  bool
	}{{"FOMKZV+rsfs10", true}, {"CMSY10", true}, {"CMMI10", false}, {"MSBM10", false}} { // \mathbb has no overhang
		l := mathGlyphRun("L", c.font, 222, 500, 10, 9.5)
		eq := mathGlyphRun("=", "CMR10", 238.2, 500, 10, 7.8) // 0.67 em past the L's advance
		fs := carve(l, eq)
		if got := len(fs) == 1 && glyphMultiset(fs[0].glyphs) == glyphMultiset("L="); got != c.one {
			t.Errorf("L in %s then = 0.67 em on read as %+v, want one formula L= %v", c.font, fs, c.one)
		}
	}
	// On its left the overhang adds nothing: an = 0.62 em before the script capital is not reached from it.
	eq := mathGlyphRun("=", "CMR10", 206.5, 500, 10, 7.8)
	l := mathGlyphRun("L", "FOMKZV+rsfs10", 220.5, 500, 10, 9.5)
	big := mathGlyphRun("Z", "CMMI10", 100, 300, 20, 14) // a larger glyph elsewhere widens the page's search window
	we := mathGlyphRun("where", "CMR10", 178.5, 500, 10, 5)
	_, _, mc := carveMaths([]textRun{we, eq, l, big}, nil)
	for _, f := range mc.formulas {
		if strings.Contains(f.glyphs, "=") {
			t.Errorf("= 0.62 em before a script L read as %+v, want the = apart", f)
		}
	}
}

// TestASlashOrAColonBetweenTwoFormulasJoinsThem (/pending 1012): mathpazo sets `X/S`'s slash and `f:X\to S`'s colon in
// the prose face; a slash set solid between two formula glyphs, and a colon a relation's thick space from both, join
// them. A sentence's colon set solid after a word, and a spaced slash, do not.
func TestASlashOrAColonBetweenTwoFormulasJoinsThem(t *testing.T) {
	carve := func(rs ...textRun) []carvedFormula {
		_, _, mc := carveMaths(append([]textRun{mathGlyphRun("where", "CMR10", rs[0].x-40, rs[0].y, 10, 5)}, rs...), nil)
		return mc.formulas
	}
	one := func(name, want string, rs ...textRun) {
		t.Helper()
		fs := carve(rs...)
		if len(fs) != 1 || glyphMultiset(fs[0].glyphs) != glyphMultiset(want) {
			t.Errorf("%s read as %+v, want one formula %s", name, fs, want)
		}
	}
	one("X/S", "X/S", mathGlyphRun("X", "CMMI10", 100, 500, 10, 8), mathGlyphRun("/", "CMR10", 108, 500, 10, 5),
		mathGlyphRun("S", "CMMI10", 113, 500, 10, 6))
	one("f : X", "f:X", mathGlyphRun("f", "CMMI10", 100, 500, 10, 5), mathGlyphRun(":", "CMR10", 107.8, 500, 10, 2.8),
		mathGlyphRun("X", "CMMI10", 113.4, 500, 10, 8))
	// Apart: a slash a word space from both, and a colon solid after its glyph with a word space on.
	for _, c := range []struct {
		name string
		rs   []textRun
	}{
		{"X / S", []textRun{mathGlyphRun("X", "CMMI10", 100, 500, 10, 8), mathGlyphRun("/", "CMR10", 111.3, 500, 10, 5),
			mathGlyphRun("S", "CMMI10", 119.6, 500, 10, 6)}},
		{"f: X", []textRun{mathGlyphRun("f", "CMMI10", 100, 500, 10, 5), mathGlyphRun(":", "CMR10", 105, 500, 10, 2.8),
			mathGlyphRun("X", "CMMI10", 111.1, 500, 10, 8)}},
	} {
		for _, f := range carve(c.rs...) {
			if strings.ContainsAny(f.glyphs, "/:") {
				t.Errorf("%s read as %+v, want the mark apart", c.name, f)
			}
		}
	}
}
