// Package server is Nib's local HTTP server: it serves the embedded UI and a
// small JSON API for opening, fetching, and saving the current PDF.
//
// The interactive fill itself happens in the browser via pdf.js — its
// saveDocument() writes the user's form edits back into the PDF and hands the
// finished bytes to /api/save, which persists them. The server's PDF role in M1
// is therefore just I/O plus signature verification; pdfcpu-side operations
// (stamp, flatten, sign, headless fill) arrive in later milestones.
package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/netip"
	"nib/internal/atomicfile"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"nib/internal/instance"
	"nib/internal/p2p"
	"nib/internal/pdfops"
	"nib/internal/pdfread"
	"nib/internal/peercred"
	"nib/internal/sign"
	"nib/internal/vault"

	"golang.org/x/sync/singleflight"
	"nib/internal/addrscope"
)

// maxPDFBytes caps how large a PDF the server will read or accept on save.
const maxPDFBytes = 200 << 20 // 200 MiB

// parseMultipart caps the request body at max, parses the multipart form, and
// hands back a cleanup that removes any parts the parser spilled to temp files as
// soon as the handler is done with them. The CAP is what a caller must not skip: a
// bare r.FormValue parses the same form with no limit on the body. (The cleanup is
// not what stops a leak — net/http's finishRequest calls MultipartForm.RemoveAll
// after every handler; this comment said otherwise until /pending 773.) On failure
// it writes the 400 and returns ok=false.
//
//	cleanup, ok := parseMultipart(w, r, maxPDFBytes)
//	if !ok {
//		return
//	}
//	defer cleanup()
func parseMultipart(w http.ResponseWriter, r *http.Request, max int64) (cleanup func(), ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	// **Small in memory, the rest on disk** (ADR-185, D31(3)). `ParseMultipartForm(max)` kept up to `max`
	// (200 MiB) in RAM and the caller's `io.ReadAll` copied it again; the overflow now goes to the spill
	// directory `tempdir.Claim` made the process's temp dir, where it is swept if Nib dies. The total is
	// still bounded by the MaxBytesReader above.
	if err := r.ParseMultipartForm(multipartMemory); err != nil {
		httpError(w, http.StatusBadRequest, "could not parse upload")
		return nil, false
	}
	return func() { _ = r.MultipartForm.RemoveAll() }, true
}

// multipartMemory is how much of an upload is held in memory before it spills to disk.
const multipartMemory = 8 << 20

// maxFieldBody caps the body of a route that reads a few short form fields and no file.
const maxFieldBody = 1 << 16

// capFields is parseMultipart's cap for a route whose body is OPTIONAL — a flag, a method name, a
// password — and may not be there at all, so parseMultipart's "could not parse upload" would
// refuse the ordinary request. A bare r.FormValue parses a multipart body implicitly with no
// limit on it: 32 MiB of it held in memory and the rest written to temp files, for a route that
// wanted one word (/pending 627). Past the cap the parse fails and the fields read as absent.
func capFields(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFieldBody)
}

// docID names one open document. It is deliberately two fields rather than a
// packed integer, so a test can fail on one without the other.
//
// Seq is monotonic for the life of the process and is **never reused** — not
// reclaimed when a document closes, never an index into the registry. That is the
// whole of ADR-001's second half: the pinning law reduces to an id comparison, so
// a recycled id defeats it silently and completely (close document 3, open another
// that is also 3, and an operation pinned to the old one passes its check and
// commits to the new). Cheap to get right here; impossible to detect later,
// because the failure looks like a correct comparison.
//
// Epoch is a per-process nonce, and it is why Seq alone is not enough. Seq restarts
// at 1 when the process does. Normally unreachable — the default bind is
// 127.0.0.1:0, so a restart takes a new port and a surviving browser tab cannot
// reconnect — but NIB_ADDR pins a fixed port for headless runs (cmd/nib/main.go),
// and there a stale tab reconnects and can name an id the new process has since
// reassigned. Same corruption, crossing a process boundary.
type docID struct {
	Epoch string
	Seq   uint64
}

func (d docID) String() string { return d.Epoch + ":" + strconv.FormatUint(d.Seq, 10) }

// valid reports whether this id names anything. The zero docID never does: Seq
// starts at 1, so a zero-valued id is "unset" and can never collide with a real one.
func (d docID) valid() bool { return d.Seq != 0 && d.Epoch != "" }

// document is one open PDF in the session.
type document struct {
	// id is assigned once, at open, and never changes or repeats. See docID.
	id docID

	// path is the local file the document was opened from. Empty when the
	// document was uploaded through the browser (no server-side path), in which
	// case it cannot be saved in place.
	path string
	// name is the display name for a document with no path.
	//
	// Three routes (/api/upload, /api/combine and the since-retired /api/office) set docResponse.Name after the
	// fact and it was stored nowhere, so `docName(doc.path)` returned "" for them forever
	// after — and `GET /api/docs` reported that. The client only assigns originalName when
	// meta.name is truthy, so after a reload the tab rendered "Untitled" and export
	// defaults reverted to "document". That is the second half of the very defect
	// /api/docs was built to fix: it restored their REACHABILITY and not their identity.
	name string
	// imported is the base name of the file this document was converted from, or "" for a document that is a PDF
	// as it came (ADR-185, S02b). It is NOT what names the tab (that is `name`, `<base>.pdf`), it is what the window
	// says once when the import happens, and it rides only on the answer of the route that did the import —
	// never on `/api/docs`, or a second window would announce every import again (Y1).
	imported string
	// importLost is what the conversion `imported` names left out (/pending 956): a message's attachments, a book's
	// unreadable chapters. Rides with `imported`, on the same answers only.
	importLost importLoss
	// srcPath is the file a CONVERTED document was made from (a photo, a .docx), or "" for every other
	// document (ADR-214). `path` stays empty for these on purpose (a Save through it would destroy the
	// file the person opened), so this is the one place their folder survives; the save dialogs start
	// there. Written once before registration, like `path`, and never read to write anything.
	srcPath string
	data    []byte
	sig     sign.Status
	// rev counts the installs of `data` since this document was registered: 0 as opened, +1 at every
	// write of `data`. Written only by `install` (ADR-146), under s.mu; sent as docResponse.Rev and
	// echoed by the routes that commit a client's posted bytes. See commitMutation.
	rev uint64

	// ceremony is the id of the ceremony this document is the baton for, or "" for every
	// ordinary document (P07.S05). Written by `installCeremonyResult` and, on the convener's own
	// document, by the convene route.
	//
	// **It exists so a relay REPLACES rather than accumulates.** Each hop of an N-party ceremony
	// used to arrive through `addDoc`, which opens a document alongside whatever is already
	// there — so a nine-party relay left the convener holding nine copies of one proceeding,
	// against a count cap of eight. Keyed on the ceremony rather than on the name because a name
	// is user-visible text that can collide, and the thing being identified is the proceeding.
	ceremony string

	// undo/redo are this document's own history. They live here rather than on the
	// Server because a per-server ring means an operation on one document pops a
	// state belonging to another — the same class of defect as an unpinned
	// operation, arriving through the history instead of through a route (D8).
	//
	// The byte budget that bounds them is NOT per-document: see trimHistoryLocked.
	undo [][]byte // prior document states, oldest first
	redo [][]byte // states rolled back by undo

	// flags caches FlagsJSON(data): the embedded signing placeholders, whose extraction
	// is a FULL PDF PARSE (api.Properties). Without the cache every docResponse paid one
	// — and docResponse is built by every document route's reply, including /api/docs,
	// which builds one PER OPEN DOCUMENT. A boot restore with eight tabs parsed eight
	// whole PDFs to answer a question none of them had changed the answer to.
	//
	// flagsFor is the exact slice `flags` was computed from, and identity is the
	// staleness test: doc.data is always REPLACED wholesale and never mutated in place
	// (all six writers assign a fresh slice), so a different backing array means
	// different bytes. That is the same invariant docResponse's unlocked read already
	// rests on — this cache adds no new assumption, and breaking that invariant breaks
	// both at once.
	flags    json.RawMessage
	flagsFor []byte
	// xfa is docResponse.XFA for the bytes `flags` was computed from — read by the same parse, cached by the
	// same rule (ADR-145).
	xfa string
	// label and tagged are docResponse.ConformanceLabel and docResponse.Tagged for those same bytes (ADR-147).
	label  string
	tagged bool
	// unoptimized is docResponse.Unoptimized for those same bytes (/pending 766 part 7).
	unoptimized bool
	// unreadLists is docResponse.UnreadLists for the same bytes, cached with it.
	unreadLists []string

	// historyEvicted records that this document's history was dropped to keep the
	// global budget, rather than never having existed. Without it the two are
	// indistinguishable on the wire — `canUndo:false` reads identically for "you
	// have made no edits" and "your edits are no longer undoable" — which is the
	// silent eviction the plan-review pin refuses. Sticky: it describes something
	// that happened to the document, and it is cleared only by a barrier or a
	// fresh history.
	historyEvicted bool
	// taggingDropped records that some operation on this document removed a tagging claim it
	// arrived with — law 2's `dropped-with-notice`, ADR-031. Sticky for the document's life; see
	// noteTaggingFate for why it is not per-operation.
	taggingDropped bool
	// lostAnnots and lostFields are how many annotations and `/AcroForm` fields operations on this
	// document have destroyed (/pending 574). Sticky and ACCUMULATING, where taggingDropped is a
	// latch: losing three comments and then two form fields cost the user five things, and a
	// per-operation figure would report the last one. Written only by noteTaggingFate, which is the
	// only place a document's before and after are both in hand.
	lostAnnots int
	lostFields int

	// disk is what the file at `path` looked like when this document last agreed with
	// it — nil for a path-less document, which has no file to disagree with. Written
	// under s.mu like every other field here, and read only through diskSnapshot:
	// unlike `path` it is NOT write-once (handleSave re-records it), so the unlocked
	// reads `path` gets away with would be a real race on this one. See diskstate.go.
	disk *diskState
	// wrote is the stamp of a file Nib ITSELF wrote at `path` in a save whose bytes the document then
	// could not take (the late cap refusal in handleSave), or nil. `disk` is left alone there, so the
	// banner goes on saying the file differs from what is open — which is true — and the next save's
	// 412 test accepts a file that still matches this stamp, because it is Nib's own write and not
	// someone else's (/pending 784 part 1). Cleared wherever `disk` is re-stamped: see `agreeWithDisk`.
	wrote *diskState
}

