// Package exportdoc is the ONE export of a document to another format (PLAN-pdf-maths D9, ADR-231): the table of
// formats, the read and the write for each, the facts the export reports and the refusals it makes. Both the window's
// route (`internal/server`, POST /api/export/document) and the command line (`nib export`) call `Export` and
// `FactsOf`; neither reads, writes or projects a report for itself.
//
// It imports neither `internal/server` nor `internal/cli` (so both can import it), and not `internal/sign`: whether the
// file was signed is the caller's fact, handed to `FactsOf`.
package exportdoc

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"sort"

	"nib/internal/docmodel"
	"nib/internal/docmodel/read"
	"nib/internal/docwrite/docx"
	"nib/internal/docwrite/epub"
	"nib/internal/docwrite/html"
	"nib/internal/docwrite/markdown"
	"nib/internal/docwrite/odt"
	"nib/internal/docwrite/text"
	"nib/internal/pdfops"
	"nib/internal/pptxexport"
)

// MaxFactList caps each list the facts carry, so a hostile file cannot grow the header past what a browser accepts; a
// capped list says so (`truncated`). The same bound as X-Nib-Revision's.
const MaxFactList = 1024

// Format is one row of the format table: the content type and the writer.
type Format struct {
	Mime  string
	Write func(context.Context, docmodel.Document) ([]byte, error)
	// Slides marks the one positioned format: it is written from the page reader and not from the flowing model (D21,
	// ADR-206), and Write is nil — `Export` calls `Slides` for it.
	Slides bool
	// Pictures says the format carries a formula as a picture (PLAN-pdf-maths D7/D8): the read asks the crop door. md and
	// txt write the text alone, so their read starts no process.
	Pictures bool
	// Author says the format has a place for the author's name (ADR-237), Cover that it has one for a cover picture
	// (EPUB alone). The window's Save dialog shows its Author and Cover fields from the same answer (ADR-250,
	// `EXPORT_TAKES`, `TestTheWindowKnowsWhichFormatsTakeAnAuthorAndACover`).
	Author, Cover bool
	// Shapes says the format draws a formula as shapes in the reader's own text colour where the page allows it
	// (ADR-263): SVG inside the page, which only the web page and the e-book hold.
	Shapes bool
}

// Formats is the one list of document formats an export writes, keyed by the word the route's `format` and the command
// line's `--format` take. The window's Format line is the same list, from the format table's `exports` rows (W10).
var Formats = map[string]Format{
	"md":   {"text/markdown; charset=utf-8", markdown.Write, false, false, false, false, false}, // ADR-194 writes
	"html": {"text/html; charset=utf-8", html.Write, false, true, true, false, true},
	"txt":  {"text/plain; charset=utf-8", text.Write, false, false, false, false, false},                                             // ADR-194 writes
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", docx.Write, false, true, true, false, false}, // ADR-194 writes
	"odt":  {"application/vnd.oasis.opendocument.text", odt.Write, false, true, true, false, false},                                  // ADR-194 writes
	"epub": {"application/epub+zip", epub.Write, false, true, true, true, true},                                                      // ADR-194 writes
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", nil, true, true, true, false, false},       // ADR-194 writes
}

