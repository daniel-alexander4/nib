package server

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	stdhtml "html"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/docmodel/read"
	"nib/internal/docwrite/wtest"
)

// The writers and kinds the census below is pinned to, outside the census (PLAN-pdf-maths D7's census pin): a writer or
// a kind added without the census being told fails here first.
const (
	pinnedFlowingWriters = 6 // md, html, txt, docx, odt, epub — epub through html.XHTML
	pinnedSlideWriters   = 1 // pptx, written from the page reader, which has no model kinds
	pinnedKinds          = 6 // heading, paragraph, listitem, table, figure, formula
)

// TestEveryWriterNamesEveryKind is the writers' kind census (PLAN-pdf-maths D7, grill T07): every flowing format in
// exportFormats has a `case docmodel.<Kind>` for every Kind in the model's const block, read from the source with
// go/ast, so a kind a writer does not handle cannot fall silently to its default paragraph. A writer whose package names
// no kind at all is followed to the writer package it delegates to (epub writes html.XHTML's body).
func TestEveryWriterNamesEveryKind(t *testing.T) {
	kinds := kindIdents(t)
	if len(kinds) != pinnedKinds || len(docmodel.AllKinds) != pinnedKinds {
		t.Fatalf("the const block declares %d kinds and AllKinds holds %d, pinned at %d: tell this census", len(kinds), len(docmodel.AllKinds), pinnedKinds)
	}
	flowing, slides := 0, 0
	for format, f := range exportFormats {
		if f.slides {
			slides++
			continue
		}
		flowing++
		fn := runtime.FuncForPC(reflect.ValueOf(f.write).Pointer()).Name() // nib/internal/docwrite/markdown.Write
		pkg := fn[:strings.LastIndex(fn, ".")]
		named, delegates := kindCases(t, pkg)
		if len(named) == 0 && len(delegates) > 0 {
			// Every docwrite package it calls into, in name order: the union of their cases, so the answer does not
			// depend on which file or call the parser met last.
			for _, d := range delegates {
				n, _ := kindCases(t, d)
				for k := range n {
					named[k] = true
				}
			}
			pkg += " → " + strings.Join(delegates, ", ")
		}
		var missing []string
		for _, k := range kinds {
			if !named[k] {
				missing = append(missing, k)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s (%s) has no case for docmodel.%s", format, pkg, strings.Join(missing, ", docmodel."))
		}
	}
	if flowing != pinnedFlowingWriters || slides != pinnedSlideWriters {
		t.Errorf("exportFormats holds %d flowing and %d slide writers, pinned at %d and %d", flowing, slides, pinnedFlowingWriters, pinnedSlideWriters)
	}
}

// kindIdents are the names of the model's Kind constants, read from its const block.
func kindIdents(t *testing.T) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "../docmodel/docmodel.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "Kind" {
				for _, n := range vs.Names {
					out = append(out, n.Name)
				}
			}
		}
	}
	return out
}

// kindCases are the Kind constants a writer package's switches name in a case clause, and the docwrite packages it calls
// into, sorted.
func kindCases(t *testing.T, pkg string) (map[string]bool, []string) {
	dir := filepath.Join("..", strings.TrimPrefix(pkg, "nib/internal/"))
	pkgs, err := parser.ParseDir(token.NewFileSet(), dir, func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil || len(pkgs) == 0 {
		t.Fatalf("%s: %v", dir, err)
	}
	named := map[string]bool{}
	delegates := map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.Files {
			imports := map[string]string{}
			for _, im := range f.Imports {
				path := strings.Trim(im.Path.Value, `"`)
				imports[filepath.Base(path)] = path
				if im.Name != nil {
					imports[im.Name.Name] = path
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CaseClause:
					for _, e := range x.List {
						if sel, ok := e.(*ast.SelectorExpr); ok {
							if id, ok := sel.X.(*ast.Ident); ok && id.Name == "docmodel" {
								named[sel.Sel.Name] = true
							}
						}
					}
				case *ast.CallExpr:
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && strings.HasPrefix(imports[id.Name], "nib/internal/docwrite/") &&
							!strings.HasSuffix(imports[id.Name], "/xmlw") {
							delegates[imports[id.Name]] = true
						}
					}
				}
				return true
			})
		}
	}
	out := make([]string, 0, len(delegates))
	for d := range delegates {
		out = append(out, d)
	}
	sort.Strings(out)
	return named, out
}

