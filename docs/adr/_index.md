# Architecture Decision Records

Short documents capturing significant design decisions and their rationale: what
was decided, why, and what was considered instead.

**ADRs are immutable in their decision content.** If a decision is reversed, write
a new ADR that supersedes the old one rather than editing it. A terminology
refresh may be applied in place with an `**Updated YYYY-MM-DD:**` note in the
header saying what changed; the decision and its rationale stay frozen.

## Why this directory exists, and why it starts at two

Nib went a long way without ADRs, and that was the right call while its
architecture was "one binary, one document, pdf.js in the middle" — a shape you
can read off the code in an afternoon. `STANDARDS.md` §11 puts it as *worth
adopting once a project has real architecture; overkill for tiny apps.*

Two things changed that. The multiple-open-documents work introduces a **repo
law** (ADR-001) that constrains every future async operation whether or not its
author has read the plan, and a **client architecture** (ADR-002) whose rationale
is a set of empirical findings about pdf.js and the DOM that are not recoverable
from reading the resulting code.

And the plan those decisions lived in was temporary. `PLAN.md` retired once its
build order was walked (`STANDARDS.md` §15.6) — so without this directory the
reasoning would have gone with it, leaving a law in the codebase with no surviving
record of what it protects against.

**That retirement happened on 2026-08-19** (all seven phases closed 2026-08-17 at
v1.108.4). Before the file was removed it was audited for reasoning that existed
nowhere else, and three decisions were written up here as ADR-004, ADR-005 and
ADR-006 — the wire protocol for document identity, the open-document cap's measured
byte figure, and the hand-off credential's security posture including the stronger
mechanism that was refused. Code comments that cited `PLAN.md` for a measurement or
a pin now cite the ADR that carries it. The file itself remains in git history; what
is gone is the working document, which is what retirement means.

A dated note inside ADR-002 still refers to `PLAN.md` in the present tense. That is
left as written: an ADR's text is the record of what was known when it was written,
and that note is superseded two paragraphs later within the same document.

**Earlier decisions are deliberately not backfilled.** Loopback-only binding, the
SSH-key-sealed vault, the single embedded binary, client-side fill through pdf.js
— all real architecture, all already documented where they are enforced (in
`CLAUDE.md`'s rationale-carrying rules, in code comments at the guards
themselves). Writing them up retroactively is a separate exercise worth doing on
its own merits, not a prerequisite for recording the two decisions that needed a
home today.

## Decisions

- [ADR-001: Operation pinning](001-operation-pinning.md) — no operation acts on a
  document it did not capture at its start; ids are never reused
- [ADR-002: One PDFViewer per document](002-per-view-viewers.md) — hidden, never
  destroyed, because an overlay's value lives in the DOM
- [ADR-003: Global history budget](003-global-history-budget.md) — the undo/redo
  byte budget is one figure for all open documents and bounds the undo+redo pair
- [ADR-004: Document id on the wire](004-document-id-on-the-wire.md) — an
  `X-Nib-Doc` header, optional only for the CLI, with a per-process epoch and 409
  for a document the server no longer holds
- [ADR-005: Open-document cap](005-open-document-cap.md) — count **and** aggregate
  bytes, refusing on whichever binds first, with the byte figure's method
- [ADR-006: Hand-off credential](006-handoff-credential.md) — a separate on-disk
  secret authorising one route, and why kernel-vouched peer credentials were refused
- [ADR-007: Discovery announcement](007-discovery-announcement.md) — the name, a
  port and a nonce; never the pin, and the socket treated as hostile everywhere
  (the **name** is superseded by ADR-151: a salted tag)
- [ADR-008: The byte cap binds every growth door](008-the-byte-cap-binds-every-growth-door.md) —
  extends ADR-005: the byte half was enforced only at open, so five writers of `doc.data`
  went past it
- [ADR-009: One door per rule](009-one-door-per-rule.md) — a rule that has to hold at more
  than one call site is written once and its guard checks the door, not the text; with the
  six from one review that reached some sites and not others
- [ADR-010: An announcement carries the transport](010-announcement-carries-the-transport.md) —
  extends ADR-007: a port without its transport is not an address, so a QUIC-armed peer was
  dialled over TCP; format version 2, and the tier-4 harness that was configured past it
- [ADR-011: The link gets its window first](011-the-link-gets-its-window-first.md) — nothing
  reaches the public DHT until the local link has had `browseWindow`: the bootstrap is lazy
  behind one door, the fetch waits as the publish always did, and the dial side holds on its
  browse result rather than a timer, and the ARM holds on evidence — a sighting of its own expected
  peer, which `answerLoop` already resolved. 120 off-link packets → 9 → 0; the two-party run that
  was supposed to prove the criterion was the one shape that could not reach the defect
- [ADR-012: The close-out moves a ceremony's folder](012-the-close-out-moves.md) — a ceremony that
  has ended is renamed into `~/nib/ended/`, never deleted, because on every machine but the
  convener's the mirror holds the only copy of that party's own signature and a declined or
  abandoned ceremony has no delivery round to have carried it anywhere. The vault stores still go,
  through one door taking four of them; `RemoveMirror` stays the ROLLBACK's verb and keeps its one
  caller; nothing removes what was moved, which is a decision (`/pending 361`) and not an oversight
- [ADR-013: `DocHash` is a hop-1 anchor](013-dochash-is-a-hop-one-anchor.md) — `ContentDigest`
  covers each page's `/Annots` and a visible signature adds a widget annot, so from the first
  signature onward `Record.DocHash` cannot be recomputed and the signatures, not `DocHash`, are
  what bind a party to bytes. The signature-stable digest that would make it checkable is
  REFUSED: it reopens sticky notes and form values in the one window with no signature to fall
  back on, and it is a `ContentDigestVersion` bump with a skew story. `/pending 358` closed
- [ADR-014: A reload is a mutation of the same document](014-a-reload-is-a-mutation-of-the-same-document.md)
  — re-reading a changed file replaces `doc.data` under the EXISTING id and commits through
  `commitMutation`, so it inherits the byte cap, the ceremony freeze, the registration re-test and
  the undo ring, and is therefore undoable — which an action fired without the user asking owes
  her. This REVERSES the open-then-close button `/pending 333` shipped: six sites already replace
  bytes under a stable id, so "a new id is honest" was refuted by the tree, and because
  `handleOpen` counts duplicates BEFORE installing, every press of that button falsely reported
  `sameFileOpen`. The automatic half runs only on a document that is clean and not in a ceremony,
  event-driven on focus, never a poll. The reading position is NOT preserved and the record says
  so — three restores measured inert, and it is the shared sink's problem (`/pending 372`)
- [ADR-015: The toolbar folds whole groups, within their own pane](015-the-toolbar-folds-within-its-pane.md)
  — every control lives in a `.tbgroup` with a label and a fold rank, and groups MOVE into a `⋯ More`
  menu built inside their own `.tbtab`. The destination is the point: mode gating is
  `#toolbar .tbtab.active`, a descendant selector with no `body[data-tab]` rule anywhere, so a group
  folded outside its pane shows in all five modes and nothing looks wrong until you change mode.
  Moving rather than duplicating because a `data-forward` twin cannot represent a `<select>` and OCR
  has two — and because a second list drifts. Before this the stylesheet had NO `@media` rule: Edit
  chrome ran 19.6% at 1920 to **63% at 360** over 12 rows, now 28.6% flat. The sideways scroll was
  never the toolbar — `#menubar` had a constant 611px minimum, and the planned `min-width: 0` on the
  viewer would have changed nothing
- [ADR-016: The modes are cut by what you do](016-modes-are-cut-by-what-you-do.md) — five modes, each
  a kind of thing you do to the document: File (in and out), Mark Up (put things ON the page, incl.
  form filling), Document (change its pages and content), Secure (remove, protect, Certify), Ceremony.
  Undo/Redo belong to none and move to the toolbar's fixed area — they were Edit-only while nine
  server files commit undoable operations. "Edit" had held four unrelated jobs, which no product in
  the category files together, and ADR-015's grouping could not fix it because group labels are
  deliberately absent from the bar. FIVE not six, measured: 408px before, 476 at six tabs, **392**
  at five once "Signing Ceremony" was trimmed to "Ceremony". A "Pages" tab was killed by a collision
  with File's "Page" group. Two lists fail SILENTLY when a mode changes — `SIDEBAR_FOR` and
  `[data-modejump]` — and `test/jsdom/modes.test.mjs` now covers all four
- [ADR-017: The sidebar carries the commands](017-the-sidebar-carries-the-commands.md) — a mode's
  commands live in a `#commands` sidebar panel, vertical and captioned; the toolbar holds only what
  is true in every mode (Open, Save, Page, Zoom, Find, Close, Undo/Redo). **Supersedes** ADR-015's
  "⋯ More inside its own `.tbtab`" and ADR-016's "gating is `#toolbar .tbtab.active`" — a pane now
  lives in the sidebar while it is open and the toolbar while it is shut, so gating is unrooted.
  "Fixed" means it does not change with the MODE; it still folds with the WIDTH, and conflating
  those measured 34.8% of the viewport at 800px against a 33% ceiling. The win is legibility, not
  space: a 200×580px column fits every mode's whole set (Mark Up 318px is the largest) and can
  afford headings the bar cannot. Cost four corrections and 39 tier-3 failures, all recorded
- [ADR-018: The sidebar is an accordion of cards](018-the-sidebar-is-an-accordion.md) — one card per
  command group and per content panel, exactly one expanded; the existing `.tab` buttons BECAME the
  headers, so their wiring and `SIDEBAR_FOR` still work. **Supersedes** ADR-017's single tabbed
  `#commands` panel. One-word tabs were asked for first and cannot be done: Document has a command
  group called "Pages" and the sidebar already has a "Pages" tab — two tabs, one word, two meanings
  — and seven tabs across 200px is 28px each. The collision was real rather than a tab artefact, so
  the group became **Compose**. The sidebar stops being a tablist (aria-expanded, not role=tab), and
  three layout defects were each found by measuring the DOM: headers travelling into the toolbar
  (33.5% at 800px), the pass-through claiming the column, and every header stretching to 203px
- [ADR-019: A theme lives in four places](019-a-theme-lives-in-four-places.md) — four Catppuccin
  flavours picked from ⚙, with `light`/`dark` keeping their names so saved vaults survive. A theme
  exists in the stylesheet, the Go whitelist, the picker and `THEMES`, and each disagreement fails
  silently: an unguarded palette, a choice gone after a restart, a flavour nobody can pick, a
  palette no test reads — so the four lists are now compared. Card colour is an accent at
  `--card-tint` over `--base`, **per theme**: accent TEXT fails all six accents in Latte
  (1.70–3.52), a rail clears 3:1 for only three, and a tint over `--surface0` leaves light red at
  3.92. Levels computed to hold the worst pair ≥4.8 — Mocha 28, Macchiato 26, Frappé 22, Latte 22.
  Frappé is the constraint and a single 30% put its green at 4.16, caught by the guard
- [ADR-020: A card header toggles, and its label names the action](020-a-card-toggles-and-its-label-names-the-action.md)
  — a click on the open card closes it, for **both** kinds: ADR-018 gave the sidebar group cards and
  panel cards and only the group half ever grew the close branch, so 2 of 4 pills in File mode could
  not be put away. Amends ADR-018 to **at most** one card expanded. Showing a panel is a different
  act from toggling one and gets one door, `showPanel()` — with the header a real toggle, a bare
  `.click()` closes what it meant to open, which is true of the tier-3 harness too. Labels become
  verb-led (*Pages* → **Arrange Pages**, *Certify* → **Sign & Timestamp**): a collapsed card's label
  is all a user has to go on, and the nouns were inherited from a toolbar where the buttons supplied
  the verb. Retires ADR-018's *Pages*/*Pages* collision — neither is one word now
- [ADR-021: Two flavours, and the toggle is the whole control](021-two-flavours-and-the-toggle-is-the-control.md)
  — Latte and Mocha; Frappé and Macchiato removed from the stylesheet, the server whitelist, the
  contrast guard and the settings menu, and the radio picker goes with them. **Supersedes**
  ADR-019's four-flavour half; its card-tint reasoning stands and the pills keep their six accents
  in both themes. A retired flavour normalises at the point of USE (`applyAppearance`), not by
  migrating vaults: nothing rewrites a preference on a machine where nothing went wrong, and
  without it `<html>` carries a `data-appearance` no rule claims while rendering Mocha by luck. The
  agreement guard now asserts the picker's ABSENCE, because silently no longer comparing a list is
  how the next picker gets added with a value nothing defines
- [ADR-022: The bar holds what you reach for continuously](022-the-bar-holds-what-you-reach-for-continuously.md)
  — the fixed toolbar is divided by RHYTHM, not by mode: Save, page, zoom and find are used
  repeatedly while reading one document and stay; Open, Save a Copy, Export & Print and Close are
  once-per-document acts and become File-mode cards. Measured: three toolbar rows down to one, and
  chrome from ~19.6% of the viewport to 9.1%. **Extends** ADR-017/018. Two groups left File mode
  in the same change because neither was a file operation (*Fill Forms from Data* → Mark Up,
  *Combine & Compare* → Document), each appended at the END of its pane so the mode keeps the card
  it lands on. Recent, Save as and Export are FLATTENED rather than moved as dropdowns — a popup
  inside a collapsed card is a second disclosure onto the same items, and no `.menu` has ever
  rendered inside `#commands`. The cost is named rather than hidden: Open… is now one header click
  away, and the fix if that proves wrong is to put Open back beside Save, not to unwind the rest
- [ADR-023: One undo order for one document](023-one-undo-order-for-one-document.md) — Ctrl+Z walks
  the document's changes newest-first across BOTH client stacks (nib's overlay commands and pdf.js's
  annotation-editor commands), which each knew only their own: draw, then arm a nib tool, and the
  drawing was beyond reach — four presses, nothing undone, Undo reading disabled. `clientHistory`
  records whose turn it is; the commit point is pdf.js's `addCommands`, because
  `editingstateschanged` carries booleans and a second stroke raises no event. The key is taken in
  the CAPTURE phase so pdf.js's own binding cannot fire first, while a field with its own undo still
  keeps it. Server ops stay outside: a reload already drops both client stacks, so their order is
  true without bookkeeping. Ink strokes cannot be synthesised in this harness — FreeText stands in
  at the same door, and that gap is named
- [ADR-024: The sidebar has two sections, and the bar names the document](024-the-sidebar-has-two-sections.md)
  — Pages (the thumbnail grid) and Functions (the accordion and the rest); ADR-018's width objection
  to one-word tabs does not reach a TWO-tab strip at 100px each, and it is a real tablist. The bar
  loses Undo/Redo (Ctrl+Z is the route, ADR-023) and Previous/[n]/Next (the keyboard pages; the
  READOUT moved to Pages), gains the document name at the left edge with a save-state dot, and
  pushes Zoom/Reload/Save right. The unsaved flag gets one door — ten sites wrote it directly and a
  freshly opened document read "Unsaved changes", because the sink marks every arrival dirty and
  `installOpened` corrects it a line later. Costs named: undo has NO visible control now, its
  eviction hint went with the tooltip (the toast remains), and a red proof was retired because it
  asserted a control that no longer exists
- [ADR-025: Settings is a mode, and the cards can take one hue](025-settings-is-a-mode-and-the-cards-take-one-hue.md)
  — the ⚙ dropdown becomes the sixth mode with its items as cards (and the gear goes, rather than
  staying as a second route); Settings → Colours swaps the six-accent rotation for ONE hue at six
  stepped tints. **Supersedes** ADR-021's no-picker rule for the colour axis only — light/dark is
  still the toggle. The ladder is bounded by ADR-019's measured `--card-tint`: the darkest rung IS
  today's card and the rest are lighter, so the ceiling needs no new figure (the guard recomputes
  all thirty-six regardless). `all` is the absence of the attribute, which makes the rotation the
  default and an unknown value harmless without a migration. The hue set lives in three places and
  they are compared
- [ADR-026: Simple Sign is one card, and role belongs to the ceremony](026-simple-sign-is-one-card.md)
  — Collaborate's Originate/Receive toggle goes; its seven buttons become one `Simple Sign` card
  (with `Identity & peers…` deduplicated, having been in both halves). Role is a CEREMONY's
  concept — a proceeding has sides, a command list does not. Place Signing Flags leads the column.
  Moving a panel to the front exposed that a mode landing on a PANEL must not auto-open a card
  (`openCard` deactivates panels, so Collaborate stopped landing on Flags), and that two geometry
  guards had encoded "content panels are always last" — one read the Flags panel as a 684px gap,
  the other as a pill with square corners
- [ADR-027: The sign checklist ticks only what it can see](027-the-sign-checklist-ticks-only-what-it-can-see.md)
  — Simple Sign lists the steps of signing in order, each row a link to the tool, each marked
  required/optional and done / not done / **not tracked**. A step is ticked only where Nib can
  observe it (seven can be; eight honestly cannot) — `done` is a probe or `null`, because a tick
  nothing backs is worse than no tick when the list exists to answer "what is left". A checklist,
  not a wizard: nothing is enforced, but the order contains two one-way doors and says so. Cost: a
  TDZ trap (the boot call sat above the `const` it reads and took the rest of app.js with it) and
  a caption written as `.menucap`, which is display:none inside #commands
- [ADR-028: A dial declares its role before either side picks a gate set](028-a-dial-declares-its-role.md)
  — a session connection carries a one-byte ROLE, written by the dialer and acknowledged, before
  either side picks a gate set. ALPN `nib/2` → `nib/3`; the frame goes only to a peer that
  negotiated it, and `SpeaksRoleFrame` is a floor that fails closed. ADR-010's argument one layer
  in: a connection that cannot say what it is for is not an address. It exists because a party
  that has committed HAS a record, so the hop sweep skips it and the delivery sweep arms it —
  and that arm cannot serve a resumed hop (`ReceiveDocument` never reaches `coSignExchange`),
  which was a one-in-three tier-4d failure. The party could not have chosen the other arm either:
  nothing distinguishes "died before the frame landed" from "hop delivered" on its own disk. So
  the dialer says. The arm's `mode` stays POLICY and the wire never overrides it; a co-sign
  reaching the delivery arm gets the REAL human gates, never the unattended ones. Cost, reserved
  rather than discovered: `DeliveryLegBudget` 14m → 14m30s, ~16 min per 32-party ceremony
