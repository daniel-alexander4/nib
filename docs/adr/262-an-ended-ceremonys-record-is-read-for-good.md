# ADR-262 — an ended ceremony's record is read for good, and a record of another format is a version difference

**Status:** accepted
**Date:** 2026-12-30
**Extends:** ADR-012 (an ended ceremony's folder is moved, never deleted), ADR-143 §6 and ADR-248 (a digest rule skew
says which build is behind, and old rules stay readable).
**Context:** `/pending 1033`. `ceremony.Record.Verify` refuses every format but this build's own. The dispute surface
("Compare with this machine's ceremony copy") is asked about ceremonies that ended long ago, and it verifies two
records: the one inside the returned document, first, and the one beside the stored copy. The day `FormatVersion`
moves, every ceremony already closed is refused at the first of them, and the window says "its ceremony record does not
check out" — an accusation about a file that is sound. Format 4 is the only format any released Nib has written, so
nothing is stranded today.

**Decision.**

1. **A build that moves `FormatVersion` keeps reading every format a released build wrote**, for the readers that only
   look back: the ceremony copy, the verdict over a returned document, the ended list. It keeps the old roster
   preimage beside the new one, as the digest keeps rules 7 and 8. What would CONTINUE a ceremony may still refuse an
   old format, because the parties' machines must agree on one.
2. **The rule is held by a frozen ceremony, not by this text.** `internal/ceremony/testdata/format4` is a ceremony
   closed out by v2.80.0; `TestAFormat4CeremonyIsReadForGood` reads it through both checks and is red for a build that
   moved the format alone. It is never regenerated; each later format adds a folder of its own.
3. **A record of another format is a version difference.** `GET /api/document/ceremony-copy` answers `older-nib` or
   `newer-nib` for it (`Record.OlderFormat`), where it answered `record-invalid`. This helps the builds shipping now,
   which are the ones that will meet a later format. The version is read before the signature, so the window's words
   say what the refusal means and no longer say that nothing is damaged, which was not checked.
4. **A set-aside folder (`~/nib/ended/<id>.<n>`) stays off the ended list.** It holds no receipt, because there is one
   receipt per ceremony; it is still read when a document names its ceremony, and removed with it.

**Consequences.** The next format bump is dearer by one preimage and one fixture. The reading of a second format is
not built until there is a second format: today there is nothing to test it against.
