package cli

import (
	"os"
	"path/filepath"
	"testing"

	"nib/internal/sign"
	"nib/internal/sshkey"
	"nib/internal/testpdf"
	"nib/internal/vault"
)

// signVaultHome points vault.DefaultDir() at a fresh directory, and gives a document to sign and where to write it.
func signVaultHome(t *testing.T) (dir, in, out string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	pdf, err := testpdf.Text("to be signed")
	if err != nil {
		t.Fatal(err)
	}
	in = filepath.Join(t.TempDir(), "in.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	return vault.DefaultDir(), in, filepath.Join(t.TempDir(), "out.pdf")
}

// pqVault is a version-3 vault at dir (ADR-251) and the SSH key's folder, where its post-quantum key file sits.
func pqVault(t *testing.T, dir string) (*vault.Vault, string) {
	t.Helper()
	keyDir := t.TempDir()
	pub, err := sshkey.Generate(filepath.Join(keyDir, "id_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Create(dir, pub, filepath.Join(keyDir, "id_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.EnsurePostQuantum(); err != nil { // a no-op where Create already sealed it (ADR-251)
		t.Fatal(err)
	}
	if files, _ := filepath.Glob(filepath.Join(keyDir, "nib-vault-*.key")); len(files) != 1 {
		t.Fatalf("setup: %d post-quantum key files beside the SSH key, want 1", len(files))
	}
	return v, keyDir
}

func refusedWithNoOutput(t *testing.T, what string, code int, out string) {
	t.Helper()
	if code == 0 {
		t.Errorf("%s: exit 0, want a refusal", what)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("%s: an output file was written (stat err %v)", what, err)
	}
}

// TestSignWithTheVaultRefusesWhatItCannotSignHonestly — ADR-252: no vault, a vault with no identity, a vault whose
// post-quantum key file is gone, --vault with --cert, and a timestamp authority that is not http(s) each exit non-zero
// with no output file, and a vault with no identity still has none afterwards (nothing minted). The paired positive
// is in the same run, so a --vault that refuses everything fails it.
func TestSignWithTheVaultRefusesWhatItCannotSignHonestly(t *testing.T) {
	t.Run("no vault", func(t *testing.T) {
		dir, in, out := signVaultHome(t)
		refusedWithNoOutput(t, "no vault", cmdSign([]string{in, "-o", out, "--vault"}), out)
		if vault.Exists(dir) {
			t.Error("nib sign --vault created a vault")
		}
	})
	t.Run("no identity", func(t *testing.T) {
		dir, in, out := signVaultHome(t)
		pqVault(t, dir)
		refusedWithNoOutput(t, "no identity", cmdSign([]string{in, "-o", out, "--vault"}), out)
		v, err := vault.OpenSSH(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, ok := v.Identity(); ok {
			t.Error("nib sign --vault minted an identity into a vault that had none")
		}
	})
	t.Run("post-quantum key file gone", func(t *testing.T) {
		dir, in, out := signVaultHome(t)
		v, keyDir := pqVault(t, dir)
		cert, key, _ := sign.GenerateIdentity("Nib User")
		if _, _, err := v.SetIdentityIfAbsent(cert, key); err != nil {
			t.Fatal(err)
		}
		files, _ := filepath.Glob(filepath.Join(keyDir, "nib-vault-*.key"))
		if len(files) != 1 {
			t.Fatalf("setup: %d post-quantum key files beside the SSH key, want 1", len(files))
		}
		if err := os.Remove(files[0]); err != nil {
			t.Fatal(err)
		}
		refusedWithNoOutput(t, "post-quantum key file gone", cmdSign([]string{in, "-o", out, "--vault"}), out)
	})
	t.Run("both signers, and a file: TSA", func(t *testing.T) {
		dir, in, out := signVaultHome(t)
		v, _ := pqVault(t, dir)
		cert, key, _ := sign.GenerateIdentity("Nib User")
		if _, _, err := v.SetIdentityIfAbsent(cert, key); err != nil {
			t.Fatal(err)
		}
		p12 := filepath.Join(t.TempDir(), "id.p12")
		os.WriteFile(p12, []byte("not read"), 0o600)
		refusedWithNoOutput(t, "--vault --cert", cmdSign([]string{in, "-o", out, "--vault", "--cert", p12}), out)
		refusedWithNoOutput(t, "--vault --name", cmdSign([]string{in, "-o", out, "--vault", "--name", "Someone"}), out)
		refusedWithNoOutput(t, "file: TSA", cmdSign([]string{in, "-o", out, "--vault", "--tsa", "file:///etc/passwd"}), out)
		// The paired positive, over the same vault and document.
		if code := cmdSign([]string{in, "-o", out, "--vault"}); code != 0 {
			t.Fatalf("nib sign --vault over a vault holding an identity: exit %d", code)
		}
		signed, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		fp, _ := sign.Fingerprint(cert)
		if st := sign.Verify(signed); st.State != sign.Valid || len(st.Signers) != 1 || st.Signers[0].Fingerprint != hexOf(fp) {
			t.Errorf("verify = %q, signers %+v, want one valid signer with the vault's key", st.State, st.Signers)
		}
		if code := cmdSign([]string{out, "-o", filepath.Join(t.TempDir(), "again.pdf"), "--vault"}); code == 0 {
			t.Error("nib sign --vault certified a document already signed")
		}
	})
}

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}
