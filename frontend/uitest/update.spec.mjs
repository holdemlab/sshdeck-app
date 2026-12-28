// Updating from the About section. The server build has a fake updater, set by
// the "update" option: installing writes a line into app.opened instead of
// replacing anything.
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, openSettings, settingsSection, calls, confirm, addMenu, open, prompt, isPhone } from './fixtures.mjs';
import { messages } from '../src/i18n.js';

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
const NOTICE = {
  en: { badge: 'An update is available', tray: 'Version v0.2.0 is available. See Settings, About.',
    setting: 'Check for updates when sshdeck starts' },
  uk: { badge: 'Доступне оновлення', tray: 'Доступна версія v0.2.0. Дивіться «Налаштування», «Про програму».',
    setting: 'Перевіряти оновлення під час запуску sshdeck' },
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

const badge = (page) => id(page, 'update-badge');
const requestUpdate = (page) => page.evaluate(() => window.sshdeckDebug.requestUpdate());
const toasts = (page) => id(page, 'toast');

// reloaded opens the page again, waits for the answer to its start check and
// returns the calls it makes.
async function reloaded(page, app) {
  await page.goto('about:blank'); // the page before may be about to ask too
  const made = calls(page);
  const answer = page.waitForResponse((r) => isCall(r, 'AutoCheckUpdate'));
  await load(page, app.url);
  await answer;
  return made;
}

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

test('a build that cannot update offers nothing', async ({ page, app }) => {
  const made = calls(page);
  await load(page, app.url);
  expect((await api(page, 'boot', 'en-US')).canUpdate).toBe(false);
  await openSettings(page, 'about');
  await expect(id(page, 'about-version')).toBeVisible();
  for (const testid of IDS) await expect(id(page, testid)).toHaveCount(0);
  await expect(id(page, 's-check-updates')).toHaveCount(0);
  await expect(badge(page)).toHaveCount(0);
  await expect(toasts(page)).toHaveCount(0);
  expect(count(made, 'AutoCheckUpdate')).toBe(0);
});

test.describe('a copy that can replace itself', () => {
  test.use({ update: 'self:0.2.0' });

  // Red if the page does not ask at its start, asks twice or says more than the
  // badge and what About shows.
  test('a newer version found at start is marked and waits in About', async ({ page, app }) => {
    const made = await reloaded(page, app);
    await expect(badge(page)).toHaveCount(1);
    await expect(badge(page)).toHaveAttribute('role', 'img');
    await expect(badge(page)).toHaveAttribute('aria-label', NOTICE.en.badge);
    await expect(id(page, 'btn-settings').getByTestId('update-badge')).toHaveCount(1);
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await openSettings(page, 'about');
    await expect(status(page)).toHaveText(EN.available);
    await expect(id(page, 'about-update-install')).toBeEnabled();
    await expect(toasts(page)).toHaveCount(0);
    expect(count(made, 'AutoCheckUpdate')).toBe(1);
    expect(count(made, 'CheckUpdate')).toBe(0);
    expect(count(made, 'InstallUpdate')).toBe(0);
    expect(await opened(app)).toBe('');
  });

  test('the page does not wait for the start check, and a failure says nothing', async ({ page, app }) => {
    const release = await held(page, 'AutoCheckUpdate');
    await load(page, app.url); // the answer is still held
    await openSettings(page, 'about');
    await expect(badge(page)).toHaveCount(0);
    release();
    await expect(badge(page)).toHaveCount(1);
    await expect(status(page)).toHaveText(EN.available);

    await page.unrouteAll({ behavior: 'wait' });
    await failing(page, 'AutoCheckUpdate');
    await reloaded(page, app);
    await openSettings(page, 'about');
    await expect(badge(page)).toHaveCount(0);
    await expect(status(page).filter({ hasText: /\S/ })).toHaveCount(0);
    await expect(toasts(page)).toHaveCount(0);
  });

  test('uk: the badge, the setting and the tray notice', async ({ page, app }) => {
    await speak(page, app, 'uk');
    await expect(badge(page)).toHaveAttribute('aria-label', NOTICE.uk.badge);
    await openSettings(page, 'general');
    await expect(id(page, 's-check-updates')).toHaveAccessibleName(NOTICE.uk.setting);
    await requestUpdate(page);
    await expect(toasts(page)).toContainText(NOTICE.uk.tray);
  });

  test('the start check is on by default, and unticking it is saved', async ({ page, app }) => {
    await openSettings(page, 'general');
    const box = id(page, 's-check-updates');
    await expect(box).toHaveAccessibleName(NOTICE.en.setting);
    await expect(box).toBeChecked();
    await box.uncheck();
    await id(page, 'settings-save').click();
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await expect.poll(() => readFile(path.join(app.data, 'settings.yaml'), 'utf8')).toContain('check_updates: false');
    await openSettings(page, 'general');
    await expect(box).not.toBeChecked();
  });

  test('the tray item opens About and asks before it installs', async ({ page, app }) => {
    await expect(badge(page)).toHaveCount(1);
    const made = calls(page);
    const dialog = id(page, 'dlg-confirm');
    await requestUpdate(page);
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
    await expect(dialog).toContainText(EN.confirmText);
    await requestUpdate(page); // a confirmation is open: only a notice
    await expect(toasts(page)).toContainText(NOTICE.en.tray);
    await expect(dialog).toHaveCount(1);
    await id(page, 'confirm-cancel').click();
    await expect(dialog).toHaveCount(0);
    await expect(status(page)).toHaveText(EN.available);
    expect(count(made, 'InstallUpdate')).toBe(0);
    expect(await opened(app)).toBe('');

    await page.keyboard.press('Escape');
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await requestUpdate(page);
    await confirm(page);
    await expect(status(page)).toHaveText(EN.restarting);
    await expect.poll(() => opened(app)).toBe('update 0.2.0\n');
    expect(count(made, 'InstallUpdate')).toBe(1);
  });

  test('the tray item leaves an open form or question alone', async ({ page, app }) => {
    await expect(badge(page)).toHaveCount(1);
    const made = calls(page);
    await addMenu(page, 'menu-add-session');
    const form = id(page, 'dlg-session');
    await form.locator('input').first().fill('unsaved');
    await requestUpdate(page);
    await expect(toasts(page)).toContainText(NOTICE.en.tray);
    await expect(form.locator('input').first()).toHaveValue('unsaved');
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);

    await load(page, app.url);
    await expect(badge(page)).toHaveCount(1);
    await open(page, 'lab/echo');
    await expect(prompt(page)).toBeVisible();
    await requestUpdate(page);
    await expect(toasts(page)).toContainText(NOTICE.en.tray);
    await expect(prompt(page)).toBeVisible();
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    expect(count(made, 'InstallUpdate')).toBe(0);
    await id(page, 'prompt-cancel').click();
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
    await expect(badge(page)).toHaveCount(0); // what was known is cleared
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
  });

  test('the tray item opens About without a question once a check has failed', async ({ page }) => {
    await expect(badge(page)).toHaveCount(1);
    await failing(page, 'CheckUpdate');
    await openSettings(page, 'about');
    await check(page);
    await expect(badge(page)).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    const made = calls(page);
    await requestUpdate(page);
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);
    expect(count(made, 'InstallUpdate')).toBe(0);

    await page.keyboard.press('Escape');
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await addMenu(page, 'menu-add-session');
    const before = await toasts(page).count(); // the failed check's own
    await requestUpdate(page);
    await expect(toasts(page)).toHaveCount(before + 1);
    await expect(id(page, 'dlg-session')).toBeVisible();
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
  });

  // Red if the dot is lost with the list collapsed, or shows twice.
  test('a collapsed list keeps the dot, on the button that brings it back', async ({ page }, testInfo) => {
    test.skip(isPhone(testInfo), 'a phone does not collapse the list');
    const toggle = id(page, 'btn-sidebar-toggle');
    await expect(badge(page)).toHaveCount(1);
    await expect(toggle).not.toHaveAccessibleName(new RegExp(NOTICE.en.badge));
    await toggle.click();
    await expect(id(page, 'btn-settings')).toHaveCount(0);
    await expect(badge(page)).toHaveCount(1);
    await expect(toggle.getByTestId('update-badge')).toBeVisible();
    for (const text of [messages.en['sidebar.expand'], NOTICE.en.badge]) {
      await expect(toggle).toHaveAccessibleName(new RegExp(text));
    }
    await toggle.click();
    await expect(id(page, 'btn-settings').getByTestId('update-badge')).toHaveCount(1);
    await expect(badge(page)).toHaveCount(1);
  });

  // Red if a refused update is told as a session still being connected.
  for (const [lang, own, session] of [['en', /update/i, /session/i], ['uk', /оновл/i, /сесі/i]]) {
    test(`${lang}: a running update operation has a text of its own`, async ({ page, app }) => {
      if (lang === 'uk') await speak(page, app, lang);
      await page.route('**/wails/runtime', (route) => (isCall(route, 'CheckUpdate') || isCall(route, 'InstallUpdate')
        ? route.fulfill({ status: 500, body: '[E_BUSY] an update operation is already running' }) : route.fallback()));
      await openSettings(page, 'about');
      for (const [n, button] of ['about-update-check', 'about-update-install'].entries()) {
        if (n === 1) {
          await load(page, app.url); // the start check brings the offer back
          await openSettings(page, 'about');
        }
        await id(page, button).click();
        if (n === 1) await confirm(page);
        await expect(toasts(page)).toHaveText(own);
        await expect(toasts(page)).not.toHaveText(session);
      }
    });
  }

  test('checking saves nothing and is no unsaved change', async ({ page }) => {
    await openSettings(page, 'about');
    const made = calls(page);
    await check(page);
    await expect.poll(() => count(made, 'CheckUpdate')).toBe(1);
    await expect(id(page, 'about-update-check')).toBeEnabled();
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

  test('is marked at start, and the tray item only shows About', async ({ page }) => {
    await expect(badge(page)).toHaveCount(1);
    const made = calls(page);
    await requestUpdate(page);
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
    await expect(status(page)).toContainText(EN.manual);
    await expect(id(page, 'about-update-open')).toBeEnabled();
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);
    expect(count(made, 'InstallUpdate')).toBe(0);
    expect(count(made, 'OpenRelease')).toBe(0);
  });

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

  test('the start check marks nothing, and the tray event only shows About', async ({ page, app }) => {
    const made = await reloaded(page, app);
    await expect(badge(page)).toHaveCount(0);
    await requestUpdate(page);
    await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
    await expect(id(page, 'dlg-confirm')).toHaveCount(0);
    await expect(id(page, 'about-update-check')).toBeEnabled();
    await expect(status(page).filter({ hasText: /\S/ })).toHaveCount(0);
    await expect(id(page, 'about-update-install')).toHaveCount(0);
    await expect(toasts(page)).toHaveCount(0);
    expect(count(made, 'AutoCheckUpdate')).toBe(1);
    expect(count(made, 'CheckUpdate')).toBe(0);
  });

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

test.describe('the start check turned off', () => {
  test.use({ update: 'self:0.2.0', settings: 'check_updates: false\n' });

  test('marks nothing until a manual check', async ({ page, app }) => {
    await reloaded(page, app);
    await expect(badge(page)).toHaveCount(0);
    await openSettings(page, 'general');
    await expect(id(page, 's-check-updates')).not.toBeChecked();
    await settingsSection(page, 'about');
    await expect(status(page).filter({ hasText: /\S/ })).toHaveCount(0);
    await check(page);
    await expect(status(page)).toHaveText(EN.available);
    await expect(badge(page)).toHaveCount(1);
    // the answer outlives the dialog
    await page.keyboard.press('Escape');
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await openSettings(page, 'about');
    await expect(status(page)).toHaveText(EN.available);
  });
});
