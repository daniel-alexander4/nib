package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nib/internal/assistant"
	"nib/internal/pdfops"
	"nib/internal/safe"
	"nib/internal/sshkey"
	"nib/internal/vault"

	"nib/internal/addrscope"
)

// Nib unlocks its vault from the user's SSH key at startup — there is no
// password and no login session. The server holds the unlocked vault for the
// process lifetime plus a per-process CSRF token; writes require that token and
// a loopback Origin (the loopback Host guard already blocks remote callers).

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// unlockedVault returns the unlocked vault, or nil when locked. It answers "is
// the vault open right now?" for lifecycle and public callers; protected
// handlers use vaultFrom instead, which is pinned to the request.
func (s *Server) unlockedVault() *vault.Vault {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vault
}

// vaultCtxKey carries the request-scoped vault snapshot taken by requireUnlocked.
type vaultCtxKey struct{}

// vaultFrom returns the vault a protected request was authorized against. It's
// the snapshot requireUnlocked took (and already nil-checked), so it stays
// non-nil even if a concurrent vault import nils s.vault mid-request. Only valid
// inside a requireUnlocked-wrapped handler.
func vaultFrom(r *http.Request) *vault.Vault {
	v, _ := r.Context().Value(vaultCtxKey{}).(*vault.Vault)
	return v
}

// ensureUnlocked tries to unlock the vault from the enrolled SSH key if it isn't
// already open. Safe to call repeatedly.
func (s *Server) ensureUnlocked() {
	if s.unlockedVault() != nil {
		return
	}
	// Serialize setup+open so concurrent callers (e.g. two tabs hitting /api/status
	// at first run) can't both run AutoSetup. setupMu is separate from s.mu so the
	// request lock is never held across file I/O.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.unlockedVault() != nil { // another caller unlocked while we waited
		return
	}
	// On a trusted machine (one holding a builtin key's private half), create the
	// vault without the first-run wizard. No-op when a vault exists or no builtin
	// key is local — the wizard then handles setup.
	if !vault.Exists(s.configDir) {
		_, _ = vault.AutoSetup(s.configDir)
	}
	v, err := vault.OpenSSH(s.configDir)
	if err != nil {
		return
	}
	s.adoptVault(v)
}

