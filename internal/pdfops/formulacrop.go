package pdfops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"sort"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/image/tiff"

	"nib/internal/docmodel"
	"nib/internal/pdfread"
	"nib/internal/tempdir"
)

// The crop door (PLAN-pdf-maths D6, P02.S02b, ADR-230): every formula the export writes as a picture is cut from its page
// here, through poppler's pdftocairo, and nowhere else. It runs AFTER `ExportRead` — the fidelity corpus reads through
// ExportRead and must start no process — and is called by ONE function, `read.Pictures`, which both the flowing export
// (`read.Read`) and the presentation (`slidesOf`) go through.
//
// **One temp dir, one `in.pdf`, no second read of the document.** The page sizes and `/UserUnit` come from the
// ExportPages the caller already read; the bytes are written once and every crop reads that one file.
//
// **The error split.** The export's own context ending, or Nib shutting down, ends the export: those come back as the
// error. Everything else is a counted cause on that one formula — `no-tool`, `tool-failed` (a non-zero exit, no
// output, an undecodable picture, the per-crop deadline), `over-memory`, `too-large`, `over-pixels` (asked before the
// process starts), `over-budget` (the bytes the figures left are spent), `tool-stopped` (after formulaCropStopAfter
// consecutive failures the tool is not asked again) and `over-export-budget` (the count or the time is spent). A wait
// for one of the converters' slots is never a cause and is not counted in the time: what is written does not depend on
// what else the machine is doing.

// FormulaRequest is one formula to crop: its page (1-based), its region in the page map's fractions of the displayed
// page (ADR-088), its baseline as a fraction down the displayed page (an inline formula's depth below the line is the
// region's bottom less this), and whether it is a display.
type FormulaRequest struct {
	Page     int
	Rect     MapRect
	Baseline float64
	Display  bool
	// Size is the type size of the formula's line in user space (ExportMath.Size), 0 when the read gave none.
	Size float64
	// NoRegion says the read found no region of the page for this formula (a tree formula the join gave none): the
	// door cuts nothing and answers alt-only, cause `no-region` — never a crop of something wider than the formula.
	NoRegion bool
	// Shape asks for the formula as shapes (ADR-263), which a page that cannot be read so answers with a picture.
	Shape bool
}

// FormulaCrop is the door's answer for one request: Outcome is docmodel.MathOutcomePicture with the picture, or
// docmodel.MathOutcomeAltOnly with the Cause. The picture is a PNG; Width and Height are its pixels, WidthPt and HeightPt
// its size on the page in points (pixels at formulaCropDPI, times the page's /UserUnit), DepthPt how far an inline
// formula reaches below its baseline. EmPt is its line's type size in points (FormulaRequest.Size × /UserUnit), 0
// when the request carried none.
type FormulaCrop struct {
	Outcome, Cause             string
	Data                       []byte
	Width, Height              int
	WidthPt, HeightPt, DepthPt float64
	EmPt                       float64
	// Shape is the formula as shapes, for a request that asked and a page that could be read so; Data is nil then.
	Shape *docmodel.FormulaShape
}

const (
	// formulaCropDPI is D6's resolution.
	formulaCropDPI = 300
	// formulaCropStopAfter is K: this many tool failures in a row and the rest are counted `tool-stopped` (grill default).
	formulaCropStopAfter = 3
)

// The door's limits: variables so a test can lower them (the values are the defaults; ADR-230 holds the measurements
// they were chosen from).
var (
	// formulaCropTimeout is one crop's wall clock, from the moment its slot is held (grill default 30 s; a crop is
	// ~0.03 s measured).
	formulaCropTimeout = 30 * time.Second
	// formulaCropPixels is one crop's pixel cap, asked before the process starts (grill default 4 MP: a display formula
	// a whole page wide and a third of it high at 300 dpi is ~3 MP).
	formulaCropPixels = 4_000_000
	// formulaCropCount and formulaCropWall are the per-export budget (D6's whole-export pin): past either, the rest are
	// counted `over-export-budget` and the tool is not asked. The count is of pdftocairo processes started — a crop, or a
	// page drawn whole — never of the regions cut from a drawn page. The wall time counts only time spent cropping, never a wait
	// for a slot. Chosen from the largest corpus book's measurement (P02.S02b T01, ADR-230).
	formulaCropCount = 20_000
	formulaCropWall  = 8 * time.Minute
	// formulaPageCount is the count of a page's formulas at or above which the page is drawn ONCE and its regions are cut
	// in memory instead of one process each (D6's whole-export fallback). Measured on Stitz–Zeager (P02.S02b, ADR-230): a
	// single crop is 29–39 ms; a page drawn as uncompressed TIFF 70–91 ms + 33–42 ms to read + ~1 ms a region, so the
	// crossover is 3.4–4.4 formulas a page. (As PNG the page costs 0.5–1.0 s — pdftocairo's PNG encoder — and the crossover
	// is 17–33.)
	formulaPageCount = 5
	// formulaPagePixels caps the page drawn whole (20 MP: a Letter page at 300 dpi is 8.4 MP, ~34 MB decoded); a larger
	// page's regions are cut one by one.
	formulaPagePixels = 20_000_000
	// formulaCropRun is the step that runs one crop; a test replaces it to count calls. nil is the real one.
	formulaCropRun func(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error)
)

