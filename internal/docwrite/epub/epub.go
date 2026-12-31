// Package epub writes the document model as an EPUB 3 package (PLAN-import-export P03.S03, ADR-195): the HTML writer's
// body as well-formed XHTML (`html.XHTMLParts` — the same blocks, escapes and link allowlist as the web page, through the same
// code), cut into one content document per chapter (ADR-265), a navigation document and an NCX built from its headings,
// and the pictures as members.
// The `mimetype` entry is first and stored, so it sits at byte 38 (R8); every text and attribute value goes through
// `xmlw.Esc`; member names are fixed; and the package carries no author, source path, thumbnail, script, or timestamp
// finer than a constant. It imports the model, the zip door, `xmlw` and the HTML writer, and no PDF reader.
package epub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"strconv"
	"strings"

	"nib/internal/docmodel"
	"nib/internal/docwrite/html"
	"nib/internal/docwrite/xmlw"
	"nib/internal/ziputil"
)

const (
	mime = "application/epub+zip"
	hdr  = `<?xml version="1.0" encoding="UTF-8"?>` + "\n"
	// modified is dcterms:modified, which EPUB 3 requires. It is a constant on purpose: a package carries no date of
	// the machine it was made on, and the same model writes the same bytes.
	modified = "2000-01-01T00:00:00Z"
	xhtmlNS  = `xmlns="http://www.w3.org/1999/xhtml"`
	style    = `body{line-height:1.5}table{border-collapse:collapse}td,th{border:1px solid #888;padding:.25em .5em;vertical-align:top}img{max-width:100%;height:auto}` + html.FormulaStyle
)

// Parts is every fixed part name Write can emit; the content documents are `OEBPS/chapter-N.xhtml` (`chapterName`) and
// the pictures `OEBPS/images/img-N.png|jpg`. A test holds the package to them.
var Parts = []string{"mimetype", "META-INF/container.xml", "OEBPS/content.opf", "OEBPS/nav.xhtml", "OEBPS/toc.ncx"}

// chapterName is the k-th content document's name in the package, counted from 1, never derived from the document.
func chapterName(k int) string { return "chapter-" + strconv.Itoa(k) + ".xhtml" }

// identifier is a urn:uuid made from the content, never from the clock or the machine: two exports of one document are
// one publication, and nothing about where it was made can be read from it.
func identifier(title, body string) string {
	h := sha256.Sum256([]byte(title + "\x00" + body))
	x := hex.EncodeToString(h[:16])
	return "urn:uuid:" + x[0:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:32]
}

// entry is one heading as the contents lists name it: its level, its text and where it is.
type entry struct {
	level int
	text  string
	href  string
}

// contents is every heading of the book in order, each pointing into the part that holds it; a book with no heading
// gets its title, pointing at the first part, because a navigation document needs an entry.
func contents(parts []html.Part, title string) []entry {
	var es []entry
	for k, p := range parts {
		for _, h := range p.Heads {
			t := docmodel.OneLine(h.Text)
			if t == "" {
				t = "Section " + strconv.Itoa(len(es)+1)
			}
			es = append(es, entry{level: h.Level, text: t, href: chapterName(k+1) + "#" + h.ID})
		}
	}
	if len(es) == 0 {
		es = []entry{{level: 1, text: title, href: chapterName(1)}}
	}
	return es
}

// navList is the contents as nested ordered lists (EPUB 3 §5.4.2): a deeper heading opens a list inside the item
// before it, however many levels deeper it is, and a shallower one closes back to the list it belongs in; a heading
// between two depths is a sibling at the deeper one, so every list holds items and every item an anchor.
func navList(es []entry) string {
	var b strings.Builder
	var st []int
	for _, e := range es {
		a := `<a href="` + xmlw.Esc(e.href) + `">` + xmlw.Esc(e.text) + `</a>`
		switch {
		case len(st) == 0:
			b.WriteString("<ol><li>" + a)
			st = []int{e.level}
		case e.level > st[len(st)-1]:
			b.WriteString("<ol><li>" + a)
			st = append(st, e.level)
		default:
			b.WriteString("</li>")
			for len(st) > 1 && e.level <= st[len(st)-2] {
				b.WriteString("</ol></li>")
				st = st[:len(st)-1]
			}
			st[len(st)-1] = e.level
			b.WriteString("<li>" + a)
		}
	}
	b.WriteString("</li>")
	for len(st) > 1 {
		b.WriteString("</ol></li>")
		st = st[:len(st)-1]
	}
	b.WriteString("</ol>")
	return b.String()
}

