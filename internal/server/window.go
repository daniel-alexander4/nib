package server

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"nib/internal/safe"
)

// A window's life is a CONNECTION, not a timer (PLAN-window-lifetime.md, D1).
//
// Nib has to know whether any window still exists, because a process whose last
// window is gone should not keep serving — closing the window used to leave nib
// running, still answering, still holding its port and its instance record.
//
// The signal is a socket the page holds open for exactly as long as it exists.
// **A heartbeat cannot do this job and was overturned during the slice's grill**:
// a background window has its timers throttled to roughly once a minute and can
// be frozen outright, so a timestamp cannot tell a MINIMISED window from a CLOSED
// one — and that is the only distinction the feature turns on. Getting it wrong
// exits nib under a working user, which is worse than the orphan it fixes. A
// closed page drops its connection at the OS level; a frozen one does not, and
// neither depends on the page being able to run JavaScript on time.
//
// This slice counts windows and nothing else. Nothing exits yet — that is
// P01.S04, and it reads the count this file maintains.

// liveWindows is the number of windows currently holding a stream open.
//
// Atomic rather than under `Server.mu`, which guards the vault and the CSRF
// token: a window connecting has nothing to do with the vault, and taking that
// mutex for the whole life of a stream would hold it for as long as the window
// exists.
//
// A COUNT, never a boolean (D7). "A window is connected" cannot distinguish one
// of two closing from the last one closing, and the exit decision P01.S04 builds
// on this turns on exactly that difference.
type liveWindows struct{ n atomic.Int64 }

// Live reports how many windows are currently holding a stream.
func (w *liveWindows) Live() int { return int(w.n.Load()) }

// These are the strings a tier-3 test greps out of nib's log, and they are the
// seam inventory's *Emitted string* for rows P1 and S1 — so they are literals
// here rather than assembled from a format verb per event.
//
// **Logged rather than published in `/api/status`, deliberately.** A tier-3 test
// drives the real binary in a real browser and cannot call a Go accessor, so the
// count needs an observable. Adding a field to the status response would put
// internal state into the client's public shape for a test's benefit; a log line
// is the honest instrument, and it is also the diagnosability a user can send
// back when nib will not quit on a machine nobody here can reach.
const (
	windowConnectedMsg = "window connected"
	windowGoneMsg      = "window gone"
	// idleExitArmedMsg is P01.S03's observable, in the same shape and for the same
	// reason: a harness cannot call a Go accessor, and this is the line that says
	// whether THIS process is one that would ever exit on an empty window count.
	//
	// **A prefix rather than a whole sentence**, because the value is what a test
	// greps and the two must not be assembled independently at each end.
	idleExitArmedMsg = "idle-exit armed="
)

// IdleExitDecision is D2's rule as a value, so it can be probed (P01.S03).
//
// **Two facts, not one, and reading only the first is a real defect rather than a simplification.**
// `noBrowserRequested` is the environment saying "do not open a window"; `openErr` is whether one
// actually opened. They differ on a real machine: `browser.Open` falls back from an app-mode window
// to a browser tab and errors only when NOTHING could launch — a locked profile, snap or flatpak
// confinement, an Edge policy. A process whose browser failed to start has no window, and arming it
// means exiting on a user whose report already begins "I double-clicked Nib and nothing happened".
//
// It is a function rather than an expression at the call site because the difference is invisible
// in the common case: with a working browser both readings agree, and every harness sets the
// variable, so nothing this repo runs would notice the wrong one. A door can be given a test; an
// `&&` inside `main` cannot.
func IdleExitDecision(noBrowserRequested bool, openErr error) bool {
	return !noBrowserRequested && openErr == nil
}

