// A result of "Find file" opens in the editor of the machine, in a tab of its
// own, and quitting it brings the list back. The editor here is a script set in
// the settings: it prints how it was started and ends with the status typed.
import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, openSettings, visible, tabs, activeTab, overlay, sessionId, expectBuffer, write, isPhone, closeDrawer } from './fixtures.mjs';

const dialog = (page) => id(page, 'dlg-find');
const rows = (page) => id(page, 'ff-row');
const hit = (page, i) => rows(page).nth(i).getByRole('link');
const body = (page) => dialog(page).locator('.modal-body');
const shellTab = (page) => tabs(page).first();

// prepare makes files to find and the editor, sets it, and opens a local shell
// with the window showing what was found.
async function prepare(page, app) {
  const files = path.join(app.data, 'files');
  await mkdir(files);
  for (let i = 10; i < 50; i++) await writeFile(path.join(files, `f${i}.txt`), 'top\nneedle here\n');
  await mkdir(path.join(app.data, 'ed'));
  const editor = path.join(app.data, 'ed', 'nano');
  await writeFile(editor, '#!/bin/sh\necho "editing $*"\nIFS= read -r x\nexit ${x:-0}\n', { mode: 0o700 });
  await openSettings(page);
  await id(page, 's-editor').fill(editor);
  await id(page, 'settings-save').click();
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  if (isPhone(test.info())) await closeDrawer(page);
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await openWindow(page);
  await id(page, 'ff-dir').fill(files);
  await id(page, 'ff-content').fill('needle');
  await id(page, 'ff-content').press('Enter');
  await expect(rows(page)).toHaveCount(40);
}

async function openWindow(page) {
  if (isPhone(test.info())) {
    await id(page, 'more').click();
    await id(page, 'menu-find-files').click();
  } else {
    await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 150, y: 100 } });
    await id(page, 'ctx-find').click();
    await id(page, 'ctx-find-files').click();
  }
  await expect(dialog(page)).toBeVisible();
}

// The file a row is about: its path, and its name.
async function fileOf(page, i) {
  const file = (await hit(page, i).textContent()).split(':2: ')[0];
  return { file, name: path.basename(file) };
}

// editing waits for the editor of row i to be in front, and gives its session.
async function editing(page, { file, name }) {
  await expect(dialog(page)).toHaveCount(0);
  await expect(activeTab(page).locator('.tab-name')).toHaveText(name);
  const n = await sessionId(page);
  await expectBuffer(page, n, 'editing +2');
  await expect.poll(async () => (await page.evaluate((i) => window.sshdeckDebug.bufferText(i), n)).replace(/\n/g, '')).toContain(file);
  return n;
}

test('a click opens the editor, and quitting it gives the same list back', async ({ page, app }) => {
  await load(page, app.url);
  await prepare(page, app);
  const phone = isPhone(test.info());
  const link = hit(page, 30);
  await expect(link).toHaveAttribute('tabindex', '0');
  await expect(link).toHaveAttribute('title', 'Open in the editor');

  // text can be selected in a row: the click that ends a selection opens nothing
  await link.evaluate((el) => {
    window.getSelection().selectAllChildren(el);
    el.click();
  });
  expect(await page.evaluate(() => window.getSelection().toString())).toContain('needle here');
  await expect(tabs(page)).toHaveCount(1);
  await expect(dialog(page)).toBeVisible();
  await page.evaluate(() => window.getSelection().removeAllRanges());

  const target = await fileOf(page, 30);
  // where the list is when the row is opened
  await link.evaluate((el) => {
    el.scrollIntoView({ block: 'center' });
    el.focus({ preventScroll: true });
    el.addEventListener('click', () => { window.listAt = el.closest('.modal-body').scrollTop; });
    el.addEventListener('keydown', () => { window.listAt = el.closest('.modal-body').scrollTop; });
  });
  if (phone) await link.tap();
  else await link.press('Enter');
  const scroll = await page.evaluate(() => window.listAt);
  expect(scroll, 'the list is scrolled').toBeGreaterThan(0);
  const n = await editing(page, target);
  await expect(tabs(page)).toHaveCount(2);
  // an editor is not a connection of its own
  for (const none of ['btn-tunnels', 'btn-install-key', 'btn-disconnect', 'more']) await expect(id(page, none)).toHaveCount(0);
  if (phone) await expect(visible(page, 'keybar')).toBeVisible();

  await write(page, n, '0\r');
  await expect(tabs(page)).toHaveCount(1);
  await expect(dialog(page)).toBeVisible();
  await expect(rows(page)).toHaveCount(40);
  await expect(id(page, 'ff-content')).toHaveValue('needle');
  await expect(hit(page, 30)).toBeFocused();
  expect(await body(page).evaluate((el) => el.scrollTop)).toBe(scroll);

  if (phone) {
    await page.evaluate(() => window.sshdeckBack());
    await expect(dialog(page)).toHaveCount(0);
  }
});

