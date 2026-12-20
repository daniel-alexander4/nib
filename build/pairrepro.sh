#!/usr/bin/env bash
# Tier 4 of Nib's test harness: run N real nib binaries against each other and
# complete a ceremony between them — once per transport, TCP and QUIC (D14).
#
# Usage: ./build/pairrepro.sh [-n N] [--lan] [--v6] [--keep]
#
# ── Why a fourth tier ────────────────────────────────────────────────────────
# Tiers 1-3 all run ONE Nib. A ceremony is two people on two machines, and every
# assertion about one has to be made from the other's side: that the peer's
# fingerprint is a DIFFERENT identity, that the spoken words match on both
# screens, that the document coming back carries the other party's signature.
# A single-instance harness cannot express any of that — it can only ask the one
# process what it thinks, which is asking the thing under test.
#
# So this tier boots two Nibs with two homes, two vaults and two identities, and
# drives each one's HTTP API as its own user would. D26 added it as P02's first
# slice for exactly this reason: it is what lets any later phase prove a ceremony
# at all.
#
# ── What this tier reaches that tier 3 cannot ────────────────────────────────
#   * two identities, and therefore a real pinned-peer relationship;
#   * the p2p session over a real socket between two processes;
#   * the spoken verification check answered on BOTH sides, which is the only
#     way to see that the two derive the same words;
#   * a co-signed document carrying two signatures, verified from the receiving
#     side rather than reported by the sender.
#
# ── Where it still stops ─────────────────────────────────────────────────────
# **N instances are N parties on loopback: no NAT, and no second machine.** `-n N`
# (P07.S01) boots N homes, N vaults and N identities and asserts they are genuinely
# distinct. Since P07.S03b the N>=3 path also convenes a REAL ceremony through
# `/api/ceremony/convene`, hands instance 3 its invitation, and has it take part with
# no manual pin — so what this tier says about N is now about a ceremony and not only
# about the harness.
#
# The blind spots at N, stated rather than left to be discovered. **Two of the three
# that stood here until 2026-08-25 are gone, and the third was wrong about its own
# subject:**
#   * **The relay no longer stops at hop 2 — S05 landed and this bullet did not.** It read
#     as a live ceiling until 2026-09-09 and ended *"the probe asserts that refusal by name
#     and goes red the day S05 lands"*. S05 shipped `p2p.Carry` (`internal/p2p/session.go`),
#     the probe was updated with it, and the prediction therefore never fired: the relay is
#     a full N−1 baton loop and `relay tcp "" csigns` completes a three-party ceremony over
#     both transports. **A comment that names the day it should have gone red, and does not,
#     is worse than one that is merely old** — it reads as a still-standing limit backed by a
#     test. Kept below as history because the diagnosis in it was right and hard-won
#     (/pending 424).
#
#     The original text: **The relay stops at hop 2, and NOT for the reason this file used
#     to give.** It
#     said `coSignExchange` takes one prior signer only, "until P07.S03 removes it".
#     S03 conditioned that rule and the relay still stops — measured: hop 1 leaves
#     exactly the roster prefix, `/api/session/initiate` then applies the LOCAL
#     signature before it sends (`buildCoSigned`), so the carrier signs a SECOND time
#     and L3 refuses it by name at the carrier's own machine; and party 3, handed that
#     document unchanged, IS admitted. The ceiling is a missing ROUTE — nothing hands
#     the baton on without contributing — which is **P07.S05's carry verb**. The probe
#     asserts that refusal by name and goes red the day S05 lands.
#   * **Arm expiry is observable but not drivable.** A ceremony arm bounds itself by
#     `MaxCeremonyLife` and a manual one by `sessionAcceptTimeout` (5 min). Hop 1's
#     arms are still manual, so a slow run can fail for a reason that will not exist
#     once hop 1 is convened too.
#   * ~~The run manufactures permanent pins.~~ **Closed for the N>=3 path (P07.S03b):**
#     instance 3 is pinned by ACCEPTING its invitation, which is D21's whole point, and
#     the run asserts the accept established exactly one pin. Hop 1 still hand-pins and
#     is the remaining half.
#
# **`--v6` is N=2-only, and the refusal is enforced above rather than documented here
# alone. `--lan` accepts any N since P07.S05c** — this line said BOTH were N=2-only until
# 2026-09-09, contradicting its own file ninety-five lines later (`--lan accepts any N
# since P07.S05c`), the gate below (which refuses `--v6` alone), `CONTRIBUTING.md`'s row 4b
# (which advertises `--lan -n 4` and `-n 9`) and ADR-011 (which records `--lan -n 9` green).
# A harness whose stated ceiling is wrong is the one thing CONTRIBUTING.md sends readers to
# this file for (/pending 424). `--lan`'s zero-egress assertion holds only while arms
# carry no invitation — from P07.S02b every arm is a ceremony arm that publishes to
# the DHT after its browse window, and N−1 of them would. `--v6` generalises
# mechanically but has nothing N-shaped to observe until a hop exists.
#
# **A `fail` inside a command substitution exits the SUBSHELL, not this script.**
# Every `$( )` whose result matters is checked by its caller for that reason; the
# EXIT trap takes `$?` as an argument rather than reading a flag, because a flag set
# in a subshell never reaches the parent and the work dir would be deleted on
# exactly the runs whose logs are the diagnosis.
#
# **It cannot see two networks.** Both instances are on loopback, so everything
# NAT, routing, MTU and firewall does to a real connection is invisible here —
# and those are precisely what P03-P05's ladder exists to survive. A ceremony
# that completes here says nothing about a ceremony between two houses.
#
# What it delegates upward is the Dan-only two-machine run, which stays a
# standing VERIFY item. That distinction is the point: the single-host case is
# driven here and is no longer Dan-only; the two-machine case never was this
# harness's to make.
#
# **`--v6` is P05.S05's contribution to that line (criterion 1).** IPv6-to-IPv6
# with neither side forwarding a port is a Dan-only TWO-machine run by the phase's
# own carve-out, and this harness spawns both instances on one host, so it does NOT
# make that run — the two-machine case stays the standing VERIFY item exactly like
# the v4 one above. What is buildable is the harness, reduced to this one command:
# it runs the whole ceremony — arm, pinned handshake, spoken check both sides, two
# signatures — over `[::1]` instead of `127.0.0.1`, asserting the bind is genuinely
# v6 so a v4 fallback cannot pass for it. `NIB_PAIR_V6_ADDR=<this host's global v6,
# no port>` runs it over a global v6 address rather than loopback — still one host,
# a stronger analogue than `[::1]` and still not two machines.
#
# It also drives the HTTP API rather than the browser, so it sees nothing about
# rendering, layout or what a user can click — tier 3 owns that.
#
# **And loopback flatters QUIC specifically.** Path MTU is 65536 here, there is no
# loss, and no middlebox has an opinion about UDP. A QUIC ceremony passing here
# says the protocol and the pinning work; it says nothing about the networks that
# drop UDP outright, which is the case D14 keeps TCP for. That gap belongs to the
# same two-machine VERIFY item and is named here so a green run is not read as
# evidence for it.
#
# Requires go, curl and python3. Skips cleanly without any of them, separately,
# because a missing curl and a missing python3 are different fixes.
set -uo pipefail
cd "$(dirname "$0")/.."

# ── Flags, parsed once, in any order ─────────────────────────────────────────
#
# **This replaced three independent reads of `$1` and it was a live defect, not
# tidying.** `LAN`, `KEEP` and `V6` each tested `"${1:-}"` alone, so only the FIRST
# argument was ever seen: `--keep --v6` set `KEEP=1, V6=0` and ran the ordinary
# loopback ceremony while the operator believed they had driven tier 4c, and the
# closing banner reads the same either way. That is ADR-010's shape — a run
# configured past the very disagreement it exists to find — arriving through the
# harness's own argument parsing rather than through the protocol.
#
# The namespace re-exec below carries the whole flag set for the same reason: it
# used to hard-code `--lan`, so `--lan --keep` dropped `--keep` even with a
# correct parser in front of it.
LAN=0; KEEP=0; V6=0; N=2
while [ $# -gt 0 ]; do
  case "$1" in
    --lan)  LAN=1 ;;
    --keep) KEEP=1 ;;
    --v6)   V6=1 ;;
    -n)     shift; N="${1:-}" ;;
    -n*)    N="${1#-n}" ;;
    -h|--help)
      echo "usage: $0 [-n N] [--lan] [--v6] [--keep]"; exit 0 ;;
    *) echo "FAIL: unknown argument '$1' — usage: $0 [-n N] [--lan] [--v6] [--keep]" >&2; exit 1 ;;
  esac
  shift
done
case "$N" in
  ''|*[!0-9]*) echo "FAIL: -n wants a whole number, got '$N'" >&2; exit 1 ;;
esac
[ "$N" -ge 2 ] || { echo "FAIL: -n $N — a ceremony needs at least two parties" >&2; exit 1; }
# **The N the outer invocation asked for, carried out of band and compared (P07.S05c).**
#
# The namespace re-exec below rebuilds its argument list from `$FLAGS`, a variable maintained by
# hand — and `-n` was missing from it, so `--lan -n 4` re-executed as `--lan` alone, ran a
# TWO-PARTY ceremony, and printed its pass. Nothing failed, because a two-party run passes its own
# assertions perfectly well; the operator simply did not get the run they asked for.
#
# **A red proof for that came back "the check still PASSED", which is how this guard came to
# exist.** There was no check. `$FLAGS` is the wrong place to assert — a structural test on a
# string says nothing about what the child received — so the requested N travels separately, in the
# environment, and the child compares what it PARSED against what was ASKED. Any future flag that
# goes missing from the list fails here by name instead of silently shrinking the run.
if [ -n "${NIB_PAIR_WANT_N:-}" ] && [ "$N" != "$NIB_PAIR_WANT_N" ]; then
  echo "FAIL: this run was asked for -n $NIB_PAIR_WANT_N and parsed -n $N — the re-exec into the" >&2
  echo "      network namespace dropped the flag, so the run would have completed a ${N}-party" >&2
  echo "      ceremony and reported it as a ${NIB_PAIR_WANT_N}-party one" >&2
  exit 1
fi
# **`--lan` accepts any N since P07.S05c; `--v6` is still N=2-only.**
#
# The pair were refused together at P07.S01, when there was no N-party relay for either to drive.
# There is now, and the LAN clause's ONLY driver is `--lan -n 9`: a nine-party ceremony has eight
# hops and the armed side's announcement lasts five minutes, so from the fourth party onward a
# same-room ceremony falls through to the public DHT unless the answering listener works. A refusal
# here left that clause with no way to be exercised at all — and it was the second of two barriers,
# the first being that the `N != 2` block `exit 0`s three lines before the `LAN` block.
#
# `--v6` stays N=2-only because nothing in the relay is v6-specific yet: the session ports would
# need bracketed literals throughout and the v6-bind stimulus is gated on `port != "lan"`. Refused
# by name rather than left to produce a run that looks like a v6 pass and is not.
if [ "$N" != "2" ] && [ "$V6" = "1" ]; then
  echo "FAIL: --v6 is N=2-only — the relay's ports are not v6-shaped yet, and a run that skipped" >&2
  echo "      the v6 stimulus would print an ordinary pass while proving nothing about v6" >&2
  exit 1
fi
# **The combination is refused, and leaving it unrefused was the surviving half of the
# very defect the parser above was written for.** With both set, `V6=1` and
# `CEREMONY_HOST=[::1]` — but every consumer of them is gated on `port != "lan"`, so
# the v6-bind stimulus is skipped and the transport probe takes the LAN branch and
# never touches `$PROBE_HOST`. The run then prints the ordinary LAN pass while the
# operator believes they drove 4b and 4c at once. The LAN arm binds no address at all,
# which is P03's whole point, so there is nothing for v6 to be.
if [ "$LAN" = "1" ] && [ "$V6" = "1" ]; then
  echo "FAIL: --lan and --v6 cannot be combined — the LAN arm binds no address, so nothing is v6" >&2
  exit 1
fi
# **The WHOLE flag set, and `-n` was missing from it (found P07.S05c).**
#
# The comment on the namespace re-exec below already records why this variable exists: it used to
# hard-code `--lan`, so `--lan --keep` silently dropped `--keep`. `-n` was added afterwards and
# never joined it, so `--lan -n 9` re-executed inside the namespace as `--lan` alone and ran the
# TWO-PARTY ceremony while the operator believed they had driven a nine-party one. The same defect
# the variable was created for, one flag later — which is what a list that has to be maintained by
# hand looks like when a new member arrives.
#
# It was the THIRD of three barriers between the LAN clause and its only driver. The other two, both
# since removed: an explicit `--lan` was refused for N != 2, and the `N != 2` block exited three
# lines before the LAN block. Any one alone made `--lan -n 9` impossible, which is why nobody had
# ever run it. (Past tense as of 2026-09-09 — the sentence read as present and was the third place
# in this file claiming a ceiling that no longer exists; /pending 424.)
FLAGS=""
[ "$LAN" = "1" ] && FLAGS="$FLAGS --lan"
[ "$KEEP" = "1" ] && FLAGS="$FLAGS --keep"
[ "$V6" = "1" ] && FLAGS="$FLAGS --v6"
FLAGS="$FLAGS -n $N"

# A skip exits 0, or 77 under NIB_REQUIRE_TIERS=1 (build/tiergate.sh) — so a caller can tell a
# tier that looked at nothing from one that passed.
. "$(dirname "${BASH_SOURCE[0]}")/tiergate.sh"
for dep in go curl python3; do
  command -v "$dep" >/dev/null 2>&1 || nib_skip "$dep not installed; skipping the two-instance ceremony tests"
done

# ── LAN mode: a ceremony with no address typed anywhere ──────────────────────
# `--lan` re-execs this whole harness inside a network namespace of its own, and
# runs the ceremony with NO bind address and NO peer address — the armed side
# announces on the link, the dialing side browses for it.
#
# **Why a namespace, again.** The same reason tier 5 needs one: a multicast
# loopback copy traverses INPUT, so a default-deny host swallows discovery on
# Nib's port with no error at either end. On the development machine this run
# would fail for the firewall's reasons rather than the code's.
#
# **And why the namespace has a DEFAULT ROUTE INTO A DUMMY**, which looks wrong
# and is the whole point. P03's exit criterion says the ceremony completes with
# "no outbound internet traffic", and that has to be ASSERTED, not assumed. An
# nft output counter is the instrument — but measured, a namespace with no
# default route reads ZERO EVEN AFTER A REAL CONNECT ATTEMPT, because the kernel
# refuses at the routing stage and the packet never reaches the output hook. The
# assertion would then be true of a process trying constantly. A black-hole
# default route makes attempts into real packets the counter can see: probed at
# 0 before, 2 after a connect to 1.1.1.1.
if [ "$LAN" = "1" ] && [ "${NIB_LAN_NS:-}" != "1" ]; then
  for dep in unshare ip nft; do
    command -v "$dep" >/dev/null 2>&1 || nib_skip "$dep is not installed (--lan needs it)"
  done
  unshare -rn true 2>/dev/null || nib_skip "unprivileged network namespaces are unavailable here"
  echo "building nib outside the namespace…"
  PREBUILT="$(mktemp -d)/nib"
  go build -o "$PREBUILT" ./cmd/nib || { echo "FAIL: could not build nib" >&2; exit 1; }
  exec unshare -rn bash -c '
    set -e
    ip link set lo up
    ip link add d0 type dummy
    ip link set d0 up
    ip addr add 10.9.0.1/24 dev d0
    ip -6 addr add fd00:9::1/64 dev d0
    ip route add default dev d0          # the black hole; see above
    ip -6 route add default dev d0       # …and its IPv6 half, so the v6 counter can fire
    nft add table inet egress
    nft add chain inet egress out "{ type filter hook output priority 0 ; }"
    # TWO rules, one per family. `ip daddr` in an inet table matches IPv4 ONLY, so a
    # single rule is blind to IPv6 — and the stimulus probe below was IPv4, which means
    # it proved the counter live for exactly the family the rule could see and could not
    # detect its own blind spot. Measured: 0 -> 2 on an IPv4 connect, UNCHANGED on an
    # IPv6 one. Nib announces on an IPv6 group and dials whichever family the browse
    # resolved, so the missing half was the half most likely to carry real traffic.
    nft add rule inet egress out ip daddr != 10.9.0.0/24 ip daddr != 127.0.0.0/8 \
      ip daddr != 224.0.0.0/4 counter comment "offlink4"
    nft add rule inet egress out ip6 daddr != fd00:9::/64 ip6 daddr != ::1 \
      ip6 daddr != ff00::/8 ip6 daddr != fe80::/10 counter comment "offlink6"
    NIB_LAN_NS=1 NIB_PAIR_WANT_N="$4" NIB_PAIR_BIN="$1" NIB_PAIR_BIN_OWNED="$1" exec "$2" $3
  ' _ "$PREBUILT" "$0" "$FLAGS" "$N"
fi

# link_report prints what BOTH ends of a failed hop hear on the link.
#
# **Built because /pending 300 could not be diagnosed without it.** A QUIC relay followed by a TCP
# relay over the same instances fails at hop 1 with a D19 verdict about the DHT, for a peer that is
# on the link and announcing — and the only evidence available was the failure itself. Every
# candidate cause (a lingering announcement from the previous arm, an endpoint not released at
# disarm, the D19 cause being wrong again) is a question about what the dialler could SEE, and
# nothing could answer it.
#
# Both ends, because "the convener heard nothing" and "the party announced nothing" are different
# faults with the same symptom, and a report from one end cannot tell them apart.
link_report() { # from to transport
  local fi="$1" ti="$2" transport="$3"
  echo "--- what each end hears on the link [$transport] ---" >&2
  for i in "$fi" "$ti"; do
    echo "  instance $i:" >&2
    curl -fsS "${URLS[$((i-1))]}/api/lan/heard" 2>/dev/null \
      | python3 -c 'import json,sys
d=json.load(sys.stdin)
if d.get("note"): print("    note:", d["note"])
# The window is printed even on a non-empty answer: "heard nothing" and "listened for 200ms"
# are different faults with the same line, which is this function own reason for existing.
print("    listened %sms" % d.get("windowMs"))
for h in d.get("heard", []):
    # The six-word NAME as well as the label: the label is this harness own bookkeeping and the
    # name is what the peer actually announced, so a mismatch between them is visible here and
    # nowhere else.
    print("    %-10s %-24s %-6s %s" % (h["label"], h["addr"], h["transport"], h["name"]))
if not d.get("heard"): print("    (heard nothing)")' >&2 || echo "    (could not ask)" >&2
  done
}

# unfinished_clause runs one clause that deliberately leaves a proceeding unfinished, recording the
# off-link packets it emitted into UNFINISHED_USED and UNFINISHED_ARMS (/pending 363).
#
# **Why these two clauses get a budget instead of a zero.** ADR-011's hold is `lanFirstBudget` of
# link silence, not forever: an arm that hears nothing pays one budget and publishes, because a
# genuinely remote peer has to be reachable. `interrupted_hop` kills a party mid-frame and
# `decoy_document` has a hop refused, so each leaves arms that are parties still waiting — and
# reaching the DHT is what a waiting party is supposed to do. Demanding zero here would demand the
# product abandon anyone it cannot find on the link.
#
# **Why the budget is over the PAIR and the per-clause counts are diagnosis only. Measured, and it
# is the reason this is not written the obvious way.** Three `--lan -n 4` runs on 2026-09-03 split
# the same six packets differently: `interrupted_hop` 6 / `decoy_document` 0, then 0 / 6, then
# 0 / 6. The total is stable and the attribution is not, because a hold started in one clause
# elapses in whichever clause happens to be running thirty seconds later. **So P08.S09's reading of
# "all six from `decoy_document`" was an artifact of a cumulative counter, and a per-clause
# ASSERTION would be a flake that blames whichever clause the timer landed in.** The counts are
# printed because they are worth seeing; the ceiling is over their sum.
#
# **The per-arm figure is MEASURED, not derived, and the derivation that looked obvious is wrong.**
# `armForDelivery`'s doc says these packets are "the DHT bootstrap, two per party per transport",
# which predicts 4 for one arm. The pair leaves three arms waiting and emits **6** — so the
# bootstrap's own retries are in the number and the tidy product is not the whole of it. The
# allowance is 4 per arm, twice the measured 2, which is the side of the range that separates "an
# arm waited and published" from the 78 packets a missing link tier produced at nine parties.
#
# $1 arms this clause leaves waiting, $2.. the command to run.
UNFINISHED_USED=0
UNFINISHED_ARMS=0
LAN_UNFINISHED_PER_ARM=${LAN_UNFINISHED_PER_ARM:-4}
unfinished_clause() {
  local arms="$1"; shift
  local what="$1"
  local before after used
  offlink_read before
  "$@"
  offlink_read after
  used=$(( after - before ))
  UNFINISHED_USED=$(( UNFINISHED_USED + used ))
  UNFINISHED_ARMS=$(( UNFINISHED_ARMS + arms ))
  echo "[lan] $what left $arms arm(s) waiting; $used off-link packet(s) landed in this clause (attribution between the two is timing-dependent — see unfinished_clause)"
}

# unfinished_total asserts the budget the pair of unfinished clauses shares. See unfinished_clause
# for why the ceiling is not per clause.
unfinished_total() {
  local ceiling=$(( LAN_UNFINISHED_PER_ARM * UNFINISHED_ARMS ))
  [ "$UNFINISHED_USED" -le "$ceiling" ] \
    || fail "the clauses that leave a proceeding unfinished emitted $UNFINISHED_USED packets off the link, over a budget of $ceiling for the $UNFINISHED_ARMS arm(s) they leave waiting ($LAN_UNFINISHED_PER_ARM per arm, twice the 2 measured on 2026-09-03). An arm still waiting is MEANT to reach the DHT after lanFirstBudget, so this is not zero by design; what it must not do is scale with anything but the arms left open. A stack trace on ensureBootstrapped names the caller."
  echo "[lan] the two unfinished clauses left $UNFINISHED_ARMS arm(s) waiting and emitted $UNFINISHED_USED off-link packet(s), budget $ceiling"
}

# Reads the off-link packet counter the namespace installed.
offlink_packets() {
  # The SUM across both family rules. Reading only the first was the IPv6 blind spot.
  nft -j list table inet egress 2>/dev/null \
    | python3 -c 'import json,sys
d=json.load(sys.stdin); t=0
for o in d.get("nftables",[]):
    r=o.get("rule")
    if not r: continue
    for e in r.get("expr",[]):
        if "counter" in e: t += e["counter"]["packets"]
print(t)'
}

# offlink_read VAR — read the counter into VAR, and FAIL rather than hand back an unreadable count
# (/pending 505). `offlink_packets` prints nothing when `nft` is missing or the table is gone, and
# every caller does arithmetic or string comparison on the result: `$(( "" - "" ))` is 0 and
# `[ "" = "" ]` is true, so an instrument that read NOTHING reported "no off-link packets" — the
# criterion's pass, produced by the counter being absent. Runs in the calling shell, not a
# subshell, so `fail` actually stops the run; the variable is set by name.
offlink_read() {
  local __v
  __v="$(offlink_packets)"
  [[ "$__v" =~ ^[0-9]+$ ]] \
    || fail "the off-link packet counter could not be read (got '${__v}') — nft is missing or the egress table is gone, and a blank count would have compared as ZERO packets off the link"
  printf -v "$1" '%s' "$__v"
}


# ── v6 mode: the ceremony transport runs over IPv6 loopback ──────────────────
# `--v6` is P05.S05's hermetic analogue of criterion 1 ("IPv6-to-IPv6 completes
# with neither side forwarding a port"). The two instances' HTTP control planes
# stay on 127.0.0.1 — they are not what is under test — but the p2p ceremony
# socket binds and dials `[::1]` instead of `127.0.0.1`, so a ceremony completing
# here is a ceremony completing across a v6 socket end to end. That is the half
# T01 could not reach: T01 proved the socket answers a datagram, this proves a
# whole ceremony (arm, pinned handshake, spoken check on both sides, a document
# with two signatures) crosses it.
#
# **The bind, the dial address and the transport probe change family together, or
# the run is a v4 run wearing a v6 label.** The arm binds `[::1]:port`, initiate
# is handed `-F address=[::1]:port`, and the /dev/tcp transport probe uses the
# bare `::1` (bash's /dev/tcp wants no brackets; the HTTP/arm paths want them).
# If any one of the three stayed `127.0.0.1` the ceremony would still complete —
# over v4 — and report a v6 pass it did not earn, the same "configured past the
# thing it exists to find" hazard the LAN transport probe and ADR-010 are about.
#
# **T07's "one command" is this flag**, and the hermetic loopback run is its whole
# buildable content — criterion 1 proper is two machines and no single-host script
# reaches it. `NIB_PAIR_V6_ADDR` takes a HOST with no port (e.g. `[2001:db8::5]`,
# or `fd00:9::1` in a ULA namespace); the harness appends `:$port` itself, so a
# value carrying a port would bind `…:port:port` and fail. It moves the ceremony
# off loopback onto a real global/ULA address on the same host — closer to the
# real path, still one host.

# The ceremony transport host, in the two spellings the tools want: bracketed for
# the arm bind and the dialled address (host:port URLs), bare for bash /dev/tcp.
# NIB_PAIR_V6_ADDR overrides the loopback default for the two-machine run.
CEREMONY_HOST="127.0.0.1"   # host:port form for arm bind and -F address=
PROBE_HOST="127.0.0.1"      # bare form for /dev/tcp
if [ "$V6" = "1" ]; then
  # Accept the override bracketed or bare; normalise to bracketed for the host:port
  # URLs (arm bind, -F address) and bare for bash /dev/tcp.
  local_v6="${NIB_PAIR_V6_ADDR:-::1}"
  PROBE_HOST="${local_v6#[}"; PROBE_HOST="${PROBE_HOST%]}"   # bare, for /dev/tcp
  CEREMONY_HOST="[$PROBE_HOST]"                              # bracketed, for URLs
fi

# ── The port block, derived ONCE ─────────────────────────────────────────────
#
# One array, built here, **both probed and used**. That identity is the whole
# point: a pre-flight whose population is not the run's population proves nothing
# about the run, which is instrument.md's Population field stated as shell.
#
# N API ports, then one session port per hop per transport. Distinct rather than
# reused because consecutive ceremonies run back to back and a listener's teardown
# is not instantaneous — a reused port makes a bind race look like a transport
# failure, which is why the two-party run always had two.
PORT_BASE="${NIB_PAIR_PORT_BASE:-18541}"
API_PORTS=(); for i in $(seq 1 "$N"); do API_PORTS+=( "$((PORT_BASE + i - 1))" ); done
SESSION_BASE="${NIB_PAIR_SESSION_BASE:-$((PORT_BASE + N))}"
SESSION_PORTS=(); for i in $(seq 1 $(( (N - 1) * 2 )) ); do SESSION_PORTS+=( "$((SESSION_BASE + i - 1))" ); done
ALL_PORTS=( "${API_PORTS[@]}" "${SESSION_PORTS[@]}" )

