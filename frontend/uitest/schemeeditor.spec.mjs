// The user's own colour schemes: create, copy, edit and delete them.
import { test, expect, id, load, connect, openSettings, settingsSection, confirm, expectFieldError, isPhone }
  from './fixtures.mjs';
import { COLOR_KEYS, ANSI_NAMES, KITTY_DEFAULTS } from '../src/schemes.js';

const app = (page) => id(page, 'app');
const dialog = (page) => id(page, 'dlg-settings');
const editor = (page) => id(page, 'dlg-scheme-editor');
const field = (page, key) => editor(page).getByTestId(`se-${key}`);
const shown = (page) => editor(page).getByTestId('scheme-preview');
const preview = (page) => dialog(page).locator('[data-testid="settings-panel-appearance"] [data-testid="scheme-preview"]');
const row = (page, scheme) => page.locator(`[data-testid="scheme-row"][data-id="${scheme}"]`);
const own = (page) => page.locator('[data-testid="scheme-row"][data-source="user"]');
const custom = (page) => id(page, 'scheme-filter-custom');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const background = (page, n) => page.evaluate((i) => window.sshdeckDebug.terminal(i)?.options.theme.background, n);
const rgb = (hex) => `rgb(${[1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(', ')})`;
const backgrounds = (locator) => locator.locator('.scheme-dots > span')
  .evaluateAll((els) => els.map((el) => el.style.backgroundColor));

const toColors = (list) => Object.fromEntries(COLOR_KEYS.map((key, i) => [key, list.split(' ')[i]]));
const ADVENTURE = toColors('#1e1c44 #f8dbc0 #eebf37 #111111 #6f6a4e #1e1c44 #0087bd #050404 #bc0013 #49b117 #e6741d '
  + '#0f49c6 #665992 #6fa497 #f8dbc0 #4e7bbf #fc5e59 #9dff6e #efc11a #1896c6 #9a5952 #c8f9f3 #f5f4fb');
const scheme = (n, name, colors = KITTY_DEFAULTS) => ({ id: `user-${n}`, name, category: 'dark', colors });

// Saves settings behind the page's back and loads it again.
async function preset(page, url, changes) {
  await api(page, 'saveSettings', { ...(await stored(page)), ...changes }, 'en-US');
  await load(page, url);
}

async function openPicker(page) {
  await openSettings(page, 'appearance');
  await expect(row(page, 'adventure-time')).toHaveCount(1);
}

async function done(page) {
  await id(page, 'se-done').click();
  await expect(editor(page)).toHaveCount(0);
}

