package pdfops

import (
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/pdfread"
)

// contentsLink is one link the contents page carries: its boxes in the page map's fractions and the page it opens.
type contentsLink struct {
	boxes []MapRect
	page  int
}

func contentsLinks(t *testing.T, pdf []byte, page int) []contentsLink {
	t.Helper()
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	pageOf := map[int]int{}
	for i := 1; i <= ctx.PageCount; i++ {
		_, ref, _, err := ctx.PageDict(t.Context(), i, false)
		if err != nil || ref == nil {
			t.Fatalf("page %d: %v", i, err)
		}
		pageOf[ref.ObjectNumber.Value()] = i
	}
	pg := pageAt(ctx, nil, page)
	annots, _ := ctx.DereferenceArray(pg.Dict["Annots"])
	var out []contentsLink
	for _, a := range annots {
		d := derefDict(ctx.XRefTable, a)
		if d == nil || nameVal(d, "Subtype") != "Link" {
			continue
		}
		dest, _ := ctx.DereferenceArray(d["Dest"])
		if len(dest) == 0 {
			t.Fatalf("a contents link has no /Dest: %v", d)
		}
		ref, ok := dest[0].(types.IndirectRef)
		if !ok {
			t.Fatalf("a contents link's destination names no page object: %v", dest)
		}
		out = append(out, contentsLink{boxes: linkBoxes(ctx, d, newDisplaySpace(pg)), page: pageOf[ref.ObjectNumber.Value()]})
	}
	return out
}

func centreIn(r MapRect, l contentsLink) bool {
	x, y := (r[0]+r[2])/2, (r[1]+r[3])/2
	for _, b := range l.boxes {
		if x >= b[0] && x <= b[2] && y >= b[1] && y <= b[3] {
			return true
		}
	}
	return false
}

// TestAContentsPageLinksEachLineToItsPage — /pending 402: a bundle's index is one you can click. Every entry's title
// and its page number sit inside exactly one link, and that link opens the page the line names — the NEW page, past
// the inserted contents page. Read through the page map (where the words are drawn) and the link reader's own boxes,
// so a band drawn a line off is red.
func TestAContentsPageLinksEachLineToItsPage(t *testing.T) {
	doc := bookmarked(t, 5, []OutlineItem{
		{Title: "Alpha", Page: 1, Level: 0}, {Title: "Beta", Page: 3, Level: 0}, {Title: "Beta detail", Page: 4, Level: 1}, {Title: "Gamma", Page: 5, Level: 0},
	})
	out, rep, err := InsertContents(doc, ContentsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Linked {
		t.Fatalf("an untagged document's contents page is reported unlinked: %+v", rep)
	}
	links := contentsLinks(t, out, 1)
	if len(links) != 4 {
		t.Fatalf("the contents page carries %d links, want one per entry (4)", len(links))
	}
	m, err := MapPage(out, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"Alpha": 2, "Beta": 4, "Beta detail": 5, "Gamma": 6, "2": 2, "4": 4, "5": 5, "6": 6}
	seen := 0
	for _, run := range m.Text {
		page, ok := want[run.Text]
		if !ok {
			continue
		}
		seen++
		var holds []contentsLink
		for _, l := range links {
			if centreIn(run.Rect, l) {
				holds = append(holds, l)
			}
		}
		if len(holds) != 1 {
			t.Errorf("%q (at %v) is inside %d links, want exactly 1", run.Text, run.Rect, len(holds))
			continue
		}
		if holds[0].page != page {
			t.Errorf("%q links to page %d, want %d", run.Text, holds[0].page, page)
		}
	}
	if seen != len(want) {
		t.Fatalf("the page map read %d of the %d words the test looks for", seen, len(want))
	}
	// The heading is not a link.
	for _, run := range m.Text {
		if run.Text == "Contents" {
			for _, l := range links {
				if centreIn(run.Rect, l) {
					t.Errorf("the heading sits inside a link to page %d", l.page)
				}
			}
		}
	}
}

// A contents page placed after page 1 links its lines past itself, and a line before it stays where it was.
func TestAContentsPageAfterAPageLinksToTheShiftedPages(t *testing.T) {
	doc := bookmarked(t, 3, []OutlineItem{{Title: "One", Page: 1}, {Title: "Three", Page: 3}})
	out, _, err := InsertContents(doc, ContentsOptions{After: 1})
	if err != nil {
		t.Fatal(err)
	}
	links := contentsLinks(t, out, 2)
	if len(links) != 2 || links[0].page != 1 || links[1].page != 4 {
		t.Fatalf("links %+v, want One → 1 and Three → 4", links)
	}
}

// A tagged document's contents page is not linked (a link there must be tagged, which this page does not write), and
// the report says so rather than claim an index it did not make.
func TestATaggedDocumentsContentsPageIsNotLinked(t *testing.T) {
	out, rep, err := InsertContents(taggedFixture(), ContentsOptions{Items: []OutlineItem{{Title: "Heading", Page: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Linked {
		t.Errorf("a tagged document's contents page is reported linked")
	}
	if l := contentsLinks(t, out, 1); len(l) != 0 {
		t.Errorf("a tagged document's contents page carries %d untagged links", len(l))
	}
}
