package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nib/internal/ceremony"
	"nib/internal/p2p"
	"nib/internal/rendezvous"
	"nib/internal/sign"
)

// ceremonyID is the ceremony identity an armed session carries: which proceeding this is,
// which hop of it, and the material every rendezvous derivation needs.
//
// **This is the import that did not exist.** Until P05.S04 `internal/server` imported neither
// `internal/ceremony` nor `internal/rendezvous`, so the whole of P04's output was reachable
// only from `nib rendezvous --self-test`. An arm knew a fingerprint, a bind, a mode and a
// transport, and nothing about the proceeding it was part of.
//
// It is OPTIONAL on the arm. A session without one is the manual and LAN path this route has
// always served, which D9 demotes rather than deletes.
type ceremonyID struct {
	inv  ceremony.Invitation
	hop  int
	gate *ceremony.CandidateGate
	// me and peer are the two ends of this hop, hex. Kept because the gate holds them
	// privately and the publish side needs its own.
	me, peer string
	// certPEM/keyPEM sign this party's candidate records. Held here because a record is
	// signed by the identity, not by the ceremony, and the publish path needs both.
	certPEM, keyPEM []byte
	// rzOn asks whether this machine may use the public DHT at all — the advanced-features switch,
	// read live. See ensureBootstrapped for why it is a function and why nil means allowed.
	rzOn func() bool

	// reServed records that this hop answered a re-delivery from its STORED contribution
	// (/pending 334). It is NOT `hasSigned` and must not be folded into it: `hasSigned` means
	// "this process signed", which a restart legitimately makes false, and every consumer of it
	// depends on that meaning — the pre-signing branch is the one that PUBLISHES CANDIDATES, and
	// a restarted party is exactly the party the initiator can no longer find.
	//
	// An atomic rather than a field under `mu`, deliberately. `Cached` sets it after file I/O, and
	// re-taking `mu` there to write a map is the shape the P08.S05 grill refused: `close()` nils
	// `reDelivery`, so a write-back racing it would RESURRECT the map after close while
	// `hasSigned()` does not check `closed` — two readers of one field permanently disagreeing.
	// A bool nothing clears has no such race, and needs no clearing: the arm is going away.
	reServed atomic.Bool

	// punch is D33's per-(hop, side) packet budget, shared with the OTHER ceremonyID this machine
	// holds for the same ceremony (P07.S09b). Set by punchBudget() below; read by diagnose() so
	// the drops reach D19's sentence. Guarded by mu, like every other field diagnose() reads.
	punch *punchBudget

	// end is the ONE socket the DHT and the armed listener share, and rz is the rendezvous
	// server on its DHT view. Both nil on the TCP transport: only `setupSharedEndpoint` and
	// `dialerCeremony` set them, and `handleSessionArm` reaches the first for a QUIC ceremony
	// only. See the TCP-ceremony limit stated at that route's plain-listener door.
	end *p2p.SharedEndpoint
	rz  *rendezvous.Server
	// borrowedEndpoint marks `end` and `rz` as somebody else's, so `close()` leaves them alone
	// (/pending 376).
	//
	// **It exists because the endpoint is an ARTIFACT of where it was created, not a property of a
	// ceremony.** `deliveryCeremony` builds this struct out of identity alone — the invitation, the
	// hop, the gate, the two fingerprints and the keys — and `setupSharedEndpoint` bolts a socket
	// on afterwards. A delivery round that called it per leg therefore opened one UDP socket, one
	// QUIC transport and one whole DHT server PER PARTY, each with its own
	// `rate.NewLimiter(250, 64)` — so W legs meant W×250/s of DHT send budget leaving one host with
	// nothing bounding the total. The limiter is per server by construction (`dht.go`), and its own
	// comment records what draining a shared burst did the last time.
	//
	// `Publish`/`Fetch` take their seed and salt per CALL, so one rendezvous server already serves
	// many targets, and one QUIC transport dials many peers. Nothing about a round needs more than
	// one of either.
	borrowedEndpoint bool
	// mu guards every field a background goroutine writes and another goroutine reads:
	// `punch`, `portMap`, `closed`, `reDelivery`, `self`, `mapUnroutable` and `mapRefused`.
	//
	// **The doc used to justify the lock ENTIRELY by `stopNet`** — *"written at
	// `startArmedRendezvous`'s third statement, read by close(), with no lock and nothing but a
	// tight window keeping -race quiet"* — and P08.S05f deleted both that field and that
	// function. Rewritten rather than trimmed, because a mutex whose stated reason no longer
	// has a writer reads as a lock nobody needs, and the contention it actually carries is
	// real: `setPortMap` and `setSelf` run on the publish path while `close()` and
	// `diagnose()` read on others.
	mu sync.Mutex
	// portMap is the router port-mapping lease for this arm (S07): obtained at publish,
	// refreshed while armed, deleted by close(). nil when the tier obtained nothing. Guarded
	// by mu.
	portMap *portMapper
	// closed guards the narrow window where close() runs BEFORE the publish path has stored
	// portMap (diff-grill #4): a setter arriving after close acts immediately rather than
	// storing state nothing will ever tear down.
	closed bool
	// reDelivery caches THIS hop's co-signed output so a reconnect after the signature but before
	// the initiator read it re-delivers the SAME bytes instead of signing again (P05.S10, D18/D24).
	// Keyed on sha256 of the INBOUND (the peer's already-signed document): keying on the hop alone
	// would hand a reconnect with a different document the wrong signature. The ceremonyID is
	// already per-hop, so the hop is implicit. Guarded by mu; cleared by close, so no signed bytes
	// outlive the ceremony. In-memory only — the process-kill persistence D24 names is P08's.
	reDelivery map[string][]byte
	// self is this side's most recent DHT self-address probe — its mapping CLASS and whether the
	// mapped address is in shared (CGNAT) space. `ProbeSelf` computes the full result but the
	// publish path used only the addresses and DISCARDED the class (P05.S11 deepdive); retained here
	// (under mu, last-write-wins) so the failure diagnosis (D19 cause 3) can read it. Zero value is
	// MappingUnknown, which degrades cause 3 to cause 4 cleanly.
	self rendezvous.SelfAddress
	// mapUnroutable is true once the router answered the port-map tier with an address that could
	// not be published (double-NAT / RFC-1918 / low port) — distinct from "the tier got no answer",
	// because D9's cause-3 advice diverges: an unroutable answer means a VPN, never a port-forward.
	mapUnroutable bool
	// mapRefused is true once a gateway ANSWERED the port-map tier with a refusal — a NAT-PMP or
	// PCP result code, or an IGD UPnPError. The opposite fact from silence: the router is the
	// user's, is reachable, and said no (/pending 263).
	mapRefused bool
	// peerSeen becomes true once the feed has admitted a candidate for the peer — the "the peer
	// published" signal for the D19 diagnosis (P05.S11). Atomic, not read off the gate: the gate is
	// not concurrent-safe and the ARM polls its diagnosis WHILE the feed is running, so cause 1 must
	// key on a signal safe to read live. Set by feedCandidates as it sends each candidate.
	peerSeen atomic.Bool
	// recordRefused / recordEmpty are the D19 cause signals for "the peer published but the gate
	// could not use it" — snapshotted from the gate stats in feedCandidates (the gate's ONLY
	// writer) so diagnose() reads atomics, never the gate itself. The live arm-side diagnosis
	// (sessionStatus.status -> diagnose) runs WHILE the feed is still writing the gate, so a direct
	// gate.Stats() read there is a data race; these atomics are how the invariant "diagnose reads
	// only guarded signals" survives the P05-close fix that added the cause (v1.117.106).
	recordRefused atomic.Bool
	recordEmpty   atomic.Bool
	// bootstrapDone gates the ARM-side live diagnosis: until the DHT bootstrap has had its chance,
	// zero DHT responses means "still warming up", not "unreachable", and showing cause 2 then is a
	// scary false alarm on a healthy machine (P05.S11 diff-grill). Set once, inside
	// ensureBootstrapped, which is the only thing that bootstraps.
	bootstrapDone atomic.Bool
	// bootstrapOnce/bootstrapErr are ensureBootstrapped's door. See its comment.
	bootstrapOnce sync.Once
	bootstrapErr  error
	// linkSeenAt is when this arm last resolved its OWN expected peer on the local link, in unix
	// nanoseconds; zero means never. Written by answerLoop's sighting hook, read by holdDHT.
	// Atomic because the answer loop and the candidate feed are different goroutines.
	linkSeenAt atomic.Int64
	// linkWatchAt is when this arm STARTED watching the link, same units. It is what makes "never
	// seen" different from "not looking": the dial side sets neither and is unaffected, and an arm
	// that has not heard anything yet is still owed its budget rather than released on a race
	// between its answer loop starting and the candidate feed's first wait ending.
	linkWatchAt atomic.Int64
}

