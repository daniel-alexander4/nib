// Copyright 2014 The Go Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package pdf implements reading of PDF files.
//
// Overview
//
// PDF is Adobe's Portable Document Format, ubiquitous on the internet.
// A PDF document is a complex data format built on a fairly simple structure.
// This package exposes the simple structure along with some wrappers to
// extract basic information. If more complex information is needed, it is
// possible to extract that information by interpreting the structure exposed
// by this package.
//
// Specifically, a PDF is a data structure built from Values, each of which has
// one of the following Kinds:
//
//	Null, for the null object.
//	Integer, for an integer.
//	Real, for a floating-point number.
//	Bool, for a boolean value.
//	Name, for a name constant (as in /Helvetica).
//	String, for a string constant.
//	Dict, for a dictionary of name-value pairs.
//	Array, for an array of values.
//	Stream, for an opaque data stream and associated header dictionary.
//
// The accessors on Value—Int64, Float64, Bool, Name, and so on—return
// a view of the data as the given type. When there is no appropriate view,
// the accessor returns a zero result. For example, the Name accessor returns
// the empty string if called on a Value v for which v.Kind() != Name.
// Returning zero values this way, especially from the Dict and Array accessors,
// which themselves return Values, makes it possible to traverse a PDF quickly
// without writing any error checking. On the other hand, it means that mistakes
// can go unreported.
//
// The basic structure of the PDF file is exposed as the graph of Values.
//
// Most richer data structures in a PDF file are dictionaries with specific interpretations
// of the name-value pairs. The Font and Page wrappers make the interpretation
// of a specific Value as the corresponding type easier. They are only helpers, though:
// they are implemented only in terms of the Value API and could be moved outside
// the package. Equally important, traversal of other PDF data structures can be implemented
// in other packages as needed.
//
package pdf

// BUG(rsc): The package is incomplete, although it has been used successfully on some
// large real-world PDF files.

// BUG(rsc): There is no support for closing open PDF files. If you drop all references to a Reader,
// the underlying reader will eventually be garbage collected.

// BUG(rsc): The library makes no attempt at efficiency. A value cache maintained in the Reader
// would probably help significantly.

// BUG(rsc): The support for reading encrypted files is weak.

// BUG(rsc): The Value API does not support error reporting. The intent is to allow users to
// set an error reporting callback in Reader, but that code has not been implemented.

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"os"
	"sort"
	"strconv"
)

// A Reader is a single PDF file open for reading.
type Reader struct {
	f               io.ReaderAt
	end             int64
	xref            []xref
	trailer         dict
	trailerptr      objptr
	key             []byte
	alg             cryptAlg
	XrefInformation ReaderXrefInformation
	PDFVersion      string

	// objStms caches each object stream's decoding and header between lookups (nib, /pending 758;
	// see NOTICE.nib and objStmCache).
	objStms map[string]*objStmCache
	// inStmDepth counts the object-stream lookups open on the stack (nib, NOTICE.nib divergence 8).
	inStmDepth int
}

type ReaderXrefInformation struct {
	StartPos               int64
	EndPos                 int64
	Length                 int64
	PositionLength         int64
	PositionStartPos       int64
	PositionEndPos         int64
	ItemCount              int64
	Type                   string
	IncludingTrailerEndPos int64
	IncludingTrailerLength int64
}

func (info *ReaderXrefInformation) PrintDebug() {
	log.Printf("Start of xref position bytes: %d", info.PositionStartPos)
	log.Printf("Length of xref position bytes: %d", info.PositionLength)
	log.Printf("End of xref position bytes: %d", info.PositionEndPos)
	log.Printf("xref start position byte: %d", info.StartPos)
	log.Printf("xref end position byte: %d", info.EndPos)
	log.Printf("xref length in bytes: %d", info.Length)
	log.Printf("xref type: %s", info.Type)
	log.Printf("Amount of items in xref: %d", info.ItemCount)
	log.Printf("xref end (including trailer) position byte: %d", info.IncludingTrailerEndPos)
	log.Printf("xref length (including trailer) in bytes: %d", info.IncludingTrailerLength)
}

// maxXrefEntries is ISO 32000-1 Annex C.2's limit on indirect objects in a file, 8,388,607, plus object 0. Upstream
// sized the xref table from the file's own `/Size` and grew it to whatever object number an `/Index` or subsection
// named, so `/Size 1500000000` in a ~60-byte xref stream was a fatal 48 GB allocation (the PLAN-returned-document P02
// phase-close review; NOTICE.nib divergence 7).
const maxXrefEntries = 1 << 23

// xrefLimit is how many xref entries a file of `end` bytes may name: eight per byte, at least 2^16, at most
// maxXrefEntries. The table is dense, indexed by object number, so the ISO limit alone still let a 438-byte file name
// object 8,388,000 and allocate 2.9 GB (the re-review of the fix above); a number this far past the file's size names
// no object the file can hold. Object streams compress, which is the eight.
func xrefLimit(end int64) int64 {
	l := 8 * end // the fork's module is go 1.17: no min/max built-ins
	if l < 1<<16 {
		l = 1 << 16
	}
	if l > maxXrefEntries {
		l = maxXrefEntries
	}
	return l
}

// xrefSpan refuses a subsection or `/Index` pair naming object numbers past limit.
func xrefSpan(start, n, limit int64) error {
	if start < 0 || n < 0 || start > limit || n > limit-start {
		return fmt.Errorf("xref names objects %d to %d, past the %d a file of this size may hold", start, start+n, limit)
	}
	return nil
}

type xref struct {
	ptr      objptr
	inStream bool
	stream   objptr
	offset   int64
}

func (x *xref) Ptr() objptr {
	return x.ptr
}

func (x *xref) Stream() objptr {
	return x.stream
}

// Offset is the byte offset the xref gives this object (0 for an object-stream member). nib (NOTICE.nib
// divergence 6): internal/sign checks that the dictionary a signature's gap belongs to is the one the xref
// points at, not an earlier definition of the same object number.
func (x *xref) Offset() int64 {
	return x.offset
}

func GetDict() dict {
	return dict{}
}

func (r *Reader) errorf(format string, args ...interface{}) {
	panic(fmt.Errorf(format, args...))
}

func (r *Reader) Xref() []xref {
	return r.xref
}

// Open opens a file for reading.
func Open(file string) (*Reader, error) {
	// TODO: Deal with closing file.
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return NewReader(f, fi.Size())
}

// NewReader opens a file for reading, using the data in f with the given total size.
func NewReader(f io.ReaderAt, size int64) (*Reader, error) {
	return NewReaderEncrypted(f, size, nil)
}

