// A program in the terminal puts text into the clipboard with OSC 52. The echo
// server returns what is written to it, so a write is the program's output.
// No clipboard is touched: the page's and Wails' are both stand-ins.
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, connect, open, expectConnected, expectBuffer, buffer, write,
  openSettings, sessionAction, overlay, visible, tabs, isPhone } from './fixtures.mjs';

const osc = (text, target = 'c', end = '\x07') => `\x1b]52;${target};${Buffer.from(text).toString('base64')}${end}`;
const copied = (page) => page.evaluate(() => window.copied);

let marks = 0;
// output sends data as output of session n and returns once it was parsed.
async function output(page, n, data) {
  const mark = `<${++marks}>`;
  await write(page, n, data);
  await write(page, n, mark);
  await expectBuffer(page, n, mark);
  return mark;
}

let setTexts; // what reached Wails' Clipboard.SetText (object 1, method 0)

// secondTab opens one more echo session in front of the first.
async function secondTab(page) {
  await open(page, 'lab/fwd'); // the same server: trusted, its password remembered
  await expect(tabs(page)).toHaveCount(2); // the first is active until it is there
  const n = await expectConnected(page);
  await expectBuffer(page, n, 'welcome');
  return n;
}

test.beforeEach(async ({ page, app }, info) => {
  test.skip(isPhone(info), 'the same code on both layouts');
  setTexts = [];
  await page.route('**/wails/runtime', (route) => {
    const body = route.request().postDataJSON();
    if (body?.object !== 1 || body?.method !== 0) return route.fallback();
    setTexts.push(body.args.text);
    return route.fulfill({ contentType: 'application/json', body: '""' });
  });
  await page.addInitScript(() => {
    window.copied = [];
    navigator.clipboard.writeText = async (text) => { window.copied.push(text); };
  });
  await load(page, app.url);
});

test('live output reaches the clipboard without a word', async ({ page }) => {
  const n = await connect(page);
  await output(page, n, osc('first'));
  await output(page, n, osc('привіт\nсвіт', '', '\x1b\\'));
  await expect.poll(() => copied(page)).toEqual(['first', 'привіт\nсвіт']);
  await expect.poll(() => setTexts).toEqual(['first', 'привіт\nсвіт']);
  await expect(id(page, 'toast')).toHaveCount(0);
});

test('without a click Wails writes, and a failure is silent', async ({ page }) => {
  const n = await connect(page);
  await page.evaluate(() => { navigator.clipboard.writeText = () => Promise.reject(new Error('no click')); });
  await output(page, n, osc('by wails'));
  await expect.poll(() => setTexts).toEqual(['by wails']);
  let failed = 0;
  await page.route('**/wails/runtime', (route) => {
    if (route.request().postDataJSON()?.object !== 1) return route.fallback();
    failed += 1;
    return route.fulfill({ status: 500, body: 'no clipboard' });
  });
  await output(page, n, osc('lost'));
  await expect.poll(() => failed).toBe(1);
  await output(page, n, '');
  await expect(id(page, 'toast')).toHaveCount(0);
});

test('a question for the clipboard is never answered', async ({ page }) => {
  const sent = [];
  page.on('request', (r) => {
    if (!r.url().endsWith('/wails/runtime')) return;
    const call = r.postDataJSON()?.args;
    if (call?.methodName?.endsWith('.Write')) sent.push(call.args[1]);
  });
  const n = await connect(page);
  sent.length = 0;
  const query = '\x1b]52;c;?\x07';
  const mark = await output(page, n, query);
  // an answer would be queued ahead of this key
  await visible(page, 'terminal').click();
  await page.keyboard.type('.');
  await expectBuffer(page, n, `${mark}.`);
  expect(sent).toEqual([query, mark, '.']);
  expect(await copied(page)).toEqual([]);
});

test('only the tab in front of a visible window in use may copy', async ({ page }) => {
  const first = await connect(page);
  await secondTab(page);
  await output(page, first, osc('from behind'));
  expect(await copied(page)).toEqual([]);
  // coming to the front does not copy it either
  await tabs(page).and(page.locator(`[data-id="${first}"]`)).click();
  await output(page, first, osc('in front'));
  await expect.poll(() => copied(page)).toEqual(['in front']);

  const show = (state) => page.evaluate((s) => {
    Object.defineProperty(document, 'visibilityState', { get: () => s, configurable: true });
    Object.defineProperty(document, 'hidden', { get: () => s === 'hidden', configurable: true });
    document.dispatchEvent(new Event('visibilitychange'));
  }, state);
  await show('hidden');
  await output(page, first, osc('unseen'));
  await show('visible');
  await output(page, first, osc('seen'));
  await expect.poll(() => copied(page)).toEqual(['in front', 'seen']);

  // visible, but the keyboard is in another program
  await page.evaluate(() => { document.hasFocus = () => false; });
  await output(page, first, osc('elsewhere'));
  await page.evaluate(() => { delete document.hasFocus; });
  await output(page, first, osc('back'));
  await expect.poll(() => copied(page)).toEqual(['in front', 'seen', 'back']);
});

// hold makes every write of the page wait until the test ends it.
const hold = (page) => page.evaluate(() => {
  window.held = [];
  navigator.clipboard.writeText = (text) => new Promise((resolve, reject) => {
    window.copied.push(text);
    window.held.push({ resolve, reject });
  });
});
const end = (page, how) => page.evaluate((h) => window.held.shift()[h](new Error(h)), how);
const many = (from, to) => Array.from({ length: to - from + 1 }, (_, i) => osc(String(from + i))).join('');

