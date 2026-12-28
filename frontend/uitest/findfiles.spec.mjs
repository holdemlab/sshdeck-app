// The search in the file system: the dialog, its statuses, stopping it, and
// paths that look like markup. A local shell searches the app's own home; the
// SSH server of the tests answers by the name that is searched for.
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, calls, connect, visible, tabs, activeTab, isPhone } from './fixtures.mjs';

test.beforeEach(({}, info) => test.skip(isPhone(info), 'the menu needs a fine pointer'));

const dialog = (page) => id(page, 'dlg-find-files');
const status = (page) => id(page, 'ff-status');
const rows = (page) => id(page, 'ff-row');

async function localShell(page) {
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
}

async function openSearch(page) {
  await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 200, y: 100 } });
  await id(page, 'ctx-find').click();
  await id(page, 'ctx-find-files').click();
  await expect(dialog(page)).toBeVisible();
}

async function search(page, name, dir) {
  if (dir !== undefined) await id(page, 'ff-dir').fill(dir);
  await id(page, 'ff-name').fill(name);
  await id(page, 'ff-name').press('Enter');
}

test('a local search lists paths as text and says what it found', async ({ page, app }) => {
  // a name that would run as a script if it were put into the page as HTML
  const markup = '<img src=x onerror="window.pwned=1">';
  const folder = path.join(app.data, 'files');
  await mkdir(folder);
  await writeFile(path.join(folder, markup), '');
  await localShell(page);
  await openSearch(page);
  await expect(dialog(page)).toContainText('Search in the file system of local');
  await expect(dialog(page)).toContainText('A full path, or ~ for the home folder');
  await expect(dialog(page)).toContainText('Upper and lower case differ. * and ? work as wildcards.');
  await expect(id(page, 'ff-name')).toBeFocused();
  await expect(id(page, 'ff-dir')).toHaveValue('~');
  await expect(id(page, 'ff-stop')).toHaveCount(0);
  await expect(status(page)).toHaveAttribute('role', 'status');

  await search(page, 'sessions');
  await expect(rows(page)).toHaveText([path.join(app.data, 'sessions.yaml')]);
  await expect(status(page)).toContainText('Found: 1');

  await search(page, 'onerror');
  await expect(rows(page)).toHaveText([path.join(folder, markup)]);
  await expect(id(page, 'ff-results').locator('img, a, button')).toHaveCount(0);
  expect(await page.evaluate(() => window.pwned), 'the path ran as markup').toBeUndefined();

  await search(page, 'no-such-name');
  await expect(status(page)).toContainText('Nothing found');
  await expect(rows(page)).toHaveCount(0);

  // a refusal marks its field, the next search clears it
  await search(page, 'x', 'relative');
  await expect(id(page, 'form-error')).toBeVisible();
  await expect(id(page, 'ff-dir')).toHaveAttribute('aria-invalid', 'true');
  await expect(id(page, 'ff-name')).not.toHaveAttribute('aria-invalid', 'true');
  await search(page, 'a/b', '~');
  await expect(id(page, 'ff-name')).toHaveAttribute('aria-invalid', 'true');
  await expect(id(page, 'ff-dir')).not.toHaveAttribute('aria-invalid', 'true');
  await search(page, 'sessions');
  await expect(rows(page)).toHaveCount(1);
  await expect(id(page, 'form-error')).toHaveCount(0);
  await expect(id(page, 'ff-name')).not.toHaveAttribute('aria-invalid', 'true');
});

test.describe('a search that does not end', () => {
  // answers the trial run on /dev/null, then prints one path, leaves its
  // process id behind and stays
  test.use({ find: '[ "$2" = /dev/null ] && exit 0; d=${0%/*}; echo /held; echo $$ >"$d/new"; mv "$d/new" "$d/pid"; exec tail -f /dev/null >/dev/null 2>&1' });

  const pid = async (app) => Number(await readFile(path.join(app.bin, 'pid'), 'utf8').catch(() => 0));
  const alive = (n) => {
    try {
      return process.kill(n, 0);
    } catch {
      return false;
    }
  };
  const started = async (page, app, before) => {
    await search(page, 'x');
    await expect(id(page, 'ff-stop')).toBeVisible();
    await expect(status(page)).toContainText('Searching…');
    await expect(id(page, 'ff-search')).toBeDisabled();
    await expect.poll(async () => { const n = await pid(app); return n !== before && n; }).toBeTruthy();
    return pid(app);
  };
  const gone = (n) => expect.poll(() => alive(n), 'find still runs').toBe(false);

  test('Stop, closing the dialog and closing the tab end it', async ({ page, app }) => {
    await localShell(page);
    const made = calls(page);
    await openSearch(page);
    const first = await started(page, app, 0);
    await id(page, 'ff-stop').click();
    await gone(first);
    await expect(id(page, 'ff-stop')).toHaveCount(0);
    await expect(id(page, 'ff-search')).toBeEnabled();
    await expect(id(page, 'form-error'), 'a stop is no error').toHaveCount(0);

    const second = await started(page, app, first);
    made.length = 0;
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toHaveCount(0);
    await gone(second);
    expect(made).toContain('CancelFindFiles');

    // closed with nothing running, a dialog cancels nothing that is left over
    await openSearch(page);
    await expect(id(page, 'ff-stop')).toHaveCount(0);
    await expect(rows(page)).toHaveCount(0);
    const third = await started(page, app, second);
    const session = Number(await tabs(page).getAttribute('data-id'));
    await page.evaluate((n) => window.sshdeckDebug.api.closeSession(n), session);
    await gone(third);
  });
});