// Server holds the embedded UI, the auth session, and the current document.
type Server struct {
	web       fs.FS
	legal     fs.FS  // LICENSE + THIRD-PARTY-NOTICES.md, served read-only for the About dialog
	configDir string // where the vault lives (os.UserConfigDir()/nib)
	// deliveryRearm is set by `EnableDeliveryRearm`, which only a real Nib process calls. See
	// that method: constructing a Server must not put a socket on the network.
	deliveryRearm atomic.Bool
	version       string // running build version, reported by the update check and the About dialog
	// scanKnown is the set of scanner names the last list gave (/pending 903). A scan is accepted only for a name in it:
	// the route is handed a string, and a device name is a program's argument, not a place to take on trust.
	scanMu    sync.Mutex
	scanKnown map[string]bool
	// revisionFlight collapses concurrent requests for one document's signed version into one walk (P02.S03, I5): a
	// double click on a 512 MiB document would otherwise pay two full recoveries.
	revisionFlight singleflight.Group
	// revisionFor is sign.SignedRevisionFor; nil means that. A seam only for the single-flight tests, which must count
	// walks and hold one open — the route's behaviour is otherwise sign's.
	revisionFor func(pdf []byte, fingerprint string) sign.SignedRevision

	setupMu sync.Mutex // serializes first-run vault setup so AutoSetup runs once

	// sweepMu serializes the ceremony-directory sweep; see inCeremonySweep, which is the only
	// place it is taken (runCeremonySweep is its detached form). Separate from `mu` for setupMu's reason — the sweep reads
	// `~/nib/ceremonies`, moves directories and binds a socket, and the request lock is never
	// held across file I/O.
	sweepMu sync.Mutex

	// windows counts the windows currently holding a stream open; see window.go.
	windows liveWindows

	// push carries hand-offs to the open windows and remembers a window that was asked for and
	// has not connected yet; see handoffpush.go (ADR-086).
	push handoffPush
	// idleExit is D2's answer for THIS process: did it launch a browser, and is it therefore
	// waiting for a window at all. Set once at startup through `ArmIdleExit`; read by P01.S04.
	idleExit atomic.Bool
	// shuttingDown is set by Shutdown (ADR-185); the install door refuses once it is.
	shuttingDown atomic.Bool
	// queuedUpload is the declared bytes of upload bodies admitted and not yet finished (admitUpload).
	queuedUpload atomic.Int64
	// idle is P01.S04's grace and its two cancel counters (D4).
	idle idleExitTimer
	// dl is the one release download this process will run, broadcast to every window (ADR-039).
	//
	// **Here rather than on `session`**, which is the ceremony's state: a download is not a
	// proceeding, has no roster and no arm, and outlives nothing. It sits beside `windows` because
	// it shares their stream — the progress rides the connection a window already holds, so it
	// costs no second EventSource and cannot inflate the window count the idle exit reads.
	//
	// Carries its own mutex, so it stays out of the `mu` block below.
	dl downloadState
	// vaultWake wakes the window streams when the open vault has put itself back over an older
	// copy; see vaultrestored.go (ADR-159). Its own mutex, like dl.
	vaultWake vaultRestoreWake
	// pqProblem is why the adopted vault was not given the post-quantum layer at its unlock (ADR-251), "" when it was or
	// already had it. Shown on the keys page. Guarded by mu.
	pqProblem string
	// quit tells the window streams that Quit was pressed, so each window can close itself (ADR-169).
	quit quitTell

	mu    sync.Mutex
	vault *vault.Vault // unlocked vault, nil until the SSH key unlocks it
	csrf  string       // per-process token, handed only to a caller holding a launch key (ADR-053/054); vault-independent
	// launchKeys are the outstanding single-use keys a window's URL fragment carries (launch.go).
	launchKeys []launchKey
	// launchPeerOwner stands in for the kernel's answer to "who owns the connection this trade
	// arrived on" (launchpeer.go, ADR-157); nil outside tests. peerUnknownOnce says once that the
	// question cannot be asked here.
	launchPeerOwner func(local, peer netip.AddrPort) (uint32, peercred.State)
	peerUnknownOnce sync.Once

	// legMu guards legs: the delivery round's in-flight leg, per ceremony (/pending 370).
	//
	// **A round is synchronous and can run for hours, and until this it published nothing until it
	// returned.** `handleCeremonyDeliver` walks one leg per party that has not acknowledged, and a
	// leg to a party that is not listening burns `connectDeadline` — 300 s, measured at tier 4. At
	// `ceremony.MaxRoster` that is 31 legs, so the ceiling on one POST is over two hours of a
	// spinner that could not be told from a hung process.
	//
	// **In memory rather than on disk, and the reason is the property being reported.** The
	// durable `markDelivered` markers already record what SUCCEEDED, and a reader of those cannot
	// close this gap: the marker only appears on success, so during the 300 s stall it is exactly
	// what does not move. What a watcher needs is liveness, and an artifact is evidence something
	// STARTED and never that it is still running (`~/.claude/CLAUDE.md`'s presence rule) — a
	// crashed round would leave a stale "attempting" file claiming forever that it was working.
	// This map dies with the process, which is the correct semantics for "a round is running".
	//
	// **Nothing does I/O under this lock.** `armWindowFor` once did 128 MiB-capable disk I/O under
	// the mutex `status()` polls, and this is read by a poll on exactly that cadence.
	// **Keyed by `(ceremony id, party)`, and the key is a TYPE rather than a convention**
	// (/pending 387's sibling, found by the same deepdive). It was keyed on the ceremony id
	// alone, which is unique only because the round walks one leg at a time — an accident of the
	// walk, not a property of a leg. Under `/pending 376`'s W concurrent legs every leg of one
	// ceremony collides on one entry, and the FIRST to finish deletes the record the others are
	// still represented by, so the watcher reports a quiet ceremony while W-1 legs are running.
	// A struct key makes keying on the ceremony alone unrepresentable, which is what a guard
	// would otherwise have to assert.
	legMu sync.Mutex
	legs  map[legKey]deliveryLeg
	// hops is the convener's in-flight dial per (ceremony, party), guarded by legMu above
	// (P01.S02b). It is a LOCK and `legs` is a REPORT, which is why they are different maps
	// sharing one mutex rather than one map doing both jobs: a reporting entry is written for a
	// leg that has already started and read by a watcher, where this one has to be taken and
	// refused atomically before anything starts.
	hops map[legKey]bool
	// rounds is the delivery round in flight per ceremony id, guarded by legMu (/pending 497).
	// Also a LOCK: two rounds on one ceremony walked the same parties at once, and the only thing
	// that stopped a second was a button's `disabled` — which a panel rebuild replaces.
	rounds map[string]bool

	// punchMu guards punchBudgets: D33's per-(hop, side) packet counters, keyed by
	// **`(ceremony id, hop)`** (P07.S09b; re-keyed P08.S05h). Held here because a "side" is this
	// MACHINE in a HOP, and the two `ceremonyID`s that punch for one hop — the armed one and the
	// dialing one — do not outlive each other. Before this each built its own and a side emitted
	// twice the law figure.
	//
	// **This sentence read "keyed by ceremony id … a side is this MACHINE in a proceeding" until
	// P08.S05h, and both halves were wrong together.** A proceeding is a ceremony, so a key naming
	// the proceeding cannot name the hop — while D33 says the unit IS the hop, by amendment, and
	// gives the reason: a per-ceremony budget is exhausted inside the first hop. The field
	// declaration is the first place a reader looks, which is why the correction lands here and
	// not only at `punchBudgetFor`.
	punchMu      sync.Mutex
	punchBudgets map[string]*punchBudget

	// The document registry. Today it holds at most one entry and every route
	// acts on the active id, so behaviour is identical to the single `doc` field
	// this replaces — the registry exists so that P03.S02 can put ids on the wire
	// and later phases can hold several. Reached through activeDoc()/activeDocLocked()
	// and never read directly, which is what keeps the ~16 call sites' guard shape
	// (`doc := …; if doc == nil`) intact and the diff reviewable.
	docs     []*document // open documents, in open order
	activeID docID       // the document routes act on unless told otherwise
	nextSeq  uint64      // monotonic; incremented per open, never reset or reclaimed
	epoch    string      // per-process nonce; see docID

	// maxHistoryBytes overrides the global history budget. Zero means maxUndoBytes,
	// which is what production always uses; only the eviction tests set it, so they
	// can exercise the budget with kilobytes rather than a quarter of a gigabyte.
	maxHistoryBytes int

	// maxDocBytes overrides the aggregate open-document ceiling, on exactly the same terms
	// and for exactly the same reason: the cap is 512 MiB, and a test that drove it for real
	// spent ten minutes allocating and copying three quarters of a gigabyte before it made
	// its first assertion. Zero means maxOpenBytes, which is what production always uses.
	maxDocBytes int

	// historyEvictions counts documents whose history has been dropped to keep the
	// global byte budget. Class-1: read by the eviction tests, and the only place a
	// silent eviction would show up as a number rather than as a missing effect.
	historyEvictions uint64

	// instanceToken authenticates GET /api/instance — the probe a second launch uses
	// to ask "is the Nib named in the rendezvous record still alive, and is it you?".
	// Empty means this server published no record (a headless run, a test), and the
	// route then refuses everything, which is the honest answer: there is nothing to
	// identify against.
	//
	// **Atomic, NOT under `s.mu`** (/pending 783). The probe is answered on a two-second
	// budget, and every route that holds the global mutex for longer — a large commit, a
	// verify — used to make a live Nib read as a dead one, so the next launch cleared its
	// record and started a second Nib. Neither value is anything else's invariant, so
	// nothing is lost by reading it without the lock.
	instanceToken atomic.Pointer[string]

	// handoffSecret authorises POST /api/handoff (D20). Separate from instanceToken:
	// one proves identity, the other grants a verb. Atomic for instanceToken's reason.
	handoffSecret atomic.Pointer[string]

	// pendingOpens holds paths handed off while the vault was locked, drained by
	// adoptVault. Memory only and bounded — see queuePendingOpen.
	pendingOpens []string

	sess session // armed live co-signing listener (Nib's one routable surface)
}

// New returns a Server serving the given UI asset tree (and licence texts), with
// its vault in configDir. version is the running build, surfaced by the update
// check and the About dialog.
func New(web, legal fs.FS, configDir, version string) *Server {
	// Install the vendored non-Latin OCR fonts now, before any request can trigger
	// pdfcpu's once-only font-registry load (see pdfops.InstallOCRFonts). A failure
	// only costs Thai/Devanagari OCR, so log and carry on rather than refuse to boot.
	if err := pdfops.InstallOCRFonts(); err != nil {
		log.Printf("server: could not install OCR fonts: %v", err)
	}
	// The epoch is per-process and is minted before anything can open a document,
	// so no id can ever be issued without one.
	return &Server{web: web, legal: legal, configDir: configDir, version: version, epoch: newToken(),
		csrf: newToken()}
}

// SetInstanceToken tells the server which probe token identifies it. Called by main
// after the rendezvous record is published and before the browser opens.
func (s *Server) SetInstanceToken(tok string) { s.instanceToken.Store(&tok) }

// loadSecret reads one of the two atomically-held secrets; never set is "".
func loadSecret(p *atomic.Pointer[string]) string {
	if v := p.Load(); v != nil {
		return *v
	}
	return ""
}

// isPrimary reports whether this process published the instance record — the one signal that
// it owns `~/nib/ceremonies/` (P08.S03). One door for the two readers that act on it.
func (s *Server) isPrimary() bool { return loadSecret(&s.instanceToken) != "" }

