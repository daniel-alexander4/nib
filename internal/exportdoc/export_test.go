package exportdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
	"nib/internal/testpdf"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	for _, f := range testpdf.ExportSet() {
		if f.Name == name {
			return f.PDF
		}
	}
	t.Fatalf("no export fixture %q", name)
	return nil
}

// unreadable is the right-to-left fixture with its /ToUnicode blanked to spaces of the same length (the offsets stand):
// an Identity-H font whose codes Nib cannot read as text.
func unreadable(t *testing.T) []byte {
	t.Helper()
	pdf := fixture(t, "right-to-left")
	key := []byte("/ToUnicode 8 0 R")
	if !bytes.Contains(pdf, key) {
		t.Fatal("setup: the right-to-left fixture has no /ToUnicode to blank")
	}
	return bytes.Replace(pdf, key, bytes.Repeat([]byte(" "), len(key)), 1)
}

// vectorOnly is one page that fills a rectangle: no glyph, no picture.
func vectorOnly() []byte {
	return testpdf.WithContent("0 0 1 rg 100 100 200 200 re f", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
}

// TestTheRefusalsAreNamed — D9's three causes and `empty`, decided once for the route and the command line, for a
// flowing format and the presentation.
func TestTheRefusalsAreNamed(t *testing.T) {
	ctx := context.Background()
	src, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := pdfops.Encrypt(src, "pw")
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"md", "pptx"} {
		t.Run(format, func(t *testing.T) {
			// Stimulus: the plain document is no refusal at all.
			if r, err := Export(ctx, fixture(t, "covered"), format, Options{}); err != nil || Refused(r) != "" || r.Empty || !r.WroteText {
				t.Fatalf("stimulus: the covered fixture = %v, %q, empty %v, text %v; want a plain export", err, Refused(r), r.Empty, r.WroteText)
			}
			if _, err := Export(ctx, enc, format, Options{}); !errors.Is(err, pdfops.ErrEncrypted) {
				t.Errorf("encrypted = %v, want pdfops.ErrEncrypted", err)
			}
			scan, err := Export(ctx, fixture(t, "scanned"), format, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if scan.Report.Pages == 0 || scan.Report.NoTextPages != scan.Report.Pages {
				t.Fatalf("stimulus: the scanned fixture reads %d no-text pages of %d", scan.Report.NoTextPages, scan.Report.Pages)
			}
			if got := Refused(scan); got != CauseNoText || scan.Empty {
				t.Errorf("a scan = %q (empty %v), want no-text with its page still written as a picture", got, scan.Empty)
			}
			// A page that draws a filled box and no glyph and no picture is no scan: nothing to write, `empty` (as at the
			// route), never `no-text` (review W1).
			vec, err := Export(ctx, vectorOnly(), format, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if vec.Report.NoTextPages != vec.Report.Pages || len(vec.Report.ScannedPages) != 0 || !vec.Empty {
				t.Fatalf("stimulus: the drawing reads %d no-text pages of %d, %v scanned, empty %v", vec.Report.NoTextPages, vec.Report.Pages, vec.Report.ScannedPages, vec.Empty)
			}
			if got := Refused(vec); got != CauseEmpty {
				t.Errorf("a page that only draws a box = %q, want empty (it is no scan)", got)
			}
			un, err := Export(ctx, unreadable(t), format, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if un.Report.UnreadGlyphs == 0 {
				t.Fatal("stimulus: the blanked fixture reads no unread glyph")
			}
			if un.Report.ReadGlyphs != 0 {
				t.Errorf("the blanked fixture counts %d glyphs read, want 0", un.Report.ReadGlyphs)
			}
			if got := Refused(un); got != CauseUnreadGlyphs || !un.Empty || un.Body != nil {
				t.Errorf("unreadable = %q (empty %v, %d bytes), want unread-glyphs and nothing written", got, un.Empty, len(un.Body))
			}
		})
	}
}

// TestAFormatWordNotInTheTableIsRefused: the table is the only list.
func TestAFormatWordNotInTheTableIsRefused(t *testing.T) {
	if _, err := Export(context.Background(), fixture(t, "covered"), "md", Options{}); err != nil {
		t.Fatalf("stimulus: md = %v", err)
	}
	if _, err := Export(context.Background(), fixture(t, "covered"), "rtf", Options{}); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("rtf = %v, want ErrUnknownFormat", err)
	}
	if len(Names()) != len(Formats) || Names()[0] != "docx" {
		t.Errorf("Names() = %v", Names())
	}
}

// TestTheRefusalBoundariesHold — the edges of Refused that no fixture sits on (P02.S03 /redproof blind pass): ONE
// unreadable character is enough to name `unread-glyphs`, and `no-text` needs EVERY page to be a scan — a scan beside a
// blank or drawing-only page is `empty`, as at the route.
func TestTheRefusalBoundariesHold(t *testing.T) {
	one := Result{Empty: true, Report: docmodel.Report{Pages: 1, UnreadGlyphs: 1}}
	if got := Refused(one); got != CauseUnreadGlyphs {
		t.Errorf("nothing written and one unreadable character = %q, want %q", got, CauseUnreadGlyphs)
	}
	all := Result{Report: docmodel.Report{Pages: 2, ScannedPages: []int{1, 2}}}
	if got := Refused(all); got != CauseNoText {
		t.Fatalf("stimulus: two pages, both scans, no text = %q, want %q", got, CauseNoText)
	}
	// No pages read at all is nothing to write, never a scan: the empty list of scans is not "every page".
	if got := Refused(Result{Empty: true}); got != CauseEmpty {
		t.Errorf("no pages read = %q, want %q", got, CauseEmpty)
	}
	some := Result{Empty: true, Report: docmodel.Report{Pages: 2, ScannedPages: []int{1}}}
	if got := Refused(some); got != CauseEmpty {
		t.Errorf("one scan beside a page with nothing on it = %q, want %q (not every page is a scan)", got, CauseEmpty)
	}
}

// TestAListPastTheCapSaysItWasCut — the facts cap each page list at MaxFactList and say so, for each list alone.
func TestAListPastTheCapSaysItWasCut(t *testing.T) {
	at := docmodel.Report{}
	for p := 1; p <= MaxFactList; p++ {
		at.FlaggedPages = append(at.FlaggedPages, docmodel.FlaggedPage{Page: p, Cause: "c"})
		at.ScannedPages = append(at.ScannedPages, p)
	}
	if f := FactsOf(at, false, 0); f.Truncated || len(f.FlaggedPages) != MaxFactList || len(f.ScannedPages) != MaxFactList {
		t.Fatalf("stimulus: lists of exactly %d = truncated %v, %d flagged, %d scanned", MaxFactList, f.Truncated, len(f.FlaggedPages), len(f.ScannedPages))
	}
	flagged := docmodel.Report{FlaggedPages: append(append([]docmodel.FlaggedPage{}, at.FlaggedPages...), docmodel.FlaggedPage{Page: MaxFactList + 1, Cause: "c"})}
	if f := FactsOf(flagged, false, 0); !f.Truncated || len(f.FlaggedPages) != MaxFactList {
		t.Errorf("%d flagged pages = truncated %v, %d listed; want the list cut to %d and said", MaxFactList+1, f.Truncated, len(f.FlaggedPages), MaxFactList)
	}
	scanned := docmodel.Report{ScannedPages: append(append([]int{}, at.ScannedPages...), MaxFactList+1)}
	if f := FactsOf(scanned, false, 0); !f.Truncated || len(f.ScannedPages) != MaxFactList {
		t.Errorf("%d scanned pages = truncated %v, %d listed; want the list cut to %d and said", MaxFactList+1, f.Truncated, len(f.ScannedPages), MaxFactList)
	}
}

// TestTheFactsAddTheirPairs — two facts are sums of two reader counts each: covered text is what was surely and what
// was maybe under a cover, hidden text is what a colour or a render mode hid and what an off layer hid (P02.S03
// /redproof: dropping `MaybeCovered` survived every package).
func TestTheFactsAddTheirPairs(t *testing.T) {
	f := FactsOf(docmodel.Report{CoveredText: 1, MaybeCovered: 2, HiddenText: 4, HiddenLayer: 8}, false, 0)
	if f.CoveredText != 3 {
		t.Errorf("coveredText = %d, want 3 (1 covered + 2 maybe covered)", f.CoveredText)
	}
	if f.HiddenText != 12 {
		t.Errorf("hiddenText = %d, want 12 (4 hidden + 8 on an off layer)", f.HiddenText)
	}
	// The read's own two formula counts are carried as they are, and are not D6's degraded (code-review v2.65.0 K1).
	g := FactsOf(docmodel.Report{OverCapFormulas: 3, UnmatchedRules: 5, VectorFormulas: 4, ShapePagesUnchecked: 2}, false, 0)
	if g.FormulasOverCap != 3 || g.FormulaRulesUnmatched != 5 || g.FormulasDegraded != 0 {
		t.Errorf("formulasOverCap %d, formulaRulesUnmatched %d, formulasDegraded %d; want 3, 5, 0", g.FormulasOverCap, g.FormulaRulesUnmatched, g.FormulasDegraded)
	}
	// And the shape stage's two (ADR-234, ADR-235).
	if g.FormulasVectorMaths != 4 || g.FormulaShapePagesUnchecked != 2 {
		t.Errorf("formulasVectorMaths %d, formulaShapePagesUnchecked %d; want 4 and 2", g.FormulasVectorMaths, g.FormulaShapePagesUnchecked)
	}
}

// TestMostlyUnreadTextIsRefused (/pending 1017): a result that has something to write is still refused when more glyphs
// could not be read than could — sheet music writes its title and bar numbers and none of its music. The boundary is
// strict: as many read as unread is an export. A plain document counts the glyphs it read.
func TestMostlyUnreadTextIsRefused(t *testing.T) {
	more := Result{WroteText: true, Report: docmodel.Report{Pages: 2, UnreadGlyphs: 10, ReadGlyphs: 9}}
	if got := Refused(more); got != CauseUnreadGlyphs {
		t.Errorf("10 unread beside 9 read = %q, want %q", got, CauseUnreadGlyphs)
	}
	even := Result{WroteText: true, Report: docmodel.Report{Pages: 2, UnreadGlyphs: 10, ReadGlyphs: 10}}
	if got := Refused(even); got != "" {
		t.Errorf("10 unread beside 10 read = %q, want an export", got)
	}
	plain, err := Export(context.Background(), fixture(t, "covered"), "md", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Report.ReadGlyphs < 10 || Refused(plain) != "" {
		t.Errorf("a plain document reads %d glyphs and is refused %q; want its text counted and an export", plain.Report.ReadGlyphs, Refused(plain))
	}
}

// zipMember is one member of a written package, "" when there is none.
func zipMember(t *testing.T, pkg []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	return ""
}

// TestTheTitleAndAuthorReachEveryFormatThatHasAPlace (/pending 1015): the caller's title and author are in each
// package's own metadata, escaped; with no author none is written, and md and txt have no place for one.
func TestTheTitleAndAuthorReachEveryFormatThatHasAPlace(t *testing.T) {
	where := map[string]struct{ member, title, author string }{
		"epub": {"OEBPS/content.opf", "<dc:title>A &amp; B</dc:title>", "<dc:creator>Ann &lt;Lee&gt;</dc:creator>"},
		"docx": {"docProps/core.xml", "<dc:title>A &amp; B</dc:title>", "<dc:creator>Ann &lt;Lee&gt;</dc:creator>"},
		"pptx": {"docProps/core.xml", "<dc:title>A &amp; B</dc:title>", "<dc:creator>Ann &lt;Lee&gt;</dc:creator>"},
		"odt":  {"meta.xml", "<dc:title>A &amp; B</dc:title>", "<meta:initial-creator>Ann &lt;Lee&gt;</meta:initial-creator>"},
		"html": {"", "<title>A &amp; B</title>", `<meta name="author" content="Ann &lt;Lee&gt;">`},
	}
	for _, format := range Names() {
		if _, has := where[format]; has != Formats[format].Author {
			t.Errorf("the table says %s takes an author = %v; this test finds one written = %v", format, Formats[format].Author, has)
		}
	}
	ctx := context.Background()
	for _, format := range Names() {
		t.Run(format, func(t *testing.T) {
			res, err := Export(ctx, fixture(t, "covered"), format, Options{Title: "A & B", Author: "Ann <Lee>"})
			if err != nil || res.Empty {
				t.Fatalf("stimulus: %v (empty %v)", err, res.Empty)
			}
			bare, err := Export(ctx, fixture(t, "covered"), format, Options{Title: "A & B"})
			if err != nil {
				t.Fatal(err)
			}
			w, ok := where[format]
			if !ok {
				if strings.Contains(string(res.Body), "Ann") {
					t.Errorf("%s has no place for an author and wrote one", format)
				}
				return
			}
			got, gotBare := string(res.Body), string(bare.Body)
			if w.member != "" {
				got, gotBare = zipMember(t, res.Body, w.member), zipMember(t, bare.Body, w.member)
			}
			if !strings.Contains(got, w.title) {
				t.Errorf("the title is not %s in\n%s", w.title, got)
			}
			if !strings.Contains(got, w.author) {
				t.Errorf("the author is not %s in\n%s", w.author, got)
			}
			if strings.Contains(gotBare, "creator") || strings.Contains(gotBare, `name="author"`) {
				t.Errorf("with no author one was written:\n%s", gotBare)
			}
		})
	}
}

// pngOf is a w×h PNG, its header rewritten to claim claimW×claimH (0 keeps the real size).
func pngOf(t *testing.T, w, h, claimW, claimH int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	out := b.Bytes()
	if claimW > 0 {
		binary.BigEndian.PutUint32(out[16:], uint32(claimW))
		binary.BigEndian.PutUint32(out[20:], uint32(claimH))
		binary.BigEndian.PutUint32(out[29:], crc32.ChecksumIEEE(out[12:29])) // IHDR's CRC over its type and data
	}
	return out
}

// TestACoverIsCarriedIntoTheEPUBAndOnlyThere (/pending 1016): the picture is the book's cover-image item, byte for byte;
// a cover for any other format, a picture that is not JPEG or PNG, and one past the pixel bound are refused.
func TestACoverIsCarriedIntoTheEPUBAndOnlyThere(t *testing.T) {
	ctx := context.Background()
	cover := pngOf(t, 12, 16, 0, 0)
	res, err := Export(ctx, fixture(t, "covered"), "epub", Options{Cover: cover})
	if err != nil {
		t.Fatal(err)
	}
	opf := zipMember(t, res.Body, "OEBPS/content.opf")
	if !strings.Contains(opf, `<item id="cover-image" href="cover.png" media-type="image/png" properties="cover-image"/>`) ||
		!strings.Contains(opf, `<meta name="cover" content="cover-image"/>`) {
		t.Errorf("the package names no cover:\n%s", opf)
	}
	if got := zipMember(t, res.Body, "OEBPS/cover.png"); got != string(cover) {
		t.Errorf("the cover's bytes are %d, want the %d given", len(got), len(cover))
	}
	none, err := Export(ctx, fixture(t, "covered"), "epub", Options{})
	if err != nil || strings.Contains(zipMember(t, none.Body, "OEBPS/content.opf"), "cover") {
		t.Errorf("with no cover the package names one (%v)", err)
	}
	if _, err := Export(ctx, fixture(t, "covered"), "docx", Options{Cover: cover}); !errors.Is(err, ErrCoverFormat) {
		t.Errorf("a docx cover = %v, want ErrCoverFormat", err)
	}
	for name, b := range map[string][]byte{
		"gif":          []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"truncated":    cover[:20],
		"over-pixels":  pngOf(t, 4, 4, 7000, 7000),
		"empty":        {},
		"jpeg-garbage": {0xFF, 0xD8, 0xFF, 0x00, 0x01},
	} {
		if _, err := Export(ctx, fixture(t, "covered"), "epub", Options{Cover: b}); !errors.Is(err, ErrCover) {
			t.Errorf("%s: %v, want ErrCover", name, err)
		}
	}
	// A valid picture padded past the byte bound: only that bound refuses it (the header decodes, the pixels are few).
	big := append(pngOf(t, 4, 4, 0, 0), make([]byte, MaxCoverBytes)...)
	if _, err := CoverOf(big); !errors.Is(err, ErrCover) {
		t.Errorf("a cover of %d bytes = %v, want ErrCover", len(big), err)
	}
	if _, err := CoverOf(big[:MaxCoverBytes]); err != nil {
		t.Errorf("a cover of exactly %d bytes = %v, want it carried", MaxCoverBytes, err)
	}
	if c, err := CoverOf(pngOf(t, 4, 4, 5000, 8000)); err != nil || c.Ext != "png" {
		t.Errorf("a cover at exactly the pixel bound = %v, %v; want it carried", c, err)
	}
}
