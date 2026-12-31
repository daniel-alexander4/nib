package pdfops

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/tempdir"
	"nib/internal/testpdf"

	ivector "golang.org/x/image/vector"
)

const shapeHead = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="100" height="100">` +
	`<defs><g><g id="glyph-0-0"><path d=""/></g><g id="glyph-0-1"><path d="M 0 -5 L 4 -5 L 4 0 L 0 0 Z M 0 -5 "/></g></g><clipPath id="clip-0"><path d="M 0 0 L 1 0 Z"/></clipPath>` +
	`<image id="source-1" x="0" y="0" width="10" height="20" xlink:href="data:image/png;base64,AA"/>` +
	`<filter id="filter-remove-color" x="0%" y="0%" width="100%" height="100%"><feColorMatrix/></filter>` +
	`<filter id="filter-wide" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur/></filter></defs>`
const shapeInkG = `<g fill="rgb(0%, 0%, 0%)" fill-opacity="1"><use xlink:href="#glyph-0-1" x="20" y="30"/><use xlink:href="#glyph-0-0" x="26" y="30"/></g>`

func svgOf(t *testing.T, body string) *pageSVG {
	t.Helper()
	pg, err := readPageSVG(strings.NewReader(shapeHead + body + "</svg>"))
	if err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return pg
}

// TestAPageOfShapesIsReadOnlyThroughItsList (ADR-263): what pdftocairo wrote is a stranger's document re-told, so an
// element, attribute or value the reader does not name refuses the page. Each row is the good page plus one thing.
func TestAPageOfShapesIsReadOnlyThroughItsList(t *testing.T) {
	const line = `<path fill="none" stroke-width="0.4" stroke-linecap="butt" stroke-linejoin="miter" stroke="rgb(0%, 0%, 0%)" stroke-opacity="1" stroke-miterlimit="10" d="M 1 1 L 9 1 " transform="matrix(1, 0, 0, -1, 10, 40)"/>`
	if pg := svgOf(t, shapeInkG+line); len(pg.marks) != 2 {
		t.Fatalf("the good page reads %d marks, want a glyph and a line (the space draws nothing)", len(pg.marks))
	}
	for name, extra := range map[string]string{
		"a script":              `<script>alert(1)</script>`,
		"a foreign object":      `<foreignObject><p/></foreignObject>`,
		"a picture with a pen":  `<image x="0" y="0" width="9" height="9" stroke="rgb(0%, 0%, 0%)" xlink:href="data:image/png;base64,AA"/>`,
		"a picture of no size":  `<image x="0" y="0" xlink:href="data:image/png;base64,AA"/>`,
		"a use of nothing":      `<use xlink:href="#source-9" transform="matrix(1, 0, 0, 1, 0, 0)"/>`,
		"a wide filter":         `<use xlink:href="#source-1" filter="url(#filter-wide)" transform="matrix(1, 0, 0, 1, 0, 0)"/>`,
		"a turned group":        `<g transform="matrix(0, 1, -1, 0, 0, 0)"><use xlink:href="#glyph-0-1" x="1" y="1"/></g>`,
		"an event on a path":    strings.Replace(line, `<path `, `<path onload="alert(1)" `, 1),
		"a gradient":            strings.Replace(line, `fill="none"`, `fill="url(#g)"`, 1),
		"a relative path":       strings.Replace(line, `M 1 1 L 9 1 `, `m 1 1 l 9 1`, 1),
		"an endless number":     strings.Replace(line, `L 9 1`, `L 1e300 1`, 1),
		"no number":             strings.Replace(line, `L 9 1`, `L NaN 1`, 1),
		"a flattened pen":       strings.Replace(line, `matrix(1, 0, 0, -1, 10, 40)`, `matrix(3, 0, 0, -1, 10, 40)`, 1),
		"an unknown glyph":      `<g fill="rgb(0%, 0%, 0%)"><use xlink:href="#glyph-9-9" x="1" y="1"/></g>`,
		"another file's glyph":  `<g fill="rgb(0%, 0%, 0%)"><use xlink:href="http://x/#glyph-0-1" x="1" y="1"/></g>`,
		"a glyph with no paint": `<use xlink:href="#glyph-0-1" x="1" y="1"/>`,
	} {
		if _, err := readPageSVG(strings.NewReader(shapeHead + shapeInkG + extra + "</svg>")); !errors.Is(err, errShapeRefused) {
			t.Errorf("%s: %v, want the page refused", name, err)
		}
	}
	// What a formula's shapes do not write, but whose place is known, is read as the box it is drawn within (ADR-266):
	// it refuses the formulas it reaches, not the page.
	for name, c := range map[string]struct {
		extra string
		box   [4]float64
	}{
		"a picture":          {`<image x="1" y="2" width="9" height="9" xlink:href="data:image/png;base64,AA"/>`, [4]float64{1, 2, 10, 11}},
		"a picture placed":   {`<use xlink:href="#source-1" transform="matrix(2, 0, 0, 0.5, 60, 70)"/>`, [4]float64{60, 70, 80, 80}},
		"a filtered picture": {`<use xlink:href="#source-1" filter="url(#filter-remove-color)" transform="matrix(1, 0, 0, 1, 5, 5)"/>`, [4]float64{5, 5, 15, 25}},
		"a turned glyph":     {`<g fill="rgb(0%, 0%, 0%)"><use xlink:href="#glyph-0-1" x="0" y="0" transform="matrix(0, 1, -1, 0, 50, 50)"/></g>`, [4]float64{50, 50, 55, 54}},
		"a clipped group":    {`<g clip-path="url(#clip-0)"><use xlink:href="#glyph-0-1" x="1" y="10"/></g>`, [4]float64{1, 5, 5, 10}},
		"a clipped glyph":    {`<g fill="rgb(0%, 0%, 0%)"><use xlink:href="#glyph-0-1" x="1" y="10" clip-path="url(#clip-0)"/></g>`, [4]float64{1, 5, 5, 10}},
		"half ink":           {`<g fill="rgb(0%, 0%, 0%)" fill-opacity="0.5"><use xlink:href="#glyph-0-1" x="1" y="10"/></g>`, [4]float64{1, 5, 5, 10}},
		"a filtered group":   {`<g filter="url(#filter-remove-color)"><path fill="rgb(0%, 0%, 0%)" d="M 1 1 L 3 1 L 3 3 Z"/></g>`, [4]float64{1, 1, 3, 3}},
		"a clipped path":     {`<path clip-path="url(#clip-0)" fill="rgb(0%, 0%, 0%)" d="M 1 1 L 3 1 L 3 3 Z"/>`, [4]float64{1, 1, 3, 3}},
		"a masked rectangle": {`<rect x="0" y="0" width="10" height="4" mask="url(#mask-0)" transform="matrix(1, 0, 0, 1, 2, 3)"/>`, [4]float64{2, 3, 12, 7}},
	} {
		pg := svgOf(t, shapeInkG+c.extra)
		last := pg.marks[len(pg.marks)-1]
		if len(pg.marks) != 2 || !last.uncarried || last.box != c.box || pg.marks[0].uncarried {
			t.Errorf("%s: marks %+v, want the glyph carried and one box %v not", name, pg.marks, c.box)
		}
	}
	for name, whole := range map[string]string{"nothing": "", "no svg": "<html/>", "cut short": shapeHead + shapeInkG} {
		if _, err := readPageSVG(strings.NewReader(whole)); !errors.Is(err, errShapeRefused) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
}

// TestAFormulasShapesAreWhatItsRectangleHolds: what is drawn in the rectangle, moved to its corner, in the text's own
// colour where it is ink and in its own where it is not; and no shapes where only a picture is honest.
func TestAFormulasShapesAreWhatItsRectangleHolds(t *testing.T) {
	const red = `<g fill="rgb(100%, 0%, 0%)" fill-opacity="1"><use xlink:href="#glyph-0-1" x="40" y="30"/></g>`
	// One glyph on each side of the rectangle, level with it: every edge has something only it keeps out.
	const far = `<g fill="rgb(0%, 0%, 0%)"><use xlink:href="#glyph-0-1" x="80" y="30"/><use xlink:href="#glyph-0-1" x="5" y="30"/>` +
		`<use xlink:href="#glyph-0-1" x="30" y="12"/><use xlink:href="#glyph-0-1" x="30" y="60"/></g>`
	box := func(fill string, d string) string {
		return `<path fill-rule="nonzero" fill="` + fill + `" fill-opacity="1" d="` + d + `"/>`
	}
	const docmodelInk = "rgb(0%, 0%, 0%)"
	// A dashed line beside the formula, as a figure draws one.
	const dash = `<path fill="none" stroke-width="0.4" stroke-dasharray="3 3" stroke-dashoffset="1" stroke="rgb(0%, 0%, 0%)" d="M 60 25 L 90 25 "/>`
	const sheet = "M 0 0 L 100 0 L 100 100 L 0 100 Z M 0 0"
	const white = "rgb(100%, 100%, 100%)"
	s, ok := svgOf(t, box(white, sheet)+dash+shapeInkG+red+far+box("rgb(13.7%, 12.2%, 12.5%)", "M 20 31 L 30 31 L 30 31.4 L 20 31.4 Z M 20 31")).cut(15, 20, 50, 35)
	if !ok || len(s.Marks) != 3 {
		t.Fatalf("ok %v, marks %+v, want the glyph, the red glyph and the rule", ok, s)
	}
	if m := s.Marks[0]; !m.Glyph || m.X != 5 || m.Y != 10 || m.Fill != docmodel.ShapeInk || m.D != "M0 -5L4 -5L4 0L0 0ZM0 -5" {
		t.Errorf("the glyph is %+v", m)
	}
	if s.Marks[1].Fill != "#ff0000" {
		t.Errorf("the red glyph is %s", s.Marks[1].Fill)
	}
	if m := s.Marks[2]; m.Glyph || m.D != "M5 11L15 11L15 11.4L5 11.4ZM5 11" || m.Fill != docmodel.ShapeInk {
		t.Errorf("the rule in process black is %+v", m)
	}
	if s.Width != 35 || s.Height != 15 {
		t.Errorf("the frame is %gx%g, want 35x15", s.Width, s.Height)
	}
	for name, body := range map[string]string{
		"a dashed line across it":   shapeInkG + strings.Replace(dash, "M 60 ", "M 20 ", 1),
		"a see-through box over it": shapeInkG + strings.Replace(box(docmodelInk, sheet), `fill-opacity="1"`, `fill-opacity="0.3"`, 1),
		"nothing drawn there":       far,
		"only a ground":             box("rgb(100%, 100%, 0%)", sheet) + far,
		"a picture reaching it":     shapeInkG + `<use xlink:href="#source-1" transform="matrix(1, 0, 0, 1, 45, 30)"/>`,
	} {
		if _, ok := svgOf(t, body).cut(15, 20, 50, 35); ok {
			t.Errorf("%s was given as shapes, want the picture", name)
		}
	}
	// A picture beside the formula is no part of it.
	if _, ok := svgOf(t, shapeInkG+`<use xlink:href="#source-1" transform="matrix(1, 0, 0, 1, 60, 30)"/>`).cut(15, 20, 50, 35); !ok {
		t.Error("a picture beside the formula refused it")
	}
	// A ground under the whole frame goes with the box the words round it lost (ADR-266): the letters take the text's
	// colour, white and yellow alike.
	for name, ground := range map[string]string{"a white sheet": white, "a yellow box": "rgb(100%, 100%, 0%)"} {
		s, ok := svgOf(t, box(white, sheet)+box(ground, sheet)+shapeInkG).cut(15, 20, 50, 35)
		if !ok || len(s.Marks) != 1 || s.Marks[0].Fill != docmodel.ShapeInk {
			t.Errorf("%s under the ink: %v %+v, want the one glyph in the text's colour", name, ok, s)
		}
	}
	// Where a mark cannot take the text's colour the formula is written as its picture draws it: its own colours over
	// a white sheet the size of the frame, the ground kept, the ink as drawn.
	for name, c := range map[string]struct {
		body  string
		fills string
	}{
		"white letters on a blue box":    {box("rgb(0%, 0%, 50.2%)", sheet) + strings.Replace(shapeInkG, "rgb(0%, 0%, 0%)", white, 1), "#ffffff #000080 #ffffff"},
		"a white box inside the formula": {shapeInkG + box(white, "M 22 22 L 30 22 L 30 30 L 22 30 Z M 22 22"), "#ffffff #000000 #ffffff"},
		"a white sheet over the ink":     {shapeInkG + box(white, sheet), "#ffffff #000000 #ffffff"},
		"a white shape that is no sheet": {box(white, "M 0 0 L 100 0 L 0 100 Z M 0 0") + shapeInkG, "#ffffff #ffffff #000000"},
		"a green triangle":               {shapeInkG + box("rgb(0%, 50.2%, 0%)", "M 20 21 L 30 21 L 25 30 Z M 20 21"), "#ffffff #000000 #008000"},
		"ink in process black":           {box(white, "M 22 22 L 30 22 L 30 30 L 22 30 Z M 22 22") + strings.Replace(shapeInkG, "rgb(0%, 0%, 0%)", "rgb(13.7%, 12.2%, 12.5%)", 1), "#ffffff #ffffff #231f20"},
	} {
		s, ok := svgOf(t, c.body).cut(15, 20, 50, 35)
		if !ok {
			t.Errorf("%s was not given as shapes", name)
			continue
		}
		var fills []string
		for _, m := range s.Marks {
			fills = append(fills, m.Fill)
		}
		if got := strings.Join(fills, " "); got != c.fills || s.Marks[0].D != "M0 0L35 0L35 15L0 15Z" || s.Marks[0].Glyph {
			t.Errorf("%s: fills %q, first %+v, want %q over the frame's own sheet", name, got, s.Marks[0], c.fills)
		}
	}
}

// drawShapes rasters a formula's shapes at the crop's own resolution: every fill, and every straight line as the
// rectangle its pen covers. Coverage, 0 to 255.
func drawShapes(t *testing.T, s *docmodel.FormulaShape, w, h int) *image.Alpha {
	t.Helper()
	k := formulaCropDPI / 72.0
	out := image.NewAlpha(image.Rect(0, 0, w, h))
	for _, m := range s.Marks {
		segs, ok := parseShapePath(strings.TrimSpace(strings.NewReplacer("M", " M ", "L", " L ", "C", " C ", "Z", " Z ").Replace(m.D)))
		if !ok {
			t.Fatalf("a mark's own path does not read back: %q", m.D)
		}
		z := ivector.NewRasterizer(w, h)
		at := func(p [2]float64) (float32, float32) { return float32((p[0] + m.X) * k), float32((p[1] + m.Y) * k) }
		if m.Fill != "" {
			for _, g := range segs {
				x, y := at(g.p[0])
				switch g.op {
				case 'M':
					z.MoveTo(x, y)
				case 'L':
					z.LineTo(x, y)
				case 'C':
					x1, y1 := at(g.p[1])
					x2, y2 := at(g.p[2])
					z.CubeTo(x, y, x1, y1, x2, y2)
				case 'Z':
					z.ClosePath()
				}
			}
			z.ClosePath()
		} else {
			for i := 1; i < len(segs); i++ {
				if segs[i].op != 'L' {
					continue
				}
				x0, y0 := at(segs[i-1].p[0])
				x1, y1 := at(segs[i].p[0])
				l := float32(math.Hypot(float64(x1-x0), float64(y1-y0)))
				nx, ny := (y0-y1)/l*float32(m.StrokeWidth*k/2), (x1-x0)/l*float32(m.StrokeWidth*k/2)
				z.MoveTo(x0+nx, y0+ny)
				z.LineTo(x1+nx, y1+ny)
				z.LineTo(x1-nx, y1-ny)
				z.LineTo(x0-nx, y0-ny)
				z.ClosePath()
			}
		}
		z.Draw(out, out.Bounds(), image.Opaque, image.Point{})
	}
	return out
}

// shapeError is the mean difference in ink between a formula's shapes and its PNG, over the PNG's own ink: 0 is the
// same drawing, 1 is one that misses all of it.
func shapeError(t *testing.T, s *docmodel.FormulaShape, data []byte) float64 {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	got := drawShapes(t, s, b.Dx(), b.Dy())
	diff, ink := 0.0, 0.0
	for y := range b.Dy() {
		for x := range b.Dx() {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			want := 255 - float64(r+g+bl)/3/257
			diff += math.Abs(want - float64(got.AlphaAt(x, y).A))
			ink += want
		}
	}
	return diff / math.Max(ink, 1)
}

// TestAFormulasShapesDrawWhatItsPictureDraws: the same region through the real pdftocairo both ways, letters and a rule.
// The paired arm is the region beside it, whose shapes must not pass for this picture.
func TestAFormulasShapesDrawWhatItsPictureDraws(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	pdf, err := testpdf.Text("x + y = z over the lazy dog")
	if err != nil {
		t.Fatal(err)
	}
	pages := exportPagesOf(t, pdf)
	m, err := MapPage(pdf, 1)
	if err != nil || len(m.Text) == 0 {
		t.Fatalf("the fixture's text is not on the map: %v", err)
	}
	r := m.Text[0].Rect
	mid := (r[0] + r[2]) / 2
	left, right := FormulaRequest{Page: 1, Rect: MapRect{r[0], r[1], mid, r[3]}, Baseline: r[3], Size: 10}, FormulaRequest{Page: 1, Rect: MapRect{mid, r[1], r[2], r[3]}, Baseline: r[3], Size: 10}
	pics, err := CropFormulas(context.Background(), pdf, pages, []FormulaRequest{left})
	if err != nil || pics[0].Outcome != docmodel.MathOutcomePicture || pics[0].Shape != nil {
		t.Fatalf("the picture: %v %+v", err, pics)
	}
	left.Shape, right.Shape = true, true
	got, err := CropFormulas(context.Background(), pdf, pages, []FormulaRequest{left, right})
	if err != nil || got[0].Shape == nil || got[1].Shape == nil || got[0].Data != nil || got[0].Outcome != docmodel.MathOutcomePicture {
		t.Fatalf("the shapes: %v %+v", err, got)
	}
	if e := shapeError(t, got[0].Shape, pics[0].Data); e > 0.12 {
		t.Errorf("the shapes differ from the picture by %.3f of its ink", e)
	}
	if e := shapeError(t, got[1].Shape, pics[0].Data); e < 0.5 {
		t.Errorf("the region beside it reads as the same drawing (%.3f): the comparison sees nothing", e)
	}
	if got[0].EmPt != pics[0].EmPt || got[0].DepthPt != pics[0].DepthPt || got[0].Shape.WidthPt != pics[0].WidthPt || got[0].Shape.HeightPt != pics[0].HeightPt {
		t.Errorf("the shapes stand %gx%g pt, depth %g, em %g; the picture %gx%g, %g, %g", got[0].Shape.WidthPt, got[0].Shape.HeightPt,
			got[0].DepthPt, got[0].EmPt, pics[0].WidthPt, pics[0].HeightPt, pics[0].DepthPt, pics[0].EmPt)
	}
}

// TestShapesAreCutFromTheDisplayedPage: the crop door's own geometry fixtures, each way of cutting drawing the same box;
// and a page whose formula stands on a coloured ground still gives it, as the picture it always was.
func TestShapesAreCutFromTheDisplayedPage(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	for name, keys := range map[string]string{"plain": "", "cropped": "/CropBox [100 200 400 600]", "turned": "/Rotate 90",
		"cropped and turned": "/CropBox [100 200 400 600] /Rotate 90", "user unit 2": "/UserUnit 2", "a grey ground": ""} {
		pdf := cropFixture(keys, 150, 300, 100, 40)
		if name == "a grey ground" {
			pdf = bytes.Replace(pdf, []byte("0 g 150"), []byte(".7g 150"), 1) // the same length, so the file stands
		}
		rq, _ := boxRequest(t, pdf, 0.02)
		var c [2]FormulaCrop
		for i, shape := range []bool{false, true} {
			rq.Shape = shape
			got, err := CropFormulas(context.Background(), pdf, exportPagesOf(t, pdf), []FormulaRequest{rq})
			if err != nil || got[0].Outcome != docmodel.MathOutcomePicture {
				t.Fatalf("%s: %v %+v", name, err, got)
			}
			c[i] = got[0]
		}
		if name == "a grey ground" {
			// A grey mark cannot take the text's colour: the formula is its own colours over a white sheet (ADR-266).
			if s := c[1].Shape; s == nil || c[1].Data != nil || len(s.Marks) < 2 || s.Marks[0].Fill != "#ffffff" || !strings.HasPrefix(s.Marks[1].Fill, "#b") {
				t.Errorf("a grey ground: %+v, want shapes in their own colours", c[1].Shape)
			}
			continue
		}
		if c[1].Shape == nil || c[1].Data != nil {
			t.Fatalf("%s: no shapes", name)
		}
		if e := shapeError(t, c[1].Shape, c[0].Data); e > 0.02 || c[1].Shape.WidthPt != c[0].WidthPt {
			t.Errorf("%s: the shapes differ from the picture by %.3f, %g pt wide against %g", name, e, c[1].Shape.WidthPt, c[0].WidthPt)
		}
	}
}

// TestAToolThatWritesNoSVGCostsNoFormula: three failed pages and shapes are not asked for again; every formula is still
// cut, and none of the failures counts towards the tool being stopped.
func TestAToolThatWritesNoSVGCostsNoFormula(t *testing.T) {
	withFakeTool(t, "exit 0")
	perCropOnly(t)
	pic := tinyPNG(t)
	var calls [][]string
	formulaCropRun = func(_ context.Context, _ string, args []string, _ *tempdir.Dir, _ string) ([]byte, error) {
		calls = append(calls, args)
		if args[0] == "-svg" {
			return nil, errors.New("no such output")
		}
		return pic, nil
	}
	t.Cleanup(func() { formulaCropRun = nil })
	var pages []ExportPage
	var reqs []FormulaRequest
	for p := 1; p <= 5; p++ {
		pages = append(pages, ExportPage{Page: p, Width: 612, Height: 792, UserUnit: 1})
		reqs = append(reqs, FormulaRequest{Page: p, Rect: MapRect{0.1, 0.1, 0.2, 0.2}, Baseline: 0.2, Shape: true})
	}
	got, err := CropFormulas(context.Background(), []byte("%PDF"), pages, reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range got {
		if c.Outcome != docmodel.MathOutcomePicture || c.Shape != nil {
			t.Errorf("formula %d: %s/%s", i, c.Outcome, c.Cause)
		}
	}
	svg := 0
	for _, a := range calls {
		if a[0] == "-svg" {
			svg++
		}
	}
	if svg != 3 || len(calls) != 8 {
		t.Errorf("%d processes, %d of them for SVG; want 8 and 3", len(calls), svg)
	}
}

// TestThePixelCapIsAPicturesAlone (ADR-266): shapes are cut from numbers, so a formula too large to draw as a PNG is
// still given as shapes; the picture asked for the same formula is over-pixels.
func TestThePixelCapIsAPicturesAlone(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	pdf := cropFixture("", 150, 300, 100, 40)
	rq, _ := boxRequest(t, pdf, 0.02)
	old := formulaCropPixels
	formulaCropPixels = 1
	t.Cleanup(func() { formulaCropPixels = old })
	for _, shape := range []bool{true, false} {
		rq.Shape = shape
		got, err := CropFormulas(context.Background(), pdf, exportPagesOf(t, pdf), []FormulaRequest{rq})
		if err != nil {
			t.Fatal(err)
		}
		switch c := got[0]; {
		case shape && (c.Outcome != docmodel.MathOutcomePicture || c.Shape == nil):
			t.Errorf("shapes over the pixel cap: %+v, want shapes", c)
		case !shape && c.Cause != docmodel.MathCauseOverPixels:
			t.Errorf("a picture over the pixel cap: %+v, want over-pixels", c)
		}
	}
	// Shapes asked for and refused for the page: the picture it falls back to is over the cap.
	oldBytes := formulaShapeBytes
	formulaShapeBytes = 1
	t.Cleanup(func() { formulaShapeBytes = oldBytes })
	rq.Shape = true
	got, err := CropFormulas(context.Background(), pdf, exportPagesOf(t, pdf), []FormulaRequest{rq})
	if err != nil || got[0].Shape != nil || got[0].Cause != docmodel.MathCauseOverPixels {
		t.Errorf("shapes refused, a picture over the cap: %v %+v, want over-pixels", err, got)
	}
}
