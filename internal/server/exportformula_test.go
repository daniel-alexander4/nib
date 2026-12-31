package server

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	stdhtml "html"
	"image"
	"image/png"
	"nib/internal/exportdoc"
	"os"
	"os/exec"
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
	"nib/internal/pdfops"
	"nib/internal/pptxexport"
)

// The writers and kinds the census below is pinned to, outside the census (PLAN-pdf-maths D7's census pin): a writer or
// a kind added without the census being told fails here first.
const (
	pinnedFlowingWriters = 6 // md, html, txt, docx, odt, epub — epub through html.XHTMLParts
	pinnedSlideWriters   = 1 // pptx, written from the page reader, which has no model kinds
	pinnedKinds          = 6 // heading, paragraph, listitem, table, figure, formula
)

// TestEveryWriterNamesEveryKind is the writers' kind census (PLAN-pdf-maths D7, grill T07): every flowing format in
// exportdoc.Formats has a `case docmodel.<Kind>` for every Kind in the model's const block, read from the source with
// go/ast, so a kind a writer does not handle cannot fall silently to its default paragraph. A writer whose package names
// no kind at all is followed to the writer package it delegates to (epub writes html.XHTMLParts's body).
func TestEveryWriterNamesEveryKind(t *testing.T) {
	kinds := kindIdents(t)
	if len(kinds) != pinnedKinds || len(docmodel.AllKinds) != pinnedKinds {
		t.Fatalf("the const block declares %d kinds and AllKinds holds %d, pinned at %d: tell this census", len(kinds), len(docmodel.AllKinds), pinnedKinds)
	}
	flowing, slides := 0, 0
	for format, f := range exportdoc.Formats {
		if f.Slides {
			slides++
			continue
		}
		flowing++
		fn := runtime.FuncForPC(reflect.ValueOf(f.Write).Pointer()).Name() // nib/internal/docwrite/markdown.Write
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
		t.Errorf("exportdoc.Formats holds %d flowing and %d slide writers, pinned at %d and %d", flowing, slides, pinnedFlowingWriters, pinnedSlideWriters)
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

// TestTheTeXFixturesFormulasReachEveryFormat (PLAN-pdf-maths P02.S01 T07, S7b/S7c; P02.S02b T05): the committed TeX
// fixture read into the model holds seven inline formulas and one display; every format in exportdoc.Formats — pptx through
// its own page reader — writes each one: md and txt as its text, an inline one between the words it stands between;
// html, epub, docx and odt as its picture IN that place, the picture's alt text the formula's text; pptx as its picture
// at its own place on the slide, its text not written a second time. The EPUB, pictures and all, passes EPUBCheck where
// one is found (NOT RUN by name otherwise).
func TestTheTeXFixturesFormulasReachEveryFormat(t *testing.T) {
	skipNoPdftocairo(t)
	pdf, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	doc, err := read.Read(ctx, pdf, read.Options{Title: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	withPics, err := read.Read(ctx, pdf, read.Options{Title: "fixture", Pictures: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := withPics.Report.Formulas; n.Picture != 8 || n.Total() != 8 || doc.Report.Formulas.NotAsked != 8 {
		t.Fatalf("stimulus: with pictures %+v, without %+v; want 8 pictures and 8 not-asked", n, doc.Report.Formulas)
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
	// pictured counts a format's formula pictures and checks each says its formula's text: alt is the pattern whose
	// first group is a picture's description, escaped as the format escapes it.
	pictured := func(format, out, alt string) {
		got := regexp.MustCompile(alt).FindAllStringSubmatch(out, -1)
		if len(got) != 8 {
			t.Errorf("%s: %d formula pictures, want 8", format, len(got))
		}
		for _, d := range display {
			found := false
			for _, g := range got {
				found = found || squash(stdhtml.UnescapeString(g[1])) == squash(d)
			}
			if !found {
				t.Errorf("%s: no picture says the display formula %q", format, d)
			}
		}
	}
	var epubOut []byte
	for format, f := range exportdoc.Formats {
		if f.Slides {
			body, rep, _, _, err := exportdoc.Slides(ctx, pdf, "fixture", "")
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			if rep.Formulas.Picture != 8 {
				t.Errorf("%s: %+v, want 8 pictures counted", format, rep.Formulas)
			}
			p := wtest.Open(t, body)
			var all strings.Builder
			for _, n := range p.Order {
				all.Write(p.Files[n])
			}
			pictured(format, all.String(), `<p:cNvPr id="\d+" name="Formula \d+" descr="([^"]*)"/>`)
			text := paragraphsText(p, `(?s)<a:t>(.*?)</a:t>`, "</a:p>")
			for _, f := range inline {
				if strings.Contains(squash(text), squash(f.text)) {
					t.Errorf("%s: the formula %q is written as text as well as its picture", format, f.text)
				}
			}
			continue
		}
		if !f.Pictures {
			out, err := f.Write(ctx, doc)
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			switch format {
			case "md":
				check(format, regexp.MustCompile(`\\([[:punct:]])`).ReplaceAllString(string(out), "$1"))
			case "txt":
				check(format, string(out))
			default:
				t.Errorf("%s: this test does not read the format: tell it how", format)
			}
			continue
		}
		out, err := f.Write(ctx, withPics)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		// Each picture is replaced by its description, so the words around it are read as they were for text.
		asText := func(s, pic string) string {
			return regexp.MustCompile(pic).ReplaceAllString(s, "<w:t>$1</w:t>")
		}
		switch format {
		case "html":
			img := `<img class="formula" alt="([^"]*)" src="data:image/png;base64,[^"]*" style="[^"]*">`
			pictured(format, string(out), img)
			check(format, stdhtml.UnescapeString(tagsOut(strings.ReplaceAll(asText(string(out), img), "</p>", "\n"))))
		case "docx":
			p := wtest.Open(t, out)
			doc := string(p.Files["word/document.xml"])
			run := `<w:r>(?:<w:rPr><w:position w:val="-\d+"/></w:rPr>)?<w:drawing><wp:inline [^>]*><wp:extent [^>]*/><wp:docPr id="\d+" name="Picture \d+" descr="([^"]*)"/>.*?</w:drawing></w:r>`
			pictured(format, doc, run)
			p.Files["word/document.xml"] = []byte(asText(doc, run))
			check(format, paragraphsText(p, `(?s)<w:t[^>]*>(.*?)</w:t>`, "</w:p>"))
		case "odt":
			p := wtest.Open(t, out)
			frame := `<draw:frame draw:style-name="Fml"[^>]*><draw:image [^>]*/><svg:desc>([^<]*)</svg:desc></draw:frame>`
			c := string(p.Files["content.xml"])
			pictured(format, c, frame)
			c = regexp.MustCompile(`<text:s text:c="(\d+)"/>`).ReplaceAllString(asText(c, frame), " ")
			check(format, stdhtml.UnescapeString(tagsOut(strings.ReplaceAll(c, "</text:p>", "\n"))))
		case "epub":
			p := wtest.Open(t, out)
			img := `<img class="formula" alt="([^"]*)" src="images/img-\d+\.png" style="[^"]*"/>`
			var all strings.Builder
			for _, n := range p.Order {
				if strings.HasSuffix(n, ".xhtml") {
					all.WriteString(strings.ReplaceAll(string(p.Files[n]), "</p>", "\n"))
				}
			}
			pictured(format, all.String(), img)
			check(format, stdhtml.UnescapeString(tagsOut(asText(all.String(), img))))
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

func skipNoPdftocairo(t *testing.T) {
	t.Helper()
	if !pdfops.PdftocairoAvailable() {
		t.Skip("NOT RUN: pdftocairo (poppler) not installed, so no formula is cut to a picture")
	}
}

// TestAFormulaPictureIsSizedAndLoweredInEveryWriter (P02.S02b T05, D6's size-and-place pin): one inline formula picture
// (30 x 12 pt, 3 pt below its line) between two words, and one display (100 x 20 pt). Every picture-carrying writer sets
// the inline one IN its paragraph at its size, lowered by its depth, and the display at its size with no lowering; pptx
// sets the picture at the formula's own place on the slide and does not write its text again. The web page and the
// e-book size a picture in ems of its line's type (ADR-253: the inline one's 10 pt line makes 3 em wide, 0.3 em down)
// and in points when the read gave no type size (the display here), and write no height either way.
func TestAFormulaPictureIsSizedAndLoweredInEveryWriter(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	pic := func(w, h float64) *docmodel.Image {
		return &docmodel.Image{Data: buf.Bytes(), Ext: "png", Width: 4, Height: 2, WidthPt: w, HeightPt: h}
	}
	inline := &docmodel.Math{Outcome: docmodel.MathOutcomePicture, Picture: pic(30, 12), DepthPt: 3, EmPt: 10}
	display := &docmodel.Math{Outcome: docmodel.MathOutcomePicture, Picture: pic(100, 20)}
	doc := docmodel.Document{Meta: docmodel.Meta{Title: "t", Lang: "en"}, Blocks: []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "alpha "}, {Text: "x^2", Math: inline}, {Text: " omega"}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "y = 1", Math: display}}},
	}}
	ctx := context.Background()
	write := func(format string) []byte {
		out, err := exportdoc.Formats[format].Write(ctx, doc)
		if err != nil || len(out) == 0 {
			t.Fatalf("%s: %v", format, err)
		}
		return out
	}
	must := func(format, body string, res ...string) {
		for _, re := range res {
			if !regexp.MustCompile(re).MatchString(body) {
				t.Errorf("%s: no %s", format, re)
			}
		}
	}
	must("html", string(write("html")),
		`<p>alpha <img class="formula" alt="x\^2" src="data:image/png;base64,[^"]+" style="width:3\.000em;vertical-align:-0\.300em"> omega</p>`,
		`<p class="formula"><img class="formula" alt="y = 1" src="data:image/png;base64,[^"]+" style="width:100\.00pt"></p>`)
	ep := wtest.Open(t, write("epub"))
	var body, opf string
	for _, n := range ep.Order {
		switch {
		case strings.HasSuffix(n, ".xhtml") && strings.Contains(string(ep.Files[n]), "alpha"):
			body = string(ep.Files[n])
		case strings.HasSuffix(n, ".opf"):
			opf = string(ep.Files[n])
		}
	}
	must("epub", body, `<p>alpha <img class="formula" alt="x\^2" src="images/img-1\.png" style="width:3\.000em;vertical-align:-0\.300em"/> omega</p>`,
		`<p class="formula"><img class="formula" alt="y = 1" src="images/img-2\.png" style="width:100\.00pt"/></p>`)
	must("epub", opf, `href="images/img-1\.png"`, `href="images/img-2\.png"`)
	dx := wtest.Open(t, write("docx"))
	must("docx", string(dx.Files["word/document.xml"]),
		`<w:p><w:r><w:t xml:space="preserve">alpha </w:t></w:r><w:r><w:rPr><w:position w:val="-6"/></w:rPr><w:drawing><wp:inline [^>]*><wp:extent cx="381000" cy="152400"/><wp:docPr id="1" name="Picture 1" descr="x\^2"/>.*?</w:drawing></w:r><w:r><w:t xml:space="preserve"> omega</w:t></w:r></w:p>`,
		`<w:p><w:pPr><w:pStyle w:val="Formula"/></w:pPr><w:r><w:drawing><wp:inline [^>]*><wp:extent cx="1270000" cy="254000"/><wp:docPr id="2" name="Picture 2" descr="y = 1"/>`)
	if dx.Files["word/media/img-1.png"] == nil || dx.Files["word/media/img-2.png"] == nil {
		t.Error("docx: the formula pictures are not parts of the package")
	}
	od := wtest.Open(t, write("odt"))
	must("odt", string(od.Files["content.xml"]),
		`<text:p text:style-name="P">alpha <draw:frame draw:style-name="Fml" draw:name="Formula 1" text:anchor-type="as-char" svg:y="-9\.00pt" svg:width="30\.00pt" svg:height="12\.00pt"><draw:image xlink:href="Pictures/img-1\.png"[^>]*/><svg:desc>x\^2</svg:desc></draw:frame>(?: |<text:s text:c="1"/>)omega</text:p>`,
		`svg:y="-20\.00pt" svg:width="100\.00pt" svg:height="20\.00pt"><draw:image xlink:href="Pictures/img-2\.png"`,
		`<style:style style:name="Fml" style:family="graphic">`)
	must("odt", string(od.Files["META-INF/manifest.xml"]), `manifest:full-path="Pictures/img-1\.png" manifest:media-type="image/png"`)
	for _, f := range []string{"md", "txt"} {
		if out := string(write(f)); !strings.Contains(out, "x^2") && !strings.Contains(out, `x\^2`) {
			t.Errorf("%s: the formula's text is not written: %s", f, out)
		}
	}
	// pptx: the formula at its rect, its text not in the text box.
	m := &pdfops.ExportMath{Rect: pdfops.MapRect{0.5, 0.25, 0.75, 0.5}}
	pg := pdfops.ExportPage{Page: 1, Width: 100, Height: 100, Paragraphs: []pdfops.ExportParagraph{{
		Rect: pdfops.MapRect{0.1, 0.2, 0.9, 0.6}, Size: 10,
		Spans: []pdfops.ExportSpan{{Text: "alpha "}, {Text: "x^2", Math: m}, {Text: " omega"}}}}}
	for _, pics := range []map[*pdfops.ExportMath]pdfops.FormulaCrop{nil, {m: {Outcome: docmodel.MathOutcomePicture, Data: buf.Bytes()}}} {
		out, c, err := pptxexport.Write(ctx, pdfops.ExportDoc{Pages: []pdfops.ExportPage{pg}}, "t", "", pics)
		if err != nil {
			t.Fatal(err)
		}
		slide := string(wtest.Open(t, out).Files["ppt/slides/slide1.xml"])
		if pics == nil {
			if c.FormulaPictures != 0 || !strings.Contains(slide, "<a:t>x^2</a:t>") {
				t.Errorf("pptx without a picture: %d pictures, the text missing", c.FormulaPictures)
			}
			continue
		}
		if c.FormulaPictures != 1 || strings.Contains(slide, "<a:t>x^2</a:t>") {
			t.Errorf("pptx: %d formula pictures, and the formula's text written again: %v", c.FormulaPictures, strings.Contains(slide, "x^2</a:t>"))
		}
		must("pptx", slide, `<p:cNvPr id="\d+" name="Formula 1" descr="x\^2"/>.*?<a:off x="635000" y="317500"/><a:ext cx="317500" cy="317500"/>`)
	}
}

// TestTheRouteAsksForPicturesByFormat (T04): html carries each formula drawn, md as its text — the md read asks
// the crop door for nothing.
func TestTheRouteAsksForPicturesByFormat(t *testing.T) {
	skipNoPdftocairo(t)
	pdf, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !exportdoc.Formats["html"].Pictures || exportdoc.Formats["md"].Pictures || exportdoc.Formats["txt"].Pictures {
		t.Fatal("stimulus: the format table does not ask html for pictures and md/txt for none")
	}
	ts, _ := startServerWith(t)
	c, csrf := authedClient(t, ts)
	dr := uploadPDF(t, ts.URL, c, csrf, "f.pdf", pdf)
	code, body, _ := exportDocument(t, ts.URL, c, csrf, dr.ID, "format=html")
	// As shapes (ADR-263): this page draws nothing a formula's shapes cannot hold, so none is left a picture.
	if n, img := strings.Count(string(body), `<svg class="formula"`), strings.Count(string(body), `<img class="formula"`); code != 200 || n != 8 || img != 0 {
		t.Errorf("html = %d with %d formulas as shapes and %d as pictures, want 200, 8 and 0", code, n, img)
	}
	code, body, _ = exportDocument(t, ts.URL, c, csrf, dr.ID, "format=md")
	if code != 200 || strings.Contains(string(body), "data:image/png") || !strings.Contains(string(body), "sin y") {
		t.Errorf("md = %d, want the formulas as text and no picture:\n%s", code, body)
	}
}

// TestATwoLineDisplayIsTwoPicturesInEveryWriter — a display formula of two lines is a Formula paragraph of two Math
// spans and the separator the read puts between them; every format that writes pictures writes BOTH, as the report
// counts both (review W2: html and epub wrote the text when the paragraph had more than one span).
func TestATwoLineDisplayIsTwoPicturesInEveryWriter(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	pic := func() *docmodel.Math {
		return &docmodel.Math{Outcome: docmodel.MathOutcomePicture,
			Picture: &docmodel.Image{Data: buf.Bytes(), Ext: "png", Width: 4, Height: 2, WidthPt: 100, HeightPt: 20}}
	}
	doc := docmodel.Document{Meta: docmodel.Meta{Title: "t", Lang: "en"}, Blocks: []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "alpha"}}},
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "a = b", Math: pic()}, {Text: " "}, {Text: "c = d", Math: pic()}}},
		// A display whose second line was not cut keeps that line's text beside the first line's picture.
		{Kind: docmodel.Formula, Spans: []docmodel.Span{{Text: "g = h", Math: pic()}, {Text: " "},
			{Text: "e = f", Math: &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly, Cause: docmodel.MathCauseOverBudget}}}},
	}}
	ctx := context.Background()
	write := func(format string) []byte {
		out, err := exportdoc.Formats[format].Write(ctx, doc)
		if err != nil || len(out) == 0 {
			t.Fatalf("%s: %v", format, err)
		}
		return out
	}
	count := func(format, body, re string, want int) {
		if n := len(regexp.MustCompile(re).FindAllString(body, -1)); n != want {
			t.Errorf("%s: %d of %s, want %d (one a cut line)", format, n, re, want)
		}
	}
	h := string(write("html"))
	count("html", h, `<img class="formula" alt="(a = b|c = d)"`, 2)
	if !regexp.MustCompile(`<p class="formula"><img class="formula" alt="g = h"[^>]*> e = f</p>`).MatchString(h) {
		t.Errorf("html: a display line that was not cut is not its text beside the line that was")
	}
	ep := wtest.Open(t, write("epub"))
	var body, opf string
	for _, n := range ep.Order {
		switch {
		case strings.HasSuffix(n, ".xhtml") && strings.Contains(string(ep.Files[n]), "alpha"):
			body = string(ep.Files[n])
		case strings.HasSuffix(n, ".opf"):
			opf = string(ep.Files[n])
		}
	}
	count("epub", body, `<img class="formula" alt="(a = b|c = d)" src="images/img-\d\.png"`, 2)
	count("epub", opf, `href="images/img-\d\.png"`, 3)
	count("docx", string(wtest.Open(t, write("docx")).Files["word/document.xml"]), `<w:drawing>`, 3)
	count("odt", string(wtest.Open(t, write("odt")).Files["content.xml"]), `draw:name="Formula \d"`, 3)
}

