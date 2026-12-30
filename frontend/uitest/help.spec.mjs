// The help dialogs of the tunnel and command fields, and the user guide.
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, addMenu, connect, sessionAction, openSettings, settingsSection, activeTab, visible,
  isPhone } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

const TOPICS = {
  tunnels: { title: 'Tunnels: how to set them up', uk: 'Тунелі: як налаштувати', example: 'L 8080:localhost:80' },
  command: { title: 'Command instead of a shell', uk: 'Команда замість оболонки', example: 'tmux new -A -s main' },
};
const help = (page) => id(page, 'dlg-help');
const closeButton = (page) => help(page).getByRole('button', { name: messages.en['common.close'], exact: true }).first();
const focusInside = (page) => expect.poll(() => help(page).evaluate((el) => el.contains(document.activeElement))).toBe(true);
const CLOSERS = [
  (page) => page.keyboard.press('Escape'),
  (page) => closeButton(page).click(),
  (page) => id(page, 'help-close').click(),
];

async function show(page, info, topic) {
  const button = id(page, `help-${topic}`);
  await expect(button).toHaveAttribute('aria-label', /\S/);
  if (isPhone(info)) {
    const box = await button.boundingBox();
    expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(43.5);
  }
  await button.click();
  await expect(help(page)).toHaveAttribute('data-topic', topic);
  await expect(help(page).getByRole('heading', { name: TOPICS[topic].title }).first()).toBeVisible();
  await expect(help(page)).toContainText(TOPICS[topic].example);
}

// On a phone nothing is wider than the screen, and the long text scrolls.
async function expectFits(page) {
  expect(await help(page).evaluate((dlg) => [dlg, ...dlg.querySelectorAll('*')]
    .filter((el) => el.checkVisibility())
    .filter((el) => {
      const r = el.getBoundingClientRect();
      return r.left < -0.5 || r.right > innerWidth + 0.5 || (el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1);
    })
    .map((el) => `${el.tagName} ${el.className}: ${el.textContent.slice(0, 40)}`)), 'wider than the screen').toEqual([]);
  expect(await help(page).evaluate((dlg) => [dlg, ...dlg.querySelectorAll('*')].some((el) => {
    el.scrollTop = 100;
    return el.scrollTop > 0;
  })), 'the text scrolls').toBe(true);
}

test('help opens over the session form and leaves its text alone', async ({ page }, info) => {
  await addMenu(page, 'menu-add-session');
  const typed = { 'f-name': 'kept name', 'f-host': 'kept.example', 'f-command': 'kept command', 'f-forwards': 'L 1:kept:2' };
  for (const [field, text] of Object.entries(typed)) await id(page, field).fill(text);
  for (const topic of Object.keys(TOPICS)) {
    for (const closeIt of CLOSERS) {
      await show(page, info, topic);
      await focusInside(page);
      if (isPhone(info)) await expectFits(page);
      await closeIt(page);
      await expect(help(page)).toHaveCount(0);
      await expect(id(page, `help-${topic}`)).toBeFocused();
    }
  }
  await expect(id(page, 'dlg-session')).toBeVisible();
  for (const [field, text] of Object.entries(typed)) await expect(id(page, field)).toHaveValue(text);
});

test('help of the tunnels panel', async ({ page }, info) => {
  await connect(page);
  await sessionAction(page, info, 'btn-tunnels');
  await id(page, 'f-tunnel').fill('L 1:kept:2');
  await show(page, info, 'tunnels');
  if (isPhone(info)) await expectFits(page);
  await id(page, 'help-close').click();
  await expect(help(page)).toHaveCount(0);
  await expect(id(page, 'help-tunnels')).toBeFocused();
  await expect(id(page, 'f-tunnel')).toHaveValue('L 1:kept:2');
});

