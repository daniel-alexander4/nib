# ADR-253 — a formula's picture in the web page and the e-book is sized in ems of its line

**Status:** accepted
**Date:** 2026-12-25
**Extends:** ADR-230 (a formula's picture is cut by one door; "size in pt = PNG pixels × 72/300 × `/UserUnit`").
**Context:** `/pending 1024`. `formulaImg` wrote a formula's width, height and baseline drop in points, as it stood on
the PDF page. A reader who raised the text size saw the words grow and the formulas stay put, and on a screen narrower
than a wide formula the style sheet's `img{max-width:100%;height:auto}` could shrink only its width: the inline height
beat `height:auto` and squashed it.

**Decision.**

1. **The read carries the formula's type size**: `ExportMath.Size` is the size of the line it stands on
   (`textLine.size`, the line's largest run), passed into `exportMath` by both cuts of a line; `FormulaRequest.Size`
   carries it to the crop door, which answers `FormulaCrop.EmPt` = Size × `/UserUnit` (the unit `WidthPt` is in), and
   `applyCrop` sets `docmodel.Math.EmPt` with the picture. The LINE, not the formula's own glyphs: an inline formula made
   only of script-size glyphs (an inline `\frac12`) would otherwise be sized against 7 pt in a 10 pt sentence and drawn
   about 1.4 times too large. Measured on a 12 pt calculus book (7,575 formula pictures), the two readings differ on 12
   (11 → 12 pt); the 58 formulas at 7–8.5 pt are on lines of that size. A display on a line of its own takes its own
   size; a formula in a heading or a footnote takes that line's.
2. **The web page and the e-book write the width and the inline drop in ems of `EmPt`, and no height** (`formulaImg`):
   the style sheet's `height:auto` keeps the picture's own proportion, so `max-width:100%` shrinks a wide one whole.
   A picture with no type size keeps its points, still with no height.
3. **Word, OpenDocument and PowerPoint keep points**: their pages do not reflow with a reader's text size.

**Consequences.** A formula follows the reader's text size and a wide one is no longer squashed. A line holding one
larger glyph than its prose (a drop capital) sizes its formulas against that glyph — declared. Formulas stay PNG with
an opaque white ground: SVG and a dark reading theme are /pending 1034.