// NewReaderEncrypted opens a file for reading, using the data in f with the given total size.
// If the PDF is encrypted, NewReaderEncrypted calls pw repeatedly to obtain passwords
// to try. If pw returns the empty string, NewReaderEncrypted stops trying to decrypt
// the file and returns an error.
func NewReaderEncrypted(f io.ReaderAt, size int64, pw func() string) (*Reader, error) {
	buf := make([]byte, 10)
	f.ReadAt(buf, 0)
	if (!bytes.HasPrefix(buf, []byte("%PDF-1.")) || buf[7] < '0' || buf[7] > '7') && (!bytes.HasPrefix(buf, []byte("%PDF-2.")) || buf[7] < '0' || buf[7] > '0') {
		return nil, fmt.Errorf("not a PDF file: invalid header")
	}

	version := buf[5:8]

	end := size

	// Some PDF's are quite broken and have a lot of stuff after %%EOF.
	searchSize := int64(200)
	searchSizeRead := int(0)

	EOFDetect:
	for {
		buf = make([]byte, searchSize)

		searchSizeRead, _ = f.ReadAt(buf, end-searchSize)
		for len(buf) > 0 && buf[len(buf)-1] == '\n' || buf[len(buf)-1] == '\r' {
			buf = buf[:len(buf)-1]
		}
		buf = bytes.TrimRight(buf, "\r\n\t ")
		for {
			if len(buf) == 5 {
				break;
			}

			if bytes.HasSuffix(buf, []byte("%%EOF")) {
				break EOFDetect;
			}

			buf = buf[0:len(buf)-1]
		}

		searchSize += 200

		if searchSize > end {
			return nil, fmt.Errorf("not a PDF file: missing %%%%EOF")
		}
	}

	eofPosition := len(buf)

	// Read 200 bytes before the %%EOF.
	buf = make([]byte, int64(200))
	f.ReadAt(buf, end - (int64(searchSizeRead) - int64(eofPosition)) - int64(len(buf)))

	i := findLastLine(buf, "startxref")
	if i < 0 {
		return nil, fmt.Errorf("malformed PDF file: missing final startxref")
	}

	r := &Reader{
		f:               f,
		end:             end,
		XrefInformation: ReaderXrefInformation{},
		PDFVersion:      string(version),
	}
	pos := (end - (int64(searchSizeRead) - int64(eofPosition)) - int64(len(buf))) + int64(i)

	// Save the position of the startxref element.
	r.XrefInformation.PositionStartPos = pos

	b := newBuffer(io.NewSectionReader(f, pos, end-pos), pos)

	if b.readToken() != keyword("startxref") {
		return nil, fmt.Errorf("malformed PDF file: missing startxref")
	}

	startxref, ok := b.readToken().(int64)
	if !ok {
		return nil, fmt.Errorf("malformed PDF file: startxref not followed by integer")
	}

	// Save length. Useful for calculations later on.
	r.XrefInformation.PositionLength = b.realPos + 1

	// Save end position. Add 1 for the newline character.
	r.XrefInformation.PositionEndPos = r.XrefInformation.PositionStartPos + r.XrefInformation.PositionLength

	// Save start position of xref.
	r.XrefInformation.StartPos = startxref

	b = newBuffer(io.NewSectionReader(r.f, startxref, r.end-startxref), startxref)
	xref, trailerptr, trailer, err := readXref(r, b)
	if err != nil {
		return nil, err
	}
	r.xref = xref
	r.trailer = trailer
	r.trailerptr = trailerptr
	if trailer["Encrypt"] == nil {
		return r, nil
	}
	err = r.initEncrypt("")
	if err == nil {
		return r, nil
	}
	if pw == nil || err != ErrInvalidPassword {
		return nil, err
	}
	for {
		next := pw()
		if next == "" {
			break
		}
		if r.initEncrypt(next) == nil {
			return r, nil
		}
	}
	return nil, err
}

// Trailer returns the file's Trailer value.
func (r *Reader) Trailer() Value {
	return Value{r, r.trailerptr, r.trailer}
}

func readXref(r *Reader, b *buffer) ([]xref, objptr, dict, error) {
	tok := b.readToken()
	if tok == keyword("xref") {
		return readXrefTable(r, b)
	}
	if _, ok := tok.(int64); ok {
		b.unreadToken(tok)
		return readXrefStream(r, b)
	}
	return nil, objptr{}, nil, fmt.Errorf("malformed PDF: cross-reference table not found: %v", tok)
}

func readXrefStream(r *Reader, b *buffer) ([]xref, objptr, dict, error) {
	obj1 := b.readObject()
	obj, ok := obj1.(objdef)
	if !ok {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: cross-reference table not found: %v", objfmt(obj1))
	}
	strmptr := obj.ptr
	strm, ok := obj.obj.(stream)
	if !ok {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: cross-reference table not found: %v", objfmt(obj))
	}
	if strm.hdr["Type"] != name("XRef") {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref stream does not have type XRef")
	}
	size, ok := strm.hdr["Size"].(int64)
	if !ok {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref stream missing Size")
	}

	if err := xrefSpan(0, size, xrefLimit(r.end)); err != nil {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref stream /Size: %v", err)
	}
	table := make([]xref, size)

	table, err := readXrefStreamData(r, strm, table, size)
	if err != nil {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: %v", err)
	}

	seenPrev := map[int64]bool{}

	for prevoff := strm.hdr["Prev"]; prevoff != nil; {
		off, ok := prevoff.(int64)
		if !ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev is not integer: %v", prevoff)
		}

		if _, ok := seenPrev[off]; ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev loop detected: %v", off)
		}

		seenPrev[off] = true

		b := newBuffer(io.NewSectionReader(r.f, off, r.end-off), off)
		obj1 := b.readObject()
		obj, ok := obj1.(objdef)
		if !ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref prev stream not found: %v", objfmt(obj1))
		}
		prevstrm, ok := obj.obj.(stream)
		if !ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref prev stream not found: %v", objfmt(obj))
		}
		prevoff = prevstrm.hdr["Prev"]
		prev := Value{r, objptr{}, prevstrm}
		if prev.Kind() != Stream {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref prev stream is not stream: %v", prev)
		}
		if prev.Key("Type").Name() != "XRef" {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref prev stream does not have type XRef")
		}
		psize := prev.Key("Size").Int64()
		if psize > size {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref prev stream larger than last stream")
		}
		if table, err = readXrefStreamData(r, prev.data.(stream), table, psize); err != nil {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: reading xref prev stream: %v", err)
		}
	}

	// Save the xref type. Useful for adding data to it.
	r.XrefInformation.Type = "stream"
	r.XrefInformation.ItemCount = size

	r.XrefInformation.ItemCount = int64(len(table))

	return table, strmptr, strm.hdr, nil
}

func readXrefStreamData(r *Reader, strm stream, table []xref, size int64) ([]xref, error) {
	index, _ := strm.hdr["Index"].(array)
	if index == nil {
		index = array{int64(0), size}
	}
	if len(index)%2 != 0 {
		return nil, fmt.Errorf("invalid Index array %v", objfmt(index))
	}
	ww, ok := strm.hdr["W"].(array)
	if !ok {
		return nil, fmt.Errorf("xref stream missing W array")
	}

	var w []int
	for _, x := range ww {
		i, ok := x.(int64)
		// A field wider than eight bytes overflows decodeInt, and a width from the file sized the entry buffer
		// below with no bound (divergence 7).
		if !ok || i < 0 || i > 8 {
			return nil, fmt.Errorf("invalid W array %v", objfmt(ww))
		}
		w = append(w, int(i))
	}
	if len(w) < 3 {
		return nil, fmt.Errorf("invalid W array %v", objfmt(ww))
	}

	v := Value{r, objptr{}, strm}
	wtotal := 0
	for _, wid := range w {
		wtotal += wid
	}
	buf := make([]byte, wtotal)
	data := v.Reader()
	for len(index) > 0 {
		start, ok1 := index[0].(int64)
		n, ok2 := index[1].(int64)
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("malformed Index pair %v %v %T %T", objfmt(index[0]), objfmt(index[1]), index[0], index[1])
		}
		index = index[2:]
		if err := xrefSpan(start, n, xrefLimit(r.end)); err != nil {
			return nil, err
		}
		for i := 0; i < int(n); i++ {
			_, err := io.ReadFull(data, buf)
			if err != nil {
				return nil, fmt.Errorf("error reading xref stream: %v", err)
			}

			v1 := decodeInt(buf[0:w[0]])
			if w[0] == 0 {
				v1 = 1
			}

			v2 := decodeInt(buf[w[0] : w[0]+w[1]])
			v3 := decodeInt(buf[w[0]+w[1] : w[0]+w[1]+w[2]])
			x := int(start) + i
			for cap(table) <= x {
				table = append(table[:cap(table)], xref{})
			}
			if len(table) <= x {
				table = table[:x+1] // as the classic table does: an /Index past /Size indexed past the length
			}
			if table[x].ptr != (objptr{}) {
				continue
			}
			switch v1 {
			case 0:
				table[x] = xref{ptr: objptr{0, 65535}}
			case 1:
				table[x] = xref{ptr: objptr{uint32(x), uint16(v3)}, offset: int64(v2)}
			case 2:
				table[x] = xref{ptr: objptr{uint32(x), 0}, inStream: true, stream: objptr{uint32(v2), 0}, offset: int64(v3)}
			default:
				fmt.Printf("invalid xref stream type %d: %x\n", v1, buf)
			}
		}
	}
	return table, nil
}

