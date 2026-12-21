package server

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"nib/internal/pdfops"
)

// TestADocumentTheDigestRefusesIsA422AtConvene — /pending 967, ADR-072: a document whose shape the content digest
// refuses (too deep to walk, or a page tree two readings order differently) is a refusal about the DOCUMENT, so 422,
// wrapped as `ceremony.Convene` wraps it; any other convene error keeps its 400.
func TestADocumentTheDigestRefusesIsA422AtConvene(t *testing.T) {
	for _, err := range []error{pdfops.ErrDigestUnaffordable, pdfops.ErrPageTreeAmbiguous} {
		wrapped := fmt.Errorf("hash the prepared document: %w", err)
		if got := conveneStatus(wrapped); got != http.StatusUnprocessableEntity {
			t.Errorf("conveneStatus(%v) = %d, want 422", err, got)
		}
	}
	if got := conveneStatus(errors.New("roster: no parties")); got != http.StatusBadRequest {
		t.Errorf("another convene error = %d, want 400", got)
	}
}
