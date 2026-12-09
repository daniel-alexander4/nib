# ADR-231 — an export is one package that both callers share, and it says what it did with every formula

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-193 (Document as… through one route, its facts in `X-Nib-Export`), ADR-225 (`version --json` lists
`capabilities`; `--json` beside a stdout stream is refused), ADR-229 (a formula is a kind in the model), ADR-230 (one crop
door, counted causes), ADR-009 (one door), ADR-218 (Helper Programs is a Settings page; `goHelper`).
**Context:** `PLAN-pdf-maths.md` P02.S03, D9 with its four pins, D6's "the user is told" pin, D7's one-count and
pictures-only-when-wanted pins, L3; grill `memory/grills/2026-12-08-p02s03-counted-said-headless.md`. After P02.S02b every
formula was counted on `Report.Formulas`, but the counts reached neither `X-Nib-Export`, the window nor a command line —
there was no `nib export`. The format table, the facts and their projection were unexported in `internal/server`, so a
command line would have needed a second copy of each. The presentation summed the reader's per-page counts by hand
beside `read.Read`'s, and two string matches classified "this document is encrypted".

**Decision.**

1. **One package, `internal/exportdoc`.** `Formats` (the table: content type, writer, `Slides`, `Pictures`), `Title`,
   `Export(ctx, pdf, format, title) (Result, error)`, `Slides`, `Facts`/`FactsOf` and `Refused`. The route
   (`internal/server/exportdoc.go`, `handleExportDocument`) and `nib export` (`internal/cli/export.go`) both call
   `Export` and `FactsOf`; neither reads, writes or projects for itself. It imports neither caller and not `sign`
   (whether the file was signed is the caller's argument). `pptxexport`'s one importer is now `exportdoc`, and the
   presentation's two caps are re-named there (`ErrTooManySlides`, `ErrTooLarge`) so the route does not import the writer.
2. **The facts carry D6's table flat.** One integer key per outcome and alt-only cause (`formulasMathml`,
   `formulasPicture`, `formulasNotAsked`, `formulasNoTool` … `formulasNoRegion`, `formulasUnknown`) and
   `formulasDegraded` = every alt-only formula but `not-asked` (`docmodel.FormulaOutcomes.Degraded`: md and txt ask for
   no pictures, so their text is the format, not a loss). `"v"` stays 1: the keys are additions. Three guards: the key
   count is written OUTSIDE the struct (`pinnedFactsKeys`, 34 — Y3's pin); no non-test file builds a `Facts` or assigns
   a formula key of one outside `FactsOf` (`TestFactsAreBuiltByFactsOfAlone`); every key but `source` is read as
   `f.<key>` inside web/app.js's `exportReport` (`TestTheWindowWordsEveryKey`).
3. **One page → Report helper.** `read.CountPage` sums a page's visibility counts, unstyled lines, no-text page,
   skipped pictures, dropped links and the page itself (`Report.Pages`, new); `read.Read` and `exportdoc.Slides` both
   call it and nothing else does (`TestThePageHelperHasItsTwoCallers`). `TestEveryReportFieldIsCountedOrNamed` fails a
   Report field that neither `CountPage` nor `Slides` writes and that is not named with why the presentation has no such
   fact — and fails `Slides` ADDING to a field the helper sums (a hand sum beside the helper).
4. **One encryption door.** `pdfops.ErrEncrypted` wraps pdfcpu's own refusal (both stay in the chain); `encrypted`
   (`internal/pdfops/encrypted.go`) is the ONE classifier, by pdfcpu's three sentinels and never by an error's words
   (`ErrUnsupportedEncryptionFeature` included: pdfcpu raises it READING an /Encrypt dictionary it cannot open);
   `ExportRead` asks it. Two older callers keep their own answers, written in the same file: `Encrypt`'s "already
   protected" is `alreadyProtected` (pdfcpu's `ErrEncrypted` alone, the only one its ENCRYPT command returns, so the
   write-side `ErrUnsupportedEncryptionFeature` is never worded "already protected"), and `PreparePDFA`'s blocker is
   `encryptionBlocker`, the word match it had before this ADR, kept on purpose: a malformed /Encrypt dictionary
   (`ErrMalformedEncryption`) is still the PDF/A "this document is encrypted" blocker, while the export calls the same
   file `unreadable` (`TestAnEncryptedDocumentIsSaidAsOne` pins both). `TestEncryptionIsRecognisedThroughOneDoor` fails
   any other classifier; `RemovePassword` (it asks whether a password the user TYPED was wrong) and `encryptionBlocker`
   are its named exemptions. The route keeps its one read-failure cause (`unreadable`) for it.
