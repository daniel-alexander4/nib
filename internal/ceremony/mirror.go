package ceremony

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"nib/internal/atomicfile"
	"nib/internal/pdfops"
	"nib/internal/sign"
)

// The on-disk mirror: ~/nib/ceremonies/<id>/ (D20, D29).
//
// A ceremony can outlive a sitting — a party is interrupted, closes Nib, and comes back —
// so the record and the document in flight are written beside each other under the
// ceremony's own id. The id is what makes "continue" name a ceremony rather than guess at
// one.
//
// **What must never be written here is the invitation secret** (D29). The secret lives in
// the vault, which is sealed to the user's SSH key; this directory is ordinary files under
// the user's home. A test that asserts the vault *contains* the secret cannot see a copy
// left on disk beside the document, which is why the check that matters is an absence
// check over this directory.

// idPattern is what a ceremony id must look like before it is allowed near a path.
//
// The id comes out of a record, and a record can arrive from another party — so it is
// attacker-controlled input being used to build a directory name. 32 hex characters and
// nothing else: no separators, no dots, no room for traversal. Validated rather than
// escaped, because a validator has one answer and an escaper has a list of cases.
var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ErrBadID is returned for an id that cannot safely name a directory.
var ErrBadID = errors.New("ceremony id is not 32 hex characters")

// ValidID is the ONE door for the rule above (ADR-009) — /pending 308.
//
// **It is exported for a caller P08.S05 will have and does not have yet, and saying so is the
// point.** `idPattern` is unexported and reached from `MirrorDir` and `ListStored`, so every site
// that builds a path from a ceremony id must be inside `internal/ceremony` to be safe; S05 puts
// the id into a delivered filename under `~/nib/`, written from `internal/server`. Until that
// lands, a named search (`grep -rn 'ceremony.ValidID' --include=*.go .`) returns **no caller
// outside this package** — corrected 2026-08-30, because the first draft of this comment wrote a
// scheduled need in the present tense, which is the same thing as a doc comment that has gone
// stale, arriving pre-stale.
//
// **What this does NOT claim.** The traversal exposure was already closed: `MirrorDir` refuses
// before `filepath.Join` is ever reached, at all five path sites, and `TestTheMirrorRefusesAnUnsafeID`
// drives it. The reason the rule also belongs in `Record.Verify` is ORDERING, not path safety —
// see the call there.
func ValidID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrBadID, id)
	}
	return nil
}

// ErrMirrorDamaged reports a stored ceremony whose document does not match its own record.
//
// Its own sentinel because the alternative sentence is an accusation: without it the
// mismatch surfaces at CheckDocument as "these are not the same document", which describes a
// counterparty substituting a file. This one says the copy on THIS machine is damaged, which
// is what actually happened and what the user can act on.
var ErrMirrorDamaged = errors.New("this ceremony's stored document does not match its record")

// liveDir is the folder under the store root that holds live ceremonies.
const liveDir = "ceremonies"

// MirrorDir returns the directory for a ceremony, under root (normally ~/nib). A relative root is
// refused (`storeDir`).
func MirrorDir(root, id string) (string, error) {
	if err := ValidID(id); err != nil {
		return "", err
	}
	return storeDir(root, liveDir, id)
}