# NIB_PAIR_PORT_A/B kept working because they are this harness's published knobs and
# an operator's muscle memory — NOT because anything in the tree passes them; a grep
# finds no caller outside this file, and no red-proof row uses one. Honoured only at
# N=2, where they mean what they meant.
if [ "$N" = "2" ]; then
  API_PORTS[0]="${NIB_PAIR_PORT_A:-${API_PORTS[0]}}"
  API_PORTS[1]="${NIB_PAIR_PORT_B:-${API_PORTS[1]}}"
  SESSION_PORTS[0]="${NIB_PAIR_SESSION_PORT:-${SESSION_PORTS[0]}}"
  SESSION_PORTS[1]="${NIB_PAIR_SESSION_PORT_QUIC:-${SESSION_PORTS[1]}}"
  ALL_PORTS=( "${API_PORTS[@]}" "${SESSION_PORTS[@]}" )
fi

URLS=(); HOMES=(); PIDS=()
for i in $(seq 1 "$N"); do
  URLS+=( "http://127.0.0.1:${API_PORTS[$((i-1))]}" )
  HOMES+=( "" )   # filled once WORK exists
done

SESSION_PORT="${SESSION_PORTS[0]}"
SESSION_PORT_QUIC="${SESSION_PORTS[1]}"
A="${URLS[0]}"
B="${URLS[1]}"

CEREMONY_N=0
# Arrivals PER INSTANCE, keyed by 1-based index. `CEREMONY_N` counts hops in the run and is
# still printed; this is what the population assertion compares against, because in a relay
# each party receives once and the run's hop count is not any one party's document count.
declare -A ARRIVALS=()
declare -A INVITES=()   # per-instance ceremony invitation, filled by relay()
declare -A ARM_ADDR=()  # per-instance address reported at arm time; a change means a re-arm
RELAY_WORDS=(); RELAY_FINAL=""
WORDS_RELAY_QUIC=(); WORDS_RELAY_TCP=(); FINAL_QUIC=""; FINAL_TCP=""
ELAPSED_TOTAL=0
WORK="$(mktemp -d)"
for i in $(seq 1 "$N"); do HOMES[$((i-1))]="$WORK/i$i"; done

# **Every curl below carries its instance's token, through ONE wrapper** (ADR-053/054). Every route
# but three requires the token, GETs included, and this harness makes dozens of plain requests to
# several instances, each with its own token. The wrapper finds the instance by the port in the URL
# and adds that instance's header; a URL with no known token (before the trade, or a foreign host)
# goes through untouched. (A cookie jar did this before ADR-054 removed the cookie.)
. "$(dirname "${BASH_SOURCE[0]}")/launchkey.sh"
declare -A TOKS=() # API port → token
curl() {
  local a port="" own=""
  for a in "$@"; do
    case "$a" in
      http://127.0.0.1:*) [ -n "$port" ] || { port=${a#http://127.0.0.1:}; port=${port%%/*}; } ;;
      X-CSRF-Token:*) own=1 ;; # a clause that sends its own token (a stale one, on purpose) keeps it
    esac
  done
  if [ -n "$port" ] && [ -z "$own" ] && [ -n "${TOKS[$port]:-}" ]; then
    command curl -H "X-CSRF-Token: ${TOKS[$port]}" "$@"
  else
    command curl "$@"
  fi
}

