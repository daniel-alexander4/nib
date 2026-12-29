// Package foldersearch finds words across the PDFs in a folder the user names (/pending 395, ADR-257).
//
// # What it reads, and what it keeps
//
// Every `.pdf` under the folder, to a depth of eight, in name order; a hidden folder or file (a name starting with a
// dot) and anything reached through a symbolic link is skipped, so a search stays inside the folder it was given. Each
// file's text comes through `pdfops.SearchText`, the document text door. The text is kept IN MEMORY ONLY, keyed by the
// file's path, size and modification time and bounded in total (`cacheBytes`), so a second search of the same folder
// costs a stat per file — and nothing about any document is written to disk (the privacy reviewer's residue).
//
// # What it says it did not read
//
// A file that sets no text on any page (a scan with no text layer), one Nib holds no password for, one past the size
// cap, and one that does not read are each listed with their cause, never silently left out: a search that missed a
// scan says so (ADR-106's rule for one document, held across a folder). A run that stopped at a cap says which.
package foldersearch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"nib/internal/pdfops"
)

// Causes a file was not searched.
const (
	CauseNoText     = "no-text"    // no page sets text: a scan without a text layer, or text drawn as shapes
	CauseEncrypted  = "encrypted"  // Nib holds no password that opens it
	CauseTooLarge   = "too-large"  // past MaxFileBytes
	CauseUnreadable = "unreadable" // it does not read as a PDF
)

// Stops say why a search ended before it had looked at everything.
const (
	StopFiles = "files" // MaxFiles files were looked at
	StopHits  = "hits"  // MaxHits pages matched
	StopTime  = "time"  // the context ended
)

// Options bound one search; the zero value takes the defaults.
type Options struct {
	MaxFiles     int   // PDFs looked at (default 2,000)
	MaxFileBytes int64 // a larger file is skipped as too-large (default 128 MiB)
	MaxHits      int   // matching pages returned (default 500)
}

// Hit is one page that holds the words.
type Hit struct {
	Path    string `json:"path"`
	Page    int    `json:"page"`
	Count   int    `json:"count"`   // how many times on the page
	Snippet string `json:"snippet"` // the first, with some words either side
}

// Skipped is a file the search did not read, and why.
type Skipped struct {
	Path  string `json:"path"`
	Cause string `json:"cause"`
}

// Result is what a search found and what it could not look at.
type Result struct {
	Hits    []Hit     `json:"hits"`
	Files   int       `json:"files"` // PDFs read
	Skipped []Skipped `json:"skipped"`
	Stopped string    `json:"stopped,omitempty"`
	Partial int       `json:"partial"` // files read with some pages setting no text
}

// ErrNoQuery and ErrNotAFolder are the two refusals before anything is read.
var (
	ErrNoQuery    = errors.New("type the words to search for")
	ErrNotAFolder = errors.New("that is not a folder Nib can read")
)

const (
	maxDepth   = 8
	maxQuery   = 200
	snippetPad = 60 // runes either side of the match
	cacheBytes = 64 << 20
)

// Search finds query in every PDF under dir. The words are matched without regard to case or to how the space between
// them is written, and a hit is a page; the first occurrence on it gives the snippet.
func Search(ctx context.Context, dir, query string, opt Options) (Result, error) {
	q := normalise(query)
	if q == "" {
		return Result{}, ErrNoQuery
	}
	if utf8.RuneCountInString(q) > maxQuery {
		return Result{}, errors.New("search for fewer words: at most 200 letters")
	}
	if opt.MaxFiles <= 0 {
		opt.MaxFiles = 2000
	}
	if opt.MaxFileBytes <= 0 {
		opt.MaxFileBytes = 128 << 20
	}
	if opt.MaxHits <= 0 {
		opt.MaxHits = 500
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return Result{}, ErrNotAFolder
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return Result{}, ErrNotAFolder
	}
	files, stopped := pdfsUnder(root, opt.MaxFiles)
	res := Result{Hits: []Hit{}, Skipped: []Skipped{}, Stopped: stopped}
	for _, p := range files {
		if ctx.Err() != nil {
			res.Stopped = StopTime
			break
		}
		pages, cause, partial := textOf(p, opt.MaxFileBytes)
		if cause != "" {
			res.Skipped = append(res.Skipped, Skipped{Path: p, Cause: cause})
			continue
		}
		res.Files++
		if partial {
			res.Partial++
		}
		for i, text := range pages {
			n, snip := find(text, q)
			if n == 0 {
				continue
			}
			if len(res.Hits) >= opt.MaxHits {
				res.Stopped = StopHits
				return res, nil
			}
			res.Hits = append(res.Hits, Hit{Path: p, Page: i + 1, Count: n, Snippet: snip})
		}
	}
	return res, nil
}