// WriteMirror creates the ceremony's directory and writes the record and the document.
//
// The record is written as JSON beside the document rather than only inside it: a party
// resuming needs to know which ceremony a file belongs to before opening the PDF, and
// reading a PDF attachment to find out is a slower answer to a question the directory
// name already half-answers.
func WriteMirror(root string, r Record, pdf []byte) (string, error) {
	dir, err := MirrorDir(root, r.ID)
	if err != nil {
		return "", err
	}
	// **A different proceeding may not overwrite this one (/pending 318).**
	//
	// `ValidID` constrains the id's SHAPE and nothing constrains its VALUE: `NewID`'s 128 random
	// bits are a convention, and `Record.ID` is a plain signed field a convener running its own
	// binary sets freely. So a convener who shares a roster with the victim can mint ceremony Y
	// with `Y.ID = X.ID` — 32 valid hex, passing every check /pending 308 added — and the victim's
	// hop-time write then overwrites `~/nib/ceremonies/<X.ID>/`. For a non-convener that directory
	// is the SOLE durable copy of the document carrying their own signature (P08's C11 pin), so it
	// destroys a signature they already made, on a ceremony whose convener is somebody else.
	//
	// `RosterHash` is the discriminator because it is the only candidate that is all three of:
	// derivable from `record.json` alone, exactly what `ConvenerSig` signs, and covering every
	// axis — version, convener, id, DocHash, intent, expires and every roster entry. `ConvenerCert`
	// is shared by two ceremonies of one convener; `DocHash` and `Expires` are single axes inside
	// RosterHash that two proceedings can share. `MatchesRecord` already owns the sentence for
	// this comparison, and `TestOneInvitationMatchesExactlyOneRecord` already refuses a convener
	// running two chains under one id — this is the same rule at the storage door.
	//
	// **Placed before MkdirAll and before any write.** Lower down it would return an error with
	// `document.pdf` already clobbered and, since v1.117.271, the sidecar already unlinked.
	if err := refuseDifferentProceeding(dir, r); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	b, err := r.Encode()
	if err != nil {
		return "", err
	}
	// **The DOCUMENT first, then the record — the order is the commit point (P07.S02a).**
	//
	// C22 says the mirror is written "before the HTTP response returns", which is a
	// durability claim. Two bare os.WriteFile calls do not make it: they return before the
	// bytes reach the disk, so on the crash C22 exists for, a write that REPORTED success can
	// be absent or truncated.
	//
	// Worse was the ordering. With record.json first, a crash between the two left
	// (record, nil, nil) from ReadMirror — indistinguishable from a deliberately
	// document-less mirror, which WriteMirror itself creates when pdf is nil. A resuming
	// party could not tell "no document yet" from "the document was lost". Writing the
	// document first makes the record's presence mean "both are here": the record is the last
	// thing to land, so a torn write leaves a directory with no record, which ReadMirror
	// reports as an ordinary miss.
	if pdf != nil {
		// **The sidecar is UNLINKED BEFORE the document is written (/pending 321).**
		//
		// The document-then-record ordering below is a FIRST-WRITE argument — P08.S01's own scope
		// said so in advance: *"WriteMirror's document-then-record ordering is a first-write
		// argument that does not survive a third file"*. S02 then added the third file and the
		// warning did not travel. At hop 2 or later `record.json` and `document.sha256` both
		// already exist, so a crash between the document and the sidecar leaves a COMPLETE, VALID
		// document beside the PREVIOUS hop's checksum — and `ReadMirror`'s unconditional sidecar
		// check then reports `ErrMirrorDamaged` permanently, which is a false accusation against
		// the user's own disk with no repair path.
		//
		// Removing it first makes the torn state "no sidecar", which `ReadMirror` already tolerates
		// by design and says so at the line: mirrors written before S02 have none, and it is a
		// damage detector rather than an access control. So the window costs the detector for one
		// document and never the document.
		//
		// Best-effort: a sidecar that is already absent is the ordinary case at hop 1, and a remove
		// that fails leaves the old behaviour rather than blocking the write.
		// **The descent check, and it runs BEFORE the unlink because the old document is what it
		// reads** (/pending 437).
		if err := refuseRewind(dir, pdf); err != nil {
			return "", err
		}
		_ = os.Remove(filepath.Join(dir, "document.sha256"))
		if err := atomicfile.WriteDurable(filepath.Join(dir, "document.pdf"), pdf, 0o600); err != nil {
			return "", err
		}
	}
	// 0600 on both: these are the documents of a signing in progress, and the directory is
	// under the user's home where the default umask would otherwise make them world-readable
	// on a shared machine.
	//
	// **Windows note, stated rather than assumed:** Go's os maps perm only to the read-only
	// attribute there and inherits ACLs, so this mode is a no-op on the platform build.sh
	// ships for. The vault survives that because it is AES-GCM sealed; the mirror has no such
	// fallback, and D29's reasoning for keeping the invitation SECRET out of this directory
	// is what carries the weight instead.
	// **The sidecar, and it is the check `DocHash` cannot be (P08.S02, C02).**
	//
	// `ReadMirror`'s hash comparison is gated on the document being UNSIGNED, and that limit is
	// correct and load-bearing: `DocHash` is a convene-time identity, a visible signature adds a
	// widget annot, and `ContentDigest` covers `/Annots` — so from the first signature the document
	// legitimately stops hashing to it. The consequence, stated at that gate, is that from hop 2
	// onward the mirror is stored **with no self-check at all**.
	//
	// That is exactly the window C02 is about. Truncating a signed document at a PRIOR `%%EOF`
	// yields a well-formed PDF one revision short: it parses, `sign.Verify` reports Valid with
	// fewer signers, and nothing notices. A byte hash of the file as written catches it, and a byte
	// hash is right here for the reason it is wrong for `DocHash` — this is a local self-check over
	// one byte stream, not an identity a remote party must recompute through pdfcpu.
	//
	// Written BETWEEN the document and the record, so `record.json` is still the commit point.
	if pdf != nil {
		sum := sha256.Sum256(pdf)
		if err := atomicfile.WriteDurable(filepath.Join(dir, "document.sha256"),
			[]byte(hex.EncodeToString(sum[:])), 0o600); err != nil {
			return "", err
		}
	}
	if err := atomicfile.WriteDurable(filepath.Join(dir, "record.json"), b, 0o600); err != nil {
		return "", err
	}
	return dir, nil
}

// ErrMirrorRewind is the refusal for a document that would replace the stored one with something
// it is not an extension of.
var ErrMirrorRewind = errors.New("this ceremony's document would go backwards")

// refuseRewind refuses a write that does not EXTEND the document already in this mirror
// (/pending 437).
//
// # What it closes
//
// `ReadMirror`'s `DocHash` comparison runs only while the document is UNSIGNED — from the first
// signature the document legitimately stops hashing to a convene-time identity — and the
// `document.sha256` sidecar is a damage detector that anyone able to truncate the document can also
// delete. Measured: a signed mirror truncated at a prior `%%EOF` with the sidecar removed reads back
// clean, and so does a rewind all the way to the convened bytes. That is a decided limitation about
// a mirror nothing authorised from (ADR-013), and it is tolerated on the READ side deliberately —
// `TestATruncatedMirrorWithNoSidecarReadsCleanAndThatIsTheSTATEDBoundary` pins it.
//
// What was never decided is that a rewind may be made CANONICAL. `WriteMirror` refused nothing
// about length or descent, so a one-off rewind became the stored document with a freshly written
// sidecar, and every later hop proceeded from it. This is that door.
//
// # Why it compares the stored DOCUMENT and not a widened sidecar
//
// The item proposed widening `document.sha256` to `<hex-sha256> <decimal-len>` and checking
// `sha256(new[:oldLen]) == oldHash`. That works and it carries a mixed-version hazard the item
// names: `ReadMirror` compares the sidecar's WHOLE contents against the hex digest, so a
// new-format sidecar read by a downgraded binary reports `ErrMirrorDamaged` on a mirror that is
// perfectly good — a false accusation about the user's own disk, with no repair path.
//
// None of that is needed, because **the old document is still on disk at this point**: the unlink
// above removes the sidecar, and `atomicfile.WriteDurable` has not yet replaced `document.pdf`. So
// the check reads the bytes it is descending from directly, and there is no format to change and
// nothing for an older binary to misread.
//
// **Streamed, in 64 KiB, so it never holds the old document.** ADR-005 caps a document at 512 MiB
// and reading one whole would double this call's peak for no reason. What it costs is one
// sequential read of a file the same call is about to replace with a durable write of the same
// magnitude.
//
// # Local damage must NOT refuse, which is `refuseDifferentProceeding`'s rule one door over
//
// An absent or unreadable stored document allows the write. Refusing would brick the ceremony with
// no repair path, and an attacker who can make the old document unreadable can equally delete it —
// the same reasoning that file already applies to a corrupt `record.json`. Hop 1 and a
// document-less mirror both arrive here with nothing stored, and both are ordinary.
func refuseRewind(dir string, pdf []byte) error {
	f, err := os.Open(filepath.Join(dir, "document.pdf"))
	if err != nil {
		return nil // nothing stored yet: hop 1, or a mirror written without a document
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	off := 0
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			if off+n > len(pdf) || !bytes.Equal(buf[:n], pdf[off:off+n]) {
				return fmt.Errorf("%w: the copy being written is not an extension of the one this "+
					"machine already holds, so a later hop would proceed from a document earlier "+
					"than the one it already has", ErrMirrorRewind)
			}
			off += n
		}
		if rerr != nil {
			return nil // EOF, or a read fault: local damage does not refuse — see above
		}
	}
}

