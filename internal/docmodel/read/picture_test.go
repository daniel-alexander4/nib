package read

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/pdfops"
)

// mathsOf are the formulas a model writes, in reading order, with whether each is a display.
func mathsOf(doc docmodel.Document) (ms []*docmodel.Math, display []bool) {
	for _, b := range doc.Blocks {
		for _, sp := range b.Spans {
			if sp.Math != nil {
				ms, display = append(ms, sp.Math), append(display, b.Kind == docmodel.Formula)
			}
		}
	}
	return
}

// TestTheCropDoorCountsEveryCause: the one summing helper counts each answer by its outcome and cause, and a caller that
// asks for no pictures starts nothing and counts every formula not-asked.
func TestTheCropDoorCountsEveryCause(t *testing.T) {
	reqs := []pdfops.FormulaRequest{{Page: 1, Rect: pdfops.MapRect{0.1, 0.1, 0.2, 0.2}}, {Page: 9, Rect: pdfops.MapRect{0.1, 0.1, 0.2, 0.2}}}
	crops, n, err := Pictures(context.Background(), []byte("not read"), nil, reqs, false)
	if err != nil || len(crops) != 2 {
		t.Fatalf("stimulus: %v, %d answers", err, len(crops))
	}
	if n.NotAsked != 2 || n.Total() != 2 {
		t.Errorf("not asked: %+v", n)
	}
	for _, c := range crops {
		if c.Outcome != docmodel.MathOutcomeAltOnly || c.Cause != docmodel.MathCauseNotAsked || c.Data != nil {
			t.Errorf("not asked: %+v", c)
		}
	}
	// Asked, for a page the read did not return: the door answers tool-failed, and the count says so.
	if !pdfops.PdftocairoAvailable() {
		t.Skip("NOT RUN: pdftocairo (poppler) not installed")
	}
	crops, n, err = Pictures(context.Background(), []byte("not read"), []pdfops.ExportPage{{Page: 1, Width: 0, Height: 0}}, reqs, true)
	if err != nil || n.ToolFailed != 2 || n.Total() != 2 || crops[0].Cause != docmodel.MathCauseToolFailed {
		t.Errorf("asked: %v %+v", err, n)
	}
}