// adoptVault installs a freshly opened vault. The CSRF token is NOT minted here any more: it is a
// per-process credential issued through a launch key (ADR-053), independent of the vault.
//
// **One place, because something now happens ON unlock.** These four lines were written
// twice — here and in handleUnlock — identically, which was harmless while they only
// assigned two fields. P07.S02 hangs the pending-open drain off this moment, and a
// second copy would mean a hand-off queued against a locked instance opens when the user
// unlocks through one route and silently never opens when they unlock through the other.
// That is the duplicate-derivation defect this repo has paid for repeatedly — most
// recently `closeDocument` carrying its own copy of `tearDownView`.
//
// The nil check is the guard that makes it idempotent: a second unlock must not run the drain
// and the sweeps twice.
func (s *Server) adoptVault(v *vault.Vault) {
	// Before the vault can be reached by a writer, so no restore lands with nobody to wake
	// (ADR-159). Harmless on a vault that turns out not to be adopted: it wakes the streams, and
	// they read the vault that IS open.
	v.NotifyOlderCopyRestored(s.vaultWake.announce)
	s.mu.Lock()
	fresh := s.vault == nil
	if fresh {
		s.vault = v
	}
	s.mu.Unlock()
	if fresh {
		// The post-quantum layer first (ADR-251), on the value this process now holds and before anything else writes
		// it: a version-2 vault is given the layer and a new content key here, and one that has it is left alone.
		s.upgradeToPostQuantum(v)
		// The queue is TAKEN here, under the hold `queuePendingOpen` re-checks the vault under, and its
		// documents are opened on their own goroutine (/pending 970): a queued conversion waits for the gate
		// as long as it takes (`WaitForever`), and the unlock route — holding `setupMu` — waited with it.
		// Each document the drain opens is announced to the windows, so the page that just unlocked adopts it.
		queued := s.takePendingOpens()
		go func() {
			defer safe.Recover("open after unlock")
			s.openQueued(queued)
		}()
		// **And the delivery re-arm (P08.S05g, `/pending 323`(a)).** A party who restarts between
		// signing and delivery had no way back onto the network for the rest of the ceremony: the
		// arm that receives their copy lived only as long as the process that made it, and a named
		// search over `internal/` for `re-?arm|resumeCeremon|restoreArm|atStartup|onStart` found no
		// load- or unlock-time hook anywhere. It goes HERE for the reason the paragraph above
		// gives about the drain — this is the one moment the vault becomes available, and a second
		// copy would re-arm on one unlock route and silently never on the other.
		//
		// On its own goroutine: it reads `~/nib/ceremonies` and opens a socket, and `adoptVault`
		// is called from request handlers.
		//
		// **Gated on the PROCESS having asked for it, exactly as `DisarmSession` is a process
		// concern the binary calls.** The sweep reads `~/nib/ceremonies` and opens a socket whose
		// node cache lands under `configDir`; a `Server` value constructed in a test isolates
		// `configDir` and NOT `$HOME`, so an ungated sweep read the developer's real ceremonies
		// and wrote a DHT cache into a `t.TempDir()` being torn down — measured as
		// *"TempDir RemoveAll cleanup: directory not empty"* across five unrelated tests. Arming
		// a network listener is not something constructing a `Server` should do; it is something
		// running Nib does, and `cmd/nib` says so.
		if s.deliveryRearm.Load() {
			// **Through `runCeremonySweep`, which is what keeps the sequencing below true**
			// (`/pending 515`). Ordering these four calls inside one goroutine says nothing about a
			// SECOND goroutine running them at the same time, and there is one: `handleVaultImport`
			// nils `s.vault` and calls `ensureUnlocked` again, so an import landing while this sweep
			// is still walking `~/nib/ceremonies` arrives back here with `fresh` true. That door
			// serializes them; its own header has the rest.
			s.runCeremonySweep("delivery re-arm", func() {
				// **Close-out runs BEFORE the re-arm, on the same goroutine.** They read the
				// same listing and reach opposite conclusions about the same ceremony — one
				// arms a rendezvous for it, the other moves its directory out from under that
				// arm — so running them concurrently is a race whose loser is whichever
				// finishes second. Sequenced, the sweep removes the ended ceremonies first and
				// the re-arm never sees them. Under the same gate for the same reason: both
				// read `~/nib/ceremonies`, which a `Server` built in a test does not isolate.
				s.closeOutEnded(v, time.Now())
				s.rearmDeliveries(v)
				// **And the ceremony hop re-arm (P02.S02, D14).** The same fact for a third
				// queue, and it runs LAST for the reason the two above are sequenced: the
				// close-out moves ended ceremonies out of the listing both sweeps read, and the
				// delivery sweep is the one whose ceremonies are further along. The two take
				// different slots and are disjoint by construction — a ceremony with a record
				// belongs to the delivery sweep, one without belongs to this — so the order
				// between them is not load-bearing, and it is stated so the next reader does
				// not have to work that out.
				// **The seed runs BEFORE the sweep, and the order is the point** (`/pending 451`).
				// `rearmCeremonies` refuses when the ceremony feature is off, and on the first
				// unlock after upgrading the answer is whatever `SeedAdvanced` is about to write —
				// so sweeping first would refuse every ceremony on the one run where the seed
				// exists to keep a live one alive.
				s.SeedAdvanced(v)
				s.rearmCeremonies(v)
			})
		}
	}
}

// advancedStatus is the four switches as the client reads them.
type advancedStatus struct {
	Ceremony   bool `json:"ceremony"`
	Discovery  bool `json:"discovery"`
	Rendezvous bool `json:"rendezvous"`
	Timestamp  bool `json:"timestamp"`
	Assistant  bool `json:"assistant"`
}

// requireUnlocked guards protected routes: the caller must hold the session (ADR-053, through
// `requireSession`, which also applies the CSRF token and a loopback Origin to writes), and the vault
// must be open.
//
// **The session is checked BEFORE the vault**, so an unauthenticated caller is answered the same
// 403 whatever state the vault is in; a page that holds the session and meets a locked vault gets
// the 401 its wizard re-opens on.
func (s *Server) requireUnlocked(next http.HandlerFunc) http.HandlerFunc {
	return s.requireSession(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		v := s.vault
		s.mu.Unlock()
		if v == nil {
			httpError(w, http.StatusUnauthorized, "locked")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), vaultCtxKey{}, v)))
	})
}

