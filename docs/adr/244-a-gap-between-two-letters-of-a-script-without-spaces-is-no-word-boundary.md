# ADR-244 — a gap between two letters of a script written without spaces is no word boundary

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-227 (a gap inside a show operator parts two words by `separatesWords`).
**Context:** /pending 989.

ADR-227 reads an accumulated `TJ` adjustment past `separatesWords` (0.15 em) between two glyphs of one show operator
as a word boundary and writes a space there. Chinese, Japanese, Thai, Lao, Khmer and Myanmar write no space between
words, and a producer that justifies them sets the stretch as `TJ` adjustments: LibreOffice's justified Chinese and
Japanese in a six-character column carries gaps of 0.345 em, and the reading put eight spaces between two letters.

**Decision.**

1. `show()` (textrun.go) writes no in-run boundary where the text read so far ends, and the next glyph begins, with a
   letter of `unicode.Han`, `Hiragana`, `Katakana`, `Bopomofo`, `Thai`, `Lao`, `Khmer` or `Myanmar`
   (`writtenWithoutSpaces`, through `withoutSpacesBoth`). Korean is written with spaces and is not in the set.
2. Only between two such letters: a gap between a CJK letter and a Latin one still parts them. A glyph that reads as
   nothing is not asked (it keeps ADR-227's boundary before it).
3. `separatesWords` is unchanged — the threshold is not widened per script (the entry's option B), so the run-to-run
   rule in grouping.go and the carve-out's reach read as before.

**Measured.** LibreOffice 7, Noto Serif CJK SC/JP at 12 pt, justified: a 2.7 cm column 8 spaces between two CJK
letters before, 0 after; 4.3 cm (widest gap 0.141 em), 8.5 cm and the full-width page 0 before and after
(`TestAJustificationGapBetweenTwoCJKLettersIsNoWordBoundary` holds the rule, red without it, with its Latin pair).
