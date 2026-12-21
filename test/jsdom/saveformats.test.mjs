// ADR-103 — an export with several formats is ONE button, and the Save dialog's Format line chooses.
//
// Three families go through it: this page's table (xlsx / csv / ods), form data (csv / json / xfdf)
// and pages as images (this page PNG / every page ZIP). What is held here, per family where this
// tier can drive it:
//
//   * the bytes written are the SELECTED format's, never another's under its name — including when
//     the format is changed after the dialog opened;
//   * the name's extension follows the format only while the name is the dialog's own;
//   * a maker that takes time says so, holds Save, and a failure stays in the dialog;
//   * a refusal that used to come before the dialog still does (no text on the page, no form);
//   * what the export acts on is what was open at the PRESS, not at Save;
//   * a save with no formats is the dialog it always was.
//
// ## What this cannot see
//
// - A picture actually rendered: jsdom has no canvas, so the two "Pages as images" makers always
//   FAIL here after the bake. That is used — it is the failure path — and the success path (a PNG
//   and a ZIP written under their own names) is tier 3's, `test/ui/filemenu.test.mjs`.
// - Layout: that the Format line lines up with the name field, and focus rings.
// - A real screen reader hearing "Preparing…". The live region's attributes are asserted, not speech.
// - What a screen reader does with the page count: it is asserted to sit in an `aria-hidden` child
//   of the live region, not that any reader stays quiet about it. And how long a real render takes.
//
// One boot per file — see boot.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot, BOOT_ROUTES } from './boot.mjs';
import { setNextDocument, setDataGate } from './stub-pdfjs.mjs';

const written = [];        // every /api/write: { dir, name, bytes, overwrite }
let existing = new Set();  // names /api/write answers 412 for until `overwrite` is sent
let formAnswer = null;     // a Response the form-data route gives instead of the format's bytes
let tableAnswer = null;    // likewise for /api/table
let calls = [];
let docAnswer = null;      // a Response the document export gives instead of the format's bytes
let docFacts = '{"source":"proposal"}';
let docRev = null;         // the revision the document export says it read at (X-Nib-Doc-Rev, ADR-146)
let docGate = null;        // a promise the document export waits on before it answers (a view switch lands meanwhile)
let formatGate = null;     // likewise, for every format but md: the first read answers, the Save's read waits
let docFactsBy = null;     // X-Nib-Export by format, where a test gives each format its own facts (PLAN-pdf-maths D9)
let writeGate = null;      // a promise /api/write waits on before it answers (a second press lands meanwhile)
const docSignals = {};     // the AbortSignal each format's last request carried
const docBodies = {};      // the body each format's last request carried (a cover's FormData, ADR-250)
const formatOf = () => new URL('http://x' + calls.at(-1).url.replace(/^https?:\/\/[^/]+/, '')).searchParams.get('format');

// Whether pdftocairo is found, as /api/status says (ADR-205); a test flips it and asks again through a recheck button.
let svgTool = true;
const h = await boot({
  routes: {
    '/api/status': () => ({ ...BOOT_ROUTES['/api/status'], svgExport: svgTool }),
    '/api/export/svg': () => new Response('<svg>DRAWN</svg>', { status: 200, headers: { 'Content-Type': 'image/svg+xml' } }),
    '/api/listdir': { path: '/home/someone/nib', parent: '/home/someone', dirs: [], files: [] },
    '/api/open': (opts) => {
      const { path: p } = JSON.parse(opts.body);
      const name = p.split('/').pop();
      return { id: 'sf:' + name, name, path: p, canSave: true, signature: { state: 'unsigned' }, canUndo: false, canRedo: false };
    },
    // Each format answers bytes that NAME it, so "which bytes were written" is readable.
    '/api/table': () => tableAnswer || new Response('TABLE-AS-' + formatOf(), { status: 200 }),
    '/api/form-data': () => formAnswer || new Response('FORM-AS-' + formatOf(), { status: 200 }),
    '/api/assemble': () => new Response('PICTURES', { status: 200 }),
    '/api/extract-images': () => new Response('ZIPPED', { status: 200, headers: { 'X-Image-Count': '2' } }),
    '/api/export/document': async (opts) => {
      const format = formatOf();
      docSignals[format] = opts.signal;
      docBodies[format] = opts.body;
      if (docGate) await docGate;
      if (formatGate && format !== 'md') await formatGate;
      const facts = (docFactsBy && docFactsBy[format]) || docFacts;
      return docAnswer || new Response('DOC-AS-' + format, { status: 200, headers: { 'X-Nib-Export': facts, ...(docRev == null ? {} : { 'X-Nib-Doc-Rev': docRev }) } });
    },
    '/api/close': { name: '', path: '', canSave: false, signature: { state: '' }, canUndo: false, canRedo: false },
    '/api/write': async (opts) => {
      if (writeGate) await writeGate;
      const f = opts.body;
      const name = f.get('name');
      if (existing.has(name) && !f.get('overwrite')) return new Response(JSON.stringify({ error: 'exists' }), { status: 412 });
      written.push({ dir: f.get('dir'), name, bytes: await textOf(f.get('data')), overwrite: !!f.get('overwrite') });
      return { path: f.get('dir') + '/' + name };
    },
  },
});
const { document: doc, settle } = h;
calls = h.calls;

