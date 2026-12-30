// The sections of the settings dialog and the terminal font.
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, connect, visible, tabs, isPhone, sidebar, openSettings, settingsSection,
  knownHost, calls,
  closeDrawer } from './fixtures.mjs';

const SECTIONS = {
  general: ['s-language', 's-scrollback', 's-editor', 's-program-clipboard'],
  appearance: ['s-theme', 's-font', 's-font-size'],
  hotkeys: ['s-wheel-zoom', 'hotkey-copy', 'hotkey-paste', 'hotkey-fontLarger', 'hotkey-fontSmaller', 'hotkey-find', 'hotkeys-reset'],
  connection: ['s-timeout', 's-keepalive', 's-agent', 's-shell'],
  security: ['s-remember', 's-forget-secrets', 's-export', 's-import'],
  hosts: ['known-host-row', 'known-host-forget'],
  about: ['about-developer', 'about-version', 'about-link', 'about-guide'],
};
const NAMES = Object.keys(SECTIONS);
const BUNDLED = ['Fira Code', 'IBM Plex Mono', 'JetBrains Mono', 'Source Code Pro'];
const NO_LIST = 'Only the built-in fonts are available on this device.';
const dialog = (page) => id(page, 'dlg-settings');
const tab = (page, name) => id(page, `settings-tab-${name}`);
const panel = (page, name) => id(page, `settings-panel-${name}`);
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;

// Saves settings behind the page's back and loads it again.
async function preset(page, url, changes) {
  await api(page, 'saveSettings', { ...(await stored(page)), ...changes }, 'en-US');
  await load(page, url);
}

async function addHosts(app, count) {
  const lines = Array.from({ length: count }, (_, i) => knownHost(`host${i}.example`)).join('');
  await writeFile(path.join(app.data, 'known_hosts'), lines, { mode: 0o600 });
}

const box = (locator) => locator.evaluate((el) => {
  const r = el.getBoundingClientRect();
  return { x: r.x, y: r.y, width: r.width, height: r.height, right: r.right, bottom: r.bottom };
});

// The dialog rises into place when it opens: measure once it stands still.
const settled = (page) => dialog(page).evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));

async function expectSelected(page, name) {
  await expect(dialog(page)).toHaveAttribute('data-section', name);
  for (const other of NAMES) {
    await expect(tab(page, other)).toHaveAttribute('aria-selected', String(other === name));
    await expect(tab(page, other)).toHaveAttribute('tabindex', other === name ? '0' : '-1');
    await expect(panel(page, other)).toBeVisible({ visible: other === name });
    await expect(panel(page, other)).toBeAttached();
  }
}

// The controls of the panel, in the order they stand in.
const controls = (page, name) => panel(page, name).evaluate((el, known) =>
  [...el.querySelectorAll('[data-testid]')].map((x) => x.dataset.testid).filter((t) => known.includes(t)),
Object.values(SECTIONS).flat());

for (const [lang, titles] of [['en', ['General', 'Appearance', 'Hotkeys', 'Connection', 'Security', 'Known hosts', 'About']],
  ['uk', ['Загальне', 'Зовнішній вигляд', 'Гарячі клавіші', 'З’єднання', 'Безпека', 'Відомі хости', 'Про програму']]]) {
  test(`${lang}: seven sections, each with exactly its own controls`, async ({ page, app }) => {
    await addHosts(app, 1);
    await preset(page, app.url, { language: lang });
    await openSettings(page);
    const nav = id(page, 'settings-nav');
    await expect(nav.getByRole('tab')).toHaveText(titles);
    expect(await nav.getByRole('tab').evaluateAll((all) => all.map((x) => x.dataset.testid)))
      .toEqual(NAMES.map((name) => `settings-tab-${name}`));
    await expectSelected(page, 'general');
    for (const name of NAMES) {
      await settingsSection(page, name);
      await expectSelected(page, name);
      await expect(tab(page, name)).toBeFocused();
      await expect.poll(() => controls(page, name), name).toEqual(SECTIONS[name]);
      await expect(id(page, 'settings-save')).toHaveCount(1);
      await expect(id(page, 'settings-save')).toBeInViewport();
    }
    // closed on another section, it opens on the first one again
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toHaveCount(0);
    await openSettings(page);
    await expectSelected(page, 'general');
  });
}