# ── Teardown, and why the trap reads $? ──────────────────────────────────────
#
# `cleanup` takes the exit status as an ARGUMENT rather than reading a flag,
# because `fail` runs inside subshells — the watchers, the ceremony pipeline — and
# a `FAILED=1` set there never reaches the parent's copy. The work dir would then
# be deleted on exactly the runs whose logs are the only diagnosis. At eight hops
# the log is what names the broken instance.
#
# And it prints on the exit STATUS, not unconditionally: v1.117.131 was committed
# on a red suite because a banner printed either way.
cleanup() { # exit-status
  local st="${1:-0}"
  if [ "$KEEP" = "1" ]; then
    echo "--keep: work dir $WORK"
    for i in $(seq 1 "$N"); do echo "  instance $i at ${URLS[$((i-1))]} (pid ${PIDS[$((i-1))]:-?})"; done
    return
  fi
  # Watchers first: they poll the instances, and killing the instances first
  # leaves them spinning against a dead port for the rest of their timeout.
  #
  # **They are this shell's background JOBS, read from `jobs -p` (/pending 505).** A `WATCHERS`
  # array was declared, read here and below, and never appended to anywhere — every
  # `watch_verify … &` keeps its pid in a function-local (`watch_a`, `watch_b`, …) — so this loop
  # killed nothing and the teardown's "no survivors" check was over an empty list. `jobs -p` is
  # the population that actually exists. A watcher started inside a SUBSHELL (the ceremony
  # pipeline) is not this shell's job and is still not reached; those poll with their own timeout.
  local -a watchers=()
  mapfile -t watchers < <(jobs -p)
  for pid in "${watchers[@]:-}"; do [ -n "$pid" ] && kill "$pid" >/dev/null 2>&1; done
  for pid in "${PIDS[@]:-}"; do [ -n "$pid" ] && kill "$pid" >/dev/null 2>&1; done
  # **Wait for them to actually be GONE, and do not use `wait` to do it.** The
  # instance pids come out of a command substitution, so they are children of a
  # subshell that has already exited — this shell cannot reap them and `wait`
  # returns instantly with an error, which is the degenerate "waited" that proves
  # nothing. `kill` is asynchronous too, so checking `kill -0` immediately after it
  # reports every instance as a survivor. Poll instead, and only then assert.
  for pid in "${watchers[@]:-}" "${PIDS[@]:-}"; do
    [ -n "$pid" ] || continue
    for _ in $(seq 1 40); do kill -0 "$pid" 2>/dev/null || break; sleep 0.05; done
  done
  local alive=""
  for pid in "${watchers[@]:-}" "${PIDS[@]:-}"; do
    [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null && alive="$alive $pid"
  done
  if [ -n "$alive" ]; then
    for pid in $alive; do kill -9 "$pid" >/dev/null 2>&1; done
    echo "WARN: processes did not exit on TERM and were killed:$alive" >&2
  fi
  if [ "$st" != "0" ]; then
    echo "the run failed — work dir PRESERVED at $WORK" >&2
    [ -n "${PREBUILT_DIR:-}" ] && echo "  prebuilt binary PRESERVED at $PREBUILT_DIR" >&2
    for i in $(seq 1 "$N"); do
      [ -f "${HOMES[$((i-1))]}/nib.log" ] && echo "  instance $i log: ${HOMES[$((i-1))]}/nib.log" >&2
    done
    return
  fi
  rm -rf "$WORK"
  # /pending 561: the `--lan` arm's prebuilt directory, which no shell outside this one can reach.
  [ -n "${PREBUILT_DIR:-}" ] && rm -rf "$PREBUILT_DIR"
}
trap 'cleanup $?' EXIT
# **`exit 130` is load-bearing.** A trap handler that RETURNS resumes the successor
# of the interrupted command, so Ctrl-C used to tear the instances down, print
# "work dir PRESERVED", and then carry on against dead instances — and an interrupt
# landing after the last assertion exited 0, whereupon the EXIT trap ran `cleanup 0`
# and deleted the directory the first cleanup had just preserved. Measured.
trap 'cleanup 1; exit 130' INT TERM

fail() { echo "FAIL: $*" >&2; exit 1; }

# ── The pre-flight, by BIND ──────────────────────────────────────────────────
#
# Refuse ports someone else holds, BEFORE building — the lesson tier 3 learned: a
# leftover --keep run makes the failure surface four steps later and blames the
# wrong thing.
#
# **It probes by bind, and the old `curl /api/status` could not do this job.** That
# probe detected only *a nib*, so any other holder passed it; and extending its
# CONNECT shape to the session ports would have been worse than useless, because a
# UDP connect succeeds against a free port — the QUIC half could only ever have
# reported pass. A bind attempt is the one instrument that answers for both
# families, and it answers for a holder that is not a nib.
port_holder() { # port host -> prints what holds it, or nothing
  python3 - "$1" "$2" <<'PYBIND'
import socket, sys
p = int(sys.argv[1]); host = sys.argv[2]; held = []
# **The family comes from the host the run will actually bind.** Probing 127.0.0.1
# while the session socket binds `[::1]` is a probe whose population is not the
# run's — measured: a holder on `[::1]:18543` passed the pre-flight and the run
# died four steps later at "B could not arm a session", which is exactly the
# blame-the-wrong-thing this probe exists to prevent.
af = socket.AF_INET6 if ":" in host else socket.AF_INET
for kind, sk in (("tcp", socket.SOCK_STREAM), ("udp", socket.SOCK_DGRAM)):
    s = socket.socket(af, sk)
    # SO_REUSEADDR is what makes the TCP probe discriminate rather than just refuse.
    # Without it a socket left in TIME_WAIT by the PREVIOUS run reads as "held", so
    # two runs back to back fail the pre-flight for a port nothing is listening on —
    # measured, on the first N=4 run of this slice. With it, TIME_WAIT binds (a
    # server would set the same option) and a live LISTEN still refuses.
    #
    # **TCP only.** UDP has no TIME_WAIT, so the option buys nothing there and costs
    # the discrimination: a UDP holder that sets REUSEADDR itself would go undetected.
    if kind == "tcp":
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    try:
        s.bind((host, p))
    except OSError:
        held.append(kind)
    finally:
        s.close()
print(",".join(held))
PYBIND
}
# who_holds names the process sitting on a port, because the guess this used to print sent
# the reader after something that was not there (/pending 386).
#
# The old message was "a leftover --keep run? Stop it, or set NIB_PAIR_PORT_BASE." — a
# hypothesis, printed as though it were a finding. Measured 2026-09-08: what actually held
# 18542 was a terminal emulator's connection to its own backend, which the kernel had handed
# that port as an EPHEMERAL SOURCE port. `ss -ltnp` showed no listener at all, so a reader
# following the message looks for a Nib, finds none, and has nothing left to try.
who_holds() { # port
  local p="$1" out
  out="$(ss -tanp 2>/dev/null | awk -v p=":$p\$" '$4 ~ p {print $1, $NF; exit}')"
  [ -z "$out" ] && out="$(ss -uanp 2>/dev/null | awk -v p=":$p\$" '$4 ~ p {print $1, $NF; exit}')"
  [ -n "$out" ] && printf '%s' "$out" || printf 'unknown (no socket listed — it may be a raw bind)'
}

# probe_block reports which of a candidate block's ports are held, or nothing at all.
probe_block() {
  local held="" p h
  for p in "${ALL_PORTS[@]}"; do
    h="$(port_holder "$p" "$PROBE_HOST")"
    [ -n "$h" ] && held="$held $p($h)"
  done
  printf '%s' "$held"
}

# rebuild_ports moves the whole block to a new base — **and everything DERIVED from it.**
#
# **The first version rebuilt only the port arrays and the run then failed with "asked for 2
# instances and 0 answered".** `URLS`, `SESSION_PORT`, `SESSION_PORT_QUIC`, `A` and `B` are all
# computed from `API_PORTS`/`SESSION_PORTS` about a hundred lines ABOVE the pre-flight probe, so
# moving the ports underneath them left every instance launched on the new block and every request
# addressed to the old one. Caught by the harness's own instance count on the first real run of
# this change, which is the check that exists for exactly this.
rebuild_ports() { # base
  local base="$1" i
  API_PORTS=(); for i in $(seq 1 "$N"); do API_PORTS+=( "$((base + i - 1))" ); done
  SESSION_BASE="${NIB_PAIR_SESSION_BASE:-$((base + N))}"
  SESSION_PORTS=(); for i in $(seq 1 $(( (N - 1) * 2 )) ); do SESSION_PORTS+=( "$((SESSION_BASE + i - 1))" ); done
  ALL_PORTS=( "${API_PORTS[@]}" "${SESSION_PORTS[@]}" )
  URLS=(); for i in $(seq 1 "$N"); do URLS+=( "http://127.0.0.1:${API_PORTS[$((i-1))]}" ); done
  SESSION_PORT="${SESSION_PORTS[0]}"
  SESSION_PORT_QUIC="${SESSION_PORTS[1]}"
  A="${URLS[0]}"
  B="${URLS[1]}"
}

held="$(probe_block)"

# **A default base RETRIES; an explicit one refuses.** The block only has to be internally
# consistent for one run — `git grep 18541` finds no caller outside this file and no red-proof
# row uses one — so moving it costs nothing. What it buys is a harness that does not fail for a
# reason that has nothing to do with the code under test.
#
# **The default sits INSIDE this machine's ephemeral range and that is not a local quirk to
# shrug at.** `/proc/sys/net/ipv4/ip_local_port_range` reads `10000 65535` here, and 18541 is
# squarely in it, so the kernel can hand any process this block at any moment. Linux's stock
# range starts at 32768, which is why a stock box never sees this — and why the next person to
# hit it will also be told to go looking for a leftover Nib.
#
# An operator who NAMED a base is telling the harness where to run; silently moving it would
# answer a different question than the one they asked.
if [ -n "$held" ] && [ -z "${NIB_PAIR_PORT_BASE:-}" ]; then
  for step in 1000 2000 3000 4000 5000; do
    rebuild_ports "$(( 18541 + step ))"
    held="$(probe_block)"
    if [ -z "$held" ]; then
      echo "pre-flight: the default port block was busy; moved to ${API_PORTS[0]}" >&2
      break
    fi
  done
fi

if [ -n "$held" ]; then
  echo "FAIL: ports already held:$held" >&2
  echo "      the run wanted this whole block: ${ALL_PORTS[*]}" >&2
  for p in "${ALL_PORTS[@]}"; do
    h="$(port_holder "$p" "$PROBE_HOST")"
    [ -n "$h" ] && echo "      $p is held by: $(who_holds "$p")" >&2
  done
  echo "      Set NIB_PAIR_PORT_BASE to a free block if that holder is not yours to stop." >&2
  exit 1
fi

if [ -n "${NIB_PAIR_BIN:-}" ]; then
  # Built outside the namespace: inside it there is no network, and the black-hole
  # default route would make any fetch hang rather than fail fast.
  cp "$NIB_PAIR_BIN" "$WORK/nib"
  # **And its directory is THIS run's to remove** (`/pending 561`). The `--lan` arm takes a
  # `mktemp -d` for the prebuilt binary and then `exec`s into the namespace — twice, since the
  # inner shell `exec`s this script again — so the shell that made it is gone before the EXIT
  # trap below is ever installed and nothing has ever removed it. Measured on this machine
  # before the fix: **5 leaked directories, 510 MB**, one per `--lan` run, at ~102 MB each.
  #
  # The re-exec'd run is the first process in the chain that both knows the path and has a
  # trap, so it is the one that can own it. `cleanup` removes it on success and PRESERVES it
  # with `$WORK` on failure, which is the same rule and the same reason: a failed run's
  # evidence is worth more than the disk.
  #
  # **But only a directory the --lan arm MADE** (/pending 808 R9). `NIB_PAIR_BIN` is honoured on
  # every run, so this used to adopt — and on a pass, `rm -rf` — the directory of ANY binary named
  # there: `NIB_PAIR_BIN=~/bin/nib` deleted `~/bin`. The arm says which path it handed over in a
  # second variable, and a run adopts the directory only when both name the same binary and that
  # binary is all the directory holds — the shape `mktemp -d` + one `go build` leaves.
  if [ "${NIB_PAIR_BIN_OWNED:-}" = "$NIB_PAIR_BIN" ] &&
    [ "$(ls -A "$(dirname "$NIB_PAIR_BIN")")" = "$(basename "$NIB_PAIR_BIN")" ]; then
    PREBUILT_DIR="$(dirname "$NIB_PAIR_BIN")"
  fi
else
  echo "building nib…"
  go build -o "$WORK/nib" ./cmd/nib || fail "could not build nib"
fi

# jq is not assumed; python3 reads the fields.
jget() { python3 -c 'import json,sys;d=json.load(sys.stdin);
ks=sys.argv[1].split(".")
for k in ks:
    d = d[int(k)] if isinstance(d, list) else d.get(k)
    if d is None: break
print("" if d is None else d)' "$1"; }

start() { # name port home
  local name="$1" port="$2" home="$3"
  mkdir -p "$home/home" "$home/config"
  HOME="$home/home" XDG_CONFIG_HOME="$home/config" \
    NIB_NO_BROWSER=1 NIB_NO_UPDATE_CHECK=1 NIB_ADDR="127.0.0.1:$port" \
    "$WORK/nib" >"$home/nib.log" 2>&1 &
  echo $!
}

restart() { # index (1-based) — kill an instance and bring it back on the same home and port
  # **P08.S01's verb, and the reason it did not exist is the reason it is needed.** Nothing in this
  # harness ever stopped an instance mid-run, so nothing had ever read state written by a previous
  # process — which is precisely the capability D24 requires and which no criterion could observe.
  #
  # Same $HOME and same port, because the point is continuity: a restart onto a fresh home would
  # test a new machine joining, which is a different (and already covered) thing.
  local i="$1" idx=$(( $1 - 1 )) pid
  pid="${PIDS[$idx]}"
  kill "$pid" 2>/dev/null || true
  # Waited on by kill -0 rather than by `wait`, for the reason the cleanup trap gives: these come
  # out of a command substitution and are this shell's grandchildren, so `wait` returns instantly
  # with an error — the degenerate "waited" that proves nothing.
  for _ in $(seq 1 40); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
  kill -0 "$pid" 2>/dev/null && { echo "restart: instance $i would not die" >&2; return 1; }
  PIDS[$idx]="$(start "i$i" "${API_PORTS[$idx]}" "${HOMES[$idx]}")"
  wait_up "${URLS[$idx]}" || { echo "restart: instance $i did not come back" >&2; return 1; }
  # **The CSRF token is per PROCESS, so a restart invalidates the cached one.** Found by running
  # this clause: the first attempt used the pre-restart token and got a 403, which the assertion
  # below would have read as "the lookup does not discriminate" — a true failure with the wrong
  # diagnosis. Refreshing it here keeps the verb honest: what a restart must NOT lose is the
  # ceremony, and a session token is not part of that.
  local tok
  tok="$(csrf "${URLS[$idx]}" "${HOMES[$idx]}")"
  [ -n "$tok" ] || { echo "restart: instance $i returned no CSRF token after coming back" >&2; return 1; }
  CSRFS[$idx]="$tok"; TOKS[${API_PORTS[$idx]}]="$tok"
  # **And ask its status, as the user's reopened window does first** — `handleStatus` is what unlocks
  # the vault from the key on disk (`ensureUnlocked`). The readiness probe used to do this by accident,
  # and since ADR-054 it gets a 403 before the handler runs, so a restarted instance stayed LOCKED and
  # the next arm answered 401 — measured, tier 4d at /pending 704's gate.
  curl -fsS -o /dev/null "${URLS[$idx]}/api/status" \
    || { echo "restart: instance $i did not answer its status with its token" >&2; return 1; }
  return 0
}

wait_up() { # url
  for _ in $(seq 1 60); do
    nib_answers "$1" && return 0
    sleep 0.25
  done
  return 1
}

# ── Boot, and the two assertions that keep the roster honest ─────────────────
#
# `instances up` and `distinct identities` are asserted SEPARATELY, with their own
# messages, because "an instance never booted" and "two instances share a key" are
# two defects with one symptom. A single `sort -u | wc -l` compared against the
# length of the list that answered is green for both: four of nine booting yields
# four distinct fingerprints and the run calls itself nine.
for i in $(seq 1 "$N"); do
  PIDS+=( "$(start "i$i" "${API_PORTS[$((i-1))]}" "${HOMES[$((i-1))]}")" )
done
UP=0
for i in $(seq 1 "$N"); do
  if wait_up "${URLS[$((i-1))]}"; then
    UP=$((UP + 1))
  else
    echo "instance $i (${URLS[$((i-1))]}) did not come up; its log:" >&2
    cat "${HOMES[$((i-1))]}/nib.log" >&2 2>/dev/null || true
  fi
done
[ "$UP" = "$N" ] || fail "asked for $N instances and $UP answered — the run would proceed with a smaller roster and report the larger one"

# Each instance enrols its OWN key under its OWN home, which is what gives them
# different identities. A shared vault would make every assertion below vacuous —
# the "peers" would be one key agreeing with itself.
# The token first (ADR-054): every route but three requires it, the enrol included — and a logged
# key trades once, so this is the only trade per process.
csrf() { launch_token "$1" "$2/nib.log"; } # url home
CSRFS=()
for i in $(seq 1 "$N"); do
  url="${URLS[$((i-1))]}"; home="${HOMES[$((i-1))]}"
  tok="$(csrf "$url" "$home")"
  [ -n "$tok" ] || fail "instance $i ($url) returned no token for its logged launch key"
  CSRFS+=( "$tok" ); TOKS[${API_PORTS[$((i-1))]}]="$tok"
  curl -fsS -X POST "$url/api/ssh/enroll" -H 'Content-Type: application/json' \
    -d "{\"mode\":\"create\",\"keyPath\":\"$home/home/.ssh/id_ed25519\"}" >/dev/null \
    || fail "could not enrol a key on instance $i ($url)"
done

FPS=()
for i in $(seq 1 "$N"); do
  url="${URLS[$((i-1))]}"
  tok="${CSRFS[$((i-1))]}"
  # **The advanced features are OFF by default since v1.129.5 (`/pending 451`)**, and ceremonies,
  # link-local discovery and the rendezvous are three of the four. A fresh instance refuses them
  # 403 until its user asks, so every instance here is set up the way a user would set it up —
  # through the real route. Without this the whole ladder fails on the switch and blames the
  # ceremony.
  curl -fsS -o /dev/null -X POST "$url/api/settings" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: $tok" -H "Origin: $url" \
    -d '{"advanced":{"ceremony":true,"discovery":true,"rendezvous":true,"timestamp":true}}' \
    || fail "could not switch the advanced features on for instance $i ($url)"
  fp="$(curl -fsS "$url/api/peers" | jget fingerprint)"
  [ "${#fp}" = 64 ] || fail "instance $i ($url) has no identity fingerprint (got '${fp}')"
  FPS+=( "$fp" )
  # The six-word name is P01.S02's only tier-4 reader. Per instance rather than
  # for the first alone: it used to be checked on A only, and sat in the block
  # this loop replaced.
  nm="$(curl -fsS "$url/api/peers" | jget name)"
  [ "$(echo "$nm" | wc -w)" = 6 ] || fail "instance $i reports the name '$nm', which is not six words"
done

# THE assertion that makes this an N-instance harness rather than one process
# talking to itself — compared to $N, never to the length of the list that
# answered.
#
# **Its argument changed at N and the old comment would have been read as licence
# to keep it weak.** At two, sharing a vault could not even reach here: the second
# enrolment 409s first, so the check was defence in depth against a state another
# guard already prevented (probed 2026-08-19). At N the realistic failure is the
# harness's OWN indexing — instance 5's fingerprint read from instance 1's URL —
# about which the 409 says nothing. So this is load-bearing now, not a spare.
DISTINCT="$(printf '%s\n' "${FPS[@]}" | sort -u | wc -l)"
[ "$DISTINCT" = "$N" ] || fail "the $N instances reported only $DISTINCT distinct identities — either two are sharing a vault, or the driver read one instance's fingerprint from another's URL, and every assertion below would be one key agreeing with itself"

FP_A="${FPS[0]}"; FP_B="${FPS[1]}"
CSRF_A="${CSRFS[0]}"; CSRF_B="${CSRFS[1]}"

# Pin each other, by hex — the only way to pin (P01: no screen accepts a name).
curl -fsS -X POST "$A/api/peers/pin" -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF_A" \
  -d "{\"fingerprint\":\"$FP_B\",\"label\":\"Bea\"}" >/dev/null || fail "A could not pin B"
curl -fsS -X POST "$B/api/peers/pin" -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF_B" \
  -d "{\"fingerprint\":\"$FP_A\",\"label\":\"Ada\"}" >/dev/null || fail "B could not pin A"

# A document, made by the product itself rather than by a checked-in blob: nib
# converts Markdown natively, so the fixture is readable in review.
printf '# Lease agreement\n\nBoth parties agree to the terms above.\n' > "$WORK/doc.md"
"$WORK/nib" office "$WORK/doc.md" -o "$WORK/doc.pdf" >/dev/null 2>&1 || fail "could not build the fixture PDF"
[ -s "$WORK/doc.pdf" ] || fail "the fixture PDF is empty"

# No picture of the signature block is posted anywhere below: the server draws the block from the
# attestation it signs and refuses a request that carries one (ADR-158). This harness used to post a
# 1x1 PNG as `appearance` on every signing call, which the server embedded as the block.

# assert_spoken_check grades L2's stimulus for ONE hop, and it is the one door for that rule.
#
# **It exists because the rule had two doors and they drifted the day the second was written.**
# `decline_round` copied this sequence and dropped two of its clauses: the "initiate never got off
# the ground" guard — whose absence reports a 502 connect failure as *"nobody was shown the
# verification words"*, blaming L2 for something that never reached it, the exact misdiagnosis
# `ceremony()` records having measured and fixed — and the four-word shape check, without which two
# ends both returning one malformed word are equal and pass.
#
# `want` is the HTTP code that means the hop got as far as a person: 200 for a hop that completes,
# 409 for one a person refuses. Everything else is the same question either way.
assert_spoken_check() { # label words_a words_b code want body
  local label="$1" wa="$2" wb="$3" code="$4" want="$5" body="$6"
  # This fires FIRST by design — stimulus before grading — so without this arm a hop that never
  # reached the spoken check is reported as a spoken-check failure.
  if [ -z "$wa" ] && [ "$code" != "$want" ]; then
    fail "[$label] initiate returned HTTP $code before any spoken check: $body"
  fi
  [ -n "$wa" ] || fail "[$label] the initiating instance was never shown the verification words — the hop reached the document exchange without the spoken check (L2). HTTP $code: $body"
  [ -n "$wb" ] || fail "[$label] the receiving instance was never shown the verification words. HTTP $code: $body"
  [ "$(echo "$wa" | wc -w)" = 4 ] || fail "[$label] the verification string is not four words: $wa"
  # The property only two instances can see.
  [ "$wa" = "$wb" ] || fail "[$label] the two instances derived DIFFERENT verification words — one saw '$wa' and the other '$wb'. Two people comparing these would read a mismatch as an attack."
}

# watch_verify polls one instance for the spoken check and confirms it. Both
# parties are blocked waiting for it, so it has to run beside the request rather
# than inside it.
watch_verify() { # url csrf outfile
  # **240 x 0.25 s = 60 s, raised from 30 (P08.S03).** The content anchor costs seconds per side
  # and grows with the document — measured 2026-10-12 under load: 0.4 s at 0.8 MB, 4.7-7.3 s at
  # 3.6 MB, 6.7-10 s at 6.8 MB, 29-35 s at 20 MB — and `interrupted_hop` uses a document of
  # several MB deliberately — so the words
  # arrived after the old budget had expired and the run failed with a spoken-check timeout that
  # was really a cost. A budget that is a function of document size is the wrong shape; a ceiling
  # far above any honest hop is the right one, and a timeout here still fails loudly.
  local url="$1" tok="$2" out="$3"
  local started
  started="$(date +%s)"
  for _ in $(seq 1 240); do
    local w
    w="$(curl -fsS "$url/api/session/status" 2>/dev/null | jget verify.words)"
    if [ -n "$w" ]; then
      printf '%s' "$w" > "$out"
      echo "verify: $url showed its words after $(( $(date +%s) - started ))s" >&2
      curl -fsS -X POST "$url/api/session/verify" -H 'Content-Type: application/json' \
        -H "X-CSRF-Token: $tok" -d '{"confirmed":true}' >/dev/null 2>&1
      return 0
    fi
    sleep 0.25
  done
  # **A watcher that gives up SAYS SO, and until it did the run could not be diagnosed
  # (/pending 385).** Every caller joins these with `wait "$w1" 2>/dev/null`, which discards the
  # exit code — so a watcher that polled for its whole budget and saw nothing was indistinguishable
  # from one that answered instantly. The failure that shape hides is the one measured: the words go
  # up AFTER the watcher has exited, the gate then sits unanswered for `sessionConsentTimeout`
  # (300 s, `session.go:92`), and the run fails saying the words "went unconfirmed" — which is true,
  # and says nothing about the budget being the cause. This line plus the server's own
  # "spoken check ON SCREEN" log make the two timestamps comparable.
  echo "verify: $url NEVER showed its words — gave up after $(( $(date +%s) - started ))s. If the
      server log shows a spoken check going on screen AFTER that, this budget is the failure and
      not the product." >&2
  return 1
}

# The ceremony, run once per transport (D14 keeps TCP beside QUIC). Everything
# from opening A's document to reading the finished one off B is inside the
# function, so both transports are driven through exactly the same steps rather
# than through a second path written to suit whichever one came second.
# **Parameterised over its two ENDS at P07.S05b.** It read the globals `A`/`B`/`CSRF_A`/`FP_B`,
# which are instances 1 and 2 and nothing else (`:304-305`), so a relay could not be expressed
# through it at all — the N>=3 block had to hand-roll each hop with raw `curl`, and its own closing
# lines named that as the gap: *"driving a relay to completion needs hop 1 to be a ceremony hop"*.
#
# The two-party callers pass `1 2` explicitly rather than relying on a default. A default would
# make a future caller that forgets the indices run silently between instances 1 and 2 — which is
# exactly the class of green this harness exists to refuse.
#
# `local` is dynamically scoped in bash, so the subshells and helpers below see these bindings
# rather than the globals. That is what lets the body stay unchanged.


ceremony() { # transport port outfile from to [indoc] [want_sigs] [want_proceeding] [invitation]
  local transport="$1" port="$2" out="$3"
  local fi="$4" ti="$5"
  local indoc="${6:-$WORK/doc.pdf}" want="${7:-2}" wantproc="${8:-0}" inv="${9:-}" armaddr="${10:-}"
  [ -n "$fi" ] && [ -n "$ti" ] \
    || fail "ceremony() was called without both endpoints — it is parameterised over (from, to) since P07.S05b"
  local A="${URLS[$((fi-1))]}" B="${URLS[$((ti-1))]}"
  local CSRF_A="${CSRFS[$((fi-1))]}" CSRF_B="${CSRFS[$((ti-1))]}"
  local FP_A="${FPS[$((fi-1))]}" FP_B="${FPS[$((ti-1))]}"
  local t0; t0="$(date +%s)"

  # The document this hop builds on. A pristine one for a two-party run — a ceremony over the
  # previous ceremony's output would carry three signatures and the count below would assert the
  # wrong thing — and the PREVIOUS HOP's output for a relay, which is the whole of what a baton is.
  #
  # **A relay hop does NOT open it, and that is the product's shape rather than a shortcut
  # (P07.S05b).** `/api/session/initiate` takes the document as a form upload, so the open is only
  # the two-party flow's "the initiator has this file on screen". On a relay the convener already
  # holds the ceremony's document and `installCeremonyResult` REPLACES it by ceremony id at every
  # hop (ADR-005/008's cap is why that door exists) — so opening each hop's output as a NEW
  # document is the harness inventing accumulation the product does not have.
  #
  # It is not cosmetic. Measured: at N=4 the convener hit `maxOpenDocs` (8) partway through the
  # second transport and `/api/open` returned 409. At N=9 it would refuse at hop 7 of the first.
  if [ -z "$inv" ]; then
    curl -fsS -X POST "$A/api/open" -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF_A" \
      -d "{\"path\":\"$indoc\"}" >/dev/null || fail "[$transport] instance $fi could not open $indoc"
  fi

  # B arms a receive session for co-signing, on this transport.
  #
  # In LAN mode the bind is OMITTED ENTIRELY — nothing types an address anywhere,
  # which is P03's first exit criterion stated as a shell command. B binds
  # ephemerally and announces the port it got; A learns it from the link.
  #
  # **The arm carries the INVITATION for a ceremony hop, and leaving it out is not a small
  # omission (P07.S05b).** `handleSessionArm` resolves the ceremony from `req.Invitation`
  # (`session.go:1015`) and stores it on the session; the receive path reads its roster from
  # there (`:800`). Without it the receiver has an EMPTY roster, so `coSignExchange` takes its
  # non-ceremony branch and refuses hop 1 with *"a co-signature takes exactly one prior signer"* —
  # correctly, because outside a ceremony an unsigned document is not something to co-sign.
  # Measured here: that is exactly the 409 the first relay run got back.
  # **A PRE-ARMED party is not re-armed here (P07.S03b's T03).** A real ceremony's parties arm once
  # and wait; arming just before each hop is the harness making its own life easy, and it hides
  # exactly the failure the clause is about — an arm that expired while the baton was elsewhere.
  # When the caller has already armed this party it passes the address the arm reported, and this
  # function does not touch the session.
  local armbody inv_field=""
  [ -z "$inv" ] || inv_field=",\"invitation\":\"$inv\""
  if [ -n "$armaddr" ]; then
    armbody=""
  elif [ "$port" = "lan" ]; then
    armbody="{\"fingerprint\":\"$FP_A\",\"mode\":\"cosign\",\"transport\":\"$transport\"$inv_field}"
  else
    armbody="{\"fingerprint\":\"$FP_A\",\"bind\":\"$CEREMONY_HOST:$port\",\"mode\":\"cosign\",\"transport\":\"$transport\"$inv_field}"
  fi
  # **The BODY, not just the status.** `curl -f` prints "The requested URL returned error: 400"
  # and swallows the sentence the server wrote — which at N=9 left an arm failure with no
  # diagnosis at all. Every refusal on this route is a sentence about what was wrong with the
  # request, and a harness that discards it is asking a later reader to guess.
  if [ -n "$armbody" ]; then
    local armcode
    armcode="$(curl -sS -X POST "$B/api/session/arm" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: $CSRF_B" -d "$armbody" -o "$WORK/arm.$transport.json" -w '%{http_code}')"
    [ "$armcode" = "200" ] \
      || fail "[$transport] instance $ti could not arm a session (HTTP $armcode): $(head -c 300 "$WORK/arm.$transport.json")"
  fi

  # In v6 mode, the STIMULUS assertion: B actually bound a v6 socket. The ceremony
  # completing already proves the dial crossed `[::1]` (initiate is handed that address
  # and a 200 means it connected), but that is one direction. This catches the case a
  # completion alone would not: a future v4 fallback in the bind path would let the run
  # pass over v4 while claiming v6. `ln.Addr().String()` reads back the bound socket, so
  # a bracketed literal is a v6 bind and `127.0.0.1:` is not. Skipped when
  # NIB_PAIR_V6_ADDR points at a real machine, whose reported address is its own.
  if [ "$V6" = "1" ] && [ "$port" != "lan" ] && [ -z "${NIB_PAIR_V6_ADDR:-}" ]; then
    local bound
    bound="$(curl -fsS "$B/api/session/status" | sed -n 's/.*"address":"\([^"]*\)".*/\1/p')"
    case "$bound" in
      \[*\]:*) : ;;  # bracketed v6 literal, e.g. [::1]:18543
      *) fail "[$transport] --v6 armed but B reports it bound '$bound', which is not a v6 literal — the ceremony would complete over v4 and claim a v6 pass it did not earn" ;;
    esac
  fi

  # THE assertion that makes this two transports rather than one run twice.
  #
  # Everything else in this function is transport-blind: the same API calls, the
  # same words, the same signature count. With the transport field ignored, both
  # runs would use TCP and every check below would still pass — the harness would
  # report QUIC coverage it did not have. So the socket itself is observed, which
  # the app cannot self-report its way past.
  #
  # A stray TCP connect is also exactly what the accept loop is built to shrug
  # off, so the tcp branch doubles as a check that a wrong dial does not consume
  # the armed session — the ceremony below still completes after it.
  if [ "$port" = "lan" ]; then
    # No port was TYPED — but one was BOUND, and B reports it in its status. Probing
    # it is what stops the LAN runs being two TCP runs wearing different labels, the
    # same hazard the fixed-port branch below exists for. It matters more here: the
    # LAN QUIC run is the only place in the tree where a peer's transport is learned
    # from an announcement rather than configured into both sides.
    local lanaddr lanport
    lanaddr="$(curl -fsS "$B/api/session/status" | sed -n 's/.*"address":"\([^"]*\)".*/\1/p')"
    [ -n "$lanaddr" ] || fail "[$transport] B armed on the link and reports no address, so the transport cannot be probed"
    lanport="${lanaddr##*:}"
    if (exec 3<>"/dev/tcp/127.0.0.1/$lanport") 2>/dev/null; then
      exec 3<&- 3>&-
      [ "$transport" = "tcp" ] || fail "[$transport] the announced port $lanport answers TCP — the LAN QUIC run is listening on a TCP socket, so it is the TCP path wearing a different label"
    else
      [ "$transport" != "tcp" ] || fail "[$transport] the announced port $lanport does not answer TCP, so the LAN TCP run is not on the transport it asked for"
    fi
  else
    # A PRE-ARMED party bound an ephemeral port, so the port to probe is the one it reported
    # rather than one this run chose. The probe matters more there, not less: a relay hop is the
    # only place a party's transport was fixed at arm time and is being trusted several hops
    # later.
    local probeport="$port"
    [ -z "$armaddr" ] || probeport="${armaddr##*:}"
    [ -n "$probeport" ] || fail "[$transport] no port to probe — neither a typed port nor a pre-armed address reached here"
    if (exec 3<>"/dev/tcp/$PROBE_HOST/$probeport") 2>/dev/null; then
      exec 3<&- 3>&-
      [ "$transport" = "tcp" ] || fail "[$transport] port $probeport answers TCP — the QUIC run is listening on a TCP socket, so it is the TCP path wearing a different label"
    else
      [ "$transport" != "tcp" ] || fail "[$transport] port $probeport does not answer TCP, so the TCP run is not on the transport it asked for"
    fi
  fi

  # Both sides must confirm the spoken check (P01.S05) before any document byte
  # moves, and BOTH are blocked while they wait — A inside its own /initiate
  # request, B inside its session goroutine. So the confirmations arrive on
  # separate requests, from watchers started here. This is not a harness quirk: it
  # is the shape the UI has to have, and tier 3 asserts the same thing one process
  # at a time.
  rm -f "$WORK/words_a" "$WORK/words_b"
  watch_verify "$A" "$CSRF_A" "$WORK/words_a" &
  local watch_a=$!
  watch_verify "$B" "$CSRF_B" "$WORK/words_b" &
  local watch_b=$!

  # B's consent, on its own watcher: /initiate blocks until B has accepted.
  #
  # **It QUOTES before responding, which is what a real client does and what this harness never
  # did (P06.S06, /pending 317).** The responder's block is built by `/api/session/quote`, and
  # until v1.117.339 that quote applied no `StampCommitment` — so the block a party read carried
  # neither their capacity nor their position, while the signature underneath carried both. Posting
  # a fixed `CONSENT_ANSWER` with no quote meant this tier could never see it.
  #
  # The quote's `lines` and `when` are saved for the clause below, and `when` is echoed so the
  # signature carries the moment the party was ASKED rather than the moment the bytes were signed.
  (
    for _ in $(seq 1 240); do
      # **The whole pending view is saved, not just the field the loop branches on** (/pending 379).
      # The recital the server offers a signer is only observable while a consent request is
      # pending — it is gone the moment the hop completes — so it is captured here and graded after
      # the hop, beside the mirror. A second status fetch would race the responder's own answer.
      curl -fsS "$B/api/session/status" -o "$WORK/pending.$transport.json" 2>/dev/null
      if [ -n "$(jget pending.fingerprint < "$WORK/pending.$transport.json" 2>/dev/null)" ]; then
        # `id` names the request answered, which `/api/session/respond` requires (/pending 660),
        # and the request the block is quoted for, which `/api/session/quote` requires (/pending 744).
        pid="$(jget pending.id < "$WORK/pending.$transport.json" 2>/dev/null)"
        curl -fsS -X POST "$B/api/session/quote" -H 'Content-Type: application/json' \
          -H "X-CSRF-Token: $CSRF_B" -d "{\"id\":\"$pid\",\"intent\":\"I accept\"}" \
          -o "$WORK/quote.$transport.json" 2>/dev/null
        answer="$(python3 -c "
import json,sys
try:
    q=json.load(open('$WORK/quote.$transport.json'))
except Exception:
    q={}
print(json.dumps({'id':'$pid','accept':True,'intent':'I accept','when':q.get('when','')}))" 2>/dev/null)"
        [ -n "$answer" ] || answer="{\"id\":\"$pid\",${CONSENT_ANSWER#\{}"
        curl -fsS -X POST "$B/api/session/respond" -H 'Content-Type: application/json' \
          -H "X-CSRF-Token: $CSRF_B" -d "$answer" >/dev/null 2>&1
        exit 0
      fi
      sleep 0.25
    done
  ) &
  local watch_consent=$!

  echo "initiating the ceremony over $transport…"
  local init_out="$WORK/initiate.$transport.json"
  curl -sS -X POST "$A/api/session/initiate" -H "X-CSRF-Token: $CSRF_A" \
    -F "pdf=@$indoc" \
    -F "params={\"fingerprint\":\"$FP_B\",\"intent\":\"I agree to co-sign\"}" \
    $( [ -z "$inv" ] || printf %s "-F invitation=$inv" ) \
    $( [ "$port" = "lan" ] || [ -z "$armaddr" ] || printf %s "-F address=$armaddr" ) \
    $( [ "$port" = "lan" ] || [ -n "$armaddr" ] || printf %s "-F address=$CEREMONY_HOST:$port" ) \
    $( [ "$port" = "lan" ] || printf %s "-F transport=$transport" ) \
    -o "$init_out" -w '%{http_code}' > "$WORK/initiate.code" 2>"$WORK/initiate.err"
  local code
  code="$(cat "$WORK/initiate.code")"

  wait "$watch_a" 2>/dev/null; wait "$watch_b" 2>/dev/null; wait "$watch_consent" 2>/dev/null

  local words_a words_b
  words_a="$(cat "$WORK/words_a" 2>/dev/null || true)"
  words_b="$(cat "$WORK/words_b" 2>/dev/null || true)"

  # The stimulus, asserted before anything is graded: the spoken check really happened on BOTH
  # sides. Without this, a ceremony that completed because the gate never fired would pass every
  # assertion below. Through `assert_spoken_check`, which `decline_round` also calls — the clauses
  # here were copied once and two of them were lost in the copy.
  assert_spoken_check "$transport" "$words_a" "$words_b" "$code" 200 "$(head -c 300 "$init_out" 2>/dev/null)"

  [ "$code" = "200" ] || { cat "$init_out" >&2; cat "${HOMES[1]}/nib.log" >&2; link_report "$fi" "$ti" "$transport"; fail "[$transport] initiate returned HTTP $code"; }

  # The ceremony completed only if the document carries BOTH signatures — read
  # from B's side, because asking A whether A signed is asking the thing under test.
  # By document ID, never the active-document fallback. `/api/pdf` with no
  # `X-Nib-Doc` and no `?doc=` returns whatever that instance happens to have
  # active, so "which document did this hop produce" has no answer once an
  # instance holds more than one — which is every N>2 relay. Addressing it by id
  # makes the two-party run stricter today and gives the question an answer later.
  # **Counted PER RECEIVING INSTANCE since P07.S05b, and the global it replaced was right only
  # for a two-party run.** `CEREMONY_N` counted every hop in the run and compared it to how many
  # documents *instance 2* held — true when instance 2 is the receiver every time, and false the
  # moment a relay walks the roster, where each party receives once and the count would drift by
  # the number of hops that went elsewhere.
  ARRIVALS[$ti]=$(( ${ARRIVALS[$ti]:-0} + 1 ))
  CEREMONY_N=$((CEREMONY_N + 1))
  local docid ndocs
  docid="$(curl -fsS "$B/api/docs" | jget activeId)"
  ndocs="$(curl -fsS "$B/api/docs" | python3 -c 'import json,sys;print(len(json.load(sys.stdin).get("docs",[])))')"
  [ -n "$docid" ] || fail "[$transport] instance $ti reports no active document to fetch"
  # The population, asserted rather than assumed: after its k-th arrival, the receiving instance
  # holds exactly k. Without this, "the active document" is a guess that happens to be right at
  # N=2 and stops being right the moment an instance holds a document it did not just receive.
  [ "$ndocs" = "${ARRIVALS[$ti]}" ] \
    || fail "[$transport] after arrival ${ARRIVALS[$ti]} at instance $ti, it holds $ndocs document(s) — the active one may not be this hop's arrival"
  curl -fsS "$B/api/pdf?doc=$docid" -o "$out" || fail "[$transport] could not fetch instance $ti's document $docid"
  # **The expected count is a PARAMETER since P07.S05b, and it is an equality now.** It was
  # `n < 2`, which is right for a two-party run and useless for a relay: at hop k the document
  # must carry exactly k+1 signatures, and `>=` would pass a hop that somehow signed twice —
  # which is precisely the defect L3 exists to refuse and which this harness has watched the
  # product commit (the carrier re-signing, P07.S03b).
  python3 - "$out" "$transport" "$want" <<'PYSIG' || exit 1
import sys
b = open(sys.argv[1], "rb").read()
n = b.count(b"/ByteRange")
want = int(sys.argv[3])
if n != want:
    print(f"FAIL: [{sys.argv[2]}] the co-signed document carries {n} signature byte-ranges, "
          f"want exactly {want} — fewer means a party did not sign, more means one signed twice",
          file=sys.stderr)
    sys.exit(1)
print(f"[{sys.argv[2]}] the finished document carries {n} signatures")
PYSIG
  # ── The attestations route, on a really-signed document (P07.S04) ────────────
  #
  # It reads `document.sig` now instead of re-verifying the whole file, so what has to be
  # checked is that it still ANSWERS — with the same attestations, cross-bound, from the cached
  # status. Read from B's side, on B's arrival, by document id: asking A about A is asking the
  # thing under test, and the active-document fallback has no answer once an instance holds more
  # than one.
  #
  # `oneProceeding` is NOT asserted here and that is honest rather than an omission: no
  # production attestation carries a commitment yet (C01 is blocked on P07.S05's carry route), so
  # a document from this harness has no proceeding to be one of. What IS asserted is that the
  # route did not start claiming one anyway.
  curl -fsS "$B/api/attestations" -H "X-Nib-Doc: $docid" -o "$WORK/atts.$transport.json" \
    || fail "[$transport] the attestations route did not answer for B's document"
  # **`oneProceeding` is asserted in BOTH directions since P07.S05b, and which one is a
  # parameter.** This block used to require it FALSE unconditionally, correctly: no production
  # attestation carried a commitment, so a document from this harness had no proceeding to be one
  # of. P07.S04 populates the token and P07.S05 relays it, so a real ceremony hop must now claim
  # one — and a check that only ever requires FALSE would report a green for the exact regression
  # that matters, a relay whose signatures stopped naming their ceremony.
  #
  # **`matched` is not required on the FIRST attestation of a relay, and working out which end was
  # exempt took reading `PredecessorOf` rather than reasoning about it.** `AcceptedPeer` names the
  # previous SIGNING roster entry (`l3.go:194`), and for the first signer that is `""` — they
  # accept nobody, because nobody signed before them. So attestation 0 of a relay names no peer
  # and can never cross-bind, while every later one must. Outside a ceremony the binding is
  # pairwise and mutual, so all of them must — which is why this is keyed on `wantproc`.
  python3 - "$WORK/atts.$transport.json" "$transport" "$want" "$wantproc" <<'PYATT' || exit 1
import json, sys
d = json.load(open(sys.argv[1]))
ats = d.get("attestations") or []
t, want, wantproc = sys.argv[2], int(sys.argv[3]), sys.argv[4] == "1"
if len(ats) != want:
    print(f"FAIL: [{t}] the attestations route reports {len(ats)} attestation(s) on a document "
          f"carrying {want} signature(s) — it reads the cached status now, and the cached status "
          f"is wrong or the route is reading the wrong document", file=sys.stderr)
    sys.exit(1)
for i, a in enumerate(ats):
    if not a.get("valid"):
        print(f"FAIL: [{t}] attestation {i} is not valid", file=sys.stderr); sys.exit(1)
    if not a.get("matched") and not (wantproc and i == 0):
        print(f"FAIL: [{t}] attestation {i} is not cross-bound. In a relay only the FIRST signer "
              f"is exempt — they accept nobody because nobody signed before them; every later "
              f"party accepts their predecessor, and crossBind runs on the same data whether the "
              f"status was cached or recomputed", file=sys.stderr); sys.exit(1)
    if wantproc and i == 0 and a.get("matched"):
        print(f"FAIL: [{t}] the FIRST signer's attestation cross-binds to somebody. They accept "
              f"nobody — PredecessorOf returns \"\" for the first signing roster entry — so a "
              f"match here means the attestation names a peer it should not have", file=sys.stderr)
        sys.exit(1)
    if bool(a.get("oneProceeding")) != wantproc:
        if wantproc:
            print(f"FAIL: [{t}] attestation {i} does NOT claim one proceeding, on a hop of a real "
                  f"ceremony — the signature has stopped carrying the roster commitment, so a "
                  f"verifier can no longer tell this document was produced by an agreed "
                  f"proceeding", file=sys.stderr)
        else:
            print(f"FAIL: [{t}] attestation {i} claims to be part of one proceeding, on a document "
                  f"whose signatures carry no ceremony commitment at all. That verdict means "
                  f"agreement with the document's RECORD, and there is none.", file=sys.stderr)
        sys.exit(1)
print(f"[{t}] the attestations route answers from the cached status: {len(ats)} valid, "
      f"cross-bound, proceeding claimed={wantproc}")
PYATT

  # ── P06.S06: the block the RESPONDER was shown is the block their key signed ──────────────
  #
  # **`/pending 317`, driven across a real hop.** `StampCommitment` overwrites six fields inside a
  # ceremony — the roster hash and its version, the recital, the position, the roster size and the
  # capacity — and until v1.117.339 it was called at both SIGNING points and at neither quote. So a
  # party read a block at their consent screen and their key signed a different one. Tier 1 compares
  # the two renderings line by line; this is the half that crosses two processes and a wire.
  #
  # **The evidence is the stamped fields on the signed attestation**, read back through
  # `/api/attestations` on the party who now holds the finished document — `position` and
  # `rosterSize` exist only if the stamp happened — **and the same position in the QUOTE's own
  # lines**. Either alone proves half of it: the signature stamped and the quote not is exactly the
  # shipped defect, and it is what a check of the signature alone would pass.
  # **Gated on `wantproc`, and the gate is the point.** Outside a ceremony there is no roster, so
  # `StampCommitment` returns before touching anything and the quote and the signature agree by
  # both being unstamped — which is correct, and is why the manual two-party run (`-n 2`, the
  # default) must not be graded here. Measured: this clause's first run failed on exactly that
  # case, reporting "nothing was stamped at all" about a co-sign that has nothing to stamp.
  if [ "$wantproc" = "1" ]; then
  python3 - "$WORK/quote.$transport.json" "$WORK/atts.$transport.json" "$transport" <<'PYQUOTE' || exit 1
import json, re, sys
qf, af, t = sys.argv[1], sys.argv[2], sys.argv[3]
try:
    q = json.load(open(qf))
except Exception as e:
    print(f"FAIL: [{t}] the responder never quoted, so this clause has nothing to compare: {e}",
          file=sys.stderr)
    sys.exit(1)
lines = q.get("lines") or []
if not lines:
    print(f"FAIL: [{t}] the quote returned no lines at all", file=sys.stderr); sys.exit(1)
if not q.get("when"):
    print(f"FAIL: [{t}] the quote pinned no time. The block a party consents to must be the block "
          f"that is signed, and without a pinned time the signature carries the moment the bytes "
          f"were signed rather than the moment they were asked.", file=sys.stderr)
    sys.exit(1)
d = json.load(open(af))
ats = d.get("attestations") or []
# **`rosterHash`, not `rosterSize`, and the difference is a measured fact about the wire.** The
# signed tag is `[NibRoster:<version>:<hash>]` — version and hash, nothing else. The POSITION is
# rendered into the visible block (`AppearanceLines`) and is not in the tag, because it is
# derivable from the roster and the signer's fingerprint and putting a derived value on the wire
# is a second source of truth. So the signature side proves the stamp with its hash and the quote
# side proves it with its position; asking either for the other's evidence fails on a run where
# everything is correct, which is what the first cut of this clause did.
stamped = [a for a in ats if a.get("rosterHash")]
if not stamped:
    print(f"FAIL: [{t}] no signature on the finished document carries a roster commitment, so "
          f"nothing was stamped at all and this clause cannot tell a fixed quote from a fixed "
          f"signature. attestations={ats}", file=sys.stderr)
    sys.exit(1)
# The quote must name a position too — that is the half the shipped defect got wrong.
if not any(re.search(r"Party\s+\d+\s+of\s+\d+", ln) for ln in lines):
    print(f"FAIL: [{t}] the signed attestation carries a roster commitment and the QUOTE names no "
          f"position: "
          f"{lines!r}. That is /pending 317 exactly — the party read one block and signed another.",
          file=sys.stderr)
    sys.exit(1)
print(f"[{t}] the responder's quoted block names its roster position and the signature carries "
      f"the roster commitment \u2014 the block shown is the block signed")
PYQUOTE
  else
    echo "[$transport] quote/signature agreement: not graded — no ceremony, so nothing to stamp"
  fi

  # ── The receiver's own durable copy, on disk (/pending 343) ──────────────────
  #
  # **No harness on any machine had ever inspected `~/nib/ceremonies/`.** Named search, before this
  # clause existed: `grep -rn 'nib/ceremonies\|ceremonies/' build/*.sh` returned nothing. So P08.S02's
  # property — a hop's contribution reaches DISK, on the machine that signed it, before it reaches
  # the wire — was observed at tier 1 and by nothing above it.
  #
  # It is asserted from the RECEIVER's filesystem rather than from any route, because a route is the
  # in-memory document answering a question about the file. `$out` is what that instance reports it
  # produced; the mirror must be those bytes.
  #
  # **Matched by CONTENT, not by counting directories.** The two transports run against the same
  # homes, so instance $ti holds one ceremony directory per transport run by design — a count would
  # be right on the first run and wrong on the second, which is the shape this file keeps refusing.
  if [ "$wantproc" = "1" ]; then
    python3 - "${HOMES[$((ti-1))]}/home/nib/ceremonies" "$out" "$transport" "$ti" "$WORK/pending.$transport.json" <<'PYMIRROR' || exit 1
import hashlib, json, os, sys
root, out, t, ti = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
pendingf = sys.argv[5] if len(sys.argv) > 5 else ""
want = open(out, "rb").read()
if not os.path.isdir(root):
    print(f"FAIL: [{t}] instance {ti} signed a ceremony hop and has no {root} at all. The only "
          f"durable copy of the document carrying its own signature does not exist, so a crash "
          f"or a restart loses it — which is what D24 and P08.S02 exist to prevent.",
          file=sys.stderr)
    sys.exit(1)
found = []
for d in sorted(os.listdir(root)):
    p = os.path.join(root, d, "document.pdf")
    if os.path.isfile(p):
        found.append((d, open(p, "rb").read()))
if not found:
    print(f"FAIL: [{t}] {root} exists and holds no document.pdf under any ceremony id "
          f"(subdirectories: {sorted(os.listdir(root))})", file=sys.stderr)
    sys.exit(1)
for d, b in found:
    if b != want:
        continue
    print(f"[{t}] instance {ti} kept its own copy: {d}/document.pdf, "
          f"{len(b)} bytes, identical to the document it produced")

    # ── /pending 379, both halves, on the ceremony this hop actually produced ──────────────
    #
    # **Graded HERE rather than in clauses of their own, because this loop is what identifies
    # the directory.** It matches by document CONTENT, so `d` is this hop's ceremony and not
    # whichever one the other transport left behind — and a second matcher would be a second
    # answer to a question this one has already settled.
    rec = os.path.join(root, d, "record.json")
    try:
        intent = (json.load(open(rec)) or {}).get("intent") or ""
    except Exception as e:
        print(f"FAIL: [{t}] instance {ti} mirrored this hop and its record.json will not read "
              f"({e}), so what the parties agreed to cannot be compared with what they were "
              f"shown.", file=sys.stderr)
        sys.exit(1)

    # HALF 1 — the recital the SERVER offered the signer is the record's own.
    #
    # This is the server half of P02's first exit clause. The client half — that the box
    # defaults to it — is tier 2's (`consentrecital.test.mjs`), and it cannot be observed from
    # here at all: this harness speaks raw HTTP and posts its own `intent`, so a client default
    # is not in the loop. Asserting the two halves where each is visible is the honest split;
    # asserting "the signature carries the recital" from a harness that types the intent itself
    # would grade its own input.
    recital = ""
    if pendingf:
        try:
            recital = ((json.load(open(pendingf)) or {}).get("pending") or {}).get("recital") or ""
        except Exception:
            recital = ""
    if not recital:
        print(f"FAIL: [{t}] instance {ti} was asked to sign a ceremony hop and the consent "
              f"request carried NO recital. The signer's agreement statement then defaults to a "
              f"sentence this app made up, and that is the string the signature carries "
              f"(P02.S01, D13).", file=sys.stderr)
        sys.exit(1)
    if recital != intent:
        print(f"FAIL: [{t}] instance {ti} was shown the recital {recital!r} and the record it "
              f"signed says {intent!r}. Two statements of one agreement, and the one with a "
              f"signature under it is not the one the party read.", file=sys.stderr)
        sys.exit(1)
    print(f"[{t}] instance {ti} was shown this ceremony's own recital ({recital!r}), which is "
          f"the record's")

    # HALF 2 — the spoken check left a note, and it says a human confirmed.
    #
    # P02's last exit clause. Every party on this relay answered a real gate (`watch_verify`
    # posts the confirmation), so `presented` and `confirmed` must BOTH be true here — an
    # absence is UNKNOWN by `ceremony.Verification`'s own doctrine, and on this run that
    # reading would be false.
    vf = os.path.join(root, d, "verification.json")
    if not os.path.isfile(vf):
        print(f"FAIL: [{t}] instance {ti} answered the spoken check and left no note in "
              f"{d}/verification.json. Absence means UNKNOWN, so afterwards this machine is "
              f"indistinguishable from one where the four words never appeared (P02.S04, D5).",
              file=sys.stderr)
        sys.exit(1)
    try:
        v = json.load(open(vf)) or {}
    except Exception as e:
        print(f"FAIL: [{t}] instance {ti}'s verification.json will not read: {e}",
              file=sys.stderr)
        sys.exit(1)
    if not v.get("presented") or not v.get("confirmed"):
        print(f"FAIL: [{t}] instance {ti} answered the spoken check and its note reads "
              f"presented={v.get('presented')!r} confirmed={v.get('confirmed')!r}. A party who "
              f"read the words and said they matched is recorded as one who did not.",
              file=sys.stderr)
        sys.exit(1)
    print(f"[{t}] instance {ti} recorded that it was shown the spoken check and confirmed it")
    sys.exit(0)
print(f"FAIL: [{t}] instance {ti} holds {len(found)} mirrored ceremony document(s) and NONE is "
      f"the {len(want)}-byte document this hop produced "
      f"(sha256 {hashlib.sha256(want).hexdigest()[:16]}); on disk: "
      + ", ".join(f"{d}={len(b)}B/{hashlib.sha256(b).hexdigest()[:16]}" for d, b in found)
      + ". The mirror is stale or belongs to another hop, so the durable record of this "
        "signature is not this signature.", file=sys.stderr)
sys.exit(1)
PYMIRROR
  fi

  # H25 — elapsed, PRINTED and never thresholded.
  #
  # A four-second run and a four-minute run both pass, and the second is one hop from
  # `sessionAcceptTimeout` (5 min), which every arm here is bounded by because no
  # invitation exists before P07.S02b. A threshold would be wrong for Z6's reason —
  # a loaded machine is not a defect — but a number nobody prints is a margin nobody
  # can see shrinking as N grows.
  local t1; t1="$(date +%s)"
  echo "[$transport] hop took $((t1 - t0))s (arm ceiling is $((5 * 60))s while arms are manual)"
  ELAPSED_TOTAL=$((ELAPSED_TOTAL + t1 - t0))
  WORDS="$words_a"
}

# ── P08.S05e: a ceremony DECLINED at hop 3, and the parties who signed are told ──────────────
#
# **Placed BELOW `ceremony()` rather than above it.** It used to sit between `ceremony()`'s doc
# block and `ceremony()` itself, so ~350 lines separated that prose from the function it
# describes and a reader arriving at it met this one instead — the misattached-doc shape P08.S05f
# found twice in Go and `/pending 352` counts eighteen of. Shell has no compiler to bind a
# comment, which makes placement the only thing that does.
#
# It CALLS `ceremony()` for the two hops that sign and hand-rolls only the hop that refuses.
# The hand-roll is not duplication left standing: `ceremony()` grades a COMPLETED hop — the
# signature count, the fetched document, the attestations route — and a declined hop produces
# none of those, so driving one through it would mean gating half its body on a flag. What the
# two genuinely share is the spoken check, and that lives in `assert_spoken_check` below,
# called by both.
# CONSENT_ANSWER is what `ceremony()`'s watcher posts to /api/session/respond.
#
# **It is acceptance and nothing overrides it, which is a narrower thing than it was written to be.**
# The first cut of P08.S05e added it as the hook by which `decline_round` would drive its refusal
# through `ceremony()` — and then hand-rolled the refusal anyway, leaving a parameterisation with
# one value and no second caller. It stays a variable because the sentence above is where the
# reason lives: `ceremony()` grades a hop that COMPLETES — the signature count, the fetched
# document, the attestations route — so answering "no" through it would gate half its body on a
# flag rather than reuse it.
CONSENT_ANSWER='{"accept":true,"intent":"I accept"}'


# ── P08.S03 / C04: a DECOY document carrying a real ceremony's record ────────────────────────
#
# The plan-review pin restated C04's decoy, and the restatement is what makes it drivable: *"the
# decoy is a different document carrying the same ceremony id — the substitution that does survive
# a restart — refused on the content match rather than on the id."*
#
# Every check the arrival gate ran before this slice passes for such a document. The record is the
# real one, so its convener signature verifies; the deadline is the real one; the roster hash is
# the real one. Only the bytes differ, and nothing looked at them. `DocHash` exists for exactly
# this — *"every party agrees to the same bytes"* — and had no reader on the signing path.
decoy_document() {
  local transport="quic"
  if [ "$N" -lt 2 ]; then
    echo "decoy: skipped — needs a convener and one signer"
    return 0
  fi
  echo "decoy: convening, then offering party 2 a DIFFERENT document carrying the same record…"
  local roster expires code inv daddr

  printf '# Lease agreement\n\nBoth parties agree to the terms above.\n' > "$WORK/decoy.orig.md"
  printf '# Lease agreement\n\nThe tenant agrees to pay double, and to waive every remedy.\n' > "$WORK/decoy.other.md"
  "$WORK/nib" office "$WORK/decoy.other.md" -o "$WORK/decoy.other.pdf" >/dev/null 2>&1 \
    || fail "decoy: could not build the substitute document"

  roster="$(python3 -c "
import json
print(json.dumps({'fingerprint':'${FPS[0]}','label':'p1','signs':False})+','+
      json.dumps({'fingerprint':'${FPS[1]}','label':'p2','signs':True}))")"
  expires="$(python3 -c "
import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=6)).strftime('%Y-%m-%dT%H:%M:%SZ'))")"
  python3 - "${URLS[0]}" "${CSRFS[0]}" <<'PYCLOSE' || exit 1
import json, sys, urllib.request
base, csrf = sys.argv[1], sys.argv[2]
d = json.load(urllib.request.urlopen(urllib.request.Request(base + "/api/docs", headers={"X-CSRF-Token": csrf}))).get("docs") or []
if d:
    req = urllib.request.Request(base + "/api/close", method="POST",
                                 data=json.dumps({"id": d[0]["id"]}).encode(),
                                 headers={"Content-Type": "application/json", "X-CSRF-Token": csrf,
                                          "X-Nib-Doc": d[0]["id"]})
    urllib.request.urlopen(req).read()
PYCLOSE
  code="$(curl -sS -X POST "${URLS[0]}/api/open" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" -d "{\"path\":\"$WORK/doc.pdf\"}" -o /dev/null -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decoy: the convener could not open the document (HTTP $code)"
  code="$(curl -sS -X POST "${URLS[0]}/api/ceremony/convene" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" \
    -d "{\"roster\":[$roster],\"intent\":\"We agree\",\"expires\":\"$expires\",\"convenerSigns\":false}" \
    -o "$WORK/decoy.convene.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decoy: convene failed (HTTP $code): $(head -c 300 "$WORK/decoy.convene.json")"
  inv="$(python3 -c "
import json
d=json.load(open('$WORK/decoy.convene.json'))
print(next(x['invitation'] for x in d['invites'] if x['fingerprint'].lower()=='${FPS[1]}'.lower()))")"
  code="$(curl -sS -X POST "${URLS[1]}/api/ceremony/accept" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[1]}" -d "$(python3 -c "import json;print(json.dumps({'invitation':'$inv'}))")" \
    -o /dev/null -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decoy: instance 2 could not accept (HTTP $code)"

  # The convened document, and the DECOY: the substitute carrying this ceremony's real record.
  # `nib ceremony graft` is not a thing and must not become one — the decoy is built the way an
  # attacker would, by lifting the record attachment off the genuine article.
  # **`doc`, not `document`, and the assertion is what stops that mattering silently.** All four
  # readers of this field in this file had it wrong: `conveneResponse.Doc` is `json:"doc"`, so the
  # id was always "" and `GET /api/pdf?doc=` fell through to `docFor`'s compatibility default —
  # whatever document that instance happens to have active. It fetched the right bytes only
  # because `commitBarrier` makes the convened document active, which is the UNPINNED path ADR-004
  # exists to refuse, working by coincidence.
  local realdoc; realdoc="$(python3 -c "import json;print(json.load(open('$WORK/decoy.convene.json')).get('doc',{}).get('id',''))")"
  [ -n "$realdoc" ] \
    || fail "decoy: convene returned no document id — a blank one makes /api/pdf serve whatever is
      active instead, which is the unpinned fallback and would fetch the right bytes by accident"
  curl -fsS "${URLS[0]}/api/pdf?doc=$realdoc" -o "$WORK/decoy.real.pdf" \
    || fail "decoy: could not fetch the convened document"
  "$WORK/nib" attachments "$WORK/decoy.real.pdf" --extract nib-ceremony.json -o "$WORK/decoy.record.json" >/dev/null 2>&1 \
    || fail "decoy: could not lift the ceremony record out of the convened document"
  [ -s "$WORK/decoy.record.json" ] || fail "decoy: the extracted record is empty"
  # Through `build/graftrecord.go`, not `nib attachments --add`: that door refuses the record's name
  # (/pending 822), rightly, and an attacker does not ask it.
  go run build/graftrecord.go "$WORK/decoy.other.pdf" "$WORK/decoy.record.json" "$WORK/decoy.pdf" >"$WORK/decoy.graft.log" 2>&1 \
    || fail "decoy: could not attach the record to the substitute document ($(tail -n 1 "$WORK/decoy.graft.log"))"
  # STIMULUS: the decoy really is a DIFFERENT document carrying the SAME record. Without both
  # halves the refusal below could be about a malformed file rather than about a substitution.
  cmp -s "$WORK/decoy.real.pdf" "$WORK/decoy.pdf" \
    && fail "decoy: the substitute is byte-identical to the genuine document, so nothing was substituted"
  "$WORK/nib" attachments "$WORK/decoy.pdf" --extract nib-ceremony.json -o "$WORK/decoy.check.json" >/dev/null 2>&1 \
    || fail "decoy: the substitute carries no ceremony record, so the gate would refuse it for the wrong reason"
  cmp -s "$WORK/decoy.record.json" "$WORK/decoy.check.json" \
    || fail "decoy: the substitute's record is not the genuine one, so a refusal says nothing about C04"

  code="$(curl -sS -X POST "${URLS[1]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[1]}" \
    -d "{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"$inv\"}" \
    -o "$WORK/decoy.arm.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decoy: instance 2 could not arm (HTTP $code)"
  daddr="$(python3 -c "import json;print(json.load(open('$WORK/decoy.arm.json')).get('address',''))")"

  rm -f "$WORK/decoy.words_a" "$WORK/decoy.words_b" "$WORK/decoy.gate"
  watch_verify "${URLS[0]}" "${CSRFS[0]}" "$WORK/decoy.words_a" &
  local d1=$!
  watch_verify "${URLS[1]}" "${CSRFS[1]}" "$WORK/decoy.words_b" &
  local d2=$!
  # Records rather than answers. A consent gate here means the party was ASKED to sign the
  # substitute, which is the outcome C04 forbids — answering it would let the run complete and
  # hide the defect behind a signature.
  ( for _ in $(seq 1 120); do
      if [ -n "$(curl -fsS "${URLS[1]}/api/session/status" 2>/dev/null | jget pending.fingerprint)" ]; then
        : > "$WORK/decoy.gate"; exit 0
      fi
      sleep 0.25
    done ) &
  local d3=$!

  code="$(curl -sS -X POST "${URLS[0]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[0]}" \
    -F "pdf=@$WORK/decoy.pdf" \
    -F "params={\"fingerprint\":\"${FPS[1]}\",\"intent\":\"hop 1\"}" \
    -F "address=$CEREMONY_HOST:${daddr##*:}" -F "transport=$transport" -F "invitation=$inv" \
    -o "$WORK/decoy.hop.json" -w '%{http_code}')"
  wait "$d1" 2>/dev/null; wait "$d2" 2>/dev/null; kill "$d3" 2>/dev/null; wait "$d3" 2>/dev/null

  # **What this measures, stated because it is narrower than it looks.** `handleSessionInitiate`
  # runs `checkArrival` on the SENDER's own machine before it dials, so on the green path the 409
  # comes from instance 1 and instance 2 is never contacted. This clause therefore drives the
  # sender's copy of the gate; the RECEIVING copy is reached only by a sender that skipped its
  # own, which is the attacker and needs a modified binary this harness will not build.
  #
  # The gate assertion below is still load-bearing and not vacuous: the two copies are one
  # function, so removing the check removes it from both, the dial proceeds, and party 2 IS asked.
  # Probed exactly that way — it is the first thing that fires.
  [ ! -f "$WORK/decoy.gate" ] \
    || fail "decoy: party 2 was ASKED TO SIGN a different document carrying this ceremony's record.
      The record is genuine, so its convener signature verifies, the deadline is real and the roster
      hash matches — every check the gate runs except the one over the BYTES. C04's identity pin is
      what this breaks, and DocHash is what refuses it."
  [ "$code" != "200" ] \
    || fail "decoy: hop 1 SUCCEEDED over a substituted document (HTTP 200)."
  case "$(head -c 400 "$WORK/decoy.hop.json")" in
    *"not the same document"*) : ;;
    *) fail "decoy: the substitute was refused as $(head -c 200 "$WORK/decoy.hop.json"), which does not
      say the BYTES are wrong. A user reading that cannot tell a substituted document from a stale
      invitation, and the two want opposite actions." ;;
  esac
  # **Disarm before returning.** `interrupted_hop` does the same and for the same reason: under
  # `--lan` the off-link counter is read after every clause, and an arm left open goes on
  # publishing into the window that reading covers.
  curl -sS -X POST "${URLS[1]}/api/session/disarm" -H "X-CSRF-Token: ${CSRFS[1]}" -o /dev/null || true
  echo "decoy: a different document carrying this ceremony's record was refused on its bytes (C04)"
}

# ── P08 C01: a hop INTERRUPTED after its signature exists, and what it must not do ───────────
#
# **The criterion is D24's and its driver did not exist**, which is `/pending 323`(d): *"a hop
# interrupted after its signature exists re-delivers on resumption and never re-signs; the
# finished document carries exactly one block per signer."* P08.S02 built the mechanism and its
# marker says only the driver was left — *"it needs a fault seam this repo has deliberately
# refused in the product."*
#
# **It needs no fault seam, and that claim is what kept this unbuilt for two phases.** The window
# is externally observable and externally widenable:
#
#   * `coSignExchange` calls `rd.Store` — which writes the mirror DURABLY — and returns; its
#     caller writes the frame afterwards (`internal/p2p/session.go:1105`, then `:420`). So the
#     window is the whole document transfer, and its opening is announced on disk by the party.
#   * A kill is a `kill`. Nothing in the product has to cooperate and nothing has to be built to
#     make it fail, which is what a "fault seam" would have meant.
#   * The window's WIDTH is a function of the document, so this clause makes a large one. On the
#     stock 7 KB fixture the frame write is microseconds and the race is unwinnable; at a few MB
#     it is tens of milliseconds, which a polling kill hits.
#
# `Cached`'s own doc already names this clause as its reason — *"A party killed after signing and
# restarted has its contribution on disk … which is what D24 forbids and what C01 counts on the
# artifact."* That sentence was true and unobserved.
interrupted_hop() {
  local transport="quic"
  if [ "$N" -lt 2 ]; then
    echo "interrupt: skipped — needs a convener and one signer"
    return 0
  fi
  echo "interrupt: convening a 2-party ceremony over a LARGE document, to be killed mid-frame…"

  # **A large fixture, because the window IS the transfer.** Built by the product from Markdown
  # like every other fixture here, so it stays readable in review rather than being a blob.
  #
  # 12,000 clauses of five sentences: 11.1 MB of Markdown, 3.8 MB of PDF in 2m22s, measured. The source must
  # stay under the import door's text cap (`importTextBytes`, 20 MiB, ADR-188): 20,000 clauses of six came to
  # 22.1 MB and `nib office` refused it. 1,200 clauses came out at 294 KB, because prose in a PDF compresses
  # well, and at that size the frame write was too fast for the kill to land inside it. The floor below is what
  # turns a fixture that quietly shrank back into a red rather than a clause that drives nothing.
  python3 -c "
out = open('$WORK/big.md', 'w')
out.write('# Master services agreement\n\n')
for i in range(12000):
    out.write('## Clause %d\n\n' % i)
    out.write(('The parties agree to the terms set out in this clause, which is numbered %d and '
               'exists so that this document is large enough for its transfer to take a '
               'measurable amount of time. ' % i) * 5)
    out.write('\n\n')
out.close()
"
  "$WORK/nib" office "$WORK/big.md" -o "$WORK/big.pdf" >/dev/null 2>&1 \
    || fail "interrupt: could not build the large fixture PDF"
  local bigsz; bigsz="$(stat -c %s "$WORK/big.pdf")"
  # STIMULUS: the fixture really is large. At the stock size the kill cannot land inside the
  # window at all, and this clause would report a pass having driven nothing.
  [ "$bigsz" -ge 3000000 ] \
    || fail "interrupt: the fixture is only $bigsz bytes — the frame write is then too fast for the
      kill to land inside it, and every assertion below would be about a hop that completed"
  echo "interrupt: fixture is $bigsz bytes"

  local roster expires code icid inv iaddr docid mirror
  roster="$(python3 -c "
import json
print(json.dumps({'fingerprint':'${FPS[0]}','label':'p1','signs':False})+','+
      json.dumps({'fingerprint':'${FPS[1]}','label':'p2','signs':True}))")"
  expires="$(python3 -c "
import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=6)).strftime('%Y-%m-%dT%H:%M:%SZ'))")"
  python3 - "${URLS[0]}" "${CSRFS[0]}" <<'PYCLOSE' || exit 1
