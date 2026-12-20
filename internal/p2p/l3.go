package p2p

import (
	"errors"
	"fmt"
	"strings"

	"nib/internal/sign"
)

// L3 — no contribution out of roster order (D23, P07.S03).
//
// # Why the predicate lives here, in primitives
//
// L3 must hold at both contribution entry points, and they are in different packages:
// `coSignExchange` below adds the RECEIVING party's block, and `internal/server`'s
// `buildCoSigned` adds the INITIATING party's. ADR-009 says the rule is written once and every
// site calls it, so it has to be somewhere both can reach — which is here.
//
// **The obvious shape does not compile, and that is measured rather than assumed.** The plan's
// task was to break an import cycle so `p2p` could take `ceremony.Record` directly. That cycle is
// now a PRODUCTION cycle: P07.S02a put `ceremony.Convene` in `internal/ceremony` calling `p2p`
// (`convene.go`), so adding the reverse edge fails to build —
// `imports nib/internal/ceremony from session.go / imports nib/internal/p2p from convene.go:
// import cycle not allowed`.
//
// And no cycle needs breaking. `ReadAttestations` already returns every fact L3 asks about, in
// signature order, so the predicate takes a roster of primitives and the caller — the side that
// holds the record it verified at arm time — supplies it. That is also what the slice's scope
// requires: **the gate reads the record the party verified at arm time**, never the one carried
// by the document, because a gate reading the document's own record answers its own question.

// RosterEntry is one party's position in the signing order, as L3 needs it.
type RosterEntry struct {
	// Fingerprint is the hex SPKI. Compared case-insensitively throughout, because a roster
	// reaches this from JSON and `ParseInvitation` normalises only the invitation's copy.
	Fingerprint string
	// Signs is whether this party is obliged to sign. A non-signing convener holds a position
	// in the roster and none in the signing order (D22), so the two sequences differ and the
	// prefix rule is about the SIGNING one.
	Signs bool
	// Label is what the convener calls this party, for display — and it is what a block says
	// instead of `"Nib User"` (P07.S07a).
	//
	// **It is trustworthy here for a reason worth stating, because it arrives from an UNSIGNED
	// invitation.** `Invitation.matchesRosterFields` compares the WHOLE `ceremony.Party` struct
	// against the signed record's roster, and `checkArrival` runs that before consent — so a label
	// that differs between the invitation a party reads and the record they sign against is a
	// refused hop, not a mislabelled block. That comparison is why this can be a display value the
	// signature commits to rather than a hint.
	Label string
	// Capacity is the role this party signs in — "as Director of Acme Ltd" (D20's capacity
	// amendment). Empty is the ordinary case and renders nothing.
	//
	// Verified by the same whole-struct comparison as Label, and it matters more: capacity is a
	// claim about a party's AUTHORITY, so a party shown "as Director" by the invitation while the
	// record says "as Guarantor" would consent to one thing and sign another.
	Capacity string
}

