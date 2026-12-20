package pdfops

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

// importFiles is the import door's own files: every non-test file whose name says import, and the three that read a
// package or a page for it.
func importFiles(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if strings.Contains(n, "import") || n == "htmlpackage.go" || n == "htmlsanitize.go" || n == "packagescan.go" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// tableSentinels is every sentinel `importRefusals` names, read from its literal.
func tableSentinels(t *testing.T) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "importdoor.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "importRefusals" {
			return true
		}
		for _, el := range vs.Values[0].(*ast.CompositeLit).Elts {
			switch e := el.(*ast.CompositeLit).Elts[0].(type) {
			case *ast.Ident:
				got[e.Name] = true
			case *ast.SelectorExpr:
				got[e.X.(*ast.Ident).Name+"."+e.Sel.Name] = true
			}
		}
		return false
	})
	return got
}

// TestEveryImportSentinelIsInTheRefusalTable — /pending 1031, ADR-009. Every exported error the import files declare
// is a row of `importRefusals` or named here with why, so a new refusal cannot reach a caller unclassified.
func TestEveryImportSentinelIsInTheRefusalTable(t *testing.T) {
	exempt := map[string]string{
		"ErrHEIFMissing":    "a missing helper: MissingToolFor answers it (missingtool.go)",
		"ErrBrowserMissing": "a missing helper: MissingToolFor answers it (missingtool.go)",
		"ErrPageTooBig":     "it Is ErrPackageTooBig and is answered by that row; listing it is refused (ADR-241)",
	}
	rows := tableSentinels(t)
	if len(rows) < 30 {
		t.Fatalf("read %d rows from importRefusals — the literal was not found", len(rows))
	}
	declared := map[string]bool{}
	for _, name := range importFiles(t) {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				for _, id := range s.(*ast.ValueSpec).Names {
					if isSentinelName(id.Name) {
						declared[id.Name] = true
						if !rows[id.Name] && exempt[id.Name] == "" {
							t.Errorf("%s declares %s, which is in no row of importRefusals and not named as exempt", name, id.Name)
						}
					}
				}
			}
		}
	}
	for n := range exempt {
		if !declared[n] {
			t.Errorf("exemption %s names no error the import files declare — take it out", n)
		}
		if rows[n] {
			t.Errorf("%s is both a row and an exemption", n)
		}
	}
}

// TestTheRefusalAnswersReadOnlyTheTable — the two answers in this package ask the table, never a sentinel of their own.
func TestTheRefusalAnswersReadOnlyTheTable(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "importdoor.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || (fd.Name.Name != "refusalCause" && fd.Name.Name != "isNativeRefusal") {
			continue
		}
		seen++
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch e := n.(type) {
			case *ast.Ident:
				if isSentinelName(e.Name) {
					t.Errorf("%s names %s — classify it in importRefusals", fd.Name.Name, e.Name)
				}
			case *ast.SelectorExpr:
				if isSentinelName(e.Sel.Name) {
					t.Errorf("%s names %s — classify it in importRefusals", fd.Name.Name, e.Sel.Name)
				}
				return false
			}
			return true
		})
	}
	if seen != 2 {
		t.Fatalf("found %d of refusalCause and isNativeRefusal", seen)
	}
}

// TestARefusalIsAnsweredByItsRow — the table's answer for each row, wrapped as the door wraps it.
func TestARefusalIsAnsweredByItsRow(t *testing.T) {
	for _, r := range importRefusals {
		for _, e := range []error{r.err, &ConversionError{Format: "x", Err: r.err}} {
			cause, kind, ok := ImportRefusal(e)
			if !ok || cause != r.cause || kind != r.kind {
				t.Errorf("%v: got %q %d %v, want %q %d", e, cause, kind, ok, r.cause, r.kind)
			}
			if refusalCause(e) != r.cause || isNativeRefusal(e) != r.native {
				t.Errorf("%v: cause %q native %v, want %q %v", e, refusalCause(e), isNativeRefusal(e), r.cause, r.native)
			}
		}
	}
	if _, _, ok := ImportRefusal(ErrHEIFMissing); ok {
		t.Error("a missing helper is answered by the table; MissingToolFor answers it")
	}
	if got := refusalCause(ErrPageTooBig); got != "cap:archive" {
		t.Errorf("ErrPageTooBig reads %q, want ErrPackageTooBig's cap:archive", got)
	}
}

// isSentinelName says whether name is spelled as an exported error variable is: Err and a capital (never Error).
func isSentinelName(name string) bool {
	return len(name) > 3 && strings.HasPrefix(name, "Err") && name[3] >= 'A' && name[3] <= 'Z'
}
