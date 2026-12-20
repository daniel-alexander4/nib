package pdfops

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// fontsFixture is one page drawing a Type 1 font for each name, so every one survives the read.
func fontsFixture(names []string) []byte {
	var res, content strings.Builder
	content.WriteString("BT ")
	for i := range names {
		fmt.Fprintf(&res, "/F%d %d 0 R ", i, 5+i)
		fmt.Fprintf(&content, "/F%d 12 Tf (a) Tj ", i)
	}
	content.WriteString("ET")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << " + res.String() + ">> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
	}
	for _, n := range names {
		objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /"+n+" >>")
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// /pending 973: past the cap, the same document lists the same fonts every time — the first by the listing's order —
// and two rows that differ only in a field the comparator used to skip keep their order.
func TestInspectListsTheSameFontsEveryTimePastItsCap(t *testing.T) {
	var names []string
	for i := 0; i < inspectMaxFonts+40; i++ {
		names = append(names, fmt.Sprintf("Face%04d", i))
	}
	long := strings.Repeat("A", 210)
	names = append(names, long, long[:200]) // one shown in part, one whole: the same name on screen
	doc := fontsFixture(names)
	var first []FontRow
	for run := 0; run < 8; run++ {
		got, err := InspectDocument(doc)
		if err != nil {
			t.Fatal(err)
		}
		if !got.FontsCut || len(got.Fonts) != inspectMaxFonts {
			t.Fatalf("%d fonts listed, cut %v; want %d and cut", len(got.Fonts), got.FontsCut, inspectMaxFonts)
		}
		if run == 0 {
			first = got.Fonts
			if first[0].Name != long[:200] || first[1].Name != long[:200] || first[0].Cut || !first[1].Cut {
				t.Errorf("the two A rows are %+v, %+v; want the whole one, then the one shown in part", first[0], first[1])
			}
			if last := first[inspectMaxFonts-1].Name; last != fmt.Sprintf("Face%04d", inspectMaxFonts-3) {
				t.Errorf("the last font listed is %q, want the %dth by name", last, inspectMaxFonts)
			}
			continue
		}
		if !reflect.DeepEqual(got.Fonts, first) {
			t.Fatalf("run %d listed other fonts, or in another order, than run 0", run)
		}
	}
}

// /pending 973: a key shown in part, a font name with a hidden character, and a packet cut inside a character are
// each said — and the packet's cut is not counted as a hidden character.
func TestInspectSaysWhatItCutAndTookOutOfKeysFontsAndThePacket(t *testing.T) {
	key := strings.Repeat("K", 250)
	got, err := InspectDocument(inspectFixture("/"+key+" (v)", nil))
	if err != nil {
		t.Fatal(err)
	}
	if e := infoOf(t, got, key[:200]); !e.Cut {
		t.Errorf("a 250-character key shown as 200 is not said to be cut: %+v", e)
	}
	got, err = InspectDocument(fontsFixture([]string{"Evil#E2#80#AEFace"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Fonts) != 1 || got.Fonts[0].Removed != 1 || got.Fonts[0].Name != "EvilFace" {
		t.Errorf("a font named with U+202E is listed as %+v, want EvilFace with one character taken out", got.Fonts)
	}
	packet := append([]byte("x"), bytes.Repeat([]byte("é"), inspectMaxXMP)...) // the cap falls inside an é
	got, err = InspectDocument(inspectFixture("/Title (t)", packet))
	if err != nil {
		t.Fatal(err)
	}
	if !got.XMP.Cut || got.XMP.Removed != 0 || strings.ContainsRune(got.XMP.Text, utf8.RuneError) {
		t.Errorf("a packet cut at the cap: cut %v, removed %d, a broken character shown %v; want cut, nothing removed, none",
			got.XMP.Cut, got.XMP.Removed, strings.ContainsRune(got.XMP.Text, utf8.RuneError))
	}
}
