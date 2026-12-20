package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"strings"
	"testing"

	"nib/internal/pdfops"
)

// TestImportRefusalAsksTheTable — /pending 1031, ADR-009. `importRefusal` names no import sentinel: pdfops'
// `importRefusals` classifies them and this file maps a kind to a status.
func TestImportRefusalAsksTheTable(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "importdoor.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "importRefusal" {
			continue
		}
		found = true
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && isSentinelName(s.Sel.Name) {
				t.Errorf("importRefusal names %s — classify it in pdfops' importRefusals", s.Sel.Name)
			}
			return true
		})
	}
	if !found {
		t.Fatal("importRefusal not found")
	}
}

// TestEveryRefusalKindHasAStatus — and none is 409, which tells the window its document is gone (ADR-004).
func TestEveryRefusalKindHasAStatus(t *testing.T) {
	for _, k := range pdfops.RefusalKinds {
		s, ok := refusalStatus[k]
		if !ok {
			t.Errorf("refusal kind %d has no status", k)
		}
		if s == http.StatusConflict {
			t.Errorf("refusal kind %d answers 409", k)
		}
	}
	if len(refusalStatus) != len(pdfops.RefusalKinds) {
		t.Errorf("%d statuses for %d kinds", len(refusalStatus), len(pdfops.RefusalKinds))
	}
}

// isSentinelName says whether name is spelled as an exported error variable is: Err and a capital (never Error).
func isSentinelName(name string) bool {
	return len(name) > 3 && strings.HasPrefix(name, "Err") && name[3] >= 'A' && name[3] <= 'Z'
}
