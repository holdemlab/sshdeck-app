// Android Back. Java only calls window.sshdeckBack() and is told through
// window.sshdeckAndroid.setBack() whether something is open, so the browser
// shows the whole page side.
import { test, expect, id, load, row, sidebar, open, rowAction, addMenu, openSettings, settingsSection, connect,
  sessionAction, trustHost, visible, tabs, overlay, prompt, activeTab, buffer, joined, calls, closeDrawer,
  isPhone } from './fixtures.mjs';

const back = (page) => page.evaluate(() => window.sshdeckBack());

// What is open and who has the focus, once the page has settled.
const snapshot = (page) => page.evaluate(async () => {
  await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
  const name = (el) => el.dataset.testid || el.id || `${el.tagName} ${el.className}`;
  return {
    open: [...document.querySelectorAll('.menu, .modal, .sidebar.open, .tunnels.sheet')].map(name),
    focus: name(document.activeElement),
  };
});

// Each layer, how it is reached, and what of it must be gone afterwards.
function layers(page, info) {
  const inDialog = (testid) => expect(id(page, testid)).toBeVisible();
  const list = [
    ['menu', '.menu', async () => {
      await sidebar(page);
      await id(page, 'btn-add').click();
    }],
    ['confirm', '[data-testid=dlg-confirm]', async () => {
      await rowAction(page, row(page, 'lab/echo'), 'act-delete');
      await inDialog('dlg-confirm');
    }],
    ['session form', '[data-testid=dlg-session]', async () => {
      await addMenu(page, 'menu-add-session');
      await id(page, 'f-name').fill('typed');
    }],
    ['folder form', '[data-testid=dlg-folder]', async () => {
      await addMenu(page, 'menu-add-folder');
      await inDialog('dlg-folder');
    }],
    ['settings', '[data-testid=dlg-settings]', () => openSettings(page)],
    ['keys', '[data-testid=dlg-keys]', async () => {
      await sidebar(page);
      await id(page, 'btn-keys').click();
      await inDialog('dlg-keys');
    }],
    ['backup', '[data-testid=dlg-backup]', async () => {
      await openSettings(page, 'security');
      await id(page, 's-export').click();
      await id(page, 'backup-pass').fill('typed');
    }],
  ];
  if (isPhone(info)) {
    list.push(
      ['drawer', '.sidebar.open', async () => {
        await sidebar(page);
        await id(page, 'search').click();
      }],
      ['tunnels sheet', '.tunnels.sheet', async () => {
        await sessionAction(page, info, 'btn-tunnels');
        await id(page, 'f-tunnel').click();
      }],
    );
  }
  return list;
}

// Every layer above a live session, closed by Escape and
// then by Back, ends the same way; the session is sent nothing by either.
test('back closes each layer as escape does and sends the session nothing', async ({ page }, info) => {
  const n = await connect(page, 'lab/hex');
  await expect.poll(() => back(page), 'nothing is open').toBe(false);
  for (const [name, selector, reach] of layers(page, info)) {
    await test.step(name, async () => {
      const layer = page.locator(selector);
      await closeDrawer(page);
      await reach();
      await expect(layer).toHaveCount(1);
      await page.keyboard.press('Escape');
      await expect(layer).toHaveCount(0);
      const want = await snapshot(page);

      await closeDrawer(page);
      await reach();
      await expect(layer).toHaveCount(1);
      expect(await back(page), 'something was closed').toBe(true);
      await expect(layer).toHaveCount(0);
      await expect.poll(() => snapshot(page)).toEqual(want);
    });
  }
  await closeDrawer(page);
  await expect.poll(() => back(page), 'nothing is left').toBe(false);
  await expect(row(page, 'lab/echo'), 'the confirmation was not accepted').toHaveCount(1);
  expect(await buffer(page, n)).toBe('ready');
  // the probe works: a real Escape arrives as one byte
  await visible(page, 'terminal').click();
  await page.keyboard.press('Escape');
  await expect.poll(() => joined(page, n)).toBe('ready1b');
});

