// Package read is the ONE reader of the document model (PLAN-import-export D16, D17, D20, D30, ADR-192): it composes
// `pdfops.ExportRead` (the visible text, grouped, styled, with its links and pictures, and the tagger's roles) with the
// author's structure tree, page by page, and returns a `docmodel.Document` and a Report of what it left out.
//
// **The author's tree wins, one page at a time** (D17): a page takes the tree when the tree accounts for exactly the
// words a reader sees on it (a multiset, running headers and footers aside), and the proposal otherwise, named in
// `Report.FlaggedPages` as `tree-incomplete`. Equality both ways is the safe test: a word the tree holds that the page
// does not show (text beneath a box, a redaction's remains) sends the page to the proposal, which reads only what is seen.
package read

import (
	"context"
	"sort"
	"strings"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
)

// Options are what a caller supplies. Title is never read from a path.
type Options struct {
	Title string
	// Author is the caller's name for the document's author, "" for none (`exportdoc.Author`); never read from the PDF.
	Author string
	// Pictures says whether the caller's format carries a formula as a picture (D7's "pictures only when wanted"): true for
	// html, epub, docx and odt, false for md and txt, which write the text — there every formula is alt-only, cause
	// not-asked, and no process is started.
	Pictures bool
	// Shapes asks for each formula as shapes rather than a picture (ADR-263): html and epub, which write SVG.
	Shapes bool
	// Trees reads each formula's tree (`pdfops.ExportOptions.Formulas`, P03.S01) onto its `Math`. Nothing sets it until
	// a writer carries the tree (P04); the tree never changes a formula's outcome.
	Trees bool
}

// Read reads pdf into the model. ctx is observed between pages here and inside `pdfops.ExportRead`; a cancelled read
// returns the context's error (/pending 941 #1).
func Read(ctx context.Context, pdf []byte, opts Options) (docmodel.Document, error) {
	ed, err := pdfops.ExportReadWith(ctx, pdf, nil, pdfops.ExportOptions{Formulas: opts.Trees})
	if err != nil {
		return docmodel.Document{}, err
	}
	if err := ctx.Err(); err != nil {
		return docmodel.Document{}, err
	}
	tree, at, terr := pdfops.ReadStructureJoined(pdf)
	doc := docmodel.Document{Meta: docmodel.Meta{Title: opts.Title, Author: opts.Author, Lang: ed.Lang}}
	// The bookmarks, for a writer that cuts chapters from them (ADR-265). A document whose outline does not read is
	// written as one with none: the writer falls back to its headings.
	if items, err := pdfops.Outline(pdf); err == nil {
		for _, it := range items {
			doc.Meta.Outline = append(doc.Meta.Outline, docmodel.OutlineEntry{Title: it.Title, Page: it.Page, Level: it.Level})
		}
	}
	if doc.Meta.Lang == "" {
		doc.Meta.Lang = "und"
	}
	rep := &doc.Report
	rep.Placeholders, rep.DroppedLinks, rep.Layout = map[string]int{}, map[string]int{}, map[int]string{}
	rep.SkippedImages = map[string]int{}
	rep.Tagged = terr == nil && tree.Tagged
	rep.TreeUnread = terr != nil
	var byPage map[int][]docmodel.Block
	var boxes map[*docmodel.Image][4]float64
	var formulas map[*docmodel.Math]treeFormula
	if rep.Tagged {
		byPage, boxes, formulas = treeBlocksWithFormulas(tree, at)
	}
	usedTree, usedProposal := false, false
	// where is the side table that carries each formula's region past `spansOf` (the model stays geometry-free, D7):
	// filled as the page's blocks are built, read once the page's blocks are final, so a formula is cropped only when it
	// is written.
	where := map[*docmodel.Math]pdfops.FormulaRequest{}
	var maths []*docmodel.Math
	var reqs []pdfops.FormulaRequest
	var fromTree []bool
	if rep.Tagged {
		fromTree = treePagesOf(ed.Pages, byPage)
	}
	for pi, ep := range ed.Pages {
		if err := ctx.Err(); err != nil {
			return docmodel.Document{}, err
		}
		prop := proposalBlocksAt(ep, where)
		blocks := prop
		flag := func(cause string) {
			rep.FlaggedPages = append(rep.FlaggedPages, docmodel.FlaggedPage{Page: ep.Page, Cause: cause})
		}
		unreadFormulas := 0
		if rep.Tagged {
			tb := byPage[ep.Page]
			// A page that draws maths as shapes (ADR-234) is read from the proposal, which places each formula in its
			// sentence: the tree tags them as Figures with no box (Prince), so the tree's blocks would hold a placeholder
			// apart from the paragraph and the pictures the read counted would not be written. Flagged tree-incomplete:
			// the tree does not say where its formulas stand.
			if fromTree[pi] && ep.Formulas.VectorMaths == 0 {
				blocks, unreadFormulas = withFormulasAt(tb, ep, formulas, where)
				blocks = withStyles(blocks, prop)
				rep.RunningSetAside += countRunning(prop)
				blocks = withFigures(blocks, ep, boxes)
				usedTree = true
			} else if hasText(prop) || len(tb) > 0 {
				flag(docmodel.FlagTreeIncomplete)
				usedProposal = true
				withTreeAlts(blocks, ep, tb, boxes)
				blocks = withTreeTables(blocks, tb)
			}
		} else {
			usedProposal = true
		}
		blocks = scanned(blocks, ep, rep)
		if ep.Unsupported != "" {
			rep.Layout[ep.Page] = ep.Unsupported
			flag(docmodel.FlagLayout)
		}
		if ReadWithUnreadGlyphs(ep) || unreadFormulas > 0 {
			flag(docmodel.FlagUnread)
		}
		// A page taken from the tree as part of a run whose words agree only together (ADR-245) may hold no element
		// of its own — the one it continues is filed under the page it began on — and it is not a page nothing was read
		// from.
		carried := rep.Tagged && fromTree[pi] && hasText(prop) && !takesTree(byPage[ep.Page], prop)
		if len(blocks) == 0 && !carried {
			flag(docmodel.FlagEmpty)
		}
		CountPage(rep, ep)
		blocks = boundTables(blocks, rep)
		for i := range blocks {
			blocks[i].Page = ep.Page
			if blocks[i].Dir == "" {
				blocks[i].Dir = dirOf(blocks[i])
			}
			if im := blocks[i].Image; im != nil && im.Placeholder != "" {
				rep.Placeholders[im.Placeholder]++
			}
		}
		maths, reqs = formulasWritten(blocks, ep.Page, where, formulas, maths, reqs)
		doc.Blocks = append(doc.Blocks, blocks...)
	}
	for i := range reqs {
		reqs[i].Shape = opts.Shapes
	}
	crops, counts, err := Pictures(ctx, pdf, ed.Pages, reqs, opts.Pictures)
	if err != nil {
		return docmodel.Document{}, err
	}
	for i, m := range maths {
		applyCrop(m, crops[i])
	}
	rep.Formulas = counts
	switch {
	case usedTree && usedProposal:
		rep.Source = docmodel.SourceMixed
	case usedTree:
		rep.Source = docmodel.SourceTree
	default:
		rep.Source = docmodel.SourceProposal
	}
	doc.Meta.Dir = majorityDir(doc.Blocks)
	rep.BidiControls = docmodel.BidiControlsIn(doc)
	return doc, nil
}

