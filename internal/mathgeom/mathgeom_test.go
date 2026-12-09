package mathgeom

import (
	"math"
	"sort"
	"strings"
	"testing"

	"nib/internal/mathml"
)

// g is a glyph as TeX sets it: width half its size, the carve-out's band (a quarter em below, three quarters above;
// an extension glyph or a radical sign hanging 1.2 em below).
func g(text string, face Face, x, y, size float64) Glyph {
	lo, hi := y-0.25*size, y+0.75*size
	if face == FaceExtension || text == "√" {
		lo, hi = y-1.2*size, y+0.1*size
	}
	return Glyph{Text: text, Face: face, X0: x, X1: x + 0.5*size, Y: y, Size: size, Lo: lo, Hi: hi}
}

// reference is texmath's MathML for a formula, as pandoc 3.14 writes it, canonicalised.
func reference(t *testing.T, xml string) string {
	t.Helper()
	n, err := mathml.ParseXML([]byte(`<math>` + xml + `</math>`))
	if err != nil {
		t.Fatal(err)
	}
	return mathml.Canonical(n).String()
}

func parsed(t *testing.T, in Input) string {
	t.Helper()
	n, c := Parse(in)
	if c != CauseNone || n == nil {
		t.Fatalf("refused: %q", c)
	}
	return mathml.Canonical(n).String()
}

