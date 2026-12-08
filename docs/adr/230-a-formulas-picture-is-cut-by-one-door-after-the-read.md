# ADR-230 — a formula's picture is cut by one door, after the read, and only the export's own end is an error

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-229 (a formula is a kind in the model; its text is the span's), ADR-185 (the import door: temp
directories through `internal/tempdir`, converters through the gate, the environment allowlist), ADR-205 (pdftocairo for
SVG), ADR-009 (one door).
**Context:** `PLAN-pdf-maths.md` P02.S02b, D6 with its plan-review and external-pass pins, D7's inline-pictures and
size-and-place pins, D8; grill `memory/grills/2026-12-08-p02s02b-crop-door.md`. Until this slice every formula was its
linear text (`alt-only`, `not-asked`). D6's floor is a 300 dpi crop of the formula's region; `ExportPageSVG` re-parses,
copies the whole PDF and allows 60 s on every call, and its error list treats over-memory and too-large as errors — the
opposite of D6.

**Decision.**

1. **One door, after the read.** `pdfops.CropFormulas` (`internal/pdfops/formulacrop.go:151`) cuts every formula picture;
   `read.Pictures` (`internal/docmodel/read/read.go:264`) is its ONE caller and the one summing helper, and `Pictures` is
   called by `read.Read` and the presentation's `slidesOf` only (`TestTheCropDoorHasOneCaller`). Never inside
   `ExportRead`: the fidelity corpus reads through it and starts no process. Per export ONE `tempdir.New("formulacrop")`
   and ONE `in.pdf`, made at the first crop that reaches the tool; page sizes and `/UserUnit` come from the ExportPages
   the caller already read — no second parse. One frame spelling, `pdftocairoFrameArgs` (`:116`), beside
   `pdftocairoArgs`, under its two uses: a crop (`pdftocairoCropArgs`, `:103`: `-png -r 300 -cropbox -f p -l p -x -y -W -H
   -singlefile`) and a page drawn whole (`pdftocairoPageArgs`, `:110`, decision 9). With `-cropbox` the pixel frame is the
   displayed page (crop box, then `/Rotate`), the frame the page map's fractions are in (`cropPixels`, `:125`, clamped and
   rounded outwards). Each crop runs through `ImportGate.RunWait` and `runConvertPick` (registered, memory- and
   size-watched like every converter) under `toolEnv`.
2. **The error split.** The export's own context ending, or `ErrShuttingDown`, is the error and ends the export (the
   route answers nothing to a gone caller and 503 `busy` to a closing Nib, never 422). The door asks the OUTER context
   first, because `runConvertPick` words a kill as "could not convert". Everything else is that formula's counted cause:
   `no-tool`, `tool-failed` (non-zero exit, no output, not a PNG, the per-crop deadline, and — for every formula that
   would have reached the tool — a temp directory or `in.pdf` that could not be made: a full or unusable temp volume is no
   fault of the document's), `over-memory`, `too-large`,
   `over-pixels` (asked before the process starts), `over-budget`, `tool-stopped` (after K = 3 `tool-failed` in a row the
   tool is not started again), `over-export-budget`, `no-region` (decision 5). A wait for a slot is never a cause and is not counted in the time.
3. **Figures first.** The bytes the read's figures carry come off `MaxExportImageTotal` before any formula: a formula
   draws only what the figures left, so a figure that exported before this change is never displaced.
4. **Sizes from the PNG.** A picture's size in points is its own pixels (`image.DecodeConfig`) × 72/300 × the page's
   `/UserUnit` (`userUnitOf`, `:453`; one `pictureOf`, `:372`, for both ways of cutting) — neither pdftocairo nor Nib's page reading scales pixels or fractions by it
   (measured), so it enters only here. An inline formula's depth below its line is the region's bottom less
   `ExportMath.Baseline`, in points; a display has none; on any turned page (90, 180 or 270) the baseline is the
   region's bottom (depth 0, declared).
5. **The region rides a side table, not the model.** `docmodel` stays geometry-free (D7): `read.Read` keeps
   `*docmodel.Math → FormulaRequest` as it builds each page's blocks (`spansAt`, and `withFormulasAt` for a tree formula the
   page's region was given to). A tree formula the join gave NO region is asked for as `NoRegion` and answered alt-only,
   cause `no-region` — never a crop of its element's `Place`, the column-wide box of its lines, whose picture would set
   the prose round the formula again (slice review W4; `MathCauseNoRegion`, counter `NoRegion`) and asks for exactly the formulas the final blocks write
   (`formulasWritten`). `Math` gains `Picture *Image` and `DepthPt`; `Image` gains `WidthPt`/`HeightPt`; `Report.Formulas`
   is `docmodel.FormulaOutcomes`, flat integers whose ONE writer is `Count` (census in the same test).
6. **Pictures only when wanted.** `exportFormats` carries `pictures`: html, epub, docx, odt, pptx ask; md and txt do not,
   and their read starts no process.
7. **Every writer has an inline path.** html/epub: an `<img class="formula">` inside the paragraph, never a `<figure>`,
   alt = the formula's linear text, sized in pt with `vertical-align` by the depth (epub's picture a package member);
   docx: a `wp:inline` drawing run in the current paragraph, extent from points, `w:position` for the depth; odt: an
   `as-char` frame in the current `text:p` under graphic style `Fml` (top measured from the baseline), manifest entry;
   pptx: `p:pic` at the formula's rect and its text not written again in the text box.
