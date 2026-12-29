// Package cli implements nib's headless subcommands — the scriptable surface
// that runs PDF operations without the loopback server or a browser. main
// dispatches to Run before binding a port: a recognized verb runs and exits,
// while any other first argument (a PDF path, --replace, or nothing) falls
// through to the normal desktop boot.
//
// Conventions, kept uniform across every command:
//   - commands that produce a PDF take their inputs as positional arguments and
//     write the result to the -o/--out FILE flag (required);
//   - timestamp writes a FILE.ots proof beside each input; verify prints a
//     report — neither uses -o;
//   - errors go to stderr; the exit status is 0 on success, 1 on a usage or I/O
//     error, 2 when a verification fails (`verify`, and `ua` for a clause that fails
//     or could not be checked), and 3 when `export` refuses the document (a cause token on
//     stderr: encrypted, no-text, unread-glyphs, empty; degraded with --strict). Two commands differ, each on purpose: `discover`
//     and `rendezvous` exit 2 for a usage error, because 1 is their verdict about
//     the machine; and `timestamp --verify` exits 2 for a proof that is only
//     pending.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"nib/internal/addrscope"
	"nib/internal/atomicfile"
	"nib/internal/safe"
	"nib/internal/tempdir"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// buildVersion is the version Run was given, kept so the DIAGNOSTICS can name the build.
//
// `nib rendezvous` and `nib discover` exist to be pasted to somebody else, and a report
// that does not say which build produced it costs a round trip every time.
var buildVersion = "dev"

// Run executes a headless subcommand. It reports handled=false (so main
// continues to the desktop boot) when args is empty or its first element is not
// a known verb; otherwise it runs the command and returns its exit code.
func Run(args []string, version string) (handled bool, code int) {
	if version != "" {
		buildVersion = version
	}
	if len(args) == 0 {
		if headless() {
			errf("no command given (NIB_HEADLESS is set, so the desktop app is never started; run \"nib help\")")
			return true, 1
		}
		return false, 0
	}
	switch args[0] {
	case "version", "--version":
		return true, printVersion(args[1:], version)
	case "help", "--help", "-h":
		printUsage(os.Stdout)
		return true, 0
	}
	run, ok := commands[args[0]]
	if !ok {
		// Not a known verb. Normally the first arg is a PDF path and main opens the
		// desktop app — but a transform-only flag (-o/--out/-w/--in-place) among the
		// args means the user meant a headless command and mistyped the verb; booting
		// the GUI would silently discard their -o. Only that unambiguous signal is
		// treated as a typo; a bare non-verb still falls through to open a file.
		if hasTransformFlag(args[1:]) {
			fmt.Fprintf(os.Stderr, "nib: unknown command %q (run \"nib help\" for the command list)\n", args[0])
			return true, 1
		}
		if headless() {
			fmt.Fprintf(os.Stderr, "nib: unknown command %q (run \"nib help\" for the command list)\n", args[0])
			return true, 1
		}
		return false, 0 // not a subcommand — let main open the desktop app
	}
	if statelessVerbs[args[0]] {
		model.ConfigPath = "disable"
	} else {
		usePrivateConfig()
	}
	return true, run(args[1:])
}

// APIVersion is the integer a program pins to (`nib version --json`, ADR-183). **Raise it when a command's
// flags, a JSON key or an exit code changes incompatibly** — a rename, a removal, a changed meaning — and
// never for an addition. `TestTheMachineReadableShapesAreLocked` fails on the change that should raise it.
const APIVersion = 1

// capabilities are the behaviours a program may need to ask about before calling (ADR-225), listed by
// `nib version --json`. One is listed only where this binary has it; each is named in
// docs/cli-machine-readable.md (`TestEveryCapabilityIsDocumented`). A new one is an addition: APIVersion stays.
var capabilities = []string{
	"images-stdout",           // `nib images IN --out-dir -` writes the pictures to stdout as one framed stream
	"export-formula-pictures", // `nib export` writes a formula as a picture in docx, odt, pptx, html and epub (PLAN-pdf-maths P02, ADR-231)
	"export-title-author",     // `nib export --title T --author A` (/pending 1015)
	"export-cover",            // `nib export --format epub --cover IMAGE` marks the book's cover (/pending 1016)
	"sign-vault",              // `nib sign --vault` certifies with the vault's own identity and prints its key (ADR-252)
}

