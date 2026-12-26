package pdfops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nib/internal/docmodel"
	"nib/internal/tempdir"
	"nib/internal/testpdf"

	"golang.org/x/image/tiff"
)

// cropFixture is one page drawing one black box at (x, y, w, h) in user space, under the page keys given (a crop box,
// /Rotate, /UserUnit).
func cropFixture(pageKeys string, x, y, w, h int) []byte {
	content := fmt.Sprintf("0 g %d %d %d %d re f\n", x, y, w, h)
	return testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] " + pageKeys + " /Resources << >> /Contents 4 0 R >>",
		4: fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	})
}

// boxRequest reads the box the fixture draws as the page map reads it — the same displayed-page fractions the export's
// regions are in — and asks for it with pad (a fraction of the page) all round.
func boxRequest(t *testing.T, pdf []byte, pad float64) (FormulaRequest, MapRect) {
	t.Helper()
	m, err := MapPage(pdf, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Shapes {
		if s.Filled {
			r := MapRect{s.Rect[0] - pad, s.Rect[1] - pad, s.Rect[2] + pad, s.Rect[3] + pad}
			return FormulaRequest{Page: 1, Rect: r, Baseline: r[3], Display: true}, s.Rect
		}
	}
	t.Fatalf("the fixture's box is not on the page map: %+v", m.Shapes)
	return FormulaRequest{}, MapRect{}
}

func exportPagesOf(t *testing.T, pdf []byte) []ExportPage {
	t.Helper()
	d, err := ExportRead(context.Background(), pdf, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d.Pages
}

func darkAt(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return (r+g+b)/3 < 0x4000
}

// TestTheCropDoorCutsTheDisplayedPage — D6's three geometry fixtures through the real pdftocairo: an offset crop box,
// /Rotate 90, and /UserUnit 2. The box the page draws is asked for with a margin round it: the picture must hold the
// box dark in its middle and the margin light at its corners, at the pixel size the fractions say — so a crop framed by
// the media box, or turned the other way, cuts white paper.
func TestTheCropDoorCutsTheDisplayedPage(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	cases := []struct {
		name, keys string
		x, y, w, h int
		unit       float64
	}{
		{"offset crop box", "/CropBox [100 200 400 600]", 150, 300, 100, 40, 1},
		{"rotate 90", "/Rotate 90", 150, 300, 100, 40, 1},
		{"rotate 90 with offset crop box", "/CropBox [100 200 400 600] /Rotate 90", 150, 300, 100, 40, 1},
		{"user unit 2", "/UserUnit 2", 150, 300, 100, 40, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pdf := cropFixture(c.keys, c.x, c.y, c.w, c.h)
			pages := exportPagesOf(t, pdf)
			if len(pages) != 1 || pages[0].UserUnit != c.unit {
				t.Fatalf("stimulus: the page reads /UserUnit %v, want %v", pages[0].UserUnit, c.unit)
			}
			rq, box := boxRequest(t, pdf, 0.02)
			turned := strings.Contains(c.keys, "Rotate 90")
			if bw, bh := box[2]-box[0], box[3]-box[1]; turned != (bh*pages[0].Height > bw*pages[0].Width) {
				t.Fatalf("stimulus: the box %v reads %s on the displayed page", box, map[bool]string{true: "tall", false: "wide"}[!turned])
			}
			got, err := CropFormulas(context.Background(), pdf, pages, []FormulaRequest{rq})
			if err != nil || len(got) != 1 {
				t.Fatalf("CropFormulas: %v, %d answers", err, len(got))
			}
			cr := got[0]
			if cr.Outcome != docmodel.MathOutcomePicture {
				t.Fatalf("outcome %s/%s, want a picture", cr.Outcome, cr.Cause)
			}
			img, err := png.Decode(bytes.NewReader(cr.Data))
			if err != nil {
				t.Fatal(err)
			}
			_, _, wantW, wantH, _ := cropPixels(rq.Rect, pages[0].Width, pages[0].Height)
			if b := img.Bounds(); b.Dx() != wantW || b.Dy() != wantH || cr.Width != wantW || cr.Height != wantH {
				t.Errorf("picture %dx%d (said %dx%d), want %dx%d", b.Dx(), b.Dy(), cr.Width, cr.Height, wantW, wantH)
			}
			b := img.Bounds()
			if !darkAt(img, b.Dx()/2, b.Dy()/2) {
				t.Errorf("the middle of the picture is not the box: the crop is not where the page draws it")
			}
			for _, p := range [][2]int{{1, 1}, {b.Dx() - 2, 1}, {1, b.Dy() - 2}, {b.Dx() - 2, b.Dy() - 2}} {
				if darkAt(img, p[0], p[1]) {
					t.Errorf("corner %v is dark: the crop is off the box's place", p)
				}
			}
			// Size in points: pixels at 300 dpi, times /UserUnit — the box's own size plus the margin.
			wantPt := float64(cr.Width) * 72 / 300 * c.unit
			if math.Abs(cr.WidthPt-wantPt) > 1e-9 || math.Abs(cr.HeightPt-float64(cr.Height)*72/300*c.unit) > 1e-9 {
				t.Errorf("size %.3f x %.3f pt, want %.3f wide", cr.WidthPt, cr.HeightPt, wantPt)
			}
			boxW := float64(c.w)
			if turned {
				boxW = float64(c.h)
			}
			if lo, hi := boxW*c.unit, (boxW+0.04*pages[0].Width+2)*c.unit; cr.WidthPt < lo || cr.WidthPt > hi {
				t.Errorf("width %.2f pt, want between %.2f and %.2f (the box's own width in points, and its margin)", cr.WidthPt, lo, hi)
			}
		})
	}
}

// TestAnInlineFormulaIsLoweredByItsDepth: the depth is the region's bottom less the baseline, in points (× /UserUnit),
// and a display has none.
func TestAnInlineFormulaIsLoweredByItsDepth(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	for _, unit := range []float64{1, 2} {
		keys := ""
		if unit == 2 {
			keys = "/UserUnit 2"
		}
		pdf := cropFixture(keys, 150, 300, 100, 40)
		pages := exportPagesOf(t, pdf)
		rq, _ := boxRequest(t, pdf, 0.01)
		inline := rq
		inline.Display, inline.Baseline = false, rq.Rect[3]-0.01
		rq.Baseline = inline.Baseline // a display standing on the same line still has no depth
		if rq.Rect[3]-inline.Baseline <= 0 {
			t.Fatal("stimulus: the baseline is not above the region's bottom")
		}
		got, err := CropFormulas(context.Background(), pdf, pages, []FormulaRequest{inline, rq})
		if err != nil {
			t.Fatal(err)
		}
		want := 0.01 * pages[0].Height * unit
		if math.Abs(got[0].DepthPt-want) > 1e-6 {
			t.Errorf("unit %v: inline depth %.4f pt, want %.4f", unit, got[0].DepthPt, want)
		}
		if got[1].DepthPt != 0 {
			t.Errorf("a display has a depth: %v", got[1].DepthPt)
		}
	}
}

// perCropOnly keeps every page below the count at which a page is drawn whole, for the tests of one process a crop.
func perCropOnly(t *testing.T) {
	old := formulaPageCount
	formulaPageCount = 1 << 30
	t.Cleanup(func() { formulaPageCount = old })
}

// stubCrop installs a crop step that records its calls and answers with answer(i).
func stubCrop(t *testing.T, answer func(i int) ([]byte, error)) *[][]string {
	t.Helper()
	withFakeTool(t, "exit 0")
	perCropOnly(t)
	var mu sync.Mutex
	var calls [][]string
	formulaCropRun = func(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
		mu.Lock()
		i := len(calls)
		calls = append(calls, args)
		mu.Unlock()
		return answer(i)
	}
	t.Cleanup(func() { formulaCropRun = nil })
	return &calls
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.Black)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func causes(cs []FormulaCrop) string {
	var w []string
	for _, c := range cs {
		if c.Outcome == docmodel.MathOutcomePicture {
			w = append(w, "picture")
		} else {
			w = append(w, c.Cause)
		}
	}
	return strings.Join(w, ",")
}

func fourRequests() []FormulaRequest {
	r := FormulaRequest{Page: 1, Rect: MapRect{0.1, 0.1, 0.2, 0.15}, Baseline: 0.14}
	return []FormulaRequest{r, r, r, r}
}

func cropPage() []ExportPage { return []ExportPage{{Page: 1, Width: 612, Height: 792, UserUnit: 1}} }

// TestTheCropDoorUsesOneDirectoryAndOneCopy: per export one temp dir and one in.pdf, every crop reading it.
func TestTheCropDoorUsesOneDirectoryAndOneCopy(t *testing.T) {
	pic := tinyPNG(t)
	calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
	if err != nil || causes(got) != "picture,picture,picture,picture" {
		t.Fatalf("%v %s", err, causes(got))
	}
	if len(*calls) != 4 {
		t.Fatalf("stimulus: %d crops asked, want 4", len(*calls))
	}
	in := (*calls)[0][len((*calls)[0])-2]
	if filepath.Base(in) != "in.pdf" {
		t.Fatalf("the input is %s", in)
	}
	for _, a := range *calls {
		if a[len(a)-2] != in {
			t.Errorf("a crop read %s, not the export's one copy %s", a[len(a)-2], in)
		}
	}
	if _, err := os.Stat(in); !os.IsNotExist(err) {
		t.Errorf("the export's directory outlived it: %v", err)
	}
}

// TestTheCropDoorSplitsItsErrors — one case per class (D6's error split): the export's context and Nib's shutdown end the
// export; every other failure is that formula's counted cause, and the next formula is still asked.
func TestTheCropDoorSplitsItsErrors(t *testing.T) {
	pic := tinyPNG(t)
	for _, c := range []struct {
		name  string
		err   error
		body  []byte
		want  string // causes, or "error"
		isErr error
	}{
		{"over memory", ErrConverterOverMemory, nil, "over-memory,picture,picture,picture", nil},
		{"too large", ErrConvertedTooLarge, nil, "too-large,picture,picture,picture", nil},
		{"failed", errors.New("pdftocairo could not convert this document: exit status 1"), nil, "tool-failed,picture,picture,picture", nil},
		{"undecodable", nil, []byte("not a picture"), "tool-failed,picture,picture,picture", nil},
		{"shutting down", ErrShuttingDown, nil, "error", ErrShuttingDown},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls := stubCrop(t, func(i int) ([]byte, error) {
				if i == 0 {
					return c.body, c.err
				}
				return pic, nil
			})
			got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
			if len(*calls) == 0 {
				t.Fatal("stimulus: the tool was never asked")
			}
			if c.isErr != nil {
				if !errors.Is(err, c.isErr) || got != nil {
					t.Fatalf("got %v (%d answers), want the export ended with %v", err, len(got), c.isErr)
				}
				return
			}
			if err != nil || causes(got) != c.want {
				t.Fatalf("got %v %q, want %q", err, causes(got), c.want)
			}
		})
	}
}

