package nib

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every observable Go publishes has a reader, and the reader is NAMED.
//
// # The defect class
//
// `historyEvicted` was set, serialized, and asserted by six Go tests, and nothing read it —
// so ADR-003's "eviction is observable or it is not eviction" was undischarged while every
// test in the tree was green. `test/jsdom/published.test.mjs` closed that on the SERVER→CLIENT
// side and has paid twice since: `Record.version` (a doc comment matched instead of a read)
// and `verifyView` (a gate that was mandatory and unanswerable).
//
// **There was no Go-side equivalent**, and that is what this is. `udpmux.Stats`'s counters,
// `p2p.Channel`'s fields and `rendezvous.Stats` — which went from three fields to twelve in
// one slice, and is thirty now — were invisible to any scan in the tree.
//
// # Why this is not the seam-inventory graduation pass
//
// It is the defect class one level OUT from it, and P02's pass recorded the gap rather than
// papering over it: the graduation pass asks whether each inventory row's declared reader
// exists, and a field nobody entered into the inventory is invisible to a walk over the
// inventory. The inventory is written by the person who just added the field, which is
// exactly who cannot see the one they forgot. `rendezvous.Stats().Seeds` proved it — read by
// the live harness, and it had no inventory row until a sweep went looking.
//
// So the population here is DISCOVERED from source, never listed. A listed population
// reproduces the bug it is meant to catch.
//
// # What this scan can and cannot prove
//
// It proves a NAME is mentioned in a named file, with comments stripped. It does NOT prove
// the mention is a read of THIS shape: `.Seeds` in a reader satisfies `Stats.Seeds` even if
// the only `.Seeds` there belongs to something else. A green means "no field is obviously
// orphaned", not "every field is correctly consumed" — the failure it closes is
// `historyEvicted`'s, where the identifier appears nowhere at all, and that is the one that
// actually shipped. Saying so beats letting the next reader assume more.
//
// **Two further failures it now also closes** (/pending 558). A reader list made up entirely of
// files in the shape's OWN package: an in-package CONSUMER — a `Verify`, an accessor, a preimage
// builder — supplies exactly the selectors this match wants, so the shape reports full coverage
// while nothing outside it reads a thing. And a named reader that mentions NO field of the shape
// it is named for, which is worse than no entry at all and which launders the first check.
// `internalShapes` carries the measurement, the three places this file confessed the first hole
// without ever asserting it, and the neighbouring hole neither arm closes.
//
// It is a pure source scan: no build, no boot, nothing to tear down.

// observablePackages are the packages whose exported data shapes leave their own package.
// Scanned WHOLE rather than file-by-file, so a shape added in a new file is in scope by
// default — `TestEveryTransportIsInTheTable` shipped blind to a third file for exactly the
// opposite reason.
var observablePackages = []string{
	"internal/ceremony",
	"internal/server",
	"internal/discovery",
	"internal/instance",
	"internal/ots",
	"internal/p2p",
	"internal/pdfops",
	"internal/rendezvous",
	"internal/sign",
	"internal/udpmux",
	"internal/vault",
}

// jsonPublishedPackages are the packages whose shapes leave as JSON rather than as Go types, and
// for which the "exported" test is therefore the WRONG proxy (/pending 347).
//
// # Why the proxy fails exactly here
//
// Everywhere else, "an exported struct returned by an exported function" is a good stand-in for
// "this shape leaves its package" — the only way another package can see it is through the type
// system. `internal/server` is the one package where that is false: its shapes are serialised by
// `writeJSON` straight to the browser, so nothing needs to import them and **they are all
// unexported**. The package has exactly ONE exported struct in the whole tree — `Server` itself,
// which carries no json tags.
//
// **That made this the one package the scan could not see into, and it is the one that publishes
// the most.** Measured 2026-09-01: 54 unexported json-tagged structs, 186 fields, including every
// shape the web client reads — `sessionStatus`, `pendingView`, `docResponse`, `statusResponse`,
// `noticeView`. Adding the package to the list above WITHOUT this relaxation passes green and
// discovers nothing, which is worse than the gap: a package in the list reads as covered.
//
// Three things relax for these packages, each because the export rule is standing in for something
// that is not true here: the TYPE may be unexported, an unexported FIELD is skipped rather than
// disqualifying the whole shape (an unexported field cannot be serialised, so it is not published
// and its presence says nothing), and the shape need not be RETURNED by an exported function
// (nothing returns these; `writeJSON` consumes them in place).
var jsonPublishedPackages = map[string]bool{"internal/server": true}

// jsonShapeReaders is the reader set for every shape from a jsonPublishedPackage, declared ONCE
// rather than as one `published` entry per shape.
//
// Fifty-four near-identical entries all naming the web client would be bookkeeping that drifts, and
// the assertion that matters is per-FIELD anyway — "does the client mention this field" — which is
// unchanged. The CLI is included because several server shapes are consumed there instead.
//
// **Request shapes are covered by the same rule and that is deliberate.** For a request type the
// client WRITES the field rather than reading it, and the check — does the reader source mention
// `.field` or `.jsonTag` — answers both directions. A request field nothing sets is as much a
// field nobody was ever told about as a response field nothing reads.
//
// **Two limits on that, both measured, and neither is admitted by this file's own "what this scan
// cannot prove" section** (/pending 447). First, `discoverObservables` collects only
// `*ast.TypeSpec`, so an ANONYMOUS request struct is outside the population entirely — there are
// nine of them in internal/server and one carries a field no client sends. Second, the
// coincidental-match limit bites HARDER in the write direction: a response field needs a reader to
// have been written on purpose, while a request field is satisfied by any mention of its name
// anywhere in the reader sources, including the same route's RESPONSE. Both were found by the
// request-field deepdive; the guard that closes them is
// `requestfields_test.go` in package nib, which correlates route with field.
var jsonShapeReaders = []string{
	"web/app.js",
	"internal/cli/commands.go",
	"internal/cli/rendezvous.go",
	"internal/cli/discover.go",
}

