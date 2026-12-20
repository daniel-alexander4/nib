# ADR-247 — a TeX face's Delta, Omega and mu in a formula are the Greek letters

**Status:** accepted (/pending 1023). Extends ADR-228 and ADR-236.

**Context.** pdfTeX writes a font's `/ToUnicode` from `glyphtounicode.tex`, which is Adobe's glyph list: the glyph
`Delta` becomes U+2206 INCREMENT, `Omega` U+2126 OHM SIGN, `mu` U+00B5 MICRO SIGN. In Computer Modern and Latin Modern
these glyphs are TeX's `\Delta`, `\Omega`, `\mu` (`\triangle` is another glyph, `triangle`). Every one of the 133 fonts
naming these glyphs over the export, accuracy and maths corpora carries such a map, so Nib's own glyph-name door is never
asked: the sign is the document's statement. In a formula it reads "increment" where the author wrote delta, and the
carve-out's upright-Greek seed (ADR-236, `mathGreekInProse`) never saw an upright `\Delta` at all.

**Decision.**
1. `texGreek` (mathregion.go) is the ONE mapping: in a face whose `fontKey` begins `cm`, `lmroman`, `lmmathitalic` or
   `lmsans`, U+2206 → U+0394 and U+2126 → U+03A9; U+00B5 → U+03BC only in the maths italic (`cmmi`, `lmmathitalic`),
   because a text face's µ may be a unit's.
2. Only the carve-out reads it: each atom's text (glyph and whole-run atoms) and the seed. A formula's linear text, alt
   text and tree say the letter; prose that is no formula keeps the document's text for search, copy and every writer.
3. The document's `/ToUnicode` is otherwise read as written, and `GlyphNameText` is unchanged.

**Measured.** The maths corpus (17 sources): whole formulas 7,832 → 7,839 of 8,846 (0.885 → 0.886),
regions 9,641 → 9,645, false positives 738 both; the parser's paired formulas correct 6,557 → 6,575, silently wrong
790 → 777. The export corpus: 11 characters written as the Greek letter, counted by the instrument as given back
(`givenBack`); completeness 0.9898 and unexplained loss 0 both, as before.

**Declared.** A TeX `\Delta` in prose that no region takes stays U+2206 in the export. A non-TeX font whose `/ToUnicode`
says U+2206 for a Delta is read as written. An OpenType Computer Modern (`CMU…`) is covered by the `cm` prefix.
