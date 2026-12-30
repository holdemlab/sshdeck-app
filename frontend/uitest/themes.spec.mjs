// The user's own themes of the interface: the editor, what "Save" stores and
// what the page draws with them.
import { test, expect, id, load, connect, openSettings, settingsSection, rowAction, row, activeTab,
  askThenConfirm, isPhone } from './fixtures.mjs';
import { palettes } from '../src/theme.js';

const { latte, frappe, mocha } = palettes;
const TOKENS = ['bgPrimary', 'bgSecondary', 'surface', 'textPrimary', 'textMuted', 'accent', 'border',
  'success', 'warning', 'error'];
const COLOURS = ['base', 'mantle', 'surface0', 'text', 'subtext0', 'mauve', 'surface1', 'green', 'yellow', 'red'];
const tokensOf = (p) => Object.fromEntries(TOKENS.map((t, i) => [t, p[COLOURS[i]]]));
const own = (n, name, base, changes = {}) => ({
  id: `user-${n}`, name, base, tokens: { ...tokensOf(palettes[base]), ...changes },
});

const editor = (page) => id(page, 'dlg-theme-editor');
const app = (page) => id(page, 'app');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const cssVar = (locator, name) => locator.evaluate((el, n) => getComputedStyle(el).getPropertyValue(n).trim(), name);
const rootVar = (page, name) => cssVar(page.locator('html'), name);
const rgb = (hex) => `rgb(${hex.match(/[0-9a-f]{2}/gi).map((h) => parseInt(h, 16)).join(', ')})`;
const options = (page) => id(page, 's-theme').locator('option')
  .evaluateAll((all) => all.map((o) => [o.value, o.textContent.trim()]));

// Saves themes behind the page's back and loads it again.
async function preset(page, url, theme, customThemes) {
  await api(page, 'saveSettings', { ...(await stored(page)), theme, customThemes }, 'en-US');
  await load(page, url);
}

async function save(page) {
  await id(page, 'settings-save').click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
}

async function customize(page) {
  await id(page, 'theme-customize').click();
  await expect(editor(page)).toBeVisible();
}

async function done(page) {
  await id(page, 'te-done').click();
  await expect(editor(page)).toHaveCount(0);
}

test('a copy of a flavour is edited in its own colours and stored only by Save', async ({ page }) => {
  const n = await connect(page);
  const terminal = () => page.evaluate((i) => window.sshdeckDebug.terminal(i).options.theme.background, n);
  const background = await terminal();
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');

  await openSettings(page, 'appearance');
  await id(page, 's-theme').selectOption('latte');
  await expect(id(page, 'theme-customize')).toHaveAccessibleName('Customise the theme');
  await expect(id(page, 'theme-customize').locator('svg.icon')).toHaveCount(1);
  await expect(id(page, 'theme-delete')).toHaveCount(0);
  await customize(page);

  await expect(editor(page)).toHaveAccessibleName('App theme');
  await expect(editor(page).getByText('Based on Latte', { exact: true })).toBeVisible();
  await expect(id(page, 'te-name')).toHaveValue('Latte (copy)');
  await expect(id(page, 'te-reset')).toHaveText('Reset to Latte');
  await expect(id(page, 'te-copy')).toHaveCount(0);
  const labels = ['Window background', 'Sidebar and tab background', 'Fields and cards', 'Text', 'Secondary text',
    'Accent', 'Borders and dividers', 'Success', 'Warning', 'Error'];
  for (const [i, token] of TOKENS.entries()) {
    await expect(id(page, `te-${token}`)).toHaveValue(latte[COLOURS[i]]);
    await expect(id(page, `te-${token}`)).toHaveAccessibleName(labels[i]);
    await expect(id(page, `te-${token}`)).toHaveAttribute('maxlength', '7');
    await expect(id(page, `te-${token}-pick`)).toHaveValue(latte[COLOURS[i]]);
    await expect(id(page, `te-${token}-pick`)).toHaveAccessibleName(`Choose the colour: ${labels[i]}`);
  }
  expect(await cssVar(editor(page), '--base')).toBe(latte.base);

  await id(page, 'te-accent').fill('#FF0000');
  await expect(id(page, 'te-done')).toHaveCSS('background-color', 'rgb(255, 0, 0)');
  await expect(id(page, 'te-accent-pick')).toHaveValue('#ff0000');
  await id(page, 'te-success-pick').fill('#00ff00');
  await expect(id(page, 'te-success')).toHaveValue('#00ff00');
  expect(await cssVar(editor(page), '--green')).toBe('#00ff00');
  // nothing outside the editor changes
  expect(await rootVar(page, '--mauve')).toBe(mocha.mauve);
  expect(await cssVar(id(page, 'dlg-settings'), '--mauve')).toBe(mocha.mauve);

  await done(page);
  await expect(id(page, 's-theme')).toHaveValue('user-1');
  await expect(id(page, 'theme-delete')).toBeVisible();
  await expect(id(page, 'theme-note').locator('strong')).toHaveText('Latte (copy)');
  expect(await rootVar(page, '--mauve')).toBe(mocha.mauve);
  expect((await stored(page)).customThemes).toEqual([]);

  await save(page);
  const made = own(1, 'Latte (copy)', 'latte', { accent: '#ff0000', success: '#00ff00' });
  expect((await stored(page)).customThemes).toEqual([made]);
  expect((await stored(page)).theme).toBe('user-1');
  await expect.poll(() => rootVar(page, '--mauve')).toBe('#ff0000');
  expect(await rootVar(page, '--base')).toBe(latte.base);
  await expect(app(page)).toHaveAttribute('data-theme', 'user-1');
  // the terminal has a scheme of its own
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
  expect(await terminal()).toBe(background);

  await page.reload();
  await expect(app(page)).toHaveAttribute('data-theme', 'user-1');
  await expect.poll(() => rootVar(page, '--mauve')).toBe('#ff0000');
});