// Names is every format word, sorted.
func Names() []string {
	out := make([]string, 0, len(Formats))
	for k := range Formats {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Title is the name the user confirmed, folded to one line and capped; else the literal "Document" (X9). It is never the
// PDF's /Title and never a source path.
func Title(s string) string {
	t := docmodel.OneLine(s)
	if r := []rune(t); len(r) > 200 {
		t = string(r[:200])
	}
	if t == "" {
		return "Document"
	}
	return t
}

// Author is the author's name the caller gave, folded to one line and capped as Title is; "" stays "" (no author is
// written). Like the title it is never the PDF's own /Author.
func Author(s string) string {
	t := docmodel.OneLine(s)
	if r := []rune(t); len(r) > 200 {
		t = string(r[:200])
	}
	return t
}

// Options are what a caller says about the export beyond its format: the title the user confirmed (Title), the author's
// name (Author) and a cover picture (Cover, EPUB only). The zero value is the window's old call with no title.
type Options struct {
	Title  string
	Author string
	Cover  []byte
}

// MaxCoverBytes and MaxCoverPixels bound a cover picture: a cover is one picture of a page, and the bounds are well past
// any e-reader's screen (a 4K screen is 8.3 MP).
const (
	MaxCoverBytes  = 16 << 20
	MaxCoverPixels = 40_000_000
)

// ErrCover is a cover the export will not carry: not a JPEG or PNG, unreadable, or past MaxCoverBytes/MaxCoverPixels.
// ErrCoverFormat is a cover asked of a format with no place for one (every format but epub).
var (
	ErrCover       = errors.New("the cover must be a JPEG or PNG picture of at most 16 MiB and 40 megapixels")
	ErrCoverFormat = errors.New("only an EPUB has a cover")
)

// CoverOf checks a cover picture and names its type. Its header alone is decoded (the dimensions), never its pixels:
// the bytes are carried as given.
func CoverOf(b []byte) (*docmodel.Cover, error) {
	if len(b) == 0 || len(b) > MaxCoverBytes {
		return nil, ErrCover
	}
	var cfg image.Config
	var err error
	ext := ""
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(b))
		ext = "jpg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err = png.DecodeConfig(bytes.NewReader(b))
		ext = "png"
	default:
		return nil, ErrCover
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxCoverPixels {
		return nil, ErrCover
	}
	return &docmodel.Cover{Data: b, Ext: ext}, nil
}

// ErrUnknownFormat is a format word not in Formats.
var ErrUnknownFormat = errors.New("format must be md, html, txt, docx, odt, epub or pptx")

// ErrUnwritten marks a failure of a writer itself, as opposed to a refusal about the document: the route answers 500
// for it, never 422.
var ErrUnwritten = errors.New("the document was not written")

// The presentation's two caps, named here so a caller refuses them without importing the writer (one importer,
// `TestOnlyTheExportRouteImportsThePowerPointWriter`). The same values: errors.Is holds either way.
var (
	ErrTooManySlides = pptxexport.ErrTooManySlides
	ErrTooLarge      = pptxexport.ErrTooLarge
)

// Result is one export: the bytes, what the read did not carry, whether there was anything to write at all, and
// whether anything was written as text.
type Result struct {
	Body   []byte
	Report docmodel.Report
	// Empty says the read found nothing to write: no text and no picture. Body is nil then.
	Empty bool
	// WroteText says some text was written (a heading, a paragraph, a table, a formula) — not pictures alone.
	WroteText bool
}

// Export reads pdf once, through the ONE reader for the format (`read.Read`, or the page reader for slides), and writes
// it. A cancelled ctx returns the context's error; `pdfops.ErrShuttingDown` is Nib closing; `pdfops.ErrEncrypted` an
// encrypted document; `ErrUnwritten` a writer that failed; `ErrTooManySlides`/`ErrTooLarge` the
// presentation's caps; any other error a document the reader could not read.
func Export(ctx context.Context, pdf []byte, format string, o Options) (Result, error) {
	f, ok := Formats[format]
	if !ok {
		return Result{}, ErrUnknownFormat
	}
	var cover *docmodel.Cover
	if o.Cover != nil {
		if !f.Cover {
			return Result{}, ErrCoverFormat
		}
		var err error
		if cover, err = CoverOf(o.Cover); err != nil {
			return Result{}, err
		}
	}
	title, author := Title(o.Title), Author(o.Author)
	if f.Slides {
		body, rep, empty, wrote, err := Slides(ctx, pdf, title, author)
		if err != nil {
			return Result{Report: rep}, err
		}
		if empty {
			body = nil
		}
		return Result{Body: body, Report: rep, Empty: empty || len(body) == 0, WroteText: wrote}, nil
	}
	model, err := read.Read(ctx, pdf, read.Options{Title: title, Author: author, Pictures: f.Pictures, Shapes: f.Shapes})
	if err != nil {
		return Result{}, err
	}
	model.Meta.Cover = cover
	res := Result{Report: model.Report, WroteText: wroteText(model.Blocks)}
	if len(model.Blocks) == 0 {
		res.Empty = true
		return res, nil
	}
	body, err := f.Write(ctx, model)
	if err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return res, err
		}
		return res, errors.Join(ErrUnwritten, err)
	}
	res.Body, res.Empty = body, len(body) == 0
	return res, nil
}

