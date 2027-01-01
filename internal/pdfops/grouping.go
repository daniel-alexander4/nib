package pdfops

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Lines and paragraphs — `PLAN-accessibility.md` P08.S03, which is `PLAN-text-reflow.md` P04.
//
// **The rule exists here and nowhere else** (reflow D10, ADR-009): the autotagger and reflow both need
// to know where a paragraph begins, and two implementations would be two different answers in one
// product. Consumers call `readPageLayout`; a guard asserts nothing outside this file and `textrun.go`
// touches runs. `groupWords` (`tagocr.go`) is not a second opinion — it takes tesseract's own grouping
// and infers nothing.
//
// # What was measured before the rule was written
//
// On the generated corpus (P08.S03's step zero):
//
//   - **Runs on one baseline abut exactly.** nib's Markdown draws a styled line as several runs and each
//     starts where the previous ends (176.17 → 176.17), so adjacency joins a line.
//   - **Two columns share baselines.** LibreOffice's two-column section puts both columns' lines on
//     identical y values, 36pt apart horizontally — a rule joining by baseline alone fuses them. So a
//     gap wider than 1.5 em splits a baseline into segments; the Markdown bullet sits 1.3 em from its
//     text and stays joined.
//   - **Paragraph spacing is not reliable.** mdpdf adds 6pt after a paragraph (step 20.85 against
//     14.85); LibreOffice's default paragraph adds nothing (13.8 against 13.8). Vertical gap is one
//     signal among four, not the rule.
//   - **A short line is not a paragraph end by itself.** Ragged-right text leaves 24.6pt at the end of a
//     line mid-paragraph because the next word did not fit. The break signal is that the next line's
//     first word WOULD have fit.

// textLine is runs sharing a baseline and adjacent enough to be one line, left to right.
type textLine struct {
	runs   []textRun
	x0, x1 float64
	y      float64
	size   float64 // the largest run size on the line
	text   string
	// starts is where, in text, each of runs begins (a byte offset): how an export cuts the line into styled spans.
	starts []int
}

// textParagraph is consecutive lines in one column that the rule does not break.
type textParagraph struct {
	lines  []textLine
	column int
	// running is a running header or footer set apart from the page's one body column (`runningLinesOf`): in a cluster of
	// its own, so no body geometry reads it, and not counted in `pageLayout.columns`.
	running bool
}

func (p textParagraph) text() string {
	parts := make([]string, len(p.lines))
	for i, l := range p.lines {
		parts[i] = l.text
	}
	return strings.Join(parts, " ")
}

// pageLayout is a page grouped into paragraphs in reading order.
type pageLayout struct {
	paragraphs []textParagraph
	// columns counts the body's columns; a running header or footer keeps a cluster (`textParagraph.column`) of its own
	// and is not counted (`runningLinesOf`).
	columns int
	// unsupported says why the page's layout is outside what this rule can read, or is empty. It is
	// set, not guessed around: exit criterion 3 lets a layout be handled OR reported, never silently
	// mis-ordered.
	unsupported string
	noText      bool
	// loose are the runs no line holds (`joinsALine`) and marks the page's non-text marks — kept only by reflow's reader
	// (`readPageGlyphLayout`), which must know what else is drawn where text will move (P07.S01).
	loose []textRun
	marks []pageMark
	// box is the page's visible box — kept only by reflow's reader, so a paragraph can be read as centred on the page
	// (P08.S04).
	box [4]float64
	// sequences are the page's marked-content sequences that carry an MCID (`pageRuns.sequences`) — kept only by reflow's
	// reader, so a carry can take a paragraph's structure to another page with it (P07.S07).
	sequences []markedSeq
	// tables are the page's ruled tables, top to bottom — set only by the proposer's reader
	// (`readPageTableLayout`, ADR-121). Their text is in no paragraph.
	tables []ruledTable
	// figures are the images the page draws that a Figure is proposed for, in the order they are drawn — set only
	// by the proposer's reader (`readPageTableLayout`, ADR-122).
	figures []pageFigure
	// annots are the boxes of the page's annotations, a popup's excepted (`pageAnchors` without what only moving text asks
	// about) — kept only by reflow's reader, so a re-set line's measure stops short of a field or a note beside it as it
	// stops short of text and drawings (`paragraphMeasures`, P07 phase-close review).
	annots [][4]float64
	// formulas are the page's formulas and formulaCounts what the carve-out counted — set only by the export reader
	// (`readPageExportLayout`, mathregion.go).
	formulas      []carvedFormula
	formulaCounts ExportFormulas
}

// readPageLayout is the door consumers call: a page's runs, grouped.
// shared is a loop's one budget for the pages it reads, as `readPageRuns` takes it.
func readPageLayout(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageLayout, error) {
	pr, err := readPageRuns(ctx, pg, shared...)
	if err != nil {
		return pageLayout{}, err
	}
	if pr.noText {
		return pageLayout{noText: true}, nil
	}
	return groupRuns(pr.runs), nil
}

// ruledTable is a regular ruled grid and the text in each of its cells (ADR-121).
type ruledTable struct {
	grid ruledGrid
	// cells holds each cell's lines, top to bottom, by row then column. An empty cell has none.
	cells [][][]textLine
	// before is how many of the page's paragraphs come before the table in reading order.
	before int
}

// Why a ruled grid on the page was not read as a table. Each is reported on the page (ADR-121).
const (
	mergedCellsNote  = "a ruled table with merged cells was not read as a table, and its text is proposed as paragraphs"
	nestedTablesNote = "ruled tables that overlap one another were not read as tables, and their text is proposed as paragraphs"
	turnedTableNote  = "a ruled table holding rotated text was not read as a table"
)

// readPageTableLayout is readPageLayout with the page's ruled tables set apart from its paragraphs — the
// proposer's reader (ADR-121). The rules are the page map's reading of what the page draws (`readPageShapes`,
// ADR-088): this door asks the map's reader and sets nothing on a walk of its own.
func readPageTableLayout(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageLayout, error) {
	pr, err := readPageShapes(ctx, pg, shared...)
	if err != nil {
		return pageLayout{}, err
	}
	if pr.noText {
		return pageLayout{noText: true}, nil
	}
	l := groupRunsAndTables(pr.runs, pr.shapes)
	placeFigures(&l, pr.images)
	return l, nil
}

// readPageExportLayout is readPageTableLayout that also hands back every image the page draws, as the export model
// reads them (exportpage.go): the same grouping door, with no Figure rule applied.
func readPageExportLayout(ctx *model.Context, pg pdfread.Page, opts ExportOptions, shared ...*formWalkBudget) (pageLayout, []drawnImage, ExportVisibility, error) {
	pr, err := readPageExportShapes(ctx, pg, shared...)
	if err != nil {
		return pageLayout{}, nil, ExportVisibility{}, err
	}
	// What a reader would not see is not read (exportvis.go, D30): the layout is grouped from the visible runs only.
	vis := visibleRuns(&pr, visibleBoxOf(pg))
	if pr.noText {
		return pageLayout{noText: true}, pr.images, vis, nil
	}
	// The maths carve-out (mathregion.go, PLAN-pdf-maths D5): each formula becomes one run before the lines are made, so
	// its scripts, limits and fraction parts never stand as lines of their own. The export reader's alone: the proposer
	// (`readPageTableLayout`) and reflow read the runs as drawn.
	runs, shapes, mc := carveMathsWith(pr.runs, pr.shapes, opts.Formulas)
	vis.UnreadGlyphs -= mc.unread
	// Maths drawn as shapes inside a line of text (D11): a picture in its sentence, from the paths the carve-out's rules
	// did not take.
	// Not on a page the carve-out capped: the regions past the cap are text again and their rules unconsumed, so the
	// stage would read a capped formula's drawn parts as a second formula (P05 phase-close review). Counted as unchecked.
	var vector []textRun
	// Nor on a page that paints more paths than one page's walk keeps (`maxPagePaths`): pr.paths is empty there.
	spent := mc.counts.OverCap > 0 || pr.pathsOver
	if !spent {
		vector, spent = vectorMathsRuns(pr.paths, mc.consumedPaths, mc.formulas, runs, visibleBoxOf(pg))
	}
	runs = append(runs, vector...)
	mc.counts.VectorMaths += len(vector)
	if spent {
		mc.counts.VectorBudget++
	}
	// Tables ruled across and not down (opentable.go, ADR-268), for the export alone. Not on a page whose paths were not
	// kept: a plot could not be told from a table.
	var open []ruledGrid
	if !pr.pathsOver {
		open, runs = openGrids(runs, shapes, pr.paths, mc.consumedPaths, pr.images)
	}
	l := groupRunsAndTables(runs, shapes, open...)
	l.formulas, l.formulaCounts = mc.formulas, mc.counts
	// `groupRuns` says noText when no LINE survives, which is also so for a page whose only text is an artifact, white
	// space, covered or off the page. The export's NoText is "no glyph in any stream" (pr.noText, settled above), and a page
	// that draws text is not a scan (/pending 952; /pending 941 #12 guarded this only with a hand-built page).
	l.noText = false
	return l, pr.images, vis, nil
}

// pageFigure is an image the page draws that a Figure is proposed for (ADR-122).
type pageFigure struct {
	// box is the image as drawn, in user space; span its own operator in the page's content.
	box  [4]float64
	span opSpan
	// before is how many of the page's paragraphs come before the figure in reading order.
	before int
}

// figureMinSide is the least an image measures, either way as drawn, to be proposed as a Figure. Under it the
// image is a bullet, a rule's end or an ornament, and it stays the artifact every uncovered drawing is.
const figureMinSide = 8.0

