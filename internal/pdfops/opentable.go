package pdfops

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Open tables (ADR-268): a table ruled across and not down, as books and papers set them — a rule over the header, one
// under it, one at the foot, and perhaps one between rows — whose columns are the gaps its text leaves. `ruledGrids`
// wants rules both ways (ADR-121) and reads none of these. Found for the EXPORT only (`readPageExportLayout`): the
// tagging proposer still proposes ruled grids alone.
//
// Everything here refuses. What it refuses stays paragraphs, every word of it written, as before.

const (
	// openMaxRules bounds the horizontal rules of a page this is asked of: past it the page is a drawing.
	openMaxRules = 200
	// openMinRows is the fewest rows, the header included, where no rule parts the rows.
	openMinRows = 3
	// openMaxHead is the most lines a header's cells may take.
	openMaxHead = 3
	// openGapEm is the least gap between two columns, in ems. A space is a quarter to a third of an em, and a justified
	// line's rarely passes a half.
	openGapEm = 0.5
	// openSlop is how far apart the ends of one table's rules may be, and how far its text may pass them, in points.
	openSlop = 1.5
	// openRuleMerge is the distance under which two rules are one: a double rule, or a thick one drawn in parts.
	openRuleMerge = 4.0
	// openProseWords is the most words a cell's line holds, on average down a column: past it the columns are columns
	// of prose, which is read down and not across.
	openProseWords = 8
	// openScript is the share of a line's size under which a run is a script set on it and not a line of its own.
	openScript = 0.85
	// openLineEm is how far apart two baselines are at the least, in ems, to be two lines; a script's reach is under it.
	openLineEm = 0.45
	// openNearEm is how near another line may stand to a table's outer rule before it is asked whether the table goes on.
	openNearEm = 1.6
	// openTogether is how many columns every line of a stretch has to reach for the lines to be rows.
	openTogether = 3
	// openUpright is the share of the table's height a rule drawn down it has to run to be a column's side and not a cell's.
	openUpright = 0.85
)

type openCell struct {
	x0, x1 float64
	words  int
	text   string
}

// openRow is one line of text across the table, in cells.
type openRow struct {
	y, size float64
	cells   []openCell
}

// openBand is what stands between two of a table's rules.
type openBand struct {
	rows []openRow
	// bad says the stretch is no part of a table: text through its side, turned text, a run that spans cells and
	// cannot be cut.
	bad bool
	// past says what was bad was text running past the side: prose, which a table stands over and does not go on into.
	past bool
}

// openPieces cuts a run at every gap wide enough to part two cells: TeX and others show a whole row as one run. It
// answers false where the run holds such a gap and cannot be cut — a formula read across two cells, text that does not
// rebuild from its glyphs.
func openPieces(r textRun) ([]textRun, bool) {
	if r.math != 0 {
		return []textRun{r}, r.mathGap < openGapEm*r.size
	}
	blank := func(g runGlyph) bool { return g.decoded && strings.TrimSpace(g.text) == "" }
	taken, before := map[int]bool{}, map[int]bool{}
	pos, end, last := r.x, r.x, -1
	for i, g := range r.glyphs {
		pos += g.kern
		x := pos
		pos += g.advance
		if blank(g) {
			continue
		}
		if last >= 0 && x-end >= openGapEm*r.size {
			before[i] = true
			for k := last + 1; k < i; k++ {
				taken[k] = true
			}
		}
		last, end = i, pos
	}
	if len(before) == 0 {
		return []textRun{r}, true
	}
	if !glyphsRebuild(r) {
		return nil, false
	}
	return runParts(r, taken, before), true
}

