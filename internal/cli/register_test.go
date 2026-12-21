package cli

import (
	"strings"
	"testing"

	"nib/internal/pdfops"
)

// The registry layout is table-tested from any platform on purpose: the write
// itself is Windows-only, so without this the entries would be exercised only on
// the one OS this repo's tests never run on.
func TestAssociationEntries(t *testing.T) {
	// A path with a space, because "C:\Program Files\..." is the normal case and
	// an unquoted command breaks on it.
	const exe = `C:\Program Files\Nib\nib-1.101.2-windows-amd64.exe`
	want := `"` + exe + `" "%1"`

	byPath := map[string]regEntry{}
	for _, e := range associationEntries(exe) {
		byPath[e.Path+"|"+e.Name] = e
	}

	for _, tc := range []struct{ key, value string }{
		{`Nib.Document\shell\open\command|`, want},
		{`Applications\nib-1.101.2-windows-amd64.exe\shell\open\command|`, want},
	} {
		got, ok := byPath[tc.key]
		if !ok {
			t.Fatalf("no entry for %q; got %v", tc.key, byPath)
		}
		if got.Value != tc.value {
			t.Errorf("%s = %q, want %q", tc.key, got.Value, tc.value)
		}
		// The document argument must be quoted separately, or a PDF whose name
		// contains a space arrives as two arguments and neither is the file.
		if !strings.HasSuffix(got.Value, `"%1"`) {
			t.Errorf("%s does not pass a quoted %%1: %q", tc.key, got.Value)
		}
	}

	// Presence in OpenWithProgids is what actually lists Nib for PDFs.
	if _, ok := byPath[`.pdf\OpenWithProgids|Nib.Document`]; !ok {
		t.Error("no .pdf\\OpenWithProgids\\Nib.Document entry — Nib would not appear in Open with")
	}
	if _, ok := byPath[`Applications\nib-1.101.2-windows-amd64.exe\SupportedTypes|.pdf`]; !ok {
		t.Error("no SupportedTypes .pdf entry")
	}
}

