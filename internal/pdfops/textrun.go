package pdfops

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/text/encoding/charmap"

	"nib/internal/contentstream"
	"nib/internal/fontcode"
	"nib/internal/mathml"
	"nib/internal/pdfread"
)

// Positioned runs — `PLAN-accessibility.md` P08.S02, which is `PLAN-text-reflow.md` P03.
//
// A page read into runs: one per text-showing operator (`Tj`, `TJ`, `'`, `"`), each carrying its text,
// the font it was selected by, its effective size, where its first glyph sits in user space, and how
// far it advances — with the width's source from the width reader (S01), so a run measured from
// nothing says so.
//
// # What a run is, and what it is not
//
// A run is the DOCUMENT's unit: one show operator. pdf.js's `getTextContent` items are not that —
// measured on a LibreOffice page, one `Tj` became three items split at a space. So agreement with
// pdf.js (seam S7) is asserted on what both readers must agree on regardless of how they cut text:
// the page's text, and the baselines it sits on. Grouping runs into lines is S03's, once.
//
// # Text is decoded only from what the document says
//
// `/ToUnicode` first. Without one, a simple font declaring `WinAnsiEncoding` or `MacRomanEncoding` is
// decoded through that table, and a Latin core font with no `/Encoding` through StandardEncoding's
// printable range. A simple font whose `/Encoding` is a dictionary is read through its `/Differences` names and
// Adobe's glyph list (`encodingDictionaryOf`, ADR-176). Anything else — a Type0 font under a CMap other than
// Identity, a symbolic font with no map, a glyph name the list does not carry — is NOT guessed: its codes still
// advance the text position, and the run reports `decoded == false`.
//
// # Containment (reflow D6)
//
// The walk reads documents written by every PDF producer there is, through pdfcpu's dereferencing.
// `readPageRuns` recovers a panic anywhere beneath it and returns it as an error for that page, so one
// malformed page costs its text and not the process.

// textRun is one text-showing operator's glyphs, as drawn.
type textRun struct {
	text    string
	decoded bool // every code became text; false means text holds only what did
	// font is the resource name the run was selected by (`F1`), and baseFont the font's /BaseFont.
	font     string
	baseFont string
	// bold and italic are the font's style (fontstyle.go): the descriptor, else the base-font name.
	bold, italic bool
	// size is the effective size in user space: the `Tf` size scaled by the text and current
	// transformation matrices, so a 10pt font under a 2× `cm` is 20.
	size float64
	// x, y is the origin of the first glyph in user space, including text rise and a `TJ` adjustment ahead of it.
	x, y float64
	// width is the run's total advance in user space, kerning and spacing included.
	width float64
	// widthSrc is the WEAKEST source among the run's glyphs — one glyph measured from nothing makes
	// the run's width `none`, because a width that is partly invented is invented.
	widthSrc widthSource
	codes    int
	// mcid is the marked-content id the run was drawn under — the innermost enclosing sequence that
	// carries one — or -1, including inside an `/Artifact` sequence. It is how a structure tree's
	// element is matched to the text it tags (P08.S04 reads LibreOffice's tree as truth through it).
	mcid int
	// span is the byte range of the run's show operator and its own operands, in the stream it was
	// drawn from — what a commit brackets in marked content (P08.S06a). inForm says that stream was a
	// form XObject's, not the page's: bracketing the page stream there would describe the `Do`.
	span   opSpan
	inForm bool
	// stm is the OBJECT NUMBER of the content stream the run's marked-content sequence was OPENED in,
	// or 0 for the page's own. `inForm` says only *that* the glyphs were drawn inside a form; this
	// says which stream owns the SEQUENCE, which is the difference between "an MCID somewhere on this
	// page" and the one a `/Stm` names.
	//
	// **Opened-in, not drawn-in**, because `/Stm` is *"the content stream containing the marked-content
	// sequence"* (Table 324) and a `BDC` on the page can bracket a `Do` — see `currentStm`.
	//
	// **Two forms drawn on one sheet both carry an MCID 0**, and that is the ordinary shape of an
	// n-up, not a pathology — so without this the two are indistinguishable and a reader keying on
	// `(page, mcid)` hands both texts to both elements. Measured before this field existed: 31 of 61
	// elements came back with two pages' text concatenated (P02.S08).
	//
	// It is 0 rather than -1 for a stream that is not an indirect object, because `/Stm` "shall be an
	// indirect reference" (ISO 32000-1 Table 324) and so can never name one: unnameable and
	// page's-own are the same answer to the only question asked of this field.
	stm int
	// artifact is whether the run was drawn inside an `/Artifact` sequence — content the document
	// itself says is not content, a watermark or a running header. Grouping skips it, so an artifact
	// is never proposed as a paragraph (P08.S06a's watermark finding).
	artifact bool
	// art is the `/Artifact` sequence the run was drawn in — its index into `pageRuns.artifacts`, plus one — and 0
	// for a run in none, or read by a reader that keeps no drawings (`readPageDrawings`, ADR-125).
	art int
	// seq is the run's place in the page's draw order, 1-based and shared with the shapes and images (`runWalker.draws`):
	// a later opaque mark covers an earlier one. layerOff says optional content that is OFF in the default configuration
	// holds it (`ocState`); translucent that a `gs` set a state dictionary before it (alpha, blend, a soft mask).
	seq                   int
	layerOff, translucent bool
	// replaced is whether the run was drawn inside a sequence carrying replacement text (`mcFrame.replaced`):
	// readers report that text instead of these glyphs, so rewriting the glyphs alone leaves the old words readable.
	replaced bool
	// propsWithoutMCID is whether the run was drawn inside a sequence opened with a property list and no MCID — an
	// optional-content membership (`/OC /oc1 BDC`), a `/Span <</Lang (fr)>>` — at any depth (`mcFrame.props`). A carry to
	// another page re-opens only the sequence carrying the run's MCID, so it would draw the run outside that list: a
	// hidden layer drawn unconditionally, a language lost (P07 phase-close review).
	propsWithoutMCID bool
	// reversed is whether the run was drawn inside a `ReversedChars` sequence (`mcFrame.reversed`): its show string
	// holds the characters in the reverse of reading order, so text and glyphs here are in the order they are SET,
	// left to right, and a reader of the words turns them round (`mapText`).
	reversed bool
	// rotated is whether the run's baseline is not upright left-to-right in user space — turned, vertical or
	// mirrored (`baselineTurns`). Grouping measures lines as horizontal baselines, so it reports a page
	// carrying one rather than reading it as upright (`/pending 503`).
	rotated bool
	// vertical is whether the run's font writes vertically (Identity-V, `runFont.vertical`). Its matrix is upright,
	// so `rotated` is false, while its `x`, `width` and line membership were measured along a baseline the glyphs
	// do not advance on. Set for every reader (`face` is kept only with the glyphs), so grouping can report a page
	// carrying one (`/pending 795` W5).
	vertical bool
	// glyphs are the run's glyphs in order, and kernAfter a `TJ` adjustment after the last of them, in user
	// space — kept only when the walker is asked (`readPageGlyphRuns`, `PLAN-text-reflow.md` P06.S01): reflow
	// needs each glyph's code and advance, and no other reader does. `Σ(kern + advance) + kernAfter == width`.
	glyphs    []runGlyph
	kernAfter float64
	// lead is a `TJ` adjustment ahead of the first glyph, in user space, kept with the glyphs: `x` is past it and
	// `state.tm` is not, so `x - lead` is where the operator's text matrix stood — what a re-set line is placed from.
	lead float64
	// face is the font the run was drawn in, kept with the glyphs so reflow can ask it what it can draw (`codesFor`).
	face *runFont
	// state is the text state the run was shown under — kept with the glyphs, for reflow to re-emit text where the run
	// was and to restore what it leaves behind (P06.S04).
	state runTextState
	// math is set only on the synthetic run the export reader makes of a formula — the maths carve-out's (mathregion.go,
	// PLAN-pdf-maths P02.S01) or the shape-drawn maths stage's after them (grouping.go, P05.S01): 1-based and unique
	// on the page, the carve-out's first (its index among `pageLayout.formulas`, which holds only those), then the stage's
	// numbered on past them, so a shape-drawn formula's index is not one into `formulas`; 0 for every other run. display says the
	// formula stands alone on its band, and mathBox is the region's box in user space (kept for the crop, P02.S02b).
	math    int
	display bool
	mathBox [4]float64
	// mathGap is the widest gap across the formula that nothing of it stands over: one as wide as a column's says the
	// region was read across two cells (opentable.go).
	mathGap float64
	// vector says the formula is drawn as shapes, not glyphs: the shape-drawn maths stage's run (grouping.go, D11).
	vector bool
	// mathTree, mathParse and mathParseTime are the parser's reading of the formula (P03.S01), under
	// ExportOptions.Formulas only.
	mathTree        *mathml.Node
	mathParse       string
	mathParseTime   time.Duration
	mathParseGlyphs int
}

// runTextState is the text state at a show operator: the text and line matrices as the operator began (text space,
// before the CTM), the `Tf` size, character and word spacing, horizontal scaling, rise, and the scale from text space
// to user space along the baseline.
type runTextState struct {
	tm, tlm runMatrix
	ctm     runMatrix // the CTM the run was drawn under: text space reaches user space through tm·ctm (P07.S02)
	// fill, stroke, extGState and clip are the graphics state the run was drawn in (`runGState`), for a paragraph set on
	// another page (P07.S05).
	fill, stroke   string
	extGState      bool
	clip           [4]float64
	tfSize, tc, tw float64
	th, ts, scale  float64
	tr             int // the text rendering mode: 3 draws nothing, 7 only clips
}

