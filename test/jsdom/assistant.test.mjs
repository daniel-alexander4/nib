// /pending 905 — the assistant, at the surface. The Go tests prove the switch stops both routes and that the address
// must be on this computer; this tier sees the other half: with the switch off nothing of the assistant is offered, with
// it on the corner card opens the drawer (ADR-260), the drawer asks for the document in front (pinned), and the model's
// answer is shown as TEXT, never markup. The drawer is a chat (ADR-270): each question and its answer stay in it, in
// order, and go to the model with the next question.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';
import { setNextDocument } from './stub-pdfjs.mjs';

const META = { id: 'test-epoch:1', name: 'lease.pdf', path: '/home/u/lease.pdf', canSave: true, signature: { state: 'unsigned' }, canUndo: false, canRedo: false };
const asked = [];
const settings = [];
let on = false;
let keySet = false;
let minutes = 30;
let waiting = '';
let refusing = false;
let more = {}; // what the next answers say besides the usual
setNextDocument({ numPages: 2, outline: null });
const h = await boot({
  routes: {
    '/api/docs': () => ({ docs: [META], activeId: META.id }),
    '/api/status': () => ({
      state: 'ready', version: 'test', autoUpdate: false, updateCheckLocked: false,
      advanced: { ceremony: false, discovery: false, rendezvous: false, timestamp: false, assistant: on },
      assistantEndpoint: 'http://127.0.0.1:11434/v1/chat/completions', assistantModel: 'qwen3:4b', assistantKeySet: keySet,
      assistantMinutes: minutes,
    }),
    '/api/assistant/ask': (opts) => {
      asked.push({ body: JSON.parse(opts.body), doc: (opts.headers || {})['X-Nib-Doc'] });
      waiting = h.document.getElementById('assistantStatus').textContent;
      waitingLines = lines();
      if (refusing) return new Response(JSON.stringify({ error: 'nothing answered at the address' }), { status: 502, headers: { 'Content-Type': 'application/json' } });
      return { answer: 'Rent is due on the <b>first</b>.\nSee page 2.', pages: 1, pagesOf: 2, cut: false, noText: [2], ...more };
    },
    '/api/settings': (opts) => { settings.push(JSON.parse(opts.body)); return { status: 'ok' }; },
    '/api/assistant/models': () => ({ models: ['claude-haiku-5-5', 'claude-opus-5-6'] }),
  },
});
const { document: doc, settle } = h;
const card = () => doc.getElementById('assistantLauncher');
let waitingLines = [];
// lines is the chat as it reads: each line's kind and text, in order.
const lines = () => [...doc.querySelectorAll('#assistantChat .chatlines > *')].map((p) => [p.className, p.textContent]);
const drawer = () => doc.getElementById('assistantDrawer');

test('with the switch off, nothing of the assistant is offered', () => {
  assert.equal(card().hidden, true, 'the Ask the Assistant card is offered while the assistant is off');
  assert.equal(drawer().hidden, true, 'the drawer is in the page while the assistant is off');
  assert.equal(doc.querySelector('.tbgroup[data-label="Ask the Assistant"]'), null, 'the File tab still holds a second door to the assistant');
  assert.equal(doc.getElementById('advAssistantChk').checked, false, 'the switch is ticked on a machine that never asked');
  assert.equal(doc.getElementById('assistantEndpoint').closest('[data-adv]').hidden, true, 'the address field shows while off');
});

