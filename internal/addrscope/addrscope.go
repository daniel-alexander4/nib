package addrscope

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// Routable reports whether an address may be treated as a real, dialable public host.
//
// **It unmaps first, and that is not cosmetic.** `netip.Prefix.Contains` is false across
// address families, so a v4-mapped v6 address such as `::ffff:240.0.0.1` clears every v4
// prefix below and every `Is4()`-guarded test. Measured. The probe that first used this
// rule happened to unmap at its call site, which made the predicate safe THERE and nowhere
// else — so the unmapping belongs inside, where it protects every caller.
func Routable(a netip.Addr) bool {
	a = a.Unmap()
	// **And it strips the zone, for exactly the same reason one line up.**
	//
	// `netip.Prefix.Contains` returns false for ANY address carrying a zone — so a zone
	// cleared every prefix in `reserved` below while leaving the byte tests above intact.
	// Measured: `[::c0a8:101]` is refused by `::/96` and `[::c0a8:101%eth0]` was ACCEPTED,
	// and that address is 192.168.1.1. So were `[::7f00:1%eth0]` (127.0.0.1),
	// `[2002:c0a8:101::1%9]` (6to4, which encodes an arbitrary IPv4), `[64:ff9b::7f00:1%eth0]`
	// (NAT64, which on an IPv6-only carrier translates to any IPv4 address at the
	// translator) and `[2001:db8::1%eth0]`. The bypassed list is precisely the one that
	// exists because Go's own predicates do not cover those classes — `IsLoopback` and
	// `IsLinkLocalUnicast` are byte tests and survive a zone, which is why the hole was
	// only ever in the table.
	//
	// Stripping rather than refusing: a zone is meaningful only on a link-local address,
	// and a link-local address is refused below whatever its zone says. So the zone can
	// never change the answer this function should give, and the only thing it was doing
	// was changing the answer it did give.
	//
	// Latent until P05.S04: `Target`'s only callers are the candidate record's two doors,
	// reachable today only through a one-party self-test. The slice that feeds a
	// counterparty's record to the dialer is the slice that makes it an in-roster peer's
	// port scan of the victim's own network.
	a = a.WithZone("")
	if !a.IsValid() || a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() ||
		a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() ||
		a.IsPrivate() || !a.IsGlobalUnicast() {
		return false
	}
	if SharedSpace(a) {
		return false // 100.64/10 is inside the carrier's NAT; nobody outside can dial it
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// MinPort is the lowest port Nib will aim traffic at, with two named exceptions.
//
// Real peers live on ephemeral ports or a user-chosen high one; nothing legitimate asks us
// to hammer a system port. Refusing below 1024 removes DNS (53), NTP (123), SNMP (161),
// chargen (19), echo (7) and the rest of the classic UDP reflection set from an attacker's
// target space.
//
// # Why 80 and 443 are exceptions, and why that is not a hole
//
// The reflection argument is entirely about UDP: there is no amplification without a
// connectionless protocol. But D8 races QUIC and **TCP** concurrently, and D14 exists
// precisely for the networks where "outbound TCP is permitted while UDP is blocked or
// throttled wholesale" — corporate, campus and guest networks. On exactly those, a peer's
// only reachable inbound port is plausibly 443. A blanket floor is correctly sized for the
// punch and over-blocks the TCP half of every other dialable tier.
//
// 80 and 443 are not UDP reflectors in any deployed service, so admitting them costs
// nothing the floor was protecting.
//
// # The residual, stated rather than left implicit
//
// `Seed` below refuses the same two ports, and its argument — that they are the ports
// likeliest to belong to an unrelated third party's web server, so aiming UDP at them is
// unsolicited traffic at somebody's HTTPS endpoint — is true of a QUIC candidate here too.
// The exception is kept anyway, and the difference is volume and attribution, not harm:
//
//   - A candidate is inside a record signed by an identity in the roster, so an address
//     offered here is attributable to a party the convener invited.
//   - It is dialled once, by at most the roster, during one ceremony: a handful of QUIC
//     Initials. A seed goes into a routing table, is re-pinged, and is handed to traversals.
//   - HTTP/3 makes UDP/443 a real deployment, so a peer on exactly D14's network genuinely
//     may be reachable there. No deployed DHT node listens on 443.
//
// So the exception is bounded and named. Do not read the sentence above it as a claim that
// UDP at 443 is harmless — it is a claim that it does not *amplify*, which is less.
const MinPort = 1024

var portExceptions = map[uint16]bool{80: true, 443: true}

// dialable is Routable plus the rule that an address SOMEBODY ELSE supplied, which this
// host is going to aim traffic at, may not carry a zone.
//
// # Why refusing here and stripping in Routable are not in tension
//
// `Routable` strips the zone because it is a *comparison*: `netip.Prefix.Contains` is false
// for any zoned address, so without the strip a zone clears the whole `reserved` table.
// That makes the verdict correct. It does not make the ADDRESS safe to keep, and the
// address is what survives: `parseCandidate` stores what `netip.ParseAddrPort` returned,
// the canonical re-encode check re-emits the zone rather than filtering it, and
// `ceremonynet.go` hands `Endpoint.Addr.String()` to the racer, which dials it verbatim.
// So a peer-chosen `%zone` on a GLOBAL v6 address passed every door and reached the kernel.
//
// # What was measured, and what it does NOT say
//
// On Linux/Go, `[2606:4700:4700::1111%lo]:443`, `%docker0`, `%99` and `%nosuchif` all
// DIALLED, each from the ordinary global source address, in the same ~20ms as the bare
// form — the zone reaches the syscall (`Dialer.Control` sees `[2606:4700:4700::1111%lo]:443`)
// and the kernel ignores `sin6_scope_id` for a global-scope destination. So the specific
// fear — an in-roster counterparty steering our source interface — is NOT demonstrated
// here, and no claim is made about Windows or macOS, which were not measured.
//
// The refusal does not rest on that fear. It rests on this: a zone is meaningful only on a
// link-local address, and a link-local address is refused whatever its zone says. So a zone
// on an address that reaches this predicate is bytes an attacker chose that this program
// can never act on — and which it hands to the kernel anyway. It also multiplies spellings:
// `[2001:db8::1]` and `[2001:db8::1%eth0]` are two race candidates for one endpoint, so a
// free axis for burning `maxRaceCandidates`.
//
// Nothing legitimate loses a candidate. Our own published endpoints come from a DHT
// reflection (`rendezvous.SelfAddress`), which is a remote observation and carries no zone;
// LAN discovery's zoned link-locals are real and stay real, because they never enter a
// `CandidateRecord` — `resolve` puts them straight into the racer, and they are link-local,
// which this predicate refuses on its own terms.
func dialable(a netip.Addr) bool {
	if a.Zone() != "" {
		return false
	}
	return Routable(a)
}

// Target is dialable plus the port rule, for an address somebody else supplied.
func Target(ap netip.AddrPort) bool {
	if !dialable(ap.Addr()) {
		return false
	}
	return ap.Port() >= MinPort || portExceptions[ap.Port()]
}

// Seed is dialable plus the port floor, for a DHT bootstrap address.
//
// **Deliberately not Target**, and the difference is the transport. Target's 80 and 443
// exceptions exist for D14's TCP fallback — the networks where outbound TCP is permitted
// and UDP is not, and a peer's only reachable inbound port is plausibly 443. A DHT seed is
// spoken to over **UDP only**: it is fed to a KRPC traversal and pinged on the shared
// socket. So the exceptions buy a seed nothing, and cost it the thing the floor was for —
// 80 and 443 are the two ports likeliest to belong to an unrelated third party's web
// server, and an attacker-supplied seed list of them turns every recipient's bootstrap into
// unsolicited UDP at somebody's HTTPS endpoint.
//
// One table, three predicates, each stating which question it answers.
func Seed(ap netip.AddrPort) bool {
	return ap.Port() >= MinPort && dialable(ap.Addr())
}

// SharedSpace reports CGNAT space (100.64/10), which is a distinct fact from unroutable —
// the probe reports it to the user as a diagnosis, so it stays separately answerable.
func SharedSpace(a netip.Addr) bool {
	a = a.Unmap()
	return a.Is4() && sharedSpace.Contains(a)
}

// reserved are addresses that are not a usable public endpoint for this host, and
// the list is explicit because Go's own predicates do not cover them.
//
// `netip.Addr.IsGlobalUnicast` excludes only the unspecified address, loopback,
// multicast and link-local (plus 0.0.0.0 and 255.255.255.255 by name). Everything below
// passes it — measured, one by one — so relying on that predicate alone let through
// 0.0.0.0/8, the whole of 240/4, and the 6to4 relay anycast prefix, which is the one on
// this list that reaches a real machine somebody else owns.
//
// The bar for inclusion is "a responder claiming we live here is broken or aiming us",
// not "unusual". Each entry names why, so a future reader can argue with it.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network", RFC 1122
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments, RFC 6890 — DS-Lite, anycast services; never a peer (/pending 691 R7-7)
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation, RFC 5737
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking, RFC 2544
	netip.MustParsePrefix("192.88.99.0/24"),  // 6to4 relay ANYCAST, RFC 7526 — never a host
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, RFC 1112

	// ::/96 — IPv4-COMPATIBLE IPv6, RFC 4291's deprecated form.
	//
	// Unmap() handles ::ffff:0:0/96 and NOT this, which is one prefix over and undefended.
	// Measured: `::c0a8:101` is 192.168.1.1 and cleared every v4 prefix below; so did
	// `::7f00:1` (127.0.0.1), `::a00:1`, `::e000:1` and `::6440:1`. The doc above claims
	// the family-crossing class is closed, and it was only half closed — found by a review
	// of the very commit that closed the other half.
	netip.MustParsePrefix("::/96"),

	netip.MustParsePrefix("2001:20::/28"),  // ORCHIDv2, RFC 7343 — not a routable host
	netip.MustParsePrefix("2001:db8::/32"), // documentation, RFC 3849
	netip.MustParsePrefix("3fff::/20"),     // documentation, RFC 9637 — the newer half
	// Teredo and 6to4 are refused for BOTH objects, and the two objects want different
	// answers — so the choice is stated rather than inherited. As a self-address, "a
	// responder claiming we live here is broken or aiming us". As a PEER candidate the
	// reasoning inverts: a host genuinely behind Teredo or 6to4 has a real, globally
	// reachable address there, and refusing it removes a working tier-2 path. Both are
	// deprecated and declining, so the cost is small and the uniform rule is worth more
	// than the recovered tier.
	netip.MustParsePrefix("2001::/32"),      // Teredo, RFC 4380
	netip.MustParsePrefix("2002::/16"),      // 6to4, RFC 7526 (deprecated)
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64, RFC 6052 — a destination, not a source
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local-use, RFC 8215
	netip.MustParsePrefix("100::/64"),       // discard-only, RFC 6666
	netip.MustParsePrefix("5f00::/16"),      // SRv6 SIDs, RFC 9602
	// Site-local, deprecated by RFC 3879 and never routed between sites. `IsPrivate` covers
	// fc00::/7 only and `IsGlobalUnicast` passes this one — measured: `fec0::1` was Routable
	// (/pending 691 R7-7). It is a private network's address, which is the class a peer's
	// candidate must not aim the dialer at.
	netip.MustParsePrefix("fec0::/10"),
}

var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// RefuseNonPublicDialAddress is the `net.Dialer.Control` predicate, in the one place the
// address table lives.
//
// # Why it is here and not written out at each dialer
//
// It was written out at each dialer — twice, byte-identically, in `internal/server` and
// `internal/cli` — and P04's phase review measured what the copies had drifted into. Both
// tested `IsLoopback || IsPrivate || IsLinkLocalUnicast || IsLinkLocalMulticast ||
// IsUnspecified`, which is Go's stdlib vocabulary and not this repo's table. Nine classes
// `Routable` refuses passed both copies:
//
//	::7f00:1  ::a00:1  ::c0a8:101  ::6440:1   IPv4-compatible IPv6 (::7f00:1 IS 127.0.0.1)
//	100.64.0.1                                shared address space — the carrier's NAT
//	255.255.255.255  0.1.2.3  240.0.0.1       broadcast, 0/8, 240/4
//	198.18.0.1  2001:20::1                    benchmarking, ORCHIDv2
//
// **The reachable one is 100.64/10**, and it is not exotic: on mobile broadband and any
// carrier-NAT'd consumer line those addresses reach the carrier's own equipment and the
// subscriber's CPE, and `IsPrivate` does not cover them because they are not RFC 1918.
// Measured on this machine, the IPv4-compatible v6 forms did NOT route to loopback — the
// kernel declined the dial — so that class is a gap in the predicate rather than a
// demonstrated bypass, and is recorded as the weaker claim it is.
//
// These hooks guard URLs taken from **untrusted file content** (the calendar URL inside an
// `.ots` proof), where there is no user choosing the host. The user-typed-URL paths
// deliberately allow LAN targets and do not use this.
func RefuseNonPublicDialAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	// The dial address is always a resolved literal — this hook runs after resolution,
	// which is what makes it a DNS-rebinding defence and not merely a URL check.
	a, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("could not parse dial address %q", address)
	}
	if !Routable(a) {
		return fmt.Errorf("refusing to connect to non-public address %s", a)
	}
	return nil
}