// Why an image the page draws is not proposed as a Figure (ADR-122). Only the last is said on the page: the
// others are what the commit already does with a drawing nothing covers, or what it cannot do at all.
const (
	figureInForm   = "drawn inside a form XObject"
	figureArtifact = "already inside an artifact"
	figureMarked   = "already inside marked content with an id"
	figureSmall    = "smaller than a figure"
	figureTurned   = "a picture drawn turned or slanted was not proposed as a figure, because the box it fills cannot be read from the page"
)

// figureRefusal is why no Figure is proposed for im, or "" when one is.
//
// **An image inside a form XObject is not proposed**: its operator is in the form's stream, the commit writes
// the page's own, and the form may be drawn more than once — the reason text in a form is refused
// (`errCommitInForm`). An image under an `/Artifact` has been called decoration by whoever wrote the page, and
// one under an MCID already has an owner. A turned image is REPORTED and not guessed at: under any matrix but a
// whole number of quarter turns it fills a parallelogram, and the box that bounds it is not where it is.
func figureRefusal(im drawnImage) string {
	switch {
	case im.inForm:
		return figureInForm
	case im.artifact:
		return figureArtifact
	case im.marked:
		return figureMarked
	case im.box[2]-im.box[0] < figureMinSide || im.box[3]-im.box[1] < figureMinSide:
		return figureSmall
	case !im.upright:
		return figureTurned
	}
	return ""
}

// placeFigures sets apart the images a Figure is proposed for, each where its top-left corner would be read
// (`tablePlace`'s rule, over the paragraphs the page was grouped into — a figure moves no text and ends no
// paragraph).
//
// **Declared limits** (ADR-122): an image standing inside a kept table's grid is proposed as a Figure of its
// own, after the table, and not inside the cell that holds it; a painted path is never a Figure — a drawing
// made of vectors stays an artifact, as before.
func placeFigures(l *pageLayout, images []drawnImage) {
	for _, im := range images {
		switch why := figureRefusal(im); why {
		case "":
			l.figures = append(l.figures, pageFigure{box: im.box, span: im.span, before: tablePlace(l.paragraphs, im.box)})
		case figureTurned:
			noteUnsupported(l, why)
		}
	}
}

// tableFillDivisor — a grid is proposed as a table only when at least one cell in this many holds text.
const tableFillDivisor = 4

// groupRunsAndTables is groupRuns with the text inside each regular ruled grid set apart as a table.
//
// **A run belongs to the cell that holds the centre of its box**, and is decided run by run before any line is
// made: two cells' text on one baseline, set close, would otherwise join into one line that belongs to
// neither. What is left is grouped exactly as a page with no table is — the same door, over fewer runs.
func groupRunsAndTables(runs []textRun, shapes []pageShape, open ...ruledGrid) pageLayout {
	grids, merged := ruledGrids(shapes)
	grids = append(grids, open...)
	if len(grids) == 0 && len(merged) == 0 {
		return groupRuns(runs)
	}
	var notes []string
	// Two grids that overlap are a table inside a table or two drawings across one another, and a run would
	// belong to both.
	nested := make([]bool, len(grids))
	for i := range grids {
		for j := i + 1; j < len(grids); j++ {
			if boxesOverlap(grids[i].frame(), grids[j].frame()) {
				nested[i], nested[j] = true, true
			}
		}
	}
	gridOf := func(r textRun) int {
		b := runBox(r)
		for i, g := range grids {
			if inBox(g.frame(), (b[0]+b[2])/2, (b[1]+b[3])/2) {
				return i
			}
		}
		return -1
	}
	// filled is the cells of each grid that hold text.
	filled, turned := make([]map[[2]int]bool, len(grids)), make([]bool, len(grids))
	inMerged := false
	for _, r := range runs {
		if !joinsALine(r) {
			continue
		}
		b := runBox(r)
		if i := gridOf(r); i >= 0 {
			if filled[i] == nil {
				filled[i] = map[[2]int]bool{}
			}
			row, col, _ := grids[i].cellAt((b[0]+b[2])/2, (b[1]+b[3])/2)
			filled[i][[2]int{row, col}] = true
			turned[i] = turned[i] || r.rotated
		}
		for _, f := range merged {
			inMerged = inMerged || !overlapsGrid(open, f) && inBox(f, (b[0]+b[2])/2, (b[1]+b[3])/2)
		}
	}
	if inMerged {
		notes = append(notes, mergedCellsNote)
	}
	// A grid is a table when at least a quarter of its cells hold text, upright, and it stands clear of every
	// other grid. Fewer is a worksheet's ruling or a form's boxes — and no text at all is fewer — and says
	// nothing on its page: its text is proposed as it would be with nothing drawn (ADR-123).
	kept := make([]bool, len(grids))
	for i, g := range grids {
		switch {
		case tableFillDivisor*len(filled[i]) < g.rows()*g.cols():
		case nested[i]:
			notes = append(notes, nestedTablesNote)
		case turned[i]:
			notes = append(notes, turnedTableNote)
		default:
			kept[i] = true
		}
	}
	var rest []textRun
	inGrid := make([][]textRun, len(grids))
	for _, r := range runs {
		if i := gridOf(r); i >= 0 && kept[i] && joinsALine(r) {
			inGrid[i] = append(inGrid[i], r)
			continue
		}
		rest = append(rest, r)
	}
	l := groupRuns(rest)
	for i, g := range grids {
		if !kept[i] {
			continue
		}
		l.noText = false
		t := ruledTable{grid: g, cells: make([][][]textLine, g.rows())}
		cellRuns := make([][][]textRun, g.rows())
		for r := range cellRuns {
			cellRuns[r], t.cells[r] = make([][]textRun, g.cols()), make([][]textLine, g.cols())
		}
		for _, r := range inGrid[i] {
			b := runBox(r)
			row, col, _ := g.cellAt((b[0]+b[2])/2, (b[1]+b[3])/2)
			cellRuns[row][col] = append(cellRuns[row][col], r)
		}
		for r := range cellRuns {
			for c := range cellRuns[r] {
				t.cells[r][c] = lineSegments(cellRuns[r][c])
			}
		}
		l.paragraphs = splitAround(l.paragraphs, g.frame())
		l.tables = append(l.tables, t)
	}
	// Placed once every table has split what it stands in: a split moves the paragraphs after it along.
	for i := range l.tables {
		l.tables[i].before = tablePlace(l.paragraphs, l.tables[i].grid.frame())
	}
	for _, n := range notes {
		noteUnsupported(&l, n)
	}
	return l
}

// splitAround ends a paragraph at a table that stands in it. With the table's text set apart, the line above
// a table and the line below it are consecutive lines of one column, and nothing else says the table parts
// them: a paragraph that shares the table's measure and has one line above its top and the next below its
// bottom is two paragraphs.
func splitAround(paragraphs []textParagraph, frame [4]float64) []textParagraph {
	var out []textParagraph
	for _, p := range paragraphs {
		cut := 0
		for i := 1; i < len(p.lines); i++ {
			a, b := p.lines[i-1], p.lines[i]
			if a.y >= frame[3] && b.y < frame[1] && math.Min(a.x0, b.x0) < frame[2] && math.Max(a.x1, b.x1) > frame[0] {
				head := p
				head.lines = p.lines[cut:i]
				out = append(out, head)
				cut = i
			}
		}
		p.lines = p.lines[cut:]
		out = append(out, p)
	}
	return out
}

// tablePlace is where a table sits among a page's paragraphs: where its top-left cell would, read as a column
// is — before the first paragraph that starts below its top in the measure it shares, or that stands wholly
// to its right. A running header or footer is no column beside the table: it comes after the table only when
// it is below the table's top, wherever it stands across the page.
func tablePlace(paragraphs []textParagraph, frame [4]float64) int {
	for i, p := range paragraphs {
		x0, x1 := math.Inf(1), math.Inf(-1)
		for _, ln := range p.lines {
			x0, x1 = math.Min(x0, ln.x0), math.Max(x1, ln.x1)
		}
		shares := p.running || (x0 < frame[2] && x1 > frame[0])
		if (shares && p.lines[0].y < frame[3]) || (!shares && x0 >= frame[2]) {
			return i
		}
	}
	return len(paragraphs)
}

// readPageGlyphLayout is readPageLayout over runs that keep their glyphs (`readPageGlyphRuns`) — reflow's reader. The
// grouping is the same door; only what each run carries differs. shared is a caller's one budget where it reads page
// after page (a reflow's cascade, `pushDown`), as `readPageRuns` takes it.
func readPageGlyphLayout(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageLayout, error) {
	pr, err := readPageGlyphRuns(ctx, pg, shared...)
	if err != nil {
		return pageLayout{}, err
	}
	// A page that draws no glyph has no runs to group, and everything else a page has: its box and its annotations do
	// not depend on text, and a destination read from a blank page is measured against them (/pending 794).
	l := pageLayout{noText: true}
	if !pr.noText {
		l = groupRuns(pr.runs)
	}
	l.sequences = pr.sequences
	for _, r := range pr.runs {
		if !joinsALine(r) {
			l.loose = append(l.loose, r)
		}
	}
	l.marks = pr.marks
	l.box = visibleBoxOf(pg)
	for _, a := range pageAnchors(ctx, pg, false) {
		l.annots = append(l.annots, a.box)
	}
	return l, nil
}

// joinGapEm is the widest horizontal gap, in ems of the larger run, that still joins two runs on a
// baseline into one line.
const joinGapEm = 1.5