test('light or dark follows the window background of a theme, not its base', async ({ page, app: server }) => {
  const sent = [];
  page.on('request', (request) => {
    if (!request.url().endsWith('/wails/runtime')) return;
    const call = request.postDataJSON()?.args;
    if (call?.methodName?.endsWith('.Service.SetStatusBar')) sent.push(call.args[0]);
  });
  await preset(page, server.url, 'auto', [own(1, 'Day', 'mocha', { bgPrimary: '#ffffff' }),
    own(2, 'Night', 'latte', { bgPrimary: '#000000' })]);
  for (const [theme, light] of [['user-1', true], ['user-2', false]]) {
    await openSettings(page, 'appearance');
    await id(page, 's-theme').selectOption(theme);
    await save(page);
    await expect(app(page)).toHaveAttribute('data-theme', theme);
    await expect.poll(() => sent.at(-1), theme).toBe(light);
    expect(await page.locator('html').evaluate((el) => el.style.colorScheme)).toBe(light ? 'light' : 'dark');
  }
});

test('the colour marks of sessions and tabs come from the own theme', async ({ page, app: server }) => {
  await rowAction(page, row(page, 'lab/echo'), 'act-edit');
  await id(page, 'f-color').selectOption('mauve');
  await id(page, 'form-save').click();
  await expect(id(page, 'dlg-session')).toHaveCount(0);
  await preset(page, server.url, 'user-1', [own(1, 'Mine', 'mocha', { accent: '#ff0000' })]);

  await connect(page);
  const mark = (locator) => locator.evaluate((el) => el.style.getPropertyValue('--mark'));
  await expect.poll(() => mark(activeTab(page))).toBe('#ff0000');
  await expect.poll(() => mark(row(page, 'lab/echo'))).toBe('#ff0000');
  await rowAction(page, row(page, 'lab/echo'), 'act-edit');
  await expect(id(page, 'dlg-session').locator('.swatch')).toHaveCSS('background-color', 'rgb(255, 0, 0)');
});

