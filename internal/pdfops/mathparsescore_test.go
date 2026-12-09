package pdfops

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"nib/internal/mathgeom"
	"nib/internal/mathml"
)

// The parser's score (PLAN-pdf-maths P03.S01, D10): every region the carve-out drew is read by `mathgeom` through the
// export read (`mathCorpusRegions`, `ExportOptions.Formulas`), paired with the source formula it stands for, and scored
// against pandoc/texmath's MathML for that formula through `mathml.Canonical` on both sides — correct, silently wrong,
// or refused (D10's three ways), with a fourth bucket for a formula texmath could not render, which is labelled when
// the parser read a tree and never dropped (the grill pin).
//
// Pairing is D10's rule: SyncTeX resolves to a line — the split copy gives every formula lines of its own, and a
// formula in a moving argument shares the line its argument closes on — so a region belongs to the formula whose lines
// `synctex edit` sends its middle to. On a line whose formula and region counts are equal they pair left to right; on
// any other line the line is EXCLUDED and counted (detection split or merged a formula there: D10's denominator pin
// caps the exclusion rate at 5% of aligned lines). A line with a formula and no region is UNDETECTED — a recall miss,
// already counted by the carve-out's floor and not a parser output — and is reported, not excluded (assumption, P03.S01
// T05: counting a miss as an exclusion would charge the parser for the carve-out's recall twice).

// parserResult is one source's parser score, resumed with its row.
type parserResult struct {
	Scored        bool            // regions came from the export read (a hand-written validation run has no parse)
	RefError      string          // why the source has no reference: its formulas are not paired, and the totals say so
	AlignedLines  int             // lines whose formula and region counts agreed
	ExcludedLines int             // lines with regions whose counts did not agree
	ExcludedForms int             // the scanned formulas on those lines
	Undetected    int             // lines with formulas and no region
	Unplaced      int             // parsed regions SyncTeX put on no scanned formula's line (dropped; counted, never paired)
	Formulas      []parsedFormula // one per paired formula
	TimesUS       []int64         // every parsed region's parse time, µs
	MaxGlyphs     int             // the most glyphs one region handed the parse
}

// parsedFormula is one paired formula's score.
type parsedFormula struct {
	Key        string // source hash, scanner index and the parser tree's digest: a label is for this tree only
	Source     string
	Index      int // the scanner's index
	Outcome    string
	Cause      string // the parser's cause when refused
	Constructs []string
	TeX        string
	Tree       string // the parser's tree as `mathml.Node.String`, canonical
	Ref        string // the reference, canonical (never shown to a labeller)
	Display    bool
	Page       int
	Rect       [4]float64
}

const (
	outcomeCorrect      = "correct"
	outcomeWrong        = "silently-wrong"
	outcomeRefused      = "refused"
	outcomeUnreferenced = "unreferenced" // texmath wrote no MathML: a tree here is labelled
)

