# ADR-245 — a tree is judged over the pages an element crosses, and a table anchored in a paragraph is a table

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-229 (a formula is a kind in the model; `sameWords` compares `proseWords`) and the export read's R8
(a page reads from its tree when the tree's words and the proposal's agree).
**Context:** /pending 1021.

The tree read files an element under the page it begins on (`tree.go`, `e.Page`); the proposal parts a paragraph or a
table at the page break. So an element crossing a break made BOTH pages disagree alone, and both read from the layout:
516 of Psychology 2e's 755 pages, taking 31 of its 40 tagged tables (an unruled table on the proposal path is lines,
ADR-161), its headings, lists and alts with them. Separately, a paragraph-like element was written whole, so a table
anchored in it (FrameMaker: `Table` in a `Span` of a `P`) became one run-on paragraph.

**Decision.**

1. `treePagesOf` (read.go) is the ONE answer to "does this page read from the tree". A page reads from it when its own
   words agree (`takesTree`), or when it is in a run of at most `treeWindowPages` (8) consecutive pages whose tree and
   proposal words agree as a union; a run starts at each page not yet taken and the first window that agrees takes
   all its pages. `Read` and the fidelity corpus's order count both ask it.
2. A page taken in such a run may hold no element of its own; it is not flagged `nothing-read` (`carried`).
3. In the paragraph case of the tree walk, every outermost `Table` below the element whose text has a place in the
   element's (`tablesIn`, through `offsetIn`) is its own block, at its own page; the words either side are paragraphs
   (`textBetween`, cut by `cutOf`'s drop mask, so `spansWith` still finds formulas by source offset). A table with no
   place, or two overlapping, leave the element read whole as before.
4. The window does not relax what agreement means: the union's words must match exactly, so no word is gained or lost.

**Measured.** Psychology 2e: tables written 9 → 35, headings 904 → 979, list items 2,289 → 2,813, tree-incomplete
pages 516 → 47, words 337,439 both. Window 1 / 6 / 8 / 12 took 239 / 685 / 708 / 729 pages; 8 is where the curve
flattens. Over the export corpus's 28 tagged documents words are unchanged (14,431) and only one reads differently: `adobeImplOfPDFSpec.pdf` writes its five tree
tables (the proposal had four ruled grids) and no headings or lists, because its role map sends `_1Head` and
`_Bullet1` to `P` — the document's own statement, already so on its other pages (corpus tree-incomplete pages 14 → 9).

**Declared.** A formula inside an element that crosses the break is paired only with its start page's regions
(`withFormulasAt` reads one page), so one standing past the break reads as `no-region` alt text. Styles are joined by
identical paragraph text (`withStyles`), so a paragraph split by the break keeps no style.