// pdftocairoCropArgs is the ONE spelling of a formula crop's arguments, beside `pdftocairoArgs`: a PNG of page p at
// formulaCropDPI, framed by the crop box (so the pixels are the displayed page's, crop box then /Rotate), cut to the
// rectangle x, y, w, h in those pixels, written to exactly `outRoot.png`.
func pdftocairoCropArgs(in, outRoot string, page, x, y, w, h int) []string {
	return pdftocairoFrameArgs([]string{"-png"}, in, outRoot, page,
		"-x", fmt.Sprint(x), "-y", fmt.Sprint(y), "-W", fmt.Sprint(w), "-H", fmt.Sprint(h))
}

// pdftocairoPageArgs is the whole page p in the same frame and resolution as pdftocairoCropArgs, as an uncompressed TIFF
// (`outRoot.tif`): pdftocairo's PNG encoder is ten times its drawing, and this picture never leaves Nib.
func pdftocairoPageArgs(in, outRoot string, page int) []string {
	return pdftocairoFrameArgs([]string{"-tiff", "-tiffcompression", "none"}, in, outRoot, page)
}

// pdftocairoFrameArgs is the frame both share — resolution, crop box, the one page — so a region cut from the page in
// memory is the same pixels as the same region cut by the tool.
func pdftocairoFrameArgs(format []string, in, outRoot string, page int, crop ...string) []string {
	p := fmt.Sprint(page)
	args := append(format, "-r", fmt.Sprint(formulaCropDPI), "-cropbox", "-f", p, "-l", p)
	args = append(args, crop...)
	return append(args, "-singlefile", in, outRoot)
}

// cropPixels turns a region of a displayed page w by h points into the pixel rectangle that holds it at formulaCropDPI:
// clamped to the page, rounded outwards. ok is false when nothing of it is on the page.
func cropPixels(r MapRect, w, h float64) (x, y, cw, ch int, ok bool) {
	if !(w > 0) || !(h > 0) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		return 0, 0, 0, 0, false
	}
	c := func(v float64) float64 {
		if math.IsNaN(v) {
			return 0
		}
		return math.Min(math.Max(v, 0), 1)
	}
	k := float64(formulaCropDPI) / 72
	// snap takes off float noise before the rounding: 792 × 300/72 is 3300.0000000000005 in float64, and a ceiling of
	// that is a row pdftocairo never draws (it draws a Letter page 3300 high).
	snap := func(v float64) float64 { return math.Round(v*1e6) / 1e6 }
	x0, y0 := math.Floor(snap(c(r[0])*w*k)), math.Floor(snap(c(r[1])*h*k))
	x1, y1 := math.Ceil(snap(c(r[2])*w*k)), math.Ceil(snap(c(r[3])*h*k))
	if x1 <= x0 || y1 <= y0 {
		return 0, 0, 0, 0, false
	}
	return int(x0), int(y0), int(x1 - x0), int(y1 - y0), true
}

