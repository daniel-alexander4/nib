# docs/red-proofs.md, tier 1: "nib sign --vault signs with a key that is not the vault's (ADR-252)"
#
# The defect: the command line's vault branch hands signdoc.Native a freshly made identity instead of the one the vault
# holds. It still prints the vault's key, so a script checking only the printed line would publish a signature from a
# key nobody pinned; the test compares the key that SIGNED with the vault's, through `nib verify`'s own fingerprint.
TIER="tier 1 — go test"
PROVE="go test ./internal/server/ -count=1 -run 'TestTheCommandLineSignsAsFinalizeDoes$'"
EXPECT="want the vault identity's"
