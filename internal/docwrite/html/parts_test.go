package html

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"nib/internal/docmodel"
)

func hb(l int, t string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.Heading, Level: l, Page: 1, Spans: []docmodel.Span{{Text: t}}}
}
func pb(t string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.Paragraph, Page: 1, Spans: []docmodel.Span{{Text: t}}}
}
func lb(depth int, t string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.ListItem, Level: depth, Page: 1, Marker: "1.", Spans: []docmodel.Span{{Text: t}}}
}

// heads is each part's heading texts, joined by "|", the parts by " / ".
func headsOf(parts []Part) string {
	var out []string
	for _, p := range parts {
		var hs []string
		for _, h := range p.Heads {
			hs = append(hs, h.Text)
		}
		out = append(out, strings.Join(hs, "|"))
	}
	return strings.Join(out, " / ")
}

// TestABookIsCutAtItsChapterLevel (ADR-265): the cut is at the shallowest level that repeats, so a title set once
// stays in the front part; front matter before the first chapter is a part of its own; a part that holds only headings
// keeps the next one ("Part One" with its first chapter); and no level repeating cuts nothing.
func TestABookIsCutAtItsChapterLevel(t *testing.T) {
	for name, c := range map[string]struct {
		blocks []docmodel.Block
		level  int
		want   string
	}{
		"title once, chapters at 2": {[]docmodel.Block{hb(1, "Book"), pb("front"), hb(2, "A"), pb("a"), hb(3, "A.1"), pb("a1"), hb(2, "B"), pb("b")}, 2, "Book / A|A.1 / B"},
		"front matter alone":        {[]docmodel.Block{pb("preface"), hb(1, "A"), pb("a"), hb(1, "B"), pb("b")}, 1, " / A / B"},
		"a part title keeps its chapter": {[]docmodel.Block{hb(1, "Part One"), hb(2, "A"), pb("a"), hb(2, "B"), pb("b"), hb(1, "Part Two"), hb(2, "C"), pb("c")}, 1,
			"Part One|A|B / Part Two|C"},
		"a part title set once keeps its chapter": {[]docmodel.Block{hb(1, "Part One"), hb(2, "A"), pb("a"), hb(2, "B"), pb("b")}, 2, "Part One|A / B"},
		"nothing repeats":                         {[]docmodel.Block{hb(1, "Only"), pb("x"), hb(2, "Sub"), pb("y")}, 0, "Only|Sub"},
	} {
		if got := ChapterLevel(c.blocks); got != c.level {
			t.Errorf("%s: ChapterLevel = %d, want %d", name, got, c.level)
		}
		parts, _, err := XHTMLParts(context.Background(), docmodel.Document{Blocks: c.blocks}, ChapterBytes)
		if err != nil {
			t.Fatal(err)
		}
		if got := headsOf(parts); got != c.want {
			t.Errorf("%s: parts = %q, want %q", name, got, c.want)
		}
	}
}