// TestACancelledExportIsNotAFailedFormula: the export's context ending mid-crop ends the export with the context's
// error — runConvertPick words a kill as "could not convert", so the door asks the context first.
func TestACancelledExportIsNotAFailedFormula(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := stubCrop(t, func(i int) ([]byte, error) {
		cancel()
		return nil, errors.New("pdftocairo could not convert this document: signal: killed")
	})
	// One request, so no later formula's own check of the context can stand in for the door's check after the crop.
	got, err := CropFormulas(ctx, []byte("%PDF-x"), cropPage(), fourRequests()[:1])
	if len(*calls) != 1 {
		t.Fatalf("stimulus: %d crops asked, want 1", len(*calls))
	}
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("got %v %q, want the context's error and no answers", err, causes(got))
	}
}

// TestThreeFailuresStopTheTool — the stub pdftocairo that exits 1 (the `Render.failed` red proof): K = 3 failures in a
// row, then the rest are counted tool-stopped and the tool is not started again.
func TestThreeFailuresStopTheTool(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	withFakeTool(t, "echo x >> '"+log+"'\nexit 1")
	perCropOnly(t)
	reqs := append(fourRequests(), fourRequests()...)
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), reqs)
	b, _ := os.ReadFile(log)
	if n := strings.Count(string(b), "x"); n != formulaCropStopAfter {
		t.Fatalf("stimulus: the stub ran %d times, want %d", n, formulaCropStopAfter)
	}
	if want := "tool-failed,tool-failed,tool-failed,tool-stopped,tool-stopped,tool-stopped,tool-stopped,tool-stopped"; err != nil || causes(got) != want {
		t.Fatalf("got %v %q, want %q", err, causes(got), want)
	}
}

