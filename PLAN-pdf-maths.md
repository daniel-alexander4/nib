# PLAN — read TeX-made PDFs properly, and carry their mathematics into the flowing exports

*Dateline: opened 2026-12-07 from a Hespera hand-off (`~/.claude/projects/-home-dan-repos-hespera/memory/handoff-nib-pdf-math-epub.md`, written 2026-12-06), grilled in Nib the same day against Nib's code, two `/deepdive`s run inside the grill (text decoding and grouping; the model and its writers). Dan approved the grilled plan 2026-12-07 ("go", then "keep going with the plan" after asking why formulas fall back to pictures). Seam inventory: `memory/instruments/pdf-maths-epub.md`. Stage 7 `/plan-review` run 2026-12-07 (hand-off `memory/plan-reviews/2026-12-07.md`): eleven criticals and twenty-three warnings, all adopted by Dan as pins below; remedies naming a mechanism were run against the code before being written; Phase 5 slice audit: 10 slices as committed → 12 with the adopted cuts → 10 after merges. The reviewer wrote the plan, so an external pass is owed (`memory/plan-reviews/2026-12-07-external-brief.md`). Where this plan and the hand-off differ, the plan wins.*

**(plan-review pin: conventions, 2026-12-07)** Decisions carry this plan's date (2026-12-07) unless a pin says otherwise. Identifiers `E1–E7` (paths), `S1–S9` (seams), `G1–G5` (gap-downs), `H1` (the hot-path row) and `R-a–R-d` (rows coarser than their clause) are rows of the seam inventory `memory/instruments/pdf-maths-epub.md`; H1 is D4's change in `show()`, G5 is reflow's groupings not seeing D5's carve-out. Coordinates and ids of another plan are always prefixed with its file name (`PLAN-import-export` P03.S03, D23, W11, Y3). *Shape-drawn maths* is the one name for maths drawn as path fills (D11, P05, counter `VectorMaths`).

**Why.** Dan wants textbooks as EPUB rather than PDF. Hespera builds OpenStax EPUBs from OpenStax's online edition; what is left is a PDF → EPUB path that keeps mathematics. Nib already owns the PDF text reading (`fontcode`, `cmapres`, `pdfread`, `pdfops`' run decoder and grouping), one document model (`docmodel`, ADR-192) and an EPUB writer (`docwrite/epub`, ADR-195), so the work lives here (D1). Hespera's use of it — shelling out to `nib export` when installed — is a later slice in Hespera, not this plan.

**Glossary.** *Formula* = one inline or display piece of mathematics as the page draws it. *Region* = the glyphs and rules the detector assigns to one formula. *MathML* = Presentation MathML. *Picture floor* = a formula written as a cropped picture with linear alt text, the outcome whenever MathML is not written (D6).

## Repo laws this plan stands under

- **L1. One door per rule** (ADR-009). Text decoding is `pdfops`' run decoder over `fontcode`; a word boundary is `separatesWords`; the flowing exports read through `docmodel/read.Read` only; a document format is written only through `exportFormats`.
- **L2. The checker's readings stay the checker's** (ADR-132). A font-program parser added for text lives on the `pdfops` side and is never shared with `internal/uacheck`.
- **L3. Nothing is dropped silently** (ADR-176 §5, D23, W11). Every glyph without text, every formula region, every fallback is counted on `docmodel.Report` and projected to `X-Nib-Export` and the CLI report.
- **L4. `ContentDigest` does not move.** It hashes `pdfread.PageContent` bytes (`attachments.go:619`), not decoded text; every slice that touches decoding re-runs the digest goldens.
- **L5. Writers carry no PDF reader** (`TestNoWriterReachesAPDFReader`); a formula reaches a writer as model data, never as a page reference.

## Measured at the grill (2026-12-07; fixture: a pdflatex article with prose, inline and display maths, CM Type 1 fonts)

