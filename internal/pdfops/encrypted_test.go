package pdfops

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// TestAnEncryptedDocumentIsSaidAsOne — ADR-231: the export's read of a password-protected document is ErrEncrypted, and
// pdfcpu's own refusal is still in the chain; the same file's PDF/A preparation names its blocker and a second Encrypt
// is ErrAlreadyEncrypted — the three callers of the one door.
func TestAnEncryptedDocumentIsSaidAsOne(t *testing.T) {
	src, err := os.ReadFile("testdata/tex/unicode.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExportRead(context.Background(), src, nil); err != nil {
		t.Fatalf("stimulus: the plain fixture does not read: %v", err)
	}
	enc, err := Encrypt(src, "pw")
	if err != nil {
		t.Fatal(err)
	}
	_, err = ExportRead(context.Background(), enc, nil)
	if !errors.Is(err, ErrEncrypted) {
		t.Errorf("the encrypted export read = %v, want ErrEncrypted", err)
	}
	if !errors.Is(err, pdfcpu.ErrWrongPassword) {
		t.Errorf("ErrEncrypted dropped pdfcpu's own refusal from the chain: %v", err)
	}
	if _, blockers, err := PreparePDFA(enc); err != nil || len(blockers) != 1 || blockers[0] != pdfaEncryptedMsg {
		t.Errorf("PreparePDFA(encrypted) = %v, %v, want the encryption blocker", blockers, err)
	}
	// A malformed /Encrypt dictionary (/V 4 with an AES-256 /Length) is pdfcpu's ErrMalformedEncryption: not an encrypted
	// document to the export (a read failure), and still the PDF/A blocker it was before ADR-231.
	bad := bytes.Replace(enc, []byte("/V 5"), []byte("/V 4"), 1)
	if bytes.Equal(bad, enc) {
		t.Fatal("setup: no /V 5 to break")
	}
	if _, err := ExportRead(context.Background(), bad, nil); err == nil || errors.Is(err, ErrEncrypted) || !errors.Is(err, pdfcpu.ErrMalformedEncryption) {
		t.Errorf("the malformed export read = %v, want pdfcpu's malformed-encryption error and not ErrEncrypted", err)
	}
	if _, blockers, err := PreparePDFA(bad); err != nil || len(blockers) != 1 || blockers[0] != pdfaEncryptedMsg {
		t.Errorf("PreparePDFA(malformed encryption) = %v, %v, want the encryption blocker as before", blockers, err)
	}
	// Encrypt's "already protected": pdfcpu's ENCRYPT refuses an owner-only and a user-password input alike with its
	// ErrEncrypted (alreadyProtected).
	var owner bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(src), &owner, model.NewAESConfiguration("", "ownersecret", 256)); err != nil {
		t.Fatal(err)
	}
	if _, err := Encrypt(owner.Bytes(), "x"); !errors.Is(err, ErrAlreadyEncrypted) {
		t.Errorf("Encrypt(owner-protected) = %v, want ErrAlreadyEncrypted", err)
	}
	if _, err := Encrypt(enc, "x"); !errors.Is(err, ErrAlreadyEncrypted) {
		t.Errorf("Encrypt(user-protected) = %v, want ErrAlreadyEncrypted", err)
	}
	if asEncrypted(errors.New("not this")) == nil || errors.Is(asEncrypted(errors.New("not this")), ErrEncrypted) {
		t.Error("an error that is not pdfcpu's encryption refusal was marked ErrEncrypted")
	}
}

// TestEncryptionIsRecognisedThroughOneDoor — ADR-009 over the encryption refusal: pdfcpu's three encryption sentinels are
// named in `encrypted` alone, and no file of the package classifies by the words of an error ("encrypt", "password").
// RemovePassword and encryptionBlocker are the named exemptions (see below).
func TestEncryptionIsRecognisedThroughOneDoor(t *testing.T) {
	sentinels := map[string]bool{"ErrEncrypted": true, "ErrWrongPassword": true, "ErrUnsupportedEncryptionFeature": true}
	// The door's own functions, with how many sentinels each names; and the two exemptions, each with its reason:
	// RemovePassword asks whether a password the user TYPED was wrong; encryptionBlocker is PDF/A's reading from before
	// ADR-231, which reads the words on purpose (encrypted.go).
	doors := map[string]int{"encrypted": 0, "alreadyProtected": 0}
	exempt := map[string]bool{"RemovePassword": false, "encryptionBlocker": false}
	files, _ := filepath.Glob("*.go")
	var bad []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.SelectorExpr:
					if x, ok := v.X.(*ast.Ident); ok && x.Name == "pdfcpu" && sentinels[v.Sel.Name] {
						if _, ok := doors[fn.Name.Name]; ok {
							doors[fn.Name.Name]++
						} else if _, ok := exempt[fn.Name.Name]; ok {
							exempt[fn.Name.Name] = true
						} else {
							bad = append(bad, name+": "+fn.Name.Name+" names pdfcpu."+v.Sel.Name)
						}
					}
				case *ast.BasicLit:
					low := strings.ToLower(v.Value)
					if v.Kind == token.STRING && (strings.Contains(low, "is encrypted") || strings.Contains(low, "correct password") || low == `"encrypt"` || low == `"password"`) {
						if _, ok := exempt[fn.Name.Name]; ok {
							exempt[fn.Name.Name] = true
						} else {
							bad = append(bad, name+": "+fn.Name.Name+" matches the words "+v.Value)
						}
					}
				}
				return true
			})
		}
	}
	if doors["encrypted"] != 3 || doors["alreadyProtected"] != 1 {
		t.Errorf("the door names %v of pdfcpu's encryption sentinels, want encrypted 3 and alreadyProtected 1", doors)
	}
	if len(bad) > 0 {
		t.Errorf("a second encryption classifier: %v", bad)
	}
	for k, hit := range exempt {
		if !hit {
			t.Errorf("%s is exempt and names no sentinel any more; remove the row", k)
		}
	}
}
