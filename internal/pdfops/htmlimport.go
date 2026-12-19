package pdfops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"nib/internal/browser"
	"nib/internal/browserrender"
	"nib/internal/safe"
	"nib/internal/tempdir"
)

// A saved web page in (PLAN-import-export P04.S04a, D29, R3, X4, X5, Y8, ADR-200). The page is sanitised
// (sanitizeHTML), served once from a loopback origin (internal/browserrender) and printed to a PDF by a
// Chromium-family browser run headless. This file starts the browser — through runConvert, so it is in the
// converter's process group, memory watchdog and Quit registry — and asks the origin whether the page was
// ever delivered. The flags are browserrender's alone (Origin.Args).
//
// MHTML and EPUB are S04b: they unpack in memory and arrive here as the same sanitised document.

// Refusals named by the browser door.
var (
	// ErrBrowserMissing: no Chromium-family browser was found. Classified by MissingToolFor.
	ErrBrowserMissing = errors.New("no Chromium-family browser (Chrome, Chromium, Edge or Brave) is installed")
	// ErrBrowserCannotRender: a browser was found and could not print a page to a PDF here (a snap-confined
	// build that cannot use Nib's profile folder, a sandbox that refuses to start, a stub).
	ErrBrowserCannotRender = errors.New("the browser on this computer could not print a test page to a PDF, so Nib will not use it to open web pages")
	// ErrHTMLUnreadable: the browser ran and produced nothing that is the page.
	ErrHTMLUnreadable = errors.New("the browser could not turn that web page into a document")
)

const htmlRenderTimeout = 60 * time.Second

// browserPath finds the browser; a test names a stand-in.
var browserPath = func() string {
	p, _ := browser.FindChromium()
	return p
}

// BrowserAvailable reports whether a browser is found and has printed a test page here.
func BrowserAvailable() bool {
	p := browserPath()
	if p == "" {
		return false
	}
	return renderProbe(context.Background(), p) == nil
}

// BrowserAvailableNow is BrowserAvailable for a caller that must not wait: the status route answers a page load, and a
// cold probe is a real headless browser (up to a minute) under renderCache.mu (/pending 942). It never starts a browser
// and never waits for the lock a running probe holds. A cached verdict is returned as it is; while the probe has not
// answered (the first second or two after start, or after one that did not finish), a browser that was FOUND is
// reported as available, because a false "available" costs a named error at import and a false "unavailable" hides
// the feature until the next status fetch.
func BrowserAvailableNow() bool {
	p := browserPath()
	if p == "" {
		return false
	}
	if !renderCache.mu.TryLock() {
		return true // a probe is running
	}
	defer renderCache.mu.Unlock()
	if fi, err := os.Stat(p); err == nil {
		if c := renderCache.st; c.path == p && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
			return c.err == nil
		}
	}
	return true // not asked yet
}

// FormatAvailableNow is FormatAvailable for a caller that must not start a browser — the status route, and the
// import door before its gate: the same answer for every tool, except that a browser's is BrowserAvailableNow.
func FormatAvailableNow(f Format) bool {
	if f.Tool == ToolBrowser {
		return BrowserAvailableNow()
	}
	return FormatAvailable(f)
}

var browserWarm sync.Once

// WarmBrowserProbe asks the question BrowserAvailable answers, once, in the background, so the status route has a
// verdict to read and no request pays for it. The real binary calls it at start-up; a test or a CLI verb does not.
func WarmBrowserProbe() {
	browserWarm.Do(func() {
		go func() {
			defer safe.Recover("browser probe warm-up")
			_ = BrowserAvailable()
		}()
	})
}

type renderState struct {
	path string
	size int64
	mod  time.Time
	err  error
}

var renderCache struct {
	mu sync.Mutex
	st renderState
}

// renderProbe answers once per browser binary whether it can print a page through the door at all — the
// whole door, listener and flags included, so what is tested is what is used. It is the capability probe D29
// asks for, and it is what a snap-confined Chromium (which cannot read a profile under Nib's temp folder)
// or a root-run one (which refuses its sandbox) fails.
func renderProbe(ctx context.Context, chromium string) error {
	fi, serr := os.Stat(chromium)
	renderCache.mu.Lock()
	defer renderCache.mu.Unlock()
	if serr == nil {
		c := renderCache.st
		if c.path == chromium && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
			return c.err
		}
	}
	pdf, err := renderDocument(ctx, chromium, []byte("<!doctype html><meta charset=utf-8><p>Nib probe</p>"))
	if err == nil {
		if n, perr := PageCount(pdf); perr != nil || n != 1 {
			err = fmt.Errorf("%w: it wrote %d pages", ErrBrowserCannotRender, n)
		}
	} else if !errors.Is(err, ErrBrowserCannotRender) && ctx.Err() == nil {
		err = fmt.Errorf("%w: %w", ErrBrowserCannotRender, err)
	}
	if ctx.Err() != nil || (err != nil && (probeUnfinished(err) || errors.Is(err, browserrender.ErrNotServed))) {
		return err // not a verdict: cancelled, timed out, or the browser never asked for the page
	}
	if serr == nil {
		renderCache.st = renderState{path: chromium, size: fi.Size(), mod: fi.ModTime(), err: err}
	}
	return err
}

// ConvertHTMLToPDF turns a web page into a PDF through an installed browser. The caller holds the gate
// (Import does) and its context ends the render, killing the process tree.
func ConvertHTMLToPDF(ctx context.Context, data []byte) ([]byte, error) {
	return convertPageToPDF(ctx, data, nil)
}