func decodeInt(b []byte) int {
	x := 0
	for _, c := range b {
		x = x<<8 | int(c)
	}
	return x
}

func readXrefTable(r *Reader, b *buffer) ([]xref, objptr, dict, error) {
	var table []xref

	table, err := readXrefTableData(b, table, xrefLimit(r.end))
	if err != nil {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: %v", err)
	}

	// Get length of trailer keyword and newline.
	trailer_length := int64(len(keyword("trailer"))) + 1

	// Save end position.
	r.XrefInformation.EndPos = (r.XrefInformation.StartPos - trailer_length) + b.realPos

	// Save length position. Useful for calculations. Remove trailer keyword length, add 1 for newline.
	r.XrefInformation.Length = (b.realPos - trailer_length) + 1

	trailer, ok := b.readObject().(dict)
	if !ok {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref table not followed by trailer dictionary")
	}

	seenPrev := map[int64]bool{}

	for prevoff := trailer["Prev"]; prevoff != nil; {
		off, ok := prevoff.(int64)
		if !ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev is not integer: %v", prevoff)
		}

		if _, ok := seenPrev[off]; ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev loop detected: %v", off)
		}

		seenPrev[off] = true

		b := newBuffer(io.NewSectionReader(r.f, off, r.end-off), off)
		tok := b.readToken()
		if tok != keyword("xref") {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev does not point to xref")
		}
		table, err = readXrefTableData(b, table, xrefLimit(r.end))
		if err != nil {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: %v", err)
		}

		trailer, ok := b.readObject().(dict)
		if !ok {
			return nil, objptr{}, nil, fmt.Errorf("malformed PDF: xref Prev table not followed by trailer dictionary")
		}
		prevoff = trailer["Prev"]
	}

	size, ok := trailer[name("Size")].(int64)
	if !ok {
		return nil, objptr{}, nil, fmt.Errorf("malformed PDF: trailer missing /Size entry")
	}

	if size < int64(len(table)) {
		table = table[:size]
	}

	// Save the xref type. Useful for adding data to it.
	r.XrefInformation.Type = "table"

	// Save the amount of items in the table. Useful for generating a new id for the signature.
	r.XrefInformation.ItemCount = int64(len(table))

	// Save end position. Note that this is including the trailer and startxref (without value).
	r.XrefInformation.IncludingTrailerEndPos = r.XrefInformation.StartPos + b.realPos

	// Save length position. Useful for calculations.
	r.XrefInformation.IncludingTrailerLength = b.realPos + 1

	return table, objptr{}, trailer, nil
}

func readXrefTableData(b *buffer, table []xref, limit int64) ([]xref, error) {
	for {
		tok := b.readToken()
		if tok == keyword("trailer") {
			break
		}
		start, ok1 := tok.(int64)
		n, ok2 := b.readToken().(int64)

		if !ok1 || !ok2 {
			return nil, fmt.Errorf("malformed xref table")
		}
		if err := xrefSpan(start, n, limit); err != nil {
			return nil, err
		}
		for i := 0; i < int(n); i++ {
			off, ok1 := b.readToken().(int64)
			gen, ok2 := b.readToken().(int64)
			alloc, ok3 := b.readToken().(keyword)
			if !ok1 || !ok2 || !ok3 || alloc != keyword("f") && alloc != keyword("n") {
				return nil, fmt.Errorf("malformed xref table")
			}
			x := int(start) + i
			for cap(table) <= x {
				table = append(table[:cap(table)], xref{})
			}
			if len(table) <= x {
				table = table[:x+1]
			}
			if alloc == "n" && table[x].offset == 0 {
				table[x] = xref{ptr: objptr{uint32(x), uint16(gen)}, offset: int64(off)}
			}
		}
	}
	return table, nil
}

func findLastLine(buf []byte, s string) int {
	bs := []byte(s)
	max := len(buf)
	for {
		i := bytes.LastIndex(buf[:max], bs)
		if i <= 0 || i+len(bs) >= len(buf) {
			return -1
		}
		if (buf[i-1] == '\n' || buf[i-1] == '\r') && (buf[i+len(bs)] == '\n' || buf[i+len(bs)] == '\r') {
			return i
		}
		max = i
	}
}

// A Value is a single PDF value, such as an integer, dictionary, or array.
// The zero Value is a PDF null (Kind() == Null, IsNull() = true).
type Value struct {
	r    *Reader
	ptr  objptr
	data interface{}
}

// IsNull reports whether the value is a null. It is equivalent to Kind() == Null.
func (v Value) IsNull() bool {
	return v.data == nil
}

func (v Value) RawData() interface{} {
	return v.data
}

// A ValueKind specifies the kind of data underlying a Value.
type ValueKind int

// The PDF value kinds.
const (
	Null ValueKind = iota
	Bool
	Integer
	Real
	String
	Name
	Dict
	Array
	Stream
)

// Kind reports the kind of value underlying v.
func (v Value) Kind() ValueKind {
	switch v.data.(type) {
	default:
		return Null
	case bool:
		return Bool
	case int64:
		return Integer
	case float64:
		return Real
	case string:
		return String
	case name:
		return Name
	case dict:
		return Dict
	case array:
		return Array
	case stream:
		return Stream
	}
}

// String returns a textual representation of the value v.
// Note that String is not the accessor for values with Kind() == String.
// To access such values, see RawString, Text, and TextFromUTF16.
func (v Value) String() string {
	return objfmt(v.data)
}

func objfmt(x interface{}) string {
	switch x := x.(type) {
	default:
		return fmt.Sprint(x)
	case string:
		if isPDFDocEncoded(x) {
			return strconv.Quote(pdfDocDecode(x))
		}
		if isUTF16(x) {
			return strconv.Quote(utf16Decode(x[2:]))
		}
		return strconv.Quote(x)
	case name:
		return "/" + string(x)
	case dict:
		var keys []string
		for k := range x {
			keys = append(keys, string(k))
		}
		sort.Strings(keys)
		var buf bytes.Buffer
		buf.WriteString("<<")
		for i, k := range keys {
			elem := x[name(k)]
			if i > 0 {
				buf.WriteString(" ")
			}
			buf.WriteString("/")
			buf.WriteString(k)
			buf.WriteString(" ")
			buf.WriteString(objfmt(elem))
		}
		buf.WriteString(">>")
		return buf.String()

	case array:
		var buf bytes.Buffer
		buf.WriteString("[")
		for i, elem := range x {
			if i > 0 {
				buf.WriteString(" ")
			}
			buf.WriteString(objfmt(elem))
		}
		buf.WriteString("]")
		return buf.String()

	case stream:
		return fmt.Sprintf("%v@%d", objfmt(x.hdr), x.offset)

	case objptr:
		return fmt.Sprintf("%d %d R", x.id, x.gen)

	case objdef:
		return fmt.Sprintf("{%d %d obj}%v", x.ptr.id, x.ptr.gen, objfmt(x.obj))
	}
}

