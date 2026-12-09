// Package mathgeom reads a formula's tree from where its glyphs and rules stand (PLAN-pdf-maths P03.S01, D10): boxes
// and bars in, a closed MathML tree or a cause out. It is pure — no PDF reader, no nib package but `mathml` — so the
// one function the export calls is the one the corpus instrument scores.
//
// It is built to refuse rather than guess: the go/no-go counts a refusal as the picture floor and a wrong tree as the
// failure it exists to bound (silently wrong ≤ 1%). So every glyph and every rule is consumed exactly once or the
// formula is refused (`unconsumed-glyph`); a shape it can see but does not build is `unsupported-construct`; a glyph
// two readings both claim is `ambiguous`; and a formula past its bounds is `over-bound`.
package mathgeom

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"nib/internal/mathml"

	"golang.org/x/text/unicode/norm"
)

// Face is what a glyph's font is to a formula.
type Face uint8

const (
	FaceText      Face = iota // a text face: upright letters are a word (sin, lim), digits are numbers
	FaceLetters               // a maths italic face (CMMI): each letter is its own identifier
	FaceSymbols               // a maths symbol face (CMSY)
	FaceExtension             // a maths extension face (CMEX): big operators and delimiters, drawn hanging
	FaceUnicode               // a Unicode maths face (STIX, Latin Modern Math)
)

// Glyph is one glyph: its text, its face, its horizontal extent, its baseline and size, and the band it occupies
// about the baseline — all in one user space, y up.
type Glyph struct {
	Text      string
	Face      Face
	X0, X1, Y float64
	Size      float64
	Lo, Hi    float64
	Unread    bool // the glyph's text could not be read
	// Variant is the mathematical alphabet the glyph's font sets (msbm: double-struck, a capital in cmsy: script, cmmib:
	// bold italic, …); the reader names it from the font, this package writes the letter in it (`mathml.Styled`).
	Variant mathml.Variant
}

// Rule is a thin horizontal rule the region took: a fraction's bar, or a radical's when Radical.
type Rule struct {
	X0, X1, Y float64
	Radical   bool
}

// Input is one region.
type Input struct {
	Glyphs  []Glyph
	Rules   []Rule
	Display bool
	// WordGapEm is the gap, in ems of the larger size, past which two glyphs on a line are two words — the page
	// reading's own (`separatesWords`), handed in so this package names no constant of its reader.
	WordGapEm float64
}

// Cause is why a region has no tree; "" when it has one. Four words are D6's table's (docmodel's MathCause*);
// CausePanic is the caller's, set where a panic was recovered, and has no MathCause* yet (P04 maps Parse to Cause).
type Cause string

const (
	CauseNone        Cause = ""
	CauseUnconsumed  Cause = "unconsumed-glyph"
	CauseAmbiguous   Cause = "ambiguous"
	CauseUnsupported Cause = "unsupported-construct"
	CauseOverBound   Cause = "over-bound"
	// CausePanic is set by the caller that recovers a panic in Parse: a crash is a defect to find, never a refusal.
	CausePanic Cause = "parser-panic"
)

// Bounds. MaxGlyphs is chosen from the corpus's largest region (867 glyphs on 17 arXiv sources, 2026-12-08); MaxDepth
// bounds nesting; MaxSteps bounds the work over one region, every piece looked at counted — one level of N pieces
// costs N², so a single level past ~1,400 pieces stops on steps before MaxGlyphs binds.
var (
	MaxGlyphs = 2000
	MaxRules  = 200
	MaxDepth  = 24
	MaxSteps  = 2_000_000
)

// Geometry the reading uses, in ems of the level's size unless said otherwise. The script tests are the carve-out's
// (mathregion.go `mathScriptSize`, `mathScriptMinEm`).
const (
	scriptSize   = 0.85 // a script is at most this size of its base
	scriptMinEm  = 0.05 // and raised or lowered by more than this
	barPad       = 0.5  // points a glyph's centre may stand past a bar's end
	barReachPt   = 1.5  // points a part may stand into or away from its bar, beyond half an em
	rootPadPt    = 1.5  // points between a √'s end and its bar's start
	rowGapEm     = 0.9  // full-size pieces this far off the level's baseline are another row
	cellGapEm    = 0.8  // a gap this wide inside a row parts two cells
	stackedShare = 0.5  // two pieces on one baseline overlapping by this share of the narrower cannot be ordered
	eqnoGapEm    = 2.0  // a display's number stands at least this far right of the formula (TeX: at the line's end)
	stackedEm    = 0.35 // a full-size glyph this far off its level's baseline is on another line
)