// One layer for each press, in order.
test('layers close one per press, the top one first', async ({ page }, info) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('20');
  await settingsSection(page, 'security');
  await id(page, 's-export').click(); // asks about the unsaved change
  await expect(id(page, 'dlg-confirm')).toBeVisible();

  expect(await back(page)).toBe(true);
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
  await expect(id(page, 'dlg-backup'), 'answered "no"').toHaveCount(0);
  await settingsSection(page, 'appearance');
  await expect(id(page, 's-font-size'), 'the edit is kept').toHaveValue('20');
  // Back does not depend on the focus
  await page.evaluate(() => document.activeElement.blur());
  expect(await back(page)).toBe(true);
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  if (isPhone(info)) {
    await expect(id(page, 'sidebar')).toBeInViewport();
    await id(page, 'btn-add').click();
    expect(await back(page), 'the menu over the drawer').toBe(true);
    await expect(page.locator('.menu')).toHaveCount(0);
    await expect(id(page, 'sidebar')).toBeInViewport();
    expect(await back(page), 'the drawer').toBe(true);
    await expect(id(page, 'sidebar')).not.toBeInViewport();
  }
  expect(await back(page)).toBe(false);
});

test('help closes before what is under it', async ({ page }, info) => {
  await addMenu(page, 'menu-add-session');
  await id(page, 'f-command').fill('htop');
  await id(page, 'help-command').click();
  expect(await back(page)).toBe(true);
  await expect(id(page, 'dlg-help')).toHaveCount(0);
  await expect(id(page, 'f-command'), 'the form keeps its text').toHaveValue('htop');
  expect(await back(page)).toBe(true);
  await expect(id(page, 'dlg-session')).toHaveCount(0);

  await closeDrawer(page);
  await connect(page, 'lab/hex');
  await sessionAction(page, info, 'btn-tunnels');
  await id(page, 'help-tunnels').click();
  expect(await back(page)).toBe(true);
  await expect(id(page, 'dlg-help')).toHaveCount(0);
  await expect(id(page, 'panel-tunnels')).toBeVisible();
  if (isPhone(info)) {
    // the drawer lies over the sheet
    await id(page, 'btn-drawer').click();
    expect(await back(page)).toBe(true);
    await expect(id(page, 'sidebar')).not.toBeInViewport();
    await expect(id(page, 'panel-tunnels')).toBeVisible();
    expect(await back(page)).toBe(true);
    await expect(id(page, 'panel-tunnels')).toHaveCount(0);
  }
  // beside the terminal, on a wide screen, the panel is no layer
  expect(await back(page)).toBe(false);
});

// What Back does beyond closing a layer.
test('back drops unsaved settings and forms, as Close does', async ({ page }) => {
  await openSettings(page, 'appearance');
  await id(page, 's-font-size').fill('20');
  expect(await back(page)).toBe(true);
  await closeDrawer(page);
  await openSettings(page, 'appearance');
  await expect(id(page, 's-font-size')).toHaveValue('14');
  expect(await back(page)).toBe(true);

  await closeDrawer(page);
  await addMenu(page, 'menu-add-session');
  await id(page, 'f-name').fill('not-saved');
  expect(await back(page)).toBe(true);
  await closeDrawer(page);
  await addMenu(page, 'menu-add-session');
  await expect(id(page, 'f-name')).toHaveValue('');
});

