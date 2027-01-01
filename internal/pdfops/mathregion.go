package pdfops

import (
	"math"
	"nib/internal/mathgeom"
	"nib/internal/mathml"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The maths carve-out (PLAN-pdf-maths D5 and grill pin A2; P02.S01 T03). The export reader alone calls it
// (`readPageExportLayout`): the tag proposer and reflow never see it, so what they read is unchanged.
//
// **pdfTeX keeps one run while the font holds**, so prose and the text-face parts of a formula share runs ("Sand is poured
// onto a surface at 15 cm", ") = sec", "2. Find the limit lim" — measured on testdata/tex/unicode.pdf). A region is
// therefore cut at GLYPHS, never at runs:
//
//  1. Seeds are the glyphs set in a maths face (`mathFaceOf`): the face table lists maths faces only, so prose is never a
//     seed — the `=`, the `2` and `sin` of `x = 2\sin y` are set in CMR10, the prose face.
//  2. A smaller glyph raised or lowered beside a region joins it (a script or a limit), and so does an accent mark set
//     over one of its glyphs — TeX takes `\hat`, `\tilde`, `\bar`, `\dot` from the prose face (`accentOver`).
//  3. A thin horizontal rule joins as a fraction bar when glyphs stand above and below it, it touches a region, and it is
//     drawn as a bar for them (`barFits`: no wider than the wider part, each part one piece, neither going on past it as
//     text), or as a radical's bar where it starts at a `√`'s top; what stands over and under it joins too. Matching
//     looks at no more than `mathRuleBudget` glyphs across all its passes; past it no further rule is matched and those
//     left are counted (`ExportFormulas.RuleBudget`).
//  4. The reach: on a region's baseline a text-face token beside it is taken while it is digits, an operator, relation
//     or bracket symbol, one of `mathOperatorNames`, a `:` set solid against `=`, a `;` or `,` between two of its glyphs
//     (`innerSemicolon`), or the base of a script the region took
//     (set solid against it). Any other word stops it, and so does sentence punctuation.
//  5. Past `mathRegionCap` regions on a page the rest stay text, counted `OverCap` — before any line is joined.
//  6. A line holding nothing but formulas is one (`joinLines`), and a display line is judged by its span (A7, A8):
//     words inside it are the display's only where set apart by a \quad or where the line is inset from its column's
//     text (K2); no line runs across a column's or a cell's gutter (K1).
//  7. A region whose band holds no prose within `joinGapEm` is a display; an equation number on its band is part of it,
//     and display bands with no prose between them are one display.
//  8. Each region becomes ONE synthetic run — its main baseline and size, its box across, its linear text
//     (`formulaLinearText`) — and goes through the one grouping door with every other run.
//
// **Declared** (ADR-228): a formula with no glyph in a maths face stays prose; a Type 3 maths face has no family name to
// match; a document naming its text face as a maths face makes its text a formula (counted, so not silent); a rotated,
// vertical or reversed run never joins a region.

// mathFace is what the face table says of a font: not a maths face, or which kind. The later geometry reads this class,
// never a font's name.
type mathFace uint8

const (
	notMathFace   mathFace = iota
	mathLetters            // italic letters and Greek (CMMI)
	mathSymbols            // operators, relations, arrows (CMSY, the AMS symbol fonts)
	mathExtension          // big operators and delimiters, drawn HANGING below their baseline (CMEX)
	mathUnicode            // a Unicode maths font holding all of these (an OpenType MATH font)
)

// mathFaceRows is the face table: a prefix of the family name — subset tag dropped, lower case, letters and digits only —
// and the class, matched in order (a longer prefix before a shorter one it begins with). Maths faces ONLY: never a text
// face of the same family, and never `Symbol`, which Word sets its bullets in.
var mathFaceRows = []struct {
	prefix string
	class  mathFace
	from   string // provenance
}{
	{"cmmib", mathLetters, "AMS bold math italic (amsfonts CMMIB5-10), selected by \\boldmath and \\bm"},
	{"cmmi", mathLetters, "Computer Modern math italic, every pdflatex formula's letters (measured: unicode.pdf CMMI10, CMMI7)"},
	{"cmbsy", mathSymbols, "AMS bold math symbols (amsfonts CMBSY5-10)"},
	{"cmsy", mathSymbols, "Computer Modern math symbols (measured: unicode.pdf CMSY10, CMSY7)"},
	{"cmex", mathExtension, "Computer Modern math extension, big operators and delimiters (measured: unicode.pdf CMEX10)"},
	{"msam", mathSymbols, "AMS symbol font A (amssymb)"},
	{"msbm", mathSymbols, "AMS symbol font B, blackboard bold (amssymb \\mathbb)"},
	{"eufm", mathLetters, "Euler Fraktur (amsfonts \\mathfrak)"},
	{"eufb", mathLetters, "Euler Fraktur bold (amsfonts)"},
	{"eusm", mathLetters, "Euler script (eucal \\mathcal)"},
	{"eusb", mathLetters, "Euler script bold (eucal)"},
	{"euex", mathExtension, "Euler extension (euler package)"},
	{"rsfs", mathLetters, "Ralph Smith's formal script (mathrsfs \\mathscr)"},
	{"lmmathitalic", mathLetters, "Latin Modern math italic, Type 1 (lmodern package; measured: lmodern.pdf LMMathItalic10/7-Regular)"},
	{"lmmathsymbols", mathSymbols, "Latin Modern math symbols, Type 1 (lmodern package; measured: lmodern.pdf LMMathSymbols10/7-Regular)"},
	{"lmmathextension", mathExtension, "Latin Modern math extension, Type 1 (lmodern package; measured: lmodern.pdf LMMathExtension10-Regular)"},
	{"latinmodernmath", mathUnicode, "latinmodern-math.otf, unicode-math's default under XeLaTeX and LuaLaTeX"},
	{"stixtwomath", mathUnicode, "STIX Two Math (OpenType MATH)"},
	{"stixmath", mathUnicode, "STIX Math (OpenType MATH)"},
	{"stixsize", mathExtension, "STIX 1 size variants (STIXSizeOneSym and its siblings, stix package)"},
	{"xitsmath", mathUnicode, "XITS Math (OpenType MATH)"},
	{"cambriamath", mathUnicode, "Cambria Math, Word's equation font"},
	{"mathjaxsize", mathExtension, "MathJax size variants (MathJax_Size1-4)"},
	{"mathjax", mathUnicode, "MathJax's fonts, which set only formulas (MathJax_Main, MathJax_Math, …)"},
	{"standardsymlslant", mathLetters, "URW's Symbol slanted (StandardSymL-Slant_167): mathptmx's Greek, a face fonts map only for maths (measured: 2505.24725's μ)"},
	{"txsy", mathSymbols, "txfonts math symbols"},
	{"txex", mathExtension, "txfonts math extension"},
	{"pxsy", mathSymbols, "pxfonts math symbols"},
	{"pxex", mathExtension, "pxfonts math extension"},
	{"esint", mathExtension, "esint's integrals"},
	{"pazomathblackboardbold", mathSymbols, "mathpazo's \\mathbb (PazoMathBlackboardBold; measured: 2605.18304's ℂ, /pending 1012)"},
	{"pazomathitalic", mathLetters, "mathpazo's italic Greek (PazoMath-Italic; measured: 2605.18304's δ, π, /pending 1012)"},
	{"pazomath", mathLetters, "mathpazo's upright Greek and symbols (PazoMath; measured: 2605.18304's Λ, /pending 1012)"},
	{"texmatha", mathSymbols, "mathabx's operators, relations and brackets (TeX-matha10; measured: 2405.12009, /pending 1041)"},
	{"texmathb", mathSymbols, "mathabx's rarer symbols (TeX-mathb10; measured: 2405.12009, /pending 1041)"},
	{"texmathx", mathExtension, "mathabx's big operators and delimiters, hanging as CMEX's do (TeX-mathx10; measured: 2405.12009, /pending 1041)"},
	{"stmary", mathSymbols, "St Mary Road symbols (stmaryrd; measured: 2605.18304, /pending 1012)"},
}

// mathFaceOf is the face table's answer for a run's /BaseFont. TeX Gyre's maths faces (TeXGyreTermesMath,
// TeXGyrePagellaMath, …) are the one row that is not a prefix: the family is TeX Gyre and the face says Math.
func mathFaceOf(baseFont string) mathFace {
	key := fontKey(baseFont)
	for _, row := range mathFaceRows {
		if strings.HasPrefix(key, row.prefix) {
			return row.class
		}
	}
	if strings.HasPrefix(key, "texgyre") && strings.Contains(key, "math") {
		return mathUnicode
	}
	return notMathFace
}

// mathGreekInProse says a glyph is a Greek letter set in Computer Modern's or Latin Modern's upright prose face, which
// only a formula sets there: OT1 and T1, the encodings those faces carry text in, have no Greek, and TeX takes `\Theta`,
// `\Lambda`, `\Psi` and the other upright capitals from the roman face's OT1 slots (/pending 1012: 2603.18367's and
// 2611.35739's lone `$\Theta$`, `$\Lambda$`, `$\Psi$` were never seeded). Any other face's Greek is a Greek word's.
func mathGreekInProse(baseFont, text string) bool {
	text = texGreek(baseFont, text)
	c, n := utf8.DecodeRuneInString(text)
	if n == 0 || n != len(text) || !(c >= 'Α' && c <= 'Ω' || c >= 'α' && c <= 'ω') {
		return false
	}
	key := fontKey(baseFont)
	return strings.HasPrefix(key, "cmr") || strings.HasPrefix(key, "cmbx") || strings.HasPrefix(key, "lmroman")
}

// texGreek gives a TeX face's Greek letters back where the document's /ToUnicode named a sign (/pending 1023). pdfTeX's
// `glyphtounicode.tex` is Adobe's glyph list, which reads the glyph `Delta` as U+2206 INCREMENT, `Omega` as U+2126 OHM
// SIGN and `mu` as U+00B5 MICRO SIGN, and writes that into the map of every Computer Modern and Latin Modern font: in
// these faces the glyph is TeX's `\Delta`, `\Omega`, `\mu` (`\triangle` is another glyph, `triangle`). Only the
// carve-out reads it — its atoms and its seed — so a formula's text, picture alt and tree say the letter while prose
// keeps the document's own text for search and copy. µ is the maths italic's alone: a text face's µ may be a unit's.
func texGreek(baseFont, text string) string {
	key := fontKey(baseFont)
	tex := strings.HasPrefix(key, "cm") || strings.HasPrefix(key, "lmroman") || strings.HasPrefix(key, "lmmathitalic") ||
		strings.HasPrefix(key, "lmsans")
	if !tex || !strings.ContainsAny(text, "\u2206\u2126\u00b5") {
		return text
	}
	italic := strings.HasPrefix(key, "cmmi") || strings.HasPrefix(key, "lmmathitalic")
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\u2206':
			return '\u0394'
		case c == '\u2126':
			return '\u03a9'
		case c == '\u00b5' && italic:
			return '\u03bc'
		}
		return c
	}, text)
}

// mathTextItalicRows pair a maths family whose letters TeX takes from the prose's own italic face with that face:
// mathpazo sets a formula's Latin letters in Palatino's text italic (URW Palladio), mathptmx in Times' (Nimbus Roman),
// so no face table can seed them (/pending 1012: 2605.18304, 1,202 formulas missed, 558 of them one letter).
var mathTextItalicRows = []struct{ family, italic string }{
	{"pazomath", "urwpalladiolital"},
	{"standardsymlslant", "nimbusromno9lreguital"},
}

// mathTextItalicOf is the italic face whose lone letters are a formula's on this page: the pair's italic, where the page
// sets a glyph in its maths family — "" on any other page.
func mathTextItalicOf(runs []textRun) string {
	for _, r := range runs {
		key := fontKey(r.baseFont) // every family in the rows is a maths face's, so a text face never matches
		for _, row := range mathTextItalicRows {
			if strings.HasPrefix(key, row.family) {
				return row.italic
			}
		}
	}
	return ""
}

// fontKey is a base font's name as the face and variant tables read it: the subset tag off, lower case, letters and
// digits only.
func fontKey(baseFont string) string {
	name := baseFont
	if len(name) > 7 && name[6] == '+' && strings.IndexFunc(name[:6], func(r rune) bool { return r < 'A' || r > 'Z' }) < 0 {
		name = name[7:]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mathOperatorNames are the operator names a formula sets in the prose face (`\sin`, `\lim`, …): the one list the reach
// takes a word from. LaTeX's own (the \log family), then the upright names papers declare with `\operatorname`,
// `\mathrm` or `\textrm` for the real and imaginary part, the trace, the diagonal, the sign, the support, the error
// function, variance and covariance (review wave A2: `\textrm{Re}`, `\textrm{Im}` and `\textrm{Tr}` opening a display's
// line in 2611.35739 left that line prose). No name that is also an English word (`span`, `rank`, `sign`): the reach
// spans a word space, so "of rank $n$" would take it.
var mathOperatorNames = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`sin cos tan sec csc cot arcsin arccos arctan sinh cosh tanh coth sech csch log ln lg
		exp lim liminf limsup max min sup inf det dim ker deg gcd lcm arg Pr hom mod
		Re Im Tr tr diag sgn supp erf Var Cov`) {
		mathOperatorNames[w] = true
	}
}

