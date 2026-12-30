// Package vault is Nib's encrypted local store. A single file holds the
// user's signing identity, image library, autofill profile, and recent files,
// encrypted at rest with a random content key.
//
// That content key is sealed ("wrapped") to the user's SSH public key via age
// and stored in a key slot; at startup it is unwrapped with the matching SSH
// private key, so the vault unlocks with no password. There is no password —
// losing the SSH key means the vault is unrecoverable, by design.
package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"nib/internal/atomicfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nib/internal/sshkey"

	"golang.org/x/crypto/argon2"
)

// fileName is the vault's on-disk name within the app config directory.
const fileName = "vault.nib"

const keyLen = 32 // AES-256 content key

var (
	// ErrNotFound: no vault file at the given location.
	ErrNotFound = errors.New("no vault")
	// ErrUnreadable: a vault file is present and cannot be read — unreadable, corrupt, or written
	// by a newer Nib. Distinct from ErrKeyMissing so status can say which (/pending 502): a corrupt
	// vault reported as a missing key sent the user looking for a key that was never the problem.
	ErrUnreadable = errors.New("the vault file cannot be read")
	// ErrKeyMissing: a vault exists but no enrolled SSH key could unlock it
	// (the private key file is missing, moved, or doesn't match).
	ErrKeyMissing = errors.New("ssh key unavailable")
	// ErrKeyLocked: the enrolled key file is present but passphrase-protected, so
	// promptless unlock can't proceed — the caller should prompt for a passphrase
	// and retry via OpenSSHWithPassphrase. Distinct from ErrKeyMissing so the UI
	// offers a passphrase prompt rather than "key not found".
	ErrKeyLocked = errors.New("ssh key is passphrase-protected")
	// ErrWrongPassphrase: a passphrase was supplied but didn't decrypt the key.
	ErrWrongPassphrase = errors.New("wrong passphrase")
	// ErrNeedsMigration: the vault is the old password format.
	ErrNeedsMigration = errors.New("vault needs migration")
	// ErrWrongPassword: migration was given the wrong old password.
	ErrWrongPassword = errors.New("wrong password")
	// ErrKeyExists: the public key is already an authorized key.
	ErrKeyExists = errors.New("key already authorized")
	// ErrNoSuchKey: no enrolled slot matches the public key.
	ErrNoSuchKey = errors.New("no such authorized key")
	// ErrLastKey: refused to remove the only authorized key (would orphan the vault).
	ErrLastKey = errors.New("cannot remove the only authorized key")
	// ErrCurrentKey: refused to remove the key this session unlocked with.
	ErrCurrentKey = errors.New("cannot remove the key in use this session")
	// ErrBadKey: the public-key line could not be parsed.
	ErrBadKey = errors.New("invalid public key")
	// ErrKeyNotSealable: removing an authorized key was refused, and nothing was changed, because
	// one of the keys that STAY could not be sealed to. See RemoveKey.
	ErrKeyNotSealable = errors.New("no key was removed, because the vault cannot be sealed to one of the keys that stay")
	// ErrKeyChanged: the vault file on disk is under a newer content key than the one this value
	// holds — another running Nib removed an authorized key — so nothing was written. See
	// beforeReplacing.
	ErrKeyChanged = errors.New("another running Nib removed an authorized key from this vault, so " +
		"the change was not stored; close and reopen Nib")
	// ErrChangedElsewhere: the vault file on disk is not one this value can read — another running
	// Nib replaced it with a different vault (an imported backup), or it is damaged — so nothing
	// was written over it. See refresh.
	ErrChangedElsewhere = errors.New("another running Nib replaced this vault with one this " +
		"window has not opened, so the change was not stored; close and reopen Nib")
	// ErrReadOnlyImage: refused to modify a built-in (binary-shipped) image.
	ErrReadOnlyImage = errors.New("built-in image is read-only")
)

// Slot seals the content key to one SSH key. Multiple slots (one per key/machine)
// can unlock the same vault; for now Nib enrolls a single key.
type Slot struct {
	PubKey  string `json:"pubKey"`  // authorized_keys line
	KeyPath string `json:"keyPath"` // private key path used to unwrap at startup
	Wrapped []byte `json:"wrapped"` // age-wrapped content key
}

// envelope is the on-disk JSON. v2 stores the content ciphertext plus SSH slots;
// the KDF field is retained only so an old v1 (password) vault still parses for
// one-time migration.
//
// Gen counts how many times the content key has been replaced (ADR-144). It is NOT a format change:
// a build that predates it ignores the key when reading (encoding/json drops what it does not
// know) and omits it when writing, and a file without it reads as generation 0 — which is also
// what a vault whose key has never been replaced writes, so such a file is the shape it always was.
type envelope struct {
	Version int    `json:"version"`
	Gen     uint64 `json:"gen,omitempty"`
	Nonce   []byte `json:"nonce"`
	Cipher  []byte `json:"cipher"`
	SSH     []Slot `json:"ssh,omitempty"`
	KDF     *kdf   `json:"kdf,omitempty"` // v1 only
	// PQ is the vault's post-quantum recipient (ADR-251): set, the file is version 3 and every slot is sealed inside
	// its layer. LAST, after the fields headOf reads from the file's first bytes: a 1,959-character recipient ahead of
	// `nonce` would push the nonce out of generationHead and silently turn the stale-copy check off.
	PQ string `json:"pq,omitempty"`
}

// kdf is the v1 password key-derivation, kept for migration reads.
type kdf struct {
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	Salt    []byte `json:"salt"`
}

func (k kdf) deriveKey(password string) []byte {
	return argon2.IDKey([]byte(password), k.Salt, k.Time, k.Memory, k.Threads, keyLen)
}

// The bounds a v1 file's parameters are held to before they are run (/pending 991): argon2 panics on a zero time or
// thread count, and a memory figure is a uint32 of KiB — up to 4 TiB, allocated at once. Far above any figure a build
// wrote, far below what takes the machine down.
const (
	maxKDFTime   = 64
	maxKDFMemory = 4 << 20 // KiB: 4 GiB
)

// errKDFParameters is a v1 file whose key-derivation parameters are outside the bounds above.
var errKDFParameters = errors.New("the old vault's password settings are outside what Nib will run, so it was not opened")

func (k kdf) bounded() error {
	if k.Time < 1 || k.Time > maxKDFTime || k.Threads < 1 || k.Memory < 8*uint32(k.Threads) || k.Memory > maxKDFMemory {
		return errKDFParameters
	}
	return nil
}

// Image is a stored library image (a signature, logo, etc.).
type Image struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	MIME string `json:"mime"` // "image/png" or "image/jpeg"
	Data []byte `json:"data"`
}

// Identity is the user's self-signed PDF-signing certificate and private key.
type Identity struct {
	CertPEM []byte `json:"cert"`
	KeyPEM  []byte `json:"key"`
}

// PinnedPeer is another Nib identity the user has pinned out-of-band by its
// SHA-256 SPKI fingerprint (see sign.Fingerprint), so that peer's signatures
// and co-signing sessions can be recognized. Label is a human name for it.
type PinnedPeer struct {
	Fingerprint []byte `json:"fingerprint"`
	Label       string `json:"label,omitempty"`
	// Ceremonies are the ids of the ceremonies that created this pin, or empty for one the
	// user made themselves (D29).
	//
	// It exists so an invitation's pins can be taken away again. Consuming an invitation pins
	// the parties it needs — people the user has never met and may never meet again — and
	// without a scope those strangers stay in the peer list for good. A pin the user made has
	// no ceremony and survives every prune.
	//
	// **A SET, not one id, and that is a measured fix rather than generality (P07.S02b).** It
	// was a single string, and a second ceremony naming a party the first had already pinned
	// left the pin scoped to the FIRST — so finishing or declining ceremony A unpinned a peer
	// ceremony B still needed, and B's next arm failed with "that peer isn't pinned". Measured
	// before the change: two AddCeremonyPeer calls for one fingerprint left `ceremony-A`, and
	// pruning A removed the pin outright. The same counterparty across two matters is the
	// ordinary case for this product's user, not an exotic one.
	//
	// **No migration, and that is a fact about the field rather than an assumption.**
	// `AddCeremonyPeer` had zero production callers until this slice, so no vault anywhere
	// carries a ceremony-scoped pin and there is nothing to carry forward. `contentsVersion`
	// moves so an older build refuses the payload rather than silently dropping the key — which
	// would turn every ceremony pin into a permanent one, the exact harm D29 exists to prevent.
	Ceremonies []string `json:"ceremonies,omitempty"`
}

// MarkupStyle is one markup tool's remembered style (`/pending 930`). Every field is optional.
type MarkupStyle struct {
	Color     string  `json:"color,omitempty"`     // #rrggbb
	Thickness float64 `json:"thickness,omitempty"` // Draw
	Opacity   float64 `json:"opacity,omitempty"`   // Draw, 0.05-1
	Size      float64 `json:"size,omitempty"`      // Text, points
}

// Settings holds the user's togglable UI preferences. Zero values are the
// defaults: an empty Appearance means the dark theme and a false
// DisableAutoUpdate means the startup update check runs — so an older vault that
// predates this struct keeps the prior behaviour with no migration.
//
// A vault written before v1.109.1 also carries a "toolbarStyle" key. It is ignored:
// encoding/json drops unknown fields, and the next Save writes the struct without
// it. Nothing is lost, because nothing ever read it — the menus/toolbar/both layout
// switch was validated here and in the settings route and was never built in the
// client, so no vault holds a value a user chose.
type Settings struct {
	Appearance            string   `json:"appearance,omitempty"`            // "dark" (Mocha, default) | "light" (Latte); an older vault may hold "frappe"/"macchiato", read as dark
	CardHue               string   `json:"cardHue,omitempty"`               // "" / "all" (the six-accent rotation) | one of blue|mauve|green|peach|red|yellow, that hue at stepped tints
	DisableAutoUpdate     bool     `json:"disableAutoUpdate,omitempty"`     // skip the startup update check
	RecentHighlightColors []string `json:"recentHighlightColors,omitempty"` // last-used highlight colors, newest first (#rrggbb)
	// PinnedColors are the colours the user keeps beside the recent ones (#rrggbb, `/pending 930`): the recent list
	// rotates, so a house colour falls off it after five other picks. Additive and `omitempty`, like the field above.
	PinnedColors []string `json:"pinnedColors,omitempty"`
	// MarkupStyles is what each markup tool was last set to — colour, and for Draw its thickness and opacity, for Text
	// its size — so a tool starts where it was left (`/pending 930`). Keyed by tool: HIGHLIGHT, INK, FREETEXT, border,
	// shape. A value of zero is "never set", and the client then leaves pdf.js's own default alone.
	MarkupStyles map[string]MarkupStyle `json:"markupStyles,omitempty"`
	// ViewLayout is how pages are laid out: "" / "pages" (discrete pages, the default) |
	// "continuous" (pages joined into one strip).
	//
	// **A preference about how you read, so it is global here rather than per document** — the
	// same class as Appearance. Scale and scroll position stay per view (ADR-002), because those
	// are facts about one document; "do I want page breaks drawn" is not.
	//
	// **Empty means the default and the default is `pages`**, which is why nothing writes
	// "pages" — an absent key and a standard layout are one state, so a build that does not know
	// this field drops it on re-save and the user lands back on the default rather than on a
	// layout they never chose. Every field in this struct is `omitempty` and `Contents.Version`
	// records why that matters.
	ViewLayout string `json:"viewLayout,omitempty"`
	// ReadAloudVoice is the name of the voice read-aloud uses, and ReadAloudRate its speed (/pending
	// 482). Empty and 0 are the browser's default voice and speed — the absence-is-default rule
	// ViewLayout states, and for its reason. A name the machine does not have is not an error: the
	// voice list belongs to the browser, so the client falls back to the default and still speaks.
	// No `contentsVersion` bump: an older build that drops these keys returns the user to the default
	// voice, which is the harmless class, not the ceremony-secrets class the version exists for.
	ReadAloudVoice string `json:"readAloudVoice,omitempty"`
	// AssistantEndpoint and AssistantModel are where the local model server answers and which model it runs
	// (/pending 905, ADR-258). Empty endpoint is `assistant.DefaultEndpoint` (Ollama's); empty model is "not chosen".
	AssistantEndpoint string `json:"assistantEndpoint,omitempty"`
	AssistantModel    string `json:"assistantModel,omitempty"`
	// AssistantKey is a provider's API key for the assistant (ADR-259), "" for none. It lives here because the vault
	// is encrypted; the window is told only whether one is set (`assistantKeySet`), never the key.
	AssistantKey string `json:"assistantKey,omitempty"`
	// AssistantMinutes is how long a question waits for the model's answer; 0 is `assistant.DefaultMinutes`.
	AssistantMinutes int     `json:"assistantMinutes,omitempty"`
	ReadAloudRate    float64 `json:"readAloudRate,omitempty"`
	// DownloadDir is the folder a downloaded update is written to (ADR-102). Empty — the default and
	// the absence, per ViewLayout's rule — means "wherever the browser Nib's window runs in downloads
	// to". Stored absolute and cleaned; the server checks it is still a folder each time it is used,
	// and a build that drops the key returns the user to the browser's folder.
	DownloadDir string `json:"downloadDir,omitempty"`
	// HiddenModes are the main-menu tabs this user has switched OFF (ADR-036). Empty means every
	// mode shows, which is the default and the absence, per ViewLayout's rule above.
	//
	// **It stores HIDDEN, not VISIBLE, and that is the opposite choice to `Advanced` below.**
	// Both are picking the polarity whose DROPPED key degrades safely, and the safe direction is
	// not the same: `Advanced` stores enabled so that a lost key leaves four network-touching
	// features off, and this stores hidden so that a lost key leaves every mode REACHABLE. Store
	// "visible" instead and an older build that drops the key makes the whole menu disappear —
	// including Settings, which is where the switch that would undo it lives.
	//
	// **Not a pointer, unlike `Advanced`.** There is no seeding step here and no second writer, so
	// "never asked" and "asked, and nothing is hidden" need not be distinguishable: both mean show
	// everything, and they mean it for the same reason.
	//
	// The server refuses an id that is not a mode, and refuses `settings` outright — see
	// `hideableModes`. A vault holding an id a later build retires is harmless: the client hides
	// what it finds and ignores what it does not.
	HiddenModes []string `json:"hiddenModes,omitempty"`
	// Advanced is which of the exotic subsystems are switched ON.
	//
	// **A POINTER, and that is the whole design.** Dan's rule is *default off*, so the four bools
	// below are all false by default and all `omitempty` — meaning "everything off" and "never
	// configured" would be byte-identical inside the struct, and the one-time seeding at `SeedAdvanced`
	// could not tell a user who switched everything off from a vault that has never been asked.
	// A nil pointer is "never asked"; a non-nil one — even `{}` — is a set of choices somebody made.
	//
	// **It stores ENABLED, never DISABLED, which is the opposite polarity to `DisableAutoUpdate`
	// above and for the same reason.** `Contents.Version` records that an older build drops keys it
	// does not know when it re-saves. A dropped `advanced` therefore degrades to nil, which the seed
	// then resolves to the DEFAULT — off, plus whatever is live. Store "disabled" instead and the
	// same dropped key silently turns four network-touching features ON.
	Advanced *Advanced `json:"advanced,omitempty"`
}