// published names each discovered shape's readers: files that must mention every one of its
// fields. A shape's reader is frequently NOT the client — `udpmux.Stats` is read by the CLI
// and by tests, `ceremony.Record` by the code that parses it back.
var published = map[string][]string{
	// `/api/lan/heard`'s reader is the TIER-4 HARNESS, not the client — the route is a
	// browse-level instrument built because /pending 300 could not be diagnosed without one, and
	// `link_report` is what reads it (`build/pairrepro.sh:279-280` reads `windowMs` and `heard`
	// by name). `published.test.mjs` has named that reader for `lanHeard` since it landed; this
	// scan could not, because every `server.` shape fell through to one fixed reader list.
	//
	// **It was parked in `unreadKnown` against /pending 23 instead, and that was wrong twice**:
	// the fields are read, and the item is about the discovery COUNTERS having no GUI surface,
	// which is `/api/lan/test` and not this route. Closing 23 by deleting these parks would have
	// been laundering — the sweep's own client prose happens to contain the words `heard` and
	// `windowMs`, and a bare-name scan cannot tell that from a read.
	"server.lanHeardResponse": {"build/pairrepro.sh"},
	// **Three shapes the word-bounded matcher (/pending 808 R5) found satisfied by coincidence.**
	// The bare-word arm accepted `transport` and `launch` wherever they appeared in web/app.js, so
	// these read as covered by the client while their real readers were named nowhere:
	//   - `lanHeard` is the element of `lanHeardResponse.Heard`, read by the same `link_report`
	//     (`h["transport"]`), and not by the client at all.
	//   - `handoffResponse` is read by the SECOND LAUNCH, `instance.Handoff`, never by the page.
	//   - `armRequest.Transport` is set by the tier-4 and tier-6 harnesses only — the GUI's arm
	//     sends no `transport`, so a GUI arm is always TCP. Named rather than parked because a
	//     harness that sets a request field is this table's idea of a reader (`lanHeardResponse`).
	"server.lanHeard":        {"build/pairrepro.sh"},
	"server.handoffResponse": {"internal/instance/instance.go"},
	// ADR-086. `Reply` is the hand-off's answer as the LAUNCH holds it, read where the launch
	// decides whether to open a window; `handoffEvent` is the same hand-off as an open window
	// hears it on its stream.
	"instance.Reply": {"cmd/nib/main.go"},
	// ADR-088, the page map. Read today by the accuracy harness, which scores detection and redaction against it;
	// the client becomes a reader when detection and search are driven from it.
	"pdfops.PageMap": {"web/detect.js", "test/accuracy/accuracy.mjs"},
	// PLAN-import-export P02.S03a: a page's links, read today by pagelinks_test.go and by the document model at S03c.
	"pdfops.PageLink": {"internal/pdfops/pagelinks_test.go"},
	// PLAN-import-export P02.S03b/c: the export model's page read, consumed by the document model reader (ADR-192).
	// P02.S02b: the crop door reads a page's size and /UserUnit (ADR-230) — the one reader of ExportPage.UserUnit.
	"pdfops.ExportPage": {"internal/docmodel/read/read.go", "internal/pdfops/formulacrop.go"},
	"pdfops.ExportDoc":  {"internal/docmodel/read/read.go"},
	// PLAN-pdf-maths P02.S02b (ADR-230): the crop door's answer, turned into the model's picture by `applyCrop` and
	// drawn at its place by the presentation writer.
	"pdfops.FormulaCrop":  {"internal/docmodel/read/read.go", "internal/pptxexport/pptxexport.go"},
	"pdfops.PageLinkSet":  {"internal/pdfops/pagelinks_test.go"},
	"server.handoffEvent": {"web/app.js"},
	"server.armRequest":   {"web/app.js", "build/ceremonyrepro.sh"},
	// Derived from the tree, not guessed: for each shape, the files that actually mention
	// its fields with comments stripped. A first draft of this table was written from
	// memory and named four wrong files — the scan reporting a false orphan is worse than
	// no scan, so the table is evidence like everything else here.
	// **`internal/udpmux/mux.go` REMOVED from this list (/pending 558), and it is the entry that
	// item was filed against.** It satisfied 0 of `Stats`'s 10 fields: `Stats()` builds the struct
	// with keyed literals (`mux.go:187-198`), which carry no selectors, and the file's one
	// `.Panicked` is in a comment `codeOnly` strips. Every field was and is carried by
	// `internal/cli/rendezvous.go` alone — so the defining file was never load-bearing here, and
	// the item's "the definition satisfies the scan trivially" does not describe this shape.
	"udpmux.Stats":           {"internal/cli/rendezvous.go"},
	"rendezvous.Stats":       {"internal/cli/rendezvous.go", "internal/rendezvous/dht.go"},
	"rendezvous.SelfAddress": {"internal/rendezvous/selfaddr.go", "internal/cli/rendezvous.go"},
	"discovery.Stats":        {"internal/cli/discover.go"},
	// **Declared with its DEFINING file as the only reader, which is the honest answer and is
	// deliberately weak (P07.S06).** `SignatureWidgets` has no product caller: it is the positive
	// control D25's placement clause asks for, answering "was this block DRAWN, and where" without
	// a rasteriser. Naming a guard here would be worse than naming nothing, because this scan's
	// standing rule is that tests do not count — "a counter a test asserts and no human ever sees
	// is exactly the shape this scan exists to find". So every field is parked in `unreadKnown`
	// beneath, where it stays visible instead of passing.
	"pdfops.SignatureWidget": {"internal/pdfops/attachments.go"},
	// The format table row: `formatViews` (server/auth.go) reads every field into the status answer the page builds `accept` from.
	// The import function's result (ADR-185): the doors read PDF, Name and Converted; the command line reads the two notes.
	"pdfops.ScanDevice":   {"web/app.js", "internal/server/scanner.go"}, // the window lists id and label in the Scan… dialog (ADR-213)
	"pdfops.ImportResult": {"internal/server/server.go", "internal/server/handoff.go", "internal/cli/commands.go"},
	"pdfops.Format":       {"internal/server/auth.go", "internal/pdfops/formats.go", "internal/pdfops/importsniff.go", "internal/cli/register.go"}, // register.go: Windows' Open with names every row's extensions (ADR-215)
	// **Discovered only from 2026-09-01, by being EMBEDDED (/pending 347).** `WatermarkStyle` is
	// exported and json-tagged and is only ever a parameter — `StampWatermark(pdf, text, st)` —
	// so the "returned by an exported function" filter had never admitted it, and its four fields
	// reached the wire inside `server.watermarkParam` with nothing checking they were consumed.
	"pdfops.WatermarkStyle": {"web/app.js"},
	// **`discovery.Seen` is back, and the reason it was removed dissolved on being measured
	// (/pending 284, 2026-08-27).** It was named here and had **never been discovered**: `Seen`
	// embeds `Announcement`, and `discoverObservables` treated an embed as "fields this scan
	// cannot see" and dropped the whole shape — so the entry claimed coverage it never had, which
	// this file's own `published`-key validation caught on its first run.
	//
	// It was removed rather than repaired because repairing it meant changing the DISCOVERER,
	// *"which would newly discover shapes across ten packages"*. **Counted: it discovers exactly
	// one.** Of 56 exported data shapes across all ten scanned packages, `Seen` is the only one
	// that embeds anything at all. The blast radius the fix was waiting on was one shape and one
	// field.
	//
	// The discoverer now records embeds instead of dropping the shape, and admits a shape whose
	// embedded types are themselves discovered — `Seen`'s own field is `From`, and its embedded
	// half stays covered by the `Announcement` entry below rather than being repeated here. An
	// embed whose type is NOT discovered is reported by name, because a shape that vanishes from
	// the scan reads identically to one that publishes nothing.
	"discovery.Seen":         {"internal/server/discover.go"},
	"discovery.Announcement": {"internal/discovery/announce.go", "internal/server/discover.go"},
	// `Group` is read by the key-exchange test alone (/pending 986): it is what the test reads the negotiated group from.
	"p2p.Channel":           {"internal/p2p/verify.go", "internal/p2p/channel.go", "internal/p2p/keyexchange_test.go"},
	"p2p.SignerAttestation": {"web/app.js", "internal/server/cosign.go", "internal/ceremony/record.go"},
	"p2p.Placement":         {"internal/p2p/cosign.go", "internal/sign/identity.go"},
	// L3's roster entry (P07.S03). Both fields are read by the predicate itself and both are
	// WRITTEN by the server, from the invitation it matched against the record at arm time —
	// which is why this is primitives rather than a `ceremony.Record`: `p2p` cannot import
	// `ceremony` (a production import cycle since P07.S02a), and it does not need to.
	//
	// **`p2p.Roster` is deliberately absent, and it is a gap rather than a decision.** This scan
	// discovers shapes RETURNED by exported functions, and `Roster` is only ever a parameter —
	// `NextContributor` returns a `RosterEntry`. So its `Commitment` field is covered by nothing
	// here. Named rather than left as a silent hole in a scan that reads as exhaustive.
	"p2p.RosterEntry": {"internal/p2p/l3.go", "internal/server/ceremonyid.go"},
	// **`p2p.Progress` is the L3 gate's ONE walk, made readable by more than one caller (P04.S02).**
	// It existed before as three locals inside `NextContributor`, which is now a thin reading of it;
	// the second reading is `partyStates`, which turns the signing order and the done-count into one
	// row per roster member for the rail's worklist. Both fields plus `Complete` are read at both
	// sites — `Order[Done]` is whose turn it is, and the index of a party against `Done` is its
	// state — which is the point: "has party k signed" is already implemented three times in this
	// tree with two different rules, so this type exists so that a fourth is never written.
	"p2p.Progress": {"internal/p2p/l3.go", "internal/server/ceremonynext.go"},
	// What a listener's pinned-peer check turned away (ADR-156). `refusalCause` is the one reader:
	// every count, the clock reading and the time become the arm's status line and its deadline reason.
	"p2p.RefusalReport": {"internal/server/refused.go"},
	// Two readers named at /pending 575, each the file that reads the field by type and not by a
	// word: `nib verify-ceremony` reads `Version`, `Intent` and `Roster` (`verifyceremony.go:181,138,
	// 197`), and the co-sign arrival gate reads `DocHash` (`ceremonyid.go:856`). `ceremonynet.go`
	// alone left all four satisfied only inside `internal/ceremony`.
	"ceremony.Record": {"internal/ceremony/record.go", "internal/server/ceremonynet.go",
		"internal/cli/verifyceremony.go", "internal/server/ceremonyid.go"},
	// **Parked as "no reader yet" mid-slice, and the parking was STALE IN ITS OWN COMMIT.**
	// The convene route landed in the same slice and reads every field of both shapes, so the
	// honest entry is a reader rather than an exclusion. Found at the slice's diff review,
	// which noted the sharper half: as parked, DELETING the route would have left this scan
	// green — the exact failure the file exists to prevent.
	"ceremony.Convened": {"internal/server/convene.go"},
	// **`ceremony.Stored` is the listing's row (P08.S03), and its reader is the route.**
	// Every field is rendered: `ID` and `State` name the entry, `Reason` is the sentence a
	// degraded one shows, and `Intent`/`Expires`/`Roster` are what a panel draws for a healthy
	// one. `handleCeremonies` returns the slice verbatim, so the reader is the whole of it.
	//
	// Worth recording that this scan is what noticed the type at all: it was added, wired and
	// tested, and the guard failed the root package on the same commit — which is the shape the
	// file exists for, arriving on its own subject rather than on a regression.
	//
	// **The route carries the slice and reads none of it, so the readers are named** (/pending 575).
	// The window draws every field from the JSON (`ceremonyCard`: `c.state`, `c.name`, `c.reason`,
	// `c.ended`, `c.me`, `c.verification`; `cerWaiting`: `c.joined`), and the rail's worklist reads
	// five of them as Go (`ceremonynext.go`: `Ended`, `Joined`, `Me`, `Reason`, `State`).
	// `Verification` has the window alone: no Go outside `internal/ceremony` reads it.
	"ceremony.Stored": {"internal/ceremony/mirror.go", "internal/server/convene.go",
		"internal/server/ceremonynext.go", "web/app.js"},
	// **`ceremony.Receipt` is the close-out's local record (P08.S06), and its reader is the same
	// route.** All three fields are rendered: `Ceremony` identifies the entry, `State` is the word
	// a user reads, and `ObservedAt` is what the list is ordered by and the date shown against it.
	// `handleCeremonies` carries `ListEnded`'s slice verbatim in `ceremoniesResponse.Ended`.
	//
	// **This scan is what turned the type into something with a reader.** It was first written
	// with a `ReadReceipt` that nothing called — `CheckDocument`'s defect exactly, a door built
	// and wired to nothing — and the guard failed the root package on the commit that added it.
	// The honest fix was a reader and not an exclusion: the receipt exists so a user can find the
	// contribution the prune preserved, and a receipt no surface shows preserves it in secret.
	//
	// **And the reader that renders them is the window, named at /pending 575**:
	// `renderEndedCeremonies` reads `r.state`, `r.name` and `r.observed_at`. `nib verify-ceremony`
	// reads `State` as Go (`verifyceremony.go:414`); `Name` and `ObservedAt` have no Go reader
	// outside `internal/ceremony` — `closeout.go` in `internal/server` only WRITES `ObservedAt`.
	"ceremony.Receipt": {"internal/ceremony/closeout.go", "internal/server/convene.go",
		"internal/cli/verifyceremony.go", "web/app.js"},
	// **`ceremony.Anchor` is what a `Termination` is checked AGAINST** (P05.S02, D16): the roster
	// commitment and the convener's fingerprint, and nothing else — those are the only two values
	// `Verify` ever read out of a record. It exists so an INVITATION can supply them, because a
	// party who has accepted and not yet signed holds no record and was therefore the one party a
	// signed end state could never be shown to.
	//
	// **Its reader today is in-package and that is stated rather than dressed up.** `VerifyAgainst`
	// consumes it; `Record.Anchor` and `Invitation.Anchor` produce it. The external caller is
	// P05.S03, which arms a pre-hop party to receive the object — so this is a door built one
	// slice before its user, which the plan says in as many words and which this line records so
	// the gap reads as scheduled rather than as `CheckDocument`'s defect returning.
	"ceremony.Anchor": {"internal/ceremony/termination.go"},
	// **`ceremony.Termination` is the convener's signed end state (P08.S04b), and its reader is
	// `ReadStored`** — which folds it into `Stored.Ended` for the listing route. The object itself
	// is deliberately NOT rendered anywhere: a surface that showed the signature would invite a
	// reader to treat its ABSENCE as "still live", and this object cannot bind a convener, so
	// absence means unknown. What a user sees is the word, through `Stored.Ended`.
	//
	// Delivery to other parties is S05's, which is why this is inert today — the strongest
	// argument for the S04a/S04b cut being where it is.
	//
	// **S05 SHIPPED, and `internal/server/delivery.go` is added here for it (/pending 558).**
	// The paragraph above was written while the object never left the convener's disk; it does
	// now — `delivery.go:160-161` writes an arriving termination and `asTermination`
	// (`delivery.go:1694-1701`) gates an arrival on `t.Ceremony`, `t.State` and `t.Sig`. Named
	// search over `internal/server/delivery.go`: `.Ceremony` ×4, `.State` ×7, `.Sig` ×1, and
	// `.Version`/`.RosterHash`/`.ConvenerCert` ×0. So three fields gained the far-end reader they
	// were designed for and two did not; the `unreadKnown` entries below are corrected to match
	// rather than left asserting a schedule that has since happened.
	"ceremony.Termination":     {"internal/ceremony/mirror.go", "internal/server/delivery.go"},
	"vault.CeremonySecret":     {"internal/server/convene.go", "internal/vault/vault.go"},
	"ceremony.CandidateRecord": {"internal/ceremony/candidate.go", "internal/server/ceremonynet.go"},
	// Three readers named at /pending 575, one per field `ceremonyid.go` never read: the acceptance
	// reads `ConvenerFingerprint` (`accept.go:134`), convening reads `Secret` (`convene.go:183`), and
	// `nib rendezvous` reads `Seeds` (`rendezvous.go:551`).
	"ceremony.Invitation": {"internal/ceremony/invitation.go", "internal/server/ceremonyid.go",
		"internal/server/accept.go", "internal/server/convene.go", "internal/cli/rendezvous.go"},
	// `internal/server/convene.go` added /pending 558: the re-issue loop walks `rec.Roster` —
	// `[]ceremony.Party` — and reads three of the four fields off it (`convene.go:503,506,509`
	// and `:535-537`). It is named because the two entries before it are BOTH inside the defining
	// package, which is the hole `internalShapes` now enforces against; see the note on
	// `ceremony.Party.Capacity` below for what that entry's prose had to be corrected to say.
	"ceremony.Party":    {"internal/ceremony/record.go", "internal/ceremony/invitation.go", "internal/server/convene.go"},
	"ceremony.Endpoint": {"internal/server/ceremonynet.go", "internal/ceremony/candidate.go"},
	// `cmd/nib/main.go` replaced `internal/server/handoff.go` at /pending 808 R5: handoff.go reads no
	// field of a Record — it matched only because `.Token` was a PREFIX of `.TokenMatches`. The second
	// launch is the real out-of-package reader (`rec.Addr`, and the record handed to Probe/HandOff).
	"instance.Record":  {"internal/instance/instance.go", "cmd/nib/main.go"},
	"ots.VerifyResult": {"internal/server/timestamp.go"},
	"sign.Status":      {"web/app.js", "internal/server/server.go"},
	// PLAN-returned-document P02.S03: the route projects every field into its header or its 422 body.
	"sign.SignedRevision": {"internal/server/revision.go"},
	// `internal/server/attachments.go` removed /pending 558: it EMBEDS the shape in a response
	// (`attachments.go:11`, `Attachments []pdfops.AttachmentInfo`) and reads no field of it. A
	// carrier is not a reader, and naming one makes the shape read as better covered than it is.
	"pdfops.AttachmentInfo": {"internal/cli/commands.go", "web/app.js"},
	"pdfops.OutlineItem":    {"internal/cli/commands.go", "web/app.js"},
	// `nib fields` (/pending 923): the command line prints every field of the listing; FieldWidget is read through it.
	"pdfops.FormFieldInfo": {"internal/cli/commands.go"},
	"pdfops.PageInfo":      {"internal/cli/commands.go"},
	"pdfops.PageText":      {"internal/cli/commands.go"},
	// `nib flatten` (RelaxTax B1): prints the three counts, stderr text or JSON.
	"pdfops.FlattenResult": {"internal/cli/flatten.go"},
	// text-reflow P06.S05: the reflow editor lists a page's paragraphs, reading index, text and refusal.
	"pdfops.Paragraph": {"web/app.js"},
	// text-reflow P07.S03: the reflow editor reads why a reflow fell back, and which paragraph below stood in the way.
	"pdfops.Refusal": {"web/app.js"},
	// `internal/server/scan.go` removed /pending 558, same carrier case: `scan.go:33` embeds it as
	// `Residual pdfops.ScanReport` and reads none of its fields.
	"pdfops.ScanReport": {"web/app.js"},
	// `/pending 406`: `GET /api/inspect` answers it whole and the Inspect dialog renders every field (`renderInspection`).
	"pdfops.Inspection": {"web/app.js"},
	// `/pending 908`: the route puts the whole report in `X-Nib-Shrink`, the window builds its sentence from it, and `nib shrink` prints its counts.
	"pdfops.ShrinkReport": {"internal/cli/commands.go", "web/app.js"},
	// `/pending 929`: `nib contents` prints the counts and the source; the route does not publish the report.
	"pdfops.ContentsReport": {"internal/cli/commands.go"},
	// The autotagger's proposal (PLAN-accessibility.md P08.S06b). Its reader is the propose route, which
	// copies every field onto the wire; the wire shapes' reader is the Tags card, checked by
	// `published.test.mjs`. Only the RETURNED type is discovered — `TagElement` and `TagPageNote` are
	// reached through its fields, and naming them here was refused by the scan as undiscovered.
	"pdfops.TagProposal": {"internal/server/tags.go"},
	// The existing tree the Tags panel shows (P09.S06a): the tree route copies every field onto the wire,
	// and the wire shapes' reader is the panel, checked by `published.test.mjs`.
	"pdfops.StructureTree": {"internal/server/tags.go"},
	// What a page draws that no tag owns (ADR-125): the untagged route copies every field onto the wire, and
	// the wire shapes' reader is the panel's *Tag untagged content* section, checked by `published.test.mjs`.
	"pdfops.UntaggedContent": {"internal/server/tags.go"},
	"pdfops.SplitPart":       {"internal/server/export.go", "internal/cli/commands.go"},
	// `pdfops.Fit` was parked field-by-field in `unreadKnown` for two slices while it had no
	// consumer — measured at P01.S01, put on the wire at P01.S02, and read here at P01.S03.
	// **The park is deleted rather than kept as a comment**, because its own stated deletion
	// condition is met: `applyFitReport` in web/app.js consumes the report, and the JS arm of
	// this scan matches a reader on the bare JSON tag.
	"pdfops.Fit": {"internal/server/overlay.go", "web/app.js"},
	// **`DocumentFacts` is what the COMMIT DOORS compare across an operation** (/pending 574).
	// `internal/server/undo.go` is `noteTaggingFate`, its only production consumer, and it reads
	// all four fields — `Readable` to refuse a side it could not parse, `Tagged` for ADR-031's
	// notice, and the two counts for the loss banner.
	//
	// **The declaring file is deliberately NOT listed.** `tagfate.go` builds the struct with
	// `Readable:` / `Tagged:` and never selects `.Readable` off one, so the scan is right that it
	// reads none of these fields — and an entry naming a file that reads nothing is what
	// `/pending 558` calls laundering the outside-the-package arm.
	"pdfops.DocumentFacts": {"internal/server/undo.go", "internal/server/pages.go"},
	// What the server reads off a document for every answer it gives about it (ADR-147): the flags and
	// XFA it always read, and whether it is labelled and tagged. `docResponse` is its one reader.
	"pdfops.AnswerFacts": {"internal/server/server.go"},
	// A page's pictures and drawings (PLAN-image-edit P01.S04, P03.S03): the route serves it, the window's Edit Objects
	// lays an outline per entry, and `nib objects` prints it.
	"pdfops.PageObjects": {"internal/server/pageobjects.go", "web/app.js", "internal/cli/objects.go"},
	// What an edit of a page object did: the window says it after the install, `nib objects` prints it.
	"pdfops.ObjectEditResult": {"internal/server/pageobjects.go", "web/app.js", "internal/cli/objects.go"},
	"vault.KeyInfo":           {"internal/server/keys.go", "web/app.js"},
	"vault.PinnedPeer":        {"internal/server/peers.go", "internal/vault/vault.go"},
	"vault.Settings":          {"internal/server/settings.go", "internal/vault/vault.go"},
	"vault.Image":             {"internal/server/images.go", "internal/vault/vault.go"},
	// **`ImageMeta` is the listing's shape and `Image` is the fetch's** (/pending 567). Splitting
	// them is what let the accessors deep-copy: `handleImagesList` renders id, name and MIME, so it
	// reads this one, and `handleImageGet` and `overlay.go` still read `Image` for its `Data`. Both
	// live in `images.go`, which is one file reading two shapes rather than an entry pointing at a
	// file for a reason that has lapsed — the `keys.go` failure recorded just below.
	"vault.ImageMeta": {"internal/server/images.go", "internal/vault/vault.go"},
	// **`internal/server/keys.go` was STALE and it was laundering the outside-the-package arm
	// (/pending 558).** That file does not contain the string `ExternalSigner` at all — the three
	// routes live in `internal/server/extsigner.go` (`server.go:484-486`) and the entry was never
	// re-pointed. So this shape's only LIVE reader was `internal/vault/vault.go`, its own package's,
	// and the arm below would have passed it on the strength of a file that reads nothing. The two
	// real readers, both verified at the line: `extsigner.go:33` decodes `es.CertPEM`, and
	// `finalize.go:106` passes `es.P12` to `sign.SignExternal`.
	//
	// **`ChainPEM` was read by neither** — a field this shape stored and no caller consumed, the
	// `historyEvicted` shape, found by this repair. It is removed (/pending 863).
	//
	"vault.ExternalSigner": {"internal/server/extsigner.go", "internal/server/finalize.go", "internal/vault/vault.go"},
	"vault.Slot":           {"internal/vault/vault.go", "internal/server/keys.go"},
}