// ArmIdleExit records whether this process is one that waits for a window (D2, P01.S03).
//
// # The rule is exact and needs no allow-list
//
// **Armed only if THIS process launched a browser.** A process that never opened a window is never
// waiting for one, so a headless run — every harness, and the `NIB_ADDR` SSH-tunnel mode — is never
// a candidate for idle-exit. D2 settled this against a heuristic precisely so the set cannot drift:
// there is no list of "test-like" conditions to keep current, only the fact of having launched.
//
// **"Launched" means `browser.Open` returned no error, not that `NIB_NO_BROWSER` was unset.** Those
// differ on a real machine: `Open` falls back from an app-mode window to a browser tab and returns
// an error only when NOTHING could launch — a locked profile, snap confinement, an Edge policy. A
// process whose browser failed to start has no window and must not arm, and reading only the
// environment variable would arm it. The user's report in that case is "I double-clicked Nib and
// nothing happened"; exiting on them would be the second half of that sentence.
//
// # Nothing exits yet
//
// This slice arms a FLAG and logs it. The grace timer, its two cancels and the exit itself are
// P01.S04, which reads this and the count above. Kept separate on purpose: a slice that armed the
// exit before the cancels existed would exit Nib on a reload.
func (s *Server) ArmIdleExit(launchedBrowser bool) {
	s.idleExit.Store(launchedBrowser)
	log.Printf("%s%v", idleExitArmedMsg, launchedBrowser)
}

// IdleExitArmed reports whether this process would consider exiting when its last window closes.
func (s *Server) IdleExitArmed() bool { return s.idleExit.Load() }

// ── The grace, and its two cancels (P01.S04, D4) ────────────────────────────────

// idleExitGrace is how long the last window has to come back before the process gives up on it.
//
// **It is measured against a reconnect Nib CHOOSES, not one the browser picks** (T05). A bare
// `EventSource` reconnects on the browser's own default — 3 s in Chromium, unstated elsewhere and
// free to change — so a grace picked against it would be a guess against somebody else's constant.
// The stream sends an explicit `retry:` instead, so both numbers are ours and the margin is a
// stated ratio rather than a hope. `sseRetry` is that number; this is ten times it.
//
// **Ten times and not twice**, because the reconnect is the *floor* of the gap and not the gap: a
// reload re-parses the document, and a machine under load can spend the difference. The cost of
// being generous is that a closed window's process lingers for a few seconds with no window, which
// nobody can see; the cost of being tight is exiting under a user who reloaded.
const (
	idleExitGrace = 10 * time.Second
	sseRetry      = 1 * time.Second
)

// launchGapBound is how young a grace must be for a launch that cancels it to be read as a launch
// into a RUNNING Nib rather than one after Nib was closed (/pending 847; amends ADR-085 decision 1).
//
// **A grace also runs while a window is only away**: for one stream reconnect (`sseRetry`, the
// floor of that gap) and for a page reload (measured 95-312 ms over 20 reloads). A launch takes
// 17-34 ms, so it fits in either, and ending the session there closed every document, unsaved edits
// included, under a window still on screen. A grace younger than this keeps its documents; the
// launch is ADR-086's, into a Nib whose window is about to return.
//
// **A named multiple of the reconnect and not a bare duration**, on `idleExitGrace`'s footing: the
// gap is at least one `sseRetry`, so the bound must exceed one, and two leaves a whole reconnect of
// margin. The declared residue: closing Nib and starting it again inside the bound keeps the
// documents — extra tabs, never lost edits. A variable only so a test can set it.
var launchGapBound = launchGapReconnects * sseRetry

// launchGapReconnects is `launchGapBound` in stream reconnects.
const launchGapReconnects = 2

// launchInGapMsg is the line a launch that landed inside a young grace leaves — the only trace on a
// user's machine of which way the boundary was read.
const launchInGapMsg = "launch inside a young idle-exit grace; the open documents are kept:"

// These are the strings a tier-3 test greps, on `windowConnectedMsg`'s footing.
//
// The cancel line carries the ELAPSED time (T06) because the first acceptance clause asks for the
// reconnect to be *measured* against the grace rather than asserted to be under it. A line saying
// only "cancelled" would pass whether the reconnect took 200 ms or 9.9 s.
const (
	idleExitGraceMsg     = "no windows left; exiting in"
	idleExitCancelMsg    = "idle-exit cancelled by"
	idleExitFiringMsg    = "no window came back; exiting"
	idleExitCauseWindow  = "a window"
	idleExitCauseHandoff = "a hand-off"
)

// armedEvent is what the window stream pushes: whether this machine is armed, and what for.
//
// **A JSON object rather than the bare bool P01.S05 shipped**, because S06's acceptance clause is
// that the modal names the ceremony specifically. `What` is empty for a manual co-signing arm,
// which has no ceremony to name, and the client says so in its own words rather than printing an
// empty string.
type armedEvent struct {
	Armed bool   `json:"armed"`
	What  string `json:"what,omitempty"`
}

