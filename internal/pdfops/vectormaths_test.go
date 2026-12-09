package pdfops

// The shape-drawn maths instrument (PLAN-pdf-maths P05.S01 T01, D11): on books that draw their inline maths as path
// fills, how many formulas does the export keep as a picture in their sentence, and how many pictures does it cut that
// hold no formula? Not a tier and not a gate, like build/mathcorpus.sh: the books are other people's, so the list is a
// LOCAL file never committed (~/nib/vector-maths-pages.txt, or NIB_VECTORMATHS_LIST), and this test skips unless it is
// named. build/vectormaths.sh is how it is run.
//
// The labels are the document's own (P05.S01's grill pin): a Prince/MathJax book tags every formula as a `Figure` whose
// `/Alt` is its spoken form, drawn under that element's marked content. A label is the union box of the paths those
// MCIDs draw; it is INLINE when a text run that is no formula's shares its line, DISPLAY otherwise, and a PICTURE (a
// graph, a photograph) when its alt describes one (`pictureAlt`) — never by the detector's own geometry. The labels are
// read before and apart from the detector: nothing here calls the stage, the stage groups paths as an untagged page's
// (it clears their marked content before the grouping door), and "shares a line" is the label's box reaching into a
// prose run's body, never the stage's band about a baseline (code review of P05.S01: a shared band hides its own misses).

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// The floor (PLAN-pdf-maths P05's external-pass pin): written before the code it judges, moved only by a dated pin
// carrying a measurement.
const (
	vectorRecallFloor  = 0.90
	vectorFPCeiling    = 0.05
	vectorMinInline    = 100 // fewer inline labels than this decides nothing: the verdict is insufficient
	vectorCoverShare   = 0.5 // a label is recalled when regions cover this share of it; a region is true when labels cover this share of it
	vectorLineReachEm  = 4.0 // a prose run beside a formula, within this many of its ems, shares its line
	vectorBodyEm       = 0.5 // a prose line's body: from its baseline up this many of its ems (the x-height, rounded up)
	vectorBodyShare    = 0.5 // how much of that body a label must cover to share the line
	vectorSampleLabels = 40  // the seeded sample a second reader checks against the drawn page (sample.tsv)
	vectorSampleSeed   = 234 // its seed: the same list gives the same sample
)

// pictureAlt is a Figure alt that describes a picture rather than speaking a formula: OpenStax writes "A graph of …",
// "The function … is graphed", "This figure has five parts".
var pictureAlt = regexp.MustCompile(`(?i)\b(graph|graphs|graphed|figure|image|shown|diagram|picture|photo|photograph|plotted|illustration)\b`)

type vectorLabel struct {
	page    int
	rect    MapRect
	alt     string
	inline  bool
	picture bool
}

// vectorMathsLabels reads a document's formula labels from its own tags: every Figure element (by its standard role),
// the paths drawn under its MCIDs and its descendants' on the page's own stream, unioned.
func vectorMathsLabels(pdf []byte) ([]vectorLabel, error) {
	ctx, err := inspectionRead(pdf)
	if err != nil {
		return nil, err
	}
	walked := pdfread.Pages(ctx)
	live, nrOf := map[int]bool{}, map[int]int{}
	for _, pa := range walked {
		if pa.Err == nil && pa.Ref != nil {
			live[pa.Ref.ObjectNumber.Value()] = true
			nrOf[pa.Ref.ObjectNumber.Value()] = pa.Nr
		}
	}
	tree, err := readStructTree(ctx, live)
	if err != nil {
		return nil, err
	}
	type key struct{ page, mcid int }
	owner := map[key]int{} // (page, mcid) -> index of the Figure in figs
	var figs []*structElem
	var collect func(e *structElem, fig int)
	collect = func(e *structElem, fig int) {
		for _, k := range e.kids {
			switch k.kind {
			case kidElement:
				if k.elem != nil {
					collect(k.elem, fig)
				}
			case kidMCID, kidMCR:
				if k.stm == 0 && k.pgObj != 0 {
					owner[key{nrOf[k.pgObj], k.mcid}] = fig
				}
			}
		}
	}
	for _, e := range tree.elems {
		if standardRole(tree, e.kind) == "Figure" {
			figs = append(figs, e)
			collect(e, len(figs)-1)
		}
	}
	boxes := map[int][4]float64{}
	pageOf := map[int]int{}
	var out []vectorLabel
	for _, pg := range walked {
		if pg.Err != nil {
			continue
		}
		pr, err := readPageDrawings(ctx, pg)
		if err != nil {
			return nil, err
		}
		here := map[int]bool{}
		for _, p := range pr.paths {
			if p.stm != 0 || p.mcid < 0 {
				continue
			}
			f, ok := owner[key{pg.Nr, p.mcid}]
			if !ok {
				continue
			}
			if b, seen := boxes[f]; seen {
				boxes[f] = unionBox(b, p.box)
			} else {
				boxes[f], pageOf[f] = p.box, pg.Nr
			}
			here[f] = true
		}
		if len(here) == 0 {
			continue
		}
		rr, err := readPageRuns(ctx, pg)
		if err != nil {
			return nil, err
		}
		var prose []textRun
		for _, r := range rr.runs {
			if _, maths := owner[key{pg.Nr, r.mcid}]; maths && r.stm == 0 {
				continue
			}
			if strings.TrimSpace(r.text) != "" && r.size > 0 {
				prose = append(prose, r)
			}
		}
		sp := newDisplaySpace(pg)
		ids := make([]int, 0, len(here))
		for f := range here {
			ids = append(ids, f)
		}
		sort.Ints(ids)
		for _, f := range ids {
			b := boxes[f]
			alt := ""
			if o, ok := figs[f].dict["Alt"]; ok {
				if s, aerr := ctx.XRefTable.DereferenceStringOrHexLiteral(o, model.V10, nil); aerr == nil {
					alt = strings.TrimRight(s, "\x00")
				}
			}
			out = append(out, vectorLabel{page: pg.Nr, rect: sp.rect(b), alt: alt, inline: sharesALine(b, prose), picture: pictureAlt.MatchString(alt)})
		}
	}
	return out, nil
}

