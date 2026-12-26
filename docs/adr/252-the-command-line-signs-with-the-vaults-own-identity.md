# ADR-252 — the command line signs with the vault's own identity, through the pipeline Finalize uses

**Status:** accepted
**Date:** 2026-12-25
**Extends:** ADR-053 and ADR-054 (the launch key and the session token; their declared same-user residual), ADR-032 (the
PDF/UA identification goes before a signature), ADR-145 (a dynamic XFA placeholder is not signed), ADR-251 (the vault
is opened with the SSH key and the post-quantum key file).
**Context:** a whitepaper is published end to end from a script, and every step but the signature could already run
unattended. The vault's own identity signed only through `POST /api/finalize`, behind the session token, so a script
had to drive the window or import a `.p12` copy of a key Nib never exports.

**Decision.**

1. **`nib sign IN -o OUT --vault` certifies with the vault's own identity.** It opens the vault as the window does,
   with `vault.OpenSSH(vault.DefaultDir())`: the SSH key and, for a version-3 vault, the post-quantum key file beside
   it. It only reads: no `AutoSetup`, no `EnsurePostQuantum`, no write. A passphrase-protected SSH key is refused, and
   nothing is ever asked for or taken on the command line.
2. **It never mints.** It takes the identity from `Vault.Identity()` and refuses a vault holding none.
   `SetIdentityIfAbsent` is not on this path, because a signature from a key made on the spot is a silent wrong key.
3. **One pipeline, `internal/signdoc`.** `signdoc.Native` (`CheckTSA`, then `Prepare`, then `sign.Sign` as
   `SignerName` "Nib User") is called by Finalize's native branch and by `signWithVault`. `Prepare` is the step every
   signature takes first, the `.p12` ones included. `TestTheVaultIdentitySignsThroughOneDoor` fails on a second caller
   of `sign.Sign` or on either caller signing for itself. `TestTheCommandLineSignsAsFinalizeDoes` signs one labelled
   document both ways over one vault and requires the same key, name, reason and dropped claim. Red proof:
   `vault-sign-uses-another-key`.
4. **It prints the key that signed** as `signed with key <hex>` on stderr, in the form `nib verify` names a signer, so
   a script compares it with the pinned fingerprint before it publishes. stdout stays the PDF alone under `-o -`.
5. **`--vault` with `--cert`, `--name` or `--password-file` is an error.** `--cert` is unchanged. Capability
   `sign-vault`.
6. **No further gate** (Dan, 2026-12-25). Anything that runs as the user and can read the SSH key and the post-quantum
   key file can sign as the user this way. That was already true of the files, because they open the vault and the
   identity's private key is inside it. The launch key keeps out other users and web pages, and ADR-053 already
   declares a same-user process as its residual. A settings switch could be turned on by the same process, and a
   terminal check is beaten by `script(1)` while it stops the unattended use this exists for. The help text says so.

**Consequences.** A same-user program no longer needs to reimplement the vault to sign as the user: the power was
already there, and now it is easy and stated. A passphrase-protected SSH key keeps the vault out of reach of the command
line, as it keeps it from the window's promptless unlock.