// TestEachConstructReadsAsTexmathWritesIt — one formula per construct, laid out as TeX lays it out, read to the tree
// texmath writes for its source. The stimulus is the geometry; the oracle is pandoc's own output.
func TestEachConstructReadsAsTexmathWritesIt(t *testing.T) {
	const s, sc = 10.0, 7.0 // text and script size
	for _, c := range []struct {
		name string
		in   Input
		ref  string
	}{
		{"scripts: x^2 + y_i^n", Input{Glyphs: []Glyph{
			g("x", FaceLetters, 0, 0, s), g("2", FaceText, 5.5, 3.6, sc),
			g("+", FaceText, 12, 0, s),
			g("y", FaceLetters, 20, 0, s), g("i", FaceLetters, 25.5, -1.5, sc), g("n", FaceLetters, 25.5, 3.6, sc),
		}}, `<msup><mi>x</mi><mn>2</mn></msup><mo>+</mo><msubsup><mi>y</mi><mi>i</mi><mi>n</mi></msubsup>`},
		{"a fraction: a/b = c", Input{Glyphs: []Glyph{
			g("a", FaceLetters, 1, 4, sc), g("b", FaceLetters, 1, -4.5, sc), g("=", FaceText, 8, 0, s), g("c", FaceLetters, 15, 0, s),
		}, Rules: []Rule{{X0: 0, X1: 5.5, Y: 2.5}}},
			`<mfrac><mi>a</mi><mi>b</mi></mfrac><mo>=</mo><mi>c</mi>`},
		{"a radical and a root: √x + ∛y", Input{Glyphs: []Glyph{
			g("√", FaceSymbols, 0, 0, s), g("x", FaceLetters, 6, 0, s),
			g("+", FaceText, 13, 0, s),
			g("3", FaceText, 19, 4, 5), g("√", FaceSymbols, 20, 0, s), g("y", FaceLetters, 26, 0, s),
		}, Rules: []Rule{{X0: 5, X1: 11, Y: 8.5, Radical: true}, {X0: 25, X1: 31, Y: 8.5, Radical: true}}},
			`<msqrt><mi>x</mi></msqrt><mo>+</mo><mroot><mi>y</mi><mn>3</mn></mroot>`},
		{"a word and a number: sin 3.14", Input{Glyphs: []Glyph{
			g("s", FaceText, 0, 0, s), g("i", FaceText, 5, 0, s), g("n", FaceText, 10, 0, s),
			g("3", FaceText, 18, 0, s), g(".", FaceLetters, 23, 0, s), g("1", FaceText, 26, 0, s), g("4", FaceText, 31, 0, s),
		}}, `<mi mathvariant="normal">sin</mi><mo>&#8289;</mo><mn>3.14</mn>`},
		{"limits in a display: Σ_{i=1}^n i", Input{Display: true, Glyphs: []Glyph{
			g("∑", FaceExtension, 0, 8, 14), g("i", FaceLetters, 1, -12, sc), g("=", FaceText, 4.5, -12, sc), g("1", FaceText, 9, -12, sc),
			g("n", FaceLetters, 4, 12, sc),
			g("i", FaceLetters, 16, 0, s),
		}}, `<munderover><mo>∑</mo><mrow><mi>i</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></munderover><mi>i</mi>`},
		{"a limit under a word: lim_{n→∞} x", Input{Display: true, Glyphs: []Glyph{
			g("l", FaceText, 0, 0, s), g("i", FaceText, 3, 0, s), g("m", FaceText, 6, 0, s),
			g("n", FaceLetters, 0, -8, sc), g("→", FaceSymbols, 4, -8, sc), g("∞", FaceSymbols, 8.5, -8, sc),
			g("x", FaceLetters, 18, 0, s),
		}}, `<munder><mi mathvariant="normal">lim</mi><mrow><mi>n</mi><mo>→</mo><mi>∞</mi></mrow></munder><mi>x</mi>`},
		{"an accent: x̂", Input{Glyphs: []Glyph{g("x", FaceLetters, 0, 0, s), g("ˆ", FaceText, 0.5, 0, s)}},
			`<mover><mi>x</mi><mo accent="true">̂</mo></mover>`},
		{"a matrix: (a b; c d)", Input{Display: true, Glyphs: []Glyph{
			g("(", FaceExtension, 0, 10, s),
			g("a", FaceLetters, 8, 6, s), g("b", FaceLetters, 22, 6, s),
			g("c", FaceLetters, 8, -6, s), g("d", FaceLetters, 22, -6, s),
			g(")", FaceExtension, 32, 10, s),
		}}, `<mrow><mo stretchy="true" form="prefix">(</mo><mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd><mtd><mi>d</mi></mtd></mtr></mtable><mo stretchy="true" form="postfix">)</mo></mrow>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, want := parsed(t, c.in), reference(t, c.ref); got != want {
				t.Errorf("read  %s\ntexmath %s", got, want)
			}
		})
	}
}

// TestWhatTeXDrawsBesideTheFormulaIsReadAsTeXMeantIt — a font's alphabet, a negation slash, a display's number.
func TestWhatTeXDrawsBesideTheFormulaIsReadAsTeXMeantIt(t *testing.T) {
	const s = 10.0
	r := g("R", FaceSymbols, 10, 0, s)
	r.Variant = mathml.DoubleStruck
	slash := g("\u0338", FaceSymbols, 8, 0, s)
	for _, c := range []struct {
		name string
		in   Input
		ref  string
	}{
		{"x ∈ ℝ", Input{Glyphs: []Glyph{g("x", FaceLetters, 0, 0, s), g("∈", FaceSymbols, 5, 0, s), r}},
			`<mi>x</mi><mo>∈</mo><mi mathvariant="double-struck">ℝ</mi>`},
		{"a ≠ b", Input{Glyphs: []Glyph{g("a", FaceLetters, 0, 0, s), slash, g("=", FaceText, 7, 0, s), g("b", FaceLetters, 14, 0, s)}},
			`<mi>a</mi><mo>≠</mo><mi>b</mi>`},
		{"x = 1   (12)", Input{Display: true, Glyphs: []Glyph{g("x", FaceLetters, 0, 0, s), g("=", FaceText, 6, 0, s), g("1", FaceText, 12, 0, s),
			g("(", FaceText, 80, 0, s), g("1", FaceText, 85, 0, s), g("2", FaceText, 90, 0, s), g(")", FaceText, 95, 0, s)}},
			`<mi>x</mi><mo>=</mo><mn>1</mn>`},
		{"a ⇔ b", Input{Glyphs: []Glyph{g("a", FaceLetters, 0, 0, s), g("⇐", FaceSymbols, 7, 0, s), g("⇒", FaceSymbols, 11.5, 0, s), g("b", FaceLetters, 19, 0, s)}},
			`<mi>a</mi><mo>⇔</mo><mi>b</mi>`},
		{"a script before a root is the token's: x^2 √y", Input{Glyphs: []Glyph{g("x", FaceLetters, 0, 0, s), g("2", FaceText, 5.5, 3.6, 7),
			g("√", FaceSymbols, 10, 0, s), g("y", FaceLetters, 16, 0, s)}, Rules: []Rule{{X0: 15, X1: 21, Y: 8.5, Radical: true}}},
			`<msup><mi>x</mi><mn>2</mn></msup><msqrt><mi>y</mi></msqrt>`},
		{"a lower row's superscript is its own: (a b; c^2 d)", Input{Display: true, Glyphs: []Glyph{
			g("(", FaceExtension, 0, 10, s), g("a", FaceLetters, 8, 6, s), g("b", FaceLetters, 30, 6, s),
			g("c", FaceLetters, 8, -6, s), g("2", FaceText, 13.5, -2.4, 7), g("d", FaceLetters, 30, -6, s), g(")", FaceExtension, 40, 10, s)}},
			`<mrow><mo stretchy="true" form="prefix">(</mo><mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><msup><mi>c</mi><mn>2</mn></msup></mtd><mtd><mi>d</mi></mtd></mtr></mtable><mo stretchy="true" form="postfix">)</mo></mrow>`},
		{"a display of a bracketed number alone is a formula, not its number: (1)", Input{Display: true, Glyphs: []Glyph{
			g("(", FaceText, 0, 0, s), g("1", FaceText, 4, 0, s), g(")", FaceText, 9, 0, s)}},
			`<mo>(</mo><mn>1</mn><mo>)</mo>`},
		{"a maths letter beside a text letter is two letters: x y", Input{Glyphs: []Glyph{g("x", FaceLetters, 0, 0, s), g("y", FaceText, 5, 0, s)}},
			`<mi>x</mi><mi>y</mi>`},
		{"a bracket close by is the formula's", Input{Display: true, Glyphs: []Glyph{g("f", FaceLetters, 0, 0, s), g("(", FaceText, 6, 0, s), g("x", FaceLetters, 11, 0, s), g(")", FaceText, 16, 0, s)}},
			`<mi>f</mi><mo>(</mo><mi>x</mi><mo>)</mo>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, want := parsed(t, c.in), reference(t, c.ref); got != want {
				t.Errorf("read  %s\ntexmath %s", got, want)
			}
		})
	}
}

