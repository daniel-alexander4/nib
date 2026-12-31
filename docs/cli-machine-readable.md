# Calling nib from a program

For a program that runs `nib` as a child process (RelaxTax is the first). The contract is **ADR-183**; the shapes below are locked by
`internal/cli/machinereadable_test.go`, which also fails if a key named here is missing from this file. Read `nib version --json`
first: `api` is an integer that is raised only for an **incompatible** change to anything on this page (a rename, a removal, a changed
meaning, a new exit code for an old condition) and never for an addition, so a program may pin it and ignore keys it does not know.

## Calling it safely

- Set **`NIB_HEADLESS=1`**. Any first argument that is not a command is then `unknown command` (exit 1), and no argument is a usage
  error; the desktop app, its server and its browser are never started. `version` and `help` still answer.
- No command writes pdfcpu's configuration directory (`$XDG_CONFIG_HOME/pdfcpu`, or `~/.config/pdfcpu`). `fields`, `text`, `search`, `info`, `export-xfdf`, `merge`, `split`, `flatten` and `images --out-dir -` touch no disk at all (`images` into a folder writes only its pictures there), and so does `fill` or `author` on ASCII values. `export` writes only its `-o` file, except that a document with formulas, in a format that carries pictures, has them drawn by pdftocairo in a scratch directory under the temporary directory (`nib-<uid>/…`), removed when the command ends. A command that draws text (`stamp`, `pagenum`, `contents`, `import`/`office`, …) or a fill/author with non-ASCII values works in a scratch directory of its own under the temporary directory (`nib-pdfcpu-*`: pdfcpu's configuration and nib's public fonts, never a document or a value) and removes it when it ends; only a killed process leaves one.
- No refusal repeats a value you supplied to a form field. A field's name, a path and the options the form offers may appear in a message.
- A command that produces a PDF writes it to `-o FILE` (staged in a `.nib-*.tmp` beside FILE until it is renamed into place) or, with
  `-o -`, to stdout, where nothing is staged. `IN` and `fill --data` accept `-` for stdin (not both at once).
- `fill IN --data - --format json|xfdf -o -` is the call that touches no file: `cat answers.json | nib fill form.pdf --data - --format json -o -`.
  The JSON is pdfcpu's shape — `{"forms":[{"textfield":[{"name":"<full path>","value":"…"}]}]}`; a field two parents share a leaf name
  with is addressed by its full path.
- `nib fill … --out-dir DIR` and `nib split … --out-dir DIR` replace files that are already there (exit 0) unless `--no-clobber` is given: then a name that already exists is exit 1, nothing is written, and no new file is written beside the refused ones.
- `nib merge IN… -o OUT --bookmark-per-file` gives the result one top-level bookmark per input — titled from the file name without its extension (`stdin` for `-`; a repeat becomes `name (2)`) and pointing at that input's first page — with the input's own outline nested beneath it. It replaces the result's outline; without the flag a merge's outline is what it always was.
- `nib author IN --fields F.json -o OUT` adds fillable fields, and `nib stamp IN --stamps F.json -o OUT` stamps many text lines and pictures in one call (both below).
- `nib office IN -o OUT` (also `nib import`) fills Markdown templates and chooses the page (below). `.txt` and `.csv` convert natively (no LibreOffice): a CSV past 24 columns, 10,000 rows or a text past 40,000 lines is refused by name (ADR-188).
- `nib flatten IN -o OUT` is the call that turns a filled form into a plain page (below).
- A filled form has no `/XFA`. nib does not add or remove `/NeedAppearances`; the 2025 Form 1040 has none.

## Exit codes

`0` success. `1` every usage, input or I/O error. `2` a verification that fails: `verify` (a signature is invalid or absent) and `ua`
(a clause fails or could not be checked); `timestamp --verify` also answers 2 for a proof that is still pending; `discover` and
`rendezvous` use 2 for a usage error because 1 is their verdict; `objects` and `tag` use 2 for a request no document could take — a
missing or contradictory flag, or a request file that is malformed — and 1 for one THIS document refuses (a stale address, a
signed document), so a program knows whether to fix its request or to read the document again. With several inputs
(`verify`, `timestamp --verify`) the highest code wins. `3` a document `export` refuses, with a cause token on stderr (below).
Messages go to stderr and are for people: parse the exit code, not the text — `export`'s cause token is the one exception, and is stable.

