package pdfops

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"nib/internal/mathml"
)

// The parser score's own rules (P03.S01 T05), each on a stimulus built here, asserted before its response.

func TestClopperPearsonMatchesItsClosedForms(t *testing.T) {
	// 0 of n: the upper bound is 1-(1-c)^(1/n) (D10's "0/300 → 0.99%"); n of n: the lower bound is (1-c)^(1/n).
	for _, n := range []int{100, 300, 1000} {
		if got, want := clopperPearsonUpper(0, n, 0.95), 1-math.Pow(0.05, 1/float64(n)); math.Abs(got-want) > 1e-9 {
			t.Errorf("upper(0/%d) = %.9f, want %.9f", n, got, want)
		}
		if got, want := clopperPearsonLower(n, n, 0.95), math.Pow(0.05, 1/float64(n)); math.Abs(got-want) > 1e-9 {
			t.Errorf("lower(%d/%d) = %.9f, want %.9f", n, n, got, want)
		}
	}
	if u := clopperPearsonUpper(0, 300, 0.95); u < 0.0099 || u > 0.0100 {
		t.Errorf("D10's figure: 0/300 → %.5f, want 0.0099…", u)
	}
	// An interior value against a binomial tail: P(X ≤ 3 | n=200, p=upper) = 0.05.
	k, n := 3, 200
	p := clopperPearsonUpper(k, n, 0.95)
	tail := 0.0
	for i := 0; i <= k; i++ {
		lg, _ := math.Lgamma(float64(n + 1))
		l1, _ := math.Lgamma(float64(i + 1))
		l2, _ := math.Lgamma(float64(n - i + 1))
		tail += math.Exp(lg - l1 - l2 + float64(i)*math.Log(p) + float64(n-i)*math.Log(1-p))
	}
	if math.Abs(tail-0.05) > 1e-6 {
		t.Errorf("the binomial tail at the upper bound is %.8f, want 0.05", tail)
	}
}

func leaf(el mathml.Element, s string) *mathml.Node {
	n, err := mathml.Leaf(el, s)
	if err != nil {
		panic(err)
	}
	return n
}

func node(el mathml.Element, kids ...*mathml.Node) *mathml.Node {
	n, err := mathml.New(el, kids...)
	if err != nil {
		panic(err)
	}
	return n
}

