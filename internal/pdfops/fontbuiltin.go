package pdfops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"

	"nib/internal/fontcode"
	"nib/internal/pdfread"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// A simple Type 1 font with no `/Encoding`, or with a `/Differences` dictionary and no `/BaseEncoding`, draws each code
// as the glyph its OWN program puts there: the program's built-in encoding (ISO 32000-1 9.6.6.1, Table 114). pdfTeX
// writes every Computer Modern font this way, and without a ToUnicode map nothing else says what a code is — the
// fixture `testdata/tex/builtin.pdf` read 398 glyphs and no text at all (PLAN-pdf-maths D3, ADR-226). This reads the
// built-in encoding as glyph NAMES; a name becomes text through `fontcode.GlyphNameText`, the one door a
// `/Differences` name also goes through, so the two paths cannot read one name two ways.
//
// It is the `pdfops` side's own reading (ADR-132, law L2): `internal/uacheck` keeps its own, and nothing here is shared
// with it. Only codes that decoded NOTHING before are given text: a named encoding, a `/BaseEncoding`, a font declared
// nonsymbolic (StandardEncoding is its base) and every `/Differences` name keep the reading they had.

// builtinEncoding is what a font program says its codes are.
type builtinEncoding struct {
	names    map[byte]string // code → glyph name, where the program names one other than .notdef
	standard bool            // the program says StandardEncoding
}

const (
	// maxT1EncodingTokens bounds the tokens read after `/Encoding` in a Type 1 program's clear text: 256 entries of
	// four tokens and the loop that fills the array with `.notdef` first. A document writes the program.
	maxT1EncodingTokens = 4096
	// maxHeldBuiltin bounds the programs one budget keeps the encoding of between pages.
	maxHeldBuiltin = 512
	// fontEncodingLimit is the most a program may inflate to for its encoding to be read: a simple font draws at most
	// 256 glyphs, and a whole Computer Modern face is under 100 KB. A program past it gives no encoding (counted).
	fontEncodingLimit = 4 << 20
	// maxBuiltinBytes is the most one budget (a document's read) inflates for built-in encodings, so a file of many
	// small compressed bombs costs this and not 32 MiB a font (P01 phase-close review). Past it no program is read.
	maxBuiltinBytes = 64 << 20
)

// builtinProgram finds the program a simple Type 1 font draws from, and which reader it needs — or nil.
func builtinProgram(xt *model.XRefTable, d types.Dict) (types.Object, int) {
	if sub := nameVal(d, "Subtype"); sub != "Type1" && sub != "MMType1" {
		return nil, 0
	}
	fd, err := xt.DereferenceDict(d["FontDescriptor"])
	if err != nil || fd == nil {
		return nil, 0
	}
	if prog, ok := fd["FontFile"]; ok {
		return prog, inkType1
	}
	if prog, ok := fd["FontFile3"]; ok {
		sd, _, err := xt.DereferenceStreamDict(prog)
		if err != nil || sd == nil || nameVal(sd.Dict, "Subtype") != "Type1C" {
			return nil, 0
		}
		return prog, inkCFF
	}
	return nil, 0
}

// builtinMayApply is the specification's own condition for reading a program's encoding: no `/Encoding` at all, or a
// dictionary with no `/BaseEncoding`. A named encoding nib does not carry (`/MacExpertEncoding`) is not the program's.
func builtinMayApply(xt *model.XRefTable, d types.Dict) bool {
	e, has := d["Encoding"]
	if !has {
		return true
	}
	o, err := xt.Dereference(e)
	if err != nil {
		return false
	}
	enc, ok := o.(types.Dict)
	return ok && enc["BaseEncoding"] == nil
}

// withBuiltinEncoding adds a program's built-in encoding under a font's `/Differences` (which win where both name a
// code), and returns the base a code outside both falls to: StandardEncoding where the program says so, else none.
// It is called only where `encodingDictionaryOf` found no base.
func withBuiltinEncoding(xt *model.XRefTable, d types.Dict, diffs map[byte]string, budget *formWalkBudget) (map[byte]string, func(byte) (rune, bool)) {
	if !builtinMayApply(xt, d) {
		return diffs, nil
	}
	prog, kind := builtinProgram(xt, d)
	if prog == nil {
		return diffs, nil
	}
	enc, ok := budget.builtinEncoding(xt, prog, kind)
	if !ok {
		return diffs, nil
	}
	out := make(map[byte]string, len(diffs)+len(enc.names))
	for c, s := range diffs {
		out[c] = s
	}
	for c, name := range enc.names {
		if _, renamed := out[c]; renamed {
			continue
		}
		s, _ := fontcode.GlyphNameText(name)
		out[c] = ligatureLetters.Replace(s) // "" where neither list reads the name: counted as unread, never guessed
	}
	if enc.standard {
		return out, decodeStandardPrintable
	}
	return out, nil
}

