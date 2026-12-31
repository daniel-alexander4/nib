package docmodel

import "strconv"

// FormulaShape is a formula as shapes instead of a picture (ADR-263): what the page draws inside the formula's
// rectangle, in points from its top-left corner. The web page and the e-book write it as inline SVG. `pdfops` makes one,
// from numbers it read, and never from another program's text.
type FormulaShape struct {
	Width, Height float64
	// WidthPt and HeightPt are the size it stood at on its page, `/UserUnit` in them, as a picture's are.
	WidthPt, HeightPt float64
	Marks             []FormulaMark
}

// FormulaMark is one glyph or one path. D is path data (M, L, C, Z and numbers); a glyph's stands at X, Y and is the
// same text wherever that glyph is drawn, so a writer can keep it once.
type FormulaMark struct {
	Glyph       bool
	D           string
	X, Y        float64
	Fill        string // ShapeInk, "#rrggbb", or "" for none
	EvenOdd     bool
	Stroke      string
	StrokeWidth float64
	Cap, Join   string
	Miter       float64
}

// ShapeInk is the colour of the text round the formula, whatever the reader's theme makes that.
const ShapeInk = "currentColor"

// ShapeNumber is a coordinate to a hundredth of a point, with no trailing zeros.
func ShapeNumber(v float64) string {
	n := int64(v*100 + 0.5)
	if v < 0 {
		n = -int64(-v*100 + 0.5)
	}
	return strconv.FormatFloat(float64(n)/100, 'f', -1, 64)
}