// originIsLoopback allows requests with no Origin (same-origin) and rejects any
// cross-site Origin.
//
// **An absent Origin is not evidence of same-origin, and `Sec-Fetch-Site` is.** Browsers
// omit Origin on sub-resource GETs — `<img src>`, `<script src>`, `<link>` — so any page
// the user had open could reach a route guarded only by this, which is exactly what
// `requirePublicLoopback` was added to `GET /api/status` to stop. It stopped `fetch()`
// (which does send Origin) and nothing else. Origin cannot simply be *required* instead:
// browsers omit it on ordinary same-origin GETs too, so Nib's own UI would be refused.
//
// `Sec-Fetch-Site` is the header that answers the question directly, and it is sent on
// every request by every browser Nib will launch in — the Chromium family, by
// construction (`internal/browser`). It is trusted here for the reason it exists: it is a
// forbidden header name, so page script cannot set or forge it.
func originIsLoopback(r *http.Request) bool {
	// Checked FIRST, because it is the only one of the two that can see the sub-resource
	// case. `none` is a user-initiated navigation (typing the URL, a bookmark).
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "": // no metadata (curl, an older client) — fall through to Origin
	default: // "cross-site" and anything unrecognised
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return addrscope.Loopback(u.Host)
}

// requirePublicLoopback refuses a request whose origin is not loopback. Since ADR-054 it is never a
// route's only guard: the routes it wraps also pass `requireSession` (the token exists from process
// start, not from unlock), and it stays on their GETs as defence in depth against a cross-site
// sub-resource, which `requireSession` does not origin-check.
func requirePublicLoopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !originIsLoopback(r) {
			httpError(w, http.StatusForbidden, "bad origin")
			return
		}
		next(w, r)
	}
}

// upgradeToPostQuantum gives the adopted vault the post-quantum layer (ADR-251) where it has none. A failure leaves the
// vault as it was — version 2, open, every write still working — and is said on the keys page (`pqProblem`) and in one
// log line; the next unlock tries again.
func (s *Server) upgradeToPostQuantum(v *vault.Vault) {
	changed, err := v.EnsurePostQuantum()
	problem := ""
	if err != nil {
		problem = err.Error()
		log.Printf("vault: the post-quantum layer was not added, so the vault is still sealed to the SSH key alone: %v", err)
	} else if changed {
		log.Printf("vault: added the post-quantum layer; the vault now also needs %s", v.PQKeyFile())
	}
	s.mu.Lock()
	s.pqProblem = problem
	s.mu.Unlock()
}

// --- status ------------------------------------------------------------------

