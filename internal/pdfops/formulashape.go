package pdfops

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"nib/internal/docmodel"
	"nib/internal/tempdir"
)

// A formula as shapes (ADR-263): a page is written once as SVG by pdftocairo, read here into numbers, and each formula
// cut from those numbers. Nothing pdftocairo wrote is passed on. What it wrote describes a stranger's document, so every
// element, attribute and path command is either one this file names or the page is refused, and a refused page's
// formulas are cut as PNGs, as they always were. A picture, or anything drawn through a clip, a mask or a filter, is
// not refused for the page (ADR-266): it is read as the box it is drawn within, and only a formula that box reaches is
// cut as a PNG.

// Bounds on one page's SVG. A corpus page is 0.2-1 MB (measured 2026-12-30, 27 pages).
var (
	formulaShapeBytes = 16 << 20
	formulaShapeMarks = 4_000 // in one formula: past it the picture is the smaller answer
)

var errShapeRefused = errors.New("the page's SVG holds something a formula's shapes do not carry")

// pdftocairoShapeArgs is page p as SVG. The flag `-cropbox` is refused beside it (24.02.0), and is not needed: the
// sheet is the displayed page, crop box then /Rotate (measured). `shapesOfPage` refuses a sheet of any other size.
func pdftocairoShapeArgs(in, out string, page int) []string {
	p := fmt.Sprint(page)
	return []string{"-svg", "-f", p, "-l", p, in, out}
}

// shapeSeg is one path command: M and L use the first point, C all three, Z none.
type shapeSeg struct {
	op byte
	p  [3][2]float64
}

func (s shapeSeg) points() int { return map[byte]int{'M': 1, 'L': 1, 'C': 3}[s.op] }

// parseShapePath reads the path syntax cairo writes: M, L, C and Z, absolute, blank-separated. Anything else is refused.
func parseShapePath(d string) ([]shapeSeg, bool) {
	f := strings.Fields(d)
	var out []shapeSeg
	for i := 0; i < len(f); {
		if len(f[i]) != 1 || !strings.Contains("MLCZ", f[i]) {
			return nil, false
		}
		s := shapeSeg{op: f[i][0]}
		if len(out) == 0 && s.op != 'M' {
			return nil, false
		}
		i++
		for k := range s.points() {
			for c := range 2 {
				if i >= len(f) {
					return nil, false
				}
				v, ok := shapeNumber(f[i])
				if !ok {
					return nil, false
				}
				s.p[k][c] = v
				i++
			}
		}
		out = append(out, s)
	}
	return out, true
}

// shapeNumber is a finite number no further from the origin than any page reaches.
func shapeNumber(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && math.Abs(v) <= 1e6 // NaN fails the comparison
}

// shapeBox holds every point, control points included, so it is never less than the ink of a fill.
func shapeBox(segs []shapeSeg) [4]float64 {
	b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, s := range segs {
		for _, p := range s.p[:s.points()] {
			b[0], b[1] = math.Min(b[0], p[0]), math.Min(b[1], p[1])
			b[2], b[3] = math.Max(b[2], p[0]), math.Max(b[3], p[1])
		}
	}
	return b
}

// writeShapePath is segs as a path, moved by dx, dy, to a hundredth of a point.
func writeShapePath(segs []shapeSeg, dx, dy float64) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteByte(s.op)
		for k, p := range s.p[:s.points()] {
			if k > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(docmodel.ShapeNumber(p[0] + dx))
			b.WriteByte(' ')
			b.WriteString(docmodel.ShapeNumber(p[1] + dy))
		}
	}
	return b.String()
}

// shapeMark is one thing the page draws: a glyph at a place, or a path.
type shapeMark struct {
	glyph   string // the glyph's own path, written once and shared
	x, y    float64
	segs    []shapeSeg
	fill    string // docmodel.ShapeInk, "#rrggbb", or "" for none
	evenOdd bool
	stroke  string
	width   float64
	lineCap string
	join    string
	miter   float64
	box     [4]float64
	// rgb and strokeRGB are the colours as drawn, "#rrggbb" or "": a formula that cannot take the reader's text colour
	// is written in these (ADR-266).
	rgb, strokeRGB string
	// uncarried is a mark drawn in a way a formula's shapes do not write: a dash, part transparency, a picture, or
	// whatever a clip, a mask or a filter draws. Where it stands is known (never less than its box), so it refuses the
	// formulas it touches and not the page: a dashed line or a photograph in a figure is no formula's.
	uncarried bool
}