// TestACutResetsTheFailureCount: K counts failures IN A ROW — two failures, a picture, two more failures and the
// tool is still asked; six processes, no tool-stopped.
func TestACutResetsTheFailureCount(t *testing.T) {
	pic, fail := tinyPNG(t), errors.New("exit status 1")
	calls := stubCrop(t, func(i int) ([]byte, error) {
		if i == 2 || i == 5 {
			return pic, nil
		}
		return nil, fail
	})
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
	if want := "tool-failed,tool-failed,picture,tool-failed,tool-failed,picture"; err != nil || causes(got) != want || len(*calls) != 6 {
		t.Fatalf("got %v %q after %d processes, want %q after 6", err, causes(got), len(*calls), want)
	}
}

// TestAStoppedToolDrawsNoBusyPage: K failures on a quiet page, then a busy page — the page is not drawn whole (no
// fourth process) and its regions are tool-stopped.
func TestAStoppedToolDrawsNoBusyPage(t *testing.T) {
	calls := stubCrop(t, func(int) ([]byte, error) { return nil, errors.New("exit status 1") })
	formulaPageCount = 5
	reqs := append(busyRequests(1, 3), busyRequests(2, 5)...)
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1), smallPage(2)}, reqs)
	want := "tool-failed,tool-failed,tool-failed,tool-stopped,tool-stopped,tool-stopped,tool-stopped,tool-stopped"
	if err != nil || causes(got) != want || len(*calls) != formulaCropStopAfter {
		t.Fatalf("got %v %q after %d processes, want %q after %d", err, causes(got), len(*calls), want, formulaCropStopAfter)
	}
}

// TestASlowCropIsStoppedAtItsDeadline: a pdftocairo that never ends is killed at the per-crop deadline and counted
// tool-failed; the export goes on.
func TestASlowCropIsStoppedAtItsDeadline(t *testing.T) {
	withFakeTool(t, "while :; do :; done")
	old := formulaCropTimeout
	formulaCropTimeout = 300 * time.Millisecond
	t.Cleanup(func() { formulaCropTimeout = old })
	start := time.Now()
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests()[:1])
	if el := time.Since(start); el < formulaCropTimeout {
		t.Fatalf("stimulus: the crop ended in %s, before its deadline", el)
	} else if el > 10*formulaCropTimeout {
		t.Fatalf("the crop ran %s: not stopped at its %s deadline", el, formulaCropTimeout)
	}
	if err != nil || causes(got) != "tool-failed" {
		t.Fatalf("got %v %q, want tool-failed", err, causes(got))
	}
}

// TestNoToolIsCountedAltText: with pdftocairo on no path every formula is the floor, cause no-tool, and no error.
func TestNoToolIsCountedAltText(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	forgetPdftocairo()
	t.Cleanup(forgetPdftocairo)
	if PdftocairoAvailable() {
		t.Fatal("stimulus: pdftocairo is still found")
	}
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
	if err != nil || causes(got) != "no-tool,no-tool,no-tool,no-tool" {
		t.Fatalf("got %v %q", err, causes(got))
	}
}

