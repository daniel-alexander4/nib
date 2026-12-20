package read

import (
	"testing"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
)

// TestATableAnchoredInAParagraphIsReadAsATable — ADR-245. FrameMaker anchors a table in a Span of a P; the tree read
// wrote the P whole, the table's cells run into its text. The table is lifted out as its own block and the words on
// either side stay paragraphs. Paired: a P with no table is one paragraph as before.
func TestATableAnchoredInAParagraphIsReadAsATable(t *testing.T) {
	//                 0         1
	//                 0123456789012345678
	text := "Before a b after"
	tree := pdfops.StructureTree{Tagged: true, Elements: []pdfops.StructureElement{
		{Parent: -1, Kind: "_TableAnchor", Standard: "P", Page: 1, Text: text, Kids: []int{1}},
		{Parent: 0, Kind: "Span", Standard: "Span", Page: 1, Text: "a b", Kids: []int{2}},
		{Parent: 1, Kind: "Table", Standard: "Table", Page: 1, Text: "a b", Kids: []int{3}},
		{Parent: 2, Kind: "TR", Standard: "TR", Page: 1, Text: "a b", Kids: []int{4, 5}},
		{Parent: 3, Kind: "TD", Standard: "TD", Page: 1, Text: "a"},
		{Parent: 3, Kind: "TD", Standard: "TD", Page: 1, Text: "b"},
		{Parent: -1, Kind: "P", Standard: "P", Page: 1, Text: "plain words"},
	}}
	at := []int{0, 7, 0, 0, 0, 2, 0}
	got, _, _ := treeBlocksWithFormulas(tree, at)
	var kinds []string
	for _, b := range got[1] {
		kinds = append(kinds, string(b.Kind)+":"+plain(b.Spans))
	}
	want := []string{"paragraph:Before", "table:", "paragraph:after", "paragraph:plain words"}
	if len(kinds) != len(want) {
		t.Fatalf("blocks %q, want %q", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("block %d is %q, want %q (all %q)", i, kinds[i], want[i], kinds)
		}
	}
	if tb := got[1][1]; tb.Kind == docmodel.Table && (len(tb.Rows) != 1 || len(tb.Rows[0]) != 2) {
		t.Errorf("the table has %d rows, want one of two cells", len(tb.Rows))
	}
}