// The Applications key is keyed by the file name the user actually runs. The
// published binaries are nib-<version>-windows-<arch>.exe, so a hardcoded
// "nib.exe" would register a program that does not exist on their disk.
func TestAssociationEntriesUseTheRealBinaryName(t *testing.T) {
	for _, name := range []string{`nib.exe`, `nib-1.101.2-windows-arm64.exe`, `renamed by the user.exe`} {
		entries := associationEntries(`C:\tools\` + name)
		found := false
		for _, e := range entries {
			if strings.HasPrefix(e.Path, `Applications\`+name+`\`) {
				found = true
			}
		}
		if !found {
			t.Errorf("no Applications\\%s key; entries: %v", name, entries)
		}
	}
}

// Unregister must not delete .pdf\OpenWithProgids: that key is shared with every
// other PDF application, so removing it would silently deregister the user's
// other readers. Only our value inside it may go.
func TestUnregisterNeverDeletesTheSharedKey(t *testing.T) {
	for _, k := range ownedKeys(`C:\tools\nib.exe`) {
		if strings.Contains(k, "OpenWithProgids") {
			t.Errorf("ownedKeys includes the shared key %q — deleting it would deregister other PDF apps", k)
		}
		if strings.HasPrefix(k, ".") {
			t.Errorf("ownedKeys includes %q, an extension's key, which is not ours to delete", k)
		}
	}
}

// Keys are deleted deepest-first, because Windows refuses to delete a key that
// still has subkeys — a shallow-first order silently leaves the tree behind.
func TestOwnedKeysAreDeepestFirst(t *testing.T) {
	keys := ownedKeys(`C:\tools\nib.exe`)
	for i, k := range keys {
		for _, later := range keys[i+1:] {
			if strings.HasPrefix(k, later+`\`) {
				continue // correct: the deeper key k comes before its parent
			}
			if strings.HasPrefix(later, k+`\`) {
				t.Errorf("%q is deleted before its child %q, which will fail", k, later)
			}
		}
	}
}

// Nib is offered in "Open with" for PDF, EPUB and Markdown only (ADR-249), each under a ProgId of its own named
// with the table's label: a shared "PDF Document" ProgId would label a .md a PDF once the user made Nib its
// default. Every other row is written by no register and still taken back by every removal, because an older
// Nib registered every row (ADR-215).
func TestOnlyTheAssociatedFormatsAreRegisteredAndEveryFormatIsRemoved(t *testing.T) {
	const exe = `C:\tools\nib.exe`
	byPath := map[string]regEntry{}
	for _, e := range associationEntries(exe) {
		byPath[e.Path+"|"+e.Name] = e
	}
	owned := map[string]bool{}
	for _, k := range ownedKeys(exe) {
		owned[k] = true
	}
	shared := map[string]bool{}
	for _, v := range sharedValues() {
		shared[v.Path+"|"+v.Name] = true
	}
	associated := 0
	for _, f := range pdfops.Formats() {
		id := `Nib.` + f.Key
		if !owned[id] {
			t.Errorf("a removal would leave %s behind", id)
		}
		for _, e := range f.Exts {
			key := "." + e + `\OpenWithProgids|` + id
			if !shared[key] {
				t.Errorf("a removal would not take back %s", key)
			}
		}
		if !f.Associate {
			for k := range byPath {
				if strings.HasPrefix(k, id+"|") || strings.HasPrefix(k, id+`\`) || strings.HasSuffix(k, "|"+id) {
					t.Errorf("register writes %s for %s, which Nib no longer claims", k, f.Key)
				}
			}
			for _, e := range f.Exts {
				if _, ok := byPath[`Applications\nib.exe\SupportedTypes|.`+e]; ok {
					t.Errorf("register lists .%s as a supported type", e)
				}
			}
			continue
		}
		associated++
		if got := byPath[id+"|"].Value; got != f.Label {
			t.Errorf("%s names its type %q, want the table's label %q", id, got, f.Label)
		}
		if !strings.HasSuffix(byPath[id+`\shell\open\command|`].Value, `"%1"`) {
			t.Errorf("%s has no open command", id)
		}
		for _, e := range f.Exts {
			key := "." + e + `\OpenWithProgids|` + id
			if _, ok := byPath[key]; !ok {
				t.Errorf("no %s entry: Nib would not appear in Open with for .%s", key, e)
			}
			if _, ok := byPath[`Applications\nib.exe\SupportedTypes|.`+e]; !ok {
				t.Errorf("no SupportedTypes entry for .%s", e)
			}
		}
	}
	if associated != 2 {
		t.Errorf("%d formats are registered beside PDF, want 2 (EPUB and Markdown)", associated)
	}
}

// `nib register` removes before it writes, and its removal is the same as `nib unregister`'s: a re-register
// over an older Nib's every-format registration leaves only what this one offers.
func TestRegisterTakesBackWhatAnOlderNibRegistered(t *testing.T) {
	const exe = `C:\tools\nib.exe`
	values, keys, write := registerPlan(exe)
	if len(values) != len(sharedValues()) || len(keys) != len(ownedKeys(exe)) {
		t.Fatalf("register removes %d values and %d keys; unregister removes %d and %d", len(values), len(keys), len(sharedValues()), len(ownedKeys(exe)))
	}
	removed := map[string]bool{}
	for _, v := range values {
		removed[v.Path+"|"+v.Name] = true
	}
	if !removed[`.docx\OpenWithProgids|Nib.docx`] {
		t.Error("register leaves an older Nib's .docx registration in place")
	}
	if len(write) != len(associationEntries(exe)) {
		t.Errorf("register writes %d entries, want associationEntries' %d", len(write), len(associationEntries(exe)))
	}
}