import json, sys, urllib.request
base, csrf = sys.argv[1], sys.argv[2]
d = json.load(urllib.request.urlopen(urllib.request.Request(base + "/api/docs", headers={"X-CSRF-Token": csrf}))).get("docs") or []
if d:
    req = urllib.request.Request(base + "/api/close", method="POST",
                                 data=json.dumps({"id": d[0]["id"]}).encode(),
                                 headers={"Content-Type": "application/json", "X-CSRF-Token": csrf,
                                          "X-Nib-Doc": d[0]["id"]})
    urllib.request.urlopen(req).read()
PYCLOSE
  code="$(curl -sS -X POST "${URLS[0]}/api/open" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" -d "{\"path\":\"$WORK/big.pdf\"}" -o /dev/null -w '%{http_code}')"
  [ "$code" = "200" ] || fail "interrupt: the convener could not open the large document (HTTP $code)"
  code="$(curl -sS -X POST "${URLS[0]}/api/ceremony/convene" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" \
    -d "{\"roster\":[$roster],\"intent\":\"We agree\",\"expires\":\"$expires\",\"convenerSigns\":false}" \
    -o "$WORK/int.convene.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "interrupt: convene failed (HTTP $code): $(head -c 300 "$WORK/int.convene.json")"
  icid="$(python3 -c "import json;print(json.load(open('$WORK/int.convene.json'))['ceremony'])")"
  inv="$(python3 -c "
