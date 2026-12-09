package mathml

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Canonical is the ONE canonicaliser (D10): the parser's tree and the reference's both go through it before they are
// compared, so every choice here is made for both sides at once (one rule reads a mark only one side writes: texmath's
// upright letters, below). It forgets what two readings of the same formula may
// legitimately differ in and keeps everything else:
//
//   - grouping: an `mrow` inside a sequence is spliced into it, and an `mrow` of one child is that child;
//   - numbers: adjacent `mn`, and `mn . mn`, are one number (TeX draws 3.14 as four glyphs; texmath writes one `mn`);
//   - spelling: a token's text through `canonicalText` (a hyphen and a minus sign, an apostrophe and a prime, …);
//   - a word: a token of two or more letters is an `mi`, whether written `mo` (texmath's `lim`) or `mi`, and a token with no
//     letter or digit is an `mo`, whether written `mi` (texmath's `∞`) or `mo`;
//   - limits: a big operator's limits written under and over it are its sub- and superscript — TeX sets them over in a
//     display and beside it inline, and texmath does not always say which it meant;
//   - text: an `mtext` of words is those words as `mi`s (TeX draws `\text{for all}` and `\mathrm{for}\,\mathrm{all}`
//     alike), and a run of upright `mi`s that no invisible operator parts is one word (texmath's `\mathrm{CP}`; the
//     parser reads the drawn word, which it cannot mark upright, so only the reference's letters are joined);
//   - groups: a script on a bracketed group is a script on its closing bracket, and a table of one row is the row;
//   - symbols: an `mo` of several symbols is one `mo` each (texmath's `:=`; TeX draws two glyphs), and three dots in a
//     row, low or centred, are one ellipsis (texmath writes `\dots` as … where TeX draws ⋯);
//   - alphabets: italic is a letter's default and bold-italic is bold (`folded`); NFC joins a negation slash to its
//     symbol (≠ is ≠).
//
// It never reorders and never drops a glyph's text; the only letters it joins into a word are texmath's upright run. An
// over-eager canonicaliser can only lower the silently-wrong count, which is why D10 hand-labels a sample of what it
// scores correct.
func Canonical(n *Node) *Node {
	if n == nil {
		return nil
	}
	if n.el.token() {
		t := canonicalText(n.el, n.text)
		if t == "" {
			return nil
		}
		el := n.el
		if el == Text {
			var words []*Node
			for _, w := range strings.Fields(t) {
				words = append(words, textPieces(w)...)
			}
			if len(words) == 1 {
				return words[0]
			}
			return build(Row, words)
		}
		switch {
		case el == Operator && lettersOnly(t):
			el = Ident
		case el == Ident && noLetterOrDigit(t):
			el = Operator // texmath writes ∞ and ∂ as identifiers, a font's symbol face draws them as symbols
		}
		return &Node{el: el, text: t, depth: 1, upright: n.upright && el == Ident && strings.IndexFunc(t, func(r rune) bool { return !unicode.IsLetter(r) }) < 0}
	}
	switch n.el {
	case Math, Row, Sqrt, TableCell:
		seq := sequence(n.kids)
		if n.el == Row {
			switch len(seq) {
			case 0:
				return nil
			case 1:
				return seq[0]
			}
		}
		return build(n.el, seq)
	case Table, TableRow:
		if n.el == Table && len(n.kids) == 1 {
			// A table of one row is that row's cells in order: an align of one line is the line.
			var cells []*Node
			for _, c := range n.kids[0].kids {
				cells = append(cells, &Node{el: Row, kids: c.kids, depth: c.depth})
			}
			return Canonical(&Node{el: Row, kids: cells, depth: n.depth})
		}
		var kids []*Node
		for _, k := range n.kids {
			kids = append(kids, Canonical(k))
		}
		return build(n.el, kids)
	}
	kids := make([]*Node, len(n.kids))
	for i, k := range n.kids {
		if kids[i] = Canonical(k); kids[i] == nil {
			kids[i] = &Node{el: Row, depth: 1} // an empty slot stays a slot: msub(x, {}) is not x
		}
	}
	el := n.el
	// A script on a bracketed group is a script on its closing bracket: TeX draws `{(q;q)}_k` and `(q;q)_k` alike.
	if (el == Sub || el == Sup || el == SubSup) && kids[0].el == Row && len(kids[0].kids) >= 2 &&
		opens[kids[0].kids[0].text] && closes[kids[0].kids[len(kids[0].kids)-1].text] {
		inner := kids[0].kids
		last := build(el, append([]*Node{inner[len(inner)-1]}, kids[1:]...))
		return build(Row, append(append([]*Node(nil), inner[:len(inner)-1]...), last))
	}
	if bigOperator(kids[0]) {
		switch el {
		case Under:
			el = Sub
		case Over:
			el = Sup
		case UnderOver:
			el = SubSup
		}
	}
	return build(el, kids)
}