type pageSVG struct {
	w, h  float64
	marks []shapeMark
}

// shapeColour reads cairo's `rgb(r%, g%, b%)`. A colour as dark as print is the ink: it is written as the reader's own
// text colour, so a formula follows a dark theme as the words round it do.
func shapeColour(s string) (string, bool) {
	themed, _, ok := shapeColours(s)
	return themed, ok
}

// shapeColours is shapeColour and the colour as drawn, "#rrggbb" even where it is the ink.
func shapeColours(s string) (themed, rgb string, ok bool) {
	if s == "none" {
		return "", "", true
	}
	in, ok := strings.CutPrefix(s, "rgb(")
	in, ok2 := strings.CutSuffix(in, ")")
	parts := strings.Split(in, ",")
	if !ok || !ok2 || len(parts) != 3 {
		return "", "", false
	}
	var c [3]int
	dark := true
	for i, p := range parts {
		n, pct := strings.CutSuffix(strings.TrimSpace(p), "%")
		v, err := strconv.ParseFloat(n, 64)
		if !pct || err != nil || !(v >= 0 && v <= 100) {
			return "", "", false
		}
		c[i] = int(math.Round(v * 255 / 100))
		dark = dark && v <= shapeInkMax
	}
	rgb = fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
	if dark {
		return docmodel.ShapeInk, rgb, true
	}
	return rgb, rgb, true
}

// paint is a group's fill, as shapeColours reads it.
type paint struct{ themed, rgb string }

// mapBox is the upright box holding b moved by the matrix t.
func mapBox(t [6]float64, b [4]float64) [4]float64 {
	out := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [][2]float64{{b[0], b[1]}, {b[2], b[1]}, {b[0], b[3]}, {b[2], b[3]}} {
		x, y := t[0]*p[0]+t[2]*p[1]+t[4], t[1]*p[0]+t[3]*p[1]+t[5]
		out[0], out[1], out[2], out[3] = math.Min(out[0], x), math.Min(out[1], y), math.Max(out[2], x), math.Max(out[3], y)
	}
	return out
}

// shapeRectOf reads an element's x, y, width and height (x and y default to 0) and its transform, as the box it covers.
func shapeRectOf(at map[string]string) ([4]float64, bool) {
	num := func(k string, def bool) (float64, bool) {
		if v, ok := at[k]; ok {
			return shapeNumber(v)
		}
		return 0, def
	}
	x, ok1 := num("x", true)
	y, ok2 := num("y", true)
	w, ok3 := num("width", false)
	h, ok4 := num("height", false)
	if !ok1 || !ok2 || !ok3 || !ok4 || w < 0 || h < 0 {
		return [4]float64{}, false
	}
	b := [4]float64{x, y, x + w, y + h}
	if v, ok := at["transform"]; ok {
		t, ok := shapeMatrix(v)
		if !ok {
			return b, false
		}
		b = mapBox(t, b)
	}
	return b, true
}

// filterRef is the filter id a `url(#id)` names, when it is one the page defines drawing within its element's own box
// (cairo writes every filter so), else "".
func filterRef(v string, filters map[string]bool) string {
	in, ok := strings.CutPrefix(v, "url(#")
	in, ok2 := strings.CutSuffix(in, ")")
	if !ok || !ok2 || !filters[in] {
		return ""
	}
	return in
}

// shapeInkMax is the brightest channel, in percent, of a colour taken for black ink: process black drawn as RGB comes
// out near 14%.
const shapeInkMax = 20

const shapeWhite = "#ffffff"

