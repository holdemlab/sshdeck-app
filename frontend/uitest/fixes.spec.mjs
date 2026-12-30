// Regressions of the settings sections and the fonts: a font that is
// slow to arrive, a short window, and the focus of a clicked tab.
import { copyFile, readdir } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, row, tabs, visible, load, connect, confirm, openSettings, settingsSection, expectConnected,
  isPhone } from './fixtures.mjs';

const SECTIONS = ['general', 'appearance', 'hotkeys', 'connection', 'security', 'hosts', 'about'];
const FONT = '"JetBrains Mono", "Fira Code", "DejaVu Sans Mono", "Noto Sans Mono", "Roboto Mono", monospace';
const stack = (name) => `"sshdeck ${name}", ${FONT}`;

test.beforeEach(({}, info) => {
  test.skip(isPhone(info), 'the same code on both layouts');
});

const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const family = (page) => visible(page, 'terminal').locator('.xterm-rows')
  .evaluate((el) => getComputedStyle(el).fontFamily);

// Font requests that match are held until the test ends them. The 3 s limit of
// a load (FONT_LOAD_MS) is switched off, so that a slow machine changes nothing.
async function holdFonts(page, url, pattern = '**/fonts/**') {
  await page.addInitScript(() => {
    const real = window.setTimeout.bind(window);
    window.setTimeout = (fn, ms, ...args) => (ms === 3000 ? 0 : real(fn, ms, ...args));
  });
  await load(page, url);
  const held = [];
  await page.route(pattern, (route) => { held.push(route); });
  return held;
}

async function release(page, held, end = 'continue') {
  for (const route of held) await route[end]();
}

async function choose(page, name) {
  await openSettings(page, 'appearance');
  await id(page, 's-font').selectOption(name);
  await id(page, 'settings-save').click();
}

const cancel = async (page) => {
  await id(page, 'dlg-settings').getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
};

// A font that arrives late must not disturb what was opened meanwhile.
test('a session opened while an imported font is on its way keeps its tab', async ({ page, app }) => {
  const passphrase = 'correct horse battery';
  await api(page, 'saveSession', { oldId: '', folder: '', name: 'from-backup', host: 'backup.example' });
  await api(page, 'saveSettings', { ...(await stored(page)), fontFamily: 'Fira Code' }, 'en-US');
  await api(page, 'exportBackup', passphrase, false);
  await api(page, 'saveSettings', { ...(await stored(page)), fontFamily: '' }, 'en-US');
  await api(page, 'deleteSession', 'from-backup');
  const [name] = await readdir(app.saveDir);
  await copyFile(path.join(app.saveDir, name), path.join(app.pickDir, name));

  const held = await holdFonts(page, app.url);
  await openSettings(page, 'security');
  await id(page, 's-import').click();
  await id(page, 'backup-pass').fill(passphrase);
  await id(page, 'backup-unlock').click();
  await id(page, 'backup-mode-replace').check();
  await id(page, 'backup-import').click();
  await confirm(page);
  await expect(id(page, 'backup-result')).toBeVisible();
  await id(page, 'dlg-backup').getByRole('button', { name: 'Close', exact: true }).first().click();
  await expect.poll(() => held.length).toBe(2);
  // the imported tree does not wait for the font
  await expect(row(page, 'from-backup')).toHaveCount(1);

  const n = await connect(page);
  await release(page, held);
  await expect.poll(() => family(page)).toBe(stack('Fira Code'));
  await expect(tabs(page)).toHaveCount(1);
  expect(await expectConnected(page)).toBe(n);
});

// A reopened dialog must not show what an unfinished save has not stored.
test('settings reopened while a font loads show what was saved', async ({ page, app }) => {
  const held = await holdFonts(page, app.url);
  await openSettings(page, 'appearance');
  await id(page, 's-font').selectOption('Fira Code');
  await id(page, 's-font-size').fill('20');
  await id(page, 'settings-save').click();
  await expect.poll(() => held.length).toBe(2);
  await cancel(page);

  await openSettings(page, 'appearance');
  await expect(id(page, 's-font')).toHaveValue('Fira Code');
  await expect(id(page, 's-font-size')).toHaveValue('20');
  await settingsSection(page, 'general');
  await id(page, 's-scrollback').fill('4000');
  await id(page, 'settings-save').click();
  await expect.poll(() => stored(page)).toMatchObject({ fontFamily: 'Fira Code', fontSize: 20, scrollback: 4000 });
  await release(page, held);
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
});

