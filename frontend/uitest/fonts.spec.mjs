// The fonts that come with the app.
import { test, expect, id, load, connect, visible, activeTab, openSettings, expectConnected, expectBuffer, type,
  closeDrawer } from './fixtures.mjs';

const BUNDLED = ['Fira Code', 'IBM Plex Mono', 'JetBrains Mono', 'Source Code Pro'];
const FONT = '"JetBrains Mono", "Fira Code", "DejaVu Sans Mono", "Noto Sans Mono", "Roboto Mono", monospace';
const FIRA = '"sshdeck Fira Code"';
const FILES = [['FiraCode-Bold.woff2', 200, 107788], ['FiraCode-Regular.woff2', 200, 103240]];
const FAILED = 'Could not load the font Fira Code; the default one is used.';

const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const family = (page) => visible(page, 'terminal').locator('.xterm-rows')
  .evaluate((el) => getComputedStyle(el).fontFamily);
const file = (url) => new URL(url).pathname.match(/^\/fonts\/(.+)$/)?.[1];

async function preset(page, url, fontFamily) {
  await api(page, 'saveSettings', { ...(await stored(page)), fontFamily }, 'en-US');
  await load(page, url);
}

async function choose(page, name) {
  await openSettings(page, 'appearance');
  await id(page, 's-font').selectOption(name);
  await id(page, 'settings-save').click();
}

// record lists, in order, the font requests, their ends and the sizes sent to
// the sessions.
function record(page) {
  const events = [];
  page.on('request', (r) => {
    if (file(r.url())) events.push({ font: file(r.url()) });
    if (!r.url().endsWith('/wails/runtime')) return;
    const call = r.postDataJSON()?.args;
    if (!call?.methodName?.endsWith('.Service.Resize')) return;
    const [session, cols, rows] = call.args;
    events.push({ session, cols, rows });
  });
  page.on('requestfinished', (r) => {
    if (file(r.url())) events.push({ done: file(r.url()) });
  });
  return events;
}

const requested = (events) => events.filter((e) => e.font).map((e) => e.font).sort();

// The visible terminal has the cells of Fira Code, measured in the page on a
// canvas, and the session has the columns that are drawn.
async function expectMeasured(page, n, events) {
  await expect.poll(async () => {
    const got = await visible(page, 'terminal').evaluate((el, font) => {
      const ctx = document.createElement('canvas').getContext('2d');
      ctx.font = `14px ${font}`;
      const m = ctx.measureText('W');
      return {
        row: el.querySelector('.xterm-rows > div').getBoundingClientRect().height,
        width: el.querySelector('.xterm-screen').getBoundingClientRect().width,
        wantRow: Math.ceil((m.fontBoundingBoxAscent + m.fontBoundingBoxDescent) * devicePixelRatio) / devicePixelRatio,
        advance: m.width,
      };
    }, FIRA);
    const cols = events.findLast((e) => e.session === n)?.cols;
    const ok = Math.abs(got.row - got.wantRow) < 0.01 && Math.abs(got.width - cols * got.advance) <= 1;
    return ok || { ...got, cols };
  }, { message: `terminal ${n} is measured with Fira Code` }).toBe(true);
}

// What Chrome drew the text of the visible terminal with.
async function expectDrawnWithFira(page, text) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send('DOM.enable');
  await cdp.send('CSS.enable');
  await expect.poll(async () => {
    await visible(page, 'terminal').locator('.xterm-rows span').filter({ hasText: text }).first().evaluate((el) => {
      for (const old of document.querySelectorAll('[data-probe]')) old.removeAttribute('data-probe');
      el.setAttribute('data-probe', '');
    });
    const { root } = await cdp.send('DOM.getDocument');
    const { nodeId } = await cdp.send('DOM.querySelector', { nodeId: root.nodeId, selector: '[data-probe]' });
    if (!nodeId) return [];
    const { fonts } = await cdp.send('CSS.getPlatformFontsForNode', { nodeId });
    return fonts.map((f) => [f.familyName, f.isCustomFont]);
  }, { message: 'the font the text is drawn with' }).toEqual([['Fira Code', true]]);
  await cdp.detach();
}

const faces = (page) => page.evaluate(() => [...document.fonts]
  .filter((f) => f.status !== 'unloaded')
  .map((f) => `${f.family.replaceAll('"', '')} ${f.weight} ${f.status}`).sort());

const options = (page) => id(page, 's-font').locator('option')
  .evaluateAll((all) => all.map((o) => [o.value, o.textContent.trim()]));
const named = (...names) => names.map((name) => [name, name]);
const DEFAULT = ['', 'Default (monospace)'];