// Roster is what the gate is handed: the signing order, and the commitment every signature in
// this proceeding should carry.
type Roster struct {
	Entries []RosterEntry
	// Commitment is the record's RosterHash, hex, or "" when the caller has none to offer.
	//
	// **REQUIRED of every signature already on the document when it is set, with one excuse**
	// (/pending 691 R7-4). It used to be checked where present and never required, on the
	// reasoning that a document signed before the commitment existed carries none. No such
	// document was ever made by a released build: the release before the Ceremony Record is
	// v1.109.24 and the next is v1.117.357, after `StampCommitment` (v1.117.180) and after the
	// token took its versioned form (v1.116.12). The excuse is `UnreadTag` — a newer build's
	// signature, whose fields this one did not parse.
	//
	// **The paragraph that stood here said no production attestation carries one, and named
	// P07.S04 as the slice that would change it. S04 did not, and nothing noticed** — it built
	// the token format, the reader, the version-skew sentence and this check, and shipped no
	// WRITER, so `OneProceeding` was false on every real ceremony and `ErrProceedingMismatch`
	// below was unreachable. Found at P07.S05b by the relay driver, whose first completed hop
	// reported `[NibCoSign:1] Accepts p1 [SPKI:]. I accept` — no `[NibRoster:…]` at all.
	// `StampCommitment` is the writer, and it is one door for both contribution paths.
	Commitment string

	// Intent is the ceremony's recital, verbatim from the record (D20, C15, P07.S07b).
	//
	// **It is what a ceremony signature's /Reason says, and the `Confirmer`'s answer is
	// DISCARDED in favour of it.** D20 makes the recital one sentence with one home; a hop
	// whose signer typed their own would produce N signatures agreeing on a commitment and
	// disagreeing about what they agreed to. Empty inside a ceremony is refused rather than
	// defaulted — see `Contribute`'s caller — because `defaultIntent` on a ceremony signature
	// would be Nib inventing the recital nobody wrote.
	//
	// Supplied by the caller for the same reason `Commitment` is: `internal/p2p` cannot import
	// `internal/ceremony`, so the party that read the record hands it over.
	Intent string

	// CommitmentVersion is the record format version `Commitment` was computed under, and it
	// travels WITH the commitment for ADR-010's reason: a hash and the rules that produced it are
	// one fact, and a bare digest cannot tell a disagreement from a version skew. `internal/p2p`
	// cannot import `internal/ceremony`, so the caller that read the record supplies it.
	CommitmentVersion int
}

// StampCommitment makes a contribution NAME the ceremony it belongs to.
//
// **One door for both contribution paths (ADR-009).** A signature is applied in exactly two
// places — `internal/server`'s `buildCoSigned`, the initiating side, and `coSignExchange`, the
// receiving side — and "a signature inside a ceremony carries that ceremony's commitment" is one
// rule, so it is written once and both call it. Writing it at each site is how P07.S04 came to
// have a reader for a field nothing ever set.
//
// Outside a ceremony the roster is empty and this is a no-op, which is correct: an ordinary
// two-party co-sign belongs to no proceeding and a commitment on it would be a claim about one
// that does not exist.
//
// **Both fields or neither.** `Attestation.Render` emits the token only when the hash and a
// non-zero version are BOTH present, so a half-stamped attestation silently carries nothing;
// setting them together here is what makes that emission rule reachable rather than defensive.
//
// **It also stamps the PARTY, and that is P07.S07a folding a second rule into this door rather
// than opening one beside it.** "A signature inside a ceremony says who signed it, in what
// capacity, and at which position" is the same shape of rule as "it names its ceremony", it holds
// at the same two call sites, and both sites already call this. A `StampParty` beside
// `StampCommitment` would be two doors onto one rule at two sites each — the ADR-009 shape this
// function's own comment was written about.
//
// **And what the signature ACCEPTS, which is the third rule this door carries (/pending 711
// R5-3).** Inside a ceremony a signature accepts its signing PREDECESSOR (`PredecessorOf`, D22 as
// amended), never the wire peer. Both contribution doors used to write that line themselves, and
// the only thing keeping them in step was a guard that each file mentioned `PredecessorOf(`; the
// quote, which also calls this, wrote neither and showed the WIRE peer. It is decided on
// `len(r.Entries) > 0` — the one spelling of "inside a ceremony" (`coSignExchange`'s
// `inCeremony`, `PlacementFor`) — and so BEFORE the commitment check below, exactly as both
// doors decided it before. `PredecessorOf` has this one production caller, which
// `TestBothContributionDoorsAgreeOnWhatASignatureAccepts` holds.
func StampCommitment(att *Attestation, r Roster, meFP string) {
	if len(r.Entries) > 0 {
		pred := PredecessorOf(r, meFP)
		// **A label follows the fingerprint it names** (/pending 990): the caller's label is its pinned name for the
		// peer on the WIRE, which on a relayed hop is the carrier, not the predecessor. Re-pointed, the label is the
		// record's own for the predecessor (RosterEntry.Label, inside the signed commitment), never the carrier's.
		if !SameParty(pred, att.AcceptedPeer) {
			att.AcceptedPeerLabel = ""
			for _, e := range r.Entries {
				if SameParty(e.Fingerprint, pred) {
					att.AcceptedPeerLabel = e.Label
					break
				}
			}
		}
		att.AcceptedPeer = pred
	}
	if r.Commitment == "" || r.CommitmentVersion <= 0 {
		return
	}
	att.RosterHash = r.Commitment
	att.RosterVersion = r.CommitmentVersion
	// **The recital is the RECORD's, and whatever the caller put here is discarded (C15, D20).**
	//
	// On the receiving side that value is what the `Confirmer` returned — the sentence the local
	// user typed into their consent screen. On the initiating side it is `cosignParams.Intent`,
	// typed into the co-sign dialog. Both are the wrong answer inside a ceremony: D20 makes the
	// recital one sentence with one home, and N parties each signing their own version would
	// produce N signatures agreeing on a commitment and disagreeing about what they agreed to.
	//
	// Overwritten unconditionally rather than only when non-empty. `intent()` falls back to
	// `defaultIntent` on empty, so a conditional here would leave a ceremony signature reading
	// "I agree to sign this document." — Nib inventing a recital nobody wrote, on a proceeding
	// whose recital is inside the commitment. `ErrNoCeremonyIntent` below is what an empty one
	// gets instead, and it is why `defaultIntent` is unreachable when a record is present.
	att.Intent = r.Intent

	// **The party's own entry, read from the SIGNING order** — not from `r.Entries`, because a
	// non-signing convener holds a roster position and none in the signing order, and "Party 6 of
	// 9" counts signatories. `SigningPositionOf` is the one door onto that index (it is what the
	// block's PAGE already comes from, P07.S06), so the number on the block and the page it is
	// drawn on cannot disagree.
	pos, ok := SigningPositionOf(r, meFP)
	if !ok {
		// A non-signing carrier reaches neither contribution door — `carries()` routes it to the
		// baton path — so this is unreachable on the real path and is left as a no-op rather than
		// an error: stamping a position onto a party that has none would be the false statement.
		return
	}
	order := SigningOrder(r)
	att.Position = pos + 1 // 1-based for the eye; SigningPositionOf is 0-based
	att.RosterSize = len(order)
	att.Capacity = order[pos].Capacity
	// **Falling back to the fingerprint, never to a constant.** An unlabelled party is one the
	// convener did not name, and the honest block says which key signed rather than inventing a
	// person. `"Nib User"` on nine blocks is the defect this closes **in the signature**.
	//
	// **It is still open on the PAGE (/pending 317, 2026-08-30).** The quote routes render
	// `AppearanceLines()` off an attestation that never reached this function, so the visible
	// block still reads `Signer: Nib User` while the signature beneath it names the party.
	if lbl := order[pos].Label; lbl != "" {
		att.Signer = lbl
	} else {
		att.Signer = shortFingerprint(order[pos].Fingerprint)
	}
}

