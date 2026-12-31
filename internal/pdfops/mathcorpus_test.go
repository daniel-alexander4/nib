package pdfops

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"nib/internal/mathml"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestMathCorpus is the maths carve-out's corpus instrument (PLAN-pdf-maths P02.S01 T02; D10's recall pin, grill pin A4,
// P03.S01's hostile-sources pin). It is not a tier and not a gate: it runs only when NIB_MATHCORPUS_LIST names a LOCAL
// list (build/mathcorpus.sh sets it, after fetching), because the sources are other people's and are never committed.
// It prints COUNTS only, and the public arXiv identifier of each source, never a path or a word.
//
// Per source: the pinned bytes are unpacked into their own temporary directory (one `.tex` only — pandoc --sandbox
// cannot follow \input, so a multi-file source is refused and counted); the TeX scanner below finds every formula; a
// line-split copy puts each on source lines of its own (SyncTeX ignores the column, measured), and its pdftotext must
// equal the original build's; what the scanner missed is counted from SyncTeX itself (`Unscanned`: maths TeX set on a line no scanned
// formula holds; pandoc's count is printed and decides nothing, /pending 1014); `synctex view` then places each formula: a display
// formula's box, an inline formula's start and end points (its math-on and math-off nodes). Recall
// is a region holding both points on one baseline (`whole`); a formula whose end point is on another line is scored by
// its start alone (`start-only`, apart). A display formula is scored by its INK (T03b, 2026-12-07): the pdftotext words
// whose centre lies in its SyncTeX box — its equation number included, the grill's default 2 — and it is whole when ONE
// region spans every one of them and reaches the centre of no prose word (a word in no display's box). Its box alone
// could not be the oracle: on the corpus SyncTeX's display box is the whole line (x 86-537 in amsart), so a start point
// at its left edge is the margin, which no region can hold, and "a region overlaps the box" would credit a fragment.
// A region holding no located formula is a false positive, and so is the surplus over one per formula: every region
// holding some of a display's ink beyond the one that holds it whole (or, if none does, the one holding most of it).
//
// An inline formula is whole only when the region holding both its points also reaches no word outside its span along
// its line (takesProseBeside), the display's prose test in one dimension.
//
// A picture's labels (tikz, xy-pic, tikzcd) are maths placed by coordinates and no formula of the text: a region SyncTeX
// sends back to one is counted apart (`diagram`), neither hit nor false.
//
// Verdicts (MATHCORPUS verdict=…): go (whole ≥ 0.89 and false positives ≤ 5% of the judged regions, build pin A9), no-go,
// insufficient (the third verdict: fewer than 300 located formulas; more than 5% of the scanned formulas in excluded
// documents; more than 10% of the listed documents excluded; more than 10% of the scored formulas unlocated, or of
// the formulas TeX set unscanned; more than 10% of the regions unjudged — the ceilings' reasons are at mathCorpusMaxExcludedDoc), and NOT-RUN (a tool is missing,
// named). Everything but go fails the test, so the script exits non-zero.
func TestMathCorpus(t *testing.T) {
	list := os.Getenv("NIB_MATHCORPUS_LIST")
	if list == "" {
		t.Skip("NIB_MATHCORPUS_LIST not set: this is an instrument, run build/mathcorpus.sh")
	}
	tools, missing := mathCorpusTools()
	if missing != "" {
		fmt.Printf("MATHCORPUS verdict=NOT-RUN %s\n", missing)
		t.Fatalf("NOT RUN: %s", missing)
	}
	dir := os.Getenv("NIB_MATHCORPUS_DIR")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), "nib", "maths-corpus", "arxiv")
	}
	raw, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	sources, pdfLines, bad := parseMathCorpusList(string(raw))
	for _, b := range bad {
		t.Errorf("list line not understood: %s", b)
	}
	// The script keys a row by the nib that scored it (VERSION, HEAD and the tree's change in the scoring tests' package
	// directories, go.mod, go.sum and third_party/). Run without that key, nothing is resumed and nothing is written: a VERSION alone names no tree.
	nibKey, keyed := os.Getenv("NIB_MATHCORPUS_NIB"), true
	if nibKey == "" {
		v, _ := os.ReadFile("../../VERSION")
		nibKey, keyed = strings.TrimSpace(string(v))+"+unkeyed", false
	}
	regionsFor := mathCorpusRegions
	if f := os.Getenv("NIB_MATHCORPUS_REGIONS"); f != "" {
		regionsFor = handWrittenRegions(t, f)
		b, _ := os.ReadFile(f)
		h := sha256.Sum256(b)
		nibKey += "+hand-written-regions:" + hex.EncodeToString(h[:6]) // a validation run is never resumed as a nib run
	}
	fmt.Printf("MATHCORPUS tools %s · nib %s · %d sources · %d pdf lines left to P01's readers\n", tools.key, nibKey, len(sources), pdfLines)

	rows := map[string]mathCorpusResult{}
	if keyed {
		rows = readMathCorpusRows(filepath.Join(dir, "results.tsv"))
	}
	var tot, local mathCorpusTotals
	var parser, synthetic parserTotals
	built := map[string]string{} // source id → its kept build, for the label requests
	// The scored sources' builds, for the EPUBs the script checks next (TestMathCorpusEpubs, PLAN-pdf-maths D12's
	// textbook pin): an id and a built PDF per line. Written whole each run, resumed rows included.
	var epubInputs strings.Builder
	defer func() {
		if err := writeThenRename(filepath.Join(dir, "epub-inputs.tsv"), []byte(epubInputs.String())); err != nil {
			t.Errorf("the EPUB inputs could not be written: %v", err)
		}
	}()
	keyOf := func(s mathSource) string { return s.sha256 + "|" + nibKey + "|" + tools.key }
	// Sources are scored side by side, their rows written and printed in the list's order as each comes due. The cost is
	// `synctex`, a process for each formula, which `toolSlots` bounds across them all.
	scored := make([]chan mathCorpusResult, len(sources))
	turn := make(chan struct{}, 4)
	for i, s := range sources {
		if _, ok := rows[keyOf(s)]; ok {
			continue
		}
		scored[i] = make(chan mathCorpusResult, 1)
		go func(out chan<- mathCorpusResult) {
			turn <- struct{}{}
			defer func() { <-turn }()
			out <- runMathCorpusSource(t, s, dir, tools, regionsFor)
		}(scored[i])
	}
	for i, s := range sources {
		key := keyOf(s)
		r, ok := rows[key]
		if !ok {
			r = <-scored[i]
			if keyed && r.persists() {
				appendMathCorpusRow(t, filepath.Join(dir, "results.tsv"), key, r)
			}
		} else {
			r.Resumed = true
		}
		if s.origin == "arxiv" {
			tot.add(r)
			parser.add(r)
		} else { // a local source localises a failure and decides neither verdict (D10)
			local.add(r)
			synthetic.add(r)
		}
		fmt.Printf("MATHCORPUS source %s %s\n", s.id, r.line())
		if r.Status == "scored" {
			b, err := mathCorpusBuilt(dir, s, tools)
			if err != nil {
				t.Fatal(err)
			}
			built[s.id] = b
			fmt.Fprintf(&epubInputs, "%s\t%s\n", s.id, b)
		}
	}
	verdict, why := tot.verdict()
	if local.sources > 0 {
		fmt.Printf("MATHCORPUS local-sources (decide nothing) %s\n", local.line())
	}
	fmt.Printf("MATHCORPUS total %s\n", tot.line())
	fmt.Printf("MATHCORPUS verdict=%s %s (unjudged=%d/%d regions, unlocated=%d/%d formulas)\n", verdict, why, tot.unjudged, tot.regions, tot.unlocated, tot.located+tot.unlocated)
	if verdict != "go" {
		t.Errorf("verdict %s: %s", verdict, why)
	}
	// D10's go/no-go (P03.S01): the parser over the same regions. A validation run's hand-written regions carry no parse.
	if os.Getenv("NIB_MATHCORPUS_REGIONS") != "" {
		fmt.Printf("MATHCORPUS parser NOT RUN (NIB_MATHCORPUS_REGIONS is set: a validation run's hand-written regions carry no parse)\n")
		return
	}
	if synthetic.scored {
		fmt.Printf("MATHCORPUS parser local-sources (decide nothing) %s\n", synthetic.tally())
	}
	pv, pwhy := parserReport(t, parser, dir, built, tools.versions)
	fmt.Printf("MATHCORPUS parser verdict=%s %s\n", pv, pwhy)
	if pv != "go" {
		t.Errorf("parser verdict %s: %s", pv, pwhy)
	}
}

// mathCorpusRegions is the ONE function the instrument asks for a document's detected formula regions: rectangles in
// PDF points, top-left origin, on the page as displayed (synctex view's frame). It reads them through the export read
// (P02.S01 T03): every Math span of every paragraph and table cell, its region's rect scaled by the displayed page. Before
// T03 it returned none, and the run scored a recall of 0 — the instrument's red proof.
func mathCorpusRegions(pdf []byte) ([]corpusRect, error) {
	d, err := ExportReadWith(context.Background(), pdf, nil, ExportOptions{Formulas: true}) // the call an export will make once P04 turns the parse on
	if err != nil {
		return nil, err
	}
	var out []corpusRect
	for _, ep := range d.Pages {
		add := func(p ExportParagraph) {
			for _, s := range p.Spans {
				// A formula drawn as shapes is D11's, judged by build/vectormaths.sh against its own labels: this
				// instrument scores the carve-out's glyph regions, as it always has (PLAN-pdf-maths P05.S01).
				if s.Math != nil && !s.Math.Vector {
					r := s.Math.Rect
					out = append(out, corpusRect{Page: ep.Page, X0: r[0] * ep.Width, Y0: r[1] * ep.Height, X1: r[2] * ep.Width, Y1: r[3] * ep.Height,
						Tree: s.Math.Tree, Parse: s.Math.Parse, ParseTime: s.Math.ParseTime, Glyphs: s.Math.ParseGlyphs, Display: s.Math.Display, Text: s.Text})
				}
			}
		}
		for _, p := range ep.Paragraphs {
			add(p)
		}
		for _, t := range ep.Tables {
			for _, row := range t.Rows {
				for _, c := range row {
					for _, p := range c.Paragraphs {
						add(p)
					}
				}
			}
		}
	}
	return out, nil
}

type corpusRect struct {
	Page           int
	X0, Y0, X1, Y1 float64
	// The parser's reading of the region (P03.S01): its tree or cause, and what the parse took. Hand-written regions
	// have neither and are not parser-scored.
	Tree      *mathml.Node  `json:"-"`
	Parse     string        `json:"-"`
	ParseTime time.Duration `json:"-"`
	Glyphs    int           `json:"-"`
	Display   bool          `json:"-"`
	Text      string        `json:"-"` // the region's linear text, for NIB_MATHCORPUS_DUMP only
}

// handWrittenRegions reads regions written by hand (validation only: the committed fixture's formulas, boxed from
// pdftotext -bbox, must score exactly). The file is JSON: [{"Page":1,"X0":…,"Y0":…,"X1":…,"Y1":…}, …].
func handWrittenRegions(t *testing.T, file string) func([]byte) ([]corpusRect, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var rs []corpusRect
	if err := json.Unmarshal(b, &rs); err != nil {
		t.Fatal(err)
	}
	return func([]byte) ([]corpusRect, error) { return rs, nil }
}

// ---- tools, by name (D10's tools-by-name pin) ----

type mathTools struct {
	pdflatex, synctex, pdftotext, pandoc string
	texmf                                string // the instrument's own TeX tree (cm-super, lm, revtex): build/mathcorpus.sh's header
	key                                  string // a digest of every tool's version line and the tree's: part of each row's key
	versions                             string // pdflatex's, pandoc's, synctex's and pdftotext's version lines, by name
}

// texTreeFiles are the files a corpus build needs from the instrument's TeX tree; build/mathcorpus.sh's TEX_NEEDS names
// the same. `.nib-texmf` lists the pinned archives' digests and goes into the row key.
var texTreeFiles = []string{".nib-texmf", "tex/latex/lm/lmodern.sty", "fonts/map/dvips/lm/lm.map",
	"fonts/map/dvips/cm-super/cm-super-t1.map", "fonts/map/dvips/cm-super/cm-super-ts1.map", "tex/latex/revtex/revtex4-2.cls",
	"tex/generic/soul/soul.sty", "tex/generic/listofitems/listofitems.sty", "tex/latex/elsarticle/elsarticle.cls", "tex/generic/ulem/ulem.sty"}