test.describe('with installed fonts', () => {
  test.use({ fonts: 'Hack,JetBrains Mono,Zed Mono' });

  test('the list has the built-in fonts once, before the installed ones', async ({ page, app }) => {
    await openSettings(page);
    await expect.poll(() => options(page)).toEqual([DEFAULT, ...named(...BUNDLED, 'Hack', 'Zed Mono')]);

    await preset(page, app.url, 'Nope Mono');
    await openSettings(page);
    await expect.poll(() => options(page)).toEqual([DEFAULT, ['Nope Mono', 'Nope Mono (not installed here)'],
      ...named(...BUNDLED, 'Hack', 'Zed Mono')]);
  });
});

test('without a list of fonts the built-in ones are offered', async ({ page, app }) => {
  await openSettings(page, 'appearance');
  await expect(id(page, 'dlg-settings')).toContainText('Only the built-in fonts are available on this device.');
  expect(await options(page)).toEqual([DEFAULT, ...named(...BUNDLED)]);

  // a built-in font is never missing
  await preset(page, app.url, 'Source Code Pro');
  await openSettings(page, 'appearance');
  await expect(id(page, 's-font')).toHaveValue('Source Code Pro');
  expect(await options(page)).toEqual([DEFAULT, ...named(...BUNDLED)]);
});

test('the default font looks as before and loads nothing', async ({ page }) => {
  const events = record(page);
  await connect(page);
  await expect.poll(() => family(page)).toBe(FONT);
  await page.reload();
  await expectConnected(page);
  await expect.poll(() => family(page)).toBe(FONT);
  await choose(page, '');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await expect.poll(() => family(page)).toBe(FONT);
  expect(requested(events)).toEqual([]);
  expect(await faces(page)).toEqual([]);
});

test('a chosen built-in font is loaded before the terminals are measured with it', async ({ page }) => {
  const events = record(page);
  const answered = [];
  page.on('response', (r) => {
    if (file(r.url())) answered.push(r.body().then((body) => [file(r.url()), r.status(), body.length]));
  });
  const n = await connect(page);
  const held = [];
  await page.route('**/fonts/**', (route) => { held.push(route); });

  await choose(page, 'Fira Code');
  await expect.poll(() => held.length).toBe(2);
  await expect(id(page, 'settings-save')).toHaveAttribute('aria-busy', 'true');
  await expect(id(page, 'settings-save')).toBeDisabled();
  expect(await family(page), 'while the font is on its way').toBe(FONT);
  for (const route of held) await route.continue();

  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await expect.poll(() => family(page)).toBe(`${FIRA}, ${FONT}`);
  await closeDrawer(page);
  await expectMeasured(page, n, events);
  await expectDrawnWithFira(page, 'welcome');
  expect((await Promise.all(answered)).sort()).toEqual(FILES);
  expect(requested(events), 'only the chosen family').toEqual(FILES.map(([name]) => name));
  expect(await faces(page)).toEqual(['sshdeck Fira Code 400 loaded', 'sshdeck Fira Code 700 loaded']);

  // a terminal opened afterwards
  await page.unroute('**/fonts/**');
  const other = await connect(page, 'lab/hex');
  expect(await family(page)).toBe(`${FIRA}, ${FONT}`);
  await expectMeasured(page, other, events);
  await expectDrawnWithFira(page, 'ready');
});

test('after a reload the saved font is there before the first size is sent', async ({ page, app }) => {
  // passing the requests through also keeps them out of the cache
  await page.route('**/fonts/**', (route) => route.continue());
  await preset(page, app.url, 'Fira Code');
  const n = await connect(page);
  const events = record(page);
  await page.reload();
  await expectConnected(page);
  await expect(activeTab(page)).toHaveAttribute('data-id', String(n));
  await expect.poll(() => events.some((e) => e.session === n)).toBe(true);
  const first = events.findIndex((e) => e.session !== undefined);
  expect(events.slice(0, first).filter((e) => e.done).map((e) => e.done).sort()).toEqual(FILES.map(([name]) => name));
  expect(requested(events)).toEqual(FILES.map(([name]) => name));
  await expect.poll(() => family(page)).toBe(`${FIRA}, ${FONT}`);
  await expectMeasured(page, n, events);
  await expectDrawnWithFira(page, 'welcome');
});

test('a font that cannot be loaded does not stand in the way', async ({ page }) => {
  await page.route('**/fonts/**', (route) => route.abort());
  const n = await connect(page);
  await choose(page, 'Fira Code');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await expect(id(page, 'toast').filter({ hasText: FAILED })).toHaveCount(1);
  expect(await family(page)).toBe(FONT);
  await id(page, 'toast-close').click(); // it would stay, over the controls
  await closeDrawer(page);
  await type(page, 'still-typing');
  await expectBuffer(page, n, 'still-typing');
  expect((await stored(page)).fontFamily).toBe('Fira Code');
  await openSettings(page, 'appearance');
  await expect(id(page, 's-font')).toHaveValue('Fira Code');

  await page.reload();
  await expectConnected(page);
  await expectBuffer(page, n, 'still-typing');
  await expect(id(page, 'toast').filter({ hasText: FAILED })).toHaveCount(1);
  expect(await family(page)).toBe(FONT);
});
