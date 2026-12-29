package cli

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"nib/mdpdf"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"nib/internal/foldersearch"
	"nib/internal/ots"
	"nib/internal/p2p"
	"nib/internal/pdfops"
	"nib/internal/sign"
	"nib/internal/signdoc"
	"nib/internal/uacheck"
	"nib/internal/vault"
)

// --- PDF-output transforms: IN [...] -o OUT -----------------------------------

func cmdOptimize(args []string) int {
	fs := flag.NewFlagSet("nib optimize", flag.ContinueOnError)
	var out string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.Usage = usageFunc(fs, "nib optimize IN -o OUT  |  nib optimize -w FILE...", "Losslessly shrink a PDF (dedupe fonts/images, compress streams).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	return runTransform(fs, out, inPlace, pdfops.Optimize)
}

func cmdShrink(args []string) int {
	fs := flag.NewFlagSet("nib shrink", flag.ContinueOnError)
	var out, target string
	var inPlace bool
	level := 2
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.IntVar(&level, "level", level, fmt.Sprintf("how hard to shrink the pictures, 0 (gentle) to %d (smallest)", len(pdfops.ShrinkLadder)-1))
	fs.StringVar(&target, "target", "", "instead of --level: the gentlest setting whose result is at most this size, e.g. 1MB or 500KB")
	fs.Usage = usageFunc(fs, "nib shrink IN -o OUT [--level N | --target 1MB]  |  nib shrink -w FILE... (...)", "Make the pictures in a PDF smaller and leave the text, vectors and colours as they are.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	var want int
	if target != "" {
		n, err := parseSize(target)
		if err != nil {
			errf("--target: %v", err)
			return 1
		}
		want = n
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		var (
			res []byte
			rep pdfops.ShrinkReport
			err error
		)
		if want > 0 {
			res, rep, err = pdfops.ShrinkToSize(b, want)
		} else {
			res, rep, err = pdfops.ShrinkPictures(b, level)
		}
		if err != nil {
			return nil, err
		}
		errf("pictures: %d of %d shrunk, %d kept, %d left as they are; %d → %d bytes", rep.Shrunk, rep.Images, rep.Kept, rep.Skipped, rep.Before, rep.After)
		if want > 0 && !rep.Met {
			errf("the target of %d bytes could not be met: this is the smallest shrinking pictures alone reaches", want)
		}
		return res, nil
	})
}

// parseSize reads "1048576", "500KB", "1.5MB" (powers of 1024, case-insensitive).
func parseSize(s string) (int, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	mult := 1.0
	switch {
	case strings.HasSuffix(t, "MB"):
		mult, t = 1<<20, strings.TrimSuffix(t, "MB")
	case strings.HasSuffix(t, "KB"):
		mult, t = 1<<10, strings.TrimSuffix(t, "KB")
	case strings.HasSuffix(t, "B"):
		t = strings.TrimSuffix(t, "B")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
	if err != nil || v <= 0 || v*mult > 1<<40 {
		return 0, fmt.Errorf("%q is not a size above zero (try 1MB, 500KB or a number of bytes)", s)
	}
	return int(v * mult), nil
}

func cmdContents(args []string) int {
	fs := flag.NewFlagSet("nib contents", flag.ContinueOnError)
	var out, title string
	var inPlace bool
	var after, depth int
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.IntVar(&after, "after", 0, "insert after this page (0: before page 1)")
	fs.IntVar(&depth, "depth", 3, "levels listed, 1 to 3")
	fs.StringVar(&title, "title", "", "the heading (default: Contents)")
	fs.Usage = usageFunc(fs, "nib contents IN -o OUT [--after N --depth 1-3 --title T]  |  nib contents -w FILE... (...)", "Insert a contents page listing the bookmarks (else the headings Nib finds), with the page numbers the document will have.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		res, rep, err := pdfops.InsertContents(b, pdfops.ContentsOptions{After: after, Depth: depth, Title: title})
		if err != nil {
			return nil, err
		}
		linked := "each a link to its page"
		if !rep.Linked {
			linked = "not linked: the document is tagged"
		}
		errf("contents: %d entries from the %s on %d page(s), %s", rep.Entries, rep.Source, rep.Pages, linked)
		return res, nil
	})
}

func cmdSanitize(args []string) int {
	fs := flag.NewFlagSet("nib sanitize", flag.ContinueOnError)
	var out string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	// The window asks before this removal and the command line has no one to ask, so it is a flag: a form may
	// keep a field with no box on purpose, for its own calculations (ADR-166, /pending 888).
	var fields, webCapture bool
	fs.BoolVar(&fields, "fields", false, "also remove form fields that are on no page (and what was typed in them)")
	// The same for a Web Capture record (/pending 889 part 2): where the document was converted from. It runs
	// FIRST, because a record Nib could not read whole refuses every other rewrite until it is gone (ADR-164).
	fs.BoolVar(&webCapture, "web-capture", false, "also remove the record of the web pages the document was captured from")
	fs.Usage = usageFunc(fs, "nib sanitize [--fields] [--web-capture] IN -o OUT  |  nib sanitize [--fields] [--web-capture] -w FILE...", "Strip identifying metadata and active content (JavaScript, auto-actions, embedded files).\n--fields also removes form fields that are in the form's list and on none of its pages.\n--web-capture also removes the record of the web pages the document was captured from.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if !fields && !webCapture {
		return runTransform(fs, out, inPlace, sanitize)
	}
	return runTransform(fs, out, inPlace, func(pdf []byte) ([]byte, error) {
		if webCapture {
			var err error
			if pdf, err = pdfops.RemoveWebCapture(pdf); err != nil {
				return nil, err
			}
		}
		scrubbed, err := sanitize(pdf)
		if err != nil || !fields {
			return scrubbed, err
		}
		return pdfops.RemoveOffPageFields(scrubbed)
	})
}

// cmdPDFA converts a PDF to a PDF/A-2b archival candidate. It refuses (exit 1,
// reasons on stderr) a document Nib can't make conformant — non-embedded fonts or
// encryption — rather than emit a file that falsely claims PDF/A. The result must
// be verified with veraPDF; Nib cannot self-validate conformance.
func cmdPDFA(args []string) int {
	fs := flag.NewFlagSet("nib pdfa", flag.ContinueOnError)
	var out string
	var useGS bool
	outFlag(fs, &out)
	fs.BoolVar(&useGS, "gs", false, "convert via Ghostscript — the general path that re-embeds fonts and converts colour (requires Ghostscript installed)")
	fs.Usage = usageFunc(fs, "nib pdfa IN -o OUT [--gs]", "Convert to a PDF/A-2b archival candidate (verify with veraPDF). Pure-Go by default — refuses documents whose fonts aren't embedded; --gs uses Ghostscript to convert those too.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	pdf, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if overwritesSignedInput(in, out, pdf) {
		errf("%s: %s", in, refuseSignedInPlace)
		return 1
	}
	if useGS {
		ctx, stop := interruptContext()
		defer stop()
		result, err := pdfops.ConvertPDFAGhostscript(ctx, pdf)
		if err != nil {
			// The one door classifies; the sentence is the CLI's own, because only the CLI
			// knows there is a `--gs` flag to omit (ADR-009 unifies the check, not the text).
			if tool, ok := pdfops.MissingToolFor(err); ok {
				errf("%s — install it from %s, or omit --gs for the pure-Go converter",
					tool.NotFound(), tool.Vendor())
			} else {
				errf("%v", err)
			}
			return 1
		}
		return writeOut(out, result)
	}
	result, blockers, err := pdfops.PreparePDFA(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if len(blockers) > 0 {
		for _, b := range blockers {
			errf("cannot convert to PDF/A: %s", b)
		}
		if pdfops.GhostscriptAvailable() {
			errf("retry with --gs to convert via Ghostscript (re-embeds fonts, converts colour)")
		}
		return 1
	}
	return writeOut(out, result)
}

// cmdUA reports a document against the PDF/UA-1 clauses nib checks — `PLAN-accessibility.md` P07.S06.
//
// It reaches the same door as the UI's report (`uacheck.CheckForUA`); a repo-root guard refuses a
// direct `uacheck.Check` here, so the CLI and the UI cannot hold two readings of the verdicts.
//
// **Exit 0 means every clause nib checks passes, and nothing more.** Three documents that passed every
// clause nib checked and failed veraPDF were RETIRED by being caught — a skipped heading level by
// `/pending 487`, a `/Formula` with no alternate text by P06.S04, a font whose widths disagree with its
// program by P07.S04a — and none is measured now (`uacheck/counterexample_test.go` asserts it over veraPDF's
// corpus); but nib's verdicts are tested, not proven, and one rule it skips is covered only by a refusal. Exit 1
// means a checked clause failed or could not be checked, with every reason on stderr. Neither is a
// PDF/UA verdict, and the output says so.
func cmdUA(args []string) int {
	fs := flag.NewFlagSet("nib ua", flag.ContinueOnError)
	fs.Usage = usageFunc(fs, "nib ua IN", "Check a document against the PDF/UA-1 accessibility clauses nib can verify (not the whole standard). Prints each clause with its verdict — passes, fails, does not apply, or could not check — and exits 2 with every reason when a checked clause fails or could not be checked; a file nib cannot read is exit 1. Exit 0 is not a PDF/UA certificate; use veraPDF for that.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	table, notes, standing, err := uaReport(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	for _, line := range table {
		fmt.Println(line)
	}
	// The sentences meant for a person go to stderr, so a script reading stdout sees only the table.
	for _, n := range notes {
		errf("%s", n)
	}
	if standing == uacheck.StandingAllCheckedPass {
		return 0
	}
	// **2, as `nib verify` answers a document it read and did not accept** (/pending 670): 1 is a file nib could
	// not read or a usage error, in both commands, so a script can tell "this document fails" from "nib never
	// looked". Both used to be 1 here.
	return 2
}

// uaReport is `nib ua`'s report: the table, one line per clause, and the sentences meant for a person —
// the provenance line and the verdict. cmdUA prints the table on stdout and the notes on stderr; `nib watch
// --do ua` writes both into a sidecar, which has no stderr (P10.S03). One composition, so the two cannot
// drift. standing is the door's classification (`uacheck.Report.Standing`): every checked clause passes, one
// fails, or nothing failed but something stayed unsettled.
func uaReport(pdf []byte) (table, notes []string, standing uacheck.Standing, err error) {
	rep, refusals, err := uacheck.CheckForUA(pdf)
	if err != nil {
		return nil, nil, "", err
	}
	table, notes, standing = composeUAReport(pdf, rep, refusals)
	return table, notes, standing, nil
}

// composeUAReport is uaReport's composition over a report already made — split out so the wording of each standing
// can be driven with a report no real document is known to produce (a refusal and no failure, /pending 698).
func composeUAReport(pdf []byte, rep uacheck.Report, refusals []string) (table, notes []string, standing uacheck.Standing) {
	standing = rep.Standing()
	for _, r := range rep.Results {
		line := fmt.Sprintf("%-14s %-12s %s", r.Verdict, r.Clause, uacheck.SummaryOf(r.Clause))
		if r.Verdict != uacheck.Pass && r.Why != "" {
			// A reason can quote the document (a font's or a role's name), so it is the file's text.
			line += " — " + termText(r.Why)
		}
		table = append(table, line)
	}
	// D4's provenance line, in the same words the UI shows (one door, ADR-009).
	notes = append(notes, pdfops.DescribeStructureSource(pdf))
	// Law 2's figure, in the one sentence that states it (`uacheck.Agreement`).
	notes = append(notes, uacheck.Agreement())
	if standing == uacheck.StandingAllCheckedPass {
		notes = append(notes, fmt.Sprintf("every clause nib checks passes (%d of PDF/UA-1's rules) — this is not a PDF/UA certificate; "+
			"a document can still fail a rule nib does not check", len(rep.Results)))
		return table, notes, standing
	}
	// **"not PDF/UA" only over a failing clause** (/pending 698). A clause nib could not check is no evidence the
	// document breaches it, so a report whose only refusals are unsettled clauses says PDF/UA is not established.
	prefix := "not PDF/UA: "
	if standing != uacheck.StandingFails {
		prefix = "PDF/UA not established: "
	}
	for _, reason := range refusals {
		notes = append(notes, prefix+termText(reason))
	}
	return table, notes, standing
}

// cmdOffice converts a document to PDF: Markdown natively, office documents
// (Word/Excel/PowerPoint/OpenDocument) via installed LibreOffice. The input's
// extension selects the conversion, or --type does where there is none (stdin).
// `nib import` is the same command (PLAN-import-export D15).
func cmdOffice(args []string) int {
	fs := flag.NewFlagSet("nib office", flag.ContinueOnError)
	var out, lang, typ, pageSize, setFile, imageDir string
	var margin float64
	var sets stringList
	outFlag(fs, &out)
	fs.StringVar(&lang, "lang", "", "the language the document is written in, as a BCP 47 tag (e.g. de, fr-CA), declared for screen readers. Without it nib declares none; an office document keeps the language its converter gave it")
	fs.StringVar(&typ, "type", "", "the input's type when its name has no extension (stdin): md or markdown")
	fs.StringVar(&pageSize, "page-size", "", "Markdown only: letter (default), a4 or legal, portrait")
	fs.Float64Var(&margin, "margin", 0, "Markdown only: the margin on all four sides, in points (default 72, one inch)")
	fs.Var(&sets, "set", "Markdown only: fill {{KEY}} in the text with VALUE (repeatable): --set KEY=VALUE. Values are text, never markup; a key the template uses and no value covers is an error naming the key; {{=KEY}} prints {{KEY}} literally; code blocks are literal")
	fs.StringVar(&imageDir, "image-dir", "", "Markdown only: embed local images (![alt](file.png), PNG or JPEG) from this folder; a source that is not a relative path under it (a URL, an absolute path, ..) is refused. Without it images are skipped")
	fs.StringVar(&setFile, "set-file", "", "Markdown only: a JSON object of KEY: \"VALUE\" strings for the placeholders; - reads it from stdin (--set overrides it)")
	fs.Usage = usageFunc(fs, "nib office IN -o OUT [--lang TAG] [--type md] [--page-size a4] [--margin PT] [--set KEY=VALUE] [--set-file F.json] [--image-dir DIR]  (also: nib import)",
		"Convert a document (Markdown, Word, Excel, PowerPoint, OpenDocument…) to PDF. Markdown converts natively; office formats need LibreOffice installed.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	ext := filepath.Ext(in)
	typeExt := ""
	if typ != "" {
		switch strings.ToLower(strings.TrimPrefix(typ, ".")) {
		case "md", "markdown":
			ext, typeExt = ".md", ".md"
		default:
			errf("--type is md or markdown (%q is neither)", typ)
			return 1
		}
	}
	if ext == "" && in == "-" {
		errf("a document read from stdin needs --type md")
		return 1
	}
	if in == "-" && setFile == "-" {
		errf("the document and --set-file cannot both be - : stdin is one stream")
		return 1
	}
	opts := mdpdf.Options{PageSize: pageSize, Margin: margin, ImageDir: imageDir}
	if len(sets) > 0 || setFile != "" {
		vars, err := placeholderValues(setFile, sets)
		if err != nil {
			errf("%v", err)
			return 1
		}
		opts.Vars = vars
	}
	data, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	// **One function turns a document into a PDF** (ADR-185, D8): the same `pdfops.Import` the window's four
	// open routes call, so the language, the PDF/UA label and the missing-tool sentence cannot differ between
	// the command line and the window. The person running the command said what language this is
	// (`/pending 471`), so it is CHOSEN: it replaces the converter's /Lang, and a Markdown conversion earns
	// the PDF/UA identification (`/pending 486`, ADR-033).
	src, size := pdfops.BytesSource(data)
	ctx, stop := interruptContext()
	defer stop()
	res, err := pdfops.Import(ctx, src, size, in, pdfops.ImportOptions{
		Door: "cli", Lang: lang, LangChosen: lang != "", Markdown: opts, TypeExt: typeExt,
	})
	if err != nil {
		if tool, ok := pdfops.MissingToolFor(err); ok {
			errf("%s — install it from %s to convert office documents (Markdown needs no converter)",
				tool.NotFound(), tool.Vendor())
		} else {
			errf("%v", err)
		}
		return 1
	}
	// Warn that the conversion LOST characters: pdfcpu maps a rune it cannot encode to a SPACE rather than
	// erroring, so a name or a heading silently loses them in a perfectly valid PDF. A warning, not a refusal
	// — the person running the command can judge it — and on stderr, so `nib office in.md -o -` piped to a
	// file still emits a clean PDF. Markdown only: an office document renders with LibreOffice's own fonts
	// (`/pending 491`).
	if len(res.Unprintable) > 0 {
		errf("warning: %d character(s) cannot be printed and will render as blanks: %s",
			len(res.Unprintable), mdpdf.FormatRunes(res.Unprintable))
	}
	if note := pdfops.LabelNote(res.LabelRefused); note != "" {
		errf("note: %s", note)
	}
	if res.AttachmentsDropped > 0 {
		errf("note: %d attachment(s) of that message were not imported", res.AttachmentsDropped)
	}
	if res.ChaptersSkipped > 0 {
		errf("note: %d chapter(s) of that book could not be read and are not in the document", res.ChaptersSkipped)
	}
	return writeOut(out, res.PDF)
}

// sanitize runs both scrubs the GUI's Secure tab offers: active content first,
// then identifying metadata. StripActive verifies its own output and refuses with
// pdfops.ErrActiveContentRemains when anything active is left (`/pending 729`), so
// every caller here — `-o`, `-w`, `nib watch --do sanitize` — exits non-zero and
// writes nothing rather than report a residue as sanitized.
func sanitize(pdf []byte) ([]byte, error) {
	out, err := pdfops.StripActive(pdf)
	if err != nil {
		return nil, err
	}
	return pdfops.StripMetadata(out)
}

// mergeInput is what `nib merge` appends for one input: a PDF as it came, anything else as the page or pages the opener
// would make of it (ADR-185). A PDF never goes through Import, which holds a conversion to MaxImportBytes — the command
// has always merged a PDF of any size — and a file Nib does not recognise is left as it came for Combine to name.
func mergeInput(ctx context.Context, b []byte, name string) ([]byte, error) {
	if pdfops.LooksLikePDF(b[:min(len(b), 1024)]) {
		return b, nil
	}
	src, size := pdfops.BytesSource(b)
	res, err := pdfops.Import(ctx, src, size, name, pdfops.ImportOptions{Door: "cli"})
	switch {
	case err == nil:
		return res.PDF, nil
	case errors.Is(err, pdfops.ErrNotADocument):
		return b, nil
	}
	return nil, err
}

func cmdMerge(args []string) int {
	fs := flag.NewFlagSet("nib merge", flag.ContinueOnError)
	var out string
	var perFile bool
	outFlag(fs, &out)
	fs.BoolVar(&perFile, "bookmark-per-file", false, "give the result one top-level bookmark per input, titled from its file name and pointing at its first page; an input's own outline is nested beneath it (replaces the result's outline)")
	fs.Usage = usageFunc(fs, "nib merge IN... -o OUT [--bookmark-per-file]", "Concatenate two or more PDFs, images, or other documents Nib opens (Markdown, text, CSV, Word...), in the order given, into one.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if out == "" {
		errf("missing -o/--out (the output PDF)")
		return 1
	}
	if fs.NArg() < 2 {
		errf("merge needs at least two inputs (PDFs or images)")
		return 1
	}
	ctx, stop := interruptContext()
	defer stop()
	pdfs := make([][]byte, 0, fs.NArg())
	files := make([]pdfops.MergedFile, 0, fs.NArg())
	for _, p := range fs.Args() {
		b, err := readInput(p)
		if err != nil {
			errf("%v", err)
			return 1
		}
		if overwritesSignedInput(p, out, b) {
			errf("%s: %s", p, refuseSignedInPlace)
			return 1
		}
		// The opener's function (ADR-185), so a picture, a Markdown file or a Word document is the page the opener
		// would make of it, and the refusal is its sentence. A file Nib does not recognise is left as it came and
		// Combine names it, as the window's Combine does.
		conv, ierr := mergeInput(ctx, b, filepath.Base(p))
		if ierr != nil {
			if tool, ok := pdfops.MissingToolFor(ierr); ok {
				errf("%s: %s — install it from %s to convert office documents", p, tool.NotFound(), tool.Vendor())
			} else {
				errf("%s: %v", p, ierr)
			}
			return 1
		}
		b = conv
		pdfs = append(pdfs, b)
		title := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if p == "-" {
			title = "stdin"
		}
		files = append(files, pdfops.MergedFile{Title: title, PDF: b})
	}
	res, err := pdfops.Combine(pdfs)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if perFile {
		if res, err = pdfops.BookmarkMergedFiles(res, files); err != nil {
			errf("%v", err)
			return 1
		}
	}
	return writeOut(out, res)
}

func cmdRotate(args []string) int {
	fs := flag.NewFlagSet("nib rotate", flag.ContinueOnError)
	var out, pages string
	var inPlace bool
	var deg int
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.IntVar(&deg, "deg", 0, "rotation in degrees, a non-zero multiple of 90 (90/180/270)")
	fs.StringVar(&pages, "pages", "", "page selection to rotate, e.g. 1-3,5 (default: all)")
	fs.Usage = usageFunc(fs, "nib rotate IN -o OUT --deg N [--pages SEL]  |  nib rotate -w FILE... --deg N", "Rotate pages by a multiple of 90 degrees.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if deg == 0 || deg%90 != 0 {
		errf("--deg must be a non-zero multiple of 90 (90, 180, or 270)")
		return 1
	}
	sel := splitSel(pages)
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.Rotate(b, sel, deg)
	})
}

func cmdPages(args []string) int {
	fs := flag.NewFlagSet("nib pages", flag.ContinueOnError)
	var out, keep, remove string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.StringVar(&keep, "keep", "", "keep (and reorder to) this selection, e.g. 1-3,5")
	fs.StringVar(&remove, "remove", "", "delete this selection, e.g. 2,4")
	fs.Usage = usageFunc(fs, "nib pages IN -o OUT (--keep SEL | --remove SEL)", "Keep/reorder pages, or delete them, by selection.\n"+
		"The result is the same document: its title, ID, metadata and attached files stay, with -o and with -w.\n"+
		"For an excerpt that carries none of them, use `nib split`.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if (keep == "") == (remove == "") {
		errf("give exactly one of --keep or --remove")
		return 1
	}
	// `nib pages` is the app's delete and reorder, not its extract (`/pending 870`): the output is the document
	// with pages gone or moved — its title, its `/ID`, its metadata packet and its embedded files stay — whether it
	// is written over the input (`-w`) or beside it (`-o`), as every other transform here writes the document it
	// read. `nib split` is what makes new documents out of one.
	fn := func(b []byte) ([]byte, error) { return sameDocument(pdfops.ReorderPages(b, splitSel(keep))) }
	if remove != "" {
		fn = func(b []byte) ([]byte, error) { return sameDocument(pdfops.DeletePages(b, splitSel(remove))) }
	}
	return runTransform(fs, out, inPlace, fn)
}

// sameDocument answers for a page operation whose output is the document itself. A file that could not be carried
// across is a REFUSAL here, where the server logs it and goes on: the app keeps the document it had in its undo
// history, and a command line writing in place keeps nothing — the ceremony record is an embedded file.
func sameDocument(out []byte, dropped int, err error) ([]byte, error) {
	if err == nil && dropped > 0 {
		return nil, fmt.Errorf("%d attached file(s) could not be kept, so nothing was written", dropped)
	}
	return out, err
}

func cmdSplit(args []string) int {
	fs := flag.NewFlagSet("nib split", flag.ContinueOnError)
	var outDir, ranges, prefix string
	var every int
	var bookmarks, noClobber bool
	fs.StringVar(&outDir, "out-dir", "", "write the output PDFs into this folder (required)")
	fs.BoolVar(&noClobber, "no-clobber", false, "refuse, before writing anything, if any output file already exists (default: replace it)")
	fs.IntVar(&every, "every", 0, "split into chunks of N pages each")
	fs.StringVar(&ranges, "ranges", "", "split at these page ranges, e.g. 1-3,4-8,9")
	fs.BoolVar(&bookmarks, "bookmarks", false, "split at each top-level bookmark")
	fs.StringVar(&prefix, "prefix", "", "prefix for each output file name")
	fs.Usage = usageFunc(fs, "nib split IN --out-dir DIR (--every N | --ranges SEL | --bookmarks) [--prefix P]", "Burst a PDF into several files — one per chunk, range, or bookmark.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if outDir == "" {
		errf("missing --out-dir (the output folder)")
		return 1
	}
	modes := 0
	for _, on := range []bool{every > 0, ranges != "", bookmarks} {
		if on {
			modes++
		}
	}
	if modes != 1 {
		errf("give exactly one of --every, --ranges, or --bookmarks")
		return 1
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	b, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	var parts []pdfops.SplitPart
	if bookmarks {
		parts, err = pdfops.SplitByBookmarks(b, prefix)
	} else {
		n, perr := pdfops.PageCount(b)
		if perr != nil {
			errf("%v", perr)
			return 1
		}
		mode, everyStr := "ranges", ""
		if every > 0 {
			mode, everyStr = "every", strconv.Itoa(every)
		}
		spans, serr := pdfops.PageSpans(mode, everyStr, ranges, n)
		if serr != nil {
			errf("%v", serr)
			return 1
		}
		parts, err = pdfops.SplitBySpans(b, spans, prefix)
	}
	if err != nil {
		errf("%v", err)
		return 1
	}
	return writeSplitFiles(sourceFile(fs.Arg(0)), outDir, parts, noClobber)
}

// splitSel turns a comma-separated page selection ("1-3,5") into pdfcpu tokens;
// empty means all pages (nil).
func splitSel(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// writeSplitFiles writes each split part as <dir>/<name>.pdf, atomically and
// confined to dir (the name is title/range-derived, so the join is re-checked, as
// the GUI's folder split does). Returns a CLI exit code.
//
// # It stays on writeNamed, and the GUI's split deliberately does not (/pending 550)
//
// A split part is NOT the user's only copy — the input is read and never written, so a lost part
// is re-derived by running the command again — and the GUI's door (`writeSplitParts` in
// `internal/server/export.go`) takes the non-durable `atomicfile.Write` for exactly that reason.
// /pending 508 costed the difference and proposed moving this side to match. It is refused, and
// the reason is that 508 costed ONE of the three ways the doors differ.
//
// `writeNamed` does not only fsync. It is also the door that RESOLVES A SYMLINK before writing —
// *"an in-place rewrite of a symlink silently destroyed the link, left the real file untouched,
// and dropped the output in the link's directory instead"* (/pending 515) — and the one that
// carries an existing file's permission bits instead of forcing its own. `--out-dir` is a folder
// the user chose and may perfectly well hold links; `atomicfile.Write` finishes with a rename, and
// a rename over a link replaces the link. So moving this call to buy the fsync back would import
// the silent link-destruction this package spent /pending 515 removing, to save time the user
// cannot distinguish from machine noise.
//
// **That half was RUN, not reasoned**, because a rename's behaviour over a link is exactly the kind
// of claim this repo has got wrong from reading. Two binaries, one per door, against an `--out-dir`
// holding `foo1-2.pdf` as a link to a real file elsewhere. Through `writeNamed`: the link is still a
// link afterwards and the real file received the 94,539-byte part. Through `atomicfile.Write`: the
// link is gone, replaced by a regular file holding the part, and the real file it pointed at still
// holds its original bytes — with exit 0 and nothing printed. That is /pending 515's sentence
// reproduced, in a folder the user typed.
//
// **Measured here, not inherited** (this host, ext4/NVMe, `nib split --every 1` over a 280-page
// document, the write loop timed inside the real command, three rounds): the writes cost
// 4.7–5.7 s of a 28–66 s split — 9–20% — at 16.8–20.5 ms per part. The same 280 parts through
// `atomicfile.Write` cost 20–30 ms in total, 73–106 µs each. So the fsync is ~99.5% of the write
// time and ~a fifth of the command. On the shape people actually run — `--bookmarks`, or
// `--every 10`, 28 parts — it is 224–276 ms of 3.3–6.6 s, 4–8%. And the run-to-run spread of the
// split itself on a loaded machine was ±38 s, which is the honest denominator for a 5 s saving.
//
// # The last disagreement with the GUI is gone, and both decisions moved into a door
//
// This used to record that the two split doors wrote new parts 0644 here and 0600 there — *"a
// user-visible difference nobody chose and is not this function's to settle"*. It is settled
// (/pending 570): `pdfops.SplitPartMode` is the one answer and each door names it, which is what
// stops a third door inheriting whichever helper it happens to reach for.
//
// # Two passes, because "before the first write" is the whole refusal (/pending 569)
//
// src names the document the parts were derived from, and no part may be written over it — measured
// through the real command, a `--ranges 1-2 --prefix foo` split of `foo1-2.pdf` into its own folder
// replaced the 105,102-byte input with the 94,254-byte part, exit 0, nothing printed. Every output
// path is therefore built and checked BEFORE the first one is written: a check inside the loop
// refuses the colliding part with the earlier ones already on disk, and a half-filled folder under
// a non-zero exit is a state the user has to reverse-engineer. The containment refusal moved into
// the same pass for the same reason.
func writeSplitFiles(src, dir string, parts []pdfops.SplitPart, noClobber bool) int {
	dir = filepath.Clean(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		errf("%v", err)
		return 1
	}
	outs := make([]string, len(parts))
	for i, p := range parts {
		full := filepath.Join(dir, p.Name+".pdf")
		if filepath.Dir(full) != dir { // containment: name is user/title-derived
			errf("unsafe file name %q", p.Name)
			return 1
		}
		outs[i] = full
	}
	// The door decides WHICH output is the source; this surface says it in its own voice
	// (ADR-009). A CLI user chose `--prefix` and `--out-dir` and can change either, so the
	// refusal names both rather than telling them what nib would have done instead.
	if clash, ok := pdfops.OutputOverwritingSource(src, outs); ok {
		errf("%s is the document being read: writing it would replace the whole document with "+
			"one part of it. Choose a different --prefix or --out-dir.", clash)
		return 1
	}
	// --no-clobber (RelaxTax B7): a rerun over a folder that already holds the earlier parts used to replace them
	// all with exit 0. Checked in this same pass, before the first write, for the reason above: a folder half
	// old and half new under a non-zero exit is a state to reverse-engineer.
	if noClobber {
		for _, o := range outs {
			if _, err := os.Lstat(o); err == nil {
				errf("%s already exists: nothing was written (--no-clobber). Choose another --out-dir or --prefix, or drop --no-clobber to replace it.", o)
				return 1
			}
		}
	}
	for i, p := range parts {
		if err := writeNamedMode(outs[i], p.Data, pdfops.SplitPartMode); err != nil {
			errf("%v", err)
			return 1
		}
		fmt.Println(outs[i])
	}
	fmt.Printf("%d file(s) written to %s\n", len(parts), dir)
	return 0
}

func cmdEncrypt(args []string) int {
	fs := flag.NewFlagSet("nib encrypt", flag.ContinueOnError)
	var out, passFile string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.StringVar(&passFile, "password-file", "", "read the password from `FILE` (else $NIB_PDF_PASSWORD); required")
	fs.Usage = usageFunc(fs, "nib encrypt IN -o OUT --password-file FILE  |  nib encrypt -w FILE...", "Add AES-256 password protection. The same password opens and owns the file, so it controls who can open it and restricts nothing else (printing, copying, editing and screen readers are all allowed); an already-encrypted PDF is reported, not re-encrypted.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	pw, err := pdfPassword(passFile)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if pw == "" {
		errf("encrypt needs a password: set $NIB_PDF_PASSWORD or use --password-file")
		return 1
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.Encrypt(b, pw)
	})
}

func cmdDecrypt(args []string) int {
	fs := flag.NewFlagSet("nib decrypt", flag.ContinueOnError)
	var out, passFile string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.StringVar(&passFile, "password-file", "", "read the PDF open-password from `FILE` (else $NIB_PDF_PASSWORD; empty drops owner-only restrictions)")
	fs.Usage = usageFunc(fs, "nib decrypt IN -o OUT [--password-file FILE]  |  nib decrypt -w FILE...", "Remove password protection (open password and/or owner restrictions). An already-unprotected PDF passes through unchanged.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	pw, err := pdfPassword(passFile)
	if err != nil {
		errf("%v", err)
		return 1
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		res, err := pdfops.RemovePassword(b, pw)
		if errors.Is(err, pdfops.ErrNotEncrypted) {
			return b, nil // already plain: pass through, so batch decrypt is idempotent
		}
		return res, err
	})
}

// cmdBooklet imposes a document for saddle-stitch printing (`/pending 398`).
//
// **It prints the folding instruction, and that is not decoration.** The one way to get a booklet
// wrong after the file is right is to print double-sided flipping on the LONG edge, which inverts
// every back face — and nothing in the PDF can say which way a given printer will flip. The
// sentence is the only place that can.
//
// **On stderr, because stdout is where the document goes** (`/pending 508`). `nib booklet in.pdf
// -o - > out.pdf` appended the sentence to the PDF's own bytes, so the one command whose output
// carries a printing instruction was the one that corrupted the file it described. This is `nib
// ua`'s rule, not a second one: the sentences meant for a person go to stderr, so a script reading
// stdout sees only what it asked for.
func cmdBooklet(args []string) int {
	fs := flag.NewFlagSet("nib booklet", flag.ContinueOnError)
	var out string
	var inPlace, border bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.BoolVar(&border, "border", false, "draw a thin border around each placed page")
	fs.Usage = usageFunc(fs, "nib booklet IN -o OUT [--border]  |  nib booklet -w FILE...",
		"Impose a document for saddle-stitch printing: pad to a whole sheet, reorder, two pages\n"+
			"per side. Print double-sided FLIPPING ON THE SHORT EDGE, then fold and staple.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	code := runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) { return pdfops.Booklet(b, border) })
	if code == 0 {
		fmt.Fprintln(os.Stderr, "Print double-sided, flipping on the SHORT edge, then fold and staple through the fold.")
	}
	return code
}

func cmdNup(args []string) int {
	fs := flag.NewFlagSet("nib nup", flag.ContinueOnError)
	var out string
	var inPlace, border bool
	var n int
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.IntVar(&n, "n", 0, "pages per sheet: 2, 3, 4, 6, 8, 9, 12, or 16 (required)")
	fs.BoolVar(&border, "border", false, "draw a thin border around each placed page")
	fs.Usage = usageFunc(fs, "nib nup IN -o OUT --n N [--border]  |  nib nup -w FILE... --n N", "Place several pages on each sheet (2-up, 4-up, …) for printing.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if n < 2 {
		errf("--n must be at least 2 (2, 3, 4, 6, 8, 9, 12, or 16)")
		return 1
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.NUp(b, n, border)
	})
}

func cmdNormalize(args []string) int {
	fs := flag.NewFlagSet("nib normalize", flag.ContinueOnError)
	var out string
	var inPlace bool
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.Usage = usageFunc(fs, "nib normalize IN -o OUT  |  nib normalize -w FILE...", "Resize every page to the document's most common page size (scaled to fit, centred).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	return runTransform(fs, out, inPlace, pdfops.NormalizePageSizes)
}

func cmdStamp(args []string) int {
	fs := flag.NewFlagSet("nib stamp", flag.ContinueOnError)
	var out, text, watermark, picture, pages, stamps string
	var inPlace, asJSON bool
	var widthPct float64
	st := pdfops.PageStamp{}
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.StringVar(&text, "text", "", "a line of text to stamp (a footer, header or corner)")
	fs.StringVar(&watermark, "watermark", "", "a large diagonal text watermark")
	fs.StringVar(&picture, "image", "", "a PNG or JPEG to stamp, such as a logo")
	fs.StringVar(&st.Position, "position", "", "tl/tc/tr/cl/c/cr/bl/bc/br (default: bc for text, br for an image)")
	fs.IntVar(&st.Size, "size", 11, "point size of --text")
	fs.StringVar(&st.Color, "color", "", "hex colour #RRGGBB of --text or --watermark")
	fs.Float64Var(&st.Opacity, "opacity", 0, "0.02-1 (default 1; 0.1 for --watermark)")
	fs.Float64Var(&widthPct, "width", 20, "--image: width as a percentage of the page's width")
	fs.IntVar(&st.Angle, "angle", 45, "--watermark: degrees, -90 to 90")
	fs.Float64Var(&st.Margin, "margin", 36, "points in from the edge (--text and --image)")
	fs.StringVar(&pages, "pages", "", "pages to stamp, e.g. 1-3,5 or even (default: every page)")
	fs.StringVar(&stamps, "stamps", "", "many stamps in one call, from a JSON array [{\"page\":1,\"rect\":[x0,y0,x1,y1],\"text\":\"…\",\"font\":\"Helvetica\",\"size\":10,\"color\":\"#RRGGBB\"} | {…,\"image\":\"logo.png\"}]; - reads it from stdin; replaces --text, --watermark and --image")
	fs.BoolVar(&asJSON, "json", false, "with --stamps: print the counts as JSON on stderr")
	fs.Usage = usageFunc(fs, "nib stamp IN -o OUT (--text T | --watermark T | --image FILE) [--position P --pages SEL]  |  nib stamp IN --stamps F.json -o OUT  |  nib stamp -w FILE... (...)", "Put a line of text, a diagonal watermark or a picture on every page, or the pages named.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if stamps != "" {
		if text != "" || watermark != "" || picture != "" || pages != "" || inPlace {
			errf("--stamps carries its own pages and rectangles: give it without --text, --watermark, --image, --pages or -w")
			return 1
		}
		return stampMany(fs, out, stamps, asJSON)
	}
	given := 0
	for _, v := range []string{text, watermark, picture} {
		if v != "" {
			given++
		}
	}
	if given != 1 {
		errf("give exactly one of --text, --watermark and --image")
		return 1
	}
	switch {
	case text != "":
		st.Kind, st.Text = pdfops.StampKindText, text
	case watermark != "":
		st.Kind, st.Text, st.Scale = pdfops.StampKindWatermark, watermark, 0.9
		if st.Opacity == 0 {
			st.Opacity = 0.1
		}
	default:
		img, err := os.ReadFile(picture)
		if err != nil {
			errf("%v", err)
			return 1
		}
		st.Kind, st.Image, st.Scale = pdfops.StampKindImage, img, widthPct/100
	}
	st.Pages = splitSel(pages)
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.StampPages(b, st)
	})
}

func cmdPagenum(args []string) int {
	fs := flag.NewFlagSet("nib pagenum", flag.ContinueOnError)
	var out, outDir string
	var inPlace, total, continuous bool
	st := pdfops.PageNumberStyle{Start: 1, Size: 11}
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.StringVar(&st.Position, "position", "bc", "corner: tl/tc/tr/bl/bc/br")
	fs.StringVar(&st.Prefix, "prefix", "", "text before the number (e.g. \"Page \" or a Bates prefix)")
	fs.IntVar(&st.Start, "start", 1, "number printed on the first page")
	fs.IntVar(&st.Pad, "pad", 0, "zero-pad width (e.g. 6 → 000123 for Bates)")
	fs.IntVar(&st.Size, "size", 11, "point size")
	fs.StringVar(&st.Color, "color", "", "hex color #RRGGBB (default black)")
	fs.BoolVar(&total, "total", false, "append \" of N\"")
	fs.BoolVar(&continuous, "continuous", false, "number multiple files as one running sequence (Bates production)")
	fs.StringVar(&outDir, "out-dir", "", "with --continuous: write numbered copies into this directory")
	fs.Usage = usageFunc(fs, "nib pagenum IN -o OUT [--start 1 --prefix P --pad N --total]  |  nib pagenum --continuous (-w | --out-dir DIR) FILE...", "Stamp running page numbers (or Bates numbering). --continuous threads ONE counter across several files.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	st.OfTotal = total
	if continuous {
		return runContinuousPagenum(fs.Args(), st, inPlace, outDir, out)
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.StampPageNumbers(b, st)
	})
}

// runContinuousPagenum stamps a set of files with ONE running page/Bates counter:
// file 1 starts at --start, each later file continues where the previous ended.
// Output is either in place (-w) or a non-destructive copy set (--out-dir); exactly
// one is required (never an implicit overwrite). With --total every input is counted
// up front, so the grand total behind "of N" is known before anything is written;
// without it each file is read, stamped and written in turn, so a bad PDF partway
// through stops the run with the earlier files already numbered.
func runContinuousPagenum(files []string, st pdfops.PageNumberStyle, inPlace bool, outDir, out string) int {
	switch {
	case out != "":
		errf("--continuous writes many files: use -w or --out-dir DIR, not -o")
		return 1
	case inPlace == (outDir != ""): // neither, or both
		errf("--continuous needs exactly one of -w (rewrite in place) or --out-dir DIR")
		return 1
	case len(files) == 0:
		errf("--continuous needs one or more input PDFs")
		return 1
	}
	if st.Start < 1 {
		st.Start = 1 // match StampPageNumbers' own clamp, so the threaded offset and Total agree
	}
	for i, f := range files {
		if f == "-" {
			errf("--continuous reads files by name; stdin (-) is not supported")
			return 1
		}
		// Refused rather than skipped: the counter threads through every file, so dropping one
		// spelling would renumber the rest (/pending 670).
		if first, ok := earlierSameFile(files, i); ok && inPlace {
			errf("%s is the same file as %s: -w would stamp it twice. Name each file once.", f, first)
			return 1
		}
	}

	// ONE document in memory at a time, not the whole set.
	//
	// This used to read every input up front, stamp every one, and hold both the inputs
	// and the stamped outputs until the last write — so a Bates run over a few hundred
	// scanned PDFs held all of them at once. The counting pass below re-reads each file
	// and keeps only its page count; the stamping pass re-reads, stamps, writes, and
	// drops. Twice the I/O, bounded memory, and the trade is the right way round for a
	// command whose whole purpose is batches.
	//
	// The counting pass runs only for --total, which is the only thing that needs a
	// number from files it has not reached yet.
	counts := make([]int, len(files))
	if st.OfTotal {
		grand := 0
		for i, f := range files {
			n, err := pageCountOf(f)
			if err != nil {
				errf("%s: %v", f, err)
				return 1
			}
			counts[i] = n
			grand += n
		}
		st.Total = st.Start + grand - 1 // "of N" = the set's last number, not each file's
	}

	// SELF-OVERWRITE EXEMPT: an output here may be its own input, and that is not a loss.
	//
	// This writer has the shape /pending 569 is about — a name derived from the input, joined onto
	// a directory the user named, containment-checked and nothing more — and driving it confirms
	// the collision is reachable: `nib pagenum --continuous a.pdf --out-dir <a's own folder>`
	// replaced `a.pdf`, md5 `fe51b69e…` → `57910e86…`, exit 0.
	//
	// It is exempt because the OUTPUT IS A SUPERSET OF THE INPUT. A split part is a subset, so
	// writing it over the input destroys pages that exist nowhere else; a stamped page is the same
	// page with a number on it, so this collision is "stamp these and put them back" — which this
	// command also spells `-w`, durably, through the same door. Refusing it would break a workflow
	// that loses nothing, to prevent a loss that cannot happen here.
	//
	// Named here rather than left silent because ADR-009 asks for the exemption at the site,
	// and because the next reader will otherwise re-find this and re-fix it.
	//
	// **The exemption is for an input's OWN output only — never another input's** (/pending 663).
	// This used to say *"nor can one input's output land on another's: the names are deduped by
	// `UniqueName`"*, and that was false: `UniqueName` dedupes outputs against OUTPUTS, while the
	// collision that loses data is an output against an INPUT in another folder. `nib pagenum
	// --continuous x/a.pdf out/a.pdf --out-dir out` wrote input 1's output over `out/a.pdf` before
	// input 2 was read — its three pages vanished, both outputs held one page, exit 0. So every
	// output path is built BEFORE the first write (a check inside the loop would refuse with the
	// earlier files already on disk — /pending 569's reasoning) and the batch door refuses any
	// output that is some other input's file.
	var outs []string
	if !inPlace {
		dir := filepath.Clean(outDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			errf("%v", err)
			return 1
		}
		outDir = dir
		seen := map[string]int{}
		outs = make([]string, len(files))
		for i, f := range files {
			base := pdfops.SanitizeFilename(strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)))
			full := filepath.Join(outDir, pdfops.UniqueName(base, i+1, seen)+".pdf")
			if filepath.Dir(full) != outDir { // containment: the name is input-derived
				errf("unsafe file name %q", base)
				return 1
			}
			outs[i] = full
		}
		if clash, src, ok := pdfops.OutputOverwritingAnotherSource(files, outs); ok {
			errf("%s is %s, another input of this run: writing it would replace that document "+
				"before it is read. Choose a different --out-dir.", clash, src)
			return 1
		}
	}
	offset := st.Start
	for i, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			errf("%v", err)
			return 1
		}
		n := counts[i]
		if n == 0 { // no counting pass ran (no --total): count it here, from bytes already in hand
			if n, err = pdfops.PageCount(b); err != nil {
				errf("%s: %v", f, err)
				return 1
			}
		}
		// `--out-dir` naming the input's own folder is the self-overwrite the exemption above allows —
		// for the pages. A signature does not survive it, so that spelling is refused as `-w` is.
		if (inPlace || sameFile(f, outs[i])) && signedInPlace(b) {
			errf("%s: %s", f, refuseSignedInPlace)
			return 1
		}
		s := st
		s.Start = offset
		res, err := pdfops.StampPageNumbers(b, s)
		if err != nil {
			errf("%s: %v", f, err)
			return 1
		}
		offset += n
		if inPlace {
			if err := writeAtomic(f, res); err != nil {
				errf("%s: %v", f, err)
				return 1
			}
			fmt.Printf("%s: rewritten\n", f)
			continue
		}
		if err := writeNamed(outs[i], res); err != nil {
			errf("%v", err)
			return 1
		}
		fmt.Println(outs[i])
	}
	if !inPlace {
		fmt.Printf("%d file(s) written to %s\n", len(files), outDir)
	}
	return 0
}

