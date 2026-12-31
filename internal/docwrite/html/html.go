// Package html writes the document model as one self-contained HTML file (PLAN-import-export P02.S04, ADR-193): no
// script, no outside reference, a Content-Security-Policy that allows nothing but inline style and `data:` pictures, and
// every value through `html.EscapeString` — the one door for HTML syntax (Y9). It imports the model and no PDF reader.
package html

import (
	"context"
	"encoding/base64"
	stdhtml "html"
	"math"
	"strconv"
	"strings"

	"nib/internal/docmodel"
	"nib/internal/docwrite/xmlw"
)

const style = `body{font-family:system-ui,sans-serif;line-height:1.5;max-width:50rem;margin:2rem auto;padding:0 1rem}` +
	`table{border-collapse:collapse}td,th{border:1px solid #888;padding:.25rem .5rem;vertical-align:top}img{max-width:100%;height:auto}` +
	FormulaStyle

// FormulaStyle centres a display formula's paragraph, as Word's and OpenDocument's Formula style does; the web page and
// the e-book both carry it.
const FormulaStyle = `p.formula{text-align:center}svg.formula{max-width:100%;height:auto;overflow:hidden}`

func esc(s string) string { return stdhtml.EscapeString(docmodel.Clean(s)) }

func dirAttr(d string) string {
	if d == "rtl" {
		return ` dir="rtl"`
	}
	return ""
}

// Picture is a picture the XHTML body names by file, so a package can carry it as a member instead of a `data:` URL.
type Picture struct {
	Name string // "images/img-N.ext", fixed and never derived from the PDF (Y9)
	MIME string
	Data []byte
}

// Heading is one heading of the XHTML body: its id in the body, its level and its text as one line.
type Heading struct {
	ID    string
	Level int
	Text  string
}

// wholeXHTML is the model's body as well-formed XML — the same blocks, escapes and link allowlist as Write, through the same
// code — for a package that wraps it (EPUB, P03.S03): void elements self-close, each heading carries an id (`h-N`) for a
// table of contents, and a picture is a separate member (`images/img-N.ext`) the body refers to.
func wholeXHTML(ctx context.Context, doc docmodel.Document) (body string, pics []Picture, heads []Heading, err error) {
	r := &render{xhtml: true}
	if err := r.blocks(ctx, doc.Blocks); err != nil {
		return "", nil, nil, err
	}
	return r.glyphDefs() + r.b.String(), r.pics, r.heads, nil
}

// Part is one content document of a book cut at its chapters (ADR-265): its body, with the outlines its own formulas
// draw ahead of it (a `<use>` reaches only into its own document in the readers that matter), and the headings it holds.
type Part struct {
	Body  string
	Heads []Heading
}

// ChapterBytes is the size past which a part is ended at the next block a list does not continue, chapter or not:
// older reading systems (Adobe's RMSDK, early Kindle conversion) refuse or slow on a content document much past 300 KB.
const ChapterBytes = 256 << 10

// ChapterLevel is the level a book is cut at: the shallowest heading level that occurs at least twice, so a title set
// once above the chapters cuts nothing on its own; 0 when no level repeats, and the book is cut by size alone.
func ChapterLevel(bs []docmodel.Block) int {
	var n [7]int
	for _, b := range bs {
		if b.Kind == docmodel.Heading {
			n[headingLevel(b)]++
		}
	}
	for l := 1; l <= 6; l++ {
		if n[l] >= 2 {
			return l
		}
	}
	return 0
}

func headingLevel(b docmodel.Block) int { return min(max(b.Level, 1), 6) }