var (
	// ErrNotYourTurn: this party is in the roster and it is somebody else's turn.
	ErrNotYourTurn = errors.New("it is not this party's turn to sign")
	// ErrNotInRoster: this party is not a signing member of this ceremony at all.
	//
	// Distinct from ErrNotYourTurn because they are different facts about the user and lead to
	// different actions: waiting, versus holding the wrong invitation.
	ErrNotInRoster = errors.New("this party is not one of the ceremony's signers")
	// ErrPrefixMismatch: the signatures already on the document are not the roster prefix.
	ErrPrefixMismatch = errors.New("the signatures on this document are not the ceremony's signing order")
	// ErrPrefixUnproven: a signature in the prefix does not verify, or is not cross-bound.
	//
	// Separate from ErrPrefixMismatch because the identities can be exactly right while the
	// evidence is not — L3 and D23 both say "each one valid and cross-bound", and a check that
	// only compared identities would satisfy the sentence while missing half of it.
	ErrPrefixUnproven = errors.New("a signature already on this document does not prove what the roster requires")
	// ErrProceedingMismatch: a signature carries a commitment to a different ceremony, or to none.
	ErrProceedingMismatch = errors.New("this document's signatures are not all from this ceremony")
	// ErrNoSignaturePages: this document does not carry the signature pages its roster needs.
	//
	// A REFUSAL and never a fallback (P07.S06). The tempting behaviour is to place the block on
	// whatever page exists — which is the readme page, which is the overlap D25 exists to catch,
	// arrived at by the code that was fixing it.
	ErrNoSignaturePages = errors.New("this document has no signature page for this party's block")
	// ErrBlockOffThePage: the block's rect does not fit the target page's MediaBox.
	//
	// Named rather than clamped, because pdfcpu CLAMPS overflow silently — measured at P07.S08,
	// where it made an instrument blind to the very thing it was built to see. A clamp turns "the
	// block is off the page" into "the block is a different size", and only one of those is
	// visible to a reader of the finished document.
	ErrBlockOffThePage = errors.New("this party's block does not fit on the page it was placed")
	// ErrCeremonyComplete: every signing party has signed; there is no next contributor.
	ErrCeremonyComplete = errors.New("every signing party has already signed this document")
)

