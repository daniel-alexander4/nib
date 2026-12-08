# ADR-229 — a formula is a kind in the model, its text is the span's, and every writer names it

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-193 (Document as… writes from the model through one route; `docmodel.Clean` is the one text door and
each syntax has one escape door), ADR-228 (the carve-out that finds the formulas), ADR-009, ADR-038 (a reader keys text
by the stream).
**Context:** `PLAN-pdf-maths.md` P02.S01, D7 and D8 with grill pins A1 and A3, D12's EPUBCheck pin. ADR-228 gives each
formula one synthetic run; the model had no way to say a block or a span was a formula, so a display became an ordinary
paragraph and an unknown kind silently became a paragraph in every writer. Until P02.S02b (pictures) and P04 (MathML)
every formula takes the floor: its linear text.

**Decision.**

1. **A display formula is a `Formula` block of one span; an inline formula is a span with `Math`.**
   `docmodel.Formula` (`internal/docmodel/docmodel.go:19`); `AllKinds` (`:24`) lists every kind and is held to the const
   block by `go/ast` (`TestAllKindsIsTheConstBlock`).
2. **The text is the span's (A1).** The linear text is `Span.Text`; `Math` (`docmodel.go:47`) holds only `Outcome` and
   `Cause` from D6's one table (`:54-73`), and the picture and the MathML tree join it later. One string, so the `wtest`
   word oracle and every writer's escape door already cover a formula. A writer marks a span as a formula by
   `Math != nil` (`html.go:104`, `docx.go:178`, `odt.go:155`) and reads no other field of it: before P02.S02b there is
   one outcome, and its text is the span's whatever the outcome. The writer that first carries a picture or MathML
   branches on `Outcome`, never on which of those fields happen to be set. Until P02.S02b every formula is `alt-only`
   with cause `not-asked`; `read.Options.Pictures`
   (`read/read.go:25`) is how a format says it wants pictures (false for md and txt).
3. **The proposal path.** A paragraph whose role is `Formula` becomes a `Formula` block (`read.go:163`); a span from a
   carved run carries `Math` (`spansOf`). A page whose `ExportPage.Formulas.Unreadable` is non-zero is flagged unread
   (`readWithUnreadGlyphs`, `read.go:614`): the carve-out subtracts a region's glyphs from `UnreadGlyphs`, and a page of
   unreadable formulas must not lose its flag for it.
