# ADR-243 — a PDF 2.0 standard font naming MacRomanEncoding is spelled out too, every code

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-240 (a PDF 2.0 standard font pdfcpu completes keeps its encoding, written out).
**Context:** /pending 1028.

pdfcpu v0.16.2's writer completes a PDF 2.0 standard Type 1 font missing all four metrics keys and rebuilds its
widths only from no encoding, `WinAnsiEncoding` or a base-less `/Differences` (`coreFontGlyphMap`,
font/fontDict.go:450). A Latin standard face naming `MacRomanEncoding` — as its `/Encoding` or as its
`/BaseEncoding` — made `pdfread.Write` refuse, so every operation on such a document failed.

**Decision.**

1. `spellOutStandardEncodings` (ADR-240's one site) gives such a face a new `/Encoding` dictionary with no base:
   `/Differences [0 …]` naming **every** code of `pdfread.MacRomanEncoding`, `.notdef` included, then the font's own
   differences. Every code, because a base-less dictionary falls through to the face's built-in StandardEncoding
   wherever it is silent (MacRoman's 0xAD is `.notdef`, Standard's is `hyphen`).
2. `pdfread.MacRomanEncoding` is ISO 32000-1 Annex D's MacRomanEncoding for a Type 1 font: the fifteen symbols the
   standard adds for TrueType fonts only (notequal … apple) are `.notdef`. It is held equal to the checker's table
   (veraPDF's); pdf.js's differs at exactly those fifteen.
3. `MacExpertEncoding` stays refused by pdfcpu: no standard Latin face carries an expert glyph. Declared.

**Measured.** veraPDF ua1 gives the file as it arrived and the file written through the door the same failure set
(6.1 t1, 6.2 t1, 7.1 t3/t8/t10/t11, 7.2 t34, 7.21.4.1 t1, 7.21.7 t2, 7.21.8 t1), and so does `nib ua` clause by
clause (`TestAMacRomanStandardFontReadsTheSameAfterTheWrite`).