// idleExitTimer is the grace and the two counters D4 asks to be kept apart.
//
// **Two counters, not one**, in D4's own words: "they are counted separately because they fail
// differently." A window cancelling is the ordinary case — a reload, a second window. A hand-off
// cancelling is the race the grill surfaced and neither party had named: close, relaunch
// immediately, and the file is handed to a process that is already on its way out. Folding them
// would make the rare one invisible inside the common one.
type idleExitTimer struct {
	mu      sync.Mutex
	timer   *time.Timer
	armedAt time.Time
	// gen numbers the graces armed, so a timer body can tell whether the grace in `timer` is its
	// own (/pending 784). Written under `mu` at the arm.
	gen       uint64
	fired     chan struct{}
	exited    bool // RequestExit is idempotent: two causes can race, and close() twice panics
	byWindow  atomic.Uint64
	byHandoff atomic.Uint64
	// arrivedHook runs inside windowArrived between the cancel and the count, with `mu` held. Nil
	// outside tests; it lets a test observe that the two share one lock hold, which no schedule can
	// show. A field rather than a package var so a test setting it races nothing else.
	arrivedHook func()
	// countedHook runs in windowArrived once the window is counted and `mu` is released, before its
	// stream reads anything. Nil outside tests, on arrivedHook's footing: it is where a hand-off that
	// SEES the window lands. Read and written under `mu`.
	countedHook func()
}

// Exit causes, for the log line that says WHY this process is going.
const (
	exitCauseLastWindow = "the last window closed"
	exitCauseQuit       = "you chose Quit"
)

// RequestExit is the ONE door onto "this process should exit" (P01.S06, D6).
//
// **A second closer of this channel would be a second exit path in everything but name.** D6's
// rule is that every exit path runs the same teardown in the same order, and the way that is kept
// true is that nothing tears down for itself: causes signal here, `run()` selects, and the teardown
// below it is the only one there has ever been. The grace (P01.S04) was closing the channel
// directly until Quit needed to as well — which is exactly when a rule like this earns its keep.
//
// Idempotent, because two causes can genuinely race: a user pressing Quit as the grace elapses is
// ordinary, not pathological, and `close` on a closed channel panics.
func (s *Server) RequestExit(cause string) {
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	s.requestExitLocked(cause)
}

// requestExitLocked is RequestExit's body, for a caller that already holds `idle.mu` and must
// decide AND record the exit in one hold (`idleGraceElapsed`). Same door, not a second one.
func (s *Server) requestExitLocked(cause string) {
	if s.idle.exited {
		return
	}
	s.idle.exited = true
	if s.idle.fired == nil {
		s.idle.fired = make(chan struct{})
	}
	log.Printf("%s%s", exitingMsg, cause)
	close(s.idle.fired)
}

// exitingMsg is the observable for WHY the process is exiting — the seam a user's log carries when
// Nib went away and they want to know what decided that.
const exitingMsg = "exiting: "

// IdleExit is the channel `run()` selects on as its THIRD exit cause.
//
// **A channel and not a teardown call, and that is D6.** `run()`'s teardown is four steps and only
// two of them are visible there — `DisarmSession()` and `srv.Close()` run inline, then the LIFO
// defers `stop()` and `instance.Remove(cfgDir, own)` — which is why `main()` is `os.Exit(run())` at all.
// A third *cause* that called teardown itself would be a third teardown, and the failure that
// prevents is the stale instance record returning by a new door (ADR-009).
func (s *Server) IdleExit() <-chan struct{} {
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	if s.idle.fired == nil {
		s.idle.fired = make(chan struct{})
	}
	return s.idle.fired
}