// pageCountOf reads a PDF only to count its pages and lets the bytes go immediately —
// the whole point of the counting pass in runContinuousPagenum.
func pageCountOf(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return pdfops.PageCount(b)
}

// rangeFlag collects repeatable --range PAGE:STYLE[:START[:PREFIX]] specs into
// page-label ranges. Fields split on ':' (so a prefix cannot itself contain ':').
type rangeFlag []pdfops.PageLabelRange

func (rf *rangeFlag) String() string { return "" }

func (rf *rangeFlag) Set(s string) error {
	parts := strings.SplitN(s, ":", 4)
	if len(parts) < 2 {
		return fmt.Errorf("range %q: want PAGE:STYLE[:START[:PREFIX]]", s)
	}
	page, err := strconv.Atoi(parts[0])
	if err != nil {
		return fmt.Errorf("range %q: page must be a number", s)
	}
	r := pdfops.PageLabelRange{Start: page, Style: parts[1], First: 1}
	if len(parts) >= 3 && parts[2] != "" {
		if r.First, err = strconv.Atoi(parts[2]); err != nil {
			return fmt.Errorf("range %q: start must be a number", s)
		}
	}
	if len(parts) == 4 {
		r.Prefix = parts[3]
	}
	*rf = append(*rf, r)
	return nil
}