5. **The refusals.** `Refused(Result)`: `unread-glyphs` — nothing to write and `UnreadGlyphs > 0`; `no-text` — every
   page is one of the reader's scanned pages (`len(ScannedPages) == Pages`: no glyph AND its picture carried) and
   nothing was written as text; `empty` — nothing to write for any other reason, a blank page or a drawing alone
   included (a page with no glyph and no picture is no scan, and `no-text` would send it to OCR). The
   route answers `unread-glyphs` (422) in place of `empty` when that is the reason, and still writes a scan's pages as
   pictures (D20); only the command line refuses `no-text`. A flowing export with no blocks is `Empty` before any writer
   runs (every flowing writer already wrote nothing for an empty model, so this changes no answer; it decides emptiness
   once, in the read).
6. **`nib export --format F IN -o OUT [--json] [--strict]`.** Exit **3** is a document refusal (unused by any verb
   before), with `export refused: TOKEN: words` on stderr — `encrypted`, `no-text`, `unread-glyphs`, `empty`, and with
   `--strict` `degraded` — and nothing written; `--json` prints the facts on a refusal, and on success only once the file is written (a failed
   write prints none); `source` is `""` where nothing was read (an encrypted document). A degraded export
   without `--strict` is written and exits 0. `--json` with `-o -` is refused (ADR-225's pattern), so is a terminal as
   stdout, and so is `-o` naming the input (the export is not a PDF). `writeOutput`'s terminal refusal names no format.
   `export` is a stateless verb (no pdfcpu font is drawn): `TestNoVerbWritesThePdfcpuConfiguration` runs it on a
   formula-free form and on the TeX fixture with pdftocairo on PATH, and both leave the three directories empty (the
   crop door's `nib-<uid>` root aside). Capability `export-formula-pictures` joins `version --json`.
7. **The window reads each format's own facts.** md's facts are md's and txt's (neither asks for pictures). A picture
   format's note, before its read, says md's facts without the formula keys and — when `/api/status` says pdftocairo is
   not found — that every formula md found will be written as text (`no-tool`, the crop door's answer with no tool),
   with an *Open Helper Programs* link through `goHelper('pdftocairo')` that closes the dialog first. Once the format is
   made, its note (redrawn by `saveAsBytes` from the made entry, so a write refused afterwards leaves the dialog
   saying it) and the toast after Save are its OWN response's. A count of one is worded in the singular ("it", "a
   picture"). Which rows carry pictures is the table's
   (`TestTheWindowKnowsWhichFormatsCarryPictures`). A read still running after `EXPORT_STILL_MS` (3 s) says so once in
   the dialog's polite status line; closing the dialog aborts the request (`saveAsAbort`, `press.signal`), and the
   server stops reading with its request.

**Consequences.** A second caller of the export (a batch, a watch action) gets the same table, refusals and facts by
calling `Export`. A key added to `Facts` must move the pin, be worded in `exportReport` and be named in
docs/cli-machine-readable.md (`TestTheMachineReadableDocNamesEveryExportKey`).

**Declared.** Several `nib export` processes at once are bounded by no shared gate on the outside tools they start (the
gate is per process). The route's encrypted cause stays `unreadable`. The window's "still working" line is said for a
document export only, not for the other Save-dialog makers. The presentation's emptiness test is unchanged: a slide's
formulas sit in its paragraphs and table cells, which it already counts.
