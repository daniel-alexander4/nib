# ADR-237 — an export takes its title, author and cover from the caller, and the command line refuses what it mostly cannot read

**Status:** accepted
**Date:** 2026-12-09
**Extends:** ADR-231 (one export package; `Refused` is the CLI's refusal tokens), ADR-193 (the title is the name the
user confirmed, never the PDF's).
**Context:** /pending 1015, 1016, 1017, raised from a program that calls `nib export` to build a library of EPUBs. It had
no way to name a book's title or author, no way to give a book a cover, and a sheet-music PDF (J. J. Quantz, *Capricio*,
702 glyphs in a music font with no character map, 49 read) exported with exit 0 as its title, composer and bar numbers.
`unread-glyphs` refused only when nothing at all was written.

**Decision.**

1. **`exportdoc.Options{Title, Author, Cover}` is the one way an export is named.** `Author` goes through the same door
   as the title (`OneLine`, 200 runes), is never read from the PDF's `/Author` or its file name, and is written where the
   package has a place for it: `dc:creator` (epub, docx, pptx; `xmlw.Creator`), `meta:initial-creator` (odt), `<meta
   name="author">` (html). md and txt have none. `docmodel.Meta.Author` is counted for bidi controls like the title.
2. **A cover is an EPUB's only, a JPEG or PNG, at most 16 MiB and 40 megapixels** (`CoverOf`: magic bytes, then the
   decoder's `DecodeConfig` for the size; the pixels are never decoded, the bytes go in as given). It is the package's
   `cover-image` item (`OEBPS/cover.<ext>`) with the EPUB 2 `<meta name="cover">` beside it; EPUBCheck 5.4.0 passes it.
   A cover for any other format is `ErrCoverFormat`, any other picture `ErrCover`; the command line answers both as a
   usage error (exit 1), checked before the PDF is read.
3. **`Refused` says `unread-glyphs` when more glyphs could not be read than could** (`Report.ReadGlyphs`, the decoded
   non-space glyphs of every run that is not an artifact, `readGlyphsOf` in exportvis.go, beside `UnreadGlyphs`).
   Strictly more: as many of each is an export. The route asks `Refused` only when nothing was written, so the window
   still writes such a document and its note says how many characters were not read; the command line, whose caller is
   a program with no one to read a note, refuses with exit 3. `ReadGlyphs` is not a facts key (`pinnedFactsKeys` stays
   38): it is the refusal's denominator, not something a caller acts on.
4. Capabilities `export-title-author` and `export-cover` (ADR-225: added, never renamed).

**Measured.** Over the 214-document export corpus (Dan's local list plus pdfcpu's samples), the refusal changes exactly
two results: *Capricio*, and ITU-T T.81 (the JPEG standard, 186 pages, 319,645 glyphs unread), whose old export was
9,678 bytes of quote marks and dashes while poppler reads its text; Nib cannot read that document's font, and saying so
is the right answer. No other document's exit code changed.

**Consequences.** The window's *Document as…* asks no author and takes no cover yet. A document that is mostly music or
symbols but holds a real text part (a songbook with lyrics) is refused by the command line as a whole; there is no
per-page threshold, because nothing measured one.