// XHTMLParts is XHTML cut into parts (ADR-265), with the contents each part holds. Where the document's bookmarks can
// be followed (`outlinePlan`) they decide both: a part begins at each bookmark of the shallowest level that has two,
// and the contents are the bookmarks, each pointing at the heading on its page that its title names, else at the
// page's first block (a `p-N` anchor written ahead of it). Otherwise the headings decide (`headingPlan`). Either way a
// part also ends at the first block past maxBytes that neither continues a list nor follows a heading, so no heading is
// left at the foot of a file. Joined, the parts' bodies are wholeXHTML's body less the glyph outlines and the anchors, byte
// for byte: a run of list items is rendered as one unit, and every other block closes the lists before it already.
// Heading ids stay `h-N` across the whole book and pictures `images/img-N`, so nothing names a part but the part list.
func XHTMLParts(ctx context.Context, doc docmodel.Document, maxBytes int) ([]Part, []Picture, error) {
	pl, ok := outlinePlan(doc)
	if !ok {
		pl = headingPlan(doc.Blocks)
	}
	r := &render{xhtml: true}
	var parts []Part
	var heads []Heading
	onlyHeads, afterHead := true, false
	cut := func() {
		if r.b.Len() > 0 {
			parts = append(parts, Part{Body: r.glyphDefs() + r.b.String(), Heads: heads})
		}
		r.b.Reset()
		r.glyphs, r.glyphList, r.glyphBytes = nil, nil, 0
		heads, onlyHeads = nil, true
	}
	bs := doc.Blocks
	for i := 0; i < len(bs); {
		j := i + 1
		if bs[i].Kind == docmodel.ListItem {
			for j < len(bs) && bs[j].Kind == docmodel.ListItem {
				j++
			}
		}
		head := bs[i].Kind == docmodel.Heading
		starts := false
		for k := i; k < j; k++ {
			starts = starts || pl.starts[k]
		}
		if r.b.Len() > 0 && (starts && !(pl.keepHeads && onlyHeads) || r.b.Len()+r.glyphBytes >= maxBytes && !afterHead) {
			cut()
		}
		written := map[string]bool{}
		for k := i; k < j; k++ {
			if id := pl.anchors[k]; id != "" && !written[id] {
				r.b.WriteString(`<div id="` + id + `"></div>` + "\n")
				written[id] = true
			}
			heads = append(heads, pl.entries[k]...)
		}
		if err := r.blocks(ctx, bs[i:j]); err != nil {
			return nil, nil, err
		}
		if !head && r.b.Len() > 0 {
			onlyHeads = false
		}
		afterHead = head
		i = j
	}
	cut()
	return parts, r.pics, nil
}

// plan is where a book is cut and what its contents name, by block index.
type plan struct {
	starts  map[int]bool      // a part begins at this block
	entries map[int][]Heading // the contents entries that point at this block, in order
	anchors map[int]string    // an id written ahead of this block, for an entry no heading names
	// keepHeads keeps a part that so far holds only headings open across a start ("Part One" with its first chapter):
	// the headings' rule, where a part title is a heading of its own; bookmarks name a page, not a heading.
	keepHeads bool
}

// headingIDs is each heading block's id as `render` will write it (`h-N`, counted over the whole document).
func headingIDs(bs []docmodel.Block) map[int]string {
	ids := map[int]string{}
	for i, b := range bs {
		if b.Kind == docmodel.Heading {
			ids[i] = "h-" + strconv.Itoa(len(ids)+1)
		}
	}
	return ids
}

// headingPlan cuts at each heading at or above `ChapterLevel` and lists every heading.
func headingPlan(bs []docmodel.Block) plan {
	level := ChapterLevel(bs)
	pl := plan{starts: map[int]bool{}, entries: map[int][]Heading{}, keepHeads: true}
	ids := headingIDs(bs)
	for i, b := range bs {
		if b.Kind != docmodel.Heading {
			continue
		}
		pl.entries[i] = []Heading{{ID: ids[i], Level: headingLevel(b), Text: plainLine(b.Spans)}}
		if level > 0 && headingLevel(b) <= level {
			pl.starts[i] = true
		}
	}
	return pl
}

