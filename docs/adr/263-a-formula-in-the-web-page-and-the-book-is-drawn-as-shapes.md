# ADR-263 — a formula in the web page and the e-book is drawn as shapes, in the reader's own text colour

**Status:** accepted
**Date:** 2026-12-30
**Extends:** ADR-230 (one door cuts a formula's picture), ADR-253 (sized in ems of its line).
**Context:** `/pending 1034`; Dan decided on 2026-12-12 that formula pictures become SVG and lose their white ground in
a dark reading theme. Two measurements shaped it. `currentColor` reaches an SVG only when it is INLINE in the page: an
`<img>` of the same SVG is a document of its own and stays black. And one `pdftocairo` process a formula is about 50
minutes for the largest corpus book, against 3 minutes for the pictures.

**Decision.**

1. **A page is written once as SVG and its formulas are cut in memory** (`internal/pdfops/formulashape.go`), behind the
   same door, gate slot, deadline and budgets as a picture (`CropFormulas`, `FormulaRequest.Shape`). The frame is the
   picture's own pixel rectangle, so a formula stands at the same size and depth either way.
2. **Nothing `pdftocairo` wrote is passed on.** Its output describes a stranger's document. The page is read into
   numbers through a list of the elements, attributes and path commands cairo writes for letters, fills and lines; one
   thing outside the list (a picture, a clip, a group's transparency) refuses the page. A dashed or part-transparent
   path is where it says it is, so it refuses only the formulas it touches. Nib writes its own SVG from the
   numbers.
3. **What cannot be shapes stays the picture**, formula by formula: a refused page, and a coloured or white ground under the formula, because black letters on yellow
   would become white letters on yellow. The outcome is `picture` both ways and the export's facts do not change.
4. **Ink is `currentColor`.** A colour whose brightest channel is at or under 20% is ink, so process black follows the
   theme too; any other colour is kept.
5. **Each glyph's outline is written once for the document** and referred to. Written inside each formula, the
   outlines would put tens of megabytes of repeated paths in the one content document of a large book.
6. **Only html and epub ask** (`exportdoc.Format.Shapes`). Word, OpenDocument and PowerPoint keep the PNG. The alt text
   is the svg's `aria-label`, with `role="img"`; the EPUB manifest declares `properties="svg"`.

**Consequences.** A formula that falls back keeps its white ground in a dark theme. How e-reader devices draw inline SVG
with shared outlines is not measured: EPUBCheck passes, and a device is an external check. A PNG cannot be made
transparent instead: black ink with no ground is invisible on a dark page.
