package pdfops

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfread"
	"nib/internal/testpdf"
)

// pathsPage is one page painting n small filled squares after a line of Helvetica text.
func pathsPage(n int) []byte {
	var b bytes.Buffer
	b.WriteString("BT /F1 10 Tf 1 0 0 1 20 780 Tm (Some text) Tj ET\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%d %d 0.5 0.5 re f\n", i%500, (i/500)%700)
	}
	content := b.String()
	return testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	})
}

// TestAPagePastThePathCapIsRefusedByName — /pending 981. Nothing capped the paths one page's walk keeps whole: 300,000
// allocated 1.1 GB in one `ReadPageObjects`. At `maxPagePaths` a page reads; one past it the region reader refuses by
// name, and the export keeps no path and counts the page's shape stage unchecked — never a list cut short.
func TestAPagePastThePathCapIsRefusedByName(t *testing.T) {
	at, past := pathsPage(maxPagePaths), pathsPage(maxPagePaths+1)
	if _, err := ReadPageObjects(at, 1); err != nil {
		t.Fatalf("a page of exactly %d paths was refused: %v", maxPagePaths, err)
	}
	if _, err := ReadPageObjects(past, 1); !errors.Is(err, ErrTooManyPaths) {
		t.Fatalf("a page of %d paths: %v, want ErrTooManyPaths", maxPagePaths+1, err)
	}
	shapes := func(pdf []byte) pageRuns {
		t.Helper()
		ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
		if err != nil {
			t.Fatal(err)
		}
		pr, err := readPageExportShapes(ctx, pageAt(ctx, nil, 1))
		if err != nil {
			t.Fatal(err)
		}
		return pr
	}
	if pr := shapes(at); pr.pathsOver || len(pr.paths) != maxPagePaths {
		t.Fatalf("the export at the cap: over %v, %d paths; want false and %d", pr.pathsOver, len(pr.paths), maxPagePaths)
	}
	pr := shapes(past)
	if !pr.pathsOver || len(pr.paths) != 0 {
		t.Fatalf("the export past the cap: over %v, %d paths; want true and none", pr.pathsOver, len(pr.paths))
	}
	for _, s := range pr.shapes {
		if s.path != -1 {
			t.Fatalf("a piece past the cap names path %d of a list that was not handed on", s.path)
		}
	}
	if l, _ := exportLayoutOf(t, past); l.formulaCounts.VectorBudget != 1 {
		t.Errorf("the export layout past the cap counts %d pages unchecked, want 1", l.formulaCounts.VectorBudget)
	}
}

// TestTheWalkKeepsNoPathPastTheCap — /pending 981: the cap bounds what the walk HOLDS, not only what it hands on. A
// page of twice the cap is walked as the region reader walks it, and the walker keeps exactly `maxPagePaths`.
func TestTheWalkKeepsNoPathPastTheCap(t *testing.T) {
	ctx, err := pdfread.Validated(pathsPage(2*maxPagePaths), model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pg := pageAt(ctx, nil, 1)
	content, err := pdfread.PageContent(ctx, pg.Dict, 1)
	if err != nil {
		t.Fatal(err)
	}
	w := newRunWalker(ctx.XRefTable)
	w.budget = newFormWalkBudget(1)
	w.budget.nextPage()
	w.keepDrawings = true
	w.walk(content, pg.Attrs.Resources, newRunGState(), 0, map[int]bool{})
	if w.pathCount != 2*maxPagePaths || len(w.paths) != maxPagePaths {
		t.Fatalf("the walk met %d paths and kept %d; want %d met and %d kept", w.pathCount, len(w.paths), 2*maxPagePaths, maxPagePaths)
	}
}
