package text

import (
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/docwrite/wtest"
)

func TestTextCarriesEveryWordInOrder(t *testing.T) {
	d := wtest.Hostile()
	out := string(writeOK(d))
	got := strings.Fields(out)
	var i int
	for _, w := range wtest.Words(d) {
		for i < len(got) && got[i] != w {
			i++
		}
		if i == len(got) {
			t.Fatalf("word %q missing or out of order in:\n%s", w, out)
		}
		i++
	}
	if strings.ContainsAny(out, "\x00\x01\x08\u0085￾") {
		t.Errorf("a control character survived: %q", out)
	}
	for _, want := range []string{"1. first", "  • nested", "[Picture: Scanned page 3", "Name\tValue | v"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestTextOfNothingIsNil(t *testing.T) {
	if writeOK(docmodel.Document{}) != nil {
		t.Error("an empty document wrote bytes")
	}
}

// TestAFormulaIsItsTextInItsSentence (PLAN-pdf-maths P02.S01 T07, D8): an inline formula is its text inside its
// sentence, a display formula a line of its own.
func TestAFormulaIsItsTextInItsSentence(t *testing.T) {
	d := wtest.Formulas()
	wtest.FormulaStimulus(t, d)
	lines := strings.Split(string(writeOK(d)), "\n")
	has := func(l string) bool {
		for _, x := range lines {
			if x == l {
				return true
			}
		}
		return false
	}
	if !has("The identity "+wtest.InlineFormula+" holds for every right triangle.") || !has(wtest.DisplayFormula) {
		t.Errorf("the text does not carry both formulas: %q", lines)
	}
}
