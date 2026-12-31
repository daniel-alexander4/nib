// Package docmodel is the one document model the editable exports share (PLAN-import-export D4, D16, ADR-192).
//
// It holds data and nothing that reads a PDF: the reader is `docmodel/read`, and the writers (`internal/docwrite/<format>`,
// P02.S04 and P03) import this package and no PDF reader — `TestNoWriterReachesAPDFReader` holds that over the transitive
// import graph, so a writer cannot grow its own reading of the page and give a fifth document of one PDF.
package docmodel

import "nib/internal/mathml"

// Kind is what a Block is.
type Kind string

const (
	Heading   Kind = "heading"
	Paragraph Kind = "paragraph"
	ListItem  Kind = "listitem"
	Table     Kind = "table"
	Figure    Kind = "figure"
	// Formula is a display formula: one span, carrying Math (PLAN-pdf-maths D7). An inline formula is a span with Math
	// inside its paragraph.
	Formula Kind = "formula"
)

// AllKinds is every Kind, in the const block's order. A census holds it to the block (`go/ast`), and the writers' kind
// census reads it, so a kind no writer handles cannot be added silently.
var AllKinds = []Kind{Heading, Paragraph, ListItem, Table, Figure, Formula}

// Source says which structure a document, or one of its pages, was read from (D17).
const (
	SourceTree     = "tree"     // the author's own tagging
	SourceProposal = "proposal" // the tagger's proposal over the page's runs
	SourceMixed    = "mixed"    // a tagged document some of whose pages fell back to the proposal
)

// Span is a stretch of text in one style. Link is an http, https or mailto URI, else "" (W1).
type Span struct {
	Text   string
	Bold   bool
	Italic bool
	Link   string
	// Math is set when the span is a formula (PLAN-pdf-maths D7, grill pin A1): Text is its linear text — the one string,
	// so every escape door and the word oracle already cover it — and Math says how a writer carries it.
	Math *Math
}

// Math is how a formula is carried: one outcome from D6's table, and the cause where the outcome is the floor. Writers
// switch on Outcome, never on which other fields happen to be set — so a Tree, read since P03.S01, lifts nothing until
// a writer is given the outcome that carries it — PLAN-pdf-maths P04 was not built (D10 no-go), so /pending 1011.
type Math struct {
	Outcome string
	Cause   string
	// Picture is the formula cut from its page (P02.S02b), set when Outcome is MathOutcomePicture: a PNG sized in points
	// (Image.WidthPt, HeightPt). Its alt text is the span's Text — the picture carries no text of its own.
	Picture *Image
	// Shape is the same answer as shapes (ADR-263), set INSTEAD of Picture where the caller's format writes SVG and the
	// page could be read as shapes; the outcome is MathOutcomePicture either way.
	Shape *FormulaShape
	// DepthPt is how far an inline formula's picture reaches below the line's baseline, in points: a writer lowers the
	// picture by it so the formula sits on the line. 0 for a display.
	DepthPt float64
	// EmPt is the type size of the line the formula stands on, in points, set with the picture: a reflowing writer (the
	// web page and the e-book) sizes the picture in ems of it, so the formula follows the reader's text size (ADR-253).
	// 0 when the read could not say; Word and OpenDocument keep the picture in points.
	EmPt float64
	// Tree is the formula as `mathgeom` read it (P03.S01), nil where it was not asked for or the parser refused; Parse
	// is the parser's cause then ("" with a tree, and where nothing was asked).
	Tree  *mathml.Node
	Parse string
}

// D6's one table of outcomes and causes (PLAN-pdf-maths): every writer, the header, the CLI and the window read these.
const (
	MathOutcomeMathML  = "mathml"   // P04: the parser was sure
	MathOutcomePicture = "picture"  // P02.S02b: the region cropped to a picture, the text its alt
	MathOutcomeAltOnly = "alt-only" // the linear text alone, for the cause below
)

// Why a formula is alt-only (D6's causes; mathgeom's refusals map onto the last four).
const (
	MathCauseNotAsked         = "not-asked" // the caller did not ask for pictures (read.Options.Pictures false)
	MathCauseNoTool           = "no-tool"
	MathCauseToolFailed       = "tool-failed"
	MathCauseOverMemory       = "over-memory"
	MathCauseTooLarge         = "too-large"
	MathCauseOverBudget       = "over-budget"
	MathCauseOverPixels       = "over-pixels"
	MathCauseToolStopped      = "tool-stopped"
	MathCauseOverExportBudget = "over-export-budget"
	MathCauseUnconsumedGlyph  = "unconsumed-glyph"
	MathCauseAmbiguous        = "ambiguous"
	MathCauseUnsupported      = "unsupported-construct"
	MathCauseOverBound        = "over-bound"
	MathCauseNoRegion         = "no-region" // a tree formula the read found no region of its page for: nothing was cut
)

