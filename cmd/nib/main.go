// Command nib runs the Nib PDF tool: it starts a loopback-only web
// server and opens the UI in a chromeless app-mode window.
//
// Usage:
//
//	nib [file.pdf]
//
// An optional PDF path is passed to the UI so the document opens on launch.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"nib"
	"nib/internal/browser"
	"nib/internal/cli"
	"nib/internal/instance"
	"nib/internal/pdfops"
	"nib/internal/safe"
	"nib/internal/server"
	"nib/internal/tempdir"
	"nib/internal/vault"

	"nib/internal/addrscope"
)

// version is set at build time via -ldflags "-X main.version=…". A build that sets nothing
// reports the embedded VERSION file instead (ADR-183), so "dev" is never what a program reads.
var version = "dev"

// main is a wrapper and run() is the program, so that **every deferred cleanup actually
// runs**.
//
// `os.Exit` does not run deferred functions. With the body inline, the `os.Exit(code)`
// on the error path below silently skipped every `defer` above it — which P07.S01
// noticed by adding one (the instance record's removal) and finding that a serve error
// would leave the record behind for the next launch to reason about. It is the same
// shape the P05 review found in the serve goroutine's `log.Fatalf`, which skipped both
// `defer stop()` and the explicit `DisarmSession`. Fixing it here rather than adding a
// second removal call site fixes the class: any future defer in this function is now
// correct by construction instead of correct by whoever remembers this paragraph.
func main() { os.Exit(run()) }