// FormulaUnreadable is the fixed words a formula is said in where nothing of it reads as text: a region of glyphs Nib
// cannot read, and a tagged document's Formula element with no /Alt and no region of the page under it (read.Read). One
// string for both, so the two readings of one formula cannot say it differently.
const FormulaUnreadable = "formula, not readable as text"

// The carve-out's geometry, in ems of the glyphs it compares.
const (
	mathThinGapEm  = 0.2        // TeX's thin space (1/6 em) fits; a shrunk word space (2/9 em at the least) does not
	mathReachEm    = 0.6        // the widest gap a region reaches across to a glyph beside it: past TeX's thick space and a word space
	mathBaselineEm = baselineEm // two glyphs this near in height are on one baseline: the page reading's own constant (K9)
	mathLineGapEm  = 3.0        // a display's parts stand at most this far apart on its line: \qquad is 2 em, a matrix column 1 em
	// mathQuadEm is the least gap that sets a display's text word apart from its formulas (K2): a \quad is exactly 1 em,
	// and 0.8 em is a fifth under it — room for an em measured against the word's size where the formula's is larger —
	// and well over the widest word space pdfTeX sets at its default \tolerance of 200 (badness 100·r³ ≤ 200, so a CM
	// word space of 1/3 em stretches by at most 1.26 × its 1/6 em: 0.54 em).
	mathQuadEm = 0.8
	// mathTextNearEm is how far above and below a display line its paragraph's text is looked for: past TeX's display
	// skips (\abovedisplayskip 1.2 em) and a line of text, short of a page of other paragraphs.
	mathTextNearEm   = 6.0
	mathScriptSize   = 0.85 // a script is at most this size of its base (TeX: 0.7 and 0.5)
	mathScriptMinEm  = 0.05 // and is raised or lowered by more than this
	mathScriptMaxEm  = 0.75 // and by no more than this (a limit under a big operator is reached through its hanging box)
	mathRuleThick    = 1.5  // a rule is at most this thick, in points, to be a fraction or radical bar
	mathBandOverlap  = 0.3  // two regions merge where their bands overlap by this share of the shorter
	mathUnreadable   = FormulaUnreadable
	mathRegionMinCap = 256
)

// mathRegionCap bounds the regions one page holds; past it the rest stay text, counted `OverCap` (D5's per-page pin).
// It is 4× the most any fixture or corpus page produced, and never under 256: measured 2026-12-07, 78 regions on one page
// of arXiv 2506.05492 (the fixture 8, Stitz-Zeager pp. 300-302 at most 40). A variable so a test can lower it.
var mathRegionCap = max(mathRegionMinCap, 4*78)

// mathRuleBudget bounds the comparisons one page's rule matching makes (`coverBudget`'s shape): the glyphs it looks at,
// counted as it looks across every pass of the carve-out's fixed points (K5). Past it no further rule is matched and every
// rule not yet matched is counted `RuleBudget`. A variable so a test can lower it.
var mathRuleBudget = 50_000_000

// ExportFormulas counts what the carve-out did on a page (P02.S01): the regions it found, inline and display, and why
// any glyph or rule that might have belonged to one did not.
type ExportFormulas struct {
	Inline, Display int
	// OverCap counts regions past `mathRegionCap` (counted before the line joins, so a count of the regions as the
	// reach and the rules left them), left as text; RuleBudget the rules not matched when the matching had looked at
	// `mathRuleBudget` glyphs; Unsplittable the runs a region took whose glyphs do not rebuild their text (kept whole);
	// Unreadable the regions with no glyph that reads as text (written as `mathUnreadable`'s words).
	OverCap, RuleBudget, Unsplittable, Unreadable int
	// VectorMaths counts formulas drawn as shapes inside a line of text, kept as pictures (PLAN-pdf-maths D11): apart
	// from Inline, which counts the glyph formulas the carve-out found, and never Unreadable (a picture is not a glyph
	// nobody can read). VectorBudget counts pages whose maths drawn as shapes was not looked for: the shape stage
	// stopped at `vectorBudget`, or the carve-out capped the page (P05 phase-close review).
	VectorMaths, VectorBudget int
}

// Add sums o into f.
func (f *ExportFormulas) Add(o ExportFormulas) {
	f.Inline += o.Inline
	f.Display += o.Display
	f.OverCap += o.OverCap
	f.RuleBudget += o.RuleBudget
	f.Unsplittable += o.Unsplittable
	f.VectorMaths += o.VectorMaths
	f.VectorBudget += o.VectorBudget
	f.Unreadable += o.Unreadable
}

// carvedFormula is one region as the carve-out leaves it: its box in user space, whether it is a display, every glyph's
// text it holds (in the order the page draws them — the fixture compares them as a multiset) and its linear text.
type carvedFormula struct {
	box     [4]float64
	display bool
	glyphs  string
	text    string
}

// mathCarve is the carve-out's answer for a page.
type mathCarve struct {
	formulas []carvedFormula
	counts   ExportFormulas
	// unread counts the undecoded glyphs the regions took: inside a formula a glyph with no text is consumed by it, so the
	// page's `UnreadGlyphs` no longer counts it (G2).
	unread int
	// ruleLooks is how many glyphs the rule matching looked at, every pass counted: what mathRuleBudget bounds (K5).
	ruleLooks int
	// consumedPaths are the indexes, in the page's whole paths, of the paths the regions' rules were cut from
	// (`pageShape.path`): consumed once, so never read again as maths drawn as shapes (D11's consumed-once pin).
	consumedPaths map[int]bool
}

// tokenClass is what a token is to the reach.
type tokenClass uint8

const (
	tokWord tokenClass = iota
	tokDigits
	tokSymbol
	tokPunct
	tokUnread
)

// mathAtom is one glyph of an eligible run — or a whole run whose glyphs do not rebuild its text.
type mathAtom struct {
	run, g  int // the run, and the glyph in it (-1: the run kept whole)
	x0, x1  float64
	y, size float64
	lo, hi  float64 // the band the glyph occupies about its baseline
	text    string
	decoded bool
	face    mathFace
	tok     int
	region  int // -1: none
	seed    bool
	opaque  bool // a run of text Nib cannot read, in a face that is not a maths face: never taken, but it is prose
	// overBound is a glyph of a region past `mathRegionCap`: text again, and never taken into another region.
	overBound bool
}

type mathToken struct {
	atoms []int
	class tokenClass
	text  string
}

// mathRule is a thin horizontal rule a region may take: a fraction's bar or a radical's.
type mathRule struct {
	shape   int
	x0, x1  float64
	y       float64
	radical bool
	region  int // -1: not taken
}

type mathPage struct {
	parse   bool // read each kept region's tree (carveMathsWith)
	runs    []textRun
	atoms   []mathAtom
	toks    []mathToken
	rules   []mathRule
	parent  []int // union-find over regions
	buckets map[int][]int
	maxSize float64
	queue   []int
	// gutters are the page's column and cell gutters as its runs show them before the carve-out (`linesBeforeGutters`,
	// `guttersOf`, ADR-155): a line of formulas never runs across one (`lineAround`, K1).
	gutters *pageGutters
	// lines are the page's lines as drawn, before the carve-out, as `lineSegments` makes them: the text a display line is
	// inset from (`insetFromItsText`).
	lines []*textLine
	// grids are the page's regular ruled grids as the table reading finds them (`ruledGrids`, ADR-121): a formula is in
	// one cell, so no line and no stack of displays is read across a cell's rule (`cellOf`, review wave A2).
	grids []ruledGrid
	// memb and ruleOf index each region's atoms and rules by its root (K4): kept as the regions are made, taken into and
	// joined, so no phase scans every atom for every region. Only a root's entries are live.
	memb, ruleOf [][]int
	// spent counts the atoms the rule matching has looked at (K5): `mathRuleBudget` bounds it across every pass of the
	// fixed point, and past it no further rule is matched.
	spent    int
	counting bool
	spentOut bool // the budget ran out: no rule is matched from then on
}

const mathBucket = 6.0

func (p *mathPage) find(r int) int {
	for p.parent[r] != r {
		p.parent[r] = p.parent[p.parent[r]]
		r = p.parent[r]
	}
	return r
}

func (p *mathPage) regionOf(a int) int {
	if p.atoms[a].region < 0 {
		return -1
	}
	return p.find(p.atoms[a].region)
}

func (p *mathPage) newRegion() int {
	p.parent = append(p.parent, len(p.parent))
	p.memb = append(p.memb, nil)
	p.ruleOf = append(p.ruleOf, nil)
	return len(p.parent) - 1
}

// union joins two regions and returns the root; the smaller's index entries move to the larger.
func (p *mathPage) union(a, b int) int {
	a, b = p.find(a), p.find(b)
	if a == b {
		return a
	}
	if len(p.memb[a]) < len(p.memb[b]) {
		a, b = b, a
	}
	p.parent[b] = a
	p.memb[a], p.memb[b] = append(p.memb[a], p.memb[b]...), nil
	p.ruleOf[a], p.ruleOf[b] = append(p.ruleOf[a], p.ruleOf[b]...), nil
	return a
}

// join puts atom i into region r, indexed.
func (p *mathPage) join(i, r int) {
	r = p.find(r)
	p.atoms[i].region = r
	p.memb[r] = append(p.memb[r], i)
}

// release takes every atom out of region r: they are text again.
func (p *mathPage) release(r int) {
	r = p.find(r)
	for _, i := range p.memb[r] {
		p.atoms[i].region = -1
	}
	p.memb[r] = nil
}

// takeable says whether atom i may be taken into a region: not prose Nib cannot read, not a glyph past the cap. A line
// join counts only these: counting a glyph past the cap that `take` then skips reported a join every pass, and
// `for p.joinLines(…)` never ended (review wave A2, found building a rule that marked glyphs the same way).
func (p *mathPage) takeable(i int) bool {
	a := p.atoms[i]
	return !a.opaque && !a.overBound
}

// take puts token t into region r and queues its atoms.
func (p *mathPage) take(t, r int) {
	for _, a := range p.toks[t].atoms {
		at := &p.atoms[a]
		if !p.takeable(a) {
			continue
		}
		if at.region >= 0 {
			if p.find(at.region) != p.find(r) {
				r = p.union(r, at.region)
			}
			continue
		}
		p.join(a, r)
		p.queue = append(p.queue, a)
	}
}

// eligibleForMaths says whether a run may join a region: drawn content, upright and left to right. A run in a maths face
// whose glyphs have no text at all is one too — a line takes no such run, so without the region its glyphs are lost (G2,
// S10: the region says so in words).
func eligibleForMaths(r textRun, face mathFace) bool {
	return upright(r) && (joinsALine(r) || (face != notMathFace && !r.decoded && len(r.glyphs) > 0))
}

// upright says whether a run is drawn content set upright and left to right: not an artifact, not turned, vertical or
// reversed, and not invisible (render mode 3). Both of the carve-out's run tests ask it.
func upright(r textRun) bool {
	return !r.artifact && !r.rotated && !r.vertical && !r.reversed && r.state.tr != 3
}

// opaqueProse says whether a run is prose Nib cannot read: drawn glyphs with no text, upright, in a face that is not a
// maths face — a Type 3 bitmap text face (measured: 2506.05492 built without cm-super sets its prose in EC fonts at 600
// dpi, and pdflatex sets T1 text that way wherever cm-super is absent). It is never taken into a region, but a band it
// stands on holds prose, so a formula beside it is not a display, and it parts two displays (`mergeDisplays`).
func opaqueProse(r textRun, face mathFace) bool {
	return face == notMathFace && !r.decoded && len(r.glyphs) > 0 && upright(r)
}

// glyphsRebuild says whether a run's glyphs, with a space where a gap inside the run parts two words, are its text — what
// a cut at a glyph needs to be true.
func glyphsRebuild(r textRun) bool {
	if len(r.glyphs) == 0 {
		return false
	}
	var b strings.Builder
	for _, g := range r.glyphs {
		if g.wordBefore {
			b.WriteByte(' ')
		}
		b.WriteString(g.text)
	}
	return b.String() == r.text
}

func runeClass(r rune) tokenClass {
	switch {
	case unicode.IsDigit(r):
		return tokDigits
	case unicode.IsLetter(r) || unicode.Is(unicode.Mn, r):
		return tokWord
	case unicode.In(r, unicode.Sm, unicode.Ps, unicode.Pe) || r == '*':
		return tokSymbol
	}
	return tokPunct
}

