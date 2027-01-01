# ADR-268 — a table ruled across and not down is read for the export

**Status:** accepted
**Date:** 2027-01-01
**Extends:** ADR-121 (a table is proposed from the rules the page draws, regular grids only) — superseded for the
EXPORT alone; the tagging proposer reads what it read before, byte for byte. ADR-161's reading of unruled cells as
paragraphs stands for everything refused here.
**Context:** /pending 1044. Books and papers rule a table over its header, under it and at its foot, and not between
its columns. `ruledGrids` wants rules both ways, so an export wrote each such table as loose paragraphs. The item asked
for a narrow test measured before it was built, and for the export only.

**Decision.**

1. **The test** (`openGrids`, `internal/pdfops/opentable.go`): three or more horizontal rules with the same two ends;
   the text between the first two is the header, of at most three lines; the columns are the gaps of half an em or more
   that no row crosses; every column has at most eight words a line, and the header sets one cell over each column.
2. **The rows.** Where a rule parts the rows, each stretch between two rules is one row and its cells may wrap. Where the
   lines of a stretch are rows of their own, each line is a row reaching two columns or more, three rows at the least with
   the header. Lines are rows of their own when in two columns at once a line ends where the next line's first word would
   still have fitted, or when every line reaches three columns. Neither reading holding, the table is refused.
3. **What refuses it**: text past the sides, turned text, a curve, a picture or a drawn line inside it, an upright
   shorter than the table, a header set in cells over the top rule, the same rules going on into more of the table, an
   overlap with a grid `ruledGrids` reads, and a run that spans two columns and cannot be cut. A formula the maths
   reading joined across two columns (`textRun.mathGap`) or over two rows refuses it too.
4. **One grouping door.** The grids go to `groupRunsAndTables` beside the ruled ones, with the runs inside them cut at the
   columns (`runParts`), from `readPageExportLayout` only. A refused table is paragraphs, as before, every word written.

**Measured.** The test was shaped on 31 papers and 196 local documents, and corrected on 220 unseen documents
(4,480 pages) and then on 300 more (7,583 pages). On the last set its first version found 57 stretches, every one a
table; reading the cells' text, and not the drawing alone, showed 16 of them with cells wrong: thirteen where the
maths reading had joined figures down a column, three on one page where a wrapped line became a row. Both are now
refused, and the 41 left read right, cell by cell. Across the four sets 100 tables are found; in one, a drug
leaflet's, two pairs of rows that no rule parts are each written as one row of two lines. No page lost or gained a character. The slowest page
took under 0.1 s on a loaded machine. Each set corrected the test, so there is no clean held-out figure for its final
form, and **how many tables are missed was not measured**.

**Declared.** Left as paragraphs: a header cell over two columns; a row with one cell where no rule parts the rows; a
header with no rule over it, set on a ground of colour; cells set at different heights in one stretch; a table whose
figures the maths reading took as one formula, across columns or down one (the commonest loss in papers: /pending 1045).
A table carried on from another page whose repeated header the file marks as decoration takes its first row as the header. The first row of a table with no header row is written as
its header, as in a ruled grid. Precision was judged on one reader's eye over local documents, mostly English books,
papers and reports.