// A question of a session is cancelled, never answered.
for (const kind of ['hostkey', 'secret']) {
  test(`back cancels the ${kind} question of a session`, async ({ page }) => {
    await open(page, 'lab/echo');
    await expect(prompt(page)).toHaveAttribute('data-kind', 'hostkey');
    if (kind === 'secret') {
      await trustHost(page);
      await expect(prompt(page)).toHaveAttribute('data-kind', 'secret');
      await id(page, 'prompt-input').fill('half-typed');
    }
    const made = calls(page);
    expect(await back(page)).toBe(true);
    await expect(prompt(page)).toHaveCount(0);
    await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
    await expect(activeTab(page)).toHaveAttribute('data-state', 'closed');
    await expect(id(page, 'btn-reconnect').filter({ visible: true })).toBeVisible();
    expect(made).toContain('CancelPrompt');
    expect(made).not.toContain('Answer');
    const hosts = await page.evaluate(() => window.sshdeckDebug.api.knownHosts());
    expect(hosts).toHaveLength(kind === 'hostkey' ? 0 : 1);
  });
}

// With nothing open Back is not the page's, and no key is made up.
test('with nothing open back does nothing', async ({ page }) => {
  await page.evaluate(() => {
    window.keys = 0;
    window.addEventListener('keydown', () => { window.keys++; }, true);
  });
  const nothing = async (state) => {
    const before = await tabs(page).evaluateAll((all) => all.map((t) => [t.dataset.id, t.dataset.state]));
    await page.evaluate(() => { window.keys = 0; });
    expect(await back(page), state).toBe(false);
    expect(await page.evaluate(() => window.keys), `${state}: keys sent`).toBe(0);
    expect(await snapshot(page).then((s) => s.open), state).toEqual([]);
    expect(await tabs(page).evaluateAll((all) => all.map((t) => [t.dataset.id, t.dataset.state])), state).toEqual(before);
  };
  await expect(id(page, 'welcome')).toBeVisible();
  await nothing('welcome');
  await open(page, 'lab/silent');
  await expect(overlay(page)).toHaveAttribute('data-state', 'connecting');
  await nothing('connecting');
  await open(page, 'lab/dead');
  await expect(activeTab(page)).toHaveAttribute('data-state', 'error');
  await nothing('failed');
  await connect(page);
  await visible(page, 'terminal').click();
  await nothing('connected');
});

// Java is told in advance, once per change.
test('the page reports whether something is open', async ({ page, app }, info) => {
  await page.addInitScript(() => {
    window.backStates = [];
    window.sshdeckAndroid = { setBack: (open) => window.backStates.push(open) };
  });
  await load(page, app.url);
  const states = () => page.evaluate(() => window.backStates);
  await expect.poll(states).toEqual([false]);
  await openSettings(page);
  await expect.poll(states).toEqual([false, true]);
  await settingsSection(page, 'appearance');
  await id(page, 's-font-size').fill('20');
  await settingsSection(page, 'security');
  await id(page, 's-export').click(); // a confirmation over the settings
  await expect(id(page, 'dlg-confirm')).toBeVisible();
  await id(page, 'confirm-cancel').click();
  await expect(id(page, 'dlg-confirm')).toHaveCount(0);
  expect(await states(), 'still open').toEqual([false, true]);
  await page.keyboard.press('Escape');
  await expect(id(page, 'dlg-settings')).toHaveCount(0);
  if (isPhone(info)) {
    expect(await states(), 'the drawer is still open').toEqual([false, true]);
    await closeDrawer(page);
  }
  await expect.poll(states).toEqual([false, true, false]);
});

// The sheet of a phone takes Escape, the panel of a desktop not.
test('escape closes the tunnels sheet only', async ({ page }, info) => {
  await connect(page, 'lab/hex');
  await sessionAction(page, info, 'btn-tunnels');
  await id(page, 'f-tunnel').click();
  await page.evaluate(() => window.addEventListener('keydown', (e) => { window.lastKey = e; }, true));
  await page.keyboard.press('Escape');
  if (isPhone(info)) {
    await expect(id(page, 'panel-tunnels')).toHaveCount(0);
    expect(await page.evaluate(() => window.lastKey.defaultPrevented)).toBe(true);
  } else {
    expect(await page.evaluate(() => window.lastKey.defaultPrevented)).toBe(false);
    expect(await back(page)).toBe(false);
    await expect(id(page, 'panel-tunnels')).toBeVisible();
  }
});
