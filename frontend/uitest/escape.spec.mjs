// The Escape that closes something is consumed. WebKitGTK would otherwise
// hand its keypress to the terminal that has just taken the focus; Chrome sends
// none, so this checks the cause.
import { test, expect, id, row, addMenu, rowAction, connect, openSettings, isPhone } from './fixtures.mjs';

test('escape closes dialogs, help and the drawer without passing the key on', async ({ page }, info) => {
  test.skip(isPhone(info), 'a keyboard: the drawer is checked at phone width');
  await connect(page);
  await page.evaluate(() => window.addEventListener('keydown', (e) => { window.lastKey = e; }, true));
  const escape = async (focused) => {
    await expect.poll(() => focused.evaluate((el) => el.contains(document.activeElement))).toBe(true);
    await page.evaluate(() => { window.lastKey = null; });
    await page.keyboard.press('Escape');
  };
  const consumed = () => page.evaluate(() => [window.lastKey?.key, window.lastKey?.defaultPrevented]);

  await openSettings(page);
  await escape(id(page, 'dlg-settings'));
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  expect(await consumed(), 'settings').toEqual(['Escape', true]);

  await rowAction(page, row(page, 'lab/echo'), 'act-delete');
  await escape(id(page, 'dlg-confirm'));
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
  expect(await consumed(), 'confirm').toEqual(['Escape', true]);

  await addMenu(page, 'menu-add-session');
  await id(page, 'help-command').click();
  await escape(id(page, 'dlg-help'));
  await expect(id(page, 'dlg-help')).toHaveCount(0);
  await expect(id(page, 'dlg-session')).toBeVisible(); // only the help
  expect(await consumed(), 'help').toEqual(['Escape', true]);
  await id(page, 'form-cancel').click();

  await page.setViewportSize({ width: 393, height: 800 });
  await expect(id(page, 'app')).toHaveAttribute('data-layout', 'phone');
  await id(page, 'btn-drawer').click();
  await expect(id(page, 'sidebar')).toBeInViewport({ ratio: 0.9 });
  await id(page, 'search').click();
  await escape(id(page, 'sidebar'));
  await expect(id(page, 'sidebar')).not.toBeInViewport();
  expect(await consumed(), 'drawer').toEqual(['Escape', true]);
});
