package pdfops

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Open tables (ADR-268): a table ruled across and not down, read for the export and never proposed. Each refusal below
// is the accepted table with one thing changed, so a reader that refused everything would fail the first test.

// openRow draws a row's words at the fixture's three columns; "" leaves a cell empty.
func openRowAt(y float64, words ...string) string {
	var b strings.Builder
	for i, w := range words {
		if w != "" {
			b.WriteString(drawText([]float64{106, 220, 330}[i], y, w))
		}
	}
	return b.String()
}

// openBook is a table set as a book sets one: a rule over the header, one under it, one at the foot.
func openBook() string {
	return hRule(100, 400, 700) + openRowAt(686, "Name", "Mass", "Charge") + hRule(100, 400, 680) +
		openRowAt(664, "Electron", "0.511", "-1") + openRowAt(648, "Muon", "105.7", "-1") +
		openRowAt(632, "Photon", "0", "") + hRule(100, 400, 626)
}

func openTables(t *testing.T, pdf []byte) (out [][][]string) {
	t.Helper()
	l, _ := exportLayoutOf(t, pdf)
	for _, tb := range l.tables {
		var rows [][]string
		for _, r := range tb.cells {
			var row []string
			for _, c := range r {
				var ls []string
				for _, ln := range c {
					ls = append(ls, ln.text)
				}
				row = append(row, strings.Join(ls, "|"))
			}
			rows = append(rows, row)
		}
		out = append(out, rows)
	}
	return out
}

func pageWords(t *testing.T, pdf []byte) string {
	t.Helper()
	l, _ := exportLayoutOf(t, pdf)
	n := map[rune]int{}
	add := func(ls []textLine) {
		for _, x := range ls {
			for _, r := range x.text {
				if r != ' ' {
					n[r]++
				}
			}
		}
	}
	for _, p := range l.paragraphs {
		add(p.lines)
	}
	for _, tb := range l.tables {
		for _, r := range tb.cells {
			for _, c := range r {
				add(c)
			}
		}
	}
	return fmt.Sprint(n)
}

var openWant = [][]string{{"Name", "Mass", "Charge"}, {"Electron", "0.511", "-1"}, {"Muon", "105.7", "-1"}, {"Photon", "0", ""}}

func TestATableRuledAcrossAndNotDownIsReadForTheExport(t *testing.T) {
	// One run for a whole row, its columns only in the adjustments between the strings: as TeX shows one.
	tj := "BT /F1 12 Tf 106 664 Td [(Electron) -5500 (0.511) -6770 (-1)] TJ ET\n"
	oneRun := strings.Replace(openBook(), openRowAt(664, "Electron", "0.511", "-1"), tj, 1)
	banded := hRule(100, 400, 700) + openRowAt(686, "Name", "Effect") + hRule(100, 400, 680) +
		openRowAt(664, "Sleep", "the hours that are") + openRowAt(648, "", "kept") + hRule(100, 400, 640) +
		openRowAt(624, "Rest", "a day") + hRule(100, 400, 616)
	grouped := hRule(100, 400, 700) + openRowAt(686, "Name", "Mass") + hRule(100, 400, 680) +
		openRowAt(664, "One", "10.5") + openRowAt(648, "Two", "20.5") + hRule(100, 400, 640) +
		openRowAt(624, "All", "31.0") + hRule(100, 400, 616)
	script := strings.Replace(openBook(), drawText(220, 648, "105.7"), drawText(220, 648, "105.7")+"BT /F1 7 Tf 250.5 653 Td (2) Tj ET\n", 1)
	for name, c := range map[string]struct {
		content string
		want    [][]string
	}{
		"three rules":                    {openBook(), openWant},
		"a row shown as one run":         {oneRun, openWant},
		"a double rule at the foot":      {openBook() + hRule(100, 400, 623), openWant},
		"a double rule under the header": {openBook() + hRule(100, 400, 677.5), openWant},
		"lines that each reach three columns": {hRule(100, 400, 700) + openRowAt(686, "Name", "Mass", "Charge") + hRule(100, 400, 680) +
			openRowAt(664, "red one", "red one", "red one") + openRowAt(648, "red two", "red two", "red two") + hRule(100, 400, 640) +
			openRowAt(624, "red six", "red six", "red six") + hRule(100, 400, 616),
			[][]string{openWant[0], {"red one", "red one", "red one"}, {"red two", "red two", "red two"}, {"red six", "red six", "red six"}}},
		"a cell that wraps between rules": {banded,
			[][]string{{"Name", "Effect"}, {"Sleep", "the hours that are|kept"}, {"Rest", "a day"}}},
		"a double rule over cells that wrap": {banded + hRule(100, 400, 677.5),
			[][]string{{"Name", "Effect"}, {"Sleep", "the hours that are|kept"}, {"Rest", "a day"}}},
		"rows in groups between rules":       {grouped, [][]string{{"Name", "Mass"}, {"One", "10.5"}, {"Two", "20.5"}, {"All", "31.0"}}},
		"an empty stretch over the top rule": {openBook() + hRule(100, 400, 720), openWant},
		"a superscript in a cell": {script,
			[][]string{openWant[0], openWant[1], {"Muon", "105.72", "-1"}, openWant[3]}},
	} {
		t.Run(name, func(t *testing.T) {
			pdf := ruledFixture(drawText(100, 740, "Before the table.") + c.content + drawText(100, 580, "After the table."))
			got := openTables(t, pdf)
			if len(got) != 1 || !reflect.DeepEqual(got[0], c.want) {
				t.Fatalf("read %q, want one table %q", got, c.want)
			}
			l, _ := exportLayoutOf(t, pdf)
			if len(l.paragraphs) != 2 || l.tables[0].before != 1 {
				t.Errorf("%d paragraphs, the table before the one at %d: want it between the two", len(l.paragraphs), l.tables[0].before)
			}
			if rows, pr := proposed(t, pdf); len(pr.Elements) == 0 || strings.Contains(strings.Join(rows, " "), "Table") {
				t.Errorf("the tagging proposal sees it: %q", rows)
			}
		})
	}
}

