# ADR-233 — a formula's tree is read from its geometry, judged by one canonical form, and shipped by nobody until P04

**Status:** accepted
**Date:** 2026-12-08
**Extends:** ADR-228 (the maths carve-out: two rules join it), ADR-229 (a formula is a kind in the model), ADR-230 (the
crop door keeps the floor), ADR-009 (one door).
**Context:** PLAN-pdf-maths P03.S01 — D10's go/no-go. Before any MathML ships, measure whether a formula's tree can be
read from what the page draws (its glyphs, their faces and boxes, the rules) to D10's bar: silently wrong ≤ 1% and
correct ≥ 60%, as one-sided 95% bounds over at least 1,000 aligned real formulas, hand labels reaching the verdict.

**Decision.**

1. **The tree is `internal/mathml`'s closed tree** (an element enum, leaf text, bounded depth), and **`mathml.Canonical`
   is the one canonicaliser**: the parser's tree and the reference's both go through it before they are compared, so
   every forgetting is made for both sides at once. It forgets grouping, a number drawn as several glyphs, spellings
   two faithful readings differ in (a hyphen and a minus, a spacing and a combining accent, `µ` and `μ`, the long and
   short arrows), a word's element, a big operator's limits' placement, a text's words (`\text{for all}` is two
   identifiers), a run of upright letters (`\mathrm{CP}` is one word), an operator of several symbols (`:=` is two),
   three dots (one ellipsis), italic (a letter's default) and bold-italic (bold), a script on a bracketed group (on its
   closing bracket), a one-row table (its row), and a point before a number (`.5`). It never reorders, never drops a
   glyph's text, and never merges letters into a word that were not drawn as one.
2. **`internal/mathgeom.Parse` is pure**: a region's glyphs (text, face class, alphabet, box, baseline, size) and
   rules in, a tree or one of D6's causes out, every glyph and rule consumed exactly once. It reads scripts, limits,
   fractions (a numerator's superscript and a denominator's subscript by the band they touch, `banded`), radicals,
   accents, delimiters, tables, a negation slash (NFC), TeX's two-glyph long arrows (`joinrel`), and takes a display's
   equation number off its line. It **refuses** rather than reads: an unbalanced bracket (`mathml.Balanced`), a
   full-size glyph between the script and row bands (two lines set close — a matrix inside a formula), and an inline
   formula ending on a relation or binary operator — each is where the region took or lost a glyph. Bounded by
   `MaxGlyphs`, `MaxDepth`, `MaxSteps`; fuzzed.
3. **The alphabet is named by the reader, written by the parser.** `pdfops.mathVariantOf` maps a font name (the face
   table's key, `fontKey`) to a `mathml.Variant` (msbm double-struck, cmsy capitals script, cmmib bold-italic, cmbx
   bold, cmss sans-serif, eufm fraktur, cmtt monospace); `mathml.Styled` writes the Unicode mathematical alphanumeric,
   Letterlike holes included, as texmath does.
4. **The parse runs in one place and ships nowhere yet.** `carveMaths`' `rebuild` parses each kept region under
   `ExportOptions.Formulas` (`ExportReadWith`) and nowhere else; `ExportMath` carries `Tree`, `Parse`, `ParseTime`,
   `ParseGlyphs`, and `docmodel/read` copies the tree under `read.Options.Trees`. The product asks for neither until
   P04: `Math.Outcome`/`Cause` stay the crop's (ADR-230), and `TestATreeDoesNotLiftTheFloor` holds every writer to
   the same bytes with and without trees.
5. **The carve-out takes two more glyphs** (ADR-228's rules 2 and 4): an accent mark set over one of a region's glyphs
   (`accentOver` — TeX sets `\hat`, `\tilde`, `\bar`, `\dot` from the prose face), and a prose-face `;` or `,` set
   solid after a region's glyph and followed across no more than a thin space by another (`innerSemicolon`, asked by
   the reach). A sentence's punctuation is followed by a word space, which TeX shrinks to no less than 2/9 em;
   `mathThinGapEm` is 0.2. A second pass in `settle`, for a `;` the reach passed while its neighbours were apart, was
   built and removed: it cost a scan of the line per prose comma, and on the corpus it moved one formula of 7,101.
6. **The measurement is `build/mathcorpus.sh`'s, in no tier.** The reference is pandoc/texmath's MathML for a document
   of the source's own preamble and its scanned formulas, one paragraph each (`formulaDocument`), count and display
   kinds checked; alignment by SyncTeX line with equal counts; three outcomes (correct, silently wrong, refused) plus
   unreferenced; Clopper-Pearson bounds with the labels reaching the verdict; per-construct and per-cause counts, the
   largest region, max and p99 time, tool versions; a local source (`file:`) is reported apart and decides nothing.

**Consequences.** **D10 is a no-go, and nothing ships a tree.** On the five sources it was built against the parser
read 776 of 965 paired formulas correctly and 32 silently wrong; on all 17 arXiv sources (twelve it never saw) it reads
5,451 of 7,101 correctly and 896 are scored silently wrong. A labelled sample of 40 of those puts the real share at no less
than ~9.9% at 95%, against a 1% ceiling: the tuning did not generalise. The exclusion cap (0.053 > 0.05) makes the run
insufficient on its own. Max parse 1.5–7.2 ms and p99 113–180 µs over three runs, largest region 867 glyphs; Stitz–Zeager's whole export read +6%
with the parse on. The carve-out's floor on the 17 is whole 0.734 and false positives 0.113 (A9's floor was set on the five).
The numbers are in PLAN-pdf-maths P03.S01's go/no-go pin. P04 stays blocked, `ExportOptions.Formulas` stays off, and
the packages stay as the measurement's subject: the instrument re-runs them, and a later plan starts from them.
The consumed-once check cannot see a glyph given to the wrong owner. The cases a review found (a script before a root,
a lower table row's superscript, a limit row under two operators) are read as TeX meant them or refused, and nothing
proves that no other case exists.
**D10's bound as pinned also cannot pass at this correct share**: the external-pass pin adds the correct share × the
300-sample's upper mislabel bound (0.99%) to the labelled-wrong bound, so at 80% correct the bound is 0.80% before any
wrong formula is counted and 1.11% at none of ~1,000 — parked for Dan (a larger sample, or the mislabel bound read
against the correct set alone).

**Considered.** A reference from pandoc's whole-source render, its i-th `<math>` formula i: refused after the corpus
showed it — wherever pandoc's reader and the scanner disagreed on one formula, every later formula was scored against
its neighbour's MathML. Refusing every region a prose bracket touches: refused — `$(a,b)$` and `($a$, $b$)` are drawn
alike, and the carve-out cannot tell them apart; they are counted wrong, not hidden. Tuning further on five sources:
stopped — the ≥ 10-source run is partly unseen, and leave-one-source-out is reported.
