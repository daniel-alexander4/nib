package pdfops

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"nib/internal/pdfread"
)

// FuzzTheBuiltinEncodingReaders — a font program is written by the document (fontbuiltin.go): neither reader may panic,
// loop without end, or name a code with an empty or .notdef name, whatever the bytes. Seeded with every program of the
// committed TeX fixture, Type 1 and bare CFF shapes.
func FuzzTheBuiltinEncodingReaders(f *testing.F) {
	f.Add([]byte("%!PS-AdobeFont-1.0\n/Encoding 256 array 0 1 255 {1 index exch /.notdef put} for dup 97 /a put readonly def\ncurrentfile eexec"), false)
	f.Add([]byte("/Encoding StandardEncoding def"), false)
	f.Add([]byte("/Encoding 3 array dup 1 / dup 2 /b put dup 999 /c put"), false)
	f.Add([]byte{1, 0, 4, 1, 0, 1, 1, 1, 2, 'A', 0, 1, 1, 1, 3, 28, 0, 9, 17, 0, 0}, true)
	raw, err := os.ReadFile("testdata/tex/builtin.pdf")
	if err != nil {
		f.Fatal(err)
	}
	if b, err := pdfread.Validated(raw, model.NewDefaultConfiguration()); err == nil {
		for nr := range b.XRefTable.Table {
			sd, _, err := b.XRefTable.DereferenceStreamDict(*types.NewIndirectRef(nr, 0))
			if err != nil || sd == nil || sd.Dict["Length1"] == nil {
				continue
			}
			c := *sd
			if pdfread.DecodeWithin(&c, fontInkLimit) == nil {
				f.Add(c.Content, false)
			}
		}
	}
	f.Fuzz(func(t *testing.T, prog []byte, cff bool) {
		read := type1BuiltinEncoding
		if cff {
			read = cffBuiltinEncoding
		}
		enc, ok := read(prog)
		if !ok && (enc.standard || len(enc.names) > 0) {
			t.Fatal("a refused program still named codes")
		}
		for c, n := range enc.names {
			if n == "" || n == ".notdef" {
				t.Fatalf("code %d is named %q", c, n)
			}
		}
	})
}

// TestTheBuiltinEncodingSharesNoParserWithTheChecker — ADR-132's law L2 for ADR-226: `fontbuiltin.go` reads programs
// with `pdfops`' own parsers, and `pdfops` imports nothing of `internal/uacheck` outside its tests.
func TestTheBuiltinEncodingSharesNoParserWithTheChecker(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, im := range src.Imports {
			if strings.Contains(im.Path.Value, "internal/uacheck") {
				t.Errorf("%s imports %s: the pdfops reading of a font program shares no parser with the checker", f, im.Path.Value)
			}
		}
	}
	if checked < 50 {
		t.Fatalf("read %d non-test files: the census is not looking at pdfops", checked)
	}
}

// cffProgram builds a bare CFF font (Type1C) by hand, every glyph an `endchar`: custom strings (SIDs from 391), a charset
// of SIDs for glyphs 1… (nil: ISOAdobe, offset 0), and a raw encoding table (nil: StandardEncoding, offset 0).
func cffProgram(custom []string, charset []int, encoding []byte, nGlyphs int, cid ...bool) []byte {
	index := func(items [][]byte) []byte {
		if len(items) == 0 {
			return []byte{0, 0}
		}
		out := []byte{byte(len(items) >> 8), byte(len(items)), 1}
		off := 1
		out = append(out, byte(off))
		for _, it := range items {
			off += len(it)
			out = append(out, byte(off))
		}
		for _, it := range items {
			out = append(out, it...)
		}
		return out
	}
	i32 := func(v int) []byte { return []byte{29, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)} }
	var strs [][]byte
	for _, s := range custom {
		strs = append(strs, []byte(s))
	}
	build := func(csAt, encAt, charsAt int) []byte {
		dict := append(i32(charsAt), 17)
		if len(cid) > 0 && cid[0] { // ROS (12 30): a CID-keyed program, whose codes are not glyph names
			dict = append(append(append(append(dict, i32(391)...), i32(391)...), i32(0)...), 12, 30)
		}
		if charset != nil {
			dict = append(append(dict, i32(csAt)...), 15)
		}
		if encoding != nil {
			dict = append(append(dict, i32(encAt)...), 16)
		}
		b := []byte{1, 0, 4, 1}
		b = append(b, index([][]byte{[]byte("NibTest")})...)
		b = append(b, index([][]byte{dict})...)
		b = append(b, index(strs)...)
		return append(b, index(nil)...) // global subrs
	}
	glyphs := make([][]byte, nGlyphs)
	for i := range glyphs {
		glyphs[i] = []byte{14}
	}
	head := len(build(0, 0, 0))
	chars := index(glyphs)
	csAt, encAt := head+len(chars), 0
	var cs []byte
	if charset != nil {
		cs = []byte{0}
		for _, sid := range charset {
			cs = append(cs, byte(sid>>8), byte(sid))
		}
	}
	if encoding != nil {
		encAt = csAt + len(cs)
	}
	out := append(build(csAt, encAt, head), chars...)
	return append(append(out, cs...), encoding...)
}