## `nib version --json`

`{"version": "2.19.0", "api": 1, "commands": ["attachments", …], "capabilities": ["images-stdout"]}` — `commands` is every verb the binary
has, sorted; `capabilities` is every behaviour a program may need to ask about before calling, sorted (ADR-225). A capability is a string
and a new one is an addition. The ones there are:

- `images-stdout` — `nib images IN --out-dir -` writes the pictures to stdout as the stream below. A nib without the key has neither.
- `export-formula-pictures` — `nib export` writes each formula of a TeX-made PDF as a picture in `docx`, `odt`, `pptx`, `html` and
  `epub` (when pdftocairo is found; in `html` and `epub` it is drawn as shapes in the text's own colour where the page allows, and counted as a picture either way), and counts every formula in its `--json` facts. A nib without the key has no `export` formula keys.
- `export-title-author` — `nib export` takes `--title` and `--author`. A nib without the key titles every export "Document" and names no author.
- `export-cover` — `nib export --format epub` takes `--cover IMAGE` and marks that picture as the book's cover.
- `sign-vault` — `nib sign IN -o OUT --vault` certifies with the vault's own identity, as Finalize does, and prints
  `signed with key <hex>` on stderr in the form `nib verify` names a signer. A nib without the key has no `--vault`.

## `nib export --format FORMAT IN -o OUT [--title T] [--author A] [--cover IMAGE] [--json] [--strict]`

Writes `IN` (`-` for stdin) as `FORMAT` — `md`, `html`, `txt`, `docx`, `odt`, `epub` or `pptx` — through the same read and writers as the
window's *Document as…* (ADR-231). `-o -` writes the file to stdout (refused onto a terminal, and refused with `--json`: stdout is the
file); `-o` naming `IN` itself is refused (the export is not a PDF). Nothing is written on a refusal.

`--title` is the document's title in the export (one line, at most 200 characters; without it the title is `Document`, and it is never
read from the PDF or its file name). `--author` is the author's name in the package's metadata: `dc:creator` in `epub`, `docx` and `pptx`,
`meta:initial-creator` in `odt`, `<meta name="author">` in `html`; `md` and `txt` have no place for it. `--cover` names a JPEG or PNG
(at most 16 MiB and 40 megapixels; only its header is decoded and its bytes are carried as given) that becomes the EPUB's `cover-image`;
with any other format, or a file that is not such a picture, it is a usage error (exit `1`).

`--json` prints one line of JSON to stdout — the same facts the window reads from `X-Nib-Export` — on a refusal, and on success once the
file is written (a write that fails prints none).
Integers, booleans and page lists only, never a word of the document. Keys: `v` (1; additive keys keep it), `source` (`tree`, `proposal`
or `mixed`; `""` when nothing was read, as for an encrypted document), `droppedLinks`, `placeholderImages`, `flaggedPages` (array of `{page, cause}`), `scannedPages` (array of page numbers),
`coveredText`, `hiddenText`, `offPage`, `unreadGlyphs`, `artifactText`, `tablesAsText`, `bidiControls`, `signed`, `unappliedRedactions`
(always 0 here), `truncated` (a list above was cut at 1,024), and one count per formula outcome: `formulasMathml`, `formulasPicture`,
`formulasNotAsked` (`md` and `txt` carry a formula as its text by design), and the causes a formula was written as its text in a format that
carries pictures — `formulasNoTool` (pdftocairo not found), `formulasToolFailed`, `formulasOverMemory`, `formulasTooLarge`,
`formulasOverBudget`, `formulasOverPixels`, `formulasToolStopped`, `formulasOverExportBudget`, `formulasUnconsumedGlyph`,
`formulasAmbiguous`, `formulasUnsupportedConstruct`, `formulasOverBound`, `formulasNoRegion`, `formulasUnknown` — and `formulasDegraded`,
the sum of those causes (every formula written as text except `formulasNotAsked`). Four are the read's own and the same for every format:
`formulasOverCap` (formulas left as ordinary text because their page holds more than Nib reads on one page), `formulaRulesUnmatched`
(drawn lines not checked for being part of a formula once the page's budget was spent), `formulasVectorMaths` (formulas the PDF
draws as shapes inside a line of text, with no text to read; each is also counted by the outcome its format gave it) and
`formulaShapePagesUnchecked` (pages where maths drawn as shapes was not looked for, the page holding more than Nib reads). Without `--json` the nonzero counts go to stderr.

