// The assistant's corner card and drawer in a real window (ADR-260).
//
// jsdom proves which element opens and shuts and where focus goes; it lays nothing out, so it cannot see whether the
// card is in the corner, whether the closed drawer is really off the screen, whether it slides in to the right edge,
// or whether the corner's notices and the card cover each other. Those are measured here. The switch is turned on in
// the status the page reads (the routes themselves are the Go tests'), and a rotation's answer is given the lost
// structure fact so a notice is up in the same corner.
import test, { after } from 'node:test';
import assert from 'node:assert/strict';
import { launch, shutdown } from './harness.mjs';
import { join } from 'node:path';
import { writeFixture } from './fixtures.mjs';

const DOC = writeFixture('assistantdrawer.pdf', { pages: 2, label: 'assistant drawer page' });

const h = await launch({
  routes: {
    '**/api/status': async (route) => {
      const res = await route.fetch();
      const answer = await res.json();
      answer.advanced = { ...(answer.advanced || {}), assistant: true };
      await route.fulfill({ response: res, json: answer });
    },
    '**/api/pages': async (route) => {
      const res = await route.fetch();
      const answer = await res.json();
      answer.taggingDropped = true;
      await route.fulfill({ response: res, json: answer });
    },
  },
});
const page = h.page;
after(async () => { await shutdown(h); });

const rect = (sel) => page.$eval(sel, (el) => {
  const r = el.getBoundingClientRect();
  const s = getComputedStyle(el);
  return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, visible: s.visibility === 'visible' && s.display !== 'none' };
});
// settledAt waits for the drawer to finish its slide: open is its right edge on the window's, shut is its left edge
// past the window's and `visibility: hidden`. Two equal frames is not enough — the slide's first frames can repeat the
// starting place — so the end position itself is waited for, and not reaching it in 3 s fails the test.
const settledAt = (open) => page.waitForFunction((o) => {
  const d = document.getElementById('assistantDrawer');
  const r = d.getBoundingClientRect();
  const s = getComputedStyle(d);
  return o ? Math.abs(r.right - innerWidth) < 0.5 && s.visibility === 'visible' && s.transform === 'none'
    : r.left >= innerWidth - 0.5 && s.visibility === 'hidden';
}, open, { timeout: 3000 });

test('the card sits in the corner, the drawer slides in to the right edge and out again, and focus follows', async () => {
  await h.openDocument(DOC, 2);
  await page.waitForFunction(() => !document.getElementById('assistantLauncher').hidden);
  for (const [width, height] of [[1280, 900], [375, 667]]) {
    await page.setViewportSize({ width, height });
    await page.waitForFunction((w) => innerWidth === w, width);
    const at = `${width}×${height}`;
    const card = await rect('#assistantLauncher');
    assert.ok(card.visible, `${at}: the card is not shown`);
    assert.ok(width - card.right >= 8 && width - card.right <= 24 && height - card.bottom >= 8 && height - card.bottom <= 24,
      `${at}: the card is not in the bottom-right corner: ${JSON.stringify(card)}`);
    if (process.env.NIB_UI_SHOTS) await page.screenshot({ path: join(process.env.NIB_UI_SHOTS, `assistant-card-${width}.png`) });
    const shut = await rect('#assistantDrawer');
    assert.ok(!shut.visible && shut.left >= width - 0.5, `${at}: the closed drawer is on the screen: ${JSON.stringify(shut)}`);
    await page.click('#assistantLauncher');
    await settledAt(true);
    const open = await rect('#assistantDrawer');
    assert.ok(open.visible, `${at}: the open drawer is not visible`);
    assert.ok(Math.abs(open.right - width) < 0.5 && open.top < 0.5 && Math.abs(open.bottom - height) < 0.5 && open.left >= -0.5,
      `${at}: the open drawer is not the right edge's full height inside the window: ${JSON.stringify(open)}`);
    assert.equal(await page.evaluate(() => document.activeElement.id), 'assistantQuestion', `${at}: opening did not focus the question`);
    // The question, the buttons and the answer's place are all inside the drawer and the window.
    for (const sel of ['#assistantQuestion', '#assistantAskBtn', '#assistantSummaryBtn', '#assistantAnswer', '#assistantClose']) {
      const r = await rect(sel);
      assert.ok(r.left >= open.left - 0.5 && r.right <= open.right + 0.5 && r.top >= -0.5 && r.bottom <= height + 0.5,
        `${at}: ${sel} is outside the drawer or the window: ${JSON.stringify(r)} in ${JSON.stringify(open)}`);
    }
    if (process.env.NIB_UI_SHOTS) await page.screenshot({ path: join(process.env.NIB_UI_SHOTS, `assistant-drawer-${width}.png`) });
    const answer = await rect('#assistantAnswer');
    assert.ok(answer.bottom - answer.top >= 80, `${at}: the answer has no room: ${JSON.stringify(answer)}`);
    await page.keyboard.press('Escape');
    await settledAt(false);
    const back = await rect('#assistantDrawer');
    assert.ok(!back.visible && back.left >= width - 0.5, `${at}: Escape did not slide the drawer away: ${JSON.stringify(back)}`);
    assert.equal(await page.evaluate(() => document.activeElement.id), 'assistantLauncher', `${at}: closing did not give focus back to the card`);
    // Closed, nothing in it takes focus: Tab from the card leaves the drawer alone.
    await page.keyboard.press('Tab');
    assert.equal(await page.evaluate(() => !!document.activeElement.closest('#assistantDrawer')), false, `${at}: Tab reached into the closed drawer`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
});

test('a notice in the corner stands above the card, and both can be pressed', async () => {
  // The drawer is shut, as the first test leaves it; said here so this test does not lean on that one passing.
  if (await page.$eval('#assistantDrawer', (d) => d.classList.contains('open'))) await page.click('#assistantClose');
  await settledAt(false);
  await page.$eval('#rotateRightBtn', (el) => el.click());
  await page.waitForFunction(() => !document.getElementById('tagNotice').hidden);
  const got = await page.evaluate(() => {
    const at = (el) => { const r = el.getBoundingClientRect(); return { left: r.left, top: r.top, right: r.right, bottom: r.bottom }; };
    const card = document.getElementById('assistantLauncher'), notice = document.getElementById('tagNotice');
    const hit = (el) => { const r = el.getBoundingClientRect(); return el.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)); };
    return { card: at(card), notice: at(notice), cardReachable: hit(card), dismissReachable: hit(document.getElementById('tagNoticeDismiss')) };
  });
  assert.ok(got.notice.bottom <= got.card.top + 0.5, `the notice and the card overlap: ${JSON.stringify(got)}`);
  assert.ok(got.cardReachable, 'the card is under something else');
  assert.ok(got.dismissReachable, "the notice's Dismiss is under something else");
  assert.deepEqual(h.consoleErrors, []);
});