// TestAFormulaIsPairedOnlyWhereItsLineCountsAgree — D10's alignment: one formula and one region on a line pair; two
// regions for one formula exclude the line; no region is undetected; a region sent elsewhere pairs with nothing.
func TestAFormulaIsPairedOnlyWhereItsLineCountsAgree(t *testing.T) {
	xsq := node(mathml.Math, node(mathml.Sup, leaf(mathml.Ident, "x"), leaf(mathml.Number, "2")))
	l := mathLocated{
		Main:     "paper.tex",
		Lines:    []scannedLines{{Line: 10, EndLine: 10, Located: true}, {Line: 20, EndLine: 21, Located: true}, {Line: 30, EndLine: 30, Located: true}, {Line: 40, EndLine: 40}},
		TeX:      []string{"x^2", "x^2", "y", "z"},
		MathML:   []string{`<math><msup><mi>x</mi><mn>2</mn></msup></math>`, `<math><msup><mi>x</mi><mn>3</mn></msup></math>`, `<math><mi>y</mi></math>`, ""},
		Formulas: []locatedFormula{{Page: 1, SX: 10, Line: 10}, {Page: 1, SX: 10, Line: 20}, {Page: 2, SX: 10, Line: 30}},
	}
	regs := []corpusRect{
		{Page: 1, X0: 0, Y0: 100, X1: 10, Y1: 110, Tree: xsq},                 // line 10: correct
		{Page: 1, X0: 0, Y0: 200, X1: 10, Y1: 210, Tree: xsq},                 // line 21: silently wrong (x^3)
		{Page: 1, X0: 50, Y0: 300, X1: 60, Y1: 310, Parse: "ambiguous"},       // sent to line 99: pairs with nothing
		{Page: 2, X0: 0, Y0: 400, X1: 10, Y1: 410, Parse: "unconsumed-glyph"}, // line 40, unlocated: excluded
	}
	lineAt := map[float64]int{105: 10, 205: 21, 305: 99, 405: 40}
	edit := func(page int, x, y float64) (string, int, error) { return "paper.tex", lineAt[y], nil }
	pr, err := scoreParser(mathSource{id: "s", sha256: strings.Repeat("a", 64)}, l, regs, edit)
	if err != nil {
		t.Fatal(err)
	}
	if !pr.Scored || len(pr.TimesUS) != 4 {
		t.Fatalf("stimulus: scored %v over %d regions", pr.Scored, len(pr.TimesUS))
	}
	got := fmt.Sprintf("aligned=%d excluded=%d/%d undetected=%d", pr.AlignedLines, pr.ExcludedLines, pr.ExcludedForms, pr.Undetected)
	if want := "aligned=2 excluded=1/1 undetected=1"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	var outcomes []string
	for _, f := range pr.Formulas {
		outcomes = append(outcomes, fmt.Sprintf("%d:%s", f.Index, f.Outcome))
	}
	if got, want := strings.Join(outcomes, " "), "0:correct 1:silently-wrong"; got != want {
		t.Errorf("outcomes %s, want %s", got, want)
	}
	// Two regions on line 10's formula: the line is excluded, not paired with the first.
	regs2 := append([]corpusRect{{Page: 1, X0: 5, Y0: 100, X1: 9, Y1: 110, Tree: xsq}}, regs...)
	pr2, _ := scoreParser(mathSource{id: "s", sha256: strings.Repeat("a", 64)}, l, regs2, edit)
	if pr2.ExcludedLines != 2 || pr2.AlignedLines != 1 {
		t.Errorf("a split formula: aligned=%d excluded=%d, want 1 and 2", pr2.AlignedLines, pr2.ExcludedLines)
	}
	// Hand-written regions carry no parse: nothing is scored.
	if pr3, _ := scoreParser(mathSource{}, l, []corpusRect{{Page: 1}}, edit); pr3.Scored {
		t.Error("regions with no parse were scored")
	}
}

func TestAPairIsScoredThreeWaysAndNoReferenceIsLabelled(t *testing.T) {
	src := mathSource{id: "s", sha256: strings.Repeat("b", 64)}
	l := mathLocated{TeX: []string{"a", "a"}, MathML: []string{`<math><mi>a</mi></math>`, ""}}
	a := node(mathml.Math, leaf(mathml.Ident, "a"))
	for name, c := range map[string]struct {
		i    int
		r    corpusRect
		want string
	}{
		"same tree":          {0, corpusRect{Tree: a}, outcomeCorrect},
		"another tree":       {0, corpusRect{Tree: node(mathml.Math, leaf(mathml.Ident, "b"))}, outcomeWrong},
		"refused":            {0, corpusRect{Parse: "ambiguous"}, outcomeRefused},
		"no reference, tree": {1, corpusRect{Tree: a}, outcomeUnreferenced},
	} {
		if got := scorePair(src, l, c.i, c.r).Outcome; got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// A label is for one tree: another tree for the same formula has another key.
	k1 := scorePair(src, l, 0, corpusRect{Tree: a}).Key
	k2 := scorePair(src, l, 0, corpusRect{Tree: node(mathml.Math, leaf(mathml.Ident, "b"))}).Key
	if k1 == k2 {
		t.Error("two trees share a label key")
	}
}

func TestEachConstructIsNamed(t *testing.T) {
	for want, xml := range map[string]string{
		"scripts":       `<msup><mi>x</mi><mn>2</mn></msup>`,
		"fractions":     `<mfrac><mi>a</mi><mi>b</mi></mfrac>`,
		"radicals":      `<msqrt><mi>x</mi></msqrt>`,
		"big-operators": `<munderover><mo>∑</mo><mi>i</mi><mi>n</mi></munderover>`,
		"delimiters":    `<mo>(</mo><mi>x</mi><mo>)</mo>`,
		"accents":       `<mover><mi>x</mi><mo>^</mo></mover>`,
		"arrays":        `<mtable><mtr><mtd><mi>a</mi></mtd></mtr><mtr><mtd><mi>b</mi></mtd></mtr></mtable>`, // one row is a line (Canonical)
	} {
		n, err := mathml.ParseXML([]byte(`<math>` + xml + `</math>`))
		if err != nil {
			t.Fatal(err)
		}
		if got := constructsOf(mathml.Canonical(n)); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v", want, got)
		}
	}
}