- [ADR-029: A tick is a probe or a claim, and the row says which](029-a-tick-is-a-probe-or-a-claim-and-says-which.md)
  — supersedes ADR-027's *"a step is ticked only where Nib can observe it"*. That rule protected
  against an UNATTRIBUTED tick and was too strong: eight of the checklist's steps have no probe and
  never will, so under it the list could not record the one thing it exists to answer — what is
  left — for exactly the steps that needed it. The guarantee is kept by PROVENANCE rather than
  scarcity: `row.dataset.by` is `nib` or `hand`, a manual tick never overwrites a probe, and the
  hover text distinguishes them. **Written after the behaviour shipped, which is the second defect
  it closes** (`/pending 417`): a new architectural decision gets an ADR in the same change.

- [ADR-030: An announcement carries which ARM its port belongs to](030-an-announcement-carries-its-arm.md)
  — the format is version **3** and carries a `hop`. ADR-010's argument one level in: a version-2
  announcement's port could be either a hop arm or a delivery arm, on one machine, pinned to the same
  peer, and guessing between them is the defect the version field exists to remove. A version-2
  speaker is refused, not best-guessed. **Written because the code had been at 3 while ADR-007 and
  this index both said 2** (`/pending 420`) — and ADR-010 is the decision that established a bump is
  ADR-worthy, so its own successor going unrecorded is the defect.

- **[ADR-031 — Nothing claims tagging it has not, and every operation declares its tag fate](031-nothing-claims-tagging-it-has-not.md)**
  — a false tagging claim is worse than a visible loss, because a screen reader told a document is
  tagged stops reaching for the fallbacks it would otherwise use. **Nothing violates it today**, and
  the ADR records why the first version of it said otherwise: the evidence was a byte count of
  `/StructElem`, and pdfcpu writes the tree into a **compressed object stream**, so that count is 0
  for every output whatever it contains. Parsed, `Rotate` and `Optimize` carry all 14 elements of a
  LibreOffice document and `NUp`/`Collect` drop claim and content together. The enforcement built on
  the byte count was **stripping trees that had survived** and is gone; the census (law 2) and the
  guard stay.

- **[ADR-032 — A PDF/UA identification survives only what nib verified; any change drops it](032-a-conformance-identification-survives-only-what-nib-verified.md)**
  — ADR-031's law one field over. `pdfuaid:part` claims the whole document conforms, and pdfcpu carried
  it through every write: on veraPDF's own corpus `AddNotes` and `StampWatermark` kept it while failing
  7.18.1 t1 and 7.21.4.1 t1. nib checks 19 of 106 rules, so it cannot know an edit kept conformance, and
  every change drops the claim — **inside the rewrite the change already performs**, never as a second
  write, because the first plan (drop at the commit doors) was refuted by a trace: save has no door,
  reload shares one, convene is byte-bound to its mirror, and a second write can land after a signature.
  **Declared gap:** a signed document keeps its claim, since dropping it would destroy the signature.
  `/pending 492`; it unblocks `/pending 486`.

- **[ADR-033 — nib writes the PDF/UA identification only on its own Markdown conversion, with a language someone chose](033-nib-labels-only-its-own-markdown-conversion.md)**
  — `/pending 486`, option B. One door (`pdfops.LabelUA`), two callers (`nib office`, `/api/office`),
  Markdown only, and five named refusals: language not chosen, untagged, no `/Lang`, no displayed title,
  no packet. The claim rests on **veraPDF's measurement of the conversion** across every construct mdpdf
  renders — never on nib's 19-of-106 checker — and a guard fails when mdpdf learns a node kind the fixture
  lacks. The one construct that failed, the thematic break's rule, is now an `/Artifact`. A pre-filled
  language earns no label, because veraPDF checks that a language is present, not that it is right.

- **[ADR-034 — a page subset carries the structure of the pages it keeps, and a subset feeding a composition does not](034-a-subset-carries-the-structure-of-the-pages-it-keeps.md)**
  — `PLAN-ua-coverage.md` P02.S04b, D5. The tree is pruned in place, in the source context S04a made
  stable; an element dies when it loses every kid and **never** because its own `/Pg` died (measured:
  LibreOffice writes `/Pg` on 523 of 523 elements, and the other rule empties the tree on 5 of 7 real
  documents); an OBJR's liveness is its `/Obj`'s; rows are renumbered `0..n-1`, because the source's keys
  are its page indices; a repeat gets its own key and a deep-cloned subtree. **The gate reads the bytes it
  wrote** and an incomplete carry falls back to the honest loss, which is why the refusals are free. `/IDTree`,
  a carried element's `/AF` and a changed element's `/T` are dropped as declared losses — each re-anchors a
  removed page or an embedded file. A subset whose result is COMPOSED does not carry, because `api.MergeRaw`
  keeps only the first `/ParentTree` and `CutPage` leaves `/StructParents` on tiles: P02.S05/S06/S07 own that.
  Extends ADR-031 (five census verdicts flip; a subset joins `Append` as a `partial` producer) and ADR-009
  (one primitive, two wrappers, one declared exemption with a test that the two claimant walks agree).

- **[ADR-035 — accessibility is a mode, because it was a concern spread across three](035-accessibility-is-a-mode.md)**
  — Dan's instruction. Tag structure… (Page Functions), Check accessibility (Secure) and the Review
  Structure Tree panel (`SIDEBAR_FOR.edit`) gather into a seventh mode between Page Functions and
  Secure. Extends ADR-016 rather than reversing it: ADR-016 cuts by what you DO to the document, and
  a concern that spans three verbs is what forced these three apart in the first place. ADR-025 is
  the precedent — Settings earned a mode on the same instruction for the same reason.
  `PLAN-accessibility.md` D10's placement is superseded; its reasoning is not. The seventh tab's
  width against the 719px fold threshold is `/pending 532`.