// watchingLink records that this arm has started listening for its peer on the link.
func (c *ceremonyID) watchingLink(at time.Time) {
	if c == nil {
		return
	}
	c.linkWatchAt.CompareAndSwap(0, at.UnixNano())
}

// noteLinkSighting records that the party this arm is waiting for is on the local link.
//
// **It is the arm's half of ADR-011, and the signal was already being computed.** `answerLoop`
// resolves `resolve(pins, seen)` on every iteration, where `answerHopSeekers` built `pins` from
// this arm's own expected peer — so "the party I am waiting for is on this link" was already
// asked, already screened against PINS rather than wire bytes (L1: a stranger's announcement does
// not resolve, and never reaches here), and simply had no reader for this purpose.
func (c *ceremonyID) noteLinkSighting(at time.Time) {
	if c == nil {
		return
	}
	c.linkSeenAt.Store(at.UnixNano())
}

// holdDHT blocks until this ceremony may reach the public DHT, and reports whether it may at all
// (false means the ceremony ended first).
//
// # Why there is a hold at all (criterion 10's 2026-08-21 amendment)
//
// D8 races every tier at once, and for the DIAL that is right. For the PUBLISH it is a pure cost
// in the case D8's own "why LAN first" calls the most common: two people in the same office,
// where the LAN tier was always going to win. Publishing anyway hands ~8 storing nodes and dozens
// of traversal nodes both parties' office IP, their permanent SPKI, and — the part that is worse
// than the IP — a target only these two ever touch, so a node holding it can see that one other
// specific address came looking. For a small practice, who is signing with whom is frequently the
// privileged fact.
//
// **This paragraph was the only copy of that argument in the tree, and it lived inside
// `startArmedRendezvous`, which P08.S05f deleted as dead.** `publishLoop` states the RULE the
// suppression enforces; this states why anyone would want it. Moved rather than dropped: the
// wait is a privacy decision, and a wait with no recorded reason is the first thing a later
// slice tunes away.
//
// **Why a renewable hold rather than a duration.** S05d gave the DIAL side a decisive answer —
// `peerAddresses` browses before the race, so a LAN candidate is the link having already answered.
// The arm has no such one-shot answer: it is waiting, and in a relay it may wait through seven
// other hops. Measured at nine parties, that is exactly who leaked — instances 1 and 2 reached the
// DHT zero times and 3 through 9 reached it twice each, which is precisely the parties whose turn
// comes after a fixed window closes.
//
// So the arm holds on EVIDENCE and re-asks: every sighting of its own expected peer pushes the
// deadline out by `lanFirstBudget`, and a link that stops carrying that peer stops renewing. It
// degrades in the right direction — a genuinely remote ceremony never renews at all and pays
// `base`, which is the same cost it paid before this existed.
//
// On the dial side nothing writes `linkSeenAt`, so the loop below runs zero times and the
// behaviour is identical to the plain wait it replaced. That is deliberate: one door, and the
// side that does not need renewal does not get a second code path (ADR-009).
func (c *ceremonyID) holdDHT(ctx context.Context, base time.Duration) bool {
	if !waitCtx(ctx, base) {
		return false
	}
	for {
		ns := int64(0)
		if c != nil {
			ns = c.linkSeenAt.Load()
			if ns == 0 {
				// Never heard anything YET is not the same as not looking. Measuring from when
				// the watch began is what stops the release being a race between the answer loop
				// starting and this wait ending: announcements arrive at 2/s, `base` is two
				// seconds, and a first sighting that lands at 2.1 s would otherwise have missed.
				// A genuinely remote arm therefore pays exactly one `lanFirstBudget` and then
				// publishes, which is the acceptance clause in as many words.
				ns = c.linkWatchAt.Load()
			}
		}
		if ns == 0 {
			return true // nobody is watching the link at all — the dial side, unchanged
		}
		left := lanFirstBudget - time.Since(time.Unix(0, ns))
		if left <= 0 {
			return true // the link went quiet and stayed quiet
		}
		if !waitCtx(ctx, left) {
			return false
		}
	}
}

// waitCtx sleeps for d, reporting false if ctx ended first. A non-positive d still checks ctx, so
// a caller cannot skip cancellation by asking for no wait.
func waitCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// ensureBootstrapped is the ONE door onto the DHT's first contact with the network (ADR-009),
// and it is LAZY.
//
// **P07.S05d, and it is a packet count rather than an argument.** P03's exit criterion says a LAN
// ceremony completes with NO outbound internet traffic. Measured in the namespace with an nft
// counter on off-link traffic: a two-party LAN ceremony emitted 0 packets and a four-party LAN
// relay emitted 120. The difference is the invitation. THREE sites bootstrapped eagerly — the
// dialer at construction, and BOTH arm paths, which are different functions (`startArmedRendezvous`
// for TCP, `runCeremonyReceive` for QUIC) — so the public DHT was contacted on every hop of every
// ceremony that carries an invitation, which is every ceremony P07 builds. It survived four phases
// because the only `--lan` run was the two-party one, which has no invitation and therefore no
// ceremony object at all: the run that was supposed to prove the criterion was the one shape that
// could not reach the defect.
//
// **Two of those three sites remain (P08.S05f).** `startArmedRendezvous` was deleted as dead —
// its own guard could never be false, because the TCP arm reached it with no rendezvous open and
// the QUIC arm never reached it at all. The count above is kept in the past tense it was written
// in: it is the record of what was measured, and this door's rule does not depend on how many
// sites it replaced.
//
// Lazy alone would not have been enough, and that is the other half of the fix. `publishLoop`
// already waits `browseWindow` before its first publish and says why; `feedCandidates` did not
// wait before its first Fetch. So a bootstrap deferred to first use, with an unwindowed fetch
// immediately after it, moves the first off-link packet by microseconds. Both DHT verbs now come
// through this door, and both are behind the window.
//
// **Once per ceremony object is exactly the attempt count the three eager calls already had** — a
// fresh ceremonyID per hop on the dialer, one per arm — so `sync.Once` preserves today's behaviour
// rather than introducing a new limit on retry. Said out loud because a future reader will
// otherwise read Once as one.
//
// **On a SHARED endpoint the object is not the unit of network contact (/pending 710 R4-6).** The
// delivery round opens one `rz` (`openRoundRendezvous`), stamps a door `ceremonyID` over it, and
// every leg borrows the same `rz` into its own `ceremonyID` — so one DHT server is bootstrapped once
// per leg that reaches the DHT, plus once by the door. That is deliberate and not a missed dedupe:
// hoisting the Once onto the shared `rz` would let the FIRST leg's ctx govern the attempt for the
// whole round, and a leg that ends early (the LAN answered) mid-bootstrap would cache a cancelled
// attempt for every later leg — a round that could no longer reach the DHT at all. A re-bootstrap
// over a warm routing table is a traversal from nodes already held; its cost is unmeasured, and the
// live-DHT harness that could measure it is `/pending 2`'s.
//
// The first caller's ctx governs the attempt and later callers get the cached result; every caller
// is bound to the ceremony's own lifetime, so a ctx that dies is a ceremony that is ending.
func (c *ceremonyID) ensureBootstrapped(ctx context.Context) error {
	if c == nil || c.rz == nil {
		return errNoCeremony
	}
	// **The rendezvous switch, at ADR-011's one door** (`/pending 451`). That ADR already made this
	// function the single lazy entrance to the public DHT — *"nothing reaches the public DHT until
	// `browseWindow` has elapsed: the bootstrap is lazy behind ONE door"* — so a user who has
	// switched the DHT off is refused here and nowhere else, and the refusal is the socket not
	// being opened rather than a panel not being drawn.
	//
	// **A predicate rather than a bool, because the answer can change while a ceremony is open.**
	// It is nil on the paths that have no server behind them (the CLI, and tests that build a
	// ceremony directly), and nil means allowed — a hole that `TestEveryCeremonyThisServerUsesIsGated`
	// closes by asserting every production construction is stamped.
	if c.rzOn != nil && !c.rzOn() {
		return errRendezvousOff
	}
	c.bootstrapOnce.Do(func() {
		bctx, cancel := context.WithTimeout(ctx, bootstrapBudget)
		defer cancel()
		c.bootstrapErr = c.rz.Bootstrap(bctx)
		// Set INSIDE the door, at the moment the attempt completes, rather than at the old
		// call sites. D19's arm-side diagnosis is gated on this flag, and a lazy path that
		// never bootstraps must not leave a reader believing it did: a ceremony the LAN
		// answered never bootstraps and now never claims to have.
		c.bootstrapDone.Store(true)
	})
	return c.bootstrapErr
}