// atomBand is the height a glyph occupies about its baseline: a quarter em below and three quarters above, except a big
// operator or delimiter of an extension face and a radical sign, which TeX's fonts draw hanging below the baseline.
func atomBand(y, size float64, face mathFace, text string) (float64, float64) {
	if face == mathExtension || (text == "√" && face != mathUnicode && face != notMathFace) {
		return y - 1.2*size, y + 0.1*size
	}
	return y - 0.25*size, y + 0.75*size
}

// carveMaths is the carve-out over one page's visible runs and shapes: the runs with each region replaced by one
// synthetic run and the runs it cut into their remaining parts, the shapes without the rules a region took, and what was
// found.
func carveMaths(runs []textRun, shapes []pageShape) ([]textRun, []pageShape, mathCarve) {
	return carveMathsWith(runs, shapes, false)
}

// carveMathsWith is carveMaths that, with parse, also reads each kept region's tree (`parseRegion`, P03.S01).
func carveMathsWith(runs []textRun, shapes []pageShape, parse bool) ([]textRun, []pageShape, mathCarve) {
	var mc mathCarve
	faces := map[string]mathFace{} // looked up once per font name
	faceOf := func(r textRun) mathFace {
		f, ok := faces[r.baseFont]
		if !ok {
			f = mathFaceOf(r.baseFont)
			faces[r.baseFont] = f
		}
		return f
	}
	found := false
	for _, r := range runs {
		if eligibleForMaths(r, faceOf(r)) && (faceOf(r) != notMathFace || strings.IndexFunc(r.text, func(c rune) bool { return mathGreekInProse(r.baseFont, string(c)) }) >= 0) {
			found = true
			break
		}
	}
	if !found {
		return runs, shapes, mc
	}
	rs, reach, lines := linesBeforeGutters(runs)
	p := &mathPage{runs: runs, buckets: map[int][]int{}, gutters: guttersOf(lines), parse: parse}
	if p.gutters != nil && p.gutters.joinedAcross() {
		lines = joinRuns(rs, reach, p.gutters) // lineSegments' second pass: the page's lines as its reading makes them
	}
	p.lines = lines
	p.grids, _ = ruledGrids(shapes)
	p.atomize(faceOf)
	if len(p.atoms) == 0 {
		return runs, shapes, mc
	}
	italic := mathTextItalicOf(runs)
	for i := range p.atoms {
		a := &p.atoms[i]
		if a.face != notMathFace && (strings.TrimSpace(a.text) != "" || !a.decoded) || mathGreekInProse(p.runs[a.run].baseFont, a.text) ||
			italic != "" && p.loneLetter(i) && strings.HasPrefix(fontKey(p.runs[a.run].baseFont), italic) {
			a.seed = true
			p.join(i, p.newRegion())
			p.queue = append(p.queue, i)
		}
	}
	p.candidateRules(shapes)
	p.settle()
	regions := p.dropLoneTextSymbols(p.regions())
	// The per-page bound (D5), before the line joins: what is past it is text from here on, so no later phase works over
	// more than mathRegionCap regions (K4). A join only ever makes fewer.
	regions = p.capRegions(regions, &mc)
	for p.joinLines(regions) {
		p.settle()
		regions = p.regions()
	}
	if p.spanDisplayLines(regions) {
		regions = p.regions()
	}
	display := p.displays(regions) // once, after the spans: what it takes is never read by a span (K10)
	regions, display = p.mergeDisplays(regions, display)
	order := p.pageOrder(regions)
	mc.ruleLooks = p.spent
	if p.spentOut {
		for _, rl := range p.rules {
			if rl.region < 0 {
				mc.counts.RuleBudget++
			}
		}
	}
	// A run kept whole because its glyphs do not rebuild its text, and taken into a region: it could not be cut.
	for _, a := range p.atoms {
		if a.g < 0 && a.region >= 0 {
			mc.counts.Unsplittable++
		}
	}
	return p.rebuild(regions, order, display, shapes, &mc)
}

// pageOrder is the regions' order on the page: by baseline from the top, then from the left. It is not a column's
// reading order (two columns' formulas interleave by height); it decides only which regions the cap keeps and the order
// the counts list them in.
func (p *mathPage) pageOrder(regions []int) []int {
	order := make([]int, len(regions))
	boxes := make([][4]float64, len(regions))
	for i, r := range regions {
		order[i], boxes[i] = i, p.box(r)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := boxes[order[i]], boxes[order[j]]
		if math.Abs(a[3]-b[3]) > 2 {
			return a[3] > b[3]
		}
		return a[0] < b[0]
	})
	return order
}

// capRegions keeps the first mathRegionCap regions in page order and makes the rest text again, counted OverCap; their
// glyphs are never taken into another region, and their rules are shapes again.
func (p *mathPage) capRegions(regions []int, mc *mathCarve) []int {
	if len(regions) <= mathRegionCap {
		return regions
	}
	var kept []int
	for k, i := range p.pageOrder(regions) {
		r := regions[i]
		if k < mathRegionCap {
			kept = append(kept, r)
			continue
		}
		mc.counts.OverCap++
		for _, a := range p.memb[r] {
			p.atoms[a].overBound = true
		}
		for _, ri := range p.ruleOf[r] {
			p.rules[ri].region = -1
		}
		p.ruleOf[r] = nil
		p.release(r)
	}
	return kept
}

// settle runs the reach and the rule matching until neither joins anything more.
func (p *mathPage) settle() {
	for {
		p.grow()
		if !p.matchRules() {
			return
		}
	}
}

// atomize makes the page's atoms, tokens and bucket index from its eligible runs.
func (p *mathPage) atomize(faceOf func(textRun) mathFace) {
	for ri, r := range p.runs {
		face := faceOf(r)
		if !eligibleForMaths(r, face) {
			if opaqueProse(r, face) {
				p.wholeAtom(ri, face, "", false, tokWord).opaque = true
			}
			continue
		}
		if !glyphsRebuild(r) {
			text := strings.TrimSpace(r.text)
			p.wholeAtom(ri, face, text, r.decoded, wholeClass(text, r.decoded))
			continue
		}
		pos := r.x
		gap := false // a word boundary since the last atom
		cur := -1    // the token being built
		for gi, g := range r.glyphs {
			pos += g.kern
			x0 := pos
			pos += g.advance
			if g.wordBefore {
				gap = true
			}
			if g.decoded && strings.TrimSpace(g.text) == "" {
				gap = true
				continue
			}
			text := texGreek(r.baseFont, g.text)
			lo, hi := atomBand(r.y, r.size, face, text)
			a := mathAtom{run: ri, g: gi, x0: x0, x1: pos, y: r.y, size: r.size, lo: lo, hi: hi, text: text,
				decoded: g.decoded && g.text != "", face: face, region: -1}
			if a.x1 < a.x0 {
				a.x0, a.x1 = a.x1, a.x0
			}
			class := tokUnread
			if a.decoded {
				c, _ := utf8.DecodeRuneInString(g.text)
				class = runeClass(c)
			}
			// A decimal point or comma between two digits stays in the number.
			if class == tokPunct && cur >= 0 && !gap && p.toks[cur].class == tokDigits && (g.text == "." || g.text == ",") &&
				gi+1 < len(r.glyphs) && !r.glyphs[gi+1].wordBefore && r.glyphs[gi+1].text != "" {
				if c, _ := utf8.DecodeRuneInString(r.glyphs[gi+1].text); unicode.IsDigit(c) {
					class = tokDigits
				}
			}
			if cur < 0 || gap || p.toks[cur].class != class || class == tokSymbol || class == tokPunct || class == tokUnread {
				p.toks = append(p.toks, mathToken{class: class})
				cur = len(p.toks) - 1
			}
			gap = false
			a.tok = cur
			p.atoms = append(p.atoms, a)
			p.toks[cur].atoms = append(p.toks[cur].atoms, len(p.atoms)-1)
			p.toks[cur].text += g.text
		}
	}
	for i, a := range p.atoms {
		p.maxSize = math.Max(p.maxSize, a.size)
		for k := int(math.Floor(a.lo / mathBucket)); k <= int(math.Floor(a.hi/mathBucket)); k++ {
			p.buckets[k] = append(p.buckets[k], i)
		}
	}
}

// wholeAtom makes run ri one atom and one token of its own — a run of prose Nib cannot read, or one whose glyphs do not
// rebuild its text — and returns the atom.
func (p *mathPage) wholeAtom(ri int, face mathFace, text string, decoded bool, class tokenClass) *mathAtom {
	r := p.runs[ri]
	text = texGreek(r.baseFont, text)
	x0, x1 := r.x, r.x+r.width
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	lo, hi := atomBand(r.y, r.size, face, text)
	p.toks = append(p.toks, mathToken{atoms: []int{len(p.atoms)}, class: class, text: text})
	p.atoms = append(p.atoms, mathAtom{run: ri, g: -1, x0: x0, x1: x1, y: r.y, size: r.size, lo: lo, hi: hi, text: text,
		decoded: decoded, face: face, region: -1, tok: len(p.toks) - 1})
	return &p.atoms[len(p.atoms)-1]
}

// wholeClass is a whole run's class as a token: a number, one symbol, letters, else punctuation — which the reach never
// takes (a line of formulas or a display's span still may: `joinLines`, `spanDisplayLines`, `displays`).
func wholeClass(s string, decoded bool) tokenClass {
	if !decoded {
		return tokUnread
	}
	rs := []rune(s)
	if len(rs) == 1 {
		return runeClass(rs[0])
	}
	all := func(c tokenClass) bool {
		for _, r := range rs {
			if runeClass(r) != c {
				return false
			}
		}
		return len(rs) > 0
	}
	switch {
	case all(tokDigits):
		return tokDigits
	case all(tokWord):
		return tokWord
	}
	return tokPunct
}

