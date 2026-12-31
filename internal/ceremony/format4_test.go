package ceremony

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// format4ID is the ceremony in testdata/format4: a convened, unsigned document closed out by v2.80.0, under record
// format 4 and digest rule 9. The folder is byte for byte what `CloseOutMirror` left in `~/nib/ended/<id>`.
const format4ID = "e155c85a1d09112162d4549f9d29801d"

// TestAFormat4CeremonyIsReadForGood — ADR-262, /pending 1033. The dispute surface exists for a ceremony that ended long
// ago, and it reads two records: the one inside the document and the one beside the stored copy. Both must still be read
// by every later build. The folder is FROZEN: a build that cannot read it has stranded the ceremonies its users already
// closed, so a red here is answered by keeping format 4's reading, never by making the folder again.
func TestAFormat4CeremonyIsReadForGood(t *testing.T) {
	root := t.TempDir()
	dst, err := EndedDir(root, format4ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"record.json", "document.pdf", "document.sha256"} {
		b, err := os.ReadFile(filepath.Join("testdata", "format4", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := os.ReadFile(filepath.Join("testdata", "format4", "document.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	// The document's own record first: the route asks it before it looks for any stored copy.
	named, err := CheckRecord(doc, time.Now())
	if err != nil {
		t.Fatalf("the record inside a format-4 document is refused: %v", err)
	}
	if named.Version != 4 || named.ID != format4ID {
		t.Fatalf("setup: the frozen document names format %d, ceremony %s", named.Version, named.ID)
	}
	pdf, ended, err := ReadMirrorFor(root, named, time.Now())
	if err != nil || !ended || !bytes.Equal(pdf, doc) {
		t.Fatalf("the ended copy of a format-4 ceremony: %d bytes, ended=%v, err=%v; want its %d bytes from ended/",
			len(pdf), ended, err, len(doc))
	}
	// The paired refusal: the same folder with one byte of its record's terms changed is still refused.
	rec, err := os.ReadFile(filepath.Join(dst, "record.json"))
	if err != nil {
		t.Fatal(err)
	}
	forged := bytes.Replace(rec, []byte("co-sign the lease"), []byte("co-sign the least"), 1)
	if bytes.Equal(forged, rec) {
		t.Fatal("setup: the record's intent was not found to alter")
	}
	if err := os.WriteFile(filepath.Join(dst, "record.json"), forged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadMirrorFor(root, named, time.Now()); err == nil {
		t.Fatal("an altered format-4 record was read as this ceremony's")
	}
}