import json
d=json.load(open('$WORK/int.convene.json'))
print(next(x['invitation'] for x in d['invites'] if x['fingerprint'].lower()=='${FPS[1]}'.lower()))")"
  code="$(curl -sS -X POST "${URLS[1]}/api/ceremony/accept" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[1]}" -d "$(python3 -c "import json;print(json.dumps({'invitation':'$inv'}))")" \
    -o /dev/null -w '%{http_code}')"
  [ "$code" = "200" ] || fail "interrupt: instance 2 could not accept (HTTP $code)"

  docid="$(python3 -c "import json;print(json.load(open('$WORK/int.convene.json')).get('doc',{}).get('id',''))")"
  curl -fsS "${URLS[0]}/api/pdf?doc=$docid" -o "$WORK/int.hop0.pdf" \
    || fail "interrupt: could not fetch the convened document"
  # **The COMMIT POINT, which is `record.json` and not `document.pdf`.** `WriteMirror` writes the
  # document first and the record last, and says why in as many words: *"the record is the last
  # thing to land, so a torn write leaves a directory with no record, which ReadMirror reports as
  # an ordinary miss."* The first cut of this clause killed on `document.pdf` appearing — one file
  # BEFORE the commit — and the resumed party then re-signed. That looked like C01 being violated
  # and was the probe firing too early: an uncommitted contribution is one the design says to
  # re-sign. "After its signature exists" means after the mirror commits it.
  mirror="${HOMES[1]}/home/nib/ceremonies/$icid/record.json"
  local mirrordoc="${HOMES[1]}/home/nib/ceremonies/$icid/document.pdf"
  rm -f "$mirror" "$mirrordoc"

  # ── Attempt 1: sign, then die between the durable write and the frame ──────────────────────
  code="$(curl -sS -X POST "${URLS[1]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[1]}" \
    -d "{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"$inv\"}" \
    -o "$WORK/int.arm.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "interrupt: instance 2 could not arm (HTTP $code)"
  iaddr="$(python3 -c "import json;print(json.load(open('$WORK/int.arm.json')).get('address',''))")"

  rm -f "$WORK/int.words_a" "$WORK/int.words_b" "$WORK/int.gate1" "$WORK/int.gate2"
  watch_verify "${URLS[0]}" "${CSRFS[0]}" "$WORK/int.words_a" &
  local w1=$!
  watch_verify "${URLS[1]}" "${CSRFS[1]}" "$WORK/int.words_b" &
  local w2=$!
  ( for _ in $(seq 1 480); do
      pid="$(curl -fsS "${URLS[1]}/api/session/status" 2>/dev/null | jget pending.id)"
      if [ -n "$pid" ]; then
        : > "$WORK/int.gate1"
        curl -fsS -X POST "${URLS[1]}/api/session/respond" -H 'Content-Type: application/json' \
          -H "X-CSRF-Token: ${CSRFS[1]}" -d "{\"id\":\"$pid\",\"accept\":true,\"intent\":\"I accept\"}" >/dev/null 2>&1
        exit 0
      fi
      sleep 0.25
    done ) &
  local wc=$!
  # **The killer.** It watches for the party's own announcement that the durable write has
  # landed — the mirror document appearing — and kills that instant. No product cooperation, and
  # a tight loop because the window is a transfer, not a timer.
  # **BOUNDED, because an unbounded wait here hangs the whole run.** The first cut looped
  # `while [ ! -s "$mirror" ]` with no ceiling, so when the hop failed before committing anything —
  # measured: a spoken-check timeout, after the content anchor added seconds to each side (4.7-10 s
  # at 3.6-6.8 MB, measured 2026-10-12 under load) — the
  # killer span forever and `wait` never returned. A harness that can hang is worse than one that
  # fails: the assertions below say exactly what did not happen, and they cannot run until this
  # returns. 120 s at 2 ms, which is far past any honest commit on this fixture.
  ( for _ in $(seq 1 60000); do
      [ -s "$mirror" ] && { kill -9 "${PIDS[1]}" 2>/dev/null; exit 0; }
      sleep 0.002
    done ) &
  local wk=$!

  code="$(curl -sS -X POST "${URLS[0]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[0]}" \
    -F "pdf=@$WORK/int.hop0.pdf" \
    -F "params={\"fingerprint\":\"${FPS[1]}\",\"intent\":\"hop 1\"}" \
    -F "address=$CEREMONY_HOST:${iaddr##*:}" -F "transport=$transport" -F "invitation=$inv" \
    -o "$WORK/int.hop1.json" -w '%{http_code}')"
  wait "$w1" 2>/dev/null; wait "$w2" 2>/dev/null; wait "$wc" 2>/dev/null; wait "$wk" 2>/dev/null

  # STIMULUS, and it is the whole clause: the party really signed, and really died before the
  # initiator had the result. Either half missing means this drove something else entirely.
  [ -f "$WORK/int.gate1" ] \
    || fail "interrupt: the signing party was never shown a consent gate, so it never signed and
      there is no signature for the kill to have interrupted"
  [ -s "$mirror" ] && [ -s "$mirrordoc" ] \
    || fail "interrupt: the party's contribution was not COMMITTED to the mirror, so the kill
      landed before the record — the commit point — rather than inside the window between it and
      the frame. An uncommitted contribution is one the design says to re-sign."
  [ "$code" != "200" ] \
    || fail "interrupt: hop 1 SUCCEEDED (HTTP 200) — the kill landed after the frame had gone, so
      nothing was interrupted and every assertion below would be about a completed hop. The window
      is the transfer; a larger fixture widens it."
  echo "interrupt: the party signed, persisted, and died before the frame (initiate returned $code)"

  cp "$mirrordoc" "$WORK/int.snapshot.pdf" || fail "interrupt: could not snapshot the stored contribution"

  # ── Attempt 2: it comes back, and must NOT sign again ──────────────────────────────────────
  restart 2 || fail "interrupt: instance 2 did not come back"
  code="$(curl -sS -X POST "${URLS[1]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[1]}" \
    -d "{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"ceremony\":\"$icid\"}" \
    -o "$WORK/int.arm2.json" -w '%{http_code}')"
  [ "$code" = "200" ] \
    || fail "interrupt: instance 2 could not re-arm from its STORED invitation (HTTP $code): $(head -c 300 "$WORK/int.arm2.json").
      P08.S01 is what makes a restarted party able to rejoin without being handed the invitation again."
  iaddr="$(python3 -c "import json;print(json.load(open('$WORK/int.arm2.json')).get('address',''))")"

  rm -f "$WORK/int.words_c" "$WORK/int.words_d"
  watch_verify "${URLS[0]}" "${CSRFS[0]}" "$WORK/int.words_c" &
  local w3=$!
  watch_verify "${URLS[1]}" "${CSRFS[1]}" "$WORK/int.words_d" &
  local w4=$!
  # A watcher that RECORDS rather than answers: a consent gate on the resumption means the party
  # is signing a second time, which is what C01 forbids. It must not answer it — answering would
  # let the run complete and hide the defect behind a green hop.
  ( for _ in $(seq 1 120); do
      if [ -n "$(curl -fsS "${URLS[1]}/api/session/status" 2>/dev/null | jget pending.fingerprint)" ]; then
        : > "$WORK/int.gate2"; exit 0
      fi
      sleep 0.25
    done ) &
  local wc2=$!

  # **The CONVENER names the invitation on both attempts, and the party names the ceremony.**
  # They are not interchangeable: a party stores the invitation it accepted (P08.S01) and can
  # re-arm from the ceremony id alone, while the convener holds no invitation for its OWN ceremony
  # — it ISSUES them, per-party, which is what P08.S05g's round discovered. Passing `ceremony=` here
  # was this clause's first cut, and it did not fail cleanly: the ceremony did not resolve, so
  # `carries()` was false, and the NON-SIGNING convener silently applied its own signature. The far
  # end then refused with a prefix mismatch naming a signer nobody expected. See /pending 356.
  code="$(curl -sS -X POST "${URLS[0]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[0]}" \
    -F "pdf=@$WORK/int.hop0.pdf" \
    -F "params={\"fingerprint\":\"${FPS[1]}\",\"intent\":\"hop 1\"}" \
    -F "address=$CEREMONY_HOST:${iaddr##*:}" -F "transport=$transport" -F "invitation=$inv" \
    -o "$WORK/int.hop1b.json" -w '%{http_code}')"
  wait "$w3" 2>/dev/null; wait "$w4" 2>/dev/null; kill "$wc2" 2>/dev/null; wait "$wc2" 2>/dev/null

  # **The gate check comes FIRST, and the order is the diagnosis.** A party that re-signs shows a
  # consent gate this watcher deliberately does not answer, so the initiate then waits out
  # `sessionConsentTimeout` and returns a timeout — and checking the code first would report five
  # minutes of silence rather than the second signature that caused it. Measured: with the disk
  # read-through removed, the code check named a consent timeout and said nothing about why.
  [ ! -f "$WORK/int.gate2" ] \
    || fail "interrupt: the resumed hop asked the party to sign AGAIN. Its contribution was already
      committed to the mirror, so this is a SECOND signature from one identity — D24 forbids it and
      C01 counts it on the artifact. Cached's read-through is what should have returned before
      Confirm, and this clause is what says whether it did."
  [ "$code" = "200" ] \
    || fail "interrupt: the resumed hop returned HTTP $code: $(head -c 300 "$WORK/int.hop1b.json").
      The party holds its signature on disk; a resumption that cannot complete means the
      re-delivery read-through did not fire."

  # And the artifact carries THAT signature, byte for byte — not a fresh one that happens to
  # verify. A re-signature produces a different document that passes every count.
  local fdoc
  fdoc="$(curl -fsS "${URLS[0]}/api/docs" | jget activeId)"
  curl -fsS "${URLS[0]}/api/pdf?doc=$fdoc" -o "$WORK/int.finished.pdf" \
    || fail "interrupt: could not fetch the finished document"
  cmp -s "$WORK/int.snapshot.pdf" "$WORK/int.finished.pdf" \
    || fail "interrupt: the finished document is NOT byte-identical to the contribution the party
      had already stored before it died. It re-signed, and the artifact carries the new signature —
      which counts correctly and is a different document, which is why the criterion asks for bytes."
  # **And the arm is still up (/pending 334).** A party that answered from its STORED contribution
  # has `hasSigned()` false — a restart empties the in-memory cache by design — and both
  # clean-completion branches used to read that alone and return, so the arm tore down at the
  # moment it succeeded. The re-delivery window exists for a SECOND lost writeback, which would
  # then have met a closed listener. This is the end-to-end half of `servedReDelivery`.
  # **Driven as a SECOND re-delivery, not read off `armed`.** The first cut asserted
  # `status.armed`, and that is vacuous here: this party also holds a DELIVERY arm (S05g arms one
  # when a hop is mirrored), so `armed` is true whether or not the interactive window survived.
  # Probed — removing the fix left that assertion green. What the window is FOR is a second lost
  # writeback, so the clause drives one: the same hop, a third time, at the same address.
  rm -f "$WORK/int.words_e" "$WORK/int.words_f"
  watch_verify "${URLS[0]}" "${CSRFS[0]}" "$WORK/int.words_e" &
  local w5=$!
  watch_verify "${URLS[1]}" "${CSRFS[1]}" "$WORK/int.words_f" &
  local w6=$!
  code="$(curl -sS -X POST "${URLS[0]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[0]}" \
    -F "pdf=@$WORK/int.hop0.pdf" \
    -F "params={\"fingerprint\":\"${FPS[1]}\",\"intent\":\"hop 1\"}" \
    -F "address=$CEREMONY_HOST:${iaddr##*:}" -F "transport=$transport" -F "invitation=$inv" \
    -o "$WORK/int.hop1c.json" -w '%{http_code}')"
  wait "$w5" 2>/dev/null; wait "$w6" 2>/dev/null
  [ "$code" = "200" ] \
    || fail "interrupt: a SECOND re-delivery to the resumed party returned HTTP $code: $(head -c 200 "$WORK/int.hop1c.json").
      The party disarmed the moment its first re-delivery succeeded — it answered from disk, so
      hasSigned() is false across the restart by design, and a branch reading that alone closes the
      window. That window exists for exactly this second lost writeback. /pending 334."
  # **Disarm, because this clause's own success leaves an arm open.** /pending 334's fix keeps the
  # window up after a disk-served re-delivery — which is the point, and is asserted two lines
  # above — so without this the next clause's `/api/session/arm` gets a 409 from a slot this one
  # deliberately left full. Found by running them in sequence.
  curl -sS -X POST "${URLS[1]}/api/session/disarm" -H "X-CSRF-Token: ${CSRFS[1]}" -o /dev/null || true
  echo "interrupt: the hop resumed from disk, the party did not sign twice, the artifact is the"
  echo "           contribution it had stored before the kill byte for byte (C01), and the arm is"
  echo "           still open for a re-delivery (/pending 334)"
}

# ── P08.S05e: a ceremony DECLINED at hop 3, and the parties who signed are told ──────────────
#
# C06's telling half. Everything above drives ceremonies that COMPLETE; this is the only sequence
# in the tree that produces an end state, because an end state comes from a person refusing and no
# other input to this system makes one.
#
# **A fresh ceremony, not the relay's.** The relay's is complete, and a completed proceeding cannot
# be declined — so this convenes its own, signs two hops, and refuses the third. The parties who
# signed at hops 1 and 2 are then owed the four things C06 names, and the assertion is that they
# were TOLD: the telling lands on their sticky notice, which is the only channel a delivery arm has.
decline_round() {
  local transport="quic"
  # Per call, not global: nothing calls this twice today, and a second call inheriting the first's
  # invitations and addresses would arm against a ceremony that had ended.
  local -A DINV=() DADDR=()
  # **It drives FOUR parties and says so, rather than indexing off the end of the roster.** Its
  # shape is fixed by the criterion — hops 1 and 2 sign, hop 3 refuses, and the two who signed are
  # the ones owed the telling — so it reads `URLS[3]`/`FPS[3]` directly. At N=3 that index is
  # unbound and `set -u` aborts the whole run with a bash error instead of a sentence; at N=9 the
  # five parties who never armed are still roster parties, and the round dials each for the full
  # 300 s connect deadline before failing on a count. Both are refusals this states rather than
  # discovers.
  if [ "$N" -lt 4 ]; then
    echo "decline: skipped — it drives exactly four parties and this run has $N (C06's telling half needs two signers, a refuser and a convener)"
    return 0
  fi
  echo "decline: convening a 4-party decline inside this $N-instance run…"
  local roster expires code dcid inv i
  # The first FOUR instances only. At N>4 the rest are not on this ceremony's roster at all, so
  # the round has nobody extra to walk and no 300 s leg to spend on a party that never armed.
  roster="$(python3 -c "
import json,sys
fps=sys.argv[1:5]
print(','.join(json.dumps({'fingerprint':f,'label':'p%d'%(n+1),'signs':n>0}) for n,f in enumerate(fps)))" "${FPS[@]}")"
  expires="$(python3 -c "
import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=6)).strftime('%Y-%m-%dT%H:%M:%SZ'))")"
  # **Close what the relays left open first.** The convener accumulates a document per hop per
  # transport plus the delivery rounds', and ADR-005's cap is 8 — the harness's own relay comment
  # records hitting it at N=4. This runs after two full relays, so it is over the cap by
  # construction rather than by accident.
  # **`/api/close` is a CLOSE ALL**, and this loop used to close per document and swallow what
  # came back. `handleClose` calls `setDoc(nil)`, which clears the whole registry — its own doc
  # says so and says P06 owns per-document close — so the second call in a loop legitimately 409s
  # with "that document is no longer open". A per-call check therefore fails on correct behaviour;
  # what is worth grading is the OUTCOME, which is what the cap cares about.
  python3 - "${URLS[0]}" "${CSRFS[0]}" <<'PYCLOSE' || exit 1
import json, sys, urllib.request
base, csrf = sys.argv[1], sys.argv[2]

def docs():
    return json.load(urllib.request.urlopen(urllib.request.Request(base + "/api/docs", headers={"X-CSRF-Token": csrf}))).get("docs") or []

open_docs = docs()
if open_docs:
    d = open_docs[0]
    req = urllib.request.Request(base + "/api/close", method="POST",
                                 data=json.dumps({"id": d["id"]}).encode(),
                                 headers={"Content-Type": "application/json", "X-CSRF-Token": csrf,
                                          "X-Nib-Doc": d["id"]})
    try:
        urllib.request.urlopen(req).read()
    except Exception as e:
        print("FAIL: decline: /api/close was refused (%s), so the convener is still holding "
              "documents against ADR-005's cap of 8 and the open below will 409 about "
              "something else" % e, file=sys.stderr)
        sys.exit(1)
left = docs()
if left:
    print("FAIL: decline: %d document(s) are still open after a close that clears the whole "
          "registry — the convener accumulated one per hop per transport plus the delivery "
          "rounds', and ADR-005 refuses the ninth" % len(left), file=sys.stderr)
    sys.exit(1)
print("decline: closed %d document(s) the relays left open" % len(open_docs))
PYCLOSE
  code="$(curl -sS -X POST "${URLS[0]}/api/open" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" -d "{\"path\":\"$WORK/doc.pdf\"}" \
    -o "$WORK/decline.open.json" -w '%{http_code}')"
  [ "$code" = "200" ] \
    || fail "decline: the convener could not open a document to convene over (HTTP $code): $(head -c 300 "$WORK/decline.open.json")"
  code="$(curl -sS -X POST "${URLS[0]}/api/ceremony/convene" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" \
    -d "{\"roster\":[$roster],\"intent\":\"We agree\",\"expires\":\"$expires\",\"convenerSigns\":false}" \
    -o "$WORK/decline.convene.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decline: convene failed (HTTP $code): $(head -c 300 "$WORK/decline.convene.json")"
  dcid="$(python3 -c "import json;print(json.load(open('$WORK/decline.convene.json'))['ceremony'])")"
  [ -n "$dcid" ] || fail "decline: convene returned no ceremony id"

  for i in 2 3 4; do
    inv="$(python3 -c "
import json
d=json.load(open('$WORK/decline.convene.json'))
print(next(x['invitation'] for x in d['invites'] if x['fingerprint'].lower()=='${FPS[$((i-1))]}'.lower()))")"
    [ -n "$inv" ] || fail "decline: no invitation for instance $i"
    DINV[$i]="$inv"
    code="$(curl -sS -X POST "${URLS[$((i-1))]}/api/ceremony/accept" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" -d "$(python3 -c "import json;print(json.dumps({'invitation':'$inv'}))")" \
      -o /dev/null -w '%{http_code}')"
    [ "$code" = "200" ] || fail "decline: instance $i could not accept (HTTP $code)"
  done

  # Hops 1 and 2 SIGN. Their parties are the ones the telling is owed to.
  local docid prev
  docid="$(python3 -c "import json;print(json.load(open('$WORK/decline.convene.json')).get('doc',{}).get('id',''))")"
  curl -fsS "${URLS[0]}/api/pdf?doc=$docid" -o "$WORK/decline.hop0.pdf" \
    || fail "decline: could not fetch the convened document"
  prev="$WORK/decline.hop0.pdf"
  for i in 2 3; do
    code="$(curl -sS -X POST "${URLS[$((i-1))]}/api/session/arm" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" \
      -d "{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"${DINV[$i]}\"}" \
      -o "$WORK/decline.arm.$i.json" -w '%{http_code}')"
    [ "$code" = "200" ] || fail "decline: instance $i could not arm (HTTP $code)"
    DADDR[$i]="$(python3 -c "import json;print(json.load(open('$WORK/decline.arm.$i.json')).get('address',''))")"
    # want = the HOP number: the convener does not sign, so hop k carries exactly k signatures.
    ceremony "$transport" "${DADDR[$i]##*:}" "$WORK/decline.hop$((i-1)).pdf" 1 "$i" "$prev" "$((i-1))" 1 "${DINV[$i]}" "${DADDR[$i]}"
    prev="$WORK/decline.hop$((i-1)).pdf"
  done
  echo "decline: hops 1 and 2 signed; party 4 will now refuse"

  # Hop 3 REFUSES. Driven with the same watcher the successful hops use, answering the other way —
  # so the refusal is a person saying no through the real consent route, not an injected error.
  code="$(curl -sS -X POST "${URLS[3]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[3]}" \
    -d "{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"${DINV[4]}\"}" \
    -o "$WORK/decline.arm.4.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decline: instance 4 could not arm (HTTP $code)"
  DADDR[4]="$(python3 -c "import json;print(json.load(open('$WORK/decline.arm.4.json')).get('address',''))")"

  # **The spoken check comes BEFORE the consent gate, so a decline that is never asked for is
  # never given.** Both ends block on the words — the convener inside its own `/initiate` request
  # and party 4 inside its session goroutine — exactly as `ceremony()` describes, so the
  # confirmations have to arrive on separate requests from watchers started here. Measured
  # 2026-09-02: without them the hop sat until `ErrVerificationTimedOut` fired and `/initiate`
  # answered 409 for THAT, which the code-only assertion below used to accept as the refusal.
  rm -f "$WORK/decline.words_a" "$WORK/decline.words_4"
  watch_verify "${URLS[0]}" "${CSRFS[0]}" "$WORK/decline.words_a" &
  local dva=$!
  watch_verify "${URLS[3]}" "${CSRFS[3]}" "$WORK/decline.words_4" &
  local dv4=$!
  (
    for _ in $(seq 1 240); do
      pid="$(curl -fsS "${URLS[3]}/api/session/status" 2>/dev/null | jget pending.id)"
      if [ -n "$pid" ]; then
        curl -fsS -X POST "${URLS[3]}/api/session/respond" -H 'Content-Type: application/json' \
          -H "X-CSRF-Token: ${CSRFS[3]}" -d "{\"id\":\"$pid\",\"accept\":false}" >/dev/null 2>&1
        exit 0
      fi
      sleep 0.25
    done
  ) &
  local dw=$!
  code="$(curl -sS -X POST "${URLS[0]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[0]}" \
    -F "pdf=@$prev" \
    -F "params={\"fingerprint\":\"${FPS[3]}\",\"intent\":\"hop 3\"}" \
    -F "address=$CEREMONY_HOST:${DADDR[4]##*:}" -F "transport=$transport" -F "invitation=${DINV[4]}" \
    -o "$WORK/decline.hop3.json" -w '%{http_code}')"
  wait "$dva" 2>/dev/null; wait "$dv4" 2>/dev/null; wait "$dw" 2>/dev/null || true

  # The stimulus, asserted before the refusal is graded — the house rule this harness applies to
  # every hop. A decline is a person answering the consent gate, and nothing reaches that gate
  # until both ends have confirmed the words; so a run where the words never appeared did not
  # drive a refusal, whatever it returned.
  local dwa dw4 dbody
  dwa="$(cat "$WORK/decline.words_a" 2>/dev/null || true)"
  dw4="$(cat "$WORK/decline.words_4" 2>/dev/null || true)"
  dbody="$(head -c 300 "$WORK/decline.hop3.json" 2>/dev/null || true)"
  # The same door `ceremony()` uses. A decline reaches the consent gate only THROUGH the spoken
  # check, so a hop where the words never appeared did not drive a refusal, whatever it returned —
  # and 409 is the code that means this hop got as far as a person.
  assert_spoken_check "decline hop 3" "$dwa" "$dw4" "$code" 409 "$dbody"

  [ "$code" = "409" ] \
    || fail "decline: hop 3 returned HTTP $code, want 409 — the party refused, and a refusal that
      does not reach the convener as a refusal cannot end a proceeding: $dbody"
  # **And 409 for the RIGHT reason.** `/api/session/initiate` answers 409 for five different
  # things — a decline, an unanswered consent request, a words MISMATCH, a words TIMEOUT, and a
  # contribution refusal (`internal/server/session.go:2369-2418`). Four of them are failures in
  # which nobody ever refused, so the bare code is satisfied by a hop that never got a person's
  # answer at all. Measured: this clause passed on the words-timeout arm before the watchers
  # above existed, and the run then failed one line down for a defect that was not there.
  case "$dbody" in
    *"declined to co-sign"*) : ;;
    *) fail "decline: hop 3 returned 409, but not for a decline — the body reads $dbody. A person
      answering 'no' is the only input that produces an end state, so a 409 from any other arm of
      this route means the sequence below is grading a proceeding nobody ended." ;;
  esac

  # **And the refusal ENDED party 4's arm (/pending 766).** A decline is a decision made by a
  # party who got through, and the one spend rule both arm loops ask (`armSpentBy`) ends the arm
  # on it: a listener left armed after "no" lets the peer dial again and ask the same person the
  # same question. Read where the page reads it. Polled, because the convener's 409 arrives when
  # ITS exchange returns and party 4's arm goroutine releases the slot strictly later — the same
  # gap `ceremony()` polls across. `armed` falls through to the delivery slot, and the decliner
  # holds none: it pruned this ceremony when it refused.
  local darmed=""
  for _ in $(seq 1 40); do
    darmed="$(curl -fsS "${URLS[3]}/api/session/status" 2>/dev/null | jget armed)"
    [ "$darmed" = "False" ] && break
    sleep 0.25
  done
  [ "$darmed" = "False" ] \
    || fail "decline: party 4 refused the document and is STILL ARMED over $transport (armed=$darmed) — the
      arm was not spent by a decision its own user made, so the convener can dial again and the
      same person is asked again"
  echo "decline: the refusal ended party 4's arm ($transport)"

  # **The convener ATTESTED it.** Before P08.S05e nothing did: `SignTermination` and
  # `WriteTermination` had zero production callers, so a declined proceeding was a sentence shown to
  # one person and no record anywhere.
  # **The file's CONTENT, not its existence.** `[ -f ]` passes on an empty file, on one carrying
  # `StateCompleted`, and on one with no signature — and the comment above says "attested", which
  # is a claim about all three. It also checks the marker the round reads to decide whom NOT to
  # walk, since the two are written together and a termination without it restores the 300 s leg.
  python3 - "${HOMES[0]}/home/nib/ceremonies/$dcid" "${FPS[3]}" <<'PYTERM' || exit 1
import json, os, sys
d = sys.argv[1]
tp = os.path.join(d, "termination.json")
if not os.path.exists(tp):
    print("FAIL: decline: the convener wrote no termination for a proceeding it just saw declined "
          "— the parties who signed at hops 1 and 2 have no way to learn it is over",
          file=sys.stderr)
    sys.exit(1)
t = json.load(open(tp))
if t.get("state") != "declined":
    print("FAIL: decline: the attestation records state=%r, want 'declined' — a proceeding a party "
          "refused is being attested as something else" % t.get("state"), file=sys.stderr)
    sys.exit(1)
for k in ("ceremony", "sig"):
    if not t.get(k):
        print("FAIL: decline: the attestation carries no %s, so it is a file rather than something "
              "a recipient can check" % k, file=sys.stderr)
        sys.exit(1)
ep = os.path.join(d, "ended-by")
if not os.path.exists(ep):
    print("FAIL: decline: the convener attested the end state but recorded nobody as having ended "
          "it — the round then walks the party that refused and spends its whole connect deadline "
          "reaching a machine that pruned this ceremony when it declined", file=sys.stderr)
    sys.exit(1)
ender = open(ep).read().strip().lower()
if ender != sys.argv[2].lower():
    print("FAIL: decline: the recorded ender is %r; the party that refused was %r. The round would "
          "skip the wrong party — silencing a telling that is owed and walking a leg that cannot "
          "succeed." % (ender[:12], sys.argv[2][:12]), file=sys.stderr)
    sys.exit(1)
print("decline: the convener attested state=declined and recorded who ended it (D28)")
PYTERM

  # And the round TELLS the parties who signed. Their notice is the only channel a delivery arm has.
  local daddrs="{}"
  for i in 2 3; do
    # **The disarm's status is checked.** It drops the INTERACTIVE arm so that `status()` falls
    # through to the delivery slot, and the address read below is what that fall-through returns.
    # Swallowed, a failed disarm hands back the interactive arm's port and the round dials a
    # listener that is not the delivery rendezvous — under a red that says "no delivery arm",
    # which is not what happened.
    local dcode
    dcode="$(curl -sS -X POST "${URLS[$((i-1))]}/api/session/disarm" -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" -o /dev/null -w '%{http_code}')"
    [ "$dcode" = "200" ] \
      || fail "decline: instance $i would not drop its interactive arm (HTTP $dcode), so the address read below would be that arm's and not the delivery rendezvous"
    local a
    a="$(curl -fsS "${URLS[$((i-1))]}/api/session/status" | jget address 2>/dev/null || true)"
    [ -n "$a" ] || fail "decline: instance $i has no delivery arm, so it cannot be told"
    # Observed for the assertion, sent only off the link — the relay's rounds make the same
    # distinction and for the same reason (S05h). On the link the convener must FIND them.
    [ "$LAN" != "1" ] || continue
    daddrs="$(python3 -c "
import json,sys
d=json.loads(sys.argv[1]); d[sys.argv[2]]='$CEREMONY_HOST:'+sys.argv[3].rsplit(':',1)[1]; print(json.dumps(d))" "$daddrs" "${FPS[$((i-1))]}" "$a")"
  done
  code="$(curl -sS -X POST "${URLS[0]}/api/ceremony/deliver" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" \
    -d "$(python3 -c "
import json,sys;print(json.dumps({'ceremony':sys.argv[1],'addresses':json.loads(sys.argv[2])}))" "$dcid" "$daddrs")" \
    -o "$WORK/decline.deliver.json" -w '%{http_code}')"
  [ "$code" = "200" ] || fail "decline: the end-state round returned HTTP $code: $(head -c 300 "$WORK/decline.deliver.json")"

  # **The round's own per-party report, graded.** It is the only thing outside the product that
  # reads the round's outcome (/pending 353), and it is where the shape of a DECLINED round is
  # visible: the party that refused is still a roster party, so the walk reaches it — and its own
  # machine pruned the ceremony's stored invitation when it declined, so it can never arm a
  # delivery rendezvous for this proceeding again.
  python3 - "$WORK/decline.deliver.json" "${FPS[1]}" "${FPS[2]}" "${FPS[3]}" <<'PYDEL' || exit 1
import json, sys
report = json.load(open(sys.argv[1]))
want_delivered = [f.lower() for f in sys.argv[2:4]]
decliner = sys.argv[4].lower()
rows = report.get("parties", [])
parties = {p["fingerprint"].lower(): p for p in rows}
# Counted on the ROWS, not on the dict they key into: two outcomes for one party collapse in a
# dict and read as a correct count, which is the shape that hides a party walked twice.
if len(rows) != len(parties):
    print("FAIL: the round reported %d rows for %d distinct parties — a party appears twice, so "
          "one leg ran more than once and the report cannot say which outcome is that party's"
          % (len(rows), len(parties)), file=sys.stderr)
    sys.exit(1)
if len(rows) != 3:
    print("FAIL: the round reported %d parties, want 3 — the convener is skipped as holding it "
          "already, and every other roster party is walked" % len(rows), file=sys.stderr)
    sys.exit(1)
for fp in want_delivered:
    p = parties.get(fp)
    if p is None:
        print("FAIL: the round's report names no outcome for %s, a party that SIGNED" % fp[:12],
              file=sys.stderr)
        sys.exit(1)
    if not p.get("delivered"):
        print("FAIL: the round reports %s (%s) as not delivered: %r. This party signed, so the "
              "telling is what C06 owes it." % (p.get("label"), fp[:12], p.get("reason")),
              file=sys.stderr)
        sys.exit(1)
d = parties.get(decliner)
if d is None:
    print("FAIL: the round's report names no outcome for the party that DECLINED — it is still a "
          "roster party and a walk that silently omits one cannot be reconciled", file=sys.stderr)
    sys.exit(1)
if d.get("delivered"):
    print("FAIL: the round reports the party that declined as delivered. That machine pruned this "
          "ceremony's stored invitation when it refused and holds no mirror to verify an "
          "attestation against, so a leg that reports success there is reporting it about nothing.",
          file=sys.stderr)
    sys.exit(1)
# **`skipped` specifically, and the reason matched — not "some verdict was reported".**
# A leg that was WALKED and merely failed also carries a reason (`res.Reason = err.Error()`), so a
# predicate of "reason or skipped" is satisfied identically by the 300 s dial this rule exists to
# remove. Delete the skip from production and the loose form stays green.
if not d.get("skipped"):
    print("FAIL: the party that declined is reported skipped=%r reason=%r — the round WALKED a leg "
          "that cannot succeed, which costs the whole connect deadline (300 s) on this round and "
          "on every re-run of it" % (d.get("skipped"), d.get("reason")), file=sys.stderr)
    sys.exit(1)
if "ended the proceeding" not in (d.get("reason") or ""):
    print("FAIL: the skipped party's reason is %r, which does not say they ended the proceeding. "
          "A skip that reads like a failure is one a convener will re-run forever."
          % d.get("reason"), file=sys.stderr)
    sys.exit(1)
