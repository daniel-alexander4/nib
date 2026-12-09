package pdfops

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
)

// ErrEncrypted says the document is encrypted and Nib holds no password that opens it (PLAN-pdf-maths D9's
// `encrypted`, ADR-231). It wraps pdfcpu's own refusal, so errors.Is holds for either.
var ErrEncrypted = errors.New("the document is encrypted")

// encrypted is the ONE answer to "did pdfcpu refuse this document because it is encrypted" (ADR-009), by pdfcpu's
// sentinels and never by the words of its message: the export's read asks it. `ErrUnsupportedEncryptionFeature` is in it
// because pdfcpu raises it while READING an /Encrypt dictionary it cannot open (an R, V or filter it lacks) — an
// encrypted document all the same. Two narrower and wider readings sit beside it in this file, each for the one caller
// whose answer predates ADR-231 and keeps it: `alreadyProtected` (Encrypt) and `encryptionBlocker` (PreparePDFA).
// `TestEncryptionIsRecognisedThroughOneDoor` fails a classifier anywhere else.
func encrypted(err error) bool {
	return err != nil && (errors.Is(err, ErrEncrypted) || errors.Is(err, pdfcpu.ErrEncrypted) ||
		errors.Is(err, pdfcpu.ErrWrongPassword) || errors.Is(err, pdfcpu.ErrUnsupportedEncryptionFeature))
}

// asEncrypted is err marked ErrEncrypted when it is that refusal, else err as it is.
func asEncrypted(err error) error {
	if encrypted(err) && !errors.Is(err, ErrEncrypted) {
		return fmt.Errorf("%w: %w", ErrEncrypted, err)
	}
	return err
}

// alreadyProtected is Encrypt's question: did pdfcpu's ENCRYPT command refuse an input that is already encrypted. That
// command answers it with `pdfcpu.ErrEncrypted` alone, for an owner-only and a user-password input alike (the same test
// as the words "this file is encrypted" it replaced). Not `encrypted`: that one also holds the
// write-side `ErrUnsupportedEncryptionFeature` pdfcpu's encryption setup returns, which would be worded "already
// protected".
func alreadyProtected(err error) bool { return errors.Is(err, pdfcpu.ErrEncrypted) }

// encryptionBlocker is PreparePDFA's reading, unchanged from before ADR-231 on purpose: any read failure whose words
// name encryption or a password — a malformed /Encrypt dictionary included (`ErrMalformedEncryption`, "validate user
// password: …") — is the "this document is encrypted" blocker rather than pdfcpu's raw error. The one place the words
// are read, named in the census's exemptions.
func encryptionBlocker(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "password") || strings.Contains(s, "encrypt")
}
