package pdfops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The maths corpus instrument's own rules (PLAN-pdf-maths P02.S01 T02), held without TeX, pandoc or SyncTeX: the
// scanner, the line-split copy, the list, the unpacking and the score. TestMathCorpus itself runs only behind its list.

const scannerSample = `\documentclass{article}
\title[Short $s$]{The $t$ {braced} title}
\newcommand{\pre}{$p$} % the preamble is not scanned
\begin{document}
Prose with $a$, a price of \$5, and \(b\) inline; % $not$ a formula
\begin{math}c\end{math} too.
$$d$$
\[ e \]
\begin{equation*} f \end{equation*}
\begin{align} g &= h \\ i &= j \end{align}
\verb|$x$| and
\begin{verbatim}
$y$
\end{verbatim}
$k$.
\end{document}
$after$
`

func TestTheTeXScannerFindsEveryFormulaAndOnlyFormulas(t *testing.T) {
	fs := scanTeXFormulas(scannerSample)
	var got []string
	for _, f := range fs {
		k := "i"
		if f.display {
			k = "D"
		}
		got = append(got, k+":"+f.text)
	}
	want := []string{`i:$t$`, `i:$a$`, `i:\(b\)`, `i:\begin{math}c\end{math}`, `D:$$d$$`, `D:\[ e \]`, `D:\begin{equation*} f \end{equation*}`,
		`D:\begin{align} g &= h \\ i &= j \end{align}`, `i:$k$`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("scanned\n %q\nwant\n %q", got, want)
	}
	if fs[0].line != 2 || fs[1].line != 5 || fs[len(fs)-1].line != 15 {
		t.Errorf("lines %d, %d and %d, want 2, 5 and 15", fs[0].line, fs[1].line, fs[len(fs)-1].line)
	}
}

// texReads is what TeX reads of a source, as far as the split copy can change it: CR, LF and CRLF each end a line; a
// line's leading spaces are skipped; a line ending in % joins the next with nothing between; any other line end is a
// space; and an empty line is a paragraph break (¶). So a "%\n" put before a space would lose that space, and one put
// before a CRLF would make an empty line, and this comparison sees both.
func texReads(s string) string {
	var b strings.Builder
	for _, l := range regexp.MustCompile(`\r\n|\r|\n`).Split(s, -1) {
		l = strings.TrimLeft(l, " \t")
		switch {
		case l == "":
			b.WriteString("¶")
		case strings.HasSuffix(l, "%"):
			b.WriteString(strings.TrimSuffix(l, "%"))
		default:
			b.WriteString(l + " ")
		}
	}
	return b.String()
}

func TestTheLineSplitCopyPutsEveryFormulaOnLinesOfItsOwnAndChangesNothingTeXSets(t *testing.T) {
	// A formula after a space, before punctuation, before a letter, at a line's end; and the same source with CRLF.
	// An indented display and one with trailing blanks: cutting either would make a blank line.
	src := "Text $a$, then $b$ and $c$x.\nLast \\[ d \\] end $e$\nmore.\n  \\[ f \\]  \nafter\n"
	for _, doc := range []string{"\\begin{document}\n" + src + "\\end{document}\n", strings.ReplaceAll("\\begin{document}\n"+src+"\\end{document}\n", "\n", "\r\n")} {
		fs := scanTeXFormulas(doc)
		split := splitTeXFormulas(doc, fs)
		again := scanTeXFormulas(split)
		if len(again) != len(fs) || len(fs) != 6 {
			t.Fatalf("%d formulas in the copy, %d in the source, want 6", len(again), len(fs))
		}
		lines := regexp.MustCompile(`\r?\n`).Split(split, -1)
		for i, f := range again {
			if f.text != fs[i].text {
				t.Errorf("formula %d reads %q in the copy, %q in the source", i, f.text, fs[i].text)
			}
			first, last := strings.TrimSpace(lines[f.line-1]), strings.TrimSpace(lines[f.endLine-1])
			if !strings.HasPrefix(first, f.text[:2]) || !strings.HasSuffix(strings.TrimSuffix(last, "%"), f.text[len(f.text)-2:]) {
				t.Errorf("formula %q does not have its lines to itself: %q … %q", f.text, first, last)
			}
		}
		if texReads(split) != texReads(doc) {
			t.Errorf("the copy reads differently:\n%q\n%q", texReads(split), texReads(doc))
		}
	}
}