test('with it on, the card asks about the document in front and shows the answer as text', async () => {
  on = true;
  doc.getElementById('helpersRecheck').click(); // re-reads /api/status
  await settle();
  assert.equal(card().hidden, false, 'the card is not offered with the assistant on');
  assert.equal(drawer().classList.contains('open'), false, 'the drawer is open before the card was pressed');
  assert.equal(drawer().hasAttribute('inert'), true, 'the closed drawer can take focus');
  assert.equal(doc.getElementById('assistantModel').value, 'qwen3:4b', 'the model setting was not shown');
  card().click();
  assert.equal(drawer().classList.contains('open'), true, 'pressing the card did not open the drawer');
  assert.equal(drawer().hasAttribute('inert'), false, 'the open drawer is inert');
  assert.equal(card().getAttribute('aria-expanded'), 'true', 'the card does not say the drawer is open');
  assert.equal(doc.activeElement, doc.getElementById('assistantQuestion'), 'opening the drawer did not put the caret in the question');
  assert.equal(doc.getElementById('assistantAbout').textContent, 'About lease.pdf', 'the drawer does not name the document a question is about');
  doc.getElementById('assistantQuestion').value = 'When is rent due?';
  doc.getElementById('assistantAskBtn').click();
  await settle();
  assert.equal(asked.length, 1, 'Ask sent nothing');
  assert.deepEqual(asked[0].body, { question: 'When is rent due?', summary: false, history: [] });
  assert.equal(asked[0].doc, META.id, 'the question did not name the document in front');
  const chat = doc.getElementById('assistantChat');
  assert.deepEqual(waitingLines, [['chatbubble question', 'When is rent due?'], ['chatbubble answer waiting', '']],
    'while the model reads, the chat is not the question and a bubble that waits');
  assert.equal(chat.querySelector('b'), null, "the model's answer was read as markup");
  const got = lines();
  assert.deepEqual(got.slice(0, 2), [['chatbubble question', 'When is rent due?'], ['chatbubble answer', 'Rent is due on the <b>first</b>.\nSee page 2.']]);
  assert.equal(got.length, 3);
  assert.equal(got[2][0], 'chatnote');
  assert.match(got[2][1], /^Page 2 has no text and was not read\.$/);
  assert.equal(doc.getElementById('assistantStatus').textContent, '', 'the window still says the model is reading');
  assert.equal(doc.getElementById('assistantQuestion').value, '', 'the question stayed in the box after it was asked');
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  assert.equal(asked[1].body.summary, true, 'Summarise did not ask for a summary');
  const said = 'Rent is due on the <b>first</b>.\nSee page 2.';
  assert.deepEqual(asked[1].body.history, [{ question: 'When is rent due?', answer: said }], 'the first exchange did not go with the second question');
  assert.deepEqual(lines().map((l) => l[0]), ['chatbubble question', 'chatbubble answer', 'chatnote', 'chatbubble question', 'chatbubble answer', 'chatnote'],
    'a second question did not go under the first exchange');
  assert.equal(lines()[3][1], 'Summarise this document');
  doc.getElementById('assistantQuestion').value = 'Who is the landlord?';
  doc.getElementById('assistantQuestion').dispatchEvent(new h.window.KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true }));
  await settle();
  assert.deepEqual(asked[2] && asked[2].body, { question: 'Who is the landlord?', summary: false, history: [{ question: 'When is rent due?', answer: said }, { question: 'Summarise this document', answer: said }] }, 'Ctrl+Enter in the question did not ask it');
  const enter = (more) => {
    const e = new h.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true, ...more });
    doc.getElementById('assistantQuestion').dispatchEvent(e);
    return e.defaultPrevented;
  };
  doc.getElementById('assistantQuestion').value = 'And the tenant?';
  assert.equal(enter({ shiftKey: true }), false, 'Shift+Enter does not start a new line');
  assert.equal(enter({ isComposing: true }), false, "an Enter that accepts an input method's word was taken");
  await settle();
  assert.equal(asked.length, 3, 'Shift+Enter, or an Enter inside a word being composed, asked the question');
  assert.equal(enter({}), true);
  await settle();
  assert.equal(asked[3] && asked[3].body.question, 'And the tenant?', 'Enter in the box did not ask');
  assert.equal(asked[3].body.history.length, 3);
  // A refusal is the answer's bubble, and the question goes back in the box to be asked again.
  refusing = true;
  doc.getElementById('assistantQuestion').value = 'Is there a deposit?';
  enter({});
  await settle();
  refusing = false;
  assert.deepEqual(lines().slice(-2), [['chatbubble question', 'Is there a deposit?'], ['chatbubble answer', 'nothing answered at the address']]);
  assert.equal(doc.getElementById('assistantQuestion').value, 'Is there a deposit?', 'a question that got no answer was lost');
  assert.equal(doc.getElementById('assistantAskBtn').disabled, false);
  // A question that got no answer is no part of what the next one looks back at; New chat forgets the rest.
  enter({});
  await settle();
  assert.deepEqual(asked.at(-1).body.history.map((t) => t.question), ['When is rent due?', 'Summarise this document', 'Who is the landlord?', 'And the tenant?'],
    'a refused question went to the model as if it had been answered');
  const over = doc.getElementById('assistantNewBtn');
  assert.equal(over.hidden, false, 'New chat is not offered with a chat to end');
  over.click();
  assert.deepEqual(lines(), [], 'New chat left the old lines');
  assert.equal(over.hidden, true, 'New chat is offered with nothing to end');
  doc.getElementById('assistantQuestion').value = 'When is rent due?';
  enter({});
  await settle();
  assert.deepEqual(asked.at(-1).body.history, [], 'a new chat still carried the old one');
  assert.doesNotMatch(lines().at(-1)[1], /left out/, 'a short chat says something was forgotten');
  // An answer with no words is no turn; and where the server left early turns out, the note says how many.
  // An answer from the whole document has nothing under it: the note is only for what was not read.
  more = { pages: 2, noText: [] };
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  assert.equal(lines().at(-1)[0], 'chatbubble answer', 'an answer from the whole document carries a note');
  more = { cut: true, noText: [] };
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  assert.equal(lines().at(-1)[1], 'Only the start of the document was read: 1 of 2 pages.');
  over.click();
  more = {};
  doc.getElementById('assistantQuestion').value = 'When is rent due?';
  enter({});
  await settle();
  more = { answer: '', forgotten: 2 };
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  more = {};
  assert.match(lines().at(-1)[1], /its first 2 questions were left out\./);
  doc.getElementById('assistantSummaryBtn').click();
  await settle();
  assert.deepEqual(asked.at(-1).body.history.map((t) => t.question), ['When is rent due?'], 'an empty answer was sent back as a turn');
});

