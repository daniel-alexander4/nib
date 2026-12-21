# ADR-251 — the vault is sealed to the SSH key AND a post-quantum key file beside it

**Status:** accepted
**Date:** 2026-12-21
**Supersedes:** ADR-144's "version stays 2" and ADR-159's "Envelope version 3 is refused", for a vault with the layer
only. **Extends:** ADR-144 (removing a key replaces the content key), ADR-154 (one lock between processes).
**Context:** `/pending 985`. Each slot sealed the content key with age to the SSH key alone: X25519 for ed25519, RSA-OAEP
for RSA. A copied `vault.nib` is stored data, so anyone who keeps one can break it open later with a quantum computer.
The SSH key cannot be replaced (it is the user's, and it is what makes unlock promptless), so the post-quantum half is a
second identity that Nib holds beside it.

**Decision.**

1. **One hybrid age identity per vault** (`age.GenerateHybridIdentity`, ML-KEM-768 + X25519), written by Nib as
   `nib-vault-<8 hex of the recipient's SHA-256>.key` beside the SSH key that unlocked the session (`~/.ssh` when the
   key has no recorded path). The file is 0600 in a 0700 folder, made through `atomicfile.CreateDurable` and read back
   before anything is sealed to it (`writePQIdentity`).
2. **The seal is nested: the content key is age-encrypted to the hybrid recipient, and that ciphertext is wrapped to
   each slot's SSH key** (`sealKey`; opened by `openPQ`). Both halves are needed. The SSH layer stays the outer one, so
   a missing SSH key is still `key-missing` and a passphrase prompt still comes first.
3. **The envelope records the recipient as `pq`, its LAST field, and a vault with it is version 3**
   (`envelopeVersionFor`). `headOf` reads the generation and the nonce from the first 128 bytes, so `pq` never goes
   before them. A vault without the layer is still written as version 2.
4. **A version-2 vault is upgraded at its unlock** (`EnsurePostQuantum` from `adoptVault`, only on the fresh value
   being adopted): a new identity file, a NEW content key (ADR-144's reason: under the old key a pre-upgrade copy would
   open everything after), every slot resealed from its stored `PubKey`, generation one up, all inside `beginWrite` and
   `mutateLocked`. A failure leaves the vault as version 2 and open, is logged in one line and shown on the keys page
   (`pqProblem`), and is tried again at the next unlock.
5. **The file is looked for beside the opening key, then beside every recorded key, then in `~/.ssh`** (`pqLookup`).
   Missing or another vault's, the open fails with `PQKeyMissingError` (`ErrPQKeyMissing`). The status is
   `pq-key-missing` naming the file (`pqKeyFile`, `pqKeyWrong`), with its own screen. `POST /api/ssh/pqkey` takes a path to
   a copy, checks it is this vault's identity, copies it beside the opening key (never over a file already there), and
   unlocks (`OpenSSHWithPQFile`). `OpenSSHAt` copies a file found elsewhere beside the key it is pointed at.
6. **A backup is the vault file plus the identity file.** The keys dialog and the backup name the file; `Validate`
   refuses a version-3 backup whose file is not on this machine, naming it, before anything is replaced.

**Declared.**

- **An identity file written for an upgrade or a first save that then failed is left on disk, unused.** It is never
  removed, because a save that failed after its rename would leave a vault sealed to it.
- A copy of `vault.nib` made before the upgrade still opens with the SSH key alone, under the old content key. What it
  held is not taken back.
- A machine that unlocks with a built-in key also needs the file: the built-in keys are sealed inside the same layer.
- With a passphrase-protected SSH key and the file missing, the unlock names the file but the window offers no path
  field (the screen stays `key-locked`): the file is put back by hand. `POST /api/ssh/pqkey` sends no passphrase.
- The identity file is not encrypted. A passphrase on the SSH key protects the SSH half only.
- Windows file permissions on the identity file are compiled, not checked on a Windows machine.
- A build older than this one cannot open a version-3 vault. It says the vault was written by a newer Nib.