// Advanced names the four subsystems the advanced-features switch governs.
//
// They are the surface that makes Nib more than a PDF editor, and each one is a thing that reaches
// the network or the local link. **Off has to mean the function stops, not that its button is
// hidden** — the panel-hiding is the second half and never the whole of it.
type Advanced struct {
	// Ceremony gates convening, accepting, and the arm sweep that keeps a proceeding live.
	Ceremony bool `json:"ceremony,omitempty"`
	// Discovery gates the link-local announcer — the socket, not the panel.
	Discovery bool `json:"discovery,omitempty"`
	// Rendezvous gates the public DHT: the lazy bootstrap ADR-011 made the single door.
	Rendezvous bool `json:"rendezvous,omitempty"`
	// Timestamp gates OpenTimestamps **in the app**.
	//
	// It cannot gate `nib timestamp` or `nib watch`: those run headless with no vault to read the
	// setting from, and a subcommand somebody typed is already an explicit act rather than
	// something the product does on their behalf. Stated rather than fixed, because a switch whose
	// scope is unwritten reads as broken the first time someone tests it from a shell.
	Timestamp bool `json:"timestamp,omitempty"`
	// Assistant gates the local-model assistant (/pending 905, ADR-258): off unless switched on, never seeded on. It
	// talks only to a model server on this computer, but it sends a document's text to another program, so it is the
	// user's act and nothing else's.
	Assistant bool `json:"assistant,omitempty"`
}

// ExternalSigner is an imported PKCS#12 signing identity (the user's own /
// CA-issued certificate) used ONLY for solo Finalize signing — never as the peer
// identity (which stays the native self-signed key). The .p12 is stored exactly
// as imported (still passphrase-encrypted); the passphrase is supplied per sign
// and never persisted, so the private key is never at rest in decrypted form.
// CertPEM holds the public certificate, captured at import for display.
//
// A vault written before /pending 863 also holds a `chain` key here — the bundle's CA certificates,
// which nothing ever read: signing takes the chain from the bundle. It is not decoded, a vault is not
// rewritten to drop it, and the payload version did not move for it; the next ordinary save leaves it
// out (`TestAVaultHoldingTheRemovedChainStillOpensListsAndSigns`).
type ExternalSigner struct {
	P12     []byte `json:"p12"`
	CertPEM []byte `json:"cert"`
}

// CeremonySecret is one party's invitation secret, held by the CONVENER.
//
// # Why the convener holds N-1 secrets at rest at all
//
// A recipient's invitation travels in the arm request and is never persisted —
// `internal/server`'s sessionArmRequest says so at the line, and that reasoning is
// unchanged. This is the other side: the convener MINTS every party's secret and is the only
// one who can re-issue an invitation. Before P07.S02a those secrets existed in exactly one
// HTTP response, so closing the tab made the ceremony unrecoverable rather than merely
// stalled. They go in the vault, sealed to the user's SSH key, because that is where the
// signing key and the pinned peers already live and D29 puts key material there rather than
// beside ordinary files in ~/nib.
type CeremonySecret struct {
	// Ceremony is the record's 32-hex id.
	Ceremony string `json:"ceremony"`
	// Fingerprint is the party's SHA-256 SPKI as RAW BYTES.
	//
	// Bytes, not the hex string, and it matters: a map or a string key reintroduces the
	// case predicate that P07.S02 spent a slice making unrepresentable, at a NEW site where
	// nothing compares it against a signed copy. `bytes.Equal` has one answer.
	Fingerprint []byte `json:"fingerprint"`
	// Secret is the 32 bytes the rendezvous and the record encryption are derived from.
	//
	// **A channel binding would be derived from it too and is not**: the mechanism was built,
	// never called, and DELETED at v1.129.3 (`/pending 442`). Listing it here read as though the
	// binding were live, and it never has been — everything keyed on this secret is keyed on the
	// SAME pasted invitation, which is why the spoken check is what anchors the channel and not
	// this.
	Secret []byte `json:"secret"`
}

// CeremonyInvitation is an invitee's own invitation, kept so a restarted Nib can re-arm for a
// ceremony without the user finding the email again (P08.S01, D24).
//
// # Why the TEXT and not the parsed struct
//
// `ceremonyFor` takes the text and nothing else (`internal/server/ceremonyid.go:657`), so storing
// it means a re-arm walks the same door a fresh paste walks, through `ParseInvitation`, with every
// version, checksum and roster-cap check re-run. Storing the parsed `Invitation` instead would mean
// re-encoding it on the way out — which is the shape that produced a live defect: the re-issue route
// rebuilds an `Invitation` field by field and forgets `Intent`, so every invitation it emits is
// refused at the recipient's arrival gate. A stored struct makes every future field a second place
// to remember. A stored string cannot forget one.
//
// # Why the vault and not the mirror
//
// The text CONTAINS the invitation secret, and D29 puts key material in the vault rather than in
// `~/nib/ceremonies/`, which is ordinary files under the user's home. It could not go in the mirror
// anyway: a mirror needs a Record, and an invitee holds none until the document reaches its hop.
type CeremonyInvitation struct {
	// Ceremony is the record's 32-hex id — the same key `CeremonySecret` uses.
	Ceremony string `json:"ceremony"`
	// Invitation is the encoded invitation text, exactly as `ParseInvitation` accepted it.
	Invitation string `json:"invitation"`
}

// Contents is the decrypted vault payload.
type Contents struct {
	// Version is what this build wrote into the PAYLOAD, distinct from the envelope's.
	//
	// **Added 2026-08-24 (P07.S02a), and the envelope's gate does not reach here.**
	// checkEnvelopeVersion refuses a vault whose ENVELOPE is newer, and its comment explains
	// exactly why that matters: encoding/json discards unknown keys, so an older build that
	// opens and re-saves silently drops everything it does not know. That reasoning applies
	// word for word to Contents, which had no version at all — measured: a payload carrying a
	// `ceremonySecrets` key opens on a build that lacks the field, and one AddRecent (i.e.
	// opening any PDF) rewrites the file without it.
	//
	// Harmless while the only unknown fields were things nobody read. Not harmless now: the
	// secrets below are the only copy, and losing them makes a ceremony unrecoverable —
	// which is the precise state S02a exists to prevent.
	Version        int               `json:"version,omitempty"`
	Images         []Image           `json:"images,omitempty"`
	Recent         []string          `json:"recent,omitempty"` // recent file paths, newest first
	Identity       *Identity         `json:"identity,omitempty"`
	ExternalSigner *ExternalSigner   `json:"externalSigner,omitempty"`
	Profile        map[string]string `json:"profile,omitempty"` // autofill field name -> value
	Settings       Settings          `json:"settings,omitempty"`
	PinnedPeers    []PinnedPeer      `json:"pinnedPeers,omitempty"`
	// CeremonySecrets is a flat slice, mirroring PinnedPeers, not a map.
	//
	// A map would have to be keyed by a hex STRING (a []byte cannot be a map key), which is
	// the case predicate again; and a prune over a map-of-maps is a delete plus an
	// empty-parent sweep, two rules where a slice has one loop.
	CeremonySecrets []CeremonySecret `json:"ceremonySecrets,omitempty"`
	// CeremonyInvitations is this machine's own invitations, at most one per ceremony.
	//
	// A slice for `CeremonySecrets`' reasons, and keyed by ceremony alone rather than by
	// (ceremony, party): this holds the invitation THIS machine was given, and a machine is one
	// party. The convener's side is `CeremonySecrets`, which is keyed by party because a convener
	// mints one per invitee.
	CeremonyInvitations []CeremonyInvitation `json:"ceremonyInvitations,omitempty"`
	// CeremonyDraft is the convener's unfinished setup — roster, recital and deadline — before
	// `convene` writes anything signed (D4, P03.S02).
	//
	// **A single slot, because a draft has no ceremony id yet.** Every other store here is keyed
	// by one, which is what lets it be pruned by name; a draft is what exists *before* there is a
	// name, so it is one value and its clear is unconditional.
	//
	// **In the vault rather than under `~/nib/`, and the reason is residue.** An abandoned draft
	// records who the user was about to transact with and what they were about to agree. Beside
	// the documents that is plaintext; here it is encrypted at rest with everything else. It is
	// NOT key material, and D29 does not say the vault is only for that — this file already holds
	// the appearance and the recent highlight colours.
	CeremonyDraft string `json:"ceremonyDraft,omitempty"`
	// LastOpen is the file paths open when the last window closed, in tab order — what "Resume
	// last session" reopens (ADR-085). Paths only: a document with no file behind it and an
	// unsaved edit are both absent, and in the vault for `Recent`'s reason.
	LastOpen []string `json:"lastOpen,omitempty"`
}

// contentsVersion is what this build writes into Contents, and the highest it will open.
// contentsVersion is the vault payload's format version (D32).
//
// **2 as of P07.S02b:** `PinnedPeer.Ceremony` became `PinnedPeer.Ceremonies`, a set, so a pin two
// ceremonies both need survives either one ending. An older build would drop the unknown
// `ceremonies` key on its next ordinary save and leave every ceremony pin PERMANENT — the harm
// D29 exists to prevent — so the version moves and `checkContentsVersion` refuses rather than
// silently rewriting. Nothing is migrated because there is nothing to migrate: `AddCeremonyPeer`
// had no production caller before that slice, so no vault carries a scoped pin.
// **3 as of P08.S01:** `CeremonyInvitations` is new, and an older build would drop the unknown key
// on its next ordinary save — leaving an invitee that had accepted an invitation unable to re-arm
// after a restart, with nothing saying why. Same reasoning as 2, one field along. Nothing is
// migrated: the field is additive and its absence reads as "this machine has accepted nothing",
// which is true of every vault written before this build.
const contentsVersion = 3

// checkContentsVersion refuses a payload written by a NEWER Nib, for checkEnvelopeVersion's
// reason applied one layer in. A zero is a vault written before the field existed and is
// read as version 0, not refused: those payloads are this build's own.
func checkContentsVersion(v int) error {
	if v > contentsVersion {
		return fmt.Errorf("this vault's contents were written by a newer version of Nib "+
			"(payload format %d, this build understands %d) — update Nib rather than opening "+
			"it here, or anything the newer version stored will be dropped the next time "+
			"Nib saves", v, contentsVersion)
	}
	return nil
}

const maxRecent = 10

// Vault is an opened (decrypted) store. It holds the content key in memory so it
// can re-encrypt on save. A single process serves it to concurrent HTTP
// handlers, so mu guards every access to the mutable in-memory state (contents
// and ssh); accessors return copies so callers never share a live slice or map — DEEP copies, down
// to every `[]byte` a returned struct carries. `Images`, `BuiltinImages` and `Image` were the three
// that did not, and the sentence above was what said they should (/pending 567).
type Vault struct {
	mu      sync.Mutex
	path    string
	key     []byte // content key
	ssh     []Slot
	current string // PubKey of the slot that unlocked this session
	// opened is the path of the SSH key that unlocked this session ("" for one found in ~/.ssh by no recorded path):
	// a new post-quantum key file is written beside it (ADR-251).
	opened string
	// pq is the post-quantum recipient every slot is sealed inside ("" for a version-2 vault) and pqFile where this
	// session found or wrote its identity file. Guarded by mu.
	pq, pqFile string
	contents   Contents
	// builtinImages are signatures shipped in the binary, decrypted this session
	// from a built-in key. They appear in the library read-only and are never
	// persisted (Save writes only contents).
	builtinImages []Image
	// gen is the content key's generation — what the next save writes into the envelope — and
	// onDisk is the generation this value last read from the file or wrote to it. They differ only
	// between RemoveKey's apply and the save that follows it. save() refuses to replace a file whose
	// generation is above onDisk (ErrKeyChanged). Guarded by mu.
	gen    uint64
	onDisk uint64
	// unproven is true while key has never opened a file that is on disk: a vault just sealed, or
	// one whose key RemoveKey has just replaced. The next save proves the staged file opens with
	// key before it replaces anything, and clears this. Guarded by mu.
	unproven bool
	// replaced is set by Replace once another vault has been written over this one's file. From
	// then on save() refuses with ErrReplaced, so a holder of this value cannot write it back over
	// the import. Guarded by mu.
	replaced bool
	// seen is the nonce of the vault file this value last read or wrote. Every save draws a fresh
	// one, so a file whose nonce is not this is a file another process has written since, and the
	// next write reads it before changing anything (refresh, ADR-154). Guarded by mu.
	seen []byte
	// lock is the cross-process lock on the vault file, held from beginWrite (or persist) to the
	// end of that one write and nil otherwise. save() refuses without it. Guarded by mu.
	lock *fileLock
	// restores counts the times this value found an OLDER copy of the vault written over its file
	// and wrote the current one back, and restoredAt is when it last did (Unix nanoseconds). Both
	// are atomics so OlderCopyRestored costs no lock. In memory only: see restoreOverOlderCopy.
	restores   atomic.Int64
	restoredAt atomic.Int64
	// onRestore, when set, is called after each such restore. Guarded by mu.
	onRestore func()
}

// Path returns the vault file location within dir.
func Path(dir string) string { return filepath.Join(dir, fileName) }

// DefaultDir is where Nib keeps its vault, per-OS: ~/.config/nib,
// ~/Library/Application Support/nib, or %AppData%\nib.
//
// **Always absolute** (/pending 502). With no config directory resolvable (no $HOME and no
// $XDG_CONFIG_HOME, or no %AppData%) this fell back to ".", so the vault — the only copy of the
// signing identity — was created wherever the process happened to be started, and the next
// launch from anywhere else found none and offered first-run setup. The home directory is tried
// next; the last resort is still the working directory, but anchored once so every path derived
// from it in this process names the same place.
func DefaultDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		if home, herr := os.UserHomeDir(); herr == nil {
			base = filepath.Join(home, ".config")
		} else if abs, aerr := filepath.Abs("."); aerr == nil {
			base = abs
		} else {
			base = "."
		}
	}
	return filepath.Join(base, "nib")
}

// Exists reports whether a vault file is present in dir.
//
// A stranded Create placeholder is not a vault (/pending 502): see strandedPlaceholder.
func Exists(dir string) bool {
	fi, err := os.Stat(Path(dir))
	return err == nil && !strandedPlaceholder(fi)
}

// placeholderStale is how old a zero-byte vault file must be before it is taken for a placeholder
// whose Create never finished. Create holds its placeholder for the length of one seal and one
// write — milliseconds — so a minute cannot mistake an in-flight Create for an abandoned one.
const placeholderStale = time.Minute

// strandedPlaceholder reports whether fi is Create's O_EXCL placeholder left behind by a process
// that died between claiming the name and writing the vault.
//
// **Zero bytes is never a vault**: save() writes a JSON envelope, and WriteDurable replaces the file
// whole. Before this a crash inside that window left the empty file for good — Exists called it a
// vault, readEnvelope called it corrupt, status reported "key-missing" and enrol answered 409, so
// the only way out was deleting a file the user has never heard of. Self-healing: it degrades to
// first-run setup instead.
func strandedPlaceholder(fi os.FileInfo) bool {
	return fi.Mode().IsRegular() && fi.Size() == 0 && time.Since(fi.ModTime()) > placeholderStale
}

// beforeReclaimMove runs between reclaimStranded's judgement and its move — a test seam for the
// interleaving the move exists to survive; nil in production.
var beforeReclaimMove func()

