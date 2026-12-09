package mathml

import (
	"errors"
	"strings"
	"testing"
)

func leaf(t *testing.T, el Element, s string) *Node {
	t.Helper()
	n, err := Leaf(el, s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func node(t *testing.T, el Element, kids ...*Node) *Node {
	t.Helper()
	n, err := New(el, kids...)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestTheConstructorsRefuseWhatMathMLDoesNot — a *Node that exists is a valid one: each refusal on its own.
func TestTheConstructorsRefuseWhatMathMLDoesNot(t *testing.T) {
	x := leaf(t, Ident, "x")
	row := func(k ...*Node) *Node { return node(t, Row, k...) }
	cell := node(t, TableCell, x)
	for name, f := range map[string]func() error{
		"a token with no text":   func() error { _, err := Leaf(Ident, ""); return err },
		"a container as a token": func() error { _, err := Leaf(Frac, "x"); return err },
		"a token as a container": func() error { _, err := New(Ident, x); return err },
		"no element":             func() error { _, err := New(0); return err },
		"a fraction of one":      func() error { _, err := New(Frac, x); return err },
		"a subsup of two":        func() error { _, err := New(SubSup, x, x); return err },
		"a missing child":        func() error { _, err := New(Sup, x, nil); return err },
		"a table holding a cell": func() error { _, err := New(Table, cell); return err },
		"a row holding a token":  func() error { _, err := New(TableRow, x); return err },
		"a cell outside a row":   func() error { _, err := New(Row, cell); return err },
		"math inside a formula":  func() error { _, err := New(Row, node(t, Math, x)); return err },
		"a row of rows past MaxDepth": func() error {
			n := x
			for range MaxDepth - 1 {
				n = row(n)
			}
			_, err := New(Row, n)
			return err
		},
	} {
		if err := f(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	// The stimulus: the same shapes, valid, are made.
	tr := node(t, TableRow, cell)
	node(t, Table, tr)
	node(t, Frac, x, x)
	node(t, SubSup, x, x, x)
	n := x
	for range MaxDepth - 1 {
		n = row(n)
	}
	if got := node(t, Math, x).String(); got != `math(mi"x")` {
		t.Errorf("String = %s", got)
	}
}

func TestCanonicalForgetsOnlyWhatTwoReadingsMayDifferIn(t *testing.T) {
	x, two := leaf(t, Ident, "x"), leaf(t, Number, "2")
	for _, c := range []struct {
		name string
		a, b *Node
	}{
		{"an mrow of one is its child", node(t, Math, node(t, Row, node(t, Sup, x, two))), node(t, Math, node(t, Sup, x, two))},
		{"a row in a sequence is spliced", node(t, Math, x, node(t, Row, leaf(t, Operator, "+"), x)), node(t, Math, x, leaf(t, Operator, "+"), x)},
		{"3.14 drawn as glyphs is one number", node(t, Math, leaf(t, Number, "3"), leaf(t, Operator, "."), leaf(t, Number, "1"), leaf(t, Number, "4")), node(t, Math, leaf(t, Number, "3.14"))},
		{"a hyphen is a minus", node(t, Math, x, leaf(t, Operator, "-"), x), node(t, Math, x, leaf(t, Operator, "−"), x)},
		{"a combining hat is a hat", node(t, Math, node(t, Over, x, leaf(t, Operator, "̂"))), node(t, Math, node(t, Over, x, leaf(t, Operator, "ˆ")))},
		{"a word is an identifier", node(t, Math, leaf(t, Operator, "lim")), node(t, Math, leaf(t, Ident, "lim"))},
		{"limits under a sum are its subscript", node(t, Math, node(t, UnderOver, leaf(t, Operator, "∑"), x, x)), node(t, Math, node(t, SubSup, leaf(t, Operator, "∑"), x, x))},
		{"an invisible operator is nothing", node(t, Math, leaf(t, Ident, "sin"), leaf(t, Operator, "⁡"), x), node(t, Math, leaf(t, Ident, "sin"), x)},
		{"a text of words is those words", node(t, Math, leaf(t, Text, "for all")), node(t, Math, leaf(t, Ident, "for"), leaf(t, Ident, "all"))},
		{"an operator of two symbols is two", node(t, Math, leaf(t, Operator, ":=")), node(t, Math, leaf(t, Operator, ":"), leaf(t, Operator, "="))},
		{"three dots are an ellipsis", node(t, Math, leaf(t, Operator, "."), leaf(t, Operator, "."), leaf(t, Operator, ".")), node(t, Math, leaf(t, Ident, "…"))},
		{"centred dots are an ellipsis", node(t, Math, leaf(t, Operator, "⋅"), leaf(t, Operator, "⋅"), leaf(t, Operator, "⋅")), node(t, Math, leaf(t, Ident, "⋯"))},
		{"italic is the default", node(t, Math, leaf(t, Ident, "𝑎")), node(t, Math, leaf(t, Ident, "a"))},
		{"bold-italic is bold", node(t, Math, leaf(t, Ident, "𝒙")), node(t, Math, leaf(t, Ident, "𝐱"))},
		{"a slash over = is ≠", node(t, Math, leaf(t, Operator, "≠")), node(t, Math, leaf(t, Operator, "≠"))},
		{"a point before a number is the number's", node(t, Math, leaf(t, Operator, "="), leaf(t, Operator, "."), leaf(t, Number, "5")), node(t, Math, leaf(t, Operator, "="), leaf(t, Number, ".5"))},
		{"a long arrow is its short one", node(t, Math, leaf(t, Operator, "⟹")), node(t, Math, leaf(t, Operator, "⇒"))},
		{"a text is read as a page reads it", node(t, Math, leaf(t, Text, "TE,TM")), node(t, Math, leaf(t, Ident, "TE"), leaf(t, Operator, ","), leaf(t, Ident, "TM"))},
		{"the micro sign is mu", node(t, Math, leaf(t, Ident, "µ")), node(t, Math, leaf(t, Ident, "μ"))},
		{"a one-word text in a script is the word", node(t, Math, node(t, Sub, x, leaf(t, Text, "out"))), node(t, Math, node(t, Sub, x, leaf(t, Ident, "out")))},
		{"upright letters are one word", node(t, Math, upright(t, "C"), upright(t, "P")), node(t, Math, leaf(t, Ident, "CP"))},
		{"a script on a bracketed group is on its bracket",
			node(t, Math, node(t, Sub, node(t, Row, leaf(t, Operator, "("), x, leaf(t, Operator, ")")), two)),
			node(t, Math, leaf(t, Operator, "("), x, node(t, Sub, leaf(t, Operator, ")"), two))},
		{"white space inside an identifier is not kept", node(t, Math, leaf(t, Ident, "a b")), node(t, Math, leaf(t, Ident, "ab"))},
		{"upright words an invisible operator parts are the words drawn", node(t, Math, upright(t, "log"), leaf(t, Operator, "\u2061"), upright(t, "sin")),
			node(t, Math, leaf(t, Ident, "log"), leaf(t, Ident, "sin"))},
		{"a table of one row is the row", node(t, Math, node(t, Table, node(t, TableRow, node(t, TableCell), node(t, TableCell, x, leaf(t, Operator, "="), two)))),
			node(t, Math, x, leaf(t, Operator, "="), two)},
	} {
		if a, b := Canonical(c.a), Canonical(c.b); !Equal(a, b) {
			t.Errorf("%s: %s ≠ %s", c.name, a, b)
		}
	}
	for _, c := range []struct {
		name string
		a, b *Node
	}{
		{"letters are not merged into a word", node(t, Math, x, leaf(t, Ident, "y")), node(t, Math, leaf(t, Ident, "xy"))},
		{"order is kept", node(t, Math, x, two), node(t, Math, two, x)},
		{"a script is not its base", node(t, Math, node(t, Sup, x, two)), node(t, Math, node(t, Sub, x, two))},
		{"an over on a letter is not its superscript", node(t, Math, node(t, Over, x, leaf(t, Operator, "^"))), node(t, Math, node(t, Sup, x, leaf(t, Operator, "^")))},
		{"an empty slot stays a slot", node(t, Math, node(t, Sub, x, node(t, Row))), node(t, Math, x)},
		{"a one-letter operator stays one", node(t, Math, leaf(t, Operator, "d")), node(t, Math, leaf(t, Ident, "d"))},
		{"two numbers with a comma are two", node(t, Math, two, leaf(t, Operator, ","), two), node(t, Math, leaf(t, Number, "2,2"))},
		{"double-struck is not plain", node(t, Math, leaf(t, Ident, "ℝ")), node(t, Math, leaf(t, Ident, "R"))},
		{"script is not plain", node(t, Math, leaf(t, Ident, "ℱ")), node(t, Math, leaf(t, Ident, "F"))},
		{"bold is not plain", node(t, Math, leaf(t, Ident, "𝐱")), node(t, Math, x)},
		{"italic letters are not one word", node(t, Math, leaf(t, Ident, "C"), leaf(t, Ident, "P")), node(t, Math, leaf(t, Ident, "CP"))},
		{"a table of two rows is not its rows", node(t, Math, node(t, Table, node(t, TableRow, node(t, TableCell, x)), node(t, TableRow, node(t, TableCell, two)))), node(t, Math, x, two)},
		{"a script on an unbracketed group stays", node(t, Math, node(t, Sub, node(t, Row, x, two), two)), node(t, Math, x, node(t, Sub, two, two))},
		{"upright words an invisible operator parts are two", node(t, Math, upright(t, "log"), leaf(t, Operator, "\u2061"), upright(t, "sin"), x),
			node(t, Math, leaf(t, Ident, "logsin"), x)},
		{"a script on a group that opens a bracket and does not close one stays", node(t, Math, node(t, Sub, node(t, Row, leaf(t, Operator, "("), x, leaf(t, Ident, "b")), two)),
			node(t, Math, leaf(t, Operator, "("), x, node(t, Sub, leaf(t, Ident, "b"), two))},
		{"two dots and a plus are not an ellipsis", node(t, Math, leaf(t, Operator, "."), leaf(t, Operator, "."), leaf(t, Operator, "+")), node(t, Math, leaf(t, Operator, "…"))},
		{"a point before a decimal is not the decimal's", node(t, Math, leaf(t, Operator, "."), leaf(t, Number, "3.14")), node(t, Math, leaf(t, Number, ".3.14"))},
		{"a decimal, a point and a number are not one number", node(t, Math, leaf(t, Number, "3.1"), leaf(t, Operator, "."), leaf(t, Number, "4")), node(t, Math, leaf(t, Number, "3.1.4"))},
		{"two dots are not an ellipsis", node(t, Math, leaf(t, Operator, "."), leaf(t, Operator, ".")), node(t, Math, leaf(t, Operator, "…"))},
	} {
		if a, b := Canonical(c.a), Canonical(c.b); Equal(a, b) {
			t.Errorf("%s: canonical forms agree: %s", c.name, a)
		}
	}
}

// TestParseXMLReadsPandocsMathML — the reference's shape (pandoc 3.14, `--math-method=mathml`), read and
// canonicalised to the tree the parser should make.
func upright(t *testing.T, s string) *Node {
	t.Helper()
	n := leaf(t, Ident, s)
	n.upright = true
	return n
}

// TestBalancedReadsTheBracketsInOrder — kinds unmatched, a closer before its opener, one left open.
func TestBalancedReadsTheBracketsInOrder(t *testing.T) {
	x := leaf(t, Ident, "x")
	op, cl, sq := leaf(t, Operator, "("), leaf(t, Operator, ")"), leaf(t, Operator, "[")
	for _, c := range []struct {
		name string
		n    *Node
		want bool
	}{
		{"none", node(t, Math, x), true},
		{"a pair", node(t, Math, op, x, cl), true},
		{"half open", node(t, Math, sq, x, cl), true},
		{"across a script", node(t, Math, op, x, node(t, Sup, cl, x)), true},
		{"left open", node(t, Math, x, op), false},
		{"closed first", node(t, Math, cl, x, op), false},
	} {
		if got := Balanced(c.n); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// TestStyledWritesTheAlphabetsTexmathWrites — a letter, a hole and a Greek letter per alphabet, against pandoc 3.14's own
// output (`\mathbb{R}` ℝ, `\mathcal{F}` ℱ, `\bm{a}` 𝒂, `\boldsymbol{\mu}` 𝝁, `\mathsf{S}` 𝖲, `\mathfrak{g}` 𝔤, `\mathbf{2}` 𝟐).
func TestStyledWritesTheAlphabetsTexmathWrites(t *testing.T) {
	for _, c := range []struct {
		in   string
		v    Variant
		want string
	}{
		{"R", DoubleStruck, "ℝ"}, {"F", Script, "ℱ"}, {"a", BoldItalic, "𝒂"}, {"μ", BoldItalic, "𝝁"}, {"S", SansSerif, "𝖲"},
		{"g", Fraktur, "𝔤"}, {"2", Bold, "𝟐"}, {"E", BoldItalic, "𝑬"}, {"h", Italic, "ℎ"}, {"x+1", Bold, "𝐱+𝟏"}, {"a", VariantNone, "a"},
		{"\u03A2", Bold, "\u03A2"}, // the unassigned slot between Ρ and Σ stays as it is
	} {
		if got := Styled(c.in, c.v); got != c.want {
			t.Errorf("Styled(%q, %d) = %q, want %q", c.in, c.v, got, c.want)
		}
	}
}

func TestParseXMLReadsPandocsMathML(t *testing.T) {
	const doc = `<p><math display="block" xmlns="http://www.w3.org/1998/Math/MathML"><semantics><mrow><munderover><mo>∑</mo><mrow><mi>i</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></munderover><mi>i</mi><mover><mi>x</mi><mo accent="true">̂</mo></mover><mrow><mi mathvariant="normal">sin</mi><mo>&#8289;</mo></mrow><mi>x</mi><mspace width="0.167em"></mspace><mo>−</mo><mn>3.14</mn></mrow><annotation encoding="application/x-tex">\sum</annotation></semantics></math></p>`
	n, err := ParseXML([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	got := Canonical(n).String()
	// msubsup's second child is the limits' row: canonical keeps a slot a row.
	want := `math(msubsup(mo"∑",mrow(mi"i",mo"=",mn"1"),mi"n"),mi"i",mover(mi"x",mo"^"),mi"sin",mi"x",mo"−",mn"3.14")`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for name, c := range map[string]struct {
		doc  string
		want error
	}{
		"an unknown element":    {`<math><mmultiscripts><mi>x</mi></mmultiscripts></math>`, ErrUnknownElement},
		"a fraction of one":     {`<math><mfrac><mi>x</mi></mfrac></math>`, ErrInvalid},
		"an element in a token": {`<math><mi>x<mn>5</mn></mi></math>`, ErrInvalid},
		"text in a row":         {`<math><mrow>y<mi>x</mi></mrow></math>`, ErrInvalid},
		"too deep":              {`<math>` + strings.Repeat("<mrow>", MaxDepth+1) + `<mi>x</mi>` + strings.Repeat("</mrow>", MaxDepth+1) + `</math>`, ErrInvalid},
	} {
		if _, err := ParseXML([]byte(c.doc)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if _, err := ParseXML(make([]byte, MaxXMLBytes+1)); err == nil {
		t.Error("a document past MaxXMLBytes was read")
	}
	many := `<math>` + strings.Repeat("<mi>x</mi>", MaxXMLNodes) + `</math>`
	if _, err := ParseXML([]byte(many)); err == nil || !strings.Contains(err.Error(), "elements") {
		t.Errorf("a document past MaxXMLNodes: %v", err)
	}
	if _, err := ParseXML([]byte(`<p>no maths</p>`)); err == nil {
		t.Error("a document with no <math> read as one")
	}
}