// TestTheCropDoorsBudgets: the pixel cap is asked before the tool; the bytes the figures carry come off the total first;
// the count and the time of the export's budget, each past which the rest are over-export-budget.
func TestTheCropDoorsBudgets(t *testing.T) {
	pic := tinyPNG(t)
	// set lowers a limit for the subtest that asks, restored when THAT subtest ends: on the parent's t the count
	// subtest's limit of 2 was still set in the time subtest, which then met its want by the count (redproof).
	set := func(t *testing.T, p *int, v int) {
		old := *p
		*p = v
		t.Cleanup(func() { *p = old })
	}
	t.Run("pixels", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
		reqs := fourRequests()
		reqs[1].Rect = MapRect{0, 0, 1, 1} // a whole page at 300 dpi: 8.4 MP
		if _, _, w, h, _ := cropPixels(reqs[1].Rect, 612, 792); w*h <= formulaCropPixels {
			t.Fatal("stimulus: the big request is within the cap")
		}
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), reqs)
		if err != nil || causes(got) != "picture,over-pixels,picture,picture" || len(*calls) != 3 {
			t.Fatalf("got %v %q after %d calls", err, causes(got), len(*calls))
		}
	})
	t.Run("figures first", func(t *testing.T) {
		stubCrop(t, func(int) ([]byte, error) { return pic, nil })
		pages := cropPage()
		pages[0].Figures = []ExportFigure{{Data: make([]byte, 1000)}}
		old := exportImageTotal
		exportImageTotal = 1000 + int64(len(pic)) + 1 // room for the figure and one formula
		t.Cleanup(func() { exportImageTotal = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), pages, fourRequests())
		if err != nil || causes(got) != "picture,over-budget,over-budget,over-budget" {
			t.Fatalf("got %v %q", err, causes(got))
		}
		if len(pages[0].Figures[0].Data) != 1000 {
			t.Fatal("the figure was displaced")
		}
	})
	t.Run("count", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
		set(t, &formulaCropCount, 2)
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
		if err != nil || causes(got) != "picture,picture,over-export-budget,over-export-budget" || len(*calls) != 2 {
			t.Fatalf("got %v %q after %d calls", err, causes(got), len(*calls))
		}
	})
	t.Run("time", func(t *testing.T) {
		// One crop takes longer than the whole wall: a sleep lasts AT LEAST its duration, so the first crop always runs
		// (nothing is spent before it) and always spends the budget, however loaded the machine. Two crops inside the
		// wall would hang the answer on the scheduler's overshoot.
		stubCrop(t, func(int) ([]byte, error) { time.Sleep(60 * time.Millisecond); return pic, nil })
		old := formulaCropWall
		formulaCropWall = 50 * time.Millisecond
		t.Cleanup(func() { formulaCropWall = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
		if err != nil || causes(got) != "picture,over-export-budget,over-export-budget,over-export-budget" {
			t.Fatalf("got %v %q", err, causes(got))
		}
	})
}

// TestAWaitForASlotIsNeverACause: the converters' slots held elsewhere for longer than the export's whole time budget —
// the crops wait and are still cut, because a wait is not counted (D6's queue pin).
func TestAWaitForASlotIsNeverACause(t *testing.T) {
	pic := tinyPNG(t)
	stubCrop(t, func(int) ([]byte, error) { return pic, nil })
	old := formulaCropWall
	formulaCropWall = 100 * time.Millisecond
	t.Cleanup(func() { formulaCropWall = old })
	var held []func()
	for range 2 {
		rel, err := ImportGate.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, rel)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		for _, r := range held {
			r()
		}
	}()
	start := time.Now()
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
	if el := time.Since(start); el < 250*time.Millisecond {
		t.Fatalf("stimulus: the export did not wait for a slot (%s)", el)
	}
	if err != nil || causes(got) != "picture,picture,picture,picture" {
		t.Fatalf("got %v %q", err, causes(got))
	}
}

// smallPage is a page 61.2 by 79.2 points — 255 by 330 pixels at 300 dpi — so a stub can draw it whole cheaply.
func smallPage(n int) ExportPage { return ExportPage{Page: n, Width: 61.2, Height: 79.2, UserUnit: 1} }

// drawnPage is a picture of a small page with a different colour at every pixel, so a cut from the wrong place differs.
func drawnPage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 255, 330))
	for y := range 330 {
		for x := range 255 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	return img
}

func pageTIFF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := tiff.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func isPageDraw(args []string) bool { return len(args) > 0 && args[0] == "-tiff" }

// busyRequests is n regions of page p, each a different rectangle.
func busyRequests(p, n int) []FormulaRequest {
	var rs []FormulaRequest
	for i := range n {
		f := 0.05 * float64(i)
		rs = append(rs, FormulaRequest{Page: p, Rect: MapRect{0.1 + f/2, 0.1 + f, 0.3 + f, 0.18 + f}, Baseline: 0.16 + f})
	}
	return rs
}

