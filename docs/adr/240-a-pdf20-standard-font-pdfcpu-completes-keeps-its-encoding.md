# ADR-240 — a PDF 2.0 standard font that pdfcpu completes keeps its encoding, written out

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-129 (`pdfread.Write` is the one door to pdfcpu's writer), ADR-174 (`restatements.tsv`).
**Context:** /pending 966, found by PLAN-image-edit P01.S02's corpus run. pdfcpu v0.16.2's writer gives every PDF 2.0
standard Type 1 font that lacks all four of `/FirstChar`, `/LastChar`, `/Widths` and `/FontDescriptor` those four
(`prepareCoreFontsForWriting`, writeFont.go:77, after ISO 32000-2 Table 109). A descriptor ends the reading of the
face's own metrics, and with them its built-in encoding: veraPDF, and so `nib ua` (`readsStandardMetrics`), then map
a code of a font with no `/Encoding` to no Unicode. Measured on the corpus document (pdfcpu's own
`testdata/pdf20/utf8test.pdf`): as it arrives veraPDF passes ua1 7.21.7 t1; after any rewrite it fails it; with the
encoding written out, its whole failure set is the one it arrived with. Taking the descriptor away again is not open:
pdfcpu's writer adds it back, and PDF 2.0 asks for it.

**Decision.**

1. `pdfread.Write` calls `spellOutStandardEncodings` before pdfcpu's writer. For a PDF 2.0 file, a Latin standard
   face (the twelve; never Symbol or ZapfDingbats, whose built-in encodings are their programs') that pdfcpu will
   complete, and whose encoding names no base table (no `/Encoding`, or a dictionary without `/BaseEncoding`), is given
   a new `/Encoding` dictionary: StandardEncoding's names as `/Differences`, then the font's own differences, which win.
2. The glyphs drawn do not change: pdfcpu reads those differences for the widths it writes. A shared encoding object
   is never edited; each font gets a dictionary of its own.
3. The condition restates pdfcpu's `EnsureCoreFontMetrics` and has a `restatements.tsv` row; `pdfread.StandardEncoding`
   is held equal to the checker's copy.

**Consequences.** Every write of such a document adds one `/Encoding` dictionary per font. Below PDF 2.0 nothing
changes. Declared: a PDF 2.0 standard font naming `MacRomanEncoding` or `MacExpertEncoding` is refused by pdfcpu's
writer outright, so every operation on that document fails (/pending 1028). Tests:
`TestAStandardFontPdfcpuCompletesKeepsItsEncodingInWriting`, `TestAStandardFontBelowPDF20IsWrittenAsItCame`,
`TestTheWriteDoorSpellsTheEncodingTheCheckerReads` (red without the call).