// **Two harness seams, neither of them the app's.** A stubbed route answers a NODE `Response`, so
// `res.blob()` is a Node Blob, and jsdom's `FormData.append` refuses anything but its own Blob; and
// jsdom's Blob has no `.text()`. In a browser there is one Blob. So the form the save posts is a
// plain field list here, and the bytes are read whichever kind they are.
globalThis.FormData = class {
  #f = new Map();
  append(k, v) { if (!this.#f.has(k)) this.#f.set(k, v); }
  get(k) { return this.#f.has(k) ? this.#f.get(k) : null; }
};
function textOf(b) {
  if (typeof b.text === 'function') return b.text();
  return new Promise((resolve, reject) => {
    const r = new h.window.FileReader();
    r.onload = () => resolve(r.result);
    r.onerror = () => reject(r.error);
    r.readAsText(b);
  });
}
const $ = (id) => doc.getElementById(id);
const toastText = () => ($('toast') || { textContent: '' }).textContent;
const tabs = () => [...doc.querySelectorAll('#tabstrip .tab')];
const optionLabels = () => [...$('saveAsFormat').options].map((o) => o.textContent);
const requests = (frag, from = 0) => calls.slice(from).filter((c) => c.url.includes(frag));

async function open(name, opts = {}) {
  setNextDocument({ numPages: 3, text: 'Name Amount', ...opts });
  $('pathInput').value = '/tmp/nib-harness/' + name;
  $('openGo').click();
  await settle();
}
// The Format line of Pages as images (ADR-189): the ZIP of every page is the sixth entry.
const EVERY_PAGE_ZIP = 6;
async function choose(i) {
  const sel = $('saveAsFormat');
  sel.selectedIndex = i;
  sel.dispatchEvent(new h.window.Event('change', { bubbles: true }));
  await settle();
}
async function save() { $('saveAsGo').click(); await settle(); }
async function cancel() { if (!$('saveAsModal').hidden) { $('saveAsCancel').click(); await settle(); } }

await open('ledger.pdf');

test.afterEach(async () => {
  setDataGate(null);
  formAnswer = null; tableAnswer = null; existing = new Set();
  await cancel();
});

// ── A save with no formats is the dialog it always was ──────────────────────
test('an export with one format shows no Format line and writes its bytes', async () => {
  written.length = 0;
  $('exportImagesBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the pictures export opened no save dialog');
  assert.equal($('saveAsFormatRow').hidden, true, 'a save with one format shows a Format line');
  assert.equal($('saveAsName').value, 'ledger-images.zip');
  assert.equal($('saveAsStatus').textContent, '');
  await save();
  assert.equal(written.length, 1, 'the save wrote nothing');
  assert.equal(written[0].name, 'ledger-images.zip');
  assert.equal(written[0].dir, '/home/someone/nib');
  assert.equal(written[0].bytes, 'ZIPPED', 'the bytes written are not the pictures');
  assert.equal($('saveAsModal').hidden, true, 'the dialog stayed open after a save that worked');
});

test('a Format line left over from the last export is gone at the next ordinary save', async () => {
  $('exportTableBtn').click();
  await settle();
  assert.equal($('saveAsFormatRow').hidden, false, 'stimulus: the table export showed no Format line');
  await cancel();
  written.length = 0;
  $('exportImagesBtn').click();
  await settle();
  assert.equal($('saveAsFormatRow').hidden, true, 'the Format line survived into a save that has one format');
  await save();
  assert.equal(written.length, 1);
  assert.equal(written[0].bytes, 'ZIPPED', 'an ordinary save wrote the last export\'s bytes');
});

// ── The dialog's shape ──────────────────────────────────────────────────────
test('the Format line is labelled, sits between name and folder, and the status is a polite live region', async () => {
  $('exportTableBtn').click();
  await settle();
  const sel = $('saveAsFormat');
  assert.equal(sel.closest('label')?.textContent.trim().startsWith('Format'), true, 'the Format select has no visible label');
  // A hidden row is not in the focus order: Author and Cover are Document as…'s alone (ADR-250).
  const order = [...$('saveAsModal').querySelectorAll('input, select')].filter((e) => !e.closest('[hidden]')).map((e) => e.id);
  assert.deepEqual(order, ['saveAsName', 'saveAsFormat', 'saveAsDir'], 'the dialog\'s focus order is not name → format → folder');
  const all = [...$('saveAsModal').querySelectorAll('input, select')].map((e) => e.id);
  assert.deepEqual(all, ['saveAsName', 'saveAsFormat', 'saveAsAuthor', 'saveAsCover', 'saveAsDir'], 'Author and Cover do not sit between the Format line and the folder');
  const status = $('saveAsStatus');
  assert.equal(status.getAttribute('role'), 'status');
  assert.equal(status.getAttribute('aria-live'), 'polite');
  assert.equal(doc.activeElement, $('saveAsName'), 'focus did not land on the name field');
});

// ── This page's table ───────────────────────────────────────────────────────
test('the table export offers three formats and writes the selected one under its extension', async () => {
  written.length = 0;
  const from = calls.length;
  $('exportTableBtn').click();
  await settle();
  assert.deepEqual(optionLabels(), ['Excel workbook (.xlsx)', 'Comma-separated values (.csv)', 'OpenDocument spreadsheet (.ods)']);
  assert.equal($('saveAsTitle').textContent, 'Export table');
  assert.equal($('saveAsName').value, 'ledger-p1-table.xlsx');
  assert.equal(requests('/api/table', from).length, 0, 'a format was serialised before anyone asked for it');

  // Switched TWICE after the dialog opened: the bytes must be the last selection's.
  await choose(1);
  assert.equal($('saveAsName').value, 'ledger-p1-table.csv', 'the name did not follow the format');
  await choose(2);
  assert.equal($('saveAsName').value, 'ledger-p1-table.ods', 'the name did not follow the format the second time');
  await save();
  assert.equal(written.length, 1, 'nothing was written');
  assert.deepEqual({ name: written[0].name, bytes: written[0].bytes }, { name: 'ledger-p1-table.ods', bytes: 'TABLE-AS-ods' },
    'the file written is not the selected format\'s bytes under the selected format\'s name');
  assert.deepEqual(requests('/api/table', from).map((c) => c.url.split('format=')[1]), ['ods'],
    'formats nobody saved were serialised');
  assert.equal($('saveAsModal').hidden, true);
});

test('the default table format is xlsx, written without touching the Format line', async () => {
  written.length = 0;
  $('exportTableBtn').click();
  await settle();
  await save();
  assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['ledger-p1-table.xlsx', 'TABLE-AS-xlsx']]);
});

test('a page with no text is refused before any dialog', async () => {
  await open('scan.pdf', { text: '' });
  const from = calls.length;
  $('exportTableBtn').click();
  await settle();
  assert.match(toastText(), /No text on this page to extract/);
  assert.equal($('saveAsModal').hidden, true, 'a page with nothing to extract opened the save dialog');
  assert.equal(requests('/api/table', from).length, 0);
  tabs().find((t) => t.textContent.includes('scan.pdf')).querySelector('.tabclose').click();
  await settle();
  assert.equal(tabs().length, 1, 'cleanup: the scan is still open');
});

test('a spreadsheet the server could not build is said in the dialog, which stays open', async () => {
  written.length = 0;
  $('exportTableBtn').click();
  await settle();
  tableAnswer = new Response('nope', { status: 500 });
  await save();
  assert.equal(written.length, 0, 'a failed export wrote a file');
  assert.equal($('saveAsModal').hidden, false, 'the dialog closed on a failure');
  assert.equal($('saveAsStatus').textContent, 'Could not build the spreadsheet');
  assert.equal($('saveAsGo').disabled, false, 'Save was left disabled after a failure, so there is no retry');
  assert.equal($('saveAsFormat').disabled, false);
  // And the retry works, with the bytes of the format selected THEN.
  tableAnswer = null;
  await choose(1);
  assert.equal($('saveAsStatus').textContent, '', 'the failure is still shown after the format changed');
  await save();
  assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['ledger-p1-table.csv', 'TABLE-AS-csv']]);
});

// ── The name follows the format only while it is the dialog's own ────────────
test('a typed name is kept: a known extension is swapped, anything else is left alone', async () => {
  written.length = 0;
  $('exportTableBtn').click();
  await settle();
  const name = $('saveAsName');

  name.value = 'March figures.xlsx';
  await choose(1);
  assert.equal(name.value, 'March figures.csv', 'a typed name with the old format\'s extension did not take the new one');

  name.value = 'March figures';
  await choose(2);
  assert.equal(name.value, 'March figures', 'a second extension was appended to a name typed without one');

  name.value = 'March.figures.final';
  await choose(0);
  assert.equal(name.value, 'March.figures.final', 'a typed name with an extension of its own was rewritten');

  // The bytes are still the selected format's, whatever the name says.
  await save();
  assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['March.figures.final', 'TABLE-AS-xlsx']]);
});

// ── Form data ───────────────────────────────────────────────────────────────
test('the form export offers three formats; csv is fetched at the press and the others when saved', async () => {
  written.length = 0;
  const from = calls.length;
  $('exportFormBtn').click();
  await settle();
  assert.deepEqual(optionLabels(), ['Comma-separated values (.csv)', 'JSON (.json)', 'XFDF — for Acrobat and Foxit (.xfdf)']);
  assert.equal($('saveAsName').value, 'ledger-form.csv');
  assert.deepEqual(requests('/api/form-data', from).map((c) => c.url.split('format=')[1]), ['csv']);

  await choose(2);
  assert.equal($('saveAsName').value, 'ledger-form.xfdf');
  await save();
  assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['ledger-form.xfdf', 'FORM-AS-xfdf']],
    'the file written is not the selected format\'s — the csv fetched at the press went out under the xfdf name, or the reverse');
  assert.equal(requests('/api/form-data', from).every((c) => c.headers['X-Nib-Doc'] === 'sf:ledger.pdf'), true,
    'a form-data request did not name the document');
});

