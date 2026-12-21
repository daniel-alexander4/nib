# ADR-248 — the digest follows every depth, and refuses a walk past its bounds

**Status:** accepted
**Date:** 2026-12-20
**Extends:** ADR-013 (the content digest), ADR-143 (a rule is bound into the digest), ADR-179 (rule 8; rule 7 stays computable).
**Context:** `/pending 967`. `hashObjectSeen` hashed `#depth` in place of anything more than 16 levels down, so content about
five Form XObjects deep (fewer inside an annotation's `/AP`) could change without moving the digest, in ADR-013's
pre-signature window, where no signature stands behind it. Measured over 2,131 real documents: 27 reached the cut. Without
it, the deepest walk was 93 levels and the largest 6.3 million objects; rule 9 over the whole corpus took 12m24s against
rule 8's 12m43s. Dan chose to close the gap under a new rule (option B) rather than declare it.

**Decision.**

1. **Rule 9 is rule 8 followed to any depth.** `ContentDigestVersion` is 9. The `seen` set already ends a cycle, so the
   walk follows every object however deep it sits.
2. **A walk past `digestDepthCeiling` (1,024 levels) or `digestNodeBudget` (64 Mi objects) is refused whole,**
   `ErrDigestUnaffordable`, never digested in part. Each bound is about ten times what the corpus reached. Every machine
   uses the same figures, so the same bytes are refused everywhere or nowhere. Convene answers it, and
   `ErrPageTreeAmbiguous`, as 422 (ADR-072); `ReadMirror` names it and never calls the copy damaged; the arrival gate
   refuses it as it refuses any document that cannot be hashed.
3. **Rules 7 and 8 stay computable, byte for byte,** with their depth-16 cut, for the records written under them. No open
   ceremony is stranded, so ADR-175's popup and boundary are not extended. New ceremonies are written under rule 9.

**Declared.** A rule-7 or rule-8 record keeps the gap for the life of its ceremony; convening again moves it to rule 9. The
bounds are measured on one local corpus.
