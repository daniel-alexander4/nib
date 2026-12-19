package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"

	"nib/internal/instance"
	"nib/internal/sign"
)

// handoffRequest is what a second launch sends: a path, and nothing else (D20's third
// constraint — the hand-off differs from an ordinary open in how it is authenticated,
// not in what it can do).
type handoffRequest struct {
	Path string `json:"path"`
}

// handoffResponse tells the launch what happened, because the launch has a decision to
// make and "200" does not answer it.
//
// The four outcomes are distinct on purpose. `opened` and `focused` both mean "you are
// done, exit"; `queued` means "you are done, the user will see it when they unlock";
// `refused` means "say so somewhere the user can see". A single ok/error pair would
// collapse queued into opened, and a launch would report success for a document that
// will not appear until an unlock that may never come.
//
// `window` is the fifth, for a launch that carried no document: it wants only a window onto this
// instance. It used to be a 400, which sent the launch down its become-primary path and started a
// second Nib beside this one — and since ADR-053 "open Nib again" is how a tab that never held the
// session gets in, so that path would now strand the user's open documents in the first.
//
// **`Launch` is a fresh launch key for the window the launch is about to open** (ADR-053). This is
// the one place the hand-off secret grants more than a verb: a window without a key could not
// reach this instance at all. The holder is a process that can read the user's 0600 config file,
// which is a process running as the user — outside what Nib can defend against, and stated so in
// ADR-053.
//
// **`Surfaced` says a window already has this, so the launch must not open another** (ADR-086).
// Absent means "open one", which is what every build before it did: a launch and a running Nib can
// be two builds for the length of an upgrade, and neither may read the other as "show nothing".
type handoffResponse struct {
	Result   string `json:"result"` // opened | focused | queued | refused | window
	Reason   string `json:"reason,omitempty"`
	Launch   string `json:"launch,omitempty"`
	Surfaced bool   `json:"surfaced,omitempty"`
}

// answerHandoff writes the route's answer: the ONE place a hand-off's outcome is turned into what
// the launch does next and what the open windows hear.
func (s *Server) answerHandoff(w http.ResponseWriter, result, reason string, imported importNote) {
	launch := s.MintLaunchKey()
	writeJSON(w, handoffResponse{Result: result, Reason: reason, Launch: launch, Surfaced: s.windowHas(result, reason, imported)})
}

// SetHandoffSecret tells the server which secret authorises POST /api/handoff. Empty
// means this instance published no record, and the route then refuses everything.
func (s *Server) SetHandoffSecret(secret string) { s.handoffSecret.Store(&secret) }

