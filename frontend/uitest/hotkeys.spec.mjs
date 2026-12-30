// The hotkeys: the terminal font size by key and wheel, and the section of the
// settings that changes the keys. The hex shell shows what reaches the server.
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, calls, connect, buffer, openSettings, settingsSection, visible, tabs,
  isPhone } from './fixtures.mjs';

test.beforeEach(({}, info) => {
  test.skip(isPhone(info), 'hardware keyboard');
});

const DEFAULTS = {
  copy: 'Ctrl+Shift+KeyC', paste: 'Ctrl+Shift+KeyV', fontLarger: 'Ctrl+PageUp', fontSmaller: 'Ctrl+PageDown',
  find: 'Ctrl+Shift+KeyF',
};
const PAGE_UP = '1b5b353b357e'; // what xterm sends for Ctrl+PgUp

const fkey = (n) => `F${n}`; // a function key by its number

const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const expectStored = (page, part, message) => expect.poll(() => stored(page), message).toMatchObject(part);
const rows = (page) => visible(page, 'terminal').locator('.xterm-rows');
const expectSize = async (page, px) => {
  await expect(rows(page)).toHaveCSS('font-size', `${px}px`);
  await expect.poll(() => page.evaluate(() => window.sshdeckDebug.store.getState().boot.settings.fontSize)).toBe(px);
};
const saves = (made) => made.filter((name) => name === 'SetFontSize').length;
// what nothing should happen waits for: longer than the delay of a save
const quiet = (page) => page.waitForTimeout(700);
const row = (page, action) => id(page, `hotkey-${action}`);

// Saves settings behind the page's back and loads it again.
async function preset(page, url, changes) {
  await api(page, 'saveSettings', { ...(await stored(page)), ...changes }, 'en-US');
  await load(page, url);
}

async function session(page) {
  const n = await connect(page, 'lab/hex');
  await visible(page, 'terminal').click();
  // Everything the server got so far, and nothing else.
  const received = (hex) => expect.poll(async () => (await buffer(page, n)).replace(/\n/g, ''), `sent ${hex}`)
    .toBe('ready' + hex);
  return { n, received };
}

// A keydown on the terminal as a browser with another layout makes it.
const keydown = (page, init) => visible(page, 'terminal').locator('textarea').evaluate((el, i) => {
  el.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, keyCode: 0, ...i }));
  el.dispatchEvent(new KeyboardEvent('keyup', { bubbles: true, ...i }));
}, init);

const wheel = async (page, deltaY, ctrl = true) => {
  await visible(page, 'terminal').locator('.xterm-screen').hover();
  if (ctrl) await page.keyboard.down('Control');
  await page.mouse.wheel(0, deltaY);
  if (ctrl) await page.keyboard.up('Control');
};

async function record(page, action, keys) {
  await row(page, action).click();
  await expect(row(page, action)).toHaveAttribute('data-recording', 'true');
  await page.keyboard.press(keys);
}

const save = async (page) => {
  await id(page, 'settings-save').click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
};

test('Ctrl+PgUp and Ctrl+PgDn change the size, save it once and send nothing', async ({ page, app }) => {
  const { received } = await session(page);
  const before = await stored(page);
  const made = calls(page);
  await page.keyboard.press('Control+PageUp');
  await expectSize(page, 15);
  await expectStored(page, { fontSize: 15 });
  expect(await readFile(path.join(app.data, 'settings.yaml'), 'utf8')).toContain('font_size: 15');
  expect(await stored(page)).toEqual({ ...before, fontSize: 15 });
  await expect.poll(() => saves(made)).toBe(1);

  for (let i = 0; i < 3; i++) await page.keyboard.press('Control+PageDown');
  await expectSize(page, 12);
  await expectStored(page, { fontSize: 12 });
  expect(saves(made), 'one save for a burst').toBe(2);
  await page.keyboard.type('.');
  await received('2e');

  // only while the terminal has the keyboard
  await id(page, 'search').click();
  await page.keyboard.press('Control+PageUp');
  await quiet(page);
  await expectSize(page, 12);
  expect(saves(made)).toBe(2);
});

