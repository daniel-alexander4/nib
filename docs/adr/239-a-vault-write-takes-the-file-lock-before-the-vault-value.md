# ADR-239 — a vault write takes the file lock before the vault value's own lock

**Status:** accepted
**Date:** 2026-12-19
**Supersedes:** ADR-154's order of the two locks only ("`v.mu`, then the kernel lock").
**Context:** /pending 975, from the P01 phase-close review of PLAN-image-edit (`code-reviews/v2.56.0-p01-phase-close-image-edit-2026-11-09.md`, W22).
`beginWrite` took `v.mu` and then waited for the cross-process lock, which can take `lockWait` (10 s) while another Nib
writes. Every accessor takes `v.mu`, so for that whole wait the window's status, settings and profile fill stalled in a
process that was only reading.

**Decision.**

1. **The file lock first, `v.mu` once it is held**, at every site that takes both: `beginWrite`, `persist` and
   `Replace`. One order everywhere, so two goroutines of one process cannot each hold one lock and wait for the other.
2. `beginWrite` reads `v.replaced` before the wait and again under `v.mu` after it: an import that retired the value
   during the wait releases the file lock and leaves the save to refuse with `ErrReplaced`, as before.
3. Everything else in ADR-154 stands: every mutator starts with `beginWrite`, `refresh` runs under both locks, `save()`
   refuses without the file lock, 10 s then `ErrBusy`.

**Consequences.** A reader in the process no longer waits on a writer that is waiting on another process. Two writers
in one process now queue on the file lock (each `lockVaultFile` opens its own descriptor, which `flock` and
`LockFileEx` treat as separate holders) rather than on `v.mu`, with the same 10 s bound. Test:
`TestAWriterWaitingOnTheFileLockDoesNotHoldUpAReader` (red on the old order).