print("decline: the round delivered 2 tellings and SKIPPED the party that refused (%s)"
      % d.get("reason"))
PYDEL

  # **C06 names FOUR things, and a tag is none of them.** The header above says the parties "are
  # owed the four things C06 names, and the assertion is that they were TOLD" — while the check
  # graded only the opaque `what`. A telling that covers three of four reads as complete from a
  # tag, which is the shape the tier-1 clause for this was written against and the tier-4 one had
  # dropped. The wording is the product's; what is asserted is that each of the four IS said.
  for i in 2 3; do
    curl -fsS "${URLS[$((i-1))]}/api/session/status" -o "$WORK/decline.notice.$i.json" \
      || fail "decline: instance $i's status could not be read, so nothing can be said about what it was told"
    python3 - "$WORK/decline.notice.$i.json" "$i" <<'PYTELL' || exit 1
import json, sys
st = json.load(open(sys.argv[1]))
who = sys.argv[2]
n = st.get("notice") or {}
if n.get("what") != "ceremony-declined":
    print("FAIL: decline: instance %s's notice is %r, want 'ceremony-declined'. This party SIGNED "
          "and holds a signed document; without the telling it believes the proceeding is still "
          "travelling and has no way to learn otherwise." % (who, n.get("what")), file=sys.stderr)
    sys.exit(1)
text = ((n.get("summary") or "") + " " + (n.get("detail") or "")).lower()
# One clause per thing C06 requires a party to be told, asserted separately: a telling that
# covers three of four is not a telling, and a single joined match cannot tell which is missing.
owed = [
    ("that it is over",                    ["over", "declined"]),
    ("who ended it",                       ["convener"]),
    ("that their signature stands",        ["signature stands", "your signature"]),
    ("that a re-run starts from the original unsigned file", ["original unsigned", "new proceeding"]),
]
missing = [name for name, alts in owed if not any(a in text for a in alts)]
if missing:
    print("FAIL: decline: instance %s was told the proceeding ended but not %s. C06 names four "
          "things a party who has already signed is owed, and the telling said: %r"
          % (who, " or ".join(missing), text[:300]), file=sys.stderr)
    sys.exit(1)
print("decline: instance %s was told all four things C06 names" % who)
PYTELL
  done
  echo "decline: both parties who signed were told the proceeding ended (C06)"
  DECLINED_CID="$dcid"
}

# ── P08 C09 + C11: close-out — the round reaches every party, THEN the folder moves ──────────
#
# **It runs on `decline_round`'s ceremony and only after it**, which is the ordering C09 is about:
# *"a delivery round reaches every party, and their invitation pins are absent afterwards — in that
# order."* `decline_round` has just asserted the telling arrived at both parties who signed, so
# every assertion below is downstream of a round that demonstrably completed. Reversed, a close-out
# that ran first would look identical on disk and would have destroyed the mirror the round needed.
#
# **Why the DECLINED ceremony and not a completed one.** C11 asks that the directory be gone *"after
# the ceremony has ended and its document has been delivered or saved"*, and the declined path is
# the one where the close-out's whole argument is load-bearing: there is no finished document, so
# `~/nib/ceremonies/<id>/document.pdf` on a signer's machine is the ONLY place that party's own
# signature exists. A completed ceremony would pass this clause with a prune that deleted.
#
# **The grace is not waited for and must not be.** `closeOutGrace` is three days; a harness that
# slept for it would not be a harness. What is driven is the path that needs no grace: a signer
# holding a verified termination is finished by construction, because on the declined path the
# termination IS the delivery. That asymmetry is a defect this clause FOUND — the first cut asked
# `alreadyDelivered`, a stat on the finished document's path, for both end states, so every declined
# signer held its folder and its pins for the full three days. It was invisible at tier 1 until a
# test was written for the state, and invisible by reading because the function looked symmetric.
#
# **What this clause cannot see, stated rather than left implied**: the pins. `GET /api/peers`
# publishes a fingerprint and a label and NOT `PinnedPeer.Ceremonies`, so the scope drop C09's
# second half names has no tier-4 observable; and these instances pin each other across the two
# relay ceremonies as well, so a pin surviving is the correct outcome anyway. The store teardown is
# asserted at tier 1 by `TestTheCloseOutDoorReachesEveryCeremonyScopedStore`, over all three stores
# and over a user pin that must survive. Recorded here so the split is a decision and not a gap.
close_out_round() {
  if [ "$N" -lt 4 ]; then
    echo "close-out: skipped — it runs on decline_round's ceremony and that needs four parties"
    return 0
  fi
  [ -n "${DECLINED_CID:-}" ] || fail "close-out: decline_round left no ceremony id, so this clause has nothing to assert about"
  local id="$DECLINED_CID" i root live ended code
  # SETUP: the two signers really do hold a contribution in the LIVE set right now. Without this
  # the assertions below compare one absence against another — a close-out that never ran and a
  # ceremony that was never mirrored are the same empty directory.
  for i in 2 3; do
    root="${HOMES[$((i-1))]}/home/nib"
    [ -f "$root/ceremonies/$id/document.pdf" ]       || fail "close-out setup: instance $i holds no contribution for the declined ceremony at $root/ceremonies/$id/document.pdf — every assertion below would then be asserting nothing. This party SIGNED; if this is genuinely absent, the defect is upstream of the close-out."
    cp "$root/ceremonies/$id/document.pdf" "$WORK/closeout.before.$i.pdf"
  done

  # **The sweep is driven by the listing route, which is one of its two triggers** (the other is
  # unlock, and these instances have been unlocked since before the ceremony existed — a trigger
  # that already fired cannot be driven). Asserting through the route rather than the filesystem
  # alone is deliberate: it is the surface a user reaches, and a sweep wired to nothing would leave
  # the filesystem assertions below green forever on the unlock path of a fresh process.
  for i in 1 2 3 4; do
    code="$(curl -sS "${URLS[$((i-1))]}/api/ceremonies" -o "$WORK/closeout.list.$i.json" -w '%{http_code}')"
    [ "$code" = "200" ] || fail "close-out: instance $i's ceremonies listing failed (HTTP $code)"
  done

  for i in 2 3; do
    root="${HOMES[$((i-1))]}/home/nib"
    live="$root/ceremonies/$id"
    ended="$root/ended/$id"
    [ ! -d "$live" ]       || fail "close-out: instance $i still has the declined ceremony in the LIVE set at $live. It has been told the proceeding is over and it holds a verified termination — on the declined path that termination IS the delivery, so nothing further is coming and the folder is being held against a document that will never be sent."
    [ -f "$ended/document.pdf" ]       || fail "close-out: instance $i's own signed contribution is GONE. C11 says the ceremony directory goes; P08.S06 says the prune MOVES, because on every machine but the convener's this file is the only place that party's signature exists and a declined ceremony has no delivery round to have carried it anywhere. Expected it at $ended/document.pdf"
    cmp -s "$WORK/closeout.before.$i.pdf" "$ended/document.pdf"       || fail "close-out: instance $i's preserved contribution is not the bytes it held before the close-out — a move that changes the bytes is not a move"
    [ -f "$ended/record.json" ]       || fail "close-out: instance $i's record did not travel with its document, so the preserved contribution is an orphan PDF nothing can check against the ceremony it belongs to"
    python3 - "$ended/receipt.json" "$i" <<'PYRCPT' || exit 1
import json, sys
try:
    r = json.load(open(sys.argv[1]))
except Exception as e:
    print("FAIL: close-out: instance %s has no readable local receipt (%s). The receipt is what "
          "the retention clock reads and what tells the user WHEN this machine decided the "
          "proceeding had ended — `Termination` deliberately carries no `When`, because a "
          "convener-chosen timestamp driving other machines' retention hands the convener control "
          "of when they prune." % (sys.argv[2], e), file=sys.stderr)
    sys.exit(1)
if r.get("state") != "declined":
    print("FAIL: close-out: instance %s's receipt says %r, want 'declined'. This machine received "
          "and VERIFIED a signed termination; recording anything else — in particular the derived "
          "'abandoned' the grace path produces — replaces an attested fact with a guess."
          % (sys.argv[2], r.get("state")), file=sys.stderr)
    sys.exit(1)
if not r.get("observed_at"):
    print("FAIL: close-out: instance %s's receipt has no observed_at, so the retention clock this "
          "artifact exists to start has no zero." % sys.argv[2], file=sys.stderr)
    sys.exit(1)
PYRCPT
  done

  # The route's own two halves: gone from the live list, present in `ended`. A user whose ceremony
  # finished must not simply watch it vanish — the preserved contribution is at a path, and a
  # listing that named neither would preserve it in secret.
  for i in 2 3; do
    python3 - "$WORK/closeout.list.$i.json" "$i" "$id" <<'PYLIST' || exit 1
import json, sys
d = json.load(open(sys.argv[1])); who, cid = sys.argv[2], sys.argv[3]
live = [c for c in (d.get("ceremonies") or []) if c.get("id") == cid]
if live:
    print("FAIL: close-out: instance %s's listing still shows the declined ceremony as live: %r"
          % (who, live[0].get("state")), file=sys.stderr)
    sys.exit(1)
PYLIST
    # Read AFTER the sweep, because the response captured above was the one that TRIGGERED it —
    # the close-out runs before `ListStored` in the handler, but `ended` is only populated once
    # the move has happened, and on the triggering call the move is what that same request did.
    code="$(curl -sS "${URLS[$((i-1))]}/api/ceremonies" -o "$WORK/closeout.list2.$i.json" -w '%{http_code}')"
    [ "$code" = "200" ] || fail "close-out: instance $i's second listing failed (HTTP $code)"
    python3 - "$WORK/closeout.list2.$i.json" "$i" "$id" <<'PYENDED' || exit 1
import json, sys
d = json.load(open(sys.argv[1])); who, cid = sys.argv[2], sys.argv[3]
ended = [c for c in (d.get("ended") or []) if c.get("ceremony") == cid]
if not ended:
    print("FAIL: close-out: instance %s's listing does not mention the closed-out ceremony at all. "
          "Its signed contribution was deliberately PRESERVED and the user has no way to learn "
          "where it went — a receipt no surface shows preserves it in secret." % who,
          file=sys.stderr)
    sys.exit(1)
if ended[0].get("state") != "declined":
    print("FAIL: close-out: instance %s's ended entry says %r, want 'declined'"
          % (who, ended[0].get("state")), file=sys.stderr)
    sys.exit(1)
PYENDED
  done

  # The decliner closed out at the moment it refused, with no sweep and no round to wait for:
  # `runDeliveryRound` skips the party that ended the proceeding by name, so D29's middle step is
  # empty on that one machine. Asserted separately because it reaches the same door by a different
  # path, and because the old shape pruned two of four stores right here.
  root="${HOMES[3]}/home/nib"
  [ ! -d "$root/ceremonies/$id" ]     || fail "close-out: the party that DECLINED still holds the ceremony in its live set at $root/ceremonies/$id — it refused, there is no round coming for it, and D29's step between the end state and the close-out is empty on this machine"
  [ -f "$root/ended/$id/receipt.json" ]     || fail "close-out: the decliner has no local receipt at $root/ended/$id/receipt.json. It never mirrored this ceremony — it refused at its consent gate, which returns before the document is stored — so there was nothing to MOVE, and the receipt is then the only record that this machine ever refused. A close-out with nothing to preserve still happened."
  python3 -c "
import json,sys
r=json.load(open('$root/ended/$id/receipt.json'))
if r.get('state')!='declined':
    print('FAIL: close-out: the decliner recorded %r, want declined'%r.get('state'),file=sys.stderr); sys.exit(1)
" || exit 1

  # ── C11's CENTRAL case: a COMPLETED ceremony, whose round delivered a document and no
  # attestation ───────────────────────────────────────────────────────────────────────────────
  #
  # *"A ceremony directory is gone after the ceremony has ended and its document has been delivered
  # or saved."* The declined path above is the one where preserving the contribution matters; this
  # is the one C11 is literally about, and it is a DIFFERENT code path — `runDeliveryRound` sends
  # the finished document rather than the termination, so a signer never receives a `completed`
  # attestation and `Stored.Ended` stays empty on its machine forever.
  #
  # **This clause exists because the first cut had no branch for it.** The only remaining exit was
  # the three-day grace, which would then have recorded a ceremony that finished exactly as
  # intended as `abandoned` — a durable local lie. It was invisible at tier 1 and found HERE, by
  # this run's own leftovers: two relay ceremonies whose finished documents were already in
  # `~/nib/signed/` were still sitting in `~/nib/ceremonies/` with nothing able to move them.
  #
  # It grades only instances that HAVE a delivered document, and says so when one does not — a
  # clause that silently passes on a machine the case never reached is the vacuous green this
  # harness has produced twice before.
  for i in 2 3 4; do
    root="${HOMES[$((i-1))]}/home/nib"
    python3 - "$root" "$i" <<'PYLIVE' || exit 1
import json, os, sys, glob
root, who = sys.argv[1], sys.argv[2]

# **Keyed per CEREMONY, not per count**, and the first cut was per count. `deliveredName` is
# `<intent-slug>-<ceremony id>.pdf`, so "was this ceremony's document delivered here" is answerable
# by id — and comparing a COUNT of live folders against a COUNT of delivered files conflates two
# different ceremonies and reports the wrong one.
#
# It found a real thing while being wrong, which is worth recording: this harness injects C10's
# write failure with `rm -rf ~/nib/signed`, taking the whole DIRECTORY. That destroys the EARLIER
# transport's delivered document as collateral — the injection is broader than the "write failure at
# party 3 of 4" it describes — so the victim legitimately ends the run holding a live ceremony whose
# copy it once had. The product is right and the count check was measuring the harness.
def delivered_ids(root):
    out = set()
    for f in glob.glob(os.path.join(root, "signed", "*.pdf")):
        stem = os.path.basename(f)[:-4]
        out.add(stem.rsplit("-", 1)[-1])
    return out

live = [os.path.basename(d) for d in glob.glob(os.path.join(root, "ceremonies", "*"))
        if os.path.isdir(d)]
have = delivered_ids(root)
stuck = sorted(set(live) & have)
if stuck:
    print("FAIL: close-out: instance %s still holds ceremony %s in the LIVE set while its own "
          "finished document sits in ~/nib/signed/. C11 says the directory is gone once the "
          "document has been delivered; with no branch for a completed ceremony the only exit left "
          "is the three-day grace, which then records a proceeding that finished exactly as "
          "intended as 'abandoned'." % (who, ", ".join(stuck)), file=sys.stderr)
    sys.exit(1)

ended = {}
for d in glob.glob(os.path.join(root, "ended", "*")):
    if not os.path.isdir(d):
        continue
    try:
        ended[os.path.basename(d)] = json.load(
            open(os.path.join(d, "receipt.json"))).get("state")
    except Exception:
        ended[os.path.basename(d)] = None

# Every delivered document belongs to a ceremony that is closed out AND recorded `completed`.
# Both halves: the first is C11, the second is that the state is not a guess.
missing = sorted(have - set(ended))
if missing:
    print("FAIL: close-out: instance %s holds the finished document for %s and has not closed it "
          "out at all — it is in neither the live set nor the ended one, which means the sweep "
          "cannot see it." % (who, ", ".join(missing)), file=sys.stderr)
    sys.exit(1)
wrong = sorted(c for c in have if ended.get(c) != "completed")
if wrong:
    print("FAIL: close-out: instance %s holds the finished document for %s but recorded it as %r "
          "rather than 'completed'. A ceremony that finished exactly as intended, written down as "
          "abandoned, is a durable local lie — and 'abandoned' is what the grace path produces "
          "when no branch recognises a delivered document."
          % (who, ", ".join(wrong), [ended.get(c) for c in wrong]), file=sys.stderr)
    sys.exit(1)
if not have:
    print("close-out: instance %s holds no delivered document, so C11's completed case is not "
          "exercised on it" % who)
else:
    print("close-out: instance %s — %d delivered document(s), each one's ceremony out of the live "
          "set and recorded 'completed'; %d folder(s) closed out in all"
          % (who, len(have), len(ended)))
PYLIVE
  done

  echo "close-out: the declined ceremony left the live set on all three parties AFTER the round"
  echo "           reached them (C09's order); both signers' own contributions are preserved at"
  echo "           ~/nib/ended/<id>/document.pdf, byte-identical, with their records and a local"
  echo "           receipt reading 'declined'; the decliner, which had nothing to move, still has"
  echo "           its receipt; and every COMPLETED relay ceremony whose document was delivered is"
  echo "           out of the live set and recorded as completed (C11)"
}

# ── N >= 3: the expected red, and why it is here ─────────────────────────────
#
# **This slice deliberately does not build the N-party relay, and this assertion is
# what stops that from becoming a silent skip.** `coSignExchange` refuses anything
# but one prior signer (`internal/p2p/session.go:407`), so hop 2 of any baton fails
# today; P07.S03 is the slice whose acceptance says it removes that refusal. Until
# then the honest options were a skip, an `|| true`, or a run behind an env var
# nobody sets — the shape `docs/red-proofs.md` already records as "a harness reports
# a pass for the tests it happens to name".
#
# So instead: drive ONE hop past the two-party case and assert the product refuses
# it, by name. The day S03 lands, this goes red and whoever is holding S03 has to
# switch the N-party path on. That is the only mechanism here that makes the
# switch-on happen rather than be remembered.
# egress_preamble proves the off-link counter can FIRE before anything asserts it is zero.
#
# **Extracted at P07.S05c so the N-party LAN run can use it too.** It was inline in the two-party
# LAN block, which is also where the `N != 2` block's `exit 0` put it out of reach — the two modes
# were mutually exclusive by ordering rather than by design, so `--lan -n 9` ran the fixed-port
# relay and never touched the link at all.
#
# The stimulus is not decoration: the first version of this instrument used a namespace with no
# default route and read zero after a real connect attempt, because the kernel refused at routing
# before the output hook. Provoked in BOTH families separately, because one rule per family means
# one blind spot per family — a single IPv4 probe once passed while the IPv6 rule did not exist,
# and Nib announces on an IPv6 group.
egress_preamble() {
  local before mid provoked
  offlink_read before
  timeout 2 bash -c 'exec 3<>/dev/tcp/1.1.1.1/80' 2>/dev/null || true
  offlink_read mid
  [ "$mid" -gt "$before" ] \
    || fail "the off-link counter did not move for an IPv4 connect to 1.1.1.1 ($before -> $mid) — it cannot see outbound IPv4, so asserting zero below would prove nothing"
  timeout 2 bash -c 'exec 3<>/dev/tcp/2606:4700:4700::1111/80' 2>/dev/null || true
  offlink_read provoked
  [ "$provoked" -gt "$mid" ] \
    || fail "the off-link counter did not move for an IPv6 connect ($mid -> $provoked) — it is IPv6-BLIND, which is what an \`ip daddr\` rule in an inet table is by itself, and Nib announces on an IPv6 group"
  echo "egress counter proven live in both families: $before -> $mid (v4) -> $provoked (v6)"
  nft reset counters table inet egress >/dev/null 2>&1 || true
  offlink_read baseline
}

if [ "$N" != "2" ]; then
  echo "N=$N: boot and identity verified; probing the model's current ceiling…"
  # Party 1 -> 2, the ordinary two-party ceremony, to produce a 2-signature document.
  for i in 1 2; do
    j=$(( i == 1 ? 2 : 1 ))
    curl -fsS -X POST "${URLS[$((i-1))]}/api/peers/pin" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" \
      -d "{\"fingerprint\":\"${FPS[$((j-1))]}\",\"label\":\"p$j\"}" >/dev/null \
      || fail "instance $i could not pin instance $j"
  done
  ceremony tcp "${SESSION_PORTS[0]}" "$WORK/hop1.pdf" 1 2
  echo "hop 1 completed; the document carries two signatures"

  # ── Hop 2, as a REAL ceremony, and it now fails at the NEAR end ──────────────
  #
  # **Rewritten 2026-08-25 (P07.S03b T02), and the old shape was wrong in two ways.**
  #
  # It drove hop 2 as party 2 -> party 3. **Under D22 that is not a hop at all**: `hopBetween`
  # refuses any pair without the convener at one end — "under a convener hub every hop has the
  # convener at one end" — so a ceremony's second hop is convener -> party 3, and the old
  # topology was a chain the model has never had.
  #
  # And it hand-pinned, which is the residue D29 forbids and which the blind-spot list at the top
  # of this file said to stop doing when P07.S02b landed. It has. The parties are pinned by
  # ACCEPTING an invitation, which is D21's whole point, and the run asserts that no manual pin
  # was needed.
  #
  # The refusal is now raised BEFORE any network work: `/api/session/initiate` applies the local
  # signature in `buildCoSigned`, the L3 gate runs there, and a party who is not next is refused at
  # its own machine. So hop 2 needs no watchers, no arm on the far side, and no unreachable port —
  # which is why all of that is gone.
  #
  # **This paragraph used to say "the carrier signing a second time is refused at its own machine",
  # and that described a DIFFERENT scenario from the one the code below drives (corrected
  # 2026-09-09, P01.S02a).** What is driven here is instance 3 — third in the signing order, over a
  # document carrying no signature — so the party is EARLY, not repeating. Both refusals are
  # `ErrNotYourTurn`, which is why the mismatch survived: the clause was green for its own reason
  # while its prose described another.
  #
  # The cost of that was not cosmetic. The sentence read as a statement that a party at the near end
  # of hop 2 is *designedly* refused, and a signing convener IS the party at the near end of every
  # hop — so the shape that broke the default ceremony was written down here as correct behaviour,
  # and the relay below was built with `signs:false` to avoid it. `relay … csigns` now drives it.
  echo "convening a real $N-party ceremony…"
  roster='{"fingerprint":"'"${FPS[0]}"'","label":"p1","signs":true}'
  for i in $(seq 2 "$N"); do
    roster="$roster,"'{"fingerprint":"'"${FPS[$((i-1))]}"'","label":"p'"$i"'","signs":true}'
  done
  expires="$(python3 -c "import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=48)).strftime('%Y-%m-%dT%H:%M:%SZ'))")"
  curl -fsS -X POST "${URLS[0]}/api/open" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" -d "{\"path\":\"$WORK/doc.pdf\"}" >/dev/null \
    || fail "instance 1 could not open the document to convene over"
  curl -sS -X POST "${URLS[0]}/api/ceremony/convene" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[0]}" \
    -d "{\"roster\":[$roster],\"intent\":\"We agree\",\"expires\":\"$expires\",\"convenerSigns\":true}" \
    -o "$WORK/convene.json" -w '%{http_code}' > "$WORK/convene.code" 2>/dev/null
  [ "$(cat "$WORK/convene.code")" = "200" ] \
    || fail "convene failed (HTTP $(cat "$WORK/convene.code")): $(head -c 300 "$WORK/convene.json")"
  inv3="$(python3 -c "
import json
d=json.load(open('$WORK/convene.json'))
print(next(i['invitation'] for i in d['invites'] if i['fingerprint'].lower()=='${FPS[2]}'.lower()))" 2>/dev/null)"
  [ -n "$inv3" ] || fail "convene issued no invitation for instance 3"

  # Instance 3 accepts. **No /api/peers/pin anywhere on this path** — that is the assertion.
  acode="$(curl -sS -X POST "${URLS[2]}/api/ceremony/accept" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[2]}" -d "$(python3 -c "import json;print(json.dumps({'invitation':'$inv3'}))")" \
    -o "$WORK/accept.json" -w '%{http_code}')"
  [ "$acode" = "200" ] \
    || fail "instance 3 could not accept its invitation (HTTP $acode): $(head -c 300 "$WORK/accept.json")"
  [ "$(python3 -c "import json;print(json.load(open('$WORK/accept.json'))['pinned'])" 2>/dev/null)" = "1" ] \
    || fail "accepting the invitation established no pin, so D21's step was not removed"

  # ── P08.S01: instance 3 restarts and rejoins from its own disk ──────────────
  #
  # The criterion is D24's — a ceremony survives quitting Nib — and before this slice it was false
  # on every machine but the convener's: `/api/ceremony/accept` pinned the convener and threw the
  # invitation away, so a restarted party had a pin, an identity, and no way back in.
  #
  # **The assertion is that the arm request carries NO invitation.** That distinction is the whole
  # clause: this harness holds `inv3` in a shell variable, so a re-arm that pasted it again would
  # pass while the product could not do it — ADR-010's "configured past the disagreement" shape,
  # which this file has already been burned by once.
  cid="$(python3 -c "import json;print(json.load(open('$WORK/convene.json'))['ceremony'])" 2>/dev/null)"
  [ -n "$cid" ] || fail "convene returned no ceremony id"
  restart 3 || fail "instance 3 did not survive a restart"
  # Stimulus: a DIFFERENT ceremony id is refused after the restart, so the lookup is live and
  # discriminating. Without it the pass below is satisfied by a build that ignores the field.
  rcode="$(curl -sS -X POST "${URLS[2]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[2]}" -o "$WORK/rearm-bad.json" -w '%{http_code}' \
    -d "$(python3 -c "import json;print(json.dumps({'fingerprint':'${FPS[0]}','bind':'127.0.0.1:0','transport':'tcp','ceremony':'cc'+'0'*30}))")")"
  [ "$rcode" = "400" ] \
    || fail "arming for a ceremony this machine never accepted returned HTTP $rcode, not 400 — the stored-invitation lookup does not discriminate"
  rcode="$(curl -sS -X POST "${URLS[2]}/api/session/arm" -H 'Content-Type: application/json' \
    -H "X-CSRF-Token: ${CSRFS[2]}" -o "$WORK/rearm.json" -w '%{http_code}' \
    -d "$(python3 -c "import json;print(json.dumps({'fingerprint':'${FPS[0]}','bind':'127.0.0.1:0','transport':'tcp','ceremony':'$cid'}))")")"
  [ "$rcode" = "200" ] \
    || fail "instance 3 could not re-arm from its own disk after a restart (HTTP $rcode): $(head -c 300 "$WORK/rearm.json")"
  echo "instance 3 restarted and re-armed from its own disk, with no invitation in the request (D24, P08.S01)"
  curl -sS -X POST "${URLS[2]}/api/session/disarm" -H "X-CSRF-Token: ${CSRFS[2]}" -o /dev/null || true

  # **Hop 2 is driven over the CONVENED document, and it used to be driven over an unrelated one
  # (fixed 2026-08-28, P07's phase close).**
  #
  # This offered `hop1.pdf` — the output of the MANUAL two-party exchange above — together with
  # `inv3`, an invitation for the ceremony convened afterwards. The comment below said so in as
  # many words: "over a document unrelated to the ceremony convened afterwards". So the request
  # carried TWO faults at once: a party out of turn, AND an invitation that does not describe this
  # document at all. L3's not-your-turn happened to be the refusal that fired, and the clause read
  # as driving L3.
  #
  # P07.S07b added the arrival check to the dial door — C17 at the door that never had it — and
  # its refusal is both earlier and more accurate: *this invitation does not describe the ceremony
  # in this document*. The clause then went red, correctly, and the fix is the fixture rather than
  # the check. This is the second harness to hit it today; `build/ceremonyrepro.sh`'s L3 clause had
  # the same shape and the same cause.
  #
  # So: the convened document, offered by a party who is genuinely out of turn. Instance 3 is
  # THIRD in the signing order and the document carries no signature yet, so the prefix rule says
  # instance 1 signs first — one fault, named by L3, with the arrival check satisfied.
  curl -fsS "${URLS[0]}/api/pdf" -o "$WORK/convened.pdf" 2>/dev/null \
    || fail "could not fetch the convened document for hop 2"
  [ -s "$WORK/convened.pdf" ] || fail "the convened document is empty"
  hop2code="$(curl -sS -X POST "${URLS[2]}/api/session/initiate" -H "X-CSRF-Token: ${CSRFS[2]}" \
    -F "pdf=@$WORK/convened.pdf" \
    -F "params={\"fingerprint\":\"${FPS[0]}\",\"intent\":\"hop 2\"}" \
    -F "address=127.0.0.1:${SESSION_PORTS[0]}" -F "transport=tcp" -F "invitation=$inv3" \
    -o "$WORK/hop2.json" -w '%{http_code}')"
  if [ "$hop2code" = "200" ]; then
    fail "hop 2 SUCCEEDED (HTTP 200) — a party THIRD in the signing order contributed to a
      document carrying no signature at all, so the roster prefix rule is not being enforced
      at the initiating door."
  fi
  # ── What this probe MEASURES now ─────────────────────────────────────────────
  #
  # Not "the model refuses hop 2" — it does not. Measured at P07.S03b:
  #
  #   hop 1  the convener contributes, party 2 co-signs: exactly the roster prefix
  #   hop 2  instance 3, third in the signing order, offers the convened document and L3 refuses
  #          it BY NAME at instance 3's own machine — the party is EARLY
  #   and    party 3, handed that document once it IS their turn, is admitted
  #
  # **The middle line used to say "the carrier signs AGAIN".** It did not: the curl below posts
  # from instance 3, not from the carrier. See the correction above the convene — that wrong
  # sentence is what made a signing convener's hop 2 look like designed behaviour.
  #
  # **The carry verb landed at P07.S05 and this probe is still right — for a narrower reason, and
  # the narrowing is recorded because the sentence here was stale once already.** `p2p.Carry`
  # exists and `/api/session/initiate` takes it for a `signs:false` roster member. The convener in
  # THIS run signs (the roster below is built with every party signing), so what is refused is a
  # SIGNING party taking a second turn — which is correct and is L3's whole point.
  #
  # What this run still cannot show is a relay COMPLETING, and the reason is the harness rather
  # than the product: hop 1 here is the manual two-party exchange, over a document unrelated to
  # the ceremony convened afterwards. Driving a real relay needs hop 1 to be a ceremony hop, which
  # is P07.S05a's N=4/N=9 driver.
  if grep -q "not this party's turn" "$WORK/hop2.json" 2>/dev/null; then
    echo "      L3 refused the CARRIER re-signing, by name, at its own machine (HTTP $hop2code)"
  else
    echo "--- initiate body ---" >&2; head -c 400 "$WORK/hop2.json" >&2 2>/dev/null || true
    fail "hop 2 failed with HTTP $hop2code, but not as L3's not-your-turn refusal — something
      else is broken, and without this clause it would have been credited as the relay ceiling"
  fi
  echo "  the model's ceiling holds: a SIGNING party cannot take a second turn."

  # ── The relay, walked end to end (P07.S05b) ─────────────────────────────────
  #
  # **This is the clause "the relay is expressed once, in the baton topology".** Everything above
  # this line is the ceiling probe that stood in for it while there was no carry verb; it is kept
  # because "a signing party cannot take a second turn" is still a property and it is L3's whole
  # point. What follows is the relay itself, and it is a LOOP over hops rather than a hop written
  # out N times — which is what "expressed once" has to mean in a harness whose previous shape
  # hand-rolled a single hop with raw curl.
  #
  # The convener does NOT sign. That is D22's motivating case and the one that could not work at
  # all before P07.S05: every hop is a `Carry`, chosen off the roster by the route rather than by
  # a flag here (`session.go:1408`), so this harness cannot accidentally drive the wrong verb.
  # With N parties on the roster the convener is one of them and N-1 sign, so there are N-1 hops
  # and the finished document carries N-1 signatures.
  relay() { # transport [lan|""] [csigns]
    local transport="$1" mode="${2:-}" csigns="${3:-}"
    local n_hops=$(( N - 1 ))
    # **`csigns` is the case that could not run until P01.S02a**, and it is the DEFAULT ceremony:
    # `web/index.html`'s `#cerISign` ships checked, so a convener who touches nothing signs. Under
    # D22's hub they are at one end of every hop, so they contribute at hop 1 and must CARRY at
    # every hop after — and `carries()` read the roster alone, with no notion of progress, so hop 2
    # re-entered `buildCoSigned` and L3 refused them `ErrNotYourTurn` at their own machine. At three
    # parties or more the default ceremony could not advance past its first hop by any route.
    #
    # Hops are N-1 either way; what differs is the SIGNATURE COUNT — a signing convener adds their
    # own, so the finished document carries N rather than N-1, and the identity check below is told
    # which.
    local p1signs=false conv=false who="non-signing convener" sig_offset=0
    if [ "$csigns" = "csigns" ]; then
      p1signs=true; conv=true; who="SIGNING convener (the setup sheet's default)"; sig_offset=1
    fi
    echo "relay over $transport: convening $N parties, $who, $n_hops hops…"

    # A ceremony of its own, so the run's two transports cannot share a document or a record.
    local roster='{"fingerprint":"'"${FPS[0]}"'","label":"p1","signs":'"$p1signs"'}'
    local i
    for i in $(seq 2 "$N"); do
      roster="$roster,"'{"fingerprint":"'"${FPS[$((i-1))]}"'","label":"p'"$i"'","signs":true}'
    done
    local expires
    expires="$(python3 -c "import datetime;print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(hours=48)).strftime('%Y-%m-%dT%H:%M:%SZ'))")"
    curl -fsS -X POST "${URLS[0]}/api/open" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[0]}" -d "{\"path\":\"$WORK/doc.pdf\"}" >/dev/null \
      || fail "[$transport] the convener could not open the document to convene over"
    local code
    code="$(curl -sS -X POST "${URLS[0]}/api/ceremony/convene" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[0]}" \
      -d "{\"roster\":[$roster],\"intent\":\"We agree\",\"expires\":\"$expires\",\"convenerSigns\":$conv}" \
      -o "$WORK/relay.convene.$transport.json" -w '%{http_code}')"
    [ "$code" = "200" ] \
      || fail "[$transport] convening $N parties failed (HTTP $code): $(head -c 300 "$WORK/relay.convene.$transport.json")"

    # The convened document is the baton's first state: it carries the record, and NO signatures.
    local docid rel_cid
    docid="$(python3 -c "
