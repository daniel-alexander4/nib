# ADR-246 — a picture that moves or is replaced takes the boxes that say where it is

**Status:** accepted
**Date:** 2026-12-19
**Supersedes:** ADR-221 §1's "a move writes no structure", in part — a move now writes one attribute.
**Extends:** ADR-119 (one door writes a table attribute), ADR-223 (a replaced picture keeps its tag and its place).
**Context:** /pending 978.

A tagged Figure records where its picture is in a Layout attribute, `/A << /O /Layout /BBox [...] >>` (ISO 32000-1
14.8.5.4.3, default user space), and an `/Artifact` opener may carry the same in its property list (14.8.2.2.2). A move
rewrote only the `cm`, and a fitted replace shrank the picture inside its box, so both left the box naming where the
picture had been. Measured over the export corpus (195 documents) and Psychology 2e: 378 of 386 Figure elements carry a Layout
`/BBox`; 8 artifact openers carry one, in 3 documents.

**Decision.**

1. `carryBBoxes` (layoutbbox.go) runs at the move and at the replace, beside the `cm` they write. It carries each box
   by the axis-wise map that takes the picture's old user-space box onto its new one (`mappedBox`): a move translates,
   a resize or a fitted replacement scales.
2. The Figure's box is written through `withOwnedAttribute` — `withTableAttribute`'s body, now taking the owner
   name — copy-on-write, so an attribute object another element shares is never written through. Only the owner
   `tagVerdict` gives is touched: an element whose `/K` is the picture alone.
3. An artifact's box is rewritten in the opener's bytes only when its properties are inline, it stands alone in the
   page's own stream (`inForm`, `nested`), and the picture is its one piece (`pieces`, `unboxed`).
4. A box that cannot be read as four numbers, or that covers more than the picture, is left as it stands.

**Declared.** A named property list (`/Artifact /MC0 BDC`, resolved through `/Properties`) is left as it stands; a
`/BBox` reached through a `/C` attribute class is not read.
