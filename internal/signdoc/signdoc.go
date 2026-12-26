// Package signdoc is the one pipeline a Nib signature goes through before and as it is made (ADR-252).
//
// Native is the vault identity's certification: Finalize's native signature in the window and
// `nib sign --vault` on the command line both call it, so the two cannot drift into different
// signatures. Prepare is the step every signature takes first, the imported-certificate ones included.
package signdoc

import (
	"errors"
	"net/url"
	"time"

	"nib/internal/pdfops"
	"nib/internal/pdfread"
	"nib/internal/sign"
)

// SignerName is the /Name the vault identity signs as. It is text, not evidence (ADR-051): the key is the identity.
const SignerName = "Nib User"

// ErrTSAScheme refuses a timestamp authority that is not an http(s) URL. The signing library dials it, and public
// TSAs are commonly plain http, so http is allowed.
var ErrTSAScheme = errors.New("timestamp authority must be an http(s) URL")

// CheckTSA answers nil for no timestamp authority or an http(s) URL, else ErrTSAScheme.
func CheckTSA(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ErrTSAScheme
	}
	return nil
}

// Prepare is what a document goes through before any signature: a PDF/UA or PDF/A identification Nib cannot vouch for
// after the change is dropped BEFORE the signature, never after, which would break it (ADR-032); a document already
// signed keeps its claim rather than lose that signature. err is the one refusal, pdfread.ErrDynamicXFA (ADR-145):
// a placeholder page for a dynamic XFA form is not signed. unchecked is a check that could not run, and then out is
// pdf as it was read ("passed through too, logged"): the caller says so, and signs.
func Prepare(pdf []byte) (out []byte, unchecked, err error) {
	dropped, derr := pdfops.DropUAIdentificationUnlessSigned(pdf, sign.HasSignatureBlob(pdf))
	if errors.Is(derr, pdfread.ErrDynamicXFA) {
		return nil, nil, derr
	}
	if derr != nil {
		return pdf, derr, nil
	}
	return dropped, nil, nil
}

// Native certifies pdf with the vault's own identity (cert, key) as Finalize's native signature does: CheckTSA,
// Prepare, then sign.Sign as SignerName. It mints nothing: the caller hands over the identity it holds. The signer's
// refusals come back as they are (sign.ErrAlreadySigned, sign.ErrEncryptedDocument), as do Prepare's.
func Native(pdf, cert, key []byte, reason, tsa string, when time.Time) (signed []byte, unchecked, err error) {
	if err := CheckTSA(tsa); err != nil {
		return nil, nil, err
	}
	prepared, unchecked, err := Prepare(pdf)
	if err != nil {
		return nil, nil, err
	}
	signed, err = sign.Sign(prepared, cert, key, sign.Options{Name: SignerName, Reason: reason, When: when, TSAURL: tsa})
	if err != nil {
		return nil, unchecked, err
	}
	return signed, unchecked, nil
}