// handleHandoff takes a path from another launch of this application and opens it here.
//
// **Authorised by the hand-off secret AND a loopback origin** (D20). The secret does the
// work — a browser page cannot read a 0600 file in the config directory, so it can never
// hold one — and the origin check is defence in depth at the cost of one wrap, using the
// guard the pre-unlock routes already use.
//
// **It answers while LOCKED, and that is the case it exists for.** Nib starts locked, so
// the first double-click of every session lands here with no vault. Refusing would send
// the launch down its become-primary path and produce two Nibs every morning — the
// phase's own failure mode, triggered by its commonest input. The path is queued instead
// and opens when the user unlocks, which they were about to do anyway.
func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	secret := loadSecret(&s.handoffSecret)
	if secret == "" || !instance.TokenMatches(r.Header.Get(instance.HeaderHandoff), secret) {
		httpError(w, http.StatusForbidden, "not this instance")
		return
	}
	s.mu.Lock()
	unlocked := s.vault != nil
	s.mu.Unlock()
	// **D4's second cancel, and it is the race the grill surfaced.** Close the last window and
	// relaunch immediately, and the file is handed to a process already counting down to exit —
	// which would open the document, tear the server down a moment later, and leave the user
	// looking at a dead tab having double-clicked a PDF.
	//
	// **After the token check and not before**, or an unauthenticated caller could keep any Nib
	// alive indefinitely by poking this route. Counted apart from the window cause because D4 says
	// so and because the two fail differently: a window cancel is the ordinary reload, this one is
	// a launch that would otherwise be lost.
	//
	// **And a process that has already decided to exit refuses** (/pending 727): it would open the
	// document and then tear down under it. A non-200 sends the launch on to serve the file itself
	// (`handedOff` in cmd/nib), which is the one outcome where the document is not lost.
	alive, afterLastWindow, stopped := s.keepAliveForHandoff()
	if !alive {
		httpError(w, http.StatusServiceUnavailable, "this Nib is exiting")
		return
	}
	if stopped {
		defer s.rearmAfterHandoff() // on every way out of this handler, the refusals included
	}
	// "After the last window" means the grace had run longer than `launchGapBound`: a younger one
	// may be a window that is only reloading or reconnecting, and its documents stay (/pending 847).
	//
	// **A launch after the last window closed starts fresh (ADR-085).** Ten seconds later this
	// process would have exited and the launch would have found nothing open; arriving inside the
	// grace must not be the one case where closing Nib does not close its documents. Before the
	// path is read, so a file handed off here is opened from disk like any first open.
	if afterLastWindow {
		s.endSessionForLaunch()
	}

	var req handoffRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "could not read the hand-off")
		return
	}
	if req.Path == "" {
		s.answerHandoff(w, "window", "", importNote{})
		return
	}
	// Canonicalise ONCE, here, so the comparison below and the install below see the same
	// string. `handleOpen` cleans (`server.go:337`) and this route did not, so a document
	// opened through the UI was stored cleaned while a handed-off one was stored raw —
	// and D16's compare is a string compare. Today's only caller happens to send a clean
	// path (`initialFile` runs `filepath.Abs`, which cleans), so nothing was broken; the
	// route's correctness rested on a property of one caller, which is not where a
	// route's correctness belongs.
	path := filepath.Clean(req.Path)

	// D16: a path already open is activated, not opened twice. Two tabs on one path are
	// two independent working copies of the same file, and whichever saves last silently
	// discards the other's work. The server never reads the open copy's file here: the page does, after it
	// brings the tab forward (`adoptHandedOff`, /pending 914). This check only spares the file read: the AUTHORITATIVE one
	// is inside openHandedOff's install, under the hold that registers (/pending 590).
	if s.focusPath(path) {
		s.answerHandoff(w, "focused", "", importNote{})
		return
	}

	// `unlocked` was read before the body was decoded, so it may already be stale — and
	// the stale direction is the harmful one. If the vault is adopted in that window, the
	// drain has already run and found an empty queue, so a path appended afterwards waits
	// for an unlock that has happened and will not happen again: the document silently
	// never opens. queuePendingOpen therefore re-checks under the SAME lock adoptVault
	// sets the vault under, and reports false when there is nothing left to wait for.
	if !unlocked && s.queuePendingOpen(path) {
		s.answerHandoff(w, "queued", "", importNote{})
		return
	}
	// **The request's context is deliberately NOT honoured from here on** (/pending 783). A large
	// file outlasts the launch's wait, and the launch then exits on `ErrHandOffUnanswered` trusting
	// this instance to finish — so an install that stopped when its caller gave up would open the
	// document nowhere, and a launch that did not trust it would open the document twice.
	focused, imported, err := s.openHandedOff(context.WithoutCancel(r.Context()), path)
	if err != nil {
		s.answerHandoff(w, "refused", err.Error(), importNote{})
		return
	}
	if focused {
		s.answerHandoff(w, "focused", "", importNote{})
		return
	}
	s.answerHandoff(w, "opened", "", imported)
}

// openHandedOff installs a path through the SAME machinery an ordinary open uses —
// D20's third constraint, and the reason this is one function rather than a handler that
// reads a file and appends to the registry. A self-contained version would be a second,
// less-checked way to install a document: no LooksLikePDF (so any readable file becomes
// the open document with canSave true, and Save clobbers it), no size cap, no document
// cap.
//
// Reports focused when path was found already open AT THE INSTALL and activated instead —
// see addDocCappedOrFocus for why the caller's earlier focusPath is not enough.
func (s *Server) openHandedOff(ctx context.Context, path string) (focused bool, imported importNote, err error) {
	// **A hand-off waits for the gate however long the queue is** (Y4): those files are already "opening" to
	// the person who double-clicked them, so a full queue parks them and never refuses them. Its context is
	// the caller's detached one — the launcher's 30 s wait must not cancel (and so kill) a conversion.
	o := s.importOptions("handoff")
	o.WaitForever = true
	res, ref := readInstallablePDF(ctx, path, o)
	if ref != nil {
		// Its own wording, kept deliberately. This door is the OS handing Nib a file the
		// user double-clicked, not a path anyone typed, so "file not found" would read as
		// a bug report rather than an answer. ADR-009 unifies the CHECKS; it explicitly
		// does not require every site to print the same sentence.
		switch ref.kind {
		case refuseTooLarge:
			return false, importNote{}, errHandoff("that file is too large to open")
		case refuseUnreadable:
			return false, importNote{}, errHandoff("that file could not be read")
		case refuseImport:
			// **Handled explicitly, because the `default` below would have swallowed it.** A new
			// refusalKind does not fail to compile here — Go has no exhaustive switch — so it
			// would have degraded to "that file could not be opened" for a document nib actually
			// converts, and the drift would have passed every test. /pending 541 named this arm as
			// the trap in its own fix. The sentence is `Import`'s own: one per cause.
			return false, importNote{}, errHandoff(ref.msg)
		default:
			return false, importNote{}, errHandoff("that file could not be opened")
		}
	}
	// **A converted hand-off installs PATHLESS**, for the reason `readInstallablePDF` states: the
	// bytes on disk are a PNG or a .docx and the document is a PDF built from them, so a Save that
	// wrote back through the path would destroy the file the OS just handed over. The name is kept
	// (`<base>.pdf`, D11), or a double-clicked photo opens as "Untitled".
	doc := newPathDoc(path, res.PDF)
	if res.Converted {
		doc = &document{path: "", name: res.Name, data: res.PDF, sig: sign.Verify(res.PDF), imported: filepath.Base(path), importLost: lossOf(res), srcPath: path}
		imported = importNote{from: doc.imported, lost: doc.importLost}
	}
	_, focused, err = s.addDocCappedOrFocus(doc, path)
	if err != nil {
		imported = importNote{}
		return focused, imported, err
	}
	recordRecent(s.unlockedVault(), path) // /pending 490: a double-clicked file is a file Nib opened
	return focused, imported, nil
}

