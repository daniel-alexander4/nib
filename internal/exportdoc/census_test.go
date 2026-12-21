package exportdoc

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"nib/internal/docmodel"
)

// repoRoot is the module root, two levels up.
var repoRoot = filepath.Join("..", "..")

// goFiles walks every non-test Go file of the repo (vendored and generated trees aside) and hands each parsed file over.
func goFiles(t *testing.T, each func(rel string, f *ast.File)) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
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
		n++
		rel, _ := filepath.Rel(repoRoot, path)
		each(filepath.ToSlash(rel), f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 100 {
		t.Fatalf("setup: %d files — the census is not walking the repo", n)
	}
	return n
}

// pinnedFactsKeys is the number of keys the facts carry (PLAN-import-export Y3, PLAN-pdf-maths D9), written here and not
// derived from the struct: a key added or removed must be added or removed in this line too, beside the window's
// wording of it, so a key cannot arrive in the header without someone deciding what the window says about it.
const pinnedFactsKeys = 38

func factsTags(t *testing.T) []string {
	t.Helper()
	var out []string
	ty := reflect.TypeOf(Facts{})
	for i := 0; i < ty.NumField(); i++ {
		tag, _, _ := strings.Cut(ty.Field(i).Tag.Get("json"), ",")
		if tag == "" || tag == "-" {
			t.Fatalf("Facts.%s has no json key: every field is a key of the header", ty.Field(i).Name)
		}
		out = append(out, tag)
	}
	return out
}

// TestTheFactsKeyCountIsPinned — Y3's key-count pin.
func TestTheFactsKeyCountIsPinned(t *testing.T) {
	b, err := json.Marshal(FactsOf(docmodel.Report{}, false, 0))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(factsTags(t)) != len(m) {
		t.Fatalf("the struct has %d keys and its JSON %d: a key is omitted or doubled", len(factsTags(t)), len(m))
	}
	if len(m) != pinnedFactsKeys {
		t.Errorf("the facts carry %d keys, pinned at %d: change the pin with the window's words (exportReport) for the key", len(m), pinnedFactsKeys)
	}
}

// TestEveryFormulaOutcomeReachesTheFacts: each counter of D6's table is carried under its own key, and degraded is the
// floor less not-asked. The stimulus is a Report whose every counter holds a different number.
func TestEveryFormulaOutcomeReachesTheFacts(t *testing.T) {
	var rep docmodel.Report
	rv := reflect.ValueOf(&rep.Formulas).Elem()
	for i := 0; i < rv.NumField(); i++ {
		rv.Field(i).SetInt(int64(i + 1))
	}
	if rep.Formulas.NoTool == 0 || rep.Formulas.NoTool == rep.Formulas.Picture {
		t.Fatal("stimulus: the counters do not differ")
	}
	f := FactsOf(rep, false, 0)
	fv := reflect.ValueOf(f)
	for i := 0; i < rv.NumField(); i++ {
		name := rv.Type().Field(i).Name
		key := "Formulas" + name
		if name == "MathML" {
			key = "FormulasMathML"
		}
		got := fv.FieldByName(key)
		if !got.IsValid() {
			t.Errorf("FormulaOutcomes.%s has no Facts.%s", name, key)
			continue
		}
		if got.Int() != rv.Field(i).Int() {
			t.Errorf("Facts.%s = %d, want %d", key, got.Int(), rv.Field(i).Int())
		}
	}
	want := rep.Formulas.Total() - rep.Formulas.MathML - rep.Formulas.Picture - rep.Formulas.NotAsked
	if f.FormulasDegraded != want || want == 0 {
		t.Errorf("FormulasDegraded = %d, want %d (every alt-only cause but not-asked)", f.FormulasDegraded, want)
	}
}