// excluded shapes, each with its reason. An UNEXPLAINED entry here is how a genuinely
// unread observable gets parked and forgotten, which is the failure this file exists for.
var excluded = map[string]string{
	"pdfops.ImportOptions":   "an INPUT, not an observable: `ReplacementImport` (PLAN-image-edit P03.S01) returns the options a replacement is imported under, which `pdfops.Import` reads; nothing leaves the process in it.",
	"pdfops.PageImageResult": "a download envelope (bytes, file name, media type) handed straight to sendDownload by handleAssemble; the bytes themselves are read back by pageimages_test.go and assembleformats_test.go, and the name and type by the route test.",
}

// internalShapes names each shape whose declared readers are ALL inside its own declaring
// package, with the reason that is the honest answer for it (/pending 558).
//
// # The hole this closes
//
// A field's reader set includes its own defining file and every other file of its package, and an
// in-package CONSUMER — a `Verify`, an accessor, a preimage builder — supplies exactly the
// selectors this match wants. So a `published` entry naming only in-package files reports "every
// field has a reader" over a shape nothing outside the package reads. This file had confessed that
// three separate times in prose and enforced it none of the three: `pdfops.SignatureWidget`
// *"declared with its DEFINING file as the only reader … deliberately weak"*, `ceremony.Anchor`
// *"its reader today is in-package and that is stated rather than dressed up"*, and
// `ceremony.Party` *"both inside the DEFINING package — so any new field satisfies it the moment
// the producer mentions it once"*. Three confessions and no assertion is how a documented hole
// stays open. The arm in the test is the assertion.
//
// **A bare DEFINITION does not do it, and the difference is measured and worth stating** — the
// /pending 558 entry blamed one, and it is the wrong culprit. The match needs a selector
// (`.Field`); a struct declaration contains none. `internal/udpmux/mux.go` is named as a reader of
// `udpmux.Stats` and satisfies **0 of its 10 fields**: `Stats()` builds the struct with keyed
// literals (`mux.go:187-198`), which carry no dots, and the one `.Panicked` in that file sits in a
// comment `codeOnly` strips. Every field is carried by `internal/cli/rendezvous.go`. What makes an
// in-package reader satisfy this scan is CONSUMPTION, not declaration — which is why the shapes
// below are the ones with a `Verify`, a `check()` or a preimage builder next door.
//
// # Why it is SHAPE-level rather than per-field, which is MEASURED and not a preference
//
// The obvious form is to drop in-package files from the per-FIELD match. Measured on this tree:
// that reports **47 of the 511 fields checked**, of which **38 are satisfied only by their own
// defining file**. The measurement is also what refuses it — **37 of the 47 are fields with real
// out-of-package consumers that `published` simply never named**: `ceremony.Party.Fingerprint` is
// read by seventeen files in `internal/server`, `ceremony.Record.Roster` by fourteen. Flipping the
// field rule forces the table to name those large files, and this scan's declared coincidental-
// match limit — it proves a NAME is mentioned in a named file — means a large file satisfies
// almost any field name. The strict-LOOKING rule buys a table that is looser in practice than the
// one it replaces, plus 37 false orphans, against this table's own law that *"the scan reporting a
// false orphan is worse than no scan"*.
//
// A shape-level rule cannot be satisfied that way. Naming a reader outside the package is a claim
// about a FILE; it is not a coincidence about a word.
//
// # What it deliberately does NOT close, said plainly
//
// **It would not have caught the defect that produced this item.** /pending 512 found
// `p2p.SharedEndpoint.Stats()` with zero production callers, and the entry that followed blamed
// the defining file. Named search says otherwise: every field of `udpmux.Stats` is mentioned in
// `internal/cli/rendezvous.go`, which is OUT of package, so `internal/udpmux/mux.go` was redundant
// in that reader list rather than load-bearing — and no package-scoped rule would have said a
// word. What let it through is the limit stated at the top of this file: `nib rendezvous` mentions
// every name, of a mux it built itself. Closing that needs a reader tied to the INSTANCE, which no
// name scan can do. This arm closes the neighbouring hole and is not that one.
//
// **The 47-field residue is real and is deliberately NOT dispositioned here.** Narrowing it to the
// genuinely-unread ones needs a per-field pass that no automatic filter can stand in for, and both
// obvious filters were tried and are unsound: a Go IMPORT filter over-rejects, because imports are
// per FILE and `internal/server/extsigner.go:33` reads `vault.ExternalSigner.CertPEM` without
// naming the package in that file; a bare-name match against `web/app.js` over-accepts, because
// `name`, `state` and `reason` appear in a twenty-thousand-line client for a hundred reasons. So
// the NUMBER is recorded and the verdicts are left to a pass that reads the call sites.
//
// They are not parked to make the number smaller, and that is a rule rather than a preference: a
// park is consulted BEFORE the reader loop, so parking a field would make it invisible instead of
// pending — the `historyEvicted` failure performed on the guard that exists to catch it.
//
// An entry here is deleted the day its shape gains an out-of-package reader in `published`, and
// the arm refuses a stale one — the same two-sided discipline `unreadKnown` carries. The trigger
// is an edit to `published`, which is the right one: this is a claim about the TABLE, and the
// table is the only thing the scan reads.
var internalShapes = map[string]string{
	// PLAN-import-export P02.S03a: a page's links. Only pagelinks_test.go reads them until the document model (P02.S03c)
	// does, in the same package; no reader outside it exists yet and none is claimed.
	"pdfops.PageLink":    "in-package until P02.S03c (document model)",
	"pdfops.PageLinkSet": "in-package until P02.S03c (document model)",
	// **`Anchor` crosses the package boundary as an OPAQUE TOKEN, which is the case the rule is
	// wrong about rather than a missing reader.** `internal/server/delivery.go:1215,1736,2060`
	// derive one from an invitation and hand it straight to `VerifyAgainst`. Named search for a
	// field read — `anchor.RosterHash` / `anchor.Convener` over every non-test Go file outside
	// `internal/ceremony` — returns nothing; the only two reads are
	// `internal/ceremony/termination.go:391` and `:415`. A caller that DID read either would be
	// re-implementing the comparison this type exists to centralise, so the honest state is not
	// "somebody forgot a reader" but "reading it out there is the defect".
	"ceremony.Anchor": "crosses the boundary as an opaque token: delivery.go derives one and " +
		"passes it to VerifyAgainst, and the only field reads are termination.go:391,415. A " +
		"caller that read either field would re-implement the comparison the type centralises.",

	// **`Channel` is an INWARD parameter, not an outward fact.** `Initiate`, `Carry`, `Receive`,
	// `SendDocument` and `ReceiveDocument` each take one (`internal/p2p/session.go:237,312,375,
	// 846,892`) and `TLSChannel`/`quicChannel` build one; its fields are security properties the
	// transport establishes and `check()` consumes, both inside `internal/p2p`. The single
	// out-of-package touch is a nil guard at `internal/server/delivery.go:108`, and naming
	// delivery.go a reader to satisfy this arm would let one `!= nil` stand for four fields.
	//
	// The discoverer admits it because it is returned AND has only exported fields. The category
	// it cannot see is "built by this package, consumed by this package, passed THROUGH by
	// another" — the same blind spot the `p2p.Roster` note above records for parameter-only types,
	// arriving from the other direction.
	"p2p.Channel": "an inward parameter carrier: the session core takes one and the transport " +
		"builds one, both inside internal/p2p. The only out-of-package touch is delivery.go:108's " +
		"nil guard, and a != nil must not stand in for four consumed fields.",

	// Already declared deliberate at its `published` entry above — *"declared with its DEFINING
	// file as the only reader, which is the honest answer and is deliberately weak (P07.S06)"* —
	// and all three fields are parked in `unreadKnown`. This entry is what turns that prose into
	// a check, which is the whole point of the map: the sentence was true and unenforced.
	"pdfops.SignatureWidget": "the positive control D25's placement clause asks for; its only " +
		"reader is the P07.S06 guard and tests do not count here, so all three fields are " +
		"parked below rather than claimed.",
}