// groupRuns groups one page's runs into paragraphs in reading order.
func groupRuns(runs []textRun) pageLayout {
	segments := lineSegments(runs)
	if len(segments) == 0 {
		return pageLayout{noText: true}
	}
	columns, running := runningLinesOf(columnsOf(segments))
	var out pageLayout
	out.columns = len(columns)
	for _, r := range running {
		if r {
			out.columns-- // a running header or footer is not a column (/pending 787)
		}
	}
	// **Rotated text is reported, not read as upright** (`/pending 503`). Every rule below measures a line
	// as a horizontal baseline with x growing rightward. A run whose baseline turns — a vertical margin
	// label, a landscape table on a portrait page — was grouped as if it were upright and nothing said so,
	// so where it sits in reading order and which paragraph it joins were never established. Exit criterion
	// 3 allows a layout to be handled OR reported; this reports, and the page is still proposed.
	if n := rotatedRuns(runs); n > 0 {
		noteUnsupported(&out, fmt.Sprintf("%d run(s) of text are drawn rotated, and the grouping reads every line as upright", n))
	}
	// **So is vertical writing** (`/pending 795` W5, 503's sibling). An Identity-V run's matrix is upright, so it
	// is not `rotated`, but its glyphs advance DOWN the page while the walker measured it along +x: where it
	// sits on a line is invented. Reported the same way; how the lines are grouped is not changed.
	if n := verticalRuns(runs); n > 0 {
		noteUnsupported(&out, fmt.Sprintf("%d run(s) of text are written vertically, and the grouping reads every line as horizontal", n))
	}
	for ci, col := range columns {
		sort.SliceStable(col, func(i, j int) bool { return col[i].y > col[j].y })
		for i := 1; i < len(col); i++ {
			if sameBaseline(col[i-1], col[i]) {
				noteUnsupported(&out, "text sits side by side on one baseline in a way the grouping cannot separate into columns")
			}
		}
		ps := columnParagraphs(col, ci)
		for i := range ps {
			ps[i].running = running != nil && running[ci]
		}
		out.paragraphs = append(out.paragraphs, ps...)
	}
	return out
}

// unownedText is one paragraph of text no structure element owns (ADR-125): decoration says the page marks it
// an artifact, inForm that a form XObject's stream draws it.
type unownedText struct {
	paragraph          textParagraph
	decoration, inForm bool
}

// groupUnowned groups the runs no element owns — those under no MCID — into paragraphs, by the one grouping
// rule (`groupRuns`): what the page leaves bare, then what it marks as an artifact, then the same two for text
// a form draws. Each is grouped as a page holding nothing else would be, so an untagged paragraph reads as the
// proposer would have proposed it. An artifact's run is handed to the rule as a plain run, because the rule
// drops artifacts and these are the ones being asked about.
func groupUnowned(runs []textRun) []unownedText {
	var sets [4][]textRun
	for _, r := range runs {
		if r.mcid >= 0 {
			continue
		}
		k := 0
		if r.artifact {
			k |= 1
		}
		if r.inForm {
			k |= 2
		}
		r.artifact = false
		sets[k] = append(sets[k], r)
	}
	var out []unownedText
	for k, set := range sets {
		if len(set) == 0 {
			continue
		}
		for _, p := range groupRuns(set).paragraphs {
			out = append(out, unownedText{paragraph: p, decoration: k&1 != 0, inForm: k&2 != 0})
		}
	}
	return out
}

// noteUnsupported adds a reason the page's layout is outside the rule, keeping any reason already given.
func noteUnsupported(l *pageLayout, why string) {
	switch {
	case l.unsupported == "":
		l.unsupported = why
	case !strings.Contains(l.unsupported, why):
		l.unsupported += "; " + why
	}
}

// rotatedRuns counts the runs grouping would read that are drawn rotated — the same population
// `lineSegments` keeps: not an artifact, not blank.
func rotatedRuns(runs []textRun) int {
	n := 0
	for _, r := range runs {
		if r.rotated && !r.artifact && strings.TrimFunc(r.text, unicode.IsSpace) != "" {
			n++
		}
	}
	return n
}

// verticalRuns counts the runs grouping would read whose font writes vertically — `rotatedRuns`' population.
func verticalRuns(runs []textRun) int {
	n := 0
	for _, r := range runs {
		if r.vertical && !r.artifact && strings.TrimFunc(r.text, unicode.IsSpace) != "" {
			n++
		}
	}
	return n
}

// lineSegments joins runs into lines: same baseline, and no gap wider than joinGapEm.
//
// **Runs are taken left to right across the whole page, and each joins the line it continues** — the line within
// 0.3 em of its baseline (or that it is a raised figure on, `raisedOn`, or that is so far only the raised mark it opens
// with, `opensRaised`) and that ends no further than joinGapEm before it, the nearest in height where there are two. A
// rule drawn as a glyph joins no text (`ruleBeside`).
// "Within 0.3 em of each other" is not an order, so the runs cannot first be sorted into baselines by it: with a 12pt
// bullet at y 464.4 beside 10pt text at 464.8 and another column's line at 460.8, the bullet shares a baseline with
// both and they do not share one with each other. A sort by that comparison answered by the order the runs happened
// to be drawn in, and a run was joined to whatever line came before it in that order with no floor on how far LEFT
// of the line's end it began — so a paragraph re-set in place, which draws its lines at another point of the content
// stream, read back with its line joined into the other column's, 4pt up and 279pt to its right (/pending 790; three
// pages of the same document read that way as the producer wrote them). Left to right, a run can only be asked
// whether it continues a line that began before it. Where "shares a baseline" does divide a page's runs into
// classes, these are the lines that sort gave.
//
// **And a run does not continue a line across a gutter** (`guttersOf`, /pending 871): the lines are made once by the
// rules above, and where they show a gutter that some line was joined across, they are made again with it.
func lineSegments(runs []textRun) []textLine {
	rs, reach, lines := linesBeforeGutters(runs)
	if g := guttersOf(lines); g != nil && g.joinedAcross() {
		lines = joinRuns(rs, reach, g)
	}
	out := make([]textLine, len(lines))
	for i, l := range lines {
		out[i] = *l
		lead := len(out[i].text) - len(strings.TrimLeftFunc(out[i].text, unicode.IsSpace))
		out[i].text = strings.TrimSpace(out[i].text)
		out[i].starts = append([]int(nil), l.starts...)
		for k, st := range out[i].starts {
			out[i].starts[k] = min(max(st-lead, 0), len(out[i].text))
		}
	}
	return out
}

// linesBeforeGutters is lineSegments' first pass: the runs that join a line, left to right, how far a line's baseline
// reaches, and the lines they make with no gutter known — what `guttersOf` reads a page's gutters from. The maths
// carve-out reads the page's gutters through it too (`carveMaths`, K1), before any line of the page is made.
func linesBeforeGutters(runs []textRun) (rs []textRun, reach float64, lines []*textLine) {
	for _, r := range runs {
		if joinsALine(r) {
			rs = append(rs, r)
			reach = math.Max(reach, raisedMaxEm*r.size) // the furthest a line's baseline is from a run that joins it
		}
	}
	// Runs at one x stay in the order the page draws them: Acrobat draws "Note:" and the sentence after it from one
	// x, and only that order says which is first.
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].x < rs[j].x })
	return rs, reach, joinRuns(rs, reach, nil)
}

// A gutter is read from the lines the page already parts (/pending 871).
const (
	// gutterGapEm is the least gap, in ems of the larger run, that a gutter is: wider than a space between words or
	// after a sentence, and narrower than joinGapEm, past which nothing joins anyway.
	gutterGapEm = 0.6
	// gutterEdgeTol is how near, in points, two lines begin and still begin at one edge.
	gutterEdgeTol = 0.5
	// gutterLines is how many lines must begin at an edge with other text to their left for it to be a gutter's.
	gutterLines = 3
	// gutterBesideEm is how near, in ems, text to a line's left stands to its baseline and is still beside it; two
	// columns need not share baselines.
	gutterBesideEm = 0.5
	// gutterClearEm is how far above and below a line, in ems, nothing may be drawn across the edge: the lines next
	// to it, at up to double spacing.
	gutterClearEm = 2.5
	// gutterWords is the fewest words a line holds before a gutter parts it from what follows: one word ahead of a
	// gap is a bullet, a number or a label, and reads with what it marks.
	gutterWords = 2
)

// pageGutters is where a page's gutters end — the left edges of its columns and of its tables' cells, as the lines
// made without them show (`guttersOf`).
type pageGutters struct {
	edges []float64   // where a line begins with other text to its left, sorted
	lines []*textLine // the lines they were read from, top to bottom
}

// guttersOf reads a page's gutters from its lines as joined without them: every x where a line begins that has other
// text to its left. Two columns set more than joinGapEm apart, or a table's cells, give one such line for every line
// of the right-hand column, and nothing else does: a paragraph's own lines, an indent and a hanging line begin with
// nothing beside them. It is nil when the page has fewer such lines than one gutter needs.
func guttersOf(lines []*textLine) *pageGutters {
	g := &pageGutters{lines: lines}
	size := 0.0
	for _, l := range lines {
		size = math.Max(size, l.size)
	}
	near := gutterBesideEm * size // the furthest apart two baselines are that any pair of lines is beside at
	for i, l := range lines {
		beside := false
		for d := -1; d <= 1 && !beside; d += 2 {
			for j := i + d; j >= 0 && j < len(lines) && math.Abs(lines[j].y-l.y) <= near; j += d {
				m := lines[j]
				if m.x1 <= l.x0+gutterEdgeTol && math.Abs(m.y-l.y) <= gutterBesideEm*math.Max(m.size, l.size) {
					beside = true
					break
				}
			}
		}
		if beside {
			g.edges = append(g.edges, l.x0)
		}
	}
	if len(g.edges) < gutterLines {
		return nil
	}
	sort.Float64s(g.edges)
	return g
}

// at says whether x is a gutter's edge: gutterLines or more lines begin there with text to their left.
func (g *pageGutters) at(x float64) bool {
	return sort.SearchFloat64s(g.edges, x+gutterEdgeTol)-sort.SearchFloat64s(g.edges, x-gutterEdgeTol) >= gutterLines
}

