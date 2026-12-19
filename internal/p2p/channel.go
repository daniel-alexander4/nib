package p2p

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"time"
)

// Stream is the byte-level surface the session core needs: a reliable, ordered,
// length-prefix-framed conversation with a deadline on it.
//
// Deliberately three methods and not `net.Conn`. The core never dials, never asks who
// it is talking to at the socket level, and never closes — its callers own all three —
// so naming net.Conn would advertise a surface the core does not use and a QUIC stream
// does not have in the same shape.
type Stream interface {
	io.Reader
	io.Writer
	// SetDeadline bounds both directions. The core sets it three times per session (corrected 2026-08-29: `Initiate` arms three deadlines and `Receive` up to three): once
	// before anything crosses the wire, and again after consent, so a user's
	// deliberation cannot spend the budget the signed document's write needs.
	SetDeadline(t time.Time) error
}

// Exporter derives keying material from the channel itself — RFC 5705's TLS exporter,
// which is `tls.ConnectionState.ExportKeyingMaterial` for both transports Nib uses.
//
// It is a function and not a `tls.ConnectionState` because the core needs 32 bytes
// bound to this channel and nothing else in that struct; passing the state would let a
// later change reach for the cipher suite or the peer chain and quietly re-couple the
// core to TLS. What it must NOT become is optional — see Channel.check.
type Exporter func(label string, context []byte, length int) ([]byte, error)

// Channel is the whole transport surface of a session, and it is the line D14 draws:
// below it is TCP-with-TLS or QUIC, above it is neither.
//
// Its three fields are the three things the core cannot derive for itself, and each is
// a thing a transport has ALREADY established. The core does not handshake, does not
// verify a certificate, and does not decide who the peer is; it is handed the answers
// and refuses to run without them.
type Channel struct {
	// Stream carries the length-prefixed frames.
	Stream Stream

	// PeerFP is the peer's identity SPKI fingerprint, **already verified by the
	// transport**. For both transports that means the pinned-peer callback in
	// SessionTLS ran and matched; the core takes it as settled, which is precisely
	// why it must not be empty.
	PeerFP []byte

	// Export binds the spoken verification to this channel (D4). Without it the
	// verification string would be four words two parties agreed on over *some*
	// channel, which is what a relay in the middle would also be able to arrange.
	Export Exporter

	// Proto is the negotiated ALPN, or "" when the peer offered none (P07.S03a).
	//
	// **Deliberately NOT part of check(), and that is the whole point of it.** Every other field
	// here is a security property established elsewhere, so a zero value is dangerous and check()
	// fails closed on each. This one is a COMPATIBILITY signal: empty is a legal, meaningful
	// value meaning "this peer predates the versioned session protocol". Requiring it would turn
	// the signal into a break and refuse every older peer outright — which is the opposite of
	// what a negotiation is for.
	Proto string

	// Group is the key-exchange group the handshake negotiated (/pending 986). Nib pins no
	// group (`CurvePreferences` is refused by `TestNoCodePinsTheKeyExchange`), so Go's
	// default applies and both transports agree on the hybrid X25519MLKEM768;
	// `TestBothTransportsNegotiateTheHybridKeyExchange` reads this field on both ends. Not
	// part of check(): it is a fact about the channel, not a property the core relies on.
	Group tls.CurveID
}

// protoRank orders a negotiated ALPN against the ones this build offers: higher is newer, and
// **0 means "not one of ours"** — an empty string, or something a future peer offers that this
// build has never heard of. It reads `sessionALPN` rather than a second list, so a version added
// there is ranked without touching this function (ADR-009).
func protoRank(proto string) int {
	for i, a := range sessionALPN {
		if a == proto {
			// **sessionALPN is most-preferred first, so the first entry is the newest — and that
			// is an invariant of the LIST, not of this function.** A version APPENDED rather than
			// prepended ranks below `alpn2` and is denied the capability it introduced, which is
			// the defect this ranking exists to fix, returning by the back door. The neighbouring
			// refusal-code block says "append only, never renumber" and that instinct is exactly
			// wrong here, so `TestTheOfferListIsOrderedNewestFirst` pins the ordering rather than
			// leaving it to this comment.
			return len(sessionALPN) - i
		}
	}
	return 0
}