// unreadKnown are fields this scan found published and NOT read, kept VISIBLE rather than
// excluded. An exclusion says "not this scan's business"; these are exactly its business —
// each is a `historyEvicted` — so they carry a reason and, where there is one, the follow-up.
// Deleting an entry is how one gets fixed; a NEW unread field cannot be parked without
// somebody writing a line, which is the intended cost.
var unreadKnown = map[string]string{
	// ── internal/server, entered the day the scan could first see it (/pending 347) ──────────
	//
	// **Eleven parks stood here, one fact: P06 had not built the ceremony surface.** They were parked
	// BY NAME so that each would fail once its surface used it — and none ever did, because a park is
	// consulted before the reader loop and the fixed-park arm below reads only parks that cite a
	// `/pending` item. P06 shipped and every one of them gained a real reader (`renderAccepted`,
	// `renderInvitations`, `invitationRow`, the ceremony panel's `data.primary`, the convene body's
	// `convenerSigns`). Deleted at /pending 808 R5, when the matcher was word-bounded and every park
	// was re-checked. **A park that names a SCHEDULE is a /pending claim without the number**, and it
	// rots exactly as one does.
	//
	// **Two were real, were filed rather than parked, and are now CLOSED** — /pending 349 (the D19
	// diagnosis gained a reader) and /pending 350 (the field was deleted). Both entries are gone
	// from this map, which is what an item's close is supposed to look like here; the two arms
	// below are what make leaving one behind a failure rather than a quiet lie.
	// **`sessionStatus.Diagnosis` and `diagnosisView.Cause` were here and are GONE — read since
	// /pending 349 (v1.117.309).** `reflectDiagnosis` renders the summary in the wait view, puts
	// the detail behind a disclosure per D19's presentation pin, and branches on the cause for
	// tone. The entries are removed rather than reworded, which is what makes an item's close
	// visible to this file — and the arm below is what makes leaving them a failure.
	// **`diagnosisResponse.Cause` is NOT parked, and the reason is a stated limit of this scan.**
	// It is a different shape from `diagnosisView` and carries an identically named field with an
	// identical tag, and this scan proves only that "a NAME is mentioned in a named file" — so
	// `d.cause` in `reflectDiagnosis`, which reads the arm-side view, satisfies both. A park here
	// could never be enforced and would sit forever looking like coverage.
	//
	// The honest state, recorded where it can be acted on rather than in a map this scan cannot
	// police: the standalone route is not called from the client at all (`grep -c "api/diagnos"
	// web/app.js` returns 0), while its own doc says "a client (and P06's ceremony panel) reads"
	// it. That is P06's surface, and it is /pending 268's neighbourhood rather than a field defect.
	// **`updateResponse.Managed` was parked here and the FIELD is gone (/pending 350,
	// v1.117.309)** — consumed by `assetURL` inside its own handler before the response was
	// written, and read by nothing at the far end. It is a local now, so there is nothing on the
	// wire to read. Its removal from this map was not optional: the arm below refuses a park for a
	// field that no longer exists, because such an entry is a hole waiting for the next field of
	// that name — and that arm is what caught this one.

	// **`pdfops.SignatureWidget`, P07.S06, and it is entered here the day it is written.**
	//
	// `SignatureWidgets` is the positive control D25's placement clause asks for: it answers "was
	// this block DRAWN, and where" without a rasteriser, because a check on placement ARITHMETIC
	// cannot distinguish "placed correctly" from "not placed at all" — both leave a valid document
	// and sign.Verify reports an invisible signature exactly as it reports a visible one.
	//
	// Its only reader is a GUARD, and this scan's own standing rule is that tests do not count:
	// "a counter a test asserts and no human ever sees is exactly the shape this scan exists to
	// find". That rule is right and it is not suspended here — so rather than claim a reader, the
	// three fields are parked visibly. The honest state is that nothing in the product surfaces
	// where a block was drawn.
	//
	// Deleting these is what a UI that reports "your block is on page 6 of this document" does,
	// and P07.S07 is the slice that renders block content.
	"pdfops.SignatureWidget.Page":  "read by the P07.S06 placement guard only; no product surface reports where a block landed",
	"pdfops.SignatureWidget.Rect":  "read by the P07.S06 placement guard only; no product surface reports where a block landed",
	"pdfops.SignatureWidget.HasAP": "read by the P07.S06 placement guard only; nothing tells a user their block is blank",

	// The node-cache trio. DELIBERATELY unprinted, and `internal/cli/rendezvous.go` says so
	// at the line: this command uses a SCRATCH directory, so Loaded is always 0 and
	// CacheRejected always false, and "printing them as if they were findings reads as a
	// broken cache where there is none"; Saved is written by the deferred Close AFTER the
	// output. What the command prints instead is `realCacheLine()` — the cache a real
	// ceremony will use.
	//
	// Named here rather than excluded, because "no production reader" is still true of them
	// and the day a non-scratch caller appears they should be printed. Their only readers
	// are TESTS, and tests deliberately do not count: `historyEvicted` was "set, serialized,
	// and asserted by six Go tests, and nothing read it". A counter a test asserts and no
	// human ever sees is exactly the shape this scan exists to find.
	"rendezvous.Stats.Loaded":        "deliberate — see internal/cli/rendezvous.go's scratch-directory comment",
	"rendezvous.Stats.Saved":         "deliberate — written by the deferred Close, after the output is printed",
	"rendezvous.Stats.CacheRejected": "deliberate — always false against a scratch directory",

	// **The termination object's three verification fields, parked visibly (P08.S04b).**
	//
	// `Version`, `ConvenerCert` and `Sig` are consumed by `Termination.Verify` — which is in the
	// DEFINING package, and this scan's own standing rule is that a field consumed by the code
	// that sets it has no consumer at the far end. That rule is right, and naming
	// `termination.go` as their reader would be exactly the laundering it exists to catch.
	//
	// **Their real far end is another party's machine, and S05 is the slice that puts them there.**
	// Until the delivery round exists this object never leaves the convener's disk, so the honest
	// state is: written, verifiable, and read by nobody who did not write it. `State` alone has a
	// reader today, through `Stored.Ended`.
	//
	// Delete these three when S05 delivers a termination and a receiving party verifies one — that
	// is the moment the fields acquire the consumer they were designed for.
	//
	// **That condition HAS been met, and two of the three entries stay (/pending 558).** S05
	// shipped: `internal/server/delivery.go:160-161` writes an arriving termination and
	// `asTermination` (`:1694-1701`) gates the arrival on `t.Ceremony`, `t.State` and `t.Sig`. So
	// **`Sig`'s entry is DELETED** — it has the far-end reader it was designed for, at
	// `delivery.go:1699`, which is what the stated deletion condition asked for.
	//
	// `Version` and `ConvenerCert` do not, and their old reason is now false rather than merely
	// stale: it blamed the schedule, and the schedule has happened. The true reason is narrower —
	// a receiving party verifies through `ReadTermination`, whose checking lives in
	// `internal/ceremony`, so neither field is read by any caller outside the defining package.
	// Named search: `.ConvenerCert` over every non-test Go file outside `internal/ceremony`
	// returns **zero**, and `.Version` on a `Termination` likewise (`internal/server/auth.go:280`
	// is `st.Version` on another type). Reasons rewritten rather than left describing a slice that
	// has landed — a park whose stated condition is met is a park nobody can act on.
	//
	// Delete these two if a surface ever shows a reader WHICH convener signed an end state, or
	// reports the object's own format number — neither of which Nib offers today.
	"ceremony.Termination.Version":      "the object is delivered since S05, but nothing outside internal/ceremony reads its format number; verification is ReadTermination's, in the defining package",
	"ceremony.Termination.ConvenerCert": "the object is delivered since S05, but the certificate is consumed only by Verify in the defining package; named search finds no .ConvenerCert outside internal/ceremony",

	// **Parked HONESTLY rather than passing silently (2026-08-24, P07.S02).** This scan's
	// declared readers for `ceremony.Party` are `record.go` and `invitation.go` — both inside
	// the DEFINING package — so any new field satisfies it the moment the producer mentions
	// it once. Measured at the P07.S02 grill: `Capacity` added to `Party` and to
	// `rosterPreimage` passes this scan with **no display reader anywhere**.
	//
	// So `Capacity` is entered here deliberately. It IS published, it IS committed, and
	// nothing renders it yet — which is the true state, and it would otherwise have shipped
	// as a green. Deleting this line is what P07.S07 does when a signature block renders it
	// (C19). The same limitation applies to `Record`/`Invitation` and is stated in the
	// package doc below rather than repeated per field.
	// **Reason corrected 2026-09-01: its own deletion condition HAS been met, and the entry stays
	// anyway.** It said "Deleting this line is what P07.S07 does when a signature block renders
	// it (C19)" — and P07.S07 shipped, `AppearanceLines` emits `Capacity: <capacity>`, and
	// /pending 286 now bounds it. What has not changed is the thing this map actually asserts:
	// the renderer is `internal/p2p`, which is not a declared reader of `ceremony.Party`, so no
	// reader named here consumes the field. The entry is accurate about that and the old sentence
	// was not.
	// **Corrected again /pending 558, and this time the correction is textual.** `ceremony.Party`
	// now names `internal/server/convene.go`, which contains one `.Capacity` — at `convene.go:123`,
	// writing a `convenePartyRequest`'s capacity INTO a new `ceremony.Party`. That is the producer
	// side, not a consumer, and the scan cannot tell the two apart: it proves a name is mentioned
	// in a named file. Nothing changes here because a park is checked BEFORE the reader loop, so
	// the field never reaches the match — but the sentence above would otherwise be false about
	// its own table, and this file's law is that its prose is evidence.
	"ceremony.Party.Capacity": "published and committed at P07.S02; the block renderer that " +
		"displays it is P07.S07 (C19). Delete this line then.",

	// **`pdfops.Fit`'s two INPUT measurements, parked where its verdict is not.**
	//
	// `OverrunPt` is read — `tellFitReport` puts it in the sentence the user sees, because
	// "too long by 119pt" is actionable where "too long" is not. `WidthPt` and `BoxPt` are the
	// two numbers it is derived from, and nothing renders either: a surface that showed them
	// would be telling the user "your text is 197pt and your box is 78pt", which is the same
	// fact twice in units they did not choose and cannot check.
	//
	// They stay on the struct because they are the ORACLE the width guard needs — `WidthPt` is
	// what TestStampWidthMatchesEmittedBBox compares against the form XObject pdfcpu emits.
	// That is a test reader, and tests do not count by this file's own rule, which is why they
	// are parked here rather than claimed. Same shape as `pdfops.SignatureWidget.*` above.
	//
	// Delete these two if a surface ever reports the box's own size — the "your box is too
	// small" half of the diagnosis, which today Nib does not offer.
	"pdfops.Fit.WidthPt": "the oracle TestStampWidthMatchesEmittedBBox holds pdfcpu to; no product surface renders it",
	"pdfops.Fit.BoxPt":   "the box half of that comparison; nothing reports a box's own size to a user",
}