// texTreeMaps are added to pdfTeX's map by `\pdfmapfile{+…}` ahead of each source: no updmap, nothing written.
var texTreeMaps = []string{"cm-super-t1.map", "cm-super-ts1.map", "lm.map"}

// mathTeXTree checks the tree named by NIB_MATHCORPUS_TEXMF and returns its manifest, or why it cannot be used.
func mathTeXTree(dir string) (manifest, missing string) {
	if dir == "" {
		return "", "TeX tree (NIB_MATHCORPUS_TEXMF not set; build/mathcorpus.sh sets it)"
	}
	for _, f := range texTreeFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			return "", "TeX tree (" + f + " not in " + dir + "; ./build/mathcorpus.sh --fetch-tex)"
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, ".nib-texmf"))
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return "", "TeX tree (" + dir + "/.nib-texmf is empty)"
	}
	return string(b), ""
}

func mathCorpusTools() (mathTools, string) {
	var tl mathTools
	var missing []string
	look := func(name string) string {
		p, err := exec.LookPath(name)
		if err != nil {
			missing = append(missing, name)
		}
		return p
	}
	tl.pdflatex, tl.synctex, tl.pdftotext = look("pdflatex"), look("synctex"), look("pdftotext")
	if p := os.Getenv("NIB_PANDOC"); p != "" {
		if _, err := os.Stat(p); err != nil {
			missing = append(missing, "pandoc (NIB_PANDOC names no file)")
		}
		tl.pandoc = p
	} else {
		tl.pandoc = look("pandoc")
	}
	for _, n := range []string{"bash", "timeout"} {
		look(n)
	}
	tl.texmf = os.Getenv("NIB_MATHCORPUS_TEXMF")
	manifest, treeMissing := mathTeXTree(tl.texmf)
	if treeMissing != "" {
		missing = append(missing, treeMissing)
	}
	if len(missing) > 0 {
		return tl, "missing: " + strings.Join(missing, ", ")
	}
	first := func(name string, args ...string) string {
		out, _ := toolOutput(toolTimeout, "", name, args...)
		if len(bytes.TrimSpace(out)) == 0 { // pdftotext -v answers on stderr
			out, _ = exec.Command(name, args...).CombinedOutput()
		}
		l, _, _ := strings.Cut(string(out), "\n")
		return strings.TrimSpace(l)
	}
	versions := strings.Join([]string{first(tl.pdflatex, "--version"), first(tl.pandoc, "--version"), first(tl.synctex, "help"), first(tl.pdftotext, "-v"), manifest}, "\n")
	tl.versions = fmt.Sprintf("pdflatex=%q pandoc=%q synctex=%q pdftotext=%q", first(tl.pdflatex, "--version"), first(tl.pandoc, "--version"),
		first(tl.synctex, "help"), first(tl.pdftotext, "-v"))
	h := sha256.Sum256([]byte(versions))
	tl.key = hex.EncodeToString(h[:6])
	return tl, ""
}

// ---- the list ----

type mathSource struct {
	id, origin, ref, sha256, licence string // origin "arxiv" (ref = the identifier) or "file" (ref = a local path)
}

var (
	arxivID       = regexp.MustCompile(`^[0-9]{4}\.[0-9]{4,5}(v[0-9]+)?$`)
	sourceLine    = regexp.MustCompile(`^(arxiv|file):(\S+)\s+sha256=([0-9a-f]{64})\s+licence=(\S+)\s*$`)
	p01PDFLineish = regexp.MustCompile(`^\S.*\.pdf\t`)
)

// parseMathCorpusList reads the local list. A source line is `arxiv:<id> sha256=<hex> licence=<id>` (or `file:<path>
// …` for a local source, the fixture's validation); P01's `<pdf>\t<pages>` lines in the same list are counted and left
// to their own readers.
func parseMathCorpusList(raw string) (srcs []mathSource, pdfLines int, bad []string) {
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if p01PDFLineish.MatchString(line) {
			pdfLines++
			continue
		}
		m := sourceLine.FindStringSubmatch(l)
		if m == nil || (m[1] == "arxiv" && !arxivID.MatchString(m[2])) {
			bad = append(bad, fmt.Sprintf("%.40q", l))
			continue
		}
		s := mathSource{origin: m[1], ref: m[2], sha256: m[3], licence: m[4], id: m[2]}
		if s.origin == "file" {
			s.id = "file:" + m[3][:12]
		}
		// The same bytes or the same paper twice would count its formulas twice and tighten every bound.
		paper := s.origin + ":" + strings.SplitN(s.ref, "v", 2)[0]
		if s.origin == "file" {
			paper = s.id
		}
		if seen[s.sha256] || seen[paper] {
			bad = append(bad, fmt.Sprintf("%.40q (a duplicate)", l))
			continue
		}
		seen[s.sha256], seen[paper] = true, true
		srcs = append(srcs, s)
	}
	return
}

// ---- one source ----

type mathCorpusResult struct {
	Status       string // "scored", or why the document is out: refused-hash, not-single-tex, build-failed, split-differs, pandoc-failed, count-differs, kind-differs, unreadable
	Scanned      int    // formulas the scanner found (also for an excluded document: its share of the exclusion rate)
	Pandoc       int
	Located      int // formulas with a SyncTeX place
	Unlocated    int
	WholeN       int // located formulas scored whole (both points on one baseline, or a display box)
	WholeHit     int
	StartN       int // located formulas scored by the start point alone
	StartHit     int
	Regions      int
	FalsePos     int
	Unscanned    int // formulas TeX set that the scanner did not see: in no recall figure, so their share is gated
	Diagram      int // regions sent back to a diagram: its labels, neither hit nor false (/pending 1014)
	Unjudged     int // regions holding a scanned formula the instrument could not place there: neither hit nor false
	Pages        int
	BuildSeconds float64
	Parser       parserResult // the parser's score (P03.S01, mathparsescore_test.go)
	Resumed      bool         `json:"-"`
}

// transientStatuses are exclusions decided by this run's machine, not by the source's bytes and the keyed tools: the
// file was not there (a failed fetch), not the pinned bytes, or a tool answered an error. Their row is never written,
// so the next run looks again instead of resuming the exclusion forever.
var transientStatuses = map[string]bool{"unreadable": true, "refused-hash": true, "regions-failed": true, "synctex-failed": true}

// persists says whether a result may be resumed by a later run.
func (r mathCorpusResult) persists() bool {
	return !transientStatuses[r.Status] && r.Parser.RefError == "" // a reference that failed (a timeout, a memory cap) is asked again
}

func (r mathCorpusResult) line() string {
	if r.Status != "scored" {
		return fmt.Sprintf("excluded=%s scanned=%d pandoc=%d", r.Status, r.Scanned, r.Pandoc)
	}
	res := ""
	if r.Resumed {
		res = " (resumed)"
	}
	return fmt.Sprintf("located=%d unlocated=%d whole=%d/%d start-only=%d/%d regions=%d unjudged=%d diagram=%d false-positives=%d unscanned=%d pandoc=%d/%d pages=%d build=%.1fs%s",
		r.Located, r.Unlocated, r.WholeHit, r.WholeN, r.StartHit, r.StartN, r.Regions, r.Unjudged, r.Diagram, r.FalsePos, r.Unscanned, r.Pandoc, r.Scanned, r.Pages, r.BuildSeconds, res)
}

func runMathCorpusSource(t *testing.T, s mathSource, dir string, tl mathTools, regionsFor func([]byte) ([]corpusRect, error)) mathCorpusResult {
	var r mathCorpusResult
	srcPath := s.ref
	if s.origin == "arxiv" {
		srcPath = filepath.Join(dir, "src", s.ref+".src")
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		r.Status = "unreadable"
		return r
	}
	if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != s.sha256 {
		r.Status = "refused-hash" // the pin is the corpus: a re-issued source changes nothing until someone re-measures it
		return r
	}
	located, err := locateMathCorpusSource(t, s, data, dir, tl, &r)
	if err != nil || r.Status != "" {
		if r.Status == "" {
			r.Status = "unreadable"
		}
		if err != nil {
			t.Errorf("%s: %s: %v", s.id, r.Status, err)
		}
		return r
	}
	r.Scanned, r.Pandoc = located.Scanned, located.Pandoc // an exclusion below still weighs its formulas
	pdf, err := os.ReadFile(located.PDF)
	if err != nil {
		r.Status = "unreadable"
		t.Errorf("%s: the build is gone: %v", s.id, err)
		return r
	}
	regs, err := regionsFor(pdf)
	if err != nil {
		// Never scored as a document with no regions: that would read as perfect precision and zero recall, and resume.
		r.Status = "regions-failed"
		t.Errorf("%s: the regions could not be read: %v", s.id, err)
		return r
	}
	sv := synctexViewer{tl: tl, pdf: located.PDF, pages: t.TempDir()}
	if err := splitSynctex(strings.TrimSuffix(located.PDF, ".pdf")+".synctex.gz", sv.pages); err != nil {
		r.Status = "synctex-failed"
		t.Errorf("%s: %v", s.id, err)
		return r
	}
	sc := scoreMathRegions(located.Formulas, located.Words, regs)
	if err := sc.judge(located, regs, sv.edit); err != nil {
		r.Status = "synctex-failed"
		t.Errorf("%s: %v", s.id, err)
		return r
	}
	r.Status = "scored"
	r.Scanned, r.Pandoc, r.Pages, r.BuildSeconds = located.Scanned, located.Pandoc, located.Pages, located.BuildSeconds
	r.Located, r.Unlocated = sc.located, located.Unlocated
	r.WholeN, r.WholeHit, r.StartN, r.StartHit, r.Regions, r.FalsePos = sc.wholeN, sc.wholeHit, sc.startN, sc.startHit, sc.regions, sc.falsePos
	r.Unjudged, r.Unscanned, r.Diagram = sc.unjudged, located.Unscanned, sc.diagram
	if d := os.Getenv("NIB_MATHCORPUS_DUMP"); d != "" {
		if err := dumpMathCorpusSource(d, s.id, located, regs, sc); err != nil {
			t.Errorf("%s: the dump: %v", s.id, err)
		}
	}
	if r.Parser, err = scoreParser(s, located, regs, sv.edit); err != nil {
		r.Status = "synctex-failed"
		t.Errorf("%s: %v", s.id, err)
	}
	return r
}

// mathLocated is what the expensive half (two builds, pandoc, SyncTeX) learns about a source; it is cached per source
// hash and tool versions, so a change to nib re-scores without rebuilding.
type mathLocated struct {
	PDF       string
	Pages     int
	Scanned   int
	Pandoc    int
	Unlocated int
	// Unscanned is how many inline formulas TeX set from the main file on a line no scanned formula and no diagram holds:
	// maths the scanner did not see (`unscannedMaths`).
	Unscanned    int
	BuildSeconds float64
	Formulas     []locatedFormula
	// Diagrams are the pictures the scanner read past, by their lines in the split copy: a region sent back to one is a
	// diagram's label, counted apart (mathScore.judge).
	Diagrams []texLines
	Words    []inkWord // every pdftotext -bbox word of the split build: a display's ink, and the prose it may not take
	Lines    []scannedLines
	Main     string // the source's one .tex file, the input `synctex edit` must name for a scanned line
	// BblMaths names, per bibliography file the source ships (its base name), the lines that hold maths: a region
	// `synctex edit` sends to one of them is unjudged, one sent to a prose line of the bibliography stays false.
	BblMaths map[string][]int
	// TeX and MathML are, per scanned formula in the scanner's order, its source text and pandoc/texmath's MathML for
	// it ("" where texmath could not render it): the parser's reference (P03.S01, `scoreParser`).
	TeX      []string
	MathML   []string
	RefError string // why no reference could be asked for this source ("" when it was)
}

// bblMathsLine is TeX maths on one bibliography line: a `$` that is not `\$`, `\(`, `\[`, or a maths environment.
var bblMathsLine = regexp.MustCompile(`(^|[^\\])\$|\\\(|\\\[|\\begin\{(equation|align|gather|multline|eqnarray|displaymath|math|flalign|alignat|dmath)\*?\}`)