test('help speaks the language of the interface', async ({ page }) => {
  await openSettings(page);
  await id(page, 's-language').selectOption('uk');
  await id(page, 'settings-save').click();
  await expect(id(page, 'app')).toHaveAttribute('data-lang', 'uk');
  await addMenu(page, 'menu-add-session');
  for (const [topic, { uk }] of Object.entries(TOPICS)) {
    await id(page, `help-${topic}`).click();
    await expect(help(page)).toContainText(uk);
    await id(page, 'help-close').click();
    await expect(help(page)).toHaveCount(0);
  }
});

// A session that connects behind the help must not take the keyboard.
test('a reconnect behind the help leaves the focus in it', async ({ page }, info) => {
  test.skip(isPhone(info), 'a phone focuses the terminal only on a tap');
  await connect(page);
  await sessionAction(page, info, 'btn-disconnect');
  await expect(activeTab(page)).toHaveAttribute('data-state', 'closed');
  await sessionAction(page, info, 'btn-tunnels');
  await id(page, 'help-tunnels').click();
  await focusInside(page);
  await visible(page, 'btn-reconnect').evaluate((el) => el.click()); // behind the dialog
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  expect(await help(page).evaluate((el) => el.contains(document.activeElement))).toBe(true);
  await page.keyboard.press('Escape');
  await expect(help(page)).toHaveCount(0);
});

// ---- the user guide ----------------------------------------------------------

async function expectGuide(page, info, title = 'User guide') {
  await expect(help(page)).toHaveAttribute('data-topic', 'guide');
  await expect(help(page).getByRole('heading', { name: title, exact: true })).toBeVisible();
  await focusInside(page);
  if (isPhone(info)) await expectFits(page);
}

const BACK = (page) => page.evaluate(() => window.sshdeckBack());

test('the guide opens over the About section and every way out returns to its button', async ({ page }, info) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('19');
  await settingsSection(page, 'about');
  for (const closeIt of [...CLOSERS, BACK]) {
    await id(page, 'about-guide').click();
    await expectGuide(page, info);
    await closeIt(page);
    await expect(help(page)).toHaveCount(0);
    await expect(id(page, 'about-guide')).toBeFocused();
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
  }
  await settingsSection(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('19');
});

test('the guide opens from the welcome screen', async ({ page }, info) => {
  const button = id(page, 'welcome-guide');
  await expect(button).toHaveText('User guide');
  await expect(id(page, 'welcome').locator('.welcome-actions button').last()).toHaveAttribute('data-testid', 'welcome-guide');
  for (const closeIt of [...CLOSERS, BACK]) {
    await button.click();
    await expectGuide(page, info);
    await closeIt(page);
    await expect(help(page)).toHaveCount(0);
    await expect(button).toBeFocused();
  }
});

test('the guide is there when the sessions cannot be read', async ({ page, app }, info) => {
  await writeFile(path.join(app.data, 'sessions.yaml'), 'folders: [unclosed', { mode: 0o600 });
  await load(page, app.url);
  await expect(id(page, 'welcome-add')).toHaveCount(0);
  await id(page, 'welcome-guide').click();
  await expectGuide(page, info);
});

test('the guide of a Linux build says what Linux has, in the language of the interface', async ({ page }) => {
  const heading = (name) => help(page).getByRole('heading', { name, exact: true });
  await id(page, 'welcome-guide').click();
  for (const name of ['Sessions and folders', 'Tray icon']) await expect(heading(name)).toHaveCount(1);
  for (const name of ['Extra keys', 'In the background']) await expect(heading(name)).toHaveCount(0);
  await expect(help(page).locator('h3')).toHaveCount(10);
  await id(page, 'help-close').click();

  await openSettings(page);
  await id(page, 's-language').selectOption('uk');
  await id(page, 'settings-save').click();
  await expect(id(page, 'app')).toHaveAttribute('data-lang', 'uk');
  await openSettings(page, 'about');
  await id(page, 'about-guide').click();
  await expect(heading('Інструкція з використання')).toBeVisible();
  await expect(heading('Значок у треї')).toHaveCount(1);
  await expect(heading('Додаткові клавіші')).toHaveCount(0);
});
