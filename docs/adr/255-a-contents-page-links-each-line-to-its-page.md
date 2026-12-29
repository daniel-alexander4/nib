# ADR-255 — a contents page links each line to its page, and Combine bookmarks each file when asked

**Status:** accepted
**Date:** 2026-12-29
**Context:** `/pending 402` (bundle assembly: court bundles, closing binders). The entry said bookmark writing did not
exist; it did (`SetOutline`, `BookmarkMergedFiles`, the contents page of /pending 929). What a bundle still lacked was
an index you can click: the contents page's entries were plain text (declared in `contents.go`), and the window's
Combine could not give each file a bookmark, though `nib merge --bookmark-per-file` could.

**Decision.**

1. **`InsertContents` puts one link annotation over every entry line** (`linkContents`): the line's band from its
   indent to the right margin, measured in the contents page's displayed box as the stamp placed the text; `/Dest
   [page /Fit]` names the page OBJECT, as a bookmark does, so a later reorder still lands on the same page. The title
   line is not a link. `ContentsReport.Linked` says so; the command line prints it.
2. **A tagged document's contents page is not linked.** A link annotation there needs a Link element holding an
   OBJR and a `/StructParent`; the page's text is an artifact. The bookmarks stay the clickable form, as before.
3. **Combine's "Bookmark each file"** sends `bookmarks=1`, off at every opening (as `--bookmark-per-file` is off unless
   given), and the route calls `BookmarkMergedFiles` — the command line's door — with each file's name less its
   extension.

**Consequences.** A bundle is Combine (bookmarked) → Contents page → Page numbers, three existing steps, and its index
works in any reader. Not built: a one-step bundle command, divider/tab pages, an exhibit stamp per file, and tagged
links (filed with the closing of 402 where they have a path).