// Handler builds the HTTP routes. Status and key enrollment/migration answer before the
// vault is unlocked, so the UI can run its first-run wizard — they still need the session
// (ADR-054); every document and vault route is gated behind an unlocked vault as well. API
// patterns take precedence over the static files.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Reachable before the vault is unlocked — not public: each passes `requireSession` (ADR-054).
	// requirePublicLoopback on a GET, which every other route reserves for writes — and
	// deliberately, because this GET IS a write: handleStatus calls ensureUnlocked, which
	// can run vault.AutoSetup and create a vault. The method-based guard let any web page
	// the user had open trigger first-run vault creation with a plain cross-site request.
	mux.HandleFunc("GET /api/status", requirePublicLoopback(s.requireSession(s.handleStatus)))
	mux.HandleFunc("GET /api/instance", s.handleInstance)
	// How a page gets its credentials (ADR-053/054): a launch key from the URL fragment Nib opened it
	// at, traded once for the token; a holder mints another key. **Every route below this line except
	// `/api/instance` and `/api/handoff`, which carry their own secrets, passes `requireSession`** —
	// the wizard, status, the window stream and quit included, since the page holds the token before
	// it calls anything, locked or not (ADR-054). `TestEveryRouteIsBehindTheSessionOrNamed` holds it.
	mux.HandleFunc("POST /api/launch", requirePublicLoopback(s.handleLaunchTrade))
	mux.HandleFunc("POST /api/launch/key", s.requireSession(s.handleLaunchKey))
	// A window declares itself and holds the stream for as long as it exists; the count is
	// what P01.S04 will read to decide the process is done. Behind the session only, not
	// requireUnlocked (D3): a window on the unlock screen is a real window.
	mux.HandleFunc("GET /api/window", requirePublicLoopback(s.requireSession(s.handleWindow)))
	mux.HandleFunc("POST /api/handoff", requirePublicLoopback(s.handleHandoff))
	mux.HandleFunc("POST /api/quit", s.requireSession(s.handleQuit))
	// Behind the loopback door although it writes nothing here (/pending 499): it ACTS — an outbound
	// request to GitHub on every hit — so any page in the user's browser could make Nib phone out with
	// an <img src>. The UI's own fetch is same-origin and passes; the version pill is unaffected.
	mux.HandleFunc("GET /api/update/check", requirePublicLoopback(s.requireSession(s.handleUpdateCheck)))
	mux.HandleFunc("POST /api/ssh/enroll", s.requireSession(s.handleEnroll))
	mux.HandleFunc("POST /api/ssh/migrate", s.requireSession(s.handleMigrate))
	mux.HandleFunc("POST /api/ssh/unlock", s.requireSession(s.handleUnlock))
	mux.HandleFunc("POST /api/ssh/repoint", s.requireSession(s.handleRepoint))
	mux.HandleFunc("POST /api/ssh/pqkey", s.requireSession(s.handlePQKey))

	// Protected — require the vault unlocked (+ CSRF on writes).
	//
	// **The download is HERE and the check is above, and the split is the point (ADR-039).**
	// `/api/update/check` answers with the vault locked because it only queries out; these two
	// write bytes into the user's filesystem and cancel a transfer, which is the act
	// `POST /api/write` performs and takes the same guard. (When this was written the check's
	// `requirePublicLoopback` was its only guard, and inheriting it would have left a disk-writing
	// route with no token; since ADR-054 every route here needs the token, and what
	// `requireUnlocked` adds is the open vault.)
	mux.HandleFunc("POST /api/update/download", s.requireUnlocked(s.handleUpdateDownload))
	mux.HandleFunc("POST /api/update/download/cancel", s.requireUnlocked(s.handleUpdateDownloadCancel))
	mux.HandleFunc("POST /api/update/reveal", s.requireUnlocked(s.handleUpdateReveal))
	mux.HandleFunc("GET /api/vault/export", s.requireUnlocked(s.handleVaultExport))
	mux.HandleFunc("POST /api/vault/import", s.requireUnlocked(s.handleVaultImport))
	mux.HandleFunc("GET /api/lan/heard", s.requireUnlocked(s.handleLANHeard))
	// The in-product form of `nib discover` (/pending 23). `requireUnlocked` like its
	// neighbour: it announces on the link, which is an action, not a read.
	// And behind the loopback door for that reason (/pending 499): requireUnlocked checks origin on
	// non-GET methods only, so an announcement was one cross-site <img src> away.
	mux.HandleFunc("GET /api/lan/test", requirePublicLoopback(s.requireUnlocked(s.handleNetworkTest)))
	mux.HandleFunc("GET /api/ssh/keys", s.requireUnlocked(s.handleKeysList))
	mux.HandleFunc("POST /api/ssh/keys", s.requireUnlocked(s.handleKeysAdd))
	mux.HandleFunc("POST /api/ssh/keys/remove", s.requireUnlocked(s.handleKeysRemove))
	mux.HandleFunc("GET /api/peers", s.requireUnlocked(s.handlePeersList))
	mux.HandleFunc("POST /api/peers/pin", s.requireUnlocked(s.handlePeersPin))
	mux.HandleFunc("POST /api/peers/remove", s.requireUnlocked(s.handlePeersRemove))
	mux.HandleFunc("POST /api/cosign/quote", s.requireUnlocked(s.handleCosignQuote))
	mux.HandleFunc("POST /api/cosign/sign", s.requireUnlocked(s.handleCosignSign))
	mux.HandleFunc("POST /api/ceremony/convene", s.requireUnlocked(s.handleCeremonyConvene))
	mux.HandleFunc("POST /api/ceremony/invites", s.requireUnlocked(s.handleCeremonyInvites))
	// **The one ceremony route that is NOT behind the vault (P06.S01, D29, C12).**
	//
	// The plan has owed this since 2026-08-18 — *"the ceremonies listing moves off
	// `requireUnlocked` and locked becomes a fifth degradation class, because the vault lock
	// protects nothing there: the mirror is unsealed by D29's own design"* — and six of P06's exit
	// criteria are about a panel that renders while locked. Nothing in the listing needs a vault:
	// `ListStored` and `ReadStored` read `record.json` and nothing else, and the only vault use in
	// the handler is the close-out sweep, which returns on a nil one.
	//
	// **`requirePublicLoopback` as well as the session, and it was put here for a live defect.**
	// When the route moved, `requireUnlocked` skipped BOTH the CSRF check and the origin check for
	// GET, so any cross-site page could reach this route — it could not read the response, but the
	// request executed, and since P08.S06 that request runs a close-out sweep: a GET with a
	// state-changing side effect, reachable cross-origin. Since ADR-054 `requireSession` asks every
	// method for the token, so that request is refused there; `requireSession` still origin-checks
	// writes only, and `requirePublicLoopback` stays as the origin check on this GET. (The patches
	// under test/redproofs anchor on the three lines below, so they are kept as written.) It
	// refuses `Sec-Fetch-Site: cross-site` outright. So this route ends up BETTER guarded after the
	// move than it was before it, which is the opposite of how "taking a route off the auth gate"
	// reads.
	mux.HandleFunc("GET /api/ceremonies", requirePublicLoopback(s.requireSession(s.handleCeremonies)))
	// Whose turn is it, for ONE ceremony (P06.S03). Same footing as the listing above and for the
	// same reasons: nothing here needs the vault, and `requirePublicLoopback` supplies the origin
	// check `requireUnlocked` does not apply to GET. It is a pure read and must stay one.
	mux.HandleFunc("GET /api/ceremony/next", requirePublicLoopback(s.requireSession(s.handleCeremonyNext)))
	mux.HandleFunc("POST /api/ceremony/accept", s.requireUnlocked(s.handleCeremonyAccept))
	mux.HandleFunc("POST /api/ceremony/leave", s.requireUnlocked(s.handleCeremonyLeave))
	mux.HandleFunc("POST /api/ceremony/name", s.requireUnlocked(s.handleCeremonyName))
	mux.HandleFunc("GET /api/ceremony/draft", s.requireUnlocked(s.handleCeremonyDraft))
	mux.HandleFunc("POST /api/ceremony/draft", s.requireUnlocked(s.handleCeremonyDraft))
	// **The convener's own door onto a hop (P01.S02b, `/pending 436`).** Both are
	// `requireUnlocked`: the POST signs and dials, and the GET answers whose turn it is from a
	// document only an unlocked vault can resolve. See `ceremonyhop.go` for why there are two.
	mux.HandleFunc("GET /api/ceremony/hop", s.requireUnlocked(s.handleCeremonyHopQuote))
	mux.HandleFunc("POST /api/ceremony/hop", s.requireUnlocked(s.handleCeremonyHop))
	// **The convener's own turn (`/pending 869`, ADR-133).** A hop with the dial taken out: it signs
	// the pinned document where the roster says the next signer is this machine. Its block is
	// quoted by the GET above. See `ceremonysignturn.go`.
	mux.HandleFunc("POST /api/ceremony/sign-turn", s.requireUnlocked(s.handleCeremonySignTurn))
	// **The convener's stop (P01.S02c, `/pending 428`, D12).** It mints a signed end state and runs
	// the delivery round inline, so a stop cannot leave the ceremony looking live on every other
	// machine while the convener believes it is over.
	mux.HandleFunc("POST /api/ceremony/stop", s.requireUnlocked(s.handleCeremonyStop))
	mux.HandleFunc("POST /api/ceremonies/ended/remove", requirePublicLoopback(s.requireSession(s.handleEndedRemove)))
	mux.HandleFunc("POST /api/ceremony/deliver", s.requireUnlocked(s.handleCeremonyDeliver))
	// The round's in-flight leg, polled while one runs (/pending 370). A GET and read-only, but
	// `requireUnlocked` like its round: it names which party this machine is reaching.
	mux.HandleFunc("GET /api/ceremony/delivery", s.requireUnlocked(s.handleCeremonyDeliveryProgress))
	mux.HandleFunc("GET /api/attestations", s.requireUnlocked(s.handleAttestations))
	mux.HandleFunc("POST /api/session/arm", s.requireUnlocked(s.handleSessionArm))
	mux.HandleFunc("POST /api/session/disarm", s.requireUnlocked(s.handleSessionDisarm))
	mux.HandleFunc("GET /api/session/status", s.requireUnlocked(s.handleSessionStatus))
	mux.HandleFunc("GET /api/session/pending-pdf", s.requireUnlocked(s.handleSessionPendingPDF))
	mux.HandleFunc("POST /api/session/verify", s.requireUnlocked(s.handleSessionVerify))
	mux.HandleFunc("POST /api/session/respond", s.requireUnlocked(s.handleSessionRespond))
	mux.HandleFunc("POST /api/session/quote", s.requireUnlocked(s.handleSessionQuote))
	mux.HandleFunc("POST /api/session/initiate", s.requireUnlocked(s.handleSessionInitiate))
	mux.HandleFunc("POST /api/session/send", s.requireUnlocked(s.handleSessionSend))
	mux.HandleFunc("POST /api/open", s.requireUnlocked(s.handleOpen))
	mux.HandleFunc("POST /api/open-url", s.requireUnlocked(s.handleOpenURL))
	mux.HandleFunc("GET /api/recent", s.requireUnlocked(s.handleRecent))
	mux.HandleFunc("GET /api/lastopen", s.requireUnlocked(s.handleLastOpen))
	mux.HandleFunc("POST /api/upload", s.requireUnlocked(s.handleUpload))
	mux.HandleFunc("POST /api/combine", s.requireUnlocked(s.handleCombine))
	mux.HandleFunc("GET /api/pdf", s.requireUnlocked(s.handlePDF))
	// The version a signer signed, recovered from the document's own bytes (PLAN-returned-document P02.S03).
	mux.HandleFunc("GET /api/document/revision", s.requireUnlocked(s.handleDocumentRevision))
	// The open document as Markdown, HTML or text, read through the one document model (PLAN-import-export P02.S04, ADR-193).
	mux.HandleFunc("POST /api/export/document", s.requireUnlocked(s.handleExportDocument))
	// One page of the open document as an SVG file, drawn by poppler's pdftocairo (PLAN-import-export P05.S01b, ADR-205).
	mux.HandleFunc("POST /api/export/svg", s.requireUnlocked(s.handleExportSVG))
	// This machine's stored copy of the ceremony the document belongs to — the dispute surface's second link (P03.S03).
	mux.HandleFunc("GET /api/document/ceremony-copy", s.requireUnlocked(s.handleDocumentCeremonyCopy))
	// A copy kept when you signed (P04.S02, ADR-073): the open document's, the list, and the one route that removes one.
	mux.HandleFunc("GET /api/document/kept-copy", s.requireUnlocked(s.handleDocumentKeptCopy))
	mux.HandleFunc("GET /api/kept", s.requireUnlocked(s.handleKeptList))
	mux.HandleFunc("POST /api/kept/remove", s.requireUnlocked(s.handleKeptRemove))
	mux.HandleFunc("GET /api/doc", s.requireUnlocked(s.handleDoc))
	mux.HandleFunc("GET /api/stamps", s.requireUnlocked(s.handleStamps))
	mux.HandleFunc("GET /api/docs", s.requireUnlocked(s.handleDocs))
	mux.HandleFunc("POST /api/close", s.requireUnlocked(s.handleClose))
	mux.HandleFunc("POST /api/close-view", s.requireUnlocked(s.handleCloseView))
	mux.HandleFunc("POST /api/save", s.requireUnlocked(s.handleSave))
	mux.HandleFunc("POST /api/reload", s.requireUnlocked(s.handleReload))
	mux.HandleFunc("GET /api/listdir", s.requireUnlocked(s.handleListDir))
	mux.HandleFunc("GET /api/foldersearch", s.requireUnlocked(s.handleFolderSearch))
	mux.HandleFunc("GET /api/assistant/models", s.requireUnlocked(s.handleAssistantModels))
	mux.HandleFunc("POST /api/assistant/ask", s.requireUnlocked(s.handleAssistantAsk))
	mux.HandleFunc("POST /api/write", s.requireUnlocked(s.handleWriteFile))
	mux.HandleFunc("GET /api/scanner/devices", s.requireUnlocked(s.handleScannerDevices))
	mux.HandleFunc("POST /api/scanner/scan", s.requireUnlocked(s.handleScannerScan))
	mux.HandleFunc("POST /api/bake", s.requireUnlocked(s.handleBake))
	mux.HandleFunc("POST /api/flags", s.requireUnlocked(s.handleFlags))
	mux.HandleFunc("POST /api/form/author", s.requireUnlocked(s.handleFormAuthor))
	mux.HandleFunc("POST /api/form/fill-csv", s.requireUnlocked(s.handleFormFillCSV))
	mux.HandleFunc("POST /api/form/fill-xfdf", s.requireUnlocked(s.handleFormFillXFDF))

	// Page operations.
	mux.HandleFunc("POST /api/pages", s.requireUnlocked(s.handlePages))
	mux.HandleFunc("POST /api/redact", s.requireUnlocked(s.handleRedact))
	mux.HandleFunc("POST /api/ocr", s.requireUnlocked(s.handleOCR))
	mux.HandleFunc("GET /api/outline", s.requireUnlocked(s.handleOutlineGet))
	mux.HandleFunc("GET /api/outline/propose", s.requireUnlocked(s.handleOutlinePropose))
	mux.HandleFunc("POST /api/outline", s.requireUnlocked(s.handleOutlineSet))

	// Undo / redo of document-state operations.
	mux.HandleFunc("POST /api/undo", s.requireUnlocked(s.handleUndo))
	mux.HandleFunc("POST /api/redo", s.requireUnlocked(s.handleRedo))

	// Hidden-content scan and sanitize.
	mux.HandleFunc("GET /api/scan", s.requireUnlocked(s.handleScan))
	mux.HandleFunc("GET /api/inspect", s.requireUnlocked(s.handleInspect))
	mux.HandleFunc("GET /api/uacheck", s.requireUnlocked(s.handleUACheck))
	// The autotagger: propose (read-only) and commit a reviewed structure (PLAN-accessibility.md P08.S06b).
	mux.HandleFunc("GET /api/tags/propose", s.requireUnlocked(s.handleTagsPropose))
	mux.HandleFunc("POST /api/tags/commit", s.requireUnlocked(s.handleTagsCommit))
	mux.HandleFunc("POST /api/tags/edit", s.requireUnlocked(s.handleTagsEdit))
	mux.HandleFunc("POST /api/tags/remove", s.requireUnlocked(s.handleTagsRemove))
	mux.HandleFunc("GET /api/tags/tree", s.requireUnlocked(s.handleTagsTree))
	mux.HandleFunc("GET /api/tags/untagged", s.requireUnlocked(s.handleTagsUntagged))
	// The pictures a page draws (P01.S04, the window's Edit Objects reads it) and removing one (P01.S02), ADR-219.
	mux.HandleFunc("GET /api/page/objects", s.requireUnlocked(s.handlePageObjects))
	mux.HandleFunc("POST /api/page/objects", s.requireUnlocked(s.handlePageObjectsEdit))
	mux.HandleFunc("POST /api/page/objects/replace", s.requireUnlocked(s.handlePageObjectsReplace))
	mux.HandleFunc("POST /api/sanitize", s.requireUnlocked(s.handleSanitize))
	mux.HandleFunc("GET /api/paragraphs", s.requireUnlocked(s.handleParagraphs))
	mux.HandleFunc("GET /api/pagemap", s.requireUnlocked(s.handlePageMap))
	mux.HandleFunc("GET /api/ocr/pages", s.requireUnlocked(s.handleOCRPages))
	mux.HandleFunc("POST /api/reflow", s.requireUnlocked(s.handleReflow))
	mux.HandleFunc("POST /api/encrypt", s.requireUnlocked(s.handleEncrypt))
	mux.HandleFunc("POST /api/decrypt", s.requireUnlocked(s.handleDecrypt))
	mux.HandleFunc("GET /api/attachments", s.requireUnlocked(s.handleAttachmentsList))
	mux.HandleFunc("POST /api/attachments/add", s.requireUnlocked(s.handleAttachmentAdd))
	mux.HandleFunc("POST /api/attachments/extract", s.requireUnlocked(s.handleAttachmentExtract))

	// Finalize / export / autofill.
	mux.HandleFunc("POST /api/finalize", s.requireUnlocked(s.handleFinalize))
	mux.HandleFunc("POST /api/timestamp", s.requireUnlocked(s.handleTimestamp))
	mux.HandleFunc("POST /api/timestamp/verify", s.requireUnlocked(s.handleTimestampVerify))
	// Loopback door (/pending 499): `identity()` MINTS and stores a signing identity on first use, so
	// this GET writes the vault — and requireUnlocked checks origin on non-GET methods only.
	mux.HandleFunc("GET /api/identity", requirePublicLoopback(s.requireUnlocked(s.handleIdentity)))
	mux.HandleFunc("GET /api/identity/external", s.requireUnlocked(s.handleExternalSignerGet))
	mux.HandleFunc("POST /api/identity/external", s.requireUnlocked(s.handleExternalSignerImport))
	mux.HandleFunc("POST /api/identity/external/remove", s.requireUnlocked(s.handleExternalSignerRemove))
	mux.HandleFunc("POST /api/assemble", s.requireUnlocked(s.handleAssemble))
	mux.HandleFunc("POST /api/optimize", s.requireUnlocked(s.handleOptimize))
	mux.HandleFunc("POST /api/shrink-pictures", s.requireUnlocked(s.handleShrinkPictures))
	mux.HandleFunc("POST /api/pdfa", s.requireUnlocked(s.handlePDFA))
	mux.HandleFunc("POST /api/table", s.requireUnlocked(s.handleTableExport))
	mux.HandleFunc("POST /api/extract", s.requireUnlocked(s.handleExtract))
	mux.HandleFunc("POST /api/extract-images", s.requireUnlocked(s.handleExtractImages))
	mux.HandleFunc("POST /api/split-bookmarks", s.requireUnlocked(s.handleSplitBookmarks))
	mux.HandleFunc("POST /api/split-pages", s.requireUnlocked(s.handleSplitPages))
	mux.HandleFunc("GET /api/form-data", s.requireUnlocked(s.handleFormData))
	mux.HandleFunc("GET /api/profile", s.requireUnlocked(s.handleProfileGet))
	mux.HandleFunc("POST /api/profile", s.requireUnlocked(s.handleProfileSet))
	mux.HandleFunc("POST /api/settings", s.requireUnlocked(s.handleSettings))

	// Image library.
	mux.HandleFunc("GET /api/images", s.requireUnlocked(s.handleImagesList))
	mux.HandleFunc("POST /api/images", s.requireUnlocked(s.handleImageAdd))
	mux.HandleFunc("GET /api/images/{id}", s.requireUnlocked(s.handleImageGet))
	mux.HandleFunc("DELETE /api/images/{id}", s.requireUnlocked(s.handleImageDelete))

	// Licence texts (public, read-only) — the About dialog fetches these.
	mux.Handle("GET /legal/", http.StripPrefix("/legal/", http.FileServerFS(s.legal)))

	// Static UI (public — it renders the first-run wizard).
	mux.Handle("/", http.FileServerFS(s.web))
	return loopbackOnly(securityHeaders(mux))
}

// securityHeaders sets the three response headers a document-handling app that renders
// untrusted files should never have been without.
//
// **The CSP is strict because the app was already built for one**, which is what makes
// this a header rather than a refactor: no inline event handlers, no eval, no
// new Function, no insertAdjacentHTML, and every innerHTML assignment either a static
// literal or a template interpolating only numbers (one site, app.js's "Aligning pages…
// N/M"). The claim was "a static literal" full stop, which was already false when written —
// harmlessly, since the values are integers, but it is what the next person adding one will
// rely on. Guarded by test/jsdom/escape.test.mjs's "no innerHTML assignment takes anything
// but a literal or a number" — a TIER-2 check, and this comment named it as a Go test
// (`TestNoInnerHTMLTakesUserData`) that has never existed in this tree. A citation to a
// guard nobody can find reads as coverage and is the absence of it.
// The only obstacle was two inline `style=` attributes in index.html, now classes.
//
// The permissive-looking entries are each load-bearing, and removing one breaks a
// feature rather than tightening anything:
//   - 'wasm-unsafe-eval' — tesseract.js is a WASM build, and OCR is a shipped feature.
//   - worker-src blob:   — pdf.js and tesseract.js both start workers from blob URLs.
//   - img/media blob: and data: — every rendered page, thumbnail, compare map and
//     placed stamp is a canvas blob or a data URL.
//
// object-src 'none' and frame-ancestors 'none' are the ones that matter for a viewer:
// no plugin content, and no other page may frame this one.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self' 'wasm-unsafe-eval'; " +
		"style-src 'self'; " +
		"img-src 'self' data: blob:; " +
		"media-src 'self' blob:; " +
		"font-src 'self'; " +
		"connect-src 'self' blob:; " +
		"worker-src 'self' blob:; " +
		// **Print feeds a hidden iframe a blob: URL, and without this it is blocked.**
		//
		// `frame-src` falls back to `child-src` and then to `default-src`, which is `'self'` and does
		// not admit `blob:` — so every other blob consumer here was allowed explicitly and frames
		// were not. Print landed 2026-06-19 (v1.19.0) and this policy 2026-08-17 (v1.108.11), so it
		// worked for two months and then stopped.
		//
		// **It failed SILENTLY, which is why it took a month to be reported.** Chrome fires `onload`
		// on the blocked replacement frame, so `els.printBtn.onclick` went on to call `print()` on an
		// empty frame and surfaced nothing; the handler's only failure path is the bake, which
		// succeeds. Measured in Chromium against the real binary: *"Framing 'blob:…' violates the
		// following Content Security Policy directive: \"default-src 'self'\". The request has been
		// blocked. Note that 'frame-src' was not explicitly set, so 'default-src' is used as a
		// fallback."*
		//
		// `'self' blob:` and nothing wider: the frame is one this app just created from its own
		// bytes, and `frame-ancestors 'none'` still forbids anyone framing nib.
		"frame-src 'self' blob:; " +
		"object-src 'none'; " +
		"base-uri 'none'; " +
		"form-action 'self'; " +
		"frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		// The asset handler serves from an embedded FS and Go sniffs a content type from
		// the extension; nosniff stops a browser second-guessing that for a file whose
		// bytes look like something else.
		h.Set("X-Content-Type-Options", "nosniff")
		// A loopback URL in a Referer header is not a secret, but there is no reason for
		// it to travel — the download prompt navigates to github.com.
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// --- API: open / upload -------------------------------------------------------

