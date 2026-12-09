package cli

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nib/internal/exportdoc"
	"nib/internal/pdfops"
	"nib/internal/pptxexport"
	"nib/internal/testpdf"
)

// exportFixtureCLI is one of the export set's documents, by name.
func exportFixtureCLI(t *testing.T, name string) []byte {
	t.Helper()
	for _, f := range testpdf.ExportSet() {
		if f.Name == name {
			return f.PDF
		}
	}
	t.Fatalf("no export fixture %q", name)
	return nil
}

func texFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// facts parses one line of `--json`.
func factsFrom(t *testing.T, stdout string) exportdoc.Facts {
	t.Helper()
	var f exportdoc.Facts
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &f); err != nil {
		t.Fatalf("--json printed %q: %v", stdout, err)
	}
	return f
}

// TestNibExportRefusesByCause — D9's CLI contract: each document refusal exits 3 with its cause token on stderr, writes
// nothing, and `--json` prints the facts all the same. The stimulus is the same command on a document it accepts.
func TestNibExportRefusesByCause(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	enc, err := pdfops.Encrypt(texFixture(t), "pw")
	if err != nil {
		t.Fatal(err)
	}
	rtl := exportFixtureCLI(t, "right-to-left")
	key := "/ToUnicode 8 0 R"
	if !strings.Contains(string(rtl), key) {
		t.Fatal("setup: no /ToUnicode to blank")
	}
	unread := strings.Replace(string(rtl), key, strings.Repeat(" ", len(key)), 1)
	plain := write("plain.pdf", exportFixtureCLI(t, "covered"))
	out := filepath.Join(dir, "plain.md")
	_, code, stdout, stderr := childRun(t, nil, "export", plain, "--format", "md", "-o", out, "--json")
	if code != 0 {
		t.Fatalf("stimulus: a plain document exited %d: %s", code, stderr)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "visible heading") {
		t.Fatalf("stimulus: the plain export wrote %q (%v)", b, err)
	}
	if f := factsFrom(t, stdout); f.V != 1 || f.CoveredText == 0 {
		t.Errorf("stimulus: the plain facts = %+v", f)
	}
	for _, c := range []struct{ cause, in string }{
		{"encrypted", write("enc.pdf", enc)},
		{"no-text", write("scan.pdf", exportFixtureCLI(t, "scanned"))},
		{"unread-glyphs", write("unread.pdf", []byte(unread))},
		// A page that only draws a box is no scan (review W1): nothing to write, so `empty`, never `no-text`.
		{"empty", write("drawing.pdf", testpdf.WithContent("0 0 1 rg 100 100 200 200 re f", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))},
	} {
		t.Run(c.cause, func(t *testing.T) {
			dst := filepath.Join(dir, c.cause+".epub")
			_, code, stdout, stderr := childRun(t, nil, "export", c.in, "--format", "epub", "-o", dst, "--json")
			if code != 3 {
				t.Errorf("exit %d, want 3: %s", code, stderr)
			}
			if !strings.Contains(stderr, "export refused: "+c.cause+":") {
				t.Errorf("stderr %q does not carry the token %q", stderr, c.cause)
			}
			if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Errorf("a refusal wrote %s (%v)", dst, err)
			}
			if f := factsFrom(t, stdout); f.V != 1 {
				t.Errorf("--json on a refusal printed %+v", f)
			}
		})
	}
	// The presentation's own cap is a document refusal as the route's 422 is, never 1 (code-review v2.65.0 I3).
	t.Run("too-many-pages", func(t *testing.T) {
		dst := filepath.Join(dir, "many.pptx")
		_, code, _, stderr := childRun(t, nil, "export", write("many.pdf", testpdf.ManyPages(pptxexport.MaxSlides+1)), "--format", "pptx", "-o", dst)
		if code != 3 || !strings.Contains(stderr, "export refused: too-many-pages:") {
			t.Errorf("exit %d, %q; want 3 and the token too-many-pages", code, stderr)
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Errorf("a refusal wrote %s (%v)", dst, err)
		}
	})
}