// openGrids is the open tables of a page, as grids for the grouping door, and the page's runs with those a table holds
// cut at its columns. A grid `ruledGrids` reads is left to it. consumed is the paths already read as part of a formula.
func openGrids(runs []textRun, shapes []pageShape, paths []drawnPath, consumed map[int]bool, images []drawnImage) ([]ruledGrid, []textRun) {
	h, v := rulesOf(shapes)
	if len(h) < 3 || len(h) > openMaxRules {
		return nil, runs
	}
	sort.SliceStable(h, func(i, j int) bool { return h[i].at > h[j].at })
	ruled, _ := ruledGrids(shapes)
	used := make([]bool, len(h))
	var out []ruledGrid
	for i := range h {
		if used[i] {
			continue
		}
		fam := []rule{h[i]}
		for j := i + 1; j < len(h); j++ {
			if used[j] || math.Abs(h[j].from-h[i].from) > openSlop || math.Abs(h[j].to-h[i].to) > openSlop {
				continue
			}
			used[j] = true
			if fam[len(fam)-1].at-h[j].at > openRuleMerge {
				fam = append(fam, h[j])
			}
		}
		if len(fam) < 3 {
			continue
		}
		bands := make([]openBand, len(fam)-1)
		for b := range bands {
			bands[b] = openBandOf(runs, fam[b], fam[b+1])
		}
		for a := 0; a+2 < len(fam); {
			best, next := ruledGrid{}, a+1
			for b := a + 2; b < len(fam); b++ {
				g, more := openGridOf(bands[a:b], fam[a:b+1])
				if g.xs != nil {
					best, next = g, b
				}
				if !more {
					break
				}
			}
			if best.xs != nil && !openGoesOn(runs, fam, bands, a, next) && openUprights(v, best) &&
				!openDrawn(paths, consumed, images, shapes, best.frame()) && !overlapsGrid(ruled, best.frame()) {
				out = append(out, best)
			}
			a = next
		}
	}
	// Two that overlap are neither's.
	var kept []ruledGrid
	for i, g := range out {
		if !overlapsGrid(out[:i], g.frame()) && !overlapsGrid(out[i+1:], g.frame()) {
			kept = append(kept, g)
		}
	}
	if len(kept) == 0 {
		return nil, runs
	}
	var cut []textRun
	for _, r := range runs {
		b := runBox(r)
		in := false
		for _, g := range kept {
			in = in || inBox(g.frame(), (b[0]+b[2])/2, (b[1]+b[3])/2)
		}
		if pieces, ok := openPieces(r); in && ok {
			cut = append(cut, pieces...)
			continue
		}
		cut = append(cut, r)
	}
	return kept, cut
}

func overlapsGrid(grids []ruledGrid, f [4]float64) bool {
	for _, g := range grids {
		if boxesOverlap(g.frame(), f) {
			return true
		}
	}
	return false
}

// openBandOf reads the text between two rules in rows of cells.
func openBandOf(runs []textRun, top, bottom rule) openBand {
	var in []textRun
	for _, r := range runs {
		b := runBox(r)
		cy := (b[1] + b[3]) / 2
		if !joinsALine(r) || cy >= top.at || cy <= bottom.at || b[2] <= top.from || b[0] >= top.to {
			continue
		}
		pieces, ok := openPieces(r)
		if !ok {
			return openBand{bad: true}
		}
		for _, p := range pieces {
			b := runBox(p)
			if b[2] <= top.from || b[0] >= top.to {
				continue
			}
			if b[0] < top.from-openSlop || b[2] > top.to+openSlop {
				return openBand{bad: true, past: true}
			}
			if p.rotated || p.vertical {
				return openBand{bad: true}
			}
			in = append(in, p)
		}
	}
	rows := openRowsOf(in)
	// A formula that stands over the baselines of two rows was read across them.
	for _, r := range in {
		n := 0
		for _, w := range rows {
			if r.math != 0 && w.y > r.mathBox[1] && w.y < r.mathBox[3] {
				n++
			}
		}
		if n > 1 {
			return openBand{bad: true}
		}
	}
	return openBand{rows: rows}
}

// openRowsOf sets runs in rows, top to bottom, and each row's in cells. A run much smaller than the text round it is a
// script, and belongs to the nearest line.
func openRowsOf(in []textRun) []openRow {
	size := 0.0
	for _, r := range in {
		size = math.Max(size, r.size)
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].y > in[j].y })
	var lines [][]textRun
	var small []textRun
	for _, r := range in {
		if n := len(lines); r.size < openScript*size {
			small = append(small, r)
		} else if n > 0 && lines[n-1][0].y-r.y <= openLineEm*size {
			lines[n-1] = append(lines[n-1], r)
		} else {
			lines = append(lines, []textRun{r})
		}
	}
	for _, r := range small {
		best, d := -1, 0.7*size
		for k := range lines {
			if e := math.Abs(lines[k][0].y - r.y); e < d {
				best, d = k, e
			}
		}
		if best < 0 {
			lines = append(lines, []textRun{r})
			continue
		}
		lines[best] = append(lines[best], r)
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i][0].y > lines[j][0].y })
	var rows []openRow
	for _, rs := range lines {
		row := openRow{y: rs[0].y}
		for _, r := range rs {
			row.size = math.Max(row.size, r.size)
		}
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].x < rs[j].x })
		for _, r := range rs {
			b := runBox(r)
			c := openCell{b[0], b[2], len(strings.Fields(r.text)), r.text}
			if n := len(row.cells); n > 0 && b[0]-row.cells[n-1].x1 < openGapEm*row.size {
				l := &row.cells[n-1]
				if b[0]-l.x1 < 0.15*row.size {
					c.words-- // the word goes on
				} else {
					l.text += " "
				}
				l.x1, l.words, l.text = math.Max(l.x1, b[2]), l.words+c.words, l.text+r.text
				continue
			}
			row.cells = append(row.cells, c)
		}
		rows = append(rows, row)
	}
	return rows
}

