# docs/red-proofs.md, tier 1: /pending 1030 — A port mapping that moves back to the port it left is taken as a re-offer and the expired port kept
#
# The defect: A port mapping that moves back to the port it left is taken as a re-offer and the expired port kept.
TIER="tier 1 — go test"
PROVE="go test ./internal/ceremony/ -count=1 -run TestAPortThatMovesBackIsTakenBack"
EXPECT="after a port moved away and back"