// Bool returns v's boolean value.
// If v.Kind() != Bool, Bool returns false.
func (v Value) Bool() bool {
	x, ok := v.data.(bool)
	if !ok {
		return false
	}
	return x
}

// Int64 returns v's int64 value.
// If v.Kind() != Int64, Int64 returns 0.
func (v Value) Int64() int64 {
	x, ok := v.data.(int64)
	if !ok {
		return 0
	}
	return x
}

// Float64 returns v's float64 value, converting from integer if necessary.
// If v.Kind() != Float64 and v.Kind() != Int64, Float64 returns 0.
func (v Value) Float64() float64 {
	x, ok := v.data.(float64)
	if !ok {
		x, ok := v.data.(int64)
		if ok {
			return float64(x)
		}
		return 0
	}
	return x
}

// RawString returns v's string value.
// If v.Kind() != String, RawString returns the empty string.
func (v Value) RawString() string {
	x, ok := v.data.(string)
	if !ok {
		return ""
	}
	return x
}

// Text returns v's string value interpreted as a ``text string'' (defined in the PDF spec)
// and converted to UTF-8.
// If v.Kind() != String, Text returns the empty string.
func (v Value) Text() string {
	x, ok := v.data.(string)
	if !ok {
		return ""
	}
	if isPDFDocEncoded(x) {
		return pdfDocDecode(x)
	}
	if isUTF16(x) {
		return utf16Decode(x[2:])
	}
	return x
}

// TextFromUTF16 returns v's string value interpreted as big-endian UTF-16
// and then converted to UTF-8.
// If v.Kind() != String or if the data is not valid UTF-16, TextFromUTF16 returns
// the empty string.
func (v Value) TextFromUTF16() string {
	x, ok := v.data.(string)
	if !ok {
		return ""
	}
	if len(x)%2 == 1 {
		return ""
	}
	if x == "" {
		return ""
	}
	return utf16Decode(x)
}

// Name returns v's name value.
// If v.Kind() != Name, Name returns the empty string.
// The returned name does not include the leading slash:
// if v corresponds to the name written using the syntax /Helvetica,
// Name() == "Helvetica".
func (v Value) Name() string {
	x, ok := v.data.(name)
	if !ok {
		return ""
	}
	return string(x)
}

// Key returns the value associated with the given name key in the dictionary v.
// Like the result of the Name method, the key should not include a leading slash.
// If v is a stream, Key applies to the stream's header dictionary.
// If v.Kind() != Dict and v.Kind() != Stream, Key returns a null Value.
func (v Value) Key(key string) Value {
	x, ok := v.data.(dict)
	if !ok {
		strm, ok := v.data.(stream)
		if !ok {
			return Value{}
		}
		x = strm.hdr
	}
	return v.r.resolve(v.ptr, x[name(key)])
}

func (v Value) GetPtr() objptr {
	return v.ptr
}

// KeyRef is the reference v's dictionary holds under key, without resolving it, and whether it holds one (nib,
// NOTICE.nib divergence 11): an accessor that changes no reading.
func (v Value) KeyRef(key string) (objptr, bool) {
	x, ok := v.data.(dict)
	if !ok {
		strm, ok := v.data.(stream)
		if !ok {
			return objptr{}, false
		}
		x = strm.hdr
	}
	p, ok := x[name(key)].(objptr)
	return p, ok
}

