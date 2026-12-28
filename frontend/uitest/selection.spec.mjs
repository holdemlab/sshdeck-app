// A program that follows every move of the mouse (?1003h) does not take the
// selection away. The hex shell shows what reaches the server.
import { test, expect, id, connect, joined, visible, isPhone } from './fixtures.mjs';

const onTerm = async (page, n, fn, arg) =>
  (await page.evaluateHandle((i) => window.sshdeckDebug.terminal(i), n)).evaluate(fn, arg);
const selection = (page, n) => onTerm(page, n, (t) => t.getSelection());

// The mouse reports the server got, in SGR: the button code and the row.
const reports = async (page, n) => [...Buffer.from((await joined(page, n)).replace(/^ready/, ''), 'hex').toString()
  .matchAll(/\x1b\[<(\d+);\d+;(\d+)[Mm]/g)].map(([, button, row]) => ({ button: Number(button), row: Number(row) }));
// the rows of the reports of a move with no button pressed, Shift or not
const moved = async (page, n) => (await reports(page, n))
  .filter((r) => (r.button & 32) && (r.button & 3) === 3).map((r) => r.row);

// session is a hex shell under such a program; at gives the point of a cell.
async function session(page) {
  const n = await connect(page, 'lab/hex');
  await onTerm(page, n, (t) => new Promise((done) => t.write('\x1b[?1003h\x1b[?1006h', done)));
  const box = await visible(page, 'terminal').locator('.xterm-screen').boundingBox();
  const { cols, rows } = await onTerm(page, n, (t) => ({ cols: t.cols, rows: t.rows }));
  const at = (col, row) => [box.x + (col * box.width) / cols, box.y + ((row - 0.5) * box.height) / rows];
  return { n, at };
}

// Shift-drag over "ready" in the first row.
async function select(page, n, at) {
  await page.keyboard.down('Shift');
  await page.mouse.move(...at(0.1, 1));
  await page.mouse.down();
  await page.mouse.move(...at(5, 1), { steps: 5 });
  await page.mouse.up();
  await page.keyboard.up('Shift');
  expect(await selection(page, n)).toBe('ready');
}

test.beforeEach(({}, info) => test.skip(isPhone(info), 'a mouse'));

test('moving the mouse keeps the selection, and Copy takes it', async ({ page }) => {
  await page.evaluate(() => {
    window.copied = [];
    navigator.clipboard.writeText = async (text) => { window.copied.push(text); };
  });
  // Wails' Clipboard.SetText (object 1, method 0) must not reach a real clipboard
  await page.route('**/wails/runtime', (route) => (route.request().postDataJSON()?.object === 1
    ? route.fulfill({ contentType: 'application/json', body: '""' }) : route.fallback()));
  const { n, at } = await session(page);

  await page.mouse.move(...at(20, 10));
  await expect.poll(() => moved(page, n), 'without a selection a move is reported').toContain(10);

  await select(page, n, at);
  await page.mouse.move(...at(20, 15), { steps: 4 });
  await page.keyboard.down('Shift');
  await page.mouse.move(...at(30, 16), { steps: 4 });
  expect(await selection(page, n)).toBe('ready');
  await page.mouse.click(...at(30, 16), { button: 'right' }); // the program has the mouse: Shift
  await page.keyboard.up('Shift');
  await expect(id(page, 'ctx-copy')).toBeEnabled();
  await id(page, 'ctx-copy').click();
  await expect.poll(() => page.evaluate(() => window.copied)).toEqual(['ready']);
  await expect.poll(() => selection(page, n)).toBe('');

  // the copy took the selection away, so moves are the program's again
  await page.mouse.move(...at(20, 22));
  await expect.poll(() => moved(page, n)).toContain(22);
  // that report came after any of the moves above would have
  expect((await moved(page, n)).filter((row) => row === 15 || row === 16), 'moves over a selection').toEqual([]);
});

test('a key, a click and the wheel reach the program as before, and moves follow', async ({ page }) => {
  const { n, at } = await session(page);
  const got = (what, match) => expect.poll(async () => (await reports(page, n)).some(match), what).toBe(true);

  await select(page, n, at);
  await page.keyboard.type('~');
  await expect.poll(() => selection(page, n)).toBe('');
  await expect.poll(() => joined(page, n)).toMatch(/7e/);
  await page.mouse.move(...at(20, 12));
  await expect.poll(() => moved(page, n)).toContain(12);

  await select(page, n, at); // a second drag over an old selection works too
  await page.mouse.move(...at(20, 14));
  await page.mouse.down();
  await page.mouse.up();
  await got('the click', (r) => r.button === 0 && r.row === 14);
  expect(await selection(page, n)).toBe('');
  await page.mouse.move(...at(20, 18));
  await expect.poll(() => moved(page, n)).toContain(18);

  await select(page, n, at);
  await page.mouse.move(...at(20, 20));
  await page.mouse.wheel(0, 120);
  await got('the wheel', (r) => r.button === 65);
});
