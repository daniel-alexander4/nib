package uacheck

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
)

// standInDoc is a page binding n Type 1 fonts that each declare 65,536 widths and give one: the shape the stand-in
// exists for.
func standInDoc(n int) []byte {
	var objs []string
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	var fonts bytes.Buffer
	for i := 0; i < n; i++ {
		fmt.Fprintf(&fonts, "/F%d %d 0 R ", i, 5+i)
	}
	objs = append(objs, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << "+fonts.String()+">> >> /Contents 4 0 R >>",
		"<< /Length 0 >>\nstream\n\nendstream")
	for i := 0; i < n; i++ {
		objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /FirstChar 0 /LastChar 65535 /Widths [0] >>")
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

// /pending 972: the stand-in /Widths are one array, so a file of 500 fonts that each want 65,536 entries allocates a
// few MiB to check, not 505 MiB — and is still checked.
func TestManyMismatchedWidthsShareOneStandIn(t *testing.T) {
	doc := standInDoc(500)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Check(doc); err != nil {
		t.Fatalf("the document was not checked: %v", err)
	}
	runtime.ReadMemStats(&after)
	if got := (after.TotalAlloc - before.TotalAlloc) >> 20; got > 64 {
		t.Errorf("checking 500 fonts with a short /Widths allocated %d MiB; one stand-in each is 1 MiB", got)
	}
}