// armIdleExitGrace starts the grace. Called ONLY on the 1→0 window transition.
//
// **The transition and not the count, and the difference is a boot that exits.** At startup the
// count is zero before the first window connects, so a rule reading "the count is zero" would fire
// during boot, before the browser this process just launched had finished loading. `handleWindow`'s
// `left := Add(-1)` is the transition itself, and it makes the initial zero unreachable rather than
// merely unlikely.
func (s *Server) armIdleExitGrace() {
	if !s.IdleExitArmed() {
		return
	}
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	if s.idle.exited {
		return // a late arm (rearmAfterHandoff's) after the exit: `fired` is closed already
	}
	if s.idle.timer != nil {
		return // already counting down; a second 1->0 cannot happen, but nothing relies on that
	}
	// **Re-checked here, and this closes a real interleaving.** The arming caller has already
	// decremented, but a NEW window can connect between that decrement and this lock — cancelling
	// a grace that does not exist yet and then being counted. Arming on the caller's stale view
	// would leave a grace running with a window open, and the process would exit under it a grace
	// later. The count is the authority at the moment the timer is set, not at the moment the
	// decision to set it was taken.
	if s.windows.Live() != 0 {
		return
	}
	if s.idle.fired == nil {
		s.idle.fired = make(chan struct{})
	}
	s.idle.armedAt = time.Now()
	log.Printf("%s %s", idleExitGraceMsg, idleExitGrace)
	s.idle.gen++
	gen := s.idle.gen
	s.idle.timer = time.AfterFunc(idleExitGrace, func() {
		defer safe.Recover("idle exit")
		s.idleGraceElapsed(gen)
	})
}

// idleGraceElapsed is the grace's timer body: exit, unless a window is here after all.
//
// **The count is re-read under `idle.mu` at the moment of firing (/pending 499), and the arm-time
// check alone did not close the race.** `handleWindow` cancelled, THEN counted, as two steps: a
// window B could cancel (finding no timer), window A's deferred arm could then take the lock and
// read `Live() == 0`, and only then B's count moved — so a grace ran with B open and exited Nib
// under it ten seconds later. Reproduced by the phase-close review at v1.129.118.
//
// Two halves, and each needs the other. `windowArrived` moves B's cancel and count under ONE hold of
// this lock, so a count read under it can never be between the two; and this re-check is where
// that read happens, at the only moment the answer decides anything.
//
// `gen` is the grace this body was armed for.
func (s *Server) idleGraceElapsed(gen uint64) {
	defer safe.Recover("idle exit")
	s.idle.mu.Lock()
	// `AfterFunc` can already be running when `cancelIdleExit` takes the lock, and `Stop`
	// returning false is exactly that case. Clearing the field is what the cancel observes, so a
	// fire that finds it nil has been cancelled and must not close the channel.
	//
	// **Nor one that finds ANOTHER grace there (/pending 784).** A body waiting for this lock while
	// a window arrives (cancelling it) and leaves again (arming a new grace) finds a timer set — the
	// new one — and with no window open it exited at once, giving that second close no grace at
	// all. A cancelled body is cancelled whatever was armed after it.
	if s.idle.timer == nil || s.idle.gen != gen {
		s.idle.mu.Unlock()
		return
	}
	s.idle.timer = nil
	if live := s.windows.Live(); live != 0 {
		s.idle.mu.Unlock()
		log.Printf("%s (%d open)", idleExitStoodDownMsg, live)
		return
	}
	// **Decided and recorded under ONE hold** (/pending 727). Releasing `idle.mu` before
	// RequestExit left a gap in which a hand-off found no grace to cancel and no exit recorded,
	// answered "opened" — and the process then exited with the handed-off document in it.
	log.Printf("%s", idleExitFiringMsg)
	s.requestExitLocked(exitCauseLastWindow)
	s.idle.mu.Unlock()
}

// idleExitStoodDownMsg is the line a grace that found a window at its end leaves behind — the only
// trace that the interleaving above happened on a user's machine.
const idleExitStoodDownMsg = "idle-exit grace ended with a window open; not exiting"

