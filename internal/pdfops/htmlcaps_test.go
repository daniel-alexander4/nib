package pdfops

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// declaredSize is what an EPUB's members declare together: the figure ziputil.Open holds DecodedBytes against.
func declaredSize(files map[string]string, order []string) uint64 {
	var n uint64
	for _, name := range order {
		n += uint64(len(files[name]))
	}
	return n
}

// withEPUBBudget runs f with the EPUB archive budget set to exactly what the package declares, so one member read
// twice passes it.
func withEPUBBudget(t *testing.T, mutate func(map[string]string, *[]string), f func(book []byte)) {
	t.Helper()
	var files map[string]string
	var order []string
	book := epubZip(t, func(fs map[string]string, o *[]string) {
		if mutate != nil {
			mutate(fs, o)
		}
		files, order = fs, append([]string(nil), *o...)
	})
	old := epubLimits
	epubLimits.DecodedBytes = declaredSize(files, order)
	defer func() { epubLimits = old }()
	f(book)
}

// /pending 969 (1): a book whose reads pass the running budget is refused, not opened as the chapters read before it.
func TestAnEPUBWhoseReadsPassTheBudgetIsRefused(t *testing.T) {
	// The manifest names chapter two as a picture too, so it is read twice: once tried as a picture, once as text.
	withEPUBBudget(t, func(fs map[string]string, _ *[]string) {
		fs["OEBPS/content.opf"] = strings.Replace(fs["OEBPS/content.opf"], "</manifest>", `<item id="x" href="text/ch2.xhtml" media-type="image/png"/></manifest>`, 1)
	}, func(book []byte) {
		_, skipped, err := epubToHTMLCounted(book)
		if !errors.Is(err, ErrPackageTooBig) {
			t.Fatalf("a book whose second read of a chapter spends the budget = %v (%d chapters skipped), want ErrPackageTooBig", err, skipped)
		}
	})
	// The pair: the same budget, nothing read twice, opens whole.
	withEPUBBudget(t, nil, func(book []byte) {
		if _, skipped, err := epubToHTMLCounted(book); err != nil || skipped != 0 {
			t.Fatalf("an ordinary book at an exact budget = %v, %d skipped", err, skipped)
		}
	})
}

// /pending 969 (2): one picture the manifest names many times is read once.
func TestARepeatedManifestPictureIsReadOnce(t *testing.T) {
	withEPUBBudget(t, func(fs map[string]string, _ *[]string) {
		var items strings.Builder
		for i := range 40 {
			items.WriteString(`<item id="again` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `" href="img/a.png" media-type="image/png"/>`)
		}
		fs["OEBPS/content.opf"] = strings.Replace(fs["OEBPS/content.opf"], "</manifest>", items.String()+"</manifest>", 1)
	}, func(book []byte) {
		page, skipped, err := epubToHTMLCounted(book)
		if err != nil || skipped != 0 {
			t.Fatalf("a picture named 41 times = %v (%d skipped): it was read more than once", err, skipped)
		}
		if strings.Count(string(page), "data:image/png;base64,") != 2 {
			t.Errorf("the picture is not where both chapters draw it")
		}
	})
}

// /pending 969 (3): an EPUB is read by name, so a name a path would misread refuses it, and so do two names that
// read as one member.
func TestAnEPUBWithANameAPathWouldMisreadIsRefused(t *testing.T) {
	unsafe := epubZip(t, func(fs map[string]string, o *[]string) {
		fs[`OEBPS\ch3.xhtml`] = "<html><body>three</body></html>"
		*o = append(*o, `OEBPS\ch3.xhtml`)
	})
	if err := inspectPackage(bytes.NewReader(unsafe), int64(len(unsafe)), epubFormat(t)); !errors.Is(err, ErrArchiveRefused) {
		t.Errorf("inspecting a book with a backslash name = %v, want ErrArchiveRefused", err)
	}
	if _, _, err := epubToHTMLCounted(unsafe); !errors.Is(err, ErrPackageTooBig) {
		t.Errorf("reading a book with a backslash name = %v, want a refusal", err)
	}
	twice := epubZip(t, func(fs map[string]string, o *[]string) {
		fs["OEBPS//ch1.xhtml"] = "<html><body>an impostor</body></html>"
		*o = append(*o, "OEBPS//ch1.xhtml")
	})
	if _, _, err := epubToHTMLCounted(twice); !errors.Is(err, ErrPackageUnreadable) {
		t.Errorf("a book with two members named as one chapter = %v, want ErrPackageUnreadable", err)
	}
	// The pair: the ordinary book passes both.
	ok := epubZip(t, nil)
	if err := inspectPackage(bytes.NewReader(ok), int64(len(ok)), epubFormat(t)); err != nil {
		t.Errorf("inspecting an ordinary book = %v", err)
	}
}