// wroteText says a block other than a picture was written.
func wroteText(blocks []docmodel.Block) bool {
	for _, b := range blocks {
		if b.Kind != docmodel.Figure {
			return true
		}
	}
	return false
}

// The causes a document is refused for (D9's CLI contract): stable tokens a program reads on stderr.
const (
	CauseEncrypted    = "encrypted"      // pdfops.ErrEncrypted: the document is encrypted and opens with no password
	CauseNoText       = "no-text"        // every page is a scan (no glyph, its picture carried) and nothing was written as text
	CauseUnreadGlyphs = "unread-glyphs"  // more of the document's characters could not be read as text than could (or nothing to write and some could not)
	CauseEmpty        = "empty"          // nothing to write for any other reason (text covered, hidden, off the page)
	CauseTooManyPages = "too-many-pages" // ErrTooManySlides: more pages than a presentation holds (pptx only)
	CauseTooLarge     = "too-large"      // ErrTooLarge: more picture bytes than a presentation holds (pptx only)
)

// Refused names why a result is not an export a program can use, or "" when it is. `unread-glyphs` and `empty` are
// for a result with nothing to write (the route refuses those too, naming the first); `no-text` is a scan: EVERY page is
// one of the reader's own scanned pages (no glyph, and its picture carried — `Report.ScannedPages`, uncapped) and nothing
// was written as text. The route still writes a scan's pages as pictures (D20); the command line refuses it. A page that
// draws no glyph and no picture (blank, or a drawing alone) is no scan: it falls to `empty`, as at the route.
func Refused(r Result) string {
	switch {
	case r.Empty && r.Report.UnreadGlyphs > 0:
		return CauseUnreadGlyphs
	case r.Report.UnreadGlyphs > r.Report.ReadGlyphs:
		// Most of what the pages draw could not be read (a music font, a symbol font with no text behind it): what would
		// be written is the rest — a title, bar numbers — and not the document (/pending 1017). The window still writes
		// it and says how many characters it could not read; the route asks Refused only of an empty result.
		return CauseUnreadGlyphs
	case r.Report.Pages > 0 && len(r.Report.ScannedPages) == r.Report.Pages && !r.WroteText:
		return CauseNoText
	case r.Empty:
		return CauseEmpty
	}
	return ""
}

// PageFlag is one flagged page in the facts.
type PageFlag struct {
	Page  int    `json:"page"`
	Cause string `json:"cause"`
}

// Facts is what an export says about itself: the X-Nib-Export header and `nib export --json` (PLAN-import-export W11,
// D23, D28; PLAN-pdf-maths D9). Integers, enums and page numbers only — never a name, a value or a word of the document
// (W3) — built field by field from `docmodel.Report` by FactsOf alone, and the one struct the window's wording table is
// checked against. Source is "tree", "proposal" or "mixed". Signed says the file the export was read from carried a
// signature: the export is a new, unsigned document. Additive keys keep V at 1: an absent key reads as nothing.
//
// The formula keys are D6's table, one flat integer per outcome and per cause a formula was written as its text
// (`docmodel.FormulaOutcomes`); FormulasDegraded is those written as text for any cause but not-asked (md and txt ask
// for no pictures, so their text is the format, not a loss).
type Facts struct {
	V                   int        `json:"v"`
	Source              string     `json:"source"`
	DroppedLinks        int        `json:"droppedLinks"`
	PlaceholderImages   int        `json:"placeholderImages"`
	FlaggedPages        []PageFlag `json:"flaggedPages"`
	ScannedPages        []int      `json:"scannedPages"`
	CoveredText         int        `json:"coveredText"`
	HiddenText          int        `json:"hiddenText"`
	OffPage             int        `json:"offPage"`
	UnreadGlyphs        int        `json:"unreadGlyphs"`
	ArtifactText        int        `json:"artifactText"`
	TablesAsText        int        `json:"tablesAsText"`
	BidiControls        int        `json:"bidiControls"`
	Signed              bool       `json:"signed"`
	UnappliedRedactions int        `json:"unappliedRedactions"`
	Truncated           bool       `json:"truncated"`

	FormulasMathML               int `json:"formulasMathml"`
	FormulasPicture              int `json:"formulasPicture"`
	FormulasNotAsked             int `json:"formulasNotAsked"`
	FormulasNoTool               int `json:"formulasNoTool"`
	FormulasToolFailed           int `json:"formulasToolFailed"`
	FormulasOverMemory           int `json:"formulasOverMemory"`
	FormulasTooLarge             int `json:"formulasTooLarge"`
	FormulasOverBudget           int `json:"formulasOverBudget"`
	FormulasOverPixels           int `json:"formulasOverPixels"`
	FormulasToolStopped          int `json:"formulasToolStopped"`
	FormulasOverExportBudget     int `json:"formulasOverExportBudget"`
	FormulasUnconsumedGlyph      int `json:"formulasUnconsumedGlyph"`
	FormulasAmbiguous            int `json:"formulasAmbiguous"`
	FormulasUnsupportedConstruct int `json:"formulasUnsupportedConstruct"`
	FormulasOverBound            int `json:"formulasOverBound"`
	FormulasNoRegion             int `json:"formulasNoRegion"`
	FormulasUnknown              int `json:"formulasUnknown"`
	FormulasDegraded             int `json:"formulasDegraded"`
	// FormulasOverCap and FormulaRulesUnmatched are the read's own (docmodel.Report): formulas left as prose on a page
	// past the carve-out's cap, and rules it did not try once its budget was spent. Not in formulasDegraded, which is D6's.
	FormulasOverCap       int `json:"formulasOverCap"`
	FormulaRulesUnmatched int `json:"formulaRulesUnmatched"`
	// FormulasVectorMaths is the read's own too (docmodel.Report.VectorFormulas): formulas drawn as shapes, with no text
	// to read (PLAN-pdf-maths D11). Each is also in D6's counts, by the outcome its format gave it.
	FormulasVectorMaths int `json:"formulasVectorMaths"`
	// FormulaShapePagesUnchecked is the read's own (docmodel.Report.ShapePagesUnchecked): pages where maths drawn as
	// shapes was not looked for, the page holding more than the read looks through.
	FormulaShapePagesUnchecked int `json:"formulaShapePagesUnchecked"`
}

