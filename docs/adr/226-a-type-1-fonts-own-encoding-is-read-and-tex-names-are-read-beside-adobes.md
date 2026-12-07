# ADR-226 — a simple Type 1 font's own encoding is read, and TeX's glyph names are read beside Adobe's

**Status:** accepted
**Date:** 2026-12-07
**Extends:** ADR-176 (closes its §3 declared gap: "a symbolic font's own built-in encoding is not read"), ADR-052, ADR-009.
**Keeps:** ADR-132 (the `pdfops` side reads font programs with its own parsers; nothing is shared with `internal/uacheck`),
ADR-176 §1 (`fontcode.GlyphList` is Adobe's AGL 2.0 as published, and `uacheck` reads it unchanged).
**Context:** `PLAN-pdf-maths.md` P01.S01, D3. pdfTeX writes every Computer Modern font as a simple Type 1 font with no
`/Encoding`; with `\pdfgentounicode=0` (the default of most TeX installations before 2020, and of many still) nothing but
the program says what a code is. The committed fixture `internal/pdfops/testdata/tex/builtin.pdf` read 398 glyphs and
no text. Its names include TeX's own (`summationdisplay`, `radicalbig`, `prime`, `f_f`), which Adobe's list does not carry.

**Decision.**

1. **The built-in encoding is the base where the specification says it is** (ISO 32000-1 Table 114): a `Type1`/`MMType1`
   font with no `/Encoding`, or a dictionary with no `/BaseEncoding`, whose descriptor holds a `/FontFile` (Type 1) or a
   `/FontFile3 /Type1C` (bare CFF). It is read only where `encodingDictionaryOf` found no base — a named encoding, a
   `/BaseEncoding` and a nonsymbolic font's StandardEncoding keep the reading they had. `/Differences` win over it code
   by code. A program that says StandardEncoding gets StandardEncoding's printable range.
2. **One reader per program kind, in `pdfops/fontbuiltin.go`**: Type 1 clear text (`dup <code> /<name> put`, bounded at
   4,096 tokens), CFF (format 0/1 encodings with supplements; ISOAdobe or format 0/1/2 charsets; the 391 standard strings
   generated from pdf.js 6.1.200 and checked equal to fontTools'). A CID-keyed program, the Expert encoding or charsets,
   and any offset outside the program are no encoding — never a guess. `FuzzTheBuiltinEncodingReaders` holds both.
3. **Read once per document.** The encoding is kept on `formWalkBudget` by program object number (cap 512), as `cidW`
   is: the walker's font cache is a page's, and a long book draws the same programs on every page.
4. **TeX's names are a SEPARATE supplement** (`fontcode/texnames/glyphs.txt`: the 121 entries of pdf.js's glyph list
   that are not in AGL 2.0 and that Adobe's rule cannot read by their parts, Apache-2.0). `fontcode.GlyphNameText` is the ONE
   function a text reader turns a name into text through — Adobe's rule over Adobe's list, then the same rule over both —
   and both a `/Differences` name and a built-in one go through it, so one name cannot read two ways. `GlyphList()` does
   not hold the supplement (`uacheck`'s ua1 7.21.8 reading must stay veraPDF's). Ligature names read as their letters.
   ADR-176's exported `GlyphText` (Adobe's rule alone) is retired: no production code read it once both text readers
   moved to `GlyphNameText`, and the checker reads `GlyphList`. The rule is `fontcode.glyphText(name, nil)`.
5. **A name neither list reads stays undecoded and counted** in `PageMap.Unread` (ADR-176 §5). On the fixture: 0.

**Measured.** `builtin.pdf` p1: 398 glyphs unread → 0, and its map text equals its ToUnicode twin's run for run
(`TestATeXFontWithNoUnicodeMapReadsItsBuiltinEncoding`).

**Declared.** An OpenType-wrapped CFF (`/FontFile3 /OpenType`) and a TrueType program's `cmap` are not read for an
encoding; a Type 3 font's `/Encoding` was already read. `ContentDigestVersion` does not move: the digest reads no text.