func TestEveryPublishedObservableHasANamedReader(t *testing.T) {
	shapes := discoverObservables(t)

	// STIMULUS, and it is not decoration: without it every check below is equally true of a
	// scan that discovered nothing — which is how a guard reports full coverage of zero.
	if len(shapes) < 20 {
		t.Fatalf("discovered %d published observables; this tree has at least twenty across "+
			"%d packages. The discovery is broken, so everything below passes on almost "+
			"nothing.", len(shapes), len(observablePackages))
	}

	// **A PER-PACKAGE floor for the JSON-published packages, and it exists because the obvious
	// fix to /pending 347 was a vacuous green.** Adding `internal/server` to `observablePackages`
	// and changing nothing else makes this test pass while discovering **zero** shapes from it —
	// the package is unexported throughout, so the export test drops every one. A package in the
	// list then reads as covered, to this scan, to the graduation pass that dispositions its rows,
	// and to the next person who greps the list. That is worse than the gap it was meant to close.
	//
	// The global floor above cannot see it: 33 shapes from ten other packages clears "at least
	// twenty" comfortably. Only a floor that names the package can.
	for pkg := range jsonPublishedPackages {
		short := pkg[strings.LastIndex(pkg, "/")+1:]
		n := 0
		for name := range shapes {
			if strings.HasPrefix(name, short+".") {
				n++
			}
		}
		if n < 20 {
			t.Fatalf("discovered %d shape(s) from %s, which publishes dozens of JSON bodies to "+
				"the web client. A JSON-publishing package in the list that discovers nothing "+
				"READS AS COVERED and is worse than leaving it out — see jsonPublishedPackages.",
				n, pkg)
		}
	}

	readerCache := map[string]string{}
	readerSrc := func(t *testing.T, p string) string {
		if s, ok := readerCache[p]; ok {
			return s
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("reader %s named by the table does not exist: %v", p, err)
		}
		s := codeOnly(string(b))
		readerCache[p] = s
		return s
	}

	for _, name := range sortedKeys(shapes) {
		sh := shapes[name]
		if why, ok := excluded[name]; ok {
			if why == "" {
				t.Errorf("%s is excluded with no reason. An unexplained exclusion is how a "+
					"real unread observable gets parked and forgotten.", name)
			}
			continue
		}
		readers, ok := published[name]
		if !ok && strings.HasPrefix(name, "server.") {
			readers, ok = jsonShapeReaders, true
		}
		if !ok {
			// **The half that closes a CLASS rather than an instance.** A shape nobody
			// entered is invisible to a walk over entries — the P05 lesson, and the reason
			// the population above is discovered rather than listed.
			t.Errorf("%s (%s, %d field(s)) is published by an exported function and is in "+
				"neither the table nor the exclusions. Every observable that leaves its "+
				"package needs a named reader, or it is a field somebody set and nobody "+
				"was ever told.", name, sh.file, len(sh.fields))
			continue
		}
		for _, f := range sh.fields {
			if _, known := unreadKnown[name+"."+f]; known {
				continue
			}
			found := false
			for _, r := range readers {
				src := readerSrc(t, r)
				// **A JavaScript reader is also matched on the BARE tag, and the reason is the
				// language rather than laxity (/pending 347).** `.field` is how a RESPONSE is
				// consumed, but a REQUEST is built as an object literal, and the client writes
				// them as `{ angle: n }` or with shorthand `{ fingerprint, intent }` — neither of
				// which contains `.angle` or `.intent` anywhere. Held to the strict form, the
				// scan reported every request field unread while the client set all of them.
				//
				// **Keyed on the READER's language, not on the shape's package**, which is the
				// second cut at this: the first asked whether the shape came from the JSON-
				// publishing package, and `pdfops.WatermarkStyle` — which reaches the client
				// inside a server shape — was a false finding under it. What decides the idiom is
				// the file doing the reading.
				//
				// This stays within what the scan claims for itself one comment up: it proves a
				// NAME is mentioned in a named file, and a green means "no field is obviously
				// orphaned" rather than "correctly consumed".
				//
				// **A SHELL reader is matched the same way, for the same reason (/pending 23).**
				// A harness consumes JSON by KEY — `d.get("note")`, `d["heard"]` — and never as
				// `.note`, so the strict form reports every field of a harness-read shape unread
				// while the harness prints all of them. `build/pairrepro.sh:279-281` reads
				// `windowMs`, `heard` and `note` in exactly that idiom. The rule the comment above
				// states is *what decides the idiom is the file doing the reading*, and a `.sh`
				// reader is a second language with the same property; keying this on `.js` alone
				// was the rule stated for one of its two cases.
				//
				// **And it is matched as a KEY, not as any word (/pending 808 R5)** — `readerMentions`
				// says which shapes count. A bare word anywhere satisfied `armRequest.transport` and
				// `handoffResponse.launch` from prose-shaped code that read neither.
				if readerMentions(src, r, f, sh.tag[f]) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s.%s (%s) is published and no named reader mentions it: %v. "+
					"A produced-and-never-consumed field is not a nit — the whole point of "+
					"publishing it is that somebody is told.", name, f, sh.file, readers)
			}
		}
	}

	// **An entry that has since been FIXED must be deleted, and until /pending 349 nothing said
	// so.** `test/jsdom/published.test.mjs` has had this arm since it was written — it is what
	// told this sweep that `sessionStatus.diagnosis` had gained a reader — and the Go side, which
	// is the scan that covers `internal/server` at all, had only the missing-field arm below.
	//
	// The two failures are opposite and both matter. A park for a field that no longer EXISTS
	// silently covers the next field given that name; a park for a field that is now READ makes
	// the list stop describing anything, and quietly re-parks the field the day somebody deletes
	// its reader. The second is how a closed item's fix becomes invisible.
	{
		var fixed []string
		for k, why := range unreadKnown {
			// **Scoped to parks that name a tracked item, and the scope is the honest one.** A
			// park saying "/pending N keeps this unread" is a CLAIM ABOUT A DEFECT, and when the
			// item closes the entry has to go or the list stops describing anything. A park
			// saying "no product surface reports where a block landed" is a JUDGEMENT, and this
			// arm cannot adjudicate it: the matcher is deliberately loose — it accepts a key
			// of the same name on another shape, and a mention in the shape's own defining
			// package — so run over design parks it reports fixes that are not fixes. Measured on
			// first run: three flagged, and two were `pdfops.SignatureWidget.Page` and
			// `ceremony.Party.Capacity`, both correct as they stand.
			//
			// A loose matcher is safe in the direction the main loop uses it (a false match means
			// "not obviously orphaned", which under-reports) and unsafe in this one, where a
			// false match tells you to delete a legitimate entry.
			if !strings.Contains(why, "/pending") {
				continue
			}
			dot := strings.LastIndex(k, ".")
			if dot < 0 {
				continue
			}
			sh, ok := shapes[k[:dot]]
			if !ok {
				continue
			}
			f := k[dot+1:]
			readers, ok := published[k[:dot]]
			if !ok && strings.HasPrefix(k, "server.") {
				readers = jsonShapeReaders
			}
			for _, r := range readers {
				src := readerSrc(t, r)
				if readerMentions(src, r, f, sh.tag[f]) {
					fixed = append(fixed, k)
					break
				}
			}
		}
		sort.Strings(fixed)
		if len(fixed) > 0 {
			t.Errorf("these are parked in unreadKnown and now HAVE a reader — delete their "+
				"entries, or the list stops describing anything and silently re-parks each "+
				"field the day its reader is removed: %v", fixed)
		}
	}

	// An entry in unreadKnown for a field that no longer exists silently covers the next
	// field given that name. Same rule as the transport table's exemptions.
	for k := range unreadKnown {
		i := strings.LastIndex(k, ".")
		if i < 0 {
			t.Errorf("unreadKnown key %q is not <type>.<field>", k)
			continue
		}
		sh, ok := shapes[k[:i]]
		if !ok {
			t.Errorf("unreadKnown names %q but %s is no longer a published observable", k, k[:i])
			continue
		}
		if !contains(sh.fields, k[i+1:]) {
			t.Errorf("unreadKnown names %q but that field no longer exists. A parked entry "+
				"for a deleted field is a hole waiting for the next field of that name.", k)
		}
	}
	// The same, one level up, for exclusions.
	for k := range excluded {
		if _, ok := shapes[k]; !ok {
			t.Errorf("%s is excluded but is no longer a published observable", k)
		}
	}
	// **And for `published` itself, which was the one table nothing validated (2026-08-24,
	// P07.S02).** `unreadKnown` and `excluded` are both checked against the discovered set;
	// `published` was not, so a shape that stopped being discovered simply vanished from the
	// scan. Measured at the grill: adding ONE UNEXPORTED field to `ceremony.Party` drops it
	// out of discoverObservables entirely — the count went 26 → 25 and the run PASSED, with
	// nothing anywhere saying `ceremony.Party` was no longer covered.
	//
	// The stimulus floor below is `len(shapes) < 20`, so six shapes could have disappeared
	// before anything noticed. A coverage gate that silently stops covering something is the
	// vacuous green applied to itself.
	for name := range published {
		if _, ok := shapes[name]; !ok {
			t.Errorf("`published` names %q and it was NOT discovered as a published observable. "+
				"Either the type was renamed or deleted — in which case remove the entry — or it "+
				"stopped being discoverable (an unexported field will do it), in which case this "+
				"scan has quietly stopped covering a shape it claims to cover.", name)
		}
	}
	// **A shape's declared readers must include one OUTSIDE its declaring package (/pending 558).**
	// A field's reader set includes its own defining file and a struct definition mentions every
	// field it declares, so an all-in-package reader list reports full coverage over a shape
	// nothing outside the package reads — the hole this file confessed three times in prose and
	// never asserted. `internalShapes` carries what this closes, what it measurably does not, and
	// why the rule is shape-level rather than per-field.
	for _, name := range sortedKeys(shapes) {
		readers, ok := published[name]
		if !ok && strings.HasPrefix(name, "server.") {
			// `jsonShapeReaders` is web/app.js plus internal/cli, none of it in internal/server,
			// so these pass — but they are CHECKED rather than skipped, because the day that list
			// gains an internal/server file this arm is the only thing that would say so.
			readers, ok = jsonShapeReaders, true
		}
		if !ok {
			continue // already reported as untabled by the main loop above
		}
		pkgDir := filepath.Dir(shapes[name].file)
		outside := ""
		for _, r := range readers {
			if filepath.Dir(r) != pkgDir {
				outside = r
				break
			}
		}
		why, exempt := internalShapes[name]
		switch {
		case exempt && why == "":
			t.Errorf("%s is in internalShapes with no reason. An unexplained exemption is how a "+
				"shape that genuinely leaves its package stops being checked for it.", name)
		case exempt && outside != "":
			t.Errorf("%s is exempted as internal, but %s reads it from outside %s — delete the "+
				"entry. A stale exemption stops describing anything and silently re-exempts the "+
				"shape the day that reader is removed.", name, outside, pkgDir)
		case !exempt && outside == "":
			t.Errorf("%s (%s) declares readers %v and every one of them is inside %s. An "+
				"in-package consumer — a Verify, an accessor, a preimage builder — supplies the "+
				"selectors this match wants, so the shape reports a reader for all %d of its "+
				"fields while nothing outside its package reads any. Name a real out-of-package "+
				"reader, or record it in internalShapes with the reason it has none.",
				name, shapes[name].file, readers, pkgDir, len(shapes[name].fields))
		}
	}
	// **A NAMED READER MUST READ SOMETHING (/pending 558).** A reader that satisfies no field of
	// the shape it is named for is not a weak reader, it is a wrong one, and it does harm twice:
	// the shape reads as better covered than it is, and an out-of-package dead entry LAUNDERS the
	// arm above, which asks what the list says rather than what the files do.
	//
	// Measured on this tree: four, each a different kind of wrong, and all four are repaired in the
	// table above. `udpmux.Stats` named its own `internal/udpmux/mux.go` and satisfied 0 of 10 —
	// the entry /pending 558 was filed against. `vault.ExternalSigner` named
	// `internal/server/keys.go`, which does not contain the string `ExternalSigner` at all, so its
	// only live reader was in-package and the arm above would have passed it. The other two named
	// the file that EMBEDS the shape in a response rather than one that reads a field.
	//
	// Parked fields count here: the question is whether this file mentions the shape at all, not
	// whether the mention discharges anything. A reader named for a shape whose every field is
	// parked is still doing work — it is what the park will be checked against when it is deleted.
	for _, name := range sortedKeys(shapes) {
		sh := shapes[name]
		readers, ok := published[name]
		if !ok {
			// `jsonShapeReaders` is ONE shared list across ~54 shapes, so "reads no field of this
			// particular shape" is its normal case and not a defect. The per-field loop is what
			// covers those.
			continue
		}
		for _, r := range readers {
			src := readerSrc(t, r)
			live := false
			for _, f := range sh.fields {
				if readerMentions(src, r, f, sh.tag[f]) {
					live = true
					break
				}
			}
			if !live {
				t.Errorf("%s names %s as a reader and it mentions none of its %d field(s). A "+
					"reader that reads nothing is worse than no entry at all: the shape reads as "+
					"covered, and an out-of-package one launders the outside-the-package check. "+
					"Name the file that actually reads it, or drop the entry.",
					name, r, len(sh.fields))
			}
		}
	}

	// The mirror of the arms above: an exemption for a shape the scan no longer discovers is a
	// hole waiting for the next shape of that name, exactly as for `excluded` and `unreadKnown`.
	for k := range internalShapes {
		if _, ok := shapes[k]; !ok {
			t.Errorf("internalShapes names %q but it is no longer a published observable", k)
		}
	}

	t.Logf("scanned %d published observables across %d packages", len(shapes), len(observablePackages))
}