func run() int {
	if version == "dev" {
		version = nib.VersionFile()
	}
	log.SetFlags(0)
	log.SetPrefix("nib: ")
	startTemp()
	defer tempdir.Release()

	// A recognized first argument is a headless subcommand: run it and exit
	// without ever binding a port or opening a browser. Anything else (a PDF
	// path, --replace, or no argument) falls through to the desktop boot below.
	if handled, code := cli.Run(os.Args[1:], version); handled {
		cli.Cleanup()
		return code
	}

	// --replace is accepted and IGNORED, permanently.
	//
	// **Not a step on the way to removing it.** An older installed desktop entry still
	// passes `--replace`, and Go's flag package exits non-zero on an unknown flag — so
	// deleting this turns a stale `.desktop` into a launch that fails outright, with an
	// error the user never sees because a double-click has no terminal. The BEHAVIOUR is
	// what was retired (P07.S02/S03): a launch hands off to its siblings instead of
	// SIGTERMing them, and `internal/singleton`, which did the killing, is gone.
	//
	// Guarded by TestReplaceIsAcceptedAndHarmless, which is the only thing standing
	// between "this comment" and someone tidying the flag away.
	replace := flag.Bool("replace", false, "accepted and ignored; superseded by hand-off (P07)")
	flag.Parse()
	log.Printf("Nib %s", version)
	// The platform gaps ADR-185 declares are said where the person running Nib can read them.
	for _, line := range pdfops.DeclaredLimits() {
		log.Print(line)
	}
	if *replace {
		log.Printf("--replace is ignored: a second launch now hands off to the running instance")
	}

	// **Hand off BEFORE binding anything.** The order matters and it is not obvious:
	// bind-then-probe means a launch that is about to hand off has already taken a
	// port, and under a pinned NIB_ADDR it would fail to bind and exit before ever
	// reaching the hand-off it should have made.
	cfgDir := vault.DefaultDir()
	if handedOff(cfgDir, initialFile()) {
		return 0
	}

	// Listen on a random loopback port so the app is never network-exposed.
	// NIB_ADDR pins a fixed loopback port for headless/remote runs (reach it via
	// an SSH tunnel); a non-loopback address is refused — nib is never exposed.
	bind := os.Getenv("NIB_ADDR")
	if bind == "" {
		bind = "127.0.0.1:0"
	}
	if !loopbackBind(bind) {
		log.Printf("NIB_ADDR must bind a loopback address (127.0.0.1, localhost, or ::1); got %q", bind)
		return 1
	}
	ln, err := net.Listen("tcp", bind)
	if err != nil {
		log.Printf("cannot bind %s: %v", bind, err)
		return 1
	}
	// Backstop the loopbackBind string check: if a hostname like "localhost"
	// resolved to a routable address (e.g. a doctored /etc/hosts), refuse to serve.
	if tcp, ok := ln.Addr().(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
		// Printf-and-return rather than Fatalf: inside run(), a Fatalf would skip the
		// deferred cleanups that the whole point of this restructuring is to run.
		log.Printf("refusing to serve on non-loopback address %s", ln.Addr())
		return 1
	}
	addr := ln.Addr().String()

	// Publish the rendezvous record: where this instance is, and a token proving a
	// probe reached IT. A second launch has no other way to find this process — the
	// bind above is 127.0.0.1:0, a random port by design.
	//
	// A failure here is logged and not fatal. The record is how a LATER launch finds
	// this one; a nib that cannot write it still serves the user in front of it, and
	// refusing to start would trade a working app for a missing convenience.
	probeToken, err := instance.NewToken()
	if err != nil {
		log.Printf("could not mint an instance token: %v", err)
	}
	handoffSecret, herr := instance.NewToken()
	if herr != nil {
		log.Printf("could not mint a hand-off secret: %v", herr)
		probeToken = ""
	}
	if probeToken != "" {
		rec := instance.Record{Addr: addr, Token: probeToken, Challenge: true, Handoff: handoffSecret, Version: version}
		switch err := instance.Create(cfgDir, rec); {
		case err == nil:
			// Deferred, and that only works because run() RETURNS rather than
			// calling os.Exit — see main. A stale record is the case the next
			// launch has to reason about, so leaving fewer of them is worth
			// making the whole function defer-safe.
			//
			// **Only THIS instance's record** (/pending 630): by the time the deferred call
			// runs, the listener is closed, so a launch can already have found this record
			// stale and published its own. Removing by token leaves that one alone.
			own := probeToken
			defer func() {
				removed, err := instance.Remove(cfgDir, own)
				switch {
				case err != nil:
					log.Printf("could not remove the instance record: %v", err)
				case !removed:
					log.Printf("the instance record is no longer this Nib's; leaving it for the instance that published it")
				}
			}()
		case errors.Is(err, instance.ErrExists):
			// **Another launch published between this one's look and its bind, so hand off to
			// it now (ADR-086).** A file manager opening several documents starts one Nib per
			// file within milliseconds, each finds no record, and all but one lose here; they
			// used to carry on and serve, one Nib per document (measured: 2 and 4 processes
			// in two of six rounds of four launches). The winner bound its listener before it
			// published, so the probe waits on a socket that exists.
			if handedOff(cfgDir, initialFile()) {
				log.Printf("lost the record to another launch; handed off to it")
				ln.Close()
				return 0
			}
			log.Printf("another Nib instance is already recorded and could not be handed to; running alongside it — this one publishes no record, so a later launch hands off to that one, never to this")
			probeToken = ""
		default:
			log.Printf("could not publish the instance record: %v", err)
			probeToken = ""
		}
	}

	s := server.New(nib.WebFS(), nib.LegalFS(), vault.DefaultDir(), version)
	s.SetInstanceToken(probeToken)
	s.SetHandoffSecret(handoffSecret)
	// This is a real Nib process, so an unlock may re-establish a delivery arm (P08.S05g).
	// Twin of the DisarmSession call below: both are lifetime facts the binary owns and a
	// constructed Server must not assume.
	s.EnableDeliveryRearm()
	// The browser question the status route reads is asked once now, in the background, not on a page load (/pending 942).
	// Not when no window will be opened (NIB_NO_BROWSER, the harnesses'): nothing asks for the status, and a headless
	// browser started by every test launch outlives a killed Nib and writes into a directory its test is removing.
	if os.Getenv("NIB_NO_BROWSER") == "" {
		s.WarmImportProbes()
	}
	srv := &http.Server{Handler: s.Handler()}
	// A serve failure signals the main goroutine instead of exiting from here.
	// log.Fatalf calls os.Exit, which skips every deferred function AND the explicit
	// DisarmSession below — so a serve error left an armed co-signing listener, the
	// one routable socket this app ever opens, un-torn-down. It also carried no
	// safe.Recover, unlike the three other detached goroutines in the tree, so a
	// panic outside an HTTP handler took the process down with the user's unsaved
	// document — which is what safe.Recover's own comment says it exists to prevent.
	// Said BEFORE the first request can be served: a launch that arrives while this process's
	// own window is still starting must not open a second one (ADR-086).
	if os.Getenv("NIB_NO_BROWSER") == "" {
		s.ExpectWindow()
	}
	serveErr := make(chan error, 1)
	go func() {
		defer safe.Recover("http serve")
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	uiURL := "http://" + addr + "/"
	if path := initialFile(); path != "" {
		uiURL += "?open=" + url.QueryEscape(path)
	}
	log.Printf("serving at %s", uiURL)

	// NIB_NO_BROWSER lets the app run headless (tests, remote boxes); the URL
	// above is logged so it can still be opened by hand.
	//
	// **Whether a window was actually launched is captured, not re-derived** (D2, P01.S03).
	// `browser.Open` falls back from an app-mode window to a browser tab and errors only when
	// NOTHING could launch, so "the environment variable was unset" and "this process has a
	// window" are different facts on a real machine — a locked profile or a confined snap makes
	// them differ. The idle-exit arms on the second, because a process with no window must never
	// be one that exits for want of one.
	noBrowser := os.Getenv("NIB_NO_BROWSER") != ""
	// **The window is opened at a URL FRAGMENT carrying a single-use launch key** (ADR-053,
	// `/pending 685`). The page trades it for its credentials; nothing else serves them. The key
	// is never logged when a window was launched — a log can outlive the process and be read by
	// someone it was not meant for — and is logged when none was, because then the log is the only
	// way the person who started this process can get in. That is the channel the headless
	// harnesses read.
	var openErr error
	if !noBrowser {
		if _, openErr = browser.Open(uiURL + "#k=" + s.MintLaunchKey()); openErr != nil {
			log.Printf("could not open a browser window: %v", openErr)
			s.ExpectNoWindow()
		}
	}
	if noBrowser || openErr != nil {
		log.Printf("open Nib at %s#k=%s", uiURL, s.MintLaunchKey())
	}
	s.ArmIdleExit(server.IdleExitDecision(noBrowser, openErr))

	// Run until interrupted, then shut down cleanly.
	//
	// **SIGTERM as well as SIGINT, and that is not tidiness.** This process publishes an
	// instance record and removes it on the way out, and an unhandled SIGTERM kills it
	// without running a single deferred function — so the record outlives the instance.
	// **The reason has outlived the case that found it, and that is the point.** P07's
	// plan review found it in a caller that no longer exists: `build/nib.desktop` passed
	// `--replace` on every activation and `singleton.ReplaceOthers` sent exactly SIGTERM,
	// so every desktop double-click left a stale record pointing at a dead process while
	// the launch that killed it found ErrExists and published nothing. S02 dropped the
	// flag from the desktop entry and S03 deleted the package, so that particular sender
	// is gone — and SIGTERM is still what a session logout, a `systemctl stop`, a
	// container stop and a plain `kill` all send. Stated this way round because the
	// obvious tidy-up after deleting `singleton` is to conclude nothing sends SIGTERM
	// any more and trim this line, which quietly restores the stale-record bug for every
	// user who logs out instead of closing the window.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := 0
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		log.Printf("server error: %v", err)
		code = 1
	// **The third exit CAUSE, and deliberately not a third teardown** (P01.S04, D6). The teardown
	// below is four steps and only two of them are visible here: `DisarmSession()` and
	// `srv.Close()` run inline, then the LIFO defers `stop()` and `instance.Remove(cfgDir, own)` — which
	// is the whole reason `main()` is `os.Exit(run())`. A cause that tore down for itself would be
	// a second copy of that order, and the failure that prevents is the stale instance record
	// returning by a new door (ADR-009).
	case <-s.IdleExit():
	}
	// The one teardown of what outlives a request: installs stop and every converter's process group is
	// killed BEFORE the process leaves (ADR-185). Quit, idle exit and SIGTERM all reach here.
	s.Shutdown()
	s.DisarmSession() // tear down any armed co-signing listener before exiting
	_ = srv.Close()
	return code
}