test('editing a theme: rename, reset, and cancel of the settings drops it all', async ({ page, app: server }) => {
  const mine = own(1, 'Mine', 'latte', { accent: '#ff0000' });
  await preset(page, server.url, 'user-1', [mine]);
  await openSettings(page, 'appearance');
  expect(await options(page)).toEqual([['auto', 'Automatic'], ['latte', 'Latte (Light)'], ['frappe', 'Frappé (Dark)'],
    ['macchiato', 'Macchiato (Dark)'], ['mocha', 'Mocha (Dark)'], ['user-1', 'Mine']]);
  await customize(page);
  await expect(id(page, 'te-name')).toHaveValue('Mine');
  await expect(id(page, 'te-accent')).toHaveValue('#ff0000');
  await expect(id(page, 'te-copy')).toHaveText('Save as a copy');

  await id(page, 'te-bgPrimary').fill('#101010');
  expect(await cssVar(editor(page), '--base')).toBe('#101010');
  await id(page, 'te-reset').click();
  for (const [token, value] of Object.entries(tokensOf(latte))) await expect(id(page, `te-${token}`)).toHaveValue(value);
  expect(await cssVar(editor(page), '--base')).toBe(latte.base);
  expect(await cssVar(editor(page), '--mauve')).toBe(latte.mauve);

  await id(page, 'te-name').fill('  Renamed ');
  await done(page);
  // the same theme, replaced
  expect((await options(page)).slice(5)).toEqual([['user-1', 'Renamed']]);
  await expect(id(page, 's-theme')).toHaveValue('user-1');

  await id(page, 'dlg-settings').getByRole('button', { name: 'Cancel' }).click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  expect((await stored(page)).customThemes).toEqual([mine]);
  expect(await rootVar(page, '--mauve')).toBe('#ff0000');
});

test('a theme is saved as a copy, and deleting it selects its base', async ({ page, app: server }) => {
  const mine = own(1, 'Mine', 'frappe', { accent: '#ff0000' });
  await preset(page, server.url, 'user-1', [mine]);
  await openSettings(page, 'appearance');
  await customize(page);
  await id(page, 'te-accent').fill('#00ff00');
  await id(page, 'te-copy').click();
  await expect(editor(page)).toHaveCount(0);
  await expect(id(page, 's-theme')).toHaveValue('user-2');
  expect((await options(page)).slice(5)).toEqual([['user-1', 'Mine'], ['user-2', 'Mine (copy)']]);
  await save(page);
  expect((await stored(page)).customThemes).toEqual([mine,
    { ...mine, id: 'user-2', name: 'Mine (copy)', tokens: { ...mine.tokens, accent: '#00ff00' } }]);
  await expect.poll(() => rootVar(page, '--mauve')).toBe('#00ff00');

  await openSettings(page, 'appearance');
  await id(page, 'theme-delete').click();
  await expect(id(page, 'dlg-confirm')).toContainText('Delete the theme?');
  await expect(id(page, 'dlg-confirm'))
    .toContainText('The theme “Mine (copy)” will be removed when you save the settings.');
  await id(page, 'confirm-cancel').click();
  await askThenConfirm(page, id(page, 'theme-delete'), id(page, 's-theme').locator('option[value="user-2"]'));
  await expect(id(page, 's-theme')).toHaveValue('frappe');
  await expect(id(page, 'theme-delete')).toHaveCount(0);
  expect((await stored(page)).customThemes).toHaveLength(2);
  await save(page);
  expect((await stored(page)).theme).toBe('frappe');
  expect((await stored(page)).customThemes).toEqual([mine]);
  await expect(app(page)).toHaveAttribute('data-theme', 'frappe');
  await expect.poll(() => rootVar(page, '--mauve')).toBe(frappe.mauve);
});

