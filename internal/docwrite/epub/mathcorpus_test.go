package epub

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	modelread "nib/internal/docmodel/read"
	"nib/internal/docwrite/wtest"
)

// mathCorpusEpubTimeout is how long EPUBCheck may take on one corpus EPUB; past it the run fails, never skips (PLAN-pdf-maths
// D12's textbook pin). Measured 2026-12-08 (EPUBCheck v5.4.0, the four-source corpus): EPUBs of 13.7-20.6 KB took 4.2-4.3 s
// each, the slowest 2506.05492's (16 pages, 503 formula regions), against 4.0-4.2 s for the one-page writer fixture — the
// validator's start-up dominates. 60 s is fourteen times the slowest.
const mathCorpusEpubTimeout = 60 * time.Second

// TestMathCorpusEpubs writes each scored corpus source's build as an EPUB through the model (read.Read, then Write —
// the export's own path) and runs EPUBCheck on it through wtest's one argument spelling (PLAN-pdf-maths D12, P02.S01
// T08): every EPUB must be RUN with 0 errors and 0 fatals, and the validator's version and the timeout are printed. No
// validator is NOT RUN, named, and fails, as a timeout does. It is the second half of build/mathcorpus.sh, which names
// the inputs (TestMathCorpus writes them); it skips when run any other way.
func TestMathCorpusEpubs(t *testing.T) {
	inputs := os.Getenv("NIB_MATHCORPUS_EPUBS")
	if inputs == "" {
		t.Skip("NIB_MATHCORPUS_EPUBS not set: this is an instrument, run build/mathcorpus.sh")
	}
	raw, err := os.ReadFile(inputs)
	if err != nil {
		t.Fatal(err)
	}
	v := wtest.FindEpubCheck()
	if v.NotRun != "" {
		fmt.Printf("MATHCORPUS epubcheck verdict=NOT-RUN %s\n", v.NotRun)
		t.Fatalf("EPUBCheck NOT RUN: %s", v.NotRun)
	}
	out := filepath.Join(filepath.Dir(inputs), "epub")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`^[0-9]{4}\.[0-9]{4,5}(v[0-9]+)?$`)
	n, failed := 0, 0
	worst := 0.0
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" {
			continue // the file ends in a newline; a scoring that scored nothing writes an empty file
		}
		id, pdfPath, ok := strings.Cut(line, "\t")
		if ok && strings.HasPrefix(id, "file:") {
			continue // a local source (the synthetic corpus): it decides nothing, and is no arXiv package to check
		}
		if !ok || !ids.MatchString(id) {
			t.Errorf("input line not understood: %q", line)
			failed++
			continue
		}
		pdf, err := os.ReadFile(pdfPath)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			failed++
			continue
		}
		// Pictures as the route asks for an EPUB (P02.S02b): each formula cut to a picture, so EPUBCheck reads the
		// package with its picture members.
		began := time.Now()
		doc, err := modelread.Read(context.Background(), pdf, modelread.Options{Title: id, Pictures: true, Shapes: true})
		if err != nil {
			t.Errorf("%s: the read failed: %v", id, err)
			failed++
			continue
		}
		took := time.Since(began).Seconds()
		pics, shapes := doc.Report.Formulas.Picture, 0
		for _, b := range doc.Blocks { // a formula in a table's cell is not counted here
			for _, s := range b.Spans {
				if s.Math != nil && s.Math.Shape != nil {
					shapes++
				}
			}
		}
		book, err := Write(context.Background(), doc)
		if err != nil || len(book) == 0 {
			t.Errorf("%s: no EPUB written (%v)", id, err)
			failed++
			continue
		}
		file := filepath.Join(out, id+".epub")
		if err := os.WriteFile(file+".tmp", book, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file+".tmp", file); err != nil {
			t.Fatal(err)
		}
		r, err := v.Check(file, mathCorpusEpubTimeout)
		n++
		worst = max(worst, r.Seconds)
		if err != nil {
			fmt.Printf("MATHCORPUS epub %s FAILED %v\n", id, err)
			t.Errorf("%s: %v\n%s", id, err, r.Output)
			failed++
			continue
		}
		fmt.Printf("MATHCORPUS epub %s bytes=%d formulaPictures=%d drawnAsShapes=%d readSeconds=%.1f fatals=%d errors=%d warnings=%d seconds=%.1f\n", id, len(book), pics, shapes, took, r.Fatals, r.Errors, r.Warnings, r.Seconds)
		if r.Fatals+r.Errors > 0 {
			t.Errorf("%s: %d fatals, %d errors\n%s", id, r.Fatals, r.Errors, r.Output)
			failed++
		}
	}
	verdict := "pass"
	switch {
	case n == 0 && failed == 0:
		verdict = "fail"
		t.Error("no corpus EPUB was checked: the scoring scored no source")
	case failed > 0:
		verdict = "fail"
		t.Errorf("%d corpus EPUBs failed EPUBCheck or were not written, %d checked", failed, n)
	}
	fmt.Printf("MATHCORPUS epubcheck RUN %s timeout=%s epubs=%d failed=%d slowest=%.1fs verdict=%s\n", v.Version, mathCorpusEpubTimeout, n, failed, worst, verdict)
}
