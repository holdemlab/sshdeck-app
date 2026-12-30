// The window "Find file": its fields, what it asks for, its results and what it
// remembers. A local shell searches the app's own home; the SSH server of the
// tests answers by the name that is searched for.
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, open, calls, connect, expectConnected, visible, tabs, activeTab, isPhone } from './fixtures.mjs';
import { cssVars, palettes } from '../src/theme.js';

const dialog = (page) => id(page, 'dlg-find');
const status = (page) => id(page, 'ff-status');
const rows = (page) => id(page, 'ff-row');
const body = (page) => dialog(page).locator('.modal-body');
const desktop = () => test.skip(isPhone(test.info()), 'the same on both');

// Every element of the window with a test id, in the order of the page.
const WHERE = ['ff-where', 'ff-dir', 'ff-pick', 'ff-ignore-on', 'ff-ignore'];
const NAME = ['ff-name-group', 'ff-name', 'ff-recursive', 'ff-follow', 'ff-pattern', 'ff-name-case', 'ff-name-charsets', 'ff-hidden'];
const CONTENT = ['ff-content-group', 'ff-content', 'ff-words', 'ff-regex', 'ff-content-case', 'ff-content-charsets', 'ff-first'];
const WHAT = ['ff-what', ...NAME, ...CONTENT];
const FOOTER = ['ff-cancel', 'ff-search'];
const ON = ['ff-ignore-on', 'ff-recursive', 'ff-pattern', 'ff-name-case', 'ff-content-case'];
const OFF = ['ff-follow', 'ff-name-charsets', 'ff-hidden', 'ff-words', 'ff-regex', 'ff-content-charsets', 'ff-first'];

const testIds = (locator) => locator.locator('[data-testid]').evaluateAll((all) => all.map((e) => e.dataset.testid));

async function localShell(page) {
  await id(page, 'welcome-local').click();
  await expect(activeTab(page)).toHaveAttribute('data-state', 'connected');
}

// openWindow: the terminal's menu with a mouse; on a phone, by touch, the menu
// of the tab bar.
async function openWindow(page) {
  if (isPhone(test.info())) {
    await id(page, 'more').tap();
    const first = page.getByRole('menuitem').first();
    await expect(first).toHaveAttribute('data-testid', 'menu-find-files');
    await expect(first).toHaveText(/^(Find file|Знайти файл)$/);
    await first.tap();
  } else {
    await visible(page, 'terminal').locator('.term-host .xterm-screen').click({ button: 'right', position: { x: 150, y: 100 } });
    await id(page, 'ctx-find').click();
    await id(page, 'ctx-find-files').click();
  }
  await expect(dialog(page)).toBeVisible();
}

async function search(page, name, dir) {
  if (dir !== undefined) await id(page, 'ff-dir').fill(dir);
  await id(page, 'ff-name').fill(name);
  await id(page, 'ff-name').press('Enter');
}

const TEXTS = {
  en: {
    title: 'Find file',
    labels: { 'ff-dir': 'Start at', 'ff-pick': 'Choose a folder', 'ff-ignore-on': 'Ignore folders', 'ff-ignore': 'Folders to ignore',
      'ff-name-group': 'Name', 'ff-name': 'File name', 'ff-recursive': 'Search in subfolders',
      'ff-follow': 'Follow symbolic links', 'ff-pattern': 'Shell pattern (*, ?)', 'ff-name-case': 'Match case', 'ff-name-charsets': 'All encodings',
      'ff-hidden': 'Skip hidden', 'ff-content-group': 'Content', 'ff-content': 'File content', 'ff-words': 'Whole words',
      'ff-regex': 'Regular expression', 'ff-content-case': 'Match case', 'ff-content-charsets': 'All encodings', 'ff-first': 'First match only' },
    hints: ['A full path, or ~ for the home folder', 'Folder names or full paths, separated by a colon'],
    buttons: ['Cancel', 'Find'],
    none: 'Nothing found',
  },
  uk: {
    title: 'Знайти файл',
    labels: { 'ff-dir': 'Почати з', 'ff-pick': 'Вибрати теку', 'ff-ignore-on': 'Ігнорувати теки', 'ff-ignore': 'Теки, які ігнорувати',
      'ff-name-group': 'Назва', 'ff-name': 'Назва файлу', 'ff-recursive': 'Шукати в підтеках',
      'ff-follow': 'Переходити за символічними посиланнями', 'ff-pattern': 'Шаблон оболонки (*, ?)',
      'ff-name-case': 'Враховувати регістр', 'ff-name-charsets': 'Усі кодування', 'ff-hidden': 'Пропускати приховані', 'ff-content-group': 'Вміст',
      'ff-content': 'Вміст файлу', 'ff-words': 'Цілі слова', 'ff-regex': 'Регулярний вираз',
      'ff-content-case': 'Враховувати регістр', 'ff-content-charsets': 'Усі кодування', 'ff-first': 'Лише перший збіг' },
    hints: ['Повний шлях або ~ для домашньої теки', 'Назви тек або повні шляхи, розділені двокрапкою'],
    buttons: ['Скасувати', 'Знайти'],
    none: 'Нічого не знайдено',
  },
};