// Keys returns a sorted list of the keys in the dictionary v.
// If v is a stream, Keys applies to the stream's header dictionary.
// If v.Kind() != Dict and v.Kind() != Stream, Keys returns nil.
func (v Value) Keys() []string {
	x, ok := v.data.(dict)
	if !ok {
		strm, ok := v.data.(stream)
		if !ok {
			return nil
		}
		x = strm.hdr
	}
	keys := []string{} // not nil
	for k := range x {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	return keys
}

// Index returns the i'th element in the array v.
// If v.Kind() != Array or if i is outside the array bounds,
// Index returns a null Value.
func (v Value) Index(i int) Value {
	x, ok := v.data.(array)
	if !ok || i < 0 || i >= len(x) {
		return Value{}
	}
	return v.r.resolve(v.ptr, x[i])
}

// Len returns the length of the array v.
// If v.Kind() != Array, Len returns 0.
func (v Value) Len() int {
	x, ok := v.data.(array)
	if !ok {
		return 0
	}
	return len(x)
}

func (r *Reader) Resolve(parent objptr, x interface{}) Value {
	return r.resolve(parent, x)
}

func (r *Reader) resolve(parent objptr, x interface{}) Value {
	if ptr, ok := x.(objptr); ok {
		if ptr.id >= uint32(len(r.xref)) {
			return Value{}
		}
		xref := r.xref[ptr.id]
		if xref.ptr != ptr || !xref.inStream && xref.offset == 0 {
			return Value{}
		}
		var obj object
		if xref.inStream {
			// nib (NOTICE.nib divergence 8): finding a member resolves its stream, and opening that stream
			// resolves its /Length, /Filter and /DecodeParms — each of which may name a member again. A
			// stream listed inside itself, two streams inside each other, or a stream whose /Length is its
			// own member recursed until Go's stack limit, a fatal error no recover holds.
			if r.inStmDepth >= objStmMaxNesting {
				panic(ErrObjStmNested)
			}
			r.inStmDepth++
			defer func() { r.inStmDepth-- }()
			strm := r.resolve(parent, xref.stream)
			var extended map[objptr]bool
		Search:
			for {
				if strm.Kind() != Stream {
					panic("not a stream")
				}
				// nib (/pending 768, NOTICE.nib divergence 5): these three are read on EVERY lookup, so one
				// that is a reference resolves another object per lookup — and when that object sits in an
				// object stream whose dictionary does the same, the cost compounds per level (3^d reads a
				// lookup). A reference here is refused; pdfcpu refuses such streams too.
				for _, k := range []name{"Type", "N", "First"} {
					if _, ref := strm.data.(stream).hdr[k].(objptr); ref {
						panic(ErrObjStmIndirectKey)
					}
				}
				if strm.Key("Type").Name() != "ObjStm" {
					panic("not an object stream")
				}
				n := int(strm.Key("N").Int64())
				first := strm.Key("First").Int64()
				if first == 0 {
					panic("missing First")
				}
				// nib (/pending 758): the stream is decoded and its header lexed once per Reader, each
				// only as far as a lookup has needed, and the member is read from its own offset.
				// Upstream re-decoded the stream from its start and re-lexed the header for every
				// member, so a stream of N members cost N²/2 pairs per pass over the xref.
				c := r.objStm(strm)
				if off, ok := c.find(ptr.id, n); ok {
					x = c.readMember(first + off)
					break Search
				}
				ext := strm.Key("Extends")
				if ext.Kind() != Stream {
					panic("cannot find object in stream")
				}
				// nib (NOTICE.nib divergence 9): a stream that /Extends itself, or a ring of them, looped
				// here for ever. NewReader resolves /Encrypt before any caller can screen the document.
				if extended == nil {
					extended = map[objptr]bool{strm.data.(stream).ptr: true}
				}
				if p := ext.data.(stream).ptr; extended[p] {
					panic(ErrObjStmExtendsCycle)
				} else {
					extended[p] = true
				}
				strm = ext
			}
		} else {
			b := newBuffer(io.NewSectionReader(r.f, xref.offset, r.end-xref.offset), xref.offset)
			// nib (NOTICE.nib divergence 10): the /Encrypt dictionary's own strings are never encrypted
			// (§7.6.2); upstream decrypted them whenever the dictionary was resolved after the key was set.
			if ep, _ := r.trailer["Encrypt"].(objptr); ptr != ep {
				b.key = r.key
				b.alg = r.alg
			}

			obj = b.readObject()
			def, ok := obj.(objdef)
			if !ok {
				panic(fmt.Errorf("loading %v: found %T instead of objdef", ptr, obj))
				//return Value{}
			}
			if def.ptr != ptr {
				panic(fmt.Errorf("loading %v: found %v", ptr, def.ptr))
			}
			x = def.obj
		}
		parent = ptr
	}

	switch x := x.(type) {
	case nil, bool, int64, float64, name, dict, array, stream:
		return Value{r, parent, x}
	case string:
		return Value{r, parent, x}
	default:
		panic(fmt.Errorf("unexpected value type %T in resolve", x))
	}
}

type errorReadCloser struct {
	err error
}

func (e *errorReadCloser) Read([]byte) (int, error) {
	return 0, e.err
}

func (e *errorReadCloser) Close() error {
	return e.err
}

// Reader returns the data contained in the stream v.
// If v.Kind() != Stream, Reader returns a ReadCloser that
// responds to all reads with a ``stream not present'' error.
func (v Value) Reader() io.ReadCloser {
	x, ok := v.data.(stream)
	if !ok {
		return &errorReadCloser{fmt.Errorf("stream not present")}
	}
	var rd io.Reader
	rd = io.NewSectionReader(v.r.f, x.offset, v.Key("Length").Int64())
	if v.r.key != nil {
		rd = decryptStream(v.r.key, v.r.alg, x.ptr, rd)
	}
	filter := v.Key("Filter")
	param := v.Key("DecodeParms")
	switch filter.Kind() {
	default:
		panic(fmt.Errorf("unsupported filter %v", filter))
	case Null:
		// ok
	case Name:
		rd = applyFilter(rd, filter.Name(), param)
	case Array:
		for i := 0; i < filter.Len(); i++ {
			rd = applyFilter(rd, filter.Index(i).Name(), param.Index(i))
		}
	}

	return ioutil.NopCloser(rd)
}

func applyFilter(rd io.Reader, name string, param Value) io.Reader {
	switch name {
	default:
		panic("unknown filter " + name)
	case "FlateDecode":
		zr, err := zlib.NewReader(rd)
		if err != nil {
			panic(err)
		}
		pred := param.Key("Predictor")
		if pred.Kind() == Null {
			return zr
		}
		columns := param.Key("Columns").Int64()
		switch pred.Int64() {
		default:
			fmt.Println("unknown predictor", pred)
			panic("pred")
		case 12:
			return &pngUpReader{r: zr, hist: make([]byte, 1+columns), tmp: make([]byte, 1+columns)}
		}
	}
}

type pngUpReader struct {
	r    io.Reader
	hist []byte
	tmp  []byte
	pend []byte
}

func (r *pngUpReader) Read(b []byte) (int, error) {
	n := 0
	for len(b) > 0 {
		if len(r.pend) > 0 {
			m := copy(b, r.pend)
			n += m
			b = b[m:]
			r.pend = r.pend[m:]
			continue
		}
		_, err := io.ReadFull(r.r, r.tmp)
		if err != nil {
			return n, err
		}
		if r.tmp[0] != 2 {
			return n, fmt.Errorf("malformed PNG-Up encoding")
		}
		for i, b := range r.tmp {
			r.hist[i] += b
		}
		r.pend = r.hist[1:]
	}
	return n, nil
}

var passwordPad = []byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41, 0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80, 0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

// cryptAlg is the cipher a document's strings and streams are encrypted with (nib, NOTICE.nib divergence 10).
// Upstream carried a bool, "AES", meaning AESV2 — and decrypted no AES string at all.
type cryptAlg uint8

const (
	cryptRC4   cryptAlg = iota // V 1, 2: RC4, an object key derived per object (§7.6.2 algorithm 1)
	cryptAESV2                 // V 4, CFM AESV2: AES-128-CBC, an object key derived per object with "sAlT"
	cryptAESV3                 // V 5, CFM AESV3: AES-256-CBC under the file key itself (ISO 32000-2 §7.6.3.2)
)

func (r *Reader) initEncrypt(password string) error {
	// See PDF 32000-1:2008, §7.6.
	encrypt, _ := r.resolve(objptr{}, r.trailer["Encrypt"]).data.(dict)
	if encrypt["Filter"] != name("Standard") {
		return fmt.Errorf("unsupported PDF: encryption filter %v", objfmt(encrypt["Filter"]))
	}
	V, _ := encrypt["V"].(int64)
	if V == 5 {
		// nib (NOTICE.nib divergence 10): AES-256, ISO 32000-2 §7.6.4.3.3-4. Upstream refused it.
		return r.initEncryptV5(encrypt, password)
	}
	n, _ := encrypt["Length"].(int64)
	if n == 0 {
		n = 40
	}
	if n%8 != 0 || n > 128 || n < 40 {
		return fmt.Errorf("malformed PDF: %d-bit encryption key", n)
	}
	if V != 1 && V != 2 && (V != 4 || !okayV4(encrypt)) {
		return fmt.Errorf("unsupported PDF: encryption version V=%d; %v", V, objfmt(encrypt))
	}

	ids, ok := r.trailer["ID"].(array)
	if !ok || len(ids) < 1 {
		return fmt.Errorf("malformed PDF: missing ID in trailer")
	}
	idstr, ok := ids[0].(string)
	if !ok {
		return fmt.Errorf("malformed PDF: missing ID in trailer")
	}
	ID := []byte(idstr)

	R, _ := encrypt["R"].(int64)
	if R < 2 {
		return fmt.Errorf("malformed PDF: encryption revision R=%d", R)
	}
	if R > 4 {
		return fmt.Errorf("unsupported PDF: encryption revision R=%d", R)
	}
	O, _ := encrypt["O"].(string)
	U, _ := encrypt["U"].(string)
	if len(O) != 32 || len(U) != 32 {
		return fmt.Errorf("malformed PDF: missing O= or U= encryption parameters")
	}
	p, _ := encrypt["P"].(int64)
	P := uint32(p)

	// TODO: Password should be converted to Latin-1.
	pw := []byte(password)
	h := md5.New()
	if len(pw) >= 32 {
		h.Write(pw[:32])
	} else {
		h.Write(pw)
		h.Write(passwordPad[:32-len(pw)])
	}
	h.Write([]byte(O))
	h.Write([]byte{byte(P), byte(P >> 8), byte(P >> 16), byte(P >> 24)})
	h.Write([]byte(ID))
	key := h.Sum(nil)

	if R >= 3 {
		for i := 0; i < 50; i++ {
			h.Reset()
			h.Write(key[:n/8])
			key = h.Sum(key[:0])
		}
		key = key[:n/8]
	} else {
		key = key[:40/8]
	}

	c, err := rc4.NewCipher(key)
	if err != nil {
		return fmt.Errorf("malformed PDF: invalid RC4 key: %v", err)
	}

	var u []byte
	if R == 2 {
		u = make([]byte, 32)
		copy(u, passwordPad)
		c.XORKeyStream(u, u)
	} else {
		h.Reset()
		h.Write(passwordPad)
		h.Write([]byte(ID))
		u = h.Sum(nil)
		c.XORKeyStream(u, u)

		for i := 1; i <= 19; i++ {
			key1 := make([]byte, len(key))
			copy(key1, key)
			for j := range key1 {
				key1[j] ^= byte(i)
			}
			c, _ = rc4.NewCipher(key1)
			c.XORKeyStream(u, u)
		}
	}

	if !bytes.HasPrefix([]byte(U), u) {
		return ErrInvalidPassword
	}

	r.key = key
	r.alg = cryptRC4
	if V == 4 {
		r.alg = cryptAESV2
	}

	return nil
}

var ErrInvalidPassword = fmt.Errorf("encrypted PDF: invalid password")

// okayV4 accepts a V 4 encryption dictionary whose one crypt filter, for strings and streams alike, is AESV2.
// nib (NOTICE.nib divergence 10): the filter's /Length is written in bytes by some producers (16 — the three real
// documents of /pending 889) and in bits by others (128 — pdfcpu); upstream accepted 16 only, so it refused every
// document pdfcpu encrypts.
func okayV4(encrypt dict) bool {
	return okayCryptFilter(encrypt, "AESV2", 16)
}

// okayCryptFilter is okayV4's test for any one AES method: the stream and string filters are one filter, opened
// with the document, whose method is cfm and whose /Length, if any, says keyBytes in bytes or in bits.
func okayCryptFilter(encrypt dict, cfm name, keyBytes int64) bool {
	cf, ok := encrypt["CF"].(dict)
	if !ok {
		return false
	}
	stmf, ok := encrypt["StmF"].(name)
	if !ok {
		return false
	}
	strf, ok := encrypt["StrF"].(name)
	if !ok {
		return false
	}
	if stmf != strf {
		return false
	}
	cfparam, ok := cf[stmf].(dict)
	if !ok {
		return false
	}
	if cfparam["AuthEvent"] != nil && cfparam["AuthEvent"] != name("DocOpen") {
		return false
	}
	if l := cfparam["Length"]; l != nil && l != keyBytes && l != keyBytes*8 {
		return false
	}
	return cfparam["CFM"] == cfm
}

// initEncryptV5 derives the file key of an AES-256 document (ISO 32000-2 §7.6.4.3.3 algorithm 2.A): password
// is tried as the user's, then as the owner's, against the 48-byte /U and /O, and the key is unwrapped from
// /UE or /OE. Revision 6 hashes with algorithm 2.B; revision 5 (Adobe's extension level 3, deprecated) with a
// single SHA-256. /Perms is not checked: it vouches for /P, which no signature reading consults.
func (r *Reader) initEncryptV5(encrypt dict, password string) error {
	R, _ := encrypt["R"].(int64)
	if R != 5 && R != 6 {
		return fmt.Errorf("unsupported PDF: encryption revision R=%d", R)
	}
	if !okayCryptFilter(encrypt, "AESV3", 32) {
		return fmt.Errorf("unsupported PDF: encryption version V=5; %v", objfmt(encrypt))
	}
	O, _ := encrypt["O"].(string)
	U, _ := encrypt["U"].(string)
	OE, _ := encrypt["OE"].(string)
	UE, _ := encrypt["UE"].(string)
	if len(O) < 48 || len(U) < 48 || len(OE) != 32 || len(UE) != 32 {
		return fmt.Errorf("malformed PDF: missing O=, U=, OE= or UE= encryption parameters")
	}
	o, u := []byte(O[:48]), []byte(U[:48])
	// §7.6.4.3.3 step (a): the password, as UTF-8 (SASLprep is not applied: nib asks for none but the empty
	// one), truncated to 127 bytes.
	pw := []byte(password)
	if len(pw) > 127 {
		pw = pw[:127]
	}
	hash := func(salt, udata []byte) []byte { return hashV5(R, pw, salt, udata) }
	var wrapped, ikey []byte
	switch {
	case bytes.Equal(hash(u[32:40], nil), u[:32]):
		wrapped, ikey = []byte(UE), hash(u[40:48], nil)
	case bytes.Equal(hash(o[32:40], u), o[:32]):
		wrapped, ikey = []byte(OE), hash(o[40:48], u)
	default:
		return ErrInvalidPassword
	}
	cb, err := aes.NewCipher(ikey)
	if err != nil {
		return fmt.Errorf("malformed PDF: %v", err)
	}
	key := make([]byte, 32)
	cipher.NewCBCDecrypter(cb, make([]byte, aes.BlockSize)).CryptBlocks(key, wrapped)
	r.key = key
	r.alg = cryptAESV3
	return nil
}

// hashV5 is ISO 32000-2 §7.6.4.3.4 algorithm 2.B at revision 6, and the plain SHA-256 of revision 5.
func hashV5(R int64, pw, salt, udata []byte) []byte {
	h := sha256.New()
	h.Write(pw)
	h.Write(salt)
	h.Write(udata)
	k := h.Sum(nil)
	if R == 5 {
		return k
	}
	var e []byte
	for i := 0; i < 64 || int(e[len(e)-1]) > i-32; i++ {
		one := make([]byte, 0, len(pw)+len(k)+len(udata))
		one = append(append(append(one, pw...), k...), udata...)
		k1 := bytes.Repeat(one, 64)
		cb, _ := aes.NewCipher(k[:16])
		e = make([]byte, len(k1))
		cipher.NewCBCEncrypter(cb, k[16:32]).CryptBlocks(e, k1)
		// The first 16 bytes of e as a big-endian number, modulo 3: 256 ≡ 1 (mod 3), so their byte sum.
		sum := 0
		for _, b := range e[:16] {
			sum += int(b)
		}
		switch sum % 3 {
		case 0:
			s := sha256.Sum256(e)
			k = s[:]
		case 1:
			s := sha512.Sum384(e)
			k = s[:]
		default:
			s := sha512.Sum512(e)
			k = s[:]
		}
	}
	return k[:32]
}

// cryptKey is the key one object's strings and streams are encrypted under (§7.6.2 algorithm 1). nib
// (NOTICE.nib divergence 10): the key is the first n+5 bytes of the hash, at most 16 — upstream returned all 16
// whatever the file key's length, so every 40-bit RC4 document decrypted to noise — and AESV3 uses the file key
// itself.
func cryptKey(key []byte, alg cryptAlg, ptr objptr) []byte {
	if alg == cryptAESV3 {
		return key
	}
	h := md5.New()
	h.Write(key)
	h.Write([]byte{byte(ptr.id), byte(ptr.id >> 8), byte(ptr.id >> 16), byte(ptr.gen), byte(ptr.gen >> 8)})
	if alg == cryptAESV2 {
		h.Write([]byte("sAlT"))
	}
	k := h.Sum(nil)
	if n := len(key) + 5; n < len(k) {
		k = k[:n]
	}
	return k
}

// ErrMalformedAESString is the reader's panic over an AES-encrypted string that is not an initialisation vector
// followed by whole, correctly padded blocks (nib, NOTICE.nib divergence 10).
var ErrMalformedAESString = errors.New("malformed PDF: an AES-encrypted string is not whole blocks with valid padding")

func decryptString(key []byte, alg cryptAlg, ptr objptr, x string) string {
	key = cryptKey(key, alg, ptr)
	if alg == cryptRC4 {
		c, _ := rc4.NewCipher(key)
		data := []byte(x)
		c.XORKeyStream(data, data)
		return string(data)
	}
	// nib (NOTICE.nib divergence 10): upstream panicked "AES not implemented" here. The string is a 16-byte
	// initialisation vector, then CBC blocks whose last is PKCS#5-padded (§7.6.3.1). An empty string stays empty,
	// and so does a vector with no block after it: a real forms engine writes an empty signature /Name so
	// (/pending 889's disclosure_full.pdf), where §7.6.3.1 asks for one block of padding.
	if len(x) == 0 || len(x) == aes.BlockSize {
		return ""
	}
	if len(x) < 2*aes.BlockSize || len(x)%aes.BlockSize != 0 {
		panic(ErrMalformedAESString)
	}
	cb, err := aes.NewCipher(key)
	if err != nil {
		panic(fmt.Errorf("AES: %w", err))
	}
	data := []byte(x[aes.BlockSize:])
	cipher.NewCBCDecrypter(cb, []byte(x[:aes.BlockSize])).CryptBlocks(data, data)
	plain, ok := unpad(data)
	if !ok {
		panic(ErrMalformedAESString)
	}
	return string(plain)
}

// unpad removes PKCS#5 padding from decrypted CBC blocks.
func unpad(b []byte) ([]byte, bool) {
	if len(b) == 0 {
		return nil, false
	}
	n := int(b[len(b)-1])
	if n < 1 || n > aes.BlockSize || n > len(b) {
		return nil, false
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, false
		}
	}
	return b[:len(b)-n], true
}