A **refusal** exits `3`, writes nothing, and puts `export refused: TOKEN: words` on stderr. The tokens are stable:

- `encrypted` — the document is password-protected (`nib decrypt` first);
- `no-text` — every page is a scan (a picture and no text): the window still exports its pages as pictures, a program gets a refusal;
- `unread-glyphs` — more of the document's characters cannot be read as text than can (sheet music, a symbol font with no text behind
  it), or there is nothing to write and some cannot: what would be written is not the document. The window still writes such a
  document and says how many characters it could not read;
- `empty` — there is nothing to write for another reason (blank pages, a drawing with no text, text covered, hidden or off the page);
- `too-many-pages`, `too-large` — `pptx` only: more pages, or more picture bytes, than a presentation Nib writes holds;
- `degraded` — only with `--strict`: some formula was written as its text in a format that carries pictures (`formulasDegraded` > 0, or
  `formulasOverCap` > 0: formulas left as text on a page holding more than Nib reads).

Without `--strict` a degraded export is written and exits `0`; read `formulasDegraded` to tell. Several `nib export` processes at once are
not bounded by any shared limit on the outside tools they start (each process has its own).

## `nib fields IN --json`

A JSON array, one object per form field, in the document's order (`[]`, never `null`, when there are none). Keys: `name` (the full dotted path), `type` (`text`, `checkbox`, `radio`,
`pushbutton`, `combobox`, `listbox`, `signature` or `unknown`), `fillable` (bool), `flags` (the PDF `/Ff` integer), `onPage` (bool: some page draws it),
`widgets` (array of `{page, rect}`), and, only when the form has them, `tooltip` and `label`. `rect` is `[llx, lly, urx, ury]` in the page's own
user space — points, origin bottom-left, `/Rotate` not applied — which is **not** the origin `text` uses.

## `nib text IN --json`

A JSON array, one object per page: `page` (from 1), `width`, `height` (points, the page as shown), `runs`, and, only when set, `noText` and
`unread`. Each run: `text`, `rect` = `[left, top, right, bottom]` in points on the page as shown with the **origin at the top left**, `size`,
and `hidden` (true for an OCR layer) only when true. Runs are in the order the page draws them, not reading order. A run's `text` has a
space wherever a gap inside its show operator is wide enough to part two words (as TeX writes word spaces), though no glyph draws one.

## `nib info IN --json`

A JSON array, one object per page: `page`, `width`, `height`, `rotate`, `mediaBox`, `cropBox` (each box `[llx, lly, urx, ury]`).

## `nib images IN --out-dir DIR|- [--json]`

