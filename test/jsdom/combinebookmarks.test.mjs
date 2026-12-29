// /pending 402 — Combine's "Bookmark each file". The Go test proves the route bookmarks when the form says so; it
// cannot see that the window sends `bookmarks` only while the box is ticked, or that the box is clear at every
// opening (as the command line's --bookmark-per-file is off unless given).
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';
import { setNextDocument } from './stub-pdfjs.mjs';

const posted = [];
const META = { id: 'test-epoch:1', name: 'combined.pdf', path: '', canSave: false, signature: { state: 'unsigned' }, canUndo: false, canRedo: false };
const h = await boot({
  routes: {
    '/api/combine': (opts) => { posted.push(opts.body.get('bookmarks')); return META; },
    '/api/docs': () => ({ docs: [META], activeId: 'test-epoch:1' }),
  },
});
const { document: doc, window: win, settle } = h;

async function combine(tick) {
  setNextDocument({ numPages: 2, outline: null });
  doc.getElementById('combineBtn').click();
  const box = doc.getElementById('combineBookmarks');
  assert.equal(box.checked, false, 'Bookmark each file was ticked when the dialog opened');
  const input = doc.getElementById('combineInput');
  const files = ['a.pdf', 'b.pdf'].map((n) => new win.File(['%PDF-1.4'], n, { type: 'application/pdf' }));
  Object.defineProperty(input, 'files', { value: files, configurable: true });
  input.dispatchEvent(new win.Event('change'));
  box.checked = tick;
  doc.getElementById('combineGo').click();
  await settle();
}

test('Combine sends bookmarks only while the box is ticked, and the box is clear at every opening', async () => {
  await combine(true);
  await combine(false);
  assert.deepEqual(posted, ['1', null], 'the bookmarks field did not follow the box');
});