// TestThePartsJoinToTheWholeBody: cut by chapter and by size, the parts' bodies joined are wholeXHTML's body byte for byte —
// so the cut loses, doubles and reorders nothing — and the size cut never falls inside a list or after a heading.
func TestThePartsJoinToTheWholeBody(t *testing.T) {
	var bs []docmodel.Block
	for c := 0; c < 3; c++ {
		bs = append(bs, hb(1, "Chapter"), pb(strings.Repeat("words ", 40)))
		for i := 0; i < 30; i++ {
			bs = append(bs, lb(1+i%2, "item"))
		}
		bs = append(bs, pb("after the list"))
	}
	doc := docmodel.Document{Blocks: bs}
	whole, _, _, err := wholeXHTML(context.Background(), doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, max := range []int{ChapterBytes, 64, 1} {
		parts, _, err := XHTMLParts(context.Background(), doc, max)
		if err != nil {
			t.Fatal(err)
		}
		var joined strings.Builder
		for _, p := range parts {
			joined.WriteString(p.Body)
			if o, c := strings.Count(p.Body, "<ol"), strings.Count(p.Body, "</ol>"); o != c {
				t.Errorf("max %d: a part opens %d lists and closes %d: the cut fell inside one", max, o, c)
			}
		}
		if joined.String() != whole {
			t.Errorf("max %d: the parts joined are not the whole body", max)
		}
		if max == ChapterBytes && len(parts) != 3 {
			t.Errorf("max %d: %d parts, want one per chapter", max, len(parts))
		}
		if max == 1 && len(parts) != 3*3 {
			t.Errorf("max %d: %d parts, want three a chapter (heading with its paragraph, the list, the paragraph after)", max, len(parts))
		}
	}
}

// TestEachPartCarriesTheOutlinesItsOwnFormulasDraw: a `<use>` reaches only into its own document, so a glyph drawn in
// two chapters is defined in both, and a chapter that draws none carries no definitions.
func TestEachPartCarriesTheOutlinesItsOwnFormulasDraw(t *testing.T) {
	m := func(d string) *docmodel.Math {
		return &docmodel.Math{Outcome: docmodel.MathOutcomePicture, EmPt: 10, Shape: &docmodel.FormulaShape{Width: 10, Height: 10, WidthPt: 10, HeightPt: 10,
			Marks: []docmodel.FormulaMark{{Glyph: true, D: d, X: 1, Y: 6, Fill: docmodel.ShapeInk}}}}
	}
	f := func(d string) docmodel.Block {
		return docmodel.Block{Kind: docmodel.Paragraph, Page: 1, Spans: []docmodel.Span{{Text: "x", Math: m(d)}}}
	}
	doc := docmodel.Document{Blocks: []docmodel.Block{hb(1, "A"), f("M0 0L1 1Z"), hb(1, "B"), pb("plain"), hb(1, "C"), f("M0 0L1 1Z"), f("M0 0L2 2Z")}}
	parts, _, err := XHTMLParts(context.Background(), doc, ChapterBytes)
	if err != nil || len(parts) != 3 {
		t.Fatalf("%d parts, %v", len(parts), err)
	}
	for i, want := range []int{1, 0, 2} {
		if got := strings.Count(parts[i].Body, `<path id="nib-g`); got != want {
			t.Errorf("part %d defines %d outlines, want %d:\n%s", i+1, got, want, parts[i].Body)
		}
		for _, use := range strings.Split(parts[i].Body, `xlink:href="#`)[1:] {
			id := use[:strings.IndexByte(use, '"')]
			if !strings.Contains(parts[i].Body, `id="`+id+`"`) {
				t.Errorf("part %d uses %s, which it does not define", i+1, id)
			}
		}
	}
}

func onPage(p int, b docmodel.Block) docmodel.Block { b.Page = p; return b }

// TestABookWithBookmarksIsCutAndListedByThem (ADR-265): the bookmarks decide the parts (their shallowest level with
// two) and the contents (every bookmark, by its own title and depth); each points at the heading on its page its title
// names, else at an anchor ahead of the page's first block; and a bookmark list out of page order is not followed.
func TestABookWithBookmarksIsCutAndListedByThem(t *testing.T) {
	bs := []docmodel.Block{
		onPage(1, pb("title page")),
		onPage(2, hb(3, "1")), onPage(2, hb(3, "Lines")), onPage(2, pb("a line")),
		onPage(3, pb("more lines")), // a page whose bookmark names no heading
		onPage(4, pb("end of one")), onPage(4, hb(5, "Curves")), onPage(4, pb("a curve")),
	}
	doc := docmodel.Document{Blocks: bs, Meta: docmodel.Meta{Outline: []docmodel.OutlineEntry{
		{Title: "Cover", Page: 1, Level: 0}, {Title: "1. Lines", Page: 2, Level: 0}, {Title: "Steep  lines", Page: 3, Level: 1}, {Title: "2. Curves", Page: 4, Level: 0}}}}
	parts, _, err := XHTMLParts(context.Background(), doc, ChapterBytes)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, p := range parts {
		for _, h := range p.Heads {
			got = append(got, strconv.Itoa(i+1)+":"+strconv.Itoa(h.Level)+":"+h.Text+"#"+h.ID)
		}
		for _, h := range p.Heads {
			if !strings.Contains(p.Body, `id="`+h.ID+`"`) {
				t.Errorf("part %d names %s, which it does not hold", i+1, h.ID)
			}
		}
	}
	const want = "1:1:Cover#p-1 2:1:1. Lines#h-1 2:2:Steep lines#p-3 3:1:2. Curves#h-3"
	if strings.Join(got, " ") != want {
		t.Errorf("contents = %s\nwant       %s", strings.Join(got, " "), want)
	}
	// "end of one" is on Curves' page but before its heading: it stays with the chapter it ends.
	if !strings.Contains(parts[1].Body, "end of one") {
		t.Error("the part cut at the heading, not at the page, should keep the page's earlier block")
	}
	doc.Meta.Outline[2].Page = 5
	doc.Meta.Outline[3].Page = 4
	if _, ok := outlinePlan(doc); ok {
		t.Error("a bookmark list out of page order was followed")
	}
	doc.Meta.Outline = doc.Meta.Outline[:1]
	if _, ok := outlinePlan(doc); ok {
		t.Error("a single bookmark was followed")
	}
}
