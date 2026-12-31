package epub

import (
	"context"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/docwrite/wtest"
)

// TestABookOfShapedFormulasPassesEpubcheck (ADR-263): the manifest declares that its content document holds SVG, which
// EPUB 3 requires, and only then; a book that holds nothing but a drawn formula is not an empty one.
func TestABookOfShapedFormulasPassesEpubcheck(t *testing.T) {
	const item = `<item id="content" href="content.xhtml" media-type="application/xhtml+xml"`
	m := &docmodel.Math{Outcome: docmodel.MathOutcomePicture, EmPt: 10, Shape: &docmodel.FormulaShape{Width: 20, Height: 10, WidthPt: 20, HeightPt: 10,
		Marks: []docmodel.FormulaMark{{Glyph: true, D: "M0 -5L4 -5L4 0ZM0 -5", X: 1, Y: 6, Fill: docmodel.ShapeInk},
			{D: "M1 8L11 8", Stroke: "#ff0000", StrokeWidth: 0.4, Cap: "butt", Join: "miter", Miter: 10}}}}
	d := docmodel.Document{Meta: docmodel.Meta{Title: "F", Lang: "en", Dir: "ltr"}, Blocks: []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "Take "}, {Text: "x", Math: m}, {Text: " now."}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "x", Math: m}}}}}
	pkg := write(t, d)
	pkg.WellFormed(t)
	if opf := string(pkg.Files["OEBPS/content.opf"]); !strings.Contains(opf, item+` properties="svg"/>`) {
		t.Errorf("the manifest does not say the content holds SVG:\n%s", opf)
	}
	if opf := string(write(t, wtest.Formulas()).Files["OEBPS/content.opf"]); !strings.Contains(opf, item+`/>`) {
		t.Errorf("a book with no drawing declares one:\n%s", opf)
	}
	out, err := Write(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	wtest.EpubCheck(t, out)
	alone, err := Write(context.Background(), docmodel.Document{Meta: d.Meta, Blocks: d.Blocks[1:]})
	if err != nil || len(alone) == 0 {
		t.Errorf("a book of one drawn formula was called empty (%v)", err)
	}
}
