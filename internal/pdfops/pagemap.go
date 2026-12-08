package pdfops

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/fontcode"
	"nib/internal/pdfread"
)

// The page map (ADR-088): where a page's text, ruled lines, boxes and form fields are, read from what the page
// DRAWS rather than from a picture of it.
//
// Finding the blanks on a form and placing a redaction over a phrase both come down to knowing where things are. Both
// used to guess: field detection scanned a rendered image for dark pixels, and a search hit was placed by measuring
// its characters in a stand-in font. The content stream says exactly where each rule and each glyph is, and the walk
// reflow already makes reads it.
//
// **One coordinate space, converted in one place.** Everything here is a fraction of the page AS DISPLAYED — the crop
// box, turned by `/Rotate`, origin at the top left — which is the space the page's overlays are stored in. A caller
// never sees user space, so it cannot forget a rotation or a crop box whose corner is not the origin.

// MapRect is a box as fractions of the displayed page: [left, top, right, bottom], origin top-left.
type MapRect [4]float64

// MapText is one run of text as the page sets it: a single show operator's worth.
type MapText struct {
	Rect MapRect `json:"rect"`
	Text string  `json:"text"`
	// Cuts are the run's glyph boundaries along its baseline, as fractions of the page in the direction the run
	// advances: len(Chars)+1 of them, Cuts[i]..Cuts[i+1] being Chars[i]. From the font's own widths, kerning and
	// spacing included. Empty for a run that does not read left to right on the displayed page. A Chars entry may END in
	// a space no glyph drew: a word gap inside the run (ADR-227), carried on the glyph before it, whose cell holds the
	// gap — so a reader comparing an entry with a glyph compares its trimmed text. Chars joined is Text.
	Cuts  []float64 `json:"cuts,omitempty"`
	Chars []string  `json:"chars,omitempty"`
	// Size is the text's height as a fraction of the page's height.
	Size float64 `json:"size"`
	// Hidden is text the page sets without painting it (render mode 3) — an OCR layer.
	Hidden bool `json:"hidden,omitempty"`
	// Ink is the run's own ink up the page, [top, bottom] as fractions of its height: for a fitted OCR word the
	// scanned word's box (ADR-093), for print what the font's embedded program says its glyphs reach (ADR-098,
	// `printInk`). Rect stays the line's reach — a full size above the baseline — which is what a reader groups runs
	// into lines by and what an estimated box is matched against; Ink is what a redaction of the run covers, and for
	// print it may be deeper than Rect. Set only where Cuts are, and only where the ink is known: a run without it is
	// covered to its Rect.
	Ink []float64 `json:"ink,omitempty"`
	// Short is hidden text drawn inside a form at one scale both ways: an OCR word as Nib stamped it before ADR-092,
	// set at the height of its word's ink and so narrower than the word. Its box ends before the word does, and the
	// reader carries it out to the next one (ADR-091). A fitted word is scaled differently across and up.
	Short bool `json:"short,omitempty"`
	// Faint is print painted in a light colour (`faintFrom`): the hint a form prints INSIDE a blank to say what goes
	// there — "MM", "DD", "YYYY" — where a label is printed in ink (ADR-099). Only for text that is filled, in a colour
	// the walk carried. White text is faint too; on a white ground it is not there at all.
	Faint bool `json:"faint,omitempty"`
	// Reversed is a run the page sets in the reverse of reading order and says so (`/ReversedChars`) — a
	// right-to-left OCR word as Nib stamps one (ADR-097). Text and Chars are then in READING order and Cuts run
	// from the right: Cuts[i]..Cuts[i+1] is still Chars[i], with Cuts[i] the greater.
	Reversed bool `json:"reversed,omitempty"`
	// Bold and Italic are the run's font style (fontstyle.go; PLAN-import-export D18). The detection readers ignore them.
	Bold   bool `json:"bold,omitempty"`
	Italic bool `json:"italic,omitempty"`
}