test('a copy is edited with a live preview and stored only by a save', async ({ page }) => {
  const n = await connect(page);
  await openPicker(page);
  await id(page, 's-font-size').fill('20');
  await row(page, 'adventure-time').click();
  await expect(id(page, 'scheme-edit')).toHaveText('Edit a copy');
  await expect(id(page, 'scheme-new')).toHaveText('New scheme');
  for (const button of ['scheme-edit', 'scheme-new']) {
    await expect(id(page, button)).toHaveAttribute('type', 'button');
    await expect(id(page, button).locator('svg.icon')).toHaveCount(1);
  }
  await expect(id(page, 'scheme-delete')).toHaveCount(0);

  await id(page, 'scheme-edit').click();
  await expect(editor(page)).toContainText('Colour scheme');
  await expect(field(page, 'name')).toHaveValue('Adventure Time (copy)');
  await expect(field(page, 'category')).toHaveValue('dark');
  await expect(id(page, 'se-copy')).toHaveCount(0);
  for (const heading of ['Main colours', 'ANSI palette', 'Normal', 'Bright']) {
    await expect(editor(page).getByText(heading, { exact: true })).toBeVisible();
  }
  for (const [key, value] of Object.entries(ADVENTURE)) {
    await expect(field(page, key), key).toHaveValue(value);
    await expect(field(page, key)).toHaveAttribute('maxlength', '7');
    await expect(field(page, `${key}-pick`)).toHaveValue(value);
    await expect(field(page, `${key}-pick`)).toHaveAttribute('type', 'color');
  }
  const main = ['Background', 'Text', 'Cursor', 'Text under the cursor', 'Selection background', 'Selected text',
    'URL colour'];
  const labels = [...main, ...Array.from({ length: 16 }, (_, i) => `color${i} ${ANSI_NAMES[i % 8]}`)];
  for (const [i, key] of COLOR_KEYS.entries()) {
    await expect(field(page, key)).toHaveAccessibleName(labels[i]);
    await expect(field(page, `${key}-pick`)).toHaveAccessibleName(`Choose the colour: ${labels[i]}`);
  }

  // the preview follows the draft, typed or picked, in the font of the form
  await expect(shown(page)).toHaveCSS('background-color', rgb('#1e1c44'));
  await expect(shown(page).getByTestId('scheme-sample')).toHaveCSS('font-size', '20px');
  await field(page, 'background').fill('#101010');
  await expect(shown(page)).toHaveCSS('background-color', rgb('#101010'));
  await expect(field(page, 'background-pick')).toHaveValue('#101010');
  await field(page, 'color1-pick').fill('#00ff00');
  await expect(field(page, 'color1')).toHaveValue('#00ff00');
  await expect(shown(page).getByTestId('scheme-sample').getByText('error:', { exact: true }))
    .toHaveCSS('color', rgb('#00ff00'));
  await field(page, 'foreground').fill('#ABCDEF');
  await expect(shown(page)).toHaveCSS('color', rgb('#abcdef'));
  await done(page);

  await expect(dialog(page)).toBeVisible();
  await expect(row(page, 'user-1')).toHaveText('Adventure Time (copy)');
  await expect(row(page, 'user-1')).toHaveAttribute('data-source', 'user');
  await expect(row(page, 'user-1')).toHaveAttribute('aria-selected', 'true');
  await expect(custom(page)).toHaveAttribute('data-count', '1');
  await expect(id(page, 'scheme-filter-all')).toHaveAttribute('data-count', '503');
  expect(await backgrounds(row(page, 'adventure-time'))).toEqual(['#1e1c44', '#bc0013', '#49b117', '#0f49c6'].map(rgb));
  await expect(preview(page)).toHaveAttribute('data-id', 'user-1');
  await expect(preview(page)).toHaveCSS('background-color', rgb('#101010'));
  await expect(preview(page).getByTestId('scheme-preview-meta')).toHaveText('Dark · custom');
  await expect(id(page, 'scheme-edit')).toHaveText('Edit');
  await expect(id(page, 'scheme-delete')).toHaveText('Delete');
  expect((await stored(page)).customSchemes).toEqual([]);

  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  expect(await stored(page)).toMatchObject({
    terminalScheme: 'user-1', recentSchemes: ['user-1'],
    customSchemes: [scheme(1, 'Adventure Time (copy)',
      { ...ADVENTURE, background: '#101010', foreground: '#abcdef', color1: '#00ff00' })],
  });
  await expect.poll(() => background(page, n)).toBe('#101010');
  await page.reload();
  await expect(app(page)).toHaveAttribute('data-scheme', 'user-1');
  await expect.poll(() => background(page, n)).toBe('#101010');
});

