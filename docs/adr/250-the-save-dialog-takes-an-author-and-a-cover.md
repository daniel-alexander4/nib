# ADR-250 — the Save dialog takes an author and a cover for the formats that write them

**Status:** accepted
**Date:** 2026-12-21
**Extends:** ADR-237 (an export takes its title, author and cover from the caller), ADR-193 (Document as… is one route),
ADR-103 (the Format line).
**Context:** `/pending 1022`. ADR-237 gave `nib export` `--author` and `--cover`; the window's Document as… still sent the
title alone, and a cover refusal reaching the route would have fallen into its 422 "could not read this document's text".

**Decision.**

1. **`exportdoc.Formats` says which formats take an author and which a cover** (`Format.Author`, `Format.Cover`): an
   author for html, docx, odt, epub and pptx; a cover for epub alone. `Export`'s cover refusal reads `Cover`, so the
   table is the one answer.
2. **The Save dialog shows `#saveAsAuthorRow` and `#saveAsCoverRow` only for a selected format that writes them**
   (`EXPORT_TAKES` in web/app.js, held equal to the table by `TestTheWindowKnowsWhichFormatsTakeAnAuthorAndACover`).
   Both are empty at every opening, held with the Format line while a Save runs, and a change to either drops the bytes
   already made for a format that writes it, so a retry after a refused write is made again.
3. **The route reads `author` from the query and `cover` as the multipart field of that name** (`exportCover`), and
   judges neither: `Export` checks the cover before it reads the document. `ErrCover` and `ErrCoverFormat` are a 400
   with the sentence and `cause: cover`, never 422. A body longer than one cover and its framing is refused the same way
   before it is parsed.

**Declared.** Nothing is remembered between exports. The cover's own pixels are not looked at past its header (ADR-237).
