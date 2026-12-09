# ADR-236 — a maths family that sets its letters in the prose italic is paired with that italic, and the carve-out reaches what TeX spaces as maths

**Status:** accepted
**Date:** 2026-12-09
**Extends:** ADR-228 (the carve-out, seeded by maths faces only), ADR-233 (the corpus instrument).
**Context:** /pending 1012. On 17 arXiv sources the shipped carve-out read whole 0.734 and false positives 0.113 against
build pin A9's floor of 0.89 / 5%, set on the five sources P02 was tuned on. One source, 2605.18304 (mathpazo), held
1,525 of the 2,349 formulas not found whole: mathpazo sets a formula's Latin letters in Palatino's TEXT italic
(URW Palladio Italic) and its Greek and symbols in PazoMath, so no maths-face row could seed `$x$`, and its symbol
glyphs, found alone, were false positives. A per-source dump of every miss and false region
(`NIB_MATHCORPUS_DUMP=<dir>`) classed the rest.

**Decision.**

1. **Face rows for mathpazo's maths fonts and stmaryrd** (`pazomath`, `pazomathitalic`, `pazomathblackboardbold`,
   `stmary`), each with its measured provenance; `PazoMathBlackboardBold` is a double-struck alphabet in
   `mathVariants`.
2. **A paired text italic.** `mathTextItalicRows` pairs a maths family that takes its letters from the prose italic with
   that italic (`pazomath` → `urwpalladiolital`, `standardsymlslant` → `nimbusromno9lreguital`). On a page that sets a
   glyph in the family, a token of ONE letter in the paired italic seeds a formula (`loneLetter`); a longer italic word
   is emphasis and stays prose, and the article "a" is never taken (measured in 2605.18304: alone 73 times, `$a$` 12).
   Declared: an italic one-letter word "I" on such a page reads as a formula; a product of letters (`$TX$`, `$at$`)
   is a word to this rule and is missed.
3. **Upright Greek in Computer Modern's and Latin Modern's roman faces seeds** (`mathGreekInProse`): OT1 and T1 carry no
   Greek in text, and TeX sets `\Theta`, `\Lambda`, `\Psi` from the roman face's slots. Any other face's Greek is a
   Greek word's.
4. **A short operator name set solid before a region's opening bracket opens it** (`opensFormula`, `mathSolidNameMax`
   4: `\Ker(`, `\dist(`, `\Aut(`); after a word space, or before a letter rather than a bracket, it stays prose.
5. **A script capital reaches past its italic correction on its right** (`mathScriptOverhangEm` 0.4, `overhangOf`):
   rsfs10's ℒ stands 0.67 em from the `=` TeX sets after it, past `mathReachEm`. Only the `Script` and `BoldScript`
   alphabets; nothing is added on the left.
6. **A `/` set solid, or a `:` a relation's thick space away, between two regions joins them** (`betweenRegions`,
   `mathThickGapEm` 0.25): mathpazo sets both from the prose face. A sentence's colon is solid after its word.
7. **The instrument credits an end standing past an overhang** (`endsAtItsInk`): a region spanning every pdftotext word
   between an inline formula's two points ends it, so `$\mathscr L$`, whose math-off node stands 4.3 pt past the ℒ's
   advance, is whole when every glyph is held; a region stopping a word short is not.

**Measured.** The 17 (now tuned on): whole 0.734 → 0.885, false positives 0.113 → 0.077; without 2605.18304,
0.912 / 0.033. The five A9 was set on read as before (2505.24725, 13 pages and 4 formulas: whole 1 → 3, false 0 → 3).
**Held out** (15 CC BY/CC0 single-`.tex` sources screened in record order from arXiv's OAI-PMH records of 2026-11-30..12-01,
never looked at before the run): 4 scored, whole 0.892 (3,677/4,124), false positives 0.086; 2411.09188 holds 306 of
the 388 false regions — labels of xy-pic diagrams, maths the TeX scanner does not count as formulas — and without it
0.940 / 0.033. Ten of the 15 were excluded because the scanner's count and pandoc's differ, one did not build: the
instrument's own coverage gap (/pending 1014).

**Consequences.** A9's floor (0.89 / 5%) is unchanged and is now met for recall on held-out sources; false positives meet
it on three of the four scored and not on the diagram paper. 2605.18304 still reads 1,394/1,786 whole with 494 false
regions: products of italic letters, `\colon`, commas between italic letters. Formulas set wholly in the prose face
(`$3$`, a chemistry `$_{20}$`) have no seed by construction: no font rule can find them, which is what /pending 1013
(mark a missed formula and export again) is for.
