// /pending 905 — the assistant, at the surface. The Go tests prove the switch stops both routes and that the address
// must be on this computer; this tier sees the other half: with the switch off nothing of the assistant is offered, with
// it on the File card asks for the document in front (pinned), and the model's answer is shown as TEXT, never markup.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';
import { setNextDocument } from './stub-pdfjs.mjs';

const META = { id: 'test-epoch:1', name: 'lease.pdf', path: '/home/u/lease.pdf', canSave: true, signature: { state: 'unsigned' }, canUndo: false, canRedo: false };
const asked = [];
let on = false;
setNextDocument({ numPages: 2, outline: null });
const h = await boot({
  routes: {
    '/api/docs': () => ({ docs: [META], activeId: META.id }),
    '/api/status': () => ({
      state: 'ready', version: 'test', autoUpdate: false, updateCheckLocked: false,
      advanced: { ceremony: false, discovery: false, rendezvous: false, timestamp: false, assistant: on },
      assistantEndpoint: 'http://127.0.0.1:11434/v1/chat/completions', assistantModel: 'qwen3:4b',
    }),
    '/api/assistant/ask': (opts) => {
      asked.push({ body: JSON.parse(opts.body), doc: (opts.headers || {})['X-Nib-Doc'] });
      return { answer: 'Rent is due on the <b>first</b>.\nSee page 2.', model: 'qwen3:4b', pages: 1, pagesOf: 2, cut: false, noText: [2] };
    },
    '/api/settings': () => ({ status: 'ok' }),
  },
});
const { document: doc, settle } = h;
const group = () => doc.querySelector('.tbgroup[data-label="Ask the Assistant"]');

test('with the switch off, nothing of the assistant is offered', () => {
  assert.equal(group().hidden, true, 'the Ask the Assistant card is offered while the assistant is off');
  assert.equal(doc.getElementById('advAssistantChk').checked, false, 'the switch is ticked on a machine that never asked');
  assert.equal(doc.getElementById('assistantEndpoint').closest('[data-adv]').hidden, true, 'the address field shows while off');
});

test('with it on, the card asks about the document in front and shows the answer as text', async () => {
  on = true;
  doc.getElementById('helpersRecheck').click(); // re-reads /api/status
  await settle();
  assert.equal(group().hidden, false, 'the card is not offered with the assistant on');
  assert.equal(doc.getElementById('assistantModel').value, 'qwen3:4b', 'the model setting was not shown');
  doc.getElementById('assistantQuestion').value = 'When is rent due?';
  doc.getElementById('assistantAskBtn').click();
  await settle();
  assert.equal(asked.length, 1, 'Ask sent nothing');
  assert.deepEqual(asked[0].body, { question: 'When is rent due?', summary: false });
  assert.equal(asked[0].doc, META.id, 'the question did not name the document in front');
  const out = doc.getElementById('assistantAnswer');
  assert.equal(out.hidden, false);
  assert.equal(out.querySelector('b'), null, "the model's answer was read as markup");
  assert.equal(out.textContent, 'Rent is due on the <b>first</b>.\nSee page 2.');
  assert.match(doc.getElementById('assistantStatus').textContent, /from 1 of 2 pages\. Page 2 is a scan/);
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  assert.equal(asked[1].body.summary, true, 'Summarise did not ask for a summary');
});
