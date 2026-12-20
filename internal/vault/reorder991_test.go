package vault

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// reordered is raw with its top-level keys written in alphabetical order (cipher first) — what a JSON tool that sorts, or
// a hand edit, makes of a backup.
func reordered(t *testing.T, raw []byte) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteString(":")
		b.Write(m[k])
	}
	b.WriteString("}")
	return []byte(b.String())
}

// TestAReorderedBackupIsImportedAtItsGeneration — /pending 991 (1). `Replace` wrote an import as it came, and the head
// `headOf` reads rests on `envelope`'s order: a backup at generation 1 with its keys re-ordered read as generation 0,
// so another Nib holding the vault at 1 took it for an older copy and wrote its own over the import (ADR-159).
func TestAReorderedBackupIsImportedAtItsGeneration(t *testing.T) {
	v, dir, pubs, _ := threeKeyVault(t)
	if err := v.RemoveKey(pubs[1]); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if gen, ok := generationOf(Path(dir)); !ok || gen != 1 {
		t.Fatalf("setup: the rotated vault reads generation %d (%v), want 1", gen, ok)
	}
	back := reordered(t, raw)
	if strings.HasPrefix(string(back), `{"version"`) {
		t.Fatal("setup: the re-ordered backup still starts with version")
	}
	other := t.TempDir()
	if err := Replace(Path(other), nil, back); err != nil {
		t.Fatal(err)
	}
	if gen, ok := generationOf(Path(other)); !ok || gen != 1 {
		t.Errorf("the imported backup reads generation %d (%v), want 1 — its keys were written as they came", gen, ok)
	}
	if err := Replace(Path(other), nil, []byte("not a vault")); err == nil {
		t.Error("a file that is not a vault was written over the vault")
	}
}