for (const [language, text] of Object.entries(TEXTS)) {
  test.describe(`the window in ${language}`, () => {
    test.use({ settings: `language: ${language}\n` });

    test('its fields, their names and defaults', async ({ page, app }) => {
      await load(page, app.url);
      await localShell(page);
      await openWindow(page);
      await expect(dialog(page).getByRole('heading')).toHaveText(text.title);
      expect(await testIds(dialog(page))).toEqual([...WHERE, ...WHAT, ...FOOTER]);
      // two blocks above the buttons; the third appears with a search
      await expect(body(page).locator('section')).toHaveCount(2);
      for (const [testid, label] of Object.entries(text.labels)) {
        await expect(id(page, testid), testid).toHaveAccessibleName(label);
      }
      for (const group of ['ff-name-group', 'ff-content-group']) {
        await expect(id(page, group)).toHaveRole('group');
      }
      for (const hint of text.hints) await expect(dialog(page)).toContainText(hint);
      for (const testid of ON) await expect(id(page, testid), testid).toBeChecked();
      for (const testid of OFF) await expect(id(page, testid), testid).not.toBeChecked();
      await expect(id(page, 'ff-dir')).toHaveValue('~');
      await expect(id(page, 'ff-ignore')).toHaveValue('/proc:/sys:/dev');
      await expect(id(page, 'ff-name')).toHaveValue('');
      await expect(id(page, 'ff-content')).toHaveValue('');
      await expect(dialog(page).locator('footer button')).toHaveText(text.buttons);
      if (isPhone(test.info())) {
        expect(await page.evaluate(() => document.activeElement.matches('input, textarea')), 'the keyboard opens').toBe(false);
      } else {
        await expect(id(page, 'ff-name')).toBeFocused();
      }

      await search(page, 'no-such-name');
      await expect(status(page)).toHaveAttribute('role', 'status');
      await expect(status(page)).toContainText(text.none);
      await expect(body(page).locator('section')).toHaveCount(3);
      expect(await testIds(dialog(page))).toEqual([...WHERE, ...WHAT, 'ff-found', 'ff-status', 'ff-results', ...FOOTER]);
    });
  });
}

