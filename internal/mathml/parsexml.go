package mathml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Bounds on a MathML document `ParseXML` reads: it reads the reference the corpus instrument compares against, which
// pandoc wrote from a source nobody here wrote.
const (
	MaxXMLBytes = 1 << 20
	MaxXMLNodes = 20_000
)

// ErrUnknownElement is MathML this tree has no element for (`mmultiscripts`, `menclose`, …): the formula has no
// reference the parser can be compared with.
var ErrUnknownElement = errors.New("mathml: element outside the tree")

// unwrapped elements become a row of their children; dropped ones, and their children, are not read.
var (
	unwrapped = map[string]bool{"mstyle": true, "mpadded": true, "semantics": true}
	dropped   = map[string]bool{"annotation": true, "annotation-xml": true, "mspace": true, "mphantom": true,
		"maligngroup": true, "malignmark": true}
	byName = func() map[string]Element {
		m := map[string]Element{}
		for e := Element(1); e < numElements; e++ {
			m[names[e]] = e
		}
		return m
	}()
)

type rawNode struct {
	el      Element
	text    strings.Builder
	kids    []*Node
	upright bool
}

// ParseXML reads one `<math>` element (the first in data) into a tree. `semantics`, `mstyle` and `mpadded` are read as
// rows of what they hold; `annotation`, `mspace`, `mphantom` and alignment marks are skipped with what they hold; any
// other element outside the enum is `ErrUnknownElement`. A tree MathML does not allow is `ErrInvalid`.
func ParseXML(data []byte) (*Node, error) {
	if len(data) > MaxXMLBytes {
		return nil, fmt.Errorf("mathml: %d bytes, more than %d", len(data), MaxXMLBytes)
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Entity = xml.HTMLEntity
	var stack []*rawNode
	skip, nodes := 0, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil, errors.New("mathml: no <math> element")
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			switch {
			case skip > 0 || dropped[name]:
				skip++
				continue
			case len(stack) == 0 && name != "math":
				continue // anything around the formula
			}
			if nodes++; nodes > MaxXMLNodes {
				return nil, fmt.Errorf("mathml: more than %d elements", MaxXMLNodes)
			}
			if len(stack) >= MaxDepth {
				return nil, fmt.Errorf("%w: deeper than %d", ErrInvalid, MaxDepth)
			}
			el, ok := byName[name]
			if unwrapped[name] {
				el, ok = Row, true
			}
			if !ok {
				return nil, fmt.Errorf("%w: <%s>", ErrUnknownElement, name)
			}
			raw := &rawNode{el: el}
			for _, a := range t.Attr {
				raw.upright = raw.upright || el == Ident && a.Name.Local == "mathvariant" && a.Value == "normal"
			}
			stack = append(stack, raw)
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) == 0 {
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n, err := top.node()
			if err != nil {
				return nil, err
			}
			if len(stack) == 0 {
				return n, nil
			}
			if n != nil {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			}
		case xml.CharData:
			if skip == 0 && len(stack) > 0 {
				top := stack[len(stack)-1]
				switch {
				case top.el.token():
					top.text.Write(t)
				case strings.TrimSpace(string(t)) != "":
					return nil, fmt.Errorf("%w: text %q inside <%s>, which holds elements", ErrInvalid, strings.TrimSpace(string(t)), top.el.Name())
				}
			}
		}
	}
}

// node is the element read, nil for a token with no text (an empty `<mo></mo>` is nothing drawn).
func (r *rawNode) node() (*Node, error) {
	if r.el.token() {
		if len(r.kids) > 0 {
			return nil, fmt.Errorf("%w: an element inside <%s>, which holds text", ErrInvalid, r.el.Name())
		}
		t := strings.TrimSpace(r.text.String())
		if t == "" {
			return nil, nil
		}
		n, err := Leaf(r.el, t)
		if n != nil {
			n.upright = r.upright
		}
		return n, err
	}
	return New(r.el, r.kids...)
}
