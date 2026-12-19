# ADR-241 — a web page and a book are held to what they can be read within, and the import door starts no browser before its gate

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-185 (the gate), ADR-187 (archives through `internal/ziputil`), ADR-201 (packages unpacked in memory),
ADR-203 (a probe remembers only a verdict).
**Context:** /pending 969, from the P01 phase-close review of PLAN-image-edit (W14-W17).

**Decision.**

1. **A spent archive budget refuses the book.** `ziputil.ErrSpent` (an `ErrTooLarge`) is the running total of
   `Read` passing `DecodedBytes`; an EPUB refuses on it (`ErrPackageTooBig`), because every later read fails too.
   One member that is missing, damaged or over its own cap is still skipped and counted.
2. **A picture the manifest repeats is read once**, and every picture tried counts against `packageParts`.
3. **An EPUB is read by name, so its names are held to `ziputil.SafeName`** (`epubLimits`, also at
   `inspectPackage`); two members whose names clean to one are refused (`ErrPackageUnreadable`). Office packages keep
   `TolerateUnsafeNames`: an outside converter reads them.
4. **The one parse door (`sanitizeHTMLWith`) refuses a page over `htmlPageBytes` (the whole-package figure, 96 MiB)
   or holding more than `htmlPageTags` (1,000,000) `<` bytes**, with `ErrPageTooBig`, whose own sentence names it and
   which `Is` an `ErrPackageTooBig` to every refusal list. The parser holds about 350 bytes for each tag and refuses
   nesting past 512 itself; the largest of 4,000 saved pages measured has 151,604 tags.
5. **A package's pictures are held to `maxDataImagesAll`**, counted as the final pass counts a data URL, so a picture
   the package kept is never dropped there unsaid.
6. **The import door asks `FormatAvailableNow` before its gate** (renamed from `StatusFormatAvailable`): a browser
   format is "found, and no verdict against it", and the render probe runs inside the converter, under the gate, on
   the import's context.

**Consequences.** A book or page past these caps is refused whole and named, never truncated. Tests:
`htmlcaps_test.go` (six, each probed red), `TestReadIsCappedOnTheRealStreamAndCountsTowardTheTotal` (ErrSpent).