// piece is a glyph, or a fraction, radical or table already read — the parts of one level.
type piece struct {
	x0, x1, y, size, lo, hi float64
	text                    string
	face                    Face
	node                    *mathml.Node // set for a composite
	hanging                 bool         // drawn hanging below its baseline (an extension face's glyph, a TeX radical sign)
	glyph                   int          // the glyph's index, -1 for a composite
}

type parser struct {
	in    Input
	steps int
	used  []int // how many times each glyph was taken into the tree
	rules []int // how many times each rule was
	cause Cause
}

func (p *parser) fail(c Cause) {
	if p.cause == CauseNone {
		p.cause = c
	}
}

func (p *parser) spend(n int) bool {
	p.steps += n
	if p.steps > MaxSteps {
		p.fail(CauseOverBound)
		return false
	}
	return true
}

// Parse reads one region. A tree is returned only with CauseNone.
func Parse(in Input) (*mathml.Node, Cause) {
	if len(in.Glyphs) == 0 {
		return nil, CauseUnconsumed
	}
	if len(in.Glyphs) > MaxGlyphs || len(in.Rules) > MaxRules {
		return nil, CauseOverBound
	}
	if in.WordGapEm <= 0 || !finite(in.WordGapEm) {
		in.WordGapEm = 0.15
	}
	// Every refusal is a comparison, and a comparison with NaN is false: a non-finite box would switch them off.
	for _, gl := range in.Glyphs {
		if !finite(gl.X0, gl.X1, gl.Y, gl.Size, gl.Lo, gl.Hi) || gl.Size <= 0 {
			return nil, CauseUnsupported
		}
	}
	for _, r := range in.Rules {
		if !finite(r.X0, r.X1, r.Y) {
			return nil, CauseUnsupported
		}
	}
	p := &parser{in: in, used: make([]int, len(in.Glyphs)), rules: make([]int, len(in.Rules))}
	var ps []piece
	for i, g := range in.Glyphs {
		t := strings.TrimSpace(g.Text)
		if g.Unread || t == "" {
			return nil, CauseUnconsumed
		}
		hanging := g.Face == FaceExtension || (t == "√" && g.Face != FaceUnicode && g.Face != FaceText)
		t = mathml.Styled(strings.ReplaceAll(t, "µ", "μ"), g.Variant) // a text face's micro sign is the Greek letter
		ps = append(ps, piece{x0: g.X0, x1: g.X1, y: g.Y, size: g.Size, lo: g.Lo, hi: g.Hi, text: t, face: g.Face,
			hanging: hanging, glyph: i})
	}
	ps = p.negated(ps)
	if in.Display {
		ps = p.withoutNumber(ps)
	}
	ps = p.composites(ps, 0)
	base, size := levelBase(ps)
	kids := p.level(ps, base, size, 0)
	if p.cause != CauseNone {
		return nil, p.cause
	}
	for _, n := range p.used {
		if n != 1 {
			return nil, CauseUnconsumed
		}
	}
	for _, n := range p.rules {
		if n != 1 {
			return nil, CauseUnconsumed
		}
	}
	tree, err := mathml.New(mathml.Math, kids...)
	if err != nil {
		return nil, CauseOverBound // the only refusal a parsed sequence can meet is the tree's depth
	}
	if !in.Display && len(kids) > 1 && kids[len(kids)-1].Element() == mathml.Operator && trailing[kids[len(kids)-1].Text()] {
		return nil, CauseAmbiguous // an inline formula does not end on a relation or a binary operator: the region took a glyph of the sentence's, or lost the formula's last
	}
	if !mathml.Balanced(tree) {
		return nil, CauseAmbiguous // a bracket closed before it opened, or left open: the region took or lost a glyph
	}
	return tree, CauseNone
}

