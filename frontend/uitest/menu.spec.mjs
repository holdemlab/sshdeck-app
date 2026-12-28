// The menu of the terminal, the search in its history, reset and the saved
// log. The hex shell shows what reaches the server.
import { readFile, readdir } from 'node:fs/promises';
import path from 'node:path';
import { test, expect, id, load, calls, connect, buffer, expectBuffer, joined, visible, tabs, isPhone,
  write } from './fixtures.mjs';

const menu = (page) => page.locator('.menu:not(.submenu)');
const submenu = (page) => page.locator('.menu.submenu');
const host = (page) => visible(page, 'terminal').locator('.term-host');
const screen = (page) => host(page).locator('.xterm-screen');
const keyboard = (page) => host(page).locator('textarea');

const rightClick = async (page, { shift = false, position = { x: 200, y: 100 } } = {}) => {
  if (shift) await page.keyboard.down('Shift');
  await screen(page).click({ button: 'right', position });
  if (shift) await page.keyboard.up('Shift');
};
const choose = async (page, ...items) => {
  for (const item of items) await id(page, item).click();
  await expect(menu(page)).toHaveCount(0);
};

// What a program or the pointer would select, by the columns of a row.
const onTerm = async (page, n, fn, arg) =>
  (await page.evaluateHandle((i) => window.sshdeckDebug.terminal(i), n)).evaluate(fn, arg);
const selectBeforeCursor = (page, n, length) => onTerm(page, n, (t, len) => {
  const b = t.buffer.active;
  t.select(b.cursorX - len, b.baseY + b.cursorY, len);
}, length);
const hasSelection = (page, n) => onTerm(page, n, (t) => t.hasSelection());
const selectFirstLine = (page) => screen(page).click({ clickCount: 3, position: { x: 10, y: 5 } });
const clipboard = (page) => page.evaluate(() => navigator.clipboard.readText());

async function session(page, config = 'lab/hex') {
  const n = await connect(page, config);
  await screen(page).click();
  const received = (hex) => expect.poll(() => joined(page, n), `sent ${hex}`).toBe('ready' + hex);
  return { n, received };
}

// A full-screen program that reports the mouse and takes bracketed paste.
async function fullScreen(page, n) {
  await page.keyboard.press('Control+n');
  await expectBuffer(page, n, 'fullscreen');
}

