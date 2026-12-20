package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nib/internal/pdfops"
	"nib/internal/sign"
)

// TestASaveThatErasesASignatureIsRefusedBeforeTheFileIsTouched — /pending 993. Save installs the window's bytes without
// `commitMutation`, so the signature-erasure door was never asked: a signed document saved as bytes with no signature
// left in them was written over the user's file. A save that keeps the signature, broken or not, still saves.
func TestASaveThatErasesASignatureIsRefusedBeforeTheFileIsTouched(t *testing.T) {
	signed := signedFixture(t)
	erasing, err := pdfops.Collect(signed, []string{"2", "1"})
	if err != nil {
		t.Fatal(err)
	}
	breaking, err := pdfops.Rotate(signed, []string{"1"}, 90)
	if err != nil {
		t.Fatal(err)
	}
	if sign.HasSignatureBlob(erasing) || !sign.HasSignatureBlob(breaking) {
		t.Fatal("setup: Collect must erase the signature and Rotate keep it")
	}
	save := func(t *testing.T, posted []byte) (int, string, []byte) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "signed.pdf")
		if err := os.WriteFile(path, signed, 0o600); err != nil {
			t.Fatal(err)
		}
		s := &Server{epoch: "test-epoch"}
		doc := newPathDoc(path, signed)
		s.mu.Lock()
		s.registerLocked(doc)
		s.mu.Unlock()
		rec := httptest.NewRecorder()
		s.handleSave(rec, httptest.NewRequest(http.MethodPost, "/api/save", bytes.NewReader(posted)))
		disk, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return rec.Code, rec.Body.String(), disk
	}
	if code, body, disk := save(t, erasing); code != http.StatusConflict || !bytes.Equal(disk, signed) {
		t.Errorf("a save erasing the signature = %d %s, file unchanged %v; want 409 and the file as it was", code, body, bytes.Equal(disk, signed))
	}
	if code, body, disk := save(t, breaking); code != http.StatusOK || !sign.HasSignatureBlob(disk) {
		t.Errorf("a save keeping the signature = %d %s; want 200 and the signature on disk", code, body)
	}
}