// negated joins a negation slash (TeX's \not, drawn as its own glyph over the symbol) to the symbol it stands over:
// `=` and the slash are one `≠` (NFC). A slash over nothing stays a glyph of its own.
func (p *parser) negated(ps []piece) []piece {
	out := ps[:0:0]
	var slashes []piece
	for _, pc := range ps {
		if pc.text == "\u0338" {
			slashes = append(slashes, pc)
		} else {
			out = append(out, pc)
		}
	}
	for _, sl := range slashes {
		cx, at := (sl.x0+sl.x1)/2, -1
		for k, pc := range out {
			if cx >= pc.x0-barPad && cx <= pc.x1+barPad && math.Abs(pc.y-sl.y) < scriptMinEm*pc.size && pc.text != "" {
				at = k
				break
			}
		}
		if at < 0 {
			out = append(out, sl)
			continue
		}
		out[at].text = norm.NFC.String(out[at].text + "\u0338")
		p.used[sl.glyph]++
	}
	return out
}

// withoutNumber takes a display's equation number off the right of its baseline: `(`, then letters, digits, dots or
// hyphens, then `)`, standing at least eqnoGapEm clear of everything else. TeX sets it outside the formula, and texmath
// writes none; its glyphs are consumed, never read into the tree.
func (p *parser) withoutNumber(ps []piece) []piece {
	base, size := levelBase(ps)
	var line []int
	for k, pc := range ps {
		if pc.node == nil && !pc.hanging && math.Abs(pc.y-base) < scriptMinEm*size {
			line = append(line, k)
		}
	}
	sort.SliceStable(line, func(a, b int) bool { return ps[line[a]].x0 < ps[line[b]].x0 })
	if len(line) < 3 || ps[line[len(line)-1]].text != ")" {
		return ps
	}
	open := -1
	for j := len(line) - 2; j >= 0; j-- {
		t := ps[line[j]].text
		if t == "(" {
			open = j
			break
		}
		if !allOf([]rune(t), func(r rune) bool {
			return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '–'
		}) {
			return ps
		}
	}
	if open < 0 || open == len(line)-2 {
		return ps
	}
	num := map[int]bool{}
	for _, k := range line[open:] {
		num[k] = true
	}
	x0 := ps[line[open]].x0
	left := math.Inf(-1)
	for k, pc := range ps {
		if !num[k] {
			if pc.x1 > x0-eqnoGapEm*size {
				return ps // something stands within the gap, or beside the number: it is the formula's
			}
			left = math.Max(left, pc.x1)
		}
	}
	if math.IsInf(left, -1) {
		return ps // nothing but the bracket: that is a formula, not its number
	}
	out := ps[:0:0]
	for k, pc := range ps {
		if num[k] {
			p.used[pc.glyph]++
			continue
		}
		out = append(out, pc)
	}
	return out
}

// composites reads every rule, narrowest first so an inner fraction is one piece before the one around it: a radical
// (its √, the pieces under its bar, and a small index before the sign) or a fraction (the pieces over and under it).
func (p *parser) composites(ps []piece, depth int) []piece {
	order := make([]int, len(p.in.Rules))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ra, rb := p.in.Rules[order[a]], p.in.Rules[order[b]]
		return ra.X1-ra.X0 < rb.X1-rb.X0
	})
	for _, ri := range order {
		if !p.spend(len(ps)) {
			return ps
		}
		bar := p.in.Rules[ri]
		if bar.Radical {
			ps = p.radical(ps, ri, depth)
		} else {
			ps = p.fraction(ps, ri, depth)
		}
	}
	return ps
}