test('the menu is a tab list worked with the keyboard', async ({ page }, info) => {
  const history = await page.evaluate(() => window.history.length);
  await openSettings(page);
  await expect(tab(page, 'general')).toBeFocused();
  const nav = id(page, 'settings-nav');
  await expect(nav).toHaveAttribute('role', 'tablist');
  await expect(nav).toHaveAccessibleName('Settings sections');
  await expect(nav).toHaveAttribute('aria-orientation', isPhone(info) ? 'horizontal' : 'vertical');
  for (const name of NAMES) {
    await expect(tab(page, name)).toHaveAttribute('role', 'tab');
    await expect(tab(page, name)).toHaveAttribute('type', 'button');
    await expect(tab(page, name)).toHaveAttribute('id', `settings-tab-${name}`);
    await expect(tab(page, name)).toHaveAttribute('aria-controls', `settings-panel-${name}`);
    await expect(panel(page, name)).toHaveAttribute('role', 'tabpanel');
    await expect(panel(page, name)).toHaveAttribute('id', `settings-panel-${name}`);
    await expect(panel(page, name)).toHaveAttribute('aria-labelledby', `settings-tab-${name}`);
  }
  await page.evaluate(() => window.addEventListener('keydown', (e) => { window.lastKey = e; }, true));
  const consumed = () => page.evaluate(() => window.lastKey.defaultPrevented);
  for (const [key, name] of [['ArrowDown', 'appearance'], ['ArrowDown', 'hotkeys'], ['ArrowRight', 'connection'],
    ['ArrowRight', 'security'],
    ['ArrowDown', 'hosts'],
    ['ArrowDown', 'about'], ['ArrowDown', 'general'], ['ArrowUp', 'about'], ['ArrowLeft', 'hosts'], ['Home', 'general'],
    ['End', 'about'], ['ArrowRight', 'general']]) {
    await page.keyboard.press(key);
    await expect(tab(page, name), key).toBeFocused();
    await expectSelected(page, name);
    expect(await consumed(), key).toBe(true);
  }
  await page.keyboard.press('a');
  expect(await consumed(), 'any other key').toBe(false);
  expect(await page.evaluate(() => window.history.length)).toBe(history);
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
});

test('edits survive a change of section, and one save keeps them all', async ({ page }) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('18');
  await settingsSection(page, 'connection');
  await id(page, 's-keepalive').fill('45');
  await settingsSection(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('18');
  await settingsSection(page, 'security');
  const made = calls(page);
  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  expect(made.filter((m) => m === 'SaveSettings')).toHaveLength(1);
  await page.reload();
  await openSettings(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('18');
  await settingsSection(page, 'connection');
  await expect(id(page, 's-keepalive')).toHaveValue('45');
});

test('a refused value brings up its section and field', async ({ page }) => {
  await openSettings(page);
  for (const [section, field, value, from] of [['connection', 's-keepalive', '99999', 'general'],
    ['general', 's-scrollback', '5', 'security'], ['appearance', 's-font-size', '99', 'connection']]) {
    await settingsSection(page, section);
    const good = await id(page, field).inputValue();
    await id(page, field).fill(value);
    await settingsSection(page, from);
    await id(page, 'settings-save').click();
    await expect(dialog(page)).toHaveAttribute('data-section', section);
    await expect(id(page, field)).toBeFocused();
    await expect(id(page, field)).toHaveAttribute('aria-invalid', 'true');
    await expect(id(page, field)).toHaveAttribute('aria-describedby', 'settings-error');
    await expect(id(page, 'form-error')).toBeVisible();
    await expect(id(page, 'form-error')).toHaveAttribute('id', 'settings-error');
    await id(page, field).fill(good);
    await expect(id(page, field)).not.toHaveAttribute('aria-invalid', 'true');
    await expect(id(page, field)).not.toHaveAttribute('aria-describedby', 'settings-error');
  }
  expect(await stored(page)).toMatchObject({ keepalive: 30, scrollback: 5000, fontSize: 14 });
});

test('export and import ask before unsaved changes are lost', async ({ page }) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('19');
  await settingsSection(page, 'security');
  const ask = id(page, 'dlg-confirm');
  for (const button of ['s-export', 's-import']) {
    await id(page, button).click();
    await expect(ask).toContainText('Unsaved changes');
    await expect(ask).toContainText('The changes in the settings are not saved and will be lost.');
    await expect(id(page, 'confirm-ok')).toHaveText('Discard');
    await id(page, 'confirm-cancel').click();
    await expect(ask).toHaveCount(0);
    await expect(id(page, 'dlg-backup')).toHaveCount(0);
    await settingsSection(page, 'appearance');
    await expect(id(page, 's-font-size')).toHaveValue('19');
    await settingsSection(page, 'security');
  }
  await id(page, 's-export').click();
  await id(page, 'confirm-ok').click();
  await expect(id(page, 'dlg-backup')).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
  expect((await stored(page)).fontSize).toBe(14);

  // nothing changed, nothing to ask
  await page.reload();
  await openSettings(page, 'security');
  await id(page, 's-export').click();
  await expect(id(page, 'dlg-backup')).toBeVisible();
  await expect(ask).toHaveCount(0);
});