// readPageSVG reads one page's SVG. An element, an attribute or a value this does not name refuses the whole page:
// what it would have drawn, and where, is not known.
func readPageSVG(r io.Reader) (*pageSVG, error) {
	d := xml.NewDecoder(r)
	pg := &pageSVG{}
	glyphs := map[string][]shapeSeg{}
	texts := map[string]string{}
	images := map[string][4]float64{} // a picture the page defines, as the box it covers
	filters := map[string]bool{}      // a filter that draws within its element's box
	var fills []paint                 // the fill of each open <g>, inherited by what it holds
	var seals []bool                  // whether each open <g> is drawn through a clip, a mask, a filter or part transparency
	sealed := func() bool { return len(seals) > 0 && seals[len(seals)-1] }
	add := func(m shapeMark) {
		m.uncarried = m.uncarried || sealed()
		pg.marks = append(pg.marks, m)
	}
	inDefs, glyph, seen := false, "", false
	refuse := func(what string) error { return fmt.Errorf("%w: %s", errShapeRefused, what) }
	for {
		tok, err := d.Token()
		if err == io.EOF {
			if !seen {
				return nil, refuse("no svg element")
			}
			return pg, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errShapeRefused, err)
		}
		if end, ok := tok.(xml.EndElement); ok {
			switch {
			case end.Name.Local == "defs":
				inDefs = false
			case end.Name.Local == "g" && inDefs:
				glyph = ""
			case end.Name.Local == "g":
				fills, seals = fills[:len(fills)-1], seals[:len(seals)-1]
			}
			continue
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		at := map[string]string{}
		for _, a := range el.Attr {
			at[a.Name.Local] = a.Value
		}
		name := el.Name.Local
		switch {
		case name == "svg" && !seen:
			seen = true
			w, ok1 := shapeNumber(at["width"])
			h, ok2 := shapeNumber(at["height"])
			if !ok1 || !ok2 {
				return nil, refuse("a sheet with no size")
			}
			pg.w, pg.h = w, h
		case !seen:
			return nil, refuse("no svg element")
		case name == "defs":
			inDefs = true
		case inDefs && name == "g":
			if id := at["id"]; strings.HasPrefix(id, "glyph-") {
				glyph = id
				glyphs[id] = nil // a space is a glyph with no path
			}
		case inDefs && name == "path" && glyph != "":
			segs, ok := parseShapePath(at["d"])
			if !ok {
				return nil, refuse("a glyph's path")
			}
			glyphs[glyph], texts[glyph] = segs, writeShapePath(segs, 0, 0)
		case inDefs && name == "image":
			// Drawn only where a <use> names it, as the box it covers. An attribute this does not name leaves it out,
			// and a use of it then refuses the page.
			known := true
			for k := range at {
				known = known && (k == "id" || k == "x" || k == "y" || k == "width" || k == "height" || k == "href" ||
					k == "transform" || k == "preserveAspectRatio")
			}
			if b, ok := shapeRectOf(at); ok && known && at["id"] != "" {
				images[at["id"]] = b
			}
			if err := d.Skip(); err != nil {
				return nil, fmt.Errorf("%w: %v", errShapeRefused, err)
			}
		case inDefs && name == "filter":
			// cairo's filters change colour within the element's own box; one that names any other region is not known.
			if at["id"] != "" && at["x"] == "0%" && at["y"] == "0%" && at["width"] == "100%" && at["height"] == "100%" &&
				(at["filterUnits"] == "" || at["filterUnits"] == "objectBoundingBox") {
				filters[at["id"]] = true
			}
			if err := d.Skip(); err != nil {
				return nil, fmt.Errorf("%w: %v", errShapeRefused, err)
			}
		case inDefs:
			// A clip, a mask or a gradient: drawn only by what names it.
			if err := d.Skip(); err != nil {
				return nil, fmt.Errorf("%w: %v", errShapeRefused, err)
			}
		case name == "g":
			var fill paint
			if len(fills) > 0 {
				fill = fills[len(fills)-1]
			}
			seal := sealed()
			for k, v := range at {
				switch {
				case k == "fill":
					if fill.themed, fill.rgb, ok = shapeColours(v); !ok {
						return nil, refuse("a colour")
					}
				case k == "fill-opacity" && v == "1":
				case k == "fill-opacity" || k == "opacity" || k == "clip-path" || k == "mask":
					// What it holds is drawn in part, or within a region: never outside its own marks' boxes.
					seal = true
				case k == "filter" && filterRef(v, filters) != "":
					seal = true
				default:
					return nil, refuse("a group's " + k)
				}
			}
			fills, seals = append(fills, fill), append(seals, seal)
		case name == "use":
			t, moved, seal := [6]float64{1, 0, 0, 1, 0, 0}, false, sealed()
			for k, v := range at {
				switch {
				case k == "href" || k == "x" || k == "y":
				case k == "transform":
					if t, ok = shapeMatrix(v); !ok {
						return nil, refuse("a use's transform")
					}
					moved = true
				case k == "clip-path" || k == "mask" || k == "opacity":
					seal = true
				case k == "filter" && filterRef(v, filters) != "":
					seal = true
				default:
					return nil, refuse("a use's " + k)
				}
			}
			id, isRef := strings.CutPrefix(at["href"], "#")
			segs, isGlyph := glyphs[id]
			picture, isPicture := images[id]
			xy := func(k string) (float64, bool) { // absent is 0, as SVG reads it
				if v, ok := at[k]; ok {
					return shapeNumber(v)
				}
				return 0, true
			}
			x, ok1 := xy("x")
			y, ok2 := xy("y")
			if !isRef || !isGlyph && !isPicture || !ok1 || !ok2 {
				return nil, refuse("a use of nothing the page names")
			}
			if isGlyph && !moved && !seal {
				if len(fills) == 0 || fills[len(fills)-1].themed == "" {
					return nil, refuse("a glyph with no paint")
				}
				if len(segs) == 0 {
					continue // a space
				}
				b := shapeBox(segs)
				f := fills[len(fills)-1]
				add(shapeMark{glyph: texts[id], x: x, y: y, fill: f.themed, rgb: f.rgb,
					box: [4]float64{b[0] + x, b[1] + y, b[2] + x, b[3] + y}})
				continue
			}
			b := picture
			if isGlyph {
				if len(segs) == 0 {
					continue
				}
				b = shapeBox(segs)
			}
			// A glyph turned or set through a clip, or a picture: only where it stands is read.
			add(shapeMark{uncarried: true, box: mapBox(t, [4]float64{b[0] + x, b[1] + y, b[2] + x, b[3] + y})})
		case name == "image" || name == "rect":
			for k, v := range at {
				switch {
				case k == "id" || k == "x" || k == "y" || k == "width" || k == "height" || k == "transform" ||
					k == "clip-path" || k == "mask" || k == "opacity" || k == "fill" || k == "fill-opacity" ||
					name == "image" && (k == "href" || k == "preserveAspectRatio"):
				case k == "filter" && filterRef(v, filters) != "":
				default:
					return nil, refuse("a " + name + "'s " + k) // a pen, say, reaches outside the box
				}
			}
			b, ok := shapeRectOf(at)
			if !ok {
				return nil, refuse("a " + name + " of no size")
			}
			add(shapeMark{uncarried: true, box: b})
		case name == "path":
			m, err := shapePathMark(at)
			if err != nil {
				return nil, err
			}
			if m != nil {
				add(*m)
			}
		default:
			return nil, refuse("a " + name)
		}
	}
}