test('the new size is the size of every terminal', async ({ page }) => {
  await session(page);
  await connect(page, 'lab/echo');
  await visible(page, 'terminal').click();
  await page.keyboard.press('Control+PageUp');
  await expectSize(page, 15);
  await tabs(page).first().click();
  await expectSize(page, 15);
});

for (const [size, keys, deltaY] of [[32, 'Control+PageUp', -100], [8, 'Control+PageDown', 100]]) {
  test(`at ${size} the size stays and nothing is saved`, async ({ page, app }) => {
    await preset(page, app.url, { fontSize: size });
    const { received } = await session(page);
    const made = calls(page);
    await page.keyboard.press(keys);
    await wheel(page, deltaY);
    await quiet(page);
    await expectSize(page, size);
    expect(saves(made)).toBe(0);
    await page.keyboard.type('.');
    await received('2e');
  });
}

test('Ctrl+wheel changes the size and does not scroll', async ({ page }) => {
  await connect(page, 'lab/hex');
  await visible(page, 'terminal').click();
  await page.keyboard.press('Control+p'); // 4000 lines of scrollback
  await expect(rows(page)).toContainText('probe-done');

  await wheel(page, -100);
  await expectSize(page, 15);
  await quiet(page);
  await expectSize(page, 15);
  await expect(rows(page), 'still at the bottom').toContainText('probe-done');
  await expectStored(page, { fontSize: 15 });
  await wheel(page, 100);
  await expectSize(page, 14);
  await expectStored(page, { fontSize: 14 });

  // several events at once are one step, and each is consumed; all are made
  // first, as the time of an event is when it was made
  const taken = await visible(page, 'terminal').locator('.xterm-screen').evaluate((el) => Array.from({ length: 5 },
    () => new WheelEvent('wheel', { deltaY: -100, ctrlKey: true, bubbles: true, cancelable: true }))
    .map((e) => !el.dispatchEvent(e)));
  expect(taken).toEqual([true, true, true, true, true]);
  await quiet(page);
  await expectSize(page, 15);

  await wheel(page, -600, false); // without Ctrl it scrolls as before
  await expect(rows(page)).not.toContainText('probe-done');
  await expectSize(page, 15);
});

// Events of one gesture, a given time apart, and the size after each gesture.
const gesture = (page, deltas, gap = 50, deltaMode = 0) => visible(page, 'terminal').locator('.xterm-screen')
  .evaluate(async (el, [all, ms, mode]) => {
    await new Promise((r) => setTimeout(r, 300)); // a sum of before is over
    for (const deltaY of all) {
      el.dispatchEvent(new WheelEvent('wheel', { deltaY, deltaMode: mode, ctrlKey: true, bubbles: true, cancelable: true }));
      await new Promise((r) => setTimeout(r, ms));
    }
  }, [deltas, gap, deltaMode]);
const size = (page) => page.evaluate(() => window.sshdeckDebug.store.getState().boot.settings.fontSize);

test('Ctrl+wheel steps by the distance, not by the event', async ({ page }) => {
  await session(page);
  await gesture(page, Array(10).fill(-10)); // one notch of a fine wheel
  expect(await size(page)).toBeGreaterThanOrEqual(15);
  expect(await size(page)).toBeLessThanOrEqual(17);
  let px = await size(page);
  await gesture(page, [-600]); // one event is one step at most
  await expectSize(page, ++px);
  await gesture(page, [-10], 50, 1); // lines
  await expectSize(page, ++px);
  await gesture(page, [1], 50, 2); // pages
  await expectSize(page, --px);
  await gesture(page, Array(10).fill([-20, 10]).flat()); // every turn starts the sum anew
  await expectSize(page, px);
  await gesture(page, Array(8).fill(-20), 250); // and so does a pause
  await expectSize(page, px);
});