// outlinePlan follows the document's bookmarks, or answers false when they cannot be followed: fewer than two, no level
// with two, a page out of order (a bookmark list is not a reading order then), or none landing on a written block.
func outlinePlan(doc docmodel.Document) (plan, bool) {
	o, bs := doc.Meta.Outline, doc.Blocks
	if len(o) < 2 || len(bs) == 0 {
		return plan{}, false
	}
	count := map[int]int{}
	for i, e := range o {
		if e.Page < 1 || i > 0 && e.Page < o[i-1].Page || e.Level < 0 {
			return plan{}, false
		}
		count[e.Level]++
	}
	cutAt := -1
	for l := 0; l <= len(o); l++ {
		if count[l] >= 2 {
			cutAt = l
			break
		}
	}
	if cutAt < 0 {
		return plan{}, false
	}
	ids := headingIDs(bs)
	pl := plan{starts: map[int]bool{}, entries: map[int][]Heading{}, anchors: map[int]string{}}
	used := map[int]bool{}
	at, landed := 0, 0
	for _, e := range o {
		title := docmodel.OneLine(e.Title)
		for at < len(bs) && bs[at].Page < e.Page {
			at++
		}
		if at == len(bs) {
			break
		}
		target, id := at, ""
		for k := at; k < len(bs) && bs[k].Page == bs[at].Page; k++ {
			if bs[k].Kind == docmodel.Heading && !used[k] && names(title, plainLine(bs[k].Spans)) {
				target, id = k, ids[k]
				used[k] = true
				break
			}
		}
		if id == "" {
			id = "p-" + strconv.Itoa(bs[at].Page)
			pl.anchors[at] = id
		}
		if title == "" {
			title = "Section " + strconv.Itoa(landed+1)
		}
		pl.entries[target] = append(pl.entries[target], Heading{ID: id, Level: min(e.Level-cutAt+1, 6), Text: title})
		if e.Level <= cutAt {
			pl.starts[target] = true
		}
		landed++
	}
	return pl, landed > 0
}

// names says a bookmark's title and a heading's text are the same words, one holding the other ("1. Lines" and
// "Lines"), compared without case or the spaces between.
func names(title, heading string) bool {
	t, h := strings.ToLower(strings.Join(strings.Fields(title), "")), strings.ToLower(strings.Join(strings.Fields(heading), ""))
	return t != "" && h != "" && (strings.Contains(t, h) || strings.Contains(h, t))
}

// render holds one pass: the output, and in XHTML mode the pictures and headings it met.
type render struct {
	b     strings.Builder
	xhtml bool
	pics  []Picture
	heads []Heading
	// glyphs are the outlines the document's formulas draw, each once: its path → its place in glyphList.
	glyphs    map[string]int
	glyphList []string
	// glyphBytes is about what glyphDefs will write for glyphList, so a part's size counts its outlines (ADR-265).
	glyphBytes int
}

func (r *render) void(tag string) string {
	if r.xhtml {
		return "<" + tag + "/>"
	}
	return "<" + tag + ">"
}

// Write is the document as HTML5.
func Write(ctx context.Context, doc docmodel.Document) ([]byte, error) {
	title := xmlw.Title(doc.Meta)
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"" + esc(xmlw.LangTag(doc.Meta.Lang)) + "\"" + dirAttr(doc.Meta.Dir) + ">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\">\n")
	b.WriteString("<meta name=\"generator\" content=\"Nib\">\n")
	if a := docmodel.OneLine(doc.Meta.Author); a != "" {
		b.WriteString("<meta name=\"author\" content=\"" + esc(a) + "\">\n")
	}
	b.WriteString("<title>" + esc(title) + "</title>\n<style>" + style + "</style>\n</head>\n<body>\n")
	r := &render{}
	if err := r.blocks(ctx, doc.Blocks); err != nil {
		return nil, err
	}
	if r.b.Len() == 0 {
		return nil, nil // nothing to write: the route answers "empty" for every format alike
	}
	b.WriteString(r.glyphDefs())
	b.WriteString(r.b.String())
	b.WriteString("</body>\n</html>\n")
	return []byte(b.String()), nil
}

// spans is a paragraph's runs. A formula is its picture where the crop door cut one (PLAN-pdf-maths D6/D7, P02.S02b) —
// an `<img>` inside the paragraph, never a `<figure>`, its alt the formula's linear text — and otherwise its linear text
// through `esc` like any text, inside `<span class="formula">` so a reader and a style sheet can tell it from the words
// around it.
func (r *render) spans(sp []docmodel.Span) string {
	var b strings.Builder
	for _, s := range sp {
		t := esc(s.Text)
		if t == "" {
			continue
		}
		switch {
		case pictured(s):
			t = r.formulaImg(s.Math, esc(docmodel.OneLine(s.Text)), false)
		case s.Math != nil:
			t = `<span class="formula">` + t + `</span>`
		}
		if s.Bold {
			t = "<strong>" + t + "</strong>"
		}
		if s.Italic {
			t = "<em>" + t + "</em>"
		}
		if s.Link != "" && xmlw.SafeLink(s.Link) {
			t = "<a href=\"" + esc(s.Link) + "\" rel=\"noopener noreferrer\">" + t + "</a>"
		}
		b.WriteString(t)
	}
	return b.String()
}