type openRequest struct {
	Path string `json:"path"`
	// Lang and LangChosen are the Open dialog's Document language field (ADR-215, through withLanguage). They change
	// only a document Nib converts; a PDF opens as it is.
	Lang       string `json:"lang,omitempty"`
	LangChosen bool   `json:"langChosen,omitempty"`
}

// docResponse is the metadata returned after a document is opened or saved.
// The PDF bytes themselves are fetched separately from /api/pdf.
type docResponse struct {
	// ID names this document on the wire — the client echoes it back on every
	// document-touching request. Without it the client has nothing to send and
	// every request silently takes docFor's compatibility default, which is the
	// unpinned path D7 exists to prevent. Omitted when nothing is open, so the
	// empty docResponse stays byte-identical to what it was before.
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Path    string `json:"path"`    // empty => upload origin, no in-place save
	CanSave bool   `json:"canSave"` // true when a save would overwrite Path
	// Dir is the folder the document came from, for the save dialogs to start in (ADR-214): the folder of
	// Path, or of the file a converted document was made from. Empty when there is none (an upload, a URL,
	// a combine, an arrival) or when the path is not absolute. A SUGGESTION: /api/listdir vets it.
	Dir       string      `json:"dir,omitempty"`
	Signature sign.Status `json:"signature"` // untampered / modified / unsigned
	// UnverifiedSigners is how many of this document's signatures are by an identity this
	// machine cannot vouch for — neither its own nor a peer the user has pinned (/pending 390).
	//
	// **Three states, and the null is the load-bearing one.** Absent means "not asked": there are
	// no signers, or the vault is locked so the pinned set cannot be read. Zero means every
	// signature is by a known identity. The badge may only say *Untampered* on zero, and must not
	// say it on absent — a locked vault has not verified anything.
	UnverifiedSigners *int `json:"unverifiedSigners,omitempty"`
	// SignerWhose says, for each of `Signature.Signers` in the same order, whose signature it is to this machine:
	// "you" (this machine's identity, or the imported external signer's certificate), "known" (a peer the user has
	// pinned), or "" (neither). It is present exactly when UnverifiedSigners is — the same door decides both
	// (`signerKin`) — and it is what the returned-document sheet asks the signed version for (PLAN-returned-document
	// P03.S02): "you" is the server's to say, because the client's own fingerprint is loaded only by a route that
	// CREATES an identity.
	SignerWhose []string `json:"signerWhose,omitempty"`
	// SignerNamed is, for each of `Signature.Signers` in the same order, what THIS MACHINE can call that signer
	// (ADR-147, `/pending 831`) — see signerNamed. Present whenever there are signers.
	SignerNamed []signerNamed   `json:"signerNamed,omitempty"`
	Flags       json.RawMessage `json:"flags,omitempty"` // embedded sign/date/initial placeholders, if any
	CanUndo     bool            `json:"canUndo"`         // an undoable operation is on the stack
	CanRedo     bool            `json:"canRedo"`         // an undone operation can be re-applied
	// Rev is how many times this document's bytes have been replaced since it was opened (ADR-146).
	// The window keeps the value that came with the bytes it loaded and sends it back as `baseRev` on
	// the routes that post a PDF of its own, so a commit built on bytes the document no longer holds
	// is refused. Omitted at 0, which is what an absent field reads as.
	Rev uint64 `json:"rev,omitempty"`
	// ImportedFrom is the source file's name when THIS answer is the one that imported it (open, upload, URL,
	// hand-off). Set by those routes after docResponse, so `/api/docs`, a reload and every later answer omit it.
	ImportedFrom string `json:"importedFrom,omitempty"`
	// ImportedLost is what that conversion left out (/pending 956), only beside ImportedFrom.
	ImportedLost *importLoss `json:"importedLost,omitempty"`
	// LabelNote is why a Markdown conversion with a language the person chose did not earn the PDF/UA label
	// (`pdfops.LabelNote`, the CLI's sentence); only /api/open and /api/open-url set it, on their own answer (ADR-215). A note, not a
	// failure: the document opened.
	LabelNote string `json:"labelNote,omitempty"`

	// HistoryEvicted distinguishes "your edit history was dropped to free memory"
	// from "you have not edited this document" — states that canUndo:false reports
	// identically. The plan-review pin requires eviction to be OBSERVABLE, and the
	// effect alone is not an observation: a user switching back to a document would
	// find an empty undo stack and no account of where it went. Omitted while false,
	// so a document that has never been evicted serializes exactly as before.
	HistoryEvicted bool `json:"historyEvicted,omitempty"`

	// TaggingDropped says an operation on this document removed the accessibility structure it
	// arrived with — law 2's `dropped-with-notice` (ADR-031).
	//
	// **The notice is the point, and the reason it is a persistent field rather than a one-off
	// event.** A user who brought in a tagged document from LibreOffice or Word and ran `rotate`
	// has lost its accessibility metadata; the file is honest about it (it no longer claims to be
	// tagged) and the PERSON is told nothing. Sticky for the document's life, like HistoryEvicted
	// above and for the same reason: it describes something that happened to the document, not
	// something that happened in the last request, and it must still be on screen at the moment
	// they save.
	//
	// Omitted while false, so a document that never carried tagging — which is nearly all of them —
	// serializes exactly as it did before.
	TaggingDropped bool `json:"taggingDropped,omitempty"`
	// XFA says this document carries an XFA form, which Nib does not show or fill (ADR-145): "static" (a packet
	// beside pages that are the document — any change removes it), "dynamic" (`/NeedsRendering true`: the pages
	// are a placeholder, and Nib refuses to change the document), or "removed" (it arrived with one and a change
	// took it out). Sticky for the reason TaggingDropped is; omitted for a document that never had one.
	XFA string `json:"xfa,omitempty"`
	// UnreadLists names the lists this document holds that Nib could not read whole — catalog name trees, by
	// their PDF names (`pdfops.AnswerFacts.UnreadLists`, ADR-164). Every change is refused while one is there; the
	// window says so at the open and offers to remove a Web Capture record (/pending 889 part 2).
	UnreadLists []string `json:"unreadLists,omitempty"`
	// UnreadWhat says what those lists hold, in the refusal's own words (`pdfread.NameTreeWords`).
	UnreadWhat string `json:"unreadWhat,omitempty"`
	// ConformanceLabel says what SIGNING this document does to a PDF/UA or PDF/A label it carries (ADR-147,
	// `/pending 520`): "removed" — it is unsigned, and every signing path drops the label before the signature
	// (ADR-032); "kept" — it is already signed, so the label stays under the next signature, and Nib has not
	// checked it. Omitted for a document with no label. It is a fact about the bytes the document holds, read
	// by the parse `Flags` comes from, and every signing surface in the window words it from this one field.
	ConformanceLabel string `json:"conformanceLabel,omitempty"`
	// Tagged says the document claims tagging (`/MarkInfo /Marked true`, or a structure tree) — what the
	// window needs to say, after a crop, that the hidden part is still read aloud (`/pending 577`).
	Tagged bool `json:"tagged,omitempty"`
	// Unoptimized says Nib does not compact this document when it changes it: pdfcpu's optimize pass, which
	// merges a document's duplicate fonts and images, would not finish over it in reasonable time, so every
	// write-path read skips it (`pdfread.Unaffordable`) and a changed copy is larger than it needs to be.
	// Nothing is lost. A fact about the BYTES, read by the parse the flags already use and cached by the same
	// rule (ADR-147's channel) — true for as long as the document has this shape, never a record of one write.
	Unoptimized bool `json:"unoptimized,omitempty"`
	// LostAnnots and LostFields are what operations on this document have destroyed and could not
	// carry — comments, links and form fields (/pending 574). `omitempty`, so the overwhelmingly
	// common case of a document that lost nothing puts nothing on the wire.
	LostAnnots int `json:"lostAnnots,omitempty"`
	LostFields int `json:"lostFields,omitempty"`

	// DiskChanged says the file this document was opened from now holds something else,
	// so what the user is looking at is no longer what is on disk (/pending 333).
	//
	// It has to be a FIELD rather than a refusal, and that is forced rather than chosen.
	// The resolution doors could refuse — but their error is already spoken for: a 409
	// means "the server no longer holds this document" and the client answers it by
	// dropping the tab. Staleness travelling that way would close the user's document
	// instead of warning them about it, which is the exact opposite of the feature.
	//
	// Omitted while false, so a document whose file has not moved serializes exactly as
	// it did before — the same argument HistoryEvicted makes above.
	DiskChanged bool `json:"diskChanged,omitempty"`

	// SameFileOpen says this open landed on a path ANOTHER view already holds, so the
	// user now has two independent working copies of one file (/pending 339).
	//
	// Reported rather than refused: handleOpen's exemption from D16 is deliberate and
	// argued at that door. What was missing is that the user was given two identically
	// named tabs with nothing to distinguish them and no account of why — and the two
	// copies then disagree the moment either is saved, which they meet as a refusal they
	// have no way to connect to the second tab they opened a minute earlier.
	//
	// Omitted while false, so an ordinary open serializes exactly as before.
	SameFileOpen bool `json:"sameFileOpen,omitempty"`

	// InCeremony says this document belongs to a signing ceremony this process is part of,
	// so the client can offer the signature-details surface on a document with NO signatures.
	//
	// **It exists because C18's own extreme case was unreachable (P07.S05a).** The details
	// button is gated on `signers.length`, which is the right gate for a modal that lists
	// signatures — and a **convened but unsigned** document has none, while being exactly the
	// document whose "0 of 2 obliged signers have signed" the user needs to read. The route
	// published the counts and nothing could open them.
	//
	// **Its limit, declared rather than discovered:** it is `doc.ceremony != ""`, whose writers
	// are `installCeremonyResult` — a hop's result arriving — and the convene route, on the
	// document it convened (/pending 813). A ceremony document OPENED COLD from disk sets
	// neither, so the button stays hidden there. Making it exact
	// costs a pdfcpu parse at every door that installs a document, and those doors are fourteen
	// — ADR-009's one door would have to be built first. The narrow version is honest about
	// which documents it covers; a parse per install would be a much larger change than the
	// clause that needs it.
	InCeremony bool `json:"inCeremony,omitempty"`
}

// refusalKind names WHICH install check refused a path. Doors keep their own wording and
// share the checks — ADR-009's rule is that a rule holding at more than one call site is
// written once, and its guard asserts routing through the door rather than comparing the
// sentences each site prints.
type refusalKind int

const (
	refuseUnopenable refusalKind = iota // missing, or a directory
	refuseTooLarge
	refuseUnreadable
	// refuseImport is `pdfops.Import` refusing the file: not a document, a name that contradicts the
	// bytes, a cap, a missing tool, the queue. ONE kind for all of them — the cause and its sentence are
	// the function's (D8), so no door keeps a refusal of its own.
	refuseImport
)

// pathRefusal is readInstallablePDF's typed refusal. `status` and `msg` are the HTTP
// door's, because that is the caller that answers HTTP directly; openHandedOff switches
// on `kind` and says it in its own voice.
type pathRefusal struct {
	kind   refusalKind
	status int
	msg    string
	err    error // the import error behind refuseImport, for errors.Is
}

// readInstallablePDF is THE door onto "this file may become a document" (ADR-009).
//
// Three sites need this sequence — handleOpen, openHandedOff and handleReload — and it
// was written twice before the third arrived, which is exactly the shape ADR-009 was
// adopted for: copies drift silently, because each one passes its own tests.
// openHandedOff's own comment already names what a self-contained version produces —
// "no LooksLikePDF (so any readable file becomes the open document with canSave true,
// and Save clobbers it), no size cap".
//
// **The file is opened FIRST and everything is asked of the descriptor** (/pending 940): a path stat-ed and then
// opened can be swapped for a FIFO in between, and the check would have judged another file than the one read.
// `openRegular` is the one place that is done.
//
// **The size check reads the STAT, never the bytes.** A 4 GiB file must be refused
// without being read into memory first, so the order here is load-bearing rather than
// stylistic — reversing it turns the cap from a guard into an OOM.
func readInstallablePDF(ctx context.Context, path string, o pdfops.ImportOptions) (res *pdfops.ImportResult, ref *pathRefusal) {
	f, info, ref := openRegular(path)
	if ref != nil {
		return nil, ref
	}
	defer f.Close()
	// A path-opened document reports canSave, so a non-PDF installed with its path would be
	// overwritten with PDF bytes by the next Save — the one open surface where getting this wrong
	// destroys the file. **Everything that is not a PDF is converted by `pdfops.Import` and comes back
	// `Converted`, and the caller drops the path**: the bytes on disk are a PNG or a .docx and the
	// document in memory is a PDF, so a Save that wrote back would destroy the original (L1).
	res, err := importOpened(ctx, f, info, filepath.Base(path), o)
	if err != nil {
		status, msg := importRefusal(err)
		switch {
		case errors.Is(err, pdfops.ErrImportTooLarge):
			return nil, &pathRefusal{kind: refuseTooLarge, status: status, msg: msg, err: err}
		case isImportRefusal(err):
			return nil, &pathRefusal{kind: refuseImport, status: status, msg: msg, err: err}
		}
		return nil, &pathRefusal{kind: refuseUnreadable, status: http.StatusInternalServerError, msg: "could not read file", err: err}
	}
	return res, nil
}