test('with the switch off the wheel does not change the size', async ({ page }) => {
  await session(page);
  await openSettings(page, 'hotkeys');
  await expect(id(page, 's-wheel-zoom')).toBeChecked();
  await id(page, 's-wheel-zoom').uncheck();
  await save(page);
  await expectStored(page, { wheelZoom: false });
  const made = calls(page);
  await wheel(page, -100);
  await quiet(page);
  await expectSize(page, 14);
  expect(saves(made)).toBe(0);
});

// The dialog, opened and saved before the delayed save of a zoom: what the
// user saved last is what stays.
test('a zoom just before a save of the dialog does not undo it', async ({ page }) => {
  await session(page);
  const shown = await visible(page, 'terminal').locator('textarea').evaluate(async (el) => {
    const q = (testid) => document.querySelector(`[data-testid="${testid}"]`);
    const frame = () => new Promise((r) => requestAnimationFrame(r));
    el.dispatchEvent(new KeyboardEvent('keydown',
      { code: 'PageUp', key: 'PageUp', keyCode: 33, ctrlKey: true, bubbles: true, cancelable: true }));
    q('btn-settings').click();
    while (!q('s-font-size')) await frame();
    const was = q('s-font-size').value;
    q('s-font-size').value = '20';
    q('s-font-size').dispatchEvent(new Event('input', { bubbles: true }));
    await frame();
    q('settings-save').click();
    return was;
  });
  expect(shown, 'the dialog shows the zoomed size').toBe('15');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await quiet(page);
  await expectSize(page, 20);
  await expectStored(page, { fontSize: 20 });
});

test('a zoom and a change of the session list both stay', async ({ page }) => {
  await session(page);
  await page.keyboard.press('Control+PageUp');
  await id(page, 'btn-sidebar-toggle').click();
  await quiet(page);
  await expectStored(page, { fontSize: 15, sidebarCollapsed: true });
  await expectSize(page, 15);
  await expect(id(page, 'sidebar')).toHaveAttribute('data-collapsed', 'true');
});

test('a rebound key works and the old one reaches the server again', async ({ page }) => {
  const { received } = await session(page);
  await openSettings(page, 'hotkeys');
  await expect(row(page, 'fontLarger')).toHaveText('Ctrl+PgUp');
  await expect(row(page, 'fontLarger')).toHaveAccessibleName('Change the hotkey for “Larger terminal font”, now Ctrl+PgUp');
  await row(page, 'fontLarger').focus();
  await page.keyboard.press('Enter'); // the keyboard starts a recording too
  await expect(row(page, 'fontLarger')).toHaveText('Press the new keys…');
  await page.keyboard.press('Control'); // a modifier alone is waited on
  await expect(row(page, 'fontLarger')).toHaveAttribute('data-recording', 'true');
  await page.keyboard.press('Alt+KeyL');
  await expect(row(page, 'fontLarger')).not.toHaveAttribute('data-recording', 'true');
  await expect(row(page, 'fontLarger')).toHaveAttribute('data-combo', 'Alt+KeyL');
  await expect(row(page, 'fontLarger')).toHaveText('Alt+L');
  await expect(id(page, 'hotkey-error')).toHaveCount(0);
  await record(page, 'copy', fkey(5)); // a function key needs no modifier
  await expect(row(page, 'copy')).toHaveAttribute('data-combo', fkey(5));
  await save(page);
  await expectStored(page, { hotkeys: { ...DEFAULTS, fontLarger: 'Alt+KeyL', copy: fkey(5) } });

  await visible(page, 'terminal').click();
  await page.keyboard.press('Alt+KeyL');
  await expectSize(page, 15);
  await keydown(page, { key: 'д', code: 'KeyL', altKey: true }); // a Cyrillic layout
  await expectSize(page, 16);
  await page.keyboard.press('Control+PageUp');
  await received(PAGE_UP);
  await expectSize(page, 16);
});

