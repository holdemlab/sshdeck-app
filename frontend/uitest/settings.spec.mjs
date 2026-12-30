import { test, expect, id, sidebar, row, rowAction, connect, prompt, askThenConfirm, openSettings as openDialog,
  settingsSection } from './fixtures.mjs';

async function openSettings(page) {
  if (!(await id(page, 'dlg-settings').isVisible())) await openDialog(page);
}

const fontSize = (page) => page.locator('.xterm-rows').first().evaluate((el) => getComputedStyle(el).fontSize);
const base = (page) => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--base').trim());

test('language, theme and font size apply at once and survive a reload', async ({ page }) => {
  await connect(page);
  await expect.poll(() => fontSize(page)).toBe('14px');
  expect(await base(page)).toBe('#1e1e2e');

  await openSettings(page);
  await settingsSection(page, 'connection');
  await expect(id(page, 's-agent')).toBeVisible();
  await settingsSection(page, 'general');
  await id(page, 's-language').selectOption('uk');
  await settingsSection(page, 'appearance');
  await id(page, 's-theme').selectOption('latte');
  await id(page, 's-font-size').fill('20');
  await id(page, 'settings-save').click();
  await expect(id(page, 'app')).toHaveAttribute('data-lang', 'uk');
  await expect(id(page, 'app')).toHaveAttribute('data-theme', 'latte');
  await expect.poll(() => base(page)).toBe('#eff1f5');
  await expect.poll(() => fontSize(page)).toBe('20px');
  await openSettings(page);
  await expect(id(page, 'settings-save')).toHaveText('Зберегти');

  await page.reload();
  await expect(id(page, 'app')).toHaveAttribute('data-lang', 'uk');
  await expect(id(page, 'app')).toHaveAttribute('data-theme', 'latte');
  await expect.poll(() => fontSize(page)).toBe('20px');
});

test('forgets passwords and known hosts', async ({ page }) => {
  await connect(page);
  await openSettings(page);
  await settingsSection(page, 'security');
  await id(page, 's-forget-secrets').click();
  await settingsSection(page, 'hosts');
  await expect(id(page, 'known-host-row')).toHaveCount(1);
  await askThenConfirm(page, id(page, 'known-host-forget'), id(page, 'known-host-row'));
  await page.reload();
  await sidebar(page);
  await rowAction(page, row(page, 'lab/echo'), 'act-connect-new');
  await expect(prompt(page)).toHaveAttribute('data-kind', 'hostkey');
  await id(page, 'prompt-ok').click();
  await expect(prompt(page)).toHaveAttribute('data-kind', 'secret');
});

test('the status bar icons follow the theme', async ({ page }) => {
  const sent = [];
  page.on('request', (request) => {
    if (!request.url().endsWith('/wails/runtime')) return;
    const call = request.postDataJSON()?.args;
    if (call?.methodName?.endsWith('.Service.SetStatusBar')) sent.push(call.args[0]);
  });
  for (const [theme, darkIcons] of [['latte', true], ['mocha', false]]) {
    await openSettings(page);
    await settingsSection(page, 'appearance');
    await id(page, 's-theme').selectOption(theme);
    await id(page, 'settings-save').click();
    await expect(id(page, 'app')).toHaveAttribute('data-theme', theme);
    await expect.poll(() => sent.at(-1), theme).toBe(darkIcons);
  }
});

test('the local shell is chosen and remembered', async ({ page }) => {
  await openSettings(page);
  await settingsSection(page, 'connection');
  await expect(id(page, 's-shell')).toBeVisible();
  expect(await id(page, 's-shell').locator('option').evaluateAll((all) => all.map((o) => o.value)))
    .toEqual(['auto', 'bash', 'zsh', 'sh']);
  await id(page, 's-shell').selectOption('sh');
  await id(page, 'settings-save').click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  await page.reload();
  await openSettings(page);
  await settingsSection(page, 'connection');
  await expect(id(page, 's-shell')).toHaveValue('sh');
});