// handleOpen loads a PDF from a server-side path. Opening by path is what makes
// in-place Save possible (the browser file-picker can't reveal a real path).
func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var req openRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	path := filepath.Clean(req.Path)
	res, ref := readInstallablePDF(r.Context(), path, withLanguage(s.importOptions("path"), req.Lang, req.LangChosen))
	if ref != nil {
		httpError(w, ref.status, ref.msg)
		return
	}
	data := res.PDF
	// Adds rather than replaces (P06.S01): opening a second file leaves the first
	// open and reachable through the tab strip. Before this, setDoc emptied the whole
	// registry while the client re-pointed only the ACTIVE view — so with an arrival
	// open, an Open left the second view rendering a document the server no longer
	// held, every pinned request against it a 409 with the pages still on screen.
	//
	// **And it adds even when the path is ALREADY OPEN — a deliberate exemption from D16,
	// named here because it was not** (/pending 339, ADR-009). `handoff.go` states the
	// rule this door departs from: "a path already open is activated, not opened twice.
	// Two tabs on one path are two independent working copies of the same file, and
	// whichever saves last silently discards the other's work." That is right for a
	// hand-off, which is the OS telling Nib about a file, and wrong here, where an
	// explicit Open is the user asking for a second copy — `web/app.js` says the same in
	// openOrActivate, which de-duplicates only the `?open=` restore.
	//
	// It is also load-bearing for ADR-005: the count cap is driven by opening one fixture
	// path eight times, so de-duplicating here would make that criterion untestable.
	//
	// What was missing was not the check but the SIGNAL — the user got two identically
	// named tabs and nothing said why. `dup` is read BEFORE the install, or docForPath
	// finds the document this call just added and every open reports true.
	dup := s.docForPath(path) != nil
	doc := newPathDoc(path, data)
	if res.Converted {
		// Pathless, so canSave is false and Save routes to Save As. The NAME still comes from
		// the file the user picked (`<base>.pdf`, D11), or the tab reads "Untitled" for a
		// document they just opened by name.
		doc = &document{path: "", name: res.Name, data: data, sig: sign.Verify(data), imported: filepath.Base(path), importLost: lossOf(res), srcPath: path}
		dup = false
	}
	installed, err := s.addDocCapped(doc)
	if err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	recordRecent(vaultFrom(r), path)
	resp := s.docResponse(installed)
	resp.SameFileOpen = dup
	resp.importedAs(installed)
	resp.LabelNote = pdfops.LabelNote(res.LabelRefused)
	writeJSON(w, resp)
}

// handleUpload accepts a PDF posted from the browser file-picker. Such a
// document has no server-side path, so it can be filled and re-downloaded but
// not saved in place.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	release, ok := s.admitUpload(w, r)
	if !ok {
		return
	}
	defer release()
	cleanup, ok := parseMultipart(w, r, maxPDFBytes)
	if !ok {
		return
	}
	defer cleanup()
	file, header, err := r.FormFile("file")
	if err != nil {
		httpError(w, http.StatusBadRequest, "no file uploaded")
		return
	}
	defer file.Close()
	// No path here, so nothing can be overwritten — but an unreadable "document" still leaves the
	// viewer stuck on "Loading…" with no explanation. **This route decides through the same function
	// as the other three** (ADR-009, D8): `pdfops.Import` says what the file is and converts it, and
	// the upload — a spilled temporary file, read only now — is its ReaderAt.
	res, ok := s.importOrRefuse(w, r.Context(), file, header.Size, header.Filename, s.importOptions("upload"))
	if !ok {
		return
	}
	// The uploaded filename is recorded ON the document, so /api/docs and a reload report
	// it too. It used to be patched onto this one response and stored nowhere.
	installed, err := s.addDocCapped(&document{
		path: "", name: res.Name, data: res.PDF, sig: sign.Verify(res.PDF), imported: importedBase(res, header.Filename), importLost: lossOf(res),
	})
	if err != nil {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	resp := s.docResponse(installed)
	resp.importedAs(installed)
	writeJSON(w, resp)
}

// handleClose puts the open document down without quitting: setDoc(nil) drops the
// bytes and clears both history rings, leaving the server in exactly the state it
// launches in. It is deliberately idempotent — closing with nothing open is a 200
// and the same empty response, on the ErrNotEncrypted-passes-through precedent
// (v1.57.0), since the only way to reach it is a race against a disabled control.
//
// Note what this makes newly possible: until now s.doc was nil only before the
// first open, so no reader had to tolerate nil at an arbitrary moment. Now every
// reader must, and every reader does — each nil-checks before dereferencing, and
// the two in undo.go that dereference without their own check do so under a
// single lock hold that checked nil first.
func (s *Server) handleClose(w http.ResponseWriter, r *http.Request) {
	// Addressed like any other document route: naming a document this server does
	// not hold is a 409, not a silent close of whatever happens to be active.
	if _, err := s.docFor(r); err != nil {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return
	}
	s.setDoc(nil)
	// The zero response, built from a nil document rather than from "nothing is
	// active".
	//
	// NOT because other documents stay open — they do not. setDoc(nil) clears the
	// whole registry, so a close is a CLOSE ALL, matching the client's own
	// closeDocument ("Close is CLOSE ALL"). This comment used to assert the
	// opposite in so many words, positioned exactly where a reader would look for
	// the guarantee. Per-document close is P06's, with the tab strip.
	//
	// The reason the response is built from nil is narrower: re-resolving "active"
	// after a close would describe whatever the registry answers next, which is not
	// the document the user just closed.
	writeJSON(w, s.docResponse(nil))
}

// handleInstance answers a rendezvous probe: is the Nib named in the instance record
// still alive, and is it this one?
//
// **Public — deliberately NOT behind requireUnlocked — and that is the whole design
// decision in this route.** If the probe required an unlocked vault, a running-but-LOCKED
// Nib would read as dead: the second launch would conclude the record was stale, remove
// it, take over the rendezvous, and start a fresh server. The user would then have two
// nibs, one holding their unlocked session and their open documents behind a window that
// no longer owns the record, and the other showing a locked first-run screen. The failure
// is silent and it costs exactly the state the phase exists to preserve.
//
// It answers only whether the token matches, the running version, and — to a caller that sent
// a challenge — proof that this instance holds the token too. No document, no
// path, no vault state — a probe is an identity question and the answer should not be a
// place to learn anything else.
func (s *Server) handleInstance(w http.ResponseWriter, r *http.Request) {
	tok := loadSecret(&s.instanceToken) // lock-free: see the field
	// No token means this server published no record. Refusing is the honest answer
	// rather than a friendly one: something IS listening here, but it is not the
	// instance any record names, so a caller must not treat it as one.
	if tok == "" {
		httpError(w, http.StatusForbidden, "not this instance")
		return
	}
	// A challenged probe (/pending 827): the caller proves the token over its own nonce and
	// is answered with this instance's proof over the same nonce — which is what tells a
	// launch that the thing on this port is the Nib its record names, before it sends that
	// thing a document path. Nothing is computed back for a caller that did not prove itself.
	if nonce := r.Header.Get(instance.HeaderNonce); nonce != "" {
		if !instance.TokenMatches(r.Header.Get(instance.HeaderToken), instance.AskProof(tok, nonce)) {
			httpError(w, http.StatusForbidden, "not this instance")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "version": s.version, "proof": instance.AnswerProof(tok, nonce)})
		return
	}
	// No nonce: a launch from a build that predates the challenge, which sends the token itself.
	if !instance.TokenMatches(r.Header.Get(instance.HeaderToken), tok) {
		httpError(w, http.StatusForbidden, "not this instance")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "version": s.version})
}

// docsResponse is the whole open set: every document in registry order, plus which one
// is active.
//
// **A list plus an id, mirroring the server's own model**, rather than a flat list with
// an `active: true` on one entry. The registry IS an ordered slice and an active id, so
// this shape cannot represent a state the server cannot be in — where a flag on each
// entry can say two documents are active, or none, and the client would have to decide
// which lie to believe.
type docsResponse struct {
	Docs     []docResponse `json:"docs"`
	ActiveID string        `json:"activeId,omitempty"`
}

// handleDocs answers what the server currently holds. It is the client's only way to
// learn that, and until P06.S03 there was no such route and no caller for one: the
// client asked "what is the ACTIVE document" (`/api/doc`) from exactly one place, the
// co-sign arrival poll, and never asked what else was open.
//
// That gap is why a reload came back showing zero documents while the server still held
// them, and why a path-less document — an upload, a combine, an office conversion, an
// arrival — was unreachable for the rest of the process's life once the page reloaded:
// the only way back to a document was to open it by path, and those have none.
func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	docs := append([]*document(nil), s.docs...)
	active := s.activeID
	s.mu.Unlock()

	// docResponse takes the lock itself, so the snapshot above is released first. A
	// document closed in between yields its zero response and is filtered out — the
	// list describes what was open, not what the caller hoped was.
	out := docsResponse{Docs: make([]docResponse, 0, len(docs))}
	if active.valid() {
		out.ActiveID = active.String()
	}
	for _, d := range docs {
		if dr := s.docResponse(d); dr.ID != "" {
			out.Docs = append(out.Docs, dr)
		}
	}
	writeJSON(w, out)
}

// handleCloseView closes the ADDRESSED document and leaves the others open. Its
// response describes whatever is active afterwards, which is how the client learns
// which tab to move to (see removeDoc).
//
// **A separate route from /api/close rather than a new meaning for it.** Re-pointing
// /api/close at one document was the first shape and it is refused: seven tests assert
// that route empties the registry, and changing what a shipped route means underneath
// its tests is how a green suite stops describing the code. The destructive operation
// keeps its established name.
//
// **And there is deliberately no "omit the id to close everything".** D15 makes a
// missing id default to the ACTIVE document, so that shape would make the most
// destructive operation in the app the one that happens when a header is forgotten —
// which is verbatim the plan-review critical P03 was given, arriving through the close
// route instead of through a mutation. Omitting the id here closes the active document,
// the same narrow default every other route has.
func (s *Server) handleCloseView(w http.ResponseWriter, r *http.Request) {
	doc, err := s.docFor(r)
	if err != nil || doc == nil {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return
	}
	next := s.removeDoc(doc)
	writeJSON(w, s.docResponse(next))
}

// --- API: pdf bytes / save ----------------------------------------------------

// handlePDF streams the current document's bytes for pdf.js to render.
func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	doc, ok := s.resolveDoc(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Cache-Control", "no-store")
	// Through docBytes, like the other thirteen readers. This was the last handler
	// reading the field directly — the thing docBytes' own doc forbids by name.
	_, _ = w.Write(s.docBytes(doc))
}

// handleSave persists filled PDF bytes produced by pdf.js saveDocument(). For a
// path-opened document it overwrites the original in place (the AcroForm case —
// non-destructive, fields stay editable). Upload-origin documents have no path
// and are rejected here; Save-As lands in a later milestone.
func (s *Server) handleSave(w http.ResponseWriter, r *http.Request) {
	doc, ok := s.resolveDoc(w, r)
	if !ok {
		return
	}
	if doc.path == "" {
		httpError(w, http.StatusConflict, "document has no path; use Save As")
		return
	}

	// What the posted bytes were built on (ADR-146, /pending 970). The window sends it; none sent (the CLI, a Go
	// test) is last-writer-wins, as on the page routes.
	baseRev, echoed, err := parseBaseRev(r.URL.Query().Get("baseRev"))
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPDFBytes))
	if err != nil {
		httpError(w, http.StatusBadRequest, "could not read body")
		return
	}
	// Re-checked after the body read, which is the slow part and the whole window:
	// resolveDoc ran before it, so a close can land in between. commitMutation's
	// contract names this caller in so many words — "a caller that tested the
	// document first would leave a window for a close to land in between, which is
	// the very defect" — and handleSave does not route through it, so it inherited
	// the defect rather than the guard. Without this, a save addressed to a closed
	// document still wrote the file and still answered 200 with an EMPTY
	// docResponse: a success reply for work that was discarded.
	//
	// Refused before the write, not after. The document is gone, so this save is an
	// operation against something the server no longer holds (ADR-001) and it
	// should not reach the disk at all.
	if !s.isRegistered(doc) {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return
	}
	// **D29's freeze, and this route is why the rule needed a THIRD site (2026-08-24, P07.S02a).**
	//
	// handleSave reaches neither commit door: it writes the file itself and assigns doc.data
	// under the lock below. So the freeze hung on commitMutation and commitBarrier covered
	// eleven mutating routes and not this one — while /api/save sits in tier 2's own MUTATING
	// inventory. Found by the slice's own diff review; the freeze's doc comment claimed a
	// thirteenth route would inherit the rule, and this is the twelfth that did not.
	//
	// Before the write, on the same reasoning as the registry check above: a save on a
	// convened document must not reach the disk at all, because the file on disk is the copy
	// every other party was invited to sign.
	//
	// **A byte-identical save is EXEMPT, and the exemption is implied by the refusal's own
	// sentence (/pending 341).** The freeze says Nib "will not write different bytes over it";
	// bytes equal to the document under ceremony are definitionally not different, and writing
	// them cannot change what any party was invited to sign. Without this, a convened document
	// could never be brought into line with its own file: the commit doors mutate memory only, so
	// the convened bytes reach disk at exactly one place — the mirror — and the file in the
	// user's own matter folder stays the pre-ceremony draft forever, unsigned and carrying no
	// record, with `nib verify` reporting "unsigned" about a document under a live ceremony.
	//
	// **It is reachable rather than decorative, which is the measurement this turns on.** The
	// client's `bakedBytes` calls pdf.js `getData()` — the raw loaded bytes — when
	// `annotationStorage` is empty, and only `saveDocument()` (which re-serialises, and would
	// never compare equal) when there are real edits. So the exemption fires exactly in the case
	// the user means by pressing Save on a document they have not touched, and cannot fire once
	// they have edited it.
	//
	// Compared against `docBytes` under no lock deliberately: `docBytes` is the same read the
	// freeze itself performs one line down, so a concurrent change makes the two disagree and the
	// freeze wins, which is the safe direction.
	if !bytes.Equal(data, s.docBytes(doc)) {
		if err := ceremonyFreeze(s.docBytes(doc)); err != nil {
			httpError(w, http.StatusConflict, err.Error())
			return
		}
		// The one door for a signature erased whole (/pending 455), asked here too (/pending 993): these bytes are
		// installed without `commitMutation`. pdf.js saves incrementally, so a signed document's save keeps its
		// signature; a save that would not is refused, with no way through, before the file is touched.
		if err := s.refuseSignatureErasure(doc, data, false); err != nil {
			httpError(w, http.StatusConflict, err.Error())
			return
		}
		// Edited bytes — pdf.js form fills and annotations reach the server ONLY here, through no
		// operation of nib's — lose a PDF/UA identification nib cannot verify survived the edit
		// (`/pending 492`). Before the write, so the file and the document agree. An unchanged save is
		// not an edit and keeps its claim.
		if dropped, derr := pdfops.DropUAIdentificationUnlessSigned(data, sign.HasSignatureBlob(data)); errors.Is(derr, pdfread.ErrDynamicXFA) {
			httpError(w, http.StatusUnprocessableEntity, derr.Error()) // ADR-145: the one error that is a refusal
			return
		} else if derr != nil {
			log.Printf("save: the PDF/UA or PDF/A identification could not be checked, so the bytes are saved as posted: %v", derr)
		} else {
			data = dropped
		}
	}
	// **Refused before the write, because after it there is nothing left to refuse.**
	//
	// This route overwrites the user's original in place, and until /pending 333 it did
	// so with no precondition at all: it never read the current file, never compared,
	// never asked. So a document whose file had changed underneath — a `nib … -w` in
	// another terminal, an editor, a sync client — was saved straight over the newer
	// bytes, silently, and answered 200. The stale render the item was filed for is the
	// symptom; this is what it costs.
	//
	// 412 rather than this package's usual 409, and the difference is load-bearing: the
	// client hooks 409 to reconcile against the server, because 409 has always meant
	// "that document is no longer held". This document IS still held — its file moved —
	// so answering 409 would fire a reconcile and could switch the user's active tab
	// while they are reading a refusal about the one they were saving. ADR-008's "one
	// code for one refusal" is about the same refusal reaching several doors; this is a
	// different refusal, and a precondition failure is what HTTP already calls it.
	// `?overwrite=1` is the user having been told and having chosen anyway. A refusal with
	// no way past it is not the safe option here: the edits live in the browser, so a hard
	// block would strand the user's unsaved work behind the very warning meant to protect
	// it. The default is refuse; the override is explicit, per-request, and never sticky.
	if r.URL.Query().Get("overwrite") != "1" && s.changedByAnother(doc) {
		httpError(w, http.StatusPreconditionFailed,
			"this file has changed on disk since Nib opened it, so saving would replace the changed file with the copy you have open")
		return
	}
	// **ADR-008's byte cap, and this door was a sixth writer of doc.data that nothing refused
	// (/pending 499).** The posted bytes become the document below, so a save that grows it past
	// the aggregate ceiling is a growth door like every other. Checked BEFORE the write so a refusal
	// leaves the user's file untouched, and again under the commit's own lock below, which is the
	// authoritative test. 409 through the same mapping the commit doors use (ADR-008).
	s.mu.Lock()
	capErr := s.byteCapLocked(doc, data)
	if capErr == nil && echoed && doc.rev != baseRev {
		capErr = errSaveMoved // before the write: the user's file is not touched
	}
	s.mu.Unlock()
	if wroteCommitFailure(w, capErr) {
		return
	}
	// **The user's ORIGINAL, overwritten in place** — the strongest only-copy case in the tree.
	// ReplaceDurable rather than WriteDurable: the file is the user's, so it keeps the mode it had
	// (/pending 499 — a 0644 original used to come back 0600 after every save).
	//
	// **The mode is reached for only when `doc.path` no longer exists**, which is the narrow case
	// of a file deleted or moved between opening it and saving it. It is `UserFileMode` rather than
	// a literal so that re-creating the user's own document cannot land it stricter than Save As
	// would have (/pending 572) — the same rule at all three doors, named at each.
	if err := atomicfile.ReplaceDurable(doc.path, data, atomicfile.UserFileMode); err != nil {
		httpError(w, http.StatusInternalServerError, "could not write file")
		return
	}

	sig := sign.Verify(data)
	// The baseline for the file this save just wrote, built BEFORE the lock (/pending 628): a stat
	// and a sha256 over the whole document, which ran under `s.mu` — 28 ms at 50 MB and 114 ms at
	// 200 MB with every other route waiting. `doc.path` is written once, and `data` is this
	// request's own; nothing here reads the document.
	stamp := saveStamp(doc.path, data)
	s.mu.Lock()
	// The narrow remainder: a close landing during the file write itself. The bytes
	// are on disk — the user asked for them there — but the state must not be
	// recorded onto a document the registry has dropped, and the reply must say so
	// rather than describing a document that is not open.
	if !s.isRegisteredLocked(doc) {
		s.mu.Unlock()
		httpError(w, http.StatusConflict, "that document was closed while it was being saved")
		return
	}
	// The authoritative cap test, under the hold that assigns. Reached only when another document
	// grew in the window since the check above. The bytes are on disk — the user asked for them
	// there — but the document is NOT re-stamped, so it reports the file as changed and the banner
	// says so, rather than holding bytes past the ceiling or claiming the file matches.
	//
	// **What Nib wrote is remembered beside the baseline (/pending 784 part 1).** Without it the next
	// save was refused 412 "this file has changed on disk since Nib opened it" about the file this
	// save had just written — a refusal naming someone else's change where there was none, and asking
	// the user to confirm an overwrite of their own bytes.
	if err := s.byteCapLocked(doc, data); err != nil {
		doc.wrote = stamp
		s.mu.Unlock()
		httpError(w, http.StatusConflict, "the file was saved, but Nib cannot hold the saved copy open: "+err.Error())
		return
	}
	// A commit that landed during the file write: the bytes are on disk, as asked, but the document keeps the
	// change it now holds, and is not re-stamped — so its banner says the file differs, and nothing is lost unsaid.
	if echoed && doc.rev != baseRev {
		doc.wrote = stamp
		s.mu.Unlock()
		httpError(w, http.StatusConflict, "the file was saved, but this document changed in Nib while it was being saved, so Nib kept that change open")
		return
	}
	doc.install(data, sig)
	// Re-stamp the baseline against the file this save just wrote. **Not optional**:
	// WriteDurable renames into place, so the inode and the mtime both change on every
	// save Nib performs. Without this the document reports "changed on disk" from the
	// moment the user first saves it — armed forever, against Nib's own write, and the
	// banner becomes the thing the user learns to ignore.
	doc.agreeWithDisk(stamp)
	s.mu.Unlock()
	writeJSON(w, s.docResponse(doc))
}

