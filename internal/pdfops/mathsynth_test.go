package pdfops

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMathCorpusSynthetic writes the synthetic corpus (PLAN-pdf-maths P03.S01 T06, D10: "the synthetic corpus localises
// failures and decides nothing"): for each arXiv source on the list, its own preamble and then every formula its
// scanner finds, one to a page, as a single .tex the list names as a `file:` source. Its line is printed; the list is
// the user's to extend, never written here. Run with NIB_MATHCORPUS_SYNTH=<an output directory outside the repository>.
//
// A `file:` source is scored like any other and REPORTED APART: TestMathCorpus's parser verdict reads arXiv sources only.
func TestMathCorpusSynthetic(t *testing.T) {
	out := os.Getenv("NIB_MATHCORPUS_SYNTH")
	list := os.Getenv("NIB_MATHCORPUS_LIST")
	if out == "" || list == "" {
		t.Skip("NIB_MATHCORPUS_SYNTH and NIB_MATHCORPUS_LIST not set: this writes the synthetic corpus")
	}
	if abs, err := filepath.Abs(out); err != nil || strings.HasPrefix(abs, mustAbs(t, "../..")+string(filepath.Separator)) {
		t.Fatalf("refusing an output directory inside the repository: %s", out)
	}
	dir := os.Getenv("NIB_MATHCORPUS_DIR")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), "nib", "maths-corpus", "arxiv")
	}
	raw, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	sources, _, _ := parseMathCorpusList(string(raw))
	if err := os.MkdirAll(out, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, s := range sources {
		if s.origin != "arxiv" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "src", s.ref+".src"))
		if err != nil {
			t.Logf("%s: not fetched: %v", s.id, err)
			continue
		}
		if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != s.sha256 {
			t.Logf("%s: not the pinned bytes", s.id)
			continue
		}
		tex, n, err := synthesise(data)
		if err != nil {
			t.Logf("%s: %v", s.id, err)
			continue
		}
		file := filepath.Join(out, s.ref+"-synthetic.tex")
		if err := writeThenRename(file, []byte(tex)); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256([]byte(tex))
		fmt.Printf("file:%s sha256=%s licence=%s\t# synthetic: %s, %d formulas\n", file, hex.EncodeToString(h[:]), s.licence, s.id, n)
	}
}

// synthesise is one source's synthetic document: its preamble, then each scanned formula on a page of its own. A
// formula from the title or a moving argument is set as it is, in the body: what is measured is the formula, not its
// place.
func synthesise(data []byte) (string, int, error) {
	work, err := os.MkdirTemp("", "mathsynth-")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(work)
	main, err := unpackMathSource(data, work)
	if err != nil {
		return "", 0, fmt.Errorf("not one .tex: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(work, main))
	if err != nil {
		return "", 0, err
	}
	s := string(src)
	fs := scanTeXFormulas(s)
	doc, err := formulaDocument(s, fs, "\n\\clearpage\n")
	return doc, len(fs), err
}

func mustAbs(t *testing.T, p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestASyntheticDocumentIsThePreambleAndOneFormulaAPage — the generator on a source built here.
func TestASyntheticDocumentIsThePreambleAndOneFormulaAPage(t *testing.T) {
	src := "\\documentclass{article}\n\\newcommand{\\R}{\\mathbb{R}}\n\\begin{document}\nLet $x\\in\\R$ and\n\\[ a^2+b^2 \\]\nend.\n\\end{document}\n"
	got, n, err := synthesise([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := "\\documentclass{article}\n\\newcommand{\\R}{\\mathbb{R}}\n\\begin{document}\n$x\\in\\R$\n\\clearpage\n\\[ a^2+b^2 \\]\n\\end{document}\n"
	if n != 2 || got != want {
		t.Errorf("%d formulas:\n%s\nwant\n%s", n, got, want)
	}
}