test('the recorder refuses what cannot be a hotkey', async ({ page }) => {
  await openSettings(page, 'hotkeys');
  const unchanged = async () => {
    await expect(row(page, 'fontLarger')).not.toHaveAttribute('data-recording', 'true');
    await expect(row(page, 'fontLarger')).toHaveAttribute('data-combo', 'Ctrl+PageUp');
  };
  await expect(id(page, 'hotkey-error')).toHaveCount(0);
  for (const [keys, message] of [['KeyA', 'Use Ctrl or Alt with the key. Function keys work alone.'],
    ['Control+Enter', 'This key cannot be used in a hotkey.'],
    ['Control+Shift+KeyC', 'Ctrl+Shift+C is already used for “Copy the selection”.']]) {
    await record(page, 'fontLarger', keys);
    await expect(id(page, 'hotkey-error')).toHaveText(message);
    await expect(id(page, 'hotkey-error')).toHaveAttribute('role', 'alert');
    await unchanged();
  }
  // the recorded key is consumed, and Escape only ends the recording
  await page.evaluate(() => window.addEventListener('keydown', (e) => { window.lastKey = e; }, true));
  await record(page, 'fontLarger', 'Escape');
  expect(await page.evaluate(() => window.lastKey.defaultPrevented)).toBe(true);
  await expect(id(page, 'dlg-settings')).toBeVisible();
  await unchanged();

  await row(page, 'fontLarger').click();
  await row(page, 'paste').focus(); // leaving the button cancels
  await unchanged();
  await page.keyboard.press('Escape');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
});

test('restore default settings changes the form, and Save applies it', async ({ page, app }) => {
  const own = { ...DEFAULTS, fontLarger: 'Alt+KeyL', copy: fkey(5) };
  await preset(page, app.url, { hotkeys: own, wheelZoom: false });
  const reset = async () => {
    await openSettings(page, 'hotkeys');
    await expect(row(page, 'copy')).toHaveAttribute('data-combo', fkey(5));
    await expect(id(page, 's-wheel-zoom')).not.toBeChecked();
    await settingsSection(page, 'appearance');
    await id(page, 's-font-size').fill('18');
    await settingsSection(page, 'hotkeys');
    await expect(id(page, 'hotkeys-reset')).toHaveText('Restore default settings');
    await id(page, 'hotkeys-reset').click();
    for (const [action, combo] of Object.entries(DEFAULTS)) {
      await expect(row(page, action)).toHaveAttribute('data-combo', combo);
    }
    await expect(id(page, 's-wheel-zoom')).toBeChecked();
    await settingsSection(page, 'appearance');
    await expect(id(page, 's-font-size'), 'only the section is reset').toHaveValue('18');
  };
  await reset();
  await page.keyboard.press('Escape');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  expect(await stored(page)).toMatchObject({ hotkeys: own, wheelZoom: false, fontSize: 14 });
  await reset();
  await save(page);
  await expectStored(page, { hotkeys: DEFAULTS, wheelZoom: true, fontSize: 18 });
});

test('a refusal of the hotkeys brings up their section', async ({ page }) => {
  await openSettings(page);
  await page.evaluate(() => {
    window.sshdeckDebug.api.saveSettings = () => Promise.reject({ code: 'E_INVALID', message: 'hotkeys: refused' });
  });
  await id(page, 'settings-save').click();
  await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'hotkeys');
  await expect(row(page, 'copy')).toBeFocused();
});

test('copy and paste work on their default keys with a Cyrillic layout', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const { received } = await session(page);
  // the first line, "ready"
  await visible(page, 'terminal').locator('.xterm-screen').click({ clickCount: 3, position: { x: 10, y: 5 } });
  await keydown(page, { key: 'С', code: 'KeyC', ctrlKey: true, shiftKey: true });
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain('ready');
  // Server mode has no system clipboard: answer Wails' Clipboard.Text call
  // (object 1, method 1) as a device would.
  await page.route('**/wails/runtime', (route) => {
    const body = route.request().postDataJSON();
    if (body?.object !== 1 || body?.method !== 1) return route.fallback();
    return route.fulfill({ contentType: 'application/json', body: JSON.stringify('hi') });
  });
  await keydown(page, { key: 'М', code: 'KeyV', ctrlKey: true, shiftKey: true });
  await received('6869');
});