func (r *render) blocks(ctx context.Context, bs []docmodel.Block) error {
	b := &r.b
	// A list nested in a list sits INSIDE the parent's open <li> (a <ul> holds only <li>), so an item's <li> is left open
	// until the next item at its depth or a shallower one closes it.
	type level struct {
		tag    string
		liOpen bool
	}
	var open []level
	closeTo := func(n int) {
		for len(open) > n {
			l := open[len(open)-1]
			if l.liOpen {
				b.WriteString("</li>\n")
			}
			b.WriteString("</" + l.tag + ">\n")
			open = open[:len(open)-1]
		}
	}
	for _, blk := range bs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if blk.Kind != docmodel.ListItem {
			closeTo(0)
		}
		switch blk.Kind {
		case docmodel.Heading:
			l := strconv.Itoa(min(max(blk.Level, 1), 6))
			id := ""
			if r.xhtml {
				id = " id=\"h-" + strconv.Itoa(len(r.heads)+1) + "\""
				r.heads = append(r.heads, Heading{ID: "h-" + strconv.Itoa(len(r.heads)+1), Level: min(max(blk.Level, 1), 6), Text: plainLine(blk.Spans)})
			}
			b.WriteString("<h" + l + id + dirAttr(blk.Dir) + ">" + r.spans(blk.Spans) + "</h" + l + ">\n")
		case docmodel.ListItem:
			depth := max(blk.Level, 1)
			closeTo(depth)
			if depth == len(open) && open[depth-1].liOpen {
				b.WriteString("</li>\n")
				open[depth-1].liOpen = false
			}
			for len(open) < depth {
				if len(open) > 0 && !open[len(open)-1].liOpen {
					b.WriteString("<li>") // a level was skipped: the parent item is empty
					open[len(open)-1].liOpen = true
				}
				tag := "ul"
				if len(open) == depth-1 && xmlw.Numbered(blk.Marker) {
					tag = "ol"
				}
				b.WriteString("<" + tag + dirAttr(blk.Dir) + ">\n")
				open = append(open, level{tag: tag})
			}
			b.WriteString("<li>" + r.spans(blk.Spans))
			open[depth-1].liOpen = true
		case docmodel.Table:
			r.table(blk)
		case docmodel.Figure:
			r.figure(blk)
		case docmodel.Formula:
			// A display formula is a paragraph of its own, marked by the paragraph; a display of several lines is several
			// Math spans with their separators, and each that was cut is its picture, as docx and odt write it.
			if s := r.displaySpans(blk.Spans); s != "" {
				b.WriteString("<p class=\"formula\"" + dirAttr(blk.Dir) + ">" + s + "</p>\n")
			} else if s := r.spans(plainSpans(blk.Spans)); s != "" {
				b.WriteString("<p class=\"formula\"" + dirAttr(blk.Dir) + ">" + s + "</p>\n")
			}
		case docmodel.Paragraph:
			// Named, so the writers' kind census (server's TestEveryWriterNamesEveryKind) sees every kind handled; a kind
			// added later reaches the default only until that census fails.
			fallthrough
		default:
			if s := r.spans(blk.Spans); s != "" {
				b.WriteString("<p" + dirAttr(blk.Dir) + ">" + s + "</p>\n")
			}
		}
	}
	closeTo(0)
	return nil
}

// displaySpans is a display formula's spans when any of them was cut to a picture: every pictured span its picture,
// every other span its text with the formula mark taken off (the paragraph carries it). "" when none was cut.
func (r *render) displaySpans(sp []docmodel.Span) string {
	any := false
	for _, s := range sp {
		if pictured(s) {
			any = true
		}
	}
	if !any {
		return ""
	}
	var b strings.Builder
	for _, s := range sp {
		if pictured(s) {
			b.WriteString(r.formulaImg(s.Math, esc(docmodel.OneLine(s.Text)), true))
		} else {
			b.WriteString(esc(s.Text))
		}
	}
	return b.String()
}

