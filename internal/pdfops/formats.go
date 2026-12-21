package pdfops

import "strings"

// The format table (PLAN-import-export P01.S01, ADR-184): the ONE list of the document types Nib turns
// into a PDF. Every other place that names an extension or a MIME type — the open door, the folder
// listing, the pickers' `accept`, the .desktop file's MimeType — is a view of this table, and
// TestTheFormatTableIsTheOnlyList fails on a second list (ADR-009: a rule gets one door).
//
// A row is added in the slice that builds its producer, never ahead of it: a format listed here is a
// format Nib converts today, so the pickers and the folder listing never offer what the doors refuse.
// A format whose tool is absent stays in the table with the tool named (L4) and is dropped only where
// a picker would offer a file Nib cannot convert on this machine.

// Format is one row. Exts are lowercase with no dot; MIME types are what a browser and a desktop file
// say for it.
type Format struct {
	Key   string
	Label string
	Exts  []string
	MIME  []string
	Tool  MissingTool
	// Image marks a raster image the open door reads by magic bytes (sniffImage) on all four routes.
	Image bool
	// Family is what the format's BYTES look like (D32): the table classifies by content, and an extension
	// that disagrees with the sniffed family is a named refusal, except where bytes cannot say (text).
	Family Family
	// Kind is the group a person knows the format by — one of the Kind* names below. Open…'s tooltip lists the
	// formats under these headings (ADR-217). It is a label for people and decides nothing.
	Kind string
	// Associate marks a format the desktop offers Nib for: build/nib.desktop's MimeType and Windows' `nib
	// register` claim PDF and these rows only (ADR-249). Open…, drag-and-drop and the folder listing still take
	// every row.
	Associate bool
}

// RasterFormatKeys is the one answer to "a picture Nib reads itself": the keys of the rows that are a raster image
// and start no outside tool (PLAN-image-edit P03.S01's allowlist for a replacement picture).
func RasterFormatKeys() []string {
	var out []string
	for _, f := range Formats() {
		if f.Image && f.Tool == ToolNone {
			out = append(out, f.Key)
		}
	}
	return out
}

// The groups Open…'s tooltip lists the formats under (ADR-217).
const (
	KindBooks      = "Books"
	KindImages     = "Images"
	KindOffice     = "Office documents"
	KindPostScript = "PostScript"
	KindText       = "Text"
	KindWeb        = "Web pages and email"
)

// Family is the kind of bytes a format is made of, as the sniffer (sniffFamily) can tell.
type Family int

const (
	FamilyNone       Family = iota // not classified by bytes
	FamilyImage                    // a raster image, decided by sniffImage
	FamilyText                     // text: bytes cannot name the format, the extension does
	FamilyZip                      // an OOXML or OpenDocument package
	FamilyOLE                      // a legacy Office compound file
	FamilyRTF                      // Rich Text
	FamilyPostScript               // a PostScript program or EPS file: `%!` or a DOS EPS header
	FamilyHEIF                     // a HEIC / HEIF picture: an ISO base media `ftyp` box naming a HEIF brand
	FamilyMHTML                    // a saved page as one MIME message: `MIME-Version` and `multipart/related` near the top
	FamilyEmail                    // a mail message: RFC 5322 header lines at the top (`From:`, `Received:`, `Message-ID:`…), not a saved page
	FamilyHTML                     // a web page: markup that opens `<!doctype html` or `<html`, or carries an `<html`, `<head` or `<body` tag early
	FamilySVG                      // an SVG picture: its first element is `<svg`
)

const (
	mimeOOXML = "application/vnd.openxmlformats-officedocument."
	mimeODF   = "application/vnd.oasis.opendocument."
)