// NextContributor answers *whose turn is it* — the question form of L3.
//
// **The question form is not a convenience.** P06's own criterion promises the panel computes its
// enabled action from "the same function the server's L3 check uses"; a predicate that could only
// refuse would force that slice to retrofit a read-only query, which is two derivations of one
// rule and the ADR-009 shape this gate exists to avoid.
//
// It returns the roster entry whose contribution the document is waiting for, having first
// established that everything already on the document is the prefix before it.
func NextContributor(pdf []byte, r Roster) (RosterEntry, error) {
	return nextContributorFrom(sign.Verify(pdf), r)
}

// nextContributorFrom is NextContributor over a document already verified — see progressFrom.
func nextContributorFrom(st sign.Status, r Roster) (RosterEntry, error) {
	pr, err := progressFrom(st, r)
	if err != nil {
		return RosterEntry{}, err
	}
	if pr.Complete {
		return RosterEntry{}, ErrCeremonyComplete
	}
	return pr.Order[pr.Done], nil
}

// Progress is how far a ceremony's document has got, in the terms the gate already reasons in.
//
// **It carries no per-party rendering and no state words**: `Order` and `Done` are the two facts
// the walk below produces, and everything a surface wants — done / current / not yet reached — is a
// pure function of an index against them. That is the whole point (ADR-009). "Has party k signed"
// is already implemented three times in this tree and two of them use DIFFERENT rules —
// `Completeness` is set membership and this walk is a positional PREFIX, and they diverge the
// moment signature 2 belongs to roster party 3. A fourth derivation is the shape ADR-009 refuses,
// so a caller that wants per-party states derives them from these two fields and never re-walks.
type Progress struct {
	// Order is the signing order — `r.Entries` filtered on `Signs`, which is NOT the roster's own
	// order or its indices. The two diverge in every ceremony with a non-signing party.
	Order []RosterEntry
	// Done is how many signatures form a valid prefix of Order. Order[Done] is whose turn it is.
	Done int
	// Complete is Done == len(Order). Kept as a field rather than left to the caller's arithmetic
	// because `NextContributor`'s contract turns it into a named error, and two places computing
	// "finished" from a count is how they come to disagree.
	Complete bool
}

// ContributionProgress is the ONE walk (ADR-009). `NextContributor` is a thin reading of it, and
// so is any per-party surface.
//
// **Extracted at P04.S02 without changing a line of the walk**, so the error taxonomy every caller
// branches on — `ErrPrefixMismatch`, `ErrPrefixUnproven`, `ErrProceedingMismatch`,
// `ErrCeremonyComplete` — is the same taxonomy, produced in the same order, by the same
// comparisons. The alternative on offer was a second function that answers "has k signed" its own
// way; this repo already has three of those.
func ContributionProgress(pdf []byte, r Roster) (Progress, error) {
	return progressFrom(sign.Verify(pdf), r)
}