// CountPage adds one page's own counts to the report: what the visibility rule left out, the lines left unstyled, a
// page that draws no glyph, the pictures skipped, the links dropped, and the page itself. It is the ONE page → Report
// helper (PLAN-pdf-maths D7's one-count pin): `Read` and the presentation's `exportdoc.Slides` both call it, and
// `TestEveryReportFieldIsCountedOrNamed` fails a Report field neither of them writes nor names.
func CountPage(rep *docmodel.Report, ep pdfops.ExportPage) {
	if rep.SkippedImages == nil {
		rep.SkippedImages = map[string]int{}
	}
	if rep.DroppedLinks == nil {
		rep.DroppedLinks = map[string]int{}
	}
	v := ep.Visibility
	rep.CoveredText += v.Covered
	rep.MaybeCovered += v.MaybeCovered
	rep.HiddenText += v.HiddenText
	rep.HiddenLayer += v.HiddenLayer
	rep.OffPage += v.OffPage
	rep.CoverUntested += v.CoverUntested
	rep.UnreadGlyphs += v.UnreadGlyphs
	rep.ReadGlyphs += v.ReadGlyphs
	rep.ArtifactText += v.ArtifactText
	rep.UnstyledLines += ep.UnstyledLines
	rep.OverCapFormulas += ep.Formulas.OverCap
	rep.UnmatchedRules += ep.Formulas.RuleBudget
	rep.VectorFormulas += ep.Formulas.VectorMaths
	rep.ShapePagesUnchecked += ep.Formulas.VectorBudget
	if ep.NoText {
		rep.NoTextPages++
	}
	for k, n := range ep.SkippedImages {
		rep.SkippedImages[k] += n
	}
	for k, n := range ep.DroppedLinks { // the reader's own count, which includes links on no span
		rep.DroppedLinks[k] += n
	}
	rep.Pages++
}

// proposalBlocks turns a page's proposed blocks into model blocks.
func proposalBlocks(ep pdfops.ExportPage) []docmodel.Block { return proposalBlocksAt(ep, nil) }