- **[ADR-036 — the menu is the user's to cut, and that is a different switch from Advanced features](036-the-menu-is-the-users-to-cut.md)**
  — Dan's instruction. Any main-menu tab can be switched off from a **Main menu** card in Settings,
  stored as `Settings.HiddenModes`. **A second mechanism, deliberately not the advanced-features
  switch**: that one stops a feature at the door and cuts at panel granularity *never* at the mode
  (hiding the Signing tab would take co-signing with it, which `advanced.test.mjs` asserts); this
  one is presentational and cuts only at the mode. One door hides both mode lists, `setMode`
  redirects off a hidden mode whoever asked, `settings` is not hideable, and the Go whitelist is
  held against the markup by `TestEveryHideableModeIsARealTab`.

- **[ADR-037 — the document switcher appears at one document, and the close controls do not](037-the-strip-appears-at-one-document.md)**
  — Dan's instruction. The strip shows whenever a document is open and hides only when none is;
  `#closeBtn`'s label and `#closeAllBtn` keep the appear-at-two threshold, because "is there a
  document to tab" and "do Close view and Close all differ" are different questions that shared one
  predicate. **Not `views.length >= 1`**: `views` always holds the empty launch view, so that test
  would put an empty strip on the launch screen. Supersedes the appear-at-two rule, which was never
  an ADR — it lived as a comment in three files.

- **[ADR-038 — `/Stm` is a marked-content reference's key, and content that moved into a form is reached
  through one](038-stm-is-a-marked-content-references-key.md)**
  — `PLAN-ua-coverage.md` P02.S08, D5. ISO 32000-1 puts `/Stm` in Table 324 and in neither Table 323 nor 325,
  so the key `carryTagsThroughNUp` wrote on the *element* was inert: a conforming reader ignored it and fell
  back to the page's own stream, which is the failure it was written to prevent. An operation that moves page
  content into a Form XObject rewrites its bare-integer kids as MCRs naming that form, and a reader keys text
  by the **stream** rather than by the page, because an MCID is unique only within a content stream and two
  forms on one sheet both carry an MCID 0. **It needed deciding because the old shape passed everything**:
  veraPDF, `nib ua` and the repo's own completeness gate score the broken and repaired carries identically,
  while nib's own reader had 31 of 61 elements reading two pages' text concatenated. Extends ADR-034 and
  ADR-031; turns `structartifact`'s `errCommitInForm` from a
  refusal only a hand-built fixture reached into one that fires on nib's own output.
- **[ADR-039 — the download is Nib's, and the install is not](039-the-download-is-nibs-and-the-install-is-not.md)**
  — Dan's ask for progress, a destination and a next step. Nib fetches the release itself and streams
  it to a folder the user can see (`~/nib` by default), reporting progress as a new `event: download`
  on the window stream it already holds — never a second `EventSource`, because each connection counts
  as a window. **Measured, not argued:** a page cannot do this itself — a real release asset answers
  with no `Access-Control-Allow-Origin` on either hop — and the asset is ~95 MB behind a signed URL
  good for about an hour. **The install half is refused**: `build.sh` publishes no checksum and no
  signature, so nothing can verify the bytes; the file is written `0o644` and the dialog offers *Show
  in folder*, keeping README's promise that Nib never installs or replaces itself. The route takes a
  folder and never a URL, reveal takes no path at all, and both sit behind `requireUnlocked` + CSRF
  rather than the check route's public loopback gate. Supersedes v1.95.0's `confirm()` +
  `location.assign` download.
- **[ADR-040 — a converter nib cannot find is one door, and the claim is about the SEARCH](040-a-converter-nib-cannot-find.md)**
  — Dan's ask for a popup naming the missing library. Four sites classified "it is not there" for
  themselves, producing six strings and three wordings per tool, and all six said *"is not
  installed"* — which nib could not know: `exec.LookPath` answers "is this name on PATH", and the
  stock install is OFF PATH on two of the three platforms nib ships to (a macOS `.app` bundle,
  `%ProgramFiles%` on Windows). `internal/browser`'s `findChromium` had already solved this the
  other way. So `pdfops.MissingToolFor` classifies once and every surface words it itself —
  ADR-009 as `handoff.go` states it, *"unifies the CHECKS; it explicitly does not require every
  site to print the same sentence"* — discovery gains per-OS candidates (globs, because Windows
  Ghostscript lives in a version-numbered directory) checked for **executability** rather than
  `browser.fileExists`'s stat-only shape, and a found path is cached while an **empty answer is
  re-probed**, which is what makes *Check again* honest. **Measured, not argued:** a miss costs
  ~107 µs / ~159 µs on a 19-entry PATH against `/api/status`, which is on no timer and fetched
  about once per page load (the ~1 s poller is `/api/session/status`); and *"restart Nib"* was
  refuted as an instruction, because a relaunch **hands off to the running instance** and idle-exit
  never fires in a `noBrowser` run. The GUI's Ghostscript-absent branch existed nowhere: `#pdfaGsGo`
  is revealed only when gs is present, so `pdfa.go`'s refusal was unreachable. The remedy URL is a
  client-side constant, never on the wire — ADR-039's reasoning applied to navigation.
- **[ADR-041 — nothing enters the signature parser that nib's own parser cannot read](041-nothing-enters-the-signature-parser-that-nib-cannot-read.md)**
  — /pending 509's residue from 453 and 502. `digitorus/pdf` v0.1.2 lexes object-stream content past
  its end: `readLiteralString` appends without bound (**`fatal error: out of memory`**) and
  `readHexString` **spins** (a hang, allocating nothing). **Neither is a panic**, so the library's own
  recover, `internal/safe.Recover` and every per-request recover are all irrelevant — and the bytes
  arrive from another party (`l3.go:287`, `cosign.go:19,48`). **Measured, not argued:** over all 7,438
  single-bit flips of a signed fixture (the earlier "4 of 2,480" was a 1-in-3 offset sample), **12**
  were fatal, all 12 inside the word `Filter` of the `/ObjStm` dict — damaging the *key* means the
  stream is never inflated and raw deflate bytes reach the lexer. So `sign.Verify` asks `pdfcpu`
  whether nib can read the document at all, **after** the `/ByteRange` scan and **before**
  `verify.Verify` — one door for 27 call sites, which is what a receive-path-only gate could not be.
  The differential was measured in both directions: pdfcpu answered on **7,438 of 7,438**, refused
  **12 of 12** fatal ones, and the cell that would matter — pdfcpu refusing what digitorus calls
  `valid` — is **empty**; six encryption shapes were swept separately and pdfcpu is at least as
  permissive in every one. Cost 0.15–0.31x the `Verify` it precedes over 3.7 KB–94 KB, and **zero**
  for an unsigned document. Relaxed validation is **pinned rather than inherited**, because
  `NewDefaultConfiguration` returns the user's `config.yml`. A fork behind `replace` (a standing tax),
  a subprocess under a memory cap (no `RLIMIT_AS` on Windows) and a hand-rolled lex gate (the
  differential, written by hand) were all priced and refused. v0.2.0 bounds the allocation and
  **cannot be adopted**: `pdfsign` calls `Reader.Resolve`, which v0.2.0 removed.

- **[ADR-042 — a repeat copies the highest ancestor wholly on its page, and never the `/Document`](042-a-repeat-copies-the-highest-ancestor-wholly-on-its-page.md)**
  A `/ParentTree` row names a LEAF, so a carry driven from it copied leaves and attached each beside
  its original — under the ORIGINAL page's parent. A duplicated page therefore had no `/L` and no
  `/Table` of its own, and page one's `/LI` held **two** `/Lbl` and **two** `/LBody`; on veraPDF's
  own five-column table fixture the header row came out with **ten** cells and the duplicate had no
  table at all. **Every gate scored that as correct** — every element anchored, every MCID resolved,
  `structureCarriedCompletely` empty, `carried` true, veraPDF green — so it is a defect the gates
  cannot express, not one they missed. The climb is monotone and floored at the leaf, so the
  alternative of REFUSING where no wholly-within ancestor exists was refuted by measurement: a
  spanning table has one at every leaf, and refusing costs it its whole tree. Copies splice in as a
  BLOCK, which is what makes the order page-then-page and what fixes three repeats coming out
  reversed. The climb is 1.5–3.0 µs per row leaf and flat, because `span` bails at the first page
  disagreement. Declared gap: the carried tree is ordered against the SOURCE, not the output's page
  sequence.

- **[ADR-043 — a page selection may not reveal what the source hid](043-a-page-selection-may-not-reveal-what-the-source-hid.md)**
  — /pending 525. Every disposition on `catalogAllowlist` until now rested on "a key carried onto a
  subset can be a positive false statement about content that is gone". `/OCProperties` inverts it:
  the layer's content and the page's `/Properties` travel with the page dictionary, and the catalog
  key is the only thing saying the group is OFF, so **dropping it REVEALS**. Measured on a group
  listed in `/OFF`, page 1 at 40 dpi: **39 → 18,855** dark pixels under Ghostscript 10.02.1 and
  **6 → 18,598** under poppler — and `RedactPages` builds its untouched runs through
  `collectWithoutStructure`, so the reveal was landing inside a redaction. So the carry is NOT gated
  on the structure carry, the guard is a **reachability refusal** rather than a key list (the one
  harm is re-anchoring a dropped page — `/StructTreeRoot`'s hazard one key over, and mutating the
  walk out puts three page dictionaries in a two-page output), and **nothing prunes the groups**,
  because a walk that misses one `/OC` drops the group that was hiding something. `/PageLayout` is
  carried as a resolved NAME (an indirect one is dropped); `/OutputIntents` is dropped and the code
  now says why — the subset removed the claim already, and **26 of 26 corpus entries are
  `/S /GTS_PDFA1`**, so carrying it is ADR-032's rule one key over; `/PageMode` gains `/UseOC` and
  nothing else, its corpus being 25 `/UseOutlines` + 8 `/UseAttachments`. Caveat carried forward:
  283 of the 295 scanned files are `veraPDF Test Builder 1.0`.

- **[ADR-044 — a face nib draws with is named nib's own](044-a-face-nib-draws-with-is-named-nibs.md)**
  — /pending 494. pdfcpu matches a watermark's font to one already in the document **by name and
  nothing else** (`fo.FontName == wm.FontName && fo.Prefix != ""`) and then rebuilds it from nib's
  TTF with the DOCUMENT's glyph ids. Nib stamps with Liberation; LibreOffice writes Liberation. So
  the name is the whole of the match, and the whole of the fix: nib installs its faces as `Nib…`
  rather than `Liberation…`. Measured through nib's own office door — before, `StampFields` added
  **7.21.4.1 t1**; after, it adds nothing, and the document's own font program is byte-identical
  across the stamp (13,468 → 13,468). The rename is confined to the `name` table and to IDs 1/3/4/6
  and 16–25: every other table byte-identical across all twelve faces, `head` differing only in
  `checkSumAdjustment`. **The vendored bytes are not modified** — the rename is applied to a runtime
  copy. **And the licence points this way, not against it**: pdfcpu already embeds a MODIFIED
  Liberation (`font.Subset` prunes `glyf`/`loca`), so nib was shipping a modified Liberation still
  called `LiberationSans`, which is what OFL §3's Reserved Font Name asks you not to do. IDs 0, 7
  and 13/14 carry through unchanged, held by a red proof. Declared gap: `AuthoredTextFaces` (Roboto
  ×4 + LiberationMono) is not renamed, because it would move every Markdown conversion's `/BaseFont`
  and touch ADR-033's label claim.

- **[ADR-045 — a composition carries the comments of the pages it composes](045-a-composition-carries-the-comments-of-the-pages-it-composes.md)**
  — /pending 562. `api.NUp` never looks at `/Annots`, and pdfcpu writes by reachability, so every
  annotation left the file with the page dictionaries the composition removed: **3 sticky notes in,
  0 out**. On a tagged document it cost the whole tag tree as well — the note's `/Annot` element's
  `/ParentTree` key became `unowned-key` and `completeOrHonest` abandoned the carry. The n-up now
  puts each note back on the sheet its page landed on, with the rect through `R × FormMatrix × CM`
  read out of the document rather than re-derived, and an `OBJR` repointed at the copy so the
  orphan is not written. `/Text` alone: an annotation with an appearance stream would be drawn
  upright inside a rect the placement turns 90°, and a `/Widget` would put signature rubble back
  past four gates that key on an edited document having none. Cost measured at +10 ms on a 40-page
  document with 40 notes, and inside the noise with none. Declared gap: everything that is not a
  `/Text` is still dropped, still without a sentence — the page-op route has no notice channel.

- **[ADR-046 — a page-indexed key is restated, and a two-form key is split by form](046-a-page-indexed-key-is-restated-and-a-two-form-key-is-split.md)**
  — /pending 554 and /pending 555, the two keys ADR-043 named and could not take. `/PageLabels` is
  keyed by page INDEX, so it is REBUILT against the output's positions from `keep` rather than
  pruned, and the label follows the PAGE — a reorder does not renumber the document, which is
  `outlinecarry.go`'s own ruling. A page the source never labelled gets an explicit empty entry, or
  it inherits the range above it in the output and says something this document never said. No range
  ceiling: the worst case (200 pages reversed, 200 ranges) is **+6,582 bytes** and no measurable
  time, and a document with none is worse than one with 200 right. `/OpenAction` is ONE key meaning
  two things, so it is split by form — a destination is carried through the outline's own predicate,
  a `/S /GoTo` is reduced to its `/D`, every other action is dropped, and the discriminator is `/S`
  (required) and not `/Type` (optional). `Scan` read the same key the same wrong way, calling a
  destination an auto-run hook at high severity; one door now decides for both, and `StripActive`
  keeps deleting it whole as a named exemption.
- **[ADR-047 — a structure tree describes the file, not the view](047-a-structure-tree-describes-the-file-not-the-view.md)**
  — P02.S05. A crop hides without removing, so the tags keep describing what it clipped, and Crop now
  moves each page's `/MediaBox` in the page's own space instead of rebuilding the page — carrying the
  tree without a carry, and no longer deleting the cropped pages' annotations. The principle stops
  where a page would be READ more than once: a split tile carries no subtree (P02.S06).
- **[ADR-048 — a merge grafts onto the host, and only extends a claim the host already makes](048-a-merge-grafts-onto-the-host-and-only-extends-its-claim.md)**
  — P02.S07a. `Append(tagged, tagged)` gave both pages `/StructParents 0`, so the second document's page
  resolved to the first's element — invisible to a census that only merged untagged second documents.
  nib now owns the merge loop (the graft cannot sit behind `MergeRaw`, which frees the second catalog) and
  grafts a tagged later document onto a tagged host, keys offset; onto an untagged host its claims are
  stripped. Amends ADR-031's merge note; `partial` stands for tagged + untagged.
- **[ADR-049 — a split tile carries no subtree, and the rest of the document keeps its tree](049-a-split-tile-carries-no-subtree.md)**
  — P02.S06, the boundary of ADR-047. A tile holds its page's WHOLE content stream, so a subtree cloned onto
  each tile makes the document read that page N times — a false account of structure, not a view mismatch.
  The tiles carry nothing; since P02.S07b the original is `splice`'s host, so every other page keeps its
  tags and the fate is `partial`. The positional partition that would tag each tile honestly is unbuilt.
- **[ADR-050 — nib's own pages are tagged as real content, exactly, before any signature](050-nibs-own-pages-are-tagged-as-real-content.md)**
  — P02.S09. The co-sign readme, the ceremony page and the signature pages were untagged, so a tagged
  document left preparation claiming tagging over 35 undescribed text runs. nib knows every line's role
  when it draws it, so the pages are tagged at the `Exact` tier through `TagAuthoredPages` (the
  autotagger's `Inferred` would downgrade the host through the graft), after the language declaration.
  Declared gap: signature widgets (`/pending 576`).
- **[ADR-051 — the signer is the certificate the SignerInfo names, never the one that leads the bag](051-the-signer-is-the-certificate-the-signerinfo-names.md)**
  — /pending 613. A PKCS#7 certificate bag is a SET, sits in the `/Contents` hole in the `/ByteRange` and
  is therefore unsigned, and `p7.Verify` resolves the signer by issuer and serial rather than by position —
  while `verify.Signer` reports the bag and discards the name. Reading element 0 let a signature made with
  an attacker's key, carrying a victim's certificate first, verify `Valid` under the VICTIM's fingerprint,
  which `Completeness` counted towards the roster. nib re-parses each blob and takes `GetOnlySigner`; where
  it cannot establish who signed there is NO fingerprint, and an empty one discharges no obligation. Joined
  by the bag, order included — and by the LIBRARY's own enumeration, because a cheaper `/Fields` walk
  let the attacker write both sides of the key (a decoy field supplying the bag for a real signature
  listed nowhere) and reinstated the bug inside its own fix. 18.7 ms at 400 pages beside the 20.0 ms
  call it follows, paid deliberately.
- **[ADR-052 — shown bytes are read through one door, and the checker reads CMaps as veraPDF does](052-shown-bytes-are-read-through-one-door-and-the-checker-reads-cmaps-as-verapdf-does.md)**
  — P07.S02, `/pending 657`. `internal/fontcode` decodes string operands, cuts codes by codespace and reads
  `/ToUnicode` for both the checker and `pdfops`, and holds two readings of a CMap side by side: veraPDF's
  (counted lists, a range cut at its last byte, a malformed CMap discarded whole) for the checker, and the
  specification's lenient one for text extraction. What the checker cannot reproduce it refuses.
- **[ADR-053 — a page gets its credentials only from a launch key](053-a-page-gets-its-credentials-only-from-a-launch-key.md)**
  — /pending 685, supersedes ADR-006's premise. `/api/status` served the CSRF token to any loopback caller
  (curl sends neither `Sec-Fetch-Site` nor `Origin`), and GETs behind `requireUnlocked` needed no token at
  all, so every local process — other OS users included — could read and drive Nib. Nib now opens its window
  at a single-use key in the URL fragment, traded once for a per-port `HttpOnly` `SameSite=Strict` session
  cookie (every method) and the CSRF token (writes), through one door, `requireSession`. A second launch gets
  a key through the hand-off, which is ADR-006's secret's one new grant. Residuals: a same-user process,
  and the key in the browser's argv from launch to trade (`/pending 701`).
- **[ADR-054 — the token is the only credential, and every route but three needs it](054-the-token-is-the-only-credential-and-every-route-needs-it.md)**
  — /pending 704, supersedes ADR-053's cookie and its public-route list. The wizard routes were a
  passphrase oracle and `/api/quit` a kill switch for any local user; the cookie reached every other
  loopback server the browser visited. The token alone, header on any method or `auth` query on a GET,
  through `requireSession` on every route but launch, instance and handoff; the page keeps it in
  per-origin `sessionStorage`. Guarded by a route census read from `server.go` and driven as a stranger.
- **[ADR-055 — pdfcpu validates and optimizes only through `internal/pdfread`](055-pdfcpu-validates-and-optimizes-only-through-pdfread.md)**
  — /pending 675, 714 (after 706). pdfcpu's validator recursed on a `/UseCMap` loop until the stack overflowed —
  unrecoverable, so opening a 2.5 KB file killed nib — and its optimize pass is cubic/exponential on hostile forms.
  One package is the door: the loop is refused between read and validation, the pass runs only when nib's estimate
  says it is bounded, and the accessibility checker refuses an unaffordable document rather than report from a
  reading it was not calibrated against. An AST census holds every other package off pdfcpu's validating reads.
- **[ADR-056 — a page's content is its streams joined at token boundaries](056-a-page-s-content-is-its-streams-joined-at-token-boundaries.md)**
  — `PLAN-text-reflow.md` P05.S01. pdfcpu joins a `/Contents` array with no separator, so `(A) Tj` + `ET` read as
  `TjET` and a trailing comment swallowed the next stream's first line — in seventeen readers and seven writers.
  One door, `pdfread.PageContent`, separates only where the join would fuse (0 of 77 real joins); the digest and
  the checker are named exemptions, guarded by an AST census.
- **[ADR-057 — a read compared with pdfcpu's own output reads pdfcpu's join](057-a-read-compared-with-pdfcpus-output-reads-pdfcpus-join.md)**
  — supersedes ADR-056's exemption list in part. The n-up note and tag carries compare a page with the form pdfcpu's
  `NUp` wrote from its OWN join; through the door a divided page failed the match and lost its notes and tags.
- **[ADR-058 — a signature is one record, and the library is joined to it by position](058-a-signature-is-one-record-and-the-library-is-joined-by-position.md)**
  — `PLAN-returned-document.md` P01.S01, supersedes ADR-051's join key. `sign.Revision` is the one home of who
  signed, how far and whether it is well-formed; the library's signers line up with the records by ordinal in
  the library's own enumeration, the certificate bag survives only as the per-position cross-check (an empty
  bag must mean not valid), and any disagreement blanks every fingerprint and sets `AddedAfter`. Two
  signatures sharing a bag are now each named. The sweep and its byte-range gate run before the library.
- **[ADR-059 — a document timestamp never bounds `AddedAfter`, and the refusal is the published answer](059-a-document-timestamp-never-bounds-addedafter.md)**
  — `PLAN-returned-document.md` P01.S02, /pending 661. The `/Fields` ByteRange walk is deleted: `AddedAfter` is
  measured over records that verified, are well-formed and are not document timestamps, because a stamp names
  nobody and anyone can obtain one over any bytes. `Status.Refused` names every refused record and
  `AddedAfterCause` says which fact set the bit; the zero-signer path is `Invalid` on a non-empty `/Contents`
  the library would have processed or the sweep refused. A stamp's imprint is never checked on the verdict path
  (the dispute surface's, on demand). One enumeration in `internal/sign`, two marked exemptions, guarded by an
  AST census whose bypasses are each driven red.
- **[ADR-060 — a signer is a well-formed record that is not a timestamp, and `State` is theirs](060-a-signer-is-a-well-formed-record-that-is-not-a-timestamp.md)**
  — `PLAN-returned-document.md` P01.S03, /pending 687, 737. `Revision.countsAsSigner` is the one predicate and
  `bounds` is built on it: a refused copy and a document timestamp are not in `Signers` and do not vote on
  `State`, so a copy no longer halts a ceremony or moves the next signature and a B-LTA document reads valid.
  Zero counted signers is `Invalid` where a checkable blob exists; `addedAfter` keeps the library's count; a
  join error excludes nothing. `Status.Timestamps` names each stamp; a refusal is shown, and `nib verify` exits
  2, whether or not it set `AddedAfter`.
- **[ADR-061 — the DHT keeps, and queries, only what the node-cache rule admits](061-the-dht-keeps-and-queries-only-what-the-cache-rule-admits.md)**
  — /pending 707, 743. One rule, `Server.scope` (`addrscope.Seed` in production), governs cache load, cache save
  and outgoing queries: the cache is merged not overwritten and keeps only nodes that answered nib's own queries,
  and nib's socket refuses a query aimed out of scope (a reply always goes). `OpenAdmittingLoopback` is the
  test-only widening, held by a census.
- **[ADR-062 — a signature nib could not check says why, and a signature nib made is read back](062-a-signature-nib-could-not-check-says-why-and-a-signature-nib-made-is-read-back.md)**
  — /pending 741, 747. `Status.Unchecked` names why a verdict rests on no checked signer (`hybrid-reference`,
  `unread`, `unreadable`, with `could-not-check`); `runSign`'s `signedAsIntended` reads the new signature back via
  the sweep and one PKCS#7 verify — +20–25% time and +50% memory at 100 MB, where a full `Verify` cost +230%.
- **[ADR-063 — a signature only one reader can see makes the verdict `Invalid`](063-a-signature-only-one-reader-sees-invalidates-the-verdict.md)**
  — /pending 749; supersedes ADR-062 in part. pdfcpu's population (it follows `/XRefStm`) is compared with the
  sweep's; a signature only pdfcpu holds makes `State=Invalid` with `Unchecked` named, on the signer path too.
- **[ADR-064 — a stream is decoded within what is left of its budget, at one door, and page content is bounded where pdfcpu decodes it](064-a-stream-is-decoded-within-what-is-left-of-its-budget.md)**
  — /pending 748. `pdfread.DecodeWithin` caps every budgeted decode during the decode; both page-content joins stop
  at 512 MiB; pdfcpu's optimize pass is estimated only where it decodes page content (`passDecodesPageContent`) and
  only when a stream is named twice, then decodes once. Declared gap: distinct streams, bounded by file size.
- **[ADR-065 — a per-page loop reads the pages from one walk of the tree](065-a-per-page-loop-reads-the-pages-from-one-walk.md)**
  — /pending 753. `pdfread.Pages` answers what `PageDict` answers for every page from one walk, and falls back to
  `PageDict` per page wherever one walk cannot reproduce pdfcpu. Prepare on 7,059 pages: 50 s → 12 s.
- **[ADR-066 — nib carries a patched `digitorus/pdf`, and the patch is its object-stream lookup alone](066-nib-carries-a-patched-digitorus-pdf-and-the-patch-is-its-object-stream-lookup.md)**
  — /pending 758; supersedes ADR-041's refusal of option A in part. `third_party/digitorus-pdf` differs from v0.1.2 in
  `read.go` only: each object stream decoded and its header lexed once per `Reader`, lazily, so nothing past the member is
  reached. One declared divergence (a backward `/First` resolves). `libraryLookupCost` re-fitted; census 3.26 s → 0.49 s a pass.
- **[ADR-067 — the patched object-stream reader refuses what it cannot bound](067-the-patched-reader-refuses-what-it-cannot-bound.md)**
  — /pending 759, 760; supersedes ADR-066's "one divergence". Member reads are bounded by what the stream decoded and a
  stream by 64 MiB, refused as `lookup-cost`; the reader is fuzzed against an unchanged v0.1.2 kept in testdata.
- **[ADR-068 — the patched library also patches its lexer](068-the-patched-library-also-patches-its-lexer.md)**
  — /pending 761; supersedes ADR-066's read.go-only scope and ADR-067's "the gate covers Verify" in part. pdfcpu read
  every endless-loop shape and each took the process on all five paths; `lex.go`'s readArray refuses `endobj`, the
  object-stream view refuses reads past its end, and pdfcpu's gate is described as keeping out what it cannot read.
- **[ADR-069 — the reference door mirrors pdfcpu's unguarded recursion](069-the-reference-door-mirrors-pdfcpus-unguarded-recursion.md)**
  — /pending 764; extends 675's `/UseCMap` check. One walk before the validator over the edges pdfcpu follows without
  a guard, refusing a loop (fatal stack overflow), more paths than the budget (sharing is walked once per path and per
  page), and depth; objects pdfcpu marks first stop the walk. 0 of 333 real documents refused; 1.6% of a read.
- **[ADR-070 — the patched reader refuses an indirect object-stream key](070-the-patched-reader-refuses-an-indirect-object-stream-key.md)**
  — /pending 768; supersedes ADR-067's "declared, not charged" in part. An object stream whose `/Type`, `/N` or
  `/First` is a reference compounded per level; the reader refuses it (NOTICE.nib divergence 5), so the ungated
  `HasSignatureBlob` (712, decided C) needs no gate for it. Verified by review only.
- **[ADR-071 — text that moves takes what is anchored to it, and its structure, or refuses](071-text-that-moves-takes-what-is-anchored-to-it-or-refuses.md)**
  — PLAN-text-reflow P07. A flow's anchors are chosen from the original page and applied by identity; a flow leaves a
  page only past its margin; a carried paragraph takes its marked content and element (MCR in place of the kid); the
  write half writes nested `/ParentTree`s (reversing its blanket refusal, 7 of 14 real documents); one `/StructParents`
  reader.
- **[ADR-072 — a refusal about a document is a 422 naming its cause, and a fact about returned bytes rides in a header](072-a-document-fact-refusal-is-a-422-and-a-returned-bytes-fact-rides-in-a-header.md)**
  — PLAN-returned-document P02.S03. 409 stays ADR-004's "not that document" (it reconciles the tabs); a contents
  refusal is 422 + `{cause}`; facts about returned bytes ride in one JSON header, lists capped; a malformed parameter is
  400 after normalisation.
- **[ADR-073 — a copy kept when you signed is opt-in, named by one door, and its failure refuses the signing](073-a-copy-kept-when-you-signed-is-opt-in-named-by-one-door-and-its-failure-refuses-the-signing.md)**
  — PLAN-returned-document P04.S01. Off at every opening, with an unencrypted-on-disk disclosure; the exact signed
  bytes, durable at 0600, written before they are sent, a failed write a 500 `copy-not-kept` that refuses the signing;
  `kept_<slug>_<ts>-<8hex>.pdf`, a grammar no other `~/nib/signed` writer produces, named only through `keptPathFor`;
  the name's digest is never evidence.
- **[ADR-074 — the accessibility checker reads every resource the file binds, never pdfcpu's pruned set](074-the-checker-reads-every-resource-the-file-binds.md)**
  — `/pending 782`. pdfcpu's per-page resource step pruned by an undecoded name scan and deleted the resource `/X#30`
  draws; the checker turns it off, keeps the inheritance half as `pdfread.InheritResources`, keeps form/font fusion, and
  decodes every content name through `nameKey`.
- **[ADR-075 — the PDF/UA label needs every font embedded](075-a-label-needs-every-font-embedded.md)**
  — /pending 820; extends ADR-033, whose five refusals become six. A Markdown conversion that degraded to the Base-14
  core fonts (the faces could not be installed) fails 7.21.4.1 and is not the conversion veraPDF measured; `LabelUA`
  refuses it as `ErrUAFontNotEmbedded`, asked of the bytes through `nonEmbeddedFonts`.
- **[ADR-076 — the spoken check's verdict crosses the wire](076-the-spoken-checks-verdict-crosses-the-wire.md)**
  — /pending 802; ALPN `nib/3` → `nib/4`, extends ADR-028. After its gate each side sends a one-byte verdict (one code
  for decline and timeout) and a confirming side waits for the peer's before any document byte; a rejection arrives as
  `p2p.ErrPeerDidNotConfirm`, never a transport loss, so it is no longer re-raced. Read concurrently with the local gate
  and lingered on by the decliner, because a QUIC close destroys an unread frame.
- **[ADR-077 — the reference door bounds depth through the edges pdfcpu guards, too](077-the-reference-door-bounds-depth-through-guarded-edges.md)**
  — /pending 803; extends ADR-069. A loop-free chain of form XObjects passed the door whole (it stops at guarded
  objects) and 700,000 links overflowed pdfcpu's validator stack, fatally. A depth-only pass over guarded and unguarded
  edges, SCC-weighted as an upper bound over pdfcpu's map order, refuses past 8,192 as `ErrReferenceDepth`.
- **[ADR-078 — Complete & sign offers the kept copy, in its banner](078-complete-and-sign-offers-the-kept-copy-in-its-banner.md)**
  — /pending 814; supersedes ADR-073 decision 1's "Complete & sign offers no tick". The recipient's tick sits in the
  signing banner beside both of Complete & sign's buttons, off at every opening, its disclosure read from the Finalize
  modal's; the request carries `keep` as the modal's does and a `copy-not-kept` refusal is worded by the one
  `keptRefusal`. The CLI still offers none.
- **[ADR-079 — a stamp leaves a turned page where it was, and a flag needs no anchor while every rewrite keeps its place](079-a-stamp-leaves-a-turned-page-where-it-was-and-a-flag-needs-no-anchor.md)**
  — /pending 457. No content anchor in `NibFlags`: every route that commits a rewrite is classified for its flags and
  every keeps-geometry rewrite is driven over flagged documents. That census found pdfcpu's stamp turning a turned page
  about the origin, so a page whose box does not start there left its box on OCR, bake, watermark and page numbers;
  `stampInPlace` is now the one door every pdfcpu stamp runs through, turning about the box's corner.
- **[ADR-080 — a record is checked by the digest rule it names, and rule 5 covers what the reader sees](080-a-record-is-checked-by-the-digest-rule-it-names.md)**
  — /pending 718, 719, 720, 578, 616; supersedes ADR-013's "a coverage change reads as tampering" and ADR-056/057's
  exemption list in part. `ContentDigestVersion` 4 → 5, and rule 4 is still COMPUTED: every comparing site calls
  `ceremony.DocumentHashFor`, under the record's signed `DigestVersion`, so a bump no longer halts a ceremony in
  flight. Rule 5 joins at token boundaries, hashes a reached page as its position, reads effective (inherited)
  geometry and resources, and covers `/OCProperties`, `/OpenAction`, `/AA`, `/Names /JavaScript`, `/UserUnit`. The
  checker reads `pdfread.PageContent` because veraPDF separates an array's streams (measured).
- **[ADR-081 — a cyclic component is charged by its guarded targets and its unguarded path](081-a-cyclic-component-is-charged-by-its-guarded-targets-and-its-unguarded-path.md)**
  — /pending 803's regression; supersedes ADR-077's `((n+2)/2)²` in part. That charge was the worst split of n, so it
  refused 2,000 forms naming their own dictionary (2,000 levels) and passed a pattern/form shape pdfcpu walks k(k+1)/2
  deep. A component is now (g+1)·l — guarded targets inside it, longest unguarded path — measured at ~1,081 bytes of
  stack a level on all three shapes; the 8,192 bound stays, ~60× under the usable stack. An indirect dictionary of
  guarded entries is a node of its own and no level, so sharing one is 2n edges, not n² (22 s → 29 ms at 4,000 forms).
- **[ADR-082 — no reader of a PDF is handed to pdfcpu; its reader-taking `api` functions are restated in `pdfread`](082-no-reader-of-a-pdf-is-handed-to-pdfcpu.md)**
  — /pending 716, 717; supersedes ADR-055 decision 1 in part. `pdfread.Reader` handed pdfcpu a reader and the `api`
  function ran its own optimize pass unbudgeted (every one past 30 s on the 400-form chain). Each is restated over
  `Validated`/`ReadOptimized` (`apiread.go`); `MergeRaw`'s closing pass is budgeted, so exhibits skip rather than refuse;
  the guard bans every reader-taking `api` function read from pdfcpu's source, so where a reader was built is moot.
- **[ADR-083 — a PDF/A identification survives only what nib verified, through ADR-032's door](083-a-pdfa-identification-survives-only-what-nib-verified.md)**
  — /pending 641; extends ADR-032, supersedes ADR-082 in part. `pdfaid` is dropped by the one door that drops
  `pdfuaid` (measured: `Rotate` kept it on both PDF/A writers' output); `PreparePDFA` and `ConvertPDFAGhostscript` are
  its writing doors. `Encrypt`/`RemovePassword` now rewrite through `rewriteWithConf`, and the census refuses a row
  that changes a document and is asked by no drive.
- **[ADR-084 — pdfcpu's page operations are handed separated contents, and the n-up carries read the door](084-pdfcpus-page-operations-are-handed-separated-contents.md)**
  — /pending 728; supersedes ADR-057. pdfcpu's n-up, resize and cut wrote their own bare join of a divided page, so its
  text became the unknown operator `TjET`; `pdfread.SeparateContents` puts a `\n` stream wherever the door separates,
  before every such call (census-guarded), so the carries read the door again. The census also sees `/Contents` key
  reads (`resourceprune.go` was invisible), and the door decodes a repeated stream once.
- **[ADR-085 — a launch into a windowless Nib is a new session, and what was open is remembered by path](085-a-launch-into-a-windowless-nib-is-a-new-session.md)**
  — a launch inside the 10 s exit grace was handed to the old process and reopened everything the closed window held.
  A hand-off that cancels a grace now closes those documents; a reload keeps them. The open paths are recorded in the
  vault when the last window goes and on Quit, and *Resume last session* reopens them.
- **[ADR-086 — a launch into a running Nib is a tab in the window that is already open](086-a-launch-into-a-running-nib-is-a-tab-in-its-window.md)**
  — the open window could not hear a hand-off, so every launch made another window showing everything. The hand-off is
  pushed on the window stream and the launch opens a window only when none has it; launches that start together become
  one Nib; `?open=` is spent once; a session's end clears its locked queue. A covered window is raised on X11 when a
  helper exists and marks its title otherwise.
- **[ADR-087 — the bar is icons, and Undo and the page position are back in it](087-the-bar-is-icons-and-undo-and-the-page-are-back-in-it.md)**
  — supersedes ADR-024's removal of Undo/Redo and Previous/Next. Every bar control is an icon whose word stays in the
  markup (hidden in the bar, shown in ⋯ More); Zoom is its own group with the level shown; one group appears only
  while a tool is armed; the fold ladder is re-measured.
- **[ADR-088 — where things are on a page is read from what the page draws](088-the-page-map.md)**
  — field detection scanned pixels and search-redaction estimated glyph positions; neither was measured. `pdfops.MapPage`
  gives each rule, box, glyph boundary and existing field in displayed-page fractions, and `build/accuracy.sh` scores
  detection and redaction against it on a local corpus (baseline: 61% of real fields found, 27% of proposals on labels).
- **[ADR-089 — a field is read from the lines the page draws](089-fields-are-read-from-the-lines-the-page-draws.md)**
  — extends ADR-088. `proposeFields` reads cells, lines to write on, underscore blanks and squares from the page map,
  and the picture-based detector adds only where the map proposed nothing. Real fields found 62.9% → 91.2% (well
  placed 56.0% → 84.5%); the harness's "found" and "on a label" measures are corrected in the same step.
- **[ADR-090 — a search match is boxed from its own glyphs](090-a-search-match-is-boxed-from-its-glyphs.md)**
  — extends ADR-088. `matchesInMap` boxes a search-redaction match from the map's glyph boundaries; `placeMatches`
  lets that box replace the estimate only when it holds the estimate's centre, so a match the map did not place is
  never dropped for a neighbour's sake. Overreach 2.6 → 0.37 glyph-widths; a neighbouring glyph taken 72% → 3.7%.
- **[ADR-091 — an OCR word is redacted out to the next word](091-an-ocr-word-is-redacted-out-to-the-next-word.md)**
  — supersedes ADR-090 §4 for hidden text. Nib's stamped OCR word is a median 0.72 of the scanned word's width, and a
  search-redaction on an OCR'd scan left the word's end uncovered in 30 of 40 searches. A hidden run is read as
  stretching to the next hidden run on its line, at most 2.5×: 0 of 40, and 0.5% of 2,995 words.
- **[ADR-092 — an OCR word is stamped to its scanned box](092-an-ocr-word-is-stamped-to-its-scanned-box.md)**
  — step six of ADR-088; closes ADR-091's "the stamp is still narrow" and narrows its reading to a SHORT stamp. pdfcpu
  places a word at unit scale and a whole-point size, so the fit is multiplied into the `cm` it wrote: the advance
  across the box, the glyphs' own ink on its top and bottom. Width ÷ ink 0.72 → 1.00, in Nib's map and in poppler.
- **[ADR-093 — a fitted OCR word is boxed by its ink](093-a-fitted-ocr-word-is-boxed-by-its-ink.md)**
  — extends ADR-092 and ADR-090. The map gave a fitted word the line's reach (a full size up, a quarter down), 1.65
  times its ink, and a redaction reached the line above; it is now boxed by its own glyphs' ink, which is the scanned
  box. Part of a right-to-left OCR word takes the whole word: the stamp runs from the left, the scan from the right.
- **[ADR-094 — a page that already has a text layer is not OCR'd again](094-a-page-with-a-text-layer-is-not-ocrd-again.md)**
  — a second OCR stamped every word twice. One rule (`pdfops.PagesWithTextLayer`), applied by the route whatever it is
  sent and asked by the window first (`GET /api/ocr/pages`), so no recognition pass is spent. Replacing a layer is the
  declared gap.
- **[ADR-095 — a match that wraps a line is found, and an estimate is drawn on its own line](095-a-match-that-wraps-a-line-is-found-and-an-estimate-is-drawn-on-its-own-line.md)**
  — extends ADR-090 and closes its declared gap. Both readings searched a row at a time, so a name split over a line
  end was found by neither; `wrappedMatches` is the one door across a line end. The estimate drew every match at its
  row's first baseline, and a row can hold two: the four words ADR-090 could not explain were estimates set 4.5–6pt high.
- **[ADR-096 — a white rectangle is the ground under a blank](096-a-white-ground-is-a-blank.md)**
  — extends ADR-088/089; supersedes ADR-088 §3 for white rectangles. A designer-made form lays a white rectangle under
  each blank, and the map dropped them and then refused the page as shaded; they are now kind `white`, `Filled` means
  a colour, and a line just under another closes it. Found 91.2% → 98.5%, well placed 84.5% → 98.2%. Nothing built
  for symbol-font checkboxes: the corpus has none (`fda-135045`'s are bullets).
- **[ADR-097 — a right-to-left OCR word is set where its letters are](097-a-right-to-left-ocr-word-is-set-where-its-letters-are.md)**
  — extends ADR-092/093; supersedes ADR-093 rule 5 for a Hebrew word written this way. The word is set last letter
  first inside `/ReversedChars`, as print sets it: poppler and pdf.js had been reading the old stamp backwards. Part of
  a Hebrew word is boxed by its glyphs; Arabic stays whole (its letters are printed joined). pdf.js's span is the
  line's em box, not a fault of the fit: nothing is built in the stamp for it.
- **[ADR-098 — print is boxed by the ink its font's own glyphs reach](098-print-is-boxed-by-the-ink-its-fonts-own-glyphs-reach.md)**
  — extends ADR-093 to print. A search-redaction's box was a line's reach, and took the tails of the line above for
  774 of 6,490 corpus words. A run now carries its own ink where an embedded TrueType program says what it is — the
  run's own glyphs where a code is a glyph number, else every glyph of the program and only to tighten. Descriptors
  and a constant were refused by measurement. 774 → 399, ink outside a box 0 → 0. `build/accuracy.sh` gains the
  vertical-reach column that measured it. CFF and Type 1 programs are the declared gap.
- **[ADR-099 — faint print in a blank is a hint, not a label; and a choice word is placed on its own baseline](099-faint-print-is-a-hint-and-a-choice-word-is-placed-on-its-own-baseline.md)**
  — extends ADR-088/089/095/096. The map says which print is faint (`MapText.Faint`, a fill at least 0.7 light and not
  white); a hint stands in no blank's way and two or more set apart divide it (`byHints`) — the 1040's six date fields.
  The choice detectors drew at `row.y`, ADR-095's defect in code it did not touch: each word now carries its own baseline.
- **[ADR-100 — a search that did not look across every line end says so](100-a-search-that-did-not-look-across-every-line-end-says-so.md)**
  — extends ADR-095. The chains `wrappedMatches` searches are cubic in stretches per line and none can be dropped
  without changing what is found, so they are bounded: `WRAP_BUDGET` 200,000 a call, three-line chains left out first,
  and the user is told which page ("check by eye") — a redaction search must never read as complete when it was
  not. The function was also rewritten for cost with its first version kept as the test's oracle (200 × 20: 2.2 → 1.3 s
  unbounded; the densest real page 56 → 19 ms, 9,386 chains).
- **[ADR-101 — a text layer is replaced only when asked, and only where it is Nib's own](101-a-text-layer-is-replaced-only-when-asked-and-only-where-it-is-nibs-own.md)**
  — supersedes ADR-094's "a layer cannot be replaced" gap only. `replace` on `POST /api/ocr`, offered by the window as
  "Run OCR on them again?"; a word is Nib's when ALL of it is the stamp's shape (`ownOCRWords`) and a page when taking those
  words out leaves no invisible text; structure goes with the content or the page is refused; a signed document is
  refused; `GET /api/ocr/pages` says which pages are `own` by running the removal on a copy.
- **[ADR-102 — an update downloads to the browser's own folder, and nothing asks](102-an-update-downloads-to-the-browsers-folder-and-nothing-asks.md)**
  — supersedes ADR-039's "the client sends a destination folder" and its `~/nib` default only. ONE door, `downloadDir`:
  Nib's setting, else the folder set in the browser the window was opened in (`browser.Opened`; exactly the named keys
  of `Preferences` / `prefs.js`, as untrusted text), else the system Downloads folder, else `~/nib`; a folder that is not
  there is skipped, never created. The pill starts the download; the popup says "Downloading to <folder>".
- **[ADR-103 — an export with several formats is one button, and a document is closed on its tab](103-an-export-with-several-formats-is-one-button-and-a-document-is-closed-on-its-tab.md)**
  — supersedes ADR-022's "Close Document" card and ADR-037's "the close controls keep the appear-at-two threshold" only.
  The format is chosen on the Save dialog's Format line (`openSaveAs`'s fourth argument; the bytes are the SELECTED
  format's, made at Save from what was captured at the press); never a per-format button or a dropdown in a card. One
  document closes with its tab's ×; Close all is the strip's SIBLING in `#tabrow`. PDF/A is in Save a Copy; the
  certificate is Secure's.
- **[ADR-104 — a menu entry that holds settings or a workflow opens a page with its own tab](104-a-settings-entry-opens-a-page.md)**
  — supersedes ADR-025's "its items as sidebar cards" and ADR-036's "a Main menu card" only. An entry
  (`.tbgroup[data-entry]`, one button) opens a `.apppage` in the main area with a tab in `#tabstrip`; it does not expand
  and it is not a popup. A page is NEVER a `view`: `openAppPages` / `activeAppPage` sit beside `views`, and Close all,
  `several` and `anyDoc` count documents only. `syncMainArea` is the one writer of what the main area shows (viewer,
  sheet or page); `docShowing()` is the one answer to "is a document on screen", so its controls are inert under a page.
  A page is registered in markup alone (`data-apppage`). About still opens its dialog (a page since ADR-108).
- **[ADR-105 — configuration and wizards open pages; actions on the open document stay in the menu](105-configuration-and-wizards-open-pages-actions-on-the-document-stay-in-the-menu.md)**
  — extends ADR-104; supersedes nothing. The test for ANY menu entry: something you set up or are led through opens a
  page with its own tab; a tool or button that acts on the open document stays in the menu and expands there. In
  Signing: Simple Sign and the ceremony's explanation are pages (`#signingStepsPage`, `#signingCeremonyPage`); Place
  Signing Flags and Send & Receive are unchanged, and the mode still lands on Flags and opens no tab. `appPageShow`
  mirrors `appPageLeave`; a step that leads to a tool for the document leaves the page; a tool in the menu beside a
  page takes the screen back (`setMarkerMode`); a page says when an Advanced feature is off (`data-adv` /
  `data-advoff`); a hidden menu's pages close. Remainder: the live ceremony panel and the two sheets are not pages.
- **[ADR-106 — a command runs the prerequisite the app can perform](106-a-command-runs-the-prerequisite-the-app-can-perform.md)**
  — extends ADR-009, ADR-001, ADR-094 and ADR-101. A command that needs a step the app can do does it first, visibly,
  through ONE door per prerequisite, and continues: `ensureText(owner, pages)` reads exactly the pages the server calls
  `unread` (`GET /api/ocr/pages`: no text set, not blank, no layer) for Read aloud, the table export, Reflow, the
  redaction search and the text export; `detectFields()` for Save as fillable form…; `openFirst()`; `openPeers(then)`.
  Never automatic: anything destructive, replacing a layer, a signed document without asking, a sign-locked one at
  all, anything that is the user's choice (the app takes them to it). A read stops when its view is no longer in
  front; a search that did not read a scan NAMES the pages it did not search. The OCR button is unchanged.
- **[ADR-107 — the pages share one tab, and opening another replaces what it shows](107-the-pages-share-one-tab.md)**
  — supersedes ADR-104's "a tab of its own" / "several pages can be open" and ADR-105's "with its own tab" only. At
  most ONE app page is open, in one `.pagetab` after the documents' — Settings and Signing pages take turns in it.
  `openAppPage` replaces what `openAppPages` holds (it never holds two; nothing pushes to it) and the tab is rebuilt
  where it was, named for the page showing. The replaced page is left ONCE by the usual door (`showAppPage` →
  `appPageLeave`) if it was in front, and not again if it was behind a document — `openAppPage` adds no leave call.
- **[ADR-108 — About is a page like the other eight, and its two documents open in place](108-about-is-a-page-like-the-other-eight.md)**
  — supersedes ADR-104 §9's "About opens the About dialog" only. `#settingsAboutPage` is registered in markup like
  every page; `#aboutModal` is gone. `#aboutMain` is still what `TestAboutCopyContainsTrustClaims` reads, from its
  opening tag to `#aboutDocs`' — keep both ids in that order. The licence and the notices open IN PLACE under their
  buttons (`aria-expanded`), fetched only when asked for and written as text; no swapped view, no Back. The
  dialog-focus tier's fixture is the profile editor.
- **[ADR-109 — Toggle Features is one page of three sections](109-toggle-features-is-one-page-of-three-sections.md)**
  — supersedes ADR-036's "its own card/page" for Main menu, ADR-104's nine entries and ADR-107's Settings order only.
  Updates, Advanced features and Main menu are three SECTIONS of `#settingsFeaturesPage`, each with its own heading
  and lead — never one list of boxes, because an Advanced box stops a feature and a Main menu box only hides a tab.
  `applyAdvanced` and `applyModeVisibility` stay two mechanisms. Settings is seven entries. Everything that points
  at a switch says *Toggle Features* (`goCard` finds an entry by its text).
- **[ADR-110 — File and Mark Up are always in the menu](110-file-and-mark-up-are-always-in-the-menu.md)**
  — supersedes ADR-036's "any main-menu tab" and "Settings is the one exemption" only. File, Mark Up and Settings
  cannot be hidden: no box, the route answers 400, and a vault that already names one is read through
  `shownHiddenModes` and through the window's "hideable only if it has a box" — both halves, no migration.
- **[ADR-111 — Toggle Features is three collapsible cards, in an order](111-toggle-features-is-three-collapsible-cards-in-an-order.md)**
  — supersedes ADR-109 §2's `h3.pagesection` and its order only. Main menu (open at first), Advanced features,
  Updates — each a native `<details class="setcard">` whose summary says what it holds; inside, the tabs in menu
  order and the networked features nearest reach first. Each card keeps its own sentence about what off means.
  A link to a switch opens its card (`goFeature`).
- **[ADR-112 — Page Functions is always in the menu](112-page-functions-is-always-in-the-menu.md)**
  — supersedes ADR-110's count only. Four tabs cannot be hidden: File, Mark Up, Page Functions (`edit`), Settings.
  Same mechanism: no box, 400, and a stored list filtered on both sides.
- **[ADR-113 — the invitation field goes with the ceremonies switch, and a hidden invitation is not sent](113-the-invitation-field-goes-with-the-ceremonies-switch.md)**
  — Send & Receive's *Ceremony invitation* field and its disclosure are `data-adv="ceremony"`; `armRecv` sends an
  invitation only while `advanced.ceremony`, because a hidden input keeps its text.
- **[ADR-114 — a file derived from veraPDF's source says so, and takes its MPL-2.0 option](114-a-file-derived-from-verapdfs-source-says-so.md)**
  — a non-test Go file that names a veraPDF `.java` file or says it transcribes/ports one starts with
  `// SPDX-License-Identifier: MPL-2.0 OR AGPL-3.0-only`; measured behaviour earns no header. The notices' `## veraPDF`
  section lists the headed files from the generator's own grep. `TestEveryFileDerivedFromVeraPDFSaysSo`, both directions.
- **[ADR-115 — the checker reads a mistyped text entry itself, set aside for pdfcpu's validator only](115-the-checker-reads-a-mistyped-text-entry-itself.md)**
  — extends ADR-052. A non-string `/Lang` (catalog), or `/Lang`, `/Alt`, `/ActualText`, `/E` (structure element), is
  removed for `api.ValidateContext` and put back (`pdfread.validated`'s `aside`; `setAsideMistypedText`), checker only.
  `/ActualText` is a string OR a name (`d.actualText`); the other three a string only. 62 documents agree with veraPDF.
- **[ADR-116 — the checker carries two fonts across pdfcpu's validator](116-the-checker-carries-two-fonts-across-the-validator.md)**
  — extends ADR-115, whose `setAsideMistypedText` is now `setAsideForValidator`. An inline Type 3 font (dropped) and
  a `/FontFile3` with a non-name `/Subtype` (font dropped, or document refused) are set aside for the validation and
  put back (`fontsTheValidatorLoses`). An inline font answers as its indirect twin does.
- **[ADR-117 — the checker reads a Type 0 font with the CMaps pdf.js ships, where they read as veraPDF's do](117-the-checker-reads-a-type-0-font-with-the-cmaps-pdfjs-ships.md)**
  — extends ADR-052. `internal/cmapres` carries byte-identical copies of 53 of pdf.js's `.bcmap` tables and writes each
  out as a CMap program `fontcode` reads like an embedded one: 49 predefined CMaps (codespace and CIDs) and four
  `Adobe-<ordering>-UCS2` CMaps (a CID's text, where the font has no `/ToUnicode` entry). They are another version
  than veraPDF's own files, so a table is carried only where it reads as veraPDF's does: ten predefined CMaps are
  not, 95 CIDs in three runs (`ucs2Gaps`) refuse, and `Adobe-KR-UCS2` is not among them.
- **[ADR-118 — Colours is a row of Appearance](118-colours-is-a-row-of-appearance.md)**
  — supersedes ADR-109's seven entries only. Settings is six: Appearance, Read Aloud, Toggle Features, Identity & Keys,
  Vault, About. Appearance holds *Theme* and *Sidebar colours* as two named rows; no cards.
- **[ADR-119 — a cell's headers are named by element, and one door writes a table attribute](119-a-cells-headers-are-named-by-element-and-one-door-writes-a-table-attribute.md)**
  — `withTableAttribute` writes Scope, ColSpan, RowSpan and Headers, copy-on-write. A headers edit names `TH` elements
  of the cell's own table; nib allocates a missing `/ID` and enters it in the `/IDTree`. A span of 1 is written, an
  empty one removed; a cell edit does not judge the table.
- **[ADR-120 — tags are removed only when asked, and whole](120-tags-are-removed-only-when-asked-and-whole.md)**
  — `RemoveStructure` behind `tagwrite.Remove`: every MCID bracket in pages and forms, the tree, `/MarkInfo` and every
  `/StructParents`/`/StructParent` go together; an artifact stays. Proposing never removes. An annotation's appearance
  stream is the declared gap.
- **[ADR-121 — a table is proposed from the rules the page draws, regular grids only, nested in the proposal](121-a-table-is-proposed-from-the-rules-the-page-draws-regular-grids-only-nested-in-the-proposal.md)**
  — `ruledGrids` over the page map's shapes: a regular ruled grid of two rows and two columns or more is `Table` → `TR` →
  `TH`/`TD`, each element naming its `parent`; a grid with a merged cell is reported and left as paragraphs; text with no
  rules is never a table. A table is reviewed whole, and a `TH`'s scope goes through `withTableAttribute`.
- **[ADR-122 — a figure is proposed for an image the page draws, and is written only with a description](122-a-figure-is-proposed-for-an-image-the-page-draws-and-is-written-only-with-a-description.md)**
  — one `Figure` for each image XObject or inline image in the page's own content, from the same read that finds
  the rules; not for one in a form, under 8pt, already an artifact, or turned. A review keeps it with an `alt` or
  ignores it; the commit brackets the image's operator and writes `/Alt`. An inline image is bracketed with its
  `q … cm … Q` (`drawingBrackets`), because pdfcpu ends one only at `EI` then `Q`. Painted paths stay artifacts.
- **[ADR-123 — a ruled grid is a table only with a quarter of its cells filled](123-a-ruled-grid-is-a-table-only-with-a-quarter-of-its-cells-filled.md)**
  — supersedes one clause of ADR-121 ("a grid that holds no text" is not read). Of 31 tables proposed on the
  local corpus about 23 are tables, 5 are form boxes and 3 are near-empty worksheets; the rule drops the three
  and says nothing on their pages. The form boxes stay with the reviewer's *Not a table*.
- **[ADR-124 — a tag is created empty, and deleted without its content](124-a-tag-is-created-empty-and-deleted-without-its-content.md)**
  — `create` and `delete` join the tree editor's batch. A created element is a grouping element placed by the
  one rule a move places by. A delete hands the element's kids, `/ParentTree` slots and annotation entry to its
  parent, changes no content stream, and writes a page onto whatever took its page from the deleted element.
  Refused: a top-level element holding content, the tree's last element, an element inside an inline one. A
  move names the root as -1.
- **[ADR-125 — a region of a page is tagged from what no element owns](125-a-region-of-a-page-is-tagged-from-what-no-element-owns.md)**
  — `region` joins the tree editor's batch: one new element owning every unowned piece of a page centred in a
  rectangle (or in any of `Pieces`), given as fractions of the displayed page — text runs, images and painted
  paths, bare or inside an `/Artifact` sequence. A bare piece is bracketed at its own operator; an artifact
  sequence taken whole has its opener rewritten, and part of one is refused. `GET /api/tags/untagged` and
  `nib tag untagged` list what a page draws that no tag owns. This is where a drawn graphic becomes a Figure.
  The region is chosen from a list, not by dragging.
- **[ADR-126 — an inline tag is given a number, not an address](126-an-inline-tag-is-given-a-number-not-an-address.md)**
  — `promote` joins the tree editor's batch and names no element: every element written inline becomes an object
  of its own, in place and in order, with the `/P`, the kids' `/P` and the `/ParentTree` slots a reference makes
  sayable — a slot only where it is null or absent, a row grown only to 65,536. A tree with none is refused. The
  defects the checker could not name of an element with no number are not blamed on the promotion; a null slot
  it should have filled is. The editor shows an inline tag one line and one button, *Make inline tags editable*.
  No producer in the local corpus writes one (0 of 316 tagged documents).
- **[ADR-127 — the role map is published, and a custom type maps only to a standard one](127-the-role-map-is-published-and-a-custom-type-maps-only-to-a-standard-one.md)**
  — the tree's answer carries `roleMap` (name, target as written, the standard type it reads as, how many tags
  carry it), and `rolemap` sets, replaces or removes one entry. The target is always a standard type, so no
  chain or loop can be written; a standard type is never the name; a mapping is not removed while tags use it.
  Names are stored as pdfcpu reads them — never escaped by hand. A *Role map* section in the panel, a native
  details, a button per change.
- **[ADR-128 — a launch believes only an instance that proves the token](128-a-launch-believes-only-an-instance-that-proves-the-token.md)**
  — the instance probe is a challenge and a response: a nonce and an HMAC proof each way, never the token on
  the wire; anything else on the port is gone and is handed nothing. A record without `challenge` is probed
  the old way, for the length of an upgrade.
- **[ADR-129 — a font the validator takes out is put back for the write](129-a-font-the-validator-takes-out-is-put-back-for-the-write.md)**
  — pdfcpu's relaxed validator empties or re-points a `/Font` entry it cannot validate and every rewrite then
  dropped the font; `pdfread.Write` is the one door to pdfcpu's writer and restores the entry first, for the
  write only. `ContentDigestVersion` does not move, and such a font still hashes as `#nil`.
- [ADR-130](130-a-node-is-admitted-to-the-dht-table-only-for-answering-us.md) — **a node is admitted to the DHT
  table only for answering us**
  — the library starts every traversal from its table and adds whoever queries it, so one query before the first
  bootstrap became the whole starting set; every inbound query is restated read-only (BEP-43), and the cache
  save, the seed sample and the address probe read the table through `answeredNodes`.
- **[ADR-131 — a merge may not reveal what a merged document hid](131-a-merge-may-not-reveal-what-a-merged-document-hid.md)**
  — a merge kept only the first document's `/OCProperties`, so a later document's hidden layer was drawn
  (and a redaction of page 1 revealed one on page 2); `pdfread.UnionOptionalContent` joins each later
  document's groups to the host's in the state their own `/D` gave them, from both merge loops.
- [ADR-132](132-print-in-a-cff-or-type-1-font-is-boxed-by-its-charstrings-own-points.md) — **print in a CFF or
  Type 1 font is boxed by its charstrings' own points**
  — extends ADR-098: `fontinkcs.go` runs Type 2 and Type 1 charstrings for each glyph's vertical extent, a second
  reading beside the checker's; a font is vouched for whole or gives no ink. A box reaching the line above
  399 → 132 of 6,490 words, ink outside a box 0.
- [ADR-133](133-a-launch-ends-the-session-only-after-a-grace-older-than-a-reconnect.md) — **a launch ends the
  previous session only after a grace older than two reconnects**
  — amends ADR-085 decision 1: a grace also runs for a stream reconnect or a reload, and a launch landing in it
  closed every document under a window still on screen.
- [ADR-134](134-the-windows-arm-names-quic-exactly-when-it-carries-an-invitation.md) — **the window's arm names
  QUIC exactly when it carries an invitation**
  — an absent transport is TCP and a TCP ceremony arm publishes nothing, against the form's own disclosure; a plain
  LAN arm stays TCP and there is still no transport control.
- [ADR-135](135-the-convener-signs-their-own-turn-through-one-local-route.md) — **the convener signs their own
  turn through one local route**
  — the hop targets the next signer, so at the convener's own turn no route the window calls signed;
  `POST /api/ceremony/sign-turn` is a hop with the dial taken out, offered as *Sign now* on the rail.
- [ADR-136](136-an-associated-file-only-af-reaches-is-refused-at-the-write-door.md) — **an associated file only /AF reaches is refused at the write door**
  — pdfcpu's writer carries the `/AF` key and not the file; `pdfread.Write` refuses such a document (422 `associated-file`) instead of deleting the file on every save.
- [ADR-137](137-a-standard-types-mapping-can-be-removed-and-a-type-picked-is-the-type-read.md) — **a standard type's mapping can be removed and never set, and a type picked for a tag is the type read**
  — amends ADR-127: `rolemap` may remove a mapping whose name is a standard type; retype, create and region refuse a standard type the role map sends elsewhere.
- [ADR-138](138-a-carried-tree-follows-page-order-for-a-selection-never-for-an-imposition.md) — **a carried tree follows page order for a selection, never for an imposition**
  — a reordered document's tags read in the order its pages come out; a booklet's stay in the source's order, and a tree that was not in page order is left alone.
- [ADR-139](139-print-in-an-unembedded-standard-font-is-boxed-to-the-top-of-adobes-box.md) — **print in an unembedded standard font is boxed to the top of Adobe's box for it**
  — extends ADR-098/132: a simple font with no program, named as a Core text font, tightens the top of the box to the font's FontBBox; per-glyph bounds were refused by measurement — they leak under a substitute.
- [ADR-140](140-a-returned-document-is-what-was-sent-plus-one-signature-and-ends-there.md) — **a returned document is what was sent plus one signature, and ends there**
  — supersedes ADR-060 §Consequences for a RETURNED document only: `returnedWithOneSignature` is the one door for `Initiate` and `Carry`; all three `AddedAfter` causes are refused, and a carry goes only to the roster's next signer.
- [ADR-141](141-nib-checks-at-most-64-signatures-on-one-document-and-says-so-past-that.md) — **Nib checks at most 64 signatures on one document, and says so past that**
  — the library's cost is records × signed bytes; the ceiling counts only records the library processes, refuses the document whole with `Unchecked: too-many-signatures`, and makes a cross-record total redundant.
- [ADR-142](142-nib-carries-a-patched-pdfsign-and-the-patch-is-one-buffer-per-signature.md) — **Nib carries a patched pdfsign, and the patch is one buffer per signature**
  — `third_party/digitorus-pdfsign` via `replace`, differing from upstream in `verify/signature.go` and `verify/verify.go` only; allocation per signature 6-7× the file → 1.0-1.3×, held by a root guard and an allocation test.
- [ADR-144](144-removing-an-authorized-key-replaces-the-vaults-content-key.md) — **removing an authorized key replaces the vault's content key**
  — every remaining slot is re-sealed from its stored public key, the staged file is opened with the new key before the rename, and a generation in the envelope (no format change) stops a stale process writing its old slots back; nothing already copied is taken back.
- [ADR-143](143-rule-6-follows-every-kind-of-resource-a-page-binds.md) — **rule 6 follows every kind of resource a page binds**
  — `ContentDigestVersion` 5 → 6: the digest follows every kind in the effective resource dictionary, not a list; rule 5 is still computed for its records, rule 4 is retired, and a rule skew says which build is behind (wire codes 18, 19).
- [ADR-145](145-an-xfa-form-is-dropped-by-every-write-and-a-placeholder-is-not-written.md) — **an XFA form is dropped by every write, and a placeholder is not written**
  — `pdfread.Write` drops `/XFA` and `/NeedsRendering` together and refuses a document read with `/NeedsRendering true` (422 `dynamic-xfa`); the reading is taken before validation, the window announces it, and a ceremony is not convened over XFA (422 `xfa`).
- [ADR-146](146-a-document-counts-its-installs-and-a-posted-operation-names-the-count-it-was-built-on.md) — **a document counts its installs, and a posted operation names the count it was built on**
  — `document.install` is the one writer of `document.data` and moves `rev`; the window echoes it as `baseRev` on the page and outline routes, and a stale echo is `errDocChanged` (409), as a stale snapshot is.
- [ADR-147](147-a-document-says-what-a-step-will-do-before-the-step.md) — **a document says what a step will do before the step**
  — facts on the document's own answer (`conformanceLabel`, `tagged`, `signerNamed`, the hop quote's `block`) are said on the surface where the step is taken: what signing does to a PDF/UA or PDF/A label, that a crop on a tagged document only hides, who a signer is by what this machine knows, and where Sign now will place the block.
- [ADR-149](149-a-stranger-holds-a-share-of-the-handshake-pool-and-a-mapped-address-is-published-only-where-the-probe-saw-us.md) — **one source holds a share of the handshake pool, and a mapped address is published only where the probe saw us**
  — at most 4 of the 16 TCP handshake slots per source (IPv4 address or IPv6 /64; loopback exempt; QUIC needs none), and a port-mapped candidate only at the address a strict majority of the DHT probe's sources saw.
- [ADR-148](148-the-accessibility-checker-reads-the-files-own-objects-with-pdfcpus-optimize-pass-off.md) — **the checker reads the file's own objects, with pdfcpu's optimize pass off**
  — supersedes ADR-074 §3: equal forms and identical fonts are counted as veraPDF counts them; `formTwins`, the DuplicateFonts refusal and the checker's unaffordable-pass refusal are retired; no agreement figure moved.
- [ADR-150](150-the-faces-nib-authors-in-are-named-nibs-too.md) — **the faces Nib authors in are named Nib's too**
  — extends ADR-044 to the authoring faces: installed as `NibText-*` and `NibMono` through one rename table, so a stamp on a document carrying its own Roboto keeps an embedded face; the OCR layer's Latin face is the declared gap.
- [ADR-151](151-an-announcement-carries-a-salted-tag-never-the-name.md) — **an announcement carries a salted tag, never the name**
  — supersedes ADR-007's name field: a salt drawn per announcer and `SHA-256(label ‖ salt ‖ fingerprint)[:16]`, recognised only by recomputing over a pin; format version 4, version 3 refused; anyone holding the fingerprint can still recognise the announcer — what goes is linking two arms without it.
- [ADR-152](152-invitation-carried-dht-seeds-are-refused-on-both-halves.md) — **invitation-carried DHT seeds are refused on both halves**
  — no issued invitation carries seeds and the server feeds none to the DHT; the wire field and its validator stay, `nib rendezvous` keeps its loop; the shipped bootstrap list records each address's operator, keeps two answering operators, and is measured on every `dhtlive.sh` run.
- [ADR-153](153-a-merged-in-alternate-configuration-shows-of-the-host-what-the-hosts-default-shows.md) — **a merged-in alternate configuration shows of the host what the host's default shows**
  — closes ADR-131's first gap: a source's `/Configs` are appended to the host's, each with the host's groups in the state the host's `/D` gives them; a default's `/AS` goes to every configuration its groups' states go to (ADR-131 sent the source's to the host `/D` alone, so a host alternate showed a group hidden by usage).
- [ADR-154](154-a-vault-write-is-read-change-write-under-one-lock-between-processes.md) — **a vault write is read, change, write under one lock between processes**
  — supersedes ADR-144's "a check, not a lock" only: every mutator takes a kernel file lock and reads the file where another process wrote it before judging anything; a file it cannot open is not written over; a refused write says why on every route.
- [ADR-155](155-an-edit-keeps-the-breaks-it-has-no-bearing-on.md) — **an edit keeps the breaks it has no bearing on**
  — extends ADR-071: `keptLines` through the breaker's `KeepLine` hook keeps every line the edit does not reach, a line set as the producer set it is not asked whether it fits, and a run does not continue a line across a gutter; the measure is not "fixed" instead.
- [ADR-156](156-a-peer-turned-away-at-the-handshake-is-counted-and-named-and-never-ends-the-wait.md) — **a peer turned away at the handshake is counted and named, and never ends the wait**
  — one door (`listenTLS`) counts every pinned-peer refusal on both transports; the arm keeps waiting, shows the cause in its status (`turnedAway`) and gives it as the reason at the deadline; a clock refusal outranks a stranger; the dialler is told it was turned away; every arm calls both doors.
- [ADR-157](157-a-launch-key-trades-only-for-the-user-it-was-minted-for.md) — **a launch key trades only for the user it was minted for**
  — amends ADR-053's declared gap: on Linux `POST /api/launch` asks the kernel who owns the connection and refuses, unspent, a key offered by another user; root, "no such socket" and "the kernel will not say" trade as before; the key stays in the browser's command line, macOS and Windows are unchanged, and the trampoline stays unbuilt until a confined browser is shown to open it.
- [ADR-158](158-the-server-draws-the-signature-block-and-accepts-no-picture-of-one.md) — **the server draws the signature block, and accepts no picture of one**
  — extends ADR-009 and ADR-147: `p2p.Contribute` draws the block from the attestation it signs (`BlockImage`, one shaping door for the wrap, the refusal and the drawing); the five signing routes answer 400 to a request carrying a picture; `go-text/typesetting` shapes it, in the fourteen shipped faces only; a character no face has is refused by name at convene, at the quote and at the pin; a quote carries the picture that will be signed.
- [ADR-159](159-an-older-copy-written-over-the-vault-is-put-back-at-once-and-said.md) — **an older copy written over the vault is put back at once, and said**
  — supersedes the WHEN and the silence of ADR-154 decision 2's "below" case: `beginWrite` writes memory back over a lower generation as a write of its own (a mutator that saved nothing used to leave the older copy on disk), the vault counts each restore that landed, and every window is told once on its stream (`event: vault`) in the alert that stays; the words name an older Nib still running and a backup imported in another Nib, which the file cannot tell apart; envelope version 3 is refused.
- [ADR-160](160-an-unvalidated-source-gets-a-handshake-only-inside-a-budget.md) — **an unvalidated source gets a QUIC handshake only inside a budget**
  — extends ADR-149 to the transport it named as uncapped: every `quic.Transport` installs `newSourceCheck`, which starts a handshake for an unvalidated source inside a per-endpoint budget (16, refilled at 4 a second) and past it sends QUIC's Retry; an honest peer past the budget is asked for one round trip and never refused, so there is no loopback exemption; a sender at a real address is still given a handshake that fails the pin — declared.
- [ADR-161](161-a-table-with-no-rules-inside-a-column-is-read-row-by-row-and-cell-by-cell.md) — **a table with no rules inside a column is read row by row and cell by cell**
  — extends ADR-155: three or more rows side by side across one gap are read row by row, cell by cell (never as whole columns — measured and refused), and a line ending in leader dots continues across a gutter to its page number.
- [ADR-163](163-a-signers-text-is-handed-to-the-signing-library-already-escaped-and-read-back-as-typed.md) — **a signer's text is handed to the signing library already escaped, and read back as typed**
  — extends ADR-062, keeps ADR-142: pdfsign writes a non-ASCII `/Name` or `/Reason` as raw UTF-16 between parentheses and escapes nothing, so a character with a `(`, `)` or `\` byte (1,503 in the BMP — 山, ب, ة, and `)` after any accent) was refused by the read-back or, for U+5C31, signed as noise; `libraryText` in `runSign` hands the library each UTF-16 byte as an octal escape carried in two characters, the file gets a conforming literal with the library unchanged, and `signedAsIntended` refuses a signature whose name or reason does not read back as asked.
- [ADR-164](164-a-name-tree-the-validator-cannot-walk-is-read-first-and-one-it-loses-is-never-called-empty.md) — **a name tree the validator cannot walk is read first, and one it loses is never called empty**
  — extends ADR-129, ADR-136 and ADR-145: pdfcpu's own `Node.Add` nests a name tree one node deeper for every two keys added in order and its relaxed validator drops, without a word, whatever sits more than 100 nodes down (204 attachments listed none); each catalog name tree is walked before validation and a deeper one made flat for the validator, a tree it still drops is marked — readers answer "could not read", `pdfread.Write` refuses (422 `name-tree`), only the removal of that tree goes through — and the write door rebuilds any tree nested past 32.
- [ADR-165](165-a-quic-connection-id-proves-itself-and-no-table-remembers-it.md) — **a QUIC connection id proves itself, and no table remembers it**
  — an id is 8 random bytes and a keyed 64-bit tag the demultiplexer recomputes; no table, lifetime or sweep, so a transfer resumed after a long pause keeps its ids and a stranger's Initial registers nothing.
- [ADR-166](166-a-form-field-is-on-a-page-or-it-is-not-and-one-door-says-which.md) — **a form field is on a page or it is not, and one door says which**
  — extends ADR-009 and ADR-072: pdfcpu finds a form's fields from the pages' widgets and pdf.js lists the catalog's tree, and a page cut from a larger form keeps the other pages' fields (and what was typed in them) in the tree. `formFields` is the one answer; a document with no fillable field on a page says so (422 `no-form-fields`); fields on no page are a scan finding, counts only, removed on request and never from a signed document; a push button is set aside for pdfcpu's walk; a fill leaves a repeated field's widgets holding no value of their own.
- [ADR-167](167-the-vendored-viewer-carries-one-patch.md) — **the vendored viewer carries one patch, and a text layer that was not rendered gives no links**
  — extends ADR-066 and ADR-142: pdf.js is 6.1.200 and `pdf_viewer.mjs` differs from the published file in two marked lines, because a page redrawn while its text layer renders was left without the links pdf.js makes from its text (22 of 40 rounds; still 11 of 30 on 6.4.299). Pinned by hash in `vendorpatch_test.go`; re-apply or drop at every bump.
- [ADR-168](168-an-annotation-the-validator-refuses-and-nib-does-not-read-is-set-aside-for-the-validator.md) — **an annotation entry the validator refuses and nib does not read is set aside for the validator**
  — extends ADR-115, ADR-129, ADR-164: an `/Annots` entry with no `/Subtype` and a `/P` that is not a page made pdfcpu's validator refuse five of 203 real documents to every operation; both are kept from the validator and put back as parsed (`pdfread/annotaside.go`).
- [ADR-169](169-quit-closes-every-window-and-a-window-that-cannot-close-says-nib-has-quit.md) — **Quit closes every window, and a window that cannot close says Nib has quit**
  — the window is the user's browser's, so the page closes itself: every window is told on its stream (`event: quit`) before the process exits, says so, and calls `window.close()`; the close prompt stands down once quitting.
- [ADR-170](170-the-signature-reader-decrypts-aes-and-leaves-a-signatures-contents-as-stored.md) — **the signature reader decrypts AES, and leaves a signature's `/Contents` as stored**
  — extends ADR-066/068: AES-128 and AES-256 in `third_party/digitorus-pdf`, the hash still over the stored bytes, a signature dictionary's `/Contents` never decrypted; every signing path refuses an encrypted document, which it had refused only by accident.
- [ADR-171](171-a-web-capture-record-nib-could-not-read-is-said-at-the-open-and-removed-when-asked.md) — **a Web Capture record Nib could not read is said at the open, and removed when asked**
  — amends ADR-164: the refusal names what was lost, the document's answer says so before the first change, and a Web Capture record (`/URLS`, `/IDS`, `/SpiderInfo`, page `/ID`/`/PZ`) goes through a third named `ForgetNameTree` site; sanitize answers the refusal as 422.
- [ADR-172](172-a-ticked-box-of-a-pair-is-the-answer-the-window-saves.md) — **a ticked box of a Yes/No pair is the answer the window saves**
  — extends ADR-167: pdf.js let the box the user did not tick write a check-box field's `/V Off` when it was saved first, so "No" in an Acrobat Yes/No pair was stored as no answer (20 of 180 in five real documents); the worker carries one marked span in `setValue`, pinned by hash.
- [ADR-173](173-nib-carries-pdfcpu-with-upstreams-crypt-filter-fix.md) — **Nib carries pdfcpu v0.13.0 with upstream's crypt-filter fix, and nothing else**
  — extends ADR-066 and ADR-142: v0.13.0 demanded a crypt filter's `/Length` from every document except PDF 2.0, so a spec-valid AES-128 disclosure could not be read at all; `third_party/pdfcpu` carries upstream's one-character fix from v0.16.2, an 11 MB copy whose left-out tests and samples the guard names; drop it at the bump.
- [ADR-174](174-nib-carries-pdfcpu-v0162-as-published-and-the-digest-moves-to-rule-7.md) — **nib carries pdfcpu v0.16.2 as published, and the digest moves to rule 7**
  — supersedes ADR-173 (the fork is gone), ADR-143's readable set (rules 5 and 6 retired: accepted by every record-level question, refused where a digest is computed or a ceremony continued) and ADR-136's scope (a page's `/AF` only); radio by `/Ff`, a removed file leaves `/AF` too, a per-call width cache, and a scan that nothing turns on pdfcpu's network code.
- [ADR-175](175-an-update-across-the-digest-flag-day-says-what-it-strands.md) — **an update across the digest flag day says what it strands**
  — extends ADR-174 §1 and ADR-102: the update check counts the ceremonies that have not ended (`openCeremonies`) and only for an update that crosses 2.3.0; the download popup and the pill say so and ask nothing; the release notes file carries the flag day to the release page.
- [ADR-176](176-a-simple-fonts-differences-are-read-through-the-glyph-list.md) — **a simple font's `/Differences` are read through the glyph list, and the loss is counted**
  — extends ADR-088, ADR-052: a font whose `/Encoding` is a dictionary decoded nothing (10.8% of the 2025 IRS sources' glyphs, statutes ~100%, silently); `fontcode.GlyphText` is Adobe's rule over the list `uacheck` also reads; a name it cannot read is no text and never the base's character; a symbolic base is not guessed; `PageMap.Unread` counts what is still unread.
- [ADR-177](177-a-check-box-with-several-on-states-is-exported-and-filled-by-name.md) — **a check box with several on-states is exported and filled by name**
  — extends ADR-174 §4, ADR-172: pdfcpu's boolean cannot say which box of a Yes/No pair answered, so one door reads the on-states and the three exports and three fills carry the name; a bare yes onto an unanswered pair is refused rather than ticking both.
- [ADR-178](178-pdfcpu-v0162-guards-its-duplicate-walk-so-nib-no-longer-refuses-for-it.md) — **pdfcpu v0.16.2 guards its duplicate walk, so nib no longer refuses on its behalf**
  — extends ADR-055/069/077: the loop and unnamed-`/Subtype` refusals and `pagebalance.go` are deleted (measured: the pass runs over every shape, flat 10,000 pages read in 751 ms); `pages.go`/`pagesim.go`, the `/State` set-aside and `refuseDeepReferences` stay, each with its measurement.
- [ADR-179](179-the-digest-leaves-a-fonts-subset-tag-out-and-rule-7-stays-computable.md) — **the digest leaves a font's subset tag out, and rule 7 stays computable**
  — extends ADR-174: pdfcpu's optimize merges fonts differing only in `ABCDEF+` and keeps the first its map meets, so rule 7 varied per read (3 of 2,013 real documents); rule 8 hashes the font name keys of `/Type /Font` dicts without the tag, 0 unstable; rule 7 is still computed for its own records, so nothing is stranded.
- [ADR-180](180-an-ended-ceremony-is-removed-only-when-the-user-presses-remove.md) — **an ended ceremony is removed only when the user presses Remove**
  — supersedes ADR-012's "nothing deletes" for one route (`/pending 874`): `ceremony.RemoveEnded` reaches `ended/<id>` only, behind a confirmation that says the copy may be the only one with the party's signature; no timer, still; one caller.
- [ADR-181](181-pictures-are-shrunk-in-place-and-nothing-else-changes.md) — **pictures are shrunk in place, and nothing else changes**
  — `/pending 908`: JPEG and photographic Flate pictures are re-encoded smaller with their colour-space entry untouched; masks, `/Decode`, CMYK, indexed and bilevel pictures are left alone; a flat-colour graphic stays exact; never a larger file; a target is a bisection over six rungs that says when it cannot be met.
- [ADR-182](182-a-contents-page-prints-the-numbers-the-document-will-have.md) — **a contents page prints the numbers the document will have**
  — `/pending 929`: entries from the bookmarks (else the headings), physical numbers shifted by the block, `/PageLabels` carried, artifacts only so a tagged document gains no untagged content; not links, and why.
- [ADR-183](183-a-program-can-call-nib-without-the-app-or-a-trace.md) — **a program can call nib without starting the app, writing a configuration or hearing a value back**
  — RelaxTax handoff: `NIB_HEADLESS=1` turns every non-verb into `unknown command`; every verb closes pdfcpu's config directory (measured: f1040 fill identical); a refused fill names the field and never the value.
- [ADR-184](184-the-format-table-is-the-only-list-of-formats.md) — **the format table is the only list of the formats Nib imports**
  — PLAN-import-export P01.S01: `pdfops.Formats()` holds extension, MIME, tool and door per row; the pickers' `accept` come from `/api/status`, `listDir` and `nib.desktop` follow the `Door` rows; a census with a red proof fails a second list.
- [ADR-185](185-one-import-function-and-the-temporary-files-it-leaves.md) — **one import function, and the temporary files and processes it owns**
  — PLAN-import-export P01.S02a: `pdfops.Import` classifies by content and every open route calls it; `internal/tempdir` is the only temp door (kernel-lock liveness, swept at start); one `Shutdown` kills converters; a gate of two; LibreOffice's web fetches closed (the plan's mechanism measured and replaced); converters get an allowlisted environment and a memory watchdog.
- [ADR-186](186-the-window-is-told-an-import-once-by-the-route-that-did-it.md) — **the window is told an import once, by the route that did it**
  — PLAN-import-export P01.S02b: `importedFrom` on the importing route's own answer and the hand-off event, never on `/api/docs`; one polite `#importNotice`; the Open group is Open & Import.
- [ADR-187](187-an-archive-is-opened-through-one-door-and-a-cap-refuses.md) — **an archive is opened through one door, and a cap refuses**
  — PLAN-import-export P01.S03a: `internal/ziputil` reads under limits before decompressing and writes stored-first members; a census fails a file that opens `archive/zip` itself; GIF, BMP, multi-page TIFF and CBZ become pages through one budget, and every cap refuses by name.
- [ADR-188](188-text-and-csv-are-laid-out-by-nibs-own-renderer-and-the-caps-are-measured.md) — **plain text and CSV are laid out by Nib's own renderer, and the caps are measured**
  — PLAN-import-export P01.S03b: no LibreOffice for `.txt`/`.csv`; literal cells (mdpdf now resolves backslash escapes); 40,000 lines / 10,000 rows measured.
- [ADR-189](189-pages-as-images-has-one-encoder-for-each-format-and-the-splits-leave-export.md) — **pages as images has one encoder for each format, and the splits leave Export**
  — PLAN-import-export P02.S01: GIF, BMP, multi-page TIFF, CBZ and ZIP through `pdfops.EncodePageImages`; WebP only where the canvas writes it, else listed with its reason; a per-format note; Split by bookmarks / page range move to Split Pages.
- [ADR-190](190-style-and-links-are-read-by-the-page-map-and-a-link-is-the-one-the-runs-centre-is-in.md) — **style and links are additive reads, and a link is the one a run's centre is in**
  — PLAN-import-export P02.S03a: `MapText.Bold/Italic` from descriptor then name; `PageLinks` carries http/https/mailto, counts the rest by cause; the Print flag is not read.
- [ADR-191](191-a-picture-is-carried-only-as-the-page-shows-it-and-a-span-is-cut-where-the-line-was-joined.md) — **a picture is carried only as the page shows it, and a span is cut where the line was joined**
  — PLAN-import-export P02.S03b: `ExportPages` — styled spans cut at `joinRuns`' recorded offsets, figures joined to bytes or a named placeholder read from the image dictionary.
- [ADR-192](192-the-model-reads-only-what-a-reader-sees-and-the-trees-page-is-taken-only-when-it-accounts-for-the-words.md) — **the model reads only what a reader sees, and a page takes the author's tree only when the tree accounts for its words**
  — PLAN-import-export P02.S03c: `docmodel` + `docmodel/read`; draw sequence and OFF layers in the walker; tree-vs-proposal per page; scan page as its picture; the writers-cannot-reach-a-reader census.
- [ADR-193](193-document-as-writes-markdown-html-and-text-from-the-model-through-one-route-and-says-what-it-left-out.md) — **Document as… writes Markdown, HTML and text from the model through one route, and says what it left out**
  — PLAN-import-export P02.S04: `/api/export/document`, `ExportFacts`, the three writers behind `docmodel.Clean` and one escape door each.
- [ADR-194](194-word-and-opendocument-text-are-written-as-flowing-packages-through-the-zip-door-and-one-xml-escape-door.md) — **Word and OpenDocument text are written as flowing packages through the zip door and one XML escape door**
  — PLAN-import-export P03.S01: `docwrite/docx` and `docwrite/odt` over `ziputil.Write` and `xmlw.Esc`; spans laid on a grid once; judged by parsing the XML and, where present, a LibreOffice read-back.
- [ADR-195](195-an-epub-is-the-web-pages-body-as-xhtml-in-a-package-and-its-identity-is-the-contents.md) — **An EPUB is the web page's body as XHTML in a package, and its identity is the content's**
  — PLAN-import-export P03.S03: `html.XHTML` and `docwrite/epub` over `ziputil.Write`; a content-hash `urn:uuid` and a constant `dcterms:modified`; `epubcheck` not run.
- [ADR-196](196-a-table-meets-one-bound-in-the-model-and-no-writer-is-trusted-to-have-its-own.md) — **A table meets one bound in the model, and no writer is trusted to have its own**
  — PLAN-import-export P03 phase close: `docmodel.BoundTable`, spans clamped before they are summed, a wide or huge table written as lines of text and reported; shared writer rules moved to `xmlw`.
- [ADR-197](197-a-package-that-names-a-location-outside-itself-is-refused-before-the-converter-sees-it.md) — **A package that names a location outside itself is refused before the converter sees it**
  — PLAN-import-export P04.S01: `scanPackageReferences` in the one LibreOffice door; local references refused, web and mail links allowed; the plan's six leak controls did not reproduce.
- [ADR-198](198-postscript-is-run-only-by-a-ghostscript-that-has-been-asked-to-keep-it-in.md) — **PostScript is run only by a Ghostscript that has been asked to keep it in, and the answer is not its version number**
  — PLAN-import-export P04.S02a: `ps` / `eps` rows through `ConvertPostScriptToPDF`; one `psArgs`, a cached behavioural confinement probe, a 9.50 floor; HEIC is S02b.
- [ADR-199](199-a-heic-picture-is-decoded-only-by-a-tool-that-has-been-shown-to-read-one.md) — **A HEIC picture is decoded only by a tool that has been shown to read one, and its own declared size is read before any decoder runs**
  — PLAN-import-export P04.S02b: `heic` row through `heif-dec` / `heif-convert` / `magick`; a cached capability probe, `ispe` sizes charged against the pixel cap first, ImageMagick by prefix under Nib's own policy.xml.
- [ADR-200](200-a-web-page-is-printed-only-from-an-origin-that-serves-it-once-and-reaches-nothing-else.md) — **A web page is printed only from an origin that serves it once and reaches nothing else**
  — PLAN-import-export P04.S04a: `html` row; allowlist rebuild of the page, a one-request loopback origin (`internal/browserrender`, peer check in the new leaf `internal/peercred`), a browser told every other name does not exist, a render probe; new listener census.
- [ADR-201](201-a-saved-page-package-is-unpacked-in-memory-and-becomes-one-page-before-the-door.md) — **A saved-page package is unpacked in memory and becomes one page before the door**
  — PLAN-import-export P04.S04b: `mhtml` and `epub` rows; pictures only from the package's own parts by its own names, typed by their bytes; caps with hostile fixtures; chapters joined from Nib's own sanitised output.
- [ADR-202](202-an-email-prints-five-named-headers-and-counts-its-attachments-and-msg-is-refused-by-name.md) — **An email prints five named headers and counts its attachments; `.msg` is refused by name**
  — PLAN-import-export P04.S05: `eml` row; From/To/Cc/Date/Subject as escaped text and no other header; attachments counted and never decoded (`decodeIf`), `cid:` pictures only from the message; body through ADR-200's path; Outlook `.msg` refused by name.
- [ADR-203](203-the-phase-close-bounds-what-the-browser-door-reads-and-what-a-probe-is-allowed-to-remember.md) — **The P04 close: a probe remembers only a verdict, and a book is bounded in total**
  — PLAN-import-export P04 phase close: unfinished probes are never cached, the origin refuses a gone socket, an EPUB is read once per chapter and bounded in total, stderr is a tail, `.eml` drops the message's style sheets; the CVE-2024-29510 probe gap is declared (/pending 943).
- [ADR-204](204-an-svg-is-rebuilt-from-an-allowlist-and-shown-only-as-a-picture-at-its-declared-size.md) — **An SVG is rebuilt from an allowlist and shown only as a picture, at its declared size**
  — PLAN-import-export P05.S01a: `svg` row; strict parse, allowlisted elements and attributes, embedded only as a `data:` image in Nib's own wrapper page through the browser door; page size from the declared width/height, capped; nine vectors each with a firing control.
- [ADR-205](205-a-page-is-drawn-as-an-svg-by-pdftocairo-from-the-servers-copy-and-the-tool-is-asked-once-for-one-page.md) — **A page is drawn as an SVG by pdftocairo, from the server's copy, one page to a call**
  — PLAN-import-export P05.S01b: `ToolPdftocairo`, `POST /api/export/svg`, Format-line entry that stays with its reason when the tool is absent; unapplied overlay marks are not in it.
- [ADR-206](206-a-powerpoint-file-is-written-from-the-page-reader-one-slide-a-page-and-is-the-one-writer-outside-docwrite.md) — **A PowerPoint file is written from the page reader, one slide a page, and is the one writer outside docwrite**
  — PLAN-import-export P05.S03: `internal/pptxexport`, `format=pptx` on `/api/export/document`; a text box per paragraph and table cell where the page sets it, pictures placed; the reader's visibility rule applies; Impress reads it back.
- [ADR-207](207-the-one-teardown-closes-every-live-directory-and-every-outside-tool-waits-at-the-gate.md) — **The one teardown closes every live directory, and every outside tool waits at the gate**
  — /pending 940: `tempdir.CloseAll` from `Server.Shutdown`; the PDF/A Ghostscript route takes ctx and an `ImportGate` slot; the CLI import is signal-cancelled; the off-Linux gaps are logged at start.
- [ADR-208](208-p05-phase-close-an-svg-tool-waits-at-the-gate-a-sheet-is-judged-whole-and-a-picture-is-one-part.md) — **P05 phase close: the SVG tool waits at the gate, a style sheet is judged whole, a repeated picture is one part**
  — the SVG route takes an `ImportGate` slot and names its failures; an SVG `<style>` split by a comment is judged whole; PowerPoint pictures paint first, repeat as one part, and the writer observes ctx.
- [ADR-209](209-a-docx-or-odt-template-is-filled-from-the-paragraphs-text-and-a-split-placeholder-is-joined.md) — **a DOCX or ODT template is filled from the paragraph's text, and a split placeholder is joined**
  — `FillOfficeTemplate` finds `{{key}}` in a paragraph's joined text (Word splits it across runs), writes the value where it begins, and refuses a tab, field or break inside the braces; the Markdown error types and rules otherwise.
- [ADR-210](210-a-table-repeats-its-header-on-each-page-as-header-cells-and-a-picture-in-a-cell-is-the-cells-figure.md) — **a table repeats its header on each page as header cells, and a picture in a cell is the cell's figure**
  — `mdpdf` measures every row first and redraws the header after a page break (skipped when it would not fit with the row); a cell's picture sits under its text and the tagger makes it the TD's child.
- [ADR-211](211-a-table-that-crosses-pages-is-one-table-and-its-repeated-header-is-an-artifact.md) — **a table that crosses pages is one Table, and its repeated header is an artifact**
  — the tagger's table state is the document's; the repeated header carries `Role.Repeat` and becomes an `/Artifact` (supersedes ADR-210 decision 2).
- [ADR-212](212-open-recent-is-written-through-one-door-and-a-ceremonys-own-copy-is-never-listed.md) — **Open Recent is written through one door, and a ceremony's own copy is never listed**
  — `recordRecent` for `handleOpen` and the hand-off; `ceremony.InStore` refuses `ceremonies/` and `ended/` by path; typed URL entries not built.
- [ADR-213](213-a-scanner-is-read-through-scanimage-only-and-its-pages-are-pictures.md) — **a scanner is read through `scanimage` only, and its pages are pictures**
  — Linux first; the list is asked at dialog open; a scan is accepted only for a listed name; a feeder run ends well only on the out-of-paper exit.
- [ADR-214](214-a-save-dialog-starts-in-the-documents-own-folder-and-the-server-vets-it.md) — **a save dialog starts in the document's own folder, and the server vets the suggestion**
  — `docResponse.dir` / `srcPath` for a converted document; `listdir?start=1` falls back to `~/nib` for a gone, unreadable or ceremony-store folder; one `startFolder` door.
- [ADR-215](215-one-open-opens-every-format-by-path-and-every-format-is-offered-where-nib-is.md) — **one Open… opens every format by path, and every format is offered where Nib is offered**
  — the `Door` flag retired (listing, `nib.desktop`, Windows `nib register` read every row); Import… and `/api/office` gone, the language field in the Open dialog through `withLanguage` on `/api/open` and `/api/open-url`; a source read marked at the read (`sourceFile`); Open…'s tooltip from the table; the destination dialogs' full-path `~/nib` button.
- [ADR-216](216-opens-tooltip-is-one-line-per-format-alphabetical.md) — **Open…'s tooltip is one line per format, alphabetical, with what it takes in parentheses**
  — supersedes ADR-215 §5's grouping; the tool named short (`MissingTool.Short`) so parentheses do not nest.
- [ADR-217](217-opens-tooltip-groups-the-formats-and-says-what-is-installed.md) — **Open…'s tooltip groups the formats by kind and says whether each program is installed**
  — `Format.Kind` (six groups) on every row and in the status; groups and formats alphabetical; `(<tool> is installed)` / `(needs <tool>, not found on this computer)` / `(built in)`.
- [ADR-218](218-helper-programs-is-a-settings-page-and-opens-panel-is-nibs-own.md) — **Helper Programs is a Settings page, and Open…'s panel is Nib's own**
  — seven Settings entries; six programs with what, how, indicator and link (held to `MissingTool.Vendor`); `#openFormats` replaces the `title` (hover, focus, scroll, Escape); green/red per-theme tokens; a not-found line opens its program's section (`toolKey`).
- [ADR-219](219-a-picture-is-removed-through-one-door-that-refuses-a-signed-or-ceremony-document.md) — **A picture is removed from a page through one door, which refuses a signed or ceremony document**
  — `pdfops.EditPageObjects` behind `internal/objedit`; address (page, ordinal, digest) re-checked in the rewrite; operator only, resources pruned, `/Thumb` dropped; a tagged picture goes with its element or refuses by cause; the page read back.
- [ADR-220](220-an-address-digest-counts-the-pictures-that-share-its-operator.md) — **An address's digest counts the pictures on its page that share its operator**
  — extends ADR-219 §2: a replayed address cannot name the twin of the removed picture; the after-check compares operator digests; the window sends one removal at a time and reads again on `object-changed`.
- [ADR-221](221-a-picture-moves-only-where-one-cm-places-it-alone.md) — **A picture moves only where one `cm` places it alone, and the window's route waits for the window**
  — movable read from the bytes (`q … cm <image> Q`, plain, on the page, unclipped); one conversion (`unpoint`); the after-check by box; `nib objects move`; the route reads no `box` until P02.S03.
- [ADR-222](222-a-soft-mask-is-a-clip-to-a-move-and-a-body-decoded-elsewhere-is-in-the-census.md) — **A soft mask is a clip to a move, and a request body decoded in another package is in the field census**
  — extends ADR-221 §1 (an `/SMask` marks the clip rough; the clip test has `displayEpsilon` of slack); supersedes ADR-221 §4's rationale: the request-field census now follows `objedit`/`tagwrite` decoders and a caller-built object.
- [ADR-223](223-a-picture-is-replaced-through-the-import-function-and-keeps-its-tag.md) — **A picture is replaced through the import function, and keeps its tag and its place**
  — `ImportOptions.Only`/`Single`/`MaxPixels` (50 MP) inside Import; `objedit.Check` before the import; one image lifted, the name added to the page's own resources; fitted when movable (EXIF turn folded), else filled and said; a described Figure needs an answer.
- [ADR-224](224-a-drawing-is-one-object-moved-by-its-own-operands.md) — **A drawing is one object, grouped by the region reader's one door and moved by its own operands**
  — `groupDrawnPaths` the one grouping (two callers); a plain box joins nothing it holds with room (supersedes ADR-125's rule in part); `object: "drawing"` addresses; delete removes every member, move translates each path's operands; the window waits on the instrument's 0.90 (measured 0.893).
- [ADR-225](225-nib-images-writes-to-stdout-as-one-framed-stream.md) — **`nib images --out-dir -` writes the pictures as one framed stream, and `version --json` says it can**
  — stream version 1 (a count line, then a JSON header and exactly `bytes` raw bytes per picture, then EOF); everything extracted before the first byte; `--json` and a terminal refused; `capabilities: ["images-stdout"]`, `api` stays 1 (extends ADR-183).
- [ADR-226](226-a-type-1-fonts-own-encoding-is-read-and-tex-names-are-read-beside-adobes.md) — **A simple Type 1 font's own encoding is read, and TeX's glyph names are read beside Adobe's**
  — closes ADR-176 §3: the program's built-in encoding (Type 1 clear text, bare CFF) is the base where Table 114 says, read once per document on the walk budget; `fontcode.GlyphNameText` the one name door over AGL then a separate TeX supplement `GlyphList()` never holds.
- [ADR-227](227-a-gap-inside-a-show-operator-is-a-word-boundary-by-the-one-word-gap-rule.md) — **A gap inside a show operator parts two words by the one word-gap rule, and the window reads that rule**
  — `separatesWords` inside a `TJ` as between runs (`runGlyph.wordBefore`, the space on the glyph before it in `chars`); reflow ends a word there; `PageMap.WordGapEm` is what `detect.js` reads, against the larger em.
- [ADR-228](228-mathematics-is-carved-out-of-the-export-reading-at-glyphs-from-maths-faces.md) — **Mathematics is carved out of the export reading at glyphs, seeded by maths faces only, and handed to the one grouping door as one run a formula**
  — `carveMaths` in `readPageExportLayout` only (the proposer byte-identical); maths faces only, cut at glyphs, a token reach; a display judged by its line's span (A7/A8); delimiter-only, lone-symbol and lone-unread regions released; cap 312 a page; `build/mathcorpus.sh` go at whole 0.898, false positives 0.046 on five sources (build pin A9's floor 0.89 / 5%; D10 at P03 is the go/no-go).
- [ADR-229](229-a-formula-is-a-kind-in-the-model-and-its-text-is-the-spans.md) — **A formula is a kind in the model, its text is the span's, and every writer names it**
  — `docmodel.Formula` and `Span.Math{Outcome, Cause}`; a tagged formula's text is `/Alt`, else the page's region, else fixed words, never `/ActualText`; the structure view joins its text through grouping's word-gap doors; each writer's formula class or style, a kind census over `exportFormats`; EPUBCheck through `NIB_EPUBCHECK_JAR`.
- [ADR-230](230-a-formulas-picture-is-cut-by-one-door-after-the-read.md) — **A formula's picture is cut by one door, after the read, and only the export's own end is an error**
  — `pdfops.CropFormulas` called only through `read.Pictures` (by `read.Read` and `slidesOf`); one temp dir and one `in.pdf` an export, `-cropbox` at 300 dpi through `RunWait`; context and shutdown end the export, every other failure a counted cause, K = 3; figures first; size from the PNG × `/UserUnit`, depth from the baseline; budgets 20,000 crops / 8 min measured first; an inline picture path in every writer.
- [ADR-231](231-an-export-is-one-package-and-says-what-it-did-with-every-formula.md) — **An export is one package that both callers share, and it says what it did with every formula**
  — `internal/exportdoc` (`Formats`, `Export`, `Slides`, `Facts`/`FactsOf`, `Refused`) behind the route and `nib export`; flat formula keys + `formulasDegraded` with a key-count pin, a one-conversion census and an `exportReport` census; `read.CountPage` the one page → Report helper; `pdfops.ErrEncrypted` through one door; exit 3 with cause tokens (`encrypted`, `no-text`, `unread-glyphs`, `empty`, `degraded` under `--strict`); capability `export-formula-pictures`; the window reads each format's own facts, links Helper Programs without pdftocairo, says it is still working, aborts on close.
- [ADR-232](232-the-reads-own-formula-counts-are-facts-and-a-page-is-a-scan-by-one-rule.md) — **The read's own formula counts are facts, and a page is a scan by one rule**
  — `ExportFormulas.OverCap` (renamed from `OverBound`, apart from D6's cause) and `RuleBudget` reach `Report` through `CountPage` and the facts as `formulasOverCap`/`formulaRulesUnmatched` (pin 36), not in `formulasDegraded`; `--strict` refuses over-cap formulas in a picture format; `read.ScanFigure` and `read.ReadWithUnreadGlyphs` the one answers `Slides` asks; `too-many-pages`/`too-large` cause tokens for route and CLI (exit 3); `MaxMediaBytes` is the read's picture budget.
- [ADR-233](233-a-formulas-tree-is-read-from-its-geometry-and-judged-by-one-canonical-form.md) — **A formula's tree is read from its geometry, judged by one canonical form, and shipped by nobody until P04**
  — `internal/mathml`'s closed tree and `Canonical` (the one canonicaliser, both sides); `internal/mathgeom.Parse` pure, consumed-once, refusing an unbalanced bracket, a stacked line and an inline formula ending on an operator; the alphabet named from the font (`mathVariantOf`) and written by `mathml.Styled`; the parse only in `rebuild` under `ExportOptions.Formulas`, the floor kept (`TestATreeDoesNotLiftTheFloor`); the carve-out takes an accent mark and a set-solid `;`/`,`; `build/mathcorpus.sh` scores D10 against a per-paragraph pandoc reference.
- [ADR-234](234-maths-drawn-as-shapes-is-a-picture-in-its-sentence.md) — **Maths drawn as shapes is a picture in its sentence, found from the paths no formula took**
  — one export walk keeps pieces and paths, a piece names its path (`pageShape.path`), the carve-out answers the paths its rules took; `vectorMathsRuns` (grouping.go, `groupDrawnPaths`' third caller) makes one `FormulaUnreadable` run per formula on a visible prose line (marks with fewer than 8 operators, white fills and points an axis crosses refused; tags cleared before grouping), `ExportMath.Vector`; a page drawing maths as shapes is read from the proposal; `formulasVectorMaths` (pin 37); measured by `build/vectormaths.sh` against the book's own Figure tags: recall 0.932 / 0 false positives on a 769-page book.
- [ADR-235](235-the-shape-stage-is-bounded-and-a-page-read-from-the-proposal-keeps-its-descriptions.md) — **The shape stage is bounded and counted, and a page read from the proposal keeps its pictures' descriptions**
- [ADR-236](236-a-maths-family-that-sets-its-letters-in-the-prose-italic-is-paired-with-that-italic.md) — **A maths family that sets its letters in the prose italic is paired with that italic, and the carve-out reaches what TeX spaces as maths**
  — `vectorBudget` (20,000,000 comparisons) and a capped page skipped, both counted as `formulaShapePagesUnchecked` (pin 38); a clipped-away path refused; a formula on a line written unstyled keeps its span (`unstyledLine`, `textRun.exportMath`); `withTreeAlts` lends a tree Figure's alt to the proposal picture under it where the tree boxes the Figure (by its text only, so not a picture-only Figure: /pending 1008); the window's shape-drawn sentence follows the format's own; `build/vectormaths.sh` reads table cells, counts picture hits false, writes a seeded `sample.tsv`, refuses a partial verdict.
- [ADR-237](237-an-export-names-its-title-author-and-cover-and-refuses-what-it-mostly-cannot-read.md) — **An export takes its title, author and cover from the caller, and the command line refuses what it mostly cannot read**
  — `exportdoc.Options{Title, Author, Cover}`; author written where each package has a place (`xmlw.Creator`, odt `meta:initial-creator`, html `<meta name="author">`), never read from the PDF; an EPUB-only JPEG/PNG cover (16 MiB, 40 MP, header-only decode) as `cover-image`; `Refused` says `unread-glyphs` when `UnreadGlyphs > ReadGlyphs` (CLI only; the route still writes); capabilities `export-title-author`, `export-cover`; changes two of 214 corpus results.
- [ADR-238](238-an-xfa-answer-the-scan-bound-cut-off-is-dynamic.md) — **An XFA answer the scan bound cut off is dynamic, and a named configuration packet is read alone**
  — extends ADR-145: a named `config` packet settles `dynamicRender` whatever else the form holds; with none named, a scan `maxXFAPacketScan` (16 MiB) stopped answers dynamic, so the write refuses; declared cost: a static form behind more than 16 MiB of unnamed XFA is refused.
- [ADR-239](239-a-vault-write-takes-the-file-lock-before-the-vault-value.md) — **A vault write takes the file lock before the vault value's own lock**
  — supersedes ADR-154's lock order: `beginWrite`, `persist` and `Replace` take the cross-process lock first and `v.mu` once it is held, so an in-process read no longer waits out another Nib's write (up to `lockWait`, 10 s); `v.replaced` is re-read after the wait.
- [ADR-240](240-a-pdf20-standard-font-pdfcpu-completes-keeps-its-encoding.md) — **A PDF 2.0 standard font that pdfcpu completes keeps its encoding, written out**
  — extends ADR-129: `pdfread.Write` gives a Latin standard face pdfcpu will give a descriptor, and whose encoding names no base table, an `/Encoding` dictionary spelling StandardEncoding then its own differences, so veraPDF and `nib ua` still map its codes (7.21.7 t1); never Symbol/ZapfDingbats, never a shared encoding object; MacRoman is refused by pdfcpu (/pending 1028).
- [ADR-241](241-a-web-page-and-a-book-are-held-to-what-they-can-be-read-within.md) — **A web page and a book are held to what they can be read within, and the import door starts no browser before its gate**
  — extends ADR-185/187/201/203: `ziputil.ErrSpent` refuses an EPUB, a repeated picture is read once, EPUB names held to `SafeName` (`epubLimits`), `sanitizeHTMLWith` refuses past 96 MiB or a million tags (`ErrPageTooBig` Is `ErrPackageTooBig`), package pictures held to `maxDataImagesAll`, `FormatAvailableNow` before the gate.
- [ADR-242](242-a-save-names-the-revision-it-was-built-on.md) — **A save names the revision it was built on, and asks before writing over a newer one**
  — extends ADR-146: `/api/save?baseRev=` through `parseBaseRev`, 409 `errSaveMoved` before the file is written, a commit during the write keeps its change; the window asks (`serverRevOf`) and on Yes names the revision it was told about.
- [ADR-243](243-a-pdf20-standard-font-naming-macroman-is-spelled-out-too.md) — **A PDF 2.0 standard font naming MacRomanEncoding is spelled out too, every code**
  — extends ADR-240: a Latin standard face whose `/Encoding` or `/BaseEncoding` is `MacRomanEncoding` gets a base-less `/Differences` of every code of `pdfread.MacRomanEncoding` (Annex D, the fifteen TrueType-only symbols `.notdef`) then its own; MacExpert stays refused by pdfcpu.
- [ADR-244](244-a-gap-between-two-letters-of-a-script-without-spaces-is-no-word-boundary.md) — **A gap between two letters of a script written without spaces is no word boundary**
  — extends ADR-227: `show()` writes no in-run space between two letters of Han/Hiragana/Katakana/Bopomofo/Thai/Lao/Khmer/Myanmar (`withoutSpacesBoth`); Korean and CJK beside Latin keep the boundary; `separatesWords` unchanged.
- [ADR-245](245-a-tree-is-judged-over-the-pages-an-element-crosses.md) — **A tree is judged over the pages an element crosses, and a table anchored in a paragraph is a table**
  — `treePagesOf` is the one answer: a page's own words, or a run of up to `treeWindowPages` (8) pages agreeing as a union; a carried page is not `nothing-read`; `tablesIn`/`textBetween` lift an outermost Table out of a paragraph-like element.
- [ADR-246](246-a-picture-that-moves-takes-the-boxes-that-say-where-it-is.md) — **A picture that moves or is replaced takes the boxes that say where it is**
  — supersedes ADR-221 §1's "a move writes no structure" in part: `carryBBoxes` maps the Figure's Layout `/BBox` (through `withOwnedAttribute`, copy-on-write) and a one-piece artifact opener's inline `/BBox` from the old user box to the new
- [ADR-247](247-a-tex-faces-delta-in-a-formula-is-the-greek-letter.md) — **A TeX face's Delta, Omega and mu in a formula are the Greek letters**
  — extends ADR-228/236: `texGreek` maps pdfTeX's U+2206/U+2126 (and U+00B5 in the maths italic) to Δ/Ω/μ in Computer and Latin Modern faces, for the carve-out's atoms and seed only; prose keeps the document's text
- [ADR-248](248-the-digest-follows-every-depth-and-refuses-past-its-bounds.md) — **The digest follows every depth, and refuses a walk past its bounds**
  — extends ADR-013/143/179: rule 9 drops the depth-16 cut and refuses (`ErrDigestUnaffordable`, 422 at convene) past 1,024 levels or 64 Mi objects; rules 7 and 8 stay computable, so nothing is stranded
- [ADR-249](249-the-desktop-offers-nib-for-pdf-epub-and-markdown.md) — **The desktop offers Nib for PDF, EPUB and Markdown, and Open… opens every format**
  — supersedes ADR-184/215 in part: `Format.Associate` (markdown, epub) is what `build/nib.desktop` and `nib register` claim; every removal names every row, and register removes first
- [ADR-250](250-the-save-dialog-takes-an-author-and-a-cover.md) — **The Save dialog takes an author and a cover for the formats that write them**
  — extends ADR-237/193: `exportdoc.Format.Author`/`Cover` is the one answer, `EXPORT_TAKES` shows the fields, the route reads `author` and multipart `cover` and answers a cover refusal 400 `cause: cover`
- [ADR-251](251-the-vault-is-sealed-to-the-ssh-key-and-a-post-quantum-file.md) — **The vault is sealed to the SSH key AND a post-quantum key file beside it**
  — supersedes ADR-144's "version stays 2" and ADR-159's "version 3 is refused" for a vault with the layer: a hybrid age identity `nib-vault-<hex>.key` beside the key, nested seal, envelope v3 with `pq` last, upgrade at unlock with a new content key, `pq-key-missing` and `POST /api/ssh/pqkey`
- [ADR-252](252-the-command-line-signs-with-the-vaults-own-identity.md) — **The command line signs with the vault's own identity, through the pipeline Finalize uses**
  — `nib sign --vault`: `vault.OpenSSH` read-only, never mints, `signdoc.Native` is the one pipeline for Finalize and the CLI, prints `signed with key <hex>`, no further gate (a same-user process could already open the vault)
- [ADR-253](253-a-formula-picture-is-sized-in-ems-of-its-line.md) — **A formula's picture in the web page and the e-book is sized in ems of its line**
  — extends ADR-230: `ExportMath.Size` is the line's type size, carried to `Math.EmPt` (× `/UserUnit`); `formulaImg` writes width and drop in ems and no height, so `height:auto` keeps the proportion; Word, OpenDocument and PowerPoint keep points
- [ADR-254](254-a-signer-honours-a-documents-own-permissions.md) — **A signer honours an encrypted document's own permissions, and says when they refuse it**
  — extends ADR-170 §4: `runSign` reads `/P`; without bits 4 and 6 (a new signature field) the refusal is `ErrSigningForbidden`, which `Is` `ErrEncryptedDocument`; Nib does not offer to lift the lock
- [ADR-255](255-a-contents-page-links-each-line-to-its-page.md) — **A contents page links each line to its page, and Combine bookmarks each file when asked**
  — /pending 402: `linkContents` (page-object `/Dest`, title not linked, tagged documents not linked, `ContentsReport.Linked`); Combine's `bookmarks=1` through `BookmarkMergedFiles`
- [ADR-256](256-a-picture-moves-with-a-clip-that-is-its-own-box.md) — **A picture moves with a clip that is its own box**
  — extends ADR-221 §1, /pending 977: `ownClipAround` (bytes `re W n q … cm <image> Q Q`), `ownClipFollows` (prior clip page-open, clip = picture box, outer unturned), the move rewrites the `re` and the after-check reads the clip back
- [ADR-257](257-a-folder-is-searched-by-reading-its-pdfs-and-keeping-nothing.md) — **A folder is searched by reading its PDFs, keeping their text in memory only**
  — /pending 395: `internal/foldersearch` through `pdfops.SearchText`; causes `no-text`/`encrypted`/`too-large`/`unreadable`, `stopped`; memory cache keyed by path+size+mtime, forgotten at `Shutdown`; `GET /api/foldersearch`, *Search a folder*, `nib search`
- [ADR-258](258-the-assistant-is-a-model-the-user-runs-on-this-computer.md) — **The assistant is a model the user runs on this computer, switched on in Settings**
  — /pending 905, Wave Terminal's method: `featAssistant` off by default; `internal/assistant` OpenAI-compatible client, loopback at save, call and dial, no proxy; `POST /api/assistant/ask`, `GET /api/assistant/models`; File → Ask the Assistant
- [ADR-259](259-the-assistant-may-use-a-providers-model-with-the-users-key.md) — **The assistant may use a provider's model, with the user's key**
  — supersedes ADR-258 §3: `https://` anywhere or `http://` on loopback (`CheckEndpoint`); `clientFor` picks the loopback-only or the provider client; key in the vault (`AssistantKey`, `CheckKey`), only `assistantKeySet` sent back, the key goes with the saved address alone; no warning (Dan)
- [ADR-260](260-the-assistant-is-a-card-in-the-corner-that-opens-a-drawer.md) — **The assistant is a card in the window's corner that opens a drawer**
  — supersedes ADR-258's File-tab placement (Dan): `#assistantLauncher` bottom-right and `#assistantDrawer` from the right, both `data-adv`; not a modal, `setAssistantOpen` the one writer, `inert` when closed; the answer names its document; notices stand above the card
- [ADR-261](261-the-settings-name-the-model-server-and-anthropics-list-is-asked-its-way.md) — **The settings name the model server, and Anthropic's model list is asked its own way**
  — extends ADR-259: a choice fills the address, the key row shows only for https or a saved key, Find models offers a choice; `assistant.Models` sends `anthropic-version` and `limit=1000` to api.anthropic.com only
- [ADR-262](262-an-ended-ceremonys-record-is-read-for-good.md) — **An ended ceremony's record is read for good, and a record of another format is a version difference**
  — extends ADR-012/143/248: a `FormatVersion` bump keeps the old preimage for readers that only look back; `testdata/format4` is the frozen ceremony that holds it; the ceremony-copy route answers `older-nib`/`newer-nib`, not `record-invalid`
- [ADR-263](263-a-formula-in-the-web-page-and-the-book-is-drawn-as-shapes.md) — **A formula in the web page and the e-book is drawn as shapes, in the reader's own text colour**
  — extends ADR-230/253: a page is written once as SVG, read through an allowlist into numbers and cut in memory; inline `<svg>` with `currentColor`, each glyph's outline once per document; what cannot be shapes stays a picture; Word, OpenDocument and PowerPoint keep the PNG
- [ADR-264](264-a-mathabx-glyph-is-read-by-what-it-draws.md) — **A mathabx glyph is read by what it draws, not by its name**
  — extends ADR-226/228: the package's fonts name `=` as a quotation mark and pdfTeX's `/ToUnicode` repeats it; `texnames/mathabx.txt` keyed by face and glyph name is asked first, in those faces only; three maths-face rows; the checker unchanged; the window's own find is pdf.js's and stays wrong
- [ADR-270](270-the-assistants-drawer-is-a-chat.md) — **The assistant's drawer is a chat**
  — supersedes ADR-260's drawer contents: questions in coloured bubbles on the right, answers in white ones on the left, the box at the bottom, Enter asks; one chat for each document, whose earlier turns go to the model after the document and before the new question, 8,000 runes of them
- [ADR-265](265-an-e-book-is-cut-into-chapters-and-its-contents-follow-the-bookmarks.md) — **An e-book is cut into chapters, and its contents follow the bookmarks**
  — supersedes ADR-195's one content document and flat navigation: `chapter-N.xhtml` cut at the bookmarks' shallowest repeated level (else the headings', else by size past 256 KiB), each with its own glyph outlines; nested nav, an NCX, and the contents as the first page
- [ADR-266](266-every-formula-is-shapes-unless-a-picture-or-a-clip-reaches-it.md) — **Every formula is drawn as shapes unless a picture, a clip or a dash reaches it**
  — supersedes ADR-263 §2's page refusal and §3's ground: a picture or a clipped, masked, filtered or part-transparent mark is the box it is drawn within and refuses only what it reaches; a ground under the whole frame is left out; a mark that cannot take the text's colour writes the formula in its own colours on white; the pixel cap is a picture's alone
- [ADR-267](267-a-tagged-table-stands-where-its-words-do-on-a-page-read-from-the-proposal.md) — **A tagged table stands where its words do on a page read from the proposal**
  — extends ADR-245: `withTreeTables` puts each tree Table in place of the run of proposal paragraphs holding exactly its words, cells styled by `withStyles`, never at a formula's cost; untagged tables still need a ruled grid (ADR-121)
- [ADR-268](268-a-table-ruled-across-and-not-down-is-read-for-the-export.md) — **A table ruled across and not down is read for the export**
  — supersedes ADR-121 for the export alone: three or more horizontal rules of the same two ends, a header between the first two, columns from the gaps no row crosses; refused, and left as paragraphs, wherever a row or a column cannot be told; the tagging proposer is unchanged