// joinedAcross says whether some line was joined at a gutter's edge — whether making the lines again can change one.
func (g *pageGutters) joinedAcross() bool {
	for _, l := range g.lines {
		for i := 1; i < len(l.runs); i++ {
			if g.at(l.runs[i].x) {
				return true
			}
		}
	}
	return false
}

// parts says whether a gutter stands between line l and run r, which would otherwise continue it.
//
// The page's own lines are the evidence, and all of it is asked for: r begins more than gutterGapEm past l, where
// gutterLines or more lines begin with text to their left — so the page already parts lines there, and l is the line
// whose text ran long enough to end within joinGapEm of the next column; nothing within gutterClearEm above or below
// is drawn across that edge — a paragraph the full width of a page that happens to set a word at a column's edge has
// its own lines across it; and l is more than a word.
//
// Measured over the real-producer corpus before it was adopted (36 documents): 185 joins parted, every one read —
// two columns joined where the right-hand one opens with a heading set larger than the body (the gap is measured in
// ems of the larger run; Antenna House's irs-p15, 101 of them, and a page so joined was read as ONE column of 88
// paragraphs where it has 28 in two), and table cells whose text ran long (two cells of irs-fw9 p4 read as "be
// reported and direct sales over 1 through 5."). Lines in paragraphs that re-break in place 10,434 → 11,448; pages
// read as one column 290 → 265; pages reporting text side by side 153 → 138. Refused by the same measurement: a drawn
// rule between the cells (reflow's and tagging's readers keep no shapes, ADR-088, and 1,156 of its 1,255 cuts are one
// document's table rows); an edge counted without text beside its lines (it parts "Table A-1." from its title in a
// list whose titles hang); and no clear band (it parts "Property Rights:" from the text set after it).
//
// **Declared limits**: a single word ahead of a gutter stays joined (gutterWords), and so does a join on a page that
// parts fewer than gutterLines lines at that edge. A line that ends in a leader is not parted from what the leader
// leads to (`endsInLeader`): of the 186 joins the rule parted over the corpus, the four that were a contents list's
// page numbers are joined again and the other 182 are parted as they were.
func (g *pageGutters) parts(l *textLine, r textRun) bool {
	em := math.Max(l.size, r.size)
	if r.x-l.x1 <= gutterGapEm*em || !g.at(r.x) || len(strings.Fields(l.text)) < gutterWords || endsInLeader(l.text) {
		return false
	}
	return g.clearAt(r.x, r.y, em)
}

// clearAt says whether nothing within gutterClearEm above or below baseline y is drawn across the edge x.
func (g *pageGutters) clearAt(x, y, em float64) bool {
	clear := gutterClearEm * em
	from := sort.Search(len(g.lines), func(i int) bool { return g.lines[i].y <= y+clear })
	for i := from; i < len(g.lines) && g.lines[i].y >= y-clear; i++ {
		for _, q := range g.lines[i].runs {
			if q.x < x-gutterEdgeTol && q.x+q.width > x+gutterEdgeTol {
				return false
			}
		}
	}
	return true
}

// across says whether a gap on baseline y from x0 to x1 crosses a gutter: it is wider than gutterGapEm, and a gutter's
// edge lies in it (by gutterEdgeTol at its right end, where the next column begins) with nothing drawn across that edge
// within gutterClearEm — `parts`' tests for a reader that has glyphs and no lines yet (the maths carve-out's
// `lineAround`, K1). `parts`' gutterWords and leader exemptions are a LINE's, about what reads with a page number or a
// label; a formula's chain across a gutter has no such case. Nil gutters part nothing.
func (g *pageGutters) across(x0, x1, y, em float64) bool {
	if g == nil || x1-x0 <= gutterGapEm*em {
		return false
	}
	for k := sort.SearchFloat64s(g.edges, x0); k < len(g.edges) && g.edges[k] <= x1+gutterEdgeTol; k++ {
		if g.at(g.edges[k]) && g.clearAt(g.edges[k], y, em) {
			return true
		}
	}
	return false
}

// leaderDots is the fewest dots a line ends with that are a leader: one more than an ellipsis has.
const leaderDots = 4

// endsInLeader says whether a line so far ends in a leader — the row of dots a contents list draws from a title across
// to its page number. The dots are the page's own statement that what stands past them belongs to the line, so no
// gutter parts them from it (/pending 871: `antennahouse/irs-p15.pdf` p8 sets some of its page numbers past joinGapEm
// and some within it, which made the numbers' left edge a gutter and parted the four within from their titles). Dots
// set apart by spaces (". . . .") are a leader too.
func endsInLeader(s string) bool {
	n := 0
	for i := len(s); i > 0; {
		r, size := utf8.DecodeLastRuneInString(s[:i])
		i -= size
		switch {
		case r == '.' || r == '·':
			n++
		case r == '…':
			n += 3
		case !unicode.IsSpace(r):
			return n >= leaderDots
		}
	}
	return n >= leaderDots
}

// joinRuns is lineSegments' one pass: rs left to right, each run joined to the line it continues, the lines kept top
// to bottom. g is the page's gutters, or nil on the pass that finds them.
func joinRuns(rs []textRun, reach float64, g *pageGutters) []*textLine {
	// lines is kept top to bottom, so the lines a run could share a baseline with are found by height and not by
	// asking every line on the page (a page of per-glyph runs has thousands of both).
	var lines []*textLine
	for _, r := range rs {
		var best *textLine
		from := sort.Search(len(lines), func(i int) bool { return lines[i].y <= r.y+reach })
		bestAt := -1
		for i := from; i < len(lines) && lines[i].y >= r.y-reach; i++ {
			l := lines[i]
			em := math.Max(l.size, r.size)
			if !onBaselineOf(l, r) || r.x-l.x1 > joinGapEm*em || ruleBeside(r, l) || (g != nil && g.parts(l, r)) {
				continue
			}
			if d, b := math.Abs(l.y-r.y), best; b == nil || d < math.Abs(b.y-r.y) || (d == math.Abs(b.y-r.y) && l.x1 > b.x1) {
				best, bestAt = l, i
			}
		}
		// place puts a line where its baseline says, keeping lines top to bottom.
		place := func(l *textLine) {
			at := sort.Search(len(lines), func(i int) bool { return lines[i].y < l.y })
			lines = append(lines, nil)
			copy(lines[at+1:], lines[at:])
			lines[at] = l
		}
		if best == nil {
			place(&textLine{runs: []textRun{r}, x0: r.x, x1: r.x + r.width, y: r.y, size: r.size, text: r.text, starts: []int{0}})
			continue
		}
		// A line that was only its opening mark takes the baseline of the text that follows it, and its place among the
		// lines with it.
		if math.Abs(best.y-r.y) > baselineEm*math.Max(best.size, r.size) && !raisedOn(r, best) {
			lines = append(lines[:bestAt], lines[bestAt+1:]...)
			best.y = r.y
			place(best)
		}
		em := math.Max(best.size, r.size)
		if spaceBefore(best, r) {
			best.text += " "
		}
		best.starts = append(best.starts, len(best.text))
		best.text += r.text
		best.runs = append(best.runs, r)
		best.x1 = math.Max(best.x1, r.x+r.width)
		best.size = em
	}
	return lines
}

// baselineEm is how near in height, in ems of the larger, two runs or glyphs stand and are on one baseline: the page
// reading's line test (`onBaselineOf`, `joinRuns`, `sameBaseline`) and the maths carve-out's (`mathBaselineEm`, K9).
const baselineEm = 0.3

// onBaselineOf says whether r sits on line l's baseline as the page reading takes it: within 0.3 em of it, a raised
// figure on it (`raisedOn`), or l so far only the raised mark that opens r's line (`opensRaised`). It is `joinRuns`' line
// test and the structure view's (`treeText`), so the tree's text changes line where the page's does (T06b).
func onBaselineOf(l *textLine, r textRun) bool {
	return math.Abs(l.y-r.y) <= baselineEm*math.Max(l.size, r.size) || raisedOn(r, l) || opensRaised(l, r)
}

// spaceBefore says whether the page reading writes a space between line l and r, which continues it: the gap parts
// two words (`separatesWords` over `wordGap`, against the larger of the line so far and r) and neither side already ends
// or begins with one. `joinRuns`' join and the structure view's (`treeText`), so the tree's words are the page's (T06b).
func spaceBefore(l *textLine, r textRun) bool {
	return separatesWords(wordGap(l, r), math.Max(l.size, r.size)) && !strings.HasSuffix(l.text, " ") && !strings.HasPrefix(r.text, " ")
}

// lineEnd is what the structure view keeps of a joined line's text: its last character, which is all `spaceBefore`
// reads of it (does the line end in a space). Keeping the whole line copied it at every join, so one element with K
// one-line kids on a baseline cost O(K²) bytes (code-review v2.65.0 I6). `joinRuns` keeps whole lines: reflow reads them.
func lineEnd(parts ...string) string {
	for i := len(parts) - 1; i >= 0; i-- {
		if p := parts[i]; p != "" {
			_, n := utf8.DecodeLastRuneInString(p)
			return p[len(p)-n:]
		}
	}
	return ""
}

// wordGap is the room between line l and r, which continues it: from l's right edge to where r begins, or — where r
// lies wholly to the left of where l begins — from r's right edge to l's start. The second is text set right to left
// and drawn word by word in reading order, or kids a `/K` lists in the reverse of their places, which the structure
// view joins in content order (R3); `joinRuns` takes runs left to right, so for it r never begins left of its line and
// the gap is the first — for a mirrored run too, whose width is negative and whose end may lie left of the line's start.
func wordGap(l *textLine, r textRun) float64 {
	if r.x < l.x0 && r.x+r.width <= l.x0 {
		return l.x0 - (r.x + r.width)
	}
	return r.x - l.x1
}