func (p *parser) radical(ps []piece, ri, depth int) []piece {
	bar := p.in.Rules[ri]
	root := -1
	for k, pc := range ps {
		if pc.node == nil && pc.text == "√" && math.Abs(pc.x1-bar.X0) <= rootPadPt {
			if root >= 0 {
				p.fail(CauseAmbiguous)
				return ps
			}
			root = k
		}
	}
	if root < 0 {
		return ps // the bar stays unconsumed: refused at the end
	}
	sign := ps[root]
	var inside, index, rest []piece
	for k, pc := range ps {
		switch {
		case k == root:
		case under(pc, bar) || centred(pc, bar) && pc.y < bar.Y && pc.hi <= bar.Y+barReachPt && pc.lo >= sign.lo-barReachPt:
			inside = append(inside, pc) // a radicand's subscript hangs below the bar's reach, never below the sign
		case pc.x1 > sign.x0 && pc.x1 <= sign.x0+0.6*(sign.x1-sign.x0) && pc.size < scriptSize*sign.size &&
			pc.y > sign.y-0.6*sign.size && pc.x0 >= sign.x0-2*sign.size:
			// TeX kerns the sign back under its index (`\mkern-10mu`), so an index reaches over the sign's left edge; a
			// script that ends before the sign is the script of the token before it (`x^2\sqrt{y}`).
			index = append(index, pc)
		default:
			rest = append(rest, pc)
		}
	}
	if len(inside) == 0 {
		return ps
	}
	ib, is := levelBase(inside)
	body := p.row(p.level(inside, ib, is, depth+1))
	if body == nil {
		return ps
	}
	var node *mathml.Node
	var err error
	if len(index) > 0 {
		xb, xs := levelBase(index)
		idx := p.row(p.level(index, xb, xs, depth+1))
		if idx == nil {
			return ps
		}
		node, err = mathml.New(mathml.Root, body, idx)
	} else {
		node, err = mathml.New(mathml.Sqrt, body)
	}
	if err != nil {
		p.fail(CauseOverBound)
		return ps
	}
	p.used[sign.glyph]++
	p.rules[ri]++
	lo := bar.Y
	x0 := sign.x0
	for _, pc := range append(append([]piece(nil), inside...), index...) {
		lo = math.Min(lo, pc.lo)
		x0 = math.Min(x0, pc.x0)
	}
	return append(rest, piece{x0: x0, x1: bar.X1, y: ib, size: is, lo: lo, hi: bar.Y, node: node, glyph: -1})
}

func (p *parser) fraction(ps []piece, ri, depth int) []piece {
	bar := p.in.Rules[ri]
	var num, den, rest []piece
	for _, pc := range ps {
		switch {
		case over(pc, bar):
			num = append(num, pc)
		case under(pc, bar):
			den = append(den, pc)
		default:
			rest = append(rest, pc)
		}
	}
	// A numerator's superscript stands clear of the bar, a denominator's subscript hangs below it: each joins the side
	// whose band it touches.
	if len(num) > 0 && len(den) > 0 {
		rest, num, den = banded(rest, num, den, bar)
	}
	if len(num) == 0 || len(den) == 0 {
		if len(num) > 0 || len(den) > 0 {
			p.fail(CauseUnsupported) // an over- or underline: a bar with one side
		}
		return ps
	}
	nb, ns := levelBase(num)
	db, ds := levelBase(den)
	n := p.row(p.level(num, nb, ns, depth+1))
	d := p.row(p.level(den, db, ds, depth+1))
	if n == nil || d == nil {
		return ps
	}
	node, err := mathml.New(mathml.Frac, n, d)
	if err != nil {
		p.fail(CauseOverBound)
		return ps
	}
	p.rules[ri]++
	lo, hi := bar.Y, bar.Y
	for _, pc := range append(append([]piece(nil), num...), den...) {
		lo, hi = math.Min(lo, pc.lo), math.Max(hi, pc.hi)
	}
	sz := math.Max(ns, ds)
	return append(rest, piece{x0: bar.X0, x1: bar.X1, y: bar.Y - 0.25*sz, size: sz, lo: lo, hi: hi, node: node, glyph: -1})
}

// banded moves from rest every piece centred on the bar that touches the numerator's band from above it, or the
// denominator's from below, until none does.
func banded(rest, num, den []piece, bar Rule) ([]piece, []piece, []piece) {
	for moved := true; moved; {
		moved = false
		nhi, dlo := bar.Y, bar.Y
		for _, pc := range num {
			nhi = math.Max(nhi, pc.hi)
		}
		for _, pc := range den {
			dlo = math.Min(dlo, pc.lo)
		}
		kept := rest[:0:0]
		for _, pc := range rest {
			switch {
			case centred(pc, bar) && pc.y > bar.Y && pc.lo-bar.Y >= -barReachPt && pc.lo <= nhi+barReachPt:
				num, moved = append(num, pc), true
			case centred(pc, bar) && pc.y < bar.Y && bar.Y-pc.hi >= -barReachPt && pc.hi >= dlo-barReachPt:
				den, moved = append(den, pc), true
			default:
				kept = append(kept, pc)
			}
		}
		rest = kept
	}
	return rest, num, den
}

func centred(pc piece, bar Rule) bool {
	cx := (pc.x0 + pc.x1) / 2
	return cx >= bar.X0-barPad && cx <= bar.X1+barPad
}