// progressFrom is ContributionProgress over the verification of the document, taken ONCE
// (/pending 711 R5-7). It used to call `sign.Verify(pdf)` for the state and then
// `ReadAttestations(pdf)`, which is `sign.Verify` again — ADR-041's full pdfcpu read gate and a
// hash per signature, twice, over a document a pinned peer chose up to the 128 MiB frame — and
// `coSignExchange` verified the same inbound a third time before consent. The exported doors
// verify once and call this; a caller that has already verified passes its Status.
func progressFrom(st sign.Status, r Roster) (Progress, error) {
	signing := SigningOrder(r)
	if len(signing) == 0 {
		return Progress{}, fmt.Errorf("%w: this roster has no signing parties", ErrPrefixMismatch)
	}
	// **A destroyed signature does not report itself as invalid — it VANISHES, and that is
	// measured.** Tampering with a signed document's body OFTEN leaves `sign.Verify` reporting
	// `unsigned` with zero signers; corrupting the `/Contents` blob leaves it `invalid`, also
	// with zero signers.
	//
	// **"Often", not "always", and the number is why.** This sentence read as a universal until
	// a 2026-09-09 deepdive sampled it: **35 `invalid` to 40 `unsigned` over 75 single-byte
	// flips** in a signed document's body. Which one you get is offset-dependent, so a body
	// tamper reaching `invalid` is ordinary rather than exceptional. Nothing below changes —
	// the `Invalid` refusal fires first and covers that half — but a reader taking the
	// universal at face value would conclude the refusal is unreachable from a body tamper,
	// and it is reachable roughly half the time (/pending 458). `ReadAttestations` iterates `st.Signers`, so in both cases it returns
	// an EMPTY slice and the per-attestation `Valid` check below cannot fire.
	//
	// So the reachable defence is the document's own state, asked here: `invalid` means a
	// signature blob is present and unparseable, which the attestations cannot see at all. A
	// document in that state can never become valid however many honest blocks are added to it,
	// so admitting a contribution onto it produces a file nobody can verify.
	//
	// **What this does NOT reach, stated rather than implied:** a body tamper that destroys the
	// only prior signature leaves the document looking `unsigned`, which at position 1 is a
	// legitimate state and indistinguishable from one. Catching that needs a per-hop continuity
	// check over the document's bytes, which `embed.go` records as unsolved and which S05 and
	// S06 inherit. L3 is about ORDER, and it says so here rather than appearing to cover it.
	if st.State == sign.Invalid {
		return Progress{}, fmt.Errorf("%w: this document carries a signature that cannot be "+
			"read, so what is already on it cannot be checked against the roster",
			ErrPrefixUnproven)
	}
	ats := Attestations(st, Proceeding{})
	if len(ats) > len(signing) {
		return Progress{}, fmt.Errorf("%w: the document carries %d signature(s) and the "+
			"ceremony has %d signing part(ies)", ErrPrefixMismatch, len(ats), len(signing))
	}
	for i, a := range ats {
		// Kept as defence and NOT as the reachable check — see the state test above. Measured:
		// no tamper this project can construct produces a signer with `Valid == false`, because
		// the library drops an unparseable signer rather than reporting one. It stays because
		// `SignerAttestation.Valid` is part of the type's contract and a future library that
		// honoured it would otherwise walk straight past here.
		if !a.Valid {
			return Progress{}, fmt.Errorf("%w: signature %d (%s) does not verify",
				ErrPrefixUnproven, i+1, shortFP(a.Fingerprint))
		}
		if !SameParty(a.Fingerprint, signing[i].Fingerprint) {
			return Progress{}, fmt.Errorf("%w: signature %d is %s and the roster's %s signer "+
				"is %s", ErrPrefixMismatch, i+1, shortFP(a.Fingerprint), ordinal(i+1),
				shortFP(signing[i].Fingerprint))
		}
		// **Cross-binding, and the FIRST signature is exempt — inverted at P07.S05, measured.**
		//
		// `Matched` means the signer's accepted peer is itself a valid signer on this document.
		// This rule was written as "all but the LAST" while `AcceptedPeer` named the wire peer,
		// which in a two-party exchange is the signer's successor — so the most recent signature
		// attested to somebody who had not signed yet.
		//
		// D22's amendment points it the other way: a signature accepts its PREDECESSOR
		// (`PredecessorOf`), so every signature after the first attests to a party who has
		// already signed, and the first accepts nobody because there is nobody before it. That is
		// C14 as amended in as many words — *"every signature that has a signing predecessor
		// reports Matched; the first signer reports its own state"*.
		//
		// Measured when it was still "all but the last": a four-party carry-route ceremony failed
		// at hop 2 with *"signature 1 attests to a peer who is not a valid signer of this
		// document"* — the first signer, exempt under the new direction and not under the old.
		if i > 0 && !a.Matched {
			return Progress{}, fmt.Errorf("%w: signature %d (%s) attests to a peer who is "+
				"not a valid signer of this document", ErrPrefixUnproven, i+1,
				shortFP(a.Fingerprint))
		}
		// **And the peer it names is its PREDECESSOR, not merely some signer** (/pending 807 R7).
		//
		// `Matched` asks whether the accepted party signed this document AT ALL, so a signature
		// naming its successor, or an earlier signer two places back, passed — measured: a roster
		// (a, b, c) where b named c and c named a read `Complete` with nobody vouching for a. The
		// readme printed into every ceremony document says "every signature after the first names
		// the signer before it", and this is the line that makes the sentence true of what the
		// gate admits rather than only of what Nib's own `StampCommitment` writes. Only a rostered
		// signer signing outside Nib can produce the shape. `signing[i-1]` is already proven to be
		// signature i-1's own signer by the identity check above on the previous pass.
		if i > 0 && !SameParty(a.AcceptedPeer, signing[i-1].Fingerprint) {
			return Progress{}, fmt.Errorf("%w: signature %d (%s) accepts %s, and the signer "+
				"before it is %s", ErrPrefixUnproven, i+1, shortFP(a.Fingerprint),
				shortFP(a.AcceptedPeer), shortFP(signing[i-1].Fingerprint))
		}
		// **A signature that names no proceeding is not from this one** (/pending 691 R7-4).
		//
		// This compared only where the signature carried a commitment, so a signature with a tag
		// this build reads and no `[NibRoster:…]` token was admitted into a proceeding that has
		// one — while `markOneProceeding` calls the same signature disqualifying, and the verifier
		// then refuses the finished document. The gate admitted what the verifier would not.
		// `UnreadTag` is the one excuse, as it is there: a newer tag's fields were not parsed, so
		// its commitment is uninterpreted rather than absent.
		if r.Commitment != "" && a.RosterHash == "" && !a.UnreadTag() {
			return Progress{}, fmt.Errorf("%w: signature %d (%s) commits to no proceeding and "+
				"this one is %s", ErrProceedingMismatch, i+1, shortFP(a.Fingerprint),
				shortFP(r.Commitment))
		}
		if r.Commitment != "" && a.RosterHash != "" &&
			!strings.EqualFold(a.RosterHash, r.Commitment) {
			return Progress{}, fmt.Errorf("%w: signature %d commits to proceeding %s and this "+
				"one is %s", ErrProceedingMismatch, i+1, shortFP(a.RosterHash),
				shortFP(r.Commitment))
		}
	}
	return Progress{Order: signing, Done: len(ats), Complete: len(ats) == len(signing)}, nil
}

