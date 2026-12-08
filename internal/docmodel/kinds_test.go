package docmodel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestAllKindsIsTheConstBlock holds AllKinds to the Kind const block, read from the source (PLAN-pdf-maths D7's census
// pin): a kind added to the block and not to the list — which the writers' kind census reads — fails here.
func TestAllKindsIsTheConstBlock(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "docmodel.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			vs := sp.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "Kind" {
				for _, n := range vs.Names {
					declared = append(declared, n.Name)
				}
			}
		}
	}
	if len(declared) < 6 {
		t.Fatalf("stimulus: read %d Kind constants from docmodel.go, want the block", len(declared))
	}
	byName := map[string]Kind{"Heading": Heading, "Paragraph": Paragraph, "ListItem": ListItem, "Table": Table, "Figure": Figure, "Formula": Formula}
	if len(declared) != len(AllKinds) {
		t.Fatalf("the const block declares %v, AllKinds holds %d", declared, len(AllKinds))
	}
	for i, name := range declared {
		k, ok := byName[name]
		if !ok {
			t.Errorf("Kind %s is declared and this census does not know it: add it to AllKinds and here", name)
			continue
		}
		if AllKinds[i] != k {
			t.Errorf("AllKinds[%d] = %q, the block's %d-th is %s", i, AllKinds[i], i, name)
		}
	}
	// Pinned outside the census, so a census that read nothing cannot pass.
	if len(AllKinds) != 6 {
		t.Errorf("AllKinds holds %d kinds, pinned at 6", len(AllKinds))
	}
}