// printVersion answers `nib version`: "nib 2.18.0", or with --json {"version","api","commands","capabilities"}.
// commands is every verb the binary has, sorted, so a program can ask for one instead of parsing help.
func printVersion(args []string, version string) int {
	for _, a := range args {
		if a != "--json" && a != "-json" {
			errf("unknown argument %q (nib version [--json])", a)
			return 1
		}
	}
	if len(args) == 0 {
		fmt.Println("nib " + version)
		return 0
	}
	verbs := make([]string, 0, len(commands)+1)
	for v := range commands {
		verbs = append(verbs, v)
	}
	verbs = append(verbs, "version")
	sort.Strings(verbs)
	caps := append([]string(nil), capabilities...)
	sort.Strings(caps)
	b, err := json.Marshal(struct {
		Version      string   `json:"version"`
		API          int      `json:"api"`
		Commands     []string `json:"commands"`
		Capabilities []string `json:"capabilities"`
	}{version, APIVersion, verbs, caps})
	if err != nil {
		errf("%v", err)
		return 1
	}
	fmt.Println(string(b))
	return 0
}

// headless reports whether the caller asked that nib never start the desktop app (ADR-183).
//
// **An environment variable and not a flag, on purpose:** the program that sets it is the one
// that cannot rely on its own argument list being a verb — a flag would be a second spelling of
// the same rule (ADR-009). Under it every first argument that is not a verb is `unknown
// command`, with or without a transform flag, and no argument at all is a usage error.
func headless() bool { return os.Getenv("NIB_HEADLESS") == "1" }

// statelessVerbs are the commands that never draw text with a font pdfcpu has to supply: they read, list, split, join,
// or reuse streams a document already holds. They run with pdfcpu's configuration disabled, so they touch no disk at
// all (ADR-183). Every other verb gets a private configuration (usePrivateConfig), because the default for a command
// not named here must be the one that cannot lose a font. `TestNoVerbWritesThePdfcpuConfiguration` runs each of these
// beside the verbs that draw, and fails on the "embedded faces are unavailable" degrade.
var statelessVerbs = map[string]bool{
	"fields": true, "text": true, "info": true, "export-xfdf": true, "merge": true, "split": true, "search": true,
	"flatten": true, "images": true,
	// export draws no text with a pdfcpu font: it reads the document and writes another format. Only a document with
	// formulas, in a format that carries pictures, makes a scratch directory (the crop door's, `internal/tempdir`).
	"export": true,
	// fill and author draw only what Helvetica draws unless their data has non-ASCII text, and upgrade themselves
	// to a private configuration then (needsWideFont); ASCII data touches no disk at all.
	"fill": true, "author": true,
}

var privateConfig struct {
	sync.Once
	dir *tempdir.Dir
}

// usePrivateConfig points pdfcpu at a configuration directory private to this process (ADR-183): a verb never writes
// `$XDG_CONFIG_HOME/pdfcpu` (config.yml, certs/, fonts/Roboto-Regular.gob), and nothing it installs outlives the process
// once Cleanup has run. Idempotent; made once per process, because pdfcpu caches the first configuration it builds and
// mdpdf remembers which faces it has installed.
//
// **It is a private root and not a disabled configuration for the verbs that draw, and the first version of this
// decision disabled it for all of them.** `api.DisableConfigDir` leaves pdfcpu with no user fonts at all (its own
// documentation says so). nib installs the embedded faces its stamped text, page numbers, contents page and Markdown
// conversion draw in into that directory (`mdpdf.InstallFaces`), and pdfcpu's form fill reaches for Roboto from it when a
// value is not Latin: with the configuration disabled they all degraded, with a log line, to unembedded Base-14 fonts,
// and a fill of "Иван" failed outright ("font Roboto-Regular not available"). `fill` on ASCII values had been checked and
// passed; `nib stamp --stamps` and a Cyrillic fill are what showed the rest.
//
// `api.EnsureDefaultConfigAt` is deprecated in v0.16.2 for `LoadConfiguration`, but it is the call that makes every
// `model.NewDefaultConfiguration()` site in the tree answer from this root, and it must run before any is built — no
// package-level variable builds one (`TestNoPackageLevelPdfcpuConfiguration`). The root is a `tempdir` directory (ADR-185); a killed
// process leaves its few hundred kilobytes of public fonts there until the next start's sweep removes them. If the root
// cannot be made the configuration is disabled and text degrades to the core fonts, as it logs.
func usePrivateConfig() {
	privateConfig.Do(func() {
		dir, err := tempdir.New("pdfcpu")
		if err == nil {
			if err = api.EnsureDefaultConfigAt(dir.Path()); err == nil {
				privateConfig.dir = dir
				return
			}
			dir.Close()
		}
		model.ConfigPath = "disable"
	})
}