// --- helpers ------------------------------------------------------------------

// activeDoc returns the document routes act on, or nil when none is open. It
// takes the lock itself.
//
// This is the single accessor D6 asks for, and the reason it exists is the shape
// of its call sites rather than the lookup itself: ~16 handlers previously wrote
// `s.mu.Lock(); doc := s.doc; s.mu.Unlock(); if doc == nil {`. They now write
// `doc := s.activeDoc(); if doc == nil {` — the same guard, three fewer lines of
// ceremony, and one place to change when "active" stops meaning "the only one".
// A handler that reaches past this into s.docs is the one that breaks first.
func (s *Server) activeDoc() *document {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeDocLocked()
}

// activeDocLocked is activeDoc for callers already holding s.mu — the undo/redo
// paths, which must test and mutate the document under one hold.
func (s *Server) activeDocLocked() *document {
	for _, d := range s.docs {
		if d.id == s.activeID {
			return d
		}
	}
	return nil
}

// errNoSuchDoc means the request named a document this server does not hold —
// closed, or issued by a previous process. Distinct from "nothing is open", and
// the distinction is the point: see resolveDoc.
var errNoSuchDoc = errors.New("no such document")

// parseDocID reads the wire form, "<epoch>:<seq>".
func parseDocID(raw string) (docID, bool) {
	epoch, seq, ok := strings.Cut(raw, ":")
	if !ok || epoch == "" {
		return docID{}, false
	}
	n, err := strconv.ParseUint(seq, 10, 64)
	if err != nil || n == 0 {
		return docID{}, false
	}
	return docID{Epoch: epoch, Seq: n}, true
}

// docFor resolves the document a request addresses: the X-Nib-Doc header, or a
// `doc` query parameter, or — when neither is given — the active document.
//
// The default is deliberate and narrow (D15). Around twenty existing Go tests and
// every `nib` CLI verb address one document by construction, and requiring an id
// would edit them all to say nothing new. But **the default is for those callers
// only**: the web client always sends an id, enforced in apiFetch rather than by
// discipline, because a call site that merely *forgets* the header would silently
// get "whatever is active" — which during a document switch is the wrong document,
// committed having passed no check. That enforcement is P03.S03's.
//
// Both carriers are accepted everywhere rather than the query parameter being
// special-cased to /api/pdf. D15's exception is about what the *client* sends —
// pdf.js owns that fetch and a header would mean opting into its plumbing — and a
// server that tolerates both needs no path-shaped branch to say so.
func (s *Server) docFor(r *http.Request) (*document, error) {
	raw := r.Header.Get("X-Nib-Doc")
	if raw == "" {
		raw = r.URL.Query().Get("doc")
	}
	if raw == "" {
		return s.activeDoc(), nil
	}
	id, ok := parseDocID(raw)
	if !ok {
		return nil, errNoSuchDoc
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Epoch first, and not as a style preference: an id from a previous process
	// carries a Seq from that process's counter, so a check that compared Seq
	// first would accept a stale id exactly whenever the two counters happened to
	// line up — which is the case this exists to refuse.
	if id.Epoch != s.epoch {
		return nil, errNoSuchDoc
	}
	for _, d := range s.docs {
		if d.id == id {
			return d, nil
		}
	}
	return nil, errNoSuchDoc
}

// resolveDoc is docFor for the thirteen handlers whose nil branch is the standard
// 404; it writes the refusal itself and reports whether the caller should carry on.
//
// The two statuses are different facts and the client branches on them: 404 is
// "nothing is open" and the app shows its empty state; 409 is "not that one" and
// the client drops a stale tab while leaving the rest alone. They therefore differ
// in body as well as status — a shared message would make them one fact to
// whoever reads the response.
func (s *Server) resolveDoc(w http.ResponseWriter, r *http.Request) (*document, bool) {
	doc, err := s.docFor(r)
	if err != nil {
		httpError(w, http.StatusConflict, "that document is no longer open")
		return nil, false
	}
	if doc == nil {
		httpError(w, http.StatusNotFound, "no document open")
		return nil, false
	}
	return doc, true
}

// isRegisteredLocked reports whether doc is still one this server holds. Caller
// holds s.mu. Identity, not equality: a document that was closed and replaced is a
// different pointer even if its contents match.
// isRegistered is isRegisteredLocked for a caller that does not already hold the
// lock. Advisory by nature — the answer can be stale the instant it returns — so
// it belongs before expensive work, never as the only guard on a commit. The
// authoritative test is isRegisteredLocked, taken under the same hold as the write.
func (s *Server) isRegistered(doc *document) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isRegisteredLocked(doc)
}

func (s *Server) isRegisteredLocked(doc *document) bool {
	for _, d := range s.docs {
		if d == doc {
			return true
		}
	}
	return false
}

// registerLocked mints the next id, installs doc in the registry and makes it
// active. Caller holds s.mu. It is the ONE place an id is issued, so ADR-001's
// never-reused law has a single site to hold rather than one per entry point — a
// second issuer would defeat the law by collision instead of by reuse.
func (s *Server) registerLocked(doc *document) {
	s.nextSeq++
	doc.id = docID{Epoch: s.epoch, Seq: s.nextSeq}
	s.docs = append(s.docs, doc)
	s.activeID = doc.id
}

// maxOpenDocs is D9's count cap: eight documents, refused rather than degrading.
//
// It is HALF of D9, and the half that needs no measurement. The decision is "count
// AND aggregate bytes, refusing on whichever binds first", with the byte figure
// chosen against a measurement in P06 — that is P06.S04's, and it is deliberately
// not guessed here. What lands now is the count, because P06.S01 is the change that
// makes unbounded growth reachable: before it, Open REPLACED, so a user's exposure
// was one document however many times they opened one. After it, Open adds, and
// twenty large scans are a keyboard shortcut. Shipping the thing that creates an
// exposure two slices ahead of the thing that bounds it is not a defensible order,
// so the free half travels with it.
const maxOpenDocs = 8

// maxOpenBytes is D9's other half: the aggregate `doc.data` the registry will hold.
//
// **512 MiB, chosen against a measurement rather than assumed** — D9 says in as many
// words that the byte figure is "chosen against a measurement in P06", and P06.S04 is
// that measurement. It is recorded in ADR-005 with its method; the parts that decide
// this constant:
//
//   - Eight documents at maxPDFBytes is **1.6 GB** of `doc.data`. That is the exposure
//     the count cap alone leaves, and it is the number this bounds.
//   - 512 MiB admits eight ordinary documents — eight 60 MB scans is 480 MB — and
//     refuses only the pathological set. A cap that refuses real work is a cap users
//     route around.
//   - It is 2× `maxUndoBytes`, so the two server-side bounds are the same order and the
//     whole server ceiling is under a gigabyte, which is a number someone can hold.
//
// **It counts `doc.data` and nothing else, deliberately.** The undo and redo rings are
// already bounded by ADR-003's global `maxUndoBytes`; counting them here would make two
// bounds interact in a way neither states. And the CLIENT cost — page DOM, thumbnail
// canvas, the pdf.js proxy — cannot be seen from here at all. The measurement covers it
// and this constant does not pretend to: what actually bounds the client is the COUNT
// cap, because the measurement found the per-view canvas cost is set by the viewport
// rather than by the document's length (~12–22 MiB per view whether it holds 3 pages or
// 300, since pdf.js renders only what is near the viewport and a hidden view keeps what
// it rendered).
const maxOpenBytes = 512 << 20

// ErrTooManyOpen refuses an open at the cap. A sentinel rather than a bare string so
// the route can answer 409 for this and 500 for anything else, and so the test can
// assert the specific refusal rather than being satisfied by any error at all.
//
// **The wording tracks what the UI can actually do.** In S01 it read "use Close, then
// reopen the ones you need", because Close was still close-ALL and telling a user to
// close ONE would have sent them looking for a control that did not exist. S02 adds
// Close view and the per-tab ×, so the instruction is now true and this line changed
// with the feature rather than after it.
var ErrTooManyOpen = errors.New("too many documents open (limit " + strconv.Itoa(maxOpenDocs) + ") — close one first")

// ErrTooManyBytes refuses an open that would cross the aggregate byte ceiling. Separate
// from ErrTooManyOpen because the two say different things to a user: one means "close
// a tab", the other means "this document is too large to hold alongside the others",
// and a single message covering both would tell half of them the wrong thing.
var ErrTooManyBytes = errors.New("the open documents would exceed " + strconv.Itoa(maxOpenBytes>>20) + " MiB — close a large one first")

// docBudget is the aggregate open-document ceiling in force. See maxDocBytes.
func (s *Server) docBudget() int {
	if s.maxDocBytes > 0 {
		return s.maxDocBytes
	}
	return maxOpenBytes
}

// addDocCapped is addDoc for the five USER-initiated install routes: open, open-url,
// upload, combine, office. It refuses at maxOpenDocs.
//
// **The cap lives here and not in addDoc, and that distinction is the whole point.**
// addDoc's other callers are arrivals (D10) — a completed co-signature, whose bytes
// exist because a counterparty already did the work. Refusing an arrival at the cap
// does not decline a request; it DESTROYS work already done. A user opening a ninth
// file can close one and try again; a peer who has already signed cannot.
//
// **The two reasons that actually carry this, restated 2026-08-31 because the one that used to
// be here is now half false (/pending 337).** The old wording was "a signed document that has
// no other home, since the session path installs it and nothing writes it to disk". That was
// true when written and P08.S02 made it untrue for a CEREMONY arrival: `ceremonyID.Store`
// writes the mirror before the frame, so those bytes do have another home. A two-party co-sign
// arrival still has none (`persistContribution` early-returns on ErrNoRecord and says so). An
// exemption resting on a premise that holds for one of two classes is an exemption waiting to
// be deleted by whoever notices, so here is what does hold, for both:
//
//  1. **The door cannot be pumped.** Both `openArrival` call sites are guarded by
//     `final != nil && !opened`: `final` is non-nil only after `serveOneSession` returned a
//     co-signed document, which requires the user to have accepted at the consent gate, and
//     `opened` admits at most ONE document per arm. So every increment costs a deliberate arm
//     plus a deliberate consent. This is not a route a peer can drive.
//  2. **The refusal lands at the worst possible moment.** The user has just signed. Declining
//     to show them the result to protect a memory ceiling trades a certain loss now against a
//     contingent one later.
//
// **The residual, stated rather than left implicit.** Count is therefore unbounded through this
// door: a user who arms, consents and never closes a tab can hold more than `maxOpenDocs` and
// more than `maxOpenBytes`. That is accepted, visibly — the tabs are on screen — and it is the
// price of (2). ADR-008's "the byte cap binds every door that grows a document" is read here as
// binding every door a REQUEST reaches, which is the five routes below.
//
// **The test and the append happen under one lock hold**, for the reason
// commitMutation's contract comment gives one layer down: a caller that checked the
// count first would leave a window for a concurrent open to land in between, and two
// requests passing the check at seven both reach nine. One user with two browser
// panes is enough, which is exactly how the /api/doc race was reproduced.
func (s *Server) addDocCapped(doc *document) (*document, error) {
	if doc == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addDocCappedLocked(doc)
}