// dhtPublish and dhtFetch are the only roads to the DHT's two verbs, and each goes through
// `ensureBootstrapped` first (/pending 690).
//
// **The door guarded the bootstrap and not the verbs, so three roads went around it.** The round's
// end-state publish and the pre-hop end-state pull never called it, and the candidate feed called
// it and discarded its refusal — `_ = c.ensureBootstrapped(ctx)`, then `Fetch` regardless. With
// an empty routing table a traversal starts from the node cache or the shipped seeds, so all three
// sent to strangers with the rendezvous switch OFF, measured at a loopback sink named in the cache
// (`rendezvousswitch_test.go`). Moving the door onto the verbs makes the refusal something no
// caller can drop, and `TestTheDHTVerbsHaveExactlyOneDoorEach` fails on a fourth road.
//
// **Only the switch refuses.** A bootstrap that FAILED is not fatal, which is what the feed always
// said of it: the verb then finds or reaches nothing, and D19's cause 2 is the sentence for that.
// The switch is re-read on every call, because the user can turn it back on while a ceremony is
// open and the next tick should see that.
func (c *ceremonyID) dhtPublish(ctx context.Context, seed, salt, value []byte) error {
	if err := c.ensureBootstrapped(ctx); errors.Is(err, errRendezvousOff) || errors.Is(err, errNoCeremony) {
		return err
	}
	return c.rz.Publish(ctx, seed, salt, value)
}

// dhtFetch is dhtPublish's read half — see there.
func (c *ceremonyID) dhtFetch(ctx context.Context, seed, salt []byte) ([]byte, int64, error) {
	if err := c.ensureBootstrapped(ctx); errors.Is(err, errRendezvousOff) || errors.Is(err, errNoCeremony) {
		return nil, 0, err
	}
	return c.rz.Fetch(ctx, seed, salt)
}

// reDeliverKey hashes the inbound document — the idempotency key for re-delivery (P05.S10).
func reDeliverKey(inbound []byte) string {
	sum := sha256.Sum256(inbound)
	return string(sum[:])
}

// Cached returns THIS hop's previously co-signed output for `inbound`, or nil if this hop has not
// signed that document (a cache miss runs the fresh exchange). Nil after close, so a re-delivery
// races a teardown to a clean miss rather than a signature off a dead ceremony.
func (c *ceremonyID) Cached(inbound []byte) ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, nil
	}
	hit := c.reDelivery[reDeliverKey(inbound)]
	c.mu.Unlock()
	if hit != nil {
		return hit, nil
	}
	// **A miss in memory is not a miss (P08.S02, C01).** The map dies with the process, and D24's
	// whole subject is a ceremony that outlives one. A party killed after signing and restarted has
	// its contribution on disk — `Store` put it there before the frame went out — and without this
	// read-through the reconnect falls through to `Contribute` and stacks a SECOND signature from
	// one identity, which is what D24 forbids and what C01 counts on the artifact.
	hit, err := c.persistedFor(inbound)
	if hit != nil {
		// **The signal /pending 334 asked for, and it is set HERE rather than derived later.**
		// A disk hit is the only way a hop answers without signing in this process, so this is
		// the one place that knows a re-delivery was served. Without it the clean-completion
		// branch reads `!hasSigned()` — true across a restart — and tears the arm down, so a
		// SECOND lost writeback meets a closed listener and the party is unreachable for the rest
		// of the ceremony.
		c.reServed.Store(true)
	}
	return hit, err
}

// servedReDelivery reports whether this hop answered from its stored contribution rather than by
// signing in this process. See `reServed`.
func (c *ceremonyID) servedReDelivery() bool {
	return c != nil && c.reServed.Load()
}

// persistedFor returns this ceremony's stored contribution if it is genuinely THIS hop's answer to
// `inbound`, and nil otherwise.
//
// # Why it is not simply "read document.pdf"
//
// The mirror holds ONE `document.pdf` per ceremony, overwritten at every hop, while the cache is
// keyed on `sha256(inbound)` — and the field's own comment says why that key: *"keying on the hop
// alone would hand a reconnect with a different document the wrong signature."* Reading the file
// back unconditionally would be exactly that, one process boundary out.
//
// So the file is returned only if it is demonstrably the continuation of this inbound: **a byte
// prefix extension**, which is the same test `Initiate` applies to what comes back to it, and sound
// for the same reason — a co-signature is an incremental append, so a legitimate result is always
// the inbound plus a trailing update (`internal/sign`, trailing_test.go).
//
// It is also attacker-controlled input: `~/nib/ceremonies/` is ordinary files under the user's home,
// and `ReadMirror`'s own comment already makes that argument about the record. A planted file that
// is not an extension of the document actually offered is refused here rather than returned to a
// peer as this machine's signature.
func (c *ceremonyID) persistedFor(inbound []byte) ([]byte, error) {
	_, pdf, err := ceremony.ReadMirror(defaultOutputDir(), c.inv.ID, time.Now())
	if err != nil {
		// **NOT-EXIST IS A MISS, and getting this wrong broke two ceremony tests.** The first cut
		// of this branch returned every error as UNKNOWN, on the reasoning that "`ReadMirror`
		// returns a missing document as `(record, 0 bytes, nil)`". That is true of a missing
		// `document.pdf` and false of a missing `record.json`, which is the ordinary case: the
		// FIRST hop on a machine has no mirror at all, so every fresh ceremony began by refusing
		// itself. The distinction the caller needs is not "did a call fail" but "is the answer
		// knowable", and an absent store answers cleanly: this hop has not signed.
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		// **Everything else is UNKNOWN, not a miss (/pending 320).** This used to collapse to nil:
		// a permission problem, an I/O fault, a damaged mirror and a version skew were one branch
		// with a genuine absence, so "I could not find out whether I signed" was reported as "I did
		// not sign" — and the caller signed again. A skew is the sharpest of them: it means this
		// build cannot read a contribution it may well have written itself.
		return nil, err
	}
	if len(pdf) == 0 {
		return nil, nil // nothing stored for this ceremony yet: a real miss
	}
	if !bytes.HasPrefix(pdf, inbound) {
		// Either a different hop's document, or something planted. Not this hop's answer, so a
		// miss — the fresh exchange then runs, which is the safe outcome. **A miss and not an
		// error, deliberately**: this says "what is stored is not an answer to THIS question",
		// which is knowledge, where the branch above says the question could not be asked.
		return nil, nil
	}
	if len(pdf) == len(inbound) {
		return nil, nil // no contribution appended: nothing was signed here
	}
	return pdf, nil
}

// Store records THIS hop's co-signed output for `inbound`, so a later reconnect re-delivers it. A
// Store arriving after close stores nothing (the closed-flag pattern setStopNet/setPortMap use), so
// no signed bytes are kept on a ceremony nothing will tear down — **and it SAYS so, with
// `errStoreAfterClose` (/pending 666).** It used to answer nil, which `Receive` reads as "kept": the
// signature went to the peer, this machine held no copy in memory or on disk, and D24's "Signed,
// but not saved" never fired. Nothing is written for it either: the close may be the proceeding's
// own close-out, which has MOVED the folder a mirror would be written into (ADR-012).
//
// **The in-memory half never produces an error (P08.S02).** That record cannot fail; the
// signature is returned by the interface so the DURABLE half — which `Receive` performs, because it
// owns the ordering against the frame — has somewhere to be reported from. Keeping both halves on
// one method would put an fsync inside `c.mu`, which `diagnose` also takes on the 800 ms status
// poll, stalling `/api/session/status` and `/api/session/disarm` for its duration.
func (c *ceremonyID) Store(inbound, final []byte) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errStoreAfterClose
	}
	if c.reDelivery == nil {
		c.reDelivery = map[string][]byte{}
	}
	c.reDelivery[reDeliverKey(inbound)] = final
	c.mu.Unlock()

	// **The durable half, and it is OUTSIDE the mutex on purpose.** `diagnose` takes `c.mu` and is
	// reached from `GET /api/session/status`, which the UI polls every 800 ms, and from
	// `/api/session/disarm`. An fsync of the whole document inside the critical section stalls both
	// for its duration — and the document can be large. The in-memory record above is what a
	// reconnect inside this process needs and it is cheap; the disk write is what a reconnect in a
	// NEW process needs and it is not.
	//
	// Its error is returned rather than logged, which is the point of the widened interface: D24's
	// "signed but not saved" is a sentence the SIGNER has to see, and until this slice the only
	// channel was a `log.Printf` into a stderr a double-clicked launch sends nowhere.
	return c.persistContribution(final)
}