type statusResponse struct {
	State             string   `json:"state"`                       // ready | setup | migrate | key-missing | key-locked | pq-key-missing | vault-unreadable
	Problem           string   `json:"problem,omitempty"`           // why the vault could not be read (vault-unreadable)
	VaultPath         string   `json:"vaultPath,omitempty"`         // the file that could not be read (vault-unreadable)
	Candidates        []string `json:"candidates,omitempty"`        // detected ~/.ssh keys
	DefaultKeyPath    string   `json:"defaultKeyPath,omitempty"`    // where a new key would be created
	KeyPath           string   `json:"keyPath,omitempty"`           // enrolled key path (key-missing)
	PQKeyFile         string   `json:"pqKeyFile,omitempty"`         // the post-quantum key file the vault needs (pq-key-missing, ADR-251)
	PQKeyWrong        bool     `json:"pqKeyWrong,omitempty"`        // a file is there under that name and it is not this vault's (pq-key-missing)
	AutoUpdate        bool     `json:"autoUpdate"`                  // run the startup update check (effective: env AND user preference)
	UpdateCheckLocked bool     `json:"updateCheckLocked"`           // NIB_NO_UPDATE_CHECK forces the check off; the UI toggle can't override it
	Appearance        string   `json:"appearance,omitempty"`        // dark | light (saved theme preference)
	CardHue           string   `json:"cardHue,omitempty"`           // all | blue|mauve|green|peach|red|yellow (sidebar card colours)
	ViewLayout        string   `json:"viewLayout,omitempty"`        // pages (default, sent as empty) | continuous
	ReadAloudVoice    string   `json:"readAloudVoice,omitempty"`    // a browser voice name; empty is the browser default
	AssistantEndpoint string   `json:"assistantEndpoint,omitempty"` // the model server's chat address (ADR-258)
	AssistantModel    string   `json:"assistantModel,omitempty"`
	AssistantKeySet   bool     `json:"assistantKeySet,omitempty"`  // a provider's key is saved; the key itself is never sent (ADR-259)
	AssistantMinutes  int      `json:"assistantMinutes,omitempty"` // how long a question waits for its answer
	ReadAloudRate     float64  `json:"readAloudRate,omitempty"`    // read-aloud speed; 0 is the default (1)
	// Where a downloaded update goes, from the one door that decides it (ADR-102): the folder, which
	// rung it came from (setting | browser | system | nib), the browser's name when it is known, and
	// the text stored in Settings ("" when the browser is being followed). Sent once the vault is
	// open — the setting lives in it.
	DownloadDir        string `json:"downloadDir,omitempty"`
	DownloadDirFrom    string `json:"downloadDirFrom,omitempty"`
	DownloadDirBrowser string `json:"downloadDirBrowser,omitempty"`
	DownloadDirSet     string `json:"downloadDirSet,omitempty"`
	// Advanced is which exotic subsystems are switched on. **Always sent, never omitted** — the
	// client hides a surface when a feature is off, and an absent object would be read as "the
	// server did not say", which is a third state nothing implements. Nil before the seed runs,
	// which the client treats as all-off, matching `advancedOn`.
	Advanced *advancedStatus `json:"advanced"`
	// HiddenModes are the main-menu tabs switched off (ADR-036). Omitted when empty, which is the
	// default: absent means every mode shows, the same reading the vault stores by.
	HiddenModes           []string                     `json:"hiddenModes,omitempty"`
	RecentHighlightColors []string                     `json:"recentHighlightColors,omitempty"` // last-used highlight colors, newest first
	PinnedColors          []string                     `json:"pinnedColors,omitempty"`          // colours the user keeps beside them (/pending 930)
	MarkupStyles          map[string]vault.MarkupStyle `json:"markupStyles,omitempty"`          // each markup tool's last style (/pending 930)
	Version               string                       `json:"version"`                         // running build, shown in the About dialog
	Browser               bool                         `json:"browser"`                         // a Chromium-family browser found that prints a test page → web pages can be opened
	Scanner               bool                         `json:"scanner"`                         // scanimage found → the Scan… button is shown (/pending 903, ADR-213)
	HEIF                  bool                         `json:"heif"`                            // a HEIF decoder found (heif-dec, heif-convert, magick) → HEIC pictures can be opened (ADR-199)
	SVGExport             bool                         `json:"svgExport"`                       // pdftocairo found → a page can be exported as an SVG file (ADR-205)
	Ghostscript           bool                         `json:"ghostscript"`                     // gs installed → offer the general (vector-preserving) PDF/A converter
	LibreOffice           bool                         `json:"libreoffice"`                     // LibreOffice installed → offer office-document → PDF conversion
	// Formats is the format table (pdfops.Formats), the one list the pickers' `accept` is built from.
	Formats []formatView `json:"formats"`
}

// formatView is one row of the format table as the page reads it. It names no tool and no link (ADR-039): the per-tool
// notices of D24 add a key when the page has a reader for it.
type formatView struct {
	Key       string   `json:"key"`
	Label     string   `json:"label"`
	MIME      []string `json:"mime"`
	Available bool     `json:"available"`
	Image     bool     `json:"image,omitempty"`
	// Tool names the program the format needs, short (pdfops.MissingTool.Short), "" for one Nib converts itself. The
	// Open button's tooltip sets it in parentheses beside the format, and says when it is not found (ADR-215).
	Tool string `json:"tool,omitempty"`
	// Kind is the group the tooltip lists the format under ("Images", "Office documents", …; ADR-217).
	Kind string `json:"kind"`
	// ToolKey is the tool's token (pdfops.MissingTool.Key): a line whose tool was not found opens that tool's
	// section of Settings → Helper Programs (ADR-218).
	ToolKey string `json:"toolKey,omitempty"`
}