// shapePathMark reads one drawn path, its points moved into the sheet's own space.
func shapePathMark(at map[string]string) (*shapeMark, error) {
	refuse := func(what string) (*shapeMark, error) { return nil, fmt.Errorf("%w: %s", errShapeRefused, what) }
	m := &shapeMark{miter: 4}
	t := [6]float64{1, 0, 0, 1, 0, 0}
	ok := true
	d := ""
	for k, v := range at {
		switch k {
		case "d":
			d = v
		case "fill":
			m.fill, m.rgb, ok = shapeColours(v)
		case "stroke":
			m.stroke, m.strokeRGB, ok = shapeColours(v)
		case "fill-rule":
			m.evenOdd, ok = v == "evenodd", v == "evenodd" || v == "nonzero"
		case "fill-opacity", "stroke-opacity":
			m.uncarried = m.uncarried || v != "1"
		case "stroke-dasharray", "stroke-dashoffset":
			m.uncarried = true
		case "stroke-width":
			m.width, ok = shapeNumber(v)
		case "stroke-miterlimit":
			m.miter, ok = shapeNumber(v)
		case "stroke-linecap":
			m.lineCap, ok = v, v == "butt" || v == "round" || v == "square"
		case "stroke-linejoin":
			m.join, ok = v, v == "miter" || v == "round" || v == "bevel"
		case "transform":
			t, ok = shapeMatrix(v)
		case "clip-path", "mask":
			m.uncarried = true // what it leaves of the path is not known, and is within the path's box
		default:
			ok = false
		}
		if !ok {
			return refuse("a path's " + k)
		}
	}
	segs, ok := parseShapePath(d)
	if !ok {
		return refuse("a path")
	}
	if len(segs) == 0 || m.fill == "" && m.stroke == "" {
		return nil, nil
	}
	for i := range segs {
		for k := range segs[i].points() {
			p := segs[i].p[k]
			segs[i].p[k] = [2]float64{t[0]*p[0] + t[2]*p[1] + t[4], t[1]*p[0] + t[3]*p[1] + t[5]}
		}
	}
	m.segs, m.box = segs, shapeBox(segs)
	if m.stroke != "" {
		// A pen is a circle only under a matrix that scales every way alike; another would need the matrix written out.
		sx, sy, dot := math.Hypot(t[0], t[1]), math.Hypot(t[2], t[3]), t[0]*t[2]+t[1]*t[3]
		if math.Abs(sx-sy) > 1e-3*sx || math.Abs(dot) > 1e-3*sx*sx || m.width < 0 {
			return refuse("a pen no circle draws")
		}
		m.width *= sx
		reach := m.width / 2
		if m.join != "round" && m.join != "bevel" {
			reach *= math.Max(1, m.miter)
		}
		m.box = [4]float64{m.box[0] - reach, m.box[1] - reach, m.box[2] + reach, m.box[3] + reach}
	}
	return m, nil
}