// MapShape is a ruled line or a box.
type MapShape struct {
	Rect MapRect `json:"rect"`
	// Kind is "h" (a horizontal rule), "v" (a vertical rule), "box" (a rectangle that is neither) or "white" (a
	// rectangle painted white and nothing else — the ground a form lays under a blank, ADR-096). A reader of lines
	// and boxes never sees a "white": it is not a line, and on a white page it is not a box.
	Kind string `json:"kind"`
	// Filled is a box whose inside is painted with something other than white.
	Filled bool `json:"filled,omitempty"`
}

// MapWidget is a form field the document already has on this page.
type MapWidget struct {
	Rect MapRect `json:"rect"`
	// Kind is "text", "check", "radio", "choice", "signature" or "button".
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// PageMap is one page, mapped.
type PageMap struct {
	Page int `json:"page"`
	// Width and Height are the displayed page in points.
	Width   float64     `json:"width"`
	Height  float64     `json:"height"`
	Text    []MapText   `json:"text"`
	Shapes  []MapShape  `json:"shapes"`
	Widgets []MapWidget `json:"widgets"`
	// NoText is a page that sets no text at all: a scan, or text drawn as outlines.
	NoText bool `json:"noText"`
	// Unread is how many glyphs on the page the map could not give a character: drawn, advanced past and boxed by
	// their run, but with no text the document lets nib read (a symbolic font with no map, a glyph name the list does
	// not carry — ADR-176). Zero means every glyph on the page has its text; above zero, the Text below is not all
	// the page prints, and a caller that needs all of it must not take "no run here" for "nothing printed here".
	Unread int `json:"unread,omitempty"`
	// WordGapEm is the one word-gap rule's threshold (`wordGapEm`, ADR-227): a gap between two runs wider than this
	// many ems of the larger is a space. The window's search reads it here rather than keeping a constant of its own.
	WordGapEm float64 `json:"wordGapEm"`
}

// ruleMax is the thickest a painted piece may be, in points, and still be a ruled line and not a box.
const ruleMax = 2.5

// MapPage maps page of pdf.
func MapPage(pdf []byte, page int) (PageMap, error) {
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		return PageMap{}, err
	}
	if err := pageInDocument(page, ctx.PageCount); err != nil {
		return PageMap{}, err
	}
	return mapPageIn(ctx, pageAt(ctx, nil, page))
}