test('a long list of known hosts scrolls inside its section', async ({ page, app }) => {
  await addHosts(app, 40);
  await openSettings(page);
  await settled(page);
  const fixed = async () => ({
    dialog: await box(dialog(page)), save: await box(id(page, 'settings-save')), menu: await box(id(page, 'settings-nav')),
  });
  const before = await fixed();
  await settingsSection(page, 'hosts');
  await expect(id(page, 'known-host-row')).toHaveCount(40);
  const list = panel(page, 'hosts');
  expect(await list.evaluate((el) => el.scrollHeight > el.clientHeight), 'the section scrolls').toBe(true);
  expect(await fixed()).toEqual(before);
  await id(page, 'known-host-row').last().scrollIntoViewIfNeeded();
  await expect(id(page, 'known-host-row').last()).toBeInViewport();
  expect(await list.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
  expect(await fixed()).toEqual(before);
});

test('on a phone the menu is one row that scrolls sideways', async ({ page, app }, info) => {
  test.skip(!isPhone(info), 'phone layout');
  await preset(page, app.url, { language: 'uk' });
  await page.setViewportSize({ width: 300, height: 700 });
  await expect(id(page, 'app')).toHaveAttribute('data-layout', 'phone');
  await openSettings(page);
  await settled(page);
  const nav = id(page, 'settings-nav');
  const boxes = [];
  for (const name of NAMES) boxes.push(await box(tab(page, name)));
  for (const b of boxes) {
    expect(Math.abs(b.y - boxes[0].y), 'one row').toBeLessThan(1);
    expect(b.height).toBeGreaterThanOrEqual(47.5);
  }
  await expect(nav).toHaveCSS('overflow-x', 'auto');
  expect(await nav.evaluate((el) => el.scrollWidth > el.clientWidth), 'the strip scrolls').toBe(true);
  for (const [key, name] of [['End', 'about'], ['Home', 'general']]) {
    await page.keyboard.press(key);
    await expect(tab(page, name)).toBeInViewport({ ratio: 0.99 });
  }
  for (const name of NAMES) {
    await settingsSection(page, name);
    const r = await box(dialog(page));
    expect(r.x).toBeGreaterThanOrEqual(-0.5);
    expect(r.right).toBeLessThanOrEqual(300.5);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(300);
    expect(await panel(page, name).evaluate((el) => el.scrollWidth - el.clientWidth), name).toBeLessThanOrEqual(0);
  }
});

// ---- the terminal font -------------------------------------------------------

const family = (page) => visible(page, 'terminal').locator('.xterm-rows')
  .evaluate((el) => getComputedStyle(el).fontFamily);

// The visible terminal fills its place with its own font, and the session has
// the size that is on screen.
async function expectFits(page, n) {
  const terminal = visible(page, 'terminal');
  await expect.poll(async () => {
    const host = await box(terminal);
    const screen = await box(terminal.locator('.xterm-screen'));
    const rows = await terminal.locator('.xterm-rows > div').count();
    const session = (await api(page, 'sessions')).find((s) => s.id === n);
    const cell = { w: screen.width / session.cols, h: screen.height / rows };
    return {
      inside: screen.right <= host.right + 1 && screen.bottom <= host.bottom + 1,
      // no room for another row, nor for another column beside the scroll bar
      full: host.height - screen.height < 2 * cell.h + 16 && host.width - screen.width < 2 * cell.w + 32,
      sent: session.rows === rows,
    };
  }, { message: `terminal ${n} fits` }).toEqual({ inside: true, full: true, sent: true });
}

const size = async (page, n) => {
  const { cols, rows } = (await api(page, 'sessions')).find((s) => s.id === n);
  return { cols, rows };
};

const options = (page) => id(page, 's-font').locator('option')
  .evaluateAll((all) => all.map((o) => [o.value, o.textContent.trim()]));

test.describe('with installed fonts', () => {
  // unsorted, padded, and two names that are none
  test.use({ fonts: 'Liberation Mono, Courier New ,x{}y,a;b,DejaVu Sans Mono' });

  test('the chosen font is used by every terminal, which fits again', async ({ page }) => {
    const first = await connect(page, 'lab/hex');
    const second = await connect(page, 'lab/echo');
    const before = await size(page, second);
    await openSettings(page, 'appearance');
    await expect(id(page, 's-font')).toHaveAccessibleName('Terminal font');
    await expect.poll(() => options(page)).toEqual([['', 'Default (monospace)'],
      ...[...BUNDLED, 'Courier New', 'DejaVu Sans Mono', 'Liberation Mono'].map((name) => [name, name])]);
    await expect(id(page, 's-font')).toHaveValue('');
    await expect(dialog(page)).not.toContainText(NO_LIST);
    await id(page, 's-font').selectOption('Courier New');
    await id(page, 's-font-size').fill('20');
    await id(page, 'settings-save').click();
    await expect(dialog(page)).toHaveCount(0);

    await expect.poll(() => family(page)).toMatch(/^"Courier New", .*monospace$/);
    await expect.poll(async () => (await size(page, second)).cols).toBeLessThan(before.cols);
    await expectFits(page, second);
    await closeDrawer(page);
    await tabs(page).first().click(); // it was hidden during the save
    await expect.poll(() => family(page)).toMatch(/^"Courier New", .*monospace$/);
    await expectFits(page, first);

    await page.reload();
    await expect.poll(() => family(page)).toMatch(/^"Courier New", .*monospace$/);
    await openSettings(page, 'appearance');
    await expect(id(page, 's-font')).toHaveValue('Courier New');

    // and back to the built-in list
    await id(page, 's-font').selectOption('');
    await id(page, 'settings-save').click();
    await expect.poll(() => family(page)).toMatch(/^"?JetBrains Mono"?, /);
    expect(await family(page)).not.toContain('Courier New');
    expect((await stored(page)).fontFamily).toBe('');
  });

  test('a saved font that is not installed here is shown and kept', async ({ page, app }) => {
    await preset(page, app.url, { fontFamily: 'Gone Sans Mono' });
    await connect(page, 'lab/hex');
    await expect.poll(() => family(page)).toMatch(/^"Gone Sans Mono", .*monospace$/);
    await openSettings(page, 'appearance');
    await expect(id(page, 's-font')).toHaveValue('Gone Sans Mono');
    await expect.poll(async () => (await options(page)).map((o) => o[1]))
      .toContain('Gone Sans Mono (not installed here)');
    await settingsSection(page, 'general');
    await id(page, 's-scrollback').fill('4000');
    await id(page, 'settings-save').click();
    await expect(dialog(page)).toHaveCount(0);
    expect(await stored(page)).toMatchObject({ fontFamily: 'Gone Sans Mono', scrollback: 4000 });
    await expect(visible(page, 'terminal').locator('.xterm-rows')).toContainText('ready');
  });
});

test('without a list of fonts the dialog says so and keeps the value', async ({ page, app }) => {
  await preset(page, app.url, { fontFamily: 'Gone Sans Mono' });
  await openSettings(page, 'appearance');
  await expect(dialog(page)).toContainText(NO_LIST);
  expect(await options(page)).toEqual([['', 'Default (monospace)'],
    ['Gone Sans Mono', 'Gone Sans Mono (not installed here)'], ...BUNDLED.map((name) => [name, name])]);
  await expect(id(page, 's-font')).toHaveValue('Gone Sans Mono');

  // a failed call is an empty list, without a message
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.Fonts"')
    ? route.fulfill({ status: 500, body: 'no fonts' }) : route.fallback()));
  await page.reload();
  await sidebar(page);
  await openSettings(page, 'appearance');
  await expect(dialog(page)).toContainText(NO_LIST);
  await expect(id(page, 's-font')).toHaveValue('Gone Sans Mono');
  await expect(id(page, 'toast')).toHaveCount(0);
  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  expect((await stored(page)).fontFamily).toBe('Gone Sans Mono');
});
