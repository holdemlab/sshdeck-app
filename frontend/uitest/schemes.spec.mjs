// The colour scheme of the terminal: the picker, its preview, and what the
// terminal gets after a save.
import { test, expect, id, load, connect, openSettings, settingsSection, closeDrawer, calls, isPhone }
  from './fixtures.mjs';

const app = (page) => id(page, 'app');
const dialog = (page) => id(page, 'dlg-settings');
const panel = (page) => id(page, 'settings-panel-appearance');
const list = (page) => id(page, 'scheme-list');
const search = (page) => id(page, 'scheme-search');
const preview = (page) => id(page, 'scheme-preview');
const rows = (page) => id(page, 'scheme-row');
const row = (page, scheme) => page.locator(`[data-testid="scheme-row"][data-id="${scheme}"]`);
const selected = (page) => list(page).locator('[aria-selected="true"]');
const filter = (page, name) => id(page, `scheme-filter-${name}`);
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const stored = async (page) => (await api(page, 'boot', 'en-US')).settings;
const rowIds = (page) => rows(page).evaluateAll((all) => all.map((x) => x.dataset.id));
const termTheme = (page, n) => page.evaluate((i) => window.sshdeckDebug.terminal(i).options.theme, n);
const base = (page) => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--base').trim());
const CHUNK = /schemes[._-]data/;

// Saves settings behind the page's back and loads it again.
async function preset(page, url, changes) {
  await api(page, 'saveSettings', { ...(await stored(page)), ...changes }, 'en-US');
  await load(page, url);
}

async function openPicker(page) {
  await openSettings(page, 'appearance');
  await expect(row(page, 'adventure-time')).toHaveCount(1);
}

const rgb = (hex) => `rgb(${[1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(', ')})`;

// The colour behind an element: its own, or the one of what holds it.
const behind = (locator) => locator.evaluate((el) => {
  for (let x = el; x; x = x.parentElement) {
    const { backgroundColor } = getComputedStyle(x);
    if (backgroundColor !== 'rgba(0, 0, 0, 0)') return backgroundColor;
  }
  return '';
});

// A theme variable in the form computed styles have.
const variable = (page, name) => page.evaluate((v) => {
  const probe = document.body.appendChild(document.createElement('i'));
  probe.style.color = `var(${v})`;
  const { color } = getComputedStyle(probe);
  probe.remove();
  return color;
}, name);

test.describe('a user who had the light theme', () => {
  test.use({ settings: 'theme: latte\n' });

  test('keeps that terminal when the theme changes', async ({ page }) => {
    const n = await connect(page);
    await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-latte');
    await expect.poll(async () => (await termTheme(page, n)).background).toBe('#eff1f5');
    await openPicker(page);
    await expect(selected(page)).toHaveAttribute('data-id', 'sshdeck-latte');
    await id(page, 's-theme').selectOption('mocha');
    await id(page, 'settings-save').click();
    await expect(dialog(page)).toHaveCount(0);
    await expect(app(page)).toHaveAttribute('data-theme', 'mocha');
    await expect.poll(() => base(page)).toBe('#1e1e2e');
    await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-latte');
    expect((await termTheme(page, n)).background).toBe('#eff1f5');
  });
});

test('a chosen scheme is previewed at once and reaches the terminal only by a save', async ({ page }) => {
  const n = await connect(page);
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
  await openPicker(page);
  await row(page, 'adventure-time').click();
  await expect(preview(page)).toHaveAttribute('data-id', 'adventure-time');
  await expect(row(page, 'adventure-time')).toHaveAttribute('aria-selected', 'true');
  await expect(selected(page)).toHaveCount(1);
  expect((await stored(page)).terminalScheme).toBe('auto');
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
  expect((await termTheme(page, n)).background).toBe('#1e1e2e');

  await id(page, 'settings-save').click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(app(page)).toHaveAttribute('data-scheme', 'adventure-time');
  await expect.poll(async () => (await termTheme(page, n)).background).toBe('#1e1c44');
  expect(await termTheme(page, n)).toMatchObject({
    foreground: '#f8dbc0', cursor: '#eebf37', cursorAccent: '#111111', selectionBackground: '#6f6a4e',
    selectionForeground: '#1e1c44', black: '#050404', red: '#bc0013', brightWhite: '#f5f4fb',
  });
  expect(await stored(page)).toMatchObject({ terminalScheme: 'adventure-time', recentSchemes: ['adventure-time'] });

  // and after a reload the collection is there before the terminal
  await page.reload();
  await expect(app(page)).toHaveAttribute('data-scheme', 'adventure-time');
  await expect.poll(() => page.evaluate((i) => window.sshdeckDebug.terminal(i)?.options.theme.background, n))
    .toBe('#1e1c44');
});