// A busy save locks the fields it is saving.
test('nothing can be typed into the panels while a save is busy', async ({ page, app }) => {
  const held = await holdFonts(page, app.url);
  const inert = (name) => id(page, `settings-panel-${name}`).evaluate((el) => el.closest('[inert]') !== null);
  await choose(page, 'Fira Code');
  await expect.poll(() => held.length).toBe(2);
  for (const name of SECTIONS) expect(await inert(name), `${name} is inert`).toBe(true);
  expect(await id(page, 's-font-size').evaluate((el) => {
    el.focus();
    return document.activeElement === el;
  }), 'a field takes the focus').toBe(false);
  // the menu and the ways out stay usable
  await settingsSection(page, 'connection');
  await expect(id(page, 'settings-tab-connection')).toHaveAttribute('aria-selected', 'true');
  for (const name of ['Cancel', 'Close']) {
    const button = id(page, 'dlg-settings').getByRole('button', { name, exact: true });
    await expect(button).toBeEnabled();
    expect(await button.evaluate((el) => el.closest('[inert]')), name).toBeNull();
  }
  await release(page, held);
  await expect(id(page, 'dlg-settings')).toHaveCount(0);

  // after a refused save the panels are usable and the field gets the focus
  await openSettings(page, 'connection');
  await id(page, 's-keepalive').fill('99999');
  await settingsSection(page, 'general');
  await id(page, 'settings-save').click();
  await expect(id(page, 's-keepalive')).toBeFocused();
  for (const name of SECTIONS) expect(await inert(name), `${name} after a failed save`).toBe(false);
});

// The guards of an older save: it ends after a newer one and another dialog.
test('a save overtaken by a newer one changes nothing when its font arrives', async ({ page, app }) => {
  const held = await holdFonts(page, app.url, '**/fonts/FiraCode*');
  await connect(page);
  await choose(page, 'Fira Code');
  await expect.poll(() => held.length).toBe(2);
  await cancel(page);
  await choose(page, 'IBM Plex Mono');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await expect.poll(() => family(page)).toBe(stack('IBM Plex Mono'));
  await openSettings(page, 'appearance');

  await release(page, held, 'abort'); // a failure that nobody is to hear of
  // these loads end after those of the older save, which then has run
  await page.evaluate(async () => {
    await Promise.allSettled([400, 700].map((w) => document.fonts.load(`${w} 16px "sshdeck Fira Code"`)));
    await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
  });
  await expect(id(page, 'dlg-settings')).toBeVisible();
  await expect(id(page, 's-font')).toHaveValue('IBM Plex Mono');
  await expect(id(page, 'toast')).toHaveCount(0);
  expect(await family(page)).toBe(stack('IBM Plex Mono'));
});

// A short window must not cut a section off.
test('in a short window every section can be reached and stays visible', async ({ page }) => {
  await page.setViewportSize({ width: 850, height: 210 });
  await expect(id(page, 'app')).not.toHaveAttribute('data-layout', 'phone');
  await openSettings(page);
  for (const name of [...SECTIONS, 'general']) {
    await settingsSection(page, name);
    const panel = id(page, `settings-panel-${name}`);
    await expect(id(page, `settings-tab-${name}`)).toBeInViewport();
    await expect(panel, `the panel of ${name} is on screen`).toBeInViewport();
    expect(await panel.evaluate((el) => el.clientHeight), name).toBeGreaterThan(0);
  }
});

// Not every web view focuses a button on a click, as Chrome does; a click made
// by script does not either.
test('a clicked tab takes the focus', async ({ page }) => {
  await openSettings(page);
  for (const name of [...SECTIONS].reverse()) {
    await id(page, `settings-tab-${name}`).evaluate((el) => el.click());
    await expect(id(page, `settings-tab-${name}`)).toBeFocused();
  }
});

// The field that had the focus turns inert with the busy save. The focus
// goes back to the dialog, or Escape is no longer heard. The save itself is
// held, so that nothing else redraws the page meanwhile.
test('escape still closes the settings after Enter in a field starts a slow save', async ({ page }) => {
  await openSettings(page, 'appearance');
  const held = [];
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.SaveSettings"')
    ? void held.push(route) : route.fallback()));
  await id(page, 's-font-size').press('Enter');
  await expect.poll(() => held.length).toBe(1);
  await expect.poll(() => id(page, 'dlg-settings').evaluate((el) => el.contains(document.activeElement)
    && !document.activeElement.closest('[inert]')), 'the focus is in the dialog').toBe(true);
  await page.keyboard.press('Escape');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await release(page, held);
});
