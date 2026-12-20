package vault

import (
	"errors"
	"os"
	"testing"
)

// TestAFailedFirstSaveRemovesOnlyItsOwnPlaceholder — /pending 991 (2). Create claims the file with an empty placeholder
// and removes it when the first save fails; the removal was unlocked and unconditional, so a vault another process
// wrote over the placeholder before the failure — an import — was deleted with it. Both arms: the vault written there
// stays; the placeholder alone is still taken away.
func TestAFailedFirstSaveRemovesOnlyItsOwnPlaceholder(t *testing.T) {
	pub, keyPath := newKey(t)
	saved := writeFileAtomic
	t.Cleanup(func() { writeFileAtomic = saved })

	imported := []byte(`{"version":2,"nonce":"AA==","cipher":"AA=="}`)
	dir := t.TempDir()
	writeFileAtomic = func(path string, _ []byte, _ func(string) error) error {
		if err := os.WriteFile(path, imported, 0o600); err != nil { // another process's import lands first
			t.Fatal(err)
		}
		return ErrKeyChanged
	}
	if _, err := Create(dir, pub, keyPath); err == nil {
		t.Fatal("setup: the first save did not fail")
	}
	if got, err := os.ReadFile(Path(dir)); err != nil || string(got) != string(imported) {
		t.Errorf("the vault another process wrote over the placeholder is %q (%v); want it kept", got, err)
	}

	dir = t.TempDir()
	writeFileAtomic = func(string, []byte, func(string) error) error { return errors.New("disk full") }
	if _, err := Create(dir, pub, keyPath); err == nil {
		t.Fatal("setup: the first save did not fail")
	}
	if _, err := os.Lstat(Path(dir)); !os.IsNotExist(err) {
		t.Errorf("the empty placeholder survived a failed first save (%v)", err)
	}
}