// sequence canonicalises a run of children, splicing rows into it and joining numbers.
func sequence(kids []*Node) []*Node {
	var out []*Node
	parted := map[int]bool{} // an invisible operator stood before out[i]: two words, not one (`\log\sin n`)
	for _, k := range kids {
		c := Canonical(k)
		switch {
		case c == nil:
			parted[len(out)] = true
		case c.el == Row:
			out = append(out, c.kids...)
		case c.el == Operator && utf8.RuneCountInString(c.text) > 1:
			for _, r := range c.text {
				out = append(out, &Node{el: Operator, text: string(r), depth: 1})
			}
		default:
			out = append(out, c)
		}
	}
	// A run of upright letters is one word: texmath writes `\mathrm{CP}` as two upright identifiers, TeX draws a word.
	var worded []*Node
	for i := 0; i < len(out); i++ {
		c := out[i]
		if c.upright {
			t := c.text
			for i+1 < len(out) && out[i+1].upright && !parted[i+1] {
				t += out[i+1].text
				i++
			}
			c = &Node{el: Ident, text: t, depth: 1}
		}
		worded = append(worded, c)
	}
	out = worded
	// Three dots in a row are one ellipsis.
	var dotted []*Node
	for i := 0; i < len(out); i++ {
		if c := out[i]; c.el == Operator && (c.text == "." || c.text == "⋅") && i+2 < len(out) &&
			out[i+1].el == Operator && out[i+1].text == c.text && out[i+2].el == Operator && out[i+2].text == c.text {
			dotted = append(dotted, &Node{el: Operator, text: "…", depth: 1})
			i += 2
			continue
		}
		dotted = append(dotted, out[i])
	}
	out = dotted
	var joined []*Node
	for i := 0; i < len(out); i++ {
		c := out[i]
		// `.5`: a point before a number is the number's (texmath writes one `mn`); `3.14` was joined above it, by the number.
		if c.el == Operator && c.text == "." && i+1 < len(out) && out[i+1].el == Number && !strings.Contains(out[i+1].text, ".") {
			c = &Node{el: Number, text: "." + out[i+1].text, depth: 1}
			i++
		}
		if c.el == Number {
			t := c.text
			for i+1 < len(out) {
				switch nx := out[i+1]; {
				case nx.el == Number:
					t += nx.text
					i++
					continue
				case nx.text == "." && i+2 < len(out) && out[i+2].el == Number && !strings.Contains(t, "."):
					t += "." + out[i+2].text
					i += 2
					continue
				}
				break
			}
			c = &Node{el: Number, text: t, depth: 1}
		}
		joined = append(joined, c)
	}
	return joined
}

// build makes a node canonicalisation produced; its children are already valid, so only the depth is worked out.
func build(el Element, kids []*Node) *Node {
	d := 0
	for _, k := range kids {
		d = max(d, k.depth)
	}
	return &Node{el: el, kids: kids, depth: d + 1}
}