// proposalBlocksAt is proposalBlocks entering each formula's region in where (nil: nowhere).
func proposalBlocksAt(ep pdfops.ExportPage, where map[*docmodel.Math]pdfops.FormulaRequest) []docmodel.Block {
	spansOf := func(p pdfops.ExportParagraph) []docmodel.Span { return spansAt(p, ep.Page, where) }
	var out []docmodel.Block
	for _, b := range ep.Blocks {
		switch {
		case b.Role == "Table":
			t := ep.Tables[b.Table]
			blk := docmodel.Block{Kind: docmodel.Table}
			for _, row := range t.Rows {
				var r []docmodel.Cell
				for _, c := range row {
					cell := docmodel.Cell{ColSpan: 1, RowSpan: 1}
					for _, p := range c.Paragraphs {
						cell.Paragraphs = append(cell.Paragraphs, spansOf(p))
					}
					r = append(r, cell)
				}
				blk.Rows = append(blk.Rows, r)
			}
			if len(blk.Rows) > 1 {
				blk.HeaderRows = 1
				for i := range blk.Rows[0] {
					blk.Rows[0][i].Header = true
				}
			}
			out = append(out, blk)
		case b.Role == "Figure":
			out = append(out, docmodel.Block{Kind: docmodel.Figure, Image: imageOf(ep.Figures[b.Figure])})
		case strings.HasPrefix(b.Role, "H") && len(b.Role) == 2:
			out = append(out, docmodel.Block{Kind: docmodel.Heading, Level: int(b.Role[1] - '0'), Spans: spansOf(b.Paragraph), Running: b.Paragraph.Running})
		case b.Role == "Formula":
			out = append(out, docmodel.Block{Kind: docmodel.Formula, Spans: spansOf(b.Paragraph)})
		case b.Role == "LI":
			sp := spansOf(b.Paragraph)
			if len(sp) > 0 && b.Marker != "" {
				sp[0].Text = strings.TrimLeft(strings.TrimPrefix(sp[0].Text, b.Marker), " ")
			}
			out = append(out, docmodel.Block{Kind: docmodel.ListItem, Level: 1, Marker: b.Marker, List: b.List, Spans: sp})
		default:
			out = append(out, docmodel.Block{Kind: docmodel.Paragraph, Spans: spansOf(b.Paragraph), Running: b.Paragraph.Running})
		}
	}
	return out
}

// spansAt is a paragraph's spans in the model, each formula entering its page and region in where (nil: nowhere). A
// formula starts as the floor with cause not-asked; the crop door's answer (`applyCrop`) replaces that once the page's
// blocks are final.
func spansAt(p pdfops.ExportParagraph, page int, where map[*docmodel.Math]pdfops.FormulaRequest) []docmodel.Span {
	out := make([]docmodel.Span, 0, len(p.Spans))
	for _, s := range p.Spans {
		sp := docmodel.Span{Text: s.Text, Bold: s.Bold, Italic: s.Italic, Link: s.Link}
		if s.Math != nil {
			sp.Math = &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseNotAsked,
				Tree: s.Math.Tree, Parse: s.Math.Parse}
			if where != nil {
				where[sp.Math] = requestOf(page, s.Math)
			}
		}
		out = append(out, sp)
	}
	return out
}

// requestOf is a carve-out region as a crop request.
func requestOf(page int, m *pdfops.ExportMath) pdfops.FormulaRequest {
	return pdfops.FormulaRequest{Page: page, Rect: m.Rect, Baseline: m.Baseline, Display: m.Display, Size: m.Size}
}

// formulasWritten appends to maths and reqs each formula the page's final blocks write, in reading order and once: its
// carve-out region where it has one. A tree formula no region was given to is asked for as `NoRegion` and the door
// answers it alt-only, cause `no-region`: its element's Place is the column-wide box of its lines, and a crop of it
// would set the prose around the formula again inside the picture (ADR-230 §5).
func formulasWritten(blocks []docmodel.Block, page int, where map[*docmodel.Math]pdfops.FormulaRequest, places map[*docmodel.Math]treeFormula,
	maths []*docmodel.Math, reqs []pdfops.FormulaRequest) ([]*docmodel.Math, []pdfops.FormulaRequest) {
	seen := map[*docmodel.Math]bool{}
	add := func(sp []docmodel.Span, display bool) {
		for _, s := range sp {
			m := s.Math
			if m == nil || seen[m] {
				continue
			}
			seen[m] = true
			rq, ok := where[m]
			if !ok {
				if _, isTree := places[m]; !isTree {
					continue
				}
				rq = pdfops.FormulaRequest{Page: page, Display: display, NoRegion: true}
			}
			maths, reqs = append(maths, m), append(reqs, rq)
		}
	}
	for _, b := range blocks {
		add(b.Spans, b.Kind == docmodel.Formula)
		for _, row := range b.Rows {
			for _, c := range row {
				for _, p := range c.Paragraphs {
					add(p, false)
				}
			}
		}
	}
	return maths, reqs
}