func shapeMatrix(s string) ([6]float64, bool) {
	var t [6]float64
	in, ok := strings.CutPrefix(s, "matrix(")
	in, ok2 := strings.CutSuffix(in, ")")
	parts := strings.Split(in, ",")
	if !ok || !ok2 || len(parts) != 6 {
		return t, false
	}
	for i, p := range parts {
		if t[i], ok = shapeNumber(strings.TrimSpace(p)); !ok {
			return t, false
		}
	}
	return t, true
}

// cut is the rectangle x0, y0, x1, y1 of the sheet as a formula's shapes: everything whose box reaches into it, in the
// order it is drawn, the frame cutting what crosses it as the PNG's edge does. ok is false where the picture is the
// honest answer: nothing drawn there (a scan, a bitmap font), too much, or a mark the shapes do not write (uncarried).
//
// A ground laid first under the whole frame, a white sheet or a coloured box, is left out (ADR-266): the words round the
// formula lost their box when the text was read, so the formula is drawn as they are, in the reader's text colour.
// Where some mark cannot take that colour (white, or a filled shape in a colour that is not ink) the formula is written
// in its own colours over a white sheet, as its PNG draws it: black letters on a yellow box would become white letters
// on a yellow box in a dark theme.
func (pg *pageSVG) cut(x0, y0, x1, y1 float64) (*docmodel.FormulaShape, bool) {
	var in []*shapeMark
	for i := range pg.marks {
		m := &pg.marks[i]
		if m.box[2] <= x0 || m.box[0] >= x1 || m.box[3] <= y0 || m.box[1] >= y1 {
			continue
		}
		if m.uncarried {
			return nil, false
		}
		in = append(in, m)
	}
	grounds := 0
	for grounds < len(in) {
		m := in[grounds]
		if m.glyph != "" || m.stroke != "" || m.fill == "" || m.fill == docmodel.ShapeInk || !isShapeRect(m.segs) ||
			m.box[0] > x0 || m.box[1] > y0 || m.box[2] < x1 || m.box[3] < y1 {
			break
		}
		grounds++
	}
	if grounds == len(in) {
		return nil, false
	}
	own := false
	for _, m := range in[grounds:] {
		own = own || m.fill == shapeWhite || m.stroke == shapeWhite || m.glyph == "" && m.fill != "" && m.fill != docmodel.ShapeInk
	}
	out := &docmodel.FormulaShape{Width: x1 - x0, Height: y1 - y0}
	marks := in[grounds:]
	if own {
		marks = in
		out.Marks = append(out.Marks, docmodel.FormulaMark{Fill: shapeWhite, D: writeShapePath([]shapeSeg{
			{op: 'M'}, {op: 'L', p: [3][2]float64{{x1 - x0, 0}}}, {op: 'L', p: [3][2]float64{{x1 - x0, y1 - y0}}},
			{op: 'L', p: [3][2]float64{{0, y1 - y0}}}, {op: 'Z'}}, 0, 0)})
	}
	for _, m := range marks {
		if len(out.Marks) >= formulaShapeMarks {
			return nil, false
		}
		fill, stroke := m.fill, m.stroke
		if own {
			fill, stroke = m.rgb, m.strokeRGB
		}
		k := docmodel.FormulaMark{Fill: fill, EvenOdd: m.evenOdd, Stroke: stroke, StrokeWidth: m.width, Cap: m.lineCap,
			Join: m.join, Miter: m.miter}
		if m.glyph != "" {
			k.Glyph, k.D, k.X, k.Y = true, m.glyph, m.x-x0, m.y-y0
		} else {
			k.D = writeShapePath(m.segs, -x0, -y0)
		}
		out.Marks = append(out.Marks, k)
	}
	return out, true
}