// ConvertMHTMLToPDF unpacks a saved MIME message in memory and prints its page, its pictures inline.
func ConvertMHTMLToPDF(ctx context.Context, data []byte) ([]byte, error) {
	page, resolve, err := mhtmlToHTML(data)
	if err != nil {
		return nil, err
	}
	return convertPageToPDF(ctx, page, resolve)
}

// ConvertEPUBToPDF joins an e-book's chapters, in spine order, into one page and prints it. skipped is how many
// chapters the spine names that could not be read; the page says so too (/pending 944 a, 956).
func ConvertEPUBToPDF(ctx context.Context, data []byte) (pdf []byte, skipped int, err error) {
	page, skipped, err := epubToHTMLCounted(data)
	if err != nil {
		return nil, 0, err
	}
	pdf, err = convertPageToPDF(ctx, page, nil)
	return pdf, skipped, err
}

func convertPageToPDF(ctx context.Context, data []byte, resolve func(string) (string, bool)) ([]byte, error) {
	chromium := browserPath()
	if chromium == "" {
		return nil, ErrBrowserMissing
	}
	if err := renderProbe(ctx, chromium); err != nil {
		return nil, err
	}
	doc, _, err := sanitizeHTMLWith(data, resolve)
	if errors.Is(err, ErrPageTooBig) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHTMLUnreadable, err)
	}
	pdf, err := renderDocument(ctx, chromium, doc)
	if err != nil {
		return nil, err
	}
	n, perr := PageCount(pdf)
	if perr != nil || n == 0 {
		return nil, ErrHTMLUnreadable
	}
	if n > importPages {
		return nil, fmt.Errorf("%w: Nib opens up to %d", ErrTooManyPages, importPages)
	}
	return pdf, nil
}

// renderDocument serves doc once and prints it. The origin is closed on every path, and the profile folder
// is removed by the temp door's Close.
func renderDocument(ctx context.Context, chromium string, doc []byte) ([]byte, error) {
	o, err := browserrender.Listen(doc)
	if err != nil {
		return nil, err
	}
	defer o.Close()
	dir, err := tempdir.New("html")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	profile := dir.Join("profile")
	if err := os.Mkdir(profile, 0o700); err != nil {
		return nil, err
	}
	outPath := dir.Join("out.pdf")
	ctx, cancel := context.WithTimeout(ctx, htmlRenderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, chromium, o.Args(profile, outPath)...)
	cmd.Env = toolEnv(os.Environ(), dir.Path())
	pdf, err := runConvert(ctx, cmd, outPath, "the browser", dir)
	if err != nil {
		return nil, err
	}
	// A retry after the use is spent gets a 404 and a browser may then write a blank page and exit 0 (X4 c):
	// what it wrote is the page only if the page was delivered whole.
	if !o.Served() {
		return nil, browserrender.ErrNotServed
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		return nil, ErrHTMLUnreadable
	}
	return pdf, nil
}

// isMHTML: a MIME message that holds a saved page — `MIME-Version` in the first 2 KB, a TOP-LEVEL
// Content-Type of `multipart/related`, and none of the headers only mail carries (To, Cc, Message-ID,
// Received, Return-Path). A browser's saved page (Blink: `From: <Saved by Blink>`,
// `Snapshot-Content-Location`) and Word's single-file page have none of them. An HTML email with a picture
// in its body is also multipart/related, nested or at the top, and was claimed here and refused for its
// `.eml` name (/pending 962: 238 of 8,612 real messages on the build machine; none under this rule).
func isMHTML(head []byte) bool {
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	l := bytes.ToLower(head)
	if i := bytes.Index(l, []byte("mime-version:")); i < 0 || i >= 2048 {
		return false
	}
	hdr := topHeaders(l)
	if !strings.HasPrefix(hdr["content-type"], "multipart/related") {
		return false
	}
	for _, mailOnly := range []string{"to", "cc", "message-id", "received", "return-path"} {
		if _, ok := hdr[mailOnly]; ok {
			return false
		}
	}
	return true
}

// topHeaders reads the header block that opens a lower-cased MIME head: each field's first value, folded
// lines joined. It stops at the blank line or the end of the head.
func topHeaders(l []byte) map[string]string {
	t := strings.ReplaceAll(string(l), "\r\n", "\n")
	if end := strings.Index(t, "\n\n"); end >= 0 {
		t = t[:end]
	}
	out := map[string]string{}
	last := ""
	for _, ln := range strings.Split(t, "\n") {
		if ln != "" && (ln[0] == ' ' || ln[0] == '\t') {
			if last != "" {
				out[last] += " " + strings.TrimSpace(ln)
			}
			continue
		}
		name, v, ok := strings.Cut(ln, ":")
		if !ok {
			last = ""
			continue
		}
		name = strings.TrimSpace(name)
		if _, seen := out[name]; !seen {
			out[name] = strings.TrimSpace(v)
			last = name
		} else {
			last = ""
		}
	}
	return out
}

// isHTML reports whether the head of a file is a web page: after a byte-order mark and white space it
// opens `<!doctype html` or `<html`, or it opens with a tag and an `<html`, `<head` or `<body` follows in the
// head. A Markdown file that merely mentions a tag is not one — the first character must be `<`.
func isHTML(head []byte) bool {
	h := bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF})
	h = bytes.TrimLeft(h, " \t\r\n\f")
	if len(h) == 0 || h[0] != '<' || bytes.IndexByte(h, 0) >= 0 {
		return false
	}
	l := bytes.ToLower(h)
	if bytes.HasPrefix(l, []byte("<!doctype html")) || bytes.HasPrefix(l, []byte("<html")) {
		return true
	}
	for _, t := range []string{"<html", "<head", "<body"} {
		if bytes.Contains(l, []byte(t)) {
			return true
		}
	}
	return false
}
