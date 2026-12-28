// The chooser of the start folder, and how the window "Find file" behaves with
// a long error, with results and with the focus around a search. A local shell
// lists the folders of this computer.
import { chmod, mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, calls, visible, activeTab, isPhone } from './fixtures.mjs';

const dialog = (page) => id(page, 'dlg-find');
const chooser = (page) => id(page, 'dlg-folder');
const rows = (page) => id(page, 'fp-row');
const current = (page) => id(page, 'fp-path');
const box = (page, testid) => id(page, testid).boundingBox();

async function openWindow(page) {
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  if (isPhone(test.info())) {
    await id(page, 'more').tap();
    await id(page, 'menu-find-files').tap();
  } else {
    await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 150, y: 100 } });
    await id(page, 'ctx-find').click();
    await id(page, 'ctx-find-files').click();
  }
  await expect(dialog(page)).toBeVisible();
}

async function choose(page, dir) {
  await id(page, 'ff-dir').fill(dir);
  await id(page, 'ff-pick').click();
  await expect(chooser(page)).toBeVisible();
}

// answer replaces the service for one method: handle gets the arguments and
// returns the result, or a promise of it.
const answer = (page, method, handle) => page.route('**/wails/runtime', async (route) => {
  const sent = route.request().postDataJSON();
  if (!sent?.args?.methodName?.endsWith(`.Service.${method}`)) return route.fallback();
  return route.fulfill({ json: await handle(sent.args.args) });
});

const focusInside = (page) => chooser(page).evaluate((el) => el.contains(document.activeElement));
// the message is above the buttons, where a long list cannot hide it
const inFooter = async (page, testid) => {
  const message = chooser(page).locator(`footer [data-testid=${testid}]`);
  await expect(message).toBeInViewport({ ratio: 1 });
  const [m, button] = await Promise.all([message.boundingBox(), id(page, 'fp-choose').boundingBox()]);
  expect(m.y + m.height, `${testid} is above the buttons`).toBeLessThanOrEqual(button.y + 1);
};

const MARKUP = '<img src=x onerror="window.pwned=1">';

async function tree(app) {
  const root = path.join(app.data, 'tree');
  for (const dir of ['.hid', 'a b', 'empty', MARKUP, 'sub/inner']) await mkdir(path.join(root, dir), { recursive: true });
  await writeFile(path.join(root, 'file.txt'), '');
  return root;
}

test('opens at the folder of the field, walks in and up, and gives the choice back', async ({ page, app }) => {
  const root = await tree(app);
  await load(page, app.url);
  await openWindow(page);
  const made = calls(page);
  await choose(page, root);
  await expect(chooser(page).getByRole('heading')).toHaveText('Choose a folder');
  await expect(current(page)).toHaveText(root);
  await expect(rows(page)).toHaveText(['.hid', MARKUP, 'a b', 'empty', 'sub']);
  await expect(id(page, 'fp-list')).toHaveClass(/\blist\b/);
  await expect(chooser(page).locator('img')).toHaveCount(0);
  expect(await page.evaluate(() => window.pwned), 'a name ran as markup').toBeUndefined();
  await expect(id(page, 'fp-up')).toHaveText('..');
  await expect(id(page, 'fp-up')).toHaveAccessibleName('Up one level');
  await expect(id(page, 'fp-choose')).toHaveText('Choose this folder');
  await expect(id(page, 'fp-status')).toHaveCount(0);

  await expect(rows(page).first()).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expect(rows(page).nth(2)).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await expect(rows(page).nth(1)).toBeFocused();

  await rows(page).filter({ hasText: 'sub' }).focus();
  await page.keyboard.press('Enter');
  await expect(current(page)).toHaveText(`${root}/sub`);
  await expect(rows(page)).toHaveText(['inner']);
  await expect(rows(page).first()).toBeFocused();
  await rows(page).first().click();
  await expect(current(page)).toHaveText(`${root}/sub/inner`);
  await expect(rows(page)).toHaveCount(0);
  await expect(id(page, 'fp-status')).toHaveText('No folders here');
  await expect(id(page, 'fp-status')).toHaveAttribute('role', 'status');
  await expect(id(page, 'fp-choose')).toBeFocused();

  await id(page, 'fp-up').click();
  await expect(current(page)).toHaveText(`${root}/sub`);
  await id(page, 'fp-choose').click();
  await expect(chooser(page)).toHaveCount(0);
  await expect(id(page, 'ff-dir')).toHaveValue(`${root}/sub`);
  await expect(id(page, 'ff-pick')).toBeFocused();
  expect(made, 'choosing a folder searches nothing').not.toContain('FindFiles');

  await choose(page, '/');
  await expect(current(page)).toHaveText('/');
  await expect(rows(page).first()).toBeVisible();
  await expect(id(page, 'fp-up')).toHaveCount(0);
  const first = await rows(page).first().textContent();
  await rows(page).first().click();
  await expect(current(page)).toHaveText(`/${first}`);
});