// recordNamesItsDirectory refuses a stored record whose ceremony id is not the folder it came out
// of (/pending 439).
//
// **`Verify` cannot catch this, and that is why it needs its own line.** A record is self-anchored:
// it verifies against its own contents, so a record for ceremony B copied into ceremony A's folder
// verifies perfectly. `id` and `r.ID` are two identities in one read with nothing tying them —
// `Stored` carries the same pair, taking `ID` from the directory name and `Intent`, `Expires` and
// `Roster` from the record.
//
// **Two places the difference is load-bearing.** `convenerInvitationFor` keys
// `v.CeremonySecret(rec.ID, fp)` on the RECORD's id, so a record for B in directory A yields B's
// live channel secrets to a convener who asked about A — and every gate on that route
// (`convenedByMe`, the deadline, roster membership) passes, because they all read `rec`. And
// `closeOutEnded` moves `st.ID`, the directory name, while `roundIsFinished` reads `endedBy(rec.ID)`
// and `wasDelivered(rec.ID, …)` — so "is the round finished" would be decided from markers in a
// different folder from the one being moved.
//
// **No legitimate flow produces a difference, and that is a search rather than a look.**
// `record.json` has exactly one writer in the tree — `WriteMirror`, into `MirrorDir(root, r.ID)`
// (grep `"record.json"` under internal/, three readers and that one writer) — and the only rename
// is `MoveEnded`, `~/nib/ceremonies/<id>` → `~/nib/ended/<id>`, which preserves the name.
//
// **It says nothing about the record it found**, for `refuseDifferentProceeding`'s stated reason:
// naming the other proceeding would turn a refusal into a disclosure oracle for whoever provoked it.
func recordNamesItsDirectory(id string, r Record) error {
	if r.ID == id {
		return nil
	}
	return errors.New("this ceremony's stored record belongs to a different proceeding than the " +
		"folder it is in")
}

// ReadMirror loads a ceremony back off disk.
func ReadMirror(root, id string, now time.Time) (Record, []byte, error) {
	dir, err := MirrorDir(root, id)
	if err != nil {
		return Record{}, nil, err
	}
	return readMirrorAt(dir, id, now, false)
}

// ReadMirrorToEnd is ReadMirror for the operations that END or READ BACK a ceremony: stop, the close-out, the end-state
// attestation. A mirror written under a retired digest rule (5 or 6) is read — its stored bytes are still checked
// against the checksum beside them, which is what detects a damaged copy — but its document is not compared with the
// record's DocHash, because this build cannot compute that rule (D1, P02.S08). Every operation that would CONTINUE the
// ceremony stays on ReadMirror and is refused with the skew — for an UNSIGNED mirror only: a signed mirror's rule is
// not checked here at all (its signatures, not DocHash, bind the parties), so continuing a signed ceremony of a
// retired rule is refused where its document ARRIVES (checkArrival → RequireComputableRule), not on the sending
// side. That is a declared gap of ADR-174 §1.
func ReadMirrorToEnd(root, id string, now time.Time) (Record, []byte, error) {
	dir, err := MirrorDir(root, id)
	if err != nil {
		return Record{}, nil, err
	}
	return readMirrorAt(dir, id, now, true)
}

// ReadMirrorFor reads this machine's stored copy of the proceeding `named` describes — the live folder first, then
// `~/nib/ended/<id>` and any numbered folder `CloseOutMirror` set aside beside it — and reports whether an ended
// folder answered.
//
// **Its reader is the surface for a document that came back (PLAN-returned-document P03.S03)**, and a dispute is asked
// after a ceremony ends, by which time ADR-012 has moved its folder; `ReadMirror` alone would find nothing exactly when
// somebody looks. The same argument as `readTerminationAt`'s fallback, in one door so neither copy can stop falling
// back. Every check `ReadMirror` makes runs on whichever folder answers, because both go through `readMirrorAt`.
//
// **A folder holding a DIFFERENT proceeding is passed over, never answered** (`ErrDifferentProceeding` when nothing
// else answers). An id is a plain field anyone can mint (see `WriteMirror`), and `refuseDifferentProceeding` guards only
// the live folder, so after a close-out another proceeding can take the same id there while this one sits in `ended/`.
// And the roster is compared BEFORE damage is reported: a damaged copy of someone else's proceeding is not this
// document's copy, so it is never described as one. A record that will not verify cannot say whose it is; its error
// is returned only when no folder holds this proceeding.
func ReadMirrorFor(root string, named Record, now time.Time) (pdf []byte, ended bool, err error) {
	want, err := named.RosterHash()
	if err != nil {
		return nil, false, err
	}
	live, err := MirrorDir(root, named.ID)
	if err != nil {
		return nil, false, err
	}
	moved, err := endedDirs(root, named.ID)
	if err != nil {
		return nil, false, err
	}
	dirs := append([]string{live}, moved...)
	var unknown error
	different, empty := false, false
	for i, dir := range dirs {
		// Only an ENDED folder is read to end (D1, P02.S08): a live one can still be continued, so a retired digest rule
		// there is the older-nib skew and the copy route says so.
		r, pdf, rerr := readMirrorAt(dir, named.ID, now, i > 0)
		if errors.Is(rerr, fs.ErrNotExist) {
			continue
		}
		if r.ID == "" { // the record itself failed: nothing says which proceeding this folder holds
			if unknown == nil {
				unknown = rerr
			}
			continue
		}
		if got, herr := r.RosterHash(); herr != nil || !bytes.Equal(got, want) {
			different = true
			continue
		}
		if rerr == nil && len(pdf) == 0 {
			// This proceeding's record with no document beside it — a state `WriteMirror` accepts and no production caller
			// writes (the document lands before the record, and the close-out is one rename). It holds no copy to hand
			// over, so the other folder is asked; with nothing there it is reported as damage, which is what the route
			// called an empty copy before this door existed (the P03 phase-close review).
			empty = true
			continue
		}
		return pdf, i > 0, rerr
	}
	switch {
	case empty:
		return nil, false, fmt.Errorf("%w: its record has no document beside it", ErrMirrorDamaged)
	case unknown != nil:
		return nil, false, unknown
	case different:
		return nil, false, fmt.Errorf("%w: the ceremony stored under this id is another proceeding", ErrDifferentProceeding)
	}
	return nil, false, fs.ErrNotExist
}

