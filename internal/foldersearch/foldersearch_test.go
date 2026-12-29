package foldersearch

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"nib/internal/testpdf"
)

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func textPDF(t *testing.T, pages ...string) []byte {
	t.Helper()
	b, err := testpdf.Text(pages...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A folder with every kind of file the search meets: matches on a page in a sub-folder, a match written with other
// case and spacing, a hidden folder, a link out of the folder, a scan, an encrypted file, and one that is not a PDF.
func folder(t *testing.T) string {
	t.Helper()
	Forget()
	dir := t.TempDir()
	outside := t.TempDir()
	write(t, filepath.Join(dir, "a.pdf"), textPDF(t, "cover page", "the Lease Agreement for the house"))
	write(t, filepath.Join(dir, "sub", "b.PDF"), textPDF(t, "a LEASE    agreement"))
	write(t, filepath.Join(dir, "sub", "notes.txt"), []byte("lease agreement"))
	write(t, filepath.Join(dir, ".hidden", "c.pdf"), textPDF(t, "lease agreement"))
	write(t, filepath.Join(outside, "d.pdf"), textPDF(t, "lease agreement"))
	if err := os.Symlink(filepath.Join(outside, "d.pdf"), filepath.Join(dir, "link.pdf")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "scan.pdf"), testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>",
		4: "<< /Length 15 >>\nstream\n0 0 m 90 90 l S\nendstream",
	}))
	conf := model.NewAESConfiguration("user", "owner", 256)
	conf.Cmd = model.ENCRYPT
	var enc bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(textPDF(t, "lease agreement")), &enc, conf); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "locked.pdf"), enc.Bytes())
	write(t, filepath.Join(dir, "broken.pdf"), []byte("not a pdf at all"))
	return dir
}

func TestASearchFindsTheWordsInEveryPDFAndNamesWhatItCouldNotRead(t *testing.T) {
	dir := folder(t)
	res, err := Search(context.Background(), dir, "lease agreement", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 2 {
		t.Fatalf("hits %+v, want a.pdf page 2 and sub/b.PDF page 1", res.Hits)
	}
	if h := res.Hits[0]; h.Path != filepath.Join(dir, "a.pdf") || h.Page != 2 || h.Count != 1 || !strings.Contains(h.Snippet, "lease agreement for the house") {
		t.Errorf("first hit %+v", h)
	}
	if h := res.Hits[1]; h.Path != filepath.Join(dir, "sub", "b.PDF") || h.Page != 1 {
		t.Errorf("second hit %+v: case and spacing should not matter", h)
	}
	got := map[string]string{}
	for _, s := range res.Skipped {
		got[filepath.Base(s.Path)] = s.Cause
	}
	want := map[string]string{"scan.pdf": CauseNoText, "locked.pdf": CauseEncrypted, "broken.pdf": CauseUnreadable}
	if len(got) != len(want) {
		t.Errorf("skipped %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s skipped as %q, want %q", k, got[k], v)
		}
	}
	if res.Files != 2 || res.Stopped != "" {
		t.Errorf("read %d files, stopped %q; want 2 and not stopped", res.Files, res.Stopped)
	}
	// Nothing hidden and nothing reached through a link was looked at.
	for _, h := range res.Hits {
		if strings.Contains(h.Path, ".hidden") || strings.HasSuffix(h.Path, "link.pdf") {
			t.Errorf("searched %s", h.Path)
		}
	}
}

func TestASearchStopsAtItsCapsAndSaysWhich(t *testing.T) {
	dir := folder(t)
	if res, _ := Search(context.Background(), dir, "lease agreement", Options{MaxHits: 1}); res.Stopped != StopHits || len(res.Hits) != 1 {
		t.Errorf("hit cap: %+v", res)
	}
	if res, _ := Search(context.Background(), dir, "lease agreement", Options{MaxFiles: 1}); res.Stopped != StopFiles {
		t.Errorf("file cap: stopped %q", res.Stopped)
	}
	res, _ := Search(context.Background(), dir, "lease agreement", Options{MaxFileBytes: 10})
	if len(res.Hits) != 0 || len(res.Skipped) == 0 || res.Skipped[0].Cause != CauseTooLarge {
		t.Errorf("size cap: %+v", res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if res, _ := Search(ctx, dir, "lease agreement", Options{}); res.Stopped != StopTime || res.Files != 0 {
		t.Errorf("an ended context: %+v", res)
	}
	if _, err := Search(context.Background(), dir, "   ", Options{}); err != ErrNoQuery {
		t.Errorf("an empty query: %v", err)
	}
	if _, err := Search(context.Background(), filepath.Join(dir, "a.pdf"), "x", Options{}); err != ErrNotAFolder {
		t.Errorf("a file for a folder: %v", err)
	}
}

// The cache answers for a file only while it is as it was: a changed file is read again.
func TestASearchRereadsAFileThatChanged(t *testing.T) {
	dir := folder(t)
	p := filepath.Join(dir, "a.pdf")
	if res, _ := Search(context.Background(), dir, "house", Options{}); len(res.Hits) != 1 {
		t.Fatalf("first search: %+v", res.Hits)
	}
	write(t, p, textPDF(t, "a different document entirely"))
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	if res, _ := Search(context.Background(), dir, "house", Options{}); len(res.Hits) != 0 {
		t.Errorf("a changed file still answers from what it held: %+v", res.Hits)
	}
	if res, _ := Search(context.Background(), dir, "different document", Options{}); len(res.Hits) != 1 {
		t.Errorf("the changed file's new words are not found: %+v", res.Hits)
	}
}

// A search reads eight folders down and no further, so a folder holding a deep tree costs a bounded walk.
func TestASearchReadsEightFoldersDownAndNoFurther(t *testing.T) {
	Forget()
	dir := t.TempDir()
	deep := dir
	for i := 1; i <= 9; i++ {
		deep = filepath.Join(deep, "d")
		if i == 8 {
			write(t, filepath.Join(deep, "eight.pdf"), textPDF(t, "lease agreement"))
		}
	}
	write(t, filepath.Join(deep, "nine.pdf"), textPDF(t, "lease agreement"))
	res, err := Search(context.Background(), dir, "lease agreement", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) != 1 || filepath.Base(res.Hits[0].Path) != "eight.pdf" {
		t.Errorf("hits %+v, want eight.pdf alone", res.Hits)
	}
}
