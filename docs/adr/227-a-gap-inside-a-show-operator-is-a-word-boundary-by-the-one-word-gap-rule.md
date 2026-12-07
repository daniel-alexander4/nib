# ADR-227 — a gap inside a show operator parts two words by the one word-gap rule, and the window reads that rule

**Status:** accepted
**Date:** 2026-12-07
**Extends:** ADR-088 (the page map is the one door for what a page prints), ADR-090/095 (the window's search reads the
map), ADR-155 (reflow keeps breaks it has no bearing on), ADR-009.
**Context:** `PLAN-pdf-maths.md` P01.S01, D4. pdfTeX sets a whole line as ONE `TJ` and writes each word space as a
negative adjustment, never as a space glyph. `separatesWords` (`reflow.go`) already parted two RUNS at a gap wider than
`wordGapEm` (0.15 em), but a gap inside one run was invisible: the map read "Sandispouredontoasurfaceat15cm", reflow
saw one word a line, and the search could not find "is poured". The window kept its own copy of the threshold
(`WORD_GAP = 0.15`) measured against the SMALLER of two runs' sizes, where Go measured the larger.

**Decision.**

1. **`separatesWords` is the one rule, inside a run as between runs.** In `show()` the adjustments accumulated since the
   last glyph (`pendingKern`), times the text matrix's scale, against `run.size` (both in user space, `Tz` already in the
   adjustment) — so `Tf 1` with the size in `Tm` (dvipdfmx) and `Tz` under a scaled `Tm` measure as `Tf 10` does. A
   boundary is a `' '` in the run's text and `runGlyph.wordBefore` on the glyph after it; a glyph's own text never holds
   it (reflow re-sets glyphs by their codes). No space is written beside one already drawn (`\pdfinterwordspaceon`). The boundary stands before a glyph whatever it
   reads as (one with no text still begins the next word); none is written ahead of a run's first text.
2. **The map carries it in `chars`**: the space goes on the glyph BEFORE the gap, whose cell the gap already is, so
   `chars` stays one entry a glyph, `cuts` one more, and `chars` joined is `text`.
3. **Reflow ends a word at `wordBefore`**, the kern ahead of it being the paragraph's space; `kernDraws` does not count a
   word boundary as a kern pair.
4. **The window reads the threshold from the map** (`PageMap.WordGapEm`, `map.wordGapEm`) and measures against the
   LARGER run, as Go does. `detect.js` keeps no word-gap constant (`TestTheSearchKeepsNoGapConstantOfItsOwn`); `WRAP_GAP`
   (where a stretch may wrap) and `GAP_MIN_W` (field detection) are other rules, exempt by name.

**Measured.** The committed TeX fixtures read every one of their 88 prose words, in both builds
(`TestTeXProseReadsAsSpacedWords`); the seven named mutation cases are in `TestAGapInsideARunIsAWordBoundary`.

**Declared.** A producer that spaces words by moving the text position (`Td` between words) was already two runs and is
unchanged. A justified line whose stretch puts an adjustment past 0.15 em INSIDE a word would part it; pdfTeX never
stretches within a word, and the corpus measurement in P01.S01's ledger is the check.