// PredecessorOf names the signing party immediately BEFORE `me` in the roster, or "" when `me` is
// the first signer or is not a signing member (P07.S05, D22 as amended).
//
// **This is what a signature accepts, and it is not the wire peer.** `Attestation.AcceptedPeer`
// used to be set to whoever was on the other end of the socket, which is correct only while every
// carrier also signs. Under a carry route the wire peer is a non-signing convener, and a signature
// accepting THEM attests to somebody who never signs.
//
// **The PREVIOUS entry, not the next, and the direction is the whole of C14 as amended:** *"every
// signature that has a signing predecessor reports `Matched`; the first signer reports its own
// state"*. `crossBind` sets `Matched` when the accepted party is itself a valid signer **on this
// document**, and only a predecessor can be — a successor has not signed yet, so accepting forward
// would leave every signature unmatched until the one after it landed, and the last one unmatched
// forever. Measured: pointing this forward broke three two-party ceremony tests with *"peer's
// signature does not accept you"*.
//
// The first signer accepts "" and that is correct rather than a gap: there is nobody before them.
func PredecessorOf(r Roster, me string) string {
	signing := SigningOrder(r)
	i, ok := SigningPositionOf(r, me)
	if !ok || i == 0 {
		return ""
	}
	return signing[i-1].Fingerprint
}