import json;print(json.load(open('$WORK/relay.convene.$transport.json')).get('doc',{}).get('id',''))" 2>/dev/null)"
    # The ceremony id, for the delivery round below (P08.S05g).
    rel_cid="$(python3 -c "
import json;print(json.load(open('$WORK/relay.convene.$transport.json')).get('ceremony',''))" 2>/dev/null)"
    [ -n "$rel_cid" ] || fail "[$transport] convene returned no ceremony id, so the delivery round has nothing to name"
    [ -n "$docid" ] || docid="$(curl -fsS "${URLS[0]}/api/docs" | jget activeId)"
    curl -fsS "${URLS[0]}/api/pdf?doc=$docid" -o "$WORK/relay.$transport.hop0.pdf" \
      || fail "[$transport] could not fetch the convened document"
    # STIMULUS: the baton really starts unsigned. Every count below is relative to this, so a
    # convened document that arrived already signed would shift all of them by one and the run
    # would still pass — asserting N-1 signatures on a document that started with one.
    local start_sigs
    start_sigs="$(python3 -c "print(open('$WORK/relay.$transport.hop0.pdf','rb').read().count(b'/ByteRange'))")"
    [ "$start_sigs" = "0" ] \
      || fail "[$transport] the convened document already carries $start_sigs signature(s) — every count in this relay is relative to zero"

    # Every party accepts its invitation. NO /api/peers/pin anywhere on this path (D21).
    for i in $(seq 2 "$N"); do
      local inv
      inv="$(python3 -c "
import json
d=json.load(open('$WORK/relay.convene.$transport.json'))
print(next(x['invitation'] for x in d['invites'] if x['fingerprint'].lower()=='${FPS[$((i-1))]}'.lower()))" 2>/dev/null)"
      [ -n "$inv" ] || fail "[$transport] convene issued no invitation for instance $i"
      INVITES[$i]="$inv"
      code="$(curl -sS -X POST "${URLS[$((i-1))]}/api/ceremony/accept" -H 'Content-Type: application/json' \
        -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" \
        -d "$(python3 -c "import json;print(json.dumps({'invitation':'$inv'}))")" \
        -o "$WORK/relay.accept.$transport.$i.json" -w '%{http_code}')"
      [ "$code" = "200" ] \
        || fail "[$transport] instance $i could not accept its invitation (HTTP $code): $(head -c 300 "$WORK/relay.accept.$transport.$i.json")"
      # D22 is a HUB: accepting pins the CONVENER and nobody else, whatever N is.
      [ "$(python3 -c "import json;print(json.load(open('$WORK/relay.accept.$transport.$i.json'))['pinned'])" 2>/dev/null)" = "1" ] \
        || fail "[$transport] instance $i's accept established more or fewer than one pin — D22 is a hub, so a party pins the convener and nobody else"
    done

    # ── Every party arms ONCE, before hop 1, and is never re-armed (P07.S03b's T03) ───────────
    #
    # This is what a real ceremony looks like: the parties arm and wait, and the convener walks
    # the roster. Arming just before each hop is the harness making its own life easy, and it
    # cannot see the failure the clause is about — an arm that expired while the baton was
    # somewhere else. At N=9 the last party waits through seven hops before its turn.
    #
    # **The binds are EPHEMERAL, and that is what gives the no-re-arm check teeth.** With a fixed
    # port the address is the same before and after a re-arm, so comparing it proves nothing; with
    # `:0` the kernel picks, and a re-arm lands somewhere else. The clause says so in as many
    # words — *"the reported address byte-identical to what it was at arm time, because a re-arm
    # changes the ephemeral port"* — and a fixed-port version of this check would have been the
    # vacuous green it warns about.
    local i
    for i in $(seq 2 "$N"); do
      local body code
      # **In LAN mode the bind is OMITTED ENTIRELY**, which is P03's first exit criterion stated
      # as a shell command: nothing types an address anywhere, the party binds ephemerally and
      # announces the port it got, and the convener learns it from the link. Everywhere else the
      # bind is `:0` — also ephemeral, so the no-re-arm check below has teeth either way.
      if [ "$mode" = "lan" ]; then
        body="{\"fingerprint\":\"${FPS[0]}\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"${INVITES[$i]}\"}"
      else
        body="{\"fingerprint\":\"${FPS[0]}\",\"bind\":\"$CEREMONY_HOST:0\",\"mode\":\"cosign\",\"transport\":\"$transport\",\"invitation\":\"${INVITES[$i]}\"}"
      fi
      code="$(curl -sS -X POST "${URLS[$((i-1))]}/api/session/arm" -H 'Content-Type: application/json' \
        -H "X-CSRF-Token: ${CSRFS[$((i-1))]}" -d "$body" -o "$WORK/relay.arm.$transport.$i.json" -w '%{http_code}')"
      [ "$code" = "200" ] \
        || fail "[$transport] instance $i could not arm before hop 1 (HTTP $code): $(head -c 300 "$WORK/relay.arm.$transport.$i.json")"
      ARM_ADDR[$i]="$(python3 -c "import json;print(json.load(open('$WORK/relay.arm.$transport.$i.json')).get('address',''))" 2>/dev/null)"
      [ -n "${ARM_ADDR[$i]}" ] \
        || fail "[$transport] instance $i armed and reported no address, so nothing can be dialled at its hop"
    done
    echo "[$transport] all $(( N - 1 )) signing parties armed before hop 1"

    # **What the convener holds BEFORE the hops**, so the assertion after them is a delta rather
    # than a total. A total is contaminated by everything the run did earlier and would drift with
    # the harness; a delta answers the question the clause is about — does a relay accumulate?
    local before_docs
    before_docs="$(curl -fsS "${URLS[0]}/api/docs" | python3 -c 'import json,sys;print(len(json.load(sys.stdin).get("docs",[])))')"

    # The hops. Party k+1 receives hop k, and hop k's input is hop k-1's output — which is the
    # baton, and is why this loop is the topology rather than a description of it.
    local k prev="$WORK/relay.$transport.hop0.pdf"
    RELAY_WORDS=()
    for k in $(seq 1 "$n_hops"); do
      local to=$(( k + 1 ))
      local out="$WORK/relay.$transport.hop$k.pdf"
      # **Still armed, at the address it reported, immediately before its hop is dialled.** This
      # fails by PARTY NUMBER rather than as "hop 8 could not connect", which is the difference
      # between a diagnosis and a symptom — and a changed address is a re-arm, which is the thing
      # the clause forbids.
      local st now_addr armed_now
      st="$(curl -fsS "${URLS[$((to-1))]}/api/session/status" 2>/dev/null)"
      armed_now="$(printf '%s' "$st" | python3 -c 'import json,sys;print(json.load(sys.stdin).get("armed"))' 2>/dev/null)"
      now_addr="$(printf '%s' "$st" | python3 -c 'import json,sys;print(json.load(sys.stdin).get("address",""))' 2>/dev/null)"
      [ "$armed_now" = "True" ] \
        || fail "[$transport] instance $to is no longer armed at hop $k of $n_hops — its arm did not survive the $(( k - 1 )) hop(s) before its turn, which is exactly what a party at the far end of a relay has to do"
      [ "$now_addr" = "${ARM_ADDR[$to]}" ] \
        || fail "[$transport] instance $to reports address $now_addr, armed at ${ARM_ADDR[$to]} — the address moved, so it was RE-ARMED between hop 1 and hop $k"

      # **In LAN mode the convener is told NOTHING — not the address, not the transport.** The
      # announcement is the only thing that can carry them, which is the whole clause. The arm
      # address is still passed so this function knows the party is already armed; the `lan` port
      # is what stops it being typed into the dial.
      local dialport=""
      [ "$mode" != "lan" ] || dialport="lan"
      # **`k + sig_offset`, and the offset is the signing convener's own signature.** With a
      # non-signing convener hop k's output carries k signatures — one per party reached. When the
      # convener signs they contribute at hop 1 as well, so every hop's document carries one more.
      # Passing a flat `k` here is what the first run of the csigns relay did, and `ceremony()`
      # refused it correctly: "carries 2 signature byte-ranges, want exactly 1". The count is the
      # assertion that catches a party signing twice, so it is raised deliberately rather than
      # relaxed to `>=`.
      ceremony "$transport" "$dialport" "$out" 1 "$to" "$prev" "$(( k + sig_offset ))" 1 "${INVITES[$to]}" "${ARM_ADDR[$to]}"
      RELAY_WORDS+=( "$WORDS" )

      # **The byte prefix, which is what makes this a BATON rather than N ceremonies.** Asserting
      # the documents merely DIFFER is a tautology here: `/api/pdf` is addressed by id and no
      # instance is fetched twice in one relay, so two hops' documents differ whatever happened.
      # A PDF is signed incrementally, so hop k's output must literally begin with hop k-1's
      # bytes — anything else means the party started from a document of their own.
      # **The preparation hop legitimately BREAKS the prefix, and only a signing convener has
      # one (measured 2026-09-09, P01.S02a).** `p2p.PrepareDocument` appends the trust-explainer
      # page and has exactly ONE production caller — `buildCoSigned`, `internal/server/cosign.go:428`
      # — which runs on the INITIATING side only. With a non-signing convener the near end never
      # contributes, so preparation never runs at any hop and every hop is a pure incremental
      # append; that is why this assertion has held unchanged for every relay in this file. With a
      # signing convener the near end contributes at hop 1, preparation runs there, and the document
      # is rewritten rather than appended — measured: hop 0 is 4479 bytes and hop 1 diverges from it
      # at byte 31, with object 1's `/Names` going from an indirect reference to an inline dict.
      #
      # **That is not this slice's defect and it is not caused by it**: at hop 1 `carries` returns
      # false both before and after P01.S02a, so the near end contributes identically either way.
      # What the configuration reveals is that the readme is added on one door and one door only —
      # filed, not fixed here.
      if [ "$csigns" = "csigns" ] && [ "$k" = "1" ]; then
        echo "[$transport] hop 1: prefix check SKIPPED — this is the preparation hop (the signing"
        echo "      convener's own contribution appends the trust-explainer page and rewrites the"
        echo "      file). Every LATER hop is still asserted, which is where the baton property lives."
        prev="$out"
        continue
      fi
      python3 - "$prev" "$out" "$transport" "$k" <<'PYPFX' || exit 1
import sys
prev = open(sys.argv[1], "rb").read()
cur  = open(sys.argv[2], "rb").read()
t, k = sys.argv[3], sys.argv[4]
if not cur.startswith(prev):
    n = next((i for i, (a, b) in enumerate(zip(prev, cur)) if a != b), min(len(prev), len(cur)))
    print(f"FAIL: [{t}] hop {k}'s document does not begin with hop {int(k)-1}'s bytes — they "
          f"diverge at byte {n} of {len(prev)}. The party did not build on the baton they were "
          f"handed, so the relay is N ceremonies over one file rather than one proceeding.",
          file=sys.stderr)
    sys.exit(1)
print(f"[{t}] hop {k}: {len(prev)} -> {len(cur)} bytes, the previous hop's document is a prefix")
PYPFX
      prev="$out"
    done

    # **The convener holds ONE ceremony document at the end, not one per hop.** This is what
    # `installCeremonyResult` is for: a fourth commit door that REPLACES by ceremony id rather than
    # adding an arrival, because ADR-005 caps a machine at eight open documents and a nine-party
    # relay has eight hops. Without the replacement a convener would be refused its own ceremony at
    # hop 7 — and the refusal would arrive as a 409 on an unrelated-looking route, which is exactly
    # how this run first found the harness's own accumulation.
    local cdocs grew
    cdocs="$(curl -fsS "${URLS[0]}/api/docs" | python3 -c 'import json,sys;print(len(json.load(sys.stdin).get("docs",[])))')"
    grew=$(( cdocs - before_docs ))
    # **The delta must not scale with the number of hops, and ONE is the whole claim.** Every hop
    # returns a document to the convener; `installCeremonyResult` replaces the previous one by
    # ceremony id instead of adding an arrival, so eight hops leave exactly the same footprint as
    # one. A relay that accumulated would be refused its own ceremony at hop 7 by ADR-005's cap.
    [ "$grew" -le 1 ] \
      || fail "[$transport] $n_hops hops added $grew documents to the convener ($before_docs -> $cdocs) — the baton is accumulating instead of being replaced, and at N=9 ADR-005's cap of 8 refuses the ceremony partway through"
    [ "$cdocs" -le 8 ] \
      || fail "[$transport] the convener holds $cdocs documents, past ADR-005's cap of 8"
    echo "[$transport] $n_hops hops added $grew document to the convener ($before_docs -> $cdocs)"

    # ── The distinct-SIGNER set, which no count can give you (P07.S03b's T03) ──
    #
    # `/ByteRange` counts BLOCKS, so one party signing eight times satisfies any count the hops
    # assert. What has to hold is that the finished document was signed by the roster's signing
    # parties, each once, in roster order — which is L3's rule read off the result instead of off
    # the gate that was supposed to enforce it.
    #
    # Read from the LAST hop's attestations, which `ceremony()` already fetched from the receiving
    # instance by document id.
    python3 - "$WORK/atts.$transport.json" "$transport" "$csigns" "${FPS[@]}" <<'PYSET' || exit 1
import json, sys
path, t, csigns = sys.argv[1], sys.argv[2], sys.argv[3]
fps = [f.lower() for f in sys.argv[4:]]
# Party 1 is the convener. They are in the signing set only when the ceremony was convened with
# `convenerSigns` — and when they are, they are FIRST, because `Convene` puts the convener at
# roster position 0 and L3's rule is positional.
signing = fps if csigns == "csigns" else fps[1:]
ats = json.load(open(path)).get("attestations") or []
got = [a.get("fingerprint", "").lower() for a in ats]
if len(got) != len(signing):
    print(f"FAIL: [{t}] the finished document carries {len(got)} attestation(s) for "
          f"{len(signing)} obliged signers", file=sys.stderr)
    sys.exit(1)
if len(set(got)) != len(got):
    dupes = sorted({f for f in got if got.count(f) > 1})
    print(f"FAIL: [{t}] a party signed more than once — {[d[:12] for d in dupes]}. A signature "
          f"COUNT cannot see this: /ByteRange counts blocks, so one party signing "
          f"{len(got)} times satisfies every per-hop count in this run.", file=sys.stderr)
    sys.exit(1)
if got != signing:
    print(f"FAIL: [{t}] the signers are not the roster's signing parties in order.\n"
          f"  got   {[g[:12] for g in got]}\n  want  {[w[:12] for w in signing]}\n"
          f"L3's whole rule is that the signatures on a document are the roster's prefix; this "
          f"reads that off the RESULT rather than off the gate meant to enforce it.",
          file=sys.stderr)
    sys.exit(1)
print(f"[{t}] {len(got)} distinct signers, in roster order, one signature each")
PYSET

    # ── The DELIVERY ROUND (P08.S05g; C08, C10) ──────────────────────────────────
    #
    # Everything above proves the document was BUILT. This proves it was DELIVERED — which is a
    # different fact and, until this slice, one no harness had ever asked. C08 is "the finished
    # document reaches every party, including those whose hop completed hours earlier": in a baton
    # relay only the LAST party ever sees the finished file, and every earlier one holds a document
    # missing every signature added after theirs.
    #
    # **Driven at the convener's route, because the round is a route** (S05g's rung-2 decision):
    # `POST /api/ceremony/deliver`. That also makes C10's re-run literally a second POST rather
    # than something this harness has to simulate.
    #
    # **The evidence is on each RECIPIENT's disk, never the convener's report.** Asking the sender
    # whether it delivered is asking the thing under test — the same rule this file already applies
    # to signature counts ("read from B's side, because asking A whether A signed is asking the
    # thing under test").
    #
    # **Each party's delivery address is OBSERVED, not configured.** These instances have no DHT
    # and no multicast — every hop above is driven by a typed `address=` — so nothing here can
    # resolve a rendezvous, and the round's off-LAN discovery is a live-network property this tier
    # cannot reach (said again in the acceptance ledger rather than implied).
    #
    # **All three clauses are true of the PLAIN mode and false of `--lan` (P08.S05h).** That mode
    # re-execs into a namespace built so multicast works, hops are driven with no address at all,
    # and since S05h the round there resolves each party over the link and nothing else. The
    # address below is read in both modes and sent only in this one; see the block that sends it.
    #
    # What IS drivable in the plain mode is the round itself, and the address for it comes from
    # each party's own `/api/session/status`:
    # the product bound it, and the harness reads what it bound. A harness handed the same constant
    # on both sides proves nothing — ADR-010's lesson, which this file has been burned by once.
    local addrs="{}" fpx adx
    for i in $(seq 2 "$N"); do
      # **Cancel the co-signing session first, and that is what a person does too.** A party that
      # has signed stays interactively armed for the re-delivery window (`connectDeadline`), and
      # `status.address` reports the INTERACTIVE arm when both slots are full — so without this the
      # convener dialled the co-sign listener with a delivery frame and the round hung. Cancel
      # tears down that slot ALONE since P08.S05g; before it, this line would have taken the
      # delivery arm with it and the round would have had nobody to reach for a different reason.
      curl -sS -X POST "${URLS[$((i - 1))]}/api/session/disarm" \
        -H "X-CSRF-Token: ${CSRFS[$((i - 1))]}" -o /dev/null || true
      # The PORT is what is observed; the host is loopback because that is where these instances
      # are. A delivery arm binds `0.0.0.0:0` and reports `0.0.0.0:<port>` — a bind, not a dialable
      # address — and dialling it verbatim is how an earlier run of this clause hung.
      adx="$(curl -fsS "${URLS[$((i - 1))]}/api/session/status" | jget address 2>/dev/null || true)"
      [ -n "$adx" ] && adx="127.0.0.1:${adx##*:}"
      [ -n "$adx" ] \
        || fail "[$transport] instance $i reports no armed address after signing — it never armed
      for delivery, so the round has nobody to reach. P08.S05g arms the delivery slot when a hop is
      mirrored; a blank here means that trigger did not fire."
      fpx="${FPS[$((i - 1))]}"
      # **Read for the assertion, SENT only off the link (P08.S05h).** The address is what
      # proves the party armed for delivery at all, so it is still observed and still asserted
      # above. Handing it to the round is the crutch ADR-010 names: under `--lan` the point is
      # that the convener finds the party the way a convener on one office network does — over
      # the link — and a round given the answer proves nothing about the tier S05h added. Off
      # the link this namespace-free mode has no multicast and no DHT, so the typed address is
      # the only thing that can carry it and it is sent.
      if [ "$mode" != "lan" ]; then
        addrs="$(python3 -c "
import json,sys
d=json.loads('''$addrs'''); d['$fpx']='$adx'; print(json.dumps(d))")"
      fi
    done
    local DELIVER_BODY
    DELIVER_BODY="$(python3 -c "