// reclaimStranded moves a placeholder a dead Create stranded out of the vault's name, and reports
// whether the name is now free to claim.
//
// **It never deletes BY NAME** (/pending 807 R8). The reclaim was Lstat, then `os.Remove(path)`, then
// O_EXCL — and the remove acts on whatever is at the name when it runs, not on the file the Lstat
// judged. Between the two, a second first-run process could reclaim the same placeholder, claim the
// name and `persist()` a REAL vault there (a rename), and the first one's remove then deleted it —
// with the content key just minted inside it — and claimed the name itself, both reporting success.
// The O_EXCL ordered the two creates and did nothing about the remove before them.
//
// So the file is RENAMED aside, which moves exactly one inode, and the moved inode is then compared
// with the one judged: the same zero-byte file is deleted; anything else is put back through
// `os.Link`, which refuses to replace a name somebody claimed meanwhile. Where it cannot be put
// back, it is left beside the vault under its aside name rather than deleted — a file this process
// did not judge is never removed by it.
func reclaimStranded(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil || !strandedPlaceholder(fi) {
		return false
	}
	// Pins the judged file's identity now: on Windows `os.SameFile` loads it lazily, by path,
	// and after the rename that path names something else.
	os.SameFile(fi, fi)
	if beforeReclaimMove != nil {
		beforeReclaimMove()
	}
	aside := fmt.Sprintf("%s.stranded-%d-%s", path, os.Getpid(), newID())
	if err := os.Rename(path, aside); err != nil {
		return false
	}
	moved, err := os.Lstat(aside)
	if err == nil && os.SameFile(fi, moved) && moved.Size() == 0 {
		_ = os.Remove(aside)
		return true
	}
	if os.Link(aside, path) == nil {
		_ = os.Remove(aside)
	}
	return false
}

// Slots returns the enrolled key slots (for status display) without unlocking.
func Slots(dir string) ([]Slot, error) {
	env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	return env.SSH, nil
}

// NeedsMigration reports whether the vault is the old password format.
func NeedsMigration(dir string) bool {
	env, err := readEnvelope(dir)
	return err == nil && (env.Version < 2 || env.KDF != nil)
}

// Create initialises a new vault sealed to the given SSH public key, recording
// keyPath as where to find the private key for startup unlock.
func Create(dir, pubLine, keyPath string) (*Vault, error) {
	if Exists(dir) {
		return nil, errors.New("vault already exists")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// **The Exists check above is the friendly answer; THIS is the guarantee.** Exists →
	// Save is check-then-act, and Save writes through writeFileAtomic, whose rename
	// CLOBBERS. Two processes reaching first-run setup together both see no vault, both
	// seal a fresh content key, and the second rename silently replaces the first — so a
	// user who has already been shown a signing identity loses the private half of it, with
	// no error anywhere. `GET /api/status` can run AutoSetup, so the trigger is a page load.
	//
	// O_EXCL makes the file's creation the thing that races, and the kernel settles it. The
	// placeholder is zero bytes; Save overwrites it a moment later through the atomic path,
	// which is what gives the real contents their durability.
	f, err := os.OpenFile(Path(dir), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil && os.IsExist(err) && reclaimStranded(Path(dir)) {
		// The claim is made again through O_EXCL, so of two processes that each moved a stranded
		// placeholder aside, the kernel admits one.
		f, err = os.OpenFile(Path(dir), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	}
	if err != nil {
		if os.IsExist(err) {
			return nil, errors.New("vault already exists")
		}
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	v, err := newSealed(Path(dir), pubLine, keyPath, Contents{})
	if err != nil {
		// The placeholder is an empty file that readEnvelope would call corrupt, and
		// Exists would call a vault. Nothing here has succeeded, so it must not survive.
		removePlaceholder(Path(dir))
		return nil, err
	}
	// **The same rule for a failed Save** (/pending 502). It returned `v, v.Save()`, so a Save
	// that failed — a full disk, a read-only config directory — left the zero-byte placeholder
	// behind, and from then on every launch reported "key-missing" and enrol answered 409, with no
	// way out but deleting a file the user has never heard of. WriteDurable fails before its
	// rename or at it, so on an error the file at Path is still this call's placeholder.
	if err := v.persist(nil); err != nil {
		removePlaceholder(Path(dir))
		return nil, err
	}
	return v, nil
}

// removePlaceholder takes away Create's zero-byte claim after a failed first save — under the cross-process lock, and
// only while the file is still empty (/pending 991). The save fails with `ErrKeyChanged` exactly when another
// process wrote a vault there first, an import among them; an unlocked `os.Remove(path)` then deleted that vault.
func removePlaceholder(path string) {
	lk, err := lockVaultFile(path)
	if err != nil {
		return
	}
	defer lk.release()
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() == 0 {
		_ = os.Remove(path)
	}
}

// OpenSSH unlocks the vault by trying each enrolled key slot's private key.
func OpenSSH(dir string) (*Vault, error) { return openSSH(dir, nil) }

// OpenSSHWithPassphrase unlocks a vault whose enrolled key is passphrase-protected,
// decrypting that key in memory with passphrase. The key file stays encrypted on
// disk. Returns ErrWrongPassphrase if the passphrase doesn't fit.
func OpenSSHWithPassphrase(dir string, passphrase []byte) (*Vault, error) {
	return openSSH(dir, passphrase)
}

// OpenSSHAt unlocks the vault using a private key the user has POINTED AT, and — on
// success — rewrites the matching slot's recorded KeyPath to that location.
//
// **This is the recovery half of the key-path fix.** v1.102.2 stopped new enrollments
// recording a path that will not survive the next launch (a `~`-prefixed or relative one,
// anchored to whatever the process CWD happened to be), and did nothing for a vault that
// already holds one. Such a user lands in `key-missing`, whose only offered action was
// "restore that key file, then retry" — pointing at a path that may be meaningless, like
// a directory literally named `~`. The vault is not lost: it is still sealed to that
// key's PUBLIC half, so if the private key can be found anywhere on disk it unwraps.
// The gap was purely that there was no way to say where.
//
// The rewrite is what makes it a repair rather than a one-off unlock — otherwise the next
// launch lands in `key-missing` again and the user re-types the path forever.
//
// Note what this cannot do: if the key file is genuinely gone, nothing recovers the
// vault. That is the documented "lose every authorized key and the vault is
// unrecoverable" property, not a bug, and this function reports ErrKeyMissing for it.
func OpenSSHAt(dir, keyPath string, passphrase []byte) (*Vault, error) {
	// The file is read, repaired and written back, so the cross-process lock is held from the read
	// (ADR-154): taken at the write alone, another process's change between the two would be
	// written over. Where there is no vault file there is nothing to lock, and the read says so.
	if _, serr := os.Stat(Path(dir)); serr != nil {
		_, err := readEnvelope(dir)
		return nil, err
	}
	lk, err := lockVaultFile(Path(dir))
	if err != nil {
		return nil, err
	}
	defer lk.release()
	env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	if env.Version < 2 || len(env.SSH) == 0 {
		return nil, ErrNeedsMigration
	}
	var slotErr, pqErr error
	undecryptable := false
	for i, slot := range env.SSH {
		// The SUPPLIED path only. unwrapSlot would also sweep ~/.ssh and try the slot's
		// own recorded path, and either would make "the key you pointed at opened it"
		// untrue — the KeyPath rewrite below would then record a path that did not do
		// the unwrapping.
		inner, uerr := sshkey.Unwrap(slot.Wrapped, keyPath, slot.PubKey, passphrase)
		if uerr != nil {
			if slotErr == nil || errors.Is(uerr, sshkey.ErrWrongPassphrase) || errors.Is(uerr, sshkey.ErrPassphraseRequired) {
				slotErr = uerr
			}
			continue
		}
		// The post-quantum key file is looked for beside the key pointed at first (ADR-251).
		pqFile := ""
		if env.PQ != "" {
			pqFile = pqLookup(env.PQ, keyPath, env.SSH)
		}
		key, perr := openPQ(inner, env.PQ, pqFile)
		if env.PQ != "" {
			zero(inner)
		}
		if perr != nil {
			if pqErr == nil {
				pqErr = perr
			}
			continue
		}
		plain, derr := decrypt(key, env.Nonce, env.Cipher)
		if derr != nil {
			zero(key)
			undecryptable = true
			continue
		}
		var c Contents
		c, derr = decodeContents(plain)
		zero(plain)
		if derr != nil {
			zero(key)
			return nil, fmt.Errorf("%w: corrupt vault contents: %w", ErrUnreadable, derr)
		}
		env.SSH[i].KeyPath = keyPath // the repair
		// And the post-quantum key file goes beside the key pointed at, when it was found elsewhere (ADR-251): the slot
		// no longer records the old folder, so the next launch would not look there.
		if want := PQFileBeside(keyPath, env.PQ); env.PQ != "" && pqFile != want {
			id, rerr := readPQIdentity(pqFile)
			if rerr == nil {
				rerr = writePQIdentity(want, id)
			}
			if rerr != nil {
				zero(key)
				return nil, fmt.Errorf("could not copy the vault's post-quantum key file beside %s: %w", keyPath, rerr)
			}
			pqFile = want
		}
		v := &Vault{path: Path(dir), key: key, ssh: env.SSH, current: slot.PubKey, opened: keyPath, pq: env.PQ, pqFile: pqFile, contents: c, builtinImages: loadBuiltinSignatures(), gen: env.Gen, onDisk: env.Gen, seen: env.Nonce}
		// Saved immediately: an unlock that did not persist the new path leaves the user
		// in key-missing on the next launch, having been told it was fixed.
		//
		// **Not routed through mutateLocked, and that is deliberate (/pending 510).** The door
		// exists so a failed write cannot leave MEMORY ahead of disk; here the failure discards
		// the whole Vault, so there is no memory left to be ahead of anything. What this path
		// did owe is the scrub its two siblings above perform — `zero(key)` on every discard —
		// and it was the one discard in this loop that dropped the unwrapped content key on the
		// heap instead.
		if serr := v.persist(lk); serr != nil {
			zero(key)
			return nil, serr
		}
		return v, nil
	}
	return nil, noSlotOpened(slotErr, undecryptable, pqErr)
}

// openSSH unlocks via the enrolled SSH slots. passphrase nil is the promptless
// path (unencrypted key, with the ~/.ssh candidate fallback); a non-nil passphrase
// targets the enrolled key path only and decrypts it in memory. When no slot
// unlocks, the most actionable reason wins: ErrWrongPassphrase, then ErrKeyLocked
// (present but encrypted, prompt for a passphrase), else ErrKeyMissing.
func openSSH(dir string, passphrase []byte) (*Vault, error) {
	env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	if env.Version < 2 || len(env.SSH) == 0 {
		return nil, ErrNeedsMigration
	}
	var slotErr, pqErr error
	undecryptable := false
	for _, slot := range env.SSH {
		inner, opened, ok, uerr := unwrapSlot(slot, passphrase)
		if !ok {
			if slotErr == nil || errors.Is(uerr, sshkey.ErrWrongPassphrase) || errors.Is(uerr, sshkey.ErrPassphraseRequired) {
				slotErr = uerr
			}
			continue // no available private key for this slot — try the next
		}
		pqFile := ""
		if env.PQ != "" {
			pqFile = pqLookup(env.PQ, opened, env.SSH)
		}
		key, perr := openPQ(inner, env.PQ, pqFile)
		if env.PQ != "" {
			zero(inner)
		}
		if perr != nil {
			if pqErr == nil {
				pqErr = perr
			}
			continue
		}
		plain, err := decrypt(key, env.Nonce, env.Cipher)
		if err != nil {
			zero(key) // this slot's unwrapped content key is unused — scrub it
			undecryptable = true
			continue
		}
		var c Contents
		c, err = decodeContents(plain)
		zero(plain) // scrub the decrypted plaintext (carries the signing key), as Migrate does
		if err != nil {
			zero(key) // discard path: the unwrapped content key won't be retained — scrub it too
			return nil, fmt.Errorf("%w: corrupt vault contents: %w", ErrUnreadable, err)
		}
		return &Vault{path: Path(dir), key: key, ssh: env.SSH, current: slot.PubKey, opened: openedPath(slot, opened), pq: env.PQ, pqFile: pqFile, contents: c, builtinImages: loadBuiltinSignatures(), gen: env.Gen, onDisk: env.Gen, seen: env.Nonce}, nil
	}
	return nil, noSlotOpened(slotErr, undecryptable, pqErr)
}

// openedPath is the key file that unlocked a session, as a post-quantum key file is placed beside it: the path the SSH
// layer opened with. A builtin slot's key found in ~/.ssh is recorded at no path and answers "" (PQFileBeside then names
// ~/.ssh, the same folder).
func openedPath(slot Slot, opened string) string {
	if slot.KeyPath == "" && opened != "" {
		return ""
	}
	return opened
}

// Migrate converts an old password vault to an SSH-sealed one: it decrypts with
// the old password and re-keys to the SSH key prepareKey answers. prepareKey runs only
// after the password has opened the vault, so a wrong password prepares no key; its
// failure is a *KeyPrepError and writes nothing.
func Migrate(dir, password string, prepareKey func() (pubLine, keyPath string, err error)) (*Vault, error) {
	// Read, re-keyed and written back under the cross-process lock, as OpenSSHAt is (ADR-154): two
	// processes migrating at once each sealed a different content key, and the one whose rename
	// came first held a key that opened nothing. The second now reads a vault already migrated.
	if _, serr := os.Stat(Path(dir)); serr != nil {
		_, err := readEnvelope(dir)
		return nil, err
	}
	lk, err := lockVaultFile(Path(dir))
	if err != nil {
		return nil, err
	}
	defer lk.release()
	env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	if env.KDF == nil {
		return nil, errors.New("not a password vault")
	}
	if err := env.KDF.bounded(); err != nil {
		return nil, err
	}
	// Best-effort: wipe the derived key and decrypted plaintext (which carries the
	// signing private key) once we're done with each, to shorten their residency.
	key := env.KDF.deriveKey(password)
	plain, err := decrypt(key, env.Nonce, env.Cipher)
	zero(key)
	if err != nil {
		return nil, ErrWrongPassword
	}
	var c Contents
	c, err = decodeContents(plain)
	zero(plain)
	if err != nil {
		return nil, fmt.Errorf("corrupt vault contents: %w", err)
	}
	// The key is prepared only now that the password has opened the vault (/pending 1026). Asked
	// first, a "create a key" migration generated the key and then failed on a wrong password,
	// leaving a key the user never got to use at the path, so the retry was refused as
	// "a key already exists".
	pubLine, keyPath, err := prepareKey()
	if err != nil {
		return nil, &KeyPrepError{Path: keyPath, Err: err}
	}
	v, err := newSealed(Path(dir), pubLine, keyPath, c)
	if err != nil {
		return nil, err
	}
	// **`return v, v.Save()` is the shape /pending 502 removed from Create**, three functions
	// up, and it was still here (/pending 549). It hands back a LIVE Vault beside the error: an
	// SSH-sealed vault holding a content key that was sealed to slots the file does not carry,
	// while the file is still the old password vault. A caller that reads the value before the
	// error — or writes `v, _ :=` — holds a Nib that believes it is migrated, and the next launch
	// reports the vault still needs migrating.
	//
	// Measured against the callers rather than assumed: `grep -rn 'vault\.Migrate' --include='*.go'`
	// finds ONE production caller, internal/server/auth.go's handleMigrate, and it checks the
	// error and discards the Vault (it re-opens from disk through ensureUnlocked). So no caller
	// ignores it today; this closes the shape before the second caller exists.
	//
	// Nothing is stranded on disk by the failure, unlike Create's placeholder: writeFileAtomic
	// fails at its temp write or its rename, so the file at Path is still the user's password
	// vault and migrating again with the same password is the way out. What the discard DOES owe
	// is the scrub OpenSSHAt's loop owes on its own discard path — this Vault holds a freshly
	// generated content key that no longer seals anything.
	if serr := v.persist(lk); serr != nil {
		zero(v.key)
		return nil, serr
	}
	return v, nil
}

// KeyPrepError is Migrate's answer when the key the vault was to be sealed to could not be
// prepared: the password was right and nothing was written. Path is the key's location as the
// preparation resolved it, for the refusal's words.
type KeyPrepError struct {
	Path string
	Err  error
}

func (e *KeyPrepError) Error() string { return "could not prepare key: " + e.Err.Error() }
func (e *KeyPrepError) Unwrap() error { return e.Err }

// errUndecryptable is what a vault answers when a key it is sealed to was found and unwrapped its
// slot, and the contents still did not decrypt: the file is damaged, and no key fixes that.
var errUndecryptable = fmt.Errorf("%w: a key this vault is sealed to was found, and the vault's "+
	"contents still do not decrypt, so the file is damaged", ErrUnreadable)

// noSlotOpened is the one answer both unlock paths give when no slot opened the vault.
//
// **A slot that unwrapped and did not decrypt is a damaged vault, not a missing key** (/pending 776).
// The unwrap is authenticated, so a slot that unwraps yields the content key it was sealed with;
// contents that then fail AES-GCM are a damaged file. Both loops used to `continue` past that with
// no error recorded, so a vault with one flipped ciphertext bit was reported as ErrKeyMissing and
// the user was sent to find a key that had just been found. It is asked first: another slot's
// passphrase prompt cannot repair a file the key in hand already failed to read. Otherwise the most
// actionable slot failure wins — a wrong passphrase, then a locked key, else a missing one.
func noSlotOpened(slotErr error, undecryptable bool, pqErr error) error {
	switch {
	case undecryptable:
		return errUndecryptable
	case pqErr != nil:
		// An SSH key opened its slot and the post-quantum key file was not there, or not this vault's (ADR-251): the
		// file is named, because it is the one thing missing and no other slot's passphrase brings it back.
		return pqErr
	case errors.Is(slotErr, sshkey.ErrWrongPassphrase):
		return ErrWrongPassphrase
	case errors.Is(slotErr, sshkey.ErrPassphraseRequired):
		return ErrKeyLocked
	default:
		return ErrKeyMissing
	}
}

// unwrapSlot peels a slot's SSH layer: for a version-2 vault that is the content key, for a version-3 one the
// post-quantum layer inside it (openPQ peels that). It tries the slot's recorded private-key path first, then the local
// ~/.ssh keys — so a builtin slot, which records no path, still unlocks on a machine holding its private half. The
// first key that decrypts wins, and path is the key file that did.
func unwrapSlot(slot Slot, passphrase []byte) (key []byte, path string, ok bool, err error) {
	tried := map[string]bool{}
	try := func(p string) bool {
		if p == "" || tried[p] {
			return false
		}
		tried[p] = true
		k, e := sshkey.Unwrap(slot.Wrapped, p, slot.PubKey, passphrase)
		if e == nil {
			key, path, ok = k, p, true
			return true
		}
		// Keep the most actionable failure: a passphrase-related error beats a
		// generic "key not found", so the caller can prompt or report precisely.
		if err == nil || errors.Is(e, sshkey.ErrPassphraseRequired) || errors.Is(e, sshkey.ErrWrongPassphrase) {
			err = e
		}
		return false
	}
	if try(slot.KeyPath) {
		return key, path, true, nil
	}
	// The ~/.ssh candidate sweep is a promptless convenience; a user-supplied
	// passphrase is for the enrolled key path only, so don't apply it to others.
	if passphrase == nil {
		for _, p := range sshkey.Candidates() {
			if try(p) {
				return key, path, true, nil
			}
		}
	}
	return nil, "", false, err
}

// newSealed builds a Vault with a fresh content key sealed to pubLine and to
// each builtin key (so it also opens on the machines holding those keys).
//
// **It loads the builtin signatures too, as both unlock paths do** (/pending 813). Without them a
// vault returned by Create or Migrate showed an embedkeys build's signatures only after the next
// unlock: the same session that sealed the vault to the builtin keys could not use what they open.
func newSealed(path, pubLine, keyPath string, c Contents) (*Vault, error) {
	// The post-quantum key file first, beside the key the vault is sealed to (ADR-251): it is written and read back
	// before anything is sealed to it. A vault whose first save then fails leaves the file behind, unused — it is
	// never removed, because a save that failed after its rename would leave a vault sealed to it.
	pq, pqFile, err := newPQIdentity(keyPath)
	if err != nil {
		return nil, fmt.Errorf("could not write the vault's post-quantum key file: %w", err)
	}
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	wrapped, err := sealKey(key, pubLine, pq)
	if err != nil {
		// A content key that will never seal anything, but the package zeroes secret
		// material on every other path and an exception nobody wrote down is how the
		// discipline erodes.
		zero(key)
		return nil, err
	}
	slots := sealBuiltins(key, []Slot{{PubKey: pubLine, KeyPath: keyPath, Wrapped: wrapped}}, pq)
	return &Vault{
		path:          path,
		key:           key,
		ssh:           slots,
		current:       pubLine,
		opened:        keyPath,
		pq:            pq,
		pqFile:        pqFile,
		contents:      c,
		builtinImages: loadBuiltinSignatures(),
		// A key minted a moment ago has opened nothing yet. Migrate's write replaces the password
		// vault — the only copy of the signing identity — so the staged file is opened first.
		unproven: true,
	}, nil
}

// --- authorized keys ----------------------------------------------------------

// KeyInfo describes one enrolled authorized key for display and management. It
// omits the wrapped content key — only metadata is exposed.
type KeyInfo struct {
	PubKey  string `json:"pubKey"`  // authorized_keys line
	KeyPath string `json:"keyPath"` // private key path used to unwrap at startup
	Current bool   `json:"current"` // the key this session unlocked with
}

// Keys lists the enrolled authorized keys, flagging the one in use this session.
func (v *Vault) Keys() []KeyInfo {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]KeyInfo, 0, len(v.ssh))
	cur := keyID(v.current)
	for _, s := range v.ssh {
		out = append(out, KeyInfo{PubKey: s.PubKey, KeyPath: s.KeyPath, Current: keyID(s.PubKey) == cur})
	}
	return out
}

// AddKey authorizes another SSH public key to unlock this vault: it seals the
// content key to pubLine and records keyPath as where that key's private half
// lives on the machine that holds it. The key material (type+blob, ignoring any
// comment) must not already be enrolled.
func (v *Vault) AddKey(pubLine, keyPath string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	pubLine = strings.TrimSpace(pubLine)
	id := keyID(pubLine)
	if id == "" {
		return ErrBadKey
	}
	for _, s := range v.ssh {
		if keyID(s.PubKey) == id {
			return ErrKeyExists
		}
	}
	wrapped, err := sealKey(v.key, pubLine, v.pq)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadKey, err)
	}
	return v.mutateLocked(func() {
		v.ssh = append(v.ssh, Slot{PubKey: pubLine, KeyPath: keyPath, Wrapped: wrapped})
	})
}

