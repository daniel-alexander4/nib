package read

import (
	"sort"
	"strings"
	"unicode"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
)

// treeFormula is where a tree Formula element stands (its Place, fractions of the displayed page) and its /Alt, for the
// join that gives it its text (`withFormulas`).
type treeFormula struct {
	place [4]float64
	alt   string
	// glyphless says the element draws no glyphs: what it says is only its /Alt, kept where the page draws a formula
	// under its Place and never invented where it draws none (R5).
	glyphless bool
}

// treeBlocksWithFormulas reads the author's structure tree into model blocks, bucketed by the page each begins on; the
// box (fractions of the page) of each Figure, so it can be joined to the picture the page draws; and, for each formula
// it read, where it stands. at is `pdfops.ReadStructureJoined`'s: where each element's text begins in its parent's.
//
// An element's Text is its own marked content AND its kids' (`structview.go`), so a block-level element is emitted
// whole and not descended into; containers are descended. Declared: the tree route carries text and structure, and
// borrows style and links from the page's own paragraph with identical words (`withStyles`); a paragraph the page
// reads differently keeps plain text.
//
// A Formula element is a formula (PLAN-pdf-maths D7's tagged pin, grill T06): at block level a `Formula` block of one
// Math span, inside a paragraph-like parent a Math span among the parent's spans, cut out of the parent's words at the
// place the structure view says its glyphs stand (R1). Its span's text is left for `withFormulas`, which reads /Alt,
// else the page's region under it, and NEVER /ActualText (TeX Live's tagging writes the LaTeX source there).
func treeBlocksWithFormulas(t pdfops.StructureTree, at []int) (map[int][]docmodel.Block, map[*docmodel.Image][4]float64, map[*docmodel.Math]treeFormula) {
	out := map[int][]docmodel.Block{}
	boxes := map[*docmodel.Image][4]float64{}
	formulas := map[*docmodel.Math]treeFormula{}
	els := t.Elements
	std := func(e pdfops.StructureElement) string {
		if e.Standard != "" {
			return e.Standard
		}
		return e.Kind
	}
	emit := func(page int, b docmodel.Block) { out[page] = append(out[page], b) }
	formulaSpan := func(k int) docmodel.Span {
		m := &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseNotAsked}
		formulas[m] = treeFormula{place: [4]float64(els[k].Place), alt: strings.TrimSpace(els[k].Alt),
			glyphless: strings.TrimSpace(els[k].Text) == ""}
		return docmodel.Span{Math: m}
	}
	// formulasUnder are the outermost Formula elements below i in the tree's order — not those of a nested list when
	// i is a list item, whose words the item's own text does not hold.
	formulasUnder := func(i int, skipLists bool) []int {
		var found []int
		var rec func(j int)
		rec = func(j int) {
			for _, k := range els[j].Kids {
				if k < 0 || k >= len(els) {
					continue
				}
				switch std(els[k]) {
				case "Formula":
					found = append(found, k)
				case "L":
					if !skipLists {
						rec(k)
					}
				default:
					rec(k)
				}
			}
		}
		rec(i)
		return found
	}
	// offsetIn is where element k's text begins in element i's, an ancestor of it: the sum of each step's place in its
	// parent's text. -1 where a step adds no text, or i is not above k.
	offsetIn := func(k, i int) int {
		off := 0
		for j := k; j != i; j = els[j].Parent {
			if j < 0 || j >= len(els) || j >= len(at) || at[j] < 0 {
				return -1
			}
			off += at[j]
		}
		return off
	}
	// spansWith is c, words of element i, cut at its formulas: each Formula below i whose glyphs stand in c, in order, is
	// a Math span and the text between them plain spans. Where its glyphs stand is the structure view's answer, never a
	// search for them: a one-letter formula is found inside the first word holding its letter (R1). A formula with no
	// place in c stays in the prose, so the page's words and the tree's disagree and the page reads the proposal.
	spansWith := func(i int, c cutText, skipLists bool) []docmodel.Span {
		c = c.trimmed()
		if len(c.s) == 0 {
			return nil
		}
		var sp []docmodel.Span
		cur := 0
		for _, k := range formulasUnder(i, skipLists) {
			off, ft := offsetIn(k, i), els[k].Text
			body := strings.TrimSpace(ft) // its own white space is the prose's (R11)
			if off < 0 || body == "" {
				continue
			}
			p := c.find(off+len(ft)-len(strings.TrimLeftFunc(ft, unicode.IsSpace)), len(body))
			if p < cur {
				continue
			}
			if p > cur {
				sp = append(sp, docmodel.Span{Text: string(c.s[cur:p])})
			}
			sp = append(sp, formulaSpan(k))
			cur = p + len(body)
		}
		if cur < len(c.s) {
			sp = append(sp, docmodel.Span{Text: string(c.s[cur:])})
		}
		return sp
	}
	text := func(i int) []docmodel.Span { return spansWith(i, cutOf(els[i].Text, nil), false) }
	var walk func(i, listDepth int)
	var descendants func(i int, kind string, fn func(int))
	descendants = func(i int, kind string, fn func(int)) {
		for _, k := range els[i].Kids {
			if k < 0 || k >= len(els) {
				continue
			}
			if std(els[k]) == kind {
				fn(k)
			}
			descendants(k, kind, fn)
		}
	}
	// figuresIn emits the pictures an element's kids hold, after the element's own block: a Figure inside a P or a
	// Caption is not reached by a walk that emits such an element whole (/pending 941 #11).
	figuresIn := func(i int) {
		descendants(i, "Figure", func(k int) {
			im := &docmodel.Image{Alt: els[k].Alt}
			boxes[im] = [4]float64(els[k].Place)
			emit(els[k].Page, docmodel.Block{Kind: docmodel.Figure, Image: im})
		})
	}
	cellsOf := func(row int) []docmodel.Cell {
		var cells []docmodel.Cell
		for _, k := range els[row].Kids {
			c := els[k]
			if s := std(c); s != "TH" && s != "TD" {
				continue
			}
			cell := docmodel.Cell{ColSpan: max(c.ColSpan, 1), RowSpan: max(c.RowSpan, 1), Header: std(c) == "TH"}
			if sp := text(k); sp != nil {
				cell.Paragraphs = [][]docmodel.Span{sp}
			}
			cells = append(cells, cell)
		}
		return cells
	}
	table := func(i int) docmodel.Block {
		b := docmodel.Block{Kind: docmodel.Table}
		var rows func(j int)
		rows = func(j int) {
			for _, k := range els[j].Kids {
				switch std(els[k]) {
				case "TR":
					b.Rows = append(b.Rows, cellsOf(k))
				case "THead", "TBody", "TFoot":
					rows(k)
				}
			}
		}
		rows(i)
		for _, r := range b.Rows {
			if len(r) == 0 {
				break
			}
			allTH := true
			for _, c := range r {
				allTH = allTH && c.Header
			}
			if !allTH {
				break
			}
			b.HeaderRows++
		}
		return b
	}
	// tablesIn are the outermost Tables below a paragraph-like element i, each with the bytes its text takes in i's
	// (ADR-245): FrameMaker anchors a table in a Span of a P, and a walk that emits the P whole wrote the table as one
	// run-on paragraph. Nil when any of them has no place in i's text, or two overlap: the element is then read whole.
	tablesIn := func(i int) [][3]int {
		var found [][3]int
		var rec func(j int)
		rec = func(j int) {
			for _, k := range els[j].Kids {
				if k < 0 || k >= len(els) {
					continue
				}
				if std(els[k]) == "Table" {
					found = append(found, [3]int{k, offsetIn(k, i), offsetIn(k, i) + len(els[k].Text)})
					continue
				}
				rec(k)
			}
		}
		rec(i)
		end := 0
		for _, t := range found {
			if t[1] < end || t[2] > len(els[i].Text) {
				return nil
			}
			end = t[2]
		}
		return found
	}
	// textBetween is element i's words in bytes [from, to) of its text, cut at its formulas as `text` cuts them.
	textBetween := func(i, from, to int) []docmodel.Span {
		drop := make([]bool, len(els[i].Text))
		for b := range drop {
			drop[b] = b < from || b >= to
		}
		return spansWith(i, cutOf(els[i].Text, drop), false)
	}
	walk = func(i, listDepth int) {
		e := els[i]
		switch s := std(e); s {
		case "H", "H1", "H2", "H3", "H4", "H5", "H6":
			lvl := 1
			if len(s) == 2 {
				lvl = int(s[1] - '0')
			}
			if sp := text(i); sp != nil {
				emit(e.Page, docmodel.Block{Kind: docmodel.Heading, Level: lvl, Spans: sp})
			}
			figuresIn(i)
		case "LI":
			// The item's own words: its text less the lists nested in it, each cut where the structure view says it
			// stands, and less its label where the words begin with it.
			drop := make([]bool, len(e.Text))
			descendants(i, "L", func(k int) {
				if off := offsetIn(k, i); off >= 0 {
					for b := off; b < off+len(els[k].Text) && b < len(drop); b++ {
						drop[b] = true
					}
				}
			})
			marker := ""
			for _, k := range e.Kids {
				if std(els[k]) == "Lbl" {
					marker = strings.TrimSpace(els[k].Text)
				}
			}
			own := cutOf(e.Text, drop).trimmed()
			if marker != "" && strings.HasPrefix(string(own.s), marker) {
				own = cutText{s: own.s[len(marker):], src: own.src[len(marker):]}
			}
			if own = own.trimmed(); len(own.s) > 0 || marker != "" {
				sp := spansWith(i, own, true)
				if sp == nil {
					sp = []docmodel.Span{{Text: string(own.s)}}
				}
				emit(e.Page, docmodel.Block{Kind: docmodel.ListItem, Level: max(listDepth, 1), Marker: marker, List: i, Spans: sp})
			}
			for _, k := range e.Kids {
				walkNested(els, k, std, func(j int) { walk(j, max(listDepth, 1)) })
			}
		case "L":
			for _, k := range e.Kids {
				walk(k, listDepth+1)
			}
		case "Table":
			emit(e.Page, table(i))
		case "Figure":
			im := &docmodel.Image{Alt: e.Alt}
			boxes[im] = [4]float64(e.Place)
			emit(e.Page, docmodel.Block{Kind: docmodel.Figure, Image: im})
		case "Formula":
			// A formula standing where a block does: a display. One with no glyphs and no /Alt draws nothing to read.
			if strings.TrimSpace(e.Text) != "" || strings.TrimSpace(e.Alt) != "" {
				emit(e.Page, docmodel.Block{Kind: docmodel.Formula, Spans: []docmodel.Span{formulaSpan(i)}})
			}
		case "P", "Caption", "BlockQuote", "Quote", "Code", "Note", "BibEntry", "Reference", "Span", "Link", "Lbl", "LBody", "TOCI", "Form", "Annot":
			if ts := tablesIn(i); len(ts) > 0 {
				cur := 0
				for _, t := range ts {
					if sp := textBetween(i, cur, t[1]); sp != nil {
						emit(e.Page, docmodel.Block{Kind: docmodel.Paragraph, Spans: sp})
					}
					emit(els[t[0]].Page, table(t[0]))
					cur = t[2]
				}
				if sp := textBetween(i, cur, len(e.Text)); sp != nil {
					emit(e.Page, docmodel.Block{Kind: docmodel.Paragraph, Spans: sp})
				}
			} else if sp := text(i); sp != nil {
				emit(e.Page, docmodel.Block{Kind: docmodel.Paragraph, Spans: sp})
			}
			figuresIn(i)
		default:
			if len(e.Kids) == 0 {
				if sp := text(i); sp != nil {
					emit(e.Page, docmodel.Block{Kind: docmodel.Paragraph, Spans: sp})
				}
				return
			}
			for _, k := range e.Kids {
				walk(k, listDepth)
			}
		}
	}
	for i, e := range els {
		if e.Parent == -1 {
			walk(i, 0)
		}
	}
	return out, boxes, formulas
}

