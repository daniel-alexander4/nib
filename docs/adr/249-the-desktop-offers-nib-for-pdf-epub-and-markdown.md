# ADR-249 — the desktop offers Nib for PDF, EPUB and Markdown, and Open… opens every format

**Status:** accepted
**Date:** 2026-12-21
**Supersedes:** ADR-184 and ADR-215 in part: "`build/nib.desktop` and Windows' `nib register` offer EVERY row".
**Context:** `/pending 960`. Claiming every row put Nib in the file manager's **Open with** list for `text/plain`,
`text/csv`, `text/html`, every picture and every office type, so it showed up beside the user's own editors and
viewers for files they would never open in a PDF tool. Dan: "nib should just manage epub, markdown and pdf".

**Decision.**

1. **A format row carries `Associate`**, a column of the one table (ADR-184), not a second list. It is set on
   `markdown` and `epub`. `build/nib.desktop`'s `MimeType` is `application/pdf` plus the associated rows' MIME types,
   held by `TestTheDesktopFileMimeTypeIsTheTable` (`NIB_REGEN_DESKTOP=1` rewrites it).
2. **Windows' `nib register` writes PDF and the associated rows only** (`offeredProgIDs`). Every removal names every
   row (`everyProgID`, `sharedValues`, `ownedKeys`), because an older Nib registered them all: `nib register` first
   runs the same removal as `nib unregister` (`registerPlan`), then writes, so a re-register leaves no stale `.docx`.
3. **Opening is unchanged.** Open…, drag-and-drop, the hand-off, `listDir` and `/api/status`'s `formats` still take
   every row (ADR-215).

**Declared.** Windows is compiled, not run (external validation). A user who already made Nib the default for a type
it no longer claims keeps a dangling choice until they pick another program; Windows' UserChoice is not Nib's to write.
