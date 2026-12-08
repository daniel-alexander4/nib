package pdfops

import (
	"os"
	"sort"
	"strings"
	"testing"
)

// TestTheTreesTextIsJoinedAsThePageReadingJoinsIt (T06b): the structure view joins runs, and an element's MCIDs and
// kids, through the page reading's own doors (`onBaselineOf`, `spaceBefore`) — a space at a gap that parts two words
// and at a change of line, none at a narrower gap, never a second where one side has one, and none before a raised
// figure set against its word or after a mark that opens its line; another page is another line.
func TestTheTreesTextIsJoinedAsThePageReadingJoinsIt(t *testing.T) {
	run := func(text string, x, y, size float64) textRun {
		return textRun{text: text, x: x, y: y, size: size, width: 0.5 * size * float64(len([]rune(text)))}
	}
	joined := func(rs ...textRun) string {
		var tt treeText
		for _, r := range rs {
			tt.add(r, 1)
		}
		return string(tt.text)
	}
	a := run("base", 72, 700, 10) // ends at x 92
	for _, c := range []struct {
		name string
		next textRun
		want string
	}{
		{"a gap that parts two words", run("diameter", 92+2, 700, 10), "base diameter"},
		{"a gap narrower than a word's", run("diameter", 92+1, 700, 10), "basediameter"},
		{"no gap", run("diameter", 92, 700, 10), "basediameter"},
		{"a change of line", run("diameter", 72, 688, 10), "base diameter"},
		{"a change of line to the left of nothing", run("diameter", 92, 688, 10), "base diameter"},
		{"a space the next run begins with", run(" diameter", 92+2, 700, 10), "base diameter"},
		{"a space the next line begins with", run(" diameter", 72, 688, 10), "base diameter"},
		{"a raised figure at its word", run("2", 92, 704, 6), "base2"},
	} {
		if got := joined(a, c.next); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// A run that ends with a space is not given a second, on its line or across one.
	if got := joined(run("base ", 72, 700, 10), run("diameter", 97+2, 700, 10)); got != "base diameter" {
		t.Errorf("a space the run ends with: %q", got)
	}
	if got := joined(run("base ", 72, 700, 10), run("diameter", 72, 688, 10)); got != "base diameter" {
		t.Errorf("a space the line ends with: %q", got)
	}
	// The line so far reaches the right edge of every run on it, not of its first.
	if got := joined(run("ba", 72, 700, 10), run("se", 82, 700, 10), run("x", 92, 700, 10)); got != "basex" {
		t.Errorf("a word in three runs: %q", got)
	}
	// A mark that opens its line joins the text it opens, and the line then takes that text's baseline.
	if got := joined(run("*", 72, 704, 6), run("Fo", 75, 700, 10), run("ot", 85, 700, 10)); got != "*Foot" {
		t.Errorf("a mark that opens its line: %q", got)
	}
	// Text on another page is never on the same line, wherever it sits there.
	var pages treeText
	pages.add(run("base", 72, 700, 10), 1)
	pages.add(run("diameter", 92, 700, 10), 2)
	if got := string(pages.text); got != "base diameter" {
		t.Errorf("a run on the next page at the same place: %q", got)
	}
	// A run's own text is never cut: the join is only between runs.
	if got := joined(run("base diameter", 72, 700, 10)); got != "base diameter" {
		t.Errorf("one run: %q", got)
	}
	// Kids join by the same rule at their edges, and the parent's line goes on from the kid's last line.
	var label, heading, parent treeText
	label.add(run("1", 72, 700, 10), 1)
	heading.add(run("Rates", 72+5+3, 700, 10), 1)
	heading.add(run("of change", 72, 688, 10), 1)
	parent.join(&label)
	parent.join(&heading)
	parent.add(run("s", 72+45, 688, 10), 1) // "of change" ends at 117: no gap from the kid's LAST line
	if got := string(parent.text); got != "1 Rates of changes" {
		t.Errorf("an element of kids: %q, want %q", got, "1 Rates of changes")
	}
}

// TestTheTaggedFixturesTreeReadsThePagesWords (T06b): on `tagged.pdf` the tree's text parts the words pdfTeX drew with
// no space glyph between them — at a line end and after a section's number — where the page reading parts them.
func TestTheTaggedFixturesTreeReadsThePagesWords(t *testing.T) {
	pdf, err := os.ReadFile("testdata/tex/tagged.pdf")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ReadStructure(pdf)
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, e := range tree.Elements {
		if e.Parent == -1 {
			all += " " + e.Text
		}
	}
	words := map[string]bool{}
	for _, w := range strings.Fields(all) {
		words[w] = true
	}
	for _, joined := range []string{"1Rates", "basediameter", "wasto", "whenthe", "joiningcan", "andthe"} {
		if words[joined] {
			t.Errorf("the tree still reads %q", joined)
		}
	}
	for _, w := range []string{"Rates", "base", "diameter", "when"} {
		if !words[w] {
			t.Errorf("the tree does not read %q", w)
		}
	}
}

// TestTheTreeAndThePageReadingPartTheSameWords (R7, R3, R2): the same runs, read by the page reading (`joinRuns`, left
// to right) and by the structure view (`treeText`, in content order), part the same words — where the content order is
// not the page's: a line drawn right column first, right-to-left words drawn one by one, a word drawn glyph by glyph
// leftward, a `ReversedChars` run beside its neighbour, kids a `/K` lists against their places. The two hold words in
// different ORDERS there, and a leftward word's letters in different orders, so a word is compared as its letters. A
// turned or vertical run is the declared exception: the tree joins it with nothing, so a word in two show operators
// stays one word (R2), while the page reading measures it along a baseline it does not advance on.
func TestTheTreeAndThePageReadingPartTheSameWords(t *testing.T) {
	run := func(text string, x, y, size float64) textRun {
		return textRun{text: text, x: x, y: y, size: size, width: 0.5 * size * float64(len([]rune(text)))}
	}
	letters := func(words []string) string {
		var out []string
		for _, w := range words {
			rs := []rune(w)
			sort.Slice(rs, func(i, j int) bool { return rs[i] < rs[j] })
			out = append(out, string(rs))
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	page := func(rs []textRun) string {
		_, _, lines := linesBeforeGutters(rs)
		var words []string
		for _, l := range lines {
			words = append(words, strings.Fields(l.text)...)
		}
		return letters(words)
	}
	tree := func(rs []textRun) string {
		var tt treeText
		for _, r := range rs {
			tt.add(r, 1)
		}
		return letters(strings.Fields(string(tt.text)))
	}
	rev := run("ab", 140, 700, 10)
	rev.reversed = true
	for _, c := range []struct {
		name  string
		runs  []textRun
		words int
	}{
		{"a line drawn right word first", []textRun{run("diameter", 94, 700, 10), run("base", 72, 700, 10)}, 2},
		{"right-to-left words drawn one by one", []textRun{run("שלום", 200, 700, 10), run("עולם", 176, 700, 10), run("טוב", 157, 700, 10)}, 3},
		{"a word drawn glyph by glyph leftward", []textRun{run("ם", 120, 700, 10), run("ו", 115, 700, 10), run("ל", 110, 700, 10)}, 1},
		{"a leftward word, then a rightward gap", []textRun{run("cd", 100, 700, 10), run("ab", 90, 700, 10), run("ef", 112, 700, 10)}, 2},
		{"a ReversedChars run beside its neighbour", []textRun{run("xy", 120, 700, 10), rev}, 2},
		{"in order, for the control", []textRun{run("base", 72, 700, 10), run("diameter", 94, 700, 10)}, 2},
	} {
		p, tr := page(c.runs), tree(c.runs)
		if p != tr || len(strings.Fields(p)) != c.words {
			t.Errorf("%s: the page reads %q, the tree %q; want the same %d words", c.name, p, tr, c.words)
		}
	}
	// A run that begins past the line's start is measured from its end, whatever its width: a mirrored run, set
	// backwards, ends left of where it begins, and the page reading (which meets runs left to right) parts nothing there.
	if spaceBefore(&textLine{x0: 100, x1: 110, size: 10, text: "ab"}, textRun{text: "c", x: 105, width: -20, size: 10}) {
		t.Error("a mirrored run inside its line was given a space")
	}
	// Kids listed against their places join by the same gap.
	var right, left, parent treeText
	right.add(run("diameter", 94, 700, 10), 1)
	left.add(run("base", 72, 700, 10), 1)
	parent.join(&right)
	parent.join(&left)
	if got := string(parent.text); got != "diameter base" {
		t.Errorf("kids listed right first: %q", got)
	}
	// A turned or vertical run joins with nothing, on either side.
	turned := func(text string, x, y float64) textRun {
		r := run(text, x, y, 10)
		r.rotated = true
		return r
	}
	upright := func(text string, x, y float64, vertical bool) textRun {
		r := run(text, x, y, 10)
		r.vertical = vertical
		return r
	}
	for _, c := range []struct {
		name string
		runs []textRun
		want string
	}{
		{"a turned word in two show operators", []textRun{turned("hel", 100, 100), turned("lo", 100, 115)}, "hello"},
		{"a turned run after upright text", []textRun{run("base", 72, 700, 10), turned("lo", 200, 300)}, "baselo"},
		{"upright text after a turned run", []textRun{turned("hel", 100, 100), run("lo", 300, 700, 10)}, "hello"},
		{"a vertical word in two show operators", []textRun{upright("縦", 100, 700, true), upright("書", 100, 690, true)}, "縦書"},
		{"a vertical run after upright text", []textRun{run("x", 72, 700, 10), upright("縦", 200, 700, true)}, "x縦"},
		{"upright text after a vertical run", []textRun{upright("縦", 100, 700, true), run("x", 300, 700, 10)}, "縦x"},
		// A join remembers whether the text so far ends turned: upright text after a turned run after upright text joins
		// with nothing, and a word after upright text that followed a turned run is spaced as upright text is.
		{"upright text after a turned run after upright text", []textRun{run("base", 72, 700, 10), turned("lo", 200, 300), run("x", 300, 700, 10)}, "baselox"},
		{"a word after upright text that followed a turned run", []textRun{turned("hel", 100, 100), run("lo", 300, 700, 10), run("x", 320, 700, 10)}, "hello x"},
	} {
		var tt treeText
		for _, r := range c.runs {
			tt.add(r, 1)
		}
		if got := string(tt.text); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestTheStructureViewSaysWhereEachKidsTextStands (R1): `ReadStructureJoined` answers, for each element, where its text
// begins in its parent's — on `tagged.pdf`, every element's text stands in its parent's at that place, and every
// Formula element with glyphs has one.
func TestTheStructureViewSaysWhereEachKidsTextStands(t *testing.T) {
	pdf, err := os.ReadFile("testdata/tex/tagged.pdf")
	if err != nil {
		t.Fatal(err)
	}
	tree, at, err := ReadStructureJoined(pdf)
	if err != nil || len(at) != len(tree.Elements) {
		t.Fatalf("%d places for %d elements, %v", len(at), len(tree.Elements), err)
	}
	formulas := 0
	for i, e := range tree.Elements {
		if e.Parent < 0 || e.Text == "" {
			if at[i] != -1 {
				t.Errorf("element %d (%s) has no parent or no text and stands at %d", i, e.Kind, at[i])
			}
			continue
		}
		p := tree.Elements[e.Parent].Text
		if at[i] < 0 || at[i]+len(e.Text) > len(p) || p[at[i]:at[i]+len(e.Text)] != e.Text {
			t.Errorf("element %d (%s) %q is not at %d in its parent's %q", i, e.Kind, e.Text, at[i], p)
		}
		if e.Standard == "Formula" {
			formulas++
		}
	}
	if formulas != 8 {
		t.Errorf("%d Formula elements placed, want the fixture's 8", formulas)
	}
}