test('cancel, the cross and Escape drop the choice', async ({ page }) => {
  const n = await connect(page);
  for (const [what, close] of [
    ['cancel', () => dialog(page).getByRole('button', { name: 'Cancel', exact: true }).click()],
    ['cross', () => dialog(page).getByRole('button', { name: 'Close', exact: true }).click()],
    ['Escape', async () => {
      await search(page).focus();
      await page.keyboard.press('Escape');
    }],
  ]) {
    await openPicker(page);
    await expect(selected(page)).toHaveAttribute('data-id', 'auto');
    await row(page, 'dracula').click();
    await expect(preview(page)).toHaveAttribute('data-id', 'dracula');
    await close();
    await expect(dialog(page), what).toHaveCount(0);
    expect(await stored(page), what).toMatchObject({ terminalScheme: 'auto', recentSchemes: [] });
    await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
    expect((await termTheme(page, n)).background, what).toBe('#1e1e2e');
    await closeDrawer(page);
  }

  // an unsaved choice is a change that export and import ask about
  await openPicker(page);
  await row(page, 'dracula').click();
  await settingsSection(page, 'security');
  await id(page, 's-export').click();
  await expect(id(page, 'dlg-confirm')).toContainText('Unsaved changes');
});

test('the block has filters, a search, a list and a preview', async ({ page }) => {
  await openSettings(page, 'appearance');
  const note = id(page, 'theme-note');
  await expect(note).toHaveText('The preset Automatic applies only to the windows and panels of sshdeck.');
  await expect(note.locator('svg.icon')).toHaveCount(1);
  await id(page, 's-theme').selectOption('latte');
  await expect(note).toHaveText('The preset Latte applies only to the windows and panels of sshdeck.');
  await expect(note.locator('strong')).toHaveText('Latte');

  const block = panel(page).locator('section.appearance-block').nth(2);
  await expect(block.locator('.block-head h3')).toHaveText('Terminal colour scheme');
  await expect(block.locator('.block-head .hint')).toHaveText(
    'A separate collection of presets based on kitten themes, with a live preview of the ANSI palette.');

  const group = id(page, 'scheme-filters');
  await expect(group).toHaveAttribute('role', 'group');
  await expect(group).toHaveAccessibleName('Filter');
  for (const [name, text, count] of [['all', 'All #502', 502], ['dark', 'Dark', 393], ['light', 'Light', 109],
    ['recent', 'Recent', 0], ['custom', 'Custom', 0]]) {
    await expect(filter(page, name)).toHaveText(text);
    await expect(filter(page, name)).toHaveAttribute('data-count', String(count));
    await expect(filter(page, name)).toHaveAttribute('type', 'button');
    await expect(filter(page, name)).toHaveAttribute('aria-pressed', String(name === 'all'));
  }
  await expect(search(page)).toHaveAttribute('placeholder', 'Search 502 schemes…');
  await expect(search(page)).toHaveAccessibleName('Search 502 schemes…');

  await expect(list(page)).toHaveAttribute('role', 'listbox');
  await expect(list(page)).toHaveAttribute('tabindex', '0');
  await expect(list(page)).toHaveAccessibleName('Colour schemes');
  await expect(list(page)).toHaveAttribute('aria-activedescendant', 'scheme-opt-auto');
  await expect(list(page)).toHaveCSS('overflow-y', 'auto');
  await expect(list(page)).toHaveCSS('overscroll-behavior-y', 'contain');
  await expect(list(page)).toHaveCSS('background-color', await variable(page, '--mantle'));
  await expect(rows(page)).toHaveCount(503);
  await expect(id(page, 'scheme-loading')).toHaveCount(0);
  await expect(id(page, 'scheme-empty')).toHaveCount(0);

  const all = await rows(page).evaluateAll((els) => els.map((el) => [el.dataset.id, el.dataset.source,
    el.getAttribute('role'), el.id === `scheme-opt-${el.dataset.id}`, el.textContent.trim()]));
  expect(all[0]).toEqual(['auto', 'auto', 'option', true, 'Automatic (follows the system)']);
  expect(all.every((r) => r[2] === 'option' && r[3])).toBe(true);
  expect(all.filter((r) => r[1] === 'sshdeck').map((r) => r[4]))
    .toEqual(['sshdeck Frappé', 'sshdeck Latte', 'sshdeck Macchiato', 'sshdeck Mocha']);
  expect(all.filter((r) => r[1] === 'kitty')).toHaveLength(498);
  const names = all.slice(1).map((r) => r[4].toLowerCase());
  expect(names).toEqual([...names].sort());

  // the selected row
  await expect(row(page, 'auto')).toHaveAttribute('aria-selected', 'true');
  await expect(row(page, 'dracula')).toHaveAttribute('aria-selected', 'false');
  const marker = (scheme) => row(page, scheme).evaluate((el) => [...[el, ...el.querySelectorAll('*')]]
    .map((x) => getComputedStyle(x, '::before').content).find((c) => c !== 'none') ?? 'none');
  expect(await marker('auto')).toBe('"> "');
  expect(await marker('dracula')).toBe('none');
  const look = (scheme) => row(page, scheme).evaluate((el) => {
    const s = getComputedStyle(el);
    return { weight: Number(s.fontWeight), background: s.backgroundColor, visibility: s.contentVisibility };
  });
  expect((await look('auto')).weight).toBeGreaterThanOrEqual(600);
  expect((await look('dracula')).weight).toBeLessThan(600);
  expect((await look('auto')).background).not.toBe((await look('dracula')).background);
  expect((await look('dracula')).visibility).toBe('auto');

  // four dots: background, red, green and blue
  for (const [scheme, colours] of [['adventure-time', ['#1e1c44', '#bc0013', '#49b117', '#0f49c6']],
    ['auto', ['#1e1e2e', '#f38ba8', '#a6e3a1', '#89b4fa']]]) {
    const dots = row(page, scheme).locator('.scheme-dots');
    await expect(dots).toHaveAttribute('aria-hidden', 'true');
    await expect(dots.locator(':scope > span')).toHaveCount(4);
    expect(await dots.locator(':scope > span').evaluateAll((els) => els.map((el) => el.style.backgroundColor)))
      .toEqual(colours.map(rgb));
    const dot = dots.locator(':scope > span').first();
    await expect(dot).toHaveCSS('outline-style', 'solid');
    await expect(dot).toHaveCSS('outline-width', '1px');
    await expect(dot).toHaveCSS('outline-color', await variable(page, '--surface2'));
  }

  // the list beside the preview, or above it on a phone
  const [left, right] = [await list(page).boundingBox(), await preview(page).boundingBox()];
  if ((await app(page).getAttribute('data-layout')) === 'phone') {
    expect(right.y).toBeGreaterThanOrEqual(left.y + left.height - 1);
  } else {
    expect(left.width).toBeGreaterThan(196);
    expect(left.width).toBeLessThan(204);
    expect(right.x).toBeGreaterThanOrEqual(left.x + left.width - 1);
  }
});

