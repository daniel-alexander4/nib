package pdfops

import (
	"strings"
	"testing"
)

// TestEveryTextPartOfAMessageIsPrinted — /pending 1002. Only the first text/html and the first text/plain part were
// kept, so a later inline text part (a footer in a multipart/mixed, an undisposed .txt) was dropped and counted nowhere.
// Each text outside an alternative is printed now; the two renderings of one alternative stay one text; a damaged tail
// is said on the page.
func TestEveryTextPartOfAMessageIsPrinted(t *testing.T) {
	alt := "Content-Type: multipart/alternative; boundary=\"A\"\r\n\r\n" +
		"--A\r\nContent-Type: text/plain\r\n\r\nPLAIN RENDERING\r\n" +
		"--A\r\nContent-Type: text/html\r\n\r\n<p>HTML RENDERING</p>\r\n--A--\r\n"
	page, _, dropped, err := emlToHTML(mixed(
		"--B\r\n"+alt,
		mpart("Content-Type: text/plain", "A FOOTER IN PLAIN TEXT"),
		mpart("Content-Type: text/html", "<p>A SECOND HTML PART</p>"),
	))
	if err != nil || dropped != 0 {
		t.Fatalf("err=%v dropped=%d", err, dropped)
	}
	s := string(page)
	for _, want := range []string{"HTML RENDERING", "A FOOTER IN PLAIN TEXT", "A SECOND HTML PART"} {
		if !strings.Contains(s, want) {
			t.Errorf("the page does not print %q: %s", want, s)
		}
	}
	if strings.Contains(s, "PLAIN RENDERING") {
		t.Errorf("the plain rendering of the alternative was printed beside its HTML: %s", s)
	}
	if strings.Index(s, "HTML RENDERING") > strings.Index(s, "A FOOTER IN PLAIN TEXT") {
		t.Errorf("the parts are not in the message's order: %s", s)
	}
	// A message cut off inside a part: what was read is printed, and the page says the rest was not. (Cut off inside a
	// part's HEADERS, Go's multipart reader answers io.EOF, a clean end: that one is not seen — declared.)
	broken := eml(emlHead+"Content-Type: multipart/mixed; boundary=\"B\"", "--B\r\nContent-Type: text/plain\r\n\r\nREAD PART\r\n--B\r\nContent-Type: text/plain\r\n\r\nCUT OFF")
	page, _, _, err = emlToHTML(broken)
	if err != nil || !strings.Contains(string(page), "READ PART") || !strings.Contains(string(page), "could not be read") {
		t.Errorf("a damaged tail: err=%v page=%s", err, page)
	}
}
