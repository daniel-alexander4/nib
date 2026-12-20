package vault

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// TestAnOldVaultsKeyDerivationIsBoundedBeforeItRuns — /pending 991 (3). Migrate ran a v1 file's Argon2 parameters as
// written: a zero thread count or time panics inside argon2, and a memory figure is allocated whole. The bounds refuse
// such a file before the derivation; the parameters a build wrote still open (the migration tests).
func TestAnOldVaultsKeyDerivationIsBoundedBeforeItRuns(t *testing.T) {
	for name, k := range map[string]kdf{
		"no threads":  {Time: 1, Memory: 8 * 1024, Threads: 0},
		"no time":     {Time: 0, Memory: 8 * 1024, Threads: 4},
		"4 TiB":       {Time: 1, Memory: ^uint32(0), Threads: 4},
		"many passes": {Time: 1 << 20, Memory: 8 * 1024, Threads: 4},
	} {
		dir := t.TempDir()
		k.Salt = make([]byte, 16)
		raw, _ := json.Marshal(envelope{Version: 1, Nonce: make([]byte, 12), Cipher: make([]byte, 32), KDF: &k})
		if err := os.WriteFile(Path(dir), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		prepare := func() (string, string, error) { pub, path := newKey(t); return pub, path, nil }
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: the derivation ran and panicked: %v", name, r)
				}
			}()
			if _, err := Migrate(dir, "pw", prepare); !errors.Is(err, errKDFParameters) {
				t.Errorf("%s: Migrate answered %v, want errKDFParameters", name, err)
			}
		}()
	}
}