// walkNested calls fn for every L at or below k that is not inside another L found first (an LI's nested lists).
func walkNested(els []pdfops.StructureElement, k int, std func(pdfops.StructureElement) string, fn func(int)) {
	if k < 0 || k >= len(els) {
		return
	}
	if std(els[k]) == "L" {
		fn(k)
		return
	}
	for _, c := range els[k].Kids {
		walkNested(els, c, std, fn)
	}
}

// cutText is an element's text with some of its bytes left out, and where each byte left in stands in the element's
// text — so a formula placed in the element's text is found in what is left of it.
type cutText struct {
	s   []byte
	src []int
}

// cutOf is text less the bytes drop marks (none where drop is nil).
func cutOf(text string, drop []bool) cutText {
	c := cutText{s: make([]byte, 0, len(text)), src: make([]int, 0, len(text))}
	for b := 0; b < len(text); b++ {
		if b < len(drop) && drop[b] {
			continue
		}
		c.s, c.src = append(c.s, text[b]), append(c.src, b)
	}
	return c
}

// trimmed is c less white space at its two ends.
func (c cutText) trimmed() cutText {
	lead := len(c.s) - len(strings.TrimLeftFunc(string(c.s), unicode.IsSpace))
	end := len(strings.TrimRightFunc(string(c.s), unicode.IsSpace))
	if end < lead {
		end = lead
	}
	return cutText{s: c.s[lead:end], src: c.src[lead:end]}
}

// find is where in c the element's bytes [from, from+n) stand, all of them and unbroken, or -1.
func (c cutText) find(from, n int) int {
	p := sort.SearchInts(c.src, from)
	if n <= 0 || p+n > len(c.src) || c.src[p] != from || c.src[p+n-1] != from+n-1 {
		return -1
	}
	return p
}
