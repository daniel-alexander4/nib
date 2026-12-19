# ADR-238 — an XFA answer the scan bound cut off is dynamic, and a named configuration packet is read alone

**Status:** accepted
**Date:** 2026-12-19
**Extends:** ADR-145 (an XFA form is dropped by every write, and a dynamic one is refused).
**Context:** /pending 968, from the P01 phase-close review of PLAN-image-edit (`code-reviews/v2.56.0-p01-phase-close-image-edit-2026-11-09.md`, W5b).
`xfaAsksForDynamicRender` (`internal/pdfread/xfa.go`) decodes the XFA within `maxXFAPacketScan` (16 MiB over all its
streams) looking for `<dynamicRender>required</dynamicRender>`, and answered "static" once the bound was passed. A
dynamic form behind a large template or data packet was then read as static, its placeholder page was editable, and the
write dropped the packet: the one loss ADR-145 refuses.

**Decision.**

1. **Where the `/XFA` array names a `config` packet, that packet alone is read, and its answer is the answer.** The
   statement is a configuration element (XFA's `config/acrobat/acrobat7/dynamicRender`), so a template or data packet of
   any size does not change it. Names are read with `types.StringOrHexLiteral`; each name labels the stream after it.
2. **Otherwise every stream is read within the bound, and a scan the bound stops before the statement is found does not
   know.** Unknown answers "dynamic", so the write refuses (`ErrDynamicXFA`, 422 `dynamic-xfa`) instead of writing the
   form away. A named configuration that is itself past the bound is unknown too.
3. A stream that does not decode still says nothing, as before: that is the validator's to refuse.

**Consequences.** A static form behind more than 16 MiB of XFA with no packet named `config` (one whole XDP stream, or
packets that name none) is refused as dynamic and cannot be edited in Nib. The window's notice calls it a dynamic form,
which overstates what was read; no state for "could not tell" was added to `docResponse.XFA`. The labels reader
(`xfalabels.go`) keeps its own bound and is unaffected. Test: `TestAnXFAAnswerTheBoundCutOffIsDynamic`.
