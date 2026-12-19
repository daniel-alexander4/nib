package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/ssh"

	"nib/internal/vault"
)

// The two pre-unlock routes that had no Go test of their own (/pending 11): the vault package
// tests `OpenSSHWithPassphrase` and `Migrate`, and `test/ui/unlock.test.mjs` and
// `test/jsdom/migrate.test.mjs` drive the screens against an intercepted status. Nothing joined
// them: a passphrase reaching `/api/ssh/unlock` and opening a real vault, or a password reaching
// `/api/ssh/migrate` and re-keying a real one, on a real server.

func postAuthJSON(t *testing.T, c *http.Client, url string, v any) (int, statusResponse) {
	t.Helper()
	body, _ := json.Marshal(v)
	resp, err := c.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st statusResponse
	json.NewDecoder(resp.Body).Decode(&st)
	return resp.StatusCode, st
}

// passphraseKey writes an ed25519 private key encrypted under passphrase, as ssh-keygen -N would.
func passphraseKey(t *testing.T, dir, passphrase string) (keyPath, pubLine string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "nib-test", []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	keyPath = filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return keyPath, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
}

func TestAPassphraseKeyUnlocksTheVaultThroughTheRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	configDir := t.TempDir()
	keyPath, pubLine := passphraseKey(t, t.TempDir(), "hunter2")
	if _, err := vault.Create(configDir, pubLine, keyPath); err != nil {
		t.Fatal(err)
	}
	ts, _ := startServerOverSameHome(t, configDir)
	c := newClient(t)
	if st := getStatus(t, c, ts.URL); st.State != "key-locked" {
		t.Fatalf("a vault sealed to a passphrase-protected key reports %q, want key-locked — the route below would not be the way in", st.State)
	}

	if code, _ := postAuthJSON(t, c, ts.URL+"/api/ssh/unlock", map[string]string{"passphrase": "nope"}); code != http.StatusUnauthorized {
		t.Errorf("a wrong passphrase answered %d, want 401", code)
	}
	if st := getStatus(t, c, ts.URL); st.State != "key-locked" {
		t.Errorf("a wrong passphrase left the vault %q, want key-locked", st.State)
	}
	code, st := postAuthJSON(t, c, ts.URL+"/api/ssh/unlock", map[string]string{"passphrase": "hunter2"})
	if code != http.StatusOK || st.State != "ready" {
		t.Fatalf("the right passphrase answered %d with state %q, want 200 and ready", code, st.State)
	}
	if st := getStatus(t, c, ts.URL); st.State != "ready" {
		t.Errorf("after the unlock the server reports %q, want ready", st.State)
	}
}

// writeVersion1Vault writes the retired password format by hand: argon2id over the password,
// AES-256-GCM over the contents, `version: 1` and the KDF in the envelope. It is a fixture of an
// on-disk format nothing writes any more, so it is spelled out rather than borrowed from the
// vault package's own tests.
func writeVersion1Vault(t *testing.T, dir, password string, profile map[string]string) {
	t.Helper()
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, 1, 8*1024, 4, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	plain, _ := json.Marshal(map[string]any{"profile": profile})
	raw, _ := json.Marshal(map[string]any{
		"version": 1,
		"nonce":   nonce,
		"cipher":  gcm.Seal(nil, nonce, plain, nil),
		"kdf":     map[string]any{"time": 1, "memory": 8 * 1024, "threads": 4, "salt": salt},
	})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vault.Path(dir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAPasswordVaultMigratesThroughTheRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	configDir := t.TempDir()
	writeVersion1Vault(t, configDir, "old secret", map[string]string{"email": "someone@example.com"})
	ts, _ := startServerOverSameHome(t, configDir)
	c := newClient(t)
	if st := getStatus(t, c, ts.URL); st.State != "migrate" {
		t.Fatalf("a version 1 vault reports %q, want migrate — the route below would not be the way in", st.State)
	}

	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if code, _ := postAuthJSON(t, c, ts.URL+"/api/ssh/migrate", enrollRequest{Mode: "create", KeyPath: keyPath, Password: "wrong"}); code != http.StatusUnauthorized {
		t.Errorf("a wrong password answered %d, want 401", code)
	}
	if !vault.NeedsMigration(configDir) {
		t.Fatal("a wrong password re-keyed the vault")
	}
	// /pending 1026: the refused attempt prepared no key, so the same choice can be made again.
	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a migration refused for a wrong password left a key at %s (%v)", keyPath, err)
	}
	// The right password and a key that cannot be prepared: the key's refusal, and nothing written.
	missing := filepath.Join(t.TempDir(), "no_such_key")
	if code, _ := postAuthJSON(t, c, ts.URL+"/api/ssh/migrate", enrollRequest{Mode: "use", KeyPath: missing, Password: "old secret"}); code != http.StatusBadRequest {
		t.Errorf("a migration naming a key that is not there answered %d, want 400 (could not prepare key)", code)
	}
	if !vault.NeedsMigration(configDir) {
		t.Fatal("a migration whose key could not be prepared re-keyed the vault")
	}
	code, st := postAuthJSON(t, c, ts.URL+"/api/ssh/migrate", enrollRequest{Mode: "create", KeyPath: keyPath, Password: "old secret"})
	if code != http.StatusOK || st.State != "ready" {
		t.Fatalf("the right password answered %d with state %q, want 200 and ready", code, st.State)
	}
	if vault.NeedsMigration(configDir) {
		t.Error("the route answered ready and the file on disk is still the password format")
	}
	// The re-keyed file opens with the key alone, and holds what the old one held.
	v, err := vault.OpenSSH(configDir)
	if err != nil {
		t.Fatalf("the migrated vault does not open with its key: %v", err)
	}
	if got := v.Profile()["email"]; got != "someone@example.com" {
		t.Errorf("the migrated vault's profile email is %q, want the old vault's", got)
	}
}
