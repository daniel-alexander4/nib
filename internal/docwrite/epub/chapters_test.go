package epub

import (
	"encoding/xml"
	"strconv"
	"strings"
	"testing"

	"nib/internal/docmodel"
	"nib/internal/docwrite/wtest"
)

func hd(l int, t string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.Heading, Level: l, Page: 1, Spans: []docmodel.Span{{Text: t}}}
}
func pa(t string) docmodel.Block {
	return docmodel.Block{Kind: docmodel.Paragraph, Page: 1, Spans: []docmodel.Span{{Text: t}}}
}

// TestABookIsWrittenAsChaptersWithNestedContents (ADR-265): one content document per chapter, in the spine in reading
// order; the navigation document and the NCX both nest by heading level and point each heading into the chapter that
// holds it; and the book passes EPUBCheck.
func TestABookIsWrittenAsChaptersWithNestedContents(t *testing.T) {
	d := docmodel.Document{Meta: docmodel.Meta{Title: "Book", Lang: "en"}, Blocks: []docmodel.Block{
		hd(1, "Book"), pa("front"), hd(2, "One"), pa("one"), hd(3, "One.a"), pa("one a"), hd(2, "Two"), pa("two"), hd(4, "Deep"), pa("deep"), hd(3, "Two.a"), pa("two a")}}
	pkg := write(t, d)
	pkg.WellFormed(t)
	o := readOPF(t, pkg)
	var files []string
	for _, id := range o.spine {
		files = append(files, o.ids[id])
	}
	if got := strings.Join(files, " "); got != "nav.xhtml chapter-1.xhtml chapter-2.xhtml chapter-3.xhtml" {
		t.Errorf("spine = %s", got)
	}
	where := map[string]string{"h-1": "chapter-1.xhtml", "h-2": "chapter-2.xhtml", "h-3": "chapter-2.xhtml", "h-4": "chapter-3.xhtml", "h-5": "chapter-3.xhtml", "h-6": "chapter-3.xhtml"}
	for id, f := range where {
		if !parse(t, pkg.Files["OEBPS/"+f]).ids[id] {
			t.Errorf("%s is not in %s", id, f)
		}
	}
	nav := string(pkg.Files["OEBPS/nav.xhtml"])
	const wantNav = `<ol><li><a href="chapter-1.xhtml#h-1">Book</a><ol><li><a href="chapter-2.xhtml#h-2">One</a><ol><li><a href="chapter-2.xhtml#h-3">One.a</a></li></ol></li>` +
		`<li><a href="chapter-3.xhtml#h-4">Two</a><ol><li><a href="chapter-3.xhtml#h-5">Deep</a></li><li><a href="chapter-3.xhtml#h-6">Two.a</a></li></ol></li></ol></li></ol>`
	if !strings.Contains(nav, wantNav) {
		t.Errorf("nav.xhtml does not nest as the headings do:\n%s", nav)
	}
	if !strings.Contains(string(pkg.Files["OEBPS/content.opf"]), `<spine toc="ncx">`) {
		t.Error("the spine does not name the NCX")
	}
	// The NCX: the same entries, nested the same way, numbered in reading order, under the package's identifier.
	var n struct {
		UID []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"head>meta"`
		Points []point `xml:"navMap>navPoint"`
	}
	if err := xml.Unmarshal(pkg.Files["OEBPS/toc.ncx"], &n); err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(ps []point, depth int)
	walk = func(ps []point, depth int) {
		for _, p := range ps {
			got = append(got, strings.Repeat(">", depth)+p.Order+":"+p.Label+"@"+p.Src.Src)
			walk(p.Kids, depth+1)
		}
	}
	walk(n.Points, 0)
	const wantNCX = "1:Book@chapter-1.xhtml#h-1 >2:One@chapter-2.xhtml#h-2 >>3:One.a@chapter-2.xhtml#h-3 >4:Two@chapter-3.xhtml#h-4 >>5:Deep@chapter-3.xhtml#h-5 >>6:Two.a@chapter-3.xhtml#h-6"
	if strings.Join(got, " ") != wantNCX {
		t.Errorf("toc.ncx = %s\nwant    %s", strings.Join(got, " "), wantNCX)
	}
	uid := ""
	for _, m := range n.UID {
		if m.Name == "dtb:uid" {
			uid = m.Content
		}
	}
	if uid != o.id {
		t.Errorf("the NCX's dtb:uid %q is not the package identifier %q", uid, o.id)
	}
	out := pkg.Raw
	wtest.EpubCheck(t, out)
}

type point struct {
	Order string `xml:"playOrder,attr"`
	Label string `xml:"navLabel>text"`
	Src   struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Kids []point `xml:"navPoint"`
}

func TestIsChapterNamesOnlyAChaptersMember(t *testing.T) {
	for name, want := range map[string]bool{"OEBPS/chapter-1.xhtml": true, "OEBPS/chapter-12.xhtml": true, "OEBPS/chapter-0.xhtml": false,
		"OEBPS/chapter-01.xhtml": false, "OEBPS/chapter-.xhtml": false, "OEBPS/chapter-1.html": false, "chapter-1.xhtml": false, "OEBPS/chapter-x.xhtml": false} {
		if isChapter(name) != want {
			t.Errorf("isChapter(%q) = %v", name, !want)
		}
	}
}

// isChapter says name is a content document's member name, `OEBPS/chapter-N.xhtml` with N from 1.
func isChapter(name string) bool {
	n, ok := strings.CutPrefix(name, "OEBPS/chapter-")
	if n, ok = strings.CutSuffix(n, ".xhtml"); !ok || n == "" || n[0] == '0' {
		return false
	}
	_, err := strconv.ParseUint(n, 10, 31)
	return err == nil
}
