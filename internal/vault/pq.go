package vault

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"

	"nib/internal/atomicfile"
	"nib/internal/sshkey"
)

// The post-quantum layer (ADR-251, /pending 985).
//
// A version-3 vault seals its content key twice in every slot: first to the vault's own hybrid post-quantum age
// identity (ML-KEM-768 + X25519, `age.HybridRecipient`), then that to the slot's SSH key. Opening a slot needs the SSH
// key AND the identity file, so a copy of vault.nib harvested today stays sealed if either half holds: the SSH layer
// alone is classical, the post-quantum layer alone is stored beside the key it answers to.
//
// There is ONE identity per vault, not one per key: a slot added for another computer is sealed to the same recipient,
// and that computer needs a copy of the file beside its own SSH key. The file sits beside the SSH key that opened the
// vault (beside a key recorded at no path, in ~/.ssh), and its name is drawn from the recipient, so two vaults on one
// machine never share a name.
//
// The SSH layer is the OUTER one on purpose: a missing or passphrase-protected SSH key is reported exactly as it always
// was, and the directory to look for the identity in is known only once the SSH layer has said which key opened it.

const (
	pqFilePrefix = "nib-vault-"
	pqFileSuffix = ".key"
	// maxPQFileBytes bounds the read of an identity file: the identity is 77 characters and the comment above it a
	// line; anything larger is not one.
	maxPQFileBytes = 4 << 10
)

// ErrPQKeyMissing is a version-3 vault whose SSH key was found and whose post-quantum key file was not, or was not this
// vault's. The error carrying it is a *PQKeyMissingError, which names the file.
var ErrPQKeyMissing = errors.New("the vault's post-quantum key file is missing")

// PQKeyMissingError names the post-quantum key file a vault needs and did not find where it looked. Wrong is set when a
// file was there and it is not this vault's.
type PQKeyMissingError struct {
	Path  string
	Wrong bool
}

func (e *PQKeyMissingError) Error() string {
	if e.Wrong {
		return fmt.Sprintf("%s is not this vault's post-quantum key file", e.Path)
	}
	return fmt.Sprintf("the vault's post-quantum key file %s is missing", e.Path)
}

func (e *PQKeyMissingError) Is(target error) bool { return target == ErrPQKeyMissing }

// pqFileName is the identity file's name for a recipient: `nib-vault-<first 8 hex of SHA-256(recipient)>.key`.
func pqFileName(recipient string) string {
	sum := sha256.Sum256([]byte(recipient))
	return pqFilePrefix + hex.EncodeToString(sum[:4]) + pqFileSuffix
}

// PQFileBeside is where a vault sealed to recipient keeps its identity file for the SSH key at keyPath: in the key's
// own directory, and in ~/.ssh for a key recorded at no path. "" when there is no directory to name.
func PQFileBeside(keyPath, recipient string) string {
	dir := ""
	if keyPath != "" {
		dir = filepath.Dir(keyPath)
	} else if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, ".ssh")
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, pqFileName(recipient))
}

// pqLookup is where a vault sealed to pq looks for its identity file when the SSH key at opened has unwrapped a slot:
// beside that key, beside every key the vault records, then ~/.ssh — the name is the vault's own, so a file found
// under it anywhere is a candidate, and openPQ checks it is the identity. It answers the first that exists, else the
// place beside the opening key, which is where a missing file is said to belong.
func pqLookup(pq, opened string, slots []Slot) string {
	if pq == "" {
		return ""
	}
	want := PQFileBeside(opened, pq)
	seen := map[string]bool{}
	try := func(p string) bool {
		if p == "" || seen[p] {
			return false
		}
		seen[p] = true
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	}
	if try(want) {
		return want
	}
	for _, s := range slots {
		if s.KeyPath != "" {
			if p := PQFileBeside(s.KeyPath, pq); try(p) {
				return p
			}
		}
	}
	if p := PQFileBeside("", pq); try(p) {
		return p
	}
	return want
}