// ncx is the same contents as an EPUB 2 NCX (`toc.ncx`), which reading systems from before EPUB 3 read instead of the
// navigation document: one navPoint per heading, nested as the list nests, in reading order.
func ncx(es []entry, uid, title string) string {
	var b strings.Builder
	var st []int
	depth := 0
	for i, e := range es {
		for len(st) > 0 && e.level <= st[len(st)-1] {
			b.WriteString("</navPoint>")
			st = st[:len(st)-1]
		}
		n := strconv.Itoa(i + 1)
		b.WriteString(`<navPoint id="np-` + n + `" playOrder="` + n + `"><navLabel><text>` + xmlw.Esc(e.text) + `</text></navLabel><content src="` + xmlw.Esc(e.href) + `"/>`)
		st = append(st, e.level)
		depth = max(depth, len(st))
	}
	for range st {
		b.WriteString("</navPoint>")
	}
	return hdr + `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head><meta name="dtb:uid" content="` + xmlw.Esc(uid) +
		`"/><meta name="dtb:depth" content="` + strconv.Itoa(depth) + `"/><meta name="dtb:totalPageCount" content="0"/><meta name="dtb:maxPageNumber" content="0"/></head>` +
		`<docTitle><text>` + xmlw.Esc(title) + `</text></docTitle><navMap>` + b.String() + `</navMap></ncx>` + "\n"
}

