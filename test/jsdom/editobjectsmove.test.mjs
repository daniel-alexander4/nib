// Edit Objects' move and resize (PLAN-image-edit P02.S03, ADR-221): a drag moves a movable picture and its corner
// resizes it, one request at the drop and none while dragging; Shift+arrow nudges it and a burst of nudges is one
// request; a picture that cannot move says why; a refused move puts the outline back.
//
// One boot per file — see boot.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';
import { setNextDocument } from './stub-pdfjs.mjs';
import { PDFViewer } from './stub-viewer.mjs';

const OPEN = {
  id: 'objmove:1', name: 'doc.pdf', path: '/tmp/nib-harness/doc.pdf', rev: 1,
  canSave: true, canUndo: false, canRedo: false, signature: { state: 'unsigned' },
};
const pic = (ordinal, box, extra = {}) => ({
  page: 1, ordinal, kind: 'image', digest: 'd'.repeat(63) + ordinal, box, onPage: true,
  editable: true, why: '', movable: true, moveWhy: '', placeSpan: null, qDepth: 1, inForm: false, tagged: false,
  decoration: false, mcid: -1, stream: 0, alt: '', ...extra,
});
const listing = {
  page: 1, formsNotRead: 0,
  objects: [pic(0, [0.1, 0.1, 0.3, 0.2]), pic(1, [0.5, 0.5, 0.8, 0.7], { alt: 'A cat' }),
    pic(2, [0.1, 0.8, 0.2, 0.9], { editable: false, why: 'form-drawn', movable: false, moveWhy: 'form-drawn' })],
};
const posts = [];
let postReply = null;
let listingHold = null;
let serverRev = 1;
// Every open is a document of its own, as the server's are (ids are never reused, ADR-001): with one id for every open,
// a check that an edit is pinned to its own document could not fail (/pending 1029).
let opens = 0;

const { document: doc, window: win, settle, calls } = await boot({
  routes: {
    '/api/docs': () => ({ docs: [{ ...OPEN, rev: serverRev }], activeId: OPEN.id }),
    '/api/open': () => ({ ...OPEN, id: `objmove:${++opens}` }),
    '/api/scan': { hidden: [] },
    '/api/page/objects': (opts) => {
      if ((opts.method || 'GET') === 'GET') return listingHold ? listingHold.then(() => listing) : listing;
      const body = JSON.parse(opts.body);
      posts.push(body);
      if (postReply) return postReply();
      serverRev += 1;
      const e = body.edits[0];
      return { ...OPEN, rev: serverRev, canUndo: true, removed: [], moved: [{ page: e.page, ordinal: e.ordinal, box: e.box, linksOver: 1 }] };
    },
  },
});

const pageDivs = [];
const viewers = [];
PDFViewer.prototype.getPageView = function getPageView() {
  if (!this.nibPageDiv) {
    this.nibPageDiv = doc.createElement('div');
    // jsdom computes no layout: a 1000 × 1000 page, so a pixel is a thousandth of the page.
    for (const k of ['clientWidth', 'clientHeight']) Object.defineProperty(this.nibPageDiv, k, { configurable: true, value: 1000 });
    doc.body.appendChild(this.nibPageDiv);
    pageDivs.push(this.nibPageDiv);
    viewers.push(this);
  }
  return { div: this.nibPageDiv };
};
const pageDiv = () => pageDivs[pageDivs.length - 1];
const views = () => [...doc.querySelectorAll('#tabstrip .tab')].filter((t) => !t.dataset.apppage);
const inFront = () => views().findIndex((t) => t.classList.contains('active'));
// Which document an Edit Objects call was pinned to (ADR-004's header), the last one made.
const lastObjectsDoc = () => [...calls].reverse().find((c) => c.url.startsWith('/api/page/objects'))?.headers['X-Nib-Doc'];