// Pictures is the ONE caller of the crop door (`pdfops.CropFormulas`) and the one summing helper of its outcomes (D6's
// one-writer pin): `Read` and the presentation (`slidesOf`) both call it. want false (md, txt) starts no process and
// answers every formula alt-only, cause not-asked. The error is the context's or Nib's shutdown, nothing else.
func Pictures(ctx context.Context, pdf []byte, pages []pdfops.ExportPage, reqs []pdfops.FormulaRequest, want bool) ([]pdfops.FormulaCrop, docmodel.FormulaOutcomes, error) {
	var n docmodel.FormulaOutcomes
	var crops []pdfops.FormulaCrop
	if want {
		var err error
		if crops, err = pdfops.CropFormulas(ctx, pdf, pages, reqs); err != nil {
			return nil, n, err
		}
	} else {
		crops = make([]pdfops.FormulaCrop, len(reqs))
		for i := range crops {
			crops[i] = pdfops.FormulaCrop{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseNotAsked}
		}
	}
	for _, c := range crops {
		n.Count(c.Outcome, c.Cause)
	}
	return crops, n, nil
}

// applyCrop gives a formula the door's answer.
func applyCrop(m *docmodel.Math, c pdfops.FormulaCrop) {
	m.Outcome, m.Cause = c.Outcome, c.Cause
	m.Picture, m.Shape, m.DepthPt, m.EmPt = nil, c.Shape, 0, 0
	if c.Outcome == docmodel.MathOutcomePicture {
		if c.Shape == nil {
			m.Picture = &docmodel.Image{Data: c.Data, Ext: "png", Width: c.Width, Height: c.Height, WidthPt: c.WidthPt, HeightPt: c.HeightPt}
		}
		m.DepthPt, m.EmPt = c.DepthPt, c.EmPt
	}
}

// ScanFigure is the one answer to "is this page a scan, and which picture is it" (D20), for the flowing read and the
// presentation (`exportdoc.Slides`) alike: the index of the largest figure covering at least half of a page that draws no
// glyph, or -1. The flowing read also requires that no tree text was given the page (`scanned`).
func ScanFigure(ep pdfops.ExportPage) int {
	if !ep.NoText {
		return -1
	}
	big := -1
	best := 0.5
	for i, f := range ep.Figures {
		if a := (f.Rect[2] - f.Rect[0]) * (f.Rect[3] - f.Rect[1]); a >= best {
			big, best = i, a
		}
	}
	return big
}

func imageOf(f pdfops.ExportFigure) *docmodel.Image {
	return &docmodel.Image{Data: f.Data, Ext: f.Ext, Width: f.Width, Height: f.Height, Placeholder: f.Placeholder}
}

// scanned gives a page that draws no text and one picture over most of it that picture as its content (D20).
//
// **"Draws no text" is the page's own fact (`ExportPage.NoText`, no glyph in any stream: `readPageExportLayout` sets it from
// the walk and not from the grouping), not "none survived the visibility rules"**: a page whose text sits under a later opaque picture, or off the page, draws text, and calling it
// a scan would name it "Scanned page N" and send it to the reader as a picture (/pending 941 #12).
func scanned(blocks []docmodel.Block, ep pdfops.ExportPage, rep *docmodel.Report) []docmodel.Block {
	if hasText(blocks) {
		return blocks
	}
	big := ScanFigure(ep)
	if big < 0 {
		return blocks
	}
	im := imageOf(ep.Figures[big])
	im.Alt = "Scanned page " + itoa(ep.Page)
	rep.ScannedPages = append(rep.ScannedPages, ep.Page)
	out := []docmodel.Block{{Kind: docmodel.Figure, Image: im}}
	for _, b := range blocks {
		if b.Kind == docmodel.Figure && b.Image != nil && b.Image.Placeholder == imageOf(ep.Figures[big]).Placeholder && sameImage(b.Image, ep.Figures[big]) {
			continue
		}
		out = append(out, b)
	}
	return out
}

