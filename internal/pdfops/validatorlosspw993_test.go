package pdfops

import "testing"

// TestRemovingAPasswordKeepsTheFontsTheValidatorTakes — /pending 993. ADR-129's put-back compares what the validator
// changed with a second parse of the file, and that parse was read with no password: on a document only a password
// opens it failed, nothing was remembered, and Remove password wrote the page without the fonts the validator took.
func TestRemovingAPasswordKeepsTheFontsTheValidatorTakes(t *testing.T) {
	src := lostFontDoc(false)
	want := fontsAsWritten(t, src)[0]
	enc, err := Encrypt(src, "secret")
	if err != nil {
		t.Fatal(err)
	}
	out, err := RemovePassword(enc, "secret")
	if err != nil {
		t.Fatal(err)
	}
	got := fontsAsWritten(t, out)[0]
	for font, reaches := range want {
		if got[font] != reaches {
			t.Errorf("after Remove password /%s reaches %q, the source's reached %q", font, got[font], reaches)
		}
	}
}