// formatViews renders the table for the status answer; availability is asked once per tool, not per row.
func formatViews() []formatView {
	avail := map[pdfops.MissingTool]bool{}
	var out []formatView
	for _, f := range pdfops.Formats() {
		ok, seen := avail[f.Tool]
		if !seen {
			ok = pdfops.FormatAvailableNow(f)
			avail[f.Tool] = ok
		}
		v := formatView{Key: f.Key, Label: f.Label, MIME: f.MIME, Available: ok, Image: f.Image, Tool: f.Tool.Short(), Kind: f.Kind, ToolKey: f.Tool.Key()}
		out = append(out, v)
	}
	return out
}

// WarmImportProbes starts, in the background, the one expensive question the status route would otherwise ask on a page
// load: whether the browser on this machine can print (/pending 942). The real binary calls it once at start-up.
func (s *Server) WarmImportProbes() { pdfops.WarmBrowserProbe() }

// currentStatus describes how (and whether) the vault can be unlocked, stamped
// with the UI preferences (update check, toolbar layout). NIB_NO_UPDATE_CHECK is
// a hard override that wins over the saved auto-update preference.
func (s *Server) currentStatus() statusResponse {
	st := s.vaultStatus()
	st.Version = s.version
	st.Ghostscript = pdfops.GhostscriptAvailable()
	st.HEIF = pdfops.HEIFAvailable()
	st.Scanner = pdfops.ScannerAvailable()
	st.SVGExport = pdfops.PdftocairoAvailable()
	st.Browser = pdfops.BrowserAvailableNow() // never starts a browser on a page load (/pending 942)
	st.LibreOffice = pdfops.LibreOfficeAvailable()
	st.Formats = formatViews()
	envAllows := os.Getenv("NIB_NO_UPDATE_CHECK") == ""
	st.UpdateCheckLocked = !envAllows
	st.AutoUpdate = envAllows
	if v := s.unlockedVault(); v != nil {
		set := v.Settings()
		st.Appearance = set.Appearance
		st.CardHue = set.CardHue
		st.ViewLayout = set.ViewLayout
		st.ReadAloudVoice = set.ReadAloudVoice
		st.AssistantEndpoint, st.AssistantModel = assistantEndpointOf(set), set.AssistantModel
		st.AssistantKeySet = set.AssistantKey != ""
		st.AssistantMinutes = assistant.Minutes(set.AssistantMinutes)
		st.ReadAloudRate = set.ReadAloudRate
		if set.Advanced != nil {
			st.Advanced = &advancedStatus{
				Ceremony:   set.Advanced.Ceremony,
				Discovery:  set.Advanced.Discovery,
				Rendezvous: set.Advanced.Rendezvous,
				Timestamp:  set.Advanced.Timestamp,
				Assistant:  set.Advanced.Assistant,
			}
		}
		st.HiddenModes = shownHiddenModes(set.HiddenModes)
		place := downloadDir(set)
		st.DownloadDir, st.DownloadDirFrom, st.DownloadDirBrowser = place.Dir, place.From, place.Browser
		st.DownloadDirSet = set.DownloadDir
		st.RecentHighlightColors = set.RecentHighlightColors
		st.PinnedColors = set.PinnedColors
		st.MarkupStyles = set.MarkupStyles
		if set.DisableAutoUpdate {
			st.AutoUpdate = false
		}
	}
	return st
}

func (s *Server) vaultStatus() statusResponse {
	if s.unlockedVault() != nil {
		// **No CSRF token here** (ADR-053, `/pending 685`): this route answers any loopback caller,
		// curl included, so a token served here was a token served to every process on the machine.
		return statusResponse{State: "ready"}
	}
	if !vault.Exists(s.configDir) {
		return statusResponse{State: "setup", Candidates: sshkey.Candidates(), DefaultKeyPath: sshkey.DefaultNewKeyPath()}
	}
	if vault.NeedsMigration(s.configDir) {
		return statusResponse{State: "migrate", Candidates: sshkey.Candidates(), DefaultKeyPath: sshkey.DefaultNewKeyPath()}
	}
	_, openErr := vault.OpenSSH(s.configDir)
	// A vault that is present and cannot be read is its own state (/pending 502). It read as
	// "key-missing", whose screen asks the user to find a key — which was never the problem, and
	// which no key they find can fix. Nothing is offered that touches the file: it may be the only
	// copy of the signing identity, and a corrupt file is still a file someone can recover.
	if errors.Is(openErr, vault.ErrUnreadable) {
		return statusResponse{State: "vault-unreadable", Problem: openErr.Error(), VaultPath: vault.Path(s.configDir)}
	}
	// The SSH key opened its slot and the post-quantum key file was not there, or not this vault's (ADR-251): its own
	// state, naming the file, because "key missing" would send the user looking for a key that was just found.
	var pqMiss *vault.PQKeyMissingError
	if errors.As(openErr, &pqMiss) {
		return statusResponse{State: "pq-key-missing", PQKeyFile: pqMiss.Path, PQKeyWrong: pqMiss.Wrong}
	}
	keyPath := ""
	if slots, err := vault.Slots(s.configDir); err == nil && len(slots) > 0 {
		keyPath = slots[0].KeyPath
	}
	// An enrolled key that's present but passphrase-protected is "key-locked" (the
	// UI offers a passphrase prompt), distinct from a genuinely missing key. The
	// re-attempt is cheap: parsing an encrypted key fails fast, before any decrypt.
	state := "key-missing"
	if errors.Is(openErr, vault.ErrKeyLocked) {
		state = "key-locked"
	}
	return statusResponse{State: state, KeyPath: keyPath}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.ensureUnlocked()
	writeJSON(w, s.currentStatus())
}