// writeHandoff puts one hand-off on a window's stream; false says the write failed and the stream is over.
func writeHandoff(w io.Writer, flusher http.Flusher, ev handoffNote) bool {
	payload, err := json.Marshal(handoffEvent{Result: ev.result, Reason: ev.reason, ImportedFrom: ev.imported.from, ImportedLost: ev.imported.lost.orNil(), Seq: ev.seq})
	if err != nil {
		return false
	}
	if _, err := w.Write(append(append([]byte("event: handoff\ndata: "), payload...), '\n', '\n')); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

// windowArrived is a window connecting: cancel any grace and count the window, under ONE hold of
// `idle.mu`. Returns the new count, and the hand-off sequence the window's stream starts from.
//
// **The cancel still happens BEFORE the count moves, and the order is an observable property.**
// Incrementing first leaves a window in which the count says a window is here and the grace is still
// running — so anything that reads the count and then the grace sees a state the server is never
// actually in. A test caught it at one run in three.
//
// **The sequence is taken BEFORE the count moves (/pending 856).** `windowHas` answers a launch
// "a window has it" on the count alone, so a window is owed every hand-off announced from the moment
// it is counted. The stream used to take its starting sequence after this returned: a hand-off landing
// in between was counted as taken by this window and was already behind it — the launch opened no
// window and this one never showed the document, or never said the refusal.
func (s *Server) windowArrived() (n int64, heardFrom uint64, owed []handoffNote) {
	s.idle.mu.Lock()
	t, at := s.stopIdleExitLocked(idleExitCauseWindow)
	if s.idle.arrivedHook != nil {
		s.idle.arrivedHook()
	}
	heardFrom, owed, n = s.push.arrive(&s.windows.n)
	counted := s.idle.countedHook
	s.idle.mu.Unlock()
	if counted != nil {
		counted()
	}
	s.push.arrived()
	logIdleCancel(t, at, idleExitCauseWindow)
	return n, heardFrom, owed
}

// keepAliveForHandoff is the hand-off's cancel: it stops a running grace exactly as
// cancelIdleExit does, and reports false when the process has ALREADY decided to exit — read under
// the same hold that records that decision, so no hand-off can slip between the two (/pending 727).
// A hand-off it refuses is answered with an error, and the launch then serves the document itself.
//
// **It also reports whether a grace OLDER than `launchGapBound` was running, and that is the session
// boundary (ADR-085, amended by /pending 847).** A grace that old runs only after this process's
// last window went and stayed gone, so a launch that cancels one is a user starting Nib after
// closing it. A younger one may be a window that is only away — a reload or one stream reconnect —
// and a launch landing there cancels the grace all the same and ends nothing. Read under the hold
// that cancels, so the answer is the cancel's own and not a second look at a timer a window could
// have stopped in between.
func (s *Server) keepAliveForHandoff() (alive, afterLastWindow, stopped bool) {
	s.idle.mu.Lock()
	if s.idle.exited {
		s.idle.mu.Unlock()
		return false, false, false
	}
	t, at := s.stopIdleExitLocked(idleExitCauseHandoff)
	age := time.Since(at)
	s.idle.mu.Unlock()
	if !logIdleCancel(t, at, idleExitCauseHandoff) {
		return true, false, false
	}
	if age < launchGapBound {
		log.Printf("%s grace %s old, bound %s", launchInGapMsg, age.Round(time.Millisecond), launchGapBound)
		return true, false, true
	}
	return true, true, true
}

// rearmAfterHandoff is the other half of a hand-off that stopped the grace (/pending 970): when the hand-off
// ends with no window open, nothing else would arm it again — only a window LEAVING does — and the process
// would stay up with no window for good. A window asked for is given its time to arrive first
// (`windowExpectedFor`): the grace is shorter than a cold window takes to connect.
func (s *Server) rearmAfterHandoff() {
	if s.windows.Live() != 0 {
		return
	}
	if s.push.expected() {
		time.AfterFunc(windowExpectedFor, func() {
			defer safe.Recover("idle exit after a hand-off")
			s.armIdleExitGrace()
		})
		return
	}
	s.armIdleExitGrace()
}

// cancelIdleExit stops a running grace and counts WHY. Returns whether there was one to stop, so an
// ordinary window connect does not count a cancel that did not happen.
func (s *Server) cancelIdleExit(cause string) bool {
	s.idle.mu.Lock()
	t, at := s.stopIdleExitLocked(cause)
	s.idle.mu.Unlock()
	return logIdleCancel(t, at, cause)
}

// stopIdleExitLocked clears a running grace and counts its cause. Caller holds `idle.mu`.
//
// **The stop and its count happen under ONE lock hold, and they did not at first.** Clearing the
// timer and then counting leaves a window in which the grace is cancelled and the counter has not
// moved — so an observer that checks "is it cancelled" and then reads the cause sees a cancel
// attributed to nobody. A test caught it; the counters are a diagnostic, so nothing would have
// failed in production, and that is exactly the kind of gap that survives.
func (s *Server) stopIdleExitLocked(cause string) (*time.Timer, time.Time) {
	t, at := s.idle.timer, s.idle.armedAt
	s.idle.timer = nil
	if t != nil {
		switch cause {
		case idleExitCauseHandoff:
			s.idle.byHandoff.Add(1)
		default:
			s.idle.byWindow.Add(1)
		}
	}
	return t, at
}

// logIdleCancel stops the timer a cancel took and logs it, outside the lock. Reports whether there
// was one.
func logIdleCancel(t *time.Timer, at time.Time, cause string) bool {
	if t == nil {
		return false
	}
	t.Stop()
	log.Printf("%s %s after %s (grace %s)", idleExitCancelMsg, cause, time.Since(at).Round(time.Millisecond), idleExitGrace)
	return true
}

// idleGraceRunning reports whether a grace is counting down, under the lock that owns the timer.
//
// **It exists because the race detector caught its absence.** The tests read `s.idle.timer`
// directly while the stream handler wrote it from another goroutine — a real data race, in the
// tests rather than the product, and exactly what `-race` is for. A field guarded by a mutex has
// one reader shape and this is it; reaching past the lock because "it's only a test" is how the
// guarded field stops being guarded.
func (s *Server) idleGraceRunning() bool {
	s.idle.mu.Lock()
	defer s.idle.mu.Unlock()
	return s.idle.timer != nil
}

// IdleExitCancels reports the two counters, kept apart per D4.
func (s *Server) IdleExitCancels() (byWindow, byHandoff uint64) {
	return s.idle.byWindow.Load(), s.idle.byHandoff.Load()
}

// handleWindow holds a stream open for the life of one window and counts it.
//
// It is guarded by requirePublicLoopback, NOT requireUnlocked (D3). A window
// sitting on the unlock screen is a real window; behind the unlocked guard it
// would hold no stream, and once P01.S04 lands nib would exit while the user was
// typing a passphrase.
//
// The response is an SSE stream because the browser gives it auto-reconnect for
// free, which matters once a grace period exists: a transient drop reconnects
// inside it instead of being read as a closed window. Nothing is ever sent on
// it. The bytes do not carry the signal — the socket does.
func (s *Server) handleWindow(w http.ResponseWriter, r *http.Request) {
	// Checked before anything is counted, because a ResponseWriter that cannot
	// flush cannot deliver the headers that make the client consider the stream
	// open — the page would sit waiting and the count would be a lie. Neither
	// securityHeaders nor loopbackOnly wraps the ResponseWriter, so this holds
	// today; it is asserted rather than assumed because a future middleware that
	// wrapped it would break the whole mechanism silently.
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	// Flushed immediately: until the headers reach it the client has not opened
	// anything, so a count incremented before this would lead the exit decision
	// by however long the write took.
	flusher.Flush()

	// **The reconnect gap is Nib's number** (T05). Without this the browser picks it — 3 s in
	// Chromium, unstated elsewhere — and `idleExitGrace` would be a margin against somebody else's
	// constant. Written before the count moves, so a client that reads it and immediately drops
	// still has it.
	_, _ = w.Write([]byte("retry: " + strconv.Itoa(int(sseRetry/time.Millisecond)) + "\n\n"))
	flusher.Flush()
	// Cancel then count, under one hold of `idle.mu` — see windowArrived for why both halves.
	n, lastHandoff, owed := s.windowArrived()
	log.Printf("%s (%d open)", windowConnectedMsg, n)
	defer func() {
		left := s.push.depart(&s.windows.n, lastHandoff)
		log.Printf("%s (%d open)", windowGoneMsg, left)
		if left == 0 {
			// Before the grace is armed, so a launch that cancels it finds the record
			// already written and can close what it describes (ADR-085).
			s.recordLastOpen()
			s.armIdleExitGrace()
		}
	}()

	// ── The armed state rides this stream (P01.S05, D5) ────────────────────────────
	//
	// **Because `beforeunload` cannot go and ask.** The close prompt must be armed only when
	// something would be lost, and one half of that is "a ceremony is armed or running" — a fact
	// the client had no window-independent way to know: `pollRecv` starts only when THIS window
	// arms, so a window that did not arm never learned the machine was armed, which is exactly the
	// policy-armed ceremony D5 most cares about. `/api/status` carries no such field and is not
	// polled continuously.
	//
	// **Sent here rather than on a new poll, and this is not the heartbeat D1 refused.** D1's
	// objection is to a heartbeat as the WINDOW SIGNAL — a timer cannot tell a minimised window
	// from a closed one. This is state pushed on a socket already held for that signal, on change
	// and never on a clock, so it adds no timer and no connection. The stream's own comment said
	// "nothing is ever sent on this stream"; this is the first thing worth sending.
	//
	// The loop is also the whole handler. net/http cancels the request context when the peer
	// disconnects, so a blocked `select` returns the moment the window is gone — and not before,
	// however long that is. There is no read deadline to survive: the server is constructed with
	// no timeouts (cmd/nib/main.go).
	ctx := r.Context()
	// What this connection last put on the wire, so each event is sent only when it moves. Per
	// connection, never shared: a window that arrives mid-download must receive the current state
	// on its first pass, which a server-wide "last sent" would skip.
	var lastArmed, lastDownload, lastVault string
	// A window hears the hand-offs that arrive while it is open, never the ones before it (ADR-086):
	// `lastHandoff` is windowArrived's, taken as the window was counted.
	for {
		// **SUBSCRIBE BEFORE READING, and the other order was a lost wakeup (/pending 464).**
		//
		// `armedChangedLocked` broadcasts by CLOSING this channel and setting it to nil, and
		// `armedChanges` lazily makes a fresh one. So obtaining it after the read meant: read the
		// state, marshal, write to the socket, flush — and if the arm landed anywhere in that
		// window, the close-and-nil happened while this loop held no channel at all, and the
		// `armedChanges()` below then handed back a NEW channel that only fires on the NEXT
		// change. The stream parked forever on a change that had already happened.
		//
		// **It is a production defect and not a test flake**, which is how it was found: a window
		// open when a ceremony arms never learns the machine is armed, so `beforeunload` reports
		// nothing-to-lose while a ceremony is running — exactly the policy-armed case D5 exists
		// for, and exactly what this stream was added to carry. It surfaced as
		// `TestTheWindowStreamCarriesTheArmedState` failing under `go test ./...` and passing
		// alone in 0.089s, because the window between the read and the subscribe is a network
		// write and widens under load.
		//
		// Holding the channel first closes it: a change after this line closes a channel this
		// loop already has, and the select returns at once.
		changed := s.sess.armedChanges()
		// Quit was pressed (ADR-169): this window is told, so it can close itself, and the stream ends.
		// Looked at before anything else is written, so a window that connects while Nib is quitting
		// hears it too.
		quitAsked := s.quit.asked()
		select {
		case <-quitAsked:
			s.tellQuit(w, flusher)
			return
		default:
		}
		// **The download's wake is taken in the same breath as the armed one, and BEFORE either
		// state is read** — `/pending 464`'s rule applied to a second broadcaster. Subscribing to
		// one and then reading both would reopen exactly the window that bug lived in, for
		// whichever channel was obtained last.
		dlChanged := s.dl.changes()
		hoChanged := s.push.changes()
		vaultChanged := s.vaultWake.changes()
		// **What is armed, not merely whether.** "Names a live ceremony specifically, not
		// generically" (P01.S06) cannot be met from a bool, and the name is the ceremony's own
		// INTENT — the convener's words for what this proceeding is — never a fingerprint, which
		// is the panel's standing rule about naming people.
		armed, what := s.sess.ArmedWhat()
		payload, merr := json.Marshal(armedEvent{Armed: armed, What: what})
		if merr != nil {
			return
		}
		// **Emit on DIFFERENCE, not on every wake.** Two broadcasters share this loop now, so a
		// download's percentage tick would otherwise re-send the armed state a hundred times per
		// download — and that state drives a close prompt, not a progress line. Comparing the
		// marshalled payload is the cheapest honest test of "did this actually change".
		if string(payload) != lastArmed {
			if _, err := w.Write(append(append([]byte("event: armed\ndata: "), payload...), '\n', '\n')); err != nil {
				return
			}
			lastArmed = string(payload)
			flusher.Flush()
		}
		// The download's progress and outcome (ADR-039). Same stream deliberately: each connection
		// is counted as a window (above), so a second EventSource would inflate that count and
		// defeat the idle exit that fires at zero.
		dlPayload, dlErr := marshalDownload(s.dl.snapshot())
		if dlErr != nil {
			return
		}
		if string(dlPayload) != lastDownload {
			if _, err := w.Write(append(append([]byte("event: download\ndata: "), dlPayload...), '\n', '\n')); err != nil {
				return
			}
			lastDownload = string(dlPayload)
			flusher.Flush()
		}
		// A launch handed this instance a document (ADR-086). Every one is sent, by sequence: the
		// emit-on-difference rule above would swallow the second of two identical outcomes.
		// A conversion announced while no window was open is owed to the first that connects, and is sent once, ahead of
		// the rest and without moving `lastHandoff` (/pending 946 I2).
		for _, ev := range owed {
			if !writeHandoff(w, flusher, ev) {
				return
			}
		}
		owed = nil
		for _, ev := range s.push.since(lastHandoff) {
			if !writeHandoff(w, flusher, ev) {
				return
			}
			lastHandoff = ev.seq
		}
		// The open vault put itself back over an older copy (ADR-159). The state is the vault's and
		// is sent on difference, so a window that connects afterwards hears the last one too — the
		// other writer may still be running — and the page says each one once, by its time. What it
		// costs each wake: s.mu for the pointer and two atomic loads.
		if n := vaultRestoredNotice(s.unlockedVault()); n != nil {
			vPayload, vErr := json.Marshal(n)
			if vErr != nil {
				return
			}
			if string(vPayload) != lastVault {
				if _, err := w.Write(append(append([]byte("event: vault\ndata: "), vPayload...), '\n', '\n')); err != nil {
					return
				}
				lastVault = string(vPayload)
				flusher.Flush()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-quitAsked:
			s.tellQuit(w, flusher)
			return
		case <-changed:
		case <-dlChanged:
		case <-hoChanged:
		case <-vaultChanged:
		}
	}
}

// quitTell is how Quit reaches every open window before the process goes (ADR-169).
//
// The window is the user's own browser's — Nib started it and does not own it (`internal/browser`), so
// nothing on this side can close it. A page can close itself, and only if it is told: without this a
// window learns of a quit as a dropped stream, which is also what a crash looks like, and says
// "could not reach Nib".
type quitTell struct {
	mu    sync.Mutex
	ch    chan struct{} // closed once Quit is pressed
	heard chan struct{} // one send per window stream that has written the event
}

// asked is the channel a window stream waits on.
func (q *quitTell) asked() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ch == nil {
		q.ch = make(chan struct{})
		q.heard = make(chan struct{}, 64)
	}
	return q.ch
}

// tell wakes every window stream, once.
func (q *quitTell) tell() {
	q.asked()
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case <-q.ch:
	default:
		close(q.ch)
	}
}