// SigningOrder is the roster's signing parties, in roster order — the ONE door onto "who signs,
// and in what sequence" (ADR-009).
//
// The walk is three lines and it had three copies: `NextContributor`, `PredecessorOf` and
// `AdmitContribution` each filtered `e.Signs` for their own purpose. Three copies of a filter is
// not a crisis on the day it is written; it is the state ADR-009 describes, and P07.S06 was about
// to add a fourth for the block index. The predicate that decides a party's POSITION now decides
// it once, so a rule change reaches the placement, the prefix check and the refusal together.
func SigningOrder(r Roster) []RosterEntry {
	out := make([]RosterEntry, 0, len(r.Entries))
	for _, e := range r.Entries {
		if e.Signs {
			out = append(out, e)
		}
	}
	return out
}

// SigningPositionOf is a signing party's 0-based place in that order, and whether they hold one.
//
// **This is what a visible block's index must come from (D25, P07.S06).** It is NOT
// `len(sign.Verify(pdf).Signers)`, which was the old rule and is wrong three ways the plan names:
// an invisible contribution burns a slot, the count can go DOWN when a signature blob will not
// parse (a destroyed signature VANISHES rather than reporting invalid — see NextContributor), and
// a foreign approval signature shifts the origin. A party's position in the roster is a fact about
// the ceremony; a count of signatures on a file is a fact about the file.
func SigningPositionOf(r Roster, fp string) (int, bool) {
	for i, e := range SigningOrder(r) {
		if SameParty(e.Fingerprint, fp) {
			return i, true
		}
	}
	return 0, false
}

// InRoster reports whether a fingerprint is a party to this ceremony at all — signing or not.
//
// **What replaces "the document was signed by the connected peer" inside a ceremony (P07.S05).**
// That check conflated the signer with the socket, which holds only while every carrier signs. The
// honest residue is that the party on the other end is a party to THIS proceeding: the TLS pin
// still says who they are, and L3's prefix rule still says the signatures are the roster's, so
// what this adds is that the two belong to the same ceremony.
func InRoster(r Roster, fp string) bool {
	for _, e := range r.Entries {
		if SameParty(e.Fingerprint, fp) {
			return true
		}
	}
	return false
}

// AdmitContribution answers *may I contribute now* — the refusal form, over the same predicate.
//
// `me` is the local party's hex SPKI fingerprint.
func AdmitContribution(pdf []byte, r Roster, me string) error {
	return admitContributionFrom(sign.Verify(pdf), r, me)
}

// admitContributionFrom is AdmitContribution over a document already verified — the form
// `coSignExchange` calls, because it has verified the inbound for its own checks and a second
// verify of the same bytes answers nothing new (/pending 711 R5-7).
func admitContributionFrom(st sign.Status, r Roster, me string) error {
	next, err := nextContributorFrom(st, r)
	if err != nil {
		return err
	}
	if SameParty(next.Fingerprint, me) {
		return nil
	}
	// In the roster but not next, versus not in it at all: two different facts about the user,
	// and only one of them is answered by waiting.
	for _, e := range r.Entries {
		if SameParty(e.Fingerprint, me) {
			if !e.Signs {
				return fmt.Errorf("%w: %s is in this ceremony's roster as a non-signing party",
					ErrNotInRoster, shortFP(me))
			}
			return fmt.Errorf("%w: the document is waiting for %s and this is %s",
				ErrNotYourTurn, shortFP(next.Fingerprint), shortFP(me))
		}
	}
	return fmt.Errorf("%w: %s is not in this ceremony's roster", ErrNotInRoster, shortFP(me))
}

func shortFP(fp string) string {
	if len(fp) > 12 {
		return fp[:12] + "…"
	}
	if fp == "" {
		return "(none)"
	}
	return fp
}

func ordinal(n int) string {
	switch {
	case n%100 >= 11 && n%100 <= 13:
		return fmt.Sprintf("%dth", n)
	case n%10 == 1:
		return fmt.Sprintf("%dst", n)
	case n%10 == 2:
		return fmt.Sprintf("%dnd", n)
	case n%10 == 3:
		return fmt.Sprintf("%drd", n)
	}
	return fmt.Sprintf("%dth", n)
}
