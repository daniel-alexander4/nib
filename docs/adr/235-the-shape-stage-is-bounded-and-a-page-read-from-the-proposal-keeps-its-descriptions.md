# ADR-235 — the shape stage is bounded and counted, and a page read from the proposal keeps its pictures' descriptions

**Status:** accepted
**Date:** 2026-12-09
**Extends:** ADR-234 (maths drawn as shapes), ADR-231/232 (the facts), ADR-230 (the crop door).
**Context:** PLAN-pdf-maths P05 phase close. The full-repo review of v2.67.0 read the shape-drawn maths stage against
the rest of the export and found five ways it reached past what ADR-234 decided.

**Decision.**

1. **The stage has a budget, and a page past it is counted.** `vectorMathsRuns` held every group against every prose
   run and every growth against every group, with no bound: measured on a synthetic page of small curved fills beside
   prose runs, 2,500 of each took 0.73 s, 10,000 took 11.2 s and 40,000 took 3 min 47 s, finding nothing. It now spends
   `vectorBudget` (20,000,000 comparisons, `clusterBudget`'s shape) and past it reads nothing on the page and answers
   so. Measured after: 0.54 s, 0.89 s and 1.32 s. Never a formula half-grown.
2. **A page the carve-out capped is not read for shapes.** Past `mathRegionCap` a formula is text again and its rules
   no formula's, so the stage would have read its drawn parts as a second formula, counted twice and written half as
   text. Such a page is skipped and counted with the budget's pages.
3. **One count says both, and it is a fact.** `ExportFormulas.VectorBudget` → `Report.ShapePagesUnchecked` →
   `formulaShapePagesUnchecked` (`pinnedFactsKeys` 38): pages where maths drawn as shapes was not looked for. The window
   says "Nib did not look for maths drawn as shapes because the page holds more than it reads". It is the read's own,
   like `formulaRulesUnmatched`, and in no D6 outcome.
4. **A clipped-away path is not maths.** A candidate whose centre lies outside the clip in force is refused, as one
   outside the crop box already was. A path drawn under a later opaque picture or a white box is still not seen —
   `drawnPath` records no paint order; declared.
5. **A formula on a line written unstyled keeps its span.** Where a line's run starts do not reproduce its text the
   line was one plain span, which dropped the formula's `Math`: counted in `formulasVectorMaths`, never cropped, in no
   D6 outcome, and `--strict` passed. `unstyledLine` now cuts such a line run by run; `textRun.exportMath` (mathregion.go) is the one
   conversion of a formula run for both cuts.
6. **A tagged page read from the proposal keeps the picture descriptions the tree can place.** ADR-234 §4 sends a
   tagged page that draws maths as shapes to the proposal, whose pictures had no `/Alt`. `withTreeAlts` gives each
   proposal picture with none the alt of the tree Figure overlapping it most, each lent once; a Figure with no box lends
   nothing. It runs for every tree-incomplete page, not only these. **Its reach is narrow, and that is measured, not
   assumed:** the structure view boxes an element by the TEXT its marked content shows (`structview.go`'s
   `rectByStm`), so a Figure holding only a picture or paths — every Prince formula, and a chart with no label — has
   no box and lends nothing. On those pages the author's description of a real picture is still lost; pairing a tree
   Figure with what it draws by MCID is /pending 1008, widened to carry these.
7. **The window does not say "kept as pictures".** The shape-drawn sentence follows the format's own formula sentences
   ("Of these, N formulas are drawn as shapes in the PDF, with no text to read, so they are described only as
   formulas"), because a format with no pictures, or a machine with no pdftocairo, keeps none.
8. **The instrument scores what the stage makes, and claims only what it ran.** `build/vectormaths.sh` reads formulas in
   table cells, counts a region on a picture's label as false in the verdict, writes a seeded sample of 40 inline
   labels (`sample.tsv`, seed 234) beside `labels.tsv`, prints the unchecked pages per book, refuses a verdict when a
   listed book was not measured (`verdict=error`), and resolves its output folder before refusing one inside the repo.

**Consequences.**

- Re-measured after these changes on the same books as ADR-234: see the P05 phase-close pin in PLAN-pdf-maths.md.
- One false positive still sends a whole tagged page to the proposal (ADR-234 §4); §6 keeps only the descriptions the
  tree can place, and none of its headings or order. Pairing by MCID — formulas and pictures — is /pending 1008.
- Every exported page now keeps every painted path whole (ADR-234's one walk); the memory this costs on a page of
  hundreds of thousands of paths is unmeasured.
