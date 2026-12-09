package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"nib/internal/exportdoc"
	"nib/internal/pdfops"
	"nib/internal/sign"
)

// exitRefused is the exit status of a document refusal (PLAN-pdf-maths D9, ADR-231): the document is one the command
// will not turn into an export a program can use — encrypted, a scan, unreadable, empty, or with `--strict` a formula
// that fell to its text. 1 stays usage and I/O, 2 a failed verification.
const exitRefused = 3

// refusalWords is what a person reads beside each cause token. The token is the contract; these are not.
var refusalWords = map[string]string{
	exportdoc.CauseEncrypted:    "the document is encrypted; remove its password first (nib decrypt)",
	exportdoc.CauseNoText:       "every page is a picture with no text (a scan); run OCR in Nib first",
	exportdoc.CauseUnreadGlyphs: "more of the document's characters cannot be read as text than can (a music or symbol font, or text with no character map), so the export would not hold the document",
	exportdoc.CauseEmpty:        "the document has no text or pictures to export",
	exportdoc.CauseTooManyPages: "the document has more pages than a presentation Nib writes",
	exportdoc.CauseTooLarge:     "the document's pictures are more than a presentation Nib writes",
	causeDegraded:               "some formulas were written as their text, not as pictures (--strict)",
}

// causeDegraded is `--strict`'s refusal: a formula a picture-carrying format asked a picture for was written as its text.
const causeDegraded = "degraded"

// cmdExport is `nib export`: the window's Document as…, headless, through the same one export (`exportdoc.Export`) and
// the same facts (`exportdoc.FactsOf`). Nothing is written on a refusal; `--json` prints the facts to stdout either way.
func cmdExport(args []string) int {
	fs := flag.NewFlagSet("nib export", flag.ContinueOnError)
	var format, out, title, author, coverPath string
	var asJSON, strict bool
	fs.StringVar(&format, "format", "", "the format to write: "+strings.Join(exportdoc.Names(), ", ")+" (required)")
	fs.StringVar(&out, "o", "", "the file to write, or - for stdout (required)")
	fs.StringVar(&out, "out", "", "the same as -o")
	fs.BoolVar(&asJSON, "json", false, "print what the export did not carry, as JSON, to stdout (not with -o -)")
	fs.StringVar(&title, "title", "", "the document's title in the export (default \"Document\"; never read from the PDF)")
	fs.StringVar(&author, "author", "", "the author's name in the export's metadata (md and txt have no place for it)")
	fs.StringVar(&coverPath, "cover", "", "a JPEG or PNG file to mark as the book's cover (epub only)")
	fs.BoolVar(&strict, "strict", false, "refuse (exit 3) when a formula fell to its text in a format that carries pictures")
	fs.Usage = usageFunc(fs, "nib export --format "+strings.Join(exportdoc.Names(), "|")+" IN -o OUT [--title T] [--author A] [--cover IMAGE] [--json] [--strict]",
		"Write a PDF as another format, read as the window's Document as… reads it (docs/cli-machine-readable.md). IN may be - (stdin). "+
			"A document refusal (encrypted, no-text, unread-glyphs, empty; degraded with --strict) exits 3 with its cause on stderr and writes nothing.")
	if code, ok := parse(fs, args); !ok {
		return code
	}
	if _, known := exportdoc.Formats[format]; !known {
		errf("--format must be one of %s", strings.Join(exportdoc.Names(), ", "))
		return 1
	}
	in, code := singleInput(fs, out)
	if code != 0 {
		return code
	}
	if out == "-" && asJSON {
		errf("--json cannot be used with -o -: stdout is the exported file")
		return 1
	}
	if out == "-" && stdoutIsTerminal() {
		errf("refusing to write the export to the terminal; redirect with > or a pipe, or pass -o FILE")
		return 1
	}
	if sameFile(in, out) {
		errf("-o names the input: the export is not a PDF and would replace the document")
		return 1
	}
	var cover []byte
	if coverPath != "" {
		if format != "epub" {
			errf("--cover: %v", exportdoc.ErrCoverFormat)
			return 1
		}
		b, err := os.ReadFile(coverPath)
		if err == nil && len(b) > exportdoc.MaxCoverBytes {
			err = exportdoc.ErrCover
		}
		if err == nil {
			_, err = exportdoc.CoverOf(b)
		}
		if err != nil {
			errf("--cover: %v", err)
			return 1
		}
		cover = b
	}
	pdf, err := readInput(in)
	if err != nil {
		errf("%v", err)
		return 1
	}
	ctx, stop := interruptContext()
	defer stop()
	res, err := exportdoc.Export(ctx, pdf, format, exportdoc.Options{Title: title, Author: author, Cover: cover})
	facts := exportdoc.FactsOf(res.Report, sign.HasSignatureBlob(pdf), 0)
	cause := ""
	switch {
	case errors.Is(err, pdfops.ErrEncrypted):
		cause = exportdoc.CauseEncrypted
	case errors.Is(err, exportdoc.ErrTooManySlides): // the route's 422s, so the same document refuses the same way here
		cause = exportdoc.CauseTooManyPages
	case errors.Is(err, exportdoc.ErrTooLarge):
		cause = exportdoc.CauseTooLarge
	case errors.Is(err, context.Canceled):
		errf("interrupted: nothing was written")
		return 1
	case err != nil:
		errf("%s: %v", inputName(in), err)
		return 1
	default:
		cause = exportdoc.Refused(res)
		// A formula left as prose past the carve-out's cap fell to its text as surely as one the crop door refused, in a
		// format that would have carried its picture.
		if cause == "" && strict && (facts.FormulasDegraded > 0 || facts.FormulasOverCap > 0 && exportdoc.Formats[format].Pictures) {
			cause = causeDegraded
		}
	}
	if cause != "" {
		// The facts go out on a refusal too (`source` is "" when nothing was read: an encrypted document). The token
		// alone first on stderr, so a program reads it without parsing the sentence after it.
		if asJSON && printJSON(facts) != nil {
			return 1
		}
		errf("export refused: %s: %s", cause, refusalWords[cause])
		return exitRefused
	}
	if err := writeOutput(out, res.Body); err != nil {
		errf("%v", err)
		return 1
	}
	// Only once the file is written: a report on stdout then describes a file that exists.
	if asJSON {
		if err := printJSON(facts); err != nil {
			errf("%v", err)
			return 1
		}
	} else {
		if line := factsLine(facts); line != "" {
			fmt.Fprintln(os.Stderr, "nib: export: "+line)
		}
	}
	return 0
}

// printJSON writes v as one line of JSON to stdout.
func printJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Println(string(b))
	return err
}

// factsLine is the facts' nonzero counts as `key N` pairs, in the JSON's own key order — the same words a program reads
// from `--json`, for a person.
func factsLine(f exportdoc.Facts) string {
	b, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if _, err := dec.Token(); err != nil { // the opening brace
		return ""
	}
	var parts []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return ""
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return ""
		}
		key, val := k.(string), string(v)
		if key == "v" || key == "source" || val == "0" || val == "false" || val == "[]" {
			continue
		}
		parts = append(parts, key+" "+val)
	}
	return strings.Join(parts, ", ")
}
