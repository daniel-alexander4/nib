package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"nib/internal/sshkey"
)

// ADR-251, /pending 985: the vault opens only with its SSH key AND its post-quantum key file.

// A new vault is version 3 with the layer, its file beside the key, readable by the user alone; it opens with both and
// with neither half alone.
func TestANewVaultOpensOnlyWithItsSSHKeyAndItsPostQuantumFile(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	v, err := Create(dir, pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	env := mustEnvelope(t, dir)
	if env.Version != 3 || !strings.HasPrefix(env.PQ, "age1pq1") {
		t.Fatalf("a new vault is version %d with recipient %.12q, want 3 and an age1pq1 recipient", env.Version, env.PQ)
	}
	file := v.PQKeyFile()
	if file != filepath.Join(filepath.Dir(keyPath), pqFileName(env.PQ)) {
		t.Errorf("the post-quantum key file is %s, want it beside %s", file, keyPath)
	}
	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the post-quantum key file: %v, mode %v, want 0600", err, fi.Mode().Perm())
	}
	if _, err := OpenSSH(dir); err != nil {
		t.Fatalf("with both: %v", err)
	}
	// The SSH layer alone opens nothing: what it unwraps is not the content key.
	inner, err := sshkey.Unwrap(env.SSH[0].Wrapped, keyPath, env.SSH[0].PubKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, derr := decrypt(inner, env.Nonce, env.Cipher); derr == nil {
		t.Fatal("the SSH key alone decrypts the vault")
	}
	// Without the file: the file is named, and it is not "key missing".
	moved := filepath.Join(t.TempDir(), "kept.key")
	if err := os.Rename(file, moved); err != nil {
		t.Fatal(err)
	}
	_, err = OpenSSH(dir)
	var miss *PQKeyMissingError
	if !errors.As(err, &miss) || !errors.Is(err, ErrPQKeyMissing) || miss.Path != file || miss.Wrong || errors.Is(err, ErrKeyMissing) {
		t.Fatalf("without the file: %v, want ErrPQKeyMissing naming %s", err, file)
	}
	// Another vault's identity under the name is not this vault's.
	other, _ := age.GenerateHybridIdentity()
	if err := os.WriteFile(file, pqFileText(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSSH(dir); !errors.As(err, &miss) || !miss.Wrong {
		t.Fatalf("with another vault's file: %v, want ErrPQKeyMissing marked wrong", err)
	}
	if err := os.Rename(moved, file); err != nil {
		t.Fatal(err)
	}
	// Without the SSH key: key missing, as it always was (the SSH layer is the outer one).
	if err := os.Rename(keyPath, keyPath+".gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSSH(dir); !errors.Is(err, ErrKeyMissing) {
		t.Fatalf("without the SSH key: %v, want ErrKeyMissing", err)
	}
}

// The upgrade gives a version-2 vault the layer and a NEW content key: a copy made before it opens nothing written
// after, and the vault opens again with both.
func TestTheUpgradeReplacesTheContentKeyAndWritesVersion3(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	createV2(t, dir, pub, keyPath)
	v, err := OpenSSH(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.AddRecent("/kept-across.pdf"); err != nil {
		t.Fatal(err)
	}
	before := mustEnvelope(t, dir)
	if before.Version != 2 || before.PQ != "" || v.PQKeyFile() != "" {
		t.Fatalf("setup: the vault is version %d with recipient %q", before.Version, before.PQ)
	}
	oldKey, err := sshkey.Unwrap(before.SSH[0].Wrapped, keyPath, before.SSH[0].PubKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := v.EnsurePostQuantum()
	if err != nil || !changed {
		t.Fatalf("EnsurePostQuantum = %v, %v; want changed", changed, err)
	}
	after := mustEnvelope(t, dir)
	if after.Version != 3 || after.PQ == "" || after.Gen != before.Gen+1 {
		t.Fatalf("after the upgrade: version %d, gen %d (was %d), recipient set %v", after.Version, after.Gen, before.Gen, after.PQ != "")
	}
	if plain, derr := decrypt(oldKey, after.Nonce, after.Cipher); derr == nil {
		zero(plain)
		t.Error("the content key a pre-upgrade copy holds decrypts the vault written after the upgrade")
	}
	if v.PQKeyFile() == "" {
		t.Error("the upgraded vault names no post-quantum key file")
	}
	re, err := OpenSSH(dir)
	if err != nil {
		t.Fatalf("the upgraded vault does not open: %v", err)
	}
	if got := re.Recent(); len(got) != 1 || got[0] != "/kept-across.pdf" {
		t.Errorf("the contents did not survive the upgrade: %v", got)
	}
	if changed, err := re.EnsurePostQuantum(); changed || err != nil {
		t.Errorf("a second upgrade = %v, %v; want nothing changed", changed, err)
	}
	if mustEnvelope(t, dir).Gen != after.Gen {
		t.Error("a vault that already had the layer was written again")
	}
}

// A failed upgrade leaves the file, the slots, the key and the layer as they were, and the vault still opens.
func TestAFailedUpgradeLeavesTheVaultAsItWas(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	createV2(t, dir, pub, keyPath)
	v, err := OpenSSH(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(Path(dir))
	keyBefore := append([]byte(nil), v.key...)
	saved := writeFileAtomic
	writeFileAtomic = func(string, []byte, func(string) error) error { return errors.New("disk full") }
	_, err = v.EnsurePostQuantum()
	writeFileAtomic = saved
	if err == nil {
		t.Fatal("an upgrade whose write failed reported success")
	}
	if got, _ := os.ReadFile(Path(dir)); !bytes.Equal(got, raw) {
		t.Error("the file changed under a failed upgrade")
	}
	if v.PQKeyFile() != "" || v.pq != "" || !bytes.Equal(v.key, keyBefore) {
		t.Error("memory kept the upgrade the file does not have")
	}
	if err := v.AddRecent("/after.pdf"); err != nil {
		t.Fatalf("the vault cannot be written after a failed upgrade: %v", err)
	}
	if env := mustEnvelope(t, dir); env.Version != 2 || env.PQ != "" {
		t.Errorf("after a failed upgrade the vault was written as version %d", env.Version)
	}
	if _, err := OpenSSH(dir); err != nil {
		t.Fatalf("the vault does not open after a failed upgrade: %v", err)
	}
	// A folder that cannot take the file refuses the upgrade before anything is sealed.
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(ro, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	v.opened = filepath.Join(ro, "id_ed25519")
	if _, err := v.EnsurePostQuantum(); err == nil {
		t.Fatal("an upgrade whose post-quantum key file could not be written reported success")
	}
	if env := mustEnvelope(t, dir); env.Version != 2 {
		t.Error("the vault was upgraded without its post-quantum key file")
	}
}

// The recipient sits after the nonce, so headOf still reads the generation and the nonce from the first bytes of a
// version-3 file — the stale-copy check rests on it (ADR-154).
func TestAVersion3FileKeepsItsGenerationAndNonceAtItsHead(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	v, err := Create(dir, pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	_, nonce, ok := headOf(Path(dir))
	if !ok || nonce == nil || !bytes.Equal(nonce, v.seen) {
		t.Fatalf("headOf on a version-3 file: ok %v, nonce read %v", ok, nonce != nil)
	}
}

// An import refuses a version-3 backup whose post-quantum key file this machine lacks, naming it — and accepts it with
// the file.
func TestValidateRefusesABackupWithoutItsPostQuantumFile(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	v, err := Create(dir, pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(Path(dir))
	if err := Validate(raw); err != nil {
		t.Fatalf("with the file: %v", err)
	}
	file := v.PQKeyFile()
	if err := os.Rename(file, file+".away"); err != nil {
		t.Fatal(err)
	}
	err = Validate(raw)
	if !errors.Is(err, ErrPQKeyMissing) || !strings.Contains(err.Error(), file) {
		t.Fatalf("without the file: %v, want ErrPQKeyMissing naming %s", err, file)
	}
}

// Pointing at a copy of the file opens the vault and puts the file back beside the key; another vault's file is
// refused and nothing is written.
func TestPointingAtTheFileOpensTheVaultAndPutsItBack(t *testing.T) {
	dir := t.TempDir()
	pub, keyPath := newKey(t)
	v, err := Create(dir, pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	file := v.PQKeyFile()
	kept := filepath.Join(t.TempDir(), "copy.key")
	if err := os.Rename(file, kept); err != nil {
		t.Fatal(err)
	}
	other, _ := age.GenerateHybridIdentity()
	wrong := filepath.Join(t.TempDir(), "other.key")
	if err := os.WriteFile(wrong, pqFileText(other), 0o600); err != nil {
		t.Fatal(err)
	}
	var miss *PQKeyMissingError
	if _, err := OpenSSHWithPQFile(dir, wrong, nil); !errors.As(err, &miss) || !miss.Wrong {
		t.Fatalf("another vault's file: %v, want refused as wrong", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("a refused file was copied into place")
	}
	if _, err := OpenSSHWithPQFile(dir, kept, nil); err != nil {
		t.Fatalf("pointing at the copy: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the file was not put back beside the key: %v", err)
	}
	if _, err := OpenSSH(dir); err != nil {
		t.Fatalf("the next launch does not open: %v", err)
	}
}

// Another computer's key is sealed inside the same layer: it opens with that key and a copy of the file beside it.
func TestAnotherComputersKeyNeedsACopyOfTheFile(t *testing.T) {
	dir := t.TempDir()
	pubA, keyA := newKey(t)
	v, err := Create(dir, pubA, keyA)
	if err != nil {
		t.Fatal(err)
	}
	pubB, keyB := newKey(t)
	if err := v.AddKey(pubB, keyB); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(Path(dir))
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	inner, err := sshkey.Unwrap(env.SSH[1].Wrapped, keyB, pubB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, derr := decrypt(inner, env.Nonce, env.Cipher); derr == nil {
		t.Fatal("key B's slot opens without the post-quantum layer")
	}
	if _, err := openPQ(inner, env.PQ, v.PQKeyFile()); err != nil {
		t.Fatalf("key B's slot does not open with the vault's file: %v", err)
	}
}
