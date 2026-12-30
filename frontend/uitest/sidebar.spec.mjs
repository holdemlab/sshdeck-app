// The session list: hiding it, and changing its width.
import { test, expect, id, load, calls, connect, sidebar, row, openSettings, isPhone, visible } from './fixtures.mjs';

const bar = (page) => id(page, 'sidebar');
const toggle = (page) => id(page, 'btn-sidebar-toggle');
const resizer = (page) => id(page, 'sidebar-resizer');
const width = async (page) => (await bar(page).boundingBox()).width;
const expectWidth = (page, px, message) => expect.poll(() => width(page), { message }).toBe(px);
const saves = (made) => made.filter((name) => name === 'SetSidebar').length;
// setStored stores the two settings behind the page's back.
const setStored = (page, px, collapsed) =>
  page.evaluate(([w, c]) => window.sshdeckDebug.api.setSidebar(w, c), [px, collapsed]);

// grab presses the handle and gives a function that moves the pointer to where
// the list would be that wide.
async function grab(page) {
  const handle = await resizer(page).boundingBox();
  const { x } = await bar(page).boundingBox();
  const y = handle.y + handle.height / 2;
  await page.mouse.move(handle.x + handle.width / 2, y);
  await page.mouse.down();
  return (px) => page.mouse.move(x + px, y, { steps: 5 });
}

async function drag(page, px) {
  await (await grab(page))(px);
  await page.mouse.up();
}