// readMirrorAt is ReadMirror's body over a resolved folder — the live one or the ended one.
func readMirrorAt(dir, id string, now time.Time, toEnd bool) (Record, []byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, "record.json"))
	if err != nil {
		return Record{}, nil, err
	}
	r, err := Decode(b)
	if err != nil {
		return Record{}, nil, err
	}
	// **Verified, because this file is attacker-controlled input and the record read out of
	// it is a root of trust.** MirrorDir's own comment already says the id "comes out of a
	// record, and a record can arrive from another party"; the same is true of the record
	// itself once anything can write here — a co-tenant, a synced home, malware, and from
	// P07.S05 a record that arrived over the wire. The convene route re-mints invitations
	// from this record's roster and commitment, so an unverified one is a record nobody checked.
	//
	// **What this verification is, stated exactly, because this comment overstated it
	// (/pending 437).** It used to say an unverified record "lets someone else choose what the
	// convener hands out", which reads as though `Verify` refuses an attacker's record. It does
	// not: `Record.Verify` checks the signature with `r.ConvenerCert`, carried in the same file,
	// and asks only that the signer be on the roster that same file supplies. It is an
	// INTERNAL-CONSISTENCY check — a record minted whole by somebody else verifies perfectly. The
	// gate that actually refuses one on the re-issue route is `convenedByMe`
	// (`internal/server/convene.go`, P04.S03). This check is still worth having, for what it does
	// catch: a record that has been TAMPERED with rather than replaced.
	//
	// Every other production reader of a Record verifies before acting on it
	// (checkCeremonyDeadline, CheckDocument). This was the site where that rule was not
	// applied — one rule, one of two places. `now` is threaded rather than read here for the
	// reason the rest of this package threads it: a clock read inside a verdict is
	// nondeterminism reaching a decision.
	if err := r.Verify(now); err != nil {
		return Record{}, nil, fmt.Errorf("this ceremony's stored record does not verify: %w", err)
	}
	if err := recordNamesItsDirectory(id, r); err != nil {
		return Record{}, nil, err
	}
	pdf, err := os.ReadFile(filepath.Join(dir, "document.pdf"))
	if err != nil && !os.IsNotExist(err) {
		return r, nil, err
	}
	// **The bytes are checked against the record that names them (P07.S02a).**
	//
	// Before this, a truncated or half-written document.pdf came back as (record, bytes, nil)
	// — success — and nothing compared them, though the record carries DocHash precisely so
	// that a later party can. A resuming party would then fail at CheckDocument with "these
	// are not the same document", which is an accusation against a counterparty about damage
	// that happened on this machine's own disk.
	//
	// Reported as a distinct error rather than by returning the bytes: a caller that gets
	// (record, damaged-bytes, nil) has no way to tell.
	// **Only while the document is UNSIGNED, and that limit is the point.**
	//
	// DocHash is a convene-time identity. Measured at P07.S02: ContentDigest covers each
	// page's /Annots, a VISIBLE signature adds a widget annot, and the production path signs
	// visibly — so from the first signature onward the document in flight legitimately does
	// NOT hash to what the record says. An unconditional check here would refuse every
	// mirror from hop 2 on, which is the resumption case the mirror exists for.
	//
	// So this catches the case it can: a convened document that was torn or truncated on the
	// way to disk, before anybody signed. Past that point the mirror is stored without a
	// self-check, and saying so is better than implying a coverage it has not got.
	//
	// **The per-hop continuity that would replace it DOES NOT EXIST, and this comment used to say
	// it was "S05's carry route" (/pending 437).** `p2p.Carry` is a routing verb: its
	// `bytes.HasPrefix(final, pdf)` compares against bytes the carrier is holding in memory for
	// that one hop, so it survives no process boundary and reads nothing from disk. A named search
	// for anything that would chain hops across restarts — `PrevHash`, `PriorHash`, `ParentHash`,
	// `prevHop`, `hopHash`, `lineage` — returns **zero** hits in internal/ and cmd/. The two
	// neighbouring comments have it right: `p2p/l3.go` calls it unsolved and `ceremony/embed.go`
	// calls it "NOT this slice's". This one was the odd one out.
	// **The sidecar check runs UNCONDITIONALLY, signed or not (P08.S02, C02).** It is the half the
	// `DocHash` comparison below cannot cover, and it covers the case that matters: a mirror
	// written at hop 2 or later, which is every mirror a resumption actually reads.
	//
	// **A missing sidecar is tolerated**, and that is deliberate rather than a hole. Mirrors written
	// before this slice have none, and refusing them would strand ceremonies that are in flight the
	// day it ships. It is a damage detector and not an access control: anyone who can truncate the
	// document can delete the sidecar, and `ReadMirror`'s own distinction — damage on this machine
	// versus an accusation about a counterparty — is what it serves.
	if len(pdf) > 0 {
		if want, rerr := os.ReadFile(filepath.Join(dir, "document.sha256")); rerr == nil {
			got := sha256.Sum256(pdf)
			if hex.EncodeToString(got[:]) != strings.TrimSpace(string(want)) {
				return r, nil, fmt.Errorf("%w: its stored bytes do not match the checksum written "+
					"beside them, so the copy on this machine was damaged or truncated after it "+
					"was written", ErrMirrorDamaged)
			}
		}
	}
	// **`HasSignatureBlob`, not `Verify(...).State == Unsigned`** (`/pending 456`). ADR-013
	// describes its three gates as one rule reaching three callers, and they were spelled two
	// ways. `ceremonyid.go` argues the right one at its own line: `Verify` answers "is there a
	// valid signature", and what this needs is "is there a signature at all", because treating a
	// signed document as unsigned here produces a tampering accusation for a library divergence.
	//
	// **The two now give the same answer, and that is why converting is safe rather than a
	// behaviour change.** `/pending 453` put a blob check on `Verify`'s error path, so it returns
	// `Unsigned` exactly when `signatureBlobPresent` is false — which is what `HasSignatureBlob`
	// is. Measured before converting: 43 single-byte flips of a real signed document, zero
	// disagreements. The disagreement 456 was filed for was 453's defect; what was left was two
	// spellings of one rule with nothing keeping them equal.
	if len(pdf) > 0 && !sign.HasSignatureBlob(pdf) {
		// The rule before the number (D32, /pending 725): a record written under another
		// content-digest rule is a version skew, never a damaged copy.
		// Reading to END a ceremony asks the record-level question (a retired rule is a record); anything that
		// would CONTINUE it asks the computing one (a retired rule is the skew, wire code 18).
		skew := digestRuleComputable
		if toEnd {
			skew = digestRuleSkew
		}
		if err := skew(r); err != nil {
			return r, nil, err
		}
		if toEnd && pdfops.ContentDigestRuleRetired(r.DigestVersion) {
			// A retired rule cannot be recomputed here; the checksum above has already caught a damaged copy.
			return r, pdf, nil
		}
		got, herr := DocumentHashFor(pdf, r)
		if errors.Is(herr, pdfops.ErrPageTreeAmbiguous) || errors.Is(herr, pdfops.ErrDigestUnaffordable) {
			// Named, never "damaged" (/pending 755): the copy is intact, and it is the document's
			// own page tree that two readers order differently — true of every copy of it, so
			// telling the user this machine's copy was damaged sends them after the wrong fault.
			return r, nil, fmt.Errorf("the stored document cannot be checked against its record: %w", herr)
		}
		if herr != nil {
			return r, nil, fmt.Errorf("%w: its document will not parse: %v", ErrMirrorDamaged, herr)
		}
		if got != r.DocHash {
			return r, nil, fmt.Errorf("%w: the stored document hashes to %s and this ceremony's "+
				"record was written for %s, so the copy on this machine is damaged or incomplete",
				ErrMirrorDamaged, short(got), short(r.DocHash))
		}
	}
	return r, pdf, nil
}

