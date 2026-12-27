// Regression tests: reconnecting, settings at start, focus and input encoding.
import { readFileSync } from 'node:fs';
import { test, expect, id, open, row, folder, sidebar, overlay, prompt, activeTab, connect, expectConnected,
  expectBuffer, sessionAction, isPhone, visible, joined, write, paste } from './fixtures.mjs';

// The connection drops under vim or tmux; the new shell starts clean.
test('after a reconnect the modes of a full-screen program are gone', async ({ page }, info) => {
  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x0e');
  await expectBuffer(page, n, 'fullscreen');
  await sessionAction(page, info, 'btn-disconnect');
  await expect(overlay(page)).toHaveAttribute('data-state', 'closed');
  await id(page, 'btn-reconnect').filter({ visible: true }).click();
  await expectConnected(page);
  await expect.poll(async () => (await joined(page, n)).endsWith('ready')).toBe(true);

  await visible(page, 'terminal').click(); // no mouse report
  await page.keyboard.type('hi');
  await page.keyboard.press('ArrowUp'); // ESC [ A, not ESC O A
  await paste(page, 'ok'); // not bracketed
  await expect.poll(async () => (await joined(page, n)).split('ready').pop()).toBe('68691b5b416f6b');
});

// A session that had worked did not fail to connect.
test('a session that had been connected is not titled as a failed connection', async ({ page }) => {
  await open(page, 'lab/dead');
  await expect(overlay(page)).toHaveAttribute('data-state', 'error');
  const neverConnected = (await overlay(page).getByRole('heading').innerText()).trim();
  expect(neverConnected).not.toBe('');

  const n = await connect(page, 'lab/hex');
  await write(page, n, '\x0f');
  await expect(activeTab(page)).toHaveAttribute('data-state', 'error');
  await expect(overlay(page)).toHaveAttribute('data-state', 'error');
  await expect(id(page, 'overlay-reason').filter({ visible: true })).toContainText('7');
  await expect(overlay(page).getByRole('heading')).toHaveText(/\S/);
  await expect(overlay(page)).not.toContainText(neverConnected);
});

// The Settings button before the service has answered. The page fixture
// fails the test on an uncaught error.
test('opening settings before the app has booted does not break the page', async ({ page }) => {
  let release;
  const held = new Promise((resolve) => { release = resolve; });
  let asked = false;
  await page.route('**/wails/runtime', async (route) => {
    if (route.request().postData()?.includes('.Service.Boot"')) {
      asked = true;
      await held;
    }
    await route.fallback();
  });
  await page.reload();
  await expect.poll(() => asked).toBe(true);
  await sidebar(page);
  await id(page, 'btn-settings').evaluate((el) => el.click()); // does nothing if disabled
  release();
  await sidebar(page).catch(() => {}); // a dialog may already cover the page
  await expect(id(page, 'welcome')).toBeVisible();
  if (!(await id(page, 'dlg-settings').isVisible())) {
    await sidebar(page);
    await id(page, 'btn-settings').click();
  }
  await expect(id(page, 's-language')).toBeVisible();
});

// On a phone the focus is left to a tap, so this is for the desktop.
for (const [what, target] of [
  ['the active tab', (page) => activeTab(page)],
  ['the tree row of the active tab', (page) => row(page, 'lab/echo')],
]) {
  test(`typing reaches the terminal after a click on ${what}`, async ({ page }, info) => {
    test.skip(isPhone(info), 'desktop');
    const n = await connect(page);
    await target(page).click();
    // focusing may take a moment after the click
    await expect(visible(page, 'terminal').locator('textarea')).toBeFocused({ timeout: 3_000 });
    await page.keyboard.type('focused\r');
    await expectBuffer(page, n, 'you said: focused', { timeout: 3_000 });
  });
}

// Android hands the payload to Go through JNI, which corrupts characters
// outside the BMP. Either the page sends them as \uXXXX escapes or the Java
// bridge escapes them.
test('emoji do not cross the Android bridge as raw surrogates', async ({ page }, info) => {
  test.skip(isPhone(info), 'one layout is enough');
  await page.addInitScript(() => {
    window.sent = [];
    window.wails = { invoke() {}, invokeAsync(_id, payload) { window.sent.push(payload); } };
  });
  await page.reload();
  await page.waitForFunction(() => window.sshdeckDebug);
  const text = 'a\u{1F600}ї';
  await page.evaluate((t) => { window.sshdeckDebug.api.write(1, t); }, text);
  const sent = () => page.evaluate(() => window.sent.find((p) => p.includes('.Service.Write"')) ?? '');
  await expect.poll(sent).not.toBe('');
  const payload = await sent();
  expect(JSON.stringify(JSON.parse(payload)), 'the text must arrive intact').toContain(JSON.stringify(text));
  if (/[\uD800-\uDFFF]/.test(payload)) {
    const java = ['WailsBridge.java', 'WailsJSBridge.java'].map((f) =>
      readFileSync(new URL(`../../build/android/app/src/main/java/com/wails/app/${f}`, import.meta.url), 'utf8')).join('\n');
    expect(java, 'the page sends raw surrogates and the bridge does not escape them')
      .toMatch(/isSurrogate|isHighSurrogate|isLowSurrogate|\\+uD800/);
  }
});

const selection = (page) => page.evaluate(() => window.getSelection().toString());
const clear = (page) => page.evaluate(() => window.getSelection().removeAllRanges());

// A double click on chrome selects nothing; fingerprints and error text can
// still be selected.
test('double clicks select no interface text', async ({ page }, info) => {
  test.skip(isPhone(info), 'mouse');
  const nothing = async (locator, what) => {
    await clear(page);
    await locator.dblclick();
    expect(await selection(page), what).toBe('');
  };
  await nothing(folder(page, 'lab'), 'a folder row'); // two clicks: collapse and expand
  await expect(row(page, 'lab/echo')).toBeVisible();
  await nothing(row(page, 'lab/silent'), 'a session row');
  await nothing(activeTab(page).getByText('silent'), 'a tab');

  await clear(page);
  await row(page, 'lab/echo').dblclick();
  await expect(prompt(page)).toHaveAttribute('data-kind', 'hostkey');
  expect(await selection(page), 'after a double click that opens a dialog').toBe('');
  await nothing(prompt(page).getByRole('heading'), 'a dialog heading');
  await clear(page);
  await id(page, 'prompt-fingerprint').dblclick();
  expect(await selection(page), 'the fingerprint').not.toBe('');
  await id(page, 'prompt-cancel').click();

  await open(page, 'lab/dead');
  await clear(page);
  await id(page, 'overlay-reason').filter({ visible: true }).dblclick();
  expect(await selection(page), 'error text').not.toBe('');
});