// TestTheTeXFixturesFormulasReachEveryFormat (PLAN-pdf-maths P02.S01 T07, S7b/S7c): the committed TeX fixture read into
// the model holds seven inline formulas and one display; every format in exportFormats — pptx through its own page
// reader — writes each one's text, an inline one between the words it stands between, and the EPUB passes EPUBCheck
// where one is found (NOT RUN by name otherwise).
func TestTheTeXFixturesFormulasReachEveryFormat(t *testing.T) {
	pdf, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	doc, err := read.Read(ctx, pdf, read.Options{Title: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	type formula struct{ before, text, after string }
	var inline []formula
	var display []string
	for _, b := range doc.Blocks {
		for i, sp := range b.Spans {
			if sp.Math == nil {
				continue
			}
			if b.Kind == docmodel.Formula {
				display = append(display, sp.Text)
				continue
			}
			f := formula{text: sp.Text}
			if i > 0 {
				f.before = lastWord(b.Spans[i-1].Text)
			}
			if i+1 < len(b.Spans) {
				f.after = firstWord(b.Spans[i+1].Text)
			}
			inline = append(inline, f)
		}
	}
	if len(inline) != 7 || len(display) != 1 {
		t.Fatalf("stimulus: the fixture's model holds %d inline and %d display formulas, want 7 and 1", len(inline), len(display))
	}
	check := func(format, text string) {
		text = squash(text)
		for _, d := range display {
			if !strings.Contains(text, squash(d)) {
				t.Errorf("%s: the display formula %q is not written", format, d)
			}
		}
		for _, f := range inline {
			if want := squash(f.before + " " + f.text + " " + f.after); !strings.Contains(text, want) &&
				!strings.Contains(text, squash(f.before+" "+f.text+f.after)) {
				t.Errorf("%s: the inline formula %q is not written between %q and %q", format, f.text, f.before, f.after)
			}
		}
	}
	var epubOut []byte
	for format, f := range exportFormats {
		if f.slides {
			body, _, _, err := slidesOf(ctx, pdf, "fixture")
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			check(format, paragraphsText(wtest.Open(t, body), `(?s)<a:t>(.*?)</a:t>`, "</a:p>"))
			continue
		}
		out, err := f.write(ctx, doc)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		switch format {
		case "md":
			check(format, regexp.MustCompile(`\\([[:punct:]])`).ReplaceAllString(string(out), "$1"))
		case "txt":
			check(format, string(out))
		case "html":
			check(format, stdhtml.UnescapeString(tagsOut(strings.ReplaceAll(string(out), "</p>", "\n"))))
		case "docx":
			check(format, paragraphsText(wtest.Open(t, out), `(?s)<w:t[^>]*>(.*?)</w:t>`, "</w:p>"))
		case "odt":
			p := wtest.Open(t, out)
			c := regexp.MustCompile(`<text:s text:c="(\d+)"/>`).ReplaceAllString(string(p.Files["content.xml"]), " ")
			check(format, stdhtml.UnescapeString(tagsOut(strings.ReplaceAll(c, "</text:p>", "\n"))))
		case "epub":
			p := wtest.Open(t, out)
			var all strings.Builder
			for _, n := range p.Order {
				if strings.HasSuffix(n, ".xhtml") {
					all.WriteString(strings.ReplaceAll(string(p.Files[n]), "</p>", "\n"))
				}
			}
			check(format, stdhtml.UnescapeString(tagsOut(all.String())))
			epubOut = out
		default:
			t.Errorf("%s: this test does not read the format: tell it how", format)
		}
	}
	// Last: a validator that is not found skips the test, and every format has been read by then.
	if epubOut == nil {
		t.Fatal("no EPUB was written")
	}
	wtest.EpubCheck(t, epubOut)
}

// paragraphsText is a package's XML parts' text: the runs matched by run, a paragraph ending at end.
func paragraphsText(p wtest.Package, run, end string) string {
	re := regexp.MustCompile(run)
	var b strings.Builder
	for _, n := range p.Order {
		if !strings.HasSuffix(n, ".xml") {
			continue
		}
		for _, para := range strings.Split(string(p.Files[n]), end) {
			for _, m := range re.FindAllStringSubmatch(para, -1) {
				b.WriteString(stdhtml.UnescapeString(m[1]))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

func tagsOut(s string) string { return tagRE.ReplaceAllString(s, "") }

// squash folds the spaces inside each line and keeps the line ends, so a formula written as a paragraph of its own is
// not read as standing in its sentence.
func squash(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.Join(lines, "\n")
}

func lastWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}