// Cleanup removes the private configuration directory, if one was made. main calls it once Run has returned.
func Cleanup() {
	if privateConfig.dir != nil {
		privateConfig.dir.Close()
		privateConfig.dir = nil
	}
}

// needsWideFont reports whether form data could carry text that Helvetica cannot draw: any non-ASCII byte, or an escape
// that could spell one (`\u…` in JSON, `&#…;` in XFDF). pdfcpu's fill then draws it in Roboto, which lives in the
// configuration directory; ASCII data does not, and a fill of it touches no disk at all.
func needsWideFont(data []byte) bool {
	for _, b := range data {
		if b >= 0x80 {
			return true
		}
	}
	return bytes.Contains(data, []byte(`\u`)) || bytes.Contains(data, []byte("&#"))
}

// hasTransformFlag reports whether args carry an output flag that only the
// headless transform commands accept, so a non-verb first argument alongside one
// is a mistyped command rather than a file to open in the desktop app.
//
// **`--out-dir` and `--data` are in the list, and their absence was the defect.** The list
// knew only `-o/--out/-w/--in-place`, while `split`, `fill` (CSV mail-merge) and
// `pagenum --continuous` write through `--out-dir` and `fill` requires `--data`. So
// `nib splt big.pdf --out-dir out --every 2` was not recognised as a mistyped verb: it fell
// through to the desktop boot, `flag.Parse` stopped at the first non-flag, and
// `initialFile` returned a path to a file named "splt". The batch was silently discarded —
// exactly the outcome this guard's own comment says it exists to prevent, for the three
// subcommands that produce the MOST files.
//
// **`--do` is in the list for the same reason** (/pending 653): it is `watch`'s required flag and no
// other command's, so `nib wach ~/inbox --do sanitize` — the verb that runs unattended over a
// directory — opened a window on a file named "wach".
func hasTransformFlag(args []string) bool {
	for _, a := range args {
		switch a {
		case "-o", "--out", "-w", "--in-place", "--out-dir", "--data", "--do", "-do":
			return true
		}
		if strings.HasPrefix(a, "-o=") || strings.HasPrefix(a, "--out=") ||
			strings.HasPrefix(a, "--out-dir=") || strings.HasPrefix(a, "--data=") ||
			strings.HasPrefix(a, "--do=") || strings.HasPrefix(a, "-do=") {
			return true
		}
	}
	return false
}

