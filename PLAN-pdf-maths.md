# PLAN — read TeX-made PDFs properly, and carry their mathematics into the flowing exports

*Dateline: opened 2026-12-07 from a Hespera hand-off (`~/.claude/projects/-home-dan-repos-hespera/memory/handoff-nib-pdf-math-epub.md`, written 2026-12-06), grilled in Nib the same day against Nib's code, two `/deepdive`s run inside the grill (text decoding and grouping; the model and its writers). Dan approved the grilled plan 2026-12-07 ("go", then "keep going with the plan" after asking why formulas fall back to pictures). Seam inventory: `memory/instruments/pdf-maths-epub.md`. Stage 7 `/plan-review`: owed before P01 opens. Where this plan and the hand-off differ, the plan wins.*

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

### D4 — A word gap inside a run is a word boundary by the same rule *(auto-adopted; new ADR)*
`show()` asks `separatesWords` of each `TJ` adjustment (in ems of the run's size). The slice decides the representation of the boundary so that the page map's `Chars`/`Cuts` (`pagemap.go:288-299`, `detect.js:1053`) and reflow's codes check (`reflow.go:213`, `codesFor`) still hold — a glyph-less space breaks the first, a made-up glyph the second; splitting the run is the third candidate, and it moves every reader keyed on `span`/`seq`/`codes`. `kernDraws` (`reflowkern.go:79`) is reconciled with it, and `web/detect.js`'s `WORD_GAP` (`:1004`, ems of the smaller size where Go uses the larger) is routed through the map or made to agree (ADR-009). This is H1, the one hot-path change: one comparison per adjustment in a routine every page read runs; page-map time per page is measured before and after.

### D5 — Mathematics is carved out before lines are grouped *(auto-adopted)*
At `groupRunsAndTables`' entry (`grouping.go:239`), the way tables are (`inGrid`/`rest`, `splitAround`, `tablePlace`, `:296-330`): runs in maths fonts, the rules that belong to them (fraction bars, radical overbars, from `pr.shapes`), undecoded runs inside the region, and marks raised or lowered off a line. A region is inline (inside a text line's band) or display (its own band). Region pieces never enter `columnSteps`, which is what joins paragraphs again. Maths fonts are named by family after the subset tag (CM, AMS, Latin Modern, STIX, Cambria Math, …) in one table; identifying a font by its program is declared, not built. Reflow's own groupings (`readPageLayout`, `readPageGlyphLayout`) do not see the carve-out — declared (G5).