8. **The budgets, measured before they were written** (T01, 2026-12-08): the largest corpus book (Stitz–Zeager
   precalculus, 1,094 pp) reads in 10.4 s and holds 34,879 formulas; every one cut serially at the grill's ~0.03 s is
   ~17 min. Whole-export ceiling: its html export with pictures under 10 min. Per-export crop budget: 20,000 crops or
   8 min of crop time (`formulaCropCount`, `formulaCropWall`); per-crop deadline 30 s; pixel cap 4 MP.
   **Measured after (T07, 2026-12-08):** that book's whole html export with pictures took **8 min 12 s** (read and crops
   8 min 12.0 s, the writer 0.36 s; the EPUB writer 1.7 s more), under the 10 min ceiling: 14,513 formulas cut, 20,365
   counted `over-export-budget` (the time bound bound, as written), 1 `over-pixels`. One crop on its densest page (p302)
   0.035 s (median of 7, a 23×47 px picture, 757 bytes). Over the 195 readable documents of the export corpus the figures'
   placeholders are 408 with and without pictures — no figure displaced.
9. **A busy page is drawn once and cut in memory** (D6's whole-export fallback, built on the coordinator's review of the
   T07 result above: the ceiling was met only because the time bound turned 58% of the book's formulas into text).
   Measured before the change (2026-12-08, Stitz–Zeager pp 302/100/600/900, medians of 5): a crop 29–39 ms; a whole page
   at 300 dpi as PNG 0.51–1.00 s (pdftocairo's PNG encoder is nearly all of it), so the PNG crossover is 17–33 formulas
   a page and no count would bring the book under the 8 min budget (~791 s at best); as **uncompressed TIFF** the page
   draws in 70–91 ms, decodes (`x/image/tiff`) in 33–42 ms, and each region is cut and PNG-encoded in ~1 ms — crossover
   3.4–4.4. **`formulaPageCount` = 5** (`:92`): a page with five requests or more is drawn ONCE through the same door
   (`drawPage`, `:392` — `RunWait`, the per-crop deadline, `runConvertPick`, the same error split) and every region is
   cut from it (`cutPNG`, `:419`) under the same pixel cap, byte budget and time budget. The count budget counts
   PROCESSES: a drawn page is one, its cuts none, and a crop after a failed drawing asks the count again. Requests are taken page by page (stable sort, `:224`) so a tree's
   reading order draws a page once; the answers stay in the caller's order. A page past `formulaPagePixels` (20 MP,
   `:95`; Letter at 300 dpi is 8.4 MP) is never drawn whole. **A failed drawing** (non-zero exit, deadline, not a TIFF)
   counts once towards K and its regions are then cut one process each, as a quiet page's are — so a drawing failure
   alone costs no formula; over-memory and too-large drawings fall back the same way without counting towards K; a
   picture that is not the page its map says (more than one pixel off either way) is a failed drawing too. `cropPixels`
   snaps float noise off before it rounds (792 × 300/72 is 3300.0000000000005, and pdftocairo draws Letter 3300 high), and
   `cutPNG` clamps a cut to the drawn picture as pdftocairo clamps its own crop at the page's edge, so a region touching
   the bottom or right edge is cut at its true size (`TestARegionAtThePagesEdgeIsCut`). A cut equals the crop pdftocairo
   makes itself, pixel for pixel, on the offset-crop-box, `/Rotate 90` and `/UserUnit 2` fixtures
   (`TestABusyPageIsCutAsItsCropsAre`); on four real book pages 0–57 pixels of 1,081–9,108 differed at anti-aliased
   edges. **Measured after** (2026-12-08): the book's whole html export with pictures took **3 min 2 s** (read and
   crops 3 min 1.3 s, the writer 0.68 s; EPUB writer 4.2 s more, 161 MB): **34,875 pictures, 0 `over-export-budget`**,
   4 `over-pixels`, under the 10 min ceiling with the budget untouched as the safety net.

**Consequences.** The largest corpus book now fits whole (decision 9); the budget binds only past it, and what it cuts
is counted `over-export-budget`. Declared: a cut's own time (~1 ms) is spent against the time budget but no test can
tell it from the drawing's (the one survivor of the page-path probes). A drawn page is held decoded (~25 MB for Letter)
until the loop leaves its page. A temp root that cannot be used turns every formula into its text, counted
`tool-failed`; nothing says which of the causes it was beyond the count. The header
and the window do not yet say the counts (P02.S03). 
