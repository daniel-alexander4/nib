package pdfread_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheSettingAsideReadHasOnlyTheCheckersCaller — /pending 993. `ReadOptimizedOrRefuseSettingAside` is not for a
// reader that writes its context back out (nothing vouched for what it set aside), and nothing held that: the one
// caller is the PDF/UA checker, which never writes. A second caller is a deliberate change to this list.
func TestTheSettingAsideReadHasOnlyTheCheckersCaller(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"internal/uacheck/document.go": true}
	found := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			switch {
			case path != root && strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", d.Name() == "third_party", d.Name() == "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		rel, _ := filepath.Rel(root, path)
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "ReadOptimizedOrRefuseSettingAside" {
				found[filepath.ToSlash(rel)] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for f := range found {
		if !allowed[f] {
			t.Errorf("%s calls ReadOptimizedOrRefuseSettingAside; it is the checker's alone (a reader that writes must not)", f)
		}
	}
	for f := range allowed {
		if !found[f] {
			t.Errorf("%s no longer calls ReadOptimizedOrRefuseSettingAside: the census names a caller that is gone", f)
		}
	}
}