// pqFileText is what an identity file holds: one comment line saying what it is, then the identity.
func pqFileText(id *age.HybridIdentity) []byte {
	return []byte("# Nib vault post-quantum key. Keep it beside your SSH key: the vault opens only with both.\n" + id.String() + "\n")
}

// readPQIdentity reads an identity file: a regular file of at most maxPQFileBytes, its first line that is not a comment
// or blank being the identity.
func readPQIdentity(path string) (*age.HybridIdentity, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPQFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPQFileBytes {
		return nil, fmt.Errorf("%s is larger than any post-quantum key file", path)
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return age.ParseHybridIdentity(line)
	}
	return nil, fmt.Errorf("%s holds no post-quantum key", path)
}

// writePQIdentity creates path holding id — never replacing anything there — durably, and then reads it back FROM DISK
// and checks it is id, before anything is sealed to it. A vault sealed to an identity that did not land would open
// nowhere.
func writePQIdentity(path string, id *age.HybridIdentity) error {
	if path == "" {
		return errors.New("there is no folder to keep the vault's post-quantum key file in")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := atomicfile.CreateDurable(path, pqFileText(id), 0o600); err != nil {
		return err
	}
	got, err := readPQIdentity(path)
	if err != nil {
		return fmt.Errorf("the post-quantum key file %s did not read back: %w", path, err)
	}
	if got.Recipient().String() != id.Recipient().String() {
		return fmt.Errorf("the post-quantum key file %s did not read back as the key written", path)
	}
	return nil
}

// newPQIdentity draws a vault's identity and writes it beside the SSH key at keyPath. It answers the recipient and the
// file's path.
func newPQIdentity(keyPath string) (recipient, file string, err error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", "", err
	}
	recipient = id.Recipient().String()
	file = PQFileBeside(keyPath, recipient)
	if err := writePQIdentity(file, id); err != nil {
		return "", "", err
	}
	return recipient, file, nil
}

// sealKey seals the content key to one slot's SSH key, inside the post-quantum layer when the vault has one (pq is its
// recipient). The one door every slot is sealed through.
func sealKey(key []byte, pubLine, pq string) ([]byte, error) {
	if pq == "" {
		return sshkey.Wrap(key, pubLine)
	}
	rcpt, err := age.ParseHybridRecipient(pq)
	if err != nil {
		return nil, fmt.Errorf("the vault's post-quantum key is not readable: %w", err)
	}
	var inner bytes.Buffer
	w, err := age.Encrypt(&inner, rcpt)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(key); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return sshkey.Wrap(inner.Bytes(), pubLine)
}

// openPQ peels the post-quantum layer off what a slot's SSH key unwrapped (inner), with the identity file at file. A
// vault without the layer (pq "") answers inner as it is. The identity must be the vault's own: its recipient is
// compared with the envelope's before it is used.
func openPQ(inner []byte, pq, file string) ([]byte, error) {
	if pq == "" {
		return inner, nil
	}
	if file == "" {
		return nil, &PQKeyMissingError{Path: pqFileName(pq)}
	}
	id, err := readPQIdentity(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &PQKeyMissingError{Path: file}
		}
		return nil, &PQKeyMissingError{Path: file, Wrong: true}
	}
	if id.Recipient().String() != pq {
		return nil, &PQKeyMissingError{Path: file, Wrong: true}
	}
	r, err := age.Decrypt(bytes.NewReader(inner), id)
	if err != nil {
		return nil, &PQKeyMissingError{Path: file, Wrong: true}
	}
	key, err := io.ReadAll(r)
	if err != nil {
		return nil, &PQKeyMissingError{Path: file, Wrong: true}
	}
	return key, nil
}

