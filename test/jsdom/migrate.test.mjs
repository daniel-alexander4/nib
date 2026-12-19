// The migration screen: an old password vault re-keyed to an SSH key (/pending 11).
//
// **The last of the three unlock flows to be driven.** First run is `firstrun.test.mjs`, the
// key-missing recovery and the passphrase unlock are tier 3's `test/ui/unlock.test.mjs`. This one
// was left to "a real machine" because no tier could fabricate a v1 password vault. That was
// true and beside the point, as it was for the unlock overlay: `applyStatus` branches on
// `st.state` alone, so `/api/status` answering `migrate` IS the screen's whole input, and the
// server half (`/api/ssh/migrate` re-keying a real v1 vault) is Go-tested in `internal/server`.
// What neither half saw is the seam: the password typed here reaching that route, beside the key
// the user chose, and the screen getting out of the way when the server says it worked.
//
// One boot per file — see boot.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';

const MIGRATE = {
  state: 'migrate',
  candidates: ['/home/u/.ssh/id_ed25519'],
  defaultKeyPath: '/home/u/.ssh/id_ed25519',
  version: 'test',
};
const READY = { state: 'ready', version: 'test', autoUpdate: false, updateCheckLocked: false, advanced: {} };

let posted = [];
let answer = READY;
const h = await boot({
  routes: {
    '/api/status': () => MIGRATE,
    '/api/ssh/migrate': (opts) => { posted.push(JSON.parse(opts.body)); return answer; },
    '/api/ssh/enroll': () => { throw new Error('the migration screen posted to the ENROL route'); },
  },
});
const { document: doc, settle } = h;
const overlay = () => doc.getElementById('authOverlay');
const press = () => doc.getElementById('authForm').dispatchEvent(new h.window.Event('submit', { bubbles: true, cancelable: true }));

test('a vault that still has a password is shown the migration screen, with a password field', async () => {
  await settle();
  assert.equal(overlay().hidden, false, 'the auth overlay is hidden on a vault that needs migrating');
  assert.equal(doc.getElementById('authTitle').textContent, 'Migrate to SSH-key unlock');
  assert.equal(doc.getElementById('migrateRow').hidden, false, 'the old password cannot be typed: its row is hidden');
  assert.equal(doc.getElementById('authPwLabel').textContent, 'Current vault password');
  assert.equal(doc.getElementById('authSubmit').textContent, 'Migrate');
});

test('a wrong password is said, and the screen stays', async () => {
  await settle();
  posted = [];
  answer = new Response(JSON.stringify({ error: 'wrong password' }), { status: 401 });
  doc.getElementById('authPw').value = 'not it';
  press();
  await settle();
  assert.equal(posted.length, 1, 'the screen did not post to /api/ssh/migrate');
  assert.match(doc.getElementById('authError').textContent, /wrong password/,
    `the refusal is not shown: ${JSON.stringify(doc.getElementById('authError').textContent)}`);
  assert.equal(overlay().hidden, false, 'a refused migration let the user past the lock');
});

test('the typed password and the chosen key reach the migration route, and a re-keyed vault opens', async () => {
  await settle();
  posted = [];
  answer = READY;
  doc.getElementById('authPw').value = 'old secret';
  press();
  await settle();
  assert.deepEqual(posted, [{ password: 'old secret', mode: 'use', keyPath: '/home/u/.ssh/id_ed25519' }],
    'the route was not sent the typed password beside the chosen key');
  assert.equal(overlay().hidden, true, 'the server said the vault is open and the lock screen stayed up');
});
