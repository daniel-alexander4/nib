# ADR-254 — a signer honours an encrypted document's own permissions, and says when they refuse it

**Status:** accepted
**Date:** 2026-12-29
**Extends:** ADR-170 §4 (every signing path refuses an encrypted document, `ErrEncryptedDocument` in `runSign`).
**Context:** `/pending 891` asked for signing an encrypted document, "the kind a real-estate counterparty sends".
Measured before designing anything: every encrypted PDF on the development machine (8: three offer and addendum
documents from an e-signing service, three payment advices, a disclosure, an inspection report; AES-128 R4 or RC4 R3,
empty open password) carries a `/P` that allows neither modifying the document nor adding form fields (`-1324`,
`-1340`, `-1836`). Adding a signature creates a signature field, which ISO 32000-1 Table 22 allows only with bit 4
(modify) AND bit 6 (annotations and form fields). So a conforming signer must refuse every one of them, even one that
can write an encrypted update, and the refusal users met said the opposite of the truth: that Nib could not.

**Decision.**

1. **`runSign` reads the encryption dictionary's `/P` before refusing** (`forbidsANewSignature`): a document lacking
   bit 4 or bit 6 is refused with `ErrSigningForbidden`, which says the document's own permissions do not allow a
   signature and to ask the sender for a copy that does. Any other encrypted document keeps `ErrEncryptedDocument`.
   A `/P` that is not an integer says nothing and keeps the encrypted refusal.
2. **`ErrSigningForbidden` `Is` `ErrEncryptedDocument`**, so every path that answers one answers the other the same
   way (Finalize and co-sign 400 with the sentence; the command line prints it) — one door, no second list of callers.
3. **Nib does not offer to lift the lock.** Remove Password can drop owner restrictions, but on these documents it
   rewrites a file that already carries a signature and breaks it.

**Consequences.** The refusal names the real cause on every document measured. Writing an encrypted incremental update
(strings and streams under each object's key, `/Encrypt` and `/ID` carried) for an encrypted document whose
permissions DO allow a signature is deferred until such a document is met: none was. The refusal is still met only at
the press — saying it when the document opens (ADR-147) is not done.