func decryptStream(key []byte, alg cryptAlg, ptr objptr, rd io.Reader) io.Reader {
	key = cryptKey(key, alg, ptr)
	if alg != cryptRC4 {
		cb, err := aes.NewCipher(key)
		if err != nil {
			panic("AES: " + err.Error())
		}
		iv := make([]byte, 16)
		if _, err := io.ReadFull(rd, iv); err != nil {
			return &errorReadCloser{fmt.Errorf("malformed PDF: an AES-encrypted stream holds no initialisation vector: %w", err)}
		}
		cbc := cipher.NewCBCDecrypter(cb, iv)
		rd = &cbcReader{cbc: cbc, rd: rd}
	} else {
		c, _ := rc4.NewCipher(key)
		rd = &cipher.StreamReader{S: c, R: rd}
	}
	return rd
}

// cbcReader decrypts a CBC stream block by block. nib (NOTICE.nib divergence 10): it holds one block back, so
// the last block's padding is removed (§7.6.3.1) — upstream handed the padding on as stream data — and a stream
// that is not whole blocks is an error, not a silently short read.
type cbcReader struct {
	cbc  cipher.BlockMode
	rd   io.Reader
	next []byte // the block read ahead, decrypted, not yet handed on
	pend []byte
	done bool
}

func (r *cbcReader) Read(b []byte) (n int, err error) {
	for len(r.pend) == 0 {
		if r.done {
			return 0, io.EOF
		}
		if r.next == nil {
			if r.next, err = r.block(); err != nil {
				return 0, err
			}
			if r.next == nil {
				return 0, io.ErrUnexpectedEOF // no block at all after the initialisation vector
			}
		}
		after, err := r.block()
		if err != nil {
			return 0, err
		}
		if after == nil {
			last, ok := unpad(r.next)
			if !ok {
				return 0, ErrMalformedAESString
			}
			r.pend, r.next, r.done = last, nil, true
			continue
		}
		r.pend, r.next = r.next, after
	}
	n = copy(b, r.pend)
	r.pend = r.pend[n:]
	return n, nil
}

