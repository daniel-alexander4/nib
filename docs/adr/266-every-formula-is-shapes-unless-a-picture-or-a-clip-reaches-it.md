# ADR-266 — every formula is drawn as shapes unless a picture, a clip or a dash reaches it

**Status:** accepted
**Date:** 2026-12-31
**Supersedes:** ADR-263 §2's "one thing outside the list (a picture, a clip, a group's transparency) refuses the page"
and §3's "a coloured or white ground under the formula" stays the picture. The rest of ADR-263 stands.
**Context:** Dan, 2026-12-31: "for all formulas, let's convert them to svg images." Measured over 19 documents and
52,170 formulas on v2.81.0, 89.1% were shapes, 5,692 PNG, 4 alt-only. Of the PNGs, 3,154 came from a page refused for
an element no formula touched (a photograph placed with a transform, a clipped or masked figure): only 13 of those
formulas lay inside a refused element's box. A further 2,335 sat on a coloured box, 205 more on white or coloured marks,
and the 4 alt-only were over the PNG's pixel cap although shapes need no pixels.

**Decision.**

1. **A picture, or anything drawn through a clip, a mask, a colour filter or part transparency, is read as the box it is
   drawn within**, and refuses only the formulas that box reaches, as a dash already did. Its box is never less than
   what it draws: a clip, a mask and transparency only take away; a picture is its own rectangle through its matrix; a
   filter counts only when the page defines it to draw within its element's own box (cairo writes `0% 0% 100% 100%`),
   else the page is refused. Still refused for the page: a turned group, a pen on a picture or a rectangle, an element,
   attribute or value not on the list. Nothing of the refused element is written; ADR-263 §2's "nothing pdftocairo
   wrote is passed on" holds.
2. **A ground laid first under the whole frame is left out whatever its colour.** The words round the formula lost the
   box when the text was read (the model carries no block colour), so the formula is drawn as they are, in the reader's
   text colour.
3. **A formula with a mark that cannot take the text's colour is written in its own colours** over a white sheet the
   size of its frame, ground kept, ink as drawn (`shapeMark.rgb`): the vector twin of its PNG, which is what it showed
   before. White letters on a blue box, a white box, a green triangle are all this.
4. **The pixel cap is a picture's alone.** A shapes request over `formulaCropPixels` is still cut as shapes; only the
   PNG it would fall back to is over-pixels.

**Consequences.** What stays a PNG: a formula a picture, a clipped or masked figure, a dash or part transparency
reaches; a page whose SVG holds something off the list; a formula past `formulaShapeMarks`; a tool failure. A formula
in its own colours (§3) keeps a white ground in a dark theme, as its PNG did. The outcome is `picture` both ways and the
export's facts do not change, so the count of shapes against PNGs is still read by the corpus probe, not the facts.