func TestTheMathCorpusListReadsSourcesAndLeavesP01sLines(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	list := "# comment\n/home/x/book.pdf\t300-302\narxiv:2506.05492 sha256=" + sha + " licence=CC-BY-4.0\n" +
		"file:/tmp/f.tex sha256=" + strings.Repeat("ef", 32) + " licence=AGPL-3.0-only\narxiv:../../etc sha256=" + sha + " licence=CC0-1.0\narxiv:2506.05492 licence=CC-BY-4.0\n"
	srcs, pdfs, bad := parseMathCorpusList(list)
	if len(srcs) != 2 || srcs[0].origin != "arxiv" || srcs[0].ref != "2506.05492" || srcs[1].origin != "file" || pdfs != 1 || len(bad) != 2 {
		t.Errorf("sources %+v, pdf lines %d, not understood %d (want 2, 1, 2)", srcs, pdfs, len(bad))
	}
	// A paper listed twice — the same bytes, or the same paper at another version — is refused, not scored twice.
	other := strings.Repeat("cd", 32)
	for _, dup := range []string{"arxiv:2506.05492v2 sha256=" + other, "arxiv:2601.00001 sha256=" + sha} {
		srcs, _, bad := parseMathCorpusList("arxiv:2506.05492 sha256=" + sha + " licence=CC-BY-4.0\n" + dup + " licence=CC-BY-4.0\n")
		if len(srcs) != 1 || len(bad) != 1 || !strings.Contains(bad[0], "duplicate") {
			t.Errorf("%s: sources %d, refused %v", dup, len(srcs), bad)
		}
	}
}