// near lists the atoms whose band reaches [lo, hi] and whose extent reaches [x0, x1].
func (p *mathPage) near(lo, hi, x0, x1 float64, seen map[int]bool) []int {
	var out []int
	for k := int(math.Floor(lo / mathBucket)); k <= int(math.Floor(hi/mathBucket)); k++ {
		for _, i := range p.buckets[k] {
			a := p.atoms[i]
			if p.counting {
				p.spent++
			}
			if seen[i] || a.x1 < x0 || a.x0 > x1 || a.hi < lo || a.lo > hi {
				continue
			}
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}

func hgap(a, b mathAtom) float64 { return math.Max(a.x0, b.x0) - math.Min(a.x1, b.x1) }

func bandOverlap(alo, ahi, blo, bhi float64) float64 {
	return math.Min(ahi, bhi) - math.Max(alo, blo)
}

// textSymbols are the maths-face glyphs LaTeX also sets in running text — list bullets (\textbullet is OMS, i.e. CMSY),
// footnote and section marks, and the end-of-proof box (amsthm's \qedsymbol, $\square$ in MSAM: measured, nine lone
// boxes in 2506.05492) — so a region that holds nothing else is not a formula.
const textSymbols = "•◦∗·†‡§¶©□■∎"

// isDelimiterPiece says whether a glyph is a piece of an extensible delimiter: a top, middle, bottom or extender of a
// bracket, brace, bar or integral, which TeX stacks in a column to draw one tall delimiter. Their names map to Adobe's
// private-use pieces (U+F8E5-U+F8FE: parenlefttp is U+F8EB) or to Unicode's own (U+239B-U+23B3, U+23D0).
func isDelimiterPiece(text string) bool {
	c, n := utf8.DecodeRuneInString(text)
	return n == len(text) && n > 0 && (c >= 0xF8E5 && c <= 0xF8FE || c >= 0x239B && c <= 0x23B3 || c == 0x23D0)
}

// stackedPieces says whether two delimiter pieces are of one delimiter: in one column — across, they overlap by half the
// narrower. How far apart in height is `grow`'s window (the band and one em either side), so a step test here was
// dead under mutation and is not written. The band a piece is given (`atomBand`) is a
// glyph's, and a piece is taller than a glyph (measured: CMEX's parenrighttp and parenrightex 18 pt apart at 10 pt), so
// the band test alone left a bracket's pieces in two regions (2501.10302, a matrix's closing bracket).
func stackedPieces(a, b mathAtom) bool {
	if !isDelimiterPiece(a.text) || !isDelimiterPiece(b.text) {
		return false
	}
	across := math.Min(a.x1, b.x1) - math.Max(a.x0, b.x0)
	return across >= 0.5*math.Min(a.x1-a.x0, b.x1-b.x0) // how far apart is grow's window: the band and one em either side
}

// isScriptOf says whether s stands as a script of base b: smaller, raised or lowered, and beside or over it.
func isScriptOf(s, b mathAtom) bool {
	if s.size > mathScriptSize*b.size {
		return false
	}
	dy := math.Abs(s.y - b.y)
	if b.face == mathExtension || (b.text == "√" && b.face != mathUnicode) {
		// A hanging operator's limits sit over and under its box.
		return bandOverlap(s.lo, s.hi, b.lo-0.6*b.size, b.hi+0.6*b.size) > 0
	}
	return dy > mathScriptMinEm*b.size && dy <= mathScriptMaxEm*b.size
}

// grow runs the reach and the script rule from every queued atom until nothing more joins.
func (p *mathPage) grow() {
	for len(p.queue) > 0 {
		ai := p.queue[len(p.queue)-1]
		p.queue = p.queue[:len(p.queue)-1]
		a := p.atoms[ai]
		ra := p.regionOf(ai)
		if ra < 0 {
			continue
		}
		reach := mathReachEm * p.maxSize
		overhang := p.overhangOf(a)
		seen := map[int]bool{ai: true}
		for _, bi := range p.near(a.lo-p.maxSize, a.hi+p.maxSize, a.x0-reach, a.x1+reach+overhang*p.maxSize, seen) {
			b := p.atoms[bi] // an opaque b is never taken (take) nor in a region, so nothing here reaches it
			em := math.Max(a.size, b.size)
			gap := hgap(a, b)
			if b.x0 >= a.x1 {
				gap -= overhang * em // what follows a script capital stands past its italic correction
			}
			if gap > mathReachEm*em || p.sentencePunctBetween(a, b) {
				continue // nothing is reached across the sentence's comma
			}
			ra = p.regionOf(ai)
			if rb := p.regionOf(bi); rb >= 0 {
				if rb != ra && (bandOverlap(a.lo, a.hi, b.lo, b.hi) >= mathBandOverlap*math.Min(a.hi-a.lo, b.hi-b.lo) ||
					isScriptOf(a, b) || isScriptOf(b, a) || stackedPieces(a, b)) {
					p.union(ra, rb)
				}
				continue
			}
			tok := p.toks[b.tok]
			switch {
			case isScriptOf(b, a) && tok.class != tokPunct:
				p.take(b.tok, ra) // a script or a limit of the region
			case p.isBaseOf(b, a):
				p.take(b.tok, ra) // the base of a script the region took
			case accentOver(b, a):
				p.take(b.tok, ra) // `\hat{y}`: the accent TeX sets over the glyph, from the prose face
			case p.afterScript(a, b) && (tok.class == tokDigits || tok.class == tokSymbol):
				p.take(b.tok, ra) // `[10^{-9}]`: the bracket stands on the base's line, after the script
			case math.Abs(a.y-b.y) <= mathBaselineEm*em || (a.face == mathExtension && bandOverlap(a.lo, a.hi, b.lo, b.hi) > 0):
				switch tok.class {
				case tokPunct:
					if colonEquals(a, b) || p.innerSemicolon(b, ra) || p.betweenRegions(b, ra) {
						p.take(b.tok, ra)
					}
				case tokDigits, tokSymbol, tokUnread:
					p.take(b.tok, ra)
				case tokWord:
					if mathOperatorNames[tok.text] || p.opensFormula(b, a) {
						p.take(b.tok, ra)
					}
				}
			}
		}
	}
}

// sentencePunctBetween says whether a comma or a full stop set in a text face, held by no region, stands between glyphs
// a and b on their line with a word space after it. TeX takes a formula's own comma and full stop from the maths italic face (plain TeX's and
// LaTeX's \mathcode: `,` is "613B, `.` is "613A, both family 1), and a unicode-math formula from its maths font, so
// one set in the prose face and followed by a word space is the sentence's (a maths-face comma is a seed, so held by a
// region before the reach looks): `$\lambda_1(p)$, $\lambda_2(p)$` is two
// formulas, which the reach (mathReachEm spans a comma and a word space) had joined — directly, or by taking the first's
// closing bracket into the second (review wave A2). The reach asks it of every glyph it looks at. Set solid against
// what follows it, a prose-face comma is a `\textrm{TM,TE}` inside a formula's script (2611.35739: measured, 14 regions
// split without this conjunct). A display's span may still hold both
// (`spanDisplayLines`): that is a line judged whole, not a reach.
func (p *mathPage) sentencePunctBetween(a, b mathAtom) bool {
	l, r := a, b
	if b.x0 < a.x0 {
		l, r = b, a
	}
	if r.x0 <= l.x1 {
		return false
	}
	for _, ci := range p.near(math.Min(l.lo, r.lo), math.Max(l.hi, r.hi), l.x1, r.x0, map[int]bool{}) {
		c := p.atoms[ci] // near's window: c reaches into the gap between l and r
		if c.region >= 0 || (c.text != "," && c.text != ".") {
			continue
		}
		onLine := func(g mathAtom) bool { return math.Abs(c.y-g.y) <= mathBaselineEm*math.Max(c.size, g.size) }
		if p.toks[c.tok].class == tokPunct && (onLine(l) || onLine(r)) && separatesWords(r.x0-c.x1, math.Max(c.size, r.size)) {
			return true
		}
	}
	return false
}

// setSolid says whether two glyphs a gap apart are set solid: no word between them by the page reading's one word-gap rule
// (`separatesWords`, ADR-227's wordGapEm, K8), and overlapping by no more than that either (a kern, not a glyph drawn
// over another).
func setSolid(gap, em float64) bool { return !separatesWords(gap, em) && !separatesWords(-gap, em) }

// loneLetter says atom i is a token of ONE letter: a word of the prose italic is never a seed, only a letter standing
// alone as a formula's does (`$x$`, `$f:X\to S$`), so an emphasised word stays prose. Declared: an emphasised or
// theorem-italic "I" on such a page reads as a formula. "a" is not taken: in 2605.18304 the article stood alone in the
// italic 73 times and `$a$` 12 (/pending 1012, measured), so a formula `$a$` there is missed.
func (p *mathPage) loneLetter(i int) bool {
	t := p.toks[p.atoms[i].tok]
	c, n := utf8.DecodeRuneInString(t.text)
	return n > 0 && n == len(t.text) && t.class == tokWord && unicode.IsLetter(c) && c != 'a'
}

// mathScriptOverhangEm is how far past its advance a script capital's italic correction reaches, which TeX sets before
// whatever follows it in a formula: rsfs10's ℒ stands 0.67 em from the `=` of `\mathscr L=(L,…)` (/pending 1012:
// 2605.18304, measured; 0.39 em of it is the correction), past `mathReachEm`, so the formula parted at the letter.
const mathScriptOverhangEm = 0.4

// overhangOf is the reach atom a adds on its right: `mathScriptOverhangEm` for a capital of a script alphabet, else 0.
func (p *mathPage) overhangOf(a mathAtom) float64 {
	if v := mathVariantOf(p.runs[a.run].baseFont, a.text); v == mathml.Script || v == mathml.BoldScript {
		return mathScriptOverhangEm
	}
	return 0
}

// mathSolidNameMax is the longest word `opensFormula` takes as an operator name set solid before its argument's bracket.
const mathSolidNameMax = 4

// opensFormula says whether b's token is a letter in a text face that opens the formula a stands in: ONE letter, set
// solid against a — no space between, where a word space or TeX's thin space would be (`setSolid`: a thin space is 1/6 em, past wordGapEm) — on a's baseline
// (the caller's case: `grow` asks only there), with a a maths-face glyph or an opening bracket. `\mathbf{E}(X)`, `\mathsf{P}[A]`, `\mathrm{d}x`: the letter is set
// in the prose's bold, sans or roman face, so no seed holds it. A letter standing AFTER a formula is never taken this
// way ("$x$-axis", "$n$th"), nor one before a closing bracket ("(a) $x$"), nor a longer word — except a word of at most `mathSolidNameMax` letters set solid
// before a region's opening bracket: an operator name a paper declared (`\Ker(\D)`, /pending 1012).
func (p *mathPage) opensFormula(b, a mathAtom) bool {
	tok := p.toks[b.tok]
	if tok.class != tokWord {
		return false
	}
	em := math.Max(a.size, b.size)
	if !setSolid(a.x0-b.x1, em) {
		return false
	}
	c, _ := utf8.DecodeRuneInString(a.text)
	opening := unicode.Is(unicode.Ps, c)
	if utf8.RuneCountInString(tok.text) != 1 {
		// An operator name a paper declares (`\Ker(\D)`, `\dist(x,C)`, `\Aut(\mathcal A)`) is set in the prose face, solid
		// against the bracket its argument opens with: a word of letters set solid before a region's opening bracket
		// opens it (/pending 1012: those operators left the formula a miss and its remainder a false positive).
		// Four letters at most, as such names are (`dist`, `Spec`, `Aut`): a longer word set solid is still a word.
		n := utf8.RuneCountInString(tok.text)
		return opening && a.region >= 0 && n <= mathSolidNameMax && strings.IndexFunc(tok.text, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
	}
	if a.seed { // a seed is a maths-face glyph
		return true
	}
	return opening
}

// afterScript says whether b stands after a script a, on the line of the script's base: a smaller by a script's ratio
// and no further from b's line than a script's offset (a b on the script's own line is the baseline rule's either way:
// the lower bound survived its mutation). The reach from a script otherwise looks on the script's own line,
// where nothing after it stands. Which side b is on is not asked: a glyph on the base's line to the script's left is
// its base, which `isBaseOf` takes already (measured: the left-side conjunct survived its mutation).
func (p *mathPage) afterScript(a, b mathAtom) bool {
	dy := math.Abs(a.y - b.y)
	return a.size <= mathScriptSize*b.size && dy <= mathScriptMaxEm*b.size
}

// mathThickGapEm is the least gap TeX sets either side of a relation in a formula: \thickmuskip, 5/18 em, which
// stretches and never shrinks — less a margin for rounding.
const mathThickGapEm = 0.25

// betweenRegions says whether b is a `/` or a `:` a formula sets from the prose face (/pending 1012: mathpazo's
// `X/S` and `f:X\to S` in 2605.18304 parted at it): one side's glyph is region r's and the other's any region's, on
// b's line, a `/` set solid against both (TeX puts no space about an ordinary symbol) and a `:` a relation's thick
// space from both. A sentence's colon is set solid after its word, and `and/or` holds no region.
func (p *mathPage) betweenRegions(b mathAtom, r int) bool {
	if b.text != "/" && b.text != ":" {
		return false
	}
	near := func(gap, em float64) bool {
		if b.text == "/" {
			return setSolid(gap, em)
		}
		return gap >= mathThickGapEm*em && gap <= mathReachEm*em
	}
	// sides[0] is the left, sides[1] the right: whether a glyph of r, and whether one of any region, stands there.
	var ofR, ofAny [2]bool
	for _, ci := range p.near(b.lo, b.hi, b.x0-mathReachEm*p.maxSize, b.x1+mathReachEm*p.maxSize, map[int]bool{}) {
		c := p.atoms[ci]
		rc := p.regionOf(ci)
		em := math.Max(b.size, c.size)
		if rc < 0 || math.Abs(c.y-b.y) > mathBaselineEm*em {
			continue
		}
		side := -1
		switch {
		case c.x1 <= b.x0+0.1*em && near(b.x0-c.x1, em):
			side = 0
		case c.x0 >= b.x1-0.1*em && near(c.x0-b.x1, em):
			side = 1
		default:
			continue
		}
		ofAny[side] = true
		ofR[side] = ofR[side] || rc == r
	}
	return ofR[0] && ofAny[1] || ofR[1] && ofAny[0]
}

// colonEquals says whether b is a colon set solid against an = the formula holds: `:=` and `=:` (\coloneqq), which TeX
// sets as two glyphs, the colon in the prose face as punctuation. Any other colon is the sentence's.
func colonEquals(a, b mathAtom) bool {
	if b.text != ":" || a.text != "=" {
		return false
	}
	em := math.Max(a.size, b.size)
	gap := math.Max(a.x0-b.x1, b.x0-a.x1)
	return setSolid(gap, em)
}

// innerSemicolon says whether b is a `;` or `,` inside region r: set solid after one of r's glyphs on its line and
// followed, across no more than TeX's thin space (`mathThinGapEm`), by another. TeX sets a formula's `;` from the prose
// face (\mathcode "603B, family 0) with a thin space after it, and a `,` inside `\textrm{TE,TM}` with none; a sentence's
// punctuation is followed by a word space, which shrinks to no less than 2/9 em.
func (p *mathPage) innerSemicolon(b mathAtom, r int) bool {
	if b.text != ";" && b.text != "," {
		return false
	}
	before, after := false, false
	for _, ci := range p.near(b.lo, b.hi, b.x0-mathReachEm*p.maxSize, b.x1+mathReachEm*p.maxSize, map[int]bool{}) {
		c := p.atoms[ci]
		if p.regionOf(ci) != r {
			continue
		}
		em := math.Max(b.size, c.size)
		if math.Abs(c.y-b.y) > mathBaselineEm*em {
			continue
		}
		switch {
		case c.x1 <= b.x0+0.1*em && setSolid(b.x0-c.x1, em):
			before = true
		case c.x0 >= b.x1-0.1*em && c.x0-b.x1 <= mathThinGapEm*em:
			after = true
		}
	}
	return before && after
}

// isBaseOf says whether b's token is the base of a script region atom s has: s stands right after the token's last glyph,
// smaller and raised or lowered. A text symbol (a footnote's dagger) is not a script that makes a word a formula's.
func (p *mathPage) isBaseOf(b, s mathAtom) bool {
	tok := p.toks[b.tok]
	last := p.atoms[tok.atoms[len(tok.atoms)-1]]
	if tok.class == tokPunct || strings.Contains(textSymbols, s.text) && s.text != "" {
		return false
	}
	// A script is set against its base — after its italic correction at most, never a word space on (K7: "of ${}_2\phi_1$"
	// read the prose word as the base of a leading subscript).
	if s.x0 < last.x1-0.1*last.size || separatesWords(s.x0-last.x1, last.size) {
		return false
	}
	return s.size <= mathScriptSize*last.size && isScriptOf(s, last)
}

// candidateRules keeps the page's thin horizontal rules.
func (p *mathPage) candidateRules(shapes []pageShape) {
	var rules []mathRule
	for i, s := range shapes {
		if s.white {
			continue
		}
		w, h := s.box[2]-s.box[0], s.box[3]-s.box[1]
		switch {
		case !s.rect && s.stroked && h == 0 && s.lw <= mathRuleThick && w >= 1:
		case s.rect && s.filled && h <= mathRuleThick && w >= 1 && w >= 2*h:
		default:
			continue
		}
		rules = append(rules, mathRule{shape: i, x0: s.box[0], x1: s.box[2], y: (s.box[1] + s.box[3]) / 2, region: -1})
	}
	p.rules = rules
}

// matchRules takes every rule a region now stands at, with what stands over and under it. It says whether any was taken.
func (p *mathPage) matchRules() bool {
	took := false
	p.counting = true
	defer func() { p.counting = false }()
	for ri := range p.rules {
		rl := &p.rules[ri]
		if p.outOfBudget() {
			return took
		}
		if rl.region >= 0 {
			continue
		}
		seen := map[int]bool{}
		// A radical's bar starts at the top of a √ a region holds.
		for _, i := range p.near(rl.y-2*p.maxSize, rl.y+2*p.maxSize, rl.x0-2, rl.x0+0.5, seen) {
			a := p.atoms[i]
			r := p.regionOf(i)
			if r < 0 || !rootOf(a.text, a.x1, *rl) || rl.y < a.y-0.3*a.size || rl.y > a.y+1.3*a.size {
				continue
			}
			if p.outOfBudget() {
				return took
			}
			rl.radical, rl.region = true, r
			p.ruleOf[r] = append(p.ruleOf[r], ri)
			for _, b := range p.under(*rl) {
				p.take(p.atoms[b].tok, p.find(rl.region))
			}
			took = true
			break
		}
		if rl.region >= 0 {
			continue
		}
		above, below := p.over(*rl), p.under(*rl)
		if len(above) == 0 || len(below) == 0 || !p.barFits(*rl, above, below) {
			continue
		}
		region, prose := -1, false
		for _, i := range append(append([]int(nil), above...), below...) {
			if r := p.regionOf(i); r >= 0 {
				region = r
				continue
			}
			if p.atoms[i].opaque {
				prose = true // text Nib cannot read over a rule is not a numerator it can say
			}
			if t := p.toks[p.atoms[i].tok]; t.class == tokWord && len([]rune(t.text)) > 1 && !mathOperatorNames[t.text] {
				prose = true // a word over a rule is a table's or a form's, not a numerator
			}
		}
		if prose {
			continue
		}
		if region < 0 {
			// Or the rule stands on a region's band beside it: `\frac13` after `=`.
			for _, i := range p.near(rl.y, rl.y, rl.x0-mathReachEm*p.maxSize, rl.x1+mathReachEm*p.maxSize, map[int]bool{}) {
				a := p.atoms[i]
				if r := p.regionOf(i); r >= 0 && math.Max(a.x0, rl.x0)-math.Min(a.x1, rl.x1) <= mathReachEm*a.size {
					region = r
					break
				}
			}
		}
		if region < 0 {
			continue
		}
		if p.outOfBudget() {
			return took
		}
		rl.region = region
		p.ruleOf[region] = append(p.ruleOf[region], ri)
		for _, i := range append(above, below...) {
			p.take(p.atoms[i].tok, p.find(rl.region))
		}
		took = true
	}
	// A taken bar reaches across to a region beside it on its band: `\lim_{x\to0}\frac{\sin x}{x}` is one formula though
	// no glyph of the limit stands within reach of a glyph of the fraction.
	for ri := range p.rules {
		rl := p.rules[ri]
		if rl.region < 0 {
			continue
		}
		for _, i := range p.near(rl.y, rl.y, rl.x0-mathReachEm*p.maxSize, rl.x1+mathReachEm*p.maxSize, map[int]bool{}) {
			a := p.atoms[i]
			r := p.regionOf(i)
			if r < 0 || r == p.find(rl.region) || math.Max(a.x0, rl.x0)-math.Min(a.x1, rl.x1) > mathReachEm*a.size {
				continue
			}
			if p.outOfBudget() {
				return took
			}
			p.union(rl.region, r)
			took = true
		}
	}
	return took
}

// overBar says whether a glyph stands over a bar. It, `underBar` and `rootOf` are the bar predicates (K6): ONE set,
// asked by the rule matching (`matchRules`, `over`, `under`) and by the linear text (`formulaLinearText`), so a glyph the
// region took as a numerator, a denominator or a radicand is read as one. Over and under: the glyph's centre is across
// the bar's length, and its band's near edge stands within half its em (and a point and a half) of the bar.
func overBar(x0, x1, y, lo, size float64, bar mathRule) bool {
	cx := (x0 + x1) / 2
	return cx >= bar.x0-0.5 && cx <= bar.x1+0.5 && y > bar.y && lo-bar.y >= -1.5 && lo-bar.y <= 0.5*size+1.5
}

// underBar says whether a glyph stands under a bar: `overBar`'s test, mirrored.
func underBar(x0, x1, y, hi, size float64, bar mathRule) bool {
	cx := (x0 + x1) / 2
	return cx >= bar.x0-0.5 && cx <= bar.x1+0.5 && y < bar.y && bar.y-hi >= -1.5 && bar.y-hi <= 0.5*size+1.5
}

// rootOf says whether a glyph is the √ a radical's bar starts at: the bar begins where the sign ends.
func rootOf(text string, x1 float64, bar mathRule) bool {
	return text == "√" && math.Abs(x1-bar.x0) <= 1.5
}

// outOfBudget says whether the rule matching has looked at more glyphs than mathRuleBudget allows; once it has, it stays
// so, and nothing more is matched — not even the rule it was looking at.
func (p *mathPage) outOfBudget() bool {
	p.spentOut = p.spentOut || p.spent > mathRuleBudget
	return p.spentOut
}

// over and under are the glyphs standing just over and just under a rule, across its length: a numerator's and a
// denominator's (or a radicand's, under a radical's bar).
func (p *mathPage) over(rl mathRule) []int {
	var out []int
	for _, i := range p.near(rl.y, rl.y+2*p.maxSize, rl.x0, rl.x1, map[int]bool{}) {
		if a := p.atoms[i]; overBar(a.x0, a.x1, a.y, a.lo, a.size, rl) {
			out = append(out, i)
		}
	}
	return out
}

func (p *mathPage) under(rl mathRule) []int {
	var out []int
	for _, i := range p.near(rl.y-2*p.maxSize, rl.y, rl.x0, rl.x1, map[int]bool{}) {
		if a := p.atoms[i]; underBar(a.x0, a.x1, a.y, a.hi, a.size, rl) {
			out = append(out, i)
		}
	}
	return out
}

// barFits says whether a rule is drawn as a fraction's bar for what stands over and under it (K3). TeX sets a fraction's
// bar exactly as wide as the wider of its numerator and denominator and centres the narrower, so: each part is ONE piece
// across — no gap in it wider than the reach (`mathReachEm`), where a table's cells under a rule across the table stand
// apart by twice \tabcolsep; the bar is no wider than the wider part by more than the reach at each end (the margin:
// a part may end in a script set too far from the bar to stand over or under it, and a script is narrower than the
// reach); and neither part goes on past the bar's ends as text on its own baseline within the reach (`goesOnPast`) — an
// underline's next line does, a numerator never. An \hline or an underline is then no bar, and the lines it stands
// between stay apart.
func (p *mathPage) barFits(rl mathRule, above, below []int) bool {
	wa, ea, oka := p.onePiece(above, rl, 1)
	wb, eb, okb := p.onePiece(below, rl, -1)
	if !oka || !okb {
		return false
	}
	em := math.Max(ea, eb)
	wider := wa
	if wb[1]-wb[0] > wa[1]-wa[0] {
		wider = wb
	}
	if rl.x1-rl.x0 > wider[1]-wider[0]+2*mathReachEm*em {
		return false
	}
	return !p.goesOnPast(above, rl) && !p.goesOnPast(below, rl)
}

// onePiece is a part's extent across and its largest size, and whether no gap inside it is wider than the reach — a gap
// over which some other glyph stands on the part's side of the bar is no gap (a numerator's √, which hangs below its
// baseline and so is not over the bar itself). side is 1 for the part over the bar, -1 under it.
func (p *mathPage) onePiece(part []int, rl mathRule, side float64) ([2]float64, float64, bool) {
	sorted := append([]int(nil), part...)
	sort.Slice(sorted, func(i, j int) bool { return p.atoms[sorted[i]].x0 < p.atoms[sorted[j]].x0 })
	ext, em, one := [2]float64{math.Inf(1), math.Inf(-1)}, 0.0, true
	for _, i := range sorted {
		a := p.atoms[i]
		if ext[1] > ext[0] && a.x0-ext[1] > mathReachEm*math.Max(a.size, em) && !p.standsOver(ext[1], a.x0, rl, side) {
			one = false
		}
		ext[0], ext[1], em = math.Min(ext[0], a.x0), math.Max(ext[1], a.x1), math.Max(em, a.size)
	}
	return ext, em, one
}

// standsOver says whether a glyph on the bar's side (its baseline past the bar, within two of the page's ems) reaches
// into the gap from x0 to x1.
func (p *mathPage) standsOver(x0, x1 float64, rl mathRule, side float64) bool {
	lo, hi := rl.y, rl.y+2*p.maxSize
	if side < 0 {
		lo, hi = rl.y-2*p.maxSize, rl.y
	}
	for _, i := range p.near(lo, hi, x0, x1, map[int]bool{}) {
		if b := p.atoms[i]; (b.y-rl.y)*side > 0 && math.Abs(b.y-rl.y) <= 2*p.maxSize && b.x1 > x0 && b.x0 < x1 {
			return true
		}
	}
	return false
}

// goesOnPast says whether text that no region holds stands on one of the part's glyphs' baselines (within mathBaselineEm
// of that glyph's own size) beyond the bar's ends, within the reach of the part: the line an underline's next line goes
// on with. A region's glyph there is the formula's own — a limit set under `lim` beside a fraction's denominator, the
// next fraction's denominator — and does not count.
func (p *mathPage) goesOnPast(part []int, rl mathRule) bool {
	in := map[int]bool{}
	for _, i := range part {
		in[i] = true
	}
	for _, i := range part {
		a := p.atoms[i]
		reach := mathReachEm * a.size
		for _, j := range p.near(a.lo, a.hi, rl.x0-reach, rl.x1+reach, map[int]bool{}) {
			b := p.atoms[j]
			if in[j] || p.regionOf(j) >= 0 || math.Abs(b.y-a.y) > mathBaselineEm*a.size {
				continue
			}
			if cx := (b.x0 + b.x1) / 2; cx < rl.x0-0.5 || cx > rl.x1+0.5 {
				return true
			}
		}
	}
	return false
}

// joinLines makes one formula of a line that holds nothing but formulas: from a region, the glyphs on its band that are
// within mathLineGapEm of it, and of each other, are its line — an align's rows set apart at their `&`, a matrix's cells
// and columns, the parts a \qquad parts, the `=` an alignment point left out of reach. If that line holds no prose — no
// word of two letters or more that is not an operator name, and no text Nib cannot read — every region on it is one,
// and the glyphs between are taken. A line with any prose word is left as it is, so this never reaches into a paragraph.
// An equation number within reach is taken with the line, as `displays` would take it. It says whether it joined anything.
func (p *mathPage) joinLines(regions []int) bool {
	joined := false
	for _, r0 := range regions {
		r := p.find(r0)
		line := p.lineAround(p.box(r))
		other, prose := false, false
		for _, i := range line {
			a := p.atoms[i]
			rr := p.regionOf(i)
			t := p.toks[a.tok]
			switch {
			case a.opaque:
				prose = true
			case rr >= 0 && rr != r:
				other = true
			case rr < 0 && t.class == tokWord && utf8.RuneCountInString(t.text) > 1 && !mathOperatorNames[t.text]:
				prose = true
			}
		}
		if prose {
			continue
		}
		var take []int
		for _, i := range line {
			if p.regionOf(i) < 0 && p.takeable(i) {
				take = append(take, i)
			}
		}
		if !other && len(take) == 0 {
			continue
		}
		for _, i := range line {
			if rr := p.regionOf(i); rr >= 0 && rr != p.find(r) {
				r = p.union(r, rr)
				joined = true
			}
		}
		for _, i := range take {
			if p.atoms[i].region < 0 {
				p.take(p.atoms[i].tok, p.find(r))
				joined = true
			}
		}
	}
	return joined
}

// lineAround is the line a region's box b stands on: the glyphs on its band (lying mostly inside it) and in its ruled cell
// (`cellOf`), grown from b's own extent across gaps of at most mathLineGapEm, left to right, and never across a gutter the
// page's runs show (`pageGutters.across`). joinLines and spanDisplayLines read the same line.
func (p *mathPage) lineAround(b [4]float64) []int {
	var on []int
	cell := p.cellOf((b[0]+b[2])/2, (b[1]+b[3])/2)
	for _, i := range p.near(b[1], b[3], math.Inf(-1), math.Inf(1), map[int]bool{}) {
		a := p.atoms[i]
		if bandOverlap(a.lo, a.hi, b[1], b[3]) >= 0.5*(a.hi-a.lo) && p.atomCell(a) == cell {
			on = append(on, i)
		}
	}
	sort.Slice(on, func(i, j int) bool { return p.atoms[on[i]].x0 < p.atoms[on[j]].x0 })
	x0, x1 := b[0], b[2]
	inLine := map[int]bool{}
	for changed := true; changed; {
		changed = false
		for _, i := range on {
			a := p.atoms[i]
			if inLine[i] {
				continue
			}
			if a.x1 < x0-mathLineGapEm*a.size || a.x0 > x1+mathLineGapEm*a.size {
				continue
			}
			// Never across a column's or a cell's gutter (K1): a left column's line that opens with a formula and the
			// right column's line beside it that ends with one were read as one display holding both columns' prose.
			if (a.x0 > x1 && p.gutters.across(x1, a.x0, a.y, a.size)) || (a.x1 < x0 && p.gutters.across(a.x1, x0, a.y, a.size)) {
				continue
			}
			inLine[i] = true
			x0, x1 = math.Min(x0, a.x0), math.Max(x1, a.x1)
			changed = true
		}
	}
	var line []int
	for _, i := range on {
		if inLine[i] {
			line = append(line, i)
		}
	}
	return line
}

// cellOf is the ruled cell holding the point (x, y) — a grid's index and the cell's row and column, as one number — or -1
// outside every grid. A point belongs to the cell the table reading puts it in: the first grid whose frame holds it, by
// `cellAt` (ADR-121's one door; `groupRunsAndTables` decides a run by its box's centre the same way). TeX draws a
// table's rules between its cells and a formula is set inside one cell, so nothing on either side of a cell's rule is
// one formula: the cells of a column of formulas stacked between \hline rules, or a row of them parted by `|` rules,
// were read as one display (2506.05492 p9, review wave A2). A rule inside a formula (an augmented matrix's `|`) is not
// a grid: it rules no cells.
func (p *mathPage) cellOf(x, y float64) int {
	for gi, g := range p.grids {
		if row, col, ok := g.cellAt(x, y); ok {
			return (gi*mathCellsPerGrid+row)*mathCellsPerGrid + col
		}
	}
	return -1
}

// mathCellsPerGrid spaces cellOf's numbering: no grid ruleable on a page has more rows or columns.
const mathCellsPerGrid = 1 << 12

// atomCell is the ruled cell holding a glyph's centre.
func (p *mathPage) atomCell(a mathAtom) int { return p.cellOf((a.x0+a.x1)/2, (a.lo+a.hi)/2) }

// spanDisplayLines is build pin A7 (amending A2's "prose stops the reach" for a display line only), as build pin A8 judges
// a display line: on any region's line, the span from the line's first to its last formula glyph (one a region holds:
// the maths-face glyphs, and the prose-face `=` or digit a region reached) is asked the display test `displays` asks
// of one region — beside it on the band nothing within joinGapEm but closing punctuation within mathReachEm — and
// where the span passes, every glyph in it is the formula's: `\text` words ("for all", "and", "if"), the regions they
// parted, and what stands between. A8 asks the span, not each region, because a word set between `\quad`s (1 em and a
// space) stands within joinGapEm of the formulas either side, so neither reads as a display alone: measured at T03c, 27
// of 37 corpus misses were such lines, and A7 gated on a region that is itself a display never reached them. Words
// outside the span keep A2's rule, and so does a formula on a line with prose beside its span. Never across text Nib
// cannot read. It says whether it joined anything; the caller decides displays again.
func (p *mathPage) spanDisplayLines(regions []int) bool {
	joined := false
	for _, r0 := range regions {
		r := p.find(r0)
		line := p.lineAround(p.box(r))
		// The span's ends are the first and last glyph a region holds: every maths-face glyph is a region's (a seed),
		// and a formula's `=`, digits and operator names are set in the prose face, so its ends may be too.
		x0, x1 := math.Inf(1), math.Inf(-1)
		for _, i := range line {
			if a := p.atoms[i]; p.regionOf(i) >= 0 {
				x0, x1 = math.Min(x0, a.x0), math.Max(x1, a.x1)
			}
		}
		inSpan := func(a mathAtom) bool { c := (a.x0 + a.x1) / 2; return c >= x0 && c <= x1 }
		var span []int
		em, opaque := 0.0, false
		for _, i := range line {
			a := p.atoms[i]
			if !inSpan(a) {
				continue
			}
			span = append(span, i)
			em = math.Max(em, a.size)
			opaque = opaque || a.opaque
		}
		if opaque || !(p.setApartByQuads(span) || p.insetFromItsText(span, x0, x1, em)) || !p.besideIsClosing(line, inSpan, x0, x1, em) {
			continue
		}
		for _, i := range span {
			if rr := p.regionOf(i); rr < 0 {
				p.take(p.atoms[i].tok, p.find(r))
				joined = true
			} else if p.find(rr) != p.find(r) {
				r = p.union(r, rr)
				joined = true
			}
		}
	}
	p.queue = p.queue[:0] // the span is the formula: nothing reaches out of it
	return joined
}

// setApartByQuads says whether every run of glyphs inside a span that no region holds stands at least mathQuadEm from
// what the regions hold on either side of it (K2): `\quad for \quad` is a display's text, `f is continuous on g.` is a
// sentence holding two formulas, and the difference is the gap a word stands at — a word space either side of a prose
// word, a \quad either side of a display's. The span is in x order (lineAround sorts the line).
func (p *mathPage) setApartByQuads(span []int) bool {
	held := math.Inf(-1) // the right edge of what the regions hold so far
	var loose []int      // the glyphs since it that no region holds
	apart := func(next float64) bool {
		if len(loose) == 0 {
			return true
		}
		first, last := p.atoms[loose[0]], p.atoms[loose[len(loose)-1]]
		em := 0.0
		for _, i := range loose {
			em = math.Max(em, p.atoms[i].size)
		}
		return first.x0-held >= mathQuadEm*em && next-last.x1 >= mathQuadEm*em
	}
	for _, i := range span {
		a := p.atoms[i]
		if p.regionOf(i) < 0 {
			loose = append(loose, i)
			continue
		}
		if !apart(a.x0) {
			return false
		}
		loose = loose[:0]
		held = math.Max(held, a.x1)
	}
	return apart(math.Inf(1))
}

// insetFromItsText says whether a span stands inset on both sides from the lines of text above and below it in its
// column — as TeX sets a display, centred (or at \mathindent under fleqn) between the paragraph's margins, and never a
// line of a paragraph, which runs from one margin or to the other. The text is the page's lines of two words or more
// (`gutterWords`) that overlap the span across and whose baselines stand within mathTextNearEm of its band and outside
// it; inset is more than an em past the furthest of them on each side. Where it holds, a word between the span's
// formulas is a display's however it is spaced (`\text{ or }`); where it does not, only one set apart by \quad is (K2).
func (p *mathPage) insetFromItsText(span []int, x0, x1, em float64) bool {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, i := range span {
		lo, hi = math.Min(lo, p.atoms[i].lo), math.Max(hi, p.atoms[i].hi)
	}
	left, right := math.Inf(1), math.Inf(-1)
	for _, l := range p.lines {
		if l.x1 < x0 || l.x0 > x1 || (l.y >= lo && l.y <= hi) || l.y < lo-mathTextNearEm*em || l.y > hi+mathTextNearEm*em ||
			len(strings.Fields(l.text)) < gutterWords {
			continue
		}
		left, right = math.Min(left, l.x0), math.Max(right, l.x1)
	}
	return left < x0-em && right > x1+em
}

// besideIsClosing says whether everything on the line outside a span [x0, x1] that stands within joinGapEm of it is
// closing punctuation within mathReachEm, or an equation number — what `displays` lets stand beside a
// display. Under A7 alone the number was unreachable here (`displays` had given it to the display, inside the span);
// under A8 the span is asked where no region is a display, so the number beside a `\quad` line is still loose, and
// refusing it cost one display and one false positive on the corpus (measured T03d: 876 → 877 whole, 18 → 17 FP).
func (p *mathPage) besideIsClosing(line []int, inSpan func(mathAtom) bool, x0, x1, em float64) bool {
	var clusters [][]int
	for _, i := range line {
		a := p.atoms[i]
		if inSpan(a) {
			continue
		}
		if n := len(clusters); n > 0 {
			last := p.atoms[clusters[n-1][len(clusters[n-1])-1]]
			if !(last.x1 <= x0 && a.x0 >= x1) && a.x0-last.x1 <= joinGapEm*math.Max(last.size, a.size) {
				clusters[n-1] = append(clusters[n-1], i)
				continue
			}
		}
		clusters = append(clusters, []int{i})
	}
	for _, c := range clusters {
		first, last := p.atoms[c[0]], p.atoms[c[len(c)-1]]
		if math.Max(first.x0-x1, x0-last.x1) > joinGapEm*em {
			continue
		}
		// The display's equation number: `displays` takes it once the line is one. Nothing outside the span is a region's
		// (the span runs from the first to the last glyph a region holds), so no `untaken` test is asked here.
		if equationTag.MatchString(p.clusterText(c)) {
			continue
		}
		for _, i := range c {
			a := p.atoms[i]
			if p.toks[a.tok].class != tokPunct || a.x0 < x1 || a.x0-x1 > mathReachEm*em {
				return false
			}
		}
	}
	return true
}

// regions lists the page's regions, each once.
func (p *mathPage) regions() []int {
	seen := map[int]bool{}
	var out []int
	for i := range p.atoms {
		if r := p.regionOf(i); r >= 0 && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// members are a region's atoms in the order the page draws them, from the index (K4).
func (p *mathPage) members(r int) []int {
	m := p.memb[p.find(r)]
	sort.Ints(m)
	return m
}

// dropLoneTextSymbols releases a region that is not a formula: one text symbol (a list's bullet, a footnote's dagger) and
// nothing else, one glyph that reads as nothing (`unreadGlyphAlone`), or delimiters and nothing else (`onlyDelimiters`).
// A region holding a rule is a formula either way.
func (p *mathPage) dropLoneTextSymbols(regions []int) []int {
	var out []int
	for _, r := range regions {
		m := p.members(r)
		lone := len(m) == 1 && p.atoms[m[0]].text != "" && strings.Contains(textSymbols, p.atoms[m[0]].text)
		if (lone || p.unreadGlyphAlone(m) || p.onlyDelimiters(m)) && !p.hasRule(r) {
			p.release(r)
			continue
		}
		out = append(out, r)
	}
	return out
}

// unreadGlyphAlone says whether a region is exactly one glyph and that glyph reads as nothing. Nothing says it is a
// formula but its face, and the words "formula, not readable as text" in place of an unread glyph claim more than was
// read: beamer's itemize bullet is MSAM7's `trianglerightsld`, which no name list Nib carries reads (T03e: go-lecture.pdf
// exported 99 of them as those words). Released, it is an unread glyph again, counted where it was before the carve-out.
// Two or more such glyphs together stay a region (`mathUnreadable`): a formula Nib cannot read is still a formula.
func (p *mathPage) unreadGlyphAlone(m []int) bool {
	if len(m) != 1 {
		return false
	}
	a := p.atoms[m[0]]
	if a.g < 0 && len(p.runs[a.run].glyphs) != 1 {
		return false
	}
	return !a.decoded // as formulaLinearText reads it: an atom's text counts only when decoded (atomize sets it so)
}

// onlyDelimiters says whether every glyph of a region is a delimiter — a bracket, brace, bar or backslash, or a piece
// of a tall one — so that it holds no letter, digit, operator, relation or script: nothing a formula says. A code
// listing set with LaTeX's listings package puts `{`, `}` and `\` in CMSY (OT1 has no brace), one region each, so a
// lecture's listings read as hundreds of formulas (go-lecture.pdf: 139 of its 338 regions). `$\{\}$` alone is lost
// with them; the scored corpus holds none (T03e: a search of the sources found one bare `$($`, in one not scored). A
// glyph that reads as nothing is not a delimiter, so a region of them stays one (`mathUnreadable`).
func (p *mathPage) onlyDelimiters(m []int) bool {
	for _, i := range m {
		t := p.atoms[i].text
		if t == "" {
			return false
		}
		if isDelimiterPiece(t) {
			continue
		}
		for _, c := range t {
			if !unicode.In(c, unicode.Ps, unicode.Pe) && !strings.ContainsRune(`|‖\`, c) {
				return false
			}
		}
	}
	return true
}

func (p *mathPage) hasRule(r int) bool { return len(p.ruleOf[p.find(r)]) > 0 }

// box is a region's box in user space: its glyphs' bands and its rules.
func (p *mathPage) box(r int) [4]float64 {
	b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	r = p.find(r)
	for _, i := range p.memb[r] {
		a := p.atoms[i]
		b = [4]float64{math.Min(b[0], a.x0), math.Min(b[1], a.lo), math.Max(b[2], a.x1), math.Max(b[3], a.hi)}
	}
	for _, ri := range p.ruleOf[r] {
		rl := p.rules[ri]
		b = [4]float64{math.Min(b[0], rl.x0), math.Min(b[1], rl.y), math.Max(b[2], rl.x1), math.Max(b[3], rl.y)}
	}
	return b
}

// equationTag is an equation number as TeX sets one beside a display: "(1)", "(2.3)", "(A.1)", "(∗)".
var equationTag = regexp.MustCompile(`^\(\S{1,12}\)$`)

// bandClusters are the glyphs on region r's band that it does not hold — prose, and any other region's — grouped left to
// right by gaps no wider than a line's join.
func (p *mathPage) bandClusters(r int, b [4]float64) [][]int {
	var on []int
	for _, i := range p.near(b[1], b[3], math.Inf(-1), math.Inf(1), map[int]bool{}) {
		a := p.atoms[i]
		if p.regionOf(i) == r {
			continue
		}
		// On the band: the glyph's own band lies mostly inside the region's.
		if bandOverlap(a.lo, a.hi, b[1], b[3]) >= 0.5*(a.hi-a.lo) {
			on = append(on, i)
		}
	}
	sort.Slice(on, func(i, j int) bool { return p.atoms[on[i]].x0 < p.atoms[on[j]].x0 })
	var out [][]int
	for _, i := range on {
		if n := len(out); n > 0 {
			last := p.atoms[out[n-1][len(out[n-1])-1]]
			if p.atoms[i].x0-last.x1 <= joinGapEm*math.Max(last.size, p.atoms[i].size) {
				out[n-1] = append(out[n-1], i)
				continue
			}
		}
		out = append(out, []int{i})
	}
	return out
}

func (p *mathPage) untaken(c []int) bool {
	for _, i := range c {
		if p.atoms[i].region >= 0 {
			return false
		}
	}
	return true
}

func (p *mathPage) clusterText(c []int) string {
	var b strings.Builder
	for _, i := range c {
		b.WriteString(p.atoms[i].text)
	}
	return b.String()
}

// displays decides each region inline or display, taking a display's equation number and its closing punctuation.
func (p *mathPage) displays(regions []int) map[int]bool {
	out := map[int]bool{}
	for _, r := range regions {
		b := p.box(r)
		em := 0.0
		for _, i := range p.members(r) {
			em = math.Max(em, p.atoms[i].size)
		}
		var beside, tags [][]int
		for _, c := range p.bandClusters(r, b) {
			first, last := p.atoms[c[0]], p.atoms[c[len(c)-1]]
			gap := math.Max(first.x0-b[2], b[0]-last.x1)
			switch {
			case equationTag.MatchString(p.clusterText(c)) && p.untaken(c):
				tags = append(tags, c)
			case gap <= joinGapEm*em:
				beside = append(beside, c)
			}
		}
		// Closing punctuation set in the text face right after a display is the display's.
		punct := true
		for _, c := range beside {
			for _, i := range c {
				a := p.atoms[i]
				if a.region >= 0 || p.toks[a.tok].class != tokPunct || a.x0 < b[2] || a.x0-b[2] > mathReachEm*em {
					punct = false
				}
			}
		}
		if !punct {
			continue
		}
		out[r] = true
		for _, c := range append(beside, tags...) {
			for _, i := range c {
				p.take(p.atoms[i].tok, r)
			}
		}
		p.queue = p.queue[:0]
	}
	return out
}

// mergeDisplays joins display regions stacked with no prose between them, in one ruled cell, into one display.
func (p *mathPage) mergeDisplays(regions []int, display map[int]bool) ([]int, map[int]bool) {
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(regions) && !changed; i++ {
			for j := 0; j < len(regions) && !changed; j++ {
				a, b := regions[i], regions[j]
				if i == j || !display[a] || !display[b] {
					continue
				}
				ba, bb := p.box(a), p.box(b)
				if ba[1] < bb[1] || ba[0] > bb[2] || bb[0] > ba[2] { // a above b, and overlapping across
					continue
				}
				if p.cellOf((ba[0]+ba[2])/2, (ba[1]+ba[3])/2) != p.cellOf((bb[0]+bb[2])/2, (bb[1]+bb[3])/2) {
					continue // a table's cells, one over the other: two formulas, however close
				}
				em := 0.0
				for _, k := range append(p.members(a), p.members(b)...) {
					em = math.Max(em, p.atoms[k].size)
				}
				if ba[1]-bb[3] > 1.5*em {
					continue
				}
				between := false
				for _, k := range p.near(bb[3], ba[1], math.Min(ba[0], bb[0]), math.Max(ba[2], bb[2]), map[int]bool{}) {
					if at := p.atoms[k]; at.region < 0 && at.y < ba[1] && at.y > bb[3] {
						between = true
					}
				}
				if between {
					continue
				}
				m := p.union(a, b)
				var rest []int
				for _, r := range regions {
					if r != a && r != b {
						rest = append(rest, r)
					}
				}
				regions = append(rest, m)
				delete(display, a)
				delete(display, b)
				display[m] = true
				changed = true
			}
		}
	}
	return regions, display
}

// mathMain is the region's main glyph: the leftmost of its largest size that is not a hanging operator or a radical. Its
// baseline and size are the synthetic run's.
func (p *mathPage) mathMain(m []int) mathAtom {
	big := 0.0
	for _, i := range m {
		big = math.Max(big, p.atoms[i].size)
	}
	best := -1
	for _, i := range m {
		a := p.atoms[i]
		if a.size < 0.9*big || a.face == mathExtension || a.text == "√" {
			continue
		}
		if best < 0 || a.x0 < p.atoms[best].x0 {
			best = i
		}
	}
	if best < 0 {
		best = m[0]
		for _, i := range m {
			if p.atoms[i].x0 < p.atoms[best].x0 {
				best = i
			}
		}
	}
	return p.atoms[best]
}

// rebuild writes the page's runs again: each kept region as one synthetic run where its main glyph's run stood, each run
// it cut as the parts left between its regions, every other run as it was.
func (p *mathPage) rebuild(regions, order []int, display map[int]bool, shapes []pageShape, mc *mathCarve) ([]textRun, []pageShape, mathCarve) {
	synth := map[int][]textRun{}
	for _, oi := range order {
		r := regions[oi]
		m := p.members(r)
		if len(m) == 0 {
			continue
		}
		var bars []mathRule
		for _, ri := range p.ruleOf[p.find(r)] {
			bars = append(bars, p.rules[ri])
		}
		main := p.mathMain(m)
		text, readable := formulaLinearText(p.atoms, m, bars, main.y, main.size)
		if !readable {
			text = mathUnreadable
			mc.counts.Unreadable++
		}
		var glyphs strings.Builder
		for _, i := range m {
			glyphs.WriteString(p.atoms[i].text)
			mc.unread += p.unreadIn(p.atoms[i])
		}
		b := p.box(r)
		f := carvedFormula{box: b, display: display[r], glyphs: glyphs.String(), text: text}
		if f.display {
			mc.counts.Display++
		} else {
			mc.counts.Inline++
		}
		mc.formulas = append(mc.formulas, f)
		sr := p.runs[main.run]
		sr.text, sr.x, sr.width, sr.y, sr.size = text, b[0], b[2]-b[0], main.y, main.size
		sr.glyphs, sr.kernAfter, sr.lead, sr.decoded, sr.bold, sr.italic = nil, 0, 0, true, false, false
		sr.codes = len(m)
		sr.math, sr.display, sr.mathBox, sr.mathGap = len(mc.formulas), f.display, b, p.widestGap(m, bars)
		if p.parse {
			sr.mathTree, sr.mathParse, sr.mathParseTime = parseRegion(p.runs, p.atoms, m, bars, f.display)
			sr.mathParseGlyphs = len(m)
		}
		synth[main.run] = append(synth[main.run], sr)
	}
	// Which glyphs of each run a region took.
	taken := map[int]map[int]bool{}
	wholeTaken := map[int]bool{}
	for _, a := range p.atoms {
		if a.region < 0 {
			continue
		}
		if a.g < 0 {
			wholeTaken[a.run] = true
			continue
		}
		if taken[a.run] == nil {
			taken[a.run] = map[int]bool{}
		}
		taken[a.run][a.g] = true
	}
	var out []textRun
	for ri, r := range p.runs {
		switch {
		case wholeTaken[ri]:
		case taken[ri] != nil:
			out = append(out, runParts(r, taken[ri], nil)...)
		default:
			out = append(out, r)
		}
		out = append(out, synth[ri]...)
	}
	var keptShapes []pageShape
	used := map[int]bool{}
	for _, rl := range p.rules {
		if rl.region >= 0 {
			used[rl.shape] = true
		}
	}
	for i, s := range shapes {
		if !used[i] {
			keptShapes = append(keptShapes, s)
		} else if s.path >= 0 {
			if mc.consumedPaths == nil {
				mc.consumedPaths = map[int]bool{}
			}
			mc.consumedPaths[s.path] = true
		}
	}
	return out, keptShapes, *mc
}

// unreadIn is how many of the glyphs an atom stands for the page counts as unread (`visibleRuns`' UnreadGlyphs: a glyph
// with no text in a run that is not decoded): its own glyph, or every such glyph of a run kept whole (K11). A region
// consumes them, so the page no longer counts them (G2).
func (p *mathPage) unreadIn(a mathAtom) int {
	r := p.runs[a.run]
	if r.decoded {
		return 0
	}
	if a.g >= 0 {
		if !r.glyphs[a.g].decoded {
			return 1
		}
		return 0
	}
	n := 0
	for _, g := range r.glyphs {
		if !g.decoded {
			n++
		}
	}
	return n
}

// widestGap is the widest stretch across a region that no glyph and no bar of it stands over.
func (p *mathPage) widestGap(members []int, bars []mathRule) float64 {
	type span struct{ x0, x1 float64 }
	var ss []span
	for _, i := range members {
		if a := p.atoms[i]; strings.TrimSpace(a.text) != "" || !a.decoded {
			ss = append(ss, span{a.x0, a.x1})
		}
	}
	for _, b := range bars {
		ss = append(ss, span{b.x0, b.x1})
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i].x0 < ss[j].x0 })
	widest := 0.0
	for i, end := 0, math.Inf(-1); i < len(ss); i++ {
		if i > 0 {
			widest = math.Max(widest, ss[i].x0-end)
		}
		end = math.Max(end, ss[i].x1)
	}
	return widest
}

// runParts cuts r at the glyphs a region took, and ahead of those `before` names, into the parts left between them: each part's text rebuilt from its glyphs
// (a space where a gap inside it parts two words), its x and width from their kerns and advances. A gap at a cut is
// between the parts, where the grouping reads it again (`separatesWords`).
func runParts(r textRun, taken, before map[int]bool) []textRun {
	var out []textRun
	pos := r.x
	start := -1
	var x0 float64
	emit := func(end int, x1 float64) {
		if start < 0 {
			return
		}
		part := r
		gs := append([]runGlyph(nil), r.glyphs[start:end]...)
		var b strings.Builder
		decoded := true
		for k, g := range gs {
			if g.wordBefore && k > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(g.text)
			decoded = decoded && g.decoded
		}
		gs[0].kern, gs[0].wordBefore = 0, false
		part.glyphs, part.text, part.x, part.width, part.codes, part.decoded = gs, b.String(), x0, x1-x0, len(gs), decoded
		if start > 0 {
			part.lead = 0
		}
		if end < len(r.glyphs) {
			part.kernAfter = 0
		} else {
			part.width += r.kernAfter
		}
		out = append(out, part)
		start = -1
	}
	for gi, g := range r.glyphs {
		pos += g.kern
		gx := pos
		pos += g.advance
		if taken[gi] {
			emit(gi, gx-g.kern)
			continue
		}
		if before[gi] {
			emit(gi, gx-g.kern)
		}
		if start < 0 {
			start, x0 = gi, gx
		}
	}
	emit(len(r.glyphs), pos)
	return out
}

// ---- the linear text (T04: ONE function; P04 replaces its body with the tree's linear text and adds no second) ----

// mathPiece is one thing on a level of a formula: a glyph, or a fraction or radical already read.
type mathPiece struct {
	x0, x1, y, size, lo, hi float64
	text                    string
	composite, hanging      bool
}

// formulaLinearText is a region's linear text, read from its geometry: `^` and `_` for raised and lowered marks (a
// script's content parenthesised past one character, a bare prime), `(a)/(b)` for a fraction, `√(…)` for a radical, and
// a space where `separatesWords` reads one. It says whether any glyph read as text.
func formulaLinearText(atoms []mathAtom, members []int, bars []mathRule, base, size float64) (string, bool) {
	readable := false
	var pieces []mathPiece
	for _, i := range members {
		a := atoms[i]
		if a.decoded && strings.TrimSpace(a.text) != "" {
			readable = true
		}
		pieces = append(pieces, mathPiece{x0: a.x0, x1: a.x1, y: a.y, size: a.size, lo: a.lo, hi: a.hi, text: a.text,
			hanging: a.face == mathExtension || (a.text == "√" && a.face != mathUnicode)})
	}
	if !readable {
		return "", false
	}
	// Bars narrowest first: an inner fraction or radical is one piece before the one around it is read.
	sort.SliceStable(bars, func(i, j int) bool { return bars[i].x1-bars[i].x0 < bars[j].x1-bars[j].x0 })
	for _, bar := range bars {
		var inside, rest []mathPiece
		var root *mathPiece
		if bar.radical {
			for k := range pieces {
				pc := pieces[k]
				switch {
				case rootOf(pc.text, pc.x1, bar) && root == nil:
					root = &pieces[k]
				case underBar(pc.x0, pc.x1, pc.y, pc.hi, pc.size, bar):
					inside = append(inside, pc)
				default:
					rest = append(rest, pc)
				}
			}
			if root == nil || len(inside) == 0 {
				continue
			}
			var kept []mathPiece
			for _, pc := range rest {
				if !rootOf(pc.text, pc.x1, bar) {
					kept = append(kept, pc)
				}
			}
			ib, is := levelBase(inside)
			lo := bar.y
			for _, pc := range inside {
				lo = math.Min(lo, pc.lo)
			}
			pieces = append(kept, mathPiece{x0: root.x0, x1: bar.x1, y: ib, size: is, lo: lo, hi: bar.y, composite: true,
				text: "√(" + levelText(inside, ib, is) + ")"})
			continue
		}
		var num, den []mathPiece
		for _, pc := range pieces {
			switch {
			case overBar(pc.x0, pc.x1, pc.y, pc.lo, pc.size, bar):
				num = append(num, pc)
			case underBar(pc.x0, pc.x1, pc.y, pc.hi, pc.size, bar):
				den = append(den, pc)
			default:
				rest = append(rest, pc)
			}
		}
		if len(num) == 0 || len(den) == 0 {
			continue
		}
		nb, ns := levelBase(num)
		db, ds := levelBase(den)
		lo, hi := bar.y, bar.y
		for _, pc := range append(append([]mathPiece(nil), num...), den...) {
			lo, hi = math.Min(lo, pc.lo), math.Max(hi, pc.hi)
		}
		pieces = append(rest, mathPiece{x0: bar.x0, x1: bar.x1, y: bar.y - 0.25*math.Max(ns, ds), size: math.Max(ns, ds), lo: lo,
			hi: hi, composite: true, text: "(" + levelText(num, nb, ns) + ")/(" + levelText(den, db, ds) + ")"})
	}
	return levelText(pieces, base, size), true
}

// levelBase is a level's baseline and size: its leftmost piece of the largest size that does not hang.
func levelBase(ps []mathPiece) (float64, float64) {
	big := 0.0
	for _, pc := range ps {
		big = math.Max(big, pc.size)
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

// levelText reads one level of a formula: its pieces on the baseline left to right, each with the scripts it carries.
func levelText(ps []mathPiece, base, size float64) string {
	type item struct {
		p        mathPiece
		sub, sup []mathPiece
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].x0 < ps[j].x0 })
	var items []item
	var scripts []mathPiece
	for _, pc := range ps {
		if !pc.composite && !pc.hanging && pc.size <= mathScriptSize*size && math.Abs(pc.y-base) > mathScriptMinEm*size {
			scripts = append(scripts, pc)
			continue
		}
		items = append(items, item{p: pc})
	}
	var lead []mathPiece // scripts with no base before them
	for _, pc := range scripts {
		// The base is a hanging operator the script stands over (a display's limits), else the last piece before it.
		at := -1
		for k := range items {
			if items[k].p.hanging && items[k].p.x0 <= pc.x1 && pc.x0 <= items[k].p.x1 {
				at = k
			}
		}
		if at < 0 {
			for k := range items {
				if items[k].p.x0 <= pc.x0 {
					at = k
				}
			}
		}
		if at < 0 {
			lead = append(lead, pc)
			continue
		}
		if pc.y > base {
			items[at].sup = append(items[at].sup, pc)
		} else {
			items[at].sub = append(items[at].sub, pc)
		}
	}
	scriptText := func(s []mathPiece) string {
		b, z := levelBase(s)
		return levelText(s, b, z)
	}
	wrap := func(s string) string {
		if utf8.RuneCountInString(s) <= 1 {
			return s
		}
		return "(" + s + ")"
	}
	var out strings.Builder
	end, endSize := math.Inf(-1), 0.0
	write := func(text string, x0, x1, sz float64) {
		if out.Len() > 0 && separatesWords(x0-end, math.Max(endSize, sz)) {
			out.WriteByte(' ')
		}
		out.WriteString(text)
		end, endSize = math.Max(end, x1), sz
	}
	if len(lead) > 0 {
		// Leading scripts (`{}_n C_k`, `{}^{14}C`) are read by their side of the baseline as any other script is (K7).
		var sub, sup []mathPiece
		x1 := lead[0].x1
		for _, pc := range lead {
			x1 = math.Max(x1, pc.x1)
			if pc.y > base {
				sup = append(sup, pc)
			} else {
				sub = append(sub, pc)
			}
		}
		text := ""
		if len(sub) > 0 {
			text += "_" + wrap(scriptText(sub))
		}
		if len(sup) > 0 {
			text += "^" + wrap(scriptText(sup))
		}
		write(text, lead[0].x0, x1, lead[0].size)
	}
	for _, it := range items {
		text, x1 := it.p.text, it.p.x1
		if len(it.sub) > 0 {
			text += "_" + wrap(scriptText(it.sub))
			for _, pc := range it.sub {
				x1 = math.Max(x1, pc.x1)
			}
		}
		if len(it.sup) > 0 {
			s := scriptText(it.sup)
			if strings.Trim(s, "′″‴'") == "" {
				text += s // a bare prime
			} else {
				text += "^" + wrap(s)
			}
			for _, pc := range it.sup {
				x1 = math.Max(x1, pc.x1)
			}
		}
		write(text, it.p.x0, x1, it.p.size)
	}
	return out.String()
}

// parseRegion reads one kept region's tree from the atoms and rules the carve-out gave it (PLAN-pdf-maths P03.S01):
// the boxes `mathgeom` reads, its tree or its cause, and how long it took. A panic in the parser is the region's
// refusal (`unsupported-construct`), never the export's failure — the export stands on the picture floor regardless.
func parseRegion(runs []textRun, atoms []mathAtom, members []int, bars []mathRule, display bool) (tree *mathml.Node, cause string, took time.Duration) {
	in := mathgeom.Input{Display: display, WordGapEm: wordGapEm}
	for _, i := range members {
		a := atoms[i]
		in.Glyphs = append(in.Glyphs, mathgeom.Glyph{Text: a.text, Face: geomFace[a.face], X0: a.x0, X1: a.x1, Y: a.y,
			Size: a.size, Lo: a.lo, Hi: a.hi, Unread: !a.decoded || a.opaque, Variant: mathVariantOf(runs[a.run].baseFont, a.text)})
	}
	for _, r := range bars {
		in.Rules = append(in.Rules, mathgeom.Rule{X0: r.x0, X1: r.x1, Y: r.y, Radical: r.radical})
	}
	start := time.Now()
	defer func() {
		took = time.Since(start)
		if recover() != nil {
			tree, cause = nil, string(mathgeom.CausePanic) // counted apart: the instrument names it, never as unsupported
		}
	}()
	t, c := mathgeom.Parse(in)
	return t, string(c), 0
}

// geomFace is what each carve-out face is to the parser.
var geomFace = map[mathFace]mathgeom.Face{notMathFace: mathgeom.FaceText, mathLetters: mathgeom.FaceLetters,
	mathSymbols: mathgeom.FaceSymbols, mathExtension: mathgeom.FaceExtension, mathUnicode: mathgeom.FaceUnicode}

// mathVariants are the fonts whose letters are a mathematical alphabet (the AMS and Computer Modern names TeX's
// \mathbb, \mathcal, \bm, \mathbf, \mathsf, \mathfrak and \mathtt load), by the same key `mathFaceOf` reads: the first
// prefix that matches wins, so a longer name comes before its own prefix.
var mathVariants = []struct {
	prefix   string
	variant  mathml.Variant
	capitals bool // only A–Z are letters in it (cmsy's lowercase are symbols)
}{
	{"msbm", mathml.DoubleStruck, false},
	{"pazomathblackboardbold", mathml.DoubleStruck, false},
	{"cmbsy", mathml.BoldScript, true},
	{"cmsy", mathml.Script, true},
	{"rsfs", mathml.Script, true},
	{"cmmib", mathml.BoldItalic, false},
	{"cmbx", mathml.Bold, false},
	{"cmssbx", mathml.SansSerifBold, false},
	{"cmssi", mathml.SansSerifItalic, false},
	{"cmss", mathml.SansSerif, false},
	{"eufb", mathml.BoldFraktur, false},
	{"eufm", mathml.Fraktur, false},
	{"cmtt", mathml.Monospace, false},
}

// mathVariantOf is the alphabet a glyph of baseFont is set in, VariantNone for any other font.
func mathVariantOf(baseFont, text string) mathml.Variant {
	key := fontKey(baseFont)
	for _, v := range mathVariants {
		if strings.HasPrefix(key, v.prefix) {
			if v.capitals && !(len(text) == 1 && text[0] >= 'A' && text[0] <= 'Z') {
				return mathml.VariantNone
			}
			return v.variant
		}
	}
	return mathml.VariantNone
}

// mathAccentMarks are the spacing accents TeX sets over a letter from the prose face (OT1 cmr: ˆ ˜ ¯ ˙ ¨ ´ ` ˘ ˇ ˚).
const mathAccentMarks = "ˆ˜¯ˉ˙¨´`˘ˇ˚"

// accentOver says b is an accent mark standing over a: its centre within a's extent, its baseline no more than
// mathScriptMinEm below a's and within an em above it.
func accentOver(b, a mathAtom) bool {
	if len([]rune(b.text)) != 1 || !strings.Contains(mathAccentMarks, b.text) {
		return false
	}
	em := math.Max(a.size, b.size)
	cx := (b.x0 + b.x1) / 2
	return cx >= a.x0-0.1*em && cx <= a.x1+0.1*em && b.y >= a.y-mathScriptMinEm*em && b.y <= a.y+em
}

// exportMath is a formula run's region and reading as a span carries it: the ONE conversion, for exportpage.go's styled
// cut and its unstyled one. It lives here, beside the run it reads, because the grouping census keeps textRun out of
// exportpage.go. lineSize is the size of the line the run stands on (`textLine.size`), the formula's `Size`.
func (r textRun) exportMath(sp displaySpace, lineSize float64) *ExportMath {
	m := &ExportMath{Rect: sp.rect(r.mathBox), Display: r.display, Size: lineSize, Tree: r.mathTree, Parse: r.mathParse,
		ParseTime: r.mathParseTime, ParseGlyphs: r.mathParseGlyphs, Vector: r.vector}
	m.Baseline = m.Rect[3]
	if sp.rot == 0 {
		_, m.Baseline = sp.point(r.mathBox[0], r.y)
	}
	return m
}
