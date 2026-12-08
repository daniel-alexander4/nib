# ADR-228 — mathematics is carved out of the export reading at glyphs, seeded by maths faces only, and handed to the one grouping door as one run a formula

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-009 (one door per rule), ADR-088 (the page map's fractions of the displayed page), ADR-155 and
ADR-161 (`grouping.go` is where lines and paragraphs are read), ADR-227 (the word gap inside a run).
**Context:** `PLAN-pdf-maths.md` P02.S01, D5 with its pins (proposer, cost and spoofing, maths faces only, a bound per
page, grill pin A2, build pins A7 and A8); grill `memory/grills/2026-12-07-p02s01-maths-carve-out.md`. Before this, a
TeX formula reached the flowing exports as scattered fragments: its letters, operators and scripts were separate runs
that `groupRunsAndTables` joined into the prose lines around them, and a display's pieces into the paragraph before it.
`pdffonts` on `Hello $x = 2\sin y$` lists CMR10 and CMMI10 only: the `=`, the `2` and `sin` are set in the PROSE face,
and pdfTeX keeps one run while the font holds, so a formula's text-face parts share a run with the prose beside it
(4 of the fixture's 8 formulas).

**Decision.**

1. **Only the export reading carves.** `readPageExportLayout` calls `carveMaths` between the visible runs and the
   grouping (`internal/pdfops/grouping.go:166`, its one caller) and subtracts the glyphs regions consumed from
   `UnreadGlyphs` (`:167`). `readPageTableLayout` (`grouping.go:138`), which feeds the tag proposer, and reflow's own
   readings do not see it. The proposer is untouched on purpose: carving there would drop maths from proposals and risk
   its text being artifacted at commit. `formulaRole` is set only on the export reader's paragraphs
   (`proposer.go:187-192`). Held by `TestTheProposerDoesNotSeeTheCarveOut`: the proposal for `unicode.pdf` p1 is
   byte-identical (sha256 `dbc4293b…49d4`, 7,389 bytes) before and after.
2. **Seeds are maths faces only** — one table, `mathFaceRows` (`mathregion.go:53`), matched after the subset tag by
   `mathFaceOf` (`:92`): CMMI/CMMIB, CMSY/CMBSY, CMEX, MSAM, MSBM, the Euler faces, RSFS, Latin Modern's three Type 1
   maths faces, the OpenType MATH fonts (Latin Modern Math, STIX, XITS, Cambria Math, MathJax, TeX Gyre *Math),
   mathptmx's slanted Symbol, tx/px and esint. Keyed by family the table would carve out all prose (CMR10 sets `=`);
   each row carries its provenance. Spoofing is declared: a document naming its text face as a maths face makes its own
   text formulas, counted as regions, so not silent.
3. **The cut is at glyphs.** A run a region needs is cut at glyph boundaries (`runParts`, `mathregion.go:1412`); a run
   whose glyphs do not rebuild its text (`glyphsRebuild`, `:314`) is kept whole and counted `Unsplittable`.
4. **The reach is a token rule.** From a seed a region takes digits, operator/relation/bracket symbols, one list of
   operator names (`mathOperatorNames`), scripts and a script's base (set solid against its script: a word space before a leading script
   is prose, K7), across at most `mathReachEm` 0.6 em
   (`:133`), and stops at any other word (`grow`, `:622`). It never reaches across a comma or full stop set in the prose
   face with a word space after it (`sentencePunctBetween`, wave A2): TeX takes a formula's own `,` and `.` from the maths
   italic face (\mathcode "613B, "613A), so a prose-face one is the sentence's and `$a$, $b$` stays two formulas. The
   operator names are LaTeX's `\log` family and the upright names papers set for real and imaginary part, trace,
   diagonal, sign, support, error function, variance and covariance (`Re Im Tr tr diag sgn supp erf Var Cov`) — no name
   that is also an English word, because the reach spans a word space. A one-letter word set solid (`setSolid`: no word gap by ADR-227's
   `separatesWords`, 0.15 em — review wave A K8 retired `mathSolidEm` 0.1 em) against a seed or an opening bracket
   opens the formula (`opensFormula`, `:678`); a colon solid against `=` is the formula's
   (`colonEquals`, `:706`); a symbol after a script on the base's line is reached from the script (`afterScript`, `:699`).
   Fraction and radical bars are matched to the glyphs over and under them (ONE predicate set, `overBar`/`underBar`/
   `rootOf`, shared with the linear text, K6) and consumed once. A rule is a fraction's bar only where it is drawn as
   one (`barFits`, K3): no wider than the wider part by `mathReachEm` at each end, each part one piece across (no gap
   past the reach unless a glyph on that side stands over it — a numerator's √), and neither part going on past the bar
   as text no region holds on its own baseline; an `\hline` or an underline joins no lines. Matching looks at no more
   than `mathRuleBudget` 50,000,000 glyphs a page across all its passes (K5; past it no further rule is matched and the
   rules left are counted `RuleBudget`). Extensible-bracket pieces stacked in a column are one delimiter (`stackedPieces`, `:600`). A line of
   regions with no prose word between them is one formula (`joinLines`). A line (`lineAround`) never runs across a
   gutter the page's runs show (ADR-155's `guttersOf` over the runs before the carve-out, `pageGutters.across`: a gap
   wider than `gutterGapEm` holding a gutter edge with a clear band; K1), and never out of its ruled cell: a glyph belongs
   to the cell of a regular ruled grid (`ruledGrids`, ADR-121's reader) that holds its centre (`cellOf`), and neither a
   line nor a stack of displays (`mergeDisplays`) joins two cells (wave A2) — TeX sets a formula inside one cell.
5. **A display is judged by its line's span (A7 as amended by A8).** For every region's line, the span from the first
   to the last glyph any region on it holds is asked `besideIsClosing` (`spanDisplayLines`, `:962`; `:1009`): where
   nothing beside the span within the join gap is other than closing punctuation or an equation number, every atom in
   the span — `\text` words such as "for", "and", "if" between `\quad`s included — belongs to one display formula,
   provided the glyphs inside it that no region holds are a display's text (K2): each set apart by `mathQuadEm` 0.8 em on
   both sides (a `\quad` is 1 em; the widest word space pdfTeX sets at \tolerance 200 is 0.54 em), OR the span is inset
   by more than an em on both sides from the lines of two words or more within `mathTextNearEm` 6 em above and below
   it (`insetFromItsText`: TeX centres a display; a paragraph's line runs from one margin or to the other). "f is
   continuous on g." at a paragraph's margin stays prose with two inline formulas.
   Words outside the span, and every inline formula, keep the token rule. `displays` — once, after the spans (K10) —
   and `mergeDisplays` then settle each region's kind.
6. **What is released.** A region that is one text symbol (`textSymbols`, `:585`: bullets, daggers, §, ¶, ©, the QED
   boxes), or whose every glyph is a delimiter (`onlyDelimiters`, `:1109` — a code listing's `{ } \ |` set in CMSY), or
   one glyph alone that does not decode (`unreadGlyphAlone`, `:1092`), is released and stays text or an unread glyph;
   a region holding a rule is kept either way (`dropLoneTextSymbols`, `:1071`).
7. **One synthetic run per region, through the one grouping door.** `rebuild` (`:1322`) hands each region to
   `groupRunsAndTables` as ONE `textRun` carrying `math`, `display` and `mathBox` (`textrun.go`), its text the ONE
   linear text (`formulaLinearText`, `:1473`, one caller by census): reading order, `^`/`_` for raised and lowered marks
   (parenthesised past one character), `(a)/(b)` for a bar with glyphs over and under. A region with no readable glyph
   is said in `FormulaUnreadable` (`:129`) and counted `Unreadable`. `breaksBefore` parts a display line from the lines
   either side (`grouping.go:1286`, `displayLine` `:1310`), so a display is a paragraph of its own and the text after
   it is not joined into it. `mathregion.go` cuts and hands back; it groups nothing, and is a named exemption in
   `TestOnlyTheGroupingDoorReadsRuns` for that reason.
8. **A bound per page.** `mathRegionCap` = max(256, 4 × 78) = **312** (`:149`): 78 is the most regions any corpus page
   produced (arXiv 2506.05492), the fixture 8, Stitz–Zeager pp. 300–302 at most 40. Past it the rest stay text, counted
   `OverBound` — applied in page order (top to bottom, then left; not a column's reading order) before any line is
   joined, so no later phase works over more than 312 regions (K4); their glyphs are never taken again. Every count is on `ExportPage.Formulas` (`ExportFormulas`, `:157`: Inline, Display, OverBound,
   RuleBudget, Unsplittable, Unreadable); a page with an `Unreadable` region is flagged unread by `read.Read`.

**The instrument.** `build/mathcorpus.sh` → `TestMathCorpus` scores the carve-out on real arXiv TeX sources from a local
list (`~/nib/math-corpus.txt`), never committed: formulas located by SyncTeX (an inline formula by its math-on and
math-off nodes, a display by its ink — the `pdftotext -bbox` words in SyncTeX's box for its lines, number included),
recall `whole` and `start-only`, false positives of judged regions, a region `synctex edit` sends to a formula the
instrument could not place counted UNJUDGED. It builds with `cm-super` and `lm` from a pinned TeX tree of its own
(`--fetch-tex`). Verdict `go` needs ≥ 300 located formulas from ≥ 3 sources, `whole` ≥ 0.89 and false positives
≤ 5% (PLAN-pdf-maths.md build pin A9 moved them from 0.95 / 2% with the measurement: 986/1098 whole, 52/1124 false
positives on five sources, the remaining misses explained by class); NOT RUN (a tool missing, by name) and the third verdict exit non-zero. It is in no tier
(`TestTheMathsCorpusInstrumentIsInNoTier`).

**Measured (2026-12-08).** Fixtures: `unicode.pdf`, `builtin.pdf` and `lmodern.pdf` p1 give exactly expected.json's 8
regions (7 inline, 1 display), no maths-face glyph outside one, no prose word inside one
(`TestTheFixtureFormulasAreFoundExactly`). Corpus, four CC BY 4.0 sources: whole **877/897 (0.978)**, start-only
28/28, false positives **17/875 judged (0.019)**, 56 unjudged — verdict **go**. Its path: first run 692/897 with 536
false positives; display oracle fixed and rules R1–R3 0.905/0.087; the TeX tree 0.959/0.083; A8 0.978/0.019. Carve-out
time a page (median of 15): fixture 1.74 ms, Stitz–Zeager p302 7.42 ms, against ceilings of 4.8 ms and 288 ms (25% of
that page's export read). On the 196-document export-fidelity list (mostly not TeX) four documents hold regions;
completeness 0.9925 and UNEXPLAINEDLOSS 0 unchanged.

**Review wave A (2026-12-08)** re-measured on five sources, the fifth two-column REVTeX (wave C's stricter instrument:
exact unjudged window, inline prose reach): before 884/1048 (0.844), false positives 89/1072 (0.083); after K1 (gutter)
888/86; K2 (quad or inset) 894/104; K3 (bar fits) 893/105; K7 (solid base) 905/105 — verdict **no-go**. The 98 inline
misses wave C's prose-reach test added are all the carve-out's own over-capture (none is a pdftotext word straddling a
formula's edge). Carve-out time: fixture p1 1.21 ms, Stitz–Zeager p302 4.87 ms; a synthetic page of 12,000 glyphs and
4,000 seeds 682 → 71 ms (regions indexed by root, the cap before the joins, K4).

**Review wave A2 (2026-12-08)**, same five sources: the table's cells (`cellOf`, ruled grids) and the sentence's comma
(`sentencePunctBetween`) 905 → 952 whole, false positives 105 unchanged; the upright operator names 952 → 956, false
positives 105 → 91 — final **956/1048 (0.912), 91/1124 judged (0.081)**, verdict **no-go**. A line join that counted
a glyph past the cap as taken ran forever (`takeable`, fixed). Of the 91 false positives, 59 are regions over a formula
the instrument could not locate (a moving argument: a sectioning title, a caption, `\textbf`, a bibliography entry)
that SyncTeX sends to the line where TeX finished reading the argument, 1-3 lines after the formula — the exact window
(review wave C, I3) no longer excuses them; that is the instrument's to settle, not this carve-out's.

**Review wave B and the instrument (2026-12-08)**, same five sources, the instrument now locating formulas in moving
arguments (sections, captions, footnotes, `\thanks`, `\item[..]`) and finding an inline formula's ends from the
`.synctex.gz` maths nodes: **986/1098 whole (0.898)**, start-only 38/39, **52/1124 judged false positives (0.046)**,
unjudged 11/1135, unlocated 46/1183; EPUBCheck 0 errors on all five. The 50 newly located heading and caption formulas
are the weak class (21 missed). PLAN-pdf-maths.md build pin A9 moved the floor to whole ≥ 0.89 and false positives
≤ 5% on this measurement: verdict **go**. The go/no-go for the feature stays D10's, at P03. Carve-out time after the
waves (median of 15, load 6): fixture p1 1.89 ms (ceiling 4.8), Stitz–Zeager p302 7.96 ms (288), p301 14.7 ms.

**Declared.**
- A table of formulas whose cells are NOT a regular ruled grid (booktabs rules only, a merged cell) is still read as
  stacked displays; only a ruled grid parts its cells (wave A2).
- Two formulas parted by a prose word that is a unit (`$0.8$ nm$^{-1}$`, `$20$ nm $<a<$`) are joined: the unit is the
  base of the second's script, set solid against it, which is what a base is.
- A bracket of the sentence set solid against a formula (`(see $X_1$)`) is taken by the reach: TeX sets a formula's
  `(` `)` in the roman face too. Releasing an unpaired end bracket was measured and refused (wave A2: +2 whole, +1 false
  positive; with the partner required on the line, no change).
- A display row ending in words of its own (`, \text{and}`) is not a display when its words stand at word spaces and
  the row is flush with nothing: taking a whole line centred in its column was measured and refused (wave A2: whole
  956 → 947 — paragraph lines and table rows are centred by accident of length).
- A display set flush with its column (no inset) whose text words stand at word spaces is split at them (K2).
- A formula with no maths-face glyph is prose: mathptmx sets `N^2`, `2N` in Times Italic (2 corpus misses); a Type 3
  maths face is not seeded (Whitman's F17/F33/F47); identifying a face by its program is not built.
- A beamer lecture's code listings set relations, operators and digits in maths faces (`<`, `++ {`, `−2.35`; 85 regions
  and listing lines in pdfcpu's `go-lecture.pdf`, 100 regions there today): glyph content cannot part them from `$x<y$` without refusing relations; a listing's
  own signature (fixed pitch) is the untried rule. Its 99 itemize bullets are MSAM `trianglerightsld`, which the name
  door does not read (pdf.js's list only); each is one unread glyph, released by decision 6 and counted unread as
  before. Reading the name (pdftex's `glyphtounicode.tex` gives U+25B6) would make them readable text symbols — a
  name-door change, not made here. A bullet set solid against a following `⇒` still joins it (`^ ⇒`).
- Rotated, vertical and reversed runs never join a region. Reflow's own readings and the proposer do not see the
  carve-out (decision 1).
- A merged display with rows of different shape gives garbled linear text: the linear text reads the region, it does
  not parse it (P04's tree replaces its body).