// TestNibExportSaysAFormulaFellToItsText — D9's `degraded`: with no pdftocairo on the child's PATH every formula of the
// TeX fixture is written as its text (cause no-tool), counted, and the export exits 0; `--strict` refuses it (3, the
// token `degraded`, nothing written). md asks for no pictures, so its formulas are not-asked and never degraded.
func TestNibExportSaysAFormulaFellToItsText(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "tex.pdf")
	if err := os.WriteFile(in, texFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "t.epub")
	_, code, stdout, stderr := childRun(t, nil, "export", in, "--format", "epub", "-o", out, "--json")
	if code != 0 {
		t.Fatalf("no tool: exit %d: %s", code, stderr)
	}
	f := factsFrom(t, stdout)
	if f.FormulasNoTool != 8 || f.FormulasDegraded != 8 || f.FormulasPicture != 0 {
		t.Errorf("no tool: facts %+v, want 8 formulas no-tool and degraded", f)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("a degraded export wrote nothing: %v", err)
	}
	strictOut := filepath.Join(dir, "s.epub")
	_, code, _, stderr = childRun(t, nil, "export", in, "--format", "epub", "-o", strictOut, "--strict")
	if code != 3 || !strings.Contains(stderr, "export refused: degraded:") {
		t.Errorf("--strict: exit %d %q, want 3 and the token degraded", code, stderr)
	}
	if _, err := os.Stat(strictOut); !os.IsNotExist(err) {
		t.Errorf("--strict wrote %s (%v)", strictOut, err)
	}
	_, code, stdout, stderr = childRun(t, nil, "export", in, "--format", "md", "-o", filepath.Join(dir, "t.md"), "--json", "--strict")
	if code != 0 {
		t.Fatalf("md --strict: exit %d: %s", code, stderr)
	}
	if f := factsFrom(t, stdout); f.FormulasNotAsked != 8 || f.FormulasDegraded != 0 {
		t.Errorf("md: facts %+v, want 8 not-asked and none degraded", f)
	}
	if !pdfops.PdftocairoAvailable() {
		t.Log("NOT RUN: the pictures half — pdftocairo (poppler) is not installed here")
		return
	}
	_, code, stdout, stderr = childRun(t, []string{"PATH=" + os.Getenv("PATH")}, "export", in, "--format", "epub", "-o", filepath.Join(dir, "p.epub"), "--json", "--strict")
	if code != 0 {
		t.Fatalf("with the tool: exit %d: %s", code, stderr)
	}
	if f := factsFrom(t, stdout); f.FormulasPicture != 8 || f.FormulasDegraded != 0 {
		t.Errorf("with the tool: facts %+v, want 8 pictures", f)
	}
}

// TestNibExportRefusesItsUsageErrors: --json beside -o - (stdout is the file, ADR-225's pattern), an unknown format, and
// an output that names its own input (the export is not a PDF) are exit 1 and write nothing.
func TestNibExportRefusesItsUsageErrors(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "plain.pdf")
	if err := os.WriteFile(in, exportFixtureCLI(t, "covered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, code, stdout, stderr := childRun(t, nil, "export", in, "--format", "txt", "-o", "-"); code != 0 || !strings.Contains(stdout, "visible heading") {
		t.Fatalf("stimulus: -o - = %d %q %s", code, stdout, stderr)
	}
	for name, args := range map[string][]string{
		"json-to-stdout": {"export", in, "--format", "txt", "-o", "-", "--json"},
		"unknown-format": {"export", in, "--format", "rtf", "-o", filepath.Join(dir, "x.rtf")},
		"over-its-input": {"export", in, "--format", "txt", "-o", in},
		"no-format":      {"export", in, "-o", filepath.Join(dir, "x.txt")},
		// A write that fails prints no report: --json's facts describe a file that exists (review I4).
		"unwritable": {"export", in, "--format", "txt", "-o", filepath.Join(dir, "no", "such", "dir", "x.txt"), "--json"},
	} {
		_, code, stdout, stderr := childRun(t, nil, args...)
		if code != 1 || stdout != "" {
			t.Errorf("%s: exit %d stdout %q (%s), want 1 and nothing", name, code, stdout, stderr)
		}
	}
	// No -o: the usage error names an output FILE, never "the output PDF" — export writes none (review I8).
	if _, code, _, stderr := childRun(t, nil, "export", in, "--format", "txt"); code != 1 || !strings.Contains(stderr, "(the output file)") {
		t.Errorf("no -o: exit %d, stderr %q, want 1 naming the output file", code, stderr)
	}
	if b, _ := os.ReadFile(in); string(b) != string(exportFixtureCLI(t, "covered")) {
		t.Error("the input was written over")
	}
}