// TestTheFactsAreIntegersAndEnumsOnly holds W3 over the struct: a value is a number, a bool, an enum word or a page list —
// never a string a document could choose.
func TestTheFactsAreIntegersAndEnumsOnly(t *testing.T) {
	typ := reflect.TypeOf(Facts{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		switch f.Type.Kind() {
		case reflect.Int, reflect.Bool:
		case reflect.String:
			if f.Name != "Source" {
				t.Errorf("Facts.%s is a free string: only Source is an enum", f.Name)
			}
		case reflect.Slice:
			if f.Type.Elem().Kind() != reflect.Int && f.Type.Elem() != reflect.TypeOf(PageFlag{}) {
				t.Errorf("Facts.%s is a list of %s", f.Name, f.Type.Elem())
			}
		default:
			t.Errorf("Facts.%s has kind %s", f.Name, f.Type.Kind())
		}
	}
}

// TestFactsAreBuiltByFactsOfAlone — D9's one-conversion census: no non-test file of the repo builds a Facts value or
// assigns a formula key of one outside FactsOf, so a second Report → facts conversion cannot drift from the first.
func TestFactsAreBuiltByFactsOfAlone(t *testing.T) {
	keys := map[string]bool{}
	ty := reflect.TypeOf(Facts{})
	for i := 0; i < ty.NumField(); i++ {
		if strings.HasPrefix(ty.Field(i).Name, "Formulas") {
			keys[ty.Field(i).Name] = true
		}
	}
	var builders, writers []string
	goFiles(t, func(rel string, f *ast.File) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.CompositeLit:
					if isFactsType(v.Type, f.Name.Name) && fn.Name.Name != "FactsOf" {
						builders = append(builders, rel+": "+fn.Name.Name)
					}
				case *ast.AssignStmt:
					for _, l := range v.Lhs {
						if s, ok := l.(*ast.SelectorExpr); ok && keys[s.Sel.Name] && fn.Name.Name != "FactsOf" {
							writers = append(writers, rel+": "+fn.Name.Name+" ."+s.Sel.Name)
						}
					}
				}
				return true
			})
		}
	})
	if len(builders) > 0 {
		t.Errorf("a Facts value is built outside FactsOf: %v", builders)
	}
	if len(writers) > 0 {
		t.Errorf("a formula key of the facts is written outside FactsOf: %v", writers)
	}
}

func isFactsType(e ast.Expr, pkg string) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return pkg == "exportdoc" && v.Name == "Facts"
	case *ast.SelectorExpr:
		x, ok := v.X.(*ast.Ident)
		return ok && x.Name == "exportdoc" && v.Sel.Name == "Facts"
	}
	return false
}

// TestTheWindowWordsEveryKey — D9's header pin: every key of the facts is read inside web/app.js's `exportReport` (an
// absent key reads as 0 there silently, so a key the function never names is a fact the window never says). `source`
// is the one named exemption: it says where the words came from, not something left out.
func TestTheWindowWordsEveryKey(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot, "web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	start := strings.Index(s, "\nfunction exportReport(f")
	if start < 0 {
		t.Fatal("web/app.js has no `function exportReport(f…)`")
	}
	end := strings.Index(s[start:], "\n}\n")
	if end < 0 {
		t.Fatal("exportReport has no end")
	}
	body := s[start : start+end]
	exempt := map[string]bool{"source": false}
	var missing []string
	for _, k := range factsTags(t) {
		if _, ok := exempt[k]; ok {
			exempt[k] = true
			continue
		}
		if !regexp.MustCompile(`\bf\.` + regexp.QuoteMeta(k) + `\b`).MatchString(body) {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("exportReport never reads f.%s", strings.Join(missing, ", f."))
	}
	for k, hit := range exempt {
		if !hit {
			t.Errorf("%s is exempt and is no longer a key; remove the row", k)
		}
	}
}

// reportWrites is every Report field a function writes through `rep.<Field>` (assigned, incremented, or an entry of it
// assigned), read from the source; sums are the ones it adds to (`+=`, `++`) rather than sets.
func reportWrites(t *testing.T, file, fn string) (out, sums map[string]bool) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, sums = map[string]bool{}, map[string]bool{}
	var adding bool
	field := func(e ast.Expr) {
		if ix, ok := e.(*ast.IndexExpr); ok {
			e = ix.X
		}
		if s, ok := e.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == "rep" {
				out[s.Sel.Name] = true
				if adding {
					sums[s.Sel.Name] = true
				}
			}
		}
	}
	found := false
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn {
			continue
		}
		found = true
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				adding = v.Tok == token.ADD_ASSIGN
				for _, l := range v.Lhs {
					field(l)
				}
			case *ast.IncDecStmt:
				adding = true
				field(v.X)
			}
			return true
		})
	}
	if !found {
		t.Fatalf("%s has no func %s", file, fn)
	}
	return out, sums
}

