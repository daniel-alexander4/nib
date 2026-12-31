# ADR-265 — an e-book is cut into chapters, and its contents follow the bookmarks

**Status:** accepted
**Date:** 2026-12-31
**Supersedes:** ADR-195's "one reflowable content document" and its flat navigation document, only.
**Context:** Dan, 2026-12-31: "let's break content into chapters. Do ebooks support a table of contents?" One content
document is the whole book: whitman-calculus.pdf's is 12 MB, and older reading systems (Adobe's RMSDK, early Kindle
conversion) refuse or slow on a content document much past 300 KB. The navigation document listed every heading flat.
Measured on that book first: its headings make a poor list (the printed contents page and a tax table's captions come
through as headings), while its bookmarks are the book's chapters and sections (88 entries, two levels); Stitz-Zeager
(218) and Psychology 2e (237) are the same.

**Decision.**

1. **One content document per chapter**, `OEBPS/chapter-N.xhtml` from 1, in the spine in reading order
   (`html.XHTMLParts`). Joined, the parts' bodies are the one body `html.XHTML` writes, less the glyph outlines and the
   anchors, byte for byte: a run of list items is cut as one unit and every other block already closes the lists before
   it (`TestThePartsJoinToTheWholeBody`).
2. **The bookmarks decide where a chapter begins, when they can be followed** (`outlinePlan`): a part begins at each
   bookmark of the shallowest level that has two. They cannot be followed when there are fewer than two, no level has
   two, or a page goes backwards (a bookmark list out of page order is not a reading order). A bookmark points at the
   heading on its page that its title names (`names`: one holds the other, without case or spaces), else at an anchor
   `p-N` written ahead of the page's first block. `pdfops.Outline` is read in `read.Read` onto `docmodel.Meta.Outline`;
   an outline that does not read is one with none.
3. **Otherwise the headings decide** (`headingPlan`): a part begins at each heading at or above `ChapterLevel`, the
   shallowest level that occurs twice, so a title set once above the chapters cuts nothing; a part holding only headings
   keeps the next ("Part One" with its first chapter). No level repeating cuts by size alone.
4. **A part also ends past `ChapterBytes` (256 KiB)** at the next block that neither continues a list nor follows a
   heading, counting the glyph outlines it will carry. A part may run past the figure by the block that crossed it.
5. **Each part carries the glyph outlines its own formulas draw** (ADR-263 §5, per document now): a `<use>` reaches only
   into its own document in the reading systems that matter.
6. **The contents are written twice, nested**: the navigation document (`navList`; a deeper entry opens a list inside the
   item before it however many levels deeper, a shallower one closes back to its own) and an EPUB 2 NCX (`toc.ncx`,
   `spine toc="ncx"`) for reading systems from before EPUB 3. With more than one entry the navigation document is also a
   page, first in the spine, and the landmarks name it; EPUBCheck refuses a landmark into a document outside the spine.

**Consequences.** Heading ids stay `h-N` over the whole book and pictures `images/img-N`, so no member name derives from
the document. The bookmarks' titles are the PDF's text, cleaned by `docmodel.OneLine` and escaped as every package value
is. A book whose bookmarks name pages that hold no written block lists only the ones that land. The web page, Word and
OpenDocument are unchanged: they read the outline from the model and do not use it.