// isShapeRect says the path is one upright rectangle, so its box is its area.
func isShapeRect(segs []shapeSeg) bool {
	var pts [][2]float64
	for _, s := range segs {
		switch s.op {
		case 'M', 'L':
			pts = append(pts, s.p[0])
		case 'C':
			return false
		}
	}
	for len(pts) > 4 && pts[len(pts)-1] == pts[0] { // closed by hand, or cairo's own "Z M x y" back at the start
		pts = pts[:len(pts)-1]
	}
	if len(pts) != 4 {
		return false
	}
	for i := range pts {
		a, b := pts[i], pts[(i+1)%4]
		if (a[0] == b[0]) == (a[1] == b[1]) {
			return false
		}
	}
	return true
}

// shapeWeight is about what a formula's shapes add to the export, for the export's byte budget: each mark's own text,
// and a glyph's outline as a reference to it.
func shapeWeight(s *docmodel.FormulaShape) int64 {
	n := int64(0)
	for _, m := range s.Marks {
		n += 48
		if !m.Glyph {
			n += int64(len(m.D))
		}
	}
	return n
}

// shapesOfPage writes page p as SVG through the crop's own door and reads it. The sheet must be the page the map
// describes, w by h points, or it is refused.
func shapesOfPage(ctx context.Context, exe string, dir *tempdir.Dir, in string, page int, w, h float64, spent *time.Duration) (*pageSVG, error) {
	out := dir.Join(fmt.Sprintf("page-%d.svg", page))
	var pg *pageSVG
	err := ImportGate.RunWait(ctx, formulaCropTimeout, nil, func(bctx context.Context) error {
		began := time.Now()
		defer func() { *spent += time.Since(began) }()
		body, err := runFormulaCrop(bctx, exe, pdftocairoShapeArgs(in, out, page), dir, out)
		if err != nil {
			return err
		}
		if len(body) > formulaShapeBytes {
			return fmt.Errorf("%w: %d bytes", errShapeRefused, len(body))
		}
		if pg, err = readPageSVG(bytes.NewReader(body)); err != nil {
			return err
		}
		if math.Abs(pg.w-w) > 0.5 || math.Abs(pg.h-h) > 0.5 {
			return fmt.Errorf("%w: a sheet %gx%g for a page %gx%g", errShapeRefused, pg.w, pg.h, w, h)
		}
		return nil
	})
	_ = os.Remove(out)
	if err != nil {
		return nil, err
	}
	return pg, nil
}
