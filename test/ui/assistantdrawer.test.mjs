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
const OTHER = writeFixture('assistantother.pdf', { pages: 3, label: 'another document' });
const sent = [];
let hold = null; // a promise the next answer waits for

const h = await launch({
  routes: {
    '**/api/status': async (route) => {
      const res = await route.fetch();
      const answer = await res.json();
      answer.advanced = { ...(answer.advanced || {}), assistant: true };
      await route.fulfill({ response: res, json: answer });
    },
    '**/api/assistant/ask': async (route) => {
      const { question, history } = JSON.parse(route.request().postData());
      sent.push({ question, history });
      if (hold) await hold;
      const answer = question === 'long' ? Array.from({ length: 80 }, (_, i) => `Clause ${i + 1} says so.`).join('\n') : 'On the first of each month.\nSee page 2.';
      await route.fulfill({ json: { answer, pages: 2, pagesOf: 2, cut: false, noText: [] } });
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
    for (const sel of ['#assistantQuestion', '#assistantAskBtn', '#assistantSummaryBtn', '#assistantChat', '#assistantClose']) {
      const r = await rect(sel);
      assert.ok(r.left >= open.left - 0.5 && r.right <= open.right + 0.5 && r.top >= -0.5 && r.bottom <= height + 0.5,
        `${at}: ${sel} is outside the drawer or the window: ${JSON.stringify(r)} in ${JSON.stringify(open)}`);
    }
    if (process.env.NIB_UI_SHOTS) await page.screenshot({ path: join(process.env.NIB_UI_SHOTS, `assistant-drawer-${width}.png`) });
    const chat = await rect('#assistantChat'), box = await rect('#assistantQuestion');
    assert.ok(chat.bottom - chat.top >= 80, `${at}: the chat has no room: ${JSON.stringify(chat)}`);
    assert.ok(box.top >= chat.bottom - 0.5, `${at}: the box to type in is not under the chat`);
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

// ADR-270: the drawer is a chat. The question is a coloured bubble on the right, the answer a white one on the left, in
// both themes and at both widths, each readable on its ground; a long answer is shown from its start, under its question.
test('a question is a coloured bubble on the right and its answer a white one on the left', async () => {
  const measure = () => page.evaluate(() => {
    const lum = (css) => {
      const [r, g, b] = css.match(/[\d.]+/g).map(Number).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const chat = document.getElementById('assistantChat');
    const c = chat.getBoundingClientRect();
    const of = (sel) => {
      const el = [...chat.querySelectorAll(sel)].at(-1), r = el.getBoundingClientRect(), s = getComputedStyle(el);
      const a = lum(s.color), b = lum(s.backgroundColor);
      return { left: r.left - c.left, right: c.right - r.right, top: r.top - c.top, bottom: r.bottom - c.top, ground: s.backgroundColor, contrast: (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05) };
    };
    return { q: of('.question'), a: of('.answer'), wide: chat.scrollWidth - chat.clientWidth, high: chat.clientHeight };
  });
  await page.click('#assistantLauncher');
  await settledAt(true);
  const theme = await page.evaluate(() => document.documentElement.getAttribute('data-appearance'));
  const ask = async (text) => {
    const n = await page.$$eval('#assistantChat .answer:not(.waiting)', (l) => l.length);
    await page.fill('#assistantQuestion', text);
    await page.press('#assistantQuestion', 'Enter');
    await page.waitForFunction((k) => document.querySelectorAll('#assistantChat .answer:not(.waiting)').length === k + 1, n);
  };
  for (const [width, height] of [[1280, 900], [375, 667]]) {
    await page.setViewportSize({ width, height });
    await page.waitForFunction((w) => innerWidth === w, width);
    await ask('When is the rent due?');
    for (const look of ['dark', 'light']) {
      await page.evaluate((l) => document.documentElement.setAttribute('data-appearance', l), look);
      const at = `${width}×${height}, ${look}`;
      const { q, a, wide } = await measure();
      if (process.env.NIB_UI_SHOTS) await page.screenshot({ path: join(process.env.NIB_UI_SHOTS, `assistant-chat-${width}-${look}.png`) });
      assert.ok(q.right <= 20 && q.left > 40, `${at}: the question is not on the right: ${JSON.stringify(q)}`);
      assert.ok(a.left <= 20 && a.right > 40, `${at}: the answer is not on the left: ${JSON.stringify(a)}`);
      assert.ok(a.top >= q.bottom, `${at}: the answer is not under its question`);
      assert.equal(a.ground, 'rgb(255, 255, 255)', `${at}: the answer's bubble is not white`);
      const [r, g, b] = q.ground.match(/[\d.]+/g).map(Number);
      assert.ok(Math.max(r, g, b) - Math.min(r, g, b) > 60, `${at}: the question's bubble has no colour: ${q.ground}`);
      assert.ok(q.contrast >= 4.5 && a.contrast >= 4.5, `${at}: a bubble's text is hard to read: ${q.contrast.toFixed(2)}, ${a.contrast.toFixed(2)}`);
      assert.ok(wide <= 0, `${at}: the chat scrolls sideways`);
    }
  }
  await page.evaluate((t) => (t === null ? document.documentElement.removeAttribute('data-appearance') : document.documentElement.setAttribute('data-appearance', t)), theme);
  await page.setViewportSize({ width: 1280, height: 900 });
  await ask('long');
  const { q, a, high } = await measure();
  assert.ok(a.bottom > high, 'stimulus: the long answer fits the chat');
  assert.ok(q.top >= -0.5 && q.top < 30, `a long answer is not shown from its start, under its question: ${JSON.stringify(q)}`);
  await page.keyboard.press('Escape');
  await settledAt(false);
});

// ADR-270: each document has its own chat. An answer lands in the chat it was asked in, though another tab is in front,
// and no document's questions go to the model with another's.
test('each document keeps its own chat, and an answer lands in the one it was asked in', async () => {
  const state = () => page.evaluate(() => ({
    about: document.getElementById('assistantAbout').textContent,
    lines: [...document.querySelectorAll('#assistantChat .chatbubble')].map((p) => p.textContent),
    waits: !!document.querySelector('#assistantChat .waiting'), status: document.getElementById('assistantStatus').textContent, ask: !document.getElementById('assistantAskBtn').disabled,
  }));
  const tab = (name) => page.evaluate((n) => [...document.querySelectorAll('#tabstrip [role="tab"], #tabstrip .tab')].find((t) => t.textContent.includes(n)).click(), name);
  await page.click('#assistantLauncher');
  await settledAt(true);
  const before = (await state()).lines.length;
  let release;
  hold = new Promise((r) => { release = r; });
  await page.fill('#assistantQuestion', 'asked in the first');
  await page.press('#assistantQuestion', 'Enter');
  await page.waitForFunction(() => document.querySelector('#assistantChat .waiting'));
  assert.equal((await state()).ask, false, 'a second question is offered while the first waits');
  await h.openDocument(OTHER, 3);
  await page.waitForFunction(() => document.getElementById('assistantAbout').textContent.includes('assistantother'));
  assert.deepEqual(await state(), { about: 'About assistantother.pdf', lines: [], waits: false, status: '', ask: true },
    "another document shows the first one's chat, or its waiting");
  hold = null;
  release();
  await page.fill('#assistantQuestion', 'asked in the second');
  await page.press('#assistantQuestion', 'Enter');
  await page.waitForFunction(() => document.querySelectorAll('#assistantChat .answer:not(.waiting)').length === 1);
  assert.deepEqual(sent.at(-1), { question: 'asked in the second', history: [] }, "a question about one document carried another's chat");
  assert.equal((await state()).lines[0], 'asked in the second');
  await tab('assistantdrawer');
  await page.waitForFunction(() => document.getElementById('assistantAbout').textContent.includes('assistantdrawer') && !document.querySelector('#assistantChat .waiting'));
  const back = await state();
  assert.equal(back.lines.length, before + 2, 'the first document lost its chat, or the answer that landed while it was behind');
  assert.equal(back.lines.at(-2), 'asked in the first');
  assert.equal(back.ask, true);
  await page.click('#assistantClose');
  await settledAt(false);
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

// The assistant's settings (ADR-259): one column of labels and one of controls at a desktop width, one column at a
// phone's, every control inside the card, and the key row only for a provider.
test('the settings are a label column and a control column, nothing runs out of the card, and a phone gets one column', async () => {
  const id = await h.settingsPage('Toggle Features');
  await page.waitForFunction(() => !document.querySelector('.assistantset').hidden);
  const measure = () => page.evaluate(() => {
    const box = (el) => { const r = el.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom }; };
    const set = document.querySelector('.assistantset');
    const shown = (el) => el.checkVisibility();
    return {
      card: box(document.getElementById('featuresAdvancedCard')),
      labels: [...set.querySelectorAll(':scope > label')].filter(shown).map((l) => ({ text: l.textContent.trim(), ...box(l) })),
      controls: [...set.querySelectorAll('input, select, button')].filter(shown).map((c) => ({ id: c.id, ...box(c) })),
      keyShown: shown(document.getElementById('assistantKey')),
    };
  });
  for (const [width, height] of [[1280, 900], [375, 667]]) {
    await page.setViewportSize({ width, height });
    await page.waitForFunction((w) => innerWidth === w, width);
    await page.$eval('.assistantset', (el) => el.scrollIntoView({ block: 'start' }));
    if (process.env.NIB_UI_SHOTS) await page.screenshot({ path: join(process.env.NIB_UI_SHOTS, `assistant-settings-${width}.png`) });
    const at = `${width}×${height}`;
    const m = await measure();
    assert.ok(m.controls.length >= 5, `${at}: fewer controls than the settings hold: ${JSON.stringify(m.controls.map((c) => c.id))}`);
    for (const c of m.controls) {
      assert.ok(c.left >= m.card.left - 0.5 && c.right <= m.card.right + 0.5, `${at}: #${c.id} runs out of the card: ${JSON.stringify(c)} in ${JSON.stringify(m.card)}`);
    }
    const lefts = new Set(m.labels.map((l) => Math.round(l.left)));
    assert.equal(lefts.size, 1, `${at}: the labels do not start in one column: ${JSON.stringify(m.labels)}`);
    const labelRight = Math.max(...m.labels.map((l) => l.right));
    const field = m.controls.find((c) => c.id === 'assistantEndpoint');
    if (width === 1280) assert.ok(field.left > labelRight, `${at}: the address is not in a column beside its label`);
    else assert.ok(field.top > m.labels.find((l) => l.text === 'Address').bottom - 0.5, `${at}: on a phone the address is not under its label`);
    assert.equal(m.keyShown, false, `${at}: a key is asked for Ollama on this computer`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
  await h.closeAppPage(id);
  assert.deepEqual(h.consoleErrors, []);
});