test('switching back to the default writes the default\'s bytes, not the last one made', async () => {
  written.length = 0;
  $('exportFormBtn').click();
  await settle();
  // Make json fail-free but UNSAVED is impossible — a maker runs only at Save — so save json to a
  // name that exists and decline the replace: json's bytes are now made and held, the dialog open.
  await choose(1);
  existing = new Set(['ledger-form.json']);
  h.setConfirmAnswer(false);
  await save();
  h.setConfirmAnswer(true);
  assert.equal(written.length, 0, 'setup: the declined replace wrote the file anyway');
  assert.equal($('saveAsModal').hidden, false, 'setup: declining the replace closed the dialog');
  await choose(0);
  await save();
  assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['ledger-form.csv', 'FORM-AS-csv']]);
});

test('a document with no form is refused before any dialog, in the server\'s words', async () => {
  const from = calls.length;
  formAnswer = new Response(JSON.stringify({ error: 'this document has no form fields' }), { status: 422, headers: { 'Content-Type': 'application/json' } });
  $('exportFormBtn').click();
  await settle();
  assert.match(toastText(), /no form fields/);
  assert.equal($('saveAsModal').hidden, true, 'a document with no form opened the save dialog');
  assert.equal(requests('/api/form-data', from).length, 1);
});

test('the 412 replace flow still asks, and writes the selected format when the answer is yes', async () => {
  written.length = 0;
  $('exportFormBtn').click();
  await settle();
  await choose(1);
  existing = new Set(['ledger-form.json']);
  const asked = h.confirms.length;
  await save();
  assert.equal(h.confirms.length, asked + 1, 'a name already in the folder was not asked about');
  assert.match(h.confirms.at(-1), /ledger-form\.json already exists/);
  assert.deepEqual(written.map((w) => [w.name, w.bytes, w.overwrite]), [['ledger-form.json', 'FORM-AS-json', true]]);
});

test('the export is of the document open at the press, whatever is active at Save', async () => {
  await open('other.pdf');
  const [ledger, other] = ['ledger.pdf', 'other.pdf'].map((n) => tabs().find((t) => t.textContent.includes(n)));
  ledger.click();
  await settle();
  written.length = 0;
  const from = calls.length;
  $('exportFormBtn').click();
  await settle();
  other.click();                      // the user looks at the other document with the dialog open
  await settle();
  assert.equal(doc.querySelector('#tabstrip .tab.active').textContent.includes('other.pdf'), true, 'setup: the switch did not happen');
  await choose(1);
  await save();
  assert.deepEqual(requests('/api/form-data', from).map((c) => c.headers['X-Nib-Doc']), ['sf:ledger.pdf', 'sf:ledger.pdf'],
    'a format fetched at Save named the document active THEN, not the one the export was pressed for');
  assert.equal(written[0]?.name, 'ledger-form.json', 'the file is named for the document active at Save');
  other.querySelector('.tabclose').click();
  await settle();
  assert.equal(tabs().length, 1, 'cleanup: the second document is still open');
});

// ── Pages as images ─────────────────────────────────────────────────────────
// A thenable the stub's getData() awaits: it counts each render that STARTED and holds them all.
function renderGate() {
  const waiting = [];
  return { started: () => waiting.length, release: () => waiting.splice(0).forEach((r) => r()), then(r) { waiting.push(r); } };
}

test('pages as images offers this page or every page, named for each', async () => {
  const from = calls.length;
  $('exportPagesBtn').click();
  await settle();
  assert.deepEqual(optionLabels(), [
    'This page (PNG, .png)', 'This page (JPEG, .jpg)', 'This page (WebP, .webp) — this browser cannot write WebP',
    'This page (GIF, .gif)', 'This page (BMP, .bmp)', 'This page (SVG, .svg)', 'Every page (ZIP of PNGs, .zip)', 'Every page (TIFF, .tiff)',
    'Every page (comic book, .cbz)',
  ]);
  assert.equal($('saveAsTitle').textContent, 'Export pages as images');
  assert.equal($('saveAsName').value, 'ledger-page1.png');
  await choose(EVERY_PAGE_ZIP);
  assert.equal($('saveAsName').value, 'ledger-pages.zip', 'the name did not become the every-page name');
  await choose(0);
  assert.equal($('saveAsName').value, 'ledger-page1.png');
  assert.equal(requests('/api/assemble', from).length, 0, 'the every-page render ran before Save was pressed');
});

test('a format this browser cannot write stays on the line with its reason, and Save is off until another is chosen (ADR-189)', async () => {
  $('exportPagesBtn').click();
  await settle();
  // The first entry says what it keeps, and the select is described by that note.
  assert.match($('saveAsNote').textContent, /picture of this page/i, 'the first format has no note');
  assert.equal($('saveAsNote').hidden, false);
  assert.equal($('saveAsFormat').getAttribute('aria-describedby'), 'saveAsNote');
  // jsdom has no canvas, so WebP is the unavailable entry: selectable (not a disabled option), reason in the status.
  const webp = [...$('saveAsFormat').options].findIndex((o) => /WebP/.test(o.textContent));
  assert.ok(webp > 0, 'stimulus: there is no WebP entry on the line');
  assert.equal($('saveAsFormat').options[webp].disabled, false, 'the unavailable format is a disabled option, which assistive technology skips');
  await choose(webp);
  assert.match($('saveAsStatus').textContent, /cannot write WebP/);
  assert.equal($('saveAsGo').disabled, true, 'Save is on for a format that cannot be written');
  await choose(0);
  assert.equal($('saveAsGo').disabled, false, 'choosing a writable format did not turn Save back on');
  assert.equal($('saveAsStatus').textContent, '', 'the reason outlived the choice');
  await cancel();
  assert.equal($('saveAsNote').hidden, true, 'the note outlived the dialog');
});

test('a render in progress says Preparing once, holds Save and the format, and a second press starts nothing', async () => {
  written.length = 0;
  $('exportPagesBtn').click();
  await settle();
  await choose(EVERY_PAGE_ZIP);
  const gate = renderGate();
  setDataGate(gate);
  await save();
  assert.equal(gate.started(), 1, 'stimulus: Save started no render');
  assert.equal($('saveAsStatus').textContent, 'Preparing…');
  assert.equal($('saveAsGo').disabled, true, 'Save is still pressable while the pictures are being made');
  assert.equal($('saveAsFormat').disabled, true, 'the format can be changed under the bytes being made');
  // The button is disabled, so drive the handler itself: the guard must hold without the attribute.
  // Not awaited: with the guard gone this call would wait on the held render, and the test must
  // fail on the count below rather than hang.
  $('saveAsGo').onclick();
  await settle();
  assert.equal(gate.started(), 1, 'a second press started a second render');

  // jsdom cannot draw, so the render FAILS once released — which is the failure path.
  gate.release();
  setDataGate(null);
  await settle(30);
  assert.equal(written.length, 0, 'a render that failed wrote a file');
  assert.equal($('saveAsModal').hidden, false, 'the dialog closed on a failed render');
  assert.notEqual($('saveAsStatus').textContent, 'Preparing…', 'the dialog still says it is working after the render failed');
  assert.notEqual($('saveAsStatus').textContent, '', 'a failed render said nothing');
  assert.equal($('saveAsGo').disabled, false, 'Save was left disabled after the failure');
  assert.equal($('saveAsFormat').disabled, false, 'the format was left disabled after the failure');
});