// builtinEncoding reads a program's encoding once for the pages that share a budget, keyed by the program's object
// number — the walker's font cache is a page's, so without this a 1,000-page book inflated and read each font
// program on every page (PLAN-pdf-maths D3's external-pass pin). A nil budget reads and keeps nothing.
func (b *formWalkBudget) builtinEncoding(xt *model.XRefTable, prog types.Object, kind int) (builtinEncoding, bool) {
	nr := -1
	if ir, ok := prog.(types.IndirectRef); ok && b != nil {
		nr = ir.ObjectNumber.Value()
		if e, hit := b.builtin[nr]; hit {
			return e.enc, e.ok
		}
	}
	if b != nil && b.builtinBytes >= maxBuiltinBytes {
		return builtinEncoding{}, false // the document has inflated its share of programs: its glyphs stay counted
	}
	enc, n, ok := readBuiltinEncoding(xt, prog, kind)
	if b == nil {
		return enc, ok
	}
	b.builtinReads++
	b.builtinBytes += n
	// A program that gave nothing is held past maxHeldBuiltin too (an entry with no names, at most one an object), so a
	// bomb is never inflated twice.
	if nr >= 0 && (len(b.builtin) < maxHeldBuiltin || !ok) {
		if b.builtin == nil {
			b.builtin = map[int]heldBuiltin{}
		}
		b.builtin[nr] = heldBuiltin{enc, ok}
	}
	return enc, ok
}

type heldBuiltin struct {
	enc builtinEncoding
	ok  bool
}

// readBuiltinEncoding reads one program's encoding, and how many bytes it inflated to find it — the whole limit for a
// program refused past it, which was inflated that far before the refusal.
func readBuiltinEncoding(xt *model.XRefTable, prog types.Object, kind int) (builtinEncoding, int64, bool) {
	b, err := fontProgram(xt, prog, fontEncodingLimit)
	if errors.Is(err, pdfread.ErrDecodeLimit) {
		return builtinEncoding{}, fontEncodingLimit, false
	}
	if err != nil {
		return builtinEncoding{}, 0, false
	}
	n := int64(len(b))
	if kind == inkCFF {
		enc, ok := cffBuiltinEncoding(b)
		return enc, n, ok
	}
	enc, ok := type1BuiltinEncoding(b)
	return enc, n, ok
}

// type1BuiltinEncoding reads `/Encoding` from a Type 1 program's clear text: `StandardEncoding`, or an array filled by
// `dup <code> /<name> put`. Anything else is no encoding.
func type1BuiltinEncoding(b []byte) (builtinEncoding, bool) {
	clear := b
	if cut := bytes.Index(b, []byte("eexec")); cut >= 0 {
		clear = b[:cut]
	}
	m := encodingKey(clear)
	if m < 0 {
		return builtinEncoding{}, false
	}
	lx := &t1Lex{b: clear, p: m + len("/Encoding")}
	t := lx.token()
	if t == "StandardEncoding" {
		return builtinEncoding{standard: true}, true
	}
	if n, err := strconv.Atoi(t); err != nil || n < 1 || n > 256 {
		return builtinEncoding{}, false
	}
	names := map[byte]string{}
	tokens := 0
	next := func() string { tokens++; return lx.token() } // every token read counts against the bound, an entry's four too
	for tokens < maxT1EncodingTokens && lx.p < len(clear) {
		switch t := next(); t {
		case "def":
			return builtinEncoding{names: names}, true
		case "": // the clear text ended inside the array
			return builtinEncoding{}, false
		case "dup":
			code, err := strconv.Atoi(next())
			name := next()
			if err != nil || code < 0 || code > 255 || len(name) < 2 || name[0] != '/' || next() != "put" {
				continue // not an entry: the filling loop, or a program written some other way
			}
			if name != "/.notdef" {
				names[byte(code)] = name[1:]
			}
		}
	}
	return builtinEncoding{}, false // no end within the bound: a program that never closes its array is not read
}