// commands maps each verb to its handler. version/help are handled in Run.
var commands = map[string]func([]string) int{
	"timestamp":   cmdTimestamp,
	"verify":      cmdVerify,
	"optimize":    cmdOptimize,
	"shrink":      cmdShrink,
	"contents":    cmdContents,
	"merge":       cmdMerge,
	"sanitize":    cmdSanitize,
	"sign":        cmdSign,
	"watch":       cmdWatch,
	"rotate":      cmdRotate,
	"pages":       cmdPages,
	"split":       cmdSplit,
	"encrypt":     cmdEncrypt,
	"decrypt":     cmdDecrypt,
	"nup":         cmdNup,
	"booklet":     cmdBooklet,
	"normalize":   cmdNormalize,
	"pagenum":     cmdPagenum,
	"stamp":       cmdStamp,
	"pagelabels":  cmdPagelabels,
	"fill":        cmdFill,
	"flatten":     cmdFlatten,
	"export-xfdf": cmdExportXFDF,
	"fields":      cmdFields,
	"info":        cmdInfo,
	"text":        cmdText,
	"search":      cmdSearch,
	"pdfa":        cmdPDFA,
	"ua":          cmdUA,
	"tag":         cmdTag,
	"office":      cmdOffice,
	"import":      cmdOffice, // the same command under the name PLAN-import-export D15 gives it
	"author":      cmdAuthor,
	"attachments": cmdAttachments,
	"outline":     cmdOutline,
	"images":      cmdImages,
	"export":      cmdExport,
	"objects":     cmdObjects,
	"register":    cmdRegister,
	"unregister":  cmdUnregister,
	"discover":    cmdDiscover,
	"rendezvous":  cmdRendezvous,
}