// over and under say a piece stands on or hangs from a bar: the carve-out's `overBar` and `underBar`.
func over(pc piece, bar Rule) bool {
	return centred(pc, bar) && pc.y > bar.Y && pc.lo-bar.Y >= -barReachPt && pc.lo-bar.Y <= 0.5*pc.size+barReachPt
}

func under(pc piece, bar Rule) bool {
	return centred(pc, bar) && pc.y < bar.Y && bar.Y-pc.hi >= -barReachPt && bar.Y-pc.hi <= 0.5*pc.size+barReachPt
}

// levelBase is a level's baseline and size: its leftmost piece of the largest size that does not hang.
func levelBase(ps []piece) (float64, float64) {
	big := 0.0
	for _, pc := range ps {
		if !pc.hanging {
			big = math.Max(big, pc.size) // a big operator drawn larger is not what sets the line
		}
	}
	best := -1
	for k, pc := range ps {
		if pc.size >= 0.9*big && !pc.hanging && (best < 0 || pc.x0 < ps[best].x0) {
			best = k
		}
	}
	if best < 0 {
		best = 0
	}
	return ps[best].y, ps[best].size
}

// row is a level's nodes as one: the node itself where there is one, an mrow otherwise; nil (and a cause) where the
// level read nothing.
func (p *parser) row(kids []*mathml.Node) *mathml.Node {
	if p.cause != CauseNone {
		return nil
	}
	if len(kids) == 1 {
		return kids[0]
	}
	n, err := mathml.New(mathml.Row, kids...)
	if err != nil {
		p.fail(CauseOverBound)
		return nil
	}
	return n
}

// token is one thing on a level's baseline: a composite, or glyphs read as one number, word, identifier or operator —
// with the accent, limits and scripts it carries.
type token struct {
	node                    *mathml.Node
	glyphs                  []piece
	kind                    mathml.Element
	text                    string
	face                    Face
	x0, x1, y, size, lo, hi float64
	hanging                 bool
	accent                  *piece
	sub, sup, under, over   []piece
}

// accents are the marks TeX sets over a letter as a glyph of their own.
var accents = map[string]bool{"ˆ": true, "^": true, "˜": true, "~": true, "¯": true, "ˉ": true, "˙": true, "¨": true,
	"ˇ": true, "˘": true, "´": true, "`": true, "⃗": true, "˚": true}

// limitBase says a token takes its limits under and over it in a display.
func limitBase(t token) bool {
	return t.hanging && t.face == FaceExtension || mathml.BigOperator(t.text)
}

