package pdfops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// mcidFixture is taggedFixture's page with more marked content: an MCID its row has no slot for (4) and one named in
// the page's /Properties (named), so the allocator must read both shapes.
func mcidFixture(named int) []byte {
	content := "/P <</MCID 0>> BDC\nBT /F1 24 Tf 72 700 Td (Tagged heading) Tj ET\nEMC\n" +
		"/Span <</MCID 4>> BDC\nBT /F1 12 Tf 72 600 Td (left with no slot) Tj ET\nEMC\n" +
		"/Span /MC0 BDC\nBT /F1 12 Tf 72 500 Td (named) Tj ET\nEMC\n"
	return assembleFixture(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /StructTreeRoot 7 0 R /Lang (en-GB) >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> "+
			"/Properties << /MC0 << /MCID %d >> >> >> /Contents 4 0 R /StructParents 0 >>", named),
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		7: "<< /Type /StructTreeRoot /K [8 0 R] /ParentTree 9 0 R /ParentTreeNextKey 1 >>",
		8: "<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R /K [0] >>",
		9: "<< /Nums [0 [8 0 R]] >>",
	})
}

// /pending 971 (1): a new marked-content sequence takes an MCID past every one the page's content already marks, not
// the row's length — the row has one slot, the content marks 0, 4 and (by name) 6, so the next is 7, and the one after
// it 8 (the content is read once, the row then leads).
func TestANewMCIDIsPastEveryMCIDTheContentAlreadyMarks(t *testing.T) {
	var got []int
	_, err := writeMutatedTree(t, mcidFixture(6), func(ctx *model.Context, tree *structTree) error {
		for i := 0; i < 2; i++ {
			mcid, _, aerr := addMarkedElementUnder(ctx, tree, 1, "Span", nil)
			if aerr != nil {
				return aerr
			}
			got = append(got, mcid)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != 7 || got[1] != 8 {
		t.Errorf("new MCIDs = %v, want [7 8] — a duplicate MCID puts two sequences under one element", got)
	}
	// The pair: a page whose content marks nothing past its row still takes the row's length.
	_, err = writeMutatedTree(t, taggedFixture(), func(ctx *model.Context, tree *structTree) error {
		mcid, _, aerr := addMarkedElementUnder(ctx, tree, 1, "Span", nil)
		if aerr == nil && mcid != 1 {
			t.Errorf("on a page whose content marks only MCID 0, the new MCID is %d, want 1", mcid)
		}
		return aerr
	})
	if err != nil {
		t.Fatal(err)
	}
}

// /pending 971 (1): an MCID the content names past maxPageMCID is refused, never padded to.
func TestAnMCIDPastTheCapIsRefusedNotPaddedTo(t *testing.T) {
	_, err := writeMutatedTree(t, mcidFixture(maxPageMCID+5), func(ctx *model.Context, tree *structTree) error {
		_, _, aerr := addMarkedElementUnder(ctx, tree, 1, "Span", nil)
		return aerr
	})
	if err == nil || !strings.Contains(err.Error(), "past the") {
		t.Errorf("err = %v, want the cap's refusal", err)
	}
}

// /pending 971 (4): adding an MCID to an element reads the page's row through pageRow, which refuses a row that is a
// single element — the length read took it as an empty row and gave out MCID 0.
func TestAddingAnMCIDToAnElementRefusesASingleElementRow(t *testing.T) {
	doc := strings.Replace(string(taggedFixture()), "/Nums [0 [8 0 R]]", "/Nums [0 8 0 R]", 1)
	_, err := writeMutatedTree(t, []byte(doc), func(ctx *model.Context, tree *structTree) error {
		_, aerr := addMCIDTo(ctx, tree, 1, *types.NewIndirectRef(8, 0))
		return aerr
	})
	if err == nil || !strings.Contains(err.Error(), "single element") {
		t.Errorf("err = %v, want the single-element row refused", err)
	}
}

// fakeScanner is a scanimage that writes page 1 and, when second is true, leaves an empty page 2 beside it — a stack
// whose second page the tool started and never wrote.
func fakeScanner(t *testing.T, second bool) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "scanimage")
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  case \"$a\" in\n    --output-file=*)\n      out=\"${a#--output-file=}\"\n      printf page > \"$out\"\n"
	if second {
		script += "      : > \"${out%page-001.png}page-002.png\"\n"
	}
	script += "      ;;\n  esac\ndone\n"
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// /pending 971 (3): a page file the tool left empty past the first refuses the scan whole (the first is already
// `runConvertPickOK`'s "produced no output"); a stack of written pages is kept.
func TestAScanWithAnEmptyPageIsRefusedWhole(t *testing.T) {
	o := ScanOptions{Device: "test:0", DPI: 100, Mode: "Gray"}
	if _, err := scanOnce(context.Background(), fakeScanner(t, true), o); !errors.Is(err, ErrScanPageUnreadable) {
		t.Errorf("an empty second page: err = %v, want ErrScanPageUnreadable", err)
	}
	pages, err := scanOnce(context.Background(), fakeScanner(t, false), o)
	if err != nil || len(pages) != 1 {
		t.Errorf("a written page: %d page(s), err %v; want 1, nil", len(pages), err)
	}
}

// /pending 971 (5): one batch of tag edits is bounded, and the bound is said; a batch at the bound is not refused for
// its size.
func TestABatchOfTagEditsPastTheCapIsRefused(t *testing.T) {
	doc := manyParagraphs(1)
	over := make([]StructureEdit, maxStructureEdits+1)
	for i := range over {
		over[i] = StructureEdit{Kind: "alt", Element: firstParagraph, Value: "a"}
	}
	if _, err := EditStructure(doc, over); !errors.Is(err, ErrTagsReview) || !strings.Contains(err.Error(), "smaller batches") {
		t.Errorf("a batch past the cap: err = %v, want ErrTagsReview naming the cap", err)
	}
	if _, err := EditStructure(doc, over[:maxStructureEdits]); err != nil && strings.Contains(err.Error(), "smaller batches") {
		t.Errorf("a batch at the cap was refused for its size: %v", err)
	}
}