// RemoveKey drops the slot for pubLine AND REPLACES THE CONTENT KEY (ADR-144). It refuses to remove
// the only enrolled key (which would orphan the vault) or the key this session unlocked with.
//
// # Why the key changes
//
// Dropping the slot alone took nothing away. A slot is the content key sealed to one SSH key, so
// whoever holds that SSH key and ANY copy of the vault file made while the slot existed can recover
// the content key — and the content key was never changed, so it opened every later vault too,
// including ceremony secrets pruned from it since (/pending 668 #6). Now a fresh key is drawn, the
// contents are encrypted under it, and it is sealed to each key that stays; the removed key's old
// slot unwraps to a key that opens nothing written from here on.
//
// # What it does not do
//
// It takes back nothing the removed key could already open. A copy of the vault file made before
// the removal still opens with it, and what was inside — the signing identity's private key, an
// imported certificate, ceremony secrets — may have been copied. A lost machine is answered by a
// new signing identity, which this is not. Importing a backup made before the removal brings the
// old key and the removed slot back; that is what importing a backup means.
//
// # Values only
//
// Every remaining slot is rebuilt from the PubKey it already stores (age, to an SSH recipient);
// PubKey and KeyPath are carried unchanged. newSealed is deliberately not used: it enrols the
// built-in keys, and would put back a built-in slot the user had removed.
//
// # All or nothing
//
// A slot whose stored PubKey cannot be sealed to refuses the whole removal, naming it — skipping it
// would silently lock that key out too. The door writes the file; before the rename it opens the
// STAGED file with the new key (beforeReplacing, unproven), so the old file is replaced only by one
// this process has read back. On any failure the file, the slots and the key in memory are the old
// ones. What cannot be proven here: that the other slots unwrap, because their private keys are on
// other machines.
func (v *Vault) RemoveKey(pubLine string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	id := keyID(pubLine)
	idx := -1
	for i, s := range v.ssh {
		if keyID(s.PubKey) == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNoSuchKey
	}
	if len(v.ssh) == 1 {
		return ErrLastKey
	}
	if keyID(v.ssh[idx].PubKey) == keyID(v.current) {
		return ErrCurrentKey
	}
	// crypto/rand, as newSealed draws the first one.
	newKey := make([]byte, keyLen)
	if _, err := rand.Read(newKey); err != nil {
		return err
	}
	kept, err := resealSlots(newKey, v.ssh, idx, v.pq)
	if err != nil {
		zero(newKey)
		return err
	}
	oldKey := v.key
	err = v.mutateLocked(func() {
		v.ssh = kept
		v.key = newKey
		v.gen++
		v.unproven = true
	})
	// Whichever key the vault is NOT holding is scrubbed. Asked of the vault rather than of err:
	// the door puts the old key back on every failure it can roll back, and on the one it reports
	// it could not, memory holds the new state and the new key must survive.
	if sameArray(v.key, newKey) {
		zero(oldKey)
	} else {
		zero(newKey)
	}
	return err
}

// sameArray reports whether two slices start at the same byte — whether they are one key, not
// merely equal ones.
func sameArray(a, b []byte) bool {
	return len(a) > 0 && len(b) > 0 && &a[0] == &b[0]
}

// resealSlots seals key to every slot but slots[drop], in order, from the PubKey each one stores.
//
// **One failure refuses them all.** sealBuiltins skips a line it cannot seal to, and that is right
// at creation, where the key is being offered to machines that may not exist. Here every slot is a
// key that opens the vault TODAY, so a skipped one is a second, unasked-for removal. The error
// names the slot by what the user can recognise — the key's comment, else where its private half
// was recorded, else its position — and nothing else: not the line, not the sealing library's
// own error, which quotes the line back.
func resealSlots(key []byte, slots []Slot, drop int, pq string) ([]Slot, error) {
	out := make([]Slot, 0, len(slots))
	for i, s := range slots {
		if i == drop {
			continue
		}
		wrapped, err := sealKey(key, s.PubKey, pq)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrKeyNotSealable, slotName(i, s))
		}
		out = append(out, Slot{PubKey: s.PubKey, KeyPath: s.KeyPath, Wrapped: wrapped})
	}
	return out, nil
}

// slotName is how an error names an authorized key to the person who enrolled it.
func slotName(i int, s Slot) string {
	if f := strings.Fields(s.PubKey); len(f) > 2 {
		return fmt.Sprintf("the key %q", strings.Join(f[2:], " "))
	}
	if s.KeyPath != "" {
		return fmt.Sprintf("the key recorded at %s", s.KeyPath)
	}
	return fmt.Sprintf("authorized key %d", i+1)
}

// keyID returns the comparable identity of an authorized_keys line — its
// algorithm and key blob — ignoring any trailing comment, so the same key with
// a different comment compares equal.
func keyID(line string) string {
	f := strings.Fields(line)
	if len(f) < 2 {
		return ""
	}
	return f[0] + " " + f[1]
}

// Validate reports whether raw is a vault file this machine could actually open,
// for vetting a backup before importing it.
//
// It checks openability and not merely shape, because of what the caller does next:
// an import OVERWRITES the live vault, in place, with no prior copy. A vault that
// cannot be opened here is therefore not a recoverable mistake — it destroys the
// sealed content key and with it the PDF-signing identity every pinned peer has
// fingerprinted. That the vault is unrecoverable without its key is a deliberate
// property of this design; reaching that state by picking the wrong file in a
// dialog is not.
//
// The shape checks alone passed all three realistic mistakes: a truncated backup
// with an intact JSON prefix, someone else's vault, and an old v1 password vault
// (KDF != nil was never rejected).
//
// A slot that is present but whose private key is passphrase-protected COUNTS AS
// OPENABLE. This is the case that decides the whole shape of the check: that key
// is on this machine and the backup is genuinely the user's, we simply cannot
// prove it without prompting. Refusing it would turn a data-loss bug into a
// can't-restore-my-own-backup bug, which is the same harm wearing the opposite
// sign. So the bar is "at least one slot is a candidate on this machine", not
// "at least one slot opens right now".
func Validate(raw []byte) error {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("corrupt: %w", err)
	}
	if env.Version == 0 || len(env.Cipher) == 0 || len(env.Nonce) == 0 {
		return errors.New("not a vault backup")
	}
	// **The CEILING, through the same door `Open` uses (/pending 287).**
	//
	// This had a floor and no ceiling, so a vault stamped with a future format passed validation,
	// was written over the user's own by the import handler, and was then refused by `Open` — the
	// previous vault gone and the new one unopenable until they update. The handler's own doc
	// calls this function *"the only thing standing between a mis-picked file and the permanent
	// loss of the signing identity"*, and it let through exactly the file the reader would not
	// open, AFTER the overwrite.
	//
	// `checkEnvelopeVersion` is the door and it already existed; this caller simply did not use
	// it, which is `checkEnvelopeVersion`'s own recorded history repeating at the one site the
	// original fix did not reach. ADR-009: a rule gets one door, and every site calls it.
	//
	// It is checked BEFORE the floor below, so a future-format vault is refused as a future format
	// rather than as one that "predates SSH-key sealing" — the second sentence would send the user
	// looking for a migration that is not what they need.
	if err := checkEnvelopeVersion(env.Version); err != nil {
		return err
	}
	if env.Version < 2 || len(env.SSH) == 0 {
		// A v1 password vault parses perfectly and has no key slots at all, so
		// importing one would replace a working vault with a file this build has no
		// path to open. Migration is a separate, deliberate route (see Migrate).
		return errors.New("this backup predates SSH-key sealing and cannot be imported directly")
	}

	var locked bool
	var pqErr error
	for _, slot := range env.SSH {
		inner, opened, ok, uerr := unwrapSlot(slot, nil)
		if !ok {
			// Present-but-locked is a candidate; no key at all is not. A version-3 backup's locked slot is one only
			// with its post-quantum key file beside the key (ADR-251): without it the import would replace a working
			// vault with one this machine cannot open, and nothing below could have said so.
			if errors.Is(uerr, sshkey.ErrPassphraseRequired) || errors.Is(uerr, sshkey.ErrWrongPassphrase) {
				if env.PQ == "" {
					locked = true
				} else if f := pqLookup(env.PQ, slot.KeyPath, env.SSH); f != "" {
					if _, serr := os.Stat(f); serr == nil {
						locked = true
					} else if pqErr == nil {
						pqErr = &PQKeyMissingError{Path: f}
					}
				}
			}
			continue
		}
		pqFile := ""
		if env.PQ != "" {
			pqFile = pqLookup(env.PQ, openedPath(slot, opened), env.SSH)
		}
		key, perr := openPQ(inner, env.PQ, pqFile)
		if env.PQ != "" {
			zero(inner)
		}
		if perr != nil {
			if pqErr == nil {
				pqErr = perr
			}
			continue
		}
		// The slot opened. Prove the ciphertext it guards opens too, so a corrupt
		// or truncated body is refused here rather than after it has replaced the
		// only good copy.
		plain, derr := decrypt(key, env.Nonce, env.Cipher)
		zero(key)
		if derr != nil {
			return errors.New("backup is corrupt: its contents do not decrypt")
		}
		// The payload is parsed for its VERSION as well as its shape: a backup whose contents
		// were written by a newer Nib is refused here rather than after the overwrite. (The
		// envelope's own ceiling is checked above, through `checkEnvelopeVersion` — /pending 287
		// folded it in, and this sentence said otherwise until /pending 712 R6-6.)
		if _, uerr = decodeContents(plain); uerr != nil {
			zero(plain)
			return errors.New("backup is corrupt: its contents do not parse, or they were " +
				"written by a newer version of Nib")
		}
		zero(plain)
		return nil
	}
	if locked {
		return nil
	}
	if pqErr != nil {
		var miss *PQKeyMissingError
		if errors.As(pqErr, &miss) {
			if miss.Wrong {
				return fmt.Errorf("%w: this backup needs its own post-quantum key file at %s, and the file there is "+
					"another vault's; nothing was replaced", ErrPQKeyMissing, miss.Path)
			}
			return fmt.Errorf("%w: this backup needs its post-quantum key file at %s — copy it there from where the "+
				"backup was made, then restore again; nothing was replaced", ErrPQKeyMissing, miss.Path)
		}
		return pqErr
	}
	return errors.New("this backup is sealed to a key this machine does not have")
}