// runGlyph is one glyph of a run, as the show operator drew it.
type runGlyph struct {
	code    []byte // the character code's bytes, as the operand carried them
	text    string // what the code decodes to; "" with decoded false when it decodes to nothing
	decoded bool
	// fontWidth is the font's own advance for the code, in glyph space (thousandths of an em), and widthSrc
	// where it came from. A `none` source carries fontWidth 0 and says so — law 2: never 0 read as known.
	fontWidth float64
	widthSrc  widthSource
	// kern is the `TJ` adjustment immediately before this glyph, and advance the glyph's own advance —
	// character and word spacing and horizontal scaling included — both in user space.
	kern, advance float64
	// wordBefore says the kern ahead of this glyph parts two words (`separatesWords`), and the run's text carries a
	// space there that no glyph draws. A glyph's own text never holds it: reflow re-sets glyphs by their codes.
	wordBefore bool
}

// endsInSpace and startsWithSpace ask whether a word boundary is already written — a space glyph drawn beside the gap.
func endsInSpace(b []byte) bool {
	r, _ := utf8.DecodeLastRune(b)
	return unicode.IsSpace(r)
}

func startsWithSpace(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsSpace(r)
}

// baselineTurns reports whether text drawn under m runs anywhere but rightward along +x: the text-space x
// axis mapped to user space points more than a degree away. A skew (`c`) leaves the baseline flat and is
// not a turn; a page's `/Rotate` is not in the content matrix and turns every line alike, which grouping
// in unrotated space reads consistently.
func baselineTurns(m runMatrix) bool {
	return math.Abs(math.Atan2(m[1], m[0])) > math.Pi/180
}

// reversedCharsTag is the marked-content tag for show strings set in the reverse of reading order.
const reversedCharsTag = "ReversedChars"

// layerOff is whether the mark being drawn is in optional content that is OFF.
func (w *runWalker) layerOff() bool {
	n := len(w.mcStack)
	return n > 0 && w.mcStack[n-1].off
}

// ocOff is whether o — an `/OC` value — names content that is OFF; the layer state is read on first use.
func (w *runWalker) ocOff(o types.Object) bool {
	if o == nil {
		return false
	}
	if w.layers == nil {
		w.layers = newOcState(w.xt)
	}
	return w.layers.objectOff(o)
}

// propertyOff is whether the named property list of res is an OFF layer (`/OC /name BDC`).
func (w *runWalker) propertyOff(name string, res types.Dict) bool {
	if res == nil {
		return false
	}
	props, err := w.xt.DereferenceDict(res["Properties"])
	if err != nil || props == nil {
		return false
	}
	return w.ocOff(props[name])
}

// inReversedChars reports whether a `ReversedChars` sequence is open.
func (w *runWalker) inReversedChars() bool {
	n := len(w.mcStack)
	return n > 0 && w.mcStack[n-1].reversed
}

// inReplacement reports whether a sequence carrying replacement text is open at this point of the walk.
func (w *runWalker) inReplacement() bool {
	n := len(w.mcStack)
	return n > 0 && w.mcStack[n-1].replaced
}

// inPropsWithoutMCID reports whether a sequence opened with a property list and no MCID is open at this point of the walk.
func (w *runWalker) inPropsWithoutMCID() bool {
	n := len(w.mcStack)
	return n > 0 && w.mcStack[n-1].props
}

// inArtifact reports whether an `/Artifact` sequence is open at this point of the walk.
func (w *runWalker) inArtifact() bool {
	n := len(w.mcStack)
	return n > 0 && w.mcStack[n-1].artifact
}

// pageRuns is a page read as text.
type pageRuns struct {
	runs []textRun
	// noText is true when the page draws no glyph at all, directly or through a form XObject — an
	// image-only or blank page. Said structurally, so a scan is not left to be inferred from an empty
	// slice; a reader failure is an error, never this. A show operator with an empty string draws
	// nothing and counts as nothing: counting operators instead was a distinction no caller reads.
	noText bool
	// marks are the page's non-text marks, boxed — kept only by reflow's reader (`PLAN-text-reflow.md` P07.S01).
	marks []pageMark
	// shapes are the pieces of every painted path, kept by the page map's reader (ADR-088) and the readers that set
	// `keepShapes` beside it (the table and export layouts).
	shapes []pageShape
	// images are the images the page draws, kept with the shapes (ADR-122).
	images []drawnImage
	// paths are the painted paths the page draws and artifacts its `/Artifact` sequences, kept — with the images —
	// only by the region reader (`readPageDrawings`, ADR-125).
	paths     []drawnPath
	artifacts []artifactSeq
	// pathsOver says the page paints more than `maxPagePaths` paths and paths holds none: the region reader refuses
	// (`readPageDrawings`, `ErrTooManyPaths`), the export counts the page's shape stage unchecked.
	pathsOver bool
	// formsUnread counts the form XObjects the walk met and did not read without refusing the page: one that draws
	// itself, and one whose content does not decode (`drawForm`). What they draw is in no list here.
	formsUnread int
	// sequences are the page's marked-content sequences that carry an MCID, in the order they open —
	// those inside the forms it draws included — so a writer can find an element's content whether or
	// not it is text (P09.S03).
	sequences []markedSeq
}

// maxFormDepth bounds form XObject recursion. A form may draw itself; the specification forbids it and
// documents do it anyway.
const maxFormDepth = 12

// readPageRuns reads one page's positioned runs. The caller resolves the page (`pageAt`), so a loop over the
// pages walks the page tree once rather than once per page (/pending 756).
//
// shared is the budget a LOOP over pages passes, made once for the pages it reads (`newFormWalkBudget(pages)`) —
// `/pending 715`. Without it the page gets a budget of its own, which is right for one page and wrong for a loop:
// N pages that each stay just under a page's budget cost N budgets (measured: 64 pages sharing one fan-out form,
// 9.4 s, ~0.14 s a page for ~100 bytes of file a page), where the budget's own rule is one per document with an
// allowance per page. `TestEveryPageLoopSharesOneWalkBudget` holds every loop to it.
func readPageRuns(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageRuns, error) {
	return readPageRunsKeeping(ctx, pg, false, pageBudget(shared))
}

// pageBudget is the shared budget when a loop passed one, else a budget for this page alone.
func pageBudget(shared []*formWalkBudget) *formWalkBudget {
	if len(shared) > 0 && shared[0] != nil {
		return shared[0]
	}
	return newFormWalkBudget(1)
}

// readPageGlyphRuns is readPageRuns with each run's glyphs kept (`textRun.glyphs`), and the page's non-text marks
// (`pageRuns.marks`) — reflow's reader.
func readPageGlyphRuns(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageRuns, error) {
	return readPageRunsKeeping(ctx, pg, true, pageBudget(shared))
}

func readPageRunsKeeping(ctx *model.Context, pg pdfread.Page, keep bool, budget *formWalkBudget) (pageRuns, error) {
	return readPageRunsWith(ctx, pg, keep, false, budget)
}

// readPageShapes is readPageGlyphRuns with every painted path's pieces kept as well (`pageRuns.shapes`) — the page
// map's reader (ADR-088). shared is a loop's one budget, as `readPageRuns` takes it: the proposer asks this reader for
// every page of a document (ADR-121).
func readPageShapes(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageRuns, error) {
	return readPageRunsWith(ctx, pg, true, true, pageBudget(shared))
}

// readPageDrawings is readPageRuns with every painted path kept whole — its box, the span from its first
// construction operator through the operator that paints it, and what is open around it (`pageRuns.paths`) — with
// the images the page draws (`pageRuns.images`) and its `/Artifact` sequences (`pageRuns.artifacts`): the reader
// of what a region of a page holds (ADR-125). It keeps no glyphs, no marks and none of the page map's pieces
// (`keepShapes`, ADR-088).
func readPageDrawings(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageRuns, error) {
	pr, err := readPageRunsAs(ctx, pg, false, false, true, pageBudget(shared))
	if err == nil && pr.pathsOver {
		return pageRuns{}, fmt.Errorf("pdfops: page %d could not be read: %w", pg.Nr, ErrTooManyPaths)
	}
	return pr, err
}

// readPageExportShapes is readPageShapes with every painted path also kept whole, in the SAME walk: the export's reader
// (PLAN-pdf-maths P05.S01). The carve-out reads the pieces and the shape-drawn maths stage the paths, and each piece
// names its path (`pageShape.path`), so a rule the carve-out took is never read again as maths drawn as shapes. One
// walk, because a second charges every form twice against the export's one budget and a span is no key (a form drawn
// twice repeats it).
func readPageExportShapes(ctx *model.Context, pg pdfread.Page, shared ...*formWalkBudget) (pageRuns, error) {
	return readPageRunsAs(ctx, pg, true, true, true, pageBudget(shared))
}

// keptPath runs keep, which may append to w.paths, and answers the index of the path it kept, or -1.
func (w *runWalker) keptPath(keep func()) int {
	n := len(w.paths)
	keep()
	if len(w.paths) > n {
		return len(w.paths) - 1
	}
	return -1
}

func readPageRunsWith(ctx *model.Context, pg pdfread.Page, keep, shapes bool, budget *formWalkBudget) (pageRuns, error) {
	return readPageRunsAs(ctx, pg, keep, shapes, false, budget)
}

func readPageRunsAs(ctx *model.Context, pg pdfread.Page, keep, shapes, drawings bool, budget *formWalkBudget) (pageRuns, error) {
	pageNr := pg.Nr
	return containRunRead(pageNr, func() (pageRuns, error) {
		d, attrs, err := pg.Dict, pg.Attrs, pg.Err
		if err != nil || d == nil {
			return pageRuns{}, fmt.Errorf("pdfops: page %d does not resolve: %w", pageNr, err)
		}
		content, cerr := pdfread.PageContent(ctx, d, pageNr)
		if cerr != nil && cerr != model.ErrNoContent {
			return pageRuns{}, cerr
		}
		var res types.Dict
		if attrs != nil {
			res = attrs.Resources
		}
		w := newRunWalker(ctx.XRefTable)
		budget.nextPage()
		w.budget = budget
		w.keepGlyphs, w.keepMarks = keep, keep
		w.keepShapes = shapes
		w.keepDrawings = drawings
		w.walk(content, res, newRunGState(), 0, map[int]bool{})
		// Runs from a walk that stopped are the runs of part of the page: every caller would read the rest
		// as absent, so the page is an error (`formWalkBudget`).
		if err := w.budget.err(); err != nil {
			return pageRuns{}, fmt.Errorf("pdfops: page %d could not be read as text: %w", pageNr, err)
		}
		if w.imageCount > maxPageImages {
			return pageRuns{}, fmt.Errorf("pdfops: page %d could not be read: %w", pageNr, tooManyImages(w.imageCount))
		}
		pr := pageRuns{runs: w.runs, noText: len(w.runs) == 0, sequences: w.seqs, marks: w.marks, shapes: w.shapes, images: w.images,
			paths: w.paths, artifacts: w.arts, formsUnread: w.formsUnread}
		if w.pathCount > maxPagePaths {
			// A list that stopped at the cap would describe part of the page: none is handed on.
			for i := range pr.shapes {
				pr.shapes[i].path = -1
			}
			pr.paths, pr.pathsOver = nil, true
		}
		return pr, nil
	})
}