// TestEveryFormulaWrittenIsCroppedWhereItStands: the TeX fixture read with pictures — each of its eight formulas (seven
// inline, one display) has its picture, sized in points as a formula on a 10 pt line is, the inline ones lowered by a
// depth below their line and the display by none; the report counts eight pictures; read without, eight not-asked and
// no picture.
func TestEveryFormulaWrittenIsCroppedWhereItStands(t *testing.T) {
	if !pdfops.PdftocairoAvailable() {
		t.Skip("NOT RUN: pdftocairo (poppler) not installed")
	}
	pdf, err := os.ReadFile("../../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Read(context.Background(), pdf, Options{Pictures: true})
	if err != nil {
		t.Fatal(err)
	}
	ms, display := mathsOf(doc)
	if len(ms) != 8 {
		t.Fatalf("stimulus: %d formulas, want 8", len(ms))
	}
	if n := doc.Report.Formulas; n.Picture != 8 || n.Total() != 8 {
		t.Errorf("report %+v, want 8 pictures", n)
	}
	deep := 0
	for i, m := range ms {
		if m.Outcome != docmodel.MathOutcomePicture || m.Picture == nil || len(m.Picture.Data) == 0 || m.Picture.Ext != "png" {
			t.Errorf("formula %d: %s/%s, no picture", i, m.Outcome, m.Cause)
			continue
		}
		im := m.Picture
		if im.HeightPt < 5 || im.HeightPt > 80 || im.WidthPt < 5 || im.WidthPt > 450 {
			t.Errorf("formula %d is %.1f x %.1f pt: not the size of a formula on the page", i, im.WidthPt, im.HeightPt)
		}
		if display[i] && m.DepthPt != 0 {
			t.Errorf("the display formula has a depth %.2f", m.DepthPt)
		}
		// /pending 1024: the type size a reflowing writer sizes the picture in ems of — the fixture is set at 10 pt.
		if m.EmPt < 9.5 || m.EmPt > 10.5 {
			t.Errorf("formula %d's type size is %.2f pt, want the fixture's 10", i, m.EmPt)
		}
		if !display[i] && (m.DepthPt < 0 || m.DepthPt >= im.HeightPt) {
			t.Errorf("formula %d's depth %.2f is outside its height %.2f", i, m.DepthPt, im.HeightPt)
		}
		if !display[i] && m.DepthPt > 1 {
			deep++
		}
	}
	if deep == 0 {
		t.Error("no inline formula reaches below its line: the baseline is not carried")
	}
	// The tagged twin reads its formulas from the tree: each is cropped too, from the region under it or its Place.
	tagged, err := os.ReadFile("../../pdfops/testdata/tex/tagged.pdf")
	if err != nil {
		t.Fatal(err)
	}
	td, err := Read(context.Background(), tagged, Options{Pictures: true})
	if err != nil {
		t.Fatal(err)
	}
	if td.Report.Source != docmodel.SourceTree {
		t.Fatalf("stimulus: the tagged fixture read from %s, not its tree", td.Report.Source)
	}
	tm, _ := mathsOf(td)
	if n := td.Report.Formulas; len(tm) != 8 || n.Picture != 8 || n.Total() != 8 {
		t.Errorf("tagged: %d formulas, %+v; want 8 pictures", len(tm), n)
	}
	for i, m := range tm {
		if m.Picture != nil && (m.EmPt < 9.5 || m.EmPt > 10.5) {
			t.Errorf("tagged formula %d's type size is %.2f pt, want the fixture's 10: the tree's formula takes its region's size", i, m.EmPt)
		}
	}
	plain, err := Read(context.Background(), pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	pm, _ := mathsOf(plain)
	for _, m := range pm {
		if m.Outcome != docmodel.MathOutcomeAltOnly || m.Cause != docmodel.MathCauseNotAsked || m.Picture != nil || m.EmPt != 0 {
			t.Errorf("not asked: %+v", m)
		}
	}
	if plain.Report.Formulas.NotAsked != 8 {
		t.Errorf("not asked: %+v", plain.Report.Formulas)
	}
}

// TestAPathStrippedExportIsCountedAltText — the slice's acceptance: with no pdftocairo on PATH every formula is its
// text, alt-only with cause no-tool, counted; and with a pdftocairo that fails, a read that asks for no pictures (md,
// txt) starts it never, while one that asks starts it three times and counts the rest tool-stopped. The tool is looked
// up once per process, so each runs in a child with its own PATH.
func TestAPathStrippedExportIsCountedAltText(t *testing.T) {
	pdf, err := os.ReadFile("../../pdfops/testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv("NIB_CROP_CHILD") {
	case "":
	case "none":
		if pdfops.PdftocairoAvailable() {
			t.Fatal("stimulus: pdftocairo is found on an empty PATH")
		}
		doc, err := Read(context.Background(), pdf, Options{Pictures: true})
		if err != nil {
			t.Fatal(err)
		}
		ms, _ := mathsOf(doc)
		for _, m := range ms {
			if m.Outcome != docmodel.MathOutcomeAltOnly || m.Cause != docmodel.MathCauseNoTool || m.Picture != nil {
				t.Errorf("no tool: %+v", m)
			}
		}
		if n := doc.Report.Formulas; len(ms) != 8 || n.NoTool != 8 || n.Total() != 8 {
			t.Errorf("no tool: %d formulas, %+v", len(ms), n)
		}
		return
	case "failing":
		log := os.Getenv("NIB_CROP_LOG")
		if _, err := Read(context.Background(), pdf, Options{}); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(log); len(b) != 0 {
			t.Fatalf("a read that asked for no pictures started the tool: %q", b)
		}
		doc, err := Read(context.Background(), pdf, Options{Pictures: true})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(log)
		if n := strings.Count(string(b), "x"); n != 3 {
			t.Fatalf("the failing tool ran %d times, want 3", n)
		}
		// The fixture's 8 formulas share a page, so the first run is the page drawn whole (ADR-230 decision 9): its
		// failure counts towards K and costs no formula, and the two crops after it are the two tool-failed formulas.
		if n := doc.Report.Formulas; n.ToolFailed != 2 || n.ToolStopped != 6 {
			t.Errorf("failing tool: %+v", n)
		}
		return
	default:
		t.Fatal("unknown child")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	stub := t.TempDir()
	log := filepath.Join(t.TempDir(), "calls")
	if err := os.WriteFile(filepath.Join(stub, "pdftocairo"), []byte("#!/bin/sh\necho x >> '"+log+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ child, path string }{{"none", t.TempDir()}, {"failing", stub}} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAPathStrippedExportIsCountedAltText$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "NIB_CROP_CHILD="+c.child, "NIB_CROP_LOG="+log, "PATH="+c.path)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("the %s child failed: %v\n%s", c.child, err, out)
		}
	}
}

// TestTheCropDoorHasOneCaller — D6's one-writer pin, by census over every non-test Go file of the repo: the crop door
// `pdfops.CropFormulas` is called from `Pictures` alone, and `Pictures` from `Read` and the presentation's `exportdoc.Slides`
// alone; the formula counters are incremented nowhere but `FormulaOutcomes.Count`.
func TestTheCropDoorHasOneCaller(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	calls := map[string][]string{} // callee -> enclosing functions
	counters := map[string]bool{}
	ty := reflect.TypeOf(docmodel.FormulaOutcomes{})
	for i := 0; i < ty.NumField(); i++ {
		counters[ty.Field(i).Name] = true
	}
	var bumps []string
	// The carve-out's own region-cap count is ExportFormulas.OverCap, named apart from D6's OverBound so it needs no exemption.
	bump := func(path, fn string) {
		bumps = append(bumps, filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))+": "+fn)
	}
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "third_party", "testdata", "web", "docs":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		files++
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					name := ""
					switch fn := x.Fun.(type) {
					case *ast.SelectorExpr:
						name = fn.Sel.Name
					case *ast.Ident:
						name = fn.Name
					}
					if name == "CropFormulas" || name == "Pictures" {
						calls[name] = append(calls[name], fd.Name.Name)
					}
				case *ast.IncDecStmt:
					if sel, ok := x.X.(*ast.SelectorExpr); ok && counters[sel.Sel.Name] && fd.Name.Name != "Count" {
						bump(path, fd.Name.Name)
					}
				case *ast.AssignStmt:
					for li, l := range x.Lhs {
						sel, ok := l.(*ast.SelectorExpr)
						if !ok || !counters[sel.Sel.Name] || fd.Name.Name == "Count" {
							continue
						}
						switch x.Tok {
						case token.ADD_ASSIGN, token.SUB_ASSIGN:
							bump(path, fd.Name.Name)
						case token.ASSIGN:
							// A counter is an int: a plain write of true, false, nil, &x or T{…} is a field of another type
							// that shares a counter's name (Math.Picture, a scan row's TooLarge), not a second writer.
							var rhs ast.Expr
							if len(x.Rhs) == len(x.Lhs) {
								rhs = x.Rhs[li]
							}
							if !notACount(rhs) {
								bump(path, fd.Name.Name)
							}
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
	if files < 100 {
		t.Fatalf("setup: %d files — the census is not walking the repo", files)
	}
	if got := strings.Join(calls["CropFormulas"], ","); got != "Pictures" {
		t.Errorf("pdfops.CropFormulas is called from [%s], want Pictures alone", got)
	}
	got := append([]string(nil), calls["Pictures"]...)
	sort.Strings(got)
	if strings.Join(got, ",") != "Read,Slides" {
		t.Errorf("Pictures is called from %v, want Read and exportdoc.Slides", got)
	}
	if len(bumps) > 0 {
		t.Errorf("a formula counter is written outside FormulaOutcomes.Count: %v", bumps)
	}
}

// notACount says an assigned value cannot be a count: true, false, nil, an address or a composite literal.
func notACount(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name == "true" || v.Name == "false" || v.Name == "nil"
	case *ast.UnaryExpr:
		return v.Op == token.AND
	case *ast.CompositeLit:
		return true
	}
	return false
}

