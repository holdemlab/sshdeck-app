// Where the terminal sits in its place, on a desktop and on a phone.
import { test, expect, id, connect, isPhone, visible } from './fixtures.mjs';

test.beforeEach(async ({ page }, info) => {
  await connect(page, 'lab/hex');
  await expect(id(page, 'app')).toHaveAttribute('data-layout', isPhone(info) ? 'phone' : 'desktop');
});

const measure = (page) => visible(page, 'terminal').locator('.term-host').evaluate((host) => {
  const box = (selector) => host.querySelector(selector).getBoundingClientRect();
  const rows = host.querySelectorAll('.xterm-rows > div');
  const h = host.getBoundingClientRect();
  return {
    host: h.height,
    rows: rows.length,
    cell: box('.xterm-screen').height / rows.length,
    below: rows[rows.length - 1].getBoundingClientRect().bottom - h.bottom,
    shift: { x: box('.xterm').left - h.left, y: box('.xterm').top - h.top },
  };
});

// The rows are those of the present height: no more, and no room for another.
// That is how the fit counts them, so it is also how to tell that it has run.
async function fitted(page) {
  let got;
  await expect.poll(async () => {
    got = await measure(page);
    return got.rows > 0 && got.rows * got.cell <= got.host + 0.5 && (got.rows + 1) * got.cell > got.host + 0.5;
  }, { message: 'the terminal is fitted to its place' }).toBe(true);
  return got;
}

// One pixel at a time over a whole row, so that every remainder of the height
// occurs, whatever the font of the machine makes the row.
test('the last row is wholly visible at every height', async ({ page }) => {
  const { width, height } = page.viewportSize();
  const first = await fitted(page);
  const cut = [];
  for (let less = 0; less < Math.ceil(first.cell); less++) {
    await page.setViewportSize({ width, height: height - less });
    await expect.poll(async () => (await measure(page)).host, { message: 'the place shrinks with the window' })
      .toBe(first.host - less);
    const { below } = await fitted(page);
    if (below > 0.5) cut.push({ height: height - less, hidden: below });
  }
  expect(cut, 'window heights that cut the last row, and by how many pixels').toEqual([]);
});

test('the screen starts in the top left corner of its place', async ({ page }) => {
  expect((await fitted(page)).shift).toEqual({ x: 0, y: 0 });
});

test('the terminal keeps its margins', async ({ page }, info) => {
  await expect(visible(page, 'terminal')).toHaveCSS('margin', isPhone(info) ? '4px 0px 2px 4px' : '6px 0px 4px 8px');
});
