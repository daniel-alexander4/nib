package pdfread

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestNoReaderHereDecodesAStreamUncapped: every stream this package decodes goes through `DecodeWithin` (decode.go) —
// a bare `Decode()` inflates to pdfcpu's per-stream ceiling before anything is compared, which is how `XFALabels`
// kept the flate bomb v2.56.0 removed from its sibling (code-review v2.65.0 W4). uacheck holds the same census.
func TestNoReaderHereDecodesAStreamUncapped(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	var bad []string
	// Named exemption: apiread.go's ASCII-armour unwrap decodes with pdfcpu's own configured limit (DecodeWithLimit,
	// never the bare call) because it hands pdfcpu back a stream pdfcpu then reads under that same limit.
	exempt := map[string]bool{"apiread.go:DecodeWithLimit": false}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "decode.go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files++
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && ((sel.Sel.Name == "Decode" && len(call.Args) == 0) || sel.Sel.Name == "DecodeWithLimit") {
					if _, ok := exempt[name+":"+sel.Sel.Name]; ok {
						exempt[name+":"+sel.Sel.Name] = true
					} else {
						bad = append(bad, fset.Position(call.Pos()).String())
					}
				}
			}
			return true
		})
	}
	if files < 10 {
		t.Fatalf("setup: the census read %d source files, so it is not reading this package", files)
	}
	if len(bad) > 0 {
		t.Errorf("uncapped stream decodes — route each through DecodeWithin:\n  %s", strings.Join(bad, "\n  "))
	}
	for k, hit := range exempt {
		if !hit {
			t.Errorf("%s is exempt and is not called any more; remove the row", k)
		}
	}
}

// TestATemplateNestedPastTheBoundStopsThere: the walk keeps no more than maxXFADepth frames. A field above the bound is
// still read, one below it is not, and the walk returns (rather than growing a frame per element).
func TestATemplateNestedPastTheBoundStopsThere(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<xdp><template><subform name="top"><field name="near"><assist><toolTip>Near</toolTip></assist></field>`)
	for i := 0; i < maxXFADepth+50; i++ {
		b.WriteString(`<subform name="s">`)
	}
	b.WriteString(`<field name="deep"><assist><toolTip>Deep</toolTip></assist></field>`)
	for i := 0; i < maxXFADepth+50; i++ {
		b.WriteString(`</subform>`)
	}
	b.WriteString(`</subform></template></xdp>`)
	seen, ambiguous := map[string]string{}, map[string]bool{}
	templateLabels([]byte(b.String()), seen, ambiguous)
	if seen["top[0].near[0]"] != "Near" {
		t.Fatalf("stimulus: the field above the bound was not read: %v", seen)
	}
	for path := range seen {
		if strings.Contains(path, "deep") {
			t.Errorf("a field nested past maxXFADepth was walked: %s", path)
		}
	}
}
