package pdfops

import (
	"strings"
	"testing"
	"unicode"
)

// The alt-comparison rule for the TeX fixtures' formulas (PLAN-pdf-maths P02.S01 T01), written before the carve-out
// that will be held to it. `expected.json`'s alts were written by hand and are inconsistent about the space TeX sets
// around a binary operator or a relation ("(1−2i)(3+4i)" beside "x − 2"; TeX sets both with medmuskip), so a space
// BESIDE an operator or a bracket symbol is not evidence either way and is ignored. Every other space counts: "sin x"
// is not "sinx", and "x^2 dx" is not "x^2dx".

// altSymbol says whether a rune is an operator or bracket symbol for the rule: a Unicode maths symbol (Sm: + = < > ± ×
// − → ∑ ∫ √ …), an opening or closing bracket (Ps, Pe), or one of the marks the linear text writes as operators — the
// script markers ^ and _, the solidus of a fraction, and the primes.
func altSymbol(r rune) bool {
	return unicode.In(r, unicode.Sm, unicode.Ps, unicode.Pe) || strings.ContainsRune("^_/′″‴", r)
}

// altKey is an alt with white space collapsed to single spaces, trimmed, and every space beside an altSymbol dropped.
func altKey(s string) string {
	rs := []rune(strings.Join(strings.Fields(s), " "))
	var b strings.Builder
	for i, r := range rs {
		if r == ' ' && (altSymbol(rs[i-1]) || altSymbol(rs[i+1])) {
			continue // Fields leaves no leading, trailing or doubled space, so both neighbours exist and are not spaces
		}
		b.WriteRune(r)
	}
	return b.String()
}

// altEqual is the rule: two alts are equal when their keys are.
func altEqual(got, want string) bool { return altKey(got) == altKey(want) }

func TestTheAltRuleIgnoresOnlySpaceBesideAnOperatorOrBracket(t *testing.T) {
	for _, c := range []struct {
		a, b string
		eq   bool
	}{
		{"(1−2i)(3+4i)", "(1 − 2i) (3 + 4i)", true},
		{"x − 2", "x−2", true},
		{"f′(x) = sec^2 x − 2", "f′ (x)=sec^2 x−2", true},
		{"x = (−b ± √(b^2 − 4ac))/(2a).", "x=(−b±√(b^2−4ac))/(2a).", true},
		{"lim_(x→0) (sin x)/(x)", "lim_(x → 0)(sin x) / (x)", true},
		{"∑_(k=1)^n k", "∑ _ (k = 1) ^ n k", true},
		{"  x  =   y ", "x=y", true},
		{"x =\ty", "x = y", true},
		{"sin x", "sinx", false},             // a space between two letters counts
		{"x^2 dx", "x^2dx", false},           // between a digit and a letter
		{"2 sin y", "2sin y", false},         // between a digit and a letter
		{"15 cm^3/sec", "15cm^3/sec", false}, // between a digit and a letter
		{"a, b", "a,b", false},               // a comma is punctuation, not an operator: the space counts
		{"x = y", "x = z", false},            // the rule drops spaces, never characters
		{"(x)", "x", false},
	} {
		if got := altEqual(c.a, c.b); got != c.eq {
			t.Errorf("altEqual(%q, %q) = %v, want %v (keys %q and %q)", c.a, c.b, got, c.eq, altKey(c.a), altKey(c.b))
		}
	}
	// The hand-written alts must be distinct under the rule, or the fixture test could pass one formula's alt for another.
	e := texExpectation(t)
	seen := map[string]int{}
	for i, f := range e.Formulas {
		k := altKey(f.Alt)
		if j, ok := seen[k]; ok {
			t.Errorf("formulas %d and %d have the same alt under the rule (%q)", j+1, i+1, k)
		}
		seen[k] = i
	}
	if len(seen) != 8 {
		t.Errorf("expected.json holds %d distinct alts, want 8", len(seen))
	}
}

// TestTheFixtureOracleNamesEveryRegionAndBlock holds expected.json's P02.S01 half to what was written: a region for
// every formula, the seven blocks of page 1, and one formula block for the one display formula.
func TestTheFixtureOracleNamesEveryRegionAndBlock(t *testing.T) {
	e := texExpectation(t)
	displays := 0
	for i, f := range e.Formulas {
		if strings.TrimSpace(f.Region) == "" {
			t.Errorf("formula %d (%s) has no region", i+1, f.Source)
		}
		if f.Display {
			displays++
		}
	}
	var kinds []string
	formulaBlocks := 0
	for _, b := range e.Blocks {
		kinds = append(kinds, b.Kind)
		if b.Kind == "formula" {
			formulaBlocks++
		}
	}
	if got := strings.Join(kinds, " "); got != "heading paragraph paragraph formula paragraph listitem listitem" {
		t.Errorf("blocks are %q", got)
	}
	if formulaBlocks != displays || displays != 1 {
		t.Errorf("%d formula blocks for %d display formulas; body.tex has one display", formulaBlocks, displays)
	}
}