// errStoreAfterClose is why a signature made on an arm that had already closed was not kept. It
// reaches the signer as the reason on "Signed, but not saved", so it is a sentence for a person.
var errStoreAfterClose = errors.New("Nib had stopped listening for this ceremony by the time the " +
	"signature was made, so it kept no copy of its own")

// persistContribution writes this hop's co-signed document to the mirror, durably (D24, P08.S02).
//
// It is `mirrorHop`'s work moved to where the ORDERING can be stated: `mirrorHop` runs from
// `openArrival`, after `p2p.Receive` has already put the document on the wire, so the bytes reached
// the peer first and the disk second, best-effort. D24 wants the opposite and says why — a crash
// between signing and delivering must still leave the signature somewhere.
func (c *ceremonyID) persistContribution(final []byte) error {
	rec, err := ceremony.Extract(final)
	if errors.Is(err, ceremony.ErrNoRecord) {
		// An ordinary two-party co-sign: no ceremony, nothing to mirror, and not a failure. Note
		// this is also why such a co-sign leaves the receiving machine with an in-memory document
		// only — a pre-existing gap this slice does not widen and does not close.
		return nil
	}
	if err != nil {
		return fmt.Errorf("this hop's document carries a ceremony record that cannot be read: %w", err)
	}
	if _, err := ceremony.WriteMirror(defaultOutputDir(), rec, final); err != nil {
		return fmt.Errorf("ceremony %s could not be written to %s: %w",
			rec.ID, defaultOutputDir(), err)
	}
	return nil
}

// hasSigned reports whether this hop has produced any signature — the receiver's "am I past the
// gate" signal, since a lost writeback is otherwise indistinguishable from a clean completion.
//
// **It reads memory only, and does NOT read through to disk the way `Cached` now does (P08.S02).**
// The P08.S02 deepdive proposed that it should, on the ground that a restarted party otherwise
// takes the pre-signing branch and spends a fresh publish and punch budget on a hop already signed.
// That is true and it is the wrong conclusion: the pre-signing branch is the one that PUBLISHES
// CANDIDATES, and a party that has just restarted is exactly the party the initiator can no longer
// find. The post-signing branch only accepts — it assumes the peer already holds this address —
// which is sound within one process and false across a restart.
//
// So a resumed party re-races and is findable, and the re-delivery still happens: the reconnect
// reaches `Cached`, which reads through, and the cached bytes are returned before consent. The cost
// is one publish; the alternative is a party nobody can reach.
func (c *ceremonyID) hasSigned() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reDelivery) > 0
}

// setSelf records this side's DHT self-address probe (mapping class + shared-space) for the D19
// diagnosis (P05.S11). Under mu; last-write-wins across re-race iterations — the NAT class is a
// property of this host, stable across them.
func (c *ceremonyID) setSelf(self rendezvous.SelfAddress) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.self = self
	c.mu.Unlock()
}

// markMapUnroutable records that the port-map tier got an UNROUTABLE answer (double-NAT). Monotonic:
// once true it stays, so a later iteration's no-answer does not erase the double-NAT signal.
func (c *ceremonyID) markMapUnroutable() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.mapUnroutable = true
	c.mu.Unlock()
}

// markMapRefused records that a gateway answered the port-map tier and REFUSED. Monotonic for the
// same reason as its sibling: a later iteration finding no gateway must not erase the fact that one
// answered.
func (c *ceremonyID) markMapRefused() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.mapRefused = true
	c.mu.Unlock()
}

// setPortMap stores the mapper close() will tear down, and closes whatever it replaces.
//
// **The replace case became reachable at v1.117.123** (/pending 256), which turned the one-shot
// publish into a republish loop: every cycle builds a fresh mapper, and overwriting the field
// orphaned the previous one — its refresh goroutine still running, its router mapping still
// installed, and nothing holding a handle to either. It is reachable in one ordinary ceremony,
// not a corner: the republish period is 240 s inside a 300 s connect deadline.
//
// The old mapper is closed OUTSIDE the lock. close() joins a goroutine and then talks to the
// router on a fresh context, and holding the ceremony's mutex across that would stall every
// other reader of it for up to the join timeout.
func (c *ceremonyID) setPortMap(pm *portMapper) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		pm.close() // close() already ran; delete this mapping rather than leak it
		return
	}
	old := c.portMap
	c.portMap = pm
	c.mu.Unlock()
	if old != nil && old != pm {
		old.close()
	}
}

// nodeCacheDir is where the DHT's node list lives.
//
// **The config directory, not `~/nib`.** A node cache is a list of IP addresses this machine
// has spoken to, and `~/nib` is the DOCUMENT output directory — the folder a small practice is
// most likely to put in Dropbox or a network share, because it is where their finished client
// files land. It is also created 0755 by the save path, so `writeNodes`' own 0700 MkdirAll is
// a no-op there and the file's existence and mtime are world-readable on a shared machine:
// a per-user signal of *this person does remote signings, most recently at T*. The config
// directory is 0700 and is where the vault already lives.
func nodeCacheDir(configDir string) string { return filepath.Join(configDir, "dht-nodes") }

// setupSharedEndpoint opens the ceremony's shared QUIC socket and its rendezvous WITHOUT a
// listener (P05.S09): the symmetric-racing coordinator owns the single handshaked listener, and a
// transport permits only one. `connect` arms the listener on top, so the arm and the dialer set
// the endpoint up the same way.
//
// **It is the ARM side's only door to a ceremony's shared socket, and that is new (P08.S05f).**
// There used to be a second — `openRendezvous`, whose QUIC branch did this plus `QUICListenOn` —
// and it was unreachable: `handleSessionArm` takes the shared-endpoint path for every QUIC
// ceremony and only ever reached `openRendezvous` on TCP, where it returned before opening
// anything. It is deleted rather than left as an alternative spelling of this function (ADR-009).
//
// The DIAL side is NOT this door: `dialerCeremony` opens its own endpoint inline with the same
// three calls. Said rather than implied, because "the only door" would otherwise read as
// repo-wide and be false at the first grep — two production sites call `NewSharedEndpoint`.
func (c *ceremonyID) setupSharedEndpoint(bind, configDir string) error {
	end, err := p2p.NewSharedEndpoint(bind)
	if err != nil {
		return err
	}
	rz, err := openRendezvous(end.DHT(), nodeCacheDir(configDir))
	if err != nil {
		end.Close()
		return err
	}
	c.end, c.rz = end, rz
	return nil
}

