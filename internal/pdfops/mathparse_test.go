package pdfops

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestTheParseIsOffUntilAsked — PLAN-pdf-maths P03.S01 (grill pin): with ExportOptions.Formulas off, the export read
// carries no tree, no cause and no time, and reads exactly what the read with it on reads, less the parse; with it on, the
// same read carries a tree or a cause on every formula and differs in nothing else. The stimulus is a fixture whose
// formulas the parser reads (at least one tree), so "nothing else differs" is a statement about formulas parsed.
func TestTheParseIsOffUntilAsked(t *testing.T) {
	trees := 0
	for _, name := range []string{"builtin.pdf", "lmodern.pdf", "unicode.pdf", "mathabx.pdf"} {
		pdf, err := os.ReadFile(filepath.Join("testdata", "tex", name))
		if err != nil {
			t.Fatal(err)
		}
		off, err := ExportRead(context.Background(), pdf, nil)
		if err != nil {
			t.Fatal(err)
		}
		on, err := ExportReadWith(context.Background(), pdf, nil, ExportOptions{Formulas: true})
		if err != nil {
			t.Fatal(err)
		}
		formulas, causes := 0, map[string]int{}
		eachMath(off, func(m *ExportMath) {
			if m.Tree != nil || m.Parse != "" || m.ParseTime != 0 || m.ParseGlyphs != 0 {
				t.Errorf("%s: a read with the parse off carries %+v", name, *m)
			}
		})
		eachMath(on, func(m *ExportMath) {
			formulas++
			if (m.Tree == nil) == (m.Parse == "") {
				t.Errorf("%s: tree %v with cause %q", name, m.Tree, m.Parse)
			}
			if m.Tree != nil {
				trees++
			} else {
				causes[m.Parse]++
			}
			m.Tree, m.Parse, m.ParseTime, m.ParseGlyphs = nil, "", 0, 0
		})
		if formulas == 0 {
			t.Fatalf("%s: setup: no formula read", name)
		}
		if !reflect.DeepEqual(off, on) {
			t.Errorf("%s: the read with the parse on differs from the read without it in more than the parse", name)
		}
		t.Logf("%s: %d formulas, refused %v", name, formulas, causes)
	}
	if trees == 0 {
		t.Error("stimulus: no formula on any fixture was read to a tree")
	}
}

// eachMath calls f on every formula an export read carries, wherever its spans are: the page's paragraphs, its
// tables' cells, and its blocks (a second reading of the same lines, with ExportMath values of its own).
func eachMath(d ExportDoc, f func(*ExportMath)) {
	para := func(p *ExportParagraph) {
		for j := range p.Spans {
			if m := p.Spans[j].Math; m != nil {
				f(m)
			}
		}
	}
	for _, ep := range d.Pages {
		for i := range ep.Paragraphs {
			para(&ep.Paragraphs[i])
		}
		for _, tb := range ep.Tables {
			for _, row := range tb.Rows {
				for c := range row {
					for i := range row[c].Paragraphs {
						para(&row[c].Paragraphs[i])
					}
				}
			}
		}
		for i := range ep.Blocks {
			para(&ep.Blocks[i].Paragraph)
		}
	}
}
