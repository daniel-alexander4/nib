// The keys dialog and the backup name the vault's post-quantum key file — ADR-251, /pending 985.
//
// A key added for another computer, and a backup restored anywhere, open the vault only with a copy of that file, so
// the two places a user goes to do either say which file it is; a vault the upgrade could not reach says why.
//
// ── Ceiling ─────────────────────────────────────────────────────────────────
// The server half (`pqKeyFile`/`pqProblem` on GET /api/ssh/keys) is `TestAnOlderVaultGetsThePostQuantumLayerWhenItIsUnlocked`
// in internal/server. One boot per file — see boot.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { boot } from './boot.mjs';

const FILE = '/home/u/.ssh/nib-vault-3ab046f0.key';
let keys = { keys: [], candidates: [], pqKeyFile: FILE };
const h = await boot({
  routes: {
    '/api/ssh/keys': () => keys,
    '/api/vault/export': () => new Response('vault-bytes', { status: 200, headers: { 'Content-Disposition': 'attachment; filename="vault.nib"' } }),
  },
});
const { document: doc, settle } = h;
const $ = (id) => doc.getElementById(id);

test('the keys dialog names the post-quantum key file', async () => {
  await settle();
  $('manageKeysBtn').click();
  await settle();
  assert.equal($('keysPQ').hidden, false, 'the post-quantum line is not shown');
  assert.ok($('keysPQ').textContent.includes(FILE), 'the keys dialog does not name the file another computer needs');
});

test('a vault the upgrade could not reach says why, and that it still opens', async () => {
  keys = { keys: [], candidates: [], pqProblem: 'could not write the vault\'s post-quantum key file: read-only file system' };
  $('keysClose').click();
  $('manageKeysBtn').click();
  await settle();
  assert.match($('keysPQ').textContent, /read-only file system/);
  assert.match($('keysPQ').textContent, /still opens with your SSH key alone/);
});

test('a vault without the layer shows no line', async () => {
  keys = { keys: [], candidates: [] };
  $('keysClose').click();
  $('manageKeysBtn').click();
  await settle();
  assert.equal($('keysPQ').hidden, true);
});

test('saving a backup names the file to keep with it', async () => {
  keys = { keys: [], candidates: [], pqKeyFile: FILE };
  h.window.URL.createObjectURL = () => 'blob:x';
  h.window.URL.revokeObjectURL = () => {};
  globalThis.URL.createObjectURL = () => 'blob:x';
  globalThis.URL.revokeObjectURL = () => {};
  $('backupBtn').click();
  await settle();
  const toasts = [...doc.querySelectorAll('.toast, #toast, [role="status"]')].map((e) => e.textContent).join('\n');
  assert.ok(toasts.includes(FILE), `the backup does not name the post-quantum key file (shown: ${toasts.slice(0, 200)})`);
});