test.describe('on a desktop', () => {
  test.beforeEach(async ({ context, page }, info) => {
    test.skip(isPhone(info), 'a fine pointer');
    await page.evaluate(() => {
      window.id = (testid) => document.querySelector(`[data-testid="${testid}"]`);
    });
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  });

  test('a right click opens the menu at the pointer, Escape gives the keyboard back', async ({ page }) => {
    const { received } = await session(page);
    await page.evaluate(() => window.addEventListener('contextmenu', (e) => { window.lastMenu = e; }, true));
    const box = await screen(page).boundingBox();
    await rightClick(page);
    await expect(menu(page)).toBeVisible();
    expect(await page.evaluate(() => window.lastMenu.defaultPrevented), 'no menu of the browser').toBe(true);
    const at = await menu(page).boundingBox();
    expect(Math.abs(at.x - (box.x + 200))).toBeLessThanOrEqual(1);
    expect(Math.abs(at.y - (box.y + 100))).toBeLessThanOrEqual(1);
    const items = menu(page).locator('[role="menuitem"]');
    expect(await items.evaluateAll((all) => all.map((el) => el.dataset.testid)))
      .toEqual(['ctx-copy', 'ctx-paste', 'ctx-cut', 'ctx-find', 'ctx-terminal', 'ctx-save-log']);
    await expect(items).toHaveText(['Copy', 'Paste', 'Cut', 'Find', 'Terminal', 'Save session to a log']);
    await page.keyboard.press('Escape');
    await expect(menu(page)).toHaveCount(0);
    await expect(keyboard(page)).toBeFocused();
    await page.keyboard.type('.');
    await received('2e');

    // at the far corner the menu stays inside the window
    await rightClick(page, { position: { x: box.width - 3, y: box.height - 3 } });
    const corner = await menu(page).boundingBox();
    const view = page.viewportSize();
    expect(corner.x + corner.width).toBeLessThanOrEqual(view.width - 8 + 0.5);
    expect(corner.y + corner.height).toBeLessThanOrEqual(view.height - 8 + 0.5);
    // and a submenu without room on the right opens to the left
    await id(page, 'ctx-terminal').click();
    const sub = await submenu(page).boundingBox();
    expect(sub.x + sub.width).toBeLessThanOrEqual(corner.x + 1);
    expect(sub.y + sub.height).toBeLessThanOrEqual(view.height);
  });

  test('the keyboard walks the menu and its submenus past disabled items', async ({ page }) => {
    await session(page);
    await rightClick(page);
    const focused = (item) => expect(id(page, item)).toBeFocused();
    const press = async (key, item) => {
      await page.keyboard.press(key);
      await focused(item);
    };
    await focused('ctx-paste');
    await press('ArrowDown', 'ctx-find');
    await expect(id(page, 'ctx-find')).toHaveAttribute('aria-haspopup', 'menu');
    await expect(id(page, 'ctx-find')).toHaveAttribute('aria-expanded', 'false');
    await press('ArrowRight', 'ctx-find-history');
    await expect(id(page, 'ctx-find')).toHaveAttribute('aria-expanded', 'true');
    await expect(submenu(page).locator('[role="menuitem"]'))
      .toHaveText(['Search in the terminal history', 'Search in the file system']);
    await press('ArrowDown', 'ctx-find-files');
    await press('ArrowUp', 'ctx-find-history');
    await press('ArrowLeft', 'ctx-find');
    await expect(submenu(page)).toHaveCount(0);
    await press('ArrowDown', 'ctx-terminal');
    await press('Enter', 'ctx-reset');
    await expect(submenu(page).locator('[role="menuitem"]')).toHaveText(['Reset', 'Reset and clear']);
    await press('ArrowDown', 'ctx-reset-clear');
    await press('Escape', 'ctx-terminal');
    await expect(submenu(page)).toHaveCount(0);
    await expect(menu(page)).toBeVisible();
    await press('ArrowDown', 'ctx-save-log');
    await press('ArrowDown', 'ctx-paste');
    await press('ArrowUp', 'ctx-save-log');
    await page.keyboard.press('Escape');
    await expect(menu(page)).toHaveCount(0);

    await rightClick(page);
    await id(page, 'ctx-find').hover();
    await expect(id(page, 'ctx-find-history')).toBeVisible();
  });

  test('the submenu waits for the pointer on its way to it', async ({ page }) => {
    await session(page);
    await rightClick(page);
    const centre = async (item) => {
      const box = await id(page, item).boundingBox();
      return [box.x + box.width / 2, box.y + box.height / 2];
    };
    await id(page, 'ctx-terminal').hover();
    await expect(submenu(page)).toBeVisible();
    // straight to the second item, across "Save session to a log"
    const target = await centre('ctx-reset-clear');
    const from = await id(page, 'ctx-terminal').boundingBox();
    await page.mouse.move(from.x + 8, from.y + from.height / 2);
    await page.evaluate(() => id('ctx-save-log').addEventListener('pointerenter', () => { window.crossed = true; }));
    const across = await id(page, 'ctx-save-log').boundingBox();
    // few moves: within the delay on a slow machine too
    await page.mouse.move(across.x + across.width - 8, across.y + across.height / 2);
    await page.mouse.move(...target);
    expect(await page.evaluate(() => window.crossed), 'the way crosses another item').toBe(true);
    await page.waitForTimeout(300);
    await expect(id(page, 'ctx-reset-clear')).toBeVisible();

    // back to the parent, out and back again: nothing closes
    await id(page, 'ctx-terminal').hover();
    await id(page, 'ctx-save-log').hover();
    await id(page, 'ctx-terminal').hover();
    await page.waitForTimeout(300);
    await expect(submenu(page)).toBeVisible();

    // a pointer that stays on another item closes it, after the delay
    await page.evaluate(() => {
      id('ctx-save-log').addEventListener('pointerenter', () => { window.left = performance.now(); }, { once: true });
      new MutationObserver((_, watch) => {
        if (document.querySelector('.menu.submenu')) return;
        window.shutAt = performance.now();
        watch.disconnect();
      }).observe(document.body, { childList: true, subtree: true });
    });
    await id(page, 'ctx-save-log').hover();
    await expect(submenu(page)).toHaveCount(0);
    expect(await page.evaluate(() => window.shutAt - window.left)).toBeGreaterThanOrEqual(290);

    // a click acts at once
    await id(page, 'ctx-terminal').hover();
    await expect(submenu(page)).toBeVisible();
    const atOnce = await id(page, 'ctx-find').evaluate(async (el) => {
      el.click();
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
      return !!id('ctx-find-history') && !id('ctx-reset');
    });
    expect(atOnce).toBe(true);
  });

  test('a selection made with the mouse stays while output comes under the find bar', async ({ page }) => {
    const n = await connect(page, 'lab/echo');
    await screen(page).click();
    await page.keyboard.type('zqx other');
    await expectBuffer(page, n, 'zqx other');
    await page.keyboard.press('Control+Shift+F');
    await page.keyboard.type('zqx');
    await expect(id(page, 'find-count')).toHaveText('1 of 1');

    const word = await onTerm(page, n, (t) => {
      const b = t.buffer.active;
      for (let y = 0; y < t.rows; y++) {
        const x = b.getLine(b.viewportY + y).translateToString(true).indexOf('other');
        if (x >= 0) return { col: (x + 2) / t.cols, row: (y + 0.5) / t.rows };
      }
    });
    const box = await screen(page).boundingBox();
    await screen(page).dblclick({ position: { x: word.col * box.width, y: word.row * box.height } });
    const selection = () => onTerm(page, n, (t) => t.getSelection());
    expect(await selection()).toBe('other');
    for (const more of [' one', ' two']) {
      await write(page, n, more);
      await expectBuffer(page, n, more);
      await page.waitForTimeout(300); // the search follows output 200 ms late
      expect(await selection()).toBe('other');
    }
    await rightClick(page);
    await choose(page, 'ctx-copy');
    await expect.poll(() => clipboard(page)).toBe('other');

    // the next step of the search follows the output again
    await id(page, 'find-next').click();
    await expect.poll(selection).toBe('zqx');
    await write(page, n, ' zqx');
    await expect(id(page, 'find-count')).toHaveText(/ of 2$/);
  });

  test('copy needs a selection, takes it and drops it', async ({ page }) => {
    const { n, received } = await session(page);
    await rightClick(page);
    await expect(id(page, 'ctx-copy')).toBeDisabled();
    await expect(id(page, 'ctx-cut')).toBeDisabled();
    await page.keyboard.press('Escape');

    await screen(page).dblclick({ position: { x: 10, y: 5 } }); // a word of output
    await rightClick(page);
    await expect(id(page, 'ctx-copy')).toBeEnabled();
    await expect(id(page, 'ctx-cut')).toBeDisabled();
    await choose(page, 'ctx-copy');
    await expect.poll(() => clipboard(page)).toBe('ready');
    await expect.poll(() => hasSelection(page, n)).toBe(false);
    await expect(keyboard(page)).toBeFocused();
    await page.keyboard.type('.');
    await received('2e');
  });

  test('the selection stays until the text is in the clipboard', async ({ page }) => {
    const { n } = await session(page);
    await page.evaluate(() => {
      navigator.clipboard.writeText = (text) => new Promise((resolve) => {
        window.asked = text;
        window.written = resolve;
      });
    });
    await selectFirstLine(page);
    await page.keyboard.press('Control+Shift+C');
    await expect.poll(() => page.evaluate(() => window.asked)).toContain('ready');
    expect(await hasSelection(page, n)).toBe(true);
    await page.evaluate(() => window.written());
    await expect.poll(() => hasSelection(page, n)).toBe(false);
  });

  test('more text than the clipboard of Linux bears is not copied, and a message says so', async ({ page }) => {
    const { n } = await session(page);
    // the older text forms that GTK offers double every byte beyond ASCII
    const fill = (letter, lines) => onTerm(page, n, (t, [char, count]) => new Promise((done) => {
      t.reset();
      t.write(char.repeat(63).concat('\r\n').repeat(count), done);
    }), [letter, lines]);
    const copyAll = async (keys) => {
      await keyboard(page).focus(); // the button of the message had it
      await onTerm(page, n, (t) => t.selectAll());
      await page.keyboard.press(keys);
    };
    for (const [letter, fits, tooMany] of [['z', 3700, 3900], ['ї', 950, 1000]]) {
      for (const keys of ['Control+Shift+C', 'Control+Insert']) {
        await fill(letter, fits);
        await copyAll(keys);
        await expect.poll(async () => (await clipboard(page)).length, `${letter} ${keys}`).toBeGreaterThan(fits * 63);
        await page.evaluate(() => navigator.clipboard.writeText('before'));
        await fill(letter, tooMany);
        await copyAll(keys);
        await expect(id(page, 'toast')).toContainText('too much text for the clipboard');
        expect(await clipboard(page), `${letter} ${keys}`).toBe('before');
        expect(await hasSelection(page, n), 'the selection stays').toBe(true);
        await id(page, 'toast').getByRole('button').click();
        await expect(id(page, 'toast')).toHaveCount(0);
      }
    }
  });

  test('cut copies what ends at the cursor and deletes as many characters', async ({ page }) => {
    const { n, received } = await session(page);
    await page.keyboard.type('abc');
    await received('616263');
    await selectBeforeCursor(page, n, 3);
    await rightClick(page);
    await expect(id(page, 'ctx-cut')).toBeEnabled();
    await choose(page, 'ctx-cut');
    await received('6162637f7f7f');
    expect(await clipboard(page)).toBe('263');
  });

  test('paste sends the clipboard, bracketed when the program asks', async ({ page }) => {
    const { n, received } = await session(page);
    // Server mode has no system clipboard: answer Wails' Clipboard.Text call.
    await page.route('**/wails/runtime', (route) => {
      const body = route.request().postDataJSON();
      if (body?.object !== 1 || body?.method !== 1) return route.fallback();
      return route.fulfill({ contentType: 'application/json', body: JSON.stringify('hi') });
    });
    await rightClick(page);
    await choose(page, 'ctx-paste');
    await received('6869');
    await fullScreen(page, n);
    await rightClick(page, { shift: true });
    await choose(page, 'ctx-paste');
    await expectBuffer(page, n, '1b5b3230307e68691b5b3230317e');
  });

  test('without a connection nothing can be pasted or cut', async ({ page }) => {
    const { n } = await session(page);
    await page.evaluate((i) => window.sshdeckDebug.api.disconnect(i), n);
    await expect(tabs(page).first()).toHaveAttribute('data-state', 'closed');
    await host(page).dispatchEvent('contextmenu', { clientX: 500, clientY: 300 });
    await expect(id(page, 'ctx-paste')).toBeDisabled();
    await expect(id(page, 'ctx-cut')).toBeDisabled();
    await expect(id(page, 'ctx-save-log')).toBeEnabled();
  });

  test('while a program uses the mouse the right click is its own, Shift or a selection open the menu', async ({ page }) => {
    const { n } = await session(page);
    await fullScreen(page, n);
    await page.evaluate(() => window.addEventListener('contextmenu', (e) => { window.lastMenu = e; }, true));
    await rightClick(page);
    await expectBuffer(page, n, '1b5b3c323b'); // an SGR report of the right button
    await expect(menu(page)).toHaveCount(0);
    expect(await page.evaluate(() => window.lastMenu.defaultPrevented), 'no menu of the browser').toBe(true);
    await rightClick(page, { shift: true });
    await expect(menu(page)).toBeVisible();
    await page.keyboard.press('Escape');
    await onTerm(page, n, (t) => t.select(0, t.buffer.active.baseY, 4));
    await rightClick(page);
    await expect(menu(page)).toBeVisible();
    await expect(id(page, 'ctx-copy')).toBeEnabled();
  });

  test('reset puts the modes back but bracketed paste, keeps the text and types nothing', async ({ page }) => {
    const { n } = await session(page);
    await fullScreen(page, n);
    const made = calls(page);
    await rightClick(page, { shift: true });
    await choose(page, 'ctx-terminal', 'ctx-reset');
    const modes = () => onTerm(page, n, (t) => [t.modes.mouseTrackingMode, t.modes.bracketedPasteMode,
      t.buffer.active.type]);
    await expect.poll(modes).toEqual(['none', true, 'normal']);
    await expectBuffer(page, n, 'ready');
    expect(made).not.toContain('Write');
    await rightClick(page);
    await choose(page, 'ctx-terminal', 'ctx-reset-clear');
    await expect.poll(() => made).toContain('ClearOutput');
    expect((await modes())[1]).toBe(true);

    // a new connection resets that mode too
    await page.evaluate((i) => window.sshdeckDebug.api.disconnect(i), n);
    await expect(tabs(page).first()).toHaveAttribute('data-state', 'closed');
    await page.evaluate((i) => window.sshdeckDebug.api.reconnect(i), n);
    await expect(tabs(page).first()).toHaveAttribute('data-state', 'connected');
    await expect.poll(async () => (await modes())[1]).toBe(false);
  });

  test('reset and clear drops the scrollback, also for a page that comes later', async ({ page, app }) => {
    const { n } = await session(page);
    await page.keyboard.press('Control+p'); // 4000 lines of scrollback
    await expectBuffer(page, n, 'probe-done');
    const made = calls(page);
    const told = page.waitForResponse((r) => r.request().postData()?.includes('.Service.ClearOutput"'));
    await rightClick(page);
    await choose(page, 'ctx-terminal', 'ctx-reset-clear');
    expect((await told).ok()).toBe(true);
    const cleared = async () => {
      await expect.poll(() => buffer(page, n)).not.toContain('filler');
      expect(await buffer(page, n)).not.toContain('ready');
    };
    await cleared();
    await expectBuffer(page, n, 'probe-done'); // the line of the cursor stays
    expect(await onTerm(page, n, (t) => t.buffer.active.baseY)).toBe(0);
    expect(made).not.toContain('Write');

    await load(page, app.url);
    await expect(tabs(page).first()).toHaveAttribute('data-state', 'connected');
    await screen(page).click();
    await page.keyboard.type('.');
    await expectBuffer(page, n, '2e');
    await cleared();
    expect(await buffer(page, n)).not.toContain('probe-done');
  });

  test('the log holds the whole history and the screen of a full-screen program', async ({ page, app }) => {
    const { n } = await session(page);
    await page.keyboard.press('Control+p');
    await expectBuffer(page, n, 'probe-done');
    await fullScreen(page, n);
    await rightClick(page, { shift: true });
    await choose(page, 'ctx-save-log');
    const toast = id(page, 'toast').filter({ hasText: 'Log saved:' });
    await expect(toast).toBeVisible();
    const files = await readdir(app.saveDir);
    expect(files).toHaveLength(1);
    expect(files[0]).toMatch(/^sshdeck-hex-\d{8}-\d{6}\.log$/);
    await expect(toast).toContainText(`Log saved: ${files[0]}`);
    const log = await readFile(path.join(app.saveDir, files[0]), 'utf8');
    expect(log.startsWith('ready\n')).toBe(true);
    expect(log).toContain('filler filler');
    expect(log).toContain('probe-done');
    expect(log).toMatch(/\n\n[^]*fullscreen\n$/);
    expect(log.endsWith('\n\n')).toBe(false);

    // a closed dialog is silent
    await id(page, 'toast-close').click();
    await page.evaluate(() => {
      window.sshdeckDebug.api.saveLog = () => {
        window.canceled = true;
        return Promise.reject({ code: 'E_CANCELED', message: 'not saved' });
      };
    });
    await rightClick(page, { shift: true });
    await choose(page, 'ctx-save-log');
    await expect.poll(() => page.evaluate(() => window.canceled)).toBe(true);
    await expect(id(page, 'toast')).toHaveCount(0);
  });

  test('the find bar counts, walks and wraps the matches and can match case', async ({ page }) => {
    const n = await connect(page, 'lab/echo');
    await screen(page).click();
    await page.keyboard.type('zqx ZQX zqx');
    await expectBuffer(page, n, 'zqx ZQX zqx');
    await rightClick(page);
    await choose(page, 'ctx-find', 'ctx-find-history');
    await expect(id(page, 'find-bar')).toHaveAttribute('role', 'search');
    await expect(id(page, 'find-input')).toBeFocused();
    await expect(id(page, 'find-input')).toHaveAttribute('placeholder', 'Find in the history');
    await expect(id(page, 'find-count')).toHaveText('');
    await expect(id(page, 'find-case')).toHaveAttribute('aria-pressed', 'false');
    await page.keyboard.type('zqx');
    await expect(id(page, 'find-count')).toHaveText(/^[123] of 3$/);
    await expect(host(page).locator('.xterm-decoration').first()).toBeAttached();

    const first = Number((await id(page, 'find-count').textContent())[0]);
    const after = (steps) => expect(id(page, 'find-count')).toHaveText(`${((first - 1 + steps + 3) % 3) + 1} of 3`);
    await id(page, 'find-next').click();
    await after(1);
    await id(page, 'find-next').click();
    await after(2);
    await id(page, 'find-next').click();
    await after(0);
    await id(page, 'find-prev').click();
    await after(-1);
    await id(page, 'find-input').press('Enter');
    await after(0);
    await id(page, 'find-input').press('Shift+Enter');
    await after(-1);

    await id(page, 'find-case').click();
    await expect(id(page, 'find-case')).toHaveAttribute('aria-pressed', 'true');
    await expect(id(page, 'find-count')).toHaveText(/^[12] of 2$/);
    await id(page, 'find-input').fill('(*[');
    await expect(id(page, 'find-count')).toHaveText('No matches');
    await id(page, 'find-input').fill('');
    await expect(id(page, 'find-count')).toHaveText('');

    await id(page, 'find-input').fill('zqx');
    await expect(host(page).locator('.xterm-decoration').first()).toBeAttached();
    await id(page, 'find-close').click();
    await expect(id(page, 'find-bar')).toHaveCount(0);
    await expect(host(page).locator('.xterm-decoration')).toHaveCount(0);
    await expect(keyboard(page)).toBeFocused();
  });

  test('Ctrl+Shift+F opens the bar, its Escape stays in the page, another tab closes it', async ({ page }) => {
    const { received } = await session(page);
    await page.keyboard.press('Control+Shift+F');
    await expect(id(page, 'find-input')).toBeFocused();
    await page.keyboard.type('ready');
    await expect(id(page, 'find-count')).toHaveText('1 of 1');
    await page.keyboard.press('Escape');
    await expect(id(page, 'find-bar')).toHaveCount(0);
    await expect(host(page).locator('.xterm-decoration')).toHaveCount(0);
    await expect(keyboard(page)).toBeFocused();
    await page.keyboard.type('.');
    await received('2e');

    await connect(page, 'lab/echo');
    await screen(page).click();
    await page.keyboard.press('Control+Shift+F');
    await expect(id(page, 'find-bar')).toBeVisible();
    await tabs(page).first().click();
    await expect(id(page, 'find-bar')).toHaveCount(0);
  });
});