// treeText is text drawn in runs, joined as the page reading joins runs (T06b, ADR-009): a space where `joinRuns` writes
// one between two runs on a line (`onBaselineOf`, `spaceBefore`) and where the text changes line or page, as a
// paragraph's lines are joined (`textParagraph.text`) — never where one side already has one, and never inside a run's
// own text. The structure view's (`readStructureView`) one join; it lives here because it names runs (ADR-009).
//
// **What is the same as the page reading, and what is not.** The tree joins in CONTENT order and the page left to right,
// so where text runs leftward — right-to-left words drawn one by one, a `/K` listing its kids against their places — the
// two hold the same words in different orders: the gap is measured from whichever side r lies on (`wordGap`), and a
// `ReversedChars` run keeps its characters as set, as the page's lines do (R3). A turned or vertical run is NOT joined
// as the page joins it: both measure it along a baseline its glyphs do not advance on (`rotatedRuns`, `verticalRuns`),
// so the tree joins it with nothing, as it did before T06b, and a word drawn in two show operators stays one word (R2).
type treeText struct {
	text []byte
	// first is the first run with text, and line the last line so far — its runs' left and right edges, baseline,
	// largest size and text, as `joinRuns` keeps a line; oneLine says the whole text is that one line.
	first   textRun
	line    textLine
	oneLine bool
	// lastTurned says the last run joined is turned or vertical.
	lastTurned bool
	// firstPage and linePage are the pages first and line are on: text on another page is never on the same line.
	firstPage, linePage int
}

// treeTextAt is m's text at k, made empty the first time k is asked for — so a key a run with no text reached still
// exists, as it did when the index held strings.
func treeTextAt(m map[[3]int]*treeText, k [3]int) *treeText {
	t, ok := m[k]
	if !ok {
		t = &treeText{}
		m[k] = t
	}
	return t
}

// add joins one run drawn on page pg. Only what a run is placed by is kept of it.
func (t *treeText) add(r textRun, pg int) {
	if r.text == "" {
		return
	}
	one := textRun{text: r.text, x: r.x, y: r.y, width: r.width, size: r.size, rotated: r.rotated, vertical: r.vertical}
	t.join(&treeText{text: []byte(r.text), first: one,
		line:    textLine{x0: r.x, x1: r.x + r.width, y: r.y, size: r.size, text: r.text},
		oneLine: true, lastTurned: r.rotated || r.vertical, firstPage: pg, linePage: pg})
}

// join appends o — a space between them where the page reading writes one, and o's last line as the line so far — and
// answers where o's text begins in t's, or -1 where o has none: the structure view's record of where each kid lands in
// its parent's text, which the export reader cuts a formula at (R1).
func (t *treeText) join(o *treeText) int {
	if o == nil || len(o.text) == 0 {
		return -1
	}
	if len(t.text) == 0 {
		t.text, t.first, t.line, t.oneLine = append(t.text, o.text...), o.first, o.line, o.oneLine
		t.firstPage, t.linePage, t.lastTurned = o.firstPage, o.linePage, o.lastTurned
		return 0
	}
	defer func() { t.lastTurned = o.lastTurned }()
	if t.lastTurned || o.first.rotated || o.first.vertical {
		at := len(t.text)
		t.text = append(t.text, o.text...)
		t.line, t.oneLine, t.linePage = o.line, false, o.linePage
		return at
	}
	if t.linePage == o.firstPage && onBaselineOf(&t.line, o.first) {
		sep := ""
		if spaceBefore(&t.line, o.first) {
			sep = " "
		}
		t.text = append(append(t.text, sep...), o.text...)
		if o.oneLine {
			// A line that was only its opening mark takes the baseline of what follows it, as in `joinRuns`.
			y := t.line.y
			if math.Abs(y-o.first.y) > baselineEm*math.Max(t.line.size, o.first.size) && !raisedOn(o.first, &t.line) {
				y = o.first.y
			}
			t.line = textLine{x0: math.Min(t.line.x0, o.line.x0), x1: math.Max(t.line.x1, o.line.x1), y: y,
				size: math.Max(t.line.size, o.line.size), text: lineEnd(t.line.text, sep, o.line.text)}
		} else {
			t.line, t.oneLine, t.linePage = o.line, false, o.linePage
		}
		return len(t.text) - len(o.text)
	}
	if t.text[len(t.text)-1] != ' ' && o.text[0] != ' ' {
		t.text = append(t.text, ' ')
	}
	t.text = append(t.text, o.text...)
	t.line, t.oneLine, t.linePage = o.line, false, o.linePage
	return len(t.text) - len(o.text)
}

// A raised figure — a footnote mark, an exponent — is set smaller than its line and above its baseline: no more than
// raisedSizeRatio of the line's size, and no higher than raisedMaxEm of it. Word, LibreOffice and InDesign raise one a
// third of an em at about six tenths of the size, and TeX 0.36 em at seven tenths.
const (
	raisedSizeRatio = 0.8
	raisedMaxEm     = 0.5
)

// raisedOn says whether r is a raised figure on line l. A third of an em is past the 0.3 em two runs of one size may
// differ by, so a word processor's footnote mark was a line of its own — and, set smaller, a PARAGRAPH of its own, read
// ahead of the sentence it marks, which it also cut in two (/pending 794).
//
// Measured over the real-producer corpus before it was adopted: paragraphs of three characters or fewer standing alone
// fell 3,868 → 3,397, lines in paragraphs that re-break in place rose for every producer that moved (Acrobat 2,758 →
// 2,797, Antenna House 3,626 → 3,657, InDesign 2,060 → 2,145, Word 1,212 → 1,308) and multi-line paragraphs that do
// not re-break in place went 45 → 44.
//
// A mark that OPENS its line ("¹ See…") is `opensRaised`. **Declared limit**: a small label that ends within
// raisedGapEm of where a larger one beside and just below it begins still reads as raised on it.
func raisedOn(r textRun, l *textLine) bool {
	gap := r.x - l.x1
	return r.size <= raisedSizeRatio*l.size && r.y > l.y && r.y-l.y <= raisedMaxEm*l.size &&
		gap >= -raisedOverlapEm*l.size && gap <= raisedGapEm*l.size
}

// A raised figure stands AT its word: it begins no further than raisedGapEm of the line's size past the line's end, and
// no further than raisedOverlapEm before it (a run's width takes in the space it ends with, and a mark is set back over
// one: "3mL " then "*" half an em inside it).
//
// Measured over the real-producer corpus (/pending 871): of 528 raised joins, 506 stood between -0.53 and 0.20 em, and
// every one outside those bounds was other text — a contents list beside a 31pt title (0.26 em past it), a form's label
// above the next field's (0.70), another column's body beside a heading (0.83), a 12pt table cell inside a 63pt stamp
// drawn across the table (4.2 em before its end), and a table's figures under a title a page wide (30 to 56 em).
const (
	raisedGapEm     = 0.25
	raisedOverlapEm = 1.0
)

// An opening mark is at most openingMarkRunes characters and ends within openingMarkGapEm, of the size of the text it
// opens, of where that text begins.
const (
	openingMarkRunes = 3
	openingMarkGapEm = 0.15
)

// opensRaised says whether line l is so far only a raised mark that OPENS the line r continues — a footnote's own
// number ahead of its text ("¹ See…"), set smaller and above the baseline as a mark after a word is (`raisedOn`). The
// mark comes first left to right, so it started a line at its own height; that line then takes r's baseline
// (`lineSegments`). 145 footnotes over the real-producer corpus opened with a line, and so a paragraph, of their own
// (/pending 871).
func opensRaised(l *textLine, r textRun) bool {
	return l.size <= raisedSizeRatio*r.size && l.y > r.y && l.y-r.y <= raisedMaxEm*r.size &&
		math.Abs(r.x-l.x1) <= openingMarkGapEm*r.size && len([]rune(strings.TrimSpace(l.text))) <= openingMarkRunes
}

// A rule drawn as a glyph is ruleBesideSizes times the size of the text beside it, or more, and only these characters.
const (
	ruleBesideSizes  = 3.0
	ruleBesideGlyphs = "-_‐‑‒–—―"
)

// ruleBeside says whether r and l are a drawn rule and text. A producer draws a rule as one huge hyphen — a 72pt "-"
// set 85pt right of a 9.8pt signature line and 14pt above its baseline — and every join is measured in ems of the
// LARGER run, so the rule shared a baseline with the text and gave the line its size (/pending 871: two over the
// real-producer corpus, both in one document, and no other such run at even twice its neighbour's size).
func ruleBeside(r textRun, l *textLine) bool {
	switch {
	case r.size >= ruleBesideSizes*l.size:
		return onlyRuleGlyphs(r.text)
	case l.size >= ruleBesideSizes*r.size:
		return onlyRuleGlyphs(l.text)
	}
	return false
}

// onlyRuleGlyphs is whether s draws nothing but rule glyphs, white space aside — inside it too: a rule set as one TJ of
// dashes with gaps reads with spaces inside its run (ADR-227).
func onlyRuleGlyphs(s string) bool {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return s != "" && strings.Trim(s, ruleBesideGlyphs) == ""
}

// joinsALine says whether a run belongs in a line. An artifact is text the document says is not content — a watermark, a
// running header — so it joins no line and starts no paragraph; nor does a run that draws only white space.
func joinsALine(r textRun) bool {
	return !r.artifact && strings.TrimFunc(r.text, unicode.IsSpace) != ""
}

func sameBaseline(a, b textLine) bool {
	return math.Abs(a.y-b.y) <= baselineEm*math.Max(a.size, b.size)
}