// samePixels reports whether a decoded PNG is the rectangle x, y, w, h of page, pixel for pixel.
func samePixels(t *testing.T, data []byte, page image.Image, x, y, w, h int) bool {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != w || b.Dy() != h {
		return false
	}
	for yy := range h {
		for xx := range w {
			r1, g1, b1, a1 := img.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
			r2, g2, b2, a2 := page.At(page.Bounds().Min.X+x+xx, page.Bounds().Min.Y+y+yy).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}

// TestABusyPageIsDrawnOnce — a page with formulaPageCount regions or more is drawn whole by ONE process, in the page
// frame's spelling, and every region is cut from it in memory at the place and size a crop would have; a page with
// fewer is cut one process a region.
func TestABusyPageIsDrawnOnce(t *testing.T) {
	page := drawnPage()
	whole := pageTIFF(t, page)
	pic := tinyPNG(t)
	calls := stubCrop(t, func(int) ([]byte, error) { return whole, nil })
	formulaPageCount = 5
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || !isPageDraw((*calls)[0]) {
		t.Fatalf("%d processes for a page of 6 regions (%v), want one drawing the page", len(*calls), *calls)
	}
	if want := pdftocairoPageArgs("IN", "OUT", 1); strings.Join((*calls)[0][:len(want)-2], " ") != strings.Join(want[:len(want)-2], " ") {
		t.Errorf("page drawn with %v, want the frame %v", (*calls)[0], want)
	}
	for i, rq := range busyRequests(1, 6) {
		x, y, w, h, _ := cropPixels(rq.Rect, 61.2, 79.2)
		c := got[i]
		if c.Outcome != docmodel.MathOutcomePicture || c.Width != w || c.Height != h || !samePixels(t, c.Data, page, x, y, w, h) {
			t.Errorf("region %d: %s/%s %dx%d, want the page's pixels at %d,%d %dx%d", i, c.Outcome, c.Cause, c.Width, c.Height, x, y, w, h)
		}
		if math.Abs(c.WidthPt-float64(w)*72/300) > 1e-9 || math.Abs(c.DepthPt-(rq.Rect[3]-rq.Baseline)*79.2) > 1e-9 {
			t.Errorf("region %d: %.3f pt wide, %.3f deep", i, c.WidthPt, c.DepthPt)
		}
	}
	*calls = nil
	formulaCropRun = func(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
		*calls = append(*calls, args)
		return pic, nil
	}
	got, err = CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 4))
	if err != nil || causes(got) != "picture,picture,picture,picture" || len(*calls) != 4 || isPageDraw((*calls)[0]) {
		t.Fatalf("a page of 4 regions: %v %q, %d processes", err, causes(got), len(*calls))
	}
}

// TestPagesAreDrawnOnceInAnyOrder — regions asked page 1, 2, 1, 2 … (a structure tree's order) still draw each page
// once, and the answers stay in the order asked.
func TestPagesAreDrawnOnceInAnyOrder(t *testing.T) {
	page := drawnPage()
	whole := pageTIFF(t, page)
	calls := stubCrop(t, func(int) ([]byte, error) { return whole, nil })
	formulaPageCount = 5
	a, b := busyRequests(1, 5), busyRequests(2, 5)
	var reqs []FormulaRequest
	for i := range 5 {
		reqs = append(reqs, a[i], b[i])
	}
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1), smallPage(2)}, reqs)
	if err != nil || len(*calls) != 2 {
		t.Fatalf("%v; %d processes for two busy pages asked in turn, want 2", err, len(*calls))
	}
	for i, rq := range reqs {
		x, y, w, h, _ := cropPixels(rq.Rect, 61.2, 79.2)
		if !samePixels(t, got[i].Data, page, x, y, w, h) {
			t.Errorf("answer %d is not its own region", i)
		}
	}
}