// close tears the ceremony's network down IN ORDER, and the order is the whole of it.
//
// rendezvous first, then the socket. Three of the six plausible orderings panic the process:
// any that closes the mux while the DHT server is still reading it. The one existing call site
// in the tree gets this right only by accident of `defer` LIFO, with nothing naming the rule.
func (c *ceremonyID) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	mapper := c.portMap
	// Drop the signed outputs with the ceremony. **The parenthetical this line used to carry —
	// "D6: no signed bytes at rest" — was false of the system and is corrected here (2026-08-29,
	// the P08.S01 deepdive):** `mirrorHop` (below) writes the same co-signed document to
	// `~/nib/ceremonies/<id>/document.pdf` on both sides of every hop, so signed bytes are already
	// at rest and have been since P07.S02a. What this line actually does is drop the IN-MEMORY
	// copy, which is worth doing on its own terms. Their retention is the close-out prune's
	// question, and there is no such prune: ADR-012 made the close-out a MOVE into
	// `~/nib/ended/` precisely so nothing deletes the only copy of a party's own signature,
	// and it records that removing what was moved is `/pending 361` rather than an oversight.
	//
	// **`/pending 425` claimed this line was stale and said the prune "has three production
	// callers via closeOutCeremony". It does not.** The parenthetical here used to point at
	// `ceremony.RemoveMirror`, which has exactly ONE caller — `unconvene` (`convene.go`) —
	// because ADR-012 keeps it as the ROLLBACK's verb and not the close-out's. So the entry's
	// correction was itself wrong, and what was actually imprecise was "no caller YET", which
	// implies a prune exists and is unwired. Nothing of the sort exists.
	c.reDelivery = nil
	c.mu.Unlock()
	// The mapping is released before the sockets close. Its delete opens its OWN socket to the
	// gateway (portmap.Client.Unmap dials fresh) on a FRESH context (grill C2), so it neither
	// needs c.end nor rides any ctx this function cancels; it joins the refresh goroutine first so
	// nothing re-creates the mapping after the delete (grill C3).
	// **A borrowed endpoint is not torn down here, and the ordering below is why this is a flag
	// rather than a nil check.** This function's own doc says three of the six plausible orderings
	// panic the process — any that closes the mux while the DHT server is still reading it — so an
	// endpoint with two potential closers is a panic waiting for a schedule. Ownership is recorded
	// once, at the point it is lent, and only the owner closes.
	if c.borrowedEndpoint {
		return
	}
	if mapper != nil {
		mapper.close()
	}
	if c.rz != nil {
		c.rz.Close()
	}
	if c.end != nil {
		c.end.Close()
	}
}

// borrowEndpoint lends this ceremony an endpoint somebody else owns and will close (/pending 376).
//
// **The lender must outlive every borrower.** A round holds one endpoint for the whole walk and
// each leg borrows it; the round's `defer` is the single teardown. Nothing here can enforce that
// lifetime, so the rule is stated where it can be read: borrow only from a scope that closes after
// you do.
func (c *ceremonyID) borrowEndpoint(end *p2p.SharedEndpoint, rz *rendezvous.Server) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.end, c.rz, c.borrowedEndpoint = end, rz, true
}

// checkArrival is C17: the party reconciles the document it was handed against the invitation
// its arm was built from, BEFORE the consent gate.
//
// # What it asks, and the one it deliberately does not
//
// `ceremony.CheckRecord` — a record is there, its convener signature verifies, and its digest
// rule is one this build can compare against. Then `MatchesRecord`, which compares the
// invitation's commitment against the record's and so binds this invitation to exactly ONE
// record, covering every axis the preimage covers.
//
// **`CheckDocument`'s hash comparison IS asked, and only where it is answerable (P08.S03, C04).**
//
// It used to say the comparison was not asked at all, and the measurement behind that is still
// true of the case it measured: a document a counterparty is handed usually carries at least the
// sender's co-signature, that signature is visible on every production path, `ContentDigest`
// hashes `/Annots`, and an UNCONDITIONAL comparison therefore answers *"these are not the same
// document"* about an honest hop — accusing a convener of tampering.
//
// What that reasoning missed is the arrival with NO signature on it at all: the first signing
// party of a ceremony whose convener carries rather than signs. There the digest is comparable and
// it is the only content anchor that party has, and without it a different document carrying the
// same valid record was admitted. So the comparison runs when there is no signature blob, and is
// skipped the moment there is one. See the call site at the bottom of `checkArrival`, and
// `ceremony.CheckRecord` for the split.
//
// # Why it is here and not in the confirmer
//
// ADR-009: the gate is one door, and its guard asserts that both callers route THROUGH it
// rather than asserting the text this function prints. There are TWO: `sessionConfirmer.Confirm`,
// where a received document exists before the user sees it, and `handleSessionInitiate`, where a
// pasted invitation supplies the roster whose label, capacity and recital the local signature is
// about to carry. This comment named only the first until P07.S07b, and the second had no check.
//
// # `telling` is the session whose status says the anchor is running (/pending 359)
//
// The content anchor at the bottom is the slow step, and it runs before either party has been shown
// anything. Every production caller passes the server's session so its window can say "Checking the
// document…" for exactly that step; nil tells nobody and is for a test driving the gate directly
// (`TestEveryArrivalCheckTellsTheSession` holds the production callers to it).
func (c *ceremonyID) checkArrival(pdf []byte, now time.Time, telling *session) error {
	// **The whole gate is "checking the document", not the hash alone** (/pending 359). The record
	// check on the next line is a wait of its own — 1.7–12 s on the 3.6–20 MB documents measured
	// below — and it runs on EVERY arrival, signed or not, where the hash runs on hop 1 only. So
	// the words go up here and the deferred call takes them down on every way out.
	defer telling.checkingDocument()()
	rec, err := ceremony.CheckRecord(pdf, now)
	if err != nil {
		return fmt.Errorf("this document's ceremony record could not be checked: %w", err)
	}
	// **A ceremony begun under a retired digest rule is not continued on this build** (D1, P02.S08). The record check
	// above accepts one, since a finished ceremony's roster verdict does not need the digest; the hash below runs on
	// hop 1 only; so without this line hop 2 of a rule-6 ceremony would be signed on a build that cannot compute its
	// digest. First, so the answer is the version difference and not whatever else the old record fails to match.
	if err := ceremony.RequireComputableRule(rec); err != nil {
		return err
	}
	// **The signing party's OWN deadline check, with the convener bypassed (P08.S04a, D28).**
	//
	// Until this line the only `Expires`-vs-`now` comparison a signer ran was `Record.Verify`'s
	// `MaxCeremonyLife` ceiling — which refuses a deadline too far in the FUTURE and never one in
	// the past. The one refusal that exists, `checkCeremonyDeadline`, has a single production
	// caller and it is on the dialing side, so whoever convened owned the only clock and a signer
	// could be collected into a proceeding D28 declares over.
	//
	// **Budget ZERO, and it is load-bearing** — see `recordOutlivesBudget`. Reserving a hop's worth
	// here refuses honest hops: the convener admits at 29m20s and the worst-case lag to this gate
	// is 22m20s, so the whole margin is 7m00s and that margin IS the clock-skew tolerance.
	//
	// **Placed HERE and not earlier**, which is the other half of the design: this runs downstream
	// of `rd.Cached`, so a party who already signed can still hand that signature over after the
	// deadline. A gate above the cache would refuse a re-delivery and destroy a signature already
	// made — the outcome D24 exists to prevent.
	if err := recordOutlivesBudget(rec, now, 0); err != nil {
		return err
	}
	// Returned unwrapped: MatchesRecord's sentences already name the axis and the two values,
	// and a preamble in front of "the invitation commits to ceremony X and this document's
	// record commits to Y" makes the user read past the diagnosis. Unwrapped also keeps
	// `errors.Is(err, ceremony.ErrRosterMismatch)` answerable by the caller.
	if err := c.inv.MatchesRecord(rec); err != nil {
		// **Mapped onto the p2p sentinel so it can carry a wire code (P08.S04a).**
		// `internal/ceremony` cannot be imported from `internal/p2p`, so the two sentinels are
		// mirrored rather than aliased and the join is here. Without it this refusal has reached
		// the initiator as bare EOF since P07 — a 502 with a D19 NETWORK cause, for a peer that
		// connected and refused. `errors.Is(err, ceremony.ErrRosterMismatch)` still answers, which
		// `MatchesRecord`'s own doc requires.
		if errors.Is(err, ceremony.ErrRosterMismatch) {
			return fmt.Errorf("%w: %w", p2p.ErrRosterMismatch, err)
		}
		return err
	}
	// **The document is anchored to its own record, in the one window where that is answerable
	// (P08.S03, C04's decoy clause).**
	//
	// Everything above this line passes for a DIFFERENT document carrying the same valid record:
	// `CheckRecord` asks whether a record is there and verifies, `recordOutlivesBudget` asks about
	// the clock, and `MatchesRecord` binds the invitation to the roster commitment — none of them
	// compares the BYTES. So a convener able to present two documents under one ceremony id had
	// each party signing something different while all of them claimed one proceeding, which is
	// the substitution D29's identity pin exists to refuse and what `DocHash` was written for:
	// *"Every party agrees to the same bytes and a resumed hop can prove it."*
	//
	// **`DocHash` had no reader that compared it against the document's bytes.** It is read on the
	// signing path — `rosterPreimage` digests it, so `MatchesRecord` covers it transitively — but
	// that proves two parties hold the same RECORD, never that the record describes the document
	// in hand. The only byte comparison lived in `CheckDocument`, which had zero production
	// callers. This is its first.
	//
	// **LAST, after the older gates, because it is the newest one.** `AdmitContribution` states
	// the same precedence for itself — a new gate yields to the invariants it joins — and the
	// order is not cosmetic: a document that is both from another ceremony AND content-mismatched
	// must be refused as the roster mismatch, which carries a wire code, rather than as a content
	// mismatch, which is the more specific-sounding and less actionable of the two.
	//
	// **Gated on `HasSignatureBlob` and not on `Verify(...).State == Unsigned`**, which is a
	// different question. `Verify` once downgraded to `Unsigned` on any parse error from its
	// library (/pending 453 closed that, and P01.S02's sweep made a `/Kids`-nested blob `Invalid`
	// too), but `Unsigned` remains a verdict about signatures, not about bytes: a document whose
	// signature `Verify` judges some other way must not take this branch and be refused as
	// tampered — a false accusation for a library divergence. What this needs is "no signature at
	// all", which is what the blob check answers.
	//
	// **The window is narrow and the limit is measured rather than chosen.** `ContentDigest`
	// covers each page's `/Annots`, a visible signature adds a widget annot, and the production
	// path signs visibly — so from the first signature onward a document in flight legitimately
	// does not hash to its record, and an unconditional check here would refuse every honest hop
	// from 2 on. `ReadMirror` states the same limit for the same reason and takes the same shape.
	//
	// **What it does NOT close is recorded rather than implied.** `DocumentHash`'s own doc says
	// later parties get *"a byte-prefix relationship rather than a recomputable commitment"*, and
	// that the mechanism intended to replace it — byte prefix plus `AddedAfter == false` — *"was
	// measured at this slice's grill to PASS on a document whose first page had been blacked out
	// by the last signer"*. Nothing on the ARRIVAL path reads `AddedAfter` at all; a RETURN is asked
	// it (`p2p.nothingAfterTheLastSignature`, /pending 629), which is content after the last
	// signature and says nothing about content under one. So from the
	// first signature onward a party still has no content anchor. **That is a decided limitation,
	// not an open question: ADR-013.** The digest keeps its annots, so `DocHash` is a hop-1 anchor
	// and the signatures are what bind a party to bytes afterwards; the signature-stable digest
	// that would change it was refused on a measured price. (`/pending 358`, closed 2026-09-04.)
	//
	// **MEASURED, and it is why this is `DocumentHashFor` and not `CheckDocument`.** On a 4.4 MB
	// document: `CheckDocument` 13.8 s, `DocumentHash` alone 8.7 s, `CheckRecord` alone 4.8 s — and
	// `CheckRecord` has already run at the top of this function, so `CheckDocument` re-verified the
	// convener signature for nothing. Comparing the digest against the `rec` already in hand is the
	// same check for one parse.
	//
	// **It stays on the request path, by decision (`/pending 359`, 2026-10-12)**: a size threshold,
	// an asynchronous check and a raw-byte hash in the record were each declined. It is bounded —
	// the unsigned window is hop 1 only, so once per ceremony per side — and it scales with the
	// document.
	//
	// **Re-measured 2026-10-12 on this tree** (rule 6, after /pending 488; three runs each, on a
	// machine at load average 7–14, so read them as upper figures): `DocumentHashFor` 0.41–0.47 s
	// at 0.8 MB, 4.7–7.3 s at 3.6 MB, 6.7–10.0 s at 6.8 MB and 29–35 s at 20.1 MB — text-heavy
	// documents made the way the tier-4 harness makes its large one. `CheckRecord`, above, is
	// 0.1 s, 1.7–2.2 s, 2.5–3.9 s and 5.8–12 s on the same four.
	//
	// **So the wait says what it is**: `telling.checkingDocument()`, at the top of this function,
	// covers this hash and the record check before it.
	if !sign.HasSignatureBlob(pdf) {
		// Under the rule the record names (ADR-080): `RequireComputableRule` above has already refused a
		// rule this build cannot compute (`CheckRecord` accepts a retired one), so `herr` here is the
		// document's, never a version skew.
		got, herr := ceremony.DocumentHashFor(pdf, rec)
		switch {
		case herr != nil:
			// Named, because `DocumentHash` fails on an unreadable page and that reaches a user at
			// an arrival gate as a bare `page 3 is unreadable`. `ReadMirror` wraps the identical
			// case for the same reason.
			return fmt.Errorf("%w: this document's content could not be hashed, so it cannot be "+
				"checked against the record it carries: %v", p2p.ErrDocumentSubstituted, herr)
		case got != rec.DocHash:
			derr := fmt.Errorf("the document does not match the ceremony record: it hashes to %s "+
				"and the record was written for %s — these are not the same document",
				ceremony.ShortHash(got), ceremony.ShortHash(rec.DocHash))
			// **Wrapped onto a p2p sentinel so it can carry a wire code**, exactly as the roster
			// mismatch above is and for the same reason. Without it `refusalCode` returns 0,
			// nothing is written, and the initiator sees a bare EOF rendered as a 502 with a D19
			// NETWORK cause — inviting the retry a refusal must never invite. And this refusal
			// crosses the wire precisely when the sender skipped its own copy of this gate, which
			// is the attacker case this check exists for.
			return fmt.Errorf("%w: %w", p2p.ErrDocumentSubstituted, derr)
		}
	}
	return nil
}

