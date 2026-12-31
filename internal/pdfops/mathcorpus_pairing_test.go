package pdfops

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The held-out sources' own constructs (/pending 1014), each of which used to lose the whole source: a formula inside a
// text box inside maths, a display opened and closed by the source's own macros, a macro that is a display, a definition
// holding maths, and the pictures.
const pairingSample = `\newcommand{\be}{\begin{equation}}
\newcommand{\ee}{\end{equation}}
\newcommand{\bea}{\begin{equation} \begin{aligned} }
\newcommand{\eea}{\end{aligned}\end{equation} }
\newcommand{\Wdef}{\begin{equation} w \end{equation}}
\def\beep{not maths}
\begin{document}
$a = \text{the $b$-th \emph{one}}\\ c$ then $d$.
\be e \ee and \bea f \eea \beep{} \Wdef.
\begin{equation} g \ee
\renewcommand\qedsymbol{\begin{math}q\end{math}}
\begin{tikzpicture}
\node at (0,0) {$x$};
\end{tikzpicture}
\[ \begin{tikzcd} A \arrow[r, "$y$"] & B \end{tikzcd} \]
\xymatrix@C=1em{ A \ar[r]
 & \txt{$z$} }
$h$
\end{document}
`

func TestTheScannerReadsAMacrosDisplayABoxedFormulaAndPastAPicture(t *testing.T) {
	fs, ds := scanTeX(pairingSample)
	var got []string
	for _, f := range fs {
		k := "i:"
		if f.display {
			k = "D:"
		}
		got = append(got, k+f.text)
	}
	want := []string{`i:$a = \text{the $b$-th \emph{one}}\\ c$`, `i:$d$`, `D:\be e \ee`, `D:\bea f \eea`, `D:\Wdef`, `D:\begin{equation} g \ee`,
		`D:\[ \begin{tikzcd} A \arrow[r, "$y$"] & B \end{tikzcd} \]`, `i:$h$`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("scanned\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if want := []texLines{{12, 14}, {16, 17}, {15, 15}}; len(ds) != 3 || ds[0] != want[0] || ds[1] != want[1] || ds[2] != want[2] {
		t.Errorf("diagrams on lines %v, want %v", ds, want)
	}
}

// Maths TeX set that the scanner did not see is counted, and only that: a node on a scanned formula's line, on the line
// a moving argument closed, or in a picture is accounted for.
func TestMathsTheScannerDidNotSeeIsCounted(t *testing.T) {
	two := []synctexMath{{}, {}}
	nodes := map[int][]synctexMath{3: two, 7: two, 12: two, 20: two, 21: append(two, two...)}
	lines := []scannedLines{{Line: 2, EndLine: 4, Located: true}, {Line: 6, EndLine: 6, ArgLine: 7}}
	if n := unscannedMaths(nodes, lines, []texLines{{10, 13}}); n != 3 {
		t.Errorf("%d formulas unscanned, want the 3 on lines 20 and 21", n)
	}
	if n := unscannedMaths(nodes, append(lines, scannedLines{Line: 20, EndLine: 21}), []texLines{{10, 13}}); n != 0 {
		t.Errorf("%d formulas unscanned with every line held, want 0", n)
	}
	base := mathCorpusTotals{located: 400, scannedScored: 400, wholeN: 400, wholeHit: 390, regions: 400, falsePos: 4}
	base.unscanned = 44 // 44 of 444: under the ceiling
	if v, why := base.verdict(); v != "go" {
		t.Errorf("44 of 444 unscanned reads %s (%s)", v, why)
	}
	base.unscanned = 45
	if v, why := base.verdict(); v != "insufficient" || !strings.Contains(why, "not scanned") {
		t.Errorf("45 of 445 unscanned reads %s (%s)", v, why)
	}
}

// A region sent back to a picture's lines is that picture's label: apart from the false positives and from their
// denominator. The same region with no picture there stays false.
func TestADiagramsLabelIsCountedApart(t *testing.T) {
	regs := []corpusRect{{Page: 1, X0: 10, Y0: 10, X1: 20, Y1: 20}}
	edit := func(int, float64, float64) (string, int, error) { return "main.tex", 12, nil }
	for _, c := range []struct {
		ds            []texLines
		diagram, isFP int
	}{{[]texLines{{10, 13}}, 1, 0}, {[]texLines{{13, 15}}, 0, 1}} {
		sc := scoreMathRegions(nil, nil, regs)
		if err := sc.judge(mathLocated{Main: "main.tex", Diagrams: c.ds}, regs, edit); err != nil {
			t.Fatal(err)
		}
		if sc.diagram != c.diagram || sc.falsePos != c.isFP {
			t.Errorf("pictures on %v: diagram %d false %d, want %d and %d", c.ds, sc.diagram, sc.falsePos, c.diagram, c.isFP)
		}
	}
	if n := (mathCorpusTotals{regions: 10, unjudged: 2, diagram: 3}).judged(); n != 5 {
		t.Errorf("%d regions judged of 10 with 2 unjudged and 3 labels, want 5", n)
	}
}

// One formula pandoc drops, or sets as two paragraphs, costs its own reference and no other's.
func TestAReferenceIsReadBackByItsFormulasName(t *testing.T) {
	page := "<p>NIBREFERENCE0</p>\n<p>one</p>\n<p>NIBREFERENCE2</p>\n<p>three</p>\n<p>more</p>\n<p>NIBREFERENCE9</p><p>none</p>"
	got := refParagraphs(page, 4)
	if !strings.Contains(got[0], "one") || strings.Contains(got[0], "three") || got[1] != "" || !strings.Contains(got[2], "more") || got[3] != "" {
		t.Errorf("read back %q", got)
	}
}

// A page's own SyncTeX file holds every input, its own sheet whole, and no other page's.
func TestASyncTeXFileIsCutIntoItsPages(t *testing.T) {
	dir := t.TempDir()
	src := "SyncTeX Version:1\nInput:1:/a/main.tex\nContent:\n!10\n{1\n[1,2:3,4\nInput:5:/a/in.tex\n]\n!20\n}1\nInput:7:/a/late.sty\n!30\n{12\nx1,9:5,6\n}12\nPostamble:\nCount:9\n"
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(src))
	z.Close()
	in := filepath.Join(dir, "a.synctex.gz")
	if err := os.WriteFile(in, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := splitSynctex(in, dir); err != nil {
		t.Fatal(err)
	}
	for p, w := range map[string][2]string{"1": {"{1\n[1,2:3,4\n]\n!20\n}1\n", "x1,9"}, "12": {"{12\nx1,9:5,6\n}12\n", "[1,2"}} {
		got, err := os.ReadFile(filepath.Join(dir, p+".synctex"))
		if err != nil {
			t.Fatal(err)
		}
		s := string(got)
		if !strings.Contains(s, w[0]) || strings.Contains(s, w[1]) || !strings.Contains(s, "main.tex") || !strings.Contains(s, "Input:7") || !strings.Contains(s, "in.tex") || !strings.HasSuffix(s, "Postamble:\nCount:9\n") {
			t.Errorf("page %s reads %q", p, s)
		}
	}
	if err := os.WriteFile(in, []byte("no gzip"), 0o600); err != nil || splitSynctex(in, dir) == nil {
		t.Error("a file that is no SyncTeX file was cut")
	}
}