// FormulaOutcomes counts formulas by D6's outcome and, for the floor, its cause: flat integers, one per word of the
// table above (P02.S03 puts them in the header). Count is the ONE writer of its fields (a census holds it), called by
// the one summing helper `read.Pictures`, which both the flowing export and the presentation go through.
type FormulaOutcomes struct {
	MathML, Picture                                                      int
	NotAsked, NoTool, ToolFailed, OverMemory, TooLarge, OverBudget       int
	OverPixels, ToolStopped, OverExportBudget                            int
	UnconsumedGlyph, Ambiguous, UnsupportedConstruct, OverBound, Unknown int
	NoRegion                                                             int
}

// Count adds one formula of the given outcome and cause. An outcome or cause outside D6's table is counted Unknown,
// never dropped.
func (f *FormulaOutcomes) Count(outcome, cause string) {
	switch outcome {
	case MathOutcomeMathML:
		f.MathML++
		return
	case MathOutcomePicture:
		f.Picture++
		return
	}
	switch cause {
	case MathCauseNotAsked:
		f.NotAsked++
	case MathCauseNoTool:
		f.NoTool++
	case MathCauseToolFailed:
		f.ToolFailed++
	case MathCauseOverMemory:
		f.OverMemory++
	case MathCauseTooLarge:
		f.TooLarge++
	case MathCauseOverBudget:
		f.OverBudget++
	case MathCauseOverPixels:
		f.OverPixels++
	case MathCauseToolStopped:
		f.ToolStopped++
	case MathCauseOverExportBudget:
		f.OverExportBudget++
	case MathCauseUnconsumedGlyph:
		f.UnconsumedGlyph++
	case MathCauseAmbiguous:
		f.Ambiguous++
	case MathCauseUnsupported:
		f.UnsupportedConstruct++
	case MathCauseOverBound:
		f.OverBound++
	case MathCauseNoRegion:
		f.NoRegion++
	default:
		f.Unknown++
	}
}

// Total is every formula counted.
func (f FormulaOutcomes) Total() int {
	return f.MathML + f.Picture + f.NotAsked + f.NoTool + f.ToolFailed + f.OverMemory + f.TooLarge + f.OverBudget +
		f.OverPixels + f.ToolStopped + f.OverExportBudget + f.UnconsumedGlyph + f.Ambiguous + f.UnsupportedConstruct +
		f.OverBound + f.Unknown + f.NoRegion
}

// Degraded is every formula written as its text for a cause other than not-asked: a format that carries pictures asked
// for one and did not get it. md and txt ask for none, so their text is the format and not a loss (PLAN-pdf-maths D9's
// `degraded`, ADR-231).
func (f FormulaOutcomes) Degraded() int {
	return f.Total() - f.MathML - f.Picture - f.NotAsked
}

// Cell is one table cell: its paragraphs, each a run of spans. ColSpan and RowSpan are at least 1.
type Cell struct {
	Paragraphs [][]Span
	ColSpan    int
	RowSpan    int
	Header     bool
}

// Image is a picture, or the placeholder that stands for one a writer cannot carry.
type Image struct {
	// Data is the encoded picture, nil for a placeholder; Ext is "jpg" or "png".
	Data          []byte
	Ext           string
	Width, Height int
	// WidthPt and HeightPt are the size the picture stood at on its page, in points, where the reader knows it (a formula's
	// picture); 0 where it does not, and a writer sizes by the pixels.
	WidthPt, HeightPt float64
	// Placeholder is the cause Data is nil, one of pdfops' Placeholder* words, or "".
	Placeholder string
	// Alt describes the picture: the author's, else "Scanned page N" for a page that is only a picture (D20).
	Alt string
}

// Block is one thing in the document, in reading order.
type Block struct {
	Kind Kind
	// Level is a heading's level (1-6) or a list item's nesting (1 is outermost).
	Level int
	// Marker is a list item's label as drawn; List numbers the list it belongs to.
	Marker string
	List   int
	// Page is the page the block begins on.
	Page int
	// Dir is "ltr" or "rtl", from the block's text.
	Dir string
	// Spans is the text of a heading, paragraph or list item.
	Spans []Span
	// Rows is a table's cells, row by row; HeaderRows is how many leading rows are headers.
	Rows       [][]Cell
	HeaderRows int
	// Image is a Figure's picture.
	Image *Image
	// Running says a paragraph is a running header or footer.
	Running bool
}

// Text is the block's text without style.
func (b Block) Text() string {
	var s string
	for _, sp := range b.Spans {
		s += sp.Text
	}
	return s
}