func scoreParser(s mathSource, l mathLocated, regs []corpusRect, edit func(page int, x, y float64) (string, int, error)) (parserResult, error) {
	var pr parserResult
	for _, r := range regs {
		if r.Tree != nil || r.Parse != "" {
			pr.Scored = true
			pr.TimesUS = append(pr.TimesUS, r.ParseTime.Microseconds())
			pr.MaxGlyphs = max(pr.MaxGlyphs, r.Glyphs)
		}
	}
	if !pr.Scored {
		return pr, nil
	}
	if l.RefError != "" || len(l.MathML) != len(l.Lines) {
		pr.RefError = l.RefError
		if pr.RefError == "" {
			pr.RefError = fmt.Sprintf("%d references for %d formulas", len(l.MathML), len(l.Lines))
		}
		return pr, nil
	}
	// Each scanned formula's line, and where located its place (`l.Formulas` holds the located ones in scanner order).
	type member struct {
		index   int
		located *locatedFormula
	}
	buckets := map[int][]member{}
	bucketOf := map[int]int{} // source line → bucket
	k := 0
	for i, sl := range l.Lines {
		b := sl.Line
		if sl.ArgLine != 0 {
			b = sl.ArgLine
		}
		m := member{index: i}
		if sl.Located {
			m.located = &l.Formulas[k]
			k++
		}
		buckets[b] = append(buckets[b], m)
		for n := sl.Line; n <= sl.EndLine; n++ {
			if _, ok := bucketOf[n]; !ok {
				bucketOf[n] = b
			}
		}
		if sl.ArgLine != 0 {
			bucketOf[sl.ArgLine] = b
		}
	}
	held := map[int][]int{} // bucket → regions
	for i, r := range regs {
		if r.Tree == nil && r.Parse == "" {
			continue
		}
		input, line, err := edit(r.Page, (r.X0+r.X1)/2, (r.Y0+r.Y1)/2)
		if err != nil {
			return pr, fmt.Errorf("synctex edit for a parsed region on page %d: %w", r.Page, err)
		}
		if b, ok := bucketOf[line]; ok && input == l.Main {
			held[b] = append(held[b], i)
		} else {
			pr.Unplaced++
		}
	}
	lines := make([]int, 0, len(buckets))
	for b := range buckets {
		lines = append(lines, b)
	}
	sort.Ints(lines)
	for _, b := range lines {
		ms, rs := buckets[b], held[b]
		all := true
		for _, m := range ms {
			all = all && m.located != nil
		}
		switch {
		case len(rs) == 0:
			pr.Undetected++
			continue
		case len(rs) != len(ms) || !all: // an unlocated formula on the line cannot be ordered
			pr.ExcludedLines++
			pr.ExcludedForms += len(ms)
			continue
		}
		pr.AlignedLines++
		sort.SliceStable(ms, func(i, j int) bool {
			a, c := ms[i].located, ms[j].located
			return a.Page < c.Page || a.Page == c.Page && a.SX < c.SX
		})
		sort.SliceStable(rs, func(i, j int) bool {
			a, c := regs[rs[i]], regs[rs[j]]
			return a.Page < c.Page || a.Page == c.Page && a.X0 < c.X0
		})
		for j, m := range ms {
			pr.Formulas = append(pr.Formulas, scorePair(s, l, m.index, regs[rs[j]]))
		}
	}
	return pr, nil
}

// scorePair scores one formula against the region paired with it.
func scorePair(s mathSource, l mathLocated, i int, r corpusRect) parsedFormula {
	pf := parsedFormula{Source: s.id, Index: i, TeX: l.TeX[i], Display: r.Display, Page: r.Page, Rect: [4]float64{r.X0, r.Y0, r.X1, r.Y1}}
	var ref *mathml.Node
	if l.MathML[i] != "" {
		if n, err := mathml.ParseXML([]byte(l.MathML[i])); err == nil {
			if ref = mathml.Canonical(n); ref != nil {
				pf.Ref = ref.String()
			}
		}
	}
	if r.Tree != nil {
		if ct := mathml.Canonical(r.Tree); ct != nil {
			pf.Tree = ct.String()
		}
	}
	switch {
	case r.Tree == nil:
		pf.Outcome, pf.Cause = outcomeRefused, r.Parse
	case ref == nil:
		pf.Outcome = outcomeUnreferenced
	case pf.Tree == pf.Ref:
		pf.Outcome = outcomeCorrect
	default:
		pf.Outcome = outcomeWrong
	}
	switch {
	case ref != nil:
		pf.Constructs = constructsOf(ref)
	case r.Tree != nil:
		pf.Constructs = constructsOf(mathml.Canonical(r.Tree))
	}
	h := sha256.Sum256([]byte(pf.Tree))
	pf.Key = fmt.Sprintf("%s:%d:%s", s.sha256[:16], i, hex.EncodeToString(h[:4]))
	return pf
}

// The seven constructs D10 counts, in its order.
var parserConstructs = []string{"scripts", "fractions", "radicals", "big-operators", "delimiters", "accents", "arrays"}

var delimiterTexts = map[string]bool{"(": true, ")": true, "[": true, "]": true, "{": true, "}": true, "|": true,
	"‖": true, "⟨": true, "⟩": true, "⌊": true, "⌋": true, "⌈": true, "⌉": true}

var accentTexts = map[string]bool{"^": true, "~": true, "¯": true, "˙": true, "¨": true, "ˇ": true, "˘": true,
	"´": true, "`": true, "→": true, "⃗": true, "˚": true}