// quitEvent is the frame a window closes itself on.
const quitEvent = "event: quit\ndata: {}\n\n"

// quitTellWait is the longest Quit waits for the open windows to be told before the process exits. The write
// is to a loopback socket a page is reading; the bound is for a window that has stopped reading, which must
// not be able to hold a quit.
const quitTellWait = 500 * time.Millisecond

// tellQuit writes the event on one window's stream and says it did.
func (s *Server) tellQuit(w http.ResponseWriter, flusher http.Flusher) {
	if _, err := w.Write([]byte(quitEvent)); err == nil {
		flusher.Flush()
	}
	select {
	case s.quit.heard <- struct{}{}:
	default:
	}
}

// handleQuit is the explicit Quit action (P01.S06, D5/D6).
//
// **Guarded by `requireSession` and NOT `requireUnlocked`**, which is D3's argument reaching one
// route further: a window sitting on the unlock screen is a real window, and a locked Nib is still
// a Nib its user wants to quit. The session token is the page's from launch, independent of the
// vault (ADR-054), so a locked window holds it too.
//
// **It tells every open window before it signals** (ADR-169), so each can close itself; see quitTell.
//
// **It decides nothing about what would be lost.** The confirmation is the client's, because the
// client is where the user is and where the wording lives (D5); this end is the mechanism. A
// server that second-guessed the answer would be a second place deciding, which is the shape the
// close prompt's one door exists to refuse.
func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	// Recorded HERE and not left to the window stream's close: the exit closes that stream, and the
	// teardown does not wait for a handler to finish a vault write (ADR-085).
	s.recordLastOpen()
	// Every open window is told first, and waited for — briefly (ADR-169). The exit closes their streams, and a
	// frame written as the server goes down may never be read.
	open := int(s.windows.n.Load())
	s.quit.tell()
	wait := time.NewTimer(quitTellWait)
	defer wait.Stop()
told:
	for i := 0; i < open; i++ {
		select {
		case <-s.quit.heard:
		case <-wait.C:
			break told
		}
	}
	s.RequestExit(exitCauseQuit)
	w.WriteHeader(http.StatusNoContent)
}