// --- enroll / migrate --------------------------------------------------------

type enrollRequest struct {
	Mode     string `json:"mode"`    // "use" | "create"
	KeyPath  string `json:"keyPath"` // existing key to use, or where to create one
	Password string `json:"password"`
}

// writeKeyPrepError reports a failure to prepare the enrollment key. A path that
// already holds a key gets a clear "choose another" message rather than a raw
// os error, since the fix is for the user to pick a different name or location.
func writeKeyPrepError(w http.ResponseWriter, keyPath string, err error) {
	if errors.Is(err, os.ErrExist) {
		httpError(w, http.StatusConflict, "a key already exists at "+keyPath+" — pick a different location or name")
		return
	}
	httpError(w, http.StatusBadRequest, "could not prepare key: "+err.Error())
}

// normalizeKeyPath turns a user-supplied key location into one that will still
// mean the same thing on the next launch: it expands a leading "~" (reusing the
// same expander the folder browser uses, which accepts "~\" as well as "~/") and
// then requires the result be absolute.
//
// The absolute requirement is the point, not a formality. A relative path is
// resolved against the process's working directory, which is a property of how
// the app was started rather than of the machine — on Windows an Explorer
// double-click, an "Open with", and a shortcut each give a different one. A key
// written relative to one of those is not found by the next launch, and the vault
// it unlocks is then unopenable. Observed before this guard existed: enrolling
// with "~/.ssh/id_ed25519" created a directory literally named "~" beside the
// working directory, and the vault recorded that as the key's home.
func normalizeKeyPath(p string) (string, error) {
	p = expandHome(strings.TrimSpace(p))
	if p == "" {
		return "", errors.New("key path required")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("key path must be absolute, not %q — a relative path is "+
			"resolved against wherever Nib happened to be started, so the key would not "+
			"be found next time", p)
	}
	return filepath.Clean(p), nil
}

// resolveKey prepares the public-key line and key path for enrollment.
func resolveKey(mode, keyPath string) (pubLine, path string, err error) {
	switch mode {
	case "create":
		if strings.TrimSpace(keyPath) == "" {
			keyPath = sshkey.DefaultNewKeyPath()
		}
		target, err := normalizeKeyPath(keyPath)
		if err != nil {
			return "", "", err
		}
		pub, err := sshkey.Generate(target)
		return pub, target, err
	case "use":
		target, err := normalizeKeyPath(keyPath)
		if err != nil {
			return "", "", err
		}
		pub, err := sshkey.PublicKeyLine(target)
		return pub, target, err
	default:
		return "", "", errors.New("unknown mode")
	}
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if vault.Exists(s.configDir) {
		httpError(w, http.StatusConflict, "already set up")
		return
	}
	req, ok := decodeEnroll(w, r)
	if !ok {
		return
	}
	pubLine, keyPath, err := resolveKey(req.Mode, req.KeyPath)
	if err != nil {
		writeKeyPrepError(w, keyPath, err)
		return
	}
	if _, err := vault.Create(s.configDir, pubLine, keyPath); err != nil {
		httpError(w, http.StatusInternalServerError, "could not create vault")
		return
	}
	s.ensureUnlocked()
	writeJSON(w, s.currentStatus())
}