// EnsurePostQuantum gives a version-2 vault the post-quantum layer (ADR-251): a new identity file beside the SSH key
// that unlocked this session, written and read back before anything is sealed to it; then a NEW content key, sealed
// inside the layer to every slot's SSH key, generation one up, the file written as version 3. It answers whether it
// changed the vault; a vault that already has the layer is left as it is.
//
// The content key is replaced, as RemoveKey replaces it (ADR-144), because the layer protects nothing otherwise: a copy
// of the file made before the upgrade opens with the SSH key alone, and under the old key it would open every copy made
// after. A copy made before it still opens with the SSH key alone, and what was inside it may have been copied: that is
// declared, not repaired.
//
// All or nothing, through mutateLocked: on any failure the file, the slots and the key are the old ones and the vault
// stays open as version 2. The identity file is left where it was written, unused, and never removed: a save that
// failed after its rename would leave a vault sealed to it.
func (v *Vault) EnsurePostQuantum() (changed bool, err error) {
	end, err := v.beginWrite()
	if err != nil {
		return false, err
	}
	defer end()
	if v.replaced {
		return false, ErrReplaced
	}
	if v.pq != "" {
		return false, nil
	}
	pq, file, err := newPQIdentity(v.opened)
	if err != nil {
		return false, fmt.Errorf("could not write the vault's post-quantum key file: %w", err)
	}
	newKey := make([]byte, keyLen)
	if _, err := rand.Read(newKey); err != nil {
		return false, err
	}
	slots, err := resealSlots(newKey, v.ssh, -1, pq)
	if err != nil {
		zero(newKey)
		return false, err
	}
	oldKey := v.key
	err = v.mutateLocked(func() {
		v.ssh = slots
		v.key = newKey
		v.gen++
		v.unproven = true
		v.pq, v.pqFile = pq, file
	})
	// As RemoveKey: whichever key the vault is NOT holding is scrubbed.
	if sameArray(v.key, newKey) {
		zero(oldKey)
	} else {
		zero(newKey)
	}
	return err == nil, err
}

// PQKeyFile answers where this session found or wrote the vault's post-quantum key file, "" for a vault without the
// layer.
func (v *Vault) PQKeyFile() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pq == "" {
		return ""
	}
	return v.pqFile
}

// OpenSSHWithPQFile is the way out of a missing post-quantum key file (ADR-251), as OpenSSHAt is for a moved SSH key:
// the user points at a copy of the file (identityPath). It is checked to be THIS vault's identity, then copied beside
// the SSH key that opens a slot — never over a file already there — and the vault is opened as every launch opens it,
// so the next launch finds the file too. passphrase is for a passphrase-protected SSH key, nil otherwise.
func OpenSSHWithPQFile(dir, identityPath string, passphrase []byte) (*Vault, error) {
	env, err := readEnvelope(dir)
	if err != nil {
		return nil, err
	}
	if env.Version < 2 || len(env.SSH) == 0 {
		return nil, ErrNeedsMigration
	}
	if env.PQ == "" {
		return nil, errors.New("this vault has no post-quantum key file to point at")
	}
	id, err := readPQIdentity(identityPath)
	if err != nil {
		return nil, &PQKeyMissingError{Path: identityPath, Wrong: !errors.Is(err, os.ErrNotExist)}
	}
	if id.Recipient().String() != env.PQ {
		return nil, &PQKeyMissingError{Path: identityPath, Wrong: true}
	}
	var slotErr error
	for _, slot := range env.SSH {
		inner, opened, ok, uerr := unwrapSlot(slot, passphrase)
		if !ok {
			if slotErr == nil || errors.Is(uerr, sshkey.ErrWrongPassphrase) || errors.Is(uerr, sshkey.ErrPassphraseRequired) {
				slotErr = uerr
			}
			continue
		}
		zero(inner)
		dest := PQFileBeside(openedPath(slot, opened), env.PQ)
		if have, rerr := readPQIdentity(dest); rerr == nil {
			if have.Recipient().String() != env.PQ {
				return nil, fmt.Errorf("%s is already there and is another vault's post-quantum key file; move it aside and try again", dest)
			}
		} else if _, serr := os.Lstat(dest); serr == nil {
			return nil, fmt.Errorf("%s is already there and is not a post-quantum key file; move it aside and try again", dest)
		} else if werr := writePQIdentity(dest, id); werr != nil {
			return nil, fmt.Errorf("could not copy the post-quantum key file to %s: %w", dest, werr)
		}
		return openSSH(dir, passphrase)
	}
	return nil, noSlotOpened(slotErr, false, nil)
}