func TestWhatIsNotAnOpenTableStaysParagraphs(t *testing.T) {
	book := openBook()
	swap := func(old, new string) string {
		if !strings.Contains(book, old) {
			t.Fatalf("the accepted table has no %q", old)
		}
		return strings.Replace(book, old, new, 1)
	}
	for name, content := range map[string]string{
		"no rule under the header":    swap(hRule(100, 400, 680), ""),
		"rules of different widths":   swap(hRule(100, 400, 626), hRule(100, 300, 626)),
		"a header over two columns":   swap(openRowAt(686, "Name", "Mass", "Charge"), drawText(106, 686, "Name")+drawText(220, 686, "Mass and the charge of it")),
		"text past the side":          swap(drawText(330, 648, "-1"), drawText(330, 648, "minus one, as the others")),
		"a row of one cell":           swap(openRowAt(648, "Muon", "105.7", "-1"), openRowAt(648, "Muon")),
		"two rows and no more":        swap(openRowAt(648, "Muon", "105.7", "-1")+openRowAt(632, "Photon", "0", ""), ""),
		"a header of one cell":        swap(openRowAt(686, "Name", "Mass", "Charge"), openRowAt(686, "", "Mass")),
		"a header of four cells":      swap(openRowAt(686, "Name", "Mass", "Charge"), openRowAt(686, "Name", "Mass", "Charge")+drawText(276, 686, "MeV")),
		"two rows closer than a line": swap(openRowAt(648, "Muon", "105.7", "-1"), openRowAt(648, "Muon", "105.7")+openRowAt(655, "Tau", "", "-1")),
		"one wrapped row under a header": hRule(100, 400, 700) + openRowAt(686, "Name", "Effect") + hRule(100, 400, 680) +
			openRowAt(664, "Sleep", "the hours that are") + openRowAt(648, "", "kept") + hRule(100, 400, 640),
		"a stretch of one cell": hRule(100, 400, 700) + openRowAt(686, "Name", "Mass") + hRule(100, 400, 680) +
			openRowAt(664, "Electron", "0.511") + hRule(100, 400, 656) + openRowAt(640, "The heavier") + hRule(100, 400, 632) +
			openRowAt(616, "Muon", "105.7") + hRule(100, 400, 608),
		"rows at different heights": swap(drawText(220, 648, "105.7"), drawText(220, 656, "105.7")),
		"columns of prose": hRule(100, 560, 700) + drawText(106, 686, "Left") + drawText(340, 686, "Right") + hRule(100, 560, 680) +
			"/F1 8 Tf\n" + strings.ReplaceAll(drawText(106, 664, "it is as if all of us are on to it now and so")+
			drawText(340, 664, "he is at it as if it is no use to us or so")+drawText(106, 648, "we go up to it as he is in it or is at it too")+
			drawText(340, 648, "so it is up to us to do it as he is to do it"), "/F1 12 Tf", "/F1 8 Tf") + hRule(100, 560, 640),
		"a curve drawn in it":            book + "300 640 m 320 670 340 670 360 640 c S\n",
		"a curve with a box in its path": book + "385 640 8 20 re 300 640 m 320 670 340 670 360 640 c f\n",
		"a line drawn across it":         book + "210 630 m 390 675 l S\n",
		"an upright that stops short":    book + vRule(210, 626, 655),
		"a header over the top rule":     book + openRowAt(706, "Name", "MeV", "e"),
		"one that goes on below":         book + openRowAt(610, "Tau", "1777", "-1") + openRowAt(600, "", "", "x") + hRule(100, 400, 590),
		"rows told apart by no rule": hRule(100, 400, 700) + openRowAt(686, "Name", "Mass", "Charge") + hRule(100, 400, 680) +
			openRowAt(664, "", "0.511", "-1") + openRowAt(656, "Electron") + openRowAt(648, "", "105.7", "-1") + hRule(100, 400, 640) +
			openRowAt(624, "Muon", "1", "2") + hRule(100, 400, 616),
	} {
		t.Run(name, func(t *testing.T) {
			pdf := ruledFixture(content)
			if got := openTables(t, pdf); len(got) != 0 {
				t.Errorf("read as a table: %q", got)
			}
		})
	}
	// The words are the page's either way.
	bare := book
	for _, y := range []float64{700, 680, 626} {
		bare = strings.Replace(bare, hRule(100, 400, y), "", 1)
	}
	if a, b := pageWords(t, ruledFixture(book)), pageWords(t, ruledFixture(bare)); a != b {
		t.Errorf("the table holds %s, its page without rules %s", a, b)
	}
}