// constructsOf names the constructs a canonical tree holds.
func constructsOf(n *mathml.Node) []string {
	has := map[string]bool{}
	n.Walk(func(k *mathml.Node) {
		kids := k.Kids()
		switch k.Element() {
		case mathml.Sub, mathml.Sup, mathml.SubSup, mathml.Under, mathml.UnderOver:
			if mathml.BigOperator(kids[0].Text()) {
				has["big-operators"] = true
			} else {
				has["scripts"] = true
			}
		case mathml.Over:
			switch {
			case mathml.BigOperator(kids[0].Text()):
				has["big-operators"] = true
			case accentTexts[kids[1].Text()]:
				has["accents"] = true
			default:
				has["scripts"] = true
			}
		case mathml.Frac:
			has["fractions"] = true
		case mathml.Sqrt, mathml.Root:
			has["radicals"] = true
		case mathml.Table:
			has["arrays"] = true
		case mathml.Operator:
			if delimiterTexts[k.Text()] {
				has["delimiters"] = true
			}
		}
	})
	var out []string
	for _, c := range parserConstructs {
		if has[c] {
			out = append(out, c)
		}
	}
	return out
}

// ---- totals, labels and D10's verdict ----

type parserTotals struct {
	scored                                  bool
	alignedLines, excludedLines, undetected int
	excludedForms                           int
	formulas                                []parsedFormula
	refFailed                               []string // sources with no reference, and why
	refFailedForms                          int
	unplaced                                int
	times                                   []int64
	maxGlyphs                               int
}

func (pt *parserTotals) add(r mathCorpusResult) {
	if r.Status != "scored" || !r.Parser.Scored {
		return
	}
	pt.scored = true
	if r.Parser.RefError != "" {
		pt.refFailed = append(pt.refFailed, r.Parser.RefError)
		pt.refFailedForms += r.Scanned
		return
	}
	pt.alignedLines += r.Parser.AlignedLines
	pt.excludedLines += r.Parser.ExcludedLines
	pt.excludedForms += r.Parser.ExcludedForms
	pt.undetected += r.Parser.Undetected
	pt.unplaced += r.Parser.Unplaced
	pt.formulas = append(pt.formulas, r.Parser.Formulas...)
	pt.times = append(pt.times, r.Parser.TimesUS...)
	pt.maxGlyphs = max(pt.maxGlyphs, r.Parser.MaxGlyphs)
}

// tally is the totals' outcomes, counted: what a local source's line prints, beside the verdict and never in it.
func (pt *parserTotals) tally() string {
	n := map[string]int{}
	for _, f := range pt.formulas {
		n[f.Outcome]++
	}
	return fmt.Sprintf("formulas=%d correct=%d silently-wrong=%d refused=%d unreferenced=%d", len(pt.formulas),
		n[outcomeCorrect], n[outcomeWrong], n[outcomeRefused], n[outcomeUnreferenced])
}

// D10's thresholds.
const (
	parserMinAligned     = 1000
	parserMaxExcluded    = 0.05
	parserMaxWrong       = 0.01
	parserMinCorrect     = 0.60
	parserSampleSize     = 300
	parserConfidence     = 0.95
	parserLabelsFileName = "labels.jsonl"
	parserRequestsName   = "label-requests.jsonl"
)

// parserLabel is one hand label (the external-pass pin "who labels": an independent agent given the LaTeX, the crop and
// the parser's tree, never the score), keyed by `parsedFormula.Key`.
type parserLabel struct {
	Key     string
	Verdict string // "correct" or "wrong"
	Reason  string
}

// parserLabelRequest is what a labeller is given: never the outcome, never the reference.
type parserLabelRequest struct {
	Key     string
	Source  string
	Index   int
	TeX     string
	Tree    string
	Display bool
	PDF     string
	Page    int
	Rect    [4]float64
}

func readParserLabels(file string) (map[string]parserLabel, string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, "", err
	}
	h := sha256.Sum256(b)
	out := map[string]parserLabel{}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var l parserLabel
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			return nil, "", fmt.Errorf("a label line is not JSON: %.60q", line)
		}
		if l.Verdict != "correct" && l.Verdict != "wrong" {
			return nil, "", fmt.Errorf("label %s: verdict %q", l.Key, l.Verdict)
		}
		out[l.Key] = l
	}
	return out, hex.EncodeToString(h[:6]), sc.Err()
}

// parserSample is the seeded random 300 of those scored correct that are labelled (D10's denominator pin). The seed is
// the canonicaliser's own bytes: a canonicaliser fix after labelling draws a FRESH sample (the external-pass pin),
// never the one it was fitted to.
func parserSample(fs []parsedFormula, canonicaliser []byte) map[string]bool {
	var correct []string
	for _, f := range fs {
		if f.Outcome == outcomeCorrect {
			correct = append(correct, f.Key)
		}
	}
	sort.Strings(correct)
	h := sha256.Sum256(append([]byte("nib-parser-sample-v1\x00"), canonicaliser...))
	var seed [32]byte
	copy(seed[:], h[:])
	rng := rand.New(rand.NewChaCha8(seed))
	rng.Shuffle(len(correct), func(i, j int) { correct[i], correct[j] = correct[j], correct[i] })
	out := map[string]bool{}
	for _, k := range correct[:min(parserSampleSize, len(correct))] {
		out[k] = true
	}
	return out
}