// loopbackBind reports whether addr is a host:port on the loopback interface.
// It mirrors the loopback set the server's Host guard enforces, so the address
// nib binds and the requests it accepts share one notion of "loopback".
func loopbackBind(addr string) bool {
	// A bind address must carry a port; a bare host is not a bind address. That is the one
	// thing this adds to addrscope.Loopback, which accepts either.
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return false
	}
	return addrscope.Loopback(addr)
}

// initialFile returns an absolute path for the optional PDF argument, or "".
func initialFile() string {
	arg := flag.Arg(0)
	if arg == "" {
		return ""
	}
	abs, err := filepath.Abs(arg)
	if err != nil {
		return arg
	}
	return abs
}

// handedOff tries to give this launch's work to an already-running Nib. It reports
// whether this process is done — true means exit, false means become the primary.
//
// **The takeover is a bounded retry, not one attempt** (plan-review pin, 2026-08-17).
// Two launches can race the same stale record: both probe, both fail, both remove, and
// `Create` is O_EXCL so one loses. The loser must re-probe the winner rather than give
// up or bind a second server. Two rounds, and then this process serves without a record
// — a launch that loses twice is better off running than refusing to start; it simply
// will not be findable by the next one.
func handedOff(cfgDir, path string) bool {
	for attempt := 0; attempt < 2; attempt++ {
		rec, err := instance.Read(cfgDir)
		if errors.Is(err, instance.ErrDamaged) {
			// One too damaged to use: a truncated write, a filled disk, a power loss. It is
			// CLEARED, not merely treated as absent (/pending 813) — Create is exclusive, so a
			// record left in place made every later launch skip the hand-off and run alongside,
			// for good, which is "delete this file to start Nib" without the instruction.
			removed, rerr := instance.RemoveDamaged(cfgDir)
			if rerr != nil {
				log.Printf("the instance record is unreadable (%v) and could not be cleared: %v", err, rerr)
				return false
			}
			if removed {
				log.Printf("cleared an unreadable instance record (%v)", err)
			}
			continue
		}
		if err != nil {
			// No record: this launch is the first.
			return false
		}
		switch instance.Probe(rec) {
		case instance.Gone:
			// Stale: the instance died and its record outlived it. Clear THAT record — by
			// its token, so a record another launch published meanwhile survives — and let
			// the caller take over, or find the winner on the next round.
			if _, err := instance.Remove(cfgDir, rec.Token); err != nil {
				log.Printf("could not clear the stale instance record: %v", err)
			}
			continue
		case instance.Unknown:
			// **Not stale, and never cleared** (/pending 783). Something holds that address
			// and did not answer in time; treating that as dead is how a busy Nib lost its
			// record to a second one, whose own record the first then deleted on exit. The
			// cost of not knowing is a second Nib, so it is said here, where whoever reads
			// the log can see why two are running.
			log.Printf("a Nib is recorded at %s but did not answer within the probe's limit; leaving its record and starting a second Nib beside it", rec.Addr)
			return false
		}
		reply, err := instance.HandOff(rec, path, version)
		result, reason, launch := reply.Result, reply.Reason, reply.Launch
		if errors.Is(err, instance.ErrHandOffUnanswered) {
			// The running Nib has the request and is still opening the file — the route does
			// not stop when its caller gives up — so becoming the primary here would open the
			// same document in two processes (/pending 783). Exit; the document appears in
			// the window that instance already has.
			log.Printf("handed off to the Nib at %s, which is still opening the document; not starting a second Nib", rec.Addr)
			return true
		}
		if err != nil {
			log.Printf("could not hand off to the running instance: %v", err)
			return false
		}
		// **The launch is invisible, so the message has to travel with the window.** A
		// double-clicked launch has no terminal: its stderr goes nowhere a user will
		// look, so a refusal logged here alone is a refusal nobody receives.
		//
		// A CODE, not a sentence. The launch tells the UI which thing happened and the
		// UI owns the words — so there is no attacker-influenced text rendered in the
		// page (the only party who can call this already holds the hand-off secret,
		// but a code has no injection surface at all rather than one closed by
		// remembering to use textContent), and the wording stays where wording is
		// translated and edited.
		notice := ""
		switch result {
		case "refused":
			log.Printf("the running instance refused this document: %s", reason)
			notice = "handoff-refused"
		case "queued":
			log.Printf("Nib is locked; this document opens when you unlock it")
			notice = "handoff-queued"
		}
		// **A window that is already open has it (ADR-086).** The running instance pushed the
		// document, or the notice, to that window; opening another here is what used to leave
		// one window per launch, each showing every document. The raise is asked for and not
		// relied on.
		if reply.Surfaced {
			if os.Getenv("NIB_NO_BROWSER") == "" && browser.Raise() {
				log.Printf("handed off to the Nib at %s; its window was asked to the front", rec.Addr)
			} else {
				log.Printf("handed off to the Nib at %s; its open window has the document", rec.Addr)
			}
			return true
		}
		// Surface the running instance's window. The mechanism is the one Nib already
		// has, and its limit is recorded in ADR-006: no reliable cross-platform raise
		// exists for a window you do not own — Wayland refuses it by design — so the
		// browser decides, and on some combinations this produces a second window
		// pointing at the same Nib rather than raising the first. That is survivable:
		// a second window is a second client, and the reload restore brings it up
		// showing the same documents including this one.
		url := "http://" + rec.Addr + "/"
		if notice != "" {
			url += "?notice=" + notice
		}
		// The running instance's key for this window (ADR-053): without it the page it
		// surfaces could not reach that instance's API.
		if launch != "" {
			url += "#k=" + launch
		}
		if os.Getenv("NIB_NO_BROWSER") == "" {
			if _, err := browser.Open(url); err != nil {
				log.Printf("could not surface the running window: %v", err)
				log.Printf("open Nib at %s", url)
			}
		} else {
			// Headless: the log is the only way in, exactly as for a first launch.
			log.Printf("open Nib at %s", url)
		}
		return true
	}
	return false
}

// startTemp claims the per-user temporary root as the process's temp directory and sweeps what a
// Nib that did not get to clean up left in it (ADR-185). It runs first and for every invocation, the
// command line included, because a crashed conversion is found by whichever Nib starts next. The
// sweep removes only directories no live process holds and kills a recorded orphaned converter group;
// a failure of either is logged and never stops Nib starting.
func startTemp() {
	if err := tempdir.Claim(); err != nil {
		log.Printf("temporary files: %v", err)
		// A root that is not ours alone is not swept; anything else is, because a full disk is exactly what the
		// leftovers the sweep removes can cause (code-review v2.56.0 W4).
		if errors.Is(err, tempdir.ErrUnsafeRoot) {
			return
		}
	}
	n, err := tempdir.Sweep(tempdir.NewReaper(pdfops.ConverterExecutables(), pdfops.LongestRecordedConverterRun()))
	if err != nil {
		log.Printf("temporary files: %v", err)
	}
	if n > 0 {
		log.Printf("removed %d temporary director(ies) a previous run left behind", n)
	}
}