// columnsOf clusters line segments by overlapping horizontal extent, left to right.
func columnsOf(segments []textLine) [][]textLine {
	sorted := append([]textLine(nil), segments...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].x0 < sorted[j].x0 })
	type col struct {
		x0, x1 float64
		lines  []textLine
	}
	var cols []*col
	for _, s := range sorted {
		placed := false
		for _, c := range cols {
			if s.x0 < c.x1 && s.x1 > c.x0 {
				c.lines = append(c.lines, s)
				c.x0, c.x1 = math.Min(c.x0, s.x0), math.Max(c.x1, s.x1)
				placed = true
				break
			}
		}
		if !placed {
			cols = append(cols, &col{x0: s.x0, x1: s.x1, lines: []textLine{s}})
		}
	}
	out := make([][]textLine, len(cols))
	for i, c := range cols {
		out[i] = c.lines
	}
	return out
}

// runningLinesMax is the most lines a cluster may have and still be read as a running header or footer.
const runningLinesMax = 2

// runningLinesOf says which of a page's clusters are running lines — a header or footer set apart from ONE body column —
// and orders them as the page reads: headers, the body, footers (/pending 787). It returns cols unchanged and nil when
// nothing qualifies.
//
// A centred "Page N of 2" at y 30, or a "1" at y 60, overlaps no body line horizontally when the body is narrower than the
// page, so `columnsOf` makes it a cluster of its own — and a page counted as several columns never flows (reflow's
// `layout.columns != 1` gate, `nextPageFor`), so a growth that needed the next page refused `page-full` on an ordinary
// contract. Every cluster but the body must be a running line: at most `runningLinesMax` lines, narrower than the body,
// and wholly above the body's first baseline or below its last by at least an em — two columns side by side share
// heights, which is what keeps them apart. It is all or nothing: a page that keeps a second column keeps every count and
// order it had. The body is the one cluster with the most lines; a tie is two bodies, and nothing is a running line.
//
// A running line keeps its OWN cluster and is not counted in `pageLayout.columns`. Folding it into the body's cluster
// was tried and refused: the paragraph rule reads a column's right edge, so a page number past the body's right made
// every body line "stop short" and each became a paragraph; and the column's extent is what a centred axis and a
// justified right edge are read against.
//
// Measured before it shipped, over the generated, real-producer and veraPDF PDF/UA-1 corpora (571 pages): one page's
// count changed — census-p60-280 p5, a "Contents" title set 17pt above and left of a single-column contents list, 2 → 1,
// paragraphs and reading order unchanged.
func runningLinesOf(cols [][]textLine) ([][]textLine, []bool) {
	if len(cols) < 2 {
		return cols, nil
	}
	body, most, tie := -1, 0, false
	for i, c := range cols {
		switch {
		case len(c) > most:
			body, most, tie = i, len(c), false
		case len(c) == most:
			tie = true
		}
	}
	if tie {
		return cols, nil
	}
	extent := func(c []textLine) (x0, x1 float64, top, bottom textLine) {
		x0, x1 = math.Inf(1), math.Inf(-1)
		top, bottom = c[0], c[0]
		for _, l := range c {
			x0, x1 = math.Min(x0, l.x0), math.Max(x1, l.x1)
			if l.y > top.y {
				top = l
			}
			if l.y < bottom.y {
				bottom = l
			}
		}
		return x0, x1, top, bottom
	}
	bx0, bx1, btop, bbot := extent(cols[body])
	var headers, footers [][]textLine
	for i, c := range cols {
		if i == body {
			continue
		}
		x0, x1, top, bottom := extent(c)
		if len(c) > runningLinesMax || x1-x0 >= bx1-bx0 {
			return cols, nil
		}
		size := 0.0
		for _, l := range c {
			size = math.Max(size, l.size)
		}
		switch {
		case top.y <= bbot.y-math.Max(size, bbot.size):
			footers = append(footers, c)
		case bottom.y >= btop.y+math.Max(size, btop.size):
			headers = append(headers, c)
		default:
			return cols, nil
		}
	}
	out := append(append(append([][]textLine(nil), headers...), cols[body]), footers...)
	running := make([]bool, len(out))
	for i := range running {
		running[i] = i != len(headers)
	}
	return out, running
}

// cellRowsMin is how many rows a stretch of a column must set side by side across one gap to be read as rows of cells:
// as many as a gutter needs lines (gutterLines).
const cellRowsMin = 3

// cellRows is a stretch of a page column whose lines stand in rows of cells (/pending 871) — a table drawn with no
// rules that the page map would read as one (ADR-121 reads ruled grids only).
type cellRows struct {
	lines []textLine // top to bottom
	frame [4]float64 // x0, lowest baseline, x1, highest baseline
}

// cellRowsOf sets apart the stretches of one column (its lines top to bottom) that are rows of cells, and returns the
// lines that are in none.
//
// `columnsOf` clusters lines by overlapping extent, so one line the full width of a column joins everything under it
// into one cluster, and a two-column table inside a page column was read line by line down the page with its cells
// woven: on `designer/irs-fw9.pdf` p4 "Exempt payees 1 through 4." and "payment card or third-party", from two cells,
// were one paragraph, and an edit there re-broke both. **A stretch begins at a row** — two lines on one baseline with a
// gap between them — **and runs down to the first line drawn across the gap**: every line on the way is left of the gap
// or right of it, and narrows it. It begins at a row and not above one because cells are set from their tops, and the
// short last line of the paragraph above a table is left of the gap too. Fewer than cellRowsMin rows is a label beside
// its value or a heading beside a date, and is left as it was read.
//
// Measured over the real-producer corpus (36 documents) before it was adopted: paragraphs holding two adjacent lines
// that stand clear of each other across the page 285 → 23 (what is left is a contents line under its number, and figures
// on a turned page that one wider line bridges into a cell); 49 pages read differently, and no paragraph of several lines that was not woven was parted.
// Through reflow's censuses: multi-line paragraphs 2,436 → 2,268, those that do not re-break in place 65 → 65, and
// paragraphs refused for mixing two text states 44 → 3 — the woven ones were where two cells' fonts met.
// **The page still says text sits side by side** and its count of columns is unchanged: the cells are rows of the
// column they are in, not columns of the page.
func cellRowsOf(lines []textLine) (stretches []cellRows, rest []textLine) {
	for i := 0; i < len(lines); {
		if c, end := cellRowsFrom(lines, i); end > i {
			stretches = append(stretches, c)
			i = end
			continue
		}
		rest = append(rest, lines[i])
		i++
	}
	return stretches, rest
}

// cellRowsFrom reads the stretch that begins at lines[at], and returns the index after its last line — or at, when no
// stretch begins there.
func cellRowsFrom(lines []textLine, at int) (cellRows, int) {
	a := lines[at]
	// The gap is the one between a and a line on its baseline that stands clear of it; a third line on the baseline is
	// left or right of that gap, as every line below is.
	gl, gr := 0.0, -1.0
	for j := at + 1; j < len(lines) && sameBaseline(a, lines[j]); j++ {
		l, r := a, lines[j]
		if r.x0 < l.x0 {
			l, r = r, l
		}
		if r.x0 > l.x1 {
			gl, gr = l.x1, r.x0
		}
	}
	if gr <= gl {
		return cellRows{}, at
	}
	c := cellRows{frame: [4]float64{math.Inf(1), a.y, math.Inf(-1), a.y}}
	var left, right []textLine
	end := at
walk:
	for ; end < len(lines); end++ {
		l := lines[end]
		switch {
		case l.x0 < gl && math.Max(gl, l.x1) < gr:
			left, gl = append(left, l), math.Max(gl, l.x1)
		case l.x0 >= gl:
			right, gr = append(right, l), math.Min(gr, l.x0)
		default:
			break walk // drawn across the gap: the stretch ends above it
		}
		c.frame[0], c.frame[1], c.frame[2] = math.Min(c.frame[0], l.x0), math.Min(c.frame[1], l.y), math.Max(c.frame[2], l.x1)
	}
	rows, j := 0, 0
	for _, r := range right {
		for j < len(left) && left[j].y > r.y && !sameBaseline(left[j], r) {
			j++
		}
		if j < len(left) && sameBaseline(left[j], r) {
			rows++
			j++
		}
	}
	if rows < cellRowsMin {
		return cellRows{}, at
	}
	c.lines = lines[at:end]
	return c, end
}

// paragraphs reads a stretch row by row, and each row cell by cell from the left: a row begins at every baseline two
// of its lines share with a gap between them, a row's cells are its lines clustered as columns are (`columnsOf`), and
// each cell's lines are broken into paragraphs by the one rule.
//
// **Rows, and not columns read whole**: read as columns, a table's figures became one paragraph a column — measured
// over the real-producer corpus, 18,702 paragraphs fell to 10,898, and on `indesign/census-p60-280.pdf` p37 626 to 105,
// each a column of numbers an edit would have re-broken as prose. A baseline shared starts a row, so nothing is joined
// that was apart before. **Declared limits**: two cells whose second lines share a baseline are read as two rows, each
// line a paragraph of its own (parted, never woven); and columns of prose under a heading that spans them still read
// line by line across, and the page still says text sits side by side.
//
// right, typical and steps are the column's (`columnSteps`): a cell of two lines has no usual step of its own, and the
// step that parts paragraphs in the column around the stretch parts them inside it. **The edge a cell's line stops short
// of is where the next cell of its row begins**, and the column's for the last: the widest line of the cell itself was
// measured and refused — three row labels set one under another, each nearly as wide as the next, read as one paragraph
// (`indesign/cdc-mm7201-H.pdf` p13), where the cell beside them begins well clear of all three.
func (c cellRows) paragraphs(column int, right, typical float64, steps int) []textParagraph {
	var out []textParagraph
	for from := 0; from < len(c.lines); {
		to := from + 1
		for ; to < len(c.lines); to++ {
			if c.opensRow(to) {
				break
			}
		}
		cells := columnsOf(c.lines[from:to])
		for i, cell := range cells {
			sort.SliceStable(cell, func(i, j int) bool { return cell[i].y > cell[j].y })
			edge := right
			if i+1 < len(cells) {
				edge = math.Inf(1)
				for _, l := range cells[i+1] {
					edge = math.Min(edge, l.x0)
				}
			}
			out = append(out, paragraphsWith(cell, column, edge, typical, steps)...)
		}
		from = to
	}
	return out
}