// TestARegionItCannotReadIsRefusedByCause — each refusal with its own stimulus, and the same region minus the defect
// read, so a refusal is the defect's and not the region's.
func TestARegionItCannotReadIsRefusedByCause(t *testing.T) {
	const s = 10.0
	x := g("x", FaceLetters, 0, 0, s)
	ok := func(in Input) {
		t.Helper()
		if _, c := Parse(in); c != CauseNone {
			t.Errorf("the control was refused: %q", c)
		}
	}
	unread := x
	unread.Unread = true
	ok(Input{Glyphs: []Glyph{x}})
	for name, c := range map[string]struct {
		in   Input
		want Cause
	}{
		"an unread glyph":               {Input{Glyphs: []Glyph{unread}}, CauseUnconsumed},
		"no glyphs":                     {Input{}, CauseUnconsumed},
		"a bar nothing stands on":       {Input{Glyphs: []Glyph{x}, Rules: []Rule{{X0: 40, X1: 50, Y: 20}}}, CauseUnconsumed},
		"a radical bar with no √":       {Input{Glyphs: []Glyph{x}, Rules: []Rule{{X0: -1, X1: 6, Y: 8.5, Radical: true}}}, CauseUnconsumed},
		"an overline (one side)":        {Input{Glyphs: []Glyph{x}, Rules: []Rule{{X0: -1, X1: 6, Y: -3.5}}}, CauseUnsupported},
		"two glyphs on one place":       {Input{Glyphs: []Glyph{x, g("y", FaceLetters, 0.5, 0, s)}}, CauseAmbiguous},
		"rows with no delimiter":        {Input{Display: true, Glyphs: []Glyph{x, g("y", FaceLetters, 0, -14, s)}}, CauseUnsupported},
		"rows of unequal cells":         {Input{Display: true, Glyphs: []Glyph{g("(", FaceExtension, 0, 10, s), g("a", FaceLetters, 8, 6, s), g("b", FaceLetters, 22, 6, s), g("c", FaceLetters, 8, -6, s), g(")", FaceExtension, 30, 10, s)}}, CauseUnsupported},
		"a bracket left open":           {Input{Glyphs: []Glyph{x, g("(", FaceText, 6, 0, s)}}, CauseAmbiguous},
		"a bracket closed unopened":     {Input{Glyphs: []Glyph{g(")", FaceText, -6, 0, s), x}}, CauseAmbiguous},
		"two lines set close":           {Input{Glyphs: []Glyph{x, g("y", FaceLetters, 6, 6, s)}}, CauseUnsupported},
		"an inline formula ending on =": {Input{Glyphs: []Glyph{x, g("=", FaceText, 7, 0, s)}}, CauseAmbiguous},
		"more glyphs than MaxGlyphs":    {Input{Glyphs: make([]Glyph, MaxGlyphs+1)}, CauseOverBound},
		"a glyph of no size":            {Input{Glyphs: []Glyph{x, func() Glyph { y := g("y", FaceLetters, 6, 0, s); y.Size = 0; return y }()}}, CauseUnsupported},
		"two radical signs on one bar":  {Input{Glyphs: []Glyph{g("√", FaceSymbols, 0, 0, s), g("√", FaceSymbols, 0.5, 0, s), g("y", FaceLetters, 7, 0, s)}, Rules: []Rule{{X0: 5.5, X1: 12, Y: 8.5, Radical: true}}}, CauseAmbiguous},
		"two accents over one letter":   {Input{Glyphs: []Glyph{x, g("ˆ", FaceText, 0.5, 0, s), g("˜", FaceText, 0.5, 2, s)}}, CauseAmbiguous},
		"a script as near one row as the other": {Input{Display: true, Glyphs: []Glyph{g("(", FaceExtension, 0, 10, s), g("a", FaceLetters, 8, 6, s), g("b", FaceLetters, 30, 6, s),
			g("c", FaceLetters, 8, -6, s), g("2", FaceText, 13.5, 0, 7), g("d", FaceLetters, 30, -6, s), g(")", FaceExtension, 40, 10, s)}}, CauseAmbiguous},
		"a box that is not a number": {Input{Glyphs: []Glyph{x, func() Glyph { y := g("y", FaceLetters, 6, 0, s); y.Y = math.NaN(); return y }()}}, CauseUnsupported},
		"one limit row under two operators": {Input{Display: true, Glyphs: []Glyph{g("∑", FaceExtension, 0, 8, 14), g("∑", FaceExtension, 8, 8, 14),
			g("i", FaceLetters, -2, -12, 7), g("j", FaceLetters, 3, -12, 7), g("k", FaceLetters, 7, -12, 7), g("l", FaceLetters, 10, -12, 7),
			g("x", FaceLetters, 26, 0, s)}}, CauseAmbiguous},
	} {
		if n, got := Parse(c.in); got != c.want || n != nil {
			t.Errorf("%s: %q (tree %v), want %q", name, got, n, c.want)
		}
	}
	// The controls for the multi-glyph refusals: each defect removed, read.
	ok(Input{Glyphs: []Glyph{x, g("y", FaceLetters, 6, 0, s)}})
	ok(Input{Display: true, Glyphs: []Glyph{g("(", FaceExtension, 0, 10, s), g("a", FaceLetters, 8, 6, s), g("b", FaceLetters, 22, 6, s), g("c", FaceLetters, 8, -6, s), g("d", FaceLetters, 22, -6, s), g(")", FaceExtension, 30, 10, s)}})
	ok(Input{Glyphs: []Glyph{g("(", FaceText, -6, 0, s), x, g(")", FaceText, 12, 0, s)}})
	ok(Input{Glyphs: []Glyph{x, g("y", FaceLetters, 6, 2, s)}})                                                // 0.2 em off: on the line
	ok(Input{Display: true, Glyphs: []Glyph{x, g("=", FaceText, 7, 0, s)}})                                    // a display's line may end on one (multline)
	ok(Input{Glyphs: []Glyph{g("−", FaceSymbols, -8, 0, s), x}})                                               // and any formula may start on one
	ok(Input{Glyphs: []Glyph{x, g("y", FaceLetters, 6, 0, s)}})                                                // the NaN box, a number
	ok(Input{Display: true, Glyphs: []Glyph{g("∑", FaceExtension, 0, 8, 14), g("∑", FaceExtension, 30, 8, 14), // the row under one
		g("i", FaceLetters, -2, -12, 7), g("j", FaceLetters, 3, -12, 7), g("x", FaceLetters, 48, 0, s)}})
}