// pictured says a span is a formula the crop door cut to a picture.
func pictured(s docmodel.Span) bool {
	return s.Math != nil && s.Math.Outcome == docmodel.MathOutcomePicture && (s.Math.Picture != nil || s.Math.Shape != nil)
}

// formulaSize is a formula's style: as wide as it stood on its page in ems of its line's type (`Math.EmPt`, /pending
// 1024), points where the read gave none, and an inline one lowered by its depth below the baseline.
func formulaSize(m *docmodel.Math, w, h float64, display bool) string {
	if !(w > 0 && h > 0) {
		return ""
	}
	size, d := pt, m.DepthPt
	if em := m.EmPt; em > 0 && !math.IsInf(em, 0) {
		size, w, d = ems, w/em, d/em
	}
	style := "width:" + size(w)
	if !display {
		style += ";vertical-align:-" + size(d)
	}
	return " style=\"" + style + "\""
}

const svgNS = " xmlns=\"http://www.w3.org/2000/svg\""

// formulaSVG is a formula as inline SVG (ADR-263), alt already escaped. Inline, because only there does `currentColor`
// reach it: an `<img>` of the same SVG is a document of its own and stays black on a dark page. A glyph is a reference to
// its one outline (`glyphDefs`), since a book's formulas draw the same few hundred letters tens of thousands of times.
func (r *render) formulaSVG(m *docmodel.Math, alt string, display bool) string {
	n := docmodel.ShapeNumber
	var b strings.Builder
	b.WriteString("<svg")
	if r.xhtml {
		b.WriteString(svgNS)
	}
	b.WriteString(" class=\"formula\" role=\"img\" aria-label=\"" + alt + "\" viewBox=\"0 0 " + n(m.Shape.Width) + " " + n(m.Shape.Height) + "\"" +
		formulaSize(m, m.Shape.WidthPt, m.Shape.HeightPt, display) + " fill=\"" + docmodel.ShapeInk + "\">")
	for _, k := range m.Shape.Marks {
		if k.Glyph {
			at, ok := r.glyphs[k.D]
			if !ok {
				if r.glyphs == nil {
					r.glyphs = map[string]int{}
				}
				at = len(r.glyphList)
				r.glyphs[k.D], r.glyphList = at, append(r.glyphList, k.D)
				r.glyphBytes += len(k.D) + 32
			}
			b.WriteString("<use xlink:href=\"#nib-g" + strconv.Itoa(at) + "\" x=\"" + n(k.X) + "\" y=\"" + n(k.Y) + "\"")
		} else {
			b.WriteString("<path d=\"" + esc(k.D) + "\"")
			if k.EvenOdd {
				b.WriteString(" fill-rule=\"evenodd\"")
			}
			if k.Stroke != "" {
				b.WriteString(" stroke=\"" + esc(k.Stroke) + "\" stroke-width=\"" + n(k.StrokeWidth) + "\" stroke-linecap=\"" + esc(k.Cap) +
					"\" stroke-linejoin=\"" + esc(k.Join) + "\" stroke-miterlimit=\"" + n(k.Miter) + "\"")
			}
		}
		switch k.Fill {
		case docmodel.ShapeInk: // the svg's own
		case "":
			b.WriteString(" fill=\"none\"")
		default:
			b.WriteString(" fill=\"" + esc(k.Fill) + "\"")
		}
		b.WriteString("/>")
	}
	b.WriteString("</svg>")
	return b.String()
}

// glyphDefs is the outlines the formulas refer to, in a drawing of no size ahead of the text, or "" with none.
func (r *render) glyphDefs() string {
	if len(r.glyphList) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<svg")
	if r.xhtml {
		b.WriteString(svgNS)
	}
	b.WriteString(" aria-hidden=\"true\" style=\"position:absolute;width:0;height:0\"><defs>")
	for i, d := range r.glyphList {
		b.WriteString("<path id=\"nib-g" + strconv.Itoa(i) + "\" d=\"" + esc(d) + "\"/>")
	}
	b.WriteString("</defs></svg>\n")
	return b.String()
}