// parserCounts is what the labels make of a set of formulas.
type parserCounts struct {
	n, correct, wrong, refused, unreferenced int
	labelledCorrect, labelledWrong           int // of the silently-wrong and unreferenced trees
	sampled, mislabels, unlabelled           int
}

func countParser(fs []parsedFormula, labels map[string]parserLabel, sample map[string]bool) parserCounts {
	var c parserCounts
	for _, f := range fs {
		c.n++
		lab, ok := labels[f.Key]
		switch f.Outcome {
		case outcomeCorrect:
			if ok && lab.Verdict == "wrong" && !sample[f.Key] {
				// A label already says this tree is wrong (made while the reference or the canonicaliser read it
				// differently): it is a wrong formula, not a correct one.
				c.wrong++
				c.labelledWrong++
				continue
			}
			c.correct++
			if sample[f.Key] {
				c.sampled++
				switch {
				case !ok:
					c.unlabelled++
				case lab.Verdict == "wrong":
					c.mislabels++
				}
			}
		case outcomeRefused:
			c.refused++
		case outcomeWrong, outcomeUnreferenced:
			if f.Outcome == outcomeWrong {
				c.wrong++
			} else {
				c.unreferenced++
			}
			switch {
			case !ok:
				c.unlabelled++
			case lab.Verdict == "wrong":
				c.labelledWrong++
			default:
				c.labelledCorrect++
			}
		}
	}
	return c
}

// bounds are D10's figures (the external-pass pin "the labels reach the verdict"): the upper bound on silently wrong is
// the labelled-wrong count's Clopper-Pearson upper bound plus the scored-correct share times the sample's upper
// mislabel bound; the lower bound on correct takes the same mislabel share off. Each part is a one-sided 95% bound as the
// pin writes it, so their sum covers jointly at no less than 90% (Bonferroni), not 95% — declared, and parked with the
// 300-sample's arithmetic for Dan.
func (c parserCounts) bounds() (wrongUpper, correctLower float64) {
	if c.n == 0 {
		return 1, 0
	}
	mis := 0.0
	if c.sampled > 0 {
		mis = clopperPearsonUpper(c.mislabels, c.sampled, parserConfidence)
	} else if c.correct > 0 {
		mis = 1
	}
	share := float64(c.correct) * mis / float64(c.n)
	return math.Min(1, clopperPearsonUpper(c.labelledWrong, c.n, parserConfidence)+share),
		math.Max(0, clopperPearsonLower(c.correct+c.labelledCorrect, c.n, parserConfidence)-share)
}