// TestAFailedPageDrawingCutsOneByOne — a page drawing that fails counts towards K and its regions are then cut one
// process each; one that is over memory or too large is not a tool failure; a page over formulaPagePixels is never
// drawn whole; a page drawn smaller than its map is no picture to cut from.
func TestAFailedPageDrawingCutsOneByOne(t *testing.T) {
	pic := tinyPNG(t)
	fail := errors.New("exit status 1")
	t.Run("fails then crops", func(t *testing.T) {
		calls := stubCrop(t, func(i int) ([]byte, error) {
			if i == 0 {
				return nil, fail
			}
			return pic, nil
		})
		formulaPageCount = 5
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
		if err != nil || causes(got) != "picture,picture,picture,picture,picture,picture" || len(*calls) != 7 || !isPageDraw((*calls)[0]) || isPageDraw((*calls)[1]) {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
	t.Run("counts towards K", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return nil, fail })
		formulaPageCount = 5
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
		if err != nil || causes(got) != "tool-failed,tool-failed,tool-stopped,tool-stopped,tool-stopped,tool-stopped" || len(*calls) != formulaCropStopAfter {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
	for name, cause := range map[string]error{"over memory": ErrConverterOverMemory, "too large": ErrConvertedTooLarge} {
		t.Run(name+" is no tool failure", func(t *testing.T) {
			calls := stubCrop(t, func(i int) ([]byte, error) {
				if i == 0 {
					return nil, cause
				}
				return nil, fail
			})
			formulaPageCount = 5
			got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
			if err != nil || causes(got) != "tool-failed,tool-failed,tool-failed,tool-stopped,tool-stopped,tool-stopped" || len(*calls) != 1+formulaCropStopAfter {
				t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
			}
		})
	}
	t.Run("a failed drawing that reaches K", func(t *testing.T) {
		// Two crops fail on a quiet page; the busy page's drawing is the third failure, so none of its regions is cut.
		calls := stubCrop(t, func(int) ([]byte, error) { return nil, fail })
		formulaPageCount = 5
		reqs := append(busyRequests(1, 2), busyRequests(2, 5)...)
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1), smallPage(2)}, reqs)
		want := "tool-failed,tool-failed," + strings.Repeat("tool-stopped,", 4) + "tool-stopped"
		if err != nil || causes(got) != want || len(*calls) != 3 {
			t.Fatalf("%v %q after %d processes, want %q", err, causes(got), len(*calls), want)
		}
	})
	t.Run("shutting down", func(t *testing.T) {
		pic := tinyPNG(t)
		stubCrop(t, func(i int) ([]byte, error) {
			if i == 0 {
				return nil, ErrShuttingDown
			}
			return pic, nil
		})
		formulaPageCount = 5
		if _, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5)); !errors.Is(err, ErrShuttingDown) {
			t.Fatalf("a page drawing stopped by the shutdown answered %v", err)
		}
	})
	t.Run("a drawn page ends a run of failures", func(t *testing.T) {
		whole := pageTIFF(t, drawnPage())
		calls := stubCrop(t, func(i int) ([]byte, error) {
			if i == 2 {
				return whole, nil
			}
			return nil, fail
		})
		formulaPageCount = 5
		reqs := append(busyRequests(1, 2), busyRequests(2, 5)...)
		reqs = append(reqs, busyRequests(3, 2)...)
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1), smallPage(2), smallPage(3)}, reqs)
		want := "tool-failed,tool-failed,picture,picture,picture,picture,picture,tool-failed,tool-failed"
		if err != nil || causes(got) != want || len(*calls) != 5 {
			t.Fatalf("%v %q after %d processes, want %q", err, causes(got), len(*calls), want)
		}
	})
	t.Run("over the page pixel cap", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
		formulaPageCount = 5
		old := formulaPagePixels
		formulaPagePixels = 255*330 - 1
		t.Cleanup(func() { formulaPagePixels = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 6))
		if err != nil || causes(got) != "picture,picture,picture,picture,picture,picture" || len(*calls) != 6 || isPageDraw((*calls)[0]) {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
	t.Run("drawn smaller than its map", func(t *testing.T) {
		// A picture that is not the page the map describes is a failed drawing: the regions are cut by the tool.
		small := pageTIFF(t, image.NewRGBA(image.Rect(0, 0, 40, 40)))
		calls := stubCrop(t, func(i int) ([]byte, error) {
			if i == 0 {
				return small, nil
			}
			return pic, nil
		})
		formulaPageCount = 5
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5))
		if err != nil || causes(got) != "picture,picture,picture,picture,picture" || len(*calls) != 6 || !isPageDraw((*calls)[0]) {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
	t.Run("a failed drawing spends a process", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return nil, ErrConverterOverMemory })
		formulaPageCount = 5
		old := formulaCropCount
		formulaCropCount = 1
		t.Cleanup(func() { formulaCropCount = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5))
		if want := strings.TrimSuffix(strings.Repeat("over-export-budget,", 5), ","); err != nil || causes(got) != want || len(*calls) != 1 {
			t.Fatalf("%v %q after %d processes, want %q after 1", err, causes(got), len(*calls), want)
		}
	})
	t.Run("cancelled while drawing", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		calls := stubCrop(t, func(int) ([]byte, error) { cancel(); return nil, errors.New("signal: killed") })
		formulaPageCount = 5
		got, err := CropFormulas(ctx, []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5))
		if !errors.Is(err, context.Canceled) || got != nil || len(*calls) != 1 {
			t.Fatalf("a cancelled drawing: %v, %d answers after %d processes", err, len(got), len(*calls))
		}
	})
	t.Run("not a picture", func(t *testing.T) {
		// A PNG where a TIFF was asked for is a failed drawing (one towards K); the crops that follow fail too.
		calls := stubCrop(t, func(i int) ([]byte, error) {
			if i == 0 {
				return pic, nil
			}
			return nil, fail
		})
		formulaPageCount = 5
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5))
		if err != nil || causes(got) != "tool-failed,tool-failed,tool-stopped,tool-stopped,tool-stopped" || len(*calls) != formulaCropStopAfter {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
}

// TestADrawnPageKeepsTheBudgets — a page drawn whole is ONE process against the count, and its cuts are held to the
// export's byte budget as crops are.
func TestADrawnPageKeepsTheBudgets(t *testing.T) {
	page := drawnPage()
	whole := pageTIFF(t, page)
	t.Run("count", func(t *testing.T) {
		calls := stubCrop(t, func(int) ([]byte, error) { return whole, nil })
		formulaPageCount = 5
		old := formulaCropCount
		formulaCropCount = 1
		t.Cleanup(func() { formulaCropCount = old })
		reqs := append(busyRequests(1, 6), busyRequests(2, 5)...)
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1), smallPage(2)}, reqs)
		want := "picture,picture,picture,picture,picture,picture," + strings.Repeat("over-export-budget,", 4) + "over-export-budget"
		if err != nil || causes(got) != want || len(*calls) != 1 {
			t.Fatalf("%v %q after %d processes", err, causes(got), len(*calls))
		}
	})
	t.Run("time", func(t *testing.T) {
		// The drawing's own time is spent: past the wall clock the page's other regions are not cut.
		stubCrop(t, func(int) ([]byte, error) { time.Sleep(60 * time.Millisecond); return whole, nil })
		formulaPageCount = 5
		old := formulaCropWall
		formulaCropWall = 50 * time.Millisecond
		t.Cleanup(func() { formulaCropWall = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, busyRequests(1, 5))
		if want := "picture," + strings.Repeat("over-export-budget,", 3) + "over-export-budget"; err != nil || causes(got) != want {
			t.Fatalf("%v %q, want %q", err, causes(got), want)
		}
	})
	t.Run("bytes", func(t *testing.T) {
		stubCrop(t, func(int) ([]byte, error) { return whole, nil })
		formulaPageCount = 5
		rq := busyRequests(1, 5)
		x, y, w, h, _ := cropPixels(rq[0].Rect, 61.2, 79.2)
		first, _, _, _ := cutPNG(page, x, y, w, h)
		old := exportImageTotal
		exportImageTotal = int64(len(first)) + 1
		t.Cleanup(func() { exportImageTotal = old })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, rq)
		if err != nil || causes(got) != "picture,over-budget,over-budget,over-budget,over-budget" {
			t.Fatalf("%v %q", err, causes(got))
		}
	})
}