// bblMaths lists the 1-based lines of a bibliography file that hold maths.
func bblMaths(src string) []int {
	var out []int
	for i, l := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		if bblMathsLine.MatchString(l) {
			out = append(out, i+1)
		}
	}
	return out
}

// scannedLines are one scanned formula's source lines in the split copy, and whether SyncTeX placed it. ArgLine is,
// for a formula inside a moving argument, the line its boxes are tagged with (`texFormula.argLine`), else 0.
type scannedLines struct {
	Line, EndLine int
	Located       bool
	ArgLine       int
}

// inkWord is one pdftotext -bbox word: points, top-left origin (synctex view's frame).
type inkWord struct {
	Page           int
	X0, Y0, X1, Y1 float64
}

type locatedFormula struct {
	Display bool
	Page    int
	SX, SY  float64 // start point, its math-on node (inline); the box's left edge at its middle (display)
	HasEnd  bool
	EPage   int
	EX, EY  float64    // end point, its math-off node (inline); the box's right edge (display)
	Line    int        // the formula's first source line in the split copy
	Box     [4]float64 // display: SyncTeX's box, x0 y0 x1 y1
	Ink     []int      // display: the indices in mathLocated.Words whose centre lies in Box — what a whole region holds
}

func locateMathCorpusSource(t *testing.T, s mathSource, data []byte, dir string, tl mathTools, r *mathCorpusResult) (mathLocated, error) {
	// The cache is keyed by the source, the tools and this file: a change to how a formula is scanned, split or located
	// is a change to every located point.
	self, err := mathCorpusSelf()
	if err != nil {
		return mathLocated{}, err
	}
	cache := filepath.Join(dir, "located", s.sha256[:16]+"-"+tl.key+"-"+self+".json")
	if b, err := os.ReadFile(cache); err == nil {
		var l mathLocated
		if json.Unmarshal(b, &l) == nil {
			if _, err := os.Stat(l.PDF); err == nil {
				return l, nil
			}
		}
	}
	var l mathLocated
	work, err := os.MkdirTemp("", "mathcorpus-src-")
	if err != nil {
		return l, err
	}
	defer os.RemoveAll(work)
	outA, err := os.MkdirTemp("", "mathcorpus-orig-")
	if err != nil {
		return l, err
	}
	defer os.RemoveAll(outA)
	outB, err := os.MkdirTemp("", "mathcorpus-split-")
	if err != nil {
		return l, err
	}
	defer os.RemoveAll(outB)

	main, err := unpackMathSource(data, work)
	if err != nil {
		r.Status = "not-single-tex"
		return l, nil
	}
	orig, err := os.ReadFile(filepath.Join(work, main))
	if err != nil {
		return l, err
	}
	formulas := scanTeXFormulas(string(orig))
	l.Main = filepath.Base(main)
	r.Scanned = len(formulas)
	l.Scanned = len(formulas)

	// pandoc's count, from stdin so nothing beside the one file is reachable even before --sandbox.
	pm, err := pandocMaths(tl, work, orig)
	if err != nil {
		r.Status = "pandoc-failed"
		return l, nil
	}
	// A count, never a gate (/pending 1014, PLAN-mathml-gate D8). Pandoc drops the labels of a picture, a custom
	// environment's formulas and a \takeout, moves a footnote, and counts a `$` inside a macro used in maths: on the ten
	// held-out sources it excluded, that was most of the difference, and the source was dropped whole for it. What a gate
	// on it protected against — a scanner that misses formulas — is asked of TeX instead: `Unscanned`, below.
	r.Pandoc, l.Pandoc = len(pm.kinds), len(pm.kinds)
	// The parser's reference (P03.S01): each scanned formula's source TeX, and pandoc's MathML for it.
	if l.MathML, err = pandocMathML(tl, work, string(orig), formulas); err != nil {
		l.RefError = err.Error() // the source is scored for regions and not for the parser, and the count says so
	}
	for _, f := range formulas {
		l.TeX = append(l.TeX, f.text)
	}

	start := time.Now()
	jobPDF := strings.TrimSuffix(main, filepath.Ext(main)) + ".pdf"
	if !buildMathSource(tl, work, outA, main) {
		r.Status = "build-failed"
		return l, nil
	}
	split := splitTeXFormulas(string(orig), formulas)
	splitFormulas, diagrams := scanTeX(split)
	l.Diagrams = diagrams
	if len(splitFormulas) != len(formulas) {
		r.Status = "split-differs"
		return l, nil
	}
	for i := range formulas {
		if splitFormulas[i].text != formulas[i].text {
			r.Status = "split-differs"
			return l, nil
		}
	}
	if err := os.WriteFile(filepath.Join(work, main), []byte(split), 0o600); err != nil {
		return l, err
	}
	if !buildMathSource(tl, work, outB, main) {
		r.Status = "build-failed"
		return l, nil
	}
	l.BuildSeconds = time.Since(start).Seconds()
	ta, errA := toolOutput(toolTimeout, "", tl.pdftotext, filepath.Join(outA, jobPDF), "-")
	tb, errB := toolOutput(toolTimeout, "", tl.pdftotext, filepath.Join(outB, jobPDF), "-")
	if errA != nil || errB != nil {
		return l, fmt.Errorf("pdftotext: %v, %v", errA, errB)
	}
	if !bytes.Equal(ta, tb) {
		r.Status = "split-differs"
		return l, nil
	}
	// The bibliography files the source ships, which the scanner does not read: which of their lines hold maths.
	bbls, _ := filepath.Glob(filepath.Join(work, "*.bbl"))
	for _, b := range bbls {
		src, err := os.ReadFile(b)
		if err != nil {
			return l, err
		}
		if l.BblMaths == nil {
			l.BblMaths = map[string][]int{}
		}
		l.BblMaths[filepath.Base(b)] = bblMaths(string(src))
	}
	l.Pages = bytes.Count(ta, []byte("\f"))

	sv := synctexViewer{tl: tl, dir: work, input: main, pdf: filepath.Join(outB, jobPDF), cache: map[int][]synctexRecord{}}
	if sv.math, err = synctexMathNodes(filepath.Join(outB, strings.TrimSuffix(main, filepath.Ext(main))+".synctex.gz"), main); err != nil {
		return l, fmt.Errorf("the SyncTeX file: %v", err)
	}
	if sv.pages, err = os.MkdirTemp(outB, "pages-"); err != nil {
		return l, err
	}
	if err := splitSynctex(filepath.Join(outB, strings.TrimSuffix(jobPDF, ".pdf")+".synctex.gz"), sv.pages); err != nil {
		return l, fmt.Errorf("the SyncTeX file: %v", err)
	}
	words, err := pdftotextWords(tl, filepath.Join(outB, jobPDF))
	if err != nil {
		return l, fmt.Errorf("pdftotext -bbox: %v", err)
	}
	l.Words = words
	type placed struct {
		lf  locatedFormula
		ok  bool
		err error
	}
	at := make([]placed, len(splitFormulas))
	const hands = 8
	var wg sync.WaitGroup
	var next atomic.Int64 // one at a time: a display asks a question for each word in its box, an inline formula two
	for range hands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			own := sv // the math nodes are shared and only read; what `view` remembers is this hand's own
			own.cache = map[int][]synctexRecord{}
			for {
				i := int(next.Add(1)) - 1
				if i >= len(splitFormulas) {
					return
				}
				p := &at[i]
				if p.lf, p.ok, p.err = own.locate(splitFormulas[i]); p.err == nil && p.ok && p.lf.Display {
					p.lf.Ink, p.err = displayInk(words, p.lf, l.Main, own.edit)
					p.ok = len(p.lf.Ink) > 0 // a display with no word in its box cannot be scored by its ink
				}
				if p.err != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	for _, p := range at {
		if p.err != nil {
			return l, p.err // a SyncTeX that answered an error is never an unlocated formula
		}
	}
	for i, f := range splitFormulas {
		lf, ok := at[i].lf, at[i].ok
		l.Lines = append(l.Lines, scannedLines{f.line, f.endLine, ok, f.argLine})
		if !ok {
			l.Unlocated++
			continue
		}
		l.Formulas = append(l.Formulas, lf)
	}
	l.Unscanned = unscannedMaths(sv.math, l.Lines, l.Diagrams)

	// Keep the split build (written to a temporary name, then renamed) and the cache entry, so a rerun resumes.
	built, err := mathCorpusBuilt(dir, s, tl)
	if err != nil {
		return l, err
	}
	if err := copyThenRename(filepath.Join(outB, jobPDF), built); err != nil {
		return l, err
	}
	// And its SyncTeX file beside it, which `synctex edit` finds by the PDF's name: scoring asks it where a region that
	// matched no located formula came from (mathScore.judge).
	if err := copyThenRename(filepath.Join(outB, strings.TrimSuffix(jobPDF, ".pdf")+".synctex.gz"), strings.TrimSuffix(built, ".pdf")+".synctex.gz"); err != nil {
		return l, err
	}
	l.PDF = built
	b, _ := json.Marshal(l)
	if err := writeThenRename(cache, b); err != nil {
		return l, err
	}
	return l, nil
}

// unpackMathSource writes a source — a gzipped tar, a gzipped single file, a plain tar or a plain .tex — into dir and
// names its one .tex file. Only regular files are written, under clean relative names, within fixed caps; a source
// with no .tex or more than one is refused (pandoc --sandbox cannot follow \input).
func unpackMathSource(data []byte, dir string) (string, error) {
	const maxFiles, maxBytes = 2000, 512 << 20
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		un, err := io.ReadAll(io.LimitReader(zr, maxBytes+1))
		if err != nil || len(un) > maxBytes {
			return "", errors.New("gzip unreadable or over the cap")
		}
		data = un
	}
	isTar := len(data) > 262 && string(data[257:262]) == "ustar"
	if !isTar {
		if !looksLikeTeX(data) {
			return "", errors.New("not TeX")
		}
		return "main.tex", os.WriteFile(filepath.Join(dir, "main.tex"), data, 0o600)
	}
	tr := tar.NewReader(bytes.NewReader(data))
	var texs []string
	files, total := 0, int64(0)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		name := path.Clean(strings.TrimPrefix(h.Name, "./"))
		if h.Typeflag == tar.TypeDir || name == "." {
			continue
		}
		if h.Typeflag != tar.TypeReg || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.Count(name, "/") > 8 {
			continue // links, devices and names that leave the directory are never written
		}
		files++
		total += h.Size
		if files > maxFiles || total > maxBytes {
			return "", errors.New("over the cap")
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return "", err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(f, io.LimitReader(tr, h.Size))
		f.Close()
		if err != nil {
			return "", err
		}
		if strings.EqualFold(path.Ext(name), ".tex") {
			texs = append(texs, filepath.FromSlash(name))
		}
	}
	if len(texs) != 1 {
		return "", fmt.Errorf("%d .tex files", len(texs))
	}
	return texs[0], nil
}

func looksLikeTeX(b []byte) bool {
	head := b
	if len(head) > 1<<16 {
		head = head[:1<<16]
	}
	return bytes.Contains(head, []byte(`\documentclass`)) || bytes.Contains(head, []byte(`\begin{document}`))
}

// buildMathSource runs pdflatex once under the hostile-sources pin: paranoid file access set through the environment
// (kpathsea reads openin_any/openout_any/shell_escape from it, measured with kpsewhich -var-value), no shell escape,
// nonstop and halting on the first error, a wall-clock timeout, a cap on any file it writes, and its output outside
// the source's directory. The instrument's TeX tree is reached through this environment alone (TEXMFHOME, and TEXMFVAR
// beside it so a generated font goes there, never to ~/.texlive*), and its maps by `\pdfmapfile{+…}` on the first
// line; pdfTeX names the job after the first file \input, so the outputs keep the source's name.
func buildMathSource(tl mathTools, work, out, main string) bool {
	if strings.ContainsAny(main, "\\{}%#$&^~ \t\n") {
		return false // a name TeX would read as code is not built (it goes on the first line)
	}
	first := ""
	for _, m := range texTreeMaps {
		first += `\pdfmapfile{+` + m + `}`
	}
	first += `\input{` + main + `}`
	// TEXMFVAR is the build's own, made empty and removed after: a font one build generates (mktexpk, mktextfm) is never
	// read by the next, so the corpus does not depend on the order its sources are built in.
	texvar, err := os.MkdirTemp("", "mathcorpus-texmfvar-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(texvar)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second) // past `timeout 120`, for bash and ulimit
	defer cancel()
	cmd := toolCmd(ctx, work, "bash", "-c", `ulimit -f 524288 || exit 1; exec timeout 120 "$0" -no-shell-escape -interaction=nonstopmode -halt-on-error -synctex=1 -output-directory="$1" "$2"`,
		tl.pdflatex, out, first)
	cmd.Env = append(os.Environ(), "openin_any=p", "openout_any=p", "shell_escape=f", "SOURCE_DATE_EPOCH=1765065600",
		"TEXMFHOME="+tl.texmf, "TEXMFVAR="+texvar)
	if err := cmd.Run(); err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(out, strings.TrimSuffix(main, filepath.Ext(main))+".pdf"))
	return err == nil
}

