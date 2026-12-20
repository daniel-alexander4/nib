package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"nib/internal/pdfops"
)

// TestAMissingHelperOnImportIsAnswered503MissingTool — /pending 1001 (1). An import that needs a helper the machine
// lacks answered 400 with no cause, where an export answers the same fact 503 `missing-tool`. Paired with a refusal
// that is not a missing tool, which carries no such cause.
func TestAMissingHelperOnImportIsAnswered503MissingTool(t *testing.T) {
	rec := httptest.NewRecorder()
	writeImportRefusal(rec, fmt.Errorf("wrapped: %w", pdfops.ErrLibreOfficeMissing), "a.docx: ")
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusServiceUnavailable || body["cause"] != "missing-tool" || body["error"] == "" {
		t.Errorf("a missing helper answered %d %v; want 503 with cause missing-tool and a sentence", rec.Code, body)
	}
	rec = httptest.NewRecorder()
	writeImportRefusal(rec, pdfops.ErrNotADocument, "")
	body = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code == http.StatusServiceUnavailable || body["cause"] != "" {
		t.Errorf("a document Nib cannot read answered %d %v; want no missing-tool answer", rec.Code, body)
	}
}