// opensRow says whether line i begins a row: it shares a baseline with the line after it and not with the line before
// it — the lines of one baseline are together, top to bottom, and the first of them opens the row.
func (c cellRows) opensRow(i int) bool {
	l := c.lines[i]
	return !sameBaseline(c.lines[i-1], l) && i+1 < len(c.lines) && sameBaseline(l, c.lines[i+1])
}

// columnParagraphs breaks one column's lines (top to bottom) into paragraphs, the stretches that are rows of cells
// (`cellRowsOf`) read as rows where they stand among the paragraphs around them — and a paragraph ends at one, as it
// does at a ruled table (`splitAround`).
func columnParagraphs(lines []textLine, column int) []textParagraph {
	stretches, rest := cellRowsOf(lines)
	if len(stretches) == 0 {
		return paragraphsOf(lines, column)
	}
	// The column's right edge and usual step are read from all of its lines, as they are on a page with no stretch.
	right, typical, steps := columnSteps(lines)
	ps := paragraphsWith(rest, column, right, typical, steps)
	for _, c := range stretches {
		ps = splitAround(ps, c.frame)
	}
	for _, c := range stretches {
		at := 0
		for at < len(ps) && ps[at].lines[0].y > c.frame[3] {
			at++
		}
		ps = append(ps[:at:at], append(c.paragraphs(column, right, typical, steps), ps[at:]...)...)
	}
	return ps
}

// paragraphsOf breaks one column's lines (top to bottom) into paragraphs.
func paragraphsOf(lines []textLine, column int) []textParagraph {
	right, typical, steps := columnSteps(lines)
	return paragraphsWith(lines, column, right, typical, steps)
}

// columnSteps is what the paragraph rule reads of a column as a whole: its right edge, the usual step from one line
// down to the next, and how many steps that is the median of.
func columnSteps(lines []textLine) (right, typical float64, n int) {
	var steps []float64
	for i, l := range lines {
		right = math.Max(right, l.x1)
		if i > 0 {
			steps = append(steps, lines[i-1].y-l.y)
		}
	}
	return right, median(steps), len(steps)
}

// paragraphsWith is paragraphsOf over lines whose column's edge and usual step the caller has read.
func paragraphsWith(lines []textLine, column int, right, typical float64, steps int) []textParagraph {
	if len(lines) == 0 {
		return nil
	}
	var out []textParagraph
	cur := textParagraph{column: column, lines: []textLine{lines[0]}}
	for i := 1; i < len(lines); i++ {
		prev, l := lines[i-1], lines[i]
		if breaksBefore(prev, l, right, typical, steps) {
			out = append(out, cur)
			cur = textParagraph{column: column}
		}
		cur.lines = append(cur.lines, l)
	}
	return append(out, cur)
}

// breaksBefore is the paragraph rule: any one of four signals starts a new paragraph at l.
func breaksBefore(prev, l textLine, right, typical float64, steps int) bool {
	// A display formula is a paragraph of its own, parted from the lines either side (PLAN-pdf-maths D5).
	if displayLine(prev) || displayLine(l) {
		return true
	}
	em := math.Max(prev.size, l.size)
	// A size change: a heading and its body are not one paragraph.
	if math.Abs(prev.size-l.size) > 0.1*em {
		return true
	}
	// A vertical step clearly wider than the column's usual one. With a single step there is no usual.
	if steps >= 2 && prev.y-l.y > typical*1.25 {
		return true
	}
	// An indent: a line starting further right than the one above begins something new.
	if l.x0 > prev.x0+0.5*em {
		return true
	}
	// A line that stopped short when the next line's first word would have fit.
	return right-prev.x1 > firstWordWidth(l)+0.5*em
}

// displayLine says whether a line holds a display formula: a run the export reader's carve-out made of one and marked
// `display` (mathregion.go `rebuild`). Only the export reader carves, so no other reader's line holds one.
func displayLine(l textLine) bool {
	for _, r := range l.runs {
		if r.display {
			return true
		}
	}
	return false
}