test('a field that is empty switches its options off, and the query is what the window shows', async ({ page }) => {
  desktop();
  const asked = [];
  await page.route('**/wails/runtime', (route) => {
    const sent = route.request().postDataJSON();
    if (!sent?.args?.methodName?.endsWith('.FindFiles')) return route.fallback();
    asked.push(sent.args.args[1]);
    return route.fulfill({ json: { hits: [], truncated: false, timedOut: false, partial: false } });
  });
  await localShell(page);
  await openWindow(page);
  const query = async () => {
    const before = asked.length;
    await id(page, 'ff-search').click();
    await expect.poll(() => asked.length).toBe(before + 1);
    return asked.at(-1);
  };
  const nameOptions = ['ff-pattern', 'ff-name-case', 'ff-name-charsets'];
  const contentOptions = ['ff-words', 'ff-regex', 'ff-content-case', 'ff-content-charsets', 'ff-first'];
  const off = async (testids, is) => {
    for (const testid of testids) {
      await expect(id(page, testid), testid).toBeEnabled({ enabled: !is });
      await expect(dialog(page).locator('label.check').filter({ has: id(page, testid) })).toHaveClass(is ? /\boff\b/ : /^check$/);
    }
  };
  const fresh = { dir: '~', ignore: '/proc:/sys:/dev', name: '', recursive: true, followLinks: false, pattern: true,
    nameCase: true, skipHidden: false, content: '', words: false, regex: false, contentCase: true, firstHit: false,
    nameCharsets: false, contentCharsets: false };

  await off([...nameOptions, ...contentOptions], true);
  await off(['ff-recursive', 'ff-follow', 'ff-hidden'], false);
  expect(await query()).toEqual(fresh);
  await id(page, 'ff-name').fill('   ');
  await off(nameOptions, true);

  await id(page, 'ff-name').fill('n');
  await off(nameOptions, false);
  await off(contentOptions, true);
  await id(page, 'ff-content').fill('c d');
  await off(contentOptions, false);
  for (const testid of [...ON, ...OFF]) await id(page, testid).click();
  await expect(id(page, 'ff-ignore')).toBeDisabled();
  await expect(id(page, 'ff-ignore')).toHaveValue('/proc:/sys:/dev');
  await id(page, 'ff-dir').fill('/srv');
  const changed = { dir: '/srv', ignore: '', name: 'n', recursive: false, followLinks: true, pattern: false,
    nameCase: false, skipHidden: true, content: 'c d', words: true, regex: true, contentCase: false, firstHit: true,
    nameCharsets: true, contentCharsets: true };
  expect(await query()).toEqual(changed);

  // switched off, a box keeps what it holds
  await id(page, 'ff-name').fill('');
  await id(page, 'ff-content').fill('');
  await off([...nameOptions, ...contentOptions], true);
  await expect(id(page, 'ff-name-case')).not.toBeChecked();
  await expect(id(page, 'ff-words')).toBeChecked();
  await id(page, 'ff-ignore-on').check();
  await id(page, 'ff-ignore').fill('.git:/a b');
  // Enter in any field searches
  await id(page, 'ff-content').press('Enter');
  await expect.poll(() => asked.length).toBe(3);
  expect(asked[2]).toEqual({ ...changed, name: '', content: '', ignore: '.git:/a b' });
});

test('a local search: rows as text, and a refusal marks its field', async ({ page, app }) => {
  desktop();
  // a name and a line that would run as a script if put into the page as HTML
  const markup = '<img src=x onerror="window.pwned=1">';
  const folder = path.join(app.data, 'files');
  await mkdir(folder);
  const file = path.join(folder, markup);
  await writeFile(file, 'first\n\n  <b onmouseover="window.pwned=2">needle</b>  \n');
  await localShell(page);
  await openWindow(page);
  const textOnly = async (expected) => {
    await expect(rows(page)).toHaveText([expected]);
    // the row is one link that holds one text node
    expect(await rows(page).evaluate((li) => [li.childNodes.length, li.firstChild.childNodes.length,
      li.firstChild.firstChild.nodeType, li.textContent])).toEqual([1, 1, 3, expected]);
    await expect(id(page, 'ff-results').locator('img, b, a')).toHaveCount(0);
  };

  await search(page, 'onerror', folder);
  await textOnly(file);
  await expect(status(page)).toContainText('Found: 1');
  await id(page, 'ff-content').fill('needle');
  await id(page, 'ff-content').press('Enter');
  await textOnly(`${file}:3: <b onmouseover="window.pwned=2">needle</b>`);
  expect(await page.evaluate(() => window.pwned), 'it ran as markup').toBeUndefined();

  const fields = ['ff-dir', 'ff-ignore', 'ff-name', 'ff-content'];
  const refuses = async (testid, value) => {
    const good = await id(page, testid).inputValue();
    await id(page, testid).fill(value);
    await id(page, testid).press('Enter');
    await expect(id(page, testid)).toHaveAttribute('aria-invalid', 'true');
    for (const other of fields.filter((f) => f !== testid)) {
      await expect(id(page, other)).not.toHaveAttribute('aria-invalid', 'true');
    }
    expect(await testIds(dialog(page).locator('footer'))).toEqual(['form-error', ...FOOTER]);
    await expect(rows(page)).toHaveCount(0);
    await id(page, testid).fill(good);
  };
  await refuses('ff-dir', 'relative');
  await refuses('ff-ignore', 'a/b');
  await refuses('ff-name', 'a/b');
  await id(page, 'ff-regex').check();
  await refuses('ff-content', '(');
  await id(page, 'ff-content').press('Enter');
  await expect(rows(page)).toHaveCount(1);
  await expect(id(page, 'form-error')).toHaveCount(0);
  for (const testid of fields) await expect(id(page, testid)).not.toHaveAttribute('aria-invalid', 'true');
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
  const gone = (n) => expect.poll(() => alive(n), 'find still runs').toBe(false);

  test('Stop keeps the window; Cancel, the cross, Escape and closing the tab end it too', async ({ page, app }) => {
    desktop();
    await localShell(page);
    const made = calls(page);
    let last = 0;
    const started = async () => {
      await search(page, 'x');
      await expect(status(page)).toContainText('Searching…');
      await expect(id(page, 'ff-search')).toBeDisabled();
      await expect(id(page, 'ff-search')).toHaveAttribute('aria-busy', 'true');
      expect(await testIds(dialog(page).locator('footer'))).toEqual(['ff-stop', ...FOOTER]);
      await expect.poll(async () => { const n = await pid(app); return n !== last && n; }).toBeTruthy();
      last = await pid(app);
      return last;
    };
    await openWindow(page);
    const first = await started();
    await id(page, 'ff-stop').click();
    await gone(first);
    await expect(id(page, 'ff-stop')).toHaveCount(0);
    await expect(id(page, 'ff-search')).toBeEnabled();
    await expect(id(page, 'ff-name')).toHaveValue('x');
    await expect(id(page, 'form-error'), 'a stop is no error').toHaveCount(0);

    for (const close of [
      () => id(page, 'ff-cancel').click(),
      () => dialog(page).getByRole('button', { name: 'Close' }).click(),
      () => page.keyboard.press('Escape'),
    ]) {
      if (!(await dialog(page).count())) await openWindow(page);
      const running = await started();
      made.length = 0;
      // the search is over for the app too: a new one would be told it is busy
      const answered = page.waitForResponse((r) => r.request().postData()?.includes('.Service.FindFiles"'));
      await close();
      await expect(dialog(page)).toHaveCount(0);
      await gone(running);
      await answered;
      expect(made).toContain('CancelFindFiles');
    }

    await openWindow(page);
    made.length = 0;
    await id(page, 'ff-cancel').click();
    expect(made, 'nothing runs, nothing to cancel').not.toContain('CancelFindFiles');
    await openWindow(page);
    const running = await started();
    const session = Number(await tabs(page).getAttribute('data-id'));
    await page.evaluate((n) => window.sshdeckDebug.api.closeSession(n), session);
    await gone(running);
  });
});