// TestAPptxFormulaWithNoRoomKeepsItsText — a pictured formula whose place on the slide has no extent is drawn
// nowhere, so its text stays in its text box and it is not counted a picture: "pictured" is decided once, placement
// included (review I6).
func TestAPptxFormulaWithNoRoomKeepsItsText(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	m := &pdfops.ExportMath{Rect: pdfops.MapRect{0.5, 0.25, 0.5, 0.5}} // no width
	pg := pdfops.ExportPage{Page: 1, Width: 100, Height: 100, Paragraphs: []pdfops.ExportParagraph{{
		Rect: pdfops.MapRect{0.1, 0.2, 0.9, 0.6}, Size: 10,
		Spans: []pdfops.ExportSpan{{Text: "alpha "}, {Text: "x^2", Math: m}, {Text: " omega"}}}}}
	out, c, err := pptxexport.Write(context.Background(), pdfops.ExportDoc{Pages: []pdfops.ExportPage{pg}}, "t", "",
		map[*pdfops.ExportMath]pdfops.FormulaCrop{m: {Outcome: docmodel.MathOutcomePicture, Data: buf.Bytes()}})
	if err != nil {
		t.Fatal(err)
	}
	slide := string(wtest.Open(t, out).Files["ppt/slides/slide1.xml"])
	if c.FormulaPictures != 0 || !strings.Contains(slide, "<a:t>x^2</a:t>") || strings.Contains(slide, "<p:pic>") {
		t.Errorf("a formula with no room: %d pictures, text kept %v", c.FormulaPictures, strings.Contains(slide, "<a:t>x^2</a:t>"))
	}
}