// parserVerdict is D10's go/no-go over the paired formulas.
func parserVerdict(pt parserTotals, labels map[string]parserLabel, sample map[string]bool) (verdict, why string, lines []string) {
	c := countParser(pt.formulas, labels, sample)
	wu, cl := c.bounds()
	lines = append(lines, fmt.Sprintf("paired=%d correct=%d silently-wrong=%d refused=%d unreferenced=%d labelled-wrong=%d labelled-correct=%d sample=%d mislabels=%d unlabelled=%d wrong-upper=%.4f correct-lower=%.4f",
		c.n, c.correct, c.wrong, c.refused, c.unreferenced, c.labelledWrong, c.labelledCorrect, c.sampled, c.mislabels, c.unlabelled, wu, cl))
	// Leave one source out when a source holds more than a third (D10's denominator pin): the worse bound governs.
	per := map[string]int{}
	for _, f := range pt.formulas {
		per[f.Source]++
	}
	srcs := make([]string, 0, len(per))
	big := false
	for s, n := range per {
		srcs = append(srcs, s)
		big = big || 3*n > c.n
	}
	sort.Strings(srcs)
	if big {
		for _, s := range srcs {
			var rest []parsedFormula
			for _, f := range pt.formulas {
				if f.Source != s {
					rest = append(rest, f)
				}
			}
			w, cr := countParser(rest, labels, sample).bounds()
			lines = append(lines, fmt.Sprintf("leave-out %s (%d formulas): wrong-upper=%.4f correct-lower=%.4f", s, per[s], w, cr))
			wu, cl = math.Max(wu, w), math.Min(cl, cr)
		}
	}
	excluded := ratio(pt.excludedLines, pt.alignedLines+pt.excludedLines)
	switch {
	case !pt.scored:
		return "insufficient", "no source was parser-scored", lines
	case len(pt.refFailed) > 0: // a source dropped whole is a selection the list did not make
		return "insufficient", fmt.Sprintf("%d source(s) have no reference (%d formulas): fix the reference or take the source off the list", len(pt.refFailed), pt.refFailedForms), lines
	case c.n < parserMinAligned:
		return "insufficient", fmt.Sprintf("%d aligned formulas, fewer than %d", c.n, parserMinAligned), lines
	case excluded > parserMaxExcluded:
		return "insufficient", fmt.Sprintf("%.3f of the lines excluded for unequal counts, over %.2f", excluded, parserMaxExcluded), lines
	case labels == nil:
		return "insufficient", "no label file", lines
	case c.unlabelled > 0:
		return "insufficient", fmt.Sprintf("%d formulas await a label", c.unlabelled), lines
	case wu > parserMaxWrong:
		return "no-go", fmt.Sprintf("silently wrong up to %.4f, over %.2f", wu, parserMaxWrong), lines
	case cl < parserMinCorrect:
		return "no-go", fmt.Sprintf("correct down to %.4f, under %.2f", cl, parserMinCorrect), lines
	}
	return "go", fmt.Sprintf("silently wrong ≤ %.4f, correct ≥ %.4f over %d aligned formulas", wu, cl, c.n), lines
}

// parserReport prints the score's counts (per construct, per cause, the times, the exclusions) and writes the
// label requests; it returns D10's verdict.
func parserReport(t *testing.T, pt parserTotals, dir string, built map[string]string, tools string) (string, string) {
	if !pt.scored {
		fmt.Printf("MATHCORPUS parser not scored (no region came from the export read)\n")
		return "insufficient", "no source was parser-scored"
	}
	fmt.Printf("MATHCORPUS parser tools %s; texmath is the one this pandoc links (pandoc names no version for it)\n", tools)
	fmt.Printf("MATHCORPUS parser lines aligned=%d excluded=%d (%.3f) excluded-formulas=%d undetected=%d unplaced-regions=%d; sources with no reference=%d (%d formulas)\n",
		pt.alignedLines, pt.excludedLines, ratio(pt.excludedLines, pt.alignedLines+pt.excludedLines), pt.excludedForms, pt.undetected,
		pt.unplaced, len(pt.refFailed), pt.refFailedForms)
	for _, why := range pt.refFailed {
		fmt.Printf("MATHCORPUS parser no reference: %s\n", why)
	}
	type tally struct{ n, correct, wrong, refused, unref int }
	per := map[string]*tally{}
	causes := map[string]int{}
	for _, c := range parserConstructs {
		per[c] = &tally{}
	}
	for _, f := range pt.formulas {
		for _, c := range f.Constructs {
			tl := per[c]
			tl.n++
			switch f.Outcome {
			case outcomeCorrect:
				tl.correct++
			case outcomeWrong:
				tl.wrong++
			case outcomeRefused:
				tl.refused++
			default:
				tl.unref++
			}
		}
		if f.Outcome == outcomeRefused {
			causes[f.Cause]++
		}
	}
	var cs, unexercised []string
	for _, c := range parserConstructs {
		tl := per[c]
		cs = append(cs, fmt.Sprintf("%s=%d(correct %d, wrong %d, refused %d, unreferenced %d)", c, tl.n, tl.correct, tl.wrong, tl.refused, tl.unref))
		if tl.n == 0 {
			unexercised = append(unexercised, c)
		}
	}
	fmt.Printf("MATHCORPUS parser constructs %s\n", strings.Join(cs, " "))
	if len(unexercised) > 0 {
		fmt.Printf("MATHCORPUS parser constructs not exercised: %s\n", strings.Join(unexercised, ", "))
	}
	var cl []string
	for k, v := range causes {
		cl = append(cl, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(cl)
	fmt.Printf("MATHCORPUS parser causes %s\n", strings.Join(cl, " "))
	times := append([]int64(nil), pt.times...)
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	if len(times) > 0 {
		p99 := times[min(len(times)-1, int(math.Ceil(0.99*float64(len(times))))-1)]
		fmt.Printf("MATHCORPUS parser time regions=%d max=%s p99=%s largest-region=%d glyphs (mathgeom.MaxGlyphs %d)\n", len(times),
			time.Duration(times[len(times)-1])*time.Microsecond, time.Duration(p99)*time.Microsecond, pt.maxGlyphs, mathgeom.MaxGlyphs)
	}

	canon, err := os.ReadFile(filepath.Join("..", "mathml", "canonical.go"))
	if err != nil {
		t.Fatal(err)
	}
	sample := parserSample(pt.formulas, canon)
	// The requests: every silently-wrong and unreferenced tree, and the sample, in one shuffled list with no outcome.
	var reqs []parserLabelRequest
	for _, f := range pt.formulas {
		if f.Outcome == outcomeWrong || f.Outcome == outcomeUnreferenced && f.Tree != "" || sample[f.Key] {
			reqs = append(reqs, parserLabelRequest{Key: f.Key, Source: f.Source, Index: f.Index, TeX: f.TeX, Tree: f.Tree,
				Display: f.Display, PDF: built[f.Source], Page: f.Page, Rect: f.Rect})
		}
	}
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].Key < reqs[j].Key }) // the key's digest orders them: no outcome shows
	var buf strings.Builder
	for _, r := range reqs {
		b, _ := json.Marshal(r)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	reqFile := filepath.Join(dir, parserRequestsName)
	if err := writeThenRename(reqFile, []byte(buf.String())); err != nil {
		t.Errorf("the label requests could not be written: %v", err)
	}
	labelFile := os.Getenv("NIB_MATHCORPUS_LABELS")
	if labelFile == "" {
		labelFile = filepath.Join(dir, parserLabelsFileName)
	}
	labels, digest, err := readParserLabels(labelFile)
	switch {
	case os.IsNotExist(err):
		labels, digest = nil, "none"
	case err != nil:
		t.Errorf("the labels: %v", err)
		labels, digest = nil, "unreadable"
	}
	fmt.Printf("MATHCORPUS parser labels %s digest=%s · requests %s (%d)\n", labelFile, digest, reqFile, len(reqs))
	verdict, why, lines := parserVerdict(pt, labels, sample)
	for _, l := range lines {
		fmt.Printf("MATHCORPUS parser %s\n", l)
	}
	return verdict, why
}