test('the preview shows the palette and a sample in the font of the form', async ({ page }) => {
  await openPicker(page);
  const name = id(page, 'scheme-preview-name');
  const meta = id(page, 'scheme-preview-meta');
  await expect(preview(page)).toHaveAttribute('data-id', 'sshdeck-mocha');
  await expect(name).toHaveText('Automatic (follows the system)');
  await expect(meta).toHaveText('Dark · sshdeck Mocha');

  await row(page, 'adventure-time').click();
  await expect(preview(page)).toHaveAttribute('role', 'img');
  await expect(preview(page)).toHaveAccessibleName('Preview of the scheme Adventure Time');
  await expect(preview(page)).toHaveCSS('background-color', rgb('#1e1c44'));
  await expect(preview(page)).toHaveCSS('color', rgb('#f8dbc0'));
  await expect(name).toHaveText('Adventure Time');
  await expect(name).toHaveCSS('color', rgb('#49b117'));
  await expect(meta).toHaveText('Dark · kitten themes');
  await expect(meta).toHaveCSS('color', rgb('#a18f8e')); // 60 % of the foreground over the background

  // nine blocks of two lines of eight names
  const matrix = id(page, 'scheme-matrix');
  const colours = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'];
  const line = (bright) => colours.map((c, i) => [String(i + (bright ? 8 : 0)), bright ? `bright-${c}` : c]);
  expect(await matrix.locator('.matrix-block').evaluateAll((all) => all.map((b) => [b.dataset.bg,
    [...b.querySelectorAll('.matrix-line')].map((l) => [l.dataset.bright,
      [...l.querySelectorAll('span[data-fg]')].map((s) => [s.dataset.fg, s.textContent.trim()])])])))
    .toEqual(['default', '0', '1', '2', '3', '4', '5', '6', '7']
      .map((bg) => [bg, [['false', line(false)], ['true', line(true)]]]));
  const cell = (bg, bright, fg) => matrix
    .locator(`.matrix-block[data-bg="${bg}"] .matrix-line[data-bright="${bright}"] span[data-fg="${fg}"]`);
  for (const [bg, bright, fg, text, back] of [['default', false, 1, '#bc0013', '#1e1c44'],
    ['default', true, 9, '#fc5e59', '#1e1c44'], ['4', false, 2, '#49b117', '#0f49c6'],
    ['4', true, 10, '#9dff6e', '#1896c6'], ['7', true, 15, '#f5f4fb', '#f5f4fb']]) {
    await expect(cell(bg, bright, fg)).toHaveCSS('color', rgb(text));
    expect(await behind(cell(bg, bright, fg)), `${bg} ${bright} ${fg}`).toBe(rgb(back));
  }
  await expect(matrix).toHaveCSS('overflow-x', 'auto');
  await expect(cell('default', false, 0)).toHaveCSS('font-size', '11px');
  await expect(cell('default', false, 0)).toHaveCSS('white-space', 'pre');
  await cell('7', true, 15).scrollIntoViewIfNeeded();
  await expect(cell('7', true, 15)).toBeInViewport({ ratio: 1 });

  // the sample
  const sample = id(page, 'scheme-sample');
  await expect.poll(async () => (await sample.innerText()).split('\n').map((l) => l.trimEnd()).filter(Boolean))
    .toEqual(['alex@prod-eu-01:~/sshdeck (main)$ git status', 'modified: src/settings/appearance.ts',
      'error: connection refused', 'ok 3 passed https://example.org']);
  for (const [text, colour] of [['alex@prod-eu-01', '#49b117'], ['~/sshdeck', '#0f49c6'], ['(main)', '#e6741d'],
    ['error:', '#bc0013'], ['ok', '#49b117'], ['https://example.org', '#0087bd']]) {
    await expect(sample.getByText(text, { exact: true })).toHaveCSS('color', rgb(colour));
  }
  await expect(sample.getByText('https://example.org', { exact: true })).toHaveCSS('text-decoration-line', 'underline');
  const selection = id(page, 'scheme-sample-selection');
  await expect(selection).toHaveText('src/settings/appearance.ts');
  await expect(selection).toHaveCSS('background-color', rgb('#6f6a4e'));
  await expect(selection).toHaveCSS('color', rgb('#1e1c44'));
  const cursor = id(page, 'scheme-sample-cursor');
  await expect(cursor).toHaveCSS('background-color', rgb('#eebf37'));
  await expect(cursor).toHaveCSS('color', rgb('#111111'));
  const one = (await selection.boundingBox()).width / 'src/settings/appearance.ts'.length;
  const block = (await cursor.boundingBox()).width;
  expect(block).toBeGreaterThan(0.5 * one);
  expect(block).toBeLessThan(1.5 * one);

  // the font of the form, at once
  await id(page, 's-font').selectOption('Fira Code');
  await id(page, 's-font-size').fill('20');
  await expect(sample).toHaveCSS('font-size', '20px');
  await expect(sample).toHaveCSS('font-family', /sshdeck Fira Code/);
  await expect(sample).toHaveCSS('white-space', 'pre');
  await expect(sample).toHaveCSS('overflow-x', 'auto');
  await expect(cell('default', false, 0)).toHaveCSS('font-family', /sshdeck Fira Code/);
  await expect(cell('default', false, 0)).toHaveCSS('font-size', '11px');
  await id(page, 's-font-size').fill('');
  await expect(sample).toHaveCSS('font-size', '14px');

  // a scheme whose selection keeps the colour of the text, and a light one
  await row(page, 'e-ink').click();
  await expect(meta).toHaveText('Light · kitten themes');
  await expect(selection).toHaveCSS('background-color', rgb('#aeaeae'));
  expect(await selection.evaluate((el) => getComputedStyle(el).color))
    .toBe(await preview(page).evaluate((el) => getComputedStyle(el).color));
  await row(page, 'sshdeck-latte').click();
  await expect(meta).toHaveText('Light · sshdeck');
});