func (s *Server) handleMigrate(w http.ResponseWriter, r *http.Request) {
	if !vault.NeedsMigration(s.configDir) {
		httpError(w, http.StatusConflict, "nothing to migrate")
		return
	}
	req, ok := decodeEnroll(w, r)
	if !ok {
		return
	}
	// The key is prepared inside Migrate, after the password has opened the vault (/pending 1026):
	// prepared here, a "create" migration refused for a wrong password left its new key on disk
	// and the retry was refused as "a key already exists".
	key := func() (string, string, error) { return resolveKey(req.Mode, req.KeyPath) }
	var prep *vault.KeyPrepError
	if _, err := vault.Migrate(s.configDir, req.Password, key); err != nil {
		switch {
		case errors.As(err, &prep):
			writeKeyPrepError(w, prep.Path, prep.Err)
		case errors.Is(err, vault.ErrWrongPassword):
			httpError(w, http.StatusUnauthorized, "wrong password")
		default:
			vaultWriteFailed(w, err, http.StatusInternalServerError, "migration failed")
		}
		return
	}
	s.ensureUnlocked()
	writeJSON(w, s.currentStatus())
}

// handleUnlock unlocks a vault whose enrolled SSH key is passphrase-protected,
// using the passphrase the user supplied. Like enroll/migrate it runs pre-unlock,
// and like every route but three it is behind `requireSession` (ADR-054): the token
// is the page's from launch, independent of the vault, so "before the vault opens" is
// not "before there is a credential". The passphrase is used only to decrypt the key
// in memory for this unlock and is never persisted.
func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// Under setupMu, as every open of the vault file is: handleVaultImport replaces the file under
	// it, and an open of the OLD file adopted after the import would write it back (/pending 731).
	s.setupMu.Lock()
	v, err := vault.OpenSSHWithPassphrase(s.configDir, []byte(req.Passphrase))
	if err == nil {
		s.adoptVault(v)
	}
	s.setupMu.Unlock()
	if err != nil {
		if errors.Is(err, vault.ErrWrongPassphrase) {
			httpError(w, http.StatusUnauthorized, "wrong passphrase")
			return
		}
		if errors.Is(err, vault.ErrPQKeyMissing) {
			// The passphrase opened the SSH key; the file it names is what is missing (ADR-251).
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
		httpError(w, http.StatusBadRequest, "could not unlock")
		return
	}
	writeJSON(w, s.currentStatus())
}