// sharesALine says b covers at least half the body of a prose run's line (baseline to x-height) within reach of it.
func sharesALine(b [4]float64, prose []textRun) bool {
	for _, r := range prose {
		lo, hi := r.y, r.y+vectorBodyEm*r.size
		if math.Min(b[3], hi)-math.Max(b[1], lo) < vectorBodyShare*(hi-lo) {
			continue
		}
		gap := math.Max(r.x-b[2], b[0]-(r.x+r.width))
		if gap <= vectorLineReachEm*r.size {
			return true
		}
	}
	return false
}

type vectorRegion struct {
	page int
	rect MapRect
}

// vectorMathsRegions is what the export kept as shape-drawn maths: every span the stage marked `Vector`.
func vectorMathsRegions(pdf []byte) ([]vectorRegion, int, time.Duration, error) {
	start := time.Now()
	d, err := ExportReadWith(context.Background(), pdf, nil, ExportOptions{})
	took := time.Since(start)
	if err != nil {
		return nil, 0, took, err
	}
	var out []vectorRegion
	unchecked := 0 // pages whose shapes were not looked at (the stage's budget, or the carve-out's cap)
	for _, pg := range d.Pages {
		unchecked += pg.Formulas.VectorBudget
		add := func(para ExportParagraph) {
			for _, s := range para.Spans {
				if s.Math != nil && s.Math.Vector {
					out = append(out, vectorRegion{pg.Page, s.Math.Rect})
				}
			}
		}
		for _, para := range pg.Paragraphs {
			add(para)
		}
		// A formula in a table's cell is the stage's too: the runs go through the table grouping (P05 phase-close review).
		for _, tb := range pg.Tables {
			for _, row := range tb.Rows {
				for _, c := range row {
					for _, para := range c.Paragraphs {
						add(para)
					}
				}
			}
		}
	}
	return out, unchecked, took, nil
}

func rectArea(r MapRect) float64 {
	return math.Max(0, r[2]-r[0]) * math.Max(0, r[3]-r[1])
}

func rectOverlap(a, b MapRect) float64 {
	return math.Max(0, math.Min(a[2], b[2])-math.Max(a[0], b[0])) * math.Max(0, math.Min(a[3], b[3])-math.Max(a[1], b[1]))
}

type vectorScore struct {
	inline, display, pictures          int
	inlineFound, displayFound          int
	regions, falsePositives, onPicture int
}

// scoreVectorMaths judges regions against labels. A label is found when regions cover vectorCoverShare of its area; a
// region is a false positive when formula labels (inline or display) cover less than that share of it. A region on a
// picture's label is counted apart (onPicture, a graph's point), and the verdict counts it false too: it is a picture
// cut that holds no formula. A region on a display label is true: the picture holds a formula.
func scoreVectorMaths(labels []vectorLabel, regions []vectorRegion) vectorScore {
	var s vectorScore
	for _, l := range labels {
		if l.picture {
			s.pictures++
			continue
		}
		cover := 0.0
		for _, r := range regions {
			if r.page == l.page {
				cover += rectOverlap(r.rect, l.rect)
			}
		}
		found := rectArea(l.rect) > 0 && cover >= vectorCoverShare*rectArea(l.rect)
		if l.inline {
			s.inline++
			if found {
				s.inlineFound++
			}
		} else {
			s.display++
			if found {
				s.displayFound++
			}
		}
	}
	for _, r := range regions {
		s.regions++
		formula, picture := 0.0, 0.0
		for _, l := range labels {
			if l.page != r.page {
				continue
			}
			if l.picture {
				picture += rectOverlap(r.rect, l.rect)
			} else {
				formula += rectOverlap(r.rect, l.rect)
			}
		}
		switch a := rectArea(r.rect); {
		case formula >= vectorCoverShare*a && a > 0:
		case picture >= vectorCoverShare*a && a > 0:
			s.onPicture++
		default:
			s.falsePositives++
		}
	}
	return s
}