const $ = (id) => doc.getElementById(id);
const outlines = () => (pageDiv() ? [...pageDiv().querySelectorAll('.obj-outline')] : []);
const notice = () => ($('objectNotice').hidden ? '' : $('objectNoticeText').textContent);
const objectNoticeClear = () => { $('objectNoticeText').textContent = ''; };
const key = (el, k, mods = {}) => el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...mods }));
const ptr = (el, type, x, y, mods = {}) => el.dispatchEvent(new win.MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0, ...mods }));
const near = (got, want, what) => got.forEach((v, i) => assert.ok(Math.abs(v - want[i]) < 1e-9, `${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`));
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
async function settleMore() { for (let i = 0; i < 4; i++) await settle(); }

test('setup: Edit Objects is armed on a page with two movable pictures and one that is not', async () => {
  setNextDocument({ numPages: 1 });
  $('pathInput').value = OPEN.path;
  $('openGo').click();
  await settleMore();
  $('objectsBtn').click();
  await settleMore();
  assert.equal(outlines().length, 3);
  assert.equal(outlines()[0].querySelectorAll('.obj-resize').length, 1, 'a movable picture has no resize corner');
  assert.equal(outlines()[2].querySelectorAll('.obj-resize').length, 0, 'a picture that cannot move has a resize corner');
});

test('a press that does not travel is a click: it selects, says how to move, and sends nothing', async () => {
  const o = outlines()[0];
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 101, 101);
  ptr(o, 'pointerup', 101, 101);
  o.click();
  await settleMore();
  assert.equal(posts.length, 0, 'a click sent an edit');
  assert.ok(o.classList.contains('selected'), 'a click did not select');
  assert.match(notice(), /Drag it, or press Shift and an arrow key, to move it/, `selecting says "${notice()}"`);
});

test('a drag moves the picture: the outline follows, nothing is sent until the drop, then one move by address', async () => {
  const o = outlines()[0];
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 200, 150);
  ptr(o, 'pointermove', 300, 200);
  assert.ok(Math.abs(parseFloat(o.style.left) - 30) < 1e-9, `the outline did not follow the drag (left ${o.style.left})`);
  assert.equal(posts.length, 0, 'a request was sent while dragging');
  ptr(o, 'pointerup', 300, 200);
  await settleMore();
  assert.equal(posts.length, 1, `one drop sent ${posts.length} requests`);
  const e = posts[0].edits[0];
  assert.deepEqual({ ...e, box: undefined }, { kind: 'move', object: 'picture', page: 1, ordinal: 0, digest: 'd'.repeat(63) + '0', box: undefined });
  near(e.box, [0.3, 0.2, 0.5, 0.3], 'the move box');
  assert.match(notice(), /^Moved the picture\. Undo puts it back\. 1 link over where it was is still there\.$/, `after the move: "${notice()}"`);
  const again = outlines()[0];
  assert.ok(again.classList.contains('selected'), 'the moved picture is not selected again after the install');
});

test('the corner resizes, and Shift keeps the proportion', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.click();
  const h = o.querySelector('.obj-resize');
  ptr(h, 'pointerdown', 300, 200);
  ptr(h, 'pointermove', 400, 250, { shiftKey: true });
  ptr(h, 'pointerup', 400, 250, { shiftKey: true });
  await settleMore();
  assert.equal(posts.length, sent + 1);
  near(posts[sent].edits[0].box, [0.1, 0.1, 0.4, 0.25], 'a Shift resize along the diagonal');
});

test('a Shift corner drag straight down resizes too: the corner follows the pointer on both axes (/pending 1029)', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.click();
  const h = o.querySelector('.obj-resize');
  ptr(h, 'pointerdown', 300, 200);
  ptr(h, 'pointermove', 300, 300, { shiftKey: true });
  ptr(h, 'pointerup', 300, 300, { shiftKey: true });
  await settleMore();
  assert.equal(posts.length, sent + 1, 'a Shift drag down sent nothing: the proportional resize reads only dx');
  // The box is 0.2 × 0.1: a drag of 0.1 down lands the corner on the diagonal at k = 1 + (0.1 × 0.1) / (0.04 + 0.01).
  near(posts[sent].edits[0].box, [0.1, 0.1, 0.34, 0.22], 'a Shift drag down');
});

