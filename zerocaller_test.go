package nib

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestEveryExportedFunctionUnderInternalHasAProductionCaller — /pending 445.
//
// **Its population is `internal/` AND `mdpdf/`** (/pending 796: `mdpdf.WrapCore` and `CoreLineHeight`
// sat uncalled outside the walk), **and a caller is a non-test file that is neither `internal/testpdf`
// nor `build/*.go`** (/pending 777: a fixture package and a harness's helper program answered as
// production). The name keeps "UnderInternal" because plans and source comments cite it.
//
// # What this closes
//
// This repo has roughly ninety source-scanning guards that police call routing, ordering and
// one-door rules, and until this one **none of them could answer "who calls this".** The gap was
// found behind /pending 441: `BindingMAC` and `CheckBindingMAC` had zero production callers since
// v1.109.47, three commits ever, one of them **a crypto fix landed in code nothing calls** — and
// nothing in the tree could see it. `staticcheck`'s `U1000` cannot either: it does not report
// exported identifiers, which is exactly this case. There is no `.github`, no `.golangci.yml`, no
// `staticcheck.conf`, and neither `Makefile` nor `build.sh` runs any analysis (searched, 2026-09-09).
//
// # Why go/ast and not a name scan, which is the whole reason this was parked
//
// A regex prototype reported **three live functions as dead** — `DisarmSession`, `Records`,
// `SeedSample` — and laundered two dead ones: with comments left in, `BindingMAC` vanished from the
// report because three shipped comments mention it. Both failure modes are the same defect, and
// parsing removes both by construction: `parser.ParseFile` with mode 0 attaches no comments, and
// `ast.Inspect` never visits a comment or the inside of a string literal. Confirmed here rather than
// assumed — `p2p.ExchangeBudget()` and `Server.Ping` each appear in exactly one non-test file
// besides their own, in a COMMENT, and both are reported as uncalled.
//
// # What it counts as a use, and why the bias is deliberate
//
// Every `*ast.Ident` occurrence in every non-test file, except the name a `FuncDecl` declares. That
// over-counts: a local variable sharing a method's name registers as a use, and a method dispatched
// through an interface registers because the interface declares the name. **Both biases point the
// same way — towards silence.** That is the correct direction for this guard, because a check that
// names a LIVE function dead is worse than no check at all; this repo has paid for that shape twice
// (`/pending 386`'s "hypothesis printed as a finding", and the ADR-010 harness configured past its
// own disagreement).
//
// **Declared blind spot: transitive death.** A function called only by a dead one is not reported:
// the scan is one level. `BindingMAC`/`CheckBindingMAC` were the worked example — the first was
// called only by the second, so the pair reported as one row — and they are gone, deleted at
// v1.129.3 when `/pending 442` disposed of them. The blind spot is not; whoever resolves a row
// here should look one level down.
//
// **And this guard is now what holds that disposition.** The exemption row for the pair was
// removed with the code, so re-adding an exported binding helper with no caller goes red here —
// which is the only standing check that the refusal at `internal/ceremony/invitation.go`'s
// caveat-11 block stays a refusal.
func TestEveryExportedFunctionUnderInternalHasAProductionCaller(t *testing.T) {
	// The exemption map, and every row carries the reason it is not a defect. The SIX prefixes are
	// different claims, not a style: `public-api` (mdpdf only — see its rows) means the caller is
	// another project by design, `interface` means the call site cannot exist textually,
	// `test-support` means the function is exported FOR tests, `test-only` means production really
	// does not call it and that is a judgement someone made, `finding` means it IS the defect,
	// recorded under a pending item rather than fixed here, and `gated` means production does not
	// call it YET.
	//
	// **`gated` is the newest and the only one that expires**, added at `PLAN-accessibility.md`
	// P05.S01. It exists because a plan can legitimately build a capability one slice before the
	// slice that consumes it — and because this repo has already paid for the alternative reading:
	// `/pending 442` deleted exported crypto that nothing called, which had taken a fix nobody ran
	// plus a standing exemption row that outlived its reason by months.
	//
	// So a `gated` row **must name the plan coordinate that will call it**, and
	// `TestNoGatedExemptionOutlivesItsCoordinate` fails once that coordinate is marked done. The
	// exemption retires itself instead of waiting to be noticed.
	declared := map[string]string{
		// **The `gated` rows that were here retired themselves**, which is the mechanism working on
		// the first coordinate it was written for. P05.S01 built the content-stream walker with
		// five rows gated on P05.S04; P05.S04 shipped the wrapping emitter, `Tokenize`, `NewEdit`,
		// `InsertBefore` and `Apply` gained production callers, and
		// `TestNoGatedExemptionOutlivesItsCoordinate` failed the moment the slice was marked done —
		// before the commit, because the marker is written first.
		//
		// Two are left, and they are `test-support` rather than `gated`: nothing schedules a caller
		// for them, so a coordinate would be a date nobody is keeping.

		"PageLinks":              "gated — PLAN-import-export.md P02.S03c. The document model reads links through pageLinksIn; this is the by-bytes door beside MapPage.",
		"ExportPages":            "gated — PLAN-import-export.md P02.S03c. The document model's page read; only exportpage_test.go reads it today.",
		"PlaceholderCounts":      "gated — PLAN-import-export.md P02.S03c. What an export says it could not carry; the model's notice reads it.",
		"ExportPictures":         "gated — PLAN-import-export.md P02.S03c. The pictures fixtures; today only pdfops' own test reads them.",
		"ExportPictureTwoPages":  "gated — PLAN-import-export.md P02.S03c. One image on two pages; today only pdfops' own test reads it.",
		"ExportSet":              "gated — PLAN-import-export.md P02.S03c. The export oracle's fixtures; today only pdfops' own test reads them.",
		"(Package).WellFormed":   "test-support — parses every XML member of a written package strictly (internal/docwrite/wtest); the docx and odt tests and the export route test read it (ADR-194).",
		"LibreOfficeText":        "test-support — converts a written package to text with soffice, skipped by name where it is absent (ADR-194).",
		"ParseXML":               "test-support — reads pandoc/texmath's MathML into the closed tree for build/mathcorpus.sh's reference (internal/pdfops mathcorpus_test.go, ADR-233); P04's serializer is its first production reader, and P04 is blocked on D10's no-go.",
		"EpubCheck":              "test-support — runs epubcheck over a written EPUB, skipped by name where it is absent (ADR-195, ADR-196).",
		"(Package).DecodesAsPNG": "test-support — a written package's picture member decodes as a PNG (internal/docwrite/wtest; the docx, odt and epub tests read it, ADR-196).",
		"ReadBack":               "test-support — the model's words in order within LibreOffice's text, and the words beyond them (ADR-194; /pending 941 #21).",
		"FormulaStimulus":        "test-support — fails a writer's formula test whose model lacks an inline and a display formula, before the output is graded (internal/docwrite/wtest; PLAN-pdf-maths P02.S01 T07).",
		"TagText":                "test-support — markup's text with tags dropped and entities read back, for the docx and odt formula tests (internal/docwrite/wtest; PLAN-pdf-maths P02.S01 T07).",
		"SameWords":              "test-support — holds ReadBack's extra words to a pinned list, word for word (internal/docwrite/wtest; /pending 941 #21).",
		"Hostile":                "test-support — the writers' hostile hand-built model (internal/docwrite/wtest); the three writers' tests read it (ADR-193).",
		"ExportBidi":             "test-support — three text-direction controls in a Hebrew line; docmodel/read's test counts them (/pending 947).",
		"ExportModelSet":         "test-support — the document model reader's fixtures (visibility, tree against proposal); docmodel/read's tests read them (ADR-192).",
		"FormatMIMEs":            "test-support — the table's MIME types for the desktop-file test (ADR-184); the file is generated, not built at runtime.",
		"PictureAndDrawings":     "test-support — testpdf's page with a picture, a ruled box and a curve, the fixture the route and CLI tests edit a drawing on (PLAN-image-edit P03.S03).",
		"TwoPictures":            "test-support — testpdf's two-picture page, the fixture the page objects' wrapper, route and CLI tests remove a picture from (PLAN-image-edit P01.S02).",
		"PicturesIn": "test-support — testpdf's reader of the image XObjects a signed document carries, for the tests that " +
			"compare the signature block a party was shown with the one embedded (ADR-158, /pending 367).",
		"AppendRevision": "test-support — testpdf's hand-built incremental update, for the server's returned-document " +
			"fixtures (P02.S03); `sign` keeps its own `synthRevision` because testpdf feeds sign's tests.",
		"NameTreeDoc": "test-support — testpdf's hand-written catalog name tree nested past pdfcpu's validator, or looped, " +
			"for the tests of the name-tree door (ADR-164).",
		"SignatureDictionary": "test-support — the signer's dictionary text a returned-document fixture redefines or copies.",
		"WebCaptured": "test-support — testpdf's Web Capture record, whole or in parts, one leaf of it refused by pdfcpu's " +
			"validator, for the tests of its removal (ADR-171).",
		"ValidatorLosses": "test-support — `pdfread`'s count of the `/Font` entries pdfcpu's validator changed, the stimulus " +
			"of `pdfops`' ADR-129 tests: without it a fixture the validator stopped changing would pass them all.",
		"GrowsLinearly": "test-support — `internal/scaling`, the one door for a cost-shape test that only a clock can see " +
			"(/pending 785, 799); interleaved rounds, the least ratio.",
		"AllocsGrowLinearly": "test-support — `internal/scaling`'s counted twin of GrowsLinearly: heap allocations, which " +
			"no load moves, for a quadratic that allocates (every page-tree walk) (/pending 799).",
		"WithinFactor": "test-support — `internal/scaling`'s door for a budget-bounded cost, judged against an honest " +
			"base measured in the same rounds rather than an absolute ceiling (/pending 799).",
		"TimeOnce": "test-support — `internal/scaling`'s clock: a collection, then one timed run, for GrowsLinearly's callers.",
		"AmbiguousPageTrees": "test-support — the four page-tree shapes two readings order differently " +
			"(/pending 755), shared by pdfops' ContentDigest tests and ceremony's Convene refusal test.",
		"Assemble": "test-support — testpdf's hand-assembler for page-tree shapes pdfcpu will not write " +
			"(a wrong subtree /Count, a /Page with /Kids), exported for /pending 753's pdfread.Pages " +
			"shape tests in pdfread and pdfops.",
		"WithEmbedded": "test-support — a testpdf fixture builder that hand-writes the /EmbeddedFiles " +
			"tree shapes pdfcpu refuses to create (a shared /UF, a duplicated key), for /pending 745's " +
			"tests in pdfops, ceremony and server.",
		"OpenAdmittingLoopback": "test-support — `rendezvous.Open` made hermetic: loopback is the whole " +
			"address rule and no shipped seed is consulted, so the server package's tests never reach the " +
			"public DHT (/pending 699; /pending 707 made production's rule refuse loopback). A production " +
			"caller would reopen 707; `TestOnlyTestsOpenAdmittingLoopback` fails on one.",
		"WriteTokens": "test-support — the round-trip law's entry point. `Edit.Apply` with no " +
			"edits returns the original slice WITHOUT touching tokens, so it cannot prove the " +
			"tokenization is total and faithful; writing the tokens back is what does, and that " +
			"property is what every later slice's correctness rests on.",
		"(Token).Describe": "test-support — renders a token for a failure message. Named " +
			"`Describe` and not `String` on purpose: a method called `String` that takes an " +
			"argument is not a fmt.Stringer, so `%v` on a Token would silently print the struct.",
		"CheckDocument": "finding — /pending 458.",
		"(Record).Hops": "finding — /pending 443. Deleted once as dead and restored: its only use " +
			"is a stimulus floor in record_test.go requiring a 3-party roster to report 2 hops " +
			"before any hop-mapping assertion runs.",
		// ADR-185 (P01.S02a): the import door's test seams. The gate's acquire/depth readers are what its own and the
		// server's gate tests drive; production reaches the gate only through Run/RunWait.
		"(*Gate).AcquireWait": "test-only — the unbounded grab, driven by the gate's tests; production uses RunWait.",
		"(*Gate).Held":        "test-only — slots in use, read by the gate and server tests (a leaked slot is the defect they hold).",
		"(*Gate).Queued":      "test-only — queue depth, read by the gate and server tests.",
		"ConvertDocToPDF":     "test-support — the option-less forward to ConvertDocToPDFWith; ~40 tests in four packages build a converted fixture with it.",
		"SupportedDocExt":     "test-only — every open route decides through pdfops.Import now (ADR-185); the predicate survives for the format table's own tests.",
		"ImageToDocument":     "test-only — the context-free form; every route reaches the converter through pdfops.Import (ADR-185, /pending 940), and the image fixtures call this one.",
		"ImportCountKeys":     "test-only — the sorted counter keys, read by the per-door census.",
		"LiveConverters":      "test-only — registered converter groups, read by the shutdown and gate tests.",
		"MinimalDocx":         "test-support — the smallest Word package LibreOffice converts, for tests that need a real conversion.",
		"PackageOfSize":       "test-support — the size-targeted hostile input of the memory instrument.",
		"DocxWithImages":      "test-support — the picture-heavy input of the memory instrument.",
		"SignatureWidgets": "test-only — the structural half of 'is a signature block actually on " +
			"the page'. Its own doc says the rendered half needs pdf.js and belongs at tier 3, so " +
			"production has nothing to ask it.",
		"RemovePages": "test-only — the removal selection as an EXTRACT (no title, no source /ID, no files). " +
			"Its two production callers both turned out to be editing the document they read and now go " +
			"through `DeletePages`: `/api/pages` delete, and `nib pages --remove` (/pending 870). The page-" +
			"selection censuses still drive it as the removal rule without the same-document facts.",

		"ClaimsTagging": "test-support — the named predicate ten tests across three packages ask " +
			"(`internal/pdfops`, `internal/p2p`, `internal/server`). Its production caller was " +
			"`noteTaggingFate`, and /pending 574 moved that door to `Inspect`, which returns the " +
			"tagging answer plus the annotation and form-field counts from the SAME parse — the " +
			"door needs all three and a second parse costs 88 ms on a 1.4 MB document. Kept rather " +
			"than deleted because `ClaimsTagging(x)` is what the question is called; ten sites " +
			"spelling `Inspect(x).Tagged` would be noisier for no gain.",
		"Form": "test-support — internal/testpdf exists for tests and Form has 111 callers across " +
			"44 test files. A package whose whole purpose is fixtures cannot have production callers.",
		"WithUAIdentification": "test-support — /pending 492's labelled fixture, shared by the pdfops, " +
			"server and cli tests so every door is tested against the same claim; it writes the " +
			"identification directly, which is exactly what production must never do unverified.",
		"ClaimsUA": "test-support — /pending 492's namespace-aware claim reader for those same tests. " +
			"Production drops a claim and never needs to ask whether one survived.",
		"WithPDFAIdentification": "test-support — ADR-083's PDF/A-labelled fixture, WithUAIdentification's " +
			"twin for the census that asks every operation about both claims.",
		"PacketClaimsPDFA": "test-support — ADR-083's namespace-aware PDF/A claim reader for that census, " +
			"failing closed as PacketClaimsUA does.",
		"UseCMapLoops": "test-support — /pending 675's two /UseCMap loops, shared by the pdfread, pdfops and " +
			"uacheck tests so every read door is tested against the same documents.",
		"UseCMapChain": "test-support — /pending 675's legitimate /UseCMap chain, the no-false-refusal half of " +
			"those same tests.",
		"RefLoops": "test-support — /pending 764's loop per unguarded edge of the reference door, each paired with " +
			"the same document ending, for the pdfread tests.",
		"SharedPatterns":      "test-support — /pending 764's shared-pattern documents, the path-budget half of those tests.",
		"SelfSeparationImage": "test-support — /pending 614's reported shape, refused at every pdfops door.",
		"SharedNameTree":      "test-support — /pending 764's shared name tree, the path budget over a tree pdfcpu caps only in depth.",
		"ChainedPatterns":     "test-support — /pending 764's chained-pattern documents, the depth half of those tests.",
		"FanIn":               "test-support — /pending 764's pages sharing one function, the per-page half of the path budget.",
		"FanInShapes":         "test-support — /pending 767's four entry edges whose shared structure `FanIn` cannot build.",
		"ManyPages":           "test-support — /pending 840's honest large document: n pages with /Parent links, a shared resource dict and object streams.",
		"WithContent": "test-support — a one-page document drawing exactly the operators a test names, for the reflow " +
			"server tests (text-reflow P06.S05) that must control what the page's content stream holds.",
		"SplitContents": "test-support — ADR-056's divided-page fixtures (a fused `Tj`+`ET`, an unterminated " +
			"comment, a white-space control), shared by the pdfread and pdfops tests so the door and a reader " +
			"above it are tested against the same documents.",
		"CopiedSignatureDictionary": "test-support — /pending 687's copied signature dictionary in three variants, " +
			"built by byte surgery so the p2p, server, cli and sign tests measure one fixture (P01.S03, ADR-060).",
		"DocTimeStamped": "test-support — a real PAdES document timestamp from a loopback TSA, shared by the sign " +
			"and cli tests so a timestamp is measured on one fixture whose token encapsulates a TSTInfo (ADR-060).",
		"PassSkipped": "test-support — a document pdfcpu's optimize pass is skipped for, shared by the pdfread, pdfops " +
			"and server tests so the skip, the fact and the answer are measured on one fixture (/pending 766 part 7).",
		"DeepObjectChain": "test-support — /pending 967's chain of references the content digest walks one level per link, the fixture rule 9's depth refusal is driven by (ADR-248)",
		"FormChain":       "test-support — /pending 706's 400-form comparison shape, the unaffordable-optimize fixture mdpdf's exhibit test takes (ADR-055)",

		"ConvertStructured":              "interface — mdpdf is a root package other projects import; this is its spelling without Options, which ConvertStructuredWithOptions now serves for nib.",
		"(documentQuantizer).Quantize":   "interface — image/gif.Options.Quantizer; the encoder dispatches it.",
		"(*cidGen).GenerateConnectionID": "interface — quic-go's ConnectionIDGenerator, dispatched by the library.",
		"(*side).SetWriteDeadline":       "interface — net.Conn. Its three siblings on the same type are called; this one is not, and dropping it would stop the type satisfying the interface.",
		"(blockFontmap).ResolveFace":     "interface — go-text/typesetting's shaping.Fontmap, dispatched by its segmenter when a line of a signature block is split by face (ADR-158).",
		"AgreementFigures":               "test-support — the phrases the README and parity-ledger guards (root package) require, from the one door that states law 2's figure (P08.S05).",
		"(firstInOrder).Less":            "interface — container/heap's heap.Interface (sort.Interface), dispatched by the library for a carried CMap's index (/pending 858).",
		"(firstInOrder).Swap":            "interface — container/heap's heap.Interface (sort.Interface), dispatched by the library for a carried CMap's index (/pending 858).",
		"(intHeap).Less":                 "interface — container/heap's heap.Interface (sort.Interface), dispatched by the library for the /W range index.",
		"(intHeap).Swap":                 "interface — container/heap's heap.Interface (sort.Interface), dispatched by the library for the /W range index.",

		"(*Socket).Describe":  "test-only — the multicast interface selection rendered for a human. Read by the discovery tests and by nothing on a running path.",
		"(*Socket).LocalPort": "test-only — the bound port, which only a harness needs to know.",
		"Matches":             "test-only — the six-word name compared against a fingerprint. Its one running caller was the link browse (`resolve`), which has matched a salted tag since ADR-151 (`TagMatches`); the name is still shown to people and compared by eye, and the encoding's own properties — a transposed, substituted or retyped name — are asserted through this function in internal/pairing's tests.",

		"ReadAttestations":      "test-only — `Attestations` over a document nobody has verified yet. Its one production caller, `confirmCoSigned`, now verifies once and reads the attestations and the coverage verdict off the same Status (/pending 629); the p2p and server tests still read through it.",
		"ExchangeBudget":        "test-only — D16's Stage 6 nesting pin is a PROPERTY, and the only thing that can read a property is the guard that asserts it. Exported so internal/server's own deadline tests can ask this package rather than keeping a second copy of the number.",
		"MaxRemoteDecisionWait": "test-only — as ExchangeBudget: the consent window fitting inside the dialer's budget is asserted, not computed.",
		"ReceiveArrivalLag":     "test-only — as ExchangeBudget. Its own doc names the test that asserts the population it sums.",

		// **`mdpdf` is in the census, and `public-api` is its prefix alone** (/pending 796 W1). The
		// package documents itself as importable without the rest of Nib (its package comment), so a
		// function its doc names for another project's use is not dead for want of a caller here. The
		// prefix is refused on any other package below: under `internal/` nothing outside can call.
		"Convert": "public-api — mdpdf's package doc names it as the core-font entry point (\"Convert embeds no " +
			"font files\"); Nib itself always converts through ConvertStructured or ConvertWithFaces.",
		"AssemblePacket": "public-api — mdpdf's package doc offers it as the in-memory PDF-assembly half; Nib " +
			"assembles through `pdfops`, and only mdpdf's own tests drive this.",
		"AssembleCompressed": "test-support — testpdf's `Assemble` under an object stream and a cross-reference stream, " +
			"for the pdfread tests and `ManyPages`; its one non-test caller is testpdf itself, which is not production.",
		"PacketClaimsUA": "test-support — /pending 492's claim reader over a packet in hand, for the pdfops tests; " +
			"`ClaimsUA` in testpdf is its one non-test caller, and testpdf is not production.",

		"(*Server).IdleExitCancels": "test-only — D4's two counters, kept apart deliberately. A seam instrument whose declared reader is tier 1.",
		"(*Server).Ping":            "test-only — a rendezvous liveness probe used by the DHT tests. The one non-test mention of it is a comment in its own file.",
		"WrapMulti":                 "test-only — multi-recipient SSH sealing. The vault seals to one recipient today, so nothing on a running path asks for several.",
	}

	repo, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	type decl struct{ key, pos string }
	var decls []decl
	used := map[string]int{}
	files := 0

	walkErr := filepath.WalkDir(repo, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".claude", "node_modules", "web", "test", "docs", "third_party",
				"testdata": // the go tool never builds testdata (/pending 759 keeps an upstream copy there)
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(fset, p, nil, 0)
		if perr != nil {
			return fmt.Errorf("parse %s: %w", p, perr)
		}
		files++
		rel, _ := filepath.Rel(repo, p)
		declared := map[*ast.Ident]bool{}
		for _, dd := range f.Decls {
			fd, ok := dd.(*ast.FuncDecl)
			if !ok {
				continue
			}
			declared[fd.Name] = true
			if !fd.Name.IsExported() || !(under(rel, "internal") || under(rel, "mdpdf")) {
				continue
			}
			decls = append(decls, decl{
				key: funcKey(fd),
				pos: fmt.Sprintf("%s:%d", rel, fset.Position(fd.Name.Pos()).Line),
			})
		}
		// **A fixture package and a harness's helper program are not production** (/pending 777).
		// `internal/testpdf` exists for tests, and `build/*.go` are `//go:build ignore` programs the
		// harness scripts `go run`; a function only they call is on no running path, and counting
		// their identifiers hid it. Their own exports are still declared above, and still reported.
		if under(rel, filepath.Join("internal", "testpdf")) || under(rel, "build") {
			return nil
		}
		// Every identifier EXCEPT the one a FuncDecl declares. Comments and string literals are
		// not in the tree at all, which is the whole reason this is parsed rather than matched.
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && !declared[id] {
				used[id.Name]++
			}
			return true
		})
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}

	// The stimulus floor, and it is two separate claims. A walk that parsed nothing, or one whose
	// identifier index came out empty, would report every export in the repo as dead — and a walk
	// that found no exports at all would report none, which is the silent-pass shape.
	if files < 50 {
		t.Fatalf("the walk parsed %d non-test .go files, which is far too few — it is not reading "+
			"this repository and every count below is meaningless", files)
	}
	if len(decls) < 250 {
		t.Fatalf("the walk found %d exported functions under internal/, and this repository has "+
			"well over three hundred — the population is wrong, so an empty report means nothing",
			len(decls))
	}
	if used["Fingerprint"] == 0 {
		t.Fatal("the identifier index does not contain `Fingerprint`, which internal/sign declares " +
			"and a dozen packages call — so the index is empty or unpopulated, and every export " +
			"would report as uncalled")
	}

	var undeclared []string
	seen := map[string]bool{}
	for _, d := range decls {
		if used[lastSegment(d.key)] != 0 {
			continue
		}
		seen[d.key] = true
		if why, ok := declared[d.key]; ok {
			if strings.HasPrefix(why, "public-api") && !under(d.pos, "mdpdf") {
				t.Errorf("%s (%s) is exempted as `public-api`, and only mdpdf has one: nothing outside "+
					"this module can import a package under internal/", d.key, d.pos)
			}
			continue
		}
		undeclared = append(undeclared, fmt.Sprintf("%s  (%s)", d.key, d.pos))
	}
	sort.Strings(undeclared)
	if len(undeclared) > 0 {
		t.Errorf("%d exported function(s) under internal/ or mdpdf/ have no production caller and no "+
			"declared reason (/pending 445). Either give each one a caller, delete it, or add it "+
			"to `declared` above with the reason it is not dead — `interface`, `test-support`, "+
			"`test-only` or `finding` with its pending number. Look one level down before "+
			"deciding: a function called only by another dead one is reported and its callee is "+
			"not.\n  %s", len(undeclared), strings.Join(undeclared, "\n  "))
	}

	// And the other direction, or the map rots into a list of functions that are fine now. This is
	// the half that made `KNOWN_UNPINNED`-style lists worth keeping in this repo.
	var stale []string
	for k := range declared {
		if !seen[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("%d exemption(s) name a function this scan no longer reports as uncalled — it "+
			"gained a caller, or it was renamed or deleted. Remove the row: an exemption for a "+
			"function that is fine is a reason nobody can check.\n  %s",
			len(stale), strings.Join(stale, "\n  "))
	}
}

