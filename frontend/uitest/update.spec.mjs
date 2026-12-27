// Updating from the About section. The server build has a fake updater, set by
// the "update" option: installing writes a line into app.opened instead of
// replacing anything.
import { readFile } from 'node:fs/promises';
import { test, expect, id, load, openSettings, settingsSection, calls, confirm } from './fixtures.mjs';

const RELEASES = 'https://github.com/holdemlab/sshdeck-app/releases/latest';
const EN = {
  check: 'Check for updates', checking: 'Checking…', latest: 'This is the latest version.',
  available: 'Version v0.2.0 is available.',
  manual: 'This copy cannot update itself. Download the new version from the release page.',
  open: 'Open the release page', install: 'Install and restart', confirmTitle: 'Install the update?',
  confirmText: 'sshdeck will download v0.2.0, close every session and tunnel, and restart.',
  installing: 'Downloading and installing…', restarting: 'Restarting…',
  confirmTextPackage: 'sshdeck will download v0.2.0 and install it with the system\'s package manager, which asks for an '
    + 'administrator\'s password. Then every session and tunnel is closed and sshdeck restarts.',
};
const UK = {
  check: 'Перевірити оновлення', latest: 'Це найновіша версія.', available: 'Доступна версія v0.2.0.',
  manual: 'Ця копія не може оновити себе. Завантажте нову версію зі сторінки випуску.',
  open: 'Відкрити сторінку випуску', install: 'Встановити й перезапустити', confirmTitle: 'Встановити оновлення?',
  confirmText: 'sshdeck завантажить v0.2.0, закриє всі сесії й тунелі та перезапуститься.',
  confirmTextPackage: 'sshdeck завантажить v0.2.0 і встановить її системним менеджером пакетів, який запитає пароль '
    + 'адміністратора. Після цього всі сесії й тунелі буде закрито, а sshdeck перезапуститься.',
};
const IDS = ['about-update-check', 'about-update-status', 'about-update-install', 'about-update-open'];

const panel = (page) => id(page, 'settings-panel-about');
const opened = (app) => readFile(app.opened, 'utf8').catch(() => '');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const check = (page) => id(page, 'about-update-check').click();
const status = (page) => id(page, 'about-update-status');
const count = (made, name) => made.filter((m) => m === name).length;

async function speak(page, app, language) {
  await api(page, 'saveSettings', { ...(await api(page, 'boot', 'en-US')).settings, language }, 'en-US');
  await load(page, app.url);
}

const isCall = (route, method) => route.request().postData()?.includes(`.Service.${method}"`);

const failing = (page, method) => page.route('**/wails/runtime', (route) => (isCall(route, method)
  ? route.fulfill({ status: 500, body: 'update failed' }) : route.fallback()));

// held keeps the answers to a method back until the returned function is called.
async function held(page, method) {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  await page.route('**/wails/runtime', async (route) => {
    if (isCall(route, method)) await gate;
    await route.fallback();
  });
  return release;
}

test('a build that cannot update offers nothing', async ({ page }) => {
  expect((await api(page, 'boot', 'en-US')).canUpdate).toBe(false);
  await openSettings(page, 'about');
  await expect(id(page, 'about-version')).toBeVisible();
  for (const testid of IDS) await expect(id(page, testid)).toHaveCount(0);
});