// TestABusyPageIsCutAsItsCropsAre — the real pdftocairo on D6's geometry fixtures (offset crop box, /Rotate 90,
// /UserUnit 2): five regions cut from the page drawn once are the five crops pdftocairo cuts itself — size, points and
// pixels — and the page took one process.
func TestABusyPageIsCutAsItsCropsAre(t *testing.T) {
	skipNoPdftocairo(t)
	forgetPdftocairo()
	for _, keys := range []string{"/CropBox [100 200 400 600]", "/Rotate 90", "/CropBox [100 200 400 600] /Rotate 90", "/UserUnit 2"} {
		t.Run(keys, func(t *testing.T) {
			pdf := cropFixture(keys, 150, 300, 100, 40)
			pages := exportPagesOf(t, pdf)
			rq, _ := boxRequest(t, pdf, 0.02)
			var reqs []FormulaRequest
			for i := range 5 {
				r := rq
				d := 0.01 * float64(i)
				r.Rect = MapRect{rq.Rect[0] + d, rq.Rect[1] - d, rq.Rect[2] + d/2, rq.Rect[3] + d}
				reqs = append(reqs, r)
			}
			old := formulaPageCount
			t.Cleanup(func() { formulaPageCount = old; formulaCropRun = nil })
			formulaPageCount = 1 << 30
			one, err := CropFormulas(context.Background(), pdf, pages, reqs)
			if err != nil {
				t.Fatal(err)
			}
			formulaPageCount = 5
			var n int
			formulaCropRun = func(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
				n++
				return runPdftocairoCrop(ctx, exe, args, dir, out)
			}
			whole, err := CropFormulas(context.Background(), pdf, pages, reqs)
			if err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("%d processes for a page of five regions, want 1", n)
			}
			for i := range reqs {
				a, b := one[i], whole[i]
				if a.Outcome != docmodel.MathOutcomePicture || b.Outcome != docmodel.MathOutcomePicture {
					t.Fatalf("region %d: %s/%s and %s/%s", i, a.Outcome, a.Cause, b.Outcome, b.Cause)
				}
				if a.Width != b.Width || a.Height != b.Height || a.WidthPt != b.WidthPt || a.HeightPt != b.HeightPt || a.DepthPt != b.DepthPt {
					t.Errorf("region %d: crop %dx%d (%.3fx%.3f pt), cut %dx%d (%.3fx%.3f pt)", i, a.Width, a.Height, a.WidthPt, a.HeightPt, b.Width, b.Height, b.WidthPt, b.HeightPt)
				}
				ia, _ := png.Decode(bytes.NewReader(a.Data))
				if !samePixels(t, b.Data, ia, 0, 0, a.Width, a.Height) {
					t.Errorf("region %d: the cut's pixels are not the crop's", i)
				}
			}
		})
	}
}

// TestARegionAtThePagesEdgeIsCut — a Letter page at 300 dpi is the 2550 by 3300 picture pdftocairo draws, not 3301
// rows (792 × 300/72 is 3300.0000000000005 in float64), and a region touching the bottom and right edges of a busy
// page is cut from the drawn page at its true size; a drawing one row short of the map is still the page, and the cut
// is clamped to it as pdftocairo clamps its own crop (review W3).
func TestARegionAtThePagesEdgeIsCut(t *testing.T) {
	if x, y, w, h, ok := cropPixels(MapRect{0, 0, 1, 1}, 612, 792); !ok || x != 0 || y != 0 || w != 2550 || h != 3300 {
		t.Fatalf("a Letter page is %d,%d %dx%d at 300 dpi, want 0,0 2550x3300", x, y, w, h)
	}
	// A region reaching past the page is clamped to it; a far edge inside a pixel takes that pixel.
	if x, y, w, h, ok := cropPixels(MapRect{0.5, 0.5, 1.5, 1.25}, 612, 792); !ok || x != 1275 || y != 1650 || w != 1275 || h != 1650 {
		t.Errorf("a region past the page's edges is %d,%d %dx%d, want 1275,1650 1275x1650 (clamped)", x, y, w, h)
	}
	if x, y, w, h, ok := cropPixels(MapRect{0, 0, 0.1001, 0.1001}, 612, 792); !ok || x != 0 || y != 0 || w != 256 || h != 331 {
		t.Errorf("a region ending inside a pixel is %d,%d %dx%d, want 0,0 256x331 (far edges outward)", x, y, w, h)
	}
	letter := image.NewGray(image.Rect(0, 0, 2550, 3300))
	for i := range letter.Pix {
		letter.Pix[i] = uint8(i % 251)
	}
	whole := pageTIFF(t, letter)
	calls := stubCrop(t, func(int) ([]byte, error) { return whole, nil })
	formulaPageCount = 5
	var reqs []FormulaRequest
	for i := range 5 {
		f := 0.02 * float64(i)
		reqs = append(reqs, FormulaRequest{Page: 1, Rect: MapRect{0.9 - f, 0.95 - f, 1, 1}, Baseline: 0.99, Display: true})
	}
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{{Page: 1, Width: 612, Height: 792, UserUnit: 1}}, reqs)
	if err != nil || len(*calls) != 1 {
		t.Fatalf("%v after %d processes", err, len(*calls))
	}
	for i, rq := range reqs {
		x0, y0 := int(math.Floor(rq.Rect[0]*2550+1e-6)), int(math.Floor(rq.Rect[1]*3300+1e-6))
		if c := got[i]; c.Outcome != docmodel.MathOutcomePicture || c.Width != 2550-x0 || c.Height != 3300-y0 ||
			!samePixels(t, c.Data, letter, x0, y0, 2550-x0, 3300-y0) {
			t.Errorf("region %d at the edge: %s/%s %dx%d, want the page's pixels %dx%d", i, c.Outcome, c.Cause, c.Width, c.Height, 2550-x0, 3300-y0)
		}
	}
	// One row short: still the page (pdftocairo and the map may round apart by one); the cut is clamped to it.
	short := drawnPage().SubImage(image.Rect(0, 0, 255, 329))
	shortTIFF := pageTIFF(t, short)
	*calls = nil
	formulaCropRun = func(ctx context.Context, exe string, args []string, dir *tempdir.Dir, out string) ([]byte, error) {
		*calls = append(*calls, args)
		return shortTIFF, nil
	}
	edge := busyRequests(1, 5)
	edge[0].Rect = MapRect{0.2, 0.9, 0.4, 1}
	got, err = CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, edge)
	if err != nil || len(*calls) != 1 {
		t.Fatalf("%v after %d processes", err, len(*calls))
	}
	x, y, w, _, _ := cropPixels(edge[0].Rect, 61.2, 79.2)
	if c := got[0]; c.Outcome != docmodel.MathOutcomePicture || c.Width != w || c.Height != 329-y || !samePixels(t, c.Data, short, x, y, w, 329-y) {
		t.Errorf("a region past a drawing one row short: %s/%s %dx%d, want %dx%d clamped", c.Outcome, c.Cause, c.Width, c.Height, w, 329-y)
	}
}