type observable struct {
	file   string
	fields []string
	// tag is the json name per field, where it has one. A JS reader sees `oneProceeding`,
	// never `OneProceeding`, so a scan that only ever looked for the Go name would report
	// every client-rendered field as an orphan — and the reader would learn to ignore it.
	tag map[string]string
}

// discoverObservables finds every exported struct that (a) has at least one exported field,
// (b) has NO unexported fields, and (c) is returned by an exported function or method.
//
// (b) is what separates an observable from a HANDLE. `udpmux.Mux`, `rendezvous.Server`,
// `p2p.Conn` and `vault.Vault` are all returned by exported constructors and none of them is
// a published fact — they are objects with methods, carrying unexported state. A struct whose
// every field is exported is carrying data outward, which is the thing that can be published
// and unread.
func discoverObservables(t *testing.T) map[string]observable {
	t.Helper()
	out := map[string]observable{}
	type embedCheck struct{ owner, embed string }
	var embedChecks []embedCheck
	// Every candidate, including those the "returned by an exported function" filter drops — see
	// the promotion in the deferred pass below.
	allCands := map[string]observable{}
	for _, pkg := range observablePackages {
		files, err := filepath.Glob(filepath.Join(pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		type cand struct {
			file   string
			fields []string
			tag    map[string]string
			// embeds names each embedded type. An embed carries fields this scan cannot
			// attribute to THIS shape; what it must not do is make the shape vanish.
			embeds []string
		}
		cands := map[string]cand{}
		returned := map[string]bool{}
		short := pkg[strings.LastIndex(pkg, "/")+1:]
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			af, perr := parser.ParseFile(fset, f, nil, 0)
			if perr != nil {
				t.Fatal(perr)
			}
			ast.Inspect(af, func(n ast.Node) bool {
				switch d := n.(type) {
				case *ast.TypeSpec:
					st, ok := d.Type.(*ast.StructType)
					if !ok || st.Fields == nil {
						return true
					}
					// See jsonPublishedPackages: where a shape leaves as JSON, being unexported
					// is the normal case rather than a sign it stays home.
					if !d.Name.IsExported() && !jsonPublishedPackages[pkg] {
						return true
					}
					var fields []string
					var embeds []string
					tags := map[string]string{}
					unexported := false
					for _, fl := range st.Fields.List {
						if len(fl.Names) == 0 {
							// **An embed is RECORDED, not a reason to drop the shape (/pending 284).**
							//
							// This used to set `unexported`, which discarded the whole struct: an
							// embed carries fields the scan cannot attribute here, so the shape was
							// treated as unscannable. `discovery.Seen` embeds `Announcement`, so it
							// had never been discovered at all, and the `published` entry naming its
							// readers claimed coverage it never had.
							//
							// The entry filed against this asked how many OTHER shapes embed and said
							// nobody had counted. Counted: across all ten scanned packages, of 56
							// exported data shapes, **exactly one embeds** — `Seen` — and the type it
							// embeds is itself discovered. So the blast radius the entry was waiting
							// on is one shape and one field.
							embeds = append(embeds, embedName(fl.Type))
							continue
						}
						jt := ""
						if fl.Tag != nil {
							if k := strings.Index(fl.Tag.Value, `json:"`); k >= 0 {
								rest := fl.Tag.Value[k+6:]
								jt = rest[:strings.IndexAny(rest+`"`, `",`)]
							}
						}
						for _, nm := range fl.Names {
							if nm.IsExported() {
								fields = append(fields, nm.Name)
								if jt != "" && jt != "-" {
									tags[nm.Name] = jt
								}
							} else if !jsonPublishedPackages[pkg] {
								// An unexported field cannot be serialised, so in a
								// JSON-publishing package it is not published and its presence
								// says nothing about the shape. Elsewhere it means the scan
								// cannot see the whole shape, which is a reason to skip it.
								unexported = true
							}
						}
					}
					// In a JSON-publishing package the json TAG is the evidence of publication:
					// an unexported struct with no tags is an internal record, not an observable.
					keep := len(fields) > 0 && !unexported
					if jsonPublishedPackages[pkg] {
						keep = len(tags) > 0
					}
					if keep {
						cands[d.Name.Name] = cand{file: f, fields: fields, tag: tags, embeds: embeds}
					}
				case *ast.FuncDecl:
					if !d.Name.IsExported() || d.Type.Results == nil {
						return true
					}
					for _, r := range d.Type.Results.List {
						for _, id := range typeIdents(r.Type) {
							returned[id] = true
						}
					}
				}
				return true
			})
		}
		for name, c := range cands {
			allCands[short+"."+name] = observable{file: c.file, fields: c.fields, tag: c.tag}
		}
		for name, c := range cands {
			// Nothing RETURNS a JSON-published shape — `writeJSON` consumes it in place — so the
			// return test would drop every one of them and report the package as clean.
			if !returned[name] && !jsonPublishedPackages[pkg] {
				continue
			}
			// **An embed is fine when the embedded type is ITSELF covered, and a finding when it
			// is not.** `Seen`'s own field is `From`; its embedded half is covered through the
			// separate `discovery.Announcement` entry, so walking into the embed here would make
			// `Seen`'s reader repeat every field `Announcement` already requires.
			//
			// What must not happen is the old behaviour — silently dropping the shape — because a
			// shape that vanishes from the scan takes its coverage with it and looks exactly like
			// a shape that was never published. So an embed whose type is not discovered is
			// reported BY NAME rather than dropped quietly.
			// **The embed check is DEFERRED to after every package, and the reason is a real
			// miss (/pending 347).** It used to ask whether the embedded type was discovered in
			// THIS package, which is the wrong question for a cross-package embed:
			// `server.attestationView` embeds `p2p.SignerAttestation` and
			// `server.watermarkParam` embeds `pdfops.WatermarkStyle`, both of which are
			// discovered — under their own package's key. Asked per package, both read as
			// "covered by nothing" and the scan reported two false findings the moment
			// `internal/server` entered it. Asked once at the end, against everything discovered,
			// it answers what it means to.
			for _, e := range c.embeds {
				embedChecks = append(embedChecks, embedCheck{owner: short + "." + name, embed: e})
			}
			out[short+"."+name] = observable{file: c.file, fields: c.fields, tag: c.tag}
		}
	}
	// The deferred embed validation — see the comment at the append above. An embed whose type is
	// discovered ANYWHERE is covered by that shape's own entry; one discovered nowhere is reported
	// by name rather than dropped quietly, because a shape that vanishes takes its coverage with
	// it and reads identically to a shape that publishes nothing.
	for _, ec := range embedChecks {
		covered := false
		for full := range out {
			if full[strings.LastIndex(full, ".")+1:] == ec.embed {
				covered = true
				break
			}
		}
		// **A type EMBEDDED by a published shape is itself published, whatever the return
		// filter says (/pending 347).** `pdfops.WatermarkStyle` is exported and json-tagged and
		// is only ever a PARAMETER — `StampWatermark(pdf, text, st)` — so "returned by an
		// exported function" drops it. It still reaches the wire, inside `server.watermarkParam`,
		// and its four fields are as published as any other. Promoting it here is the rule the
		// return filter is a proxy for, applied where the proxy is wrong.
		if !covered {
			if c, ok := allCands[ec.embed]; ok {
				out[ec.embed] = c
				covered = true
			}
			for full, c := range allCands {
				if full[strings.LastIndex(full, ".")+1:] == ec.embed {
					out[full] = c
					covered = true
					break
				}
			}
		}
		if !covered {
			t.Errorf("%s embeds %s, which this scan does not discover — so %s's fields are "+
				"covered by nothing. Give %s an entry, or record here why it cannot have one.",
				ec.owner, ec.embed, ec.embed, ec.embed)
		}
	}
	return out
}

// readerMentions is the ONE answer to "does this reader file mention this field" (ADR-009), for
// every arm of this census and for `observablecensus_test.go`. It was five copies that disagreed:
// the fixed-park arm took the bare tag from a `.js` reader only while the other three took `.sh`
// too, and every copy matched `.f` as a PREFIX — so `.end` was satisfied by `.ended` and `.id` by
// `.idle`, and a park could be "read" by a different field (/pending 808, R5).
//
//   - `.Field` or `.tag` as a SELECTOR, bounded after: a response consumed in Go or JavaScript.
//   - In a JavaScript or shell reader, the tag as a KEY — `tag:`, a shorthand `{ tag, … }`, or a
//     quoted `"tag"` / `'tag'` — which is how a request literal is written and how a harness reads
//     JSON (`d.get("note")`, `d["heard"]`). A bare word anywhere else is not a reading of the field:
//     `state` in `if (state)` says nothing about a response's `state`.
//
// It still proves only that a NAME is mentioned in a named file, as the scan has always said of
// itself; what it no longer does is let one name stand in for another.
func readerMentions(src, reader, field, tag string) bool {
	if mentionsSelector(src, field) || (tag != "" && mentionsSelector(src, tag)) {
		return true
	}
	if tag == "" || !(strings.HasSuffix(reader, ".js") || strings.HasSuffix(reader, ".sh")) {
		return false
	}
	return mentionsKey(src, tag)
}

// mentionsSelector reports whether src contains `.tok` with tok ending at an identifier boundary.
func mentionsSelector(src, tok string) bool {
	return eachWord(src, tok, func(j int) bool { return j > 0 && src[j-1] == '.' })
}

// mentionsKey reports whether src uses tok as an object key or a quoted name: `tok:`, a shorthand or
// destructured `{ tok, … }` / `{ tok = dflt }`, or tok between matching quotes — where an escaped
// closing quote counts, so a JSON body written inside a shell string (`\"transport\":`) is seen.
func mentionsKey(src, tok string) bool {
	return eachWord(src, tok, func(j int) bool {
		end := j + len(tok)
		if j > 0 && (src[j-1] == '"' || src[j-1] == '\'') {
			q := src[j-1]
			if end < len(src) && src[end] == q {
				return true
			}
			if end+1 < len(src) && src[end] == '\\' && src[end+1] == q {
				return true
			}
		}
		k := end
		for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
			k++
		}
		if k < len(src) && src[k] == ':' && (k+1 >= len(src) || src[k+1] != ':') {
			return true
		}
		i := j - 1
		for i >= 0 && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n') {
			i--
		}
		if i < 0 || (src[i] != '{' && src[i] != ',') || k >= len(src) {
			return false
		}
		switch src[k] {
		case ',', '}', '\n':
			return true
		case '=':
			return k+1 >= len(src) || (src[k+1] != '=' && src[k+1] != '>')
		}
		return false
	})
}

