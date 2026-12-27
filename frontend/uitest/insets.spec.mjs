// Safe-area insets. The browser has none, so the test sets the --safe-*
// properties and measures where things end up.
import { test, expect, id, visible, isPhone, sidebar, row, rowAction, addMenu, connect, sessionAction }
  from './fixtures.mjs';

const INSET = { top: 41, right: 20, bottom: 48, left: 12 };

test.beforeEach(async ({ page }) => {
  await page.evaluate((inset) => {
    for (const [side, px] of Object.entries(inset)) {
      document.documentElement.style.setProperty(`--safe-${side}`, `${px}px`);
    }
  }, INSET);
});

const style = (locator, property) => locator.evaluate((el, p) => getComputedStyle(el)[p], property);
const rect = (locator) => locator.evaluate((el) => {
  const r = el.getBoundingClientRect();
  return { top: r.top, bottom: r.bottom, height: innerHeight };
});

// expectSafe: every visible match is at least margin px inside the safe box,
// which is the app without the insets. A scrolled list is scrolled to it.
async function expectSafe(locator, margin = 0) {
  await expect(locator.first()).toBeVisible();
  await expect.poll(() => locator.evaluateAll((els, [inset, m]) => {
    const app = document.querySelector('[data-testid="app"]').getBoundingClientRect();
    return els.filter((el) => el.checkVisibility()).flatMap((el) => {
      el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      const r = el.getBoundingClientRect();
      const out = r.left < app.left + inset.left + m - 0.5 || r.top < app.top + inset.top + m - 0.5
        || r.right > app.right - inset.right - m + 0.5 || r.bottom > app.bottom - inset.bottom - m + 0.5;
      const name = el.dataset.testid || el.getAttribute('aria-label') || el.textContent.trim().slice(0, 30);
      return out ? [`${name}: x ${Math.round(r.left)}..${Math.round(r.right)} y ${Math.round(r.top)}..${Math.round(r.bottom)}`] : [];
    });
  }, [INSET, margin]), 'outside the safe box').toEqual([]);
}

test('dialogs keep their title and buttons clear of the bars', async ({ page }, info) => {
  await expect.poll(() => style(id(page, 'app'), 'padding')).toBe('41px 20px 48px 12px');
  const openers = {
    'dlg-session': () => addMenu(page, 'menu-add-session'),
    'dlg-folder': () => addMenu(page, 'menu-add-folder'),
    'dlg-settings': async () => { await sidebar(page); await id(page, 'btn-settings').click(); },
    'dlg-keys': async () => { await sidebar(page); await id(page, 'btn-keys').click(); },
    'dlg-confirm': () => rowAction(page, row(page, 'lab/echo'), 'act-delete'),
  };
  for (const [testid, openIt] of Object.entries(openers)) {
    await test.step(testid, async () => {
      await openIt();
      const dialog = id(page, testid);
      await expectSafe(dialog.getByRole('heading').first());
      await expectSafe(dialog.getByRole('button'));
      // on a phone the surface itself goes under the bars
      if (isPhone(info) && (testid === 'dlg-session' || testid === 'dlg-settings')) {
        await expect.poll(async () => {
          const r = await rect(dialog);
          return r.top <= 0.5 && r.bottom >= r.height - 0.5;
        }, `${testid} spans the height`).toBe(true);
      }
      if (isPhone(info) && testid === 'dlg-confirm') {
        await expect.poll(async () => {
          const r = await rect(dialog);
          return r.bottom >= r.height - 0.5;
        }, 'the sheet touches the bottom').toBe(true);
      }
      await (testid === 'dlg-confirm' ? id(page, 'confirm-cancel')
        : dialog.getByRole('button', { name: 'Close', exact: true })).click();
      await expect(dialog).toHaveCount(0);
    });
  }
});

test('the drawer and the menus stay clear of the bars', async ({ page }, info) => {
  await sidebar(page);
  if (isPhone(info)) {
    await expect.poll(async () => {
      const r = await rect(id(page, 'sidebar'));
      return r.top <= 0.5 && r.bottom >= r.height - 0.5;
    }, 'the drawer spans the height').toBe(true);
    for (const testid of ['btn-add', 'search', 'btn-keys', 'btn-settings']) await expectSafe(id(page, testid));
  }
  await id(page, 'btn-add').click();
  await expectSafe(page.getByRole('menu').getByRole('menuitem'), 8);
});

test('a session, its toast and its tunnels stay clear of the bars', async ({ page }, info) => {
  await connect(page, 'lab/hex');
  await expectSafe(id(page, 'tabs'));
  // any failure message will do: the clipboard call is refused
  await page.route('**/wails/runtime', (route) =>
    (route.request().postDataJSON()?.object === 1 ? route.fulfill({ status: 500, body: 'no clipboard' }) : route.fallback()));
  if (isPhone(info)) {
    await expectSafe(id(page, 'keybar'));
    await id(page, 'key-paste').tap();
  } else {
    await visible(page, 'terminal').click();
    await page.keyboard.press('Control+Shift+V');
  }
  await expectSafe(id(page, 'toast'));
  if (isPhone(info)) {
    await id(page, 'toast-close').click();
    await id(page, 'more').click();
    await expectSafe(page.getByRole('menu').getByRole('menuitem'), 8);
    await page.keyboard.press('Escape');
  }
  await sessionAction(page, info, 'btn-tunnels');
  await expectSafe(id(page, 'panel-tunnels'));
});

test('the bottom inset gives way to the keyboard', async ({ page }, info) => {
  test.skip(!isPhone(info), 'soft keyboard');
  await connect(page, 'lab/hex');
  const app = id(page, 'app');
  const bottom = () => style(app, 'paddingBottom');
  await expect.poll(bottom).toBe('48px');

  await page.setViewportSize({ width: 393, height: 500 }); // the keyboard opens
  await expect.poll(bottom).toBe('0px');
  expect(await style(app, 'paddingTop')).toBe('41px');
  await expect.poll(async () => Math.round((await rect(id(page, 'keybar'))).bottom - (await rect(app)).bottom)).toBe(0);

  await page.setViewportSize({ width: 393, height: 851 });
  await expect.poll(bottom).toBe('48px');
  await page.setViewportSize({ width: 851, height: 393 }); // rotated
  await expect.poll(bottom).toBe('48px');
});
