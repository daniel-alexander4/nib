package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nib/internal/sshkey"
	"nib/internal/vault"
)

// ADR-251, /pending 985: the vault's post-quantum key file, as the window meets it.

// vaultFileVersion reads the envelope version off the vault file.
func vaultFileVersion(t *testing.T, configDir string) (int, string) {
	t.Helper()
	raw, err := os.ReadFile(vault.Path(configDir))
	if err != nil {
		t.Fatal(err)
	}
	var head struct {
		Version int    `json:"version"`
		PQ      string `json:"pq"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		t.Fatal(err)
	}
	return head.Version, head.PQ
}

// A missing post-quantum key file is its own state, naming the file; pointing at a copy unlocks and puts it back, so
// the next launch opens without asking.
func TestAMissingPostQuantumFileIsSaidAndAPointedCopyUnlocks(t *testing.T) {
	ts, srv := startServerWith(t)
	authedClient(t, ts)
	c := newClient(t)
	keys := getPQKeys(t, c, ts.URL)
	file := keys.PQKeyFile
	if file == "" || !strings.HasPrefix(filepath.Base(file), "nib-vault-") {
		t.Fatalf("the keys page names no post-quantum key file: %+v", keys)
	}
	kept := filepath.Join(t.TempDir(), "kept.key")
	if err := os.Rename(file, kept); err != nil {
		t.Fatal(err)
	}

	ts2, _ := startServerOverSameHome(t, srv.configDir)
	c2 := newClient(t)
	st := getStatus(t, c2, ts2.URL)
	if st.State != "pq-key-missing" || st.PQKeyFile != file || st.PQKeyWrong {
		t.Fatalf("status without the file = %+v, want pq-key-missing naming %s", st, file)
	}
	// A path that holds nothing, then another vault's file: refused, and the state stands.
	for _, p := range []string{filepath.Join(t.TempDir(), "none.key"), ts2Other(t)} {
		body, _ := json.Marshal(map[string]string{"path": p})
		res, err := c2.Post(ts2.URL+"/api/ssh/pqkey", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("pointing at %s = %d, want 400", p, res.StatusCode)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("a refused file was put in place")
	}
	body, _ := json.Marshal(map[string]string{"path": kept})
	res, err := c2.Post(ts2.URL+"/api/ssh/pqkey", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var after statusResponse
	json.NewDecoder(res.Body).Decode(&after)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || after.State != "ready" {
		t.Fatalf("pointing at the copy = %d %q, want 200 ready", res.StatusCode, after.State)
	}
	ts3, _ := startServerOverSameHome(t, srv.configDir)
	if st := getStatus(t, newClient(t), ts3.URL); st.State != "ready" {
		t.Errorf("the next launch = %q, want ready with the file back beside the key", st.State)
	}
}

// getPQKeys reads the keys page's answer.
func getPQKeys(t *testing.T, c *http.Client, base string) keysResponse {
	t.Helper()
	res, err := c.Get(base + "/api/ssh/keys")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var k keysResponse
	if err := json.NewDecoder(res.Body).Decode(&k); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("keys: %d %v", res.StatusCode, err)
	}
	return k
}

// ts2Other writes another vault's post-quantum key file under the expected shape of name.
func ts2Other(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id")
	pub, err := sshkey.Generate(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Create(filepath.Join(dir, "cfg"), pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	return v.PQKeyFile()
}

// A version-2 vault — as every build before ADR-251 wrote it — is given the layer when it is unlocked: version 3 on
// disk, a recipient, the file beside the key, and the keys page names it.
func TestAnOlderVaultGetsThePostQuantumLayerWhenItIsUnlocked(t *testing.T) {
	ts, srv := startServerWith(t)
	_ = ts
	home := os.Getenv("HOME")
	keyPath := filepath.Join(home, ".ssh", "id_ed25519")
	pub, err := sshkey.Generate(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	writeVersion2Vault(t, srv.configDir, pub, keyPath)
	if v, pq := vaultFileVersion(t, srv.configDir); v != 2 || pq != "" {
		t.Fatalf("setup: version %d", v)
	}
	ts2, _ := startServerOverSameHome(t, srv.configDir)
	c := newClient(t)
	if st := getStatus(t, c, ts2.URL); st.State != "ready" {
		t.Fatalf("the older vault did not unlock: %+v", st)
	}
	v, pq := vaultFileVersion(t, srv.configDir)
	if v != 3 || !strings.HasPrefix(pq, "age1pq1") {
		t.Fatalf("after its unlock the vault is version %d with recipient %.10q, want 3 with the layer", v, pq)
	}
	keys := getPQKeys(t, c, ts2.URL)
	if keys.PQKeyFile != filepath.Join(home, ".ssh", filepath.Base(keys.PQKeyFile)) || keys.PQProblem != "" {
		t.Errorf("the keys page: file %q, problem %q; want the file beside the key and no problem", keys.PQKeyFile, keys.PQProblem)
	}
	if _, err := os.Stat(keys.PQKeyFile); err != nil {
		t.Errorf("the post-quantum key file is not there: %v", err)
	}
}

// writeVersion2Vault writes the version-2 format exactly as builds before ADR-251 wrote it: a content key wrapped to
// the SSH key alone, AES-GCM over the contents, no `pq` field. A fixture of a frozen format, held here so the server's
// upgrade path meets a real one.
func writeVersion2Vault(t *testing.T, configDir, pub, keyPath string) {
	t.Helper()
	key := make([]byte, 32)
	rand.Read(key)
	wrapped, err := sshkey.Wrap(key, pub)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	ct := gcm.Seal(nil, nonce, []byte(`{"version":3}`), nil)
	env := map[string]any{
		"version": 2, "nonce": nonce, "cipher": ct,
		"ssh": []vault.Slot{{PubKey: pub, KeyPath: keyPath, Wrapped: wrapped}},
	}
	raw, _ := json.Marshal(env)
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vault.Path(configDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
