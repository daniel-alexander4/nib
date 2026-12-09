package read

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
	"nib/internal/testpdf"
)

// TestATeXPageReadsAsItsSourcesBlocks: the committed TeX fixture (pdfops' testdata/tex) reads into the model as the LaTeX
// source's blocks — the display formula a Formula block of one Math span, the inline formulas Math spans inside their
// sentences — every formula alt-only, cause not-asked, until P02.S02b (PLAN-pdf-maths P02.S01 T05, grill E1).
func TestATeXPageReadsAsItsSourcesBlocks(t *testing.T) {
	pdf, err := os.ReadFile("../../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../pdfops/testdata/tex/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var e struct {
		Blocks []struct{ Kind, Starts string } `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &e); err != nil || len(e.Blocks) != 7 {
		t.Fatalf("stimulus: expected.json's blocks (%d, %v)", len(e.Blocks), err)
	}
	d, err := Read(context.Background(), pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []docmodel.Block
	for _, b := range d.Blocks {
		if !b.Running {
			got = append(got, b)
		}
	}
	// The page number stands last as a paragraph of its own (pdfops' TestTheFixtureBlocksAreTheSourcesParagraphs says why).
	if n := len(got); n > 0 && got[n-1].Kind == docmodel.Paragraph && got[n-1].Text() == "1" {
		got = got[:n-1]
	}
	if len(got) != len(e.Blocks) {
		for _, b := range got {
			t.Logf("%s %q", b.Kind, b.Text())
		}
		t.Fatalf("%d blocks, want %d", len(got), len(e.Blocks))
	}
	inline, display := 0, 0
	for i, b := range got {
		want := e.Blocks[i]
		text := b.Text()
		if b.Kind == docmodel.ListItem {
			text = b.Marker + " " + text
		}
		if string(b.Kind) != want.Kind || !strings.HasPrefix(text, want.Starts) {
			t.Errorf("block %d is %s %q, want %s starting %q", i+1, b.Kind, text, want.Kind, want.Starts)
		}
		for _, s := range b.Spans {
			if s.Math == nil {
				continue
			}
			if s.Math.Outcome != docmodel.MathOutcomeAltOnly || s.Math.Cause != docmodel.MathCauseNotAsked {
				t.Errorf("formula %q is %s/%s, want alt-only/not-asked", s.Text, s.Math.Outcome, s.Math.Cause)
			}
			if b.Kind == docmodel.Formula {
				display++
			} else {
				inline++
			}
		}
		if b.Kind == docmodel.Formula && (len(b.Spans) != 1 || b.Spans[0].Math == nil) {
			t.Errorf("the Formula block holds %d spans, want one Math span", len(b.Spans))
		}
	}
	if inline != 7 || display != 1 {
		t.Errorf("%d inline and %d display formulas, want 7 and 1", inline, display)
	}
}

// TestAPageOfUnreadableFormulasIsFlagged: the carve-out takes an unreadable region's glyphs out of UnreadGlyphs, so the
// page is flagged from the formula count instead (L3).
func TestAPageOfUnreadableFormulasIsFlagged(t *testing.T) {
	var ep pdfops.ExportPage
	if ReadWithUnreadGlyphs(ep) {
		t.Fatal("stimulus: a page with nothing unread is not flagged")
	}
	ep.Formulas.Unreadable = 1
	if !ReadWithUnreadGlyphs(ep) {
		t.Error("a page whose only unread glyphs are in an unreadable formula is not flagged")
	}
	ep.Formulas.Unreadable, ep.Visibility.UnreadGlyphs = 0, 3
	if !ReadWithUnreadGlyphs(ep) {
		t.Error("a page with unread glyphs is not flagged")
	}
}

// TestATreeFormulaIsAFormula: a tagged document's Formula element is read as a formula, never as a paragraph of its
// glyphs (PLAN-pdf-maths D7's tagged pin, grill T06): at block level a Formula block of one Math span, inside a paragraph
// or a list item a Math span among its parent's words. Its text is its /Alt, else the page's formula under its Place,
// else the fixed words.
func TestATreeFormulaIsAFormula(t *testing.T) {
	inline := [4]float64{0.40, 0.10, 0.50, 0.12}
	tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kids: []int{1, 3, 4, 5}, Kind: "Document", Page: 1, Text: "We have x2=1 here.y=2Last z.Find a+b."},
		{Parent: 0, Kids: []int{2}, Kind: "P", Page: 1, Text: "We have x2=1 here."},
		{Parent: 1, Kind: "Formula", Page: 1, Text: "x2=1", Place: inline},
		{Parent: 0, Kind: "Formula", Page: 1, Text: "y=2", Alt: "y equals 2", Place: [4]float64{0.3, 0.2, 0.6, 0.25}},
		{Parent: 0, Kids: []int{6}, Kind: "P", Page: 1, Text: "Last z."},
		{Parent: 0, Kids: []int{7}, Kind: "L", Page: 1, Text: "Find a+b."},
		{Parent: 4, Kind: "Formula", Page: 1, Text: "z", Place: [4]float64{0.8, 0.8, 0.82, 0.82}},
		{Parent: 5, Kids: []int{8}, Kind: "LI", Page: 1, Text: "Find a+b."},
		{Parent: 7, Kind: "Formula", Page: 1, Text: "a+b", Alt: "a plus b"},
	}}
	tree.Elements[0].Kids = []int{1, 3, 4, 5}
	at := []int{-1, 0, 8, -1, -1, -1, 5, 0, 5} // where each formula's glyphs stand in its parent's words
	byPage, _, places := treeBlocksWithFormulas(tree, at)
	got := byPage[1]
	if len(got) != 4 || len(places) != 4 {
		t.Fatalf("%d blocks and %d formulas, want 4 and 4: %+v", len(got), len(places), got)
	}
	if got[0].Kind != docmodel.Paragraph || len(got[0].Spans) != 3 || got[0].Spans[0].Text != "We have " ||
		got[0].Spans[1].Math == nil || got[0].Spans[2].Text != " here." {
		t.Errorf("the paragraph is %+v, want its words either side of one Math span", got[0])
	}
	if got[1].Kind != docmodel.Formula || len(got[1].Spans) != 1 || got[1].Spans[0].Math == nil {
		t.Errorf("the block-level formula is %+v, want a Formula block of one Math span", got[1])
	}
	if got[3].Kind != docmodel.ListItem || len(got[3].Spans) != 3 || got[3].Spans[1].Math == nil {
		t.Errorf("the list item is %+v, want a Math span inside it", got[3])
	}
	// The page's own formula stands under the inline one's Place, and none under "z".
	ep := pdfops.ExportPage{Page: 1, Blocks: []pdfops.ExportBlock{{Role: "P", Table: -1, Figure: -1, Paragraph: pdfops.ExportParagraph{
		Spans: []pdfops.ExportSpan{{Text: "We have "}, {Text: "x^2 = 1", Math: &pdfops.ExportMath{Rect: pdfops.MapRect{0.41, 0.10, 0.49, 0.12}}}, {Text: " here."}},
	}}}}
	if overlap(inline, [4]float64(ep.Blocks[0].Paragraph.Spans[1].Math.Rect)) <= 0 {
		t.Fatal("stimulus: the page's formula overlaps the inline element's Place")
	}
	res, unread := withFormulas(got, ep, places)
	if unread != 1 {
		t.Errorf("%d formulas read unreadable, want 1 (\"z\", with no region under it)", unread)
	}
	want := []string{"x^2 = 1", "y equals 2", pdfops.FormulaUnreadable, "a plus b"}
	var texts []string
	for _, b := range res {
		for _, sp := range b.Spans {
			if sp.Math != nil {
				texts = append(texts, sp.Text)
				if sp.Math.Outcome != docmodel.MathOutcomeAltOnly || sp.Math.Cause != docmodel.MathCauseNotAsked {
					t.Errorf("formula %q is %s/%s, want the proposal's alt-only/not-asked", sp.Text, sp.Math.Outcome, sp.Math.Cause)
				}
			}
		}
	}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Errorf("formula texts %q, want %q", texts, want)
	}
	if got[0].Spans[1].Text != "" {
		t.Error("withFormulas wrote into the tree's own blocks")
	}
	// One region of the page is given once: a second formula over it takes the fixed words.
	twice := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kind: "Formula", Page: 1, Text: "x2=1", Place: inline},
		{Parent: -1, Kind: "Formula", Page: 1, Text: "x2=1", Place: inline},
	}}
	tb, _, tp := treeBlocksWithFormulas(twice, nil)
	if r, _ := withFormulas(tb[1], ep, tp); len(r) != 2 || r[0].Spans[0].Text != "x^2 = 1" || r[1].Spans[0].Text != pdfops.FormulaUnreadable {
		t.Errorf("two formulas over one region read %+v", r)
	}
	// A list item's formulas are its own: one in a list nested inside it is the nested item's, even where its glyphs
	// also stand in the item's words.
	nested := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kids: []int{1}, Kind: "L", Page: 1},
		{Parent: 0, Kids: []int{2, 3}, Kind: "LI", Page: 1, Text: "Take b and a.Then a."},
		{Parent: 1, Kind: "Formula", Page: 1, Text: "b"},
		{Parent: 1, Kids: []int{4}, Kind: "L", Page: 1, Text: "Then a."},
		{Parent: 3, Kids: []int{5}, Kind: "LI", Page: 1, Text: "Then a."},
		{Parent: 4, Kind: "Formula", Page: 1, Text: "a"},
	}}
	nb, _, _ := treeBlocksWithFormulas(nested, []int{-1, -1, 5, 13, 0, 5})
	maths := 0
	for _, sp := range nb[1][0].Spans {
		if sp.Math != nil {
			maths++
		}
	}
	if len(nb[1]) != 2 || maths != 1 || !strings.Contains(nb[1][0].Text(), " and a.") {
		t.Errorf("the outer item is %+v (%d formulas), want one formula and its own words", nb[1], maths)
	}
}

// TestTheTreeAndThePageCompareProseOnly: the proposal says a formula in its linear text and the tree in its glyphs, so
// `sameWords` leaves formulas out on both sides — a Formula block whole and a Math span in its paragraph — and the
// words either side of one stay apart ("so" and "," on the tree side, written with no space). Everything else counts.
func TestTheTreeAndThePageCompareProseOnly(t *testing.T) {
	m := &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseNotAsked}
	page := []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "so "}, {Text: "x^2 = 1", Math: m}, {Text: ", hence"}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "(a)/(b)", Math: m}}},
	}
	tree := []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "so"}, {Text: "x2=1", Math: m}, {Text: ", hence"}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "ab", Math: m}}},
	}
	all := func(b []docmodel.Block) map[string]int { w := map[string]int{}; words(b, w); return w }
	// The tree writes its formula's glyphs with no space either side: words() counts "sox2=1,", proseWords "so" and ",".
	if all(page)["x^2"] != 1 || all(tree)["sox2=1,"] != 1 {
		t.Fatal("stimulus: the two sides say their formulas differently, and words() counts them")
	}
	if !sameWords(tree, page) {
		t.Error("the two sides disagree on their formulas alone, and the page refused its tree")
	}
	tree[0].Spans[2].Text = ", whence"
	if sameWords(tree, page) {
		t.Error("a prose word that differs went unseen")
	}
}

// TestTheTaggedFixturesFormulasAreReadFromTheTree: on `tagged.pdf` (TeX Live 2023's `testphase=math`, grill pin A3) the
// tree's eight Formula elements become one Formula block and seven Math spans, each given the linear text of the page's
// own region under it — never TeX Live's /ActualText ("LaTeX formula starts …") — and, formulas left out of both sides,
// the tree's prose is the page's word for word, so the page is read from the TREE and nothing is flagged. The structure
// view parts the words pdfTeX drew with no space glyph between them (a line end, a label beside its heading) where the
// page reading does (T06b); before it did, six joined words sent this page to the proposal.
func TestTheTaggedFixturesFormulasAreReadFromTheTree(t *testing.T) {
	pdf, err := os.ReadFile("../../pdfops/testdata/tex/tagged.pdf")
	if err != nil {
		t.Fatal(err)
	}
	tree, at, err := pdfops.ReadStructureJoined(pdf)
	if err != nil {
		t.Fatal(err)
	}
	ed, err := pdfops.ExportRead(context.Background(), pdf, nil)
	if err != nil || len(ed.Pages) != 1 {
		t.Fatalf("export read: %d pages, %v", len(ed.Pages), err)
	}
	ep := ed.Pages[0]
	nTree, nPage := 0, 0
	var regions []string
	for _, e := range tree.Elements {
		if e.Standard == "Formula" {
			nTree++
		}
	}
	for _, b := range ep.Blocks {
		for _, sp := range b.Paragraph.Spans {
			if sp.Math != nil {
				nPage++
				regions = append(regions, sp.Text)
			}
		}
	}
	if nTree != 8 || nPage != 8 {
		t.Fatalf("stimulus: 8 Formula elements and 8 page formulas, got %d and %d", nTree, nPage)
	}
	byPage, _, places := treeBlocksWithFormulas(tree, at)
	blocks, unread := withFormulas(byPage[1], ep, places)
	if unread != 0 {
		t.Errorf("%d tree formulas read unreadable", unread)
	}
	display, inline := 0, 0
	var texts []string
	for _, b := range blocks {
		for _, sp := range b.Spans {
			if sp.Math == nil {
				continue
			}
			if b.Kind == docmodel.Formula {
				display++
			} else {
				inline++
			}
			texts = append(texts, sp.Text)
			if strings.Contains(sp.Text, "LaTeX") || sp.Text == pdfops.FormulaUnreadable {
				t.Errorf("a tree formula reads %q", sp.Text)
			}
		}
	}
	if display != 1 || inline != 7 {
		t.Errorf("%d Formula blocks and %d Math spans from the tree, want 1 and 7", display, inline)
	}
	sort.Strings(texts)
	sort.Strings(regions)
	if strings.Join(texts, "|") != strings.Join(regions, "|") {
		t.Errorf("tree formulas read %q, want the page's regions %q", texts, regions)
	}
	// The two sides agree word for word, the formulas left out of both.
	tw, pw := map[string]int{}, map[string]int{}
	proseWords(blocks, tw)
	proseWords(proposalBlocks(ep), pw)
	for w, n := range tw {
		if pw[w] != n {
			t.Errorf("the tree reads %q %d times, the page %d", w, n, pw[w])
		}
	}
	for w, n := range pw {
		if _, ok := tw[w]; !ok {
			t.Errorf("the page reads %q %d times, the tree never", w, n)
		}
	}
	d, err := Read(context.Background(), pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Report.Source != docmodel.SourceTree || len(d.Report.FlaggedPages) != 0 || len(d.Blocks) != 7 {
		t.Errorf("read from %s in %d blocks, flagged %v; want the tree's 7, nothing flagged", d.Report.Source, len(d.Blocks), d.Report.FlaggedPages)
	}
	display, inline = 0, 0
	for _, b := range d.Blocks {
		for _, sp := range b.Spans {
			if sp.Math == nil {
				continue
			}
			if b.Kind == docmodel.Formula {
				display++
			} else {
				inline++
			}
			if strings.Contains(sp.Text, "LaTeX") || sp.Text == pdfops.FormulaUnreadable || sp.Text == "" {
				t.Errorf("a formula read from the tree reads %q", sp.Text)
			}
		}
	}
	if display != 1 || inline != 7 {
		t.Errorf("the document read %d Formula blocks and %d Math spans, want 1 and 7", display, inline)
	}
}

// TestATaggedPageThatAgreesTakesItsTreesFormula: a tagged page whose prose agrees with the proposal's, formulas left
// out of both sides, takes its tree, and the tree's Formula is a Math span whose text is the page's own region under it
// — not the element's /ActualText, which TeX Live's tagging fills with the LaTeX source (grill T06, pin A3).
func TestATaggedPageThatAgreesTakesItsTreesFormula(t *testing.T) {
	content := "/P <</MCID 0>> BDC\nBT /F1 12 Tf 72 700 Td (We have ) Tj ET\nEMC\n" +
		"/Formula <</MCID 1>> BDC\nBT /F2 12 Tf 125 700 Td (x) Tj ET\nEMC\n" +
		"/P <</MCID 2>> BDC\nBT /F1 12 Tf 133 700 Td ( here.) Tj ET\nEMC\n"
	stream := fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
	pdf := testpdf.Assemble(map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /StructTreeRoot 7 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /StructParents 0 /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> /Contents 4 0 R >>",
		4:  stream,
		5:  "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		6:  "<< /Type /Font /Subtype /Type1 /BaseFont /CMMI10 /Encoding /WinAnsiEncoding /FirstChar 120 /LastChar 120 /Widths [572] >>",
		7:  "<< /Type /StructTreeRoot /K [10 0 R] /ParentTree 9 0 R /ParentTreeNextKey 1 >>",
		9:  "<< /Nums [0 [10 0 R 11 0 R 10 0 R]] >>",
		10: "<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R /K [0 11 0 R 2] >>",
		11: "<< /Type /StructElem /S /Formula /P 10 0 R /Pg 3 0 R /K 1 /ActualText (LaTeX formula starts x) >>",
	})
	ed, err := pdfops.ExportRead(context.Background(), pdf, nil)
	if err != nil || len(ed.Pages) != 1 || ed.Pages[0].Formulas.Inline != 1 {
		t.Fatalf("stimulus: one page with one inline formula, got %+v, %v", ed.Pages, err)
	}
	d, err := Read(context.Background(), pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Report.Source != docmodel.SourceTree || len(d.Report.FlaggedPages) != 0 {
		t.Fatalf("read from %s, flagged %v: the tree was refused", d.Report.Source, d.Report.FlaggedPages)
	}
	var maths []string
	for _, b := range d.Blocks {
		for _, sp := range b.Spans {
			if sp.Math != nil {
				maths = append(maths, sp.Text)
			}
		}
	}
	if len(maths) != 1 || maths[0] != "x" {
		t.Errorf("the tree's formula reads %q, want the page's region \"x\"", maths)
	}
}

// TestAFormulaIsCutWhereTheTreeSaysItStands (R1, R11): a formula inside a paragraph is cut out of the paragraph's words at
// the place the structure view says its glyphs stand — never at the first match of its glyphs, which for a one-letter
// formula is inside a word ("Co|n|sider"). White space the formula's own text carries is the prose's, and a formula
// with no place in its parent's words stays in the prose.
func TestAFormulaIsCutWhereTheTreeSaysItStands(t *testing.T) {
	read := func(ft string, at int) []docmodel.Span {
		tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
			{Parent: -1, Kids: []int{1}, Kind: "P", Page: 1, Text: "Consider n here"},
			{Parent: 0, Kind: "Formula", Page: 1, Text: ft},
		}}
		byPage, _, _ := treeBlocksWithFormulas(tree, []int{-1, at})
		if len(byPage[1]) != 1 {
			t.Fatalf("%d blocks, want the one paragraph", len(byPage[1]))
		}
		return byPage[1][0].Spans
	}
	shape := func(sp []docmodel.Span) string {
		var parts []string
		for _, s := range sp {
			if s.Math != nil {
				parts = append(parts, "<math>")
			} else {
				parts = append(parts, s.Text)
			}
		}
		return strings.Join(parts, "|")
	}
	for _, c := range []struct {
		name, ft string
		at       int
		want     string
	}{
		{"the formula where its glyphs stand", "n", 9, "Consider |<math>| here"},
		{"its own white space is the prose's", " n ", 8, "Consider |<math>| here"},
		{"a formula with no place stays in the prose", "n", -1, "Consider n here"},
		{"a place the glyphs do not run on from is no place", "n", 15, "Consider n here"},
	} {
		if got := shape(read(c.ft, c.at)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A list item's words are its text less the lists nested in it; a formula whose glyphs those words no longer hold
	// unbroken — one holding such a list — is not cut out of them.
	item := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kids: []int{1}, Kind: "L", Page: 1},
		{Parent: 0, Kids: []int{2}, Kind: "LI", Page: 1, Text: "Take a b c now"},
		{Parent: 1, Kids: []int{3}, Kind: "Formula", Page: 1, Text: "a b c"},
		{Parent: 2, Kids: []int{4}, Kind: "L", Page: 1, Text: "b"},
		{Parent: 3, Kind: "LI", Page: 1, Text: "b"},
	}}
	// A formula that opens its parent's words is cut there, at offset 0, not passed over.
	lead := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kids: []int{1}, Kind: "P", Page: 1, Text: "n is here"},
		{Parent: 0, Kind: "Formula", Page: 1, Text: "n"},
	}}
	if lb, _, _ := treeBlocksWithFormulas(lead, []int{-1, 0}); len(lb[1]) != 1 || shape(lb[1][0].Spans) != "<math>| is here" {
		t.Errorf("a formula opening its parent's words: %+v", lb[1])
	}
	ib, _, _ := treeBlocksWithFormulas(item, []int{-1, -1, 5, 2, 0})
	if len(ib[1]) == 0 || shape(ib[1][0].Spans) != "Take a  c now" {
		t.Errorf("a formula broken by a list the item leaves out: %+v", ib[1])
	}
}

// TestRegionsAreGivenOutOverThePageByOverlap (R4, R5): the page's formula regions go to the tree's formulas by
// descending overlap over the whole page, each once — a line-broken formula listed first, whose Place takes in a
// neighbour's region, does not rob the neighbour of it; an /Alt formula holds the region it stands over; a formula left
// with none is counted; and a formula that draws no glyphs is kept only over a region, never invented.
func TestRegionsAreGivenOutOverThePageByOverlap(t *testing.T) {
	broken := [4]float64{0.1, 0.1, 0.7, 0.3} // two lines' union: takes in part of the neighbour's region
	own := [4]float64{0.1, 0.1, 0.2, 0.12}   // its first line
	neigh := [4]float64{0.6, 0.25, 0.8, 0.3}
	alt := [4]float64{0.1, 0.5, 0.3, 0.55}
	ghost := [4]float64{0.1, 0.7, 0.3, 0.75}
	tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kind: "Formula", Page: 1, Text: "ab", Place: broken},
		{Parent: -1, Kind: "Formula", Page: 1, Text: "c", Place: neigh},
		{Parent: -1, Kind: "Formula", Page: 1, Text: "d", Alt: "the author's d", Place: alt},
		{Parent: -1, Kind: "Formula", Page: 1, Text: "e", Place: [4]float64{0.1, 0.45, 0.3, 0.55}}, // over the /Alt one's region
		{Parent: -1, Kind: "Formula", Page: 1, Alt: "drawn nowhere"},
		{Parent: -1, Kind: "Formula", Page: 1, Alt: "a picture of f", Place: ghost},
	}}
	region := func(text string, r [4]float64) pdfops.ExportBlock {
		return pdfops.ExportBlock{Role: "Formula", Table: -1, Figure: -1, Paragraph: pdfops.ExportParagraph{
			Spans: []pdfops.ExportSpan{{Text: text, Math: &pdfops.ExportMath{Rect: pdfops.MapRect(r)}}}}}
	}
	ep := pdfops.ExportPage{Page: 1, Blocks: []pdfops.ExportBlock{region("a b", own), region("c", neigh), region("d", alt),
		region("f", ghost)}}
	if !(overlap(broken, neigh) > overlap(broken, own) && overlap(neigh, neigh) > overlap(broken, neigh) && overlap(tree.Elements[3].Place, alt) > 0) {
		t.Fatal("stimulus: the broken formula overlaps the neighbour's region more than its own, and less than the neighbour does")
	}
	tb, _, places := treeBlocksWithFormulas(tree, nil)
	got, unread := withFormulas(tb[1], ep, places)
	var texts []string
	for _, b := range got {
		texts = append(texts, b.Text())
	}
	want := []string{"a b", "c", "the author's d", pdfops.FormulaUnreadable, "a picture of f"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Errorf("formulas read %q, want %q", texts, want)
	}
	if unread != 1 {
		t.Errorf("%d formulas counted unreadable, want 1", unread)
	}
}

// TestATreeFormulaOverProseIsNotTaken (R6): the tree's formulas are left out of the comparison, so a tree that calls a
// prose word a formula — where the page reads it as prose — must disagree with the page, and the page reads its
// proposal; where the page carves the same word as a formula, the two agree.
func TestATreeFormulaOverProseIsNotTaken(t *testing.T) {
	tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kids: []int{1}, Kind: "P", Page: 1, Text: "We have hello here."},
		{Parent: 0, Kind: "Formula", Page: 1, Text: "hello"},
	}}
	tb, _, _ := treeBlocksWithFormulas(tree, []int{-1, 8})
	prose := []docmodel.Block{{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "We have hello here."}}}}
	if takesTree(tb[1], prose) {
		t.Error("a tree formula over a word the page reads as prose was taken")
	}
	m := &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseNotAsked}
	carved := []docmodel.Block{{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "We have "}, {Text: "hello", Math: m}, {Text: " here."}}}}
	if !takesTree(tb[1], carved) {
		t.Error("the page carves the same formula and the tree was refused")
	}
	// A tree that holds nothing on a page is taken only for a page that holds nothing: a page of one picture has no
	// words to disagree on, and reads the proposal's picture.
	picture := []docmodel.Block{{Kind: docmodel.Figure, Image: &docmodel.Image{}}}
	if takesTree(nil, picture) || !takesTree(nil, nil) {
		t.Error("an empty tree was taken for a page of one picture, or refused for an empty page")
	}
}

// TestAFormulaTakesTheRegionItOverlapsMostFirst (R4): regions are given out largest overlap first, so a formula whose
// Place reaches a sliver into its neighbour's region keeps its own and leaves the neighbour the neighbour's. Taken
// smallest overlap first, the sliver would be given out before either formula's own region.
func TestAFormulaTakesTheRegionItOverlapsMostFirst(t *testing.T) {
	own := [4]float64{0.1, 0.1, 0.3, 0.15}
	next := [4]float64{0.3, 0.1, 0.5, 0.15}
	reach := [4]float64{0.1, 0.1, 0.31, 0.15} // its own region and a sliver of the next one's
	tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kind: "Formula", Page: 1, Text: "g", Place: reach},
		{Parent: -1, Kind: "Formula", Page: 1, Text: "h", Place: next},
	}}
	region := func(text string, r [4]float64) pdfops.ExportBlock {
		return pdfops.ExportBlock{Role: "Formula", Table: -1, Figure: -1, Paragraph: pdfops.ExportParagraph{
			Spans: []pdfops.ExportSpan{{Text: text, Math: &pdfops.ExportMath{Rect: pdfops.MapRect(r)}}}}}
	}
	ep := pdfops.ExportPage{Page: 1, Blocks: []pdfops.ExportBlock{region("g", own), region("h", next)}}
	if o := overlap(reach, next); !(o > 0 && o < overlap(reach, own) && o < overlap(next, next)) {
		t.Fatal("stimulus: the first formula reaches a sliver into the second's region")
	}
	tb, _, places := treeBlocksWithFormulas(tree, nil)
	got, unread := withFormulas(tb[1], ep, places)
	var texts []string
	for _, b := range got {
		texts = append(texts, b.Text())
	}
	if strings.Join(texts, "|") != "g|h" || unread != 0 {
		t.Errorf("formulas read %q with %d unreadable, want [g h] and none", texts, unread)
	}
}

// TestAPageDrawingMathsAsShapesWritesItsFormulasInTheirSentence — ADR-234 on a tagged page (code review of P05.S01): a
// book that tags a formula drawn as shapes as a Figure gives it no box, so a page whose read drew maths as shapes is
// read from the proposal, and the formula is a Math span in its paragraph with a crop requested; it is never a
// placeholder picture apart from the paragraph while the facts say it was kept.
func TestAPageDrawingMathsAsShapesWritesItsFormulasInTheirSentence(t *testing.T) {
	glyph := func(x float64) string {
		return fmt.Sprintf("%g 700 m %g 707 %g 707 %g 700 c h ", x, x+1, x+5, x+6)
	}
	content := "/P <</MCID 0>> BDC\nBT /F1 12 Tf 72 700 Td (We have ) Tj ET\nEMC\n" +
		"/Figure <</MCID 1>> BDC\n" + glyph(130) + glyph(138) + glyph(146) + "f\nEMC\n" +
		"/P <</MCID 2>> BDC\nBT /F1 12 Tf 156 700 Td ( for every one.) Tj ET\nEMC\n" +
		// A real picture with the author's description: the proposal keeps it (ADR-235 §6).
		// The tree boxes an element by its text alone, so the chart carries a label of its own.
		"/Figure <</MCID 3>> BDC\nq 100 0 0 80 300 400 cm /Im1 Do Q\nEMC\n" +
		"/Figure <</MCID 4>> BDC\nBT /F1 10 Tf 320 440 Td (Sales) Tj ET\nEMC\n"
	stream := fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
	pdf := testpdf.Assemble(map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /StructTreeRoot 7 0 R >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /StructParents 0 /Resources << /Font << /F1 5 0 R >> /XObject << /Im1 6 0 R >> >> /Contents 4 0 R >>",
		4:  stream,
		5:  "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		6:  "<< /Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /ASCIIHexDecode /Length 9 >>\nstream\n80408040>\nendstream",
		7:  "<< /Type /StructTreeRoot /K [10 0 R 12 0 R] /ParentTree 9 0 R /ParentTreeNextKey 1 >>",
		9:  "<< /Nums [0 [10 0 R 11 0 R 10 0 R 12 0 R 12 0 R]] >>",
		10: "<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R /K [0 11 0 R 2] >>",
		11: "<< /Type /StructElem /S /Figure /P 10 0 R /Pg 3 0 R /K 1 /Alt (x plus y) >>",
		12: "<< /Type /StructElem /S /Figure /P 7 0 R /Pg 3 0 R /K [3 4] /Alt (a chart of sales) >>",
	})
	ed, err := pdfops.ExportRead(context.Background(), pdf, nil)
	if err != nil || len(ed.Pages) != 1 || ed.Pages[0].Formulas.VectorMaths != 1 {
		t.Fatalf("stimulus: one page drawing one formula as shapes, got %+v, %v", ed.Pages, err)
	}
	d, err := Read(context.Background(), pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Report.VectorFormulas != 1 {
		t.Errorf("Report.VectorFormulas = %d, want 1", d.Report.VectorFormulas)
	}
	var maths, placeholders int
	var alts []string
	for _, b := range d.Blocks {
		if b.Kind == docmodel.Figure && b.Image != nil && b.Image.Placeholder == "" {
			alts = append(alts, b.Image.Alt)
		}
		text := ""
		for _, sp := range b.Spans {
			text += sp.Text
		}
		for _, sp := range b.Spans {
			if sp.Math != nil {
				maths++
				if !strings.Contains(text, "We have") || !strings.Contains(text, "for every one") {
					t.Errorf("the formula stands in a block reading %q, want its sentence", text)
				}
			}
		}
		if b.Image != nil && b.Image.Placeholder != "" {
			placeholders++
		}
	}
	if len(alts) != 1 || alts[0] != "a chart of sales" {
		t.Errorf("the page's real picture has descriptions %q, want the author's \"a chart of sales\" (ADR-235 §6)", alts)
	}
	if maths != 1 || placeholders != 0 {
		t.Errorf("the page wrote %d formulas and %d placeholder pictures (source %s), want the formula in its sentence and no placeholder",
			maths, placeholders, d.Report.Source)
	}
}

// TestAPageReadFromTheProposalKeepsTheTreesPictureDescriptions — the P05 phase-close review: a tagged page that draws
// maths as shapes is read from the proposal, whose pictures carry no description, so the author's /Alt was lost. Each
// proposal picture takes the alt of the tree Figure over it, once; a Figure with no box (Prince's formulas) lends none.
func TestAPageReadFromTheProposalKeepsTheTreesPictureDescriptions(t *testing.T) {
	ep := pdfops.ExportPage{
		Figures: []pdfops.ExportFigure{{Rect: pdfops.MapRect{0.1, 0.1, 0.5, 0.4}}, {Rect: pdfops.MapRect{0.1, 0.6, 0.5, 0.9}}},
		Blocks:  []pdfops.ExportBlock{{Role: "Figure", Figure: 0}, {Role: "P"}, {Role: "Figure", Figure: 1}},
	}
	blocks := []docmodel.Block{{Kind: docmodel.Figure, Image: &docmodel.Image{}}, {Kind: docmodel.Paragraph}, {Kind: docmodel.Figure, Image: &docmodel.Image{}}}
	chart, formula, other := &docmodel.Image{Alt: "a bar chart"}, &docmodel.Image{Alt: "x plus y"}, &docmodel.Image{Alt: "a photo"}
	tree := []docmodel.Block{{Kind: docmodel.Figure, Image: formula}, {Kind: docmodel.Figure, Image: chart}, {Kind: docmodel.Figure, Image: other}}
	boxes := map[*docmodel.Image][4]float64{chart: {0.12, 0.12, 0.48, 0.38}, other: {0.15, 0.15, 0.3, 0.3}}
	withTreeAlts(blocks, ep, tree, boxes)
	if blocks[0].Image.Alt != "a bar chart" {
		t.Errorf("the picture under the chart's Figure: alt %q, want the chart's (it overlaps most)", blocks[0].Image.Alt)
	}
	if blocks[2].Image.Alt != "" {
		t.Errorf("a picture no Figure is over: alt %q, want none (a boxless formula Figure lends nothing)", blocks[2].Image.Alt)
	}
	// A Figure lends once: a second picture under the chart's Figure keeps none of it.
	twice := []docmodel.Block{{Kind: docmodel.Figure, Image: &docmodel.Image{}}, {Kind: docmodel.Figure, Image: &docmodel.Image{}}}
	under := pdfops.ExportPage{Figures: []pdfops.ExportFigure{ep.Figures[0], ep.Figures[0]}, Blocks: []pdfops.ExportBlock{{Role: "Figure", Figure: 0}, {Role: "Figure", Figure: 1}}}
	withTreeAlts(twice, under, []docmodel.Block{{Kind: docmodel.Figure, Image: chart}}, boxes)
	if twice[0].Image.Alt != "a bar chart" || twice[1].Image.Alt != "" {
		t.Errorf("two pictures under one Figure: alts %q and %q, want the chart's once", twice[0].Image.Alt, twice[1].Image.Alt)
	}
	kept := []docmodel.Block{{Kind: docmodel.Figure, Image: &docmodel.Image{Alt: "its own"}}}
	withTreeAlts(kept, pdfops.ExportPage{Figures: ep.Figures[:1], Blocks: ep.Blocks[:1]}, tree, boxes)
	if kept[0].Image.Alt != "its own" {
		t.Errorf("a picture with a description of its own: alt %q, want it kept", kept[0].Image.Alt)
	}
}
