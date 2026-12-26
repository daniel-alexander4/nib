# Red-proof ledger

`CONTRIBUTING.md` says every tier of the verify contract "has been **proven red at least
once** against a deliberately reintroduced defect, and that matters more than any of them
being green: a check never seen to fail can only ever report pass."

**That sentence was, until v1.108.12, backed by nothing a reader could check.** There was no
record of which defect was reintroduced, which assertion fired, or when — the evidence
existed as prose in the multiple-documents plan (since retired), scattered across phase
notes, and `verify_test.go` guarded
only that the *claim was present in the file*, not that it was true. That is the same
failure one level out, in the guard that teaches the rule.

This file is the record. Every row is a defect that was actually put back into the tree and
a check that actually failed because of it, with the message it produced where the message
is the point. A row is only added after the red was observed — never from intent.

## How to read a row

- **Defect reintroduced** — what was changed, precisely enough to do it again.
- **Check that fired** — the tier and the assertion, by name.
- **What it said** — the failure message, quoted where it carries the diagnosis.

## Re-proving a row on demand

`./build/redproof.sh <name>` replays a recorded row: it exports HEAD to a throwaway tree,
applies the row's defect as a patch, runs the named check, and **asserts the check FAILS**.
`./build/redproof.sh` with no argument lists what is recorded.

**`./build/redproof.sh --all` replays every row**, reports the whole set rather than stopping at
the first failure, and exits non-zero if any row did not re-prove. It exists because the sweep it
belongs in had no door: `verify_test.go`'s count guard can see a row that DISAPPEARS and not one
that no longer re-proves, said so in its own comment, and stayed a known gap for as long as
running the set meant hand-rolling a shell loop. The first person to actually run it found eight
invalid rows of eighty-one (v1.117.156).

**How many rows are replayable is not written here.** Ask `./build/redproof.sh` with no argument,
or read `const recorded` in `verify_test.go`. This paragraph used to state the figure, and it was
wrong every time anyone read it — "nine" while the directory held fifteen, then "nineteen" and,
further down, "117" while it held 487 (/pending 651) — because a count written into prose beside a
set that grows is a second statement of one fact, and it is the one nobody updates. The count is
guarded in `verify_test.go` as both floor and ceiling, so it **moves with the set**: left at two
while the set grew, it would have tolerated losing four of six silently, which is the same defect
as the prose count it replaced. Raising it is the tax a new row pays.

**And every replayable row is named in this file.** `TestEveryReplayableRowIsNamedInTheLedger`
fails on a `test/redproofs/<name>.sh` whose name appears nowhere here, which is the direction
`TestEveryReplayableLedgerRowNamesAFileThatExists` could not see: a row recorded as a patch and
never written down was invisible to a reader. Fifty-five were, until /pending 637 and 700; they
are indexed at the end, under the title their own `.sh` gives them. A `recorded A → B` line in a
section below is history — the count when that section was written — and is never a claim about
now.

The rest of this file is still prose. That is the honest state and the gap is the same one
named below: a row recorded as prose has been proven red **once**, and nothing re-checks it.
The four added in v1.117.20 were recorded the day their defects were caught, so unlike the
older rows their patches are known to apply to the tree they describe.

**It is not a `--fixture` switch in the product, deliberately.** The obvious shape is a flag
the app reads that turns a defect back on, and this repo has paid for that shape once already:
`toolbarStyle` shipped half-built and its default would have hidden the toolbar for every
existing vault — "a loaded gun, not inert" (v1.109.1). A switch whose whole purpose is to
break the program is the same gun with a better excuse, and it would ship in the binary users
run. So nothing is added to the product; each row is a patch against the tracked tree,
applied to a copy.

It distinguishes the two ways a replay can go wrong, because they mean opposite things:

**Three outcomes, not two.** The third was added at v1.117.2 and its absence was this file's
own V1 defect: the harness asserted only that the check exited non-zero, so a check that had
been **deleted** reported "still goes red against its own defect". Measured — `node --test
<deleted file>` exits 1, and the tier-2 row's patch touches `web/style.css` rather than the test
file, so removing the test made the row print `ok`. Any compile break or missing `node_modules`
in the exported tree does the same. Every row now records an `EXPECT` token that the real
assertion prints, a row without one is a hard error, and the replay set's size is pinned in
`verify_test.go` rather than in this sentence.

- **red, but not for its own reason** → the check no longer exists, or broke before it ran;
- **the patch did not apply** → the row is STALE; the code moved under it;
- **the patch applied and the check still passed** → the check no longer catches its own
  defect, which is this file's claim being false.

Each row's defect is generated with `git diff`, never typed: a hand-written diff gets its line
numbers wrong and then fails as "stale" for a reason that has nothing to do with the code —
the one failure this script must not invent.

**Not every row is recorded.** The replay set began at two (`empty-state-message`, tier 2;
`risky-actions-rendition`, tier 1) — enough to prove the shape, not to finish the job — and prose
rows recorded before it existed still have no patch. The rest can be added one `.sh` + `.patch`
pair at a time. Saying so is the point — a partially-mechanised ledger that claimed to be
complete would be the same failure this file exists to fix — and the count is pinned in
`verify_test.go` rather than here so that a stale sentence cannot be the only thing that knows.
`TestTheLedgerStatesNoCurrentReplayCount` fails if this preamble states one again.

---

## Tier 1 — `go test ./...`

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| No guard on any in-place rewrite door — `transformInPlace`, `runContinuousPagenum`, `watchTransform` (v1.109.33) | `TestInPlaceRewriteRefusesSignedPDF` (all three subtests) | "signed.pdf was rewritten — the signed document on disk was destroyed", and for the watch door "watch status = \"optimized\", want a skip" |
| pdfcpu stops tagging its stamps with an OCG (simulated by asking for a name it does not use) (v1.109.16) | `TestHasStampLayerSeesPdfcpuOwnStamp` | "a document stamped with page numbers reports NO stamp layer … if that stopped being true, this detector is silently answering false for every document and the double-stamp warning built on it never fires" |
| `flattenField` returns as soon as a field has children, dropping the parent's own `<value>` (v1.108.11) | `TestFlattenFieldKeepsAParentsOwnValue` | "the parent field's own value was dropped because it also has children; got `map[…]{"address.city":["Ipswich"]}`" |
| The flags cache keyed on "have I cached anything" instead of on the byte slice (v1.108.10) | `TestDocResponseFlagsCacheInvalidatesWithTheBytes` | "after the document's bytes were replaced with a flagless PDF, docResponse still reports flags …" |
| `Rendition` removed from `riskyActions` (v1.108.9) | `TestRiskyActionsCoverTheTypesThatCanRunOrHide` | names the missing type AND the count mismatch — two failures, because the list and the map are maintained separately on purpose |
| `Scan`/`StripActive` read only an action's head, not its `/Next` chain (v1.108.9) | `TestScanAndStripFollowNextChains` | "a JavaScript action behind a benign /GoTo head was not reported" |
| `StripActive` does not remove media annotations (v1.108.9) | `TestStripActiveIsAtLeastAsStrongAsRemoveFilesAndMedia` | "a Screen annotation survives StripActive but not RemoveFilesAndMedia — the stronger tier is weaker than the gentle one" |
| `eachPage` dedupes by object number, skipping a page referenced twice (v1.109.9) | `TestEachPageCountsDuplicatesAndStopsCycles` | "counted 2 times, want 3 — the reader shows three pages, so every finding after the duplicate is reported a page early" |
| The README's `-w` list names only optimize and sanitize (v1.109.9) | `TestREADMEListsEveryInPlaceCommand` | names all eight missing commands |
| Nested quotes uncapped (v1.109.8) | `TestDeepQuoteNestingStaysReadable` | "rendered across 6 pages — the indent consumed the wrap width" |
| `UnsupportedWith` ignores the supplied fonts (v1.109.8) | `TestUnsupportedWithHonoursTheSuppliedFonts` | lists the Thai runes as unprintable in a document that prints them |
| The session teardown is unconditional (v1.109.6) | `TestDisarmDoesNotCloseALaterSession` + `TestClearPendingDoesNotDropALaterSessionsConsent` | "a predecessor closed it — they wait for a peer that can no longer reach them" |
| `ReadAttestations` reads any `[SPKI:…]` without the kind tag (v1.109.6) | `TestCraftedReasonIsNotReadAsAnAttestation` | reports both the forged parse AND the forged `Matched` verdict |
| No handshake gate on accept (v1.109.7) | `TestAStrayConnectionDoesNotConsumeTheSession` | "a bare TCP connection that sent no TLS consumed the armed session" |
| `Record.version` unread / skew blamed always (v1.109.2) | `TestHandOffRefusalNamesTheVersionsAndOnlyBlamesASkewWhenThereIsOne` | both directions: missing versions, and a skew claimed for two identical ones |
| `toolbarStyle` removal — a strict decoder rejecting the removed key (v1.109.1) | `TestVaultWithRemovedToolbarStyleKeyStillOpens` + a probe | shows the compatibility this rests on is real rather than assumed |

## Tier 2 — `./build/jsdomtest.sh`

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The close confirm reads the four "edited since open" signals instead of a dirty flag (v1.108.7) | `a save clears the prompt, even though the server still reports undo history` | "closing straight after a successful save still prompted. Nothing has changed since the save…" |
| A new unread field added to `docResponse` (v1.108.8) | `every field of every published shape has a reader…` | listed `docResponse.lastOpKind (declared internal/server/server.go, readers: web/app.js)` |
| A whole new json-tagged shape added to `internal/server` (v1.108.8) | `the table covers every shape the packages publish` | "these json-tagged shapes are neither in PUBLISHED nor in EXCLUDED… transferReport" |
| A renamed document id, from P03 | `docid.test.mjs` | fails naming the id |
| An `UNREAD_KNOWN` entry for a field that no longer exists (v1.109.1) | `every field of every published shape has a reader…` | "UNREAD_KNOWN names fields that no longer exist on any published shape" |
| The first-run intro left as a separate stacked overlay (v1.109.4) | `firstrun.test.mjs`, three of its four | the warning shown twice, two stacked overlays, and the pitch shown to a returning user |
| Latte's own `--surface1` (#bcc0cc) restored (v1.109.19) | `--text meets AA on every surface it is set on` | "--text in the light theme is 4.39:1 on --surface1, below AA's 4.5:1 — the BODY colour is unreadable there" |
| `color: var(--blue)` put back on the active toolbar tab (v1.109.19) | `the active toolbar tab does not carry its label in --blue` | quotes the offending rule back and says why: "under AA on --surface1 in both themes; the underline is what signals active" |
| Catppuccin Latte's own `--subtext0` (#6c6f85) restored in the light theme (v1.109.18) | `BOTH muted tokens meet AA on every surface muted text sits on` | "--subtext0 in the light theme is 4.37:1 on --base, below AA's 4.5:1 for normal text" |
| The two light muted tokens collapsed onto one value (v1.109.18) | `the muted scale stays a scale` **and** `--subtext1 is the HIGHER-contrast muted token` | "the light theme's muted scale is not ordered on --mantle: --text 6.57, --subtext1 5.81, --subtext0 5.81" — two guards, because a collapse is both an ordering failure and a hierarchy failure |
| A `:empty::after` message put back into `web/style.css` (v1.109.14) | `no empty-state message is generated content` | names the offending selector and says why: "cannot be selected or copied and is not reliably announced — build a real element instead" |

## Tier 3 — `./build/uirepro.sh`

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| **None — this one was LIVE.** No `cMapUrl`, and no vendored CMap tables, so a predefined-CMap CJK document decoded to nothing (v1.109.35) | `a document using a predefined CJK CMap yields its text` | "the page reads as \"\", not \"日本語\" … Every CJK document from an office suite is unreadable, unsearchable and uncopyable in the same way". Not a reintroduced defect: it went red against shipped code and green after the tables were vendored — a before/after on the same assertion |
| `rectPoints` drops the screen-to-PDF y flip — `(1-fy1)*pageH` becomes `fy0*pageH` (v1.109.34) | `a stamp bakes where it was placed, not mirrored up the page` | "the baked stamp's centre is 0.256 down the page but it was placed at 0.740 — off by 48.4% of the page height. It is in the OPPOSITE half: the screen-to-PDF y flip in rectPoints is wrong, and every stamp, border, checkbox and circled choice bakes at the wrong end of the page." |
| The marker drag reads the ACTIVE view at fire time and `abortDrags` cannot reach the gesture (v1.108.5) | `a drag in flight when the user switches documents neither moves the flag nor records onto the new document` | "the flag moved from 334.29px to 554.29px after its document was switched away" — a measured number, which is why this row is worth more than the others |
| The placement handler acts on a pointerdown aimed at an overlay's × (v1.108.6) | `the close prompt fires from overlay history alone` — via `harness.mjs`'s `deleteMarker` | its own `=== 0` wait never completes, because the deleted flag is replaced by a new one |
| Rebuild-on-activation, the design ADR-002 refuses by name (P06) | 8 of 19 tier-3 tests | recorded at P06's close; the best red-proof in the tree at the time |
| Zoom discarded on activation (P06) | `switching away and back preserves the zoom you set` | 1375px → 1040px |
| *(not a defect — the test's own race, v1.109.23)* `switched()` is a state check that can already be true of the view being left, so the zoom test acted while a second document was still loading | probed directly: `viewerContainer-1:3p:VISIBLE viewerContainer-2:0p` at the test's first line | the fix is `settled()`, and the test now asserts the view it measures IS the view it zoomed — a recurrence fails by name instead of flaking |
| A box drawn across a page boundary is unclamped (v1.109.5) | `a redaction drag that crosses onto the next page is bounded by the page it started on` | "ends at 719.5px, past page 1's bottom edge at 524.8px — it is painted over page 2" |
| `bakedBytes` never bakes annotation storage — `getData()` unconditionally (v1.109.13) | `a form fill reaches the file on disk when you Save` | "the saved file does not carry \"typed into the form and saved\" — it is byte-identical to the 849 bytes that were there before the save, so nothing was written at all" |
| `handleFinalize` returns the baked bytes without signing them (v1.109.17) | `finalize signs the open document and writes it where you choose` | "the saved file carries no /ByteRange, so it is not signed. 2008 bytes were written — the export path ran and produced an unsigned document" |
| `markStale` neutered, so a failed render says nothing (v1.109.19) | `a render that fails after the metadata changed says so, and can be retried` | "the render failed and nothing on screen said so — the view is showing the previous version under the new document's identity, silently" |
| The stale banner never cleared on a successful reload (v1.109.19) | same test, second half | "the banner survived a successful retry, so it reports staleness that is over — and the next real one will be ignored" |
| `/api/stamps` always answers false (v1.109.16) | `a document that already carries a stamp says so before you add another` | "the page-number dialog does not warn on a document it has already stamped … adding numbers again would silently draw a second set on top of the first" |
| **None — this one was LIVE.** `.thumbacts` is `display: none` until `:hover`, so rotate/delete could not take keyboard focus at all (v1.109.16) | `rotating one page from its thumbnail turns that page` | "the rotate button cannot take keyboard focus (laid out: false, focused: false) … per-page rotate exists nowhere else in the UI" |
| **None — this one was LIVE.** Autofill wrote to `annotationStorage` and never touched the rendered input (v1.109.13) | `autofill from the saved profile visibly updates the rendered form` | "the rendered input still shows [\"typed into the form and saved\"] … ten seconds after the toast said the fields were filled". Not a reintroduced defect: the check went red against shipped code on its first run, which is the strongest form of the same evidence |
| The `pagesloaded` widest-page refine runs unconditionally, over a zoom the user set while the document was still loading (v1.109.12) | `a zoom set while the document is still loading is not thrown away` | "page 1 is 520px, not the 1375px the user zoomed it to: the fit that lands when the document finishes loading overwrote a scale the user had already chosen" |

## Tier 4 — `./build/pairrepro.sh`

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The session is dialled at a port nothing is listening on, so the ceremony never starts (v1.109.49) | the spoken-check stimulus assertion | "instance A was never shown the verification words — the ceremony reached the document exchange without the spoken check (L2)". The point is the ORDER: the harness refuses to grade the ceremony before confirming the gate happened, so a ceremony that never began cannot pass as one that completed |
| The verification is never confirmed on either side (v1.109.49) | the ceremony itself | `initiate returned HTTP 502` — the gate holds both parties and the session times out, which is the behaviour P01.S05 built |
| The server ignores the `transport` field, so both runs use TCP (v1.109.53) | the socket probe in `ceremony()` | "[quic] port 18544 answers TCP — the QUIC run is listening on a TCP socket, so it is the TCP path wearing a different label". **Everything else in that function is transport-blind** — same API calls, same words, same signature count — so without this probe the harness would report QUIC coverage it did not have |
| Both instances given the same identity (v1.109.49) | `the $N instances reported only $DISTINCT distinct identities … one key agreeing with itself` *(re-quoted 2026-08-23 — P07.S01 generalised the check to a set compared against `$N`; the two-instance wording this row used to quote is no longer in the harness, and a ledger that quotes a message nothing emits is the stale-description shape the repo rule warns about)* | **and the more interesting half: the realistic route to that state does not reach the assertion.** Pointing both instances at one home fails EARLIER — the second enrolment returns 409 because a vault already exists. The assertion was probed directly instead, by reading B's fingerprint from A, and fires. Recorded as defence-in-depth rather than as the primary guard |


## Tier 1 — `internal/udpmux` (P02.S03, the socket demultiplexer)

Nine probes, each restoring one defect the router exists to refuse. All nine went red; the
patch-applied check is not decoration — the first attempt at this battery verified the patch
with `git diff`, which is silent on an **untracked** package, so every probe reported
"did not apply" and none ran.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The router keys on `b&0x40` — the cheap discriminator, as the whole router (v1.109.51) | `TestQUICAndKRPCInterleavedOnOnePort` | `a KRPC ping on the shared port failed: after 1 tries: transaction timed out (A: {… RoutedByPeer:0 RoutedToDHT:0})` — a bencode `'d'` is routed to QUIC and every DHT query on the shared port dies |
| Everything routed to QUIC | `TestTheCheapDiscriminatorIsWrong` | "a KRPC ping did not reach the DHT view — the cheap discriminator is in the path" |
| An inbound long header ALSO learns the sender | `TestAnInboundLongHeaderTeachesNothing` | "Peers = 50 after 50 inbound long headers, want 0 — remote input is growing the table" |
| An outbound QUIC write teaches the router nothing | `TestAShortHeaderReachesQUICOnlyAfterWeHaveWrittenThere` | "Learned = 0 — the write taught the router nothing", so the steady state of every session goes to the DHT |
| An expired peer is never refreshed (the half-TTL fast path made unconditional) | `TestAPeerExpires` | "a re-written address did not become a peer again" — a session outliving `peerTTL` could never be re-learned |
| Closing one view closes the shared socket | `TestClosingOneViewLeavesTheOtherRunning` | "the shared socket died with one view" — which is what `quic.Transport.Close` or `dht.Server.Close` would do to the other protocol without the shim |
| The deadline error is not `os.ErrDeadlineExceeded` (so not `Temporary()`) | `TestADeadlineExpiresAndUnexpires` | "the deadline error is not Temporary(); quic-go's listen loop would treat a transport close as a fatal read error instead of a shutdown" |
| `SetReadDeadline` made a no-op | `TestQUICTransportCloseReturnsOverTheShim` | "quic.Transport.Close hung on the shim — its read loop was never unblocked". It would have hung **in a defer at the end of a passing test**, which is the worst place to learn it |
| A deadline that cannot be un-expired (the zero-time branch of `set` deleted) | `TestADeadlineExpiresAndUnexpires` | "a read after the deadline was reset to zero never returned" — see the vacuous-green row below, because this probe passed the first time it was run |


## Tier 1 — `internal/p2p` (P02.S04, the session core re-typed off `*tls.Conn`)

Seven probes. The re-typing moved every document-carrying entry point onto a `Channel`, so
each probe puts back a property the old signature enforced by type and the new one enforces
by check.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `Initiate` stops calling `Channel.check` (v1.109.52) | `TestAnIncompleteChannelIsRefusedByEveryEntryPoint/Initiate` | "a Channel with no peerfp did not return — it got past the boundary and blocked on the stream". **The hang is the finding**: see the vacuous-green row below |
| `check` stops caring about the exporter | the same test, all four entry points | a session would run with the spoken check bound to no channel at all |
| The core names `*tls.Conn` again | `TestTheSessionCoreDoesNotNameATransport` | "session.go names *tls.Conn … a transport type in here is D14's two-transports-one-core rule broken at the signature" |
| A fifth document-carrying entry point taking a `Channel`, with no `Verifier` | `TestL2CoversEveryDocumentCarryingEntryPoint` | "5 exported functions take a Channel or a Stream ([SendQuietly Initiate Receive SendDocument ReceiveDocument]) but 4 are pinned above" |
| The same, taking a raw `Stream` — the hole one type further down | the same guard | caught, which is why the re-based regex matches `Stream` as well as `Channel` |
| `TLSChannel` returns a fingerprint that is not the verified one | `TestBothSidesDeriveTheSameWords` | the two ends derive different words, so the spoken check fails for honest users — which is what a channel built on an unverified identity is worth |
| The document write moved before the spoken check | `TestL2NoDocumentBytesCrossBeforeBothConfirmations` | L2 itself, still firing under the new shape — the guard was re-pointed at the new signatures and re-probed rather than assumed to have survived |


## Tier 1 — `internal/p2p` (P02.S05, QUIC behind the core)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The QUIC teardown made abrupt again — `CloseWithError` without closing the stream first (v1.109.53) | `TestSessionRoundTrip/quic` (was `TestAWholeCeremonyOverQUIC`, folded in at v1.109.54) | `initiate: receive co-signed document: Application error 0x0 (remote)` — the initiator watching the finished document evaporate one frame from the end. **This was found as a real failure, not planted**: closing a QUIC connection is not the polite thing closing a TCP one is. **Re-probed against the new reader after the fold**, and the parameterisation is what makes it worth reading: `--- PASS: TestSessionRoundTrip/tcp` beside `--- FAIL: TestSessionRoundTrip/quic`, so the failure names the transport |
| The QUIC listener armed with no pin | `TestQUICRejectsAPeerThatIsNotPinned` | a third identity is handed up by Accept, which is the pinned-peer model gone on this transport |
| A transport missing from the table (v1.109.54) | `TestEveryTransportIsInTheTable` | "this package exports 2 listener constructors ([Listen QUICListen]) but the transport table has 1 entries. A transport missing from the table is one the session-logic tests never run over, and the suite stays green while covering the others" |
| The table running TCP twice, with one row labelled quic | the same guard | "transports \"tcp\" and \"quic\" share one listener — \"quic\"'s subtests are labelled for a transport they never use". See the vacuous-green row: the first draft compared names and allowed exactly this |
| `quicChannel` reports a fingerprint that is not the verified peer's | `TestAQUICSessionEstablishesAChannelOnBothEnds`, `TestSessionRoundTrip/quic` | the two ends hold the wrong peer, and the co-signature fails to cross-bind |


## Tier 5 — `./build/mcastrepro.sh` (P03.S02, link-local discovery)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The self-filter keyed on the SOURCE ADDRESS instead of the per-process nonce (v1.110.1) | `TestTwoProcessesDiscoverEachOther` | the browser discarded the *peer's* announcement as its own and timed out after 8 s. Both processes are on one host, so their datagrams arrive from the same local address — which is exactly why the nonce exists, and this is the probe that shows it rather than asserting it |
| `SO_REUSEADDR` not set on the discovery socket | the same test | the second process could not bind port 8446 at all. `net.ListenPacket` does not set it (the stdlib only does when the *bind address* is multicast, and this binds the wildcard), so without it two Nibs on one machine can never discover each other |

**Both rows above are prose, and both are about a TEST failing.** Tier 5 also makes assertions no
test can make — that the pass it saw was about discovery, and that every test it names actually
ran — and until /pending 518 none of those had been replayed: this tier had no row in
`test/redproofs/` at all, so its own greps had never been made to fail through the harness. The
two below are replayable, and both leave `go test ./...` GREEN, which is the whole point of the
tier.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `TestTwoProcessesDiscoverEachOther` stops echoing the browsing process's output — it still asserts `DISCOVERED` is in it and just consumes the evidence privately, which is what it did before v1.110.1 (`tier-five-throws-away-its-discovery-evidence`) | the harness's own evidence grep | "no process reported discovering another; the pass above is not about discovery". The test PASSES; nothing below tier 5 can tell that the pass it is reporting is no longer about the thing the tier exists for |
| `TestTwoSocketsCanShareThePort` renamed to `…CanShareTheirPort`, which is an ordinary edit (`tier-five-names-a-test-that-was-renamed`) | the per-test PASS loop built from `DISC_TESTS` (/pending 505) | "TestTwoSocketsCanShareThePort did not PASS inside the namespace — renamed, skipped, or not run; this tier names it and must see it pass". The test still exists and still passes under its new name, so `go test ./...` is green; inside the namespace the `-test.run` pattern matches nothing and the run exits 0. This is the defect the single list was written against, and the row is what shows the list works |

**Neither token contains a test name, deliberately.** The harness runs the test binaries with
`-test.v` and cats the log, so `=== RUN   TestX` and `--- PASS: TestX` are printed for every test
it names whichever way the run went — an `EXPECT` built from one would re-prove on any red at all,
including a build break. `TestNoRedProofTokenIsItsTestsName` refuses that construction for harness
rows now (/pending 518); before that it read only the `node --test <file>` and `go test -run` row
shapes and skipped all 46 harness rows, of which this is the tier that had none.

## Tier 1 — `internal/discovery` (P03.S02, interface selection)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `FlagRunning` made a filter (v1.110.1) | `TestInterfaceSelectionSkipsWhatItShould` | "docker0 was skipped, which means FlagRunning became a filter — it is degenerate on Windows and would make the selection platform-dependent". **This probe was first aimed at tier 5 and came back GREEN** — see the vacuous-green row below |


## Tier 4 `--lan` — `./build/pairrepro.sh --lan` (P03.S04, a ceremony with no address typed)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The armed side stops announcing (v1.110.3) | the LAN ceremony itself | `initiate returned HTTP 502 before any spoken check: {"error":"that peer is not announcing on this network (listened for 2s on [d0])"}`. **Discovery is load-bearing**: with no bind and no address typed, nothing else can supply one |
| `peerAddress` returns the empty address with no error | the same run | `could not connect to peer: dial tcp: missing address` — the shape of every "resolved to nothing and carried on" defect |
| The app opens a connection to 1.1.1.1 during the ceremony | the egress counter | "the ceremony emitted 2 packets destined off the link — P03's exit criterion says a LAN ceremony completes with NO outbound internet traffic" |


## Tier 1 — `internal/discovery` (P03.S05, the Windows divergences)

Both are invisible on Linux by construction, so the guards are the only thing standing
between them and a silent failure on a platform no tier can reach.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| A filter on the arrival interface (v1.110.4) | `TestNothingDecidesOnTheArrivalInterface` | "mcast.go uses the arrival interface (IfIndex). On Windows the control message is nil with a NIL ERROR, so any decision made on it silently accepts everything there" |
| One of the two `SetControlMessage` errors discarded | the same guard, after it was made to count | "1 of 2 SetControlMessage calls have their error checked" — see the vacuous-green row: at first it asked whether *any* were, and the probe passed |
| The IPv4 selection stops requiring an IPv4 address (tier 5) | `TestAnIPv6OnlyInterfaceIsSkippedForTheIPv4Group`, on a real v6-only interface in the namespace | the v4 group would be joined on an interface Windows refuses, so the two platforms would choose different interfaces — the divergence the requirement exists to remove |


## Tier 5 and tier 1 — P03's phase close (the two-agent review's findings)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The read loop stops rejecting off-link sources (v1.110.5) | `TestAnOffLinkUnicastIsDroppedByTheReadLoop`, tier 5 | an off-link unicast comes back as a peer. **The first version of this probe passed** — see the vacuous-green row: the predicate had a unit test and no test that it was wired in |
| `onLink` defaults open when no link was joined | `TestOffLinkSourcesAreRejected` | a socket that joined nothing would accept everything — the failure direction must be closed |
| Dedupe by fingerprint alone | `TestTwoHostsClaimingOneNameBothBecomeCandidates` | the impostor's address survives and the real peer's is discarded, so no caller could reach it |
| `dialAny` tries only the first candidate | `TestDialAnyTriesEveryCandidate` | "tried 1 address(es)" — returning every candidate is useless if only one is dialled |
| `check`'s no-salt refusal removed (the rule `Encode` and `Parse` share; the format is one fixed length since ADR-151, so the old datagram-cap check and its "261 bytes" message are gone) | `TestEncodeRefusesWhatParseWouldReject` | "Encode produced an announcement with no salt and Parse says <nil> — an announcer that skipped pairing.NewTag would send the same tag for the life of its identity" |
| `internal/discovery` imports the vault | `TestResolutionLivesOutsideTheDiscoveryPackage`, rewritten over the AST | the guard now checks the invariant instead of a string in a neighbouring file |


## Tier 1 — `internal/udpmux` and `internal/rendezvous` (P04.S01)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The connection-id rule removed, back to the address rule (v1.111.0) | `TestKRPCFromAQUICPeerReachesTheDHT` | the ping to a host we hold a QUIC session with times out — **this is the collision P02.S03 documented and left, driven at last** |
| An unknown connection id falls back to the address rule | the same test | the fallback must stop the moment ids are registered, or the collision survives the fix |
| Ids registered but never consulted | the same test | a table nothing reads is the address rule wearing a new name |
| One of the two `quic.Transport` constructions loses its generator | `TestBothTransportsWireTheConnectionIDGenerator` | "1 of 2 … install a connection-id generator". **The failure is silent by design** — the mux falls back so the session keeps working, and only a DHT reply from a session peer is swallowed |
| `Open` accepts a nil connection | `TestTheDHTIsNeverGivenANilConn` | `dht.NewServer` opens its OWN socket, and caveat 7 is that the probe and the session must be one socket. **This one failed against the code as first written** |
| An empty routing table truncates a good cache | `TestAnEmptyTableDoesNotTruncateAGoodCache` | one bad network day would become a permanently cold start |
| A corrupt cache is misread rather than refused | `TestACorruptCacheIsRefusedRatherThanMisread` | a partial record becomes a node at an address nobody is at |
| The hostname bootstrap made reachable | `TestBootstrapResolvesNoHostname` | D6 forbids it: a DNS lookup is a third party learning who starts a ceremony and when |


## Tier 1 and the live harness — `internal/rendezvous` (P04.S02, the self-address probe)

Ten defects reintroduced one at a time against the shipped tests, each reverted before the
next. The tenth was not reintroduced at all — it was **observed happening**, which is the
only reason the send-limiter fix exists.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The DHT view handed to `dht.NewServer` unscreened (v1.111.1) | Tier 1 — `TestTwentyOneBytesCannotKillTheProcess` | the test binary **died**: `panic: runtime error: makeslice: len out of range`, in `krpc.(*NodeAddr).UnmarshalBinary` on `dht.(*Server).serve`. 21 bytes of UDP from any host |
| `netip.AddrFromSlice`'s refusal dropped, so a truncated `ip` is believed | Tier 1 — `TestABogonSelfAddressIsRefusedUnderItsOwnCause/a_FOUR-byte_ip_field` | "rejected length=0 port=0 scope=1 … refused, but filed under the wrong cause, and a 4-byte field (silent corruption) must never be summed with a bogon" |
| `sourcePrefix` counting per node instead of per /24 and /48 | Tier 1 — `TestClassifyIsThreeValuedAndCountsSources/two_nodes_in_one_/24_are_ONE_source` | "Sources = 2, want 1 — two nodes behind one NAT are one destination; counting them as two would resolve the clause with a number that cannot answer it" |
| The largest group wins with no majority test | Tier 1 — the same test, `one_liar_against_ONE_honest_node_wins_nothing` | "Mapping = endpoint-independent, want endpoint-dependent — with two sources and no majority the honest answer is that we cannot tell" |
| One observation treated as enough to classify | Tier 1 — `TestTwoNodesAreNeededToClassify` | "Mapping = endpoint-independent with one source, want unknown — this is caveat 9's degradation to D19 cause 4" |
| `writeNodes` back to `To4()`, dropping every IPv6 node | Tier 1 — `TestTheCacheCarriesIPv6` | "writeNodes wrote 1 of 2 nodes — the v6 one was dropped, which on a v6-only host means no cache is ever written and every run is a cold start" |
| `Ping` returning `res.Err` instead of `res.ToError()` | Tier 1 — `TestAKRPCErrorReplyIsNotALiveNode` | "a node that answered with a KRPC error counted as live — the reply arrived, so the transaction succeeded" |
| The L1 guard reading parameter **names** only, as `internal/discovery`'s does | Tier 1 — `TestNothingHereCanReachAnIdentity`'s own stimulus | "the walk collected no TYPE text — it is reading names only, which is the exact hole this guard was written to close" |
| `Open` refusing to start over an unreadable cache again | Tier 1 — `TestAnUnreadableCacheIsAColdStartNotARefusalToRun` | "Open refused to start over a corrupt cache — one damaged byte in a bootstrap hint file must not be the reason Nib cannot open a document" |
| **Not reintroduced — observed.** The library's process-global `DefaultSendLimiter` (v1.111.0) | Tier 1 — `TestTheNodeCacheSurvivesARestart`, under the full package run only | "ping: after 1 tries: transaction timed out". The counters added to that failure message named it: `B mux RoutedToDHT:1` with `A mux RoutedToDHT:0` — B received the query and its reply was never sent, because `reply()` writes with `wait=false` and drops when the shared burst is gone |

### The slice's own review added five more

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The `OnQuery` gate unwired, reopening the handler door (v1.111.1) | Tier 1 — `TestAQueryWithNoArgumentsCannotKillTheProcess` | the test binary **died**: `panic: runtime error: invalid memory address or nil pointer dereference`, `dht.(*Server).handleQuery` at `server.go:540`, from 34 bytes |
| The gate refusing every query instead of malformed ones | Tier 1 — `TestAWellFormedQueryIsStillAnswered` | "no reply to a well-formed ping — a node that stops answering gets dropped from other nodes' routing tables, and our own reachability goes with it" |
| The gate counting into `Screened` rather than its own cause | Tier 1 — `TestAQueryWithNoArgumentsCannotKillTheProcess` | "Screened = 2 — these went through the decoder screen, and counting them there would merge two different doors into one number" |
| `MaxStrLen` dropped from the screen's decoder | Tier 1 — `TestAnAllocationBombIsDroppedNotDecodedTwice` | "the bomb passed the screen — the library then decodes it too"; 10 screened bombs allocated 1.3 GB |
| `0.0.0.0/8` and `240.0.0.0/4` removed from `reservedRanges` | Tier 1 — `TestIsPublishableAgainstTheRangesGoDoesNotCover` | "isPublishable(0.1.2.3) = true (IsGlobalUnicast reports true) — this becomes a candidate both sides punch hundreds of packets at" |
| A `Fingerprint` field added to an exported struct | Tier 1 — `TestNothingHereCanReachAnIdentity` | "exported type Observation names or carries an identity — L1 forbids this package holding one at all" |

## Vacuous greens caught, and how

Not red proofs — the opposite, and worth as much. Each is a check that was **passing while
measuring nothing**, found by its own setup assertion or by a deliberate probe.

| The check | Why it was vacuous | What exposed it |
|---|---|---|
| `TestAKRPCErrorReplyIsNotALiveNode`'s stimulus (P04.S02) | It called `net.DialUDP` and checked the error, labelled "the node is reachable and DOES answer". `connect(2)` on a UDP socket **sends no packet** — it succeeds against a closed port, an unbound port, and a fake node whose goroutine has already exited | the slice's own diff review. Replaced with a real send and read |
| `screen.go`'s comment, "nothing reaches the library's decoder unscreened" (P04.S02) | True, and it read as a clean bill of health for a class it half-covered. A query that decodes perfectly still killed the handler — 34 bytes | two review agents independently, and the second door was measured by fuzzing every query type rather than reasoned about |
| `observation`'s explicit `len(ip.IP)` check (P04.S02) | **Unreachable.** `netip.AddrFromSlice` already accepts 4 and 16 bytes and nothing else, so the branch below it could never run — two doors onto one refusal, one of them untestable | the red-proof pass: disabling the length check left `TestABogonSelfAddressIsRefusedUnderItsOwnCause` **green**. Collapsed to one door, which then went red |
| `build/dhtlive.sh`'s evidence block (P04.S02) | Printed **nothing**. The `sed` stripped leading whitespace but not `go test`'s `live_test.go:53: ` prefix, so no line matched and the harness reported PASS with no evidence under it | running it and reading the output instead of the exit status |
| The `internal/rendezvous` package doc's claim that "a guard enforces that" (P04.S01) | There was **no such guard** — the L1 import check existed only in `internal/discovery`. A claim about code, written in the code, reading as verification | writing the guard the comment promised |
| `TestScanAndStripFollowNextChains`' first draft asserted `bytes.Contains(pdf, "/JavaScript")` | pdfcpu writes OBJECT STREAMS, so the string is absent from a document that *does* carry the action — green whatever the strip did | a probe printing the byte presence BEFORE the strip; replaced with `annotFacts`, which walks the object graph |
| `TestStripActiveIsAtLeastAsStrongAsRemoveFilesAndMedia`' first draft used direct annotation dicts | `RemoveAnnotations` works off `ctx.PageAnnots`, filled only for annotations reached by an INDIRECT reference — so neither tier removed anything and the test passed against unfixed code | its own setup assertion, then a probe printing what each tier left |
| `test/ui/gestures.test.mjs`' cleanup loop conditioned on the tab count | `syncTabs` renders no tabs below two documents, so the loop stopped with the last document still open | 13 sibling tier-3 tests failing on the next run |
| `published.test.mjs` reported `Record.version` as read (v1.109.2) | it matched a DOC COMMENT — "see Record.Version" — not a read. Second instance of the same `strings.Contains`-over-comments hole in two sweeps, after the `.deb` guard | deleting the actual read and watching the scan still pass |
| `TestDeepQuoteNestingStaysReadable`' first draft used one short sentence | nine words emitted one rune at a time is ~45 lines, which fits on one page — so a page count could not tell fixed from unfixed | red-proving it and getting a pass |
| `firstrun.test.mjs`' first draft drove state with a `visibilitychange` event | NOTHING in app.js listens for it (P07 left that reconcile unbuilt), so the status never changed and the test "failed" against an unchanged DOM | the failure it reported was implausible |
| The keyboard-reachability assertion's first draft read `getComputedStyle(...).opacity` | a `display: none` element reports **opacity 1** — display and opacity are independent — so the assertion was green with the defect put back, and `page.focus()` does not require visibility either | probing it: the defect was restored and the test still passed. Replaced with `getClientRects().length > 0` and `document.activeElement === b`, which are what "focusable" actually means |
| `a zoom set while the document is still loading is not thrown away`' first draft used a 200-page fixture | 200 pages load fast enough that `pagesloaded` had already fired before the test could zoom — the window it exists to act inside had closed, so its final assertion could not have failed whatever the code did | its own setup assertion, which reads whether the widest-page refine has run rather than assuming it has not: "page 1 is 520px in a 1080px container — the widest-page refine has ALREADY run". Widened to 2000 pages |
| `TestCraftedReasonIsNotReadAsAnAttestation`' first draft inlined the tag-and-token check | a test of the copy, not of the code — the same shape that let a gap in `riskyActions` hide from the test built on the same map | rewritten to drive `ReadAttestations` against a really-signed document |
| The un-expiry half of `TestADeadlineExpiresAndUnexpires` (v1.109.51) | it reset the deadline to zero and then called the `arrives` helper — which sets a deadline **of its own**, and setting a FUTURE deadline recreates the channel too. So the assertion was satisfied by the helper, not by the reset under test, and stayed green with the zero-time branch of `set` deleted | probing that branch and getting a PASS. Replaced with a read that must block and then succeed: reset, start a blocking read, sleep, then send |
| The whole nine-probe battery, on its first run | its patch-applied guard was `git diff --quiet internal/udpmux/`, and `internal/udpmux/` was **untracked** — so `git diff` was silent by construction and the guard could never fire. It reported "did not apply" for all nine, which is the guard failing SAFE; a guard of the opposite polarity would have reported nine greens | the guard itself, which is why it was written before the probes rather than after |
| `TestAnIncompleteChannelIsRefusedByEveryEntryPoint`' first draft called each entry point synchronously (v1.109.52) | when `check` is weakened the call gets **past** the boundary and blocks forever writing to a pipe with nobody on the other end — so the test **hung** instead of failing. A hang reports nothing and takes the suite with it; this is the tier-2 armed-session hazard in a different package | the probe battery itself timing out on its second probe. Each call now runs with a 3-second bound and names the hang: "it got past the boundary and blocked on the stream" |
| The population-floor guard's fifth-path regex, on re-typing | it matched `^func ([A-Z]\w+)\(conn \*tls\.Conn`, and after S04 **nothing in `session.go` matches it** — it would have gone quietly to zero and compared 0 against 4, reporting a failure whose message named the wrong problem | re-basing it deliberately as part of the slice, then probing both a `Channel` and a raw `Stream` fifth path. A guard whose subject is re-typed has to be re-typed with it |
| Tier 4's second ceremony, before the socket probe (v1.109.53) | every assertion in `ceremony()` is transport-blind — the same API calls, the same four words, the same signature count — so a build that ignored the `transport` field would run TCP twice and pass. It would have reported QUIC coverage it did not have | asking what the run would do with the field ignored, then making the answer red. The probe connects to the armed port over TCP and requires success on the TCP run and failure on the QUIC one — the socket family is the one thing the app cannot self-report its way past |
| The QUIC teardown's first fix waited on BOTH sides | it was correct and cost the full 5-second grace on every ceremony, because each side waited for the other. A green suite hid it as latency rather than failure | timing the test: 5.05s, against 0.06s once the wait was made asymmetric. The protocol is what settles it — in all four entry points the listening side writes last and the dialing side reads last, so only the listener has anything owed |
| The transport table's own guard, first draft (v1.109.54) | it matched `^func ([A-Z]\w*Listen)\(`, which **cannot match `Listen` itself** — it reported one constructor where there are two and failed with a message naming the wrong problem. The same shape as P02.S04's re-typed regex, one slice later | running it. It went red on correct code, which is the cheap direction for this mistake to fall |
| The transport table's distinctness check, first draft | it compared **names**, so a table of `{"tcp", Listen, Dial}` and `{"quic", Listen, Dial}` passed: two entries, two source constructors, two distinct names, and the whole suite running over TCP twice with every subtest labelled quic. A parameterised suite is only as good as its parameters being different | asking what the guard would allow, then probing it — S2 in the tier-1 table above. Fixed by comparing `reflect.ValueOf(fn).Pointer()` |
| `build/mcastrepro.sh`'s claim to exercise the no-carrier interface case (v1.110.1) | its comment said *"a dummy interface reports UP but never RUNNING — no carrier"*, so the namespace was claimed to cover the choice not to filter on `FlagRunning`. **A dummy reports `up|broadcast|running`** — measured. A probe making `FlagRunning` a filter therefore stayed green in the namespace, and the coverage the comment claimed lived at tier 1 instead | aiming the probe at tier 5 first and getting a pass. The comment now says what the namespace cannot reach and points at the table test that can. It also records that a dummy lacks the MULTICAST flag and joins anyway, which is why the selection does not require it |
| `TestTwoProcessesDiscoverEachOther`'s evidence, before the harness guard (v1.110.1) | the test read the browser's stdout, asserted `DISCOVERED` in it, and **threw it away on success** — so `mcastrepro.sh` could not tell a pass about discovery from a pass about anything else | the harness's own "the pass above is not about discovery" guard, which failed on a passing test. Fixed by echoing the evidence with `t.Logf`: evidence a check consumes privately is evidence nobody else can audit |
| The egress counter itself, in its first form (v1.110.3) | an nft output counter in a namespace with **no default route** reads **zero after a real connect attempt** — the kernel refuses at the routing stage and the packet never reaches the output hook. "No outbound traffic" would have been true of a process trying constantly | probing the instrument before trusting it: 0 before *and* 0 after a deliberate connect to 1.1.1.1. Fixed with a black-hole default route (0 → **2**), and the harness now runs that provoke every time and **fails if the counter does not move** |
| The armed-side-announcer probe, first attempt | patched `if ann, err := startAnnouncing(...); err == nil` to `… && false`, which still **calls** `startAnnouncing` — the announcer started anyway and only the deferred close was skipped. Reported GREEN, and I nearly recorded a vacuous test | the result being implausible: discovery cannot be optional when nothing types an address. Re-probed at the function itself, where it is red |
| A probe's restore, when the run times out | the probe loop's `cp`-back never ran after a `timeout` killed it mid-iteration, so **the next run silently inherited the patch** and I misattributed its output to the following probe | the error text naming a defect the current probe could not produce. The lesson is the loop's, not the test's: a probe harness must restore in a trap, not after the command |
| `TestNothingDecidesOnTheArrivalInterface`, first version (v1.110.4) | it used `strings.Contains` over the source for `IfIndex` — and matched the **comment in `mcast.go` that explains why nothing uses it**. A guard failing on its own documentation, and the third instance of this hole here after the `.deb` guard and `published.test.mjs` | running it: it failed against correct code, naming a comment. Rewritten over the **AST**, where a selector expression exists and a comment does not |
| The same guard's `SetControlMessage` half | it asked whether such an error check existed *anywhere* in the package. There are **two** call sites, v4 and v6, so discarding one left the other satisfying it — the probe came back GREEN | probing exactly that. Now it counts call sites against checked call sites, which is the population-floor shape the repo already uses elsewhere |
| **The `--lan` egress counter was IPv6-blind** (v1.110.5) | `ip daddr` in an nft `inet` table matches **IPv4 only**, and the stimulus probe was an IPv4 connect — so it proved the counter live for exactly the family the rule could see and **could not detect its own blind spot**. Nib announces on an IPv6 group and dials whichever family the browse resolved. Measured: 0 → 2 on IPv4, **unchanged** on IPv6 | a review agent reading the rule against the probe. Fixed with a second `ip6 daddr` rule, a summed counter, and a **second stimulus probe per family** — now 0 → 2 (v4) → 4 (v6). The lesson: probing that an instrument *fires* is not probing *what it can see* |
| `TestInterfaceSelectionSkipsWhatItShould` was decided by the host's kernel | it built synthetic `net.Interface` values with indices 1–5 and passed them to `chooseInterfaces`, which calls `Addrs()` — **a kernel query by index**. The fixtures reported the *host's* interfaces' addresses; `docker0` survived only because this machine's interface 3 has one. On a CI container it would be dropped and the test would fail claiming "FlagRunning became a filter", the wrong diagnosis. Its own comment asserted the opposite and was false | measured: `net.Interface{Index: 3}.Addrs()` returns 1 address here, `{Index: 99}` returns 0. Fixed at the root — the flag decision is now `flagsAllow`, pure, and the kernel query is separate. A decision that queries the kernel cannot be table-tested |
| `TestOffLinkSourcesAreRejected` tested the predicate, not the wiring | removing `onLink`'s call from the read loop left it **green**: a predicate with no caller passes its own unit test perfectly. This is the "guard with no callers" shape, self-inflicted | the probe. Fixed by driving a real off-link datagram in the namespace, which needed a third dummy interface on a subnet the socket does not join |
| `TestResolutionLivesOutsideTheDiscoveryPackage` | it asserted a neighbouring **file contained a string** — satisfiable by a comment, or by a leftover after the guard was deleted. **Fourth instance** of this hole here, and written one file away from the third fix | a review agent. Now parses `internal/discovery` and asserts the invariant itself: that package imports no vault, sign or p2p |
| Two tests silently deleted by an edit | rewriting one test truncated the file, taking `TestARealAnnouncementResolvesToACandidate` and `TestALinkLocalCandidateCarriesItsZone` with it. `go test ./...` stayed green — **it cannot tell you a test stopped existing**, the same finding P07 recorded | `mcastrepro.sh` greps for a *specific* PASS line and reported "the resolution test did not PASS inside the namespace". A harness that names its expected tests catches what the suite cannot |
| `Stats.Resolutions`, in `internal/rendezvous`'s first draft (v1.111.0) | a counter incremented by `Add(0)` — it could only ever be zero — with a comment arguing that *made it worth asserting*. Asserting a constant proves nothing about the code meant to keep it constant. It is the vacuous instrument stated as a virtue | writing the comment and not believing it. Replaced by an AST guard over the things that can actually appear: `LookupHost`, `ResolveUDPAddr`, `GlobalBootstrapAddrs`, `NewDefaultServerConfig` |
| The same file's claim about a nil `StartingNodes` | the comment said leaving it nil "is opting into exactly what D6 forbids" — hostname bootstrap. **False.** `NewServer` fills in `Conn`, `Logger`, `Store` and `SendLimiter` and leaves `StartingNodes` alone; nil means *no bootstrap at all* (`server.go:1268`). The hostname fallback lives in `NewDefaultServerConfig`, which this code never calls | reading `NewServer` after writing the claim rather than before. Setting the field is still right — "the cache, deliberately" and "nothing, by omission" should not look identical — but for a different reason than the one written down |
| `TestKRPCFromAQUICPeerReachesTheDHT`'s first assertion point | it read `RoutedByCID` immediately after `Dial` and got 0 — because a handshake is all LONG headers and `Dial` returns the moment it completes. That is the rule having nothing yet to decide, not the rule failing | the numbers not matching the story: `RoutedLongHeader:2, RoutedByCID:0`. Fixed by writing to a stream first, which is when short headers start |
| The same test with the generator wired on ONE end | it still failed, and the reason is the finding: B's mux learns A as a QUIC peer from **its own handshake writes**, so B swallowed A's ping by the same address rule at the other end of the same exchange. **The collision is symmetric and a one-sided fix is not a fix** | wiring only the side under test, which seemed like isolation and was a hole |
| **Door three: a `get` reply carrying `k` and no `seq`** (v1.112.0) | `exts/getput.Get` dereferences `*r.Seq` at getput.go:55 inside a `&&`, after the target matches, with nothing between the operands checking it. `Seq` is `*int64, omitempty`. Unrecoverable — the deref runs on a goroutine started bare at traversal/operation.go:236. **Neither existing door sees it**: the datagram decodes perfectly, and `gateQuery` fires on queries while this is a response | removing the `killsGetHandler` branch from `screened.ReadFrom`. `TestAResponseCarryingAKeyWithNoSeqCannotKillTheProcess` fails at its stimulus assertions first — it proves door one passes the datagram and door two cannot see it *before* it grades the drop. The library's **own server guards this exact field** on the inbound `put` (server.go:578-583): the check existed and was applied in one direction only, the identical asymmetry P04.S02 found |
| The same rule written as "refuse every response" | over-blocking passes the test above perfectly and silently kills every fetch the slice exists to perform | `TestAResponseCarryingSeqIsNotRefused`. A drop rule needs its complement asserted or it is indistinguishable from a shutdown |
| **Nib as an unbounded BEP-44 store for strangers** | `ServerConfig.Store` unset installs `bep44.NewMemory()` — a bare `map[Target]*Item`, no cap, no eviction; expiry is lazy and per-target, so an attacker who puts and never gets leaves entries resident for the process lifetime | removing the `put`/`announce_peer` refusal from `gateQuery`. `TestNibDoesNotStoreOtherPeoplesData` sends a **well-formed** query — carrying its arguments dict — so only the store policy can refuse it; without that the nil-args rule would satisfy the test and it would say nothing about the policy |
| The same policy written as "refuse every query" | Nib stops participating in the DHT entirely and every test above still passes | `TestAGetQueryIsStillAnswered` |
| **`ServerConfig.Exp` unset** | not "never expire" — *expire everything immediately*. `bep44.NewWrapper(store, 0)` makes `Wrapper.Get` compute `created.Add(0).After(now)`, false for any item stored even a nanosecond ago, so it deletes and replies not-found. The 2h default lives only in `NewDefaultServerConfig`, which caveat 7 forbids | deleting the `Exp` line. `TestWeServeOurOwnPublishedRecord` fails: "we published a record and then answered a get for it with NOTHING". `dht.Server.Put` writes locally before sending, so this node legitimately holds its own record and a peer's traversal may ask us for it — unset, Nib serves nobody, itself included |
| **The ceremony id bound in the preimage but never checked** | a validly-signed candidate record from ceremony one verified in ceremony two: A is in both rosters, the signature is genuine, and nothing asked which ceremony the bytes claimed. **Binding a field and checking it are two different jobs** | `TestACandidateFromAnotherCeremonyIsRefused`, which went red against this slice's own first version of `Verify` — the defect was found by the test rather than reintroduced for it |
| The candidate record's author check | removing `got != want` from `Verify` lets a roster member publish as another party | `TestAnInvitedPartyCannotPublishAsAnother`. Its stimulus is the point: B seals at A's salt with keys B legitimately holds, and the record **decrypts cleanly** — asserted before the refusal is graded, so the test cannot pass by the seal having failed |
| The expiry moved outside the preimage | any secret-holder strips the expiry and re-seals, extending a stale endpoint indefinitely | `TestAnExpiredCandidateIsRefused` asserts both halves: an expired record is refused, **and** moving `Expires` forward invalidates the signature rather than extending the record |
| Both ECDSA preimages without a domain tag | `sign.SignDigest` signs a bare digest and does not know what it means, so two message types under one identity key are two things one signature can satisfy | `TestTheTwoPreimagesCannotBeConfused`. No collision is demonstrated; the tag makes the question unrepresentable for one chunk, and `FormatVersion` bumped to 2 so a v1 record fails with a version sentence instead of "the convener signature does not verify" — which would accuse a counterparty of tampering |
| The AEAD's associated data | dropping it leaves hop, salt and seq rewritable for free — all three live outside the ciphertext, and the seq is chosen by the traversal | `TestTheSealIsBoundToItsHopSaltAndSeq` |
| `RecordKey` without the hop | per-hop *addressing* shipped at P01.S07; per-hop *encryption* did not, so one key decrypted every hop and **D30's own P05 clause — "a party cannot read the candidates of a hop it is not in" — was unsatisfiable by construction** | `TestTheSecretKeysEverythingAndKeysThemDifferently`, extended. Free to fix here: `RecordKey` had zero non-test callers |
| An unkeyed BEP-44 salt | the salt travels in cleartext in every put and is held by every storing node. A salt that was the party's fingerprint would make the public DHT a **searchable index of Nib identities** — a fingerprint is the permanent pin people hand out on a card | the same test, asserting the salt does not contain the fingerprint verbatim and that two parties differ |
| `res.V` treated as the published record | `getput.GetResult.V` is **raw bencode** (the server fills it with `bencode.MustMarshal`), so using it directly glues a length prefix to the front — which would decrypt to nothing and read as "the peer published garbage" | `TestAPublishedRecordIsRetrievableByThePeer` |
| A `bep44.Put` not re-signed after the traversal picks the seq | `seq` is inside the signed preimage and `getput.Put` hands the callback the highest seq **unincremented**; returning it unchanged with different bytes is refused by every remote node *and* by our own store, silently | the same test. Confirms the `SeqToPut` trap is real, not theoretical |
| An over-size record | `bep44.Check` refuses over 1000 **bencoded** bytes inside our own store, inside `dht.Server.Put`, **before any datagram is sent**; `getput.Put` then logs a warning per node and returns nil. The record simply never leaves the machine | `TestAnOversizeRecordIsRefusedBeforeItIsSilentlyDropped`, which also asserts the fake storer received **zero** puts |
| The L1 guard's blindness to `ed25519.PrivateKey` | the alternation matched `ed25519.PublicKey` via `publickey` but not `PrivateKey`, `Seed` or `[32]byte` — so the natural **write** signature for a BEP-44 publisher passed the guard written to keep key material out of this package, while the **read** signature tripped it as a false positive. Wrong in both directions on the one change it was built for | exporting `keyPair` and watching `TestNothingHereCanReachAnIdentity` stay green. Widened with `ed25519|privatekey` — deliberately *not* `key`/`seed`/`secret`, since an opaque `seed []byte` handed in by the caller is the compliant shape L1 requires |
| **`dhtlive.sh` running one named test** | it ran `-run TestLiveSelfAddressProbe`, a single literal name, and nothing compared that to the package. A live test added later is gated behind `NIB_LIVE_DHT`, therefore skipped by `go test ./...`, therefore **executed by nothing at all** — and `verify_test.go`, this ledger and every tier stay green | a new guard in `TestVerifyContractIsTrue` that counts `TestLive*` in the package against what the harness runs. The vacuous green one level out: a harness reports a pass for the tests it happens to name |
| A counter storing only on one path | `FetchNodes` was recorded only where the fetch found **nothing**, so a *successful* fetch reported "0 nodes answered" — a false zero, in the counter whose entire job is to say whether an absent record means anything | the live harness printing the number beside a record it had just retrieved. Found by reading the output, not by a test |
| **`seq` bound into the AEAD's associated data** (v1.112.1) | BEP-44's sequence number is chosen by the publish traversal AFTER the value is sealed, so the sealer can only guess it and the reader passes what the traversal used. **Every fetched record was unopenable in production**, reporting `ErrCandidateFormat` — "this is not a candidate record this version of Nib understands" — which blames the peer's build for a number the local publisher could not observe | probing it directly: sealed at seq 1, opened at 8, refused. The whole suite missed it because all seven tests passed the literal `1` to both sides, and `TestTheSealIsBoundToItsHopSaltAndSeq` asserted that a *different* seq fails — proving the binding was strict, which is exactly what broke the publish path. Replaced by `TestASealOpensRegardlessOfSeq`, which makes the mismatch the default case |
| The roster domain tag, deleted | `RosterHash` computes its preimage inline and returns a digest, so no test could see the bytes. Removing `writeLP(rosterDomain)` left **the entire repo green** | a mutation audit. `TestTheTwoPreimagesCannotBeConfused` looked like it covered this and did not: `_ = rh` was dead, it parsed one preimage rather than two, and `candidateDomain == rosterDomain` compared two compile-time constants. Fixed by factoring `rosterPreimage` out — a function that returns a digest gives a test nothing to look at — and by one shared length-prefix builder, since three copies of it are what let the languages drift |
| `FetchNodes` stored on one path only, again | the defect the v1.112.0 commit message boasts of fixing shipped with **no instrument**. Reintroducing it left all twenty packages green; the counter appeared in no assertion anywhere, only in `Logf` text on a harness that runs when the public DHT cooperates | the same audit. Now asserted on the success path in the round trip, alongside `PublishAttempts`/`FetchAttempts`/`FetchUndecodable`, which were read by nothing at all |
| An unkeyed BEP-44 salt, in two shapes | the salt travels in cleartext in every put. Two mutants — `sha256("unkeyed-hop-N" ‖ fp)`, and one publishing sixteen **raw fingerprint bytes** — both kept the suite green, because every assertion was a *difference* assertion and any distinct-input hash satisfies those | the discriminator that was missing is one line: the same fingerprint under a **different invitation** must give a different salt. Nothing unkeyed survives it |
| Both derivations re-keyed off the PUBLIC ceremony id | `HopSeed` and `RecordKey` rebuilt from `Invitation.ID` instead of `Secret` — green. Every assertion compared two fully independent invitations whose IDs already differ, so "differently" was proved and "from the secret" never was | one invitation, one field changed. Caveat 11's 32 uniform bytes are the whole security argument; a test that cannot tell whether they are used is not testing it |
| A fingerprint in uppercase | `hex.DecodeString` accepts either case, so an uppercase roster entry was legitimate — and broke the ceremony twice: the two parties derived **different DHT salts** and never met, and had they met, `ErrCandidateAuthor` would have accused an honest counterparty of impersonation over letter case | normalising at `ParseInvitation` and deriving the salt from decoded bytes. Red-proved both halves |
| `seq + 1` on a squatted key | a roster member publishing at `math.MaxInt64` makes our increment wrap to `MinInt64` — Go wraps signed overflow silently. Every remote refuses, `getput.Put` shadows it, `Publish` returns **nil** and `published` increments having stored nothing. Turns a preemption race the honest party re-wins into a permanent block | driving it with a fake node serving a correctly-signed `MaxInt64` item |
| A cancelled lookup reported as `ErrNoRecord` | `getput.Get` sets `err = ctx.Err()` and leaves `ret` alone, so a caller's cancellation and our own expiring budget both arrived as "no record" — and incremented `FetchEmpty`, whose own doc says it must never be summed with a transport failure | `TestAnAbortedLookupIsNotAnEmptyFetch`. The ladder would have told a user their peer had not published when the truth was that we stopped asking |
| `Seal` on a record mutated after signing | `Seal` checked only that `Sig` was non-empty, so appending one candidate between `Sign` and `Seal` produced a well-formed record the peer refused as tampering **in transit** — pointing at the wrong machine entirely | `TestSealRefusesARecordModifiedAfterSigning` |
| An expiry a century out | `Verify` accepted any future instant, and `Expires` is the *entire* freshness margin, so a storing node could re-serve an endpoint for as long as the publisher felt like writing | a ceiling at the reader, because the publisher's good manners are not a property the reader can check |
| A non-canonical plaintext | the signature is verified over a preimage **re-built from the parsed struct**, so sub-second times, offset timezones and `[0:0:...:1]` all survived the round trip as different bytes than arrived. No exploit today; a signature bypass the day a weakly-canonical axis lands | requiring the re-emitted preimage to equal the consumed bytes. The doc claimed "the thing signed and the thing sent are the same bytes"; now it is true rather than nearly true |
| `MaxSealedRecord` raised 996 → 1000 | the plausible "fix the off-by-4" edit. Every ceremony test stays green and **every full record becomes silently unpublishable** — refused inside our own store before any datagram is sent, with `getput.Put` returning nil | the arithmetic asserted directly, since L1 forbids importing the package that holds the other half of it |
| The dhtlive guard, three variants | (A) narrowing `-run` back to one named test — caught. (B) narrowing it **with the correct pattern in a comment** — passed, the repo's own recurring hole, previously seen in `published.test.mjs` and a `.deb` guard. (C) the unquoted, functionally identical form — false red | matching the `go test` **invocation line** and compiling its `-run` pattern against every discovered `TestLive*` name. All three variants now behave |
| The harness's own UNREACHABLE gate, after it widened | scoped to the whole file, so a **passing** probe plus a skipped publish/fetch printed "the self-address probe is UNVERIFIED by this run" — false — suppressed the probe's evidence lines, and exited before the per-test block could report anything | running it. A gate that widens with its subject has to be re-scoped with it |
| An exported `[32]byte` in `internal/rendezvous` | the L1 pattern matches `ed25519.PublicKey` via `publickey` but cannot see a bare `[32]byte` — the literal type of a BEP-44 public key, and of what `keyPair` returns — while the widening comment implied it could | a probe exporting `HopKey() [32]byte`. Closed with a type check rather than a name check, because the whole hazard is that the type says nothing about itself. Also added a **positive control** for the pattern: nothing proved it still matched anything |
| `Stats().Responses` incremented but absent from the `Stats()` builder | the counter counted and the struct never carried it, so every reader saw zero — the "counter with no reader" shape, self-inflicted, in the fix for a vacuity finding | its own test timing out. Worth recording because the instrument caught the instrument |
| **The read-path candidate-address check** (v1.113.0) | eight bogons — `127.0.0.1:22`, `[::1]:53`, `192.168.1.1:53`, `10.0.0.1:11211`, `224.0.0.1:5353`, `255.255.255.255:9`, `100.64.0.1:123`, `1.2.3.4:0` — sealed, opened and **verified end to end**. Under the punch that is an inside-the-LAN port sweep run from the victim's own host, plus UDP reflection at 53/123/11211 | the check was added, and the FIRST test for it drove `Sign` — the write side, the one door an attacker never comes through. Deleting the read-path check left the whole repo green. Now hand-built sealed records, one per bogon, asserting the sentinel and the counter |
| `Routable` without `::/96` | `Unmap()` handles `::ffff:0:0/96` only, so IPv4-**compatible** form was undefended one prefix over: `::c0a8:101` IS 192.168.1.1, and `::7f00:1`, `::a00:1`, `::e000:1`, `::6440:1` all reported Routable — measured. The function's own doc claimed the family-crossing class was closed, and it was half closed, in the commit that closed the other half | the package's own table, added because it had none: its only coverage was a delegate test in another package that exercised `Routable` and never `Target`, `MinPort` or `SharedSpace` |
| `MinPort` with no exceptions | 443 and 80 refused. The reflection argument is entirely about UDP, but D8 races **TCP** concurrently and D14 exists for networks where outbound TCP is permitted and UDP is not — where a peer's only reachable inbound port is plausibly 443 | measured: `Target(93.184.216.34:443) == false`. Now two named exceptions, with the reasoning |
| The accumulated cap, removed | one rendezvous key yielded 18 candidates across three valid records — the per-record check cannot see a key that yields a **sequence** over a 300 s race | `TestOneKeyYieldsNoMoreThanNAcrossTheWholeRace`, which asserts its stimulus (18 offered) before grading the cap |
| Duplicate detection, removed | four copies of one address in one record admitted four times, aiming the whole per-candidate budget at one victim | `TestARepeatWithinARecordIsNotTheSameFactAsARefetch` |
| The duplicate counters, **conflated** | this is the inverse defect and it shipped in the first draft: an honest peer produced `DroppedDuplicate = 72` in a counter documented to mean *attack*, because BEP-44 serves the same value to all ~10 fetches of a race. An alarm that is always on is not an alarm | the review, then the split into `DroppedDuplicate` (within one record) and `Reoffered` (a later record) |
| `MaxRoster` on the invitation door only | a self-signed record naming 10,001 parties verified cleanly. The cap bound recipients and left the **convener** — the party that dials every hop and emits every packet — unbounded, and the convener never parses its own invitation | `TestAHostileDocumentCannotCarryAnUnboundedRoster`, driving `Record.Verify` |
| Three refusal-counter arms | `RefusedUnroutable`, `RefusedSignature` and `RefusedContext` could each be deleted with the suite green. `RefusedContext` is the cross-ceremony replay — filed as `RefusedFormat` it reads as "the peer's build is broken" instead of "a roster member is replaying across ceremonies" | one driven test each |
| The disclosure banner, reverted | `README.md` said `nib rendezvous` "publishes nothing" on the day `--self-test` started publishing — the **second** staleness of a disclosure written in this same arc, in the same document | `banner()` extracted and asserted both ways, plus an ordering test that it precedes the socket. Prose about network behaviour rots exactly like a doc comment, and nothing guarded it |
| D33's "and both sides" | the amendment made the punch budget per hop and left "across all candidates **and both sides**" untouched. Under it one hop demands 6,240 against 3,000 — a **52% shortfall**, not the ~4% the amendment itself claimed — and a budget shared between two machines has no mechanism to be shared | the review reading the amendment against its own arithmetic |
| The self-test's candidate constant | it published a signed record naming **93.184.216.34 — example.com**, a real third party, because the RFC 5737 documentation ranges that exist for this purpose are (correctly) refused by `addrscope`. Harmless only while nothing dials it, which is a property of an unfinished ladder | the review. Now the machine's own probed address, and the self-test **skips** rather than naming a stranger when the probe found none — observed doing exactly that on a run where the seed list was exhausted |
| **The PIN compare, deleted** (v1.114.0) | `subtle.ConstantTimeCompare(fp, pinnedSPKI)` in `verifyPinnedPeer` (cited by SYMBOL: the line moved twice during this very change) short-circuited to true. This is L1's whole load-bearing line — and until this slice **nothing dialled an address whose listener was not the pinned peer**, which is precisely what a lying rendezvous produces. The two existing near-misses are different attacks: one has the dialer *tricked into pinning the impostor* (the MITM case the spoken string exists for), the other has the wrong *dialer* reaching a correct listener | `TestAnAddressFromALyingRendezvousCannotSubstituteASigner`, over both transports, and `TestDialAnyWalksPastAnImpostorAndLandsOnThePinnedPeer` at the consumer. Each asserts its stimulus first — the same rig with the correct pin connects — because "refused" is otherwise satisfied by a closed port |
| D19 cause 5, reverted to the generic sentence | `"peer transport certificate is expired or not yet valid"` states two opposite facts in one sentence and names neither, and reached the user inside cause 4's "could not connect". `now`, `NotBefore` and `NotAfter` were all in hand at the refusal and discarded | `TestTheClockSkewRefusalNamesADirectionAndAMagnitude`, which also drives the direction **inverted** — a message that tells the user to fix the wrong clock is worse than the vague one it replaced |
| **A wire-derived pin at the consumer** | `resolve` rewritten to build `candidate.Fingerprint` from the announcement's name instead of the vault's pin. **Five AST guards exist in this tree and all five are producer-side**; none walked `internal/server`, and an import-shaped guard cannot work there because that package's job is to hold both halves. One wrong keyed field in one composite literal breaks L1 with nothing to notice | `TestNothingWireDerivedReachesAPin`, which finds the wire parameter by TYPE per file (so a rename cannot disarm it) and fails if it walks zero `candidate` literals |
| **The consumer-side guard, evaded four ways** (v1.114.0) | its first version inspected one keyed field in one composite literal, and a review evaded it with ordinary refactors: a local hop (`wireFP := []byte(s.Name)`), an unkeyed literal, a type alias on the parameter (`type wireSeen = discovery.Seen`), and build-then-assign. Two floors were also hollow — a type rename left the taint set empty and every check passed silently, and the `literals == 0` floor was satisfied by `resolve`'s two zero-value `candidate{}` early returns, staying green exactly when the literal it polices was gone | rewriting it as a taint to fixpoint with three floors, then re-running **all five mutants: red** |
| Cause 5 with no consumer | the typed error survived the TLS boundary and nothing recovered it, so the user read *"none answered as the pinned peer: this machine's clock is at least 1.9 hour(s) behind…"* — cause 4's headline plus a claim that is false, since the peer WAS the pinned peer | `TestAClockSkewIsNotReportedAsAPinFailure`, red without the `errors.As` lift |
| `isPinRefusal` accepting four strings | written believing QUIC surfaces the peer's TLS alert. Measured, QUIC surfaces OUR sentence tagged `(local)`, and the peer's refusal of US is `(remote): tls: bad certificate` — so the alternation matched **both directions** and could not distinguish the claim from its mirror | narrowing to the one exact string, which is present on both transports |

| **The seed filter computed and not applied** (v1.115.0) | `validateSeeds`'s result assigned to `_` instead of to `Invitation.Seeds`. **Both doors** — `Encode` and `ParseInvitation` — stayed green: the test asserted only the *count* of what was dropped, never that the surviving list was the one that travelled. A loopback or 127.0.0.1:53 seed would have ridden through an invitation that had "validated" it | `TestEachDoorAppliesTheFilteredList`, which reads back what each door actually produced |
| The dropped-seed count, removed | a partly-filtered list left no trace at all, so a recipient could not tell a three-seed invitation from a hostile eleven-seed one that had been quietly cut down | `Invitation.SeedsDropped`, and `Encode` now **refuses** rather than drops — a producer shipping fewer seeds than the convener chose is a different thing from a recipient refusing some |
| `SeedSample` shipping our own probed endpoint | the doc argued a routing table "holds other nodes, never self" — true of the table, and irrelevant, because the sampler had no filter for the address the self-probe had just established. Every invitation would have disclosed the convener's own public endpoint to every recipient and every mail server in between, which is the exact thing D6's second half is written to avoid | the filter, plus `sampleSeeds` split out as a **pure function** — its earlier test drove a live `Server`, whose hermetic table holds only loopback nodes, so the loop body never ran and `SeedSample` stubbed to `nil` kept it green |
| `addrscope.Seed` replaced by `addrscope.Target` | 80 and 443 admitted as DHT bootstrap addresses. Those two ports are the likeliest to belong to an unrelated third party's web server, and a seed is spoken to over **UDP only** — so an attacker-supplied list of them turns every recipient's cold start into unsolicited UDP at somebody's HTTPS endpoint | `TestSeedSampleFiltersAndDoesNotWatermark` against synthetic nodes |
| TRIED and USED, **conflated** (v1.115.0) | one flag for both facts, set before the retry so the closure could read it. The retry runs on the caller's context, which the first attempt may already have spent — measured: `err=context deadline exceeded, InvitationSeedsUsed=true, Nodes=0`. The operator's note then read *"this routing table came from a list the invitation's sender chose"* about a table that came from nothing at all | the split, plus `TestSeedsTriedButUselessIsNotReportedAsUsed`. The CLI note gained its **third branch** at the same time: tried-and-failed had been printing "unused (the shipped list worked)" over a machine where nothing worked |
| `saveNodes` persisting a stranger's table | an eclipse outliving the ceremony. The seeds answer, their neighbours become the cache, and every future run bootstraps from an attacker-chosen list with `Seeds 0`, `InvitationSeeds 0`, `InvitationSeedsUsed false` — **no trace on the machine of where its view of the DHT came from** | the refusal, driven live: `TestLiveInvitationSeedsRescueAMachineTheShippedListCannot` stats the cache file after a real 22-node bootstrap off invitation seeds |
| *(not a red proof — a refutation)* **F8, the concurrent-`Bootstrap` hazard** | the S06 review argued two callers could interleave across the read-modify-write of `invSeedsTried` and burn the one-shot retry without taking it. A serialising lock was added, then **removed**: deleting it left a four-goroutine test passing, and deleting `s.mu` from that same section left it passing under `-race` too — each `Bootstrap` spends seconds in its traversal, so four callers never overlap at the critical section. The test had no reach over either lock | recorded in `seeds_more_test.go` in place of the test, because a lock whose guard cannot fail is a moving part pretending to be a defence |
| **Both dial-control hooks, reverted to the stdlib vocabulary** (v1.116.0) | `IsLoopback \|\| IsPrivate \|\| IsLinkLocalUnicast \|\| IsLinkLocalMulticast \|\| IsUnspecified` — which is what they actually shipped, in two byte-identical copies, on the clients that fetch URLs out of **untrusted file content**. Ten measured classes passed: the four IPv4-compatible IPv6 forms (`::7f00:1` IS 127.0.0.1), `100.64/10`, `255.255.255.255`, `0/8`, `240/4`, benchmarking and ORCHIDv2. The reachable one is `100.64/10`, which on any carrier-NAT'd line addresses the carrier's equipment and the subscriber's own router | `TestTheDialHookRefusesWhatTheStdlibVocabularyMissed`, which asserts for **every** entry that the OLD predicate admitted it — otherwise the list silently overstates the finding — plus a public-host control, because a hook that refuses everything is an outage, not a fix |
| One hook keeping its own copy | the predicate perfect and a third implementation sitting in a dialer, which is the exact state the phase review found (the plan had named one of the copies and missed the other) | `TestBothDialHooksCallTheSharedPredicate`, an AST pass that finds dial-control hooks **by shape** — a trailing `syscall.RawConn` parameter, so a rename cannot disarm it — with a floor that fails if it finds fewer than two |
| **All four stamp sites, unescaped** (v1.116.1) | pdfcpu's `format.Text` reads `%` as a placeholder introducer. Measured against v0.13.0: `CONFIDENTIAL 100%` → `CONFIDENTIAL 100`, `50%P` → `503`, **`%v` → `v0.13.0 dev`**, `%` → empty and then a nil bounding box panic. `finalize.go:70` bakes the watermark and `:88` **signs the result**, so a user typing `%v` certifies a dependency's version string where they typed two characters | `TestStampTextKeepsWhatTheUserTyped`, which round-trips THROUGH pdfcpu rather than asserting the escaping (which would test our own `ReplaceAll`), plus `TestPdfcpuStillEatsAPercent` as a standing stimulus so the premise is re-measured every run rather than trusted from a comment. *(P02.S09: the row's figures are the v0.13.0 measurement; `TestPdfcpuStillEatsAPercent` is green on v0.16.2, so the premise holds there, and `%v` now yields `v0.16.2`, `model/version.go:25`.)* |
| `%%` believed to be an escape | **the shipped `StampTextLayer` did exactly this**, and its comment claimed it "also stops e.g. an OCR'd `%P` turning into a page count". Measured: it does not. The doubling emits one `%` and advances a **single** character, so the trailing `%` pairs with the letter anyway — `%%P` → `%3`, `%%%%P` → `%%%3`. A literal `%P` is unrepresentable through this API, and runs of two or more `%` do not round-trip either | the round-trip check itself: `stampText` renders its own output back through `format.Text` and refuses when it does not match the input. Deliberately not a table of placeholder letters — that is a second copy of pdfcpu's grammar, and `coverage.go` already records why this package asks the encoder instead |
| One stamp site bypassing the helper | there were **four** call sites and **three** policies — escape, strip (silently deleting a `%` the user typed), and nothing. The review found three of the four; the fourth was found by grepping the call sites while fixing them | `TestEveryStampSiteGoesThroughStampText`, an AST pass matching `TextWatermark` calls by shape and requiring the text argument to be a local bound from `stampText`, with a floor that fails below four sites |
| **The deadline spanning two human gates** (v1.116.2) | `exchangeDeadline` is 6 minutes, absolute, and since P01.S05 had to cover the spoken check (5 min, both roles) AND the receiver's consent (5 min). `Initiate` and `SendDocument` never re-armed. Two ordinary users each taking ~3.5 minutes — comfortably inside the windows the product advertises — blow it: the initiator's read times out AFTER the responder has co-signed and saved, so **both users have signed and only one holds the artifact**. The exact outcome `postConsentDeadline` was written to prevent, on the two entry points that fix does not cover | `TestEveryEntryPointReArmsAfterItsHumanGate`, an AST pass requiring a `SetDeadline` after each `runVerification` call, with a floor at four entry points. Until this file **`grep` returned no test anywhere referencing any of the four timeout constants** |
| `KeepAlivePeriod` left at zero | quic-go: *"If set to 0, then no keep alive is sent"* — so a QUIC session emitted **nothing** while a user read the four words, and `quicIdle` (5 min) ended the connection with a transport error in place of the session's own message. `quicIdle`'s doc said it was *"deliberately longer than the session core's own exchangeDeadline"*; it was 5 against 6 — **shorter**, and the sentence had been false since the constant was written | `TestNoBudgetSpansTwoHumanWaits`, asserting the value `quicConfig()` actually returns rather than the constant — the constant can be perfectly sized and simply not wired, which is the state the field was in for the whole life of the transport. Its first draft scanned the source for the false sentence and went red against the comment *explaining* the sentence: a guard reading its own documentation as code, a shape this repo has paid for before |
| **`handlePDF` reading `doc.data` directly** (v1.116.3) | the last of fourteen readers not going through `docBytes`, whose own doc forbids it by name: *"Every handler that reads doc.data must come through here. Reading the field directly is a data race against undo.go's `doc.data = result`."* One user with two panes: pdf.js re-renders while the other pane runs a page op | **the race detector, once `/api/pdf` was added to `TestDocumentReadRoutesRaceMutation`'s population.** That test exists because *"a guard whose population is one is not a guard for the class it appears to cover"* — and its five-route list omitted the one route still reading the field, reproducing the class-of-one shape for the last offender |
| A commit failure answering 404 | ADR-004 rule 3 is *"an id naming a document the server no longer holds is `409`, never `404`"*, and **eight** handlers answered 404 — while `undo.go`'s own contract comment still instructed *"answer 404"*, which is how eight copies stayed wrong. `web/app.js:346` reconciles on 409 and does nothing on 404, so closing one tab during a long operation on it left a tab where every action failed | `TestACommitFailureIsAlwaysA409`, an AST pass over every `if !s.commitMutation(...)` / `commitBarrier` branch with a floor at eight — a source guard rather than eight route tests, because the ninth handler written is the one it has to catch |
| `handleUndo` pushing onto redo without trimming | ADR-003 bounds the undo+redo **pair** against one global budget; `handleRedo` trimmed on its push and `handleUndo` did not. Not byte-neutral — undoing a large OCR result moves a big `doc.data` onto redo while popping a small `prev` — so the total walked past the ceiling with nothing evicting, on a budget whose purpose is that the ceiling does not scale with what the user opens | `TestUndoingPastTheBudgetEvicts`, driven through the handler rather than through `trimHistoryLocked`, because the defect was never in the trimmer — it was in one of its two callers not calling it. Asserts its stimulus (the undo really pushed bytes onto redo) before grading the total |
| **`originIsLoopback` treating an absent Origin as same-origin** (v1.116.4) | browsers send no `Origin` on sub-resource GETs, so `<img src="http://127.0.0.1:PORT/api/status">` on any open page passed `requirePublicLoopback` and reached `ensureUnlocked` → `vault.AutoSetup`. That guard was added to this exact route because *"the method-based guard let any web page the user had open trigger first-run vault creation with a plain cross-site request"* — it stopped `fetch()` (which does send Origin) and nothing else | `TestASubResourceGetCannotReachTheVault`, whose **population is the finding**: a test driving only `Origin: https://evil` passes against the shipped code, because that case was already refused. Closed with `Sec-Fetch-Site` — a forbidden header name, so page script cannot forge it — with controls for Nib's own UI, a typed URL and a client sending no metadata, since requiring `Origin` would refuse the app itself |
| `safeFetch` truncating rather than refusing | `io.LimitReader(body, maxBytes)` returned exactly `maxBytes` of a larger document with no error, so a 250 MiB URL opened as a 200 MiB corrupt PDF with `canSave` set — `LooksLikePDF` only reads the header. **The old test codified it**, asserting `len(body) == 10` for a 100-byte response | `TestSafeFetchRefusesAnOverSizeBodyRatherThanTruncating`, which also drives the boundary from both sides — a body exactly at the cap must still be returned, or the fix is an outage |
| `requireHTTPScheme` deleted | every case still errored, from `http.Transport.RoundTrip`, which refuses non-http(s) schemes itself. The test asserted `err != nil` and was green with the guard gone — **twice**, in the scheme test and the redirect test | asserting the rule's own token (`unsupported URL scheme`), which is the only thing separating our refusal from the transport's — and the difference is real: ours happens before a DNS lookup |
| `assetURL` handing on a non-http URL | its result reaches `location.assign(d.downloadUrl)` and `window.open(d.url)`, so a `javascript:` URL executes in Nib's origin, holding the CSRF token and an unlocked vault. Latent — the listing is TLS-verified to GitHub. **The function had no test at all**, and the fixture that existed used relative URLs (`"u/lin-amd64"`) that the API never returns, which is part of why the scheme was never checked | `TestAssetURLNeverHandsOnANonHTTPURL`, plus making the existing fixture absolute https so it looks like what GitHub actually sends |
| **The LAN candidate list, uncapped** (v1.116.5) | `resolve` builds a candidate from the observed source host plus the port **from the datagram payload**, so one on-link host needs **no address spoofing**: it announces the six-word name — broadcast in the clear every 500 ms, and `browsePeers`' own comment says it is not a secret — with a different port each datagram. `dialAny` then walked every one serially at 30 s inside an HTTP handler on a server with no `WriteTimeout`. Measured in the guard: 200 announcements from one host, 200 candidates | `TestOneHostCannotFloodTheCandidateList`, which asserts its stimulus (the flood really did resolve) before grading the cap, and carries the reason the cap is not 1 — a cap of one reintroduces the capture attack that returning every address exists to defeat |
| The dial walk with no total budget | a cap bounds how many candidates there are and says nothing about how long each takes. Driven against TEST-NET-3 (`203.0.113.0/24` — routable-shaped, allocated to nobody, so a dial hangs rather than being refused, which is the attacker's case; a refused connection costs nothing) | `TestDialAnyStopsEvenWithCandidatesLeft`, with **real credentials** — `TestDialAnyTriesEveryCandidate` passes nil ones, so `SessionTLS` refuses before any dial and its "2 address(es)" assertion reads `len(addrs)` rather than attempts made. Asserts the walk took at least a second first, so a credential error returning instantly cannot satisfy the bound while contacting nothing |
| **The candidate AAD binding the BUILD's version constant** (v1.116.6) | not the record's wire version, which cannot be known before decryption. The first bump would make every v1 ciphertext in flight fail `aead.Open` and surface as `ErrCandidateSealed` — *"this record was not written for this ceremony, or has been altered"* — an accusation of tampering where the truth is that two builds disagree about a format. `record.go` spends six lines refusing exactly that for the sibling format, in the same package, under D32 | `TestAVersionSkewedRecordSaysSoInsteadOfAccusingThePeer`. **Its first draft was vacuous in the same way the original defect was**: it sealed using `candidateAAD` itself, so a mutation moved both sides together and stayed green — which is precisely how the bug hid (every test passed the same literal to both ends). Rewritten to hand-build the AAD, stating the wire contract independently |
| `BindingMAC` by bare concatenation | `("a","bc")` and `("ab","c")` write identical bytes and produce one MAC, and there was no domain tag in the input — while `preimageBuilder`'s doc calls itself *"the one length-prefix encoder every signed preimage in this package uses"*, which this exception made false. Two mitigations existed and neither was written down or asserted: the key is purpose-derived, and the only roles anyone passes happen to be the same length. `role` is a free string parameter on an exported method | `TestTheBindingMACCannotBeSlidAcrossItsFieldBoundary`, with the reflection property (initiator ≠ responder) as the control so the fix cannot be satisfied by breaking determinism |
| `MatchesRecord` never comparing the convener | `RosterHash` does not bind who convened and `Record.Verify` asks only that the signer appear SOMEWHERE in the roster — so any roster member re-signs the identical roster with their own key and the record verifies, `RosterToken` is byte-identical, and `Convener()` now names them. Meanwhile `ConvenerFingerprint`'s own doc said it exists *"so a party can check the record's signer against what the invitation told them to expect"*: that check did not exist, and the field was written at two sites and read nowhere | `TestAnInvitationCatchesARecordConvenedBySomeoneElse`, which asserts three stimuli before grading — the honest pair matches, the forgery **verifies**, and the roster token is unchanged (so nothing about the record alone could have caught it) |
| `MaxSealedRecord` as a producer-only bound | `Seal` refused over 996 bytes; `Accept` handed a slice of any length to `aead.Open`, which allocates `len(ct)`. The only thing bounding it was anacrolix/dht's bencode check — in a package **L1 forbids this one from importing**, so the ceiling was a hope about a transitive dependency rather than a property of the package. Both other doors here argue the opposite in terms: *"called at BOTH doors, and that is the whole point"* and *"Refused HERE, at the parse, not at the dialer"* | `TestAnOverSizeSealedRecordIsRefusedAtTheRead`, with a record exactly at the cap as the control. It also **corrected an existing test's stimulus**: `TestAnOverCapRecordIsRefusedWhole` hand-built `MaxCandidates+50` candidates, sealing to 1,859 bytes — past BEP-44's own 1000-byte cap, so a record no peer could deliver. It was measuring the candidate cap through a stimulus that cap would never see; now `+1`, the shape an attacker actually has |
| **A vault from a NEWER Nib, opened and downgraded** (v1.116.7) | every version gate was `env.Version < 2` — a floor with no ceiling. A Version 3 vault opened, was decrypted as v2, and `save()` unconditionally rewrote `envelope{Version: 2, …}`, dropping every field this build does not know because encoding/json discards unknown keys. Reached by an ordinary user: a downgrade, a second machine, a synced folder. The vault holds the **only** copy of the signing identity | `TestAVaultFromANewerNibIsRefusedRatherThanDowngraded`, with every older format as the control — a ceiling that refuses the user's own vault is worse than the defect |
| **A font name used as a path component** | `mdpdf` documents itself as a root package other projects import, so `Font.Name` is API surface; it is joined into a path and the result is **gob-decoded**. Worse than it reads: `font.UserFontDir` is EMPTY until pdfcpu's config initialises, so the join is relative to the process working directory | `TestAFontNameCannotEscapeTheFontDirectory`, and getting it to have reach took **three attempts**, each recorded because each is a distinct vacuity: (1) asserting `installedFallback` — its `os.Stat` fails with ENOENT on a traversal path anyway, so removing the guard left it green; (2) asserting `registerMetrics` without a file — same ENOENT; (3) planting a decodable file but guarding the block with `if err := os.MkdirAll(font.UserFontDir); err == nil`, which **skipped silently** because the dir is `""` — the never-exercised-subject defect, in the test written to catch it. Only the fourth version, setting `font.UserFontDir` explicitly and planting a real gob file, goes red |
| A charset-only font-name check | `"."` and `".."` are made entirely of permitted characters and are exactly the two names that traverse. Caught by the guard's own case list rather than by reasoning about it | the same test's case table |
| **`maxBlockIndent` above the content width** | the clamp cannot bound the wrap budget it exists for; past it `wrapWords` gets a negative budget and `splitWord` emits one rune per line | `TestNoBlockIndentEverExceedsTheClamp`. *(Recorded honestly: the `*ast.List` branch was missing the clamp its `*ast.Blockquote` sibling has, and both really do nest 40 deep giving an indent of 720 against a width of 468 — measured. But **no Markdown input reproduces the page-count harm for lists**: text indented far enough to sit inside the deepest item reparses as an indented code block first. The clamp is retained for symmetry and defence in depth; the test asserts the arithmetic that is true rather than manufacturing a red for a shape that does not occur.)* |
| **`nib verify` exiting 0 for content added after the last signature** (v1.116.8) | `sign.Verify` reports `State=Valid` with `AddedAfter=true`; the exit code was driven by `State` alone. The command's own help says *"Exit 2 if any file is unsigned or modified"* and **README ships `nib verify contract.pdf && echo "signature intact"`** — which printed for a document that is not wholly signed. The actor is the counterparty who returns your signed contract having appended pages, an ordinary tool-supported PDF operation | `TestVerifyExitsNonZeroForContentAddedAfterSigning`. **No test in `internal/cli` had ever built an added-after document** — `TestVerifyUnsigned` and `TestSignThenVerify` were the whole verify population, so the subject was never exercised. Asserts the fixture really is valid-plus-added-after before grading, and runs the intact control first |
| `watch` following a symlink out of the watched directory | `DirEntry.Info()` is an **Lstat**, so a symlink named `x.pdf` passed the extension filter; `watchTransform` read through it and `writeAtomic` — which calls `EvalSymlinks` — renamed over the **target**. Anyone who can drop a file into the watched directory rewrote any PDF elsewhere on disk the user can write | `TestWatchNeverFollowsASymlinkOutOfTheWatchedDirectory`, and its **first version was vacuous**: it called `scanOnce` once, and `scanOnce` only acts on the second sighting of an unchanged file ("first sight or still changing — let it settle"), so the action never ran and the traversal never had a chance to happen. Now called twice, with a regular file in the same directory as the stimulus proving the scanner acts at all |
| A browser reported as launched when it started and died | `cmd.Start()` reports only exec-level failure and `reap` explicitly discarded `Wait`'s status. A locked user-data-dir, snap confinement or an Edge policy produced a successful launch with no fallback and no diagnostic a double-clicked process can show anyone — *"I double-clicked Nib and nothing happened"* | `TestABrowserThatStartsAndDiesIsNotReportedAsSuccess`, with a still-running process as the stimulus so an `alive` that always answers false cannot pass |
| `--out-dir` and `--data` missing from the transform-flag list | `split`, `fill` and `pagenum --continuous` write through them, so `nib splt big.pdf --out-dir out` fell past the mistyped-verb guard into the desktop boot and opened a file named "splt" — the outcome that guard's own comment says it exists to prevent, for the three subcommands producing the most files | `TestAMistypedBatchVerbIsNotOpenedAsAFile`, with ordinary launches as controls so the guard cannot answer "transform" for a double-click |
| The probe verdict exiting 0 having observed nothing | *"the DHT is reachable but nothing reported our address back"* is the diagnostic failing to establish the fact it was run to establish, reported as a pass. The self-test arm one screen above already treats the same shape as non-zero, in terms | `TestTheProbeVerdictCannotReportSuccessWithoutObservingAnything`, with a healthy probe as the control |
| **The retry's nodes credited to the shipped seed list** (v1.116.9) | both bootstrap attempts added to one `bootstrapped` counter, so on the machine invitation seeds exist for — shipped list dead, seeds rescue it — `Stats()` reported `Seeds: 5, Bootstrapped: 25` and the rot alarm documented at `dht.go:96` (*"Zero while Seeds is non-zero is the rot alarm"*) read **"the shipped list worked"** on a run where every shipped address had failed. The plan defends the `Seeds` term of that comparison by name; the confounding landed on the other term | `TestTheShippedListsRotAlarmSurvivesAnInvitationRescue`, which skips rather than passes when the retry did not run or produced no table — the two states in which it would have nothing to attribute |
| **`fetchUndecodable` incremented by nothing** | `TestAValueThatIsNotBencodeIsCountedAsUndecodable` left `r.K`/`r.Sig` zero, so getput's `DoQuery` pushed nothing to `vChan`, `ret.V` stayed empty, and `Fetch` took the **fetchEmpty** path. Its assertion was `FetchUndecodable == 0 && FetchEmpty == 0` — an OR satisfied by the wrong outcome — so the counter the test is named for was unreachable and `fetchUndecodable.Add(1)` could be deleted with the suite green | rebuilt with a real ed25519 key derived from the same seed `Fetch` uses, signing the value so it survives every check between the wire and our decoder. **Raw garbage does not work and is why the first rebuild still measured nothing**: `krpc.Return.V` is raw bencode, so `bencode.Marshal` of the reply fails and the fake never answers — recording EMPTY, exactly what the old OR accepted. The value is now a bencoded *integer*: valid on the wire, and not a byte string |
| `TestSeedsTriedButUselessIsNotReportedAsUsed` asserting one half of its own name | it split into *tried* AND *not used* and checked only the second; its stimulus proved `Seed()` was called, not that the retry ran. **Deleting Bootstrap's whole retry block left it green** — seeds 1, used false, nodes 0, all as asserted | adding the `InvitationSeedsTried` assertion, and turning its "the dead seeds unexpectedly produced a table" `t.Skip` into a `Fatal`: a fixture pointing at `127.0.0.1:2` that produces a routing table means the fixture is broken, and skipping hides that. *(This is a test written earlier the same day, by the same session that is now fixing it.)* |
| **`ExportFormCSV` writing raw cells** (v1.116.10) | `csvSafe` exists with its argument written out — a cell beginning `= + - @` becomes a live formula the moment the file opens in Excel or LibreOffice — and was applied by `GridToCSV` and tested with `=HYPERLINK` and `=cmd\|' /c calc'!A0`. `ExportFormCSV` wrote AcroForm names and values unguarded, and those come from an arbitrary opened PDF: exactly as untrusted as extracted table text, same output format, same download | `TestFormCSVIsAsGuardedAsTableCSV`, which asserts the four lead characters **and** walks the function's `cw.Write` call sites with a floor — the defect was a call site skipping a guard, so a behavioural test of `csvSafe` alone would not have caught it |
| **A vendored directory or an embedded font missing from the notices** | `THIRD-PARTY-NOTICES.md` has two halves and only the Go one is reconciled (`go list -deps`). The vendored half is **hand-authored**, and `TestNoticesUpToDate` cannot see a gap in it — it compares the generator's output to the committed file, and both derive from the same hand-written list. On an AGPLv3 project distributing third-party code the failure is a licence-compliance gap with no detector | `TestEveryVendoredThingIsInTheNotices`, which checks the **directories that actually ship** — the missing external reference. Both arms red-proved. It matches the font **script** rather than the family phrase, because the Noto faces share one OFL grant under a combined heading and a stricter check cried wolf against a file that does credit them |
| The CSP comment's "every innerHTML assignment a static literal" | already false when written — `app.js` has one template interpolating a page counter. Harmless (the values are integers) but it is what the next person adding one relies on | `no innerHTML assignment takes anything but a literal or a number` in `escape.test.mjs`, red-proved by replacing that site with a user-controlled value. It uses an **allowlist of interpolated expressions** rather than a regex trying to prove a bare identifier is numeric — a regex cannot, and one that admits any identifier admits exactly what this keeps out |
| **The session mode used raw** (v1.116.11) | `if mode == sessionModeReceive`, and anything else co-signed — byte-for-byte the defect `checkTransport` was written to refuse, with sixteen lines of argument and a sibling test of nearly the same name. `"Receive"`, `"recieve"` and `"transfer"` all silently armed a **co-signing** listener for a user who asked for a one-way transfer, which is the difference between showing someone a document and putting your signing key on it. There was one constant and no Go name for the other member — the client called it `'cosign'` and Go knew it only by negation | `TestAnUnknownSessionModeIsRefusedNotSilentlyDowngraded`, with both real modes and the empty string older clients send as controls |
| A path-less document losing its name | `/api/upload`, `/api/combine` and `/api/office` patched `docResponse.Name` after the fact and stored it nowhere, so `docName(doc.path)` returned `""` and `GET /api/docs` reported that forever after. The client only assigns `originalName` when `meta.name` is truthy, so a reload rendered the tab "Untitled" and exports defaulted to "document" — the second half of the defect `/api/docs` was built to fix, which restored those documents' reachability without their identity | `TestAPathlessDocumentKeepsItsNameAcrossAReload`, which asserts the install response names it (the half that always worked) before grading the reload |
| **`TestReasonResistsTokenInjection`'s spoof, 62 hex characters** (v1.116.12) | `spkiToken` requires exactly **64** followed by `]`, so `"aaaa" + 58 zeros` could never match whether or not `safeText` stripped the brackets. Measured: with `safeText` replaced by the identity function the test still passed. It is the **only** test of `safeText`, and `safeText` is the only defence `attestation.go` names | making the spoof 64 characters — a two-character fix to a test that had been standing in for a security property since it was written. `reason()`'s two RAW interpolations (`AcceptedPeer`, `RosterHash`) now go through `safeHex` as well, since `safeText`'s doc claims "the real token is the only one that can appear" and both parsers take the FIRST match |
| *(no red proof — recorded as such)* **`sshkey.Generate`'s overwrite refusal** | `os.Stat` + `os.WriteFile` does not enforce "refuses to overwrite": WriteFile is `O_TRUNC`, so any Stat error other than `ErrNotExist` fell through to truncating what is typically `~/.ssh/id_ed25519` — the user's SSH identity **and** the key the vault's content key is sealed to. Moved to `O_CREATE\|O_EXCL` | **none, and the attempt is the entry.** The obvious probe — a key in a directory with no execute permission — has `os.Stat` fail with EACCES and then `os.WriteFile` fail with EACCES too, so the old code refused for its own reason and the test passed against it. The real difference is the TOCTOU window, which a test cannot open. The test was deleted rather than kept as a green implying coverage it does not have |
| **`Scan` and `StripActive` blind to field-level scripts** (v1.116.14) | both read `/AcroForm` only for `/XFA`. The page walk catches `/AA` and `/A` on widget ANNOTATIONS, which covers a merged field+widget dict and nothing else — so a **parent** field dict (what Acrobat produces for a multi-widget field, and §12.7.5.3's home for `/AA /K` keystroke, `/F` format, `/V` validate and `/C` calculate scripts) was never visited. A PDF whose only active content was field JavaScript scanned **clean**, and because `server/scan.go`'s residual re-scan is this same detector, StripActive then reported "all active content neutralized" with the scripts intact | `TestFieldLevelScriptsAreSeenAndStripped`, both doors red-proved separately. Its fixture asserts **two** stimuli independently of the walker under test — the parent really carries `/AA`, and no page annotation does, so it cannot pass against a shape the page walk already covered. Building it hit two pdfcpu population traps in a row: `api.ReadContext` does not populate the page tree (`PageDict` → "page not found"), and the validator refuses a form field with no `/DA`, so the fixture was not a PDF a reader would accept and the walk was never reached |
| **A second spoken check displacing the one on screen** (v1.116.15) | `setVerify` assigned unconditionally while `clearVerifyIf` beside it carries an identity guard — two halves of one invariant disagreeing. Two gates can genuinely be in flight (an armed receive session while the user posts `/api/session/send`); the second overwrote the first, the displaced goroutine sat on a channel nobody would write to until its five-minute timeout, and `respondVerify` routed the answer to whichever was current. The user cannot tell them apart: `verifyView` deliberately carries no fingerprint and no peer label, which is right for one gate and is exactly what makes two unanswerable | `TestASecondSpokenCheckCannotDisplaceTheOneOnScreen`, which asserts the incumbent is really parked first (so a `setVerify` refusing everything cannot pass) and that the seat frees after it clears (so the refusal is not a one-shot for the process) |
| **The TLS handshake on the accept path** (v1.116.15) | `Accept` did `ln.Accept()` then `TLSChannel(tc)` in one call, and the server's arm loop is a single goroutine calling it — so one TCP connection that opened and sent nothing held it for the whole 30 s `handshakeTimeout`. The listener binds `0.0.0.0:0` with its port broadcast to the multicast group every 500 ms, so ten of them consumed the entire five-minute arm window and the genuine peer was never accepted. **No scan required** | `TestAStalledPeerDoesNotBlockTheAcceptPath`, which **measures** rather than asserting survival: five stalled connections in front, genuine peer accepted in **2.1 ms**. That distinction is the finding — `TestAStrayConnectionDoesNotConsumeTheSession` already proved the session survives a stray connection and never measured that the loop was blocked, which is how the fix for the one-shot-consumption defect left this in place and untested. `internal/server/l1_test.go` had stated the property verbatim ("measured at 30 s per stalled connection, and filed as its own item") for two phases |
| **Page operations dropping the ceremony record** (v1.116.16) | `api.Collect` builds a brand-new context (`ExtractPages` → `CreateContextWithXRefTable` → `AddPages`) and migrates only the selected page dicts, the AcroForm fields whose widgets are on those pages, and `Names["Dests"]`. Everything else in the catalog is left behind — including `Names/EmbeddedFiles`, and **`nib-ceremony.json` is an attachment**, so reordering or deleting a page after `PrepareDocument` destroyed the record and the handler returned 200 | `TestPageOperationsKeepWhatIsNotPageIndexed`, both doors red-proved separately, asserting the attachment is **readable** and not merely present |
| *(a refuted premise, recorded)* the same review filed this as an **asymmetry** — *"delete → RemovePages keeps them; reorder, duplicate, split, crop and redact drop them"* | **measured: both lose them.** A five-page document carrying an outline, `/Lang` and an attachment came back `outline=false lang=false attach=false` from `Collect` **and** from `RemovePages`. The asymmetry was not real and the loss was total, which changed the fix from "make Collect behave like RemovePages" to "neither preserves document state" | the `RemovePages` arm of the same test, red on its own |
| *(a fix that failed loudly, recorded)* splicing `Names["EmbeddedFiles"]` across contexts | the obvious carry — lift the name tree from the source catalog into the destination — produces indirect refs into the **source** xref, so they dangle. It did not fail silently: the result would not re-read at all, `dict=fileSpecDict required entry=F missing`. Extract-and-re-add through the package's own primitives costs a rewrite per attachment and produces a document a reader accepts | the test asserts `ExtractAttachment` returns the original bytes, not just that `EmbeddedFiles` exists — which is what separates a carried attachment from a carried dangling reference |
| **The roster hash not binding who convened** (v1.116.17) | `RosterHash`'s exclusion list named only the six-word name and the secret, so `ConvenerCert`'s absence looked exactly like a decision — the C2 shape, where an omission and a decision are indistinguishable in code. It was not one: any roster member could re-sign an unchanged roster with their own key, `Verify` passed (it asks only that the signer appear SOMEWHERE in the roster), the hash and `RosterToken` were byte-identical, and `Convener()` then named the new signer. A verifier reading the finished document could not tell which of them convened | `TestTheRosterHashBindsWhoConvened`. It binds the **fingerprint**, not the certificate — a cert re-issued for the same key would otherwise change the token for a ceremony that has not changed — with same-identity re-signing as the control. And it asserts the forgery still **verifies**: this makes it visible, not impossible, and a test claiming refusal would describe a property the change does not have. `FormatVersion` → 3 |
| *(a stimulus the fix invalidated, recorded)* | `TestAnInvitationCatchesARecordConvenedBySomeoneElse` asserted the roster token was **unchanged** — correct at v2, and the reason `MatchesRecord` was the only thing that could catch the substitution. v3 makes the record self-describing, so the assertion inverted: the token must now differ. Both checks exist and answer different questions — "who does this record say convened" and "is that who the invitation told me to expect" | the same test, updated in place with the reasoning rather than deleted |
| **`ContentDigest` blind to `/Resources`** (v1.116.18) | the content stream is half of what is on a page. For a scan — Nib's central case — the stream is invariant boilerplate (`q W 0 0 H 0 0 cm /Im0 Do Q`) and the entire visible page is the image XObject. A party receiving a prepared contract before the first signature could swap the image bytes — clauses, amounts, the signature block — and `CheckDocument` returned clean. The function had **no test of any kind**, despite its doc making four specific measured claims | `TestContentDigestIsStableAcrossARewriteAndSeesTheImage`, which asserts **both** halves of a design in tension: stable across a rewrite (with the non-idempotence asserted as its own stimulus, or "stable" is a claim about an operation that changed nothing) and sensitive to the page image. Measured before building: the resource digest is stable across two `Optimize` passes whose raw bytes differ, so folding it in does not reintroduce the non-idempotence the function exists to avoid |
| Resource NAMES hashed but not their bytes | **the first version of the strong assertion missed this.** Emptying the hashed bodies while keeping the decode marker left the XOR-corruption test green — the marker flips 1→0 when garbage stops decoding, so corruption was caught and *substitution* was not. A substituted contract stays decodable | rewritten as two documents with the **same page geometry and different pictures**, so their content streams are byte-identical and any difference can only come from the resources. Both mutants red |
| **`Collect` carrying attachments into a REDACTION** (v1.117.0) | v1.116.16 made the page-selection primitive re-add the source's embedded files so a reorder would not destroy the ceremony record — and `RedactPages` builds its untouched runs with that primitive, so every redaction, split and page-export started shipping every embedded file. **Measured: a document carrying `original-unredacted.xlsx` came out of a redaction with `SECRET PAYROLL` readable.** `RedactPages`' contract is that the content is *"genuinely gone — not merely covered"*, and an embedded file is not covered by rasterising a page | `TestARedactionDoesNotShipTheEmbeddedOriginal`, and the sibling `TestPageOperationsKeepWhatIsNotPageIndexed` now pins **where each half lives** — `/Lang` in the primitive, attachments in an opt-in the rearrangement ops call — because fixing one of these broke the other, and a future change that moves either back has to fail one of them |
| **`ContentDigest` binding the stream body and not its dict** | `/Decode [1 0 1 0 1 0]` inverts the whole page image, `/ColorSpace` re-pointed at an all-white palette blanks it, `/Width` reinterprets the same bytes — all with an identical digest. The same attack the coverage was added to close, **one dictionary key over** | `TestContentDigestMovesOnEveryAxisAReaderCanSee`, a table so that "some mutation moves it" cannot stand in for six axes. Three arms red-proved separately |
| Page geometry not covered | `/MediaBox`, `/CropBox` and `/Rotate` were never read. Shrinking `/CropBox` excises a paragraph from what every reader displays. Not in the stated exclusion list either — simply missing | the `/CropBox` and `/Rotate` arms |
| Annotations and form values excluded on a false premise | the exclusion argued *"everything else is covered by the signatures"*. `CheckDocument` exists for the **pre-first-signature** hop, where there are none — and in that window **Nib's own operations** defeat a content-only digest: `AddNotes` writes `/Text` annotations and the form fill writes `/V` and widget `/AP`. For a contract, the form values *are* the agreement | the sticky-note arm |
| **`"Font"` in `resourceKinds` inert** | `DereferenceStreamDict` type-asserts `types.StreamDict` and errors otherwise (pdfcpu `model/xreftable.go:989` at v0.13.0; `:1218-1220` at v0.16.2, same behaviour); a page `/Font` entry is a font **dictionary**. So the loop `continue`d on every font on every page while the doc claimed fonts were folded in | `TestContentDigestSeesAPageLevelFont`. **Its own first fixture could not prove it**: pdfcpu nests a watermark's font inside a form XObject, so that assertion is carried by the recursion and dropping `"Font"` left it green — measured. An ordinary `testpdf.Text` document has the font on the page, which is the entry `resourceKinds` exists for |
| **The stream body not hashed at all** | every document-level axis is carried by the **dict** — two images of the same dimensions still differ in `/Length`. Measured: replacing `hashChunk(h, body)` with a zero-length write left the whole package green | `TestTheStreamBodyItselfEntersTheDigest`, two streams with byte-identical dicts and differing content — the one construction a document fixture cannot produce, because any real re-encode moves `/Length` too. That is the substitution that matters: a swapped page image that stays decodable and the same size |
| An indirect `/Lang` copied as the object found | `/Lang` is legally an indirect reference, and the first version assumed *"a plain string in the catalog, so it copies directly"* — writing an object number from the **source** xref into the destination catalog, which is the dangling-reference bug the same file's attachment comment warns about twelve lines below. A dict there fails `validateStringEntry`, after which every `pdfops` entry point refuses the document and the user can no longer open, save or sign it | *(no red proof — recorded: no fixture in the tree carries an indirect `/Lang`, and manufacturing one to prove a dereference is testing `DereferenceStringLiteral`. The fix is the deref itself.)* |
| **Two termination signals in one listener** (v1.117.1) | `loop` did `defer close(l.ready)` while handshake goroutines were still selecting on a send into it — up to `handshakeTimeout` later, so a **30-second window**, not an instant. A send on a closed channel is a *ready* select case that panics: after `Close` both cases were ready and Go chose pseudo-randomly (**≈50 % of every in-flight successful handshake**); after a non-close accept error `done` was never closed, so the send was the only case and it panicked **every time**. `safe.Recover` kept the process alive and leaked the connection unclosed | restoring `defer close(l.ready)` goes red under `-race`. `ready` is now never closed and `Close` is the one termination signal, so the hazard is structurally impossible rather than argued |
| `closeErr` returning the bare accept error | `runSession` exits only on `errors.Is(err, net.ErrClosed)`, so a terminal `EMFILE` made that loop spin at **100 % of a core with no syscall** — and `Close` could not rescue it, because it sets `cerr` only when `cerr` is nil, so the disarm timer fired and `closeErr` went on returning `EMFILE` forever. `runSession` never returned, its defers never ran, and the LAN announcer broadcast for the life of the process. `quicListener.Accept` already maps its equivalent, with a comment naming the same hazard | `TestATerminalAcceptErrorStillReportsNetErrClosed`, driven through a **fake listener that returns EMFILE from every Accept** — the real trigger is descriptor exhaustion and a test cannot arrange that without wrecking the machine, but the path is the one that produced the permanent spin, so it needs a driver. Asserts the loop closed the underlying listener before grading the error |
| The handshake pool unbounded | **the kernel backlog used to be this bound, and moving the handshake off the accept path removed it.** One goroutine and one fd per inbound connection for a 30 s timeout, driven by any host on the segment against a port broadcast every 500 ms, at one SYN each; a GUI process on macOS has 256 descriptors | a bound of 16 with a **blocking** acquire, so a full pool stalls the accept loop and pushes the excess back into the kernel backlog — where it was before, and where it costs Nib nothing |
| *(the six questions that had no answer)* | `Accept` after `Close`, a second `Close`, `Close` before `Accept` was ever called, `Close` with a handshake in flight, a non-`ErrClosed` accept failure, and the pool bound. **`TestAStalledPeerDoesNotBlockTheAcceptPath` uses connections that never speak, so not one of them ever reaches the statement that panicked** | `TestTheListenerTerminatesThroughExactlyOneDoor`, five subtests, plus the terminal-error test above |
| **The replay harness accepting any non-zero exit** (v1.117.2) | this file's own V1 defect, in the file that teaches V1: `redproof.sh` asserted only that `$PROVE` failed, so a check that had been **deleted** reported *"still goes red against its own defect"*. Measured: `node --test <deleted file>` exits 1, and the tier-2 row's patch touches `web/style.css` rather than the test file. Any compile break or missing `node_modules` in the exported tree does the same. *(The tier-1 row was safer only by accident — `go test -run <nonexistent>` exits 0.)* | every row now records an `EXPECT` token the real assertion prints, and the harness greps for it. Red-proved by pointing a row's `EXPECT` at a string its check never emits: the run goes red and the harness now says **"went red, but not for its own reason"**. A row with no `EXPECT` is a hard error rather than a permissive default |
| The replay set counted only in prose | `docs/red-proofs.md` says two rows are recorded; nothing counted the directory, and `redproof.sh` prints `(none)` and **exits 0** on an empty one — so deleting both pairs left the doc asserting two and the harness reporting no error. V2: a rule inventory whose count lives inside the thing it describes | `verify_test.go` now walks `test/redproofs/*.sh` with a floor, requires a matching `.patch`, and requires an `EXPECT` in each. Both arms red-proved. `build/redproof.sh` also joins the harness list that is held to exists-executable-and-named-in-the-contract — it had **no reader anywhere**, so deleting it would have taken the ledger's only mechanism with it and no tier would have noticed |
| **A prepended unresolvable attestation denying a genuine proof** (v1.117.3) | the per-attestation loop was added to stop exactly this and left the cheapest shape open: an attestation at a height **nothing resolves**. Every explorer 404s, `fetchAgreedHeader` errors, and the loop declared that terminal — refusing the document before the genuine branch was ever computed. About thirteen bytes of edit. *"The network refusal is the same for every branch"* is true of a transport failure and **false of a refusal that is about this height**, which is a property of the branch | `TestAPrependedUnresolvableAttestationDoesNotDenyAGenuineProof`, asserting both stimuli — the bogus height really does not resolve, and the genuine one really does — before grading. A fetch failure is now remembered: if no branch confirms and one failed, the error is reported (no opinion) rather than `StateInvalid` (a negative verdict never earned) |
| **A proof driving an unbounded number of outbound lookups** | `parseSequences` admits 100,000 instructions and one attestation is one, so the loop could drive that many `fetchAgreedHeader` calls — each fanning out to three explorers at two GETs apiece, from the user's IP, with `handleTimestampVerify` passing a context that has **no deadline**. ~130 KB of `.ots` for 60,000 requests: Nib as a request amplifier pointed at third parties | `TestAProofCannotDriveAnUnboundedNumberOfLookups`, with a `countingSource` because the existing httptest explorers cannot answer *"how many outbound requests did this proof cost"* — the whole question. **Both subtests caught a defect in the fix itself**: the cap first bounded `len(seen)`, which only grows on a SUCCESSFUL lookup, so 200 unresolvable heights still drove 200 fetches; and the memo subtest first used 40 *matching* attestations, which return on the first branch, so the memo was never reached and deleting it left the test green. Now: attempts are bounded, and the memo test uses non-matching tails so the loop actually iterates |
| **A dialing side's budget spanning two of the PEER's gates** (v1.117.4) | the v1.116.2 re-arm fixed the LOCAL gate and left the remote ones. `Initiate` re-arms when its own user answers — and its `readFrame` then waits on the remainder of the peer's spoken check, then the peer's consent, then the co-signature and a 128 MiB write-back. Two remote human waits against six minutes. **No attacker:** the initiator answers in five seconds, the responder takes four minutes then three — both inside the advertised windows — and the initiator times out at 6m05s while the responder co-signs at seven. Verbatim the outcome the re-arm was written to prevent, one hop out. `SendDocument` is the same shape | `TestADialingSideOutwaitsBothOfThePeersGates`, which asserts the **arithmetic** the invariant is about rather than the structure — `TestEveryEntryPointReArms…` AST-matches "is there a SetDeadline after runVerification", which is a different property and cannot see this |
| The cross-package gate coupling asserted against a copy | `internal/p2p` sizes the dialing wait from its own `PeerGateWindow` while `internal/server` enforces `sessionConsentTimeout`. Two statements of one number in two packages, and p2p **cannot** import server (the dependency runs the other way) — which is also why the drift went unnoticed | `TestTheSessionBudgetsCoverBothPeerGates`, in the package that can see both. Red-proved by widening `sessionConsentTimeout` to 9 minutes |

## v1.117.5 — the server majors batch

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| ADR-003 tier 3 | trim only the undo ring | `TestASingleDocumentsUndoConverges` — a lone document never converges |
| stamp mapping | `wroteStampTextError` widened to any error / `StampPageNumbers` back to the general 500 | `TestEveryStampProducerReportsUnrepresentableTextAsTheUsersToFix` |
| path-less names | `urlDocName` without its no-path fallback, both `name:` fields removed | `TestAPathlessDocumentIsNamedByWhereItCameFrom` |
| OCR skip | `StampTextLayer` erroring instead of skipping | `TestOCRSkipsUnrepresentableWordsRatherThanFailingTheLayer` |

The OCR row is the one worth reading. The review filed `StampTextLayer` as a fourth producer
whose error was swallowed by a 422; it is not a producer at all — it skips the word and says
why (`internal/pdfops/ocr.go`). The door added for it was dead the moment it was written, and
the test's own stimulus assertion is what said so. The row now pins the *skip* instead.

## v1.117.6 — ADR-005's byte half, at every door

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| growth cap | `byteCapLocked` removed from both commit doors | `TestGrowingAnOpenDocumentIsBoundedByTheSameCeiling` |
| one mapping | a call site mapping the error itself, at 404 | `TestACommitFailureIsAlwaysA409` |
| the guard's reach | matcher pointed at a name no call has | same test's floor of eight |

The middle row is the one the old guard could not have caught. It asserted the *string*
each of eight branches printed; it now asserts each call routes through the single door,
which is the property. The floor of eight is unchanged and is what caught the refactor
in the first place — it went red the moment the branches became calls.

## v1.117.7 — one loopback rule, and the site that ignores the port

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| `same-site` | `case "same-origin", "same-site", "none"` | `TestASubResourceGetCannotReachTheVault` — a new row: another app on another loopback port |
| bracketed v6 | the bracket strip removed | `TestLoopbackIsOneRule` |
| the name arm | `==` replaced by `HasSuffix` / `HasPrefix` / `Contains`, three separate runs | same |

The name-arm row is the one that needed a second attempt. The first mutation was `HasSuffix`
against a table row reading `localhost.evil.example` — which is a *prefix* case, so the check
stayed green and the mutation looked survivable. The table was missing `evil.localhost`
entirely. A mutation that does not go red is a statement about the test, and the first reading
of it was wrong.

## v1.117.8 — the vault: one refusal, and a check-then-act over the only copy

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| version refusal | the check moved back out of `readEnvelope` to the three callers that had it | `TestAVaultFromANewerNibIsRefusedAtEveryDoor` — Migrate, Slots, NeedsMigration |
| declared version | `save()` writing a drifted literal | `TestSaveWritesTheVersionItDeclares` |
| Create race | `O_EXCL` removed, leaving Exists → Save | `TestConcurrentCreateProducesExactlyOneVault` |
| failed Create | the placeholder's cleanup removed | `TestAFailedCreateLeavesNoVaultBehind` |

The race row is the one whose *assertion* had to be chosen carefully. Counting errors would
have passed against the shipped code, because the losers did not error — they succeeded, each
renaming a fresh content key over the last. The assertion is that exactly one call wins and
that the survivor still opens.

**Overturned:** the orphaned `.vault-*.tmp` finding. `writeFileAtomic` carries
`defer os.Remove(tmpName)` covering every error path (`internal/vault/vault.go`); only a
crash between create and rename leaves one, which no in-process cleanup can fix.

## v1.117.9 — the ceremony: a token with two implementations, and a check you delete a field to skip

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| convener check | `if i.ConvenerFingerprint != ""` restored | `TestTheConvenerCheckIsNotOptIn` |
| hex case | `!=` in place of `strings.EqualFold` | same |
| refusal cause | oversize counted as `RefusedSealed` | `TestEveryRefusalCauseIsCountedUnderItsOwnName` |
| the token's shape | `[NibRoster=` at the real producer | `TestTheRosterTokenIsWellFormedWhereItIsActuallyBuilt` |
| the forgery guard | `safeText` returning its input | same |

The last two are the point of the entry. Before this, the token's format was tested through
`ceremony.Record.RosterToken` — a **second implementation with no production caller**. The
mutation above is at `p2p.Attestation.reason`, the only producer on the real path, and the
old ceremony test would have stayed green through it. The duplicate is deleted; p2p cannot
import ceremony (ceremony's own tests import p2p, so the edge is a cycle), so the coverage
moved to the producer rather than the definition moving to the consumer.

## v1.117.10 — the rendezvous: a fix that was the mirror of its own defect

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| seeds-only retry | the shipped list emitted during the retry again | `TestTheRetryWithholdsTheShippedList` |
| aborted lookup | the abort branch made unreachable | `TestAnAbortedLookupIsNotAnEmptyFetch` |
| the counter's reader | the figure dropped from the disclosure | `TestTheDisclosureSaysHowMuchOfTheTableCameFromTheStranger` |

The first row is the entry. `TestTheShippedListsRotAlarmSurvivesAnInvitationRescue` fixed
"both attempts add to `bootstrapped`, so the rot alarm reads *the shipped list worked* on a
run where it did not" — by subtracting the retry's gains and crediting the invitation. But
the retry kept OFFERING the shipped list, so the same alarm read backwards: *the invitation
rescued this machine* on a run the shipped list rescued. The fix and the defect are the same
shape pointing opposite ways.

The second row's test is one `docs/red-proofs.md:343` has cited all along and which had
ceased to exist — a ledger row naming a check nothing runs. Rewritten rather than the
citation edited: the claim was right, the test went missing.

## v1.117.11 — the CLI: three sentences, two parsers, and a harness that named one package

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| the shipped sentences | README's "invalid or absent" enumeration restored | `TestTheShippedSentencesDescribeTheExitCodeThatShips` |
| `-h` | `discover` hand-rolling `fs.Parse` and returning 2 | `TestEveryCommandTreatsDashHTheSameWay` |
| the banner's ordering | a line appended after the Ctrl-C invitation | `TestTheBannerPrecedesTheSocket` |
| the harness's reach | `dhtlive.sh` back to one package | `TestVerifyContractIsTrue` |

Two lessons, both about the checks rather than the code.

**A dead assertion in the branch that always runs.** `TestTheBannerPrecedesTheSocket`'s
hermetic half compared indices of `"local socket"` — a string the *banner* never contains,
since that line is printed later by `runRendezvous`. `strings.Index` returned -1, the
`i >= 0` arm was never true, and the ordering check in the only branch a normal test run
reaches had no reach at all.

**The first mutation was in the wrong branch.** The banner row above came back green on the
first attempt because the mutation appended to `banner(true)` while the hermetic test drives
`banner(false)`. That was a statement about the mutation, not about the test — the second
attempt, in the right branch, went red.

## v1.117.12 — the guards: four checks that could not fail

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| innerHTML | `x.innerHTML = "<b>" + location.hash` | escape.test.mjs's innerHTML scan |
| — same | `` `x${location.hash}` `` | same |
| — same | `` `static` + location.hash `` | same |
| the notices' scope | `Bengali` dropped from the Noto heading ONLY | `TestEveryVendoredThingIsInTheNotices` |
| the notices' section | the `## Noto Sans` heading renamed | same |
| the empty token | a face named `NotoSans.ttf` | same |
| the fixture's vocabulary | `state: 'untampered'` restored | arrival.test.mjs's fixture scan |

**Three false reds, caught by running the control.** The first attempt at the notices rows
ran `TestNoticesUpToDate` — which is the *freshness* comparison, not the font loop (that is
in `TestEveryVendoredThingIsInTheNotices`). Both mutations edit the notices file, so both
went red for the byte-for-byte comparison and neither exercised the scoping at all. The
control run on the unmutated tree is what said so; without it, three rows would have been
recorded as proven against a test that never read a font.

**And one vacuous green of my own.** The first draft of the arrival assertion called
`h.window.nibTestRefreshAfterArrival?.()` — a hook that does not exist, so the optional call
no-opped and the badge kept the state a previous test had left. Rewritten as a scan over
every jsdom fixture, with the vocabulary read out of `internal/sign/verify.go` rather than
listed in the test, because a list written in a test agrees with itself.

## v1.117.13 — mdpdf: a clamp test that never called the renderer

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| the list clamp | `mdpdf.go`'s list clamp deleted | `…/list` only |
| the quote clamp | `mdpdf.go`'s quote clamp deleted | `…/quote` only |
| the nesting refusal | `refuseAbsurdNesting` call removed | `TestAbsurdNestingIsRefusedRatherThanParsedForMinutes` |
| — its quote arm | the `'>'` case removed from the depth count | same |
| — its bound | `maxNestDepth` set to 2 | same, via the controls |

`TestNoBlockIndentEverExceedsTheClamp` walked `indent += step`, applied
`if indent > maxBlockIndent` **in its own loop**, and asserted the result — proving that the
arithmetic written in the test clamps. Both real clamps could be deleted with it green. It
now renders, and each deletion fails exactly its own subtest.

Two measurement corrections while building it. The test's own comment said the page-count
harm was *"NOT reproducible for lists"*; it is reproducible for both — the fixture was a
single sentence, and 44 runes on 44 lines still fit one page. With a paragraph, deleting the
quote clamp takes the same input from **1 page to 17**. And the first list fixture gave every
level its own paragraph, so the deep case had 28 against the control's 2 and failed against
correct code — a confound, not a finding.

**Overturned:** mdpdf's "unbounded recursion". No stack overflow at 50,000 levels of quote,
list, emphasis or bracket nesting; goldmark bounds it. What the probe found instead is on the
next row.

## v1.117.14 — the platform nobody compiled for

| Row | The defect restored | The check that went red |
| --- | --- | --- |
| the Windows build | `syscall.SetsockoptInt(int(fd), …)` back inline | `TestEveryPlatformCompiles/windows` |
| the symlink | `os.ReadFile` at both watch call sites | `TestTheWatchRefusesToReadThroughASymlink` |
| `O_NOFOLLOW` | dropped from `oNoFollow` | same |
| `O_NONBLOCK` | dropped from `oNoFollow` | same, by timing out on the fifo |

`nib.exe` could not be built. `internal/discovery` passed an `int` file descriptor to
`syscall.SetsockoptInt`, which takes a `syscall.Handle` on Windows — and every tier builds
for the host, so nothing saw it. `mcast.go`'s own note had argued against "a `//go:build`
file per platform" because "a no-op sibling is the shape that already shipped one silent
defect here"; it was right about the hazard and the outcome was worse than the hazard.

Two corrections while building the watch fix. The comment first claimed `O_NOFOLLOW` is
"defined and ignored" on Windows — `GOOS=windows go build` said it is not defined at all.
And `O_NOFOLLOW` refuses a symlink but not a **fifo**, and opening a fifo for reading blocks
until a writer appears, so the regular-file check on the handle never ran: a `pipe.pdf`
dropped into a watched directory hung the loop until Ctrl-C. The test's five-second timeout
is what found it.

## v1.117.16–.19 — the discovery sweep (pending items 6–9)

Four items off the backlog, each red-proved before it closed. The tier-4 row is the one
worth reading: it is the first time this repo has put a defect back and watched a **real
ceremony between two real binaries** fail with the reported symptom.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The loopback rule removed from `startAnnouncing`** (v1.117.16) | `bind 127.0.0.1:13897 is loopback and was announced on every joined interface (err=<nil>)` — the nil error is the point: the socket really opened and the announcer really ran. Also fired for `127.0.0.2` and `::1` | `TestALoopbackBindIsNotAnnouncedOnTheLink`. Its wildcard case is the other half and asserts the refusal does NOT fire: a `startAnnouncing` that refused everything passes the loopback assertion and breaks the LAN tier outright |
| **A second `&lanAnnouncer{}` construction site** (v1.117.16) | `an announcer is built at [startAnnouncing redProofSecondDoor]` | `TestAnnouncingHasExactlyOneDoor`. ADR-009's half: a rule inside one function is worth nothing if a second site can skip it, and asserting the *text* of `startAnnouncing` would say nothing about a site written elsewhere |
| **The browse's early exit removed** (v1.117.17) | `the browse spent 3.001765252s of its 3s window after hearing its answer at ~0s` | `TestABrowseStopsOnceTheLinkGoesQuiet`, which also asserts a LOWER bound — a browse returning at the first announcement would reintroduce the capture the multi-candidate fix removed |
| **`browseQuiet` shortened to 100 ms** (v1.117.17) | `browseQuiet is 100ms and announceEvery is 500ms; a quiet period no longer than one announce period cannot outlast an announcer whose ticker is offset` | `TestBrowseQuietIsDerivedFromTheAnnouncer`, plus the offset test's own **setup** assertion refusing to run vacuously |
| **The quiet period set once, never reset** (v1.117.17) | `browse returned 2 candidates, want 3` | `TestAnAnnouncerOffsetByOnePeriodIsStillHeard`. It needs THREE announcers: two inside one window are collected even by a fixed grace period, so a two-announcer test cannot tell a quiet period from a grace period. The first draft had two and proved nothing about the reset |
| **`nib discover`'s verdict switch reordered** (v1.117.18) | `VERDICT: 0 announcements left this machine and NOT ONE came back to us. A local firewall is dropping multicast on port 8446` — about a machine where **nothing was ever sent**. A confident wrong diagnosis, pointing the user at their firewall instead of at the interface list three lines above | `TestNothingSentIsDiagnosedBeforeNothingReturned` |
| **Two of the four verdicts collapsed to one message** (v1.117.18) | `states [0 2] all print the same verdict, so the command cannot tell them apart` | `TestTheFourVerdictsAreFourDifferentMessages`. The per-branch substring table cannot see this: each collapsed branch still contains its own substring |
| **The `OffLink` line dropped from the summary** (v1.117.18) | `summary omits the counter whose value is 88` | `TestEverySummaryCounterIsPrinted`, which asserts the COUNT rather than eight labels — OffLink slipped past this summary for a whole phase, and a list of names would let the tenth counter do it again |
| **The `--seconds` guard removed** (v1.117.18) | `nib discover --seconds 0` exited **1** (a verdict about the machine) instead of **2** (a usage error) | `TestANonPositiveWindowRefusesInsteadOfDiagnosing` |
| **The announced transport ignored — `candidate.Transport` forced to `""`** (v1.117.19) | at tier 1: `the candidate's transport is ""`. **At tier 4 `--lan`, the real thing:** `FAIL: [quic] initiate returned HTTP 502 … {"error":"could not connect to peer: tried 2 address(es), none answered as the pinned peer: dial tcp [fe80::4c7e:82ff:fea6:a647%d0]:60382: connect: connection refused"}` — a TCP dial at a QUIC peer's UDP port, surfaced to the user as an unreachable peer | `TestAQUICArmedPeerIsDialledOverQUIC` (tier 1, carrying its own red proof inline: the same address with the transport the old code chose must NOT connect), and `./build/pairrepro.sh --lan`'s new QUIC run (tier 4) |

**The tier-4 row could not have existed last week.** `pairrepro.sh` passed `-F transport=`
to *both* sides in every mode, so the harness was configured past the disagreement it
exists to find, and its LAN mode ran TCP only. Both are fixed in the same change: the LAN
runs tell the armed side only, and there are now two of them. A harness that tells both
sides the answer is not testing the protocol — it is testing that two programs given the
same constant agree.

## v1.117.21 — P05.S01, the arm and what spends it

The slice moves what consumes a one-shot armed session from *"a connection completed a
handshake"* to *"a connection produced an outcome"*. That is one rule with **three** arms,
and each needed its own proof — L1 alone is satisfied by a listener that never disarms.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The old rule: any completed handshake spends the arm** | `a pinned peer that completed a handshake and then closed without producing a session consumed the arm — the user's receive is gone and the peer they are waiting for can no longer reach them, for a connection that exchanged nothing` | `TestACompletedHandshakeThatProducesNoSessionLeavesTheArmOpen`. Its sibling `TestAStrayConnectionDoesNotConsumeTheSession` cannot see this: its stray is plain TCP with junk bytes, so it never reaches the statement |
| **`armedUntil` reassigned inside the accept loop** | `` `armedUntil` is assigned 2 times; the arm deadline must be fixed once, at arm time `` and `assigned inside the accept loop (1 time(s)), so every connection that produces no session pushes the arm window out` | `TestTheArmWindowIsNotExtendedByConnectionsThatProduceNoSession`, an AST check on the routing rather than on any line's text — the behavioural form costs 5 minutes of wall clock |
| **A completed session reports "not served"** | `the listener is still armed after a completed co-signing session — one arm has served more than one session, which is the containment the session TRIPWIRE names` | `TestSessionArmReceiveSign`'s new tail. **This is the counter-arm**: without it, a `serveOneSession` that always returned false passes every "the arm survives" assertion and silently removes D22 |
| **A decline reports "not served"** | `the listener is still armed after the user declined — the peer can re-dial and ask again, and the decline was treated as a failed connection` | `TestSessionDeclineLeavesOpenDoc` and `TestSessionReceiveTransferDecline`, one per sentinel. The co-signing decline had to *become* a sentinel (`p2p.ErrCoSignDeclined`) to be distinguishable — it was a bare `errors.New("co-signing declined")` one line from a protocol error |

| **The outcome ENUMERATION restored** (the slice's own first implementation) | `the listener is STILL ARMED after the user said the verification words did not match — the man-in-the-middle signal was filed as a failed connection, so the listener retries automatically and the attacker gets another attempt with no user action and no warning` | `TestADeclinedSpokenCheckSpendsTheArm`. **The slice's review found this, not its author.** Measured at two full spoken-check rounds in 0.47 s against a listener still reporting `Armed: true` |
| **The timer reset to a full `sessionAcceptTimeout`** | `the accept timer is reset to "sessionAcceptTimeout"; it must be reset to the REMAINDER of the window fixed at arm time` | the second half of `TestTheArmWindowIsNotExtended…`, added by the review — the first half polices `armedUntil` and stays **green** against this defect, so it could fail for a renamed variable and not for the behaviour |
| **The old spend-on-handshake rule, against the racer case** | the Verify gate never appears on the connection after the abandoned one | `TestAnAbandonedConnectionIsFollowedByAWorkingSession` — the only check here that proves the server *accepted* the abandoned connection and carried on, since `p2p.Dial` returns on the CLIENT's handshake and every other assertion would pass with the accept path deleted |

**The lesson, and it is about the shape of a rule rather than a missing case.** The first
implementation *enumerated* the outcomes that spend the arm. Enumerations of this kind fail
in both directions at once and did: it omitted `ErrVerificationDeclined`, the
man-in-the-middle signal, so the listener performed on the user's behalf exactly the retry
`internal/p2p/verify.go` says must never be invited; and it *claimed* an unanswered consent
left the arm open when `Confirm` returns `accept=false, err=nil` on timeout, so that case
had always arrived as a decline. Both were confident false statements in a comment about
code three lines away. The replacement asks one question the enumeration was a proxy for —
**did this connection put anything in front of the user?** — and its default for an error
nobody anticipated is the pre-slice behaviour rather than the loosened one.

**A latent test-isolation defect surfaced by adding a file, and it was ordering that hid
it.** `startServer` gives every test a fresh `HOME` from `t.TempDir()`, and pdfcpu caches
its user-font directory in a package-level global at first use. So the first
server-starting test in the package captured a directory that stopped existing when that
test ended. It had never fired because no such test sorted before `office_test.go`;
`armsurvival_test.go` does. Fixed by pinning one `XDG_CONFIG_HOME` for the package run in
`TestMain` — the *product* is right (one process, one HOME, one font directory), the
harness was not.

## v1.117.24 — P05.S03's unmet acceptance, found by grilling P05.S04

**Three of P05.S03's seven acceptance bullets shipped unmet and none appeared in its
ledger**, because that ledger reconciled against the phase exit criteria and never against
the slice's own `Acceptance:` line. All three become live the moment a second candidate
source exists, which is exactly what S04 adds — so they were remediated first, in their own
commit, before that slice opens. The fourth row is a defect the grill found while attacking
them; the fifth is one I nearly shipped in the fix itself.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The feeder's `ctx.Done()` arm removed — back to `for c := range in`** *(replayable: `race-feed-leaks-on-win`)* | `a candidate offered AFTER the race returned was consumed, so the feed goroutine is still running: it is blocked on the input channel with no ctx arm, its close(results) will never run, and the drain goroutine leaks with it` | `TestTheFeedStopsWhenTheRaceIsWon`. **No existing test could reach this**: `dialAny` closes the channel it builds, and the one test that drives an open channel drives the LOSS path, where the deadline ends the race anyway. The WIN path with an open channel had no test at all — and that is the shape S04's DHT feed introduces |
| **The per-source cap removed, leaving only the global one** *(replayable: `race-cap-not-per-source`)* | `one source offered 12 candidates and the race reported "tried 12 address(es)"; it must dial at most 8 from a single source, or a flooding tier spends the whole budget and the honest tier is never reached` | `TestOneSourceCannotSpendTheWholeRaceBudget`, plus `TestTwoSourcesEachGetTheirShare` as the counter-arm — without it, a racer that simply lowered the global cap to 8 passes the first test and starves the second tier |
| **`safe.Recover`'s body gutted to `_ = label`** | `the panic escaped safe.Recover and reached this frame … the AST guard below is satisfied by that NAME — so if the function itself does not swallow a panic, every one of those goroutines is unprotected while the guard stays green` | `TestSafeRecoverActuallyRecovers`. `internal/safe` had **no test of any kind**; the first draft of this row let the panic kill the test binary on a raw stack — red, but not for its own reason (`redproof.sh`'s third failure mode), so the test now catches it and names it |
| **One racer goroutine's `defer safe.Recover` removed** | `lan.go:373 launches a goroutine whose first statement is not defer safe.Recover(...)` | `TestEveryDetachedGoroutineIsRecovered`. It replaces a **comment** at `lan.go` asserting the announcer was "the one `go func` in internal/server without it" — true when written, false from S03, which added four and recovered none. A sentence cannot notice a fifth goroutine. Its first draft also reported `go s.runSession(...)` as unrecovered, which is wrong — that function recovers itself one frame down — so the guard now resolves same-package callees, with a stimulus assertion that the resolution arm was actually exercised |
| **`Source: sourceLAN` dropped from `resolve`** (the defect in the fix) | `discover.go:132 builds a dialable candidate without a Source. It will be accounted to the zero-value source, so one tier spends another tier's share of the race` | `TestEveryCandidateProducerNamesItsSource`. **I shipped this and the tests stayed green**, because every test set `Source` by hand — the fixture supplying what production omits. Caught by asking who the producers were, not by running anything. The guard's own first draft then found one producer of two and said so through its stimulus assertion: the typed-address producer is `[]candidate{{…}}`, an elided literal with a nil type |

## v1.117.26 — P05.S04 T01, a live bypass in the address table

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`a.WithZone("")` removed from `addrscope.Routable`** *(replayable: `zone-bypasses-reserved`)* | `::c0a8:101%eth0 is Routable but ::c0a8:101 is not — the same address, and the only difference is a zone. 192.168.1.1 inside ::/96` and `Target accepts ::c0a8:101%eth0:5000 — a candidate record naming it would be sealed, published, opened and dialled` | `TestAZoneCannotSmuggleAnAddressPastTheReservedTable`. Each case carries its bare form as a **control**, because a table that refused everything would pass the zoned assertion and break every tier that ends in a dialable address; and the test asserts the other direction too — a zone on a genuinely global address must still be dialable, or stripping is indistinguishable from disqualifying |

## v1.117.27 — P05.S04 T02-T04, the candidate record carries its transport

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The transport chunk dropped from `preimage()`** | four round-trip tests fail together — `TestACandidateRecordSurvivesThePublishRoundTrip`, `TestAnInvitedPartyCannotPublishAsAnother`, `TestASealOpensRegardlessOfSeq`, `TestACandidateFromAnotherCeremonyIsRefused` | the canonical re-encode at the end of `parseCandidate` does the work: a plaintext whose grammar differs from what `preimage()` writes cannot equal the bytes consumed, which is the same property that makes the encoding bijective |
| **The transport range check removed** | `transport 2 refused with "this is not a candidate record this version of Nib understands", which does not name the field` — and the same for 7, 255 and 256 | `TestAnUnknownTransportByteIsRefusedNotDefaulted`. **Written because removing the check left the package GREEN**: the canonical re-encode does eventually refuse such a record, but as a non-canonical plaintext, so the refusal pointed at the wrong thing. 256 is in the table because it narrows to 0 and would read as TCP — a byte an attacker picked, silently becoming the conservative default, which is exactly what ADR-010 says an enumeration exists to prevent |
| **The version check moved back to `Verify` from `parseCandidate`** | `a version-skewed record was refused as "this is not a candidate record this version of Nib understands: version 3"; want ErrVersion, naming the version the record carries and the one this build writes` | `TestAVersionSkewedRecordSaysSoInsteadOfAccusingThePeer`, **tightened in the same change**: it accepted `ErrVersion` OR `ErrCandidateFormat`, and the second is precisely the outcome T03 removed, so it could not tell the fix from its absence. Its body was also v1-shaped against a v2 parser, which would have kept it passing on a grammar mismatch wearing a version number |

**Measured at the bump**, because the margin is now the thing to watch: 8 IPv4 candidates seal to
**701 bytes** (was 574) and the IPv6 worst case to **932 of 996** (was 806). Headroom fell 190 → 64
and the IPv6 endpoint ceiling fell 11 → 8, so the count cap and the byte cap are now coincident for
IPv6. The next axis added to this record wants a cheaper encoding, not another chunk.

## v1.117.28 — P05.S04 T05-T07, what a ceremony record means

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`MaxCeremonyLife` removed from `Record.Verify`** | `a deadline 721h0m0s ahead verified as <nil>; want ErrCeremonyTooLong. This is an externally-supplied security parameter and the plan's own rule for all four of them is that they are enforced rather than documented` | `TestACeremonyDeadlineHasACeiling`. It carries three companions the ceiling alone would get wrong: a deadline INSIDE the ceiling must verify (or the bound is indistinguishable from a blanket refusal); an EXPIRED ceremony must still verify (a signed record has to stay checkable after the proceeding ends, or the document's own evidence expires with it); and a record both forged and over-long must be reported as forged |
| **`PublishSalt()` returns the READ salt — the shape the API had before it existed** | `setup: this gate's read and publish salts are identical, so it is a one-party ceremony and cannot distinguish the two` | `TestAHopHasTwoSaltsAndTheyAreNotInterchangeable`. **The failure is caught by the test's own setup assertion**, which is the point: the one example in the tree was a one-party self-test where the two salts coincide, so every assertion about them was vacuous there |
| **The same-party guard removed from `NewCandidateGate`** | `a gate was built with one fingerprint as both ends of the hop. Every salt, key and target it derives would be self-consistent, so nothing would fail — the symptom is a counterparty who never publishes, which reads as an offline peer` | `TestAHopNeedsTwoDistinctParties` |
| **Non-adjacent parties allowed to name a hop** | `convener and bob are two apart and got hop <nil>; a hop joins adjacent parties, and letting a non-adjacent pair name one is how a convener ends up dialling a party three positions away` | `TestTheHopNumberComesFromTheSignedRoster` — criterion 19 made structural rather than remembered |

## v1.117.29 — P05.S04 T10, Close cancels and joins

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`stopLive()` removed from `Close`** | Close took 2s+, at least as long as the fake held the publish for — so it waited the operation out instead of cancelling it | `TestCloseCancelsAndJoinsAnInFlightPublish` |
| **The cancellation re-check removed from `Publish`** | `the in-flight Publish returned <nil>; want context.Canceled` | the same test. **This found a real false success**: `getput.Put` logs each node's put error and discards it, and sets its own `err` only when the GET traversal is cancelled — so a publish cancelled during the PUT phase returned nil, and a user who quit the app was told their record had been published |
| **The closed check removed from `enter`** | `a Publish started after Close was accepted. It would run against a torn-down DHT server and write into counters nobody will read again` | `TestWorkStartedAfterCloseIsRefusedRatherThanQueued` |

**Two defects in the test itself, both caught by its own red proofs coming back green.**
The first version released the held publish immediately after starting `Close`, so the publish
finished on its own within microseconds and the assertion was true whether or not `Close` waited —
**both** red proofs passed. The second asserted the join by timing, which measures the opposite of
the property: a *correct* `Close` cancels, so it returns fast. The discriminating instrument is the
release timer — hold the publish for 3 s and require `Close` to return in less.

**And a declared limit.** With cancellation prompt, `inFlight.Wait()` is not independently
red-provable: removing it does not reliably fail anything, because the publish returns within
microseconds of being cancelled either way. That assertion is a regression guard on a structural
invariant, and it says so in the test rather than implying a red it never produced.

## v1.117.30 — P05.S04 T08 + T15, the server gains a ceremony identity

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The hop taken as a constant instead of derived from the roster** | `party 1 with peer 2 derived hop 0, want 1 — the two ends of one hop must agree without negotiating` | `TestAnArmedSessionDerivesItsHopFromTheRoster`, on a THREE-party fixture: a two-party ceremony has exactly one hop and cannot distinguish a derived number from a constant |
| **A corrupt invitation treated as an absent one** | `a corrupt invitation reported "this session has no ceremony identity"; it must be refused, not treated as absent` | the same test. Silently dropping it arms a session the user believes is part of a ceremony and which is not |
| **A pin derived from a range variable over a record's addresses** *(the fixture this row cited was never in the tree; it is now `l1-wire-derived-pin`, see below)* | `zz_l1fixture.go: redProofWireDerivedPin sets candidate.Fingerprint from wire-derived data. L1: nothing learned from the network may influence WHICH peer is accepted` | `TestNothingWireDerivedReachesAPin`, widened at this slice |

**The vacuous fix, demonstrated rather than argued.** With the guard's vocabulary widened to
`ceremony.`/`rendezvous.` but its propagation left matching only `*ast.AssignStmt`, the planted
fixture above **passes**. A trickle-in racer consuming `rec.Addrs` is range-shaped by construction,
so the substring widening alone would have policed nothing while reading as coverage. Both halves
were changed together, and the two runs — caught, then not caught — are what says so.

## v1.117.31 — the hop rule was a chain and D22 is a hub

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The chain rule restored — any two roster-adjacent parties share a hop** | `alice and bob were given hop <nil>; under a convener hub they never connect to each other, so a shared hop key between them is a key for a session that does not exist` | `TestTheHopNumberComesFromTheSignedRoster`, and `TestAnArmedSessionDerivesItsHopFromTheRoster` on the server side |

**This one was mine, shipped at v1.117.28 and corrected here.** `Party`'s doc says "the order of
the roster IS the signing order", and I inferred a chain from it: `roster[i]` to `roster[i+1]`,
with Alice handing to Bob. D22 says otherwise in its first sentence — *"the convener writes the
record, prepares the document, **dials each party in roster order**, and delivers the finished
document at the end. Every hop is exactly today's two-party session."* Signing order is not
connection topology.

What the wrong rule would have produced: a shared hop key between two parties who never connect,
and each of them arming for a peer D22's own TRIPWIRE argument says they never accept. It passed
its own tests because those tests asserted the rule I had written rather than the one the plan
states — the shape a grill is supposed to catch and did not, because the deepdive and the grill
both read `Party`'s doc comment and neither opened D22.

## v1.117.34 — P05.S04 T09, the DHT and the armed listener on one socket

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The listener binds its own socket again** | `the listener answers on 127.0.0.1:15193 and the DHT is on 127.0.0.1:12804 — two sockets, so any mapping the probe measures belongs to one the session does not use, which is the whole of caveat 7` | `TestTheDHTAndTheArmedListenerShareOneSocket`, asserted on the SOCKET — one address reached two ways, plus a real UDP datagram to it, because comparing two strings would pass against an endpoint that never bound anything |
| **The shared listener closes the endpoint it does not own** | the shared socket stopped accepting datagrams after its listener closed | `TestASharedEndpointSurvivesItsListener` |
| **Teardown reversed — the socket before the DHT** | **`panic: use of closed network connection`** | `TestTheCeremonyTeardownOrderDoesNotPanicTheProcess`. This is the hazard the deepdive predicted and it is now driven: the mux closes, the DHT's read returns `net.ErrClosed`, `serveUntilClosed` sees an error with its `closed` flag unset and calls `panic(err)` on a goroutine nothing of ours is on. Process death, at shutdown, on the path a user reaches by pressing Cancel |
| **A listener constructor added in a file the population floor does not read** | `read 2 non-test files in internal/p2p — the glob is not seeing the package` | `TestEveryTransportIsInTheTable`, which used to read `transport.go` and `quic.go` BY NAME. `QUICListenOn` is in a third file, so the guard could not see the very thing it exists to count — its own defect class, happening to it. It now discovers the package, and carries an exemption list whose entries must name a reason and must still exist |

## v1.117.35 — P05.S04 T11-T14, T16, T18: the DHT becomes a candidate source

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The self-test's zero-margin expiry (`now + 5 minutes`)** | `a published record claims 5m0s of life against a floor of 6m30s (45s publish + 5m0s race + 45s fetch). It expires while the peer is still reading it, and the peer sees a counterparty who never published` | `TestAPublishedRecordOutlivesThePeersRace`. The plan names that value as the anti-pattern; this asserts the arithmetic rather than the number, and also asserts the reader-side ceiling, because a record every peer refuses is worse than none |
| **Hop scoping removed** | `a candidate belonging to a LATER hop was admitted to this race. It would fail the pin — and it would be dialled first, which is the thing criterion 19 forbids` | `TestARaceNeverDialsAnotherHopsCandidate`, with both controls: a candidate for THIS hop must pass, and LAN/typed candidates — which belong to no hop — must not be dropped, since they are the two tiers D8 says survive when the DHT does not |
| **`Source` dropped from either candidate producer** | `discover.go:149 builds a dialable candidate without a Source` / `lan.go:286 …` | `TestEveryCandidateProducerNamesItsSource`, after its own false positive was fixed — see below |

**A guard of mine fired on correct code, and the fix is the interesting part.**
`TestEveryCandidateProducerNamesItsSource` treated every *elided* composite literal as a candidate,
copying `l1_test.go`'s `candidateLit`. That shortcut is right there and wrong here:
`candidateLit` keys on `Fingerprint`, which a non-candidate struct does not have, so its false
positives cost nothing — this one keys on `Addr`, which `ceremony.Endpoint` also has. So
`[]ceremony.Endpoint{{Addr: …}}` in `publishCandidates` was reported as a candidate missing its
source. It now resolves an elided literal from its parent (`[]candidate` / `map[K]candidate`)
instead of assuming, and both red proofs above confirm it still catches the real omission in both
literal shapes.

**Declared limit — T13b is NOT verified end to end**, and a pending item says so. Hermetically the
bootstrap finds no nodes and returns early, so the publish never happens *for the wrong reason* and
no test can tell the deferral from the failure. The discriminating observation needs a routing
table: `PublishAttempts == 0` after a LAN-answered arm and `== 1` after an unanswered one.

## v1.117.37 — the P05 sweep, batch 1: three clocks, one identity, one panic

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`setPending` checks only that a listener exists, not that it is THIS one** | `a goroutine belonging to the CANCELLED session parked its consent request on the session that replaced it. The user is shown a document from the connection they just cancelled, attributed to the peer they have just armed for.` | `TestAStaleGoroutineCannotParkConsentOnTheSessionThatReplacedIt`. `setPending` was the one `session` mutator without the identity check its four siblings carry — and it is the one that decides what the user is shown and consents to |
| **The ceremony deadline compared against `now` alone** | `a hop was allowed to start with 3m0s left on a ceremony that gives every hop 6m0s. It is not expired — which is why comparing against \`now\` alone passes it — but it cannot finish` | `TestAHopDoesNotStartAfterTheCeremonyCanOutliveIt`. D16's clock 3 nests inside clock 2: the record must outlive one whole exchange budget, not merely be unexpired at the instant the hop starts |
| **`InstallOCRFonts` without `fault.Catch`** | `InstallOCRFonts PANICKED on an unwritable config directory rather than returning an error … CHILD-PANIC pdfcpu: config problem: mkdir …: permission denied` | `TestAnUnwritableConfigDirDoesNotCrashStartup`, driven in a **subprocess** because a panic on the parent's goroutine ends the test binary. pdfcpu panics where its API documents an error; `server.New` logs an error and continues, and a panic walks straight past that |

**Not red-proved, and why.** The `udpmux` ownership fixes in `internal/rendezvous` — three
double-closes and one leaked mux — sit behind `NIB_LIVE_DHT` or are resource hygiene with no
observable in-process. `Mux.Close` is `sync.Once`-guarded (`internal/udpmux/mux.go`), so the
double-close was harmless *today*; it is fixed because a test that closes a socket it does not own
is asserting an ownership rule the opposite way round. The leak is real on a live-network run and
cannot be reproduced hermetically, because the bootstrap it hangs off returns early with no nodes.

## v1.117.38 — the P05 sweep, batch 2: one protocol, one refusal vocabulary, one refusal that published

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **A listener carrying its own copy of the termination protocol** | `wsListener presents as a Listener but does not embed listenerCore — it is carrying its own copy of the termination protocol, which is the duplication ADR-009 forbids and which every behavioural test in this suite would pass on the day it was written` | `TestBothListenersRunOneTerminationProtocol`, driven by adding a **third** listener the way a third listener actually gets added: by copying. This is the case a two-entry behavioural table cannot see |
| **A listener shadowing one of the core's methods** | `quicListener declares Close itself, shadowing listenerCore's. A shadowed method is a second copy of the rule: it can drift from the core's without one test changing, because the tests call it through the interface either way.` | the same guard, second direction |
| **A co-signature decline writing nothing to the wire** | `initiator got receive co-signed document: EOF; want ErrCoSignDeclined` — the pending entry's own reported text, reproduced | `TestSessionReceiverDeclines`, **strengthened**: it asserted only `err != nil`, which is exactly why it passed against the defect it was written for. And `TestARefusalTellsThePeerWHICHRefusalItWas`, over both transports |
| **A timeout collapsed back into a decline** | `the SENDING side saw co-signing declined; want nobody answered the consent request in time` (and the transfer twin) | `TestARefusalTellsThePeerWHICHRefusalItWas`, 4 refusals × 2 transports. The wire byte and the sentinel go through one door, so the two ends cannot disagree |
| **A consent gate returning a bare `(false, nil)` on timeout** | `session.go:456 — a consent gate's timeout branch returns no TimedOut sentinel` | `TestEveryConsentGateNamesATimeoutAsATimeout`. A **source** guard, because the branch takes five minutes to reach — which is why none of the three gates was ever driven and two shipped wrong. It discovers the gates rather than listing them, and fails if it finds fewer than three |
| **The sequence-ceiling refusal returning `bep44.Put{}`** | `the refusal returned the EMPTY item (target da39a3ee5e6b4b0d3255bfef95601890afd80709 = sha1 of the empty string)` … `the refusal targets da39a3ee… ; want our own mutable target 2a102f27…` | `TestARefusedPublishEmitsNothingThatAnybodyStores`, asking the question with bep44's own `Check` and `CheckIncoming` rather than restating their rules |

**Three measurements, because reading was not enough.**
`getput.Put` uses the callback's return **unconditionally** (`exts/getput/getput.go:154`) and fans it
out (`:155-168`); `Server.Put` writes to the LOCAL store on its first line (`server.go:1081`) *before*
the context is consulted, so cancelling cannot stop that half; and a throwaway probe confirmed
`bep44.Put{}.Target()` is `da39a3ee…` — sha1 of the empty string — and that `bep44.Check` **accepts**
it. The finding was true in every particular including the one I had doubted.

**A test caught a gap in my own reasoning, on its first run.** `CheckIncoming` returns nil for equal
seq when the VALUES are equal ("the node SHOULD reset its timeout counter"), so a fixture that reused
our own value as the stored record reported the fix as broken. Reaching the ceiling requires an
in-roster holder to have taken the key, which means *their* record is stored — the fixture now uses
one, and the equal-value branch is written down as a stated limit rather than left to be rediscovered.

**And a cut that swallowed a declaration.** Extracting the protocol removed
`const maxConcurrentHandshakes` along with the methods around it; the compiler caught it, but the
check that belongs in the record is the one run afterwards — a diff of every top-level declaration
before against after, with each removal accounted for in the new file.

## v1.117.39 — six of this sweep's rows made replayable, and one existing row found broken

`test/redproofs/` goes from 9 rows to 15. The six added are this sweep's own defects, recorded
the day they were caught — which is the property the older prose rows do not have, since a
patch for a defect fixed at v1.105 does not apply to a tree at v1.117.

- `stale-consent-on-new-session` · `hop-starts-inside-its-own-budget` (v1.117.37)
- `cosign-decline-arrives-as-eof` · `timeout-reported-as-decline` · `consent-gate-returns-bare-nil`
  · `refusal-publishes-the-empty-item` (v1.117.38)

**And replaying the whole set found `zone-bypasses-reserved` broken.** Recorded during P05.S04,
it had its patch **reversed** — it applied the *fix* rather than the defect — so it had never
been a valid row and could never have re-proved anything. It failed as `STALE`, which is the
right kind of loud, but the diagnosis in that message ("the code moved under it") was wrong:
the code had not moved, the row was born backwards. Re-recorded and replaying green.

**The lesson is about the floor, and it is written into `verify_test.go` now.** The count in
that guard was satisfied by this row for as long as the file existed, because a count over
`*.sh` cannot tell a row from a file. Only `./build/redproof.sh <name>` can, and running all
fifteen is a minutes-long job that belongs in a sweep rather than in `go test` — so the gap is
recorded there rather than papered over. **A sweep that adds rows should replay the whole set,
not just its own**: this one was found by the run that had no reason to expect anything.

## v1.117.40 — a Go-side reader scan, and the three things it found

`test/jsdom/published.test.mjs` scans server→client fields for one with no reader. There was no
Go-side equivalent, so `udpmux.Stats`, `p2p.Channel` and `rendezvous.Stats` were invisible to
every scan in the tree. `observables_test.go` is that equivalent, and it paid on its first run.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **A published observable with no reader** | `udpmux.Stats.RoutedLongHeader … is published and no named reader mentions it` | `TestEveryPublishedObservableHasANamedReader`, by deleting the `nib rendezvous` block that now prints them — the item's own headline example |
| **A NEW published shape nobody enters in the table** | `udpmux.Health (internal/udpmux/zzred.go, 2 field(s)) is published by an exported function and is in neither the table nor the exclusions` | the same guard's **completeness** half, driven by adding a third shape the way one actually gets added. This is what makes it close a CLASS: a walk over an inventory cannot see a shape nobody entered |
| **A read replaced by PROSE naming the same field** | `p2p.SignerAttestation.OneProceeding … no named reader mentions it` | the same guard, with the real read swapped for a comment mentioning it. The hole that bit `published.test.mjs` twice; this one is born without it |
| **The verifier summarising away a disagreement** | `two signatures naming DIFFERENT ceremonies were summarised as a co-signed document with no qualification — the verifier describing a proceeding that did not happen` | `test/jsdom/oneproceeding.test.mjs` |
| **`!oneProceeding` read naively** | `an ordinary two-party co-sign was accused of not being one proceeding` | the same file's FIRST case, which exists for exactly this — an ordinary co-sign carries no record, so its `oneProceeding` is false too, and a two-state reading slanders every plain co-signed document |
| **The one-family join note removed** | `the summary does not say "IPv6-ONLY"` | `TestTheSummarySaysWhenOnlyONEFamilyJoined` |
| **Its `Joined6 > 0` guard dropped** | `the summary says "ONLY", which is not true of this host` | the same test's nothing-joined case |
| **The per-family counting removed at the source** | `Open joined 2 interface(s) and counted 0 joins in either family (v4=0 v6=0)` | `TestTheJoinCountsAreCountedBySocketOpen` — see the vacuous green below, which is why this test exists at all |

**The find that mattered most.** `p2p.SignerAttestation.OneProceeding` was computed in Go,
serialized to the client as `oneProceeding`, and rendered **nowhere**. Its own doc states the
harm verbatim: *"A verifier that said only 'co-signed' about such a document would be describing
a proceeding that did not happen."* That is what the panel did — `✓ Mutually co-signed` fires on
`matched`, which is per-pair and says nothing about whether both signers agreed to the same
proceeding. Now rendered, in three states rather than two.

**A vacuous green, caught by my own probe, in the work of this same commit.** The first
per-family test drove `printSummary` with a hand-built `discovery.Stats` — so deleting BOTH
`s.joined4++`/`s.joined6++` lines at the source left the whole suite green. It tested the printer
and not the counter: this repo's own P03 lesson, *"a guard tested a predicate and not that
anything called it"*, happening to the guard written for it. Closed by
`TestTheJoinCountsAreCountedBySocketOpen`, which opens a real socket.

**And a limit declared rather than discovered.** That test cannot catch ONE family's counter
being dropped alone — probed, and green. This is correct: on a host where the IPv4 join genuinely
fails, `v4=0, v6=n` is the true reading, and a test that failed on it would be asserting the
machine's network rather than the package's code. Telling those apart needs a host known to
differ — which is exactly why `nib discover` on real Windows is what settles the original
question, and why the counter had to exist first.

**The table was re-derived, not remembered.** A first draft of the reader table was written from
memory and named four wrong files. A scan that reports a false orphan is worse than no scan —
people learn to ignore it — so the table is evidence like everything else here.

## v1.117.41 — an exclusion test became a structural guard, and gained a row

`Party.Name` was deleted (D21, Dan's call: **A**). The field was JSON-serialized, written by
nobody and read by nobody, and D21's *"an invitation whose name and fingerprint disagree must be
refused"* could not happen because `MatchesRecord` compares Fingerprint and Signs and never Name.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`Name string` added back to `ceremony.Party`** *(replayable: `roster-entry-carries-a-name`)* | `Party.Name is published but is not in rosterPreimage and carries no reason. A field outside the commitment can differ between the copy the signers read and the copy a verifier reads while both hash the same` | `TestEveryPartyFieldIsInTheCommitment` (tier 1), and independently `TestEveryPublishedObservableHasANamedReader`, which is what found the field in the first place |
| **`"Fingerprint"` misspelled in the guard's own `inPreimage` set** | `inPreimage names "Fingerprnt" and Party has no such field. Either the field was renamed and this guard is now covering nothing, or it left the preimage` | the same test's inverse loop — recorded because it is the **stimulus assertion**: the first loop walks the struct's fields, so a Party with no fields would satisfy it vacuously, and only the inverse loop can tell "nothing to complain about" from "nothing to look at" |

**The interesting part is what the old test could not see.** `TestTheNameIsNotInTheCommitment`
asserted that *one named field* stayed out of the commitment, and it was green for three phases
while that field's real defect — that nothing read it, so D21's refusal was unimplementable —
sat directly under it. An exclusion test proves an exclusion; it says nothing about the next
field somebody adds, and nothing at all about whether the field should exist. The replacement
walks every field of `Party` and demands each be in `rosterPreimage` or carry a written reason,
so the general case goes red in the same commit that adds it.

**Unrepresentable beat checked, and that is why the plan clause moved rather than being met.**
D21's evidence path was "construct a disagreeing invitation and observe the refusal"; with no
name on a roster entry there is nothing to disagree, so the clause is now discharged
structurally and P07 inherits the obligation to derive a display name at the point of display.
The amendment is written at the criterion in `PLAN-signing-ceremony.md`, not left implicit.

## v1.117.42 — the assertion that could not fail, and the list that had three copies

Pre-S05 remediation. Both defects were found while reconstructing P05.S04's missing seam-inventory
section, which is the argument for reconstructing it.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`udpmux.route`'s final arm sends everything to the QUIC view** *(replayable: `shared-socket-not-demultiplexed`)* | `a KRPC-shaped datagram sent to 127.0.0.1:40987 did not reach the DHT view (RoutedToDHT 0 -> 0); the DHT is not being served by this socket` | `TestTheDHTAndTheArmedListenerShareOneSocket`, **rewritten** — the defect leaves every address in the test equal, so the assertion it replaced could not see it |
| **`dropReport` reverted to its two-entry source list** | `the failure sentence is "… dropped 8 over the cap (2 from the address you typed, 3 from the local network) …" and never names "the meeting point", which dropped candidates in this race` | `TestTheGlobalCapBindsWhenEverySourceIsFull` — a new test, because the global cap had never been driven at all |
| **A fourth `candidateSource` declared but not listed** | `candidateSource(3) names itself "a relay", so a source exists that allCandidateSources() does not list` | `TestEveryCandidateSourceIsNamedAndRouted`, first half |
| **A second `[]candidateSource` literal, in `dropReport`** | `a []candidateSource list is built at [discover.go:allCandidateSources lan.go:dropReport]; it must be built only in allCandidateSources (ADR-009)` | the same test's second half — the routing check, not an agreement check |

**The first row is the one worth carrying, and it is a vacuous green that shipped as ledgered
evidence.** P05.S04 discharged caveat 7's probe-and-session half with
`ln.Addr().String() != cer.end.LocalAddr().String()` and recorded it in the plan as *"asserted on
the socket"*. Both sides are `e.mux.LocalAddr()` on the same `*udpmux.Mux` — `quicListener.Addr()`
is `l.mux.LocalAddr()` (`internal/p2p/quic.go:237`), `SharedEndpoint.LocalAddr()` is
`e.mux.LocalAddr()` (`internal/p2p/endpoint.go:68`), and both reach `m.pc.LocalAddr()`
(`internal/udpmux/mux.go:202`). **It compared a value with itself**, for any bind string, in any
address family. The UDP probe beside it proved the socket was *reachable*, never that it was
*shared* — and the test's own comment said the probe was there to stop exactly this, so the
awareness was present and aimed one step short.

**Two rows added at P08.S05d (2026-09-01, v1.117.317).**
`received-name-collides-within-a-second` reintroduces `/pending 342` — a received document's name
built from a peer label and a one-second timestamp alone, so two documents from one peer inside a
second share a path and `atomicfile.WriteDurable` renames the second over the first, after the
sender has been told `ackOK`. It is the rare row whose original was **measured** rather than
argued, and the probe output is in its spec. Recording it also produced a "did not compile" run —
deleting the digest left `crypto/sha256` unused — which is the outcome `redproof.sh` names
separately from a real red; the patch keeps the digest computed and drops it from the name.
`unattended-gates-escape-their-door` puts the delivery leg's auto-confirming `Verifier` in front of
an interactive arm. That is the gate `runVerification`'s nil check exists to make impossible, made
legitimate by scope alone — so the scope is the entire safety argument and it is asserted by
routing, not by comparing the sites anyone remembered to list.

**A row added at P08.S05c (2026-09-01, v1.117.314): `verify-busy-spends-the-arm`.**
`sv.saw.mark()` as `ConfirmVerification`'s first statement, ahead of the `setVerify` that discovers
the seat is taken — so a gate refused with `errVerifyBusy` reported its arm spent for a check it
never displayed. It earns a row because the defect moves in the direction that *looks* defensive:
marking early reads as caution, and the whole property is that it is not. **`errVerifyBusy` had no
test of any kind before this slice** — the incumbent-wins rule shipped with its reasoning in a doc
comment and nothing exercising it, which is why one line could sit in front of it unnoticed.

**Two rows were RE-SITED at P08.S05f (2026-09-01, v1.117.313), and neither defect changed.**
`bootstrap-has-a-second-door` inserted its second `Bootstrap` caller inside `startArmedRendezvous`,
which that slice deleted as dead; it now inserts into `publishCandidates`, one of the two DHT verbs
the door actually serves — a stronger site, because the old one was in a function nothing could
execute. `shared-socket-not-demultiplexed` keeps its patch (it is in `internal/udpmux`, untouched)
but its PROVE test had its setup repointed from the deleted `openRendezvous` to
`setupSharedEndpoint` + `QUICListenOn`; re-proved after the change, because a test that dies at a
setup fatal stops printing the EXPECT token and the row silently stops meaning anything.

**No red proof is recorded for the vacuity itself, deliberately.** A vacuous assertion cannot be
proved vacuous by making it fail; it is proved by reading the three lines above, and that is the
honest form of the claim. What IS red-proved is the replacement: the defect that breaks sharing
while leaving every address equal.

**The second and third rows are one defect at two altitudes.** `sourceDHT` was added by S04 to the
enum and to nothing else, so the drop counter written for it (`lan.go`) was rendered by a reporter
whose list did not include it. `raceFailure`'s own doc says *"a split nobody reports is the same as
no split"* and names D6 — the meeting point is the one source an attacker supplies, so the
unreportable source was the one that matters. The stale test list had additionally written down,
in a comment, that S04 would make the global cap reachable and that someone should come back for
it; the prediction was correct, the branch that would have logged it never ran, and the global
figure had never been driven by anything.

## v1.117.43 — P05.S05 T01–T05: two things asked for nothing, and one published half of itself

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`DefaultWant` dropped from our `dht.ServerConfig`** *(replayable: `dht-asks-for-no-node-family`)* | `NewDefaultServerConfig sets DefaultWant and our ServerConfig does not, with no reason recorded. It is therefore at its ZERO value, which is a decision and not an absence` | `TestOurServerConfigAnswersEveryFieldTheLibraryDefaults` — written against the CLASS, not this instance: it reflects over what the library defaults and demands our literal set each field or name it with a reason |
| **`publishableEndpoints` reverted to v4-first-else-v6, one endpoint** *(replayable: `publish-drops-the-second-family`)* | `got 1 endpoint(s) [203.0.113.5:34154], want 2 … a dual-stack host that publishes one address cannot be dialled on the other` | `TestAPublishedRecordCarriesBothFamilies`, whose single-family rows are the controls that stop a function returning both entries unconditionally from passing |
| **`net.ListenPacket("udp4", …)` in place of `"udp"`** | `a socket bound "0.0.0.0:0" did not receive a datagram sent to [::1]:16576. It is not dual-stack on this platform, so D8's tier 2 cannot work here — and every other tier would keep passing` | `TestTheWildcardBindIsDualStack` |
| **The same, inside `NewSharedEndpoint`** | `a datagram sent over IPv6 to the shared endpoint at [::1]:42971 never reached the DHT view (RoutedToDHT 0)` | `TestASharedEndpointBoundWildcardAnswersOverIPv6` — a separate row because `net.ListenPacket` being dual-stack says nothing about what the ceremony's own door does with the string |
| **`localWildcardFor`'s v6 branch returning the v4 wildcard** | `localWildcardFor("2606:4700:4700::1111") = "0.0.0.0:0", want "[::]:0" — a v6 peer dialled from a v4 socket cannot be reached at all` | `TestLocalWildcardForPicksTheRemotesFamily`, this function's first test of any kind |

**The first row is the one to carry, because it is the second instance of its class and the
guard is now written against the class.** `dht.NewServer` fills in a few fields for a
caller-supplied config; everything else lives in `NewDefaultServerConfig`, which caveat 7 forbids
because it opens its own socket. Whatever that function sets and ours does not is left at its
**zero value** — and a zero value is a decision, not an absence:

- `Exp` unset meant "expire everything immediately", so our own published record was deleted the
  first time anyone read it, including us.
- `DefaultWant` unset meant `find_node` asked for nothing, a responder answered with the query
  source's family, and every seed we ship is IPv4 — so the routing table could never learn an
  IPv6 node and D8's tier 2 was unreachable.

Both were found by chasing a symptom, and neither was findable by reading our config, because
what is wrong with it is what is **absent**. The guard discovers the population by reflection
rather than listing it, so a field added by a dependency upgrade is in scope the day it appears.

**No red proof is recorded for the `Exp` case** even though it is the same guard: removing `Exp`
leaves `time` unused and the build fails first. The compiler catching it is a real answer, and
recording a contrived variant to claim two rows would be worse than saying this.

**Measurement is what separated a live seed from a dead one, again.** `dht.transmissionbt.com`
publishes an AAAA record and answers on IPv4; nothing answers on that v6 address — silent 3 of 3.
`dht.libtorrent.org`'s v6 answers 3 of 3 and returns `nodes6`. Shipping both on the strength of
the DNS lookup would have repeated this file's own recorded mistake one family over: *"silent" is
a verdict about an address, and an address is a host AND a port AND a family.*


## v1.117.44–.46 — sweep 10: five defects, and two blockers that were not there

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`dialable` stops refusing a zone** *(replayable: `zone-reaches-the-dialer`)* | `Target accepts 2606:4700:4700::1111%eth0:5000 — a candidate record naming it is sealed, published, opened, and its zone is handed to the kernel by the racer` | `TestAZoneOnAGlobalAddressNeverReachesTheDialer`, whose SETUP asserts the BARE address passes both predicates — without it a predicate refusing everything would pass |
| **`raceKey` returns the raw address string** *(replayable: `race-key-is-a-raw-string`)* | `one IPv6 endpoint spelled three ways was tried 3 time(s), want 1 — the race key is a raw string, so a peer publishing one address in three spellings burns three of maxRaceCandidates (16)` | `TestOneIPv6EndpointIsOneRaceCandidateHoweverItIsSpelled`, read from the race's own tried-count end to end rather than from the key function |
| **The notices preamble names a licence class** *(replayable: `notices-preamble-names-a-class`)* | `the preamble names the license class "BSD". An enumeration here is a claim about the WHOLE set that goes stale silently as dependencies change — it already did, and the correction sat 3,100 lines below it` | `TestTheNoticesPreambleNamesNoLicenseClass`, reading the committed artifact rather than the generator |
| **`fieldsOf` stops resolving embeds** *(replayable: `embed-fields-invisible-to-the-scan`)* | `attestationView publishes 1 field(s) (pinned) — oneProceeding is missing, so embedded types are contributing nothing and every field this shape reaches through p2p.SignerAttestation is unchecked` | `published.test.mjs`'s SETUP assertion, which names a field reachable ONLY through the embed |
| **The `key-missing` recovery check moves back below the key-mode block** *(replayable: `retry-never-retries`)* | `Retry reported an error instead of re-checking the status — the key-missing screen offers no key choice, so any validation of one is validating a control the user cannot see` (actual: `No key selected.`) | `unlock.test.mjs` at tier 3, asserting the error line BEFORE the overlay so the defect is named in 0.6 s rather than arriving as a 30 s Playwright timeout |

**Two carried blockers were checked and neither existed.** M2's unlock click-through had been
filed as needing "a SECOND nib with an enrolled vault" because `uirepro.sh` starts one server and
enrols it before the browser opens. True of reaching the overlay by *navigating*; false of
reaching it at all — `applyStatus` branches on `st.state` and nothing else, so `/api/status` is
the overlay's whole input and tier 3 has intercepted routes since v1.109.19. And
`localWildcardFor`'s "no test of any kind" had been true when written and was fixed by v1.117.43
three commits earlier. **This is the third time a stated blocker turned out to be a hypothesis
nobody had run** (M3's stamp placement, the cmap vendoring, and now these), and each time the
item had been carried for weeks on it.

**One premise was overturned by the test written to settle it, and that is a success.** The
discovery read path was filed as "IPv4-shaped": it joins both groups, announces to both, and
reads through `s.p4.ReadFrom` alone. It hears both — `p4` and `p6` are views of one dual-stack
fd. **No row is recorded for a defect that was not there**; what is recorded is
`TestTheReadPathHearsBothFamilies`, which drives a v6 unicast at the port over `::1` and goes red
against a v4-only bind. Loopback unicast rather than the v6 group, deliberately: a multicast
probe cannot separate "the reader is v4-shaped" from "this host swallows v6 multicast", and that
ambiguity is exactly how a v4-shaped path would have stayed invisible under a green suite.

**The zone fix rests on a weaker claim than the item asked for, and says so.** The open question
was whether an attacker-chosen zone steers our source interface. Measured on Linux/Go:
`[2606:4700:4700::1111%lo]:443`, `%docker0`, `%99` and `%nosuchif` all dial, from the ordinary
global source, in the same ~20 ms as the bare form — the kernel ignores `sin6_scope_id` for a
global-scope destination, and `Dialer.Control` confirms the zone reaches the syscall regardless.
So no steering was demonstrated, and nothing is claimed for Windows or macOS. The refusal stands
on the ground that does not need the measurement: a zone means something only on a link-local
address, link-local is refused whatever its zone says, so a zone reaching that predicate is
attacker-chosen bytes the program can never act on.

## v1.117.48–.49 — sweep 11: two standing doubts, and a guard that could not see

Item 13 was a list of standing doubts; item 15's one open finding was gated on an artifact.
Neither closed. What follows is what the grills produced anyway — three tier-1 rows, one of
them for a vacuous green in a guard written the same hour.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The whole-file residue scanner resumes at `endstream`'s `stream`** *(replayable: `redaction-residue-whole-file`)* | `the whole-file scan did NOT find a flate stream carrying the secret that was appended to the file` | `TestTheTwoResidueChecksDifferAndTheDifferenceIsThePoint` — the discriminating test, which appends a stream no page references so the page-content and whole-file checks must diverge |
| **`describeSignFailure` bypassed, runSign returns the raw library error** *(replayable: `tsa-failure-unactionable`)* | `the failure is not identifiable as a timestamp problem: sign: failed to replace signature: … get timestamp: non success response (0)` | `TestAnUnreachableTimestampAuthoritySaysSoAndSignsNothing`, whose setup asserts the same call signs fine with no TSA so the failure is attributable to the timestamp |
| **`addedAfterVerdict` drops the error** *(replayable: `added-after-fails-closed`)* | `unreadable is a warning, not clean: addedAfterVerdict(false, malformed PDF) = false, want true` | `TestAddedAfterFailsClosed`, binding the combine directly because the error path is unreachable through Verify (both calls share dpdf on the same bytes) — true when recorded, and no longer: since P01.S01 a join disagreement reaches it through `Verify` (`TestAJoinErrorNamesNobodyAndWarns`), and P01.S02 deleted the `/Fields` walk whose error it was |

**The residue-scanner row is the one to carry.** Its defect and its guard were written in the
same hour, and the guard's first form was itself vacuous — the whole-file check passed because
the fixture's secret lives in the first stream (the control found it) and the desync made
everything after invisible (the redacted file scanned clean for the wrong reason). Two agreeing
green results, `TestRedactLeavesNoResidualContent` and its new whole-file sibling; the test that
separated them is the one that asserts they *differ*, by planting a stream no page references.
The lesson is the same one this file keeps recording: a green shared by two checks is not two
confirmations if one of them cannot see.

**Two measurements that produced no row, deliberately.** Item 15's headline finding — the
added-after-signing warning removable without touching the Valid verdict — is still gated on an
artifact, and the gate was re-measured this sweep rather than taken on faith: a classic-table
increment on nib's xref-stream output makes dpdf report `unsigned` (loud), and the
trailing-content check is a length comparison against the signature's frozen ByteRange, so it
catches content appended by any increment format. Building the artifact needs a non-signature
xref-stream revision, and nothing in the repo emits one onto a signed document. And item 13's
doubt 5 fallback — "sign with a local date when the TSA is offline" — was refused rather than
built, because `TimeBacking` makes a verifier report the difference and a silent downgrade is a
false statement about the document; the row above is for the *warning*, which is the half worth
keeping.

## v1.117.64 — P05.S09a: the QUIC stream that opened by the wrong end

The glare deadlock, caught before S09's coordinator could reach it. Pre-S09a the dialer was
always the ceremony initiator, so "the dialer opens the QUIC stream" was welded into both dial
and accept paths and never tested with the roles apart. Symmetric racing (S09) breaks that
coincidence: the party that dialled may be the receiver, the party that accepted the initiator.
`HandshakedConn.Promote` opens the stream by the ROLE, so this row reintroduces the weld — the
receiver opening, the initiator accepting — and shows it hangs.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`Promote` opens the stream by dial direction, not role** *(replayable: `stream-follows-the-dialer`)* | `deadlocked: the role-opposite-dialer session never completed — stream direction is following the dialer, not the role` | `TestQUICStreamOpensByRoleNotByDialer`, which promotes the dial side as receiver and the accept side as initiator and bounds the wait, so the weld manifests as a named failure in seconds rather than a hung suite |

**Why a timeout is the assertion here, not a value.** A deadlock has no wrong value to print —
both goroutines simply never report. The harness bounds the wait and fails by name, which is the
tier-2 lesson applied to tier 1: a hang is worse than a fail, because a hang tells you nothing
and blocks every test behind it. The EXPECT token is the deadlock message, so a row that went
red merely by failing to compile would not satisfy it.

## v1.117.67 — P05.S09 T05: the consent gate a dialer could not reach

The C4 hole the grill called the biggest. The consent gate's stale-goroutine guard keyed on the
armed listener (`se.ln == ln`) — which the manual/LAN receiver always has. A symmetric-racing hop
whose RECEIVE role wins by DIALING holds no listener, so its consent could never park and the
exchange hung at the gate. The re-anchor keys on the ceremony there; the row reintroduces the
listener-only guard and shows the dial-won consent hang.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`consentAnchor.current` drops its ceremony branch** *(replayable: `consent-anchors-on-the-listener-only`)* | `a ceremony-anchored consent could not park while its ceremony is armed — the dial-won receive role would hang here` | `TestACeremonyHopConsentAnchorsOnTheCeremonyNotAListener`, whose SETUP also asserts an anchor naming a DIFFERENT ceremony is refused while armed, so the pass is the identity matching and not the guard being absent |

**Why the guard could not simply be dropped.** `setVerify` was freed of its listener check for the
same dial-has-no-listener reason, but `setPending` could not follow it to nothing: the check stops
a cancelled session's goroutine from parking ITS consent as the session that replaced it. The
anchor keeps that — after a cancel-and-rearm `se.cer` is the new ceremony, so a stale hop's anchor
is refused — while making the gate reachable without a listener. The test proves both halves: the
dial-won park succeeds, and the stale park is still refused.

## v1.117.80 — P05.S09b T02: the announcer that would not stop

Criterion 14 over the extended arm. S09b lets a ceremony arm LISTEN for up to D33's 30-day
MaxCeremonyLife so a multi-party signer is not disarmed before the baton arrives. The 500ms LAN
announce ticker, left coupled to that, would emit a never-rotating six-word name for 30 days —
~5.2M multicast datagrams per ceremony. The announce window is capped independently; this row
reintroduces the coupling.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **The announce loop drops its window case** *(replayable: `announcer-ignores-its-window`)* | `the announcer emitted N more datagram(s) AFTER its 700ms window — the cap does not fire, so an arm extended to ceremony scope emits at full rate for the whole deadline` | `TestTheAnnouncerStopsAtItsWindow`, driven over a short SIMULATED window; its `Sent==0` case is a SKIP not a pass (multicast fails in restricted sandboxes), so the "it stopped" assertion is never vacuous |

**Why the window is a parameter, not a const.** The single-builder guard (`TestAnnouncingHasExactlyOneDoor`,
ADR-009) keeps the `lanAnnouncer` literal in `startAnnouncing`, so the cap could not move to a testable
helper. Making the window a parameter that the product always fills with `lanAnnounceWindow` and the test
fills with 700ms drives the cap in 2.6s instead of 30 days, without a mutable product knob.

## v1.117.88 — P05.S10: the re-delivery that re-signed

D18/D24's "re-deliver, do not re-sign", made idempotent. A channel lost after the receiver signed
but before the initiator read the result must re-deliver the CACHED signature on a reconnect, not
sign again — because `Contribute` is non-deterministic (random ECDSA nonce + a wall-clock
timestamp), a re-sign would produce a second, different block (D25 wrong).

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`coSignExchange` drops the cache lookup and always re-signs** *(replayable: `re-delivery-re-signs`)* | `Confirm was asked again on a re-delivery (now 2) — the user was re-prompted to consent to a document they already signed` | `TestReDeliveryIsIdempotent`, which co-signs one inbound twice and asserts the SAME bytes with consent asked ONCE; the sibling `TestReDelivererMissRunsAFreshExchange` is the control — a DISTINCT document is a miss that signs fresh, so the pass is idempotency, not a cache that returns everything |

**Why the key is the inbound hash, not the hop.** Keying on the hop alone would hand a reconnect
carrying a different document the previous document's signature (the grill's stale-signature risk).
Keyed on `sha256(inbound)`, a distinct document is a clean miss (proved by the control test), and the
lookup sits AFTER the peer-binding validation so only the pinned peer with the original document can
pull the cached bytes.

## v1.117.98 — P05.S11: the CGNAT user told to port-forward

D19's cause-3 advice, and D9's pin on it. A machine behind an endpoint-dependent NAT with no routable
port-map gets "a direct connection isn't possible" — but the FIX it names must not be a port-forward
when the user cannot perform one: a carrier-grade-NAT subscriber has no router to open a port on, and a
double-NAT's router answers with its own private address. Both need a VPN; telling them to port-forward
is the futile advice D9 exists to forbid.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **cause 3 offers a port-forward unconditionally** *(replayable: `cgnat-told-to-port-forward`)* | `detail mentions port-forward = true, want false — D9 forbids offering a port-forward to a carrier/double-NAT user` | `TestD19ClassifierTable`, whose cause-3 rows split on the CGNAT (`sharedSpace`) and double-NAT (`mapUnroutable`) signals and assert the advice diverges; the controllable-NAT row is the control that keeps the pass from being "never offer a port-forward" |

**Why the tri-state matters.** `SharedAddressSpace` (100.64/10) catches carrier NAT, but a double-NAT's
reflexive DHT address can be a normal public one while the router's own external is RFC-1918 — caught only
by `mapUnroutable`, the port-map tier's "answered but I could not publish it" signal that S11 retained
(the connect path used to close and drop that mapper without recording it).

## v1.117.103 — P05.S12: the ladder was unreachable behind a client-side refusal

D9 makes the traversal ladder the default path, but `sessionInit()` refused to POST a live
co-sign without a typed address, so the shipped LAN tier — and, with an invitation, the DHT —
could never be reached from the UI. The manual address was not undemoted; it was the only path
a user had, for a peer Nib could have found by browsing the local link.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **sessionInit refuses an empty address** *(replayable: `empty-address-refused`)* | `the co-sign never reached the quote — the empty-address refusal is back` | `test/jsdom/ladderdefault.test.mjs` test 1, which drives the real dialog with a blank address and asserts `/api/cosign/quote` is reached (the refusal sat before it) and `/api/session/initiate` is POSTed with a blank `address` field. The typed-address test beside it is the control — it must keep reaching the initiate — so the fix cannot be "always refuse" or "never send the address" |

**Why tier 2 and not the server.** S12 adds no server code: an empty address resolves through the
pre-existing `peerAddresses("")` -> `findPeerOnLAN` LAN browse (P03, covered by
`discover_test.go`'s fakeBrowser suite), and the DHT tier is wired only to the arm/serve flow, not
to `sessionInit`. The only new code is the client no longer refusing, so the client is where the
proof lives. The visual half — the address field collapsed behind the Advanced disclosure — is
`test/ui/ladderdefault.test.mjs` at tier 3, a layout fact jsdom cannot see.

## v1.117.105 — P05 close: the MITM signal reported as a network error

`handleSessionInitiate` routed `p2p.ErrVerificationDeclined` (the "four words don't match"
man-in-the-middle verdict) and `ErrVerificationTimedOut` to `writeConnectDiagnosis`, which renders
a 502 "could not connect" and may pick an unrelated D19 cause. verify.go's own doc forbids exactly
this: the verdict "must never be reported as a network error … 'could not connect' invites a retry,
which is the worst possible advice when someone is sitting between you."

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **the initiate side does not lift the verification sentinels** *(replayable: `mitm-reported-as-network-error`)* | `handleSessionInitiate does not lift p2p.ErrVerificationDeclined — a words-don't-match MITM verdict would fall through to the network-error diagnosis` | `TestInitiateLiftsTheMITMSignalBeforeTheNetworkDiagnosis`, a source-scan (consenttimeout_test.go's shape) asserting both sentinels are lifted before `writeConnectDiagnosis`; its stimulus assertions refuse to pass if the handler or either branch vanished |

## v1.117.106 — P05 close: a refused peer record reads as "hasn't started"

`classifyD19` cause 1 was keyed solely on `!peerSeen`, and `peerSeen` is set only when the gate
*admits* a candidate. A peer who published but whose record was refused (stale / wrong-ceremony /
forged) or carried no address collapsed into "hasn't started their ceremony yet" — a confident-false
statement about someone who has started.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **remove the causePeerRecordUnusable branch** *(replayable: `d19-refused-record-reads-as-not-started`)* | `record refused -> unusable, not 'not started': cause = 2, want 5` | `TestD19ClassifierTable`, whose refused/empty rows assert the new cause, with a discriminator (a refused record does not hijack the diagnosis once any candidate was admitted), an ordering row (no DHT still beats a refused record), and a distinctness check that the refused and empty sub-messages differ |

## v1.117.110 — P05 graduation pass: diagnose() read the racy gate on the live path

The v1.117.106 D19 cause-1 fix read `c.gate.Stats()` directly in `diagnose()`. On the live arm-side
path (`sessionStatus.status -> diagnose`) that runs while `feedCandidates` is still writing the gate
via `gate.Accept`, so the read is a data race — the exact reason the S11 note said diagnose() reads
"only atomic/mutex-guarded signals" and never the gate. The graduation pass over the seam inventory
caught it; `-race` had not, because no test drives `status()` concurrently with an active feed.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **diagnose() reads c.gate.Stats() instead of the atomic snapshot** *(replayable: `diagnose-races-the-gate`)* | `diagnose() no longer reads the c.recordRefused atomic — has the snapshot been removed?` | `TestDiagnoseReadsGuardedSignalsNotTheGate`, a source guard asserting diagnose() calls no method on `c.gate` and reads the `recordRefused`/`recordEmpty` atoms instead — chosen over a `-race` behavioural test because reproducing the race needs a live feed driven concurrently with a status poll |

## v1.117.113–.118 — sweep 12: seven backlog items, and the guard that could see one package of twelve

Eight rows, one per defect this sweep fixed. Seven are tier 1; the eighth is tier 2 and is a guard
about a guard, which is the shape this ledger keeps needing.

The through-line: **five of the seven items were not the item as written.** Two proposed fixes were
overturned outright (a lease clamp that cannot bind what the router holds; an IPv6-CGNAT detector no
reflexive probe can build), one had to be relocated before it was correct, and two turned out wider
than reported — the goroutine guard's move found seven sites beyond the one that prompted it, and
the reader scan's coincidence hole had nine fields in it rather than two, two of which were real
published-and-unread fields, now deleted.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a goroutine outside `internal/server`, recovered SECOND** *(replayable: `recover-registered-second`)* | `internal/ots/ots.go:78 launches a goroutine whose FIRST statement is not defer safe.Recover(...)` | `TestEveryDetachedGoroutineIsRecovered`, moved to the repo root, discovering its population by walking the tree rather than by a package list |
| **an unrecovered `time.AfterFunc` callback** *(replayable: `afterfunc-callback-unrecovered`)* | `internal/server/session.go:592 hands time.AfterFunc a callback whose first statement is not defer safe.Recover(...)` | the same guard, through the door the package-local one never walked — AfterFunc runs its callback on its own goroutine |
| **`DroppedOverCap` counts fetches, not addresses** *(replayable: `over-cap-counts-fetches`)* | `DroppedOverCap = 30 after the same 18 addresses were served three times, want 10 — the counter is reporting the fetch cadence, not the peer` | `TestAnOverCapAddressIsCountedOncePerAddressNotOncePerFetch`, whose two setup assertions hold against fixed AND unfixed code, so a red cannot be a dead stimulus |
| **D19 cause 3 promises a port-forward** *(replayable: `cause3-promises-a-port-forward`)* | `cause 3 promises a port-forward will work to a user it has no evidence controls a router` | `TestCause3NeverPromisesWhatItCannotKnow`, with a negative control (a router that DID answer with carrier space still gets no port-forward advice at all) so uniform conditioning cannot pass it |
| **the refresh is scheduled after the lease expires** *(replayable: `refresh-outlives-the-lease`)* | `granted 10s, refresh scheduled at 15s — the mapping expires 5s before we renew it` | `TestTheRefreshCadenceNeverOutlivesTheLease`, which also carries a standing row asserting a LONG grant is not clamped — the item's own proposed fix, encoded so it fails if anyone adds it |
| **a requested lease posing as a granted one** *(replayable: `requested-lease-posing-as-granted`)* | `a NAT-PMP MAP reply carries the granted lifetime, so it must report as observed` | `TestAGrantedLeaseIsDistinguishedFromARequestedOne`. The UPnP half has no behavioural row and says so: the defect there is an ABSENT DISTINCTION, not a wrong value |
| **every version skew reads as "newer"** *(replayable: `version-skew-always-says-newer`)* | `an older format: ParseInvitation("nib-invite-v0:…") = this invitation was made by a newer version of Nib` | `TestAVersionSkewNamesTheDirection`, which also asserts the two sentences differ — one sentinel wrapped twice satisfies `errors.Is` and still says the wrong thing |
| **a shape-level deferral that does not defer** *(replayable: `deferral-silently-ignored`)* | `only 0 fields are deferred … the mechanism is not being applied`, and beneath it the laundering itself: `cause` and `summary` return unread while `detail` sails through on `renderScanReport`'s line | `published.test.mjs`'s deferral stimulus. **No row exists for `decryptResponse.ok`, and that is the honest half:** re-adding the field passes the scan, because its collision is with `Response.ok`, the fetch API's own property, and that is exactly the blind spot the item names |

**And the ledger's own count had stopped describing it.** `verify_test.go`'s floor last moved at
v1.117.50, to 27, while the set grew to 36 — so the tree that shipped P05 would have tolerated
losing nine rows silently, the same erosion the floor exists to prevent. The count is bounded on
both sides now: it still fails when a row disappears, and it fails when the set outgrows it, naming
the number to write. The original reasoning — "adding a row should not need a test edit" — is
refuted by measurement: an edit that does not have to happen is an edit that does not happen.

## v1.117.120–.124 — sweep 13: the port-map seam, the arm that went dark, and a law driven at eleven doors

Six rows. The through-line repeats sweep 12's: **the entry was a hypothesis, and the grill's job was
to check it.** One item's stated blocker was false (257's "unimplementable at the current seam"),
one item's stated expectation was measured wrong (259 surfaces zero automatic reds), one item's
central premise was overturned and the item deferred (258), and one deepdive's own recommendation
did not survive contact (256's "one governor" would have republished every five seconds).

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a request the router received leaves nothing to delete** *(replayable: `send-time-handle-not-recorded`)* | `Map recorded no handle for a request the router RECEIVED — the mapping it may have created is undeletable and lives to lease expiry` | `TestARequestThatReachedTheRouterLeavesADeletableHandle`, whose fixture asserts the gateway RECEIVED the request before claiming anything, so the row cannot pass over an absence |
| **the PCP delete names a mapping that never existed** *(replayable: `pcp-delete-mints-a-fresh-nonce`)* | `the delete carries nonce X but the mapping was created with Y — PCP names a mapping by its nonce, so this delete names one that never existed and is a no-op` | `TestThePCPDeleteCarriesTheMappingsOwnNonce`. It was a no-op on the SUCCESS path too, and nothing could see it: the mock echoes the nonce without validating, and the one delete test drives NAT-PMP |
| **a UPnP delete removes whatever holds that port** *(replayable: `upnp-delete-not-identity-checked`)* | `delete of a mapping that is not ours returned <nil>` — and the test prints the DeletePortMapping envelope it should never have sent | `TestAUPnPDeleteRefusesAMappingThatIsNotOurs`, three rows including an IGD that answers nothing, plus a POSITIVE arm: a check that refuses everything passes every refusal row while breaking the teardown D15 requires |
| **a thirty-day arm polls the DHT at race rates** *(replayable: `rendezvous-cadence-is-flat`)* | `rendezvousInterval just past the race = 5s, want more than 5s — nothing steps down` | `TestTheRendezvousCadenceStepsDownButNeverStops`, which also asserts the cadence never becomes a CAP — lan.go's announce cap is only safe while it delegates late discovery to this loop |
| **the arm publishes once and is un-findable for 29 days** *(replayable: `arm-publishes-once-and-goes-dark`)* | `the arm published 1 times over ~12 periods — it publishes ONCE and the record then expires` | `TestAnArmRepublishesForAsLongAsItIsArmed`, driven with small periods because there is no fake clock in this package, plus a row asserting the D6 LAN-window suppression still holds |
| **a misaddressed mutation reaches whatever is active** *(replayable: `misaddressed-mutation-gets-the-active-doc`)* | `/api/pages addressed to an unknown document = 200, want 409` | `TestEveryMutatingRouteRefusesAMisaddressedDocument` — ADR-001's whole failure mode, driven at all **eleven** mutating routes where the Go side previously drove two |

**One row was refused twice before it counted, and both refusals were the harness working.** The
first attempt replayed against a HEAD that did not yet contain the test file, so `redproof.sh`
reported "with the defect applied, the check still PASSED" over `[no tests to run]` — a row for an
uncommitted check is a claim about a tree nobody has. The sweep-12 jsdom row hit the sibling case,
going red on a stimulus assertion rather than the one its `EXPECT` named.

**No row for the three body-first routes.** `/api/pages`, `/api/redact` and `/api/outline` parse
their whole multipart body and run the PDF operation before resolving the document — but the law
still holds, the commit is still refused, and there is no defect to reintroduce. It is a cost, filed
as its own item, not a failure.

## v1.117.126–.128 — sweep 14: three sections, and every premise in them was wrong

Four rows. The sweep took the `Low Hanging Fruit`, `Finding` and `Instrument Missing` sections of
the newly-partitioned backlog, and **not one item was what its entry said it was**: one was a route
short, one would have shipped a defect as its fix, and one had been parked for months behind an
artifact it never needed.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a handler parses 128 MiB before checking the pin** *(replayable: `mutating-route-parses-before-it-pins`)* | `handlePages (pages.go:41) reads the body at line 42 and does not resolve the addressed document until line 177` | `TestAHandlerThatCommitsResolvesBeforeItReadsTheBody`, which checks the ORDERING because no status code can: the resolve at the commit still refuses, so the law holds and only the cost is visible |
| **the refresh loop never resolves the lease it could not read** *(replayable: `upnp-lease-never-observed`)* | `ObserveLease was called 0 times — the refresh loop never resolves a lease the obtain could not report, so LifetimeObserved is decoration` | `TestAnUnobservedLeaseIsResolvedAndReported`, which asserts the LOG as well as the value: /pending 258's gate reads "actually OBSERVED", and an observation nobody can read is not evidence |
| **an observed-permanent lease written as a zero lifetime** *(replayable: `permanent-lease-written-as-zero`)* | `a NewLeaseDuration of 0 is a mapping that never expires — D15's crash floor is unbounded there` | `TestObserveLease`, whose fourth row exists to fail if anyone "simplifies" by writing the 0 into `LifetimeSec`, which `refreshAfter` reads as its opposite |
| **an XFDF checkbox read with the CSV cell reader** *(replayable: `xfdf-checkbox-read-as-csv-cell`)* | `a checkbox given its export-value name came back unchecked — the XFDF path is reading a form-data name with the CSV cell reader` | `TestAnXFDFCheckboxValueIsAnExportNameNotABoolean`. The row carries a second field on purpose — see below |

**One row had to be rebuilt to show the right failure.** The XFDF row's first draft put only the
checkbox in the document, and an unchecked result changes nothing, so pdfcpu refused the whole fill
with "no form fields affected" — the defect surfaced as an **error**. Its real shape is silent: any
real export carries other fields, they apply, the fill reports success, and the box is quietly
wrong. The row now carries a text field and a setup assertion that it landed, so what it
demonstrates is a wrong ANSWER rather than a refused operation. A red proof that fires for the
wrong reason is the same failure as a green one that never met the case.

**One defect has no row, and the absence is the finding.** `/api/assemble` was missing from the
pinning inventory — it commits via `commitBarrier` and was excluded on the ground that it "never
reaches commitMutation". Removing it again breaks nothing: the jsdom guard checks that every listed
route is real, and nothing checks that every real one is listed. A hand-kept inventory's
completeness is exactly what a hand-kept inventory cannot guard, which is why the ordering guard
above walks the package instead.

## v1.117.130 — sweep 15: the item was deferred and its grill found three live defects

Three rows, none of them from the item that produced them. `/pending 262` asked whether Nib should
retry a refused UPnP mapping with a permanent lease; the answer is that D15 makes that Dan's call,
so the item is deferred. Reading the branch to answer it found three things shipping — **two of
them opened by this week's own commits.**

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a UPnP refusal carried on a 200 read as success** *(replayable: `soap-fault-on-a-200-reads-as-success`)* | `an IGD that refused in the body while answering 200 was read as SUCCESS (err=<nil>) — Nib would publish a signed candidate naming a port that was never forwarded` | `TestAFaultOnA200IsStillARefusal`, whose two setup assertions establish that the POST was delivered and the device answered, so the row is about a response rather than a transport failure |
| **a failed obtain drops its delete handles** *(replayable: `failed-obtain-drops-its-delete-handles`)* | `ceremonynet.go:257 returns without closing the mapper` | `TestAFailedObtainStillClosesItsMapper` — a SOURCE scan, and it says so: the call site builds its own `portmap.Client` and cannot be driven with a fake |
| **a republish orphans the mapper it replaces** *(replayable: `replacing-the-mapper-orphans-the-old-one`)* | `replacing the stored mapper left the old one open (Unmap 0, want 1) — its refresh goroutine keeps running and its router mapping outlives the ceremony` | `TestReplacingTheStoredMapperClosesTheOldOne`, with a setup assertion that the first mapping was still live at the moment it was replaced |

**Two of the three are regressions from the four days before them, and that is the entry worth
re-reading.** v1.117.120 gave the mapper a send-time delete handle to close /pending 257's leak, and
in doing so made an existing early return into a leak of exactly the kind it was closing.
v1.117.123 turned a one-shot publish into a republish loop and made an existing overwrite into an
orphan. Neither was visible from the change that caused it: both needed a reader coming at the same
seam from a different question. **A fix that closes a leak at one door is the moment to walk the
other doors**, and the grill that found these was pointed at a third thing entirely.

## v1.117.133–.135 — sweep 16: the disposition pass's own backlog, worked

Six rows. This sweep's items were the ones filed by the disposition pass that followed sweep 15 —
findings earlier grills had produced and earlier sweeps had left in prose. **Every one of them was
a real defect, which is the argument for the pass**: nothing here was invented to justify a filing.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a refused router is told it stayed silent** *(replayable: `refused-router-told-it-was-silent`)* | `a router that ANSWERED and refused is told Nib got no answer from it — the one thing that is demonstrably untrue in this case` | `TestARefusedGatewayIsNotToldItStayedSilent`, with a carrier-NAT control so the fix cannot become a blanket "always offer a port-forward" |
| **the refusal flattened one level lower** *(replayable: `refusal-flattened-in-the-client`)* | `a gateway that ANSWERED and refused produced portmap: no mapping obtained — indistinguishable from no gateway at all` | `TestARefusalIsCarriedOutNotFlattened`. **This row exists because the test caught the first draft of its own fix**: carrying the refusal out of `mapWithSuggestion` leaves it flattened in `tryGatewayProtocols`, and the outer check then sees `ErrNoMapping` forever |
| **a definitive refusal records a delete handle** *(replayable: `refusal-records-a-delete-handle`)* | `a DEFINITIVE refusal recorded 1 delete handle(s) — a UPnP delete is keyed on the external port with no ownership check` | `TestMapViaUPnPLoop`, the first test of any kind over that orchestration — the rule had a comment and no coverage because the loop was untestable |
| **an XFDF in another encoding refused as invalid** *(replayable: `xfdf-encoding-refused-as-invalid`)* | `an XFDF declaring ISO-8859-1 was refused: invalid XFDF: xml: encoding "ISO-8859-1" declared but Decoder.CharsetReader is nil` | `TestAnXFDFInAnotherEncodingIsRead`, whose fixture is asserted NOT to be valid UTF-8 — or it would pass with the fix removed |
| **discovery spends the whole budget first** *(replayable: `ssdp-burns-the-whole-budget`)* | `the post-answer grace (2s) is not shorter than the discovery budget (2s), so an IGD that answers immediately still costs the full budget` | `TestTheUPnPBudgetLeavesRoomForTheCallsItHasToMake`. The wire timing is not driven and the test says so; the arithmetic is where the defect lives |
| **the arm republishes slower than its record lives** *(replayable: `arm-republishes-slower-than-its-record-lives`)* | `the arm republishes every 16m0s against a record that lives 8m0s — the record expires before it is replaced` | `TestAnArmedSideStaysFindableForItsWholeWindow` |

**One clause was deliberately NOT written, and the reason generalises.** The arm-side guard could
have asserted that the record's life covers the arm's window. That is unsatisfiable:
`MaxCandidateLife` is a reader-side ceiling every peer enforces, so no expiry can cover thirty days
and the assertion could only ever fail. A test that can only fail is the mirror image of one that
can only pass, and neither tells you anything — so the clause is about COVERAGE instead, which is
the property that is actually true and actually checkable.

## v1.117.139 — /pending 276: the page-compare hash, and the reduction under it

Two rows, both tier 3, both about `pageDHash`. The first is the defect the instrument was built to
find. The second is the one the instrument was *complicit in*, and it is the more interesting entry.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **the gradient's sign decides the result** *(replayable: `compare-hash-gradient-sign-decides`)* | `the same page under a +10% illumination gradient is 0 bits away and under a -10% gradient 25, against a threshold of 12 — a scan of one page under an uneven lamp does not match itself` | `two sparse text pages…`, `an illumination gradient does not decide the result…` and the width guard, in `test/ui/compare-hash.test.mjs`. A strict `>` files all ~22 tied pairs of a mostly-paper page under "darker", so a brightening ramp moves nothing and a darkening one flips every one of them |
| **the reduction point-samples** *(replayable: `compare-hash-reduction-point-samples`)* | `a full page of text is 4 bits from blank paper against a threshold of 12 — a dropped or blank-fed sheet would align against a page of content` | `a blank sheet does not pair with a page that has content on it`, driven by `sparseField` — paper, a heading, eight lines |

**The second row is a lesson about instruments, not about hashes.** `pageDHash` reduced its render
with `ctx.drawImage(canvas, 0, 0, 9, 8)` and the comment on that line called it a box filter. It is
not one: Chromium's default smoothing on a ~150px-to-9px reduction effectively point-samples, so
the hash was reading 72 individual pixels and every property a perceptual hash exists for — noise,
texture, halftoning, a page of text averaging to grey — never reached it.

Four green tiers could not see it **because the test reduced the same way, with the same line.** The
copy agreed with the defect and confirmed it back to the product. Nothing in the assertion set could
have caught that, because agreement between two implementations of the same mistake looks exactly
like agreement between two implementations of the same rule. What found it was a probe that printed
the raw grid — nine flat columns coming back as the exact column greys with no blending at all.

The fix was structural as well as arithmetic: `gridMeans`, `dhashFromGrid` and `hamming` are now
exported and the instrument calls **the product's** versions, so the only thing left on the test's
side of the seam is the fixture and the page canvas.

**Two claims that measurement corrected, recorded because both were confident and wrong.** The grill
predicted "every content page pairs with a blank page"; against the nine-column fixture a blank was
never close, and the finding only reproduced against a realistic sparse page — where it was worse
than predicted. And the numbers that sized the fix came from a replica of the reduction rather than
the product; the replica box-filtered, the product did not, and every distance it predicted was
wrong. The replica said a text page was 23 bits from blank. The browser said 4.

## P07.S08 — the trust page describes a ceremony of N, and overflow stops being silent (v1.117.144)

Four rows, all tier 1. Two are about what the page *says*, two about whether anyone can *read* it.
The fourth is the interesting one: it is a row that **could not have been recorded the day before**.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **one paragraph reverts to the two-party wording** *(replayable: `readme-still-says-two-people`)* | `the rendered readme still says "two people" — the page describes a ceremony of exactly two, and P07 makes it N` | `TestRenderedReadmeNoLongerSaysTwoParty`, against the RENDERED page rather than the Go constant |
| **`RenderReadme` stops refusing an oversized body** *(replayable: `readme-overflow-renders-silently`)* | `RenderReadme() error = <nil>, want ErrReadmeOverflow — a body past the page renders without complaint, which is the silent failure this door exists to stop` | `TestRenderReadmeRefusesAnOverflowingBody` |
| **the refusal is inert and the body grows into the blocks** *(replayable: `readme-body-overflows-the-block-stack`)* | `the last body baseline is 189 and the signature-block stack starts at 220: 40 lines is 31pt too many. The block appearance is an opaque fill, so it does not overlap the trust text, it erases it` | `TestReadmeBodyClearsTheAttestationStack` |
| **`#aboutMain` is deleted and the six claims survive in an HTML comment** *(replayable: `about-dialog-deleted-claims-survive`)* | `could not locate the About page's #aboutMain block in web/index.html — this scan would otherwise read the whole file and pass on a comment, so it fails rather than reporting a drift check it did not perform` | `TestAboutCopyContainsTrustClaims`, rewritten to read the dialog's TEXT (the copy is on the About page since ADR-108) |

**The fourth row is the fifth instance of a hole this file already records three times.** The guard
was `strings.Contains` over the whole of `web/index.html`, and it is the *sole* discharge of P07's
C08. Measured against exactly this mutation before the rewrite: with the dialog deleted outright and
the six claim strings left behind in one comment, the old form returned **true for all six**. The
vacuous-green table above records the same shape at `published.test.mjs` (second),
`TestNothingDecidesOnTheArrivalInterface` (third) and `TestResolutionLivesOutsideTheDiscoveryPackage`
(fourth), each time with the fix written one file away from the previous one.

**Two instruments were proposed for the overflow rows and both measured blind**, which is why the
guard reads a computed number rather than the artifact. `RenderReadme` computes a last baseline of
**−189** at 61 drawn lines, but pdfcpu **clamps** what it emits — a requested `y` of `−50` and of
`−5000` both land at **421.0**, A4's vertical centre — so 62 runs collapse to **49 distinct
baselines with 14 sharing one**. Reading the *rendered* position therefore saturates: forty overflow
lines and four hundred are indistinguishable. Reading the *extracted text* is blind too, because
every overflowing line is still in the content stream. And `PageCount` cannot move at all, because
the spec hardcodes `"pages": {"1": …}` — which is why `TestRenderReadmeOnePage` has never been able
to fail on this and now says so in its own doc comment.

**A third instrument was rejected for the text rows, for the opposite reason.** `digitorus/pdf`
returns one run **per glyph** with `W=0` and spaces expressed as positioning rather than glyphs, so a
naive join yields `"Aboutthisco-signeddocument"` and `contains("two people")` comes back **false
against the un-rewritten page**. Built that way, the load-bearing negative clause would have passed
*before* the work was done. The rows use `api.ExtractContent`, whose literal `(…) Tj` runs are joined
and whitespace-collapsed so a phrase spanning a wrap boundary still matches.


## L1 and L2 become replayable, and a patch stops being able to lie (v1.117.151)

Two rows, both tier 1, closing the two-thirds of the Stage-6 pin (verification pack V1) that
had never been replayable. The pin says **each** of L1, L2 and L3 ships a negative fixture
planting a violation of *that law specifically*, and each earns a row here. L3 is P07.S03's.
Before this, **zero of the 69 recorded rows drove an L1 or L2 guard** — their entries were
prose: proven red once, re-checked by nothing.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **a non-test file lets wire data reach a pin** *(replayable: `l1-wire-derived-pin`)* | `zz_l1fixture.go: redProofWireDerivedPin sets candidate.Fingerprint from wire-derived data ([]byte(seen.From.String())). L1: nothing learned from the network may influence WHICH peer is accepted — the pin comes from the vault` | `TestNothingWireDerivedReachesAPin` |
| **`Initiate` stops calling `runVerification`** *(replayable: `l2-exchange-reached-unconfirmed`)* | `Initiate never asked the verifier — the path reaches the document exchange unconfirmed, which is exactly what L2 forbids` | `TestL2NoDocumentBytesCrossBeforeBothConfirmations`, on BOTH transports |

**The L1 row is the one the item was named for.** This file cited
`zz_l1fixture.go: redProofWireDerivedPin` as though it were a durable fixture and **no such
file was ever in the tree** — a throwaway recorded as a record, which is exactly what
`build/redproof.sh` exists to make impossible. The fixture now lives inside the patch, so it
is re-applied on every replay and cannot rot unnoticed. Note what its guard's shape forced:
`TestNothingWireDerivedReachesAPin` is an AST taint analysis over **non-test** files, so the
fixture has to be real Go in the package rather than a test helper — which is why the patch
adds a whole file, and why a throwaway was tempting in the first place.

**The L2 row proves which of its guard's two assertions is load-bearing.** The guard drives
four entry points with a declining verifier and asserts both that the call fails with
`ErrVerificationDeclined` **and** that the verifier was actually called. A path that never
asks fails too — for another reason — so it satisfies the first assertion while being the
precise defect L2 forbids. The planted defect fires the second one.

### And a patch can no longer carry more than the defect it names

`TestEveryRedProofPatchTouchesOneFile` is new, and it comes from a defect found in this
repo's own rows a version earlier: four P07.S08 patches had been generated with a bare
`git diff` while `test/redproofs/*.patch` are **themselves tracked**, so each regeneration
swept the previously-rewritten patches into the next. One reached 214 lines and six hunks for
a one-comment mutation — and **all four still replayed green**, because a patch carrying
extra hunks still applies and the `PROVE` command still fails for its own reason and prints
its own `EXPECT`.

**`build/redproof.sh` structurally cannot see this.** A red proof asserts that a defect makes
a check fail; it never asserts that the patch contains *only* the defect. The new guard is the
missing half, and it was free: all 71 patches already touch exactly one file, so the rule was
an invariant the set obeyed and nothing enforced.

## P07.S02 — the commitment stops folding what it claims to bind (v1.117.153)

Five rows, all tier 1, all replayable. The slice was re-scoped at its grill from "convene, behind
one door" to the half that is **irreversible** — everything inside a signed preimage or a hashed
structure — because three of these five are defects that could not be fixed after the first record
existed in the field.

**Two of the five are defects in GUARDS, not in features**, which is the shape this project keeps
finding: the check that would have caught the mistake was itself a claim.

| the defect, restored | what goes red | the check |
|---|---|---|
| **the embedded-files axis is dropped from `ContentDigest`** *(replayable: `ceremony-digest-blind-to-exhibits`)* | `an exhibit's contents changed under an unchanged filename and the digest did not move` | `TestContentDigestCoversAttachedExhibits`, three arms — contents, rename, removal — because "some mutation moves it" cannot stand in for three. Measured before building: a `Schedule-A.txt` reading `rent is 1000/mo` re-added as `rent is 100000/mo` left the digest byte-identical and `CheckDocument` nil. The exclusion was *argued* — "tamper-evidence for everything else is what the signatures are for" — and the argument fails in the pre-signature window, which is the **only** window this digest is checked in |
| **`Party.Capacity` is on the struct and out of `rosterPreimage`** *(replayable: `ceremony-capacity-outside-the-commitment`)* | `Party.Capacity varies (alpha vs beta) and RosterHash does NOT move, so the field is OUTSIDE the commitment` | `TestEveryPartyFieldIsInTheCommitment`, **rewritten from a claim into a measurement**. It compared a hand-maintained `inPreimage` map against `reflect.TypeOf(Party{})` and never against the preimage — measured on a pristine export, `Capacity` declared in the map ALONE ships green with `Director` and `Witness` hashing identically, and the guard's own failure message pointed the implementer at the map. It now drives the preimage per field, so there is nothing to silence |
| **`Verify` stops refusing a non-canonical record** *(replayable: `ceremony-record-not-canonical`)* | `…produced a record whose signature still verifies and Verify said <nil> — want ErrNotCanonical` | `TestAVerifiedRecordIsCanonical`, three axes (hex case, sub-second, non-UTC). **Each arm asserts the mutation does NOT break the signature before asserting the refusal** — otherwise the axis would already be committed and the row would be vacuous. `rosterPreimage` hex-decodes fingerprints, so the commitment is case-FOLDING: two byte-different rosters share one valid `ConvenerSig` |
| **`MatchesRecord` stops comparing the commitment** *(replayable: `one-invitation-many-records`)* | `the invitation for one ceremony ACCEPTED a second signed record with a different intent` | `TestOneInvitationMatchesExactlyOneRecord`. Measured: the per-field checks compare **nothing that varies between two records sharing a roster**, so a convener could run two chains under one ceremony id — one party carried a lease, another a deed of sale at a different price — and every check passed |
| **`CheckDocument` stops reading the record's digest version** *(replayable: `digest-version-bound-not-carried`)* | `a digest-rule skew reported <nil> — want ErrDigestVersion` | `TestADigestVersionSkewSaysSoRatherThanAccusing`, which asserts the **sentence** and not only the sentinel: both numbers present, and the tampering wording absent. `ContentDigestVersion` claimed in its own doc to prevent this and could not — bound INTO the digest, three occurrences in the tree, no reader anywhere. Binding a version inside a hash changes the number without giving any reader something to compare |

### The two guards that were claims, and how they now differ

`TestRosterHashCoversEveryAxis` names nine `Record` axes and says why each matters. That is worth
keeping — the reasons are the specification — but a hand list **cannot notice a tenth**, and
`Record.DigestVersion` was the tenth. `TestEveryRecordFieldIsInTheCommitment` now drives every field
with one named exclusion (`ConvenerSig`: a value cannot be inside the preimage it signs). Dropping
`DigestVersion` from the preimage turns the new guard red **while the nine-axis list stays green**,
which is the demonstration that the completeness half was needed.

Neither of those is recorded as a replayable row, deliberately: the `ceremony-capacity-outside-the-commitment`
patch already exercises the same mechanism one level down, and a second row proving the same class
would be a row that reads as coverage without adding any.

### And one the slice could not close

`TestARecordSurvivesIncrementalSignatures` was cited — in this file's ancestors, in `embed.go` and in
the plan — as discharging D20's hop-4 clause. It **signed invisibly**, so its final assertion was
unconditionally true. It now asserts the LIMIT: a *visible* signature moves the digest, so
`CheckDocument` fails from hop 2 on an honest ceremony. That is a measured boundary, not a fix — the
per-hop continuity mechanism is S05's and S06's, and the repair the plan had adopted (byte prefix
plus `AddedAfter == false`) was measured at this slice's grill to **pass** on a document whose first
page had been blacked out by the last signer.

## P07.S02a — convene exists, and three guards could not see it (v1.117.155)

Five rows, all tier 1, all replayable. **Four of the five restore a defect that the check written
for it could not see** — the slice's own finding, and the reason its ledger entry reads the way it
does: the code was mostly fine and the instruments were not. Every one was found by mutating the
subject and re-running; none by reading.

| the defect, restored | what goes red | the check |
|---|---|---|
| **`handleSave` loses its `ceremonyFreeze` call** *(replayable: `save-route-escapes-the-ceremony-freeze`)* | `/api/save (handleSave) is a MUTATING route and reaches neither a commit door nor ceremonyFreeze` | `TestEveryMutatingRouteReachesTheCeremonyFreeze`, reading tier 2's `MUTATING` inventory from its own file rather than restating it. `handleSave` reaches neither commit door — it writes the file itself — so a freeze hung on `commitMutation` and `commitBarrier` covered eleven routes and not this one. **The patch deletes the call and KEEPS the comment**: the first draft substring-matched the raw body, and `handleSave` names both doors only inside the prose explaining that it reaches neither, so the guard read that sentence as proof of coverage and this exact deletion left the suite green. If the comment-stripping is ever removed, this row goes green and says so |
| **`PrepareCeremonyDocument` becomes `return pdf, nil`** *(replayable: `convened-document-never-built`)* | `the convened document has 1 pages, want 4 — pages are allocated from the SIGNING count` | `TestTheConvenedDocumentIsBUILT`. Measured with this exact mutation applied: **every convene test in the package stayed green.** `CheckDocument` proves hash-then-embed and cannot see whether a page was ever appended — and `Convene`'s doc comment refuses dependency injection *precisely* on the ground that "the guard would not go green with the readme never appended". It did. The assertion is written against `SignaturePagesFor(signing)` rather than a literal, with a setup assertion that the signer count and the roster length **straddle a page boundary**: an earlier fixture used seven signers of eight parties, which both round to two pages, so the assertion was correct and could not fire |
| **`atomicfile.WriteDurable` becomes `os.WriteFile`** *(replayable: `durable-write-writes-through`)* | `the file kept inode N, so the bytes were written THROUGH the existing file` | `TestWriteDurableREPLACESTheFileRatherThanWritingThrough`. The package's other two tests — content-at-the-requested-mode, and overwrites-leaving-no-temporary — **both stay green against this patch**, because `os.WriteFile` satisfies every observation they make, and the one test that could tell them apart hit its own `t.Skip`. It now discriminates on **inode** and on the mode of a file pre-created at 0644, which is the state `os.WriteFile` preserves and a rename does not — `os.WriteFile` honours perm only on CREATE |
| **a second `Contents` decoder, receiver named `out`, in `builtin.go`** *(replayable: `contents-decoded-outside-the-door`)* | `these decode a Contents payload outside decodeContents: [builtin.go:recentFromPayload]` | `TestEveryContentsDecodeGoesThroughTheDoor` — ADR-009 asserted on the **routing**, not on each site's behaviour. The first draft counted the literal `json.Unmarshal(plain, &c)` in `vault.go` alone, so a decoder spelled differently evaded it and `builtin.go` was never read at all. A payload read outside the door means a vault written by a newer Nib is accepted and the next ordinary `AddRecent` — opening any PDF — rewrites it without the keys this build does not know. For a ceremony invitation secret that is the only copy |
| **`WriteMirror` writes `record.json` before `document.pdf`** *(replayable: `mirror-record-written-first`)* | `the record was written FIRST, so a torn write leaves (record, no document)` | `TestTheRecordIsTheCommitPoint`, the one guard here that was right as first written. A torn write in that order leaves a state **byte-identical** to the deliberately document-less mirror `WriteMirror` itself creates, so a resuming party cannot tell "no document yet" from "the document was lost". The stimulus is a `record.json` path made unwritable by a directory in its place, **asserted unwritable before the write is attempted** — without that, "document.pdf exists" says nothing about ordering |

### What these four have in common

Not one of them was a wrong computation. In each case a property was stated correctly — in a doc
comment, in a plan bullet, in the guard's own name — and the check written to hold it could be
satisfied without the property being true: by prose that named the call, by a hash that could not
observe the axis, by a `t.Skip`, by a spelling. **The tell is the same every time: patch the
subject to do nothing at all and see whether anything goes red.** Four of these five did not, and
none of the four would have been found by reading.

## The replay set replayed WHOLE, for the first time — eight of eighty-one were invalid (v1.117.156)

Recording P07.S02a's five rows meant running the harness anyway, so the whole set was replayed
rather than just the new rows. **Eight of eighty-one did not re-prove.** The set had never been
replayed end to end: `/pending 275` — "the red-proof archaeology" — was carried open for five
sweeps, attempted by none, and declined.

Every one of the eight had been counted as coverage the whole time. `verify_test.go`'s floor sees
a row that **disappears** and cannot see one that no longer re-proves; it says so in its own
comment, and the eight are that comment measured.

| row | how it failed | why |
|---|---|---|
| `added-after-fails-closed` | **the check still PASSED** | the sharp one — see below |
| `roster-entry-carries-a-name` | red, but **not for its own reason** | P07.S02 rewrote the guard "from a claim into a measurement", so its sentence changed; the `EXPECT` token still named the old one. The row's defect still fires — a stale token cannot be told from a deleted check by an exit status, which is the whole reason the token exists |
| `cgnat-told-to-port-forward` | STALE | `/pending 263` added the `mapRefused` branch above the one the patch cut |
| `deferral-silently-ignored` | STALE | `published.test.mjs` grew; the hunk moved ~100 lines |
| `failed-obtain-drops-its-delete-handles` | STALE | the `markMapRefused` block landed directly above the deleted `mapper.close()` |
| `hop-starts-inside-its-own-budget` | STALE | P07.S02a re-pointed the check at `ceremonyHopBudget()`, rewriting the lines the patch replaced |
| `stale-consent-on-new-session` | STALE | P05.S09 generalised `se.ln == ln` into a `consentAnchor`, so the guard the patch removes is spelled differently |
| `upnp-delete-not-identity-checked` | STALE | the two inline checks moved into `verifiedUPnPEntry` when a second caller needed them (ADR-009) |

All eight are re-recorded against `62424f9` and replay green.

### The one that was not bookkeeping

`added-after-fails-closed` applied cleanly and **the check passed with the defect in place**. That
is the harness's second failure mode, and it means the ledger's claim about that row was false.

The row cuts `addedAfterVerdict`'s `return trailing || err != nil` down to `return trailing` — the
fail-closed rule, which is a *named function* precisely because "an inline expression is one
careless refactor away from `a` alone, and nothing would fail". `TestAddedAfterFailsClosed` drives
it as a five-row table. **Not one of those rows could see the error arm any more.** `/pending 270`
later added a disagreement rule ahead of it —

```go
if librarySawSigners && !sawSignature { return true }
```

— and every table row carrying `err != nil` also satisfies *that*, or satisfies `trailing` alone.
So the arm the test is named for had been uncovered since 270 landed, and the table still read as
though it were tested. The missing case is the one where both enumerations agree a signature is
present and nothing trailing was found, so the error is the only thing left that can warn; it is
now the table's third row, and with it the defect goes red again.

**The verdict could have gone quiet exactly the way the guard did** — which is the sentence the
guard's own doc comment already contained, about the verdict, and not about itself.

### What this changes

`./build/redproof.sh --all` now replays the set as one command, reports every failure rather than
the first, and exits non-zero if any row did not re-prove. The gap was never that nobody knew —
`verify_test.go` names it, and so does the v1.117.39 entry above ("a sweep that adds rows should
replay the whole set, not just its own"). The gap was that doing it meant hand-rolling a loop, and
**an audit that has to be improvised each time is one that happens once every eighty-one rows.**

## P07.S02b — the invitation is consumed, and D22 turned out to be a hub (v1.117.157)

Seven rows, all tier 1, all replayable. **Two restore defects this slice INTRODUCED reachability
for** — `AddCeremonyPeer` and `PruneCeremonyPeers` had no production caller until now, so their
bugs had never been reachable — and one restores a state the product was actually in.

| the defect, restored | what goes red | the check |
|---|---|---|
| **a ceremony pin renames a pin the user made** *(replayable: `ceremony-pin-renames-a-user-pin`)* | `the ceremony renamed the user's peer to "Party 2"` | `TestACeremonyPinNeverRenamesAPinTheUserMade`. `addPinned` assigned the label unconditionally while `AddCeremonyPeer`'s doc said an existing pin is never downgraded — true of `Ceremony`, false of `Label`. Accepting an invitation would have overwritten the user's private nickname with whatever the convener published: **a stranger editing this machine's peer list by inviting it.** Two controls guard the fix from becoming "labels are frozen" — the user renaming their own peer still works, and an unnamed pin may be filled in |
| **ending one ceremony unpins a peer another still needs** *(replayable: `one-ceremony-prune-unpins-another`)* | `ending ceremony A removed a peer ceremony B still needs` | `TestTwoCeremoniesCanShareAPin`. Measured on a probe before the fix: two `AddCeremonyPeer` calls for one fingerprint left `ceremony-A`, and pruning A removed the pin outright, so B's next arm refused an unpinned peer the user never unpinned. `PinnedPeer.Ceremony` became `Ceremonies`, a set; `contentsVersion` 1 → 2, with no migration because there was no population. The same counterparty across two matters is the **ordinary** case for this product's user |
| **the consent gate never reconciles the document** *(replayable: `consent-gate-skips-the-arrival-check`)* | `Confirm does not contain "checkArrival("` | `TestTheConsentGateRoutesThroughTheArrivalCheck` — ADR-009, on the ROUTING, with `//` stripped. It asserts three orderings, not just the call: before `setPending` (C17's clause IS the order — an unreconciled document read and accepted is one already signed), before `saw.mark()`, and that a decline prunes while a consent **timeout** does not |
| **a TCP ceremony hop runs with no ceremony** *(replayable: `ceremony-session-loses-its-ceremony`)* | `serveOneSession reads ` + "`anchor.cer`" | `TestEveryCeremonySessionGetsItsCeremony`. The anchor carries a ceremony only on the QUIC coordinator path, so a TCP hop got nil — and `ReDeliverer`'s contract says nil means *"the manual/LAN path, which has no ceremony hop to key on"*, false there. **Structural, and the gap is measured rather than assumed:** the re-delivery test that exists runs the QUIC path and stays GREEN against this patch. A tier-4 drive is `/pending 289` |
| **the arrival check accepts any document** *(replayable: `arrival-check-accepts-any-document`)* | `a document with no ceremony record at all was accepted` | `TestTheArrivalCheckRefusesADocumentTheInvitationDoesNotDescribe`, two arms that fail differently — no record at all, and a valid record for a DIFFERENT ceremony — with the control driven FIRST, because a gate that refuses everything satisfies both |
| **accepting an invitation pins nobody** *(replayable: `accept-pins-nobody`)* | `after accepting the invitation, arming still failed` | `TestAcceptingAnInvitationRemovesTheManualPin`, written as **arm fails → accept → arm succeeds** rather than as "a pin appeared in the vault". The refusal this closes is `handleSessionArm`'s, and a pin that does not satisfy the door it was made for satisfies nothing |
| **convening pins nobody** *(replayable: `convene-pins-nobody`)* | `is not pinned after convening` | `TestConveningPinsItsRosterAndKeepsTheSecretOutOfTheMirror` — **the first Go test of any kind over `POST /api/ceremony/convene`.** S02a live-verified that route with a scratchpad script that no longer exists, so between the two slices the product's only ceremony-creating surface was exercised by nothing committed |

### What is NOT recorded, and why

`CheckDocument`'s absence from the arrival gate has no row, because the defect it would restore is
one the code cannot be in: the clause was **refuted**, not implemented and then guarded. Probed on
the real receive path — the hop-1 receiver's copy carries one valid signature, its record extracts
and verifies, and `CheckDocument` answers *"these are not the same document"*, accusing an honest
convener. A row would encode the wrong lesson.

The `MatchesRecord` completeness guard has no row either. Its own mutation — cutting the
whole-`Party` comparison down to fingerprints — is one level down from
`ceremony-capacity-outside-the-commitment`, already recorded at P07.S02, and a second row proving
the same class reads as coverage without adding any.

## P07.S03 — L3 gets a door (v1.117.159–.160)

Six rows, all tier 1, all replayable. **L3's negative fixtures are its own** — not shared with L1
or L2 — which is the slice's own acceptance clause and the reason the L2 population floor was
*updated* rather than loosened when `Receive`'s signature changed.

| the defect, restored | what goes red | the check |
|---|---|---|
| **the prefix is no longer compared against the roster** *(replayable: `l3-admits-the-wrong-prefix`)* | `want the signatures on this document are not the ceremony's signing order` | `TestTheGateRefusesEachThingByName`. **The assertion is the SENTENCE, and that is the finding**: with the identity check off the gate still refuses — it counts signatures and computes a different "next" — so a row asking only "was it refused?" would stay green. What it *says* is *"it is not this party's turn"*, sending the user to wait for a turn that will never come |
| **the prefix is no longer required to be cross-bound** *(replayable: `l3-admits-an-uncrossbound-prefix`)* | `prefix not cross-bound: admitted` | same test, its own fixture: A signs accepting a stranger who never signs, B signs on top so A's cross-binding is due, and the identities ARE the roster prefix — asserted before anything is graded, so a red here cannot be about order. The LAST signature is exempt by construction, measured on a three-signature chain |
| **the document's verify state is no longer asked** *(replayable: `l3-admits-an-unreadable-signature`)* | `want ErrPrefixUnproven` | `TestAnInvalidPrefixSignatureIsRefused`. **A broken signature does not report itself invalid — it VANISHES.** Measured: a body tamper leaves `sign.Verify` reporting `unsigned` with zero signers, a corrupted `/Contents` leaves it `invalid`, also zero. `ReadAttestations` iterates `st.Signers`, so the per-signature `Valid` check cannot fire and an attestation-only gate reads an unreadable document as "nobody has signed yet" |
| **a substituted proceeding is admitted** *(replayable: `l3-admits-a-substituted-proceeding`)* | `substituted proceeding: admitted` | same test. Valid signatures, right order, right identities — committing to a ceremony that is not this one. Its reach is limited today and the limit is a separate assertion, not a comment: no production attestation carries a commitment yet, so `TestTheCommitmentCheckIsLimitedUntilS04` skips loudly the day one does |
| **the channel binding reads the FIRST signer** *(replayable: `channel-binding-reads-the-first-signer`)* | `The channel binding is reading the first attestation` | `TestTheChannelBindingReadsTheLastSigner`, at THREE signatures — at N=2 index 0 and index last are the same attestation and every other test in the package is green either way. Conditioning `len(ats) != 1` is what made this reachable: at hop k, `ats[0]` is the party who signed first, not the one on the other end of the connection |
| **the INITIATING side skips the gate** *(replayable: `initiating-side-skips-the-l3-gate`)* | `a party signed out of roster order through the initiating door` | `TestTheInitiatingSideIsGatedToo`. It asserts that **nothing was signed**, not merely that an error came back: `buildCoSigned` applies the local signature and a signature cannot be taken back off a document — the same reasoning the ceremony deadline check one caller up already states |

### The routing guard has no row, deliberately

`TestEveryContributionEntryPointReachesTheGate` was mutation-tested in both directions while it was
written — delete the call in `internal/p2p` and it names `coSignExchange`; delete it in
`internal/server` and it names `buildCoSigned`. It earns no row because the two rows above already
restore exactly those deletions and assert the *behaviour* that follows, which is strictly more
than the routing claim. A row proving the guard notices a deletion whose consequence is already
recorded twice would read as coverage without adding any.

## P07.S03a — L3 on the wire (v1.117.162)

Five rows, all tier 1, all replayable. **Two of them restore the state the product was actually
in**, and one restores a defect that would have been introduced by the obvious implementation.

| the defect, restored | what goes red | the check |
|---|---|---|
| **an L3 refusal reaches the initiator as EOF** *(replayable: `l3-refusal-arrives-as-eof`)* | `want ErrNotYourTurn` | `TestAnL3RefusalReachesTheInitiatorByName`, end to end over **both** transports. This is where the product was: `refusalAck` recognised two classes, everything else wrote no frame and closed, so a refusal arrived as `receive co-signed document: EOF` — a network fault, inviting the retry a refusal must not invite. The test's stimulus asserts both ends negotiated v2 first, without which it would pass forever on a transport where ALPN was never wired |
| **a named refusal is sent to a peer that cannot read one** *(replayable: `named-refusal-sent-to-an-older-peer`)* | `was sent to a peer that did not negotiate it` | `TestARefusalIsOnlySentToAPeerThatCanReadIt`. **The D32 violation the negotiation exists to prevent.** A build predating this version maps a one-byte reply and otherwise falls to the prefix check, so an unfamiliar frame makes it tell its user *"returned document is not the one sent this session"* — a tampering verdict about an honest peer, produced by a version skew. The guard's other half stops the fix becoming "send nothing to anybody" |
| **the initiator maps only one-byte refusals** *(replayable: `initiator-maps-only-one-byte-refusals`)* | `want ErrNotYourTurn` | same end-to-end test. The named refusal is two bytes, so the old length gate sends it past to the prefix check and the honest peer that just refused is reported as having returned a replay. The discrimination is a property of the bytes — `refusalFor` checks its own shape, a document is never two bytes, and every PDF begins `%PDF-` (0x25, not 4) |
| **an unknown code decodes to a known one** *(replayable: `unknown-refusal-code-decodes-to-a-known-one`)* | `want ErrRefusedUnknown` | `TestEveryRefusalCodeRoundTripsToItsOwnSentinel`, which walks the whole enumeration in **both** directions — a wire code is a value two builds must agree on, and two tables that map it are a protocol that can disagree with itself, which is the defect `refusalAck`'s own doc records from the last time |
| **an ALPN config site drops the v2 offer** *(replayable: `alpn-site-drops-the-v2-offer`)* | `sets NextProtos to something other than sessionALPN` | `TestEveryALPNConfigSiteOffersTheSameList`. Connections through that listener never negotiate, so L3 refusals on that path silently revert to EOF — and **every behavioural test stays green**, because they drive the sites left alone. The population-floor shape, one layer below `TestL2CoversEveryDocumentCarryingEntryPoint` |

### The `check()` exclusion has no row, and it is guarded anyway

`Channel.check()` must NOT require `Proto`: empty is a legal value meaning "this peer predates the
versioned session protocol", so requiring it would refuse every older peer outright — a one-line
mistake with a total blast radius. `TestTheNegotiatedProtocolIsNotRequiredByCheck` holds it. No
row, because the patch would be a one-line addition to a function whose every other line is a
requirement, and a row restoring "somebody added a field to a list" teaches nothing the guard's
own failure message does not already say.

### Two older rows went stale in the same change, and `--all` is what found them

`cosign-decline-arrives-as-eof` and `timeout-reported-as-decline` both patch `refusalAck`, whose
signature changed here — so both applied cleanly against the code they were written for and not
against this one. Neither the Go suite nor any individual replay would have said so: a stale row
fails only when somebody re-proves it, and until v1.117.156 re-proving the whole set meant
hand-rolling a loop.

**This is the second time in one day.** The first replay of the whole set found eight invalid rows
of eighty-one; this one found two of ninety-nine, on the same day the change that staled them was
written. The difference is that `./build/redproof.sh --all` now exists, so the gap between "a row
stopped being valid" and "somebody noticed" is one command rather than one archaeology project.
Both re-recorded against `9f8a36e` and replaying green.

## P07.S03b — the refusal that arrived and was then dressed as a network fault (v1.117.165–.167)

One row, tier 1. It is the layer above `P07.S03a`'s, and it is what made that slice's fix
invisible from outside.

| the defect, restored | what goes red | the check |
|---|---|---|
| **a refusal is reported as a connect failure** *(replayable: `refusal-reported-as-a-connect-failure`)* | `a refusal wearing a transport sentence` | `TestARefusalIsNotReportedAsAConnectFailure`. Both lifts are in the patch, because a rule enforced at one of two doors is the ADR-009 shape: `diagnosis.go` reaches `connectFailure` independently of the handler. Measured at **tier 4**: the refusal crossed the wire correctly and came out of the API as `{"error":"could not connect to peer: a co-signature takes exactly one prior signer"}` — a 502, wrapped in a false claim, and on the ceremony path also given a D19 *network* cause |

The guard asserts the **whole enumeration** and the **routing**, not one sentence: the failure mode
is a class of refusals falling through, so a test naming one of them would go green while eight
others still landed in the 502. Its control keeps the predicate from becoming "everything is a
refusal" — a genuine dial failure still gets its connect sentence.

### And the probe that should have caught it could not

`pairrepro.sh -n 4` reported *"the refusal arrived FLATTENED to EOF"* about a refusal that had
arrived perfectly well by name. Two independent defects in the probe, either sufficient: its
by-name branch grepped a message P07.S03a had renamed, and its fallback branch matched
`could not connect to peer` — the server's **generic wrapper**, present on the named refusal too.
So it could never have distinguished the two shapes and would have reported the old one forever.

**No row for that**, and the reason is the shape of it: the fix is a harness grep, and a red proof
replays a patch against the product. What guards it instead is that the wrapper it keyed on no
longer exists — the row above is what keeps it gone.

## P07.S04 — "one proceeding" stops meaning "the signers agree" (v1.117.169)

Five rows, all tier 1. **Two restore the state the product was in**, and one restores a defect a
mutation pass found that neither existing test could reach.

| the defect, restored | what goes red | the check |
|---|---|---|
| **one proceeding means the signers agree** *(replayable: `agreement-among-signers-is-a-proceeding`)* | `is reported as part of one proceeding` | `TestAgreementAmongSignersIsNotAProceeding`. Measured at the grill: two parties signing with the same arbitrary `abab…` value **they chose themselves**, on a document with **no ceremony record at all**, reported one proceeding on every signature — and the client renders *"✓ One proceeding — every signature on this document commits to the same ceremony."* The token is inside the signed `/Reason`, so it is a value the signer picks |
| **an unsigned record supplies a commitment** *(replayable: `unsigned-record-supplies-a-commitment`)* | `commits to a record NOBODY SIGNED` | `TestAnUnsignedRecordIsNotAProceeding`. **Found by mutation, not by review** — neither existing arm went red against it, because both compare against a *different* hash, so a commitment lifted from an unverified record still failed to match and the tests stayed green. The third arm is same roster, same id, record unsigned |
| **the token loses its format version** *(replayable: `roster-token-loses-its-version`)* | `does not carry the token in its documented shape` | `TestTheRosterTokenIsWellFormedWhereItIsActuallyBuilt`. `FormatVersion` is the first substantive axis of `rosterPreimage`, so two builds at different versions digest the identical roster to different hashes — and the client's honest reading was *"not produced by a single agreed proceeding"*, an accusation about people who agreed on everything, caused by one of them updating Nib |
| **a commitment is written without its version** *(replayable: `bare-commitment-written-without-its-version`)* | `was written into the signature` | `TestARosterHashWithoutAVersionCarriesNoToken`. **Both, or neither** — emitting nothing is the fail-closed direction, because a missing commitment disqualifies. The reader refuses version 0 for the same reason, so the pair cannot come through one door and not the other. Three fixtures failed loudly on this rule when it landed rather than silently carrying no commitment |
| **the attestations route re-verifies** *(replayable: `attestations-route-re-verifies`)* | `which verifies the whole` | `TestTheAttestationsRouteDoesNotReVerify`. Signature-count × document-**size** work on a request path with `document.sig` cached beside the bytes. The guard is structural **and says why**: measured, nine signatures on 31 KB is single-digit milliseconds, so the plan's 5.2 s needs ~95 MiB — a timing assertion on a small fixture measures noise, and a large fixture costs a minute on every `go test` |

### The UI branch has no row, and the reader scan is why it exists at all

`RosterVersion` is published, so `TestEveryPublishedObservableHasANamedReader` refused it until the
client had a branch that used it — which is how the "this is a version difference, not a
disagreement" sentence came to be written. That scan is a standing guard over every published
field, so a row restoring "the field is published and nobody is told" would duplicate a check that
already runs on every `go test`.

### And a third stale row, from the slice two before it

`mitm-reported-as-network-error` patches the block of lifted refusals in
`handleSessionInitiate`, and **P07.S03b inserted a new lift into that block** — the contribution
refusal, which had been falling through to `writeConnectDiagnosis` and coming out as a 502. The
row's trailing context stopped matching.

That is now three rows staled in two days by changes made two and three slices away from them, and
all three were found by `./build/redproof.sh --all` rather than by anything else. The pattern is
worth naming: **a red proof is coupled to the SHAPE of the code around its defect, not only to the
defect.** A row whose neighbourhood is being actively edited goes stale without anybody touching
the thing it proves — which is exactly why the sweep has to be a command rather than an intention.

## P07.S05 — the carry route (v1.117.172–.173)

Four rows for the half of the slice that landed, all tier 1. **One of them restores a direction the
plan's own task list had written the wrong way round.**

| the defect, restored | what goes red | the check |
|---|---|---|
| **a signature accepts its successor** *(replayable: `a-signature-accepts-its-successor`)* | `want A` | `TestASignatureAcceptsItsPREDECESSOR`. `crossBind` matches only a party who has **already** signed, so accepting forward leaves every signature unmatched until its successor lands and the last one unmatched forever. Measured when the task was implemented as written: three two-party ceremony tests failed with *"peer's signature does not accept you"* |
| **the receiver refuses a carrier because it did not sign** *(replayable: `carrier-refused-because-it-did-not-sign`)* | `the signer refused the carrier` | `TestAFourPartyCeremonyCompletesOverTheCarryRoute`, both transports. The state the product was in: the binding compared the last signer to the **wire peer**, so `coSignExchange` answered *"the document was not signed by the connected peer"* on a hop `AdmitContribution` had already admitted |
| **the cross-binding rule stops firing** *(replayable: `carry-relays-a-hostile-hop`)* | `prefix not cross-bound: admitted` | `TestTheGateRefusesEachThingByName`. **The exemption inverted at this slice and its fixture inverted with it** — "all but the LAST" was written while `AcceptedPeer` named the successor; it is "all but the FIRST" now, caught by a four-party carry ceremony failing at hop 2 |
| **the route always contributes** *(replayable: `the-route-always-contributes`)* | `the route can no longer both carry and contribute` | `TestWhetherYouSignIsReadOffTheRoster`. A `signs:false` convener would sign a ceremony they were convened not to sign, and a signature cannot be taken back off a document. The guard also asserts the **order**: the decision must come before `buildCoSigned` |

### Carry's two return checks have no row yet, and the reason is the fixture

`TestCarryRefusesAHostileHop` drives both — a reply that is not a prefix extension, and one that is
but was signed by the wrong party — through a helper rather than through the verb, because a
hostile hop needs a hostile PEER and that is a second process or a hand-rolled frame writer. A red
proof patches the product and reruns a check; here the check would still pass, because the helper
carries its own copy of the two tests. **Recorded as owed** rather than counted: it lands with the
rest of S05 when the route can be driven end to end.

### S05 staled four more rows, and two of them were disposed of rather than re-recorded

The pattern named two entries up held again, harder: the carry route edited the neighbourhood of
four rows at once. Two were straightforward re-records (`initiating-side-skips-the-l3-gate`, and
`l3-admits-a-substituted-proceeding` — whose *fixture* had also been left pointing forward when the
cross-binding direction inverted, so it failed on the wrong axis until it was fixed). The other two
were not:

- **`carry-relays-a-hostile-hop` was DELETED as a duplicate.** It was written this slice to restore
  the cross-binding check being switched off — which, once the exemption inverted from "all but the
  last" to "all but the first", is byte-for-byte the mutation `l3-admits-an-uncrossbound-prefix`
  already restores. Two rows for one mutation is coverage that reads as two and is one. Its
  inversion story moved into the surviving row's spec.
- **`channel-binding-reads-the-first-signer` was RETIRED, because its defect stopped having a
  consequence.** It restored `peer := ats[0]`, and it earned its place when that variable fed the
  two channel bindings. P07.S05 replaced both with L3 inside a ceremony, and outside one
  `len(ats) != 1` makes index 0 and index last the same attestation — so the patch now applies
  cleanly and **the check passes**. What `peer` still decides is which signature the consent card
  describes, which is a real property and a different claim; it is owed a guard of its own and is
  named in P07.S05a rather than left standing under a row that no longer proves it.

`recorded` 109 → 107, and a floor going **down** is worth saying out loud: it is what the ledger
looks like when a slice removes the reason a guard existed rather than when somebody deletes one.

## P07.S05 closed — the relay's document, and the proofs that stopped being owed (v1.117.176)

Five more rows, all tier 1. Two of them are the pair the previous entry recorded as **owed**, and
the reason they stopped being owed is worth more than the rows.

| the defect, restored | what goes red | the check |
|---|---|---|
| **the carrier relays a document it did not hand over** *(replayable: `carry-relays-what-it-was-not-handed`)* | `a different document` | `TestCarryRefusesAHostileHop`, through the **real verb** against a hostile receiver |
| **the carrier relays a contribution out of order** *(replayable: `carry-relays-a-contribution-out-of-order`)* | `extended_by_the_wrong_party` | same test, and it is a separate row because **the prefix says the bytes grew from mine and nothing about who signed the part that grew** — measured: with the prefix alone, a reply extended by the wrong party is accepted |
| **a relay accumulates a document per hop** *(replayable: `a-relay-accumulates-a-document-per-hop`)* | `the registry holds` | `TestARelayReplacesTheBatonRatherThanAccumulating`, driven at **nine** hops — two is also what a door that replaces "the active document" looks like, and eight is where the count cap is |
| **the relay door skips the byte cap** *(replayable: `relay-door-skips-the-byte-cap`)* | `want ErrTooManyBytes` | `TestTheRelayDoorHonoursTheByteCap`. A tightening rather than a preserved property: the door these bytes used to take applies no cap at all |
| **the initiate route bypasses the relay door** *(replayable: `initiate-route-bypasses-the-relay-door`)* | `does not install through the relay door` | `TestTheInitiateRouteInstallsThroughTheRelayDoor`. **Found by mutation** — swapping the call back left every behavioural test green, because they drive the door directly and nothing drove the route |

### Why the first two were owed, and what closing them cost

They were recorded as owed because their fixture ran `Carry`'s two return checks **in a helper
beside the test** rather than through the verb. That is a fixture asserting itself: the mutation
that matters is deleting a check *from `Carry`*, and a helper carrying its own copy of the check
stays green against exactly that. A red proof would have replayed green and the ledger would have
claimed coverage it did not have — the second failure mode, arriving through the test rather than
through the code.

What it cost to close was a **hostile receiver**: accept one connection, run the spoken check, read
the frame, reply with anything. Twenty lines. The shortcut was taken because a hostile peer *sounded*
like a second process, and it is not.

`recorded` 107 → 112.

---

## P07.S05a — the count was right and no user could open it (v1.117.178–.179)

Five rows. **Four of the five are about a surface rather than a computation**, and that is the
slice: C18's completeness sentence was computed correctly by code that already existed, and the
question every one of these rows asks is whether anybody can *reach* it.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `completeness-gated-on-a-signature` — the attestations route resolves the proceeding only for a document that already carries a signature | `TestAConvenedDocumentReportsItsObligedSignersBeforeAnyoneHasSigned` | "obliged = 0, want 2 — the route reports no roster for a convened document, so C18 cannot say that nobody has signed yet" |
| `ceremony-panel-unreachable-unsigned` — `updateBadge` hides the details button on any document with no signatures | `ceremonycomplete.test.mjs`, tier 2 | "the details button is hidden on a ceremony document, so C18 has no surface at all" |
| `ceremony-panel-returns-early-unsigned` — `openSigDetails` returns early on the same condition | `ceremonycomplete.test.mjs`, tier 2 | "the panel did not report the ceremony's completeness" |
| `consent-gate-reads-the-first-signer` — `coSignExchange` hands the Confirmer `ats[0]` rather than the last attestation | `TestTheConsentGateIsGivenTheRightSignature` | "the consent gate was shown …, want the LAST signer B — the card names the party whose contribution the user is being asked to build on" |
| `hop-mirrored-after-the-response` — `handleSessionInitiate` mirrors after `writeJSON` rather than before | `TestBothSidesOfAHopMirrorIt` | "the hop is mirrored AFTER the response returns, so a crash in between leaves a user who was told their signature is safe and a machine with no copy of it" |

**Two rows for one sentence, deliberately.** The panel has two doors and each closes the surface
alone: restore the button gate and the control disappears; restore the early return and the control
is offered and does nothing. A single row would let the other regress in silence — the ADR-009
shape, arriving through the *proofs* rather than through the code.

**The patch restates a defect the fix DELETED, and says so.** The shipped gate was
`p2p.ClaimsAProceeding(doc.sig)`, which went with the fix, so a patch restoring it by name would
fail to **build** rather than fail its check — red for the wrong reason, the third failure mode.
`len(doc.sig.Signers) > 0` is the same gate in its consequence: it excludes exactly the unsigned
document, which is the whole defect.

**`attestations-route-re-verifies` was made STALE by this slice and re-recorded**, caught by
replaying it rather than by noticing — its patch context named the gate that no longer exists. Its
own comment now carries the correction, and the half of its claim that was wrong (the lookup being
conditional) points at `completeness-gated-on-a-signature` instead.

`recorded` 112 → 117.

---

## P07.S05b — a nine-party ceremony completes, and S04's writer was never there (v1.117.180–.181)

Four rows. **Three record a state the product had been shipping in for four slices**, which is the
slice's finding rather than its incidental output: the driver that completes a relay is what made
them visible, and none of them is about the relay.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `ceremony-signature-names-no-ceremony` — `StampCommitment` is a no-op, so no contribution carries `[NibRoster:…]` | `TestACeremonySignatureNamesItsCeremony`, tier 1 | "a signature that does not name its proceeding leaves OneProceeding false forever and L3's substituted-proceeding refusal with nothing to compare" |
| `one-contribution-door-skips-the-commitment` — the initiating door stops calling the one door | `TestEveryContributionEntryPointReachesTheGate`, tier 1 | "buildCoSigned adds a signature block without stamping the ceremony's commitment on it" |
| `ceremony-hop-forced-onto-quic` — the glare path is selected without consulting the transport | `TestACeremonyHopIsNotForcedOntoQUIC`, tier 1 | "so a TCP ceremony hop races an empty candidate set and spins until connectDeadline with the receiver armed and idle" |
| `relay-accumulates-instead-of-replacing` — `installCeremonyResult` adds instead of replacing | `./build/pairrepro.sh -n 4`, **tier 4** | "8 hops added 8 documents to the convener — the baton is accumulating instead of being replaced, and at N=9 ADR-005's cap of 8 refuses the ceremony partway through" |

**The first row is the one worth reading twice.** P07.S04's whole clause 2 was *"OneProceeding
means agreement WITH the document's record"*, and it shipped the token format, the reader, D32's
version-skew sentence and L3's proceeding check — **with no writer**. Every ceremony signature
carried no commitment, `OneProceeding` was false on every real document, and
`ErrProceedingMismatch` compared against a field that was always `""`.

**And the guard written to notice could not have.**
`TestTheCommitmentCheckIsLimitedUntilS04` asserted "no production attestation carries a RosterHash"
and had a `Skip` arm for the day one did — over a fixture it hand-signed with an explicit empty
commitment. It measured its own input, so the arm was unreachable whatever production did. That is
the difference between a boundary asserted and a boundary *described*, and it cost four slices.

**The fourth row is tier 4 and nothing cheaper can see it.** The failure needs a real relay with
enough hops to cross ADR-005's cap, and the property is a **delta** rather than a total — eight
hops must leave the same footprint as one. A unit test over `installCeremonyResult` asserts the
function replaces; this asserts a ceremony walked end to end through the real routes actually goes
through that door at every hop.

`recorded` 117 → 121.

---

## P07.S05c — the seeker announces, the sought listens (v1.117.182–.184)

Four rows. **Three of them cannot be reached by any run in the tree**, and that is the slice: the
mechanism exists for a peer arriving *after* the arm's five-minute announce window has expired, and
every hop of every run falls inside it. The policy was separated from its socket so a fake clock
could reach the state a real one needs five minutes to.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `arm-answers-any-announcer` — the L1 gate deleted, so an arm answers any sighting | `TestTheArmAnswersItsOwnPeerAndNobodyElse`, tier 1 | "answer 0 was for , want this arm's own peer … an arm that answers a name it does not hold is L1's whole prohibition, and it makes two armed parties answer each other forever" |
| `arm-answers-once-and-never-again` — the rate limit becomes permanent | same | "a first-only means a later hop of the same ceremony cannot find this party at all, which is the whole reason this mechanism exists" |
| `failed-answer-spends-the-window` — the clock is stamped even when nothing was announced | `TestAFailedAnswerDoesNotSpendTheWindow`, tier 1 | "a failed answer spent the rate-limit window, so a party that never actually announced was then silenced" |
| `lan-namespace-drops-n` — `FLAGS` loses `-n`, so `--lan -n 4` runs a two-party ceremony | `./build/pairrepro.sh --lan -n 4`, **tier 4 `--lan`** | the signature count: a two-party run produces 2 where a relay hop produces its hop number |

**The first row is the one to read twice, because the guard that catches it could not catch it
when it was written.** `answer` took no arguments, so the test counted answers without identifying
them — and a stranger's sighting followed by a later one produces the same **count** as the peer's
sighting followed by a later one. Deleting the gate left every assertion green. The seam now hands
the resolved candidate to the answer callback, which production ignores and the test asserts on.

**L1 is a property about WHICH peer, and a count cannot see it.** That is the same lesson P07.S05b
recorded one slice earlier from the other end of the codebase — *"`/ByteRange` counts blocks, so
one party signing eight times satisfies any count"* — and the distinct-signer set was the answer
there. Twice in two slices, on opposite sides of the tree: **when the property is identity, count
the identities.**

**The fourth row is the harness, and it is the third of three barriers** that stood between the LAN
clause and its only driver — the others being an explicit `--lan is N=2-only` refusal and the
`N != 2` block's `exit 0` three lines before the `LAN` block. Any one alone made `--lan -n 9`
impossible. With all three gone, the first measurement of a ceremony on a link found that a
ceremony carrying an invitation bootstraps the public DHT unconditionally, so P03's
no-outbound-traffic criterion is false for every ceremony P07 builds (`/pending 299`).

`recorded` 121 → 125.

---

## /pending 289 — re-delivery existed on one transport of two (v1.117.187)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `tcp-ceremony-cannot-redeliver` — `runSession` returns on `served`, so the TCP listener closes at the co-sign | `TestCeremonyReDeliversAfterReconnect/tcp`, tier 1 | `initiator: dial tcp 127.0.0.1:…: connect: connection refused` |
| `redelivery-window-rearms-per-reconnect` — `postSign` assigned again inside the loop | `TestTheArmWindowIsNotExtendedByConnectionsThatProduceNoSession`, tier 1 | "the re-delivery window must be fixed once when the hop signs, or each reconnect pushes it out" |

**The item said this needed tier 4, and its own twin refuted that.** The entry's reason for filing
rather than building was *"that is a tier-4 shape (`pairrepro.sh`), not a package test"* — while
`TestCeremonyReDeliversAfterReconnect`, the QUIC drive it cites as the reason the gap is invisible,
**is** a package test. The only transport-specific part was the handful of lines that dial. Made
table-driven, and the TCP subtest went red on its first run.

**What it found is larger than what was filed.** The entry described a *guard* that was structural.
The truth was that the *behaviour* was absent: P05.S10's criterion 15 is implemented in
`runCeremonyReceive` and was never implemented in `runSession`, so a TCP ceremony wrote a
re-delivery cache that nothing could reach. A structural guard asserting both call sites pass a
ceremony says nothing about what either does with it — which is the ADR-009 lesson read from the
other end: routing is necessary and not sufficient.

**And the fix tripped a guard, correctly.** There are two absolute deadlines now, so the arm-window
rule — every `timer.Reset` a remainder, never a fresh period — had to be stated for both, and it
gained a second arm: `postSign` assigned exactly once. Both arms mutation-tested; they fail
independently, which is why they are two rows.

`recorded` 125 → 127.

---

## /pending 284 — the blast radius was one shape (v1.117.189)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `embedded-shape-vanishes-from-the-scan` — `discoverObservables` drops any shape with an embedded field | `TestEveryPublishedObservableHasANamedReader`, tier 1 | "`published` names \"discovery.Seen\" and it was NOT discovered as a published observable … this scan has quietly stopped covering a shape it claims to cover" |

**The failure mode is the one this scan exists to prevent, turned on the scan itself.** A shape that
vanishes from a reader scan reads identically to a shape that publishes nothing: the count goes
down, every remaining entry passes, and nothing says a field went uncovered. It was caught only
because the `published` keys were later validated against the discovered set — the *discovery* half
had been unchecked, which is the same asymmetry `docs/red-proofs.md` records elsewhere as a check
that grades the response without asserting the stimulus.

**The item was filed as a Finding rather than Low Hanging Fruit because of a question nobody had
answered** — *"how many OTHER shapes in the ten scanned packages embed? Nobody has counted."*
Counted: **of 56 exported data shapes across all ten packages, exactly one embeds**, and the type it
embeds is itself discovered. The blast radius the fix had been waiting on was one shape and one
field.

**And the fix's second arm has no case in the tree, so it was probed rather than assumed.** An embed
whose type is *not* discovered is now reported by name instead of dropped — a state nothing in the
repo produces, so the probe made `Announcement` undiscoverable (one unexported field) and confirmed
the message names it. A guard for a state that cannot occur today is exactly where a vacuous green
hides.

`recorded` 127 → 128.

---

## /pending 285 — the identity race, and a guard that fired only sometimes (v1.117.190–.191)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `identity-minted-twice-under-race` — the if-absent check removed, so the identity store overwrites unconditionally | `TestConcurrentFirstCallersAllGetTheStoredIdentity`, tier 1 | "8 concurrent first callers minted 5 DISTINCT identities; every one of them believes it holds this machine's signing key, and all but one is wrong" |

**The row is here twice over: once for the defect, once for what recording it exposed.** The first
version of the guard reproduced 5 distinct identities on one run and **zero** on the next, and the
red proof came back *"the check still PASSED"* — the third failure mode, arriving through a guard
that was correct and merely probabilistic.

**A race guard that fires sometimes reads as a pass on the run where it mattered**, and nothing
distinguishes it from one that works. It now drives **40 fresh vaults** and fails on the first round
that diverges, naming the round; each round gets its own vault, because a second round against a
vault that already holds an identity takes the fast path and proves nothing. Confirmed reproducing
five runs out of five, and the row replayed three times.

**And the fix is a deletion, not an addition.** `SetIdentity` overwrote unconditionally and had
exactly one production caller. A checked setter *beside* it would have left the defect one call site
away, so the unconditional one is gone — the race is unrepresentable rather than fixed, which is the
difference between a bug that stays fixed and one that returns through a second door.

The check asserts two things and the second has the teeth: that every caller **agrees** is necessary
and not sufficient, because they could all agree on a key the vault does not hold — the same orphan
by another route. So it reads the vault back and requires the agreed identity to be the stored one.

`recorded` 128 → 129.

---

## /pending 287 — a ceiling on import, and the twin writer (v1.117.194)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `vault-import-accepts-a-future-format` — `Validate` keeps its floor and loses its ceiling | `TestValidateRefusesWhatCannotBeOpenedHere`, tier 1 | "a backup written by a NEWER Nib passed validation … the user loses the vault they had AND cannot open the one they imported until they update" |
| `server-hand-rolls-an-atomic-write` — a temp-file-plus-rename written inside `internal/server` | `TestEveryFileWriteGoesThroughTheAtomicDoor`, tier 1 | "export.go calls os.Rename directly … which is exactly what internal/vault's same-named twin was" |

**The first is ADR-009 read at its sharpest: the door existed and one caller did not use it.**
`checkEnvelopeVersion` had already been written, and its own history is recorded in `vault.go` —
this was the site the original fix did not reach. A floor with no ceiling let through exactly the
file `Open` would refuse, *after* the overwrite that destroyed the only other copy.

**The fixture bumps the version on a REAL, openable backup**, so the only thing wrong with the file
is the number. A hand-built envelope would be refused by the shape checks above it and pass the test
without the ceiling existing at all — the shape of vacuous green this ledger keeps recording.

**The second patch puts the hand-rolled write BESIDE a real door call, deliberately.** A guard that
only required `atomicfile.` to appear somewhere in the file would pass exactly that shape, and the
failure being reproduced *is* a second implementation nobody compares against the first. So the
guard bans `os.Rename` in the package rather than checking for a call to the door.

Structural, and durability is why: proving a write survived a crash needs a crash, and proving one
did not is proving a negative about the page cache. What is checkable — and what actually regressed
— is whether a caller reaches the door at all.

`recorded` 129 → 131.


---

## /pending 278 — two thirds already shipped, and the third is a guard the harness cannot be (v1.117.196)

**No new rows. This closes an item by measuring it, and two of its three halves were already done.**

The entry's headline — *"zero of the 65 rows drives an L1 or L2 guard"* — was true on 2026-08-23 and
is not now. `l1-wire-derived-pin` drives `TestNothingWireDerivedReachesAPin` and
`l2-exchange-reached-unconfirmed` drives `TestL2NoDocumentBytesCrossBeforeBothConfirmations`; both
replay red, both patch exactly one file. The phantom citation it named — a row quoting
`zz_l1fixture.go: redProofWireDerivedPin`, a file that was never in the tree — is annotated at both
of its sites and points at the real row.

**What was left is the half the harness structurally cannot check itself.** A red proof asserts that
a defect makes a check fail; it never asserts that the patch contains *only* that defect. Four rows
were once generated with a bare `git diff` while `test/redproofs/*.patch` are themselves tracked, so
each regeneration swept the previous ones in — one came out at 214 lines and six hunks for a
one-comment mutation, and **all four still replayed green**. Every check passed and every row was
wrong about what it recorded.

`verify_test.go` now requires each patch to touch exactly one file, and separately refuses any patch
that modifies `test/redproofs/` — the specific shape, which stays detectable even if a legitimate
multi-file mutation is ever needed. Measured across all 131 rows: **zero violations**, so the guard
is a tripwire rather than a repair.

**And writing it found a smaller thing.** Counting `diff --git` headers reported **four rows as
touching zero files** — they are hand-written unified diffs with no git header, they apply, and they
replay. A guard that fires on the wrong thing while missing what it was written for is the failure
this ledger keeps recording, so the count is on `+++` lines, which both formats share.

---

## /pending 300 — the stale announcement, found with the instrument built for it (v1.117.199–.201)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `signed-arm-keeps-advertising` — the per-iteration `wanted`/`stop` check removed | `TestASignedArmStopsAnnouncingAndStopsAnswering`, tier 1 | "the arm never released its announcer after signing … a release that waited for a sighting would wait forever" |

**This is the sweep's one item that went from "cause NOT established" to a measured mechanism**, and
what changed was building the instrument the item itself named as its blocker: *"nothing in the tree
can show what a machine hears on the link."* `GET /api/lan/heard` answered it in one run — after a
four-party QUIC relay completed, the convener still heard **all three parties announcing QUIC
endpoints**, six candidates, on both probes four seconds apart.

**The chain, each link measured rather than argued.** An arm keeps its announcer for the whole
post-signing re-delivery window (five minutes) → a later ceremony browses a link full of stale
announcements → if its own fresh announcement is missed inside the two-second browse the set is
entirely stale → all-QUIC, so the glare path is taken → the dial goes to endpoints that will not
serve this ceremony → *"Couldn't reach the rendezvous network"*, a verdict about the DHT for a peer
on the link and announcing.

**Two sites, and the second is why the first was not enough.** Closing the arm announcer at signing
took six stale candidates to **two** — the pair belonging to the party whose hop had just finished,
still present four seconds later. Those came from `answerHopSeekers`, whose gate ran only when a
sighting resolved; once a hop has signed nothing is announcing to it, **so the gate never ran at
all**. Per-iteration now, with a stop callback that releases an answer already in flight. Measured
after: two in-flight datagrams in the first probe, **nothing** in the second.

**And the check acts AFTER the read.** A `continue` at the top of the loop would skip its only
blocking call and spin a long-lived goroutine at full CPU — the read's one-second deadline is what
paces it. The comment says so at the line, because the obvious edit is the wrong one.

**The instrument shipped broken and using it is what found that too.** `link_report`'s f-string used
backslash-escaped quotes inside the expression — a `SyntaxError` before Python 3.12 — so it would
have printed nothing on the failure it exists for. One commit old, and caught on first use.

`recorded` 131 → 132.

## P08.S01 — a ceremony survives a restart on every machine *(v1.117.240)*

Three rows, tier 1. **One of them proves a defect that was live in shipped code**, and the other two
prove the slice's own new refusals.

**`invites-omit-the-recital`.** `handleCeremonyInvites` rebuilt each party's invitation from the
mirror's record plus the vault's stored secret, field by field, and omitted `Intent`. The recital is
compared by `MatchesRecord` and required by `Contribute`, so **every re-issued invitation parsed,
armed, and was then refused at the recipient's arrival gate** — after the convener had been told the
re-issue worked. It survived because the route has exactly one reference in the whole tree, its own
registration: no test, no harness clause, no caller in the web client. It is nonetheless the only
production reader of `ReadMirror` and the convener's only disk-based recovery path (D21, gap #24).

The guard runs `MatchesRecord` itself rather than diffing fields. A field-by-field comparison is the
same shape that produced the defect — a constructor that forgets one field, checked by a test that
forgets the same one — and running the production comparison means a future field added to the
commitment fails this row without anyone remembering to extend it.

**`accept-stores-no-invitation`.** The slice's own subject: an invitee that pins the convener and
keeps nothing has a pin, an identity, and no way to rejoin after a restart. Written as *arm by
ceremony id succeeds* rather than as "a row appeared in the vault", for `accept-pins-nobody`'s
reason — a row that does not satisfy the door it was created for satisfies nothing. Its stimulus is
an arm naming a ceremony this machine never accepted, which must be refused, so the pass cannot come
from a build that ignores the field.

**`arm-picks-a-source-silently`.** Both a stored ceremony id and a literal invitation are individually
valid, so an arm given both succeeds either way and the caller cannot learn which was used. Two
sources for one value with the loser silent is ADR-009's shape; `checkTransport` already records the
answer for its own case — refuse, never downgrade.

**Nothing staled.** All 23 existing rows whose patches target the files this slice touched were
replayed and each still goes red against its own defect and prints its `EXPECT`.

`recorded` 178 → 181.

## P08.S03 — the ceremonies on this machine *(v1.117.243)*

Three rows, tier 1.

**`skew-reported-as-a-forgery`.** Drop the `ErrVersion` branch and a record written by a *newer* Nib
falls through to `LoadUnverifiable` — the user is told their intact ceremony "does not verify".
`Record.Verify` checks the version first, so every skewed record also fails the checks below it;
`FormatVersion` has moved three times already and Nib self-updates. Without the branch, updating Nib
mid-ceremony reports every live ceremony as unverifiable *and* leaves them unprunable, because the
prune must first establish that a ceremony ended. The guard asserts the class **and** the sentence,
since the class alone passes with a message that still accuses somebody.

**`an-unloadable-ceremony-vanishes`.** Keep only the entries that loaded and a damaged one
disappears from the listing rather than appearing as a degraded row — the user's folder then holds a
ceremony their Nib will not admit exists. The guard is written on the **count** as well as the
state, because a test checking only the surviving entry passes against a listing that silently
dropped the other.

**`listing-opens-the-document`**, and its first attempt is worth recording. The mutation called
`ReadMirror` and **discarded** the result; the document was opened, the outcome was unchanged, and
`redproof.sh` reported *"the check still PASSED"* — the outcome it exists to distinguish from a real
red. The test asserts the state, so a call that touches the document and ignores it is invisible to
it. Re-cut as the realistic regression — `ReadStored` actually *using* `ReadMirror` — which a planted
non-PDF then makes fail. The lesson is the general one: a stimulus that changes nothing observable is
not a stimulus, and the harness caught it rather than the reviewer.
*Re-recorded at PLAN-returned-document P03.S03 (v1.181.0):* the patch had drifted 360 lines from `ReadStored` and
was applying **by fuzz 2 into `ReadMirror`'s body** — the wrong function — so the staleness scan counted it as applying
while it planted the defect somewhere the row does not name. Splitting `ReadMirror` into `readMirrorAt` broke the fuzzy
match, which is how it surfaced. Re-cut in `ReadStored` at its id check; applies with no fuzz and `redproof.sh` re-proves it.

`recorded` 181 → 184.

## P08.S07 — two refusals that were already there *(v1.117.246)*

Two rows, tier 1, and both prove something about a check rather than about new behaviour.

**`already-convened-is-not-a-conflict`.** Stop mapping `ErrAlreadyConvened` to 409 and a second
convene answers 400 — "everything the convener can fix" — for the one refusal that is not about a
field they can correct. The refusal has existed since P07.S02a and was driven only at the *package*;
this row is the route, which C13's word "server-side" asks for and which nothing had ever asserted.

**`reissue-regenerates-the-secret`, and it exists because the test it proves is otherwise true by
construction.** `handleCeremonyInvites` reads each party's secret back from the vault, so "every
other party's state is untouched" passes against any behaviour at all. The patch mints fresh secrets
instead, which makes every re-issued invitation differ from the one convene handed out — silently
invalidating the copies every party still holds. Without it the assertion restates "nothing changed"
in a function that changes nothing.

**Its first cut went red for the wrong reason and the harness said so:** removing the only use of
`v` left `declared and not used`, so the check failed to *compile* — which `redproof.sh` reports
distinctly, because a non-zero exit is also what a deleted check produces. Same shape P07.S09a hit
with two of its first three mutations. Re-cut to keep the call and discard its result.

`recorded` 184 → 186.

## /pending 315 — the refusal enumeration, derived *(v1.117.257)*

Three rows, tier 1, all against one new guard — and the guard was written to close a *tidiness*
finding, then found a live defect on HEAD before it had a red proof of its own.

**`refusal-sentinel-reaches-the-initiator-as-eof`.** The one that reintroduces what was actually
wrong. `ErrNoSignaturePages` loses its wire code, so `refusalAck` returns `(nil, false)`, `Receive`
writes no frame, and the initiator's `readFrame` gets EOF — surfaced as *"502 co-signing did not
complete: receive co-signed document: EOF"*, a network fault inviting the retry a refusal must not
invite. That is P07.S03a's defect. It had survived in **three** sentinels (`ErrNoSignaturePages`,
`ErrBlockOffThePage`, `ErrNoCeremonyIntent`), all raised inside `coSignExchange`, because both
"every code" tests were hand-written literal slices and a slice that lists what it checks cannot
report what is missing from it. Three assertions fire, which is the sentinel-coverage arm working:
the code becomes un-emittable, the live round trip stops closing, and the sentinel is named as
carrying neither a code nor a `// No wire code:` line.

**`refusal-code-renumbered`.** `refusePrefixMismatch` moves 3 → 30. **No other test in the tree can
see this**, and that is the row's whole justification: a renumber keeps both switches symmetric,
keeps both literal slices valid, and leaves the package green, while a peer on the shipped build
reads 3 as this refusal and 30 as something it has no sentinel for. It is caught by the one part of
the guard that is deliberately **not** derived — a hand-written frozen table, honest precisely
because these are wire values: a number a future build may change was never a wire value, so the
table is a record and adding a line to it is the act of freezing.

**`refusal-decode-defines-an-unknown-code`.** A `case 42:` in `errorForCode` with no matching
constant — a decode-only code, reserved against a meaning no build can produce.

### The guard's own two defects, both found by these rows

Written up because the pattern is the one this ledger keeps recording, and this time it was the new
guard rather than the code under it.

- **`refusal-decode-defines-an-unknown-code` passed GREEN on its first run.** `caseSubject` returned
  `""` for anything that was not an identifier, so a bare literal case was invisible to the very
  check written to catch one. The `*ast.BasicLit` arm exists because of this row.
- **`refusal-sentinel-reaches-the-initiator-as-eof` went red with the wrong message.** A `len(enc) <
  12` setup floor fired on the single-case deletion the guard exists to catch and reported *"the
  switch walker has gone blind"*, masking the three assertions that name the sentinel. A floor that
  fires on the condition the guard is for is a dead conjunct in front of the real check; it is now a
  blindness floor (`== 0`) and the per-code assertions carry the diagnosis.

`recorded` 186 → 189.

## /pending 311 — the two arm doors *(v1.117.259)*

One row, tier 1, and it fires **two** checks that are different halves of the same rule.

**`arm-doors-disagree`.** `arm()` reverts to asking `se.ln != nil`. A connect-based ceremony arm
sets `se.cer` and leaves `se.ln` nil, so a following manual/TCP arm sees no listener and succeeds,
overwriting `se.cer` with no `close()` on what it displaced — orphaning that ceremony's rendezvous
server, shared UDP socket, router port-mapping lease (whose refresh goroutine only `close()` stops),
in-memory document and invitation secret.

The **behavioural** check catches the orphaning. The **structural** one catches it as ADR-009 —
`arm` deciding armedness without routing through `armedLocked()` — and it is the half that would
catch a *fourth* site added later, which comparing three copies for agreement cannot do.

**The predicate-COUNT assertion stays green under this patch, deliberately.** The reverted door
writes `se.ln != nil`, not the full predicate, so counting copies never sees it. That is precisely
why the guard asserts routing as well as counting, and it is worth recording: a guard written only
as "this expression appears once" would have replayed green against the defect it was written for.

`recorded` 189 → 190.

## /pending 316 — the two second atomic-write implementations *(v1.117.261)*

Two rows, tier 1. The guard promotion at v1.117.251 could not produce either of them, and warning 4
of P08's external plan-review says why: `atomicdoor_test.go`'s only error condition is
`os.Rename` reached from outside the door, so a write that simply becomes non-atomic introduces no
rename to find and leaves it green. Deleting the two exemptions proves nothing on its own.

**`node-cache-shares-one-temp-name`, and it is a measured corruption channel rather than a style
deviation.** `writeNodes` goes back to `os.WriteFile` into a fixed `dht-nodes.tmp` plus
`os.Rename`. Writer B opens the fixed name before A renames it, so both hold a descriptor on the
same inode; after A's rename that inode IS the published cache and B's truncate-and-write lands on
the live file — defeating the rename's atomicity and `writeNodes`' own *"do NOT truncate a good
cache"* rule twenty lines above. Reachable because `nodeCacheDir` is one path per config dir and
three sites open a `rendezvous.Server` against it, one per ceremony, each saving on `Close()`, plus
the second Nib this repo deliberately permits. **Measured with the defect applied: 211 of 600 writes
failed and 22 of 20001 reads saw a cache that was neither writer's file.** The check asserts the
CACHE rather than the error, because a failed write costs one cold start and a torn cache is silent
— and at an unlucky length parses into node addresses assembled from the wrong offsets, which
`cacheMagic`'s own doc works out.

*Its patch also drops the `atomicfile` import.* Without that the package fails to COMPILE, which is
red for the wrong reason — the shape P07.S09a hit twice and P08.S07 hit again.

**`in-place-rewrite-is-not-durable`.** `writeAtomic` reaches for `atomicfile.Write` instead of
`WriteDurable` — the weaker of two same-shaped functions one letter apart, which is verbatim the
mistake `internal/atomicfile`'s package doc records paying for once already when `handleVaultImport`
called the rename-only twin to replace `vault.nib`. `-w` renames over the user's only copy, so a
crash in the writeback window leaves a truncated PDF where the original was, after `nib: rewritten`
has printed. Asserted structurally, and the guard states its own ceiling: fsync is not observable
from inside the process, so what is checkable is which door the package reaches for — which is the
thing that regressed. It cannot see a `Sync()` deleted inside `atomicfile`; that is the door's own
contract.

`recorded` 190 → 192.

## Tier 2's own row — /pending 315's sweep found the suite red *(v1.117.262)*

No patch, and the reason is the strongest form a red proof takes: **`published.test.mjs` was red
against HEAD**, and had been since v1.117.243. `sessionStatus.until` and `noticeView.{what,summary,
at}` were published with no declared reader, which for a status field means the user is never told —
the whole of what C03 exists for. Five commits landed on the red suite, four of them this sweep's,
because the sweep took tiers 0 and 1 for a baseline and not tier 2.

Recorded here rather than as a replayable row because reintroducing it is a one-line deletion from
the reader, and the ledger's value in this case is the *process* finding: the guard was not stale,
it was correct and unread, and the totals line is what hides that.

**And tier 2 then went red on the fix**, which is the part worth keeping: the rescue action called
`exportBase()` after an await, so it would have named the saved file for whatever document was
current when the fetch resolved — in precisely the case where the user has two documents open and
is about to lose one. `pinning.test.mjs` requires the literal `const exportName = exportBase();`
capture idiom, not merely an early evaluation, and it was right to.

## /pending 308 — the record's id and text, judged before consent *(v1.117.264)*

Two rows, tier 1, and the first is filed against a reason the item did not give.

**`record-verify-ignores-the-id-shape`.** The item said "path traversal behind a pinned but hostile
convener". The grill refuted that: `MirrorDir` refuses a bad id before `filepath.Join` is reached,
at all five path sites, and `TestTheMirrorRefusesAnUnsafeID` has driven it since P07. What the
patch actually reintroduces is an ORDERING defect — the record passes `Verify`, passes
`MatchesRecord` (a hostile id equals itself), reaches the user's consent, is **signed**, and is
refused only at `WriteMirror`. The convener then holds a real signature and the signer is shown
*"Signed, but not saved — do not close Nib."* for a ceremony that was never storable. Worth writing
down: the exposure was closed and the item was still real, for a different reason than it claimed.

**`record-verify-bounds-only-the-convener`, which the item did not contain at all and is the larger
half.** `checkIntent` and `checkRosterText` had exactly two callers, both inside `Convene` — the
convener's own door. So the caps bound the party who TYPES the recital, the labels and the
capacities, and left every recipient unbounded. That is the exact mirror of the asymmetry
`Verify`'s own roster-bound comment describes one block above, running the other way, and it went
unnoticed because the emitter is the only party any test had played. Measured with the defect
applied: a 5000-rune intent, label and capacity all verify.

`recorded` 192 → 194.

## /pending 305 — a block on a page that is not the last *(v1.117.267)*

One row, tier 1, and it is here for what it discriminates rather than for what it catches.

**`block-drawn-on-the-last-page-not-the-placed-one`.** `SignApproval` resolves the appearance to the
document's LAST page instead of the one the placement named. It **passes at n=4** — where the single
allocated signature page IS the last page, so the two answers coincide — and **fails only at n=9**,
where two signature pages exist and the first block belongs on a page that is not the last.

That asymmetry is the whole value. `TestABlockIsActuallyDRAWNWhereItWasPlaced` had `const n = 4` for
its whole life, so `Appearance{Page}` was exercised at exactly one value, and `blockink`'s own head
argues a roster *"changes only the VALUES of Page and Rect"* — true, and never checked at any value
but the last. A mutation reddening both rows would only prove the test runs; this one proves the new
row catches something the old could not.

**Two earlier mutations were tried and rejected**, and they are worth recording because "it went
red" is not the standard: forcing page 1 fails both rows, and a byte-counting page estimate was
simply wrong about how many pages there were. The proof has to go red *in the case being added*.

The measurement behind the row: placed == drawn at both counts, every widget carrying `/AP`, and the
middle signature page surviving six incremental rewrites with its `/Resources` and `/Contents`
intact. The vendored writer is correct — this is the regression guard that was missing, not a bug
report.

`recorded` 194 → 195.

## Four stale rows, found by the first `--all` replay since the sweep began *(v1.117.270)*

`./build/redproof.sh --all` reported **190 of 195 re-proved**. Four were stale and one was
pollution; all four are repaired here, and each staled for a different reason worth separating.

- **`afterfunc-callback-unrecovered` — stale BEFORE this sweep.** Its mutation site moved at
  v1.117.245 when C05 replaced `sessionAcceptTimeout` with `armWindow` in `runSession`'s arm timer.
  Nothing noticed because `--all` had not been run since. A row can rot from a change that never
  touched it.
- **`durable-write-writes-through` — staled by /pending 316**, which moved `atomicfile`'s temp
  pattern from `.tmp-*` to `.nib-*.tmp`; the patch quoted the old literal.
- **`mirror-record-written-first` — staled by P08.S02's third mirror file.** The patch swapped two
  adjacent writes and `document.sha256` now sits between them. Re-recorded as a positional move
  rather than a text swap.
- **`block-line-bound-skips-the-roster` — staled SEMANTICALLY by /pending 308, and this is the one
  that matters.** The patch removed `checkRosterText`'s call from `Convene`. Once `Record.Verify`
  gained the same check, that stopped reintroducing the defect — because `Convene` calls
  `rec.Verify` (`internal/ceremony/convene.go:255`), so **the rule survived its own call site being
  deleted and the row replayed green against a tree that still enforced it.**

  That is ADR-009 working, visible from outside: one predicate reached from two call sites means
  deleting one site does not delete the rule. It also relocates the honest mutation — **to the
  PREDICATE, not to a caller.** A two-file patch removing both callers is what
  `TestEveryRedProofPatchTouchesOneFile` forbids, for reasons it argues at length, and trying it is
  how this was worked out.

**The fifth was not stale — it was polluted.** `relay-accumulates-instead-of-replacing` is tier 4
and the run reported `ports already held: 18542(tcp)`, from a `uirepro.sh --keep` server left
running by a concurrent browser walk. Re-proved in isolation afterwards. This repo has recorded
"replayed green while polluted" before; this is the same hazard in the other direction, and the
harness naming the port is what made it legible.

`recorded` stays 195 — four repairs, no new rows.

## The sweep of /pending 320–324 *(v1.117.271–.279)*

Six rows across four items, and three of them exist because a mutation first replayed **green**.

**`stale-sidecar-bricks-the-mirror`** (/pending 321). The sidecar is no longer unlinked before the
document, so a torn rewrite at hop ≥ 2 leaves a valid document beside the previous hop's checksum
and `ReadMirror` reports `ErrMirrorDamaged` forever — against the user's own disk, with no repair
path, on the file that for a non-convener is the sole durable copy of their signature. The torn
state needs a crash, which this repo refuses to fake in the product, so the probe asks the *other*
side of the same ordering: make the DOCUMENT write fail while a good sidecar exists and see what the
sidecar is afterwards. That **discriminates** the two orderings; a mutation reddening both would
prove only that the test runs.

**`unreadable-record-reads-as-never-signed`** (/pending 320). `persistedFor` collapses every
`ReadMirror` error to nil again, so "I could not find out whether I signed" becomes "I did not" and
a second differently-timestamped signature is minted from one identity. Three arms are driven
separately — absent is a MISS, stored is a HIT, unreadable is UNKNOWN — because the danger of the
fix is the opposite error: an over-broad "unknown" refuses every FIRST hop, since a machine that has
never signed has no mirror at all. **That is not hypothetical: it is what the first cut did**, on the
reasoning that a missing document returns `(record, 0 bytes, nil)` — true of `document.pdf`, false
of `record.json`. Two ceremony tests caught it. The absent arm is that regression pinned.

**`a-second-proceeding-overwrites-a-stored-ceremony`** (/pending 318). The guard discriminates on the
id instead of the roster commitment — and since the attack IS a colliding id, it walks through.
Recorded beside it, without its own row because it is a placement rather than a predicate anyone
would edit: moving the guard below the writes fires **only** the byte-identity assertion, which is
what proves the refusal and the surviving bytes are independent facts. The check also carries a
setup assertion that the legitimate per-hop rewrite still succeeds — every hop rewrites the mirror,
so a guard refusing that would break the product while passing everything else.

**`an-off-roster-signature-passes-as-complete`**, **`a-version-skew-is-accused-of-disagreeing`** and
**`disagreement-never-reaches-the-exit-code`** (/pending 324). The middle one is an **anti-proof**:
it guards against the FIX, not the defect. The naive form of defect 2 — a bare `!oneProc` in the
exit condition — was measured exiting 2 on a document whose counterparty had merely updated Nib,
because the CLI never had the web's two D32 discriminators. That would break the README's own
`nib verify x.pdf && echo intact` over something no party did wrong.

**And the third of those first replayed GREEN**, which is the most useful thing in this batch. Its
fixture used an off-roster stranger as the second signer, so `refuses()` still fired through
`hasUnrostered()` and dropping `disagrees()` from the door was invisible. **An arm that two
predicates can satisfy cannot say which one is missing.** Both signers are now on the roster, the
check asserts it, and only `disagrees()` can carry the arm.

`recorded` 198 → 201. (Six rows were written across this sweep; three of the earlier ones landed with their own commits, so the count moves by three here.)

## P08.S04a — the signing party's own clock *(v1.117.282–.283)*

Two rows, tier 1, and the second is the one the slice is really about.

**`expired-ceremony-signed-at-the-arrival-gate`.** The signer's deadline check is removed. Nothing
else on that path compares `Expires` to `now` — `Record.Verify`'s only clock is a *future* ceiling,
and the one refusal that exists has a single production caller on the **convener's** side. So the
signer is collected into a proceeding D28 declares over, and the party who convened holds the only
clock that could have said so.

**`arrival-gate-reserves-a-whole-hop` — the discriminating one, and the reason the check has three
arms rather than two.** The gate stays present and still refuses expired ceremonies; only its budget
moves, 0 → `ceremonyHopBudget()`. The "expired is refused" arm therefore stays **green**, and only
the honest-worst-case arm goes red. **Nothing else in the tree can tell "budget too large" from
"feature absent."**

It is not a hypothetical defect: it is the deepdive's own recommendation, made falsifiable. The
convener admits a hop when `Expires > t0 + 29m20s`; the signer's gate runs at worst `t0 + 22m20s`.
So a legitimately admitted hop arrives with as little as **7m00s** left, and any reservation at that
end refuses it with neither party at fault. **The margin IS the clock-skew tolerance between two
machines with no time sync** — spending it costs the whole thing, and at the proposed 8 minutes the
tolerance is minus one.

**The arithmetic behind both was wrong twice before it was re-derived at the line** — once counting
one of `Receive`'s two pre-gate `exchangeDeadline` arms and dropping the spoken-check gate entirely,
once restoring the gate and miscounting the arms as three. `Receive` arms **four** deadlines, two
before the gate. Neither error was visible to any test because the number lived in prose; two guards
now hold it, and they are deliberately in different packages — the arm-population scan where
`Receive` lives, the nesting inequality where the hop budget does.

`recorded` 201 → 203.

## P08.S04b — the termination object *(v1.117.285–.287)*

Two rows, tier 1, and the second is the more instructive by some distance.

**`a-termination-state-is-not-signed`.** `state` leaves the preimage. Every other axis stays valid —
version, convener, roster commitment, signature — so a `completed` object flips to `declined` and
verifies perfectly. Which of two things happened is the entire content of the artifact.

**`a-termination-binds-no-proceeding`, and it first replayed GREEN.** The `RosterHash` comparison is
disabled; that one field is the whole binding, committing to the id, DocHash, intent, deadline and
every roster entry. Removing it should let one convener's decline end any ceremony they are party
to — and the check did not notice, because **both of its refusal arms used a DIFFERENT convener**,
so `Verify`'s convener-fingerprint test caught them and the binding was never reached.

**An arm two predicates can satisfy cannot say which one is missing.** That is the second time this
exact hole was found in one day — the first was /pending 324's exit door, where `refuses()` fired
through `hasUnrostered()` and hid a missing `disagrees()`. Different file, different author's
reasoning, same shape. Worth naming as a class: when a guard has several independent reasons to
refuse, every red proof must be aimed at a case only ONE of them covers.

The arm that fixes it is one convener running two proceedings — which is also the real attack, and
`invitation_test.go` had already named it: *"Alice carried a lease, Bob carried a deed of sale at a
different price."* It carries two setup assertions — the conveners match, the commitments differ —
so it cannot silently decay back into the arms it was added to complement.

`recorded` 203 → 205.

## /pending 333 — the file changed on disk (v1.117.289)

Four rows for one defect, because it has four independent ways to be wrong and three of them
stay green while the other is broken.

`disk-change-goes-unreported` is the defect **as shipped**: a `document` recorded `path` and
`data` and nothing describing the file — no size, no mtime, no hash — so the bytes read at open
were served forever and a browser reload re-fetched the same copy. Measured on the reporter's
machine before the fix: `nib` opened the file at 11:03:17, the file was rewritten at 11:04:03,
and the stale copy was still being served twenty hours later.

`stale-save-overwrites-changed-file` is the one that matters, and it is a **placement** row
rather than a detection row. Its patch does not break the detector; it moves the refusal to
after the write (`atomicfile.WriteDurable` then; `ReplaceDurable` since /pending 499, which
re-recorded the patch). The route still answers 412 and the banner still appears, and
the user's file is already gone. **A status-only assertion cannot tell those two apart** — both
spellings return 412 — so the check reads the bytes on disk. This is the general shape worth
carrying: where a guard protects a destructive act, the assertion has to be on the thing being
protected, never on the guard's own report.

`save-never-rerecords-its-own-write` is the row nobody writes. `WriteDurable` renames into
place, so the inode and mtime both change on every save Nib performs; omit the re-stamp and the
document reports "changed on disk" against Nib's own write, forever, and every save after the
first is refused. **Every other row here stays green under that patch** — the feature would have
shipped permanently armed, which trains the user to ignore the banner and costs more than the
bug it warns about.

`mtime-touch-reported-as-a-change` guards the direction a detector is never tested in. Its
patch makes the detector (`diskChanged`, whose body is `diskCheck` since /pending 499) answer on
identity, size and mtime without comparing content, so a
bare `touch` or a byte-identical rewrite reports as changed. The failure is a **false
statement** — "This file has changed on disk" is untrue of identical bytes — and a detector
that answers too eagerly puts a banner over every document, which is the same outcome as no
banner at all.

**Two findings came from the mutation pass rather than from review**, and both are about the
probe rather than the code. A mutation labelled "the field is ignored" turned out to reach only
one of that line's **two** writers, and the survivor exposed a real hole: the background
re-check — the function that handles the reported scenario, a file rewritten while Nib is not
in front — had no coverage at all. And in tier 3 the harness's own dialog handler defaults to
**accept**, so a locally registered `page.once` lost the race: the test written to prove Save
declines an overwrite was quietly accepting it, and reported the file as overwritten.

`recorded` 205 → 209.

## P08.S05a — the receipt stops lying (v1.117.290)

Five rows: two on the wire, two on the ordering, one that crosses a process boundary. They split
that way because the ordering can be right while nobody believes it, and the wire can be right
while the write never happens.

`received-write-runs-after-the-ack` is the defect **as shipped**: `saveReceived` ran from
`serveOneSession`, *after* `ReceiveDocument` had already written `ackOK`, best-effort and
returning nothing. A party whose disk failed was recorded as delivered, never retried and never
told — and the function's own doc comment said the sender *"will not send it again"*. The row
asserts **routing** rather than comparing the text of each site (ADR-009), because the failure it
prevents is a *new* call site added without the ordering, and a test that checked the two known
sites for agreement would say nothing about a third.

`failed-write-is-acknowledged-as-ok` is the behavioural half, and it is a separate row because the
write can be in the right place and still not be believed: `Accept` swallows the error, `ackOK`
goes out anyway. Its fixture makes `~/nib` a **file** so `MkdirAll` refuses deterministically —
a chmod-based fixture is a no-op for root and on Windows, which is the shape `ocrfonts_test.go`
already pays for.

`not-stored-is-encoded-as-a-decline` guards the wire word. Without its own byte, a disk failure
reaches the sender either as nothing (an EOF read as a transport fault) or as `ackDeclined` —
a false statement about a person who said yes, which is exactly the collapse `ackTimedOut` was
added to undo one gate earlier.

`speaks-named-refusals-is-an-equality` is `/pending 338` and it is the only **latent** row of the
five: `SpeaksNamedRefusals` was `c.Proto == alpn2`, so a third ALPN would negotiate fine and then
be denied the capability it introduced. The reason it is worth a row rather than a comment is what
the existing guard would have done with it — `TestAnOlderPeerGetsTheBehaviourItExpects` enumerates
protocols that must **not** speak, and every one of them is older, so a newer version failing the
predicate reads to that test as correct. The ALPN *set* is pinned hard; the capability predicate
was pinned by nothing.

`transfer-lands-nothing-on-the-receiver` is tier 6, and it exists because **the transfer route had
no harness coverage above tier 1 at all**. `/api/session/send` and the armed `mode:"receive"` path
were driven only inside one process, sharing one vault and one identity, so *"the document reaches
the other machine and lands on its disk"* was asserted by nothing that crosses a process boundary.
With the receiver's write forced to fail, the sender learns it over both transports, through two
real binaries. **The first draft of this paragraph claimed the sentence quoted from the wire was
"the message the user actually sees", and it was not** — `ErrNotStored` fell through to a 502 that
the browser toasted as *"could not send: …"*, the same sentence a dead peer produces, which is the
mirror of the defect the byte was added to fix. The slice review caught it; `sendResult` now
carries `notStored` and the UI has its own sentence.

Two further rows came from the slice's own **review**, and both are the same lesson pointing in
opposite directions.

`named-refusals-granted-to-an-unknown-protocol` is the fail-OPEN the floor introduced. Turning the
equality into `rank >= protoRank(alpn2)` looks strictly safer and is not: the threshold is looked
up in the same list, so with `alpn2` absent it ranks 0 and admits **everyone**, sending two-byte
refusals to `nib/1` peers. Guarding only the *peer* was not enough either — the test that drove it
out removed `alpn2` and a peer negotiating `alpn` still passed, ranking 1 against a threshold of 0.

`not-stored-reported-as-could-not-send` is the mirror of the defect the byte was added to fix.
`ackNotStored` stops a disk failure being reported as a decline; without its own field at the HTTP
boundary it is reported as *"could not send"* instead — the sentence a dead peer produces. Same
collapse, other direction, one layer up. `sendResult`'s own comment said *"four outcomes, because
the server publishes three booleans and reading fewer than all of them reports one of the others"*,
and the slice made that five and four while leaving the comment at three.

`recorded` 209 → 216.

## P08.S05b — Convene reserves a delivery term (v1.117.292)

Four rows, and the slice needed every one of them because **nothing else in the tree can see this
change**. The nearest convene fixture sits twenty hours from the reservation boundary, and the only
`ErrDeadlineTooTight` case uses half a hop budget — refused with the delivery term and refused
without it. The whole slice could have been reverted with every pre-existing assertion still green.

`delivery-round-is-not-reserved` is the defect **as shipped**: `Convene` reserved `hops × HopBudget`
and nothing for the round that follows the last hop, so a ceremony could be admitted whose own
document could not be delivered inside the deadline the user set. The row's boundary is the arm that
carries the slice — enough for the hops and one second more must now be refused.

`delivery-budget-defaults-to-zero` exists because **a mutation found a hole the first cut shipped
with**. Deleting the zero-refusal guard for `DeliveryBudget` left the entire suite green: every
fixture supplies a budget, so nothing asked what happens when a caller does not. A two-arm rule
covered on one arm, and a duration whose zero means "everything fits" is the rule switched off.

`delivery-refusal-folds-both-terms-into-one` and `sitting-warning-folds-the-round-into-attention`
guard the two sentences a convener actually reads. Folding the delivery reservation into a single
"N hops need X" total makes both of them arithmetically false — X stops being hop time, and a reader
who multiplies the warning's own two figures no longer arrives at the total it prints.

**A note on how these rows were made honest**, because the first cut of two of them was not. Every
fixture in the tree sets `DeliveryBudget == HopBudget`, so a reservation reading the *wrong field*
passed all four rows — `hops × HopBudget` and `hops × DeliveryBudget` are the same number. The
slice's own review caught it. The three affected tests now set the delivery budget to **half** the
hop budget, which is also the direction P08.S05d moves in, and the wrong-field mutation kills two of
them. A red proof over fixtures that cannot distinguish the two values is a red proof of the wrong
thing.

`recorded` 216 → 220.

## /pending 343 — P08.S02's central property gets a runtime reader *(v1.117.300)*

Four rows, tier 1. The slice they belong to shipped without any: **`P08.S02` had zero red-proof
rows** (every `S02` row in this directory is *P07*.S02), and its property — the contribution reaches
disk before it reaches the wire — was held by one source scan.

**Three named searches established the gap rather than asserting it.** `grep -rn '\.Store('
--include=*_test.go internal/` returned a single hit and it was a `sync/atomic` in
`internal/rendezvous`; `grep -rn 'nib/ceremonies\|ceremonies/' build/*.sh` returned nothing, so no
harness on any machine inspects the mirror; and the existing failure test injects at a test double
(`mapReDeliverer.fail`), driving `coSignExchange`'s handling and never the production error path.

`store-never-reaches-disk`, `store-swallows-the-persist-failure` and
`failed-persist-drops-the-redelivery-cache` are the three arms of the new server-side test, and each
is red on its own — the third is the one that would have been easy to get wrong in the safe-looking
direction, since not caching what you could not store is a second signature from one identity.

**`contribution-stored-after-the-frame` is the row the source scan cannot be.** It restores the
pre-S02 ordering and leaves `Store` itself untouched, so `l3_test.go` still finds
`persistContribution(` in its body and still reports green. The document is identical, both
signatures verify, and the cache is populated. Only the ORDER moved — and an order is visible only
from the far side of the wire, which is why the reader is a real two-transport exchange with the
store held open while the initiator is asked whether it has anything yet.

`recorded` 220 → 224.

**A fifth arm was probed and is deliberately NOT a replayable row.** The tier-4 clause added in the
same change (`pairrepro.sh`: the receiving instance's `~/nib/ceremonies/<id>/document.pdf` is
byte-identical to the document that hop produced) was driven red three ways against a preserved work
dir — no mirror directory at all, a mirror holding no `document.pdf`, and a mirror holding *another
hop's* document — and green against the real one. It is not mechanised here because a tier-4 row
costs a full two-transport four-party run per replay, and `--all` is already a minutes-long job. The
probe is recorded rather than the row, which is what "not every row is mechanised" means in
`CONTRIBUTING.md`.

**That clause also found tier 4 red, at HEAD, for an unrelated reason.** `pairrepro.sh -n 4`
completed its QUIC relay and then failed with `instance 2 could not arm before hop 1 (HTTP 409): a
session is already armed` — deterministically, because a party that has signed holds a 300 s
re-delivery window (`connectDeadline`) and the harness never disarmed between transports. So the
**TCP arm of the N-party relay had not been running at all**, on a harness whose contract line says
"over BOTH transports" — the same shape as /pending 344 one level up, found the same day. Fixed by
disarming every party at the end of each transport's relay; both transports now run, and the new
mirror clause fires on all six hops.

## /pending 344 — a test named "OnBothTransports" that drove one twice *(v1.117.301)*

Two rows, tier 1, and the pair is deliberate: one catches the defect the item names, the other
catches what a behavioural assertion structurally cannot see.

`TestACeremonyArmWaitsForTheCeremonyOnBothTransports` sent `Transport: "tcp"` for **both** of its
arms. The QUIC door it is named for was never entered, and P08.S04's acceptance says the figure is
"asserted on BOTH transports" — so a criterion read as met on evidence covering one. They are
genuinely different doors: a TCP ceremony arm opens an accept listener and stamps `until` in
`session.arm`; a QUIC one hands the single handshaked listener to the racing coordinator and stamps
it in `session.armCeremony`.

**`quic-arm-window-is-the-manual-bound` is the defect made visible.** Only `armCeremony` stops
asking `armWindowFor`, so a party armed over TCP still waits for the ceremony and one armed over
QUIC is disarmed after five minutes. **Measured: with this patch applied, the version of that test
at v1.117.300 passes green.** That is the whole content of the item — not that the test was weak,
but that it was blind to one of the two things its name claims.

**`arm-timer-fires-on-its-own-figure` is the discriminating one.** `runCeremonyReceive`'s deadline
stops coming from the door while both arm doors still stamp `until` correctly, so the status reports
30 days, the panel counts down from 30 days, and the loop gives up after five minutes. Every
assertion about the *reported* figure stays green — the reported figure is right; nothing fires on
it. Only the routing guard sees it, which is why the item's second half was a routing assertion and
not a third transport.

The routing guard enumerates every `until` assignment in the file rather than checking the two known
doors for agreement, because two sites agreeing says nothing about a third — and this package
acquired its second arm path exactly that way ("two arm paths living in two functions is the same
count S05d and S05e each found").

`recorded` 224 → 226.

## /pending 345 + 346 — the two failure notices nothing produced, and one nothing observed *(v1.117.302)*

Four rows, tier 1, from two items that turned out to be the same shape one door apart: a
`noteFailure` kind whose PRODUCER was never driven.

**345 was an inventory row claiming a kind that did not exist.** P08.S04a's seam inventory carries
`notice.what == "ceremony-ended"`; a named search returned nothing, and only three kinds were built.
The row was **right and the kind was owed** — its own zero-meaning says so: *"the peer is told and
the local user is not"*. `checkArrival` has two callers, and only one of them can answer a user.
`handleSessionInitiate` is an HTTP handler and returns 409; `sessionConfirmer.Confirm` runs on the
receiving side in a background arm goroutine with no response to write into. S04a gave the refusal a
named wire code, so from that slice onward the peer got a diagnosis and the local user got silence
while going on waiting for a proceeding their own machine had refused.

`refused-arrival-tells-nobody-locally` restores that state exactly, and every existing refusal test
stays green because the peer's half is untouched. `every-refusal-reads-as-ceremony-ended` is the
discriminating one: a notice IS produced, at the right moment, with a sentence — the wrong sentence.
The two kinds are two ACTIONS, so collapsing them tells a party whose counterparty pasted the wrong
document that their ceremony is finished.

**346 was the mirror image: a kind that existed and whose producer nothing drove.** Of the three,
`hop-not-mirrored` is the one where the user has SIGNED and kept nothing — the state D24 exists to
prevent. Its surface test called `noteFailure` directly and `l3_test.go` drove `mirrorHop`'s success
path only, so the notice was asserted about a call the product might never make. Its sibling
`received-not-saved` got a real producer-side reader at P08.S05a; this one did not.

`hop-not-mirrored-only-logs` puts it back to a `log.Printf` into a stderr a double-clicked launch
sends nowhere. `ordinary-cosign-raises-the-mirror-notice` guards the other direction and is the
worse failure: a sticky warning on every ordinary co-sign trains the user to dismiss the one that
means something.

**A fixture measurement worth keeping.** Driving the ended case needs a record that has genuinely
expired, and `Expires: time.Now().Add(-time.Minute)` is REFUSED — not by the clock you would expect.
`Record.Verify`'s only comparison is a future ceiling, so it says nothing; `Convene` refuses on its
hop-plus-delivery reservation (P08.S05b). `convenedExpiring` therefore convenes at a `now` three
hours ago, which is possible only because `Convene` takes `now` as an argument.

`recorded` 226 → 230.

## /pending 337 + 286 — an exemption resting on a premise that had stopped applying *(v1.117.303)*

Two rows, tier 1, both about **337**, and the item resolved without a behaviour change.

`openArrival` takes the UNCAPPED door, past both of ADR-005's bounds. The exemption was named at the
site at v1.117.298 per ADR-009, and the reason given was that the bytes have *"no other home, since
the session path installs it and nothing writes it to disk"*. **P08.S02 made that half false** —
`ceremonyID.Store` writes a ceremony arrival's mirror before the frame — while it stayed true for a
two-party co-sign, whose `persistContribution` early-returns on `ErrNoRecord`. An exemption holding
for one of its two classes is one waiting to be deleted by whoever notices.

**What actually carries it was never written down, and it is structural.** Both `openArrival` call
sites are guarded by `final != nil && !opened`: `final` is non-nil only after `serveOneSession`
returned a co-signed document, which requires the user to have accepted at the consent gate, and
`opened` admits at most ONE document per arm. So the door cannot be pumped — every increment costs a
deliberate arm plus a deliberate consent, which is more work than opening a file, not less. That is
why the exemption stands, and it is why capping was **not** built: the refusal would land on a
document the user had just signed, to bound a growth path only they can drive.

`an-arm-installs-more-than-one-arrival` asserts that clause. Nothing else in the tree fails under it
— re-delivery is idempotent, so the second install is the same bytes and every behavioural assertion
still holds; only how many times it lands changes. `arrival-exemption-stops-being-named` is the
ADR-009 half, and it goes red for a *comment* on purpose: an exemption nobody can find is
indistinguishable from an oversight, and this item exists because the naming that was there had gone
quietly stale.

**The residual is recorded rather than hidden**: count is unbounded through this door for a user who
arms, consents and never closes a tab. Accepted, visibly — the tabs are on screen.

**286 got no rows and no code, and its two premises were corrected in place.** Measured: the block is
280×84pt and the client sizes text at `min(lineH*0.7, 9pt)`, so the cap binds through 6 lines — 7 is
7.60pt, 8 is 6.65pt, 10 is 5.32pt, 12 is 4.43pt. So wrapping would **not** "change what every
existing block renders as": anything at or under 6 lines is pixel-identical, and everything wider
than one line is refused today and renders nothing. And the real obstacle is not that the bounds
cannot see the block — every call site can — it is that the constraint becomes **joint**: four
fields competing for one vertical budget, so `convene` must refuse a combination and say which field
to cut. That sentence is the design. The dangling `S07` citation the entry named is removed.

`recorded` 230 → 232.

## /pending 341 — a convened document brought into line with its own file *(v1.117.304)*

Two rows, tier 1, in opposite directions — which is what makes this a narrowing of the freeze rather
than a hole in it.

The state: the commit doors mutate memory only, so a convened document's bytes reach disk at exactly
one place, `~/nib/ceremonies/<id>/document.pdf`. The file in the user's own matter folder stays the
PRE-CEREMONY draft forever — unsigned, carrying no record — and `nib verify` on that file reports
"unsigned" about a document under a live ceremony. Saving to fix that answered 409 **even with no
divergence at all**.

**The exemption is byte-identity, and it is the refusal's own sentence read literally.**
`ceremonyFreeze` says Nib "will not write DIFFERENT bytes over it". Bytes equal to the document under
ceremony are definitionally not different, and writing them cannot change what any party was invited
to sign. Nothing else the freeze protects moves: the two mutation doors never reach this branch,
because they change the document by construction.

**It is reachable rather than decorative, and that measurement is what the item turned on.** An
earlier reading of this path assumed `/api/save` always receives pdf.js `saveDocument()` output,
which re-serialises and would never compare equal — making the exemption a dead branch and the whole
option worthless. That is wrong: `bakedBytes` calls `getData()`, the RAW loaded bytes, whenever
`annotationStorage` is empty, and only `saveDocument()` when there are real edits. So the exemption
fires exactly in the case the user means by pressing Save on a document they have not touched, and
cannot fire once they have edited it.

`convened-save-refuses-its-own-bytes` restores the shipped defect. `convened-save-accepts-any-bytes`
inverts the condition so the freeze never runs on that route at all — a test that only checked the
exemption would pass against it, which is why both rows exist.

`recorded` 232 → 234.

## The full replay, run *(2026-08-31, sweep 22)*

`./build/redproof.sh --all` over all 234 rows — the first full replay since v1.117.156, ~24 minutes.
**227 re-proved. Seven did not**, and the useful half is which:

**One was caused by that sweep and re-recorded the same hour.**
`consent-gate-skips-the-arrival-check` patches `sessionConfirmer.Confirm`, and /pending 345 added a
line inside the patch's own hunk. Re-recorded against the new body and re-proved green.

**Six were already stale before the sweep began**, and that is a measurement rather than an
assumption: each patch was dry-run against an export of `762e66d`, the pre-sweep HEAD, and six failed
there too. They are filed as `/pending 348` with their files and checks. **Every one of their named
checks still exists and still passes** — so this is not six deleted guards, it is six recorded
defects the code has moved out from under, and only one (`mirror-record-written-first`) was already
known to this ledger.

**Two lessons worth keeping.**

The first is about guessing. Two of the seven were assumed to be the sweep's doing on the reasonable
grounds that it had edited `session.go` and `server.go`; the dry-run against the old tree said one
was and `save-route-escapes-the-ceremony-freeze` was not. Attribution here is one command, and it is
the difference between fixing a regression and adopting somebody else's.

The second is about the gate. Nothing runs `--all` routinely, and `verify_test.go`'s count guard
names that blind spot in its own comment — it can see a row that DISAPPEARS and not one that no
longer re-proves. So a row goes stale silently the moment an unrelated slice touches its file, and
five did without anybody hearing.

## /pending 348 — six stale rows re-recorded, and the cheap half of `--all` becomes a gate *(v1.117.306)*

The six rows the full replay found stale are re-recorded, **one at a time, each re-derived from what
its check asserts** rather than regenerated. No production code changed; only the six patches did.
What staled each is worth keeping, because no two were the same:

- **`re-delivery-re-signs`** — /pending 320 gave `Cached` an error return, so the old patch's
  10-line removal no longer matched. Re-recorded MINIMALLY: the cache is consulted and its answer
  discarded. Deleting the whole block would also have driven the unreadable-store branch, which has
  its own live row (`unreadable-record-reads-as-never-signed`) — two faults in one patch.
- **`hop-starts-inside-its-own-budget`** — the inline comparison moved into the shared
  `recordOutlivesBudget`. Re-recorded at `checkCeremonyDeadline`'s own CALL SITE (budget → 0), which
  is "compared against `now` alone" exactly; the helper is shared with `checkArrival`, which passes 0
  deliberately and must not move.
- **`save-route-escapes-the-ceremony-freeze`** — /pending 341 wrapped the freeze in a byte-identity
  test. Re-recorded to delete the CALL and keep the prose, which is this row's own second purpose:
  `handleSave` names both commit doors only inside a comment, so if the guard ever stops stripping
  comments this row goes green and says so.
- **`label-never-overrides-the-constant`** — pure comment drift. The code is byte-identical; a
  `/pending 317` paragraph was inserted into the patch's context.
- **`mirror-record-written-first`** — /pending 321 put the sidecar unlink inside the `pdf != nil`
  block. Re-recorded by hoisting the `record.json` write instead, leaving that unlink alone.
- **`refusal-decode-defines-an-unknown-code`** — two codes (13, 14) were appended to `errorForCode`
  after the row was written.

**Four of the six were staled by a change that did not alter the behaviour under test at all** —
a comment, a moved helper, a wrapped condition, an appended case. That is the argument for the gate.

**`TestEveryRedProofStillApplies` is that gate**, and it is deliberately only the cheap half.
`redproof.sh`'s header separates the two failures — the patch did not apply, versus the patch applied
and the check still passed — and this one sees only the first. **Measured: 0.24 s against 24 minutes,
for the failure that accounted for six of the seven.** A gate nobody runs catches nothing, which is
what the previous arrangement demonstrated over several weeks. `--all` stays the sweep's job for the
second failure, which no cheap check can reach.

It reads the WORKING TREE rather than an export of HEAD, and that is where it is stricter than the
harness: it fails on the edit that stales the row, before the commit, when the fix is a context
refresh rather than archaeology.

`unrelated-edit-stales-a-red-proof` is its row, and the defect is one comment line — because that is
literally how `label-never-overrides-the-constant` died.

`recorded` 234 → 235.

## /pending 286 — a block line wraps, and the four ceilings become one budget *(v1.117.307)*

Four rows, tier 1. The item sat open from P07.S07 because the one number it needed was not
derivable from code: **how small may text be on a signed legal instrument.** Dan set the floor on
2026-09-01 at 8 lines, which is 6.65pt on a 280x84pt block, and everything else followed from it.

**What changed.** `AppearanceLines` emitted one entry per field and nothing wrapped, so the recital,
the party's label, their capacity and the pinned peer's label each had a ONE-LINE ceiling. A recital
of ordinary length for a lease was refused outright — and the alternative that refusal protected
against was `ctx.fillText` with no `maxWidth` clipping it at the canvas edge. Lines wrap now, bounded
by the block's height.

**The four ceilings became one joint budget, and that is the substantive part.** Once lines wrap the
fields compete for one vertical space: a recital that fits beside a short capacity does not fit
beside a long one. So the question can only be asked of a whole block, per signing party.
`block-bound-is-per-field-not-joint` is the discriminating row — the bound still exists, still
refuses an over-long capacity, still names the party, and the only assertion that fails is the one
about two values that each fit ALONE. That property could not be stated before this change.

`block-height-floor-raised` guards the number itself, and it asserts the PROPERTY rather than
restating the constant: at 20 lines a block renders at 2.66pt, and a test comparing the constant to
itself would pass. `block-line-never-wraps` is the feature half — with it applied every block is
exactly what it was before.

**`unbreakable-token-wastes-a-line` records a real bug the tests found during the build.** A greedy
"break at the last space" finds the space after the PREFIX on a long unbroken token, so
`Signer: ZZZZ…` broke after `Signer:` and spent a whole line on seven characters. On a block whose
height IS the legibility budget, a wasted line is a smaller font for every other line — a
cosmetic-looking wrap choice spending the thing the floor exists to protect. Fixed with a half-line
floor on the word-boundary preference.

**Compatibility is asserted, not argued**: `TestAShortBlockIsUnchangedByWrapping` pins an ordinary
manual block line-for-line, because the item's case rested on the measurement that anything at or
under six lines renders identically.

**One existing row had to grow.** `record-verify-bounds-only-the-convener` removes the text caps
from `Record.Verify` to show they bind the convener and nobody else; `checkBlocksFit` is now a third
such cap, so removing only the original two left the height rule refusing a 5000-rune intent on its
own and the check stayed green. A row whose defect the code has grown past has to grow with it or
quietly stop being a proof.

`recorded` 235 → 239.

## /pending 347 — the reader scan learns to see the package that publishes most *(v1.117.308)*

Two rows, tier 1. The scan covered ten packages and **not `internal/server`**, which is the one that
publishes the most JSON to the web client — and the entry's own warning was that the obvious fix
would be a vacuous green.

**It was.** Adding the package to `observablePackages` and changing nothing else passes while
discovering **zero** shapes from it: `discoverObservables` requires an exported type, and
`internal/server` has exactly one exported struct in the tree (`Server`, no json tags) against 54
unexported json-tagged ones. `server-shapes-discover-nothing` is that state, and the global floor
cannot catch it — 33 shapes from the other ten packages clears "at least twenty" comfortably — so
the fix carries a floor that names the package.

**Three relaxations, each because the export rule is a proxy for something untrue here**: the type
may be unexported, an unexported FIELD is skipped rather than disqualifying the shape (it cannot be
serialised, so it is not published), and the shape need not be RETURNED by an exported function —
nothing returns these, `writeJSON` consumes them in place.

**The reader match had to change too, and the first cut of that was wrong.** `.field` is how a Go
reader consumes a response; a JavaScript reader builds a REQUEST as an object literal, often with
shorthand — `JSON.stringify({ fingerprint, intent })` contains no `.intent` anywhere. Held to the
strict form the scan called every request field unread. The first fix keyed the relaxation on the
shape's PACKAGE and produced a false finding on `pdfops.WatermarkStyle`, which reaches the client
inside a server shape; it is keyed on the READER's language instead, which is what actually decides
the idiom.

**`embedded-shape-is-never-discovered` records a shape that had been invisible for the life of this
scan.** `pdfops.WatermarkStyle` is exported and json-tagged and is only ever a parameter, so the
return test never admitted it — while its four fields reach the browser inside `server.watermarkParam`.
Embedding into a published shape IS publication. The cross-package embed check was wrong in the same
area and is now deferred until every package is discovered, because it was asking whether an embedded
type was discovered *in the same package* and reporting two false findings when the answer was
"yes, under its own key".

**What the extension found, which is the point of having built it.** 56 shapes across 10 packages →
**88 across 11**. Fourteen fields published with no reader: eleven are one fact — P06 has not built
the ceremony surface, so `/api/ceremony/convene`, `/api/ceremony/accept` and the ceremonies list have
zero references in `web/app.js` — and they are parked BY NAME rather than by a wildcard, so each one
fails again when P06 lands without using it. Three are real and filed: `/pending 349` (the D19
diagnosis, published for a waiting UI that never reads it — the blank wait its own doc says it
prevents) and `/pending 350` (`updateResponse.Managed`, consumed by the handler before it is written
out).

`recorded` 239 → 241.

## /pending 349 + 350 — the two unread fields the extended scan found, dispositioned *(v1.117.309)*

Four rows. Both items came out of `/pending 347`'s first pass over `internal/server`, and they close
in opposite directions: one field gained the reader it was built for, the other lost its place on
the wire.

**349 — the D19 diagnosis.** `sessionStatus.diagnosis` has been computed since P05.S11 and its own
doc states the purpose: *"so the polling UI shows why nothing has connected yet, rather than a blank
wait"*. Nothing read it. `reflectDiagnosis` now renders the summary in the wait view, puts the
technical detail behind a disclosure — D19's presentation pin, stated at `diagnosisResponse` — and
branches on `cause` for tone, because "the other person hasn't opened their side yet" is the
ordinary early state of every ceremony arm and dressing it as a fault teaches the user to ignore the
line that will one day say the rendezvous is unreachable. `role="status"`, never `alert`: assertive
is reserved for the signature-loss notice, and a line that updates every 1.5 s while somebody waits
is the last place to spend it.

`diagnosis-outlives-its-reason` is the discriminating row of that pair. The sentence appears, the
disclosure works, every assertion about presentation passes — and the line never goes away, because
the reader took `reflectNotice`'s never-clear rule by analogy. **The analogy is the defect**: a
notice is a sticky record of something that already failed, a diagnosis is live state, and a live
explanation left up after its condition passes is worse than none.

**A note on how it stayed unread for so long.** It was parked in
`test/jsdom/published.test.mjs`'s known-unread list with the reason *"rendered by P06 (the ceremony
panel), unbuilt"* — and that reason was **wrong rather than stale**. The surface the field's own doc
names, "the polling UI", has existed since P05.S11, the slice that added the field. Nothing was
waiting on P06. A plausible phase to blame is what kept anyone from looking.

**350 — `updateResponse.Managed`.** Consumed by `assetURL` inside its own handler, before the
response is written, and read by nothing at the far end. It is a local now. The JS scan had this one
parked too, with the argument already written out — *"a field consumed by the code that sets it has
no consumer at the far end, which is the whole property here"* — sitting as a park rather than as a
fix. `update-republishes-the-managed-flag` is also the proof that the Go scan now covers this
package: before /pending 347, re-adding a published-and-unread field to `internal/server` failed
nothing on the Go side.

**`fixed-park-is-never-noticed` closes the gap that let both sit.** The Go scan had only the
missing-field arm; the JS one has had the was-it-fixed arm since it was written, and it is what told
this sweep that `diagnosis` had gained a reader. Scoped to `/pending`-referencing entries, because
the matcher is deliberately loose and a loose matcher is safe in the direction the main loop uses it
and unsafe in this one — unscoped it flagged three, and two were correct as they stood.

`recorded` 241 → 245.

**One of the four was recorded INVALID and caught on its first replay**, which is the thing this
harness is for. `fixed-park-is-never-noticed`'s patch was written as
`if true || !strings.Contains(why, "/pending")`, meaning `continue` for every entry — so it did not
unscope the arm, it **disabled** it, and a disabled arm reports nothing and the check passes. The
row said "still goes red against its own defect" and the replay answered `ok  nib  0.071s`, which is
`redproof.sh`'s second failure mode: *the patch applied and the check still PASSED*. Re-recorded as
`if false && …`, which leaves the arm running over every entry, and it now flags the two design
parks the scoping exists to spare.

The lesson is narrow and worth keeping: **a mutation that turns a guard OFF is not the same as one
that makes the guard WRONG**, and only the second proves anything. The first is indistinguishable
from deleting the check, which is the case `EXPECT` was added to catch and which caught this.

## /pending 20 — the flood cap gets room for D15's mapping refresh *(v1.117.312)*

Three rows, tier 1. The item sat for four sweeps on a blocker that was wrong: *"it adds a security
constant to a DoS bound, which DISPOSE puts on Dan's side"*. It adds no constant.

**What the grill found.** `CandidateGate` refuses eviction in as many words, and its stated reason is
DISTINCT VICTIMS — *"evicting to make room would keep the set at eight while letting the race punch
at sixteen distinct victims over its life"*. A refreshed NAT mapping is the **same host** at a new
port, so replacing costs no victim. And packet VOLUME is bounded separately and independently:
`punchBudget` is per (hop, side) and its own doc says it *"deliberately does NOT reset on candidate
churn — a refreshed S07 mapping is a new candidate spending the SAME 3,000 faster, which is
correct"*. Both bounds hold exactly, so the fix is a replacement keyed on (IP, transport) and there
is no number for anybody to choose.

**The publish half was not a blocker either**, which two earlier passes had assumed. `publishWhenSlow`
says *"each republish re-reads the mapper's CURRENT endpoints"* — the moved address arrives at the
peer on the next cycle. The gate was the only thing in the way, and that comment names the item.

`moved-port-refused-at-a-full-gate` is the shipped defect. `moved-port-grows-the-candidate-set` is
the one that keeps the fix honest: the move is admitted, so every assertion about the refreshed
mapping getting in stays green, and only a length assertion sees the set pass the cap.

**`one-host-two-transports-folded-together` is a hole the mutation pass found twice.** Dropping the
transport term from `heldOnSameHost` left the entire package green, because every endpoint here is
built through `ep()`, which is TCP-only. The arm added to close that then put both transports on the
**same port**, where the port-differs term shielded the transport term — so the new test was green
under the mutation it was written for. Two transports on one host are two sockets and therefore two
ports; that is both the realistic shape and the only fixture that exercises the rule.

**One term is recorded as unreachable rather than claimed as covered.** The `port != port` clause
cannot be reached — an identical endpoint is caught upstream by `seen` and counted as a re-offer —
so removing it is a mutation nothing goes red for. It stays, with that written at the function,
because the contract is "the same host at a DIFFERENT port" and a reader should not have to
reconstruct the upstream guard to know it.

`recorded` 245 → 248.

## P08.S05e — the end state gets a producer, and the harness stops passing on the wrong 409 *(v1.117.322)*

Five rows, tier 1. The slice's remaining task was filed as harness-only and **the harness was not the
defect** — it was the thing that had been hiding one.

**The clause was green on a failure.** `decline_round` asserted that hop 3 returns 409, and it did:
`/api/session/initiate` answers 409 for **five** different things, and four of them mean nobody
refused anything. No watcher answered the spoken check, so both ends sat on the words,
`ErrVerificationTimedOut` fired, and the run read the resulting 409 as a person saying no — then
failed one line later on a termination that was never written because no decline ever happened.
Reading the response body is what settled it: `{"error":"the safety words went unconfirmed on the
other side in time, so nothing was signed"}`. The clause now drives the spoken check on both ends and
matches the refusal's own sentence. Probed three ways: watchers removed (the state at HEAD), party 4
accepting instead, and — the one that proves the body match earns its place — words confirmed on both
ends with the consent gate never answered, where the words assertion passes and only the body match
fires.

**Then the real decline exposed the slice's own defect, and it cost 300 seconds.** The round walked
the party that had just declined. That machine's `declineCeremony` prunes this ceremony's stored
invitation, so it has nothing left to arm a delivery rendezvous with, and a party that refuses at its
consent gate returns from `coSignExchange` 48 lines before `rd.Store`, so it holds no mirror for the
arrival gate to check an attestation against. The leg cannot succeed at either end. Measured:
`tried 0 address(es), none answered as the pinned peer: context deadline exceeded`, once per round
and once per re-run. The clause runs in **6 s** now instead of 360.

`ender-skip-catches-every-party` is the row that keeps the fix from becoming the worse bug. The walk
test was first written with a two-party roster — the convener plus the ender — where "skip the ender"
and "skip everybody" produce identical output, so weakening the guard to `if ender != ""` left it
green. That mutation is the round reporting success having delivered to nobody, which is C06's
telling half silenced by the change meant to make it cheap. Three parties now: the ender, a signer
who did not end it, and one an earlier run already acknowledged.

`end-state-anchored-on-the-file-beside-it` is the review's find and the one with teeth.
`checkDeliveredPayload` is a gate that REFUSES, and it verified an arriving attestation against the
`record.json` sitting in the directory it was about to write into — the anchor `ReadTermination`'s
own doc forbids by name, and `LoadState` restates the rule exactly where it deliberately takes the
weaker one: *"a gate that REFUSES on a termination must anchor on the document or the invitation
instead, because a planted matching pair verifies against itself."* The consequence is durable and
silent: a false `Ended` makes `rearmDeliveries` skip the ceremony forever, so the party never gets
their real copy. It binds through `cer.inv.MatchesRecord` now — the same anchor the sibling gate one
function up already used, which is what makes this an ADR-009 finding rather than a missing idea.

**Two rows exist because a claim in a doc comment was checked.** `deliveryOutcome.Skipped`'s own
text said `Delivered` distinguishes its two meanings and nothing asserted it
(`acknowledged-skip-stops-reporting-delivered`); `markEndedBy` overwrote unconditionally while its
companion `ceremony.WriteTermination` is deliberately write-once, and nothing on the arrival path
refuses a hop because a proceeding has ended — so a second decline was reachable and would move the
marker to the newer decliner while the round went back to walking the first
(`ender-marker-moves-on-a-second-decline`).

**Two mutations are recorded as unreachable rather than covered.** `endedBy`'s `if rerr != nil`
branch changes nothing observable — a nil read yields `""` either way. And an earlier cut folded case
at BOTH the read and the write, which made each unfalsifiable: either alone gives the same answer, so
removing one left every test green. One fold was deleted rather than both being claimed as covered,
and the case rule is now held where production actually depends on it, at the walk's `EqualFold`.

**A vacuous fixture, found by the mutation and not by reading it.** The case clause used
`"11"+"22"…` as a fingerprint, and `strings.ToUpper` of an all-digit string is the identity — so the
fold under test could be deleted with the clause still green. Hex letters now.

**Two tiers were RED at HEAD and this slice closed both.** Tier 2 since v1.117.320:
`deliveryOutcome` was in neither the `PUBLISHED` nor the `EXCLUDED` table of the reader scan, so
S05g closed over a red tier — the fifth shape that scan has caught entered nowhere, and the second
time it was red across a slice close. Tier 4 at N=3 since the same commit: S05g's recovery clause
picks its injected victim dynamically (`victim=3`, or `2` when `N<4`) while the witness party whose
file must not be rewritten was hard-coded to instance 2, so at N=3 the witness IS the victim, whose
`signed/` directory the injection had just wiped. Only N=2/4/9 are ever run, so nothing had asked.
N=3 passes for the first time.

`recorded` 248 → 253.

## P08.S05h — D33's unit, and the tier a delivery leg never had *(v1.117.323)*

Two new rows and three re-recorded ones. The slice was scoped as *measurement* — "the round's
egress budget is derived from D33 and DRIVEN, not asserted" — and the measurement it asked for
already existed and was **red**.

**`--lan -n 9` emits 78 packets destined off the link**, against a criterion that says zero. It
emits exactly 78 at v1.117.320 as well, so the regression arrived with P08's delivery arm rather
than with the slice that found it, and the plan has recorded P03's exit criterion as green since
v1.117.207. Nothing had run the shape in between: `--lan -n 9` is the only run that can see it and
it belongs to no slice's verification but this one's.

**Counting publishes found nothing, and that is the part worth keeping.** The first probe
instrumented `publishCandidates` and reported zero on every instance — because in a namespace with
no reachable DHT nothing is ever published. The packets are the **bootstrap** the publish path
performs on its way there, and a stack trace on `ensureBootstrapped` named the caller in one line:
`armForDelivery` → `publishWhenSlow` → `publishCandidates` → the bootstrap, two per party per
transport. A metric one step away from the mechanism reads as evidence of absence.

`delivery-arm-has-no-link-tier` is the shipped defect. `armForDelivery`'s own doc claimed
*"everything about the tier ladder is reused rather than rebuilt"* and tier 1 was missing at both
ends — the arm neither announced nor answered, so `cer.watchingLink` was never set and `holdDHT`
took its `ns == 0` arm; and the dial browsed nothing, so `feedCeremonyRace` never saw a
`sourceLAN` candidate and held the DHT for two seconds instead of thirty.

**What renews the hold is the convener's own announcements, and that was measured rather than
assumed.** A delivery arm never hears a browse — `browsePeers` is a pure listener and emits
nothing — so the natural worry was that the zero rested on each arm being spent inside
`lanFirstBudget`. Probed: 76, 54, 40 and 20 sightings on the four delivery hop indices of a
nine-party run. The convener announces while it dials the remaining hops, `resolve` matches those
to each arm's expected peer, and the renewal is real. The limit that survives is stated at the
site: once the hops finish the convener goes quiet, so an arm whose round runs a day later
publishes after 30 s — which is correct, because the parties are no longer demonstrably in one room.

`budget-keyed-by-ceremony-not-hop` is the other shipped defect, and it is a decision the plan had
already made. D33 reads *"3,000 packets per ~~ceremony~~ HOP"* and the code implemented the struck
form. Two guards sat on the neighbouring axes — both loops of one hop share a budget, two ceremonies
do not — and the unit is one indirection from each; the second row's own text says *"D33's unit is
per HOP"* while guarding a process-wide counter. `hopScoped(c, cer.hop)` filters the candidate
stream by hop eight lines from where the budget was taken by ceremony, so the right unit was already
in the file beside the wrong one.

**Its first mutation was a red for the wrong reason, and so was its neighbour's — the second time
after writing this paragraph.** Dropping the hop term left `strconv` unused and the package failed
to compile; re-recorded as `strconv.Itoa(0*hop)`, which compiles and is wrong. Then
`punch-budget-shared-across-every-ceremony` was re-recorded as `key := ""` with `_, _ = id, hop`,
which leaves `strconv` unused in exactly the same way — and `redproof.sh` caught it by name:
*"went red, but not for its own reason … a non-zero exit alone is also what a DELETED or
uncompilable check produces."* Re-recorded again as `key := strconv.Itoa(0)`, one entry for every
ceremony, which is what the row names.

**The lesson is narrower than "be careful with imports".** A mutation is only a proof if the tree
still builds, and the failure mode is asymmetric: a build failure looks like a pass to any harness
reading exit status, so a row recorded that way claims coverage it never had. `EXPECT` is what
separates the two, and it is the reason it exists.

**One probe is deliberately NOT a row, and the same trap then caught a row that WAS registered.**
Deleting the dial-side browse produces no packet count at all — the round has no candidate for any
party and every leg runs out its 300 s connect deadline, so a nine-party run takes forty minutes to
fail. Killed at ten. A row whose PROVE cannot terminate is worse than the prose.

`delivery-arm-has-no-link-tier` was then recorded with a mutation that removed the WHOLE
`watchLink` call — announce included — and it hit exactly that: under `--lan` the arm's announcement
is the only thing the round can discover, so the replay hung in the same place and was killed at
thirty-two minutes. **Having written the paragraph above, the row beneath it walked into the same
hole.** Re-recorded to take away the ANSWER half alone, which is what the row names anyway: the arm
stays findable, the round completes, and the egress assertion fires on a hold that never renewed.
Re-targeted at `-n 4` as well — three delivery arms move the counter, and a row nobody can afford
to replay is a row nobody replays.

`recorded` 253 → 258.

## P08.S03 / C04 — the arrival gate learns to look at the bytes *(v1.117.328)*

Three rows, tier 1. The slice closes C04's decoy clause, and everything sharp about it came from
reading what the tree already said rather than from the change itself.

**The gate never compared the document to anything.** `checkArrival` asked three questions — is
there a record and does it verify, has the deadline passed, does the roster commitment match the
invitation — and every one of them passes for a DIFFERENT document carrying the same valid record.
So a convener able to present two documents under one ceremony id had each party signing something
different while all of them claimed one proceeding, which is the substitution D29's identity pin
exists to refuse.

`DocHash` was written for exactly this: *"Every party agrees to the same bytes and a resumed hop can
prove it."* The only thing that compared it against a document was `CheckDocument`, and
`git grep CheckDocument( 4fbd279 -- '*.go'` outside tests and comments returns **nothing** —
recorded at P07.S02b as "unusable by any receiver" and left there.

**The window is narrow, measured, and the reason the second row exists.** `ContentDigest` covers
each page's `/Annots`, a visible signature adds a widget annot, and the production path signs
visibly, so from the first signature onward an honest document does not hash to its record. The
first cut of the test could not see that: both fixtures were unsigned, so making the anchor
unconditional left the whole test green. The signed arm then had to be built twice — an INVISIBLE
signature does not move the digest either, so the first version of that arm was vacuous in the same
way and needed an appearance image.

`substituted-refusal-loses-its-wire-code` is the review's find and the sharpest of the three. The
refusal was a bare `fmt.Errorf` with no sentinel, so `refusalCode` returned 0, nothing was written,
and the initiator saw `EOF` — a 502 with a D19 NETWORK cause, inviting the retry a refusal must
never invite. **And the codeless path is the threat-model path**: on an honest send the sender's own
copy of the gate refuses first, so this crosses the wire only when the sender skipped its gate,
which is the attacker. It also escaped `refusalenum_test.go`, which enumerates `internal/p2p`
sentinels and cannot see a bare error raised in `internal/ceremony`. Code 15 is frozen.

**Three claims in this slice's own new prose were wrong and the review caught all three.** That
`DocHash` had *"no reader on the signing path"* — it has one, `rosterPreimage` digests it, so
`MatchesRecord` covers it transitively; the defensible claim is "no reader that compares it against
the bytes". That the anchor could sit above `MatchesRecord` — it must sit below, or a document that
is both from another ceremony and content-mismatched loses the older refusal's wire code. And that
*"outside this window the signature chain IS the anchor"* — `DocumentHash`'s own doc records that
byte-prefix plus `AddedAfter == false` *"was measured at this slice's grill to PASS on a document
whose first page had been blacked out by the last signer"*, and nothing on the signing path reads
`AddedAfter` at all. `/pending 358` carries what that leaves open.

**And the guard shipped four commits earlier caught the author TWICE in this one slice.**
`HasSignatureBlob` was inserted between `signatureBlobPresent`'s doc block and its function, and
then `ShortHash` between `DocumentHash`'s and its own — both gluing two docs into one, both
`/pending 352`'s exact defect, both found by `/pending 352`'s own guard on its first outings. The
shape is not carelessness about comments: it is that adding an exported wrapper ABOVE the thing it
wraps reads as the natural order and puts the new function between an existing doc and its subject
every time. Worth knowing before writing the third one.

**The cost was measured, not estimated, and it is parked.** `CheckDocument` on the 4.4 MB fixture
costs 13.8 s; `DocumentHash` alone 8.7 s; `CheckRecord` — which `checkArrival` has already run —
4.8 s. The first cut used `CheckDocument` and paid the 4.8 s twice. What remains is on a request
path, which this repo's `CLAUDE.md` reserves for Dan, so it ships in its cheapest correct form with
the trade filed as `/pending 359`. It was already visible: the harness's spoken-check budget was
30 s, ~28 s of it went to the two sides' digests, and the run began failing with a timeout that was
really a cost.

`recorded` 258 → 261.

## P08.S06 — close-out: the prune moves (v1.117.330)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `close-out-deletes-instead-of-moving` — `os.Rename` becomes `os.RemoveAll`, which is what `RemoveMirror`'s own doc invites | `TestTheCloseOutPrunePreservesThisMachinesOwnContribution`, tier 1 | "this machine's own signed contribution is GONE after the close-out … the user's signature destroyed by their own software's tidying" |
| `close-out-reaches-three-of-four-stores` — the invitee-side invitation store drops out | `TestTheCloseOutDoorReachesEveryCeremonyScopedStore`, tier 1 | "the stored invitation survived the close-out — it carries the ceremony secret, and this is the store P08.S01 found a teardown missing one door over" |
| `receipt-lets-a-derived-state-overwrite-an-attested-one` — the write-once check drops out | `TestTheReceiptKeepsTheFirstThingThisMachineObserved`, tier 1 | "a derived 'abandoned' overwrote an attested 'declined'" |
| `close-out-runs-on-a-ceremony-whose-record-did-not-verify` — the load-class guard drops out | `TestAnUnreadableCeremonyIsNeverClosedOut`, tier 1 | "a ceremony classified unparseable was closed out — its record did not verify, so its deadline is not a fact" |
| `the-grace-is-hand-copied-from-the-ceremony-ceiling` — the derivation becomes `72 * time.Hour` | `TestTheGraceIsDerivedFromTheCeremonyCeilingAndNotHandCopied`, tier 1 | "closeOutGrace's identifiers are \"time.Hour\" and none is ceremony.MaxCeremonyLife" |

**Eleven mutations were probed and ten went red; five are registered.** The eleventh is below. The four not registered
are the ones whose patch is a second spelling of a registered row — the absolute-root check moved
below the rename, the destination overwrite, and `roundIsFinished` pinned to each of `true` and
`false`. That last pair is worth naming even unregistered: **both directions had to be probed.** A
test that only checks the held case passes against a `roundIsFinished` that never returns true,
which holds every ceremony open forever — the failure that wears safety's face, and the one a
close-out test is most likely to ship with.

**Two guards caught this slice's own new code and neither was a false positive.**
`TestEveryHandRolledAtomicWriteIsDeclared` fired on `CloseOutMirror`'s `os.Rename` — correctly, and
the honest answer was the map's first exemption since v1.117.261, because this renames a
**directory** and writes no bytes, which is not the temp-file-plus-rename that guard hunts. Then
`TestEveryPublishedObservableHasANamedReader` fired **twice**: first on `ceremony.Receipt` having no
reader at all, and again on `Receipt.State` after a reader was added that never named that field.
Both were real. The first produced `ListEnded` and the `ended` half of the ceremonies route — a
receipt no surface shows preserves the contribution in secret. The second produced the write-once
rule, which is a correctness property nobody had asked for: `State` had been set by one function and
read by none, which is `CheckDocument`'s defect exactly, on a four-day-old type.

`recorded` 261 → 266.

**And the grace proof failed its first replay for a reason that was not the test.** `redproof.sh`
reported *"went red, but not for its own reason"* — the row's `EXPECT` was written as a grep
alternation, `does not reference\|none is ceremony.MaxCeremonyLife`, and the harness matches the
expectation literally. So the check went red, said exactly what it was supposed to say, and the row
was still refused. That is the harness doing precisely its job: **a non-zero exit alone is also what
a deleted or uncompilable check produces**, and it will not accept one as proof. Worth recording
because the failure looked like a stale patch and was a typo in the assertion about the assertion.

## P08.S09 — the phase close: two criteria that were driven by hand (v1.117.331)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-second-ceremony-on-one-document-is-admitted` — the 409 mapping dropped | `./build/ceremonyrepro.sh` CLAUSE 10, tier 6 | "C13 second convene … a document already under a live ceremony was convened again" |
| `an-unloadable-ceremony-vanishes-from-the-live-listing` — `ListStored` filters to `LoadOK` | `./build/ceremonyrepro.sh` CLAUSE 11, tier 6 | "the damaged ceremony VANISHED from the listing rather than degrading … a ceremony Nib will not admit exists is one whose only remedy is finding and deleting the folder by hand" |

**Both rows exist because C15 was not met, and the ledger is what found it.** *"Every criterion in
this phase is driven by the multi-instance harness, not by hand"* — and C12 and C13 were driven only
inside one process, where the convener, the vault, the identity and the document registry are the
same object. Four criteria still are (C02, C06's expired and abandoned halves, C07, C14); those need
instruments that do not exist, and they are recorded in the phase ledger rather than rounded up.

`recorded` 266 → 268.

**And the phase close ran `--lan -n 4`, which had been RED for four commits.** Six off-link packets
against P03's zero. The cause was named by a stack trace on `ensureBootstrapped` —
`armForDelivery` → `publishWhenSlow` → `publishLoop` → `publishCandidates` — and attributed to a
single clause by counting packets at each clause boundary: `decline_round` 4, `close_out_round` 4,
`interrupted_hop` 4, `decoy_document` **10**, against a baseline of 4.

**The product was right.** ADR-011's hold is `lanFirstBudget` of *silence*, not forever: an arm that
hears nothing pays one budget and publishes, because a genuinely remote peer has to be reachable.
`interrupted_hop` and `decoy_document` deliberately leave a proceeding unfinished, so their arms are
parties still waiting. The reading moved above them and they are pinned below it; `/pending 363`
carries what that costs.

> **CORRECTED 2026-09-03 at `/pending 363`, and the correction is about this paragraph's evidence,
> not its conclusion.** *"`decoy_document` **10**"* above was read off a CUMULATIVE counter at each
> clause boundary, and that is not an attribution. Measured per clause across three `--lan -n 4`
> runs the same six packets split **6 / 0**, then **0 / 6**, then **0 / 6** — a hold started in one
> clause elapses in whichever clause is running thirty seconds later. So the six belong to the
> *pair*, no single clause caused them, and the budget built at 363 is over the pair for exactly
> that reason. The conclusion — the product is right and these arms are meant to publish — is
> unchanged and is what the per-clause reading confirms.

**The four commits are the lesson, not the six packets.** `decoy_document` arrived at v1.117.328
with no `--lan` run, and `CONTRIBUTING.md`'s tier-4b row still announced the harness as *"currently
RED against shipped code"* for a defect fixed four phases earlier — so a reader who ran it had been
told to expect the red. **A harness whose contract says it fails is a harness nobody reads the
output of.** ADR-011's own text records this exact shape one clause over: *"the only `--lan` run was
the two-party one, so the run that existed to prove P03's criterion was the one shape that could not
reach the defect."*

## P06.S01 — the listing leaves the lock, and is better guarded for it (v1.117.334)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-ceremonies-listing-goes-back-behind-the-vault` — `requirePublicLoopback` → `requireUnlocked` | `TestTheCeremoniesListingAnswersWithTheVaultLocked`, tier 1 | "a locked read returned 0 ceremony/ies, want 1 — the panel would render an empty shelf to a user who has one" |
| `the-listing-accepts-a-cross-site-read` — the same mutation, graded on the other half | `TestTheCeremoniesListingRefusesACrossSiteRead`, tier 1 | "a cross-site GET to /api/ceremonies returned 200, want 403 … it runs a close-out sweep, which moves ceremony directories and drops vault pins" |

**One mutation, two rows, because it reintroduces two different defects** — and the second is the
one worth reading. `requireUnlocked` applies the CSRF check and the loopback-origin check to
**non-GET methods only**. That is not a discovery: `handleCeremonyInvites`' own doc comment says
*"POST because `requireUnlocked` applies CSRF and the loopback-origin check only to non-GET methods.
A GET here would be vault-gated and nothing else"* — the repo already knew, and used POST to route
around it. So this listing sat behind an auth gate with **no origin check at all**, and since
P08.S06 a GET to it runs a close-out sweep that moves ceremony directories and drops vault pins. A
state-changing side effect on a GET, reachable from any page in the user's browser, shipped by me
four commits earlier.

**So "take the route off the authentication gate" is exactly backwards as a description.** It moves
onto `requirePublicLoopback`, which is `originIsLoopback` and nothing else and which `/api/status`
already wears, and the route ends up **better** guarded than before. The lock was protecting nothing
here — the mirror is ordinary files by D29's design — while the guard that would have helped was
absent.

**And a third mutation came back GREEN, which is why the code changed.** `handleCeremonies` read the
vault and skipped the sweep on nil, and `closeOutEnded` did the same at its own head. Removing the
call-site guard left the whole suite green; removing both went red. Two guards for one rule is the
shape ADR-009 was written after finding six of, so the call-site copy is gone and the door keeps it.

**Tier 6 gained a genuinely locked instance** (CLAUSE 12), and its first cut did not work: copying
A's `.config` into a fresh home left the vault *openable*, because `unwrapSlot` tries `slot.KeyPath`
first and that is an absolute path recorded at enrol time, which reached back into A's live home.
Measured, not reasoned — the clause failed its own setup assertion with `/api/peers` answering 200.
The shape that works is to give the instance its own key and then take it away.

**Both rows failed their first replay, and neither failure was in the test.** The first had an
`EXPECT` written from the assertion I *meant* to trip rather than the one that trips first — the
same slip as `the-grace-is-hand-copied-from-the-ceremony-ceiling` two slices earlier, and
`redproof.sh` caught it both times with *"went red, but not for its own reason"*. The second was a
real defect in the test: it drove the cross-site read against a LOCKED server, so under the mutation
the same-origin read answered 401 as well and the test tripped its own setup before reaching the
cross-site assertion. **The origin refusal is a property independent of the lock and has to be
driven where the lock cannot mask it**, so it now uses an unlocked server. A row that cannot replay
is a row that was never proving what it claimed.

`recorded` 268 → 270.

## P06.S01–S03 — the panel, and the door it does not rewrite (v1.117.334–.336)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-ceremonies-listing-goes-back-behind-the-vault` — `requirePublicLoopback` → `requireUnlocked` | `TestTheCeremoniesListingAnswersWithTheVaultLocked`, tier 1 | "GET /api/ceremonies returned 401, want 200" |
| `the-listing-accepts-a-cross-site-read` — the same mutation, other half | `TestTheCeremoniesListingRefusesACrossSiteRead`, tier 1 | "a cross-site GET … returned 200, want 403 … it runs a close-out sweep, which moves ceremony directories and drops vault pins" |
| `the-next-action-is-computed-from-the-roster-order` — the answer becomes the first roster entry | `TestTheNextActionComesFromTheRecordAndNotTheRosterOrder`, tier 1 | "the next action names \"The registrar\", which is the roster's FIRST entry — a non-signing convener who holds a position in the roster and none in the signing order (D22)" |

**The third row is the phase's one novel shape and its fixture is the whole assertion.** P06's
criterion asks that the panel's action be *"computed from the record by the same function the
server's L3 check uses"*, and a fixture where the roster order and the signing order agree cannot
tell a shared rule from two rules that happen to match — which is the entire failure ADR-009 exists
for. So the fixture puts a **non-signing convener at roster position 1**: every naive answer, and
every JS reimplementation over the roster, names the registrar; L3 names the first signing party.

**And the rule was already written.** `p2p.NextContributor` exists because P07.S03a built the
question form one phase early, for this criterion, recording why in its own doc: *"a predicate that
could only refuse would force that slice to retrofit a read-only query, which is two derivations of
one rule and the ADR-009 shape this gate exists to avoid."* The real risk was one level down — the
roster CONVERSION, which `l3Roster` held inline and S03 needed from a `Record` rather than an
`Invitation`. Seven copied lines would have agreed on the day they were written.

**Five mutations across the three slices came back GREEN, and each said something different.** One
removed a duplicate guard (S01's call-site nil check, which `closeOutEnded` already held). One
exposed a fixture using a value the server cannot send (`me: ''`, where `omitempty` means the key is
absent). One exposed a test driving one of `ReadStored`'s **two** `LoadUnparseable` arms. One kept
its code and moved the assertion (`ReadStored`'s pre-check buys the human SENTENCE, not the state).
And one did not compile, which is `redproof.sh`'s red-for-the-wrong-reason arriving in a hand probe
rather than in the harness.

`recorded` 270 → 271.

## P06.S04–S05 — the surfaces (v1.117.337–.338)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `arm-progress-waits-for-the-bootstrap` — the progress view put behind the diagnosis's gate | `TestTheStatusPublishesProgressBeforeTheBootstrap`, tier 1 | "the status carries NO progress while the bootstrap has not run … under ADR-011 the bootstrap waits for the local link — thirty seconds on a LAN by lanFirstBudget. D16 says that window must never be blank, and it is the window" |

**One row, and it re-creates the state that shipped.** `sessionStatus` fills `Diagnosis` only once
`bootstrapDone` is true, and that condition is *right* — a cause computed before the DHT has had its
chance accuses the wrong tier. The defect is putting the live progress view behind the same
condition, because it would then arrive at the moment the diagnosis could already speak, which is
after the window it exists for.

**Two harness defects were found by running, not by reading, and neither is in the product.** The
new jsdom file hung the whole suite at its 900-second ceiling: `pollRecv` reschedules every 1.5 s
while armed and node's runner waits for a quiet event loop, so a file that leaves an arm up holds
the run open — and the file alone ran in ten seconds, which is what made it look like a suite
problem. And the tick was 1400 ms against a 1500 ms poll, so a state change could render one poll
late; measured when the `refused` case rendered the `silent` sentence. **A wait shorter than the
thing it waits for is a flake that passes most of the time.**

**And the published-observable scan collided with prose for the second time in one phase — this
time with the comment explaining the first collision.** It claims a reader when a `.js` file
contains `"."+field`, or mentions the json tag as a bare word. So the obvious word for the link
tier's found-state claimed a field that is genuinely unread, and so did a comment that spelled the
field out. Fixed at the wire value rather than the copy. **That a comment cannot name the field it
is about is the tell**, and it is recorded in the slice's inventory rather than worked around.

`recorded` 271 → 272.

## P06.S06 — the block shown is the block signed (v1.117.339)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-quote-does-not-stamp-the-ceremony` — `StampCommitment` removed from the quote door | `TestTheQuotedBlockIsTheBlockThatGetsSigned`, tier 1 | "setup: the roster changed nothing, so this fixture cannot tell a stamp from a no-op" |

**It fails at its SETUP, and that is the design.** The fixture asserts the stamped and unstamped
blocks DIFFER before it compares them line by line — so a stamp that has become a no-op fails as a
setup failure rather than passing silently against two identical renderings. A comparison of a thing
with itself is the vacuous green this whole row is about.

**Tier 4 drives it across a real hop**, and its probe printed the shipped block verbatim:
`Signer: Nib User`, `Intent: I accept` — the *typed* intent instead of the record's recital, no
capacity, no position. That is `/pending 317` as a user would have seen it.

**Both harness defects in that clause were found by running it, and neither was in the product.**
Its first cut asked the signature for a roster POSITION, which the wire does not carry — the tag is
`[NibRoster:<version>:<hash>]`, and the position is rendered into the visible block and is derivable
from the roster, so putting it on the wire would be a second source of truth. It failed on a run
where everything was correct. And it fired on the manual two-party run, which has no roster and
correctly nothing to stamp; it is gated on `wantproc` now, with the reason at the line.

**A hand probe also reported RED on a mutation that did not compile** — `redproof.sh`'s
red-for-the-wrong-reason, arriving in a manual probe where no harness was watching for it. Re-probed
with a compiling mutation; the catch is real.

`recorded` 272 → 273.

## /pending 365 — a mutating GET keeps its cross-site door (v1.117.343)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-mutating-get-loses-its-cross-site-door` — `GET /api/ceremonies` put back behind `requireUnlocked` | `TestEveryMutatingGETIsBehindTheLoopbackDoor`, tier 1 | "handleCeremonies answers GET /api/ceremonies behind requireUnlocked and calls closeOutEnded" |

**This is not a hypothetical defect — it is the one P06.S01 fixed, reintroduced verbatim.**
P08.S06 hung the close-out sweep off `GET /api/ceremonies`, and `requireUnlocked` applies the CSRF
check and the origin check to **non-GET methods only**. So a route that moves ceremony directories
and drops vault pins was reachable from any page the user had open — an `<img src>` is enough, and
the attacker never needs to read the response.

**The guard checks the DOOR, not a list of names** (ADR-009). A `declared` map would need an entry
for every legitimate mutating GET, and an entry is a claim somebody typed; `requirePublicLoopback`
in the registration is a fact the code carries, so the exemption and the fix are the same edit.

**Its predicate is a keyword set and cannot follow calls** — a write behind a helper is invisible,
and matching the call graph is the accurate-and-much-more-machinery shape /pending 365 named and
this deliberately is not. It catches the shape that actually occurred. It also carries **two setup
assertions**, because a source scan is where the vacuous green lives: the glob must match at least
twenty files and the parse must resolve at least fifteen GET registrations, so a scan that reads
nothing fails rather than reporting a clean bill over an empty set.

**A second mutation probed the other arm** — an `os.MkdirAll` typed into `handleRecent`, a GET
behind `requireUnlocked` that has nothing to do with ceremonies. Red, by name: the guard is not
special-cased to the one route that produced it.

`recorded` 273 → 274.

## /pending 364 — an accept that could not save leaves nothing behind (v1.117.344)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `an-accept-that-failed-keeps-its-pin` — the compensating prune removed | `TestAnAcceptThatCouldNotSaveLeavesNothingBehind`, tier 1 | "after an accept that answered 500 …, arming against the convener SUCCEEDED — the pin survived in memory, so this machine accepted the invitation and told its user it had not" |
| `the-me-marker-runs-before-the-accept-succeeds` — `WriteMe` moved back above the two vault writes | `TestAnAcceptThatCouldNotSaveLeavesNothingBehind`, tier 1 | "the ceremonies listing carries e8ab… after an accept that failed: … state:\"absent\" … its folder may have been removed, or it was interrupted before anything was written" |

**The test the inventory row asked for could not be written, and finding out why is the result.**
Row S01-5 named `TestAFailedPersistFailsTheAccept` — a driver for `AddCeremonyInvitation` failing
after the pin succeeded. Both doors go through the one `Vault.save()` and the pin runs first, so an
unwritable vault **always** fails at the pin: measured, the 500 names the pin and never the
invitation. That branch is correct code no test in this tree can enter without an injection seam
the vault does not have, and saying so is worth more than a test that pretends otherwise.

**What is reachable is the mirror image of the half-state the row described, and it was live.**
Every vault mutator writes `v.contents` and then saves, so a failed save leaves the change standing
in memory. The accept answered *"nothing was accepted"*, the convener stayed pinned for the life of
the process, and `POST /api/session/arm` against them returned **200** — the machine had accepted
the invitation and told its user it had not. A restart would then take it away again.

**And a second residue, in the panel P06 had just shipped.** `WriteMe` ran before either write, and
`ListStored` lists every well-named directory without requiring a record, so a failed accept left a
ghost row reading *"its folder may have been removed, or it was interrupted"* — blaming a removal
for a ceremony the same user had just been told was never accepted. The fix is an ordering: the
marker is written last, after both writes have succeeded.

**The prune is a compensation, not a rollback**, and its own save fails too. That is fine and is the
point: memory is the state the arm door reads, and memory is what it corrects. Rolling the *vault*
back on a save failure was considered and rejected — it would discard the user's in-memory work (a
freshly enrolled identity, settings) to fix a trust grant, trading a narrow bug for data loss.

**`accept-pins-nobody` staled and was re-recorded**, on context lines only: its hunk quoted the
`WriteMe` block that moved. The defect it expresses is unchanged.

`recorded` 274 → 276.

## /pending 363 and 366 — the egress budget, and the pill's sentence (v1.117.345)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-armed-pill-states-a-date-it-does-not-explain` — the old wording restored | `armedbound.test.mjs`, tier 2 | "the title states a date without saying what it bounds" |
| `the-armed-pill-loses-its-figure` — the date deleted, the sentence kept | the same file, tier 2 | "the title carries no date … the fix for the wording must not remove it" |

**366's second row is the failure the FIX could introduce**, which is why it is recorded beside the
first. The date on that pill is C05's and is the entire reason a five-minute manual bound and a
thirty-day ceremony bound are distinguishable; a wording fix that deleted it would trade one
ambiguity for the one it replaced. Both assertions are over PROSE and are worth exactly that: they
catch the wording being reverted or dropped, and cannot tell whether a reader understands it. That
ceiling is stated in the test file rather than dressed up.

**363 has no row, and the absence is argued rather than left.** Its assertion is a tier-4 namespace
run — ten minutes per replay — and the product-side defect the budget catches is the one
`delivery-arm-has-no-link-tier` already names. What is new is the WINDOW, not the defect. It was
probed by hand instead: with the allowance forced to 1 the run failed by name (*"decoy_document
emitted 6 packets off the link, over a budget of 2 for the 2 arm(s) it leaves waiting"*), and the
clean run reported `3 arm(s) waiting … 6 off-link packet(s), budget 12` with the run-wide zero
untouched.

**And a per-clause ASSERTION would have been a flake, which is the finding 363 actually produced.**
Four `--lan -n 4` runs split the same six packets `interrupted_hop`/`decoy_document` as **6/0, 0/6,
0/6, 0/6** — a hold started in one clause elapses in whichever clause is running thirty seconds
later. P08.S09's *"all six from `decoy_document`"* was an artifact of reading a cumulative counter at
clause boundaries; no single clause caused them. The budget is over the pair and the per-clause
counts print as diagnosis. That section is corrected in place above.

**Tier 2 had been RED for six slices and every one of them reported it green — the FOURTH instance
of the shape `jsdomtest.sh` documents three times in its own comment.** P06.S02 added
`ceremonypanel.test.mjs` and P06.S05 added `armprogress.test.mjs`, both on 2026-09-03, and
`Nib_expect_files` stayed at 26 against a directory of 28. So the harness exited 1 from v1.117.335
through .342 while `# fail 0` was true and printed above the failure. **It was found because this
sweep needed a 27th file and was told there were 29** — by a person needing the number, which is
luck and not a check. The literal is 29 and the comment carries the fourth instance.

`recorded` 276 → 278.

## /pending 355 — the delivery round stops when its caller does (v1.117.345)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-delivery-race-ignores-its-caller` — `raceWithRendezvous` back on `context.Background()` | `TestARoundStopsWhenTheRequestThatStartedItGoesAway`, tier 1 | "the round was still running 45 s after the context that started it was cancelled" |
| `the-round-walks-into-a-dead-leg` — the loop's ctx short-circuit removed | the same test, tier 1 | "It walked into the leg anyway — minting an invitation and entering a race whose result nobody will read" |

**The two rows fail differently and that is why there are two.** In one the context is alive when
the round starts and dies inside the first leg, so the loop's own guard cannot be what ends it —
that row is red on the CLOCK, at the test's 45 s ceiling against a 2 s green, and it is the only
shape that reaches the race. In the other the context is dead at the top of the loop, and the round
used to mint the party's invitation and enter a race it knew was over, reporting *"tried 0
address(es), none answered as the pinned peer: context canceled"* — a sentence about dialling, from
a round that never dialled. **Deleting the guard leaves the first case green**, which is the whole
argument for the second row.

**The policy is per-caller and deliberately asymmetric.** The delivery round passes the request's
context, because nobody is waiting and every party it misses is reached by the re-run. A ceremony
HOP keeps `context.Background()`: a closing browser tab must not abandon a hop the far party may
already have consented to and signed. The reasoning is at the parameter, not at either call site,
because the difference between them *is* that parameter. The item left this open as a product
judgment; it was taken on the item's own reasoning rather than parked, and it is one line to
reverse.

`recorded` 278 → 280.


## P06.S07 — the panel behind the lock, and the roster on the consent screen (v1.117.346)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-locked-screen-never-shows-its-ceremonies` — `applyStatus` stops filling the box | `lockedpanel.test.mjs`, tier 2 | "the ceremonies box is hidden on a locked machine that HAS a ceremony" |
| `the-locked-panel-sits-behind-the-modal` — the container moved back outside `#authOverlay` | `test/ui/lockedpanel.test.mjs`, tier 3 | "something else is on top of the locked ceremony panel at its own centre point" |
| `the-consent-screen-names-one-party` — the signer list truncated to the connected peer | `consentroster.test.mjs`, tier 2 | "the consent screen drew 1 signer row(s) for a document carrying three signatures" |
| `the-consent-screen-drops-an-invalid-signature` — the broken signature filtered out | the same file, tier 2 | "drew 2 signer row(s) for a document carrying three signatures" |

**The tier-3 row is the one that justifies its tier, and it is the shipped defect exactly.**
P06.S02 marked *"the panel renders roster, position and next action with the vault locked"* met.
`element.hidden === false` is true of a node under an `aria-modal` dialog, so a tier-2 assertion
passes over precisely the state that was wrong: the panel present, attached, and unreachable. The
assertion is `document.elementFromPoint` at the panel's own centre — what a user hits when they
click there — and the mutation moves the container back where it shipped.

**The locked state needed a second nib, because the vault has no lock route.** It unlocks once per
process and stays unlocked, and tier 3's shared server enrols a key at startup precisely so every
other file sees past the overlay. So `uirepro.sh` starts a second, never-enrolled process and
**refuses to run if its status says `ready`** — a locked-view file against an unlocked app passes
for the wrong reason, which is the fixture-shaped vacuous green this tier keeps producing.

**Clause 1's render shipped at v1.117.220 and nothing had ever driven it.** A named search over
`test/` and `build/` for `srvSigners|renderConsentSigners` returned **one** hit, and it was
`published.test.mjs` naming the function as the reader that lets `pending.signers` out of the
exclusions — a field with a reader and the reader with no driver. Writing the driver found a live
defect one function over: `loadPendingPreview`'s render loop had a `finally` and no `catch`, so a
page that would not render escaped as an unhandled rejection. The `getDocument` path above it
already ends in *"could not render the document"*; the render path ended in nothing, and the user
was left looking at a half-drawn preview on the screen where they decide whether to sign.

**And the commit gate refuted one of this slice's own lines, at five sites.** The deepdive wrote
*"every jsdom boot uses `state: 'ready'`"*. `firstrun.test.mjs` overrides it — to `setup` and
`key-missing` — and what that file asserts is the overlay's OWN content, never anything behind it.
The true statement is narrower and still decisive: nothing had rendered the ceremony PANEL locked.
Corrected in the plan, both test headers, the `applyStatus` comment and the red proof.

**Both browser tiers had been RED for six slices, and this slice found the second one.** Tier 2's
file count said 26 against 28 and tier 3's said 19 against 20 — `ceremonypanel.test.mjs` (P06.S02)
and `armprogress.test.mjs` (P06.S05), both added on 2026-09-03, neither literal bumped. So
v1.117.335 through .342 shipped with both harnesses exiting 1 while every slice reported them green,
because the verdict is in the exit status and what was read was the TAP totals, which were true.
Tier 2's own comment had recorded that shape three times; tier 3's had recorded it never, which is
what made it invisible there — **a lesson written down in the sibling harness is not a lesson this
one carries.**

`recorded` 280 → 284.

## P06.S08 — twelve outcomes, and the two that said the same thing (v1.117.347)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `abandoned-borrows-the-unknown-sentence` — the `abandoned` arm removed | `outcomes.test.mjs`, tier 2 | "\"a-state-from-a-newer-nib\" and \"abandoned\" both render as \"No further word\"" |
| `the-ended-list-hides-when-nothing-is-live` — the early return skips the ended list again | the same file, tier 2 | "setup: no ended row rendered for completed, so nothing is being compared" |
| `a-network-cause-folds-into-an-end-state` — one D19 summary renamed to an end-state word | `TestEveryD19OutcomeSaysItsOwnThing`, tier 1 | "the end-state word \"Ran out of time\" is also the D19 summary for \"published, and it still did not connect\"" |

**The third row is the criterion's own example of failure, reproduced.** *"A screen that folds
'they declined' into 'couldn't establish a connection' fails this."*

**The check had to move to Go, and that is the finding underneath it.** D28's end-state words are
rendered by `renderEndedCeremonies` in `web/app.js`; D19's summaries are built by `classifyD19`. A
jsdom test can compare five sentences it was handed, which is a fact about its own fixture — the
vacuous green wearing a distinctness assertion. The Go test drives the classifier for every cause
and reads the other side out of the file that owns it, so both halves are the product.

**The count was wrong twice and is now enumerated rather than asserted.** The criterion says eight
outcomes and *"D19's four network causes"*; the plan review of 2026-08-18 had already corrected D19
to five, and this criterion kept the stale number. This slice's first pin then said nine, and
driving `classifyD19` says **seven summaries across five causes** — `causePeerRecordUnusable` has
two (a record refused, and a record with no address yet) and `causeMappingDependent` has two (with
and without a directly reachable IPv6 endpoint). Plus five end-state words: twelve. A sixth cause
added tomorrow joins the set without anybody bumping a literal.

**Two live defects, both found by writing the driver rather than by reading.** `abandoned` had no
arm of its own, so *"this proceeding ended in silence"* and *"this receipt was written by a newer
Nib"* were the same sentence — different facts, and only one of them is about the ceremony. And
`renderCeremonyPanel` returned early on an empty live list, so the ended list never rendered: a
machine whose ONLY ceremonies were finished showed *"No signing ceremonies on this machine yet."*
and nothing else. **ADR-012 moves a closed-out ceremony rather than deleting it precisely so the
party's own signed contribution stays findable**, and the panel hid it in exactly the case that
argument was written for.

**And the scrape that reads those words was over-inclusive on its first cut** — an 800-byte window
swept up the comment above the ternary and found eight "words" where there are five. It passed,
because an over-inclusive scrape only makes the collision check stricter; a check that passes for
the wrong reason is what this whole file is about. Bounded at the statement and filtered to the
quoted strings that begin with a capital, it reads exactly five.

`recorded` 284 → 287.

## P06.S09 — the freeze's surface, the record's label, and the name on the tab (v1.117.348)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-manual-cosign-signs-a-ceremony-document` — the refusal removed from `buildCoSigned` | `TestTheManualCoSignRefusesADocumentInACeremony`, tier 1 | "the manual co-sign path signed a document that carries a ceremony record" |
| `the-ceremony-record-is-an-anonymous-attachment` — the flag never set | `TestTheCeremonyRecordIsLabelledInTheAttachmentsList`, tier 1 | "the ceremony record \"nib-ceremony.json\" is NOT marked" |
| `an-in-progress-copy-is-named-as-finished` — `arrivalDocName` ignores the ceremony again | `TestAnInProgressCopyIsNotNamedAsTheFinishedDocument`, tier 1 | "a hop of a live ceremony is named \"co-signed with Bob Landlord.pdf\"" |
| `a-refused-edit-says-nothing-about-the-ceremony` — `pageOp` back to its generic toast | `freezesurface.test.mjs`, tier 2 | "a refused edit said \"page operation failed\"" |
| `the-attachments-panel-does-not-label-the-record` — the label removed from the panel | the same file, tier 2 | "the ceremony record is listed as an anonymous embedded file" |

**The freeze was built and guarded, and nobody had asked whether it SAYS anything.** P07.S02a's
`TestEveryMutatingRouteReachesTheCeremonyFreeze` asserts the routing for the whole mutating
inventory — every route reaches the refusal. What no check asked is whether the refusal reaches the
user, and at `pageOp` it did not: `toast('page operation failed')` discarded a sentence that names
the ceremony and says where the document went. **A rule enforced at the server and swallowed at the
client is a rule the user cannot obey.** Five doors now pass the server's own words through
`errText`, which the file already had and half its call sites already used.

**`/pending 368`'s refusal is its own, and deliberately not folded into `ceremonyFreeze`.** That
guard is about mutating the document the server holds; an outbound co-sign mutates nothing — it
sends a signed copy — so stretching it would make one rule cover edits and sending both, and the
next reader would have to work out which half applied to them. Same footing, same sentence, its own
door: `buildCoSigned`, which both co-sign routes take, because a check at one of two doors is the
shape ADR-009 refuses.

**"Cannot be removed while the ceremony is live" is met by something stronger than the clause
says.** There is no attachment-removal route in the product — `add` and `extract` only — and the
path that does remove one, `POST /api/sanitize`, goes through `commitMutation` and is refused
outright. The clause is satisfied by the freeze rather than by a rule about attachments, and that is
recorded rather than dressed up as a new guard.

**And a latent tier-3 race surfaced, measured rather than guessed.** `ceremonypanel.test.mjs`
asserted `#cerPeerPick` visible immediately after the click that opens the form — but
`showCeremonyForm` calls `loadPeerPicker()` **without awaiting it**, so at that instant the div is
cleared and not yet filled. Six unrelated lines in `web/app.js` were enough to lose a race the
assertion had been winning: **2 runs red with the change against 3 green at the parent commit**, and
an instrumented run printed `{"html":"","w":167,"h":0,"display":"block","formHidden":false}` —
cleared, empty, still waiting. The product is right, and an un-awaited load is the correct shape for
a panel that must not block its own dialog; the test waits for the row now. **Bisected to the one
edit** by reverting `web/app.js` to HEAD and re-applying the label alone, rather than by reading the
diff and picking a suspect.

`recorded` 287 → 292.


## /pending 252 — the consent view stops publishing what nothing reads (v1.117.350)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `consent-view-republishes-an-unread-peer-field` — the `Valid bool` field, json-tagged `valid`, back on `pendingView` | `TestTheConsentViewPublishesNoUnreadPeerFields`, tier 1 | "the consent view publishes 'valid' again: {"signer":"Alice",…,"valid":false,…}" |

**The row exists because neither reader scan can catch this one.** Both scans match a published
field against a bare property name in `web/app.js`. `.valid` is satisfied there by
`renderConsentSigners`'s `s.valid` — a `pendingSigner`, a different shape — and `acceptedPeer` by
`augmentSigDetails`'s `a.acceptedPeer`, an `attestationView`. `published.test.mjs` had both fields
parked in `COINCIDENTAL` for exactly that reason; `observables_test.go` has no `pendingView` entry
at all and was laundering them silently. So the two fields were **deleted** rather than parked, and
this guard is what makes the deletion falsifiable: it asserts over the marshalled JSON, because the
property is about what crosses the wire.

**The park that was asked for is refused by the scan itself, and that was measured rather than
argued.** `/pending 252` asked for `pendingView.valid` to go into `UNREAD_KNOWN`; adding it fails
`published.test.mjs` by name — *"these fields are parked in BOTH UNREAD_KNOWN and COINCIDENTAL …
They say different things … and a field cannot be both."* The item's remedy was written at P05's
close, before the coincidence door existed.

**One existing row was re-recorded in the same commit.** `consent-screen-names-only-the-caller`
carried `Reason: peer.Reason, Valid: peer.Valid,` as a context line — the only one of 293 rows that
did (`grep -ln "Valid: peer.Valid\|AcceptedPeer: peer.AcceptedPeer" test/redproofs/*.patch`). Note
for the next deletion: **`redproof.sh` replays against HEAD**, so a patch staled by an uncommitted
change still reports green; the check that catches it before the commit is
`git apply --check <patch>` against the working tree.

`recorded` 292 → 293.


## /pending 353 — the delivery round gets a convener, and a surviving mutation (v1.117.351)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-listing-echoes-the-convener-from-the-marker` — `ReadStored` sets `Convener = Me` instead of reading `Record.Convener` | `TestTheListingNamesWhoConvenedIt`, tier 1 | "a ceremony this machine did not convene reports no convener at all" |
| `delivery-skipped-folds-into-one-meaning` — `renderDeliveryOutcomes` branches on `skipped` alone | `ceremonydeliver.test.mjs`, tier 2 | "the party that ENDED the proceeding is reported as though they simply have the document" |
| `delivery-control-matches-two-unknowns` — the gate compares `(c.me \|\| '')` to `(c.convener \|\| '')` | `ceremonydeliver.test.mjs`, tier 2 | "a ceremony that knows NEITHER its position nor its convener offers the delivery round" |
| `delivery-control-renders-behind-the-lock` — the `mayAct` gate dropped | `lockedpanel.test.mjs`, tier 2 | "the delivery control renders behind the lock… the button can only produce a 401" |

**The third row is here because it SURVIVED first, and that is the whole value of the pass.** The
fixture it was aimed at dropped only `me`, leaving `convener` known — so `'' === convener` was false
for the wrong reason and the mutation passed. The assertion's *message* named the `'' === ''` bug;
its *predicate* never reached it, which is the message-versus-predicate gap nothing in the toolchain
compares. A fifth ceremony knowing neither marker is the fix, and the row is the proof it now bites.

**A fifth and sixth mutation were proven red and not recorded**: dropping the `ended` gate, and
rendering `skipped` without its reason. Both fail the same two tests above for the same reasons, and
a row that duplicates another's diagnosis is a second expression of one check.

**One existing row was staled by this change and re-recorded in the same commit.**
`the-locked-screen-never-shows-its-ceremonies` carries the locked-panel call as context, and that
line gained an argument. **`TestEveryRedProofStillApplies` caught it before the commit** — which is
the difference between this and v1.117.350, where the same class of staleness had to be found by
reading, because `redproof.sh` replays against HEAD and the change was not yet committed.

`recorded` 293 → 297.


## /pending 23 — the discovery counters get a surface that is not a terminal (v1.117.352)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-verdict-blames-the-firewall-first` — `Stats.Verdict()` tests `Own == 0` before `Sent == 0` | `TestTheVerdictSeparatesTheThreeWaysOfFindingNothing`, tier 1 | "Verdict() = 2, want 1" for a machine that sent nothing |
| `network-test-rebuilds-the-sentence` — the client writes its own prose instead of rendering `summary` | `networktest.test.mjs`, tier 2 | "the server's own sentence is not rendered" |
| `nobody-else-reads-as-success` — only the two hard failures are styled as warnings | `networktest.test.mjs`, tier 2 | "'nobody else is here' is styled as success" |

**The ordering row is the one worth reading.** A machine that sent nothing also heard nothing of
its own, so `Own == 0` is true there too — testing it first tells a user with no working network
connection that *a firewall is dropping their multicast*. The two remedies are opposite, and the
wrong one sends them into firewall settings for a cable that is not plugged in. The switch has
looked like an arbitrary order since `nib discover` was written; it is a rule, and now it has a row.

`recorded` 297 → 300.


## /pending 369 — the re-race gets a ceiling, and the second arm nobody had named (v1.117.353)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-rerace-backoff-has-no-ceiling` — the doubling is uncapped | `TestTheReraceIsPacedAndBounded`, tier 1 | "after eleven attempts the wait is 3.2s, want the ceiling 2s" |
| `the-rerace-wait-outlives-its-window` — the delay is not clamped to the time left | `TestTheReraceStopsAtItsDeadlineAndNeverSleepsPastIt`, tier 1 | "the wait is 2s against a window with 10ms left — it would wake after the arm it is pacing had already ended" |
| `the-paced-arm-ignores-its-cancel` — `sleepOrDone` waits the timer unconditionally | `TestPacingIsAbandonedTheMomentTheArmIsCancelled`, tier 1 | "a cancelled arm completed its wait" |
| `the-post-signing-arm-retries-unpaced` — the promote retry keeps its bare `continue` | `TestBothRetryArmsRouteThroughTheReraceDoor`, tier 1 | "runCeremonyReceive calls reraceWait 1 time(s), want 2" |

**The fourth row is the one the item could not have asked for.** `/pending 369` named a single
unbounded `continue`; there were two in the same loop, and the one it missed had no deadline test of
its own at all. The guard therefore asserts **routing through the door** rather than either site's
numbers (ADR-009) — a guard written against the site the item named would have been green over the
site it did not.

**A fifth mutation was rejected rather than recorded**: deleting the post-signing door outright
leaves `promotes` unused and the package does not compile, and a patch that fails to build is not a
red proof — `redproof.sh` names that as its own failure. Re-cut to keep the counter and drop only
the pacing, which is the defect the row actually claims.

**Why there is no rate measurement here.** The item's blocker was that nothing had measured how fast
the loop spins, and the harness it wanted needs a counterpart that completes the p2p handshake and
drops it repeatedly. The ceiling makes the question moot: once warmed the arm cannot re-enter more
often than `reraceCap`, whatever the peer does. The unmeasured claim is now bounded rather than
outstanding.

`recorded` 300 → 304.


## /pending 370 — a round in flight becomes observable (v1.117.354)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-delivery-leg-outlives-its-round` — the closure `beginLeg` returns does not clear | `TestTheRoundReportsTheLegItIsOn`, tier 1 | "the leg survives the round that published it" |
| `the-round-watcher-shows-only-its-index` — elapsed and its ceiling dropped from the sentence | `ceremonydeliver.test.mjs`, tier 2 | "the elapsed time and its ceiling are not shown together" |
| `the-round-watcher-never-stops` — the poll's stop leaves the `finally` | `ceremonydeliver.test.mjs`, tier 2 | "the watcher kept polling after the round returned (6 more asks)" |

**The second row is the design, not a detail.** Inside one stalled leg the *index* does not move —
a party who is not listening holds it for the whole 300 s connect deadline — so a surface reporting
only "2 of 4" is silent for precisely the minutes the convener spends wondering whether the round
has hung. The number that ticks is elapsed, and it means something only against a stated ceiling.

**The harness could not express a slow route until this item, and that is why the mutation was
possible to write.** `boot.mjs` did not `await` a route handler, so an async one was
`JSON.stringify`'d as `{}` — silently, since the call still resolved 200. A progress surface can
only be driven against a request held open, so the harness gained one line and every existing route
is unaffected (awaiting a non-promise is a no-op).

**A fourth row, and it is a SURVIVOR.** `the-leg-is-published-after-the-dial` — moving `beginLeg`
to after `deliverToParty` — compiled and went green on its first attempt. The jsdom test stubs the
progress route with a canned answer, so it never exercises the server's ordering, and the unit test
drives `beginLeg` directly. A leg published after its dial names each party only once it has stopped
being the one the convener is waiting on: a progress surface reporting exclusively the past.
`TestTheLegIsPublishedBeforeItIsAttempted` is the guard the survivor earned, structural for the
reason `rearm_test.go` guards this same class structurally.

`recorded` 304 → 308.


## ADR-020 — a card header toggles, and its label names the action (v1.123.1)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `panel-card-only-ever-opens` — the panel cards lose their close branch | `tablist.test.mjs`, tier 2 | "these card headers stayed open when their own header was clicked a second time: Arrange Pages, Jump to Section, …" |
| `group-card-only-ever-opens` — `openCard` loses its close branch | `tablist.test.mjs`, tier 2 | the same sentence, naming all thirteen command groups |
| `showpanel-toggles-instead-of-showing` — `showPanel` becomes a bare `.click()` | `tablist.test.mjs`, tier 2 | "entering a mode that is already showing its landing panel CLOSED it" |
| `mode-entry-bypasses-the-show-door` — `syncSidebarForMode` clicks the header itself | `tablist.test.mjs`, tier 2 | the same sentence, reached through the second site |

**The first two rows are one guard read twice, deliberately.** The defect was that ONE of the
sidebar's two kinds of card toggled: group cards had the close branch, panel cards did not, and half
the pills answered a second click by doing nothing. A guard that walked only the working kind would
have been green through the whole of it — so the pair is what says it walks both, and the count
assertion in the test names the two kinds separately for the same reason.

**The third row was a SURVIVOR before it was a row.** With the toggle guard written and green,
deleting `showPanel`'s is-it-already-open guard left all 188 tier-2 tests passing. That is a proven
hole rather than a hypothetical one: the door's own property — *show*, never *toggle* — had no
coverage, and with the header now a real toggle a bare click closes the panel a mode is landing on.
The re-entry test was written against the survivor, and the fourth row then asks the ADR-009
question the third does not: whether a **second site** can reintroduce it by going around the door.

**What tier 2 cannot see here, and it is the whole visual claim.** jsdom has no layout, so these
rows read `.active` and `aria-expanded`. A card whose state flips while CSS keeps its body on screen
would be green in every one of them. The rendering was measured in Chromium instead — every pill in
all five modes, opened and closed, plus `scrollWidth` against `clientWidth` for the longer labels —
and that measurement is recorded in ADR-020, not here.

`recorded` 308 → 312.


## The sidebar pills stack flush and every one is rounded (v1.123.2)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `sidebar-cards-inherit-the-toolbar-gap` — `#commands .tbtab` back to `gap: 10px` | `responsive.test.mjs`, tier 3 | "these sidebar cards do not touch their neighbour" |
| `panel-pills-keep-the-tab-strips-square-corners` — `.sbhead`'s radius deleted | `responsive.test.mjs`, tier 3 | "these sidebar cards have square corners: file: Arrange Pages, …" |

**Both rows are tier 3 because neither can be seen anywhere else.** A gap between two cards and a
resolved `border-radius` are computed style over real layout; jsdom reports `0×0` for every rect at
every viewport, so a tier-2 copy would pass at any value — the vacuous green arriving through the
wrong tier, which this file's own header warns about.

**The first is the fourth instance of one class**, and ADR-018 records the other three: a rule
written for the horizontal toolbar travelling into the sidebar with the panes ADR-017 moves.
`.tbtab`'s gap separates groups sitting side by side in the bar; stacked as cards it became a 10px
band of `--mantle` between every pill. Nothing functional failed under it for four versions — every
card opened, closed and gated by mode — which is why only a screenshot found it.

**The second row's failure names only the PANEL cards, and that is the shape of the bug.** Group
heads carry no `.tab` class and took the button default of 6px; panel heads kept `.tab` when they
became headers at ADR-018, and `.tab { border-radius: 0 }` — written for a tab strip the sidebar no
longer is — beat it. Two kinds of card in one column, one rounded and one square.

`recorded` 312 → 314.


## Ctrl+Z reaches the document again (v1.123.3)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `undo-yields-to-an-empty-field` — the guard back to `isTypingTarget` | `lifecycle.test.mjs`, tier 3 | "Ctrl+Z did nothing to a note that was just placed" |
| `a-typed-field-loses-its-own-undo` — `ownsUndo` yields to no field at all | `lifecycle.test.mjs`, tier 3 | "Ctrl+Z removed a note the user had typed into" |

**The history was never missing, which is what made this hard to see from the outside.** Measured
before any change: three rotations then three Ctrl+Z, back to the starting aspect exactly; and a
single rotation undone by the same keystroke. What was broken was OWNERSHIP — placing a note
focuses its own empty `textarea.note-text`, the handler yielded to any typing target, and a field
with an empty native stack swallowed the keystroke and did nothing with it. The Undo button stayed
enabled throughout, so no surface said the shortcut had been taken.

**The two rows are the two directions of one rule**, and the second is why "is the field empty" was
not enough: type into a note, select all, delete, Ctrl+Z — the field is empty and its native undo
is exactly what is wanted. So a field is marked the first time it receives input and keeps the
keystroke from then on, and the second row is what stops that being simplified back.

**`view.activeTool` was deliberately left alone.** pdf.js's editor manager owns undo for
FreeText/Ink/Highlight and the handler still yields to it whole. A narrower rule was considered —
yield only for events inside `.annotationEditorLayer` — and NOT written, because no synthetic
pointer sequence in this harness could produce an ink stroke to test it against, and narrowing a
guard on an argument is what this ledger exists to stop.

`recorded` 314 → 316.


## ADR-021 — two flavours, and a retired one still renders (v1.123.4)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-retired-flavour-reaches-the-dom` — `applyAppearance` stops normalising | `themefallback.test.mjs`, tier 2 | "a vault holding \"frappe\" left data-appearance=\"frappe\" on <html>" |

**The row exists because the defect has no symptom.** With the flavour's palette deleted, an
un-normalised `frappe` renders as Mocha anyway — the stylesheet finds no matching block and falls
through to `:root`. The pixels are right, by luck, under an attribute naming a theme nothing
defines; the cost lands on whoever next writes a rule keyed on `data-appearance`, or reads it.

**What is NOT guarded, stated rather than implied:** that a normalised dark actually paints Mocha.
That is computed style over a real stylesheet, which jsdom does not have. Both themes were checked
by eye in Chromium when the pills were made flush, and `responsive.test.mjs` is where colour that
must paint gets read.

`recorded` 316 → 317.


## The reload icon — start over, from the file (v1.123.5)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-reload-icon-does-not-ask` — `reloadDiscarding` stops confirming | `diskchanged.test.mjs`, tier 3 | "the reload icon threw away unsaved work without asking" |
| `a-reload-leaves-the-document-dirty` — `reloadFromDisk` stops clearing `dirty` | `diskchanged.test.mjs`, tier 3 | "closing after a reload prompted about unsaved work" |

**Nothing new was built for the reload itself.** `reloadFromDisk` has existed since /pending 333 —
in place, under the same document id — and the stale-file banner's Reload button already wrapped it
in a confirm. The icon is a second caller of one door (`reloadDiscarding`), which is why the first
patch removes the confirm from BOTH buttons with a single edit: that is ADR-009 working rather than
a second defect.

**The second row is the half with no visible symptom.** Every arrival through
`setDocumentFromServer` marks the document dirty, which is right for the twenty operations that
reach that sink and wrong for a reload — the bytes now match the file. Left unfixed, the document
renders correctly and the failure appears only at close, as a prompt about work that no longer
exists. It is asserted through the close for exactly that reason.

**Two things this test found about the harness rather than the app**, both recorded because each
cost a run: re-opening a path Nib already holds is not a fresh open (it is reported as the same
file in another tab, so the `has-doc` wait never fires), and a poll reading
`.viewerContainer .page` must be null-guarded — a rotate tears the pages down and rebuilds them,
so the predicate runs across a window where the element does not exist and throws inside the poll.

`recorded` 317 → 319.


## ADR-022 — the bar holds what you reach for continuously (v1.124.0)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-lifecycle-creeps-back-into-the-bar` — Close all moved from the strip's row back to `.tbfixed` (the Close Document card it moved until ADR-103 is gone) | `toolbargroups.test.mjs`, tier 2 | "these once-per-document controls are back in the fixed bar: closeAllBtn" |

**One row, because the decay has one shape.** Every control that comes back to the bar arrives as a
one-line-looking diff with a locally reasonable argument behind it ("Close is important"), and each
one costs a toolbar row at every width — ADR-017 measured a pane put back in the bar at 34.8% of
the viewport at 800px against a 33% ceiling. The guard reads the DOM rather than a list of labels,
because the control that comes back will be whichever one somebody argues for.

**The paired assertion is the other direction and is not the same claim**: a bar emptied of
everything would satisfy the first one. Save, page, zoom and find are asserted to have STAYED,
because putting a control used repeatedly behind a card charges a click for every use.

**What tier 2 cannot see here:** the row count itself, which is the whole point of the change.
jsdom has no layout. Measured in Chromium instead — three rows to one, chrome 9.1% of a 1400×900
viewport — and `responsive.test.mjs` owns the standing 33% ceiling.

`recorded` 319 → 320.


## ADR-023 — one undo order for one document (v1.124.1)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `undo-drains-one-stack-then-the-server` — `undoAny` back to overlay-then-server | `lifecycle.test.mjs`, tier 3 | "the second Ctrl+Z did not reach the DRAWING" |
| `the-undo-button-cannot-see-drawings` — the button counts only nib's stack | **RETIRED** — the control left the toolbar; see the note below | (no replayable proof, and none is possible) |

**Two rows because there were two failures, and the second is why the first looked like something
else.** The routing decided whether the keystroke reached the change; the button decided whether
anything on screen admitted the change was undoable. With both wrong, the symptom reads as "there
is no history" rather than as "the history is not being walked" — which is how it was reported and
is not what it was.

**What is NOT exercised, and it is named in the ADR too:** a real ink stroke. No synthetic pointer
sequence in this harness produces one — attempted as a Playwright drag and as hand-dispatched
`PointerEvent`s, with the editor layer confirmed topmost and accepting pointer events. The test
uses a FreeText annotation, which enters the same manager through the same `addCommands` door. The
ordering is what these rows are about and it is fully driven; ink's own path to that door is not.

`recorded` 320 → 322.


## ADR-024 — two sections, and a bar that names the document (v1.125.0)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-title-stops-following-the-save-flag` — `setDirty` stops repainting | `lifecycle.test.mjs`, tier 3 | "a freshly opened document reads as having unsaved changes" |
| `the-pages-tab-opens-onto-nothing` — every panel goes to Functions | `toolbargroups.test.mjs`, tier 2 | "the thumbnail panel is not inside the Pages section" |

**The first row's failure is not the one you would predict.** Removing the repaint does not make the
dot go stale after an edit — it makes a **freshly opened** document read "Unsaved changes", because
the universal document sink marks every arrival dirty and `installOpened` corrects it a line later.
That is what the one-door `setDirty` exists for, and it is why the row's EXPECT token is about the
open rather than about the edit.

**One row was RETIRED in this change**, and the row itself now says so — it said it only here until
2026-09-16, which was enough for a reader of this paragraph and not for a reader of the table, and
`/pending 538` was filed against the table (see the note at the end of this section). It is recorded
rather than quietly dropped:
`the-undo-button-cannot-see-drawings` asserted that the Undo button reflected pdf.js's editor
stack. The button left the toolbar, so the row asserted a control the product no longer has — a row
that cannot fail is worse than no row. What it protected is now unprotected by anything, because
there is no surface reporting undoability at all; that cost is named in ADR-024.

`recorded` 322 → 321 (retirement) → 323.

**A postscript, because this row cost a second item.** `/pending 538` was filed in 2026-09-16's
red-proof work as *"one ledger row records a defect no patch was ever captured for"*, proposing a
tier-3 patch that disables the Undo button's awareness of drawings. **There is no such patch to
write**: the button does not exist — a named search for `undoBtn` finds nothing in `web/index.html`
and only a comment in `web/app.js` recording that `if (els.undoBtn)` was "permanently false". The
answer was three lines below the row, in the paragraph above. The row is now marked RETIRED in its
own cell so the table carries what the prose did, and the guard needs no exemption for it.


## The version pill keeps naming the version you are running (v1.125.1)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-pill-stops-naming-the-installed-version` — the pill relabels to `Update to v<latest> ↓` | `updatepill.test.mjs`, tier 2 | "It must still name the version you are RUNNING" |

**The pill had no coverage at all before this** — three states (unknown, latest, update available),
each with its own colour and label, and nothing asserted any of them. The new file drives all three
through the real `/api/update/check` round trip and the real click handler.

**Red is asserted as the ABSENCE of the three status classes**, not as the presence of a "red" one,
because the base is red and a class that does not exist would satisfy a presence check silently.

**What tier 2 cannot see:** that red is red, and that the label is legible on it. The palette is
scanned from source in `theme.test.mjs`; rendered contrast on this pill is not asserted anywhere.

`recorded` 323 → 324.


## An icon button that showed no icon (v1.125.2)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `an-icon-button-shows-no-icon` — `.tbicon svg` loses its size | `responsive.test.mjs`, tier 3 | "these toolbar buttons carry an `<svg>` that renders at no usable size: findToggle (0x0), reloadBtn (0x0)" |

**This one shipped, and the interesting part is how it got past everything.** `.tbicon` was invented
for the reload button in v1.125.0's predecessor and never given a rule; the `<svg>` inside had no
width or height and rendered at 0x0. Every structural check passed — the element IS in the DOM —
and jsdom has no layout to measure it with. The sibling `.tbtoggle` has carried
`svg { width; height; display }` all along, which is why the sidebar toggle looked fine beside two
blank gaps.

**It was reported by Dan, not caught here**, and it had been LOOKED at: a screenshot in this
session showed the bar with both icons missing and the missing icons were called "subtle" rather
than measured. The measurement takes one `getBoundingClientRect` and settles it — 0x0.

The guard is written over every icon-carrying button in the toolbar rather than the two that broke,
because the next one will be a third.

`recorded` 324 → 325.


## An expanded card sits under its own header (v1.125.4)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `an-unfolded-card-lands-at-the-end-of-the-pane` — `moveCommandsHome` restores groups before ⋯ More | `responsive.test.mjs`, tier 3 | "the open card's content starts 245px below its own header rather than directly under it" |
| `a-tall-card-clips-its-own-items` — the body back to `max-height: 60vh; overflow-y: auto` | `responsive.test.mjs`, tier 3 | "the last item of the open card cannot be brought into view" |

**The first row is the reported defect and it needed a state, not a click.** Collapsing the sidebar
folds the mode's cards into ⋯ More (ADR-017); reopening restored each group with
`insertBefore(g, more)` — in front of the ⋯ More wrapper, which sits after every header — so all
the card bodies bunched below all the pills. Opening and closing cards never moves anything, which
is why an afternoon of clicking pills could not reproduce it and the guard had to drive a collapse.

**The second row is a defect the first fix would otherwise have left behind**, and it is a lesson
about observables. A flex column with a capped height CLIPS its children without establishing any
scroll extent: measured at 420px, `clientHeight` 223 against 505px of items and `scrollHeight` also
223. The items past the cap were unreachable and every DOM property said the box was merely full.

**Two cheaper checks were written and both survived the mutation** before the third caught it:
`scrollHeight > clientHeight` (lies, above) and the last item's own bounding rect (a clipped
element still has a position, and scrolling the pane moves that position into the pane's box while
the item stays invisible). Hit-testing the item's centre is what accounts for the clip.

**And a design was tried and reverted between them**: making the body claim the leftover height so
headers stayed pinned. Nested in two flex containers it clipped rather than scrolled — 146px of
box against 505px of children, `scrollTop` refusing to move. One scroller, and the pane is it.

`recorded` 325 → 327.


## ADR-025 — Settings as a mode, and one-hue cards (v1.126.0)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-hue-ladder-goes-past-its-measured-tint` — the darkest rung pushed to 1.6x | `theme.test.mjs`, tier 2 | "past the level every contrast figure in this file was computed at" |
| `a-chosen-hue-never-reaches-the-cards` — the paint rule deleted | `cardhue.test.mjs`, tier 3 | "picking a hue changed nothing on screen" |

**The second row is the shape this feature fails in.** Delete the one rule that paints a card from
the chosen hue and every other part still reports success: the picker stores the choice, the vault
returns it, `<html>` carries `data-cardhue`, the radio comes back checked after a reload — and the
sidebar keeps its old colours. Only the rendered colour can tell, which is why the row is tier 3;
`color-mix()` over a per-theme token is the browser's arithmetic and no source scan reaches it.

**One thing the tier-3 test found about itself.** Its setup asserted "the sidebar shows five or
more distinct card colours" to establish the rotation — and a single-hue LADDER also has six
distinct shades, so a server whose vault already held a hue passed that check and then failed the
real assertion for an unrelated reason. It now asserts the cards do not all lean the same channel,
which is what actually distinguishes a rotation from a ladder.

`recorded` 327 → 329.


## ADR-027 — the sign checklist (v1.127.0)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-sign-checklist-stops-reading-live-state` — the render leaves the funnel | `signsteps.test.mjs`, tier 3 | "a document is open and the checklist still shows that step as outstanding" |
| `a-sign-step-claims-a-tick-nothing-observes` — an untracked step declares `done: () => true` | `toolbargroups.test.mjs`, tier 2 | "a tick that nothing observes" |

**The first still LOOKS right**, which is why it needs a row: the rows render, the required badges
render, and the ticks drawn at boot are correct *for boot*. It goes wrong only as you work — you
open a document and the list still says you have not. Decoration that looks like state.

**The second is the failure this feature is permanently one edit away from.** Every untracked row
is a dash somebody will eventually want to be a tick; the tick is trivial to write and impossible
to notice, because it is green from the first render and always wrong. The guard reads the
declaration and refuses `done: () => true`.

**What neither can see:** whether the seven real probes are probing the right thing. `isSigned()`
and a stamp count are read from live state, so a probe wired to the wrong signal would tick at the
wrong moment and both rows would still pass. The tier-3 test pins two of them by driving the actual
change; the other five are asserted only to be observable, not to be correct.

`recorded` 329 → 331.


## A tick that was nearly right (v1.127.1)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `any-stamp-counts-as-a-signature` — the probe counts every `.ovl-stamp` | `signsteps.test.mjs`, tier 3 | "stamping a DATE ticked \"Place your signature or initials\"" |

**This one shipped, one release after the checklist was added, and it is the shape the whole
feature fails in.** Not a missing tick or a broken render — a probe that is NEARLY right. `.ovl-stamp`
covers the quick stamps as well as library marks, so stamping today's date reported the signature
step as done. The row is green, the list looks complete, and the single question it exists to
answer — what is left before I sign — is answered wrongly.

**The previous release's own ledger entry predicted it in general terms** and did not catch it:
"neither red proof can tell whether the seven real probes are wired to the RIGHT signal… five are
asserted to be observable, not to be correct." This was one of the five. Naming a gap is not
closing it.

A signature or initials comes from the Library and carries `/api/images/<id>` in its src; a quick
stamp is a `data:` URL built on the spot. Only a rendered overlay shows the difference, which is
why the row is tier 3.

`recorded` 331 → 332.


## Four asks in one release (v1.128.0)

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-step-cannot-be-ticked-by-hand` — the checklist markers stop responding | `signsteps.test.mjs`, tier 3 | "an optional step cannot be checked off at all" |
| `the-checkbox-tool-places-nothing` — the placement call is dead | `stamplace.test.mjs`, tier 3 | "placed 0 checkboxes, not one" |
| `the-swatches-drop-black-and-white` — the swatches fall back to the MRU alone | `stamplace.test.mjs`, tier 3 | "no black" |

**The manual tick is what makes the list finishable.** Eight of the fifteen steps are untracked by
design — Nib cannot know whether you ran a hidden-content scan or emailed the file — so without a
hand tick those rows are permanent dashes and the checklist can never read as done. The tick is
recorded as the USER's claim (`data-by="hand"`), because her judgement and Nib's observation are
different kinds of evidence and the list is worth less if they look identical.

**The checkbox tool is thin on purpose**, so there is exactly one thing to guard: `makeField('check', …)`
is the widget Detect already produces, and `pdfops/form.go` already writes `"check"` into the
AcroForm. The tool adds the placement and nothing else, so the proof is that a click lands one.

**The third row cost a rewrite of its own test.** It was first recorded against a `waitForFunction`,
which fails as a bare `TimeoutError` and prints no sentence of its own — so the only token available
to match was the test's NAME, and a name appears in the output whether it passed or failed. That is
the "red for the wrong reason" hazard `redproof.sh` was built to close, arrived at from the test
side. The wait is an assertion with a message now.

`recorded` 332 → 335.

## Accepting arms the listener (v1.128.6–.7)

P02.S02 of the ceremony wizard, D14. A signer who accepted and never armed was, from the convener's
side, exactly a signer who ignored the invitation. Measured against the tree before the slice: a
successful accept left `/api/session/status` answering `{armed: false}`.

| Row | Reader | Token |
|---|---|---|
| `accepting-an-invitation-arms-nothing` — the accept tail no longer sweeps | `TestAcceptingArmsTheListenerAndOnlyInARealNibProcess`, tier 1 | "left this machine unarmed after" |
| `a-harness-opens-a-socket-on-accepting` — the process gate is removed | the same test's second case | "opened a listener on a Server that never" |
| `the-hop-arm-ignores-the-records-deadline` — the window reads nothing | `TestTheHopArmsWindow…`, tier 1 | "with the record on disk the hop window is" |
| `a-waiting-party-is-disarmed-in-minutes` — the no-record fallback floors short | the same test's setup assertion | "with no record on disk the hop window is" |
| `the-sweep-drops-the-convener-rule` — the topology comparison goes | `TestTheHopSweepLeavesTheConvenerAlone`, tier 1 | "no longer compares this machine against the invitation's convener" |
| `a-taken-session-slot-reads-as-a-bad-request` — the 409 arm leaves the switch | `TestASecondCeremonyArmIsRefusedAsAConflict`, tier 1 | "a second ceremony arm returned" |

**The fifth row is here because the fifth mutation overturned the claim it was testing**, and it did
so in two stages that are each worth keeping.

*The first red was a build failure.* Deleting the convener branch left `strings` and `me` unused, so
the package did not compile — and a hand-run `grep FAIL` scored that as a pass. `redproof.sh`
refuses it in as many words: *"A non-zero exit alone is also what a DELETED or uncompilable check
produces."* This is the same shape as trusting a wrapper's exit code, arrived at from the mutation
side rather than the harness side.

*With a compiling mutation the check came back green — twice.* First because the sweep's
`pinnedLabel` check refused before the convener branch could matter (a machine does not pin itself),
so the test had been vacuous from the moment it was written. Pinning self removed that guard and it
came back green **again**: `ceremonyFor` reaches `hopBetween`, which refuses `a == b` with *"was
given as both ends"* — under D22's hub the convener's only possible counterparty is itself.

So the branch is **defence in depth and nothing can make it the deciding refusal.** It is kept, for
two reasons that are not "it might fire": it refuses on a fact the loop already holds, ahead of a
hex decode, a vault read and a ceremony construction; and it states the topology rather than
inheriting it from a side effect three calls down. What changed is that the code comment, the test
header and this row all say so, and the row is named for what it actually catches — a rule going
silently missing while every behavioural assertion stays green.

**Four older rows were re-recorded in the same pass**, all four staled by this session's own
commits: `quic-arm-window-is-the-manual-bound` (today's `armWindowFor` change) and three staled by
`cc40851`, which shipped without the root package being run —
`consent-view-republishes-an-unread-peer-field`, `the-consent-screen-drops-an-invalid-signature`
and `the-consent-screen-names-one-party`. Two of the four were first re-recorded with a bare
`git diff`, which swept the whole uncommitted slice into the patch and produced a four-hunk "defect";
they are targeted hunks now. All four replay red.

`recorded` 335 → 341.

## The signer sees where their signature lands (v1.128.8)

P02.S03 of the ceremony wizard, D3 and D15. The consent screen already showed the peer, the recital,
the roster and every page of the received document; what it never showed was the block. Both ends
said so at the line — `handleSessionQuote` answers with `p2p.NominalBlockRect()`, *"a size template,
not a placement"*, and app.js consumed only its width and height.

| Row | Reader | Token |
|---|---|---|
| `the-consent-view-drops-the-signers-block` — the rule reaches nobody | `TestTheConsentViewSendsTheBlock`, tier 1 | "no longer carries the signer's own block" |
| `the-consent-block-is-the-nominal-size-template` — the placeholder is sent as a placement | `TestTheBlockShownIsTheBlockStamped`, tier 1 | "and the signature is stamped at page" |
| `an-uncomputable-block-is-sent-as-zeroes` — absence rendered as a location | `TestAnUncomputableBlockLeaves…`, tier 1 | "is a LOCATION" |
| `the-block-outline-is-not-flipped` — PDF points read as CSS pixels | `consentblock.test.mjs`, tier 2 | "which is the upper half" |
| `the-block-outline-is-positioned-against-the-column` — the box slides off on scroll | the same file | "the block was drawn on the wrong page" |
| `the-block-outline-ignores-the-preview-scale` — drawn at scale 1 | the same file | "the block's top is" |
| `the-block-outline-lands-on-every-page` — the page match dropped | the same file | "the block was drawn on the wrong page" |

**The fourth row is why this slice has a tier-2 test at all.** A PDF rect measures from the bottom
left and a canvas from the top left. Dropping the flip does not throw, does not fail a Go test, and
produces a box of exactly the right SIZE — in the wrong half of the page, on the screen where a
signer is being told where their signature goes. The Go rows prove the numbers are the ones that
will be stamped; nothing at tier 1 can see what those numbers become on screen.

**The last row was GREEN when first probed, and the fixture was the reason.** The test used a
one-page document with the block on page 1, so `block.page === i` was always true and removing it
changed nothing — the file stayed green against a branch it could not reach. Two pages with the
block on page 2 now. This is the same class as P02.S02's M5 one release earlier, and it is worth
naming as a class: **an assertion that cannot reach the branch it names reads exactly like one that
passes**, and only a mutation tells them apart.

**`published.test.mjs` refused the change until the new shape declared its readers**, which is that
guard doing precisely the job it was written for — `pendingBlock` was neither in `PUBLISHED` nor in
`EXCLUDED`, and the failure names `historyEvicted` as the field that shipped read by nothing.

**The tier-2 stub gained an opt-in `renders: true`**, exactly as its existing `fail: true` is
opt-in. Its pages have always had `render()` reject, which is what makes its documented "exactly one
`.thumbwrap` lands" measurement true; the consent preview's failure path replaces the whole column
with *"could not render the document"*, so geometry appended before the await is wiped before a test
can read it. It does not pretend jsdom can draw — nothing is painted and no pixel is readable; what
it buys is the code after the await running.

`recorded` 341 → 348.

## A party can leave a ceremony (v1.128.10)

P05.S01, D17, decided with Dan via `/discuss` from `/pending 378`. Since D14 accepting an invitation
ARMS and the arm is renewed at every unlock, so the only lever a party had was quitting Nib — and
quitting is a pause, not a decision.

| Row | Reader | Token |
|---|---|---|
| `leaving-a-ceremony-prunes-nothing` — the route answers 200 and removes nothing | `TestLeavingStopsTheArmAndKeepsItStopped`, tier 1 | "armed for a ceremony this machine had left" |
| `leaving-is-recorded-as-a-decline` — a local act written as an attested refusal | `TestLeavingWritesNoTermination`, tier 1 | "leaving recorded the end state" |
| `a-convener-can-leave-and-strand-the-roster` | `TestLeavingIsRefused…/convened`, tier 1 | "a convener leaving their own ceremony returned" |
| `leaving-after-signing-is-permitted` | `TestLeavingIsRefused…/already_signed`, tier 1 | "leaving after signing returned" |
| `there-is-no-way-to-leave-a-ceremony` | `ceremonyleave.test.mjs`, tier 2 | "offers no way to leave" |
| `leaving-is-offered-after-signing` — an offer the app cannot keep | the same file | "the control is offered on a ceremony this machine has signed" |
| `a-declined-confirmation-leaves-anyway` | the same file | "still left the ceremony" |
| `a-left-ceremony-reads-as-damage` | the same file | "does not say so" |

**The last row was a real defect, not a manufactured mutation.** The receipt renderer's ternary
chain ends in a fallback, so a `left` receipt read as *"Ended in a way this version does not
recognise"* — a sentence about a damaged file, shown for the thing the user did on purpose a moment
earlier. Adding the word then staled `abandoned-borrows-the-unknown-sentence`, which patches the
same chain; `TestEveryRedProofStillApplies` caught that in the same run and it was re-recorded.

**`leaving-after-signing-is-permitted` found a latently vacuous fixture, and this is the third
instance of that class in three slices.** The case wrote a mirror record but stored no invitation,
so disabling the already-signed guard let the request fall through to the *no-invitation* refusal —
also a 409. The status assertion passed against a branch with nothing to do with signing, and only
the sentence assertion noticed, which is why `redproof.sh` refused the row rather than accepting a
red. With the invitation stored, that branch is gone and removing the guard shows up as a leave
that **succeeds** — 200 where 409 was wanted, which is the informative direction.

Taken with P02.S02's M5 (a guard no fixture could make the deciding refusal) and P02.S03's M7 (a
one-page document that made a page match always true), the pattern is worth stating once: **an
assertion that cannot reach the branch it names reads exactly like one that passes, and only a
mutation tells them apart.** All three were found by the red proof and none by the test passing.

**`a-declined-confirmation-leaves-anyway` asserts the REQUEST and deliberately not the DOM**, because
a harness that answers dialogs on the user's behalf makes "the card is still there" true whether or
not anything was sent — measured on this repo at `/pending 333`, where a test meant to decline an
overwrite was accepting it.

`recorded` 348 → 356.

## The spoken check records that it was presented (v1.128.12)

P02.S04, D5, and P02's last slice. Nothing recorded whether the four words ever reached a human;
`autoVerifier` confirms without one and `ConfirmVerification` can refuse before anything reaches the
screen, and both leave a machine that looks afterwards exactly like one whose user said yes.

| Row | Reader | Token |
|---|---|---|
| `the-unshown-spoken-check-records-nothing` | `TestEveryExitOfTheSpokenCheck…`, tier 1 | "exit(s) and" |
| `a-refused-spoken-check-is-recorded-as-confirmed` | `TestTheAnswerRecordedIsTheAnswerGiven`, tier 1 | "the note records confirmed" |
| `the-spoken-check-note-is-never-read` | `TestTheSpokenCheckRecordsAllThreeOutcomes`, tier 1 | "no note was recorded" |
| `the-spoken-check-note-is-read-too-late` | `TestTheNoteSurvivesAnUnreadableRecord`, tier 1 | "carries no spoken-check note" |
| `an-absent-note-is-rendered-as-a-negative` | `spokencheck.test.mjs`, tier 2 | "Absence is UNKNOWN" |
| `the-two-presented-states-read-alike` | the same file | "both read as" |

**Two of these mutations survived their first probe, and both survivals were the TESTS' fault.**

`a-refused-spoken-check-is-recorded-as-confirmed` — recording every presented check as *confirmed*,
including a refusal — passed the entire slice. Every Go test called `noteVerification` with its own
arguments, and the exit-population scan counts **calls**, not what is passed to them. So a build
that asserted *"you confirmed the spoken words"* about a user who said they did **not** match would
have shipped green. Only a test that drives `ConfirmVerification` itself and answers it through
`respondVerify` can see the call site.

`an-absent-note-is-rendered-as-a-negative` survived because the first mutation **threw**. Reading
`c.verification.presented` with no note is a TypeError, the card render unwound, and the absence
assertion passed for the wrong reason. The defect anyone would actually ship is a *default*
(`c.verification || {presented: false}`), not a crash — and only that shape reaches the assertion.

**That is four instances of one class in four slices** — P02.S02's M5 (a guard no fixture could make
the deciding refusal), P02.S03's M7 (a one-page document that made a page match always true),
P05.S01's fixture (a missing invitation that let an unrelated branch answer), and these two. Stated
once as a rule rather than logged a fourth time:

> **A test that cannot reach the code it names, and a mutation that goes red for a reason other than
> its own assertion, are both indistinguishable from a passing test.** The exit code cannot tell
> them apart; only the assertion's own message can, which is what `redproof.sh`'s EXPECT token is
> for and why it refuses a bare non-zero exit.

`recorded` 356 → 362.

## The arm displacement, and what tier 4 and tier 6 found after the close (v1.128.14 / .16)

D14 made accepting an invitation ARM. That inverted D21's observable invariant twice over, and
**neither instance was visible below a tier that runs more than one process.**

| Row | Reader | Token |
|---|---|---|
| `an-explicit-arm-is-refused-over-a-policy-arm` | `TestAnExplicitArmDisplacesTheAcceptTimeArm`, tier 1 | "arming after accepting returned" |
| `a-users-own-arm-is-displaced` | `TestAUsersOwnArmIsNeverDisplaced`, tier 1 | "a second arm over a live USER arm returned" |
| `an-arm-is-torn-down-mid-session` | `TestAPolicyArmWithSomethingOnScreenIsNotDisplaced`, tier 1 | "displaced a policy arm with the spoken check on screen" |
| `the-sweep-ignores-the-ceremony-it-was-given` | `TestTheSweepPrefersTheCeremonyItWasGiven`, tier 1 | "the sweep was given" |
| `the-accept-trigger-names-no-ceremony` | `TestTheAcceptTriggerNamesWhatItAccepted`, tier 1 | "no longer names the ceremony it just accepted" |

**Tier 6 found the first**: accept, then arm, `409 a session is already armed` — the manual step D21
removed, returning as a conflict. **Tier 4d found the second**: a machine holding more than one
accepted-and-unsigned ceremony armed for whichever id sorted first, and the explicit arm for the
right one was refused by the *same-ceremony* condition in the first fix. That condition was wrong —
D22's tripwire governs what an armed listener ACCEPTS, not which of this machine's own guesses holds
the slot a moment earlier.

**An idempotent 200 was refused as a silent downgrade**: the sweep arms QUIC on `0.0.0.0:0` and a
caller may ask for TCP on a bound address, which is exactly what that harness does. Reporting
success for a request this machine did not honour is what `checkTransport` spends sixteen lines
refusing.

**Two rows record work that was BACKED OUT or that nothing can see, and both are the useful half.**

`an-arm-is-torn-down-mid-session` exists because a probe showed the in-flight condition decided
nothing: both tests written alongside the fix drive a policy arm with nothing in flight, so removing
the guard left them green.

`the-accept-trigger-names-no-ceremony` is a source scan, labelled as one, because the argument is
genuinely unobservable: with one ceremony the preference and listing order agree, and with two the
slot is already taken. Making the second accept win it was tried and **backed out** — two accepts
start two sweeps, both displace, and whichever is scheduled last decides, so the arm a user ends up
with would depend on goroutine ordering. With one interactive slot something must lose when a
machine holds two live ceremonies; that is `/pending 378`'s residual doubt, not a rule a sweep can
settle, and a row asserting otherwise would be asserting a race.

`recorded` 362 → 367.

## The pre-hop party's own state (/pending 377, v1.128.25)

`handleCeremonyNext` answered `unavailable` for every class that is not `LoadOK`, and a party who
has just accepted is `LoadAbsent` — the directory and the `me` marker exist, `record.json` does not,
because an invitee holds no record until the document reaches their hop. So the single commonest
invitee state was reported with the sentence written for a folder the user had DELETED, and with a
state whose own field doc means *"Nib could not read enough to say"*. Nib had read everything there
is.

| Row | Reader | Token |
|---|---|---|
| `the-accepted-party-is-reported-unavailable` | `TestAPartyWhoJustAcceptedIsNotToldTheirFolderMayBeGone`, tier 1 | `want "accepted"` |
| `the-joined-marker-is-written-and-never-read` | `TestThePreHopPartyStillClassifiesAsAbsent`, tier 1 | "does not read as joined" |
| `every-absent-ceremony-folder-reads-as-accepted` | `TestAGenuinelyEmptyCeremonyFolderStillSaysSo`, tier 1 | `want "unavailable"` |
| `the-marker-is-read-as-a-position` | `TestNoDegradedClassReportsAPosition`, tier 1 | "reported a position" |
| `the-pre-hop-delivery-arm-drops-to-the-floor` | `TestThePreHopPartyStillClassifiesAsAbsent`, tier 1 | "delivery arm gets" |

**The state and the sentence are two rows because they are two defects.** The first mutation goes
red on the state alone and the second on the sentence alone — they live in different packages, and a
fix to either would have left the other shipping.

**`the-marker-is-read-as-a-position` records a shape that was BUILT and then refused, which is the
useful half.** The item offered two designs — a fifth `LoadState`, or a state on the response — and
the discriminator was first cut as `Stored.Me`, the position field. `TestNoDegradedClassReportsAPosition`
went red on three of its four classes, which is a guard that already existed doing exactly its job:
`Me` is a pointer INTO the roster and means nothing beside a record this machine has refused to
trust. `Joined` — the marker's PRESENCE — needs no roster and is read on `Verification`'s footing,
which had already made this argument for this same population in its own doc.

**And the fifth `LoadState` is refused by the code, which is what the last row measures.**
`deliveryWindowFor` and `checkDeliveredPayload` both test `st.State == ceremony.LoadAbsent` to mean
*exactly* this party. Carving a new state out of `LoadAbsent` would have made both stop matching in
the one case each was written for, and **neither would have failed loudly**: the delivery arm silently
drops from the hop window to a five-minute floor (measured by that row as `5m0s` against `720h0m0s`)
and the end-state check falls through to *"cannot check against its own record"*. Nothing in the tree
drove `deliveryWindowFor`'s absent arm before this row.

**Two rows were re-recorded rather than added**: `the-spoken-check-note-is-never-read` and
`the-spoken-check-note-is-read-too-late` both patch the line above `s.Verification =
readVerification(dir)`, and `s.Joined` landing beside it staled both. `TestEveryRedProofStillApplies`
caught it in the same run — 0.24 s against the full replay — which is the cheap half working as
CONTRIBUTING.md says it does.

`recorded` 367 → 372.

## Leaving a ceremony did not stop this machine listening for it (/pending 378, v1.128.25)

D14 made accepting an invitation ARM, renewed at every unlock, so a party who changed their mind had
no lever short of quitting Nib. `POST /api/ceremony/leave` shipped at v1.128.10 as that lever, and
its own doc said the prune *"stops the arm on the next sweep and it never comes back."* Only the
second half was true: `rearmCeremonies` **skips** a ceremony it holds no invitation for — `continue`,
not a teardown — so the standing arm went on holding the single interactive slot and its QUIC
endpoint until the process exited. Named search over the leave path returned **zero** occurrences of
`disarm`.

**The acceptance test written alongside that lever could not see it, and its own shape is the tell.**
`TestLeavingStopsTheArmAndKeepsItStopped` **disarms the session by hand as setup**, then asserts that
the next sweep does not re-arm. That second half is real and is still asserted. The first half — does
leaving release the arm that is up? — was asserted nowhere, because the test hands the slot back
before it looks.

| Row | Reader | Token |
|---|---|---|
| `the-leave-route-does-not-stop-listening` | `TestLeavingACeremonyReleasesTheArmItHeld`, tier 1 | "still armed for a ceremony the user has just left" |
| `the-arm-teardown-matches-every-ceremony` | `TestLeavingOneCeremonyLeavesAnotherAlone`, tier 1 | "tore down the arm this machine holds for a DIFFERENT one" |
| `the-close-out-sweep-leaves-the-arm-up` | `TestTheCloseOutSweepReleasesTheArmToo`, tier 1 | "left this machine listening for it" |
| `the-panel-draws-a-waiting-party-as-damage` | `test/jsdom/prehopcard.test.mjs`, tier 2 | `badged "Nothing on disk"` |
| `every-absent-card-is-softened` | `test/jsdom/prehopcard.test.mjs`, tier 2 | "is marked as waiting" |
| `the-waiting-card-loses-the-cascade` | `test/jsdom/prehopcard.test.mjs`, tier 2 | "must exclude a waiting card" |

**`the-close-out-sweep-leaves-the-arm-up` records a MUTATION SURVIVOR, and that is why it exists.**
The rule has two doors — the user's leave, and the sweep closing a ceremony out by its deadline —
and every test written alongside the fix drove the first. Deleting the second site left all of them
green. That is ADR-009's shape exactly, found the only way it can be: a mutation on the site nobody
drove.

**The slot's release is asserted as the SLOT and not as a flag.** `armed:false` is what a fix that
cleared a boolean produces, so the test takes the thing the user is owed: a second ceremony's arm,
refused `409 a session is already armed` a moment earlier, must now succeed. The first cut re-armed
the ceremony just LEFT and failed with *"that peer isn't pinned"* — leaving revokes that convener's
ceremony pin, correctly, and a refusal for that reason is indistinguishable here from a slot still
held. Measured on the first run, and the fixture takes a second ceremony because of it.

**Two client rows, because the panel had the same defect as the route and `/pending 377` only fixed
the route's half.** An accepted invitee is `absent` on the listing, and the panel dressed that as a
fault three ways from one decision — a badge reading "Nothing on disk", a peach card border, and a
peach sentence. `cerWaiting` is the one door for all three, which is what the second row protects:
softening the whole `absent` class would satisfy the first row completely and hide the case the badge
was written for.

**Two rows were re-recorded rather than added**: `leaving-a-ceremony-prunes-nothing` and
`leaving-is-recorded-as-a-decline` both patch the `closeOutCeremony` call in `handleCeremonyLeave`,
and `s.stopListeningFor(id)` landing above it staled both. Caught by
`TestEveryRedProofStillApplies` in the same run — the second time in this one commit.

**The third client row is a near-miss caught in self-review, and it is the one worth reading.** The
card's warning border was first softened by adding `.cercard[data-waiting] { border-color: … }`
after the existing rule — and that override LOSES:
`.cercard[data-state]:not([data-state="ok"])` is one class and **two** attributes, because `:not()`
carries its argument's specificity, against the override's two. The badge would have read "Waiting
for your turn" over a peach card. **Nothing below tier 3 could have seen it**: `boot.mjs` loads no
stylesheet, so `getComputedStyle` answers about nothing here, and every other assertion in that
file passed against the broken version. The rule now `:not([data-waiting])`s the case out — one
edit, no cascade to get wrong — and the guard reads the SELECTOR, which is what `cardhue.test.mjs`
already does for its ladder and for the same stated reason.

`recorded` 372 → 378.

## The end state a pre-hop party can PULL (/pending 380, v1.128.27)

A party who has accepted and not signed cannot be **delivered** to: a delivery rendezvous is keyed
`(ceremony, hop)` and its listener pins one peer, so a machine holding a pre-hop arm for one
ceremony cannot also hold a delivery arm for another. Tier 4d measured exactly that. The observation
the item turned on, and which nobody had made, is that **a fetch needs no arm at all** —
`rendezvous.Fetch` is a DHT read — so the convener publishes the end state and the party reads it,
and the one-pinned-peer rule is never approached.

| Row | Reader | Token |
|---|---|---|
| `the-end-state-door-does-not-verify` | `TestAPlantedEndStateIsRefused`, tier 1 | "for a DIFFERENT proceeding opened against this invitation" |
| `the-end-state-size-ceiling-is-not-checked` | `TestAnOversizeEndStateIsRefusedAtTheSeal`, tier 1 | "far over the cap was accepted" |
| `the-end-state-aad-drops-its-salt` | `TestAnEndStateDoesNotOpenAtAnotherTarget`, tier 1 | "opened at a target it was not published at" |
| `the-end-state-shares-a-hop-domain` | `TestTheEndStateDerivationsAreSeparatedFromTheHopFamily`, tier 1 | "equals hop 0's seed" |

**Three of the four rows record MUTATION SURVIVORS, and that is the entry worth reading.** The first
four tests written for this object — a round-trip, a determinism check, a domain-separation check
and a size check — caught **one** of four mutations. Removing the door's verification, removing the
size ceiling, and dropping the salt from the AAD all left the set **green**. A happy-path test proves
an object round-trips; it says nothing about what a door REFUSES, and refusing is the entire job of a
reader whose bytes come off the public DHT. The three tests that close them drive a planted object,
a wrong target, and an over-size seal.

**The size row's number is a function of a NAME, and that is why it is a row rather than a
constant.** A sealed end state is **875 bytes** against a 996 cap for the 8-character common name
production actually mints — `GenerateIdentity("Nib User")`, and `finalize.go:153` is its only
production caller — and **1219 bytes, over the cap,** for a 128-character one. The margin is real
today and it is not structural. `MaxSealedRecord`'s own doc says what an over-size value does: our
own store drops it inside `dht.Server.Put` before any datagram is sent and `getput.Put` returns nil,
so the record never leaves the machine and nothing says so. The check at the seal is what turns that
into a refusal a caller can report, and this row is what keeps the check.

**A defect in this work's own error message was caught by reading its test output.** The size refusal
arrived wearing `ErrBadTermination`'s prefix — *"this ceremony's stored termination does not
verify"* — which is false and sends the reader to the wrong place: the object is fine and the
transport is the constraint. `ErrEndStateTooBig` is the distinction, and `ErrCandidateTooBig` is the
same one, one file over.

`recorded` 378 → 382.

## One endpoint per ROUND, not one per leg (/pending 376, v1.128.28)

`deliverToParty` called `setupSharedEndpoint` itself, so a delivery round opened a UDP socket, a
QUIC transport and **a whole DHT server per party** — each with its own `rate.NewLimiter(250, 64)`,
which `rendezvous.Open` creates per server. The machine's aggregate DHT send rate therefore scaled
with the roster with **nothing bounding the total**, and that is what made "make the round
concurrent" read as a widening needing a security review: W legs meant W×250/s leaving one host.
That limiter's own comment records what draining a shared burst did the last time — a ping between
two of Nib's own servers timed out with the receiving mux showing the query had arrived.

**It was never necessary.** `Publish` and `Fetch` take their seed and salt **per call**, so one
rendezvous server already serves many targets, and one QUIC transport dials many peers. The per-leg
endpoint was an artifact of where the call sat: `deliveryCeremony` builds a `ceremonyID` out of
identity alone — invitation, hop, gate, two fingerprints, keys — and the socket was bolted on
afterwards.

| Row | Reader | Token |
|---|---|---|
| `a-borrowed-endpoint-is-torn-down-by-its-borrower` | `TestABorrowedEndpointOutlivesTheLegThatUsedIt`, tier 1 | "will not send" |
| `an-owned-endpoint-is-never-released` | `TestAnOwnedEndpointIsStillTornDown`, tier 1 | "marked as borrowing it" |
| `the-round-opens-an-endpoint-per-leg` | `TestTheDeliveryRoundOpensOneEndpointForTheWholeWalk`, tier 1 | "no longer hands its shared endpoint" |

**The first row's reader was vacuous and the mutation proved it.** It compared `LocalAddr()` before
and after the borrowing leg closed — and a closed socket still reports the address it was bound to,
so removing the ownership guard left it **green**. The observable had to be a WRITE, not an
identity: it sends a datagram, which is what the next leg would do, and the mutation now names
itself — `use of closed network connection`. This is the second time in one sweep that an assertion
compared a value that does not change on the event it was watching for.

**And the third row's mutation carries a `_ = shared` on purpose.** Passing `nil` alone does not
compile, and a compile break is exactly what `redproof.sh`'s three-outcome rule exists to separate
from a real red — it is indistinguishable from a deleted check.

`recorded` 382 → 385.

## A port without its ARM is not an address (announcement v3, /pending 385, v1.128.30)

ADR-010 added the transport byte because *"a port without its transport is not an address"* — the
same number meant two different sockets and a QUIC-armed peer was dialled over TCP. This is that
sentence one level up. A machine can hold a **hop arm** and a **delivery arm** at once, pinned to
the same peer, both announcing a bare port, and they do opposite things: the hop arm can co-sign and
serve a party's stored contribution back after a restart; the delivery arm confirms the spoken check
without a human (`autoVerifier`, `delivery.go:60`) and can do neither, because `ReceiveDocument`
never reaches `coSignExchange`. The racer dialled both and kept whichever answered first.

| Row | Reader | Token |
|---|---|---|
| `a-sighting-for-another-arm-is-still-a-candidate` | `TestABrowseWithBothArmsUpReturnsOnlyTheOneAsked`, tier 1 | "want exactly 1" |
| `the-hop-is-not-carried-on-the-wire` | `TestTheHopSurvivesTheWire`, tier 1 | "a dialer would be sent to the wrong arm" |
| `no-hop-and-hop-zero-share-an-encoding` | `TestHopZeroIsNotTheSameAsNoHop`, tier 1 | "encode identically" |
| `the-announcement-version-is-not-bumped` | `TestAVersionTwoAnnouncementIsRefused`, tier 1 | "a version-2 announcement parsed" |

**The sentinel is not the zero value, and that is the row worth reading.** `TransportTCP` is
deliberately 0 so the zero `Announcement` is a TCP one. `Hop` cannot follow that pattern: **hop 0 is
the convener's own index**, a real arm a real dial will match, so "no ceremony" had to be a distinct
value (`HopNone`, the all-ones uint16 on the wire). A producer that forgets the field does not
announce "no arm" — it announces itself as the convener's hop.

**Which is why there is a fifth guard and it found a bug on its first run.**
`TestEveryAnnouncerNamesItsHop` is an AST walk requiring every `discovery.Announcement` literal in
non-test code to name `Hop` — modelled on `TestEveryCandidateProducerNamesItsSource`, which this
repo wrote after an unset `Source` accounted every producer to the typed tier, *"a split that is
present, green, and wrong"*. On its first run it named `discover.go:528`, the network-test
announcer, which would have advertised hop 0. Same trap, same family, caught by the same shape of
guard.

**The reader for the first row drives the real scenario rather than a per-sighting unit** — one
peer, two announcements, two ports, and a browse told only what it wants. That is deliberate:
ADR-010's own defect stayed latent because `pairrepro.sh` passed `-F transport=` to **both** sides,
so tier 4 was configured past the disagreement it existed to find. A test handed the answer proves
nothing about a dialer that has to choose.

`recorded` 385 → 389.

## ADR-028 — a dial declares its role (`/pending 385`, v1.128.36)

The role frame was added to `Initiate` and `SendDocument`'s call sites, on the reasoning that those
are the two dialing verbs. **There is a third.** `Carry` is the non-signing convener's baton hop and
it initiates the verification exactly as the other two do, so its first frame — a 32-byte
commitment — arrived where the far side expected a one-byte role. The arm refused it, re-raced, and
the hop failed as `rendezvous-unreachable`: a wire desync reported to the user as a dead network.

**Two-party tier 4 passed throughout**, both transports, because the relay is the only shape that
uses `Carry`. It took a four-party run and a log line printing the frame width (`declared frame too
large: 32 bytes (max 1)`) to name it. The enumeration was *"the functions I knew"* rather than
*"everything with the property"* — and the property is one grep: `runVerification(ch, true`.

| Row | Reader | Token |
|---|---|---|
| `the-baton-hop-dials-undeclared` | `TestEveryDialDeclaresItsRole`, tier 1 | "are reached BEFORE their function declares a role" |
| `the-role-frame-reaches-a-pre-role-peer` | `TestAPeerThatDidNotNegotiateTheRoleFrameExchangesNothing`, tier 1 | "panic: test timed out" |

**The second row's token is a TIMEOUT, and that is deliberate rather than lazy.** A role frame is a
frame in both directions, unlike a named refusal that an older peer can simply never be sent —
writing one to a peer that will not read it leaves a byte in front of the verification exchange.
The test drives it over an unbuffered `net.Pipe`, so a stray write blocks forever instead of
passing: the assertion is that nothing is written, and a hang is what "something was written" looks
like. A row whose proof is a deadlock is the honest shape for a property about silence.

**Two guards, split across the two packages on purpose.** `p2p` knows which verbs initiate; only
`internal/server` knows where they are called. Either alone is satisfiable while the defect stands
— p2p's list can be complete beside a call site that declares nothing, and the server's can be
clean while a fourth verb nobody listed is dialling. The server half is also POSITIONAL, because
the function-scoped version passed against the exact code that shipped: the write sat in the
`Initiate` arm and `Carry` returned above it, so a role written on one arm of a branch covered one
arm.

`recorded` 389 → 391.

## P01.S03 — the idle-exit arms only for a process that launched a window (v1.128.39)

D2 arms the idle-exit only where this process opened a window. At P01.S04 an armed harness does not
fail visibly — it **exits mid-run**, and the failure surfaces as a connection refused somewhere
unrelated, because the server under test has gone. So the slice's own acceptance clause asks for
this to be proved red, one slice before the behaviour it protects exists.

| Row | Reader | Token |
|---|---|---|
| `the-idle-exit-arms-unconditionally` | `windowstream.test.mjs`, tier 3 | "the harness ARMED the idle-exit" |

**Three guards, and each covers what the other two cannot.** `IdleExitDecision` is tested at tier 1
for the RULE; a source scan over `build/*.sh` proves no harness *can* arm it, from its launch lines
rather than from its output; and this row drives the shipped binary and reads what it actually
logged. A source scan cannot see a binary that ignores its own environment, and a unit test cannot
see a harness that stopped setting the variable.

**The launch-vs-environment distinction earned its own door, and a probe is why.** Reading only
`NIB_NO_BROWSER` builds, passes every test in the tree and passes tier 3 — with a working browser
both readings agree, and every harness sets the variable. The difference appears only when
`browser.Open` FAILS: a locked profile, snap or flatpak confinement, an Edge policy. That user's
report already begins *"I double-clicked Nib and nothing happened"*, and arming them would exit Nib
on the one person it had already failed. `IdleExitDecision` exists so that case has a test; an `&&`
inside `main` could not have one.

`recorded` 391 → 392.

## P03.S04 — leaving the sheet for the document, and coming back (v1.128.45)

The slice's content is an **absence**: the return leg re-shows the sheet and rebuilds nothing. An
absence is the hardest thing to keep, because every later author who looks at the return path sees a
form being shown and no restore beside it, and the restore is the obvious thing to add.

| Row | Reader | Token |
|---|---|---|
| `the-setup-sheet-is-rebuilt-on-return` | `setupsheet.test.mjs`, tier 2 | "the return leg re-fetched the peers" |
| `the-way-back-lives-in-the-sidebar` | `setupsheet.test.mjs`, tier 2 | "the way back is not inside #viewerWrap" |
| `the-way-back-is-painted-under-the-document` | `setupsheet.test.mjs`, tier 3 | "the way back is painted under the document" |

**"Rebuilt" is a claim about REQUESTS.** A rebuild that happens to restore the same values is
indistinguishable from a re-entry by reading the fields, so the first row counts GETs — and the
GET/POST split is itself a correction tier 3 made rather than foresight. The first cut counted every
request to either path and went red at two, both **POSTs**: the draft saving as `change` fired on
blur, which is the draft working. jsdom never showed it, because setting `.value` from script fires
no `change`, so the tier-2 form of the same assertion was green against a build that saves and one
that does not.

**Two rows for the way back, and the split was decided by running them, not by reasoning.** The
second row was first written as a **tier 3** row on the argument that the defect needs computed
style — *"jsdom reports `hidden === false` for an element inside a `display: none` ancestor"*. Run,
that argument is wrong for this patch: moving the bar out of `#viewerWrap` is a **structural**
change and `closest('#viewerWrap')` catches it at tier 2 in a second. Worse, the tier-3 test does go
red for it, but on its **geometry** assertion several lines before the sidebar is ever collapsed —
so the token the row declared never printed, and `redproof.sh` would have reported *"went red, but
not for its own reason"*. The row is tier 2 now.

**The third row is what the tier-3-only half actually looks like.** Losing the bar's `z-index`
leaves `hidden`, `closest()` and the element's rect all unchanged — nothing structural moves — while
the page's own overlays (`.ovl` 8, its variants 9, `.shapemark` 10) paint over it in `#viewerWrap`'s
context and take the click. Measured first as a bare Playwright **click timeout**: a red with no
assertion behind it, which is exactly what `redproof.sh` refuses to accept as a proof. The test now
asks `elementFromPoint` directly, so the defect has a sentence.

`recorded` 392 → 395.

## `/pending 427` — the invitation warning says what a holder can actually do *(v1.128.57)*

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `an-invitation-gets-its-holder-nothing-more` — "and nothing more" put back into the warning | `ceremonypanel.test.mjs`, tier 2 | "the screen claims an invitation gets its holder nothing beyond the rendezvous" |

**Only the negative clause is registered, and the three positive ones are probed beside it rather
than recorded.** The row above is the defect that actually shipped: D21's own words, *"the
rendezvous, and nothing beyond it"*, rendered on screen for three weeks. But an assertion probed
only as a whole hides a dead conjunct, so each of the three capability clauses — the parties, the
recital, the disruption — was deleted **separately** from `app.js` and required red on its own line.
All three were, and the results are in the slice's commit message rather than here, because a red
proof is for a defect that can come back and a deleted clause is caught by the clause's own
assertion the moment anyone runs the file.

**What made the old sentence false is worth stating once, because the correction is not a matter of
tone.** `Invitation.Encode` is `json.Marshal` then base64url with a paste checksum — nothing signs
it and nothing encrypts it — so `base64 -d` yields every party's label, capacity and full
fingerprint plus `Intent`, the sentence being agreed. The per-party secret derives that leg's
`HopSeed`/`RecordKey`/`RecordSalt` and the end-state trio, so a holder can fetch and decrypt the
candidate records and the published end state, which carries the convener's certificate;
`candidate.go`'s own doc already said *"Everyone holding the invitation can read every candidate
record."* And `candidate.go:60-68` records the sequence-ceiling denial as an accepted residual, with
the honest publisher's error naming it. The scope is **one leg**, not the ceremony, because secrets
are per party — which is why the new sentence names the connection to one person rather than the
ceremony's rendezvous.

`recorded` 395 → 396.

## P01.S02a — the carry decision follows progress, not the roster *(v1.128.58)*

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `the-carry-decision-reads-the-roster-alone` — `carries()` back to `!p.Signs` | `TestASigningConvenerCarriesOnceTheyHaveSigned`, tier 1 | "at hop 2 a signing convener does not carry" |

**The same mutation was driven at tier 4 and is recorded here rather than as a second row.** The new
`relay tcp "" csigns` clause in `build/pairrepro.sh` was run against this exact revert and failed
with `FAIL: [tcp] initiate returned HTTP 409 before any spoken check: {"error":"it is not this
party's turn to sign: the document is waiting for 54e4… and this is afa3…"}` — the convener refused
at their own machine at hop 2, end to end, over two real processes. Against the fixed code the same
clause reports `3 distinct signers, in roster order, one signature each`. A tier-4 row costs twenty
minutes to replay and this one costs a second, so the register holds the cheap proof and the
expensive one is named in the slice.

**What made the defect invisible for three weeks is worth recording beside it**, because it is a
shape rather than an accident. It was unreachable from the product — the client sends no invitation,
so `cer` was nil and the route never asked. The harness that *could* reach it asserted the refusal as
**designed**, in its own prose. And that prose described a different scenario from the code beneath
it: it said "the carrier signing a second time", while the curl posts from a party who is EARLY. Both
refusals are `ErrNotYourTurn`, so the clause was green for its own reason while its comment argued
for the defect.

`recorded` 396 → 397.

## P01.S02b — the convener's own door onto a hop *(v1.128.59)*

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-hop-mints-without-checking-who-is-asking` — the mint gate dropped from the hop route | `TestTheHopRouteRefusesBeforeItDials`, tier 1 | "a party who did not convene answered 200, want 403" |

**Four gates were probed and only one is registered**, because a row is for a defect that can come
back and the other three are caught by their own case the moment anyone runs the file. All four were
driven: dropping the document/ceremony match lets a hop run over another ceremony's document (200
instead of 409); dropping the is-this-a-ceremony check reports the wrong gate's sentence; dropping
the entitlement gate is the row above; and dropping the self-dial refusal falls through to a **410**
about a missing secret, which is a sentence about storage where the truth is that there is nobody to
call.

**Two of the four probes were void the first time and one test was inert, and both are worth
recording.** The first mutations did not COMPILE — `inDoc` went unused — so `go test` reported a
build error, no `--- FAIL` line was counted, and three gates read as unprobed when they had never
been probed at all. That is the same shape as the 427 probe whose replacement never applied: *a
probe that did not run is not a mutation that survived*, and the only way to tell them apart is to
check the build. Then, with a compiling mutation, the document-match case went **green** — it pinned
to `"nib-doc-that-is-not-open"` and asserted a 409 that arrived from `resolveDoc`'s *"that document
is no longer open"*, a completely different gate. It now convenes a SECOND real ceremony and pins to
that document, and asserts the sentence rather than the status code.

`recorded` 397 → 398.

## P01.S02c — the convener can stop a ceremony *(/pending 428, v1.128.60)*

| Defect reintroduced | Check that fired | What it said |
| --- | --- | --- |
| `a-stopped-signer-waits-for-a-document-that-never-comes` — `roundIsFinished` back to the `declined` literal | `TestAStoppedCeremonyCarriesItsAttestationAndFinishesItsRound`, tier 1 | "a signer on a STOPPED ceremony is not finished" |

**One row for four sites, and the choice is deliberate.** Adding a third attested end state meant
four places stopped being correct at once, because each read the end state as a binary: the round's
payload choice (`t.State == StateDeclined`, else ship the mirror document), `roundIsFinished`'s
signer branch, `tellEndState`'s default, and the card badge's
`c.ended === 'declined' ? 'Declined' : 'Completed'`. **Three of the four produce a FALSE STATEMENT
for a third value** — a partially-signed file delivered as the finished one, *"One of the parties
refused"* for an act that accused nobody, and a stopped ceremony rendered as **Completed**. All four
now ask one predicate, `ceremony.DeliversDocument`, and the registered row is the site whose failure
this repo has already paid for once: `roundIsFinished`'s own doc records the identical mistake for
`declined`, *"found by trying to drive the clause at tier 4, not by reading this function."*

**Also probed and not registered**, because each is caught by its own case the moment the file runs:
the version check going direction-blind (which reproduces `invitation.go`'s recorded bug verbatim —
*"an OLDER end state reported this end state was written by a newer version of Nib"*); a skew wearing
`ErrBadTermination` again, which is D32's forbidden tampering accusation; the vocabulary door dropped
from `VerifyAgainst`, **which the grill measured as reached by no test in the tree** — deleting it
left `./internal/ceremony`, `./internal/server` and `./internal/cli` all green; and the attested and
derived state sets sharing a word, where naming the new state `abandoned` — which is what this item
originally proposed — goes red by name.

**`abandoned-borrows-the-unknown-sentence` staled and was re-recorded**, because the receipt ladder
it patches gained a `stopped` arm. Re-applied and re-run: still red for its own token.

`recorded` 398 → 399.

## P01.S01 of `PLAN-text-reflow.md` — two rows, and both record a defect the PLAN prescribed

`a-stamped-width-counts-the-newline-as-a-glyph` and `a-measured-field-trusts-the-fonts-name`.

The slice's job was to measure a stamped field's text against the box it was drawn into, because
nothing did: 74 characters of Helvetica 12 into a 100pt box emits a **398.16pt** form, a 4× overrun,
with no error and no clip path. The plan said to do it "through `mdpdf.CoreWidth`", and taken
literally that ships two defects, both of which these rows pin.

**The newline row.** `CoreWidth` measures a string; pdfcpu sets one line per `\n` and the form it
emits is as wide as the WIDEST line. Measuring the whole string sums the lines end to end —
`"one\ntwo"` reads 50.69pt against an emitted 20.02pt. This is not latent: P01.S02's wrap outcome
works BY inserting newlines, so the naive door is wrong at the moment the next slice starts using it.

**The font row.** `Field.Font` is arbitrary client input and pdfcpu's metrics table PANICS on a name
it does not carry — `pdfcpu: user font not loaded: Arial`. `StampFields` is called from `handleBake`,
so measuring the REQUESTED font rather than the coerced one puts a panic on `/api/bake` for most real
documents. The fix routes the measurement through the same `coreFont` call that already decides which
face is stamped, which makes "measured the wrong font" and "panicked on an unlisted font" both
unrepresentable rather than merely guarded against.

**Why the oracle is pdfcpu's emitted BBox and not the AFM table.** The plan's own acceptance clause
was *"the measured width of a known string in a known core font matches the AFM value"* — and that
clause is **green against both wrong implementations**, because neither trap string is a plain ASCII
word. Reading the form XObject pdfcpu actually wrote escapes the circularity `internal/p2p`'s column
guard declares about itself, and goes red if pdfcpu ever changes how it measures.

Three further mutations were green when first run and are recorded in the slice's inventory section
rather than here, because each was a defect in the TESTS: the trap corpus driven through the door
instead of through `StampFields`; the anchor inset asserted on the fit's side but not on the stamp
description's; and the size clamp, invisible because every fixture used a size that passes through
all three branches unchanged.

`recorded` 399 → 401.

## P01.S02 — two more, and both record an outcome the plan NAMED as the fix

`a-wrapped-edit-grows-out-of-its-box` and `an-edit-that-does-not-fit-cannot-be-saved`.

The slice implements the overflow ladder P01.S01 made measurable. The plan named three
outcomes — shrink, wrap, refuse — and **all three were wrong as written**, which is worth
recording because two of them read as obviously correct.

**Wrap.** *"Wrap within the box"* is unavailable in the common case, measured: two lines of
12pt Helvetica are 27.74pt against the 18pt a 20pt-tall box leaves, and `position:bl` grows
the block upward over the previous line of text. Wrapping a one-line box trades a horizontal
overrun for a vertical one, and the vertical one collides with content rather than margin.

**Refuse.** Implemented as an HTTP refusal this is a data-loss-shaped bug. `/api/bake` is what
every save, print, flatten, export and both signature paths run through — **24 call sites** —
and the client aborts the whole operation on a bake that is not OK — so refusing one over-long edit makes the
document unsaveable. The outcome became *stamp and report*, on a response header, because the
body of that route is the PDF and 24 call sites read it as bytes.

**Shrink** was the third, and its floor did not exist: `stampStyle` turned 5, 4 and 1 into 8,
so a loop walking down from 7 got a LARGER size back and never converged. That one is guarded
by `TestShrinkStopsAtTheFloorAndNeverJumpsUp` rather than by a row here, because it is an
internal discontinuity rather than a behaviour a user meets.

A fourth mutation is recorded in the slice's inventory section instead of here: the boundary
comparisons were exact, and a box built as `y0 + inset + h` measures back as
41.619999999999997 for an h of 41.62 — so text occupying exactly its box reported as
overrunning, and which way it fell depended on how the caller reached the number.

`recorded` 401 → 403.

## /pending 447 — every request field a handler reads is one some client sends (v1.128.96)

The finding was a FALSE CLAIM rather than a missing test. `internal/server/cosign.go` said, of
adding an `invitation` parameter, that it "would be a field no client fills, **which is the shape
this repo's reader scans exist to refuse**" — and no scan refused it. `observables_test.go` cannot
see a multipart form field at all (there is no Go struct to discover), and for the JSON request
shapes its matcher passed on coincidental name collisions: `armRequest.Transport` on
`ceremony.TransportQUIC`, and `armRequest.Address` on `st.address` in `web/app.js`, which is the arm
RESPONSE's address, on the same route, travelling the other way.

| proof | check | expects |
|---|---|---|
| `a-handler-grows-a-field-no-client-fills` — the founding defect, verbatim: `handleCoSign` takes its roster from `r.FormValue("invitation")` | `TestEveryRequestFieldAHandlerReadsIsOneSomeClientSends`, tier 1 | "read by a handler and sent by no client" |
| `the-client-stops-sending-a-field-it-owes` — `form.append('address', address)` deleted from the initiate path | the same check, tier 1 | "/api/session/initiate address" |
| `a-json-body-field-no-client-sends` — the `block`/`para`/`line` the client puts on each OCR word deleted from `words.push({…})` | the same check, tier 1 | "/api/ocr block" |

**The second row exists because the guard has two sides and only one of them fails loudly.** A
server scan that came back empty reports zero members, which is byte-identical to a clean run; a
client scan that came back empty reports every field as unsent, which nobody could miss. So the
client half gets a proof of its own, and it patches `web/app.js` rather than any Go file.

**The third row exists because both of the others patch a FORM field** (/pending 477, v1.133.x).
Until the guard was extended it matched `FormValue`, `PostFormValue` and `Get` on a `Query()`
receiver and nothing else, so 28 routes and 79 JSON-body fields sat outside it while these two rows
stayed red — a carrier can go entirely unwatched under a set of proofs that all exercise a
different one. Its patch deletes the three fields PLAN-accessibility P06.S06 had just wired up, and
they are two type hops and one package from the handler (`[]pdfops.Word`), so the row also proves
the type resolution and not only the decode site.

`recorded` 403 → 405, then 423 → 424.

## Naming a ceremony — and the recital it must not replace (v1.128.107)

Every card in the Signing Ceremonies panel was headed by its Intent, which is the recital: the
sentence every party signs, often a whole clause. It is the right thing to sign and the wrong thing
to scan a list by, and a party before their hop has no record at all — so their card fell to *"A
ceremony on this machine"*, which is what every one of them says. The fix gives each machine its own
local, unsigned name for a proceeding.

**The risk the fix creates is the one recorded here.** D20 makes the Intent the recital's only home,
so a name that takes the heading must not take the recital with it.

| proof | check | expects |
|---|---|---|
| `a-name-replaces-the-recital` — the `.cerrecital` line deleted, leaving a card headed by a locally-typed label with the agreement nowhere on it | `node --test test/jsdom/ceremonyname.test.mjs`, tier 2 | "HID the recital" |

**It fails in the invisible direction.** A card headed by a good name looks entirely correct —
nothing is missing that a reader would notice, and the machine holding the name is the machine whose
user wrote it. Only asserting both strings on one card can see it.

`recorded` 405 → 406.

## P01.S01/S03 of `PLAN-accessibility.md` — two rows, and both record a defect that already shipped

The tag-fate census was re-derived against a parsing oracle after a byte count over compressed
pdfcpu output had produced a whole phase of false conclusions. It found two more things.

**Nineteen of the table's thirty-three verdicts were wrong**, every one declaring `dropped` about an
operation that carries the tag tree intact. Nothing was red, because the guard asked only *"does
this output lie?"* and never compared a **declaration** to a document.

**And `NUp` genuinely violates law 1** — in the released v1.129.4, and invisibly to the corrected
oracle as well. The predicate was *"claims tagging and has zero struct elements"*; `api.NUp` emits
45, all pointing at page objects it left behind when composing its sheets. veraPDF ua1 names it in
the law's own words: 7.1 t3, *"Content shall be marked as Artifact or tagged as real content"*,
24 failed checks.

| proof | check | expects |
|---|---|---|
| `honest-strips-a-tree-that-survived` — the `orphaned()` guard clause deleted, so the door strips unconditionally (v1.129.9 verbatim) | `go test ./internal/pdfops/ -run TestHonestLeavesACarriedTreeALONE`, tier 1 | "no business touching" |
| `a-tag-fate-verdict-nothing-measures` — `Rotate` declared `dropped`, the verdict the byte count produced | `go test ./internal/pdfops/ -run TestEveryDeclaredFateIsTheMEASUREDFate`, tier 1 | "declares \"dropped\" and measures \"carried\"" |

**Both defects are edits that read as simplifications**, which is why they are recorded rather than
argued. Deleting a two-line guard from a function whose job is to strip looks like removing a
redundant check; it is the difference between a post-condition and the version that destroyed user
data. And a table of declarations nobody measures looks exactly like a table of declarations that
are true.

`recorded` 406 → 408.

## P03.S01 of `PLAN-accessibility.md` — the catalog floor, and the two ways half of it is worse than none (v1.129.30)

| proof | check | expects |
|---|---|---|
| `authored-document-with-no-title` — `handleOffice` stops routing through `pdfops.SetTitle`, so a converted document ships with no title at all | `go test . -run TestEveryAuthoredDocumentGetsATitle`, tier 1 | "authored document with no title" |
| `a-title-nothing-displays` — `ViewerPreferences /DisplayDocTitle` never set, so the title is present and never shown | `go test ./internal/pdfops/ -run TestSetTitleWritesTheWholeCatalogFloor`, tier 1 | "a title nothing displays" |
| `an-xmp-packet-that-does-not-parse` — the title lands as `innerxml`, so `&` in a file name reaches the stream unescaped | `go test ./internal/pdfops/ -run TestSetTitleEscapesAHostileTitle`, tier 1 | "XMP packet is not well-formed XML" |

**All three defects are SILENT, and that is why they are recorded rather than argued.** None of
them fails a build, errors a conversion, or makes a document refuse to open. The first ships a
document that is simply missing three catalog keys; the second ships two of three, which
`SetTitle`'s own doc comment calls a worse state than none, because a reader left on its default
shows the file name and the title is never seen; the third ships a metadata stream no parser will
accept, which fails the clause it was written for *and* breaks readers that would have ignored an
absent one.

The first is also ADR-009's shape in miniature. The rule holds at six call sites; checking that
five of them agree says nothing about a sixth added without one — and the sixth was real, found
while building the slice.

`recorded` 408 → 411.

## P03.S02 of `PLAN-accessibility.md` — the guard that demands an answer, not a write (v1.129.33)

| proof | check | expects |
|---|---|---|
| `an-authoring-door-that-was-never-asked` — a seventh function that turns something into a PDF, added beside the six that exist, with nobody asked what language its output is in | `go test . -run TestEveryAuthoringDoorSaysWhereItsLanguageComesFrom`, tier 1 | "authoring door with no language classification" |
| `a-language-classification-the-code-contradicts` — a door classified `declares` that reaches `pdfops.SetLang` nowhere | the same check, tier 1 | "a language classification the code contradicts" |

**Re-recorded at v2.51.0 (ADR-215).** The patch added its door to `internal/server/office.go`, which is retired, and
it called `ConvertDocToPDF`, which the scan stopped listing as a primitive when that became a test-only forward: replayed
on the new tree it stayed green. It now adds the door in `internal/pdfops/office.go` calling `ConvertDocToPDFWith`, and
`./build/redproof.sh` goes red on it.

**The first row is the slice's own acceptance clause**, which reads *"a new authoring door with none
turns the guard red, proved by adding one"*. This is that proof, recorded so it stays one rather
than being a sentence about a run somebody did once.

**The second is what separates the guard from a comment table.** `langdoor_test.go` records where
each authoring door's language comes from — and a table of claims nobody checks keeps passing
forever after the code stops matching it. The cross-check runs both ways: a `declares` row that
reaches no door, and a row of any other class that does.

`recorded` 411 → 413.

## `/pending 511` — a doc comment on a const it does not name (v1.133.7)

| proof | check | expects |
|---|---|---|
| `a-const-wears-a-functions-doc` — `Vault.save`'s one-liner put back above `envelopeVersion`'s with no blank line between them, so both bind to the const and `save()` has no doc at all | `go test . -run TestEveryTypeConstAndVarDocNamesItsOwnDeclaration`, tier 1 | "sit on a type, const or var they do not name" |

**The defect is recorded on a `const` because that is exactly what the guard beside it could not
see.** `TestEveryDocCommentNamesItsOwnFunction` has walked `*ast.FuncDecl` and nothing else since
v1.117.x, so a doc block glued to the one below it goes silent at BOTH ends when the next
declaration is a `const`, `var` or `type`: the declaration is never inspected, and the function
whose doc was swallowed now has `fd.Doc == nil`, which that walk skips as merely undocumented.
Verified on this patch: the older guard stays **green** with the defect applied and the new one
goes red.

Nineteen real instances were sitting in the tree when the guard was written — across 18 files and
10 packages, including `ContentDigest`'s 58-line essay parked on `ContentDigestVersion` and the
whole design note for `ceremony.Convene` parked on `ConveneRequest`.

`recorded` 423 → 424.
## `/pending 471` — the language guard learns `told` (v1.129.109)

| proof | check | expects |
|---|---|---|
| `a-told-door-that-never-declares` — `nib office --lang` validates the language and never writes it, while the table classifies `cmdOffice` as `told` | `go test . -run TestEveryAuthoringDoorSaysWhereItsLanguageComesFrom`, tier 1 | "is classified \"told\" and never reaches pdfops.SetLang" |

**`told` is a door that declares only when the user names a language, and otherwise carries.** The
cross-check treats it as `declares` for reaching `pdfops.SetLang` — a `told` row that reaches no door
is contradicted, and so is a row of any other class that does. Without this row the new class would
be a word in a table. `a-language-classification-the-code-contradicts` was re-recorded in the same
change, because its context lines included the `cmdOffice` row this one reclassifies.

`recorded` 413 → 414.

## `/pending 505` — the verification harnesses checked as subjects

No new row; `recorded` stays 414. Two rows' tokens changed, because each re-proved for the wrong
reason, and every guard fixed below was probed red once before it counted.

| The check | Why it was vacuous | What exposed it |
|---|---|---|
| `empty-state-message`'s EXPECT | `"empty-state message"` is inside the test title, and `node --test` prints every title whether it passes or fails, so any red in `theme.test.mjs` re-proved the row. Now the assertion's own message; re-proved with `./build/redproof.sh empty-state-message`. `TestNoRedProofTokenIsItsTestsName` refuses the shape for every `node --test` and `go test` row | the phase-close review |
| `an-unloadable-ceremony-vanishes-from-the-live-listing`'s EXPECT | `"C12"` is printed by CLAUSE 11's two setup failures and by its PASS line. Now the sentence only the vanished-entry branch prints. **Owed a tier-6 replay** | the same review |
| `escape.test.mjs`: "a dialog that focuses its own field keeps it", "focus cannot leave an open dialog" | `if (!m \|\| !pw) return;` and `if (outside) {…}` passed with no assertion when their element was missing. Both are now asserted setup, and the focus that tests the trap records its own `focusin` | probing each lookup missing its element: red on the setup assertion |
| `view.test.mjs`'s three-mutators guard | It missed `sort`/`reverse`/`fill`/`copyWithin`, index writes, rebinding and aliases. A trailing `// syncTabs()` satisfied the re-render check. **And its own probe found a fourth hole**: it counted matching LINES, so `views.push(v); views.sort();` counted once | probes J3a–J6; the same-line sort stayed green until the count was per match |
| `ceremonyrepro.sh` CLAUSE 5's secret search | It searched for hex only, while the invitation carries the secret as a JSON `[]byte`, which is base64. It also ran before anything reached B's `~/nib`. Now it searches every encoding, proves the search can find a planted base64 copy, and re-reads both machines after CLAUSE 22 lands a hop (22b). **Owed a tier-6 run** | a unit probe of the extracted functions: the old hex-only search missed the base64 file |
| `ceremonyrepro.sh`'s ceiling "No hop completes here", pinned by `verify_test.go` as "Cannot see: a hop completing" | CLAUSE 22 has completed a hop since P01.S02b. The guard was holding a false ceiling in place | the review. Restoring the old sentence turns `TestVerifyContractIsTrue` red |
| `mcastrepro.sh` | It ran six discovery tests and grepped PASS for three, so the other three could be renamed with the tier green. Now one list builds both the run pattern and the assertions | a unit probe: a missing `TestTwoSocketsCanShareThePort` is now refused |
| `pairrepro.sh`'s off-link counter | Output that was empty (no `nft`, no table) compared as zero packets through `$((…))` and `[ "" = "" ]`. `offlink_read` fails instead. Also: `WATCHERS` was never appended to, so teardown killed nothing, and the LAN banner claimed two clauses that return early below four parties | a unit probe of `offlink_read` with an empty and an error reading |
| `winrepro.sh`'s `checknot` | An empty response contains no needle, so "a real folder is quiet" passed on a body that never came back | a unit probe with an empty haystack |
| `windowfreeze.mjs` | It printed `open=1` without asserting that the page ever froze or was hidden, and it printed the control without asserting it | reading. Not run here (seven minutes) |
| `verify_test.go`'s red-proof ledger check | It listed Tiers 1–5 and skipped Tier 6, and a prose mention satisfied every tier. It now also requires a replayable row for tiers 1, 2, 3, 4 and 6. **Tier 5 has none**, which is declared in the test | relabelling the three tier-6 rows turns it red |
| `TestEveryRedProofStillApplies`, reported as missing 48 stale patches | **Not vacuous.** 0 of 414 fail under the harness's own `patch -p1 --dry-run --forward`; 53 fail only under zero fuzz, which is `git apply --check`'s strictness, not `redproof.sh`'s | measured per patch from the repository root |

## P02.S04a of `PLAN-ua-coverage.md` — page selection moves into the source context (v1.129.141)

`Collect` and `RemovePages` stopped wrapping `api.Collect`/`api.RemovePages`, which build a fresh
pdfcpu context, and became an in-place page-tree rewrite — because a structure tree cannot be
transplanted across a new context, and the next slice has to carry one. The rewrite **inverts a
whitelist into a blacklist**: everything the fresh context silently left behind now survives unless
this code drops it. Seventeen mutations were run against the result and all seventeen went red; the
three defects worth recording are below, and every one of them was green under the whole suite.

| proof | check | expects |
|---|---|---|
| `a-subset-deletes-every-form` — the surviving-widget set was collected by rebuilding each kept page's reference with `types.NewIndirectRef`, which returns a `*IndirectRef`, and `DereferenceDict` switches on `case IndirectRef`. Every page dereferenced to **nil**, the set was always empty, and **every subset deleted the whole `/AcroForm`** — against a previous implementation that carefully migrated the fields whose widgets survived | `go test ./internal/pdfops/ -run TestASubsetKeepsTheFormFieldsWhoseWidgetsSurvive -count=1` | `(what the previous implementation kept)` |

**Why the suite was green over it.** Every form fixture in `internal/pdfops` is a single page, so no
test had ever subset a form. It was found by mutating a *different* guard — the signature drop — and
asking why that mutation survived.

**Two more defects of the same family, fixed in the same change and recorded here as prose rather
than as rows, because each is proved by an assertion that already exists rather than by a patch of
its own.** Both are *re-anchoring*: pdfcpu writes by reachability, so unlinking a page is normally
enough — but anything still reachable from the catalog that NAMES that page brings its `/Contents`
back, and "removed" becomes "hidden".

- **A kept field kept a widget on a dropped page.** Pruning `/Fields` alone leaves a surviving
  field's `/Kids` pointing at its other widgets, whose `/P` names a page the operation dropped.
  `TestAKeptFieldDoesNotKeepAWidgetOnADroppedPage` asserts the dropped page's text is absent from the
  output **bytes**, not from the page tree.
- **A link on a kept page pointed at a dropped one.** `TestALinkToADroppedPageIsUnlinked`, same byte
  assertion. pdfcpu's own migration does not solve this either — it patches the reference through a
  lookup the dropped page is absent from, yielding `0 0 R`.

**And one leak that is the return of a shipped incident.** `BindNameTrees` re-binds `ctx.Names` onto
the catalog at write time and only ever *updates* the key it knows about — it never removes a
sibling. So clearing the cache is sufficient exactly when `/Names` is deleted outright, which happens
only when **no destination survives**. Give the same document one surviving destination and
`/EmbeddedFiles` rode out with it: an extract, a split or a redaction shipped the source's
attachments, with `SECRET PAYROLL` readable in the output bytes — the v1.117.0 incident above,
re-armed. The catalog's own `/Names` dictionary is now rebuilt, and
`TestASurvivingDestinationDoesNotDragTheAttachmentsWithIt` fails if either half is removed. Every
attachment fixture in the package uses documents with no destinations, which is why nothing saw it.

**Why the signature is erased deliberately rather than allowed to become a broken one.** An in-place
rewrite keeps the blob with a stale `/ByteRange`, which reads like an improvement and is not: four
gates key on a document having no signature. ADR-013's three `DocHash` anchors are gated on "unsigned"
and would go *quiet* rather than fire; `p2p.ContributionProgress` hard-refuses `sign.Invalid`, so a
reordered ceremony document could never be contributed to again; `sign.SignApproval` refuses a
document whose AcroForm still carries `/DocMDP`; and `DropUAIdentificationUnlessSigned` reads
"signed" at three call sites. Whether an edited signed document should read `invalid` or `unsigned`
is not an open question: `/pending 455` closed at v1.128.98 deciding the refusal observes bytes, and
refused the alternative of forcing every route to `invalid` because redaction cannot preserve a
signature at all. Keeping `erases` is continuity with that. The guard was itself
proved inert first: disabling it left `TestWhatEachDocumentPrimitiveDoesToASignature` green, because
a nib signature field carries no widget on any page and the AcroForm prune erases it anyway. It earns
its place only on a document signed elsewhere with a **visible** signature, which is what
`TestASubsetErasesASignatureWhoseWidgetIsOnAKeptPage` builds.

`recorded` 414 → 415.

## P02.S04b of `PLAN-ua-coverage.md` — a subset carries the structure of the pages it keeps (v1.129.142)

`Collect` and `RemovePages` now prune the source structure tree onto the pages they keep. **Twenty-two
mutations were run; twenty went red, and the two survivors were proven coverage holes that are now
closed.** The three rows below are the ones where the *green* was the finding rather than the red.

| proof | check | expects |
|---|---|---|
| `subset-carry-drops-the-rolemap` — `delete(tree.root, "RoleMap")` beside the `/IDTree` drop | `go test ./internal/pdfops/ -run TestACarriedTreeKeepsItsRoleMap -count=1` | `the carried RoleMap is map[], want the source's map[Para:P]` |
| `subset-carry-gate-never-refuses` — `subsetCarrying`'s `if !carried \|\| carryIsComplete(out)` replaced by `if true`, so an incomplete carry ships instead of falling back | `go test ./internal/pdfops/ -run TestTheOutputGateFallsBackToTheHonestLoss -count=1` | `the duplicate shipped a tagging claim … over a form XObject drawn twice` |
| `subset-carry-no-orphan-page-condition` — `&& len(orphanPageObjects(ctx, live)) == 0` removed from `carryIsComplete` | `go test ./internal/pdfops/ -run TestTheOrphanPageConditionDECIDESTheGate -count=1` | `the output claims tagging (tree=true marked=true) over a document that still holds a page the subset removed` |

**All three were GREEN across the whole suite before their readers existed** — the RoleMap deletion,
the disabled gate and the missing orphan condition each left `go test ./internal/pdfops/` passing with
veraPDF included. The RoleMap is the sharpest: `subsetFixture`'s own doc names it as one of the shapes
the census document lacks, so obj 38 was the only RoleMap in the repo and nothing read it, and an
element typed `/Para` means nothing without the map that says it is a `/P`.

**The debt P02.S03 recorded is discharged, and discharging it corrected the test.**
`TestRedactionEmitsNoStructureTree` was written as a backstop that "becomes discriminating the moment
`Collect` carries". It did not: `RedactPages` was probed against the carrying primitive and the test
stayed **green**, because rasterising page 1 puts an `ImagesToPDF` output first in the segment list and
`api.MergeRaw` keeps the FIRST document's catalog — so the merged result had no tree however the
untouched run was collected. The door under test ran and the assertion could not see it. Rasterising the
SECOND page makes segment 1 the untouched run, and the probe then goes red on its own assertion:

| proof | check | expects |
|---|---|---|
| `redaction-routes-through-the-carrying-collect` — `RedactPages`' `collectWithoutStructure` replaced by `Collect` | `go test ./internal/pdfops/ -run TestRedactionEmitsNoStructureTree -count=1` | `the redacted document carries a structure tree. Its elements describe what the rasterised pages said` |

**Two survivors, both real, both closed.** Sharing `eachParentTreeClaim`'s visited set across pages
survived every existing reader, because all three of the agreement test's documents derive from a
fixture with **no form XObject** — the shape the two claimant walks differ most on.
`TestTheClaimantWalksAgreeAboutAFormXObjectDrawnOnTwoPages` closes it and goes red (`the write-side walk
offers the form's key 2 time(s), want 1`). Deleting a claimant's key when its row did not survive
survived too, and `TestAClaimOnAMissingRowIsDELETEDFromTheClaimant` closes that.

**And one survivor that is not a hole.** Removing the carry's `anchored() > 0` refusal left
`TestASubsetPRESERVESItsInputsFateRatherThanSettingIt` green — correctly, because that refusal has its
own reader (`TestACarryThatAnchorsNothingIsRefused`, red under the same mutation) and the PRESERVES test
is about a different property. A survivor is a hole only where nothing else covers the line.

`recorded` 415 → 419.

## P02.S08 — MCIDs inside a Form XObject are reached through MCR dictionaries (v1.129.144)

**Eleven targeted mutations and five blind ones. Two of the targeted probes and one of the blind ones
were survivors, and all three were real.**

**Every row's name below is its file's basename.** `./build/redproof.sh <name>` resolves `<name>`
against `test/redproofs/<name>.sh`, and four rows recorded the day before this one drifted from their
files and answer *"no red proof named"* — `--all` globs and so the sweep never noticed
(`/pending 533`). These were checked by replaying each one by name.

| proof | check | expects |
|---|---|---|
| `mcr-stm-written-back-onto-the-structelem` — the carry writes `d["Stm"] = pl.xobj` onto the ELEMENT, as it did from P01.S06 to P02.S08 | `go test ./internal/pdfops/ -run TestOnlyAnMCRCarriesAStmKey -count=1` | `a key Table 323 does not define` |
| `mcr-carry-a-dict-k-drops-the-whole-tree` — `rewriteKidsAsMCR` reaches `DereferenceArray`, which returns a wrong-type error for `/K << /Type /MCR … >>` and abandons the entire carry | `go test ./internal/pdfops/ -run TestEveryKShapeSurvivesTheCarry -count=1` | `the whole structure tree was dropped because the carry could not read that spelling of /K` |
| `mcr-run-stamped-where-drawn-not-where-opened` — `currentStm` returns the walker's current stream instead of the one the in-force sequence was opened in | `go test ./internal/pdfops/ -run TestASequenceOpenedOnThePageKeepsThePagesStream -count=1` | `it was stamped with the stream it was drawn in` |
| `mcr-narrow-rect-taken-unconditionally` — the per-stream rect is read without the guard the per-stream text keeps | `go test ./internal/pdfops/ -run TestAKidNamingAnUnreachedStreamFallsBackToThePage -count=1` | `The TEXT fell back to the page index and the BOX did not` |

**Survivor 1 — and the first hypothesis was the right one.** Disabling the bare-`Integer` arm of
`rewriteKidsAsMCR` left everything green. Not a weak probe: **the branch was inert**, because every
fixture in the package spells `/K` as `[0]`, the array form. Re-aimed at the array arm it goes red at
once. The finding is the gap, not the mutation — `TestEveryKShapeSurvivesTheCarry` now drives all four
spellings, and the single-dictionary one is the shape that was a live regression.

**Survivor 2 — a fixture whose ORDER was the stimulus.** Deleting `drawForm`'s save/restore of the
walker's stream left `TestARunKnowsWhichStreamItWasReadFrom` green, because its page opened every
sequence *before* it drew the form, so a leaked stream number was never observable. The fixture now
draws the form first and the mutation is red. A test whose fixture cannot reach the defect is green in
the same words as one that guards it.

**Survivor 3 — found by the BLIND pass, which is why that pass exists.** A subagent shown the
production code and none of the tests proposed taking the narrow rectangle unconditionally while
leaving the narrow text guarded, and ranked it least likely to be caught. It was: the text fell back
as designed, the box silently became the zero rect, and `hasRect` went false with every assertion in
the slice still green. The targeted pass could not have found it — the model that picks a mutation
from the predicate is the model that would have written the test. Closed by
`TestAKidNamingAnUnreachedStreamFallsBackToThePage`, which asserts **both halves of one lookup**.

**One blind proposal was already covered and one names a latent defect outside this slice.** The
"stamped where drawn" mutation was predicted to be uncovered and is not — a fixture for it was built
during the slice's own review. The octal-escape run length at `textrun.go`'s string decoder (`n < 3`
widened to `n <= 3`, which mis-decodes `(\1013)`) is pre-existing code this diff does not touch; it is
filed rather than fixed here.

## `/pending 515` — two vault-import sweeps, and a save that replaced the user's symlink

Two clauses of one backlog item, dispositioned separately. Four targeted mutations, no survivors;
the third row is the near-miss fix rather than the original defect, recorded because it passes the
assertion the first row goes red on.

**The overlap was established before it was fixed.** `adoptVault` launches the sweep only when the
vault goes from nil to open, so the entry's *"can run twice at once"* needed a second path to that
transition: `handleVaultImport` (`auth.go`) sets `s.vault, s.csrf = nil, ""` and calls
`ensureUnlocked()`, which reaches `adoptVault` with `fresh` true again. `rearmCeremoniesAsync` is a
third trigger, and `rearmCeremoniesPreferring`'s own comment already recorded the symptom in the
small — *"two accepts in quick succession each start a sweep, so both displace and whichever runs
last wins"*.

**`-race` is evidence here and not the assertion.** The two sweeps contend on the filesystem — a
`rename` against a `ListStored` — which the detector does not instrument at all, and it reports only
the interleaving it happens to get. The assertion is a count of how many sweep bodies were inside the
door at once, which is true or false independently of scheduling.

| proof | check | expects |
|---|---|---|
| `a-user-file-write-renames-over-the-symlink` — `ReplaceDurable` hands straight to `WriteDurable`, whose rename replaces a symlink rather than writing through it, as it did until this item | `go test ./internal/atomicfile/ ./internal/server/ -run 'Symlink\|FollowsAChain' -count=1` | `replaced the user's symlink with a regular file` |
| `two-ceremony-sweeps-run-at-once` — the sweep body runs on a bare `go func` with nothing serialising it | `go test ./internal/server/ -run 'TestTwoCeremonySweepsNeverOverlap\|TestEveryCeremonySweepGoesThroughTheOneDoor' -count=1` | `were running at once` |
| `the-sweep-door-coalesces-instead-of-queueing` — `TryLock`, skip when one is running: the near-miss that passes the overlap assertion | `go test ./internal/server/ -run TestTwoCeremonySweepsNeverOverlap -count=1` | `sweeps ran to completion` |
| `a-sweep-trigger-launches-its-own-goroutine` — `adoptVault` back on its own `go func`, around the door | `go test ./internal/server/ -run TestEveryCeremonySweepGoesThroughTheOneDoor -count=1` | `no longer routes its sweep through runCeremonySweep` |

**Where the symlink resolution goes was the contested half, and the entry's own first step was
amended.** *"Resolve a symlinked `doc.path` once at open and write to the target"* resolves at open
and writes at save, so a link re-pointed in between sends the save to the file the link used to name
— a worse failure than the one being fixed, and silent. It also changes what the user is shown:
`doc.path` is reported to the client (`TestOpenAndFetchPDF` asserts `dr.Path == path`), recorded by
Open Recent, and used as Save As's folder, so resolving at open takes her chosen name away from every
place Nib prints one. The resolution belongs at the write, which is where `internal/cli`'s
`writeNamed` has had it since /pending 504 — so the fix is that function calling
`atomicfile.ReplaceDurable` instead of carrying a second copy of it, and `ReplaceDurable`, *"WriteDurable
for a file the USER owns"*, doing the resolving for both.

**`WriteDurable` deliberately does not.** Its callers write nib's own files — the vault, the ceremony
mirror, the sidecars — where a link is not part of the contract. The repo had already drawn that line
from the other side: `watch` following a symlink out of the watched directory was closed at the
SCANNER (`O_NOFOLLOW`, `TestWatchNeverFollowsASymlinkOutOfTheWatchedDirectory`) and not by taking
`EvalSymlinks` out of the writer.

`recorded` 431 → 435.

## /pending 507 — the PDF/UA checker's remaining silent short reads (2026-09-16)

**Eleven targeted mutations, no survivors.** Four short reads were filed; measurement overturned two
of them and re-aimed a third, so the rows below cover the one that was live, and the other three are
recorded here as what they turned out to be.

| proof | check | expects |
|---|---|---|
| `rolemap-chain-truncated-at-ten-hops` — `standardType` stops after ten hops and returns the intermediate name, as it did from P07.S03 to /pending 507 | `go test ./internal/uacheck/ -run TestARoleMapChainIsFollowedToItsEndAndVeraPDFSaysSo -count=1` | `role map chain ending /H3 reports not applicable` |
| `rolemap-cycle-read-as-a-standard-type` — the cycle detection is dropped and the name the walk stopped on becomes the answer | `go test ./internal/uacheck/ -run 'TestACyclicRoleMapIsCannotCheckNeverAPass\|TestAWidgetWhoseElementCannotBeTypedIsCannotCheck' -count=1` | `over an element nib cannot type, want CannotCheck` |

**The fix the finding asked for was the wrong one, and veraPDF is what said so.** The entry proposed
routing the ten-hop bound into `CannotCheck`. Measured against veraPDF 1.30.2 on a one-heading
document whose `/S` chains through thirty private types: veraPDF resolves every hop and FAILS 7.4.2
t1 when the chain ends `/H3`, PASSES it when it ends `/H1`. nib answered `NotApplicable` for both — a
false pass and a lost pass — and `CannotCheck` would have kept the second. The chain is followed to
its end now; only a cycle is unresolvable, and that is what earns the third verdict. **A remedy is a
claim: this one was falsified by running it.**

**And the cycle is in veraPDF's own corpus.** `7.1 General/7.1-t05-fail-d.pdf` maps
`/Standard → /Text body → /Standard`; nib answered `NotApplicable` and `Pass` over its elements and now
answers `CannotCheck` for the three rules that ask an element's type. 0 false pass and 0 false fail either
way, and `corpusReach` unmoved, because those three pairs were never settled: 5,560 scored pairs became
5,557.

> **Two claims in that paragraph were wrong and `/pending 548` measured both.** The clause is **ua1 7.1
> t6** (*"a circular mapping shall not exist"*, veraPDF's object `PDStructElem`) and not 7.1 t5, which is
> *"all non-standard structure types shall be mapped…"* and which veraPDF PASSES on that very file — the
> corpus's file naming is the specification's test numbering, not veraPDF's rule numbering. And it is not
> the corpus's only cycle: `7.1-t06-fail-a.pdf` carries `/RoleMap << /LI /LI >>`, a self-map this section
> called "a fixed point, not a cycle", and veraPDF fails 7.1-6 on its two `LI` elements.

**Nine more mutations, each red for its own assertion.** Removing the `standardTypes` guard from
`checkHeadingNesting`, `checkFigureAlt`, `checkTableHeaders` and `checkWidgetsInFormElements`
separately (the door can be right and a rule still forget to ask it); dropping the `/Annots` error in
`checkWidgetsInFormElements` and in `walkAppearances`; un-noticing an `/AP` that is not a dictionary
and an `/AP` entry that is not a stream; and making `resourcesOf` return nil, which is what pins the
overturn of the fourth finding.

**Two findings were overturned by measurement, not by argument.** The dropped `/Annots` error and the
non-stream `/AP` entry cannot be reached through a file: pdfcpu v0.13.0's validator refuses every such
document inside `open` (not re-measured on v0.16.2, whose relaxed validator was not re-probed for these shapes), on every shape tried — `/Annots` as a name, an integer, a dictionary or an
indirect reference to either, and an `/AP` entry as a direct or indirect dictionary on a Widget, a
Square, a Link and an unknown subtype. The guards are there anyway, because the silent `_` rested on a
DEPENDENCY's behaviour and said so nowhere; they are proven red against an in-memory document, which
is the only place the state can exist. `resourcesOf`'s 64-level bound is unreachable for a different
reason — pdfcpu puts a page's inherited `/Resources` on the page dictionary, so the `/Parent` climb
runs zero times whatever the page tree's depth — and that overturn is pinned by
`TestPdfcpuGivesThePageItsInheritedResources` rather than asserted in a comment.

`recorded` 425 → 427.

## /pending 548 — the cycle nib held and the clause it never reported (2026-09-16)

507 gave `standardType` a cycle guard and left the verdict unwritten: nib **held** the fact that a
`/RoleMap` loops and reported it only as `CannotCheck`, *"nib cannot type this element"*, over a document
that is non-conformant. `7.1 t6` is that verdict, and it takes the checker from 19 of 106 to **20**.

| proof | check | expects |
|---|---|---|
| `rolemap-cycle-reported-as-cannotcheck-not-fail` — the rule holds the cycle and answers `CannotCheck`, the pre-548 state | `go test ./internal/uacheck/ -run TestACircularRoleMapFailsTheClauseThatIsAboutIt -count=1` | `nib holds the cycle and this is the clause it breaks` |
| `rolemap-unresolvable-chain-not-marked-circular` — only the self-map arm sets `circular`, so the common case reports none | `go test ./internal/uacheck/ -run TestACircularRoleMapFailsTheClauseThatIsAboutIt -count=1` | `nib holds the cycle and this is the clause it breaks` |
| `rolemap-self-map-is-not-a-cycle` — `/RoleMap << /LI /LI >>` read as a fixed point, as this file said it was | `go test ./internal/uacheck/ -run TestASelfMappedTypeIsCircularAndStillTypes -count=1` | `a self-map is a circular mapping` |
| `rolemap-cycle-scoped-to-the-document-not-the-element` — fail the file if any mapping loops, which is what the clause's words say | `go test ./internal/uacheck/ -run TestACircularRoleMapNoElementUsesIsNotAFailure -count=1` | `veraPDF checks the element, not the dictionary` |
| `rolemap-cycle-lost-to-an-unread-tail` — the depth-bound guard asked before the cycle search | `go test ./internal/uacheck/ -run TestACycleAmongTheElementsNibReadIsSettledEvenWhenTheTailIsNot -count=1` | `the cycle at the top is one nib established` |
| `rolemap-no-subject-reported-as-a-pass` — a document with no structure elements answers `Pass` | `go test ./internal/uacheck/ -run TestADocumentWithNoStructureElementsHasNoSubjectFor7_1t6 -count=1` | `want NotApplicable` |

**The item named the wrong clause, and only running veraPDF could say so.** It asked for `7.1 t5` because
the corpus file is `7.1-t05-fail-d.pdf`. veraPDF **passes** 7.1-5 on that file (2 checks, 0 failed) and
fails **7.1-6**; 7.1-5 is *"all non-standard structure types shall be mapped to the nearest functionally
equivalent standard type"*, a different clause with its own three corpus failures. A rule registered under
7.1 t5 would have been compared against the wrong verdict on all 297 files, and nothing in the suite would
have said so — the corpus guard compares per clause, so it would have agreed with the wrong oracle.

**The subject is the ELEMENT, and the measurement is the only thing that settles it.** veraPDF's object for
7.1-6 is `PDStructElem` and `7.1-t05-fail-d.pdf` scores **2 passed and 2 failed over four elements** — the
two whose `/S` is on the loop fail, the two off it pass. So a cycle no element enters is a **Pass**. Both
readings are defensible from the clause's words and they disagree on every file carrying a dead private
mapping; `TestACircularRoleMapNoElementUsesIsNotAFailure` and an oracle document carrying that exact
dictionary are what hold the measured one.

**And the standing corpus run found a second cycle the item did not know about.** `7.1-t06-fail-a.pdf`'s
`/RoleMap << /LI /LI >>` arrived as a **FALSE PASS** on the first run of the new rule. A self-map RESOLVES
— a conforming reader recognises `LI` before it consults the map — and it is circular all the same, so
`roleResolution` carries `circular` as a third result beside `standard` and `unresolved` rather than
deriving it from either: derived from `unresolved` it misses the self-map, derived from `standard` it
breaks the three shipped rules over a document nothing is wrong with. `TestASelfMappedTypeIsCircularAndStillTypes`
asserts both halves, and the second half is what stops the first being bought.

Corpus: 0 false pass, 0 false fail; `corpusReach` gains `7.1 t6` at **294** and no other row moved; scored
pairs 5,557 → **5,852**. Oracle: 640 of 640 pairs agree over 32 documents, and the three tree rules keep
answering `CannotCheck` over the looped document — recorded in `knownCannotCheck`, because each can still
not type the element its own subject might be.

`recorded` 464 → 470.

## The vault's one mutate door (`/pending 510`)

Every vault mutator now routes through `mutateLocked`, which snapshots what `save()` persists,
applies the change, writes, and puts memory back when the write fails. The proof that matters is
not that the rollback runs — it is that the snapshot is **deep**.

| the defect, restored | prove it | what goes red |
|---|---|---|
| `vault-rollback-snapshot-shares-its-arrays` — the snapshot is a struct copy of `v.contents`, so restoring it lays the old length back over elements the mutation already moved | `go test ./internal/vault/ -run TestAFailedSaveRestoresWhatTheMutationOverwroteInPlace -count=1` | `compacts the SHARED backing array` |

**Measured, and it is why the row exists.** Under that patch the fifteen-mutator census
`TestAFailedSaveLeavesNothingBehindAtEveryRoutedMutator` stays **green in all fifteen cases** — a
replaced slice header or a plain string restores correctly either way — while all **four** subtests
of the aliasing test go red. A rollback test written over the easy sites reports a rollback that
undoes nothing, in the same words as one that works. The four hard sites are `DeleteImage`
(`Images[:0]` filters over the shared array), `AddCeremonySecret` (upserts through
`&v.contents.CeremonySecrets[i]` having already zeroed the secret it replaces — a vacuous rollback
destroys the convener's only copy), `AddCeremonyInvitation` and `addPinned`.

The routing itself is guarded separately by `TestEveryVaultMutationGoesThroughOneDoor`, which was
probed by weakening each of its conjuncts on its own: an assignment moved in front of the door, a
direct `save()` call with the assignment still covered, the assignment matcher neutered (the floor
fires), and the call counter neutered (the call-site floor fires).

`recorded` 424 → 425.

## /pending 514 — a picture no element covers, under a claim of tagging (v1.133.11)

`/pending 495` made a new claim of tagging refuse undescribed **text** and wrote down why it stopped
there: *"an unmarked path or image is also 7.1 t3 but is what the OCR door's scan image and a commit's
uncovered image are today — refusing on them would switch those doors off rather than fix them."*
This is that residue, and what settled it was measurement rather than taste.

**Three measurements, all re-runnable.** veraPDF 1.30.2 and its PDF/UA-1 corpus (297 files,
`~/nib/verapdfs/PDF_UA-1`), read with `--flavour ua1 --passed`:

- **7.1 t3 is `isTaggedContent == true || parentsTags.contains('Artifact') == true`**, so either route
  conforms and the clause does not choose. Across the corpus, 39 images sit inside an `/Artifact`
  sequence and 16 inside a marked one; exactly **one** image in 297 files is inside neither, and it is
  `7.1-t03-fail-a.pdf`, whose own bookmark reads *"Image is not marked as Artifact or real content"*.
- **7.3 t1 is `(Alt != null && Alt != '') || ActualText != null`.** So the entry's own proposed remedy
  — *"propose a `/Figure` element the structure editor can give alt text"* — does not fix the failure,
  it renames it: `7.3-t01-fail-a.pdf` is a Figure with neither key and veraPDF fails it, and an EMPTY
  `/Alt` fails too (`7.3-t01-fail-b.pdf`). **A remedy is a claim, and running this one falsified it.**
- **Refusing the claim fixes nothing.** The BARE scan fails 7.1 t3 exactly as the tagged one does, so
  the document the doors fall back to is the same failure with less text in it.

On the OCR door's own fixture, 7.1 t3 goes `failed 4/1` → `passed 5/0`, and `internal/uacheck` agrees
with veraPDF in both states — it had been reading this correctly all along, at
`page 1 (object 7), operator #7 /Im0 Do (image)`.

| proof | check | expects |
|---|---|---|
| `ocr-scan-image-never-artifacted` — every `Do` is read as a form, so no door sees the page image an OCR'd scan draws, as from P06.S06 to /pending 514 | `go test ./internal/pdfops/ -run TestAnOCRdScanDeclaresItsPageImageAnArtifact -count=1` | `an OCR'd scan fails 7.1 t3` |
| `claim-door-counts-only-text` — `claimTagging` asks `unmarkedTextRuns` and nothing else, as `/pending 495` shipped it | `go test ./internal/pdfops/ -run TestAFormOnAnImageOnlyPageMakesNoClaim -count=1` | `whose only content is a picture` |
| `a-committed-picture-is-never-bracketed` — the commit writer is handed no image names, so its artifact loop skips every picture | `go test ./internal/pdfops/ -run TestACommitDeclaresAPictureNoElementCoversAnArtifact -count=1` | `refusing to return it` |
| `the-scan-image-is-tagged-instead-of-artifacted` — the OCR door brackets the picture with an MCID instead of `/Artifact` | `go test ./internal/pdfops/ -run TestAnOCRdScanDeclaresItsPageImageAnArtifact -count=1` | `not bracketed as an artifact` |

**The fourth row is the one worth reading.** Its mutation passes 7.1 t3 — both shapes do, by the rule
text above — so no conformance verdict can tell the two apart, and only the byte assertion sees that
the page's whole image has been filed under a `P` element that already describes a word. A test that
asserted the verdict alone would have been green for it.

Two further branches were proven red without earning rows, by deleting each in turn: the `sh` case and
the inline-image case of `uncoveredDrawingSpans` (`a shading: 0 span(s) … want 1` and
`an inline image: 0 span(s) … want 1`).

`recorded` 442 → 446.
## `/pending 529` — a duplicated page carries its own grouping elements (2026-09-16)

A `/ParentTree` row is indexed by MCID, so it names **leaves**. The clone path copied exactly what
the row named, which left the `/L` and the `/Table` above them uncopied and hung every copy under
the ORIGINAL's parent. Measured on nib's own Markdown conversion and on veraPDF's
`7.5 Tables/7.5-t01-pass-a.pdf`: each original `/LI` came out with two `/Lbl` and two `/LBody`
(reading `"••first item of the list…"`), a five-column table's header row came out with **ten**
cells (reading `"Index Index Failure Condition Failure Condition …"`), and the duplicated page had
no list and no table at all. Both outputs were `carried`, with **zero** completeness defects and
**zero** orphan pages — and veraPDF passes them, because nothing compares a row's width to its
table's or asks whether an `/LI` has more than one `/Lbl`.

| the defect, restored | prove it | what goes red |
|---|---|---|
| `clone-copies-only-the-row-leaf` — `copyOfLeaf` copies the leaf the row names and climbs no further, as the path did until this item | `go test ./internal/pdfops/ -run TestADuplicatedPageCARRIESItsOwnGroupingElements -count=1` | `holds 2 /Lbl and 2 /LBody` |
| `clone-climbs-one-level-only` — `cloneRoot` returns after its first step, so the `/LI` is copied and the `/L` is not | `go test ./internal/pdfops/ -run TestADuplicatedPageCARRIESItsOwnGroupingElements -count=1` | `has 0 /L and 3 /LI of its own` |
| `clone-attaches-one-at-a-time` — each copy goes into its parent's `/K` on its own rather than as a block, landing immediately after its own original | `go test ./internal/pdfops/ -run TestADuplicatedPagesStructureReadsPageThenPage -count=1` | `goes BACK a page mid-walk` |
| `clone-copies-the-document-element` — the climb no longer stops at a `/Document` | `go test ./internal/pdfops/ -run TestADuplicatedTableIsATableAndTheOriginalKeepsItsWIDTH -count=1` | `holds 2 /Document elements` |
| `clone-climbs-past-a-spanning-ancestor` — the climb stops checking that the candidate's subtree lies on the duplicated page | `go test ./internal/pdfops/ -run TestATableSPANNINGThePageCarriesItsRowsRatherThanRefusing -count=1` | `came out dropped` |

**Rows two and three are why row one is not one assertion.** Under `clone-climbs-one-level-only`
the duplicate has all three of its `/LI` and the `/Lbl` clause is **green** — the copy is missing
structure while the original acquires none — and under `clone-attaches-one-at-a-time` both grouping
clauses are green while only the ordering one fires. Three defects, three assertions, and no two of
them fire together. The probe that would have hidden a dead conjunct is the one that mutates the
climb as a whole; each of these weakens exactly one condition.

**Row five records the alternative the entry itself proposed.** `/pending 529` offered *"clone the
highest element whose subtree lies wholly within the duplicated page, and refuse the carry where no
such element exists (a table spanning the page)"*. The refusal is unnecessary — the climb is
monotone and floored at the leaf, so it always has somewhere to stop — and this row is what the
refusal costs when it arrives by the back door: fate `dropped`, the whole tree lost, on a document
whose only fault is a table crossing a page break.

`recorded` 437 → 442.
## The CLI's `/pending 491` and `/pending 508` (v1.133.10)

Three rows from two items, all tier 1, and the middle one is the reason to read this section: it
records a **refusal** rather than a fix.

| the defect, restored | prove it | what goes red |
|---|---|---|
| `office-scan-runs-on-every-input` — `cmdOffice`'s guard on `SupportedMarkdownExt` removed, so the Markdown unprintable-rune scan reads an ODT's ZIP bytes as text | `go test ./internal/cli -run TestTheUnprintableWarningIsAskedOfMarkdownOnly` | `warned about the container's own bytes` |
| `a-changed-fingerprint-read-as-a-new-file` — `scanOnce` drops a path from `processed` as soon as its size or mtime differs | `go test ./internal/cli -run TestAFileReplacedInPlaceIsNotTreatedAsNew` | `after its bytes changed` |
| `booklet-instruction-corrupts-a-piped-pdf` — `cmdBooklet`'s `Fprintln(os.Stderr, …)` back to `fmt.Println`, so the sentence lands on stdout after the PDF | `go test ./internal/cli -run TestBookletSendsItsInstructionToTheReaderAndTheDocumentToStdout` | `stdout carries the folding instruction` |

**The first row reproduces the reported symptom, which is how it was found to be worth a guard.**
With the patch applied the real ODT — produced by LibreOffice at test time, not committed — reports
*"158 character(s) cannot be printed"* against the field report's 163, in the same leading runes:
`� (U+FFFD), ծ (U+056E), ц (U+0446)`.

**The second is a refusal recorded as a row.** `/pending 504` made the watch forget a name that
leaves the directory; a file copied over the old one never leaves it, so the only thing that would
also catch it is treating a changed fingerprint as new — and that is indistinguishable from the user
editing a document sitting in the watched folder, which is the rewrite the startup rule exists to
prevent. Without this row the only evidence that it was decided rather than missed is prose. Note
which way the patch goes red: the second arm fails as `setup:`, because treating a change as new
also makes the gone-and-back file act TWICE.

**The third needs both arms and says so.** Nothing in a PDF can say which way a printer will flip,
so the sentence is the only thing between the user and a booklet with every back face inverted; a
"fix" that deleted it would satisfy the stdout arm on its own.

`recorded` 427 → 430.

## /pending 524 — a page operation empties "Jump to Section" (2026-09-16)

**Thirteen targeted mutations, two survivors, both real coverage holes and both fixed.** The
survivors are the interesting half and are recorded below the table, because each was a test that
passed for the wrong reason rather than a defect the suite missed.

| proof | check | expects |
|---|---|---|
| `a-page-operation-empties-the-bookmark-panel` — the outline is dropped by the selection, as it was from the first `Collect` until /pending 524 | `go test ./internal/pdfops/ -run TestAReorderedDocumentKeepsItsBookmarksPointingAtTheirOwnPages -count=1` | `outline has 0 items, want 3` |
| ~~`a-dropped-named-destination-takes-the-survivors`~~ — **retired at the pdfcpu v0.16.2 bump (P02.S04).** The row's mutation passed the xref table to `Node.Remove`; v0.16.2's `removeKid` now preserves the surviving subtree (`model/nameTree.go:555-565`), so the defect no longer reproduces and the test stays green under the mutation (measured). `TestDroppingOneNamedDestinationKeepsTheRest` still guards the prune itself. | — | — |

**The drop was a correct decision that outlived its reason, which is why it needed measuring rather
than arguing.** `api.Collect` built a fresh context in which every page object number changed, so a
copied destination really did send the reader to the wrong place. P02.S04a moved the selection into
the source context and the page tree is now rewritten IN PLACE, so a kept page keeps its object
number — there is nothing to remap and the prune is the whole fix.

**The second row is a separate pre-existing defect the first one ran into, and it is visible with no
outline anywhere.** A destination array's object graph reaches the PAGE it names; freeing it puts
live numbers on the free list, and `BindNameTrees` hands them back out to the nodes it mints while
binding. Measured: six named destinations, of which the two on dropped pages shared a leaf — all six
lost, including the four whose pages survived. Link annotations written by Word and LaTeX use named
destinations, so this was every internal link in such a document.

**Survivor 1 — "dropped" and "kept but unreadable" look identical through the product's reader.**
The drop test graded only `Outline()`, and pdfcpu skips an item whose destination does not resolve,
so a mutation that kept every node and merely failed to give the doomed one a destination read
exactly like a correct prune. It is not one: the node is still in the file, still in the `/Next`
chain, still counted, and still shown as a dead bookmark by every other reader. The test now counts
the item DICTIONARIES as well.

**Survivor 2 — the fixture's shape was the test, and the shape was wrong.** The named-destination
test put its two doomed names in different leaves. pdfcpu splits a leaf at `maxEntries = 3`, and the
object-number reuse only happens when a leaf EMPTIES, so nothing was freed and the corruption did not
reproduce — the test passed against its own defect. Reshaped so the two doomed names share a leaf.

**One test was unfalsifiable before it was ever mutated, and reading found it.** The reachability
assertion — that a surviving bookmark must not re-anchor a dropped page — was written with a NAMED
destination, which cannot re-anchor anything, because `pruneNames` removes the name and the bookmark
is left holding a string that reaches nothing. It passed however the production code was broken. It
uses an explicit `[page /Fit]` array now, the one shape that names a page dictionary.

`recorded` 435 → 437.

## /pending 488 — the content anchor stops being quadratic in pages (2026-09-16)

**Three rows, and one of them exists because a check was written that could not fail.** The item is
a pure performance change to `pdfops.ContentDigest`, whose output is `ceremony.Record.DocHash` — so
by ADR-013 the acceptance is not "it got faster" but **the digest's OUTPUT is byte-identical for
every document, and it got faster**. Both halves need a falsifiable check and they need different
kinds of check.

| proof | check | expects |
|---|---|---|
| `digest-seen-set-shared-across-pages` — one `seen` map for the whole document instead of one per top-level `hashObject` call, which moves every `#again` index | `go test ./internal/pdfops/ -run TestContentDigestIsByteIdenticalAcrossTheExternalCorpus -count=1` | `ADR-013: the digest's OUTPUT is a commitment` |
| `digest-memo-keyed-on-stream-length` — the stream memo keyed on `len(sd.Raw)` rather than the object number, so two distinct streams of equal encoded length alias | `go test ./internal/pdfops/ -run TestTheFastPageWalkAndTheStreamMemoAgreeWithTheOldAlgorithm -count=1` | `the one-pass walk plus memo gives` |
| `digest-page-resources-bypass-the-memo` — `decodeStream`'s store is disabled, restoring the once-per-sighting re-decode | `go test ./internal/pdfops/ -run TestASharedFontIsDecodedTwiceAndNotOncePerPage -count=1` | `the total is scaling with the page count` |

**The third row found a vacuous assertion, and it found it the only way such a thing is ever
found — by being applied.** The speed check first asserted that decodes PER PAGE do not grow with
the document. With the memo removed it went GREEN, because without a memo each page decodes its own
resources exactly once per resource name: a constant per page, 2.0 at 15 pages and 2.0 at 60. The
defect is a multiplier on a constant and a ratio of per-page rates is blind to it. The predicate is
the TOTAL now — 8 decodes at 15 pages and 8 at 60 with the memo, 30 and 120 without.

**Then the row's first PATCH was wrong in the mirror-image way, and `redproof.sh`'s third outcome
is what caught it.** The patch passed a nil memo from `hashPageResources`, which disables the decode
COUNTER along with the memo, because the counter hangs off the memo. The check duly went red — on
its setup guard, *"the small document decoded no streams at all"*, not on its assertion — and the
harness refused it as *red, but not for its own reason*. A two-outcome harness would have recorded
the row as proven. The defect now sits inside `decodeStream`, where the counter still runs and only
the storing stops.

**The byte-identity rows are graded against goldens taken on the UNMODIFIED build**, which is the
only thing that can catch a coverage change reasoning missed: 297 veraPDF PDF/UA-1 files plus 15
generated documents, each pinned by its digest, and a second check that the one-pass walk agrees
with the old per-page walk document for document. Both were built and recorded before a line of the
optimisation was written.

**Two generated rows cannot be pinned and say so rather than being dropped.** `AddNotes` and
`StampWatermark` go through pdfcpu's annotation creation, which stamps `/M` from `time.Now()`
(`model/annotation.go:396`), and `ContentDigest` covers `/Annots` by design — so the same generator
gives a different digest a second later. Detecting that by building each document twice was tried
first and is itself flaky: it catches the instability only when the two builds straddle a second, so
a regeneration pinned one of them and the next run failed on it. They are declared by name with the
mechanism, and the declaration is checked in both directions.

**Term 1 of the item was REFUSED, by measurement rather than by caution.** It proposed dropping
pdfcpu's `Optimize` from the read. On the corpus that is invisible — 295 of 295 files digest
identically with and without it — but `optimizeResourceDicts` (pdfcpu `optimize.go:1602`) assigns
`d["Resources"] = inhPAttrs.Resources`, the resources the page's content stream actually requires,
and `ContentDigest` hashes the resource NAMES. A hand-built page carrying one font it never draws
with hashes differently with and without the step, and the optimized value is byte-identical to the
same fixture written without that font. That is a coverage change, so the step stays.
`TestSkippingPdfcpusOptimizeWOULDMoveTheDigest` asserts the REASON, so the decision can be retaken
deliberately if pdfcpu ever stops consolidating. **A corpus that cannot reach the defect is not
evidence that the defect is absent** — the shape that separates the two is a page with an unused
resource, and conformance fixtures do not have one.

`recorded` 437 → 440.

## /pending 494 — an edit on an office-suite document is stamped in a Base-14 face (2026-09-16)

**Four mutations, no survivors.** Each is the single condition the fix rests on, weakened alone.

| proof | check | expects |
|---|---|---|
| `stamp-faces-keep-upstreams-name` — the rename is a no-op, so pdfcpu's matcher sees the document's own `BAAAAA+LiberationSans` again and `unreusableFace` drops the stamp to Base-14 | `go test ./internal/pdfops/ -run TestAStampOnAnOfficeDocumentEmbedsItsFace -count=1` | `still fails PDF/UA 7.21.4.1` |
| `stamp-face-installs-under-upstreams-name` — the map asks for `NibSans` and the bytes handed to pdfcpu are still upstream's, so the `.gob` lands under the other name | `go test ./internal/pdfops/ -run TestEveryStampFaceInstallsUnderTheNameNibAsksFor -count=1` | `installed under some other name` |
| `the-rename-reaches-past-the-name-table` — `renamedFace` also touches `hmtx`, which is every advance width the client's preview and the fit verdict were measured against | `go test ./internal/pdfops/ -run TestTheRenamedStampFaceIsTheSameFace -count=1` | `the rename is not confined to the name` |
| `the-rename-rewrites-the-trademark-line` — name id 7 is treated as a name, so *"Liberation is a trademark of Red Hat, Inc."* becomes a sentence about a trademark that does not exist | `go test ./internal/pdfops/ -run TestTheRenameKeepsTheCopyrightTrademarkAndLicenceRecords -count=1` | `the trademark line, was rewritten` |

**Row 4 exists because the obvious test for it would have been unfalsifiable.** The first draft asked
`renameableNameIDs` which records are names and then checked that everything else was untouched —
which agrees with that map however it is edited, so moving 7 INTO it would have kept the test green
while the trademark line was rewritten. The protected set is written out in the test instead.

**The stimulus floor is what makes row 1 mean anything.** The fixture is converted through nib's own
office door at test time, and the test refuses to grade anything until `unreusableFace` confirms the
document really carries a font that, under upstream's name, nib would have had to refuse. Without it
the whole test passes on a document with nothing to collide with.

`recorded` 437 → 441.

## /pending 525 — the catalog keys a real producer carries and the allowlist dropped (2026-09-16)

**The scan came first and the dispositions follow it.** Every catalog in veraPDF's PDF_UA-1 corpus,
295 of 297 readable, counted for keys `catalogAllowlist` drops; the four not page-indexed were
decided here. `/PageLayout` (40 files, all `/OneColumn`) and `/OCProperties` (6) are carried,
`/OutputIntents` (26) is dropped and the code now says why, and `/PageMode` needed nothing: its 33
files are 25 `/UseOutlines`, already carried by /pending 524, and 8 `/UseAttachments`, which names
embedded files a subset drops.

**The caveat bounds the claim: 283 of the 295 are `veraPDF Test Builder 1.0`**, and the corpus holds
exactly one LibreOffice file and one Word file. The scan says a tagged document does carry these keys
in practice; it does not say the distribution resembles a real producer mix. That half stays gated on
`PLAN-ua-coverage.md` P08's corpus.

| proof | check | expects |
|---|---|---|
| `subset-reveals-a-hidden-optional-content-layer` — `carryOptionalContent` returns nil, so `/OCProperties` is dropped as it was from the first `Collect` until this item | `go test ./internal/pdfops/ -run TestAHiddenLayerIsStillHiddenAfterASelection -count=1` | `the output has no /OCProperties` |
| `optional-content-carry-skips-the-dropped-page-walk` — the carry ships the subtree without asking whether it reaches a page the selection dropped | `go test ./internal/pdfops/ -run TestOptionalContentReachingADroppedPageIsRefused -count=1` | `the output holds 3 page objects, want the 2 it kept` |

**`/OCProperties` is the one key on the drop list whose loss REVEALS content rather than losing it,
and that inverts the usual argument.** Every other drop is justified by "a key carried onto a subset
can be a positive false statement about content that is gone". This one is the mirror: the layer's
content travels with the page whatever happens, and the catalog key is the only thing saying it is
switched off. Measured on a three-page fixture whose page 1 carries a 300×200pt box inside a group
listed in `/OFF`, subset to pages 1 and 3, page 1 rasterised at 40 dpi — 39 dark pixels → **18,855**
under Ghostscript 10.02.1, 6 → **18,598** under poppler's `pdftoppm`. Two independent renderers, the
same answer. nib's own `StripActive` deletes this key for exactly that effect and calls it "the
intended hidden-content reveal" — intended on a door the user reached by asking to strip active
content, not on "keep pages 1 and 3", and `RedactPages` builds its runs of untouched pages through
`collectWithoutStructure`, so the reveal was landing inside a redaction. So the carry is NOT gated on
the structure carry the way the outline's is: the doors that must not carry a description of
destroyed content are precisely the doors where revealing hidden content is worst.

**The second row is the hazard the carry had to close, and removing the walk proves it is real
rather than hypothetical.** `/OCProperties` holds indirect references, pdfcpu writes by reachability,
and with the refusal mutated out the two-page output holds three page dictionaries — the dropped
page, its `/Contents` and all, still in the file. Measured over the corpus, the six files carrying
the key hold `{OCGs, D{Name, Order, ON, AS, RBGroups}}` and their groups `{Type, Name, Usage}`, not
one page reference anywhere, so the refusal is written against a crafted document and refuses the
subtree entire.

**A third mutation found the assertion that would have passed on an alias.** Replacing the carried
`/OFF` entry with a freshly minted OCG carrying the identical `/Type` and `/Name` leaves a document
that looks correct key by key and hides nothing, because the page's `/Resources /Properties` still
names the original object. The test compares OBJECT NUMBERS between the page's group and the
catalog's `/OFF` set for that reason, and goes red on the alias.

**One mutation failed for the wrong reason and taught something.** Deleting `/D` from the carried
subtree was meant to prove the `/OFF` assertion independently of mere presence; it hit pdfcpu's
validator instead — `optContentPropertiesDict required entry=D missing` — because every subset door
reads through `api.ReadValidateAndOptimize`. That closes a worry the carry would otherwise have owed
an answer: a source `/OCProperties` too incomplete to be safe cannot reach the carry at all. The
assertion was then proved by deleting `/OFF` alone, which is the plausible defect anyway.

`recorded` 437 → 439.

## /pending 550 — a guard that policed one NAME rather than the property (2026-09-16)

One row, tier 1, and it is recorded against a hole that was measured rather than argued.

| the defect, restored | prove it | what goes red |
|---|---|---|
| `the-cli-writes-through-a-non-durable-door-not-named-write` — `writeSplitFiles` reaches `atomicfile.CreateFrom` (named `WriteFrom` when the row was written), a door whose own comment says it is *"ATOMIC, and deliberately not durable, the same choice `Write` makes and for the same reason"* | `go test ./internal/cli/ -run TestTheInPlaceRewriteIsDurableNotMerelyAtomic` | `reaches a NON-DURABLE atomicfile door` |

**The row exists because the guard could not see this patch.** `atomicdurable_test.go` tested
`strings.Contains(src, "atomicfile.Write(")`, and `atomicfile.WriteFrom(` does not contain that
string. With this exact patch applied, the pre-change guard printed `12 file(s) scanned, 1 durable
writer(s), 0 non-durable` and **passed** — so the claim "a second non-durable door was invisible" is
a run, not a reading. The guard now discovers `internal/atomicfile`'s exported doors from that
package's own source and classifies each, so a door added tomorrow is refused until somebody says
which kind it is.

**Three further mutations, each probed separately, because the arms mean different things.**
Restoring the original `atomicfile.Write(` call goes red (the property that was already covered).
Adding a *new* exported door to `internal/atomicfile` and calling it from `internal/cli` goes red
naming it — the arrival case, which is the one a name list cannot have. And breaking the discovery
itself (the regex no longer sees `func ReplaceDurable(`) fails as `setup:`, naming the door it
classifies and cannot find; without that arm an unreadable door package would have made every call
site unclassifiable and the result would have looked clean.

**What this row is NOT.** It is not evidence that the CLI's split should move to a non-durable door.
That was /pending 508's proposal and /pending 550 refused it: `writeNamed` is also the door that
resolves a symlink at the destination and carries an existing file's mode, and 508 costed only the
fsync. Re-measured for the refusal (this host, ext4/NVMe, the write loop timed inside the real `nib
split --every 1` over 280 pages, three rounds): 16.8–20.5 ms a part durable against 73–106 µs
non-durable — 4.7–5.7 s of a 28–66 s command — and 224–276 ms of 3.3–6.6 s at the 28-part shape
people actually run. The split's own run-to-run spread on a loaded machine was ±38 s.

`recorded` 458 → 459.
---

## /pending 558 — an observable read only by its own package (v1.135.10+)

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| `an-observable-read-only-by-its-own-package` — `ceremony.Party`'s readers put back to `record.go` + `invitation.go`, both inside `internal/ceremony`, which is the state this file's prose has described since P07.S02 and never asserted | `TestEveryPublishedObservableHasANamedReader`, tier 1 | "ceremony.Party (internal/ceremony/record.go) declares readers [internal/ceremony/record.go internal/ceremony/invitation.go] and **every one of them is inside** internal/ceremony … the shape reports a reader for all 4 of its fields while nothing outside its package reads any" |
| `a-named-reader-that-reads-nothing` — `vault.ExternalSigner`'s reader list put back to `internal/server/keys.go`, a file that does not contain the string `ExternalSigner` | `TestEveryPublishedObservableHasANamedReader`, tier 1 | "vault.ExternalSigner names internal/server/keys.go as a reader and it **mentions none of its 3 field(s)** … an out-of-package one launders the outside-the-package check" |

**The item's stated cause did not survive being measured, and both halves are worth recording.**
/pending 558 said the scan is satisfied by a field's own defining file because the struct
*definition* mentions every field by name. It is not: the per-field match needs a SELECTOR
(`.Field`) and a struct declaration contains none. Measured — `internal/udpmux/mux.go` was named a
reader of `udpmux.Stats` and satisfied **0 of its 10 fields**, because `Stats()` builds the struct
with keyed literals (`mux.go:187-198`) and the file's one `.Panicked` sits in a comment `codeOnly`
strips. What makes an in-package reader satisfy this scan is CONSUMPTION — a `Verify`, an accessor,
a preimage builder — which is why the first row's defect stays invisible to every other arm: `record.go`'s preimage
builder and `invitation.go` read `ceremony.Party`'s fields for real, so the per-field arm is green,
the dead-reader arm is green, and only the outside-the-package arm fires.

**And it would not have caught /pending 512 either.** Every field of `udpmux.Stats` is mentioned in
`internal/cli/rendezvous.go`, which is out of package, so the defining file was redundant there
rather than load-bearing and no package-scoped rule would have said a word. `nib rendezvous`
mentions every name — of a mux it built itself. Closing that needs a reader tied to the INSTANCE,
which no name scan can do, and it is named as an open hole rather than papered over.

**The second row is why the two arms are not redundant.** With the stale entry back, the shape's
only live reader is its own package's `internal/vault/vault.go`, and the outside-the-package arm
stays silent because `internal/server/keys.go` is outside `internal/vault` *by path*. A dead
out-of-package reader launders the stricter check — and that is the state the tree was actually in:
the routes had moved to `extsigner.go` (`internal/server/server.go:484-486`) and the table was never
re-pointed. Repairing it surfaced `vault.ExternalSigner.ChainPEM`, which is stored and read by no
caller outside `internal/vault`.

**Why the rule is shape-level and not per-field**, since the item asked for the per-field form:
excluding in-package readers from the field match reports **47 of the 511 fields checked**, 38 of
them satisfied only by their own defining file — but **37 of the 47 are fields with real
out-of-package consumers `published` simply never named** (`ceremony.Party.Fingerprint` is read by
seventeen files in `internal/server`). Flipping the field rule forces the table to name those large
files, and this scan's declared coincidental-match limit means a large file satisfies almost any
field name: a stricter-looking rule buying a table looser in practice than the one it replaced, plus
37 false orphans, against this table's own law that a false orphan is worse than no scan.

`recorded` 458 → 460.

## /pending 549 — the vault's persist door, Migrate's return, and the slot snapshot (2026-09-16)

Three pieces of residue `/pending 510`'s mutate-door work turned up and deliberately did not sweep
in. Each was dispositioned on its own; two produced a change and one clause was **overturned**.

| the defect, restored | prove it | what goes red |
|---|---|---|
| `vault-exports-a-persist-only-door` — `persist` is exported again, as `Save` | `go test ./internal/vault/ -run TestNoExportedDoorPersistsTheVaultWithoutMutating -count=1` | `an exported *Vault method writes the vault file directly` |
| `migrate-hands-back-a-vault-beside-its-error` — `Migrate` ends `return v, v.persist()` again | `go test ./internal/vault/ -run TestAFailedMigrateHandsBackNoVault -count=1` | `Migrate returned a live Vault beside its error` |
| `vault-rollback-snapshot-shares-its-wrapped-keys` — the slot snapshot goes back to `append([]Slot(nil), v.ssh...)` | `go test ./internal/vault/ -run TestAFailedSaveRestoresASlotsWrappedBytes -count=1` | `the door's snapshot shares the Wrapped array with the mutation` |

**`Save` had no caller outside the package and could not usefully have had one.** The search is
`grep -rn '\.Save()' --include='*.go'` over the repo: three sites, all in `vault.go` (Create,
OpenSSHAt, Migrate), plus one in-package test. A caller outside `internal/vault` cannot change what
`save()` would write — every accessor returns a copy — so an exported persist-only door can only
re-encrypt the only copy of the signing identity under a fresh nonce for a caller who changed
nothing. The sharper cost is that `TestEveryVaultMutationGoesThroughOneDoor` **exempts** this one
method from its "nothing outside the door calls `save()`" rule, and that exemption is sound only
because the method mutates nothing — a property of its body, not of any caller's — while the scan
itself reads `internal/vault` and cannot follow a caller in `internal/server` at all. Unexporting it
puts the compiler where the scan cannot reach; the new guard keeps a second one from appearing.

**The `Migrate` clause's stated half was overturned by the search and the shape was fixed anyway.**
The entry asked whether a caller ignores the error. `grep -rn 'vault\.Migrate' --include='*.go'`
finds exactly one production caller, `internal/server/auth.go`'s `handleMigrate`, and it checks the
error and discards the Vault (it re-opens from disk through `ensureUnlocked`). So there is no live
defect, and the row above says so rather than overstating it. What was fixed is the shape:
`return v, v.Save()` is what `/pending 502` removed from `Create` three functions up, and the
non-nil Vault it hands back beside an error is sealed to slots the file does not carry while the
file is still the password vault. The discard also owes the scrub `OpenSSHAt`'s own discard path
owes — a freshly generated content key that no longer seals anything — and now performs it.

**A second mutation caught the plausible WRONG remedy and made the test say so.** Copying Create's
failure path — return nil *and* `os.Remove(Path(dir))` — is right for Create, whose file is its own
zero-byte placeholder, and destroys the user's password vault here: the only copy of their signing
identity, with the password they still hold now useless. That mutation went red on a bare
`t.Fatal(err)` reading `no such file or directory`, which is a red for the right reason wearing the
wrong words, so the read became a named assertion. Re-probed: it now names the harm.

**The slot snapshot's "adequate today" claim was TRUE, and that is why it was replaced.** The
enumeration behind it holds: every write to a `Slot.Wrapped` in the repo is a whole-slot composite
literal with a freshly wrapped key (`newSealed`, `sealBuiltins`, `AddKey`), and `RemoveKey`'s
in-place shift moves whole structs, which is what the one-level copy was for. It is a promise all
the same, and the door's own comment already says what a promise buys: *"a hand-written deep copy
silently stops covering one the day it is added"*. So `v.ssh` is marshalled like `v.contents`.

**Measured before taking it, because the door runs on every `AddRecent` — so on opening any PDF**
(11th-gen i5-1155G7, 400-byte wrapped keys, `-benchtime 3s`): the marshal costs **1.2µs** at one
slot, **3.9µs** at three and **9.1µs** at eight, against 318ns/758ns/1.8µs for the copy it replaces
and the door's already-recorded **10.4ms** for the `save()` it precedes. Three orders of magnitude
under the write it protects. The unmarshal — 30µs to 115µs over the same range — runs only on the
failure path.

**Why that row needed a test written against a defect the package does not contain.**
`TestAFailedSaveRestoresTheKeySlots` stays green under the reverted snapshot, and it cannot do
otherwise: both mutators of `v.ssh` move whole structs, and `Keys()` deliberately omits `Wrapped`,
so nothing reachable through this package's public surface can see the difference. The new test
therefore drives `mutateLocked` with an in-place rewrap directly — which is legitimate because the
door's contract is over an arbitrary `apply`, and is the same shape `AddCeremonySecret` already uses
on the contents side.

**`vault-rollback-snapshot-shares-its-arrays` was re-recorded**, not merely left: its patch's
context lines sit in `mutateLocked` and the slot change moved them. A row whose patch no longer
applies reports as STALE, which is the failure `redproof.sh` exists to make loud — so the patch was
regenerated against this tree and replayed.

`recorded` 458 → 461.

**Merge note (2026-09-16).** The two sections above landed on separate branches off the same base
and both are appends — nothing competing. Their bookkeeping lines are each true of their own branch
and neither is true of this tree: `/pending 558`'s work took the set to 463 and `/pending 550`'s
added one more, so the constant in `verify_test.go` is **464**, which is the union and not either
side. Taking a side here breaks the guard rather than the code — the floor is bounded on BOTH sides,
so 459 and 463 would each have failed the "the set outgrew this constant" arm.

## An n-up carries the comments of the pages it composes (ADR-045, /pending 562, 2026-09-16)

**Eight rows**, one per condition, each probed on its own and each restored before the next. The
production defect they replay is the one the item opened on: `api.NUp` never looks at `/Annots`,
and pdfcpu writes by reachability, so **3 sticky notes went in and 0 came out**.

- **`nup-drops-every-sticky-note`** — `NUp` does not call `carryNoteAnnots`. Red as *"three notes
  went into the n-up and 0 came out"*, and `TestANotedTaggedDocumentKeepsItsTagTreeThroughAnNUp`
  goes red beside it: *"a tagged document with two sticky notes n-ups to {true false false …};
  without the notes the same document carries, so the note is what costs the tree"*.
- **`nup-note-rect-skips-the-placement-matrix`** — the source rect is written onto the sheet
  unchanged. Red as *"'note 1' is 20.00×20.00 points on the sheet … a transformed 20-point icon box
  is 14.13×14.13"*. **A tile check could not have caught it** — an untransformed note 1 is still in
  the top tile and still on the right sheet, which is why the scale is asserted separately.
- **`nup-note-ignores-its-pages-crop-offset`** — the form's `/Matrix` term is dropped. Red as *"the
  note is at (274.375, 340.000) and its tile's crop offset puts it at (125.625, 340.000)"* — 148.75
  points, clean out of a 297.5-point-wide image.
- **`nup-note-ignores-its-pages-own-rotation`** — the rotation prefix is read and discarded. Red as
  *"the note is at [246.50 637.50 256.50 647.50] and its page's own /Rotate 90 puts it at [550.50
  549.00 560.50 559.00]"*, off a 595-point-high sheet entirely.
- **`nup-notes-objr-keeps-the-orphaned-annotation`** — the OBJR is left naming the source
  annotation. Red as *"an /Annot element's OBJR names object 16, which is on no page"*. **Nothing
  else in the repo can see this**: `parentTreeOwners` walks the annotations of pages, so the second
  claimant of the `/ParentTree` key is invisible and `structureCarriedCompletely` scores the broken
  and the repaired carry identically.
- **`nup-carries-an-annotation-that-is-not-a-note`** — every subtype is accepted. **This one
  SURVIVED its first probe**, and the survivor was a real coverage hole rather than a weak
  mutation: the widget fixture stayed green because a filled form's widgets carry indirect
  appearance streams and `copyAnnot` refuses those whatever the subtype rule says — the two reasons
  are indistinguishable there. Closed by `linkFixture`, a `/Link` whose every key is direct and is
  therefore fully copyable, so the subtype test is the only thing between it and the sheet. Red as
  *"an annotation of subtype /Link reached the sheet; this door carries /Text alone"*.
- **`nup-note-placements-are-taken-out-of-order`** — the placement list is matched to the source
  pages in reverse. What fires is not a geometry check but `placementMatrix`'s identity check, which
  requires the form's decoded content to END with the page content the capture took: the carry is
  abandoned whole and the test reads *"0 came out"*. That is the "attempted and abandoned, never
  half-done" half of the decision, proven rather than asserted.

- **`nup-residue-count-does-not-see-what-was-left`** — an annotation the door does not carry is
  skipped without being counted. The ADR's declared gap is that anything which is not a `/Text` is
  still dropped and still without a sentence, and the answer is to COUNT it; a count nothing reads
  is the same silence one level in, so `TestTheNoteCarryCountsWhatItLeftBehind` is what makes the
  claim true today. Red as *"a filled form's two widgets reported carried=0 left=0, want 0 and 2"*.
  **The first spelling of this mutation was rejected by the compiler** — zeroing the accumulator
  left the loop variable unused — which is not a red proof, so the probe was moved to the site that
  produces the figure rather than the one that sums it.

`recorded` 464 → 472.

## /pending 569 and /pending 570 — a split part that replaces its own document, and the mode nobody chose (2026-09-16)

Two disagreements between the same two doors, batched because they are the same mistake twice: a
decision that had to be made at every writer, made at each one separately and by nobody.

**569 was measured before it was fixed, and then measured again at the door it was only *read* at.**
`nib split collide/foo1-2.pdf --out-dir collide --ranges 1-2 --prefix foo` replaced the
**105,102-byte input with the 94,254-byte part** — exit 0, md5 `235c2019…` → `fe51b69e…`, and the
only line printed was the part's own path, which is the input's path. (`/pending 550` measured the
same shape at 339,657 → 94,539.) The entry said the GUI's `writeSplitParts` "has the same shape,
established by reading"; the shape is the same and **the mechanism is not** — that handler opens no
file, so there is no descriptor to clobber. Driving it is what settled it: with the document open
from `foo1-2.pdf` and the split aimed at its own folder, **1,239 bytes became 1,076 at status 200**.
The route reaches the loss through `document.path`, a fact neither split handler had ever asked the
registry for.

**Two callers nobody had listed.** `nib fill IN --data rows.csv --out-dir DIR` shares
`writeSplitFiles` (`FillFormCSV` returns `[]pdfops.SplitPart`), so a name-column value spelling the
form's own filename replaced the blank form with one filled copy of it — the reusable template, for
one row of output. And `nib pagenum --continuous a.pdf --out-dir <a's own folder>` has the identical
shape and **was driven too**, md5 `fe51b69e…` → `57910e86…` at exit 0; it is **exempt and says so at
the site**, because its output is a SUPERSET of its input and the collision therefore loses nothing.
A split part is a subset, which is the whole difference.

**570 needed a decision, not a discovery.** A new part was 0600 from the GUI and 0644 from the CLI.
0644 wins: a part is a user's document going into a folder they named, and the repo already made
this call one door over — `atomicfile.ReplaceDurable` exists *because* forcing 0600 was wrong for a
user document (/pending 499). The declared exposure is that splitting a 0600 original yields 0644
parts; carrying the source's mode would have closed it and was refused, because the GUI has no
source mode for a document with no path and the doors would have split again along a line the user
cannot see.

| Defect reintroduced | Check that fired | What it said |
|---|---|---|
| The door call removed from `writeSplitFiles` — containment checked, identity not | `TestASplitNeverWritesOverTheDocumentItIsSplitting` | "the split overwrote the document it was splitting: 1239 bytes in, 1076 bytes after … with exit 0" |
| `OutputOverwritingSource` compares path STRINGS instead of `os.SameFile` | `TestASplitSeesThroughASymlinkToItsOwnInput` | "a link in the output folder pointing at the input sent the part through it: 1239 bytes became 1076, exit 0" — **and the other four tests stay green**, which is why it is its own row |
| The split handlers hand `writeSplitParts` an empty source, as they did before | `TestTheGUISplitNeverWritesOverTheDocumentItIsSplitting` | "the GUI split replaced the open document's own file: 1239 bytes became 1076, status 200" |
| The GUI door back to its `0o600` literal | `TestASplitPartIsReadableByTheAccountTheUserGaveItTo` | "a part written by the GUI is 0600, want 0644 — the CLI writes the same part 0644, so where a split's output lands depends on which surface produced it" |
| `runContinuousPagenum`'s named exemption deleted — a folder-filling writer with neither door nor reason | `TestEveryFolderFillingWriterAsksWhetherItIsAboutToWriteItsOwnSource` | "runContinuousPagenum … creates a destination folder and fills it with derived names, and neither calls pdfops.OutputOverwritingSource nor carries a \"SELF-OVERWRITE EXEMPT:\" comment" |

**Three rows were re-recorded rather than left stale**, because this change edits the exact lines
their patches' context sits on: `in-place-rewrite-is-not-durable` and
`the-cli-writes-through-a-non-durable-door-not-named-write` (`writeNamed` became a wrapper over
`writeNamedMode`, and the split's write call moved into a second pass) and
`server-hand-rolls-an-atomic-write` (the GUI's write call changed its mode argument). Each was
regenerated against this tree by diffing two copies of the ONE file — never a bare `git diff`, which
in a working tree this size would have captured the whole change and re-proved for the wrong reason.

`recorded` 464 → 469.

## /pending 566 — a failed `/api/peers` and the keystroke after it

Two defects that only matter together, and the first is what hid the second. `loadPeerPicker`'s
failure left `peers = []`, which fell into the branch for a genuinely empty peer list — so the sheet
said *"You have not paired with anyone yet"*, a false statement about the user's own data. The first
`change` on the form then called `saveCeremonyDraft`, which reads the roster out of `#cerPeerPick`,
found zero rows and POSTed `roster: []`. `handleCeremonyDraft` **replaces** the stored blob, so a
roster the convener picked in an earlier session was gone from the vault, for every later open.

| Row | Reader | Token |
|---|---|---|
| `a-failed-peer-fetch-renders-the-empty-case` | `pickerunread.test.mjs`, tier 2 | "rendered the empty-peer-list sentence" |
| `the-draft-save-reads-a-picker-it-could-not-fill` | `pickerunread.test.mjs`, tier 2 | "posted a draft carrying \`roster: []\`" |

**The second row asserts the POST BODY, and nothing else could.** "The roster was lost" is invisible
in the form — the picker looks the same either way — and only surfaces on a later open, in another
session. The bytes going out are the one moment it exists, so the driver records them at the route
rather than reading `boot`'s call log, which carries the URL, the method and the headers and not the
body.

**The finding's own proposed remedy was falsified by running it.** It said to refuse the roster and
let the draft's other fields save. There is no such write: the POST replaces the blob and
`restoreCeremonyDraft` reads a missing `roster` exactly as it reads an empty one, so omitting the
field destroys the roster identically. The refusal had to be total — which turned out to be the
cheaper shape anyway, because `saveCeremonyDraft` already treats a save that does not happen as a
tolerated silent failure.

**Four more mutations were probed and are deliberately not recorded as rows.** They went red for
their own reasons and are cheap to re-derive from the code, but each is a *second* assertion inside
a test another row already anchors, and the ledger's value is one defect per row: `read = true` on
the not-ok leg (the 500 door, which no `catch` covers); `again.type = 'submit'`, which makes the
retry convene the ceremony; latching `ceremonyPickerUnread` instead of writing it per fetch; and
wiring *Check again* to `loadPeerPicker` rather than `openCeremonySetup`, which rebuilds the picker
without the restore behind it and re-creates `/pending 552` with the refusal now lifted.

`recorded` 464 → 466.

## ADR-051 — the signer is the certificate the SignerInfo names (/pending 613, v1.146.1)

| Row | Check that fired | What it said |
|---|---|---|
| `a-forged-bag-renames-the-signer` | `TestAForgedBagDoesNotRenameTheSigner`, tier 1 | "forged bag renamed the signer: fingerprint = the victim's" |
| `the-cheap-walk-lets-the-attacker-pick-the-identity` | `TestASignatureAbsentFromFieldsIsStillAttributed`, tier 1 | "a walk the attacker can empty is a walk the attacker chooses the identity from" |

**The defect is one line and the fixture is the whole cost.** Reading the identity out of the
certificate bag's first element is wrong only for a document nib did not produce — `digitorus/pkcs7`
appends the signing certificate before its parents and never re-orders, so every signature nib makes
puts the signer at element 0 and no honest fixture can fail. The row's document therefore has to be
*built* hostile: sign with a certificate that a second identity legitimately issued (so the bag holds
two and pdfsign reserves room for both), then splice the bag into the other order inside `/Contents`.
The splice is byte-level and length-preserving, because `/Contents` is the hole in the `/ByteRange` —
which is the point of the row: every signature still verifies, and only the reported identity moves.

**Three mutations were probed separately and all three had to go red.** The first row records
element-0. The second mutation — `p7.GetOnlySigner()` replaced by `p7.Certificates[0]` inside the
new walk — is the same defect one level down, and a test that caught only the outer one would have
passed a fix that had merely moved the assumption; it is covered by the same row's test.

**The second row is the one the fix's own review found, and it is the more instructive.** The first
implementation keyed the map from an `AcroForm/Fields` walk rather than the library's xref sweep,
because `/Fields` is 176 µs against 18.7 ms on a 400-page document. Two walks over different object
sets mean the attacker writes BOTH sides of the join key — a decoy `/Fields` entry supplies the bag
for a real signature listed nowhere — so the optimisation reinstated /pending 613 inside its own
fix. The safety argument that licensed it ("a gap is fail-closed, because the map is read by key and
issues no all-clear") is false in one step: a gap means a *different* object supplies the key, not
that none does.

**Both rows now mutate `internal/sign/revisions.go` (ADR-058, P01.S01).** The bag map and its
ambiguity blanking are gone: `sign.sweep` makes one `Revision` per signature-shaped dictionary over
the library's own xref enumeration, and `joinLibrary` lines the library's signers up with those
records by POSITION, the bag surviving only as a per-position cross-check. The first row's mutation
is element 0 in place of `GetOnlySigner` when a record's `named` fingerprint is read; the second's is
`sweep` skipping every object `/Fields` does not list. The fourth mutation this section used to
describe — deleting the map's blanking of a bag two signers shared — has no code left to mutate: two
signatures sharing a bag are now each named (`TestOneBagWithTwoSignersNamesEach`).

`recorded` 485 → 487.

## /pending 688 and /pending 689 — what a dropped page drew, and a field tree walked per path (2026-09-28)

| Row | Check that fired | What it said |
|---|---|---|
| `a-kept-page-keeps-the-whole-shared-dictionary` | `TestRedactionLeavesNothingOnlyTheRedactedPageDrew`, tier 1 | "the redacted file still carries the form only page 1 drew (\"SECRETPAGEONE\")" |
| `the-field-rebuild-pays-per-path` | `TestKeepFieldsDecidesEachFieldOnce`, tier 1 | "keepFields asked its predicate 2048 times for ONE terminal field … the rebuild pays per path" |

**The first row searches DECODED bytes.** Every stream of the output is decoded through pdfcpu and
searched with the raw file, because a Flate stream hides its text from a byte search. It goes red for
both shapes of sharing — resources inherited from `/Pages`, and one indirect dictionary two pages
name — which is why the fix is a prune in `selectPages` and not "stop materializing inheritance".

**Not rows, but probed red** (all in `redactresources_test.go` and `fielddag_test.go`): an inline
image's `/CS` not read, a `#xx` name not decoded, a resource-less form's names not merged into its
caller's, a form's own shared `/Resources` not pruned, redaction's fail-closed policy relaxed,
`/ProcSet` dropped, annotation appearances not walked; `eachFormField`'s visited set removed, and
`keepFields`' in-progress marker removed. **One survivor, declared:** dropping a resource key outside
ISO 32000-1 Table 33 cannot go red through a file, because pdfcpu's own read already drops such a key
— measured with the prune removed.

`redaction-routes-through-the-carrying-collect` staled on the new argument to its line and was
re-recorded expressing the same defect.

`recorded` 487 → 489.

## /pending 685 and /pending 704 — the launch key, and the token as the only credential (2026-09-28)

No register rows (see /pending 700); the probes, each run by mutation and each red for its assertion:
`/api/status` re-carrying the token; `requireSession` skipping GETs; a traded key not retired; any key
trading; a windowless hand-off answering 400 or returning no key; the key TTL ignored
(`internal/server/launch_test.go`); the fragment not stripped, the overlay not raised, the token not the
traded one, the `no session` 403 not raising the overlay (`test/jsdom/launch*.test.mjs`). /pending 704's
census (`TestEveryRouteIsBehindTheSessionOrNamed`) and query-form tests are probed in its ledger in
`completed.md`.

## P01.S02 of `PLAN-returned-document.md` — `AddedAfter` over verified, well-formed revisions (ADR-059, /pending 661)

**The pre-S02 red proof, TAKEN before the `/Fields` ByteRange walk was deleted** (the plan-review's QA pin). Not
replayable: the defect is the deleted walk itself, so a patch would have to reinstate it whole. S01's
`appendDecoy661` never listed its decoy in `/Fields`, so on the pre-S02 tree it already warned and a proof built on
it is green on both trees (the S02 grill measured it); the LISTED variant, `appendListedDecoy661`, is the shape the
walk measured coverage from.

| Tree | Check | What it said |
|---|---|---|
| `11490690` (pre-S02), the grill's probe `red661listed_probe_test.go` | both decoy shapes, listed in `/Fields` | `LISTED decoy "": state=valid signers=1 addedAfter=false \| fieldsWalk trailing=false saw=true \| records [5: 7:unsupported-filter]`; `"/Filter/Adobe.PPKLite"` → the same, `7:unparseable-contents` |
| `11490690` + `TestTheListedDecoysWarn` (its cause and `Refused` assertions cut, since those fields did not exist), tier 1 | `TestTheListedDecoysWarn` | `decoy "": addedAfter=false — a decoy /Fields lists hid the appended revision (/pending 661)`, and the same for `"/Filter/Adobe.PPKLite"`; its stimulus (listed, valid, one signer naming Alice) held |
| after S02 | the same test, whole | green: `addedAfter=true`, cause `refused-signature-present`, `Refused` = the decoy with its cause |

**Mutations, each applied alone to the S02 tree and each red for its own assertion** (no register rows; the probes
are `cp`-and-restore, `cmp`-confirmed): `bounds` without `!Timestamp` (`TestAVerifiedDocTimeStampStillBoundsNothing`),
without `Verified` (`TestTheJoinToleratesAFailedSignatureAndNamesTheValidOne`, `TestASoleFailedSignatureCannotBeChecked`),
without `Cause == ""` (`TestARefusedRecordNeverBounds`); `coverage` without its `sawSignature` conjunct, and taking
the first end rather than the largest; each of the four cause arms, and a cause reported with the bit false
(`TestARefusedRecordTheSignaturesCoverDoesNotWarn`); the zero-signer rule narrowed to `signatureBlobPresent` and
widened to "any record", and `hasContents` forced true; `Refused` dropped on either path; each `Timestamp` disjunct
alone, and never set; the imprint check (since removed — below) forced to pass, forced to fail, and hashing the first pair only; the 64-byte
cap and the well-formed filter in `refusedOf`; five guard shapes (a second `Key("ByteRange")`, `bytes.Index` and a
`regexp` import in `revisions.go`, a second `addedAfterVerdict` caller, a marker removed, a marker naming the wrong
exemption); `addedAfterVerdict`'s error arm (`TestAddedAfterFailsClosed`, the `added-after-fails-closed` row, whose
patch still applies); the CLI's `%q`, its refused lines and its cause suffix; and eleven in `web/app.js`
(`refusedsig.test.mjs`). **Three first-pass survivors, fixed rather than declared:** a cause reported with the bit
false (no test asserted an empty cause), and two tests whose STIMULUS asserted the unit under test — the imprint
oracle is now the test's own hash, and the placeholder's emptiness is read from its bytes.

**Declared at the time, both since closed by the review fix pass below:** the `Available()` guard in
`timestampImprintOK` was equivalent on every fixture (the function is gone); and the jsdom census read
`sign.RefusedSignature.filter` through `Array.prototype.filter`.

### P01.S02 review fix pass

Seven findings applied. The DocTimeStamp imprint check is **removed from the verdict path** (11% of `Verify` at
10 MB for one stamp; 1.98 s against 53 ms for 400 stamp records on 5.9 MB; `timestamp.Parse` refuses an honest
RSASSA-PSS token), with `timestamp-unverified` and its sentence. Each mutation below was applied alone, run, and
restored by `cp` from a scratch backup with `cmp` confirming the file; every row is red for its own assertion.

| Mutation | Red test |
|---|---|
| the zero-signer blob rule counts every non-empty `/Contents` | `TestAUsageRightsSignatureWithoutSigFlagsStaysUnsigned` |
| … without the refused disjunct | `TestANestedSignatureThatFailsIsNotUnsigned` |
| … without the `hasContents` conjunct | `TestAPlaceholderSignatureStaysUnsigned` |
| `refusedOf` publishes empty-`/Contents` records | `TestAPlaceholderSignatureStaysUnsigned`, `TestARefusedFilterIsCappedForItsReaders` |
| cause: the `!saw` arm dropped | `TestNoBoundingSignatureOutranksARefusal`, `TestASoleFailedSignatureCannotBeChecked` |
| cause: the grill's order (refusal before `!saw`) | `TestNoBoundingSignatureOutranksARefusal` |
| cause: the refusal arm dropped | `TestAJoinErrorOutranksARefusal`, `TestACopiedSignatureDictionaryIsRefused`, `TestTheListedDecoysWarn`; CLI `TestVerifyRefusesEveryDecoyAndCopy` |
| `bounds` counts stamps | `TestAVerifiedDocTimeStampStillBoundsNothing`, `TestEitherMarkMakesADocumentTimestamp` |
| `Timestamp` without the `/Type` disjunct; without the `/SubFilter` disjunct | `TestEitherMarkMakesADocumentTimestamp` (each) |
| a well-formed stamp refused again | `TestADocTimeStampIsNeverRefusedForItsImprint` and three others |
| CLI suffix names only the refusal; refused lines not printed | `TestVerifyRefusesEveryDecoyAndCopy` (each) |
| `REFUSAL_WORDS` gains a stale key; loses a cause | `TestEveryRefusalCauseIsSaidToTheUser` (each) |
| badge suffix drops the measured append | `refusedsig.test.mjs` test 1 |
| the census walks `FuncDecl` bodies only; counts `.Xref` only when called; ignores package constants; ignores local constants; bans no `Cut`/`Count`; bans no `strings.*`; counts verdict references only inside functions; allows `.Key` as a method value | `TestTheSigwalkGuardSeesEveryBypass` (each) |
| a second `Key("ByteRange")` inside `sweep` | `TestEverySignatureEnumerationIsTheSweep` (its stimulus count) |
| `refusedLine` reads `r.filtr` (the real reader renamed) | `published.test.mjs`: `sign.RefusedSignature.filter` unread |

**Equivalent, declared:** the blob rule's `libPos >= 0` disjunct (a library-enumerated record with no library
signer always fails the join, which already makes the document `Invalid`); and the cause's `err != nil` arm
(`joinLibrary` marks `Verified` only after every check passes, so an error leaves no record bounding and `!saw`
answers the same). Both are kept as the stated rule, not as tested behaviour.

## /pending 660 — one consent slot, two arms (2026-09-29)

Each mutation applied alone to `internal/server/session.go`, run with
`go test ./internal/server/ -run 'TestASecondArmCannotDisplace|TestAnAnswerReachesOnly' -count=1`, then restored.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`setPending` assigns over a busy slot** (the `se.pending != nil` refusal removed) | `ceremony B's resumed hop parked over ceremony A's consent while A was on screen (err=<nil>); the user's Accept, typed for A, would sign B` | `TestASecondArmCannotDisplaceTheConsentOnScreen` |
| **`respond` answers whatever is parked** (the ID comparison removed) | `an answer naming A was 0 against B's request, want respondNotThatRequest` … `the Accept the user gave for ceremony A signed ceremony B` | `TestAnAnswerReachesOnlyTheRequestItNames` |
| **`Confirm` marks the arm before winning the slot** (`sc.saw.mark()` moved back above `setPending`) | `a consent refused busy SPENT the arm — nothing was shown to the user for it` | `TestASecondArmCannotDisplaceTheConsentOnScreen` |

## /pending 744 — the consent slot's residue (2026-09-29)

Each mutation applied alone, run with the named test (`go test ./internal/server/ -run … -count=1`,
`go test ./internal/p2p/ -run … -count=1`, `node --test test/jsdom/consentredraw.test.mjs`), then
restored by `cp` from a scratch backup.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`disarmWhen` releases consent only when nothing is armed** (the old rule) | `the interactive arm was cancelled and ITS consent ("AAAA") is still parked, answerable, while the delivery arm beside it stays up` … `A's waiter was not woken` | `TestCancellingOneArmReleasesOnlyTheConsentItParked` |
| **`disarmWhen` releases consent on ANY teardown** (the anchor check removed) | `cancelling the interactive arm dropped the delivery arm's consent (now "")` | `TestCancellingOneArmReleasesOnlyTheConsentItParked` |
| **`pendingNamed` ignores the id** | `the preview for A = 200 "docB", want 409 and not B's document` · `a quote for A while B is parked = 400, want 409` | `TestThePreviewAndTheQuoteNameTheirRequest` (and `TestAnAnswerReachesOnlyTheRequestItNames`) |
| **the two handlers read whatever is parked** (each passed the parked id instead of the caller's) | the same two lines | `TestThePreviewAndTheQuoteNameTheirRequest` |
| **the quote's roster is the first ceremony arm's** (the old `pendingRoster`) | `B's request quoted with roster intent "ceremony A's recital"` | `TestThePreviewAndTheQuoteNameTheirRequest` |
| **`refusalCode` has no case for `ErrConsentBusy`** | `the initiator was told receive co-signed document: EOF, want ErrConsentBusy` (both transports) · `a busy refusal is not a named refusal` | `TestABusyConsentGateReachesTheInitiatorByName`, `TestABusyConsentRefusalIsNamedForTheWire` |
| **`pollRecv` never redraws a replaced request** | `a DIFFERENT request is parked and the page still shows the first` | `consentredraw.test.mjs` test 1 |
| **`pollRecv` leaves a vanished request's screen up** | `the request went away and its consent screen is still up, answerable, over nothing` | `consentredraw.test.mjs` test 2 |
| **the preview URL names no request** | `the preview did not name the request it is of: /api/session/pending-pdf?t=…&auth=test-csrf` | `consentredraw.test.mjs` test 1 |

## The 2026-09-29 critical sweep — replayable rows (/pending 746)

The sweep's fixes were each red-proved by hand when they landed, and none left a row. These are those
proofs made replayable: every patch expresses the item's own defect against the tree the sweep ended on
(v1.169.19), is one hunk in one file, and was replayed with `./build/redproof.sh <name>` before it was
recorded. All tier 1.

| Defect reintroduced | What it said | Check that fired |
| --- | --- | --- |
| **`watchTransform` writes through `writeAtomic`** (/pending 639, `watch-rewrite-writes-through-a-link`) | `the rewrite followed a symlink planted in the watched directory and replaced a file OUTSIDE it` | `TestTheWatchRewriteReplacesTheEntryRatherThanWritingThroughALink` — `ReplaceDurable` resolves a link and writes its target, which is right for a path the user named and wrong for one the directory named |
| **`signatureBlobPresent` without its `/XRefStm` check** (/pending 733, `a-hybrid-signed-file-reads-unsigned`) | `HasSignatureBlob = false for a signed hybrid-reference file (/pending 733)` | `TestASignedHybridReferenceFileIsNeverUnsigned` — digitorus never follows a hybrid trailer's `/XRefStm`, so a walk that found no field had not found no signature |
| **`uacheck`'s `decodedContent` never answers from its cache** (/pending 721, `uacheck-decodes-a-form-at-every-draw`) | `50 draws of one form XObject decoded it 50 times, want once — the decode is cached per object` | `TestAFormDrawnRepeatedlyIsDecodedOnce` — pdfcpu hands back a fresh stream dictionary at every dereference, so nothing below this door caches |
| **`checkCIDSetsComplete` skips an unresolved font rather than holding it** (/pending 722, `cidset-unresolved-font-not-held`) | `beside a resolved CID font with an exact /CIDSet, text in a font that does not resolve reports pass ()` | `TestAnUnresolvedFontRefusesTheCIDSetClauseBesideOneThatResolved` — one resolved font answered Pass over a font nib never read |
| **`runWalker.fontFor` caches only indirect fonts** (/pending 723, `an-inline-font-reloads-at-every-tf`) | `1,600 Tf selecting one direct font loaded it 1600 times, want 1` | `TestAnInlineFontIsLoadedOncePerWalk` — each load re-parses the font's `/ToUnicode`, so the cost was Tf count × CMap size |
| **`OutputOverwritingAnotherSource` never finds a clash** (/pending 663, `continuous-pagenum-overwrites-a-later-input`) | `input 2 (…/out/a.pdf, 3 pages) was overwritten before it was read — it now holds 1 page(s)` | `TestContinuousPagenumNeverWritesOverALaterInput` — `UniqueName` dedupes outputs against outputs, and the collision that loses data is an output against an input |
| **`Codespace.Merge` drops `Overspent`** (/pending 724, `merged-codespace-forgets-overspent`) | `an overspent codespace stopped being refused once merged or cloned` | `TestAWideCodespaceIsReadInLinearTime`'s deterministic half — the test's timing ratio runs first, and the row asserts the budget's refusal, never the stopwatch |
| **`leafCache` never re-mints** (/pending 662, `transport-leaf-minted-once`) | `a config held past transportTTL presented a leaf its peer refuses: the other side's certificate expired 1 minute(s) ago here` | `TestAHeldSessionConfigPresentsAFreshLeaf` — a listener outlives `transportTTL`, and the refusal blamed the peer's clock |
| **`cacheSet` returns the routing table as the cache** (/pending 707, `one-ping-replaces-the-node-cache`) | `after one inbound ping the persisted cache holds 0 of the 200 good nodes (1 total) — a stranger's single datagram replaced the list` | `TestOneInboundPingDoesNotReplaceAGoodNodeCache` — expressed in `cacheSet`, not `saveNodes`: with 743's answered-contact rule in place, a defect that only kept every table node still wrote nothing, and the test stayed green |
| **`ReadMirror` does not ask `digestRuleSkew`** (/pending 725, `mirror-digest-skew-reads-as-damage`) | `a mirror written under digest rule 3 reads as damaged … want ErrDigestVersion` | `TestAStoredMirrorUnderAnotherDigestRuleIsASkewNotDamage` — a point release's new digest rule read as damage to the one copy of the ceremony |
| **`readableBySigner` rewrites a hybrid file that is already signed** (/pending 740, `signing-over-a-signed-hybrid-file`) | `err = read pdf: this document uses a hybrid cross-reference form nib must rewrite … want ErrSignedHybridReference (/pending 740)` | `TestASignedHybridReferenceFileIsRefusedByName` — the rewrite destroys the signature it cannot see, so the refusal must come first and name why |
| **`formWalkBudget.formContent` never answers from its cache** (/pending 742, `pdfops-decodes-a-form-at-every-draw`) | `the run reader decoded a form drawn 50 times 50 times, want once` (and `formDrawCounts`, `uncoveredDrawings` alike) | `TestAFormDrawnRepeatedlyIsDecodedOnceByEveryWalker` — 721's defect in `pdfops`, across every walker that shares the budget |
| **`runSign` ignores `signedAsIntended`** (/pending 747, `a-signature-is-not-read-back`) | `Sign over the synthetic signed fixture: err=<nil>, 7456 bytes returned — want ErrSignedOutputUnreadable and nothing (/pending 747)` | `TestASignatureNibCannotReadBackIsRefused` — the library reported success over a file nib's own sweep reads as broken |
| **`Verify` never sets `Unchecked`** (/pending 741, `an-unchecked-signature-says-nothing`) | `unchecked="" addedAfter=false cause="", want "hybrid-reference"/true/"could-not-check" (/pending 741)` | `TestAnUncheckedSignatureSaysWhy` — an `Invalid` verdict with no signer, refusal or timestamp gave the user no reason |
| **`screened.WriteTo` without its scope check** (/pending 743, `dht-queries-go-anywhere`) | `the LAN address a public node listed received 1 KRPC quer(ies) — a stranger aimed our traversal at an address the node-cache rule refuses` | `TestAStrangersNodesListCannotAimOurQueriesAtTheLAN` — a nodes list is written by whoever answered, so it is not a licence to send |
| **`ReadAttachment` fetches its bytes through pdfcpu's name lookup** (/pending 745, `attachment-read-by-pdfcpu-name-lookup`) | `the row with id "a.txt" (shown as "b.txt") read "the bytes of the entry keyed b.txt" — another entry's bytes` | `TestEachListedAttachmentReadsItsOwnBytes` — the right entry found, then the wrong bytes read, because pdfcpu matches the key and then the first `/UF`, `/F` or `/Desc` |
| **`ceremonyFreeze` treats `ErrTwoRecords` as "no ceremony"** (/pending 745, `two-ceremony-records-unfreeze`) | `a document carrying two ceremony records is editable (ceremonyFreeze = <nil>), want ErrCeremonyFrozen` | `TestADocumentWithTwoCeremonyRecordsStaysFrozen` — D34's self-healing rule is for an unreadable record, and two records is a document demonstrably under a ceremony |
| **`Verify` never compares the sweep with pdfcpu's reading** (/pending 749, `a-signature-only-the-hybrid-stream-lists-is-not-named`) | `state "valid" over Alice alone, with Bob's signature unread — a verdict over a population nib did not read (/pending 749)` | `TestASignatureOnlyTheHybridStreamListsIsNamedBesideTheOnesNibChecked` — the classic table listed one signature and `/XRefStm` another, and the verdict vouched for the one the library reached |

`recorded` 489 → 507. (/pending 741's patch re-recorded against `withUnchecked`, /pending 749.)

## P01.S04 of PLAN-returned-document.md — the structure rule, the join and G1-G3 (v1.169.47)

| Row | Check that fired | What it said |
|---|---|---|
| `structure-conjunct-1a-indirect-array-admitted` — (1), the direct arm | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(1) an indirect array: conjunct" |
| `structure-conjunct-1b-non-integer-admitted` — (1), the integer arm | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(1) a real where an integer belongs: conjunct" |
| `structure-conjunct-1c-short-range-admitted` — (1), the length arm | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(1) one pair: conjunct" |
| `structure-conjunct-1d-odd-length-admitted` — (1), the parity arm | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(1) five elements: conjunct" |
| `structure-conjunct-2-first-start-unchecked` — (2) the first start is 0 | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 2 cause" |
| `structure-conjunct-3-lengths-unchecked` — (3) every length is positive | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 3 cause" |
| `structure-conjunct-4-ascent-unchecked` — (4) starts strictly ascend | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 4 cause" |
| `structure-conjunct-5-overlap-admitted` — (5) the overlap arm | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(5) overlapping pair: conjunct" |
| `structure-conjunct-5-gap-count-unchecked` — (5) the count arm — exactly one gap | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(5) two gaps: conjunct" |
| `structure-conjunct-6-past-eof-admitted` — (6) the last pair ends inside the file (also G3) | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 6 cause" |
| `structure-conjunct-7-second-token-admitted` — (7) the token arm — one hex token fills the gap | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 7 cause" |
| `structure-conjunct-8-bytes-unchecked` — (8) the bytes arm — the gap decodes to THIS /Contents | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "(8) gap at a same-length hex token: conjunct" |
| `structure-conjunct-9-indirect-contents-admitted` — (9) /Contents is direct | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 9 cause" |
| `structure-conjunct-10-objstm-admitted` — (10) not in an object stream | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 10 cause" |
| `structure-conjunct-11-gap-owner-unchecked` — (11) the gap belongs to this object | `TestEachStructureConjunctRefusesItsOwnFixture`, tier 1 | "want conjunct 11 cause" |
| `join-count-unchecked` — the join's shift detection — the count check | `TestTheJoinRefusesEveryDisagreement`, tier 1 | "want the count disagreement" |
| `a-kids-nested-signature-is-unseen` — G1 — a signature nested under /Kids is seen | `TestAKidsNestedSignatureIsSeen`, tier 1 | "the document holds 0 it would process" |
| `coverage-ends-at-the-first-pair` — G2 — a multi-pair ByteRange resolves to its last pair | `TestAnAbuttingSixElementByteRangeEndsAtItsLastPair`, tier 1 | "want Index(4)+Index(5)" |

**Every conjunct arm was weakened separately, and three survived** (first recorded as one row for all of (1); the diff review split it into its four arms). Two are equivalent mutations, argued and
not replayable: **(8)'s length arm** is an early exit — with it gone the bytes arm refuses every input it did;
and **(7)'s delimiter arm** (`data[gs] != '<' || data[ge-1] != '>'`) is refused upstream of `structureOf`, not by
it: `memo.token` reads from gs+1 and `fontcode.Hex` drops the first byte, so only an EMPTY `/Contents` can pass (8)
and (11) without the gap being its real `<hex>` token — `/Contents()`, or `/Contents <>` with the `>` left inside
the signed bytes — and `pkcs7.Parse` refuses both (`unparseable-contents`, `revisions.go:225-229`) before
`structureOf` runs (`:249`). **So the arm is equivalent only while the parse precedes the structure rule**; moving
`structureOf` ahead of it makes the arm live again (the diff review's finding; a scratch probe, both shapes, arm
present or removed: `unparseable-contents`). Its `ge-gs < 2` guard stays, as the bounds check for `data[ge-1]`.
**(1)'s kind arm** (`br.Kind() != dpdf.Array`) and **(9)'s kind arm** (`contents.Kind() != dpdf.String`) have no row
either: a `/ByteRange` that is not an array yields no integers, so the length arm refuses it; a `/Contents` that is
not a string does not parse as PKCS#7, so it never reaches (9) — argued, not probed. The third was a real hole: **(8)'s bytes arm had
no fixture** — the only (8) case differed in LENGTH, so the length arm always fired first. S04 added `(8) gap at a
same-length hex token`; with the bytes arm removed it goes red for its own assertion, and conjunct (11) still
refuses the record — so the defect never reached a verdict, and the row proves the arm rather than the outcome.

**The K-pair gate was proved red and is not a row.** With `libraryWouldOverread` answering false,
`TestAByteRangeAskingForMoreThanTheFileNeverReachesTheLibrary` failed on every case ("the library was called 1
times on a byte range it must not be handed"; "Verify allocated 15482340616 bytes on a 164630-byte file, want
under 16 MiB") — which is the reason: a replayable row would allocate ~15 GB on every `redproof.sh --all`.

**G1's row fails one step earlier than its test's message.** With the sweep restricted to `/Fields`, the nested
signer is gone from the records while the library still counts it, so `Revisions` refuses the document at the
join's count check and the test fails there — fail-closed, before its own record assertion. **G3** is the (6)
row plus the K-pair proof above. **The join's shift proof deletes an ordinary record, where the plan says a
refused one**: `joinLibrary` reads only each record's library position, never its cause (`revisions.go:645-657`),
so it is the same path.

`recorded` 507 → 525.

## P01 phase close of PLAN-returned-document.md — conjunct (11)'s offset arm (v1.169.48)

| Row | Check that fired | What it said |
|---|---|---|
| `structure-conjunct-11-offset-unchecked` — (11) requires the owning header at the xref's offset | `TestADictionaryRedefinedUnderTheSignersNumberIsRefused`, tier 1 | "want conjunct 11 cause" |

The phase-close review found a later revision could re-define a signer's own object number with the same `/Contents`
and `/ByteRange` and a rewritten `/Reason`: the gap's nearest header was the original's, so (11) passed while the library
read the new definition. `structure-conjunct-11-gap-owner-unchecked` was re-recorded against the widened condition.

`recorded` 525 → 526.

## /pending 736 and 738 — conjunct (11) owns forward; the consent screen names a refusal

| Row | Check that fired | What it said |
|---|---|---|
| `structure-conjunct-11-owner-lexed-without-strings` — the owner's lex reads a literal string's contents as tokens | `TestTextBeforeContentsCannotMoveTheOwner`, tier 1 | "text before its /Contents moved the owner" |
| `structure-conjunct-11-planted-gap-lifts-the-floor` — a gap no header precedes lifts the floor over a genuine signer | `TestTextBeforeContentsCannotMoveTheOwner`, tier 1 | "text before its /Contents moved the owner" |
| `the-consent-screen-omits-a-refused-signature` — the consent view handed the signers and not the refusals | `consentroster.test.mjs`, tier 2 | "the consent screen does not say so (/pending 738)" |

Conjunct (11) no longer scans BACK from a gap to the nearest `N G obj`; it reads the header at the record's xref offset
and lexes FORWARD to the gap, strings and comments as such. **`structure-conjunct-11-offset-unchecked` is retired**, not
re-recorded: the only header read is the one at the xref's offset, so "the owner is not required to sit there" has no
separable check left to disable — a redefinition's offset lies after the gap, which the candidate filter, `headerFor`'s
limit and `ownsGap` each refuse on their own. Its test, `TestADictionaryRedefinedUnderTheSignersNumberIsRefused`, still
runs and is still driven red by `structure-conjunct-11-gap-owner-unchecked`. That row and the three consent rows
(`consent-screen-names-only-the-caller`, `the-consent-screen-drops-an-invalid-signature`,
`the-consent-screen-names-one-party`) were re-recorded against the moved lines.

`recorded` 526 → 528.
## Probes run by hand and never recorded — /pending 685, 686, 690 and P04.S04/P05.S01 (/pending 637, 700)

Each fix below was red-proved when it landed, in a ledger or a plan, and none left a row here. These
are those proofs made replayable: each patch is one hunk in one file, expressing the item's own
defect against the tree this section was written on, and each was replayed with
`./build/redproof.sh <name>` before it was recorded.

| Row | Check that fired | What it said |
|---|---|---|
| `status-carries-the-token` — `/api/status` carries the token again — any caller holding the session reads it back, and the defect /pending 685 closed was exactly a status read that handed it out (/pending 685, v1.167.0) | `go test ./internal/server/ -run TestStatusNeverCarriesTheToken -count=1`, tier 1 | "GET /api/status carries the token" |
| `the-session-door-lets-status-through` — `requireSession` lets a stranger read `/api/status` — the read that listed SSH key paths and ran first-run setup for any local process (/pending 685, ADR-054) | `go test ./internal/server/ -run TestStatusNeverCarriesTheToken -count=1`, tier 1 | "GET /api/status to a stranger = 200" |
| `a-traded-launch-key-is-not-retired` — a traded launch key stays good — a fragment left in browser history opens a second session (/pending 685) | `go test ./internal/server/ -run TestALaunchKeyTradesOnce -count=1`, tier 1 | "second trade of the same key = 200, want 403" |
| `any-launch-key-trades` — a key nobody minted trades for the token (/pending 685) | `go test ./internal/server/ -run TestALaunchKeyTradesOnce -count=1`, tier 1 | "second trade of the same key = 200, want 403" |
| `a-windowless-handoff-gets-no-key` — a hand-off with no document answers "window" and no launch key, so the window it opens has no way to get the token (/pending 685) | `go test ./internal/server/ -run TestAWindowlessHandoffGetsAKeyForThisInstance -count=1`, tier 1 | "a hand-off with no document = 200/"window" launch=false" |
| `an-untraded-launch-key-never-expires` — the launch key's TTL is ignored — a key minted for a window that never opened trades forever (/pending 685) | `go test ./internal/server/ -run TestAnUntradedKeyExpires -count=1`, tier 1 | "an expired key traded: 200, want 403" |
| `the-launch-fragment-stays-in-the-address-bar` — the launch key is traded while it is still in the address bar, so a reload or a bookmark replays a spent key (/pending 685) | `node --test test/jsdom/launchkey.test.mjs`, tier 2 | "actual: '#k=the-launch-key'" |
| `the-traded-token-is-not-kept` — the traded token is not kept where a reload of the tab finds it (/pending 685) | `node --test test/jsdom/launchkey.test.mjs`, tier 2 | "not ok 3 - the token is kept where a reload of this tab finds it" |
| `the-launch-screen-leaves-the-page-live` — the open-Nib-again screen goes up over a page that still takes focus and clicks (/pending 685, review R7-3) | `node --test test/jsdom/launchnone.test.mjs`, tier 2 | "menubar is still reachable behind the screen" |
| `a-termination-label-is-not-compared` — `VerifyAgainst` never compares a termination's unsigned label with the anchor's id — ceremony A's valid end state verifies against ceremony B (/pending 686, v1.166.7) | `go test ./internal/ceremony/ -run TestATerminationIsRefusedWhenItsLabelNamesAnotherCeremony -count=1`, tier 1 | "verified against ceremony" |
| `an-end-state-labelled-for-another-ceremony-is-filed` — the same defect at the receive path: a relabelled end state is accepted and written, write-once, into the other ceremony's folder (/pending 686, v1.166.7) | `go test ./internal/server/ -run TestAnEndStateLabelledForAnotherCeremonyIsNotAccepted -count=1`, tier 1 | "was accepted — its save writes it into" |
| `the-dht-fetch-drops-the-doors-refusal` — the fetch calls the switch's door and throws its refusal away — the candidate feed reaches the DHT with remote rendezvous OFF (/pending 690, ADR-011) | `go test ./internal/server/ -run TestTheCandidateFeedHonoursTheRendezvousSwitch -count=1`, tier 1 | "the candidate feed sent 1 datagram(s) to a DHT node" |
| `the-pre-hop-pull-drops-the-doors-refusal` — the same dropped refusal, reached from the pre-hop party's end-state pull — the second of /pending 690's three roads (/pending 690, ADR-011) | `go test ./internal/server/ -run TestThePreHopEndStatePullHonoursTheRendezvousSwitch -count=1`, tier 1 | "the pre-hop end-state pull sent" |
| `the-dht-publish-ignores-the-switch` — the publish goes around the switch's door — the round's end state is published to strangers with remote rendezvous OFF (/pending 690, ADR-011) | `go test ./internal/server/ -run TestTheRoundsEndStatePublishHonoursTheRendezvousSwitch -count=1`, tier 1 | "the round's end-state publish sent 1 datagram(s) to a DHT node" |
| `a-fourth-road-to-the-dht` — a DHT verb called outside `dhtPublish`/`dhtFetch` — how three roads went around the switch (/pending 690, ADR-009) | `go test ./internal/server/ -run TestTheDHTVerbsHaveExactlyOneDoorEach -count=1`, tier 1 | "rz.Fetch must be called from dhtFetch and nowhere else" |
| `ua-lang-only-walk-emits-content` — the lang-only walk records drawing events — an inline image in a Type 3 glyph reads as uncovered content, a false FAIL of 7.1 t3 on an ordinary tagged page (P04.S04, v1.148.0) | `go test ./internal/uacheck/ -run TestADrawnPatternAndGlyphContributeNoSubjectAndNoEvent -count=1`, tier 1 | "operator #28 `BI … EI` (inline image)" — veraPDF makes no content item there" |
| `ua-tagged-content-is-any-mcid` — `taggedContent` counts any resolved `/MCID` as tagged, without asking whether its element reaches the structure tree root — a detached element passes 7.1 t3 (P04.S04, v1.148.0) | `go test ./internal/uacheck/ -run TestAnMCIDIsNotTaggedContentUntilItReachesTheRoot -count=1`, tier 1 | "an element detached from the structure tree: 7.1 t3 = pass" |
| `ua-lang-only-does-not-enter-a-form` — `langOnly` stops at a form XObject boundary — a form drawn from a pattern or a glyph procedure reads as semantic content (P04.S04, v1.148.0) | `go test ./internal/uacheck/ -run TestADrawnPatternAndGlyphContributeNoSubjectAndNoEvent -count=1`, tier 1 | "form-in-pattern: a drawing operator inside a nested stream reached the content events" |
| `ua-annot-exclusion-drops-widget` — 7.18.1 t1's exclusion list loses its `Widget` arm (a P05.S01 survivor until the review added the fixture) (P05.S01, v1.149.0) | `go test ./internal/uacheck/ -run TestTheAnnotationRulesAgreeWithWhatVeraPDFMeasured -count=1`, tier 1 | "a visible widget with no /StructParent, excluded from t1: 7.18.1 t1 = fail" |
| `ua-annot-exclusion-drops-printermark` — 7.18.1 t1's exclusion list loses its `PrinterMark` arm (a P05.S01 survivor until the review added the fixture) (P05.S01, v1.149.0) | `go test ./internal/uacheck/ -run TestTheTypedAnnotationRulesAgreeWithWhatVeraPDFMeasured -count=1`, tier 1 | "an untagged printer's mark: 7.18.1 t1 = fail" |

**Two of /pending 685's probes became different rows than they were.** "`requireSession` skips GETs"
cannot be a row: with every GET let through, `TestEveryRouteIsBehindTheSessionOrNamed` opens the
window stream as a stranger and waits on it until the package timeout — a hang, not a red. The row
narrows it to the read the fix was about (`the-session-door-lets-status-through`). And "any key
trades" fires at the second-trade assertion, not the unminted-key one, because the retired key is
then itself "any key"; the test is `Fatalf`, so the line after it never runs. Both still go red for an
assertion about the defect, which is what a row has to show.

**/pending 690's three roads share two doors**: the candidate feed and the pre-hop end-state pull
both reach the DHT through `dhtFetch`, so their two rows carry one patch and name different checks.

**What from PLAN-ua-coverage.md is still prose.** P04.S04's ten-plus-three and P05.S01's seventeen
were recorded in the plan's slice pins and the seam inventory (`instruments/ua-coverage.md`), which
live in the project's memory rather than this repository. Five are now rows: the lang-only walk's
event suppression (now ONE door, `emit`), its descent into a form, `taggedContent`'s root check, and
the `Widget` and `PrinterMark` arms of 7.18.1 t1's exclusion list. **Measured while recording them:**
removing the `langOnly` return in `emit` is caught by one unit test
(`TestADrawnPatternAndGlyphContributeNoSubjectAndNoEvent`, the inline-image and unresolvable-XObject
arms) and by the real-producer corpus (`pdflatex/tagged.pdf`, 7.1 t3), and by nothing else in the
package. The per-stream lang-walk memo (a cost, which a replay would judge by a clock), P05.S01's other
survivors-turned-tests (t2's exemption guard, `missed` → CannotCheck for both new clauses, the crop
box's upper-right half, the role map's CannotCheck, `annotElement`'s definite-versus-refusal split),
P05.S01's **declared survivor** — a non-dict `/Annots` entry, which pdfcpu's reader deletes before any
rule sees it, so no file can reach the arm — and P06.S05's 21 targeted and 5 blind mutations (the
scratch harness's M01–M22, B1–B5) remain proven once and not replayable. Each can still become a row
one `.sh` + `.patch` pair at a time.

`recorded` 526 → 546.

## Index — replayable rows the ledger described without naming them (/pending 637, 700)

Fifty-five `test/redproofs/` rows were recorded as a `.sh` + `.patch` pair while the section that
described them named the code under test (`runContinuousPagenum`, say) or quoted a title rather than the
row, so `./build/redproof.sh <name>` had a name no reader of this file was ever given.
`TestEveryReplayableRowIsNamedInTheLedger` now fails on a row the file does not name. Each line below
is generated from its own `.sh` — the title in its header comment, its `PROVE` and its `EXPECT` — so it
says what the replay asserts, not what a summary remembers.

| Row | Check that fired | What it said |
|---|---|---|
| `a-contribution-repaints-an-earlier-block` — A signature repaints a mark already signed for (/pending 302, v1.117.212) | `./build/uirepro.sh`, tier 3 | "inside the five EARLIER blocks" |
| `a-folder-filling-writer-arrives-with-no-door-and-no-exemption` — a sixth folder-filling writer arrives asking neither question (/pending 569, ADR-009, v1.135.x) | `go test . -run TestEveryFolderFillingWriterAsksWhetherItIsAboutToWriteItsOwnSource -count=1`, tier 1 | "creates a destination folder and fills it with derived names" |
| `a-split-part-is-private-from-one-door-only` — a split part's mode depends on which surface produced it (/pending 570, v1.135.x) | `go test ./internal/server/ -run TestASplitPartIsReadableByTheAccountTheUserGaveItTo -count=1`, tier 1 | "a part written by the GUI is" |
| `a-stranger-renews-the-dht-hold` — A stranger's announcement renews the arm's DHT hold (P07.S05e, v1.117.207) | `go test ./internal/server/ -run TestTheDHTHoldRenewsOnEvidenceAndLapsesWithout`, tier 1 | "a stranger's announcement renewed the DHT hold" |
| `an-authored-field-announces-nothing` — an authored field announces nothing (/pending 476) | `./build/uirepro.sh`, tier 3 | "no /TU was written at all" |
| `announced-transport-ignored` — The announced transport ignored (ADR-010) | `go test ./internal/server/ -run TestAQUICArmedPeerIsDialledOverQUIC`, tier 1 | "the candidate's transport is" |
| `arm-releases-before-it-has-heard` — An arm that is watching but has heard nothing YET releases (P07.S05e, v1.117.207) | `go test ./internal/server/ -run TestAnArmThatIsWatchingButHasHeardNothingStillHolds`, tier 1 | "has not heard its peer YET" |
| `arrival-gate-ignores-the-document-bytes` — the arrival gate never looks at the document's bytes (P08.S03, C04, v1.117.328) | `go test ./internal/server/ -run TestAnUnsignedArrivalIsAnchoredToItsOwnRecord -count=1`, tier 1 | "ADMITTED a different document" |
| `attestation-tag-skew-is-invisible` — The fourth skew surface, and the silent one (P07.S09c, D32, v1.117.227) | `go test ./internal/p2p/ -run TestANewerAttestationTagIsLegibleAsASkewRatherThanAsSilence`, tier 1 | "reports TagVersion 0, want 1" |
| `block-falls-off-the-page` — A block that draws nothing a reader can see (/pending 302, v1.117.212) | `./build/uirepro.sh`, tier 3 | "changed no pixel on the page it placed its block on" |
| `block-frame-draws-but-text-does-not` — A signature block with a frame and no attestation (/pending 305, v1.117.214) | `./build/uirepro.sh`, tier 3 | "the attestation text is not" |
| `block-index-counts-non-signers` — A block's index counts non-signing roster entries (P07.S06, v1.117.210) | `go test ./internal/p2p/ -run TestTheBlockIndexIsTheRosterPositionNotASignatureCount`, tier 1 | "burning a block slot" |
| `block-is-drawn-white-on-white` — The signature block, drawn white on white (/pending 305, v1.117.214) | `./build/uirepro.sh`, tier 3 | "drew nothing visible on it" |
| `block-line-stack-overflows-its-frame` — The attestation runs into its own frame (/pending 305, v1.117.214) | `./build/uirepro.sh`, tier 3 | "running into its own frame" |
| `block-lines-share-one-baseline` — Five attestation lines on one baseline (/pending 305, v1.117.214) | `./build/uirepro.sh`, tier 3 | "not laid out one line per row of the block" |
| `block-placed-but-never-drawn` — The block is placed and never drawn (P07.S06, v1.117.210) | `go test ./internal/p2p/ -run TestABlockIsActuallyDRAWNWhereItWasPlaced`, tier 1 | "never drawn" |
| `blocks-overlap-and-the-ink-does-not-fill` — An appearance that fills half its own rectangle (/pending 302, v1.117.212) | `./build/uirepro.sh`, tier 3 | "of its own widget rect" |
| `bootstrap-flag-only-on-success` — bootstrapDone is set only when the bootstrap SUCCEEDS (P07.S05d, v1.117.203) | `go test ./internal/server/ -run TestTheBootstrapDoorSetsItsFlagEvenWhenTheBootstrapFAILS`, tier 1 | "gated forever on the machine that most needs it" |
| `browse-burns-its-window` — The browse's early exit removed | `go test ./internal/server/ -run TestABrowseStopsOnceTheLinkGoesQuiet`, tier 1 | "after hearing its answer" |
| `candidate-feed-skips-the-lan-window` — The candidate feed fetches before the link has answered (P07.S05d, v1.117.203) | `go test ./internal/server/ -run TestTheFeedDoesNotTouchTheDHTInsideTheLANWindow`, tier 1 | "reached the DHT" |
| `capacity-read-off-the-wrong-party` — Every party signs in party 1's capacity (P07.S07a, v1.117.216) | `go test ./internal/p2p/ -run TestACapacityRendersOnlyForThePartyThatHasOne`, tier 1 | "the entry is being read by the wrong index" |
| `ceremony-block-names-one-neighbour` — A ceremony block that names one neighbour (P07.S07a, C09, v1.117.216) | `go test ./internal/p2p/ -run TestNineBlocksNameNinePartiesAndNotOneOfThemIsNibUser`, tier 1 | "names one neighbour inside a ceremony" |
| `ceremony-recital-defaults-instead-of-refusing` — Nib invents the sentence the parties are bound by (P07.S07b, v1.117.219) | `go test ./internal/p2p/ -run TestACeremonySignatureWithNoRecitalIsRefusedRatherThanDefaulted`, tier 1 | "a ceremony hop with no recital signed anyway" |
| `ceremony-signature-signs-the-typed-intent` — Each hop signs its own sentence (P07.S07b, C15, v1.117.219) | `go test ./internal/p2p/ -run TestAPartysTypedIntentIsDiscardedInsideACeremony`, tier 1 | "the signed /Reason carries what this party typed" |
| `content-anchor-refuses-an-honest-signed-hop` — the content anchor runs on signed arrivals too (P08.S03, C04, v1.117.328) | `go test ./internal/server/ -run TestAnUnsignedArrivalIsAnchoredToItsOwnRecord -count=1`, tier 1 | "refused a SIGNED arrival" |
| `decline-branch-records-nobody` — the decline branch ends the ceremony and records nobody (P08.S05e, v1.117.322) | `go test ./internal/server/ -run TestTheDeclineBranchRecordsWhoEndedIt -count=1`, tier 1 | "does not record WHICH party" |
| `dht-hold-never-lapses` — The DHT hold renews from now instead of from the last sighting (P07.S05e, v1.117.207) | `go test ./internal/server/ -run TestTheDHTHoldRenewsOnEvidenceAndLapsesWithout`, tier 1 | "the hold never lapsed" |
| `dial-side-never-reconciles-its-invitation` — C17 at the door nobody checked (P07.S07b, v1.117.219) | `go test ./internal/server/ -run TestTheDialSideAlsoRoutesThroughTheArrivalCheck`, tier 1 | "never reconciles its invitation against the document" |
| `discover-verdict-order` — `nib discover`'s verdict checks Sent before Own | `go test ./internal/cli/ -run TestNothingSentIsDiagnosedBeforeNothingReturned`, tier 1 | "the verdict does not say so" |
| `disjoint-protocol-stays-a-tls-alert` — A version difference reported as a network failure (P07.S09c, D32, v1.117.227) | `go test ./internal/p2p/ -run TestADisjointProtocolIsASentenceNotATLSAlert`, tier 1 | "a raw TLS alert on the connect path" |
| `every-block-on-the-last-page` — Every block stacks on the last page, indexed by a signature count (P07.S06, v1.117.210) | `go test ./internal/p2p/ -run TestEveryBlockLandsOnItsOwnAllocatedPageAndInsideIt`, tier 1 | "is on page" |
| `invitation-does-not-carry-the-recital` — The reconciliation passes and the recital is empty (P07.S07b, v1.117.219) | `go test ./internal/ceremony/ -run TestTheInvitationCarriesTheRecordsRecital`, tier 1 | "the signing path reads the recital from the invitation" |
| `invitation-recital-is-not-compared` — A recital nothing reconciles (P07.S07b, C17, v1.117.219) | `go test ./internal/ceremony/ -run TestAnInvitationWhoseRecitalDiffersIsRefusedByName`, tier 1 | "an invitation whose recital differs from the record's was accepted" |
| `l3roster-drops-the-display-fields` — The signing roster drops what the block needs (P07.S07a, v1.117.216) | `go test ./internal/server/ -run TestTheInvitationsLabelsAndCapacitiesReachTheSigningRoster`, tier 1 | "a label dropped here is a block that says" |
| `lan-found-peer-races-a-timer` — A peer found on the link still races a two-second timer (P07.S05d, v1.117.203) | `go test ./internal/server/ -run TestALANFoundPeerHoldsTheDHTPastTheBrowseWindow`, tier 1 | "reached the public DHT" |
| `law-figure-declared-in-the-tunable-block` — The punch ceiling moves into the tuning block (P07.S09a, D33, v1.117.223) | `go test ./internal/server/ -run TestNeitherLawFigureIsReachableFromTheTunableBlock`, tier 1 | "That figure is LAW" |
| `law-figure-drifts-away-from-its-structure` — A law figure that has left home without arriving anywhere (P07.S09a, v1.117.223) | `go test ./internal/server/ -run TestTheLawFiguresLiveWithTheStructureTheyBound`, tier 1 | "D33's split puts it with the STRUCTURE it bounds" |
| `law-figure-hand-copied-into-the-tunable-block` — A law figure an operator can edit (P07.S09a, D33, v1.117.223) | `go test ./internal/server/ -run TestNeitherLawFigureIsReachableFromTheTunableBlock`, tier 1 | "reachable from the tunable block by hand-copy" |
| `loopback-bind-announced` — The loopback rule removed from `startAnnouncing` | `go test ./internal/server/ -run TestALoopbackBindIsNotAnnouncedOnTheLink`, tier 1 | "is loopback and was announced" |
| `ordinary-document-called-a-ceremony-of-nobody` — A ceremony of nobody on every ordinary co-sign (P07.S10, v1.117.231) | `go test ./internal/cli/ -run TestVerifyOnAnOrdinaryDocumentSaysNothingAboutCeremonies`, tier 1 | "was described as having one" |
| `panel-accuses-the-parties-over-a-tag-skew` — The panel accuses over an upgrade (P07.S09c, D32, v1.117.227) | `./build/jsdomtest.sh`, tier 2 | "was reported as not being one proceeding" |
| `panel-drops-the-first-signer` — Eight rows for nine signatures (P07.S07c, C09/C14, v1.117.221) | `./build/jsdomtest.sh`, tier 2 | "attestation row(s) for 9 signatures" |
| `proceeding-denominator-counts-rows-drawn` — A denominator that counts the panel's own rows (P07.S07c, v1.117.221) | `./build/jsdomtest.sh`, tier 2 | "the denominator is not the 10 signatures Go reports" |
| `punch-budget-per-ceremonyid-not-per-side` — A law figure emitted twice per side (P07.S09b, D33, v1.117.225) | `go test ./internal/server/ -run TestBothPunchLoopsOfOneHopSpendOneBudget`, tier 1 | "hold DIFFERENT packet budgets" |
| `punch-drops-are-never-reported` — Drop-and-report, without the report (P07.S09b, D33, v1.117.225) | `go test ./internal/server/ -run TestAnExhaustedBudgetReachesTheDiagnosis`, tier 1 | "reports nothing to the user" |
| `quote-rect-has-a-second-rule` — A quote route sizes the block by its own rule (P07.S06, v1.117.210) | `go test ./internal/server/ -run TestEveryQuoteRouteSizesFromTheOneDoor`, tier 1 | "sizes its block by some other rule" |
| `sighting-inherits-the-answer-rate-limit` — The link sighting is reported below the answer rate limit (P07.S05e, v1.117.207) | `go test ./internal/server/ -run TestTheSightingIsReportedBeforeTheAnswerRateLimit`, tier 1 | "the hook is BELOW the answer rate limit" |
| `split-compares-path-strings-not-file-identity` — the self-overwrite check compares path strings, so a link walks straight past it (/pending 569, v1.135.x) | `go test ./internal/cli/ -run TestASplitSeesThroughASymlinkToItsOwnInput -count=1`, tier 1 | "sent the part through it" |
| `split-writes-over-its-own-input` — a split part silently replaces the document it was cut from (/pending 569, v1.135.x) | `go test ./internal/cli/ -run TestASplitNeverWritesOverTheDocumentItIsSplitting -count=1`, tier 1 | "the split overwrote the document it was splitting" |
| `the-gui-split-does-not-know-its-own-documents-path` — the GUI split has no source to compare against, so it replaces the open document's own file (/pending 569, v1.135.x) | `go test ./internal/server/ -run TestTheGUISplitNeverWritesOverTheDocumentItIsSplitting -count=1`, tier 1 | "replaced the open document's own file" |
| `two-party-verdict-over-a-nine-party-deed` — A nine-party deed described as a private exchange (P07.S07c, C09, v1.117.221) | `./build/jsdomtest.sh`, tier 2 | "described as a mutual exchange between two people" |
| `unfinished-ceremony-exits-zero` — A script waved through a half-signed deed (P07.S10, v1.117.231) | `go test ./internal/cli/ -run TestVerifyNamesWhoHasNotSignedAndExitsNonZero`, tier 1 | "exited 0 on a ceremony four obliged parties never signed" |
| `unlabelled-party-falls-back-to-the-constant` — The fallback invents a person (P07.S07a, v1.117.216) | `go test ./internal/p2p/ -run TestAnUnlabelledPartyFallsBackToItsFingerprintAndNeverToAConstant`, tier 1 | "the fallback is the constant" |
| `verify-says-nothing-about-the-ceremony` — valid (5 signer(s)), and nothing else (P07.S10, v1.117.231) | `go test ./internal/cli/ -run TestVerifyNamesWhoHasNotSignedAndExitsNonZero`, tier 1 | "does not say how many of the roster have signed" |
| `waiting-arm-says-nothing` — a waiting arm says nothing (/pending 349, v1.117.309) | `./build/jsdomtest.sh`, tier 2 | "the blank wait is what the user got" |
| `a-launch-after-close-keeps-the-old-documents` — A launch after the last window closed keeps what that window held (ADR-085, v1.183.0) | `go test ./internal/server/ -count=1 -run TestALaunchAfterTheLastWindowClosedStartsFresh`, tier 1 | "came back" |
| `every-launch-closes-the-open-documents` — Every launch ends the session, window or no window (ADR-085, v1.183.0) | `go test ./internal/server/ -count=1 -run TestALaunchWhileAWindowIsOpenClosesNothing`, tier 1 | "closed documents under an open window" |
| `the-last-window-going-closes-its-documents` — The documents are closed when the last window goes, so a reload comes back empty (ADR-085, v1.183.0) | `go test ./internal/server/ -count=1 -run TestAReloadKeepsItsDocuments`, tier 1 | "a refresh closed" |
| `quit-leaves-the-record-to-the-window-stream` — Quit leaves the resume record to a handler the exit cuts off (ADR-085, v1.183.0) | `go test ./internal/server/ -count=1 -run TestQuitRecordsBeforeItExits`, tier 1 | "by the time Quit answered" |
| `an-empty-session-overwrites-the-resume-record` — A window that closes with nothing open erases the session before it (ADR-085, v1.183.0) | `go test ./internal/server/ -count=1 -run TestTheLastWindowGoingRecordsWhatWasOpen`, tier 1 | "replaced the record" |
| `a-drag-on-text-pans-the-page` — A drag that starts on a run of text moves the page (drag to pan, v1.183.0) | `./build/jsdomtest.sh`, tier 2 | "text can no longer be selected" |
| `an-armed-tool-loses-its-press-to-the-pan` — A drag with a drawing tool armed moves the page as well (drag to pan, v1.183.0) | `./build/jsdomtest.sh`, tier 2 | "scrolled the page instead of drawing" |
| `an-open-window-never-hears-a-launch` — The open window is never told of a launch's document (ADR-086, v1.184.0) | `go test ./internal/server/ -count=1 -run TestALaunchWhileAWindowIsOpenIsPushedToThatWindow`, tier 1 | "stays on its old tabs" |
| `a-launch-opens-a-second-window-over-an-open-one` — A launch is told to open a window although one is open (ADR-086, v1.184.0) | `go test ./internal/server/ -count=1 -run TestALaunchWhileAWindowIsOpenIsPushedToThatWindow`, tier 1 | "opens a second window" |
| `one-window-per-file-opened-together` — Each of several launches opens its own window (ADR-086, v1.184.0) | `go test ./internal/server/ -count=1 -run TestALaunchWaitsForAWindowAlreadyOnItsWay`, tier 1 | "one window per file" |
| `a-queued-document-outlives-its-session` — A document queued while locked opens in the next session (ADR-086, v1.184.0) | `go test ./internal/server/ -count=1 -run TestAQueuedDocumentDoesNotOutliveItsSession`, tier 1 | "opens beside it" |
| `a-reload-reopens-the-launch-document` — A reload brings back the document the launch opened (ADR-086, v1.184.0) | `node --test test/jsdom/handoffpush.test.mjs`, tier 2 | "still in the address" |
| `a-bar-button-shows-its-word` — A toolbar button shows its word beside its icon (ADR-087, v1.185.0) | `node --test test/jsdom/toolbaricons.test.mjs`, tier 2 | "shows a word in the bar" |
| `the-undo-button-ignores-server-history` — The Undo button is off although the server has history (ADR-087, v1.185.0) | `node --test test/jsdom/toolbaricons.test.mjs`, tier 2 | "the mouse has no way to undo" |
| `an-armed-tool-is-not-named-in-the-bar` — An armed tool is not named in the bar (ADR-087, v1.185.0) | `node --test test/jsdom/toolbaricons.test.mjs`, tier 2 | "the bar says nothing" |
| `the-zoom-level-shows-a-background-document` — The zoom level shows a background document's zoom (ADR-087, v1.185.0) | `node --test test/jsdom/toolbaricons.test.mjs`, tier 2 | "now shows ITS zoom" |
| `a-cell-attribute-is-never-written` — A table attribute edit copies the attribute object and writes nothing into it (ADR-119, v1.202.0) | `go test ./internal/pdfops/ -count=1 -run TestACellEditNeverWritesThroughASharedAttributeObject`, tier 1 | "want 2 and 1, both Column" |
| `a-named-header-cell-gets-no-identifier` — A header cell a data cell names is given no /ID (ADR-119, v1.202.0) | `go test ./internal/uacheck/ -count=1 -run TestATableCorrectedByCellEditsIsJudgedAsVeraPDFJudgesIt`, tier 1 | "every data cell naming its headers: 7.5 t2 reports" |
| `a-header-of-another-table-heads-a-cell` — A cell may name a header cell of another table (ADR-119, v1.202.0) | `go test ./internal/pdfops/ -count=1 -run TestACellEditThatDoesNotDescribeTheTableIsRefused`, tier 1 | "a header of another table" |
| `an-idtree-entry-widens-no-limit` — An identifier enters a nested /IDTree and no /Limits is widened to it (ADR-119, v1.202.0) | `go test ./internal/pdfops/ -count=1 -run TestAnIDTreeEntryWidensEveryLimitOnItsWayDown`, tier 1 | "/Limits read" |
| `set-spans-sends-only-the-column-span` — Set spans sends the column span and drops the row span (ADR-119, v1.202.0) | `node --test test/jsdom/tagedit.test.mjs`, tier 2 | "the edits sent are not the ones the controls describe" |
| `removing-tags-leaves-the-ids-in-a-form` — Removing a tree leaves the marked-content ids inside a form XObject (ADR-120, v1.203.0) | `go test ./internal/pdfops/ -count=1 -run TestRemovingTheTreeLeavesAnUntaggedDocumentThatDrawsTheSame`, tier 1 | "still carry an id" |
| `removing-tags-leaves-an-annotations-key` — Removing a tree leaves an annotation's /StructParent (ADR-120, v1.203.0) | `go test ./internal/pdfops/ -count=1 -run TestRemovingTheTreeLeavesAnUntaggedDocumentThatDrawsTheSame`, tier 1 | "still name a /ParentTree row" |
| `removing-tags-takes-the-opener-and-leaves-the-emc` — Removing a tree takes each opener and leaves its EMC (ADR-120, v1.203.0) | `go test ./internal/pdfops/ -count=1 -run TestRemovingTagsTakesOnlyTheBrackets`, tier 1 | "the page now draws" |
| `remove-all-tags-does-not-ask` — Remove all tags goes ahead when the question is declined (ADR-120, v1.203.0) | `node --test test/jsdom/tagedit.test.mjs`, tier 2 | "a declined removal was sent" |
| `a-single-ruled-row-is-proposed-as-a-table` — A single ruled row of boxes is proposed as a table (ADR-121, v1.204.0) | `go test ./internal/pdfops/ -count=1 -run TestWhatIsNotARegularRuledGridIsNotATable`, tier 1 | "a strip of one row: the drawing changed the proposal" |
| `a-grid-with-a-merged-cell-is-proposed-as-a-table` — A ruled grid with a merged cell is proposed as a regular table (ADR-121, v1.204.0) | `go test ./internal/pdfops/ -count=1 -run TestWhatIsNotARegularRuledGridIsNotATable`, tier 1 | "a grid with a merged cell: the drawing changed the proposal" |
| `a-header-cell-is-committed-with-no-scope` — A proposed header cell is committed with no /Scope (ADR-121, v1.204.0) | `go test ./internal/pdfops/ -count=1 -run TestACommittedTableReadsBackNested`, tier 1 | "the committed table reads" |
| `a-declined-table-is-written-as-a-table` — A table the reviewer says is not one is refused instead of written as paragraphs (ADR-121, v1.204.0) | `go test ./internal/pdfops/ -count=1 -run TestATableReviewedAsNotOneIsWrittenAsParagraphs`, tier 1 | "a table and its rows keep their type" |
| `a-near-empty-grid-is-proposed-as-a-table` — A near-empty ruled grid is proposed as a table (ADR-123, v1.205.1) | `go test ./internal/pdfops/ -count=1 -run TestAGridWithFewerThanAQuarterOfItsCellsFilledIsNotATable`, tier 1 | "two cells of nine: the grid changed the proposal" |
| `an-image-in-a-form-is-proposed-as-a-figure` — An image a form XObject draws is proposed as a Figure, which the commit cannot bracket (ADR-122) | `go test ./internal/pdfops/ -count=1 -run TestWhatIsNotAPictureToDescribeIsNotAFigure`, tier 1 | "proposed 1 figure(s)" |
| `a-figure-is-written-with-no-description` — The commit writer writes a Figure with a blank description (ADR-122) | `go test ./internal/pdfops/ -count=1 -run TestTheWriterWritesNoFigureWithoutADescription`, tier 1 | "was answered <nil>" |
| `a-kept-figure-is-also-declared-an-artifact` — A kept figure is bracketed as an artifact as well as a Figure (ADR-122) | `go test ./internal/pdfops/ -count=1 -run TestAKeptFigureIsContentAndAnIgnoredOneAnArtifact`, tier 1 | "is not inside its own sequence" |
| `an-inline-image-is-bracketed-at-its-own-span` — An ignored inline image is bracketed at its own span, which pdfcpu refuses (ADR-122) | `go test ./internal/pdfops/ -count=1 -run TestAnIgnoredInlineImageCommitsAsAnArtifact`, tier 1 | "corrupt BI expression" |
| `a-figure-naming-a-covered-image-is-committed` — A figure whose operator a fresh read does not find uncovered is committed (ADR-122) | `go test ./internal/pdfops/ -count=1 -run TestAFigureThatIsNotWhereItWasProposedIsStale`, tier 1 | "want the stale refusal" |
| `a-deleted-tags-kid-keeps-the-deleted-tag-as-its-parent` — A deleted tag's element kid still names the deleted tag as its /P (ADR-124) | `go test ./internal/pdfops/ -count=1 -run TestADeletedElementsKidsTakeItsPlace`, tier 1 | "the re-homed paragraph's /P is" |
| `a-deleted-tags-annotation-entry-still-names-it` — A deleted tag's annotation keeps a /ParentTree entry naming the deleted tag (ADR-124) | `go test ./internal/pdfops/ -count=1 -run TestEverySlotThatNamedTheDeletedElementNamesItsParent`, tier 1 | "the annotation's entry names" |
| `a-top-level-tag-holding-content-is-deleted` — A top-level tag that holds content itself is deleted (ADR-124) | `go test ./internal/pdfops/ -count=1 -run TestADeleteThatWouldBreakTheTreeIsRefused`, tier 1 | "a top-level element that holds content: err =" |
| `an-indirect-parent-tree-row-is-replaced-not-updated` — A /ParentTree row written as its own object is replaced by a direct array (ADR-124) | `go test ./internal/pdfops/ -count=1 -run TestEverySlotThatNamedTheDeletedElementNamesItsParent`, tier 1 | "rather than updated where it lives" |
| `a-deleted-tags-integer-mcid-moves-to-another-page` — A deleted tag's integer MCID is kept as an integer under a parent on another page (ADR-124) | `go test ./internal/pdfops/ -count=1 -run TestAnIntegerMCIDStaysAnIntegerOnlyOnTheNewParentsPage`, tier 1 | "owns /MCID 1 and names no page" |
| `delete-this-tag-sends-the-artifact-edit` — Delete this tag sends the artifact edit (ADR-124) | `node --test test/jsdom/tagedit.test.mjs`, tier 2 | "the edit sent is not a delete of the selected element" |
| `part-of-an-artifact-sequence-is-taken` — Part of content the page marks as one piece of decoration is taken by a region (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestARegionMakesAWholeArtifactSequenceContent`, tier 1 | "a region over half an artifact sequence was answered" |
| `a-marked-sequence-is-nested-inside-an-artifact` — A region writes a marked sequence inside the artifact it took (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestARegionMakesAWholeArtifactSequenceContent`, tier 1 | "the artifact's opener was not rewritten in place" |
| `a-region-figure-is-written-with-no-description` — A region writes a Figure with no description (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestARegionThatCannotBeWrittenIsRefused`, tier 1 | "a figure with no description" |
| `a-region-brackets-content-a-form-draws` — A region brackets, on the page, content a form XObject draws (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestARegionThatCannotBeWrittenIsRefused`, tier 1 | "bare content a form draws" |
| `a-named-piece-takes-the-ground-under-it` — A ticked piece takes the ground painted under the page with it (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestPiecesNamesExactlyWhatIsTaken`, tier 1 | "took the ground under the page with it" |
| `a-ground-joins-the-page-into-one-drawing` — A ground painted under the page joins everything on it into one drawing (ADR-125) | `go test ./internal/pdfops/ -count=1 -run TestTheUntaggedReaderSaysWhatAFormDrawsAndWhatIsDecoration`, tier 1 | "a ground, a grid, a curve and a lone rule list as" |
| `tag-selected-sends-every-listed-piece` — Tag selected sends every listed piece, not the ticked ones (ADR-125) | `node --test test/jsdom/taguntagged.test.mjs`, tier 2 | "the edit sent is not one region of the two ticked pieces" |
| `a-promotion-takes-a-slot-another-tag-owns` — A promotion takes a /ParentTree slot that names another tag (ADR-126) | `go test ./internal/pdfops/ -count=1 -run TestASlotThatNamesAnotherElementIsLeftAndDoesNotRefuseThePromotion`, tier 1 | "slot 1 named element 20 and still does" |
| `a-promotion-of-nothing-is-applied` — A promotion with no inline tag to number is applied (ADR-126) | `go test ./internal/pdfops/ -count=1 -run TestAPromotionIsRefusedWhereThereIsNothingToPromote`, tier 1 | "a second promotion: err = <nil>" |
| `a-promoted-tag-is-put-last-in-its-parent` — A promoted tag is listed last in its parent, not where it was written (ADR-126) | `go test ./internal/pdfops/ -count=1 -run TestAPromotedElementTakesItsPlaceInItsParentsKByReference`, tier 1 | "in that order" |
| `make-inline-tags-editable-names-the-selected-tag` — Make inline tags editable sends an edit naming the selected tag (ADR-126) | `node --test test/jsdom/tagpromote.test.mjs`, tier 2 | "the button did not send exactly one promote edit that names no element" |
| `a-standard-type-is-remapped` — A role map edit remaps a standard structure type (ADR-127) | `go test ./internal/pdfops/ -count=1 -run TestARoleMapEditThatCannotBeAppliedIsRefused`, tier 1 | "a standard type as the name: err = <nil>" |
| `a-mapping-tags-still-use-is-removed` — A mapping is removed while tags are still typed with its name (ADR-127) | `go test ./internal/pdfops/ -count=1 -run TestARoleMapEditThatCannotBeAppliedIsRefused`, tier 1 | "removing a mapping two tags use: err = <nil>" |
| `a-role-name-is-escaped-twice` — A role map key is escaped by hand before pdfcpu escapes it (ADR-127) | `go test ./internal/pdfops/ -count=1 -run TestARoleMapEditSetsReplacesAndRemovesOneMapping`, tier 1 | "mapping an unmapped type: the elements read" |
| `choosing-in-the-role-picker-applies` — Choosing in a role map row's picker applies the mapping (ADR-127) | `node --test test/jsdom/tagrolemap.test.mjs`, tier 2 | "choosing in a picker sent an edit" |
| `a-signed-document-has-a-picture-removed` — A signed document has a picture removed (PLAN-image-edit P01.S02, D5) | `go test ./internal/objedit/ -count=1 -run TestASignedDocumentIsRefusedBeforeAnyRead`, tier 1 | "bytes were returned for a signed document" |
| `a-convened-document-has-a-picture-removed` — A convened, unsigned document has a picture removed (PLAN-image-edit P01.S02, D5's pin) | `go test ./internal/objedit/ -count=1 -run TestAConvenedDocumentIsRefusedColdEvenUnsigned`, tier 1 | "want a ceremony refusal" |
| `a-form-drawn-picture-is-removed-from-the-page` — A picture a form XObject draws is edited as the page's (PLAN-image-edit P01.S02, L5) | `go test ./internal/pdfops/ -count=1 -run TestAFormDrawnPictureIsRefused`, tier 1 | "want a form-drawn refusal" |
| `a-figure-holding-more-goes-with-its-picture` — A Figure that holds a caption too is deleted with its picture (PLAN-image-edit P01.S02, D4) | `go test ./internal/pdfops/ -count=1 -run TestAFigureThatHoldsMoreIsRefusedAndSaysSo`, tier 1 | "its element holds a second content item: listed" |
| `a-stale-address-removes-a-picture` — An address whose digest no longer names its picture removes one anyway (PLAN-image-edit P01.S02, D2) | `go test ./internal/pdfops/ -count=1 -run TestAStaleAddressIsRefusedAndNothingIsWritten`, tier 1 | "a wrong digest: bytes were returned" |
| `a-rewritten-page-with-the-wrong-picture-is-accepted` — The after-check accepts a written page missing the wrong picture (PLAN-image-edit P01.S02, D2's pin) | `go test ./internal/pdfops/ -count=1 -run TestTheWrittenPageIsHeldToWhatTheRemovalLeaves`, tier 1 | "want a rewrite-differs refusal, got <nil>" |
| `a-rewrite-failure-is-not-said-as-not-rewritable` — A document that does not survive the rewrite is refused without its cause (PLAN-image-edit P01.S02) | `go test ./internal/pdfops/ -count=1 -run TestADocumentThatDoesNotSurviveARewriteIsNotRewritable`, tier 1 | "want a not-rewritable refusal" |
| `a-shading-in-a-figure-is-left-untagged` — A Figure whose sequence also paints a shading is deleted with its picture (PLAN-image-edit P01.S02, code-review 2026-11-09) | `go test ./internal/pdfops/ -count=1 -run TestAShadingInsideTheFiguresSequenceKeepsItsElement`, tier 1 | "want tagged-shared" |
| `a-picture-a-pages-node-names-stays-in-the-file` — A removed picture stays in the file through a parent /Pages node's resources (PLAN-image-edit P01.S02, D3's prune) | `go test ./internal/pdfops/ -count=1 -run TestAPictureNamedOnlyByAParentPagesNodeLeavesTheFile`, tier 1 | "held by the parent /Pages node's resources" |
| `a-picture-the-form-keeps-is-said-to-leave-the-file` — A picture the form's default resources keep is answered as gone from the file (PLAN-image-edit P01.S02) | `go test ./internal/pdfops/ -count=1 -run TestAPictureTheFormsDefaultsNameStaysInTheFileAndIsSaid`, tier 1 | "want no page and the picture staying in the file" |
| `the-server-removes-a-picture-past-the-door` — The server removes a picture without the objedit door (PLAN-image-edit P01.S02, ADR-219) | `go test . -count=1 -run 'TestEveryPageObjectEditRoutesThroughTheDoor$'`, tier 1 | "(surface server) calls pdfops.EditPageObjects directly" |
| `vault-sign-uses-another-key` — nib sign --vault signs with a key that is not the vault's (ADR-252) | `go test ./internal/server/ -count=1 -run 'TestTheCommandLineSignsAsFinalizeDoes$'`, tier 1 | "want the vault identity's" |
| `a-shared-contents-is-read-per-record` — A /Contents object many signature dictionaries name is read and parsed once per dictionary (/pending 1030) | `go test ./internal/sign/ -count=1 -run TestOneContentsObjectIsReadOnceHoweverManyRecordsNameIt`, tier 1 | "naming one /Contents object:" |
| `a-port-that-moves-back-reads-as-a-reoffer` — A port mapping that moves back to the port it left is taken as a re-offer and the expired port kept (/pending 1030) | `go test ./internal/ceremony/ -count=1 -run TestAPortThatMovesBackIsTakenBack`, tier 1 | "after a port moved away and back" |
| `a-signature-no-field-names-is-certified-over` — A certification is not refused over a signature no form field names (/pending 1030) | `go test ./internal/sign/ -count=1 -run TestACertificationIsOnlyEverTheFirstSignature`, tier 1 | "signed where no field names the signature" |
