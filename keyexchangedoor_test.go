package nib

import (
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// goModPins finds a `godebug` line or block in go.mod.
var goModPins = regexp.MustCompile(`(?m)^godebug\b`)

// keyExchangePins finds, in Go source, the spellings that would take the key-exchange choice
// away from Go's default (/pending 986): the `CurvePreferences` field, a string holding
// `tlsmlkem`, and any `//go:debug` directive. It reads TOKENS, so a comment that names the
// field is not a pin. Go's default under go.mod's `go 1.26` line is the hybrid X25519MLKEM768;
// each of these can turn it off without a test noticing — the session still works,
// classical-only.
func keyExchangePins(src []byte) string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(src)), src, nil, scanner.ScanComments)
	for {
		_, tok, lit := s.Scan()
		switch {
		case tok == token.EOF:
			return ""
		case tok == token.IDENT && lit == "CurvePreferences":
			return lit
		case tok == token.STRING && strings.Contains(lit, "tlsmlkem"):
			return lit
		case tok == token.COMMENT && strings.HasPrefix(lit, "//go:debug"):
			return lit
		}
	}
}

// TestNoCodePinsTheKeyExchange is the source half of 986; the live half is
// `internal/p2p`'s TestBothTransportsNegotiateTheHybridKeyExchange, which reads the group
// both transports actually negotiate. Test files are exempt: they do not ship. A pin a
// requirement genuinely forces needs a comment saying which, and an entry here naming it.
func TestNoCodePinsTheKeyExchange(t *testing.T) {
	var hits []string
	check := func(path string) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if m := keyExchangePins(b); m != "" {
			hits = append(hits, path+": "+m)
		}
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if m := goModPins.Find(mod); m != nil {
		hits = append(hits, "go.mod: "+string(m))
	}
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			check(path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		t.Errorf("%s pins the key exchange; Go's default is the hybrid X25519MLKEM768 and nothing may narrow it (/pending 986)", h)
	}
}

// TestTheKeyExchangeScanSeesEverySpelling is the scan's paired positive: each spelling it
// exists to refuse is found, and ordinary TLS code is not.
func TestTheKeyExchangeScanSeesEverySpelling(t *testing.T) {
	for name, src := range map[string]string{
		"CurvePreferences": "package x\nvar cfg = &tls.Config{CurvePreferences: []tls.CurveID{tls.X25519}}",
		"go:debug":         "//go:debug tlsmlkem=0\npackage main",
		"tlsmlkem":         "package x\nfunc f() { os.Setenv(\"GODEBUG\", \"tlsmlkem=0\") }",
		"raw tlsmlkem":     "package x\nconst d = `tlsmlkem=0`",
	} {
		if keyExchangePins([]byte(src)) == "" {
			t.Errorf("the scan misses the %s spelling", name)
		}
	}
	for name, src := range map[string]string{
		"godebug line":  "module nib\n\ngodebug tlsmlkem=0\n",
		"godebug block": "module nib\n\ngodebug (\n\tdefault=go1.21\n)\n",
	} {
		if !goModPins.MatchString(src) {
			t.Errorf("the go.mod scan misses the %s spelling", name)
		}
	}
	if m := keyExchangePins([]byte("package x\n// CurvePreferences is left unset; //go:debug is refused\nvar cfg = &tls.Config{MinVersion: tls.VersionTLS13}")); m != "" {
		t.Errorf("the scan refuses TLS code that pins nothing (%q)", m)
	}
	if goModPins.MatchString("module nib\n\ngo 1.26.0\n// no godebug here\n") {
		t.Error("the go.mod scan refuses a go.mod that pins nothing")
	}
}