// CropFormulas cuts each request from pdf as a picture, in order, and answers one FormulaCrop per request. pages are the
// ExportPages the caller read from the same bytes: the sizes and /UserUnit come from them, and the bytes their figures
// carry are taken off `MaxExportImageTotal` FIRST, so a formula never displaces a figure (D6's figures-first pin). The
// error is the context's, or ErrShuttingDown; nothing else is.
func CropFormulas(ctx context.Context, pdf []byte, pages []ExportPage, reqs []FormulaRequest) ([]FormulaCrop, error) {
	out := make([]FormulaCrop, len(reqs))
	if len(reqs) == 0 {
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	byPage := map[int]*ExportPage{}
	left := exportImageTotal
	for i := range pages {
		byPage[pages[i].Page] = &pages[i]
		for _, f := range pages[i].Figures {
			left -= int64(len(f.Data))
		}
	}
	floor := func(i int, cause string) { out[i] = FormulaCrop{Outcome: docmodel.MathOutcomeAltOnly, Cause: cause} }
	exe := pdftocairoPath()
	if exe == "" {
		for i, rq := range reqs {
			if rq.NoRegion {
				floor(i, docmodel.MathCauseNoRegion)
			} else {
				floor(i, docmodel.MathCauseNoTool)
			}
		}
		return out, nil
	}
	var dir *tempdir.Dir
	defer func() {
		if dir != nil {
			// A removal that fails leaves in.pdf, a copy of the user's document, in Nib's own private temp root; the
			// reaper (ADR-185, `tempdir.Sweep` at the next start) removes it then. Nothing here could do better.
			_ = dir.Close()
		}
	}()
	// dirFailed: the temp directory or its in.pdf could not be made (a full or unwritable temp volume). That is no
	// fault of the document's, so it is not the export's error: every formula that would have reached the tool is
	// counted tool-failed and stays its text (ADR-230 §2).
	dirFailed := false
	in := ""
	failed, asked := 0, 0
	var spent time.Duration
	// A page with formulaPageCount formulas or more is drawn once (pageImg, for page pageAt) and its regions cut in
	// memory. A page drawing that fails counts towards K like a failed crop, and the page's regions are then cut one by
	// one, as if the page had too few: a failed drawing costs no formula by itself (pageFailed).
	perPage := map[int]int{}
	for _, rq := range reqs {
		if !rq.NoRegion {
			perPage[rq.Page]++
		}
	}
	pageFailed := map[int]bool{}
	pageAt := 0
	var pageImg image.Image
	// A page asked for as shapes is written once as SVG (shapes, for page shapesAt; nil where it could not be). A page
	// that cannot costs its formulas nothing — they are cut as pictures below — and counts towards no K: three pages in a
	// row the TOOL failed on, and shapes are not asked for again.
	shapesAt, shapesFailed := 0, 0
	var shapes *pageSVG
	makeDir := func() error {
		if dir != nil {
			return nil
		}
		d, err := tempdir.New("formulacrop")
		if err != nil {
			return err
		}
		dir = d
		in = dir.Join("in.pdf")
		return dir.WriteFile("in.pdf", pdf)
	}
	// Requests are taken page by page (stable, so a page's own order is kept) so a page drawn whole is drawn once even
	// when a structure tree's reading order visits it twice; the answers stay in the caller's order.
	order := make([]int, len(reqs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return reqs[order[a]].Page < reqs[order[b]].Page })
	for _, i := range order {
		rq := reqs[i]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pageImg != nil && rq.Page != pageAt {
			pageImg = nil // the loop has left the drawn page (it goes page by page): its picture is let go now
		}
		if rq.NoRegion {
			floor(i, docmodel.MathCauseNoRegion)
			continue
		}
		if failed >= formulaCropStopAfter {
			floor(i, docmodel.MathCauseToolStopped)
			continue
		}
		// A region of the page already drawn starts no process, so only the time budget is asked of it.
		drawn := pageImg != nil && pageAt == rq.Page || rq.Shape && shapes != nil && shapesAt == rq.Page
		if (!drawn && asked >= formulaCropCount) || spent >= formulaCropWall {
			floor(i, docmodel.MathCauseOverExportBudget)
			continue
		}
		pg := byPage[rq.Page]
		if pg == nil {
			floor(i, docmodel.MathCauseToolFailed) // a request for a page the read did not return: nothing to cut
			continue
		}
		x, y, w, h, ok := cropPixels(rq.Rect, pg.Width, pg.Height)
		if !ok {
			floor(i, docmodel.MathCauseToolFailed)
			continue
		}
		// The pixel cap is a PNG's: shapes are cut from numbers, and a formula too large to draw is asked of them first.
		overPixels := w*h > formulaCropPixels
		if overPixels && !rq.Shape {
			floor(i, docmodel.MathCauseOverPixels)
			continue
		}
		if left <= 0 {
			floor(i, docmodel.MathCauseOverBudget)
			continue
		}
		if !dirFailed && makeDir() != nil {
			dirFailed = true
		}
		if dirFailed {
			floor(i, docmodel.MathCauseToolFailed)
			continue
		}
		if rq.Shape && shapesAt != rq.Page && shapesFailed < formulaCropStopAfter {
			asked++
			var err error
			shapesAt = rq.Page
			shapes, err = shapesOfPage(ctx, exe, dir, in, rq.Page, pg.Width, pg.Height, &spent)
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			switch {
			case err == nil || errors.Is(err, errShapeRefused):
				shapesFailed = 0
			case errors.Is(err, ErrShuttingDown):
				return nil, err
			default:
				shapesFailed++
			}
		}
		if rq.Shape && shapesAt == rq.Page && shapes != nil {
			began := time.Now()
			const k = 72.0 / formulaCropDPI
			s, ok := shapes.cut(float64(x)*k, float64(y)*k, float64(x+w)*k, float64(y+h)*k)
			spent += time.Since(began)
			if ok && shapeWeight(s) <= left {
				left -= shapeWeight(s)
				c := pictureOf(nil, w, h, pg, rq)
				s.WidthPt, s.HeightPt = c.WidthPt, c.HeightPt
				c.Shape = s
				out[i] = c
				continue
			}
		}
		if overPixels {
			floor(i, docmodel.MathCauseOverPixels)
			continue
		}
		if !(pageImg != nil && pageAt == rq.Page) && asked >= formulaCropCount { // the page's shapes may have spent the last process
			floor(i, docmodel.MathCauseOverExportBudget)
			continue
		}
		if perPage[rq.Page] >= formulaPageCount && !pageFailed[rq.Page] && pageAt != rq.Page {
			_, _, pw, ph, _ := cropPixels(MapRect{0, 0, 1, 1}, pg.Width, pg.Height)
			if pw*ph > formulaPagePixels {
				pageFailed[rq.Page] = true // too large to hold whole: cut one by one
			} else {
				asked++ // the count is of processes started: a page drawn whole is one, and its cuts none
				img, err := drawPage(ctx, exe, dir, in, rq.Page, pw, ph, &spent)
				// The export's own context first, as for a crop: a cancelled export is not a failed drawing.
				if cerr := ctx.Err(); cerr != nil {
					return nil, cerr
				}
				switch {
				case err == nil:
					pageAt, pageImg = rq.Page, img
					failed = 0
				case errors.Is(err, ErrShuttingDown):
					return nil, err
				default:
					if !errors.Is(err, ErrConverterOverMemory) && !errors.Is(err, ErrConvertedTooLarge) {
						failed++
					}
					pageFailed[rq.Page] = true
				}
			}
		}
		if pageAt == rq.Page && pageImg != nil {
			began := time.Now()
			body, cw, chh, ok := cutPNG(pageImg, x, y, w, h)
			spent += time.Since(began)
			if !ok {
				floor(i, docmodel.MathCauseToolFailed)
				continue
			}
			if int64(len(body)) > left {
				floor(i, docmodel.MathCauseOverBudget)
				continue
			}
			left -= int64(len(body))
			out[i] = pictureOf(body, cw, chh, pg, rq)
			continue
		}
		if failed >= formulaCropStopAfter { // a failed page drawing may have reached K
			floor(i, docmodel.MathCauseToolStopped)
			continue
		}
		if asked >= formulaCropCount { // a failed page drawing may have spent the last process
			floor(i, docmodel.MathCauseOverExportBudget)
			continue
		}
		root := dir.Join(fmt.Sprintf("crop-%d", i))
		args := pdftocairoCropArgs(in, root, rq.Page, x, y, w, h)
		asked++
		var body []byte
		err := ImportGate.RunWait(ctx, formulaCropTimeout, nil, func(bctx context.Context) error {
			began := time.Now()
			defer func() { spent += time.Since(began) }()
			var rerr error
			body, rerr = runFormulaCrop(bctx, exe, args, dir, root+".png")
			return rerr
		})
		_ = os.Remove(root + ".png")
		// The export's own context first: runConvertPick reports a cancel as "could not convert", and a cancelled export
		// is not a failed formula.
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		switch {
		case err == nil:
		case errors.Is(err, ErrShuttingDown):
			return nil, err
		case errors.Is(err, ErrConverterOverMemory):
			floor(i, docmodel.MathCauseOverMemory)
			continue
		case errors.Is(err, ErrConvertedTooLarge):
			floor(i, docmodel.MathCauseTooLarge)
			continue
		default:
			failed++
			floor(i, docmodel.MathCauseToolFailed)
			continue
		}
		cfg, format, derr := image.DecodeConfig(bytes.NewReader(body))
		if derr != nil || format != "png" || cfg.Width <= 0 || cfg.Height <= 0 {
			failed++
			floor(i, docmodel.MathCauseToolFailed)
			continue
		}
		failed = 0
		if int64(len(body)) > left {
			floor(i, docmodel.MathCauseOverBudget)
			continue
		}
		left -= int64(len(body))
		out[i] = pictureOf(body, cfg.Width, cfg.Height, pg, rq)
	}
	return out, nil
}

// pictureOf is a cut picture's answer: its size in points from its own pixels × 72/formulaCropDPI × the page's
// /UserUnit, and an inline formula's depth below its baseline. One place for both ways of cutting.
func pictureOf(body []byte, w, h int, pg *ExportPage, rq FormulaRequest) FormulaCrop {
	unit := pg.UserUnit
	if !(unit > 0) {
		unit = 1
	}
	pt := 72.0 / formulaCropDPI * unit
	c := FormulaCrop{Outcome: docmodel.MathOutcomePicture, Data: body, Width: w, Height: h,
		WidthPt: float64(w) * pt, HeightPt: float64(h) * pt}
	if !rq.Display {
		c.DepthPt = math.Min(math.Max((rq.Rect[3]-rq.Baseline)*pg.Height*unit, 0), c.HeightPt)
	}
	if rq.Size > 0 && !math.IsInf(rq.Size, 0) {
		c.EmPt = rq.Size * unit
	}
	return c
}

// drawPage draws page p whole through the same door as a crop — the gate's slot, the per-crop deadline, the converter
// registry and watchers — and reads the picture back. spent gains the time it ran, never its wait for a slot.
//
// The picture must be the page the map describes, pw by ph pixels give or take one each way (pdftocairo rounds the
// page's size up; the map's arithmetic may round once more): anything else is a failed drawing, so its regions are
// cut by the tool one by one rather than from a picture of something else.
func drawPage(ctx context.Context, exe string, dir *tempdir.Dir, in string, page, pw, ph int, spent *time.Duration) (image.Image, error) {
	root := dir.Join(fmt.Sprintf("page-%d", page))
	var img image.Image
	err := ImportGate.RunWait(ctx, formulaCropTimeout, nil, func(bctx context.Context) error {
		began := time.Now()
		defer func() { *spent += time.Since(began) }()
		body, rerr := runFormulaCrop(bctx, exe, pdftocairoPageArgs(in, root, page), dir, root+".tif")
		if rerr != nil {
			return rerr
		}
		img, rerr = tiff.Decode(bytes.NewReader(body))
		if rerr != nil {
			return fmt.Errorf("pdftocairo drew page %d as no picture Nib reads: %w", page, rerr)
		}
		if b := img.Bounds(); abs(b.Dx()-pw) > 1 || abs(b.Dy()-ph) > 1 {
			img = nil
			return fmt.Errorf("pdftocairo drew page %d %dx%d, not the %dx%d its map says", page, b.Dx(), b.Dy(), pw, ph)
		}
		return nil
	})
	_ = os.Remove(root + ".tif")
	return img, err
}

// cutPNG cuts the rectangle x, y, w, h from a page drawn whole, clamped to the picture as pdftocairo clamps its own crop
// at the page's edge, and encodes it as a PNG; ok is false when nothing of the rectangle is on the picture. cw and ch
// are the cut's own size.
func cutPNG(page image.Image, x, y, w, h int) (body []byte, cw, ch int, ok bool) {
	r := image.Rect(x, y, x+w, y+h).Intersect(page.Bounds())
	sub, can := page.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !can || r.Empty() {
		return nil, 0, 0, false
	}
	w, h = r.Dx(), r.Dy()
	var b bytes.Buffer
	if err := png.Encode(&b, sub.SubImage(r)); err != nil {
		return nil, 0, 0, false
	}
	return b.Bytes(), w, h, true
}

// runFormulaCrop starts pdftocairo for one crop under the converters' environment, registered and watched as every
// converter is (`runConvertPick`), and reads the PNG it was told to write.
func runFormulaCrop(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
	if formulaCropRun != nil {
		return formulaCropRun(ctx, exe, args, dir, out)
	}
	return runPdftocairoCrop(ctx, exe, args, dir, out)
}

// runPdftocairoCrop is the real step behind runFormulaCrop (a test that counts calls still runs it).
func runPdftocairoCrop(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = toolEnv(os.Environ(), dir.Path())
	return runConvertPick(ctx, cmd, func() string { return out }, "pdftocairo", dir)
}

// userUnitOf is a page's /UserUnit (a page's own key, never inherited), or 1. Neither pdftocairo nor Nib's page reading
// scales pixels or fractions by it (measured 2026-12-08); it enters only a size in points.
func userUnitOf(ctx *model.Context, pg pdfread.Page) float64 {
	if pg.Dict == nil {
		return 1
	}
	v, ok := pg.Dict["UserUnit"]
	if !ok {
		return 1
	}
	o, err := ctx.Dereference(v)
	if err != nil {
		return 1
	}
	var u float64
	switch n := o.(type) {
	case types.Integer:
		u = float64(n)
	case types.Float:
		u = float64(n)
	}
	if !(u > 0) || math.IsInf(u, 0) {
		return 1
	}
	return u
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