// level reads one level: the pieces on its baseline left to right as tokens, each with the accent, limits and scripts
// it carries; the rows of a table where full-size pieces stand off the baseline.
func (p *parser) level(ps []piece, base, size float64, depth int) []*mathml.Node {
	if depth > MaxDepth {
		p.fail(CauseOverBound)
		return nil
	}
	if !p.spend(len(ps)*len(ps) + 1) {
		return nil
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].x0 < ps[j].x0 })
	for _, pc := range ps {
		if pc.node == nil && !pc.hanging && pc.size > scriptSize*size && math.Abs(pc.y-base) > rowGapEm*size {
			return p.table(ps, base, size, depth)
		}
	}
	for _, pc := range ps {
		// Full size, off the baseline by more than a script is and less than a row: two lines set close, as a matrix
		// inside a formula is. Not read.
		if pc.node == nil && !pc.hanging && !accents[pc.text] && pc.size > scriptSize*size && math.Abs(pc.y-base) > stackedEm*size {
			p.fail(CauseUnsupported)
			return nil
		}
	}
	var line, small, marks []piece
	for _, pc := range ps {
		switch {
		case pc.node == nil && accents[pc.text]:
			marks = append(marks, pc)
		case pc.node == nil && !pc.hanging && pc.size <= scriptSize*size && math.Abs(pc.y-base) > scriptMinEm*size:
			small = append(small, pc)
		default:
			line = append(line, pc)
		}
	}
	// Two pieces left on one baseline that overlap cannot be ordered.
	for k := 1; k < len(line); k++ {
		a, b := line[k-1], line[k]
		if math.Abs(a.y-b.y) < scriptMinEm*size {
			ov := math.Min(a.x1, b.x1) - math.Max(a.x0, b.x0)
			if ov > 0.5 && ov > stackedShare*math.Min(a.x1-a.x0, b.x1-b.x0) {
				p.fail(CauseAmbiguous)
				return nil
			}
		}
	}
	toks := p.join(line, size)
	// An accent stands over the token its centre is in; one over nothing on the line is an operator of the line.
	for _, m := range marks {
		cx, at := (m.x0+m.x1)/2, -1
		for k := range toks {
			if cx >= toks[k].x0 && cx <= toks[k].x1 && m.y >= toks[k].y-scriptMinEm*size {
				at = k
			}
		}
		switch {
		case at >= 0 && toks[at].accent == nil:
			mc := m
			toks[at].accent = &mc
		case at >= 0:
			p.fail(CauseAmbiguous)
			return nil
		default:
			toks = append(toks, p.join([]piece{m}, size)...)
			sort.SliceStable(toks, func(i, j int) bool { return toks[i].x0 < toks[j].x0 })
		}
	}
	// Limits: in a display, a run of small pieces on one baseline that reaches under or over a limit base is that base's
	// limit as a whole — TeX centres the row on the operator, so its ends may stand past the operator's.
	var lead []piece
	for _, run := range runs(small, size, p.in.WordGapEm) {
		at, above := -1, false
		if p.in.Display {
			for k := range toks {
				q := toks[k]
				if !limitBase(q) {
					continue
				}
				for _, pc := range run {
					if pc.x0 < q.x1 && q.x0 < pc.x1 && (pc.hi <= q.lo+0.2*q.size || pc.lo >= q.hi-0.2*q.size) {
						if at >= 0 && at != k {
							p.fail(CauseAmbiguous) // one row reaching under two operators: whose limit it is is a guess
							return nil
						}
						at, above = k, pc.y > q.y
					}
				}
			}
		}
		if at >= 0 {
			if above {
				toks[at].over = append(toks[at].over, run...)
			} else {
				toks[at].under = append(toks[at].under, run...)
			}
			continue
		}
		for _, pc := range run {
			at := -1
			for k := range toks {
				if toks[k].x0 <= pc.x0 {
					at = k
				}
			}
			switch {
			case at < 0:
				lead = append(lead, pc)
			case pc.y > base:
				toks[at].sup = append(toks[at].sup, pc)
			default:
				toks[at].sub = append(toks[at].sub, pc)
			}
		}
	}
	var out []*mathml.Node
	if len(lead) > 0 {
		var sub, sup []piece
		for _, pc := range lead {
			if pc.y > base {
				sup = append(sup, pc)
			} else {
				sub = append(sub, pc)
			}
		}
		empty, _ := mathml.New(mathml.Row)
		n := p.scripted(empty, sub, sup, depth)
		if n == nil {
			return nil
		}
		out = append(out, n)
	}
	for _, t := range toks {
		n := p.emit(t, depth)
		if n == nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// runs cuts a level's small pieces into runs on one baseline with no wider gap than a word's — a limit's row, a
// script's content — in left-to-right order.
func runs(small []piece, size, gapEm float64) [][]piece {
	var out [][]piece
	for _, pc := range small {
		joined := false
		for k := range out {
			last := out[k][len(out[k])-1]
			if math.Abs(pc.y-last.y) < scriptMinEm*size && pc.x0-last.x1 <= 2*gapEm*math.Max(size, pc.size) {
				out[k] = append(out[k], pc)
				joined = true
				break
			}
		}
		if !joined {
			out = append(out, []piece{pc})
		}
	}
	return out
}

// join makes a level's line into tokens: adjacent digits one number, adjacent upright letters one word, each maths
// italic letter its own identifier, anything else an operator, a composite itself.
func (p *parser) join(line []piece, size float64) []token {
	var out []token
	for _, pc := range line {
		kind := classOf(pc)
		if pc.node == nil && len(out) > 0 {
			t := &out[len(out)-1]
			if t.node == nil && t.kind == kind && t.face == pc.face && (kind == mathml.Number || kind == mathml.Ident && pc.face == FaceText) &&
				pc.x0-t.x1 <= p.in.WordGapEm*math.Max(size, pc.size) && math.Abs(pc.y-t.y) < scriptMinEm*size {
				t.glyphs = append(t.glyphs, pc)
				t.text += pc.text
				t.x1, t.lo, t.hi = math.Max(t.x1, pc.x1), math.Min(t.lo, pc.lo), math.Max(t.hi, pc.hi)
				continue
			}
			// TeX builds a long arrow from two glyphs pulled together (\joinrel): `=` and `⇒` touching are one `⇒`.
			if whole, ok := joinrel[t.text+pc.text]; ok && t.node == nil && len(t.glyphs) == 1 &&
				pc.x0-t.x1 <= scriptMinEm*size && math.Abs(pc.y-t.y) < scriptMinEm*size {
				t.glyphs = append(t.glyphs, pc)
				t.text = whole
				t.x1, t.lo, t.hi = math.Max(t.x1, pc.x1), math.Min(t.lo, pc.lo), math.Max(t.hi, pc.hi)
				continue
			}
		}
		t := token{node: pc.node, kind: kind, text: pc.text, face: pc.face, x0: pc.x0, x1: pc.x1, y: pc.y, size: pc.size,
			lo: pc.lo, hi: pc.hi, hanging: pc.hanging}
		if pc.node == nil {
			t.glyphs = []piece{pc}
		}
		out = append(out, t)
	}
	return out
}

// trailing are the operators an inline formula does not end on.
var trailing = map[string]bool{"=": true, "+": true, "−": true, "-": true, "×": true, "/": true, "→": true, "≤": true,
	"≥": true, "≈": true, "≠": true, "∈": true, "⊂": true, "⊆": true, "<": true, ">": true}

// joinrel are the arrows TeX draws as two glyphs set touching, by the pair's text, and the one arrow each is.
var joinrel = map[string]string{"−→": "→", "-→": "→", "←−": "←", "←-": "←", "←→": "↔", "=⇒": "⇒", "⇐=": "⇐", "⇐⇒": "⇔"}

// emit is a token's node with its accent, limits and scripts, its glyphs counted as taken.
func (p *parser) emit(t token, depth int) *mathml.Node {
	n := t.node
	if n == nil {
		var err error
		if n, err = mathml.Leaf(t.kind, t.text); err != nil {
			p.fail(CauseUnsupported)
			return nil
		}
		for _, g := range t.glyphs {
			p.used[g.glyph]++
		}
	}
	if t.accent != nil {
		mark, err := mathml.Leaf(mathml.Operator, t.accent.text)
		if err == nil {
			n, err = mathml.New(mathml.Over, n, mark)
		}
		if err != nil {
			p.fail(CauseOverBound)
			return nil
		}
		p.used[t.accent.glyph]++
	}
	if n = p.limited(n, t.under, t.over, depth); n == nil {
		return nil
	}
	return p.scripted(n, t.sub, t.sup, depth)
}

// scripted is a base with its subscript and superscript pieces.
func (p *parser) scripted(base *mathml.Node, sub, sup []piece, depth int) *mathml.Node {
	return p.attach(base, sub, sup, depth, mathml.Sub, mathml.Sup, mathml.SubSup)
}

// limited is a base with its limits under and over it.
func (p *parser) limited(base *mathml.Node, under, over []piece, depth int) *mathml.Node {
	return p.attach(base, under, over, depth, mathml.Under, mathml.Over, mathml.UnderOver)
}

// attach reads the pieces below and above a base as levels of their own and hangs them on it.
func (p *parser) attach(base *mathml.Node, below, above []piece, depth int, one, other, both mathml.Element) *mathml.Node {
	read := func(s []piece) *mathml.Node {
		b, z := levelBase(s)
		return p.row(p.level(s, b, z, depth+1))
	}
	var n *mathml.Node
	var err error
	switch {
	case len(below) > 0 && len(above) > 0:
		s, u := read(below), read(above)
		if s == nil || u == nil {
			return nil
		}
		n, err = mathml.New(both, base, s, u)
	case len(below) > 0:
		s := read(below)
		if s == nil {
			return nil
		}
		n, err = mathml.New(one, base, s)
	case len(above) > 0:
		u := read(above)
		if u == nil {
			return nil
		}
		n, err = mathml.New(other, base, u)
	default:
		return base
	}
	if err != nil {
		p.fail(CauseOverBound)
		return nil
	}
	return n
}

// classOf is the token a glyph is: a number, an identifier (a letter), or an operator.
func classOf(pc piece) mathml.Element {
	r := []rune(pc.text)
	switch {
	case len(r) >= 1 && allOf(r, unicode.IsDigit):
		return mathml.Number
	case len(r) >= 1 && allOf(r, unicode.IsLetter):
		return mathml.Ident
	}
	return mathml.Operator
}

func allOf(r []rune, f func(rune) bool) bool {
	for _, c := range r {
		if !f(c) {
			return false
		}
	}
	return true
}

// table reads a level whose full-size pieces stand on several baselines: rows by baseline, cells by a wide gap, every
// row the same number of cells, and only between a delimiter on the left (a matrix, cases) — anything else is
// `unsupported-construct`, because a multi-line display read as the wrong table is a silently wrong tree.
func (p *parser) table(ps []piece, base, size float64, depth int) []*mathml.Node {
	var left, right *piece
	var body []piece
	for k := range ps {
		pc := ps[k]
		if pc.hanging && pc.face == FaceExtension && pc.node == nil {
			switch {
			case left == nil && k == 0:
				left = &ps[k]
				continue
			case k == len(ps)-1:
				right = &ps[k]
				continue
			}
		}
		body = append(body, pc)
	}
	if left == nil || len(body) == 0 {
		p.fail(CauseUnsupported)
		return nil
	}
	sort.SliceStable(body, func(i, j int) bool { return body[i].y > body[j].y })
	_, bz := levelBase(body)
	var rows [][]piece
	var scripts []piece
	for _, pc := range body {
		if pc.size <= scriptSize*bz {
			scripts = append(scripts, pc) // placed below, once every row's baseline is known
			continue
		}
		if n := len(rows); n > 0 {
			b, z := levelBase(rows[n-1])
			if math.Abs(pc.y-b) <= rowGapEm*z {
				rows[n-1] = append(rows[n-1], pc)
				continue
			}
		}
		rows = append(rows, []piece{pc})
	}
	// A script belongs to the row whose baseline is nearest — a lower row's superscript stands above that row's
	// baseline, so taking it in y order gave it to the row above. Two rows about as near is a guess: refused.
	for _, pc := range scripts {
		best, second := -1, math.Inf(1)
		bestD := math.Inf(1)
		for k, r := range rows {
			b, _ := levelBase(r)
			switch d := math.Abs(pc.y - b); {
			case d < bestD:
				best, second, bestD = k, bestD, d
			case d < second:
				second = d
			}
		}
		if best < 0 || second-bestD < 0.2*bz {
			p.fail(CauseAmbiguous)
			return nil
		}
		rows[best] = append(rows[best], pc)
	}
	if len(rows) < 2 {
		p.fail(CauseUnsupported)
		return nil
	}
	var trs []*mathml.Node
	cells := -1
	for _, r := range rows {
		sort.SliceStable(r, func(i, j int) bool { return r[i].x0 < r[j].x0 })
		var groups [][]piece
		end := math.Inf(-1)
		for _, pc := range r {
			if len(groups) == 0 || pc.x0-end > cellGapEm*size {
				groups = append(groups, nil)
			}
			groups[len(groups)-1] = append(groups[len(groups)-1], pc)
			end = math.Max(end, pc.x1)
		}
		if cells >= 0 && len(groups) != cells {
			p.fail(CauseUnsupported)
			return nil
		}
		cells = len(groups)
		var tds []*mathml.Node
		for _, g := range groups {
			b, z := levelBase(g)
			kids := p.level(g, b, z, depth+1)
			if p.cause != CauseNone {
				return nil
			}
			td, err := mathml.New(mathml.TableCell, kids...)
			if err != nil {
				p.fail(CauseOverBound)
				return nil
			}
			tds = append(tds, td)
		}
		tr, err := mathml.New(mathml.TableRow, tds...)
		if err != nil {
			p.fail(CauseOverBound)
			return nil
		}
		trs = append(trs, tr)
	}
	tbl, err := mathml.New(mathml.Table, trs...)
	if err != nil {
		p.fail(CauseOverBound)
		return nil
	}
	var out []*mathml.Node
	for _, d := range []*piece{left, nil, right} {
		if d == nil {
			if len(out) == 0 || out[len(out)-1] != tbl {
				out = append(out, tbl)
			}
			continue
		}
		mo, err := mathml.Leaf(mathml.Operator, d.text)
		if err != nil {
			p.fail(CauseUnsupported)
			return nil
		}
		p.used[d.glyph]++
		out = append(out, mo)
	}
	return out
}

// finite says whether every value is a number: neither NaN nor an infinity.
func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