test('a render that outlives a cancelled dialog writes nothing and does not touch the next one', async () => {
  written.length = 0;
  $('exportPagesBtn').click();
  await settle();
  const gate = renderGate();
  setDataGate(gate);
  await save();
  assert.equal(gate.started(), 1, 'stimulus: Save started no render');
  $('saveAsCancel').click();
  await settle();
  // A different export opens while the first render is still held.
  $('exportTableBtn').click();
  await settle();
  assert.equal($('saveAsGo').disabled, false, 'the new dialog opened with Save disabled by the old render');
  assert.equal($('saveAsStatus').textContent, '', 'the new dialog opened saying Preparing…');
  gate.release();
  setDataGate(null);
  await settle(30);
  assert.equal(written.length, 0, 'the cancelled export wrote a file');
  assert.equal($('saveAsStatus').textContent, '', 'the old render\'s failure was written into the new dialog');
  assert.equal($('saveAsGo').disabled, false);
  assert.equal($('saveAsName').value, 'ledger-p1-table.xlsx', 'the new dialog\'s name was disturbed');
});

test('a document closed with the dialog open is not exported — and neither is the one opened in its place', async () => {
  written.length = 0;
  $('exportPagesBtn').click();
  await settle();
  // The last document: closing it resets the view record, and the next open REUSES that record.
  doc.querySelector('#tabstrip .tab.active .tabclose').click();
  await settle();
  assert.equal($('viewerWrap').className, '', 'setup: the document did not close');
  await open('stranger.pdf');
  assert.equal(tabs().length, 1, 'setup: the second document did not open into the first one\'s place');
  const gate = renderGate();
  setDataGate(gate);
  await save();
  assert.equal(gate.started(), 0, 'a render started for a document that was not the one the export was pressed for');
  assert.equal($('saveAsStatus').textContent, 'That document is no longer open');
  assert.equal($('saveAsModal').hidden, false);
  assert.equal(written.length, 0);
});

// ── A long render says how far it is, and stops when the dialog is cancelled (/pending 852) ──
// jsdom cannot draw, so the page "renders" (the stub's opt-in) and the picture is held at toBlob —
// the last await of each page — which makes the loop steppable one page at a time.
function pageGate() {
  const proto = h.window.HTMLCanvasElement.prototype;
  const was = proto.toBlob;
  const wasCtx = proto.getContext;
  proto.getContext = () => null;     // jsdom's own logs "not implemented" once per page
  const waiting = [];
  let started = 0;
  proto.toBlob = function (cb) { started++; waiting.push(() => cb(new h.window.Blob(['p']))); };
  return {
    started: () => started,
    next: async () => { waiting.shift()(); await settle(); },
    restore: () => { proto.toBlob = was; proto.getContext = wasCtx; },
  };
}
async function everyPageOf(name, numPages) {
  await open(name, { numPages, renders: true });
  $('exportPagesBtn').click();
  await settle();
  await choose(EVERY_PAGE_ZIP);
}
async function closeActive() {
  await cancel();
  doc.querySelector('#tabstrip .tab.active .tabclose').click();
  await settle();
}

test('an every-page render counts its pages in the status, unspoken, and one page has no count', async () => {
  const gate = pageGate();
  try {
    await everyPageOf('five.pdf', 5);
    await save();
    assert.equal(gate.started(), 1, 'stimulus: Save did not reach the first page');
    assert.equal($('saveAsStatus').textContent, 'Preparing… page 1 of 5');
    await gate.next();
    assert.equal($('saveAsStatus').textContent, 'Preparing… page 2 of 5', 'the count did not follow the render');
    const count = $('saveAsStatus').querySelector('span');
    assert.equal(count.getAttribute('aria-hidden'), 'true', 'the count is spoken: a polite live region would announce every page');
    assert.equal($('saveAsStatus').firstChild.textContent, 'Preparing…', 'the announced words changed with the count');
    assert.equal($('saveAsStatus').querySelectorAll('span').length, 1, 'each page added a count instead of replacing it');
    await closeActive();

    await everyPageOf('one.pdf', 1);
    const before = gate.started();
    await save();
    assert.equal(gate.started(), before + 1, 'stimulus: the one-page render did not start');
    assert.equal($('saveAsStatus').textContent, 'Preparing…', 'a one-page render counted its page');
    await closeActive();
  } finally {
    gate.restore();
  }
});

test('cancelling an every-page render stops it at the next page and uploads nothing', async () => {
  const gate = pageGate();
  try {
    await everyPageOf('long.pdf', 5);
    const from = calls.length;
    await save();
    await gate.next();
    assert.equal(gate.started(), 2, 'stimulus: the render is not on its second page');
    $('saveAsCancel').click();
    await settle();
    await gate.next();                 // the page in flight finishes; the loop must not take another
    await settle(30);
    assert.equal(gate.started(), 2, 'the render went on to the next page after Cancel');
    assert.equal(requests('/api/assemble', from).length, 0, 'a cancelled export was uploaded');
    assert.equal($('saveAsStatus').textContent, '', 'the cancelled render wrote into the closed dialog');

    // Cancel during the LAST page: the loop has no next page to stop at, so the upload must ask too.
    $('exportPagesBtn').click();
    await settle();
    await choose(EVERY_PAGE_ZIP);
    await save();
    for (let i = 0; i < 4; i++) await gate.next();
    assert.equal($('saveAsStatus').textContent, 'Preparing… page 5 of 5', 'stimulus: the render is not on its last page');
    $('saveAsCancel').click();
    await settle();
    await gate.next();
    await settle(30);
    assert.equal(requests('/api/assemble', from).length, 0, 'an export cancelled on its last page was uploaded');

    // And the check costs an export nobody cancelled nothing: every page, one upload, one file.
    written.length = 0;
    $('exportPagesBtn').click();
    await settle();
    await choose(EVERY_PAGE_ZIP);
    await save();
    for (let i = 0; i < 5; i++) await gate.next();
    await settle(30);
    assert.equal(requests('/api/assemble', from).length, 1, 'an uncancelled export was not uploaded exactly once');
    assert.deepEqual(written.map((w) => [w.name, w.bytes]), [['long-pages.zip', 'PICTURES']]);
    await closeActive();
  } finally {
    gate.restore();
  }
});

// ── Flatten and Reduce render every page with no Save dialog open (/pending 852) ──
// Flatten says so in the reading note — the surface a command's read of a scan already uses — with the page count
// and its Stop; Reduce in its own dialog, on its one busy line, with its Cancel. Both through the press shape the
// Save dialog hands its makers. Not seen here: the note's place on screen, and a real render's pace (tier 3's).
const noteLine = () => { const n = $('readingNote'); return n && !n.hidden ? n.firstChild : null; };
const noteText = () => (noteLine() ? noteLine().textContent : '');