func printUsage(w *os.File) {
	fmt.Fprint(w, `nib — local PDF tool

Run "nib" with no command (optionally a PDF path) to open the desktop app.
These subcommands run headlessly, without a browser:

  nib register                    (Windows) offer Nib for PDFs in "Open with"
  nib unregister                  (Windows) undo register
  nib timestamp FILE...           write an OpenTimestamps proof (FILE.ots) per file
  nib timestamp --verify FILE...  check each FILE against its FILE.ots proof
  nib verify [--json] FILE...     report signature integrity (exit 2 if not wholly signed)
  nib optimize IN -o OUT          losslessly shrink a PDF
  nib contents IN -o OUT          insert a contents page from the bookmarks (else the headings)
  nib shrink IN -o OUT            make the pictures smaller, keep text and colours (--level N | --target 1MB)
  nib merge IN... -o OUT          concatenate PDFs or images into one
  nib sanitize IN -o OUT          strip metadata and active content (JS, actions)
                                  (--fields: also form fields that are on no page)
  nib sign IN -o OUT --cert C.p12 certify a PDF with an imported .p12 identity
  nib sign IN -o OUT --vault      certify with this computer's own Nib identity, as Finalize does
  nib rotate IN -o OUT --deg N    rotate pages (90/180/270; --pages to limit)
  nib pages IN -o OUT --keep SEL  keep/reorder (or --remove) pages, e.g. 1-3,5
  nib split IN --out-dir DIR …    burst into files by --every N, --ranges, or --bookmarks
  nib encrypt IN -o OUT           add AES-256 password protection (--password-file)
  nib decrypt IN -o OUT           remove password protection / owner restrictions
  nib nup IN -o OUT --n N         place N pages per sheet (2/4/6/9/16…)
  nib booklet IN -o OUT           impose for saddle-stitch printing (print flipping on the short edge)
  nib normalize IN -o OUT         resize every page to the doc's most common size
  nib pdfa IN -o OUT               convert to a PDF/A-2b archival candidate (--gs: via Ghostscript)
  nib ua IN                        check the PDF/UA-1 clauses nib verifies (not a certificate)
  nib tag tree IN [--json]         print the document's existing structure tree (its tags)
  nib tag propose IN [--json]      print the structure nib would propose, without writing it
  nib tag commit IN -o OUT --review REVIEW.json   write a reviewed proposal (or -w IN)
  nib tag edit IN -o OUT --edits EDITS.json       correct the existing tree, as one batch (or -w IN)
  nib office IN -o OUT             convert a document (.md/.docx/.xlsx/.odt/…) to PDF (office formats need LibreOffice)
  nib search DIR WORDS... [--json] find the words in every PDF under a folder (and name the files it could not read)
  nib pagenum IN -o OUT           stamp running page numbers / Bates numbering
                                  (--continuous threads one counter across FILE…)
  nib stamp IN -o OUT             put text, a diagonal watermark or a logo on every page (--text/--watermark/--image, --pages)
  nib pagelabels IN -o OUT        set logical page labels (--range PAGE:STYLE[:START[:PREFIX]])
  nib fill IN --data D            fill a form from JSON/XFDF (-o OUT), or mail-merge a CSV (--out-dir DIR)
  nib author IN --fields F.json -o OUT  add fillable form fields (with optional default values) to a PDF's pages
  nib import IN -o OUT            the same command as nib office (--type md for stdin, --page-size, --margin; --set KEY=VALUE fills {{key}} in .md, .docx, .odt)
  nib flatten IN -o OUT           burn a form's widgets into the page as vector content and remove the form
  nib export-xfdf IN -o OUT        export a form's field data as XFDF (Acrobat/Foxit interchange)
  nib fields IN [--json]          list a form's fields: name, type, label, page, rectangle (no values)
  nib info IN [--json]            list each page's size as shown, /Rotate and boxes
  nib text IN [--json]            list the text each page prints, with its place (a whole document, read once)
  nib attachments IN [--json]     list embedded files (--extract ID|NAME / --add FILE)
  nib images IN --out-dir DIR     write the document's embedded pictures to DIR (--json: list them)
  nib export --format F IN -o OUT write the document as md, html, txt, docx, odt, epub or pptx
                                  (--json: what it did not carry; exit 3 on a refusal, --strict: also on degraded)
  nib objects IN --page N [--json]  list the pictures a page draws, each with the number and digest an edit names
  nib objects remove IN --page N --picture K --digest D -o OUT   remove one picture from the page (or -w IN)
  nib objects move IN --page N --picture K --digest D --box L,T,R,B -o OUT   move or resize one picture (or -w IN)
  nib objects replace IN --page N --picture K --digest D --with FILE -o OUT   put another picture in its place (or -w IN)
  nib outline IN [--json]         list the document's bookmark outline (--propose: from its headings; --set FILE -o OUT: replace)
  nib discover [--seconds N]      report what link-local peer discovery can see here
  nib rendezvous [--seconds N]    report whether the DHT remote co-signing uses is
                                  reachable (contacts the public internet)
  nib watch DIR --do OP           run open/timestamp/optimize/sanitize/ua on each new PDF
  nib version [--json]            print the version (--json: version, api number, command list)

Set NIB_HEADLESS=1 when a program calls nib: any first argument that is not a command above
is then "unknown command" (exit 1) and the desktop app is never started.

Commands that produce a PDF require -o/--out FILE. For optimize, shrink, contents, merge, sanitize,
sign, rotate, pages, encrypt, decrypt, booklet, nup, normalize, pagenum, stamp, pagelabels, fill (JSON/XFDF), and export-xfdf, "-" reads a PDF from stdin or (as
-o -) writes it to stdout, so they compose in a pipeline. Exit status is non-zero
on failure (verify: 2 when a signature is invalid or absent; export: 3 when it refuses the document).

sign reads the .p12 passphrase from --password-file FILE, the NIB_P12_PASSWORD
environment variable, or a no-echo terminal prompt — never from the command
line. sign --vault opens the vault from your SSH key and its post-quantum key
file and asks for nothing, so anything running as you can sign as you with it.
Run "nib <command> -h" for a command's own flags.
`)
}

// parse runs fs.Parse and maps the outcome to a CLI result: ok is false when
// the caller should return code (a usage error → 1, or -h → 0 after fs printed
// its usage). Flags may appear before or after the positional file arguments —
// stdlib flag stops at the first non-flag, so reorder lifts the flags first.
func parse(fs *flag.FlagSet, args []string) (code int, ok bool) {
	fs.SetOutput(os.Stderr)
	switch err := fs.Parse(reorder(fs, args)); {
	case err == nil:
		return 0, true
	case errors.Is(err, flag.ErrHelp):
		return 0, false
	default:
		return 1, false
	}
}