// --- contents accessors -------------------------------------------------------

// **`Images()` and `BuiltinImages()` are GONE, and that is /pending 567's other half.** They
// returned `[]Image` with every `Data` aliased to the vault's live contents, against this struct's
// own doc — and their only caller was `handleImagesList`, which renders id, name and MIME and had
// never looked at a pixel. Once that route reads `ImageMetas` instead, both accessors had no
// production caller at all, and `zerocaller_test.go` said so. Deleting them is strictly better than
// deep-copying an accessor nobody calls: it removes the aliasing surface rather than paying to make
// it safe. `Image(id)` is the one with real callers and it copies.

// ImageMeta is one library image WITHOUT its pixel data — what a listing needs and all it needs.
//
// **A type of its own rather than an `Image` with an empty `Data`**, because the two would be
// indistinguishable from an image whose data failed to load, and because `Builtin` has no business
// on `Image`: that struct is persisted into the vault's JSON, and whether a signature is
// binary-shipped is a fact about where it came from this session rather than about the record.
type ImageMeta struct {
	ID      string
	Name    string
	MIME    string
	Builtin bool // binary-shipped and read-only, not from the stored library
}

// ImageMetas returns every stored and built-in image WITHOUT its pixel data, for a caller that
// only wants to list them.
//
// **It exists so that the copy above costs nothing on the path that does not want the data**
// (/pending 567). `handleImagesList` renders id, name and MIME and nothing else — and it called
// `Images()` TWICE, once to size its slice and once to range over it, so a library of twenty 50 KB
// signatures copied two megabytes of pixels per listing to render sixty short strings. Deep-copying
// there as well would have doubled that, which is the hot-path objection the item raised; not
// reading the data at all answers it instead of trading against it.
//
// `Builtin` is set on the binary-shipped ones, which is the only thing the caller distinguishes
// them by.
func (v *Vault) ImageMetas() []ImageMeta {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]ImageMeta, 0, len(v.contents.Images)+len(v.builtinImages))
	for _, img := range v.contents.Images {
		out = append(out, ImageMeta{ID: img.ID, Name: img.Name, MIME: img.MIME})
	}
	for _, img := range v.builtinImages {
		out = append(out, ImageMeta{ID: img.ID, Name: img.Name, MIME: img.MIME, Builtin: true})
	}
	return out
}

// Image returns the image with the given id, from the stored library or the
// built-in signatures.
func (v *Vault) Image(id string) (Image, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, img := range v.contents.Images {
		if img.ID == id {
			// **Deep-copied.** Returning the struct by value copies the slice HEADER and shares the
			// array, so the caller would hold a window onto the vault's own bytes — the defect
			// /pending 567 found, and the reason the four sibling accessors all copy their `[]byte`
			// explicitly.
			img.Data = append([]byte(nil), img.Data...)
			return img, true
		}
	}
	for _, img := range v.builtinImages {
		if img.ID == id {
			img.Data = append([]byte(nil), img.Data...)
			return img, true
		}
	}
	return Image{}, false
}

// AddImage stores a new image and persists the vault.
func (v *Vault) AddImage(name, mime string, data []byte) (Image, error) {
	end, err := v.beginWrite()
	if err != nil {
		return Image{}, err
	}
	defer end()
	// **The caller's slice is COPIED IN, not retained** (/pending 567). `addPinned` already does this
	// for a fingerprint — `append([]byte(nil), fingerprint...)` — and it is the write-side half of
	// the same rule the accessors keep on the read side: a vault that holds a slice its caller still
	// has is one an upload handler can mutate under it. Latent today, for the same reason the read
	// side was, and the point of closing a latent aliasing bug is that the next caller need not find
	// it.
	img := Image{ID: newID(), Name: name, MIME: mime, Data: append([]byte(nil), data...)}
	// The zero Image on failure, not the one that was rolled back: it used to return `img,
	// v.save()`, so a caller that looked at the value before the error held an id the vault does
	// not have — memory ahead of disk at the API boundary rather than inside it.
	err = v.mutateLocked(func() {
		v.contents.Images = append(v.contents.Images, img)
	})
	if err != nil {
		return Image{}, err
	}
	return img, nil
}

// DeleteImage removes the image with the given id and persists the vault. A
// built-in (binary-shipped) image can't be deleted.
func (v *Vault) DeleteImage(id string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	for _, img := range v.builtinImages {
		if img.ID == id {
			return ErrReadOnlyImage
		}
	}
	// The filter is IN PLACE — `Images[:0]` reuses the backing array — so it must run after the
	// door's snapshot, not before it. Outside the closure a failed save would leave the array
	// already compacted with the old length restored over it.
	return v.mutateLocked(func() {
		out := v.contents.Images[:0]
		for _, img := range v.contents.Images {
			if img.ID != id {
				out = append(out, img)
			}
		}
		v.contents.Images = out
	})
}

// Identity returns the stored signing identity; ok is false if none exists yet.
func (v *Vault) Identity() (certPEM, keyPEM []byte, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.contents.Identity == nil {
		return nil, nil, false
	}
	id := v.contents.Identity
	return append([]byte(nil), id.CertPEM...), append([]byte(nil), id.KeyPEM...), true
}

// SetIdentityIfAbsent stores the signing identity ONLY if the vault has none, persists the vault,
// and returns whichever identity is authoritative afterwards — the caller's, or the one that was
// already there.
//
// # Why there is no unconditional setter
//
// This replaced `SetIdentity`, which overwrote whatever was present. Its one caller —
// `internal/server`'s `identity()` — was a read-then-write across two separate lock holds:
// `Identity()` said absent, the caller minted a key, `SetIdentity` stored it. Nothing held the lock
// across the gap, so two near-simultaneous first callers both minted and the second overwrote the
// first. **Measured: eight concurrent callers against one fresh vault produced 3 distinct
// identities, 6 of them holding a certificate the vault did not hold** (/pending 285).
//
// A checked setter beside the unconditional one would have left the defect one call site away. The
// unconditional one had exactly one caller and no other need, so it is gone — the race is not
// fixed here, it is **unrepresentable**, which is the difference between a bug that stays fixed and
// one that comes back through a second door.
//
// # Why the caller mints speculatively rather than passing a callback
//
// Key generation stays OUTSIDE this lock. A `mint func()` called under the lock would put an
// arbitrary caller's work inside the vault's critical section, and `save()` is already doing disk
// I/O there. So the caller mints first and offers the result; a loser's key is simply discarded and
// it receives the winner's, which is the property that matters — every caller leaves holding the
// identity the vault actually has.
func (v *Vault) SetIdentityIfAbsent(certPEM, keyPEM []byte) (cert, key []byte, err error) {
	end, err := v.beginWrite()
	if err != nil {
		return nil, nil, err
	}
	defer end()
	if id := v.contents.Identity; id != nil {
		// Somebody else won. Hand back theirs, not the caller's.
		return append([]byte(nil), id.CertPEM...), append([]byte(nil), id.KeyPEM...), nil
	}
	// Leave no identity behind that the disk does not have: a later caller must mint again rather
	// than inherit one this process failed to persist. That restore was hand-rolled here; it is
	// the door's now (/pending 510), which is why this site no longer names `save`.
	// Copied in, `AddImage`'s rule (/pending 567, 807 R8): the vault must not hold a slice its caller
	// still has.
	if serr := v.mutateLocked(func() {
		v.contents.Identity = &Identity{CertPEM: append([]byte(nil), certPEM...), KeyPEM: append([]byte(nil), keyPEM...)}
	}); serr != nil {
		return nil, nil, serr
	}
	return append([]byte(nil), certPEM...), append([]byte(nil), keyPEM...), nil
}

// ExternalSigner returns a copy of the imported PKCS#12 signing identity, if any.
func (v *Vault) ExternalSigner() (*ExternalSigner, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.contents.ExternalSigner == nil {
		return nil, false
	}
	e := v.contents.ExternalSigner
	return &ExternalSigner{
		P12:     append([]byte(nil), e.P12...),
		CertPEM: append([]byte(nil), e.CertPEM...),
	}, true
}

// SetExternalSigner stores the imported PKCS#12 bundle (as imported) and its
// captured public certificate, and persists the vault.
func (v *Vault) SetExternalSigner(p12, certPEM []byte) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	// Copied in, `AddImage`'s rule (/pending 567, 807 R8): the vault must not hold a slice its caller
	// still has, and this one is a private key bundle.
	return v.mutateLocked(func() {
		v.contents.ExternalSigner = &ExternalSigner{
			P12:     append([]byte(nil), p12...),
			CertPEM: append([]byte(nil), certPEM...),
		}
	})
}

// ClearExternalSigner removes the imported signing identity and persists.
func (v *Vault) ClearExternalSigner() error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	return v.mutateLocked(func() {
		v.contents.ExternalSigner = nil
	})
}

// PinnedPeers returns a copy of the pinned-peer list.
func (v *Vault) PinnedPeers() []PinnedPeer {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]PinnedPeer, len(v.contents.PinnedPeers))
	for i, p := range v.contents.PinnedPeers {
		// Ceremony is copied, and its absence used to be a live trap: this accessor
		// rebuilt each pin from Fingerprint and Label only, so every caller outside
		// this package saw Ceremony == "" on ALL pins and could not tell a
		// ceremony-scoped pin (D29) from a user pin. The lifecycle worked — addPinned
		// and PruneCeremonyPeers read v.contents directly — which is exactly what
		// made it invisible: a public field on a public struct that was always the
		// zero value, with no test able to fail for it.
		out[i] = PinnedPeer{
			Fingerprint: append([]byte(nil), p.Fingerprint...),
			Label:       p.Label,
			Ceremonies:  append([]string(nil), p.Ceremonies...),
		}
	}
	return out
}

// AddPinnedPeer pins a peer by fingerprint and label and persists. Re-pinning an
// existing fingerprint updates its label rather than duplicating it.
func (v *Vault) AddPinnedPeer(fingerprint []byte, label string) error {
	return v.addPinned(fingerprint, label, "")
}

// AddCeremonyPeer pins a peer for the duration of one ceremony (D29).
//
// **An existing pin is never downgraded to a ceremony pin.** If the user already pinned
// this peer themselves, the pin stays theirs and survives the prune — a ceremony must not
// be able to take away a relationship the user established, and an invitation naming
// someone already in the peer list is the ordinary case, not an attack.
func (v *Vault) AddCeremonyPeer(fingerprint []byte, label, ceremony string) error {
	return v.addPinned(fingerprint, label, ceremony)
}

func (v *Vault) addPinned(fingerprint []byte, label, ceremony string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	// The search is its own loop, above the door: finding the seat is a READ, and the write that
	// follows has to be the only thing inside the snapshot.
	idx := -1
	for i := range v.contents.PinnedPeers {
		if bytes.Equal(v.contents.PinnedPeers[i].Fingerprint, fingerprint) {
			idx = i
			break
		}
	}
	if idx < 0 {
		fresh := PinnedPeer{
			Fingerprint: append([]byte(nil), fingerprint...),
			Label:       label,
		}
		if ceremony != "" {
			fresh.Ceremonies = []string{ceremony}
		}
		return v.mutateLocked(func() {
			v.contents.PinnedPeers = append(v.contents.PinnedPeers, fresh)
		})
	}
	return v.mutateLocked(func() {
		// An element of a SHARED backing array, which is why this edit belongs inside the
		// door rather than in front of it.
		p := &v.contents.PinnedPeers[idx]
		// **A ceremony pin never RENAMES an existing pin (P07.S02b).**
		//
		// The doc comment above already said an existing pin is never downgraded, and the
		// code honoured that for `Ceremony` and not for `Label` — so accepting an
		// invitation would have overwritten the user's own private nickname for a peer
		// they had pinned themselves, with whatever label the convener published. That is
		// a stranger editing this user's peer list by inviting them, and it was invisible
		// because `AddCeremonyPeer` had no production caller until this slice gave it one.
		//
		// The user's own pin (ceremony == "") still updates the label, because that IS the
		// user renaming their own peer, which is what AddPinnedPeer is for.
		if ceremony == "" {
			p.Label = label
			// Promotion is one-way: a user pin stays a user pin, and a ceremony pin
			// becomes a user pin the moment the user pins it themselves. Every scope goes
			// with it — a pin the user has made their own must not be taken away by a
			// prune for a ceremony that happened to introduce them.
			p.Ceremonies = nil
			return
		}
		if p.Label == "" {
			// An unnamed pin is not a name to protect. This is the only case where a
			// ceremony may write a label onto a pin it did not create.
			p.Label = label
		}
		// A user pin (no scopes) is NOT given one: a ceremony must not be able to
		// make a relationship the user established revocable.
		if len(p.Ceremonies) > 0 {
			p.Ceremonies = addScope(p.Ceremonies, ceremony)
		}
	})
}

// PruneCeremonyPeers removes every pin created by the named ceremony, leaving pins the
// user made themselves (D29).
//
// **Returns how many pins it TOUCHED, not how many it removed** — corrected 2026-08-29 by the
// P08.S01 deepdive. `n` increments on every scope DROP (below), and a pin a second ceremony still
// needs is counted here and then kept. `TestTwoCeremoniesCanShareAPin` asserts exactly that and
// calls it "pins touched", so the behaviour is the tested one and this sentence was the wrong half.
func (v *Vault) PruneCeremonyPeers(ceremony string) (int, error) {
	end, err := v.beginWrite()
	if err != nil {
		return 0, err
	}
	defer end()
	if ceremony == "" {
		// An empty ceremony id would match every user pin and delete the lot. Refusing is
		// the only safe reading: there is no ceremony called "".
		return 0, errors.New("prune needs a ceremony id")
	}
	var kept []PinnedPeer
	n := 0
	for _, p := range v.contents.PinnedPeers {
		// **The scope is dropped; the PIN goes only when its last scope does.** A pin two
		// ceremonies both needed used to be removed by whichever ended first, leaving the
		// other's next arm refusing an unpinned peer. A user pin has no scopes at all and is
		// untouched here, which is the property `Ceremonies`' own doc calls one-way promotion.
		before := len(p.Ceremonies)
		if before == 0 {
			kept = append(kept, p)
			continue
		}
		p.Ceremonies = dropScope(p.Ceremonies, ceremony)
		if len(p.Ceremonies) == before {
			kept = append(kept, p)
			continue
		}
		n++
		if len(p.Ceremonies) > 0 {
			kept = append(kept, p) // another ceremony still needs this peer
		}
	}
	if n == 0 {
		// Nothing touched: `PruneCeremonyInvitations`' reason — every close-out runs all three
		// prunes, and a save() here would be a durable whole-vault write per close-out (/pending 807).
		return 0, nil
	}
	if err := v.mutateLocked(func() { v.contents.PinnedPeers = kept }); err != nil {
		return 0, err
	}
	return n, nil
}