// firstWordWidth estimates the width of a line's first word: the runs it is drawn in, up to the first white space —
// in a run's text, or as a gap between two runs wide enough to part words (`separatesWords`, the join `lineSegments`
// makes) — and of the run the word ends in, the word's share of its characters. Glyph widths vary, so it is an
// estimate — and only ever compared against a shortfall, where proportional spacing moves the answer by less than
// the half-em margin allows.
//
// **Across runs, not from the first run alone**: a word in two styles, or from a producer that draws a run a glyph,
// measured as its first letter, "would have fit" on the line above, and its paragraph was split there (/pending 794).
func firstWordWidth(l textLine) float64 {
	width, end := 0.0, 0.0
	for i, r := range l.runs {
		text := r.text
		if i == 0 {
			text = strings.TrimLeftFunc(text, unicode.IsSpace)
		} else if separatesWords(r.x-end, math.Max(l.runs[i-1].size, r.size)) {
			break
		}
		n := len([]rune(text))
		if n == 0 {
			break // only white space: the word ended before it
		}
		if word := strings.IndexFunc(text, unicode.IsSpace); word >= 0 {
			if i == 0 {
				return r.width * float64(len([]rune(text[:word]))) / float64(n)
			}
			return r.x + r.width*float64(len([]rune(text[:word])))/float64(n) - l.runs[0].x
		}
		width, end = math.Max(width, r.x+r.width-l.runs[0].x), math.Max(end, r.x+r.width)
	}
	return width
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// linkPieces cuts one run's span where a link begins or ends within it (/pending 941 #8: a sentence drawn as one run
// with a link on its last words was linked whole or not at all). A glyph is in a link when the link holds its centre; a
// WORD is linked when the link holds at least half its glyphs, whole — a link rectangle a point or two short of a word's
// edge links the word, as the run's own centre did — and a space between two words of the same link is in it. nil — the
// run is judged by its own centre — when the glyphs cannot be laid along the run: it is turned, vertical or reversed, or
// its glyphs' text is not the span's text but for the spaces that joined it to the next run.
func linkPieces(sp displaySpace, links PageLinkSet, r textRun, s ExportSpan) []ExportSpan {
	if len(r.glyphs) == 0 || r.rotated || r.vertical || r.reversed {
		return nil
	}
	// The run's text as units: each glyph's own, and a space where a gap inside the run parts two words (ADR-227) —
	// text no glyph draws, read as a space glyph is.
	type unit struct {
		text  string
		glyph bool
	}
	var units []unit
	var uris []string
	var glyphText strings.Builder
	x := r.x
	for _, g := range r.glyphs {
		if g.wordBefore {
			units, uris = append(units, unit{" ", false}), append(uris, "")
			glyphText.WriteByte(' ')
		}
		x += g.kern
		cut := r
		cut.x, cut.width = x, g.advance
		x += g.advance
		uri := ""
		b := sp.rect(runBox(cut))
		if l, ok := links.At((b[0]+b[2])/2, (b[1]+b[3])/2); ok {
			uri = l.URI
		}
		units, uris = append(units, unit{g.text, true}), append(uris, uri)
		glyphText.WriteString(g.text)
	}
	rest, ok := strings.CutPrefix(s.Text, glyphText.String())
	if !ok || strings.TrimLeft(rest, " ") != "" {
		return nil
	}
	space := func(i int) bool { return !units[i].glyph || strings.TrimSpace(units[i].text) == "" }
	// Words: the majority URI of each, written over all its glyphs.
	type word struct {
		from, to int
		uri      string
	}
	var words []word
	for i := 0; i < len(uris); {
		if space(i) {
			i++
			continue
		}
		j := i
		for j < len(uris) && !space(j) {
			j++
		}
		count := map[string]int{}
		for _, u := range uris[i:j] {
			count[u]++
		}
		best, n := "", 0
		for u, c := range count {
			if u != "" && (c > n || c == n && u < best) {
				best, n = u, c
			}
		}
		if n*2 < j-i {
			best = ""
		}
		words = append(words, word{i, j, best})
		i = j
	}
	for i := range uris {
		uris[i] = ""
	}
	for k, w := range words {
		for i := w.from; i < w.to; i++ {
			uris[i] = w.uri
		}
		if k+1 < len(words) && w.uri != "" && words[k+1].uri == w.uri {
			for i := w.to; i < words[k+1].from; i++ {
				uris[i] = w.uri
			}
		}
	}
	var out []ExportSpan
	for i, u := range units {
		if u.text == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Link == uris[i] {
			out[n-1].Text += u.text
			continue
		}
		piece := s
		piece.Text, piece.Link = u.text, uris[i]
		out = append(out, piece)
	}
	if len(out) == 0 {
		return nil
	}
	out[len(out)-1].Text += rest
	return out
}

// The shape-drawn maths stage's measures (PLAN-pdf-maths P05.S01, D11), in the ems of the line a formula stands on.
const (
	vectorTallEm   = 2.5 // the tallest an inline formula drawn as shapes stands: a fraction set in a line, not a figure
	vectorAnchorEm = 1.5 // the widest gap from a prose run to the formula that begins beside it (a list marker's included)
	vectorBelowEm  = 0.3 // a line's band about its baseline: a glyph whose centre is in it stands on the line
	vectorAboveEm  = 0.8
	vectorRiseEm   = 1.4 // how far above and below the baseline a fraction's or a script's parts reach
	vectorSinkEm   = 0.7
	// vectorStrokeThin is the widest a stroked straight line's box stands across its length (points): an axis, a tick,
	// an arrow's shaft. Maths drawn as shapes is filled; a fill such a line passes through is a figure's point or
	// marker, not a formula (TeX graphs: a dot on an axis beside its tick label).
	vectorStrokeThin = 1.5
	// vectorStrokeInset is how far inside a group's box, as a share of its height and width, a line must reach to
	// cross it: an underline touching a formula's foot does not.
	vectorStrokeInset = 0.2
	// vectorMinOps is the fewest construction operators a formula drawn as shapes is drawn with, over all its paths, one
	// of them curved: a glyph's outline takes many. Fewer is a mark — an underline, a rule, a box, a bullet's disc (m, four
	// curves, h), a filled check box, a redaction (code review of P05.S01).
	vectorMinOps = 8
)

// vectorBudget bounds the comparisons one page's shape stage makes (`clusterBudget`'s shape): every prose run a group
// is held against and every group a formula's growth looks at. Past it the page's shape-drawn maths is not looked for
// and the page is counted (`ExportFormulas.VectorBudget`) — never a formula half-grown. 20,000,000 is about a second
// (the P05 phase-close review measured 10,000 paths beside 10,000 runs at 11 s unbounded). A variable so a test can
// lower it.
var vectorBudget = 20_000_000

// vectorMathsRuns is the shape-drawn maths stage (PLAN-pdf-maths P05.S01, D11): maths a book draws as path fills
// (Prince/MathJax) has no glyph to read, so it is kept as a picture in its sentence. The filled, visible, non-artifact
// paths no formula region took (by its rules, `consumed`, or by standing in its box) are grouped through the ONE path
// grouping (`groupDrawnPaths`); a group on a prose line's band and no taller than `vectorTallEm` begins a formula
// within `vectorAnchorEm` of a prose run, or continues one within `mathReachEm` of it; a group above or below the line
// within reach joins it (a fraction's parts, a script). A group that holds prose, or that a stroked straight line crosses
// (an axis through a graph's point, `vectorStrokeThin`), is no part of one. Formulas on a line are parted wherever prose stands between
// them. Each is one synthetic run: `FormulaUnreadable` as its text, `vector` set, the line's baseline and size, so the
// lines, the spans and the crop door (ADR-230) carry it as they carry a formula the carve-out found. A display drawn as
// shapes has no prose line, so it is not found here (declared). Bounded by `vectorBudget`: past it, nothing and true.
func vectorMathsRuns(paths []drawnPath, consumed map[int]bool, carved []carvedFormula, runs []textRun, vis [4]float64) ([]textRun, bool) {
	var cand []drawnPath
	for i, p := range paths {
		if !p.filled || p.whiteFill || p.layerOff || p.artifact || p.patterned || consumed[i] {
			continue
		}
		cx, cy := (p.box[0]+p.box[2])/2, (p.box[1]+p.box[3])/2
		if cx < vis[0] || cx > vis[2] || cy < vis[1] || cy > vis[3] {
			continue // off what the page shows (exportvis.go: the crop box)
		}
		if c := p.clipBox; cx < c[0] || cx > c[2] || cy < c[1] || cy > c[3] {
			continue // clipped away (the clip in force; none is an unbounded box)
		}
		// Grouped as an untagged page's would be: the grouping door parts paths of different marked content, and a
		// tagged book's tags must not draw its formulas' edges for it (the instrument's labels are those tags).
		p.marked, p.mcid = false, -1
		inRegion := false
		for _, f := range carved {
			if cx >= f.box[0] && cx <= f.box[2] && cy >= f.box[1] && cy <= f.box[3] {
				inRegion = true
				break
			}
		}
		if !inRegion {
			cand = append(cand, p)
		}
	}
	if len(cand) == 0 {
		return nil, false
	}
	var strokes [][4]float64
	for _, p := range paths {
		if p.stroked && !p.curved && !p.layerOff && (p.box[2]-p.box[0] <= vectorStrokeThin || p.box[3]-p.box[1] <= vectorStrokeThin) {
			strokes = append(strokes, p.box)
		}
	}
	groups, over := groupDrawnPaths(cand)
	if over {
		return nil, false // a grouping that stopped at its budget is part of the page's drawings: nothing is read from it
	}
	var prose []textRun
	for _, r := range runs {
		// As the carve-out reads prose (`upright`): no artifact, turned, vertical, reversed or invisible run is a line a
		// formula stands on.
		if r.math == 0 && r.size > 0 && upright(r) && strings.TrimSpace(r.text) != "" {
			prose = append(prose, r)
		}
	}
	if len(prose) == 0 {
		return nil, false
	}
	spent := 0
	afford := func(n int) bool { spent += n; return spent <= vectorBudget }
	holdsProse := func(b [4]float64) bool {
		for _, r := range prose {
			cx, cy := r.x+r.width/2, r.y+0.25*r.size
			if cx > b[0] && cx < b[2] && cy > b[1] && cy < b[3] {
				return true
			}
		}
		return false
	}
	crossed := func(b [4]float64) bool {
		dx, dy := vectorStrokeInset*(b[2]-b[0]), vectorStrokeInset*(b[3]-b[1])
		in := [4]float64{b[0] + dx, b[1] + dy, b[2] - dx, b[3] - dy}
		for _, s := range strokes {
			if s[0] <= in[2] && s[2] >= in[0] && s[1] <= in[3] && s[3] >= in[1] {
				return true
			}
		}
		return false
	}
	hgap := func(a, b [4]float64) float64 { return math.Max(a[0]-b[2], b[0]-a[2]) }
	// line is the prose run a group stands on (-1 for none); out says the group is no part of a formula: it holds
	// prose, or a stroked line crosses it.
	line := make([]int, len(groups))
	outside := make([]bool, len(groups))
	for gi, g := range groups {
		line[gi] = -1
		if !afford(2*len(prose) + len(strokes)) {
			return nil, true
		}
		if outside[gi] = holdsProse(g.box) || crossed(g.box); outside[gi] {
			continue
		}
		cy := (g.box[1] + g.box[3]) / 2
		best := math.Inf(1)
		for ri, r := range prose {
			if cy < r.y-vectorBelowEm*r.size || cy > r.y+vectorAboveEm*r.size || g.box[3]-g.box[1] > vectorTallEm*r.size {
				continue
			}
			if d := hgap(g.box, [4]float64{r.x, r.y, r.x + r.width, r.y}); d < best {
				best, line[gi] = d, ri
			}
		}
	}
	// Grow formulas from the groups beside prose, along their lines, then take the parts above and below.
	taken := make([]bool, len(groups))
	type formula struct {
		box     [4]float64
		y, size float64
		anchor  int
		ops     int
		curved  bool
	}
	var out []formula
	order := make([]int, len(groups))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return groups[order[a]].box[0] < groups[order[b]].box[0] })
	proseBetween := func(a, b [4]float64, y, size float64) bool {
		lo, hi := math.Min(a[2], b[2]), math.Max(a[0], b[0])
		for _, r := range prose {
			if math.Abs(r.y-y) < vectorBelowEm*size && r.x+r.width > lo && r.x < hi {
				return true
			}
		}
		return false
	}
	for _, gi := range order {
		if taken[gi] || line[gi] < 0 {
			continue
		}
		r := prose[line[gi]]
		if hgap(groups[gi].box, [4]float64{r.x, r.y, r.x + r.width, r.y}) > vectorAnchorEm*r.size {
			continue
		}
		f := formula{box: groups[gi].box, y: r.y, size: r.size, anchor: line[gi]}
		take := func(g int) {
			for _, m := range groups[g].members {
				f.ops += cand[m].ops
				f.curved = f.curved || cand[m].curved
			}
		}
		take(gi)
		taken[gi] = true
		for grew := true; grew; {
			grew = false
			if !afford(len(order)) {
				return nil, true
			}
			for _, gj := range order {
				if taken[gj] {
					continue
				}
				b := groups[gj].box
				if outside[gj] || b[3]-b[1] > vectorTallEm*f.size || hgap(f.box, b) > mathReachEm*f.size {
					continue
				}
				cy := (b[1] + b[3]) / 2
				onLine := line[gj] >= 0 && math.Abs(prose[line[gj]].y-f.y) < vectorBelowEm*f.size
				near := cy >= f.y-vectorSinkEm*f.size && cy <= f.y+vectorRiseEm*f.size && line[gj] < 0
				if !afford(len(prose)) {
					return nil, true
				}
				if (onLine || near) && !proseBetween(f.box, b, f.y, f.size) {
					f.box = unionBox(f.box, b)
					take(gj)
					taken[gj], grew = true, true
				}
			}
		}
		if f.ops >= vectorMinOps && f.curved {
			out = append(out, f)
		}
	}
	vr := make([]textRun, 0, len(out))
	for k, f := range out {
		// As the carve-out's synthetic run (mathregion.go's rebuild): the run it stands beside, its glyphs taken away.
		sr := prose[f.anchor]
		sr.text, sr.x, sr.width, sr.y, sr.size = FormulaUnreadable, f.box[0], f.box[2]-f.box[0], f.y, f.size
		sr.glyphs, sr.kernAfter, sr.lead, sr.decoded, sr.bold, sr.italic = nil, 0, 0, true, false, false
		sr.codes = 1
		sr.math, sr.display, sr.mathBox, sr.vector = len(carved)+k+1, false, f.box, true
		vr = append(vr, sr)
	}
	return vr, false
}