// cffBuiltinEncoding reads a bare CFF program's (Type1C) encoding: StandardEncoding (offset 0), or a format 0 / 1 table
// with any supplements, each code named through the charset. A CID-keyed program, the Expert encoding or charsets, an
// OpenType wrapper, or any offset or count outside the program is no encoding.
func cffBuiltinEncoding(b []byte) (builtinEncoding, bool) {
	none := builtinEncoding{}
	if len(b) < 4 || b[0] != 1 {
		return none, false
	}
	names, ok := readCFFIdx(b, int(b[2]))
	if !ok || names.count != 1 {
		return none, false
	}
	tops, ok := readCFFIdx(b, names.end)
	if !ok || tops.count != 1 {
		return none, false
	}
	strs, ok := readCFFIdx(b, tops.end)
	if !ok {
		return none, false
	}
	raw, _ := tops.get(0)
	top, ok := cffDict(raw)
	if !ok {
		return none, false
	}
	if _, cid := top[1230]; cid { // ROS: CID-keyed, codes are not glyph names
		return none, false
	}
	at, ok := dictInt(top, 17)
	if !ok {
		return none, false
	}
	chars, ok := readCFFIdx(b, at)
	if !ok || chars.count == 0 || chars.count > csMaxGlyphs {
		return none, false
	}
	encAt, csAt := 0, 0
	if _, has := top[16]; has {
		if encAt, ok = dictInt(top, 16); !ok {
			return none, false
		}
	}
	if _, has := top[15]; has {
		if csAt, ok = dictInt(top, 15); !ok {
			return none, false
		}
	}
	switch encAt {
	case 0:
		return builtinEncoding{standard: true}, true
	case 1:
		return none, false // Expert: not carried
	}
	sids, ok := cffCharset(b, csAt, chars.count)
	if !ok {
		return none, false
	}
	nameOf := func(sid int) string {
		if sid < len(cffStandardStrings) {
			return cffStandardStrings[sid]
		}
		s, ok := strs.get(sid - len(cffStandardStrings))
		if !ok {
			return ""
		}
		return string(s)
	}
	byCode := map[byte]string{}
	set := func(code byte, name string) {
		if name != "" && name != ".notdef" {
			byCode[code] = name
		}
	}
	if encAt < 0 || encAt+2 > len(b) {
		return none, false
	}
	format, p := b[encAt], encAt+1
	gid := 1
	switch format & 0x7F {
	case 0:
		n := int(b[p])
		p++
		if p+n > len(b) {
			return none, false
		}
		for i := 0; i < n; i++ {
			if gid < len(sids) {
				set(b[p+i], nameOf(sids[gid]))
			}
			gid++
		}
		p += n
	case 1:
		n := int(b[p])
		p++
		if p+2*n > len(b) {
			return none, false
		}
		for i := 0; i < n; i++ {
			first, left := int(b[p+2*i]), int(b[p+2*i+1])
			for c := first; c <= first+left && c <= 255; c++ {
				if gid < len(sids) {
					set(byte(c), nameOf(sids[gid]))
				}
				gid++
			}
		}
		p += 2 * n
	default:
		return none, false
	}
	if format&0x80 != 0 { // supplements: a code named directly by string id
		if p >= len(b) {
			return none, false
		}
		n := int(b[p])
		p++
		if p+3*n > len(b) {
			return none, false
		}
		for i := 0; i < n; i++ {
			set(b[p+3*i], nameOf(int(binary.BigEndian.Uint16(b[p+3*i+1:]))))
		}
	}
	return builtinEncoding{names: byCode}, true
}

// cffCharset is the string id of every glyph, by glyph number: ISOAdobe (offset 0), or a format 0 / 1 / 2 table.
// Glyph 0 is .notdef and carries id 0.
func cffCharset(b []byte, at, nGlyphs int) ([]int, bool) {
	sids := make([]int, 1, nGlyphs)
	if at == 0 { // ISOAdobe: glyph i is string i, over the 229 the charset defines
		for g := 1; g < nGlyphs && g <= 228; g++ {
			sids = append(sids, g)
		}
		return sids, true
	}
	if at <= 2 || at >= len(b) { // 1 and 2 are the Expert charsets: not carried
		return nil, false
	}
	format, p := b[at], at+1
	for len(sids) < nGlyphs {
		switch format {
		case 0:
			if p+2 > len(b) {
				return nil, false
			}
			sids = append(sids, int(binary.BigEndian.Uint16(b[p:])))
			p += 2
		case 1, 2:
			w := 3
			if format == 2 {
				w = 4
			}
			if p+w > len(b) {
				return nil, false
			}
			first := int(binary.BigEndian.Uint16(b[p:]))
			left := int(b[p+2])
			if format == 2 {
				left = int(binary.BigEndian.Uint16(b[p+2:]))
			}
			p += w
			for s := first; s <= first+left && len(sids) < nGlyphs; s++ {
				sids = append(sids, s)
			}
		default:
			return nil, false
		}
	}
	return sids, true
}

// encodingKey is where the clear text's `/Encoding` key begins, passing over a longer key that starts with it
// (`/EncodingScheme`); -1 when there is none.
func encodingKey(clear []byte) int {
	key := []byte("/Encoding")
	for from := 0; ; {
		m := bytes.Index(clear[from:], key)
		if m < 0 {
			return -1
		}
		m += from
		if end := m + len(key); end == len(clear) || t1Delimiter(clear[end]) {
			return m
		}
		from = m + len(key)
	}
}

// t1Delimiter is whether c ends a PostScript name: white space or one of the self-delimiting characters.
func t1Delimiter(c byte) bool { return psSpace(c) || bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0 }