test('one write at a time for the whole page, and the newest text is written last', async ({ page }) => {
  const first = await connect(page);
  await hold(page);
  await output(page, first, many(1, 100));
  expect(await copied(page), 'writes while the first is held').toEqual(['1']);

  const second = await secondTab(page);
  await output(page, second, many(101, 150));
  expect(await copied(page), 'writes of another tab').toEqual(['1']);

  await end(page, 'resolve');
  await expect.poll(() => copied(page)).toEqual(['1', '150']);
  await end(page, 'resolve');
  await expect.poll(() => setTexts).toEqual(['1', '150']);
  // idle again: the next copy is written at once, and nothing older follows
  await output(page, second, osc('next'));
  await expect.poll(() => copied(page)).toEqual(['1', '150', 'next']);
});

test('a failed write does not hold back the newest text', async ({ page }) => {
  const n = await connect(page);
  let failed = 0; // Wails refuses the first text too
  await page.route('**/wails/runtime', (route) => {
    const body = route.request().postDataJSON();
    if (body?.object !== 1 || body.args.text !== 'lost') return route.fallback();
    failed += 1;
    return route.fulfill({ status: 500, body: 'no clipboard' });
  });
  await hold(page);
  await output(page, n, osc('lost') + many(1, 3));
  expect(await copied(page)).toEqual(['lost']);
  await end(page, 'reject');
  await expect.poll(() => copied(page)).toEqual(['lost', '3']);
  await end(page, 'resolve');
  await expect.poll(() => setTexts).toEqual(['3']);
  expect(failed).toBe(1);
  await expect(id(page, 'toast')).toHaveCount(0);
});

test('what the user copies is not replaced by an older text of a program', async ({ page }) => {
  const n = await connect(page);
  await hold(page);
  await output(page, n, osc('written') + osc('waiting'));
  await visible(page, 'terminal').locator('.xterm-screen').dblclick({ position: { x: 10, y: 5 } });
  await page.keyboard.press('Control+Shift+C');
  await expect.poll(() => copied(page)).toEqual(['written', 'welcome']);
  await end(page, 'resolve');
  await end(page, 'resolve');
  await expect.poll(() => setTexts).toEqual(['written', 'welcome']);
  await output(page, n, osc('newer'));
  await expect.poll(() => copied(page)).toEqual(['written', 'welcome', 'newer']);
});

test('a failed attach call does not stop later copies', async ({ page }) => {
  const n = await connect(page);
  await output(page, n, osc('before'));
  let refused = 0;
  const attach = (route) => {
    if (!route.request().postData()?.includes('.Service.Attach"')) return route.fallback();
    refused += 1;
    return route.fulfill({ status: 500, body: 'no attach' });
  };
  await page.route('**/wails/runtime', attach);
  // Coming back to the app attaches every tab anew; right after the page is
  // shown it is ignored for a moment, so come back until the call is made.
  await expect.poll(async () => {
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    return refused;
  }).toBeGreaterThan(0);
  await expect(id(page, 'toast')).toHaveAttribute('data-kind', 'error');
  await page.unroute('**/wails/runtime', attach);
  await output(page, n, osc('after'));
  await expect.poll(() => copied(page)).toEqual(['before', 'after']);
});

test('replayed output does not copy again', async ({ page }) => {
  const n = await connect(page);
  const mark = await output(page, n, osc('old'));
  await expect.poll(() => copied(page)).toEqual(['old']);

  await sessionAction(page, test.info(), 'btn-disconnect');
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await id(page, 'btn-reconnect').filter({ visible: true }).click();
  await expectConnected(page);
  await output(page, n, '');
  expect(await copied(page), 'after a reconnect').toEqual(['old']);

  await page.reload();
  await page.waitForFunction(() => window.sshdeckDebug);
  await expectConnected(page);
  // in server mode the first replay can be lost, which takes about 7 s to repair
  await expect.poll(() => buffer(page, n), { timeout: 15_000 }).toContain(mark);
  await output(page, n, '');
  expect(await copied(page), 'after a reload').toEqual([]);
  await output(page, n, osc('new'));
  await expect.poll(() => copied(page)).toEqual(['new']);
});

test.describe('switched off', () => {
  test.use({ settings: 'program_clipboard: false\n' });

  test('nothing is copied until it is switched on again', async ({ page, app }) => {
    const n = await connect(page);
    await output(page, n, osc('refused'));
    expect(await copied(page)).toEqual([]);

    const stored = () => readFile(path.join(app.data, 'settings.yaml'), 'utf8');
    const flip = async (on) => {
      await openSettings(page, 'general');
      const box = id(page, 's-program-clipboard');
      await expect(box).toBeChecked({ checked: !on });
      await expect(id(page, 'settings-panel-general')).toContainText('Programs in the terminal may copy to the clipboard');
      await box.setChecked(on);
      await id(page, 'settings-save').click();
      await expect(id(page, 'dlg-settings')).toHaveCount(0);
      await expect.poll(stored).toContain(`program_clipboard: ${on}`);
    };
    await flip(true);
    await output(page, n, osc('allowed'));
    await expect.poll(() => copied(page)).toEqual(['allowed']);
    await flip(false);
    await output(page, n, osc('refused again'));
    expect(await copied(page)).toEqual(['allowed']);
    expect(setTexts).toEqual(['allowed']);
  });
});