// under reports whether the repo-relative path rel lies inside dir.
func under(rel, dir string) bool {
	return strings.HasPrefix(rel, dir+string(filepath.Separator))
}

// funcKey renders a declaration the way the exemption map spells it: `Name` for a function,
// `(Recv).Name` for a method, so two methods of the same name on different types stay distinct.
func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	return "(" + exprName(fd.Recv.List[0].Type) + ")." + fd.Name.Name
}

// lastSegment is the bare identifier a key ends in — what the index counts.
func lastSegment(key string) string {
	if i := strings.LastIndex(key, "."); i >= 0 {
		return key[i+1:]
	}
	return key
}

// exprName renders a receiver type as it is written, pointers included.
func exprName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return "*" + exprName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr: // a generic receiver
		return exprName(t.X)
	}
	return "?"
}

// TestNoGatedExemptionOutlivesItsCoordinate — `PLAN-accessibility.md` P05.S01.
//
// A `gated` exemption in `zerocaller_test.go` says *production does not call this YET, and here is
// the plan coordinate that will*. That is a legitimate claim exactly once: while the coordinate is
// still open. The moment it ships, the row is either wrong — the caller exists and the sibling
// staleness check will say so — or it is right and the plan did not do what it said, which is the
// more interesting failure and the one nothing else would report.
//
// **This is the check `/pending 442` cost the repo for want of.** Dead exported crypto sat behind a
// standing exemption row until somebody read it; the row itself could not tell anyone it had
// expired. A gate with no caller is this repo's own name for a rule enforced only by a sentence
// saying it is required.
func TestNoGatedExemptionOutlivesItsCoordinate(t *testing.T) {
	// Re-run the guard's own map by calling it indirectly is not possible, so the rows are read
	// from the sources they are written in — this file's exemptions, and observables_test.go's parks
	// and internal shapes, whose own stale arm cannot see a park with no `/pending` reason — rather
	// than duplicated here.
	var src []byte
	for _, f := range []string{"zerocaller_test.go", "observables_test.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, b...)
	}
	rows := regexp.MustCompile(`"gated — (PLAN-[A-Za-z0-9-]+\.md) (P\d+(?:\.S\d+)?)\."`).
		FindAllStringSubmatch(string(src), -1)
	if len(rows) == 0 {
		t.Skip("SKIP (not a pass): no `gated` exemption is declared, so this has nothing to check")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		planFile, coord := r[1], r[2]
		key := planFile + " " + coord
		if seen[key] {
			continue
		}
		seen[key] = true
		plan, rerr := os.ReadFile(planFile)
		if rerr != nil {
			t.Errorf("a gated exemption names %s, which does not exist: %v", planFile, rerr)
			continue
		}
		// The coordinate's heading, and whether it carries a done marker.
		head := regexp.MustCompile(`(?m)^#+ ` + regexp.QuoteMeta(coord) + `\b.*$`).Find(plan)
		if head == nil {
			t.Errorf("a gated exemption names %s %s, which is not a heading in that plan — the "+
				"coordinate was renamed or never existed, so the exemption points at nothing",
				planFile, coord)
			continue
		}
		if bytes.Contains(head, []byte("*(done")) {
			t.Errorf("%s %s has SHIPPED, and exemptions are still gated on it:\n  %s\n\t"+
				"Either the slice built the caller — in which case remove those rows — or it did "+
				"not, and exported code nothing calls has just been released behind a reason that "+
				"expired. /pending 442 is what the second one costs.",
				planFile, coord, head)
		}
	}
	t.Logf("%d gated coordinate(s) checked, all still open", len(seen))
}
