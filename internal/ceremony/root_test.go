package ceremony

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInStoreNamesTheCeremonysWorkingFoldersOnly(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "ceremonies", "x", "doc.pdf")
	ended := filepath.Join(root, "ended", "x", "doc.pdf")
	beside := filepath.Join(root, "kept.pdf")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.MkdirAll(filepath.Join(root, "ceremonies", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "ceremonies", "x"), link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, path string
		want       bool
	}{
		{"live", in, true}, {"ended", ended, true}, {"beside the store", beside, false},
		{"the store folder itself", filepath.Join(root, "ceremonies"), false},
		{"a link into the live folder", filepath.Join(link, "doc.pdf"), true},
		{"empty", "", false},
	} {
		if got := InStore(root, c.path); got != c.want {
			t.Errorf("%s: InStore = %v, want %v", c.name, got, c.want)
		}
	}
	if InStore("nib", in) {
		t.Error("a relative root must answer false, as storeDir refuses it")
	}
}

// TestInStoreKnowsTheStoreByIdentity — /pending 1006. On a case-insensitive filesystem `~/NIB/ceremonies/x/doc.pdf`
// is the store, and a comparison of names says it is not, so a ceremony's own copy reached Open Recent (ADR-212). The
// same shape on Linux: an alias of the store whose next folder does not exist yet, which resolving symlinks cannot
// follow (the resolve of a missing folder fails). Both are answered by asking the filesystem which folder it is.
func TestInStoreKnowsTheStoreByIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ceremonies"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Join(root, "ceremonies"), alias); err != nil {
		t.Fatal(err)
	}
	if !InStore(root, filepath.Join(alias, "x", "doc.pdf")) {
		t.Error("a path through an alias of the store, under a folder not made yet, is in the store")
	}
	if InStore(root, filepath.Join(t.TempDir(), "x", "doc.pdf")) {
		t.Error("a path in another folder is not in the store")
	}
	if InStore(root, alias) {
		t.Error("the store folder itself, through an alias, is not inside the store")
	}
	if folded := strings.ToUpper(root); folded != root {
		if fi, err := os.Stat(folded); err == nil {
			if ri, _ := os.Stat(root); os.SameFile(fi, ri) && !InStore(root, filepath.Join(folded, "ceremonies", "x", "doc.pdf")) {
				t.Error("on a case-insensitive filesystem, the store named in other letters is the store")
			}
		}
	}
}