// TestAParseOverItsBoundsRefuses — depth and steps, each lowered so a small region reaches it, and read again at the
// shipped value.
func TestAParseOverItsBoundsRefuses(t *testing.T) {
	// x^{x^{x^{…}}}: each level a script of the last, nine deep.
	var gs []Glyph
	y, size := 0.0, 10.0
	for k := range 9 {
		gs = append(gs, g("x", FaceLetters, float64(k)*6, y, size))
		y += 0.36 * size
		size *= 0.8
	}
	in := Input{Glyphs: gs}
	if _, c := Parse(in); c != CauseNone {
		t.Fatalf("the control was refused: %q", c)
	}
	for name, set := range map[string]func(){
		"depth": func() { MaxDepth = 3 },
		"steps": func() { MaxSteps = 20 },
	} {
		d, st := MaxDepth, MaxSteps
		set()
		if _, c := Parse(in); c != CauseOverBound {
			t.Errorf("%s lowered: %q, want over-bound", name, c)
		}
		MaxDepth, MaxSteps = d, st
	}
}

// FuzzParse — any geometry: no panic, a tree exactly when there is no cause, and, inline, every glyph's text in the tree
// once (a radical's sign as its element).
func FuzzParse(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8}, uint8(1))
	f.Add([]byte("x^2+y_i=\x80\x10a/b"), uint8(3))
	f.Fuzz(func(t *testing.T, b []byte, rules uint8) {
		var in Input
		texts := []string{"x", "2", "+", "√", "∑", "(", ")", "ˆ", "a", "=", "s"}
		for i := 0; i+3 < len(b) && len(in.Glyphs) < 64; i += 4 {
			face := Face(b[i] % 5)
			in.Glyphs = append(in.Glyphs, g(texts[int(b[i])%len(texts)], face, float64(b[i+1])/4, float64(int8(b[i+2]))/4, 4+float64(b[i+3]%12)))
		}
		for k := 0; k < int(rules%4) && k < len(b); k++ {
			x := float64(b[k]) / 4
			in.Rules = append(in.Rules, Rule{X0: x, X1: x + 6, Y: float64(int8(b[len(b)-1-k])) / 4, Radical: b[k]%2 == 0})
		}
		in.Display = rules&8 != 0
		n, c := Parse(in)
		if (n == nil) == (c == CauseNone) {
			t.Fatalf("tree %v with cause %q", n, c)
		}
		if n == nil || in.Display {
			return // a display's equation number is consumed and not read: its text is not in the tree
		}
		var all strings.Builder
		n.Walk(func(k *mathml.Node) {
			all.WriteString(k.Text())
			if k.Element() == mathml.Sqrt || k.Element() == mathml.Root {
				all.WriteString("√") // the sign is the element, not a token of it
			}
		})
		var want strings.Builder
		for _, gl := range in.Glyphs {
			want.WriteString(gl.Text)
		}
		// The same characters the same number of times: one dropped and another doubled is not the glyphs read once.
		sorted := func(s string) string {
			r := []rune(s)
			sort.Slice(r, func(i, j int) bool { return r[i] < r[j] })
			return string(r)
		}
		if got, w := sorted(all.String()), sorted(want.String()); got != w {
			t.Fatalf("tree %s holds %q, the glyphs %q", n, got, w)
		}
	})
}