test('a search over SSH shows each answer of the server in words', async ({ page }) => {
  await connect(page, 'lab/echo');
  await openSearch(page);
  await expect(dialog(page)).toContainText('Search in the file system of echo');

  // the old window asks for what it did before: names, with the case kept
  const asked = page.waitForRequest((r) => r.postData()?.includes('.Service.FindFiles"'));
  await search(page, 'first', '/srv');
  expect((await asked).postDataJSON().args.args[1]).toEqual({ dir: '/srv', name: 'first', ignore: '',
    recursive: true, followLinks: false, pattern: true, nameCase: true, skipHidden: false,
    content: '', words: false, regex: false, contentCase: true, firstHit: false });
  await expect(rows(page)).toHaveText(['/srv/first']);

  await search(page, '<b>bold<b>', '/srv/<i>'); // a name holds no slash
  await expect(rows(page)).toHaveText(['/srv/<i>/<b>bold<b>']);
  await expect(id(page, 'ff-results').locator('b, i')).toHaveCount(0);

  await search(page, 'many', '~');
  await expect(status(page)).toContainText('Showing the first 1000. Narrow the search to see the rest.');
  await expect(rows(page)).toHaveCount(1000);

  await search(page, 'locked');
  await expect(rows(page)).toHaveText(['/srv/open/locked']);
  await expect(status(page)).toContainText('Some folders could not be read.');

  await search(page, 'nothing');
  await expect(status(page)).toContainText('Nothing found');
  await expect(status(page)).not.toContainText('Some folders could not be read.');

  // no match and a folder that cannot be read: both are said, and it is no error
  await search(page, 'denied');
  await expect(status(page)).toContainText('Some folders could not be read.');
  await expect(status(page)).toContainText('Nothing found');
  await expect(id(page, 'form-error')).toHaveCount(0);

  await search(page, 'posix');
  await expect(id(page, 'form-error')).toBeVisible();
  await expect(id(page, 'ff-dir')).not.toHaveAttribute('aria-invalid', 'true');
  await expect(id(page, 'ff-name')).not.toHaveAttribute('aria-invalid', 'true');
  await expect(rows(page)).toHaveCount(0);

  // a time out, which would take half a minute to get from the server
  await page.route('**/wails/runtime', (route) => (route.request().postData()?.includes('.Service.FindFiles"')
    ? route.fulfill({ json: { hits: [{ path: '/slow/one', line: 0, text: '' }], truncated: false, timedOut: true, partial: false } })
    : route.fallback()));
  await search(page, 'slow');
  await expect(status(page)).toContainText('Stopped after 30 seconds; the list may be incomplete.');
  await expect(rows(page)).toHaveText(['/slow/one']);

  // the shell of the tab was left alone
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
  await expect(visible(page, 'terminal').locator('textarea')).toBeFocused();
});

test.describe('in Ukrainian', () => {
  test.use({ settings: 'language: uk\n' });

  test('the dialog speaks it', async ({ page, app }) => {
    await load(page, app.url);
    await localShell(page);
    await openSearch(page);
    for (const text of ['Пошук у файловій системі «local»', 'Тека, у якій шукати', 'Повний шлях або ~ для домашньої теки',
      'Назва файлу або її частина', 'Великі й малі літери розрізняються. * та ? працюють як шаблони.']) {
      await expect(dialog(page)).toContainText(text);
    }
    await expect(id(page, 'ff-search')).toHaveText('Шукати');
    await search(page, 'no-such-name');
    await expect(status(page)).toContainText('Нічого не знайдено');
  });
});