4. **The tree path (A3).** `treeBlocksWithFormulas` (`read/tree.go:35`): a `Formula` element is no longer a paragraph;
   at block level it is a `Formula` block, inside a heading, paragraph, list item or cell a `Math` span cut out of the
   parent's text **at the place the structure view says its glyphs stand** — `pdfops.ReadStructureJoined`
   (`structview.go:489`) answers, beside the tree, where each element's text begins in its parent's, recorded by the join
   itself (`treeText.join` returns it, `:233`), and `offsetIn` (`tree.go:80`) sums it up to the cutting ancestor. Never a
   search for the glyphs: a one-letter formula is found inside the first word holding its letter ("Co|n|sider", wave B
   R1). A list item's nested lists come out by the same places, not by searching for their text. The formula's own
   leading and trailing white space is the prose's. Kept off `StructureElement`, which is the tree route's wire shape.
   `withFormulas` (`read.go:408`) gives each its text in this order: `/Alt`, else the page region under its `Place`,
   else `pdfops.FormulaUnreadable` — **never `/ActualText`**, which TeX Live 2023's tagging fills with "LaTeX formula
   starts … ends" around the source. Regions are given out **over the whole page by descending overlap**, each region
   and each formula once, and a formula with an `/Alt` takes part, so it holds the region it stands over (taken formula
   by formula, a line-broken formula's union `Place` robbed its neighbour, wave B R4). A tree formula left with the fixed
   words is counted, and the page is flagged unread as a page of unreadable regions is (`read.go:86`). A formula that
   draws no glyphs is kept only where a region stands under its `Place`, and otherwise left out — its `/Alt` is never
   written as a formula the page does not draw (R5). `takesTree` (`read.go:324`) is the ONE test that a page takes its
   tree, read by `Read` and the fidelity instrument: `sameWords` (`:328`) compares `proseWords` (`:274`) — formulas left
   out on both sides — so a tree is taken when its prose agrees, and a tree that calls a word the page reads as prose a
   formula disagrees and is refused; `words` stays every written word, because the fidelity instrument counts what is
   written through it.
5. **The structure view's text is joined as the page reading joins it.** The tree could not agree with the page while
   `structview.go` concatenated runs and kids with nothing between (pdfTeX draws no space at a line end).
   `joinRuns`' two tests are lifted into doors in `grouping.go` — `onBaselineOf` (`:818`) and `spaceBefore` (`:825`) —
   and `treeText` (`:852`) joins runs within a stream key, and an element's MCIDs and kids, through them: on the line a
   space where `separatesWords` says so, off it one space, never beside an existing one, and a page change is a line
   change. The gap is `wordGap` (`:834`): from the line's right edge, or — where the next piece lies wholly left of
   where the line begins — from that piece's right edge to the line's start, because the tree joins in CONTENT order:
   right-to-left words drawn one by one and a `/K` listing kids against their places run leftward, and the two
   readings then hold the same words in different orders (a `ReversedChars` run keeps its characters as set, as the
   page's lines do). `joinRuns` meets runs left to right, so the leftward case never arises for it. A turned or vertical
   run is joined with NOTHING, as before this change: both readings measure it along a baseline it does not advance on,
   and a word drawn in two show operators must stay one word. `TestTheTreeAndThePageReadingPartTheSameWords` puts the
   same runs through both and requires the same words. ADR-038's per-stream keys are unchanged; only the join between
   pieces moved. The tag panel's text (`/api/tags`, `nib tag tree`) gains the same spaces. The joined text is held
   only until the parent has read it, so the view keeps each element's text once.
6. **What each writer carries** (D8, before pictures): html an inline `<span class="formula">` and a display
   `<p class="formula">`, through `esc` (`docwrite/html/html.go:25,105,184`), centred by `FormulaStyle` (`:23`), which
   the e-book's style sheet carries too; epub through `html.XHTML`; docx a character style `InlineFormula` and a
   centred paragraph style `Formula` (`docx.go:183,244,417-418`) — a linked formula keeps `InlineFormula` (one run has
   one style) and the Hyperlink style's colour and underline as direct formatting (`hyperlinkLook`, `:207`); odt the
   text style `Inline_20_Formula` and the paragraph style `Formula`, `FormulaR` for a right-to-left block
   (`odt.go:157,235,369,398-399`); md and txt the text through their own escape (`markdown.go:343`, `text.go:79`); pptx writes the display formula's paragraph as it writes every
   paragraph (it is in `ExportPage.Paragraphs`), so D8's feared pptx loss does not arise. Every writer names every kind
   in a `case`, `Paragraph` included: `TestEveryWriterNamesEveryKind` (`internal/server/exportformula_test.go:35`)
   enumerates the writers from `exportFormats`, follows epub's delegation to html, and pins 6 flowing + 1 slide writer
   and 6 kinds outside the census. `wtest.Hostile` carries an inline and a display formula with markup-shaped text.
7. **EPUBCheck through one spelling.** `wtest.FindEpubCheck` (`docwrite/wtest/wtest.go:290`): `java -jar
   $NIB_EPUBCHECK_JAR`, else `epubcheck` on PATH, else NOT RUN by name; the version read from `--version` (once per
   environment), the counts from the LAST summary line standing alone on its line, a timeout a failure. The validator
   runs in a process group of its own, killed whole at the deadline, with its pipes closed 5 s after (a wrapper that
   starts java must not outlive its timeout); java writes no `hsperfdata` and keeps its temporary files in the caller's
   directory; its output is kept to its first and last 256 KiB. `wtest.EpubCheck` (`:456`) runs as the caller's
   subtest `epubcheck`, so a missing validator SKIPS that subtest and the caller's own checks still read PASS. The writers' tests (120 s) and the corpus EPUBs (`TestMathCorpusEpubs`,
   60 s, 14× the slowest measured) both call it; a NOT RUN in the corpus is a non-zero exit, never a pass.

**Measured (2026-12-08).** `unicode.pdf` → model (7 inline, 1 display) → all seven formats, each inline formula between
its neighbour words on one line (`TestTheTeXFixturesFormulasReachEveryFormat`); its EPUB and Hostile's: EPUBCheck 5.4.0
RUN, 0 errors. The four corpus EPUBs: RUN, 0 fatals, 0 errors, 0 warnings each, 4.2–4.3 s; 503 `class="formula"` in
2506.05492's. `tagged.pdf` (TL 2023, `\DocumentMetadata{testphase={phase-III,math}}`): proposal with a tree-incomplete
flag → **tree, no flag**, 7 blocks, 1 `Formula` block + 7 inline `Math` spans, alts from the page regions. Export
fidelity on the 196-document list: tree-read documents 14 → 21, mixed 6 → 4, completeness 0.9925 and UNEXPLAINEDLOSS 0
unchanged; on its 28 tagged documents 343 of 3,171 elements' panel text changed, every change spaces inserted only.
After wave B (formulas cut at their places, regions by overlap over the page, the leftward and turned joins): tagged.pdf
unchanged (tree, no flag, 1 + 7, every formula its region); export fidelity tree 21 / mixed 4 / proposal 170,
completeness 0.9925, UNEXPLAINEDLOSS 0, extraChars 86,690 → 86,675.

**Declared.**
- No picture and no MathML yet: every formula is `alt-only`/`not-asked` until P02.S02b and P04.
- **A tree formula's `/Alt` is the author's statement, as a Figure's is**, and is written whatever the glyphs under it
  draw: an `/Alt` that contradicts the drawn region is not detected, because `sameWords` leaves formulas out of both
  sides (the two cannot agree on a formula's words). Decided at wave B (R5).
- A turned or vertical run's words in the tree are its runs joined with nothing; where a producer draws two words of
  turned text in two show operators with no space glyph, the tree reads them as one word and the page disagrees, so
  the page reads its proposal.
- A tagged `Formula` with no `/Alt` and no region under its `Place` is said in `FormulaUnreadable`, never in the
  document's `/ActualText`.
- The structure view's join reads a line-end hyphen as the page reading does (`politi- cians,`); neither side
  dehyphenates.
- The kind census (`TestEveryWriterNamesEveryKind`) checks that every writer NAMES every kind in a `case`, not that the
  case writes it well: a case that writes a formula as an ordinary paragraph passes the census. The per-writer formula
  tests and `TestTheTeXFixturesFormulasReachEveryFormat` are what check the writing.
- Markdown carries a formula's linear text through its escape door (`markdown.go:114`), which escapes what CommonMark
  reads and leaves `$` and `^` as they are, because CommonMark gives them no meaning. A reader with an extension —
  `$…$` TeX maths (GitHub, pandoc's `tex_math_dollars`) or `^…^` superscripts (pandoc) — may read a formula's text
  holding two of either as maths or a superscript. Nothing is written as `$…$` maths before P04.
- Off POSIX systems (Windows) the validator has no process group: exec's cancel kills the program it started and not a
  java an `epubcheck` wrapper started; the 5 s pipe close still returns the test at its timeout.