// openColumns is the stretches cells fill between them: two are one where no gap of a column's width parts them in
// every row.
func openColumns(cells []openCell, size float64) []openCell {
	cells = append([]openCell(nil), cells...)
	sort.SliceStable(cells, func(i, j int) bool { return cells[i].x0 < cells[j].x0 })
	var cols []openCell
	for _, c := range cells {
		if n := len(cols); n > 0 && c.x0-cols[n-1].x1 < openGapEm*size {
			cols[n-1].x1 = math.Max(cols[n-1].x1, c.x1)
			continue
		}
		cols = append(cols, openCell{x0: c.x0, x1: c.x1})
	}
	return cols
}

// openGridOf reads the stretch its rules part as a table: the first band its header, the rest its rows. more says a
// stretch reaching further down could still be one.
func openGridOf(bands []openBand, rules []rule) (g ruledGrid, more bool) {
	for _, b := range bands {
		if b.bad {
			return ruledGrid{}, false
		}
	}
	head := bands[0].rows
	if len(head) == 0 || len(head) > openMaxHead {
		return ruledGrid{}, false
	}
	var cells []openCell
	var body []openRow
	size := 0.0
	for _, b := range bands[1:] {
		for _, r := range b.rows {
			size = math.Max(size, r.size)
			body, cells = append(body, r), append(cells, r.cells...)
		}
	}
	// A longer stretch only adds cells, so columns that have run together stay so.
	cols := openColumns(cells, size)
	if len(body) > 0 && len(cols) < 2 {
		return ruledGrid{}, false
	}
	words, lines, wraps := make([]int, len(cols)), make([]int, len(cols)), make([]bool, len(cols))
	for _, c := range cells {
		j := openColumnOf(cols, c)
		words[j] += c.words
		lines[j]++
		wraps[j] = wraps[j] || len(strings.Fields(c.text)) > 1
	}
	for j := range cols {
		if words[j] > openProseWords*lines[j] {
			return ruledGrid{}, false
		}
	}
	// Between each pair of rules, the columns in which a line ends where the next line's first word would still have
	// fitted. In two columns at once, the lines are rows of their own; in one, a line its writer broke. So are lines that
	// each reach three columns: cells seldom wrap together. A column of single words shows no line that was ever wrapped.
	stacked, thin := false, false
	for _, b := range bands[1:] {
		of, together := make([][]openCell, len(cols)), len(b.rows) > 1
		for _, r := range b.rows {
			together = together && openReach(cols, r) >= openTogether
			for _, c := range r.cells {
				j := openColumnOf(cols, c)
				of[j] = append(of[j], c)
			}
		}
		filled, broken := 0, 0
		for j, cs := range of {
			if len(cs) > 0 {
				filled++
			}
			for n := 1; n < len(cs); n++ {
				if !wraps[j] || openBroken(cs[n-1], cs[n], cols[j].x1-cols[j].x0) {
					broken++
					break
				}
			}
		}
		thin, stacked = thin || filled < 2, stacked || together || broken > 1
	}
	if !stacked && len(rules) > 3 {
		if thin {
			return ruledGrid{}, true
		}
		for _, r := range rules {
			g.ys = append(g.ys, r.at)
		}
	} else {
		if len(body) < openMinRows-1 {
			return ruledGrid{}, true
		}
		g.ys = []float64{rules[0].at, rules[1].at}
		for i, r := range body {
			if openReach(cols, r) < 2 {
				return ruledGrid{}, true
			}
			if i > 0 {
				a := body[i-1]
				if a.y-r.y < math.Min(a.size, r.size) {
					return ruledGrid{}, true // cells set at different heights: no row can be told
				}
				g.ys = append(g.ys, (a.y-descentEm*a.size+r.y+ascentEm*r.size)/2)
			}
		}
		g.ys = append(g.ys, rules[len(rules)-1].at)
	}
	// The header: one cell to a column in order, or each over one column alone.
	var hc []openCell
	for _, r := range head {
		hc = append(hc, r.cells...)
	}
	hs := openColumns(hc, 0)
	if 2*len(hs) < len(cols) || len(hs) > len(cols) {
		return ruledGrid{}, true
	}
	for i, c := range hs {
		k := i
		if len(hs) != len(cols) {
			if k = openColumnUnder(cols, c); k < 0 {
				return ruledGrid{}, true
			}
		}
		cols[k].x0, cols[k].x1 = math.Min(cols[k].x0, c.x0), math.Max(cols[k].x1, c.x1)
	}
	g.xs = []float64{rules[0].from}
	for i := 1; i < len(cols); i++ {
		if cols[i].x0 <= cols[i-1].x1 {
			return ruledGrid{}, true
		}
		g.xs = append(g.xs, (cols[i-1].x1+cols[i].x0)/2)
	}
	g.xs = append(g.xs, rules[0].to)
	return g, true
}