// TestEveryReportFieldIsCountedOrNamed — D7's one-count pin. The presentation's report is the flowing read's: every
// per-page count is summed by `read.CountPage`, which both call, and `Slides` adds to none of those itself (a hand sum
// beside the helper is a double count, or the drift the pin exists to stop; setting one from the writer's own count, as
// DroppedLinks' not-carried, is not a sum). Every other Report field is written by `Slides`
// or named below with why the presentation has no such fact.
func TestEveryReportFieldIsCountedOrNamed(t *testing.T) {
	helper, _ := reportWrites(t, filepath.Join(repoRoot, "internal", "docmodel", "read", "read.go"), "CountPage")
	slides, slideSums := reportWrites(t, "exportdoc.go", "Slides")
	if !helper["CoveredText"] || !helper["Pages"] {
		t.Fatal("stimulus: the census reads nothing CountPage writes")
	}
	notSlides := map[string]string{
		"Tagged":          "the presentation reads no structure tree (ADR-206)",
		"TreeUnread":      "the presentation reads no structure tree (ADR-206)",
		"Layout":          "the flowing read's order refusal; a slide places each paragraph where the page sets it",
		"RunningSetAside": "a tree page's running heads; the presentation reads no tree",
		"TablesAsText":    "the flowing writers' table bound (bound.go); a slide writes each table it places",
	}
	used := map[string]bool{}
	ty := reflect.TypeOf(docmodel.Report{})
	for i := 0; i < ty.NumField(); i++ {
		name := ty.Field(i).Name
		switch {
		case helper[name] && slideSums[name]:
			t.Errorf("Report.%s is summed by read.CountPage AND written by Slides: a hand sum beside the one helper", name)
		case helper[name], slides[name]:
		case notSlides[name] != "":
			used[name] = true
		default:
			t.Errorf("Report.%s is neither summed by read.CountPage, written by Slides, nor named here", name)
		}
	}
	for name := range notSlides {
		if !used[name] {
			t.Errorf("%s is named as no fact of the presentation but is written (or gone); remove the row", name)
		}
	}
}

// TestThePageHelperHasItsTwoCallers: `read.CountPage` is called from `Read` and `Slides` and nowhere else.
func TestThePageHelperHasItsTwoCallers(t *testing.T) {
	var callers []string
	goFiles(t, func(rel string, f *ast.File) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					name := ""
					switch v := c.Fun.(type) {
					case *ast.Ident:
						name = v.Name
					case *ast.SelectorExpr:
						name = v.Sel.Name
					}
					if name == "CountPage" {
						callers = append(callers, fn.Name.Name)
					}
				}
				return true
			})
		}
	})
	sort.Strings(callers)
	if strings.Join(callers, ",") != "Read,Slides" {
		t.Errorf("read.CountPage is called from %v, want Read and Slides", callers)
	}
}