type errHandoff string

func (e errHandoff) Error() string { return string(e) }

// docForPath finds an open document by the path it was opened from. Empty paths never
// match: an upload, a combine and an arrival all have none, and treating them as equal
// would make a hand-off "focus" an unrelated document.
func (s *Server) docForPath(path string) *document {
	if path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		if d.holdsPath(path) {
			return d
		}
	}
	return nil
}

// holdsPath is the ONE answer to "is the file at path open as this document" (D16, /pending 970): its own path,
// or — for a converted document, which installs pathless so a Save cannot write a PDF over the photo or the .docx —
// the file it was converted from. A converted document saved under a path of its own answers by that path only.
func (d *document) holdsPath(path string) bool {
	return d.path == path || (d.path == "" && d.srcPath != "" && d.srcPath == path)
}

// focusPath activates the open document holding path, finding and activating it under ONE hold.
// Empty paths never match, for docForPath's reason.
//
// **The lookup and the assignment used to take the lock twice (/pending 499)**, so a close landing
// between them set `activeID` to a document the registry had just dropped — every unpinned route
// then answered "no document open" while others were. One hold makes that unreachable rather than
// re-tested.
func (s *Server) focusPath(path string) bool {
	if path == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		if d.holdsPath(path) {
			s.activeID = d.id
			return true
		}
	}
	return false
}

// queuePendingOpen holds a path handed off to a locked instance until it unlocks.
//
// **Memory only, and bounded.** Never persisted: a queued path dies with the process, so
// there is no stale state for the next morning to reason about, and the user simply
// clicks again. Bounded by the document cap because that is the number that will actually
// open — queueing more would be promising something the cap then refuses. The OLDEST is
// dropped, because the most recent double-click is the one the user is waiting on.
//
// Reports whether the path was queued. **False means the vault is already open** — the
// caller must install it directly rather than leave it waiting for an unlock that has
// already happened. That check is here, rather than at the call site, because here is
// where it is under the same lock `adoptVault` sets the vault under: either this sees the
// vault and declines to queue, or it appends first and the drain that follows finds it.
func (s *Server) queuePendingOpen(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vault != nil {
		return false
	}
	for _, p := range s.pendingOpens {
		if p == path {
			return true // the same file clicked twice is one document, not two
		}
	}
	s.pendingOpens = append(s.pendingOpens, path)
	if len(s.pendingOpens) > maxOpenDocs {
		s.pendingOpens = s.pendingOpens[len(s.pendingOpens)-maxOpenDocs:]
	}
	return true
}

// takePendingOpens empties the queue a locked instance was handed. Called from adoptVault — the ONE place a
// vault becomes available, factored for exactly this reason — synchronously, so a path handed off after it
// is not queued for an unlock that has happened (`queuePendingOpen`).
func (s *Server) takePendingOpens() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	queued := s.pendingOpens
	s.pendingOpens = nil
	return queued
}

// openQueued opens what takePendingOpens took, off the unlock request. Every document it opens is told to the
// windows as a live hand-off's is (/pending 940, 970): the page that unlocked may already have read /api/docs.
func (s *Server) openQueued(queued []string) {
	for _, path := range queued {
		if s.docForPath(path) != nil {
			continue
		}
		if focused, imported, err := s.openHandedOff(context.Background(), path); err == nil {
			if !focused {
				s.tellWindows("opened", "", imported)
			}
		} else {
			// Logged rather than surfaced: the user is at the unlock screen and has no
			// place to receive it yet. The document simply does not appear, which is
			// the same outcome as the refusal they would have seen while unlocked.
			log.Printf("handed-off document %q could not be opened after unlock: %v", path, err)
		}
	}
}
