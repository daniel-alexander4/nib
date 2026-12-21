// What a user whose vault's post-quantum key file is missing is shown — ADR-251, /pending 985.
//
// The SSH key opened its slot; the second half of the seal, the post-quantum key file, was not where the vault looks
// for it. The key-missing screen would send the user after a key that was just found, so the state is its own: it
// names the file, and it takes a path to a copy of it.
//
// ── Ceiling ─────────────────────────────────────────────────────────────────
// The server half (which open error maps to this state, and that the pointed-at copy is checked and put back) is
// `TestAMissingPostQuantumFileIsSaidAndAPointedCopyUnlocks` in internal/server. This tier sees only what the client
// renders from a status it is handed and what it sends.
//
// One boot per file — see boot.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';

const FILE = '/home/u/.ssh/nib-vault-3ab046f0.key';
let state = { state: 'pq-key-missing', pqKeyFile: FILE, version: 'test' };
let statusCalls = 0;
let enrollCalls = 0;
const posted = [];
const h = await boot({
  routes: {
    '/api/status': () => { statusCalls++; return state; },
    '/api/ssh/enroll': () => { enrollCalls++; return state; },
    '/api/ssh/pqkey': (opts) => {
      const body = JSON.parse(opts.body);
      posted.push(body.path);
      if (body.path === '/nowhere.key') return new Response(JSON.stringify({ error: 'no file at /nowhere.key' }), { status: 400, headers: { 'Content-Type': 'application/json' } });
      state = { state: 'ready', version: 'test' };
      return state;
    },
  },
});
const { document: doc, settle } = h;
const $ = (id) => doc.getElementById(id);

function shown(el) {
  for (let n = el; n; n = n.parentElement) if (n.hidden) return false;
  return true;
}

test('the screen names the post-quantum key file, and not a missing SSH key', async () => {
  await settle();
  assert.match($('authTitle').textContent, /post-quantum key file not found/i);
  assert.ok($('authHint').textContent.includes(FILE), 'the screen does not say which file the vault needs');
  assert.doesNotMatch($('authHint').textContent, /can't read the SSH key/i);
  assert.ok($('pqKeyRow') && shown($('pqKeyRow')), 'the way to point at a copy is not offered');
  assert.equal($('keyChoice').hidden, true, 'the key-choice form is offered over a vault that only lacks its file');
  assert.equal(shown($('repointRow')), false, 'the SSH-key repoint is offered for a key that was found');
});

test('Retry re-reads the status and never enrols', async () => {
  await settle();
  const before = statusCalls;
  $('authForm').dispatchEvent(new h.window.Event('submit', { bubbles: true, cancelable: true }));
  await settle();
  assert.ok(statusCalls > before, 'Retry did not re-read /api/status');
  assert.equal(enrollCalls, 0, 'Retry over a missing post-quantum file posted an enrolment');
});

test('a refused path is said and the screen stands; a good one unlocks', async () => {
  await settle();
  $('pqKeyPath').value = '/nowhere.key';
  $('pqKeyGo').click();
  await settle();
  assert.deepEqual(posted, ['/nowhere.key'], 'the path typed was not the path sent');
  assert.match($('authError').textContent, /no file at \/nowhere\.key/);
  assert.ok(shown($('pqKeyRow')), 'a refused path took the recovery away');
  $('pqKeyPath').value = '  /backup/nib-vault-3ab046f0.key ';
  $('pqKeyGo').click();
  await settle();
  assert.equal(posted[1], '/backup/nib-vault-3ab046f0.key', 'the path was not trimmed');
  assert.equal(shown($('pqKeyRow')), false, 'the recovery is still offered after the vault opened');
});