test('+ and - resize the focused picture in proportion, the longer side one step a press, as one burst', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, '+', { shiftKey: true });
  key(o, '=');
  key(o, '-');
  key(o, '+', { altKey: true }); // with a modifier (Control is the window's zoom) the picture is left alone
  await settle();
  assert.equal(posts.length, sent, 'a + was sent before the pause');
  assert.equal(doc.activeElement, o, 'a + moved focus off the picture');
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent + 1, `a burst of + and - sent ${posts.length - sent} requests`);
  // Two presses up and one down from 0.2 × 0.1: (0.21 / 0.2) then (0.22 / 0.21) then (0.21 / 0.22), so 0.21 × 0.105.
  near(posts[sent].edits[0].box, [0.1, 0.1, 0.31, 0.205], 'a burst of + and -');
});

test('a burst of Shift+arrow nudges is one move, sent after the pause; Control+Shift resizes', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  key(o, 'ArrowRight', { shiftKey: true });
  key(o, 'ArrowDown', { shiftKey: true, ctrlKey: true });
  await settle();
  assert.equal(posts.length, sent, 'a nudge was sent before the pause');
  assert.equal(doc.activeElement, o, 'a Shift+arrow moved focus to another outline');
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent + 1, `a burst sent ${posts.length - sent} requests`);
  near(posts[sent].edits[0].box, [0.12, 0.1, 0.32, 0.21], 'the burst');
});

test('Enter sends a pending burst at once', async () => {
  const sent = posts.length;
  const o = outlines()[1];
  o.focus();
  key(o, 'ArrowLeft', { shiftKey: true });
  key(o, 'Enter');
  await settleMore();
  assert.equal(posts.length, sent + 1, 'Enter did not send the pending nudge');
  near(posts[sent].edits[0].box, [0.49, 0.5, 0.79, 0.7], 'Enter');
  assert.match(notice(), /Its description, "A cat", stays with it\./, `a described picture's move says "${notice()}"`);
});

test('a picture that cannot move says why, and a nudge or a drag on it sends nothing', async () => {
  const sent = posts.length;
  const o = outlines()[2];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  await settle();
  assert.match(notice(), /^It cannot be moved: This is part of a repeated page element/, `says "${notice()}"`);
  ptr(o, 'pointerdown', 150, 850);
  ptr(o, 'pointermove', 400, 850);
  ptr(o, 'pointerup', 400, 850);
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent, 'an unmovable picture was sent');
  assert.ok(Math.abs(parseFloat(o.style.left) - 10) < 1e-9, 'an unmovable outline moved');
});

test('Escape during a burst sends nothing and the tool disarms', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  key(o, 'Escape');
  // Armed again at once, inside the burst's pause: what Escape dropped stays dropped.
  $('objectsBtn').click();
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent, 'a burst dropped by Escape was sent');
});

test('a refused move says why and puts the outline back', async () => {
  postReply = () => new Response(JSON.stringify({ cause: 'clipped', error: 'x' }), { status: 422, headers: { 'Content-Type': 'application/json' } });
  const o = outlines()[0];
  const left = o.style.left;
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 300, 300);
  ptr(o, 'pointerup', 300, 300);
  await settleMore();
  assert.match(notice(), /^This is drawn under a clip/, `a refusal says "${notice()}"`);
  assert.equal(outlines()[0].style.left, left, 'a refused move left the outline where it was dropped');
  postReply = null;
});

test('selecting another picture mid-burst sends the burst for the picture it was made on', async () => {
  const sent = posts.length;
  const [a, b] = outlines();
  a.focus();
  key(a, 'ArrowDown', { shiftKey: true });
  b.click();
  await settleMore();
  assert.equal(posts.length, sent + 1, 'the burst was dropped when the selection moved on');
  assert.equal(posts[sent].edits[0].ordinal, 0, 'the burst was sent for the newly selected picture');
  near(posts[sent].edits[0].box, [0.1, 0.11, 0.3, 0.21], 'the burst');
  assert.ok(outlines()[1].classList.contains('selected') && !outlines()[0].classList.contains('selected'),
    'the install selected the picture the burst was for, not the one the user picked after it');
});