func tarOf(t *testing.T, files map[string]string, extra func(*tar.Writer)) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for n, c := range files {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(c)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	if extra != nil {
		extra(tw)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAMathSourceIsUnpackedOnlyInsideItsDirectoryAndOnlyWithOneTeXFile(t *testing.T) {
	tex := "\\documentclass{article}\\begin{document}$x$\\end{document}"
	one := tarOf(t, map[string]string{"paper.tex": tex, "fig.png": "x"}, func(tw *tar.Writer) {
		for _, err := range []error{
			tw.WriteHeader(&tar.Header{Name: "../escape.tex", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}),
			func() error { _, err := tw.Write([]byte("x")); return err }(),
			tw.WriteHeader(&tar.Header{Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	parent := t.TempDir()
	dir := filepath.Join(parent, "src")
	os.Mkdir(dir, 0o700)
	main, err := unpackMathSource(one, dir)
	if err != nil || main != "paper.tex" {
		t.Fatalf("one .tex: %q, %v", main, err)
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.tex")); err == nil {
		t.Error("a name leaving the directory was written")
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Error("a link was written")
	}
	two := tarOf(t, map[string]string{"a.tex": tex, "b.tex": tex}, nil)
	if _, err := unpackMathSource(two, t.TempDir()); err == nil {
		t.Error("a source with two .tex files was not refused")
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write([]byte(tex)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if main, err := unpackMathSource(gz.Bytes(), t.TempDir()); err != nil || main != "main.tex" {
		t.Errorf("a gzipped single file: %q, %v", main, err)
	}
	if _, err := unpackMathSource([]byte("%PDF-1.5 not a source"), t.TempDir()); err == nil {
		t.Error("a PDF was taken for a source")
	}
}

func TestTheMathCorpusScoreCountsWholeStartOnlyAndFalsePositives(t *testing.T) {
	inline := locatedFormula{Page: 1, SX: 100, SY: 200, HasEnd: true, EPage: 1, EX: 150, EY: 200}  // its math-off node 50pt on
	wrapped := locatedFormula{Page: 1, SX: 400, SY: 300, HasEnd: true, EPage: 1, EX: 450, EY: 312} // its math-off node is on the next line, to the right
	// The display's ink is three words, its number the third; a prose line stands above it. Its SyncTeX box is the
	// whole line (as amsart's is), so nothing but the ink says where it is.
	words := []inkWord{{2, 200, 395, 260, 405}, {2, 280, 395, 380, 405}, {2, 405, 395, 420, 405}, {2, 200, 370, 300, 380}}
	display := locatedFormula{Display: true, Page: 2, SX: 86, SY: 400, HasEnd: true, EPage: 2, EX: 537, EY: 400, Box: [4]float64{86, 392, 537, 408}, Ink: []int{0, 1, 2}}
	fs := []locatedFormula{inline, wrapped, display}
	cases := []struct {
		name                                   string
		regs                                   []corpusRect
		wholeHit, wholeN, startHit, startN, fp int
	}{
		{"none", nil, 0, 2, 0, 1, 0},
		{"all", []corpusRect{{Page: 1, X0: 99, Y0: 192, X1: 151, Y1: 203}, {Page: 1, X0: 399, Y0: 292, X1: 540, Y1: 303}, {Page: 2, X0: 199, Y0: 380, X1: 421, Y1: 420}}, 2, 2, 1, 1, 0},
		{"the inline region stops short of its end", []corpusRect{{Page: 1, X0: 99, Y0: 192, X1: 130, Y1: 203}}, 0, 2, 0, 1, 0},
		{"the region is on another page", []corpusRect{{Page: 2, X0: 99, Y0: 192, X1: 146, Y1: 203}}, 0, 2, 0, 1, 1},
		{"the display region misses its number", []corpusRect{{Page: 2, X0: 199, Y0: 380, X1: 380, Y1: 420}}, 0, 2, 0, 1, 0},
		{"the display cut in two: neither piece is whole, the second is surplus", []corpusRect{{Page: 2, X0: 199, Y0: 380, X1: 270, Y1: 420}, {Page: 2, X0: 275, Y0: 380, X1: 421, Y1: 420}}, 0, 2, 0, 1, 1},
		{"the display region took the prose line above it", []corpusRect{{Page: 2, X0: 199, Y0: 368, X1: 421, Y1: 420}}, 0, 2, 0, 1, 0},
		{"a whole display and a fragment of it: the fragment is surplus", []corpusRect{{Page: 2, X0: 199, Y0: 380, X1: 421, Y1: 420}, {Page: 2, X0: 279, Y0: 390, X1: 381, Y1: 410}}, 1, 2, 0, 1, 1},
		{"a region on the display's line margin but on none of its ink", []corpusRect{{Page: 2, X0: 80, Y0: 390, X1: 120, Y1: 410}}, 0, 2, 0, 1, 1},
		{"a region holding nothing", []corpusRect{{Page: 1, X0: 10, Y0: 10, X1: 20, Y1: 20}}, 0, 2, 0, 1, 1},
	}
	for _, c := range cases {
		sc := scoreMathRegions(fs, words, c.regs)
		if sc.wholeHit != c.wholeHit || sc.wholeN != c.wholeN || sc.startHit != c.startHit || sc.startN != c.startN || sc.falsePos != c.fp {
			t.Errorf("%s: whole %d/%d start-only %d/%d false positives %d; want %d/%d %d/%d %d",
				c.name, sc.wholeHit, sc.wholeN, sc.startHit, sc.startN, sc.falsePos, c.wholeHit, c.wholeN, c.startHit, c.startN, c.fp)
		}
	}
}

// TestTheMathCorpusVerdictReadsEveryFloorAndCeiling: go only when every floor and ceiling holds; insufficient for too
// few located formulas and for each share the instrument leaves unmeasured; no-go for recall and false positives.
// (NOT-RUN is not an outcome of the score: it is printed before any source is read.)
func TestTheMathCorpusVerdictReadsEveryFloorAndCeiling(t *testing.T) {
	base := mathCorpusTotals{located: 400, scannedScored: 400, wholeN: 400, wholeHit: 390, regions: 400, falsePos: 4}
	if v, _ := base.verdict(); v != "go" {
		t.Errorf("a passing corpus reads %s", v)
	}
	few := base
	few.located = 299
	if v, _ := few.verdict(); v != "insufficient" {
		t.Errorf("299 located formulas read %s", v)
	}
	ex := base
	ex.excludedFormulas = 22 // 22 / 422 = 5.2%
	if v, _ := ex.verdict(); v != "insufficient" {
		t.Errorf("5.2%% excluded reads %s", v)
	}
	// build pin A9's floor and ceiling: whole ≥ 0.89, false positives ≤ 0.05 of the judged regions.
	atFloor := base
	atFloor.wholeHit = 356 // 356 / 400 = 0.89: at the floor, not under
	if v, why := atFloor.verdict(); v != "go" {
		t.Errorf("recall 0.89 reads %s (%s)", v, why)
	}
	low := base
	low.wholeHit = 355
	if v, _ := low.verdict(); v != "no-go" {
		t.Errorf("recall 0.8875 reads %s", v)
	}
	noisy := base
	noisy.falsePos = 21
	if v, _ := noisy.verdict(); v != "no-go" {
		t.Errorf("false positives 0.0525 read %s", v)
	}
	judged := base
	judged.regions, judged.unjudged, judged.falsePos = 440, 40, 20 // 20 of 400 judged = 0.05: at the ceiling, not over
	if v, why := judged.verdict(); v != "go" || !strings.Contains(why, "of judged regions") {
		t.Errorf("20 false positives of 400 judged regions read %s (%s)", v, why)
	}
	// 46 false positives of 901 judged regions is 0.0511, over; of all 1000 regions it would be 0.046, under.
	overJudged := base
	overJudged.regions, overJudged.unjudged, overJudged.falsePos = 1000, 99, 46
	if v, why := overJudged.verdict(); v != "no-go" {
		t.Errorf("46 false positives of 901 judged regions read %s (%s)", v, why)
	}
	for name, c := range map[string]mathCorpusTotals{
		"2 of 10 sources excluded": func() mathCorpusTotals { c := base; c.sources, c.excludedDocs = 10, 2; return c }(),
		"one of four excluded":     func() mathCorpusTotals { c := base; c.sources, c.excludedDocs = 4, 1; return c }(),
		"45 of 445 unlocated":      func() mathCorpusTotals { c := base; c.unlocated = 45; return c }(),
		"41 of 400 unjudged":       func() mathCorpusTotals { c := base; c.unjudged = 41; return c }(),
	} {
		if v, _ := c.verdict(); v != "insufficient" {
			t.Errorf("%s reads %s", name, v)
		}
	}
	for name, c := range map[string]mathCorpusTotals{
		"1 of 10 sources excluded": func() mathCorpusTotals { c := base; c.sources, c.excludedDocs = 10, 1; return c }(),
		"44 of 444 unlocated":      func() mathCorpusTotals { c := base; c.unlocated = 44; return c }(),
		"40 of 400 unjudged":       func() mathCorpusTotals { c := base; c.unjudged, c.falsePos = 40, 0; return c }(),
	} {
		if v, why := c.verdict(); v != "go" {
			t.Errorf("%s reads %s (%s)", name, v, why)
		}
	}
}

// TestARegionHoldingAFormulaTheInstrumentCouldNotPlaceIsUnjudged: a region `synctex edit` sends back inside an
// unlocated formula's own lines, or a located one's from ANOTHER page (a running head's copy), is neither a hit nor a
// false positive; one sent back to a formula located on its own page is a fragment and stays false; so does one sent
// nowhere, one sent to the line beside a formula, and one sent to a prose line of the bibliography.
func TestARegionHoldingAFormulaTheInstrumentCouldNotPlaceIsUnjudged(t *testing.T) {
	l := mathLocated{
		Formulas: []locatedFormula{{Page: 1, SX: 100, SY: 200, HasEnd: true, EPage: 1, EX: 120, EY: 200, Line: 10},
			{Display: true, Page: 1, Line: 30}},
		// Two formulas in adjacent windows: the located one on line 10, an unlocated one on line 11; an unlocated one
		// on line 20 alone; and a located display on lines 30-32 whose last line an unlocated one shares (the split
		// copy never makes this; the first formula holding the line decides it all the same).
		Lines:    []scannedLines{{10, 10, true, 0}, {11, 11, false, 0}, {20, 20, false, 0}, {30, 32, true, 0}, {32, 32, false, 0}},
		Main:     "main.tex",
		BblMaths: map[string][]int{"main.bbl": {3}},
	}
	type reg struct {
		r        corpusRect
		input    string
		back     int
		unjudged bool
		why      string
	}
	cases := []reg{
		{corpusRect{Page: 1, X0: 300, Y0: 400, X1: 320, Y1: 410}, "main.tex", 20, true, "inside the unlocated formula's line"},
		{corpusRect{Page: 1, X0: 300, Y0: 420, X1: 320, Y1: 430}, "main.tex", 21, false, "the line after an unlocated formula: prose"},
		{corpusRect{Page: 1, X0: 300, Y0: 440, X1: 320, Y1: 450}, "main.tex", 19, false, "the line before an unlocated formula: prose"},
		{corpusRect{Page: 2, X0: 99, Y0: 192, X1: 121, Y1: 203}, "main.tex", 10, true, "a copy of the page-1 formula on page 2"},
		{corpusRect{Page: 1, X0: 300, Y0: 500, X1: 320, Y1: 510}, "main.tex", 10, false, "a fragment of the formula placed on this page, though an unlocated one is on the next line"},
		{corpusRect{Page: 1, X0: 300, Y0: 520, X1: 320, Y1: 530}, "main.tex", 11, true, "the unlocated formula on the line after a located one"},
		{corpusRect{Page: 1, X0: 300, Y0: 600, X1: 320, Y1: 610}, "main.tex", 99, false, "no formula"},
		{corpusRect{Page: 1, X0: 300, Y0: 640, X1: 320, Y1: 650}, "main.tex", 32, false, "a line two formulas hold: the first, located on this page, decides"},
		{corpusRect{Page: 1, X0: 300, Y0: 700, X1: 320, Y1: 710}, "article.cls", 20, false, "a class file's line 20 is not the scanned file's"},
		{corpusRect{Page: 1, X0: 300, Y0: 800, X1: 320, Y1: 810}, "main.bbl", 3, true, "a bibliography line holding maths"},
		{corpusRect{Page: 1, X0: 300, Y0: 820, X1: 320, Y1: 830}, "main.bbl", 4, false, "a prose line of the bibliography"},
	}
	regs := []corpusRect{{Page: 1, X0: 99, Y0: 192, X1: 121, Y1: 203}} // the located inline formula, whole (the display has no ink here: no region)
	answers := map[[2]float64]reg{}
	wantUnjudged, wantFP := 0, 0
	for _, c := range cases {
		regs = append(regs, c.r)
		answers[[2]float64{float64(c.r.Page), (c.r.Y0 + c.r.Y1) / 2}] = c
		if c.unjudged {
			wantUnjudged++
		} else {
			wantFP++
		}
	}
	edit := func(page int, x, y float64) (string, int, error) {
		c := answers[[2]float64{float64(page), y}]
		return c.input, c.back, nil
	}
	sc := scoreMathRegions(l.Formulas, nil, regs)
	if err := sc.judge(l, regs, edit); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if sc.matched[i+1] != c.unjudged {
			t.Errorf("%s: unjudged %v, want %v", c.why, sc.matched[i+1], c.unjudged)
		}
	}
	if sc.wholeHit != 1 || sc.unjudged != wantUnjudged || sc.falsePos != wantFP {
		t.Errorf("whole %d unjudged %d false positives %d; want 1, %d, %d", sc.wholeHit, sc.unjudged, sc.falsePos, wantUnjudged, wantFP)
	}
	// A SyncTeX that answers an error is an error, never a region sent nowhere.
	sc = scoreMathRegions(l.Formulas, nil, regs)
	if err := sc.judge(l, regs, func(int, float64, float64) (string, int, error) { return "", 0, os.ErrNotExist }); err == nil {
		t.Error("an edit error was taken for an answer")
	}
}

// TestABibliographyLineHoldsMathsOnlyWithMaths: the .bbl test reads TeX maths and not a price.
func TestABibliographyLineHoldsMathsOnlyWithMaths(t *testing.T) {
	src := "\\bibitem{a} A. Author, $10\\,\\mu$m films.\nCosts \\$5 in print.\nIn \\(x\\) and \\[y\\].\n\\begin{equation*}z\\end{equation*}\nplain prose\n$leading"
	got := bblMaths(src)
	if fmt.Sprint(got) != "[1 3 4 6]" {
		t.Errorf("maths lines %v, want [1 3 4 6]", got)
	}
}

// TestATransientExclusionIsNeverResumed (I1): a source that was not there, not the pinned bytes, or whose tools answered
// an error is looked at again next run; an exclusion decided by its bytes is resumed like a score.
func TestATransientExclusionIsNeverResumed(t *testing.T) {
	for st, want := range map[string]bool{"unreadable": false, "refused-hash": false, "regions-failed": false, "synctex-failed": false,
		"scored": true, "not-single-tex": true, "count-differs": true, "build-failed": true} {
		if got := (mathCorpusResult{Status: st}).persists(); got != want {
			t.Errorf("%s persists %v, want %v", st, got, want)
		}
	}
	// A scored source whose reference failed (a timeout, the memory cap) is asked again, not resumed without one.
	if (mathCorpusResult{Status: "scored", Parser: parserResult{RefError: "pandoc: timeout"}}).persists() {
		t.Error("a scored source with no reference persists")
	}
}

// TestAnInlineRegionThatTakesProseIsNotWhole (I5): the display's prose-reach test applied to an inline formula: a
// region holding both its points and a word beside it is not whole; one holding a word inside its span is.
func TestAnInlineRegionThatTakesProseIsNotWhole(t *testing.T) {
	f := locatedFormula{Page: 1, SX: 100, SY: 200, HasEnd: true, EPage: 1, EX: 150, EY: 200}
	words := []inkWord{
		{1, 101, 192, 149, 202}, // the formula's own word
		{1, 160, 192, 190, 202}, // the next word of the sentence
		{1, 60, 192, 95, 202},   // the word before it
	}
	for _, c := range []struct {
		name  string
		r     corpusRect
		whole int
	}{
		{"exactly the formula", corpusRect{Page: 1, X0: 99, Y0: 191, X1: 151, Y1: 203}, 1},
		{"the formula and the next word", corpusRect{Page: 1, X0: 99, Y0: 191, X1: 192, Y1: 203}, 0},
		{"the formula and the word before", corpusRect{Page: 1, X0: 58, Y0: 191, X1: 151, Y1: 203}, 0},
	} {
		sc := scoreMathRegions([]locatedFormula{f}, words, []corpusRect{c.r})
		if sc.wholeHit != c.whole || sc.wholeN != 1 || sc.falsePos != 0 {
			t.Errorf("%s: whole %d/%d false positives %d, want %d/1 0", c.name, sc.wholeHit, sc.wholeN, sc.falsePos, c.whole)
		}
	}
}

// TestARegionEndsAFormulaWhoseEndStandsPastItsOverhang (/pending 1012): `$\mathscr L$`'s math-off node stands 4.3 pt past
// the ℒ's advance, past holdEndPad; a region spanning the formula's only word ends it, one stopping a word short does
// not, and one spanning no word at all is not credited by ink it never saw.
func TestARegionEndsAFormulaWhoseEndStandsPastItsOverhang(t *testing.T) {
	f := locatedFormula{Page: 1, SX: 222, SY: 350, HasEnd: true, EPage: 1, EX: 235.9, EY: 350}
	for _, c := range []struct {
		name  string
		words []inkWord
		r     corpusRect
		whole int
	}{
		{"the script L alone", []inkWord{{1, 222, 342, 231.6, 352}}, corpusRect{Page: 1, X0: 222, Y0: 347, X1: 231.6, Y1: 358}, 1},
		{"two words, the region on the first", []inkWord{{1, 222, 342, 228, 352}, {1, 229, 342, 234, 352}}, corpusRect{Page: 1, X0: 222, Y0: 347, X1: 228, Y1: 358}, 0},
		{"no word on the line", []inkWord{{1, 222, 300, 231.6, 310}}, corpusRect{Page: 1, X0: 222, Y0: 347, X1: 231.6, Y1: 358}, 0},
	} {
		sc := scoreMathRegions([]locatedFormula{f}, c.words, []corpusRect{c.r})
		if sc.wholeHit != c.whole {
			t.Errorf("%s: whole %d, want %d", c.name, sc.wholeHit, c.whole)
		}
	}
}

// TestAFormulaInAMovingArgumentIsTaggedWhereTheArgumentCloses (A2's first instrument suspicion): TeX reads a sectioning
// title, a caption, a footnote, a \thanks or an \item's label whole and tags every box set from it with the line where
// it closed (the title with \maketitle's); the scanner records that line for each formula inside one, the outermost
// argument deciding, with the formula's place among those sharing the line. A formula outside every such argument
// records none.
func TestAFormulaInAMovingArgumentIsTaggedWhereTheArgumentCloses(t *testing.T) {
	src := "\\documentclass{article}\n" + // 1
		"\\title{On $q$-series\\thanks{for $r$}}\n" + // 2
		"\\begin{document}\n" + // 3
		"\\maketitle\n" + // 4
		"\\section*[short $s$]{The $a$-analogue of\n" + // 5
		"$b$ and more}\n" + // 6
		"Text $c$ here.\n" + // 7
		"\\caption{A $d$ with\\footnote{see $e$}\n" + // 8
		"there}\n" + // 9
		"\\begin{itemize}\\item[$f$] item $g$\\end{itemize}\n" + // 10
		"\\subcaption{$\\theta = 1.5$\n" + // 11
		"}\n" + // 12
		"\\textcolor[rgb]{1,0,0}{Revised $i$ and\n" + // 13
		"\\emph{also $j$\n" + // 14
		"here}}\n" + // 15
		"\\section{unclosed $h$\n" + // 16
		"\\end{document}\n"
	fs := scanTeXFormulas(src)
	got := map[string][3]int{}
	for _, f := range fs {
		got[f.text] = [3]int{f.argLine, f.argIdx, f.argN}
	}
	want := map[string][3]int{
		"$q$": {4, 0, 2}, "$r$": {4, 1, 2}, // the title and its \thanks: set by \maketitle
		"$s$": {0, 0, 0}, // a short title is not set here (the scanner does not read \section's [..])
		"$a$": {6, 0, 2}, "$b$": {6, 1, 2},
		"$c$": {0, 0, 0},
		"$d$": {9, 0, 2}, "$e$": {9, 1, 2}, // a footnote inside a caption: the caption is read whole
		"$f$": {10, 0, 1}, "$g$": {0, 0, 0},
		`$\theta = 1.5$`: {12, 0, 1},
		"$i$":            {15, 0, 2}, "$j$": {15, 1, 2}, // a coloured run's second argument, and the \emph in it
		"$h$": {0, 0, 0}, // an argument that never closes is none
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("%s: argLine/idx/n %v, want %v (present %v)", k, g, w, ok)
		}
	} // A title no \maketitle sets is set nowhere, and tags no line.
	if fs := scanTeXFormulas("\\title{$q$}\n\\begin{document}\nText.\n\\end{document}\n"); len(fs) != 1 || fs[0].argLine != 0 || fs[0].argN != 0 {
		t.Errorf("a title never set: %+v", fs)
	}
}

// TestAMovingArgumentsFormulaIsLocatedOnItsArgumentsLine: a formula whose own lines hold no math node is placed by its
// pair among the nodes of its argument's line — only where that line holds one pair for each formula sharing it.
func TestAMovingArgumentsFormulaIsLocatedOnItsArgumentsLine(t *testing.T) {
	sv := synctexViewer{math: map[int][]synctexMath{6: {{2, 100, 50}, {2, 110, 50}, {2, 200, 50}, {2, 215, 50}}}}
	lf, ok, err := sv.locate(texFormula{line: 6, endLine: 6, argLine: 6, argIdx: 1, argN: 2})
	if err != nil || !ok || lf.Page != 2 || lf.SX != 200 || lf.EX != 215 || !lf.HasEnd || lf.Line != 6 {
		t.Errorf("the second of two: %+v %v %v", lf, ok, err)
	}
	sv.math[6] = sv.math[6][:3] // a node too few: a nested formula or a copy the scanner does not see
	if _, ok, _ := sv.locate(texFormula{line: 5, endLine: 5, argLine: 6, argIdx: 0, argN: 2}); ok {
		t.Error("placed on a line whose nodes are not one pair per formula")
	}
	sv.math[6] = append(sv.math[6], synctexMath{2, 300, 50}, synctexMath{2, 310, 50}, synctexMath{2, 320, 50}) // three too many: a running head's copy
	if _, ok, _ := sv.locate(texFormula{line: 5, endLine: 5, argLine: 6, argIdx: 0, argN: 2}); ok {
		t.Error("placed on a line holding more nodes than one pair per formula")
	}
	if _, ok, _ := sv.locate(texFormula{line: 5, endLine: 5}); ok {
		t.Error("a formula with no node and no argument was placed")
	}
}

// TestAMovingArgumentsLineIsJudgedOnlyForItsFormulas: a region `synctex edit` sends to the line an unlocated formula's
// argument closed on is unjudged; one sent to the line after it, or between the formula and the close, is prose and
// stays a false positive, and so does one on the page of a located formula whose window holds the line.
func TestAMovingArgumentsLineIsJudgedOnlyForItsFormulas(t *testing.T) {
	l := mathLocated{
		Formulas: []locatedFormula{{Page: 3, SX: 100, SY: 200, HasEnd: true, EPage: 3, EX: 120, EY: 200, Line: 40}},
		Lines: []scannedLines{
			{10, 10, false, 13}, // \section{$q$-…\n…\n…} closing on line 13, unlocated
			{40, 40, true, 42},  // a located caption formula on page 3 whose argument closes on 42
			{41, 41, false, 42}, // and an unlocated one beside it in that caption
		},
		Main: "main.tex",
	}
	cases := []struct {
		r        corpusRect
		back     int
		unjudged bool
		why      string
	}{
		{corpusRect{Page: 2, X0: 300, Y0: 400, X1: 320, Y1: 410}, 13, true, "the argument's closing line of an unlocated formula"},
		{corpusRect{Page: 2, X0: 300, Y0: 420, X1: 320, Y1: 430}, 14, false, "the line after the argument closed: prose"},
		{corpusRect{Page: 2, X0: 300, Y0: 440, X1: 320, Y1: 450}, 12, false, "a line between the formula and its argument's close"},
		{corpusRect{Page: 2, X0: 300, Y0: 460, X1: 320, Y1: 470}, 10, true, "the formula's own line"},
		{corpusRect{Page: 3, X0: 300, Y0: 480, X1: 320, Y1: 490}, 42, false, "a caption's line on the page its located formula is placed"},
		{corpusRect{Page: 4, X0: 300, Y0: 500, X1: 320, Y1: 510}, 42, true, "the same caption line on another page"},
	}
	regs := []corpusRect{{Page: 3, X0: 99, Y0: 192, X1: 121, Y1: 203}}
	answers := map[float64]int{}
	for _, c := range cases {
		regs = append(regs, c.r)
		answers[(c.r.Y0+c.r.Y1)/2] = c.back
	}
	sc := scoreMathRegions(l.Formulas, nil, regs)
	if err := sc.judge(l, regs, func(page int, x, y float64) (string, int, error) { return "main.tex", answers[y], nil }); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if sc.matched[i+1] != c.unjudged {
			t.Errorf("%s: unjudged %v, want %v", c.why, sc.matched[i+1], c.unjudged)
		}
	}
}

// TestADisplaysInkLeavesThePrecedingParagraphsLastLine (A2's second instrument suspicion): the words in a display's
// box that `synctex edit` sends to a line before the display's first are the paragraph line TeX packed when it read the
// display, and are not its ink; a word on the display's own lines (`\text{and}`) is. A region spanning only half of
// what is left is not whole, and one taking the prose line with the display took prose.
func TestADisplaysInkLeavesThePrecedingParagraphsLastLine(t *testing.T) {
	words := []inkWord{
		{1, 72, 100, 90, 110},   // "then", the paragraph's last line: line 19
		{1, 150, 120, 170, 130}, // the display's left half: line 20
		{1, 175, 120, 195, 130}, // "and", in the display's own lines: line 21
		{1, 200, 120, 220, 130}, // its right half: line 21
		{1, 300, 300, 320, 310}, // a word outside the box
		{1, 150, 105, 160, 105}, // a word SyncTeX names a class file's earlier line for
		{1, 165, 105, 170, 105}, // a word SyncTeX names no line for
	}
	lines := map[float64]int{105: 19, 125: 21}
	edit := func(page int, x, y float64) (string, int, error) {
		switch {
		case y == 125 && x < 172:
			return "main.tex", 20, nil
		case y == 105 && x > 150 && x < 160:
			return "amsmath.sty", 3, nil
		case y == 105 && x > 160:
			return "main.tex", 0, nil
		}
		return "main.tex", lines[y], nil
	}
	f := locatedFormula{Display: true, Page: 1, Line: 20, Box: [4]float64{70, 98, 222, 132}}
	ink, err := displayInk(words, f, "main.tex", edit)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(ink) != "[1 2 3 5 6]" {
		t.Fatalf("ink %v, want the display's three words and the two no earlier main-file line names, not the paragraph's", ink)
	}
	ink = ink[:3]
	f.Ink = ink
	score := func(r corpusRect) int { return scoreMathRegions([]locatedFormula{f}, words, []corpusRect{r}).wholeHit }
	if score(corpusRect{Page: 1, X0: 148, Y0: 118, X1: 222, Y1: 132}) != 1 {
		t.Error("the display's own region is not whole")
	}
	if score(corpusRect{Page: 1, X0: 148, Y0: 118, X1: 197, Y1: 132}) != 0 {
		t.Error("half a display scored whole")
	}
	if score(corpusRect{Page: 1, X0: 148, Y0: 118, X1: 172, Y1: 132}) != 0 {
		t.Error("a display without its \\text{and} scored whole")
	}
	if score(corpusRect{Page: 1, X0: 70, Y0: 98, X1: 222, Y1: 132}) != 0 {
		t.Error("a region taking the paragraph's last line with the display scored whole")
	}
	if _, err := displayInk(words, f, "main.tex", func(int, float64, float64) (string, int, error) { return "", 0, os.ErrNotExist }); err == nil {
		t.Error("an edit error was taken for an answer")
	}
}