// TestTheVerdictReadsTheLabels — D10's go/no-go and its third verdict, each path on its own stimulus.
func TestTheVerdictReadsTheLabels(t *testing.T) {
	mk := func(n, wrong, refused int, sources int) []parsedFormula {
		var fs []parsedFormula
		for i := range n {
			o := outcomeCorrect
			switch {
			case i < wrong:
				o = outcomeWrong
			case i < wrong+refused:
				o = outcomeRefused
			}
			fs = append(fs, parsedFormula{Key: fmt.Sprintf("k%05d", i), Source: fmt.Sprintf("s%d", i%sources), Outcome: o})
		}
		return fs
	}
	labelAll := func(fs []parsedFormula, sample map[string]bool, wrongIsWrong bool) map[string]parserLabel {
		out := map[string]parserLabel{}
		for _, f := range fs {
			switch {
			case f.Outcome == outcomeWrong && wrongIsWrong:
				out[f.Key] = parserLabel{Key: f.Key, Verdict: "wrong"}
			case f.Outcome == outcomeWrong:
				out[f.Key] = parserLabel{Key: f.Key, Verdict: "correct"}
			case sample[f.Key]:
				out[f.Key] = parserLabel{Key: f.Key, Verdict: "correct"}
			}
		}
		return out
	}
	canon := []byte("canonicaliser v1")
	tot := func(fs []parsedFormula) parserTotals {
		return parserTotals{scored: true, alignedLines: len(fs), formulas: fs}
	}
	// 2,000 formulas, none wrong, 400 refused, the sample labelled correct: go.
	fs := mk(2000, 0, 400, 10)
	sample := parserSample(fs, canon)
	if len(sample) != parserSampleSize {
		t.Fatalf("stimulus: a sample of %d", len(sample))
	}
	if v, why, _ := parserVerdict(tot(fs), labelAll(fs, sample, true), sample); v != "go" {
		t.Errorf("a clean corpus: %s (%s)", v, why)
	}
	// The same, with no label file, or one label missing: insufficient.
	if v, _, _ := parserVerdict(tot(fs), nil, sample); v != "insufficient" {
		t.Errorf("no labels: %s", v)
	}
	labels := labelAll(fs, sample, true)
	for k := range sample {
		delete(labels, k)
		break
	}
	if v, why, _ := parserVerdict(tot(fs), labels, sample); v != "insufficient" || !strings.Contains(why, "await a label") {
		t.Errorf("one label missing: %s (%s)", v, why)
	}
	// 999 formulas: insufficient however clean.
	small := mk(999, 0, 0, 10)
	ss := parserSample(small, canon)
	if v, _, _ := parserVerdict(tot(small), labelAll(small, ss, true), ss); v != "insufficient" {
		t.Errorf("999 formulas: %s", v)
	}
	// 20 of 2,000 labelled wrong (1% observed): the upper bound passes 1%, no-go. (400 refused keeps the correct share
	// at 0.79: above ~0.85 the 300-sample's mislabel bound alone, 0.99% of the correct set, passes 1% — the pin's
	// arithmetic, recorded in the plan.)
	fw := mk(2000, 20, 400, 10)
	sw := parserSample(fw, canon)
	if v, why, _ := parserVerdict(tot(fw), labelAll(fw, sw, true), sw); v != "no-go" || !strings.Contains(why, "silently wrong") {
		t.Errorf("1%% wrong: %s (%s)", v, why)
	}
	// The same 20 labelled correct (the canonicaliser missed an equivalence): they count as correct, go.
	if v, why, _ := parserVerdict(tot(fw), labelAll(fw, sw, false), sw); v != "go" {
		t.Errorf("20 canonicaliser misses: %s (%s)", v, why)
	}
	// A mislabel in the sample reaches the bound: 3 of 300 wrong over a corpus scored all correct.
	lm := labelAll(fs, sample, true)
	n := 0
	for k := range sample {
		if n == 3 {
			break
		}
		lm[k] = parserLabel{Key: k, Verdict: "wrong"}
		n++
	}
	if v, why, _ := parserVerdict(tot(fs), lm, sample); v != "no-go" {
		t.Errorf("3 sample mislabels: %s (%s)", v, why)
	}
	// And at 0.99 correct with no mislabel at all, a 300 sample cannot pass: the bound is the pin's, not the parser's.
	fh := mk(2000, 0, 20, 10)
	sh := parserSample(fh, canon)
	if v, _, _ := parserVerdict(tot(fh), labelAll(fh, sh, true), sh); v != "no-go" {
		t.Errorf("0.99 correct, 300 sample: %s, want the pin's no-go", v)
	}
	// A tree a label already calls wrong is wrong when it is scored correct, sampled or not: 20 such outside the
	// sample move a clean corpus to no-go.
	lw := labelAll(fs, sample, true)
	moved := 0
	for _, f := range fs {
		if moved == 20 {
			break
		}
		if f.Outcome == outcomeCorrect && !sample[f.Key] {
			lw[f.Key] = parserLabel{Key: f.Key, Verdict: "wrong"}
			moved++
		}
	}
	if v, why, _ := parserVerdict(tot(fs), lw, sample); v != "no-go" || !strings.Contains(why, "silently wrong") {
		t.Errorf("20 known-wrong trees scored correct: %s (%s)", v, why)
	}
	// A source with no reference makes the run insufficient, however clean the rest.
	rf := tot(fs)
	rf.refFailed, rf.refFailedForms = []string{"x: pandoc: timeout"}, 40
	if v, why, _ := parserVerdict(rf, labelAll(fs, sample, true), sample); v != "insufficient" || !strings.Contains(why, "no reference") {
		t.Errorf("a source with no reference: %s (%s)", v, why)
	}
	// Correct under 60%: 1,000 refused of 2,000.
	fr := mk(2000, 0, 1000, 10)
	sr := parserSample(fr, canon)
	if v, why, _ := parserVerdict(tot(fr), labelAll(fr, sr, true), sr); v != "no-go" || !strings.Contains(why, "correct down to") {
		t.Errorf("half refused: %s (%s)", v, why)
	}
	// Exclusions over 5% of aligned lines: insufficient.
	te := tot(fs)
	te.excludedLines = te.alignedLines/19 + 1
	if v, why, _ := parserVerdict(te, labelAll(fs, sample, true), sample); v != "insufficient" || !strings.Contains(why, "excluded") {
		t.Errorf("exclusions: %s (%s)", v, why)
	}
	// One source over a third: leave-one-source-out is reported.
	f2 := mk(2000, 0, 0, 2)
	s2 := parserSample(f2, canon)
	_, _, lines := parserVerdict(tot(f2), labelAll(f2, s2, true), s2)
	if !strings.Contains(strings.Join(lines, "\n"), "leave-out s0") {
		t.Errorf("two sources of 1,000: no leave-one-out line in %q", lines)
	}
	// A canonicaliser change draws a fresh sample.
	if fresh := parserSample(fs, []byte("canonicaliser v2")); fmt.Sprint(fresh) == fmt.Sprint(sample) {
		t.Error("a canonicaliser change kept the sample")
	}
}
