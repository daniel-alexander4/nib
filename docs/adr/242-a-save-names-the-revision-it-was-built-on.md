# ADR-242 — a save names the revision it was built on, and asks before writing over a newer one

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-146 (a posted operation names the count it was built on).
**Context:** /pending 970, from the P01 phase-close review of the import door (Y30-Y33).

**Decision.**

1. **`POST /api/save` reads `baseRev` from its query** (the body is the PDF), through the one reading
   `parseBaseRev` that `echoedBase` also uses: none sent is last-writer-wins (the CLI, a Go test), a non-number is
   400, a revision the document has moved past is 409 `errSaveMoved` **before the file is written**.
2. **A commit that lands during the file write** leaves the bytes on disk, as asked, keeps the document's own
   newer bytes open, records `doc.wrote`, and answers 409 — never installs over the newer change.
3. **The window sends its view's `loadedRev`**; on a 409 it reads the server's revision (`serverRevOf`, the read
   `reloadIfMoved` shares) and, when the document has moved, asks before saving over it. Yes re-posts naming the
   revision the user was told about; No saves nothing and says so.

**Consequences.** Save no longer silently discards a change another window, or Nib itself (a finished OCR, an
arrival), installed after this view loaded. Tests: `TestASaveBuiltOnAMovedDocumentIsRefusedBeforeTheWrite`
(server), `test/jsdom/insertside.test.mjs` (the window sends it, asks, and names the chosen revision).