test('Flatten counts its pages in the reading note, and Stop ends it at the next page with nothing uploaded and no dialog', async () => {
  const gate = pageGate();
  try {
    await open('flat.pdf', { numPages: 5, renders: true });
    const from = calls.length;
    $('saveFlatBtn').click();
    await settle();
    assert.equal(gate.started(), 1, 'stimulus: Flatten did not reach the first page');
    assert.equal(noteText(), 'Preparing a flattened copy… page 1 of 5');
    await gate.next();
    assert.equal(noteText(), 'Preparing a flattened copy… page 2 of 5', 'the count did not follow the render');
    const count = noteLine().querySelector('span');
    assert.equal(count.getAttribute('aria-hidden'), 'true', 'the count is spoken: the note is a polite live region');
    assert.equal(noteLine().firstChild.textContent, 'Preparing a flattened copy…', 'the announced words changed with the count');
    assert.equal(noteLine().querySelectorAll('span').length, 1, 'each page added a count instead of replacing it');

    // A second press while it works starts nothing.
    $('saveFlatBtn').click();
    await settle();
    assert.equal(gate.started(), 2, 'a second press started a second render');

    $('readingStop').click();
    await settle();
    await gate.next();                 // the page in flight finishes; the loop must not take another
    await settle(30);
    assert.equal(gate.started(), 2, 'the render went on to the next page after Stop');
    assert.equal(requests('/api/assemble', from).length, 0, 'a stopped flatten was uploaded');
    assert.equal(noteText(), '', 'the note stayed up after the render stopped');
    assert.equal($('saveAsModal').hidden, true, 'a stopped flatten opened the Save dialog');
    assert.match(toastText(), /Stopped/);

    // Stop during the LAST page: the loop has no next page to stop at, so the upload must ask too.
    $('saveFlatBtn').click();
    await settle();
    for (let i = 0; i < 4; i++) await gate.next();
    assert.equal(noteText(), 'Preparing a flattened copy… page 5 of 5', 'stimulus: the render is not on its last page');
    $('readingStop').click();
    await settle();
    await gate.next();
    await settle(30);
    assert.equal(requests('/api/assemble', from).length, 0, 'a flatten stopped on its last page was uploaded');
    assert.equal($('saveAsModal').hidden, true);

    // And Escape is the same Stop while no dialog is in front.
    $('saveFlatBtn').click();
    await settle();
    doc.dispatchEvent(new h.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    await settle();
    await gate.next();
    await settle(30);
    assert.equal(requests('/api/assemble', from).length, 0, 'Escape did not stop the flatten');
    assert.equal(noteText(), '');

    // A flatten nobody stopped: every page, one upload, the Save dialog, and the note taken down.
    const before = gate.started();
    $('saveFlatBtn').click();
    await settle();
    for (let i = 0; i < 5; i++) await gate.next();
    await settle(30);
    assert.equal(gate.started(), before + 5, 'an unstopped flatten did not render every page');
    assert.equal(requests('/api/assemble', from).length, 1, 'an unstopped flatten was not uploaded exactly once');
    assert.equal($('saveAsModal').hidden, false, 'the Save dialog did not open');
    assert.equal($('saveAsName').value, 'flat-flattened.pdf');
    assert.equal(noteText(), '', 'the note stayed up beside the Save dialog');
    await closeActive();
  } finally {
    gate.restore();
  }
});

test('Reduce counts its pages on its button, and Cancel stops the render and keeps its result out of the next dialog', async () => {
  const gate = pageGate();
  // The JPEG path paints a white ground first (JPEG has no alpha), so it needs a context to paint on.
  h.window.HTMLCanvasElement.prototype.getContext = () => ({ fillRect() {} });
  const compress = async () => {
    $('reduceBtn').click();
    await settle();
    const radio = $('reduceModal').querySelector('input[value="compress"]');
    radio.checked = true;
    radio.dispatchEvent(new h.window.Event('change', { bubbles: true }));
    $('reduceGo').click();
    await settle();
  };
  try {
    await open('big.pdf', { numPages: 5, renders: true });
    const from = calls.length;
    await compress();
    assert.equal(gate.started(), 1, 'stimulus: Reduce did not reach the first page');
    assert.equal($('reduceGo').disabled, true);
    assert.equal($('reduceGo').textContent, 'Working… page 1 of 5');
    await gate.next();
    assert.equal($('reduceGo').textContent, 'Working… page 2 of 5', 'the count did not follow the render');
    $('reduceCancel').click();
    await settle();
    assert.equal($('reduceModal').hidden, true);
    await gate.next();                 // the page in flight finishes; the loop must not take another
    await settle(30);
    assert.equal(gate.started(), 2, 'the render went on to the next page after Cancel');
    assert.equal(requests('/api/assemble', from).length, 0, 'a cancelled reduce was uploaded');

    // The dialog opened again is a fresh one: its button is ready, and the cancelled press wrote nothing into it.
    $('reduceBtn').click();
    await settle();
    assert.equal($('reduceGo').disabled, false, 'the cancelled press left the button disabled');
    assert.equal($('reduceGo').textContent, 'Reduce');
    assert.equal($('reduceSave').hidden, true, 'the cancelled press offered a Save');
    assert.equal($('reduceResult').hidden, true);
    $('reduceCancel').click();
    await settle();

    // A reduce nobody cancelled: every page, one upload, the sizes and the Save.
    const before = gate.started();
    await compress();
    for (let i = 0; i < 5; i++) await gate.next();
    await settle(30);
    assert.equal(gate.started(), before + 5, 'an uncancelled reduce did not render every page');
    assert.equal(requests('/api/assemble', from).length, 1, 'an uncancelled reduce was not uploaded exactly once');
    assert.equal($('reduceResult').hidden, false, 'the sizes were not shown');
    assert.equal($('reduceSave').hidden, false, 'Save was not offered');
    assert.equal($('reduceGo').textContent, 'Reduce');
    $('reduceCancel').click();
    await settle();
    await closeActive();
  } finally {
    gate.restore();
  }
});

// ── Document as… (ADR-193): one button, three formats, the server's bytes, its facts in words ──────
test('Document as… offers Markdown, a web page, plain text, Word and OpenDocument, and writes the SELECTED format\'s bytes', async () => {
  written.length = 0;
  docFacts = JSON.stringify({ source: 'tree', droppedLinks: 3, placeholderImages: 1, tablesAsText: 2, bidiControls: 3, artifactText: 2, flaggedPages: [{ page: 4, cause: 'layout' }], scannedPages: [2] });
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the document export opened no save dialog');
  assert.deepEqual([...$('saveAsFormat').options].map((o) => o.textContent), ['Markdown (.md)', 'Web page (.html)', 'Plain text (.txt)', 'Word (.docx)', 'OpenDocument text (.odt)', 'E-book (.epub)', 'PowerPoint (.pptx)']);
  assert.equal($('saveAsName').value, 'stranger.md');
  const note = $('saveAsNote').textContent;
  assert.match(note, /3 links to other pages or places became plain text/);
  assert.match(note, /1 picture could not be carried/);
  assert.match(note, /2 tables too large to keep as a table are written as lines of text, one line per row/);
  assert.match(note, /3 text-direction controls were removed from the text/);
  assert.match(note, /2 pieces of text the document marks as decoration \(page numbers, running headers, watermarks\) were left out/);
  assert.match(note, /Page 2 is a scan, exported as a picture/);
  assert.match(note, /Page 4 was read as best it could/);
  assert.match(note, /not saved is not in it/, 'the note does not say unsaved edits are not exported (W8)');
  $('saveAsFormat').selectedIndex = 1;
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  assert.equal($('saveAsName').value, 'stranger.html');
  await save();
  assert.equal(written.length, 1);
  assert.equal(written[0].name, 'stranger.html');
  assert.equal(written[0].bytes, 'DOC-AS-html', 'the bytes written are not the selected format\'s');
});

test('Document as… asks for Word and OpenDocument by their own word and keeps their extension', async () => {
  written.length = 0;
  docFacts = JSON.stringify({ v: 1, source: 'tree' });
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the document export opened no save dialog');
  $('saveAsFormat').selectedIndex = 3;
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  assert.equal($('saveAsName').value, 'stranger.docx');
  assert.match($('saveAsNote').textContent, /Editable in Word/);
  assert.match($('saveAsNote').textContent, /page layout is not/);
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-docx');
  written.length = 0;
  $('exportDocBtn').click();
  await settle();
  $('saveAsFormat').selectedIndex = 4;
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  assert.equal($('saveAsName').value, 'stranger.odt');
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-odt');
  written.length = 0;
  $('exportDocBtn').click();
  await settle();
  $('saveAsFormat').selectedIndex = 5;
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  assert.equal($('saveAsName').value, 'stranger.epub');
  assert.match($('saveAsNote').textContent, /e-readers/);
  assert.match($('saveAsNote').textContent, /page layout is not/);
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-epub');
  written.length = 0;
  $('exportDocBtn').click();
  await settle();
  $('saveAsFormat').selectedIndex = 6;
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  assert.equal($('saveAsName').value, 'stranger.pptx');
  assert.match($('saveAsNote').textContent, /One slide per page/);
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-pptx');
});

test('Document as… asks for the format at Save by naming the revision the first read was made at (ADR-146, /pending 941 #5)', async () => {
  await open('revision.pdf');
  docRev = '7';
  const from = calls.length;
  $('exportDocBtn').click();
  await settle();
  $('saveAsFormat').selectedIndex = 3; // Word: not the Markdown the press already read
  $('saveAsFormat').dispatchEvent(new h.window.Event('change'));
  await save();
  docRev = null;
  const reqs = requests('/api/export/document', from).map((c) => new URL('http://x' + c.url.replace(/^https?:\/\/[^/]+/, '')).searchParams);
  assert.equal(reqs.length, 2, 'the press reads once and Save asks once more');
  assert.equal(reqs[0].get('format'), 'md');
  assert.equal(reqs[0].has('baseRev'), false, 'the first read has nothing to name');
  assert.equal(reqs[1].get('format'), 'docx');
  assert.equal(reqs[1].get('baseRev'), '7', 'the Save request must name the revision the first answer reported');
  await cancel();
});

test('Document as… says in the server\'s words why there is nothing to export, and opens no dialog', async () => {
  docAnswer = new Response('{"error":"This document has no text or pictures to export","cause":"empty"}', { status: 422 });
  $('exportDocBtn').click();
  await settle();
  docAnswer = null;
  assert.equal($('saveAsModal').hidden, true);
  assert.equal(toastText(), 'This document has no text or pictures to export');
});

// ── Document as… acts on the document it captured (ADR-001, /pending 941) ───────────────────────
// Each await after the press is a place the user can look at another tab: the dialog then belongs to a document
// that is no longer in front, and says nothing — the press was for that one, and a dialog for it now is a surprise.
async function exportThenSwitchWhile(arrange) {
  await open('alpha.pdf');
  await open('beta.pdf');
  const [ledger, other] = ['alpha.pdf', 'beta.pdf'].map((n) => tabs().find((t) => t.textContent.includes(n)));
  ledger.click();
  await settle();
  let release; docGate = new Promise((r) => { release = r; });
  arrange(); // sets docAnswer for the case under test
  $('exportDocBtn').click();
  await settle();
  other.click();
  await settle();
  assert.equal(doc.querySelector('#tabstrip .tab.active').textContent.includes('beta.pdf'), true, 'setup: the switch did not happen');
  release();
  await settle(); await settle();
  const opened = !$('saveAsModal').hidden;
  docGate = null; docAnswer = null;
  await cancel();
  other.querySelector('.tabclose').click();
  await settle();
  ledger.querySelector('.tabclose').click();
  await settle();
  return opened;
}

test('Document as… says nothing when the view changed while the export was answering', async () => {
  const before = toastText();
  const opened = await exportThenSwitchWhile(() => {
    docAnswer = new Response('{"error":"The export of the document pressed on was refused","cause":"empty"}', { status: 422 });
  });
  assert.equal(opened, false, 'a dialog opened over a refused export');
  assert.equal(toastText(), before, 'a refusal for the document pressed on was spoken over another');
});

test('Document as… opens no dialog when the view changed while the export was answering', async () => {
  assert.equal(await exportThenSwitchWhile(() => {}), false, 'a dialog for the document pressed on opened over another');
});

test('Document as… opens no dialog when the view changed while the body was read', async () => {
  await open('alpha.pdf');
  await open('beta.pdf');
  const [ledger, other] = ['alpha.pdf', 'beta.pdf'].map((n) => tabs().find((t) => t.textContent.includes(n)));
  ledger.click();
  await settle();
  // The headers come at once and the body waits: the fetch resolves, the switch lands, then the blob does.
  let release; const bodyGate = new Promise((r) => { release = r; });
  const slow = new Response('MD', { status: 200, headers: { 'X-Nib-Export': '{"source":"tree"}' } });
  slow.blob = async () => { await bodyGate; return new Blob(['MD']); };
  docAnswer = slow;
  $('exportDocBtn').click();
  await settle();
  other.click();
  await settle();
  assert.equal(doc.querySelector('#tabstrip .tab.active').textContent.includes('beta.pdf'), true, 'setup: the switch did not happen');
  release();
  await settle(); await settle();
  const opened = !$('saveAsModal').hidden;
  docAnswer = null;
  await cancel();
  other.querySelector('.tabclose').click();
  await settle();
  ledger.querySelector('.tabclose').click();
  await settle();
  assert.equal(opened, false, 'a dialog for the document pressed on opened after the body was read over another');
});

test('SVG writes the server\'s drawing of this page, and without pdftocairo it stays on the line with its reason (ADR-205)', async () => {
  await open('svgdoc.pdf');
  const from = calls.length;
  $('exportPagesBtn').click();
  await settle();
  const svg = [...$('saveAsFormat').options].findIndex((o) => /SVG/.test(o.textContent));
  assert.ok(svg > 0, 'stimulus: there is no SVG entry on the line');
  await choose(svg);
  assert.equal($('saveAsName').value, 'svgdoc-page1.svg');
  assert.equal($('saveAsGo').disabled, false, 'Save is off although pdftocairo was found');
  await save();
  const asked = requests('/api/export/svg', from);
  assert.equal(asked.length, 1, 'the SVG was not asked for exactly once');
  assert.match(asked[0].url, /page=1\b/);
  assert.equal(written.at(-1).name, 'svgdoc-page1.svg');
  assert.equal(written.at(-1).bytes, '<svg>DRAWN</svg>', 'the bytes written are not the server\'s drawing');
  assert.equal(requests('/api/assemble', from).length, 0, 'the SVG went through the picture encoder');
  await cancel();
  // pdftocairo gone: the entry stays, says why in its label and status, and Save is off.
  svgTool = false;
  $('heifRecheck').click();
  await settle();
  $('exportPagesBtn').click();
  await settle();
  const off = [...$('saveAsFormat').options].findIndex((o) => /SVG/.test(o.textContent));
  assert.match($('saveAsFormat').options[off].textContent, /needs pdftocairo/);
  assert.equal($('saveAsFormat').options[off].disabled, false);
  await choose(off);
  assert.match($('saveAsStatus').textContent, /pdftocairo/);
  assert.equal($('saveAsGo').disabled, true, 'Save is on for a format that cannot be written');
  await cancel();
  svgTool = true;
});

// ── Formulas (PLAN-pdf-maths D6, D7, D9; ADR-231): each format's own facts, the missing tool, still working, abort ──
const MD_FORMULAS = JSON.stringify({ v: 1, source: 'proposal', formulasNotAsked: 8 });
const EPUB_PICTURES = JSON.stringify({ v: 1, source: 'proposal', formulasPicture: 6, formulasToolFailed: 2, formulasDegraded: 2 });

test('Document as… words each format\'s formulas from that format\'s own read, never from md\'s', async () => {
  await open('maths.pdf');
  svgTool = true;
  $('heifRecheck').click(); // the status as it stands now: an earlier test took pdftocairo away and gave it back
  await settle();
  docFactsBy = { md: MD_FORMULAS, epub: EPUB_PICTURES };
  written.length = 0;
  const toasts = [];
  const seen = new h.window.MutationObserver(() => { const t = $('toast'); if (t && t.textContent) toasts.push(t.textContent); });
  seen.observe(doc.body, { childList: true, subtree: true, characterData: true });
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: no dialog');
  assert.match($('saveAsNote').textContent, /8 formulas are written as text: this format has no pictures/, 'md does not say its own formulas');
  const epub = optionLabels().indexOf('E-book (.epub)');
  await choose(epub);
  assert.doesNotMatch($('saveAsNote').textContent, /formula/, 'a picture format before its read repeats md\'s formula facts');
  assert.equal($('saveAsHelper'), null, 'a Helper Programs link with pdftocairo found');
  await save();
  await settle();
  seen.disconnect();
  assert.equal(written.at(-1).bytes, 'DOC-AS-epub');
  const said = toasts.join(' | ');
  assert.match(said, /6 formulas are written as pictures/, 'the toast after Save does not carry the epub read\'s own facts');
  assert.match(said, /2 formulas are written as text instead of pictures: 2 because pdftocairo could not draw them/);
  assert.doesNotMatch(said, /this format has no pictures/, 'the toast carried md\'s facts');
  docFactsBy = null;
});

test('Without pdftocairo a picture format says its formulas will be text and links Helper Programs (ADR-218)', async () => {
  docFactsBy = { md: MD_FORMULAS };
  svgTool = false;
  $('heifRecheck').click();
  await settle();
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsHelper'), null, 'stimulus: md, which asks for no pictures, links a helper');
  await choose(optionLabels().indexOf('Word (.docx)'));
  assert.match($('saveAsNote').textContent, /8 formulas are written as text instead of pictures: 8 because Nib could not find pdftocairo/);
  const link = $('saveAsHelper');
  assert.ok(link, 'no Helper Programs link in the note');
  assert.equal(link.getAttribute('href'), '#helper-pdftocairo');
  link.click();
  await settle();
  assert.equal($('saveAsModal').hidden, true, 'the dialog stayed over the page the link opened');
  assert.equal(doc.activeElement && doc.activeElement.id, 'helper-pdftocairo-name', 'the link did not land on pdftocairo\'s section');
  svgTool = true;
  $('heifRecheck').click();
  await settle();
  docFactsBy = null;
});

// /pending 1004: the FIRST read (md) had no guard, no still-working line and no cancel — a second press started a second
// whole read. Now a second press, or Escape, aborts it and opens no dialog; after the delay it says it is still reading.
test('Document as…\'s first read says it is still reading, and a second press or Escape stops it', async () => {
  await open('first.pdf');
  for (const stop of ['press', 'Escape']) {
    let release; docGate = new Promise((r) => { release = r; });
    const before = requests('/api/export/document').length;
    $('exportDocBtn').click();
    await settle();
    const sig = docSignals.md;
    assert.ok(sig, 'stimulus: the first read carried no AbortSignal');
    assert.equal(requests('/api/export/document').length, before + 1, 'stimulus: the first read was not asked');
    assert.doesNotMatch(toastText(), /Still reading/, 'it said still reading at once');
    await new Promise((r) => setTimeout(r, 3200));
    assert.match(toastText(), /Still reading the document/, 'no still-reading line after the delay');
    if (stop === 'press') $('exportDocBtn').click();
    else doc.dispatchEvent(new h.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await settle();
    assert.equal(sig.aborted, true, stop + ' did not abort the first read');
    assert.equal(requests('/api/export/document').length, before + 1, stop + ' started another whole read');
    release();
    docGate = null;
    await settle();
    assert.equal($('saveAsModal').hidden, true, 'a stopped read still opened the save dialog (' + stop + ')');
    assert.match(toastText(), /Export stopped/);
  }
  // And the next press reads again: the hold was let go.
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'after a stopped read, Document as… opened nothing');
  $('saveAsCancel').click();
  await settle();
});

test('A long export says it is still working, and closing the dialog aborts its request', async () => {
  await open('long.pdf'); // in front again: the last test's link left Settings showing
  let release; formatGate = new Promise((r) => { release = r; });
  $('exportDocBtn').click();
  await settle();
  await choose(optionLabels().indexOf('Web page (.html)'));
  $('saveAsGo').click();
  await settle();
  assert.match($('saveAsStatus').textContent, /Preparing/, 'stimulus: the html read is not under way');
  assert.doesNotMatch($('saveAsStatus').textContent, /Still working/, 'it said still working at once');
  const sig = docSignals.html;
  assert.ok(sig, 'the html request carried no AbortSignal');
  await new Promise((r) => setTimeout(r, 3200));
  assert.match($('saveAsStatus').textContent, /Still working/, 'no still-working line after the delay');
  assert.equal(sig.aborted, false, 'aborted before the dialog closed');
  $('saveAsCancel').click();
  await settle();
  assert.equal(sig.aborted, true, 'closing the dialog did not abort the export request');
  release();
  formatGate = null;
  await settle();
  assert.equal($('saveAsModal').hidden, true);
});

test('A finished export does not say it is still working while its dialog stays open (redproof B23)', async () => {
  await open('one.pdf');
  $('exportDocBtn').click();
  await settle();
  await choose(optionLabels().indexOf('Web page (.html)'));
  existing = new Set([$('saveAsName').value]);
  h.setConfirmAnswer(false); // the made file's name is taken and the user declines: the dialog stays open
  const from = written.length;
  await save();
  await settle();
  h.setConfirmAnswer(true);
  existing = new Set();
  assert.equal(written.length, from, 'stimulus: the declined write wrote');
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the dialog closed on a refused write');
  await new Promise((r) => setTimeout(r, 3200));
  assert.doesNotMatch($('saveAsStatus').textContent, /Still working/, 'an export that had finished was said to be still working');
  await cancel();
});

test('A write refused after the make leaves the note saying what that format kept, and one formula is "it" (review W2, I5)', async () => {
  await open('one.pdf');
  docFactsBy = { md: MD_FORMULAS, epub: JSON.stringify({ v: 1, source: 'proposal', formulasPicture: 1, formulasToolFailed: 1, formulasDegraded: 1 }) };
  $('exportDocBtn').click();
  await settle();
  await choose(optionLabels().indexOf('E-book (.epub)'));
  assert.doesNotMatch($('saveAsNote').textContent, /formula/, 'stimulus: the note already names formulas before the epub read');
  existing = new Set([$('saveAsName').value]);
  h.setConfirmAnswer(false); // the name is taken and the user declines: the write is refused, the dialog stays
  const from = written.length;
  await save();
  await settle();
  h.setConfirmAnswer(true);
  existing = new Set();
  assert.equal(written.length, from, 'stimulus: the declined write wrote');
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the dialog closed on a refused write');
  const note = $('saveAsNote').textContent;
  assert.match(note, /1 formula is written as a picture, described by its text\./, 'the note was not redrawn from the epub read');
  assert.match(note, /1 formula is written as text instead of a picture: 1 because pdftocairo could not draw it\./, 'one formula is not worded in the singular');
  await cancel();
  docFactsBy = null;
});

test('A second press while the file is being written posts nothing more (review v2.65.0 W2)', async () => {
  written.length = 0;
  docFacts = '{"source":"proposal","v":1}';
  let release;
  writeGate = new Promise((r) => { release = r; });
  const from = calls.length;
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: no dialog');
  $('saveAsGo').click();
  await settle();
  assert.equal(requests('/api/write', from).length, 1, 'stimulus: the first press did not reach the write');
  assert.equal($('saveAsGo').disabled, true, 'Save is pressable while the file is being written');
  // Drive the handler itself: the guard must hold without the attribute.
  $('saveAsGo').onclick();
  await settle();
  assert.equal(requests('/api/write', from).length, 1, 'a second press during the write posted a second write');
  release();
  writeGate = null;
  await settle(20);
  assert.equal(written.length, 1, 'the first press wrote nothing');
  assert.equal($('saveAsModal').hidden, true, 'the dialog stayed open after the write');
});

test('Markdown\'s Save toast says its formulas, as plain text\'s does, and an unknown report version is said with them (review v2.65.0 I4)', async () => {
  written.length = 0;
  const toasts = [];
  const seen = new h.window.MutationObserver(() => { const t = $('toast'); if (t && t.textContent) toasts.push(t.textContent); });
  seen.observe(doc.body, { childList: true, subtree: true, characterData: true });
  docFacts = JSON.stringify({ source: 'proposal', v: 2, formulasNotAsked: 8, formulasOverCap: 3, formulasVectorMaths: 2, formulaShapePagesUnchecked: 1 });
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: no dialog');
  assert.equal($('saveAsName').value.endsWith('.md'), true, 'stimulus: Markdown is not the format pressed');
  await save();
  await settle();
  seen.disconnect();
  const said = toasts.join(' | ');
  assert.match(said, /8 formulas are written as text: this format has no pictures/, 'md\'s toast leaves out its formulas');
  assert.match(said, /3 formulas are left as ordinary text because their pages hold more formulas than Nib reads/, 'the over-cap count is not said');
  // ADR-234: formulas drawn as shapes are said among the formulas above, never as pictures kept (md holds none).
  assert.match(said, /Of these, 2 formulas are drawn as shapes in the PDF, with no text to read, so they are described only as formulas\./, 'the shape-drawn count is not said');
  assert.doesNotMatch(said, /kept as pictures/, 'a format with no pictures is said to keep some');
  assert.match(said, /On 1 page, Nib did not look for maths drawn as shapes because the page holds more than it reads/, 'a page whose shapes were not looked at is not said');
  assert.match(said, /different version of Nib/, 'formula counts from another report version are toasted without the caveat');
  docFacts = '{"source":"proposal"}';
});

// ── Document as…'s Author and Cover (ADR-250, /pending 1022) ─────────────────────────────────────
const docQuery = (from, format) => requests('/api/export/document', from)
  .map((c) => new URL('http://x' + c.url.replace(/^https?:\/\/[^/]+/, '')).searchParams)
  .filter((q) => q.get('format') === format).at(-1);

test('Document as… shows Author for the formats that write one and Cover for EPUB alone, both empty at every opening', async () => {
  docFacts = JSON.stringify({ v: 1, source: 'tree' });
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsModal').hidden, false, 'stimulus: the document export opened no save dialog');
  const shown = {};
  const labels = optionLabels();
  for (let i = 0; i < labels.length; i++) {
    await choose(i);
    shown[labels[i]] = [!$('saveAsAuthorRow').hidden, !$('saveAsCoverRow').hidden];
  }
  assert.deepEqual(shown, {
    'Markdown (.md)': [false, false], 'Web page (.html)': [true, false], 'Plain text (.txt)': [false, false],
    'Word (.docx)': [true, false], 'OpenDocument text (.odt)': [true, false], 'E-book (.epub)': [true, true],
    'PowerPoint (.pptx)': [true, false],
  });
  $('saveAsAuthor').value = 'Ann Lee';
  await cancel();
  $('exportDocBtn').click();
  await settle();
  assert.equal($('saveAsAuthor').value, '', 'an author typed for the last export is carried into this one');
  assert.equal($('saveAsAuthorRow').hidden, true, 'Markdown, the first format, shows an Author field');
  // An ordinary save shows neither.
  await cancel();
  $('exportImagesBtn').click();
  await settle();
  assert.equal($('saveAsAuthorRow').hidden, true);
  assert.equal($('saveAsCoverRow').hidden, true);
});

test('Document as… sends the typed Author with a format that writes one, and the chosen Cover with an EPUB', async () => {
  written.length = 0;
  docFacts = JSON.stringify({ v: 1, source: 'tree' });
  let from = calls.length;
  $('exportDocBtn').click();
  await settle();
  await choose(3); // Word
  $('saveAsAuthor').value = '  Ann Lee ';
  $('saveAsAuthor').dispatchEvent(new h.window.Event('input'));
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-docx');
  assert.equal(docQuery(from, 'docx').get('author'), 'Ann Lee', 'Word was not asked for the author typed');
  assert.equal(docBodies.docx, undefined, 'Word was sent a body');
  assert.equal(docQuery(from, 'md').has('author'), false, 'the first read carries an author');

  written.length = 0;
  from = calls.length;
  $('exportDocBtn').click();
  await settle();
  await choose(5); // EPUB
  const cover = new h.window.File(['PNGBYTES'], 'front.png', { type: 'image/png' });
  Object.defineProperty($('saveAsCover'), 'files', { value: [cover], configurable: true });
  $('saveAsAuthor').value = 'Ann Lee';
  await save();
  assert.equal(written[0].bytes, 'DOC-AS-epub');
  assert.equal(docQuery(from, 'epub').get('author'), 'Ann Lee');
  assert.equal(docBodies.epub && docBodies.epub.get('cover'), cover, 'the EPUB was not sent the cover chosen');

  // A cover chosen while EPUB was selected is not sent with another format.
  written.length = 0;
  from = calls.length;
  $('exportDocBtn').click();
  await settle();
  await choose(1); // web page
  Object.defineProperty($('saveAsCover'), 'files', { value: [cover], configurable: true });
  await save();
  assert.equal(docBodies.html, undefined, 'a web page was sent a cover');
  assert.equal(docQuery(from, 'html').has('author'), false, 'an empty Author was sent');
  delete $('saveAsCover').files;
});

test('Document as… makes the EPUB again when the Author changes after a refused write', async () => {
  written.length = 0;
  docFacts = JSON.stringify({ v: 1, source: 'tree' });
  const from = calls.length;
  $('exportDocBtn').click();
  await settle();
  await choose(5);
  existing = new Set([$('saveAsName').value]);
  $('saveAsAuthor').value = 'First';
  const asked = h.confirms.length;
  h.setConfirmAnswer(false);
  await save(); // made, then the write is refused (412, and not replaced)
  h.setConfirmAnswer(true);
  assert.equal(h.confirms.length, asked + 1, 'stimulus: the first write was not refused');
  assert.equal(written.length, 0, 'stimulus: the refused write wrote');
  $('saveAsAuthor').value = 'Second';
  $('saveAsAuthor').dispatchEvent(new h.window.Event('input'));
  await save();
  assert.equal(written.length, 1, 'the second Save wrote nothing');
  assert.equal(docQuery(from, 'epub').get('author'), 'Second', 'the bytes written were made with the Author the user replaced');
});