test('over SSH: each answer in words, and the window remembers', async ({ page }) => {
  desktop();
  await connect(page, 'lab/echo');
  await openWindow(page);

  await search(page, '<b>bold<b>', '/srv/<i>'); // a name holds no slash
  await expect(rows(page)).toHaveText(['/srv/<i>/<b>bold<b>']);
  await expect(id(page, 'ff-results').locator('b, i')).toHaveCount(0);
  await search(page, 'locked', '~');
  await expect(rows(page)).toHaveText(['/srv/open/locked']);
  await expect(status(page)).toContainText('Some folders or files could not be read.');
  await search(page, 'denied');
  await expect(status(page)).toContainText('Nothing found');
  await expect(status(page)).toContainText('Some folders or files could not be read.');
  await search(page, 'nothing');
  await expect(status(page)).not.toContainText('could not be read');
  await expect(status(page)).toContainText('Nothing found'); // ended: Enter searches again
  await search(page, 'posix');
  await expect(id(page, 'form-error')).toBeVisible();

  const timedOut = (route) => (route.request().postData()?.includes('.Service.FindFiles"')
    ? route.fulfill({ json: { hits: [{ path: '/slow/one', line: 7, text: 'late' }], truncated: false, timedOut: true, partial: false } })
    : route.fallback());
  await page.route('**/wails/runtime', timedOut);
  await search(page, 'slow');
  await expect(status(page)).toContainText('Stopped after 30 seconds; the list may be incomplete.');
  await expect(rows(page)).toHaveText(['/slow/one:7: late']);
  await page.unroute('**/wails/runtime', timedOut);

  await id(page, 'ff-hidden').check();
  await id(page, 'ff-ignore-on').uncheck();
  await search(page, 'many');
  await expect(status(page)).toContainText('Showing the first 1000. Narrow the search to see the rest.');
  await expect(rows(page)).toHaveCount(1000);
  await body(page).evaluate((el) => { el.scrollTop = 3000; });
  await page.keyboard.press('Escape');
  await expect(visible(page, 'terminal').locator('textarea'), 'the shell of the tab').toBeFocused();

  const formKept = async () => {
    await expect(id(page, 'ff-name')).toHaveValue('many');
    await expect(id(page, 'ff-dir')).toHaveValue('~');
    await expect(id(page, 'ff-hidden')).toBeChecked();
    await expect(id(page, 'ff-ignore-on')).not.toBeChecked();
  };
  const made = calls(page);
  await openWindow(page);
  await formKept();
  await expect(rows(page)).toHaveCount(1000);
  await expect(status(page)).toContainText('Showing the first 1000.');
  await expect.poll(() => body(page).evaluate((el) => el.scrollTop)).toBe(3000);
  expect(made, 'restored, not searched again').not.toContain('FindFiles');
  await page.keyboard.press('Escape');

  // another tab gets the form, not the results of this one
  await open(page, 'lab/fwd'); // the same server: trusted, its password remembered
  await expect(tabs(page)).toHaveCount(2);
  await expectConnected(page);
  await openWindow(page);
  await formKept();
  await expect(id(page, 'ff-found')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(0);
});

const box = (page, testid) => id(page, testid).boundingBox();
// the two groups in one look: the window may still be moving into place
const groups = (page) => dialog(page).evaluate((el) => ['ff-name-group', 'ff-content-group']
  .map((t) => el.querySelector(`[data-testid=${t}]`).getBoundingClientRect().toJSON()));

test('on a desktop: 720 pixels, two equal columns, the colours of each theme', async ({ page }) => {
  desktop();
  await localShell(page);
  // the tab bar has no button for it here: the terminal's menu is the way in
  await expect(id(page, 'menu-find-files')).toHaveCount(0);
  await openWindow(page);
  expect((await dialog(page).boundingBox()).width).toBe(720);
  const [name, content] = await groups(page);
  expect(content.x).toBeGreaterThan(name.x + name.width - 1);
  expect(content.y).toBe(name.y);
  expect(Math.abs(content.width - name.width)).toBeLessThan(1);

  await id(page, 'ff-dir').fill('relative');
  await id(page, 'ff-dir').press('Enter');
  await expect(id(page, 'form-error')).toBeVisible();
  const colour = (testid, up) => id(page, testid).evaluate((el, sel) => getComputedStyle(sel ? el.closest(sel) : el).color, up);
  for (const flavour of ['latte', 'frappe', 'macchiato', 'mocha']) {
    const vars = cssVars(palettes[flavour]);
    await page.evaluate((v) => { // as the page applies a theme
      for (const [property, value] of Object.entries(v)) document.documentElement.style.setProperty(property, value);
    }, vars);
    const rgb = (hex) => `rgb(${hex.match(/[0-9a-f]{2}/gi).map((h) => parseInt(h, 16)).join(', ')})`;
    expect(await colour('ff-pattern', 'label'), `${flavour}: a box switched off`).toBe(rgb(vars['--subtext0']));
    expect(await colour('ff-recursive', 'label'), flavour).toBe(rgb(vars['--text']));
    expect(await colour('form-error'), flavour).toBe(rgb(vars['--red']));
  }
});

test('on a phone: full screen, one column, buttons in view, Back closes', async ({ page }) => {
  test.skip(!isPhone(test.info()), 'the phone layout');
  await localShell(page);
  await openWindow(page);
  await expect.poll(() => dialog(page).boundingBox()).toEqual({ x: 0, y: 0, width: 393, height: 851 }); // after the entrance
  const [name, content] = await groups(page);
  expect(content.x).toBe(name.x);
  expect(content.y).toBeGreaterThanOrEqual(name.y + name.height);
  for (const testid of ['ff-dir', 'ff-ignore', 'ff-name', 'ff-content', ...FOOTER]) {
    expect(Math.round((await box(page, testid)).height), testid).toBeGreaterThanOrEqual(44);
  }
  for (const label of await dialog(page).locator('label.check').all()) {
    expect(Math.round((await label.boundingBox()).height)).toBeGreaterThanOrEqual(44);
  }

  // the form is taller than the screen: it scrolls, the buttons stay, and the
  // answer of a search comes into view
  expect(await body(page).evaluate((el) => el.scrollHeight - el.clientHeight)).toBeGreaterThan(0);
  for (const testid of FOOTER) await expect(id(page, testid)).toBeInViewport({ ratio: 1 });
  await search(page, 'no-such-name');
  await expect(status(page)).toContainText('Nothing found');
  await expect(status(page)).toBeInViewport({ ratio: 1 });
  for (const testid of FOOTER) await expect(id(page, testid)).toBeInViewport({ ratio: 1 });

  expect(await page.evaluate(() => window.sshdeckBack())).toBe(true);
  await expect(dialog(page)).toHaveCount(0);
});