// ---- Clopper-Pearson, one-sided ----

// clopperPearsonUpper is the one-sided upper bound on a proportion with k of n observed, at confidence c: the p for
// which seeing k or fewer has probability 1-c.
func clopperPearsonUpper(k, n int, c float64) float64 {
	if k >= n {
		return 1
	}
	return betaQuantile(c, float64(k+1), float64(n-k))
}

// clopperPearsonLower is the one-sided lower bound.
func clopperPearsonLower(k, n int, c float64) float64 {
	if k <= 0 {
		return 0
	}
	return betaQuantile(1-c, float64(k), float64(n-k+1))
}

// betaQuantile inverts the regularised incomplete beta function by bisection (it is monotone in x).
func betaQuantile(p, a, b float64) float64 {
	lo, hi := 0.0, 1.0
	for range 200 {
		mid := (lo + hi) / 2
		if regIncBeta(mid, a, b) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// regIncBeta is I_x(a, b) by its continued fraction (Numerical Recipes' betacf), using the symmetry for convergence.
func regIncBeta(x, a, b float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	la, _ := math.Lgamma(a + b)
	lb, _ := math.Lgamma(a)
	lc, _ := math.Lgamma(b)
	front := math.Exp(la - lb - lc + a*math.Log(x) + b*math.Log(1-x))
	if x < (a+1)/(a+b+2) {
		return front * betaCF(x, a, b) / a
	}
	return 1 - front*betaCF(1-x, b, a)/b
}

func betaCF(x, a, b float64) float64 {
	const tiny = 1e-300
	qab, qap, qam := a+b, a+1, a-1
	c, d := 1.0, 1-qab*x/qap
	if math.Abs(d) < tiny {
		d = tiny
	}
	d = 1 / d
	h := d
	for m := 1; m <= 10000; m++ {
		fm := float64(m)
		aa := fm * (b - fm) * x / ((qam + 2*fm) * (a + 2*fm))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		h *= d * c
		aa = -(a + fm) * (qab + fm) * x / ((a + 2*fm) * (qap + 2*fm))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < 1e-15 {
			break
		}
	}
	return h
}
