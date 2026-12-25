# docs/red-proofs.md, tier 1: /pending 1030 — A certification is not refused over a signature no form field names
#
# The defect: A certification is not refused over a signature no form field names.
TIER="tier 1 — go test"
PROVE="go test ./internal/sign/ -count=1 -run TestACertificationIsOnlyEverTheFirstSignature"
EXPECT="signed where no field names the signature"