// addScope returns scopes with id present exactly once, preserving order.
func addScope(scopes []string, id string) []string {
	for _, s := range scopes {
		if s == id {
			return scopes
		}
	}
	return append(scopes, id)
}

// dropScope returns scopes without id.
func dropScope(scopes []string, id string) []string {
	out := scopes[:0:0]
	for _, s := range scopes {
		if s != id {
			out = append(out, s)
		}
	}
	return out
}

// RemovePinnedPeer unpins the peer with the given fingerprint (no-op if absent).
func (v *Vault) RemovePinnedPeer(fingerprint []byte) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	var kept []PinnedPeer
	for _, p := range v.contents.PinnedPeers {
		if !bytes.Equal(p.Fingerprint, fingerprint) {
			kept = append(kept, p)
		}
	}
	return v.mutateLocked(func() { v.contents.PinnedPeers = kept })
}

// Profile returns a copy of the autofill field name -> value map (never nil).
func (v *Vault) Profile() map[string]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(map[string]string, len(v.contents.Profile))
	for k, val := range v.contents.Profile {
		out[k] = val
	}
	return out
}

// SetProfile replaces the autofill profile and persists the vault. The map is
// copied so a caller that keeps mutating its own copy can't race the vault.
func (v *Vault) SetProfile(p map[string]string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	cp := make(map[string]string, len(p))
	for k, val := range p {
		cp[k] = val
	}
	return v.mutateLocked(func() { v.contents.Profile = cp })
}

// Settings returns the user's UI preferences, with defaults filled in for an
// older vault that has none stored.
func (v *Vault) Settings() Settings {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := v.contents.Settings
	if s.Appearance == "" {
		s.Appearance = "dark"
	}
	return s
}

// UpdateSettings applies mutate to the stored preferences under ONE hold of the lock, and persists.
//
// **It replaced `SetSettings`, which is deleted rather than kept beside it (`/pending 519`).** That
// took a whole `Settings` value, so every caller first read one, changed a field and passed it back —
// the read-modify-write pair this exists to make atomic. Leaving it available would leave the defect
// available: the next caller to reach for the obvious setter reintroduces the lost update, and the
// zero-caller guard would not notice because the tests still used it. Tests that set a preference
// go through this door too, which is what makes the concurrency property one door away from every
// caller rather than a convention.
//
// # The lost update it exists to stop (`/pending 519`)
//
// `Settings()` returns a COPY under the lock and `SetSettings()` writes the whole struct back under
// the lock: each call is atomic and **the pair is not**. Two writers did exactly that pair on the
// same vault — the server's `SeedAdvanced`, which runs on the unlock goroutine, and its settings
// route. Measured interleaving: the seed read `Advanced == nil`, the user's save wrote the advanced
// switches on, and the seed then wrote its stale copy back with them all off. The user's choice
// vanished with no error, and because the whole struct goes back, every other preference set in that
// window went with it.
//
// **The window is a real one, not a test artefact**: the seed runs after the close-out sweep, the
// delivery re-arm and a DHT socket open, so it lands hundreds of milliseconds past unlock — which is
// when a user is in Settings. It surfaced as a tier-1 failure whose message named a product string.
//
// # mutate runs UNDER the lock, so it must not touch this vault or do I/O
//
// `v.mu` is a plain `sync.Mutex` and is not reentrant: a mutate function that calls `Settings()`,
// `SetSettings()` or any other method here **deadlocks**, and it would hang rather than fail, which
// is the one failure shape a test cannot report crisply. Neither caller does, and both say so at the
// call site. Validation, refusals and anything that reads the filesystem belong OUTSIDE — the server's
// settings route validates and answers 4xx before it gets here, and passes in only the settled values.
//
// # It rolls back a failed save, and the rollback is no longer written here
//
// A mutator that assigns and then fails to persist leaves memory ahead of disk, so the running Nib
// behaves as though a change was stored that the next launch will not have. This door proved that
// restore on one field; `/pending 510` generalised it to `mutateLocked`, which every mutator in
// this file now routes through — including this one. The snapshot is the marshalled payload
// rather than the `before := v.contents.Settings` copy that used to sit here, because a struct
// copy shares backing arrays with what it is meant to restore.
func (v *Vault) UpdateSettings(mutate func(*Settings)) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	s := v.contents.Settings
	if s.Appearance == "" {
		s.Appearance = "dark" // the same default `Settings` fills in, so a mutate sees one shape
	}
	// The caller's function runs on a LOCAL copy, outside the door: it comes from another
	// package, so the one closure the door snapshots around stays this package's own.
	mutate(&s)
	return v.mutateLocked(func() { v.contents.Settings = s })
}

// Recent returns a copy of recently opened file paths, newest first.
func (v *Vault) Recent() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.contents.Recent...)
}

// AddRecent records path as the most recent file (deduped, capped) and persists.
func (v *Vault) AddRecent(path string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	out := make([]string, 0, maxRecent)
	out = append(out, path)
	for _, p := range v.contents.Recent {
		if p != path {
			out = append(out, p)
		}
		if len(out) >= maxRecent {
			break
		}
	}
	return v.mutateLocked(func() { v.contents.Recent = out })
}

// LastOpen returns a copy of the file paths that were open when Nib's last window closed, in tab
// order (ADR-085).
func (v *Vault) LastOpen() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.contents.LastOpen...)
}

// SetLastOpen replaces the recorded set and persists. A set equal to the stored one writes
// nothing: the window stream records on every last-window-gone, a reload included, and a reload
// changes no answer.
func (v *Vault) SetLastOpen(paths []string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	if slices.Equal(v.contents.LastOpen, paths) {
		return nil
	}
	out := append([]string(nil), paths...)
	return v.mutateLocked(func() { v.contents.LastOpen = out })
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// persist encrypts the current contents with the content key and writes the vault
// atomically, keeping the existing key slots. It is save() with the lock taken, for the
// three construction paths — Create, OpenSSHAt and Migrate — that hold a Vault nothing
// else can reach yet and so cannot route through mutateLocked.
//
// # Unexported, and that is the point (/pending 549)
//
// This was `Save`, and it had no caller outside this package — the search that says so is
// `grep -rn '\.Save()' --include='*.go'` over the repo, which found Create, OpenSSHAt and
// Migrate here and one in-package test. An exported persist-only door is worth nothing to a
// caller outside the package (every accessor returns a copy, so nothing out there can change
// what save() would write) and costs two things:
//
//   - It re-encrypts under a fresh nonce and durably rewrites the file holding the ONLY copy
//     of the signing identity, for a caller who has changed nothing.
//   - It is a way to persist that does not go through mutateLocked, and
//     TestEveryVaultMutationGoesThroughOneDoor cannot see a caller of it: that scan reads
//     `internal/vault` and nothing else. Its one exemption for this method is sound only
//     because the method mutates nothing, which is a property of this body and of no caller's.
//
// So the compiler holds the line the scan cannot, and
// TestNoExportedDoorPersistsTheVaultWithoutMutating keeps a new exported one from appearing.
//
// held is the cross-process lock where the caller took it itself, because it read the file before
// building v and the read and the write must be one step (OpenSSHAt, Migrate — ADR-154). Nil takes
// it here, for Create, whose file is a placeholder nobody else can have read.
func (v *Vault) persist(held *fileLock) error {
	// The cross-process lock before v.mu, as beginWrite takes them (/pending 975).
	if held == nil {
		lk, err := lockVaultFile(v.path)
		if err != nil {
			return err
		}
		defer lk.release()
		held = lk
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lock = held
	defer func() { v.lock = nil }()
	return v.save()
}

// beginWrite opens one write of the vault: it takes the cross-process lock, then v.mu, then brings
// this value up to date with the file (refresh). end releases both.
//
// **The file lock first, and v.mu only once it is held (/pending 975).** The wait for another
// process's write can last `lockWait` (10 s); taken under v.mu, every accessor in this process — the
// status, the settings, a document's profile fill — waited it out with the writer. Every site that
// takes both takes them in this order (beginWrite, persist, Replace), so two goroutines cannot hold
// one each. v.path never changes after construction, so it is read before v.mu. Every mutator starts here and
// judges nothing before it (TestEveryVaultMutatorBeginsAWrite), because what it judges — is this
// key already authorized, is there anything to prune — must be asked of the vault as it IS, not as
// this process last saw it (ADR-154).
//
// What it costs, on every vault write: one open of the lock file and two lock calls, beside the
// read of the file's first bytes that save() already made. Measured against the durable write it
// precedes in ADR-154.
//
// A vault retired by an import takes neither the lock nor the read: its save refuses with
// ErrReplaced, and the file is no longer its to read.
func (v *Vault) beginWrite() (end func(), err error) {
	v.mu.Lock()
	replaced := v.replaced
	v.mu.Unlock()
	if replaced {
		v.mu.Lock()
		return v.mu.Unlock, nil
	}
	lk, err := lockVaultFile(v.path)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	if v.replaced {
		// An import retired this value while the lock was awaited: its save refuses, and the file is
		// no longer its to read.
		lk.release()
		return v.mu.Unlock, nil
	}
	olderCopy, err := v.refresh()
	if err != nil {
		lk.release()
		v.mu.Unlock()
		return nil, err
	}
	v.lock = lk
	if olderCopy {
		if err := v.restoreOverOlderCopy(); err != nil {
			v.lock = nil
			lk.release()
			v.mu.Unlock()
			return nil, err
		}
	}
	return func() {
		v.lock = nil
		lk.release()
		v.mu.Unlock()
	}, nil
}

// restoreOverOlderCopy writes this value's vault back over an older copy of it that another writer
// left in the file, and records that it did (ADR-159, /pending 873 part 2). Called by beginWrite
// alone, under v.mu and the cross-process lock, when refresh has found the file's generation BELOW
// the one this process last wrote.
//
// # Why here, and not left to the write in hand
//
// The write that follows used to be what restored the file, and nothing said it had. Two things
// were wrong with that. Several mutators return before they save — a key already authorized,
// nothing to prune — so the older copy, with the removed key's slot in it and under the old
// content key, STAYED on disk until some later write happened to change something. And a restore
// nobody is told about leaves the other writer running: it writes its old copy back at its own
// next save, and the removed key is authorized again for as long as that lasts.
//
// So the restore is a write of its own, before the mutator judges anything, and it is counted.
// Through the door with an empty change: what is written is memory exactly as it is.
//
// # What is recorded, and where
//
// A count and the time of the last one, in this value's memory (OlderCopyRestored). Not in the
// vault: it is something this PROCESS saw, about another process that is running now; after a
// restart there is nothing left to act on, and a field in the payload would be one more thing the
// older writer's copy does not carry. Recorded only once the restore has landed — a restore that
// fails is the mutator's error, on every route (ADR-154), and the next write finds the older copy
// again.
//
// # What a lower generation can be
//
// The generation moves only when a key is removed (ADR-144), so this is reached only on a vault
// that has had one removed. The file is then one of two things, which nothing in it tells apart:
// a writer that predates the counter or the lock (a published build, still running) wrote its
// copy back, or another process imported a backup made before the removal. Both are restored
// (ADR-144 decision 5, ADR-154), and the sentence the window shows names both. An import by THIS
// process never reaches here: Replace retires the value, and the vault opened from the imported
// file starts at that file's generation.
func (v *Vault) restoreOverOlderCopy() error {
	if err := v.mutateLocked(func() {}); err != nil {
		return err
	}
	v.restoredAt.Store(time.Now().UnixNano())
	v.restores.Add(1)
	if v.onRestore != nil {
		v.onRestore()
	}
	return nil
}

// OlderCopyRestored reports how many times this value has found an older copy of the vault written
// over its file and put the current one back, and when it last did. Zero and the zero time mean it
// has not happened since this value was opened — which is all it can mean on a vault no key was
// ever removed from, where the generation is 0 and nothing can be below it.
//
// Lock-free, so a status path may read it on every answer. Detection is at this process's next
// vault WRITE and not before: an older copy sits on disk, unreported, for as long as this process
// stores nothing.
func (v *Vault) OlderCopyRestored() (n int, last time.Time) {
	n = int(v.restores.Load())
	if at := v.restoredAt.Load(); at != 0 {
		last = time.Unix(0, at)
	}
	return n, last
}

// NotifyOlderCopyRestored has fn called after every such restore, so a holder can tell the user
// while the other writer is still running. fn runs under this vault's lock: it must return at once
// and must not call the vault.
func (v *Vault) NotifyOlderCopyRestored(fn func()) {
	v.mu.Lock()
	v.onRestore = fn
	v.mu.Unlock()
}

// refresh makes this value's contents and slots the file's, where another process has written the
// file since this value last read or wrote it. Called under v.mu AND the cross-process lock, so
// what it reads is what the write that follows replaces.
//
// # Why (ADR-154, /pending 873)
//
// save() writes the WHOLE vault from memory. Two processes on one config directory each hold a
// copy, and each one's save wrote the file back without what the other had stored since: measured
// with two values on one file, a pinned peer AND a newly authorized key's slot were gone from the
// file after the other process recorded one recent file, with no error anywhere. A lock around the
// write alone orders two such writes and loses the same update. So the write is read-change-write
// under the lock, and this is the read.
//
// # The four answers
//
//   - The file's generation is ABOVE this value's: another process replaced the content key
//     (ADR-144). This value cannot read it — ErrKeyChanged, as save() answered before.
//   - BELOW: a writer that predates the counter wrote its old state over a rotated file. Memory
//     is kept, olderCopy is true, and beginWrite writes memory back at once and records it
//     (restoreOverOlderCopy, ADR-159; ADR-144 decision 5).
//   - The same, under the nonce this value last saw: nothing has been written since. This is every
//     write of a Nib running alone, and it costs the head read and nothing more.
//   - The same, under another nonce: read whole and opened with this value's key. If it opens,
//     memory becomes the file. If it does not, it is a different vault (another process imported
//     a backup) or a damaged one, and writing this value over it would destroy whichever it is —
//     ErrChangedElsewhere.
//
// A file that is absent, empty or not a JSON object has nothing to read, as beforeReplacing says of
// it. A key that has opened nothing on disk (unproven) belongs to a vault being created or
// migrated; no mutator runs on one.
//
// What it does not do: the READ accessors are not refreshed. A process shows the vault as of its
// own last write until its next one; a second process's pinned peer appears here after this
// process next stores anything. Refreshing them costs a file open on every Settings() and Keys()
// call on the request path, and is not done until that is asked for.
func (v *Vault) refresh() (olderCopy bool, err error) {
	if v.unproven {
		return false, nil
	}
	gen, nonce, ok := headOf(v.path)
	switch {
	case !ok:
		return false, nil
	case gen < v.onDisk:
		return true, nil
	case gen > v.onDisk:
		return false, ErrKeyChanged
	case nonce != nil && bytes.Equal(nonce, v.seen):
		return false, nil
	}
	env, err := readEnvelope(filepath.Dir(v.path))
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrChangedElsewhere, err)
	}
	if env.Gen != v.onDisk || env.PQ != v.pq {
		return false, ErrChangedElsewhere
	}
	plain, err := decrypt(v.key, env.Nonce, env.Cipher)
	if err != nil {
		return false, ErrChangedElsewhere
	}
	c, err := decodeContents(plain)
	zero(plain)
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrChangedElsewhere, err)
	}
	v.contents, v.ssh, v.seen = c, env.SSH, env.Nonce
	return false, nil
}

