package pdfops

import (
	"strings"
	"testing"
)

// TestATeXDeltaInAFormulaIsTheGreekLetter — /pending 1023. pdfTeX's ToUnicode reads Computer Modern's `Delta` as
// U+2206 INCREMENT; inside a formula it is TeX's \Delta, so the formula says Δ — and an upright one in prose seeds a
// formula as the other upright capitals do (ADR-236), while prose that is no formula keeps the document's text.
func TestATeXDeltaInAFormulaIsTheGreekLetter(t *testing.T) {
	where := mathGlyphRun("where", "CMR10", 40, 500, 10, 5)
	delta := mathGlyphRun("∆", "CMR10", 70, 500, 10, 8)
	x := mathGlyphRun("x", "CMMI10", 78, 500, 10, 5)
	rest := mathGlyphRun("= 1", "CMR10", 85, 500, 10, 5)
	mc := mathCarveOf([]textRun{where, delta, x, rest})
	if len(mc.formulas) != 1 || !strings.Contains(mc.formulas[0].text, "Δ") || strings.Contains(mc.formulas[0].text, "∆") {
		t.Errorf("formulas %+v, want one whose text holds Δ (U+0394) and no ∆", mc.formulas)
	}

	lone := mathGlyphRun("∆", "XYZABC+CMR10", 70, 500, 10, 8)
	mc = mathCarveOf([]textRun{mathGlyphRun("the", "CMR10", 40, 500, 10, 5), lone, mathGlyphRun("term", "CMR10", 85, 500, 10, 5)})
	if len(mc.formulas) != 1 || mc.formulas[0].text != "Δ" {
		t.Errorf("a lone upright TeX ∆ in prose: formulas %+v, want one reading Δ", mc.formulas)
	}

	unit := mathGlyphRun("µm", "CMR10", 70, 500, 10, 5)
	out, _, mc := carveMaths([]textRun{mathGlyphRun("5", "CMR10", 60, 500, 10, 5), unit}, nil)
	if len(mc.formulas) != 0 {
		t.Errorf("a unit's µ in the roman face was taken as a formula: %+v", mc.formulas)
	}
	var texts []string
	for _, r := range out {
		texts = append(texts, r.text)
	}
	if got := strings.Join(texts, "|"); got != "5|µm" {
		t.Errorf("prose reads %q, want the document's own 5|µm", got)
	}
}

func TestTeXGreekReadsTeXFacesOnly(t *testing.T) {
	for _, c := range []struct{ font, in, want string }{
		{"CMMI10", "∆Ωµ", "ΔΩμ"},
		{"ABCDEF+CMR10", "∆Ωµ", "ΔΩµ"}, // a roman µ may be a unit's
		{"LMRoman10-Regular", "∆", "Δ"},
		{"LMMathItalic10-Regular", "µ", "μ"},
		{"ArialMT", "∆Ωµ", "∆Ωµ"},
		{"CambriaMath", "∆", "∆"},
		{"CMMI10", "x+y", "x+y"},
	} {
		if got := texGreek(c.font, c.in); got != c.want {
			t.Errorf("texGreek(%s, %q) = %q, want %q", c.font, c.in, got, c.want)
		}
	}
}