// RemoveMirror deletes a ceremony's directory.
//
// **It is the convene ROLLBACK's verb and never the close-out's** (ADR-012). Its one production
// caller is `unconvene` (`internal/server/convene.go`): a convene whose commit failed never
// produced a contribution, so there is nothing in the directory to preserve. A ceremony that has
// ENDED — completed, declined, expired, abandoned or left — is moved to `~/nib/ended/` by
// `CloseOutMirror` and nothing deletes it, because on every machine but the convener's this
// directory holds the only copy of that party's own signature. A second caller here is a new
// decision and supersedes that ADR.
//
// `os.RemoveAll`, so it takes whatever else is in the directory with it — including any leftover
// `.nib-*.tmp` from an interrupted `atomicfile` write, which nothing else sweeps.
func RemoveMirror(root, id string) error {
	dir, err := MirrorDir(root, id)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// The listing (P08.S03) — what a resumed Nib can say about the ceremonies on this machine.

// LoadState classifies what happened when one stored ceremony was read.
//
// **Four outcomes, not two, and the reason is that three of them brick a ceremony while looking
// alike.** `ReadMirror` collapses every failure into one error and its only production caller then
// collapses that into one 404, so a Nib update mid-ceremony — which moves `FormatVersion` and makes
// `Verify` refuse — is indistinguishable from a forged record and from a directory the user deleted.
// Each of those wants a different sentence and a different remedy, and one of them (skew) must stay
// PRUNABLE, which a verdict of "does not verify" would forbid.
type LoadState string

const (
	// LoadOK: the record read and verified.
	LoadOK LoadState = "ok"
	// LoadAbsent: a directory with no record.json. Ordinary — `WriteMirror` writes the record
	// LAST, so this is also what a torn write leaves, and both mean "nothing usable here yet".
	LoadAbsent LoadState = "absent"
	// LoadUnparseable: record.json exists and is not a record. Local damage.
	LoadUnparseable LoadState = "unparseable"
	// LoadVersionSkew: written by a Nib whose record format this build does not know. **Not
	// damage and not forgery** — the vault says the equivalent in plain language rather than
	// accusing anyone (`checkContentsVersion`), and this is that sentence for the mirror.
	LoadVersionSkew LoadState = "version-skew"
	// LoadUnverifiable: it parsed, and its convener signature, canonical form, roster bound or
	// deadline ceiling did not hold. This is the one that IS an accusation, and it is the only
	// one of the four that should read as one.
	LoadUnverifiable LoadState = "unverifiable"
)

// Stored is one ceremony as the listing reports it.
//
// **The document is never opened to build this.** Measured at the P08.S01 deepdive: `ReadMirror`
// costs 10 ms at 100 pages, 69 ms at 500 and 195 ms at 1000 — superlinear, on text-only fixtures —
// because it runs `sign.Verify` and, while unsigned, a full `ContentDigest`. At fifty stored
// ceremonies that is seconds on a request path. So the listing answers from `record.json` alone.
//
// **Which is why it carries no signature count and no "next action".** Those need the document, and
// the honest split is that the list says which ceremonies exist and the detail comes when one is
// opened. D24's *"2 of 4 signed — waiting for Amir"* is a panel line about ONE ceremony, and the
// panel can afford to open one.
type Stored struct {
	ID    string    `json:"id"`
	State LoadState `json:"state"`
	// Reason is the sentence for a non-OK state, already written for a person.
	Reason string `json:"reason,omitempty"`
	// Ended is the attested end state — "declined" or "completed" — or "" when the proceeding
	// carries no termination (P08.S04b).
	//
	// **A FIELD, not a fifth `LoadState`, and the distinction is the point.** `LoadState`
	// classifies how the *load* went — absent, unparseable, version-skewed, unverifiable. Whether
	// the proceeding has ended is a fact about the ceremony, not about reading it, and folding the
	// two would make "this ended cleanly" indistinguishable from "this would not load".
	//
	// **Empty means UNKNOWN, never live.** A convener that ends a proceeding and does not mint an
	// object is indistinguishable from one still deciding, and this object cannot bind a convener
	// — so no surface may render absence as "still running".
	Ended string `json:"ended,omitempty"`
	// Me is this machine's own fingerprint, when it was recorded — the ONE thing about a ceremony
	// that a reader without a vault cannot work out for itself (P06.S02).
	//
	// **Empty means UNKNOWN, never "you are not a party."** A ceremony mirrored before the marker
	// shipped has none, and its user is still a party; a panel reading the empty string as absence
	// would tell every one of them they are looking at somebody else's proceeding. The two states
	// a surface must keep apart are "we do not know which of these is you" and "you are not on
	// this roster", and only the first is expressible here.
	//
	// It is a fingerprint rather than a roster index because everything else keys on the
	// fingerprint, and because an index is a second derivation that goes wrong the moment a roster
	// is read in a different order.
	Me string `json:"me,omitempty"`
	// Name is THIS machine's label for the proceeding, and it is local: unsigned, never on the
	// wire, and not a fact about the agreement — see `nameFile`. Empty means unnamed, and the
	// panel falls back to the Intent, which is the recital and is signed.
	Name string `json:"name,omitempty"`
	// Convener is the fingerprint of the party that signed this record — the one fact a panel
	// needs to know whether THIS machine may act on the ceremony as its convener (/pending 353).
	//
	// **It exists because a delivery round is convener-only and nothing published said who that
	// was.** `Me` tells a reader which party it is; without this there is nothing to compare it
	// to, so a panel could only offer the round to everybody and let the server refuse — and the
	// server's refusal is *"Nib no longer holds the invitation secret"*, which is true, useless
	// to a non-convener, and indistinguishable from a ceremony whose secrets were cleaned up.
	//
	// **Empty means UNKNOWN, never "you are not the convener"**, exactly as `Me` is unknown
	// rather than absent — a record whose `ConvenerCert` will not parse, or whose signer is not
	// on its own roster, yields no fingerprint here, and a surface must not read that as a
	// negative answer about the reader.
	//
	// Read through `Record.Convener`, which is the one definition of who convened a ceremony
	// (ADR-009); this is not a second derivation from `ConvenerCert`.
	Convener string `json:"convener,omitempty"`
	// Verification is what this machine observed about the spoken check on this ceremony's hop
	// (D5, P02.S04). Nil when this machine has no note — which is UNKNOWN and never "the modal
	// never appeared"; see `Verification`'s own doc for why absence may not carry that meaning.
	//
	// **Populated regardless of `LoadState`, unlike the three below.** A party who has accepted and
	// not yet signed has no record at all, and they are exactly the population whose spoken check a
	// reader wants to ask about — gating this on `LoadOK` would hide it for every hop that has not
	// completed, which is most of the ones anybody is asking about.
	Verification *Verification `json:"verification,omitempty"`
	// Joined is whether this machine has recorded itself as taking part — the `me` marker's
	// PRESENCE, as distinct from `Me`, which is the position it names (/pending 377).
	//
	// **Two facts and not one, and conflating them is a rule violation rather than a shortcut.**
	// `Me` answers *which party are you*, which is a pointer into a roster and means nothing
	// beside a record that did not verify — `TestNoDegradedClassReportsAPosition` holds it empty
	// on every degraded class for that reason. This answers *are you taking part at all*, which
	// needs no roster: a successful accept writes the marker and nothing else, so before the
	// document reaches this machine's hop the marker is the only fact its directory holds.
	//
	// **Populated regardless of `LoadState`, on `Verification`'s footing and by its argument.**
	// The population this exists for is the one with no record, so gating it on `LoadOK` would
	// hide it for exactly the readers who need it.
	//
	// **False means "no marker", never "not a party."** A ceremony mirrored before the marker
	// shipped has none and its user is still a party — the same limit `Me` states for itself.
	Joined bool `json:"joined,omitempty"`
	// The rest are populated only for LoadOK.
	Intent  string    `json:"intent,omitempty"`
	Expires time.Time `json:"expires,omitempty"`
	Roster  []Party   `json:"roster,omitempty"`
}

// ReadStored loads one ceremony's record and classifies the outcome. It does NOT read the document.
func ReadStored(root, id string, now time.Time) Stored {
	s := Stored{ID: id, State: LoadOK}
	dir, err := MirrorDir(root, id)
	if err != nil {
		s.State, s.Reason = LoadUnparseable, "that is not a ceremony id"
		return s
	}
	// **Read here, before any of the `LoadState` branches below can return.** The note is about
	// what this machine showed its user, not about whether the record parses — and the state a
	// reader most wants it for, a party who has accepted and not yet signed, is precisely one of
	// the branches that returns early. Placing it after them would have made it invisible for
	// every ceremony whose document has not arrived.
	s.Verification = readVerification(dir)
	s.Joined = readMe(dir) != ""
	// **Read here with the other markers, BEFORE any `LoadState` branch can return.** A pre-hop
	// party has no `record.json` and returns at `LoadAbsent` below — and that party is exactly the
	// one with several proceedings and nothing to tell them apart, so a name read after the
	// branches would be invisible to the reader who needs it most. Same argument `Verification`
	// makes for itself two lines up.
	s.Name = readName(dir)
	b, err := os.ReadFile(filepath.Join(dir, "record.json"))
	if err != nil {
		// **An unreadable record is NOT an absent one (/pending 320).** Every read error used to
		// land on LoadAbsent, so a permission problem or an I/O fault was reported to the user as
		// "its folder may have been removed" — advice that sends them looking for something that
		// is right there. The two want opposite remedies, and the sentence for absence is the one
		// that reads as reassuring.
		if os.IsNotExist(err) {
			s.State = LoadAbsent
			// **The `me` marker separates the commonest invitee state from a folder somebody
			// deleted, and it is readable with the vault locked (/pending 377).** A successful
			// accept ends at `WriteMe`: the directory and the marker exist and `record.json` does
			// not, because an invitee holds no record until the document reaches their hop. Until
			// this, that state — accepted, waiting for the baton — was reported with the sentence
			// written for a directory the user had removed, which sends them looking for something
			// that was never there.
			//
			// **`Joined`, not `Me`, and the first cut of this got that wrong.** `Me` is a
			// POSITION — a pointer into the roster — and `TestNoDegradedClassReportsAPosition`
			// requires it empty on every class that is not `LoadOK`, because a position read
			// beside a record this machine has refused to trust is a claim about a roster nothing
			// established. Setting it here broke that guard, which is how the distinction was
			// found. `Joined` is a different fact — *is this machine taking part at all* — it
			// needs no roster to mean something, and it is read on `Verification`'s footing.
			//
			// **It says "a party", not "you accepted", because this branch cannot tell which.** A
			// convener reaches `LoadAbsent` too if their `record.json` is deleted by hand —
			// `WriteMirror` runs before `WriteMe` at convene, so it is not an ordinary state — and
			// the marker alone cannot distinguish the two. The invitation could, and `ReadStored`
			// is deliberately vault-free (`handleCeremonyNext` answers with the vault locked), so
			// that discriminator is not available here.
			if s.Joined {
				s.Reason = "this machine is a party to this ceremony and nothing has arrived for " +
					"it yet — the document reaches you when it is your turn"
				return s
			}
			s.Reason = "this ceremony has no record on this machine — its folder may have been " +
				"removed, or it was interrupted before anything was written"
			return s
		}
		s.State = LoadUnparseable
		s.Reason = "this ceremony's record is on this machine and could not be read: " + err.Error()
		return s
	}
	r, err := Decode(b)
	if err != nil {
		s.State = LoadUnparseable
		s.Reason = "this ceremony's record is on this machine but cannot be read — the file is " +
			"damaged"
		return s
	}
	if verr := r.Verify(now); verr != nil {
		// **Skew first, and it is the ordering that matters.** `Verify` checks the version before
		// anything else, so every skewed record also fails the checks below it; classifying in the
		// other order would report a newer Nib's ceremony as forged.
		if errors.Is(verr, ErrVersion) {
			s.State = LoadVersionSkew
			// Below as well as above: Verify refuses every version but this build's (/pending 1027).
			if r.Version < FormatVersion {
				s.Reason = "this ceremony was created by an older version of Nib, whose ceremonies " +
					"this version cannot continue. It is not damaged."
			} else {
				s.Reason = "this ceremony was created by a newer version of Nib — update Nib to " +
					"open it. It is not damaged."
			}
			return s
		}
		s.State = LoadUnverifiable
		s.Reason = "this ceremony's record does not verify: " + verr.Error()
		return s
	}
	// **Classified as `LoadUnverifiable` rather than given a class of its own**, and the reason is
	// that a class is a wire value: `CEREMONY_STATE_WORDS` in web/app.js maps every one to a
	// heading, and a sixth would render with no heading above its sentence on every Nib that has
	// not been updated. The sentence below is the specific one, and this reader authorises nothing
	// — it is a listing. The route that AUTHORISES is `ReadMirror`, which refuses outright.
	if ierr := recordNamesItsDirectory(id, r); ierr != nil {
		s.State = LoadUnverifiable
		s.Reason = ierr.Error()
		return s
	}
	s.Intent, s.Expires, s.Roster = r.Intent, r.Expires, r.Roster
	// Who convened it, through the one door (ADR-009). A record whose convener is unreadable or
	// off its own roster leaves this empty, which the field's doc defines as UNKNOWN.
	if c, ok := r.Convener(); ok {
		s.Convener = c.Fingerprint
	}
	// **The end state, read only after the record has verified** — `r` is the anchor, and it came
	// from THIS directory's `record.json`, which is the weaker of the two anchors
	// `ReadTermination`'s doc names. That is acceptable here and nowhere else: this is a listing,
	// it renders a word to a user, and it authorises nothing. A gate that REFUSES on a termination
	// must anchor on the document or the invitation instead, because a planted matching pair
	// verifies against itself.
	//
	// A termination that does not verify leaves `Ended` empty rather than degrading the load: the
	// ceremony is still perfectly readable, and one planted file must not hide a live proceeding.
	if t, terr := readTerminationRaw(dir); terr == nil {
		if t.Verify(r) == nil {
			s.Ended = t.State
		}
	}
	// **Read AFTER the record verifies, for the end state's reason and one more.** `Me` is a
	// pointer INTO the roster, so it means nothing beside a roster that did not check out — and a
	// panel that showed "you are party 3" against an unverifiable record would be reading a
	// position out of a file it has just refused to trust.
	s.Me = readMe(dir)
	return s
}

// ListStored enumerates the ceremonies on this machine, one entry each, sorted by id.
//
// **One bad entry never costs another (D34's self-healing rule).** Every directory is classified
// independently, so a hand-deleted, damaged or version-skewed ceremony degrades to its own row and
// the rest still load — which is the whole of C12, and the reason this returns a slice of outcomes
// rather than a slice plus an error.
//
// A name that is not a ceremony id is skipped silently rather than reported: the directory is under
// the user's own `~/nib`, and anything else in there is theirs, not a broken ceremony.
func ListStored(root string, now time.Time) ([]Stored, error) {
	dir, err := storeDir(root, liveDir)
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // no ceremonies yet is not a failure
		}
		return nil, err
	}
	var out []Stored
	for _, e := range ents {
		if !e.IsDir() || ValidID(e.Name()) != nil {
			continue
		}
		out = append(out, ReadStored(root, e.Name(), now))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ErrDifferentProceeding reports that the directory for this ceremony id already holds a DIFFERENT
// proceeding's record — two ceremonies sharing one id.
//
// Its own sentinel because the caller must not report it as a persist failure: on the receive path
// a `WriteMirror` error becomes "Signed, but not saved — do not close Nib", and that sentence is
// false here. Nothing was short of disk, saving a copy elsewhere fixes nothing, and the honest
// remedy is that one of the two ceremonies has to be convened again.
var ErrDifferentProceeding = errors.New("another ceremony is already stored under this id, and it " +
	"is not this one")

// refuseDifferentProceeding compares the stored record, if any, against the one being written.
//
// **Local damage must NOT refuse**, and that asymmetry is deliberate. If the stored record will not
// read or will not decode, the write proceeds: refusing would brick the ceremony with no repair
// path — C12's whole subject — and an attacker who can corrupt that file already has write access
// to `~/nib`, which subsumes this bug entirely. The guard exists to stop a SECOND PROCEEDING, not
// to defend a directory whose contents are already someone else's.
//
// The refusal deliberately says nothing about the stored proceeding beyond its existence: printing
// its intent or roster would turn this into a disclosure oracle for whoever provoked it.
func refuseDifferentProceeding(dir string, r Record) error {
	b, err := os.ReadFile(filepath.Join(dir, "record.json"))
	if err != nil {
		return nil // absent (the ordinary first write), or unreadable — see above
	}
	stored, err := Decode(b)
	if err != nil {
		return nil // local damage, not a second proceeding
	}
	want, err := stored.RosterHash()
	if err != nil {
		return nil
	}
	got, err := r.RosterHash()
	if err != nil {
		return err
	}
	if !bytes.Equal(want, got) {
		return fmt.Errorf("%w: this id already holds a proceeding with a different roster "+
			"commitment, so writing here would destroy it", ErrDifferentProceeding)
	}
	return nil
}

// terminationFile is the fourth file in a ceremony directory.
const terminationFile = "termination.json"

// WriteTermination stores the convener's signed end-state object — P08.S04b.
//
// # Its own door, and that is the whole design
//
// `WriteMirror`, `ReadMirror` and `refuseDifferentProceeding` are UNCHANGED by this file's
// existence, and each of those is a deliberate refusal rather than an omission:
//
//   - **Not inside `WriteMirror`'s sequence.** /pending 321 was a fourth-file defect in miniature:
//     a companion written in that sequence, carrying a cross-file invariant against
//     `document.pdf` — whose bytes change every hop — and checked unconditionally, so a stale one
//     became a permanent false `ErrMirrorDamaged`. This file binds the RECORD, whose roster
//     commitment `refuseDifferentProceeding` holds immutable for the ceremony's life, so there is
//     no per-hop value for it to fall out of step with. That immutability is the load-bearing
//     reason, not the separate function.
//   - **`WriteMirror` must not refuse because this exists.** A hop still in flight when the
//     convener ends the proceeding would then fail its `Store`, and the receive path renders that
//     as *"Signed, but not saved — do not close Nib"* — telling a user to rescue a document over
//     what is really a race with a decline.
//
// **Write-once.** A second write naming a different state is a contradiction and is reported, never
// clobbered: two conveners' worth of end state under one id is exactly the substitution
// /pending 318 exists against, and silently taking the later one would pick the attacker's.
func WriteTermination(root string, t Termination) error {
	dir, err := writeDir(root, t.Ceremony)
	if err != nil {
		return err
	}
	// Checked through the READ door, which falls back to `ended/` (/pending 807 R8): checking only
	// the folder being written let a termination written after the close-out sit beside the moved
	// one, and `readTerminationAt` then preferred the newer — a second end state superseding the one
	// the receipt was based on.
	if prev, rerr := readTerminationAt(root, t.Ceremony); rerr == nil {
		if prev.State == t.State && prev.RosterHash == t.RosterHash {
			return nil // idempotent: the same end state, written again
		}
		return fmt.Errorf("%w: it is already recorded as %q and this one says %q",
			ErrTerminationConflict, prev.State, t.State)
	}
	b, err := t.Encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// 0600 for the reason the rest of this directory is: these are the documents of a signing in
	// progress, under a home directory the default umask would otherwise make world-readable.
	return atomicfile.WriteDurable(filepath.Join(dir, terminationFile), b, 0o600)
}

// readTerminationRaw reads and decodes without verifying — the internal half.
func readTerminationRaw(dir string) (Termination, error) {
	b, err := os.ReadFile(filepath.Join(dir, terminationFile))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Termination{}, ErrNoTermination
		}
		return Termination{}, err
	}
	return DecodeTermination(b)
}