// l3Roster is what the L3 gate is handed: the signing order and this proceeding's commitment,
// as primitives (P07.S03).
//
// **From the INVITATION, and that is the scope's own requirement rather than convenience.** S03
// says the gate reads "the record the party verified at arm time" and never the one carried by
// the document — a gate reading the document's own record answers its own question, which is
// reachable today because `Embed` refuses only an already-signed document, `Record.Verify` asks
// only that the signer appear in that record's own roster, and `ContentDigest` excludes
// attachments. The invitation is that verified copy: `MatchesRecord` binds it to exactly one
// signed record (P07.S02b's arrival gate), so its roster is the record's roster or the hop never
// got this far.
//
// Nil-safe: the manual and LAN paths have no ceremony, and the zero Roster is what tells the gate
// there is no signing order to be out of.
func (c *ceremonyID) l3Roster() p2p.Roster {
	if c == nil {
		return p2p.Roster{}
	}
	// **The version travels with the commitment.** It is this build's record format version, not
	// a field of the invitation, and that is the right value: the commitment is what THIS build
	// computes and verifies the record under. Two parties on different formats digest the same
	// roster to different hashes, their tokens differ, and D32's skew sentence — not an accusation
	// — is what the reader sees. An invitation-carried version would only let a sender claim a
	// format it is not using.
	// **`Intent` comes from the invitation and is safe to because `MatchesRecord` compares it
	// against the record's (P07.S07b).** Without that comparison this would be an unsigned hint;
	// with it, the invitation's copy is the record's copy or the hop was refused.
	return l3RosterFrom(c.inv.Roster, c.inv.RosterHash, c.inv.Intent)
}

// l3RosterFrom is the ONE conversion from a roster of parties to the shape L3 takes (ADR-009).
//
// **Two callers with two sources, and that is exactly why it is one function.** `l3Roster` above
// supplies the INVITATION's copy — the record the party verified at arm time, which is that gate's
// stated requirement — and `handleCeremonyNext` (P06.S03) supplies the local mirror's `record.json`,
// which is the same verified record written to disk at accept or convene time. Neither reads the
// record carried by the DOCUMENT, for the reason `l3Roster` records: a gate reading the document's
// own record answers its own question.
//
// It was inline in `l3Roster` until P06.S03 needed a second caller. Copying those seven lines would
// have produced two derivations of "what L3 is handed" that agree on the day they are written,
// which is the shape ADR-009 exists to refuse and the shape `NominalBlockRect` is this repo's
// standing example of.
func l3RosterFrom(parties []ceremony.Party, commitment, intent string) p2p.Roster {
	// **The version travels with the commitment.** It is this build's record format version, not
	// a field of the invitation, and that is the right value: the commitment is what THIS build
	// computes and verifies the record under. Two parties on different formats digest the same
	// roster to different hashes, their tokens differ, and D32's skew sentence — not an accusation
	// — is what the reader sees. An invitation-carried version would only let a sender claim a
	// format it is not using.
	out := p2p.Roster{
		Commitment:        commitment,
		CommitmentVersion: ceremony.FormatVersion,
		Intent:            intent,
	}
	// **The WHOLE entry, and the fields that used to be dropped here are the point (P07.S07a).**
	// `Label` and `Capacity` were left on the floor, so every block said `Signer: Nib User` while
	// the label sat inside the signed commitment with no display reader anywhere. They are safe to
	// carry from the invitation for the reason `p2p.RosterEntry` records: `matchesRosterFields`
	// compares the whole `ceremony.Party` struct against the signed record, and `checkArrival`
	// runs it before consent.
	for _, p := range parties {
		out.Entries = append(out.Entries, p2p.RosterEntry{
			Fingerprint: p.Fingerprint, Signs: p.Signs, Label: p.Label, Capacity: p.Capacity,
		})
	}
	return out
}