// mapPageIn maps pg of the validated ctx — the whole of `MapPage` once the document is open, so a caller that maps
// every page (`DocumentText`) validates once and not once a page (a call costs 4.8-6.4 s on a 126-page file, nearly all
// of it the validation: /pending 918). shared is that loop's one walk budget (`readPageRuns`' rule, /pending 715).
func mapPageIn(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (PageMap, error) {
	pr, err := readPageShapes(ctx, pg, shared...)
	if err != nil {
		return PageMap{}, err
	}
	sp := newDisplaySpace(pg)
	sp.widths = faceWidths{}
	m := PageMap{Page: pg.Nr, Width: sp.w, Height: sp.h, NoText: pr.noText, Text: []MapText{}, Shapes: []MapShape{}, Widgets: []MapWidget{}, WordGapEm: wordGapEm}
	for _, r := range pr.runs {
		if t, ok := mapText(sp, r); ok {
			m.Text = append(m.Text, t)
		}
		if !r.decoded && sp.rect(runBox(r)).onPage() {
			for _, g := range r.glyphs {
				if !g.decoded {
					m.Unread++
				}
			}
		}
	}
	overBudget := paintedOverBudget
	for i, s := range pr.shapes {
		if s.white {
			// Painted white: on a white page it is not there as a line or a box. A white RECTANGLE is kept as what it
			// is — the ground under a blank — and a white rule, which erases part of another, is not (ADR-096).
			if ms, ok := mapShape(sp, s); ok && s.whiteFill && ms.Kind == "box" && !paintedOver(pr.shapes, i, &overBudget) {
				ms.Kind, ms.Filled = "white", false
				m.Shapes = append(m.Shapes, ms)
			}
			continue
		}
		if ms, ok := mapShape(sp, s); ok {
			m.Shapes = append(m.Shapes, ms)
		}
	}
	m.Shapes = dedupeShapes(m.Shapes)
	m.Widgets = mapWidgets(ctx, pg, sp)
	return m, nil
}

// displaySpace turns user space into fractions of the displayed page.
type displaySpace struct {
	box  [4]float64 // the visible box in user space
	rot  int        // /Rotate, a quarter turn in [0, 360)
	w, h float64    // the displayed page, in points
	// widths holds, per OCR face, the advances `wordInk` asked pdfcpu for while mapping this page (ocrfit.go's
	// runeWidths): v0.16.2's `font.CharWidth` clones the font's metrics table on every call, 63% of a 600-word
	// page's map (380-505 ms, measured). It lives as long as the page's map does; nil asks pdfcpu every time.
	widths faceWidths
}

// faceWidths is the runeWidths of each face name, made as they are first asked for.
type faceWidths map[string]*runeWidths

func (f faceWidths) of(face string) *runeWidths {
	if f == nil {
		return nil
	}
	if w := f[face]; w != nil {
		return w
	}
	f[face] = newRuneWidths(face)
	return f[face]
}

func newDisplaySpace(pg pdfread.Page) displaySpace {
	box, rot := visibleBoxOf(pg), pageRotation(pg)
	mb := mediaBoxOf(pg)
	// A crop box reaching past the media box shows only what the media box holds.
	if mb != ([4]float64{}) {
		box = [4]float64{math.Max(box[0], mb[0]), math.Max(box[1], mb[1]), math.Min(box[2], mb[2]), math.Min(box[3], mb[3])}
	}
	w, h := box[2]-box[0], box[3]-box[1]
	if rot == 90 || rot == 270 {
		w, h = h, w
	}
	return displaySpace{box: box, rot: rot, w: w, h: h}
}

// point is user-space (x, y) as a fraction of the displayed page, origin top-left.
func (sp displaySpace) point(x, y float64) (fx, fy float64) {
	bw, bh := sp.box[2]-sp.box[0], sp.box[3]-sp.box[1]
	if bw <= 0 || bh <= 0 {
		return 0, 0
	}
	u, v := (x-sp.box[0])/bw, (y-sp.box[1])/bh // from the bottom-left
	switch sp.rot {
	case 90: // turned clockwise: the page's bottom edge is the display's left edge
		return v, u
	case 180:
		return 1 - u, v
	case 270:
		return 1 - v, 1 - u
	}
	return u, 1 - v
}

// unpoint is point's inverse: a fraction of the displayed page, origin top-left, as user-space (x, y). Each turn
// undoes its own arm of point, so a box placed through it reads back through rect where it was asked (P02.S01, D8:
// the ONE conversion a move makes; `TestUnpointInvertsPointAtEveryTurn`).
func (sp displaySpace) unpoint(fx, fy float64) (x, y float64) {
	var u, v float64
	switch sp.rot {
	case 90:
		u, v = fy, fx
	case 180:
		u, v = 1-fx, fy
	case 270:
		u, v = 1-fy, 1-fx
	default:
		u, v = fx, 1-fy
	}
	return sp.box[0] + u*(sp.box[2]-sp.box[0]), sp.box[1] + v*(sp.box[3]-sp.box[1])
}

// unrect is rect's inverse: a display rect as a user-space box.
func (sp displaySpace) unrect(r MapRect) [4]float64 {
	x0, y0 := sp.unpoint(r[0], r[1])
	x1, y1 := sp.unpoint(r[2], r[3])
	return [4]float64{math.Min(x0, x1), math.Min(y0, y1), math.Max(x0, x1), math.Max(y0, y1)}
}

// rect is a user-space box as a display rect.
func (sp displaySpace) rect(b [4]float64) MapRect {
	x0, y0 := sp.point(b[0], b[1])
	x1, y1 := sp.point(b[2], b[3])
	return MapRect{math.Min(x0, x1), math.Min(y0, y1), math.Max(x0, x1), math.Max(y0, y1)}
}

func (r MapRect) onPage() bool {
	return r[2] > 0 && r[0] < 1 && r[3] > 0 && r[1] < 1 && r[2] > r[0] && r[3] > r[1]
}

func mapText(sp displaySpace, r textRun) (MapText, bool) {
	if strings.TrimSpace(r.text) == "" || r.size <= 0 {
		return MapText{}, false
	}
	rect := sp.rect(runBox(r))
	if !rect.onPage() {
		return MapText{}, false
	}
	t := MapText{Rect: rect, Text: r.text, Size: r.size / (sp.box[3] - sp.box[1]), Hidden: r.state.tr == 3, Reversed: r.reversed,
		Bold: r.drawsBold(), Italic: r.italic}
	if r.reversed {
		// Handed over in reading order, rune by rune — and glyph by glyph below, where the boundaries are known.
		rs := []rune(r.text)
		slices.Reverse(rs)
		t.Text = string(rs)
	}
	if sp.rot == 90 || sp.rot == 270 {
		t.Size = r.size / (sp.box[2] - sp.box[0])
	}
	// Filled text only (render modes 0 and 2, and their clipping twins): an outline's colour is its stroke's.
	if l, ok := paintLightness(r.state.fill); ok && !t.Hidden && r.state.tr%4 != 1 {
		t.Faint = l >= faintFrom && l < 1-1e-6 // white print is a heading on a dark bar, set to be read
	}
	if c := r.state.ctm; t.Hidden && r.inForm {
		across, up := math.Hypot(c[0], c[1]), math.Hypot(c[2], c[3])
		t.Short = math.Abs(across-up) <= 1e-4*up
	}
	// Glyph boundaries only where the run advances left to right ON THE DISPLAY: an upright run on an unturned page.
	// Anything else keeps its box and is placed whole.
	if !r.rotated && sp.rot == 0 && r.width > 0 && len(r.glyphs) > 0 {
		pos := r.x
		cut := func(x float64) float64 { fx, _ := sp.point(x, r.y); return fx }
		t.Cuts = make([]float64, 0, len(r.glyphs)+1)
		t.Chars = make([]string, 0, len(r.glyphs))
		for _, g := range r.glyphs {
			if g.wordBefore && len(t.Chars) > 0 && !r.reversed {
				// The space a gap inside the run stands for (ADR-227) goes to the glyph before it, whose cell the gap
				// already is (below): Chars stays one entry a glyph, and joined it is the run's Text.
				t.Chars[len(t.Chars)-1] += " "
			}
			pos += g.kern
			if len(t.Cuts) == 0 {
				t.Cuts = append(t.Cuts, cut(pos))
			} else {
				t.Cuts[len(t.Cuts)-1] = cut(pos) // one boundary between two glyphs: a kern's gap goes to the glyph before it
			}
			pos += g.advance
			t.Cuts = append(t.Cuts, cut(pos))
			if g.wordBefore && r.reversed {
				// Reversed below, so the space goes on the glyph AFTER the gap in drawing order — the one before it in
				// reading order.
				t.Chars = append(t.Chars, g.text+" ")
				continue
			}
			t.Chars = append(t.Chars, g.text)
		}
		if r.reversed {
			slices.Reverse(t.Cuts)
			slices.Reverse(t.Chars)
			t.Text = strings.Join(t.Chars, "")
		}
		if bottom, top, ok := fittedInk(r, sp.widths); ok && t.Hidden && r.inForm && !t.Short {
			_, y0 := sp.point(r.x, top)
			_, y1 := sp.point(r.x, bottom)
			t.Ink = []float64{y0, y1}
		} else if bottom, top, ok := printInk(r); ok { // never a hidden run: printInk reads only filled text
			_, y0 := sp.point(r.x, top)
			_, y1 := sp.point(r.x, bottom)
			t.Ink = []float64{y0, y1}
		}
	}
	return t, true
}

// fittedInk is how far a fitted OCR word's ink reaches up the page, in user space: the ink of its own glyphs, which
// is the scanned word's box, because that is what the fit put them on (ADR-092, `fitWord`).
//
// `runBox` gives every run a full size above its baseline and a quarter below, which is a line's reach and right for
// reflow. A fitted word is set at its true em, a median 1.32 of its ink's height, so that box stood 1.65 times as tall
// as the word and a redaction drawn to it reached the line above (measured on two real scans: 13 of 40 and 5 of 39
// boxes, /pending 851 part 1) — and it still stopped a quarter em down, short of an Arabic descender (part 2). The
// face is nib's own and the text is the run's, so the ink is measured, not bounded.
//
// Only for a face nib stamps an OCR layer in, on an upright run. The name is checked against the table before the
// face is asked for, because `ocrFace` remembers every name it is asked — and a document chooses its own font names.
func fittedInk(r textRun, widths faceWidths) (bottom, top float64, ok bool) {
	name, isFace := ocrFaceName(r.baseFont) // the one test for "a face Nib stamps a layer in" (ocrreplace.go)
	if !isFace || r.rotated {
		return 0, 0, false
	}
	_, b, t, ok := wordInk(name, ocrFace(name), r.text, widths.of(name))
	if !ok {
		return 0, 0, false
	}
	return r.y + b*r.size, r.y + t*r.size, true
}

// printInk is how far a run of print's own ink reaches, in user space, from its font's embedded program (ADR-098,
// fontink.go), or for an unembedded standard font from Adobe's box for it (fontinkcore.go) — or ok false where the
// font gives nothing, and the run is covered to its box as before.
func printInk(r textRun) (bottom, top float64, ok bool) {
	if r.face == nil || r.rotated || r.state.tr != 0 || r.size <= 0 {
		return 0, 0, false
	}
	ink := r.face.ink.read()
	if ink == nil {
		// No program this reads. An unembedded standard font has Adobe's box for it; nothing else has anything.
		return coreInk(r)
	}
	lo, hi := ink.lo, ink.hi
	if ink.byCode {
		lo, hi = math.Inf(1), math.Inf(-1)
		for _, g := range r.glyphs {
			if len(g.code) != 2 {
				return 0, 0, false
			}
			a, z, inked, ok := ink.glyph(fontcode.Value(g.code))
			if !ok {
				return 0, 0, false
			}
			if inked {
				lo, hi = math.Min(lo, a), math.Max(hi, z)
			}
		}
	} else {
		// Every glyph of the program, not this run's: it may only tighten the line's reach, never widen it.
		lo, hi = math.Max(lo, -descentEm), math.Min(hi, ascentEm)
	}
	if !(hi > lo) || math.IsInf(lo, 0) || math.IsInf(hi, 0) {
		return 0, 0, false
	}
	return r.y + lo*r.size, r.y + hi*r.size, true
}

// coreInk is printInk's answer for a run in an unembedded standard font (fontinkcore.go): the reach's own bottom,
// and the top of Adobe's box for the font where that is lower than the reach's — for a run whose every code is one
// of the ninety-five ASCII glyphs, and no other.
func coreInk(r textRun) (bottom, top float64, ok bool) {
	if r.face.coreTop <= 0 || r.face.coreTop >= ascentEm || len(r.glyphs) == 0 {
		return 0, 0, false
	}
	for _, g := range r.glyphs {
		if len(g.code) != 1 || g.code[0] < 0x20 || g.code[0] > 0x7E {
			return 0, 0, false
		}
	}
	return r.y - descentEm*r.size, r.y + r.face.coreTop*r.size, true
}

// paintedOverBudget is how many pieces one page's grounds may be compared against, in all. Each ground is checked
// against every piece painted after it, which is the square of what a page draws — and a page chooses how much it
// draws. A form's page is a few hundred pieces (the IRS 1040: 137 grounds); past the budget a ground is taken as
// covered and is not proposed, which costs a suggestion and never a wrong one.
const paintedOverBudget = 4_000_000

// paintedOver reports whether a later piece paints a colour over the whole of shapes[i]: a white ground under a tint
// is not white on the page. Paths are all this sees — an image or a shading drawn over a ground is not modelled.
// budget is what is left of paintedOverBudget; spent, the answer is "covered".
func paintedOver(shapes []pageShape, i int, budget *int) bool {
	const slack = 0.5 // points: a tint laid to the same edges covers it
	b := shapes[i].box
	if *budget -= len(shapes) - i - 1; *budget < 0 {
		return true
	}
	for _, s := range shapes[i+1:] {
		if s.filled && !s.whiteFill &&
			s.box[0] <= b[0]+slack && s.box[1] <= b[1]+slack && s.box[2] >= b[2]-slack && s.box[3] >= b[3]-slack {
			return true
		}
	}
	return false
}

func mapShape(sp displaySpace, s pageShape) (MapShape, bool) {
	b := s.box
	// A stroked line is as thick as its width: grow a segment's box to what is painted.
	if !s.rect && s.stroked {
		half := math.Max(s.lw, 0.25) / 2
		b = [4]float64{b[0] - half, b[1] - half, b[2] + half, b[3] + half}
	}
	rect := sp.rect(b)
	if !rect.onPage() {
		return MapShape{}, false
	}
	wPt, hPt := (rect[2]-rect[0])*sp.w, (rect[3]-rect[1])*sp.h
	out := MapShape{Rect: rect}
	switch {
	case hPt <= ruleMax && wPt > hPt*3:
		out.Kind = "h"
	case wPt <= ruleMax && hPt > wPt*3:
		out.Kind = "v"
	case s.rect && wPt > ruleMax && hPt > ruleMax:
		// A box outlined in ink and filled white is an empty box, not a shaded one.
		out.Kind, out.Filled = "box", s.filled && !s.whiteFill
	default:
		return MapShape{}, false // a dot
	}
	return out, true
}

// dedupeShapes drops a shape drawn again in the same place — a rule stroked and then filled, a cell border shared by
// two cells — and sorts top to bottom, left to right.
func dedupeShapes(in []MapShape) []MapShape {
	const eps = 0.0006 // about a third of a point on a letter page
	sort.SliceStable(in, func(i, j int) bool {
		if math.Abs(in[i].Rect[1]-in[j].Rect[1]) > eps {
			return in[i].Rect[1] < in[j].Rect[1]
		}
		return in[i].Rect[0] < in[j].Rect[0]
	})
	out := in[:0]
	for _, s := range in {
		dup := false
		for k := len(out) - 1; k >= 0 && s.Rect[1]-out[k].Rect[1] <= eps; k-- {
			o := out[k]
			if o.Kind == s.Kind && math.Abs(o.Rect[0]-s.Rect[0]) <= eps && math.Abs(o.Rect[2]-s.Rect[2]) <= eps && math.Abs(o.Rect[3]-s.Rect[3]) <= eps {
				dup = true
				out[k].Filled = out[k].Filled || s.Filled
				break
			}
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

func mapWidgets(ctx *model.Context, pg pdfread.Page, sp displaySpace) []MapWidget {
	out := []MapWidget{}
	annots, err := ctx.DereferenceArray(pg.Dict["Annots"])
	if err != nil {
		return out
	}
	for _, a := range annots {
		d := derefDict(ctx.XRefTable, a)
		if d == nil || nameVal(d, "Subtype") != "Widget" {
			continue
		}
		llx, lly, urx, ury, ok := rectOf(ctx, d["Rect"])
		if !ok {
			continue
		}
		rect := sp.rect([4]float64{llx, lly, urx, ury})
		if !rect.onPage() {
			continue
		}
		w := MapWidget{Rect: rect, Kind: widgetKind(ctx.XRefTable, d)}
		if t, ok := d["T"].(types.StringLiteral); ok {
			w.Name = t.Value()
		}
		out = append(out, w)
	}
	return out
}

// widgetKind names a widget by its field type and, for a button, the flags that tell a checkbox from a radio button.
func widgetKind(xt *model.XRefTable, d types.Dict) string {
	switch inheritedFieldType(xt, d) {
	case "Tx":
		return "text"
	case "Ch":
		return "choice"
	case "Sig":
		return "signature"
	case "Btn":
		return buttonKind(fieldFlags(xt, d))
	}
	return "text"
}

// fieldFlags is a field's /Ff, inherited from its ancestors as /FT is.
func fieldFlags(xt *model.XRefTable, d types.Dict) int {
	seen := map[int]bool{}
	for i := 0; d != nil && i <= maxFieldAncestry; i++ {
		if ff, ok := d["Ff"].(types.Integer); ok {
			return ff.Value()
		}
		ref, ok := d["Parent"].(types.IndirectRef)
		if !ok || seen[ref.ObjectNumber.Value()] {
			return 0
		}
		seen[ref.ObjectNumber.Value()] = true
		d = derefDict(xt, ref)
	}
	return 0
}