test('two editors, a failing one, a closed one, and a closed shell', async ({ page, app }) => {
  test.skip(isPhone(test.info()), 'the same on both');
  await load(page, app.url);
  await prepare(page, app);
  const open = async (i) => {
    const target = await fileOf(page, i);
    await hit(page, i).click();
    return { ...target, n: await editing(page, target) };
  };

  const one = await open(0);
  await shellTab(page).click();
  await openWindow(page);
  const two = await open(1);
  await expect(tabs(page)).toHaveCount(3);

  // the first ends while the second is in front: back to the shell and its list
  await write(page, one.n, '0\r');
  await expect(tabs(page)).toHaveCount(2);
  await expect(shellTab(page)).toHaveAttribute('data-active', 'true');
  await expect(dialog(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);

  // an editor cannot be searched from; a status but 0 keeps its tab
  await tabs(page).nth(1).click();
  await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 150, y: 100 } });
  await id(page, 'ctx-find').click();
  await expect(id(page, 'ctx-find-files')).toBeDisabled();
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await write(page, two.n, '3\r');
  await expect(overlay(page)).toHaveAttribute('data-state', 'error');
  await expect(id(page, 'overlay-reason')).not.toBeEmpty();
  await expect(id(page, 'btn-reconnect')).toHaveCount(0);
  await expect(id(page, 'menu-reconnect')).toHaveCount(0);
  await activeTab(page).getByTestId('tab-close').click();
  await expect(tabs(page)).toHaveCount(1);
  await expect(dialog(page)).toBeVisible();
  await expect(hit(page, 1)).toBeFocused();

  // a window that is open is left alone
  const three = await open(2);
  await openSettings(page);
  await write(page, three.n, '0\r');
  await expect(tabs(page)).toHaveCount(1);
  await expect(id(page, 'dlg-settings')).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await openWindow(page);

  // closing a running editor asks first
  const four = await open(3);
  await activeTab(page).getByTestId('tab-close').click();
  await expect(id(page, 'confirm-text'))
    .toHaveText(`The editor of “${four.name}” is still open. Changes that are not saved will be lost.`);
  await id(page, 'confirm-cancel').click();
  await expect(tabs(page)).toHaveCount(2);
  await activeTab(page).getByTestId('tab-close').click();
  await id(page, 'confirm-ok').click();
  await expect(tabs(page)).toHaveCount(1);
  await expect(dialog(page)).toBeVisible();

  // disconnecting or closing the shell closes its editors: both ask first
  await open(4);
  const lost = '“local” has files open in an editor. They will be closed, and changes that are not saved will be lost.';
  await shellTab(page).click();
  await id(page, 'btn-disconnect').click();
  await expect(id(page, 'confirm-text')).toHaveText(lost);
  await id(page, 'confirm-cancel').click();
  await expect(tabs(page)).toHaveCount(2);
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await id(page, 'btn-disconnect').click();
  await id(page, 'confirm-ok').click();
  await expect(tabs(page)).toHaveCount(1);
  await expect(activeTab(page)).toHaveAttribute('data-state', 'closed');
  await id(page, 'btn-reconnect').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await id(page, 'btn-disconnect').click(); // without an editor nothing is asked
  await expect(activeTab(page)).toHaveAttribute('data-state', 'closed');
  await id(page, 'btn-reconnect').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');

  await openWindow(page);
  await open(4);
  await shellTab(page).getByTestId('tab-close').click();
  await expect(id(page, 'confirm-text')).toHaveText(lost);
  await id(page, 'confirm-ok').click();
  await expect(tabs(page)).toHaveCount(0);
  await expect(dialog(page)).toHaveCount(0);
});