test('the filters and the search narrow the list together', async ({ page, app: server }) => {
  const colors = Object.fromEntries(['background', 'foreground', 'cursor', 'cursor_text_color', 'selection_background',
    'selection_foreground', 'url_color', ...Array.from({ length: 16 }, (_, i) => `color${i}`)].map((k) => [k, '#123456']));
  await preset(page, server.url, {
    customSchemes: [{ id: 'user-1', name: 'My Night', category: 'dark', colors }],
    recentSchemes: ['dracula', 'user-1', 'adventure-time'],
  });
  await openPicker(page);
  for (const [name, count] of [['all', 503], ['dark', 394], ['light', 109], ['recent', 3], ['custom', 1]]) {
    await expect(filter(page, name)).toHaveAttribute('data-count', String(count));
  }
  await filter(page, 'recent').click();
  await expect(filter(page, 'recent')).toHaveAttribute('aria-pressed', 'true');
  await expect(filter(page, 'all')).toHaveAttribute('aria-pressed', 'false');
  await expect.poll(() => rowIds(page)).toEqual(['dracula', 'user-1', 'adventure-time']);
  await filter(page, 'custom').click();
  await expect.poll(() => rowIds(page)).toEqual(['user-1']);
  await expect(row(page, 'user-1')).toHaveAttribute('data-source', 'user');
  await row(page, 'user-1').click();
  await expect(id(page, 'scheme-preview-meta')).toHaveText('Dark · custom');

  // a selected scheme outside the list stays selected and previewed
  await filter(page, 'light').click();
  await expect(rows(page)).toHaveCount(109);
  await expect(preview(page)).toHaveAttribute('data-id', 'user-1');
  await expect(list(page)).not.toHaveAttribute('aria-activedescendant', /./);
  await search(page).fill('  TOKYO ');
  await expect(rows(page)).toHaveText(['Tokyo Night Day']);
  await filter(page, 'all').click();
  await expect(rows(page)).toHaveText(['Tokyo Night', 'Tokyo Night Day', 'Tokyo Night Moon', 'Tokyo Night Storm']);
  await search(page).fill('automatic');
  await expect.poll(() => rowIds(page)).toEqual(['auto']);
  await search(page).fill('no such scheme');
  await expect(rows(page)).toHaveCount(0);
  await expect(id(page, 'scheme-empty')).toHaveText('No schemes found');
  await expect(preview(page)).toHaveAttribute('data-id', 'user-1');
  await search(page).fill('');
  await filter(page, 'dark').click();
  await expect(rows(page)).toHaveCount(394);
  await expect(selected(page)).toHaveAttribute('data-id', 'user-1');
  await expect(list(page)).toHaveAttribute('aria-activedescendant', 'scheme-opt-user-1');
});