func epubFormat(t *testing.T) Format {
	t.Helper()
	f, ok := FormatForExt("epub")
	if !ok {
		t.Fatal("no epub row")
	}
	return f
}

// /pending 969 (4): the one parse door holds a page to a size and a tag count, refusing by its own sentence as a
// package refusal.
func TestAPagePastTheParseCapsIsRefusedInItsOwnWords(t *testing.T) {
	oldTags, oldBytes := htmlPageTags, htmlPageBytes
	defer func() { htmlPageTags, htmlPageBytes = oldTags, oldBytes }()
	htmlPageTags = 10
	if _, _, err := sanitizeHTML([]byte(strings.Repeat("<b>", 10))); err != nil {
		t.Fatalf("a page at the tag cap = %v", err)
	}
	_, _, err := sanitizeHTML([]byte(strings.Repeat("<b>", 11)))
	if !errors.Is(err, ErrPageTooBig) || !errors.Is(err, ErrPackageTooBig) || !strings.Contains(err.Error(), "web page is too large") {
		t.Fatalf("a page past the tag cap = %v, want ErrPageTooBig (an ErrPackageTooBig) in its own words", err)
	}
	htmlPageTags = oldTags
	htmlPageBytes = 100
	if _, _, err := sanitizeHTML(bytes.Repeat([]byte("x"), 101)); !errors.Is(err, ErrPageTooBig) {
		t.Fatalf("a page past the byte cap = %v", err)
	}
	if got := refusalCause(err); got != "cap:archive" {
		t.Errorf("the refusal is counted as %q, want cap:archive", got)
	}
}

// /pending 969 (5): the import door does not start a browser before its gate. With the import's context already
// ended, the gate refuses at once and the browser is never run.
func TestTheImportDoorStartsNoBrowserBeforeItsGate(t *testing.T) {
	needShell(t)
	resetRenderCache(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	stub := filepath.Join(dir, "chromium")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\ntouch "+marker+"\nsleep 4\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := browserPath
	browserPath = func() string { return stub }
	defer func() { browserPath = old }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	page := []byte("<!doctype html><html><body><p>hello</p></body></html>")
	start := time.Now()
	_, err := Import(ctx, bytes.NewReader(page), int64(len(page)), "page.html", ImportOptions{})
	if err == nil {
		t.Fatal("an import on an ended context succeeded")
	}
	if _, serr := os.Stat(marker); serr == nil {
		t.Fatalf("the import started the browser before its gate (%v, after %v)", err, time.Since(start))
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("the refused import took %v", time.Since(start))
	}
}

// /pending 969 (6): a package's pictures are held to the figure the final pass keeps, counted as it counts them, so
// a picture the package kept is never dropped there unsaid.
func TestAPackageKeepsOnlyThePicturesTheFinalPassKeeps(t *testing.T) {
	png := testPNGBytes(t)
	old := maxDataImagesAll
	defer func() { maxDataImagesAll = old }()
	// Room for exactly one picture, as the final pass counts a data URL.
	maxDataImagesAll = base64DecodedLen(len(png))
	pics := &packagePictures{byName: map[string]string{}}
	if !pics.add([]string{"a.png"}, "image/png", png) {
		t.Fatal("the first picture, at the cap, was refused")
	}
	if pics.add([]string{"b.png"}, "image/png", png) {
		t.Fatal("a second picture past the final pass's figure was kept, to be dropped there unsaid")
	}
	page := []byte(`<html><body><img src="a.png" alt="a"></body></html>`)
	_, st, err := sanitizeHTMLWith(page, pics.resolver(""))
	if err != nil || st.DroppedImages != 0 {
		t.Fatalf("the kept picture did not survive the final pass: %v, %d dropped", err, st.DroppedImages)
	}
}

func base64DecodedLen(n int) int {
	return base64.StdEncoding.DecodedLen(base64.StdEncoding.EncodedLen(n))
}