test('a cancelled pointer sends nothing and puts the outline back', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 300, 300);
  o.dispatchEvent(new win.MouseEvent('pointercancel', { bubbles: true }));
  ptr(o, 'pointerup', 300, 300);
  await settleMore();
  assert.equal(posts.length, sent, 'a cancelled drag was sent');
  assert.ok(Math.abs(parseFloat(o.style.left) - 10) < 1e-9, `a cancelled drag left the outline at ${o.style.left}`);
});

test('a Shift resize past the least keeps the least and the proportion', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.click();
  const h = o.querySelector('.obj-resize');
  ptr(h, 'pointerdown', 300, 200);
  ptr(h, 'pointermove', 0, 200, { shiftKey: true });
  ptr(h, 'pointerup', 0, 200, { shiftKey: true });
  await settleMore();
  assert.equal(posts.length, sent + 1);
  near(posts[sent].edits[0].box, [0.1, 0.1, 0.12, 0.11], 'a Shift resize to nothing');
});

test('a re-render that takes the outline mid-drag ends the drag, and the next render lays the outlines again', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 300, 300);
  outlines().forEach((x) => x.remove()); // pdf.js' PageView.reset takes every node of the page div that is not its own layer
  o.dispatchEvent(new win.MouseEvent('lostpointercapture', { bubbles: true }));
  // The render that follows, as pdf.js says it (not a disarm and arm, which would clear the gesture on its own).
  viewers[viewers.length - 1].eventBus.dispatch('pagerendered', { pageNumber: 1 });
  await settleMore();
  assert.equal(outlines().length, 3, `after a lost drag the page lays ${outlines().length} outlines`);
  assert.equal(posts.length, sent, 'a lost drag was sent');
});

test('a drag brought back to where it started, or a burst that undoes itself, sends nothing', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  ptr(o, 'pointerdown', 150, 150);
  ptr(o, 'pointermove', 250, 150);
  ptr(o, 'pointermove', 150, 150);
  ptr(o, 'pointerup', 150, 150);
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  key(o, 'ArrowLeft', { shiftKey: true });
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent, 'a move to where the picture already is was sent');
});

test('a drag after a burst starts where the nudges left the picture, and is one request', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  ptr(o, 'pointerdown', 100, 100);
  ptr(o, 'pointermove', 200, 100);
  ptr(o, 'pointerup', 200, 100);
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent + 1, `a burst then a drag sent ${posts.length - sent} requests`);
  near(posts[sent].edits[0].box, [0.21, 0.1, 0.41, 0.2], 'the drag after a burst');
});

test('an edit while another is in flight says so, and is not sent', async () => {
  let release;
  const held = new Promise((r) => { release = r; });
  postReply = () => held.then(() => new Response(JSON.stringify({ cause: 'clipped', error: 'x' }), { status: 422, headers: { 'Content-Type': 'application/json' } }));
  const sent = posts.length;
  const [a, b] = outlines();
  ptr(a, 'pointerdown', 150, 150);
  ptr(a, 'pointermove', 250, 150);
  ptr(a, 'pointerup', 250, 150);
  await settle();
  b.click();
  key(b, 'Delete');
  await settle();
  assert.match(notice(), /^Nib is still making the last change/, `a second edit in flight says "${notice()}"`);
  // A drag and a Shift+arrow nudge said nothing, and were dropped (/pending 979): now each says so, and neither is sent.
  for (const [what, act] of [['a drag', () => { ptr(b, 'pointerdown', 150, 150); ptr(b, 'pointermove', 250, 150); ptr(b, 'pointerup', 250, 150); }],
    ['a Shift+arrow nudge', () => key(b, 'ArrowRight', { shiftKey: true })]]) {
    objectNoticeClear();
    act();
    await settle();
    assert.match(notice(), /^Nib is still making the last change/, `${what} while an edit is in flight says "${notice()}"`);
  }
  release();
  await settleMore();
  assert.equal(posts.length, sent + 1, `two edits sent ${posts.length - sent} requests`);
  postReply = null;
});