// verdict is D11's floor over a score: go, no-go, or insufficient (too few inline labels to decide anything).
func (s vectorScore) verdict() (string, string) {
	if s.inline < vectorMinInline {
		return "insufficient", fmt.Sprintf("%d inline labels, fewer than %d", s.inline, vectorMinInline)
	}
	recall := float64(s.inlineFound) / float64(s.inline)
	fp := 0.0
	if s.regions > 0 {
		fp = float64(s.falsePositives+s.onPicture) / float64(s.regions)
	}
	if recall >= vectorRecallFloor && fp <= vectorFPCeiling {
		return "go", fmt.Sprintf("recall %.3f >= %.2f, false positives %.3f <= %.2f", recall, vectorRecallFloor, fp, vectorFPCeiling)
	}
	return "no-go", fmt.Sprintf("recall %.3f (floor %.2f), false positives %.3f (ceiling %.2f)", recall, vectorRecallFloor, fp, vectorFPCeiling)
}

// parseVectorMathsList reads the local list: one PDF path a line, `#` comments and blank lines skipped.
func parseVectorMathsList(raw string) (paths []string) {
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				line = filepath.Join(home, line[2:])
			}
		}
		paths = append(paths, line)
	}
	return paths
}

func TestVectorMathsCorpus(t *testing.T) {
	list := os.Getenv("NIB_VECTORMATHS_LIST")
	if list == "" {
		t.Skip("NIB_VECTORMATHS_LIST not set: this is an instrument, run build/vectormaths.sh")
	}
	raw, err := os.ReadFile(list)
	if err != nil {
		t.Fatalf("NOT RUN: the list %s: %v", list, err)
	}
	out := os.Getenv("NIB_VECTORMATHS_OUT")
	var all vectorScore
	var labelsTSV strings.Builder
	labelsTSV.WriteString("doc\tpage\tx0\ty0\tx1\ty1\tkind\talt\n")
	var times []time.Duration
	var inlineRows []string // every inline label's labels.tsv line, for the seeded sample
	pages, failed := 0, 0
	for _, p := range parseVectorMathsList(string(raw)) {
		pdf, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("NOT RUN: %s: %v", p, err)
			failed++
			continue
		}
		labels, err := vectorMathsLabels(pdf)
		if err != nil {
			t.Errorf("%s: the labels could not be read: %v", filepath.Base(p), err)
			failed++
			continue
		}
		regions, unchecked, took, err := vectorMathsRegions(pdf)
		if err != nil {
			t.Errorf("%s: the export failed: %v", filepath.Base(p), err)
			failed++
			continue
		}
		ictx, err := inspectionRead(pdf)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
			failed++
			continue
		}
		n := len(pdfread.Pages(ictx))
		pages += n
		times = append(times, took/time.Duration(max(n, 1)))
		s := scoreVectorMaths(labels, regions)
		fmt.Printf("VECTORMATHS doc=%s pages=%d inline=%d/%d display=%d/%d pictures=%d regions=%d false-positives=%d on-pictures=%d unchecked-pages=%d export=%s\n",
			filepath.Base(p), n, s.inlineFound, s.inline, s.displayFound, s.display, s.pictures, s.regions, s.falsePositives, s.onPicture, unchecked, took.Round(time.Millisecond))
		all.inline += s.inline
		all.inlineFound += s.inlineFound
		all.display += s.display
		all.displayFound += s.displayFound
		all.pictures += s.pictures
		all.regions += s.regions
		all.falsePositives += s.falsePositives
		all.onPicture += s.onPicture
		for _, l := range labels {
			kind := "display"
			switch {
			case l.picture:
				kind = "picture"
			case l.inline:
				kind = "inline"
			}
			row := fmt.Sprintf("%s\t%d\t%.5f\t%.5f\t%.5f\t%.5f\t%s\t%s\n", filepath.Base(p), l.page, l.rect[0], l.rect[1], l.rect[2], l.rect[3], kind,
				strings.ReplaceAll(l.alt, "\t", " "))
			labelsTSV.WriteString(row)
			if kind == "inline" {
				inlineRows = append(inlineRows, row)
			}
		}
	}
	if out != "" {
		if err := os.WriteFile(filepath.Join(out, "labels.tsv"), []byte(labelsTSV.String()), 0o644); err != nil {
			t.Errorf("the labels could not be written: %v", err)
		}
		// The seeded sample a second reader checks against the drawn page: the same list gives the same 40.
		rng := rand.New(rand.NewPCG(vectorSampleSeed, 0))
		rng.Shuffle(len(inlineRows), func(i, j int) { inlineRows[i], inlineRows[j] = inlineRows[j], inlineRows[i] })
		sample := "doc\tpage\tx0\ty0\tx1\ty1\tkind\talt\n" + strings.Join(inlineRows[:min(vectorSampleLabels, len(inlineRows))], "")
		if err := os.WriteFile(filepath.Join(out, "sample.tsv"), []byte(sample), 0o644); err != nil {
			t.Errorf("the sample could not be written: %v", err)
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	med := time.Duration(0)
	if len(times) > 0 {
		med = times[len(times)/2]
	}
	v, why := all.verdict()
	if failed > 0 {
		// A document that was not measured is a run that did not measure the list: no verdict over the rest.
		v, why = "error", fmt.Sprintf("%d listed document(s) not measured", failed)
	}
	fmt.Printf("VECTORMATHS total pages=%d inline=%d/%d display=%d/%d pictures=%d regions=%d false-positives=%d on-pictures=%d export-per-page(median doc)=%s\n",
		pages, all.inlineFound, all.inline, all.displayFound, all.display, all.pictures, all.regions, all.falsePositives, all.onPicture, med.Round(time.Millisecond))
	fmt.Printf("VECTORMATHS verdict=%s %s\n", v, why)
	if v != "go" {
		t.Errorf("verdict %s: %s", v, why)
	}
}

// TestTheVectorMathsScoreCountsWhatItSays — the instrument's own rules: a region on no label is a false positive, one
// on a picture's label is counted apart, one mostly off every label is false however it touches one, a label 60% covered is found, a quarter covered is not, and fewer than
// vectorMinInline inline labels decide nothing.
func TestTheVectorMathsScoreCountsWhatItSays(t *testing.T) {
	labels := []vectorLabel{
		{page: 1, rect: MapRect{0.1, 0.1, 0.2, 0.2}, inline: true},
		{page: 1, rect: MapRect{0.3, 0.1, 0.4, 0.2}, inline: true},
		{page: 1, rect: MapRect{0.5, 0.5, 0.9, 0.9}, picture: true},
		{page: 1, rect: MapRect{0.1, 0.4, 0.2, 0.5}},
	}
	regions := []vectorRegion{
		{1, MapRect{0.1, 0.1, 0.16, 0.2}},    // 60% of the first: found, and a true region
		{1, MapRect{0.3, 0.1, 0.325, 0.2}},   // a quarter of the second: not found, still a true region
		{1, MapRect{0.6, 0.6, 0.7, 0.7}},     // on the picture
		{1, MapRect{0.95, 0.95, 0.99, 0.99}}, // on nothing
		{2, MapRect{0.1, 0.1, 0.2, 0.2}},     // the first label's place on another page: on nothing
		{1, MapRect{0.39, 0.1, 0.49, 0.2}},   // a tenth on the second label, the rest on nothing: false
		{1, MapRect{0.1, 0.4, 0.2, 0.5}},     // on the display label: a true region (it holds a formula)
	}
	s := scoreVectorMaths(labels, regions)
	want := vectorScore{inline: 2, display: 1, displayFound: 1, pictures: 1, inlineFound: 1, regions: 7, falsePositives: 3, onPicture: 1}
	if s != want {
		t.Errorf("score %+v, want %+v", s, want)
	}
	if v, _ := s.verdict(); v != "insufficient" {
		t.Errorf("two inline labels: verdict %s, want insufficient", v)
	}
	if v, _ := (vectorScore{inline: 100, inlineFound: 90, regions: 100, falsePositives: 5}).verdict(); v != "go" {
		t.Errorf("at the floor exactly: verdict %s, want go", v)
	}
	if v, _ := (vectorScore{inline: 100, inlineFound: 89, regions: 100}).verdict(); v != "no-go" {
		t.Errorf("recall 0.89: verdict %s, want no-go", v)
	}
	if v, _ := (vectorScore{inline: 100, inlineFound: 100, regions: 100, falsePositives: 6}).verdict(); v != "no-go" {
		t.Errorf("false positives 0.06: verdict %s, want no-go", v)
	}
	if v, _ := (vectorScore{inline: 100, inlineFound: 100, regions: 100, falsePositives: 3, onPicture: 3}).verdict(); v != "no-go" {
		t.Errorf("three false and three on pictures: verdict %s, want no-go (a region on a picture is no formula)", v)
	}
}