// RefuseNonLoopbackDialAddress is the `net.Dialer.Control` predicate for a dialer that must reach this computer and
// nothing else — the assistant's model server (/pending 905, ADR-258). It is RefuseNonPublicDialAddress's opposite and
// lives beside it so that the two dial rules are in one place. Like that hook it runs after resolution, so a
// `localhost` a hosts file points elsewhere is refused at the socket; the name itself never reaches it.
func RefuseNonLoopbackDialAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("could not parse dial address %q", address)
	}
	if !a.Unmap().IsLoopback() {
		return fmt.Errorf("refusing to connect to %s, which is not on this computer", a)
	}
	return nil
}

// Loopback reports whether host names the local machine's loopback interface. host may
// carry a port, may be an IP in either family, may be a bracketed v6 literal, and may be
// the name "localhost".
//
// **It exists because there were five of these and three different rules.** They disagreed
// in ways that were arbitrary rather than deliberate:
//
//   - the server's peer check accepted any loopback IP, so 127.0.0.2 passed;
//   - its Host check accepted a hard-coded set of three strings, so 127.0.0.2 did not —
//     and `loopbackOnly` requires BOTH, so a request that was loopback by one rule was
//     refused by the other;
//   - `loopbackBind` used the same three strings and was therefore stricter than the
//     assertion on the resolved listener it exists to anticipate (`tcp.IP.IsLoopback()`),
//     which has always accepted the whole 127/8 block;
//   - the instance probe accepted a loopback IP or the literal "localhost";
//   - the Origin fallback used the three strings again.
//
// One rule, and it is the widest of the three because the widest is the correct one: the
// whole 127/8 block and ::1 are loopback by definition and cannot leave the machine, and
// "localhost" has to be accepted because it is what a browser puts in a Host header when
// the user typed it. Nothing was relying on 127.0.0.2 being refused; it was relying on
// nobody using it.
//
// **"localhost" is a name and names can lie.** A hostile /etc/hosts can point it anywhere,
// so this is not a substitute for asserting the resolved address of a socket you actually
// bound or connected. It answers "does this string name loopback", which is the question
// a Host header, an Origin, and a requested bind address each pose.
func Loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