// openColumnOf is the column a cell it was made from stands in.
func openColumnOf(cols []openCell, c openCell) int {
	for j := range cols {
		if c.x1 <= cols[j].x1 {
			return j
		}
	}
	return len(cols) - 1
}

// openReach is how many columns a row holds text in. A wide space parts two cells of one column, as a typewriter face's
// does, so the cells are not the count.
func openReach(cols []openCell, r openRow) int {
	in := map[int]bool{}
	for _, c := range r.cells {
		in[openColumnOf(cols, c)] = true
	}
	return len(in)
}

// openColumnUnder is the one column a header's cell stands over, or -1.
func openColumnUnder(cols []openCell, c openCell) int {
	k := -1
	for j := range cols {
		if c.x0 < cols[j].x1 && c.x1 > cols[j].x0 {
			if k >= 0 {
				return -1
			}
			k = j
		}
	}
	return k
}

// openBroken says a cell's line ended before it had to: both lines figures, or a next word that would have fitted.
func openBroken(a, b openCell, width float64) bool {
	figure := func(s string) bool {
		letters, digits := 0, 0
		for _, r := range s {
			if unicode.IsLetter(r) {
				letters++
			} else if unicode.IsDigit(r) {
				digits++
			}
		}
		return letters == 0 || digits > 0 && len(strings.Fields(s)) == 1
	}
	if figure(a.text) && figure(b.text) {
		return true
	}
	words := strings.Fields(b.text)
	if len(words) == 0 {
		return false
	}
	all := len([]rune(strings.TrimSpace(b.text)))
	first := (b.x1 - b.x0) * float64(len([]rune(words[0]))+1) / float64(all)
	return a.x1-a.x0+first < width
}

// openGoesOn says the table read from rule a to rule b is part of a larger one: the next stretch of the same rules cannot
// be read, or holds text side by side, or one line set as close as a row; or the line over its top rule is set in cells, a header
// with no rule above it.
func openGoesOn(runs []textRun, fam []rule, bands []openBand, a, b int) bool {
	on := func(band openBand, height float64) bool {
		var cells []openCell
		size := 0.0
		for _, r := range band.rows {
			cells, size = append(cells, r.cells...), math.Max(size, r.size)
		}
		return band.bad && !band.past || len(openColumns(cells, size)) > 1 || len(band.rows) > 0 && height < 2.5*size
	}
	if a > 0 && on(bands[a-1], fam[a-1].at-fam[a].at) || b < len(bands) && on(bands[b], fam[b].at-fam[b+1].at) {
		return true
	}
	size := 0.0
	for _, r := range bands[a].rows {
		size = math.Max(size, r.size)
	}
	over := fam[a]
	over.at += openNearEm * size
	for _, r := range openBandOf(runs, over, fam[a]).rows {
		if len(r.cells) > 1 {
			return true
		}
	}
	return false
}

// openUprights says every rule drawn down the table runs its height: a shorter one is a cell's side, in a table whose
// cells its text does not say.
func openUprights(v []rule, g ruledGrid) bool {
	f := g.frame()
	ran := map[float64]float64{}
	for _, r := range v {
		n := math.Min(r.to, f[3]) - math.Max(r.from, f[1])
		if r.at >= f[0]-openSlop && r.at <= f[2]+openSlop && n > ruleMax {
			ran[r.at] += n
		}
	}
	for _, n := range ran {
		if n < openUpright*(f[3]-f[1]) {
			return false
		}
	}
	return true
}

// openDrawn says something other than rules and grounds is drawn in the stretch: a plot and its legend also stand
// between rules.
func openDrawn(paths []drawnPath, consumed map[int]bool, images []drawnImage, shapes []pageShape, f [4]float64) bool {
	shaped := map[int]bool{}
	for _, s := range shapes {
		shaped[s.path] = true
	}
	for i, p := range paths {
		if consumed[i] || p.layerOff || !boxesOverlap(p.box, f) {
			continue
		}
		if p.curved || (p.rects == 0 || !shaped[i]) && p.box[2]-p.box[0] > ruleMax && p.box[3]-p.box[1] > ruleMax {
			return true
		}
	}
	for _, im := range images {
		if boxesOverlap(im.box, f) {
			return true
		}
	}
	return false
}
