# ADR-256 — a picture moves with a clip that is its own box

**Status:** accepted
**Date:** 2026-12-29
**Extends:** ADR-221 §1 (a picture moves only under a clip that leaves the whole displayed page open).
**Context:** `/pending 977`. The corpus move mode found 4,020 of 8,428 pictures refused `clipped`. One producer
shape draws a clip around each picture alone, outside the picture's own bracket — `q x y w h re W n q a b c d e f cm
/Im Do Q Q` — so the clip IS the picture's box. ADR-221's rule (refuse any narrower clip) was right for a clip that
outlives the picture's box, because under one nearly every target is cut; it is wrong for this shape, where moving the
`re` with the `cm` keeps the picture whole wherever it goes.

**Decision.**

1. **The walk keeps the last clip set at a level when its path holds one `re`** (`runGState.ownClip`, with the clip
   before it), and a picture reads it only through `ownClipAround`: from the path on, the bytes are exactly
   `x y w h re W n` (or `W*`) `q`, the picture's alone-standing bracket (`aloneInBracket`), and then a `Q` that ends the
   clip's level. What that level drew BEFORE the clip is not under it and does not matter.
2. **`ownClipFollows` is the condition** inside `objectMovability`'s clip case: that shape, the clip before it
   leaving the displayed page open and not rough, the clip in force equal to the picture's box (to `displayEpsilon` of
   the page, at least 1e-3 unit), and an outer matrix with no turn or slant. Any other clip narrower than the page is
   still `clipped`.
3. **The move rewrites the `re`'s four operands** to the target in the outer matrix's space (`ownClipMoved`, written by
   `num`), beside the new `cm`; the after-check reads the clip back and refuses (`rewrite-differs`) unless it is the
   moved picture's box (`movedWant.clip`).

**Consequences.** A picture under its own clip is listed movable and moves whole. **Measured, and smaller than the
entry hoped:** on the 2,012 corpus documents that still match their manifest (`build/objectdelete.sh`, both trees run
side by side), movable went from 6,200 to 6,235 and `clipped` from 4,536 to 4,501 — 35 pictures, 0.8% of the clipped;
moves attempted 905 → 914, every one clean. So this shape is real but rare, and most clipped pictures sit under a clip
of another kind; which kinds is /pending 1036's first question. Not covered: a clip shared by two
pictures, a clip set inside a form, a clip with a turned outer matrix, and drawings under a clip (/pending 980's
127,414 clipped drawings: a drawing's paths are translated, never wrapped, so its clip is a separate question).
