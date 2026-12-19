package pdfops

import (
	"bytes"
	"context"
	"nib/internal/testtool"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nib/internal/testpdf"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// TestPreparePDFARefusesAcroFormDAFont: a form whose widget /AP draws text in a
// non-embedded font (authorTestForm uses Helvetica) must be refused — api.PDFInfo
// reports 0 fonts for it, so this is the gap only the full font-dict sweep closes.
func TestPreparePDFARefusesAcroFormDAFont(t *testing.T) {
	out, blockers, err := PreparePDFA(authorTestForm(t))
	if err != nil {
		t.Fatalf("PreparePDFA: %v", err)
	}
	if out != nil {
		t.Error("expected no output — the AcroForm appearance font isn't embedded")
	}
	if len(blockers) == 0 || !strings.Contains(strings.ToLower(blockers[0]), "embed") {
		t.Fatalf("expected a non-embedded-font blocker, got %v", blockers)
	}
}

// gsToCMYK converts an image PDF to a DeviceCMYK PDF via Ghostscript, to exercise
// CMYK detection on a real CMYK document. Skips when Ghostscript isn't installed.
func gsToCMYK(t *testing.T, pdf []byte) []byte {
	t.Helper()
	if !GhostscriptAvailable() {
		t.Skip("Ghostscript not installed; skipping CMYK fixture")
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "cmyk.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := testtool.Command(t, ghostscriptPath(), "-dBATCH", "-dNOPAUSE", "-dQUIET",
		"-sColorConversionStrategy=CMYK", "-dProcessColorModel=/DeviceCMYK",
		"-sDEVICE=pdfwrite", "-sOutputFile="+out, in)
	if err := cmd.Run(); err != nil {
		t.Fatalf("gs CMYK conversion: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestPreparePDFARefusesCMYK: a DeviceCMYK document is refused (the sRGB
// OutputIntent can't legitimize CMYK). gs-gated via the CMYK fixture.
func TestPreparePDFARefusesCMYK(t *testing.T) {
	img, err := ImagesToPDF([]RasterPage{rasterPage(t, 200, 200)})
	if err != nil {
		t.Fatal(err)
	}
	out, blockers, err := PreparePDFA(gsToCMYK(t, img))
	if err != nil {
		t.Fatalf("PreparePDFA: %v", err)
	}
	if out != nil {
		t.Error("expected no output for a DeviceCMYK document")
	}
	if len(blockers) == 0 || !strings.Contains(strings.ToLower(blockers[0]), "cmyk") {
		t.Fatalf("expected a CMYK blocker, got %v", blockers)
	}
}

// TestPreparePDFA converts an image-only PDF (no fonts → nothing to embed) and
// confirms the output carries the sRGB OutputIntent and the pdfaid XMP, that the
// XMP stream is unfiltered (a PDF/A requirement), and that it still validates as a
// structurally sound PDF.
func TestPreparePDFA(t *testing.T) {
	src, err := ImagesToPDF([]RasterPage{rasterPage(t, 400, 600)})
	if err != nil {
		t.Fatal(err)
	}
	out, blockers, err := PreparePDFA(src)
	if err != nil {
		t.Fatalf("PreparePDFA: %v", err)
	}
	if len(blockers) != 0 {
		t.Fatalf("image-only PDF should convert, got blockers: %v", blockers)
	}

	// Structural sanity: still a valid PDF.
	if err := Validate(out); err != nil {
		t.Fatalf("converted PDF is invalid: %v", err)
	}

	// OutputIntents present in the catalog.
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(out), model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	root, _ := ctx.XRefTable.Catalog()
	if oi, _ := ctx.XRefTable.DereferenceArray(root["OutputIntents"]); len(oi) != 1 {
		t.Fatalf("OutputIntents = %v, want one entry", oi)
	}

	// XMP metadata stream present, unfiltered, carrying the PDF/A identifier.
	md, _, err := ctx.XRefTable.DereferenceStreamDict(root["Metadata"])
	if err != nil || md == nil {
		t.Fatalf("catalog /Metadata missing: %v", err)
	}
	if md.Dict["Filter"] != nil {
		t.Errorf("XMP metadata stream must be unfiltered, got Filter %v", md.Dict["Filter"])
	}
	if err := md.Decode(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pdfaid:part", "<pdfaid:part>2</pdfaid:part>", "pdfaid:conformance"} {
		if !bytes.Contains(md.Content, []byte(want)) {
			t.Errorf("XMP missing %q:\n%s", want, md.Content)
		}
	}

	// The embedded ICC profile is the real sRGB profile.
	if !bytes.Contains(out, []byte("GTS_PDFA1")) {
		t.Error("output missing GTS_PDFA1 OutputIntent subtype")
	}
}

// TestPreparePDFAKeepsTheDocumentsTitle — `/pending 503`. The PDF/A packet replaces the catalog's, and it
// carried only the identification: a titled document lost `dc:title` and kept `DisplayDocTitle true`.
func TestPreparePDFAKeepsTheDocumentsTitle(t *testing.T) {
	src, err := ImagesToPDF([]RasterPage{rasterPage(t, 400, 600)})
	if err != nil {
		t.Fatal(err)
	}
	const escaped = "Lease &amp; &lt;Schedule A&gt;"
	titled, err := SetTitle(src, "Lease & <Schedule A>")
	if err != nil {
		t.Fatal(err)
	}
	if p := catalogPacket(t, titled); !strings.Contains(p, escaped) {
		t.Fatalf("setup: the titled document's own packet does not carry the title:\n%s", p)
	}
	out, blockers, err := PreparePDFA(titled)
	if err != nil || len(blockers) != 0 {
		t.Fatalf("PreparePDFA: err=%v blockers=%v", err, blockers)
	}
	p := catalogPacket(t, out)
	if !strings.Contains(p, "<pdfaid:part>2</pdfaid:part>") {
		t.Fatalf("setup: the converted packet is not the PDF/A one:\n%s", p)
	}
	if !strings.Contains(p, `<dc:title><rdf:Alt><rdf:li xml:lang="x-default">`+escaped+`</rdf:li></rdf:Alt></dc:title>`) {
		t.Errorf("the PDF/A packet dropped the document's title while its viewer preferences still ask for it:\n%s", p)
	}
	if verapdfPath() != "" {
		requireVeraPDFCompliant(t, out, "2b")
	}
}

// TestPreparePDFARefusesNonEmbeddedFonts: a document that references a font
// without embedding it (testpdf.Text uses the standard-14 Courier) cannot be made
// conformant, so PreparePDFA refuses it with a font blocker and no output.
func TestPreparePDFARefusesNonEmbeddedFonts(t *testing.T) {
	src, err := testpdf.Text("not embedded")
	if err != nil {
		t.Fatal(err)
	}
	out, blockers, err := PreparePDFA(src)
	if err != nil {
		t.Fatalf("PreparePDFA: %v", err)
	}
	if out != nil {
		t.Error("expected no output when fonts cannot be embedded")
	}
	if len(blockers) == 0 || !strings.Contains(strings.ToLower(blockers[0]), "embed") {
		t.Fatalf("expected a non-embedded-font blocker, got %v", blockers)
	}
}

// TestPreparePDFARefusesEncrypted: an encrypted document is refused with a clear
// blocker rather than a raw engine error.
func TestPreparePDFARefusesEncrypted(t *testing.T) {
	src, err := ImagesToPDF([]RasterPage{rasterPage(t, 200, 200)})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := Encrypt(src, "secret")
	if err != nil {
		t.Fatal(err)
	}
	out, blockers, err := PreparePDFA(enc)
	if err != nil {
		t.Fatalf("PreparePDFA on encrypted input should not hard-error, got %v", err)
	}
	if out != nil {
		t.Error("expected no output for an encrypted document")
	}
	if len(blockers) == 0 || !strings.Contains(strings.ToLower(blockers[0]), "password") {
		t.Fatalf("expected a password blocker, got %v", blockers)
	}
}