// block reads and decrypts the next block, answering nil at a clean end.
func (r *cbcReader) block() ([]byte, error) {
	buf := make([]byte, aes.BlockSize)
	if _, err := io.ReadFull(r.rd, buf); err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, fmt.Errorf("malformed PDF: an AES-encrypted stream is not whole blocks: %w", err)
	}
	r.cbc.CryptBlocks(buf, buf)
	return buf, nil
}

// signatureContents reports whether d is a dictionary whose /Contents is a signature's, which ISO 32000-2 §7.6.2
// leaves unencrypted (nib, NOTICE.nib divergence 10): a /Type of /Sig or /DocTimeStamp as pdfcpu tests it, or a
// /ByteRange as nib's own revision sweep finds a signature (internal/sign `signatureShaped`) — the union, so
// neither reading can see a signature this reader decrypted into noise.
func signatureContents(d dict) bool {
	t := d["Type"]
	return t == name("Sig") || t == name("DocTimeStamp") || d["ByteRange"] != nil
}

// nib (/pending 758, ADR-066): an object stream's decoding and header, kept between lookups.
//
// Upstream's resolve decoded an object stream from its start and lexed its `id offset` pairs until
// the wanted id, then read forward to the member — for every member, caching nothing, so resolving
// every xref entry (which pdfsign's verify and nib's revision sweep both do) cost N²/2 header pairs
// and N²/2 decoded bytes per stream of N members.
//
// The cache is LAZY in both halves, so it reaches exactly what upstream's lookup reached and nothing
// past it: the decoder is kept open and extended only as far as a read needs, and the header is lexed
// only as far as the wanted id. A stream whose zlib tail is corrupt, or whose /Length is short, after
// the wanted member still yields the member; an /N claiming more pairs than exist, with a bad token
// later, still yields the members listed before it. A panic raised part-way (by the lexer or the
// decoder) is kept and raised again by any later lookup that needs to go past it, as upstream's
// fresh decode would reach the same point and raise it again.
//
// Two divergences, declared in NOTICE.nib: upstream read the member by seeking the header's own buffer
// forward, and a /First pointing BEHIND the lexer's current 4 KB chunk seeks backward, which panicked
// (a negative buffer index) — the member is now read from its own offset, so it resolves; and member
// reads that cost more than the stream holds are refused (ErrObjStmTooCostly, /pending 760).
//
// No mutex: every Reader is used by one call on one goroutine — nib's internal/sign (revisions.go:174,
// verify.go:678, identity.go:206 and :462) and pdfsign (verify/verify.go:63, sign/sign.go:40) each
// open a Reader, use it, and drop it.
type objStmCache struct {
	dec    io.Reader   // the stream's decoder, kept open
	data   []byte      // the decoded bytes read so far
	err    error       // the (0, err) read that ended the decoding: io.EOF or a real error
	poison interface{} // a panic the decoder raised, raised again

	hdr      *buffer               // the header lexer, positioned after the pairs lexed so far
	lexed    int                   // pairs lexed
	hdrEOF   bool                  // the lexer reached the end: every later token is io.EOF
	hdrPanic interface{}           // a panic the lexer raised, raised again
	at       map[uint32]objStmPair // the FIRST listing of each id, as upstream's loop takes it

	spent   int64 // member bytes the lookups have consumed, over every lookup (/pending 760)
	lookups int64 // member reads
}

// ErrObjStmIndirectKey is raised (as a panic) when an object stream's /Type, /N or /First is a reference,
// which the lookup would resolve afresh every time (nib, /pending 768; NOTICE.nib divergence 5).
var ErrObjStmIndirectKey = errors.New("malformed PDF: an object stream's /Type, /N or /First is a reference")

// ErrObjStmTooCostly is raised (as a panic, as every malformation here is) when an object stream's
// member reads cost more than the stream can honestly account for (nib, /pending 760; NOTICE.nib).
//
// Honest members do not overlap, so every lookup of a stream together consumes about what the stream
// decodes to. Two shapes consume far more, and the caller's cost model cannot see either without paying
// it: many header ids naming ONE offset (400 ids at one 1 MB member: 44 s a pass), and offsets that
// overlap into one nested member (8,000 offsets into `[[[…]]]`: 30 s a pass, quadratic). The reader
// refuses a stream once its members' consumed bytes pass objStmSpendFactor times what it has decoded
// (plus a slack per lookup and per stream), and refuses to decode past objStmMaxDecoded at all.
var ErrObjStmTooCostly = errors.New("malformed PDF: an object stream's members cost more to read than the stream holds")