test('the list and the search work with the keyboard', async ({ page }) => {
  await openPicker(page);
  await expect(rows(page)).toHaveCount(503);
  const ids = await rowIds(page);
  await page.evaluate(() => window.addEventListener('keydown', (e) => { window.lastKey = e; }, true));
  const press = async (key, at, order = ids) => {
    await page.keyboard.press(key);
    await expect(list(page), key).toHaveAttribute('aria-activedescendant', `scheme-opt-${order.at(at)}`);
    await expect(row(page, order.at(at))).toHaveAttribute('aria-selected', 'true');
    await expect(selected(page)).toHaveCount(1);
    await expect(row(page, order.at(at)), key).toBeInViewport({ ratio: 0.9 });
    await expect(preview(page)).toHaveAttribute('data-id', order[at < 0 ? order.length + at : at] === 'auto'
      ? 'sshdeck-mocha' : order.at(at));
    expect(await page.evaluate(() => window.lastKey.defaultPrevented), key).toBe(true);
  };
  await list(page).focus();
  await list(page).scrollIntoViewIfNeeded();
  for (const [key, at] of [['ArrowUp', 0], ['ArrowDown', 1], ['ArrowDown', 2], ['ArrowUp', 1], ['PageDown', 11],
    ['PageUp', 1], ['PageUp', 0], ['End', -1], ['ArrowDown', -1], ['PageDown', -1], ['Home', 0]]) {
    await press(key, at);
  }

  // one move changes three attributes and builds nothing
  await press('ArrowDown', 1);
  await press('ArrowDown', 2);
  await list(page).evaluate((el) => {
    window.seen = [];
    window.watch = new MutationObserver((all) => window.seen.push(...all));
    window.watch.observe(el, { subtree: true, childList: true, attributes: true, characterData: true });
  });
  await press('ArrowDown', 3);
  const seen = await page.evaluate(() => [...window.seen, ...window.watch.takeRecords()]
    .map((m) => `${m.type} ${m.target.dataset?.testid === 'scheme-list' ? 'scheme-list' : m.target.id} ${m.attributeName}`));
  expect([...new Set(seen)].sort()).toEqual([`attributes scheme-list aria-activedescendant`,
    `attributes scheme-opt-${ids[2]} aria-selected`, `attributes scheme-opt-${ids[3]} aria-selected`].sort());

  // with the selection outside the list, the arrows start at an end of it
  await filter(page, 'light').click();
  await row(page, 'e-ink').click();
  await filter(page, 'dark').click();
  await expect(rows(page)).toHaveCount(393);
  const dark = await rowIds(page);
  await list(page).focus();
  await press('ArrowDown', 0, dark);
  await filter(page, 'light').click();
  await list(page).focus();
  await expect(rows(page)).toHaveCount(109);
  const light = await rowIds(page);
  await press('ArrowUp', -1, light);

  // the search field moves the selection and keeps the focus
  await filter(page, 'all').click();
  await search(page).fill('tokyo night');
  await expect(rows(page)).toHaveCount(4);
  await page.keyboard.press('ArrowDown');
  await expect(selected(page)).toHaveAttribute('data-id', 'tokyo-night');
  await page.keyboard.press('ArrowDown');
  await expect(selected(page)).toHaveAttribute('data-id', 'tokyo-night-day');
  await page.keyboard.press('ArrowUp');
  await expect(selected(page)).toHaveAttribute('data-id', 'tokyo-night');
  await expect(search(page)).toBeFocused();
  const made = calls(page);
  await page.keyboard.press('Enter');
  await expect(list(page)).toBeFocused();
  await expect(dialog(page)).toBeVisible();
  expect(made).not.toContain('SaveSettings');
  // and Enter in the list saves what is previewed
  await page.keyboard.press('Enter');
  await expect(dialog(page)).toHaveCount(0);
  expect(await stored(page)).toMatchObject({ terminalScheme: 'tokyo-night', recentSchemes: ['tokyo-night'] });
});