// ReadTerminationFor loads and VERIFIES the stored end state for a party who holds no RECORD
// (/pending 434).
//
// **This is the read path a pre-hop party never had.** `ReadTermination` takes a `Record`, and an
// invitee holds none until the document reaches their hop — so the termination the end-state PULL
// writes could not be read back by the machine that wrote it. `ceremonyarm.go` justified having no
// ended-check with *"everything that would say the proceeding ended lives in the record this party
// does not have"*, which has been false since S02+S03: `Invitation.Anchor` derives the same
// checking values, and does the roster-membership check on the convener that makes them
// trustworthy.
//
// **The invitation is a legitimate anchor and `record.json` is not**, which is the whole point of
// the split. A planted record-and-termination pair verifies perfectly against itself; the
// invitation came out of the vault, so an attacker who can write `~/nib/ceremonies/<id>/` cannot
// choose it.
//
// **It shares `ReadTermination`'s body through `readTerminationAt` rather than repeating it**
// (ADR-009): the `ended/` fallback is not an incidental convenience — after a close-out the moved
// folder is the only one holding the signed attestation — and two copies of a fallback is how one
// of them stops falling back.
func ReadTerminationFor(root string, inv Invitation) (Termination, error) {
	anchor, err := inv.Anchor()
	if err != nil {
		return Termination{}, err
	}
	t, err := readTerminationAt(root, inv.ID)
	if err != nil {
		return Termination{}, err
	}
	if err := t.VerifyAgainst(anchor); err != nil {
		return Termination{}, err
	}
	return t, nil
}