// eachWord calls ok at every whole-identifier occurrence of tok in src and reports whether any
// returned true.
func eachWord(src, tok string, ok func(j int) bool) bool {
	for i := 0; ; {
		j := strings.Index(src[i:], tok)
		if j < 0 {
			return false
		}
		j += i
		if (j == 0 || !isWordByte(src[j-1])) && (j+len(tok) >= len(src) || !isWordByte(src[j+len(tok)])) && ok(j) {
			return true
		}
		i = j + 1
	}
}

func isWordByte(b byte) bool {
	return b == '_' || b == '$' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// embedName is the bare type name of an embedded field — `Announcement`, `p2p.Channel`'s
// `Channel`, `*Foo`'s `Foo`. Only the name is needed: the question is whether the scan discovered
// a shape by that name in the same package.
func embedName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return embedName(v.X)
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return "?"
}

// typeIdents pulls the bare type names out of a result expression, through pointers, slices,
// maps and arrays — a `map[string]Invitation` publishes Invitation just as a bare return does.
func typeIdents(e ast.Expr) []string {
	switch v := e.(type) {
	case *ast.Ident:
		return []string{v.Name}
	case *ast.StarExpr:
		return typeIdents(v.X)
	case *ast.ArrayType:
		return typeIdents(v.Elt)
	case *ast.MapType:
		return append(typeIdents(v.Key), typeIdents(v.Value)...)
	case *ast.SelectorExpr:
		return []string{v.Sel.Name}
	}
	return nil
}

