package pdfops

import (
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/pdfread"
	"nib/internal/testpdf"
)

// chainedOpenAction is a one-page document whose open action chains n actions after it.
func chainedOpenAction(n int) []byte {
	next := strings.Repeat("<< /S /JavaScript /JS (x) >> ", n)
	return testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /JavaScript /JS (x) /Next [" + next + "] >> >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	})
}

// TestADestinationWalkThatStopsAtItsBoundAnchorsEverywhere — /pending 1003. The action and outline walks stopped at
// their bounds without a word, so a GoTo past the bound was never seen and a moving paragraph left its destination
// behind. A walk that stops with more to read is now a destination that could be anywhere on the page, and a move
// refuses, as an unreadable rect does.
func TestADestinationWalkThatStopsAtItsBoundAnchorsEverywhere(t *testing.T) {
	anchorsOf := func(pdf []byte) []pageAnchor {
		t.Helper()
		ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
		if err != nil {
			t.Fatal(err)
		}
		pg := pageAt(ctx, nil, 1)
		return destinationAnchors(ctx, pg.Ref.ObjectNumber.Value())
	}
	everywhereIn := func(as []pageAnchor) bool {
		for _, a := range as {
			if a.box == everywhere {
				return true
			}
		}
		return false
	}
	if as := anchorsOf(chainedOpenAction(10)); everywhereIn(as) {
		t.Fatalf("a chain well inside the bound anchors everywhere: %v", as)
	}
	if as := anchorsOf(chainedOpenAction(maxActions + 1)); !everywhereIn(as) {
		t.Errorf("a chain past the bound (%d actions) did not anchor everywhere: %v", maxActions+1, as)
	}
}