// Meta is what the document says of itself. Title is never taken from a source path; Lang is the catalog's, else "und".
// Author is the name the caller gave (`nib export --author`), "" for none; like Title it is never read from the PDF.
// Cover is a picture the caller gave for the book's cover (`nib export --cover`); only the EPUB writer has a place for it.
type Meta struct {
	Title  string
	Author string
	Lang   string
	Dir    string
	Cover  *Cover
	// Outline is the document's own bookmarks, depth first, as `pdfops.Outline` reads them (ADR-265): the e-book cuts its
	// chapters and lists its contents from them. Titles are the PDF's text, cleaned by the writer that shows them.
	Outline []OutlineEntry
}

// OutlineEntry is one bookmark: its title, the page it opens (from 1) and its depth (0 at the top).
type OutlineEntry struct {
	Title       string
	Page, Level int
}

// Cover is a cover picture the caller supplied, checked by `exportdoc.CoverOf`: its bytes as given and "jpg" or "png".
type Cover struct {
	Data []byte
	Ext  string
}

// FlaggedPage is a page the export read with a stated limit.
type FlaggedPage struct {
	Page  int
	Cause string
}

// Causes a page is flagged (D17, D19, D20).
const (
	FlagTreeIncomplete = "tree-incomplete" // the author's tree does not account for the page's visible words
	FlagLayout         = "layout"          // the grouping reported a layout it could not order (the cause is in Report.Layout)
	FlagUnread         = "unread-glyphs"   // glyphs with no text the document lets nib read
	FlagEmpty          = "nothing-read"    // no text and no picture was read from the page
)

// Report is what the export did not carry, and why — counts and enumerations only, never a name or a value, so the
// route can put it in a header (W3, W11).
type Report struct {
	// Source is SourceTree, SourceProposal or SourceMixed (SourceProposal for an untagged document).
	Source string
	// Tagged says the document has a structure tree at all.
	Tagged bool
	// TreeUnread says the tree could not be read; the proposal was used throughout.
	TreeUnread bool
	// FlaggedPages are pages read with a limit; ScannedPages are pages exported as their own picture (D20).
	FlaggedPages []FlaggedPage
	ScannedPages []int
	// Layout names, by page, the layout the grouping could not order (D19).
	Layout map[int]string
	// Placeholders counts pictures not carried, by cause. DroppedLinks counts links not carried, by cause.
	Placeholders map[string]int
	DroppedLinks map[string]int
	// Text left out because a reader could not see it, by cause (D30, X6).
	CoveredText   int
	MaybeCovered  int
	HiddenText    int
	HiddenLayer   int
	OffPage       int
	CoverUntested int
	UnreadGlyphs  int
	// ReadGlyphs counts the glyphs of the kept runs that were read as text (spaces aside): the measure UnreadGlyphs is
	// judged against when an export is refused because most of the document could not be read (`exportdoc.Refused`).
	ReadGlyphs int
	// ArtifactText counts runs of text the document marks as an artifact (page numbers, running headers, watermarks), left
	// out of every export (/pending 949).
	ArtifactText int
	// RunningSetAside counts running headers and footers a tagged page's tree does not hold, left out of that page.
	RunningSetAside int
	// NoTextPages counts pages that draw no glyph at all (a scan, or text drawn as outlines); SkippedImages counts pictures
	// drawn and not offered as figures, by cause ("artifact", "small").
	NoTextPages   int
	SkippedImages map[string]int
	// UnstyledLines counts lines whose style could not be cut and are one plain span.
	UnstyledLines int
	// TablesAsText counts tables past the bounds in bound.go, written as one line per row.
	TablesAsText int
	// BidiControls counts the text-direction embedding, override and isolate controls Clean removes from the text (/pending 947).
	BidiControls int
	// Formulas counts the formulas written, by D6's outcome and cause (P02.S02b; the facts carry them from P02.S03).
	Formulas FormulaOutcomes
	// OverCapFormulas counts formulas left as prose because their page held more than the carve-out reads
	// (`pdfops.ExportFormulas.OverCap`, past `mathRegionCap`); UnmatchedRules the rules the carve-out did not try
	// against a formula once its budget was spent (`RuleBudget`), so a fraction there may read as two lines. Both are
	// facts about the read, the same for every format, and neither is one of D6's outcomes.
	OverCapFormulas, UnmatchedRules int
	// VectorFormulas counts the formulas the read found drawn as shapes inside a line of text (`pdfops.ExportFormulas.
	// VectorMaths`, PLAN-pdf-maths D11): no text to read, so a picture where the format takes one. A fact about the read,
	// like the two above, and not one of D6's outcomes (each is also counted there, by the outcome its writer gave it).
	VectorFormulas int
	// ShapePagesUnchecked counts pages whose maths drawn as shapes was not looked for, the page holding more than the
	// read looks through (`pdfops.ExportFormulas.VectorBudget`): formulas there may be missing from their sentences.
	ShapePagesUnchecked int
	// Pages counts the pages read (`read.CountPage`), so "every page draws no glyph" is a comparison with NoTextPages.
	Pages int
}

// Document is the model.
type Document struct {
	Meta   Meta
	Blocks []Block
	Report Report
}