// codeOnly strips comments before anything looks for a read.
//
// **A mention is not a read**, and without this the check is satisfied by prose ABOUT the
// field. Measured on the JS side: `Record.version` was declared read, the read was deleted,
// and the scan still passed — because a doc comment said "see Record.Version". Two guards in
// this repo have now had that hole; this one is born without it.
func codeOnly(src string) string {
	var b strings.Builder
	inBlock := false
	for _, line := range strings.Split(src, "\n") {
		for inBlock {
			i := strings.Index(line, "*/")
			if i < 0 {
				line = ""
				break
			}
			line = line[i+2:]
			inBlock = false
		}
		if i := strings.Index(line, "/*"); i >= 0 {
			if j := strings.Index(line[i:], "*/"); j >= 0 {
				line = line[:i] + line[i+j+2:]
			} else {
				line = line[:i]
				inBlock = true
			}
		}
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func sortedKeys(m map[string]observable) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// TestReaderMentionsIsWordBounded pins the matcher every arm above shares (/pending 808 R5). Each
// row is a shape this census met: `.Token` satisfying a read through `.TokenMatches`, a bare
// `transport` in code that read no response, and the destructuring and escaped-JSON forms the
// tightened matcher must still see.
func TestReaderMentionsIsWordBounded(t *testing.T) {
	for _, c := range []struct {
		src, reader, field, tag string
		want                    bool
	}{
		{"instance.TokenMatches(h, s)", "x.go", "Token", "token", false},
		{"if r.Token == \"\" {", "x.go", "Token", "token", true},
		{"st.ended = true", "a.js", "End", "end", false},
		{"return st.end;", "a.js", "End", "end", true},
		{"if (transport) go();", "a.js", "Transport", "transport", false},
		{"body: JSON.stringify({ fingerprint, transport })", "a.js", "Transport", "transport", true},
		{"const { docs = [], activeId = '' } = await res.json();", "a.js", "ActiveID", "activeId", true},
		{"if (activeId == x) {}", "a.js", "ActiveID", "activeId", false},
		{`post B /x "{\"transport\":\"tcp\"}"`, "a.sh", "Transport", "transport", true},
		{`print(h["transport"])`, "a.sh", "Transport", "transport", true},
		{`echo transport`, "a.sh", "Transport", "transport", false},
		{`x := "transport"`, "x.go", "Transport", "transport", false},
	} {
		if got := readerMentions(c.src, c.reader, c.field, c.tag); got != c.want {
			t.Errorf("readerMentions(%q, %s, %s/%s) = %v, want %v", c.src, c.reader, c.field, c.tag, got, c.want)
		}
	}
}