test.describe('a copy that can replace itself', () => {
  test.use({ update: 'self:0.2.0' });

  test('nothing is checked until asked', async ({ page }) => {
    const made = calls(page);
    expect((await api(page, 'boot', 'en-US')).canUpdate).toBe(true);
    await openSettings(page, 'about');
    await expect(id(page, 'about-update-check')).toHaveText(EN.check);
    await expect(id(page, 'about-update-check')).toHaveAttribute('type', 'button');
    await expect(id(page, 'about-update-install')).toHaveCount(0);
    await expect(id(page, 'about-update-open')).toHaveCount(0);
    await expect(status(page).filter({ hasText: /\S/ })).toHaveCount(0);
    expect(count(made, 'CheckUpdate')).toBe(0);
  });

  test('checking is busy, then offers the version', async ({ page }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    const release = await held(page, 'CheckUpdate');
    await check(page);
    await expect(status(page)).toHaveText(EN.checking);
    await expect(id(page, 'about-update-check')).toBeDisabled();
    release();
    await expect(status(page)).toHaveText(EN.available);
    await expect(status(page)).toHaveAttribute('role', 'status');
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(id(page, 'about-update-install')).toHaveText(EN.install);
    await expect(id(page, 'about-update-install')).toHaveAttribute('type', 'button');
    await expect(id(page, 'about-update-open')).toHaveCount(0);
    expect(count(made, 'CheckUpdate')).toBe(1);
    expect(count(made, 'InstallUpdate')).toBe(0);

    // between the facts and the guide, and nothing that navigates or holds a value
    const ordered = await panel(page).evaluate((el) => {
      const nodes = ['dl', '[data-testid="about-update-check"]', '[data-testid="about-guide"]'].map((s) => el.querySelector(s));
      return nodes.slice(1).every((n, i) => nodes[i].compareDocumentPosition(n) === Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(ordered).toBe(true);
    await expect(panel(page).locator('a, [href], input, select, textarea')).toHaveCount(0);
    await expect(panel(page).locator('dt')).toHaveCount(3);
  });

  test('installing asks first, and cancel installs nothing', async ({ page, app }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await check(page);
    await id(page, 'about-update-install').click();
    const dialog = id(page, 'dlg-confirm');
    await expect(dialog).toContainText(EN.confirmTitle);
    await expect(dialog).toContainText(EN.confirmText);
    await expect(id(page, 'confirm-ok')).toHaveText(EN.install);
    await id(page, 'confirm-cancel').click();
    await expect(dialog).toHaveCount(0);
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toBeEnabled();
    expect(count(made, 'InstallUpdate')).toBe(0);
    expect(await opened(app)).toBe('');
  });

  test('a confirmed install runs once and says it restarts', async ({ page, app }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await check(page);
    const release = await held(page, 'InstallUpdate');
    await id(page, 'about-update-install').click();
    await confirm(page);
    await expect(status(page)).toHaveText(EN.installing);
    await expect(id(page, 'about-update-check')).toBeDisabled();
    await expect(id(page, 'about-update-install')).toBeDisabled();
    release();
    await expect(status(page)).toHaveText(EN.restarting);
    await expect.poll(() => opened(app)).toBe('update 0.2.0\n');
    expect(count(made, 'InstallUpdate')).toBe(1);
    expect(count(made, 'SaveSettings')).toBe(0);
  });

  test('a failed install is reported and can be tried again', async ({ page, app }) => {
    await failing(page, 'InstallUpdate');
    await openSettings(page, 'about');
    await check(page);
    await id(page, 'about-update-install').click();
    await confirm(page);
    await expect(id(page, 'toast')).toBeVisible();
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toBeEnabled();
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
    expect(await opened(app)).toBe('');
  });

  test('a failed check is reported, and About stays', async ({ page }) => {
    await failing(page, 'CheckUpdate');
    await openSettings(page, 'about');
    await check(page);
    await expect(id(page, 'toast')).toBeVisible();
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(status(page).filter({ hasText: /\S/ })).toHaveCount(0);
    await expect(id(page, 'about-update-install')).toHaveCount(0);
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
  });

  test('checking saves nothing and is no unsaved change', async ({ page }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await check(page);
    await expect(status(page)).toHaveText(EN.available);
    await id(page, 'about-update-check').press('Enter');
    await expect.poll(() => count(made, 'CheckUpdate')).toBe(2);
    await settingsSection(page, 'security');
    await id(page, 's-export').click();
    await expect(id(page, 'dlg-backup')).toBeVisible();
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);
    expect(count(made, 'SaveSettings')).toBe(0);
  });

  test('uk: the texts', async ({ page, app }) => {
    await speak(page, app, 'uk');
    await openSettings(page, 'about');
    await expect(id(page, 'about-update-check')).toHaveText(UK.check);
    await check(page);
    await expect(status(page)).toHaveText(UK.available);
    await expect(id(page, 'about-update-install')).toHaveText(UK.install);
    await id(page, 'about-update-install').click();
    await expect(id(page, 'dlg-confirm')).toContainText(UK.confirmTitle);
    await expect(id(page, 'dlg-confirm')).toContainText(UK.confirmText);
    await id(page, 'confirm-cancel').click();
  });
});

test.describe('a copy that cannot update itself', () => {
  test.use({ update: 'manual:0.2.0' });

  test('says so and opens the release page', async ({ page, app }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    const url = page.url();
    await check(page);
    await expect(status(page)).toContainText(EN.available);
    await expect(status(page)).toContainText(EN.manual);
    await expect(id(page, 'about-update-install')).toHaveCount(0);
    await expect(id(page, 'about-update-open')).toHaveText(EN.open);
    await expect(id(page, 'about-update-open')).toHaveAttribute('type', 'button');
    await id(page, 'about-update-open').click();
    await expect.poll(() => opened(app)).toBe(`${RELEASES}\n`);
    expect(count(made, 'OpenRelease')).toBe(1);
    expect(count(made, 'InstallUpdate')).toBe(0);
    expect(page.url()).toBe(url);
  });

  test('a page that cannot be opened is reported', async ({ page, app }) => {
    await failing(page, 'OpenRelease');
    await openSettings(page, 'about');
    await check(page);
    await id(page, 'about-update-open').click();
    await expect(id(page, 'toast')).toBeVisible();
    expect(await opened(app)).toBe('');
  });

  test('uk: the texts', async ({ page, app }) => {
    await speak(page, app, 'uk');
    await openSettings(page, 'about');
    await check(page);
    await expect(status(page)).toContainText(UK.available);
    await expect(status(page)).toContainText(UK.manual);
    await expect(id(page, 'about-update-open')).toHaveText(UK.open);
  });
});

// Asks, confirms and leaves the answer of the install to the caller.
async function install(page) {
  await check(page);
  await id(page, 'about-update-install').click();
  await confirm(page);
}

test.describe('a copy installed from a package', () => {
  test.use({ update: 'package:0.2.0' });

  test('offers the install and the release page', async ({ page, app }) => {
    await openSettings(page, 'about');
    await check(page);
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toHaveText(EN.install);
    await expect(id(page, 'about-update-open')).toHaveText(EN.open);
    await id(page, 'about-update-open').click();
    await expect.poll(() => opened(app)).toBe(`${RELEASES}\n`);
  });

  test('says that a password is asked for, then installs once', async ({ page, app }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await check(page);
    await id(page, 'about-update-install').click();
    await expect(id(page, 'dlg-confirm')).toContainText(EN.confirmTextPackage);
    const release = await held(page, 'InstallUpdate');
    await confirm(page);
    await expect(status(page)).toHaveText(EN.installing);
    await expect(id(page, 'about-update-install')).toBeDisabled();
    await expect(id(page, 'about-update-open')).toBeDisabled();
    release();
    await expect(status(page)).toHaveText(EN.restarting);
    await expect.poll(() => opened(app)).toBe('update 0.2.0\n');
    expect(count(made, 'InstallUpdate')).toBe(1);
  });

  test('uk: the confirmation', async ({ page, app }) => {
    await speak(page, app, 'uk');
    await openSettings(page, 'about');
    await check(page);
    await expect(id(page, 'about-update-open')).toHaveText(UK.open);
    await id(page, 'about-update-install').click();
    await expect(id(page, 'dlg-confirm')).toContainText(UK.confirmTextPackage);
    await id(page, 'confirm-cancel').click();
  });
});

test.describe('a dismissed password window', () => {
  test.use({ update: 'dismiss:0.2.0' });

  test('goes back to the offer without an error', async ({ page, app }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await install(page);
    await expect.poll(() => count(made, 'InstallUpdate')).toBe(1);
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toBeEnabled();
    await expect(id(page, 'about-update-open')).toBeEnabled();
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(id(page, 'toast')).toHaveCount(0);
    expect(count(made, 'InstallUpdate')).toBe(1);
    expect(await opened(app)).toBe('');
  });
});

test.describe('a package manager that fails', () => {
  test.use({ update: 'fail:0.2.0' });

  test('is reported, and the release page stays reachable', async ({ page, app }) => {
    await openSettings(page, 'about');
    await install(page);
    await expect(id(page, 'toast')).toBeVisible();
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toBeEnabled();
    expect(await opened(app)).toBe('');
    await id(page, 'about-update-open').click();
    await expect.poll(() => opened(app)).toBe(`${RELEASES}\n`);
  });
});

test.describe('the latest version', () => {
  test.use({ update: 'self:' });

  for (const [lang, text] of [['en', EN.latest], ['uk', UK.latest]]) {
    test(`${lang}: says so and offers nothing`, async ({ page, app }) => {
      await speak(page, app, lang);
      await openSettings(page, 'about');
      await check(page);
      await expect(status(page)).toHaveText(text);
      await expect(id(page, 'about-update-install')).toHaveCount(0);
      await expect(id(page, 'about-update-open')).toHaveCount(0);
    });
  }
});