var formats = []Format{
	{Key: "png", Label: "PNG image", Exts: []string{"png"}, MIME: []string{"image/png"}, Image: true, Family: FamilyImage, Kind: KindImages},
	{Key: "jpeg", Label: "JPEG image", Exts: []string{"jpg", "jpeg"}, MIME: []string{"image/jpeg"}, Image: true, Family: FamilyImage, Kind: KindImages},
	{Key: "tiff", Label: "TIFF image", Exts: []string{"tif", "tiff"}, MIME: []string{"image/tiff"}, Image: true, Family: FamilyImage, Kind: KindImages},
	{Key: "webp", Label: "WebP image", Exts: []string{"webp"}, MIME: []string{"image/webp"}, Image: true, Family: FamilyImage, Kind: KindImages},

	{Key: "gif", Label: "GIF image", Exts: []string{"gif"}, MIME: []string{"image/gif"}, Image: true, Family: FamilyImage, Kind: KindImages},
	{Key: "bmp", Label: "BMP image", Exts: []string{"bmp"}, MIME: []string{"image/bmp"}, Image: true, Family: FamilyImage, Kind: KindImages},
	{Key: "cbz", Label: "Comic book archive (CBZ)", Exts: []string{"cbz"}, MIME: []string{"application/vnd.comicbook+zip", "application/x-cbz"}, Family: FamilyZip, Kind: KindBooks},

	{Key: "markdown", Label: "Markdown", Exts: []string{"md", "markdown"}, MIME: []string{"text/markdown"}, Family: FamilyText, Kind: KindText, Associate: true},

	{Key: "doc", Label: "Word (.doc)", Exts: []string{"doc"}, MIME: []string{"application/msword"}, Tool: ToolLibreOffice, Family: FamilyOLE, Kind: KindOffice},
	{Key: "docx", Label: "Word", Exts: []string{"docx"}, MIME: []string{mimeOOXML + "wordprocessingml.document"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
	{Key: "odt", Label: "OpenDocument text", Exts: []string{"odt"}, MIME: []string{mimeODF + "text"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
	{Key: "rtf", Label: "Rich Text", Exts: []string{"rtf"}, MIME: []string{"application/rtf"}, Tool: ToolLibreOffice, Family: FamilyRTF, Kind: KindOffice},
	{Key: "txt", Label: "Plain text", Exts: []string{"txt"}, MIME: []string{"text/plain"}, Family: FamilyText, Kind: KindText},
	{Key: "xls", Label: "Excel (.xls)", Exts: []string{"xls"}, MIME: []string{"application/vnd.ms-excel"}, Tool: ToolLibreOffice, Family: FamilyOLE, Kind: KindOffice},
	{Key: "xlsx", Label: "Excel", Exts: []string{"xlsx"}, MIME: []string{mimeOOXML + "spreadsheetml.sheet"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
	{Key: "ods", Label: "OpenDocument spreadsheet", Exts: []string{"ods"}, MIME: []string{mimeODF + "spreadsheet"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
	{Key: "csv", Label: "CSV", Exts: []string{"csv"}, MIME: []string{"text/csv"}, Family: FamilyText, Kind: KindText},
	{Key: "ppt", Label: "PowerPoint (.ppt)", Exts: []string{"ppt"}, MIME: []string{"application/vnd.ms-powerpoint"}, Tool: ToolLibreOffice, Family: FamilyOLE, Kind: KindOffice},
	{Key: "pptx", Label: "PowerPoint", Exts: []string{"pptx"}, MIME: []string{mimeOOXML + "presentationml.presentation"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
	{Key: "ps", Label: "PostScript", Exts: []string{"ps"}, MIME: []string{"application/postscript"}, Tool: ToolGhostscript, Family: FamilyPostScript, Kind: KindPostScript},
	{Key: "eps", Label: "Encapsulated PostScript", Exts: []string{"eps"}, MIME: []string{"application/eps", "image/x-eps"}, Tool: ToolGhostscript, Family: FamilyPostScript, Kind: KindPostScript},
	{Key: "heic", Label: "HEIC / HEIF image", Exts: []string{"heic", "heif"}, MIME: []string{"image/heic", "image/heif"}, Tool: ToolHEIF, Family: FamilyHEIF, Kind: KindImages},
	{Key: "html", Label: "Web page (HTML)", Exts: []string{"html", "htm", "xhtml"}, MIME: []string{"text/html", "application/xhtml+xml"}, Tool: ToolBrowser, Family: FamilyHTML, Kind: KindWeb},
	{Key: "svg", Label: "SVG picture", Exts: []string{"svg"}, MIME: []string{"image/svg+xml"}, Tool: ToolBrowser, Family: FamilySVG, Kind: KindImages},
	{Key: "mhtml", Label: "Saved web page (MHTML)", Exts: []string{"mhtml", "mht"}, MIME: []string{"multipart/related"}, Tool: ToolBrowser, Family: FamilyMHTML, Kind: KindWeb},
	{Key: "eml", Label: "Email (.eml)", Exts: []string{"eml"}, MIME: []string{"message/rfc822"}, Tool: ToolBrowser, Family: FamilyEmail, Kind: KindWeb},
	{Key: "epub", Label: "E-book (EPUB)", Exts: []string{"epub"}, MIME: []string{"application/epub+zip"}, Tool: ToolBrowser, Family: FamilyZip, Kind: KindBooks, Associate: true},
	{Key: "odp", Label: "OpenDocument presentation", Exts: []string{"odp"}, MIME: []string{mimeODF + "presentation"}, Tool: ToolLibreOffice, Family: FamilyZip, Kind: KindOffice},
}

// Formats returns a copy of the table, so no caller can edit the one list.
func Formats() []Format {
	out := make([]Format, len(formats))
	for i, f := range formats {
		f.Exts = append([]string(nil), f.Exts...)
		f.MIME = append([]string(nil), f.MIME...)
		out[i] = f
	}
	return out
}

func normalExt(ext string) string { return strings.ToLower(strings.TrimPrefix(ext, ".")) }

// FormatForExt returns the row an extension (any case, with or without the dot) belongs to.
func FormatForExt(ext string) (Format, bool) {
	ext = normalExt(ext)
	for _, f := range Formats() {
		for _, e := range f.Exts {
			if e == ext {
				return f, true
			}
		}
	}
	return Format{}, false
}

// FormatAvailable reports whether this machine can convert the format: its tool, if it has one, is found.
func FormatAvailable(f Format) bool {
	switch f.Tool {
	case ToolNone:
		return true
	case ToolLibreOffice:
		return LibreOfficeAvailable()
	case ToolGhostscript:
		return GhostscriptAvailable()
	case ToolHEIF:
		return HEIFAvailable()
	case ToolBrowser:
		return BrowserAvailable()
	}
	return false
}

// FormatMIMEs lists the MIME types of every row keep accepts, in table order.
func FormatMIMEs(keep func(Format) bool) []string {
	var out []string
	for _, f := range Formats() {
		if keep(f) {
			out = append(out, f.MIME...)
		}
	}
	return out
}

// IsFormatExt reports whether an extension names a row of the table. Every row opens at every route (path,
// upload, URL, OS hand-off) through `Import` (ADR-185), so the folder listing offers every row; the desktop's
// file associations claim only the `Associate` rows (ADR-249).
func IsFormatExt(ext string) bool {
	_, ok := FormatForExt(ext)
	return ok
}
