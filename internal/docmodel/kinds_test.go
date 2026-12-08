package docmodel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"testing"
)

// TestAllKindsIsTheConstBlock holds AllKinds to the Kind const block, read from the source (PLAN-pdf-maths D7's census
// pin): a kind added to the block and not to the list — which the writers' kind census reads — fails here.
func TestAllKindsIsTheConstBlock(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "docmodel.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "Kind" {
				for _, n := range vs.Names {
					declared = append(declared, n.Name)
				}
			}
		}
	}
	if len(declared) < 6 {
		t.Fatalf("stimulus: read %d Kind constants from docmodel.go, want the block", len(declared))
	}
	byName := map[string]Kind{"Heading": Heading, "Paragraph": Paragraph, "ListItem": ListItem, "Table": Table, "Figure": Figure, "Formula": Formula}
	if len(declared) != len(AllKinds) {
		t.Fatalf("the const block declares %v, AllKinds holds %d", declared, len(AllKinds))
	}
	for i, name := range declared {
		k, ok := byName[name]
		if !ok {
			t.Errorf("Kind %s is declared and this census does not know it: add it to AllKinds and here", name)
			continue
		}
		if AllKinds[i] != k {
			t.Errorf("AllKinds[%d] = %q, the block's %d-th is %s", i, AllKinds[i], i, name)
		}
	}
	// Pinned outside the census, so a census that read nothing cannot pass.
	if len(AllKinds) != 6 {
		t.Errorf("AllKinds holds %d kinds, pinned at 6", len(AllKinds))
	}
}

// TestEveryFormulaOutcomeIsCountedOnce: each outcome and cause of D6's table moves exactly one counter, every counter is
// reached by one word (a word outside the table by Unknown), and Total sums every counter.
func TestEveryFormulaOutcomeIsCountedOnce(t *testing.T) {
	words := [][2]string{{MathOutcomeMathML, ""}, {MathOutcomePicture, ""}}
	for _, c := range []string{MathCauseNotAsked, MathCauseNoTool, MathCauseToolFailed, MathCauseOverMemory, MathCauseTooLarge,
		MathCauseOverBudget, MathCauseOverPixels, MathCauseToolStopped, MathCauseOverExportBudget, MathCauseUnconsumedGlyph,
		MathCauseAmbiguous, MathCauseUnsupported, MathCauseOverBound, MathCauseNoRegion, "no-such-cause"} {
		words = append(words, [2]string{MathOutcomeAltOnly, c})
	}
	ty := reflect.TypeOf(FormulaOutcomes{})
	if len(words) != ty.NumField() {
		t.Fatalf("%d words for %d counters: a counter or a word was added without the other", len(words), ty.NumField())
	}
	reached := map[int]bool{}
	var all FormulaOutcomes
	for _, w := range words {
		var f FormulaOutcomes
		f.Count(w[0], w[1])
		all.Count(w[0], w[1])
		v := reflect.ValueOf(f)
		moved := -1
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).Int() != 0 {
				if moved >= 0 || v.Field(i).Int() != 1 {
					t.Fatalf("%v moved more than one counter", w)
				}
				moved = i
			}
		}
		if moved < 0 || reached[moved] {
			t.Fatalf("%v moved no counter, or one another word moves (%d)", w, moved)
		}
		reached[moved] = true
		if f.Total() != 1 {
			t.Errorf("%v: Total %d, want 1 (Total misses %s)", w, f.Total(), ty.Field(moved).Name)
		}
	}
	if all.Total() != len(words) {
		t.Errorf("Total %d, want %d", all.Total(), len(words))
	}
}