// TestARegionlessFormulaIsNeverCut — a request the read marks NoRegion is answered alt-only, cause no-region, with no
// process and no tool asked, and it does not count towards a page being drawn whole (review W4).
func TestARegionlessFormulaIsNeverCut(t *testing.T) {
	pic := tinyPNG(t)
	calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
	formulaPageCount = 5
	reqs := busyRequests(1, 4)
	for range 3 {
		reqs = append(reqs, FormulaRequest{Page: 1, NoRegion: true})
	}
	got, err := CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, reqs)
	if want := "picture,picture,picture,picture,no-region,no-region,no-region"; err != nil || causes(got) != want || len(*calls) != 4 || isPageDraw((*calls)[0]) {
		t.Fatalf("%v %q after %d processes, want %q after 4 crops", err, causes(got), len(*calls), want)
	}
	t.Setenv("PATH", t.TempDir()) // no pdftocairo at all: the regionless formula still says why it has no picture
	forgetPdftocairo()
	if pdftocairoPath() != "" {
		t.Fatal("stimulus: pdftocairo is still found")
	}
	got, err = CropFormulas(context.Background(), []byte("%PDF-x"), []ExportPage{smallPage(1)}, reqs[3:5])
	if err != nil || causes(got) != "no-tool,no-region" {
		t.Fatalf("no tool: %v %q", err, causes(got))
	}
}

// TestATempDirThatCannotBeMadeIsCounted — a temp root Nib cannot use is no fault of the document's: the export goes on,
// every formula that would have reached the tool counted tool-failed, and no process starts (review W1). Run in a child
// whose TMPDIR holds a Nib root tempdir refuses, because the root is decided once per process.
func TestATempDirThatCannotBeMadeIsCounted(t *testing.T) {
	if os.Getenv("NIB_CROP_TMPCHILD") == "1" {
		pic := tinyPNG(t)
		calls := stubCrop(t, func(int) ([]byte, error) { return pic, nil })
		got, err := CropFormulas(context.Background(), []byte("%PDF-x"), cropPage(), fourRequests())
		if err != nil || causes(got) != "tool-failed,tool-failed,tool-failed,tool-failed" || len(*calls) != 0 {
			t.Fatalf("an unusable temp root: %v %q after %d processes", err, causes(got), len(*calls))
		}
		return
	}
	// The root a symbolic link: tempdir refuses it (ErrUnsafeRoot) and cannot repair it, as it repairs a loose mode.
	tmp := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(tmp, fmt.Sprintf("nib-%d", os.Getuid()))); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestATempDirThatCannotBeMadeIsCounted$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "NIB_CROP_TMPCHILD=1", "TMPDIR="+tmp)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS") {
		t.Fatalf("the child failed: %v\n%s", err, out)
	}
}

// TestACroppedFormulaCarriesItsTypeSizeInPoints is /pending 1024: the picture's answer carries the formula's type size
// as the read measured it in user space, times the page's /UserUnit — the same unit as WidthPt, so a writer's ratio of
// the two is the formula's width in ems of its own type whatever the page's unit. A request with no size answers none.
func TestACroppedFormulaCarriesItsTypeSizeInPoints(t *testing.T) {
	for _, c := range []struct {
		unit, size, want float64
	}{
		{1, 10, 10},
		{2, 10, 20},
		{0, 12, 12}, // no /UserUnit reads as 1
		{1, 0, 0},
	} {
		pg := &ExportPage{Page: 1, Width: 612, Height: 792, UserUnit: c.unit}
		got := pictureOf([]byte("png"), 208, 50, pg, FormulaRequest{Page: 1, Rect: MapRect{0.1, 0.1, 0.2, 0.2}, Baseline: 0.19, Size: c.size})
		if got.EmPt != c.want {
			t.Errorf("unit %v, size %v: EmPt %v, want %v", c.unit, c.size, got.EmPt, c.want)
		}
		if c.size > 0 {
			if em := got.WidthPt / got.EmPt; math.Abs(em-208*72.0/formulaCropDPI/c.size) > 1e-9 {
				t.Errorf("unit %v: the width in ems %v moves with the page's unit", c.unit, em)
			}
		}
	}
}