// TestTheWindowKnowsWhichFormatsCarryPictures: the Format line's `one(format, label, ext, pictures)` rows (web/app.js)
// name every format of the table once, each with the table's own Pictures — the window foresees a picture format's
// formulas from it (no pdftocairo: every formula will be text), so a row that disagrees says the wrong thing.
func TestTheWindowKnowsWhichFormatsCarryPictures(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot, "web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`\bone\('(\w+)', '[^']*', '\.\w+', (true|false)\)`).FindAllStringSubmatch(string(src), -1)
	seen := map[string]bool{}
	for _, r := range rows {
		f, ok := Formats[r[1]]
		if !ok {
			t.Errorf("the window offers %q, which the table does not write", r[1])
			continue
		}
		if seen[r[1]] {
			t.Errorf("the window offers %q twice", r[1])
		}
		seen[r[1]] = true
		if (r[2] == "true") != f.Pictures {
			t.Errorf("the window says %s carries pictures = %s; the table says %v", r[1], r[2], f.Pictures)
		}
	}
	if len(seen) != len(Formats) {
		t.Errorf("the window offers %d of the table's %d formats", len(seen), len(Formats))
	}
}

// TestTheWindowKnowsWhichFormatsTakeAnAuthorAndACover: the Save dialog's `EXPORT_TAKES` (web/app.js) shows the Author
// field for exactly the formats the table says have a place for one, and the Cover field for exactly the formats with a
// place for a cover (ADR-250). A field shown for a format that drops it would be text the user typed and lost.
func TestTheWindowKnowsWhichFormatsTakeAnAuthorAndACover(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot, "web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)const EXPORT_TAKES = \{(.*?)\};`).FindSubmatch(src)
	if block == nil {
		t.Fatal("web/app.js has no EXPORT_TAKES table")
	}
	takes := map[string]string{}
	for _, m := range regexp.MustCompile(`(\w+): \[([^\]]*)\]`).FindAllSubmatch(block[1], -1) {
		takes[string(m[1])] = string(m[2])
	}
	if len(takes) == 0 {
		t.Fatal("EXPORT_TAKES names no format")
	}
	for _, name := range Names() {
		f := Formats[name]
		got := takes[name]
		if strings.Contains(got, "'author'") != f.Author {
			t.Errorf("the window shows Author for %s = %v; the table says %v", name, strings.Contains(got, "'author'"), f.Author)
		}
		if strings.Contains(got, "'cover'") != f.Cover {
			t.Errorf("the window shows Cover for %s = %v; the table says %v", name, strings.Contains(got, "'cover'"), f.Cover)
		}
	}
	for name := range takes {
		if _, ok := Formats[name]; !ok {
			t.Errorf("EXPORT_TAKES names %q, which the table does not write", name)
		}
	}
}

// TestThePresentationAsksTheReadersPageAnswers — K2 of the v2.65.0 P02 phase-close review: `Slides` decides "is this page
// a scan" and "did it leave glyphs unread" by asking the flowing read's one answer for each (`read.ScanFigure`,
// `read.ReadWithUnreadGlyphs`), and never reads `NoText` or `Visibility.UnreadGlyphs` itself — its own rule called a
// logo alone a scan, so a document was `no-text` for pptx and written for html.
func TestThePresentationAsksTheReadersPageAnswers(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "exportdoc.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	called, readsOwn := map[string]bool{}, []string{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "Slides" {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := s.X.(*ast.Ident); ok && x.Name == "read" {
				called[s.Sel.Name] = true
			}
			if s.Sel.Name == "NoText" || s.Sel.Name == "UnreadGlyphs" {
				readsOwn = append(readsOwn, s.Sel.Name)
			}
			return true
		})
	}
	for _, want := range []string{"ScanFigure", "ReadWithUnreadGlyphs", "CountPage"} {
		if !called[want] {
			t.Errorf("Slides does not ask read.%s", want)
		}
	}
	if len(readsOwn) > 0 {
		t.Errorf("Slides reads %v itself instead of asking the read's one answer", readsOwn)
	}
}