func sum(m map[string]int) (n int) {
	for _, v := range m {
		n += v
	}
	return n
}

// FactsOf projects the reader's Report onto the facts: the ONE Report → Facts conversion (a census holds it).
//
// Two of the Report's counts are deliberately not facts (/pending 994): `UnstyledLines` (a line's words are all
// written, only its bold or italic is not) and `SkippedImages` (pictures the read leaves out on purpose — artifacts and
// marks too small to be a figure). Neither is something the reader of the export is missing.
func FactsOf(rep docmodel.Report, signed bool, unapplied int) Facts {
	m := rep.Formulas
	f := Facts{
		V: 1, FlaggedPages: []PageFlag{}, ScannedPages: []int{}, Source: rep.Source, DroppedLinks: sum(rep.DroppedLinks), PlaceholderImages: sum(rep.Placeholders),
		CoveredText: rep.CoveredText + rep.MaybeCovered, HiddenText: rep.HiddenText + rep.HiddenLayer, OffPage: rep.OffPage,
		UnreadGlyphs: rep.UnreadGlyphs, ArtifactText: rep.ArtifactText, TablesAsText: rep.TablesAsText, BidiControls: rep.BidiControls, Signed: signed, UnappliedRedactions: unapplied,
		FormulasMathML: m.MathML, FormulasPicture: m.Picture, FormulasNotAsked: m.NotAsked, FormulasNoTool: m.NoTool,
		FormulasToolFailed: m.ToolFailed, FormulasOverMemory: m.OverMemory, FormulasTooLarge: m.TooLarge, FormulasOverBudget: m.OverBudget,
		FormulasOverPixels: m.OverPixels, FormulasToolStopped: m.ToolStopped, FormulasOverExportBudget: m.OverExportBudget,
		FormulasUnconsumedGlyph: m.UnconsumedGlyph, FormulasAmbiguous: m.Ambiguous, FormulasUnsupportedConstruct: m.UnsupportedConstruct,
		FormulasOverBound: m.OverBound, FormulasNoRegion: m.NoRegion, FormulasUnknown: m.Unknown, FormulasDegraded: m.Degraded(),
		FormulasOverCap: rep.OverCapFormulas, FormulaRulesUnmatched: rep.UnmatchedRules, FormulasVectorMaths: rep.VectorFormulas,
		FormulaShapePagesUnchecked: rep.ShapePagesUnchecked,
	}
	for _, p := range rep.FlaggedPages {
		f.FlaggedPages = append(f.FlaggedPages, PageFlag{Page: p.Page, Cause: p.Cause})
	}
	f.ScannedPages = append(f.ScannedPages, rep.ScannedPages...)
	sort.Ints(f.ScannedPages)
	if len(f.FlaggedPages) > MaxFactList {
		f.FlaggedPages, f.Truncated = f.FlaggedPages[:MaxFactList], true
	}
	if len(f.ScannedPages) > MaxFactList {
		f.ScannedPages, f.Truncated = f.ScannedPages[:MaxFactList], true
	}
	return f
}

