# ADR-264 — a mathabx glyph is read by what it draws, not by its name

**Status:** accepted (/pending 1041). Extends ADR-226 and ADR-228.

**Context.** TeX's `mathabx` package sets its symbols in its own fonts, `TeX-matha*`, `TeX-mathb*` and `TeX-mathx*`. The
Type 1 files every TeX distribution ships were made by a converter that named each glyph as the T1 text encoding names
its slot. The equals sign stands at slot 16 and is called `quotedblleft`; `(` is called `p`; `∑` is called `rcaron`.
pdfTeX writes a document's `/ToUnicode` map from those names, so the document itself says that its equals signs are
quotation marks. Nib believed it: such a paper searched, copied and exported as `x “ 2 sin y`, and the carve-out, whose
seeds are maths faces it knows by name, found the letters of a formula and not its signs. On the one paper of the maths
corpus that uses the package (arXiv 2405.12009), 1,258 of 3,238 formulas were found whole and 2,028 regions were wrong.

**Decision.**
1. `internal/fontcode/texnames/mathabx.txt` says what each glyph of the three faces is, all 768 of them, keyed by face
   and by the font's own name for it. It was written from the package's symbol declarations and, for the sized
   delimiters and their pieces, a chart of the font; every line was checked by drawing the glyph beside its character. A
   glyph with no character of its own in Unicode has an empty entry: it is unread and counted, never its name's letter.
2. `misnamedGlyphs` (fontmathabx.go) reads each code to the name the font gives it — `/Differences`, else the embedded
   program — and the name through the table. Keyed by name and not by code, so a font re-encoded by another program
   still reads. It is asked **before** the `/ToUnicode`, in these faces only, for every reader of the text: search,
   the page map, copy through it, export, reflow. A code the program gives no name draws nothing in this document and is
   unread, whatever the map says of it.
3. The match is exact: `texmath`, one of `a` `b` `x`, then a size. `GlyphNameText` is unchanged, because
   `quotedblleft` is a quotation mark in every other font.
4. The three faces are maths faces to the carve-out: `matha` and `mathb` as symbols, `mathx` hanging as CMEX does.
5. The PDF/UA checker does not read the table. It answers what the document says, as veraPDF does.

**Measured.** arXiv 2405.12009: whole formulas 1,258 → 2,676 of 3,238 (39% → 83%), false regions 2,028 → 258. The
fourteen scored held-out papers together: whole 0.797 → 0.869, false positives 0.146 → 0.072 of judged regions, the
other thirteen papers' counts identical. The 17 tuned papers: every count identical. All 31 EPUBs pass EPUBCheck. The
paper was the evidence for this change, so it no longer counts as held out.

**Declared.** The window's own find and its copied selection come from pdf.js's text layer, which still believes the
document. The calligraphic and Hebrew `mathc` and the `mathu` face are not in the table: the package does not load them.
A document whose copy of the font is a bitmap, or whose program cannot be read, keeps its map's reading.