// envelopeVersion is the highest version this build opens, and what it writes for a vault with the post-quantum layer
// (ADR-251). A vault without it is still written as version 2 (envelopeVersionFor) until EnsurePostQuantum gives it one.
const envelopeVersion = 3

// envelopeVersionFor is the version a vault is written as: 3 with the post-quantum layer, else 2.
func envelopeVersionFor(pq string) int {
	if pq != "" {
		return envelopeVersion
	}
	return 2
}

// decodeContents parses a decrypted payload and refuses one written by a newer Nib.
//
// **One door, because the rule had four call sites and would have had four copies.** The
// payload is unmarshalled at four places — the SSH repair path, OpenSSH, the password path
// and the backup validator — and a version gate applied at three of them is a gate that does
// not exist. ADR-009: the rule is written once and every site calls it.
func decodeContents(plain []byte) (Contents, error) {
	var c Contents
	if err := json.Unmarshal(plain, &c); err != nil {
		return Contents{}, err
	}
	if err := checkContentsVersion(c.Version); err != nil {
		return Contents{}, err
	}
	return c, nil
}

// checkEnvelopeVersion refuses a vault written by a NEWER Nib.
//
// Every gate here was `env.Version < 2` — a floor with no ceiling. A vault carrying
// Version 3 sailed through, was decrypted as v2, and `save()` then unconditionally rewrote
// `envelope{Version: 2, …}` — silently downgrading the file and dropping every envelope
// field this build does not know, because encoding/json discards unknown keys. That is
// reached by an ordinary user: a downgrade, a second machine, or a vault synced through a
// shared folder between two versions. The vault holds the only copy of the signing
// identity, so a silent lossy rewrite of it is the worst shape this package has.
func checkEnvelopeVersion(v int) error {
	if v > envelopeVersion {
		return fmt.Errorf("this vault was written by a newer version of Nib (format %d, "+
			"this build understands %d) — update Nib rather than opening it here, or it "+
			"will be rewritten and anything the newer version stored will be lost",
			v, envelopeVersion)
	}
	return nil
}

// save is Save without locking, for callers that already hold v.mu.
func (v *Vault) save() error {
	// A vault whose file has been replaced by an import writes nothing. See Replace.
	if v.replaced {
		return ErrReplaced
	}
	// The check below and the rename are one step between processes only under the cross-process
	// lock, and what is written is the file as it is plus one change only after refresh (ADR-154).
	// Refused here so a new road to save() cannot skip either.
	if v.lock == nil {
		return errors.New("vault: a save was asked for without the vault's file lock held")
	}
	// Stamp the payload version on every write, so a file this build saves is readable back
	// as this build's. Set here rather than at each mutator for the reason save() is the one
	// door they all pass through.
	v.contents.Version = contentsVersion
	plain, err := json.Marshal(v.contents)
	if err != nil {
		return err
	}
	// Zeroed like every read path does.
	//
	// openSSH, OpenSSHAt, Migrate and loadBuiltinSignatures all call zero(plain) with
	// comments explaining that this buffer carries Identity.KeyPEM — the PDF-signing
	// private key — and ExternalSigner.P12. save() dropped it on the floor, and save()
	// runs on every AddRecent, SetSettings, AddImage and AddPinnedPeer, so the heap
	// accumulated plaintext copies of the signing key in proportion to ordinary UI
	// activity. The read path's discipline was undone by the write path.
	defer zero(plain)
	nonce, ct, err := encrypt(v.key, plain)
	if err != nil {
		return err
	}
	out, err := json.Marshal(envelope{Version: envelopeVersionFor(v.pq), Gen: v.gen, Nonce: nonce, Cipher: ct, SSH: v.ssh, PQ: v.pq})
	if err != nil {
		return err
	}
	if err := writeFileAtomic(v.path, out, v.beforeReplacing); err != nil {
		return err
	}
	v.onDisk = v.gen
	v.unproven = false
	v.seen = nonce
	return nil
}

// beforeReplacing is what save() asks between staging the new vault file and renaming it over the
// old one (atomicfile.WriteDurableChecked). An error means the old file stays. Called under v.mu.
//
// # A file under a newer key is not replaced (ADR-144)
//
// A second Nib process opened before a key was removed still holds the OLD content key and the OLD
// slots — the removed one among them. Its next save, of anything at all, would write that state
// back over the rotated file and undo the removal without a word. So the file's generation is read
// here and a higher one than this value last saw refuses the write with ErrKeyChanged. Higher only:
// a LOWER one means a writer that predates the counter got there first, and writing this value's
// state over it is what restores the removal.
//
// What it costs is one open and a read of the file's first bytes per save (generationOf).
//
// **This check and the rename are one step between processes** (ADR-154): save() runs only with
// the cross-process lock held, taken before the file was read (beginWrite), so no other process
// that takes the lock renames between the two. refresh has usually answered the same question a
// moment earlier, under the same lock; it is asked again here because persist's callers do not
// refresh, and because this is the last thing before the rename. A build that predates the lock
// takes none and is not stopped by it.
//
// A file that is absent, empty (Create's placeholder) or unreadable has no generation to defend.
//
// # A key that has opened nothing is proven against the staged file
//
// When unproven, the STAGED file — the bytes the rename will move, read back from disk — must
// carry this value's generation and slots and decrypt with v.key to a payload this build decodes.
// So the old file is replaced only by one this process has opened with the new key.
func (v *Vault) beforeReplacing(staged string) error {
	if gen, ok := generationOf(v.path); ok && gen > v.onDisk {
		return ErrKeyChanged
	}
	if !v.unproven {
		return nil
	}
	raw, err := os.ReadFile(staged)
	if err != nil {
		return fmt.Errorf("the new vault file could not be read back, so the old one was kept: %w", err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("the new vault file did not read back as a vault, so the old one was kept: %w", err)
	}
	same := env.Version == envelopeVersionFor(v.pq) && env.PQ == v.pq && env.Gen == v.gen && len(env.SSH) == len(v.ssh)
	for i := 0; same && i < len(env.SSH); i++ {
		same = env.SSH[i].PubKey == v.ssh[i].PubKey && bytes.Equal(env.SSH[i].Wrapped, v.ssh[i].Wrapped)
	}
	if !same {
		return errors.New("the new vault file did not read back with the keys it was written with, so the old one was kept")
	}
	plain, err := decrypt(v.key, env.Nonce, env.Cipher)
	if err != nil {
		return errors.New("the new vault file did not open with its new key, so the old one was kept")
	}
	_, err = decodeContents(plain)
	zero(plain)
	if err != nil {
		return fmt.Errorf("the new vault file's contents did not read back, so the old one was kept: %w", err)
	}
	return nil
}

// generationHead is how much of a vault file generationOf reads. `{"version":2,"gen":` and twenty
// digits are under forty bytes.
const generationHead = 128

// generationOf reads the content-key generation of the vault file at path. ok is false when there
// is no file, or it is empty, or its head is not a JSON object — none of which is a generation.
//
// **It reads the HEAD of the file, not the file, and that rests on who writes it.** Every vault
// file is json.Marshal of `envelope`, by this build or an older one, and Marshal writes fields in
// the struct's order: version, then gen when it is not zero, then the nonce and the ciphertext. So
// the generation is the second key or it is absent, and the first key that is neither says it is 0.
// Parsing the whole file to learn that was measured first and refused: 12.7µs, 1.4ms and 33.7ms at
// 621 B, 274 KB and 7.3 MB — a seventh of a save at the middle size and nearly half of one at the
// largest, on every AddRecent. A file some other program wrote with the key further in reads as
// generation 0 and is not defended; TestAStaleProcessCannotWriteItsOldKeyOverTheRotatedFile goes
// red if `envelope` is ever reordered so that this build's own files are among them.
func generationOf(path string) (gen uint64, ok bool) {
	gen, _, ok = headOf(path)
	return gen, ok
}

// headOf is generationOf's read, and also hands back the nonce — the key Marshal writes next, and
// inside the same 128 bytes (`{"version":2,"gen":` twenty digits `,"nonce":"` sixteen characters).
// The nonce is what says WHICH write of a generation the file is (refresh). It is nil where the
// head did not hold one; ok and gen are what generationOf has always answered.
func headOf(path string) (gen uint64, nonce []byte, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, nil, false
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, generationHead))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return 0, nil, false
	}
	sawGen := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return gen, nil, sawGen
		}
		switch tok {
		case "version":
			var version int
			if dec.Decode(&version) != nil {
				return 0, nil, false
			}
		case "gen":
			if sawGen || dec.Decode(&gen) != nil {
				return 0, nil, false
			}
			sawGen = true
		case "nonce":
			if dec.Decode(&nonce) != nil {
				nonce = nil
			}
			return gen, nonce, true
		default:
			return gen, nil, true
		}
	}
}

// mutateLocked applies apply to the vault held in memory, persists the result, and puts memory
// back exactly as it was when the write fails. Callers already hold v.mu — the contract save()
// states above, and for its reason.
//
// # The rule, and why it is ONE door (ADR-009, /pending 510)
//
// A mutator that assigns and then fails to persist leaves memory AHEAD of disk: the running Nib
// behaves as though the change was stored, and the next launch disagrees. Nineteen mutators here
// assigned and then saved, over twenty-two call sites. FOUR restored by hand —
// SetIdentityIfAbsent, PruneCeremonyInvitations, PruneCeremonySecrets, and UpdateSettings, which
// proved the shape on one field (/pending 519) — and fifteen did not. That is fifteen places the
// rule did not reach and four copies of it where it did. This is that shape over everything save()
// persists, and TestEveryVaultMutationGoesThroughOneDoor asserts the ROUTING rather than comparing
// the copies.
//
// # The snapshot is the MARSHALLED payload, and that is the whole correctness of it
//
// A struct copy — `before := v.contents` — shares every slice's backing array, the profile map and
// the two pointers, so "restore" puts a header back over bytes the mutation has already
// overwritten. It is vacuous at four of the sites routed here and looks right at every one of
// them: DeleteImage filters `Images[:0]` IN PLACE; AddCeremonySecret writes through
// `&v.contents.CeremonySecrets[i]`, having already zeroed the secret it replaces; and
// AddCeremonyInvitation and addPinned each assign into an element of a shared array. A rollback
// test written over a plain string field passes under either copy, which is how a shallow
// snapshot ships.
//
// Marshalling is deep by construction AND total — it covers a field nobody has added yet, where a
// hand-written deep copy silently stops covering one the day it is added, which is the same silent
// vacuity in slower motion. Measured against the save it precedes: 167µs for a vault holding three
// 50 KB images and 6.3µs for one holding none, against 10.4ms and 12.9ms for save() itself, whose
// durable write dominates. It is taken BEFORE apply runs, so a payload this build cannot marshal
// fails with nothing yet changed.
//
// # v.ssh is marshalled for the SAME reason, and it used to be a promise instead (/pending 549)
//
// It was `append([]Slot(nil), v.ssh...)` — one level deep — under a comment saying that was enough
// because "nothing anywhere mutates a Slot's Wrapped bytes in place". The enumeration behind that
// promise holds: every write to a `Slot.Wrapped` in this repo is a whole-slot composite literal
// with a freshly wrapped key (newSealed, sealBuiltins in builtin.go, and AddKey), and RemoveKey's
// in-place shift only moves whole structs, which is what the one-level copy was there for.
//
// It is a promise all the same, and the paragraph above already says what a promise buys: a
// hand-written copy silently stops covering the field nobody has added yet. `Slot` gains a second
// `[]byte`, or one rewrap writes through `&v.ssh[i]` the way AddCeremonySecret already writes
// through `&v.contents.CeremonySecrets[i]`, and the rollback goes vacuous on the half of the vault
// that decides WHO CAN OPEN IT — with the four-site rollback test still green, because Keys() does
// not expose Wrapped and cannot see it.
//
// Measured before taking it, because the door runs on every AddRecent — so on opening any PDF
// (11th-gen i5-1155G7, 400-byte wrapped keys, `-benchtime 3s`): the marshal costs 1.2µs at one
// slot, 3.9µs at three and 9.1µs at eight, against 318ns/758ns/1.8µs for the copy it replaces and
// 10.4ms for the save() it precedes. Three orders of magnitude under the write it is protecting.
// The unmarshal — 30µs to 115µs over the same range — runs only on the failure path.
//
// # apply runs UNDER the lock, so it must not touch this vault and must not do I/O
//
// v.mu is a plain sync.Mutex and is not reentrant: an apply that calls a Vault method deadlocks,
// and it would hang rather than fail, which is the one failure shape a test cannot report crisply.
// Validation and refusals belong at the caller, before it gets here. That is also why this takes
// the lock FROM its caller rather than acquiring it: a mutator that had to read, release, then
// call a locking door would be the lost update /pending 519 removed.
func (v *Vault) mutateLocked(apply func()) error {
	before, err := json.Marshal(v.contents)
	if err != nil {
		return err
	}
	// Scrubbed like save() scrubs its own plaintext, and for the same reason: this buffer is a
	// second copy of Identity.KeyPEM and ExternalSigner.P12, and it exists on every AddRecent.
	defer zero(before)
	beforeSlots, err := json.Marshal(v.ssh)
	if err != nil {
		return err
	}
	// Wrapped keys are ciphertext rather than secrets, but this package zeroes on every other
	// discard path and an exception nobody wrote down is how that discipline erodes.
	defer zero(beforeSlots)
	// The content key, its generation and whether it is proven are the third thing save() writes
	// from, since RemoveKey replaces the key (ADR-144). The key is kept as its slice AND its bytes:
	// the slice so a mutation that swaps in a new one is undone by putting the old one back, the
	// bytes so one that wrote into it in place is undone too. A header alone is the shallow copy
	// the two sections above are about.
	keyBefore, genBefore, unprovenBefore := v.key, v.gen, v.unproven
	pqBefore, pqFileBefore := v.pq, v.pqFile
	keyBytes := append([]byte(nil), v.key...)
	defer zero(keyBytes)

	apply()

	serr := v.save()
	if serr == nil {
		return nil
	}
	// Through decodeContents, not a bare json.Unmarshal: TestEveryContentsDecodeGoesThroughTheDoor
	// says exactly one function may decode a payload, and a rollback is no reason for a fifth
	// site. Its version gate cannot refuse these bytes — they are this process's own contents,
	// marshalled a few lines above and never newer than what this build writes — so the door
	// costs nothing here and keeps that rule at one site.
	//
	// The failure is unreachable by construction and reported rather than swallowed, because the
	// alternative is leaving memory silently ahead of disk, which is the state this door exists to
	// prevent. encoding/json allocates for every string and base64 field, so nothing in `restored`
	// aliases `before` and the deferred scrub cannot reach it.
	restored, uerr := decodeContents(before)
	if uerr != nil {
		return fmt.Errorf("%w (and the vault in memory could not be rolled back: %v)", serr, uerr)
	}
	// Both halves are decoded before EITHER is assigned, so a rollback that cannot complete
	// leaves memory as the mutation left it rather than half-restored — a vault whose contents
	// are the old ones and whose key slots are the new ones is a state neither disk nor memory
	// has ever held.
	var restoredSlots []Slot
	if uerr := json.Unmarshal(beforeSlots, &restoredSlots); uerr != nil {
		return fmt.Errorf("%w (and the vault's key slots could not be rolled back: %v)", serr, uerr)
	}
	v.contents = restored
	v.ssh = restoredSlots
	v.key = keyBefore
	copy(v.key, keyBytes)
	v.gen, v.unproven = genBefore, unprovenBefore
	v.pq, v.pqFile = pqBefore, pqFileBefore
	return serr
}