Writes each embedded picture of `IN` (`-` for stdin) into `DIR` (created `0700` if missing, files `0600`, never overwriting: a name that
already exists is exit 1 and nothing is written) as `page-NNN-img-NN.EXT`. A JPEG stream comes out as the **same JPEG** (`.jpg`, byte for
byte); any other picture is decoded and re-encoded as `.png` (or `.tif`), with the same pixels — a palette (`/Indexed`) picture at
1, 2, 4 or 8 bits included, and one whose samples are `ASCIIHexDecode` or `ASCII85Decode` text (Pillow's PDF writer). **JPEG 2000 and
JBIG2 are not decoded:** each is written as the stream's own bytes, `.jpx` and `.jbig2` — a `.jbig2` is the embedded segments without the
file header or any `/JBIG2Globals`, so it is not a file a JBIG2 decoder opens on its own. `--json` prints an array, one object per
picture, in page order: `page` and `index` (from 1; the picture's place among that page's, by ascending object number — a fixed order, not the order they are drawn in), `width`, `height` (pixels; for `.jpx` and `.jbig2`, the stream dictionary's), `filter` (the
stream's own filter pipeline in the PDF, space-separated, e.g. `FlateDecode` or `DCTDecode`), `bytes` (the file's length) and `file`
(its name in `DIR`). A picture drawn on several pages is listed once, on the first. A document with none prints `[]` and creates no folder.

### `nib images IN --out-dir -`

Writes the same pictures, byte for byte and in the same order, to **stdout** as one stream, and nothing to disk (`IN` is read whole from
the path or stdin). Version 1 of the stream is:

    {"stream":"nib-images","version":1,"count":N}\n
    then, N times: {"page":P,"index":I,"width":W,"height":H,"filter":"F","format":"EXT","bytes":L}\n and exactly L bytes
    then end of file

Each header is one line of JSON (no newline inside it). The first line's `stream` is always `nib-images` and its `version` is raised only for a change a version-1 reader would misread. A picture's keys are `--json`'s row with `file` replaced by `format`, the extension
its file would have had (`png`, `jpg`, `tif`, `jpx`, `jbig2`). Read the first line, then exactly `count` pictures; a stream that ends sooner
was cut short. A document with no pictures is the first line with `count` 0. Every picture is extracted before the first byte is written,
so a refusal is exit 1 with the cause on stderr and **nothing** on stdout; a write that fails (the reader went away) is exit 1. `--json`
with `--out-dir -` is refused, and so is a terminal as stdout (any character device, `/dev/null` included, as for `-o -`). Before v2.61.0 `--out-dir -` made a folder named `-`.

## `nib flatten IN -o OUT [--drop-signature] [--json]`

Draws every form widget's appearance into its page as vector content and removes the widgets, the fields and the AcroForm. The page's
own content is untouched, so its text layer stays, and a filled value is text that `nib text` finds. `IN` may be `-`; `-o -` writes the
PDF to stdout. The counts go to **stderr** — a line of words, or with `--json` `{"flattened","blank","hidden"}` — because stdout may be the
PDF: `flattened` widgets whose appearance is now page content, `blank` widgets with no value and no appearance (nothing was drawn and nothing
lost), `hidden` widgets a reader does not show (removed, not drawn). Counts only, never a value.

Refused, exit 1, nothing written: a widget that holds a **value but no appearance** (a viewer that regenerates appearances would show it; a
flattened page would not) — the message names the fields, never the value, and the remedy is to fill the form with `nib fill` first, which
writes the appearance; a **signed** document (flattening changes the bytes a signature covers) unless `--drop-signature` takes the signature
away; and a document with no form fields. A PDF/UA identification is dropped (ADR-032), and a tagged document keeps its tree with the
widgets' references and their now-empty Form elements removed. The drawn content is an artifact: a screen reader does not announce a
flattened value, so flatten what is printed, not what is read.

## `nib author IN --fields F.json -o OUT`

Adds real fillable fields to the pages of `IN` (`-` for stdin unless `--fields` is `-`; `-o -` for stdout), through the window's own door
(`AuthorTaggedForm`): a tagged form where the document allows it, and an untagged one when it does not — a radio group cannot be tagged by
that door, so a form with one is untagged. The stderr summary says which: `added N field(s), M with a default value; the form is tagged|untagged`.

`F.json` is an array. Each entry: `page` (from 1), `rect` `[x0,y0,x1,y1]` in points from the page's **lower left**, `kind` (`text`, `check`,
`dropdown` or `radio`), `name` (the field's identifier, the `fullName` you fill by), `options` (a dropdown needs 1 or more, a radio group 2 or
more), optional `label` (the accessible name), optional `orientation` (`vert` stacks a radio group down), and optional `value`, the default
a template carries: a string for text, a dropdown or radio option, `true`/`false` for a check box. A `value` that is not one of the options,
a non-boolean check box value, or a value with no `name` is exit 1 naming the field (`"status"`), never the value. Values are written
by the same fill as `nib fill`, so a character the field's face cannot draw is that fill's limit.

## `nib stamp IN --stamps F.json -o OUT [--json]`