test('copy without a selection leaves the key to the program', async ({ page, app, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await preset(page, app.url, { hotkeys: { ...DEFAULTS, copy: 'Ctrl+KeyC' } });
  const { n, received } = await session(page);
  await page.keyboard.press('Control+c');
  await received('03');
  await keydown(page, { key: 'с', code: 'KeyC', ctrlKey: true }); // a Cyrillic layout
  await received('0303');
  // with one it copies and sends nothing
  await visible(page, 'terminal').locator('.xterm-screen').click({ clickCount: 3, position: { x: 10, y: 5 } });
  await page.keyboard.press('Control+c');
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain('ready');
  // and drops the selection, so the next press interrupts
  await expect.poll(() => page.evaluate((i) => window.sshdeckDebug.terminal(i).hasSelection(), n)).toBe(false);
  await page.keyboard.press('Control+c');
  await received('030303');
});

for (const [lang, unset] of [['en', 'Not set'], ['uk', 'Не призначено']]) {
  test(`${lang}: an unbound action says so, matches no key and can be recorded`, async ({ page, app }) => {
    await preset(page, app.url, { language: lang, hotkeys: { ...DEFAULTS, copy: '', fontLarger: '' } });
    const { received } = await session(page);
    await page.keyboard.press('Control+PageUp');
    await received(PAGE_UP);
    await expectSize(page, 14);
    await openSettings(page, 'hotkeys');
    await expect(row(page, 'copy')).toHaveText(unset);
    await expect(row(page, 'fontLarger')).toHaveText(unset);
    await record(page, 'fontLarger', 'Alt+KeyL');
    await expect(row(page, 'fontLarger')).toHaveText('Alt+L');
    await save(page);
    await expectStored(page, { hotkeys: { ...DEFAULTS, copy: '', fontLarger: 'Alt+KeyL' } });
  });
}

test('a refused write does not stop the later ones', async ({ page }) => {
  await session(page);
  const refuse = (method) => page.evaluate((name) => {
    const { api } = window.sshdeckDebug;
    const real = api[name];
    api[name] = () => {
      api[name] = real;
      return Promise.reject({ code: 'E_IO', message: `refused ${name}` });
    };
  }, method);
  const refused = (method) => expect(id(page, 'toast').filter({ hasText: `refused ${method}` })).toBeVisible();
  const toggle = id(page, 'btn-sidebar-toggle');
  const zoom = async () => {
    await visible(page, 'terminal').click();
    await page.keyboard.press('Control+PageUp');
  };

  await refuse('setFontSize');
  await zoom();
  await refused('setFontSize');
  await toggle.click();
  await expectStored(page, { sidebarCollapsed: true });

  await refuse('setSidebar');
  await toggle.click();
  await refused('setSidebar');
  await zoom();
  await expectStored(page, { fontSize: 16 });

  await refuse('saveSettings');
  await openSettings(page);
  await id(page, 'settings-save').click();
  await expect(id(page, 'form-error')).toContainText('refused saveSettings');
  await page.keyboard.press('Escape');
  await zoom();
  await expectStored(page, { fontSize: 17 });
  await toggle.click();
  await expectStored(page, { sidebarCollapsed: true });
});

test('Android has no section of hotkeys', async ({ page, app }) => {
  await page.route('**/wails/runtime', async (route) => {
    if (!route.request().postData()?.includes('.Service.Boot"')) return route.fallback();
    const response = await route.fetch();
    return route.fulfill({ response, json: { ...(await response.json()), platform: 'android' } });
  });
  await load(page, app.url);
  await openSettings(page);
  await expect(id(page, 'settings-tab-connection')).toBeVisible();
  await expect(id(page, 'settings-tab-hotkeys')).toHaveCount(0);
  await expect(id(page, 'settings-panel-hotkeys')).toHaveCount(0);
  await page.keyboard.press('ArrowDown');
  await expect(id(page, 'settings-tab-appearance')).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(id(page, 'settings-tab-connection')).toBeFocused();
});