// pandocMathKinds lists the formulas pandoc's LaTeX reader finds, in order — the title's and the abstract's (meta)
// first, as a paper typesets them, then the body — as display (true) or inline (false).
func pandocMathKinds(tl mathTools, dir string, tex []byte) ([]bool, error) {
	pm, err := pandocMaths(tl, dir, tex)
	return pm.kinds, err
}

// pandocMath is what pandoc's reader made of a source's formulas, in its order: each one's kind.
type pandocMath struct {
	kinds []bool
}

func pandocMaths(tl mathTools, dir string, tex []byte) (pandocMath, error) {
	var pm pandocMath
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second) // past `timeout 60`
	defer cancel()
	cmd := toolCmd(ctx, dir, "timeout", "60", tl.pandoc, "--sandbox", "+RTS", "-M512m", "-RTS", "-f", "latex", "-t", "json")
	cmd.Stdin = bytes.NewReader(tex)
	out, err := cmd.Output()
	if err != nil {
		return pm, err
	}
	var doc struct {
		Meta   map[string]any `json:"meta"`
		Blocks any            `json:"blocks"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return pm, err
	}
	var walk func(any)
	walk = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			if v["t"] == "Math" {
				if c, ok := v["c"].([]any); ok && len(c) == 2 {
					if k, ok := c[0].(map[string]any); ok {
						pm.kinds = append(pm.kinds, k["t"] == "DisplayMath")
					}
				}
				return
			}
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(v[k])
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		}
	}
	metaKeys := []string{"title", "subtitle", "abstract"}
	rest := []string{}
	for k := range doc.Meta {
		if k != "title" && k != "subtitle" && k != "abstract" {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range append(metaKeys, rest...) {
		if v, ok := doc.Meta[k]; ok {
			walk(v)
		}
	}
	walk(doc.Blocks)
	return pm, nil
}

// pandocMathML is the reference (D10): pandoc/texmath's MathML for each scanned formula, asked of the same pandoc with
// the same sandbox, timeout and memory cap. Its input is the source's own preamble (its macros) and then the scanned
// formulas in the scanner's order, one paragraph each (`formulaDocument`), so the i-th paragraph is formula i BY
// CONSTRUCTION — a whole-source render orders formulas as pandoc's reader meets them, which is not always the scanner's
// order (measured on the first run: `$\R_{>0}$` was given the MathML of the formula after it). A paragraph count or a
// display kind that disagrees is an error for the source, never a shifted pairing. A formula texmath cannot render is
// written as TeX in a span: its reference is "" (the grill pin: labelled when the parser read a tree, never dropped).
func pandocMathML(tl mathTools, dir string, src string, fs []texFormula) ([]string, error) {
	// Each formula follows a paragraph naming it, and is read back from between two such paragraphs: a formula pandoc
	// drops, or sets as two paragraphs, costs its own reference and no other's.
	marked := make([]texFormula, len(fs))
	for i, f := range fs {
		marked[i] = f
		marked[i].text = fmt.Sprintf("%s%d\n\n%s", refMarker, i, f.text)
	}
	doc, err := formulaDocument(src, marked, "\n\n")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := toolCmd(ctx, dir, "timeout", "60", tl.pandoc, "--sandbox", "+RTS", "-M512m", "-RTS", "-f", "latex", "-t", "html", "--math-method=mathml")
	cmd.Stdin = strings.NewReader(doc)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	refs := make([]string, len(fs))
	for i, p := range refParagraphs(string(out), len(fs)) {
		a, b := strings.Index(p, "<math"), strings.Index(p, "</math>")
		if a < 0 || b < a {
			continue // texmath could not render it
		}
		if block := strings.Contains(p[a:min(len(p), a+40)], `display="block"`); block != fs[i].display {
			continue // pandoc read it as another kind than the scanner: no reference, so it is counted unpaired
		}
		refs[i] = p[a : b+len("</math>")]
	}
	return refs, nil
}

// refMarker opens the paragraph that names the formula after it in the reference document.
const refMarker = "NIBREFERENCE"

// refParagraphs cuts pandoc's page at the marker paragraphs: what follows marker i and stands before the next is
// formula i's, and a marker that is not there leaves "".
func refParagraphs(html string, n int) []string {
	out := make([]string, n)
	parts := strings.Split(html, "<p>"+refMarker)
	for _, p := range parts[1:] {
		num, rest, ok := strings.Cut(p, "</p>")
		i, err := strconv.Atoi(strings.TrimSpace(num))
		if ok && err == nil && i >= 0 && i < n {
			out[i] = rest
		}
	}
	return out
}

// formulaDocument is the source's preamble and then each scanned formula, in the scanner's order, separated by sep:
// the reference's input (a blank line: one paragraph each) and the synthetic corpus's (a page each).
func formulaDocument(src string, fs []texFormula, sep string) (string, error) {
	begin := strings.Index(src, `\begin{document}`)
	if begin < 0 {
		return "", fmt.Errorf("no \\begin{document}")
	}
	var b strings.Builder
	b.WriteString(src[:begin])
	b.WriteString("\\begin{document}\n")
	for i, f := range fs {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(f.text)
	}
	b.WriteString("\n\\end{document}\n")
	return b.String(), nil
}

// ---- the scanner and the line-split copy ----

type texFormula struct {
	display       bool
	start, end    int // byte offsets: [start, end)
	line, endLine int // 1-based source lines of the first and last byte
	text          string
	// argLine is, for a formula inside a moving argument (`movingArguments`), the source line SyncTeX tags its boxes
	// with: where the argument closes, or for the title the line of \maketitle; 0 for any other formula. argIdx and
	// argN are its place among, and the number of, the formulas sharing that argLine.
	argLine, argIdx, argN int
}

// movingArgCommands are the commands whose argument TeX reads whole before it sets it — a sectioning title, a caption,
// a footnote — and the delimiter that argument opens with: `{` (after an optional `*` and `[…]`, both skipped), or `[`
// for \item's label.
var movingArgCommands = map[string]byte{
	"part": '{', "chapter": '{', "section": '{', "subsection": '{', "subsubsection": '{', "paragraph": '{',
	"subparagraph": '{', "caption": '{', "subcaption": '{', "footnote": '{', "thanks": '{', "title": '{', "item": '[',
	// And the commands that set a run of text from an argument: a paragraph marked as revised is one \textcolor of many
	// lines, and every formula in it is tagged where it closes (measured 2026-12-30, 1806.00872: 157 formulas).
	"textcolor": '{', "emph": '{', "textit": '{', "textbf": '{', "textsl": '{', "textsc": '{', "textrm": '{', "textsf": '{', "mbox": '{',
}

// movingArg is one moving argument: its bytes (open, close] and the source line its boxes are tagged with.
type movingArg struct {
	open, close, line int
}

// movingArguments finds the moving arguments of s (comments and verbatim already blanked) whose formulas TeX tags
// with another line than their own: it reads the argument as tokens, and a token keeps no line, so every box set from
// it is tagged with the line TeX is reading when it sets it — where the argument closed (measured, A2: `$q$` in
// `\section{$q$-…}`, `$\theta = 1.5$` in a subcaption whose `}` is the next line), and for the title, written in the
// preamble and set by \maketitle, that line. An argument with no closing delimiter is none.
func movingArguments(s string, lineOf func(int) int) []movingArg {
	var out []movingArg
	maketitle := -1
	if m := regexp.MustCompile(`\\maketitle\b`).FindStringIndex(s); m != nil {
		maketitle = lineOf(m[0])
	}
	// closing is where the group opened at i (by open) closes at TeX's brace depth 0, or -1.
	closing := func(i int, open byte) int {
		depth := 0
		for j := i + 1; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case '{':
				depth++
			case '}':
				if depth == 0 && open == '{' {
					return j
				}
				depth--
			case ']':
				if depth == 0 && open == '[' {
					return j
				}
			}
		}
		return -1
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		j := i + 1
		for j < len(s) && isLetter(s[j]) {
			j++
		}
		name := s[i+1 : j]
		open, ok := movingArgCommands[name]
		if !ok {
			i = max(j-1, i+1)
			continue
		}
		skip := func() {
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
		}
		skip()
		if open == '{' {
			if j < len(s) && s[j] == '*' {
				j++
				skip()
			}
			if j < len(s) && s[j] == '[' {
				if k := closing(j, '['); k >= 0 {
					j = k + 1
					skip()
				}
			}
		}
		if name == "textcolor" && j < len(s) && s[j] == '{' { // its first argument is the colour
			if k := closing(j, '{'); k >= 0 {
				j = k + 1
				skip()
			}
		}
		if j >= len(s) || s[j] != open {
			i = j - 1
			continue
		}
		k := closing(j, open)
		if k < 0 {
			continue
		}
		line := lineOf(k)
		if name == "title" {
			if maketitle < 0 {
				continue // a title never set tags nothing
			}
			line = maketitle
		}
		out = append(out, movingArg{j, k, line})
		i = j // an argument inside this one is found, and the outermost decides (below)
	}
	return out
}

var texMathEnv = regexp.MustCompile(`^\\begin\{((equation|align|gather|multline|eqnarray|displaymath|math|flalign|alignat|dmath)\*?)\}`)

// scanTeXFormulas finds every formula in the title and after \begin{document} — $…$, \(…\) and the math environment inline; $$…$$,
// \[…\] and the display environments — skipping comments and verbatim. A formula inside another is part of it.
func scanTeXFormulas(src string) []texFormula {
	fs, _ := scanTeX(src)
	return fs
}

// texLines is a stretch of source lines, 1-based, both ends in it.
type texLines struct{ Line, EndLine int }

func inLines(ls []texLines, n int) bool {
	for _, l := range ls {
		if n >= l.Line && n <= l.EndLine {
			return true
		}
	}
	return false
}

// diagramEnvs are the environments that draw: their `$…$` are labels placed by coordinates, which pandoc drops and
// SyncTeX cannot place (pgf moves them by a PDF matrix TeX does not see), so they are no formula of the text.
var diagramEnvs = regexp.MustCompile(`^\\begin\{(tikzpicture|tikzcd|picture|pspicture|CD)\*?\}`)

// textBox is a command whose argument is text inside maths, where a `$` opens a formula of its own instead of closing
// the one it stands in.
var textBox = regexp.MustCompile(`^\\(mbox|hbox|vbox|text|textrm|textnormal|textit|textbf|textsf|texttt|textup|intertext|shortstack|txt|fbox|framebox|makebox|parbox)\s*(\[[^\]]*\])*\s*\{`)

// closingBrace is the offset just past the `}` that closes a group opened before p, or -1 with none before end.
func closingBrace(s string, p, end int) int {
	for depth := 1; p < end; p++ {
		switch s[p] {
		case '\\':
			p++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return p + 1
			}
		}
	}
	return -1
}

// displayMacros are a source's own names for a display's edges: `\be` for \begin{equation}, `\ee` for its end, and a
// macro holding a display whole. Only a definition with no parameter is read, and `\bea` for an equation holding an
// aligned opens the outer one.
type displayMacros struct {
	open  map[string]string   // name → the maths environment it opens and does not close
	close map[string][]string // environment → the names that close it
	whole map[string]bool     // name → it sets one display itself
}

var macroDef = regexp.MustCompile(`\\(?:(?:re)?newcommand|providecommand|DeclareRobustCommand|def)\*?\s*\{?\\([a-zA-Z]+)\}?\s*\{`)

func displayMacrosOf(s string) (displayMacros, []texSpan) {
	m := displayMacros{map[string]string{}, map[string][]string{}, map[string]bool{}}
	var defs []texSpan
	for _, d := range macroDef.FindAllStringSubmatchIndex(s, -1) {
		e := closingBrace(s, d[1], len(s))
		if e < 0 {
			continue
		}
		name, body := s[d[2]:d[3]], s[d[1]:e-1]
		var env string
		if at := strings.Index(body, `\begin{`); at >= 0 {
			if b := texMathEnv.FindStringSubmatch(body[at:]); b != nil {
				env = b[1]
			}
		}
		ends := regexp.MustCompile(`\\end\{([a-zA-Z]+\*?)\}`).FindAllStringSubmatch(body, -1)
		switch {
		case env != "" && strings.Contains(body, `\end{`+env+`}`):
			m.whole[name] = true
		case env != "":
			m.open[name] = env
		case len(ends) > 0:
			for _, x := range ends {
				m.close[x[1]] = append(m.close[x[1]], name)
			}
		default:
			continue
		}
		defs = append(defs, texSpan{d[0], e})
	}
	return m, defs
}

type texSpan struct{ start, end int }

// endOf is the offset just past the first thing in s[from:end] that closes env — written out, or by one of the source's
// own macros — or -1.
func (m displayMacros) endOf(s, env string, from, end int) int {
	best := -1
	if j := strings.Index(s[from:end], `\end{`+env+`}`); j >= 0 {
		best = from + j + len(`\end{`+env+`}`)
	}
	for _, name := range m.close[env] {
		for p := from; ; {
			j := strings.Index(s[p:end], `\`+name)
			if j < 0 {
				break
			}
			e := p + j + 1 + len(name)
			if e >= len(s) || !isLetter(s[e]) {
				if best < 0 || e < best {
					best = e
				}
				break
			}
			p = e
		}
	}
	return best
}

// unscannedMaths counts the formulas TeX set inline from the main file on lines that no scanned formula and no diagram
// holds. SyncTeX writes a node where maths opens and one where it closes, so it is half the nodes there; a macro whose
// body is maths is tagged where it is used, which is a formula the scanner cannot see and says so.
func unscannedMaths(nodes map[int][]synctexMath, lines []scannedLines, diagrams []texLines) int {
	n := 0
	for at, ms := range nodes {
		held := inLines(diagrams, at)
		for _, l := range lines {
			held = held || at >= l.Line && at <= l.EndLine || at == l.ArgLine
		}
		if !held {
			n += len(ms)
		}
	}
	return n / 2
}

// scanTeX is scanTeXFormulas with the diagrams it read past.
func scanTeX(src string) ([]texFormula, []texLines) {
	t := []byte(src)
	// Blank comments, keeping every offset.
	for i := 0; i < len(t); i++ {
		switch t[i] {
		case '\\':
			i++
		case '%':
			for ; i < len(t) && t[i] != '\n'; i++ {
				t[i] = ' '
			}
		}
	}
	s := string(t)
	for _, env := range []string{"verbatim", "verbatim*", "lstlisting", "minted", "comment"} {
		for {
			a := strings.Index(s, `\begin{`+env+`}`)
			if a < 0 {
				break
			}
			e := `\end{` + env + `}`
			b := strings.Index(s[a:], e)
			if b < 0 {
				b = len(s) - a
			} else {
				b += len(e)
			}
			s = s[:a] + strings.Repeat(" ", b) + s[a+b:]
		}
	}
	begin := strings.Index(s, `\begin{document}`)
	end := strings.Index(s, `\end{document}`)
	if begin < 0 {
		return nil, nil
	}
	if end < 0 {
		end = len(s)
	}
	lineOf := func(p int) int { return strings.Count(src[:p], "\n") + 1 }
	var out []texFormula
	var diagrams []texLines
	diagram := func(a, b int) { diagrams = append(diagrams, texLines{lineOf(a), lineOf(b - 1)}) }
	macros, defs := displayMacrosOf(s)
	for _, d := range defs { // a definition is where its macro is written, never a use of it
		s = s[:d.start] + strings.Repeat(" ", d.end-d.start) + s[d.end:]
	}
	add := func(display bool, a, b int) {
		if b > len(src) {
			b = len(src)
		}
		out = append(out, texFormula{display: display, start: a, end: b, line: lineOf(a), endLine: lineOf(b - 1), text: src[a:b]})
	}
	scan := func(begin, end int) {
		for i := begin; i < end; {
			c := s[i]
			if c == '\\' {
				if s[i:min(i+5, len(s))] == `\verb` && i+6 < end && !isLetter(s[i+5]) {
					d := s[i+5]
					j := strings.IndexByte(s[i+6:end], d)
					if j < 0 {
						break
					}
					i += 6 + j + 1
					continue
				}
				if m := diagramEnvs.FindStringSubmatch(s[i:end]); m != nil {
					e := `\end{` + strings.TrimSuffix(strings.TrimPrefix(m[0], `\begin{`), "}") + `}`
					if j := strings.Index(s[i:end], e); j >= 0 {
						diagram(i, i+j+len(e))
						i += j + len(e)
						continue
					}
				}
				if e := xymatrixEnd(s, i, end); e > 0 {
					diagram(i, e)
					i = e
					continue
				}
				if m := texMathEnv.FindStringSubmatch(s[i:end]); m != nil {
					e := macros.endOf(s, m[1], i, end)
					if e < 0 {
						break
					}
					add(m[2] != "math", i, e)
					i = e
					continue
				}
				if n := i + 1 + len(leadingLetters(s[i+1:end])); n > i+1 {
					name := s[i+1 : n]
					if macros.whole[name] {
						add(true, i, n)
						i = n
						continue
					}
					if env := macros.open[name]; env != "" {
						if e := macros.endOf(s, env, n, end); e > 0 {
							add(env != "math", i, e)
							i = e
							continue
						}
					}
				}
				if strings.HasPrefix(s[i:], `\[`) || strings.HasPrefix(s[i:], `\(`) {
					closer := `\]`
					if s[i+1] == '(' {
						closer = `\)`
					}
					j := strings.Index(s[i+2:end], closer)
					if j < 0 {
						break
					}
					add(s[i+1] == '[', i, i+2+j+2)
					i += 2 + j + 2
					continue
				}
				i += 2
				continue
			}
			if c == '$' {
				if strings.HasPrefix(s[i:], "$$") {
					j := strings.Index(s[i+2:end], "$$")
					if j < 0 {
						break
					}
					add(true, i, i+2+j+2)
					i += 2 + j + 2
					continue
				}
				j := i + 1
				for j < end && s[j] != '$' {
					if s[j] == '\\' {
						if m := textBox.FindString(s[j:end]); m != "" {
							if e := closingBrace(s, j+len(m), end); e > 0 {
								j = e // a `$` in there is the box's own formula, never this one's end
								continue
							}
						}
						j++
					}
					j++
				}
				if j >= end {
					break
				}
				add(false, i, j+1)
				i = j + 1
				continue
			}
			i++
		}
	}
	// The title is typeset by \maketitle in the body but written in the preamble; pandoc puts its formulas first, in
	// meta, and so does this (its mandatory argument; a short title in [..] is not typeset there).
	if m := regexp.MustCompile(`\\title\s*(\[[^\]]*\])?\s*\{`).FindStringIndex(s[:begin]); m != nil {
		depth, j := 1, m[1]
		for ; j < begin && depth > 0; j++ {
			switch s[j] {
			case '\\':
				j++
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		scan(m[1], j-1)
	}
	scan(begin, end)
	// A formula inside a moving argument takes the OUTERMOST one's line: TeX read that one whole.
	args := movingArguments(s, lineOf)
	count := map[int]int{}
	for i := range out {
		for _, a := range args {
			if out[i].start > a.open && out[i].end <= a.close+1 {
				out[i].argLine = a.line
				break // args are in source order, so the first holding it opened first: the outermost
			}
		}
		if out[i].argLine > 0 {
			out[i].argIdx = count[out[i].argLine]
			count[out[i].argLine]++
		}
	}
	for i := range out {
		out[i].argN = count[out[i].argLine]
	}
	// A diagram set inside a display is the display's, and its labels are a diagram's all the same.
	for _, f := range out {
		for p := f.start; p < f.end && p < len(s); p++ {
			if s[p] != '\\' {
				continue
			}
			if m := diagramEnvs.FindString(s[p:f.end]); m != "" {
				e := `\end` + strings.TrimPrefix(m, `\begin`)
				if j := strings.Index(s[p:f.end], e); j >= 0 {
					diagram(p, p+j+len(e))
					p += j
				}
			} else if e := xymatrixEnd(s, p, f.end); e > 0 {
				diagram(p, e)
				p = e - 1
			}
		}
	}
	return out, diagrams
}

// xymatrixEnd is the offset past an \xymatrix's body where one starts at i, else -1. Its options (`@C=1em`, `@!0`)
// stand between the name and the brace.
func xymatrixEnd(s string, i, end int) int {
	if !strings.HasPrefix(s[i:end], `\xymatrix`) {
		return -1
	}
	b := strings.IndexByte(s[i:end], '{')
	if b < 0 {
		return -1
	}
	return closingBrace(s, i+b+1, end)
}

func leadingLetters(s string) string {
	n := 0
	for n < len(s) && isLetter(s[n]) {
		n++
	}
	return s[:n]
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// splitTeXFormulas gives every formula source lines of its own without changing what TeX sets: at each formula edge a
// space becomes a newline (TeX reads both as one space), and where there is no space a comment ends the line ("%\n",
// which TeX reads as nothing). The copy's pdftotext is checked against the original's before it is believed.
func splitTeXFormulas(src string, fs []texFormula) string {
	cuts := map[int]bool{}
	for _, f := range fs {
		cuts[f.start] = true
		cuts[f.end] = true
	}
	ps := make([]int, 0, len(cuts))
	for p := range cuts {
		ps = append(ps, p)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ps)))
	out := []byte(src)
	for _, p := range ps {
		if p <= 0 || p >= len(src) {
			continue
		}
		prev, next := src[p-1], src[p]
		switch {
		// Already at a line's start or end as TeX reads it — only blanks between the cut and the line end. Cutting
		// there anyway would make a blank line (a \par), or, before a CRLF's "\r\n", an empty one.
		case blankTo(src, p, -1) || blankTo(src, p, +1):
		case next == ' ':
			out[p] = '\n'
		case prev == ' ':
			out[p-1] = '\n'
		default:
			out = append(out[:p], append([]byte("%\n"), out[p:]...)...)
		}
	}
	return string(out)
}

// blankTo says whether only spaces and tabs lie between p and the line's start (dir -1) or end (dir +1).
func blankTo(src string, p, dir int) bool {
	if dir < 0 {
		for q := p - 1; q >= 0; q-- {
			switch src[q] {
			case '\n', '\r':
				return true
			case ' ', '\t':
			default:
				return false
			}
		}
		return true
	}
	for q := p; q < len(src); q++ {
		switch src[q] {
		case '\n', '\r':
			return true
		case ' ', '\t':
		default:
			return false
		}
	}
	return true
}

// ---- SyncTeX ----

type synctexRecord struct {
	Page              int
	X, Y, H, V, W, Ht float64
}

type synctexViewer struct {
	tl    mathTools
	dir   string
	input string
	pdf   string
	pages string // the directory splitSynctex wrote, or "": then every question is asked of the whole file
	cache map[int][]synctexRecord
	math  map[int][]synctexMath // the main file's math nodes by source line, in the order TeX set them
}

type synctexMath struct {
	Page int
	X, Y float64 // points, top-left origin: the frame synctex view answers in
}

// synctexMathNodes reads the math-on and math-off nodes ("$tag,line:h,v" records) of one input file from a SyncTeX
// file. synctex view does not report them — its records for a line are glue, kerns and boxes, in no positional order —
// so an inline formula's edges are read here. Coordinates are scaled points with the file's Unit and Magnification;
// a point is 72/72.27 of a TeX point.
func synctexMathNodes(file, input string) (map[int][]synctexMath, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	out := map[int][]synctexMath{}
	unit, mag, xoff, yoff := 1.0, 1000.0, 0.0, 0.0
	tag, page := "", 0
	sc := bufio.NewScanner(io.LimitReader(zr, 1<<30))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "Input:"):
			id, name, _ := strings.Cut(strings.TrimPrefix(line, "Input:"), ":")
			if tag == "" && (filepath.Base(name) == filepath.Base(input)) {
				tag = id
			}
		case strings.HasPrefix(line, "Unit:"):
			unit, _ = strconv.ParseFloat(strings.TrimPrefix(line, "Unit:"), 64)
		case strings.HasPrefix(line, "Magnification:"):
			mag, _ = strconv.ParseFloat(strings.TrimPrefix(line, "Magnification:"), 64)
		case strings.HasPrefix(line, "X Offset:"):
			xoff, _ = strconv.ParseFloat(strings.TrimPrefix(line, "X Offset:"), 64)
		case strings.HasPrefix(line, "Y Offset:"):
			yoff, _ = strconv.ParseFloat(strings.TrimPrefix(line, "Y Offset:"), 64)
		case strings.HasPrefix(line, "{"):
			page, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "$") && tag != "":
			t, rest, ok := strings.Cut(line[1:], ",")
			if !ok || t != tag {
				continue
			}
			ln, pos, ok := strings.Cut(rest, ":")
			hs, vs, ok2 := strings.Cut(pos, ",")
			n, err1 := strconv.Atoi(ln)
			h, err2 := strconv.ParseFloat(hs, 64)
			v, err3 := strconv.ParseFloat(vs, 64)
			if !ok || !ok2 || err1 != nil || err2 != nil || err3 != nil {
				continue
			}
			scale := unit * mag / 1000 / 65536 * 72 / 72.27
			out[n] = append(out[n], synctexMath{Page: page, X: (h + xoff) * scale, Y: (v + yoff) * scale})
		}
	}
	if tag == "" {
		return nil, errors.New("the main file is not among the SyncTeX inputs")
	}
	return out, sc.Err()
}

// toolSlots bounds the SyncTeX processes running at once, over every source, two short of the machine's processors.
var toolSlots = make(chan struct{}, max(1, runtime.NumCPU()-2))

// synctexAnswer runs synctex and returns what it printed, or an error where it answered one. synctex exits 0 on most
// failures (measured, SyncTeX 1.5: a missing PDF for `view`, an input it has no tag for), so its words are read too: an
// "ERROR", or "No tag for" the input this run asked about, is an error, never "no record for this line".
func (sv *synctexViewer) synctexAnswer(args ...string) ([]byte, error) {
	if _, err := os.Stat(sv.pdf); err != nil {
		return nil, fmt.Errorf("synctex: %v", err)
	}
	toolSlots <- struct{}{} // before the clock starts: a wait for a slot is never a timeout
	defer func() { <-toolSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	cmd := toolCmd(ctx, sv.dir, sv.tl.synctex, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("synctex %s timed out after %s", args[0], toolTimeout)
	}
	all := string(out) + stderr.String()
	if err != nil || strings.Contains(all, "SyncTeX ERROR") || strings.Contains(all, "No tag for") {
		first, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(all, "This is SyncTeX command line utility, version 1.5\n")), "\n")
		return nil, fmt.Errorf("synctex %s answered an error (%v): %s", args[0], err, first)
	}
	return out, nil
}

func (sv *synctexViewer) view(line int) ([]synctexRecord, error) {
	if r, ok := sv.cache[line]; ok {
		return r, nil
	}
	out, err := sv.synctexAnswer("view", "-i", fmt.Sprintf("%d:0:%s", line, sv.input), "-o", sv.pdf)
	if err != nil {
		return nil, err
	}
	var recs []synctexRecord
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		if k == "Page" {
			n, _ := strconv.Atoi(v)
			recs = append(recs, synctexRecord{Page: n})
			continue
		}
		if len(recs) == 0 {
			continue
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		r := &recs[len(recs)-1]
		switch k {
		case "x":
			r.X = f
		case "y":
			r.Y = f
		case "h":
			r.H = f
		case "v":
			r.V = f
		case "W":
			r.W = f
		case "H":
			r.Ht = f
		}
	}
	sv.cache[line] = recs
	return recs, nil
}

// displayBlockGap is the widest vertical gap, in points, between two of a display's SyncTeX boxes in one block: a
// baselineskip at 12 pt, more than an align's \\jot and less than the 20-30 pt between a page's text and its footline.
const displayBlockGap = 12.0

// splitSynctex writes one SyncTeX file a page under dir (<page>.synctex: every input record, the preamble and postamble,
// and that page's sheet), so a question about a point reads one page and not the document: `synctex edit` is a process a
// question and parses its whole file each time. Measured 2026-12-30 over 144 random points of four papers: the same
// answer every time, in a ninth of the time.
func splitSynctex(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	all, err := io.ReadAll(z)
	if err != nil {
		return err
	}
	var shared, tail, sheet []byte
	sheets := map[int][]byte{}
	page := 0
	for _, ln := range bytes.SplitAfter(all, []byte("\n")) {
		n, sheetLine := 0, false
		if len(ln) > 1 && (ln[0] == '{' || ln[0] == '}') {
			v, err := strconv.Atoi(strings.TrimSpace(string(ln[1:])))
			n, sheetLine = v, err == nil
		}
		switch {
		case sheetLine && ln[0] == '{':
			page, sheet = n, append([]byte(nil), ln...)
		case sheetLine && page != 0:
			sheets[page] = append(sheets[page], append(sheet, ln...)...)
			page = 0
		case bytes.HasPrefix(ln, []byte("Input:")):
			shared = append(shared, ln...)
		case page != 0:
			sheet = append(sheet, ln...)
		case len(sheets) == 0:
			shared = append(shared, ln...)
		default:
			tail = append(tail, ln...)
		}
	}
	if len(sheets) == 0 {
		return fmt.Errorf("%s holds no sheet", filepath.Base(file))
	}
	for n, sh := range sheets {
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(n)+".synctex"), slices.Concat(shared, sh, tail), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// edit is `synctex edit`: the input file (its base name) and source line SyncTeX names for a point, "" and 0 for none.
func (sv *synctexViewer) edit(page int, x, y float64) (string, int, error) {
	pdf := sv.pdf
	if one := filepath.Join(sv.pages, strconv.Itoa(page)); sv.pages != "" {
		if _, err := os.Stat(one + ".synctex"); err == nil {
			pdf = one + ".pdf" // synctex finds its file by this name, and never opens the PDF
		}
	}
	out, err := sv.synctexAnswer("edit", "-o", fmt.Sprintf("%d:%.3f:%.3f:%s", page, x, y, pdf))
	if err != nil {
		return "", 0, err
	}
	input := ""
	for _, ln := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(ln, "Input:"); ok && input == "" {
			input = filepath.Base(strings.TrimSpace(v))
		}
		if v, ok := strings.CutPrefix(ln, "Line:"); ok {
			n, _ := strconv.Atoi(v)
			return input, n, nil
		}
	}
	return "", 0, nil
}

// locate places one formula of the split copy. Inline: its math-on and math-off nodes, the first and last math nodes
// SyncTeX recorded for the formula's own source lines (the split copy gives it lines of its own), are its start and
// end points. Measured on the committed fixture 2026-12-07: they land on the first glyph and within 0.4pt past the
// last, 1.2pt past a closing fraction (its null delimiter space); synctex view's records for the same lines stop short
// of the end (F1 at "sec"), and the first record of the NEXT source line is the glue after the next word ("holds,"),
// 29pt past the end.
// Display: the union of synctex view's boxes for every line of the formula that `synctex edit` sends back to one of
// those lines, on the page of its first; scoring reads the words inside it (inkIn), its number included.
func (sv *synctexViewer) locate(f texFormula) (locatedFormula, bool, error) {
	var lf locatedFormula
	if f.display {
		// Every box SyncTeX gives for the display's lines, kept as blocks: boxes on one page whose vertical gap is at most
		// displayBlockGap join one block.
		//
		// The paragraph line a display ENDS is packed when the display begins, so `view` of the display's first line
		// returns that prose line's box too (measured, 2501.10302: "The starting point is a formula…" and "…candidate:"
		// came back for \begin{align*} and $$): a box `view` also gives for the source line before the display (the
		// split copy ends the prose there) is the prose's — unless that is every box, when `view` fell back to ours.
		before := map[synctexRecord]bool{}
		prev, err := sv.view(f.line - 1)
		if err != nil {
			return lf, false, err
		}
		for _, r := range prev {
			before[r] = true
		}
		seen := map[synctexRecord]bool{}
		var recs, prose []synctexRecord
		for L := f.line; L <= f.endLine; L++ {
			got, err := sv.view(L)
			if err != nil {
				return lf, false, err
			}
			for _, r := range got {
				if r.W <= 0 || r.Ht <= 0 || r.Ht > 400 || seen[r] {
					continue
				}
				seen[r] = true
				if before[r] {
					prose = append(prose, r)
					continue
				}
				recs = append(recs, r)
			}
		}
		if len(recs) == 0 {
			recs = prose
		}
		if len(recs) == 0 {
			return lf, false, nil
		}
		sort.SliceStable(recs, func(i, j int) bool {
			if recs[i].Page != recs[j].Page {
				return recs[i].Page < recs[j].Page
			}
			return recs[i].V-recs[i].Ht < recs[j].V-recs[j].Ht
		})
		type block struct {
			page           int
			x0, y0, x1, y1 float64
			n              int
		}
		var blocks []block
		for _, r := range recs {
			if k := len(blocks) - 1; k >= 0 && blocks[k].page == r.Page && r.V-r.Ht-blocks[k].y1 <= displayBlockGap {
				b := &blocks[k]
				b.x0, b.y0, b.x1, b.y1 = math.Min(b.x0, r.H), math.Min(b.y0, r.V-r.Ht), math.Max(b.x1, r.H+r.W), math.Max(b.y1, r.V)
				b.n++
				continue
			}
			blocks = append(blocks, block{r.Page, r.H, r.V - r.Ht, r.H + r.W, r.V, 1})
		}
		// A display does not break across pages, and a box on an EARLIER page is the output routine's, shipping that page
		// out while the display was read (measured, 2501.10302: the footline of page 4 for a display set on page 5): the
		// display is on the last page, in the block there with the most boxes.
		best := blocks[len(blocks)-1]
		for _, b := range blocks {
			if b.page == best.page && b.n > best.n {
				best = b
			}
		}
		page, x0, y0, x1, y1 := best.page, best.x0, best.y0, best.x1, best.y1
		mid := (y0 + y1) / 2
		return locatedFormula{Display: true, Page: page, SX: x0, SY: mid, HasEnd: true, EPage: page, EX: x1, EY: mid, Line: f.line, Box: [4]float64{x0, y0, x1, y1}}, true, nil
	}
	var ms []synctexMath
	if f.argLine > 0 {
		// Inside a moving argument its nodes carry the argument's line, with every other formula's set from that
		// argument (`movingArguments`), and its own lines none: the formula's are its pair among them, in order — only
		// where the line holds exactly one pair per such formula, so a nested formula, a running head's copy or one the
		// scanner does not see leaves it unlocated rather than placed on another's nodes.
		if at := sv.math[f.argLine]; len(at) == 2*f.argN {
			ms = at[2*f.argIdx : 2*f.argIdx+2]
		}
	} else {
		for L := f.line; L <= f.endLine; L++ {
			ms = append(ms, sv.math[L]...)
		}
	}
	if len(ms) == 0 {
		return lf, false, nil
	}
	first, last := ms[0], ms[len(ms)-1]
	lf = locatedFormula{Page: first.Page, SX: first.X, SY: first.Y, Line: f.line}
	if len(ms) >= 2 {
		lf.HasEnd, lf.EPage, lf.EX, lf.EY = true, last.Page, last.X, last.Y
	}
	return lf, true, nil
}

// pdftotextWords reads every word's box from `pdftotext -bbox`, pages counted from 1.
var (
	bboxPage = regexp.MustCompile(`<page `)
	bboxWord = regexp.MustCompile(`<word xMin="([0-9.]+)" yMin="([0-9.]+)" xMax="([0-9.]+)" yMax="([0-9.]+)">`)
)

func pdftotextWords(tl mathTools, pdf string) ([]inkWord, error) {
	out, err := toolOutput(toolTimeout, "", tl.pdftotext, "-bbox", pdf, "-")
	if err != nil {
		return nil, err
	}
	var ws []inkWord
	page := 0
	for _, line := range strings.Split(string(out), "\n") {
		if bboxPage.MatchString(line) {
			page++
			continue
		}
		m := bboxWord.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var v [4]float64
		for i := range v {
			v[i], _ = strconv.ParseFloat(m[i+1], 64)
		}
		ws = append(ws, inkWord{Page: page, X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]})
	}
	return ws, nil
}

// inkIn names the words whose centre lies in a display's box: the display's own ink, its number included. Vertically
// the box is allowed a quarter of the word's own height, because pdftotext boxes a glyph by its font's bounding box,
// which stands above TeX's box for a radical sign (measured: 2.0 pt on the fixture, 1.7 pt on 2501.10302), while the
// nearest prose word beside any corpus display stands 7.5 pt outside it.
// displayInk is a located display's ink: the words inside its box (inkIn) less every word `synctex edit` sends to a
// line of the main file BEFORE the display's first. TeX packs the paragraph line a display ends when it reads the
// display's opening, so that line's box carries the display's line and its box is in the display's (measured, A2:
// "then", "relation", "Finally, …", "candidate:", "as:", "where" as display ink no region of the display should hold);
// the words in it were read on the prose's own lines. A word inside the display's own lines (`\text{and}`) is ink.
func displayInk(ws []inkWord, f locatedFormula, main string, edit func(page int, x, y float64) (string, int, error)) ([]int, error) {
	var out []int
	for _, i := range inkIn(ws, f.Page, f.Box) {
		w := ws[i]
		input, back, err := edit(w.Page, (w.X0+w.X1)/2, (w.Y0+w.Y1)/2)
		if err != nil {
			return nil, fmt.Errorf("synctex edit for a display's word on page %d: %w", w.Page, err)
		}
		if input == main && back > 0 && back < f.Line {
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

func inkIn(ws []inkWord, page int, box [4]float64) []int {
	var in []int
	for i, w := range ws {
		cx, cy, q := (w.X0+w.X1)/2, (w.Y0+w.Y1)/2, (w.Y1-w.Y0)/4
		if w.Page == page && cx >= box[0] && cx <= box[2] && cy >= box[1]-q && cy <= box[3]+q {
			in = append(in, i)
		}
	}
	return in
}

// ---- scoring ----

// The tolerances, in points. A point is held by a region when it lies inside the region grown by holdPad; two points
// are on one baseline when their heights differ by at most mathSameBaseline.
const (
	holdPad          = 1.5
	holdEndPad       = 2.0 // the math-off node stands past the last glyph's advance by its italic correction and \scriptspace: 1.6-1.7 pt after an italic subscript (2505.24006's L_W, λ_W, measured)
	mathSameBaseline = 2.0
)

type mathScore struct {
	located, wholeN, wholeHit, startN, startHit, regions, falsePos int
	unjudged, diagram                                              int
	matched                                                        []bool // per region: credited to a located formula
	// outcome is, per located formula in order, what the score made of it — whole, start, partial (a region holds
	// some of it, not whole), prose (whole but takes a word beside it), or miss — read only by NIB_MATHCORPUS_DUMP.
	outcome []string
}

func holds(r corpusRect, page int, x, y float64) bool {
	return r.Page == page && x >= r.X0-holdPad && x <= r.X1+holdPad && y >= r.Y0-holdPad && y <= r.Y1+holdPad
}

// holdsEnd is holds for an inline formula's end point.
func holdsEnd(r corpusRect, page int, x, y float64) bool {
	return r.Page == page && x >= r.X0-holdPad && x <= r.X1+holdEndPad && y >= r.Y0-holdPad && y <= r.Y1+holdPad
}

// endsAtItsInk is the end test past an overhang (/pending 1012): TeX puts the math-off node after the last glyph's italic
// correction, which for a script capital is 0.39 em (rsfs10's ℒ, 4.3 pt at 10.9 pt: measured in 2605.18304), past
// holdEndPad, so a region holding every glyph of `$\mathscr L$` did not hold its end. A region ends the formula when it
// spans every word whose centre stands on its line between the formula's two points, and there is one: a region that
// stops a glyph short leaves that glyph's word unspanned, so it still does not end it.
func endsAtItsInk(r corpusRect, f locatedFormula, words []inkWord) bool {
	n := 0
	for _, w := range words {
		cx, cy := (w.X0+w.X1)/2, (w.Y0+w.Y1)/2
		if w.Page != f.Page || cx < f.SX-holdPad || cx > f.EX+holdEndPad || cy < r.Y0-holdPad || cy > r.Y1+holdPad {
			continue
		}
		if !spans(r, w) {
			return false
		}
		n++
	}
	return n > 0
}

// judge takes out of the false positives each region that holds maths of the source the instrument could not place
// there. `synctex edit` sends the region's middle back to a source line; the region is UNJUDGED when that line is in
// a scanned formula's window and that formula is UNLOCATED (measured: 67 of the corpus's formulas, in subfigure
// captions, \textbf and section titles) or located on ANOTHER page (LaTeX set it again: amsart's running head repeats
// a title's $q$ on every page). A formula's window is its own lines, [Line, EndLine] exactly, and — for one inside a
// moving argument — the one line TeX tagged the argument's boxes with (`ArgLine`: where it closed; TeX reads it whole,
// measured A2: 59 of 62 prose-line false positives were regions over such a formula, sent 1–3 lines past it). Any
// formula whose window holds the line and that is located on the region's own page keeps it a false positive — a
// fragment or a miss of a formula placed there, whichever window found it. A line beside a formula, or between a
// formula and its argument's close, is prose or another box and excuses nothing (a ±1 window had excused prose next
// to an unlocated formula).
//
// A region sent to the bibliography (.bbl), a second input the scanner does not read, is unjudged only when that line
// of the .bbl holds maths ($, \(, \[ or a maths environment; measured: 2505.24725's "10 µ", "29 µ"); one sent to a
// prose line of it stays a false positive. Excused regions are counted apart and leave the denominator. A SyncTeX that
// answers an error is an error, never "sent nowhere".
func (sc *mathScore) judge(l mathLocated, regs []corpusRect, edit func(page int, x, y float64) (string, int, error)) error {
	if edit == nil {
		return nil
	}
	pageOf := map[int]int{} // a located formula's first line → its page
	for _, f := range l.Formulas {
		pageOf[f.Line] = f.Page
	}
	excuse := func(i int) {
		sc.unjudged++
		sc.falsePos--
		sc.matched[i] = true
	}
	for i, r := range regs {
		if sc.matched[i] {
			continue
		}
		input, back, err := edit(r.Page, (r.X0+r.X1)/2, (r.Y0+r.Y1)/2)
		if err != nil {
			return fmt.Errorf("synctex edit for a region on page %d: %w", r.Page, err)
		}
		if strings.HasSuffix(input, ".bbl") {
			for _, n := range l.BblMaths[input] {
				if n == back {
					excuse(i)
					break
				}
			}
			continue
		}
		if input != l.Main {
			continue // a class or package file: nothing the scanner counted
		}
		if inLines(l.Diagrams, back) {
			sc.diagram++ // a label of a picture: maths, but no formula of the text — neither hit nor false
			sc.falsePos--
			sc.matched[i] = true
			continue
		}
		held, here := false, false
		for _, sl := range l.Lines {
			if (back < sl.Line || back > sl.EndLine) && back != sl.ArgLine {
				continue
			}
			held = true
			here = here || sl.Located && pageOf[sl.Line] == r.Page
		}
		if held && !here { // an unlocated formula has no page, so it is never here
			excuse(i)
		}
	}
	return nil
}

// takesProseBeside is the display's prose-reach test for an inline formula: a region holding both its points is not
// whole when it reaches the centre of a word standing outside the formula's own span, start to end along its line
// (grown by the tolerances that hold its points). What it cannot see: a region that grows up or down over another
// line's word inside the formula's own columns — a pdftotext word of a script or a fraction is inside them too, and
// telling the two apart needs the formula's ink, which SyncTeX does not give for an inline formula.
func takesProseBeside(r corpusRect, f locatedFormula, words []inkWord) bool {
	for _, w := range words {
		cx := (w.X0 + w.X1) / 2
		if w.Page == f.Page && (cx < f.SX-holdPad || cx > f.EX+holdEndPad) && reaches(r, w) {
			return true
		}
	}
	return false
}

// spans says a region spans a word: it holds the word's left and right edges at the word's middle height.
func spans(r corpusRect, w inkWord) bool {
	cy := (w.Y0 + w.Y1) / 2
	return holds(r, w.Page, w.X0, cy) && holds(r, w.Page, w.X1, cy)
}

// reaches says a region reaches a word's centre.
func reaches(r corpusRect, w inkWord) bool {
	return holds(r, w.Page, (w.X0+w.X1)/2, (w.Y0+w.Y1)/2)
}

func scoreMathRegions(fs []locatedFormula, words []inkWord, regs []corpusRect) mathScore {
	sc := mathScore{located: len(fs), regions: len(regs)}
	matched := make([]bool, len(regs))
	ink := make([]bool, len(words))
	for _, f := range fs {
		for _, i := range f.Ink {
			ink[i] = true
		}
	}
	for _, f := range fs {
		if f.Display {
			sc.wholeN++
			best, bestN, whole := -1, 0, false
			for i, r := range regs {
				n, all := 0, true
				for _, w := range f.Ink {
					if reaches(r, words[w]) {
						n++
					}
					all = all && spans(r, words[w])
				}
				if n == 0 {
					continue
				}
				if all {
					for j, w := range words {
						if !ink[j] && reaches(r, w) {
							all = false // it took prose with it
							break
						}
					}
				}
				switch {
				case all && !whole:
					best, whole = i, true
				case !whole && n > bestN:
					best, bestN = i, n
				}
			}
			switch {
			case whole:
				sc.wholeHit++
				sc.outcome = append(sc.outcome, "whole")
			case best >= 0:
				sc.outcome = append(sc.outcome, "partial")
			default:
				sc.outcome = append(sc.outcome, "miss")
			}
			if best >= 0 {
				matched[best] = true // every other region holding some of its ink is surplus: matched by nothing, counted
			}
			continue
		}
		whole := f.HasEnd && f.EPage == f.Page && math.Abs(f.EY-f.SY) <= mathSameBaseline && f.EX > f.SX
		if whole {
			sc.wholeN++
		} else {
			sc.startN++
		}
		hit, held, prose := false, false, false
		for i, r := range regs {
			if !holds(r, f.Page, f.SX, f.SY) {
				continue
			}
			matched[i], held = true, true
			ends := holdsEnd(r, f.EPage, f.EX, f.EY) || f.EPage == f.Page && endsAtItsInk(r, f, words)
			beside := ends && takesProseBeside(r, f, words)
			prose = prose || beside
			hit = hit || !whole || ends && !beside
		}
		switch {
		case hit && whole:
			sc.wholeHit++
			sc.outcome = append(sc.outcome, "whole")
		case hit:
			sc.startHit++
			sc.outcome = append(sc.outcome, "start")
		case prose:
			sc.outcome = append(sc.outcome, "prose")
		case held:
			sc.outcome = append(sc.outcome, "partial")
		default:
			sc.outcome = append(sc.outcome, "miss")
		}
	}
	for _, m := range matched {
		if !m {
			sc.falsePos++
		}
	}
	sc.matched = matched
	return sc
}

// ---- totals and the verdict ----

type mathCorpusTotals struct {
	sources, scored, excludedDocs, excludedFormulas, scannedScored int
	located, unlocated, wholeN, wholeHit, startN, startHit         int
	regions, falsePos, unjudged, diagram, unscanned                int
	excluded                                                       map[string]int
}

func (tt *mathCorpusTotals) add(r mathCorpusResult) {
	tt.sources++
	if tt.excluded == nil {
		tt.excluded = map[string]int{}
	}
	if r.Status != "scored" {
		tt.excludedDocs++
		tt.excluded[r.Status]++
		// A document refused before it was read (hash, not single-file, unreadable) has no formulas to weigh; one
		// refused after the scan weighs what the scanner found, which is what the exclusion rate is about.
		tt.excludedFormulas += r.Scanned
		return
	}
	tt.scored++
	tt.scannedScored += r.Scanned
	tt.located += r.Located
	tt.unlocated += r.Unlocated
	tt.wholeN += r.WholeN
	tt.wholeHit += r.WholeHit
	tt.startN += r.StartN
	tt.startHit += r.StartHit
	tt.regions += r.Regions
	tt.falsePos += r.FalsePos
	tt.unjudged += r.Unjudged
	tt.diagram += r.Diagram
	tt.unscanned += r.Unscanned
}

// judged is the false positives' denominator: the regions the instrument could judge.
func (tt mathCorpusTotals) judged() int { return tt.regions - tt.unjudged - tt.diagram }

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func (tt mathCorpusTotals) exclusionRate() float64 {
	return ratio(tt.excludedFormulas, tt.excludedFormulas+tt.scannedScored)
}

// unlocatedRate is the share of the scored documents' scanned formulas SyncTeX could not place: they are in no recall
// figure, so a recall over the located alone is only as good as this is small.
func (tt mathCorpusTotals) unlocatedRate() float64 {
	return ratio(tt.unlocated, tt.located+tt.unlocated)
}

// unscannedRate is the share of the formulas TeX set that the scanner did not see: like the unlocated, they are in no
// recall figure. It is what says the scanner reads a source, now that pandoc's count does not (/pending 1014).
func (tt mathCorpusTotals) unscannedRate() float64 {
	return ratio(tt.unscanned, tt.unscanned+tt.scannedScored)
}

// unjudgedRate is the share of the regions the instrument could not judge: they are in no precision figure.
func (tt mathCorpusTotals) unjudgedRate() float64 { return ratio(tt.unjudged, tt.regions) }

// excludedDocRate is the share of the listed sources that were not scored.
func (tt mathCorpusTotals) excludedDocRate() float64 { return ratio(tt.excludedDocs, tt.sources) }

func (tt mathCorpusTotals) line() string {
	ex := make([]string, 0, len(tt.excluded))
	for k, v := range tt.excluded {
		ex = append(ex, fmt.Sprintf("%s:%d", k, v))
	}
	sort.Strings(ex)
	return fmt.Sprintf("sources=%d scored=%d excluded-docs=%d [%s] excluded-formulas=%d (%.1f%% of scanned) located=%d unlocated=%d (%.3f) whole=%d/%d (%.3f) start-only=%d/%d (%.3f) regions=%d unjudged=%d (%.3f of regions) diagram=%d unscanned=%d (%.3f) false-positives=%d (%.3f of judged regions)",
		tt.sources, tt.scored, tt.excludedDocs, strings.Join(ex, " "), tt.excludedFormulas, 100*tt.exclusionRate(), tt.located, tt.unlocated, tt.unlocatedRate(),
		tt.wholeHit, tt.wholeN, ratio(tt.wholeHit, tt.wholeN), tt.startHit, tt.startN, ratio(tt.startHit, tt.startN), tt.regions, tt.unjudged, tt.unjudgedRate(), tt.diagram, tt.unscanned, tt.unscannedRate(), tt.falsePos, ratio(tt.falsePos, tt.judged()))
}

// The floors (D10; the acceptance criteria of P02.S01), and the ceilings on what the instrument leaves unmeasured
// (code review 2026-12-08, I1, I4, I6): each figure below is only as good as what it leaves out is small.
//   - Excluded documents, 10%: every listed source was admitted because it aligned on this machine, so an exclusion is a
//     change in the tools, the fetch or the instrument, not a property of the corpus; a document refused before its scan
//     (a failed fetch, not one .tex) weighs no formula, so the 5% formula gate cannot see it. Below ten sources this
//     means none.
//   - Unlocated formulas, 10%: they are in no recall figure. Measured 67 of 992 (6.8%) before this ceiling was set.
//   - Unscanned formulas, 10%: TeX set them and the scanner did not see them, so they are in no figure at all. This is
//     what holds the scanner to its sources since pandoc's count stopped excluding them (/pending 1014).
//   - Unjudged regions, 10%: they are in no precision figure. Measured 56 of 932 (6.0%) under the ±1-line window.
const (
	mathCorpusMinLocated     = 300
	mathCorpusMaxExcluded    = 0.05
	mathCorpusMaxExcludedDoc = 0.10
	mathCorpusMaxUnlocated   = 0.10
	mathCorpusMaxUnjudged    = 0.10
	mathCorpusMaxUnscanned   = 0.10
	// PLAN-pdf-maths.md "build pin A9" (2026-12-08) moved these from 0.95 / 0.02 to the measured, explained ceiling:
	// whole 986/1098 (0.898), false positives 52/1124 (0.046) after review waves A–B. They are a regression floor for
	// the carve-out; the go/no-go is D10's, at P03.
	mathCorpusMinRecall   = 0.89
	mathCorpusMaxFalsePos = 0.05
)

func (tt mathCorpusTotals) verdict() (string, string) {
	switch {
	case tt.located < mathCorpusMinLocated:
		return "insufficient", fmt.Sprintf("%d located formulas, fewer than %d", tt.located, mathCorpusMinLocated)
	case tt.exclusionRate() > mathCorpusMaxExcluded:
		return "insufficient", fmt.Sprintf("%.1f%% of the scanned formulas are in excluded documents, over %.0f%%", 100*tt.exclusionRate(), 100*mathCorpusMaxExcluded)
	case tt.excludedDocRate() > mathCorpusMaxExcludedDoc:
		return "insufficient", fmt.Sprintf("%d of %d sources excluded, over %.0f%%", tt.excludedDocs, tt.sources, 100*mathCorpusMaxExcludedDoc)
	case tt.unlocatedRate() > mathCorpusMaxUnlocated:
		return "insufficient", fmt.Sprintf("%.3f of the scanned formulas unlocated, over %.2f", tt.unlocatedRate(), mathCorpusMaxUnlocated)
	case tt.unscannedRate() > mathCorpusMaxUnscanned:
		return "insufficient", fmt.Sprintf("%.3f of the formulas TeX set were not scanned, over %.2f", tt.unscannedRate(), mathCorpusMaxUnscanned)
	case tt.unjudgedRate() > mathCorpusMaxUnjudged:
		return "insufficient", fmt.Sprintf("%.3f of the regions unjudged, over %.2f", tt.unjudgedRate(), mathCorpusMaxUnjudged)
	case ratio(tt.wholeHit, tt.wholeN) < mathCorpusMinRecall:
		return "no-go", fmt.Sprintf("whole recall %.3f under %.2f", ratio(tt.wholeHit, tt.wholeN), mathCorpusMinRecall)
	case ratio(tt.falsePos, tt.judged()) > mathCorpusMaxFalsePos:
		return "no-go", fmt.Sprintf("false positives %.3f of judged regions, over %.2f", ratio(tt.falsePos, tt.judged()), mathCorpusMaxFalsePos)
	}
	return "go", fmt.Sprintf("whole recall %.3f, false positives %.3f of judged regions, unjudged %.3f of regions, unlocated %.3f",
		ratio(tt.wholeHit, tt.wholeN), ratio(tt.falsePos, tt.judged()), tt.unjudgedRate(), tt.unlocatedRate())
}

// ---- rows: one per document, keyed by source hash, nib and tool versions, so a rerun resumes ----

func readMathCorpusRows(file string) map[string]mathCorpusResult {
	rows := map[string]mathCorpusResult{}
	b, err := os.ReadFile(file)
	if err != nil {
		return rows
	}
	for _, line := range strings.Split(string(b), "\n") {
		key, js, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		var r mathCorpusResult
		if json.Unmarshal([]byte(js), &r) == nil {
			rows[key] = r // a later row for the same key wins
		}
	}
	return rows
}

func appendMathCorpusRow(t *testing.T, file, key string, r mathCorpusResult) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s\t%s\n", key, b); err != nil {
		t.Fatal(err)
	}
}

// mathCorpusBuilt is where a source's split build is kept: one name, for the build and for the EPUB inputs.
// The name carries this file's digest as the located cache does: a build made under another split or scan is never
// read as this one's.
func mathCorpusBuilt(dir string, s mathSource, tl mathTools) (string, error) {
	self, err := mathCorpusSelf()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "built", s.sha256[:16]+"-"+tl.key+"-"+self+".pdf"), nil
}

// mathCorpusSelf is a digest of this file, which holds the scanner, the split and the locating: part of every cached
// build's name.
func mathCorpusSelf() (string, error) {
	self, err := os.ReadFile("mathcorpus_test.go")
	if err == nil {
		var score []byte
		score, err = os.ReadFile("mathparsescore_test.go") // the parser's score reads what this file caches
		self = append(self, score...)
	}
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(self)
	return hex.EncodeToString(h[:4]), nil
}

// toolTimeout bounds every tool call the instrument makes without one of its own (pdftotext, synctex, a version probe).
// The slowest measured is pdftotext -bbox on a 16-page source, under a second; a call past it is an error, never a
// stall of the whole run.
const toolTimeout = 60 * time.Second

// toolCmd is a corpus tool under ctx: killed at the deadline, and its output pipes closed WaitDelay later even when a
// child it started still holds them.
func toolCmd(ctx context.Context, dir, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// toolOutput runs a tool within timeout and returns its standard output.
func toolOutput(timeout time.Duration, dir, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := toolCmd(ctx, dir, name, args...).Output()
	if ctx.Err() != nil {
		return out, fmt.Errorf("%s timed out after %s", filepath.Base(name), timeout)
	}
	return out, err
}

func writeThenRename(dst string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func copyThenRename(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeThenRename(dst, b)
}

// TestTheCorpusNamesAMissingTeXTree — build pin A7, the Go half of the script's NOT RUN: TestMathCorpus run without the
// script's tree says so by name instead of building with the machine's TeX, and a whole tree's manifest is returned
// (it goes into each row's key, so a rebuilt tree rebuilds every source).
func TestTheCorpusNamesAMissingTeXTree(t *testing.T) {
	if _, missing := mathTeXTree(""); !strings.Contains(missing, "NIB_MATHCORPUS_TEXMF not set") {
		t.Errorf("unset: %q", missing)
	}
	dir := t.TempDir()
	for i, f := range texTreeFiles {
		if _, missing := mathTeXTree(dir); !strings.Contains(missing, f+" not in") {
			t.Errorf("without %s: %q", f, missing)
		}
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		body := ""
		if i == 0 {
			body = "lm edc2 11944816\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if m, missing := mathTeXTree(dir); missing != "" || m != "lm edc2 11944816\n" {
		t.Errorf("whole tree: manifest %q, missing %q", m, missing)
	}
	if err := os.WriteFile(filepath.Join(dir, ".nib-texmf"), []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, missing := mathTeXTree(dir); !strings.Contains(missing, "is empty") {
		t.Errorf("an empty manifest: %q", missing)
	}
}

// dumpMathCorpusSource writes, for NIB_MATHCORPUS_DUMP=<dir>, one TSV per source: every located formula the score did
// not find whole (its outcome, page, kind and TeX) and every region left a false positive (page, box, text). It is a
// diagnostic for classing misses (/pending 1012): it decides nothing and is read by no verdict. A formula's TeX is
// paired by its first source line, in scanner order among the located formulas on that line — a line whose formulas
// SyncTeX placed out of order pairs them wrongly, which the TeX column then shows.
func dumpMathCorpusSource(dir, id string, l mathLocated, regs []corpusRect, sc mathScore) error {
	byLine := map[int][]int{}
	for i, sl := range l.Lines {
		if sl.Located {
			byLine[sl.Line] = append(byLine[sl.Line], i)
		}
	}
	var b strings.Builder
	for i, f := range l.Formulas {
		out := "?"
		if i < len(sc.outcome) {
			out = sc.outcome[i]
		}
		tex := ""
		if q := byLine[f.Line]; len(q) > 0 {
			if q[0] < len(l.TeX) {
				tex = l.TeX[q[0]]
			}
			byLine[f.Line] = q[1:]
		}
		if out == "whole" || out == "start" {
			continue
		}
		kind := "inline"
		if f.Display {
			kind = "display"
		}
		fmt.Fprintf(&b, "formula\t%s\t%d\t%s\t%s\n", out, f.Page, kind, strings.Join(strings.Fields(tex), " "))
	}
	for i, r := range regs {
		if i < len(sc.matched) && sc.matched[i] {
			continue
		}
		fmt.Fprintf(&b, "region\tfalse\t%d\t%.0f,%.0f,%.0f,%.0f\t%s\n", r.Page, r.X0, r.Y0, r.X1, r.Y1, strings.Join(strings.Fields(r.Text), " "))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, strings.ReplaceAll(id, ":", "_")+".tsv"), []byte(b.String()), 0o600)
}
