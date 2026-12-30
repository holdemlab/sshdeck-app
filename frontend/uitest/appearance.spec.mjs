// The Appearance section of the settings: its blocks, the icons of the dialog
// and its size.
import { test, expect, id, load, openSettings, settingsSection, isPhone } from './fixtures.mjs';

const dialog = (page) => id(page, 'dlg-settings');
const panel = (page) => id(page, 'settings-panel-appearance');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);

// The dialog rises into place when it opens: measure once it stands still.
const settled = (page) => dialog(page).evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));

for (const [lang, titles, auto, light, dark, label] of [
  ['en', ['App theme', 'Terminal font', 'Terminal colour scheme'], 'Automatic', 'Light', 'Dark', 'Interface theme preset'],
  ['uk', ['Тема застосунку', 'Шрифт термінала', 'Кольорова схема термінала'], 'Автоматично', 'Світла', 'Темна', 'Пресет теми інтерфейсу'],
]) {
  test(`${lang}: the section has a block for the theme, the font and the colour scheme`, async ({ page, app }) => {
    const { settings } = await api(page, 'boot', 'en-US');
    await api(page, 'saveSettings', { ...settings, language: lang }, 'en-US');
    await load(page, app.url);
    await openSettings(page, 'appearance');
    const blocks = panel(page).locator('section.appearance-block');
    await expect(blocks).toHaveCount(3);
    await expect(blocks.locator('.block-head h3')).toHaveText(titles);
    for (const i of [0, 1, 2]) await expect(blocks.nth(i).locator('.block-head .toolbar')).toHaveCount(1);
    await expect(blocks.nth(0).getByTestId('s-theme')).toBeVisible();
    await expect(blocks.nth(1).getByTestId('s-font')).toBeVisible();
    await expect(blocks.nth(1).getByTestId('s-font-size')).toBeVisible();
    await expect(blocks.nth(1).getByTestId('s-font-size')).toHaveAttribute('type', 'number');
    await expect(id(page, 's-theme')).toHaveAccessibleName(label);
    expect(await id(page, 's-theme').locator('option')
      .evaluateAll((all) => all.map((o) => [o.value, o.textContent.trim()]))).toEqual([['auto', auto],
      ['latte', `Latte (${light})`], ['frappe', `Frappé (${dark})`],
      ['macchiato', `Macchiato (${dark})`], ['mocha', `Mocha (${dark})`]]);
  });
}

test('the font and its size share a row, and on a phone a column', async ({ page }, info) => {
  await openSettings(page, 'appearance');
  await settled(page);
  const font = await id(page, 's-font').boundingBox();
  const size = await id(page, 's-font-size').boundingBox();
  if (isPhone(info)) {
    expect(size.y, 'the size is below the font').toBeGreaterThanOrEqual(font.y + font.height);
    expect(Math.abs(size.x - font.x)).toBeLessThan(2);
  } else {
    expect(Math.abs(size.y - font.y), 'one row').toBeLessThan(2);
    expect(size.x).toBeGreaterThan(font.x + font.width);
    expect(font.width, 'the font is the wide one').toBeGreaterThan(2 * size.width);
  }
});

test('every tab and the title have an icon, the selected tab in the accent colour', async ({ page }) => {
  const settingsIcon = await id(page, 'btn-settings').locator('svg.icon path').getAttribute('d');
  await openSettings(page);
  // a probe element turns the variable into the form computed styles have
  const accent = await page.evaluate(() => {
    const probe = document.body.appendChild(document.createElement('i'));
    probe.style.color = 'var(--mauve)';
    const { color } = getComputedStyle(probe);
    probe.remove();
    return color;
  });
  const title = dialog(page).getByRole('heading', { name: 'Settings', exact: true });
  await expect(title.locator(':scope > :first-child')).toHaveClass('icon');
  await expect(title.locator('svg.icon')).toHaveCSS('color', accent);

  const tabs = id(page, 'settings-nav').getByRole('tab');
  await expect(tabs).toHaveCount(7);
  for (const tab of await tabs.all()) await expect(tab.locator(':scope > :first-child')).toHaveClass('icon');
  const shapes = await dialog(page).locator('h2 svg.icon path, [role=tab] svg.icon path')
    .evaluateAll((all) => all.map((p) => p.getAttribute('d')));
  expect(shapes).toHaveLength(8);
  for (const d of shapes) expect(d, 'a drawn path').toMatch(/^M/);
  expect(new Set(shapes).size, 'each its own').toBe(8);
  expect(shapes[1], 'General has the icon of the settings button').toBe(settingsIcon);

  for (const name of ['general', 'appearance']) {
    await settingsSection(page, name);
    await expect(id(page, `settings-tab-${name}`).locator('svg.icon')).toHaveCSS('color', accent);
    await expect(id(page, 'settings-tab-about').locator('svg.icon')).not.toHaveCSS('color', accent);
  }
});

test('the dialog is 950 by 805, and never larger than the window', async ({ page }, info) => {
  test.skip(isPhone(info), 'a phone has the full screen');
  await page.setViewportSize({ width: 1280, height: 1000 });
  await openSettings(page);
  await settled(page);
  const full = await dialog(page).boundingBox();
  expect(full.width).toBeCloseTo(950, 0);
  expect(full.height).toBeCloseTo(805, 0);

  await page.setViewportSize({ width: 900, height: 600 });
  // the page takes the new height on the resize event of the visual viewport
  await expect.poll(async () => {
    const b = await dialog(page).boundingBox();
    return b.y + b.height;
  }).toBeLessThanOrEqual(600);
  const box = await dialog(page).boundingBox();
  expect(box.width).toBeGreaterThan(720);
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(900);
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.y + box.height).toBeLessThanOrEqual(600);
  await expect(id(page, 'settings-save')).toBeInViewport({ ratio: 1 });
});
