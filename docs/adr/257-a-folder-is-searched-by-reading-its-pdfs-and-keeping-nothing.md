# ADR-257 — a folder is searched by reading its PDFs, keeping their text in memory only

**Status:** accepted
**Date:** 2026-12-29
**Context:** `/pending 395` (a local index over a folder of PDFs). The entry's blocker, that there is no server-side
text extraction, was stale: `pdfops.DocumentText` is the text door (`nib text`, the export). What was missing was any
way to find a document by its words. A persistent index (SQLite FTS5, bleve) would write every client's words to disk,
which is residue the privacy reviewer names and a schema to keep. A small practice's folders hold hundreds of PDFs, not
millions. Measured on one 217-PDF folder, largest file 37 MB, cold, with two other test runs loading the machine: 30 s to 54 s, 435 MB peak resident (one file read at a time, so the peak is the largest document's read).

**Decision.**

1. **`internal/foldersearch` reads each `.pdf` under the folder** (eight levels, name order, hidden names and links
   skipped) through `pdfops.SearchText` (`DocumentText`'s runs joined per page; `ErrEncrypted` through the one
   classifier), and matches the words case- and spacing-insensitively. A hit is a page, with a count and a snippet.
2. **Nothing is written to disk.** The text is cached in memory, keyed by path, size and modification time and bounded
   at 64 MiB (least recently used out), so a second search of the same folder costs a stat per file.
   `Server.Shutdown` forgets it.
3. **What it could not read is named**: `no-text` (a scan with no text layer — the window points at OCR), `encrypted`,
   `too-large` (over 128 MiB), `unreadable`; a file with some scanned pages counts in `partial`. A cap (2,000 files,
   500 pages, two minutes in the window) says which (`stopped`), never truncating silently.
4. **One package, three callers' worth of shape**: `GET /api/foldersearch` (the File page *Search a folder*, ADR-105),
   `nib search DIR WORDS... [--json]`.

**Consequences.** Finding a document by its words works across a folder without an index. Not built: tags and saved
searches, other formats than PDF, a search that runs OCR itself (ADR-106: never automatic for a folder), and keeping
the cache across restarts (deliberately: residue).
