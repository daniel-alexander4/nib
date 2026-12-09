# ADR-234 — maths drawn as shapes is a picture in its sentence, found from the paths no formula took

**Status:** accepted
**Date:** 2026-12-09
**Extends:** ADR-228 (the carve-out: consumed once), ADR-230 (the crop door), ADR-231/232 (the facts), ADR-125/224 (the
one path grouping). **Supersedes in part:** ADR-224's "census at two callers" (now three), and PLAN-pdf-maths D11's
external-pass pin on the join key (a span) and on a second content walk.
**Context:** PLAN-pdf-maths P05.S01, D11. Books made by Prince with MathJax draw inline maths as path fills: there is no
glyph to read, so the export dropped every such formula from its sentence and said nothing.

**Decision.**

1. **The export reads its page in ONE walk that keeps pieces and whole paths** (`readPageExportShapes`), and every piece
   names the path it was cut from (`pageShape.path`, set at the paint operator). A span is no key, because a form drawn
   twice repeats it. A second walk would charge every form twice against the export's one walk budget. The proposer's
   reader is unchanged (`TestTheProposerDoesNotSeeTheCarveOut`).
2. **Consumed once.** The carve-out answers the paths its rules were cut from (`mathCarve.consumedPaths`). The stage
   reads no such path, and no path that stands inside a formula's box.
3. **The stage** (`vectorMathsRuns`, grouping.go, the grouping door) takes the paths a reader sees and no formula
   took: filled, not white-filled, not in OFF content, not an artifact, not patterned, centred on the crop box. It
   groups them through `groupDrawnPaths`, its third caller, as an UNTAGGED page's would be: their marked content is
   cleared first, so a tagged book's tags do not draw its formulas' edges (they are the instrument's labels). A group
   can begin a formula when:
   - it stands on the band of a prose line a reader sees (`upright`, the carve-out's own test: no artifact, turned,
     vertical, reversed or invisible run);
   - it is no taller than 2.5 of that line's ems, holds no prose, and no stroked straight line crosses it (an axis
     through a graph's point, `vectorStrokeThin`);
   - it lies within 1.5 ems of a prose run.

   The formula then grows along the line within the reach (0.6 em, the carve-out's), and takes parts above and below
   (a fraction, a script). It never grows across prose. It is kept only when its paths hold at least `vectorMinOps` (8)
   construction operators, one of them curved: an underline, a rule, a check box, a redaction and a bullet's disc are
   drawn with fewer. Each formula is one synthetic run with `FormulaUnreadable` as its text and `vector` set
   (`ExportMath.Vector`), so lines, spans, the side table and the crop door carry it unchanged. It is never counted
   `Unreadable`.
4. **A page that draws maths as shapes is read from the proposal, not the tree.** Prince tags each such formula as a
   `Figure` that draws no glyph, so the structure view gives it no box (18,916 of 18,940 Figures on calc-ex30's tree).
   Taking the tree wrote a "picture not read" placeholder apart from the paragraph, and the formula the facts said was
   kept was not written: 397 of 1,039 on calc-ex30 before this. The page is flagged `tree-incomplete`, which is what it
   is. Pairing the Figure's spoken `/Alt` to its region by marked content is the better reading and is not built (/pending 1008).
5. **Counted.** `ExportFormulas.VectorMaths` → `Report.VectorFormulas` → the fact `formulasVectorMaths`
   (`pinnedFactsKeys` 37). Like `formulasOverCap` it is the read's own, the same for every format, and not in
   `formulasDegraded`. Each such formula is also in D6's counts by the outcome its format gave it.
6. **Measured against the document's own tags, not by hand** (`build/vectormaths.sh`, in no tier). Prince tags every
   formula as a `Figure` whose `/Alt` speaks it. A label is the union box of the paths under that Figure's MCIDs. A
   label is inline when it covers half the body (baseline to x-height) of a prose line within reach, a list item's
   number included: the instrument's own test, not the stage's band. A label is a picture when its alt describes one.
   A seeded 40 were checked by a second reader against the drawn page: every box held its expression whole and every
   reading matched. The inline/display call disagreed on 7, of which 6 were a numbered exercise that is only a formula
   (inline here, because the number is text on its line).

**Consequences.**

- Measured 2026-12-09, against the floor written before the code (recall ≥ 0.90, false positives ≤ 5%):

  | Book | Inline recall | False positives |
  |---|---|---|
  | calc-ex30 (30 pages) | 1,002 of 1,021 (0.981) | 0 of 1,032 |
  | the whole calculus book (769 pages) | 14,341 of 15,395 (0.932) | 0 of 15,647 |
  | the whole psychology book (755 pages, control) | — | 0 regions |

- Written, not only counted: calc-ex30 to EPUB writes 1,032 formula pictures for 1,032 counted, no placeholder, and
  EPUBCheck 5.4.0 reports 0 errors and 0 warnings (and 0/0 on the 769-page book).
- On TeX sources, whose maths is glyphs, the stage finds 135 regions on one precalculus book of 1,094 pages and none on
  the other 73 sources. A seeded sample of 14 were all a graph's point or dotted line beside a tick label, inside a
  pgf figure the export does not keep. Declared: a figure's filled points beside its own labels.
- Cost, median of three (`ExportReadWith`): calc-ex30 3.11 s → 3.17 s (+2%); the 769-page book 9.70 s → 10.78 s
  (+11%), the one walk keeping paths included.
- Display maths drawn as shapes stands on no prose line and is not found: 114 of 2,840 on the calculus book, reported
  and not judged. That is declared, and it is the next gap.
- The labels are only as good as the book's tags. A book that draws maths as shapes and does not tag it cannot be
  scored. The rules were tuned on no book: the first run on calc-ex30 is the number above.