test('a bad colour or name keeps the editor open; closing it drops the draft', async ({ page }) => {
  await openSettings(page, 'appearance');
  await customize(page);
  await expect(id(page, 'te-name')).toHaveValue('Mocha (copy)'); // "auto" on a dark system

  for (const bad of ['red', '#12345', '#fff;}']) {
    await id(page, 'te-accent').fill(bad);
    await expect(id(page, 'te-accent')).toHaveAttribute('aria-invalid', 'true');
    await expect(id(page, 'te-accent')).toHaveAccessibleDescription(/Use a colour like #1a2b3c/);
  }
  expect(await cssVar(editor(page), '--mauve'), 'the draft keeps the last good colour').toBe(mocha.mauve);
  await id(page, 'te-done').click();
  await expect(editor(page)).toBeVisible();
  await id(page, 'te-accent').fill('#123456');
  await expect(id(page, 'te-accent')).not.toHaveAttribute('aria-invalid', 'true');

  for (const bad of ['   ', 'x'.repeat(41)]) {
    // past any limit of the field itself
    await id(page, 'te-name').evaluate((el, value) => {
      el.value = value;
      el.dispatchEvent(new Event('input', { bubbles: true }));
    }, bad);
    await id(page, 'te-accent').focus();
    await id(page, 'te-done').click();
    await expect(id(page, 'te-name')).toBeFocused();
    await expect(id(page, 'te-name')).toHaveAttribute('aria-invalid', 'true');
    await expect(id(page, 'te-name')).toHaveAccessibleDescription(/Enter a name of up to 40 characters/);
  }

  for (const close of [() => id(page, 'te-cancel').click(), () => page.keyboard.press('Escape'),
    () => editor(page).getByRole('button', { name: 'Close' }).click()]) {
    if (!(await editor(page).count())) {
      await customize(page);
      await expect(id(page, 'te-accent')).toHaveValue(mocha.mauve);
      await id(page, 'te-accent').fill('#ff0000');
    }
    await close();
    await expect(editor(page)).toHaveCount(0);
    await expect(id(page, 'dlg-settings')).toBeVisible();
    await expect(id(page, 's-theme')).toHaveValue('auto');
    expect(await options(page)).toHaveLength(5);
  }
});

test('no more than 32 themes can be kept', async ({ page, app: server }) => {
  const all = Array.from({ length: 32 }, (_, i) => own(i + 1, `T${String(i + 1).padStart(2, '0')}`, 'mocha'));
  await preset(page, server.url, 'latte', all);
  await openSettings(page, 'appearance');
  const message = page.getByText('No more than 32 can be kept.');
  await id(page, 'theme-customize').click();
  await expect(message).toBeVisible();
  await expect(editor(page)).toHaveCount(0);
  await id(page, 'toast-close').click();
  await expect(message).toHaveCount(0);
  // one of them can still be edited, but not copied
  await id(page, 's-theme').selectOption('user-1');
  await customize(page);
  await id(page, 'te-copy').click();
  await expect(message).toBeVisible();
  await expect(id(page, 's-theme').locator('option')).toHaveCount(37);
});

test('a theme the service refuses brings up its button with the message', async ({ page }) => {
  await openSettings(page, 'appearance');
  await customize(page);
  await done(page);
  await settingsSection(page, 'general');
  await page.evaluate(() => {
    window.sshdeckDebug.api.saveSettings = () => Promise.reject({ code: 'E_INVALID', message: 'customThemes: refused' });
  });
  await id(page, 'settings-save').click();
  await expect(id(page, 'form-error')).toBeVisible();
  await expect(id(page, 'settings-panel-appearance')).toBeVisible();
  await expect(id(page, 'theme-customize')).toBeFocused();
});

test('the name of a theme is only ever text', async ({ page, app: server }) => {
  const name = '<img src=x onerror=window.pwned=1>';
  await preset(page, server.url, 'user-1', [own(1, name, 'mocha')]);
  await openSettings(page, 'appearance');
  expect((await options(page)).at(-1)).toEqual(['user-1', name]);
  await expect(id(page, 'theme-note').locator('strong')).toHaveText(name);
  await customize(page);
  await expect(id(page, 'te-name')).toHaveValue(name);
  await id(page, 'te-cancel').click();
  await id(page, 'theme-delete').click();
  await expect(id(page, 'dlg-confirm')).toContainText(name);
  await expect(app(page).locator('img[src="x"]')).toHaveCount(0);
  expect(await page.evaluate(() => window.pwned)).toBeUndefined();
});

test('on a phone the editor is one column with large colour inputs', async ({ page }, info) => {
  test.skip(!isPhone(info), 'the phone layout');
  await openSettings(page, 'appearance');
  await customize(page);
  await editor(page).evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));
  const lefts = [];
  for (const token of TOKENS) {
    const pick = await id(page, `te-${token}-pick`).boundingBox();
    expect(pick.width, token).toBeGreaterThanOrEqual(44);
    expect(pick.height, token).toBeGreaterThanOrEqual(44);
    const text = await id(page, `te-${token}`).boundingBox();
    expect(text.x + text.width, token).toBeLessThanOrEqual(page.viewportSize().width);
    lefts.push(Math.round(text.x));
  }
  expect(new Set(lefts).size, 'one column').toBe(1);
  expect(await editor(page).evaluate((el) => [...el.querySelectorAll('.modal-body'), el]
    .every((x) => x.scrollWidth <= x.clientWidth))).toBe(true);
});