// ErrObjStmRunsPastEnd is raised (as a panic) when a read keeps asking an object stream for bytes
// after its end (nib, /pending 761; NOTICE.nib). Past the end the lexer's readByte answers '\n' for
// ever, so an array, hex string or literal string left open at the stream's clean end never
// terminates: readHexString spins, readLiteralString and readArray append until the process runs out
// of memory. pdfcpu reads all three documents, so its gate does not keep them out. An honest read
// reaches the end a few times (the last token's delimiter, one look-ahead); objStmMaxEndReads is far
// past that and far short of harm.
var ErrObjStmRunsPastEnd = errors.New("malformed PDF: an object stream member runs past the end of its stream")

// ErrObjStmNested is raised (as a panic) when resolving an object-stream member needs more than
// objStmMaxNesting further members on the way (nib; NOTICE.nib divergence 8). ISO 32000-1 7.5.7 keeps a
// stream, and an object stream's /Length, out of an object stream, so an honest lookup opens one stream
// whose dictionary is direct, or at most a short chain; the shapes past the bound are cycles — a stream
// listed inside itself, two inside each other, a /Length that is its own stream's member — which
// recursed until Go's stack limit, a fatal error from a 400-byte file.
var ErrObjStmNested = errors.New("malformed PDF: an object stream is reached only through other object streams' members")

// ErrObjStmExtendsCycle is raised (as a panic) when an object stream's /Extends chain returns to a
// stream it has already searched (nib; NOTICE.nib divergence 9), where upstream searched it again for ever.
var ErrObjStmExtendsCycle = errors.New("malformed PDF: an object stream's /Extends chain returns to itself")

// objStmMaxNesting is how many object-stream lookups may be open on the stack at once.
const objStmMaxNesting = 32

// objStmMaxEndReads is how many times one view may be told the stream has ended.
const objStmMaxEndReads = 64

const (
	objStmSpendFactor = 4
	objStmSpendSlack  = 4096 + 64 // per stream: one read-ahead chunk; per lookup: the reference look-ahead
	objStmMaxDecoded  = 64 << 20
)

// allowance is what the stream's member reads may consume in all.
func (c *objStmCache) allowance() int64 {
	return objStmSpendFactor*int64(len(c.data)) + 64*c.lookups + objStmSpendSlack
}

type objStmPair struct {
	idx int
	off int64
}

// objStm returns strm's cache, creating it (and its decoder) on first use. The key is every input the
// decoded bytes depend on — the stream's own objptr (which decryption keys on), its offset, and its
// Length, Filter and DecodeParms — so two streams share an entry only where they decode identically.
func (r *Reader) objStm(strm Value) *objStmCache {
	s := strm.data.(stream)
	key := fmt.Sprintf("%d %d@%d %s|%s|%s", s.ptr.id, s.ptr.gen, s.offset,
		objfmt(s.hdr["Length"]), objfmt(s.hdr["Filter"]), objfmt(s.hdr["DecodeParms"]))
	if c, ok := r.objStms[key]; ok {
		return c
	}
	c := &objStmCache{dec: strm.Reader(), at: map[uint32]objStmPair{}}
	c.hdr = newBuffer(&objStmView{c: c}, 0)
	c.hdr.allowEOF = true
	if r.objStms == nil {
		r.objStms = map[string]*objStmCache{}
	}
	r.objStms[key] = c
	return c
}

// find returns the offset the first of the header's first n pairs listing id gives it, lexing no
// further than that pair.
func (c *objStmCache) find(id uint32, n int) (int64, bool) {
	if p, ok := c.at[id]; ok && p.idx < n {
		return p.off, true
	}
	for c.lexed < n && !c.hdrEOF {
		if c.hdrPanic != nil {
			panic(c.hdrPanic)
		}
		got, off := c.lexPair()
		i := c.lexed
		c.lexed++
		if _, dup := c.at[got]; !dup {
			c.at[got] = objStmPair{i, off}
		}
		if c.hdr.eof {
			// Every later token is io.EOF, which upstream's loop reads as the pair (0, 0).
			c.hdrEOF = true
			if _, dup := c.at[0]; !dup {
				c.at[0] = objStmPair{c.lexed, 0}
			}
		}
		if got == id {
			return off, true
		}
	}
	if p, ok := c.at[id]; ok && p.idx < n {
		return p.off, true
	}
	return 0, false
}

func (c *objStmCache) lexPair() (id uint32, off int64) {
	defer func() {
		if rec := recover(); rec != nil {
			c.hdrPanic = rec
			panic(rec)
		}
	}()
	i, _ := c.hdr.readToken().(int64)
	o, _ := c.hdr.readToken().(int64)
	return uint32(i), o
}

// readMember reads the object at decoded offset at, as upstream read it after seeking there.
func (c *objStmCache) readMember(at int64) object {
	if at < 0 {
		panic(fmt.Errorf("malformed PDF: object stream member at offset %d", at))
	}
	// A member past where the decoding failed: upstream's seek forward hit the failure first and said
	// so at the offset it had decoded to, not at the member's (/pending 759's fuzz found the difference).
	for int64(len(c.data)) < at && c.extend() {
	}
	if int64(len(c.data)) < at && c.err != nil && c.err != io.EOF {
		panic(fmt.Errorf("malformed PDF: reading at offset %d: %v", len(c.data), c.err))
	}
	c.lookups++
	b := newBuffer(&objStmView{c: c, pos: at, member: true, start: at}, at)
	b.allowEOF = true
	x := b.readObject()
	c.spent += b.readOffset() - at
	return x
}

// extend decodes more of the stream, reporting false at its end. A read returning bytes and an error
// keeps the bytes and drops the error, as buffer.reload does; only a read of nothing ends it.
func (c *objStmCache) extend() bool {
	if c.poison != nil {
		panic(c.poison)
	}
	if c.err != nil {
		return false
	}
	if len(c.data) >= objStmMaxDecoded {
		panic(ErrObjStmTooCostly)
	}
	if cap(c.data)-len(c.data) < 4096 {
		grown := make([]byte, len(c.data), 2*cap(c.data)+8192)
		copy(grown, c.data)
		c.data = grown
	}
	for tries := 0; ; tries++ {
		n, err := c.read(c.data[len(c.data):cap(c.data)])
		if n > 0 {
			c.data = c.data[:len(c.data)+n]
			return true
		}
		if err != nil {
			c.err = err
			return false
		}
		if tries == 100 {
			c.err = io.ErrNoProgress
			return false
		}
	}
}

func (c *objStmCache) read(p []byte) (n int, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			c.poison = rec
			panic(rec)
		}
	}()
	return c.dec.Read(p)
}

// objStmView reads the cached decoding from pos, extending it as the read needs.
// A member's view charges what it delivers against the stream's allowance as it goes, so one parse
// that would overrun it stops there rather than at its end.
type objStmView struct {
	c      *objStmCache
	pos    int64
	member bool  // a member read, charged; the header lexer's view is not
	start  int64 // where the member read began
	ends   int   // reads answered with the stream's end (/pending 761)
}

func (v *objStmView) Read(p []byte) (int, error) {
	for v.pos >= int64(len(v.c.data)) {
		if !v.c.extend() {
			if v.ends++; v.ends > objStmMaxEndReads {
				panic(ErrObjStmRunsPastEnd)
			}
			return 0, v.c.err
		}
	}
	n := copy(p, v.c.data[v.pos:])
	v.pos += int64(n)
	if v.member && v.c.spent+(v.pos-v.start) > v.c.allowance() {
		panic(ErrObjStmTooCostly)
	}
	return n, nil
}