// ADR-260: the drawer closes by ✕, by Escape inside it and by the card again, focus goes back to the card, and a drawer
// left open when the switch goes off does not come back open with it.
test('the drawer closes three ways, gives focus back to the card, and the switch closes it', async () => {
  const closedBy = (how) => {
    if (!drawer().classList.contains('open')) card().click();
    assert.equal(drawer().classList.contains('open'), true);
    how();
    assert.equal(drawer().classList.contains('open'), false, 'the drawer stayed open');
    assert.equal(drawer().hasAttribute('inert'), true, 'the closed drawer can take focus');
    assert.equal(card().getAttribute('aria-expanded'), 'false', 'the card still says the drawer is open');
  };
  closedBy(() => doc.getElementById('assistantClose').click());
  assert.equal(doc.activeElement, card(), 'closing by ✕ left focus nowhere');
  closedBy(() => doc.getElementById('assistantQuestion').dispatchEvent(new h.window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true })));
  assert.equal(doc.activeElement, card(), 'closing by Escape left focus nowhere');
  closedBy(() => card().click());
  card().click();
  on = false;
  doc.getElementById('helpersRecheck').click();
  await settle();
  assert.equal(card().hidden, true, 'the card stayed with the switch off');
  assert.equal(drawer().hidden, true, 'the drawer stayed with the switch off');
  on = true;
  doc.getElementById('helpersRecheck').click();
  await settle();
  assert.equal(drawer().classList.contains('open'), false, 'the drawer came back open with the switch');
});