import json,sys
print(json.dumps({'ceremony': sys.argv[1], 'addresses': json.loads(sys.argv[2])}))" "$rel_cid" "$addrs")"

    # ── C10's injected failure, applied BEFORE the first round ───────────────────
    #
    # *"An injected write failure at party 3 of 4, after which the party is NOT recorded as
    # acknowledged and the re-run delivers to that party and to no other."* The write is made to
    # fail by taking away the party's `~/nib/signed` directory — the save then returns
    # `ErrNotStored`, which since P08.S05a is what stops an acknowledgement being a lie.
    #
    # **It has to be a write failure at the PARTY, and the first cut of this clause removed the
    # convener's marker instead.** That models a crash between delivering and recording, where the
    # party already HAS the document and its one-shot arm is spent — so the recovery run had nobody
    # to reach and hung. The two failures are not interchangeable, and only this one leaves the
    # party both unacknowledged and still listening.
    local victim vfp vsigned before_mtime after_mtime witness
    victim=3
    [ "$N" -ge 4 ] || victim=2
    # **The witness is a party that is neither the convener nor the victim, chosen rather than
    # assumed.** It was hard-coded to instance 2 while the victim moves with N — so at N=3, where
    # the victim IS instance 2, the witness was the party whose signed/ directory had just been
    # wiped, and the run failed on its own setup with "no witness file on instance 2". Measured
    # 2026-09-02 against the committed harness at v1.117.320: red at N=3, and only N=2/4/9 are
    # ever run, so nothing had asked.
    witness=2
    [ "$victim" != "2" ] || witness=3
    vfp="$(printf '%s' "${FPS[$((victim - 1))]}" | tr 'A-Z' 'a-z')"
    vsigned="${HOMES[$((victim - 1))]}/home/nib/signed"
    rm -rf "$vsigned" && : > "$vsigned" \
      || fail "[$transport] could not block party $victim's signed/ directory"
    # STIMULUS: the block is really in place. A regular file where a directory must be makes
    # MkdirAll fail; without this the "failed" party below could simply have succeeded.
    [ -f "$vsigned" ] \
      || fail "[$transport] party $victim's signed/ is not blocked, so no write failure is injected"

    echo "[$transport] delivering the finished document to $((N - 1)) parties…"
    dcode="$(curl -sS -X POST "${URLS[0]}/api/ceremony/deliver" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[0]}" \
      -d "$DELIVER_BODY" \
      -o "$WORK/deliver.$transport.json" -w '%{http_code}')"
    [ "$dcode" = "200" ] \
      || fail "[$transport] the delivery round returned HTTP $dcode: $(head -c 400 "$WORK/deliver.$transport.json")"

    # Per party, on their own disk. `signed/` is where S05d routes a delivered document, and the
    # name is deterministic — which is what makes "exactly one file per party" checkable at all.
    local delivered_ok=0 i
    for i in $(seq 2 "$N"); do
      local n_files want_files=1
      # The injected party has no directory to hold anything, by construction.
      [ "$i" = "$victim" ] && want_files=0
      n_files="$(find "${HOMES[$((i - 1))]}/home/nib/signed" -maxdepth 1 -name "*-$rel_cid.pdf" 2>/dev/null | wc -l)"
      [ "$n_files" = "$want_files" ] \
        || fail "[$transport] instance $i holds $n_files copies of ceremony $rel_cid under
      ~/nib/signed, want exactly $want_files. C08 says the finished document reaches EVERY party, and C10
      says a round leaves exactly one file each — 0 means this party never got the document it
      signed, and >1 means the deterministic filename S05d built is not deterministic."
      delivered_ok=$((delivered_ok + 1))
    done
    # STIMULUS: the loop ran. Without this, "every party has exactly one" is true of a loop that
    # checked nobody — the vacuous green this file has been burned by before.
    [ "$delivered_ok" = "$((N - 1))" ] \
      || fail "[$transport] the delivery check ran over $delivered_ok parties, not $((N - 1))"
    echo "[$transport] every party holds exactly one copy of the finished document (C08)"


    # The convener must NOT have recorded the party whose write failed — that is the whole of
    # C10's first half, and P08.S05a's ack-means-persisted is what makes it observable at all.
    [ ! -e "${HOMES[0]}/home/nib/ceremonies/$rel_cid/delivered/$vfp" ] \
      || fail "[$transport] the convener recorded party $victim as delivered although its write
      FAILED. An acknowledgement that outruns the disk is the false receipt P08.S05a removed one
      layer down, and it makes C10's re-run skip the one party that needs reaching."
    python3 - "$WORK/deliver.$transport.json" "$transport" "$vfp" <<'PYFAIL' || exit 1
import json, sys
path, t, victim = sys.argv[1], sys.argv[2], sys.argv[3]
parties = json.load(open(path)).get("parties") or []
bad = [p for p in parties if p.get("fingerprint", "").lower() == victim]
if len(bad) != 1:
    print(f"FAIL: [{t}] the round did not report the injected party at all", file=sys.stderr)
    sys.exit(1)
if bad[0].get("delivered"):
    print(f"FAIL: [{t}] the party whose write failed is reported DELIVERED", file=sys.stderr)
    sys.exit(1)
if not bad[0].get("reason"):
    print(f"FAIL: [{t}] the failed party carries no reason, so the convener is told a party is "
          f"missing and nothing about why", file=sys.stderr)
    sys.exit(1)
others = [p for p in parties if p.get("fingerprint", "").lower() != victim]
if not all(p.get("delivered") for p in others):
    print(f"FAIL: [{t}] one party's write failure stopped the round reaching the others — a round "
          f"must not end on the first failure, or one bad disk denies everybody their copy",
          file=sys.stderr)
    sys.exit(1)
print(f"[{t}] the party whose write failed is unrecorded and named; the others were reached")
PYFAIL

    # ── The RECOVERY run: the party is repaired, and the re-run reaches it and no other ──
    rm -f "$vsigned" && mkdir -p "$vsigned" \
      || fail "[$transport] could not repair party $victim's signed/ directory"
    # A witness on a party that already succeeded: its file must not be rewritten. mtime is the
    # only thing that can see it, because the deterministic filename makes a re-delivery
    # byte-identical to what is already there.
    before_mtime="$(find "${HOMES[$((witness - 1))]}/home/nib/signed" -name "*-$rel_cid.pdf" -printf '%T@\n' 2>/dev/null | head -1)"
    [ -n "$before_mtime" ] || fail "[$transport] no witness file on instance $witness before the recovery run"

    dcode="$(curl -sS -X POST "${URLS[0]}/api/ceremony/deliver" -H 'Content-Type: application/json' \
      -H "X-CSRF-Token: ${CSRFS[0]}" -d "$DELIVER_BODY" \
      -o "$WORK/deliver3.$transport.json" -w '%{http_code}')"
    [ "$dcode" = "200" ] || fail "[$transport] the recovery re-run returned HTTP $dcode: $(head -c 300 "$WORK/deliver3.$transport.json")"

    # ── What the RECIPIENT refused, printed (/pending 380, /pending 381) ─────────────────────
    #
    # **A delivery the far side refuses reaches this harness as `await receipt: EOF`**, which says
    # the leg connected and says nothing about why it was turned away — measured on a real run, and
    # it cost three wrong hypotheses and three six-minute re-runs before anybody could see past it.
    # The recipient now records its own refusal (`noteFailure`, `delivery-refused`), and this reads
    # it back off every party so a failing round explains itself in the run that failed rather than
    # in the next one.
    #
    # **Printed and never asserted.** A round where nobody refused anything is the healthy case and
    # prints nothing; a clause here would be asserting the absence of a diagnosis rather than the
    # presence of a fault, and the fault is what the clauses below already grade.
    for _pi in $(seq 2 "$N"); do
      _note="$(curl -fsS "${URLS[$((_pi-1))]}/api/session/status" 2>/dev/null         | python3 -c 'import json,sys
try:
    d = json.load(sys.stdin) or {}
except Exception:
    sys.exit()
n = d.get("notice") or {}
if n.get("what") == "delivery-refused":
    print((n.get("detail") or n.get("summary") or "").strip())' 2>/dev/null)"
      [ -n "$_note" ] && echo "[$transport] instance $_pi REFUSED a delivered document: $_note"
    done

    python3 - "$WORK/deliver3.$transport.json" "$transport" "$vfp" <<'PYONE' || exit 1
import json, sys
path, t, victim = sys.argv[1], sys.argv[2], sys.argv[3]
parties = json.load(open(path)).get("parties") or []
redelivered = [p for p in parties if not p.get("skipped")]
if len(redelivered) != 1:
    print(f"FAIL: [{t}] the recovery re-run delivered to {len(redelivered)} parties, want exactly "
          f"1. C10 is explicit that a re-run reaches the party that failed AND NO OTHER — a round "
          f"that re-delivers to everybody is 'satisfied completely by a round that delivers "
          f"twice', which the criterion names as the defect it exists to catch.", file=sys.stderr)
    sys.exit(1)
if redelivered[0].get("fingerprint", "").lower() != victim:
    print(f"FAIL: [{t}] the re-run delivered to {redelivered[0].get('fingerprint','')[:12]}, want "
          f"the party whose write failed ({victim[:12]})", file=sys.stderr)
    sys.exit(1)
if not all(p.get("delivered") for p in parties):
    print(f"FAIL: [{t}] a party is not reported delivered after the recovery run", file=sys.stderr)
    sys.exit(1)
print(f"[{t}] the recovery re-run reached exactly the party whose write had failed (C10)")
PYONE

    n_files="$(find "$vsigned" -maxdepth 1 -name "*-$rel_cid.pdf" 2>/dev/null | wc -l)"
    [ "$n_files" = "1" ] \
      || fail "[$transport] after the recovery run the repaired party holds $n_files copies, want 1"
    after_mtime="$(find "${HOMES[$((witness - 1))]}/home/nib/signed" -name "*-$rel_cid.pdf" -printf '%T@\n' 2>/dev/null | head -1)"
    [ "$before_mtime" = "$after_mtime" ] \
      || fail "[$transport] the recovery run REWROTE an already-acknowledged party's file.
      The deterministic filename hides that from any count or content check, so mtime is the only
      thing that can see 'skipped' rather than 'delivered again' — and re-delivering to a party
      that already has it is what C10 forbids."
    echo "[$transport] exactly one file per party, and no already-delivered party was rewritten (C10)"

    # ── Every party disarms before the next transport's relay ────────────────────
    #
    # **Without this the SECOND transport's relay could not arm at all, and had not been running.**
    # Measured 2026-08-31: a `-n 4` run completed all three QUIC hops and then failed at
    # `instance 2 could not arm before hop 1 (HTTP 409): a session is already armed` — so the whole
    # TCP arm of the N-party relay was unreachable, on a harness whose own contract line says it
    # runs "over BOTH transports". The same shape as /pending 344 one level up.
    #
    # **It is the product behaving correctly, not a bug being papered over.** A party that has
    # signed holds a re-delivery window of `connectDeadline` (300s, `clocks.go:53`) so a writeback
    # lost in flight can be re-served without re-signing — D24/D18, and `runCeremonyReceive` arms
    # it at the first signature. The QUIC relay finishes in seconds, well inside that window, so
    # the collision is DETERMINISTIC rather than flaky: every party is still legitimately armed.
    #
    # A real second ceremony on one machine within five minutes hits the same 409, and the user's
    # answer is the same as this one — disarm first. That the harness has to say so is the honest
    # cost of a window that exists to protect a signature.
    local d
    for d in $(seq 2 "$N"); do
      curl -sS -X POST "${URLS[$((d-1))]}/api/session/disarm" \
        -H "X-CSRF-Token: ${CSRFS[$((d-1))]}" -o /dev/null || true
    done

    RELAY_FINAL="$prev"
  }

  # **QUIC first, and the order is a finding rather than a preference.** A ceremony hop is dialled
  # through `connect()` (`ceremonynet.go:737`), whose dial race is fed through `filterQUIC` —
  # *"the shared endpoint speaks QUIC, and a non-QUIC candidate cannot be handshake-dialled on it"*
  # — and `dialerCeremony` opens that endpoint UNCONDITIONALLY. So a TCP candidate is filtered out
  # of every ceremony dial and the hop spins until `connectDeadline`. Measured here at N=4: hop 1
  # over TCP left the receiver armed and idle while the convener never reached its verification
  # string. QUIC is driven first so a TCP failure is read as the transport question it is.
  # ── `--lan -n N`: the relay ON THE LINK, with nothing typed (P07.S05c, T04) ────────────────
  #
  # **These two modes used to be mutually exclusive by ORDERING rather than by design.** This
  # block `exit 0`s a few lines below, three lines before the `LAN` block, so `--lan -n 9` ran the
  # fixed-port relay and never touched the link — the clause's own driver could not be invoked.
  #
  # It is the run the LAN clause exists for: a nine-party ceremony has eight hops, and the armed
  # side's announcement lasts five minutes, so from the fourth party onward a same-room ceremony
  # silently runs over the public DHT unless the answering listener works. The egress counter is
  # what makes that a measurement rather than a claim.
  if [ "$LAN" = "1" ]; then
    egress_preamble
    # **QUIC first, matching every other run in this file — and the ordering workaround that was
    # here is gone (/pending 300).** Running QUIC first once made the TCP relay that followed fail
    # with a 502 whose cause was *"Couldn't reach the rendezvous network"* — a D19 verdict about the
    # DHT, for a peer on the link and announcing — and TCP-first completed both. Reproduced twice
    # then, it does **not** reproduce on the current tree: two QUIC-first runs at v1.117.199 walked
    # all six hops and reached the egress assertion below.
    #
    # **That makes it a race rather than an ordering fault**, which is what "reproduced twice, then
    # not twice" looks like, so the order is no longer a workaround. The narrowed hypothesis is
    # recorded on the item: a browse that hears ONLY a lingering QUIC announcement from the previous
    # arm sees an all-QUIC candidate set, takes the glare path, and dials an endpoint that is gone.
    # `link_report` above is what makes that checkable the next time it fires.
    relay quic lan
    WORDS_RELAY_QUIC=( "${RELAY_WORDS[@]}" ); FINAL_QUIC="$RELAY_FINAL"
    relay tcp lan
    WORDS_RELAY_TCP=( "${RELAY_WORDS[@]}" ); FINAL_TCP="$RELAY_FINAL"
    # **GREEN since P07.S05e (v1.117.207), and this is the criterion it took four phases to reach.**
    #
    # P03's exit criterion is *"a LAN ceremony completes with NO outbound internet traffic"*, and it
    # was false for every ceremony carrying an invitation — which is every ceremony P07 builds. It
    # survived four phases because the only `--lan` run was the TWO-PARTY one, which has no
    # invitation and therefore no `cer` at all: the run that existed to prove the criterion was the
    # one shape that could not reach the defect. `--lan -n N` was impossible until S05c removed
    # three separate barriers to it.
    #
    # The arithmetic it took, in order, because each step looked sufficient and was not:
    #   120 packets  four parties, nothing suppressing the bootstrap at all
    #     9 packets  S05d: bootstrap lazy behind one door, fetch windowed, dial side holding on
    #                its own browse result rather than a two-second timer
    #     0 packets  S05e: the ARM holding on evidence — every sighting of its own expected peer
    #                renews the hold, and an arm that hears nothing pays one budget and publishes
    #
    # **A regression here is most likely a hold that stopped renewing**, not a new eager caller:
    # the bootstrap has an AST guard asserting it has exactly one door, and the arm's half does
    # not. Probe per instance before assuming otherwise — a stack trace on `ensureBootstrapped` is
    # what found the arm in the first place, and `link_report` above says what each end hears.
    # **The reading is taken AFTER `decline_round`, not here (P08.S05h).** The end-state round is a
    # delivery round with a different payload — the same arms, the same rendezvous, the same
    # publish — and it ran entirely OUTSIDE this window, so its egress was measured by nothing at
    # all. Deferring the reading is what puts it inside; see the assertion below the decline.
  else
    relay quic
    WORDS_RELAY_QUIC=( "${RELAY_WORDS[@]}" ); FINAL_QUIC="$RELAY_FINAL"
    relay tcp
    WORDS_RELAY_TCP=( "${RELAY_WORDS[@]}" ); FINAL_TCP="$RELAY_FINAL"

    # ── The SIGNING convener, which is the setup sheet's default and had never been run ────────
    #
    # **P01.S02a.** Every relay above convenes with `signs:false` for party 1, and that was not a
    # simplification — it was avoidance. `#cerISign` ships CHECKED, so the ceremony a convener gets
    # by touching nothing has them signing; under D22's hub they are at one end of every hop, so
    # they contribute at hop 1 and must carry at every hop after. `carries()` read the roster alone,
    # so hop 2 re-entered `buildCoSigned` and L3 refused them at their own machine — and at three
    # parties or more the default ceremony could not advance past its first hop by any route.
    #
    # One transport is enough and TCP is the one chosen: the defect is in the near end's branch
    # decision, decided before a packet leaves, so it is transport-independent by construction —
    # and a second run would double the slowest clause in this file for no new information. Stated
    # rather than left as an omission, because "we ran it on one transport" and "we only had one"
    # look identical afterwards.
    #
    # **The convener's documents are closed FIRST, and the first run of this clause proved why.**
    # Each relay leaves the convener holding documents, and a third run tips it past ADR-005's cap
    # of 8 — measured, not predicted: the clause failed with
    # `{"error":"too many documents open (limit 8) — close one first"}` and a 409 on initiate, which
    # reads exactly like a ceremony refusal and is not one. The decline clause below already does
    # this for the same reason; doing it here keeps the cap from being charged to whichever clause
    # happens to run third.
    python3 - "${URLS[0]}" "${CSRFS[0]}" <<'PYCLOSE2' || exit 1
import json, sys, urllib.request
base, csrf = sys.argv[1], sys.argv[2]

def docs():
    return json.load(urllib.request.urlopen(urllib.request.Request(base + "/api/docs", headers={"X-CSRF-Token": csrf}))).get("docs") or []

open_docs = docs()
if open_docs:
    d = open_docs[0]
    req = urllib.request.Request(base + "/api/close", method="POST",
                                 data=json.dumps({"id": d["id"]}).encode(),
                                 headers={"Content-Type": "application/json", "X-CSRF-Token": csrf,
                                          "X-Nib-Doc": d["id"]})
    try:
        urllib.request.urlopen(req).read()
    except Exception as e:
        print("FAIL: csigns: /api/close was refused (%s), so the convener still holds documents "
              "against ADR-005's cap and the convene below will 409 about something else" % e,
              file=sys.stderr)
        sys.exit(1)
left = docs()
if left:
    print("FAIL: csigns: %d document(s) still open after a close that clears the whole registry"
          % len(left), file=sys.stderr)
    sys.exit(1)
print("csigns: closed %d document(s) the earlier relays left open" % len(open_docs))
PYCLOSE2
    # **`""` for the mode, and the empty argument is load-bearing.** The first version of this call
    # was `relay tcp csigns`, which put `csigns` in the MODE slot — so `csigns` was empty, the run
    # convened a non-signing convener, and it was simply a third copy of the relay above. It failed
    # on the document cap rather than on anything it was written to test, and it would have been
    # credited as driving the signing convener if it had passed.
    relay tcp "" csigns
    echo "[tcp] SIGNING-CONVENER RELAY COMPLETED: $(( N - 1 )) hops, $N signatures — the convener"
    echo "      contributed at hop 1 and CARRIED at every hop after. Before P01.S02a this run"
    echo "      could not exist: carries() read the roster alone, so hop 2 re-entered buildCoSigned"
    echo "      and L3 refused the convener at its own machine."
  fi

  # ── The word-strings: EQUAL within a hop, DISTINCT across hops ──────────────
  #
  # **The clause said "all 2(N-1) word-strings pairwise distinct" and that is unsatisfiable by
  # construction** — `ceremony()` asserts at every hop that the two ends derived the SAME string,
  # which is L2's entire point, so N-1 of the 2(N-1) observations are necessarily equal pairs.
  # Amended at this slice's grill into the two properties the clause was reaching for, and the
  # pair is stronger than the original: "pairwise distinct over 2(N-1)" would have been satisfied
  # by a run that never compared the two ends of anything.
  #
  # The equal-within-a-hop half is already asserted inside `ceremony()` (it fails the hop by name
  # if the two ends disagree). What is left is across hops, and it is what says the channel
  # binding is per-session rather than per-ceremony: every hop of one relay shares a ceremony, a
  # record and a convener, so a binding derived from any of those would repeat.
  python3 - "$N" "${WORDS_RELAY_QUIC[@]}" "--" "${WORDS_RELAY_TCP[@]}" <<'PYWORDS' || exit 1
import sys
n = int(sys.argv[1])
rest = sys.argv[2:]
cut = rest.index("--")
runs = {"quic": rest[:cut], "tcp": rest[cut + 1:]}
for t, words in runs.items():
    if len(words) != n - 1:
        print(f"FAIL: [{t}] the relay recorded {len(words)} word-string(s) for {n-1} hops — a hop "
              f"that produced none would make the distinctness check below vacuous",
              file=sys.stderr)
        sys.exit(1)
    if any(not w.strip() for w in words):
        print(f"FAIL: [{t}] a hop recorded an EMPTY word-string, so nothing was compared for it",
              file=sys.stderr)
        sys.exit(1)
    if len(set(words)) != len(words):
        dupes = [w for w in set(words) if words.count(w) > 1]
        print(f"FAIL: [{t}] two hops of one relay derived the SAME verification words {dupes!r}. "
              f"Every hop here shares a ceremony, a record and a convener, so a repeat means the "
              f"binding comes from one of those rather than from the channel — and two parties "
              f"reading the same four words at different hops cannot tell the hops apart.",
              file=sys.stderr)
        sys.exit(1)
    print(f"[{t}] {len(words)} hops, {len(set(words))} distinct verification strings")
# And the two relays are different ceremonies, so no string may cross between them either.
overlap = set(runs["quic"]) & set(runs["tcp"])
if overlap:
    print(f"FAIL: a verification string appears in BOTH relays ({overlap!r}) — they are separate "
          f"ceremonies over separate channels", file=sys.stderr)
    sys.exit(1)
PYWORDS

  # The two relays really produced different documents, or one of them re-read the other's.
  cmp -s "$FINAL_QUIC" "$FINAL_TCP" \
    && fail "the two relays returned BYTE-IDENTICAL final documents — one re-read the other's result"

  decline_round
  close_out_round

  # ── P03's exit criterion, over every PROCEEDING THAT REACHED A CONCLUSION ─────
  #
  # Read after `close_out_round` and before the two clauses below it, and the placement is the
  # whole assertion — it has moved twice and both moves were forced by measurement.
  #
  # **S05h moved it later**, past `decline_round`: the end-state round is a delivery round with a
  # different payload — the same arms, the same rendezvous, the same publish — and it ran entirely
  # outside the window, so its egress was measured by nothing at all.
  #
  # **P08.S09 moved it earlier again, past `interrupted_hop` and `decoy_document`.** Those two
  # deliberately leave a proceeding UNFINISHED — one kills a party mid-frame and resumes it, the
  # other offers a substitute that is refused — and a party left waiting on a ceremony that never
  # concludes is *supposed* to reach the DHT once the link goes quiet. ADR-011's hold is
  # `lanFirstBudget` of silence, not forever: an arm that hears nothing pays one budget and
  # publishes, because a genuinely remote peer has to be reachable. Counting that as a criterion
  # failure would make the harness demand the product abandon anyone it cannot find on the link.
  #
  # **Measured, not reasoned.** Per-clause counts on a 4-party LAN run at v1.117.331, baseline 4:
  # decline_round 4, close_out_round 4, interrupted_hop 4, decoy_document **10**. All six packets
  # came from the last clause, in two ceremonies' delivery arms, named by a stack trace on
  # `ensureBootstrapped`: `armForDelivery` → `publishWhenSlow` → `publishLoop` →
  # `publishCandidates`.
  #
  # **It was red for four commits and nothing noticed, which is the part worth keeping.**
  # `decoy_document` arrived at v1.117.328 without a `--lan` run, and `CONTRIBUTING.md`'s tier-4b
  # row still said this run was "currently RED against shipped code" for a defect fixed four
  # phases earlier — so a reader who did run it had been told to expect the red. That is ADR-011's
  # own recorded lesson ("the only `--lan` run was the two-party one, so the run that existed to
  # prove P03's criterion was the one shape that could not reach the defect") repeating one clause
  # over.
  #
  # **A regression here is most likely a hold that stopped renewing**, not a new eager caller: the
  # bootstrap has an AST guard asserting it has exactly one door and the arm's half does not.
  if [ "$LAN" = "1" ]; then
    offlink_read after
    [ "$after" = "$baseline" ] \
      || fail "a $N-party LAN run emitted $((after - baseline)) packets destined off the link — P03's exit criterion says a LAN ceremony completes with NO outbound internet traffic, and this went to ZERO at P07.S05e over 16 hops and two transports. This is a REGRESSION, not a known remainder. Probe per instance: a stack trace on ensureBootstrapped names the caller, and link_report says what each end hears. Bisect by clause first — an off-link count per clause is four lines of `date` and `offlink_packets` around each call, and it is what attributed the P08.S09 red to a single one."
    # **Says only what ran (/pending 505).** This line named "an end-state round over two
    # transports and a close-out on three parties" at every N, while `decline_round` and
    # `close_out_round` both return early below four parties — so a `--lan -n 3` run claimed two
    # clauses it had skipped.
    if [ "$N" -ge 4 ]; then
      lan_tail="an end-state round over two transports and a close-out on three parties"
    else
      lan_tail="but NOT the decline's end-state round or the close-out, which need four parties and were skipped at N=$N"
    fi
    echo "[lan] $(( (N - 1) * 2 )) hops, FOUR delivery rounds (each relay runs one and re-runs it after the injected failure), $lan_tail, and nothing left the link"
  fi

  # ── The two clauses that deliberately leave a proceeding unfinished ───────────
  #
  # BELOW the reading, on purpose, and never move them above it without moving the reading too.
  # See the block above: an arm left waiting is *meant* to reach the DHT after `lanFirstBudget` of
  # silence, so these two emit off-link packets under `--lan` and are right to.
  #
  # **Each gets its own budget, because "right to" is not "any number" (/pending 363).** Moving the
  # whole-run reading above these two clauses restored an honest zero for everything that finishes
  # and left these two measured by NOTHING — a real eager caller reachable only through an
  # interrupted or refused hop would go unseen, where before it was merely drowned in noise. A
  # per-clause count is the instrument the single cumulative counter could not be.
  if [ "$LAN" = "1" ]; then
    unfinished_clause 1 interrupted_hop
    unfinished_clause 2 decoy_document
    unfinished_total
  else
    interrupted_hop
    decoy_document
  fi

  echo "PASS: $N instances, and a $N-party ceremony COMPLETED as a baton relay over BOTH"
  echo "      transports (${ELAPSED_TOTAL}s of hops): a non-signing convener carried it through"
  echo "      $(( N - 1 )) hops, each hop's document containing the previous one as a byte prefix,"
  echo "      every hop's verification string distinct, and the model's ceiling still refusing a"
  echo "      signing party a second turn."
  exit 0
fi

if [ "$LAN" = "1" ]; then
  egress_preamble

  # BOTH transports over the link, and A is told NEITHER the address nor the
  # transport — the announcement is the only thing that can carry them.
  #
  # This is the harness half of ADR-010. `-F transport=` used to be passed to both
  # sides in every mode, so tier 4 was configured past the very disagreement it
  # exists to find: B armed QUIC, A dialled whatever A was told, and they agreed
  # because somebody outside the protocol told them the same answer. The LAN runs
  # now pass it to B only.
  ceremony tcp lan "$WORK/final.lan.pdf" 1 2
  WORDS_LAN="$WORDS"
  ceremony quic lan "$WORK/final.lan.quic.pdf" 1 2
  WORDS_LAN_QUIC="$WORDS"

  offlink_read after
  [ "$after" = "$baseline" ] \
    || fail "the ceremony emitted $((after - baseline)) packets destined off the link — P03's exit criterion says a LAN ceremony completes with NO outbound internet traffic"
  echo "PASS: a ceremony completed over BOTH transports with no address and no transport (${ELAPSED_TOTAL}s of hops)"
  echo "      typed anywhere, and nothing left the link"
  echo "      words: tcp=$WORDS_LAN quic=$WORDS_LAN_QUIC"
  exit 0
fi

ceremony tcp "$SESSION_PORT" "$WORK/final.tcp.pdf" 1 2
WORDS_TCP="$WORDS"
ceremony quic "$SESSION_PORT_QUIC" "$WORK/final.quic.pdf" 1 2
WORDS_QUIC="$WORDS"

# The QUIC run really fetched ITS OWN document. /api/pdf returns B's active
# document, and after two ceremonies that is two different files — so without
# this, a second run that quietly re-read the first run's result would pass the
# signature count above and prove nothing about the second transport.
cmp -s "$WORK/final.tcp.pdf" "$WORK/final.quic.pdf" \
  && fail "the two runs returned BYTE-IDENTICAL documents — the QUIC run re-read the TCP run's result, so its signature count says nothing"

# And they are different ceremonies, so different words: identical strings would
# mean the second run replayed the first's channel binding.
[ "$WORDS_TCP" != "$WORDS_QUIC" ] \
  || fail "both ceremonies produced the same verification words ('$WORDS_TCP') — the channel binding is not per-session"

echo "PASS: a ceremony completed between two instances over BOTH transports (${ELAPSED_TOTAL}s of hops)"
echo "      tcp:  $WORDS_TCP"
echo "      quic: $WORDS_QUIC"