### D6 — Every detected formula is written; MathML when the parser is sure, else the picture floor *(Dan, 2026-12-07)*
A region becomes MathML (P04, if P03 says go), else a 300 dpi PNG cropped through the pdftocairo door (`ExportPageSVG`'s gate and temp handling, ADR-185, ADR-205) with linear Unicode alt text; without pdftocairo, the alt text alone in a marked span. Every outcome is counted by cause. Until P04 ships, every formula takes the floor. Dan asked why and accepted the answer: the floor is the only outcome that cannot be wrong, and today the alternative is scattered fragments.

### D7 — The model carries a formula as data, never as markup *(auto-adopted)*
A `Formula` block kind for display maths and `Span.Math *Math` for inline. `Math` holds the alt text, the picture (`*Image`, the existing type) and, once P04 lands, a closed MathML node tree (element from an enum, leaf text) — never a markup string. A census fails when a writer's switch misses a kind (today an unknown kind silently becomes a paragraph). New strings are named in `TestEveryModelStringIsCountedOrNamed` and the Clean door's `watched` set.

### D8 — docx, odt and pptx carry the picture; html and epub carry MathML; md and txt carry the alt text *(Dan, 2026-12-07)*
OMML and ODF formula objects are out of scope. pptx needs the field on `pdfops.ExportParagraph` (`exportpage.go:38-46`) and a `Counts` field, because it reads `ExportRead` directly.

### D9 — The headless verb is `nib export`, over every flowing format *(auto-adopted)*
`nib export --format epub|md|html|txt|docx|odt IN -o OUT [--json]` writes through `exportFormats`, prints the report (counts per cause) and exits non-zero with a cause on encrypted, scanned (`no-text`) and unreadable (`unread-glyphs`) input. The command appears in `version --json`'s `commands`, which is what Hespera probes. The route's `empty` refusal names `unread-glyphs` when that is the reason.

### D10 — The go/no-go reads the real corpus, at a resolution that can fail *(Dan, 2026-12-07)*
Continue to P04 only if, on the **real** corpus, silently-wrong ≤ 1% and correct ≥ 60%, read as the 95% upper and lower bounds over **at least 1,000 aligned real formulas** (at 0 observed in 300 the upper bound is already 1%, so a smaller corpus cannot pass honestly). The reference is pandoc/texmath MathML, canonicalised on both sides; every formula scored silently-wrong is hand-labelled, and so is a random 100 of those scored correct (over-eager canonicalising can only lower silent-wrong). SyncTeX resolves to a line: formulas on a line are matched left to right with equal counts, else the line is excluded and counted. The synthetic corpus localises failures and decides nothing. A no-go is recorded with its numbers and P04 is not built; P02's floor stands.

### D11 — Maths drawn as shapes is pictures, last *(Dan, 2026-12-07)*
Prince/MathJax-made books draw inline maths as path fills; nothing can recover its content without a vision model (rejected on cost, 43 s/page measured by the hand-off). Path clusters inside a text line's band become floor pictures, counted `VectorMaths`, judged against hand-labelled boxes on a local page list (no source oracle exists).

### D12 — EPUBCheck runs where its jar is *(auto-adopted)*
`wtest.EpubCheck` also runs `java -jar` on a jar named by `NIB_EPUBCHECK_JAR`, still skipping by name when neither is present; P03.S03 of PLAN-import-export's "NOT RUN" is discharged once it runs green.

## Out of scope
MathML for shape-drawn maths; scanned PDFs; OMML and ODF formula objects; content MathML; reading a LaTeX-tagged PDF 2.0 Formula's associated MathML file (residue below); editing formulas; maths in the reflow editor; Hespera's integration.

## Residue (true, the path runs without it)
- A tagged `Formula`'s `/Alt` is dropped (`docmodel/read/tree.go:149`); it should become the alt text.
- A PDF 2.0 Formula's associated MathML (`/AF`) is unreachable: `StructureElement` carries no `/AF` (`structview.go:428`). TeX Live 2023 here cannot produce one to test against.
- CMEX big operators outside any region may stay unread after D3 if the supplement lacks their names.
- `exportFormats`' `ExportFacts` has no Report → facts census and no key-count pin, both promised by PLAN-import-export Y3 (built in P02.S04 here because this plan adds counters).

## Which stages ran
Stage 1 seed and Stage 2 grill: the hand-off plus the Nib-side grill of 2026-12-07 (two deepdives, measurements above). Stages 3-6: proportioned to a feature in a shipped repo, as PLAN-image-edit did; each phase opens with `/createcode`'s firming. Stage 7 `/plan-review`: owed before P01 opens. Stage 8: not needed.

## Build order

### P01 — TeX-made PDFs read as words and paragraphs
**Path:** a pdflatex PDF → `pdfops` decodes every glyph's text (D3) and cuts words at adjustment gaps (D4) → the export reads sentences with spaces → `docmodel/read` → every flowing format.
Goal: prose in TeX-made PDFs exports as spaced words, read from fonts with and without ToUnicode.
Exit criteria: on the fixture, `\pdfgentounicode=0` goes from 398 unread glyphs to ≤ the CMEX glyphs the supplement lacks; prose words are spaced; `build/accuracy.sh` and `build/exportfidelity.sh` do not regress; the word multiset agrees with `pdftotext -raw` on the corpus's prose; digest goldens unchanged.

#### P01.S01 — A symbolic font's built-in encoding *(D3)*
Acceptance:
- Type 1 and CFF built-in encodings read on the `pdfops` side; a census or test shows no shared parser with `uacheck` (L2).
- The TeX supplement is vendored with its provenance and licence named, through `fontcode` only.
- The `\pdfgentounicode=0` fixture reads the same words as its ToUnicode twin; a name unknown to both tables stays counted in `UnreadGlyphs`.
- ADR extending ADR-176 §3; `TestASimpleFontIsDecodedOnlyThroughTheTableItNames` (or its successor) updated by decision, not by deletion.

#### P01.S02 — A gap inside a run is a word boundary *(D4, H1)*
Acceptance:
- Inside a `TJ`, an adjustment wider than `separatesWords` is a word boundary in the export, the map and reflow alike; the boundary's representation keeps `cuts.length === chars.length+1` and reflow's codes check, each by a test that goes red under the other representations.
- `detect.js` agrees with Go on the em (one rule, or a test that pins agreement).
- `build/accuracy.sh` and `build/exportfidelity.sh` before/after recorded in the slice; page-map time per page before/after recorded (H1).
- ADR for the word door.

### P02 — Every formula found and written (the picture floor)
**Path:** a maths page → the carve-out takes each region before lines group (D5) → a region becomes a `Formula` block or `Span.Math` (D7) → crop through pdftocairo (D6) → each writer carries it (D8) → the report counts outcomes → `nib export` (D9).
Goal: no formula is scattered or lost, paragraphs join again, and the CLI and Hespera can ask for the export.
Exit criteria: on the fixture the paragraph count equals the source's; every formula is one picture (or counted alt text) in its place; EPUBCheck 0 errors on every corpus EPUB; formula recall measured against SyncTeX on the corpus; `nib export` refuses with the right cause.

#### P02.S01 — The maths carve-out *(D5)*
Acceptance: regions found with recall reported against SyncTeX-located formulas (instrument from P03.S01's corpus or a small committed fixture set); region pieces out of `columnSteps`; the fixture's paragraphs = the source's; `runningLinesOf` and `cellRowsOf` re-checked on a maths page (the page number had joined a cell-rows stretch).

#### P02.S02 — Formulas in the model, in every writer, with the floor *(D6, D7, D8, D12)*
Acceptance: the kind census goes red on a writer missing a case; the crop is through the existing pdftocairo door with the gate and temp door; a PATH-stripped test gives counted alt text; `wtest.Hostile` gains inline and display formulas; the `wtest` word oracle still holds; EPUBCheck runs via the jar.

#### P02.S03 — Counted, said, and exported headless *(D9, L3)*
Acceptance: `Report` and `ExportFacts` count formulas by outcome and cause (flat ints, no map); a Report → ExportFacts census and the key-count pin (Y3); window sentences and jsdom fixtures; `nib export` with `--json`, its three refusal causes as CLI tests, listed in `version --json`; the route's `empty` names `unread-glyphs` when that is the reason.

### P03 — The parser, measured *(go/no-go)*
**Path:** a region's glyphs and rules → `internal/mathgeom` builds a baseline tree → MathML or a refusal cause → scored against the corpus.
Goal: know whether geometry reaches D10's thresholds before any MathML ships.
Exit criteria: the go/no-go numbers recorded (in this plan and the completed file) with the corpus size and the bounds; on no-go, P04 is not built.

#### P03.S01 — The corpus instrument *(D10)*
`build/mathcorpus.sh` over a local list (`~/nib/math-corpus.txt`, never committed, the ADR-088 convention): synthetic (one formula per page from real LaTeX sources, pdflatex) and real (≥ 10 arXiv papers and 2 open TeX textbooks with published source, `-synctex=1`), pandoc/texmath reference, canonicalisation, the three-way score, the exclusion counts, and a third verdict when fewer than 1,000 real formulas align. pdflatex and pandoc are found or the run says NOT RUN by name.

#### P03.S02 — `internal/mathgeom` *(D10)*
A pure package (no PDF reader): boxes {text, font class, bbox, baseline, size} and rules in, a closed MathML tree or a cause out (`unconsumed-glyph`, `ambiguous`, `unsupported-construct`, `over-bound`). Scripts, fractions, radicals, big operators with limits, delimiters, accents, arrays. Every glyph and rule consumed exactly once. Bounds on glyphs per region and depth; fuzzed.

#### P03.S03 — The go/no-go run
The real-corpus numbers with bounds, the hand-labels, the decision recorded.

### P04 — MathML *(only on go)*
#### P04.S01 — MathML in html and epub
An allowlist serializer in `html` from the closed tree (no `href`, `maction`, `annotation-xml`; leaves through `esc`); `properties="mathml"` on `content.xhtml` only when it holds maths (`epub.go:80`); a hostile test; strict XML parse and EPUBCheck on maths EPUBs; refused formulas keep the floor.

### P05 — Maths drawn as shapes *(D11)*
#### P05.S01 — Path clusters in a line become pictures
Detection of path fills inside a text line's band, cropped through the floor, counted `VectorMaths`; judged against hand-labelled boxes on a local page list (calc-ex30 and others), recall and false positives reported.