test('the collection is fetched only when it is needed', async ({ page, app: server }) => {
  const asked = [];
  page.on('request', (r) => { if (CHUNK.test(r.url())) asked.push(r.url()); });
  await page.reload();
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');
  await openSettings(page);
  await expect(id(page, 'settings-panel-general')).toBeVisible();
  await expect(rows(page)).toHaveCount(0);
  expect(asked, 'auto needs no collection').toEqual([]);
  await settingsSection(page, 'appearance');
  await expect(row(page, 'adventure-time')).toHaveCount(1);
  expect(asked).toHaveLength(1);

  // a scheme of the collection is loaded at the start
  asked.length = 0;
  await preset(page, server.url, { terminalScheme: 'dracula' });
  await expect(app(page)).toHaveAttribute('data-scheme', 'dracula');
  expect(asked).toHaveLength(1);

  // an id this version does not know
  await preset(page, server.url, { terminalScheme: 'from-a-newer-app' });
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-mocha');

  // the automatic one follows the system, whatever the theme is
  await preset(page, server.url, { terminalScheme: 'auto', theme: 'mocha' });
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-latte');
  await expect(app(page)).toHaveAttribute('data-theme', 'mocha');

  // a collection that does not arrive
  await page.route(CHUNK, (route) => route.abort());
  await preset(page, server.url, { terminalScheme: 'dracula' });
  await expect(id(page, 'toast')).toContainText('Could not load the colour schemes; the automatic one is used.');
  await expect(app(page)).toHaveAttribute('data-scheme', 'sshdeck-latte');
});