// 1: whose menu opens goes by the pointer of the click, not by the device. The
// phone project has a coarse main pointer.
test('a mouse opens the menu, also where the main pointer is coarse', async ({ page }) => {
  await connect(page, 'lab/hex');
  await rightClick(page);
  await expect(menu(page)).toBeVisible();
  await expect(id(page, 'ctx-paste')).toBeEnabled();
});

// The events of a browser: pointer is the pointerType of contextmenu, or null
// where the event has none and the pointerdown before it tells.
const press = (page, down, pointer) => screen(page).evaluate((el, [first, type]) => {
  const at = { bubbles: true, cancelable: true, clientX: 100, clientY: 200, button: 2 };
  // at the target, after the listeners of the app above it: did they leave the
  // event alone, and may the Wails runtime hide the menu of the browser?
  let left = false;
  el.addEventListener('contextmenu', (e) => {
    left = !e.defaultPrevented && getComputedStyle(el).getPropertyValue('--default-contextmenu').trim() !== 'hide';
  }, { once: true });
  el.dispatchEvent(new PointerEvent('pointerdown', { ...at, pointerType: first }));
  el.dispatchEvent(type ? new PointerEvent('contextmenu', { ...at, pointerType: type })
    : new MouseEvent('contextmenu', at));
  return left;
}, [down, pointer]);

test('a finger keeps the menu of the browser, a pen gets ours', async ({ page }) => {
  await connect(page, 'lab/hex');
  for (const [down, pointer] of [['touch', 'touch'], ['mouse', 'touch'], ['touch', null]]) {
    expect(await press(page, down, pointer), `${down}, ${pointer}`).toBe(true);
    await expect(page.locator('.menu')).toHaveCount(0);
  }
  for (const [down, pointer] of [['pen', 'pen'], ['touch', 'mouse'], ['mouse', null], ['pen', null]]) {
    await press(page, down, pointer);
    await expect(menu(page), `${down}, ${pointer}`).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(menu(page)).toHaveCount(0);
  }
});