// reorder lifts flag tokens (and the value of any non-boolean flag) ahead of the
// positional arguments, so flags work in any position — stdlib flag otherwise
// stops at the first non-flag. A "--" terminator ends flag scanning; everything
// after it is positional. Unknown flags are left in place for fs.Parse to report.
func reorder(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			// Kept, not dropped: the result goes back through fs.Parse, which would otherwise read
			// a file named `-weird.pdf` after the terminator as a flag (/pending 777).
			flags = append(flags, "--")
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.ContainsRune(name, '=') {
			continue // --flag=value carries its own value
		}
		// A non-boolean flag consumes the next token as its value.
		if f := fs.Lookup(name); f != nil && !isBoolFlag(f) && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, pos...)
}

func isBoolFlag(f *flag.Flag) bool {
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && bf.IsBoolFlag()
}

// outFlag registers the shared -o/--out output-file flag (both spellings set p).
func outFlag(fs *flag.FlagSet, p *string) {
	fs.StringVar(p, "o", "", "write the output PDF to `FILE` (required)")
	fs.StringVar(p, "out", "", "write the output PDF to `FILE` (required)")
}

// inPlaceFlag registers the shared -w/--in-place flag (both spellings set p),
// which rewrites each input file in place instead of writing to -o.
func inPlaceFlag(fs *flag.FlagSet, p *bool) {
	fs.BoolVar(p, "w", false, "rewrite each input file in place (batch); excludes -o")
	fs.BoolVar(p, "in-place", false, "rewrite each input file in place (batch); excludes -o")
}

// writeAtomic replaces path with data without risking a half-written file: it
// writes a temp file in the same directory, copies the original's permission
// mode onto it, then renames over path (an atomic replace on every target OS).
// A failed write or transform therefore never corrupts or relaxes the original.
func writeAtomic(path string, data []byte) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return writeNamed(path, data)
}

// writeNamed is the one door every file this package writes goes through (`/pending 504`): a path
// the user named, or one derived inside a directory they named. It is writeAtomic without the
// requirement that the file already exist — a new file gets mode 0644, an existing one keeps its own.
//
// **Why not `os.WriteFile`, which four output paths used.** It truncates the target and then
// writes, so `nib optimize a.pdf -o a.pdf` — or `--out-dir` pointed at the input's own folder —
// destroyed the only copy the instant the output began, and a failure part-way left neither.
// Through `atomicfile.ReplaceDurable` the original stays whole until the new bytes are on disk, it
// keeps the mode it had, and a symlink is followed to its target rather than replaced by the rename.
func writeNamed(path string, data []byte) error {
	return writeNamedMode(path, data, atomicfile.UserFileMode)
}

// writeNamedMode is writeNamed for a caller whose new-file mode is a decision somebody made rather
// than this door's default.
//
// **It exists so a split part can NAME its mode** (/pending 570). The two split doors wrote new
// parts 0600 and 0644 for the same operation because each inherited whatever its helper passed, and
// the fix is not that they now agree by coincidence in a second place — it is that both say
// `pdfops.SplitPartMode` out loud at the site. Every other caller keeps the 0644 this door has
// always given a new file, through the wrapper above — which now says `atomicfile.UserFileMode`
// rather than a literal, because the GUI's two save doors were passing 0600 for the same class of
// file and nobody had noticed the three doors disagreed (/pending 572).
//
// perm applies only to a path that does not exist yet; an existing regular file keeps its own bits,
// which is `ReplaceDurable`'s contract and not this wrapper's to restate.
func writeNamedMode(path string, data []byte, perm os.FileMode) error {
	// **The one named exemption, and it is why this wrapper still exists.** A target that exists
	// and is not a regular file — `-o /dev/null`, a named pipe — is written straight through:
	// renaming over a device is not what anyone asked for, and there is no copy to protect.
	// `os.Stat` follows a link, so a link TO a device takes this branch and a link to a regular
	// file falls through to the door below, which is the same classification as before.
	if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
		return os.WriteFile(path, data, 0o644)
	}
	// **`atomicfile.ReplaceDurable`, and this used to be a second copy of that door** (/pending 515).
	//
	// It carried its own mode-preserving stat and its own `filepath.EvalSymlinks`, under a comment
	// arguing both *"stay HERE rather than moving into the door: following a link is right for a
	// path the user named on the command line and wrong for `atomicfile`'s other callers"*. That was
	// true of `WriteDurable`, which is what this called, and it stopped being the whole truth when
	// /pending 499 split off `ReplaceDurable` — *"WriteDurable for a file the USER owns"* — which is
	// exactly the class this argument describes. The GUI's save doors reach the same rule through the
	// same function, so a link followed here and replaced there cannot happen (ADR-009).
	//
	// Durable, not merely atomic, and the contract decides it rather than taste: `-w` renames over
	// the user's ONLY copy, so the original inode is gone the instant the rename lands. The
	// alternative would let a crash inside the writeback window leave a truncated PDF where the
	// original was, after this command has already printed "rewritten". Measured cost on this host
	// (ext4/NVMe): about 14 ms per file, roughly flat from 100 KB to 10 MB — an order below the
	// transform each of these files has already paid. Unmeasured, and named as such: network
	// filesystems and spinning disks.
	//
	// perm is the mode for a file that does not exist yet; an existing one keeps its own.
	return atomicfile.ReplaceDurable(path, data, perm)
}

