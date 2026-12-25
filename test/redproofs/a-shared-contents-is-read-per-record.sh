# docs/red-proofs.md, tier 1: /pending 1030 — A /Contents object many signature dictionaries name is read and parsed once per dictionary
#
# The defect: A /Contents object many signature dictionaries name is read and parsed once per dictionary.
TIER="tier 1 — go test"
PROVE="go test ./internal/sign/ -count=1 -run TestOneContentsObjectIsReadOnceHoweverManyRecordsNameIt"
EXPECT="naming one /Contents object:"
