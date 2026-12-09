# ADR-232 — the read's own formula counts are facts, and a page is a scan by one rule

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-231 (an export is one package; its facts, the key-count pin, `read.CountPage`, the refusals),
ADR-228 (the maths carve-out and its per-page cap), ADR-009 (one door).
**Context:** the PLAN-pdf-maths P02 phase-close review (`memory/code-reviews/v2.65.0-p02-phase-close-pdf-maths-2026-12-08.md`,
K1 and K2). Two facts the export reported were not what the read did:

- The carve-out counts the formulas it leaves as prose past `mathRegionCap` and the rules it stops trying past
  `mathRuleBudget` (`pdfops.ExportFormulas`). Neither count reached `Report`, the facts, the window or `--strict`: a
  page past the cap exported its formulas as ordinary text and the export said nothing. The cap's counter was named
  `OverBound`, the same name as D6's parser cause (`formulasOverBound`, always 0 until P03), so a reader of the facts
  would take the parser's zero for the carve-out's count.
- The flowing read called a page a scan when it draws no glyph and its largest picture covers half of it; the
  presentation (`exportdoc.Slides`) called it one when it draws no glyph and carries ANY picture, and flagged unread
  glyphs without the formulas' own unreadable count. One document could be `no-text` as pptx and written as html.

**Decision.**

1. **The carve-out's cap count is `ExportFormulas.OverCap`**, named apart from D6's `OverBound`. `read.CountPage`
   sums it and `RuleBudget` into `Report.OverCapFormulas` and `Report.UnmatchedRules` (named apart from the facts keys,
   because the one-conversion census matches by name), and `FactsOf` carries them as `formulasOverCap` and
   `formulaRulesUnmatched`. `pinnedFactsKeys` is **36**; `"v"` stays 1 (additions). They are facts about the READ, the
   same for every format: the window's forecast for a picture format keeps `formulasOverCap` where it drops D6's
   outcomes. They are NOT in `formulasDegraded`, which stays D6's sum.
2. **`--strict` refuses `degraded` for `formulasOverCap > 0` in a format that carries pictures** (`Formats[f].Pictures`):
   a formula left as prose fell to its text as surely as one the crop door refused.
3. **One scan rule and one unread rule.** `read.ScanFigure(ep)` (the largest figure covering at least half of a page
   that draws no glyph) and `read.ReadWithUnreadGlyphs(ep)` are the only answers to "is this page a scan" and "did it
   leave glyphs unread"; `Slides` asks both and reads neither `NoText` nor `UnreadGlyphs` itself
   (`TestThePresentationAsksTheReadersPageAnswers`). The flowing read additionally requires that no tree text was given
   the page.
4. **The presentation's two caps have cause tokens**, `too-many-pages` and `too-large` (`exportdoc.CauseTooManyPages`,
   `CauseTooLarge`), used by the route's 422s and by `nib export`, which now exits 3 with them instead of 1.
   `pptxexport.MaxMediaBytes` IS `pdfops.MaxExportImageTotal`: the read already stops there, so a second figure could
   only refuse a deck the read had kept within bounds.

**Consequences.** A program reading the facts learns of formulas left as prose at the cap; a pptx and an html export
of one document name the same scanned and flagged pages. `ExportFormulas.Inline`, `Display` and `Unsplittable` stay
pdfops-only — read by `build/mathcorpus.sh` and the carve-out's tests, published nowhere (declared).

**Considered.** Folding `OverCap` into `formulasDegraded`: refused — it is not one of D6's outcomes, and txt and md
(which write every formula as text by design) would then report a degraded export. Giving `Slides` the flowing read's
whole `scanned` (blocks included): refused — `Slides` builds no blocks, and the only clause it lacks (tree text) cannot
apply to a reader that reads no tree.
