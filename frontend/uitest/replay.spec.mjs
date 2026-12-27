// What a page that replays a session's output does with it. The
// logic does not depend on the layout, so these run once, on the desktop.
import { test, expect, id, connect, expectConnected, sessionAction, overlay, visible, isPhone, joined, write,
  paste } from './fixtures.mjs';

test.beforeEach(({}, info) => {
  test.skip(isPhone(info), 'the same code on both layouts');
});

// after is what follows the last mark: the hex the server printed since.
const after = async (page, n, mark) => (await joined(page, n)).split(mark).pop();
const ends = async (page, n, text) => (await joined(page, n)).endsWith(text);

// reload waits for the replay to show. In server mode the first replay can be
// lost before the event socket opens, which takes about 7 s to repair.
async function reload(page, n, done) {
  await page.reload();
  await page.waitForFunction(() => window.sshdeckDebug);
  expect(await expectConnected(page)).toBe(n);
  await expect.poll(done, { timeout: 15_000 }).toBe(true);
}

test('a new page does not bring back the modes of the connection before', async ({ page }, info) => {
  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x0e');
  await expect.poll(() => joined(page, n)).toContain('fullscreen');
  await sessionAction(page, info, 'btn-disconnect');
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await id(page, 'btn-reconnect').filter({ visible: true }).click();
  await expectConnected(page);
  await expect.poll(() => ends(page, n, 'ready')).toBe(true);

  await reload(page, n, () => ends(page, n, 'ready'));
  await visible(page, 'terminal').click(); // no mouse report
  await page.keyboard.type('hi');
  await page.keyboard.press('ArrowUp'); // ESC [ A, not ESC O A
  await paste(page, 'ok'); // not bracketed
  await expect.poll(() => after(page, n, 'ready')).toBe('68691b5b416f6b');
});

test('a new page keeps the modes of a program that is still running', async ({ page }) => {
  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x0e');
  await expect.poll(() => joined(page, n)).toContain('fullscreen');
  await reload(page, n, () => ends(page, n, 'fullscreen'));
  await visible(page, 'terminal').locator('textarea').focus(); // a click would report the mouse
  await page.keyboard.press('ArrowUp');
  await expect.poll(() => after(page, n, 'fullscreen')).toBe('1b4f41');
});

test('replayed queries are not answered again', async ({ page }) => {
  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x11');
  await expect.poll(() => joined(page, n)).toContain('asked');
  await visible(page, 'terminal').click();
  await page.keyboard.type('y');
  await expect.poll(() => ends(page, n, '79')).toBe(true);
  const tail = await after(page, n, 'asked');
  expect(tail, 'the live terminal answered').toContain('1b5b');

  await reload(page, n, async () => (await after(page, n, 'asked')) === tail);
  await visible(page, 'terminal').click();
  await page.keyboard.type('z');
  await expect.poll(() => ends(page, n, '7a')).toBe(true);
  expect(await after(page, n, 'asked')).toBe(tail + '7a');
});

test('focus changes during a replay are not reported', async ({ page }) => {
  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x10');
  await expect.poll(() => joined(page, n)).toContain('probe-done');
  // Switching focus reports on may itself report the focus, live: let that
  // arrive and remember it.
  await visible(page, 'terminal').click();
  await page.keyboard.type('y');
  await expect.poll(() => ends(page, n, '79')).toBe(true);
  const tail = await after(page, n, 'probe-done');
  // From the start of the next page, the terminal loses and gets the focus all the time.
  await page.addInitScript(() => setInterval(() => {
    const area = document.querySelector('[data-testid="terminal"] textarea');
    area?.blur();
    area?.focus();
  }, 0));
  await reload(page, n, async () => (await joined(page, n)).includes('probe-done'));
  await page.keyboard.type('x');
  await expect.poll(() => ends(page, n, '78')).toBe(true);
  expect(await after(page, n, 'probe-done')).toBe(tail + '78');
});
