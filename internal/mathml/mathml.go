// Package mathml holds the closed MathML node tree a formula is carried as once the parser is sure (PLAN-pdf-maths D7's
// tree pin, P03.S01): elements from an enum and leaf text, never a markup string. It is a leaf — it imports nothing of
// nib's — so `docmodel`, `mathgeom` and the html writer can all name it.
//
// A tree is built only through `Leaf` and `New`, which refuse what MathML does not allow (a token with children, a
// fraction without two parts), so a `*Node` that exists is a valid one. `Canonical` is the ONE canonicaliser: the
// parser's tree and the reference's are both put through it before they are compared (D10), so a choice made there is
// made for both sides at once.
package mathml

import (
	"errors"
	"fmt"
	"strings"
)

// Element is a MathML element. The zero value is no element; every valid one is listed below.
type Element uint8

const (
	_ Element = iota
	Math
	Row       // mrow
	Ident     // mi
	Number    // mn
	Operator  // mo
	Text      // mtext
	Sub       // msub
	Sup       // msup
	SubSup    // msubsup
	Frac      // mfrac
	Sqrt      // msqrt
	Root      // mroot
	Under     // munder
	Over      // mover
	UnderOver // munderover
	Table     // mtable
	TableRow  // mtr
	TableCell // mtd
	numElements
)

var names = [numElements]string{"", "math", "mrow", "mi", "mn", "mo", "mtext", "msub", "msup", "msubsup", "mfrac", "msqrt",
	"mroot", "munder", "mover", "munderover", "mtable", "mtr", "mtd"}

// Name is the element's MathML name ("mi"), or "" for no element.
func (e Element) Name() string {
	if e >= numElements {
		return ""
	}
	return names[e]
}

// token says the element holds text and no children.
func (e Element) token() bool { return e == Ident || e == Number || e == Operator || e == Text }

// arity is the number of children an element must have, or -1 for any number.
func (e Element) arity() int {
	switch e {
	case Sub, Sup, Frac, Root, Under, Over:
		return 2
	case SubSup, UnderOver:
		return 3
	}
	return -1
}

// MaxDepth bounds a tree's nesting: a constructor refuses to go deeper, and so does `ParseXML`.
const MaxDepth = 64

// Node is one element of a tree. Its fields are read through methods; it is made only by `Leaf` and `New`.
type Node struct {
	el    Element
	text  string
	kids  []*Node
	depth int
	// upright marks an `mi` its writer set upright (MathML `mathvariant="normal"`): texmath writes `\mathrm{CP}` as two
	// upright letters where TeX draws one word, and the canonical form joins a run of them (`sequence`).
	upright bool
}

// Element is the node's element.
func (n *Node) Element() Element { return n.el }

// Text is a token's text, "" for any other element.
func (n *Node) Text() string { return n.text }

// Kids are the node's children, in order. The slice is the caller's to read, not to change.
func (n *Node) Kids() []*Node { return n.kids }

// ErrInvalid is a tree MathML does not allow.
var ErrInvalid = errors.New("mathml: invalid tree")

// Leaf is a token element holding text.
func Leaf(el Element, text string) (*Node, error) {
	if !el.token() || text == "" {
		return nil, fmt.Errorf("%w: <%s> with text %q", ErrInvalid, el.Name(), text)
	}
	return &Node{el: el, text: text, depth: 1}, nil
}

// New is a non-token element over its children, which must number what the element takes; a table holds rows, a row
// cells, and nothing else holds either.
func New(el Element, kids ...*Node) (*Node, error) {
	if el == 0 || el >= numElements || el.token() {
		return nil, fmt.Errorf("%w: <%s> is not a container", ErrInvalid, el.Name())
	}
	if a := el.arity(); a >= 0 && len(kids) != a {
		return nil, fmt.Errorf("%w: <%s> takes %d children, not %d", ErrInvalid, el.Name(), a, len(kids))
	}
	d := 0
	for _, k := range kids {
		if k == nil {
			return nil, fmt.Errorf("%w: <%s> with a missing child", ErrInvalid, el.Name())
		}
		switch {
		case el == Table && k.el != TableRow, el == TableRow && k.el != TableCell:
			return nil, fmt.Errorf("%w: <%s> holding <%s>", ErrInvalid, el.Name(), k.el.Name())
		case el != Table && k.el == TableRow, el != TableRow && k.el == TableCell, k.el == Math:
			return nil, fmt.Errorf("%w: <%s> inside <%s>", ErrInvalid, k.el.Name(), el.Name())
		}
		d = max(d, k.depth)
	}
	if d+1 > MaxDepth {
		return nil, fmt.Errorf("%w: deeper than %d", ErrInvalid, MaxDepth)
	}
	return &Node{el: el, kids: append([]*Node(nil), kids...), depth: d + 1}, nil
}

// String is the tree in a compact, unambiguous form — `mfrac(mi"a",mn"2")` — for messages and the instrument's
// records. It is not MathML markup.
func (n *Node) String() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *Node) write(b *strings.Builder) {
	b.WriteString(n.el.Name())
	if n.el.token() {
		fmt.Fprintf(b, "%q", n.text)
		return
	}
	b.WriteByte('(')
	for i, k := range n.kids {
		if i > 0 {
			b.WriteByte(',')
		}
		k.write(b)
	}
	b.WriteByte(')')
}

// Equal says two trees are the same elements over the same text in the same order.
func Equal(a, b *Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.el != b.el || a.text != b.text || len(a.kids) != len(b.kids) {
		return false
	}
	for i := range a.kids {
		if !Equal(a.kids[i], b.kids[i]) {
			return false
		}
	}
	return true
}

// Walk calls f on every node, parents before their children.
func (n *Node) Walk(f func(*Node)) {
	f(n)
	for _, k := range n.kids {
		k.Walk(f)
	}
}