// punchBudget returns this HOP's packet budget on this machine, and remembers it so `diagnose`
// can report the drops.
//
// Both punch loops of one hop call it and both get the same counter — that is the whole point,
// and it is why the budget is keyed on the Server rather than built at the call site. The key is
// `(ceremony, hop)` since P08.S05h: keyed by ceremony alone, hop 2 spent what hop 1 had left,
// which is the form D33 struck by amendment. A delivery leg gets its own by construction, because
// `deliveryCeremony` builds it a distinct `hop` from `deliveryHop`.
//
// Nil-safe: a punch outside any ceremony has no proceeding to share a budget within.
func (c *ceremonyID) punchBudget(s *Server) *punchBudget {
	if c == nil {
		return &punchBudget{}
	}
	b := s.punchBudgetFor(c.inv.ID, c.hop)
	c.mu.Lock()
	c.punch = b
	c.mu.Unlock()
	return b
}

// carries reports whether this machine moves the baton for this ceremony without contributing to
// it — a roster member with `signs:false`, OR a signing party who has already signed this document
// (P07.S05 C07; the second half added 2026-09-09, P01.S02a), OR the convener dialling a turn that
// comes before their own (`hopCarries`).
//
// **Whether you sign is a fact about the roster, not a choice**, which is why there is no separate
// carry route and no flag on the request. `/api/session/initiate` asks this and takes the carry
// path or the contribution path accordingly, so a non-signing convener cannot accidentally sign
// and a signer cannot accidentally skip their turn — both are unrepresentable rather than checked.
//
// # Why the roster alone was not enough, and how the harness pinned it as correct
//
// **A signing convener could not get past hop 1, and that is the default ceremony.** This function
// used to be `!p.Signs` and nothing else — a pure roster test, with no notion of how far the
// document had got. Under D22's hub the convener is at one end of EVERY hop, so with
// `convenerSigns` true they contributed at hop 1 and then re-entered `buildCoSigned` at hop 2,
// where `p2p.AdmitContribution` refused them `ErrNotYourTurn` at their own machine before a packet
// left. `web/index.html`'s `#cerISign` ships **checked**, so that is the ceremony the setup sheet
// produces unless the convener unticks it.
//
// **It was never reachable from the product**, which is why three weeks of green tiers said
// nothing: the client sends no invitation, so `cer` was nil and the route never got as far as
// asking (`/pending 436`). The only caller that could reach it was the harness — and
// `build/pairrepro.sh` asserted the hop-2 refusal as DESIGNED, in its own words, *"the carrier
// signing a second time is refused at its own machine. So hop 2 needs no watchers…"*, which is why
// its only multi-hop walk uses `"signs":false`. A harness configured past the defect it exists to
// find is ADR-010's lesson, and this is its third recorded instance.
//
// # The turn rule keeps its ONE door, and this is deliberately not a second one
//
// A signer whose turn it is NOT, who has not signed yet and who is **not the convener** still
// returns false — contribute — and is refused by `AdmitContribution` with `ErrNotYourTurn`, exactly
// as before. Deciding that here would be a second implementation of the turn rule, which is the
// ADR-009 shape, and `AdmitContribution`'s refusal is already the better one: it names both
// parties. What this adds is the two cases that rule cannot express, because "not your turn" is
// true of all three: *I already signed, so there is nothing for me to contribute*, and — for the
// convener alone — *I am the hub dialling somebody else's turn* (`hopCarries`, `/pending 517`).
//
// # The error is a refusal, never a default
//
// `pdf` is the document about to be signed, and a walk over it can fail. **Neither default is
// safe**: false contributes a second signature, true skips a hop that was owed one, and both are
// silent. So the error is returned and the caller refuses the hop — `/api/session/initiate` answers
// 409 with the walk's own sentence.
//
// **Which failures those actually are, stated because the obvious guess is wrong.**
// `ContributionProgress` errors on a document whose signature is present-and-unparseable
// (`sign.Invalid`) and on signatures that are not the roster's positional prefix. Bytes that are not
// a PDF at all do **not** error: they read as `unsigned` with zero signers, which is a legitimate
// state indistinguishable from an unsigned document, and that is the walk's own documented ceiling.
// A first draft of this function's test asserted the opposite and was right to fail. In the route
// those bytes cannot arrive regardless — `checkArrival` runs `ceremony.CheckRecord` above here, which
// refuses bytes it cannot read a record from.
func (c *ceremonyID) carries(meFP string, pdf []byte) (bool, error) {
	if c == nil {
		return false, nil
	}
	return carryDecision(c.inv.Roster, c.inv.ConvenerFingerprint, meFP, pdf, c.l3Roster())
}

// carryDecision is `carries` for a caller that holds a record rather than a ceremony identity —
// the hop quote — so the quote and the dial ask ONE function (ADR-009, `/pending 517`). The quote
// used to re-derive the answer with a predicate of its own, and where the two differed the
// product did not work: the quote said "no block" and the dial demanded one.
func carryDecision(roster []ceremony.Party, convenerFP, meFP string, pdf []byte, l3 p2p.Roster) (bool, error) {
	signs := false
	member := false
	for _, p := range roster {
		if strings.EqualFold(p.Fingerprint, meFP) {
			member, signs = true, p.Signs
			break
		}
	}
	if !member {
		return false, nil
	}
	if !signs {
		return true, nil
	}
	// A signing party: the answer depends on how far this document has got.
	pr, err := p2p.ContributionProgress(pdf, l3)
	if err != nil {
		return false, err
	}
	return hopCarries(pr.Order, pr.Done, meFP, convenerFP != "" && strings.EqualFold(convenerFP, meFP)), nil
}

// hopCarries is the rule for a SIGNING party, read off the one walk: `order[done]` is whose turn
// it is (`p2p.Progress`).
//
//   - before `done`: their signature is already on the document, so they carry;
//   - at `done`: it is their turn, so they contribute;
//   - after `done`: they carry only if they are the CONVENER. Under D22's hub the convener is at
//     one end of every hop, so a convener who placed themselves later in the order is dialling
//     somebody else's turn and signs nothing at it. Any other party who is early contributes —
//     which `AdmitContribution` refuses by name — because a party with no business moving this
//     document must be refused, not turned into a carrier.
//
// **Not `i != done`.** That was tried (v1.135.8) and reverted: it also made a non-convener who is
// early a carrier, so the out-of-turn initiate tier 4 `-n 4` drives stopped being refused at its
// own machine and failed later as an unreachable peer. `TestWhoContributesAtEveryHopOfAFourPartyOrder`
// walks all four convener positions.
//
// In the roster as a signer and absent from the signing order is not a state `Progress` can
// produce — `Order` IS the roster filtered on `Signs`. Contribute, and let the one door speak.
func hopCarries(order []p2p.RosterEntry, done int, meFP string, convener bool) bool {
	for i, e := range order {
		if strings.EqualFold(e.Fingerprint, meFP) {
			return i < done || (convener && i > done)
		}
	}
	return false
}

// ceremonyIDOf is the ceremony a session belongs to, or "" outside one.
//
// Nil-safe, because every caller that has a `*ceremonyID` also has the manual path where there is
// none — and a helper that made each of them write the nil check is a rule at N call sites.
func ceremonyIDOf(c *ceremonyID) string {
	if c == nil {
		return ""
	}
	return c.inv.ID
}