test('leaving the editor or the settings drops the draft', async ({ page }) => {
  await openPicker(page);
  for (const [what, close] of [
    ['cancel', () => id(page, 'se-cancel').click()],
    ['cross', () => editor(page).getByRole('button', { name: 'Close', exact: true }).click()],
    ['Escape', () => page.keyboard.press('Escape')],
  ]) {
    await id(page, 'scheme-new').click();
    await expect(field(page, 'name'), what).toHaveValue('New scheme');
    await expect(field(page, 'category')).toHaveValue('dark');
    await expect(field(page, 'background')).toHaveValue('#000000');
    await expect(field(page, 'foreground')).toHaveValue('#dddddd');
    await field(page, 'background').fill('#222222');
    await field(page, 'name').focus();
    await close();
    await expect(editor(page), what).toHaveCount(0);
    await expect(dialog(page), what).toBeVisible();
    await expect(custom(page)).toHaveAttribute('data-count', '0');
    await expect(row(page, 'auto')).toHaveAttribute('aria-selected', 'true');
  }

  await id(page, 'scheme-new').click();
  await field(page, 'category').selectOption('light');
  await done(page);
  await expect(preview(page).getByTestId('scheme-preview-meta')).toHaveText('Light · custom');
  await dialog(page).getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(dialog(page)).toHaveCount(0);
  expect(await stored(page)).toMatchObject({ terminalScheme: 'auto', customSchemes: [] });
});

test('a held Escape closes one window only', async ({ page }) => {
  await openPicker(page);
  await id(page, 'scheme-new').click();
  await field(page, 'name').focus();
  await page.evaluate(() => {
    window.repeats = [];
    window.addEventListener('keydown', (e) => window.repeats.push(e.repeat), true);
  });
  await page.keyboard.down('Escape');
  await expect(editor(page)).toHaveCount(0);
  // the key is still down: these are its repeats
  await page.keyboard.down('Escape');
  await page.keyboard.down('Escape');
  expect(await page.evaluate(() => window.repeats)).toEqual([false, true, true]);
  await expect(dialog(page)).toBeVisible();
  await page.keyboard.up('Escape');
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
});

test('a custom scheme is renamed, saved as a copy and deleted', async ({ page, app: server }) => {
  await preset(page, server.url, {
    customSchemes: [scheme(1, 'My Night')], terminalScheme: 'user-1', recentSchemes: ['user-1', 'dracula'],
  });
  await openPicker(page);
  await expect(id(page, 'scheme-edit')).toHaveText('Edit');
  await id(page, 'scheme-edit').click();
  await expect(field(page, 'name')).toHaveValue('My Night');
  await expect(id(page, 'se-copy')).toHaveText('Save as a copy');
  await field(page, 'name').fill('  Renamed  ');
  await done(page);
  await expect(own(page)).toHaveText(['Renamed']);
  await expect(own(page)).toHaveAttribute('data-id', 'user-1');

  await id(page, 'scheme-edit').click();
  await field(page, 'background').fill('#333333');
  await id(page, 'se-copy').click();
  await expect(editor(page)).toHaveCount(0);
  await expect(own(page)).toHaveText(['Renamed', 'Renamed (copy)']);
  await expect(row(page, 'user-2')).toHaveAttribute('aria-selected', 'true');
  expect((await backgrounds(row(page, 'user-2')))[0]).toBe(rgb('#333333'));
  expect((await backgrounds(row(page, 'user-1')))[0]).toBe(rgb('#000000'));

  await id(page, 'scheme-delete').click();
  await expect(id(page, 'dlg-confirm')).toContainText('Delete the scheme?');
  await expect(id(page, 'dlg-confirm'))
    .toContainText('The scheme “Renamed (copy)” will be removed when you save the settings.');
  await id(page, 'confirm-cancel').click();
  await expect(own(page)).toHaveCount(2);
  await id(page, 'scheme-delete').click();
  await confirm(page);
  await expect(own(page)).toHaveText(['Renamed']);
  await expect(row(page, 'auto')).toHaveAttribute('aria-selected', 'true');
  await expect(id(page, 'scheme-delete')).toHaveCount(0);

  await row(page, 'user-1').click();
  await id(page, 'scheme-delete').click();
  await confirm(page);
  await expect(own(page)).toHaveCount(0);
  await expect(row(page, 'auto')).toHaveAttribute('aria-selected', 'true');
  expect((await stored(page)).customSchemes, 'nothing before the save').toHaveLength(1);
  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  expect(await stored(page)).toMatchObject({ terminalScheme: 'auto', customSchemes: [], recentSchemes: ['dracula'] });
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
});

