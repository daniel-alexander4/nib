package pdfops

import (
	"context"
	"errors"
	"testing"
)

// TestAnExportsByteCapIsAnExportsRefusal — /pending 1001 (3). The page-picture writers refused past their byte cap
// with ErrImagePixels, the import sentinel whose sentence says what Nib OPENS; an export's cap is its own.
func TestAnExportsByteCapIsAnExportsRefusal(t *testing.T) {
	w := &boundedWriter{ctx: context.Background(), limit: 4}
	_, err := w.Write([]byte("more than four bytes"))
	if !errors.Is(err, ErrPageImagesTooLarge) || errors.Is(err, ErrImagePixels) {
		t.Errorf("the writer's cap answered %v; want ErrPageImagesTooLarge and not the import's ErrImagePixels", err)
	}
	if _, ferr := finishOne(w, err, "x", "image/tiff"); !errors.Is(ferr, ErrPageImagesTooLarge) {
		t.Errorf("finishOne wrapped the cap's refusal as %v; want it passed through", ferr)
	}
}
