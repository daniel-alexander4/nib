# PLAN — MathML in html and epub, written only where two independent readers agree

*Dateline: opened 2026-12-09 from /pending 1011 after Dan chose "A — plan it" (closing batch of `/runpending 1012, 1011 and optional onnx`). Premise measurement: `memory/instruments/mathml-agreement-gate-2026-12-09.md`. Stage 1 seed by autonomous /discuss the same day (tags below). Stage 2 grill the same day: three fresh agents (ONNX Runtime portability and determinism; the model's licence and LaTeX converters; the plan's claims against the code) and two runs here (the runtime's telemetry; readings across thread counts) — fourteen grill pins below, two of them changing a law.*

**Conventions.** Decisions carry this plan's date (2026-12-09) unless a pin says otherwise. Coordinates and ids of another plan are always prefixed with its file name (`PLAN-pdf-maths` D10, P04.S01). *The tree* is `internal/mathgeom`'s reading of a formula region (ADR-233). *The model* is pix2text-mfr, an image-to-LaTeX recogniser. *The reader* is the helper program that runs the model (D2). *Agreement* is D1's test. *The floor* is PLAN-pdf-maths D6's picture with linear alt text.

**Why.** PLAN-pdf-maths closed without MathML because the tree alone states a wrong formula ~10% of the time where the floor never does (its D10, P04's closing pin). Measured 2026-12-09 over 10,733 formulas the tree read: where the model's reading canonicalises to the same MathML as the tree, misreadings fall to 0.25% (held-out 0.39%) at 82% coverage. Two readers that fail differently — one from glyph geometry, one from pixels — rarely fail the same way. This plan builds that gate and ships MathML behind it, and keeps the floor everywhere else.

## Repo laws this plan stands under

- **L1. One door per rule** (ADR-009). The crop is `pdfops.CropFormulas`'s (ADR-230); the tree is `mathgeom.Parse`'s; the comparison is `mathml.Canonical`'s on both sides; a tool is found through `toolpath.go`; an outside run is held by `internal/gate`.
- **L2. Nothing is dropped silently** (ADR-176 §5, PLAN-pdf-maths L3). Every formula's outcome and cause is counted on `docmodel.Report` and in the facts (ADR-231/232).
- **L3. Writers carry no PDF reader and no outside program** (`TestNoWriterReachesAPDFReader`): MathML reaches a writer as the model's closed tree, never as markup.
- **L4. nib itself stays `CGO_ENABLED=0`** (`build.sh:45`). Nothing in `./cmd/nib`'s dependency graph links ONNX Runtime.
- **L5. Nib never fetches the reader or its model, and the reader opens no connection.** It is installed by the person, like every Helper Program (ADR-218).
- **L6. `ContentDigest` does not move.** Nothing here touches page reading.
  **(grill pin G1: the runtime's telemetry, 2026-12-09)** The official ONNX Runtime builds send usage events to Microsoft by default (`Privacy.md` in the 1.31.0 and 1.32.0 archives: "Telemetry is turned ON by default in the official builds"; `strings` on 1.31.0's library finds `https://mobile.events.data.microsoft.com/OneCollector/1.0`). The 2026-12-09 measurement ran one and it created `~/.cache/Microsoft/DeveloperTools/.onnxruntime/` (`deviceid`, an event store) on this machine. So L5 is enforced at three points:
  - The reader sets `ORT_DISABLE_TELEMETRY=1` in its own environment before it loads the library. Per `Privacy.md` this stops the uploader, the events and the device identifier from being created for the process.
  - nib starts the reader with that variable set as well.
  - A test runs the reader with `HOME` and the cache directories pointed at an empty temporary directory, with no network (`unshare -rn` where it exists), and fails if anything at all is written there or a socket is opened. Run here against the throwaway runner with `HOME`/`XDG_CACHE_HOME` in a fresh directory, offline: with the variable set nothing was written; unset, the runtime wrote `.cache/Microsoft/DeveloperTools/.onnxruntime/{deviceid,onnxruntime.db,-shm,-wal}`. So the test goes red without the switch and green with it.
  Where Nib builds the runtime itself (darwin/amd64, G6), it is built `--no_telemetry`, which leaves the uploader out of the binary.

## Decisions

Tagged `auto-adopted` (correctness settled it), `assumed` (a defensible judgment on Dan's behalf, his to reverse), `Dan` (his call).

### D1 — MathML only where the tree and the model agree *(Dan, 2026-12-09)*
A formula is written as MathML only when the tree exists and the model's reading, converted by D4 and canonicalised, is identical to the tree under `mathml.Canonical`. Everything else keeps the floor exactly as today. Dan chose this plan over deferring or declining it, on the measurement above.

### D2 — The model runs in a reader program Nib builds, never inside nib *(auto-adopted; the name `nib-mathreader` is assumed)*
ONNX Runtime needs a native library, and nib is pure Go (L4). The reader is a separate program built from this repo (`cmd/nib-mathreader`), started once per export under the gate and fed crops over a framed stdin/stdout stream (ADR-225's framing). It carries the model's SHA-256 and answers a version handshake (protocol version, model digest, runtime version). nib refuses a reader whose answer it does not know: the measurement holds for those weights and that preprocessing only.
**(grill pin G2: the binding, 2026-12-09)** *(supersedes "`cmd/nib-mathreader`" as a cgo program implicitly)* `github.com/amikos-tech/pure-onnx` (MIT, purego) compiled `CGO_ENABLED=0` for all six of `build.sh`'s targets (compile check by the grill's agent, nothing run on a target). `yalue/onnxruntime_go` needs cgo and a C cross-toolchain per target, and `shota3506/onnxruntime-purego` does not compile for Windows (`purego.Dlopen` undefined). So the reader is pure Go over purego: cross-built from one Linux host like nib, with the runtime a shared library beside it. pure-onnx is young (v0.0.1, 8 stars), so P01.S02 reads its source for what it calls, and a fallback to yalue with Zig is named, not built.
**(grill pin G3: one thread count, everywhere, 2026-12-09)** ONNX Runtime's default thread count is the number of physical cores (its threading docs), and a parallel reduction can change the last bits with the thread count (onnxruntime issue 23396). The reader fixes `intra_op_num_threads` to one value for every machine. The value is the one P01.S02 measures. Measured here (offline, telemetry off, 300 crops, nothing else running): 1 and 4 threads read identically, and both match the earlier 2-thread run; 1,274 ms a formula on one thread, 597 ms on four. So on this machine the thread count changed speed and nothing else, and P01.S02 is free to pick by speed.
**(grill pin G4: the model's version, 2026-12-09)** Two revisions exist: `pix2text-mfr` (2024, vocabulary 1,200, the one measured) and `pix2text-mfr-1.5` (2025-07, vocabulary 1,868, "more real-world images"). Both are MIT on the model card, and neither repo holds a LICENSE file or names its training data. P01.S02 measures both on the 17 tuned sources and pins one by its digest and Hugging Face revision. They are never compared on the fresh sources, which only D7 reads.

### D3 — The reader is an optional download the person installs, and Nib links to it *(assumed: Dan may prefer a download Nib starts)*
`build.sh` builds the reader, the ONNX Runtime library and the model into one archive per platform. `build.sh --publish` attaches it to the release beside nib. Nib looks for it beside its own executable, then in the per-user data directory, then on PATH, through `toolpath.go`'s one door. Helper Programs gains a row that links Nib's release page. Nib downloads nothing (L5), so no new network surface and no update path to the model. The alternative is a download Nib starts from Helper Programs through ADR-102's download door; it is reversible later and adds a network call.
**(grill pin G5: Helper Programs, 2026-12-09)** Today the page's lead says "None comes with Nib" (`web/index.html:925`), and `Vendor()`'s comment says "never a direct installer URL and never a mirror" (`missingtool.go:115-117`). The reader's row is the first that Nib itself publishes, so both are reworded in the slice that adds it, and `Vendor()` for it is Nib's release page. Nothing looks beside nib's executable or in a per-user directory today (`toolpath.go` reads PATH and fixed install globs: `lookTool` `:73-93`), so that candidate is new code in the one door, not a second lookup. The tool tests that list tools are hand lists (`helperpage_test.go:21`, `missingtool_test.go:56,78`, `missingtooldoor_test.go:36-40`, each missing some tools): the slice turns them into one census over `MissingTool`'s values.
**(grill pin G6: Intel Macs, 2026-12-09)** Microsoft ships no x86_64 macOS ONNX Runtime after 1.23.2, and 1.24 and later need macOS 14 (1.24.1 release notes). darwin/amd64 either pins 1.23.2, which is API 22 and in pure-onnx's range, or builds the runtime from source with `--no_telemetry`. P03 decides by building it. A target that does not build is declared on the release page and in `external-validation.md`, never shipped broken.
**(grill pin G7: notices, 2026-12-09)** `gen-notices.sh` collects Go modules and hand-written sections, and `TestEveryVendoredThingIsInTheNotices` covers only `web/vendor` and the fonts (`notices_test.go:99-132`). So a model or native library would ship with no test noticing a missing notice. The reader's archive carries:
  - ONNX Runtime's `LICENSE` and `ThirdPartyNotices.txt` (335 KB, about 70 components, Eigen under MPL-2.0 among them);
  - the model's MIT notice with its revision;
  - a notices census over the archive's own file list.
  The licence review of the model's unstated training data is out of this arc (`/licensereview`), and is recorded as residue.

### D4 — Nib reads the model's LaTeX itself, through a closed grammar *(auto-adopted)*
The 2026-12-09 measurement converted the model's LaTeX with pandoc, which Nib does not ship. A pure-Go reader turns the LaTeX subset the model emits into `internal/mathml`'s closed tree, and refuses anything outside its grammar. A refusal is a disagreement, so the formula keeps the floor. The reader's output is untrusted text: length-capped, time-limited, never markup. pandoc stays on the reference side of the instrument only.
**(grill pin G8: write the grammar, do not vendor one, 2026-12-09)** The only maintained pure-Go converter is `wyatt915/treeblood` (MIT, v0.0.1, 17 stars). It expands `\newcommand`/`\def` and treats an unknown command as an operator name, both wrong for untrusted model output. texmath is GPL-2.0. Temml (MIT) is JavaScript. So D4 is Nib's own recursive-descent reader. Its grammar is the commands the model actually emitted on the 10,733 crops of 2026-12-09 (counted in P01.S03), and everything else is refused. The model's output is space-separated tokens (`\mathrm { m o d }`; Pix2Text's own `latex_ocr.py` post-processing strips them), so the reader joins a spaced letter run inside `\mathrm{}`/`\operatorname{}` as one name. pandoc stays the reference side's.

### D5 — The model is asked only about formulas with a tree, and sees the floor's own crop *(auto-adopted)*
A formula with no tree cannot agree, so the model is not run for it. The model reads the crop `CropFormulas` already makes, the same pixels, from one door. A formula with no crop (pdftocairo missing, or over the crop budget) gets no MathML.
**(grill pin G9: the crop the model saw, 2026-12-09)** The measurement cut grayscale page renders at 300 dpi with 0.5 pt of margin. `CropFormulas` makes colour crops with no margin (`formulacrop.go:103-145`), and above 5 formulas on a page it draws the page once as TIFF and cuts in Go (`:92`, `:392-433`). So the two crops are not the same pixels. The reader owns its preprocessing (margin, grayscale, resize), and the crop door is not changed for it. P01.S02's acceptance compares the door's answers with the runner's, and D7 is measured through the door. That is what makes the measured number the shipped number.
**(grill pin G10: no deadlock, 2026-12-09)** `ImportGate` is two wide (`importdoor.go:118`) and every caller runs one process per call through `Run`/`RunWait` (`gate.go:104-128`). No producer keeps a child process alive: there is no `StdinPipe` anywhere in the tree. A reader held for a whole export while that export's crops wait for slots would deadlock two exports. So the order is fixed:
  1. all crops are made and every crop slot is released;
  2. one slot is then held for the reader's whole run;
  3. the reader is ended by the export's context and by `Server.Shutdown` (ADR-185's one teardown).
  A census holds that nothing takes a crop slot while holding the reader's.

### D6 — MathML is asked for per export, and bounded by a budget *(assumed)*
At ~1-1.6 s per formula on two threads (measured, under load), a 20,000-formula book takes hours. So MathML is opt-in:
- **Window:** a box on Document as… for html and epub, shown only when the reader is found.
- **CLI:** `nib export --mathml`.
**(grill pin G11: the option has no road yet, 2026-12-09)** `exportdoc.Export(ctx, pdf, format, title)` takes no options (`exportdoc.go:107`); it builds `read.Options` without `Trees` (`:123`). The slides path calls `read.Pictures` itself (`:328`). Nothing in production sets `Trees` or `ExportOptions.Formulas` true. So `Export` gains an options value carried from the route's query and the CLI flag. html and epub are the formats that read it; every other format ignores it by name, not by accident.
**(grill pin G12: speed levers are measured, not assumed, 2026-12-09)** The published model has no cached decoder, so each greedy step re-runs the decoder over the whole prefix. Third-party re-exports report about 2× from a KV-cache decoder (`strangelab/pix2text-mfr-onnx-cache`, 32 strings unchanged) and about 3.7× from int8 plus cache (30 synthetic formulas, a Rust runtime). int8 has a documented AVX2/AVX-512-without-VNNI saturation difference in ONNX Runtime's quantization docs. P01.S02 may export its own cached decoder from the pinned weights, never a third party's, and only if its outputs are identical on the 10,733 crops. int8 is out (G3's agreement across machines comes first).

A per-export model budget (count and wall time, numbers measured in P01) stops asking the model; the formulas past it keep the floor and are counted `over-model-budget`. The window says how far along the export is and cancels when the window closes (PLAN-pdf-maths D6's pins).

### D7 — The go/no-go is PLAN-pdf-maths D10's bar, on what is WRITTEN, on sources nothing was tuned on *(auto-adopted for the bar; the misstatement rule is assumed)*
Continue to P02 only if both hold:
- **Wrong:** at most 1% of the formulas written as MathML are misstatements, as a one-sided 95% Clopper-Pearson upper bound.
- **Coverage:** at least 60% of tree-bearing formulas are written as MathML, as a 95% lower bound.

**Population.**
- At least 1,000 written formulas from fresh held-out sources, drawn after this plan was written. The 17 tuned sources and the 4 scored 2026-12-09 shaped the gate, so they do not count.
- No source contributes more than a third; otherwise the leave-one-source-out bound is reported too, and the worse one governs.
- Measured through the shipped path: the reader of D2 and the converter of D4, never the experiment's runner or pandoc.

**Labelling.**
- Every formula scored wrong is hand-labelled, plus a random 300 of those scored right. PLAN-pdf-maths D10's external-pass pin applies: the go test reads labelled-wrong plus right × the sample's upper mislabel bound.
- Labels are made by an independent agent given the LaTeX source, the crop and the written output, never the scorer's verdict.

**What counts as a misstatement.** MathML that states something the page does not, read in context:
- A region edge whose remainder is written as text beside it is not a misstatement.
- A glyph lost, replaced or reordered is.
**(grill pin G13: the number must hold on the user's CPU, 2026-12-09)** CPU kernels are picked at start-up by instruction set (`mlas/lib/platform.cpp`: SSE, AVX, FMA3/AVX2, AVX-512F on x86; NEON, I8MM, SVE on ARM), with no override and no CPU deterministic mode (`SetDeterministicCompute` covers GPU kernels). Readings can differ in the last bits across machines, and a greedy token flips where two logits nearly tie. The rate is unmeasured. A flip mostly turns agreement into disagreement, which keeps the floor. But D7's bound is measured on this machine's instruction set (AVX2/AVX-512 x86), so the reader's readings of the go/no-go crops are repeated on an ARM machine and on an x86 machine without AVX-512 (`external-validation.md`). A difference rate above 0.5% re-opens D7 for that architecture.

The third verdict (excluded beyond 5%) and NOT RUN are both no-go.

### D8 — The instrument must reach the fresh sources first *(auto-adopted; folds /pending 1014)*
On 2026-12-09 the corpus instrument scored 4 of 15 held-out sources. Ten were excluded `count-differs` at `internal/pdfops/mathcorpus_test.go:582`, so no fresh population can reach D7's 1,000. Pairing becomes tolerant of count differences: it pairs by SyncTeX position, and an unpaired formula is counted, never a reason to drop the source. Diagram labels (xy-pic) are counted apart from false positives.
**(grill pin G14: what pairs today, 2026-12-09)** Placement is already per formula by SyncTeX (`mathcorpus_test.go:36-45`, `:648-660`), and the reference MathML is paired by construction, one pandoc paragraph per scanned formula (`pandocMathML` `:880-888`). The exclusion is a whole-source count comparison (`:580-590`), with `split-differs` beside it (`:606-609`). Relaxing it touches `TestATransientExclusionIsNeverResumed` (`mathcorpus_rules_test.go:374`) and `pandocMathML`'s own mismatch error (`:886`). The fix is to pair the scanner's formulas with pandoc's in order where the two lists differ only by the formulas one side lacks, and to count each unpaired one.

### D9 — The writer is PLAN-pdf-maths P04.S01's, with its pins *(auto-adopted)*
Carried in full:
- An allowlist serializer from the closed tree, with closed element and attribute lists: no `href`, `maction`, `annotation-xml` or `mglyph`.
- `alttext` and `display="block"` allowed; leaves through `esc`.
- `properties="mathml"` on `content.xhtml` only when it holds maths.
- Hostile fixtures, a strict XML parse, and EPUBCheck RUN with 0 errors.
- `alttext` equal to the same formula's floor alt text.
- The `export-mathml` capability.

docx, odt, pptx, md and txt are unchanged (PLAN-pdf-maths D8).

### D10 — One outcome table, extended *(auto-adopted)*
PLAN-pdf-maths D6's table gains `mathml` (written), and floor causes `not-asked` (MathML off), `no-reader`, `reader-unknown` (handshake refused), `reader-failed`, `reader-refused` (D4's grammar), `disagreed` and `over-model-budget`. One list of constants in `docmodel`; facts keys move `pinnedFactsKeys`; every key is read by `exportReport` and the CLI.

## Out of scope
MathML from the model alone (87% right unaided; not gated); a formula with no tree; shape-drawn maths (PLAN-pdf-maths D11); marking a missed formula (/pending 1013, which will feed this gate once built); OMML and ODF formula objects; content MathML; GPU execution; editing formulas.

## Residue (true, the path runs without it)
- The model's training data is unstated by its vendor (both model cards, the V1.0 and V1.5 articles, the README); MIT is stated on the cards only. A licence review of the weights is `/licensereview`'s, after this arc.
- The 2026-12-09 runs left `~/.cache/Microsoft/DeveloperTools/.onnxruntime/` on this machine (G1); whether to remove it is Dan's.
- The 140 region-edge cases of 2026-12-09 are shared with the floor's crop; better regions are /pending 1012's line of work, not this plan's.

## Which stages ran
Stage 1 seed: autonomous /discuss, 2026-12-09. Stage 2 grill: 2026-12-09, pins G1-G14. Stages 3-6: proportioned to a feature in a shipped repo, as PLAN-pdf-maths and PLAN-image-edit were; each phase opens with `/createcode`'s firming. Stage 7: `/plan-review`. Stage 8: not needed (shipped repo, no P00).

## Build order

### P01 — The second reader exists, and the gate is measured on sources nothing was tuned on
**Path:** a fresh arXiv source → the corpus instrument pairs its formulas (D8) → each tree-bearing formula's floor crop (D5) → `nib-mathreader` (D2) → LaTeX → D4's converter → `mathml.Canonical` against the tree → a per-formula verdict and time → D7's verdict.
Goal: Nib can ask the model about a formula through its own door, and knows on fresh sources whether agreement is trustworthy.
Exit criteria: the instrument scores at least 12 of 15 fresh sources; the reader and converter run through the shipped door; D7's verdict is recorded (go, no-go, or insufficient) with its labels; per-formula time and the export budget are measured and written down.

#### P01.S01 — The instrument scores what it reads *(D8; /pending 1014)*
Scope: pairing by SyncTeX position with unpaired formulas counted; diagram labels apart; a fresh source list drawn (OAI-PMH, dated after 2026-12-09, CC BY/CC0, single `.tex`).
Acceptance: the 15 held-out sources of 2026-12-09 score at least 12 (today 4); no source is dropped for a count difference; the 17-source numbers do not move except by the newly paired formulas.

#### P01.S02 — The reader program and its door *(D2, D5)*
Scope: `cmd/nib-mathreader` (ONNX Runtime, the pinned model, framed protocol, handshake); nib's door that finds it (`toolpath.go`), starts one per export under the gate, feeds `CropFormulas`' crops, and reads answers length- and time-capped.
Acceptance: the door's answers match the 2026-12-09 runner's on its 10,733 crops, or every difference is explained; a reader with a different model digest is refused `reader-unknown`; the reader opens no socket (a test); no change to `./cmd/nib`'s `CGO_ENABLED=0` build.

#### P01.S03 — The converter and the go/no-go *(D4, D7)*
Scope: the closed LaTeX grammar into `internal/mathml`'s tree; the instrument scores through the door and converter; D7's run on the fresh sources, with labels.
Acceptance: the converter refuses everything outside its grammar (fuzz target); D7's verdict recorded with its bounds, labels and population; P02's marker set or lifted by that verdict.

### P02 — MathML in html and epub behind the gate *(blocked — P01.S03 records D7's verdict; only a "go" lifts it)*
**Path:** Document as… (html/epub, MathML ticked) or `nib export --mathml` → `read.Read` with trees → the floor's crops → the reader → agreement → the model carries the tree → html/epub write MathML; every other formula keeps the floor, counted by cause.
Goal: a formula both readers agree on reaches html and epub as MathML.
Exit criteria: every corpus EPUB passes EPUBCheck, RUN, with 0 errors; the hostile fixtures are refused or escaped; the count written as MathML equals the agreement count; `export-mathml` is listed; the budget holds on the corpus's largest book.

#### P02.S01 — The writer, the option, the budget and the counts *(D6, D9, D10)*
Sketch: PLAN-pdf-maths P04.S01's writer and pins; the window's box and `--mathml`; the budget; the outcome table and facts.

### P03 — The reader ships for every platform Nib ships *(D3)*
Goal: a person on any of Nib's six targets can install the reader from the release and Nib finds it.
Exit criteria: `build.sh` builds the reader archive for every target it can, and any target it cannot is declared with its reason; Helper Programs lists the reader with Nib's release page; `gen-notices.sh` carries the model's and the runtime's licences; tier 3 finds a reader placed beside the binary.

#### P03.S01 — Build, publish, find, and say *(sketch)*
