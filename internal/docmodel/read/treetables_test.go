package read

import (
	"context"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/testpdf"
)

// TestATaggedTableReplacesTheParagraphsThatHoldItsWords (ADR-267): on a page read from the proposal, the tree's Table
// takes the place of the run of paragraphs holding exactly its words, the cells keep the page's styles, and nothing
// else moves. A run with a word the table lacks, a table whose words are not all met, and a run whose formula the cells
// would drop all leave the page as it is.
func TestATaggedTableReplacesTheParagraphsThatHoldItsWords(t *testing.T) {
	cell := func(s string) docmodel.Cell { return docmodel.Cell{Paragraphs: [][]docmodel.Span{{{Text: s}}}} }
	table := docmodel.Block{Kind: docmodel.Table, Rows: [][]docmodel.Cell{{cell("Year"), cell("Rate")}, {cell("2020"), cell("4%")}}}
	bold := docmodel.Block{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "Year", Bold: true}}}
	shape := func(bs []docmodel.Block) string {
		var out []string
		for _, b := range bs {
			if b.Kind == docmodel.Table {
				out = append(out, "TABLE")
				continue
			}
			out = append(out, plain(b.Spans))
		}
		return strings.Join(out, " | ")
	}
	got := withTreeTables([]docmodel.Block{para("Before the table."), bold, para("Rate 2020 4%"), para("After it.")},
		[]docmodel.Block{para("Before the table."), table, para("After it.")})
	if shape(got) != "Before the table. | TABLE | After it." {
		t.Fatalf("got %q, want the table between the paragraphs", shape(got))
	}
	if sp := got[1].Rows[0][0].Paragraphs[0]; len(sp) != 1 || sp[0].Text != "Year" || !sp[0].Bold {
		t.Errorf("a cell reads %+v, want the page's bold Year", sp)
	}
	for name, page := range map[string][]docmodel.Block{
		"a word the table lacks": {para("Year Rate and more"), para("2020 4%")},
		"its words not all met":  {para("Year Rate"), para("2020")},
		"a formula the cells drop": {para("Year Rate"), {Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "2020 4%"},
			{Text: "x", Math: &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly}}}}},
	} {
		if got := withTreeTables(page, []docmodel.Block{table}); shape(got) != shape(page) {
			t.Errorf("%s: %q, want the page as it was", name, shape(got))
		}
	}
	// Two tables with the same words each take their own run, in order.
	got = withTreeTables([]docmodel.Block{para("Year Rate 2020 4%"), para("Between."), para("Year Rate 2020 4%")},
		[]docmodel.Block{table, table})
	if shape(got) != "TABLE | Between. | TABLE" {
		t.Errorf("two tables: %q", shape(got))
	}
}

// TestATaggedTableOnAPageReadFromTheProposalIsWritten: the whole read, through a PDF whose page has words its tree lacks.
func TestATaggedTableOnAPageReadFromTheProposalIsWritten(t *testing.T) {
	for _, f := range testpdf.ExportModelSet() {
		if f.Name != "tagged-table-untagged-paragraph" {
			continue
		}
		d, err := Read(context.Background(), f.PDF, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !flagged(d, 1, docmodel.FlagTreeIncomplete) {
			t.Fatalf("stimulus: the page was not read from the proposal: %+v", d.Report)
		}
		var tables []docmodel.Block
		for _, b := range d.Blocks {
			if b.Kind == docmodel.Table {
				tables = append(tables, b)
			}
		}
		if len(tables) != 1 || len(tables[0].Rows) != 2 || len(tables[0].Rows[1]) != 2 || !strings.Contains(text(d), "Untagged extra words") {
			t.Fatalf("blocks %+v, want the tree's two-row table and the untagged paragraph", d.Blocks)
		}
		return
	}
	t.Fatal("no fixture")
}
