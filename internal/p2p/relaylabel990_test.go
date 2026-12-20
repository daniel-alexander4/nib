package p2p

import (
	"strings"
	"testing"
	"time"
)

// TestARelayedHopsLabelNamesThePredecessor — /pending 990 (3). On a relayed hop the wire peer is the carrier and
// StampCommitment re-points AcceptedPeer at the predecessor, but the label the caller passed — its pinned name for the
// carrier — stayed, so a permanent block read "Accepts: <carrier's name>" beside the predecessor's fingerprint. Both
// arms: re-pointed, the label is the record's for the predecessor; not re-pointed, the caller's label stands.
func TestARelayedHopsLabelNamesThePredecessor(t *testing.T) {
	r, parties := labelledRoster(t, 3, nil)
	relayed := Attestation{Signer: "x", When: time.Now(), AcceptedPeer: parties[0].fp, AcceptedPeerLabel: "The Carrier"}
	StampCommitment(&relayed, r, parties[2].fp)
	if !strings.EqualFold(relayed.AcceptedPeer, parties[1].fp) {
		t.Fatalf("setup: party 2 accepts %s, want its predecessor %s", relayed.AcceptedPeer, parties[1].fp)
	}
	if relayed.AcceptedPeerLabel != r.Entries[1].Label {
		t.Errorf("a relayed hop's block names %q beside the predecessor's fingerprint, want the record's %q",
			relayed.AcceptedPeerLabel, r.Entries[1].Label)
	}
	direct := Attestation{Signer: "x", When: time.Now(), AcceptedPeer: strings.ToUpper(parties[1].fp), AcceptedPeerLabel: "Pinned Bob"}
	StampCommitment(&direct, r, parties[2].fp)
	if direct.AcceptedPeerLabel != "Pinned Bob" {
		t.Errorf("a direct hop's pinned label became %q, want it kept", direct.AcceptedPeerLabel)
	}
}
