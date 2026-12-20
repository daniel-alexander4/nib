package read

import (
	"testing"

	"nib/internal/docmodel"
)

func para(text string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: text}}}
}

// TestAParagraphAcrossAPageBreakKeepsBothPagesOnTheTree — /pending 1021, ADR-245. The tree files an element under the
// page it begins on and the proposal parts it at the break, so neither page agreed alone and both fell back to the
// layout. A run of pages whose words agree as a union reads from the tree; a run that does not, or that needs more
// than treeWindowPages pages, does not.
func TestAParagraphAcrossAPageBreakKeepsBothPagesOnTheTree(t *testing.T) {
	tree := [][]docmodel.Block{{para("one two three four")}, nil, {para("five")}}
	prop := [][]docmodel.Block{{para("one two")}, {para("three four")}, {para("five")}}
	got := treePages(tree, prop)
	if !got[0] || !got[1] || !got[2] {
		t.Errorf("a paragraph across a break: pages from the tree %v, want all three", got)
	}
	// Paired: a word the tree does not hold keeps the run on the layout.
	missing := [][]docmodel.Block{{para("one two three")}, nil}
	if got := treePages(missing, prop[:2]); got[0] || got[1] {
		t.Errorf("a tree missing a word: pages from the tree %v, want none", got)
	}
	// A chain longer than the window is not taken: every page begins with the last one's tail.
	var tr, pr [][]docmodel.Block
	for i := 0; i <= treeWindowPages; i++ {
		tr = append(tr, []docmodel.Block{para("a" + string(rune('A'+i)) + " b" + string(rune('A'+i)))})
		pr = append(pr, []docmodel.Block{para("b" + string(rune('A'+i-1)) + " a" + string(rune('A'+i)))})
	}
	pr[0] = []docmodel.Block{para("aA")}
	if got := treePages(tr, pr); got[0] {
		t.Errorf("a chain of %d pages was taken as one run past the window of %d", len(tr), treeWindowPages)
	}
}
