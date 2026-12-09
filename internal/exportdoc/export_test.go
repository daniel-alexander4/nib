package exportdoc

import (
	"bytes"
	"context"
	"errors"
	"os"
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
			if r, err := Export(ctx, fixture(t, "covered"), format, ""); err != nil || Refused(r) != "" || r.Empty || !r.WroteText {
				t.Fatalf("stimulus: the covered fixture = %v, %q, empty %v, text %v; want a plain export", err, Refused(r), r.Empty, r.WroteText)
			}
			if _, err := Export(ctx, enc, format, ""); !errors.Is(err, pdfops.ErrEncrypted) {
				t.Errorf("encrypted = %v, want pdfops.ErrEncrypted", err)
			}
			scan, err := Export(ctx, fixture(t, "scanned"), format, "")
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
			vec, err := Export(ctx, vectorOnly(), format, "")
			if err != nil {
				t.Fatal(err)
			}
			if vec.Report.NoTextPages != vec.Report.Pages || len(vec.Report.ScannedPages) != 0 || !vec.Empty {
				t.Fatalf("stimulus: the drawing reads %d no-text pages of %d, %v scanned, empty %v", vec.Report.NoTextPages, vec.Report.Pages, vec.Report.ScannedPages, vec.Empty)
			}
			if got := Refused(vec); got != CauseEmpty {
				t.Errorf("a page that only draws a box = %q, want empty (it is no scan)", got)
			}
			un, err := Export(ctx, unreadable(t), format, "")
			if err != nil {
				t.Fatal(err)
			}
			if un.Report.UnreadGlyphs == 0 {
				t.Fatal("stimulus: the blanked fixture reads no unread glyph")
			}
			if got := Refused(un); got != CauseUnreadGlyphs || !un.Empty || un.Body != nil {
				t.Errorf("unreadable = %q (empty %v, %d bytes), want unread-glyphs and nothing written", got, un.Empty, len(un.Body))
			}
		})
	}
}

// TestAFormatWordNotInTheTableIsRefused: the table is the only list.
func TestAFormatWordNotInTheTableIsRefused(t *testing.T) {
	if _, err := Export(context.Background(), fixture(t, "covered"), "md", ""); err != nil {
		t.Fatalf("stimulus: md = %v", err)
	}
	if _, err := Export(context.Background(), fixture(t, "covered"), "rtf", ""); !errors.Is(err, ErrUnknownFormat) {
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
