// /pending 395 — Search a folder. The Go tests prove what the search finds; this tier sees what the window does with
// the answer: every hit is a button carrying its file and page as TEXT (a file's name is a document's, never markup),
// a file it could not read is listed with its cause, and pressing a hit opens that file.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';
import { setNextDocument } from './stub-pdfjs.mjs';

const opened = [];
const asked = [];
const HOSTILE = '<img src=x onerror=alert(1)>.pdf';
const h = await boot({
  routes: {
    '/api/foldersearch': (opts, url) => {
      asked.push(String(url || ''));
      return {
        hits: [
          { path: '/home/u/Clients/' + HOSTILE, page: 3, count: 2, snippet: 'the <b>lease</b> agreement' },
          { path: '/home/u/Clients/deed.pdf', page: 1, count: 1, snippet: 'a lease agreement' },
        ],
        files: 4, partial: 1, stopped: '',
        skipped: [{ path: '/home/u/Clients/scan.pdf', cause: 'no-text' }],
      };
    },
    '/api/open': (opts) => {
      opened.push(JSON.parse(opts.body).path);
      return { id: 'test-epoch:1', name: 'deed.pdf', path: '/home/u/Clients/deed.pdf', canSave: true, signature: { state: 'unsigned' }, canUndo: false, canRedo: false };
    },
  },
});
const { document: doc, settle } = h;

test('Search a folder lists each page as text, names what it could not read, and opens a hit', async () => {
  doc.querySelector('button[data-apppage="searchFolderPage"]').click();
  assert.equal(doc.getElementById('searchFolderPage').hidden, false, 'the page did not open');
  doc.getElementById('folderSearchDir').value = '~/Clients';
  doc.getElementById('folderSearchWords').value = 'lease agreement';
  doc.getElementById('folderSearchGo').click();
  await settle();
  const hits = [...doc.querySelectorAll('#folderSearchHits button')];
  assert.equal(hits.length, 2, 'one button per page found');
  assert.match(hits[0].textContent, /page 3 \(2 times\)/);
  assert.equal(doc.querySelector('#folderSearchHits img, #folderSearchHits b'), null, 'a file name or snippet was read as markup');
  assert.ok(hits[0].textContent.includes(HOSTILE), 'the hostile name was not shown as the text it is');
  assert.equal(doc.getElementById('folderSearchSkipped').hidden, false, 'the files not searched are hidden');
  assert.match(doc.getElementById('folderSearchSkippedList').textContent, /scan\.pdf: a scan with no text layer/);
  assert.match(doc.getElementById('folderSearchStatus').textContent, /Found on 2 pages in 4 PDFs searched\. 1 of them/);
  setNextDocument({ numPages: 3, outline: null });
  hits[1].click();
  await settle();
  assert.deepEqual(opened, ['/home/u/Clients/deed.pdf'], 'pressing a hit did not open its file');
});

test('an empty folder or empty words asks for them and searches nothing', async () => {
  const before = h.calls.filter((c) => c.url.includes('/api/foldersearch')).length;
  doc.getElementById('folderSearchWords').value = '';
  doc.getElementById('folderSearchGo').click();
  await settle();
  assert.equal(h.calls.filter((c) => c.url.includes('/api/foldersearch')).length, before, 'it searched with no words');
  assert.match(doc.getElementById('folderSearchStatus').textContent, /Type a folder and the words/);
});
