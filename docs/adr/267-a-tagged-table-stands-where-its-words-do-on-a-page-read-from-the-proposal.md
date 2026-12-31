# ADR-267 — a tagged table stands where its words do on a page read from the proposal

**Status:** accepted
**Date:** 2026-12-31
**Extends:** ADR-245 (a tree is judged over the pages an element crosses), ADR-235 §6 (a proposal page keeps its
pictures' alts). ADR-121 is unchanged: the proposal still finds a table only in a ruled grid.
**Context:** Dan, 2026-12-31: "let's figure out how to fix the tables export." Measured on v2.81.0 over the tagged
documents of the local corpus: 55 tables in their trees, 46 written. Every lost one was on a page read from the
proposal because its words, as a whole, disagreed with its tree (`treePagesOf`), and the proposal, finding no ruled
grid, wrote the rows as paragraphs (ADR-161).

**Decision.**

1. **On a page read from the proposal, each Table of the page's tree takes the place of the run of the proposal's
   paragraphs holding exactly its words** (`withTreeTables`, read.go, beside `withTreeAlts`). A run is consecutive
   paragraphs (no picture, table or running header between), every word of which the table holds, ending when its words
   are all met; formulas are left out of the count, as `sameWords` leaves them.
2. **Exactly, never nearly.** A run short of the table's words, or holding one it lacks, is left as paragraphs: taking
   a near run would print the words outside it twice.
3. **The cells take the page's styles** where a cell's text is a paragraph's (`withStyles`), and **a run holding a
   formula the cells do not take back is left as it is**, so a table never costs a formula.

**Consequences.** Measured after: 50 of 55. Of the five still lost, three have 84-90% of their words in a clean run and
the rest merged into a neighbouring paragraph with other text, one crosses a page break (its words are on two pages,
the tree files it on the first), and one run is three words short. An untagged document's tables are unchanged: only
ruled grids, so a table drawn with horizontal rules alone is still written as paragraphs (about 44 such stretches in
the local corpus), which would supersede ADR-121 for the export and is not decided here.