// TestAMarkIsNotTakenFromTheWrongLine — a negation slash a line above a relation is not its slash, and a full-size letter
// kerned into a radical sign is not the root's index: whatever else the region reads as, neither reading is made.
func TestAMarkIsNotTakenFromTheWrongLine(t *testing.T) {
	const s = 10.0
	above := Input{Glyphs: []Glyph{g("a", FaceLetters, 0, 0, s), g("=", FaceText, 7, 0, s), g("̸", FaceSymbols, 8, 14, s), g("b", FaceLetters, 14, 0, s)}}
	if n, _ := Parse(above); n != nil && strings.Contains(n.String(), "≠") {
		t.Errorf("a slash a line above = made ≠: %s", n)
	}
	kerned := Input{Glyphs: []Glyph{g("z", FaceLetters, 7.5, 0, s), g("√", FaceSymbols, 10, 0, s), g("y", FaceLetters, 16, 0, s)},
		Rules: []Rule{{X0: 15, X1: 21, Y: 8.5, Radical: true}}}
	if n, _ := Parse(kerned); n != nil && strings.Contains(n.String(), "mroot") {
		t.Errorf("a full-size letter in the sign became an index: %s", n)
	}
	// The stimuli are live: the slash on the line does make ≠, and a script-size index does make a root.
	on := above
	on.Glyphs = append([]Glyph(nil), above.Glyphs...)
	on.Glyphs[2] = g("̸", FaceSymbols, 8, 0, s)
	if n, c := Parse(on); n == nil || !strings.Contains(n.String(), "≠") {
		t.Errorf("control: the slash on the line: %v %q", n, c)
	}
	idx := kerned
	idx.Glyphs = append([]Glyph(nil), kerned.Glyphs...)
	idx.Glyphs[0] = g("3", FaceText, 9, 4, 5)
	if n, c := Parse(idx); n == nil || !strings.Contains(n.String(), "mroot") {
		t.Errorf("control: a script-size index: %v %q", n, c)
	}
}