test.describe('in Ukrainian', () => {
  test.use({ settings: 'language: uk\n' });

  test('the setting, the row and the question', async ({ page, app }) => {
    test.skip(isPhone(test.info()), 'the same on both');
    await load(page, app.url);
    await openSettings(page);
    await expect(page.getByLabel('Редактор для знайдених файлів')).toHaveAttribute('data-testid', 's-editor');
    await expect(id(page, 'settings-panel-general'))
      .toContainText('Порожньо: VISUAL або EDITOR тієї машини, далі nano чи vi');
    await id(page, 's-editor').fill("vim 'x'");
    await id(page, 'settings-save').click();
    await expect(id(page, 'form-error')).toBeVisible();
    await expect(id(page, 's-editor')).toHaveAttribute('aria-invalid', 'true');
    await page.keyboard.press('Escape');
    await prepare(page, app);
    await expect(hit(page, 0)).toHaveAttribute('title', 'Відкрити в редакторі');
    await hit(page, 0).press(' ');
    await expect(tabs(page)).toHaveCount(2);
    await activeTab(page).getByTestId('tab-close').click();
    await expect(id(page, 'confirm-text')).toContainText('ще відкритий. Незбережені зміни буде втрачено.');
  });
});

// Red if the list can be selected whole into more text than another program can
// be handed, or a shortened row opens something else than it stands for.
test('a long list is shortened to what can be copied', async ({ page, app }) => {
  test.skip(isPhone(test.info()), 'the same on both');
  const long = `/${'deep/'.repeat(80)}`;
  const hits = Array.from({ length: 1000 }, (_, i) => ({ path: `${long}${i}`, line: 3, text: 'x'.repeat(300) }));
  const asked = [];
  await page.route('**/wails/runtime', async (route) => {
    const { methodName, args } = route.request().postDataJSON()?.args ?? {};
    if (methodName?.endsWith('.Service.FindFiles')) {
      return route.fulfill({ json: { hits, truncated: false, timedOut: false, partial: false } });
    }
    if (methodName?.endsWith('.Service.OpenEditor')) {
      asked.push(args);
      return route.fulfill({ status: 422, contentType: 'text/plain', body: '[E_IO] this is a folder' });
    }
    return route.fallback();
  });
  await load(page, app.url);
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await openWindow(page);
  await id(page, 'ff-name').fill('x');
  await id(page, 'ff-name').press('Enter');
  await expect(rows(page).first()).toBeVisible();

  const shown = await rows(page).count();
  expect(shown).toBeLessThan(1000);
  await expect(id(page, 'ff-status')).toContainText(`Showing the first ${shown}.`);
  const size = await id(page, 'ff-results').evaluate((el) => {
    window.getSelection().selectAllChildren(el);
    const bytes = new TextEncoder().encode(window.getSelection().toString());
    window.getSelection().removeAllRanges();
    return bytes.reduce((n, b) => n + (b < 0x80 ? 1 : 2), 0);
  });
  expect(size).toBeLessThanOrEqual(240 * 1024);

  // the last row still stands for its whole path and line
  const last = hit(page, shown - 1);
  expect(await last.textContent()).toBe(`${long}${shown - 1}:3: ${'x'.repeat(100)}…`);
  await last.click();
  await expect(id(page, 'form-error')).toContainText('this is a folder');
  expect(asked[0].slice(1, 3)).toEqual([`${long}${shown - 1}`, 3]);
  await expect(dialog(page)).toBeVisible();
});