// cffFont is a simple Type 1 font whose program is the bare CFF prog, with no /Encoding and no ToUnicode.
func cffFont(prog []byte) (string, map[int]string) {
	return "<< /Type /Font /Subtype /Type1 /BaseFont /ABCDEF+NibTest /FontDescriptor 6 0 R" + widths95 + " >>",
		map[int]string{
			6: "<< /Type /FontDescriptor /FontName /ABCDEF+NibTest /Flags 4 /FontBBox [0 0 600 800] /ItalicAngle 0 /Ascent 629 /Descent -157 /CapHeight 562 /StemV 50 /FontFile3 7 0 R >>",
			7: streamObject("/Subtype /Type1C", string(prog)),
		}
}

// TestACFFProgramsBuiltinEncodingIsRead — ADR-226 §2 for a bare CFF program, each table shape by its own case: a format 0
// encoding with a supplement over a format 0 charset naming a custom string (SID 391), two standard strings (A is 34, fi
// is 109, B is 35 — the CFF specification's Appendix A, written here, not looked up); StandardEncoding by offset 0; and
// ISOAdobe (charset offset 0) under a format 1 encoding of two ranges.
func TestACFFProgramsBuiltinEncodingIsRead(t *testing.T) {
	for _, c := range []struct {
		name, show, want string
		prog             []byte
	}{
		{"format 0 + supplement, format 0 charset", "(abcd)", "∑AfiB",
			cffProgram([]string{"summationdisplay"}, []int{391, 34, 109}, []byte{0x80, 3, 'a', 'b', 'c', 1, 'd', 0, 35}, 4)},
		{"StandardEncoding by offset 0", "(axy)", "axy",
			cffProgram(nil, []int{34}, nil, 2)},
		{"ISOAdobe charset, format 1 encoding", "(A!B)", "A!",
			// codes 0x20–0x41 are glyphs 1–34 (ISOAdobe: glyph n is SID n), 0x42 is glyph 35 — past the 35 glyphs: unread
			cffProgram(nil, nil, []byte{1, 1, 0x20, 33}, 35)},
		{"a CID-keyed program names no code", "(abcd)", "",
			cffProgram([]string{"summationdisplay"}, []int{391, 34, 109}, []byte{0x80, 3, 'a', 'b', 'c', 1, 'd', 0, 35}, 4, true)},
	} {
		dict, extra := cffFont(c.prog)
		got, m := textOf(t, coreInkPage(dict, c.show, mergeObjs(extra)))
		wantUnread := len([]rune(strings.Trim(c.show, "()"))) - len([]rune(strings.ReplaceAll(c.want, "fi", "f")))
		if got != c.want || m.Unread != wantUnread {
			t.Errorf("%s: reads %q with %d unread, want %q with %d", c.name, got, m.Unread, c.want, wantUnread)
		}
	}
}

// TestType1BuiltinEncodingReadsOnlyItsEntries — the clear-text reader, each refusal by its own case: an entry is
// `dup <code> /<name> put` and nothing else; `.notdef` names no code; StandardEncoding is said; an array that never
// closes within the bound is no encoding.
func TestType1BuiltinEncodingReadsOnlyItsEntries(t *testing.T) {
	enc, ok := type1BuiltinEncoding([]byte("/Encoding 256 array dup 97 /a put dup 98 /b exch dup 99 /.notdef put dup 100 /d put readonly def"))
	if !ok || enc.standard || len(enc.names) != 2 || enc.names['a'] != "a" || enc.names['d'] != "d" {
		t.Errorf("read %v %+v, want a and d named and nothing else (98 is not put, 99 is .notdef)", ok, enc)
	}
	if enc, ok := type1BuiltinEncoding([]byte("/Encoding StandardEncoding def")); !ok || !enc.standard {
		t.Errorf("StandardEncoding read as %v %+v", ok, enc)
	}
	if _, ok := type1BuiltinEncoding([]byte("/Encoding 256 array " + strings.Repeat("dup 97 /a put ", 1100))); ok {
		t.Error("an array with no end inside the token bound was read")
	}
	if _, ok := type1BuiltinEncoding([]byte("/FontName /X def")); ok {
		t.Error("a program with no /Encoding was read")
	}
	// The clear text ending inside the array (cut at eexec) is no encoding, and a longer key is not `/Encoding`.
	if _, ok := type1BuiltinEncoding([]byte("/Encoding 256 array dup 97 /a put currentfile eexec")); ok {
		t.Error("an array the clear text ends inside was read")
	}
	if enc, ok := type1BuiltinEncoding([]byte("/EncodingScheme (x) def /Encoding 256 array dup 97 /a put readonly def")); !ok || enc.names['a'] != "a" {
		t.Errorf("a longer key before /Encoding: read %v %+v, want a named — /EncodingScheme was taken for /Encoding", ok, enc)
	}
}