// containRunRead runs read and turns a panic into an error for the page — reflow D6's containment,
// kept separate from the walk so its firing can be driven directly.
func containRunRead(pageNr int, read func() (pageRuns, error)) (pr pageRuns, err error) {
	defer func() {
		if r := recover(); r != nil {
			pr, err = pageRuns{}, fmt.Errorf("pdfops: page %d could not be read as text — the reader failed on this document: %v", pageNr, r)
		}
	}()
	return read()
}

// runMatrix is a PDF transformation matrix [a b c d e f].
type runMatrix [6]float64

var runIdentity = runMatrix{1, 0, 0, 1, 0, 0}

// mul returns m followed by n — PDF's row-vector order, so `cm` is `M.mul(CTM)`.
func (m runMatrix) mul(n runMatrix) runMatrix {
	return runMatrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

func (m runMatrix) apply(x, y float64) (float64, float64) {
	return x*m[0] + y*m[2] + m[4], x*m[1] + y*m[3] + m[5]
}

func runTranslate(tx, ty float64) runMatrix { return runMatrix{1, 0, 0, 1, tx, ty} }

// runGState is the graphics state a text run reads. Text state is part of the graphics state: `q`
// saves it, `Q` restores it, and `BT`/`ET` do not reset it — measured against veraPDF at P07.S04, and
// visible in nib's own Markdown output, which selects a font in one text object and draws in the next.
type runGState struct {
	ctm      runMatrix
	fontName string
	font     *runFont
	size     float64
	tc, tw   float64
	th       float64 // Tz / 100
	tl, ts   float64
	tr       int     // `Tr`, the text rendering mode
	lw       float64 // `w`, the line width a stroke is drawn at — read only for a mark's box (P07.S01)
	// fill and stroke are the operators that set the current colours, re-emittable anywhere — when the colour is in a
	// DEVICE space; "" when it is not (a colour space, a pattern), which a paragraph moved to another page cannot carry.
	// fillSpace and strokeSpace are the device space in force for `sc`, or "" (P07.S05).
	fill, stroke           string
	fillSpace, strokeSpace string
	// extGState is whether a `gs` has applied a graphics state dictionary — alpha, blend, a soft mask — none of which is
	// carried to another page.
	extGState bool
	// clip is the box the clipping path is known to lie within, in user space: every `W` path's box intersected.
	clip [4]float64
	// qDepth is how many `q` are open — a form's walk starts at its caller's count — and place the last `cm` at this
	// level since its `q` (its operands through the operator), {-1, -1} for none: what an image's address names
	// (`drawnImage.place`, PLAN-image-edit D1/D2). An unmatched `Q` changes neither.
	qDepth int
	place  opSpan
	// placeM is the matrix place's `cm` set (identity with no place): with the CTM at the image it gives what was in
	// force before the `cm` — the outer matrix a move keeps (PLAN-image-edit P02.S01).
	placeM runMatrix
	// clipRough says a clip in force is not what clip's box says it is: a path that is not one rectangle drawn
	// straight, or text set to clip (`Tr` 4-7). Read only under keepDrawings, where a path's shape is kept.
	clipRough bool
	// ownClip is the path of the LAST clip set at this level when it is one `re` alone ended by `W n` (or `W* n`), from
	// its first operand through the `n`, else {-1, -1}; ownClipPrev and ownClipPrevRough are the clip as it stood
	// before it. A picture whose clip is exactly its own box moves with that clip (/pending 977, ADR-256). Read only under
	// keepDrawings, where a path's operators are counted.
	ownClip          opSpan
	ownClipPrev      [4]float64
	ownClipPrevRough bool
	// fillPattern and strokePattern say the current fill or stroke colour is a pattern (`scn`/`SCN` naming one): what
	// the path paints is the pattern's, laid in the pattern's own space, so moving the path slides it over a pattern
	// that stays put (PLAN-image-edit P03.S03). Read only under keepDrawings.
	fillPattern, strokePattern bool
}

// setPattern records whether the fill (fill) or stroke colour just set is a pattern.
func (g *runGState) setPattern(fill, pattern bool) {
	if fill {
		g.fillPattern = pattern
	} else {
		g.strokePattern = pattern
	}
}

// isFillColourOp says a colour operator sets the fill colour (lower case: `g rg k cs sc scn`), not the stroke colour.
func isFillColourOp(op []byte) bool { return len(op) > 0 && op[0] >= 'a' && op[0] <= 'z' }

func newRunGState() runGState {
	inf := math.Inf(1)
	return runGState{ctm: runIdentity, th: 1, lw: 1, fill: "0 g", stroke: "0 G", fillSpace: "DeviceGray", strokeSpace: "DeviceGray",
		clip: [4]float64{-inf, -inf, inf, inf}, place: opSpan{-1, -1}, placeM: runIdentity, ownClip: opSpan{-1, -1}}
}

// runFont is what the walk needs from a font dictionary.
type runFont struct {
	baseFont string
	// bold and italic are read once per font object (fontstyle.go, PLAN-import-export D18).
	bold, italic bool
	twoByte      bool // Identity-H or Identity-V: codes are two bytes and CID == code
	// vertical is Identity-V: glyphs advance DOWN the page, and a reader measuring them along the baseline is wrong.
	vertical bool
	// splittable is false for a Type0 font under a CMap this reader does not parse: its code lengths
	// are unknown, so neither its text nor its widths can be read without guessing.
	splittable bool
	widths     fontWidths
	toUni      map[string]string
	simple     func(byte) (rune, bool)
	// diffs and diffBase read a simple font whose /Encoding is a DICTIONARY (ADR-176): the /Differences names as text,
	// and the base a code outside them falls to. Held apart from `simple`, which says "a named encoding or a standard
	// font's own" and gates `coreTop` — a renamed font must not be boxed to Adobe's table (ADR-139).
	diffs    map[byte]string // "" is a renamed code whose name the glyph list cannot read
	diffBase func(byte) (rune, bool)
	// misnamed is the text of each code of a font whose glyph names, and so its /ToUnicode, are known to be wrong
	// (`misnamedGlyphs`, ADR-264): asked before either. "" is a glyph with no character, which is unread.
	misnamed map[byte]string
	// drawing is textFor inverted — text to the codes that draw it — built on first use by `codesFor`.
	drawing map[string][][]byte
	// ink is where the font's embedded program can be read for how far its glyphs reach (fontink.go), or nil. Read
	// only when a reader asks, and once.
	ink *inkSource
	// coreTop is the top of Adobe's box for an unembedded standard text font, in ems, or 0 (fontinkcore.go): set
	// only where a code in 0x20–0x7E is known to draw its ASCII glyph.
	coreTop float64
}

// codesFor answers which codes of this font draw text — `PLAN-text-reflow.md` P06.S02, D8's trigger. It is `textFor`
// run backwards over every code the font can express (the ToUnicode keys; every byte, for a simple font), so it can
// never disagree with what the reader decodes: one rule, one door (law 4). Nil means the font draws no such text —
// ABSENT, and reflow falls back naming it. More than one code is returned as more than one: two codes drawing the same
// character is a fact about the font, and choosing between them is the caller's, never guessed here.
//
// A font this reader cannot split (a Type0 under a CMap it does not parse) draws nothing it can vouch for — `textFor`
// refuses every code of one, so its inverse is empty.
func (f *runFont) codesFor(text string) [][]byte {
	if f == nil {
		return nil
	}
	if f.drawing == nil {
		f.drawing = map[string][][]byte{}
		add := func(code []byte) {
			if t, ok := f.textFor(code); ok && t != "" {
				f.drawing[t] = append(f.drawing[t], code)
			}
		}
		keys := make([]string, 0, len(f.toUni))
		for k := range f.toUni {
			keys = append(keys, k)
		}
		// Codes come back in code order, so the answer is a property of the font, not of map order.
		sort.Strings(keys)
		// A code is as long as `splitCodes` cuts it; a ToUnicode key of another length is never drawn.
		want := 1
		if f.twoByte {
			want = 2
		}
		for _, k := range keys {
			if len(k) == want {
				add([]byte(k))
			}
		}
		if !f.twoByte {
			for b := 0; b < 256; b++ {
				if _, mapped := f.toUni[string([]byte{byte(b)})]; !mapped {
					add([]byte{byte(b)})
				}
			}
		}
	}
	return f.drawing[text]
}

func loadRunFont(xt *model.XRefTable, obj types.Object, shared ...*formWalkBudget) *runFont {
	d, err := xt.DereferenceDict(obj)
	if err != nil || d == nil {
		return nil
	}
	f := &runFont{widths: readFontWidths(xt, d, shared...), splittable: true, ink: inkSourceFor(xt, d)}
	if bf := d.NameEntry("BaseFont"); bf != nil {
		f.baseFont = *bf
	}
	f.bold, f.italic = fontStyle(xt, d)
	if st := d.NameEntry("Subtype"); st != nil && *st == "Type0" {
		if enc := d.NameEntry("Encoding"); enc != nil && (*enc == "Identity-H" || *enc == "Identity-V") {
			f.twoByte = true
			f.vertical = *enc == "Identity-V"
		} else {
			f.splittable = false
		}
	}
	if tu, ok := d["ToUnicode"]; ok {
		if sd, _, serr := xt.DereferenceStreamDict(tu); serr == nil && sd != nil {
			if body := streamContent(sd); body != nil {
				f.toUni = fontcode.TextMap(body)
			}
		}
	}
	if !f.twoByte && f.splittable {
		f.misnamed = misnamedGlyphs(xt, d, f.baseFont, pageBudget(shared))
		f.simple = simpleDecoderFor(d)
		if f.simple != nil { // a named encoding, or a standard font's own: never `/Differences`
			f.coreTop, _ = coreFontTop(xt, d)
		} else {
			f.diffs, f.diffBase = encodingDictionaryOf(xt, d)
			if f.diffBase == nil { // no base the font names: the program's own encoding is the base (fontbuiltin.go)
				f.diffs, f.diffBase = withBuiltinEncoding(xt, d, f.diffs, pageBudget(shared))
			}
		}
	}
	return f
}

// textFor decodes one code, or reports that the document gives no way to.
func (f *runFont) textFor(code []byte) (string, bool) {
	if f == nil || !f.splittable {
		return "", false
	}
	if len(code) == 1 {
		if s, wrong := f.misnamed[code[0]]; wrong {
			return s, s != ""
		}
	}
	if s, ok := f.toUni[string(code)]; ok {
		return s, true
	}
	if len(code) == 1 {
		if s, renamed := f.diffs[code[0]]; renamed {
			return s, s != "" // renamed to a glyph the list cannot read: no text, and never the base's character
		}
		if f.diffBase != nil {
			if r, ok := f.diffBase(code[0]); ok {
				return string(r), true
			}
		}
		if f.simple != nil {
			if r, ok := f.simple(code[0]); ok {
				return string(r), true
			}
		}
	}
	return "", false
}

// simpleDecoderFor returns the byte decoder a simple font's /Encoding names, or nil where reading its
// text would be a guess.
func simpleDecoderFor(d types.Dict) func(byte) (rune, bool) {
	// Presence and kind, not `NameEntry`: it returns nil for an absent key AND for a `/Differences`
	// dictionary, and the first cut took the second for the first — decoding a font whose glyphs were
	// renamed as though they were StandardEncoding's (found at P08.S06c).
	encObj, hasEnc := d["Encoding"]
	if !hasEnc {
		if bf := d.NameEntry("BaseFont"); bf != nil && font.IsCoreFont(*bf) && *bf != "Symbol" && *bf != "ZapfDingbats" {
			return decodeStandardPrintable
		}
		return nil
	}
	encName, isName := encObj.(types.Name)
	if !isName {
		return nil
	}
	switch encName.Value() {
	case "WinAnsiEncoding":
		return charmapByteDecoder(charmap.Windows1252)
	case "MacRomanEncoding":
		return charmapByteDecoder(charmap.Macintosh)
	case "StandardEncoding":
		return decodeStandardPrintable
	}
	return nil
}

func charmapByteDecoder(cm *charmap.Charmap) func(byte) (rune, bool) {
	return func(b byte) (rune, bool) {
		r := cm.DecodeByte(b)
		if r == '�' || r < 0x20 || (r >= 0x7F && r < 0xA0) {
			return 0, false
		}
		return r, true
	}
}

// decodeStandardPrintable reads StandardEncoding's printable ASCII range, where it differs from ASCII
// only at the two quotes. Codes above it name glyphs this reader does not carry a table for.
func decodeStandardPrintable(b byte) (rune, bool) {
	switch {
	case b == 0x27:
		return '’', true
	case b == 0x60:
		return '‘', true
	case b >= 0x20 && b <= 0x7E:
		return rune(b), true
	}
	return 0, false
}

// runWalker accumulates runs across a page and the forms it draws.
type runWalker struct {
	xt *model.XRefTable
	// keepGlyphs asks `show` to record each run's glyphs (P06.S01). Off for every reader but reflow's.
	keepGlyphs bool
	// keepMarks asks the walk to record every non-text mark with its box (`pageMark`, P07.S01). Off for every reader but
	// reflow's.
	keepMarks bool
	marks     []pageMark
	// keepShapes asks the walk to record each PIECE of a painted path on its own — a rectangle, a straight segment
	// (`pageShape`) — where keepMarks keeps one box for the whole path. A table ruled by one path of forty segments is
	// one mark and forty shapes. The page map's reader, and only it (ADR-088).
	keepShapes bool
	shapes     []pageShape
	// images are the images drawn, kept with the shapes (`drawnImage`, ADR-122) and with the drawings; imageCount
	// counts every one met, kept or not, so a page past `maxPageImages` refuses with its count.
	images     []drawnImage
	imageCount int
	// formsUnread is `pageRuns.formsUnread`.
	formsUnread int
	// keepDrawings asks the walk to record every painted path WHOLE (`drawnPath`), every image, and every
	// `/Artifact` sequence with how many pieces it holds (`artifactSeq`) — what a region of the page can be
	// tagged from (ADR-125). Set by the region reader (`readPageDrawings`) and the export's (`readPageExportShapes`,
	// ADR-234), whose shape-drawn maths stage reads the paths.
	keepDrawings bool
	paths        []drawnPath
	// pathCount counts every painted path met under keepDrawings, kept or not: past `maxPagePaths` a path is counted
	// and not kept (`keepPath`), as an image is past `maxPageImages`.
	pathCount int
	arts      []artifactSeq
	// fonts holds every font the walk has loaded, keyed by its object number when the resource names an
	// indirect font and by the dictionary's identity when it is a direct one (`/pending 723`): a direct
	// font reloaded at every `Tf` re-parsed its `/ToUnicode` each time, 17.7 s for 14.4 KB of content.
	// Identity, never the resource NAME, because a form's own `/Resources` may bind `/F1` to another
	// font. `internal/uacheck`'s `glyphFontFor` keys its cache the same way.
	fonts map[any]*runFont
	// fontLoads counts `loadRunFont` calls — the observable the cache is measured by.
	fontLoads int
	runs      []textRun
	// draws counts the marks drawn so far — runs, painted pieces, images — so each carries its place in draw order.
	draws int
	// layers is resolved on first use (`layerOff`).
	layers *ocState
	// mcStack is the marked-content sequences open at this point of the walk, innermost last. Shared
	// across a page and the forms it draws, because a `BDC` around a `Do` tags what the form draws.
	// Pushed only through `push`, which carries what the questions asked per show need, so none of them
	// scans the stack (`/pending 664`: N nested sequences and N shows had cost N² — 80k of each, 8.2 s).
	mcStack []mcFrame
	// seqs are the MCID-carrying sequences seen so far; seqOpen parallels mcStack with each open
	// sequence's index into seqs, or -1 for one that carries no MCID.
	seqs    []markedSeq
	seqOpen []int
	// stm is the object number of the stream currently being walked, 0 for the page's own. `drawForm`
	// saves and restores it around its recursion exactly as it does `visiting`, so it is always the
	// stream the token under the cursor came from rather than the one the walk started in.
	stm int
	// budget bounds the forms the walk enters (`formWalkBudget`); past it the page is an error.
	budget *formWalkBudget
}

// mcFrame is one open marked-content sequence, with the answers about the stack at and below it.
type mcFrame struct {
	v int // the sequence's MCID, -1 for one with none, or mcArtifact
	// force is the index of the innermost frame at or below this one whose v is not -1 — the frame that
	// decides the MCID and stream in force — or -1.
	force int
	// artifact is whether this frame or any below it is an `/Artifact` sequence.
	artifact bool
	// seqAt is the index of the innermost frame at or below this one that opened an entry in `seqs`, or
	// -1; the frame below seqAt holds the next one out.
	seqAt int
	// replaced is whether this frame or any below it carries replacement text — `/ActualText`, `/Alt` or `/E` in
	// its property list, written inline or named in `/Properties` — which readers report INSTEAD of the glyphs.
	replaced bool
	// props is whether this frame or any below it is a `BDC` whose property list carries no MCID (and is not an
	// `/Artifact`'s): content a carry would take out of it (`textRun.propsWithoutMCID`).
	props bool
	// reversed is whether this frame or any below it is tagged `ReversedChars`: its show strings hold their characters
	// in the reverse of reading order (ISO 32000-1 §14.8.2.3.3) — how nib sets a right-to-left OCR word, ADR-097.
	reversed bool
	// art is the `/Artifact` sequence in force at this frame — its index into `runWalker.arts`, plus one — or 0;
	// opensArt says this frame is the one that opened it. Set only while drawings are kept (`openArtifact`).
	art      int
	opensArt bool
	// off is whether this frame or any below it is optional content that is OFF (`ocState`).
	off bool
}

// artifactSeq is one `/Artifact` marked-content sequence — the outermost, where one is opened inside another —
// as the region edit needs it to make the sequence content again (ADR-125): the artifact edit's inverse rewrites
// the opener and nothing else.
type artifactSeq struct {
	// opener covers the tag, any property list, and `BMC` or `BDC`; close the `EMC`, zero when the stream ended first.
	opener, close opSpan
	// inForm says the opener is in a form XObject's stream.
	inForm bool
	// pieces counts what the sequence draws: text runs, images, painted paths — and unboxed those of them this
	// reader gives no box and no span of its own, a shading and a form XObject it did not enter.
	pieces, unboxed int
	// nested says the sequence does not stand alone: it was opened under a sequence carrying an MCID, or a
	// sequence carrying an MCID or another `/Artifact` opens inside it. Rewriting its opener would then nest
	// one owner's content in another's.
	nested bool
}

// openArtifact is called once a `BMC`/`BDC` has been pushed, while drawings are kept: it carries the artifact in
// force up the stack, opens a new one for an `/Artifact` frame that is in none, and marks an artifact that does
// not stand alone.
func (w *runWalker) openArtifact(opener opSpan, inForm bool) {
	i := len(w.mcStack) - 1
	f := &w.mcStack[i]
	below, underMCID := 0, false
	if i > 0 {
		b := w.mcStack[i-1]
		below = b.art
		underMCID = b.force >= 0 && w.mcStack[b.force].v >= 0
	}
	switch {
	case below > 0:
		f.art = below
		if f.v != -1 { // an MCID, or another artifact, inside the artifact
			w.arts[below-1].nested = true
		}
	case f.v == mcArtifact:
		w.arts = append(w.arts, artifactSeq{opener: opener, inForm: inForm, nested: underMCID})
		f.art, f.opensArt = len(w.arts), true
	}
}

// artNow is the `/Artifact` sequence open here — an index into `arts`, plus one — or 0.
func (w *runWalker) artNow() int {
	if n := len(w.mcStack); n > 0 {
		return w.mcStack[n-1].art
	}
	return 0
}

// countPiece notes one more piece drawn in the artifact open here, if one is; unboxed for a piece with no box.
func (w *runWalker) countPiece(unboxed bool) int {
	a := w.artNow()
	if a > 0 {
		w.arts[a-1].pieces++
		if unboxed {
			w.arts[a-1].unboxed++
		}
	}
	return a
}

// push opens a sequence: v as `mcFrame.v`, and seq its index into `seqs` or -1. `mcStack` and `seqOpen`
// move in lockstep, so this is the only place either grows.
func (w *runWalker) push(v, seq int, replaced, props, reversed bool) {
	f := mcFrame{v: v, force: -1, seqAt: -1, replaced: replaced, props: props, reversed: reversed}
	i := len(w.mcStack)
	if i > 0 {
		below := w.mcStack[i-1]
		f.force, f.artifact, f.seqAt = below.force, below.artifact, below.seqAt
		f.replaced = f.replaced || below.replaced
		f.props = f.props || below.props
		f.reversed = f.reversed || below.reversed
		f.off = below.off
	}
	if v != -1 {
		f.force = i
	}
	if v == mcArtifact {
		f.artifact = true
	}
	if seq >= 0 {
		f.seqAt = i
	}
	w.mcStack = append(w.mcStack, f)
	w.seqOpen = append(w.seqOpen, seq)
}

// markDrawsForm records that a form XObject is drawn inside every sequence open here. Walked outward from
// the innermost and stopped at the first already marked: a sequence is marked only together with every
// sequence enclosing it, so everything further out is marked already, and each sequence is marked once.
func (w *runWalker) markDrawsForm() {
	n := len(w.mcStack)
	if n == 0 {
		return
	}
	for i := w.mcStack[n-1].seqAt; i >= 0; {
		j := w.seqOpen[i]
		if w.seqs[j].drawsForm {
			return
		}
		w.seqs[j].drawsForm = true
		if i == 0 {
			return
		}
		i = w.mcStack[i-1].seqAt
	}
}

// markedSeq is one marked-content sequence that carries an MCID: the one reading of `BDC` the tree
// writers and the run reader share, so an element's content is found by the rule its text is read by.
type markedSeq struct {
	mcid int
	// opener covers the tag, its property list and `BDC`; close covers the `EMC`, and is zero when the
	// stream ended first. Both are offsets into the stream the sequence was read from.
	opener, close opSpan
	// inForm says that stream was a form XObject's; drawsForm says a form XObject is drawn inside the
	// sequence, so its content is not all in the stream the opener is in.
	inForm, drawsForm bool
	// stm is the object number of the stream the opener was read from, or 0 for the page's own — the
	// same field `textRun.stm` carries, for the same reason.
	stm int
}

// mcArtifact marks an `/Artifact` sequence on the stack: content inside it belongs to no element,
// whatever encloses it.
const mcArtifact = -2

// currentMCID is the innermost MCID in force, or -1.
func (w *runWalker) currentMCID() int {
	n := len(w.mcStack)
	if n == 0 || w.mcStack[n-1].force < 0 {
		return -1
	}
	if v := w.mcStack[w.mcStack[n-1].force].v; v >= 0 {
		return v
	}
	return -1 // an artifact is in force
}

// currentStm is the object number of the stream the innermost in-force sequence was OPENED in, or 0
// for the page's own.
//
// **Where the sequence was opened is not where the glyphs are, and `/Stm` names the former.** ISO
// 32000-1 Table 324 calls it *"the content stream containing the marked-content sequence"*, and
// `w.mcStack` deliberately spans the form boundary — a `BDC` around a `Do` tags what the form draws
// (see `runWalker.mcStack`). So a sequence opened on the page whose glyphs land inside a form belongs
// to the PAGE's stream, and stamping a run with the stream it was drawn in would file that text under
// a stream no `/Stm` will ever name. Caught in review before it shipped; `markedSeq.stm` was already
// recording the right number and nothing was reading it.
func (w *runWalker) currentStm() int {
	n := len(w.mcStack)
	if n == 0 {
		return 0
	}
	i := w.mcStack[n-1].force
	if i < 0 || w.mcStack[i].v < 0 {
		return 0 // nothing in force, or an artifact
	}
	// `seqOpen` is pushed and popped in lockstep with `mcStack` (`push`), so the same index is the same
	// sequence; the bound is belt-and-braces against an unbalanced stream desyncing them.
	if i < len(w.seqOpen) {
		if j := w.seqOpen[i]; j >= 0 && j < len(w.seqs) {
			return w.seqs[j].stm
		}
	}
	return 0
}

// markedContentID reads `/MCID` from a `BDC` property list, written inline or named in the resources'
// `/Properties`, through `bdcMCID`.
func (w *runWalker) markedContentID(o runOperand, res types.Dict, src []byte) int {
	if o.opaque {
		return bdcMCID(w.xt, res, o.dict, src)
	}
	if _, ok := o.name(src); !ok {
		return -1
	}
	return bdcMCID(w.xt, res, []contentstream.Token{o.tok}, src)
}

// bdcMCID is the ONE reading of a `BDC` property list's `/MCID` (ADR-009, /pending 644): props are the
// operand tokens between the tag and the operator — an inline dictionary's, or the one name of an entry in
// res's `/Properties`. It answers the MCID, or -1 for none.
//
// **Three readers had three answers.** The run walker resolved a NAMED property list; `carriesMCID` and
// the claim door's coverage scan token-scanned for a literal `/MCID` operand, so a form marking its content
// through `/Span /MC0 BDC` read as carrying none — and `structureCarriedCompletely`'s condition 4 passed a
// doubly-drawn form having looked at nothing, while the claim door counted covered drawings as uncovered.
// xt and res may be nil: a named list then resolves to nothing, which is the answer for a stream read
// without its resources.
func bdcMCID(xt *model.XRefTable, res types.Dict, props []contentstream.Token, src []byte) int {
	var ops []contentstream.Token
	for _, t := range props {
		if t.Kind != contentstream.Whitespace {
			ops = append(ops, t)
		}
	}
	if len(ops) == 0 {
		return -1
	}
	// A dictionary arrives with or without its `<<` (the run walker keeps only the body); a lone name is
	// the only other shape a property list has.
	if ops[0].Kind == contentstream.DictOpen || len(ops) > 1 {
		for k := 0; k+1 < len(ops); k++ {
			if ops[k].Kind != contentstream.Operand || string(ops[k].Bytes(src)) != "/MCID" {
				continue
			}
			if v, err := strconv.Atoi(string(ops[k+1].Bytes(src))); err == nil && v >= 0 && ops[k+1].Kind == contentstream.Operand {
				return v
			}
			return -1
		}
		return -1
	}
	b := ops[0].Bytes(src)
	if len(ops) != 1 || ops[0].Kind != contentstream.Operand || len(b) < 2 || b[0] != '/' || res == nil || xt == nil {
		return -1
	}
	propsDict, err := xt.DereferenceDict(res["Properties"])
	if err != nil || propsDict == nil {
		return -1
	}
	d, derr := xt.DereferenceDict(propsDict[fontcode.Name(b[1:])])
	if derr != nil || d == nil {
		return -1
	}
	if n := d.IntEntry("MCID"); n != nil && *n >= 0 {
		return *n
	}
	return -1
}

// carriesReplacementText reports whether a `BDC` property list — inline, or named in the resources' `/Properties` —
// carries `/ActualText`, `/Alt` or `/E`: text a reader reports in place of the glyphs the sequence draws (ISO 32000-1
// §14.9.3–14.9.5). The same two spellings `markedContentID` reads, so the two answers are about one list.
func (w *runWalker) carriesReplacementText(o runOperand, res types.Dict, src []byte) bool {
	isKey := func(k string) bool { return k == "ActualText" || k == "Alt" || k == "E" }
	if o.opaque {
		// Keys and values alternate at depth 0; only a name in KEY position is a key — `/Foo /Alt` is a value.
		depth, atKey := 0, true
		for _, t := range o.dict {
			switch t.Kind {
			case contentstream.Whitespace:
				continue
			case contentstream.DictOpen, contentstream.ArrayOpen:
				depth++
				continue
			case contentstream.DictClose, contentstream.ArrayClose:
				if depth--; depth == 0 {
					atKey = true // a composite value just closed
				}
				continue
			}
			if depth != 0 {
				continue
			}
			if atKey {
				if b := t.Bytes(src); len(b) > 1 && b[0] == '/' && isKey(fontcode.Name(b[1:])) {
					return true
				}
			}
			atKey = !atKey
		}
		return false
	}
	name, ok := o.name(src)
	if !ok || res == nil {
		return false
	}
	props, err := w.xt.DereferenceDict(res["Properties"])
	if err != nil || props == nil {
		return false
	}
	d, derr := w.xt.DereferenceDict(props[name])
	if derr != nil || d == nil {
		return false
	}
	for k := range d {
		if isKey(k) {
			return true
		}
	}
	return false
}

func newRunWalker(xt *model.XRefTable) *runWalker {
	return &runWalker{xt: xt, fonts: map[any]*runFont{}, budget: newFormWalkBudget(1)}
}

// runOperand is one operand of an operator: a token, or a whole array.
type runOperand struct {
	tok    contentstream.Token
	arr    []contentstream.Token
	isArr  bool
	opaque bool // a dictionary operand, which no text operator takes
	// dict holds a dictionary operand's tokens, for the one reader that looks inside: `BDC`'s
	// property list and its `/MCID`.
	dict []contentstream.Token
	// start is where the operand begins in the stream, so a show operator's span can include its own
	// operands.
	start int
}

func (o runOperand) number(src []byte) (float64, bool) {
	if o.isArr || o.opaque || o.tok.Kind != contentstream.Operand {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(o.tok.Bytes(src)), 64)
	return v, err == nil
}

func (o runOperand) name(src []byte) (string, bool) {
	if o.isArr || o.opaque || o.tok.Kind != contentstream.Operand {
		return "", false
	}
	b := o.tok.Bytes(src)
	if len(b) < 2 || b[0] != '/' {
		return "", false
	}
	return fontcode.Name(b[1:]), true
}

func (o runOperand) str(src []byte) ([]byte, bool) {
	if o.isArr || o.opaque {
		return nil, false
	}
	if o.tok.Kind != contentstream.LiteralString && o.tok.Kind != contentstream.HexString {
		return nil, false
	}
	return fontcode.String(o.tok.Bytes(src)), true
}

// tjPiece is one element of a `TJ` array: codes to show, or a position adjustment.
type tjPiece struct {
	codes    []byte
	adjust   float64
	isAdjust bool
}

// walk reads one content stream under res and gs.
func (w *runWalker) walk(src []byte, res types.Dict, gs runGState, depth int, visiting map[int]bool) {
	var stack []runGState
	tm, tlm := runIdentity, runIdentity
	var ops []runOperand
	toks := contentstream.Tokenize(src)
	// path is the box of the path under construction, in user space; a painting operator records it and every path
	// operator that ends one (`n` included) clears it. clipping says a `W` marked it as the next clip.
	var path markBox
	clipping := false
	var pieces shapePath // the current path's pieces, kept only for the page map
	// drawn is the path under construction as the region reader keeps it (`keepDrawings`): where its first
	// construction operator's operands begin, or -1 between paths.
	drawn := drawnPath{span: opSpan{-1, -1}}
	construct := func(at int, curved bool) {
		if !w.keepDrawings {
			return
		}
		if drawn.span.start < 0 {
			if len(ops) > 0 {
				at = ops[0].start
			}
			drawn = drawnPath{span: opSpan{at, -1}, inForm: depth > 0, artifact: w.inArtifact(), marked: w.currentMCID() >= 0}
		}
		drawn.ops++
		drawn.curved = drawn.curved || curved
	}
	// A stream's sequences end with the stream: an unbalanced `EMC` inside a form cannot close the page's
	// sequence, and a form that leaves one open cannot tag what the page draws after it.
	base, seqBase := len(w.mcStack), len(w.seqOpen)
	defer func() {
		if len(w.seqOpen) > seqBase {
			w.seqOpen = w.seqOpen[:seqBase]
		}
		// Only ever SHRINK. Reslicing to `base` when the stack is already shorter reaches back into the
		// backing array and resurrects entries an `EMC` removed — which a probe found masking a popped
		// page sequence as though it had never closed.
		if len(w.mcStack) > base {
			w.mcStack = w.mcStack[:base]
		}
	}()

	last := func(n int) []runOperand {
		if len(ops) < n {
			return nil
		}
		return ops[len(ops)-n:]
	}
	numbers := func(n int) ([]float64, bool) {
		os := last(n)
		if os == nil {
			return nil, false
		}
		out := make([]float64, n)
		for i, o := range os {
			v, ok := o.number(src)
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	}
	nextLine := func() {
		tlm = runTranslate(0, -gs.tl).mul(tlm)
		tm = tlm
	}
	// showString shows the string that is the operator's last operand; arity is how many operands the
	// operator takes, so the run's span starts at the first of them and not at a stray one before.
	showString := func(arity, end int) {
		os := last(arity)
		if os == nil {
			return
		}
		if s, ok := os[arity-1].str(src); ok {
			w.show(&tm, tlm, gs, []tjPiece{{codes: s}}, opSpan{os[0].start, end}, depth > 0)
		}
	}

	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		switch tok.Kind {
		case contentstream.InlineImage:
			w.markImage(markInlineImage, gs, src, opSpan{tok.Start, tok.End}, depth > 0, 0, "")
			continue
		case contentstream.Whitespace:
			continue
		case contentstream.ArrayOpen:
			end := fontcode.MatchingClose(toks, i, contentstream.ArrayOpen, contentstream.ArrayClose)
			ops = append(ops, runOperand{arr: toks[i+1 : end], isArr: true, start: tok.Start})
			i = end
			continue
		case contentstream.DictOpen:
			end := fontcode.MatchingClose(toks, i, contentstream.DictOpen, contentstream.DictClose)
			ops = append(ops, runOperand{opaque: true, dict: toks[i+1 : end], start: tok.Start})
			i = end
			continue
		case contentstream.Operator:
		default:
			ops = append(ops, runOperand{tok: tok, start: tok.Start})
			continue
		}

		switch string(tok.Bytes(src)) {
		case "q":
			stack = append(stack, gs)
			gs.qDepth, gs.place, gs.placeM = gs.qDepth+1, opSpan{-1, -1}, runIdentity
		case "Q":
			if n := len(stack); n > 0 {
				gs, stack = stack[n-1], stack[:n-1]
			}
		case "cm":
			if v, ok := numbers(6); ok {
				gs.placeM = runMatrix{v[0], v[1], v[2], v[3], v[4], v[5]}
				gs.ctm = gs.placeM.mul(gs.ctm)
				gs.place = opSpan{last(6)[0].start, tok.End}
			}
		case "w":
			if v, ok := numbers(1); ok {
				gs.lw = v[0]
			}
		case "m", "l":
			construct(tok.Start, false)
			if v, ok := numbers(2); ok {
				path.add(gs.ctm, v...)
				if w.keepShapes {
					pieces.to(gs.ctm, v[0], v[1], string(tok.Bytes(src)) == "l")
				}
			}
		case "c":
			// A Bézier curve lies inside its control polygon's hull, so the control points bound it.
			construct(tok.Start, true)
			if v, ok := numbers(6); ok {
				path.add(gs.ctm, v...)
				pieces.curved = w.keepShapes
			}
		case "v", "y":
			construct(tok.Start, true)
			if v, ok := numbers(4); ok {
				path.add(gs.ctm, v...)
				pieces.curved = w.keepShapes
			}
		case "h":
			construct(tok.Start, false)
			if w.keepShapes {
				pieces.endSub(true)
			}
		case "re":
			construct(tok.Start, false)
			if v, ok := numbers(4); ok {
				drawn.rects++
				path.add(gs.ctm, v[0], v[1], v[0]+v[2], v[1], v[0], v[1]+v[3], v[0]+v[2], v[1]+v[3])
				if w.keepShapes {
					pieces.rect(gs.ctm, v[0], v[1], v[2], v[3])
				}
			}
		case "S", "s", "B", "B*", "b", "b*":
			gs.clipRough = gs.clipRough || (clipping && !straightRect(drawn, gs.ctm))
			op := string(tok.Bytes(src))
			kept := w.keptPath(func() { w.keepPath(&drawn, src, path, gs, true, op != "S" && op != "s", tok.End) })
			w.markPath(path, gs, true)
			if w.keepShapes {
				w.keepPieces(&pieces, gs, true, op != "S" && op != "s", op == "s" || op == "b" || op == "b*", kept)
			}
			gs.clip, clipping = clipTo(gs.clip, path, clipping)
			path = markBox{}
		case "f", "F", "f*":
			gs.clipRough = gs.clipRough || (clipping && !straightRect(drawn, gs.ctm))
			kept := w.keptPath(func() { w.keepPath(&drawn, src, path, gs, false, true, tok.End) })
			w.markPath(path, gs, false)
			if w.keepShapes {
				w.keepPieces(&pieces, gs, false, true, false, kept)
			}
			gs.clip, clipping = clipTo(gs.clip, path, clipping)
			path = markBox{}
		case "n":
			// Any later clip at this level stands between this one and a picture, which ownClipAround's bytes refuse, so
			// nothing else resets it; the exact shape of the path is ownClipAround's to judge too.
			if clipping && w.keepDrawings && drawn.rects == 1 && drawn.span.start >= 0 {
				gs.ownClip, gs.ownClipPrev, gs.ownClipPrevRough = opSpan{drawn.span.start, tok.End}, gs.clip, gs.clipRough
			}
			gs.clipRough = gs.clipRough || (clipping && !straightRect(drawn, gs.ctm))
			gs.clip, clipping = clipTo(gs.clip, path, clipping)
			path = markBox{}
			pieces = shapePath{}
			drawn = drawnPath{span: opSpan{-1, -1}} // a clipping path is not painted: there is nothing to take
		case "W", "W*":
			construct(tok.Start, false)
			clipping = true
			drawn.clips = true
		case "gs":
			gs.extGState = true
			// A soft mask hides part of what follows as a clip does, and has no box the walk keeps: a picture drawn
			// under one is marked as under a rough clip, so it is not listed movable (P02 phase close, W11).
			if os := last(1); os != nil {
				if name, ok := os[0].name(src); ok && w.softMasked(res, name) {
					gs.clipRough = true
				}
			}
		case "g", "rg", "k", "G", "RG", "K":
			if w.keepDrawings {
				gs.setPattern(isFillColourOp(tok.Bytes(src)), false)
			}
			// The colour is read only for a reader that re-emits it (a paragraph set on another page, P07.S05): every other
			// reader walks past it, as it walks past every mark (P07 phase-close review — measured +0.75-1 µs per colour
			// operator in every reader before it was gated).
			if !w.keepGlyphs && !w.keepMarks && !w.keepShapes {
				break
			}
			op := string(tok.Bytes(src))
			n := deviceColourOps[op]
			space := deviceSpaceOf[n]
			set := ""
			if v, ok := numbers(n); ok {
				set = colourOp(v, op)
			}
			if op == "g" || op == "rg" || op == "k" {
				gs.fill, gs.fillSpace = set, space
			} else {
				gs.stroke, gs.strokeSpace = set, space
			}
		case "cs", "CS":
			if w.keepDrawings {
				// A colour space's initial colour is never a pattern: a pattern is chosen by `scn` naming it.
				gs.setPattern(isFillColourOp(tok.Bytes(src)), false)
			}
			if !w.keepGlyphs && !w.keepMarks && !w.keepShapes {
				break
			}
			op := string(tok.Bytes(src))
			space := ""
			if os := last(1); os != nil {
				if name, ok := os[0].name(src); ok && deviceComponents[name] > 0 {
					space = name
				}
			}
			// Setting a colour space sets its initial colour: black, in every device space.
			set := ""
			if space != "" {
				set = "/" + space + " " + op + " " + initialDeviceColour[space] + " " + colourSetterOf[op]
			}
			if op == "cs" {
				gs.fill, gs.fillSpace = set, space
			} else {
				gs.stroke, gs.strokeSpace = set, space
			}
		case "sc", "scn", "SC", "SCN":
			if w.keepDrawings {
				// Only a Pattern colour space's `scn`/`SCN` takes a name, and it names the pattern (ISO 32000-1 §8.6.8).
				named := false
				if len(ops) > 0 {
					_, named = ops[len(ops)-1].name(src)
				}
				gs.setPattern(isFillColourOp(tok.Bytes(src)), named)
			}
			if !w.keepGlyphs && !w.keepMarks && !w.keepShapes {
				break
			}
			op := string(tok.Bytes(src))
			fill := op == "sc" || op == "scn"
			space := gs.strokeSpace
			if fill {
				space = gs.fillSpace
			}
			set := ""
			if n := deviceComponents[space]; n > 0 {
				if v, ok := numbers(n); ok && len(ops) == n {
					set = "/" + space + " " + spaceOp[fill] + " " + colourOp(v, colourSetterOf[spaceOp[fill]])
				}
			}
			if fill {
				gs.fill = set
			} else {
				gs.stroke = set
			}
		case "sh":
			if w.keepDrawings {
				w.countPiece(true)
			}
			w.markShading()
		case "BT":
			tm, tlm = runIdentity, runIdentity
		case "Tf":
			if os := last(2); os != nil {
				name, nok := os[0].name(src)
				size, sok := os[1].number(src)
				if nok && sok {
					gs.fontName, gs.size, gs.font = name, size, w.fontFor(res, name)
				}
			}
		case "Tc":
			if v, ok := numbers(1); ok {
				gs.tc = v[0]
			}
		case "Tw":
			if v, ok := numbers(1); ok {
				gs.tw = v[0]
			}
		case "Tz":
			if v, ok := numbers(1); ok {
				gs.th = v[0] / 100
			}
		case "TL":
			if v, ok := numbers(1); ok {
				gs.tl = v[0]
			}
		case "Ts":
			if v, ok := numbers(1); ok {
				gs.ts = v[0]
			}
		case "Tr":
			if v, ok := numbers(1); ok {
				gs.tr = int(v[0])
				gs.clipRough = gs.clipRough || gs.tr >= 4 // text that clips: the walk keeps no box for it
			}
		case "Td", "TD":
			if v, ok := numbers(2); ok {
				if string(tok.Bytes(src)) == "TD" {
					gs.tl = -v[1]
				}
				tlm = runTranslate(v[0], v[1]).mul(tlm)
				tm = tlm
			}
		case "T*":
			nextLine()
		case "Tm":
			if v, ok := numbers(6); ok {
				tm = runMatrix{v[0], v[1], v[2], v[3], v[4], v[5]}
				tlm = tm
			}
		case "Tj":
			showString(1, tok.End)
		case "'":
			nextLine()
			showString(1, tok.End)
		case "\"":
			if os := last(3); os != nil {
				aw, aok := os[0].number(src)
				ac, cok := os[1].number(src)
				if aok && cok {
					gs.tw, gs.tc = aw, ac
					nextLine()
					showString(3, tok.End)
				}
			}
		case "TJ":
			if os := last(1); os != nil && os[0].isArr {
				var pieces []tjPiece
				for _, at := range os[0].arr {
					switch at.Kind {
					case contentstream.LiteralString, contentstream.HexString:
						pieces = append(pieces, tjPiece{codes: fontcode.String(at.Bytes(src))})
					case contentstream.Operand:
						if v, err := strconv.ParseFloat(string(at.Bytes(src)), 64); err == nil {
							pieces = append(pieces, tjPiece{adjust: v, isAdjust: true})
						}
					}
				}
				w.show(&tm, tlm, gs, pieces, opSpan{os[0].start, tok.End}, depth > 0)
			}
		case "BMC":
			entry, reversed := -1, false
			if os := last(1); os != nil {
				if tag, ok := os[0].name(src); ok && tag == "Artifact" {
					entry = mcArtifact
				} else if ok && tag == reversedCharsTag {
					reversed = true
				}
			}
			w.push(entry, -1, false, false, reversed)
			if w.keepDrawings {
				at := tok.Start
				if os := last(1); os != nil {
					at = os[0].start
				}
				w.openArtifact(opSpan{at, tok.End}, depth > 0)
			}
		case "BDC":
			entry, opener, replaced, reversed := -1, -1, false, false
			if os := last(2); os != nil {
				if tag, ok := os[0].name(src); ok && tag == "Artifact" {
					entry = mcArtifact
				} else {
					entry = w.markedContentID(os[1], res, src)
					reversed = ok && tag == reversedCharsTag
				}
				replaced = w.carriesReplacementText(os[1], res, src)
				opener = os[0].start
			}
			seq := -1
			if entry >= 0 && opener >= 0 {
				w.seqs = append(w.seqs, markedSeq{mcid: entry, opener: opSpan{opener, tok.End},
					inForm: depth > 0, stm: w.stm})
				seq = len(w.seqs) - 1
			}
			// A property list with no MCID: `entry` is -1 only for a `BDC` that is not an `/Artifact` and names none.
			w.push(entry, seq, replaced, opener >= 0 && entry == -1, reversed)
			if os := last(2); os != nil {
				if tag, ok := os[0].name(src); ok && tag == "OC" {
					if pn, ok := os[1].name(src); ok && w.propertyOff(pn, res) {
						w.mcStack[len(w.mcStack)-1].off = true
					}
				}
			}
			if w.keepDrawings {
				at := tok.Start
				if opener >= 0 {
					at = opener
				}
				w.openArtifact(opSpan{at, tok.End}, depth > 0)
			}
		case "EMC":
			if n := len(w.mcStack); n > base {
				if f := w.mcStack[n-1]; f.opensArt {
					w.arts[f.art-1].close = opSpan{tok.Start, tok.End}
				}
				w.mcStack = w.mcStack[:n-1]
			}
			if n := len(w.seqOpen); n > seqBase {
				if i := w.seqOpen[n-1]; i >= 0 {
					w.seqs[i].close = opSpan{tok.Start, tok.End}
				}
				w.seqOpen = w.seqOpen[:n-1]
			}
		case "Do":
			if os := last(1); os != nil {
				if name, ok := os[0].name(src); ok {
					// An XObject in an OFF layer (`/OC` in its own dictionary) is drawn inside a frame that says so.
					off := w.xobjectOff(res, name)
					if off {
						w.push(-1, -1, false, false, false)
						w.mcStack[len(w.mcStack)-1].off = true
					}
					if w.drawForm(res, name, gs, depth, visiting) {
						w.markDrawsForm()
						if w.keepDrawings {
							w.countPiece(true)
						}
					} else if nr, cause, ok := w.imageObject(res, name); ok {
						w.markImage(markImage, gs, src, opSpan{os[0].start, tok.End}, depth > 0, nr, cause)
					}
					if off {
						w.mcStack = w.mcStack[:len(w.mcStack)-1]
						w.seqOpen = w.seqOpen[:len(w.seqOpen)-1]
					}
				}
			}
		}
		ops = ops[:0]
	}
}

// show advances the text matrix across one show operator's glyphs and records the run.
func (w *runWalker) show(tm *runMatrix, tlm runMatrix, gs runGState, pieces []tjPiece, span opSpan, inForm bool) {
	textAt := *tm
	// A `TJ` adjustment ahead of the first glyph moves that glyph, so it moves the run: `x` is the first glyph's origin
	// and `width` starts there. Acrobat writes a word after a styled letter as `[-4228 (evice)] TJ` from the line's
	// start, and read from the operator's start the word stood under the one before it — "Medical", "D", "evice" drawn
	// in that order from 407.4, 449.5 and 407.4 read "MedicaleviceD" (/pending 871). `state.tm` stays the operator's
	// matrix, which is what a re-set line is placed from (`textRun.lead`); no glyph carries the adjustment as its kern.
	lead := 0.0
	for len(pieces) > 0 && pieces[0].isAdjust {
		tx := -pieces[0].adjust / 1000 * gs.size * gs.th
		*tm = runTranslate(tx, 0).mul(*tm)
		lead += tx
		pieces = pieces[1:]
	}
	start := tm.mul(gs.ctm)
	run := textRun{font: gs.fontName, size: gs.size * math.Hypot(start[2], start[3]), decoded: true,
		mcid: w.currentMCID(), span: span, inForm: inForm, stm: w.currentStm(), artifact: w.inArtifact(),
		replaced: w.inReplacement(), propsWithoutMCID: w.inPropsWithoutMCID(), reversed: w.inReversedChars()}
	if gs.font != nil {
		run.baseFont = gs.font.baseFont
		run.bold, run.italic = gs.font.bold, gs.font.italic
		run.vertical = gs.font.vertical
	}
	run.x, run.y = start.apply(0, gs.ts)
	run.rotated = baselineTurns(start)
	var text []byte
	var advance, pendingKern float64
	scale := math.Hypot(start[0], start[1]) // text space → user space along the baseline
	weakest := widthSource("")
	for _, p := range pieces {
		if p.isAdjust {
			tx := -p.adjust / 1000 * gs.size * gs.th
			*tm = runTranslate(tx, 0).mul(*tm)
			advance += tx
			pendingKern += tx
			continue
		}
		for _, code := range splitCodes(gs.font, p.codes) {
			run.codes++
			w0, src := 0.0, widthNone
			if gs.font != nil && gs.font.splittable {
				w0, src = gs.font.widths.advance(fontcode.Value(code))
			}
			weakest = weakerWidthSource(weakest, src)
			s, ok := gs.font.textFor(code)
			// A gap inside one show operator wide enough to part two words IS a word boundary, by the rule that parts two
			// runs (`separatesWords`, PLAN-pdf-maths D4, ADR-227): pdfTeX sets a whole line as one `TJ` and makes every
			// word space an adjustment. The gap is the adjustments accumulated since the last glyph, in user space, against
			// the run's em in user space — `Tz` is already in it, the text matrix's scale is not. No space is written beside
			// one already there: a producer that draws its spaces as glyphs (pdfTeX's `\pdfinterwordspaceon`) keeps one.
			// A vertical run advances down the page and the gap is measured along it: no boundary is read there. The
			// boundary is between the glyphs whatever the next one reads as: a glyph with no text after a word gap still
			// begins the next word (its kern is spent on it, so asking only of a readable glyph lost the space).
			// Nor between two letters of a script written without spaces (ADR-244, /pending 989): CJK set with inter-character
			// justification as `TJ` adjustments reaches the word gap with no word there.
			before := len(text) > 0 && !run.vertical && separatesWords(pendingKern*scale, run.size) &&
				!endsInSpace(text) && !startsWithSpace(s) && !(ok && withoutSpacesBoth(text, s))
			if before {
				text = append(text, ' ')
			}
			if ok {
				text = append(text, s...)
			} else {
				run.decoded = false
			}
			tx := w0/1000*gs.size + gs.tc
			if len(code) == 1 && code[0] == ' ' {
				tx += gs.tw
			}
			tx *= gs.th
			*tm = runTranslate(tx, 0).mul(*tm)
			advance += tx
			if w.keepGlyphs {
				run.glyphs = append(run.glyphs, runGlyph{code: code, text: string(s), decoded: ok, fontWidth: w0,
					widthSrc: src, kern: pendingKern * scale, advance: tx * scale, wordBefore: before})
			}
			pendingKern = 0
		}
	}
	if run.codes == 0 {
		return
	}
	if w.keepGlyphs {
		run.kernAfter = pendingKern * scale
		run.lead = lead * scale
		run.face = gs.font
		run.state = runTextState{tm: textAt, tlm: tlm, ctm: gs.ctm, fill: gs.fill, stroke: gs.stroke, extGState: gs.extGState, clip: gs.clip, tfSize: gs.size, tc: gs.tc, tw: gs.tw, th: gs.th, ts: gs.ts, scale: scale, tr: gs.tr}
	}
	if w.keepDrawings {
		run.art = w.countPiece(false)
	}
	run.text = string(text)
	run.width = advance * scale
	run.widthSrc = weakest
	w.draws++
	run.seq, run.layerOff, run.translucent = w.draws, w.layerOff(), gs.extGState
	w.runs = append(w.runs, run)
}

// widthRank orders width sources from least to most trustworthy, so a run reports its weakest.
var widthRank = map[widthSource]int{
	widthNone: 0, widthFromDefault: 1, widthFromMissing: 2, widthFromStd14: 3,
	widthFromDW: 4, widthFromW: 5, widthFromWidths: 5,
}

func weakerWidthSource(a, b widthSource) widthSource {
	if a == "" {
		return b
	}
	if widthRank[b] < widthRank[a] {
		return b
	}
	return a
}

// softMasked reports whether the graphics state dictionary `name` in res sets a soft mask (`/SMask` other than
// `/None`). One that cannot be read is not one: an unreadable `gs` changes nothing else the walk keeps either.
func (w *runWalker) softMasked(res types.Dict, name string) bool {
	if res == nil {
		return false
	}
	states, err := w.xt.DereferenceDict(res["ExtGState"])
	if err != nil || states == nil {
		return false
	}
	st, err := w.xt.DereferenceDict(states[name])
	if err != nil || st == nil {
		return false
	}
	mask, ok := st["SMask"]
	if !ok || mask == nil {
		return false
	}
	if n, ok := mask.(types.Name); ok && n == "None" {
		return false
	}
	return true
}

// fontFor resolves a font resource, loaded once per font: keyed by object number for an indirect font
// and by dictionary identity for a direct one (see `runWalker.fonts`).
func (w *runWalker) fontFor(res types.Dict, name string) *runFont {
	if res == nil {
		return nil
	}
	fonts, err := w.xt.DereferenceDict(res["Font"])
	if err != nil || fonts == nil {
		return nil
	}
	obj, ok := fonts[name]
	if !ok {
		return nil
	}
	var key any
	switch o := obj.(type) {
	case types.IndirectRef:
		key = o.ObjectNumber.Value()
	case types.Dict:
		key = reflect.ValueOf(o).Pointer()
	default:
		return nil // neither a reference nor a dictionary: loadRunFont would refuse it too
	}
	if f, cached := w.fonts[key]; cached {
		return f
	}
	w.fontLoads++
	f := loadRunFont(w.xt, obj, w.budget)
	w.fonts[key] = f
	return f
}

// drawForm walks a form XObject at its /Matrix, under its own resources where it has them.
func (w *runWalker) drawForm(res types.Dict, name string, gs runGState, depth int, visiting map[int]bool) bool {
	if res == nil {
		return false
	}
	xobjs, err := w.xt.DereferenceDict(res["XObject"])
	if err != nil || xobjs == nil {
		return false
	}
	obj, ok := xobjs[name]
	if !ok {
		return false
	}
	sd, _, serr := w.xt.DereferenceStreamDict(obj)
	if serr != nil || sd == nil {
		return false
	}
	if st := sd.Dict.NameEntry("Subtype"); st == nil || *st != "Form" {
		return false
	}
	// From here it IS a form, whether or not it is walked: a sequence around it tags what it draws.
	key := -1
	if ir, isRef := obj.(types.IndirectRef); isRef {
		key = ir.ObjectNumber.Value()
		if visiting[key] {
			w.formsUnread++
			w.markForm(sd, gs)
			return true
		}
	}
	if !w.budget.deeper(depth, maxFormDepth) {
		w.markForm(sd, gs)
		return true
	}
	body := w.budget.formContent(sd, obj)
	if body == nil || !w.budget.enterForm(len(body)) {
		if w.budget.over == "" {
			w.formsUnread++ // undecodable: the page is still read, without what this form draws
		}
		w.markForm(sd, gs)
		return true
	}
	m := runIdentity
	if arr, aerr := w.xt.DereferenceArray(sd.Dict["Matrix"]); aerr == nil && len(arr) == 6 {
		for i, o := range arr {
			if v, vok := pdfNumber(w.xt, o); vok {
				m[i] = v
			}
		}
	}
	formRes := res
	if r, rerr := w.xt.DereferenceDict(sd.Dict["Resources"]); rerr == nil && r != nil {
		formRes = r
	}
	if key >= 0 {
		visiting[key] = true
		defer delete(visiting, key)
	}
	// The stream identity is saved and restored around the recursion for the same reason `visiting`
	// is: what comes back out is the caller's stream, not the callee's. `key` is -1 for a form held
	// as a direct stream, and that becomes 0 — see `textRun.stm` for why unnameable and
	// page's-own are the same answer here.
	outer := w.stm
	if key >= 0 {
		w.stm = key
	} else {
		w.stm = 0
	}
	defer func() { w.stm = outer }()
	gs.ctm = m.mul(gs.ctm)
	// The form is another stream: a `cm` the caller drew is not one of its operators, so a picture the form draws
	// before a `cm` of its own has no placement in the form's bytes (code-review 2026-11-09, P01.S01 #1).
	gs.place, gs.placeM = opSpan{-1, -1}, runIdentity
	w.walk(body, formRes, gs, depth+1, visiting)
	return true
}

// streamContent returns a stream's decoded bytes, decoding it if nothing has yet — a font's `/ToUnicode` map,
// which the document sizes, so only as far as one page's allowance (`/pending 795`): measured on a map inflating
// to 20 / 64 / 200 MiB, 64 / 256 / 512 MiB allocated per font read. A map past it reads as no map.
func streamContent(sd *types.StreamDict) []byte {
	if sd.Content != nil {
		return sd.Content
	}
	return newFormWalkBudget(1).formContent(sd, nil)
}

// splitCodes cuts shown bytes into character codes: two bytes under Identity, otherwise one.
//
// **This is the text reader's lenient cut, not the checker's** (ADR-052): a string ending inside a two-byte code
// keeps its last byte as a one-byte code, where veraPDF — and so `fontcode.Codespace` — completes it with 0xFF and
// judges a glyph nobody drew. Reading a width and text for CID 0x41FF would be inventing one.
func splitCodes(f *runFont, b []byte) [][]byte {
	n := 1
	if f != nil && f.twoByte {
		n = 2
	}
	out := make([][]byte, 0, len(b)/n+1)
	for i := 0; i < len(b); i += n {
		end := i + n
		if end > len(b) {
			end = len(b)
		}
		out = append(out, b[i:end])
	}
	return out
}

// drawsBold is whether the run is drawn bold: its font says so, or it is filled and stroked (`Tr 2`), how a producer
// fakes weight. The ONE answer — the page map and the export both ask it (ADR-009; /pending 941 #10: the export read
// the font alone and set a faked-bold word in plain).
func (r textRun) drawsBold() bool { return r.bold || r.state.tr == 2 }

// withoutSpacesBoth says the last letter of text and the first of next both belong to a script written without
// spaces between its words, so a gap between them is justification, never a word boundary (/pending 989).
func withoutSpacesBoth(text []byte, next string) bool {
	l, _ := utf8.DecodeLastRune(text)
	r, _ := utf8.DecodeRuneInString(next)
	return writtenWithoutSpaces(l) && writtenWithoutSpaces(r)
}

// writtenWithoutSpaces is a letter of Chinese, Japanese, Thai, Lao, Khmer or Myanmar (Korean is written with spaces).
func writtenWithoutSpaces(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo,
		unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}