test('Escape, Back, the cross and Cancel close the chooser only', async ({ page, app }) => {
  const root = await tree(app);
  await load(page, app.url);
  await openWindow(page);
  for (const [label, close] of [
    ['Escape', () => page.keyboard.press('Escape')],
    ['Back', () => page.evaluate(() => window.sshdeckBack())],
    ['the cross', () => chooser(page).getByRole('button', { name: 'Close' }).click()],
    ['Cancel', () => id(page, 'fp-cancel').click()],
  ]) {
    await choose(page, root);
    await rows(page).filter({ hasText: 'sub' }).click();
    await expect(current(page)).toHaveText(`${root}/sub`);
    await close();
    await expect(chooser(page), label).toHaveCount(0);
    await expect(dialog(page), label).toBeVisible();
    await expect(id(page, 'ff-dir'), label).toHaveValue(root);
    await expect(id(page, 'ff-pick'), label).toBeFocused();
  }
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
});

test('a folder that cannot be listed: the reason, and the last good list', async ({ page, app }) => {
  const root = await tree(app);
  const shut = path.join(root, 'empty');
  await load(page, app.url);
  await openWindow(page);
  // the start folder of the field is missing or refused: the home folder
  for (const bad of [`${root}/no-such-folder`, 'relative']) {
    await choose(page, bad);
    await expect(chooser(page).locator('[data-testid=form-error]')).toContainText(bad === 'relative' ? 'dir' : 'no-such-folder');
    await expect(chooser(page).locator('[data-testid=form-error]')).toHaveAttribute('role', 'alert');
    await expect(current(page)).toHaveText(/^\//);
    await expect(id(page, 'fp-choose')).toBeVisible();
    await expect(id(page, 'ff-dir')).toHaveValue(bad);
    await page.keyboard.press('Escape');
  }
  test.skip(process.getuid() === 0, 'root enters any folder');
  await chmod(shut, 0);
  try {
    await choose(page, root);
    await rows(page).filter({ hasText: 'empty' }).click();
    await expect(chooser(page).locator('[data-testid=form-error]')).toContainText('empty');
    await expect(current(page)).toHaveText(root);
    await expect(rows(page)).toHaveCount(5);
    await rows(page).filter({ hasText: 'sub' }).click();
    await expect(current(page)).toHaveText(`${root}/sub`);
    await expect(chooser(page).locator('[data-testid=form-error]')).toHaveCount(0);
  } finally {
    await chmod(shut, 0o700);
  }
});

test('while a folder is read, and when the list is cut', async ({ page, app }) => {
  await load(page, app.url);
  await openWindow(page);
  let release;
  const held = new Promise((resolve) => { release = resolve; });
  await answer(page, 'ListFolders', async ([, dir]) => {
    await held;
    return { dir, parent: '/', folders: ['one', 'two', 'three'], truncated: true };
  });
  await choose(page, '/big');
  await expect(id(page, 'fp-status')).toHaveText('Loading…');
  await expect(id(page, 'fp-choose')).toBeDisabled();
  expect(await focusInside(page), 'the focus left the chooser').toBe(true);
  await expect(rows(page)).toHaveCount(0);
  release();
  await expect(rows(page)).toHaveText(['one', 'two', 'three']);
  await expect(id(page, 'fp-status')).toHaveText('Showing the first 3 folders.');
  await expect(id(page, 'fp-choose')).toBeEnabled();
});

test('at the end of a long list the reading and its failure are in view', async ({ page, app }) => {
  await load(page, app.url);
  await openWindow(page);
  const folders = Array.from({ length: 60 }, (_, i) => `d${i + 10}`);
  let fail;
  await page.route('**/wails/runtime', async (route) => {
    const sent = route.request().postDataJSON();
    if (!sent?.args?.methodName?.endsWith('.Service.ListFolders')) return route.fallback();
    const dir = sent.args.args[1];
    if (dir === '/big') return route.fulfill({ json: { dir, parent: '/', folders, truncated: false } });
    await new Promise((resolve) => { fail = resolve; });
    return route.fallback(); // the real service: there is no such folder
  });
  await choose(page, '/big');
  await expect(rows(page)).toHaveCount(60);
  await rows(page).last().click();
  await expect(id(page, 'fp-status')).toHaveText('Loading…');
  await inFooter(page, 'fp-status');
  await expect.poll(() => typeof fail).toBe('function');
  fail();
  await inFooter(page, 'form-error');
  await expect(current(page)).toHaveText('/big');
  await expect(id(page, 'fp-choose')).toBeEnabled();
});

test('while a clicked folder is read, nothing else can be chosen than what is shown', async ({ page, app }) => {
  await load(page, app.url);
  await openWindow(page);
  const held = [];
  await answer(page, 'ListFolders', async ([, dir]) => {
    if (dir !== '/top') await new Promise((resolve) => { held.push(resolve); });
    return { dir, parent: dir === '/top' ? '/' : '/top', folders: ['one', 'two'], truncated: false };
  });
  await choose(page, '/top');
  await expect(rows(page)).toHaveText(['one', 'two']);
  await rows(page).first().click();
  await expect(id(page, 'fp-status')).toHaveText('Loading…');
  await expect(id(page, 'fp-choose')).toBeDisabled();
  expect(await focusInside(page), 'the focus left the chooser').toBe(true);
  // a second click takes the place of the first one or is ignored
  if (await rows(page).count()) await rows(page).last().click();
  await expect.poll(() => held.length).toBeGreaterThan(0);
  await expect.poll(() => {
    held.splice(0).forEach((release) => release());
    return id(page, 'fp-choose').isEnabled();
  }).toBe(true);
  const shown = await current(page).textContent();
  expect(['/top/one', '/top/two']).toContain(shown);
  await id(page, 'fp-choose').click();
  await expect(id(page, 'ff-dir')).toHaveValue(shown);
});

test('no folder is chosen while a search runs', async ({ page, app }) => {
  await load(page, app.url);
  await openWindow(page);
  let release;
  await answer(page, 'FindFiles', async () => {
    await new Promise((resolve) => { release = resolve; });
    return hits(1);
  });
  await id(page, 'ff-search').click();
  await expect(id(page, 'ff-pick')).toBeDisabled();
  await expect.poll(() => typeof release).toBe('function');
  release();
  await expect(id(page, 'ff-pick')).toBeEnabled();
});

test.describe('a folder that takes for ever', () => {
  // leaves its process id behind and stays
  test.use({ find: 'd=${0%/*}; echo $$ >"$d/new"; mv "$d/new" "$d/pid"; exec tail -f /dev/null >/dev/null 2>&1' });

  test('closing the chooser ends the reading', async ({ page, app }) => {
    const pid = async () => Number(await readFile(path.join(app.bin, 'pid'), 'utf8').catch(() => 0));
    const alive = (n) => {
      try {
        return process.kill(n, 0);
      } catch {
        return false;
      }
    };
    await load(page, app.url);
    await openWindow(page);
    const made = calls(page);
    await choose(page, '~');
    await expect(id(page, 'fp-status')).toHaveText('Loading…');
    await expect.poll(pid).toBeTruthy();
    const running = await pid();
    await page.keyboard.press('Escape');
    await expect(chooser(page)).toHaveCount(0);
    await expect(dialog(page)).toBeVisible();
    await expect.poll(() => alive(running), 'find still runs').toBe(false);
    expect(made).toContain('CancelFindFiles');
    await expect(id(page, 'form-error')).toHaveCount(0);
  });
});

test('on a phone: full screen, 44 pixel rows, buttons in view', async ({ page, app }) => {
  test.skip(!isPhone(test.info()), 'the phone layout');
  const root = path.join(app.data, 'many');
  for (let i = 10; i < 50; i++) await mkdir(path.join(root, `d${i}`), { recursive: true });
  await load(page, app.url);
  await openWindow(page);
  expect(Math.round((await box(page, 'ff-pick')).height)).toBeGreaterThanOrEqual(44);
  await choose(page, root);
  await expect(rows(page)).toHaveCount(40);
  await expect.poll(() => chooser(page).boundingBox()).toEqual({ x: 0, y: 0, width: 393, height: 851 });
  for (const row of [rows(page).first(), id(page, 'fp-up'), id(page, 'fp-cancel'), id(page, 'fp-choose')]) {
    expect(Math.round((await row.boundingBox()).height)).toBeGreaterThanOrEqual(44);
  }
  for (const testid of ['fp-cancel', 'fp-choose']) await expect(id(page, testid)).toBeInViewport({ ratio: 1 });
});

const small = async (page) => {
  if (!isPhone(test.info())) await page.setViewportSize({ width: 800, height: 600 });
};

test('a very long error scrolls in its place and the buttons stay in view', async ({ page, app }) => {
  await small(page);
  await load(page, app.url);
  await openWindow(page);
  await id(page, 'ff-dir').fill(`/${'x'.repeat(4000)}`);
  await id(page, 'ff-name').fill('n');
  await id(page, 'ff-name').press('Enter');
  const error = id(page, 'form-error');
  await expect(error).toContainText('xxxxxxxx');
  for (const testid of ['ff-cancel', 'ff-search']) await expect(id(page, testid)).toBeInViewport({ ratio: 1 });
  const size = await error.evaluate((el) => {
    el.scrollTop = 10000;
    return { shown: el.clientHeight, all: el.scrollHeight, moved: el.scrollTop, line: parseFloat(getComputedStyle(el).fontSize) };
  });
  expect(size.shown, 'at most about four lines').toBeLessThanOrEqual(size.line * 7);
  expect(size.shown, 'some of it shows').toBeGreaterThanOrEqual(size.line * 2);
  expect(size.all).toBeGreaterThan(size.shown);
  expect(size.moved, 'the rest can be scrolled to').toBeGreaterThan(0);
});

const hits = (n) => ({ hits: Array.from({ length: n }, (_, i) => ({ path: `/f/${i}`, line: 0, text: '' })),
  truncated: false, timedOut: false, partial: false });

test('after a search the results are at the top of the window', async ({ page, app }) => {
  await small(page);
  await load(page, app.url);
  await openWindow(page);
  await answer(page, 'FindFiles', () => hits(100));
  await id(page, 'ff-search').click();
  await expect(id(page, 'ff-row')).toHaveCount(100);
  const off = () => dialog(page).evaluate((el) => el.querySelector('[data-testid=ff-found]').getBoundingClientRect().top
    - el.querySelector('.modal-body').getBoundingClientRect().top);
  await expect.poll(async () => Math.abs(await off())).toBeLessThanOrEqual(24);
  await expect(id(page, 'ff-row').first()).toBeInViewport({ ratio: 1 });
});

test('when everything fits, a search moves nothing', async ({ page, app }) => {
  test.skip(isPhone(test.info()), 'a phone does not hold the whole window');
  await page.setViewportSize({ width: 1280, height: 1400 });
  await load(page, app.url);
  await openWindow(page);
  await answer(page, 'FindFiles', () => hits(1));
  await id(page, 'ff-search').click();
  await expect(id(page, 'ff-row')).toHaveCount(1);
  expect(await dialog(page).locator('.modal-body').evaluate((el) => el.scrollTop)).toBe(0);
});

test('the focus goes to Stop while a search runs and back to Find after it', async ({ page, app }) => {
  await load(page, app.url);
  await openWindow(page);
  let release;
  await answer(page, 'FindFiles', async () => {
    await new Promise((resolve) => { release = resolve; });
    return hits(1);
  });
  const run = async (start, during, after, between = async () => {}) => {
    release = undefined;
    await start();
    await expect(id(page, 'ff-stop')).toBeVisible();
    if (during) await expect(id(page, during)).toBeFocused();
    await between();
    await expect.poll(() => typeof release).toBe('function');
    release();
    await expect(id(page, 'ff-stop')).toHaveCount(0);
    await expect(id(page, after)).toBeFocused();
  };
  await run(() => id(page, 'ff-search').click(), 'ff-stop', 'ff-search');
  // the button that has the focus again searches again
  await run(() => page.keyboard.press('Enter'), 'ff-stop', 'ff-search');
  // a field keeps it
  await run(() => id(page, 'ff-name').press('Enter'), 'ff-name', 'ff-name');
  await run(() => id(page, 'ff-search').click(), 'ff-stop', 'ff-content', () => id(page, 'ff-content').focus());
});
