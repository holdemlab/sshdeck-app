// Colour schemes as kitty .conf files: import and export.
import { readdir, readFile, rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, openSettings, isPhone, calls } from './fixtures.mjs';
import { COLOR_KEYS, KITTY_DEFAULTS } from '../src/schemes.js';

const dialog = (page) => id(page, 'dlg-settings');
const editor = (page) => id(page, 'dlg-scheme-editor');
const field = (page, key) => editor(page).getByTestId(`se-${key}`);
const row = (page, scheme) => page.locator(`[data-testid="scheme-row"][data-id="${scheme}"]`);
const stored = async (page) => (await page.evaluate(() => window.sshdeckDebug.api.boot('en-US'))).settings;
const values = async (page) => Object.fromEntries(
  await Promise.all(COLOR_KEYS.map(async (key) => [key, await field(page, key).inputValue()])));

const ADVENTURE = Object.fromEntries(('#1e1c44 #f8dbc0 #eebf37 #111111 #6f6a4e #1e1c44 #0087bd #050404 #bc0013 '
  + '#49b117 #e6741d #0f49c6 #665992 #6fa497 #f8dbc0 #4e7bbf #fc5e59 #9dff6e #efc11a #1896c6 #9a5952 #c8f9f3 #f5f4fb')
  .split(' ').map((value, i) => [COLOR_KEYS[i], value]));
const conf = (name) => `## name: ${name}\n\n${COLOR_KEYS.map((key) => `${key} ${ADVENTURE[key]}\n`).join('')}`;

async function openPicker(page) {
  await openSettings(page, 'appearance');
  await expect(row(page, 'adventure-time')).toHaveCount(1);
}

// The picker of the server build takes the first file of the directory.
async function offer(app, name, text) {
  for (const old of await readdir(app.pickDir)) await rm(path.join(app.pickDir, old));
  await writeFile(path.join(app.pickDir, name), text);
}

// A new scheme from Adventure Time, open in the editor.
async function draft(page, name) {
  await openPicker(page);
  await row(page, 'adventure-time').click();
  await id(page, 'scheme-edit').click();
  await field(page, 'name').fill(name);
}

test('an imported file opens the editor and is stored by a save', async ({ page, app }) => {
  await offer(app, 'picked.conf', ['## name: Picked\u0007 Night', '# a comment', 'background #101010',
    'foreground #EEE', 'cursor none', 'selection_background none', 'color1 #ff0000', 'color2 url(x)',
    'include other.conf', ''].join('\r\n'));
  await openPicker(page);
  await expect(id(page, 'scheme-import')).toHaveText('Import .conf…');
  await id(page, 'scheme-import').click();
  await expect(field(page, 'name')).toHaveValue('Picked Night');
  await expect(field(page, 'category')).toHaveValue('dark');
  await expect(id(page, 'se-copy')).toHaveCount(0);
  const colors = {
    ...KITTY_DEFAULTS, background: '#101010', foreground: '#eeeeee', cursor: '#eeeeee', cursor_text_color: '#101010',
    selection_background: '#eeeeee', selection_foreground: '#101010', color1: '#ff0000',
  };
  expect(await values(page)).toEqual(colors);
  await id(page, 'se-done').click();
  await expect(row(page, 'user-1')).toHaveAttribute('aria-selected', 'true');
  expect((await stored(page)).customSchemes).toEqual([]);
  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  expect(await stored(page)).toMatchObject({
    terminalScheme: 'user-1', customSchemes: [{ id: 'user-1', name: 'Picked Night', category: 'dark', colors }],
  });

  // without a name of its own, the file gives one; a light background
  const long = 'a-light-scheme-with-a-very-long-file-name-indeed';
  await offer(app, `${long}.conf`, 'background #ffffff\nforeground #222222\nselection_foreground none\n');
  await openPicker(page);
  await id(page, 'scheme-import').click();
  await expect(field(page, 'name')).toHaveValue(long.slice(0, 40));
  await expect(field(page, 'category')).toHaveValue('light');
  await expect(field(page, 'selection_foreground')).toHaveValue('#222222');
});

// The file picker stays out until the test answers: held gets each request.
async function holdImport(page) {
  const held = [];
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.ImportSchemeFile"')
    ? void held.push(route) : route.fallback()));
  return held;
}

// Lets the answer through and waits until the page had the time to act on it.
async function answer(page, route, reply) {
  const done = page.waitForResponse((r) => r.request() === route.request());
  await (reply ? route.fulfill(reply) : route.fallback());
  await (await done).finished();
  await page.evaluate(async () => {
    await window.sshdeckDebug.api.boot('en-US');
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  });
}

const PANEL = (page) => id(page, 'settings-panel-appearance');
const BROKEN = { status: 422, contentType: 'text/plain', body: '[E_IO] cannot read the file' };