// spellings are the characters two faithful readings of one formula write differently: the left is what a font's glyph
// name or a keyboard gives, the right what texmath writes.
var spellings = map[rune]rune{
	'-':  '−',
	'\'': '′',
	'*':  '∗',
	'∣':  '|',
	'·':  '⋅',
	'ˆ':  '^',
	'˜':  '~',
	'ˉ':  '¯',
	'‾':  '¯',
	'∶':  ':',
	'µ':  'μ', // the micro sign a text face draws, and the Greek letter
	'◦':  '∘', // cmsy's \circ is named `openbullet`
	// texmath writes \implies and \longmapsto as the long arrows, \Longrightarrow and \longrightarrow as the short ones.
	'⟹': '⇒',
	'⟸': '⇐',
	'⟺': '⇔',
	'⟶': '→',
	'⟵': '←',
	'⟷': '↔',
	'⟼': '↦',
	'⋯': '…',
	// texmath writes an accent as the combining mark; a TeX font draws it as the spacing one.
	'̂': '^',
	'̃': '~',
	'̄': '¯',
	'̅': '¯',
	'̇': '˙',
	'̈': '¨',
}

// invisible are MathML's invisible operators (function application, times, separator, plus): texmath writes them, a
// page draws nothing for them.
var invisible = map[rune]bool{'⁡': true, '⁢': true, '⁣': true, '⁤': true}

// canonicalText is a token's text spelt one way, its white space trimmed (and, in mtext, collapsed).
func canonicalText(el Element, s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFC.String(s) {
		if invisible[r] {
			continue
		}
		if m, ok := spellings[r]; ok {
			r = m
		}
		if m, ok := folded[r]; ok {
			r = m
		}
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 && el == Text {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

func noLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func lettersOnly(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return len([]rune(s)) > 1
}

// bigOperators are the operators whose limits TeX may set under and over them.
var bigOperators = map[string]bool{
	"∑": true, "∏": true, "∐": true, "∫": true, "∬": true, "∭": true, "∮": true, "⋃": true, "⋂": true, "⨁": true,
	"⨂": true, "⨀": true, "⨄": true, "⋁": true, "⋀": true, "lim": true, "max": true, "min": true, "sup": true,
	"inf": true, "det": true, "gcd": true, "Pr": true, "liminf": true, "limsup": true, "argmax": true, "argmin": true,
}

func bigOperator(n *Node) bool { return n != nil && n.el.token() && bigOperators[n.text] }

// BigOperator says text names an operator whose limits TeX may set under and over it (∑, ∫, lim, …).
func BigOperator(text string) bool { return bigOperators[text] }

// opens and closes are the brackets a group can be drawn between.
var (
	opens  = map[string]bool{"(": true, "[": true, "{": true, "⟨": true}
	closes = map[string]bool{")": true, "]": true, "}": true, "⟩": true}
)

// Balanced says the brackets in n, read in order, close what they open: no closer before its opener, none left open.
// Kinds are not matched (a half-open [0, 1) is balanced); a bar is neither.
func Balanced(n *Node) bool {
	depth := 0
	var walk func(*Node) bool
	walk = func(n *Node) bool {
		if n.el.token() {
			for _, r := range n.text {
				switch {
				case opens[string(r)]:
					depth++
				case closes[string(r)]:
					if depth--; depth < 0 {
						return false
					}
				}
			}
			return true
		}
		for _, k := range n.kids {
			if !walk(k) {
				return false
			}
		}
		return true
	}
	return walk(n) && depth == 0
}

// textPieces is one word of an `mtext` as a page reads it: runs of letters an `mi`, runs of digits an `mn`, any other
// character an `mo` of its own (`\textrm{TE,TM}` is TE , TM).
func textPieces(w string) []*Node {
	var out []*Node
	rs := []rune(w)
	for i := 0; i < len(rs); {
		j := i + 1
		el := Operator
		switch {
		case unicode.IsLetter(rs[i]):
			el = Ident
			for j < len(rs) && unicode.IsLetter(rs[j]) {
				j++
			}
		case unicode.IsDigit(rs[i]):
			el = Number
			for j < len(rs) && unicode.IsDigit(rs[j]) {
				j++
			}
		}
		out = append(out, &Node{el: el, text: string(rs[i:j]), depth: 1})
		i = j
	}
	return out
}
