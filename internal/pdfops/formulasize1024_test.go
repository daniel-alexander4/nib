package pdfops

import "testing"

// TestAFormulaIsSizedByItsLine is /pending 1024: a formula's Size is its line's type size, so an inline formula made
// only of script-size glyphs (an inline \frac12, 7 pt in a 10 pt sentence) is sized against its words, not against its
// own small glyphs, which would draw it about 1.4 times too large (on a 12 pt calculus book the two readings differ on
// 12 of 7,575 formulas). Both cuts of a line (styled and unstyled) carry it. The paired arm: a display on a line of its
// own takes its own size.
func TestAFormulaIsSizedByItsLine(t *testing.T) {
	sp := displaySpace{box: [4]float64{0, 0, 200, 200}, w: 200, h: 200}
	formula := textRun{text: "1/2", x: 60, y: 100, size: 7, math: 1, mathBox: [4]float64{60, 96, 66, 108}}
	prose := textRun{text: "half is ", x: 20, y: 100, size: 10}
	styled := textLine{text: "half is 1/2", runs: []textRun{prose, formula}, starts: []int{0, 8}, size: 10}
	unstyled := textLine{text: "half is 1/2", runs: []textRun{prose, formula}, starts: []int{0, 99}, size: 10}
	display := textLine{text: "1/2", runs: []textRun{{text: "1/2", x: 60, y: 100, size: 12, math: 1, display: true, mathBox: [4]float64{60, 90, 80, 110}}},
		starts: []int{0}, size: 12}
	for _, c := range []struct {
		name string
		ln   textLine
		want float64
	}{
		{"inline, styled cut", styled, 10},
		{"inline, unstyled cut", unstyled, 10},
		{"display", display, 12},
	} {
		n := 0
		var got *ExportMath
		for _, s := range exportParagraph(sp, PageLinkSet{}, []textLine{c.ln}, false, &n).Spans {
			if s.Math != nil {
				got = s.Math
			}
		}
		if got == nil {
			t.Fatalf("%s: no formula span", c.name)
		}
		if got.Size != c.want {
			t.Errorf("%s: Size %v, want the line's %v", c.name, got.Size, c.want)
		}
	}
}