// sourceFile is the path an input argument reads from, or "" when it is not a file at all.
//
// `readInput` treats "-" as stdin, and a bare `os.Stat("-")` would happily match a file literally
// named `-` in the working directory — so the caller that asks "is this output the document I am
// reading?" needs the distinction made here rather than guessed at the door.
func sourceFile(arg string) string {
	if arg == "-" {
		return ""
	}
	return arg
}

// usageFunc returns a FlagSet usage that prints a one-line synopsis and help,
// then the command's own flag defaults.
func usageFunc(fs *flag.FlagSet, synopsis, help string) func() {
	return func() {
		// fs.Output(), not os.Stderr. A FlagSet's output is settable and PrintDefaults on
		// the next line already honours it, so writing the synopsis to os.Stderr split one
		// message across two destinations the moment anything set one — which is what a
		// test capturing this text has to do. It defaults to os.Stderr, so the shipped
		// behaviour is unchanged.
		fmt.Fprintf(fs.Output(), "usage: %s\n\n%s\n", synopsis, help)
		fs.PrintDefaults()
	}
}

// errf prints a CLI error to stderr with the nib: prefix. The message goes through `termText`
// whole: an error routinely wraps a document's own text (a name, a path inside the file, a file
// name found by `nib watch`), and no format string here carries a control character of its own.
func errf(format string, a ...any) {
	fmt.Fprintln(os.Stderr, "nib: "+termText(fmt.Sprintf(format, a...)))
}

// safeClient is the HTTP client for the timestamp paths. It blocks connections
// to loopback/private/link-local addresses on every dial (including redirect
// hops), so a hostile calendar URL embedded in an untrusted .ots proof can't be
// used to probe the user's own network — mirroring the server's
// untrustedFetchClient. The public calendars and explorers it normally reaches
// are unaffected.
func safeClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   30 * time.Second,
				KeepAlive: 30 * time.Second,
				Control:   blockPrivateIP,
			}).DialContext,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return requireHTTPScheme(req.URL)
		},
	}
}

func requireHTTPScheme(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	return nil
}

// blockPrivateIP refuses any address `addrscope.Routable` refuses, at connect time on the
// resolved IP. **Shared with `internal/server`'s copy since P04's phase close** — the two
// were byte-identical, both weaker than the repo's own table, and duplicating a security
// predicate is how one of them gets fixed.
func blockPrivateIP(_, address string, _ syscall.RawConn) error {
	return addrscope.RefuseNonPublicDialAddress(address)
}

// interruptContext is the context a command that may run an outside converter (LibreOffice, Ghostscript, a
// HEIF decoder, a browser) hands to pdfops. Ctrl-C or SIGTERM cancels it, which kills the converter's whole
// process group and lets the conversion's deferred directory removal run (ADR-185); without it the default
// action ended this process and left both for the next start's sweep. stop gives a SECOND signal back its
// default action, so a conversion that will not end can still be interrupted.
func interruptContext() (ctx context.Context, stop func()) {
	ctx, stopNotify := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, func() {
		defer safe.Recover("restore signal default")
		stopNotify()
	})
	return ctx, stopNotify
}