// TestATreeFormulaIsCroppedFromTheRegionUnderIt: on the tagged fixture each tree formula is cut from the page's own
// region the join gave it, exactly — not from its element's Place, which is the column-wide box of its lines.
func TestATreeFormulaIsCroppedFromTheRegionUnderIt(t *testing.T) {
	pdf, err := os.ReadFile("../../pdfops/testdata/tex/tagged.pdf")
	if err != nil {
		t.Fatal(err)
	}
	tree, at, err := pdfops.ReadStructureJoined(pdf)
	if err != nil {
		t.Fatal(err)
	}
	ed, err := pdfops.ExportRead(context.Background(), pdf, nil)
	if err != nil || len(ed.Pages) != 1 {
		t.Fatalf("export read: %v", err)
	}
	regions := map[pdfops.MapRect]bool{}
	for _, b := range ed.Pages[0].Blocks {
		for _, sp := range b.Paragraph.Spans {
			if sp.Math != nil {
				regions[sp.Math.Rect] = true
			}
		}
	}
	byPage, _, places := treeBlocksWithFormulas(tree, at)
	where := map[*docmodel.Math]pdfops.FormulaRequest{}
	blocks, _ := withFormulasAt(byPage[1], ed.Pages[0], places, where)
	ms, _ := mathsOf(docmodel.Document{Blocks: blocks})
	if len(ms) != 8 || len(regions) != 8 {
		t.Fatalf("stimulus: %d tree formulas, %d page regions, want 8 and 8", len(ms), len(regions))
	}
	for i, m := range ms {
		rq, ok := where[m]
		if !ok || !regions[rq.Rect] || rq.Page != 1 {
			t.Errorf("tree formula %d is not cut from a region of the page: %+v (entered %v)", i, rq, ok)
		}
	}
}

