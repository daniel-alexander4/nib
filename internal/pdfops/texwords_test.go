package pdfops

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfread"
)

// The committed TeX fixtures (PLAN-pdf-maths P01, D3, D4; ADR-226, ADR-227): `testdata/tex/` holds one LaTeX source
// built twice by pdflatex — `unicode.pdf` with a ToUnicode map on every font, `builtin.pdf` with none, so its Computer
// Modern fonts say what a code is only through their programs' built-in encodings. `expected.json` was written by hand
// from `body.tex`, never read off nib's output. The tests read bytes and need no TeX.

type texExpected struct {
	Words         []string `json:"words"`
	LigatureWords []string `json:"ligatureWords"`
	Formulas      []struct {
		Source  string `json:"source"`
		Display bool   `json:"display"`
		Alt     string `json:"alt"`
		Region  string `json:"region"` // every glyph the formula's region holds, a multiset with white space dropped (P02.S01)
	} `json:"formulas"`
	Blocks []struct {
		Kind   string `json:"kind"`
		Starts string `json:"starts"`
	} `json:"blocks"` // page 1's model in reading order (P02.S01)
}

func texFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tex/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func texExpectation(t *testing.T) texExpected {
	t.Helper()
	var e texExpected
	if err := json.Unmarshal(texFixture(t, "expected.json"), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// texTokens is a page's map text cut at white space, each token's leading and trailing punctuation dropped.
func texTokens(m PageMap) map[string]int {
	var sb strings.Builder
	for _, r := range m.Text {
		sb.WriteString(r.Text)
		sb.WriteByte('\n')
	}
	out := map[string]int{}
	for _, f := range strings.Fields(sb.String()) {
		if w := strings.TrimFunc(f, func(r rune) bool { return strings.ContainsRune(".,?!:;()", r) }); w != "" {
			out[w]++
		}
	}
	return out
}

// TestATeXFontWithNoUnicodeMapReadsItsBuiltinEncoding — D3. The fixture with no ToUnicode map read 398 glyphs and no
// text before the built-in encoding was read (measured 2026-12-07); now every glyph decodes, and the page reads exactly
// what its ToUnicode twin reads. P01's exit names "≤ the CMEX glyphs the supplement lacks": on this fixture the number is 0.
func TestATeXFontWithNoUnicodeMapReadsItsBuiltinEncoding(t *testing.T) {
	uni, err := MapPage(texFixture(t, "unicode.pdf"), 1)
	if err != nil {
		t.Fatal(err)
	}
	built, err := MapPage(texFixture(t, "builtin.pdf"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(uni.Text) == 0 || uni.Unread != 0 { // the stimulus: the twin is read, and fully
		t.Fatalf("the ToUnicode fixture reads %d runs with %d unread: the comparison has nothing to stand on", len(uni.Text), uni.Unread)
	}
	if built.Unread != 0 {
		t.Errorf("builtin.pdf leaves %d glyphs unread, want 0", built.Unread)
	}
	join := func(m PageMap) string {
		var s []string
		for _, r := range m.Text {
			s = append(s, r.Text)
		}
		return strings.Join(s, "|")
	}
	if a, b := join(uni), join(built); a != b {
		t.Errorf("the built-in encoding reads a different page from the ToUnicode map:\n unicode: %s\n builtin: %s", a, b)
	}
}

// TestTeXProseReadsAsSpacedWords — D3 and D4 on the committed fixtures: every prose word of the source is a word of the
// page, ligatures read as letters, in both builds. Before D4 the page read "Sandispouredontoasurfaceat15cm" (a pdfTeX
// line is one `TJ` and its word spaces are adjustments).
func TestTeXProseReadsAsSpacedWords(t *testing.T) {
	e := texExpectation(t)
	if len(e.Words) < 50 || len(e.LigatureWords) == 0 || len(e.Formulas) != 8 {
		t.Fatalf("expected.json holds %d words, %d ligature words, %d formulas: the fixture's oracle is not what was written", len(e.Words), len(e.LigatureWords), len(e.Formulas))
	}
	for _, name := range []string{"unicode.pdf", "builtin.pdf"} {
		m, err := MapPage(texFixture(t, name), 1)
		if err != nil {
			t.Fatal(err)
		}
		have := texTokens(m)
		want := map[string]int{}
		for _, w := range e.Words {
			want[w]++
		}
		for w, n := range want {
			if have[w] < n {
				t.Errorf("%s: %q is a word of the source %d times and of the page %d", name, w, n, have[w])
			}
		}
		for _, w := range e.LigatureWords {
			if have[w] == 0 {
				t.Errorf("%s: the ligature word %q is not a word of the page", name, w)
			}
		}
	}
}

// builtinT1Font is a simple Type 1 font with no /Encoding and no ToUnicode whose program's clear text sets enc as its
// built-in encoding; the program is only the clear text, which is all the encoding reader reads.
func builtinT1Font(enc string, flags int) (string, map[int]string) {
	prog := "%!PS-AdobeFont-1.0: NibTest 001\n/FontMatrix [0.001 0 0 0.001 0 0] readonly def\n/Encoding " + enc +
		" readonly def\ncurrentfile eexec\n"
	return "<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+NibTest /FontDescriptor 6 0 R" + widths95 + " >>",
		map[int]string{
			6: "<< /Type /FontDescriptor /FontName /ABCDEF+NibTest /Flags " + strconv.Itoa(flags) + " /FontBBox [0 0 600 800] /ItalicAngle 0 /Ascent 629 /Descent -157 /CapHeight 562 /StemV 50 /FontFile 7 0 R >>",
			7: streamObject("/Length1 "+strconv.Itoa(len(prog))+" /Length2 0 /Length3 0", prog),
		}
}

// TestABuiltinEncodingNamesItsCodesThroughBothLists — D3's acceptance, each clause by its own case: a TeX-only name reads
// through the supplement, a ligature as its letters (through the diffs map, not the one-rune base — the external-pass
// pin), a name neither list carries stays unread and counted, `.notdef` names nothing, StandardEncoding is the base, and
// a `/Differences` name wins over the program's.
func TestABuiltinEncodingNamesItsCodesThroughBothLists(t *testing.T) {
	array := "256 array 0 1 255 {1 index exch /.notdef put} for dup 97 /summationdisplay put dup 98 /fi put dup 99 /g123 put dup 100 /A put"
	dict, extra := builtinT1Font(array, 4)
	got, m := textOf(t, coreInkPage(dict, "(abcde)", mergeObjs(extra)))
	if want := "∑fiA"; got != want {
		t.Errorf("the page reads %q, want %q (∑ from the TeX names, fi as letters, c and e unread)", got, want)
	}
	if m.Unread != 2 {
		t.Errorf("Unread = %d, want 2: c's name is in neither list, e's is .notdef", m.Unread)
	}
	std, extra := builtinT1Font("StandardEncoding", 4)
	if got, _ := textOf(t, coreInkPage(std, "(axy)", mergeObjs(extra))); got != "axy" {
		t.Errorf("a program whose encoding is StandardEncoding reads %q, want \"axy\"", got)
	}
	// /Differences over no base: the document's name wins where both name a code, the program's names the rest.
	withDiffs, extra := builtinT1Font(array, 4)
	withDiffs = strings.Replace(withDiffs, " >>", " /Encoding << /Type /Encoding /Differences [97 /B] >> >>", 1)
	if got, _ := textOf(t, coreInkPage(withDiffs, "(abd)", mergeObjs(extra))); got != "BfiA" {
		t.Errorf("/Differences over a built-in encoding reads %q, want \"BfiA\"", got)
	}
	// A /BaseEncoding names the base: the program's encoding is not read (Table 114).
	named, extra := builtinT1Font(array, 4)
	named = strings.Replace(named, " >>", " /Encoding << /Type /Encoding /BaseEncoding /WinAnsiEncoding >> >>", 1)
	if got, _ := textOf(t, coreInkPage(named, "(a)", mergeObjs(extra))); got != "a" {
		t.Errorf("a /BaseEncoding font reads %q, want \"a\" — the program's encoding was read over the base the font names", got)
	}
	// A base nib does not carry is still the font's base, not the program's: nothing is read, nothing guessed.
	expert, extra := builtinT1Font(array, 4)
	expert = strings.Replace(expert, " >>", " /Encoding << /Type /Encoding /BaseEncoding /MacExpertEncoding >> >>", 1)
	if got, m := textOf(t, coreInkPage(expert, "(a)", mergeObjs(extra))); got != "" || m.Unread != 1 {
		t.Errorf("a /MacExpertEncoding base reads %q with %d unread, want nothing read — the program's encoding stood in for the named base", got, m.Unread)
	}
}

// TestTheSupplementIsOneDoorForBothPaths — D3's one-name-door pin: a `/Differences` name and a built-in encoding's name
// are read by the one function, so `summationdisplay` reads alike through both.
func TestTheSupplementIsOneDoorForBothPaths(t *testing.T) {
	dict, extra := diffFont("<< /Type /Encoding /Differences [97 /summationdisplay] >>", 4)
	got, _ := textOf(t, coreInkPage(dict, "(a)", mergeObjs(extra)))
	if got != "∑" {
		t.Errorf("a /Differences name the TeX supplement carries reads %q, want \"∑\"", got)
	}
}

// TestABuiltinEncodingIsReadOncePerDocument — D3's external-pass pin: the walker's font cache is a page's, so the
// program's encoding is kept on the budget the pages share.
func TestABuiltinEncodingIsReadOncePerDocument(t *testing.T) {
	ctx, err := pdfread.Validated(texFixture(t, "builtin.pdf"), model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	b := newFormWalkBudget(2)
	if _, err := readPageRuns(ctx, pageAt(ctx, nil, 1), b); err != nil {
		t.Fatal(err)
	}
	first := b.builtinReads
	if first == 0 {
		t.Fatal("the first walk read no program's encoding: the stimulus did not happen")
	}
	if _, err := readPageRuns(ctx, pageAt(ctx, nil, 1), b); err != nil {
		t.Fatal(err)
	}
	if b.builtinReads != first {
		t.Errorf("a second walk over the same budget read %d more programs, want 0", b.builtinReads-first)
	}
}

// TestAGapInsideARunIsAWordBoundary — D4 and its pins, each fixture named by the mistake it catches. Every case is
// one `TJ` in one run.
func TestAGapInsideARunIsAWordBoundary(t *testing.T) {
	for _, c := range []struct {
		name, content, want string
	}{
		// The stimulus: pdfTeX's shape, a word space as an adjustment.
		{"an adjustment a third of an em", "BT /F1 10 Tf 72 700 Td [(Sand)-333(is)] TJ ET", "Sand is"},
		{"a kern is not a space", "BT /F1 10 Tf 72 700 Td [(A)50(V)-100(o)] TJ ET", "AVo"},
		// Catches dropping the text matrix's scale: the gap is 0.333 in text space and 3.33 user, the em 10.
		{"dvipdfmx's shape: Tf 1, the size in Tm", "BT /F1 1 Tf 10 0 0 10 72 700 Tm [(Sand)-333(is)] TJ ET", "Sand is"},
		// Catches dropping Tz: at 50% the -200 gap is 0.1 em (no space) and -400 is 0.2 em (a space).
		{"Tz 50 under a scaled Tm", "BT /F1 1 Tf 50 Tz 10 0 0 10 72 700 Tm [(ab)-200(cd)-400(ef)] TJ ET", "abcd ef"},
		// Catches testing each adjustment alone: two of 0.08 em are one gap of 0.16.
		{"adjustments accumulate", "BT /F1 10 Tf 72 700 Td [(ab)-80 -80(cd)] TJ ET", "ab cd"},
		// pdfTeX's \pdfinterwordspaceon draws its spaces: one is kept, never two.
		{"a space glyph before the gap", "BT /F1 10 Tf 72 700 Td [(ab )-333(cd)] TJ ET", "ab cd"},
		{"a space glyph after the gap", "BT /F1 10 Tf 72 700 Td [(ab)-333( cd)] TJ ET", "ab cd"},
		// Code 1 reads as nothing in Helvetica's StandardEncoding: the boundary before it still stands, and none is
		// written ahead of a run's first text.
		{"an unreadable glyph after the gap", "BT /F1 10 Tf 72 700 Td [(ab)-333(\001cd)] TJ ET", "ab cd"},
		{"an unreadable first glyph: no leading space", "BT /F1 10 Tf 72 700 Td [(\001)-333(is)] TJ ET", "is"},
	} {
		runs := glyphRunsOf(t, helveticaPage(c.content), 1)
		if len(runs) != 1 {
			t.Fatalf("%s: %d runs, want one: the case is not a gap inside a run", c.name, len(runs))
		}
		if runs[0].text != c.want {
			t.Errorf("%s: reads %q, want %q", c.name, runs[0].text, c.want)
		}
		for _, g := range runs[0].glyphs {
			if strings.Contains(g.text, " ") && g.code[0] != ' ' {
				t.Errorf("%s: glyph %q carries a space it does not draw — reflow re-sets a glyph by its codes", c.name, g.text)
			}
		}
	}
}

// TestTheMapCarriesAnInRunBoundaryInItsChars — D4's representation: the space goes to the glyph before the gap (whose
// cell the gap already is), so `chars` keeps one entry a glyph, `cuts` one more, and joined they are the run's text.
func TestTheMapCarriesAnInRunBoundaryInItsChars(t *testing.T) {
	m, err := MapPage(helveticaPage("BT /F1 10 Tf 72 700 Td [(Sand)-333(is)] TJ ET"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Text) != 1 {
		t.Fatalf("%d runs on the map, want 1", len(m.Text))
	}
	r := m.Text[0]
	if got := strings.Join(r.Chars, "|"); got != "S|a|n|d |i|s" {
		t.Errorf("chars are %q, want S|a|n|d |i|s", got)
	}
	if len(r.Cuts) != len(r.Chars)+1 || strings.Join(r.Chars, "") != r.Text {
		t.Errorf("%d cuts for %d chars, joined %q against text %q", len(r.Cuts), len(r.Chars), strings.Join(r.Chars, ""), r.Text)
	}
	if m.WordGapEm != wordGapEm {
		t.Errorf("the map publishes wordGapEm %v, want %v", m.WordGapEm, wordGapEm)
	}
}

// TestReflowEndsAWordAtAGapInsideARun — D4 in reflow: three words drawn in one `TJ` are three words to re-set, and the
// gap between them is the paragraph's space.
func TestReflowEndsAWordAtAGapInsideARun(t *testing.T) {
	l, _ := layoutOf(t, helveticaPage("BT /F1 10 Tf 72 700 Td [(Sand)-333(is)-333(poured)] TJ ET"))
	if len(l.paragraphs) != 1 {
		t.Fatalf("%d paragraphs, want 1", len(l.paragraphs))
	}
	lines, space, cause := paragraphWords(l.paragraphs[0])
	if cause != "" {
		t.Fatalf("the paragraph is refused: %s", cause)
	}
	if len(lines) != 1 || len(lines[0]) != 3 {
		t.Fatalf("read as %d lines, the first of %d words, want one line of three", len(lines), len(lines[0]))
	}
	if want := 3.33; space < want-0.01 || space > want+0.01 {
		t.Errorf("the paragraph's space is %.3f, want the gap, %.2f", space, want)
	}
}

// TestTheSearchKeepsNoGapConstantOfItsOwn — D4's one-word-rule pin as amended by the external pass: the window's search
// reads the threshold from the map and measures in the larger run's em, as Go does. A constant named for a gap that is
// another rule is exempt by name.
func TestTheSearchKeepsNoGapConstantOfItsOwn(t *testing.T) {
	src, err := os.ReadFile("../../web/detect.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "map.wordGapEm") {
		t.Error("detect.js does not read the map's wordGapEm")
	}
	// Named exemptions, each a rule that is not the word gap.
	exempt := map[string]string{
		"WRAP_GAP":  "where a search stretch may wrap across a column gap",
		"GAP_MIN_W": "the narrowest blank of a two-blank cell (field detection, ADR-089)",
		"gapTol":    "pixels of anti-alias gap the picture's line finder bridges (field detection)",
	}
	// The threshold's own value, written anywhere, is a second copy of the rule whatever it is called.
	if regexp.MustCompile(`(^|[^0-9.])0?\.15([^0-9]|$)`).Match(src) {
		t.Error("detect.js writes the word-gap threshold 0.15 itself: the rule is Go's (wordGapEm, ADR-227)")
	}
	for _, m := range regexp.MustCompile(`(?mi)\b(?:const|let|var)\s+([a-z_]*gap[a-z_]*)\s*=\s*[0-9.]`).FindAllStringSubmatch(string(src), -1) {
		if exempt[m[1]] == "" {
			t.Errorf("detect.js keeps a gap constant of its own, %s: the word-gap rule is Go's (wordGapEm, ADR-227)", m[1])
		}
	}
}

// TestAnInRunBoundaryInAReversedRunReadsInReadingOrder — a `/ReversedChars` run is handed over last glyph first, so its
// boundary's space must land between the same two letters after the reversal: drawn "ab cd", read "dc ba".
func TestAnInRunBoundaryInAReversedRunReadsInReadingOrder(t *testing.T) {
	m, err := MapPage(helveticaPage("/ReversedChars BMC BT /F1 10 Tf 72 700 Td [(ab)-333(cd)] TJ ET EMC"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Text) != 1 || !m.Text[0].Reversed {
		t.Fatalf("%d runs, reversed %v: the stimulus is one reversed run", len(m.Text), len(m.Text) == 1 && m.Text[0].Reversed)
	}
	r := m.Text[0]
	if r.Text != "dc ba" || strings.Join(r.Chars, "") != r.Text || len(r.Cuts) != len(r.Chars)+1 {
		t.Errorf("reads %q, chars %q: want \"dc ba\", one entry a glyph", r.Text, r.Chars)
	}
}

// TestAVerticalRunReadsNoInRunBoundary — a vertical run advances down the page; a horizontal gap measured against its em
// is not a word space. The control is the same show under Identity-H.
func TestAVerticalRunReadsNoInRunBoundary(t *testing.T) {
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n" +
		"2 beginbfchar <0001> <0061> <0002> <0062> endbfchar\nendcmap CMapName currentdict /CMap defineresource pop end end"
	show := "BT /F1 10 Tf 72 700 Td [<0001> -400 <0002>] TJ ET"
	pdf := func(enc string) []byte {
		return assembleFixture(map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R >>",
			2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
			4: streamObj(show),
			5: "<< /Type /Font /Subtype /Type0 /BaseFont /V /Encoding /" + enc + " /DescendantFonts [6 0 R] /ToUnicode 7 0 R >>",
			6: "<< /Type /Font /Subtype /CIDFontType2 /BaseFont /V /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 8 0 R /CIDToGIDMap /Identity /DW 500 >>",
			7: streamObj(cmap),
			8: "<< /Type /FontDescriptor /FontName /V /Flags 4 /FontBBox [0 -200 1000 800] /ItalicAngle 0 /Ascent 800 /Descent -200 /CapHeight 700 /StemV 80 >>",
		})
	}
	for enc, want := range map[string]string{"Identity-H": "a b", "Identity-V": "ab"} {
		runs := glyphRunsOf(t, pdf(enc), 1)
		if len(runs) != 1 || runs[0].text != want {
			var got []string
			for _, r := range runs {
				got = append(got, r.text)
			}
			t.Errorf("%s reads %q, want %q", enc, got, want)
		}
	}
}

// TestAWordBoundaryIsNotAKernPair — reflow lends a typed word the kerns a page draws (`kernDraws`); a gap inside a run
// that parts two words is not one. Under `Tz 200` an adjustment of 100 is a 0.2 em gap — a word boundary — though its
// number is under the 150 a bare magnitude test would refuse; the control, 50 under the same `Tz`, is 0.1 em: a kern.
func TestAWordBoundaryIsNotAKernPair(t *testing.T) {
	pair := func(adj string) (drawn bool) {
		l, _ := layoutOf(t, helveticaPage("BT /F1 10 Tf 200 Tz 72 700 Td [(ab)"+adj+"(cd)] TJ ET"))
		for _, d := range kernDraws(l) {
			if d.key.a == "b" && d.key.b == "c" {
				drawn = true
			}
		}
		return drawn
	}
	if !pair("-50") {
		t.Fatal("the control: a 0.1 em adjustment under Tz 200 is not drawn as a kern — the stimulus is missing")
	}
	if pair("-100") {
		t.Error("a 0.2 em word gap under Tz 200 was lent as a kern pair")
	}
}

// TestTheBuiltinReadIsBounded — a program inflating past fontEncodingLimit gives no encoding, and once a document's
// budget has inflated maxBuiltinBytes no further program is read: its glyphs stay counted as unread.
func TestTheBuiltinReadIsBounded(t *testing.T) {
	dict, extra := cffFont(cffProgram(nil, []int{34}, nil, 2))
	page := coreInkPage(dict, "(axy)", mergeObjs(extra))
	if got, _ := textOn1(t, page, nil); got != "axy" {
		t.Fatalf("the control reads %q, want axy — the stimulus is missing", got)
	}
	spent := newFormWalkBudget(1)
	spent.builtinBytes = maxBuiltinBytes
	if got, _ := textOn1(t, page, spent); got != "" {
		t.Errorf("a budget past maxBuiltinBytes read %q, want nothing", got)
	}
	big := streamObject("/Subtype /Type1C", string(cffProgram(nil, []int{34}, nil, 2))+strings.Repeat("\x00", fontEncodingLimit))
	extra[7] = big
	if got, _ := textOn1(t, coreInkPage(dict, "(axy)", mergeObjs(extra)), nil); got != "" {
		t.Errorf("a program past fontEncodingLimit read %q, want nothing", got)
	}
}

// textOn1 is page 1's run text read with the given walk budget (nil: the page's own).
func textOn1(t *testing.T, pdf []byte, b *formWalkBudget) (string, int) {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pr, err := readPageShapes(ctx, pdfread.Pages(ctx)[0], b)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, r := range pr.runs {
		sb.WriteString(r.text)
	}
	return sb.String(), len(pr.runs)
}

// TestARuleWithGapsInsideItsRunIsStillARule — a rule of dashes set as one TJ whose gaps pass the word-gap rule reads
// with spaces inside its run (ADR-227); it is still only rule glyphs.
func TestARuleWithGapsInsideItsRunIsStillARule(t *testing.T) {
	for _, c := range []struct {
		s    string
		want bool
	}{{"———", true}, {" —— —— ", true}, {"— — —", true}, {"— a —", false}, {" ", false}} {
		if got := onlyRuleGlyphs(c.s); got != c.want {
			t.Errorf("onlyRuleGlyphs(%q) = %v, want %v", c.s, got, c.want)
		}
	}
}

// TestAPageAfterASpentBudgetStillReadsItsLayer — the OCR checks share one walk budget; a page before this one that spent
// it must not cost this page its answer (P01 phase-close review): a layer missed is a second one stamped (ADR-094).
func TestAPageAfterASpentBudgetStillReadsItsLayer(t *testing.T) {
	pdf := coreInkPage("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", "3 Tr (Hello)", nil)
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pg := pdfread.Pages(ctx)[0]
	if hidden, _, err := textOn(ctx, pg, nil); err != nil || !hidden {
		t.Fatalf("the control: hidden=%v err=%v — the stimulus is missing", hidden, err)
	}
	spent := newFormWalkBudget(1)
	spent.over = "spent by an earlier page"
	if hidden, _, err := textOn(ctx, pg, spent); err != nil || !hidden {
		t.Errorf("after a spent budget: hidden=%v err=%v, want the page's layer read", hidden, err)
	}
}

// TestABombRefusedForItsEncodingIsChargedAndHeld — a program refused past fontEncodingLimit was inflated that far, so the
// document's total is charged it, and the refusal is held even past maxHeldBuiltin so the bomb is not inflated again.
func TestABombRefusedForItsEncodingIsChargedAndHeld(t *testing.T) {
	dict, extra := cffFont(cffProgram(nil, []int{34}, nil, 2))
	extra[7] = streamObject("/Subtype /Type1C", string(cffProgram(nil, []int{34}, nil, 2))+strings.Repeat("\x00", fontEncodingLimit))
	pdf := coreInkPage(dict, "(axy)", mergeObjs(extra))
	b := newFormWalkBudget(1)
	for i := 0; i < maxHeldBuiltin; i++ {
		b.builtin = mapOrNew(b.builtin)
		b.builtin[-2-i] = heldBuiltin{}
	}
	textOn1(t, pdf, b)
	if b.builtinBytes != fontEncodingLimit {
		t.Errorf("a refused program charged %d bytes, want fontEncodingLimit %d", b.builtinBytes, fontEncodingLimit)
	}
	reads := b.builtinReads
	textOn1(t, pdf, b)
	if b.builtinReads != reads {
		t.Errorf("the refused program was read again past maxHeldBuiltin (%d reads → %d)", reads, b.builtinReads)
	}
}

func mapOrNew(m map[int]heldBuiltin) map[int]heldBuiltin {
	if m == nil {
		return map[int]heldBuiltin{}
	}
	return m
}