// Write is the document as an .epub package, or nil when the model holds nothing to write. The book is cut into
// chapters (ADR-265, `html.XHTMLParts`), one content document each in the spine, and its contents are written twice:
// the navigation document, nested by heading level, and an NCX for older reading systems.
func Write(ctx context.Context, doc docmodel.Document) ([]byte, error) {
	parts, pics, err := html.XHTMLParts(ctx, doc, html.ChapterBytes)
	if err != nil {
		return nil, err
	}
	var all strings.Builder
	for _, p := range parts {
		all.WriteString(p.Body)
	}
	body := all.String()
	// Formulas drawn in the text (ADR-263): `<svg` is markup only the writer makes, every word of the document being
	// escaped. The manifest must say a content document holds SVG, and its references need the xlink prefix.
	drawn := strings.Contains(body, "<svg")
	if len(doc.Blocks) == 0 || !drawn && !hasContent(body, len(pics)) {
		return nil, nil
	}
	title := xmlw.Title(doc.Meta)
	lang := xmlw.LangTag(doc.Meta.Lang)
	dir := ""
	if doc.Meta.Dir == "rtl" {
		dir = ` dir="rtl"`
	}
	uid := identifier(title, body)
	es := contents(parts, title)

	var man, spine strings.Builder
	man.WriteString(`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`)
	var chapters []ziputil.Entry
	for k, p := range parts {
		svgNS, svgProp := "", ""
		if strings.Contains(p.Body, "<svg") {
			svgNS, svgProp = ` xmlns:xlink="http://www.w3.org/1999/xlink"`, ` properties="svg"`
		}
		name, id := chapterName(k+1), "c"+strconv.Itoa(k+1)
		chapters = append(chapters, ziputil.Entry{Name: "OEBPS/" + name, Data: []byte(hdr + `<html ` + xhtmlNS + svgNS + ` lang="` + xmlw.Esc(lang) + `" xml:lang="` +
			xmlw.Esc(lang) + `"` + dir + `><head><meta charset="utf-8"/><title>` + xmlw.Esc(title) + `</title><style>` + style + `</style></head><body>` + "\n" + p.Body + `</body></html>` + "\n")})
		man.WriteString(`<item id="` + id + `" href="` + name + `" media-type="application/xhtml+xml"` + svgProp + `/>`)
		spine.WriteString(`<itemref idref="` + id + `"/>`)
	}

	// A book of more than one heading also shows its contents as a page, first in the reading order, and says so in its
	// landmarks: a reader that builds no menu of its own, and a Kindle, look there. EPUBCheck refuses a landmark to a
	// document outside the spine, so the landmark goes with the page.
	shown, tocMark := len(es) > 1, ""
	if shown {
		tocMark = `<li><a epub:type="toc" href="nav.xhtml#toc">Contents</a></li>`
		spine.Reset()
		spine.WriteString(`<itemref idref="nav"/>`)
		for k := range parts {
			spine.WriteString(`<itemref idref="c` + strconv.Itoa(k+1) + `"/>`)
		}
	}
	nav := hdr + `<html ` + xhtmlNS + ` xmlns:epub="http://www.idpf.org/2007/ops" lang="` + xmlw.Esc(lang) + `" xml:lang="` + xmlw.Esc(lang) + `"` + dir +
		`><head><meta charset="utf-8"/><title>` + xmlw.Esc(title) + `</title></head><body><nav epub:type="toc" id="toc"><h1>Contents</h1>` + navList(es) + `</nav>` +
		`<nav epub:type="landmarks" hidden="hidden"><ol>` + tocMark + `<li><a epub:type="bodymatter" href="` + chapterName(1) +
		`">Start</a></li></ol></nav></body></html>` + "\n"

	var entries []ziputil.Entry
	coverMeta := ""
	if c := doc.Meta.Cover; c != nil {
		// EPUB 3's cover-image property, and the EPUB 2 meta older readers still look for (EPUBCheck accepts both).
		name := "cover." + c.Ext
		man.WriteString(`<item id="cover-image" href="` + name + `" media-type="` + xmlw.MIME(c.Ext) + `" properties="cover-image"/>`)
		entries = append(entries, ziputil.Entry{Name: "OEBPS/" + name, Data: c.Data})
		coverMeta = `<meta name="cover" content="cover-image"/>`
	}
	for i, p := range pics {
		id := "img-" + strconv.Itoa(i+1)
		man.WriteString(`<item id="` + id + `" href="` + xmlw.Esc(p.Name) + `" media-type="` + xmlw.Esc(p.MIME) + `"/>`)
		entries = append(entries, ziputil.Entry{Name: "OEBPS/" + p.Name, Data: p.Data})
	}
	progression := ""
	if doc.Meta.Dir == "rtl" {
		progression = ` page-progression-direction="rtl"`
	}
	opf := hdr + `<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid" xml:lang="` + xmlw.Esc(lang) + `"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` +
		`<dc:identifier id="uid">` + uid + `</dc:identifier><dc:title>` + xmlw.Esc(title) + `</dc:title>` + xmlw.Creator(doc.Meta.Author) + `<dc:language>` + xmlw.Esc(lang) + `</dc:language>` +
		`<meta property="dcterms:modified">` + modified + `</meta>` + coverMeta + `</metadata><manifest>` + man.String() + `</manifest><spine toc="ncx"` + progression + `>` + spine.String() + `</spine></package>` + "\n"
	container := hdr + `<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>` +
		`<rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>` + "\n"

	out := []ziputil.Entry{
		{Name: "mimetype", Data: []byte(mime), Store: true},
		{Name: "META-INF/container.xml", Data: []byte(container)},
		{Name: "OEBPS/content.opf", Data: []byte(opf)},
		{Name: "OEBPS/nav.xhtml", Data: []byte(nav)},
		{Name: "OEBPS/toc.ncx", Data: []byte(ncx(es, uid, title))},
	}
	out = append(out, chapters...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ziputil.Write(append(out, entries...))
}

// hasContent says the body holds a visible character or a picture: a paragraph of one space is markup and nothing to read.
func hasContent(body string, pics int) bool {
	if pics > 0 {
		return true
	}
	d := xml.NewDecoder(strings.NewReader("<r>" + body + "</r>"))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if c, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(c)) != "" {
			return true
		}
	}
}