// handleRepoint is the way out of `key-missing` when the key still exists but not where
// the vault recorded it — the case that bites on Windows, where the CWD differs between an
// Explorer double-click, an "Open with", and a shortcut, so a relative path recorded at
// enrollment resolves differently every launch.
//
// Pre-unlock, exactly like unlock and enroll, and behind `requireSession` like them (ADR-054):
// the session token exists from launch, before the vault opens. It grants nothing a session
// holder does not already have — unlocking still requires possessing a private key that
// unwraps a slot.
func (s *Server) handleRepoint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		KeyPath    string `json:"keyPath"`
		Passphrase string `json:"passphrase"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// Normalized through the SAME function enrollment uses, which is the point: a
	// recovery that accepted a relative or `~`-prefixed path would write back exactly the
	// kind of path that caused this state.
	keyPath, err := normalizeKeyPath(req.KeyPath)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	var pass []byte
	if req.Passphrase != "" {
		pass = []byte(req.Passphrase)
	}
	// Under setupMu for handleUnlock's reason.
	s.setupMu.Lock()
	v, err := vault.OpenSSHAt(s.configDir, keyPath, pass)
	if err == nil {
		s.adoptVault(v)
	}
	s.setupMu.Unlock()
	if err != nil {
		switch {
		case errors.Is(err, vault.ErrWrongPassphrase):
			httpError(w, http.StatusUnauthorized, "wrong passphrase for that key")
		case errors.Is(err, vault.ErrKeyLocked):
			httpError(w, http.StatusUnauthorized, "that key is passphrase-protected — enter its passphrase")
		case errors.Is(err, vault.ErrKeyMissing):
			// Deliberately specific: "no such file" and "that key does not open this
			// vault" are different problems with different next steps, and one message
			// covering both sends the user to the wrong one.
			if _, sterr := os.Stat(keyPath); sterr != nil {
				httpError(w, http.StatusBadRequest, "no key file at "+keyPath)
				return
			}
			httpError(w, http.StatusUnauthorized, "that key does not open this vault — it is sealed to a different key")
		default:
			// A vault another running Nib is writing is busy, not a key that does not open it (ADR-154).
			vaultWriteFailed(w, err, http.StatusBadRequest, "could not unlock with that key")
		}
		return
	}
	writeJSON(w, s.currentStatus())
}

// handlePQKey is the way out of `pq-key-missing` (ADR-251), as handleRepoint is of `key-missing`: the user points at
// a copy of the vault's post-quantum key file. `vault.OpenSSHWithPQFile` checks it is this vault's, copies it beside
// the SSH key that opens the vault, never over a file already there, and opens it. Pre-unlock and behind
// `requireSession`, as handleRepoint: it grants nothing, because the file alone opens nothing.
func (s *Server) handlePQKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	path, err := normalizeKeyPath(req.Path)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Under setupMu for handleUnlock's reason.
	s.setupMu.Lock()
	v, err := vault.OpenSSHWithPQFile(s.configDir, path, nil)
	if err == nil {
		s.adoptVault(v)
	}
	s.setupMu.Unlock()
	if err != nil {
		var miss *vault.PQKeyMissingError
		switch {
		case errors.As(err, &miss) && miss.Path == path && !miss.Wrong:
			httpError(w, http.StatusBadRequest, "no file at "+path)
		case errors.As(err, &miss) && miss.Path == path:
			httpError(w, http.StatusBadRequest, "that file is not this vault's post-quantum key file")
		case errors.Is(err, vault.ErrKeyLocked):
			httpError(w, http.StatusUnauthorized, "the SSH key that opens this vault is passphrase-protected — unlock with its passphrase first")
		case errors.Is(err, vault.ErrKeyMissing):
			httpError(w, http.StatusBadRequest, "Nib cannot find the SSH key this vault is sealed to")
		default:
			httpError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	writeJSON(w, s.currentStatus())
}

func decodeEnroll(w http.ResponseWriter, r *http.Request) (enrollRequest, bool) {
	var req enrollRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	return req, true
}

// --- vault backup / restore --------------------------------------------------

// handleVaultExport streams the (encrypted) vault file for backup.
func (s *Server) handleVaultExport(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(vault.Path(s.configDir))
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not read vault")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="vault.nib"`)
	_, _ = w.Write(raw)
}

// handleVaultImport replaces the vault with an uploaded backup, then re-attempts
// unlock.
//
// The write below is destructive and has no undo — it overwrites the live vault in
// place — so vault.Validate is not a formality here but the only thing standing
// between a mis-picked file and the permanent loss of the signing identity. It
// proves the backup is openable ON THIS MACHINE before the overwrite, and its
// message is passed through rather than flattened: "sealed to a key this machine
// does not have" and "predates SSH-key sealing" send the user somewhere different,
// and the generic refusal this used to return sent them nowhere.
func (s *Server) handleVaultImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		httpError(w, http.StatusBadRequest, "could not read upload")
		return
	}
	if err := vault.Validate(raw); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	// **The open vault is retired in the same step as its file is replaced** (/pending 731).
	// Dropping `s.vault` alone left the old value alive in every holder that took it earlier — a
	// request's `vaultFrom(r)`, a delivery round, a close-out sweep — and the first of them to save
	// wrote the old contents back over the import. `vault.Replace` takes the old vault's lock
	// around the write and refuses its every later save.
	//
	// Under `setupMu`, which is what every open of the vault file runs under (`ensureUnlocked`), so
	// the vault read here is the only live one and none can be opened from the old file between
	// the read and the write. Read under it rather than taken from `vaultFrom(r)`: a second import
	// racing this one would otherwise retire the vault the FIRST import replaced, and leave live
	// the one opened from it.
	s.setupMu.Lock()
	err = vault.Replace(vault.Path(s.configDir), s.unlockedVault(), raw)
	if err == nil {
		s.mu.Lock()
		s.vault = nil
		s.mu.Unlock()
	}
	s.setupMu.Unlock()
	if err != nil {
		vaultWriteFailed(w, err, http.StatusInternalServerError, "could not write vault")
		return
	}
	s.ensureUnlocked()
	writeJSON(w, s.currentStatus())
}
