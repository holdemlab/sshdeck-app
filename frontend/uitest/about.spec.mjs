// The About section of the settings. The server build does not start a browser:
// it writes the address it would open into app.opened.
import { readFile } from 'node:fs/promises';
import { test, expect, id, load, openSettings, settingsSection, calls, isPhone } from './fixtures.mjs';

const URL_ = 'https://github.com/holdemlab/sshdeck-app';
const panel = (page) => id(page, 'settings-panel-about');
const opened = (app) => readFile(app.opened, 'utf8').catch(() => '');
const api = (page, method, ...args) => page.evaluate(([m, a]) => window.sshdeckDebug.api[m](...a), [method, args]);
const answered = (page) => page.waitForResponse((r) => r.request().postData()?.includes('.Service.OpenProject"'));

for (const [lang, t] of Object.entries({
  en: { terms: ['Developer', 'Version', 'GitHub'], open: 'Open in the browser', guide: 'User guide' },
  uk: { terms: ['Розробник', 'Версія', 'GitHub'], open: 'Відкрити в браузері', guide: 'Інструкція' },
})) {
  test(`${lang}: About shows the developer, the version and the address`, async ({ page, app }) => {
    await api(page, 'saveSettings', { ...(await api(page, 'boot', 'en-US')).settings, language: lang }, 'en-US');
    await load(page, app.url);
    await openSettings(page, 'about');
    await expect(panel(page).locator('dt')).toHaveText(t.terms);
    await expect(id(page, 'about-developer')).toHaveText('holdemlab');
    await expect(id(page, 'about-version')).toHaveText('v0.1.0');
    const link = panel(page).getByRole('link', { name: URL_, exact: true });
    await expect(link).toHaveAttribute('data-testid', 'about-link');
    await expect(link).toHaveText(URL_);
    await expect(link).toHaveAttribute('title', t.open);
    await expect(id(page, 'about-guide')).toHaveText(t.guide);
    for (const button of ['about-link', 'about-guide']) await expect(id(page, button)).toHaveAttribute('type', 'button');
    // nothing that navigates, and nothing to save
    await expect(panel(page).locator('a, [href], input, select, textarea')).toHaveCount(0);
    await expect(id(page, 'settings-save')).toHaveCount(1);
  });
}

test('the link has the app open the project address, and the page stays', async ({ page, app, context }, info) => {
  await openSettings(page, 'about');
  const url = page.url();
  const made = calls(page);
  if (isPhone(info)) expect((await id(page, 'about-link').boundingBox()).height).toBeGreaterThanOrEqual(43.5);
  const done = answered(page);
  await id(page, 'about-link').click();
  await done;
  await expect.poll(() => opened(app)).toBe(`${URL_}\n`);
  expect(made.filter((m) => m === 'OpenProject')).toHaveLength(1);
  expect(page.url()).toBe(url);
  expect(context.pages()).toHaveLength(1);
  await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
  await expect(id(page, 'toast')).toHaveCount(0);
});

test('an address that cannot be opened is reported, and About stays', async ({ page, app }) => {
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.OpenProject"')
    ? route.fulfill({ status: 500, body: 'no browser' }) : route.fallback()));
  await openSettings(page, 'about');
  await id(page, 'about-link').click();
  await expect(id(page, 'toast')).toBeVisible();
  await expect(id(page, 'dlg-settings')).toHaveAttribute('data-section', 'about');
  expect(await opened(app)).toBe('');
});

test('About saves nothing and loses nothing', async ({ page }) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('19');
  const made = calls(page);
  await settingsSection(page, 'about');
  const done = answered(page);
  await id(page, 'about-link').press('Enter');
  await done;
  await id(page, 'about-guide').press('Enter');
  await expect(id(page, 'dlg-help')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(id(page, 'dlg-help')).toHaveCount(0);
  await settingsSection(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('19');
  await id(page, 'dlg-settings').getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  expect(made).not.toContain('SaveSettings');
  await openSettings(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('14');
});

test('a visit to About is no unsaved change', async ({ page }) => {
  await openSettings(page, 'about');
  const done = answered(page);
  await id(page, 'about-link').click();
  await done;
  await settingsSection(page, 'security');
  await id(page, 's-export').click();
  await expect(id(page, 'dlg-backup')).toBeVisible();
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
});