// SpeaksNamedRefusals reports whether the peer negotiated a session protocol that can read a
// named refusal frame. False for every peer that predates it, which is why nothing may be
// WITHHELD on this basis — only added.
//
// **A FLOOR, not an equality, and the equality was a latent defect (P08.S05a, /pending 338).**
// This read `c.Proto == alpn2`. A third version added to `sessionALPN` would negotiate fine and
// then report FALSE here — denying named refusals to the NEWEST peers, in the one direction
// nothing checks. The guard that should have caught it would have blessed it instead: the
// non-speaker table enumerates `{alpn, "", "h2"}` and asserts each does not speak, so a newer
// protocol falling into that class reads as correct.
//
// The asymmetry is what made it worth fixing before the bump rather than with it — the ALPN
// list's ORDER is pinned (`TestTheOfferListIsOrderedNewestFirst`: oldest last, each entry ranking
// above the next), so a version cannot be added out of place, while the capability predicate
// could rot in place beside it. The list's LENGTH is not pinned and has grown since.
// **And it fails CLOSED on an unknown protocol, which the first cut of this did not.** The floor
// is looked up in the same list, so if `alpn2` ever leaves `sessionALPN` — retired, renamed, or an
// emptied list — `protoRank(alpn2)` is 0 and `rank >= 0` is true for EVERY peer, including one
// negotiating nothing. That would send two-byte named refusals to a `nib/1` peer, which decodes
// them as a document mismatch and prints a tampering verdict produced by a version skew: the exact
// D32 violation the `named` gate exists to prevent. The equality this replaced degraded the other
// way — to "nobody speaks" — so the floor had to be given the same direction explicitly.
func (c Channel) SpeaksNamedRefusals() bool {
	// The THRESHOLD is checked first, and guarding only the peer was not enough — the test that
	// drove this out removed `alpn2` from the list and a peer negotiating `alpn` still passed,
	// because it ranks 1 against a threshold of 0. A capability whose own version is not offered
	// is a capability nobody has.
	floor := protoRank(alpn2)
	if floor == 0 {
		return false
	}
	r := protoRank(c.Proto)
	if r == 0 {
		return false // not one of ours: an older peer, or a future one this build cannot rank
	}
	return r >= floor
}

// errChannelIncomplete reports a Channel missing a field the core cannot proceed without.
var errChannelIncomplete = errors.New("incomplete channel")

// check refuses a Channel that is not fully established.
//
// Every field here is a security property that has already been established elsewhere,
// which is exactly what makes a zero value dangerous: a Channel{Stream: s} compiles,
// carries no peer identity and no channel binding, and would run a whole session
// against an unauthenticated stranger with a verification string bound to nothing. The
// four entry points are the security boundary, so they fail closed — the same argument
// runVerification already makes for a nil Verifier.
func (c Channel) check() error {
	switch {
	case c.Stream == nil:
		return errors.New("incomplete channel: no stream")
	case len(c.PeerFP) == 0:
		return errors.New("incomplete channel: no verified peer fingerprint")
	case c.Export == nil:
		return errors.New("incomplete channel: no keying-material exporter")
	}
	return nil
}

// Conn is a live transport connection carrying one Channel, plus the means to close
// the connection underneath it.
//
// Close is on this and not on Stream because the two are different things and
// conflating them would be a resource leak with a plausible-looking cause: closing a
// QUIC *stream* ends one direction of one conversation and leaves the connection, its
// transport and its UDP socket open. What a caller means by "I am done with this peer"
// is always the connection.
type Conn struct {
	Channel
	closer func() error
}

// Close tears down the connection and everything the transport opened for it.
func (c *Conn) Close() error {
	if c == nil || c.closer == nil {
		return nil
	}
	return c.closer()
}

