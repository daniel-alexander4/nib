package cli

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math/big"
	"nib/internal/testtool"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfops"
	"nib/internal/sign"
	"nib/internal/testpdf"
	"nib/internal/uacheck"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// writePDF writes a one-page test PDF into dir and returns its path.
func writePDF(t *testing.T, dir, name string, pages ...string) string {
	t.Helper()
	if len(pages) == 0 {
		pages = []string{"x"}
	}
	data, err := testpdf.Text(pages...)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readPDF(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRotate(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdRotate([]string{in, "-o", out, "--deg", "90"}); code != 0 {
		t.Fatalf("rotate exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("rotated output invalid: %v", err)
	}
	if code := cmdRotate([]string{in, "-o", out, "--deg", "45"}); code != 1 {
		t.Errorf("rotate --deg 45 exit = %d, want 1 (not a multiple of 90)", code)
	}
}

func TestPagesKeepRemove(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b", "c", "d")
	keep := filepath.Join(dir, "keep.pdf")
	if code := cmdPages([]string{in, "-o", keep, "--keep", "1-2"}); code != 0 {
		t.Fatalf("pages --keep exit = %d, want 0", code)
	}
	if n, _ := pdfops.PageCount(readPDF(t, keep)); n != 2 {
		t.Errorf("--keep 1-2 → %d pages, want 2", n)
	}
	rem := filepath.Join(dir, "rem.pdf")
	if code := cmdPages([]string{in, "-o", rem, "--remove", "1,2"}); code != 0 {
		t.Fatalf("pages --remove exit = %d, want 0", code)
	}
	if n, _ := pdfops.PageCount(readPDF(t, rem)); n != 2 {
		t.Errorf("--remove 1,2 of 4 → %d pages, want 2", n)
	}
	if code := cmdPages([]string{in, "-o", rem}); code != 1 {
		t.Errorf("pages with neither flag exit = %d, want 1", code)
	}
	if code := cmdPages([]string{in, "-o", rem, "--keep", "1", "--remove", "2"}); code != 1 {
		t.Errorf("pages with both flags exit = %d, want 1", code)
	}
}

func TestSplit(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b", "c", "d", "e")

	od := filepath.Join(dir, "every")
	if code := cmdSplit([]string{in, "--out-dir", od, "--every", "2"}); code != 0 {
		t.Fatalf("split --every exit = %d, want 0", code)
	}
	if got := countPDFs(t, od); got != 3 { // 1-2, 3-4, 5
		t.Errorf("--every 2 of 5 → %d files, want 3", got)
	}

	od2 := filepath.Join(dir, "ranges")
	if code := cmdSplit([]string{in, "--out-dir", od2, "--ranges", "1-2,3-5"}); code != 0 {
		t.Fatalf("split --ranges exit = %d, want 0", code)
	}
	if got := countPDFs(t, od2); got != 2 {
		t.Errorf("--ranges → %d files, want 2", got)
	}

	if code := cmdSplit([]string{in, "--out-dir", od2}); code != 1 {
		t.Errorf("split with no mode exit = %d, want 1", code)
	}
	if code := cmdSplit([]string{in, "--out-dir", od2, "--every", "2", "--bookmarks"}); code != 1 {
		t.Errorf("split with two modes exit = %d, want 1", code)
	}
	if code := cmdSplit([]string{in, "--every", "2"}); code != 1 {
		t.Errorf("split without --out-dir exit = %d, want 1", code)
	}
}

func countPDFs(t *testing.T, dir string) int {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range ents {
		if filepath.Ext(e.Name()) == ".pdf" {
			n++
		}
	}
	return n
}

// encryptPDF builds an AES-encrypted copy of pdf via pdfcpu (the fixture for the
// decrypt tests), mirroring pdfops/decrypt_test.go.
func encryptPDF(t *testing.T, pdf []byte, userPW, ownerPW string) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(pdf), &out, model.NewAESConfiguration(userPW, ownerPW, 256)); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDecrypt(t *testing.T) {
	dir := t.TempDir()
	plain := readPDF(t, writePDF(t, dir, "plain.pdf", "a", "b", "c"))

	// Open-password protected → unlock with the right password from a file.
	enc := filepath.Join(dir, "enc.pdf")
	mustWrite(t, enc, encryptPDF(t, plain, "open123", "owner456"))
	pwf := filepath.Join(dir, "pw.txt")
	mustWrite(t, pwf, []byte("open123\n"))
	out := filepath.Join(dir, "out.pdf")
	if code := cmdDecrypt([]string{enc, "-o", out, "--password-file", pwf}); code != 0 {
		t.Fatalf("decrypt with correct password exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("decrypted output invalid: %v", err)
	}

	// Wrong password → exit 1.
	bad := filepath.Join(dir, "bad.txt")
	mustWrite(t, bad, []byte("nope"))
	if code := cmdDecrypt([]string{enc, "-o", out, "--password-file", bad}); code != 1 {
		t.Errorf("decrypt with wrong password exit = %d, want 1", code)
	}

	// Already-plain PDF → pass through unchanged, exit 0 (batch-idempotent).
	pin := writePDF(t, dir, "p2.pdf", "x")
	pout := filepath.Join(dir, "p2out.pdf")
	if code := cmdDecrypt([]string{pin, "-o", pout}); code != 0 {
		t.Fatalf("decrypt of a plain PDF exit = %d, want 0 (idempotent pass-through)", code)
	}
	if err := pdfops.Validate(readPDF(t, pout)); err != nil {
		t.Fatalf("passed-through output invalid: %v", err)
	}

	// Owner-only restrictions drop with an empty password (no --password-file).
	owner := filepath.Join(dir, "owner.pdf")
	mustWrite(t, owner, encryptPDF(t, plain, "", "owner456"))
	oout := filepath.Join(dir, "oout.pdf")
	if code := cmdDecrypt([]string{owner, "-o", oout}); code != 0 {
		t.Fatalf("decrypt owner-only (empty password) exit = %d, want 0", code)
	}
}

func TestEncrypt(t *testing.T) {
	dir := t.TempDir()
	plain := writePDF(t, dir, "plain.pdf", "a", "b", "c")
	pwf := filepath.Join(dir, "pw.txt")
	mustWrite(t, pwf, []byte("secret123\n"))

	// Encrypt → the output needs the password; RemovePassword with it round-trips
	// to a valid plain PDF.
	out := filepath.Join(dir, "enc.pdf")
	if code := cmdEncrypt([]string{plain, "-o", out, "--password-file", pwf}); code != 0 {
		t.Fatalf("encrypt exit = %d, want 0", code)
	}
	enc := readPDF(t, out)
	if err := pdfops.Validate(enc); err == nil {
		t.Fatal("encrypted output validated without a password — encryption did not take")
	}
	back, err := pdfops.RemovePassword(enc, "secret123")
	if err != nil {
		t.Fatalf("round-trip RemovePassword: %v", err)
	}
	if err := pdfops.Validate(back); err != nil {
		t.Fatalf("round-tripped output invalid: %v", err)
	}

	// No password supplied → exit 1 (encrypt requires one, unlike decrypt).
	if code := cmdEncrypt([]string{plain, "-o", filepath.Join(dir, "x.pdf")}); code != 1 {
		t.Errorf("encrypt with no password exit = %d, want 1", code)
	}
}

func TestNup(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b", "c", "d")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdNup([]string{in, "-o", out, "--n", "2"}); code != 0 {
		t.Fatalf("nup exit = %d, want 0", code)
	}
	if n, _ := pdfops.PageCount(readPDF(t, out)); n != 2 { // 4 pages 2-up → 2 sheets
		t.Errorf("4-page 2-up → %d sheets, want 2", n)
	}
	if code := cmdNup([]string{in, "-o", out}); code != 1 { // missing --n
		t.Errorf("nup without --n exit = %d, want 1", code)
	}
}

func TestNormalize(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b", "c")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdNormalize([]string{in, "-o", out}); code != 0 {
		t.Fatalf("normalize exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("normalized output invalid: %v", err)
	}
	if n, _ := pdfops.PageCount(readPDF(t, out)); n != 3 {
		t.Errorf("normalize changed page count → %d, want 3", n)
	}
}

func TestPagenum(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdPagenum([]string{in, "-o", out, "--prefix", "ABC", "--pad", "4"}); code != 0 {
		t.Fatalf("pagenum exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("page-numbered output invalid: %v", err)
	}
}

func TestPagelabels(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b", "c", "d") // 4 pages
	out := filepath.Join(dir, "out.pdf")
	if code := cmdPagelabels([]string{in, "-o", out, "--range", "1:roman-lower", "--range", "3:decimal:1:A-"}); code != 0 {
		t.Fatalf("pagelabels exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("page-labelled output invalid: %v", err)
	}
}

func TestPagelabelsBadArgs(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf", "a", "b")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdPagelabels([]string{in, "-o", out}); code == 0 {
		t.Fatal("expected nonzero exit with no --range")
	}
	if code := cmdPagelabels([]string{in, "-o", out, "--range", "1"}); code == 0 {
		t.Fatal("expected nonzero exit for a malformed --range (missing style)")
	}
}

// fillTestForm writes a fillable form (one text field "fullName") into dir.
func fillTestForm(t *testing.T, dir string) string {
	t.Helper()
	base, err := testpdf.Text("x")
	if err != nil {
		t.Fatal(err)
	}
	form, err := pdfops.AuthorForm(base, []pdfops.FormField{
		{Page: 1, Rect: [4]float64{50, 50, 250, 70}, Kind: "text", Name: "fullName"},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "form.pdf")
	if err := os.WriteFile(p, form, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFill(t *testing.T) {
	dir := t.TempDir()
	formPath := fillTestForm(t, dir)

	// single JSON fill → one PDF
	jsonPath := filepath.Join(dir, "d.json")
	if err := os.WriteFile(jsonPath, []byte(`{"forms":[{"textfield":[{"name":"fullName","value":"Jane"}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.pdf")
	if code := cmdFill([]string{formPath, "--data", jsonPath, "-o", out}); code != 0 {
		t.Fatalf("json fill exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("filled output invalid: %v", err)
	}

	// CSV mail-merge → one PDF per row
	csvPath := filepath.Join(dir, "d.csv")
	if err := os.WriteFile(csvPath, []byte("fullName\nJane\nJohn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	od := filepath.Join(dir, "merged")
	if code := cmdFill([]string{formPath, "--data", csvPath, "--out-dir", od}); code != 0 {
		t.Fatalf("csv mail-merge exit = %d, want 0", code)
	}
	if n := countPDFs(t, od); n != 2 {
		t.Fatalf("mail-merge wrote %d files, want 2", n)
	}
}

func TestFillBadModes(t *testing.T) {
	dir := t.TempDir()
	formPath := fillTestForm(t, dir)
	csvPath := filepath.Join(dir, "d.csv")
	_ = os.WriteFile(csvPath, []byte("fullName\nJane\n"), 0o644)
	jsonPath := filepath.Join(dir, "d.json")
	_ = os.WriteFile(jsonPath, []byte(`{"forms":[{}]}`), 0o644)

	if code := cmdFill([]string{formPath, "--data", csvPath, "-o", filepath.Join(dir, "o.pdf")}); code == 0 {
		t.Error("CSV with -o should fail (mail-merge writes many files)")
	}
	if code := cmdFill([]string{formPath, "--data", jsonPath, "--out-dir", dir}); code == 0 {
		t.Error("JSON with --out-dir should fail")
	}
	if code := cmdFill([]string{formPath}); code == 0 {
		t.Error("missing --data should fail")
	}
}

// TestPDFA: `nib pdfa` refuses a non-embedded-font document (exit 1) and converts
// a fontless image PDF to a valid PDF/A candidate carrying the identifier.
func TestPDFA(t *testing.T) {
	dir := t.TempDir()

	// testpdf.Text uses the standard-14 Courier (not embedded) → refused.
	textPDF, err := testpdf.Text("hi")
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "text.pdf")
	mustWrite(t, bad, textPDF)
	if code := cmdPDFA([]string{bad, "-o", filepath.Join(dir, "bad-out.pdf")}); code != 1 {
		t.Fatalf("pdfa on a non-embedded-font PDF exit = %d, want 1", code)
	}

	// An image-only PDF has no fonts → converts.
	imgPDF, err := pdfops.ImagesToPDF([]pdfops.RasterPage{{Image: cliTinyPNG(t), W: 200, H: 200}})
	if err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "img.pdf")
	mustWrite(t, img, imgPDF)
	out := filepath.Join(dir, "img-pdfa.pdf")
	if code := cmdPDFA([]string{img, "-o", out}); code != 0 {
		t.Fatalf("pdfa on an image PDF exit = %d, want 0", code)
	}
	got := readPDF(t, out)
	if err := pdfops.Validate(got); err != nil {
		t.Fatalf("PDF/A output invalid: %v", err)
	}
	if !bytes.Contains(got, []byte("pdfaid:part")) {
		t.Error("PDF/A output missing the pdfaid identifier")
	}
}

// cliTinyPNG encodes a small blank image for the fontless PDF/A test.
func cliTinyPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestExportXFDFAndFill round-trips through the CLI: fill a form from an XFDF
// record, then export the filled form's data back out as XFDF.
func TestExportXFDFAndFill(t *testing.T) {
	dir := t.TempDir()
	formPath := fillTestForm(t, dir)

	xfdfPath := filepath.Join(dir, "d.xfdf")
	if err := os.WriteFile(xfdfPath, []byte(`<xfdf xmlns="http://ns.adobe.com/xfdf/"><fields><field name="fullName"><value>Grace</value></field></fields></xfdf>`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "filled.pdf")
	if code := cmdFill([]string{formPath, "--data", xfdfPath, "-o", out}); code != 0 {
		t.Fatalf("xfdf fill exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("filled output invalid: %v", err)
	}

	xout := filepath.Join(dir, "exported.xfdf")
	if code := cmdExportXFDF([]string{out, "-o", xout}); code != 0 {
		t.Fatalf("export-xfdf exit = %d, want 0", code)
	}
	data, err := os.ReadFile(xout)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Grace") {
		t.Fatalf("exported XFDF missing value:\n%s", data)
	}
}

// TestContinuousPagenum threads ONE Bates counter across a file set: file 1's
// pages number from --start, file 2 continues where file 1 ended, and --total's
// "of N" is the set's grand total — not each file's. Covers both output modes,
// the start clamp, and the mode guards.
func TestContinuousPagenum(t *testing.T) {
	dir := t.TempDir()
	a := writePDF(t, dir, "a.pdf", "alpha", "beta", "gamma") // 3 pages
	b := writePDF(t, dir, "b.pdf", "delta", "epsilon")       // 2 pages

	// --out-dir: copies numbered as one 1..5 run, "of 5" on every page.
	od := filepath.Join(dir, "stamped")
	if code := cmdPagenum([]string{a, b, "--continuous", "--out-dir", od, "--prefix", "BATES", "--pad", "4", "--total"}); code != 0 {
		t.Fatalf("continuous --out-dir exit = %d, want 0", code)
	}
	if got := countPDFs(t, od); got != 2 {
		t.Fatalf("continuous --out-dir → %d files, want 2", got)
	}
	for _, name := range []string{"a.pdf", "b.pdf"} {
		if err := pdfops.Validate(readPDF(t, filepath.Join(od, name))); err != nil {
			t.Fatalf("%s invalid: %v", name, err)
		}
	}
	// Strong check (pdftotext-gated): the counter threads across the boundary.
	if _, err := exec.LookPath("pdftotext"); err == nil {
		atxt := pdfText(t, filepath.Join(od, "a.pdf"))
		btxt := pdfText(t, filepath.Join(od, "b.pdf"))
		for _, want := range []string{"BATES0001", "BATES0002", "BATES0003", "of 5"} {
			if !strings.Contains(atxt, want) {
				t.Errorf("file a missing %q\n--- pdftotext gave ---\n%s", want, atxt)
			}
		}
		for _, want := range []string{"BATES0004", "BATES0005", "of 5"} {
			if !strings.Contains(btxt, want) {
				t.Errorf("file b missing %q\n--- pdftotext gave ---\n%s", want, btxt)
			}
		}
	}

	// -w rewrites each file in place, same continuous sequence.
	a2 := writePDF(t, dir, "a2.pdf", "alpha", "beta", "gamma")
	b2 := writePDF(t, dir, "b2.pdf", "delta", "epsilon")
	if code := cmdPagenum([]string{a2, b2, "--continuous", "-w", "--prefix", "X"}); code != 0 {
		t.Fatalf("continuous -w exit = %d, want 0", code)
	}
	if _, err := exec.LookPath("pdftotext"); err == nil {
		if txt := pdfText(t, b2); !strings.Contains(txt, "X4") || !strings.Contains(txt, "X5") {
			t.Errorf("in-place file b2 should continue at X4/X5, got:\n%s", txt)
		}
	}

	// --start ≤ 0 clamps to 1 (clamp must live in the continuous path, so the
	// threaded offset agrees): file b still starts at 4, no duplicate.
	od0 := filepath.Join(dir, "start0")
	if code := cmdPagenum([]string{a, b, "--continuous", "--out-dir", od0, "--prefix", "Z", "--start", "0"}); code != 0 {
		t.Fatalf("continuous --start 0 exit = %d, want 0", code)
	}
	if _, err := exec.LookPath("pdftotext"); err == nil {
		if txt := pdfText(t, filepath.Join(od0, "b.pdf")); !strings.Contains(txt, "Z4") || !strings.Contains(txt, "Z5") {
			t.Errorf("--start 0 should clamp to 1 and thread to Z4/Z5, got:\n%s", txt)
		}
	}

	// Mode guards: -o rejected; neither/both of -w and --out-dir rejected; stdin rejected.
	if code := cmdPagenum([]string{a, "--continuous", "-o", filepath.Join(dir, "x.pdf")}); code != 1 {
		t.Errorf("continuous with -o exit = %d, want 1", code)
	}
	if code := cmdPagenum([]string{a, b, "--continuous"}); code != 1 {
		t.Errorf("continuous with no output mode exit = %d, want 1", code)
	}
	if code := cmdPagenum([]string{a, b, "--continuous", "-w", "--out-dir", od}); code != 1 {
		t.Errorf("continuous with both -w and --out-dir exit = %d, want 1", code)
	}
	if code := cmdPagenum([]string{"-", "--continuous", "--out-dir", od}); code != 1 {
		t.Errorf("continuous with stdin exit = %d, want 1", code)
	}
}

// pdfText extracts a PDF's text via poppler's pdftotext, for asserting on stamped
// content. Callers gate on exec.LookPath("pdftotext") and skip when it's absent.
func pdfText(t *testing.T, path string) string {
	t.Helper()
	out, err := testtool.Command(t, "pdftotext", "-enc", "UTF-8", path, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext %s: %v", path, err)
	}
	return string(out)
}

// captureStdout runs fn with os.Stdout redirected to a temp file and returns what
// it printed plus the exit code — for asserting the report/list commands' output.
func captureStdout(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "out-*")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = f
	code := fn()
	os.Stdout = old
	f.Close()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b), code
}

func TestAttachments(t *testing.T) {
	dir := t.TempDir()
	base := readPDF(t, writePDF(t, dir, "base.pdf", "a", "b"))
	withAtt, err := pdfops.AddAttachment(base, "notes.txt", []byte("hello attached"))
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "withatt.pdf")
	mustWrite(t, in, withAtt)

	if out, code := captureStdout(t, func() int { return cmdAttachments([]string{in}) }); code != 0 || !strings.Contains(out, "notes.txt") {
		t.Fatalf("attachments list: code=%d out=%q, want 0 + notes.txt", code, out)
	}
	if out, code := captureStdout(t, func() int { return cmdAttachments([]string{in, "--json"}) }); code != 0 || !strings.Contains(out, `"name":"notes.txt"`) {
		t.Fatalf("attachments --json: code=%d out=%q", code, out)
	}

	// extract round-trips the exact bytes.
	ex := filepath.Join(dir, "out.txt")
	if code := cmdAttachments([]string{in, "--extract", "notes.txt", "-o", ex}); code != 0 {
		t.Fatalf("attachments --extract exit = %d, want 0", code)
	}
	if got := readPDF(t, ex); string(got) != "hello attached" {
		t.Errorf("extracted bytes = %q, want %q", got, "hello attached")
	}
	if code := cmdAttachments([]string{in, "--extract", "nope.txt", "-o", ex}); code != 1 {
		t.Errorf("extract of a missing name exit = %d, want 1", code)
	}

	// add a second file, then the listing shows both.
	af := filepath.Join(dir, "extra.txt")
	mustWrite(t, af, []byte("more"))
	added := filepath.Join(dir, "added.pdf")
	if code := cmdAttachments([]string{in, "--add", af, "-o", added}); code != 0 {
		t.Fatalf("attachments --add exit = %d, want 0", code)
	}
	if aa, _ := pdfops.Attachments(readPDF(t, added)); len(aa) != 2 {
		t.Errorf("after add: %d attachments, want 2", len(aa))
	}
}

// TestExtractReachesEachFileByItsID — /pending 745 (d). `--extract NAME` returned the first entry
// answering to the name; with two entries showing one name, each must be reachable by its id, and
// the shared name must be refused rather than resolved to the first.
func TestExtractReachesEachFileByItsID(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "shared.pdf")
	mustWrite(t, in, testpdf.WithEmbedded(
		testpdf.Embedded{Key: "k1", F: "a.txt", UF: "a.txt", Data: "rent is 1000/mo"},
		testpdf.Embedded{Key: "k2", F: "a.txt", UF: "a.txt", Data: "rent is 100000/mo"},
	))
	out := filepath.Join(dir, "out.txt")
	if code := cmdAttachments([]string{in, "--extract", "k2", "-o", out}); code != 0 {
		t.Fatalf("--extract k2 exit = %d, want 0", code)
	}
	if got := readPDF(t, out); string(got) != "rent is 100000/mo" {
		t.Errorf("--extract k2 wrote %q — another entry's bytes", got)
	}
	if code := cmdAttachments([]string{in, "--extract", "a.txt", "-o", out}); code != 1 {
		t.Errorf("--extract of a name two files show exit = %d, want 1 (refused, not the first)", code)
	}
	if listing, code := captureStdout(t, func() int { return cmdAttachments([]string{in}) }); code != 0 ||
		!strings.Contains(listing, "[id: k2]") {
		t.Errorf("the listing does not show the id --extract needs: %q", listing)
	}
}

// TestFields lists a form's fields, checks the JSON carries the name, type, page and rectangle `nib fill` and a
// caller need, that no value is printed, and that a listed name is one a fill takes.
func TestFields(t *testing.T) {
	dir := t.TempDir()
	formPath := fillTestForm(t, dir)

	out, code := captureStdout(t, func() int { return cmdFields([]string{formPath, "--json"}) })
	if code != 0 {
		t.Fatalf("fields --json exit = %d (out %q)", code, out)
	}
	var got []pdfops.FormFieldInfo
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("fields --json is not JSON: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].Name != "fullName" || got[0].Type != "text" || !got[0].Fillable || !got[0].OnPage ||
		len(got[0].Widgets) != 1 || got[0].Widgets[0].Page != 1 || got[0].Widgets[0].Rect[0] != 50 || got[0].Widgets[0].Rect[1] != 50 || got[0].Widgets[0].Rect[2] != 250 || got[0].Widgets[0].Rect[3] <= 50 {
		t.Fatalf("fields --json = %+v", got)
	}

	// The name it lists is the name a fill takes, and the listing after the fill shows no value.
	jsonPath := filepath.Join(dir, "d.json")
	if err := os.WriteFile(jsonPath, []byte(`{"forms":[{"textfield":[{"name":"`+got[0].Name+`","value":"Jane Typed"}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	filled := filepath.Join(dir, "filled.pdf")
	if c := cmdFill([]string{formPath, "--data", jsonPath, "-o", filled}); c != 0 {
		t.Fatalf("fill by a listed name exit = %d", c)
	}
	after, code := captureStdout(t, func() int { return cmdFields([]string{filled, "--json"}) })
	if code != 0 || strings.Contains(after, "Jane Typed") {
		t.Fatalf("fields of a filled form: code=%d, and it must not carry the value: %s", code, after)
	}

	if text, code := captureStdout(t, func() int { return cmdFields([]string{formPath}) }); code != 0 || !strings.Contains(text, "fullName\ttext\tp 1\t-") {
		t.Errorf("fields text = %q (code %d)", text, code)
	}

	// A document with no form lists nothing and exits 0.
	plain := writePDF(t, dir, "plain.pdf", "x")
	if out, code := captureStdout(t, func() int { return cmdFields([]string{plain, "--json"}) }); code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("fields --json on a form-less PDF = %q (code %d), want []", out, code)
	}
}

func TestOutline(t *testing.T) {
	dir := t.TempDir()
	base := readPDF(t, writePDF(t, dir, "base.pdf", "a", "b", "c"))
	withBm, err := pdfops.SetOutline(base, []pdfops.OutlineItem{
		{Title: "Intro", Page: 1, Level: 0},
		{Title: "Body", Page: 2, Level: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "bm.pdf")
	mustWrite(t, in, withBm)

	if out, code := captureStdout(t, func() int { return cmdOutline([]string{in}) }); code != 0 || !strings.Contains(out, "Intro") || !strings.Contains(out, "Body") {
		t.Fatalf("outline list: code=%d out=%q", code, out)
	}

	// A bookmark-less PDF lists nothing and exits 0 (rescrut: api.Bookmarks → nil,nil).
	plain := writePDF(t, dir, "plain.pdf", "x")
	if out, code := captureStdout(t, func() int { return cmdOutline([]string{plain}) }); code != 0 {
		t.Fatalf("outline on a bookmark-less PDF exit = %d, want 0 (out %q)", code, out)
	}
	if out, code := captureStdout(t, func() int { return cmdOutline([]string{plain, "--json"}) }); code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("outline --json on a bookmark-less PDF = %q (code %d), want []", out, code)
	}
}

func TestRunDispatch(t *testing.T) {
	if handled, _ := Run(nil, "1.2.3"); handled {
		t.Error("empty args should not be handled (falls through to desktop boot)")
	}
	if handled, _ := Run([]string{"open-this.pdf"}, "1.2.3"); handled {
		t.Error("a non-verb first arg should fall through to the desktop boot")
	}
	// A mistyped verb alongside a transform-only flag is an unknown command, not a
	// file to open — booting the GUI would silently discard the -o.
	if handled, code := Run([]string{"optmize", "in.pdf", "-o", "out.pdf"}, "1.2.3"); !handled || code != 1 {
		t.Errorf("typo'd verb with -o: handled=%v code=%d, want true/1", handled, code)
	}
	if handled, code := Run([]string{"optmize", "in.pdf", "--out=out.pdf"}, "1.2.3"); !handled || code != 1 {
		t.Errorf("typo'd verb with --out=: handled=%v code=%d, want true/1", handled, code)
	}
	// A bare non-verb (no transform flag) still falls through to open a file.
	if handled, _ := Run([]string{"my report.pdf"}, "1.2.3"); handled {
		t.Error("a bare non-verb should still fall through to the desktop boot")
	}
	if handled, code := Run([]string{"version"}, "1.2.3"); !handled || code != 0 {
		t.Errorf("version: handled=%v code=%d, want true/0", handled, code)
	}
	if handled, code := Run([]string{"help"}, "1.2.3"); !handled || code != 0 {
		t.Errorf("help: handled=%v code=%d, want true/0", handled, code)
	}
}

func TestOptimize(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdOptimize([]string{in, "-o", out}); code != 0 {
		t.Fatalf("optimize exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("optimized output invalid: %v", err)
	}
}

func TestMerge(t *testing.T) {
	dir := t.TempDir()
	a := writePDF(t, dir, "a.pdf", "a")
	b := writePDF(t, dir, "b.pdf", "b1", "b2")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdMerge([]string{a, b, "-o", out}); code != 0 {
		t.Fatalf("merge exit = %d, want 0", code)
	}
	n, err := pdfops.PageCount(readPDF(t, out))
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("merged page count = %d, want 3 (1+2)", n)
	}
}

func TestMergeNeedsTwoInputs(t *testing.T) {
	dir := t.TempDir()
	a := writePDF(t, dir, "a.pdf")
	if code := cmdMerge([]string{a, "-o", filepath.Join(dir, "out.pdf")}); code != 1 {
		t.Errorf("merge with one input exit = %d, want 1", code)
	}
}

func TestSanitize(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")
	out := filepath.Join(dir, "out.pdf")
	if code := cmdSanitize([]string{in, "-o", out}); code != 0 {
		t.Fatalf("sanitize exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("sanitized output invalid: %v", err)
	}
}

func TestMissingOut(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")
	if code := cmdOptimize([]string{in}); code != 1 {
		t.Errorf("optimize without -o exit = %d, want 1", code)
	}
}

func TestInPlaceRewritesAndKeepsMode(t *testing.T) {
	dir := t.TempDir()
	a := writePDF(t, dir, "a.pdf")
	b := writePDF(t, dir, "b.pdf", "b1", "b2")
	if err := os.Chmod(a, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(b, 0o640); err != nil {
		t.Fatal(err)
	}
	if code := cmdOptimize([]string{"-w", a, b}); code != 0 {
		t.Fatalf("optimize -w exit = %d, want 0", code)
	}
	for _, f := range []string{a, b} {
		if err := pdfops.Validate(readPDF(t, f)); err != nil {
			t.Errorf("%s invalid after in-place: %v", f, err)
		}
	}
	// The rewrite must preserve each file's original permission mode, not the
	// 0600 of the temp file it was written through.
	if got := mode(t, a); got != 0o644 {
		t.Errorf("a.pdf mode = %o after in-place, want 644", got)
	}
	if got := mode(t, b); got != 0o640 {
		t.Errorf("b.pdf mode = %o after in-place, want 640", got)
	}
}

func TestInPlaceRejectsOut(t *testing.T) {
	dir := t.TempDir()
	a := writePDF(t, dir, "a.pdf")
	if code := cmdOptimize([]string{"-w", "-o", filepath.Join(dir, "x.pdf"), a}); code != 1 {
		t.Errorf("optimize -w with -o exit = %d, want 1", code)
	}
}

func TestInPlaceLeavesOriginalOnError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.pdf")
	junk := []byte("this is not a PDF")
	if err := os.WriteFile(bad, junk, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := cmdOptimize([]string{"-w", bad}); code != 1 {
		t.Errorf("optimize -w on a non-PDF exit = %d, want 1", code)
	}
	// The atomic rewrite must leave the unreadable original untouched.
	if got := readPDF(t, bad); string(got) != string(junk) {
		t.Errorf("original modified after a failed in-place rewrite: %q", got)
	}
}

func TestPipelineStdinStdout(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")

	// "-" input: feed the PDF on stdin, write to a file.
	stdin, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = stdin
	out := filepath.Join(dir, "out.pdf")
	code := cmdOptimize([]string{"-", "-o", out})
	os.Stdin = old
	stdin.Close()
	if code != 0 {
		t.Fatalf("optimize - -o out exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, out)); err != nil {
		t.Fatalf("stdin->file output invalid: %v", err)
	}

	// "-" output: read a file, write the PDF to stdout (redirected to a file, so
	// the terminal guard sees a regular file and allows it).
	captured := filepath.Join(dir, "captured.pdf")
	cf, err := os.Create(captured)
	if err != nil {
		t.Fatal(err)
	}
	oldOut := os.Stdout
	os.Stdout = cf
	code = cmdSanitize([]string{in, "-o", "-"})
	os.Stdout = oldOut
	cf.Close()
	if code != 0 {
		t.Fatalf("sanitize -o - exit = %d, want 0", code)
	}
	if err := pdfops.Validate(readPDF(t, captured)); err != nil {
		t.Fatalf("file->stdout output invalid: %v", err)
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestWatchScanSettlesThenActsOnce(t *testing.T) {
	dir := t.TempDir()
	p := writePDF(t, dir, "drop.pdf")
	seen, processed, failed := map[string]fileState{}, map[string]bool{}, map[string]fileState{}
	calls := 0
	act := func(path string) (string, error) { calls++; return "done", nil }

	// First scan only records the file (not yet settled).
	scanOnce(dir, seen, processed, failed, act)
	if calls != 0 {
		t.Fatalf("acted on first sight: calls = %d, want 0", calls)
	}
	// Second scan: unchanged since the first → settled → act exactly once.
	scanOnce(dir, seen, processed, failed, act)
	if calls != 1 {
		t.Fatalf("after settle: calls = %d, want 1", calls)
	}
	// A later scan must not reprocess (even though a real in-place op would have
	// changed the mtime) — process-once per path.
	if err := os.Chtimes(p, time.Now(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	scanOnce(dir, seen, processed, failed, act)
	if calls != 1 {
		t.Fatalf("reprocessed an already-handled file: calls = %d, want 1", calls)
	}
}

// TestWatchScanRetriesFailureOnlyAfterChange proves the failure path: a settled
// file whose action errors is NOT retried while its size+mtime stay the same (no
// per-scan error spam), but a change to the file makes it eligible again — and a
// then-successful action marks it processed for good.
func TestWatchScanRetriesFailureOnlyAfterChange(t *testing.T) {
	dir := t.TempDir()
	p := writePDF(t, dir, "bad.pdf")
	seen, processed, failed := map[string]fileState{}, map[string]bool{}, map[string]fileState{}
	calls := 0
	fail := true
	act := func(path string) (string, error) {
		calls++
		if fail {
			return "", errors.New("boom")
		}
		return "done", nil
	}

	scanOnce(dir, seen, processed, failed, act) // record
	scanOnce(dir, seen, processed, failed, act) // settle → act → fail
	if calls != 1 {
		t.Fatalf("after settle: calls = %d, want 1", calls)
	}
	// Unchanged file: the failure must not be retried on every scan.
	scanOnce(dir, seen, processed, failed, act)
	scanOnce(dir, seen, processed, failed, act)
	if calls != 1 {
		t.Fatalf("retried an unchanged failing file: calls = %d, want 1", calls)
	}
	// Change the file: eligible again after it re-settles.
	fail = false
	if err := os.Chtimes(p, time.Now(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	scanOnce(dir, seen, processed, failed, act) // sees the change — let it settle
	scanOnce(dir, seen, processed, failed, act) // settled → retry → success
	if calls != 2 {
		t.Fatalf("after change: calls = %d, want 2", calls)
	}
	if !processed[p] {
		t.Error("successful retry did not mark the file processed")
	}
}

func TestWatchScanSkipsNonPDFAndUnsettled(t *testing.T) {
	dir := t.TempDir()
	writePDF(t, dir, "doc.pdf")
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	seen, processed, failed := map[string]fileState{}, map[string]bool{}, map[string]fileState{}
	var acted []string
	act := func(path string) (string, error) { acted = append(acted, filepath.Base(path)); return "ok", nil }
	scanOnce(dir, seen, processed, failed, act) // record
	scanOnce(dir, seen, processed, failed, act) // settle → act
	if len(acted) != 1 || acted[0] != "doc.pdf" {
		t.Fatalf("acted on %v, want only [doc.pdf]", acted)
	}
}

func TestWatchTransformInPlace(t *testing.T) {
	dir := t.TempDir()
	p := writePDF(t, dir, "in.pdf")
	status, err := watchTransform(p, sanitize, "sanitized")
	if err != nil {
		t.Fatalf("watchTransform: %v", err)
	}
	if status != "sanitized" {
		t.Errorf("status = %q, want sanitized", status)
	}
	if err := pdfops.Validate(readPDF(t, p)); err != nil {
		t.Fatalf("rewritten file invalid: %v", err)
	}
}

func TestWatchTimestampSkipsExisting(t *testing.T) {
	dir := t.TempDir()
	p := writePDF(t, dir, "in.pdf")
	if err := os.WriteFile(p+".ots", []byte("proof"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, err := watchTimestamp(p) // must short-circuit before any network call
	if err != nil {
		t.Fatalf("watchTimestamp: %v", err)
	}
	if status != "skipped (.ots exists)" {
		t.Errorf("status = %q, want skip", status)
	}
}

func TestVerifyUnsigned(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")
	if code := cmdVerify([]string{in}); code != 2 {
		t.Errorf("verify unsigned exit = %d, want 2", code)
	}
	if code := cmdVerify([]string{in, "--json"}); code != 2 {
		t.Errorf("verify --json unsigned exit = %d, want 2", code)
	}
}

// TestSignThenVerify ties the slice together: sign with a generated .p12, then
// verify the output reports a valid signature (exit 0).
func TestSignThenVerify(t *testing.T) {
	dir := t.TempDir()
	in := writePDF(t, dir, "in.pdf")
	out := filepath.Join(dir, "signed.pdf")
	p12 := filepath.Join(dir, "id.p12")
	if err := os.WriteFile(p12, makeP12(t, "CLI Tester", "secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("env passphrase", func(t *testing.T) {
		t.Setenv("NIB_P12_PASSWORD", "secret")
		if code := cmdSign([]string{in, "-o", out, "--cert", p12}); code != 0 {
			t.Fatalf("sign exit = %d, want 0", code)
		}
		if st := sign.Verify(readPDF(t, out)); st.State != sign.Valid {
			t.Fatalf("signed doc verify state = %q, want valid", st.State)
		}
		if code := cmdVerify([]string{out}); code != 0 {
			t.Errorf("verify signed exit = %d, want 0", code)
		}
	})

	t.Run("password-file", func(t *testing.T) {
		pf := filepath.Join(dir, "pass.txt")
		if err := os.WriteFile(pf, []byte("secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out2 := filepath.Join(dir, "signed2.pdf")
		if code := cmdSign([]string{in, "-o", out2, "--cert", p12, "--password-file", pf}); code != 0 {
			t.Fatalf("sign --password-file exit = %d, want 0", code)
		}
	})

	t.Run("wrong passphrase", func(t *testing.T) {
		t.Setenv("NIB_P12_PASSWORD", "nope")
		if code := cmdSign([]string{in, "-o", filepath.Join(dir, "x.pdf"), "--cert", p12}); code != 1 {
			t.Errorf("sign wrong passphrase exit = %d, want 1", code)
		}
	})

	t.Run("no passphrase", func(t *testing.T) {
		os.Unsetenv("NIB_P12_PASSWORD")
		// Pin stdin to a non-terminal so the interactive prompt path is skipped —
		// otherwise an interactive `go test` (tty stdin) would block on ReadPassword.
		devnull, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer devnull.Close()
		old := os.Stdin
		os.Stdin = devnull
		defer func() { os.Stdin = old }()
		if code := cmdSign([]string{in, "-o", filepath.Join(dir, "x.pdf"), "--cert", p12}); code != 1 {
			t.Errorf("sign with no passphrase source exit = %d, want 1", code)
		}
	})
}

// makeP12 builds a passphrase-protected .p12 (leaf CN=cn issued by a self-signed
// CA), mirroring the fixture in internal/sign.
func makeP12(t *testing.T, cn, passphrase string) []byte {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)

	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(2, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	leaf, _ := x509.ParseCertificate(leafDER)

	pfx, err := pkcs12.Modern.Encode(leafKey, leaf, []*x509.Certificate{caCert}, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	return pfx
}

// TestTimestampDoesNotClobberAnExistingProof pins the guard on a destructive write.
//
// A .ots proof starts pending and is anchored to a Bitcoin block hours to days
// later. Re-stamping replaces a confirmed proof with a fresh pending one and the
// anchoring cannot be recovered — so the unguarded write turned the README's own
// `for f in *.pdf; do nib timestamp "$f"; done` into silent destruction of every
// proof in the directory on a second run. watchTimestamp already had this guard;
// the two paths disagreed about one invariant.
//
// All three arms are offline by construction: the skip returns before any calendar
// is contacted, and the two non-skip arms use a missing input file so they fail at
// the read rather than on the network. That is also what makes them a positive
// control — without them, a guard that skipped unconditionally would pass.
func TestTimestampDoesNotClobberAnExistingProof(t *testing.T) {
	t.Run("an existing proof is left untouched", func(t *testing.T) {
		dir := t.TempDir()
		pdf := filepath.Join(dir, "doc.pdf")
		if err := os.WriteFile(pdf, []byte("%PDF-1.7\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		proof := pdf + ".ots"
		original := []byte("a confirmed proof that took days to anchor")
		if err := os.WriteFile(proof, original, 0o644); err != nil {
			t.Fatal(err)
		}

		if code := timestampCreate([]string{pdf}, false); code != 0 {
			t.Errorf("skipping an already-stamped file should exit 0, got %d", code)
		}
		got, err := os.ReadFile(proof)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, original) {
			t.Errorf("the existing proof was overwritten: had %q, now %q", original, got)
		}
	})

	t.Run("a file with no proof is not skipped", func(t *testing.T) {
		// No .ots beside it, so the guard must let it through to the read — which
		// fails, because the input does not exist. A guard that skipped everything
		// would return 0 here.
		missing := filepath.Join(t.TempDir(), "absent.pdf")
		if code := timestampCreate([]string{missing}, false); code == 0 {
			t.Error("a file with no proof was skipped — the guard is refusing everything, not just re-stamps")
		}
	})

	t.Run("--force gets past the guard", func(t *testing.T) {
		dir := t.TempDir()
		proof := filepath.Join(dir, "absent.pdf.ots")
		if err := os.WriteFile(proof, []byte("existing"), 0o644); err != nil {
			t.Fatal(err)
		}
		// The proof exists, so without force this would skip and exit 0. With force
		// it must proceed to the read and fail on the missing input.
		if code := timestampCreate([]string{filepath.Join(dir, "absent.pdf")}, true); code == 0 {
			t.Error("--force still skipped a file that already had a proof")
		}
	})
}

// TestTimestampIsNotAPDFCommand — `/pending 404`, and the item's own named check.
//
// # What was wrong
//
// `nib timestamp` anchors a SHA-256 of the FILE. Neither path parses its input — both are
// `os.ReadFile` -> `sha256.Sum256` -> `ots`, and `grep -rn "pdf" internal/ots/*.go` returns
// nothing — so Nib has always been a general-purpose local notarisation tool wearing a PDF
// label. The label was one string: the arity error said *"timestamp needs at least one PDF"*.
//
// # Why these three arms, and what they cannot see
//
// Stamping submits to four public calendar servers, so the confirming arm cannot live in a
// test. All three below are offline **by construction**, and the third is the strong one:
// `ots.VerifyProof` compares the document digest and returns `StateMismatch` before it opens a
// socket (`internal/ots/verify.go:125`), so a non-PDF is carried through `timestampVerify`'s
// whole read-and-hash path to a verdict about its CONTENT — which is exactly what a format
// refusal inserted anywhere on that path would replace.
//
// **Declared blind spot**: on the CREATE path a format check placed AFTER `os.ReadFile` is not
// caught here, because the second arm returns at the skip before the read and the only signal
// past it is the network. A check placed anywhere earlier — beside the arity test, or at the
// top of the loop, which is where one would naturally go — fails arms one and two.
func TestTimestampIsNotAPDFCommand(t *testing.T) {
	// A REAL proof, produced by `nib timestamp` on 2026-09-10 over exactly `stampedBytes`
	// below, and carried inline rather than as a testdata blob so its provenance travels with
	// it. Base64 because it is binary; 419 bytes.
	const proofB64 = "" +
		"AE9wZW5UaW1lc3RhbXBzAABQcm9vZgC/ieLohOiSlAEI077aVpVRJ0gs/KX9xK0iEJ/M42YDMbNW" +
		"jom+sKKxe8X/8AhD4nsUXr2rvAjwEFgX9wMPMbS2VE7WvDprcHYI8SAXtdCp/CTl5hY7/+Yfxrnj" +
		"Nu+PJ5UDK+bEJL/TfZgETgjxBGqjZarwCDImnE1CpiKAAIPf4w0u+QyOLi1odHRwczovL2FsaWNl" +
		"LmJ0Yy5jYWxlbmRhci5vcGVudGltZXN0YW1wcy5vcmf/8AjErjDnsSPFVQjwECtvzVQ8ZsQVBjte" +
		"WbV6J+EI8SBtsJYVq4A0gp4GTltmx9Uwp8/weszR3uhK+3ZQmhowVgjxBGqjZarwCDjWYuTTDRhc" +
		"AIPf4w0u+QyOLCtodHRwczovL2JvYi5idGMuY2FsZW5kYXIub3BlbnRpbWVzdGFtcHMub3Jn8BD6" +
		"TUEMLXJjmegwOyLWgXVsCPEEaqNlqvAISJN2nhgwPNEAg9/jDS75DI4jImh0dHBzOi8vYnRjLmNh" +
		"bGVuZGFyLmNhdGFsbGF4eS5jb20="

	t.Run("the arity error names a file, not a PDF", func(t *testing.T) {
		out := captureStderr(t, func() { cmdTimestamp(nil) })
		if strings.Contains(out, "PDF") {
			t.Errorf("running `nib timestamp` with no arguments says %q. It anchors a hash of "+
				"any file and always has; this string was the only thing in the product "+
				"claiming the command is PDF-only", strings.TrimSpace(out))
		}
		if !strings.Contains(out, "file") {
			t.Errorf("the arity error says %q and names no noun a user can act on",
				strings.TrimSpace(out))
		}
	})

	t.Run("a non-PDF with a proof beside it is skipped, not refused", func(t *testing.T) {
		dir := t.TempDir()
		txt := filepath.Join(dir, "minutes.txt")
		if err := os.WriteFile(txt, []byte("not a PDF, and never was\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(txt+".ots", []byte("an existing proof"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Exit 0 and no network: the skip is reached, which means nothing ahead of it looked
		// at the bytes or the extension. The PDF twin of this arm is
		// TestTimestampDoesNotClobberAnExistingProof, so the contrast is the assertion.
		if code := timestampCreate([]string{txt}, false); code != 0 {
			t.Errorf("stamping a .txt that already has a proof exited %d, want 0 — a file "+
				"Nib will not timestamp is one the command refuses for its NAME, and the "+
				"path never reads the bytes at all", code)
		}
	})

	t.Run("--verify carries a non-PDF all the way to a verdict about its content", func(t *testing.T) {
		proof, err := base64.StdEncoding.DecodeString(proofB64)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		txt := filepath.Join(dir, "minutes.txt")
		// Deliberately NOT the bytes the proof was made over, so VerifyProof answers from the
		// digest comparison at verify.go:125 and returns before any calendar or explorer is
		// contacted. That is what makes this arm offline AND makes it a content verdict.
		if err := os.WriteFile(txt, []byte("different bytes entirely\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(txt+".ots", proof, 0o644); err != nil {
			t.Fatal(err)
		}
		out := captureStderr(t, func() {
			if code := timestampVerify([]string{txt}); code != 2 {
				t.Errorf("verifying a .txt against a proof for other bytes exited %d, want 2 "+
					"(the mismatch code)", code)
			}
		})
		if strings.Contains(out, "PDF") {
			t.Errorf("--verify on a .txt wrote %q to stderr — it refused the file for what it "+
				"is instead of reporting what the proof says about it", strings.TrimSpace(out))
		}
	})
}

// TestWriteAtomicFollowsASymlink pins the in-place rewrite against a link.
//
// os.Stat follows a symlink to read the mode, but CreateTemp+Rename replaces the
// LINK — so `nib optimize -w link.pdf` used to destroy the link, leave the real file
// untouched, and write the output into the link's directory. A watch directory of
// symlinks into a document tree is the case that makes this ordinary rather than
// exotic.
func TestWriteAtomicFollowsASymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.pdf")
	link := filepath.Join(dir, "link.pdf")
	if err := os.WriteFile(real, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if err := writeAtomic(link, []byte("REWRITTEN")); err != nil {
		t.Fatal(err)
	}

	// The link must still be a link...
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced by a regular file — the link is gone and the real file was not updated")
	}
	// ...and the REAL file must carry the new bytes.
	got, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "REWRITTEN" {
		t.Errorf("the target was not rewritten: %q", got)
	}
}

// TestWatchIgnoresFilesAlreadyPresent pins what `nib watch` has always claimed to
// do — "each PDF ADDED to it" (watch.go), "each new PDF" (the command table),
// "dropped into DIR" (README) — and did not.
//
// scanOnce walks every settled .pdf in the directory, so pointing
// `nib watch ~/Documents --do sanitize` at an existing folder rewrote every PDF
// already in it, in place. This drives scanOnce directly with the baseline
// watchLoop now takes, rather than starting the daemon.
func TestWatchIgnoresFilesAlreadyPresent(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "already-here.pdf")
	if err := os.WriteFile(existing, []byte("%PDF-1.7\nOLD"), 0o644); err != nil {
		t.Fatal(err)
	}

	var acted []string
	act := func(path string) (string, error) {
		acted = append(acted, filepath.Base(path))
		return "acted", nil
	}

	seen := map[string]fileState{}
	processed := map[string]bool{}
	failed := map[string]fileState{}

	// The baseline watchLoop takes before its first scan.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		processed[filepath.Join(dir, e.Name())] = true
	}

	// Two scans: a file must settle (size+mtime unchanged) before it is acted on.
	scanOnce(dir, seen, processed, failed, act)
	scanOnce(dir, seen, processed, failed, act)
	if len(acted) != 0 {
		t.Errorf("a pre-existing file was processed: %v — the watch rewrote a file the user never dropped in", acted)
	}

	// The positive control: a file that ARRIVES must still be acted on, or a watch
	// that ignored everything would pass the assertion above.
	arrived := filepath.Join(dir, "dropped-in.pdf")
	if err := os.WriteFile(arrived, []byte("%PDF-1.7\nNEW"), 0o644); err != nil {
		t.Fatal(err)
	}
	scanOnce(dir, seen, processed, failed, act)
	scanOnce(dir, seen, processed, failed, act)
	if len(acted) != 1 || acted[0] != "dropped-in.pdf" {
		t.Errorf("a newly-arrived file was not processed: acted = %v", acted)
	}
}

// signedTestPDF returns a freshly signed PDF, asserting it verifies before any
// test uses it — a "signed" fixture that was never actually signed would make
// every refusal assertion below pass for the wrong reason.
func signedTestPDF(t *testing.T) []byte {
	t.Helper()
	certPEM, keyPEM, err := sign.GenerateIdentity("Nib Test")
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := testpdf.Form()
	if err != nil {
		t.Fatal(err)
	}
	signed, err := sign.Sign(pdf, certPEM, keyPEM, sign.Options{
		Name:   "Nib Test",
		Reason: "Finalized in Nib",
		When:   time.Date(2026, 8, 19, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if st := sign.Verify(signed).State; st != sign.Valid {
		t.Fatalf("fixture verifies as %q, want valid — the fixture is not signed", st)
	}
	return signed
}

// TestInPlaceRewriteRefusesSignedPDF pins the whole class, not the one instance
// that was reported: EVERY in-place rewrite door must refuse a signed PDF.
//
// A structural rewrite invalidates every signature on the document — the byte
// ranges the signatures cover no longer exist — and an in-place rewrite has no
// undo and no second copy. The loss is silent: the output is a perfectly valid
// PDF that simply no longer proves anything. There are three doors, and a guard
// on one of them is a guard on none:
//
//   - transformInPlace  — `-w` for optimize, sanitize, rotate, normalize,
//     pagenum, pagelabels and every other runTransform command
//   - runContinuousPagenum — `pagenum --continuous -w` (its own write site)
//   - watchTransform    — `nib watch --do optimize|sanitize`
//
// Writing to a NEW file is deliberately untouched: the original survives, and
// deliberately stripping a signature into a copy is a legitimate thing to want.
func TestInPlaceRewriteRefusesSignedPDF(t *testing.T) {
	signed := signedTestPDF(t)

	// The premise, asserted rather than quoted. If a structural rewrite ever
	// stopped destroying signatures, every guard below would be protecting
	// nothing and this line is what would say so.
	opt, err := pdfops.Optimize(signed)
	if err != nil {
		t.Fatalf("optimize: %v", err)
	}
	if st := sign.Verify(opt).State; st == sign.Valid {
		t.Fatalf("optimizing a signed PDF left it %q — a rewrite no longer destroys signatures, so this guard protects nothing", st)
	}

	unsigned, err := testpdf.Form()
	if err != nil {
		t.Fatal(err)
	}

	// write puts a fixture in its own file and returns the path plus its bytes.
	write := func(name string, data []byte) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	unchanged := func(t *testing.T, path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s was rewritten — the signed document on disk was destroyed", filepath.Base(path))
		}
	}
	rewritten := func(t *testing.T, path string, orig []byte) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(got, orig) {
			t.Errorf("%s was NOT rewritten — a guard that refuses everything would pass the signed assertions for the wrong reason", filepath.Base(path))
		}
	}

	t.Run("transformInPlace", func(t *testing.T) {
		p := write("signed.pdf", signed)
		if code := transformInPlace([]string{p}, pdfops.Optimize); code == 0 {
			t.Error("rewriting a signed PDF in place returned success")
		}
		unchanged(t, p, signed)

		q := write("plain.pdf", unsigned)
		if code := transformInPlace([]string{q}, pdfops.Optimize); code != 0 {
			t.Errorf("rewriting an UNSIGNED PDF in place returned %d, want 0", code)
		}
		rewritten(t, q, unsigned)
	})

	t.Run("continuousPagenum", func(t *testing.T) {
		st := pdfops.PageNumberStyle{Start: 1, Size: 11, Position: "bc"}
		p := write("signed.pdf", signed)
		if code := runContinuousPagenum([]string{p}, st, true, "", ""); code == 0 {
			t.Error("stamping page numbers onto a signed PDF in place returned success")
		}
		unchanged(t, p, signed)

		q := write("plain.pdf", unsigned)
		if code := runContinuousPagenum([]string{q}, st, true, "", ""); code != 0 {
			t.Errorf("stamping an UNSIGNED PDF in place returned %d, want 0", code)
		}
		rewritten(t, q, unsigned)
	})

	t.Run("watchTransform", func(t *testing.T) {
		p := write("signed.pdf", signed)
		status, err := watchOps["optimize"](p)
		// A refusal is not a failure: the file will never become eligible, so
		// scanOnce must record it as done rather than retry it every scan.
		if err != nil {
			t.Errorf("watch returned an error for a signed PDF (%v) — scanOnce retries an error forever", err)
		}
		if !strings.Contains(status, "skipped") {
			t.Errorf("watch status = %q, want a skip", status)
		}
		unchanged(t, p, signed)

		q := write("plain.pdf", unsigned)
		if _, err := watchOps["optimize"](q); err != nil {
			t.Errorf("watch failed on an UNSIGNED PDF: %v", err)
		}
		rewritten(t, q, unsigned)
	})
}

// TestAMistypedBatchVerbIsNotOpenedAsAFile.
//
// `hasTransformFlag` knew only `-o/--out/-w/--in-place`. `split`, `fill` and
// `pagenum --continuous` write through `--out-dir`, and `fill` requires `--data` — so a
// typo in any of those three verbs fell past the guard into the desktop boot, and
// `initialFile` returned a path to a file named after the typo. The batch was silently
// discarded, which is the outcome the guard's own comment says it exists to prevent, for
// the three subcommands that produce the most files.
func TestAMistypedBatchVerbIsNotOpenedAsAFile(t *testing.T) {
	for _, args := range [][]string{
		{"splt", "big.pdf", "--out-dir", "out", "--every", "2"},
		{"split", "big.pdf", "--out-dir=out"},
		{"fil", "form.pdf", "--data", "rows.csv", "--out-dir", "out"},
		{"pagenm", "in.pdf", "--out-dir", "out", "--continuous"},
		// `watch`'s required flag (/pending 653): the verb that runs unattended over a directory.
		{"wach", "inbox", "--do", "sanitize"},
		{"wach", "inbox", "--do=ua"},
	} {
		if !hasTransformFlag(args) {
			t.Errorf("hasTransformFlag(%v) = false — a mistyped verb with this flag boots "+
				"the desktop app and opens a file named after the typo, discarding the batch",
				args)
		}
	}
	// The controls. A guard that says "transform" for everything would send an ordinary
	// double-click — `nib file.pdf` — down the headless path and never open a window.
	for _, args := range [][]string{
		{"file.pdf"},
		{},
		{"--version"},
		{"/home/dan/Documents/contract.pdf"},
	} {
		if hasTransformFlag(args) {
			t.Errorf("hasTransformFlag(%v) = true — this is an ordinary launch", args)
		}
	}
}

// TestVerifyExitsNonZeroForContentAddedAfterSigning.
//
// `sign.Verify` reports State=Valid with AddedAfter=true for a document carrying content in
// a revision LATER than its last signature. `nib verify`'s exit code was driven by State
// alone, so it returned **0** — while its own help says *"Exit 2 if any file is unsigned or
// modified"* and README ships:
//
//	nib verify contract.pdf && echo "signature intact"
//
// The actor is the counterparty who returns your signed contract having appended pages,
// which is an ordinary tool-supported PDF operation. The text line does say "content added
// after the last signature" and --json carries addedAfter, so a human reading each line
// catches it; the CLI was the one surface where the machine-readable channel disagreed with
// the human one.
//
// **No test in this package ever built an added-after document** — `TestVerifyUnsigned` and
// `TestSignThenVerify` were the whole verify population, so the subject was never exercised.
func TestVerifyExitsNonZeroForContentAddedAfterSigning(t *testing.T) {
	dir := t.TempDir()
	base, err := testpdf.Form()
	if err != nil {
		t.Fatal(err)
	}
	cert, key, _ := sign.GenerateIdentity("Signer")
	signed, err := sign.SignApproval(base, cert, key, sign.Options{Name: "Signer", When: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	intact := filepath.Join(dir, "intact.pdf")
	if err := os.WriteFile(intact, signed, 0o600); err != nil {
		t.Fatal(err)
	}
	appended := filepath.Join(dir, "appended.pdf")
	if err := os.WriteFile(appended, append(append([]byte{}, signed...),
		[]byte("\n% content added after signing\n")...), 0o600); err != nil {
		t.Fatal(err)
	}

	// STIMULUS: the fixture must actually be the case under test — signatures still valid,
	// content added after. Without this the exit code below could be grading a corrupt file.
	raw, err := os.ReadFile(appended)
	if err != nil {
		t.Fatal(err)
	}
	st := sign.Verify(raw)
	if st.State != sign.Valid || !st.AddedAfter {
		t.Fatalf("setup: fixture is state=%v addedAfter=%v, want valid+addedAfter — this "+
			"test is not exercising the case it is named for", st.State, st.AddedAfter)
	}

	// The control FIRST, so a verify that failed everything cannot pass this test.
	if code := cmdVerify([]string{intact}); code != 0 {
		t.Fatalf("an intact signed document exited %d, want 0", code)
	}
	if code := cmdVerify([]string{appended}); code == 0 {
		t.Error("a document with content added after the last signature exited 0 — " +
			`README ships "nib verify contract.pdf && echo \"signature intact\"", and that ` +
			"prints for a document that is not wholly signed")
	}
}

// TestTheShippedSentencesDescribeTheExitCodeThatShips.
//
// v1.116.8 widened `nib verify`'s exit 2 to cover content added after the last signature.
// Three sentences the user actually reads did not move with it — the README's command table,
// the README's prose ("returns 2 when a signature is invalid or absent", which the added-
// after case is neither of), and `nib --help`'s one-liner. The behaviour is right and the
// documentation described the version before it.
//
// This asserts against the shipped text, not against a paraphrase, so a later widening that
// forgets the prose fails here rather than in a user's script.
func TestTheShippedSentencesDescribeTheExitCodeThatShips(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Skipf("README not readable from here: %v", err)
	}
	// The retired sentence, verbatim. It is the one that was actively wrong rather than
	// merely terse: "invalid or absent" enumerates, and the added-after case is neither.
	if bytes.Contains(readme, []byte("returns `2` when a signature is invalid or absent")) {
		t.Error("README still enumerates the exit-2 cases as 'invalid or absent' — a document " +
			"whose signature is VALID and covers only part of it exits 2 as well, and that is " +
			"the case a counterparty creates by appending pages to a contract you signed")
	}

	// And every place the rule is stated must mention the third case. The third is the
	// command's own --help, captured from the REAL command rather than reconstructed here —
	// passing the string in and then asserting it appears would be asserting this test's own
	// literal, which is green whatever commands.go says.
	help := captureStderr(t, func() { cmdVerify([]string{"-h"}) })
	if !strings.Contains(help, "usage: nib verify") {
		t.Fatalf("nothing that looks like verify's help was captured (%q) — the assertion "+
			"below would then be about an empty string", help)
	}
	for name, text := range map[string]string{
		"README table":  string(readme),
		"verify --help": help,
	} {
		if !strings.Contains(text, "added after") {
			t.Errorf("%s does not mention content added after the last signature, which is a "+
				"case that exits 2", name)
		}
	}
}

// captureStderr runs fn with os.Stderr replaced by a pipe and returns what it wrote.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		var b bytes.Buffer
		_, _ = b.ReadFrom(r)
		done <- b.String()
	}()
	fn()
	os.Stderr = old
	_ = w.Close()
	out := <-done
	_ = r.Close()
	return out
}

// TestEveryCommandTreatsDashHTheSameWay. `-h` is a request for help, not a usage error, and
// two commands hand-rolled fs.Parse and returned 2 for it while every other command returned
// 0. A script checking `nib discover -h` got a different answer than for `nib verify -h`.
//
// Driven over the real dispatch table, not a list written here, so a command added later
// with its own hand-rolled parse is caught rather than omitted.
func TestEveryCommandTreatsDashHTheSameWay(t *testing.T) {
	// The exemptions, named rather than silently skipped. On a non-Windows build `register`
	// and `unregister` are stubs that refuse before parsing anything, and that refusal is
	// the honest answer to `-h` too: there is no help to give for a command this build does
	// not have. They print an explanation and exit 1, which is what `nib register` alone
	// does — the flag changes nothing because the platform already decided.
	platformStub := map[string]bool{"register": true, "unregister": true}
	if runtime.GOOS == "windows" {
		platformStub = nil
	}

	checked := 0
	for name, run := range commands {
		if platformStub[name] {
			continue
		}
		// Commands that touch the network or the vault are still safe with -h: parse
		// returns before any of them does anything.
		out := captureStderr(t, func() {
			if code := run([]string{"-h"}); code != 0 {
				t.Errorf("nib %s -h exited %d, want 0 — -h is a request for help", name, code)
			}
		})
		if !strings.Contains(out, "usage:") {
			t.Errorf("nib %s -h printed no usage line:\n%s", name, out)
		}
		checked++
	}
	if checked < 10 {
		t.Fatalf("only %d commands were checked — the dispatch table is not being walked", checked)
	}
	t.Logf("%d commands, all exit 0 on -h", checked)
}

// TestUARefusesWithEveryReasonAndNamesTheFont — `nib ua`, P07.S06. The carried P04.S04 criterion on
// the command line: a non-embedded font is refused by name, beside every other failing clause.
func TestUARefusesWithEveryReasonAndNamesTheFont(t *testing.T) {
	dir := t.TempDir()
	textPDF, err := testpdf.Text("hi")
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "text.pdf")
	mustWrite(t, in, textPDF)
	var code int
	stderr := captureStderr(t, func() { code = cmdUA([]string{in}) })
	if code != 2 {
		t.Fatalf("nib ua on a Courier page exit = %d, want 2 — the page fails clauses nib checks", code)
	}
	if !strings.Contains(stderr, "not PDF/UA: 7.21.4.1 t1 fails") || !strings.Contains(stderr, "Courier") {
		t.Errorf("the refusal does not name the non-embedded font:\n%s", stderr)
	}
	if n := strings.Count(stderr, "not PDF/UA: "); n < 2 {
		t.Errorf("%d refusal line(s) — the font alone is what P04.S04 could not do better than:\n%s", n, stderr)
	}
	if !strings.Contains(stderr, "no record of where this document's structure came from") {
		t.Errorf("nib ua does not say where the structure came from (D4):\n%s", stderr)
	}

	// An unreadable input is an error, not a report full of failures — and its own exit code (/pending 670).
	bad := filepath.Join(dir, "bad.pdf")
	mustWrite(t, bad, []byte("not a pdf"))
	stderr = captureStderr(t, func() { code = cmdUA([]string{bad}) })
	if code != 1 || strings.Contains(stderr, "not PDF/UA:") {
		t.Errorf("an unreadable file exit=%d with stderr %q — it must fail as unreadable, never as a document with failing clauses", code, stderr)
	}
}

// TestUAExitZeroSaysItIsNotACertificate — P07.S07's correction. nib checks most of PDF/UA-1's rules, not all,
// and its verdicts are tested against veraPDF rather than proven (`uacheck/counterexample_test.go` holds the
// measured state), so a passing run must say so rather than let exit 0 read as "is PDF/UA".
func TestUAExitZeroSaysItIsNotACertificate(t *testing.T) {
	// The wording is asserted on the source of the message, because producing a document that passes
	// every clause nib checks needs the whole tagging pipeline and is uacheck's to test.
	src, err := os.ReadFile("commands.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src)
	// The report's sentences are composed in composeUAReport, under uaReport, which `nib ua` and `nib watch --do ua`
	// share (P10.S03).
	i := strings.Index(body, "func composeUAReport(")
	if i < 0 {
		t.Fatal("composeUAReport is gone, so this guard is reading nothing")
	}
	j := strings.Index(body[i:], "\n}\n")
	fn := body[i : i+j]
	if !strings.Contains(fn, "this is not a PDF/UA certificate") {
		t.Error("cmdUA's exit-0 path no longer says it is not a PDF/UA certificate — exit 0 would read as conformance")
	}
	if strings.Contains(fn, "is PDF/UA\"") || strings.Contains(fn, "conforms to PDF/UA") {
		t.Error("cmdUA claims conformance somewhere in its output")
	}
}

// TestNibUASaysNotPDFUAOnlyOverAFailure — /pending 698. A clause nib could not check is not a breach, so `nib ua` and
// `nib watch --do ua` say "not PDF/UA" only when a checked clause FAILS; a report whose only refusals are unsettled
// clauses says PDF/UA is not established. Both read the door's classification (`uacheck.Report.Standing`).
func TestNibUASaysNotPDFUAOnlyOverAFailure(t *testing.T) {
	pdf, err := testpdf.Text("refusal")
	if err != nil {
		t.Fatal(err)
	}
	unsettled := uacheck.Report{Results: []uacheck.Result{
		{Clause: "7.1 t11", Verdict: uacheck.Pass},
		{Clause: "7.21.7 t1", Verdict: uacheck.CannotCheck, Why: "an unmeasured font"},
	}}
	failing := uacheck.Report{Results: []uacheck.Result{
		{Clause: "7.1 t11", Verdict: uacheck.Fail, Why: "no tree"},
		{Clause: "7.21.7 t1", Verdict: uacheck.CannotCheck, Why: "an unmeasured font"},
	}}
	_, notes, standing := composeUAReport(pdf, unsettled, uacheck.Refusals(unsettled))
	joined := strings.Join(notes, "\n")
	if standing != uacheck.StandingNotEstablished {
		t.Fatalf("stimulus: a refusal-only report classifies as %q", standing)
	}
	if strings.Contains(joined, "not PDF/UA") || !strings.Contains(joined, "PDF/UA not established: 7.21.7 t1 could not be checked") {
		t.Errorf("a report whose only problem is a clause nib could not check reads:\n%s", joined)
	}
	if got := watchUAStatus(standing, "/x/doc.pdf"); strings.Contains(got, "not PDF/UA") || !strings.Contains(got, "not established") {
		t.Errorf("the watch status for it reads %q", got)
	}
	_, notes, standing = composeUAReport(pdf, failing, uacheck.Refusals(failing))
	joined = strings.Join(notes, "\n")
	if !strings.Contains(joined, "not PDF/UA: 7.1 t11 fails") || !strings.Contains(joined, "not PDF/UA: 7.21.7 t1 could not be checked") {
		t.Errorf("a report with a failing clause reads:\n%s", joined)
	}
	if got := watchUAStatus(standing, "/x/doc.pdf"); !strings.Contains(got, "not PDF/UA") {
		t.Errorf("the watch status for a failing report reads %q", got)
	}
}

// TestNibUAStatesTheAgreementFigure — P08.S05, law 2: `nib ua`'s notes carry "agrees with veraPDF on N" from the one
// door (`uacheck.Agreement`), whatever the verdict, so the report can never say more than agreement.
func TestNibUAStatesTheAgreementFigure(t *testing.T) {
	pdf, err := testpdf.Text("agreement")
	if err != nil {
		t.Fatal(err)
	}
	_, notes, _, err := uaReport(pdf)
	if err != nil {
		t.Fatal(err)
	}
	want := uacheck.Agreement()
	for _, n := range notes {
		if n == want {
			return
		}
	}
	t.Errorf("nib ua's notes %q do not carry the agreement sentence %q", notes, want)
}

// TestInfoAndText — `nib info` and `nib text` (/pending 924, 925): the geometry and the printed text of every page, as
// JSON and as lines, read through `pdfops.ListPages` and `pdfops.DocumentText`.
func TestInfoAndText(t *testing.T) {
	dir := t.TempDir()
	pdf := writePDF(t, dir, "hello.pdf", "Hello nib")

	out, code := captureStdout(t, func() int { return cmdInfo([]string{pdf, "--json"}) })
	var pages []pdfops.PageInfo
	if code != 0 || json.Unmarshal([]byte(out), &pages) != nil || len(pages) != 1 || pages[0].Page != 1 || pages[0].Width <= 0 || pages[0].Height <= 0 {
		t.Fatalf("info --json = %q (code %d)", out, code)
	}
	if text, code := captureStdout(t, func() int { return cmdInfo([]string{pdf}) }); code != 0 || !strings.HasPrefix(text, "1\t") || !strings.Contains(text, "rotate 0") {
		t.Errorf("info text = %q (code %d)", text, code)
	}

	out, code = captureStdout(t, func() int { return cmdText([]string{pdf, "--json"}) })
	var text []pdfops.PageText
	if code != 0 || json.Unmarshal([]byte(out), &text) != nil || len(text) != 1 || text[0].Page != 1 || len(text[0].Runs) == 0 {
		t.Fatalf("text --json = %q (code %d)", out, code)
	}
	var joined string
	for _, r := range text[0].Runs {
		joined += r.Text
		if r.Rect[2] <= r.Rect[0] || r.Rect[3] <= r.Rect[1] || r.Size <= 0 {
			t.Errorf("a run with no extent: %+v", r)
		}
	}
	if !strings.Contains(joined, "Hello nib") {
		t.Errorf("text --json reads %q, want it to hold \"Hello nib\"", joined)
	}
	if lines, code := captureStdout(t, func() int { return cmdText([]string{pdf}) }); code != 0 || !strings.HasPrefix(lines, "1\t") || !strings.Contains(lines, "Hello nib") || strings.Count(lines, "\t") < 6 {
		t.Errorf("text lines = %q (code %d)", lines, code)
	}

	// A document nothing can read is an error, not an empty listing.
	bad := filepath.Join(dir, "bad.pdf")
	if err := os.WriteFile(bad, []byte("not a pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() int{"info": func() int { return cmdInfo([]string{bad}) }, "text": func() int { return cmdText([]string{bad}) }} {
		if _, code := captureStdout(t, run); code == 0 {
			t.Errorf("%s of a file that is not a PDF exited 0", name)
		}
	}
}

// TestTextSaysWhenAPageHoldsTextItCannotRead — a page whose text the document lets nib read only in part is named on
// stderr, so an empty or short listing is never taken for the whole of the page (ADR-176, /pending 918).
func TestTextSaysWhenAPageHoldsTextItCannotRead(t *testing.T) {
	widths := " /FirstChar 32 /LastChar 126 /Widths [" + strings.Repeat("600 ", 95) + "]"
	pdf := testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		4: "<< /Length 38 >>\nstream\nBT /F1 20 Tf 72 700 Td (ABA) Tj ET\n\nendstream",
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+X /Encoding << /Type /Encoding /BaseEncoding /WinAnsiEncoding /Differences [66 /g123] >>" + widths + " >>",
	})
	path := filepath.Join(t.TempDir(), "unread.pdf")
	if err := os.WriteFile(path, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	var out string
	var code int
	errText := captureStderr(t, func() { out, code = captureStdout(t, func() int { return cmdText([]string{path}) }) })
	if code != 0 || !strings.Contains(out, "AA") {
		t.Fatalf("text = %q (code %d), want the readable part AA", out, code)
	}
	if !strings.Contains(errText, "page 1: 1 glyphs could not be read") {
		t.Errorf("stderr = %q, want it to name page 1 and one unread glyph", errText)
	}
}

// TestTextNamesAPageThatSetsNoText — a blank or scanned page is not an error and not silence: stderr says it sets no text.
func TestTextNamesAPageThatSetsNoText(t *testing.T) {
	pdf := testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R >>",
		4: "<< /Length 4 >>\nstream\nq Q\n\nendstream",
	})
	path := filepath.Join(t.TempDir(), "blank.pdf")
	if err := os.WriteFile(path, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	var out string
	var code int
	errText := captureStderr(t, func() { out, code = captureStdout(t, func() int { return cmdText([]string{path}) }) })
	if code != 0 || strings.TrimSpace(out) != "" || !strings.Contains(errText, "page 1: it sets no text") {
		t.Errorf("blank page: code %d, stdout %q, stderr %q", code, out, errText)
	}
}

// TestFillAndFieldsSayWhichFieldsCannotBeFilled — /pending 919 F14. A widget whose /Parent leads nowhere is set aside
// by the fill, which drops a value given to it without an error. `nib fields` says which fields those are, all of
// them (no data is in play); `nib fill` says only the ones its DATA named, by the data's own names, in the window's
// words — and nothing when the data named none, however many the form has. All on stderr: the listing and the
// filled PDF keep stdout.
func TestFillAndFieldsSayWhichFieldsCannotBeFilled(t *testing.T) {
	dir := t.TempDir()
	form := func(orphan bool) string {
		objs := map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [6 0 R] /DR << /Font << /Helv 5 0 R >> >> /DA (/Helv 10 Tf 0 g) >> >>",
			2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Annots [6 0 R] >>",
			5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
			6: "<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (before) /DA (/Helv 10 Tf 0 g) /Rect [10 10 150 30] /P 3 0 R >>",
		}
		name := "clean.pdf"
		if orphan {
			objs[3] = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Annots [6 0 R 9 0 R] >>"
			objs[9] = "<< /Type /Annot /Subtype /Widget /FT /Tx /T (orphan) /Parent 99 0 R /Rect [10 40 70 60] /P 3 0 R >>"
			name = "orphan.pdf"
		}
		p := filepath.Join(dir, name)
		mustWrite(t, p, testpdf.Assemble(objs))
		return p
	}
	record := func(file string, fields ...string) string {
		var tf []string
		for _, f := range fields {
			tf = append(tf, `{"name":"`+f+`","value":"after"}`)
		}
		p := filepath.Join(dir, file)
		mustWrite(t, p, []byte(`{"header":{"version":"pdfcpu v0.16.2","source":"x"},"forms":[{"textfield":[`+strings.Join(tf, ",")+`]}]}`))
		return p
	}
	namesOrphan := record("names-orphan.json", "name", "orphan")
	namesOnly := record("names-only.json", "name")

	run := func(args []string, run func([]string) int) string {
		var code int
		stderr := captureStderr(t, func() { code = run(args) })
		if code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return stderr
	}
	out := filepath.Join(dir, "out.pdf")

	// nib fields: the whole-form statement, exactly when a widget is orphaned.
	if got := run([]string{form(true)}, cmdFields); !strings.Contains(got, "cannot be filled") || !strings.Contains(got, "1 field(s)") || !strings.Contains(got, "orphan") {
		t.Errorf("fields on an orphaned form: stderr %q", got)
	}
	if got := run([]string{form(false)}, cmdFields); strings.Contains(got, "cannot be filled") {
		t.Errorf("fields on a clean form said %q", got)
	}

	// nib fill: the data's own names, in the window's stem.
	got := run([]string{form(true), "--data", namesOrphan, "-o", out}, cmdFill)
	if !strings.Contains(got, unfilledStem) || !strings.Contains(got, "1 field(s)") || !strings.Contains(got, "(orphan)") {
		t.Errorf("fill whose data names the orphan: stderr %q, want the stem %q and (orphan)", got, unfilledStem)
	}
	// The control, and the half that makes the narrowing a claim: the form HAS an orphan and the data does not
	// name it, so there is nothing to say.
	if got := run([]string{form(true), "--data", namesOnly, "-o", out}, cmdFill); got != "" {
		t.Errorf("fill whose data names no orphan said %q on an orphaned form", got)
	}
	if got := run([]string{form(false), "--data", namesOrphan, "-o", out}, cmdFill); got != "" {
		t.Errorf("fill on a clean form said %q", got)
	}

	// Each data path reaches the narrow list, not only JSON: a name the data gives is the XFDF field's, the CSV
	// header's.
	xfdf := filepath.Join(dir, "d.xfdf")
	mustWrite(t, xfdf, []byte(`<?xml version="1.0" encoding="UTF-8"?><xfdf xmlns="http://ns.adobe.com/xfdf/"><fields>`+
		`<field name="name"><value>after</value></field><field name="orphan"><value>after</value></field></fields></xfdf>`))
	if got := run([]string{form(true), "--data", xfdf, "-o", out}, cmdFill); !strings.Contains(got, unfilledStem) || !strings.Contains(got, "(orphan)") {
		t.Errorf("an XFDF fill naming the orphan said %q", got)
	}
	csvNames := filepath.Join(dir, "names.csv")
	mustWrite(t, csvNames, []byte("name,orphan\nx,y\n"))
	if got := run([]string{form(true), "--data", csvNames, "--out-dir", filepath.Join(dir, "merged")}, cmdFill); !strings.Contains(got, unfilledStem) || !strings.Contains(got, "(orphan)") {
		t.Errorf("a CSV merge naming the orphan said %q", got)
	}
	csvOnly := filepath.Join(dir, "only.csv")
	mustWrite(t, csvOnly, []byte("name\nx\n"))
	if got := run([]string{form(true), "--data", csvOnly, "--out-dir", filepath.Join(dir, "merged2")}, cmdFill); got != "" {
		t.Errorf("a CSV merge naming no orphan said %q", got)
	}
}

// Every command door that reaches an outside converter hands it the interruptible context. A bare
// context.Background() there is the defect this replaced: Ctrl-C ended the process and left the converter and its
// directory for the next start's sweep.
func TestNoCommandHandsAConverterABareBackgroundContext(t *testing.T) {
	b, err := os.ReadFile("commands.go")
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		if (strings.Contains(line, "pdfops.Import(") || strings.Contains(line, "pdfops.ConvertPDFAGhostscript(")) &&
			strings.Contains(line, "context.Background()") {
			t.Errorf("commands.go:%d passes context.Background() to a converter door: %s", i+1, strings.TrimSpace(line))
		}
	}
}