// cmdPagelabels sets the document's logical page labels (the i, ii, iii / 1, 2, 3
// a viewer shows), one --range per section. Pages before the first range carry no
// label. Single transform (pipeable, -w to rewrite in place).
func cmdPagelabels(args []string) int {
	fs := flag.NewFlagSet("nib pagelabels", flag.ContinueOnError)
	var out string
	var inPlace bool
	var ranges rangeFlag
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.Var(&ranges, "range", "label range PAGE:STYLE[:START[:PREFIX]], repeatable; STYLE = decimal|roman-lower|roman-upper|alpha-lower|alpha-upper|none")
	fs.Usage = usageFunc(fs, "nib pagelabels IN -o OUT --range 1:roman-lower --range 5:decimal", "Set logical page labels (front-matter i,ii,iii then body 1,2,3). Repeat --range per section.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if len(ranges) == 0 {
		errf("give at least one --range PAGE:STYLE[:START[:PREFIX]]")
		return 1
	}
	return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) {
		return pdfops.SetPageLabels(b, ranges)
	})
}

// unfilledStem is the clause the window's toast (`tellSkippedFields`, web/app.js) and `nib fill` share: a field the
// DATA named that the form cannot take a value for. `TestTheCLIAndTheWindowSayTheSameThingOfASkippedField` holds
// the two together.
const unfilledStem = "not filled: the form cannot take a value for"