test.describe('desktop', () => {
  test.beforeEach(({}, info) => {
    test.skip(isPhone(info), 'the phone has a drawer');
  });

  test('the toggle leaves a narrow rail and brings the list back', async ({ page }) => {
    await connect(page);
    const screen = async () => (await visible(page, 'terminal').locator('.xterm-screen').boundingBox()).width;
    const narrow = await screen();
    await expect(bar(page)).toHaveAttribute('data-collapsed', 'false');
    await expect(toggle(page)).toHaveAttribute('aria-expanded', 'true');
    await expect(toggle(page)).toHaveAttribute('aria-label', 'Hide the session list');
    await expect(toggle(page)).toHaveAttribute('title', 'Hide the session list');

    await toggle(page).click();
    await expect(bar(page)).toHaveAttribute('data-collapsed', 'true');
    await expectWidth(page, 40);
    await expect(toggle(page)).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle(page)).toHaveAttribute('aria-label', 'Show the session list');
    await expect(toggle(page)).toHaveAttribute('title', 'Show the session list');
    await expect(toggle(page)).toBeFocused();
    await expect(bar(page).locator('button, input, [role=separator], [data-testid^="row-"]')).toHaveCount(1);
    await expect.poll(screen, { message: 'the terminal takes the room' }).toBeGreaterThan(narrow + 200);

    await toggle(page).click();
    await expect(bar(page)).toHaveAttribute('data-collapsed', 'false');
    await expectWidth(page, 280);
    await expect(toggle(page)).toBeFocused();
    await expect(row(page, 'lab/echo')).toBeVisible();
    await expect.poll(screen, { message: 'the terminal gives the room back' }).toBe(narrow);
  });

  test('both are remembered over a reload and a restart', async ({ page, app }) => {
    await drag(page, 230);
    await expectWidth(page, 230);
    const made = calls(page);
    await toggle(page).click();
    await expect.poll(() => saves(made)).toBe(1);

    await page.reload();
    await expect(bar(page)).toHaveAttribute('data-collapsed', 'true');
    await expectWidth(page, 40);

    await load(page, await app.restart());
    await expect(bar(page)).toHaveAttribute('data-collapsed', 'true');
    await toggle(page).click();
    await expectWidth(page, 230, 'the width from before the rail');
  });

  test('the handle drags the width within its limits and saves on release', async ({ page }) => {
    await expect(resizer(page)).toHaveAttribute('role', 'separator');
    await expect(resizer(page)).toHaveAttribute('aria-orientation', 'vertical');
    await expect(resizer(page)).toHaveAttribute('aria-label', 'Width of the session list');
    await expect(resizer(page)).toHaveCSS('cursor', 'col-resize');
    const made = calls(page);

    const to = await grab(page);
    await to(600);
    await expectWidth(page, 280, 'stops at the maximum');
    await to(230);
    await expectWidth(page, 230, 'follows the pointer');
    await expect(resizer(page)).toHaveAttribute('aria-valuenow', '230');
    expect(saves(made), 'nothing is saved while dragging').toBe(0);
    await page.mouse.up();
    await expect.poll(() => saves(made)).toBe(1);

    await drag(page, 10);
    await expectWidth(page, 200, 'stops at the minimum');
    await expect.poll(() => saves(made)).toBe(2);
  });

  test('the limit follows the window and the stored width stays', async ({ page }) => {
    await page.setViewportSize({ width: 3440, height: 800 });
    await expect(resizer(page)).toHaveAttribute('aria-valuemax', '516');
    await drag(page, 900);
    await expectWidth(page, 516);
    const made = calls(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    await expectWidth(page, 280);
    await expect(resizer(page)).toHaveAttribute('aria-valuemax', '280');
    await expect(resizer(page)).toHaveAttribute('aria-valuenow', '280');
    await page.setViewportSize({ width: 3440, height: 800 });
    await expectWidth(page, 516);
    expect(saves(made), 'a window resize saves nothing').toBe(0);
  });

  test('a drag that ends without its handle leaves the width free', async ({ page }) => {
    const to = await grab(page);
    await to(230);
    await expectWidth(page, 230);
    await page.setViewportSize({ width: 600, height: 800 });
    await expect(resizer(page)).toHaveCount(0);
    await page.mouse.up();
    await page.setViewportSize({ width: 1280, height: 800 });
    await resizer(page).press('Home');
    await expectWidth(page, 200);
    await resizer(page).press('End');
    await expectWidth(page, 280);
  });

  test('the keyboard changes the width, one save a press', async ({ page }) => {
    await expect(resizer(page)).toHaveAttribute('tabindex', '0');
    await expect(resizer(page)).toHaveAttribute('aria-valuemin', '200');
    await expect(resizer(page)).toHaveAttribute('aria-valuemax', '280');
    await expect(resizer(page)).toHaveAttribute('aria-valuenow', '280');
    await resizer(page).focus();
    const made = calls(page);
    let presses = 0;
    for (const [key, want] of [['ArrowLeft', 264], ['ArrowLeft', 248], ['ArrowRight', 264], ['Home', 200],
      ['ArrowRight', 216], ['End', 280], ['ArrowLeft', 264]]) {
      await page.keyboard.press(key);
      await expectWidth(page, want, key);
      await expect(resizer(page)).toHaveAttribute('aria-valuenow', String(want));
      await expect.poll(() => saves(made), key).toBe(++presses);
    }
    await page.reload();
    await expectWidth(page, 264);
  });

  // The page's own copy of the settings is out of date here, as it is for the
  // default keys: a save of the dialog must not put it back.
  test('saving the settings does not change the list', async ({ page }) => {
    await page.setViewportSize({ width: 3440, height: 800 });
    await openSettings(page, 'appearance');
    await id(page, 's-font-size').fill('18');
    await setStored(page, 400, false);
    await id(page, 'settings-save').click();
    await expect(id(page, 'dlg-settings')).toHaveCount(0);
    await expectWidth(page, 400);
    await page.reload();
    await expectWidth(page, 400);
  });
});

test('a phone has the drawer as before, whatever is stored', async ({ page }, info) => {
  test.skip(!isPhone(info), 'the phone layout');
  await setStored(page, 400, true);
  await page.reload();
  await expect(id(page, 'app')).toHaveAttribute('data-layout', 'phone');
  await expect(toggle(page)).toHaveCount(0);
  await expect(resizer(page)).toHaveCount(0);
  await sidebar(page);
  await expect.poll(async () => Math.round(await width(page))).toBe(338); // 86 % of 393 is 337.98
  await expect(row(page, 'lab/echo')).toBeVisible();
  await expect(id(page, 'btn-settings')).toBeVisible();
  await expect(toggle(page)).toHaveCount(0);
  await expect(resizer(page)).toHaveCount(0);
});