test('turning Edit Objects off drops a pending burst, even when it is turned straight back on', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  $('objectsBtn').click(); // off: through exitObjects, as Escape is
  $('objectsBtn').click(); // and on again inside the burst's pause
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent, 'a burst thrown away by the off button was sent when the tool came back');
  assert.equal(outlines().length, 3, 'the tool did not come back');
});

test('a click on a picture during its burst leaves the burst to be sent', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  ptr(o, 'pointerdown', 150, 150);
  ptr(o, 'pointerup', 150, 150);
  o.click();
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent + 1, `a click during a burst sent ${posts.length - sent} requests`);
  near(posts[sent].edits[0].box, [0.11, 0.1, 0.31, 0.2], 'the burst a click did not swallow');
});

test('a re-render gives the keyboard back to the picture that held it, and a burst keeps its place', async () => {
  const sent = posts.length;
  const o = outlines()[1];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  outlines().forEach((x) => x.remove()); // pdf.js' PageView.reset, as a zoom does
  assert.notEqual(doc.activeElement, o, 'fixture: removing the focused outline left it focused');
  viewers[viewers.length - 1].eventBus.dispatch('pagerendered', { pageNumber: 1 });
  await settleMore();
  const back = doc.activeElement;
  assert.ok(back && back.classList.contains('obj-outline') && back.dataset.ordinal === '1',
    `after a re-render the keyboard is on ${back && (back.dataset.ordinal ?? back.tagName)}`);
  assert.ok(Math.abs(parseFloat(back.style.left) - 51) < 1e-9, `a burst redrawn mid-way is at ${back.style.left}`);
  key(back, 'ArrowRight', { shiftKey: true });
  await wait(700);
  await settleMore();
  assert.equal(posts.length, sent + 1, `a burst across a re-render sent ${posts.length - sent} requests`);
  near(posts[sent].edits[0].box, [0.52, 0.5, 0.82, 0.7], 'a burst across a re-render');
});

test('a burst pending when another document comes to the front is dropped, not sent', async () => {
  const sent = posts.length;
  const o = outlines()[0];
  o.focus();
  key(o, 'ArrowRight', { shiftKey: true });
  setNextDocument({ numPages: 1 });
  $('pathInput').value = OPEN.path;
  $('openGo').click();
  await wait(700);
  await settleMore();
  assert.equal(views().length, 2, 'fixture: the second open did not open a second document');
  assert.equal(inFront(), 1, 'fixture: the document in front is the one the burst was made on');
  assert.equal(posts.length, sent, 'a burst was sent after its document went behind another');
  // The second document is a document of its own: armed there, Edit Objects asks under its own id, not the first's.
  $('objectsBtn').click();
  await settleMore();
  assert.ok(lastObjectsDoc() && lastObjectsDoc() !== OPEN.id, `the second document asked as ${lastObjectsDoc()}, the first one's id`);
});