// readTerminationAt reads the stored end state for one ceremony id, live folder or ended folder,
// WITHOUT verifying it. The two public readers differ only in the anchor they check it against.
func readTerminationAt(root, id string) (Termination, error) {
	dir, err := MirrorDir(root, id)
	if err != nil {
		return Termination{}, err
	}
	// **It falls back to `ended/`, and without that the signed attestation is invisible exactly
	// when somebody looks (P01.S02c, `/pending 428`).** ADR-012 renames a ceremony's folder into
	// `~/nib/ended/<id>` rather than deleting it, precisely so the record survives — and this door
	// only ever looked in `ceremonies/<id>`. So the moment the close-out sweep ran, the convener's
	// signed end state stopped being readable, and `nib verify`'s `localEnd` fell through to the
	// unattested receipt and reported the outcome as *"this machine's own note … not signed"*.
	//
	// That is the wrong answer in the one tool whose reader is *"often the person deciding whether
	// to rely on the document"*. It matters most for a STOP: the whole value of attesting one is
	// that a party can later show the convener ended it, and the folder they would show it from is
	// the moved one. The bytes were always there; nothing read them.
	t, err := readTerminationRaw(dir)
	if errors.Is(err, ErrNoTermination) {
		if ended, eerr := EndedDir(root, id); eerr == nil {
			if moved, merr := readTerminationRaw(ended); merr == nil {
				return moved, nil
			}
		}
	}
	return t, err
}

// ReadTermination loads and VERIFIES the stored end state against a record.
//
// **`rec` must come from the document or the invitation, never from the `record.json` beside it.**
// A planted pair — a matching record and termination for another proceeding, dropped into this
// directory — verifies perfectly against itself. Only an anchor the attacker does not control
// refuses it, and this function cannot tell where its argument came from, so the rule lives at
// every call site and is driven by its own red proof.
//
// Three outcomes, and keeping them apart is the point: `ErrNoTermination` (the ordinary case, and
// it must never read as damage), `ErrBadTermination` (present and does not verify — a planted file
// far more likely than a corrupted one), or the object.
func ReadTermination(root string, rec Record) (Termination, error) {
	t, err := readTerminationAt(root, rec.ID)
	if err != nil {
		return Termination{}, err
	}
	if err := t.Verify(rec); err != nil {
		return Termination{}, err
	}
	return t, nil
}
