package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"nib/internal/ceremony"
	"nib/internal/pdfops"
	"nib/internal/sign"
)

// The history budget. maxUndoDepth caps each document's undo stack; maxUndoBytes is
// a SINGLE GLOBAL figure covering every open document's undo and redo bytes together.
//
// Both halves of that sentence are deliberate and both changed in P03.S04:
//
//   - Global, not per-document. A per-document budget would be 256 MiB × N open
//     documents, which is the growth D8's pin refuses — the whole point of moving the
//     rings onto documents is that the memory ceiling must NOT move with them.
//   - The pair, not just undo. The previous budget counted only the undo stack, on the
//     reasoning that evicting from redo's far end silently shortens the user's redo
//     reach. That reasoning was sound and the consequence was a real ceiling of ~2×
//     maxUndoBytes for one document — and 2N× once documents multiply. Counting the
//     pair is what closes it.
//
// It is a bound with one named exception, not a hard cap: the document that just
// GREW always keeps its most recent undo entry, so a single document holding one
// state larger than the budget exceeds it rather than losing the ability to undo.
// Stated because a cap the code does not enforce is worse than a smaller one it does.
//
// "The document that just grew" is not "the active document", and this comment said
// active while the code (tier 3 below) trims `grown`. ADR-003 names that exact
// conflation as a live defect rather than a naming quibble — one that passed every
// test — so the inverted wording sat nine lines above the constant, which is the
// first thing anyone reaching for the budget reads.
const (
	maxUndoDepth = 30
	maxUndoBytes = 256 << 20
)