// noteUnfillable says, on stderr, which fields of pdf a fill cannot reach (/pending 919 F14): their widget's
// /Parent chain ends in nothing, pdfcpu cannot name them, and a value the data gives one is dropped without an
// error. It is the whole-form statement, for `nib fields`, where no data is in play; a fill uses
// noteUnfillableAsked. It never fails the command - a form that cannot be read is the caller's own error to report.
func noteUnfillable(pdf []byte) {
	names, err := pdfops.UnfillableFields(pdf)
	if err != nil || len(names) == 0 {
		return
	}
	errf("%d field(s) cannot be filled, whatever the data says: their /Parent leads nowhere (%s)",
		len(names), strings.Join(names, ", "))
}

// noteUnfillableAsked is the fill's statement: only the fields the DATA named, by the data's own names, and
// nothing when it named none - the window's rule (`skippedFieldsHeader`), so the two say one thing.
func noteUnfillableAsked(pdf []byte, asked []string) {
	names, err := pdfops.UnfillableFieldsAsked(pdf, asked)
	if err != nil || len(names) == 0 {
		return
	}
	errf("%d field(s) %s them (%s)", len(names), unfilledStem, strings.Join(names, ", "))
}

// cmdFill fills a PDF form from data — a single record (JSON → one PDF, -o OUT,
// pipeable) or a CSV mail-merge (one filled PDF per row → --out-dir). The data
// format is chosen by the --data file's extension. Filling removes any existing
// signature, since the content changes.
func cmdFill(args []string) int {
	fs := flag.NewFlagSet("nib fill", flag.ContinueOnError)
	var out, outDir, dataPath, nameCol, format string
	var noClobber bool
	outFlag(fs, &out)
	fs.StringVar(&dataPath, "data", "", "form data: a .json or .xfdf record (single fill) or a .csv (one row → one PDF); - reads the record from stdin (required)")
	fs.StringVar(&format, "format", "", "the record's format, json or xfdf; for --data - (stdin has no extension) and anywhere the extension is not the answer (default: from the extension, else json)")
	fs.StringVar(&outDir, "out-dir", "", "with a CSV: write one filled PDF per row into this folder")
	fs.BoolVar(&noClobber, "no-clobber", false, "with --out-dir: refuse, before writing anything, if any output file already exists (default: replace it)")
	fs.StringVar(&nameCol, "name-col", "", "with a CSV: name each output from this column's value")
	fs.Usage = usageFunc(fs, "nib fill IN --data DATA.json|.xfdf|- [--format json|xfdf] -o OUT  |  nib fill IN --data DATA.csv --out-dir DIR [--name-col COL]",
		"Fill a form from a JSON or XFDF record, or mail-merge a CSV (one filled PDF per row).\n"+
			"The record can come on stdin (--data -) and the PDF can go to stdout (-o -): with both, nothing is written to disk.\n"+
			"-o FILE stages the filled PDF in a .nib-*.tmp beside FILE until it is renamed into place; -o - never does.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if dataPath == "" {
		errf("missing --data (the form-data JSON or CSV file)")
		return 1
	}
	if dataPath == "-" && fs.NArg() > 0 && fs.Arg(0) == "-" {
		errf("the form and --data cannot both be - : stdin is one stream")
		return 1
	}
	recordFormat, ok := fillFormat(format, dataPath)
	if !ok {
		errf("--format is json or xfdf (%q is neither, or --data is a .csv, which is read as one)", format)
		return 1
	}
	data, err := readInput(dataPath)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if needsWideFont(data) {
		usePrivateConfig() // a non-Latin value is drawn in Roboto, which lives in the configuration directory
	}

	if recordFormat == "csv" { // mail-merge
		if out != "" {
			errf("a CSV mail-merge writes many files: use --out-dir DIR, not -o")
			return 1
		}
		if outDir == "" {
			errf("missing --out-dir (where to write the filled PDFs)")
			return 1
		}
		if fs.NArg() != 1 {
			errf("expected one input PDF, got %d", fs.NArg())
			return 1
		}
		pdf, err := readInput(fs.Arg(0))
		if err != nil {
			errf("%v", err)
			return 1
		}
		noteUnfillableAsked(pdf, pdfops.CSVFieldNames(data))
		parts, err := pdfops.FillFormCSV(pdf, data, nameCol)
		if err != nil {
			errf("%v", err)
			return 1
		}
		// The same door, reached by a different verb — and the same loss: a `--name-col` value
		// spelling the form's own base name replaces the blank form with one filled copy of it.
		// Found while fixing the split (/pending 569), not filed separately, because the whole
		// reason the rule is in `writeSplitFiles` rather than in `cmdSplit` is that this caller
		// exists.
		return writeSplitFiles(sourceFile(fs.Arg(0)), outDir, parts, noClobber)
	}

	// Single fill from a JSON or XFDF record (pipeable via - / -o -).
	if outDir != "" {
		errf("--out-dir is for a CSV mail-merge; a JSON/XFDF record fills one PDF — use -o")
		return 1
	}
	if nameCol != "" {
		errf("--name-col is only for a CSV mail-merge")
		return 1
	}
	fillFn := func(b []byte) ([]byte, error) {
		noteUnfillableAsked(b, pdfops.JSONFieldNames(data))
		return pdfops.FillFormJSON(b, data)
	}
	if recordFormat == "xfdf" {
		fillFn = func(b []byte) ([]byte, error) {
			noteUnfillableAsked(b, pdfops.XFDFFieldNames(data))
			return pdfops.FillFormXFDF(b, data)
		}
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	return transform(in, out, fillFn)
}

// fillFormat names how a fill's --data is read: "csv" (a mail-merge), "xfdf" or "json". An explicit
// --format wins over the extension and is json or xfdf only; ok is false for anything else, and for a
// --format given beside a .csv (a mail-merge has no other reading). With no --format the extension
// decides, and a name with none — stdin included — is JSON, as it always was.
func fillFormat(format, dataPath string) (kind string, ok bool) {
	ext := strings.ToLower(filepath.Ext(dataPath))
	if format == "" {
		switch ext {
		case ".csv":
			return "csv", true
		case ".xfdf":
			return "xfdf", true
		}
		return "json", true
	}
	if ext == ".csv" {
		return "", false
	}
	switch strings.ToLower(format) {
	case "json", "xfdf":
		return strings.ToLower(format), true
	}
	return "", false
}

// cmdExportXFDF exports a form's field data as XFDF — the XML interchange format
// Acrobat and Foxit read and write — the inverse of `nib fill --data DATA.xfdf`.
func cmdExportXFDF(args []string) int {
	fs := flag.NewFlagSet("nib export-xfdf", flag.ContinueOnError)
	var out string
	outFlag(fs, &out)
	fs.Usage = usageFunc(fs, "nib export-xfdf IN -o OUT.xfdf", "Export a form's field data as XFDF (the Acrobat/Foxit interchange format).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	return transform(in, out, pdfops.ExportFormXFDF)
}

// cmdAttachments lists embedded files (default), extracts one to -o, or embeds one
// and writes a new PDF to -o. One mode at a time; single input PDF (— for stdin).
func cmdAttachments(args []string) int {
	fs := flag.NewFlagSet("nib attachments", flag.ContinueOnError)
	var out, extract, add, name string
	var asJSON bool
	outFlag(fs, &out)
	fs.BoolVar(&asJSON, "json", false, "emit the listing as JSON (list mode only)")
	fs.StringVar(&extract, "extract", "", "extract the embedded file with id or name `NAME` to -o (an id is exact; a name must be one file's)")
	fs.StringVar(&add, "add", "", "embed `FILE` as an attachment, writing a new PDF to -o")
	fs.StringVar(&name, "name", "", "attachment name for --add (default: the file's basename)")
	fs.Usage = usageFunc(fs, "nib attachments IN [--json]  |  --extract ID|NAME -o OUT  |  --add FILE [--name N] -o OUT", "List, extract, or add embedded file attachments.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if extract != "" && add != "" {
		errf("give only one of --extract or --add")
		return 1
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	switch {
	case extract != "":
		if out == "" {
			errf("missing -o/--out (where to write the extracted file)")
			return 1
		}
		data, err := pdfops.ExtractAttachment(pdf, extract)
		if err != nil {
			errf("%v", err)
			return 1
		}
		return writeOut(out, data)
	case add != "":
		if out == "" {
			errf("missing -o/--out (the output PDF)")
			return 1
		}
		if overwritesSignedInput(fs.Arg(0), out, pdf) {
			errf("%s: %s", fs.Arg(0), refuseSignedInPlace)
			return 1
		}
		data, err := os.ReadFile(add)
		if err != nil {
			errf("%v", err)
			return 1
		}
		nm := name
		if nm == "" {
			nm = filepath.Base(add)
		}
		res, err := pdfops.AddAttachment(pdf, nm, data)
		if err != nil {
			errf("%v", err)
			return 1
		}
		return writeOut(out, res)
	default: // list
		aa, err := pdfops.Attachments(pdf)
		if err != nil {
			errf("%v", err)
			return 1
		}
		if asJSON {
			if aa == nil {
				aa = []pdfops.AttachmentInfo{}
			}
			b, _ := json.Marshal(aa)
			fmt.Println(string(b))
			return 0
		}
		if len(aa) == 0 {
			fmt.Println("(no attachments)")
			return 0
		}
		for _, a := range aa {
			// The id where it is not the name (/pending 745): two files may SHOW one name,
			// and --extract reaches each by its id.
			// Every part is the document's own text, so each goes through `termText` (/pending 727).
			line := termText(a.Name)
			if a.ID != a.Name {
				line += " [id: " + termText(a.ID) + "]"
			}
			if a.Desc != "" {
				line += " — " + termText(a.Desc)
			}
			fmt.Println(line)
		}
		return 0
	}
}

// cmdOutline prints the document's bookmark outline, indented by nesting level
// (or as JSON). A bookmark-less PDF prints nothing and exits 0.
func cmdOutline(args []string) int {
	fs := flag.NewFlagSet("nib outline", flag.ContinueOnError)
	var asJSON, propose, inPlace bool
	var out, setFile string
	outFlag(fs, &out)
	inPlaceFlag(fs, &inPlace)
	fs.BoolVar(&asJSON, "json", false, "emit the outline as JSON")
	fs.BoolVar(&propose, "propose", false, "list the bookmarks the document's headings would give, without writing anything")
	fs.StringVar(&setFile, "set", "", "replace the outline with the JSON list in FILE (the --propose --json shape: title, page, level), writing -o OUT or -w")
	fs.Usage = usageFunc(fs, "nib outline IN [--json] [--propose]  |  nib outline IN --set FILE -o OUT  |  nib outline -w FILE... --set FILE", "List the document's bookmark outline, or what its headings would give (--propose), or replace it (--set).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if setFile != "" {
		raw, err := os.ReadFile(setFile)
		if err != nil {
			errf("%v", err)
			return 1
		}
		var set []pdfops.OutlineItem
		if err := json.Unmarshal(raw, &set); err != nil {
			errf("%s: not a list of {title, page, level}: %v", setFile, err)
			return 1
		}
		return runTransform(fs, out, inPlace, func(b []byte) ([]byte, error) { return pdfops.SetOutline(b, set) })
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	read := pdfops.Outline
	if propose {
		read = pdfops.OutlineFromHeadings
	}
	items, err := read(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if asJSON {
		if items == nil {
			items = []pdfops.OutlineItem{}
		}
		b, _ := json.Marshal(items)
		fmt.Println(string(b))
		return 0
	}
	if len(items) == 0 {
		if propose {
			fmt.Println("(no headings found)")
		} else {
			fmt.Println("(no bookmarks)")
		}
		return 0
	}
	for _, it := range items {
		fmt.Printf("%s%s (p %d)\n", strings.Repeat("  ", it.Level), termText(it.Title), it.Page)
	}
	return 0
}

// cmdFields lists a form's fields: the names `nib fill` takes, each with its type, flags, tooltip and where it is
// drawn. No value is printed — `export-xfdf` is the command for what a form holds.
func cmdFields(args []string) int {
	fs := flag.NewFlagSet("nib fields", flag.ContinueOnError)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "emit the fields as JSON")
	fs.Usage = usageFunc(fs, "nib fields IN [--json]", "List a form's fields: name, type, flags, tooltip (/TU), label (an XFA form's printed line label), page and rectangle. The text line shows the tooltip, else the label. Rectangles are [llx lly urx ury] in the page's own user space (points, origin bottom-left, /Rotate not applied).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	fields, err := pdfops.ListFormFields(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	noteUnfillable(pdf) // stderr, so the listing on stdout keeps its shape
	if asJSON {
		b, _ := json.Marshal(fields)
		fmt.Println(string(b))
		return 0
	}
	if len(fields) == 0 {
		fmt.Println("(no form fields)")
		return 0
	}
	for _, f := range fields {
		where := "on no page"
		if f.OnPage {
			pages := ""
			for i, w := range f.Widgets {
				if i > 0 {
					pages += ","
				}
				pages += strconv.Itoa(w.Page)
			}
			where = "p " + pages
		}
		kind := f.Type
		if !f.Fillable {
			kind += " (not fillable)"
		}
		var marks []string
		if f.Flags&1 != 0 {
			marks = append(marks, "read-only")
		}
		if f.Flags&2 != 0 {
			marks = append(marks, "required")
		}
		if len(marks) == 0 {
			marks = []string{"-"}
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s", termText(f.Name), kind, where, strings.Join(marks, ","))
		if text := cmp.Or(f.Tooltip, f.Label); text != "" {
			line += "\t" + termText(text)
		}
		fmt.Println(line)
	}
	return 0
}

// cmdInfo lists each page's geometry: the size a person measures (visible box, /Rotate applied) and the boxes as the file
// gives them.
func cmdInfo(args []string) int {
	fs := flag.NewFlagSet("nib info", flag.ContinueOnError)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "emit the pages as JSON")
	fs.Usage = usageFunc(fs, "nib info IN [--json]", "List each page: its size as shown in points (the crop box, else the media box, with /Rotate applied), /Rotate, and the media and crop boxes [llx lly urx ury] in the page's own user space.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	pages, err := pdfops.ListPages(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if asJSON {
		b, _ := json.Marshal(pages)
		fmt.Println(string(b))
		return 0
	}
	if len(pages) == 0 {
		fmt.Println("(no pages)")
		return 0
	}
	for _, p := range pages {
		fmt.Printf("%d\t%gx%g\trotate %d\tmedia %g %g %g %g\tcrop %g %g %g %g\n", p.Page, p.Width, p.Height, p.Rotate,
			p.Media[0], p.Media[1], p.Media[2], p.Media[3], p.Crop[0], p.Crop[1], p.Crop[2], p.Crop[3])
	}
	return 0
}

// cmdText lists what each page prints and where: one pass over the whole document. A page whose text the document does
// not let nib read in full says so on stderr (`PageText.Unread`) — an empty result is never the whole truth there.
func cmdText(args []string) int {
	fs := flag.NewFlagSet("nib text", flag.ContinueOnError)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "emit the pages and their runs as JSON")
	fs.Usage = usageFunc(fs, "nib text IN [--json]", "List the text each page prints, one run per line: page, left, top, right, bottom (points on the page as shown, origin top left), size, text. Runs come in the order the page draws them, not reading order. A page that sets no text, or has text nib cannot read, says so on stderr.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return 1
	}
	pdf, err := readInput(fs.Arg(0))
	if err != nil {
		errf("%v", err)
		return 1
	}
	pages, err := pdfops.DocumentText(pdf)
	if err != nil {
		errf("%v", err)
		return 1
	}
	for _, p := range pages {
		if p.NoText {
			errf("page %d: it sets no text (a scan, or text drawn as outlines)", p.Page)
		}
		if p.Unread > 0 {
			errf("page %d: %d glyphs could not be read as text, so its runs are not all it prints", p.Page, p.Unread)
		}
	}
	if asJSON {
		b, _ := json.Marshal(pages)
		fmt.Println(string(b))
		return 0
	}
	for _, p := range pages {
		for _, r := range p.Runs {
			fmt.Printf("%d\t%.1f\t%.1f\t%.1f\t%.1f\t%.1f\t%s\n", p.Page, r.Rect[0], r.Rect[1], r.Rect[2], r.Rect[3], r.Size, termText(r.Text))
		}
	}
	return 0
}

func cmdSign(args []string) int {
	fs := flag.NewFlagSet("nib sign", flag.ContinueOnError)
	var out, cert, passFile, reason, name, tsa string
	var useVault bool
	outFlag(fs, &out)
	fs.StringVar(&cert, "cert", "", "PKCS#12 (.p12/.pfx) identity `FILE` (this, or --vault)")
	fs.BoolVar(&useVault, "vault", false, "certify with this computer's own Nib identity, the one Finalize signs with (this, or --cert)")
	fs.StringVar(&passFile, "password-file", "", "read the .p12 passphrase from `FILE` (else $NIB_P12_PASSWORD); --cert only")
	fs.StringVar(&reason, "reason", "Signed with Nib", "signature reason")
	fs.StringVar(&name, "name", "", "signer name (default: the certificate's common name); --cert only")
	fs.StringVar(&tsa, "tsa", "", "RFC3161 timestamp authority `URL` to fix the signing time")
	fs.Usage = usageFunc(fs, "nib sign IN -o OUT (--cert C.p12 | --vault)", "Certify a PDF.\n\n"+
		"--cert signs with an imported .p12 identity. The passphrase comes from\n--password-file or $NIB_P12_PASSWORD, or a no-echo terminal prompt — never the\ncommand line.\n\n"+
		"--vault signs with this computer's own Nib identity, as Finalize does in the\nwindow, and prints the key that signed as \"nib verify\" prints it. It opens the\n"+
		"vault the way Nib does, from your SSH key and the post-quantum key file beside\nit, and asks for nothing: a passphrase-protected SSH key is refused. It never\n"+
		"creates an identity. Anything that runs as you and can read those two files can\nsign as you this way; that was already true of the files themselves (ADR-252).")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	if useVault {
		if cert != "" {
			errf("--vault and --cert are two different signers: give one")
			return 1
		}
		if name != "" || passFile != "" {
			errf("--name and --password-file are for --cert: --vault signs as Finalize does")
			return 1
		}
		return signWithVault(in, out, reason, tsa)
	}
	if cert == "" {
		errf("missing --cert (the .p12 identity) or --vault")
		return 1
	}
	pass, err := passphrase(passFile)
	if err != nil {
		errf("%v", err)
		return 1
	}
	pdf, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	p12, err := os.ReadFile(cert)
	if err != nil {
		errf("%v", err)
		return 1
	}
	pdf, ok := preparedForSigning(in, pdf)
	if !ok {
		return 1
	}
	signed, err := sign.SignExternal(pdf, p12, pass, sign.Options{Name: name, Reason: reason, When: time.Now().UTC(), TSAURL: tsa})
	if err != nil {
		if errors.Is(err, sign.ErrWrongPassphrase) {
			errf("wrong passphrase for %s", cert)
		} else if errors.Is(err, sign.ErrNotPKCS12) {
			errf("%s: %v", cert, err)
		} else {
			errf("%v", err)
		}
		return 1
	}
	return writeOut(out, signed)
}

// preparedForSigning says what signing does to a label, then runs signdoc.Prepare. The label note is said BEFORE the
// signature and is never a refusal (ADR-147, `/pending 520`); a check that could not run is warned, not refused
// (ADR-032, `/pending 504`), because a metadata step never costs the signature; a dynamic XFA placeholder is the one
// refusal (ADR-145).
func preparedForSigning(in string, pdf []byte) ([]byte, bool) {
	if note := pdfops.SigningLabelNote(pdf, sign.HasSignatureBlob(pdf)); note != "" {
		errf("note: %s: %s", inputName(in), note)
	}
	out, unchecked, err := signdoc.Prepare(pdf)
	if err != nil {
		errf("%s: %v", inputName(in), err)
		return nil, false
	}
	if unchecked != nil {
		errf("warning: the PDF/UA or PDF/A identification could not be checked, so %s is signed as it was read — "+
			"if it claims PDF/UA, the signature now seals that claim: %v", inputName(in), unchecked)
	}
	return out, true
}

// signWithVault is `nib sign --vault` (ADR-252): the vault's own identity, through signdoc.Native, the pipeline
// Finalize's native signature takes. The vault is opened as the window opens it (vault.OpenSSH: the SSH key, and the
// post-quantum key file a version-3 vault needs) and only READ: no AutoSetup, no upgrade, no write. It never mints —
// `SetIdentityIfAbsent` is not on this path — so a vault with no identity is refused, never signed with a new key.
func signWithVault(in, out, reason, tsa string) int {
	if err := signdoc.CheckTSA(tsa); err != nil {
		errf("%v", err)
		return 1
	}
	pdf, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	dir := vault.DefaultDir()
	if !vault.Exists(dir) {
		errf("no Nib vault at %s: open Nib once to set one up", dir)
		return 1
	}
	v, err := vault.OpenSSH(dir)
	if err != nil {
		if errors.Is(err, vault.ErrKeyLocked) {
			errf("the vault did not open: your SSH key is passphrase-protected, and nib sign --vault never asks for a passphrase")
		} else {
			errf("the vault did not open: %v", err)
		}
		return 1
	}
	cert, key, ok := v.Identity()
	if !ok {
		errf("the vault holds no signing identity, and nib sign --vault never makes one: sign once with Finalize in Nib first")
		return 1
	}
	fp, err := sign.Fingerprint(cert)
	if err != nil {
		errf("the vault's signing certificate does not read: %v", err)
		return 1
	}
	if note := pdfops.SigningLabelNote(pdf, sign.HasSignatureBlob(pdf)); note != "" {
		errf("note: %s: %s", inputName(in), note)
	}
	signed, unchecked, err := signdoc.Native(pdf, cert, key, reason, tsa, time.Now().UTC())
	if unchecked != nil {
		errf("warning: the PDF/UA or PDF/A identification could not be checked, so %s is signed as it was read — "+
			"if it claims PDF/UA, the signature now seals that claim: %v", inputName(in), unchecked)
	}
	if err != nil {
		errf("%s: %v", inputName(in), err)
		return 1
	}
	if code := writeOut(out, signed); code != 0 {
		return code
	}
	errf("signed with key %x", fp) // stderr, as `nib verify` names a signer ("key <hex>"), so -o - stays the PDF alone
	return 0
}

// passphrase sources the .p12 passphrase, never from argv: --password-file wins,
// else the NIB_P12_PASSWORD environment variable. A file's trailing newline is
// dropped (interior characters, including spaces, are preserved).
func passphrase(passFile string) (string, error) {
	if passFile != "" {
		b, err := os.ReadFile(passFile)
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if v, ok := os.LookupEnv("NIB_P12_PASSWORD"); ok {
		return v, nil
	}
	// Last resort for an interactive run: prompt on the terminal with no echo, so
	// the passphrase never lands in argv, an env var, or a file. Skipped when stdin
	// isn't a terminal (piped / automation), which must use --password-file or
	// $NIB_P12_PASSWORD. The prompt goes to stderr, keeping stdout clean for -o -.
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Passphrase for the .p12 identity: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	return "", errors.New("no passphrase: set NIB_P12_PASSWORD, use --password-file, or run in a terminal to be prompted")
}

// pdfPassword sources an OPTIONAL PDF open-password, never from argv: --password-file
// wins, else $NIB_PDF_PASSWORD, else "" (empty is valid — it drops owner-only
// restrictions). Unlike passphrase, an absent secret is not an error: not every
// protected PDF has an open password.
func pdfPassword(passFile string) (string, error) {
	if passFile != "" {
		b, err := os.ReadFile(passFile)
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if v, ok := os.LookupEnv("NIB_PDF_PASSWORD"); ok {
		return v, nil
	}
	return "", nil
}

// --- verify: signature integrity ----------------------------------------------

func cmdVerify(args []string) int {
	fs := flag.NewFlagSet("nib verify", flag.ContinueOnError)
	var asJSON bool
	var expected signerFlag
	fs.BoolVar(&asJSON, "json", false, "emit one JSON object per file instead of a text report")
	fs.Var(&expected, "signer", "the `FINGERPRINT` of a key you expect to have signed, as this command prints it; repeatable, or comma-separated. With it, exit 2 unless every signature is from one of these keys and each of them signed")
	fs.Usage = usageFunc(fs, "nib verify [--json] [--signer FINGERPRINT]... FILE...", "Report each file's signature integrity, and the ceremony it belongs to if it has one.\nExit 2 if any file is unsigned, modified, has content added after its last\nsignature, carries a signature Nib refused, or belongs to a ceremony some\nobliged party has not signed, whose signatures do not all commit to it, or\nthat carries a signature from someone off its roster. With --signer, also if\nany signature is from a key not named, or a named key has not signed.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() == 0 {
		errf("verify needs at least one PDF")
		return 1
	}
	worst := 0
	for _, p := range fs.Args() {
		data, err := os.ReadFile(p)
		if err != nil {
			errf("%v", err)
			worst = max(worst, 1)
			continue
		}
		st := sign.Verify(data)
		cer := ceremonyReportOf(data, st, time.Now())
		exp := signersAgainst(st, expected)
		if asJSON {
			b, _ := json.Marshal(struct {
				File string `json:"file"`
				sign.Status
				Ceremony        *ceremonyReportJSON `json:"ceremony,omitempty"`
				ExpectedSigners *expectedSigners    `json:"expectedSigners,omitempty"`
			}{p, st, cer.json(), exp})
			fmt.Println(string(b))
		} else {
			fmt.Printf("%s: %s\n", p, describeStatus(st))
			for _, line := range signerLines(st) {
				fmt.Printf("  %s\n", termText(line))
			}
			if exp != nil {
				fmt.Printf("  %s\n", termText(exp.line()))
			}
			// Every row below can carry the document's own text (a party's label, a signer's
			// name), so each goes through `termText` (/pending 727).
			for _, line := range refusedLines(st) {
				fmt.Printf("  %s\n", termText(line))
			}
			for _, line := range timestampLines(st) {
				fmt.Printf("  %s\n", termText(line))
			}
			for _, line := range cer.lines() {
				fmt.Printf("  %s\n", termText(line))
			}
		}
		// **An unfinished ceremony exits non-zero too (P07.S10).**
		//
		// The README ships `nib verify contract.pdf && echo "signature intact"`, and a nine-party
		// deed that four obliged parties never signed is not a document a script should wave
		// through. Every signature on it is valid and `State` is Valid, so without this the
		// machine-readable channel says "fine" about a document the human-readable channel
		// describes as unfinished.
		//
		// That is the same divergence `AddedAfter` was added to this condition to close, recorded
		// three paragraphs down: "the CLI was the one surface where the machine-readable channel
		// disagreed with the human one". The help text moves with it.
		// `cer.refuses()` and not `cer.incomplete()` (/pending 324). Incompleteness was the only
		// ceremony fact that reached the exit code, so a document whose signatures named DIFFERENT
		// ceremonies, and one carrying a signature from outside the roster, each printed exactly
		// that in the text output and exited 0 — under the README's own
		// `nib verify contract.pdf && echo "signature intact"` idiom. One door, three predicates.
		// **And a refused signature exits non-zero whatever `AddedAfter` says** (P01.S03, ADR-060).
		// A refused record is not a signer, so a copy placed BEFORE a later, covering signer (the
		// /pending 736 shape) leaves `AddedAfter` false and `State` valid — and a document carrying
		// a signature-shaped object nib would not take is not one a script should wave through.
		// **And a signer nobody expected, or an expected one missing, when the caller named who to expect**
		// (`--signer`, /pending 626). Without the option exp is nil and nothing here changes.
		if st.State != sign.Valid || st.AddedAfter || len(st.Refused) > 0 || cer.refuses() || !exp.asExpected() {
			// AddedAfter too, and it is the case that mattered.
			//
			// `sign.Verify` reports State=Valid with AddedAfter=true for a document
			// carrying content in a revision LATER than its last signature — each
			// signature still proves its own content intact, and the final document is not
			// wholly signed. Exit was driven by State alone, so `nib verify` returned 0 for
			// it while its own help says "Exit 2 if any file is unsigned or modified" and
			// README ships `nib verify contract.pdf && echo "signature intact"`.
			//
			// The counterparty who returns your signed contract having appended pages —
			// an ordinary, tool-supported PDF operation — is the actor. The text line does
			// say "content added after the last signature" and --json carries addedAfter,
			// so a human reading each line catches it; the CLI was the one surface where
			// the machine-readable channel disagreed with the human one.
			worst = max(worst, 2)
		}
	}
	return worst
}

// describeStatus is the one text line per file. The added-after suffix says WHICH fact set it
// (ADR-059), because "content added after the last signature" is false of the two causes that are
// not an append: a refused signature-shaped dictionary claiming to cover it, or a check nib could
// not complete. None of them is "unchanged since you signed".
//
// A refusal is said whenever there is one (P01.S03): a refused record is not a signer, so it can be
// present with `AddedAfter` false, and the facts compose rather than one replacing another.
func describeStatus(st sign.Status) string {
	switch st.State {
	case sign.Valid:
		s := fmt.Sprintf("valid (%d signer(s))", len(st.Signers))
		refusalSaid := false
		if st.AddedAfter {
			switch st.AddedAfterCause {
			case sign.AddedAfterRefusedSignature:
				s += "; content added after the last signature — and a signature Nib refused is present"
				refusalSaid = true
			case sign.AddedAfterCouldNotCheck:
				s += "; content added after the last signature could not be ruled out"
			default:
				s += "; content added after the last signature"
			}
		}
		if len(st.Refused) > 0 && !refusalSaid {
			s += "; a signature Nib refused is present"
		}
		return s
	case sign.Invalid:
		// A signature nib did not check (/pending 741): say which reading could not be made. First,
		// and whatever else is listed — since /pending 749 it is also set beside signers that WERE
		// checked, when the file carries one more that nib's signature reader never reached, and
		// "modified since signing" would then claim a check of bytes nobody hashed.
		if w, ok := uncheckedWords[st.Unchecked]; ok {
			return "INVALID — a signature is present that Nib could not check: " + w
		}
		// No signer at all, and something signature-shaped that is not one: "modified since
		// signing" would claim a signature that nib never found to check. The lines below name it.
		if len(st.Signers) == 0 && (len(st.Refused) > 0 || len(st.Timestamps) > 0) {
			return "INVALID — no signature Nib could check (see below)"
		}
		return "INVALID — modified since signing"
	default:
		return "unsigned"
	}
}

// signerLines is one line per signer, naming the key that signed (/pending 626). "valid (2
// signer(s))" is true of a document its first signer never saw again: anyone can append changed
// content and a signature of their own that covers it, every signature then checks out over its
// own bytes, and nothing is "added after the last signature". The count cannot tell that from two
// parties who meant to sign together; the fingerprints can, and the CLI has no vault to compare
// them against, so it prints them for the reader to. The fingerprint is the certificate the
// signature names (ADR-051) — never `/Name`, which is text the signer typed.
func signerLines(st sign.Status) []string {
	var out []string
	for i, sg := range st.Signers {
		who := "Nib could not establish which key signed"
		if sg.Fingerprint != "" {
			who = "key " + sg.Fingerprint
		}
		ok := "valid"
		if !sg.Valid {
			ok = "INVALID"
		}
		out = append(out, fmt.Sprintf("signer %d: %s — %s", i+1, who, ok))
	}
	if len(st.Signers) > 0 {
		out = append(out, "a valid signature shows its key signed those bytes, not whose key it is — compare each key with one you were given")
	}
	return out
}

// signerFlag is `nib verify --signer`: the fingerprints of the keys the caller expects to have signed, one per
// use or comma-separated. A value that is not a fingerprint as `nib verify` prints one — 64 hex digits, the
// SHA-256 of the signing certificate's public key (ADR-051) — is refused when the flag is read, so a mistyped
// key is a usage error and never a quiet "that key did not sign".
type signerFlag []string

func (sf *signerFlag) String() string { return "" }

func (sf *signerFlag) Set(v string) error {
	for _, fp := range strings.Split(v, ",") {
		fp = strings.TrimSpace(fp)
		if b, err := hex.DecodeString(fp); err != nil || len(b) != sha256.Size {
			return fmt.Errorf("%q is not a key fingerprint: want the 64 hex digits nib verify prints after \"key\"", fp)
		}
		*sf = append(*sf, fp)
	}
	return nil
}

// expectedSigners is `nib verify --signer`'s verdict on one file (/pending 626): the CLI has no vault, so it can
// say whose key signed only against keys the caller names. Unexpected holds the fingerprint of each signature
// that is from none of them — "" where Nib could not establish which key signed, which matches nobody (ADR-051) —
// and Missing each named key with no valid signature.
type expectedSigners struct {
	AsExpected bool     `json:"asExpected"`
	Unexpected []string `json:"unexpected"`
	Missing    []string `json:"missing"`
}

// signersAgainst compares st's signers with the expected keys through `p2p.SameParty`, the one door for "is this
// signer that party". nil when no key was named. An expected key is discharged only by a signature that verified.
func signersAgainst(st sign.Status, expected []string) *expectedSigners {
	if len(expected) == 0 {
		return nil
	}
	e := &expectedSigners{Unexpected: []string{}, Missing: []string{}}
	for _, sg := range st.Signers {
		if !slices.ContainsFunc(expected, func(fp string) bool { return p2p.SameParty(sg.Fingerprint, fp) }) {
			e.Unexpected = append(e.Unexpected, sg.Fingerprint)
		}
	}
	for _, fp := range expected {
		if !slices.ContainsFunc(st.Signers, func(sg sign.SignerInfo) bool { return sg.Valid && p2p.SameParty(sg.Fingerprint, fp) }) {
			e.Missing = append(e.Missing, fp)
		}
	}
	e.AsExpected = len(e.Unexpected) == 0 && len(e.Missing) == 0
	return e
}

// asExpected is true where no key was named (a nil receiver) or the signers are exactly the named keys.
func (e *expectedSigners) asExpected() bool { return e == nil || e.AsExpected }

// line is the one text line of the verdict.
func (e *expectedSigners) line() string {
	if e.AsExpected {
		return "signers: every signature is from a key you named, and each key you named signed"
	}
	var parts []string
	if n := len(e.Unexpected); n > 0 {
		parts = append(parts, fmt.Sprintf("%d signature(s) from a key you did not name", n))
	}
	if n := len(e.Missing); n > 0 {
		parts = append(parts, fmt.Sprintf("%d key(s) you named did not sign (%s)", n, strings.Join(e.Missing, ", ")))
	}
	return "NOT THE EXPECTED SIGNERS: " + strings.Join(parts, "; ")
}

// uncheckedWords is the CLI's sentence for each `sign.UncheckedCause` (/pending 741); `web/app.js`'s
// UNCHECKED_WORDS says the same, and both are held to the constants (`TestEveryUncheckedCauseIsSaid`).
var uncheckedWords = map[sign.UncheckedCause]string{
	sign.UncheckedHybridReference:   "this file stores part of its structure in a hybrid cross-reference stream (/XRefStm), which Nib's signature reader does not follow",
	sign.UncheckedUnread:            "Nib's signature reader did not reach it",
	sign.UncheckedUnreadable:        "Nib cannot read this file as a PDF",
	sign.UncheckedLookupCost:        "this file's object streams would take Nib's signature reader too long to read, so Nib refused to read them",
	sign.UncheckedTooManySignatures: "this document carries more than 64 signatures, which is more than Nib will check, so it checked none of them",
	sign.UncheckedEncrypted:         "this file is encrypted in a way Nib's signature reader cannot read, so its signature was not checked — that is not a finding that it was changed",
}

// refusedLines is one line per signature-shaped dictionary Nib refused, whatever the verdict. The
// `/Filter` is the document's own text — a PDF name decodes `#1B` to an escape byte — so it is
// printed `%q` and never reaches a terminal raw (it is already capped at 64 bytes by `sign`).
func refusedLines(st sign.Status) []string {
	var out []string
	for _, r := range st.Refused {
		out = append(out, fmt.Sprintf("refused: object %d (filter %q): %s", r.Obj, r.Filter, r.Cause))
	}
	return out
}

// timestampLines is one line per document timestamp. A timestamp names no signer and Nib does not
// check it (ADR-059, ADR-060), so the line says it is there and nothing about what it proves.
func timestampLines(st sign.Status) []string {
	var out []string
	for _, obj := range st.Timestamps {
		out = append(out, fmt.Sprintf("timestamp: object %d — a document timestamp; Nib does not check timestamps", obj))
	}
	return out
}

// --- timestamp: create / verify OpenTimestamps proofs -------------------------

func cmdTimestamp(args []string) int {
	fs := flag.NewFlagSet("nib timestamp", flag.ContinueOnError)
	var doVerify bool
	var force bool
	fs.BoolVar(&doVerify, "verify", false, "check each file against its .ots proof instead of creating one")
	fs.BoolVar(&force, "force", false, "re-stamp even where a .ots proof already exists (discards it)")
	fs.Usage = usageFunc(fs, "nib timestamp [--verify] [--force] FILE...", "Create an OpenTimestamps proof (FILE.ots) for each file, or with --verify\ncheck each file against its existing FILE.ots.\n\nA file that already has a proof is skipped, so re-running over a directory is\nsafe; --force re-stamps and discards the existing proof.\n\n--verify exits 2 unless every proof is confirmed in a Bitcoin block. A new proof\nis pending for hours before that: it is healthy, and it still exits 2.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() == 0 {
		// **"file", not "PDF", and that is a correction rather than a wording preference**
		// (`/pending 404`). Nothing on either timestamp path parses its input: both
		// `timestampCreate` and `timestampVerify` are `os.ReadFile` -> `sha256.Sum256` ->
		// `ots`, and `grep -rn "pdf" internal/ots/*.go` returns nothing. So this command
		// anchors ANY file, and this line was the only place in the product that said
		// otherwise — measured end to end on a 39-byte `.txt`: stamped, verified back as
		// pending, re-stamp skipped, and MISMATCH after one appended line.
		errf("timestamp needs at least one file")
		return 1
	}
	if doVerify {
		return timestampVerify(fs.Args())
	}
	return timestampCreate(fs.Args(), force)
}

// timestampCreate stamps each file, skipping one that already has a proof unless
// force is set.
//
// The skip is the important part, and it is not politeness. A .ots proof starts
// PENDING and becomes anchored to a Bitcoin block hours to days later; re-stamping
// replaces a confirmed proof with a fresh pending one and the anchoring is not
// recoverable. The README documents `for f in *.pdf; do nib timestamp "$f"; done`,
// which a user will naturally run twice — so the unguarded write turned an ordinary
// repeat into silent destruction of every proof in the directory.
//
// watchTimestamp has always had this guard; the two paths simply disagreed about
// the same invariant. Skipping (rather than erroring) also matches the
// ErrNotEncrypted-passes-through precedent for idempotent batch runs: a second pass
// over a directory should be a no-op that exits 0, not a failure.
func timestampCreate(files []string, force bool) int {
	client := safeClient()
	worst := 0
	for _, p := range files {
		proofPath := p + ".ots"
		if !force {
			if _, err := os.Stat(proofPath); err == nil {
				fmt.Printf("%s: skipped (%s exists; --force to re-stamp)\n", p, proofPath)
				continue
			}
		}
		data, err := os.ReadFile(p)
		if err != nil {
			errf("%v", err)
			worst = max(worst, 1)
			continue
		}
		digest := sha256.Sum256(data)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		proof, err := ots.Stamp(ctx, client, digest, ots.DefaultCalendars)
		cancel()
		if err != nil {
			errf("%s: could not reach an OpenTimestamps calendar server: %v", p, err)
			worst = max(worst, 1)
			continue
		}
		if err := writeNamed(proofPath, proof); err != nil {
			errf("%v", err)
			worst = max(worst, 1)
			continue
		}
		fmt.Printf("%s: wrote %s\n", p, proofPath)
	}
	return worst
}

func timestampVerify(files []string) int {
	client := safeClient()
	// minAgree 2: at least two of the independent public explorers must agree on
	// the attested block before the result is trusted (mirrors the GUI default).
	sources := make([]ots.BlockSource, len(ots.DefaultExplorers))
	for i, e := range ots.DefaultExplorers {
		sources[i] = ots.NewEsplora(e, client)
	}
	worst := 0
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			errf("%v", err)
			worst = max(worst, 1)
			continue
		}
		proof, err := os.ReadFile(p + ".ots")
		if err != nil {
			errf("%s: no proof file at %s", p, p+".ots")
			worst = max(worst, 1)
			continue
		}
		digest := sha256.Sum256(data)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		res, err := ots.VerifyProof(ctx, client, sources, 2, proof, digest)
		cancel()
		if err != nil {
			errf("%s: %v", p, err)
			worst = max(worst, 1)
			continue
		}
		fmt.Printf("%s: %s\n", p, describeProof(res))
		if res.State != ots.StateConfirmed {
			worst = max(worst, 2)
		}
	}
	return worst
}

func describeProof(res *ots.VerifyResult) string {
	switch res.State {
	case ots.StateConfirmed:
		return fmt.Sprintf("confirmed — Bitcoin block %d, %s", res.Height, res.Time.UTC().Format("2006-01-02"))
	case ots.StatePending:
		return "pending — not yet anchored to a Bitcoin block"
	case ots.StateMismatch:
		return "MISMATCH — proof is for a different document"
	default:
		return "INVALID — proof does not verify"
	}
}

// --- shared helpers -----------------------------------------------------------

// singleInput validates the one-input + required -o shape shared by the
// single-output transforms, returning the input path or a non-zero exit code.
func singleInput(fs *flag.FlagSet, out string) (string, int) {
	if out == "" {
		errf("missing -o/--out (the output file)") // export writes no PDF (ADR-231)
		return "", 1
	}
	if fs.NArg() != 1 {
		errf("expected one input PDF, got %d", fs.NArg())
		return "", 1
	}
	return fs.Arg(0), 0
}

// runTransform dispatches a single-output transform between its two modes: with
// -w/--in-place it rewrites each of N files in place; otherwise it takes one
// input and the required -o output. The two are mutually exclusive.
func runTransform(fs *flag.FlagSet, out string, inPlace bool, fn func([]byte) ([]byte, error)) int {
	if inPlace {
		if out != "" {
			errf("-o/--out cannot be combined with -w/--in-place")
			return 1
		}
		if fs.NArg() == 0 {
			errf("nothing to do: give one or more PDFs to rewrite with -w")
			return 1
		}
		return transformInPlace(fs.Args(), fn)
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	return transform(in, out, fn)
}

// signedInPlace reports whether rewriting pdf in place would destroy a
// signature. Any structural rewrite invalidates every signature on a document —
// the byte ranges each signature covers cease to exist — and in place there is
// no undo and no second copy. The loss is silent, too: the result is a perfectly
// valid PDF that simply no longer proves anything.
//
// So Nib refuses, and says why. This is the destructive twin of the judgment
// `nib watch` already makes about unattended `sign` (watch.go): an operation
// whose consequence the user cannot see coming is not a silent default.
//
// Writing to a NEW file is deliberately unaffected — the original survives, and
// deliberately stripping a signature into a copy is a legitimate thing to want.
// `-o` naming the input is not a new file (`overwritesSignedInput`).
// A document with an empty placeholder signature field verifies as Unsigned, so
// it rewrites normally; there is nothing there to lose.
func signedInPlace(pdf []byte) bool {
	return sign.Verify(pdf).State != sign.Unsigned
}

// overwritesSignedInput reports whether writing to out would replace the signed PDF that was read
// from in (/pending 777). `-o` naming the input — by the same path, another spelling of it, a
// symlink or a hard link — is in place in every way that matters: the original does not survive,
// so "writing to a new file is unaffected" is false of it, and `nib optimize a.pdf -o a.pdf`
// destroyed a signature `nib optimize -w a.pdf` refuses to touch. Every `-o` writer that rewrites
// the document asks here. Three do not, by name: `sign` (a signature is appended to a signed
// input, which keeps the ones it has), `tag` (`tagwrite` refuses a signed document on any spelling)
// and `attachments --extract` (its output is not the document; what it replaces is the user's call).
func overwritesSignedInput(in, out string, pdf []byte) bool {
	return sameFile(in, out) && signedInPlace(pdf)
}

// sameFile reports whether two paths name one existing file. Stdin and stdout ("-") name none.
func sameFile(a, b string) bool {
	if a == "-" || b == "-" || a == "" || b == "" {
		return false
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// earlierSameFile returns the first of files[:i] that names the same file as files[i].
func earlierSameFile(files []string, i int) (string, bool) {
	for _, f := range files[:i] {
		if sameFile(f, files[i]) {
			return f, true
		}
	}
	return "", false
}

// refuseSignedInPlace is the one message every in-place door gives, so the
// remedy reads the same wherever the user meets it.
const refuseSignedInPlace = "refusing to rewrite a signed PDF in place — that invalidates every signature on it; write the result to a new file instead"

// transformInPlace applies fn to each file and rewrites it atomically. A file
// that fails to read or transform is reported and skipped; the rest continue,
// and the worst per-file outcome becomes the exit code. This is the -w door for
// every runTransform command — optimize, sanitize, rotate, normalize, pagenum,
// pagelabels and the rest — so the signed-document guard sits here rather than
// in any one of them.
func transformInPlace(files []string, fn func([]byte) ([]byte, error)) int {
	worst := 0
	for i, p := range files {
		// A file named twice (`*.pdf report*.pdf`, or `a.pdf ./a.pdf`) is rewritten once: a rotation
		// or a page number applied twice is not what either spelling asked for (/pending 670).
		if first, ok := earlierSameFile(files, i); ok {
			fmt.Printf("%s: skipped (the same file as %s, already handled in this run)\n", p, first)
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			errf("%v", err)
			worst = max(worst, 1)
			continue
		}
		if signedInPlace(data) {
			errf("%s: %s", p, refuseSignedInPlace)
			worst = max(worst, 1)
			continue
		}
		res, err := fn(data)
		if err != nil {
			errf("%s: %v", p, err)
			worst = max(worst, 1)
			continue
		}
		if err := writeAtomic(p, res); err != nil {
			errf("%s: %v", p, err)
			worst = max(worst, 1)
			continue
		}
		fmt.Printf("%s: rewritten\n", p)
	}
	return worst
}

// transform reads in, applies fn, and writes the result to out. in and out may
// be "-" for stdin / stdout, so commands compose in a pipeline.
func transform(in, out string, fn func([]byte) ([]byte, error)) int {
	data, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if overwritesSignedInput(in, out, data) {
		errf("%s: %s", in, refuseSignedInPlace)
		return 1
	}
	res, err := fn(data)
	if err != nil {
		errf("%s: %v", inputName(in), err)
		return 1
	}
	return writeOut(out, res)
}

func writeOut(out string, data []byte) int {
	if err := writeOutput(out, data); err != nil {
		errf("%v", err)
		return 1
	}
	return 0
}

// readInput reads a PDF from path, or from stdin when path is "-".
func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

// writeOutput writes data to out, or to stdout when out is "-". It refuses to
// dump a file onto a terminal, where the raw bytes would be unreadable garbage — a PDF,
// or any format `nib export` writes, so the words name no format.
func writeOutput(out string, data []byte) error {
	if out == "-" {
		if stdoutIsTerminal() {
			return errors.New("refusing to write the output to the terminal; redirect with > or pass -o FILE")
		}
		_, err := os.Stdout.Write(data)
		return err
	}
	return writeNamed(out, data)
}

// stdoutIsTerminal is the one test for "stdout is a terminal", which every command writing raw bytes to
// stdout refuses (writeOutput's PDF or export, `nib images --out-dir -`'s stream).
func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// inputName labels an input in messages: "-" reads as "<stdin>".
func inputName(path string) string {
	if path == "-" {
		return "<stdin>"
	}
	return path
}

// stampMany is `nib stamp --stamps`: one input, one output, a list of stamps from a file or stdin.
func stampMany(fs *flag.FlagSet, out, stampsPath string, asJSON bool) int {
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	if in == "-" && stampsPath == "-" {
		errf("the PDF and --stamps cannot both be - : stdin is one stream")
		return 1
	}
	list, err := readInput(stampsPath)
	if err != nil {
		errf("%v", err)
		return 1
	}
	var rep stampsReport
	rc := transform(in, out, func(b []byte) ([]byte, error) {
		stamped, r, err := applyStamps(b, list)
		rep = r
		return stamped, err
	})
	if rc != 0 {
		return rc
	}
	if asJSON {
		j, _ := json.Marshal(rep)
		fmt.Fprintln(os.Stderr, string(j))
	} else {
		errf("stamped %d text line(s) and %d picture(s); %d shrunk, %d wrapped, %d overran their box", rep.Text, rep.Images, rep.Shrunk, rep.Wrapped, rep.Overran)
	}
	return 0
}

// cmdSearch is `nib search DIR WORDS...` (/pending 395, ADR-257): the window's Search a folder…, through the same
// package. A hit is a line `path:page: snippet` on stdout; a file it could not read is a line on stderr with its cause,
// and a search stopped at a cap says which. Exit 0 with hits, 2 with none, 1 on a refusal.
func cmdSearch(args []string) int {
	fs := flag.NewFlagSet("nib search", flag.ContinueOnError)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "emit the result as JSON: hits, files read, files skipped with their cause, and why it stopped")
	fs.Usage = usageFunc(fs, "nib search DIR WORDS... [--json]", "Find the words in every PDF under a folder (eight levels down, hidden folders and links skipped), without regard to case or spacing. One line per page that holds them: path, page, the words around the first. Files it could not read (a scan with no text layer, a password, too large, not a PDF) are named on stderr.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if fs.NArg() < 2 {
		errf("expected a folder and the words to find, got %d arguments", fs.NArg())
		return 1
	}
	res, err := foldersearch.Search(context.Background(), fs.Arg(0), strings.Join(fs.Args()[1:], " "), foldersearch.Options{})
	if err != nil {
		errf("%v", err)
		return 1
	}
	if asJSON {
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
	} else {
		for _, h := range res.Hits {
			fmt.Printf("%s:%d: %s\n", termText(h.Path), h.Page, termText(h.Snippet))
		}
	}
	for _, s := range res.Skipped {
		errf("%s: not searched (%s)", termText(s.Path), skippedWords[s.Cause])
	}
	if res.Partial > 0 {
		errf("%d file(s) have pages with no text (a scan inside a document), which were not searched", res.Partial)
	}
	if res.Stopped != "" {
		errf("the search stopped early: %s", stoppedWords[res.Stopped])
	}
	if len(res.Hits) == 0 {
		return 2
	}
	return 0
}

var skippedWords = map[string]string{
	foldersearch.CauseNoText:     "no page has text: a scan without a text layer — run OCR on it first",
	foldersearch.CauseEncrypted:  "it needs a password",
	foldersearch.CauseTooLarge:   "it is larger than a search reads",
	foldersearch.CauseUnreadable: "it does not read as a PDF",
}

var stoppedWords = map[string]string{
	foldersearch.StopFiles: "it read as many files as one search reads (2,000)",
	foldersearch.StopHits:  "it found as many pages as one search lists (500)",
	foldersearch.StopTime:  "it ran out of time",
}