// addDocCappedOrFocus is addDocCapped for a door that must not open one path twice (D16, the
// hand-off): if a document opened from `path` is already registered it is activated and returned
// with focused true, and doc is not installed. **The lookup and the install share ONE hold** — two
// hand-offs of one file, or a hand-off racing the unlock drain, each found the path absent under
// one hold, read the file, and registered under another, so both installed (/pending 590, 821). An
// empty path never matches, for docForPath's reason.
func (s *Server) addDocCappedOrFocus(doc *document, path string) (installed *document, focused bool, err error) {
	if doc == nil {
		return nil, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if path != "" {
		for _, d := range s.docs {
			if d.holdsPath(path) {
				s.activeID = d.id
				return d, true, nil
			}
		}
	}
	installed, err = s.addDocCappedLocked(doc)
	return installed, false, err
}

// addDocCappedLocked is addDocCapped's body. Caller holds s.mu.
func (s *Server) addDocCappedLocked(doc *document) (*document, error) {
	if s.shuttingDown.Load() {
		return nil, errShuttingDown
	}
	if err := s.roomForLocked(len(doc.data)); err != nil {
		return nil, err
	}
	s.registerLocked(doc)
	return doc, nil
}

// roomForLocked is the open-document cap itself: would one more document of `incoming` bytes be
// refused. Caller holds s.mu.
func (s *Server) roomForLocked(incoming int) error {
	if len(s.docs) >= maxOpenDocs {
		return ErrTooManyOpen
	}
	// Whichever binds first (D9), and the caller is told WHICH. Summed under the same
	// lock hold as the append, for the reason the count check is: a caller that measured
	// first would leave a window for a concurrent open to land in between.
	total := incoming
	for _, d := range s.docs {
		total += len(d.data)
	}
	if total > s.docBudget() {
		return ErrTooManyBytes
	}
	return nil
}

// roomToOpen asks the cap BEFORE the work of producing a document, for a route whose document
// is expensive to make — a conversion, a fetch — and would only be refused once made
// (/pending 773). It passes no size, because there is none yet, so it is the count that binds.
//
// **Advisory.** A document can be opened while the work runs, so addDocCapped's test under its
// own hold stays the one that decides; this only spares work that was never going to land.
func (s *Server) roomToOpen() error { return s.roomToHold(0) }

// roomToHold is roomToOpen for a route that already holds `incoming` bytes it will install — the same cap,
// asked with the size (ADR-008). Advisory for the same reason.
func (s *Server) roomToHold(incoming int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roomForLocked(incoming)
}

// addDoc opens doc ALONGSIDE whatever is already open and makes it active,
// returning it. This is D10's arrival path, and the difference from setDoc is
// entirely in what it does NOT do: it drops no document and clears no history.
//
// **It activates as well as adding, deliberately.** A background arrival should
// badge a tab rather than seize the view — that is the right behaviour and it is
// P06's, because there is no tab strip yet. An added-but-inactive document would be
// unreachable: the client learns of an arrival by re-reading the active document, so
// the feature would ship as "your co-signature completed and you can never see it".
// Activating also keeps today's observable behaviour exactly, which confines this
// change to the part that was invisible anyway — the previous document surviving.
//
// **Revisited when tabs landed (P06.S01, 2026-08-17): an arrival still activates.**
// The strip now exists, so "badge a tab rather than seize the view" is buildable —
// and it is deliberately not built here, because it is the one behaviour change in
// this phase that **no tier can observe**. An arrival originates in a p2p session
// with a pinned peer, so driving "the arrival did NOT take the view" needs a live
// counterparty; the standing two-machine VERIFY item is the only instrument that
// would see it. Shipping an unobservable change to the co-signing path, in the
// slice that is already changing how every open works, buys a nicety at the price
// of the one flow whose failures are cryptographic. The revisit is recorded rather
// than left as a dangling "when tabs land", which is the doc-vs-code shape this
// repo keeps finding.
func (s *Server) addDoc(doc *document) *document {
	if doc == nil {
		return nil
	}
	s.mu.Lock()
	s.registerLocked(doc)
	s.mu.Unlock()
	return doc
}

// installCeremonyResult makes `data` the document this ceremony is carried in: it REPLACES the
// bytes of the document already open for that ceremony, or opens one the first time (P07.S05).
//
// # Why a fourth door rather than one of the three
//
// A relay hop grows a document, so ADR-008 requires it to pass the byte cap — which rules out
// `addDoc`, the uncapped arrival path it used to take. And it must not consult **D29's freeze**,
// which rules out `commitMutation` and `commitBarrier`: the freeze refuses a document that carries
// a ceremony record, and every document this door touches carries one by construction.
//
// **The exemption is safe for a reason, not by exception.** The freeze exists so a USER cannot
// change bytes that other parties were invited to sign. This is the opposite motion: it is those
// other parties' signatures arriving. And it is not taken on trust — `Initiate` and `Carry` both
// refuse a result that is not what this machine sent plus a trailing update (the byte prefix), and
// `Carry` additionally runs L3 over the return, so the bytes replacing the document are provably
// an extension of the bytes it already held. A peer cannot substitute a different document here;
// it can only append to the one that went out.
//
// # What it does not do
//
// It does not apply the COUNT cap on a replace, because a replace opens nothing. The first hop
// takes the full count-and-bytes path, so a ceremony that cannot be opened is refused at the same
// door as any other document.
//
// `/api/session/initiate` is deliberately **not** in tier 2's MUTATING inventory, for the reason
// `/api/ceremony/accept` is not: that list drives the misaddressed-document guard, and this route
// takes its PDF as posted bytes rather than by document id, so there is no `X-Nib-Doc` for it to
// pin. Named here rather than merely absent.
func (s *Server) installCeremonyResult(ceremonyID, name string, data []byte) (*document, error) {
	// Verified OUTSIDE the lock: it is a full parse over the whole file, and every commit in the
	// product was doing one while holding s.mu until P07.S02a moved the freeze out for the same
	// reason.
	sig := sign.Verify(data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if ceremonyID != "" {
		for _, d := range s.docs {
			if d.ceremony != ceremonyID {
				continue
			}
			if err := s.byteCapLocked(d, data); err != nil {
				return nil, err
			}
			d.install(data, sig)
			s.activeID = d.id
			return d, nil
		}
	}
	if len(s.docs) >= maxOpenDocs {
		return nil, ErrTooManyOpen
	}
	fresh := &document{name: name, data: data, sig: sig, ceremony: ceremonyID}
	if err := s.byteCapLocked(nil, data); err != nil {
		return nil, err
	}
	s.registerLocked(fresh)
	return fresh, nil
}

// setDoc installs doc as the open document, REPLACING whatever was open, and
// releasing the outgoing histories. nil closes the document.
//
// **Corrected 2026-08-17 (P06.S01): that list of callers is gone.** Opening a file, an
// upload, a combine and an office conversion all moved to addDocCapped, because with a
// tab strip the user asking for this document is no longer the user asking to be rid of
// that one. What is left in PRODUCTION is a single caller — handleClose, passing nil —
// so the non-nil path is now exercised only by tests, which use it to build a registry
// in a known state and to assert replace-versus-add.
//
// It is kept rather than collapsed into a close, and the reason is a date rather than a
// preference: P06.S02 splits Close view from Close all and is the slice that decides
// what the server-side shape of a close becomes. Renaming this now and again in one
// slice's time is churn across twenty test call sites for no gain. Recorded here so
// that "setDoc has a production caller that replaces" cannot be read off the signature
// again — which is exactly what this comment used to invite.
//
// It returns the document it installed (nil for a close), so the callers that install
// and then describe a document pass the one they just installed rather than
// re-resolving "the active one" — which was the same answer until arrivals started
// adding, and is no longer.
func (s *Server) setDoc(doc *document) *document {
	s.mu.Lock()
	// Release the outgoing documents' histories explicitly rather than leaving them
	// to become garbage with the documents themselves. Dropping the registry entry
	// does make them unreachable *eventually*, but a request already in flight still
	// holds its `doc` pointer — an OCR or export handler can hold one for many
	// seconds — and until it returns, that document's rings keep up to maxUndoDepth
	// whole PDFs alive. This is what keeps P01's "close retains no document bytes"
	// criterion true by construction instead of by garbage-collector timing.
	for _, d := range s.docs {
		if d == doc {
			continue // reinstalling the same document: not an outgoing one
		}
		clearUndo(d)
		clearRedo(d)
	}
	s.docs = nil
	s.activeID = docID{}
	if doc != nil {
		// A fresh id per open: never the closed document's, never an index.
		s.registerLocked(doc)
	}
	// No history to clear: a fresh document carries its own empty stacks, and the
	// outgoing document's history is released with the document itself. Clearing a
	// server-global pair here is what P03.S04 removed — the rings now belong to the
	// documents, so replacing the registry replaces the history with it.
	s.mu.Unlock()
	return doc
}

// removeDoc drops ONE document from the registry and returns whatever is active
// afterwards — the neighbour when the closed document was the active one, unchanged
// when it was not, nil when nothing is left.
//
// **The server picks the neighbour, and the response is how the client learns it.**
// Both sides deriving "which document is active now" would be two derivations of one
// rule, and they diverge silently rather than loudly: the strip highlights one document
// while the unpinned fallback on /api/pdf serves another, and nothing reports a
// disagreement. Same argument as registerLocked being the one id issuer.
//
// The neighbour is the NEXT document, falling back to the previous — the one that
// visually takes the closed one's place in the strip.
//
// **The rings are released explicitly**, exactly as setDoc does and for the same
// reason: dropping the registry entry makes the document unreachable eventually, but a
// request already in flight still holds its pointer — an OCR or export handler can hold
// one for many seconds — and until it returns, that document's rings keep up to
// maxUndoDepth whole PDFs alive. This is what keeps "a close retains no document bytes"
// true by construction rather than by garbage-collector timing.
func (s *Server) removeDoc(doc *document) *document {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, d := range s.docs {
		if d == doc {
			idx = i
			break
		}
	}
	if idx < 0 {
		// Already gone — a concurrent close, or a document from before a close-all.
		// Not an error: the caller asked for a state that already holds.
		return s.activeDocLocked()
	}
	clearUndo(doc)
	clearRedo(doc)
	// `slices.Delete` and not an `append` over the tail (/pending 691 R6-7): the append left the
	// vacated last slot of the backing array still pointing at a document, so closing that
	// document too kept its bytes reachable until something was opened over the slot.
	s.docs = slices.Delete(s.docs, idx, idx+1)
	if s.activeID == doc.id {
		switch {
		case idx < len(s.docs):
			s.activeID = s.docs[idx].id // the next one shifted into this slot
		case len(s.docs) > 0:
			s.activeID = s.docs[len(s.docs)-1].id // closed the last: fall back to the previous
		default:
			s.activeID = docID{} // nothing left; the zero id names nothing
		}
	}
	return s.activeDocLocked()
}

// docResponse builds the metadata response for ONE document — the one the caller
// resolved, never "whatever is active". It takes the lock itself; callers must not
// hold it. A nil or no-longer-registered document yields the zero response, which is
// what the routes already send when nothing is open.
//
// Taking the document as an argument is what makes a document able to report on
// ITSELF. The previous signature took none and read s.activeDocLocked(), so an
// inactive document had no way to say anything — including that its history had been
// evicted, which is a clause P03.S04 owes and could not have expressed.
//
// **Every field is snapshotted under one lock hold.** The previous version released
// the lock and then read doc.path, doc.sig and doc.data, which was a live data race
// against undo.go's `doc.data = result` — reproduced with -race on an ordinary
// /api/doc concurrent with /api/pages, i.e. one user with two browser panes. See
// TestDocResponseRacesMutation, which fails against that shape.
func (s *Server) docResponse(doc *document) docResponse {
	s.mu.Lock()
	if doc == nil || !s.isRegisteredLocked(doc) {
		s.mu.Unlock()
		return docResponse{}
	}
	resp := docResponse{
		ID:             doc.id.String(),
		Name:           doc.displayName(),
		Path:           doc.path,
		CanSave:        doc.path != "",
		Dir:            doc.folder(),
		Signature:      doc.sig,
		CanUndo:        len(doc.undo) > 0,
		CanRedo:        len(doc.redo) > 0,
		HistoryEvicted: doc.historyEvicted,
		TaggingDropped: doc.taggingDropped,
		LostAnnots:     doc.lostAnnots,
		LostFields:     doc.lostFields,
		InCeremony:     doc.ceremony != "",
		Rev:            doc.rev,
	}
	// The bytes are read AFTER the lock is released, deliberately: FlagsJSON parses
	// the PDF, and holding the server mutex across a parse would serialize every
	// request behind it. Copying the slice header here is sufficient, because
	// doc.data is always REPLACED wholesale and never mutated in place (all six
	// writers assign a fresh slice) — so the array this header points at cannot
	// change under the parse. That invariant is what makes the unlocked read safe;
	// mutating doc.data in place would silently reintroduce the race.
	data := doc.data
	cached, fresh := doc.flags, sameBytes(doc.flagsFor, data)
	xfaWas, labelWas, taggedWas := doc.xfa, doc.label, doc.tagged
	unoptimizedWas, unreadWas := doc.unoptimized, doc.unreadLists
	// Snapshotted here with everything else and compared AFTER the unlock, for the
	// reason the paragraph above gives about FlagsJSON: diskChanged stats the file and
	// may read it, and a syscall under the server mutex serializes every route behind
	// it — which on a network mount is a hung request becoming a hung process.
	path, recorded := doc.path, doc.disk
	vlt := s.vault
	s.mu.Unlock()

	changed, refreshed := diskCheck(path, recorded)
	resp.DiskChanged = changed
	if refreshed != nil {
		// Touched, not changed: keep the fresh stat so the next response takes the cheap path
		// (diskCheck says what this cost). Only onto the baseline this check read — a save or
		// reload that re-stamped in the meantime owns the newer one — and only while registered.
		s.mu.Lock()
		if doc.disk == recorded && s.isRegisteredLocked(doc) {
			doc.disk = refreshed
		}
		s.mu.Unlock()
	}
	resp.UnverifiedSigners, resp.SignerWhose = signerKin(vlt, resp.Signature)
	resp.SignerNamed = signersNamed(vlt, resp.Signature)

	// Surface embedded signing placeholders so the recipient's UI can rebuild
	// them on open (the read half of the flag round-trip; the write half is
	// /api/flags). A parse failure just means "no flags" — never blocks the open.
	if fresh {
		resp.Flags = cached
		resp.XFA, resp.ConformanceLabel, resp.Tagged = xfaWas, labelWas, taggedWas
		resp.Unoptimized, resp.UnreadLists = unoptimizedWas, unreadWas
		resp.UnreadWhat = pdfread.NameTreeWords(unreadWas)
		return resp
	}
	facts, err := pdfops.ReadAnswerFacts(data)
	if err == nil && json.Valid(facts.Flags) {
		resp.Flags = facts.Flags
	}
	resp.XFA = xfaAfter(xfaWas, facts.XFA, err)
	resp.ConformanceLabel, resp.Tagged = conformanceLabelOf(facts.Labelled, data), facts.Tagged
	resp.Unoptimized, resp.UnreadLists = facts.Unoptimized, facts.UnreadLists
	resp.UnreadWhat = pdfread.NameTreeWords(facts.UnreadLists)
	// Store it back, but only if this document still holds the bytes it was computed
	// from: another request may have replaced them while the parse ran, and caching a
	// result against bytes the document no longer has is worse than not caching.
	s.mu.Lock()
	if s.isRegisteredLocked(doc) && sameBytes(doc.data, data) {
		doc.flags, doc.flagsFor, doc.xfa = resp.Flags, data, resp.XFA
		doc.label, doc.tagged = resp.ConformanceLabel, resp.Tagged
		doc.unoptimized, doc.unreadLists = resp.Unoptimized, resp.UnreadLists
	}
	s.mu.Unlock()
	return resp
}

// conformanceLabelOf is docResponse.ConformanceLabel: what signing does to the label these bytes carry. The
// signedness is `sign.HasSignatureBlob`, the predicate every signing door hands `DropUAIdentificationUnlessSigned`
// — asked only of a labelled document, so the common document pays nothing for it.
func conformanceLabelOf(labelled bool, data []byte) string {
	switch {
	case !labelled:
		return ""
	case sign.HasSignatureBlob(data):
		return labelKept
	}
	return labelRemoved
}

// The two values of docResponse.ConformanceLabel.
const (
	labelRemoved = "removed"
	labelKept    = "kept"
)

// xfaAfter is docResponse.XFA for a document whose bytes now read as now, having last been reported as was
// (ADR-145). A document that had a static form and has none now had it REMOVED by a change, and goes on saying
// so; an undo that brings the form back brings the first notice back with it. A read that failed says nothing
// new.
func xfaAfter(was, now string, readErr error) string {
	switch {
	case readErr != nil:
		return was
	case now != "":
		return now
	case was == pdfread.XFAStatic || was == xfaRemoved:
		return xfaRemoved
	}
	return ""
}

// xfaRemoved is docResponse.XFA's third value; the other two are `pdfread.XFAStatic` and `pdfread.XFADynamic`.
const xfaRemoved = "removed"

// unverifiedSigners counts the signatures this machine cannot vouch for — /pending 390.
//
// # The defect
//
// Dan signs. Mallory appends changed content plus her own self-signed signature covering to EOF.
// Every signature is valid over its own byte range, `AddedAfter` is false because content added
// BETWEEN signatures is expected in multi-party signing, and the badge rendered
// `✓ Untampered · 2 signers`. Mallory needed no key of Dan's — `GenerateIdentity` plus
// `SignApproval` is the whole attack. `AddedAfter`'s premise is true on a roster and false in a
// dispute, and the solo path has no roster.
//
// # Why a count and not a roster
//
// The ceremony path already models this with `unrostered` and `Pinned`, and porting that would
// mean deciding what a roster IS outside a ceremony. It is not needed: the question the badge asks
// is only *may this say Untampered*, and "is every signer someone this user already knows" answers
// it. `attestationView.Pinned` on the verify path is the same fact per signer, and the details
// modal is where per-signer trust already lives.
//
// # Cost, on a path that answers every document mutation
//
// One `PinnedPeers()` copy and one `Identity()` read, and BOTH are skipped when the document has
// no signers — which is the ordinary document. On a document that does have them, this response
// has already run `sign.Verify`, a full PDF parse, so the work here is strictly smaller than what
// the same call has already paid for.
//
// **`v.Identity()` and never `identity(v)`**: the latter GENERATES an identity when none exists,
// which is a write, and this is a read path that answers /api/doc.
func unverifiedSigners(v *vault.Vault, st sign.Status) *int {
	n, _ := signerKin(v, st)
	return n
}

// signerKin is the ONE door onto whose each signature is to this machine (ADR-009): the badge's count of signatures by
// an identity this machine cannot vouch for, and, aligned with `st.Signers`, "you" / "known" / "" per signer — both
// from one `PinnedPeers()` copy and one read of each of this machine's certificates. Both are nil exactly when nothing
// is asked: no signers, or a locked vault.
//
// **"you" is this machine's identity OR the imported external signer's certificate** (P03.S02): a document signed with
// the user's own imported PKCS#12 counted as "from someone you have not verified" while the identity alone was read.
// `attestationView.Pinned` (`pinnedLabel`, cosign.go) is a named exemption: it means "a pinned PEER", and this machine
// is not its own peer.
func signerKin(v *vault.Vault, st sign.Status) (*int, []string) {
	if len(st.Signers) == 0 || v == nil {
		return nil, nil // not asked: nothing signed it, or the vault is locked and cannot say
	}
	// Two short lists, read through `p2p.SameParty` — the one door for "is this signer that party"
	// (/pending 636) — rather than a map keyed by a lowercased copy of the rule.
	var known, own []string
	for _, p := range v.PinnedPeers() {
		known = append(known, hex.EncodeToString(p.Fingerprint))
	}
	mine := func(certPEM []byte) {
		if fp, err := sign.Fingerprint(certPEM); err == nil {
			own = append(own, hex.EncodeToString(fp))
		}
	}
	if cert, _, ok := v.Identity(); ok {
		mine(cert)
	}
	if ext, ok := v.ExternalSigner(); ok {
		mine(ext.CertPEM)
	}
	n, out := 0, make([]string, len(st.Signers))
	for i, sg := range st.Signers {
		// A signer with no fingerprint at all cannot be recognised, and counting it as known
		// would make an unparseable identity the quiet way past this: `SameParty` matches no
		// empty fingerprint. "you" over "known": a pinned self is still you.
		same := func(fp string) bool { return p2p.SameParty(sg.Fingerprint, fp) }
		switch {
		case slices.ContainsFunc(own, same):
			out[i] = "you"
		case slices.ContainsFunc(known, same):
			out[i] = "known"
		}
		if out[i] == "" {
			n++
		}
	}
	return &n, out
}

// signerNamed is what this machine can call one signer, beside what the signature itself carries
// (ADR-147, `/pending 831`). A signer is named by what Nib KNOWS, in this order: the name the user gave a
// pinned peer; else the certificate's subject (`sign.SignerInfo.Subject`), shown as the certificate's own
// claim; else the fingerprint's words. `/Name` — text the signer typed (ADR-051) — is never the lead.
type signerNamed struct {
	// Pinned is the label of the pinned peer whose fingerprint signed, or "" — not pinned, pinned with no
	// label, or the vault is locked and cannot say.
	Pinned string `json:"pinned,omitempty"`
	// Words is the six-word name of the fingerprint that signed (`pairing.Name`), the same words every peer
	// control shows for it; "" where Nib could not establish who signed.
	Words string `json:"words,omitempty"`
}

// signersNamed answers signerNamed for every signer, in order. The words need no vault; the pinned name
// does, and is matched through `p2p.SameParty`, the one door `signerKin` reads the same list through.
func signersNamed(v *vault.Vault, st sign.Status) []signerNamed {
	if len(st.Signers) == 0 {
		return nil
	}
	var pinned []vault.PinnedPeer
	if v != nil {
		pinned = v.PinnedPeers()
	}
	out := make([]signerNamed, len(st.Signers))
	for i, sg := range st.Signers {
		if fp, err := hex.DecodeString(sg.Fingerprint); err == nil && len(fp) > 0 {
			out[i].Words = nameOrEmpty(fp)
		}
		for _, p := range pinned {
			if p2p.SameParty(sg.Fingerprint, hex.EncodeToString(p.Fingerprint)) {
				out[i].Pinned = strings.TrimSpace(p.Label)
				break
			}
		}
	}
	return out
}

// docName is the document's display name, and it is EMPTY for a path-less document
// rather than ".".
//
// filepath.Base("") returns ".", so every uploaded, combined, converted or arrived
// document published a name of "." — a meaningless sentinel on the wire that the client
// then papered over with `if (meta.name && meta.name !== '.')`. One side emitting
// nonsense and the other filtering it is two bugs holding each other up; the empty
// string says "no name" in a way the client's own falsy check already handles.
func docName(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}

// displayName is the document's name: its path's base, or the one recorded at install for
// a document that has no path. One accessor, so the three routes that used to patch the
// response after the fact cannot drift from what /api/docs reports.
func (d *document) displayName() string {
	if n := docName(d.path); n != "" {
		return n
	}
	return d.name
}

// folder is the folder the document came from (ADR-214): its path's, or the converted-from file's.
// Pure string work with no syscall — docResponse runs it under s.mu on every answer. A relative path
// gives "" because `listdir` would resolve it against the server's working directory and `destDir`
// refuses a relative folder at the write; whether the folder still exists, or is Nib's own, is asked
// once per dialog by handleListDir, not here.
func (d *document) folder() string {
	p := d.path
	if p == "" {
		p = d.srcPath
	}
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	return filepath.Dir(p)
}

// sameBytes reports whether two slices are the SAME slice — same backing array and
// length — rather than whether they compare equal. Identity is the question here: it is
// what makes the flags cache's staleness check O(1) instead of a byte comparison over a
// document that can be hundreds of megabytes.
func sameBytes(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// docBytes snapshots a document's current bytes under the lock.
//
// Every handler that reads doc.data must come through here. Reading the field
// directly is a data race against undo.go's `doc.data = result` and handleSave's
// write — the same race docResponse above documents at length and fixed for
// itself, leaving twelve siblings unfixed. It is not theoretical: driving
// GET /api/scan concurrently with POST /api/pages trips the detector immediately,
// which is one user with two panes.
//
// The lock is held only for the slice-header copy, never across the PDF parse that
// follows, for the reason docResponse gives: doc.data is always REPLACED wholesale
// and never mutated in place, so the array this header points at cannot change
// underneath a parse. That invariant is what makes one accessor enough instead of
// holding the mutex through every operation — and what a future in-place mutation
// of doc.data would silently break, for every caller at once.
func (s *Server) docBytes(doc *document) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return doc.data
}

// snapshotRegistered is docBytes for a handler that must also know the document is STILL open: it
// checks the registration and runs read in the same hold, or answers ADR-004's 409 and reports false
// (/pending 813). read copies fields out and nothing more — it runs under s.mu.
//
// **One door, because the shape was written four times** (ADR-009) — the revision, ceremony-copy,
// kept-copy and hop routes each took s.mu themselves beside docBytes, because docBytes cannot check
// registration in its hold. `TestTheRegisteredSnapshotHasOneDoor` holds the census.
func (s *Server) snapshotRegistered(w http.ResponseWriter, doc *document, read func()) bool {
	s.mu.Lock()
	if !s.isRegisteredLocked(doc) {
		s.mu.Unlock()
		httpError(w, http.StatusConflict, "that document is no longer open")
		return false
	}
	read()
	s.mu.Unlock()
	return true
}

// holdsBytes reports whether some open document's bytes are exactly data — the one question Save As can
// ask about bytes that arrive naming no document. Equal lengths first, so the common case is a length
// compare per open document (ADR-005 caps them at eight).
func (s *Server) holdsBytes(data []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		if len(d.data) == len(data) && bytes.Equal(d.data, data) {
			return true
		}
	}
	return false
}

// loopbackOnly admits a request only when both the connecting peer and the
// requested Host are loopback. The peer-IP check is an unspoofable socket fact
// that self-enforces the loopback bind; the Host allowlist defends against DNS
// rebinding, where the socket is loopback but the browser carries an attacker's
// origin. The bind is the primary control — these are defence in depth, layered
// on top of the per-request CSRF + origin checks the unlocked routes apply.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !peerIsLoopback(r.RemoteAddr) || !hostIsLoopback(r.Host) {
			httpError(w, http.StatusForbidden, "loopback only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// peerIsLoopback reports whether the connection's remote address is a loopback IP.
//
// A remote address always carries a port and is always a literal, so the name arm of
// addrscope.Loopback is unreachable here — a peer cannot present itself as "localhost".
func peerIsLoopback(remoteAddr string) bool {
	return addrscope.Loopback(remoteAddr)
}

// hostIsLoopback reports whether the request's Host header names the loopback interface.
//
// Same rule as the peer check and as loopbackBind, which is the point: they used to be
// three rules and disagreed about 127.0.0.2, so loopbackOnly — which requires both of the
// first two — refused a request that each half separately called loopback. See
// addrscope.Loopback.
func hostIsLoopback(host string) bool {
	return addrscope.Loopback(host)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// httpError answers code with msg as the body's `error`.
//
// **One refusal is recognised here, whatever route's words carry it** (`/pending 655`, ADR-072): a document
// holding an associated file the writer would delete is refused by `pdfread.Write`, the one door every mutation
// writes through, and some eighty handlers each voice a `pdfops` error with a status of their own. This is the
// door all of them answer through, so the refusal is a 422 naming its cause from every one that says why it failed.
func httpError(w http.ResponseWriter, code int, msg string) {
	if strings.Contains(msg, pdfread.AssociatedFileRefusal) {
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": msg, "cause": "associated-file"})
		return
	}
	// The second such refusal, from the same door (ADR-145): pages that are a placeholder for a dynamic XFA form.
	if strings.Contains(msg, pdfread.DynamicXFARefusal) {
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": msg, "cause": "dynamic-xfa"})
		return
	}
	// The third (ADR-164): a list Nib could not read whole, named in the sentence. A Web Capture record can be
	// removed and the change made after it (/pending 889 part 2): `removable` says so, and the window offers it.
	if strings.Contains(msg, pdfread.NameTreeRefusal) {
		body := map[string]string{"error": msg, "cause": "name-tree"}
		if strings.Contains(msg, pdfread.WebCaptureWords) {
			body["removable"] = "webcapture"
		}
		writeJSONStatus(w, http.StatusUnprocessableEntity, body)
		return
	}
	// The fourth: a form export or fill asked of a document with no form fields on its pages (`/pending 888`).
	if strings.Contains(msg, pdfops.NoFormFieldsRefusal) {
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": msg, "cause": "no-form-fields"})
		return
	}
	// The fifth: a document nib refused to read because of how it is built (a loop, a tree that names one node twice,
	// nesting past pdfcpu's levels). The fault is the document's, so 422 and a cause (ADR-072, /pending 919 F12).
	for _, w2 := range pdfread.StructureRefusals() {
		if strings.Contains(msg, w2) {
			writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{"error": msg, "cause": "document-structure"})
			return
		}
	}
	// A vault write the vault refused in words of its own (ADR-154): 409 and its cause from every
	// route that stores something, whichever handler voiced it. See vaulterror.go.
	if _, ok := vaultRefusal(msg); ok {
		writeVaultRefusal(w, msg)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// writeJSONStatus writes a structured body with a status code — httpError's richer sibling, for a
// response that is more than a flat error string (the D19 diagnosis, P05.S11).
func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