- Through `docmodel/read.Read`: words run together inside a line ("Sandispouredontoasurfaceat15cm…") **with ToUnicode present**. pdfTeX sets a line as one `TJ` and makes word gaps with adjustments; `show()` adds an adjustment to the advance and never to the text (`textrun.go:1532-1538`); `separatesWords` (`reflow.go:180`, 0.15 em) is only asked between runs.
- Every printed line became its own paragraph: the column's usual step (median, `columnSteps`, `grouping.go:1155`) measured **3.92 pt** because sub/superscripts and fraction parts become lines of their own (`raisedOn`, `grouping.go:794`, handles only a raised mark within 0.5 em), so every 11.9 pt line step exceeds 1.25 × typical (`breaksBefore`, `grouping.go:1192`).
- Formula pieces landed in separate, out-of-order paragraphs; the page was flagged `layout`; undecoded CMEX runs (∑, ∫) were dropped by `joinsALine` (`grouping.go:857`).
- With `\pdfgentounicode=0` (fonts Type 1, built-in encoding, symbolic, no ToUnicode — the hand-off's Stitz-Zeager case): **0 blocks, 398 unread glyphs**; the route answers 422 `empty` ("no text or pictures to export"), the wrong cause. ADR-176 §3 declares the gap.
- Adobe's glyph list lacks TeX names (`summationdisplay`, `integraldisplay`, `radicalbig`, `prime`: 0 hits in `fontcode/agl/glyphlist.txt`).
- EPUBCheck 5.4.0 (jar in `~/.cache/pdf2epub-eval/`): **0 errors** on today's output. `wtest.EpubCheck` looks only for an `epubcheck` command on PATH (`wtest.go:198-203`) and skips.
- `pdftocairo -png -r 300` crop of one region: **0.07 s**; a whole page 0.9 s (one Prince-made page measured; TeX pages not measured).
- Six writers fall through to a paragraph on an unknown `Kind` (`html.go:170-174`, docx `:228`, odt `:228`, markdown `:320-344`, text `:46-80`; epub through `html.XHTML`); pptx writes from `pdfops.ExportRead`, not the model. No MathML or OMML anywhere in the tree (grep over `internal cmd web/*.js test build`).

## Decisions

Tagged `auto-adopted` (correctness settled it), `assumed` (a defensible judgment on Dan's behalf), `Dan` (his call).

### D1 — The work lives in Nib *(Dan, 2026-12-07)*
One font-decoding door (L1); a separate module cannot import `internal/`, so a second program would be a second copy of the most bug-prone code here. Dan had asked for a separate Go program; the grill's recommendation was approved with the plan.

### D2 — Reading TeX PDFs is fixed first, and ships on its own *(auto-adopted)*
P01's defects break every flowing export of every TeX PDF today, maths or not. They do not wait on any maths decision.

### D3 — A symbolic simple font's built-in encoding is read, through the glyph list plus a TeX supplement *(auto-adopted; extends ADR-176, new ADR)*
A new `pdfops`-side reader (beside `t1Lex`, `fontinkcs.go:754`, and `cffDict`, `:143`) returns code → glyph name from the Type 1 cleartext `/Encoding` and the CFF Encoding; it is wired as `diffBase` (`fontdiffs.go:44-49`) and in the no-`/Encoding` case (`fontdiffs.go:33-42`, `textrun.go:589-592`), never through `runFont.simple` (ADR-139's `coreTop`). Names read through `fontcode.GlyphText`, then a TeX-name supplement held in `fontcode` beside the AGL with its provenance and licence (candidate sources: pdfTeX's `glyphtounicode.tex`, pdf.js's glyph table; the slice records which and why). A name neither knows stays unread and counted.

**(plan-review pin: one name door, 2026-12-07)** The order "Adobe's list, then the TeX supplement" lives in ONE `fontcode` function for text reading, called by both `pdfops` sites (`fontdiffs.go:65` and the new built-in path). `GlyphText` stays Adobe's list alone, because `uacheck` reads `fontcode` too (ADR-052) and veraPDF knows no TeX names. Observed by a test that the built-in and `/Differences` paths decode `summationdisplay` alike, and that `uacheck`'s list does not.
**(plan-review pin: hostile font programs, 2026-12-07)** The new reader is bounded (256 codes; CFF supplements and ranges capped, in `fontinkcs.go:33-38`'s shape) and gets a `Fuzz` target, the first in `pdfops`/`fontcode`; past a bound the font gives no built-in encoding and its glyphs stay counted.

### D4 — A word gap inside a run is a word boundary by the same rule *(auto-adopted; new ADR)*
`show()` asks `separatesWords` of each `TJ` adjustment (in ems of the run's size). The slice decides the representation of the boundary so that the page map's `Chars`/`Cuts` (`pagemap.go:288-299`, `detect.js:1053`) and reflow's codes check (`reflow.go:213`, `codesFor`) still hold — a glyph-less space breaks the first, a made-up glyph the second; splitting the run is the third candidate, and it moves every reader keyed on `span`/`seq`/`codes`. `kernDraws` (`reflowkern.go:79`) is reconciled with it, and `web/detect.js`'s `WORD_GAP` (`:1004`, ems of the smaller size where Go uses the larger) is routed through the map or made to agree (ADR-009). This is H1, the one hot-path change: one comparison per adjustment in a routine every page read runs; page-map time per page is measured before and after.

**(plan-review pin: units, 2026-12-07)** The adjustment is text space times `Tz` (`textrun.go:1532`), the run's em is user space (`size*hypot(Tm)`, `:1517`): the test is `tx*scale > wordGapEm*run.size`, never `tx` against `gs.size`. Observed by two fixtures that each go red under the naive comparison: a dvipdfmx-shape page (`Tf` at size 1, scale in `Tm`) and a `Tz ≠ 100` page.
**(plan-review pin: one word rule, 2026-12-07)** `web/detect.js`'s `WORD_GAP` (`:1004`, ems of the smaller size) is deleted and the search reads word boundaries from the map's own `Chars`; a named test fails if a second gap constant reappears in `web/`. *Remedy unverified until P01.S02 decides the boundary's representation*; if the map cannot carry it, the fallback is a test pinning `WORD_GAP === wordGapEm` and the same em. H1 also records `/api/pagemap` response bytes and `wrappedMatches` time on a dense TeX page before and after, against a ceiling written in the slice (ADR-095's quadratic cost).

### D5 — Mathematics is carved out before lines are grouped *(auto-adopted)*
At `groupRunsAndTables`' entry (`grouping.go:239`), the way tables are (`inGrid`/`rest`, `splitAround`, `tablePlace`, `:296-330`): runs in maths fonts, the rules that belong to them (fraction bars, radical overbars, from `pr.shapes`), undecoded runs inside the region, and marks raised or lowered off a line. A region is inline (inside a text line's band) or display (its own band). Region pieces never enter `columnSteps`, which is what joins paragraphs again. Maths fonts are named by family after the subset tag (CM, AMS, Latin Modern, STIX, Cambria Math, …) in one table; identifying a font by its program is declared, not built. Reflow's own groupings (`readPageLayout`, `readPageGlyphLayout`) do not see the carve-out — declared (G5).

**(plan-review pin: the proposer, 2026-12-07)** `groupRunsAndTables` also feeds the tag proposer through `readPageTableLayout` (`grouping.go:142`, called at `proposer.go:111`); carving there would drop maths from proposals and risk its text being artifacted at commit. The carve-out runs for the export layout only (`readPageExportLayout`, `grouping.go:159`); the proposer is declared unchanged, observed by a test that its proposal for the fixture's maths page is byte-identical before and after, and by `build/accuracy.sh` before/after.
**(plan-review pin: cost and spoofing, 2026-12-07)** Matching rules to regions runs under a named budget (`coverBudget`'s shape) with a counted outcome past it; a maths-font family is looked up once per font name. The family table sits beside the carve-out in `pdfops`, and `mathgeom` receives a font-class enum and never matches names. The D5 ADR declares that a document naming its fonts `CMR10` makes its own text a formula (counted, so not silent).

### D6 — Every detected formula is written; MathML when the parser is sure, else the picture floor *(Dan, 2026-12-07)*
A region becomes MathML (P04, if P03 says go), else a 300 dpi PNG cropped through the pdftocairo door (`ExportPageSVG`'s gate and temp handling, ADR-185, ADR-205) with linear Unicode alt text; without pdftocairo, the alt text alone in a marked span. Every outcome is counted by cause. Until P04 ships, every formula takes the floor. Dan asked why and accepted the answer: the floor is the only outcome that cannot be wrong, and today the alternative is scattered fragments.

**(plan-review pin: the crop door, 2026-12-07; supersedes "through the pdftocairo door (`ExportPageSVG`'s gate and temp handling)" above as the mechanism only)** `ExportPageSVG` re-parses (`PageCount`, `svgexport.go:59`), takes the 2×16 gate, copies the whole PDF to a fresh temp dir (`:73-78`) and allows 60 s (`:82`) on EVERY call, and `pdftocairoArgs` (`:47-50`) passes no `-cropbox`. Formulas are cropped by a new door in `pdfops` that shares the one argument spelling (ADR-009): per export one temp dir, one `in.pdf`, one page count; per crop `-png -r 300 -cropbox -x -y -W -H -singlefile` (run 2026-12-07: a 400×120 PNG), fractions of the displayed page turned into pixels after `/Rotate`; read back through `runConvertPick` (`pdfa_gs.go:136`), checked with `image.DecodeConfig`. A region is clamped to the displayed page and capped in pixels (`ReplaceMaxPixels`' shape) before the process starts. Pictures draw from `MaxExportImageTotal` (`exportpage.go:86`), counted `over-budget`. Errors split: the request context ending or `ErrShuttingDown` ends the export; missing tool, failed region, `gate.ErrQueueFull`, over-memory and too-large are each a counted floor cause, and after K consecutive tool failures (K in the slice) the rest are counted without calling the tool. The door is called by `read.Read` and by the pptx path, never inside `ExportRead` (the fidelity corpus would start processes). Observed by fixtures with an offset crop box, `/Rotate 90` and `/UserUnit`; a stub pdftocairo that exits 1 (the `Render.failed` red proof); and one crop timed on the corpus's largest book before P02 closes (0.07 s measured 2026-12-07 on the 769-page OpenStax PDF includes pdftocairo's own parse).
**(plan-review pin: one outcome table, 2026-12-07)** D6 owns ONE table of outcomes and causes with their field names: `mathml`, `picture`, `alt-only` by cause (`no-tool`, `tool-failed`, `queue-full`, `over-memory`, `too-large`, `over-budget`, `over-pixels`, `tool-stopped`) and parser refusals (`unconsumed-glyph`, `ambiguous`, `unsupported-construct`, `over-bound`). The causes are one list of constants in `docmodel`; `mathgeom`'s refusals map onto it. Every writer, the header, the CLI and the window read this table.
**(plan-review pin: alt text, 2026-12-07)** The floor's alt text is built from the carve-out's geometry — `^`/`_` for raised and lowered marks, `(a)/(b)` for a fraction, `√(…)` for a radical — and a region with no readable text gets the fixed words "formula, not readable as text", never the writer's "picture on page N" fallback (`html.go:197-199`). Observed by hand-written expected alt text for every formula of the committed fixtures (P01.S01).
**(plan-review pin: size and place, 2026-12-07)** A formula picture carries its size in points and, inline, its depth below the baseline, so writers size it to the text (they assume 96 px/in today, `odt.go:21`, `docx.go:344`) and align it on the line.
**(plan-review pin: the user is told, 2026-12-07)** When pdftocairo is absent the export notice says how many formulas were written as text and why, linked to Helper Programs through `goHelper` (ADR-218). An export long enough to notice says it is still working, and closing the window cancels it (a test).

### D7 — The model carries a formula as data, never as markup *(auto-adopted)*
A `Formula` block kind for display maths and `Span.Math *Math` for inline. `Math` holds the alt text, the picture (`*Image`, the existing type) and, once P04 lands, a closed MathML node tree (element from an enum, leaf text) — never a markup string. A census fails when a writer's switch misses a kind (today an unknown kind silently becomes a paragraph). New strings are named in `TestEveryModelStringIsCountedOrNamed` and the Clean door's `watched` set.

**(plan-review pin: the tree's home, 2026-12-07)** The closed MathML tree is defined in a leaf package `internal/mathml` (imports nothing of nib's) in P03.S02, imported by `docmodel`, `mathgeom` and `html`; `Math` carries an explicit outcome field from D6's table, and writers switch on it, never on which of alt, picture and tree happen to be set. The kind census enumerates the writers from `exportFormats` and the kinds from an `AllKinds` list checked against the const block by `go/ast`, both counts pinned outside the census, and follows `epub`'s delegation to `html.XHTML`.
**(plan-review pin: inline pictures, 2026-12-07)** No writer can put a picture inside a paragraph today: html wraps every picture in `<figure>` (`html.go:208`), invalid in `<p>`; docx and odt draw inline (`wp:inline`, `docx.go:353`; `as-char`, `odt.go:340`) but each in a paragraph of its own. Each writer gains an inline path for `Span.Math` (`<img>` with no figure; the drawing run inside the current paragraph; the frame inside the current `text:p`). Observed by an inline-formula fixture through every writer, with EPUBCheck RUN on its EPUB.
**(plan-review pin: one count, two paths, 2026-12-07)** Formula counts are a per-page struct on `pdfops`' export page (where `Visibility` lives), summed by ONE helper that `read.Read` and `slidesOf` both call; a test fails when `slidesOf` leaves a `Report` field neither assigned nor named (`exportdoc.go:299-346` sums by hand today).
**(plan-review pin: pictures only when wanted, 2026-12-07)** The window reads `md` first and reuses its facts for every format (`web/app.js:10935-10945`), and the route reads again per format (`exportdoc.go:187`). `read.Options` says whether pictures are wanted (false for md and txt), so the md read starts no process; `Report` counts what the reader found; ONE function maps (report, format) to what that format writes, used by the header, the CLI and the window; after Save of a picture-carrying format the window shows that response's own facts.

### D8 — docx, odt and pptx carry the picture; html and epub carry MathML; md and txt carry the alt text *(Dan, 2026-12-07)*
OMML and ODF formula objects are out of scope. pptx needs the field on `pdfops.ExportParagraph` (`exportpage.go:38-46`) and a `Counts` field, because it reads `ExportRead` directly.

**(plan-review pin: before P04, 2026-12-07)** html and epub carry "MathML when the formula has it, else the picture" — until P04 ships, the picture. Inline maths needs its field on `ExportSpan`, not `ExportParagraph`.

### D9 — The headless verb is `nib export`, over every flowing format *(auto-adopted)*
`nib export --format epub|md|html|txt|docx|odt IN -o OUT [--json]` writes through `exportFormats`, prints the report (counts per cause) and exits non-zero with a cause on encrypted, scanned (`no-text`) and unreadable (`unread-glyphs`) input. The command appears in `version --json`'s `commands`, which is what Hespera probes. The route's `empty` refusal names `unread-glyphs` when that is the reason.

**(plan-review pin: one export door for both callers, 2026-12-07)** `exportFormats`, `ExportFacts` and `factsOf` are unexported in `internal/server` (`exportdoc.go:32,58,85`). They move to a package `server` and `cli` both import (no cycle: `go list -deps` of `docwrite`, `docmodel`, `pptxexport` reaches neither, run 2026-12-07); `--json` prints `ExportFacts` itself, `v` included; a census refuses a second Report → facts conversion. Additive fields keep `"v":1` (an absent key already reads as nothing).
**(plan-review pin: the header's two sides, 2026-12-07)** A census reflects every `ExportFacts` json tag and requires it to be read in `web/app.js`'s `exportReport` (an absent key reads as 0 silently, `app.js:10885-10888`), `v` and `source` named exemptions.
**(plan-review pin: the CLI contract, 2026-12-07)** A document refusal exits **3** (unused by any verb today; 1 is usage/I/O, 2 a failed verification, `cli.go:12-17`) with a stable cause token on stderr (`encrypted`, `no-text`, `unread-glyphs`), and `--json` prints the report on refusal too. Unreadable is refused only when the output would be empty and `UnreadGlyphs > 0`; otherwise the export is written and counted. A result that fell to alt text exits 0 with a `degraded` count; `--strict` makes it 3. Capabilities `export-formula-pictures` (P02) and `export-mathml` (P04) join `version --json` (ADR-225) — Hespera probes those, not `commands`. Pinned in the CLI doc and by tests. `-o` goes through `writeOutput` and `stdoutIsTerminal`.

### D10 — The go/no-go reads the real corpus, at a resolution that can fail *(Dan, 2026-12-07)*
Continue to P04 only if, on the **real** corpus, silently-wrong ≤ 1% and correct ≥ 60%, read as the 95% upper and lower bounds over **at least 1,000 aligned real formulas** (at 0 observed in 300 the upper bound is already 1%, so a smaller corpus cannot pass honestly). The reference is pandoc/texmath MathML, canonicalised on both sides; every formula scored silently-wrong is hand-labelled, and so is a random 100 of those scored correct (over-eager canonicalising can only lower silent-wrong). SyncTeX resolves to a line: formulas on a line are matched left to right with equal counts, else the line is excluded and counted. The synthetic corpus localises failures and decides nothing. A no-go is recorded with its numbers and P04 is not built; P02's floor stands.

**(plan-review pin: the denominator, 2026-12-07)** Lines excluded for unequal counts are where detection split or merged a formula — the likeliest wrong outputs — so they may not leave silently: the exclusion rate is capped at 5% of aligned lines, above it the run gives the third verdict. The third verdict and NOT RUN are both no-go and exit non-zero; P03.S02 may not record "go" from either. The bounds are one-sided Clopper-Pearson at 95% (0/300 → 0.99%); no source contributes more than a third of the formulas, or the bound is also reported leave-one-source-out and the worse governs. Hand-label every formula scored silently-wrong and a random **300** scored correct (0/100 bounds mislabels only at 3%). The score reports counts per construct (scripts, fractions, radicals, big operators with limits, delimiters, accents, arrays), naming any construct the aligned corpus did not exercise. Tool versions (pdflatex, pandoc, texmath) are recorded with the numbers.

### D11 — Maths drawn as shapes is pictures, last *(Dan, 2026-12-07)*
Prince/MathJax-made books draw inline maths as path fills; nothing can recover its content without a vision model (rejected on cost, 43 s/page measured by the hand-off). Path clusters inside a text line's band become floor pictures, counted `VectorMaths`, judged against hand-labelled boxes on a local page list (no source oracle exists).

**(plan-review pin: the path door, 2026-12-07)** Path clusters are read through `readPageDrawings` (`textrun.go:310`) and grouped by `groupDrawnPaths` (`structregion.go:417`), the one whole-path reader and grouping (ADR-125, ADR-224), never `pr.shapes`; and only shapes no D5 region consumed, under D5's consumed-once rule, so a TeX fraction bar is never counted again as shape-drawn maths.

### D12 — EPUBCheck runs where its jar is *(auto-adopted)*
`wtest.EpubCheck` also runs `java -jar` on a jar named by `NIB_EPUBCHECK_JAR`, still skipping by name when neither is present; P03.S03 of PLAN-import-export's "NOT RUN" is discharged once it runs green.

**(plan-review pin: RUN or it does not count, 2026-12-07)** Any criterion in this plan that says "EPUBCheck 0 errors" is met only by a run recorded as RUN with the validator's version; a skip is NOT RUN and fails the criterion. The jar runs under `EpubCheck`'s scrubbed environment and timeout (`wtest.go:209-212`).
**(plan-review pin: accessibility claims, 2026-12-07)** `epub_test.go:290` refusing `schema:accessibilityFeature` claims stands: MathML earns no claim in the package metadata. Declared, not an omission.

## Out of scope
MathML for shape-drawn maths; scanned PDFs; OMML and ODF formula objects; content MathML; reading a LaTeX-tagged PDF 2.0 Formula's associated MathML file (residue below); editing formulas; maths in the reflow editor; Hespera's integration.

## Residue (true, the path runs without it)
- A tagged `Formula`'s `/Alt` is dropped (`docmodel/read/tree.go:149`); it should become the alt text.
- A PDF 2.0 Formula's associated MathML (`/AF`) is unreachable: `StructureElement` carries no `/AF` (`structview.go:428`). TeX Live 2023 here cannot produce one to test against.
- CMEX big operators outside any region may stay unread after D3 if the supplement lacks their names.

**(plan-review pin: residue, 2026-12-07)** The fourth residue item (the Report → facts census and key-count pin) is not residue: it is P02.S03's acceptance (D9's pins). Removed from this list.
**(plan-review pin: the hand-off's criteria, 2026-12-07)** Carried: Whitman pp. 135–145 and Stitz-Zeager pp. 300–302 are named entries of the local corpus and exit criteria of P01 (words spaced) and P02 (every formula written, EPUBCheck RUN with 0 errors). Declared out of scope here, each to `/pending` at P01's close if still seen: numbered exercises breaking into one-item lists, and plot dots read as text (`.........`). The hand-off's `epub.Write` "0 bytes, no error" is by design (`epub.go:44`); the route and the CLI refuse it with a cause (D9). Hespera's hand-off should note that `nib convert --to epub` became `nib export --format epub`.

## Which stages ran
Stage 1 seed and Stage 2 grill: the hand-off plus the Nib-side grill of 2026-12-07 (two deepdives, measurements above). Stages 3-6: proportioned to a feature in a shipped repo, as PLAN-image-edit did; each phase opens with `/createcode`'s firming. Stage 7 `/plan-review`: owed before P01 opens. Stage 8: not needed.

## Build order

### P01 — TeX-made PDFs read as words and paragraphs
**Path:** a pdflatex PDF → `pdfops` decodes every glyph's text (D3) and cuts words at adjustment gaps (D4) → the export reads sentences with spaces → `docmodel/read` → every flowing format.
Goal: prose in TeX-made PDFs exports as spaced words, read from fonts with and without ToUnicode.
Exit criteria: on the fixture, `\pdfgentounicode=0` goes from 398 unread glyphs to ≤ the CMEX glyphs the supplement lacks; prose words are spaced; `build/accuracy.sh` and `build/exportfidelity.sh` do not regress; the word multiset agrees with `pdftotext -raw` on the corpus's prose; digest goldens unchanged.

**(plan-review pin: committed fixtures, 2026-12-07)** The fixture is scratch today, so a fresh clone could judge nothing. P01.S01 commits a TeX fixture set as testdata — its `.tex` sources and both PDFs (ToUnicode on, and `\pdfgentounicode=0`) — and the expected words and formula counts are derived from the source and written beside it; tests read bytes and need no TeX. "≤ the CMEX glyphs the supplement lacks" is replaced in the slice by the number itself, measured and written down.
**(plan-review pin: an oracle the decoder does not share, 2026-12-07)** `exportfidelity.sh`'s reference is `DocumentText`, which reads through `mapPageIn` (`doctext.go:66-76`) — the decoder D3 and D4 change — so both sides move together. P01's opening commit records the `accuracy.sh` and `exportfidelity.sh` baselines (with a hash of the local list); words are judged against the committed fixtures' LaTeX source; the `pdftotext -raw` comparison carries a threshold written in P01.S02 and every disagreement on the named pages (Whitman pp. 135–145, Stitz-Zeager pp. 300–302) is hand-labelled ours / poppler's.

#### P01.S01 — A symbolic font's built-in encoding *(D3)*
Acceptance:
- Type 1 and CFF built-in encodings read on the `pdfops` side; a census or test shows no shared parser with `uacheck` (L2).
- The TeX supplement is vendored with its provenance and licence named, through `fontcode` only.
- The `\pdfgentounicode=0` fixture reads the same words as its ToUnicode twin; a name unknown to both tables stays counted in `UnreadGlyphs`.
- ADR extending ADR-176 §3; `TestASimpleFontIsDecodedOnlyThroughTheTableItNames` (or its successor) updated by decision, not by deletion.
- *(plan-review pin, 2026-12-07)* The committed fixture set lands here (P01's pin), with hand-written expected alt text for each of its formulas (D6's alt-text pin), so P02 has its oracle before it starts.

#### P01.S02 — A gap inside a run is a word boundary *(D4, H1)*
Acceptance:
- Inside a `TJ`, an adjustment wider than `separatesWords` is a word boundary in the export, the map and reflow alike; the boundary's representation keeps `cuts.length === chars.length+1` and reflow's codes check, each by a test that goes red under the other representations.
- `detect.js` agrees with Go on the em (one rule, or a test that pins agreement).
- `build/accuracy.sh` and `build/exportfidelity.sh` before/after recorded in the slice; page-map time per page before/after recorded (H1).
- ADR for the word door.
- *(plan-review pin, 2026-12-07)* D4's units and one-word-rule pins are this slice's: the size-1-`Tf` and `Tz ≠ 100` fixtures each go red under the naive comparison; H1's pagemap bytes and `wrappedMatches` time stay under the ceiling written here.

### P02 — Every formula found and written (the picture floor)
**Path:** a maths page → the carve-out takes each region before lines group (D5) → a region becomes a `Formula` block or `Span.Math` (D7) → crop through pdftocairo (D6) → each writer carries it (D8) → the report counts outcomes → `nib export` (D9).
Goal: no formula is scattered or lost, paragraphs join again, and the CLI and Hespera can ask for the export.
Exit criteria: on the fixture the paragraph count equals the source's; every formula is one picture (or counted alt text) in its place; EPUBCheck 0 errors on every corpus EPUB; formula recall measured against SyncTeX on the corpus; `nib export` refuses with the right cause.

**(plan-review pin: P02 does not wait on P03, 2026-12-07)** "Recall measured against SyncTeX on the corpus" needed P03.S01's instrument, a later phase, and had no floor. The corpus instrument's alignment half moves here: P02.S01 builds `build/mathcorpus.sh` (local list `~/nib/math-corpus.txt`, SyncTeX alignment, D10's exclusion cap) and reports region recall and false positives. Exit: on the committed fixtures detected regions equal the source's formulas exactly; on the real corpus recall ≥ 0.95 over at least 300 SyncTeX-located formulas (fewer is the third verdict, not a pass), the false-positive count written down. The 0.95 is unmeasured and may be moved only by a dated pin carrying the measurement. EPUBCheck counts only when RUN (D12's pin). Provenance: P02.S02 was cut into S02a/S02b by this review (warning 10) and its EPUBCheck part merged into S02a (Phase 5).

#### P02.S01 — The maths carve-out *(D5)*
Acceptance: regions found with recall reported against SyncTeX-located formulas (instrument from P03.S01's corpus or a small committed fixture set); region pieces out of `columnSteps`; the fixture's paragraphs = the source's; `runningLinesOf` and `cellRowsOf` re-checked on a maths page (the page number had joined a cell-rows stretch).
- *(plan-review pin, 2026-12-07; supersedes "instrument from P03.S01's corpus or a small committed fixture set")* The instrument is built in this slice (P02's pin) and both populations are required: the committed fixtures exactly, the real corpus at the phase's floor. D5's proposer and cost pins are this slice's: the proposer's output is byte-identical before and after on the fixture's maths page; `accuracy.sh` before/after; the rule-matching budget has a counted outcome. The run is resumable (P03.S01's hardening pin applies from here).

#### P02.S02a — Formulas in the model and every writer, as alt text *(D7, D8, D12)*
Scope: cut from P02.S02 by plan-review warning 10 (2026-12-07); absorbs the EPUBCheck-jar part of that cut (Phase 5: a slice that exists only to make another testable merges on sight).
Acceptance (carried verbatim from P02.S02 where it applies): the kind census goes red on a writer missing a case; `wtest.Hostile` gains inline and display formulas; the `wtest` word oracle still holds; EPUBCheck runs via the jar.
- *(plan-review pin, 2026-12-07)* D7's pins are this slice's: `internal/mathml` exists as an empty leaf package the model can name (its tree is P03.S02's); `AllKinds` and the writer list pinned outside the census; the inline path in every writer, with an inline-formula fixture and EPUBCheck RUN on its EPUB; formulas carry D6's alt text (each fixture formula equals its hand-written expected alt text) and the outcome field; `read.Options` for pictures exists, set false for md and txt.

#### P02.S02b — The crop door and the pictures *(D6)*
Scope: cut from P02.S02 by plan-review warning 10 (2026-12-07).
Acceptance (carried verbatim from P02.S02): the crop is through the existing pdftocairo door with the gate and temp door; a PATH-stripped test gives counted alt text.
- *(plan-review pin, 2026-12-07; supersedes "through the existing pdftocairo door" as the mechanism)* D6's crop-door pin is this slice's acceptance: one temp dir, one `in.pdf`, one page count per export; `-cropbox`; offset-crop-box, `/Rotate 90` and `/UserUnit` fixtures; pixel cap; `MaxExportImageTotal`; the error split with a test per class (context ended and shutdown end the export; the rest are counted causes); K consecutive failures stop the tool; the stub-pdftocairo red proof; the door called from `read.Read` and the pptx path and never from `ExportRead`; pictures sized in points with inline depth; one crop timed on the corpus's largest book, recorded.

#### P02.S03 — Counted, said, and exported headless *(D9, L3)*
Acceptance: `Report` and `ExportFacts` count formulas by outcome and cause (flat ints, no map); a Report → ExportFacts census and the key-count pin (`PLAN-import-export` Y3); window sentences and jsdom fixtures; `nib export` with `--json`, its three refusal causes as CLI tests, listed in `version --json`; the route's `empty` names `unread-glyphs` when that is the reason.
- *(plan-review pin, 2026-12-07)* D9's pins are this slice's: the export table and facts moved to a package `server` and `cli` both import, with a census against a second conversion; the `ExportFacts` ↔ `exportReport` census; exit 3 with cause tokens, `--json` on refusal, `degraded`, `--strict`, the two capabilities; D7's one-count helper for `read.Read` and `slidesOf`; the (report, format) mapping used by header, CLI and window, and the window showing the Save response's own facts; D6's user pin (missing-pdftocairo sentence through `goHelper`, a still-working sentence, cancel-on-close test).

### P03 — The parser, measured *(go/no-go)*
**Path:** a region's glyphs and rules → `internal/mathgeom` builds a baseline tree → MathML or a refusal cause → scored against the corpus.
Goal: know whether geometry reaches D10's thresholds before any MathML ships.
Exit criteria: the go/no-go numbers recorded (in this plan and the completed file) with the corpus size and the bounds; on no-go, P04 is not built.

#### P03.S01 — The corpus instrument *(D10)*
`build/mathcorpus.sh` over a local list (`~/nib/math-corpus.txt`, never committed, the ADR-088 convention): synthetic (one formula per page from real LaTeX sources, pdflatex) and real (≥ 10 arXiv papers and 2 open TeX textbooks with published source, `-synctex=1`), pandoc/texmath reference, canonicalisation, the three-way score, the exclusion counts, and a third verdict when fewer than 1,000 real formulas align. pdflatex and pandoc are found or the run says NOT RUN by name.
- *(plan-review pin: what is left here, 2026-12-07)* The instrument, its local list and SyncTeX alignment exist from P02.S01; this slice adds the synthetic corpus, the pandoc/texmath reference, canonicalisation, the three-way score, D10's denominator pin and the hand-labelling record.
- *(plan-review pin: hostile sources, 2026-12-07)* arXiv sources are untrusted: `pdflatex -no-shell-escape -interaction=nonstopmode -halt-on-error` with `openin_any=p` and `openout_any=p`, `pandoc --sandbox`, each source in its own `mktemp -d`, a timeout on every pdflatex and pandoc call; the download origin is named in the list and nothing lands in the repo; one result row per document keyed by source hash, nib version and tool versions, so a rerun resumes; a built PDF is written to a temporary name and renamed; a `verify_test.go` assertion that `mathcorpus.sh` is in no tier. The third verdict and NOT RUN exit non-zero.

#### P03.S02 — `internal/mathgeom`, and the go/no-go run *(D10)*
Absorbs: P03.S03 (The go/no-go run) — Phase 5, 2026-12-07: the run is S02's measurement and has no code of its own.
A pure package (no PDF reader): boxes {text, font class, bbox, baseline, size} and rules in, a closed MathML tree or a cause out (`unconsumed-glyph`, `ambiguous`, `unsupported-construct`, `over-bound`). Scripts, fractions, radicals, big operators with limits, delimiters, accents, arrays. Every glyph and rule consumed exactly once. Bounds on glyphs per region and depth; fuzzed.
The real-corpus numbers with bounds, the hand-labels, the decision recorded.
- *(plan-review pin: the tree and the budget, 2026-12-07)* The closed tree is defined in `internal/mathml` (D7's pin); a step budget per region (ADR-132's shape) gives `over-bound`; the run reports max and p99 time per region and the per-construct counts. A third verdict or NOT RUN records no-go (D10's pin).

### P04 — MathML *(only on go)*
Goal: a formula the parser is sure of reaches html and epub as MathML, everything else keeps the floor. *(plan-review pin, 2026-12-07)*
Exit criteria: every corpus EPUB passes EPUBCheck, RUN, with 0 errors; the hostile MathML fixtures are refused or escaped; the count of formulas written as MathML equals the parser's `correct + silently-wrong` outcomes on the corpus and no refused formula is written as MathML; `export-mathml` is listed. *(plan-review pin, 2026-12-07)*

#### P04.S01 — The parser in the export path, and MathML in html and epub
Absorbs: the wiring slice the review added (critical 2: `pdfops` region geometry → `mathgeom` → `docmodel`) — Phase 5, 2026-12-07: alone it would close unwired, MathML in the model with no writer emitting it.
An allowlist serializer in `html` from the closed tree (no `href`, `maction`, `annotation-xml`; leaves through `esc`); `properties="mathml"` on `content.xhtml` only when it holds maths (`epub.go:80`); a hostile test; strict XML parse and EPUBCheck on maths EPUBs; refused formulas keep the floor.
- *(plan-review pin: the wiring, 2026-12-07)* `pdfops` exposes each region's geometry on its export types; `docmodel/read` calls `mathgeom` and sets the tree and outcome; the corpus instrument's scoring entry point is the same call, so P03's numbers describe the shipped path.
- *(plan-review pin: the allowlist, 2026-12-07)* Attributes are a closed list too; `mglyph` is excluded (its `src` makes a reading system fetch); `alttext` and `display="block"` are allowed, so a reading system with no MathML still gets the linear text; alt text goes through `Clean` and each format's escape door, Markdown's included (ADR-193).

### P05 — Maths drawn as shapes *(D11)*
Goal: shape-drawn maths inside a line is kept as a picture and counted, never lost from the sentence. *(plan-review pin, 2026-12-07)*
Exit criteria: on the hand-labelled local page list (calc-ex30 and others), recall and false positives against the labels are recorded, with a floor written at phase-open from a first run; no shape a D5 region consumed is counted again; EPUBCheck RUN with 0 errors on those EPUBs. *(plan-review pin, 2026-12-07)*

#### P05.S01 — Path clusters in a line become pictures
Detection of path fills inside a text line's band, cropped through the floor, counted `VectorMaths`; judged against hand-labelled boxes on a local page list (calc-ex30 and others), recall and false positives reported.
- *(plan-review pin, 2026-12-07)* Through `readPageDrawings` and `groupDrawnPaths` only (D11's pin).