Many stamps in one call, over the window's overlay-field and image stampers. `F.json` (a file, or `-` for stdin) is an array; each entry has
`page` (from 1), `rect` `[x0,y0,x1,y1]` in points from the page's **lower left** (x1 > x0, y1 > y0), and exactly one of `text` (with optional
`font` — a Base-14 name such as `Helvetica-Bold` or `Courier`, drawn in nib's embedded look-alike — `size` in points and `color` `#RRGGBB`) and
`image` (the path of a PNG or JPEG, fitted inside the rectangle). Text is fitted to its rectangle: shrunk to a floor, then wrapped where the
box has the height, and otherwise left to overrun. The summary on stderr — words, or with `--json` `{"text","images","shrunk","wrapped","overran"}` —
counts the text lines and pictures stamped and how the text fitted; it never repeats the text. `--stamps` replaces `--text`, `--watermark`,
`--image`, `--pages` and `-w`. A page out of range, a bad rectangle, an entry with both or neither of text and image, or an unreadable image
is exit 1 naming the entry's number (`stamp 3`), and nothing is written.

## `nib office IN -o OUT` (also `nib import`) — Markdown templates and the page

Converts a document to PDF: Markdown natively, Office formats through LibreOffice. `nib import` is the same command under the name
`PLAN-import-export.md` D15 gives it. `IN` may be `-` with `--type md` (a name with no extension has no type), and `-o -` writes the PDF to
stdout. The options below are **Markdown only**; on a document LibreOffice converts they are exit 1 (`apply to Markdown only`).

- `--set KEY=VALUE` (repeatable) and `--set-file F.json` (a JSON object of string values; `-` reads it from stdin; `--set` overrides it) turn
  placeholder substitution **on**: `{{key}}` in the text, in headings, emphasis, list items, link text and code spans is replaced by the value,
  as **text** — a `*`, `_`, `[` or `#` in a value is a character, not Markdown, because it is put in after the document is parsed. A key is letters,
  digits, `_`, `.` or `-`, with optional spaces inside the braces (`{{ name }}`). `{{=key}}` prints the literal `{{key}}`. Fenced and indented
  code blocks are literal. Without `--set` or `--set-file` braces are left alone, as they always were.
- A template that uses a key with no value is exit 1 naming the key — `the template uses {{ref}} and no value was given for "ref"` — and never a
  value; so is braces that look like a placeholder and are not (`{{ two words }}`, `{{first\_name}}`) and a placeholder that formatting breaks in two
  (`{{na*me*}}`). Nothing is written. Limits: a `--set-file` of 1 MiB, 10,000 keys, a value of 64 KiB.
- `--page-size letter|a4|legal` (portrait; default letter) and `--margin POINTS` (all four sides; default 72, one inch) choose the page; a margin that
  leaves under 144 points of page to write on is refused.
- **GFM tables** (`| a | b |` with a `|---|---|` row) are laid out as a grid: columns sized to their text and wrapped to fit the page, a rule round every cell, the header row bold, the alignment row (`:--`, `:-:`, `--:`) honoured. Every cell is tagged — `Table` > `TR` > `TH` (Scope Column) / `TD` — an empty cell is still a cell, and a row never splits across pages (a table that does not fit continues on the next page with its header row repeated, drawn as an artifact inside the same `Table`; with `--image-dir`, a picture in a cell is set under the cell's text and is a Figure inside that cell). Refused, exit 1: more than 24 columns, more than 5,000 rows, or a row taller than a page.
- **Local images** — `--image-dir DIR` turns them on: `![alt](logo.png)` embeds a PNG or JPEG read from `DIR`, placed after its paragraph, scaled **down** to the page width (and to most of a page's height) with its aspect kept, at 96 dpi. A picture with alt text is tagged as a `Figure` carrying it (`{{key}}` works in the alt text); one with empty alt text is decoration and an artifact. Without `--image-dir` images are skipped, as they always were. A source is refused, exit 1 naming it, unless it is a **relative path that stays under `DIR`**: a URL, a `data:` or `file:` reference, an absolute path, `..`, a link that leaves the folder, a file that is not a PNG or JPEG, one over 32 MiB or 100 megapixels, and a document naming more than 100 pictures. Images inside a table cell are not placed.
- Not here yet, pinned on `PLAN-import-export.md` P01.S03: placeholders in DOCX or ODT.