// TestAFlowingExportStoppedByTheShutdownIsBusy (redproof P02.S02b): a document export whose crops meet Nib's shutdown
// answers 503 `busy` (Nib is closing, which says nothing about the document), never 422 `unreadable`. A shutdown is for
// good in a process, so the export runs in a child; the control is the same export before the shutdown, 200.
func TestAFlowingExportStoppedByTheShutdownIsBusy(t *testing.T) {
	skipNoPdftocairo(t)
	if os.Getenv("NIB_TEST_SHUTDOWN_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAFlowingExportStoppedByTheShutdownIsBusy$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "NIB_TEST_SHUTDOWN_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("the child failed: %v\n%s", err, out)
		}
		return
	}
	pdf, err := os.ReadFile("../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	ts, _ := startServerWith(t)
	c, csrf := authedClient(t, ts)
	dr := uploadPDF(t, ts.URL, c, csrf, "f.pdf", pdf)
	if code, body, _ := exportDocument(t, ts.URL, c, csrf, dr.ID, "format=html"); code != 200 {
		t.Fatalf("control: before the shutdown %d %.200s, want 200", code, body)
	}
	pdfops.KillConverters()
	code, body, _ := exportDocument(t, ts.URL, c, csrf, dr.ID, "format=html")
	var e map[string]string
	_ = json.Unmarshal(body, &e)
	if code != 503 || e["cause"] != "busy" {
		t.Fatalf("an export met by the shutdown = %d %.200s, want 503 cause busy", code, body)
	}
}