// TestTheMachineReadableDocNamesEveryExportKey: a program reads each facts key's meaning from the CLI doc, so a key the doc
// does not name is one no program can rely on.
func TestTheMachineReadableDocNamesEveryExportKey(t *testing.T) {
	doc, err := os.ReadFile("../../docs/cli-machine-readable.md")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(exportdoc.FactsOf(exportdoc.Result{}.Report, false, 0))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || len(m) < 30 {
		t.Fatalf("stimulus: the facts have %d keys (%v)", len(m), err)
	}
	for k := range m {
		if !strings.Contains(string(doc), "`"+k+"`") {
			t.Errorf("docs/cli-machine-readable.md does not name the export key `%s`", k)
		}
	}
	for _, tok := range []string{"encrypted", "no-text", "unread-glyphs", "empty", "degraded"} {
		if !strings.Contains(string(doc), "- `"+tok+"` — ") {
			t.Errorf("the doc lists no refusal token `%s`", tok)
		}
	}
}

// TestNibExportTakesATitleAnAuthorAndACover (/pending 1015, 1016): the three flags reach the EPUB's package; --cover on
// any other format, and a cover that is no picture, are usage errors (exit 1) that write nothing.
func TestNibExportTakesATitleAnAuthorAndACover(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "plain.pdf")
	if err := os.WriteFile(in, exportFixtureCLI(t, "covered"), 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 3, 4))); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(dir, "cover.png")
	notPic := filepath.Join(dir, "cover.txt")
	if os.WriteFile(cover, b.Bytes(), 0o600) != nil || os.WriteFile(notPic, []byte("not a picture"), 0o600) != nil {
		t.Fatal("setup")
	}
	out := filepath.Join(dir, "book.epub")
	if _, code, _, stderr := childRun(t, nil, "export", in, "--format", "epub", "-o", out, "--title", "Book One", "--author", "Ann Lee", "--cover", cover); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	pkg, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	var opf string
	for _, f := range zr.File {
		if f.Name == "OEBPS/content.opf" {
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			rc.Close()
			opf = string(raw)
		}
	}
	for _, want := range []string{"<dc:title>Book One</dc:title>", "<dc:creator>Ann Lee</dc:creator>", `properties="cover-image"`} {
		if !strings.Contains(opf, want) {
			t.Errorf("%s missing from the package:\n%s", want, opf)
		}
	}
	for name, args := range map[string][]string{
		"cover-not-epub":  {"export", in, "--format", "docx", "-o", filepath.Join(dir, "x.docx"), "--cover", cover},
		"cover-not-image": {"export", in, "--format", "epub", "-o", filepath.Join(dir, "y.epub"), "--cover", notPic},
		"cover-missing":   {"export", in, "--format", "epub", "-o", filepath.Join(dir, "z.epub"), "--cover", filepath.Join(dir, "none.png")},
	} {
		_, code, _, stderr := childRun(t, nil, args...)
		if code != 1 || !strings.Contains(stderr, "--cover") {
			t.Errorf("%s: exit %d %q, want 1 naming --cover", name, code, stderr)
		}
	}
	for _, f := range []string{"x.docx", "y.epub", "z.epub"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("a refused cover wrote %s", f)
		}
	}
}