test('a refused scheme value brings up its control', async ({ page }) => {
  let field = '';
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.SaveSettings"')
    ? route.fulfill({ status: 422, contentType: 'text/plain', body: `[E_INVALID] ${field}: refused` })
    : route.fallback()));
  await openPicker(page);
  for (const [name, control] of [['terminalScheme', 'scheme-list'], ['recentSchemes', 'scheme-list'],
    ['customSchemes', 'scheme-edit']]) {
    field = name;
    await settingsSection(page, 'general');
    await id(page, 'settings-save').click();
    await expect(dialog(page)).toHaveAttribute('data-section', 'appearance');
    await expect(id(page, control), name).toBeFocused();
    await expect(id(page, 'form-error')).toContainText('refused');
  }
});

test('an open terminal of the automatic scheme follows the system', async ({ page }, info) => {
  test.skip(isPhone(info), 'the same on every layout');
  const n = await connect(page);
  for (const [system, background] of [['dark', '#1e1e2e'], ['light', '#eff1f5'], ['dark', '#1e1e2e']]) {
    await page.emulateMedia({ colorScheme: system });
    await expect.poll(async () => (await termTheme(page, n)).background, system).toBe(background);
  }
});

test('a save while the collection is loading or missing keeps the scheme and the recents',
  async ({ page, app: server }, info) => {
    test.skip(isPhone(info), 'the same on every layout');
    const saveScrollback = async (value) => {
      await settingsSection(page, 'general');
      await id(page, 's-scrollback').fill(value);
      await id(page, 'settings-save').click();
      await expect(dialog(page)).toHaveCount(0);
    };

    // still loading: the request is never answered
    await page.route(CHUNK, () => {});
    const own = { terminalScheme: 'sshdeck-frappe', recentSchemes: ['sshdeck-frappe', 'dracula'] };
    await preset(page, server.url, own);
    await openSettings(page, 'appearance');
    await expect(id(page, 'scheme-loading')).toBeVisible();
    await saveScrollback('4000');
    expect(await stored(page)).toMatchObject({ ...own, scrollback: 4000 });

    // it failed: the stored scheme is one of the collection
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await page.route(CHUNK, (route) => route.abort());
    const kitty = { terminalScheme: 'dracula', recentSchemes: ['dracula', 'adventure-time'] };
    await preset(page, server.url, kitty);
    await openSettings(page, 'appearance');
    await expect(row(page, 'sshdeck-latte')).toHaveCount(1);
    await expect(row(page, 'dracula')).toHaveCount(0);
    await saveScrollback('3000');
    expect(await stored(page)).toMatchObject({ ...kitty, scrollback: 3000 });
  });

test('on a phone the picker is one column that fingers can use', async ({ page }, info) => {
  test.skip(!isPhone(info), 'phone layout');
  await openPicker(page);
  await dialog(page).evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));
  expect(await panel(page).evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);

  const filters = [];
  for (const name of ['all', 'dark', 'light', 'recent', 'custom']) filters.push(await filter(page, name).boundingBox());
  for (const b of filters) {
    expect(Math.abs(b.y - filters[0].y), 'one row').toBeLessThan(1);
    expect(b.height).toBeGreaterThanOrEqual(43.5);
  }
  await expect(id(page, 'scheme-filters')).toHaveCSS('overflow-x', 'auto');
  const [field, frame, box] = [await search(page).boundingBox(), await id(page, 'scheme-panel').boundingBox(),
    await list(page).boundingBox()];
  expect(field.height).toBeGreaterThanOrEqual(43.5);
  expect(field.width).toBeGreaterThan(0.9 * frame.width);
  expect(box.height).toBeGreaterThan(236);
  expect(box.height).toBeLessThan(244);
  expect((await row(page, 'auto').boundingBox()).height).toBeGreaterThanOrEqual(47.5);

  await list(page).scrollIntoViewIfNeeded();
  const before = await panel(page).evaluate((el) => el.scrollTop);
  const at = await list(page).boundingBox();
  const cdp = await page.context().newCDPSession(page);
  // a finger moving up: Input.synthesizeScrollGesture scrolls nothing in headless Chrome
  const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
  const from = { x: at.x + at.width / 2, y: at.y + at.height - 30 };
  await touch('touchStart', from);
  for (let dy = 10; dy <= 150; dy += 10) await touch('touchMove', { x: from.x, y: from.y - dy });
  await touch('touchEnd');
  await expect.poll(() => list(page).evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
  expect(await panel(page).evaluate((el) => el.scrollTop)).toBe(before);
  await expect(selected(page), 'a swipe selects nothing').toHaveAttribute('data-id', 'auto');
});