test('while the file picker is out the settings wait, afterwards they work again', async ({ page, app }) => {
  const held = await holdImport(page);
  const made = calls(page);
  await openPicker(page);
  for (const [n, outcome] of ['a cancelled picker', 'a file', 'an error'].entries()) {
    await id(page, 'scheme-import').click();
    await expect.poll(() => held.length, outcome).toBe(n + 1);
    await expect(PANEL(page), outcome).toHaveAttribute('inert', /.*/);
    await expect(id(page, 'settings-save')).toBeDisabled();
    await expect(id(page, 'settings-save')).toHaveAttribute('aria-busy', 'true');
    // neither a pointer nor the keyboard gets through
    for (const button of ['scheme-new', 'scheme-import']) await id(page, button).click({ force: true });
    await page.keyboard.press('Enter');
    await expect(editor(page)).toHaveCount(0);
    expect(made.filter((m) => m === 'ImportSchemeFile')).toHaveLength(n + 1);
    expect(made).not.toContain('SaveSettings');

    if (outcome === 'a file') await offer(app, 'late.conf', conf('Late'));
    await answer(page, held[n], outcome === 'an error' ? BROKEN : undefined);
    if (outcome === 'a file') {
      await expect(field(page, 'name')).toHaveValue('Late');
      await id(page, 'se-cancel').click();
    }
    await expect(PANEL(page), outcome).not.toHaveAttribute('inert', /.*/);
    await expect(id(page, 'settings-save')).toBeEnabled();
    await expect(id(page, 'scheme-import')).toBeEnabled();
  }
});

test('the settings can be left while the picker is out, and the late answer is dropped', async ({ page, app }) => {
  const held = await holdImport(page);
  await offer(app, 'notes.txt', 'no colours here\n');
  for (const [n, [what, close, reply]] of [
    ['cancel, then a file without colours', () => dialog(page).getByRole('button', { name: 'Cancel', exact: true }).click()],
    ['the cross, then an error', () => dialog(page).getByRole('button', { name: 'Close', exact: true }).click(), BROKEN],
    ['Escape, then an error', () => page.keyboard.press('Escape'), BROKEN],
  ].entries()) {
    await load(page, app.url); // the phone's drawer and the toasts of the case before
    await openPicker(page);
    await id(page, 'scheme-import').click();
    await expect.poll(() => held.length, what).toBe(n + 1);
    await expect(id(page, 'settings-save'), what).toBeDisabled();
    await close();
    await expect(dialog(page), what).toHaveCount(0);
    await answer(page, held[n], reply);
    await expect(id(page, 'toast'), what).toHaveCount(0);
    await expect(editor(page)).toHaveCount(0);
    await expect(dialog(page)).toHaveCount(0);
  }
});

test('a file without colours, or no file, opens nothing', async ({ page, app }) => {
  const made = calls(page);
  await openPicker(page);
  await id(page, 'scheme-import').click(); // nothing to pick
  await expect.poll(() => made).toContain('ImportSchemeFile');
  await offer(app, 'notes.txt', 'hello world\ninclude other.conf\n');
  await id(page, 'scheme-import').click();
  await expect(id(page, 'toast')).toHaveText([/This file has no kitty colours\./]);
  await expect(editor(page)).toHaveCount(0);
});

test('an export writes the draft, and the file imports with the same colours', async ({ page, app }) => {
  await draft(page, 'Night 1');
  await expect(id(page, 'se-export')).toHaveText('Export .conf…');
  const made = calls(page);
  await field(page, 'color3').fill('#12');
  await id(page, 'se-export').click();
  await field(page, 'color3').fill(ADVENTURE.color3);
  expect(made).not.toContain('ExportScheme');
  await id(page, 'se-export').click();
  await expect(id(page, 'toast').filter({ hasText: 'Saved as Night_1.conf' })).toBeVisible();
  expect(made.filter((m) => m === 'ExportScheme')).toHaveLength(1);
  expect(await readdir(app.saveDir)).toEqual(['Night_1.conf']);
  const text = await readFile(path.join(app.saveDir, 'Night_1.conf'), 'utf8');
  expect(text).toBe(conf('Night 1'));

  await offer(app, 'back.conf', text);
  await load(page, app.url);
  await openPicker(page);
  await id(page, 'scheme-import').click();
  await expect(field(page, 'name')).toHaveValue('Night 1');
  expect(await values(page)).toEqual(ADVENTURE);
});

// Android has no save dialog for Go: Java gets a one-time path instead.
test.describe('saving as on Android', () => {
  test.use({ save: 'offer' });

  test('the export is handed to Java', async ({ page, app }, info) => {
    test.skip(!isPhone(info), 'the phone layout');
    await page.addInitScript(() => {
      window.offered = [];
      window.sshdeckAndroid = { saveDocument: (name, fetch) => window.offered.push({ name, fetch }) };
    });
    await load(page, app.url);
    const outcome = (detail) => page.evaluate((d) => window.dispatchEvent(new CustomEvent('sshdeck:saved', { detail: d })), detail);
    const offered = () => page.evaluate(() => window.offered);
    await draft(page, 'Night 1');

    await id(page, 'se-export').click();
    await expect.poll(async () => (await offered()).length).toBe(1);
    await outcome({ ok: false, canceled: true }); // the user left the save screen
    await expect(id(page, 'toast')).toHaveCount(0);

    await id(page, 'se-export').click();
    await expect.poll(async () => (await offered()).length).toBe(2);
    const { name, fetch } = (await offered())[1];
    expect(name).toBe('Night_1.conf');
    expect(fetch).toMatch(/^\/backup\/[0-9a-f]{32}$/);
    expect(await (await page.request.get(app.url + fetch)).text()).toBe(conf('Night 1'));
    await expect(id(page, 'toast')).toHaveCount(0);
    await outcome({ ok: true, canceled: false });
    await expect(id(page, 'toast').filter({ hasText: 'Saved as Night_1.conf' })).toBeVisible();
  });
});