// TestATreeFormulaWithNoRegionIsItsText — a tree formula the join gave no region of its page is asked for as NoRegion
// and stays its text, counted no-region: its element's Place is the column-wide box of its lines, and a crop of it
// would set the prose round the formula again inside the picture (review W4). A formula the read wrote that is not
// the tree's and has no region is not asked for at all.
func TestATreeFormulaWithNoRegionIsItsText(t *testing.T) {
	tree := &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly}
	other := &docmodel.Math{Outcome: docmodel.MathOutcomeAltOnly}
	blocks := []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "where "}, {Text: "x = 1", Math: tree}, {Text: " holds"}}},
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "y", Math: other}}},
	}
	places := map[*docmodel.Math]treeFormula{tree: {place: [4]float64{0.1, 0.2, 0.9, 0.3}}}
	maths, reqs := formulasWritten(blocks, 3, map[*docmodel.Math]pdfops.FormulaRequest{}, places, nil, nil)
	if len(maths) != 1 || maths[0] != tree || len(reqs) != 1 || !reqs[0].NoRegion || reqs[0].Page != 3 || reqs[0].Rect != (pdfops.MapRect{}) {
		t.Fatalf("asked for %d formulas: %+v", len(maths), reqs)
	}
	crops, n, err := Pictures(context.Background(), []byte("%PDF-x"), nil, reqs, true)
	if err != nil || len(crops) != 1 || crops[0].Outcome != docmodel.MathOutcomeAltOnly || crops[0].Cause != docmodel.MathCauseNoRegion ||
		n.NoRegion != 1 || n.Total() != 1 {
		t.Fatalf("a regionless tree formula: %v %+v %+v", err, crops, n)
	}
	applyCrop(tree, crops[0])
	if tree.Picture != nil || tree.Cause != docmodel.MathCauseNoRegion {
		t.Errorf("the formula is %+v", tree)
	}
}

// TestAFormulaInATableCellIsAskedFor: a formula written inside a table's cell is asked of the crop door like one in a
// paragraph, in reading order after the block's own spans — a cell's formula left out of the requests stays not-asked
// and is never cut.
func TestAFormulaInATableCellIsAskedFor(t *testing.T) {
	inPara, inCell := &docmodel.Math{}, &docmodel.Math{}
	where := map[*docmodel.Math]pdfops.FormulaRequest{
		inPara: {Page: 2, Rect: pdfops.MapRect{0.1, 0.1, 0.2, 0.15}},
		inCell: {Page: 2, Rect: pdfops.MapRect{0.5, 0.5, 0.6, 0.55}},
	}
	blocks := []docmodel.Block{
		{Kind: docmodel.Paragraph, Spans: []docmodel.Span{{Text: "x", Math: inPara}}},
		{Kind: docmodel.Table, Rows: [][]docmodel.Cell{{{Paragraphs: [][]docmodel.Span{{{Text: "y", Math: inCell}}}}}}},
	}
	maths, reqs := formulasWritten(blocks, 2, where, nil, nil, nil)
	if len(maths) != 2 || maths[0] != inPara || maths[1] != inCell || len(reqs) != 2 || reqs[1] != where[inCell] {
		t.Fatalf("asked for %d formulas %v, want the paragraph's and the cell's", len(maths), reqs)
	}
}