test('an edit that lands while its tab is behind gives no focus when the tab comes back; one landing in front does', async () => {
  // The strip is laid again on every switch (and gives focus back to the tab at the same place), so a tab is asked
  // for each time, never held.
  const go = async (k) => { views()[k].focus(); views()[k].click(); await settleMore(); };
  // The first document's page is the first page div laid (each viewer lays its own).
  const first = () => [...pageDivs[0].querySelectorAll('.obj-outline')];
  await go(0);
  assert.equal(inFront(), 0, 'fixture: the first document is not in front');
  if (!first().length) { $('objectsBtn').click(); await settleMore(); }
  assert.equal(first().length, 3, 'fixture: Edit Objects is not armed on the first document');
  let release;
  const held = new Promise((r) => { release = r; });
  postReply = () => held.then(() => {
    serverRev += 1;
    return new Response(JSON.stringify({ ...OPEN, rev: serverRev, canUndo: true, removed: [{ page: 1, ordinal: 0 }], moved: [] }),
      { headers: { 'Content-Type': 'application/json' } });
  });
  const sent = posts.length;
  const o = first()[0];
  o.focus();
  key(o, 'Delete');
  await settle();
  assert.equal(posts.length, sent + 1, 'fixture: the removal was not sent');
  assert.equal(lastObjectsDoc(), OPEN.id, 'the removal was not pinned to the document it was made on');
  await go(1); // the user goes to the other document while the removal is in flight
  assert.equal(doc.activeElement, views()[1], 'fixture: the second tab does not hold the keyboard');
  release();
  await settleMore();
  postReply = null;
  await go(0); // and comes back, from the keyboard on the tab
  assert.equal(first().length, 3, 'fixture: the outlines were not laid again on the first document');
  assert.equal(doc.activeElement, views()[0], `coming back to the tab moved focus to ${doc.activeElement && (doc.activeElement.dataset.ordinal ?? doc.activeElement.className)}`);
  // The paired positive, in front: a removal there gives the keyboard to the outline that took its place.
  const p = first()[1];
  p.focus();
  key(p, 'Delete');
  await settleMore();
  const now = doc.activeElement;
  assert.ok(now && now.classList.contains('obj-outline') && now.dataset.ordinal === '1',
    `a removal in front left focus on ${now && (now.dataset.ordinal ?? now.className)}`);
});

// held answers a POST /api/page/objects only once released.
function holdPosts(reply) {
  let release;
  const held = new Promise((r) => { release = r; });
  postReply = () => held.then(() => {
    serverRev += 1;
    return new Response(JSON.stringify({ ...OPEN, rev: serverRev, canUndo: true, ...reply }), { headers: { 'Content-Type': 'application/json' } });
  });
  return () => { release(); };
}
const goTab = async (k) => { views()[k].focus(); views()[k].click(); await settleMore(); };
const firstDoc = () => [...pageDivs[0].querySelectorAll('.obj-outline')];

test('a move that lands while its tab is behind selects the picture again on return, and leaves focus on the tab', async () => {
  await goTab(0);
  assert.equal(inFront(), 0, 'fixture: the first document is not in front');
  const release = holdPosts({ removed: [], moved: [{ page: 1, ordinal: 1, box: [0.6, 0.5, 0.9, 0.7], linksOver: 0 }] });
  const sent = posts.length;
  const o = firstDoc()[1];
  o.click();
  ptr(o, 'pointerdown', 600, 600);
  ptr(o, 'pointermove', 700, 600);
  ptr(o, 'pointerup', 700, 600);
  await settle();
  assert.equal(posts.length, sent + 1, 'fixture: the move was not sent');
  await goTab(1);
  release();
  await settleMore();
  postReply = null;
  await goTab(0);
  assert.ok(firstDoc().length === 3 && firstDoc()[1].classList.contains('selected'), 'the moved picture is not selected again on return');
  assert.equal(doc.activeElement, views()[0], `coming back moved focus to ${doc.activeElement && (doc.activeElement.dataset.ordinal ?? doc.activeElement.className)}`);
});

test('an edit whose page is still being read when its tab goes behind gives no focus when the tab comes back', async () => {
  await goTab(0);
  const release = holdPosts({ removed: [{ page: 1, ordinal: 0 }], moved: [] });
  let readBack;
  listingHold = new Promise((r) => { readBack = r; });
  const o = firstDoc()[0];
  o.focus();
  key(o, 'Delete');
  release();
  await settleMore(); // landed in front: the page's new listing is being read
  postReply = null;
  await goTab(1);
  readBack();
  listingHold = null;
  await settleMore();
  await goTab(0);
  assert.equal(firstDoc().length, 3, 'fixture: the outlines were not laid again on the first document');
  assert.equal(doc.activeElement, views()[0], `coming back moved focus to ${doc.activeElement && (doc.activeElement.dataset.ordinal ?? doc.activeElement.className)}`);
});
