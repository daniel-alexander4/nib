package signdoc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// callsIn lists, per non-test Go file under root, the functions in which pkgPath's fn is called.
func callsIn(t *testing.T, root, pkgPath, fn string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "third_party" || d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		local := ""
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == pkgPath {
				local = filepath.Base(p)
				if im.Name != nil {
					local = im.Name.Name
				}
			}
		}
		if local == "" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == fn {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == local {
							found[filepath.ToSlash(rel)] = append(found[filepath.ToSlash(rel)], fd.Name.Name)
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestTheVaultIdentitySignsThroughOneDoor — ADR-252. A certification with a raw identity (sign.Sign) is made in this
// package alone, and the two callers that sign with the vault's own identity — Finalize's native branch and
// `nib sign --vault` — both reach it through Native, so the window and the command line cannot drift into two
// signatures. A third caller of sign.Sign, or either caller signing for itself, fails here.
func TestTheVaultIdentitySignsThroughOneDoor(t *testing.T) {
	root := filepath.Join("..", "..")
	raw := callsIn(t, root, "nib/internal/sign", "Sign")
	for file, fns := range raw {
		if file != "internal/signdoc/signdoc.go" {
			t.Errorf("%s calls sign.Sign in %v: a certification with the vault identity goes through signdoc.Native (ADR-252)", file, fns)
		}
	}
	if len(raw["internal/signdoc/signdoc.go"]) == 0 {
		t.Error("signdoc.go no longer calls sign.Sign, so this census reads nothing")
	}
	native := callsIn(t, root, "nib/internal/signdoc", "Native")
	for file, fn := range map[string]string{"internal/server/finalize.go": "handleFinalize", "internal/cli/commands.go": "signWithVault"} {
		if !strings.Contains(strings.Join(native[file], " "), fn) {
			t.Errorf("%s's %s does not call signdoc.Native (calls found: %v)", file, fn, native)
		}
	}
}
