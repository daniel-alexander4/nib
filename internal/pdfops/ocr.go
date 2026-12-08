package pdfops

import (
	"context"
	"fmt"
	"log"
	"nib/internal/pdfread"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/draw"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// ocrFont is the Unicode TrueType font the OCR text layer is written in. It must
// NOT be a core (Base-14) font: pdfcpu's TextWatermark truncates any rune > U+00FF
// to a space on the core-font path, which would silently drop the smart quotes,
// dashes, ellipses and ligatures real OCR emits. Roboto is a Type0/CID font (with
// a /ToUnicode CMap, so the layer extracts correctly) that pdfcpu bundles and
// installs into its user-font dir by default; it covers Latin + common punctuation.
const ocrFont = "Roboto-Regular"

// Word is one OCR'd word: its text and its rectangle in PDF points (bottom-left
// origin), already mapped from the rendered raster by the caller.
type Word struct {
	Page int        `json:"page"`
	Rect [4]float64 `json:"rect"` // x0,y0,x1,y1 — PDF points, bottom-left origin
	Text string     `json:"text"`
	// Block, Para and Line are tesseract's own layout hierarchy, as INDICES within the page.
	//
	// The engine already has them: tesseract.js walks `blocks → paragraphs → lines → words` and
	// hands back flattened arrays whose every word carries back-pointers to the three containers it
	// came from. Until P06.S06 the client iterated `data.words` and sent the box and the string,
	// dropping the layout the engine had just worked out.
	//
	// **Indices, not the objects.** The objects are large and mutually referential — a line holds
	// its words and each word holds its line — so they neither serialise nor belong on a wire.
	// Three integers per word carry everything the tagger needs.
	//
	// Zero for all three is what an older client sends, and it means "no hierarchy": the text layer
	// is then stamped exactly as before. It is never read as "block 0" — see groupWords.
	Block int `json:"block,omitempty"`
	Para  int `json:"para,omitempty"`
	Line  int `json:"line,omitempty"`
}

// PagesWithTextLayer is the pages of pdf that already carry invisible text — an OCR layer, nib's or another tool's —
// as the page map reads it (`MapText.Hidden`): the one rule for "this page has been OCR'd", asked here by the OCR
// route and, through `GET /api/ocr/pages`, by the window before it spends a recognition pass.
//
// It exists because a second OCR ADDED a second layer (/pending 851 part 4, measured: one word, two hidden runs):
// nothing recognised the first, so every word was found twice by search, copied twice, and a file stamped short
// before ADR-092 kept its short words under the fitted ones. A page that will not read is reported as having none;
// the stamp is what decides about that page.
func PagesWithTextLayer(pdf []byte) (map[int]bool, error) {
	ctx, err := pdfread.Validated(pdf, model.NewDefaultConfiguration())
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	budget := newFormWalkBudget(ctx.PageCount)
	for _, pg := range pdfread.Pages(ctx) {
		if has, herr := hiddenTextOn(ctx, pg, budget); herr == nil && has {
			out[pg.Nr] = true
		}
	}
	return out, nil
}

// StampTextLayer bakes an invisible, selectable text layer onto pdf — one text run
// per OCR'd word, positioned at its rect and drawn in render mode 3 (invisible).
// The page still looks exactly like the scan, but the text is searchable and
// copy-pasteable: this is the standard "searchable PDF" / OCR layer. The text is a
// real (...) Tj run (not glyph outlines), so pdftotext and pdf.js Find recover it.
// A right-to-left word is set as print sets one, in the reverse of reading order (ADR-097).
//
// Each word is then fitted to its box — its advance across it, its ink on the box's top and bottom — because pdfcpu
// can only set it at a whole-point size and unit scale (ADR-092, ocrfit.go).
//
// lang is the OCR language (e.g. "eng", "tha", "hin"); it selects the font, since
// one font can't cover every script. Thai/Devanagari use their vendored Noto face
// (installed by InstallOCRFonts at startup); everything else falls back to Roboto.
func StampTextLayer(pdf []byte, words []Word, lang string) ([]byte, error) {
	// api.TextWatermark below validates the chosen user font against pdfcpu's
	// in-memory font registry, which is only populated the first time a default
	// config is built (it installs + loads the bundled Roboto). Force that now,
	// before the per-word TextWatermark calls — otherwise a process whose first
	// font op is OCR rejects the font with "unsupported".
	model.NewDefaultConfiguration()
	fontName := ocrFontFor(lang)
	wms := map[int][]*model.Watermark{}
	fits := map[int][]stampedWord{} // beside wms: each page's stamped words, in the order they are stamped
	unfitted := 0
	widths := newRuneWidths(fontName)
	for _, w := range words {
		if strings.TrimSpace(w.Text) == "" {
			continue
		}
		// The size the word's ink fills its box at, to the nearest point — the fit carries the remainder. A word that
		// cannot be fitted is sized to its box's height, with a small floor that keeps a degenerate box's text
		// legible to extraction.
		pts, fit, fitted := fitWord(fontName, w.Text, w.Rect, widths)
		// Anchor at the box's bottom-left, in points. No fillcolor/mode in the
		// description string (the parser rejects mode 3) — RenderMode is set below.
		desc := fmt.Sprintf("fontname:%s, points:%d, scalefactor:1 abs, position:bl, offset:%.2f %.2f, rotation:0",
			fontName, pts, w.Rect[0], w.Rect[1])
		// pdfcpu's format.Text treats % as a placeholder introducer in watermark
		// text (%p page#, %P page count, %t timestamp, %v version; %% = a literal %).
		// Raw OCR text is full of bare % signs, and a % that isn't a valid placeholder
		// is dropped — a lone "%" collapses to the empty string, for which pdfcpu
		// computes a nil bounding box and panics (nil-pointer deref deep in the stamp
		// path). Escape every % to %% so it renders as a literal % and never triggers
		// substitution (this also stops e.g. an OCR'd "%P" turning into a page count).
		// A right-to-left word is set in the order it is seen, last letter first, so its letters are where the scan
		// has them and a reader that turns such a word round gets it the right way (ADR-097, ocrorder.go).
		set, reversed := setOrder(w.Text)
		text, err := stampText(set)
		if err != nil || text == "" {
			// OCR text is a scan's own words, not something a user can retype, so an
			// unrepresentable run is skipped rather than failing the whole layer.
			continue
		}
		wm, err := api.TextWatermark(context.Background(), text, desc, true, false, types.POINTS, nil)
		if err != nil {
			return nil, err
		}
		wm.RenderMode = draw.RenderMode(3) // invisible: a real Tj run that paints nothing
		// A page below 1 is REFUSED, not read as page 1 (`/pending 597`): a word placed on a page the
		// engine never read it from is a false text layer — Find lands on page 1 for text that is not
		// there — and TagOCRLayer groups by the raw number, so the coerced word also broke the tree.
		if w.Page < 1 {
			return nil, fmt.Errorf("an OCR word names page %d; pages are numbered from 1", w.Page)
		}
		wms[w.Page] = append(wms[w.Page], wm)
		fits[w.Page] = append(fits[w.Page], stampedWord{fit: fit, reversed: reversed})
		if !fitted {
			unfitted++
		}
	}
	if len(wms) == 0 {
		return pdf, nil
	}
	unpaired := 0
	out, err := addWatermarksWith(pdf, wms, func(ctx *model.Context, stamp func() error) error {
		pre := markersBeforeStamp(ctx, fits)
		if err := stamp(); err != nil {
			return err
		}
		var ferr error
		unpaired, ferr = fitStampedWords(ctx, pre, fits)
		return ferr
	})
	if err != nil {
		return nil, err
	}
	// Two causes, two counts: a word with nothing to fit, and a page where what pdfcpu wrote could not be paired
	// with what it was asked to write. Either way the word is in the layer, short, and ADR-091 reads it.
	if unfitted > 0 || unpaired > 0 {
		log.Printf("ocr: text layer left as stamped for %d word(s) with nothing to fit and %d on a page that could not be paired", unfitted, unpaired)
	}
	// The text layer is drawn in a font nib supplied and pdfcpu embedded, so the same rule applies
	// here as to authored Markdown: see dropCIDSets. The scan itself is the user's document and
	// nothing else about it is touched.
	return honestOptionalContent(embeddedFacesAreHonest(out, []string{fontName})), nil
}