func readEnvelope(dir string) (*envelope, error) {
	raw, err := os.ReadFile(Path(dir))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: corrupt vault: %w", ErrUnreadable, err)
	}
	// **The refusal lives HERE, not at each caller.** It was written at three of the six
	// readEnvelope callers, and the three it missed were the three where it matters most or
	// where it is hardest to see: Migrate, which decrypts and then unconditionally rewrites
	// the file through newSealed + Save — the exact silent-downgrade path the refusal was
	// written to stop, reached by an ordinary user with a synced vault; NeedsMigration,
	// which answers `env.Version < 2` about a file it may not understand; and Slots, which
	// would list the key slots of a vault this build must not touch.
	//
	// A rule copied to some callers is not a rule. Nothing legitimately reads an envelope
	// from a newer build — a v1 password vault is OLDER and still passes, which is what
	// Migrate needs.
	if err := checkEnvelopeVersion(env.Version); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	return &env, nil
}

// --- AES-256-GCM helpers ------------------------------------------------------

// zero overwrites b — best-effort scrubbing of secret material before GC.
func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func encrypt(key, plaintext []byte) (nonce, ciphertext []byte, err error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return nonce, gcm.Seal(nil, nonce, plaintext, nil), nil
}

func decrypt(key, nonce, ciphertext []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	// `Open` PANICS on a nonce of the wrong length rather than returning an error, and the nonce is
	// read from the vault file — so a damaged or hand-edited vault took the process down instead of
	// failing to unlock.
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("vault: nonce is %d bytes, want %d", len(nonce), gcm.NonceSize())
	}
	return gcm.Open(nil, nonce, ciphertext, nil) // errors on wrong key / tampering
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// ErrReplaced is what a vault refuses every write with once an imported backup has been written
// over its file. The change it was asked to store is not in the vault Nib now has open.
var ErrReplaced = errors.New("this vault was replaced by an imported backup, so the change was " +
	"not stored")

// Replace writes raw — a backup the caller has already validated — over the vault file at path,
// and RETIRES held, the vault open on that file, inside the same critical section. It is the one
// door for writing a vault from outside this package (handleVaultImport); anything that is NOT a
// vault calls internal/atomicfile directly and chooses its own mode.
//
// **Why the retirement is inside the write, not beside it (/pending 731).** This was
// `WriteFileAtomicDurable` — the bytes and nothing else — and the import then dropped the server's
// pointer to the old vault. Nothing retired the old value, and three kinds of holder outlive that
// pointer: a request that took `vaultFrom(r)` before the import, a delivery round, and a close-out
// sweep. Any one of them saving afterwards re-encrypted the OLD contents over the import, so the
// running process showed the imported vault and the next launch opened the one the user replaced.
// Taking held's lock first means a save already in flight finishes before the import lands, and
// every save after it refuses with ErrReplaced (mutateLocked puts memory back, as on any failed
// write). held is nil when no vault is open; then there is nothing to retire.
//
// **It is still the vault's durable writer.** `internal/server` once had a function of the same
// name as this one's predecessor with a different contract — it renamed atomically and never
// fsynced — and the import used it to replace `vault.nib`, so a power loss inside the writeback
// window left the vault present and garbage while the original, the only copy of the identity, was
// already gone (/pending 287). That twin is gone; this keeps the fsync on the file and its parent.
func Replace(path string, held *Vault, raw []byte) error {
	// Written as this build writes a vault (/pending 991): `headOf` reads the generation from the file's HEAD, which
	// rests on `envelope`'s field order, so a backup a JSON tool re-ordered read as generation 0 — and another Nib
	// holding the vault took the import for an older copy and wrote its own over it (ADR-159), with a false notice.
	raw, err := canonicalEnvelope(raw)
	if err != nil {
		return err
	}
	// Under the cross-process lock like every other rename over the vault (ADR-154), so an import
	// cannot land between another process's read of the file and its write. That process's next
	// write then reads the import and either opens it or refuses (refresh). The file lock first, then
	// v.mu, as beginWrite takes them (/pending 975).
	lk, err := lockVaultFile(path)
	if err != nil {
		return err
	}
	defer lk.release()
	if held != nil {
		held.mu.Lock()
		defer held.mu.Unlock()
	}
	if held == nil {
		return writeFileAtomic(path, raw, nil)
	}
	if err := writeFileAtomic(path, raw, nil); err != nil {
		return err
	}
	held.replaced = true
	return nil
}

// canonicalEnvelope is raw re-written through `envelope`, in its field order — the one order `headOf` reads. A key
// this build does not know is not kept: nothing in this build would read it.
func canonicalEnvelope(raw []byte) ([]byte, error) {
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, fmt.Errorf("vault: the backup is not a vault file: %w", err)
	}
	return json.Marshal(e)
}

// writeFileAtomic is the vault's durable write: 0600, via internal/atomicfile.
//
// **The implementation moved out at P07.S02a** and the mode stayed here, which is the split
// that matters — the vault holds keys, so its perm is not a caller's choice. The rule itself
// now has one door for the three consumers that need it (this, the vault import, and the
// ceremony mirror); it had two implementations with different contracts before, and this
// file's own comment above records what that cost.
//
// check is atomicfile.WriteDurableChecked's: asked between the staging and the rename, and an
// error from it leaves the file at path as it was. save() passes beforeReplacing; Replace, which
// writes a backup the caller has validated over a vault it is retiring, passes nil.
//
// A var so a test can make a Save fail after Create has claimed the name.
var writeFileAtomic = func(path string, data []byte, check func(staged string) error) error {
	return atomicfile.WriteDurableChecked(path, data, 0o600, check)
}

// --- ceremony secrets (P07.S02a) ---------------------------------------------

// CeremonySecrets returns every secret held for one ceremony, deep-copied.
//
// Deep-copied like PinnedPeers, and here it is not merely tidy: the slices are 32-byte
// channel secrets, and handing a caller the backing array would let anything downstream
// mutate the vault's own copy without going through save().
func (v *Vault) CeremonySecrets(ceremony string) []CeremonySecret {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []CeremonySecret
	for _, s := range v.contents.CeremonySecrets {
		if s.Ceremony != ceremony {
			continue
		}
		out = append(out, CeremonySecret{
			Ceremony:    s.Ceremony,
			Fingerprint: append([]byte(nil), s.Fingerprint...),
			Secret:      append([]byte(nil), s.Secret...),
		})
	}
	return out
}

// CeremonySecret returns one party's secret for one ceremony.
func (v *Vault) CeremonySecret(ceremony string, fingerprint []byte) ([]byte, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, s := range v.contents.CeremonySecrets {
		if s.Ceremony == ceremony && bytes.Equal(s.Fingerprint, fingerprint) {
			return append([]byte(nil), s.Secret...), true
		}
	}
	return nil, false
}

// AddCeremonySecret stores one party's invitation secret and persists the vault.
//
// Upsert by (ceremony, fingerprint) like addPinned, so re-issuing an invitation to one party
// replaces that party's secret rather than accumulating two rows for one seat — of which
// only one would ever be found again.
func (v *Vault) AddCeremonySecret(ceremony string, fingerprint, secret []byte) error {
	if ceremony == "" {
		// The same refusal PruneCeremonyPeers makes, for the same reason: there is no
		// ceremony called "", and a secret filed under one is a secret nothing can prune.
		return errors.New("a ceremony secret needs a ceremony id")
	}
	if len(fingerprint) == 0 || len(secret) == 0 {
		return errors.New("a ceremony secret needs a party and a secret")
	}
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	idx := -1
	for i := range v.contents.CeremonySecrets {
		if v.contents.CeremonySecrets[i].Ceremony == ceremony &&
			bytes.Equal(v.contents.CeremonySecrets[i].Fingerprint, fingerprint) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return v.mutateLocked(func() {
			v.contents.CeremonySecrets = append(v.contents.CeremonySecrets, CeremonySecret{
				Ceremony:    ceremony,
				Fingerprint: append([]byte(nil), fingerprint...),
				Secret:      append([]byte(nil), secret...),
			})
		})
	}
	return v.mutateLocked(func() {
		s := &v.contents.CeremonySecrets[idx]
		// Zero the one being replaced. PruneCeremonySecrets does this below with the reason at
		// the line — "do not let the old backing array outlive it" — and re-issuing an
		// invitation drops a 32-byte secret exactly as removing one does. Same rule, and it was
		// applied at one of the two places it applies.
		//
		// It zeroes BEFORE the write where the prune zeroes after, and the door is what makes
		// the difference safe: this scrub destroys an array the snapshot has already copied, so
		// a failed save puts the old secret back. The prune's `going` slices are not copied
		// anywhere, so scrubbing those early would be the loss it describes.
		zero(s.Secret)
		s.Secret = append([]byte(nil), secret...)
	})
}

// AddCeremonyInvitation stores this machine's own invitation for one ceremony and persists.
//
// Upsert by ceremony, like AddCeremonySecret: accepting the same invitation twice — which the
// accept route is deliberately idempotent about — replaces the row rather than growing a second one
// that nothing would ever find.
//
// The text is stored exactly as it was accepted. It is not re-encoded and not normalised: the value
// that round-trips is the value the parser already said yes to.
func (v *Vault) AddCeremonyInvitation(ceremony, invitation string) error {
	if ceremony == "" {
		// The refusal AddCeremonySecret and PruneCeremonyPeers both make, for the same reason:
		// a row filed under "" is a row no prune can name.
		return errors.New("a stored invitation needs a ceremony id")
	}
	if invitation == "" {
		return errors.New("a stored invitation needs an invitation")
	}
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	for i := range v.contents.CeremonyInvitations {
		if v.contents.CeremonyInvitations[i].Ceremony == ceremony {
			return v.mutateLocked(func() {
				v.contents.CeremonyInvitations[i].Invitation = invitation
			})
		}
	}
	return v.mutateLocked(func() {
		v.contents.CeremonyInvitations = append(v.contents.CeremonyInvitations,
			CeremonyInvitation{Ceremony: ceremony, Invitation: invitation})
	})
}

// SetCeremonyDraft stores the convener's unfinished setup, replacing any previous one.
//
// **An empty draft CLEARS rather than storing an empty string**, which is what makes "the user
// emptied the form" and "there is nothing to restore" the same state. Storing `""` would leave a
// row that every reader has to special-case, and `omitempty` would drop it from the file anyway —
// so the two spellings would disagree about what a saved-empty draft is.
func (v *Vault) SetCeremonyDraft(draft string) error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	return v.mutateLocked(func() { v.contents.CeremonyDraft = draft })
}

// CeremonyDraft returns the stored setup draft, or "" and false when there is none.
//
// Absence and an empty draft are the same answer here BY CONSTRUCTION — see SetCeremonyDraft —
// which is why this returns a bool rather than leaving callers to compare against "".
func (v *Vault) CeremonyDraft() (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.contents.CeremonyDraft, v.contents.CeremonyDraft != ""
}

// ClearCeremonyDraft removes the stored draft. It is the door `convene` consumes through (P03.S03),
// and it is idempotent: clearing a draft that is not there is not an error, because the caller's
// question is "is it gone" and not "did I remove it".
func (v *Vault) ClearCeremonyDraft() error {
	end, err := v.beginWrite()
	if err != nil {
		return err
	}
	defer end()
	if v.contents.CeremonyDraft == "" {
		return nil
	}
	return v.mutateLocked(func() { v.contents.CeremonyDraft = "" })
}

// CeremonyInvitationFor returns this machine's stored invitation for one ceremony.
func (v *Vault) CeremonyInvitationFor(ceremony string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.contents.CeremonyInvitations {
		if c.Ceremony == ceremony {
			return c.Invitation, true
		}
	}
	return "", false
}

// PruneCeremonyInvitations removes this machine's stored invitation for one ceremony.
//
// It ships in the same change as the write, and that is not a convention — it is the specific harm
// D29 exists to prevent, arriving through its own fix. An invitation carries the ceremony's secret,
// so a write with no delete is key material at rest for as long as the vault lives. The two callers
// are the two sites that already prune ceremony material: the convene rollback, and a decline.
//
// **What it does NOT cover, said here rather than discovered:** a ceremony that COMPLETES. There is
// no close-out caller in this tree for the convener's secrets either — `PruneCeremonySecrets`' only
// production caller is the rollback — so this makes an invitee symmetric with a convener rather than
// better than one. The close-out that prunes both is P08.S06's.
func (v *Vault) PruneCeremonyInvitations(ceremony string) (int, error) {
	end, err := v.beginWrite()
	if err != nil {
		return 0, err
	}
	defer end()
	if ceremony == "" {
		return 0, errors.New("prune needs a ceremony id")
	}
	var kept []CeremonyInvitation
	n := 0
	for _, c := range v.contents.CeremonyInvitations {
		if c.Ceremony == ceremony {
			n++
			continue
		}
		kept = append(kept, c)
	}
	if n == 0 {
		return 0, nil // nothing to write, and a save() here would be a disk write per decline
	}
	// Restore on a failed save, for PruneCeremonySecrets' reason: the in-memory and on-disk views
	// of the vault must not disagree about what this machine still holds. The restore was written
	// here; it is the door's now (/pending 510).
	if err := v.mutateLocked(func() { v.contents.CeremonyInvitations = kept }); err != nil {
		return 0, err
	}
	return n, nil
}

// PruneCeremonySecrets removes every secret for one ceremony. Returns how many went.
//
// The teardown half, and it exists in the same slice as the write for a reason recorded at
// P07.S02a's grill: `RemoveMirror` and `PruneCeremonyPeers` both shipped with ZERO production
// callers, so the ceremony's residue already had two owners that were never wired. A third
// write with no delete would be the same shape again, and this one is key material.
func (v *Vault) PruneCeremonySecrets(ceremony string) (int, error) {
	end, err := v.beginWrite()
	if err != nil {
		return 0, err
	}
	defer end()
	if ceremony == "" {
		return 0, errors.New("prune needs a ceremony id")
	}
	var kept []CeremonySecret
	var going [][]byte
	n := 0
	for _, s := range v.contents.CeremonySecrets {
		if s.Ceremony == ceremony {
			going = append(going, s.Secret)
			n++
			continue
		}
		kept = append(kept, s)
	}
	if n == 0 {
		return 0, nil // nothing matched, so nothing to write — `PruneCeremonyInvitations`' reason
	}
	// **Zero only once the removal is DURABLE.** The first draft zeroed inside the loop, so a
	// failing save() left the on-disk vault still holding every secret while the in-memory
	// copies were already scrubbed — key material at rest with nothing in the process that
	// could re-write or re-read it, and the caller (unconvene) discards the error. The door's
	// restore keeps the two views of the vault agreeing; the scrub stays out here, after it, so
	// it runs only on the durable path — `going` points into the arrays that were live when the
	// snapshot was taken, and a rollback re-reads the secrets from that snapshot rather than
	// from them.
	if err := v.mutateLocked(func() { v.contents.CeremonySecrets = kept }); err != nil {
		return 0, err
	}
	for _, sec := range going {
		zero(sec)
	}
	return n, nil
}