test('a bad colour or name keeps the editor open', async ({ page }) => {
  await openPicker(page);
  await id(page, 'scheme-new').click();
  for (const value of ['#12', '#abc', 'red']) {
    await field(page, 'background').fill(value);
    await expect(field(page, 'background'), value).toHaveAttribute('aria-invalid', 'true');
    await expectFieldError(page, 'se-background', 'look.badColour');
    await expect(shown(page)).toHaveCSS('background-color', rgb('#000000'));
  }
  await id(page, 'se-done').click();
  await expect(editor(page)).toBeVisible();
  await field(page, 'background').fill('#123456');
  await expect(field(page, 'background')).not.toHaveAttribute('aria-invalid', 'true');

  await field(page, 'name').evaluate((el) => el.removeAttribute('maxlength'));
  for (const value of ['   ', 'a\u0007b', 'n'.repeat(41)]) {
    await field(page, 'name').fill(value);
    await field(page, 'background').focus();
    await id(page, 'se-done').click();
    await expect(field(page, 'name'), JSON.stringify(value)).toHaveAttribute('aria-invalid', 'true');
    await expectFieldError(page, 'se-name', 'look.badName');
    await expect(field(page, 'name')).toBeFocused();
  }
  await field(page, 'name').fill('n'.repeat(40));
  await done(page);
  await expect(own(page)).toHaveText(['n'.repeat(40)]);
});

test('no more than 64 schemes are kept', async ({ page, app: server }) => {
  await preset(page, server.url, {
    customSchemes: Array.from({ length: 64 }, (_, i) => scheme(i + 1, `s${i + 1}`)),
  });
  await openPicker(page);
  for (const button of ['scheme-new', 'scheme-edit']) {
    await id(page, button).click();
    await expect(id(page, 'toast').filter({ hasText: 'No more than 64 can be kept.' }).first()).toBeVisible();
    await expect(editor(page)).toHaveCount(0);
  }
  await row(page, 'user-64').click();
  await id(page, 'scheme-edit').click();
  await expect(field(page, 'name')).toHaveValue('s64');
});

test('a name with markup is only text', async ({ page }) => {
  const name = '<img src=x onerror="window.pwned=1">';
  await openPicker(page);
  await id(page, 'scheme-new').click();
  await field(page, 'name').fill(name);
  await expect(shown(page).getByTestId('scheme-preview-name')).toHaveText(name);
  await done(page);
  await expect(row(page, 'user-1')).toHaveText(name);
  await expect(preview(page).getByTestId('scheme-preview-name')).toHaveText(name);
  await id(page, 'scheme-edit').click();
  await expect(field(page, 'name')).toHaveValue(name);
  await id(page, 'se-cancel').click();
  await id(page, 'scheme-delete').click();
  await expect(id(page, 'dlg-confirm')).toContainText(name);
  await expect(page.locator('.modal img')).toHaveCount(0);
  expect(await page.evaluate(() => window.pwned)).toBeUndefined();
});

test('on a phone the editor is one column', async ({ page }, info) => {
  test.skip(!isPhone(info), 'phone layout');
  await openPicker(page);
  await id(page, 'scheme-new').click();
  await editor(page).evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));
  const left = new Set();
  for (const key of COLOR_KEYS) {
    left.add(Math.round((await field(page, key).boundingBox()).x));
    const pick = await field(page, `${key}-pick`).boundingBox();
    expect(Math.min(pick.width, pick.height), key).toBeGreaterThanOrEqual(43.5);
  }
  expect(left.size).toBe(1);
  expect(await editor(page).locator('.modal-body').evaluate((el) => el.scrollWidth - el.clientWidth))
    .toBeLessThanOrEqual(0);
});