// Slides reads the document once through the export reader (which applies the visibility rule before it groups) and
// writes a slide per page. The report's per-page counts come from the ONE page helper the flowing read uses
// (`read.CountPage`, D7's one-count pin), so the facts say the same things (Y3); empty says the pages held neither text
// nor a picture, wrote that some text was placed.
func Slides(ctx context.Context, data []byte, title, author string) (body []byte, rep docmodel.Report, empty, wrote bool, err error) {
	// The count is asked before the read: the read lays out and decodes every page, and the cap is on the writer's output.
	if n, perr := pdfops.PageCount(data); perr == nil && n > pptxexport.MaxSlides {
		return nil, rep, false, false, pptxexport.ErrTooManySlides
	}
	ed, err := pdfops.ExportRead(ctx, data, nil)
	if err != nil {
		return nil, rep, false, false, err
	}
	if len(ed.Pages) > pptxexport.MaxSlides {
		return nil, rep, false, false, pptxexport.ErrTooManySlides
	}
	rep.Source = docmodel.SourceProposal
	rep.Placeholders, rep.DroppedLinks = map[string]int{}, map[string]int{}
	any := false
	for _, ep := range ed.Pages {
		read.CountPage(&rep, ep)
		// The flowing read's own two page answers (ADR-231's same facts for every format): unread glyphs, formulas'
		// included, and what a scan is.
		if read.ReadWithUnreadGlyphs(ep) {
			rep.FlaggedPages = append(rep.FlaggedPages, docmodel.FlaggedPage{Page: ep.Page, Cause: docmodel.FlagUnread})
		}
		for _, f := range ep.Figures {
			if f.Placeholder != "" {
				rep.Placeholders[f.Placeholder]++
			}
		}
		if read.ScanFigure(ep) >= 0 {
			rep.ScannedPages = append(rep.ScannedPages, ep.Page)
		}
		if len(ep.Paragraphs) > 0 || len(ep.Tables) > 0 || len(ep.Figures) > 0 {
			any = true
		}
		if len(ep.Paragraphs) > 0 || len(ep.Tables) > 0 { // a slide's formulas sit in its paragraphs and cells
			wrote = true
		}
	}
	// The formulas each slide writes, through the one door and the one count (D6): after the read, never inside it.
	var reqs []pdfops.FormulaRequest
	var at []*pdfops.ExportMath
	for _, ep := range ed.Pages {
		for _, m := range pptxexport.Formulas(ep) {
			reqs, at = append(reqs, pdfops.FormulaRequest{Page: ep.Page, Rect: m.Rect, Baseline: m.Baseline, Display: m.Display}), append(at, m)
		}
	}
	crops, formulas, err := read.Pictures(ctx, data, ed.Pages, reqs, true)
	if err != nil {
		return nil, rep, false, false, err
	}
	rep.Formulas = formulas
	pics := map[*pdfops.ExportMath]pdfops.FormulaCrop{}
	for i, m := range at {
		pics[m] = crops[i]
	}
	body, counts, err := pptxexport.Write(ctx, ed, title, author, pics)
	if err != nil {
		if errors.Is(err, pptxexport.ErrTooManySlides) || errors.Is(err, pptxexport.ErrTooLarge) || ctx.Err() != nil {
			return nil, rep, false, false, err
		}
		return nil, rep, false, false, errors.Join(ErrUnwritten, err)
	}
	rep.BidiControls = counts.BidiControls
	if counts.DroppedLinks > 0 && len(rep.DroppedLinks) == 0 {
		rep.DroppedLinks["not-carried"] = counts.DroppedLinks
	}
	return body, rep, !any, wrote, nil
}