// The model server choice (ADR-259): read back from the address, it fills the address, says what that server needs,
// starts the model over, and shows the key row only for an address on another computer; Find models offers the list
// as a choice under the field, and choosing one saves it.
test('the model server choice fills the address, shows the key only for a provider, and Find models offers a choice', async () => {
  const sel = doc.getElementById('assistantProvider'), ep = doc.getElementById('assistantEndpoint');
  const keyRows = () => [...doc.querySelectorAll('.assistantset .askey')];
  assert.equal(sel.value, 'ollama', "Ollama's address does not read as Ollama");
  assert.equal(keyRows().length, 2, 'the key row is not one label and one field');
  assert.ok(keyRows().every((r) => r.hidden), 'a key is asked for a model on this computer');
  assert.match(doc.getElementById('assistantProviderHint').textContent, /ollama pull/, "Ollama's row does not say how to get a model");
  const sent = settings.length;
  sel.value = 'anthropic';
  sel.dispatchEvent(new h.window.Event('change'));
  await settle();
  assert.equal(ep.value, 'https://api.anthropic.com/v1/chat/completions', "choosing Anthropic did not fill its address");
  assert.deepEqual(settings.slice(sent), [{ assistantEndpoint: 'https://api.anthropic.com/v1/chat/completions' }, { assistantModel: '' }],
    'choosing a server did not save its address and start the model over');
  assert.equal(doc.getElementById('assistantModel').value, '', "the last server's model stayed");
  assert.ok(keyRows().every((r) => !r.hidden), 'no key is asked for a provider');
  assert.match(doc.getElementById('assistantProviderHint').textContent, /platform\.claude\.com/, "Anthropic's row does not say where the key comes from");
  // An address typed by hand reads as the row it matches, and as "another address" otherwise.
  ep.value = 'https://openrouter.ai/api/v1/chat/completions';
  ep.dispatchEvent(new h.window.Event('input'));
  assert.equal(sel.value, 'openrouter', 'a typed address does not show the server it is');
  ep.value = 'http://127.0.0.1:8080/v1/chat/completions';
  ep.dispatchEvent(new h.window.Event('input'));
  assert.equal(sel.value, 'other', 'an unknown address shows a named server');
  assert.ok(keyRows().every((r) => r.hidden), 'a key is asked for an address on this computer');
  // Find models: the list is a choice, and with no model yet the first is taken.
  const pick = doc.getElementById('assistantModelPick');
  assert.equal(pick.hidden, true, 'the choice of models shows before anything was found');
  doc.getElementById('assistantFindModels').click();
  await settle();
  assert.equal(pick.hidden, false, 'Find models did not offer the models it found');
  assert.deepEqual([...pick.options].map((o) => o.value), ['', 'claude-haiku-5-5', 'claude-opus-5-6']);
  assert.equal(doc.getElementById('assistantModel').value, 'claude-haiku-5-5', 'with no model, the first found was not taken');
  pick.value = 'claude-opus-5-6';
  pick.dispatchEvent(new h.window.Event('change'));
  await settle();
  assert.deepEqual(settings.at(-1), { assistantModel: 'claude-opus-5-6' }, 'choosing a model from the list did not save it');
  assert.equal(doc.getElementById('assistantModel').value, 'claude-opus-5-6');
  // Back to Ollama for the tests after this one, which read its address.
  sel.value = 'ollama';
  sel.dispatchEvent(new h.window.Event('change'));
  await settle();
  assert.deepEqual(settings.slice(-2), [{ assistantEndpoint: '' }, { assistantModel: '' }], "Ollama's row does not return the address to the default");
  assert.equal(sel.value, 'ollama', 'the default address (an empty field) does not read as Ollama');
  assert.ok(keyRows().every((r) => r.hidden), 'a key is asked for Ollama');
});

// ADR-259: a provider's key is sent once and never shown again; the page knows only whether one is saved.
test('a key is saved from its field, the field is emptied, and it can be removed', async () => {
  const k = doc.getElementById('assistantKey'), rm = doc.getElementById('assistantKeyRemove');
  assert.equal(k.type, 'password', 'the key is shown as it is typed');
  assert.equal(rm.hidden, true, 'Remove the key is offered with no key saved');
  k.value = '  sk-test-1  ';
  k.dispatchEvent(new h.window.Event('change'));
  await settle();
  assert.deepEqual(settings.at(-1), { assistantKey: 'sk-test-1' }, 'the key was not saved as typed');
  assert.equal(k.value, '', 'the key stays in the field after it is saved');
  assert.equal(rm.hidden, false, 'Remove the key is not offered once a key is saved');
  rm.click();
  await settle();
  assert.deepEqual(settings.at(-1), { assistantKey: '' }, 'Remove the key did not remove it');
  assert.equal(rm.hidden, true);
  keySet = true;
  doc.getElementById('helpersRecheck').click();
  await settle();
  assert.equal(rm.hidden, false, 'a key the status says is saved is not offered for removal');
  assert.match(k.placeholder, /a key is saved/);
  assert.equal(k.value, '', 'the page shows a key it was never sent');
});

// The time limit is the user's: shown from the status, saved as a whole number of minutes, refused in the window
// when it is not one, and named while a question waits.
test('the time limit is shown, saved, refused when it is no whole number of minutes', async () => {
  const mn = doc.getElementById('assistantMinutes');
  assert.equal(mn.closest('[data-adv]').dataset.adv, 'assistant', 'the time limit is not under the assistant switch');
  assert.equal(mn.value, '30', 'the saved time limit was not shown');
  doc.getElementById('assistantQuestion').value = 'When?';
  doc.getElementById('assistantAskBtn').click();
  await settle();
  assert.equal(waiting, 'Reading the document…', 'a screen reader is not told the answer is on its way');
  mn.value = '45';
  mn.dispatchEvent(new h.window.Event('change'));
  await settle();
  assert.deepEqual(settings.at(-1), { assistantMinutes: 45 }, 'the time limit was not saved as a number');
  const sent = settings.length;
  for (const bad of ['0', '121', '2.5', '']) {
    mn.value = bad;
    mn.dispatchEvent(new h.window.Event('change'));
    await settle();
  }
  assert.equal(settings.length, sent, 'a time limit outside 1..120 whole minutes was sent');
  assert.match(doc.getElementById('assistantSetStatus').textContent, /whole number of minutes from 1 to 120/);
});
