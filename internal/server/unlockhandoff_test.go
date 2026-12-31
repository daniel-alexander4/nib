package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nib/internal/gate"
	"nib/internal/instance"
	"nib/internal/sign"
	"nib/internal/testpdf"
)

// docsOf reads the open documents under the lock.
func docsOf(s *Server) []*document {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*document(nil), s.docs...)
}

// waitDocs waits for n documents, or fails.
func waitDocs(t *testing.T, s *Server, n int, within time.Duration) {
	t.Helper()
	for deadline := time.Now().Add(within); len(docsOf(s)) != n; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d documents after %v, want %d", len(docsOf(s)), within, n)
		}
	}
}

// /pending 970 (1): the unlock answers while a queued conversion waits for the gate, and what the drain opens is told
// to the windows — a PDF as well as a conversion, because the page that unlocked may have read /api/docs already.
func TestAnUnlockDoesNotWaitForTheConversionsItQueued(t *testing.T) {
	needLibreOffice(t)
	g := gate.New(1, 4)
	useGate(t, g)
	ts, srv := startServerWith(t)
	srv.SetHandoffSecret("secret")
	srv.windows.n.Store(1) // the unlock page is a window
	c := newClient(t)
	dir := t.TempDir()
	docx := filepath.Join(dir, "letter.docx")
	if err := os.WriteFile(docx, testpdf.MinimalDocx("queued while locked"), 0o600); err != nil {
		t.Fatal(err)
	}
	plain := pdfOnDisk(t)
	for _, p := range []string{plain, docx} {
		if _, out := handoffTo(t, ts, c, "secret", p); out.Result != "queued" {
			t.Fatalf("setup: a hand-off to a locked Nib = %q, want queued", out.Result)
		}
	}
	release, err := g.Acquire(context.Background()) // the one slot is busy: the conversion must wait
	if err != nil {
		t.Fatal(err)
	}
	// Released on a timer, so an unlock that waits for the conversion is slow rather than stuck.
	held := 6 * time.Second
	time.AfterFunc(held, release)
	start := time.Now()
	authedClient(t, ts)
	if took := time.Since(start); took >= held {
		t.Fatalf("the unlock took %v: it waited for a queued conversion to get the gate", took)
	}
	waitDocs(t, srv, 2, 2*time.Minute)
	// A document is listed before its window is told of it, so the telling is waited for and not read at once.
	var plainTold, docxTold bool
	for deadline := time.Now().Add(10 * time.Second); !(plainTold && docxTold) && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, ev := range srv.push.since(0) {
			plainTold = plainTold || ev.result == "opened" && ev.imported.from == ""
			docxTold = docxTold || ev.result == "opened" && ev.imported.from == "letter.docx"
		}
	}
	if !plainTold || !docxTold {
		t.Errorf("the windows were told the PDF %v and the conversion %v, want both — a page that read /api/docs before the drain finished never shows them", plainTold, docxTold)
	}
}

// /pending 970 (2): a file converted on a hand-off and handed off again is the tab already open, as a PDF is (D16).
func TestAConvertedHandoffHandedOffAgainFocusesIt(t *testing.T) {
	ts, srv := startServerWith(t)
	c, _ := authedClient(t, ts)
	srv.SetHandoffSecret("secret")
	png := writeImportable(t, "photo.png")
	if _, out := handoffTo(t, ts, c, "secret", png); out.Result != "opened" {
		t.Fatalf("first hand-off of a photo = %q", out.Result)
	}
	if _, out := handoffTo(t, ts, c, "secret", png); out.Result != "focused" {
		t.Errorf("the same photo handed off again = %q, want focused", out.Result)
	}
	if n := len(docsOf(srv)); n != 1 {
		t.Errorf("%d documents open, want 1 — two tabs of one file, and whichever is saved last wins", n)
	}
	// The pair: a converted document saved under a path of its own answers by that path only.
	d := docsOf(srv)[0]
	if !d.holdsPath(png) {
		t.Fatal("setup: the converted document does not answer for its source")
	}
	d.path = filepath.Join(t.TempDir(), "photo.pdf")
	if d.holdsPath(png) {
		t.Error("a converted document with a path of its own still answers for the photo")
	}
}

// /pending 970 (3): a save built on a revision the document has moved past is refused before the file is written,
// and the save that names the current revision — the window, after asking — goes through.
func TestASaveBuiltOnAMovedDocumentIsRefusedBeforeTheWrite(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	path := pdfOnDisk(t)
	dr := openByPath(t, ts.URL, c, csrf, path)
	onDisk, _ := os.ReadFile(path)
	// A commit the window did not see: another window's page operation, say.
	form, err := testpdf.Form()
	if err != nil {
		t.Fatal(err)
	}
	moved := append(append([]byte(nil), form...), "\n% moved in Nib\n"...)
	srv.mu.Lock()
	doc := srv.docs[0]
	doc.install(moved, sign.Verify(moved))
	now := doc.rev
	srv.mu.Unlock()
	mine := append(append([]byte(nil), form...), "\n% the window's copy\n"...)
	resp := writeDoc(t, c, csrf, fmt.Sprintf("%s/api/save?baseRev=%d", ts.URL, dr.Rev), dr.ID, mine)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("a save on revision %d of a document at %d = %d, want 409", dr.Rev, now, resp.StatusCode)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, onDisk) {
		t.Fatal("the refused save wrote the file")
	}
	if got := srv.docBytes(doc); !bytes.Equal(got, moved) {
		t.Fatal("the refused save replaced the document's bytes")
	}
	resp = writeDoc(t, c, csrf, fmt.Sprintf("%s/api/save?baseRev=%d", ts.URL, now), dr.ID, mine)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a save naming the current revision = %d, want 200", resp.StatusCode)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, mine) {
		t.Error("the save naming the current revision did not write the file")
	}
	resp = writeDoc(t, c, csrf, ts.URL+"/api/save?baseRev=x", dr.ID, mine)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a baseRev that is not a number = %d, want 400", resp.StatusCode)
	}
}

// /pending 970 (4): a hand-off that stopped the idle grace and ended with no window arms it again — here a hand-off
// whose body cannot be read, which answers 400 and opens nothing.
func TestAHandoffThatOpensNothingLeavesTheIdleExitArmed(t *testing.T) {
	ts, s := startServerWith(t)
	s.SetHandoffSecret("secret")
	s.ArmIdleExit(true)
	graceAfterAWindow(t, ts.URL, s)
	if !s.idleGraceRunning() {
		t.Fatal("setup: no grace after the window left")
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/handoff", bytes.NewReader([]byte("not json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(instance.HeaderHandoff, "secret")
	resp, err := newClient(t).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("setup: an unreadable hand-off = %d, want 400", resp.StatusCode)
	}
	if !s.idleGraceRunning() {
		t.Error("the hand-off stopped the grace and nothing armed it again: this Nib stays up with no window for good")
	}
}