// mirrorHop writes a completed hop's output to this machine's ceremony mirror (C22).
//
// **One door for both sides of a hop (ADR-009).** The initiating side calls it before its HTTP
// response returns, which is C22's wording; the receiving side calls it when it installs its own
// copy, which C22's wording does not reach and which is the same fact about the same party — the
// document they just put their signature on. A rule written at one of two sides is the shape this
// repo keeps finding.
//
// **`WriteMirror` had exactly ONE caller before this — convene.** So the mirror recorded what a
// convener started and never what anybody signed: the durable record of a ceremony stopped at the
// moment it began.
//
// **It takes the DOCUMENT and not a ceremony**, which is what lets both sides call it: the record
// travels inside the bytes, so a caller that has the result has everything. A document with no
// record is an ordinary co-sign and returns silently — that is the majority of arrivals and it is
// not a failure to report.
//
// Best-effort and it SAYS SO when it fails. The signature exists on the document whether or not
// this write lands, so failing the hop over it would discard a real signature to protect a copy of
// it. A log line is the channel, on the shape `unconvene`'s own review established, and it names
// what was lost rather than that something was.
func (s *Server) mirrorHop(final []byte) {
	if len(final) == 0 {
		return
	}
	rec, err := ceremony.Extract(final)
	if errors.Is(err, ceremony.ErrNoRecord) {
		return // an ordinary co-sign: no ceremony, nothing to mirror
	}
	if err != nil {
		log.Printf("a completed hop carries a ceremony record that cannot be read, so nothing "+
			"was mirrored: %v — this machine keeps no durable copy of what it just signed", err)
		return
	}
	if _, err := ceremony.WriteMirror(defaultOutputDir(), rec, final); err != nil {
		log.Printf("ceremony %s: the completed hop could not be written to the mirror: %v — the "+
			"signature is on the document either way, but this machine has no copy of it under "+
			"~/nib/ceremonies", rec.ID, err)
		// **And now it reaches a surface (P08.S08).** The log line above went to a stderr a
		// double-clicked launch sends nowhere — `cmd/nib/main.go` makes that exact argument about
		// its own hand-off notice and it was applied there and nowhere else. This is the failure
		// where the user most needs to know: they have signed, and this machine kept no copy.
		// armInteractive: `mirrorHop` runs on a hop the user is signing, which is the arm a
		// person opened. The delivery round persists through its own path (P08.S05d).
		s.sess.noteFailure(armInteractive, "hop-not-mirrored",
			"You signed, but this machine could not keep its own copy of the document.",
			"The signature is on the document the other party received either way. What is "+
				"missing is this machine's copy under ~/nib/ceremonies, which is what lets Nib "+
				"continue the ceremony after a restart. Reason: "+err.Error())
		return
	}
	// **And a hop that FINISHED the document ends the proceeding, attested (/pending 497).** Under
	// D22's hub this door is the convener's, and nothing else ever wrote `completed`: see
	// `attestIfCompleteAfterHop`. After the mirror write, so the end state never names a document
	// this machine failed to keep.
	s.attestIfCompleteAfterHop(rec, final)
	// **No delivery arm here, and the first cut of P08.S05g put one here wrongly.** `mirrorHop` is
	// the INITIATOR's mirror writer, and under D22's hub the initiator of every hop is the
	// convener — which delivers rather than waits. The receiving party's mirror is written by
	// `persistContribution`, and its arm is established at `serveOneSession`'s success return.
	// The tier-4 run found this: every party reported no armed address after signing.
}

// errNoCeremony reports an arm with no invitation — not an error, the ordinary case.
var errNoCeremony = errors.New("this session has no ceremony identity")

// ceremonyFor builds the identity from an invitation and the two parties.
//
// The hop is DERIVED, never supplied: it is the roster's own order (D22 makes connectivity a
// sequence of pairs, and Party's doc says the roster order is the signing order), read off an
// artifact both ends already hold. A hop passed in a request would be a number the two sides
// have to agree on, and there is nothing to make them.
func ceremonyFor(text string, myCertPEM, myKeyPEM []byte, peerFP []byte) (*ceremonyID, error) {
	if text == "" {
		return nil, errNoCeremony
	}
	inv, err := ceremony.ParseInvitation(text)
	if err != nil {
		return nil, fmt.Errorf("that invitation could not be read: %w", err)
	}
	myFP, err := sign.Fingerprint(myCertPEM)
	if err != nil {
		return nil, err
	}
	me := hex.EncodeToString(myFP)
	peer := hex.EncodeToString(peerFP)

	// **"Your key is not the one this ceremony was created for" is a different fact from "you two
	// are not adjacent", and D28 asks for it by name (P08.S04, C07).**
	//
	// A party who re-enrolled their vault since accepting the invitation has a NEW fingerprint, and
	// the roster still names the old one. `Hop` refuses that — correctly — but it refuses it in the
	// same sentence it uses for a pair who simply do not share a hop, and it names a hex fragment.
	// The user's actual situation is that their signing identity changed, which is the one thing
	// they can recognise and the one thing that tells them a new ceremony is needed.
	//
	// **The convener cannot detect this and it is not their check.** From their side a re-enrolled
	// party and a stranger present the same thing: a certificate they have not pinned, refused at
	// the handshake. That refusal is what L1 is for and it stays. This is the half the party
	// themselves can answer, and they can answer it offline, before anything is dialled.
	//
	// No fingerprint in the sentence: P06's first exit criterion keeps hex off the primary flow,
	// and the tree's own idiom names the word and never the value ("that peer isn't pinned — pin
	// their fingerprint first").
	if _, mine := rosterEntry(inv.Roster, me); !mine {
		return nil, errors.New("this ceremony's roster does not name your current signing key — " +
			"it was created for a different one. If you re-enrolled since accepting the " +
			"invitation, that key cannot take its place: a signature from a key the roster does " +
			"not name is the substitution pinning exists to refuse. The convener has to convene a " +
			"new ceremony")
	}
	hop, err := inv.Hop(me, peer)
	if err != nil {
		// The three ways this fails are all worth distinguishing for a user, and `Hop`'s
		// own error already does: not in the roster at all, the same party twice, or two
		// parties who are not adjacent and therefore share no hop.
		return nil, fmt.Errorf("this invitation does not put you and that peer on one hop: %w", err)
	}
	gate, err := ceremony.NewCandidateGate(inv, hop, me, peer)
	if err != nil {
		return nil, err
	}
	return &ceremonyID{inv: inv, hop: hop, gate: gate, me: me, peer: peer, certPEM: myCertPEM, keyPEM: myKeyPEM}, nil
}

// sharedRendezvous is one endpoint and its DHT server, owned by a round and lent to its legs
// (/pending 376).
//
// **The type exists so the lifetime is expressible.** `borrowEndpoint` states the rule — borrow
// only from a scope that closes after you do — and a bare pair of pointers gives a caller nowhere
// to put the `defer` that makes it true. This does: `openSharedRendezvous` returns it with its
// closer, and the round holds both.
type sharedRendezvous struct {
	end *p2p.SharedEndpoint
	rz  *rendezvous.Server
	// door is the round's own entrance to `rz` (/pending 690): the legs each borrow `rz` into a
	// ceremony of their own, but the round's end-state publish has no ceremony, and a publish with
	// no door is one that never reads the rendezvous switch. Nil means nothing may be published.
	door *ceremonyID
}

// openRoundRendezvous opens the round's shared endpoint with its door already stamped with this
// server's rendezvous switch. It is the only production opener of a `sharedRendezvous`, so a round
// cannot hold one whose publish skips the switch.
func (s *Server) openRoundRendezvous(bind string) (*sharedRendezvous, func(), error) {
	sh, closeSh, err := openSharedRendezvous(bind, s.configDir)
	if err != nil {
		return nil, nil, err
	}
	sh.door = s.gateRendezvous(&ceremonyID{rz: sh.rz})
	return sh, closeSh, nil
}

// openSharedRendezvous opens the one endpoint a round lends to every leg.
//
// It returns the round's teardown, in `ceremonyID.close()`'s order — rendezvous first, then the
// socket — because that ordering is the whole of it: three of the six plausible orderings panic the
// process, on a goroutine nothing here can recover.
func openSharedRendezvous(bind, configDir string) (*sharedRendezvous, func(), error) {
	end, err := p2p.NewSharedEndpoint(bind)
	if err != nil {
		return nil, nil, err
	}
	rz, err := openRendezvous(end.DHT(), nodeCacheDir(configDir))
	if err != nil {
		end.Close()
		return nil, nil, err
	}
	return &sharedRendezvous{end: end, rz: rz}, func() {
		rz.Close()
		end.Close()
	}, nil
}