// A grid ruled both ways is `ruledGrids`' and is read once.
func TestARuledGridIsNotReadAgainAsAnOpenTable(t *testing.T) {
	got := openTables(t, ruledFixture(ruledLines()+cellTexts(sixWords...)))
	if want := [][][]string{{{"Name", "Qty"}, {"Apple", "3"}, {"Pear", "5"}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// A formula read across two columns cannot be cut at them, and the table that holds it is refused: its figures would
// stand in one cell.
func TestAFormulaAcrossTwoColumnsRefusesTheTable(t *testing.T) {
	r := textRun{math: 1, size: 10, mathGap: 4.9}
	if _, ok := openPieces(r); !ok {
		t.Error("a formula with no column's gap in it was refused")
	}
	r.mathGap = 5
	if _, ok := openPieces(r); ok {
		t.Error("a formula with a column's gap in it was taken")
	}
	// The same down the page: one over the baselines of two rows.
	line := func(x, y float64, s string) textRun {
		return textRun{x: x, y: y, width: 20, size: 10, text: s, decoded: true}
	}
	f := line(60, 90, "3±1")
	f.math, f.mathBox = 1, [4]float64{60, 88, 80, 98}
	runs := []textRun{line(10, 90, "One"), line(10, 76, "Two"), f}
	top, foot := rule{at: 105, from: 0, to: 100}, rule{at: 70, from: 0, to: 100}
	if b := openBandOf(runs, top, foot); b.bad || len(b.rows) != 2 {
		t.Errorf("a formula on one row: %+v", b)
	}
	runs[2].mathBox[1] = 74
	if b := openBandOf(runs, top, foot); !b.bad {
		t.Errorf("a formula over two rows was taken: %+v", b)
	}
	p := &mathPage{atoms: []mathAtom{{x0: 0, x1: 5, text: "a"}, {x0: 20, x1: 25, text: "b"}, {x0: 4, x1: 8, text: "2"}}}
	if g := p.widestGap([]int{0, 1, 2}, nil); g != 12 {
		t.Errorf("the widest gap is %g, want 12", g)
	}
	if g := p.widestGap([]int{0, 1, 2}, []mathRule{{x0: 0, x1: 25}}); g != 0 {
		t.Errorf("the widest gap under a bar is %g, want 0", g)
	}
}