func sameImage(im *docmodel.Image, f pdfops.ExportFigure) bool {
	return im.Width == f.Width && im.Height == f.Height && len(im.Data) == len(f.Data)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func hasText(blocks []docmodel.Block) bool {
	for _, b := range blocks {
		if b.Kind != docmodel.Figure {
			return true
		}
	}
	return false
}

func countRunning(blocks []docmodel.Block) int {
	n := 0
	for _, b := range blocks {
		if b.Running {
			n++
		}
	}
	return n
}

// words is a block's words, by kind, for the multiset comparison; running furniture is not compared. It is every word
// the model writes, formulas' included: the fidelity instrument counts what is written through it.
func words(blocks []docmodel.Block, into map[string]int) {
	wordsOf(blocks, into, plain)
}

// proseWords is words with the formulas left out — a Formula block whole, and a Math span inside its paragraph — the
// words `sameWords` compares (PLAN-pdf-maths D7's tagged pin, grill T06). The two sides cannot agree on a formula's
// words: the proposal says one in its linear text (`b^2`, `(a)/(b)`) and the tree in its glyphs or its /Alt, so a
// tagged maths page kept them in and never took its tree.
func proseWords(blocks []docmodel.Block, into map[string]int) {
	wordsOf(blocks, into, proseOf) // a Formula block's one span is a Math span, so it gives no word
}

func wordsOf(blocks []docmodel.Block, into map[string]int, text func([]docmodel.Span) string) {
	for _, b := range blocks {
		if b.Running {
			continue
		}
		var parts []string
		if b.Marker != "" {
			parts = append(parts, b.Marker)
		}
		parts = append(parts, text(b.Spans))
		for _, r := range b.Rows {
			for _, c := range r {
				for _, p := range c.Paragraphs {
					parts = append(parts, text(p))
				}
			}
		}
		for _, w := range strings.Fields(strings.Join(parts, " ")) {
			into[w]++
		}
	}
}

func plain(sp []docmodel.Span) string {
	var s string
	for _, x := range sp {
		s += x.Text
	}
	return s
}

// proseOf is a paragraph's text with each formula a space, so the words either side of one never join.
func proseOf(sp []docmodel.Span) string {
	var s string
	for _, x := range sp {
		if x.Math != nil {
			s += " "
			continue
		}
		s += x.Text
	}
	return s
}

// treeWindowPages is the most consecutive pages whose tree and proposal words are compared as one union (ADR-245).
const treeWindowPages = 8

// treePagesOf says which pages read from the tree (ADR-245, /pending 1021): a page whose own words agree (`takesTree`),
// and every page of a run of at most treeWindowPages consecutive pages whose words agree as a union. The tree files an
// element under the page it begins on (`tree.go`, `e.Page`) and the proposal parts it at the page break, so a paragraph
// or table crossing a break left BOTH pages disagreeing alone — 516 of Psychology 2e's 755 pages, and 31 of its 40
// tables. A run starts at each page not yet taken; the first window that agrees takes all its pages.
func treePagesOf(pages []pdfops.ExportPage, byPage map[int][]docmodel.Block) []bool {
	tree, prop := make([][]docmodel.Block, len(pages)), make([][]docmodel.Block, len(pages))
	for i, ep := range pages {
		tree[i], prop[i] = byPage[ep.Page], proposalBlocks(ep)
	}
	return treePages(tree, prop)
}

// treePages is treePagesOf's rule over the pages' tree and proposal blocks, in page order.
func treePages(tree, prop [][]docmodel.Block) []bool {
	n := len(tree)
	ok := make([]bool, n)
	for i := range n {
		ok[i] = takesTree(tree[i], prop[i])
	}
	for i := 0; i < n; i++ {
		if ok[i] {
			continue
		}
		tb := append([]docmodel.Block(nil), tree[i]...)
		pb := append([]docmodel.Block(nil), prop[i]...)
		for j := i + 1; j < n && j < i+treeWindowPages; j++ {
			tb = append(tb, tree[j]...)
			pb = append(pb, prop[j]...)
			if takesTree(tb, pb) {
				for k := i; k <= j; k++ {
					ok[k] = true
				}
				break
			}
		}
	}
	return ok
}

// takesTree says a page takes its tree's blocks tb over the proposal's prop (D17): the tree accounts for exactly the
// words the page shows, and holds some where the page shows any. Read's one test, and the fidelity instrument's (R8).
func takesTree(tb, prop []docmodel.Block) bool {
	return sameWords(tb, prop) && (len(tb) > 0 || len(prop) == 0)
}

func sameWords(a, b []docmodel.Block) bool {
	ma, mb := map[string]int{}, map[string]int{}
	proseWords(a, ma)
	proseWords(b, mb)
	if len(ma) != len(mb) {
		return false
	}
	for w, n := range ma {
		if mb[w] != n {
			return false
		}
	}
	return true
}

// withStyles gives each tree paragraph the spans of the proposal's paragraph with the same words, when there is one:
// the tree holds text and the page holds the style, and identical text is the join.
func withStyles(tree, prop []docmodel.Block) []docmodel.Block {
	pool := map[string][][]docmodel.Span{}
	add := func(sp []docmodel.Span) {
		k := strings.Join(strings.Fields(plain(sp)), " ")
		pool[k] = append(pool[k], sp)
	}
	for _, b := range prop {
		if b.Kind == docmodel.Table {
			for _, r := range b.Rows {
				for _, c := range r {
					for _, p := range c.Paragraphs {
						add(p)
					}
				}
			}
		} else if b.Kind != docmodel.Figure {
			add(b.Spans)
		}
	}
	take := func(sp []docmodel.Span) []docmodel.Span {
		k := strings.Join(strings.Fields(plain(sp)), " ")
		if q := pool[k]; len(q) > 0 {
			pool[k] = q[1:]
			return q[0]
		}
		return sp
	}
	out := make([]docmodel.Block, len(tree))
	copy(out, tree)
	for i := range out {
		b := &out[i]
		if b.Kind == docmodel.Table {
			rows := make([][]docmodel.Cell, len(b.Rows))
			for r := range b.Rows {
				rows[r] = append([]docmodel.Cell(nil), b.Rows[r]...)
				for c := range rows[r] {
					ps := make([][]docmodel.Span, len(rows[r][c].Paragraphs))
					for p, sp := range rows[r][c].Paragraphs {
						ps[p] = take(sp)
					}
					rows[r][c].Paragraphs = ps
				}
			}
			b.Rows = rows
		} else if b.Kind != docmodel.Figure {
			b.Spans = take(b.Spans)
		}
	}
	return out
}

// withFormulas gives each tree formula its text (PLAN-pdf-maths D7's tagged pin, grill pin A3): its /Alt; else the
// linear text of the page's formula region under its Place; else the fixed words, counted in the answer so the page is
// flagged unread as a page of unreadable regions is (R4). Never /ActualText — TeX Live's tagging writes the LaTeX source
// there ("LaTeX formula starts …") — and never the element's glyphs, which flatten scripts and fractions into a line. The
// outcome and cause are the proposal's own (alt-only, not-asked), so a formula is counted alike whichever structure the
// page took.
//
// **Regions are given out over the whole page by descending overlap**, each region and each formula once (R4): taken
// formula by formula, a line-broken formula's Place — the union of its lines, wide as the column — took a neighbour's
// region before the neighbour was asked. A formula with an /Alt takes part, so it holds the region it stands over
// although it says its /Alt: an /Alt over drawn glyphs is the author's statement, as a Figure's is (ADR-229). A formula
// that draws no glyphs is kept only where a region stands under it, and is otherwise left out, never invented (R5).
func withFormulas(blocks []docmodel.Block, ep pdfops.ExportPage, places map[*docmodel.Math]treeFormula) ([]docmodel.Block, int) {
	return withFormulasAt(blocks, ep, places, nil)
}

// withFormulasAt is withFormulas entering, for each formula given a region, that region in where (nil: nowhere): the
// formula is cropped from the region the page draws, not from its element's Place.
func withFormulasAt(blocks []docmodel.Block, ep pdfops.ExportPage, places map[*docmodel.Math]treeFormula, where map[*docmodel.Math]pdfops.FormulaRequest) ([]docmodel.Block, int) {
	type region struct {
		rect [4]float64
		text string
		m    *pdfops.ExportMath
	}
	var regions []region
	addFrom := func(p pdfops.ExportParagraph) {
		for _, sp := range p.Spans {
			if sp.Math != nil {
				regions = append(regions, region{[4]float64(sp.Math.Rect), sp.Text, sp.Math})
			}
		}
	}
	for _, b := range ep.Blocks {
		switch {
		case b.Role == "Table" && b.Table >= 0 && b.Table < len(ep.Tables):
			for _, row := range ep.Tables[b.Table].Rows {
				for _, c := range row {
					for _, p := range c.Paragraphs {
						addFrom(p)
					}
				}
			}
		case b.Role != "Figure":
			addFrom(b.Paragraph)
		}
	}
	// A copy of the blocks down to their spans, and the formula spans in it in reading order.
	var spans []*docmodel.Span
	copySpans := func(sp []docmodel.Span) []docmodel.Span {
		out := append([]docmodel.Span(nil), sp...)
		for i := range out {
			if _, ok := places[out[i].Math]; ok && out[i].Math != nil {
				spans = append(spans, &out[i])
			}
		}
		return out
	}
	out := make([]docmodel.Block, len(blocks))
	copy(out, blocks)
	for i := range out {
		out[i].Spans = copySpans(out[i].Spans)
		if len(out[i].Rows) > 0 {
			rows := make([][]docmodel.Cell, len(out[i].Rows))
			for r := range out[i].Rows {
				rows[r] = append([]docmodel.Cell(nil), out[i].Rows[r]...)
				for c := range rows[r] {
					ps := make([][]docmodel.Span, len(rows[r][c].Paragraphs))
					for k, p := range rows[r][c].Paragraphs {
						ps[k] = copySpans(p)
					}
					rows[r][c].Paragraphs = ps
				}
			}
			out[i].Rows = rows
		}
	}
	type pair struct {
		f, r int
		o    float64
	}
	var pairs []pair
	for f, sp := range spans {
		for r, rg := range regions {
			if o := overlap(places[sp.Math].place, rg.rect); o > 0 {
				pairs = append(pairs, pair{f, r, o})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].o > pairs[b].o }) // a tie: the earlier formula, then region
	given, taken := make([]int, len(spans)), make([]bool, len(regions))
	for f := range given {
		given[f] = -1
	}
	for _, p := range pairs {
		if given[p.f] < 0 && !taken[p.r] {
			given[p.f], taken[p.r] = p.r, true
		}
	}
	unread := 0
	left := map[*docmodel.Math]bool{}
	for f, sp := range spans {
		tf := places[sp.Math]
		switch {
		case tf.glyphless && given[f] < 0:
			left[sp.Math] = true
		case tf.alt != "":
			sp.Text = tf.alt
		case given[f] >= 0:
			sp.Text = regions[given[f]].text
		default:
			sp.Text = pdfops.FormulaUnreadable
			unread++
		}
		if given[f] >= 0 && !left[sp.Math] {
			sp.Math.Tree, sp.Math.Parse = regions[given[f]].m.Tree, regions[given[f]].m.Parse
			if where != nil {
				where[sp.Math] = requestOf(ep.Page, regions[given[f]].m)
			}
		}
	}
	if len(left) == 0 {
		return out, unread
	}
	kept := out[:0]
	for _, b := range out {
		sp := b.Spans[:0:0]
		for _, s := range b.Spans {
			if !left[s.Math] || s.Math == nil {
				sp = append(sp, s)
			}
		}
		if b.Kind == docmodel.Formula && len(sp) == 0 {
			continue
		}
		b.Spans = sp
		kept = append(kept, b)
	}
	return kept, unread
}

// withTreeAlts gives each picture of a page read from the proposal the /Alt of the tree's Figure that overlaps it most,
// where the picture has none: a tagged page that falls back to the proposal (tree-incomplete, or drawing maths as shapes,
// ADR-234) keeps the author's descriptions of its pictures (P05 phase-close review). A tree Figure lends its alt once.
func withTreeAlts(blocks []docmodel.Block, ep pdfops.ExportPage, tree []docmodel.Block, boxes map[*docmodel.Image][4]float64) {
	var figs []int // ep.Figures' index of each proposal picture, in the order proposalBlocksAt wrote them
	for _, b := range ep.Blocks {
		if b.Role == "Figure" && b.Figure >= 0 && b.Figure < len(ep.Figures) {
			figs = append(figs, b.Figure)
		}
	}
	lent := map[*docmodel.Image]bool{}
	k := 0
	for i := range blocks {
		b := &blocks[i]
		if b.Kind != docmodel.Figure || b.Image == nil {
			continue
		}
		if k >= len(figs) {
			return
		}
		rect := [4]float64(ep.Figures[figs[k]].Rect)
		k++
		if b.Image.Alt != "" {
			continue
		}
		var best *docmodel.Image
		most := 0.0
		for _, t := range tree {
			if t.Kind != docmodel.Figure || t.Image == nil || t.Image.Alt == "" || lent[t.Image] {
				continue
			}
			if o := overlap(boxes[t.Image], rect); o > most {
				best, most = t.Image, o
			}
		}
		if best != nil {
			lent[best] = true
			b.Image.Alt = best.Alt
		}
	}
}

// withTreeTables puts each Table of a page's tree in place of the run of the proposal's paragraphs that holds exactly
// its words, on a page read from the proposal (ADR-267): a tagged page whose words disagree with its tree as a whole
// still has tables the author tagged, and the proposal, which finds a table only where rules draw a grid (ADR-121), wrote
// their rows as paragraphs. A run is consecutive paragraphs, every word of which the table holds, ending where the
// table's words are all met; the cells take the run's spans where their text is the same (`withStyles`). A run holding
// a formula the cells do not take back is left as it is, so no formula is lost to a table.
func withTreeTables(blocks, tree []docmodel.Block) []docmodel.Block {
	para := func(b docmodel.Block) bool {
		return !b.Running && b.Kind != docmodel.Figure && b.Kind != docmodel.Table
	}
	for _, t := range tree {
		if t.Kind != docmodel.Table {
			continue
		}
		want, total := map[string]int{}, 0
		proseWords([]docmodel.Block{t}, want)
		for _, n := range want {
			total += n
		}
		if total == 0 {
			continue
		}
	search:
		for i := range blocks {
			have, n := map[string]int{}, 0
			for j := i; j < len(blocks) && para(blocks[j]); j++ {
				bw := map[string]int{}
				proseWords(blocks[j:j+1], bw)
				for w, c := range bw {
					if have[w]+c > want[w] {
						continue search
					}
				}
				for w, c := range bw {
					have[w] += c
					n += c
				}
				if n < total || j == i && n == 0 {
					continue
				}
				table := withStyles([]docmodel.Block{t}, blocks[i:j+1])[0]
				if mathSpans([]docmodel.Block{table}) < mathSpans(blocks[i:j+1]) {
					continue search
				}
				blocks = append(append(append([]docmodel.Block(nil), blocks[:i]...), table), blocks[j+1:]...)
				break search
			}
		}
	}
	return blocks
}

// mathSpans is how many formulas the blocks hold, in their paragraphs and their cells.
func mathSpans(bs []docmodel.Block) (n int) {
	count := func(sp []docmodel.Span) {
		for _, s := range sp {
			if s.Math != nil {
				n++
			}
		}
	}
	for _, b := range bs {
		count(b.Spans)
		for _, r := range b.Rows {
			for _, c := range r {
				for _, p := range c.Paragraphs {
					count(p)
				}
			}
		}
	}
	return n
}

// withFigures joins the tree's pictures to the page's pictures by the largest overlap of their boxes (a tree picture
// with no box takes the first page picture still unused), and then adds the page's own pictures the tree never named:
// a tagged page that leaves an image out of its tree still draws it (/pending 941 #11). Each is placed after as many of
// the blocks that are not pictures as the page drew before it.
func withFigures(blocks []docmodel.Block, ep pdfops.ExportPage, boxes map[*docmodel.Image][4]float64) []docmodel.Block {
	used := map[int]bool{}
	for i := range blocks {
		b := &blocks[i]
		if b.Kind != docmodel.Figure || b.Image == nil {
			continue
		}
		best, bi := 0.0, -1
		box := boxes[b.Image]
		for j, f := range ep.Figures {
			if used[j] {
				continue
			}
			if o := overlap(box, [4]float64(f.Rect)); o > best {
				best, bi = o, j
			}
		}
		if bi < 0 && (box[2] <= box[0] || box[3] <= box[1]) {
			for j := range ep.Figures {
				if !used[j] {
					bi = j
					break
				}
			}
		}
		alt := b.Image.Alt
		if bi >= 0 {
			used[bi] = true
			*b.Image = *imageOf(ep.Figures[bi])
		} else {
			b.Image.Placeholder = pdfops.PlaceholderNotRead
		}
		b.Image.Alt = alt
	}
	for j, f := range ep.Figures {
		if used[j] {
			continue
		}
		at, seen := len(blocks), 0
		for i, b := range blocks {
			if seen >= f.Before {
				at = i
				break
			}
			if b.Kind != docmodel.Figure {
				seen++
			}
		}
		blocks = append(blocks, docmodel.Block{})
		copy(blocks[at+1:], blocks[at:])
		blocks[at] = docmodel.Block{Kind: docmodel.Figure, Image: imageOf(f)}
	}
	return blocks
}

func overlap(a, b [4]float64) float64 {
	w := minf(a[2], b[2]) - maxf(a[0], b[0])
	h := minf(a[3], b[3]) - maxf(a[1], b[1])
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// letterCounts is how many right-to-left letters and how many other letters the block's text and cells hold.
func letterCounts(b docmodel.Block) (rtl, ltr int) {
	add := func(str string) {
		r, l := docmodel.Letters(str)
		rtl, ltr = rtl+r, ltr+l
	}
	add(b.Text())
	for _, row := range b.Rows {
		for _, c := range row {
			for _, p := range c.Paragraphs {
				add(plain(p))
			}
		}
	}
	return rtl, ltr
}

// dirOf is "rtl" when right-to-left letters outnumber the rest in the block's text.
func dirOf(b docmodel.Block) string {
	if rtl, ltr := letterCounts(b); rtl > ltr {
		return "rtl"
	}
	return "ltr"
}

func hasLetters(b docmodel.Block) bool {
	rtl, ltr := letterCounts(b)
	return rtl+ltr > 0
}

func majorityDir(blocks []docmodel.Block) string {
	n := map[string]int{}
	for _, b := range blocks {
		if !hasLetters(b) {
			continue // a picture, or digits alone, has no direction to vote with (/pending 941 #13)
		}
		n[b.Dir]++
	}
	if n["rtl"] > n["ltr"] {
		return "rtl"
	}
	return "ltr"
}

// boundTables is the ONE place a table meets docmodel's bounds, for the tree's tables and the proposal's alike.
func boundTables(blocks []docmodel.Block, rep *docmodel.Report) []docmodel.Block {
	var out []docmodel.Block
	for _, b := range blocks {
		if b.Kind != docmodel.Table {
			out = append(out, b)
			continue
		}
		bs, asText := docmodel.BoundTable(b)
		if asText {
			rep.TablesAsText++
		}
		out = append(out, bs...)
	}
	return out
}

// ReadWithUnreadGlyphs says a page left glyphs it could not read as text: those the visibility count holds, or those a
// formula region took that are not readable (PLAN-pdf-maths L3). The carve-out takes a region's glyphs out of
// UnreadGlyphs because the region says them in words (mathregion.go), so without its own count here a page of
// unreadable formulas would no longer be flagged. It is the one answer for the flowing read and the presentation
// (`exportdoc.Slides`); the cap and rule counts reach the report through `CountPage`.
func ReadWithUnreadGlyphs(ep pdfops.ExportPage) bool {
	return ep.Visibility.UnreadGlyphs > 0 || ep.Formulas.Unreadable > 0
}