// Listener is one armed, pinned-peer-only entry point, in whichever transport opened
// it. Accept hands back a connection whose peer is ALREADY VERIFIED — see Channel.
//
// It is not net.Listener, and the difference is the point: a QUIC listener is not one,
// and a net.Listener's Accept returns a net.Conn that the caller must then handshake
// and inspect. Every transport does that differently — where the handshake timeout
// lives, what a wrong peer looks like, whether a stream has to be accepted as well —
// and pushing it up into the server produced exactly one accept path that only TCP
// could ever satisfy.
type Listener interface {
	// Accept blocks until a peer connects and its identity is verified. An error
	// means this attempt failed, not that the listener is finished: the caller
	// loops, so a stray dial or a wrong peer does not consume a one-shot session.
	// A closed listener reports net.ErrClosed, which is how the loop ends.
	Accept() (*Conn, error)
	// Addr is the address actually bound, so a caller that asked for port 0 can
	// tell the peer where to dial.
	Addr() net.Addr
	// Transport names the socket this listener opened — TransportTCP or
	// TransportQUIC.
	//
	// **It is asked, not told.** `Addr()` alone is ambiguous by construction: under
	// QUIC the bound port is a UDP port and under TCP it is a TCP port, and the
	// number looks identical. Every caller that has to describe this listener to
	// somebody else — the link-local announcement is the first, the ladder's later
	// tiers will be the next — needs both halves, and carrying the transport
	// alongside the listener as a separate string is how the two come to disagree.
	Transport() string
	// Refusals is what this listener's pinned-peer check has turned away (ADR-156). Accept never
	// surfaces a refused peer — a stranger must not be able to spend or end an arm — so this is
	// the only place a refusal can be read, and it is a count.
	Refusals() *Refusals
	Close() error
}

// The transports, named here because this package owns them.
//
// `internal/server` used to define its own copies and compare against the request
// field; they are aliases of these now, so the string that selects a dialer and the
// string a listener reports cannot drift apart. `internal/discovery` deliberately does
// NOT use them — it is forbidden to import this package (L1's structural guard), so it
// owns a one-byte wire encoding and the server maps between the two.
const (
	TransportTCP  = "tcp"
	TransportQUIC = "quic"
)

// SpeaksRoleFrame reports whether the peer negotiated a session protocol that declares its role
// before the exchange (/pending 385, ADR-028).
//
// **A FLOOR looked up in the same list, exactly as SpeaksNamedRefusals is, and for the reason
// that one records rather than for symmetry.** That predicate was written as `c.Proto == alpn2`
// and it was a latent defect: a third version negotiates fine and then reports FALSE, denying the
// capability to the NEWEST peers in the one direction nothing checks. `alpn3` IS that third
// version, so the defect its floor was written against is no longer hypothetical — this is the
// bump that would have fired it.
//
// It fails CLOSED on an unknown protocol, and on `alpn3` ever leaving the offer list. The role
// frame is a wire frame in BOTH directions here, not merely an addition like a named refusal:
// sending one to a peer that will not read it desynchronises the exchange rather than being
// ignored. So an unrankable peer must read as "does not speak it", never as "might".
func (c Channel) SpeaksRoleFrame() bool {
	floor := protoRank(alpn3)
	if floor == 0 {
		return false // this build no longer offers it: nobody speaks it
	}
	r := protoRank(c.Proto)
	if r == 0 {
		return false // not one of ours: an older peer, or a future one this build cannot rank
	}
	return r >= floor
}

// SpeaksVerdict reports whether the peer negotiated a session protocol on which each side tells the
// other whether its user confirmed the four words (/pending 802, ADR-076).
//
// **A FLOOR in the same list, failing CLOSED, for `SpeaksRoleFrame`'s reason.** The verdict is a
// frame in both directions, so sending one to a peer that will not read it desynchronises the
// exchange — the dialer's verdict would be read as the document. An unrankable peer, or `alpn4`
// leaving the offer list, must read as "does not speak it".
func (c Channel) SpeaksVerdict() bool {
	floor := protoRank(alpn4)
	if floor == 0 {
		return false // this build no longer offers it: nobody speaks it
	}
	r := protoRank(c.Proto)
	if r == 0 {
		return false // not one of ours: an older peer, or a future one this build cannot rank
	}
	return r >= floor
}
