package html

import (
	"context"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"nib/internal/docmodel"
)

// shapedFormula is x over a rule, the x drawn twice, the second in red.
func shapedFormula() *docmodel.Math {
	x := docmodel.FormulaMark{Glyph: true, D: "M0 -5L4 -5L4 0ZM0 -5", X: 1, Y: 6, Fill: docmodel.ShapeInk}
	red := x
	red.X, red.Fill = 6, "#ff0000"
	return &docmodel.Math{Outcome: docmodel.MathOutcomePicture, EmPt: 10, DepthPt: 3, Shape: &docmodel.FormulaShape{Width: 20, Height: 10, WidthPt: 20, HeightPt: 10,
		Marks: []docmodel.FormulaMark{x, red, {D: "M1 8L11 8", Stroke: docmodel.ShapeInk, StrokeWidth: 0.4, Cap: "butt", Join: "miter", Miter: 10}}}}
}

// TestAShapedFormulaIsDrawnInTheTextsOwnColour (ADR-263): inline in the page, so currentColor is the reader's; named by
// its words for a screen reader; sized as its picture was; each outline written once however many formulas draw it; and
// nothing in the page says black.
func TestAShapedFormulaIsDrawnInTheTextsOwnColour(t *testing.T) {
	m := shapedFormula()
	doc := docmodel.Document{Meta: docmodel.Meta{Title: "F", Lang: "en", Dir: "ltr"}, Blocks: []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "before "}, {Text: `x < "y"`, Math: m}, {Text: " after"}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "x", Math: m}}}}}
	body, pics, _, err := wholeXHTML(context.Background(), doc)
	if err != nil || len(pics) != 0 {
		t.Fatalf("XHTML: %v, %d pictures", err, len(pics))
	}
	for name, out := range map[string]string{"html": string(writeOK(doc)), "xhtml": body} {
		for _, want := range []string{
			`role="img" aria-label="x &lt; &#34;y&#34;" viewBox="0 0 20 10" style="width:2.000em;vertical-align:-0.300em" fill="currentColor">`,
			`aria-label="x" viewBox="0 0 20 10" style="width:2.000em" fill="currentColor">`,
			`<use xlink:href="#nib-g0" x="1" y="6"/><use xlink:href="#nib-g0" x="6" y="6" fill="#ff0000"/>`,
			`<path d="M1 8L11 8" stroke="currentColor" stroke-width="0.4" stroke-linecap="butt" stroke-linejoin="miter" stroke-miterlimit="10" fill="none"/>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: no %s in\n%s", name, want, out)
			}
		}
		if n := strings.Count(out, "M0 -5L4 -5L4 0ZM0 -5"); n != 1 {
			t.Errorf("%s: the outline is written %d times, want once", name, n)
		}
		if strings.Index(out, `id="nib-g0"`) > strings.Index(out, `#nib-g0`) {
			t.Errorf("%s: an outline is used before it is defined", name)
		}
		if strings.Contains(out, "<img") {
			t.Errorf("%s: a shaped formula is also a picture", name)
		}
	}
	d := xml.NewDecoder(strings.NewReader(`<body xmlns:xlink="http://www.w3.org/1999/xlink">` + body + `</body>`))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("the XHTML is not well formed: %v", err)
		}
	}
	// A page with no shapes carries no drawing at all.
	if out := string(writeOK(docmodel.Document{Meta: docmodel.Meta{Title: "F"}, Blocks: []docmodel.Block{{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "x"}}}}})); strings.Contains(out, "<svg") {
		t.Error("a page with no formula holds an <svg>")
	}
}

// TestAShapesStringsAreEscaped: the marks are numbers and enum words by construction, and the writer still does not
// trust that.
func TestAShapesStringsAreEscaped(t *testing.T) {
	m := shapedFormula()
	bad := `"/><script>alert(1)</script>`
	m.Shape.Marks = []docmodel.FormulaMark{{Glyph: true, D: bad, Fill: bad}, {D: bad, Fill: bad, Stroke: bad, Cap: bad, Join: bad}}
	out := string(writeOK(docmodel.Document{Meta: docmodel.Meta{Title: "F"}, Blocks: []docmodel.Block{{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "x", Math: m}}}}}))
	if strings.Contains(out, "<script") || strings.Count(out, "&lt;script") != 7 {
		t.Errorf("a mark's strings are not escaped (%d of 7):\n%s", strings.Count(out, "&lt;script"), out)
	}
}
