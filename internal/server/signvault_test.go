package server

import (
	"bytes"
	"encoding/hex"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nib/internal/cli"
	"nib/internal/sign"
	"nib/internal/sshkey"
	"nib/internal/testpdf"
	"nib/internal/vault"
)

// vaultAtDefaultDir makes a version-3 vault (SSH key AND post-quantum key file, ADR-251) where vault.DefaultDir()
// finds it, holding a signing identity, and a Server holding it unlocked — the window and `nib sign --vault` then
// open one vault, as on a user's machine.
func vaultAtDefaultDir(t *testing.T) (*Server, *vault.Vault, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := vault.DefaultDir()
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	pub, err := sshkey.Generate(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Create(dir, pub, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.EnsurePostQuantum(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(firstBytes(t, vault.Path(dir), 4096), `"pq"`) {
		t.Fatal("setup: the vault is not sealed to a post-quantum key file, so the test would not open the vault a user has")
	}
	cert, key, err := sign.GenerateIdentity("Nib User")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.SetIdentityIfAbsent(cert, key); err != nil {
		t.Fatal(err)
	}
	s := New(os.DirFS("."), os.DirFS("."), dir, "test")
	s.vault = v
	s.csrf = "test-token"
	return s, v, dir
}

func firstBytes(t *testing.T, path string, n int) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b[:min(n, len(b))])
}

// stderrOf runs f with os.Stderr captured.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	f()
	os.Stderr = old
	w.Close()
	return <-done
}

// TestTheCommandLineSignsAsFinalizeDoes — ADR-252. `nib sign --vault` and Finalize's native signature over one vault
// and one labelled document: both sign with the vault's own key (the fingerprint `nib verify` names), as "Nib User",
// with the reason asked for, and both drop the PDF/UA claim first. The CLI prints that key. The structural half — both
// call signdoc.Native and nothing else calls sign.Sign — is `TestTheVaultIdentitySignsThroughOneDoor`.
func TestTheCommandLineSignsAsFinalizeDoes(t *testing.T) {
	s, v, _ := vaultAtDefaultDir(t)
	vcert, _, _ := v.Identity()
	fp, err := sign.Fingerprint(vcert)
	if err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(fp)
	doc := labelledDoc(t, "signed twice over")

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("pdf", "doc.pdf")
	fw.Write(doc)
	mw.WriteField("params", `{"reason":"Published"}`)
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/finalize", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", "test-token")
	rec := httptest.NewRecorder()
	s.requireUnlocked(s.handleFinalize)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("finalize = %d: %s", rec.Code, rec.Body)
	}
	byWindow := rec.Body.Bytes()

	in := filepath.Join(t.TempDir(), "in.pdf")
	out := filepath.Join(t.TempDir(), "out.pdf")
	if err := os.WriteFile(in, doc, 0o600); err != nil {
		t.Fatal(err)
	}
	var code int
	said := stderrOf(t, func() { _, code = cli.Run([]string{"sign", in, "-o", out, "--vault", "--reason", "Published"}, "test") })
	if code != 0 {
		t.Fatalf("nib sign --vault exit %d: %s", code, said)
	}
	if !strings.Contains(said, "signed with key "+want) {
		t.Errorf("nib sign --vault said %q, want it to name the vault's key %s", said, want)
	}
	byCLI, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		who string
		pdf []byte
	}{{"Finalize", byWindow}, {"nib sign --vault", byCLI}} {
		st := sign.Verify(c.pdf)
		if st.State != sign.Valid || len(st.Signers) != 1 {
			t.Fatalf("%s: verify = %q with %d signer(s), want valid with one", c.who, st.State, len(st.Signers))
		}
		sg := st.Signers[0]
		if sg.Fingerprint != want {
			t.Errorf("%s signed with key %s, want the vault identity's %s", c.who, sg.Fingerprint, want)
		}
		if sg.Name != "Nib User" || sg.Reason != "Published" {
			t.Errorf("%s: /Name %q /Reason %q, want \"Nib User\" and \"Published\"", c.who, sg.Name, sg.Reason)
		}
		if ok, err := testpdf.ClaimsUA(c.pdf); err != nil || ok {
			t.Errorf("%s kept the PDF/UA claim under its signature (err %v)", c.who, err)
		}
	}
}