// formulaImg is a formula's picture as an `<img>`, alt already escaped: as wide as it stood on its page in ems of its own
// type size (`Math.EmPt`), so it grows with the reader's text as the words do, and an inline one lowered by its depth
// below the baseline, in ems too, so it sits on the line (/pending 1024). Points where the read gave no type size.
//
// **No height is written.** The style sheet's `height:auto` keeps the picture's own proportion, so `max-width:100%`
// shrinks a formula wider than the screen whole; an inline height beat `height:auto` and squashed it to the width.
// In XHTML the picture is a member of the package (`images/img-N.png`), in HTML a `data:` URL the page's policy allows.
func (r *render) formulaImg(m *docmodel.Math, alt string, display bool) string {
	if m.Shape != nil {
		return r.formulaSVG(m, alt, display)
	}
	im := m.Picture
	style := formulaSize(m, im.WidthPt, im.HeightPt, display)
	mime := xmlw.MIME(im.Ext)
	if r.xhtml {
		name := "images/img-" + strconv.Itoa(len(r.pics)+1) + "." + im.Ext
		r.pics = append(r.pics, Picture{Name: name, MIME: mime, Data: im.Data})
		return "<img class=\"formula\" alt=\"" + alt + "\" src=\"" + name + "\"" + style + "/>"
	}
	return "<img class=\"formula\" alt=\"" + alt + "\" src=\"data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(im.Data) + "\"" + style + ">"
}

// pt is a length in points for a style.
func pt(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) + "pt" }

// ems is a length in ems for a style.
func ems(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) + "em" }

// plainSpans is spans with their Math taken off: a display formula's paragraph says it is one, so its text is not
// marked twice.
func plainSpans(sp []docmodel.Span) []docmodel.Span {
	out := make([]docmodel.Span, len(sp))
	copy(out, sp)
	for i := range out {
		out[i].Math = nil
	}
	return out
}

// plainLine is a heading's spans as one line of text.
func plainLine(sp []docmodel.Span) string {
	var t strings.Builder
	for _, s := range sp {
		t.WriteString(s.Text)
	}
	return docmodel.OneLine(t.String())
}

func (r *render) figure(blk docmodel.Block) {
	b := &r.b
	im := blk.Image
	if im == nil {
		return
	}
	alt := docmodel.OneLine(im.Alt)
	if alt == "" {
		alt = "picture on page " + strconv.Itoa(blk.Page)
	}
	mime := xmlw.MIME(im.Ext)
	if len(im.Data) == 0 || mime == "" {
		b.WriteString("<p><em>[Picture: " + esc(alt) + "]</em></p>\n")
		return
	}
	if r.xhtml {
		name := "images/img-" + strconv.Itoa(len(r.pics)+1) + "." + im.Ext
		r.pics = append(r.pics, Picture{Name: name, MIME: mime, Data: im.Data})
		b.WriteString("<figure><img alt=\"" + esc(alt) + "\" src=\"" + name + "\"/></figure>\n")
		return
	}
	b.WriteString("<figure><img alt=\"" + esc(alt) + "\" src=\"data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(im.Data) + "\"></figure>\n")
}

func (r *render) table(blk docmodel.Block) {
	b := &r.b
	if len(blk.Rows) == 0 {
		return
	}
	b.WriteString("<table" + dirAttr(blk.Dir) + ">\n")
	for i, row := range blk.Rows {
		b.WriteString("<tr>")
		for _, c := range row {
			tag := "td"
			if c.Header || i < blk.HeaderRows {
				tag = "th"
			}
			attrs := ""
			if c.ColSpan > 1 {
				attrs += " colspan=\"" + strconv.Itoa(c.ColSpan) + "\""
			}
			if c.RowSpan > 1 {
				attrs += " rowspan=\"" + strconv.Itoa(c.RowSpan) + "\""
			}
			var ps []string
			for _, p := range c.Paragraphs {
				if s := r.spans(p); s != "" {
					ps = append(ps, s)
				}
			}
			b.WriteString("<" + tag + attrs + ">" + strings.Join(ps, r.void("br")) + "</" + tag + ">")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</table>\n")
}