// commitMutation records an undoable change: it pushes the operation's INPUT (the
// bytes the op transformed — the exact state to return to) onto the undo stack,
// drops any redo history, then makes result the current document. Callers pass the
// input they actually operated on — posted bytes for page/outline ops, doc.data
// for in-place ops — so undo restores precisely the pre-op document (including any
// overlay the client baked into the input).
//
// It reports whether the commit landed: false means the document this operation was
// pinned to is no longer registered and the work was discarded. Callers MUST check it and
// answer **409**, not 200 with an empty docResponse (a success reply for discarded work)
// and not 404.
//
// **409, and this comment said 404 until v1.116.3.** ADR-004 postdates it: *"An id naming a
// document the server no longer holds is 409, never 404. 404 already means 'no document
// open'; a closed tab is a different fact, and the client must tell them apart to remove the
// tab rather than blank the app."* By the time this returns false `resolveDoc` has already
// produced a non-nil document, so the ONLY way to get here is a close landing mid-flight —
// which is exactly the fact ADR-004 assigns 409. `web/app.js` hooks 409 to reconcile and
// drop the stale tab; a 404 gets no such handling, so closing one tab during a long
// operation on it left a tab where everything failed. The check
// belongs here and not in the caller because only this function holds the lock
// across the test and the write; a caller that tested the document first would leave a
// window for a close to land in between, which is the very defect.
//
// **The base says whether a lost update can be detected (/pending 646).** Nothing serialises
// mutations per document, so two operations snapshotting the same `doc.data` both used to commit:
// the second won, and the undo entry it pushed was the state before the FIRST, so undo could not
// recover the lost edit either. A `snapshotBase` is bytes the server itself handed out through
// `docBytes`; every writer of `doc.data` installs a new slice, so "the document still holds that
// slice" is exact, costs a pointer compare under the lock, and a mismatch is refused as
// errDocChanged before anything is pushed. An `echoedBase` is the CLIENT's bytes (the page and
// outline routes, which work from a posted PDF carrying the client's own overlays): the server
// cannot compare those with anything, so the window sends back the revision of the document it
// built them on (`docResponse.Rev`, form field `baseRev`) and a commit whose echo is not the
// document's revision NOW is refused the same way, by one integer compare under the hold the commit
// already has (ADR-146, /pending 792). The echo is optional — the CLI and the Go tests send none,
// as with `X-Nib-Doc` (ADR-004) — and a request without one stays last-writer-wins: the declared gap.
func (s *Server) commitMutation(doc *document, base mutationBase, result []byte, acceptSignatureLoss bool) error {
	input := base.data
	sig := sign.Verify(result)
	if err := s.refuseSignatureErasure(doc, result, acceptSignatureLoss); err != nil {
		return err
	}
	// **D29's freeze, on the SERVER's bytes and BEFORE the lock — both halves were wrong in
	// the first draft and the slice's own diff review found each.**
	//
	// It checked `input`, and the doc comment claimed the input "carries a record only if a
	// ceremony already existed". False at two of six call sites: `pages.go` and `outline.go`
	// pass `formFileBytes(w, r, "pdf")` — the CLIENT's bytes. A request posting a PDF with
	// nib-ceremony.json stripped therefore passed the freeze and then replaced doc.data,
	// bypassing D29 on exactly the two routes whose input the server does not own. The
	// document the rule is about is the one the server holds.
	//
	// And it ran inside the lock. ceremony.Extract is a full pdfcpu parse, so every commit in
	// the product was doing one while holding the GLOBAL server mutex. docBytes takes its own
	// brief lock; the window between that snapshot and the lock below is benign, because the
	// only way a document gains a record is convene, which is itself a barrier that would be
	// refused if one already existed.
	// nil is a caller passing a document that was already gone; the registration test below
	// owns that case and answers errDocClosed. Reading bytes off it first would panic on a
	// path this door is contractually required to handle.
	if doc != nil {
		if err := ceremonyFreeze(s.docBytes(doc)); err != nil {
			return err
		}
	}
	// **What the operation cost, read BEFORE the lock (/pending 581).** It is two full parses, and it
	// ran under `s.mu` on every commit: measured, every other route waited 93 ms behind a 50 MB commit
	// and 1.16 s behind a 200 MB one. Here it needs no confirmation under the lock, because it is a
	// fact about the OPERATION — its own input against its own result — and neither is the document's
	// to change. After the cheap refusals above, so a refused commit does not pay for it.
	var fate docFate
	if doc != nil {
		fate = fateOf(input, result, base.broughtAnnots, base.broughtFields)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The TARGET document, passed in, not whatever happens to be active. Resolving
	// active here would let an operation addressed to one document commit into
	// another — ADR-001's corruption arriving through the helper rather than
	// through a forgotten header, and invisible at every call site.
	//
	// P01.S01's property is unchanged and strictly stronger: the test and the write
	// still happen under one lock hold, so a close landing in between cannot yield
	// a success for discarded work. The test is now "is this document still
	// registered" rather than "is anything open".
	if doc == nil || !s.isRegisteredLocked(doc) {
		return errDocClosed
	}
	if base.snapshot && !sameSlice(doc.data, input) {
		return errDocChanged
	}
	if base.echoed && doc.rev != base.rev {
		return errDocChanged
	}
	if err := s.byteCapLocked(doc, result); err != nil {
		return err
	}
	doc.undo = append(doc.undo, input)
	clearRedo(doc)
	// A fresh edit is a fresh history: whatever was evicted before, this document
	// now has something undoable again and the flag would otherwise be reported
	// alongside a non-empty stack, which reads as a lie.
	doc.historyEvicted = false
	s.trimHistoryLocked(doc)
	doc.install(result, sig)
	doc.note(fate)
	return nil
}

// mutationBase is what an operation transformed, and whether the server can tell if the document
// has moved on since. See commitMutation.
type mutationBase struct {
	data     []byte
	snapshot bool
	// echoed says the client named the revision its bytes were built on, and rev is that revision.
	echoed bool
	rev    uint64
	// broughtAnnots is how many annotations the operation brought in from ANOTHER document (an
	// append, an insert), counted by the caller before the commit. See noteTaggingFate.
	broughtAnnots int
	// broughtFields is how many form fields that other document carries, counted the same way. The page
	// route sets it; nothing else brings a document in.
	broughtFields int
}

// snapshotBase is bytes this operation read from the document with `docBytes`.
func snapshotBase(b []byte) mutationBase { return mutationBase{data: b, snapshot: true} }

// postedBase is bytes posted with no word on what they were built on. Production reaches it only
// through echoedBase; tests call it for a commit with no echo.
// broughtAnnots is the count an append or insert carried in from another document, 0 otherwise.
func postedBase(b []byte, broughtAnnots int) mutationBase {
	return mutationBase{data: b, broughtAnnots: broughtAnnots}
}

// echoedBase is bytes the client posted, with what it sent as `baseRev`: the revision of the
// document those bytes were built on, or "" when it sent none (the CLI, a Go test). The page and
// outline routes are its only callers, and `TestOnlyThePostedBytesRoutesSkipTheLostUpdateGuard`
// holds that. A value that is not a whole number is an error: a client that tried to say what it
// built on and failed must not be read as one that said nothing.
func echoedBase(b []byte, broughtAnnots int, baseRev string) (mutationBase, error) {
	base := postedBase(b, broughtAnnots)
	rev, echoed, err := parseBaseRev(baseRev)
	if err != nil || !echoed {
		return base, err
	}
	base.echoed, base.rev = true, rev
	return base, nil
}

// parseBaseRev is the ONE reading of a `baseRev` a client sent: none ("" — the CLI, a Go test), a revision, or
// errBaseRev. echoedBase and the save route read it here.
func parseBaseRev(baseRev string) (rev uint64, echoed bool, err error) {
	if baseRev == "" {
		return 0, false, nil
	}
	rev, err = strconv.ParseUint(baseRev, 10, 64)
	if err != nil {
		return 0, false, errBaseRev
	}
	return rev, true, nil
}

// errSaveMoved refuses a save built on a revision the document has moved past (/pending 970). Its own words,
// because the window answers it by asking, as it asks about a file changed on disk.
var errSaveMoved = errors.New("this document changed in Nib since this window loaded it, so saving would replace " +
	"that change with the copy you have open")

// errBaseRev refuses a `baseRev` that is not a revision number.
var errBaseRev = errors.New("the document revision this request names is not a whole number")

// install makes data the document's bytes and counts it. **The ONE writer of `document.data`**
// (ADR-146, ADR-009): the two commit doors, the history step, the save and the ceremony install all
// come through here, so the revision a window echoes moves at every one of them and a sixth door
// cannot forget to move it — `TestEveryInstallOfDocumentBytesBumpsTheRevision` fails on any other
// assignment. Caller holds s.mu. `data` is a fresh slice, never the old one written in place: the
// unlocked readers (`docBytes`, `docResponse`) rest on that.
func (d *document) install(data []byte, sig sign.Status) {
	d.data = data
	d.sig = sig
	d.rev++
}

// sameSlice reports whether a and b are the same bytes in memory — not equal content, the SAME
// slice. Every writer of `doc.data` assigns a new slice, so this is the document's revision. An
// undo that reinstalls a slice an operation snapshotted compares equal, and correctly: the
// document then holds exactly what the operation was computed from.
func sameSlice(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// errDocChanged refuses an operation computed from bytes the document no longer holds.
var errDocChanged = errors.New("this document changed while the operation was running, so its " +
	"result was not applied and nothing was lost — run it again")

// errDocClosed is the commit doors' other refusal: the target document was closed while the
// operation was running. Named rather than a bare false, because the doors now have two
// reasons to refuse and a caller mapping one boolean onto two sentences cannot tell the user
// which happened.
var errDocClosed = errors.New("that document is no longer open")

// errSignatureWouldBeErased is the refusal a commit gets when it would leave no trace of a
// signature the document had.
var errSignatureWouldBeErased = errors.New(
	"this document carries a signature, and this operation would rebuild it in a way that leaves " +
		"no record it was ever signed — not a broken signature a reader can point at, but nothing " +
		"at all. Confirm that you want that, and Nib will do it")

// refuseSignatureErasure is the one door for /pending 455, and it OBSERVES rather than predicts.
//
// # Why it compares bytes instead of consulting a list of operations
//
// The obvious shape — a table of which routes or which pdfcpu primitives erase a signature — was
// built and thrown away, because measuring it falsified the taxonomy it would have been built on.
// `internal/pdfops`' own `TestWhatEachDocumentPrimitiveDoesToASignature` records the numbers:
// `api.MergeRaw` PRESERVES the blob while `Collect` erases it, and `api.RemovePages` erases without
// being a rebuild path — so neither "which primitive family" nor "which route" separates the cases.
// Worse, every row is pdfcpu's behaviour rather than Nib's, so a dependency upgrade can move one
// silently and a predicted set would then be confidently wrong.
//
// Comparing the document the server holds against the result it was handed cannot go stale. It also
// covers routes nobody enumerated, including any added later.
//
// # Why the flag is a parameter and not a field this function reads
//
// It has no request, and giving it one would put a `acceptSignatureLoss` read on all ten committing
// call sites — which /pending 447's guard would then require every one of those routes' clients to
// send. Seven of them cannot erase anything and would need exemption rows, and that guard's
// `product-gap` category is capped at two precisely to stop a table growing that way. So the flag
// is a parameter: the three handlers that can actually trip this read the field, and the rest pass
// a literal `false`.
//
// **A handler that passes `false` and then erases something is refused with no way through, and
// that is the safe direction.** It is loud and it is a bug report, where the alternative — a route
// nobody thought about erasing a signature silently — is the defect this exists to end.
func (s *Server) refuseSignatureErasure(doc *document, result []byte, accepted bool) error {
	if doc == nil || accepted {
		return nil
	}
	// `docBytes` and not the caller's `input`: two of the six mutation call sites pass the
	// CLIENT's posted bytes, and `commitMutation`'s own comment records what that cost D29's
	// freeze. The document the rule is about is the one the server holds.
	if !sign.HasSignatureBlob(s.docBytes(doc)) {
		return nil
	}
	if sign.HasSignatureBlob(result) {
		return nil // it survives as evidence, broken or not — that is the loud outcome, and allowed
	}
	return errSignatureWouldBeErased
}

// byteCapLocked refuses a commit that would push the open documents past ADR-005's aggregate
// ceiling. Caller holds s.mu.
//
// ADR-005 says the cap bounds count AND aggregate bytes, and until now only addDocCapped
// enforced the byte half — that is, only at OPEN. Every operation that GROWS a document in
// place went straight past it: an OCR text layer, an N-up, a scan import, an attachment. Two
// 200 MiB documents plus a third that an attachment grows to 300 MiB is 700 MiB, refused by
// nothing, and the ADR's sentence was true only of the door it was written at.
//
// It sums the OTHER documents and adds the incoming result, so replacing a document's bytes
// with smaller ones can never be refused — the check is on the total after the write, not on
// the delta.
func (s *Server) byteCapLocked(doc *document, result []byte) error {
	total := len(result)
	for _, d := range s.docs {
		if d != doc {
			total += len(d.data)
		}
	}
	if total > s.docBudget() {
		return ErrTooManyBytes
	}
	return nil
}

// commitBarrier makes result the current document and CLEARS the undo/redo
// history. Used by operations that destroy content the user expects to be gone for
// good (redaction, flatten/remove-originals): retaining pre-op snapshots would let
// undo resurrect the very content the operation removed.
//
// Reports whether the commit landed, on the same contract as commitMutation —
// and it matters more here, because the operations that come through this door
// are the irreversible ones. Telling a user their redaction succeeded when it
// was discarded is the worst reply this server can give.
func (s *Server) commitBarrier(doc *document, result []byte, acceptSignatureLoss bool) error {
	sig := sign.Verify(result)
	if err := s.refuseSignatureErasure(doc, result, acceptSignatureLoss); err != nil {
		return err
	}
	// D29's freeze, on the server's bytes and before the lock — see commitMutation. It
	// matters more at this door: a barrier operation is destructive, so redaction on a
	// convened document would leave every other party's copy hashing to bytes that no longer
	// exist anywhere.
	// nil is a caller passing a document that was already gone; the registration test below
	// owns that case and answers errDocClosed. Reading bytes off it first would panic on a
	// path this door is contractually required to handle.
	if doc != nil {
		if err := ceremonyFreeze(s.docBytes(doc)); err != nil {
			return err
		}
	}
	// **The barrier's "before" is the document's OWN bytes, not a caller's input** — it takes only a
	// result, because a barrier destroys content rather than transforming an argument. So what it
	// cost is read against a capture of the document, outside the lock (/pending 581; commitMutation
	// has the measurement), and CONFIRMED under it: the fate in hand is kept only if the document
	// still holds the captured slice. If another commit landed in between, the capture is taken
	// again; past `barrierFateAttempts` the parses run under the lock rather than spin, as
	// `stepHistory` does with its verification.
	var before []byte
	var fate docFate
	for attempt := 0; ; attempt++ {
		if doc != nil && attempt < barrierFateAttempts {
			before = s.docBytes(doc)
			fate = fateOf(before, result, 0, 0) // a barrier brings nothing in
		}
		s.mu.Lock()
		if doc == nil || !s.isRegisteredLocked(doc) || attempt >= barrierFateAttempts || sameSlice(doc.data, before) {
			break
		}
		s.mu.Unlock()
	}
	defer s.mu.Unlock()
	// See commitMutation. It matters more here: these are the irreversible
	// operations, so committing one into the wrong document destroys content that
	// undo is deliberately unable to bring back.
	if doc == nil || !s.isRegisteredLocked(doc) {
		return errDocClosed
	}
	if err := s.byteCapLocked(doc, result); err != nil {
		return err
	}
	if !sameSlice(doc.data, before) {
		// The named fallback: the document kept moving under every capture.
		fate = fateOf(doc.data, result, 0, 0)
	}
	clearUndo(doc)
	clearRedo(doc)
	// A barrier is not an eviction: the history is gone because the user asked for
	// content to be destroyed, not because memory ran short. Reporting it as an
	// eviction would tell them their redaction cost them their undo stack.
	doc.historyEvicted = false
	doc.install(result, sig)
	doc.note(fate)
	return nil
}

// barrierFateAttempts bounds commitBarrier's capture-then-confirm loop. Each retry means another
// commit landed on this document while its fate was being read.
const barrierFateAttempts = 4

// wroteCommitFailure maps a commit door's refusal onto the reply, and exists so the mapping
// is written once. Eight call sites hand-mirroring it is eight chances to have seven — which
// is exactly how ErrStampTextUnrepresentable reached two producers of three.
//
// **409 for both reasons, and the byte cap is why that is not sloppiness.** The five
// user-initiated install routes have always answered 409 for ErrTooManyBytes, so a second
// status for the same fact would mean the same refusal reads differently depending on which
// door the user reached it through. ADR-004's rule is that a document the server no longer
// holds is 409 and never 404; it does not reserve 409 for that one fact, and the client's
// 409 hook reconciles and then shows this message either way. The cost of the shared code is
// one extra GET /api/docs on a cap refusal, which finds nothing changed.
func wroteCommitFailure(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	httpError(w, http.StatusConflict, err.Error())
	return true
}

// clearUndo / clearRedo drop one document's history stack, niling entries so the
// (potentially large) byte slices they hold are released to the GC. Caller holds s.mu.
func clearUndo(doc *document) {
	for i := range doc.undo {
		doc.undo[i] = nil
	}
	doc.undo = nil
}

func clearRedo(doc *document) {
	for i := range doc.redo {
		doc.redo[i] = nil
	}
	doc.redo = nil
}

// historyBytes reports the bytes one document's two stacks hold together.
func historyBytes(doc *document) int {
	total := 0
	for _, b := range doc.undo {
		total += len(b)
	}
	for _, b := range doc.redo {
		total += len(b)
	}
	return total
}

// historyBytesLocked reports the bytes held across EVERY open document — the figure
// maxUndoBytes bounds. Caller holds s.mu.
func (s *Server) historyBytesLocked() int {
	total := 0
	for _, d := range s.docs {
		total += historyBytes(d)
	}
	return total
}

// historyBudget is the byte ceiling this server enforces. It exists so the eviction
// tests can drive the budget with kilobytes instead of allocating 256 MiB per case —
// a test that cannot afford to run is a test that does not run. Production never sets
// the field, so the constant is what ships.
func (s *Server) historyBudget() int {
	if s.maxHistoryBytes > 0 {
		return s.maxHistoryBytes
	}
	return maxUndoBytes
}

// trimHistoryLocked enforces the depth cap on `active` and the global byte budget
// across every open document. Caller holds s.mu; `active` is the document that just
// grew, which is the only one whose entries may be trimmed individually.
//
// **Eviction happens in two different units, and that is the design, not an
// inconsistency.**
//
// An INACTIVE document loses its history WHOLE. Two reasons, and either alone would
// decide it. First, convergence: a budget covering undo+redo cannot be met by
// dropping undo entries alone, because a document whose bytes all sit in redo has
// nothing left to give and the loop would spin against a ceiling it cannot reach.
// Second, honesty: a partially-trimmed history is precisely the silent eviction the
// plan-review pin refuses — the user keeps an undo button that reaches less far than
// it did, with nothing anywhere saying so. Dropping the history whole is a state the
// document can report (historyEvicted), and a half-dropped one is not.
//
// The ACTIVE document keeps the entry-by-entry trim it has always had, because that
// is ordinary depth-cap behaviour the user experiences as "undo remembers 30 steps"
// and it must not change.
//
// Order among inactive documents is OPEN ORDER, oldest first. Least-recently-active
// is the better model and is not available: nothing records a last-active moment
// until document switching exists (P06). Recorded as a default rather than
// approximated with a signal that would be wrong.
//
// **`grown` is not the same document as the active one, and conflating them is a
// live defect, not a naming quibble.** This whole phase exists so an operation can be
// addressed to a document the user is not looking at; when one is, `grown` is that
// inactive document while s.activeID names another. A pass that protected `grown` and
// treated everything else as evictable would then throw away the history of the
// document the user actually has open, to make room for one they do not — the
// acceptance clause exactly inverted, and green against every test that grows the
// active document. So eviction walks three tiers, in order: documents that are
// neither grown nor active, then the active document, then `grown`'s own entries.
func (s *Server) trimHistoryLocked(grown *document) {
	// Depth first, on the document that grew. This is unchanged behaviour and the
	// cap that binds in every realistic case — 30 states of an ordinary PDF is far
	// below the byte budget, which is why single-document behaviour is unaffected by
	// the budget's move to the pair (see ADR-003, which records that premise).
	for len(grown.undo) > maxUndoDepth {
		grown.undo[0] = nil
		grown.undo = grown.undo[1:]
	}

	if s.historyBytesLocked() <= s.historyBudget() {
		return
	}

	// evict drops one document's history whole, reporting whether that was enough.
	evict := func(d *document) bool {
		if d == nil || d == grown || (len(d.undo) == 0 && len(d.redo) == 0) {
			return false
		}
		clearUndo(d)
		clearRedo(d)
		d.historyEvicted = true
		s.historyEvictions++
		return s.historyBytesLocked() <= s.historyBudget()
	}

	// Tier 1: documents the user is neither editing nor looking at.
	active := s.activeDocLocked()
	for _, d := range s.docs {
		if d == active {
			continue
		}
		if evict(d) {
			return
		}
	}

	// Tier 2: the active document — evicted only once every other history is gone,
	// and still ahead of breaking the budget, because an unbounded ceiling costs the
	// user more than a history they can be told about.
	if evict(active) {
		return
	}

	// Tier 3: the bytes are the grown document's own. Trim from the oldest end of BOTH
	// rings, keeping the last entry of each.
	//
	// # Both rings, because undo alone cannot converge
	//
	// This walked `grown.undo` only, and `handleUndo` pushes onto `grown.redo`. With one
	// document open — Nib's default — tier 1 skips `active` (which IS `grown`), tier 2's
	// `evict` returns false on `d == grown`, and tier 3 then trimmed a ring the bytes were
	// not in. ADR-003 states the impossibility as a premise: *"a budget covering undo+redo
	// cannot be met by dropping undo entries alone: a document whose bytes all sit in redo
	// has nothing to give."* That is exactly the post-undo state of a lone document.
	//
	// The newest entry of each ring survives, which is the ADR's named exception generalised:
	// after an undo the newest REDO entry is the state the user would get back by pressing
	// redo, and it is as much "the one thing the button is for" as the newest undo entry is.
	//
	// # And it is recorded
	//
	// This function's own contract says a partially-trimmed history is "precisely the silent
	// eviction the plan-review pin refuses — the user keeps an undo button that reaches less
	// far than it did, with nothing anywhere saying so", and tier 3 did exactly that half-drop
	// while setting neither flag. It sets them now, so the document can report it.
	trimmed := false
	for {
		over := s.historyBytesLocked() > s.historyBudget()
		if !over {
			break
		}
		switch {
		case len(grown.undo) > 1:
			grown.undo[0] = nil
			grown.undo = grown.undo[1:]
		case len(grown.redo) > 1:
			grown.redo[0] = nil
			grown.redo = grown.redo[1:]
		default:
			// One entry left in each: the named exception. Stop rather than spin against a
			// ceiling this document cannot reach — which is the other half of the ADR's
			// premise, and why this loop needs an exit that is not "under budget".
			if trimmed {
				grown.historyEvicted = true
				s.historyEvictions++
			}
			return
		}
		trimmed = true
	}
	if trimmed {
		grown.historyEvicted = true
		s.historyEvictions++
	}
}

// stillHeldLocked re-tests, under the hold that will move the history, that the document docFor
// resolved is still registered. Caller holds s.mu; on a refusal this RELEASES it and writes the 409.
// A nil document (nothing open, no header) passes through to the caller's own branch.
//
// **Undo and redo resolved a document, released the lock, took it again and moved its history
// without asking whether it had been closed in between (/pending 499)** — so an undo racing a
// close shuffled the rings of a document nobody held and answered 200 with its metadata: a success
// reply for work that was discarded, the defect commitMutation's registration test exists to end.
// 409 because that is what a document the server no longer holds is (ADR-004).
func (s *Server) stillHeldLocked(w http.ResponseWriter, doc *document) bool {
	if doc == nil || s.isRegisteredLocked(doc) {
		return true
	}
	s.mu.Unlock()
	httpError(w, http.StatusConflict, errDocClosed.Error())
	return false
}

// handleUndo reverts the document to the state before the last undoable operation,
// moving the current state onto the redo stack. With nothing to undo it simply
// returns the current state. The client reloads the bytes from /api/pdf.
func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	// Resolved from the header, and the request stays BODYLESS — which is the
	// whole reason D15 chose a header. An earlier exit criterion said these two
	// routes would "stop being bodyless"; it predates D15 and assumed a body was
	// how an id arrives. Adding one here would edit exactly the schema the header
	// exists to leave alone. See ADR-004.
	doc, err := s.docFor(r)
	if err != nil {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return
	}
	s.stepHistory(w, doc, func(d *document) (from, to *[][]byte) { return &d.undo, &d.redo })
}

// historyVerifyAttempts bounds stepHistory's verify-then-recheck loop. Each retry means another
// request moved this document's history while the signature was being checked, which is progress
// elsewhere; past the bound the step verifies under the lock rather than spin.
const historyVerifyAttempts = 4

// historyVerify is sign.Verify, held in a variable so a test can observe the lock from inside the
// verification — the one way to prove it runs outside `s.mu` without timing anything.
var historyVerify = sign.Verify

// stepHistory moves the top of `from` into doc.data and doc.data onto `to` — undo and redo are
// the same step with the stacks swapped, and this is the one door both take. Caller has resolved
// doc; this takes s.mu itself and writes the reply.
//
// **The signature is verified OUTSIDE `s.mu` (/pending 783)**, as `commitMutation`,
// `commitBarrier` and `installCeremonyResult` already do. Both routes used to run `sign.Verify`
// inside the hold, and that is a full parse plus one digest over the document per signature —
// measured at 50–110 ms for one signature on 3.3–5 MB and 140–295 ms for three, growing with
// both, while every other route and the instance probe waited. The snapshot to verify is read
// under the lock, verified without it, and committed only if it is STILL the top of the stack:
// history entries are never mutated in place, so the same backing array means the same bytes and
// the verdict still describes them. If the stack moved, the step starts again on what is there.
//
// Trimmed after the push, for both directions: ADR-003 bounds the undo+redo PAIR against one
// global budget, and the push is not byte-neutral — undoing a large OCR or optimize result moves a
// big doc.data onto redo while popping a small snapshot, so without the trim the total walks past
// the ceiling with nothing evicting.
//
// **`ceremonyFreeze` is NOT asked here either, and this is that exemption named at the site
// (/pending 628).** The step cannot move a document under a ceremony: convene commits through
// `commitBarrier`, which clears both stacks, `installCeremonyResult` pushes to neither, and the
// freeze then refuses every commit that could push — so a convened document's history is empty
// and the `len(*from) == 0` branch below answers. The one way a record-bearing document has
// history is a record the user put there through a commit of their own (an attachment shaped like
// one), and there undo is the way back OUT of the freeze, which asking it here would close. **It
// depends on convene using the barrier door**; `TestEveryMutatingRouteReachesTheCeremonyFreeze`
// names the same condition.
//
// **`byteCapLocked` is NOT asked here, and that is ADR-008's named exemption** (ADR-009): the step
// restores bytes this server already held and counted in ADR-003's pool, and refusing an undo
// because the state it returns to is large would strand the user one step from a document they
// were just looking at. (/pending 727 re-raised it as a gap; it is the decision.)
func (s *Server) stepHistory(w http.ResponseWriter, doc *document, stacks func(*document) (from, to *[][]byte)) {
	for attempt := 0; ; attempt++ {
		s.mu.Lock()
		if !s.stillHeldLocked(w, doc) {
			return
		}
		if doc == nil {
			s.mu.Unlock()
			writeJSON(w, s.docResponse(doc))
			return
		}
		from, to := stacks(doc)
		if len(*from) == 0 {
			s.mu.Unlock()
			writeJSON(w, s.docResponse(doc))
			return
		}
		next := (*from)[len(*from)-1]
		var sig sign.Status
		if attempt < historyVerifyAttempts {
			s.mu.Unlock()
			sig = historyVerify(next)
			s.mu.Lock()
			if !s.stillHeldLocked(w, doc) {
				return
			}
			from, to = stacks(doc)
			if len(*from) == 0 || !sameSnapshot((*from)[len(*from)-1], next) {
				s.mu.Unlock()
				continue
			}
		} else {
			// The named fallback: the history kept moving under four verifications in a row.
			sig = historyVerify(next)
		}
		last := len(*from) - 1
		(*from)[last] = nil
		*from = (*from)[:last]
		*to = append(*to, doc.data)
		s.trimHistoryLocked(doc)
		doc.install(next, sig)
		s.mu.Unlock()
		writeJSON(w, s.docResponse(doc))
		return
	}
}

// sameSnapshot reports whether two history entries are the same snapshot — the same backing
// array, not merely equal bytes. Identity is the right test and the cheap one: entries are never
// written in place, and comparing a few hundred MB byte-by-byte under the lock would put back the
// cost stepHistory moved out of it.
func sameSnapshot(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// handleRedo re-applies the last undone operation, moving the current state back
// onto the undo stack. With nothing to redo it returns the current state.
func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request) {
	// Resolved from the header, and the request stays BODYLESS — which is the
	// whole reason D15 chose a header. An earlier exit criterion said these two
	// routes would "stop being bodyless"; it predates D15 and assumed a body was
	// how an id arrives. Adding one here would edit exactly the schema the header
	// exists to leave alone. See ADR-004.
	doc, err := s.docFor(r)
	if err != nil {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return
	}
	s.stepHistory(w, doc, func(d *document) (from, to *[][]byte) { return &d.redo, &d.undo })
}

// --- D29's freeze -------------------------------------------------------------

// ErrCeremonyFrozen refuses a mutating operation on a document under a live ceremony.
//
// Its own sentinel so the refusal can name the ceremony rather than reading as a generic
// failure — D29's wording is "refuse and name the ceremony", because a user told only that
// an edit failed will try again.
var ErrCeremonyFrozen = errors.New("this document is part of a signing ceremony")

// ceremonyFreeze refuses to mutate a document that already carries a ceremony record.
//
// # Why it tests the DOCUMENT THE SERVER HOLDS, and not the result
//
// Convene itself commits — it appends a readme, signature pages and a ceremony page, and
// embeds the record — so a guard on the RESULT would refuse the one operation that is
// supposed to create a ceremony. The pre-op document is what distinguishes "a ceremony
// already exists" from "one is being created".
//
// It must be the SERVER's copy of that document, never the operation's `input` parameter:
// two of commitMutation's six call sites pass bytes posted by the client, so a request with
// the record stripped would otherwise walk straight through.
//
// # Why here rather than at each route — and the one route this did NOT reach
//
// D29 says mutating operations refuse; there are a dozen of them, and a rule enforced at
// eleven is not a rule. Both commit doors call this, so eleven routes inherit it.
//
// **They are not all of them, and the first draft of this comment said they were.** It read
// "a thirteenth route inherits it without anybody remembering to" — a confident false
// statement, found by this slice's own diff review: `handleSave` writes the file itself and
// assigns doc.data under the registry lock, reaching NEITHER door, while sitting in tier 2's
// MUTATING inventory. It calls this function directly now, and
// `TestEveryMutatingRouteReachesTheCeremonyFreeze` asserts the ROUTING for the whole
// inventory rather than testing the two doors — because a test that calls commitMutation
// in-process cannot see a route that skips it, which is exactly how this got through.
//
// # What this replaces, and it was not a stopgap — it never fired at all
//
// The client warns before a destructive edit via `confirmSignatureLoss` (web/app.js), and
// D29 already says "a client confirm is not a freeze". Measured at P07.S02's grill, it is
// weaker even than that: the predicate is `!isSigned()`, `isSigned()` reads
// `state !== 'unsigned'`, and a convened document IS unsigned — an attachment is not a
// signature — so on precisely these documents the confirm short-circuits to true and **no
// dialog is shown at all**.
//
// The freeze is unconditional on the ceremony's deadline. An expired ceremony is still a
// ceremony whose parties hold invitations naming this document's hash; silently allowing
// edits once the clock runs out would break their copies rather than this user's.
func ceremonyFreeze(docBytes []byte) error {
	rec, err := ceremony.Extract(docBytes)
	if errors.Is(err, ceremony.ErrTwoRecords) {
		// **Two records is not "no ceremony"** (/pending 745). Extract refuses to pick one, and
		// D34's self-healing reason does not apply: the document is demonstrably under a ceremony
		// — possibly two — so an edit would still break the copies its parties were invited to
		// sign. Refused, and the sentence says why no deadline or party can be named.
		return fmt.Errorf("%w: it carries two ceremony records, so Nib cannot tell which ceremony "+
			"it belongs to — and it will not write different bytes over a document any party may have "+
			"been invited to sign (%w)", ErrCeremonyFrozen, err)
	}
	if err != nil {
		// No record, or one that will not parse. A document whose record is unreadable is
		// not demonstrably under a ceremony, and refusing every edit on an unparseable
		// attachment would strand a user with no way out — D34's self-healing rule.
		return nil
	}
	// **The refusal describes the RULE, not one caller's act** (/pending 341). It used to say
	// "editing it now would change the document every other party was invited to sign" — true
	// at the two mutation doors and FALSE at the third caller, handleSave, where the user
	// pressed Save and edited nothing. A refusal that misnames what the user just did reads as
	// a bug in Nib rather than a rule about the ceremony.
	//
	// **And it now says where the document IS.** The commit doors mutate memory only, so a
	// convened document's bytes reach disk at exactly one place — the mirror — and the file in
	// the user's own folder stays the pre-ceremony draft. Refusing without naming the mirror
	// leaves them with a document they cannot save and no account of where the real one went.
	// The path is the documented layout rather than a resolved root: `MirrorDir` needs the
	// vault root, which this function does not have and should not take for one sentence.
	// **"different bytes" is now literal, and `handleSave` reads it that way (/pending 341).** A
	// save carrying bytes equal to the document under ceremony is exempted at that route, because
	// bytes that are not different cannot change what any party was invited to sign — and without
	// the exemption a convened document could never be brought into line with its own file. The
	// two MUTATION doors never reach that branch; they change the document by construction.
	return fmt.Errorf("%w: it belongs to ceremony %s, and the other parties were invited to "+
		"sign this exact document — so Nib will not write different bytes over it. This "+
		"machine's copy is at ~/nib/ceremonies/%s/document.pdf, or at ~/nib/ended/%s/document.pdf "+
		"once the ceremony has ended", ErrCeremonyFrozen, rec.ID, rec.ID, rec.ID)
}

// noteTaggingFate records that an operation removed this document's tagging claim — the NOTICE half
// of law 2's `dropped-with-notice` (ADR-031, `PLAN-accessibility.md` P01.S04).
//
// # Why here, at the commit doors
//
// The 33 operations drop the claim honestly and none of them reports it. Without this nobody is
// told, and a user who brought in a tagged document from LibreOffice or Word ships it stripped of
// its accessibility metadata having been given no sign — which is the "claims accessible, is not"
// family one step removed: the FILE no longer lies, and the person who could have fixed it is still
// in the dark.
//
// **Both commit doors call it and neither can forget**, because they are the only two places a
// mutation's result becomes the document. Asking each operation to report its own fate would be
// ADR-009's rule inverted: 33 sites that have to remember, against two that cannot.
//
// # Sticky for the document, not for the operation
//
// A user who rotates a page and then makes six more edits has still lost the tagging, and a flag
// that cleared on the next commit would be gone before they saved. It is set once and stays; a
// fresh document is a fresh `document` value, so opening one clears it by construction rather than
// by anyone remembering to.
// # And what ELSE the operation cost, on the same two parses (/pending 574)
//
// The page-operation route had no notice channel at all — `grep -rn "notice\|warning"
// internal/server/pages.go` returned nothing — so an operation that destroyed something recoverable
// answered with the new document and said nothing. `/pending 524` settled on *"prefer the remap —
// the warning is the acceptable floor, not the fix"* and the floor was never built; `/pending 573`'s
// widgets CANNOT be carried, so for them the floor is all there is.
//
// **It is this door and not a per-operation report, for the reason stated above about tagging**, and
// the ruling holds harder here: the counts are wanted for every operation, and these two doors are
// the only places that see a document's before and after together.
//
// **And it is FREE, which is what made the design obvious.** This function already called
// `ClaimsTagging` on both sides, and each of those was a full parse; `pdfops.Inspect` returns what
// that same walk saw. A separate counting pass would have doubled the door's cost — measured at
// 88 ms per parse on a 1.4 MB document.
//
// **Only losses are recorded, and they ACCUMULATE.** An operation that adds annotations is not news;
// one that removes three and a later one that removes two cost the user five, and a per-operation
// figure would report the last one. Counting up rather than latching a boolean is the difference
// between *"something was dropped"* and the honest sentence this needs to be: *"3 comments and 2
// form fields were not carried."*
//
// **An unreadable side is NOT a loss.** `Readable` false means this package could not parse those
// bytes, and reading "0 annotations" off them would turn every unparseable input into a report that
// the user lost everything.
//
// **What an operation BROUGHT IN is added to the before side (/pending 582).** An append or an
// insert carries the other document's annotations, so the totals alone are a NET figure: three
// links dropped and three notes brought in read as nothing lost. `broughtAnnots` is the other
// document's count, taken by the route before the commit and outside `s.mu`; with it the
// comparison is what the result should hold against what it does.
//
// **Form fields are compared BY NAME, never by count (/pending 582, ADR-147).** A field the document had
// and the result has not is lost, whatever else arrived: an operation that drops one field and adds another
// is one lost, where the totals said none. And the "3 fields of 4" measured on a form appended to itself
// was never a merge: pdfcpu puts the incoming fields under ONE new parent (`2.fullName`, `2.agree`), so the
// top-level length grew by one while all four fields stood. Nothing merges, so nothing is reported as merged;
// the incoming document's fields change name, so they are counted — `broughtFields` against the names the
// result holds that the document did not — and a shortfall is a loss.
//
// # Read outside the lock, recorded under it (/pending 581)
//
// The reading (`fateOf`: the two parses) and the recording (`document.note`: three field writes)
// are separate so the commit doors can do the first before they take `s.mu`. This function is the
// two together, for a caller that has the document to itself.
func noteTaggingFate(doc *document, input, result []byte, broughtAnnots int) {
	if doc == nil {
		return
	}
	doc.note(fateOf(input, result, broughtAnnots, 0))
}

// docFate is what one operation cost a document: see noteTaggingFate. The zero value is "nothing".
type docFate struct {
	taggingDropped bool
	lostAnnots     int
	lostFields     int
}

// inspectFacts is pdfops.Inspect, held in a variable so a test can observe the lock from inside
// the parse — the one way to prove it runs outside `s.mu` without timing anything.
var inspectFacts = pdfops.Inspect

// fateOf reads what turning input into result cost. Two full parses and nothing else: it touches
// no document, so it needs no lock.
func fateOf(input, result []byte, broughtAnnots, broughtFields int) docFate {
	var f docFate
	before, after := inspectFacts(input), inspectFacts(result)
	if !before.Readable || !after.Readable {
		return f
	}
	f.taggingDropped = before.Tagged && !after.Tagged
	f.lostAnnots = lostAnnotations(before, after, broughtAnnots)
	f.lostFields = lostFieldsByName(before.FieldNames, after.FieldNames, broughtFields)
	return f
}

// lostAnnotations is how many annotations an operation cost, BY WHAT THEY ARE where both sides could be
// keyed (/pending 875) and by totals where one could not.
//
// The totals were a net figure inside one document, as they had been across two until `/pending 582`: an
// operation that dropped a link and wrote a note left the count where it was and the notice silent. The key
// is `pdfops`' (subtype, `/NM`, contents, `/T` — never the page or the rectangle, which operations move),
// counted as a multiset by the rule the fields use, so the answer is never below what the totals gave and
// is above it only for an annotation that is gone while another arrived.
func lostAnnotations(before, after pdfops.DocumentFacts, brought int) int {
	if len(before.AnnotationKeys) == before.Annotations && len(after.AnnotationKeys) == after.Annotations {
		return lostFieldsByName(before.AnnotationKeys, after.AnnotationKeys, brought)
	}
	if n := before.Annotations + brought - after.Annotations; n > 0 {
		return n
	}
	return 0
}

// lostFieldsByName is how many form fields an operation cost: the document's own fields that the result
// no longer holds under their names, and any of the `brought` fields another document carried in that did
// not arrive. Names are counted as a multiset — two fields may share a name in a file nobody validated.
// `lostAnnotations` counts annotation keys by the same rule.
//
// **Measured, not assumed, for two DIFFERENT forms sharing a name (/pending 875).** pdfcpu files every
// incoming form under a new parent named by its ordinal, whether or not a name collides: `fullName, agree`
// plus `fullName, email` is `fullName, agree, 2.fullName, 2.email`, a third document's are `3.…`, and a host
// that already has a field called `2` keeps it beside the new parent. So the document's own names never
// change, nothing merges, and what arrived is exactly the names the result holds that the document did not —
// which is what this counts. `TestTwoFormsSharingAFieldNameLoseNothing` goes red if pdfcpu starts merging.
func lostFieldsByName(before, after []string, brought int) int {
	left := map[string]int{}
	for _, n := range after {
		left[n]++
	}
	lost := 0
	for _, n := range before {
		if left[n] > 0 {
			left[n]--
		} else {
			lost++
		}
	}
	arrived := 0 // what the result holds that the document did not
	for _, k := range left {
		arrived += k
	}
	if brought > arrived {
		lost += brought - arrived
	}
	return lost
}

// note records an operation's fate on the document. Caller holds s.mu, or has the document to itself.
func (d *document) note(f docFate) {
	if f.taggingDropped {
		d.taggingDropped = true
	}
	d.lostAnnots += f.lostAnnots
	d.lostFields += f.lostFields
}