// pdfsUnder lists the PDFs under root in name order, at most max of them, never through a link or into a hidden name.
func pdfsUnder(root string, max int) ([]string, string) {
	var out []string
	stopped := ""
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(root, p); rel != "." && strings.Count(rel, string(filepath.Separator))+1 > maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		// A link is not a regular file, and WalkDir never follows a linked folder: nothing outside root is reached.
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(p), ".pdf") {
			return nil
		}
		if len(out) >= max {
			stopped = StopFiles
			return fs.SkipAll
		}
		out = append(out, p)
		return nil
	})
	return out, stopped
}

// textOf is a file's page texts, normalised, from the cache when the file is as it was.
func textOf(p string, maxBytes int64) ([]string, string, bool) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, CauseUnreadable, false
	}
	if st.Size() > maxBytes {
		return nil, CauseTooLarge, false
	}
	if e, ok := cache.get(p, st.Size(), st.ModTime()); ok {
		return e.pages, e.cause, e.partial
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, CauseUnreadable, false
	}
	e := entry{size: st.Size(), mod: st.ModTime()}
	pages, noText, err := pdfops.SearchText(b)
	switch {
	case errors.Is(err, pdfops.ErrEncrypted):
		e.cause = CauseEncrypted
	case err != nil:
		e.cause = CauseUnreadable
	case noText == len(pages):
		e.cause = CauseNoText
	default:
		e.partial = noText > 0
		e.pages = make([]string, len(pages))
		for i, t := range pages {
			e.pages[i] = normalise(t)
		}
	}
	cache.put(p, e)
	return e.pages, e.cause, e.partial
}

// normalise lower-cases s and writes every run of white space as one space, so "Lease  Agreement" finds "lease
// agreement" written across a line end.
func normalise(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// find counts q in text and gives the first with snippetPad runes either side, cut at a word.
func find(text, q string) (int, string) {
	n := strings.Count(text, q)
	if n == 0 {
		return 0, ""
	}
	at := strings.Index(text, q)
	before, after := []rune(text[:at]), []rune(text[at+len(q):])
	lead, tail := "", ""
	if len(before) > snippetPad {
		before = before[len(before)-snippetPad:]
		if i := strings.IndexByte(string(before), ' '); i >= 0 {
			before = []rune(string(before)[i+1:])
		}
		lead = "…"
	}
	if len(after) > snippetPad {
		after = after[:snippetPad]
		if i := strings.LastIndexByte(string(after), ' '); i >= 0 {
			after = []rune(string(after)[:i])
		}
		tail = "…"
	}
	return n, lead + string(before) + q + string(after) + tail
}

// entry is one file's reading, as it was at size and mod.
type entry struct {
	size    int64
	mod     time.Time
	pages   []string
	cause   string
	partial bool
	used    int64 // the order it was last asked for, for eviction
}

func (e entry) bytes() int {
	n := 64
	for _, p := range e.pages {
		n += len(p)
	}
	return n
}

// textCache holds readings in memory, bounded by cacheBytes; the least recently used go first.
type textCache struct {
	mu    sync.Mutex
	m     map[string]entry
	total int
	clock int64
}

var cache = &textCache{m: map[string]entry{}}

func (c *textCache) get(p string, size int64, mod time.Time) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[p]
	if !ok || e.size != size || !e.mod.Equal(mod) {
		return entry{}, false
	}
	c.clock++
	e.used = c.clock
	c.m[p] = e
	return e, true
}

func (c *textCache) put(p string, e entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.m[p]; ok {
		c.total -= old.bytes()
	}
	if e.bytes() > cacheBytes {
		delete(c.m, p)
		return
	}
	c.clock++
	e.used = c.clock
	c.m[p] = e
	c.total += e.bytes()
	if c.total <= cacheBytes {
		return
	}
	keys := make([]string, 0, len(c.m))
	for k := range c.m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return c.m[keys[i]].used < c.m[keys[j]].used })
	for _, k := range keys {
		if c.total <= cacheBytes {
			break
		}
		c.total -= c.m[k].bytes()
		delete(c.m, k)
	}
}

// Forget empties the cache: the server calls it when the vault locks or Nib shuts down, so document text does not
// outlive the session that searched it.
func Forget() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.m, cache.total = map[string]entry{}, 0
}
