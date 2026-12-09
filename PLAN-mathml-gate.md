# PLAN — MathML in html and epub, written only where two independent readers agree

*Dateline: opened 2026-12-09 from /pending 1011 after Dan chose "A — plan it" (closing batch of `/runpending 1012, 1011 and optional onnx`). Premise measurement: `memory/instruments/mathml-agreement-gate-2026-12-09.md`. Stage 1 seed by autonomous /discuss the same day (tags below). Stage 2 grill the same day: three fresh agents (ONNX Runtime portability and determinism; the model's licence and LaTeX converters; the plan's claims against the code) and two runs here (the runtime's telemetry; readings across thread counts) — fourteen grill pins below, two of them changing a law. Stage 7 `/plan-review` the same day (hand-off `memory/plan-reviews/2026-12-09.md`): eleven seats (the seven of `bullpen/plan.md`, the verification and crypto packs, the repo's privacy/local-first and PDF/accessibility/user seats); 22 criticals (12 distinct) and 64 warnings, adopted as pins below; remedies naming a mechanism were run first, and one critical (`os.Setenv` not reaching C in a purego binary) was refuted by running it. One question is parked for Dan (L5). Phase 5: 5 slices, no merge (each pair kept for a named reason).*

**Conventions.** Decisions carry this plan's date (2026-12-09) unless a pin says otherwise. Coordinates and ids of another plan are always prefixed with its file name (`PLAN-pdf-maths` D10, P04.S01). *The tree* is `internal/mathgeom`'s reading of a formula region (ADR-233). *The model* is pix2text-mfr, an image-to-LaTeX recogniser. *The reader* is the helper program that runs the model (D2). *Agreement* is D1's test. *The floor* is PLAN-pdf-maths D6's picture with linear alt text.
**(plan-review pin: one word per thing, 2026-12-09)** *The reader* is only the program `nib-mathreader`. D4's LaTeX parser is *the LaTeX parser*, never "a reader". *The door* is nib's code that finds, checks, starts and talks to the reader. *The tree* is always `mathgeom`'s.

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
  **(plan-review pin: the tree written is mathgeom's, 2026-12-09)** *(supersedes "MathML reaches a writer as the model's closed tree" as wording)* The tree written is `mathgeom`'s. The LaTeX parser's tree exists only for the `Canonical` comparison and is discarded. A census holds that no writer's input comes from the LaTeX parser's package. The model's text never reaches an EPUB.
  **(plan-review pin: telemetry, enforced where it can be seen, 2026-12-09)** *(supersedes G1's "sets `ORT_DISABLE_TELEMETRY=1` in its own environment" and "nib starts the reader with that variable set as well" as mechanisms)* `toolEnv` does not carry the variable and keeps the real `HOME` (`convertproc.go:36-45`).
  - The door builds the reader's `cmd.Env` as `toolEnv(...)` plus `ORT_DISABLE_TELEMETRY=1`, with `HOME`, `XDG_CACHE_HOME`, `XDG_DATA_HOME`, `LOCALAPPDATA` and `APPDATA` pointed into the export's own temp directory (`internal/tempdir`). Any write the runtime makes then lands where the sweep owns it.
  - The reader refuses to load the library unless the variable is in its starting environment.
  - After creating its environment, the reader also calls the runtime's API to disable telemetry events.
  - Run here 2026-12-09: a `CGO_ENABLED=0` purego program's C `getenv` sees both a variable from its starting environment and one set by `os.Setenv`, on Linux. Windows is unverified.
  - The no-network test watches system calls (`strace -f -e trace=socket,connect`, Linux) and goes red on any `AF_INET`/`AF_INET6` socket. It no longer relies only on a refused connect, which leaves no trace. Every other target's run is an `external-validation.md` line that blocks that target's release (P03).
  - Whether the libraries ship with the uploader compiled out everywhere is Dan's question 1 (closing batch).

## Decisions

Tagged `auto-adopted` (correctness settled it), `assumed` (a defensible judgment on Dan's behalf, his to reverse), `Dan` (his call).

### D1 — MathML only where the tree and the model agree *(Dan, 2026-12-09)*
A formula is written as MathML only when the tree exists and the model's reading, converted by D4 and canonicalised, is identical to the tree under `mathml.Canonical`. Everything else keeps the floor exactly as today. Dan chose this plan over deferring or declining it, on the measurement above.

### D2 — The model runs in a reader program Nib builds, never inside nib *(auto-adopted; the name `nib-mathreader` is assumed)*
ONNX Runtime needs a native library, and nib is pure Go (L4). The reader is a separate program built from this repo (`cmd/nib-mathreader`), started once per export under the gate and fed crops over a framed stdin/stdout stream (ADR-225's framing). It carries the model's SHA-256 and answers a version handshake (protocol version, model digest, runtime version). nib refuses a reader whose answer it does not know: the measurement holds for those weights and that preprocessing only.
**(grill pin G2: the binding, 2026-12-09)** *(supersedes "`cmd/nib-mathreader`" as a cgo program implicitly)* `github.com/amikos-tech/pure-onnx` (MIT, purego) compiled `CGO_ENABLED=0` for all six of `build.sh`'s targets (compile check by the grill's agent, nothing run on a target). `yalue/onnxruntime_go` needs cgo and a C cross-toolchain per target, and `shota3506/onnxruntime-purego` does not compile for Windows (`purego.Dlopen` undefined). So the reader is pure Go over purego: cross-built from one Linux host like nib, with the runtime a shared library beside it. pure-onnx is young (v0.0.1, 8 stars), so P01.S02 reads its source for what it calls, and a fallback to yalue with Zig is named, not built.
**(grill pin G3: one thread count, everywhere, 2026-12-09)** ONNX Runtime's default thread count is the number of physical cores (its threading docs), and a parallel reduction can change the last bits with the thread count (onnxruntime issue 23396). The reader fixes `intra_op_num_threads` to one value for every machine. The value is the one P01.S02 measures. Measured here (offline, telemetry off, 300 crops, nothing else running): 1 and 4 threads read identically, and both match the earlier 2-thread run; 1,274 ms a formula on one thread, 597 ms on four. So on this machine the thread count changed speed and nothing else, and P01.S02 is free to pick by speed.
**(grill pin G4: the model's version, 2026-12-09)** Two revisions exist: `pix2text-mfr` (2024, vocabulary 1,200, the one measured) and `pix2text-mfr-1.5` (2025-07, vocabulary 1,868, "more real-world images"). Both are MIT on the model card, and neither repo holds a LICENSE file or names its training data. P01.S02 measures both on the 17 tuned sources and pins one by its digest and Hugging Face revision. They are never compared on the fresh sources, which only D7 reads.
**(plan-review pin: nib checks the files, the reader does not vouch for itself, 2026-12-09)** *(supersedes "carries the model's SHA-256 and answers a version handshake… nib refuses a reader whose answer it does not know" as the integrity mechanism)* A reader that reports its own digest is checked only by itself. So:
- One committed manifest, `build/mathreader.lock`, names the reader's version, the model's Hugging Face revision and SHA-256, and the runtime's version and SHA-256 per target. `build.sh`, the reader, nib's table of accepted readers and the notices all read it, and it is the only home of those facts.
- nib embeds, per target, the SHA-256 of every reader build it accepts: the binary, the runtime library and the model. Before starting a found reader it hashes the three files it resolved, and refuses `reader-unknown` on any mismatch.
- The reader hashes the model bytes it hands to the runtime (one read, loaded from memory) and refuses on a mismatch.
- The handshake carries the protocol version only, and is described as a compatibility check.
- The binary's digest covers its compiled preprocessing (margin, grayscale, resize, thread count), so the configuration that was measured is the configuration that runs.
**(plan-review pin: the library is loaded by path, 2026-12-09)** The reader loads the runtime by absolute path from its own resolved directory (`os.Executable` plus `EvalSymlinks`): on Windows with `LoadLibraryExW` and `LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32`, elsewhere with `dlopen` on that path. A bare name could load a system copy (Windows ML's, or `/usr/lib`'s, possibly with telemetry), and `toolEnv` already drops `LD_LIBRARY_PATH` (`convertproc.go:40-45`). The runtime version the handshake reports comes from the loaded library, never a constant.
**(plan-review pin: the reader has its own version, 2026-12-09)** The reader's version changes only when its model, runtime or preprocessing does. nib's table carries every reader build it accepts, so a nib update does not strand an installed reader. When nib refuses a reader, Helper Programs says the reader is older or newer than this Nib accepts and links the release that matches.
**(plan-review pin: the protocol, 2026-12-09)** *(supersedes "ADR-225's framing" as the protocol's definition; ADR-225 is a one-way stream)* Lockstep request and answer: nib writes one framed crop (a JSON header plus exactly `bytes` bytes), then reads one framed answer before writing the next. There is never more than one crop in flight, so neither pipe can fill while the other side waits.
- nib refuses any answer header claiming more than 64 KiB, before allocating.
- Tokens are capped at the model's `max_length`, and each formula has a time cap.
- LaTeX nesting deeper than 32 is `reader-refused`.
- The reader's stderr goes through a `tailBuffer` (ADR-203).
- The reader decodes and resizes the crop itself and refuses one over 4 MP (ADR-230's cap), so the runtime never sees dimensions a document chose.
**(plan-review pin: lifetime, 2026-12-09)** The reader starts through the converter door's lifetime machinery, as every outside tool does (`pdfa_gs.go:153-175`): its own process group, `killTreeOnCancel`, and `registerConverter` so `KillConverters` reaches it on Quit, idle exit and SIGTERM. The next start's sweep removes its temp directory after a crash.
**(plan-review pin: threads, 2026-12-09)** *(amends G3)* Measured: 1 and 4 threads read identically on 300 crops. The reader uses `min(4, physical cores)` threads. P01.S02 repeats the equality over 1, 2 and 4 threads on 1,000 crops. Any difference reverts this pin to one fixed count everywhere.

### D3 — The reader is an optional download the person installs, and Nib links to it *(assumed: Dan may prefer a download Nib starts)*
`build.sh` builds the reader, the ONNX Runtime library and the model into one archive per platform. `build.sh --publish` attaches it to the release beside nib. Nib looks for it beside its own executable, then in the per-user data directory, then on PATH, through `toolpath.go`'s one door. Helper Programs gains a row that links Nib's release page. Nib downloads nothing (L5), so no new network surface and no update path to the model. The alternative is a download Nib starts from Helper Programs through ADR-102's download door; it is reversible later and adds a network call.
**(grill pin G5: Helper Programs, 2026-12-09)** Today the page's lead says "None comes with Nib" (`web/index.html:925`), and `Vendor()`'s comment says "never a direct installer URL and never a mirror" (`missingtool.go:115-117`). The reader's row is the first that Nib itself publishes, so both are reworded in the slice that adds it, and `Vendor()` for it is Nib's release page. Nothing looks beside nib's executable or in a per-user directory today (`toolpath.go` reads PATH and fixed install globs: `lookTool` `:73-93`), so that candidate is new code in the one door, not a second lookup. The tool tests that list tools are hand lists (`helperpage_test.go:21`, `missingtool_test.go:56,78`, `missingtooldoor_test.go:36-40`, each missing some tools): the slice turns them into one census over `MissingTool`'s values.
**(grill pin G6: Intel Macs, 2026-12-09)** Microsoft ships no x86_64 macOS ONNX Runtime after 1.23.2, and 1.24 and later need macOS 14 (1.24.1 release notes). darwin/amd64 either pins 1.23.2, which is API 22 and in pure-onnx's range, or builds the runtime from source with `--no_telemetry`. P03 decides by building it. A target that does not build is declared on the release page and in `external-validation.md`, never shipped broken.
**(grill pin G7: notices, 2026-12-09)** `gen-notices.sh` collects Go modules and hand-written sections, and `TestEveryVendoredThingIsInTheNotices` covers only `web/vendor` and the fonts (`notices_test.go:99-132`). So a model or native library would ship with no test noticing a missing notice. The reader's archive carries:
  - ONNX Runtime's `LICENSE` and `ThirdPartyNotices.txt` (335 KB, about 70 components, Eigen under MPL-2.0 among them);
  - the model's MIT notice with its revision;
  - a notices census over the archive's own file list.
  The licence review of the model's unstated training data is out of this arc (`/licensereview`), and is recorded as residue.
**(plan-review pin: where the reader lives, 2026-12-09)** *(supersedes D3's "beside its own executable, then in the per-user data directory, then on PATH" as the lookup order)* The .deb puts nib in `/usr/bin` (`build/nfpm.yaml:40`), where a person cannot unpack an archive. And PATH and the directory beside nib are both places another program can plant a file. So the reader is looked for in exactly one place: the per-user data directory, `<data dir>/nib/mathreader/` (`~/.local/share`, `%LOCALAPPDATA%`, `~/Library/Application Support`). It is never looked for on PATH.
- On Unix, a candidate whose file or directory is writable by group or others is refused.
- The library and the model are taken only from the found binary's directory.
- This is a second function in `toolpath.go` (`lookReader`), because `lookTool`'s rule that PATH wins (`:73-78`) is right for every other tool.
- Helper Programs says where to unpack the archive and has a button that opens that folder.
**(plan-review pin: the update check, 2026-12-09)** `assetURL` takes the first asset whose name contains `-<goos>-<goarch>` and does not end in `.deb` (`internal/server/update.go:158-169`), and for a managed install the first `_<arch>.deb`. A reader archive named the same way would be offered as nib's own update. So reader assets are named `mathreader-<version>-<goos>-<goarch>.zip`, are never packaged as a `.deb`, and `assetURL` matches only names that begin `nib-` or `nib_`. A test fails on a reader-named asset.
**(plan-review pin: the release's trust, 2026-12-09)** The reader archive goes into `SHA256SUMS` and the assets array (`build.sh:61-78`). Its trust path is TLS to GitHub, the same as nib's own download. That is written into the repo's cryptographic inventory, as the global rule requires for an update path that trusts TLS alone. The digests nib embeds (above) are what bind a found reader to the nib that runs it.
**(plan-review pin: notices for the reader's own Go code, 2026-12-09)** `gen-notices.sh` reads `go list -deps ./cmd/nib` only (`:86`), and the reader links `pure-onnx` (MIT) and `purego` (Apache-2.0). The reader's archive carries its own notices, generated from `go list -deps ./cmd/nib-mathreader` plus G7's runtime and model files. A census compares the archive's file list against those notices.
**(plan-review pin: first run on macOS and Windows, 2026-12-09)** An unpacked unsigned binary and library are held by Gatekeeper's quarantine and SmartScreen. The reader follows whatever nib's own releases do on those systems, and Helper Programs says the same thing nib's install notes say. It is declared per target in P03, never discovered by a user.

### D4 — Nib reads the model's LaTeX itself, through a closed grammar *(auto-adopted)*
The 2026-12-09 measurement converted the model's LaTeX with pandoc, which Nib does not ship. A pure-Go reader turns the LaTeX subset the model emits into `internal/mathml`'s closed tree, and refuses anything outside its grammar. A refusal is a disagreement, so the formula keeps the floor. The reader's output is untrusted text: length-capped, time-limited, never markup. pandoc stays on the reference side of the instrument only.
**(grill pin G8: write the grammar, do not vendor one, 2026-12-09)** The only maintained pure-Go converter is `wyatt915/treeblood` (MIT, v0.0.1, 17 stars). It expands `\newcommand`/`\def` and treats an unknown command as an operator name, both wrong for untrusted model output. texmath is GPL-2.0. Temml (MIT) is JavaScript. So D4 is Nib's own recursive-descent reader. Its grammar is the commands the model actually emitted on the 10,733 crops of 2026-12-09 (counted in P01.S03), and everything else is refused. The model's output is space-separated tokens (`\mathrm { m o d }`; Pix2Text's own `latex_ocr.py` post-processing strips them), so the reader joins a spaced letter run inside `\mathrm{}`/`\operatorname{}` as one name. pandoc stays the reference side's.
**(plan-review pin: the grammar is the pinned model's, 2026-12-09)** The grammar is counted from the PINNED model's emissions (G4), re-run on the 10,733 crops if v1.5 is pinned, never from v1's emissions alone.
**(plan-review pin: the canonicaliser is now a gate, 2026-12-09)** `mathml.Canonical`'s contract was written for the instrument: an over-eager canonicaliser "can only lower the silently-wrong count" (`internal/mathml/canonical.go`). As a gate it does the opposite and raises false agreement. Its contract is restated for both roles. A negative-fixture test holds pairs that must stay distinct (an overline against none, ′′ against ″ where they differ in meaning, a missing operand). Any change to it, to `mathgeom`, to the LaTeX parser or to the carve-out moves a committed golden (below, QA).

### D5 — The model is asked only about formulas with a tree, and sees the floor's own crop *(auto-adopted)*
A formula with no tree cannot agree, so the model is not run for it. The model reads the crop `CropFormulas` already makes, the same pixels, from one door. A formula with no crop (pdftocairo missing, or over the crop budget) gets no MathML.
**(grill pin G9: the crop the model saw, 2026-12-09)** The measurement cut grayscale page renders at 300 dpi with 0.5 pt of margin. `CropFormulas` makes colour crops with no margin (`formulacrop.go:103-145`), and above 5 formulas on a page it draws the page once as TIFF and cuts in Go (`:92`, `:392-433`). So the two crops are not the same pixels. The reader owns its preprocessing (margin, grayscale, resize), and the crop door is not changed for it. P01.S02's acceptance compares the door's answers with the runner's, and D7 is measured through the door. That is what makes the measured number the shipped number.
**(grill pin G10: no deadlock, 2026-12-09)** `ImportGate` is two wide (`importdoor.go:118`) and every caller runs one process per call through `Run`/`RunWait` (`gate.go:104-128`). No producer keeps a child process alive: there is no `StdinPipe` anywhere in the tree. A reader held for a whole export while that export's crops wait for slots would deadlock two exports. So the order is fixed:
  1. all crops are made and every crop slot is released;
  2. one slot is then held for the reader's whole run;
  3. the reader is ended by the export's context and by `Server.Shutdown` (ADR-185's one teardown).
  A census holds that nothing takes a crop slot while holding the reader's.
**(plan-review pin: the reader's own gate, 2026-12-09)** *(supersedes G10 step 2's "one slot is then held", which held an `ImportGate` slot)* `ImportGate` is two wide and shared by every outside tool (`importdoor.go:116-118`). Holding one slot for hours would halve imports, PDF/A and other exports' crops. So the reader runs under its own gate, `gate.New(1, 0)` per process, with D6's budget as its run budget. Crops still finish first (G10 step 1), so there is no ordering to police. G10's census is replaced by a test that runs two MathML exports and an import at once and asserts that all three finish.
**(plan-review pin: the crop the reader sees, 2026-12-09)** *(amends G9)* The measurement's crops had a 0.5 pt margin. The premise records an overline whose bar lay outside an unpadded crop, so the reader's crops are cut with that margin. They come from the same door call, which gains a margin argument used only for the reader's copy; the floor's pictures are unchanged and `exportfidelity.sh` must not move. Grayscale and resizing stay in the reader.

### D6 — MathML is asked for per export, and bounded by a budget *(assumed)*
At ~1-1.6 s per formula on two threads (measured, under load), a 20,000-formula book takes hours. So MathML is opt-in:
- **Window:** a box on Document as… for html and epub, shown only when the reader is found.
- **CLI:** `nib export --mathml`.
**(grill pin G11: the option has no road yet, 2026-12-09)** `exportdoc.Export(ctx, pdf, format, title)` takes no options (`exportdoc.go:107`); it builds `read.Options` without `Trees` (`:123`). The slides path calls `read.Pictures` itself (`:328`). Nothing in production sets `Trees` or `ExportOptions.Formulas` true. So `Export` gains an options value carried from the route's query and the CLI flag. html and epub are the formats that read it; every other format ignores it by name, not by accident.
**(grill pin G12: speed levers are measured, not assumed, 2026-12-09)** The published model has no cached decoder, so each greedy step re-runs the decoder over the whole prefix. Third-party re-exports report about 2× from a KV-cache decoder (`strangelab/pix2text-mfr-onnx-cache`, 32 strings unchanged) and about 3.7× from int8 plus cache (30 synthetic formulas, a Rust runtime). int8 has a documented AVX2/AVX-512-without-VNNI saturation difference in ONNX Runtime's quantization docs. P01.S02 may export its own cached decoder from the pinned weights, never a third party's, and only if its outputs are identical on the 10,733 crops. int8 is out (G3's agreement across machines comes first).
**(plan-review pin: the budget is counted, not timed, 2026-12-09)** A wall-time budget makes the output depend on how busy the machine is. The budget is a formula count, measured in P01, with a per-formula time cap and a whole-export wall-time ceiling as safety stops. Both stops are counted as causes, so a run that hit one says so. The default holds the corpus's largest book under PLAN-pdf-maths's 10-minute ceiling plus the measured model time. The figure is written in P01.S03.
**(plan-review pin: the option is always visible, 2026-12-09)** The MathML box shows on Document as… for html and epub whether or not the reader is found. When it is missing, the box is off and its reason links Helper Programs (ADR-189's precedent: a choice the machine cannot make stays visible with its reason). The box states the cost in minutes for this document, from the formula count and the measured rate.
**(plan-review pin: progress, 2026-12-09)** The export is one request whose facts arrive in a header after the body (`internal/server/exportdoc.go:41`), and the window's "still working" note appears once at 3 s. P02.S01 adds a progress count on the window's event stream (formulas read of N). The mechanism is unmeasured; it is firmed at P02's phase-open.
**(plan-review pin: --strict, 2026-12-09)** A formula floored for a MathML cause still has its picture, so it is not degraded. `formulasDegraded` (ADR-231) does not count D10's new causes, and `--strict --mathml` refuses only what `--strict` refuses today.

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
**(plan-review pin: a bound that can pass, 2026-12-09)** `parserCounts.bounds()` adds `correct × CP_upper(mislabels, 300) / n` to the wrong bound (`internal/pdfops/mathparsescore_test.go:442-455`). With 0 mislabels in 300 that term alone is ~0.99%, so the go test cannot pass at any true rate. Before any label is made, P01.S03 computes and writes down the correct-sample size and the population n for which a go is reachable at the 2026-12-09 rates (0.25% wrong among agreed), with the joint confidence stated. The run then uses those numbers.
**(plan-review pin: a stopping rule, 2026-12-09)** The fresh source list and its size are fixed and committed (hashed) before the first scored run. Sources are never added after a result is seen. P01's "12 of 15" is the 2026-11-30 held-out list's reach (D8), not the fresh population.
**(plan-review pin: the region-edge exemption is mechanical, 2026-12-09)** The exemption decides go or no-go: counting all 140 edge cases as errors gave 1.8%. So a formula counts as region-short only when the export itself shows the remainder's glyphs written as text immediately beside the MathML, checked from the written output, not judged. Otherwise it is a misstatement. The verdict prints both bounds, and the labeller is handed the check's answer rather than asked to apply the rule.
**(plan-review pin: other CPUs gate their own release, 2026-12-09)** *(amends G13: "re-opens D7" becomes a gate)* A target's reader is released only after its readings of the go/no-go crops are measured on that architecture. The metric is not "readings differ" but agreements that change, either way, against the build machine. At most 0.5% may change, and none from disagreement to a wrong agreement among the labelled set. Until then, that target's line in P03 stays blocked.

The third verdict (excluded beyond 5%) and NOT RUN are both no-go.

### D8 — The instrument must reach the fresh sources first *(auto-adopted; folds /pending 1014)*
On 2026-12-09 the corpus instrument scored 4 of 15 held-out sources. Ten were excluded `count-differs` at `internal/pdfops/mathcorpus_test.go:582`, so no fresh population can reach D7's 1,000. Pairing becomes tolerant of count differences: it pairs by SyncTeX position, and an unpaired formula is counted, never a reason to drop the source. Diagram labels (xy-pic) are counted apart from false positives.
**(grill pin G14: what pairs today, 2026-12-09)** Placement is already per formula by SyncTeX (`mathcorpus_test.go:36-45`, `:648-660`), and the reference MathML is paired by construction, one pandoc paragraph per scanned formula (`pandocMathML` `:880-888`). The exclusion is a whole-source count comparison (`:580-590`), with `split-differs` beside it (`:606-609`). Relaxing it touches `TestATransientExclusionIsNeverResumed` (`mathcorpus_rules_test.go:374`) and `pandocMathML`'s own mismatch error (`:886`). The fix is to pair the scanner's formulas with pandoc's in order where the two lists differ only by the formulas one side lacks, and to count each unpaired one.
**(plan-review pin: pairing, one rule, 2026-12-09)** *(supersedes G14's "pair … in order", the shape the instrument already refused once)* Pairing is per formula by SyncTeX position (D8), and the reference is matched to each formula by its position in the scanned source. An unpaired formula stays in D7's denominator as a counted miss, and the 5% exclusion cap is taken over formulas, not lines, so no count difference can leave the denominator silently.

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
**(plan-review pin: two facts, two fields, 2026-12-09)** *(supersedes D10's "floor causes" as their home)* `docmodel.Math` has one `Outcome` and one `Cause` (`docmodel.go:58-61`), and `FormulaOutcomes.Count` returns as soon as the outcome is `picture` or `mathml` without reading a cause (`:100-108`). And `not-asked` already exists, meaning "pictures not asked" (`MathCauseNotAsked`, `:73`), which `Degraded()` subtracts.
- How a formula was written stays `Outcome`/`Cause`, unchanged.
- Why it is not MathML is a second field, `Math.MathMLCause`, counted by its own `FormulaOutcomes` fields through the same one writer.
- The names are `mathml-off` (replacing the colliding `not-asked`), `no-reader`, `reader-unknown`, `reader-failed`, `reader-refused`, `disagreed`, `over-model-budget`, `over-time`.
- A census fails a cause outside the list, and `pinnedFactsKeys` moves.

## Out of scope
MathML from the model alone (87% right unaided; not gated); a formula with no tree; shape-drawn maths (PLAN-pdf-maths D11); marking a missed formula (/pending 1013, which will feed this gate once built); OMML and ODF formula objects; content MathML; GPU execution; editing formulas.

## Residue (true, the path runs without it)
- The model's training data is unstated by its vendor (both model cards, the V1.0 and V1.5 articles, the README); MIT is stated on the cards only. A licence review of the weights is `/licensereview`'s, after this arc.
- The 2026-12-09 runs left `~/.cache/Microsoft/DeveloperTools/.onnxruntime/` on this machine (G1); whether to remove it is Dan's.
- The 140 region-edge cases of 2026-12-09 are shared with the floor's crop; better regions are /pending 1012's line of work, not this plan's.

## Which stages ran
Stage 1 seed: autonomous /discuss, 2026-12-09. Stage 2 grill: 2026-12-09, pins G1-G14. Stages 3-6: proportioned to a feature in a shipped repo, as PLAN-pdf-maths and PLAN-image-edit were; each phase opens with `/createcode`'s firming. Stage 7: `/plan-review` 2026-12-09, passed with pins; an external pass is owed (brief `memory/plan-reviews/2026-12-09-external-brief.md`). Stage 8: not needed (shipped repo, no P00).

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
**(plan-review pin: acceptance that can fail, 2026-12-09)** *(supersedes "match the 2026-12-09 runner's… or every difference is explained")* Given the same crop bytes, the door's answers equal the throwaway runner's (preprocessing parity: zero differences allowed). On the door's own crops of the 17 tuned sources, agreement coverage and wrong-among-agreed are each within their 95% intervals of the 2026-12-09 figures. Any reader file with a changed byte is refused `reader-unknown` (a test per file). The reader's memory peak is measured on the largest book. The slice is firmed at phase-open and may be cut there, with Dan's okay.

#### P01.S03 — The converter and the go/no-go *(D4, D7)*
Scope: the closed LaTeX grammar into `internal/mathml`'s tree; the instrument scores through the door and converter; D7's run on the fresh sources, with labels.
Acceptance: the converter refuses everything outside its grammar (fuzz target); D7's verdict recorded with its bounds, labels and population; P02's marker set or lifted by that verdict.
**(plan-review pin: a golden that moves, 2026-12-09)** The reader's answers for a committed fixture set (crops, answers, trees, verdicts; the model is not in the repo) are testdata. A test pins the gate's agreement count over them. A change to `mathgeom`, `Canonical`, the LaTeX parser or the carve-out that moves the count fails until the golden is updated, with a line naming the D7 re-run it owes. This is the after-ship oracle.
**(plan-review pin: where the door lives, 2026-12-09)** The door is a leaf package (`internal/mathreader`), imported by `docmodel/read` and by `pdfops`' corpus test, so P01.S03 scores through the shipped door from inside the instrument's package.

### P02 — MathML in html and epub behind the gate *(blocked — P01.S03 records D7's verdict; only a "go" lifts it)*
**Path:** Document as… (html/epub, MathML ticked) or `nib export --mathml` → `read.Read` with trees → the floor's crops → the reader → agreement → the model carries the tree → html/epub write MathML; every other formula keeps the floor, counted by cause.
Goal: a formula both readers agree on reaches html and epub as MathML.
Exit criteria: every corpus EPUB passes EPUBCheck, RUN, with 0 errors; the hostile fixtures are refused or escaped; the count written as MathML equals the agreement count; `export-mathml` is listed; the budget holds on the corpus's largest book.
**(plan-review pin: exit criteria with their own evidence, 2026-12-09)**
- *(supersedes "the count written as MathML equals the agreement count", which one counter satisfies by construction)* Every `<math>` in every corpus EPUB is parsed back with `mathml.ParseXML`, and its tree is equal (not canonically equal) to `mathgeom`'s for that formula. The number parsed back equals the facts' `mathml` count.
- Each `<math>` carries `alttext` and `altimg` pointing at the floor's picture, so a reading system without MathML still shows the formula.
- The reader's Helper Programs row and `MissingTool` entry land in P02.S01, not P03, because the window's box reads the status.
- P03's targets may ship only after P02 closes.

#### P02.S01 — The writer, the option, the budget and the counts *(D6, D9, D10)*
Sketch: PLAN-pdf-maths P04.S01's writer and pins; the window's box and `--mathml`; the budget; the outcome table and facts.

### P03 — The reader ships for every platform Nib ships *(D3)* *(blocked — P02 closes; each target also waits on its own architecture run, plan-review pin "other CPUs gate their own release")*
Goal: a person on any of Nib's six targets can install the reader from the release and Nib finds it.
Exit criteria: `build.sh` builds the reader archive for every target it can, and any target it cannot is declared with its reason; Helper Programs lists the reader with Nib's release page; `gen-notices.sh` carries the model's and the runtime's licences; tier 3 finds a reader placed beside the binary.

#### P03.S01 — Build, publish, find, and say *(sketch)*
